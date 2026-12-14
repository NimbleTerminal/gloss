package document

import (
	"bytes"
	"slices"
)

// A format is one kind of file gloss opens. What lists formats is made from
// this table: the extensions, the landing page's groups, what a name alone
// says in Detect, the words of --type, --accept and --glob, the name given
// to a download, which pictures a signature tells, and what strict mode
// takes. A new format is a row here and a case in Load.
//
// The order is the landing page's: a group's names appear as their rows do.
type format struct {
	kind  string // What Detect calls it.
	name  string // What people call it, in its group's line; empty is not listed.
	group string // The label of that line.
	// What a file of it is named; the first is given to a download.
	exts []string
	// Other words --type and --accept take for it.
	aliases []string
	// The --glob words that find it.
	globs []string
	// The content types a download of it arrives as.
	types []contentType
	// A picture decoded to pixels, told by sniff from its first bytes. Detect
	// calls one by its decoder's word from content, and "image" from a name.
	raster bool
	sniff  func([]byte) bool
	// The name decides before the content: any JSON could be GeoJSON.
	byName bool
	// Text with no signature of its own: --accept believes its name.
	hinted bool
	// Strict mode opens it in the confined worker.
	confined bool
}

// A contentType names a download: by the extension given, or the format's
// first.
type contentType struct{ name, ext string }

func types(names ...string) []contentType {
	out := make([]contentType, len(names))
	for i, name := range names {
		out[i].name = name
	}
	return out
}

func prefixed(magics ...string) func([]byte) bool {
	return func(b []byte) bool {
		for _, magic := range magics {
			if bytes.HasPrefix(b, []byte(magic)) {
				return true
			}
		}
		return false
	}
}

// heicBrands are the ftyp brands the HEIC decoder registers. stillBrands are
// those and AVIF's: pictures in the container videos use.
var heicBrands = []string{"heic", "heix", "heim", "heis", "hevc", "hevx", "hevm", "hevs", "mif1", "msf1"}
var stillBrands = append(slices.Clone(heicBrands), "avif", "avis")

// ftypBrand is the major brand of an ISO base media file, or "".
func ftypBrand(b []byte) string {
	if len(b) >= 12 && string(b[4:8]) == "ftyp" {
		return string(b[8:12])
	}
	return ""
}

// pictures are the --glob words for a raster picture.
var pictures = []string{"images", "pictures"}

var formats = []format{
	{kind: "png", globs: pictures, name: "PNG", group: "Images", exts: []string{".png"}, types: types("image/png"), raster: true, sniff: prefixed("\x89PNG\r\n\x1a\n")},
	{kind: "jpeg", globs: pictures, name: "JPEG", group: "Images", exts: []string{".jpg", ".jpeg"}, types: types("image/jpeg"), raster: true, sniff: prefixed("\xff\xd8\xff")},
	{kind: "gif", globs: pictures, name: "GIF", group: "Images", exts: []string{".gif"}, types: types("image/gif"), raster: true, sniff: prefixed("GIF87a", "GIF89a")},
	{kind: "webp", globs: pictures, name: "WebP", group: "Images", exts: []string{".webp"}, types: types("image/webp"), raster: true, sniff: func(b []byte) bool {
		return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
	}},
	{kind: "bmp", globs: pictures, name: "BMP", group: "Images", exts: []string{".bmp"}, types: types("image/bmp"), raster: true, sniff: prefixed("BM")},
	{kind: "tiff", globs: pictures, name: "TIFF", group: "Images", exts: []string{".tiff", ".tif"}, types: types("image/tiff"), raster: true, sniff: prefixed("II\x2a\x00", "MM\x00\x2a")},
	{kind: "heic", globs: pictures, name: "HEIC", group: "Images", exts: []string{".heic", ".heif", ".hif"}, types: []contentType{{"image/heic", ""}, {"image/heif", ".heif"}}, raster: true, sniff: func(b []byte) bool {
		return slices.Contains(heicBrands, ftypBrand(b))
	}},
	// JPEG XL is a bare codestream or that codestream boxed in an ISOBMFF container.
	{kind: "jxl", globs: pictures, name: "JPEG XL", group: "Images", exts: []string{".jxl"}, types: types("image/jxl"), raster: true, sniff: prefixed("\xff\x0a", "\x00\x00\x00\x0cJXL \r\n\x87\n")},
	{kind: "dicom", name: "DICOM", group: "Images", exts: []string{".dcm"}, types: types("application/dicom")},

	{kind: "svg", name: "SVG", group: "Doc", exts: []string{".svg"}, globs: []string{"svg"}, types: types("image/svg+xml"), confined: true},
	{kind: "mermaid", name: "Mermaid", group: "Doc", exts: []string{".mmd", ".mermaid"}, globs: []string{"mermaid"}, byName: true, hinted: true, confined: true},
	{kind: "pdf", name: "PDF", group: "Doc", exts: []string{".pdf"}, globs: []string{"pdf", "docs"}, types: types("application/pdf"), confined: true},
	{kind: "docx", name: "Word", group: "Doc", exts: []string{".docx", ".docm"}, globs: []string{"docs", "word"}, types: types("application/vnd.openxmlformats-officedocument.wordprocessingml.document")},
	{kind: "xlsx", name: "Excel", group: "Doc", exts: []string{".xlsx", ".xlsm"}, globs: []string{"tables", "excel"}, types: types("application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")},
	{kind: "grist", name: "Grist", group: "Doc", exts: []string{".grist"}, globs: []string{"grist", "tables"}},
	{kind: "ipynb", name: "Jupyter", group: "Doc", exts: []string{".ipynb"}, globs: []string{"notebooks"}, hinted: true},

	// Plain text served as such is most often a README.
	{kind: "markdown", name: "Markdown", group: "Text", exts: []string{".md", ".markdown", ".mdown"}, globs: []string{"markdown"}, aliases: []string{"md"}, types: types("text/markdown", "text/plain"), byName: true, hinted: true},
	{kind: "html", name: "HTML", group: "Text", exts: []string{".html", ".htm"}, globs: []string{"html"}, hinted: true},
	{kind: "json", name: "JSON", group: "Text", exts: []string{".json", ".jsonl", ".ndjson"}, globs: []string{"json"}, aliases: []string{"jsonl", "ndjson"}, hinted: true},
	{kind: "csv", name: "CSV", group: "Text", exts: []string{".csv", ".tsv"}, globs: []string{"csv", "tables"}, types: []contentType{{"text/csv", ""}, {"text/tab-separated-values", ".tsv"}}, hinted: true},

	{kind: "stl", name: "STL", group: "3D", exts: []string{".stl"}, globs: []string{"meshes", "3d"}, types: types("model/stl", "application/sla")},
	{kind: "3mf", name: "3MF", group: "3D", exts: []string{".3mf"}, globs: []string{"meshes", "3d"}, types: types("model/3mf", "application/vnd.ms-package.3dmanufacturing-3dmodel+xml")},
	{kind: "obj", name: "OBJ", group: "3D", exts: []string{".obj"}, globs: []string{"meshes", "3d"}, types: types("model/obj"), hinted: true},
	{kind: "ply", name: "PLY", group: "3D", exts: []string{".ply"}, globs: []string{"meshes", "3d"}},

	// By name: any JSON could be read as GeoJSON.
	{kind: "geojson", name: "GeoJSON", group: "Maps", exts: []string{".geojson"}, globs: []string{"maps"}, byName: true, hinted: true},
	{kind: "gpx", name: "GPX", group: "Maps", exts: []string{".gpx"}, globs: []string{"maps"}},
	{kind: "pmtiles", name: "PMTiles", group: "Maps", exts: []string{".pmtiles"}, globs: []string{"maps"}},

	{kind: "text", exts: []string{".txt", ".text", ".log"}, globs: []string{"text"}, hinted: true},
	{kind: "video", exts: []string{".mp4", ".m4v", ".mov", ".webm", ".mkv", ".ogv", ".avi", ".mpg", ".mpeg", ".wmv", ".flv"}},
}

// imageKind is what Detect calls a raster picture known only by its name,
// and the word --type takes for any of them.
const imageKind = "image"

// formatOf is the row of a kind; a picture known only by name has none.
func formatOf(kind string) *format {
	for i := range formats {
		if formats[i].kind == kind {
			return &formats[i]
		}
	}
	return nil
}

// FormatName is what people call a kind, as Word for docx, or "" for one
// with no name of its own: plain text, a video, a picture known only as an
// image.
func FormatName(kind string) string {
	if f := formatOf(kind); f != nil {
		return f.name
	}
	return ""
}

// isRaster says whether kind is a picture decoded to pixels: one of the
// decoders' words, or "image".
func isRaster(kind string) bool {
	f := formatOf(kind)
	return kind == imageKind || (f != nil && f.raster)
}

// kindNamed is what an extension, lower-case with its dot, says a file is,
// or "". byName asks only for the formats whose name decides before their
// content is looked at.
func kindNamed(ext string, byName bool) string {
	for _, f := range formats {
		if slices.Contains(f.exts, ext) && (f.byName || !byName) {
			if f.raster {
				return imageKind
			}
			return f.kind
		}
	}
	return ""
}

// Extensions are the file extensions Detect accepts on their own. Content is
// examined first, so a supported file need not carry one of them.
var Extensions = func() (out []string) {
	for _, f := range formats {
		out = append(out, f.exts...)
	}
	return out
}()

// videoExtensions name the containers gloss takes as video.
var videoExtensions = formatOf("video").exts

// FormatGroup is one labelled line of what gloss opens, for people. The
// names of the formats are the same in every language; the app says the
// label, in English here, and the words around the names.
type FormatGroup struct {
	Label string
	Names []string
}

// FormatGroups are the lines of formats the landing page lists. Text goes
// on to plain text and source, 3D's names are meshes, and the last map is
// raster.
var FormatGroups = func() (out []FormatGroup) {
	for _, f := range formats {
		if f.name == "" {
			continue
		}
		if len(out) == 0 || out[len(out)-1].Label != f.group {
			out = append(out, FormatGroup{Label: f.group})
		}
		out[len(out)-1].Names = append(out[len(out)-1].Names, f.name)
	}
	return out
}()

// Types are the words --type takes, a picture of any kind being "image".
// TypeAliases are the other words taken, each with the one it stands for,
// and TypeWords all of them, an alias after its type.
var Types, TypeWords, TypeAliases = func() (list, words []string, aliases map[string]string) {
	list, words, aliases = []string{imageKind}, []string{imageKind}, map[string]string{}
	for _, f := range formats {
		if f.raster {
			continue
		}
		list = append(list, f.kind)
		words = append(append(words, f.kind), f.aliases...)
		for _, alias := range f.aliases {
			aliases[alias] = f.kind
		}
	}
	return list, words, aliases
}()

// kindGlobs are the globs of each --glob word.
var kindGlobs = func() map[string][]string {
	out := map[string][]string{}
	for _, f := range formats {
		for _, word := range f.globs {
			for _, ext := range f.exts {
				out[word] = append(out[word], "*"+ext)
			}
		}
	}
	return out
}()

// TypeExtension is the extension for a download of a content type, or "".
func TypeExtension(name string) string {
	for _, f := range formats {
		for _, t := range f.types {
			if t.name == name {
				if t.ext != "" {
					return t.ext
				}
				return f.exts[0]
			}
		}
	}
	return ""
}

// rasterSignature says whether b begins as a picture gloss decodes.
func rasterSignature(b []byte) bool {
	for _, f := range formats {
		if f.sniff != nil && f.sniff(b) {
			return true
		}
	}
	return false
}

// confinedKind says whether strict mode opens the kind.
func confinedKind(kind string) bool {
	f := formatOf(kind)
	return isRaster(kind) || (f != nil && f.confined)
}

// acceptWord says whether --accept takes the word, and acceptKind what a
// word that names one format stands for.
func acceptWord(word string) bool {
	switch word {
	case imageKind, "images", "image/*", "video/*", "map", "maps":
		return true
	}
	return slices.Contains(Types, acceptKind(word))
}

func acceptKind(word string) string {
	if kind, ok := TypeAliases[word]; ok {
		return kind
	}
	if word == "video/*" {
		return "video"
	}
	return word
}
