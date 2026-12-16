package termsafe

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Whatever it is given, Text gives back one line of what prints: nothing
// that starts a sequence, moves the cursor, reorders the text or hides.
func FuzzText(f *testing.F) {
	for _, seed := range []string{"", "plain name.pdf", "a\x1b]2;owned\x07b", "red\x1b[31m text", "line\r\nnext\ttab", "safe\u202egnp.exe", "zero\u200bwidth\ufeff", "del\x7f c1\u009b", "bad \xff byte", "\u2028\u2029\u00a0\ue000\U0010fffd", "Café 日 é"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Text(s)
		if !utf8.ValidString(out) {
			t.Fatalf("Text(%q) = %q, not UTF-8", s, out)
		}
		for _, r := range out {
			if r != ' ' && !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S) {
				t.Fatalf("Text(%q) kept %U", s, r)
			}
		}
		if strings.ContainsAny(out, "\x1b\u009b\n\r\x00\x07") {
			t.Fatalf("Text(%q) = %q still holds a control", s, out)
		}
		if utf8.RuneCountInString(out) > utf8.RuneCountInString(s) {
			t.Fatalf("Text(%q) = %q grew", s, out)
		}
		if again := Text(out); again != out {
			t.Fatalf("Text is not settled: %q, then %q", out, again)
		}
	})
}
