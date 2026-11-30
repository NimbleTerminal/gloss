//go:build !js

package app

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/openwith"
	"nimbleterminal.dev/ntopenwith"
)

const linkAddress = "https://example.com/menu"

// linkMenu is the menu of a QR code holding linkAddress, in a viewer whose
// host opens links into opened and, when h is not nil, has h's open-with.
func linkMenu(t *testing.T, h openwith.Host, opened *[]string) *Model {
	t.Helper()
	m := loaded(t, "photos/landscape.png")
	m.opts.OpenLink = func(s string) error { *opened = append(*opened, s); return nil }
	if h != nil {
		m.opts.OpenWith = h
	}
	m.source = qrPicture(t, linkAddress)
	findQRFrom(t, m)
	return m
}

// chooseEntry does the open menu's entry id.
func chooseEntry(t *testing.T, m *Model, id string) {
	t.Helper()
	for i, e := range m.actions.entries {
		if e.id == id {
			m.actions.cursor = i
			send(m, enter)
			return
		}
	}
	t.Fatalf("no %s in %q", id, entryIDs(m.actions.entries))
}

// Open link with… lists the apps for links, saves one for them all with d,
// and opens the link in the one chosen.
func TestOpenLinkWithChoosesTheApp(t *testing.T) {
	h := &fakeOpenHost{launch: &openwith.Launched{Name: "Browser"}}
	var opened []string
	m := linkMenu(t, h, &opened)
	if got := entryIDs(m.actions.entries); !reflect.DeepEqual(got, []string{"open-link", "open-link-with", "copy-address"}) {
		t.Fatalf("entries %q", got)
	}
	if got := entryLabels(m.actions.entries)[1]; got != "Open link with…" {
		t.Fatalf("label %q", got)
	}
	chooseEntry(t, m, "open-link-with")
	if p := m.openWithPicker; m.layer != layerOpenWith || p == nil || p.target.URL != linkAddress || p.target.Kind != openwith.Web || p.verb != openwith.Open {
		t.Fatalf("chooser: layer %v picker %+v note %q", m.layer, m.openWithPicker, m.note)
	}
	view := m.View().Content
	for _, want := range []string{"Open with — " + linkAddress, "System default (default)", "Browser"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Copy path") || strings.Contains(view, "Reveal") {
		t.Fatalf("a link offered a file's rows:\n%s", view)
	}
	if _, hint := m.openWithStatus(200); strings.Contains(hint, "Tab") || !strings.Contains(hint, "d default") {
		t.Fatalf("hint %q", hint)
	}

	send(m, tab)
	if m.note != "Links can only be opened" || m.openWithPicker.verb != openwith.Open || m.layer != layerOpenWith {
		t.Fatalf("Tab: note %q verb %v", m.note, m.openWithPicker.verb)
	}

	send(m, tea.KeyPressMsg{Code: tea.KeyDown}, press("d"))
	if h.saved != "web:open:browser" || m.note != "Default saved for web links" || !strings.Contains(m.View().Content, "Browser (default)") {
		t.Fatalf("d: saved %q note %q", h.saved, m.note)
	}

	send(m, enter)
	last := len(h.launched) - 1
	if last < 0 || h.launched[last].URL != linkAddress || h.ids[last] != "browser" || h.verbs[last] != openwith.Open {
		t.Fatalf("launched %+v %v", h.launched, h.ids)
	}
	if m.note != "Opened in Browser" || m.layer != layerNone || m.openWithPicker != nil || len(opened) != 0 {
		t.Fatalf("after launch: note %q layer %v opened %v", m.note, m.layer, opened)
	}
}

// Open link goes to the app the open-with host resolves for links: the one
// saved with d, else the system's browser.
func TestOpenLinkUsesTheAppForLinks(t *testing.T) {
	h := &fakeOpenHost{launch: &openwith.Launched{Name: "Browser"}}
	var opened []string
	m := linkMenu(t, h, &opened)
	chooseEntry(t, m, "open-link")
	if len(h.launched) != 1 || h.launched[0].URL != linkAddress || h.launched[0].Kind != openwith.Web || h.ids[0] != "" || h.verbs[0] != openwith.Open {
		t.Fatalf("launched %+v %v %v", h.launched, h.ids, h.verbs)
	}
	if len(opened) != 0 || m.note != "Opened in Browser" || m.layer != layerNone || m.openWithPicker != nil {
		t.Fatalf("opened %v note %q layer %v", opened, m.note, m.layer)
	}
}

// Without open-with, as in the browser or on a --serve page, links are the
// embedding host's to open, and there is no Open link with….
func TestOpenLinkWithoutOpenWithIsTheHosts(t *testing.T) {
	var opened []string
	m := linkMenu(t, nil, &opened)
	if got := entryIDs(m.actions.entries); !reflect.DeepEqual(got, []string{"open-link", "copy-address"}) {
		t.Fatalf("entries %q", got)
	}
	chooseEntry(t, m, "open-link")
	if !reflect.DeepEqual(opened, []string{linkAddress}) {
		t.Fatalf("opened %v", opened)
	}
}

// When the system offers nothing for links, Open link still opens them the
// way it always has, rather than an empty chooser.
func TestOpenLinkFallsBackWhenNothingIsOffered(t *testing.T) {
	h := &fakeOpenHost{noLinks: true, launchErr: map[openwith.Verb]error{openwith.Open: fmt.Errorf("%s: %w", linkAddress, ntopenwith.ErrChoose)}}
	var opened []string
	m := linkMenu(t, h, &opened)
	chooseEntry(t, m, "open-link")
	if !reflect.DeepEqual(opened, []string{linkAddress}) || m.layer != layerNone || m.openWithPicker != nil {
		t.Fatalf("opened %v layer %v picker %+v", opened, m.layer, m.openWithPicker)
	}
}

// A link that fails to open says so as a link, not as Open with.
func TestOpenLinkFailureIsALinksNote(t *testing.T) {
	h := &fakeOpenHost{launchErr: map[openwith.Verb]error{openwith.Open: errors.New("no browser")}}
	var opened []string
	m := linkMenu(t, h, &opened)
	chooseEntry(t, m, "open-link")
	if m.note != "open link: no browser" || len(opened) != 0 {
		t.Fatalf("note %q opened %v", m.note, opened)
	}
}

// A click on a web link in a document opens it as the menu's Open link does.
func TestLinkClickUsesTheAppForLinks(t *testing.T) {
	const address = "https://example.org/"
	m := searchDocument(t, "[Click here]("+address+")\n\n"+strings.Repeat("paragraph\n\n", 20))
	m.markdown.raw = false
	m.layoutMarkdown()
	var opened []string
	m.opts.OpenLink = func(s string) error { opened = append(opened, s); return nil }
	h := &fakeOpenHost{launch: &openwith.Launched{Name: "Browser"}}
	m.opts.OpenWith = h
	x, y := -1, -1
	for row := 0; row < m.bodyHeight() && x < 0; row++ {
		for col := 0; col < m.width; col++ {
			if m.linkAt(col, row) == address {
				x, y = col, row
				break
			}
		}
	}
	if x < 0 {
		t.Fatal("no link hit area")
	}
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	_, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	pump(m, cmd, 0)
	if len(h.launched) != 1 || h.launched[0].URL != address || len(opened) != 0 {
		t.Fatalf("launched %+v opened %v", h.launched, opened)
	}
}

// An address cell offers Open link with… after Open in browser, which goes to
// the app for links too.
func TestAddressCellOpensWithTheAppForLinks(t *testing.T) {
	m := addressSheet(t)
	var opened []string
	m.opts.OpenLink = func(s string) error { opened = append(opened, s); return nil }
	h := &fakeOpenHost{launch: &openwith.Launched{Name: "Browser"}}
	m.opts.OpenWith = h
	if got := strings.Join(labels(m.cellEntries()), ", "); got != "Copy value, Copy row, Open in browser, Open link with…, Show QR" {
		t.Fatalf("entries: %s", got)
	}
	for _, e := range m.cellEntries() {
		if e.id == "open-browser" {
			pump(m, e.do(m), 0)
		}
	}
	if len(h.launched) != 1 || h.launched[0].URL != "https://e.org/" || len(opened) != 0 {
		t.Fatalf("launched %+v opened %v", h.launched, opened)
	}
}

// A preview opens nothing with apps, so its links offer no Open link with….
func TestPreviewLinksHaveNoOpenLinkWith(t *testing.T) {
	m := loaded(t, "photos/landscape.png")
	m.opts.OpenLink = func(string) error { return nil }
	m.opts.OpenWith = &fakeOpenHost{}
	m.isPreview = true
	for _, id := range entryIDs(linkEntries(m, linkAddress, "Open link")) {
		if id == "open-link-with" {
			t.Fatal("a preview offered Open link with…")
		}
	}
}
