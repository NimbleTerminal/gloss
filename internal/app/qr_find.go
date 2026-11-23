package app

import (
	"image"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/i18n"
	"nimbleterminal.dev/gloss/internal/qrscan"
)

// Find QR codes, in a picture's menu, reads the codes in what the picture
// shows, for a reader who cannot point a phone at the screen. It looks only
// when asked, off the event loop. What a code says came from a picture
// anyone could have made: it is shown made safe, and nothing is done with
// it until the reader picks an entry.

// qrFound is what a look at a picture found.
type qrFound struct {
	generation uint64
	codes      []qrscan.Code
	err        error
}

// findQR looks for QR codes in what p shows.
func (m *Model) findQR(p pictureItem) tea.Cmd {
	if p.shown == nil {
		return nil
	}
	shown, generation := p.shown(), m.epoch
	m.note = i18n.T("app.note.qrLooking", "Looking for QR codes…")
	return func() tea.Msg {
		if l, ok := shown.(*laterImage); ok {
			img, err := l.resolve()
			if err != nil {
				return qrFound{generation: generation, err: err}
			}
			shown = img
		}
		codes, err := qrscan.Find(shown)
		return qrFound{generation: generation, codes: codes, err: err}
	}
}

// qrFoundCodes says what was found, and opens the menu of the code, or of
// the codes, while nothing else is over the document.
func (m *Model) qrFoundCodes(v qrFound) tea.Cmd {
	if v.generation != m.epoch {
		return nil // Another document, or this one again.
	}
	switch {
	case v.err != nil:
		m.note = i18n.Tf("app.note.qrFailed", "find QR codes: %s", noteError(v.err))
		return nil
	case len(v.codes) == 0:
		m.note = i18n.T("app.note.qrNone", "No QR code found")
		return nil
	case len(v.codes) == 1:
		m.note = i18n.Tf("app.note.qrFound", "QR code: %s", plainNote(v.codes[0].Text))
	default:
		m.note = i18n.Tn("app.note.qrFoundN", "found {{.Count}} QR code", "found {{.Count}} QR codes", len(v.codes))
	}
	if m.help || m.layer != layerNone || m.screen != screenDocument || m.suspended || m.isPreview {
		return nil // The note says it; a menu would cover what the reader went to.
	}
	if len(v.codes) == 1 {
		return m.openQRCode(v.codes[0])
	}
	entries := make([]menuEntry, 0, len(v.codes))
	for _, c := range v.codes {
		entries = append(entries, menuEntry{"qr-code", plainNote(c.Text), func(m *Model) tea.Cmd { return m.openQRCode(c) }})
	}
	return m.openActions(i18n.Tn("app.actions.qrCodes", "{{.Count}} QR code", "{{.Count}} QR codes", len(v.codes)), entries, m.qrMenuAt())
}

// openQRCode opens the menu of one code: a web address's entries, as a
// link's, or else its text to copy.
func (m *Model) openQRCode(c qrscan.Code) tea.Cmd {
	return m.openActions(i18n.T("app.actions.qrCode", "QR code")+" · "+plainNote(c.Text), qrEntries(m, c.Text), m.qrMenuAt())
}

func qrEntries(m *Model, text string) []menuEntry {
	if webLink(text) != "" {
		return linkEntries(m, text, i18n.T("app.actions.openLink", "Open link"))
	}
	return []menuEntry{{"copy-text", i18n.T("app.actions.copyText", "Copy text"), func(m *Model) tea.Cmd {
		m.note = i18n.T("app.note.textCopied", "Text copied")
		return tea.SetClipboard(text)
	}}}
}

// qrMenuAt is where a code's menu opens: the middle of the body, as a
// picture's menu does from the keyboard.
func (m *Model) qrMenuAt() image.Point {
	return image.Pt(m.width/2, m.bodyHeight()/2)
}
