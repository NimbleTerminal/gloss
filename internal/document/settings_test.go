package document

import (
	"image/color"
	"testing"
)

// The viewer and the exporters both ask through Request, so a setting that
// did not reach it would be lost to both.
func TestSettingsRequestCarriesEverySetting(t *testing.T) {
	paint := &color.RGBA{R: 1, A: 255}
	s := Settings{Type: "markdown", MarkdownMode: "typeset", Typeset: true, LineNumbers: true, ChopLines: true,
		Lang: "es-MX", Font: "editorial", Mono: "jetbrains", Page: 3, DPI: 72, Up: "y", Color: paint,
		Parts: PartFilter{Names: []string{"lid"}}, Stdin: "/tmp/in", MarkdownBase: "/work"}
	q := s.Request("/tmp/in", Theme{Name: "dark", Dark: true})
	if q.Path != "/tmp/in" || q.Type != "markdown" || q.MarkdownMode != "typeset" || !q.Typeset ||
		!q.Typesetting.LineNumbers || !q.Typesetting.Chop || q.Theme.Name != "dark" || q.Locale.Tag != "es-MX" ||
		q.Font != "editorial" || q.Mono != "jetbrains" || q.Page != 3 || q.DPI != 72 || q.Up != "y" ||
		q.Color != paint || len(q.Parts.Names) != 1 {
		t.Fatalf("request = %+v", q)
	}
	if !q.Stdin || q.BaseDir != "/work" {
		t.Fatalf("standard input: Stdin %v, BaseDir %q", q.Stdin, q.BaseDir)
	}
	// Another file is read beside itself, not where standard input was piped.
	if other := s.Request("notes.md", Theme{}); other.Stdin || other.BaseDir != "" {
		t.Fatalf("a named file: Stdin %v, BaseDir %q", other.Stdin, other.BaseDir)
	}
}

func TestSettingsPredicates(t *testing.T) {
	for mode, want := range map[string]bool{"": false, "auto": false, "software": true, "wireframe": true} {
		if got := (Settings{Render3D: mode}).OnCPU(); got != want {
			t.Errorf("OnCPU(%q) = %v", mode, got)
		}
	}
	if !(Settings{Typeset: true}).TypesetOn() || !(Settings{MarkdownMode: "typeset"}).TypesetOn() || (Settings{MarkdownMode: "text"}).TypesetOn() {
		t.Error("TypesetOn")
	}
}

// The names people call formats by come from the one table.
func TestFormatName(t *testing.T) {
	for kind, want := range map[string]string{"docx": "Word", "json": "JSON", "html": "HTML", "markdown": "Markdown", "xlsx": "Excel", "text": "", "video": "", "nonsense": ""} {
		if got := FormatName(kind); got != want {
			t.Errorf("FormatName(%q) = %q, want %q", kind, got, want)
		}
	}
}

// Only a document the loader keeps a worker on says so.
func TestOnlyAPDFKeepsAWorker(t *testing.T) {
	l := &Loader{}
	defer l.Close()
	if r := l.Load(Request{Path: "../../examples/field-guide.pdf", Page: 1, DPI: 36, Generation: 1}); r.Err != nil || !r.KeepsWorker {
		t.Fatalf("a PDF page: KeepsWorker %v, err %v", r.KeepsWorker, r.Err)
	}
	if r := l.Load(Request{Path: "../../examples/shapes.svg", Generation: 2}); r.Err != nil || r.KeepsWorker {
		t.Fatalf("an SVG: KeepsWorker %v, err %v", r.KeepsWorker, r.Err)
	}
}
