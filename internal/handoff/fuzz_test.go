package handoff

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

// A dropped file's name comes from whoever holds the page's token, over the
// network under --pick-web. Whatever it says, the file is kept directly in
// the session's folder, under one name, or not at all.
func FuzzDropName(f *testing.F) {
	for _, seed := range []string{"photo.png", "../../etc/passwd", `..\..\Windows\win.ini`, "/abs/path.txt", "dir/", ".", "..", "/", "a\x00b", "line\nbreak.txt", "con.txt", "x:stream", "C:\\Users\\me\\a.png", " spaced ", "\u202egnp.exe", strings.Repeat("a", 300)} {
		f.Add(seed)
	}
	dir := filepath.Join(string(filepath.Separator)+"session", "gloss-1")
	f.Fuzz(func(t *testing.T, sent string) {
		name, ok := dropName(sent)
		if !ok {
			if name != "" {
				t.Fatalf("refused %q but named it %q", sent, name)
			}
			return
		}
		switch {
		case name == "" || name == "." || name == "..":
			t.Fatalf("dropName(%q) = %q", sent, name)
		case strings.ContainsAny(name, `/\`):
			t.Fatalf("dropName(%q) = %q holds a separator", sent, name)
		case !filepath.IsLocal(name):
			t.Fatalf("dropName(%q) = %q is not a local name", sent, name)
		case filepath.Dir(filepath.Join(dir, name)) != dir:
			t.Fatalf("dropName(%q) = %q lands outside %s", sent, name, dir)
		case strings.ContainsFunc(name, unicode.IsControl):
			t.Fatalf("dropName(%q) = %q holds a control character", sent, name)
		}
	})
}
