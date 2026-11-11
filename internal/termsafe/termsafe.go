// Package termsafe makes text that came from a file, a server or another
// process safe to write to a terminal. A name, a title or an error message
// can otherwise carry escape sequences that move the cursor or set the
// window title, bidirectional controls that reorder what is read, and
// invisible characters.
//
// It imports only the standard library, so anything in gloss can use it:
// the loaders, the downloader, the command line and the viewer.
package termsafe

import (
	"strings"
	"unicode"
)

// Text returns s on one line with nothing in it but what prints: letters,
// marks, numbers, punctuation, symbols and the ASCII space. Line breaks and
// tabs become single spaces, so a string of several lines cannot spread
// over a status bar; every other control, format character (the
// bidirectional ones among them), private-use and unassigned rune is
// dropped. Leading and trailing spaces are kept.
func Text(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\n', '\r', '\t', '\v', '\f':
			b.WriteByte(' ')
			continue
		}
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
