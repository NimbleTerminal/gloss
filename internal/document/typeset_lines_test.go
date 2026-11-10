package document

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func linesSource(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d of the file\n", i)
	}
	return b.String()
}

// With numbers asked for, a text document's view says so; how the gutter is
// laid out is nttypeset's.
func TestTypesetLineNumbersGutter(t *testing.T) {
	l := &Loader{Files: fstest.MapFS{"main.go": {Data: []byte("package main\n\nfunc main() {}\n")}}}
	defer l.Close()
	q := Request{Theme: testTheme("light"), Path: "main.go", Typeset: true, Page: 1, Typesetting: TypesetRequest{View: &TypesetViewport{Height: 400}}}
	plain := l.Load(q)
	if plain.Err != nil {
		t.Fatal(plain.Err)
	}
	if plain.Typeset.View.Lines != 3 || plain.Typeset.View.Line != 1 || plain.Typeset.View.Numbers {
		t.Fatalf("view without numbers %+v", plain.Typeset.View)
	}
	q.Typesetting.LineNumbers = true
	r := l.Load(q)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !r.Typeset.View.Numbers || r.Typeset.View.Lines != 3 || r.Typeset.View.Line != 1 {
		t.Fatalf("view with numbers %+v", r.Typeset.View)
	}
}

// Asking for a line puts that line where the first line sits at the top of
// the page; the result says which line is at the top, and how many there
// are. Past the end is the end. Markdown pages have no lines.
func TestTypesetGoToLine(t *testing.T) {
	l := &Loader{Files: fstest.MapFS{"long.txt": {Data: []byte(linesSource(300))}, "page.md": {Data: []byte("# Title\n\nProse.\n")}}}
	defer l.Close()
	q := Request{Theme: testTheme("light"), Path: "long.txt", Typeset: true, Page: 1, Typesetting: TypesetRequest{View: &TypesetViewport{Height: 400, Line: 120}}}
	r := l.Load(q)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if want := l.typeset().direct.Starts()[119] - 50; r.Typeset.View.Top != want || r.Typeset.View.Line != 120 || r.Typeset.View.Lines != 300 {
		t.Fatalf("go to 120: %+v, want top %d", r.Typeset.View, want)
	}
	// Scrolling on from there reports the line at the top.
	q.Typesetting.View = &TypesetViewport{Height: 400, Top: r.Typeset.View.Top + 200}
	if r = l.Load(q); r.Err != nil || r.Typeset.View.Line <= 120 || r.Typeset.View.Line > 130 {
		t.Fatalf("scrolled view %+v", r.Typeset.View)
	}
	q.Typesetting.View = &TypesetViewport{Height: 400, Line: 9999}
	r = l.Load(q)
	if r.Err != nil || !r.Typeset.Done || r.Typeset.View.Top != max(0, r.Typeset.Extent-400) {
		t.Fatalf("past the end %+v extent %d", r.Typeset.View, r.Typeset.Extent)
	}
	q = Request{Theme: testTheme("light"), Path: "page.md", Typeset: true, Page: 1, Typesetting: TypesetRequest{LineNumbers: true, View: &TypesetViewport{Height: 400, Line: 2}}}
	if r = l.Load(q); r.Err != nil || r.Typeset.View.Lines != 0 || r.Typeset.View.Line != 0 || r.Typeset.View.Top != 0 {
		t.Fatalf("markdown page %+v", r.Typeset.View)
	}
}

// Chopped, a long line of a text page is laid out on one row, however wide,
// and the page pans as far as the widest line. A Markdown page keeps wrapping.
func TestTypesetChopLongLines(t *testing.T) {
	long := "short\n" + strings.Repeat("a long line of words that will wrap at the measure ", 8) + "\nend\n"
	l := &Loader{Files: fstest.MapFS{"long.txt": {Data: []byte(long)}, "page.md": {Data: []byte("# Title\n\n" + strings.Repeat("prose ", 300) + "\n")}}}
	defer l.Close()
	q := Request{Theme: testTheme("light"), Path: "long.txt", Typeset: true, Page: 1, Typesetting: TypesetRequest{View: &TypesetViewport{Height: 400}}}
	if r := l.Load(q); r.Err != nil || r.Typeset.View.Chop {
		t.Fatalf("plain %+v %v", r.Typeset.View, r.Err)
	}
	// A line taller than the one-row first line has wrapped.
	wrapped := func(block int) bool {
		starts := l.typeset().direct.Starts()
		return starts[block+1]-starts[block] > starts[1]-starts[0]
	}
	if !wrapped(1) {
		t.Fatal("long line did not wrap without chop")
	}
	q.Typesetting.Chop = true
	r := l.Load(q)
	if r.Err != nil || !r.Typeset.View.Chop {
		t.Fatalf("chopped %+v %v", r.Typeset.View, r.Err)
	}
	if wrapped(1) {
		t.Fatal("chopped line wrapped")
	}
	widest := l.typeset().direct.ExtentX()
	if widest <= l.typeset().direct.Width() {
		t.Fatal("chopped line does not reach past the page width")
	}
	q.Typesetting.View = &TypesetViewport{Height: 400, Left: 1 << 20}
	r = l.Load(q)
	if r.Err != nil || r.Typeset.View.Left != widest+50-r.Typeset.View.Width || r.Typeset.View.Left <= 0 {
		t.Fatalf("pan clamp %+v, widest %d", r.Typeset.View, widest)
	}
	// Panning back to the left and wrapping again.
	q.Typesetting.Chop = false
	q.Typesetting.View = &TypesetViewport{Height: 400, Left: 1 << 20}
	if r = l.Load(q); r.Err != nil || r.Typeset.View.Chop || r.Typeset.View.Left != 0 || !wrapped(1) {
		t.Fatalf("wrapped again %+v", r.Typeset.View)
	}
	q = Request{Theme: testTheme("light"), Path: "page.md", Typeset: true, Page: 1, Typesetting: TypesetRequest{Chop: true, View: &TypesetViewport{Height: 400}}}
	if r = l.Load(q); r.Err != nil || r.Typeset.View.Chop {
		t.Fatalf("markdown page chopped: %+v", r.Typeset.View)
	}
}
