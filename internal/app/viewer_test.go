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
	if mesh.viewer() != nil {
		t.Fatal("a pager with nothing loaded has a viewer")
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
		if c.m.viewer() != nil || c.m.widget != nil || c.m.video != nil || c.m.mapView != nil {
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
