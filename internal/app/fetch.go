package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/document"
	"nimbleterminal.dev/gloss/internal/i18n"
)

type fetchResult struct {
	address, path string
	err           error
}

type fileLinkResult struct {
	generation uint64
	path       string
	line       int
	err        error
}

// A file opened from another document, a fetched address, a local file://
// link or a Markdown table, which Escape closes, returning to where it was opened.
type fetchedDoc struct {
	path       string
	table      bool          // A Markdown table's CSV: the viewer's own, never handed over or picked.
	local      bool          // A local file opened from a file:// link: never removed on close or exit, never auto-picked.
	keepInList bool          // Already in m.files before the link opened it; Esc keeps it in the list.
	from       int           // The document's place in the file list.
	sheet      *sheetView    // The sheet as it was, cursor included.
	markdown   *markdownView // The Markdown text view as it was: source or rendered, scrolled.
	typesetTop int           // The typeset page's top, when it was one.
	focus      int           // 1 + the item focused on a Markdown page; 0 for none.
}

// Fetched lists the temporary files opened from other documents this session
// (downloads and tables' CSVs), for the caller to remove when gloss is done,
// unless they were picked. Local files opened via file:// links are never listed.
func (m *Model) Fetched() []string {
	paths := make([]string, 0, len(m.fetched))
	for _, f := range m.fetched {
		if !f.local {
			paths = append(paths, f.path)
		}
	}
	return paths
}

// localLinkFile says path was added to the session by following a file://
// link inside a document, not given by the user.
func (m *Model) localLinkFile(path string) bool {
	return slices.ContainsFunc(m.fetched, func(f fetchedDoc) bool { return f.local && !f.keepInList && f.path == path })
}

// openFileLink probes and opens a local file:// link inside gloss, never
// delegating to the OS browser or launcher.
func (m *Model) openFileLink(address string) tea.Cmd {
	if !m.canOpenFileLink(address) {
		return nil
	}
	path, line, ok := document.FileURL(address)
	if !ok {
		return nil
	}
	forced, accept, strict, generation := m.settings.Type, m.opts.Accept, m.opts.StrictMode, m.epoch
	return func() tea.Msg {
		full, err := filepath.Abs(path)
		if err == nil {
			path = full
			_, err = document.Probe(path, forced, strict)
		}
		if err == nil {
			err = accept.CheckFile(nil, path, strict)
		}
		return fileLinkResult{generation: generation, path: path, line: line, err: err}
	}
}

func (m *Model) fileLinkOpened(r fileLinkResult) tea.Cmd {
	if r.generation != m.epoch {
		return nil
	}
	if r.err != nil {
		m.note = safe(filepath.Base(r.path)) + ": " + safe(document.SkipReason(r.err))
		return nil
	}
	path := r.path
	idx := m.fileIndex(path)
	if idx >= 0 {
		path = m.files[idx]
	}
	f := fetchedDoc{path: path, local: true, keepInList: idx >= 0, from: m.index, sheet: m.sheet, typesetTop: m.typesetTop, focus: m.focusedItem() + 1}
	if v := m.markdown; v != nil {
		f.markdown = &markdownView{raw: v.raw, offset: v.offset, left: v.left}
	}
	m.fetched = append(m.fetched, f)
	return m.addDropped(dropResult{files: []string{path}, line: r.line})
}

// open fetches the address under the cursor and shows what it names.
// Nothing is fetched unless --fetch allowed it.
func (m *Model) open(address string) tea.Cmd {
	if m.opts.Fetch == nil {
		m.note = i18n.T("app.note.fetchNeeded", "run with --fetch to open addresses")
		return nil
	}
	if m.fetching {
		m.note = i18n.T("app.note.fetchBusy", "a document is already being fetched")
		return nil
	}
	m.fetching = true
	fetch := m.opts.Fetch
	m.note = i18n.Tf("app.note.fetching", "fetching %s", safe(address))
	return func() tea.Msg {
		path, err := fetch(address)
		return fetchResult{address: address, path: path, err: err}
	}
}

func (m *Model) fetchedFile(r fetchResult) tea.Cmd {
	m.fetching = false
	if r.err == nil {
		r.err = m.opts.Accept.CheckFile(m.opts.FilesFS, r.path, m.opts.StrictMode)
		if r.err != nil && m.opts.FilesFS == nil {
			os.Remove(r.path)
		}
	}
	if r.err != nil {
		m.note = i18n.Tf("app.note.fetchFailed", "fetch failed: %s", safe(r.err.Error()))
		return nil
	}
	m.fetched = append(m.fetched, fetchedDoc{path: r.path, from: m.index, sheet: m.sheet})
	m.note = i18n.Tf("app.note.fetched", "fetched %s", safe(filepath.Base(r.path)))
	return m.addDropped(dropResult{files: []string{r.path}})
}

// linkSaved is a linked file downloaded and kept, under the name given.
type linkSaved struct {
	address, name string
	err           error
}

// saveLink downloads what address names and keeps it as an export is kept:
// in the working directory, numbered rather than over another file.
// Nothing is fetched unless --fetch allowed it.
func (m *Model) saveLink(address string) tea.Cmd {
	if m.opts.Fetch == nil {
		m.note = i18n.T("app.note.saveLinkNeeded", "run with --fetch to save linked files")
		return nil
	}
	if m.fetching {
		m.note = i18n.T("app.note.fetchBusy", "a document is already being fetched")
		return nil
	}
	m.fetching = true
	fetch, accept, files, save, strict := m.opts.Fetch, m.opts.Accept, m.opts.FilesFS, m.opts.Save, m.opts.StrictMode
	if save == nil {
		save = func(name string, data []byte) (string, error) { return saveFile(".", name, data) }
	}
	m.note = i18n.Tf("app.note.downloading", "downloading %s", safe(address))
	return func() tea.Msg {
		path, err := fetch(address)
		if err != nil {
			return linkSaved{address: address, err: err}
		}
		// The download is only on its way to the copy kept.
		if files == nil {
			defer os.Remove(path)
		}
		if err := accept.CheckFile(files, path, strict); err != nil {
			return linkSaved{address: address, err: err}
		}
		var data []byte
		if files != nil {
			data, err = fs.ReadFile(files, path)
		} else {
			data, err = os.ReadFile(path)
		}
		if err != nil {
			return linkSaved{address: address, err: err}
		}
		name, err := save(filepath.Base(path), data)
		return linkSaved{address: address, name: name, err: err}
	}
}

func (m *Model) linkSavedNote(r linkSaved) {
	m.fetching = false
	if r.err != nil {
		m.note = i18n.Tf("app.note.saveFailed", "save failed: %s", safe(r.err.Error()))
		return
	}
	m.note = i18n.Tf("app.note.saved", "saved %s", safe(r.name))
}

// isFetched says whether the file on screen came from a cell.
func (m *Model) isFetched() bool {
	return m.screen == screenDocument && m.index < len(m.files) && slices.ContainsFunc(m.fetched, func(f fetchedDoc) bool { return f.path == m.files[m.index] })
}

// closeFetched drops the fetched file on screen, from the list and from
// disk when temporary, and returns to where it was opened from.
func (m *Model) closeFetched() (tea.Cmd, bool) {
	if !m.isFetched() {
		return nil, false
	}
	i := -1
	for j := len(m.fetched) - 1; j >= 0; j-- {
		if m.fetched[j].path == m.files[m.index] {
			i = j
			break
		}
	}
	f := m.fetched[i]
	m.fetched = slices.Delete(m.fetched, i, i+1)
	if !f.local {
		m.added = slices.DeleteFunc(m.added, func(p string) bool { return p == f.path })
		os.Remove(f.path)
	}
	if !f.keepInList {
		m.files = slices.Delete(m.files, m.index, m.index+1)
		for j := range m.fetched {
			if m.fetched[j].from > m.index {
				m.fetched[j].from--
			}
		}
	}
	m.savedSheet = f.sheet
	m.note = i18n.Tf("app.note.closed", "closed %s", safe(filepath.Base(f.path)))
	return m.showRestoring(max(0, min(f.from, len(m.files)-1)), func() {
		m.savedMarkdown, m.savedFocus, m.typesetTop = f.markdown, f.focus, f.typesetTop
	}), true
}
