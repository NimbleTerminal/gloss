//go:build !js

package app

import (
	"image"
	"image/color"
	"image/draw"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/gloss/internal/qrscan"
	"nimbleterminal.dev/ntqrcode/qrcode"
)

// qrPicture is a white picture holding a code for each of texts, side by side.
func qrPicture(t *testing.T, texts ...string) image.Image {
	t.Helper()
	var codes []image.Image
	w, h := 0, 0
	for _, text := range texts {
		c, err := qrcode.Encode(text, qrcode.Options{})
		if err != nil {
			t.Fatal(err)
		}
		img, err := c.Image(6)
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, img)
		w, h = w+img.Bounds().Dx()+40, max(h, img.Bounds().Dy())
	}
	out := image.NewRGBA(image.Rect(0, 0, max(w, 64), max(h, 40)))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	x := 0
	for _, img := range codes {
		draw.Draw(out, img.Bounds().Add(image.Pt(x, 0)), img, img.Bounds().Min, draw.Src)
		x += img.Bounds().Dx() + 40
	}
	return out
}

// findQRFrom opens the picture's menu and picks Find QR codes, running the
// look to its end.
func findQRFrom(t *testing.T, m *Model) {
	t.Helper()
	send(m, press("a"))
	if m.layer != layerActions {
		t.Fatalf("a: no menu")
	}
	for i, e := range m.actions.entries {
		if e.id == "find-qr" {
			m.actions.cursor = i
			send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
			return
		}
	}
	t.Fatalf("no Find QR codes in %q", labels(m.actions.entries))
}

func TestFindQRCodeOffersTheLink(t *testing.T) {
	m := loaded(t, "photos/landscape.png")
	m.opts.OpenLink = func(string) error { return nil }
	m.source = qrPicture(t, "https://example.com/menu")
	findQRFrom(t, m)
	if m.note != "QR code: https://example.com/menu" {
		t.Fatalf("note = %q", m.note)
	}
	if m.layer != layerActions || !strings.Contains(m.actions.title, "https://example.com/menu") {
		t.Fatalf("no code menu: layer=%v actions=%+v", m.layer, m.actions)
	}
	if got := entryIDs(m.actions.entries); !reflect.DeepEqual(got, []string{"open-link", "copy-address"}) {
		t.Fatalf("entries = %q", got)
	}
}

func TestFindQRCodeCopiesText(t *testing.T) {
	m := loaded(t, "photos/landscape.png")
	m.source = qrPicture(t, "WIFI:S:home;T:WPA;P:secret;;")
	findQRFrom(t, m)
	if got := entryIDs(m.actions.entries); !reflect.DeepEqual(got, []string{"copy-text"}) {
		t.Fatalf("entries = %q", got)
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || m.note != "Text copied" || m.layer != layerNone {
		t.Fatalf("copy: cmd=%v note=%q layer=%v", cmd != nil, m.note, m.layer)
	}
}

func TestFindSeveralQRCodesListsThem(t *testing.T) {
	m := loaded(t, "photos/landscape.png")
	m.source = qrPicture(t, "one", "two")
	findQRFrom(t, m)
	if m.note != "found 2 QR codes" || m.layer != layerActions || m.actions.title != "2 QR codes" {
		t.Fatalf("note=%q layer=%v actions=%+v", m.note, m.layer, m.actions)
	}
	got := labels(m.actions.entries)
	if len(got) != 2 || !(got[0] == "one" && got[1] == "two" || got[0] == "two" && got[1] == "one") {
		t.Fatalf("entries = %q", got)
	}
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.layer != layerActions || !strings.HasSuffix(m.actions.title, got[0]) {
		t.Fatalf("picking a code: actions=%+v", m.actions)
	}
}

func TestFindQRCodeNoneFound(t *testing.T) {
	m := loaded(t, "photos/landscape.png")
	findQRFrom(t, m)
	if m.note != "No QR code found" || m.layer != layerNone {
		t.Fatalf("note=%q layer=%v", m.note, m.layer)
	}
}

// A look that ends after the document changed says nothing; one that ends
// under help leaves its note but no menu.
func TestFindQRCodeLateAnswers(t *testing.T) {
	codes := []qrscan.Code{{Text: "late"}}
	m := loaded(t, "photos/landscape.png")
	m.note = ""
	send(m, qrFound{generation: m.epoch + 1, codes: codes})
	if m.note != "" || m.layer != layerNone {
		t.Fatalf("a stale look: note=%q layer=%v", m.note, m.layer)
	}
	m.help = true
	send(m, qrFound{generation: m.epoch, codes: codes})
	if m.note != "QR code: late" || m.layer != layerNone {
		t.Fatalf("under help: note=%q layer=%v", m.note, m.layer)
	}
}

// What a code says reaches the screen without its escapes.
func TestFindQRCodeTextIsSafe(t *testing.T) {
	m := loaded(t, "photos/landscape.png")
	send(m, qrFound{generation: m.epoch, codes: []qrscan.Code{{Text: "a\x1b]2;owned\a\nb"}}})
	if strings.ContainsAny(m.note, "\x1b\a\n") || strings.ContainsAny(m.actions.title, "\x1b\a\n") {
		t.Fatalf("note=%q title=%q", m.note, m.actions.title)
	}
	if view := sgr.ReplaceAllString(m.View().Content, ""); strings.Contains(view, "\x1b]") || strings.Contains(view, "\a") {
		t.Fatalf("the code put an escape in the view: %q", view)
	}
}

// In the browser, with no apps and no clipboard for pictures, a picture
// still has Find QR codes, and a web address in a code can be copied.
func TestFindQRCodeInTheBrowser(t *testing.T) {
	m := loaded(t, "photos/landscape.png")
	m.opts.FilesFS = fstest.MapFS{}
	m.source = qrPicture(t, "https://example.com/")
	findQRFrom(t, m)
	if got := entryIDs(m.actions.entries); !reflect.DeepEqual(got, []string{"copy-address"}) {
		t.Fatalf("entries = %q", got)
	}
}
