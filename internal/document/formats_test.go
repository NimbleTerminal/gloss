package document

import (
	"net/url"
	"slices"
	"sort"
	"strings"
	"testing"
)

func ftyp(brand string) []byte {
	return []byte("\x00\x00\x00\x18ftyp" + brand + "\x00\x00\x00\x00mif1heic")
}

// Every brand the HEIC decoder takes is a picture, to the video sniff and to
// the probe alike: the two lists once differed.
func TestHEICBrandsArePicturesNotVideo(t *testing.T) {
	for _, brand := range []string{"heic", "heix", "heim", "heis", "hevc", "hevx", "hevm", "hevs", "mif1", "msf1"} {
		if sniffVideo(ftyp(brand)) {
			t.Errorf("ftyp %s sniffs as video", brand)
		}
		if !rasterSignature(ftyp(brand)) {
			t.Errorf("ftyp %s is not a picture's signature", brand)
		}
		if !pictureMagic(ftyp(brand)) {
			t.Errorf("ftyp %s is not a picture to a file named as video", brand)
		}
	}
	for _, brand := range []string{"avif", "avis"} {
		if sniffVideo(ftyp(brand)) || !pictureMagic(ftyp(brand)) {
			t.Errorf("ftyp %s is a still picture, though not one gloss decodes", brand)
		}
	}
	for _, brand := range []string{"isom", "mp42", "qt  "} {
		if !sniffVideo(ftyp(brand)) || rasterSignature(ftyp(brand)) {
			t.Errorf("ftyp %s is a video", brand)
		}
	}
}

// The lists derived from the formats table say what the hand-written ones
// said.
func TestFormatListsAreWhatTheyWere(t *testing.T) {
	want := strings.Fields(".md .markdown .mdown .mmd .mermaid .pdf .svg .stl .3mf .obj .ply .geojson .gpx .pmtiles .xlsx .xlsm .grist .docx .docm .csv .tsv .json .jsonl .ndjson .ipynb .html .htm .txt .text .log .heic .heif .hif .jxl .png .jpg .jpeg .gif .webp .bmp .tif .tiff .mp4 .m4v .mov .webm .mkv .ogv .avi .mpg .mpeg .wmv .flv")
	got := slices.Clone(Extensions)
	sort.Strings(want)
	sort.Strings(got)
	if !slices.Equal(got, want) {
		t.Errorf("extensions:\n got %v\nwant %v", got, want)
	}

	groups := []FormatGroup{
		{"Images", []string{"PNG", "JPEG", "GIF", "WebP", "BMP", "TIFF", "HEIC", "JPEG XL"}},
		{"Doc", []string{"SVG", "Mermaid", "PDF", "Word", "Excel", "Grist", "Jupyter"}},
		{"Text", []string{"Markdown", "HTML", "JSON", "CSV"}},
		{"3D", []string{"STL", "3MF", "OBJ", "PLY"}},
		{"Maps", []string{"GeoJSON", "GPX", "PMTiles"}},
	}
	if len(FormatGroups) != len(groups) {
		t.Fatalf("groups: %v", FormatGroups)
	}
	for i, g := range groups {
		if FormatGroups[i].Label != g.Label || !slices.Equal(FormatGroups[i].Names, g.Names) {
			t.Errorf("group %d: got %v, want %v", i, FormatGroups[i], g)
		}
	}

	pictures := "*.png *.jpg *.jpeg *.gif *.webp *.bmp *.tif *.tiff *.heic *.heif *.hif *.jxl"
	for word, list := range map[string]string{
		"images": pictures, "pictures": pictures, "svg": "*.svg", "pdf": "*.pdf",
		"docs": "*.pdf *.docx *.docm", "word": "*.docx *.docm",
		"meshes": "*.stl *.3mf *.obj *.ply", "3d": "*.stl *.3mf *.obj *.ply",
		"tables": "*.xlsx *.xlsm *.csv *.tsv *.grist", "excel": "*.xlsx *.xlsm", "grist": "*.grist", "csv": "*.csv *.tsv",
		"markdown": "*.md *.markdown *.mdown", "mermaid": "*.mmd *.mermaid", "html": "*.html *.htm",
		"text": "*.txt *.text *.log", "json": "*.json *.jsonl *.ndjson", "notebooks": "*.ipynb",
		"maps": "*.geojson *.gpx *.pmtiles",
	} {
		got, err := globs([]string{word})
		want := strings.Fields(list)
		sort.Strings(got)
		sort.Strings(want)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("--glob %s: got %v (%v), want %v", word, got, err, want)
		}
	}
	// A word that is no kind is a pattern as it stands.
	if got, _ := globs([]string{"video"}); !slices.Equal(got, []string{"video"}) {
		t.Errorf("--glob video: %v", got)
	}

	for kind, ext := range map[string]string{
		"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp", "image/bmp": ".bmp", "image/tiff": ".tiff", "image/heic": ".heic", "image/heif": ".heif", "image/jxl": ".jxl",
		"image/svg+xml": ".svg", "application/pdf": ".pdf", "model/stl": ".stl", "application/sla": ".stl", "model/3mf": ".3mf", "model/obj": ".obj", "application/vnd.ms-package.3dmanufacturing-3dmodel+xml": ".3mf",
		"text/markdown": ".md", "text/plain": ".md", "text/csv": ".csv", "text/tab-separated-values": ".tsv",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document": ".docx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": ".xlsx",
		"application/octet-stream": "", "text/html": "", "application/json": "",
	} {
		if got := fetchedName(&url.URL{Path: "/get"}, kind+"; charset=utf-8"); got != "get"+ext {
			t.Errorf("a download of %s is named %q, want %q", kind, got, "get"+ext)
		}
	}

	for _, word := range strings.Fields("image images image/* svg pdf stl 3mf obj ply docx xlsx grist csv json jsonl ndjson ipynb html text markdown md mermaid video video/* geojson gpx pmtiles map maps") {
		if _, err := ParseAccept(word); err != nil {
			t.Errorf("--accept %s: %v", word, err)
		}
	}
	for _, word := range strings.Fields("png jpeg heic nonsense image/png maps/*") {
		if _, err := ParseAccept(word); err == nil {
			t.Errorf("--accept %s was taken", word)
		}
	}

	for _, kind := range strings.Fields("pdf svg mermaid image png jpeg gif webp bmp tiff heic jxl") {
		if !confinedKind(kind) {
			t.Errorf("strict mode refuses %s", kind)
		}
	}
	for _, kind := range strings.Fields("markdown html json csv text stl 3mf obj ply docx xlsx grist ipynb video geojson gpx pmtiles nonsense") {
		if confinedKind(kind) {
			t.Errorf("strict mode takes %s", kind)
		}
	}
}

// A name says what a text is when its bytes do not, and only for the formats
// that are text.
func TestAcceptBelievesTheNameOfATextFormat(t *testing.T) {
	for name, kind := range map[string]string{
		"a.md": "markdown", "a.csv": "csv", "a.html": "html", "a.mmd": "mermaid", "a.obj": "obj", "a.txt": "text",
		"a.pdf": "text", "a.png": "text", "a.stl": "text", "a.docx": "text", "a.mp4": "text",
	} {
		a, _ := ParseAccept(kind)
		if err := a.Check(name, []byte("plain words\n")); err != nil {
			t.Errorf("%s as %s: %v", name, kind, err)
		}
	}
}

// Each row of the table is whole: a name says its kind, a listed format has
// a group, and no extension, word or content type is claimed twice.
func TestFormatsTableIsConsistent(t *testing.T) {
	exts, kinds, types := map[string]string{}, map[string]bool{}, map[string]string{}
	for _, f := range formats {
		if f.kind == "" || kinds[f.kind] || len(f.exts) == 0 {
			t.Errorf("%q: a format has one row, a kind and an extension", f.kind)
		}
		kinds[f.kind] = true
		if (f.name == "") != (f.group == "") {
			t.Errorf("%s: a listed format has a name and a group", f.kind)
		}
		if f.raster != (f.sniff != nil) {
			t.Errorf("%s: a raster picture, and only one, is told by its signature", f.kind)
		}
		want := f.kind
		if f.raster {
			want = imageKind
		}
		for _, ext := range f.exts {
			if exts[ext] != "" {
				t.Errorf("%s is both %s and %s", ext, exts[ext], f.kind)
			}
			exts[ext] = f.kind
			if got, err := Detect("file"+ext, []byte("no telling"), ""); err != nil || got != want {
				t.Errorf("a file named %s is %q (%v), want %s", ext, got, err, want)
			}
		}
		for _, c := range f.types {
			if types[c.name] != "" {
				t.Errorf("%s is both %s and %s", c.name, types[c.name], f.kind)
			}
			types[c.name] = f.kind
			if c.ext != "" && !slices.Contains(f.exts, c.ext) {
				t.Errorf("%s names a %s download %s, which is not its extension", c.name, f.kind, c.ext)
			}
		}
		for _, alias := range f.aliases {
			if kinds[alias] || formatOf(alias) != nil {
				t.Errorf("%s is a format and another word for %s", alias, f.kind)
			}
		}
	}
	if kinds[imageKind] {
		t.Errorf("%s is every raster picture, not a row", imageKind)
	}
}
