package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/document"
	"nimbleterminal.dev/gloss/internal/i18n"
	ntpicture "nimbleterminal.dev/ntpicture"
)

func (m *Model) meshHeight() int { return max(1, m.bodyHeight()-2) }
func (m *Model) meshKitty() bool {
	return m.widget != nil && m.widget.PictureMode() == ntpicture.PictureKitty
}

func (m *Model) setMesh(mesh *document.Mesh) tea.Cmd {
	if err := mesh.SetScene(m.widget.Scene()); err != nil {
		m.err = err
		return nil
	}
	return m.widget.Refresh()
}

// The widget owns only the picture; Gloss adds the projection row above it.
// Its mouse zones are local to that picture, including in menu previews.
func meshMessage(msg tea.Msg) tea.Msg {
	mouse, ok := msg.(tea.MouseMsg)
	if !ok {
		return msg
	}
	at := mouse.Mouse()
	at.Y--
	switch msg.(type) {
	case tea.MouseClickMsg:
		return tea.MouseClickMsg(at)
	case tea.MouseReleaseMsg:
		return tea.MouseReleaseMsg(at)
	case tea.MouseMotionMsg:
		return tea.MouseMotionMsg(at)
	case tea.MouseWheelMsg:
		return tea.MouseWheelMsg(at)
	}
	return msg
}

// meshDetail is the status line's account of the mesh.
func (m *Model) meshDetail() string {
	detail := strings.ToUpper(m.kind) + " · " + counted(i18n.Tn("app.status.triangles", "%s triangle", "%s triangles", m.triangles), m.triangles)
	if m.triangles == 0 && m.points > 0 {
		detail = strings.ToUpper(m.kind) + " · " + counted(i18n.Tn("app.status.points", "%s point", "%s points", m.points), m.points)
	}
	if m.hasParts() && m.partsShown != nil {
		detail += " · " + i18n.Tf("app.status.parts", "parts %d/%d", m.partsOnScreen(), len(m.parts))
	}
	if m.tint != nil {
		detail += " · " + i18n.Tf("app.status.painted", "painted #%02x%02x%02x", m.tint.R, m.tint.G, m.tint.B)
	}
	if m.bg != nil {
		detail += " · " + i18n.Tf("app.status.background", "background #%02x%02x%02x", m.bg.R, m.bg.G, m.bg.B)
	}
	return detail
}
