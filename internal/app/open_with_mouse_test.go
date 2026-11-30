//go:build !js

package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/openwith"
)

func clickAt(m *Model, x, y int, b tea.MouseButton) {
	send(m, tea.MouseClickMsg{X: x, Y: y, Button: b})
}

// The chooser takes the mouse: the wheel moves its cursor, and a click on a
// row opens with that app, as Enter does.
func TestChooserTakesTheMouse(t *testing.T) {
	m := themedModel(t, "dark", false)
	h := &fakeOpenHost{}
	noteFile(t, m, h)
	send(m, press("W"))
	if mode := m.View().MouseMode; mode != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode %v", mode)
	}
	send(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m.openWithPicker.cursor != 1 {
		t.Fatalf("wheel down: cursor %d", m.openWithPicker.cursor)
	}
	send(m, tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.openWithPicker.cursor != 0 {
		t.Fatalf("wheel up: cursor %d", m.openWithPicker.cursor)
	}
	x, y := cellOf(t, m, "Editor")
	clickAt(m, x, y, tea.MouseLeft)
	if len(h.ids) != 1 || h.ids[0] != "editor" || h.verbs[0] != openwith.Open || m.note != "Opened in Editor" || m.layer != layerNone {
		t.Fatalf("click: ids %v note %q layer %v", h.ids, m.note, m.layer)
	}
}

// A click on the heading does nothing; one outside the box closes the
// chooser as Esc does, and the screen beneath does not see it.
func TestChooserClickOutsideCloses(t *testing.T) {
	m := themedModel(t, "dark", false)
	h := &fakeOpenHost{}
	noteFile(t, m, h)
	send(m, press("W"))
	x, y := cellOf(t, m, "Open with — note.md")
	clickAt(m, x, y, tea.MouseLeft)
	if m.layer != layerOpenWith || len(h.launched) != 0 {
		t.Fatalf("heading click: layer %v launched %v", m.layer, h.launched)
	}
	clickAt(m, 0, m.bodyHeight()-1, tea.MouseLeft)
	if m.layer != layerNone || m.openWithPicker != nil || len(h.launched) != 0 {
		t.Fatalf("outside click: layer %v picker %+v launched %v", m.layer, m.openWithPicker, h.launched)
	}
}

// In Manage apps a click on an app shows or hides it, as Space does, and a
// click outside returns to the chooser, as Esc does.
func TestManageAppsByMouse(t *testing.T) {
	m := themedModel(t, "dark", false)
	h := &managingOpenHost{}
	noteFile(t, m, h)
	send(m, press("W"), press("m"))
	x, y := cellOf(t, m, "[x] Editor")
	clickAt(m, x, y, tea.MouseLeft)
	if !h.hidden || !strings.Contains(m.View().Content, "[ ] Editor") || !m.openWithPicker.managing {
		t.Fatalf("click did not hide: hidden %v managing %v", h.hidden, m.openWithPicker.managing)
	}
	clickAt(m, 0, m.bodyHeight()-1, tea.MouseLeft)
	if m.layer != layerOpenWith || m.openWithPicker == nil || m.openWithPicker.managing {
		t.Fatalf("outside click: layer %v picker %+v", m.layer, m.openWithPicker)
	}
}

// A link can be opened with an app by the mouse alone: right-click, Open
// link with…, the app.
func TestLinkChooserByMouse(t *testing.T) {
	const address = "https://example.org/"
	m := searchDocument(t, "[Click here]("+address+")\n\n"+strings.Repeat("paragraph\n\n", 20))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.markdown.raw = false
	m.layoutMarkdown()
	m.opts.OpenLink = func(string) error { t.Fatal("opened by the host"); return nil }
	h := &fakeOpenHost{launch: &openwith.Launched{Name: "Browser"}}
	m.opts.OpenWith = h
	x, y := cellOf(t, m, "Click here")
	clickAt(m, x, y, tea.MouseRight)
	if m.layer != layerActions {
		t.Fatalf("right-click: layer %v", m.layer)
	}
	x, y = cellOf(t, m, "Open link with…")
	clickAt(m, x, y, tea.MouseLeft)
	if m.layer != layerOpenWith {
		t.Fatalf("menu click: layer %v note %q", m.layer, m.note)
	}
	x, y = cellOf(t, m, "Browser")
	clickAt(m, x, y, tea.MouseLeft)
	if len(h.launched) != 1 || h.launched[0].URL != address || h.ids[0] != "browser" || m.layer != layerNone {
		t.Fatalf("launched %+v %v layer %v", h.launched, h.ids, m.layer)
	}
}
