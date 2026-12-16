package document

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"nimbleterminal.dev/gloss/examples"
	"nimbleterminal.dev/nt3d/mesh"
	"nimbleterminal.dev/ntmediabox"
)

// These fuzz the places where something gloss does not trust crosses into
// gloss's own code: a confined worker's answer, the bytes a file starts
// with, the files an OBJ names, and a link in a document.

// A worker under --strict may have been taken over by the file it read, so
// whatever its metadata says, the host accepts only an answer inside the
// bounds it promises.
func FuzzDecodeParserResponse(f *testing.F) {
	for _, reply := range []parserReply{
		{},
		{Kind: "pdf", Pages: 3, Page: 2, Width: 612, Height: 792, Text: "Café\npage two", Fields: []Field{{"Title", "A guide"}}, Layer: &TextLayer{Chars: 12, Images: 1}},
		{Kind: "svg", Width: 1e9, Height: 0.5, NoText: true},
		{Pages: MaxPages + 1}, {Page: 3, Pages: 2}, {Kind: "html"}, {PNG: []byte("x")},
	} {
		meta, err := json.Marshal(reply)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(meta)
	}
	f.Add([]byte(`{"Width":1e309}`))
	f.Add([]byte(`{"Text":"\ud800"}`))
	f.Add([]byte(`{} {}`))
	f.Fuzz(func(t *testing.T, meta []byte) {
		out, err := decodeParserResponse(ntmediabox.RenderResponse{Meta: meta})
		if err != nil {
			return
		}
		finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1e9 }
		switch {
		case out.Kind != "" && !confinedKind(out.Kind):
			t.Fatalf("kind %q is not one a worker reads", out.Kind)
		case out.Pages < 0 || out.Pages > MaxPages || out.Page < 0 || out.Page > MaxPages || out.Pages > 0 && out.Page > out.Pages:
			t.Fatalf("page %d of %d", out.Page, out.Pages)
		case !finite(out.Width) || !finite(out.Height):
			t.Fatalf("size %v × %v", out.Width, out.Height)
		case len(out.PNG) != 0 || out.Error != "":
			t.Fatalf("PNG %d bytes, error %q: neither comes from metadata", len(out.PNG), out.Error)
		case len(out.Text) > MaxPageTextBytes || !utf8.ValidString(out.Text):
			t.Fatalf("text of %d bytes, valid UTF-8 %v", len(out.Text), utf8.ValidString(out.Text))
		case len(out.Fields) > 256:
			t.Fatalf("%d fields", len(out.Fields))
		case out.Layer != nil && (out.Layer.Chars < 0 || out.Layer.Chars > MaxPageTextBytes || out.Layer.Images < -1):
			t.Fatalf("text layer %+v", *out.Layer)
		}
		for _, field := range out.Fields {
			if len(field.Label) > 1024 || len(field.Value) > 1<<20 || !utf8.ValidString(field.Label) || !utf8.ValidString(field.Value) {
				t.Fatalf("field %q of %d bytes", field.Label, len(field.Value))
			}
		}
	})
}

// Every file is sniffed, whatever it holds, and what it is said to be is
// one of the formats gloss has.
func FuzzDetect(f *testing.F) {
	for _, name := range []string{"landscape.png", "gloss.stl", "field-guide.pdf", "batch.jsonl", "readme.md", "walk.gpx", "recording.mp4", "lantern.3mf", "sales.xlsx", "notes.grist"} {
		if data, err := examples.Files.ReadFile(name); err == nil {
			f.Add("", data[:min(len(data), 4096)])
		}
	}
	f.Add("", []byte("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n"))
	f.Add("", []byte("{\"a\":1}\n[2]\n"))
	f.Add("", []byte("ply\nformat ascii 1.0\n"))
	f.Add("", []byte("PMTiles\x03"))
	f.Add("", []byte("\x00\x00\x00\x18ftypheic"))
	f.Add("", []byte("\x1aE\xdf\xa3"))
	f.Add("scan", append(make([]byte, 128), "DICM"...))
	f.Add("x.mmd", []byte("graph TD; A-->B"))
	kinds := map[string]bool{}
	for _, row := range formats {
		kinds[row.kind] = true
	}
	f.Fuzz(func(t *testing.T, name string, data []byte) {
		kind, err := Detect(name, data, "")
		if err != nil {
			return
		}
		if !kinds[kind] {
			t.Fatalf("Detect(%q) = %q, not a row in formats", name, kind)
		}
		if again, _ := Detect(name, data, ""); again != kind {
			t.Fatalf("Detect(%q) said %q, then %q", name, kind, again)
		}
	})
}

// The decoders are nt3d's and fuzzed there; what gloss makes of their
// objects (the up axis, textured parts, a cloud's disc size) is fuzzed here.
func FuzzParseOBJ(f *testing.F) {
	if data, err := examples.Files.ReadFile("cottage.obj"); err == nil {
		f.Add(data)
	}
	f.Add([]byte("v 0 0 0\nv 1 0 0\nv 0 5 0\nf 1 2 3\n"))
	f.Add([]byte("v 0 0 0\nv 1 0 0\nl 1 2\np 1\n"))
	f.Add([]byte("v 3e38 -3e38 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"))
	f.Add([]byte("v nan 0 0\nv inf 0 0\nv 0 1 0\nf -1 -2 -3\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, up := range []nt3dmesh.Up{nt3dmesh.YUp, nt3dmesh.ZUp} {
			checkMesh(t, func() (*Mesh, error) { return ParseOBJ("f.obj", data, nil, true, up) })
		}
	})
}

func FuzzParsePLY(f *testing.F) {
	if data, err := examples.Files.ReadFile("dunes.ply"); err == nil {
		f.Add(data)
	}
	f.Add([]byte("ply\nformat ascii 1.0\nelement vertex 3\nproperty float x\nproperty float y\nproperty float z\nelement face 1\nproperty list uchar int vertex_indices\nend_header\n0 0 0\n1 0 0\n0 1 0\n3 0 1 2\n"))
	f.Add([]byte("ply\nformat ascii 1.0\nelement vertex 2\nproperty float x\nproperty float y\nproperty float z\nend_header\n0 0 0\n0 0 0\n"))
	f.Add([]byte("ply\nformat binary_little_endian 1.0\nelement vertex 1\nproperty double x\nproperty double y\nproperty double z\nend_header\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		checkMesh(t, func() (*Mesh, error) { return ParsePLY(data, nt3dmesh.YUp) })
	})
}

// checkMesh reads a model and holds it to what the viewer relies on: a mesh
// or an error, and a point cloud's discs a size it can draw.
func checkMesh(t *testing.T, read func() (*Mesh, error)) {
	t.Helper()
	m, err := read()
	switch {
	case err != nil:
		return
	case m == nil:
		t.Fatal("no mesh and no error")
	case math.IsNaN(float64(m.pointRadius)) || math.IsInf(float64(m.pointRadius), 0) || m.pointRadius < 0:
		t.Fatalf("point radius %v", m.pointRadius)
	}
}

// An OBJ names its material libraries and textures. Whatever it names, only
// files in the model's folder, or below it, are read.
func FuzzSideFiles(f *testing.F) {
	root := f.TempDir()
	dir := filepath.Join(root, "models", "cottage")
	for name, text := range map[string]string{
		filepath.Join(dir, "cottage.mtl"):          "inside",
		filepath.Join(dir, "parts", "roof.mtl"):    "inside",
		filepath.Join(root, "models", "other.mtl"): "outside",
		filepath.Join(root, "secret.mtl"):          "outside",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			f.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			f.Fatal(err)
		}
	}
	for _, name := range []string{"cottage.mtl", "parts/roof.mtl", "../other.mtl", "../../secret.mtl", `..\..\secret.mtl`, "parts/../../other.mtl", "/etc/passwd.mtl", "./cottage.mtl", "parts//roof.mtl"} {
		f.Add(name)
	}
	f.Fuzz(func(t *testing.T, name string) {
		data, err := sideFiles(dir, nil)(name)
		if err == nil && string(data) != "inside" {
			t.Fatalf("%q read %q, outside the model's folder", name, data)
		}
	})
}

// A file:// link in a document opens a file in gloss: only an absolute path
// on this machine, with nothing a path cannot hold, and a line from 1 on.
func FuzzFileURL(f *testing.F) {
	for _, seed := range []string{"file:///home/me/notes.md#L12-L20", "file://localhost/tmp/a.txt", "file://server/share/x", "file:/relative", "file:///a%00b", "file:///a?q=1", "file:///x#L0", "FILE:///X#l3-l2", "file://user@localhost/x", "file:///%2e%2e/etc/passwd", "file:///C:/Users/me/a.txt"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, address string) {
		path, line, ok := FileURL(address)
		if !ok {
			if path != "" || line != 0 {
				t.Fatalf("refused %q but said (%q, %d)", address, path, line)
			}
			return
		}
		if !filepath.IsAbs(path) && !strings.HasPrefix(filepath.ToSlash(path), "/") || strings.ContainsRune(path, 0) || line < 0 {
			t.Fatalf("FileURL(%q) = (%q, %d)", address, path, line)
		}
	})
}
