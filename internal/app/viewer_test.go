package app

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"nimbleterminal.dev/gloss/internal/document"
)

// A mesh, a video and a map are each the viewer while they are on show, and
// the body, the status line and the key hints all ask the same one.
func TestTheDocumentOnShowIsItsViewer(t *testing.T) {
	mesh := New(Options{Files: []string{"a.stl"}, Render: "glyph", Settings: document.Settings{Render3D: "software"}})
	defer mesh.Close()
	mesh.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !onPicture(mesh) {
		t.Fatalf("a pager with nothing loaded yet shows %T, want the picture", mesh.viewer())
	}
	solid, err := document.ParseSTL([]byte(facet))
	if err != nil {
		t.Fatal(err)
	}
	mesh.kind = "stl"
	mesh.loaded(document.Result{Generation: mesh.generation, Kind: "stl", Page: 1, Pages: 1, Mesh: solid})

	video := New(Options{Files: []string{"clip.mp4"}, Render: "glyph"})
	defer video.Close()
	video.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	video.kind = "video"
	video.loaded(document.Result{Generation: video.generation, Kind: "video", Page: 1, Pages: 1, Video: &document.Video{Path: "clip.mp4"}, Image: image.NewRGBA(image.Rect(0, 0, 16, 9))})

	maps := mapViewing(t, Options{})

	for _, c := range []struct {
		name   string
		m      *Model
		detail string // What its status line begins with.
		hint   string // A key only it offers.
		passes bool   // Keys it does not take go on to its own model.
	}{
		{"mesh", mesh, "STL · ", "C color", true},
		{"video", video, "VIDEO · ", "Space play/pause", false},
		{"map", maps, "GPX · ", "f fit", true},
	} {
		v := c.m.viewer()
		if v == nil {
			t.Fatalf("%s: no viewer", c.name)
		}
		if got := v.detail(); !strings.HasPrefix(got, c.detail) {
			t.Errorf("%s: detail %q", c.name, got)
		}
		if got := strings.Join(v.hints(), "|"); !strings.Contains(got, c.hint) {
			t.Errorf("%s: hints %q", c.name, got)
		}
		if v.passesKeys() != c.passes {
			t.Errorf("%s: passes keys = %v", c.name, v.passesKeys())
		}
		if body, _, _ := v.view(80, 22); body == "" {
			t.Errorf("%s: an empty body", c.name)
		}
		// The pager's own lines say what the viewer says.
		if bar := c.m.View().Content; !strings.Contains(bar, c.detail) {
			t.Errorf("%s: the screen does not show %q", c.name, c.detail)
		}
		c.m.clearGraphics()
		if !onPicture(c.m) || c.m.widget != nil || c.m.video != nil || c.m.mapView != nil {
			t.Errorf("%s: cleared, and still on show", c.name)
		}
	}
}

// A mesh keeps its keys when the info box is over it; a video's and a map's
// wait for the box to close.
func TestViewerKeysUnderALayer(t *testing.T) {
	maps := mapViewing(t, Options{})
	framed := maps.mapView.Zoom()
	maps.Update(press("+"))
	maps.layer = layerInfo
	if _, ok := maps.viewer().key("f"); ok || maps.mapView.Zoom() == framed {
		t.Error("the map took f under the info box")
	}
	maps.layer = layerNone
	if _, ok := maps.viewer().key("f"); !ok || maps.mapView.Zoom() != framed {
		t.Error("f did not frame the map again")
	}
}

// A sheet and a page of text are viewers too: the pager asks them for the
// body, the status line, the hints, the keys and the wheel as it asks a
// mesh, and has no branch of its own for either.
func TestSheetsAndTextAreViewers(t *testing.T) {
	sheet := tabulated(t, table(200, 4), 1, 1)
	text := textViewing(t)
	for _, c := range []struct {
		name   string
		m      *Model
		detail string
		hint   string
	}{
		{"sheet", sheet, "xlsx · sheet 1/1", "c columns"},
		{"text", text, "Markdown · rendered", "s source"},
	} {
		v := c.m.viewer()
		if v == nil {
			t.Fatalf("%s: no viewer", c.name)
		}
		if got := v.detail(); !strings.HasPrefix(got, c.detail) {
			t.Errorf("%s: detail %q", c.name, got)
		}
		if got := strings.Join(v.hints(), "|"); !strings.Contains(got, c.hint) {
			t.Errorf("%s: hints %q", c.name, got)
		}
		if v.passesKeys() {
			t.Errorf("%s: passes on keys it has no model to give them to", c.name)
		}
		if screen := c.m.View().Content; !strings.Contains(screen, c.detail) || !strings.Contains(screen, c.hint) {
			t.Errorf("%s: the screen does not show %q and %q", c.name, c.detail, c.hint)
		}
		body := func() string { b, _, _ := c.m.viewer().view(100, c.m.bodyHeight()); return b }
		before := body()
		c.m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 2, Y: 2})
		scrolled := body()
		if scrolled == before {
			t.Errorf("%s: the wheel did not scroll it", c.name)
		}
		// Behind the help page the wheel is not the document's.
		c.m.help = true
		c.m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 2, Y: 2})
		c.m.help = false
		if body() != scrolled {
			t.Errorf("%s: scrolled behind the help page", c.name)
		}
		c.m.clearGraphics()
		if !onPicture(c.m) || c.m.sheet != nil || c.m.markdown != nil {
			t.Errorf("%s: cleared, and still on show", c.name)
		}
	}
}

// textViewing is a pager on a Markdown file longer than its screen.
func textViewing(t *testing.T) *Model {
	t.Helper()
	m := viewing(t, Options{Files: []string{samples + "markdown-extensions.md"}}, "markdown")
	r := (&document.Loader{}).Load(document.Request{Path: samples + "markdown-extensions.md", Generation: m.generation})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	_, cmd := m.Update(r)
	drainAnimation(t, m, cmd)
	if m.markdown == nil {
		t.Fatal("no text view")
	}
	return m
}

// The menu sets the text aside through its viewer, to come back to the same
// place.
func TestTextIsSetAsideForTheMenu(t *testing.T) {
	m := textViewing(t)
	m.markdown.offset = 3
	shown := m.markdown
	m.openMenu(0)
	if m.savedMarkdown != shown || m.savedMarkdown.offset != 3 {
		t.Fatalf("set aside %v, want the view at row 3", m.savedMarkdown)
	}
}

// A typeset page is a viewer, and its text view another: s goes between
// them, and the pager asks whichever is on show.
func TestATypesetPageIsAViewer(t *testing.T) {
	m := selectModel(t)
	v, ok := m.viewer().(pageViewer)
	if !ok {
		t.Fatalf("viewer is %T, want the page's", m.viewer())
	}
	if got := v.detail(); !strings.HasPrefix(got, "Markdown · typeset") {
		t.Errorf("detail %q", got)
	}
	if got := strings.Join(v.hints(), "|"); !strings.Contains(got, "f fit width") || !strings.Contains(got, "s source") {
		t.Errorf("hints %q", got)
	}
	if _, mouse, _ := v.view(80, m.bodyHeight()); mouse < tea.MouseModeCellMotion {
		t.Errorf("the page does not take the mouse: %v", mouse)
	}
	if screen := m.View().Content; !strings.Contains(screen, "Markdown · typeset") {
		t.Error("the status line is not the page's")
	}

	// The wheel scrolls as the arrows do, and not behind the help page.
	top := m.typesetTop
	m.help = true
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 2, Y: 2})
	if m.typesetTop != top {
		t.Fatal("scrolled behind the help page")
	}
	m.help = false
	_, cmd := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 2, Y: 2})
	if m.typesetTop <= top {
		t.Fatalf("the wheel did not scroll the page: top %d", m.typesetTop)
	}
	drainAnimation(t, m, cmd)

	// While the page loads its keys wait, and are not a picture's instead.
	m.loading = true
	top, zoom := m.typesetTop, m.zoom
	if _, handled := m.documentKey("down"); !handled || m.typesetTop != top {
		t.Fatalf("a key moved a loading page: handled %v, top %d", handled, m.typesetTop)
	}
	if m.documentKey("+"); m.zoom != zoom {
		t.Fatal("a loading page was zoomed as a picture is")
	}
	m.loading = false

	// Its text is the text viewer's, with the way back in its hints.
	pressDrain(t, m, press("s"))
	text, ok := m.viewer().(textViewer)
	if !ok {
		t.Fatalf("after s the viewer is %T, want the text's", m.viewer())
	}
	if got := strings.Join(text.hints(), "|"); !strings.Contains(got, "s typeset view") {
		t.Errorf("text hints %q", got)
	}
	pressDrain(t, m, press("s"))
	if _, ok := m.viewer().(pageViewer); !ok {
		t.Fatalf("after s again the viewer is %T, want the page's", m.viewer())
	}
	m.clearGraphics()
	if !onPicture(m) {
		t.Error("cleared, and still on show")
	}
}

// onPicture says nothing but the pager's picture is on show.
func onPicture(m *Model) bool {
	_, ok := m.viewer().(pictureViewer)
	return ok
}

// A picture is the viewer of a file with no view of its own, and of any file
// until it has loaded; with no files there is none.
func TestAPictureIsTheViewerOtherwise(t *testing.T) {
	if empty := New(Options{Render: "glyph"}); empty.viewer() != nil {
		t.Fatalf("no files, and a viewer: %T", empty.viewer())
	}
	m := loaded(t, "photos/landscape.png")
	v := m.viewer()
	if !onPicture(m) {
		t.Fatalf("viewer is %T, want the picture's", v)
	}
	if got := v.detail(); got != "png · 1x" {
		t.Errorf("detail %q", got)
	}
	if got := strings.Join(v.hints(), "|"); !strings.Contains(got, "n/p pages") || !strings.Contains(got, "+/- zoom") {
		t.Errorf("hints %q", got)
	}
	if v.passesKeys() {
		t.Error("passes on keys it has no model to give them to")
	}
	if screen := m.View().Content; !strings.Contains(screen, "png · 1x") || !strings.Contains(screen, "n/p pages") {
		t.Error("the screen does not show the picture's status and hints")
	}

	// It zooms, pans and fits; the pager's own keys are not its to take.
	m.Update(press("+"))
	m.Update(press("l"))
	if m.zoom != 1 || m.panX <= 0 || v.detail() != "png · 2x" {
		t.Fatalf("zoom %d, pan %v, detail %q", m.zoom, m.panX, v.detail())
	}
	m.Update(press("0"))
	if m.zoom != 0 || m.panX != 0 {
		t.Fatalf("0 did not fit: zoom %d, pan %v", m.zoom, m.panX)
	}
	for _, k := range []string{"m", "]", "e", "i", "n", "R"} {
		if _, took := v.key(k); took {
			t.Errorf("the picture took %q, which is the pager's", k)
		}
	}
	// A PDF page says which it is.
	m.kind, m.page, m.pages = "pdf", 2, 5
	if got := v.detail(); got != "pdf · 1x · page 2/5" {
		t.Errorf("a PDF page's detail %q", got)
	}
}
