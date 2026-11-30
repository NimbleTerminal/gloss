//go:build !js

package openwith

import (
	"errors"
	"slices"
	"testing"

	"nimbleterminal.dev/ntopenwith"
)

// A web address is asked about as itself, under the web kind, whatever its
// scheme says, and it has no Reveal and nothing to edit.
func TestLinkChoicesAskAboutTheAddress(t *testing.T) {
	src := newFake()
	h := NewHost(src, ntopenwith.Preferences{}, (&recorder{}).save)
	link := Target{URL: "http://example.com/a?b=1&c=|"}
	choices, err := h.Choices(link, Open)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(choices); !slices.Equal(got, []string{"system", "viewer"}) {
		t.Fatalf("choices %v", got)
	}
	if asked := src.asked[len(src.asked)-1]; asked.URL != link.URL || asked.Kind != Web || asked.Path != "" || asked.Ext != "" {
		t.Fatalf("asked %+v", asked)
	}
	if choices, err := h.Choices(link, Edit); err != nil || len(choices) != 0 {
		t.Fatalf("edit: %v %v", ids(choices), err)
	}
}

// d saves one app for every web address, http or https, and a plain open
// then uses it.
func TestLinkDefaultIsSavedForTheWebKind(t *testing.T) {
	rec := &recorder{}
	src := newFake()
	h := NewHost(src, ntopenwith.Preferences{}, rec.save)
	if err := h.SetDefault(Target{URL: "https://example.com/", Kind: Web}, Open, "viewer"); err != nil {
		t.Fatal(err)
	}
	if len(rec.saved) != 1 || rec.saved[0].Default(Open, Web) != "viewer" {
		t.Fatalf("%+v", rec.saved)
	}
	launched, err := h.Launch(Target{URL: "http://other.example/page"}, Open, "")
	if err != nil || launched.Name != "Viewer" || src.launched[len(src.launched)-1] != "open:viewer" {
		t.Fatalf("launched %+v %v %v", launched, err, src.launched)
	}
	if err := h.SetDefault(Target{URL: "https://example.com/", Kind: Web}, Edit, "x"); err == nil {
		t.Fatal("saved an editor for links")
	}
}

// A link has no folder to show: Reveal is refused, not launched.
func TestLinkCannotBeRevealed(t *testing.T) {
	src := newFake()
	h := NewHost(src, ntopenwith.Preferences{}, (&recorder{}).save)
	_, err := h.Launch(Target{URL: "https://example.com/", Kind: Web}, Open, revealID)
	if !errors.Is(err, ntopenwith.ErrNotOffered) || len(src.launched) != 0 {
		t.Fatalf("reveal: %v %v", err, src.launched)
	}
	if err := h.SetDefault(Target{URL: "https://example.com/", Kind: Web}, Open, revealID); err == nil {
		t.Fatal("saved Reveal for links")
	}
}

// With no address to ask about, as for --apps and Manage apps, the web kind
// is asked about by a sample one, so the browsers can be listed and hidden.
func TestWebKindAloneAsksAboutASampleAddress(t *testing.T) {
	src := newFake()
	h := NewHost(src, ntopenwith.Preferences{}, (&recorder{}).save)
	choices, err := h.Choices(Target{Kind: Web}, Open)
	if err != nil || !slices.Equal(ids(choices), []string{"system", "viewer"}) {
		t.Fatalf("choices %v %v", ids(choices), err)
	}
	if asked := src.asked[len(src.asked)-1]; asked.URL != webSample || asked.Kind != Web {
		t.Fatalf("asked %+v", asked)
	}
	src.asked = nil
	h.(Manager).Apps()
	if !slices.ContainsFunc(src.asked, func(t ntopenwith.Target) bool { return t.URL == webSample && t.Kind == Web }) {
		t.Fatalf("Manage apps did not ask about links: %+v", src.asked)
	}
}
