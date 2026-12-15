package app

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"nimbleterminal.dev/gloss/internal/document"
	"nimbleterminal.dev/gloss/internal/i18n"
)

// A viewer is a document with a view of its own filling the body: a mesh on
// nt3d's widget, a video on ntvideo's player, a map on ntmaps' model, a sheet
// on its grid, Markdown and other text on its scrolling page, a typeset
// page, or a picture. The pager asks the one on show for what differs between
// them, so its body, status line, key hints, keys, mouse, resizing, quitting
// and clearing each ask once, in one order, rather than testing for each
// kind.
//
// What only one kind has stays the model's own: a mesh's parts and paint, a
// video's subtitles and export frame, a map's place lookup, a sheet's column
// picker, the text's search and line numbers, a typeset page's selection,
// links and reflow, a picture's zoom, pan and animation. A typeset document
// is one of two viewers, by whether its page or its text is shown.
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

// viewer is the viewer on show: the one whose document is loaded, or else
// the picture's, which is what the pager shows of any file until something
// else is on it. It is nil only when there are no files.
func (m *Model) viewer() viewer {
	switch {
	case m.video != nil:
		return videoViewer{m}
	case m.mapView != nil:
		return mapViewer{m}
	case m.widget != nil:
		return meshViewer{m}
	case m.sheet != nil:
		return sheetViewer{m}
	case m.markdown != nil:
		return textViewer{m}
	case m.showingTypesetPage():
		return pageViewer{m}
	case m.kind == "dicom" && !m.isPreview && !m.opts.StrictMode && m.opts.FilesFS == nil:
		return dicomViewer{pictureViewer{m}}
	case len(m.files) > 0:
		return pictureViewer{m}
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
		if after.Azimuth != before.Azimuth {
			after.Azimuth = 2*before.Azimuth - after.Azimuth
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

type sheetViewer struct{ m *Model }

func (v sheetViewer) view(w, h int) (string, tea.MouseMode, bool) {
	return v.m.sheet.view(w, h), tea.MouseModeCellMotion, false
}

func (v sheetViewer) detail() string {
	m := v.m
	w, h := max(1, m.width), m.bodyHeight() // As View measures the body.
	switch m.kind {
	case "xlsx":
		return "xlsx · " + i18n.Tf("app.status.sheet", "sheet %d/%d", m.page, m.pages) + " · " + safe(m.sheet.sheet.Name) + " · " + m.sheet.status(w, h)
	case "grist":
		return "grist · " + i18n.Tf("app.status.table", "table %d/%d", m.page, m.pages) + " · " + safe(m.sheet.sheet.Name) + " · " + m.sheet.status(w, h)
	}
	return fmt.Sprintf("%s · %s", m.kind, m.sheet.status(w, h))
}

func (v sheetViewer) hints() keyRow {
	m := v.m
	turn := i18n.T("app.keys.sheets", "n/p sheets")
	switch {
	case m.kind == "grist":
		turn = i18n.T("app.keys.tables", "n/p tables")
	case !m.booked():
		turn = i18n.T("app.keys.nextFiles", "n/p files")
	}
	keys := keyRow{quitKey(), menuKey(), i18n.T("app.keys.move", "↑/↓ ←/→ move"), i18n.T("app.keys.page", "Space/b page"), turn, i18n.T("app.keys.columns", "c columns"), infoKey()}
	if m.sheet.rows() > 0 { // An empty sheet has no cell to act on.
		keys = append(keys, actionsKey())
	}
	if m.sheet.url() != "" && m.opts.Fetch != nil {
		keys = keys.instead(i18n.T("app.keys.openAddress", "Enter open address"))
	}
	if m.sheet.url() != "" {
		keys = keys.instead(i18n.T("app.keys.qrAddress", "u QR of address"))
	}
	return keys
}

func (v sheetViewer) key(k string) (tea.Cmd, bool) {
	m := v.m
	if k == "u" && m.sheet.url() != "" {
		return m.openQR(m.sheet.url()), true
	}
	if k == "c" {
		m.sheet.picker = &columnPicker{at: m.sheet.column()}
		m.layer = layerColumns
		return nil, true
	}
	if m.sheet.key(k, m.width, m.bodyHeight()-1) {
		return nil, true
	}
	if k == "enter" && m.sheet.url() != "" {
		return m.open(m.sheet.url()), true
	}
	return nil, false
}

func (v sheetViewer) passesKeys() bool { return false }

// update takes the mouse: a click picks a cell, and a second click on it
// does what Enter does; the wheel scrolls.
func (v sheetViewer) update(msg tea.Msg) tea.Cmd {
	m := v.m
	if m.help || m.screen != screenDocument {
		return nil
	}
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		if m.layer != layerNone || msg.Button != tea.MouseLeft {
			return nil
		}
		if again, ok := m.sheet.click(msg.X, msg.Y, m.width, m.bodyHeight()); ok && again && m.sheet.url() != "" {
			return m.open(m.sheet.url())
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			m.sheet.scroll(-3, m.width, m.bodyHeight()-1)
		case tea.MouseWheelDown:
			m.sheet.scroll(3, m.width, m.bodyHeight()-1)
		}
	}
	return nil
}

func (v sheetViewer) resize() tea.Cmd { return nil }
func (v sheetViewer) setAside()       {}
func (v sheetViewer) keep() tea.Cmd   { return nil }

func (v sheetViewer) clear() tea.Cmd {
	v.m.sheet = nil
	return nil
}

func (v sheetViewer) close() {}

// textViewer is Markdown, and what is shown as it: text, source, JSON, a
// notebook, Word, and a typeset document's text view.
type textViewer struct{ m *Model }

func (v textViewer) view(int, int) (string, tea.MouseMode, bool) {
	return v.m.markdown.view(), tea.MouseModeCellMotion, false
}

func (v textViewer) detail() string {
	m := v.m
	mode := i18n.T("app.status.rendered", "rendered")
	if m.markdown.raw {
		mode = i18n.T("app.status.source", "source")
	}
	format := document.FormatName(m.kind)
	switch m.kind {
	case "ipynb":
		format = i18n.T("app.status.notebook", "notebook")
	case "text":
		format = i18n.T("app.status.text", "text")
	}
	if format == "" {
		format = "Markdown"
	}
	if m.kind == "text" {
		// Source says its language, as the highlighter names it.
		for _, f := range m.fields {
			if f.Label == "Language" && f.Value != "" {
				format = f.Value
			}
		}
	}
	return fmt.Sprintf("%s · %s · %s", format, mode, m.markdown.lineDetail())
}

func (v textViewer) hints() keyRow {
	m := v.m
	if m.typeset != nil {
		// The text of a typeset document: s goes back to its page.
		view := i18n.T("app.keys.typesetView", "s typeset view")
		if m.kind == "html" {
			view = i18n.T("app.keys.pageView", "s page view")
		}
		return keyRow{quitKey(), menuKey(), i18n.T("app.keys.scroll", "↑/↓ scroll"), i18n.T("app.keys.spaceScroll", "Space/b scroll"), view, i18n.T("app.keys.text", "t text")}
	}
	keys := keyRow{quitKey(), menuKey(), i18n.T("app.keys.scroll", "↑/↓ scroll"), i18n.T("app.keys.page", "Space/b page"), i18n.T("app.keys.source", "s source"), i18n.T("app.keys.graphics", "g graphics")}
	if m.canTypeset() {
		if m.kind == "html" {
			keys = append(keys, i18n.T("app.keys.pageLayout", "t page"))
		} else {
			keys = append(keys, i18n.T("app.keys.typeset", "t typeset"))
		}
	}
	if m.markdown.numbered() {
		keys = append(keys, i18n.T("app.keys.line", ": line"), i18n.T("app.keys.numbers", "# numbers"))
	}
	return append(keys, chopKey(m.markdown.chop), selectHint())
}

func (v textViewer) key(k string) (tea.Cmd, bool) {
	m := v.m
	if m.markdown.key(k) {
		return nil, true
	}
	if k == "s" {
		m.markdown.raw = !m.markdown.raw
		m.markdown.offset, m.markdown.focus = 0, nil
		return m.layoutMarkdown(), true
	}
	return nil, false
}

func (v textViewer) passesKeys() bool { return false }

// update takes the wheel. The view's pictures are passed every message with
// the others (graphicsTick), whatever the screen is doing.
func (v textViewer) update(msg tea.Msg) tea.Cmd {
	m := v.m
	if wheel, ok := msg.(tea.MouseWheelMsg); ok && !m.help && m.screen == screenDocument {
		switch wheel.Button {
		case tea.MouseWheelUp:
			m.markdown.scroll(-3)
		case tea.MouseWheelDown:
			m.markdown.scroll(3)
		}
	}
	return nil
}

// resize does nothing here: the window's change lays the text out before
// anything else follows it (layoutMarkdown).
func (v textViewer) resize() tea.Cmd { return nil }
func (v textViewer) setAside()       { v.m.savedMarkdown = v.m.markdown }
func (v textViewer) keep() tea.Cmd   { return v.m.markdown.keep(v.m.keepOnMainScreen) }
func (v textViewer) clear() tea.Cmd  { return v.m.clearMarkdown() }
func (v textViewer) close()          { v.m.markdown.close() }

// pageViewer is a typeset page, or an HTML page as its CSS lays it out: one
// picture of the part in view, which the loader draws again as it moves.
type pageViewer struct{ m *Model }

// view is the page's picture. It takes the mouse for the wheel, drags and
// clicks, and every motion where there are links to hover over.
func (v pageViewer) view(w, h int) (string, tea.MouseMode, bool) {
	m := v.m
	mouse := tea.MouseModeCellMotion
	if len(m.typesetLinks) > 0 && !m.isPreview && m.layer == layerNone {
		mouse = tea.MouseModeAllMotion
	}
	return m.pictureView(), mouse, !m.quitting && m.pictureExact(w, h)
}

func (v pageViewer) detail() string {
	m := v.m
	format := document.FormatName(m.kind)
	if m.kind == "text" {
		format = i18n.T("app.status.textFormat", "Text")
	}
	detail := format + " · " + m.typesetName()
	if s := m.typesetShown; s != nil && s.Lines > 0 {
		detail += " · " + i18n.Tf("app.status.line", "line %d/%d", s.Line, s.Lines)
	}
	return detail
}

func (v pageViewer) hints() keyRow {
	m := v.m
	if m.typesetSelected != "" {
		return keyRow{i18n.T("app.keys.copy", "y copy selection"), i18n.T("app.keys.clear", "Esc clear"), i18n.T("app.keys.wheel", "↑/↓/wheel scroll"), zoomKey(), exportKey(), quitKey()}
	}
	keys := keyRow{quitKey(), i18n.T("app.keys.wheel", "↑/↓/wheel scroll"), i18n.T("app.keys.screen", "Space/b screen"), zoomKey(), i18n.T("app.keys.fitWidth", "f fit width"), i18n.T("app.keys.source", "s source"), i18n.T("app.keys.text", "t text"), exportKey()}
	if m.kind == "html" {
		// Its source is its text: s and t both go there.
		keys = keyRow{quitKey(), i18n.T("app.keys.wheel", "↑/↓/wheel scroll"), i18n.T("app.keys.screen", "Space/b screen"), zoomKey(), i18n.T("app.keys.fitWidth", "f fit width"), i18n.T("app.keys.text", "t text"), exportKey()}
	}
	if m.typesetLined() {
		keys = append(keys, i18n.T("app.keys.line", ": line"), i18n.T("app.keys.numbers", "# numbers"), chopKey(m.typesetShown.Chop))
	}
	return keys
}

// key copies or clears the selection, then scrolls and zooms; none of it
// while the page is still loading.
func (v pageViewer) key(k string) (tea.Cmd, bool) {
	m := v.m
	if m.loading {
		return nil, false
	}
	if cmd, ok := m.typesetSelectKey(k); ok {
		return cmd, true
	}
	return m.typesetKey(k)
}

func (v pageViewer) passesKeys() bool { return false }

// update takes the wheel, which scrolls as the arrows do. Drags, hovers and
// clicks on links are the model's, before any screen sees them.
func (v pageViewer) update(msg tea.Msg) tea.Cmd {
	m := v.m
	wheel, ok := msg.(tea.MouseWheelMsg)
	if !ok || m.help || m.screen != screenDocument {
		return nil
	}
	// Scrolling gives up a Tab still waiting for more of the page, as a key
	// does.
	m.typesetTabPending, m.typesetAhead = 0, false
	var cmd tea.Cmd
	switch wheel.Button {
	case tea.MouseWheelUp:
		cmd, _ = m.typesetKey("up")
	case tea.MouseWheelDown:
		cmd, _ = m.typesetKey("down")
	}
	return cmd
}

// resize does nothing here: the window's change redraws and reflows the
// page whether it or its text is shown (handle).
func (v pageViewer) resize() tea.Cmd { return nil }
func (v pageViewer) setAside()       {}

// keep, clear and close do nothing: the page is on the pager's one picture,
// which is kept, cleared and closed as any picture is.
func (v pageViewer) keep() tea.Cmd  { return nil }
func (v pageViewer) clear() tea.Cmd { return nil }
func (v pageViewer) close()         {}

// pictureViewer is a still picture, a PDF page, or a GIF or animated WebP
// playing: the pager's one picture, zoomed and panned. It is also what shows
// before a file has loaded and after one failed, when there is no picture
// yet and its keys change only where the next one starts.
type pictureViewer struct{ m *Model }

// view takes the mouse only when the picture has a menu to right-click for.
func (v pictureViewer) view(w, h int) (string, tea.MouseMode, bool) {
	m := v.m
	mouse := tea.MouseModeNone
	if m.pictureMouse() {
		mouse = tea.MouseModeCellMotion
	}
	return m.pictureView(), mouse, !m.quitting && m.pictureExact(w, h)
}

func (v pictureViewer) detail() string {
	m := v.m
	if m.kind == "3mf" {
		// Too large to draw, or a preview: the picture the file carries.
		return "3MF · " + i18n.T("app.status.thumbnail", "thumbnail") + fmt.Sprintf(" · %dx", 1<<max(0, m.zoom))
	}
	detail := m.kind
	if m.zoom >= 0 {
		detail = fmt.Sprintf("%s · %dx", m.kind, 1<<m.zoom) // Zoom is in powers of two.
	}
	if m.animation != nil {
		state := i18n.T("app.status.playing", "playing")
		if m.animation.Status().Paused {
			state = i18n.T("app.status.paused", "paused")
		} else if m.animation.Status().Finished {
			state = i18n.T("app.status.finished", "finished")
		}
		if m.animation.target != 0 {
			state = i18n.Tf("app.status.seeking", "seeking %d", m.animation.target)
		}
		detail += " · " + i18n.Tf("app.status.speed", "%g× speed", m.animation.rate()) + " · " + i18n.Tf("app.status.frame", "frame %d/%d", m.animation.player().Frame(), m.animation.player().Frames()) + " · " + state
	}
	if m.kind == "pdf" {
		detail += " · " + i18n.Tf("app.status.page", "page %d/%d", m.page, m.pages)
	}
	return detail
}

func (v pictureViewer) hints() keyRow {
	if v.m.animation != nil {
		return keyRow{i18n.T("app.keys.pause", "Space pause/play"), i18n.T("app.keys.speed", "</> speed"), i18n.T("app.keys.normalSpeed", "Backspace 1×"), zoomKey(), i18n.T("app.keys.exportFrame", "e export frame"), helpKey(), quitKey()}
	}
	return keyRow{quitKey(), helpKey(), menuKey(), filesKey(), i18n.T("app.keys.pages", "n/p pages"), zoomKey(), exportKey(), infoKey()}
}

// key steps and paces an animation, then zooms, pans and fits the picture.
func (v pictureViewer) key(k string) (tea.Cmd, bool) {
	m := v.m
	if a := m.animation; a != nil {
		switch k {
		case ",":
			return m.seekAnimation(a.position() - 1), true
		case ".":
			return m.seekAnimation(a.position() + 1), true
		case "home":
			return m.seekAnimation(1), true
		case "end":
			return m.seekAnimation(a.player().Frames()), true
		case "space":
			return m.toggleAnimation(), true
		case "<":
			return a.setSpeed(a.speed - 1), true
		case ">":
			return a.setSpeed(a.speed + 1), true
		case "backspace":
			return a.setSpeed(0), true
		}
	}
	switch k {
	case "+", "=":
		m.zoom = min(6, m.zoom+1)
	case "-", "_":
		m.zoom = max(0, m.zoom-1)
	case "h", "left":
		m.panX -= .1 / float64(int(1)<<m.zoom)
	case "l", "right":
		m.panX += .1 / float64(int(1)<<m.zoom)
	case "k", "up":
		m.panY -= .1 / float64(int(1)<<m.zoom)
	case "j", "down":
		m.panY += .1 / float64(int(1)<<m.zoom)
	case "0", "f":
		m.zoom, m.panX, m.panY = 0, 0, 0
	default:
		return nil, false
	}
	return m.refreshImage(), true
}

func (v pictureViewer) passesKeys() bool { return false }

// update turns the wheel into the up and down keys, once a picture with a
// menu has taken the mouse and the terminal no longer sends them itself.
func (v pictureViewer) update(msg tea.Msg) tea.Cmd {
	m := v.m
	wheel, ok := msg.(tea.MouseWheelMsg)
	if !ok || !m.pictureMouse() {
		return nil
	}
	var cmd tea.Cmd
	switch wheel.Button {
	case tea.MouseWheelUp:
		cmd, _ = m.key(tea.KeyPressMsg{Code: tea.KeyUp})
	case tea.MouseWheelDown:
		cmd, _ = m.key(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	return cmd
}

// The rest do nothing here: the pager resizes, keeps, clears and closes its
// one picture whatever is on it (resizeStill, keepAnimationPicture,
// clearGraphics, Close).
func (v pictureViewer) resize() tea.Cmd { return nil }
func (v pictureViewer) setAside()       {}
func (v pictureViewer) keep() tea.Cmd   { return nil }
func (v pictureViewer) clear() tea.Cmd  { return nil }
func (v pictureViewer) close()          {}
