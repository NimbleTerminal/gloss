package app

import (
	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/i18n"
	"nimbleterminal.dev/gloss/internal/openwith"
)

// A web link opens in the app the open-with host resolves for links, as w
// opens a file: the one d saved in Open link with…, else the system's
// browser. Every link shares that one choice, http or https. Where there is
// no open-with (the browser, --serve pages, previews) the embedding host's
// OpenLink opens it, as it always has.

// linkTarget is a web address as the open-with host takes it.
func linkTarget(address string) func() (openwith.Target, error) {
	return func() (openwith.Target, error) { return openwith.Target{URL: address, Kind: openwith.Web}, nil }
}

// appsOpenLink says address is a web link that goes through open-with.
func (m *Model) appsOpenLink(address string) bool {
	return m.opts.OpenWith != nil && !m.isPreview && webLink(address) != ""
}

// openLink opens address: a web link with the app for links, anything
// else as the host's OpenLink does.
func (m *Model) openLink(address string) tea.Cmd {
	if m.appsOpenLink(address) && m.openWithPicker == nil {
		return m.startOpenWith(false, openwith.Open, linkTarget(address))
	}
	return m.hostOpenLink(address)
}

// hostOpenLink hands address to the embedding host, which opens it in the
// system's browser.
func (m *Model) hostOpenLink(address string) tea.Cmd {
	open, generation := m.opts.OpenLink, m.epoch
	if open == nil {
		return nil
	}
	return func() tea.Msg { return linkOpened{generation, open(address)} }
}

// openLinkWith opens the chooser on a web link: the apps for links, of
// which d saves the one Open link uses.
func (m *Model) openLinkWith(address string) tea.Cmd {
	if !m.appsOpenLink(address) {
		return nil
	}
	return m.startOpenWith(true, openwith.Open, linkTarget(address))
}

// openLinkWithEntry is Open link with… for address, where open-with can.
func openLinkWithEntry(m *Model, address string) []menuEntry {
	if !m.appsOpenLink(address) {
		return nil
	}
	return []menuEntry{{"open-link-with", i18n.T("app.actions.openLinkWith", "Open link with…"), func(m *Model) tea.Cmd { return m.openLinkWith(address) }}}
}
