//go:build !js

package document

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"net/http/httptest"
	"nimbleterminal.dev/ntmediabox"
	"nimbleterminal.dev/ntpicture/animation"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestStrictRefusesUnavailableConfinement(t *testing.T) {
	old := parserCommand
	t.Cleanup(func() { parserCommand = old })
	calls := 0
	parserCommand = func(_ string, required bool) (*exec.Cmd, error) {
		calls++
		if !required {
			t.Fatal("strict load requested fallback")
		}
		return nil, errors.New("confinement unavailable")
	}
	l := &Loader{RequireConfinement: true, Files: fstest.MapFS{"a.png": &fstest.MapFile{Data: []byte("malformed")}}}
	defer l.Close()
	out := l.Load(Request{Path: "a.png"})
	if out.Err == nil || !strings.Contains(out.Err.Error(), "requires OS confinement") || calls != 1 {
		t.Fatalf("load: %v calls=%d", out.Err, calls)
	}
	if _, err := ProbeFS(l.Files, "a.png", "", true); err == nil || calls != 2 {
		t.Fatalf("probe: %v calls=%d", err, calls)
	}
}

// Strict mode looks at a download, and at a file checked against --accept,
// only in the confined worker: neither is sniffed in this process first.
func TestStrictConfinesDownloadsAndAcceptChecks(t *testing.T) {
	old := parserCommand
	t.Cleanup(func() { parserCommand = old })
	calls := 0
	parserCommand = func(_ string, required bool) (*exec.Cmd, error) {
		calls++
		if !required {
			t.Fatal("strict check requested fallback")
		}
		return nil, errors.New("confinement unavailable")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(encodeTestPNG(t, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	}))
	defer server.Close()
	dir := t.TempDir()
	if _, err := Fetch(context.Background(), server.URL+"/photo.png", dir, "gloss/test", true); err == nil || calls != 1 {
		t.Fatalf("a strict download was not confined: %v calls=%d", err, calls)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("a refused download was kept: %v", left)
	}
	path := filepath.Join(dir, "still.png")
	if err := os.WriteFile(path, encodeTestPNG(t, image.NewRGBA(image.Rect(0, 0, 4, 4))), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AcceptFilter("image/*").CheckFile(nil, path, true); err == nil || calls != 2 {
		t.Fatalf("a strict accept check was not confined: %v calls=%d", err, calls)
	}
	// Not strict, both are looked at here, and pass.
	if err := AcceptFilter("image/*").CheckFile(nil, path, false); err != nil || calls != 2 {
		t.Fatalf("an ordinary accept check: %v calls=%d", err, calls)
	}
}

func TestStrictDocuments(t *testing.T) {
	if !ntmediabox.Available() {
		t.Skip("OS confinement unavailable; refusal is covered separately")
	}
	// Exercise the real OS boundary. Failure on a supported native CI host is
	// a regression, not permission to retry without confinement.
	started := countWorkers(t)
	old := parserCommand
	parserCommand = func(exe string, required bool) (*exec.Cmd, error) {
		if !required {
			t.Fatal("strict load spawned non-strict nested worker")
		}
		return old(exe, required)
	}
	data := encodeTestPNG(t, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	var gifBytes bytes.Buffer
	frame := image.NewPaletted(image.Rect(0, 0, 4, 4), color.Palette{color.Black, color.White})
	if err := gif.EncodeAll(&gifBytes, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{1, 1}}); err != nil {
		t.Fatal(err)
	}
	pdf := pagesPDF("BT /F1 12 Tf 10 10 Td (confined text) Tj ET")
	files := fstest.MapFS{
		"anim.gif":    &fstest.MapFile{Data: gifBytes.Bytes()},
		"still.png":   &fstest.MapFile{Data: data},
		"diagram.svg": &fstest.MapFile{Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="red"/></svg>`)},
		"diagram.mmd": &fstest.MapFile{Data: []byte("graph TD\n A --> B")},
		"one.pdf":     &fstest.MapFile{Data: pdf},
		"notes.md":    &fstest.MapFile{Data: []byte("# Not supported yet")},
	}
	l := &Loader{Files: files, RequireConfinement: true}
	defer l.Close()
	for _, name := range []string{"still.png", "diagram.svg", "diagram.mmd", "one.pdf"} {
		t.Run(name, func(t *testing.T) {
			r := l.Load(Request{Path: name, Page: 1, DPI: 72})
			if r.Err != nil || r.Image == nil {
				t.Fatalf("strict raster: %v image=%v", r.Err, r.Image != nil)
			}
		})
	}
	r := l.Load(Request{Path: "one.pdf", TextOnly: true, Page: 1})
	if r.Err != nil || !strings.Contains(r.Text, "confined text") {
		t.Fatalf("text: %q %v", r.Text, r.Err)
	}
	r = l.Load(Request{Path: "one.pdf", Describe: true, Page: 1})
	if r.Err != nil || r.Image != nil || len(r.Info) == 0 {
		t.Fatalf("metadata: %+v", r)
	}
	r = l.Load(Request{Path: "notes.md"})
	if r.Err == nil || !strings.Contains(r.Err.Error(), "strict mode does not yet support") {
		t.Fatalf("unsupported: %v", r.Err)
	}
	r = l.Load(Request{Path: "one.pdf", TextOnly: true, Page: 2, Strict: true})
	if r.Err == nil {
		t.Fatal("missing page accepted")
	}
	r = l.Load(Request{Path: "anim.gif", Animate: true})
	if r.Err == nil || !strings.Contains(r.Err.Error(), "does not yet support animation") {
		t.Fatalf("animation accepted: %v", r.Err)
	}
	r = l.Load(Request{Path: "anim.gif"})
	if r.Err != nil || r.Image == nil {
		t.Fatalf("still GIF: %v", r.Err)
	}
	r = l.Load(Request{Path: "still.png", Typeset: true})
	if r.Err == nil {
		t.Fatal("typesetting accepted")
	}
	for _, cmd := range *started {
		reaped(t, cmd)
	}
}

func TestStrictProbeAndAccept(t *testing.T) {
	if !ntmediabox.Available() {
		t.Skip("OS confinement unavailable; refusal is covered separately")
	}
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, encodeTestPNG(t, image.NewRGBA(image.Rect(0, 0, 4, 4))), 0600); err != nil {
		t.Fatal(err)
	}
	if kind, err := Probe(path, "", true); err != nil || kind != "png" {
		t.Fatalf("probe %q %v", kind, err)
	}
	if err := AcceptFilter("pdf").CheckFile(nil, path, true); err == nil {
		t.Fatal("accepted image as PDF")
	}
}

func TestStrictNoTextPreservesPDFMetadata(t *testing.T) {
	if !ntmediabox.Available() {
		t.Skip("OS confinement unavailable")
	}
	l := &Loader{RequireConfinement: true, Files: fstest.MapFS{"scan.pdf": &fstest.MapFile{Data: pagesPDF("", "BT /F1 12 Tf 10 10 Td (later text) Tj ET")}}}
	defer l.Close()
	r := l.Load(Request{Path: "scan.pdf", Page: 1, TextOnly: true})
	if !errors.Is(r.Err, ErrNoTextLayer) || r.Kind != "pdf" || r.Page != 1 || r.Pages != 2 || r.Layer == nil || len(r.Info) == 0 {
		t.Fatalf("document error lost: %+v", r)
	}
	r = l.Load(Request{Path: "scan.pdf", Page: 2, TextOnly: true})
	if r.Err != nil || !strings.Contains(r.Text, "later text") {
		t.Fatalf("later page: %+v", r)
	}
}

func TestStrictLayoutStillRejectsHTML(t *testing.T) {
	if !ntmediabox.Available() {
		t.Skip("OS confinement unavailable")
	}
	l := &Loader{RequireConfinement: true, Files: fstest.MapFS{"page.html": &fstest.MapFile{Data: []byte("<!doctype html><html><body>untrusted</body></html>")}}}
	defer l.Close()
	r := l.Load(Request{Path: "page.html", Layout: true})
	if r.Err == nil || !strings.Contains(r.Err.Error(), "strict mode does not yet support html") || r.Image != nil {
		t.Fatalf("HTML escaped strict format gate: %+v", r)
	}
}

// Strict mode's confinedRequest is a subset of Request. Every Request field
// must be either carried to the worker, ignored as a harmless viewer/export
// default on non-typeset loads, or explicitly rejected.
func TestStrictRejectsUncarriedRequestFields(t *testing.T) {
	carriedOrBenign := map[string]bool{
		// Carried by loadConfined / confinedRequest:
		"Context": true, "Path": true, "Type": true, "Theme": true, "Locale": true,
		"Page": true, "DPI": true, "MaxEdge": true, "Generation": true, "Animate": true,
		"TextOnly": true, "Describe": true, "Preview": true, "Stdin": true, "Strict": true,
		// Viewer/export defaults that may accompany non-typeset requests:
		"Reload": true, "Layout": true, "MarkdownMode": true, "Font": true, "Mono": true,
		"Typesetting.Width": true, "Typesetting.LineNumbers": true, "Typesetting.Chop": true, "BaseDir": true,
	}
	rejected := map[string]Request{
		"Typesetting.Playback": {Typesetting: TypesetRequest{Playback: &animation.Composite{}}},
		"Typesetting.View":     {Typesetting: TypesetRequest{View: &TypesetViewport{Height: 100}}},
		"Typesetting.Select":   {Typesetting: TypesetRequest{Select: &TypesetSelection{}}},
		"Typesetting.Focus":    {Typesetting: TypesetRequest{Focus: []image.Rectangle{image.Rect(0, 0, 1, 1)}}},
		"Typesetting.Marks":    {Typesetting: TypesetRequest{Marks: []TypesetMark{{}}}},
		"Typeset":              {Typeset: true},
		"At":                   {At: time.Second},
		"Times":                {Times: []time.Duration{time.Second}},
		"FrameCount":           {FrameCount: 2},
		"Parts":                {Parts: PartFilter{Names: []string{"body"}}},
		"Up":                   {Up: "y"},
		"Shown":                {Shown: []bool{true}},
		"Color":                {Color: &color.RGBA{R: 255, A: 255}},
		"PaintAll":             {PaintAll: true},
	}

	// The typeset part of a request is checked field by field, as the rest is.
	var names []string
	rt := reflect.TypeFor[Request]()
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if f.Type != reflect.TypeFor[TypesetRequest]() {
			names = append(names, f.Name)
			continue
		}
		for j := 0; j < f.Type.NumField(); j++ {
			names = append(names, f.Name+"."+f.Type.Field(j).Name)
		}
	}
	for _, name := range names {
		if !carriedOrBenign[name] {
			if _, ok := rejected[name]; !ok {
				t.Errorf("Request.%s is neither carried in confinedRequest nor rejected by checkConfinedRequest", name)
			}
		}
	}

	l := &Loader{RequireConfinement: true, Files: fstest.MapFS{"still.png": &fstest.MapFile{Data: encodeTestPNG(t, image.NewRGBA(image.Rect(0, 0, 4, 4)))}}}
	defer l.Close()
	for name, q := range rejected {
		q.Path = "still.png"
		if r := l.Load(q); r.Err == nil || !strings.Contains(r.Err.Error(), "strict mode does not yet support") {
			t.Errorf("Request.%s was not rejected by strict mode: err=%v", name, r.Err)
		}
	}
}
