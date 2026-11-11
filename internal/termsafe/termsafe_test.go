package termsafe

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

func TestTextKeepsOnlyWhatPrints(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"plain name.pdf", "plain name.pdf"},
		{"Caf\u00e9 \u2615 \u65e5", "Caf\u00e9 \u2615 \u65e5"},           // Accents, symbols and other scripts are text.
		{"a\x1b]2;owned\x07b", "a]2;ownedb"},                             // An OSC title: the escape and the bell go.
		{"red\x1b[31m text", "red[31m text"},                             // The escape goes; what is left is only text.
		{"line one\nline two\r\n\ttabbed", "line one line two   tabbed"}, // Breaks and tabs are spaces.
		{"safe\u202egnp.exe", "safegnp.exe"},                             // A right-to-left override.
		{"zero\u200bwidth\ufeff", "zerowidth"},                           // A zero-width space and a byte order mark.
		{"del\x7f and c1\u009b", "del and c1"},                           // DEL and a C1 control.
		{"  kept at the ends  ", "  kept at the ends  "},
		{"bad \xff byte", "bad \uFFFD byte"}, // Invalid UTF-8 is shown as such, not passed on.
	} {
		if got := Text(c.in); got != c.want {
			t.Errorf("Text(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// Nothing it returns can start a sequence or break the line.
	for _, in := range []string{"\x1b[2J\x1b[H", "\u009b31m", "a\nb\rc", "\x00\x01\x02"} {
		if got := Text(in); strings.ContainsAny(got, "\x1b\n\r\x00\x07") || strings.ContainsRune(got, 0x9b) {
			t.Errorf("Text(%q) = %q still holds a control", in, got)
		}
	}
}

// Everything in gloss may import this, so it must import nothing of gloss
// or anyone else's.
func TestTermsafeImportsOnlyTheStandardLibrary(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "termsafe.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range file.Imports {
		if path, _ := strconv.Unquote(spec.Path.Value); strings.Contains(strings.SplitN(path, "/", 2)[0], ".") {
			t.Errorf("termsafe imports %s", path)
		}
	}
}
