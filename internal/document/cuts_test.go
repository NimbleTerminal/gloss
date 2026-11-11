package document

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"
)

// A video or a PMTiles archive is never read whole, so the cap on what is
// read into memory does not apply to it.
func TestProbeTakesLargeVideoAndPMTiles(t *testing.T) {
	for name, head := range map[string]string{
		"big.mp4":     "\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isomiso2mp41",
		"big.pmtiles": "PMTiles\x03",
	} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(head), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, MaxFileBytes+(72<<20)); err != nil { // Sparse.
			t.Fatal(err)
		}
		want := strings.TrimPrefix(filepath.Ext(name), ".")
		if want == "mp4" {
			want = "video"
		}
		if kind, err := Probe(path, "", false); err != nil || kind != want {
			t.Errorf("Probe(%s) = %q, %v; want %q", name, kind, err, want)
		}
	}
	// Anything else that large is still refused.
	path := filepath.Join(t.TempDir(), "big.txt")
	if err := os.WriteFile(path, []byte("text\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, MaxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(path, "", false); err != ErrTooLarge {
		t.Errorf("Probe(big.txt) err = %v, want ErrTooLarge", err)
	}
}

func bigNotebook(cells int, line string) []byte {
	source := strings.Repeat(line+`\n`, 100<<10/(len(line)+1))
	var b strings.Builder
	b.WriteString(`{"cells": [`)
	for i := range cells {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"cell_type": "code", "execution_count": 1, "metadata": {}, "outputs": [], "source": "` + source + `"}`)
	}
	b.WriteString(`], "metadata": {"language_info": {"name": "python"}}, "nbformat": 4, "nbformat_minor": 5}`)
	return []byte(b.String())
}

// A notebook over the Markdown budget is shown in part, not refused.
func TestLargeNotebookIsCut(t *testing.T) {
	data := bigNotebook(40, "x = 1  # a line of a long cell")
	nb, err := ReadNotebook(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Markdown) > MaxMarkdownBytes {
		t.Fatalf("Markdown is %d bytes, over the %d the loader takes", len(nb.Markdown), MaxMarkdownBytes)
	}
	if !nb.cut || !strings.Contains(string(nb.Markdown), "of 40 cells shown") {
		t.Errorf("no note of the cut: ...%q", nb.Markdown[len(nb.Markdown)-80:])
	}
	if n := strings.Count(string(nb.Markdown), "```"); n%2 != 0 {
		t.Errorf("%d fence lines: the cut left a code block open", n)
	}
	l := &Loader{Files: fstest.MapFS{"big.ipynb": {Data: data}}}
	defer l.Close()
	if r := l.Load(Request{Theme: testTheme("light"), Path: "big.ipynb"}); r.Err != nil {
		t.Fatalf("Load: %v", r.Err)
	}
}

// One cell larger than the whole budget is cut inside itself.
func TestNotebookWithOneHugeCellIsCut(t *testing.T) {
	cell := strings.Repeat(`y = 2\n`, 3<<20/6)
	nb, err := ReadNotebook([]byte(`{"cells": [{"cell_type": "code", "execution_count": 1, "metadata": {}, "outputs": [], "source": "` + cell + `"}], "metadata": {}, "nbformat": 4, "nbformat_minor": 5}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(nb.Markdown) > MaxMarkdownBytes || !strings.Contains(string(nb.Markdown), "y = 2") {
		t.Fatalf("Markdown is %d bytes", len(nb.Markdown))
	}
	if n := strings.Count(string(nb.Markdown), "```"); n%2 != 0 {
		t.Errorf("%d fence lines: the cut left a code block open", n)
	}
}

// A long page is cut between characters, whatever their width.
func TestLargeHTMLIsCutOnACharacter(t *testing.T) {
	for pad := range 4 {
		page := "<p>" + strings.Repeat("a", pad) + strings.Repeat("語", MaxHTMLBytes/3-16) + "</p>"
		got, err := ReadHTML([]byte(page))
		if err != nil {
			t.Fatal(err)
		}
		if !utf8.Valid(got.Markdown) {
			t.Errorf("pad %d: the cut Markdown is not UTF-8", pad)
		}
		if len(got.Markdown) > MaxMarkdownBytes || !strings.Contains(string(got.Markdown), "was cut") {
			t.Errorf("pad %d: %d bytes, cut note %v", pad, len(got.Markdown), strings.Contains(string(got.Markdown), "was cut"))
		}
	}
}

// Typeset Markdown animates a WebP as it does a GIF.
func TestTypesetAnimatesWebP(t *testing.T) {
	l := &Loader{Files: fstest.MapFS{
		"page.md":     {Data: []byte("![a](motion.webp)\n")},
		"motion.webp": {Data: exampleWebP(t)},
	}}
	defer l.Close()
	r := l.Load(Request{Theme: testTheme("light"), Path: "page.md", Typeset: true, Animate: true, Typesetting: TypesetRequest{View: &TypesetViewport{Height: 400}}})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if len(r.Typeset.Animated) != 1 || r.Typeset.Animated[0].Destination != "motion.webp" {
		t.Fatalf("Animated = %+v, want one region for motion.webp", r.Typeset.Animated)
	}
}
