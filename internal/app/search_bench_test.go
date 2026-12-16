package app

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"nimbleterminal.dev/gloss/internal/document"
)

// searchText is a long text of plain lines, with one rarer word near its end.
func searchText(lines int) string {
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b, "Line %d: the quick brown fox jumps over the lazy dog by the riverbank.\n", i)
		if i == lines-10 {
			b.WriteString("Somewhere in here is a needle.\n")
		}
	}
	return b.String()
}

// textSearchModel shows text as a document's source, as s does.
func textSearchModel(tb testing.TB, text string) *Model {
	tb.Helper()
	m := New(Options{Files: []string{"text.md"}, Render: "glyph", Settings: document.Settings{Page: 1}})
	tb.Cleanup(func() { _ = m.Close() })
	m.width, m.height, m.kind = 120, 40, "markdown"
	m.markdown = newMarkdownView(&document.Markdown{Source: []byte(text)}, newTerminalSession("glyph"))
	m.markdown.raw = true
	m.layoutMarkdown()
	return m
}

// sheetSearchModel shows a sheet of rows×cols cells, one of them rarer.
func sheetSearchModel(tb testing.TB, rows, cols int) *Model {
	tb.Helper()
	sheet := &document.Sheet{Name: "data", Columns: cols}
	for r := range rows {
		row := make([]string, cols)
		for c := range row {
			row[c] = fmt.Sprintf("row %d column %d value", r, c)
		}
		sheet.Rows = append(sheet.Rows, row)
	}
	sheet.Rows[rows-5][cols/2] = "a needle in a cell"
	m := New(Options{Files: []string{"data.csv"}, Render: "glyph", Settings: document.Settings{Page: 1}})
	tb.Cleanup(func() { _ = m.Close() })
	m.width, m.height, m.kind = 120, 40, "csv"
	m.sheet = newSheetView(sheet)
	return m
}

// runSearch searches as Enter does, start to finish: the scan, which runs
// off the event loop, and the matches it brings back put on the view.
func runSearch(tb testing.TB, m *Model, query string) int {
	m.search = &textSearch{path: m.files[m.index], query: query, at: -1}
	m.search.pattern = regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	result, ok := m.startSearch()().(searchResult)
	if !ok {
		tb.Fatal("the search answered with no result")
	}
	m.searched(result)
	return len(m.search.matches)
}

// BenchmarkSearch is / on a long text and a large sheet: a word found once,
// which reads everything, and one on every line, which stops at the
// 1,000-match limit.
func BenchmarkSearch(b *testing.B) {
	text := searchText(20000)
	for _, c := range []struct {
		name, query string
		want        int
		scans       int64 // Bytes the search reads to the end, for a rate.
	}{
		{"text/once", "needle", 1, int64(len(text))},
		{"text/everywhere", "riverbank", maxSearchHits, 0},
	} {
		b.Run(c.name, func(b *testing.B) {
			m := textSearchModel(b, text)
			b.SetBytes(c.scans)
			for b.Loop() {
				if got := runSearch(b, m, c.query); got != c.want {
					b.Fatalf("%d matches, want %d", got, c.want)
				}
			}
		})
	}
	for _, c := range []struct {
		name, query string
		want        int
	}{
		{"sheet/once", "needle", 1},
		{"sheet/everywhere", "value", maxSearchHits},
	} {
		b.Run(c.name, func(b *testing.B) {
			m := sheetSearchModel(b, 50000, 8)
			for b.Loop() {
				if got := runSearch(b, m, c.query); got != c.want {
					b.Fatalf("%d matches, want %d", got, c.want)
				}
			}
		})
	}
}
