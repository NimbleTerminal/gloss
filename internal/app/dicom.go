package app

import (
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/document"
	"nimbleterminal.dev/gloss/internal/i18n"
	"nimbleterminal.dev/ntdicom"
	"nimbleterminal.dev/ntdicom/widget"
)

func dicomPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), document.TypeExtension("application/dicom"))
}

type dicomViewer struct{ pictureViewer }

// The owner identifies a single load, even if we revisit the same file.
type scanView struct{ model *widget.Model }
type stacksReady struct {
	owner *scanView
	model *widget.Model
	err   error
}

func (v dicomViewer) clear() tea.Cmd { v.m.scan = nil; return nil }
func (v dicomViewer) detail() string {
	s := v.m.scan
	if s == nil {
		return v.pictureViewer.detail()
	}
	if s.model == nil {
		return i18n.T("app.scan.loading", "Loading DICOM stacks…")
	}
	return s.model.Detail()
}

func (v dicomViewer) hints() keyRow {
	if v.m.scan == nil {
		return keyRow{i18n.T("app.scan.start", "v build 3D stacks"), filesKey(), zoomKey(), quitKey()}
	}
	return keyRow{i18n.T("app.scan.keys", "Drag or ←↑↓→ rotate · ,/. stack · v 3D/MIP/2D · j/k slice · </> threshold"), exportKey(), quitKey()}
}

func (v dicomViewer) key(k string) (tea.Cmd, bool) {
	m := v.m
	// The pager owns file navigation even while the widget shows a volume.
	if k == "[" || k == "]" {
		return nil, false
	}
	if s := m.scan; s != nil {
		if s.model != nil {
			if cmd, ok := s.model.Key(k); ok {
				return cmd, true
			}
		}
		return v.pictureViewer.key(k)
	}
	if k != "v" || m.loading || m.err != nil {
		return v.pictureViewer.key(k)
	}
	owner := &scanView{}
	m.scan = owner
	ctx := m.documentCtx
	var paths []string
	for _, p := range m.files {
		if dicomPath(p) {
			paths = append(paths, p)
		}
	}
	return func() tea.Msg {
		stacks, err := ntdicom.Open(ctx, paths)
		if err != nil {
			return stacksReady{owner: owner, err: err}
		}
		model, err := widget.New(stacks)
		return stacksReady{owner, model, err}
	}, true
}

func (v dicomViewer) resize() tea.Cmd {
	m := v.m
	if m.scan != nil && m.scan.model != nil {
		cw, ch := m.cellPixelSize()
		m.scan.model.SetSize(m.width, m.bodyHeight(), cw, ch)
	}
	return nil
}

func (v dicomViewer) canOrbit() bool {
	m := v.m
	return m.scan != nil && m.scan.model != nil && m.scan.model.CanOrbit() && m.layer == layerNone && m.screen == screenDocument && !m.loading && !m.help
}

// Keep accepting wheel events while a previous slice remains visible.
func (v dicomViewer) loadingMouse() tea.MouseMode {
	if len(v.m.files) > 1 {
		return tea.MouseModeCellMotion
	}
	return tea.MouseModeNone
}

func (v dicomViewer) view(w, h int) (string, tea.MouseMode, bool) {
	body, mouse, exact := v.pictureViewer.view(w, h)
	if v.canOrbit() || v.loadingMouse() == tea.MouseModeCellMotion {
		mouse = tea.MouseModeCellMotion
	}
	return body, mouse, exact
}

func (v dicomViewer) update(msg tea.Msg) tea.Cmd {
	m := v.m
	s := m.scan
	if r, ok := msg.(stacksReady); ok {
		if s != r.owner {
			return nil
		}
		if r.err != nil {
			m.scan = nil
			m.note = safe(r.err.Error())
			return nil
		}
		s.model = r.model
		m.zoom, m.panX, m.panY = 0, 0, 0
		v.resize()
		return s.model.Render()
	}
	if wheel, ok := msg.(tea.MouseWheelMsg); ok && len(m.files) > 1 {
		if wheel.Mod != 0 || m.layer != layerNone || m.screen != screenDocument || m.help || wheel.X < 0 || wheel.X >= m.width || wheel.Y < 0 || wheel.Y >= m.bodyHeight() {
			return nil
		}
		switch wheel.Button {
		case tea.MouseWheelUp:
			return m.switchFile(-1)
		case tea.MouseWheelDown:
			return m.switchFile(1)
		}
		return nil
	}
	if s == nil || s.model == nil {
		return v.pictureViewer.update(msg)
	}
	if _, mouse := msg.(tea.MouseMsg); mouse {
		if !v.canOrbit() {
			return nil
		}
		v.resize()
	}
	before := s.model.Frame()
	cmd := s.model.Update(msg)
	if frame := s.model.Frame(); frame != before {
		m.source = frame
		return tea.Batch(cmd, m.refreshImage())
	}
	return cmd
}
