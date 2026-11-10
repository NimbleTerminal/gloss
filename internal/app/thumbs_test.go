package app

import (
	"image"
	"image/png"
	"nimbleterminal.dev/gloss/internal/document"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nimbleterminal.dev/ntmediabox"

	tea "charm.land/bubbletea/v2"
)

func TestThumbnailsShowTheListAsAGrid(t *testing.T) {
	m := viewing(t, Options{Files: []string{samples + "shapes.svg", samples + "readme.md", samples + "landscape.png", samples + "tetrahedron.stl", samples + "field-notes.html"}, Settings: document.Settings{Render3D: "software"}}, "svg")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 30}, press("m"))
	if !m.listing() || m.thumbs {
		t.Fatalf("menu=%v thumbs=%v", m.listing(), m.thumbs)
	}
	send(m, press("t"))
	if !m.thumbs || m.grid == nil {
		t.Fatal("t did not switch to thumbnails")
	}
	if hints := plain(m)[len(plain(m))-1]; !strings.Contains(hints, "t list") || !strings.Contains(hints, "Enter open") {
		t.Fatalf("hints: %s", hints)
	}
	// Thumbnails come one after another, until every file has one; here
	// each is made in turn, however long a render takes.
	for i := 0; i < 10 && m.grid.pending(); i++ {
		path := m.grid.loading
		if path == "" {
			path = m.grid.next(m.files)
		}
		m.grid.loading = ""
		m.Update(m.loadThumb(path)())
	}
	for _, path := range m.files {
		tile, ok := m.grid.tiles[path]
		if !ok || tile.Loading {
			t.Fatalf("%s has no thumbnail yet: %+v", path, tile)
		}
		if strings.HasSuffix(path, ".md") && (tile.Image != nil || tile.Kind != "markdown") {
			t.Errorf("markdown tile: %+v", tile)
		}
		// An HTML page is drawn, as its CSS lays it out.
		if !strings.HasSuffix(path, ".md") && tile.Image == nil {
			t.Errorf("%s has no picture: %+v", path, tile)
		}
	}
	// The grid is one picture, laid out to the screen's cells.
	if m.grid.cols < 2 || m.grid.image == nil || m.grid.image.Bounds().Dx() != m.grid.cols*m.grid.tileW {
		t.Fatalf("cols=%d image=%v", m.grid.cols, m.grid.image != nil)
	}
	// Keys move across and down; Enter opens the one selected.
	send(m, press("l"))
	if m.selection != 1 {
		t.Fatalf("after l: %d", m.selection)
	}
	send(m, press("j"))
	if m.selection != min(len(m.files)-1, 1+m.grid.cols) {
		t.Fatalf("after j: %d (cols %d)", m.selection, m.grid.cols)
	}
	send(m, press("h"), press("k"), press("l"), press("l"), enter)
	if m.listing() || m.index != 2 {
		t.Fatalf("Enter: menu=%v index=%d", m.listing(), m.index)
	}
	// Esc comes back to the grid, the style last used.
	send(m, escape)
	if !m.listing() || !m.thumbs {
		t.Fatalf("Esc: menu=%v thumbs=%v", m.listing(), m.thumbs)
	}
	send(m, press("t"))
	if m.thumbs {
		t.Fatal("t did not return to the list")
	}
}

func TestStrictThumbnails(t *testing.T) {
	if !ntmediabox.Available() {
		t.Skip("OS confinement unavailable")
	}
	m := New(Options{StrictMode: true, Files: []string{samples + "landscape.png", samples + "shapes.svg", samples + "field-guide.pdf"}, Render: "glyph"})
	t.Cleanup(func() { _ = m.Close() })
	m.openGrid()
	for _, path := range m.files {
		result := m.loadThumb(path)().(thumbResult)
		if result.tile.Failed || result.tile.Image == nil {
			t.Fatalf("%s: %+v", path, result.tile)
		}
	}
}

// A thumbnail is kept at thumbnail size, not at the picture's own: the grid
// holds one for every file in the list.
func TestThumbnailIsKeptSmall(t *testing.T) {
	big := image.NewNRGBA(image.Rect(0, 0, 1200, 800))
	path := filepath.Join(t.TempDir(), "big.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, big); err != nil {
		t.Fatal(err)
	}
	f.Close()
	m := viewing(t, Options{Files: []string{path, samples + "shapes.svg"}}, "png")
	send(m, tea.WindowSizeMsg{Width: 100, Height: 30}, press("m"), press("t"))
	if m.grid == nil {
		t.Fatal("no grid")
	}
	m.grid.loading = ""
	m.Update(m.loadThumb(path)())
	tile := m.grid.tiles[path]
	if tile.Image == nil {
		t.Fatalf("no thumbnail: %+v", tile)
	}
	if b := tile.Image.Bounds(); b.Dx() != thumbEdge || b.Dy() != thumbEdge*800/1200 {
		t.Fatalf("thumbnail kept at %dx%d, want %dx%d", b.Dx(), b.Dy(), thumbEdge, thumbEdge*800/1200)
	}
	// Its clear pixels stay clear: the grid's own ground shows through.
	if _, _, _, a := tile.Image.At(10, 10).RGBA(); a != 0 {
		t.Fatalf("alpha = %#x, want a transparent thumbnail", a)
	}
}
