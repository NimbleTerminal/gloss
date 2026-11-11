package document

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestSheetLinks(t *testing.T) {
	rels := `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="https://example.com/photo.png" TargetMode="External"/>` +
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="mailto:someone@example.com" TargetMode="External"/></Relationships>`
	sheet := `<row r="1">` + cell("A1", "inlineStr", "Photo") + cell("B1", "inlineStr", "Write") + cell("C1", "inlineStr", "https://example.com/plain.jpg") + cell("D1", "inlineStr", "ftp://example.com/x") + cell("E1", "inlineStr", "Here") + `</row>`
	data := workbook(t, map[string]string{"1-Links": sheet}, map[string]string{"xl/worksheets/_rels/sheet1.xml.rels": rels})
	// The workbook builder wraps sheetData; hyperlinks follow it.
	book, err := OpenWorkbook(rezip(t, data, "xl/worksheets/sheet1.xml", `</sheetData><hyperlinks><hyperlink ref="A1" r:id="rId1"/><hyperlink ref="B1" r:id="rId2"/><hyperlink ref="E1" location="Sheet2!A1"/></hyperlinks></worksheet>`))
	if err != nil {
		t.Fatal(err)
	}
	s, err := book.Sheet(0)
	if err != nil {
		t.Fatal(err)
	}
	for col, want := range []string{"https://example.com/photo.png", "", "https://example.com/plain.jpg", "", ""} {
		if got := s.URL(0, col); got != want {
			t.Errorf("column %d: URL %q, want %q", col, got, want)
		}
	}
	if s.URL(5, 0) != "" || s.URL(0, 9) != "" {
		t.Error("a cell there is not has a URL")
	}
	csv, _ := ReadCSV("t.csv", []byte("name,picture\nfern,http://example.com/fern.jpg\nmoss,not a link\n"))
	if csv.URL(1, 1) != "http://example.com/fern.jpg" || csv.URL(2, 1) != "" || csv.URL(0, 1) != "" {
		t.Errorf("CSV links: %q %q", csv.URL(1, 1), csv.URL(2, 1))
	}
}

// rezip replaces the tail of one part of an archive.
func rezip(t *testing.T, data []byte, part, tail string) []byte {
	t.Helper()
	p, err := openOPC(data)
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for name := range p.files {
		content, _ := p.read(name)
		parts[name] = string(content)
	}
	parts[part] = strings.Replace(parts[part], "</sheetData></worksheet>", tail, 1)
	return archive3MF(t, parts)
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
