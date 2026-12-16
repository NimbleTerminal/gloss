package app

import (
	"strings"
	"testing"

	"nimbleterminal.dev/gloss/internal/document"
)

// A document's text decides what is under the pointer: an address written
// out, or a terminal hyperlink Glamour drew. Whatever the text and wherever
// the pointer, the answer is an address the text holds, or nothing.
func FuzzLinksInText(f *testing.F) {
	for _, seed := range []string{
		"See https://example.com/a_(b). And (https://example.com/x).",
		"file:///home/me/notes.md#L3, then http://h/?q=1;",
		"\x1b]8;;https://example.com\x1b\\label\x1b]8;;\x1b\\ after",
		"\x1b]8;;javascript:alert(1)\alabel\x1b]8;;\a",
		"日本 https://例え.jp/パス 語",
		"https://", "...", ")]}", "file://",
	} {
		f.Add(seed, 5)
	}
	f.Fuzz(func(t *testing.T, text string, at int) {
		if got := trimAddress(text); !strings.HasPrefix(text, got) {
			t.Fatalf("trimAddress(%q) = %q, not a prefix", text, got)
		}
		if address := bareURLAt(text, at); address != "" {
			if !strings.Contains(text, address) {
				t.Fatalf("bareURLAt(%q, %d) = %q, not in the text", text, at, address)
			}
			if _, _, local := document.FileURL(address); !local && webLink(address) == "" {
				t.Fatalf("bareURLAt(%q, %d) = %q, neither a file nor a web address", text, at, address)
			}
		}
		if address := oscLinkAt(text, at); address != "" && documentLink(address) != address {
			t.Fatalf("oscLinkAt(%q, %d) = %q, not a link the viewer follows", text, at, address)
		}
	})
}
