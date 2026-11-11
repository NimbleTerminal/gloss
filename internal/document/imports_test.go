package document

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Loaders never fetch: nothing here opens a connection. What downloads an
// address the user named is internal/download, which calls in.
func TestDocumentDoesNotImportTheNetwork(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			if path, _ := strconv.Unquote(spec.Path.Value); path == "net" || path == "net/http" || strings.HasPrefix(path, "net/http/") || path == "nimbleterminal.dev/gloss/internal/download" {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
}
