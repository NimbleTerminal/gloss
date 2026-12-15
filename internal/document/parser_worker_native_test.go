//go:build !js

package document

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nimbleterminal.dev/ntmediabox"
)

// countWorkers records the workers started until the test ends.
func countWorkers(t *testing.T) *[]*exec.Cmd {
	t.Helper()
	old := parserCommand
	t.Cleanup(func() { parserCommand = old })
	var started []*exec.Cmd
	parserCommand = func(exe string, required bool) (*exec.Cmd, error) {
		cmd, err := old(exe, required)
		if err != nil {
			return nil, err
		}
		started = append(started, cmd)
		return cmd, nil
	}
	return &started
}

func hangingWorker(t *testing.T) **exec.Cmd {
	t.Helper()
	oldCommand, oldDeadline := parserCommand, parseDeadline
	t.Cleanup(func() { parserCommand = oldCommand; parseDeadline = oldDeadline })
	var child *exec.Cmd
	parserCommand = func(exe string, required bool) (*exec.Cmd, error) {
		child = exec.Command(exe, "-test.run=^TestParserHangHelper$")
		child.Env = append(os.Environ(), "GLOSS_TEST_HANG=1")
		return child, nil
	}
	return &child
}

func reaped(t *testing.T, child *exec.Cmd) {
	t.Helper()
	if child == nil || child.Process == nil || child.ProcessState == nil {
		t.Fatal("worker was not started and reaped")
	}
	if err := child.Process.Kill(); !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("worker still alive: %v", err)
	}
	if len(parserSlots) != 0 {
		t.Fatal("worker retained its slot")
	}
}

func TestParserTimeoutKillsAndReapsWorker(t *testing.T) {
	child := hangingWorker(t)
	parseDeadline = 200 * time.Millisecond
	_, err := runParser(context.Background(), parserRequest{Kind: "svg"})
	if err == nil || !strings.Contains(err.Error(), "worker stopped") {
		t.Fatalf("timeout: %v", err)
	}
	reaped(t, *child)
}

func TestParserRecoversAfterATimeout(t *testing.T) {
	real := parserCommand
	hangingWorker(t)
	parseDeadline = 200 * time.Millisecond
	if _, err := runParser(context.Background(), parserRequest{Kind: "svg"}); err == nil {
		t.Fatal("hanging worker answered")
	}
	parserCommand, parseDeadline = real, 15*time.Second
	out, err := runParser(context.Background(), parserRequest{Kind: "svg", Name: "test.svg", Edge: 16, Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`)})
	if err != nil || out.Image == nil {
		t.Fatalf("recovery: %v", err)
	}
}

// Leaving the document, as a cancelled search does, stops its worker at
// once, without waiting out the deadline.
func TestParserCancelStopsTheWorker(t *testing.T) {
	child := hangingWorker(t)
	worker, err := dialParser()
	if err != nil {
		t.Fatal(err)
	}
	defer worker.close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	begun := time.Now()
	if _, err := worker.ask(ctx, parserRequest{Kind: "svg"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled: %v", err)
	}
	if time.Since(begun) > 5*time.Second {
		t.Fatal("cancellation waited for the worker")
	}
	reaped(t, *child)
}

// One worker opens a PDF and answers for every page; closing the document
// stops it.
func TestPDFWorkerStaysOpenWithTheDocument(t *testing.T) {
	started := countWorkers(t)
	path := filepath.Join(t.TempDir(), "three.pdf")
	if err := os.WriteFile(path, pagesPDF("BT /F1 12 Tf 10 10 Td (one) Tj ET", "BT /F1 12 Tf 10 10 Td (two) Tj ET", "BT /F1 12 Tf 10 10 Td (three) Tj ET"), 0600); err != nil {
		t.Fatal(err)
	}
	loader := &Loader{}
	generation := uint64(0)
	load := func(q Request) Result {
		generation++
		q.Path, q.Generation = path, generation
		return loader.Load(q)
	}
	for page, want := range []string{"one", "two", "three"} {
		if r := load(Request{Page: page + 1, TextOnly: true}); r.Err != nil || strings.TrimSpace(r.Text) != want {
			t.Fatalf("page %d: %q, %v", page+1, r.Text, r.Err)
		}
	}
	r := load(Request{Page: 2, DPI: 72})
	if r.Err != nil || r.Image == nil || !hasField(r.Info, "Pages", "3") {
		t.Fatalf("drawn page: %v, %v", r.Err, r.Info)
	}
	if len(*started) != 1 {
		t.Fatalf("%d workers for one document", len(*started))
	}
	worker := (*started)[0]
	if err := loader.Close(); err != nil {
		t.Fatal(err)
	}
	reaped(t, worker)
}

// --info and the i box want the fields alone: the page is not drawn.
func TestPDFDescribeDoesNotDraw(t *testing.T) {
	path := filepath.Join(t.TempDir(), "one.pdf")
	if err := os.WriteFile(path, pagesPDF("BT /F1 12 Tf 10 10 Td (one) Tj ET"), 0600); err != nil {
		t.Fatal(err)
	}
	loader := &Loader{}
	defer loader.Close()
	r := loader.Load(Request{Path: path, Page: 1, Describe: true, Generation: 1})
	if r.Err != nil || r.Image != nil || loader.session.(*pdfSession).pdf != nil || !hasField(r.Info, "Page size", "200 × 200 pt (2.78 × 2.78 in)") {
		t.Fatalf("described: %v, image %v, renderer %v, %v", r.Err, r.Image != nil, loader.session.(*pdfSession).pdf != nil, r.Info)
	}
}

func TestParserHangHelper(t *testing.T) {
	if os.Getenv("GLOSS_TEST_HANG") != "1" {
		return
	}
	for {
		time.Sleep(time.Hour)
	}
}

// A load whose context is done stops the PDF renderer too; the stopped renderer is
// closed and the next page opens another.
func TestPDFRenderStopsWithTheContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "one.pdf")
	if err := os.WriteFile(path, pagesPDF("BT /F1 12 Tf 10 10 Td (one) Tj ET"), 0600); err != nil {
		t.Fatal(err)
	}
	loader := &Loader{}
	defer loader.Close()
	if r := loader.Load(Request{Path: path, Page: 1, DPI: 72, Generation: 1}); r.Err != nil || r.Image == nil {
		t.Fatalf("first draw: %v", r.Err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// The page's details are kept, so the cancelled context reaches the renderer.
	if r := loader.Load(Request{Path: path, Page: 1, DPI: 72, Generation: 2, Context: ctx}); !errors.Is(r.Err, context.Canceled) {
		t.Fatalf("cancelled draw: %v", r.Err)
	}
	if loader.session.(*pdfSession).pdf != nil {
		t.Fatal("the stopped renderer was kept")
	}
	if r := loader.Load(Request{Path: path, Page: 1, DPI: 72, Generation: 3}); r.Err != nil || r.Image == nil {
		t.Fatalf("draw after a stop: %v", r.Err)
	}
}

func TestParserWorkerSandboxedImageAndPDFRender(t *testing.T) {
	started := countWorkers(t)
	svgOut, err := runParser(context.Background(), parserRequest{
		Kind: "svg",
		Name: "icon.svg",
		Edge: 16,
		Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="#336699"/></svg>`),
	})
	if err != nil || svgOut.Image == nil {
		t.Fatalf("svg worker: %v", err)
	}

	imgOut, err := runParser(context.Background(), parserRequest{
		Kind: "image",
		Name: "icon.png",
		Data: encodeTestPNG(t, svgOut.Image),
	})
	if err != nil || imgOut.Image == nil || imgOut.Width != 16 || imgOut.Height != 16 {
		t.Fatalf("image worker: err=%v len=%d %vx%v", err, len(imgOut.PNG), imgOut.Width, imgOut.Height)
	}

	pdfBytes := pagesPDF("BT /F1 12 Tf 10 10 Td (sandbox) Tj ET")
	pdfOut, err := runParser(context.Background(), parserRequest{
		Kind: "pdf-render",
		Name: "one.pdf",
		Page: 1,
		Edge: 72,
		Data: pdfBytes,
	})
	if err != nil || pdfOut.Image == nil || pdfOut.Page != 1 {
		t.Fatalf("pdf-render worker: err=%v len=%d page=%d", err, len(pdfOut.PNG), pdfOut.Page)
	}

	if len(*started) != 3 {
		t.Fatalf("started %d workers, want 3", len(*started))
	}
	for i, cmd := range *started {
		if len(cmd.Env) != 0 {
			t.Fatalf("worker %d env = %v, want empty", i, cmd.Env)
		}
		reaped(t, cmd)
	}
}

func encodeTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestParserLaunchFailureClosesStageDescriptors(t *testing.T) {
	old := parserCommand
	t.Cleanup(func() { parserCommand = old })
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	parserCommand = func(string, bool) (*exec.Cmd, error) {
		cmd := exec.Command(filepath.Join(t.TempDir(), "missing-worker"))
		cmd.ExtraFiles = []*os.File{reader}
		return cmd, nil
	}
	if w, err := dialParserPolicy(true); err == nil {
		w.close()
		t.Fatal("unexpected launch success")
	}
	if _, err := reader.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("stage descriptor left open: %v", err)
	}
}

func TestParserDocumentErrorStillValidatesMetadata(t *testing.T) {
	host, worker := net.Pipe()
	defer worker.Close()
	w := &processWorker{client: ntmediabox.NewRenderClient(host)}
	defer w.close()
	done := make(chan error, 1)
	go func() {
		done <- ntmediabox.ServeRender(worker, ntmediabox.RenderFunc(func(ntmediabox.RenderRequest) (ntmediabox.RenderResponse, error) {
			return ntmediabox.RenderResponse{Err: "document failed", Meta: []byte(`{"NoText":true,"Pages":10001}`), Ended: true}, nil
		}))
	}()
	reply, err := w.ask(context.Background(), parserRequest{Kind: "document"})
	if err == nil || !strings.Contains(err.Error(), "invalid parser response metadata") || reply.NoText || reply.Pages != 0 {
		t.Fatalf("trusted invalid error metadata: %+v %v", reply, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Leaving a document stops the worker drawing its SVG or diagram, and the
// pictures of its Markdown, without waiting out the deadline.
func TestLoadStopsItsWorkerWithTheContext(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a.svg":  `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`,
		"a.mmd":  "graph TD\n  A --> B\n",
		"a.md":   "# Title\n\n![drawing](a.svg)\n",
		"b.md":   "```mermaid\ngraph TD\n  A --> B\n```\n",
		"a.html": "<html><body><p>Words</p><img src=\"a.svg\"></body></html>",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a.svg", "a.mmd", "a.md", "b.md", "a.html"} {
		t.Run(name, func(t *testing.T) {
			child := hangingWorker(t)
			parseDeadline = 30 * time.Second
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			loader := &Loader{}
			defer loader.Close()
			begun := time.Now()
			loader.Load(Request{Path: filepath.Join(dir, name), Generation: 1, Context: ctx})
			if spent := time.Since(begun); spent > 10*time.Second {
				t.Fatalf("the load waited %v for its worker", spent.Round(time.Second))
			}
			reaped(t, *child)
		})
	}
}
