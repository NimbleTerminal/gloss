package document

import (
	"image/color"
	"time"
)

// Settings are what was asked about how documents are read and drawn: the
// same for the viewer and for every headless mode, which is why they are kept
// here, below both. A host fills them from its options; Request turns them
// into what the loader is asked for one file.
type Settings struct {
	Type         string // The format every file is read as, over detection; empty detects.
	MarkdownMode string
	Typeset      bool
	LineNumbers  bool   // Show file line numbers in text and typeset views of line-based documents.
	ChopLines    bool   // Cut long lines at the right edge instead of wrapping them, as less -S does.
	Theme        string // As asked for: auto, light, dark, a name or a file; the caller resolves it.
	Lang         string // The user's language tag, as es-MX; "" is English, and leaves handoff pages to the browser.
	Font, Mono   string
	Page, DPI    int
	MaxEdge      int // An export's raster target; zero keeps each exporter's default.
	// Render3D names how meshes are drawn: auto or empty tries the GPU.
	Render3D string
	// Columns picks the columns of every sheet to show; the rest are hidden.
	Columns ColumnFilter
	// Parts picks the parts of every 3MF to show; the rest are left out.
	Parts PartFilter
	// Up is the axis STL, OBJ and PLY files treat as up, "y" or "z"; empty
	// takes each format's usual one.
	Up string
	// Color paints the faces of a mesh that its file left plain.
	Color        *color.RGBA
	Views        []View          // Views of a mesh asked for: the first is where the viewer starts.
	Times        []time.Duration // Moments of a video asked for: an export draws them, the viewer starts at the first.
	Stdin        string          // The file standard input was read into, if one of the files is it.
	MarkdownBase string          // Base directory for piped Markdown assets.
}

// IsStdin says whether path is the file standard input was read into.
func (s Settings) IsStdin(path string) bool { return s.Stdin != "" && path == s.Stdin }

// TypesetOn says whether documents are asked for as typeset pages.
func (s Settings) TypesetOn() bool { return s.Typeset || s.MarkdownMode == "typeset" }

// OnCPU reports whether meshes are to be drawn without the GPU: Render3D
// names a renderer, and any but auto is one of the CPU's.
func (s Settings) OnCPU() bool { return s.Render3D != "auto" && s.Render3D != "" }

// Request is what the loader is asked for path under these settings, in the
// theme the caller resolved. It is the one place a setting becomes a request
// field: the viewer and the exporters add only what is theirs, the page on
// screen or the exactness an export needs.
func (s Settings) Request(path string, theme Theme) Request {
	q := Request{Path: path, Type: s.Type, MarkdownMode: s.MarkdownMode, Typeset: s.Typeset,
		Typesetting: TypesetRequest{LineNumbers: s.LineNumbers, Chop: s.ChopLines},
		Theme:       theme, Locale: Locale{Tag: s.Lang}, Font: s.Font, Mono: s.Mono,
		Page: s.Page, DPI: s.DPI, Parts: s.Parts, Up: s.Up, Color: s.Color, Stdin: s.IsStdin(path)}
	if q.Stdin {
		q.BaseDir = s.MarkdownBase
	}
	return q
}
