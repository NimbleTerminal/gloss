package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"nimbleterminal.dev/gloss/internal/i18n"
)

// A viewer is a document that a sibling library's model draws and steers: a
// mesh on nt3d's widget, a video on ntvideo's player, a map on ntmaps'
// model. The pager asks the one on show for what differs between them, so
// its body, status line, key hints, keys, resizing, quitting and clearing
// each ask once, in one order, rather than testing for each kind.
//
// What only one kind has stays the model's own: a mesh's parts and paint, a
// video's subtitles and export frame, a map's place lookup. Pictures,
// Markdown, typeset pages and sheets are not viewers; the pager draws those
// itself.
type viewer interface {
	// view is the body, the mouse reporting it needs, and whether it already
	// fills its rectangle exactly.
	view(w, h int) (body string, mouse tea.MouseMode, exact bool)
	detail() string // The status line's account of it.
	hints() keyRow  // The keys the hint line offers.
	// key gives it a key before the pager's own; handled says it took it.
	key(k string) (cmd tea.Cmd, handled bool)
	// passesKeys says a key neither it nor the pager took goes on to its
	// model, which has keys of its own; otherwise such a key is dropped.
	passesKeys() bool
	// update passes its model a message the pager did not take.
	update(msg tea.Msg) tea.Cmd
	resize() tea.Cmd // The window changed.
	setAside()       // Remember where it is: the menu is about to clear it.
	keep() tea.Cmd   // Leave its picture on the main screen, on quitting.
	clear() tea.Cmd  // Take its picture down and release it.
	close()          // Release it with the pager, the terminal gone.
}

// viewer is the viewer on show, or nil: a picture, a page, text or a sheet.
// At most one is ever set.
func (m *Model) viewer() viewer {
	switch {
	case m.video != nil:
		return videoViewer{m}
	case m.mapView != nil:
		return mapViewer{m}
	case m.widget != nil:
		return meshViewer{m}
	}
	return nil
}

// clearViewer takes down whichever viewer is on show.
func (m *Model) clearViewer() tea.Cmd {
	m.placeInput = nil
	if v := m.viewer(); v != nil {
		return v.clear()
	}
	return nil
}

type meshViewer struct{ m *Model }

func (v meshViewer) view(w, h int) (string, tea.MouseMode, bool) {
	view := v.m.widget.View()
	// Kitty's grid already fills the widget's viewport. Measuring its
	// placeholder graphemes again to pad the same rectangle is expensive
	// on every camera update.
	return v.m.meshFrame(view.Content, w), view.MouseMode, h >= 3 && v.m.meshKitty()
}

func (v meshViewer) detail() string { return v.m.meshDetail() }

func (v meshViewer) hints() keyRow {
	keys := keyRow{quitKey(), helpKey(), menuKey(), filesKey(), exportKey(), infoKey(), i18n.T("app.keys.color", "C color"), i18n.T("app.keys.background", "B bg-color")}
	if v.m.hasParts() {
		keys = append(keys, i18n.T("app.keys.parts", "c parts"))
	}
	return keys
}

// key gives the mesh the keys the pager binds otherwise, whatever is over
// it.
func (v meshViewer) key(k string) (tea.Cmd, bool) {
	m := v.m
	switch k {
	case "5":
		// nt3d binds the projection to o, which opens the browser here.
		_, cmd := m.widget.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
		return cmd, true
	case "r":
		// nt3d toggles rotation on r too, but it counts the key as input and
		// waits out its idle delay before turning, so the key seems to do
		// nothing. Set the camera instead: rotation starts at once.
		cam := m.widget.Camera()
		cam.AutoRotate = !cam.AutoRotate
		return m.widget.SetCamera(cam), true
	case "0", "f":
		return m.widget.SetCamera(m.home), true
	}
	return nil, false
}

func (v meshViewer) passesKeys() bool { return true }

func (v meshViewer) update(msg tea.Msg) tea.Cmd {
	m := v.m
	before := m.widget.Camera()
	_, cmd := m.widget.Update(meshMessage(msg))
	// The mesh widget orbits the camera toward horizontal drags. In a model
	// viewer, drag the object instead. Preserve picking, pan, and keys.
	if motion, ok := msg.(tea.MouseMotionMsg); ok && motion.Mod&tea.ModShift == 0 {
		after := m.widget.Camera()
		if after.Beta != before.Beta {
			after.Beta = 2*before.Beta - after.Beta
			return tea.Batch(cmd, m.widget.SetCamera(after))
		}
	}
	return cmd
}

func (v meshViewer) resize() tea.Cmd {
	return tea.Batch(v.m.widget.SetSize(v.m.width, v.m.meshHeight()), v.m.refit())
}

func (v meshViewer) setAside() {
	camera := v.m.widget.Camera()
	v.m.savedCamera = &camera
}

func (v meshViewer) keep() tea.Cmd  { return v.m.widget.Keep() }
func (v meshViewer) clear() tea.Cmd { return v.m.clearWidget() }
func (v meshViewer) close()         { _ = v.m.widget.Close() }

type videoViewer struct{ m *Model }

func (v videoViewer) view(int, int) (string, tea.MouseMode, bool) {
	return v.m.video.View(), tea.MouseModeCellMotion, false
}

func (v videoViewer) detail() string { return v.m.videoDetail() }

func (v videoViewer) hints() keyRow {
	keys := keyRow{quitKey(), i18n.T("app.keys.play", "Space play/pause"), i18n.T("app.keys.seek", "←/→ seek")}
	if len(v.m.video.Status().CaptionTracks) > 0 {
		keys = append(keys, i18n.T("app.keys.subtitles", "c subtitles"))
	}
	return append(keys, helpKey(), menuKey(), filesKey(), exportKey(), infoKey())
}

func (v videoViewer) key(k string) (tea.Cmd, bool) {
	if v.m.layer != layerNone {
		return nil, false
	}
	return v.m.videoKey(k)
}

func (v videoViewer) passesKeys() bool { return false }

// update does nothing: the player is passed every message with the other
// pictures (graphicsTick), since it plays whatever the screen is doing.
func (v videoViewer) update(tea.Msg) tea.Cmd { return nil }
func (v videoViewer) resize() tea.Cmd        { return v.m.layoutVideo() }
func (v videoViewer) setAside()              { v.m.savedVideoAt = v.m.video.Status().CurrentTime }

func (v videoViewer) keep() tea.Cmd {
	v.m.video.Pause()
	return v.m.video.Keep()
}

func (v videoViewer) clear() tea.Cmd { return v.m.clearVideo() }

func (v videoViewer) close() {
	_ = v.m.video.Release()
	if info := v.m.videoInfo; info != nil && info.Revoke != nil {
		info.Revoke()
	}
}

type mapViewer struct{ m *Model }

// Drags pan it and the wheel zooms.
func (v mapViewer) view(int, int) (string, tea.MouseMode, bool) {
	return v.m.mapView.View().Content, tea.MouseModeCellMotion, false
}

func (v mapViewer) detail() string {
	m := v.m
	zoom := i18n.Tf("app.status.zoom", "zoom %d", m.mapView.Zoom())
	if m.mapFile.Tiles != nil {
		return "PMTiles · " + zoom
	}
	n := len(m.mapFile.Data.Features)
	return strings.ToUpper(m.kind) + " · " + counted(i18n.Tn("app.status.features", "%s feature", "%s features", n), n) + " · " + zoom
}

func (v mapViewer) hints() keyRow {
	keys := keyRow{quitKey(), i18n.T("app.keys.pan", "arrows pan"), zoomKey(), i18n.T("app.keys.fit", "f fit")}
	if v.m.opts.Maps != nil && v.m.opts.Maps.Geocoder != nil {
		keys = append(keys, i18n.T("app.keys.findPlace", "/ find a place"))
	}
	return append(keys, helpKey(), menuKey(), filesKey(), exportKey(), infoKey())
}

func (v mapViewer) key(k string) (tea.Cmd, bool) {
	if v.m.layer != layerNone {
		return nil, false
	}
	return v.m.mapKey(k)
}

func (v mapViewer) passesKeys() bool           { return true }
func (v mapViewer) update(msg tea.Msg) tea.Cmd { return v.m.updateMap(msg) }
func (v mapViewer) resize() tea.Cmd            { return v.m.mapView.SetSize(v.m.width, v.m.bodyHeight()) }
func (v mapViewer) setAside()                  {}
func (v mapViewer) keep() tea.Cmd              { return v.m.mapView.Keep() }
func (v mapViewer) clear() tea.Cmd             { return v.m.clearMap() }
func (v mapViewer) close()                     { v.m.mapView.Close() }
