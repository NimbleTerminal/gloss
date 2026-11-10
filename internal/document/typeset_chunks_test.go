package document

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTypesetChunksFullHistory(t *testing.T) {
	const lines = 100001
	data := []byte(strings.Repeat("+ a change in the history of this repository\n", lines-1) + "+ FINAL HISTORY LINE\n")
	l := &Loader{Files: fstest.MapFS{"history.diff": {Data: data}}}
	defer l.Close()
	q := Request{Path: "history.diff", Typeset: true, Theme: testTheme("light"), Typesetting: TypesetRequest{LineNumbers: true, View: &TypesetViewport{Height: 400}}}
	load := func() Result {
		t.Helper()
		r := l.Load(q)
		if r.Err != nil {
			t.Fatal(r.Err)
		}
		return r
	}
	r := load()
	if r.Typeset.View.Chunk != 0 || r.Typeset.View.Chunks < 2 || r.Typeset.View.Lines != lines || l.typeset().direct.Laid() >= 256 {
		t.Fatalf("first viewport %+v, laid %d", r.Typeset.View, l.typeset().direct.Laid())
	}
	// End goes straight to the final source chunk, beyond the former 2 MiB cap.
	q.Typesetting.View = &TypesetViewport{Height: 400, End: true}
	r = load()
	if !r.Typeset.Done || r.Typeset.View.Chunk != r.Typeset.View.Chunks-1 {
		t.Fatalf("end %+v", r.Typeset.View)
	}
	blocks := l.typeset().typesetDocument.Blocks
	if got := blocks[len(blocks)-1].Spans[0].Text; got != "+ FINAL HISTORY LINE" {
		t.Fatalf("last text %q", got)
	}
	// Go to a global line, with a globally numbered gutter.
	q.Typesetting.View = &TypesetViewport{Height: 400, Line: 90001}
	r = load()
	if r.Typeset.View.Line != 90001 || l.typeset().directOptions.LineOffset == 0 || l.typeset().directOptions.LineCount != lines {
		t.Fatalf("global line %+v options %+v", r.Typeset.View, l.typeset().directOptions)
	}
	// Home returns to the first chunk.
	q.Typesetting.View = &TypesetViewport{Height: 400}
	r = load()
	if r.Typeset.View.Chunk != 0 || r.Typeset.View.Line != 1 {
		t.Fatalf("home %+v", r.Typeset.View)
	}
	// Complete just this chunk, and ensure a scroll past the bottom first shows
	// its last lines, rather than dropping them at the boundary.
	if err := l.typeset().direct.Complete(context.Background()); err != nil {
		t.Fatal(err)
	}
	bottom := l.typeset().direct.Extent() - 400
	q.Typesetting.View = &TypesetViewport{Height: 400, Top: bottom + 50}
	r = load()
	if r.Typeset.View.Chunk != 0 || r.Typeset.View.Top != bottom {
		t.Fatalf("bottom skipped %+v", r.Typeset.View)
	}
	q.Typesetting.View = &TypesetViewport{Height: 400, Top: bottom + 50}
	r = load()
	if r.Typeset.View.Chunk != 1 || r.Typeset.View.Line != 257 {
		t.Fatalf("next chunk %+v", r.Typeset.View)
	}
	q.Typesetting.View = &TypesetViewport{Height: 400, Chunk: 1, Top: -75}
	r = load()
	if r.Typeset.View.Chunk != 0 || r.Typeset.View.Top != bottom {
		t.Fatalf("previous chunk %+v", r.Typeset.View)
	}
	// Reflow keeps the same source block visible, even when earlier long lines
	// wrap differently. Selection positions cannot migrate to another chunk.
	q.Typesetting.View = &TypesetViewport{Height: 400, Line: 90001}
	r = load()
	q.Typesetting.View = &TypesetViewport{Height: 400, Chunk: r.Typeset.View.Chunk, Top: r.Typeset.View.Top}
	q.Typesetting.Width = 240
	r = load()
	if r.Typeset.View.Line < 90000 || r.Typeset.View.Line > 90001 {
		t.Fatalf("reflow lost anchor %+v", r.Typeset.View)
	}
	q.Typesetting.Select = &TypesetSelection{Anchor: TypesetPlace{Placed: true, Block: 0, Para: 0, Rune: 0}, Focus: TypesetPlace{Placed: true, Block: 0, Para: 0, Rune: 4}}
	q.Typesetting.View = &TypesetViewport{Height: 400, Chunk: r.Typeset.View.Chunk, End: true}
	r = load()
	if r.Typeset.Selection != nil || r.Typeset.Selected != "" || r.Typeset.Asked == nil {
		t.Fatal("selection leaked into another chunk")
	}
}
