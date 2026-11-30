package app

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"errors"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"image"
	"nimbleterminal.dev/gloss/internal/i18n"
	"nimbleterminal.dev/gloss/internal/openwith"
	"nimbleterminal.dev/ntopenwith"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type openWithPicker struct {
	managing   bool
	verb       openwith.Verb
	apps       []openwith.AppPreference
	target     openwith.Target
	choices    []openwith.Choice
	cursor     int
	busy       bool
	operation  int
	generation uint64
	table      bool // The file is a table's CSV: gloss opens it too, and its path is not worth copying.
}

// openWithLoaded lists the chooser's rows for verb. choose opens the chooser
// on them (a launch had no app to resolve); switching is Tab's reload, which
// keeps the chooser on its verb when it fails or lists nothing.
type openWithLoaded struct {
	operation         int
	generation        uint64
	verb              openwith.Verb
	target            openwith.Target
	choices           []openwith.Choice
	choose, switching bool
	err               error
}

// editorReady carries a terminal app's unstarted command, and the file it
// edits, to the editor handoff.
type editorReady struct {
	picker  *openWithPicker
	command *exec.Cmd
	target  openwith.Target
}
type openWithFinished struct {
	operation        int
	generation       uint64
	target           openwith.Target
	id, name         string // The app launched, by its ID where it was chosen.
	temporary, saved bool
	err              error
}

// verbTitle is the chooser's name for verb: "Open with" or "Edit with".
func verbTitle(v openwith.Verb) string {
	if v == openwith.Edit {
		return i18n.T("app.openWith.editTitle", "Edit with")
	}
	return i18n.T("app.openWith.openTitle", "Open with")
}

// appName is how the chooser and its notes show an app: the apps gloss and
// ntopenwith name themselves in the language in use, the system's apps as
// the system names them. Those are known by ID; a launch the system resolved
// has none, and is known by ntopenwith's English name. In English the host's
// own name is kept.
func appName(id, name string) string {
	if base, ok := strings.CutSuffix(name, " (saved app unavailable)"); ok {
		return appName(id, base) + i18n.T("app.openWith.savedUnavailable", " (saved app unavailable)")
	}
	if id == "" {
		switch name {
		case "System default":
			id = ntopenwith.SystemID
		case "Edit in terminal":
			id = ntopenwith.TerminalEditorID
		case "Reveal in Finder", "Reveal in Explorer", "Open containing folder":
			id = "reveal"
		}
	}
	switch id {
	case ntopenwith.SystemID:
		if t := i18n.T("app.openWith.system", "System default"); t != "System default" {
			return t
		}
	case ntopenwith.TerminalEditorID:
		if t := i18n.T("app.openWith.terminalEditor", "Edit in terminal"); t != "Edit in terminal" {
			return t
		}
	case "copy":
		if t := i18n.T("app.actions.copyPath", "Copy path"); t != "Copy path" {
			return t
		}
	case "reveal":
		// One row, named for the platform's file manager.
		switch name {
		case "Reveal in Finder":
			return i18n.T("app.openWith.revealFinder", "Reveal in Finder")
		case "Reveal in Explorer":
			return i18n.T("app.openWith.revealExplorer", "Reveal in Explorer")
		case "Open containing folder":
			return i18n.T("app.openWith.revealFolder", "Open containing folder")
		}
	}
	return name
}

// subject is what the chooser is about: a file's name, or a link's address.
func (p *openWithPicker) subject() string {
	if p.target.URL != "" {
		return p.target.URL
	}
	return filepath.Base(p.target.Path)
}

// listed is the host's rows as the chooser shows them: for a table's CSV,
// gloss first and no Copy path.
func (p *openWithPicker) listed(choices []openwith.Choice) []openwith.Choice {
	if !p.table {
		return choices
	}
	choices = slices.DeleteFunc(slices.Clone(choices), func(c openwith.Choice) bool { return c.ID == "copy" })
	if p.verb == openwith.Open {
		choices = slices.Insert(choices, 0, openwith.Choice{ID: "gloss", Name: "gloss", Available: true})
	}
	return choices
}

// openWithChoices are the chooser's rows: the host's, and Copy path for a
// file being opened. A link has Copy address in its own menu.
func openWithChoices(host openwith.Host, target openwith.Target, v openwith.Verb) ([]openwith.Choice, error) {
	choices, err := host.Choices(target, v)
	if err == nil && v == openwith.Open && !target.Directory && target.URL == "" {
		choices = append(choices, openwith.Choice{ID: "copy", Name: "Copy path", Available: true})
	}
	return choices, err
}

// gloss's own errors that reach a note; noteError says them in the language
// in use, where the note is written.
var (
	errNotRegular        = errors.New("not a regular file or selected directory")
	errNoBrowserOpenWith = errors.New("not available in the browser")
	errNothingToCopy     = errors.New("nothing to copy")
)

// noteError is err's text for a note: gloss's own errors translated, any
// other (a library's, the system's) as it is.
func noteError(err error) string {
	switch {
	case errors.Is(err, errNotRegular):
		return i18n.T("app.error.notRegular", "not a regular file or selected directory")
	case errors.Is(err, errNoBrowserOpenWith):
		return i18n.T("app.error.browser", "not available in the browser")
	case errors.Is(err, errNothingToCopy):
		return i18n.T("app.error.nothingToCopy", "nothing to copy")
	}
	return safe(err.Error())
}

func (m *Model) requestOpenWith(path, kind string, directory, chooser bool, verb openwith.Verb) tea.Cmd {
	if m.isPreview {
		return nil
	}
	if m.opts.OpenWith == nil {
		m.note = i18n.T("app.openWith.unavailable", "Open with is not available in the browser or this host")
		return nil
	}
	if path == "" {
		m.note = i18n.T("app.openWith.noFile", "No file selected")
		return nil
	}
	strict := m.opts.StrictMode
	temporary := m.settings.IsStdin(path) || (m.opts.IsTemporary != nil && m.opts.IsTemporary(path))
	return m.startOpenWith(chooser, verb, func() (openwith.Target, error) {
		target, err := openWithTarget(path, kind, directory, strict)
		target.Temporary = temporary
		return target, err
	})
}

// startOpenWith asks the host about the target resolve names, off the event
// loop: the chooser at once, or a launch of the app it resolves, which opens
// the chooser only when there is none to resolve.
func (m *Model) startOpenWith(chooser bool, verb openwith.Verb, resolve func() (openwith.Target, error)) tea.Cmd {
	if m.openWithPicker != nil {
		return nil
	}
	m.openWithOperation++
	p := &openWithPicker{operation: m.openWithOperation, generation: m.epoch, busy: true, verb: verb}
	m.openWithPicker = p
	if chooser {
		m.layer = layerOpenWith
	}
	host, op, generation := m.opts.OpenWith, p.operation, p.generation
	return func() tea.Msg {
		target, err := resolve()
		if err != nil {
			return openWithLoaded{operation: op, generation: generation, verb: verb, err: err}
		}
		if !chooser {
			launched, err := host.Launch(target, verb, "")
			if err == nil && launched.Cmd != nil {
				return editorReady{p, launched.Cmd, target}
			}
			if !errors.Is(err, ntopenwith.ErrChoose) {
				return openWithFinished{operation: op, generation: generation, target: target, name: launched.Name, temporary: target.Temporary, err: err}
			}
		}
		choices, err := openWithChoices(host, target, verb)
		return openWithLoaded{operation: op, generation: generation, verb: verb, target: target, choices: choices, choose: !chooser, err: err}
	}
}
func (m *Model) openWithCurrent(chooser bool, verb openwith.Verb) tea.Cmd {
	index := m.index
	kind := m.kind
	if m.listing() {
		index = m.selection
		kind = ""
	}
	path := ""
	if index >= 0 && index < len(m.files) {
		path = m.files[index]
	}
	return m.requestOpenWith(path, kind, false, chooser, verb)
}
func (m *Model) openWithLoaded(v openWithLoaded) tea.Cmd {
	p := m.openWithPicker
	if p == nil || p.operation != v.operation || p.generation != v.generation {
		return nil
	}
	if m.epoch != v.generation {
		return m.closeOpenWith()
	}
	if v.err != nil {
		m.note = i18n.Tf("app.openWith.failed", "%s: %s", verbTitle(v.verb), noteError(v.err))
		if v.switching {
			p.busy = false
			return nil
		}
		return m.closeOpenWith()
	}
	if v.choose && v.target.URL != "" && len(v.choices) == 0 {
		// The system offers nothing for links: its browser opens it, as before.
		m.closeOpenWith()
		return m.hostOpenLink(v.target.URL)
	}
	if v.switching && len(v.choices) == 0 {
		p.busy = false
		m.note = i18n.Tf("app.openWith.noEditor", "No app can edit %s", safe(filepath.Base(p.target.Path)))
		return nil
	}
	if v.choose {
		m.layer = layerOpenWith
	}
	p.verb, p.target, p.busy, p.cursor = v.verb, v.target, false, 0
	p.choices = p.listed(v.choices)
	for i, c := range p.choices {
		// A table's CSV is the viewer's own: gloss goes first.
		if (p.table && c.ID == "gloss") || (!p.table && c.Default) {
			p.cursor = i
			break
		}
	}
	return nil
}
func (m *Model) openWithFinished(v openWithFinished) tea.Cmd {
	p := m.openWithPicker
	if p == nil || p.operation != v.operation || p.generation != v.generation {
		return nil
	}
	if m.epoch != v.generation {
		return m.closeOpenWith()
	}
	p.busy = false
	if errors.Is(v.err, ntopenwith.ErrNoEditor) {
		m.note = i18n.Tf("app.openWith.noEditor", "No app can edit %s", safe(filepath.Base(v.target.Path)))
		if m.layer != layerOpenWith {
			return m.closeOpenWith()
		}
		return nil
	}
	if v.err != nil {
		m.note = i18n.Tf("app.openWith.failed", "%s: %s", verbTitle(p.verb), noteError(v.err))
		if v.target.URL != "" {
			m.note = i18n.Tf("app.note.openLink", "open link: %s", noteError(v.err))
		}
		if m.layer != layerOpenWith {
			return m.closeOpenWith()
		}
		return nil
	}
	if v.saved {
		m.note = i18n.Tf("app.openWith.defaultSaved", "Default saved for %s (%s)", p.target.Kind, string(p.verb))
		if p.target.URL != "" {
			m.note = i18n.T("app.openWith.linkDefaultSaved", "Default saved for web links")
		}
		for i := range p.choices {
			p.choices[i].Default = i == p.cursor
		}
		return nil
	}
	m.note = i18n.Tf("app.openWith.opened", "Opened in %s", safe(appName(v.id, v.name)))
	if p.verb == openwith.Edit {
		m.note = i18n.Tf("app.openWith.editing", "Editing in %s", safe(appName(v.id, v.name)))
	}
	if v.temporary {
		m.note += i18n.T("app.openWith.temporary", " — temporary file; save a copy in the app to keep it")
	}
	return m.closeOpenWith()
}
func (m *Model) closeOpenWith() tea.Cmd {
	m.openWithPicker = nil
	if m.layer == layerOpenWith {
		m.layer = layerNone
	}
	return nil
}
func (m *Model) openWithKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.openWithPicker
	switch msg.String() {
	case "ctrl+c":
		return m.quit()
	case "esc", "q":
		return m.openWithBack()
	}
	if !m.openWithReady() {
		return nil
	}
	if p.managing {
		switch msg.String() {
		case "up", "k":
			m.openWithMove(-1)
		case "down", "j":
			m.openWithMove(1)
		case "enter":
			return m.loadOpenWithApps(false, "", false)
		case " ", "space":
			return m.openWithToggle()
		}
		return nil
	}
	switch msg.String() {
	case "m":
		if _, ok := m.opts.OpenWith.(openwith.Manager); ok {
			return m.loadOpenWithApps(true, "", false)
		}
	case "tab":
		return m.switchOpenWithVerb()
	case "up", "k":
		m.openWithMove(-1)
	case "down", "j":
		m.openWithMove(1)
	case "enter", "d":
		return m.openWithPick(msg.String() == "d")
	}
	return nil
}

// openWithReady says the chooser takes a choice: it is not waiting on the
// host, and it has room to be drawn.
func (m *Model) openWithReady() bool {
	return !m.openWithPicker.busy && m.width >= 24 && m.bodyHeight() >= 6
}

// openWithBack is Esc: from Manage apps back to the chooser, from the
// chooser closed.
func (m *Model) openWithBack() tea.Cmd {
	p := m.openWithPicker
	if p.managing {
		if p.busy {
			return nil
		}
		return m.loadOpenWithApps(false, "", false)
	}
	return m.closeOpenWith()
}

// openWithMove moves the cursor by delta rows, within the list on show.
func (m *Model) openWithMove(delta int) {
	p := m.openWithPicker
	n := len(p.choices)
	if p.managing {
		n = len(p.apps)
	}
	p.cursor = max(0, min(n-1, p.cursor+delta))
}

// openWithToggle shows or hides the app under the cursor in Manage apps.
func (m *Model) openWithToggle() tea.Cmd {
	p := m.openWithPicker
	if p.cursor < 0 || p.cursor >= len(p.apps) {
		return nil
	}
	a := p.apps[p.cursor]
	return m.loadOpenWithApps(true, a.ID, !a.Enabled)
}

// openWithPick does the row under the cursor (Enter), or saves it as the
// default (d).
func (m *Model) openWithPick(save bool) tea.Cmd {
	p := m.openWithPicker
	if p.cursor < 0 || p.cursor >= len(p.choices) {
		return nil
	}
	c := p.choices[p.cursor]
	if !c.Available {
		m.note = i18n.T("app.openWith.appUnavailable", "Application is unavailable")
		return nil
	}
	if save && (c.ID == "copy" || c.ID == "reveal" || c.ID == "gloss" || p.target.Kind == "") {
		m.note = i18n.T("app.openWith.noDefault", "This action cannot be a default")
		return nil
	}
	if c.ID == "copy" {
		target := p.target.Path
		m.closeOpenWith()
		m.note = i18n.T("app.note.pathCopied", "Path copied")
		return tea.SetClipboard(target)
	}
	if c.ID == "gloss" {
		path := p.target.Path
		m.closeOpenWith()
		return m.openTableInGloss(path)
	}
	return m.openWithLaunch(c.ID, save)
}

// openWithMouse answers the mouse while the chooser is open, in the body's
// cells: the wheel moves the cursor, a click on a row does what Enter does
// there (in Manage apps, what Space does), and a click outside the box does
// what Esc does. The screen beneath sees none of it.
func (m *Model) openWithMouse(msg tea.Msg) tea.Cmd {
	p := m.openWithPicker
	switch v := msg.(type) {
	case tea.MouseWheelMsg:
		if !m.openWithReady() {
			return nil
		}
		switch v.Button {
		case tea.MouseWheelUp:
			m.openWithMove(-1)
		case tea.MouseWheelDown:
			m.openWithMove(1)
		}
	case tea.MouseClickMsg:
		h := m.bodyHeight()
		box := m.openWithBox(max(1, m.width), h)
		if !image.Pt(v.X, v.Y).In(box) {
			return m.openWithBack()
		}
		if v.Button != tea.MouseLeft || !m.openWithReady() {
			return nil
		}
		// Rows start under the border, the heading and the gap beneath it,
		// and lie between the side borders.
		first, count := p.window(h)
		if i := v.Y - box.Min.Y - 3; i >= 0 && i < count && v.X > box.Min.X && v.X < box.Max.X-1 {
			p.cursor = first + i
			if p.managing {
				return m.openWithToggle()
			}
			return m.openWithPick(false)
		}
	}
	return nil
}

// switchOpenWithVerb lists the chooser's other verb for the same file.
func (m *Model) switchOpenWithVerb() tea.Cmd {
	p := m.openWithPicker
	if p.target.Directory {
		m.note = i18n.T("app.openWith.folder", "Folders cannot be edited")
		return nil
	}
	if p.target.URL != "" {
		m.note = i18n.T("app.openWith.linkOpenOnly", "Links can only be opened")
		return nil
	}
	verb := openwith.Edit
	if p.verb == openwith.Edit {
		verb = openwith.Open
	}
	p.busy = true
	m.openWithOperation++
	p.operation = m.openWithOperation
	op, generation, target, host := p.operation, p.generation, p.target, m.opts.OpenWith
	return func() tea.Msg {
		choices, err := openWithChoices(host, target, verb)
		return openWithLoaded{operation: op, generation: generation, verb: verb, target: target, choices: choices, switching: true, err: err}
	}
}

// openWithLaunch launches the chooser's app id, or saves it as the default.
// A terminal app's command goes to the editor handoff instead of finishing.
func (m *Model) openWithLaunch(id string, save bool) tea.Cmd {
	p := m.openWithPicker
	p.busy = true
	target, verb, op, generation, host := p.target, p.verb, p.operation, p.generation, m.opts.OpenWith
	return func() tea.Msg {
		var launched openwith.Launched
		var err error
		if save {
			err = host.SetDefault(target, verb, id)
		} else {
			launched, err = host.Launch(target, verb, id)
		}
		if err == nil && launched.Cmd != nil {
			return editorReady{p, launched.Cmd, target}
		}
		return openWithFinished{operation: op, generation: generation, target: target, id: id, name: launched.Name, temporary: target.Temporary, saved: save, err: err}
	}
}

// window is the first row the chooser lists, and how many, in a body h rows
// high: as many as fit, with the cursor kept near the middle.
func (p *openWithPicker) window(h int) (first, count int) {
	n := len(p.choices)
	if p.managing {
		n = len(p.apps)
	}
	rows := max(1, h-6) // The border, the heading and the gap under it.
	first = max(0, min(p.cursor-rows/2, n-rows))
	return first, min(n, first+rows) - first
}

// openWithView is the chooser as a box to lay over the screen, w by h: at
// most 60 columns of text and as many rows as fit.
func (m *Model) openWithView(w, h int) string {
	p := m.openWithPicker
	title := verbTitle(p.verb)
	if w < 24 || h < 6 {
		return ansi.Truncate(i18n.Tf("app.openWith.enlarge", "%s: enlarge terminal", title), w, "")
	}
	inner := min(60, w-4)
	header := title + " — " + safe(p.subject())
	var lines []string
	first, count := p.window(h)
	switch {
	case p.busy && len(p.choices) == 0 && !p.managing:
		header, lines = title+"…", nil
	case p.managing:
		header = i18n.T("app.openWith.manageTitle", "Manage apps — all formats")
		for i := first; i < first+count; i++ {
			a := p.apps[i]
			mark, check := "  ", "[ ] "
			if i == p.cursor {
				mark = "› "
			}
			if a.Enabled {
				check = "[x] "
			}
			lines = append(lines, mark+check+safe(appName(a.ID, a.Name)))
		}
		if len(p.apps) == 0 {
			lines = append(lines, i18n.T("app.openWith.noApps", "No installed apps to manage"))
		}
	default:
		for i := first; i < first+count; i++ {
			c := p.choices[i]
			mark := "  "
			if i == p.cursor {
				mark = "› "
			}
			label := safe(appName(c.ID, c.Name))
			if c.Default {
				label += i18n.T("app.openWith.isDefault", " (default)")
			}
			if c.Terminal {
				label += i18n.T("app.openWith.isTerminal", " (terminal)")
			}
			if !c.Available {
				label += i18n.T("app.openWith.isUnavailable", " (unavailable)")
			}
			lines = append(lines, mark+label)
		}
	}
	if p.busy && (len(p.choices) > 0 || p.managing) {
		lines = append(lines, i18n.T("app.openWith.working", "Working…"))
	}
	// As wide as the widest row, within the screen.
	width := ansi.StringWidth(header)
	for _, line := range lines {
		width = max(width, ansi.StringWidth(line))
	}
	inner = min(inner, width)
	text := m.boxText()
	box := []string{text.Bold(true).Foreground(m.palette().Accent).Render(ansi.Truncate(header, inner, "…"))}
	if len(lines) > 0 {
		box = append(box, text.Render(""))
	}
	for _, line := range lines {
		style := text
		if strings.HasPrefix(line, "› ") {
			style = text.Bold(true) // The row the cursor is on.
		}
		box = append(box, style.Render(ansi.Truncate(line, inner, "…")))
	}
	return themedBox(box, 1, m.palette())
}

// overlayOpenWith lays the chooser over the screen beneath, in the middle
// across and a third of the way down.
func (m *Model) overlayOpenWith(body string, w, h int) string {
	box := m.openWithBox(w, h)
	return overlayAt(body, m.openWithView(w, h), w, box.Min.X, box.Min.Y)
}

// openWithBox is where the chooser lies over a body w by h.
func (m *Model) openWithBox(w, h int) image.Rectangle {
	box := m.openWithView(w, h)
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	x, y := max(0, (w-bw)/2), max(0, (h-bh)/3)
	return image.Rect(x, y, x+bw, y+bh)
}

func (m *Model) openWithStatus(w int) (string, string) {
	hint := " " + i18n.T("app.openWith.openKeys", "↑/↓ choose · Enter open · Tab edit with · d default")
	if m.openWithPicker != nil && m.openWithPicker.verb == openwith.Edit {
		hint = " " + i18n.T("app.openWith.editKeys", "↑/↓ choose · Enter edit · Tab open with · d default")
	}
	if m.openWithPicker != nil && m.openWithPicker.target.URL != "" {
		hint = " " + i18n.T("app.openWith.linkKeys", "↑/↓ choose · Enter open · d default")
	}
	if _, ok := m.opts.OpenWith.(openwith.Manager); ok {
		hint += " · " + i18n.T("app.openWith.manageKey", "m manage")
	}
	hint += " · " + i18n.T("app.openWith.closeKey", "Esc close")
	if m.openWithPicker != nil && m.openWithPicker.managing {
		hint = " " + i18n.T("app.openWith.manageKeys", "↑/↓ choose · Space toggle (saved) · Enter/Esc back")
	}
	return ansi.Truncate(fmt.Sprintf(" %s", m.note), w, "…"), ansi.Truncate(hint, w, "")
}

// App management uses the existing host boundary and event loop; it never launches.
type openWithAppsLoaded struct {
	operation  int
	generation uint64
	managing   bool
	apps       []openwith.AppPreference
	choices    []openwith.Choice
	err        error
}

func (m *Model) loadOpenWithApps(managing bool, id string, enabled bool) tea.Cmd {
	p := m.openWithPicker
	host := m.opts.OpenWith
	manager, ok := host.(openwith.Manager)
	if !ok {
		return nil
	}
	p.busy = true
	m.openWithOperation++
	p.operation = m.openWithOperation
	op, generation, target, verb := p.operation, p.generation, p.target, p.verb
	return func() tea.Msg {
		v := openWithAppsLoaded{operation: op, generation: generation, managing: managing}
		if id != "" {
			v.err = manager.SetEnabled(id, enabled)
		}
		if managing {
			v.apps = manager.Apps()
		} else {
			v.choices, v.err = openWithChoices(host, target, verb)
		}
		return v
	}
}

func (m *Model) openWithAppsLoaded(v openWithAppsLoaded) tea.Cmd {
	p := m.openWithPicker
	if p == nil || p.operation != v.operation || p.generation != v.generation {
		return nil
	}
	if m.epoch != v.generation {
		return m.closeOpenWith()
	}
	p.busy = false
	if v.err != nil {
		m.note = i18n.Tf("app.openWith.manageFailed", "Manage apps: %s", safe(v.err.Error()))
	} else {
		m.note = ""
	}
	if p.managing != v.managing {
		p.cursor = 0
	}
	p.managing = v.managing
	if v.managing {
		p.apps = v.apps
	} else if v.err == nil {
		p.choices = p.listed(v.choices)
	}
	return nil
}
