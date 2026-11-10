package app

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/charmbracelet/x/ansi"
	"nimbleterminal.dev/gloss/internal/document"
)

func TestMarkdownHyperlinkSurvivesViewportClipping(t *testing.T) {
	const address = "https://example.org/"
	label := strings.Repeat("X", 24)
	for _, source := range []string{
		"[" + label + "](" + address + ")",
		"- [" + label + "](" + address + ")",
		"| Link |\n| --- |\n| [" + label + "](" + address + ") |",
	} {
		for _, width := range []int{8, 16, 60} {
			t.Run(fmt.Sprintf("%d/%s", width, source[:1]), func(t *testing.T) {
				v := newMarkdownView(&document.Markdown{Source: []byte(source)}, newTerminalSession("glyph"))
				t.Cleanup(func() { collectRaw(v.close()) })
				v.layout(width, 2, 8, 16)
				count := 0
				// Every row can be the first row after scrolling; OSC state cannot depend
				// on a link opening on an earlier, now-hidden row.
				for _, line := range v.lines {
					text := line.text
					var state byte
					active := ""
					for len(text) > 0 {
						seq, w, n, next := ansi.DecodeSequence(text, state, nil)
						if n == 0 {
							t.Fatal("parser made no progress")
						}
						state = next
						text = text[n:]
						if strings.HasPrefix(seq, "\x1b]8;") {
							value := strings.TrimSuffix(strings.TrimSuffix(seq[4:], "\a"), "\x1b\\")
							if _, url, ok := strings.Cut(value, ";"); ok {
								active = url
							}
						}
						if w > 0 && strings.Contains(seq, "X") {
							count++
							if active != address {
								t.Fatalf("link lost on wrapped row %q", line.text)
							}
						}
					}
				}
				if count != len(label) {
					t.Fatalf("linked characters: %d", count)
				}
			})
		}
	}
}

func TestMarkdownLinkClicks(t *testing.T) {
	const address = "https://example.org/"
	m := searchDocument(t, "[Click here]("+address+")\n\n"+strings.Repeat("paragraph\n\n", 20))
	m.markdown.raw = false
	m.layoutMarkdown()
	opened := ""
	m.opts.OpenLink = func(s string) error { opened = s; return nil }
	x, y := -1, -1
	for row := 0; row < m.bodyHeight(); row++ {
		for col := 0; col < m.width; col++ {
			if m.linkAt(col, row) == address {
				x, y = col, row
				break
			}
		}
		if x >= 0 {
			break
		}
	}
	if x < 0 {
		t.Fatal("no link hit area")
	}
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if opened != "" {
		t.Fatal("opened on press")
	}
	_, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	drainAnimation(t, m, cmd)
	if opened != address {
		t.Fatal("click not opened", opened)
	}
	opened = ""
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: x + 1, Y: y, Button: tea.MouseLeft})
	_, cmd = m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	drainAnimation(t, m, cmd)
	if opened != "" {
		t.Fatal("drag activated link")
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if m.markdown.offset == 0 {
		t.Fatal("lost wheel scrolling")
	}
	m.markdown.offset = 0
	for _, hidden := range []string{"help", "source", "overlay", "loading"} {
		switch hidden {
		case "help":
			m.help = true
		case "source":
			m.markdown.raw = true
		case "overlay":
			m.layer = layerInfo
		case "loading":
			m.loading = true
		}
		if m.linkAt(x, y) != "" {
			t.Fatal("active hidden link", hidden)
		}
		m.help = false
		m.markdown.raw = false
		m.layer = layerNone
		m.loading = false
	}
}

func TestOSCLinkCellsAndSchemes(t *testing.T) {
	const address = "https://example.org/"
	text := "a" + ansi.SetHyperlink(address) + "界e\u0301" + ansi.ResetHyperlink() + "z"
	for x := 0; x < 5; x++ {
		got := oscLinkAt(text, x)
		want := ""
		if x >= 1 && x < 4 {
			want = address
		}
		if got != want {
			t.Fatalf("cell %d: %q", x, got)
		}
	}
	for _, address := range []string{"javascript:alert(1)", "file:///tmp/a", "https://", "../readme.md", "https://example.org/\n", "https://user:secret@example.org/"} {
		if webLink(address) != "" {
			t.Fatal("unsafe/non-web scheme accepted", address)
		}
	}
}

func TestLinkedMarkdownImageClick(t *testing.T) {
	const address = "https://example.org/"
	m := searchDocument(t, "")
	m.markdown = newMarkdownView(&document.Markdown{Source: []byte("[![picture](local.png)](" + address + ")"), Images: []document.MarkdownImage{{Image: image.NewRGBA(image.Rect(0, 0, 4, 2))}}}, newTerminalSession("glyph"))
	m.layoutMarkdown()
	found := false
	for y, line := range m.markdown.lines {
		if line.image >= 0 && y < m.bodyHeight() {
			found = true
			if got := m.linkAt(0, y); got != address {
				t.Fatal("linked figure", got)
			}
		}
	}
	if !found {
		t.Fatal("no figure")
	}
}

func TestTypesetLinkHitGeometry(t *testing.T) {
	const address = "https://example.org/"
	m := New(Options{Files: []string{"doc.md"}, Render: "glyph", Settings: document.Settings{Typeset: true}})
	defer m.Close()
	m.width, m.height = 40, 12
	m.kind = "markdown"
	m.typeset = &document.Markdown{}
	m.typesetWidth = m.typesetMeasure()
	v := m.typesetViewport()
	v.Height = document.TypesetZoomSize(v.Height, v.Zoom)
	m.typesetShown = &v
	m.typesetTheme = m.theme
	m.source = image.NewRGBA(image.Rect(0, 0, 320, 160))
	m.typesetLinks = []document.TypesetLink{{Rect: image.Rect(40, 16, 80, 48), URL: address}}
	if got := m.linkAt(6, 1); got != address {
		t.Fatal("link pixel mapping", got)
	}
	if m.linkAt(0, 0) != "" {
		t.Fatal("outside link")
	}
	pending := m.showStill(m.source)
	if m.linkAt(6, 1) != "" {
		t.Fatal("pending image used new hit regions")
	}
	drainAnimation(t, m, pending)
	m.typesetTop++
	if m.linkAt(6, 1) != "" {
		t.Fatal("stale viewport hit")
	}
}

func TestTypesetLinkHover(t *testing.T) {
	const address = "https://example.org/"
	m := New(Options{Files: []string{"doc.md"}, Render: "glyph", Settings: document.Settings{Typeset: true}})
	defer m.Close()
	m.width, m.height = 40, 12
	m.kind = "markdown"
	m.typeset = &document.Markdown{}
	m.typesetWidth = m.typesetMeasure()
	v := m.typesetViewport()
	v.Height = document.TypesetZoomSize(v.Height, v.Zoom)
	m.typesetShown, m.typesetTheme = &v, m.theme
	m.source = image.NewRGBA(image.Rect(0, 0, 320, 160))
	m.typesetLinks = []document.TypesetLink{{Rect: image.Rect(40, 16, 80, 48), URL: address}}
	if m.View().MouseMode != tea.MouseModeAllMotion {
		t.Fatal("typeset links need hover events")
	}
	hover := tea.MouseMotionMsg{X: 6, Y: 1, Button: tea.MouseNone}
	preview := func() bool {
		bar, _ := m.documentStatus(m.width, m.bodyHeight())
		return strings.Contains(ansi.Strip(bar), "Link: "+address)
	}
	m.Update(hover)
	if !preview() {
		t.Fatal("missing preview without browser opener")
	}
	m.Update(tea.MouseMotionMsg{X: 0, Y: 0})
	if preview() {
		t.Fatal("preview remained outside link")
	}
	for _, msg := range []tea.Msg{
		tea.MouseWheelMsg{Button: tea.MouseWheelDown}, tea.KeyPressMsg{Code: 'j'},
		tea.WindowSizeMsg{Width: 40, Height: 12}, tea.BlurMsg{},
		tea.MouseMotionMsg{X: 6, Y: 1, Button: tea.MouseLeft},
	} {
		m.linkMouse(hover)
		m.linkMouse(msg)
		if preview() {
			t.Fatalf("preview survived %T", msg)
		}
	}
	m.linkMouse(hover)
	pending := m.showStill(m.source)
	if preview() {
		t.Fatal("preview used pending image regions")
	}
	drainAnimation(t, m, pending)
	m.help = true
	if preview() || m.View().MouseMode == tea.MouseModeAllMotion {
		t.Fatal("hover active under help")
	}
	m.help = false
	m.typeset = nil
	if preview() || m.View().MouseMode == tea.MouseModeAllMotion {
		t.Fatal("hover active outside typeset")
	}
}

func TestMarkdownLinkPromptOffsetAndHostBoundary(t *testing.T) {
	const address = "https://example.org/"
	m := searchDocument(t, "[link]("+address+")")
	m.opts.Prompt = "Choose a link"
	m.opts.PromptTop = true
	m.markdown.raw = false
	m.layoutMarkdown()
	x, y := -1, -1
	for row := 0; row < m.bodyHeight(); row++ {
		for col := 0; col < m.width; col++ {
			if m.linkAt(col, row) == address {
				x, y = col, row
				break
			}
		}
		if x >= 0 {
			break
		}
	}
	if x < 0 {
		t.Fatal("link missing")
	}
	if _, handled := m.linkMouse(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}); handled {
		t.Fatal("host without opener captured click")
	}
	count := 0
	m.opts.OpenLink = func(string) error { count++; return fmt.Errorf("browser unavailable") }
	top := m.promptHeight()
	m.Update(tea.MouseClickMsg{X: x, Y: y + top, Button: tea.MouseLeft})
	_, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y + top, Button: tea.MouseLeft})
	drainAnimation(t, m, cmd)
	if count != 1 || !strings.Contains(m.note, "browser unavailable") {
		t.Fatalf("prompt/open failure: %d %q", count, m.note)
	}
}

// Quitting turns mouse reporting off and waits before giving the terminal
// back, dropping what the pointer still reports, so no report is left for
// the shell to show at its prompt.
func TestQuittingSettlesTheMouse(t *testing.T) {
	m := New(Options{Files: []string{"doc.md"}, Render: "glyph", Settings: document.Settings{Typeset: true}})
	defer m.Close()
	m.width, m.height = 40, 12
	m.kind = "markdown"
	m.typeset = &document.Markdown{}
	m.typesetWidth = m.typesetMeasure()
	v := m.typesetViewport()
	v.Height = document.TypesetZoomSize(v.Height, v.Zoom)
	m.typesetShown, m.typesetTheme = &v, m.theme
	m.source = image.NewRGBA(image.Rect(0, 0, 320, 160))
	m.typesetLinks = []document.TypesetLink{{Rect: image.Rect(40, 16, 80, 48), URL: "https://example.org/"}}
	if _, cmd := m.Update(press("q")); cmd == nil {
		t.Fatal("q did not quit")
	}
	if mode := m.View().MouseMode; mode != tea.MouseModeNone {
		t.Fatalf("mouse mode %v while quitting", mode)
	}
	if _, cmd := m.Update(tea.MouseMotionMsg{X: 6, Y: 1, Button: tea.MouseNone}); cmd != nil || m.typesetHover != nil {
		t.Fatal("a report after quitting was acted on")
	}
	if _, cmd := m.Update(press("q")); cmd != nil {
		t.Fatal("a second q quit again")
	}
	start := time.Now()
	if settleMouse() != nil || time.Since(start) < mouseSettle {
		t.Fatal("the settle did not wait")
	}
}

func TestFileLinkOpensInGlossAndEnforcesSecurityBoundaries(t *testing.T) {
	dir := t.TempDir()
	codePath := filepath.Join(dir, "sample.go")
	var code strings.Builder
	code.WriteString("package sample\n\n")
	for i := 3; i <= 40; i++ {
		fmt.Fprintf(&code, "// line %d\n", i)
	}
	if err := os.WriteFile(codePath, []byte(code.String()), 0600); err != nil {
		t.Fatal(err)
	}
	fileURL := "file://" + filepath.ToSlash(codePath) + "#L25-L30"
	docPath := filepath.Join(dir, "report.md")
	docSource := "[Open sample](" + fileURL + ")\n\n" + strings.Repeat("paragraph\n\n", 20)
	if err := os.WriteFile(docPath, []byte(docSource), 0600); err != nil {
		t.Fatal(err)
	}

	m := New(Options{
		Files: []string{docPath},
		Pick:  true, Host: Host{OpenLink: func(s string) error {
			t.Fatalf("file:// URL was delegated to OS OpenLink: %q", s)
			return nil
		}},
	})
	defer m.Close()
	m.width, m.height = 80, 12
	drainAnimation(t, m, m.Init())
	m.markdown.offset = 2

	// Menu entries offer Open in gloss and Copy address, never OS Open.
	if got := strings.Join(entryLabels(linkEntries(m, fileURL, "Open")), ", "); got != "Open in gloss, Copy address" {
		t.Fatalf("linkEntries(%q) = %q", fileURL, got)
	}

	// Browser/serve hosts (FilesFS != nil) and previews cannot open host file:// links.
	m.opts.FilesFS = fstest.MapFS{}
	if m.canOpenFileLink(fileURL) || m.allowedLink(fileURL) != "" {
		t.Fatal("FilesFS host allowed file:// link")
	}
	if got := strings.Join(entryLabels(linkEntries(m, fileURL, "Open")), ", "); got != "Copy address" {
		t.Fatalf("FilesFS linkEntries = %q", got)
	}
	m.opts.FilesFS = nil

	// Remote file:// hosts are rejected.
	if m.canOpenFileLink("file://evil.example/etc/passwd") {
		t.Fatal("remote file:// host accepted")
	}

	// Clicking the file:// link opens sample.go inside gloss at line 25.
	m.markdown.offset = 0
	x, y := -1, -1
	for row := 0; row < m.bodyHeight(); row++ {
		for col := 0; col < m.width; col++ {
			if m.linkAt(col, row) == fileURL {
				x, y = col, row
				break
			}
		}
		if x >= 0 {
			break
		}
	}
	if x < 0 {
		t.Fatal("no file:// link hit area")
	}
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	_, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	drainAnimation(t, m, cmd)

	if m.index != 1 || filepath.Base(m.files[m.index]) != "sample.go" {
		t.Fatalf("did not switch to sample.go: index=%d files=%v note=%q", m.index, m.files, m.note)
	}
	if m.markdown == nil || m.markdown.lines[m.markdown.offset].line != 25 {
		t.Fatalf("did not jump to line 25: offset=%d line=%d", m.markdown.offset, m.markdown.lines[m.markdown.offset].line)
	}
	if !m.isFetched() || len(m.Fetched()) != 0 {
		t.Fatalf("local file:// link should be closable via Esc but never listed in Fetched() for deletion: isFetched=%v Fetched=%v", m.isFetched(), m.Fetched())
	}
	if m.picking() != "" || len(m.added) != 0 {
		t.Fatalf("local file:// link from document must not auto-pick: picking=%q added=%v", m.picking(), m.added)
	}

	// Pressing Esc closes sample.go without deleting it from disk and returns to report.md.
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	drainAnimation(t, m, cmd)
	if m.index != 0 || len(m.files) != 1 {
		t.Fatalf("Esc did not return to report.md: index=%d files=%v", m.index, m.files)
	}
	if _, err := os.Stat(codePath); err != nil {
		t.Fatalf("sample.go was removed from disk on Esc: %v", err)
	}
}
