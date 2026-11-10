package document

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"math"
	"time"

	"nimbleterminal.dev/ntpicture/animation"
	"nimbleterminal.dev/nttypeset"
)

// TypesetRegion is an animated image placed in a typeset picture, in
// rendered-image pixels, with the player that animates it.
type TypesetRegion struct {
	Rect        image.Rectangle
	Player      *animation.Player
	Destination string
}

// TypesetLink is a web or document-local link hit area in rendered-image pixels.
type TypesetLink = nttypeset.Link

// TypesetMark is a stretch of a paragraph's text to tint, as a link's line.
type TypesetMark = nttypeset.Mark

// TypesetPlace is one end of a selection: a page point in layout pixels, or a
// rune of a paragraph of a block once placed.
type TypesetPlace = nttypeset.Place

// TypesetSelection is the text between two places, in either order.
type TypesetSelection = nttypeset.Selection

// Typeset zoom uses 10-percentage-point steps from 20% to 1600%; zero is 100%.
const (
	MinTypesetZoom = -8
	MaxTypesetZoom = 150
)

// TypesetZoomSize converts a viewport dimension to page pixels at the zoom step.
func TypesetZoomSize(size, zoom int) int {
	return max(1, size*10/(10+max(MinTypesetZoom, min(zoom, MaxTypesetZoom))))
}

// typesetLayoutWidth keeps the viewport fixed in device pixels while zoom
// changes the available line width in layout units. Exports retain their width.
func typesetLayoutWidth(q Request) int {
	width := int(math.Round(float64(typesetMeasure(q.Typesetting.Width)) * 150 / 72))
	if q.Typesetting.View != nil {
		width = TypesetZoomSize(width, q.Typesetting.View.Zoom)
	}
	return width
}

// TypesetViewport uses pixels at the 150-DPI reading scale. Nil on Request
// selects a numbered 800×1125 export slice instead of a continuous viewport.
type TypesetViewport struct {
	// Link asks to reveal the first occurrence of this document-local link.
	// Layout progresses only as far as its target, under the usual budget.
	Link              string
	Top, Height, Left int
	// Zoom counts signed 10-percentage-point steps relative to 100%.
	Zoom int
	// Chunk is a zero-based position in a long text document. Chunks is its
	// total chunk count on a result; Top remains local to that chunk.
	Chunk, Chunks int
	End           bool
	// Ahead asks the layout to go on past the view to the next block with a
	// picture, a link or a table in it, or to the end, without moving the
	// view: the next item is then among the result's Typeset.Items.
	Ahead bool
	// Last asks the layout to go on to the last block with an item in it,
	// for a step back from the first item round to the last.
	Last bool
	// Line asks for a file line at the top, where the first line sits at the
	// top of the page, for a document whose blocks are its lines; a result
	// says which line is at the top. Lines is how many the document has, on
	// a result; zero where blocks are not lines, as on a Markdown page.
	Line, Lines int
	// Numbers says the picture has a gutter of line numbers, on a result;
	// Chop, that its lines are laid out unwrapped.
	Numbers, Chop bool
	// Pixels is the size of the picture the viewer will show, in device
	// pixels. The raster is exactly that size, so the terminal picture is
	// copied, not resampled; the reading scale is unchanged. Zero rasters
	// at the layout scale.
	Pixels image.Point
	// Width is the page width the picture shows, set on a result: with Top,
	// Left and Height it maps a picture pixel back to the page.
	Width int
}

type typesetSession struct {
	files             fs.FS
	file              []Field
	typeset           *Markdown
	typesetEngine     *nttypeset.Engine
	typesetDocument   *nttypeset.Document
	typesetChunks     *nttypeset.Chunked
	typesetChunkShown *TypesetViewport
	typesetLineChunks *nttypeset.LineChunks
	typesetLineOffset int
	typesetLineCount  int
	direct            *nttypeset.Layout
	directOptions     nttypeset.LayoutOptions // The options direct was laid out with.
	typesetBase       string
	typesetAnimate    bool
	typesetDark       bool // The palette its Mermaid diagrams were drawn in.
	typesetKind       string
	typesetText       string
	typesetInfo       []Field
	typesetType       string
	typesetHash       [32]byte

	// The typeset document's decoded images, and its animation players, by
	// image destination. The layout knows only which images are animated.
	typesetImages     map[string]image.Image
	typesetAnimations map[string]*animation.Player
	typesetPaths      map[string]string // The files they were read from, as MarkdownImage.Path.
	typesetAlts       map[string]string // Their alt text, the first given for each.
}

func (s *typesetSession) current(q Request) bool {
	redraw := s.typeset.Diagrams > 0 && q.Theme.Dark != s.typesetDark
	if redraw || q.MarkdownMode != "typeset" || q.BaseDir != s.typesetBase || q.Type != s.typesetType || (q.Animate && !q.Preview) != s.typesetAnimate {
		return false
	}
	data, err := readFileFrom(s.files, q.Path)
	return err == nil && sha256.Sum256(data) == s.typesetHash
}

func (s *typesetSession) close() error { return nil }

func (s *typesetSession) render(q Request) Result {
	if s.typesetChunks != nil {
		return s.renderTypesetChunks(q)
	}
	return s.renderTypesetPage(q)
}

func (s *typesetSession) renderTypesetPage(q Request) (out Result) {
	out = Result{Theme: q.Theme.Name, Generation: q.Generation, Kind: s.typesetKind, Text: s.typesetText, Page: 1, Pages: 1,
		Typeset: TypesetPage{Source: s.typeset, Width: typesetMeasure(q.Typesetting.Width), FontKey: FontKey(q.Font, q.Mono)}}
	if q.Theme.Palette.Background.A == 0 {
		// Every theme's background is opaque: no palette is a caller's mistake,
		// and drawing the page in transparent black would hide it.
		out.Err = errors.New("typeset page has no theme palette")
		return
	}
	ctx := q.Context
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// fail reports a library error. A cancelled request leaves a consistent
	// layout behind, which the next request takes up where it was; a layout
	// that failed of itself is not kept.
	fail := func(err error) Result {
		out.Err = err
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			s.direct = nil
		}
		return out
	}
	changed, err := setTypesetFonts(s.typesetEngine, q.Font, q.Mono)
	if err != nil {
		out.Err = err
		return
	}
	doc := s.typesetDocument
	width := typesetLayoutWidth(q)
	numbers := q.Typesetting.LineNumbers && doc.Lines
	chop := q.Typesetting.Chop && doc.Lines
	options := nttypeset.LayoutOptions{Numbers: numbers, Chop: chop, LineOffset: s.typesetLineOffset, LineCount: s.typesetLineCount}
	old := s.direct
	if old == nil || old.Width() != width || changed || s.directOptions != options {
		s.direct, err = s.typesetEngine.Layout(doc, width, options)
		if err != nil {
			return fail(err)
		}
		s.directOptions = options
	}
	lay := s.direct
	top, height, left, zoom := 0, 1125, 0, 0
	if q.Typesetting.View != nil {
		v := q.Typesetting.View
		top, height, left, zoom = max(0, min(v.Top, 1125*MaxPages)), max(1, min(v.Height, 4096)), max(0, v.Left), max(MinTypesetZoom, min(v.Zoom, MaxTypesetZoom))
		if old != nil && old != lay && top > 0 {
			// Anchor the visible block when line wrapping changes above it.
			was := old.Starts()
			index := 0
			for i, y := range was {
				if y <= top {
					index = i
				}
			}
			if err := lay.EnsureBlock(ctx, index); err != nil {
				return fail(err)
			}
			if starts := lay.Starts(); index < len(starts) && index < len(was) {
				offset := max(0, top-was[index])
				// A paragraph can become much shorter after zoom-out. Keep
				// its old offset inside the same block rather than jumping
				// into following content.
				bounds := lay.Bounds()
				if index < len(bounds) && !bounds[index].Empty() {
					offset = min(offset, max(0, bounds[index].Max.Y-starts[index]-1))
				}
				top = starts[index] + offset
			}
		}
		if v.Line > 0 && doc.Lines {
			index := min(v.Line, len(doc.Blocks)) - 1
			if err := lay.EnsureBlock(ctx, index); err != nil {
				return fail(err)
			}
			if starts := lay.Starts(); index >= 0 && index < len(starts) {
				top = max(0, starts[index]-50)
			}
		}
		if v.End {
			if err := lay.Complete(ctx); err != nil {
				return fail(err)
			}
			top = max(0, lay.Extent()-TypesetZoomSize(height, zoom))
		}
		if v.Ahead {
			if err := lay.EnsureBlock(ctx, nextItemBlock(doc.Blocks, lay.Laid())); err != nil {
				return fail(err)
			}
		}
		if last := lastItemBlock(doc.Blocks); v.Last && last >= 0 {
			if err := lay.EnsureBlock(ctx, last); err != nil {
				return fail(err)
			}
		}
		if _, ok := FootnotePeer(v.Link); ok {
			r, found, err := lay.Find(ctx, v.Link)
			if err != nil {
				return fail(err)
			}
			if found {
				top, left = max(0, r.Min.Y-20), max(0, r.Min.X-50)
			}
		}
	} else {
		if err := lay.Complete(ctx); err != nil {
			return fail(err)
		}
		out.Pages = max(1, (lay.Extent()+1124)/1125)
		if err := pastEnd(q, out.Pages, "slice", "typeset text"); err != nil {
			out.Err = err
			return
		}
		out.Page = max(1, min(q.Page, out.Pages))
		top = (out.Page - 1) * 1125
	}
	height = TypesetZoomSize(height, zoom)
	if err := lay.Ensure(ctx, top+height); err != nil {
		return fail(err)
	}
	done := lay.Done()
	if q.Typesetting.View != nil && done {
		top = min(top, max(0, lay.Extent()-height))
	}
	left = min(left, max(0, max(lay.Width(), lay.ExtentX()+50)-width))
	scale := float64(max(36, min(q.DPI, 600))) / 150
	if q.DPI == 0 {
		scale = 1
	}
	if q.MaxEdge > 0 {
		scale = float64(q.MaxEdge) / float64(max(width, height))
	}
	var pixels image.Point
	if q.Typesetting.View != nil {
		if p := q.Typesetting.View.Pixels; p.X > 0 && p.Y > 0 {
			pixels = p
			scale = float64(p.X) / float64(width)
		}
		out.Typeset.View = &TypesetViewport{Top: top, Height: height, Left: left, Zoom: zoom, Pixels: pixels, Width: width, Numbers: numbers, Chop: chop}
		if doc.Lines {
			out.Typeset.View.Lines, out.Typeset.View.Line = len(doc.Blocks), lay.LineAt(top)
		}
		out.Typeset.Done = done
		out.Typeset.Extent = lay.Extent()
	}
	view := nttypeset.View{Top: top, Left: left, Width: width, Height: height, Scale: scale, Pixels: pixels}
	size := view.Size()
	if w, h := size.X, size.Y; w > MaxPixels/h {
		out.Err = fmt.Errorf("typeset raster exceeds %d pixels", MaxPixels)
		return
	}
	if q.Animate && !q.Preview {
		for _, im := range lay.Images(view) {
			if player := s.typesetAnimations[im.Key]; player != nil {
				out.Typeset.Animated = append(out.Typeset.Animated, TypesetRegion{Rect: im.Rect, Player: player, Destination: im.Key})
			}
		}
	}
	opts := nttypeset.RasterOptions{Palette: q.Theme.Palette, OmitAnimated: len(out.Typeset.Animated) > 0, Marks: q.Typesetting.Marks}
	out.Typeset.Marks = append([]TypesetMark(nil), q.Typesetting.Marks...)
	if q.Typesetting.Select != nil {
		asked := *q.Typesetting.Select
		out.Typeset.Asked = &asked
		sel, err := lay.Select(ctx, asked)
		if err != nil {
			return fail(err)
		}
		if sel != nil {
			places := sel.Places()
			opts.Selection = sel
			out.Typeset.Selection, out.Typeset.Selected = &places, sel.Text()
		}
	}
	picture, err := lay.Raster(ctx, view, opts)
	if err != nil {
		return fail(err)
	}
	// The focus is drawn into the page before the animations' frames go in:
	// it lies outside them, so none covers it, and it shows in glyphs and
	// under Kitty alike.
	if len(q.Typesetting.Focus) > 0 {
		out.Typeset.Focus = append([]image.Rectangle(nil), q.Typesetting.Focus...)
		outlineFocus(picture, view, q.Typesetting.Focus, q.Theme.Palette)
	}
	if len(out.Typeset.Animated) > 0 {
		// The page is drawn once, without its animated images: the composite
		// puts their current frames in. Drawing them here too would be a second
		// raster and a resample of each first frame, thrown away.
		out.Typeset.AnimationBase = picture
	} else {
		out.Image = picture
	}
	if q.Animate && !q.Preview && (len(out.Typeset.Animated) > 0 || q.Typesetting.Playback != nil) {
		base := out.Typeset.AnimationBase
		if base == nil {
			base = out.Image
		}
		previous := q.Typesetting.Playback
		if q.Reload {
			previous = nil
		}
		ctx := q.Context
		if ctx == nil {
			ctx = context.Background()
		}
		regions := make([]animation.Region, 0, len(out.Typeset.Animated))
		for _, r := range out.Typeset.Animated {
			regions = append(regions, animation.Region{Rect: r.Rect, Player: r.Player, Key: r.Destination})
		}
		playback, err := animation.NewCompositeImmutable(ctx, base, regions, previous)
		if err != nil {
			out.Err = err
			return
		}
		out.Typeset.Playback = playback
		out.Image = out.Typeset.Playback.Image()
	}
	out.Typeset.Links = lay.Links(view)
	if q.Typesetting.View != nil && s.typesetKind == "markdown" {
		out.Typeset.Items = s.typesetItems(lay)
		out.Typeset.ItemsAll = lay.Laid() > lastItemBlock(doc.Blocks)
	}
	out.Info = append(append([]Field(nil), s.file...), s.typesetInfo...)
	out.Info = append(out.Info, fontFields(s.typesetEngine)...)
	return
}
