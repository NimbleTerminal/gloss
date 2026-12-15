package app

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"nimbleterminal.dev/gloss/internal/document"
	"nimbleterminal.dev/nt3d"
	widget "nimbleterminal.dev/nt3d/widget"
)

func press(s string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: []rune(s)[0], Text: s} }

func TestMouseOrbitDirection(t *testing.T) {
	m := New(Options{Files: []string{"model.stl"}, Render: "glyph"})
	m.width, m.height = 80, 30
	m.widget = widget.New(nil, 80, 28, widget.WithRenderMode(nt3d.Software))
	defer m.Close()
	m.widget.View() // NTCharts registers its mouse zone asynchronously.
	before := m.widget.Camera()
	for i := 0; i < 100; i++ {
		m.Update(tea.MouseClickMsg{X: 20, Y: 10, Button: tea.MouseLeft})
		m.Update(tea.MouseMotionMsg{X: 23, Y: 12, Button: tea.MouseLeft})
		m.Update(tea.MouseReleaseMsg{X: 23, Y: 12, Button: tea.MouseLeft})
		if m.widget.Camera().Azimuth != before.Azimuth {
			break
		}
		time.Sleep(time.Millisecond)
	}
	after := m.widget.Camera()
	// The scene turns with the cursor: a drag right turns it right.
	if after.Azimuth != before.Azimuth+6 || after.Elevation != before.Elevation+4 {
		t.Fatalf("orbit: before=%+v after=%+v", before, after)
	}
	m.Update(tea.MouseClickMsg{X: 20, Y: 10, Button: tea.MouseLeft, Mod: tea.ModShift})
	m.Update(tea.MouseMotionMsg{X: 23, Y: 10, Button: tea.MouseLeft, Mod: tea.ModShift})
	m.Update(tea.MouseReleaseMsg{X: 23, Y: 10, Button: tea.MouseLeft, Mod: tea.ModShift})
	pan := m.widget.Camera()
	if pan.Azimuth != after.Azimuth || pan.Target == after.Target {
		t.Fatal("shift-drag must pan without orbiting")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if m.widget.Camera().Azimuth != pan.Azimuth+5 {
		t.Fatal("keyboard orbit direction changed")
	}
}

func TestCropPanningAndNonzeroOrigin(t *testing.T) {
	src := image.NewRGBA(image.Rect(10, 20, 110, 100))
	src.Set(10, 20, color.RGBA{R: 255, A: 255})
	src.Set(109, 99, color.RGBA{B: 255, A: 255})
	left := crop(src, 1, -100, -100)
	if left.Bounds().Dx() != 50 || left.Bounds().Dy() != 40 {
		t.Fatal(left.Bounds())
	}
	r, _, _, _ := left.At(0, 0).RGBA()
	if r != 65535 {
		t.Fatal("pan did not clamp to upper left")
	}
	right := crop(src, 6, 100, 100)
	_, _, b, _ := right.At(0, 0).RGBA()
	if b != 65535 {
		t.Fatal("pan did not clamp to lower right")
	}
}

func TestNavigationAndStaleResults(t *testing.T) {
	m := New(Options{Files: []string{"a.pdf", "b.svg"}, Render: "glyph", Settings: document.Settings{Page: 1, DPI: 72}})
	defer m.Close()
	m.kind, m.pages, m.generation = "pdf", 3, 1
	m.Update(press("n"))
	if m.page != 2 || !m.loading {
		t.Fatal("next page not queued")
	}
	m.Update(document.Result{Generation: 1, Kind: "png", Page: 1, Pages: 1})
	if m.kind != "pdf" || m.page != 2 {
		t.Fatal("stale result overwrote current page")
	}
	m.Update(press("]"))
	if m.index != 1 || m.page != 1 || m.kind != "" {
		t.Fatal("file navigation did not reset state")
	}
	gen := m.generation
	m.Update(press("]"))
	if m.generation != gen {
		t.Fatal("advanced past final file")
	}
	m.Update(press("["))
	if m.index != 0 {
		t.Fatal("previous file")
	}
}

func TestViewFitsAndSanitizes(t *testing.T) {
	m := New(Options{Files: []string{"evil\x1b]2;title\a.png"}, Render: "glyph", Settings: document.Settings{Page: 1}})
	defer m.Close()
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 10, Height: 4}, {Width: 1, Height: 1}} {
		m.Update(size)
		m.help = true
		view := m.View()
		lines := strings.Split(view.Content, "\n")
		if len(lines) > size.Height {
			t.Fatalf("view height %d exceeds %d", len(lines), size.Height)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > size.Width {
				t.Fatalf("line exceeds width: %q", line)
			}
		}
		if strings.Contains(view.Content, "\x1b]2;") {
			t.Fatal("filename injected terminal escape")
		}
	}
}

func TestHelpFitsAStandardTerminal(t *testing.T) {
	m := New(Options{Version: "v1.2.3", Files: []string{"a.png"}, Render: "glyph", Settings: document.Settings{Page: 1}})
	defer m.Close()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(press("?"))
	view := m.View().Content
	for _, want := range []string{"gloss v1.2.3", "quit", "file menu", "browse", "Drop files", "PDF page", "zoom", "orbit", "fit", "Kitty", "reload", "export", "details", "Shift-drag", "auto-rotate", "orthographic", "source", "gloss --help"} {
		if !strings.Contains(view, want) {
			t.Errorf("help cut off before %q", want)
		}
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("line exceeds the terminal: %q", line)
		}
	}
}

func TestRTogglesMeshRotationAtOnce(t *testing.T) {
	m := painted(t)
	defer m.Close()
	if m.widget.Camera().AutoRotate {
		t.Fatal("a mesh starts still")
	}
	_, cmd := m.Update(press("r"))
	if !m.widget.Camera().AutoRotate || cmd == nil {
		t.Fatalf("r did not start rotation: %+v cmd=%v", m.widget.Camera(), cmd != nil)
	}
	m.Update(press("r"))
	if m.widget.Camera().AutoRotate {
		t.Fatal("a second r did not stop rotation")
	}
}

// The help ends on the address of the documentation, as a hyperlink.
func TestHelpLinksToTheDocs(t *testing.T) {
	m := New(Options{Files: []string{"a.png"}, Render: "glyph", Settings: document.Settings{Page: 1}})
	defer m.Close()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(press("?"))
	view := m.View().Content
	link := ansi.SetHyperlink(DocsURL) + DocsURL + ansi.ResetHyperlink()
	if !strings.Contains(view, link) {
		t.Fatalf("no hyperlink to %s in the help:\n%q", DocsURL, view)
	}
	// It is a line of the help itself, above the status bar, and the screen still fits.
	lines := strings.Split(ansi.Strip(view), "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, DocsURL) })
	if at < 0 || at >= len(lines)-2 || len(lines) > 24 {
		t.Fatalf("the docs are on line %d of %d:\n%s", at, len(lines), strings.Join(lines, "\n"))
	}
}

// A PDF's worker serves all its pages, so turning a page leaves the loads'
// context alone; leaving the document, or closing, ends it. The loader says
// which documents it keeps a worker on: the pager does not go by their kind.
func TestPDFLoadsEndWithTheDocument(t *testing.T) {
	m := New(Options{Files: []string{"a.pdf", "b.svg"}, Render: "glyph", Settings: document.Settings{Page: 1, DPI: 72}})
	defer m.Close()
	m.load(false)
	opened := m.documentCtx
	// A page of a document with no worker kept is asked for under a context
	// of its own, which the next request ends.
	m.loaded(document.Result{Generation: m.generation, Kind: "pdf", Page: 1, Pages: 3, Image: image.NewRGBA(image.Rect(0, 0, 4, 4))})
	m.page = 2
	m.load(false)
	if m.documentCtx != opened || m.typesetCancel == nil {
		t.Fatal("a page of a document with no worker kept cannot be cancelled alone")
	}
	m.loaded(document.Result{Generation: m.generation, Kind: "pdf", Page: 2, Pages: 3, KeepsWorker: true, Image: image.NewRGBA(image.Rect(0, 0, 4, 4))})
	m.page = 3
	m.load(false)
	if m.documentCtx != opened || opened.Err() != nil || m.typesetCancel != nil {
		t.Fatal("turning a page can end the load in flight")
	}
	m.show(1)
	if opened.Err() == nil {
		t.Fatal("leaving the PDF did not end its loads")
	}
	left := m.documentCtx
	m.load(true)
	if left.Err() == nil || m.documentCtx == left {
		t.Fatal("a reload kept the old loads")
	}
	m.Close()
	if m.documentCtx != nil {
		t.Fatal("closing kept the document's loads")
	}
}
