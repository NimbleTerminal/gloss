package document

import (
	"context"
	"fmt"

	"github.com/alecthomas/chroma/v2/styles"
	"nimbleterminal.dev/nttypeset"
)

// Large interactive text is a lazy sequence of bounded AST documents. The
// shared chunk cache also accepts semantic AST sources (e.g. chat messages);
// neither the parser's whole-file limits nor Layout's limits are raised.
func (l *Loader) loadTypesetChunks(q Request, data []byte, file []Field) Result {
	fail := func(err error) Result { return Result{Generation: q.Generation, Kind: "text", Err: err} }
	doc, err := ReadText(q.Path, data)
	if err != nil {
		return fail(err)
	}
	// Apply the same terminal-control normalization as the regular source view.
	text := cleanMarkdownSource([]byte(doc.Plain))
	source, err := nttypeset.NewLineChunks(q.Context, text, doc.language, styles.Get("github"))
	if err != nil {
		return fail(err)
	}
	eng, err := newTypesetEngine(q.Font, q.Mono)
	if err != nil {
		return fail(err)
	}
	chunks, err := eng.NewChunked(source)
	if err != nil {
		return fail(err)
	}
	// The text-mode representation remains bounded; typeset traversal includes
	// every line, so its info panel must not claim the text-mode prefix is all.
	doc.shown = 0
	s := l.newTypesetSession(q, data, file, "text", &Markdown{Source: doc.Markdown}, text, doc.fields(q.Locale), eng, nil)
	s.typesetLineChunks, s.typesetChunks = source, chunks
	return s.render(q)
}

func (s *typesetSession) renderTypesetChunks(q Request) Result {
	chunks, source := s.typesetChunks, s.typesetLineChunks
	fail := func(err error) Result { return Result{Generation: q.Generation, Kind: s.typesetKind, Err: err} }
	if q.Typesetting.View == nil {
		return fail(fmt.Errorf("large typeset text requires an interactive viewport"))
	}
	if q.Context == nil {
		q.Context = context.Background()
	}
	if err := q.Context.Err(); err != nil {
		return fail(err)
	}
	if _, err := setTypesetFonts(s.typesetEngine, q.Font, q.Mono); err != nil {
		return fail(err)
	}
	v := *q.Typesetting.View
	index := max(0, min(v.Chunk, chunks.Chunks()-1))
	if v.End {
		index = chunks.Chunks() - 1
	}
	globalLine := v.Line
	if globalLine > 0 {
		index = source.ChunkForLine(globalLine)
	}
	if v.Top < 0 && index > 0 && !v.End && globalLine == 0 {
		index--
		v.End = true
	}
	width := typesetLayoutWidth(q)
	// At most one boundary is crossed per request. Even a large scroll delta
	// cannot force a pass over the whole history before producing a viewport.
	for attempt := 0; attempt < 2; attempt++ {
		first, _ := source.LineRange(index)
		options := nttypeset.LayoutOptions{Numbers: q.Typesetting.LineNumbers, Chop: q.Typesetting.Chop, LineOffset: first - 1, LineCount: source.Lines()}
		chunk, err := chunks.At(q.Context, index, width, options)
		if err != nil {
			return fail(err)
		}
		// Preserve the visible block across font, gutter, chop and width changes.
		old := s.direct
		previous := s.typesetChunkShown
		if previous != nil && previous.Chunk == index && old != nil && old != chunk.Layout && v.Top > 0 && !v.End && globalLine == 0 {
			was := old.Starts()
			block := old.LineAt(v.Top) - 1
			if err := chunk.Layout.EnsureBlock(q.Context, block); err != nil {
				return fail(err)
			}
			if starts := chunk.Layout.Starts(); block < len(starts) && block < len(was) {
				// LineAt includes the reading margin; a negative offset keeps
				// a go-to-line target below that margin after reflow.
				offset := v.Top - was[block]
				bounds := chunk.Layout.Bounds()
				if block < len(bounds) && !bounds[block].Empty() {
					offset = min(offset, max(0, bounds[block].Max.Y-starts[block]-1))
				}
				v.Top = max(0, starts[block]+offset)
			}
		}
		s.typesetDocument, s.direct, s.directOptions = chunk.Document, chunk.Layout, options
		s.typesetLineOffset, s.typesetLineCount = first-1, source.Lines()
		local := q
		local.Typesetting.View = &v
		if globalLine > 0 {
			v.Line = max(1, min(globalLine-first+1, len(chunk.Document.Blocks)))
		}
		if index != q.Typesetting.View.Chunk {
			// A selection's places and picture rectangles belong to the displayed
			// chunk. Never reinterpret them as places in a neighboring AST.
			local.Typesetting.Select, local.Typesetting.Focus, local.Typesetting.Marks = nil, nil, nil
		}
		// Reuse the normal renderer with this bounded document and shared engine.
		result := s.renderTypesetPage(local)
		if result.Err != nil {
			return result
		}
		shown := result.Typeset.View
		if shown == nil {
			return fail(fmt.Errorf("typeset chunk returned no viewport"))
		}
		bottom := max(0, result.Typeset.Extent-shown.Height)
		atBottom := previous != nil && previous.Chunk == index && previous.Top >= bottom
		sameLayout := old == chunk.Layout && previous != nil && previous.Height == shown.Height && previous.Zoom == shown.Zoom
		if attempt == 0 && atBottom && sameLayout && !v.End && globalLine == 0 && result.Typeset.Done && v.Top > bottom && index+1 < chunks.Chunks() {
			index++
			v.Top, v.Left, v.Line = 0, 0, 0
			continue
		}
		shown.Chunk, shown.Chunks = index, chunks.Chunks()
		shown.Line += first - 1
		shown.Lines = source.Lines()
		if index != q.Typesetting.View.Chunk && q.Typesetting.Select != nil {
			asked := *q.Typesetting.Select
			result.Typeset.Asked = &asked
		}
		saved := *shown
		s.typesetChunkShown = &saved
		// Chunk-local layout completion is not the end of the whole history.
		result.Typeset.Done = result.Typeset.Done && index == chunks.Chunks()-1
		return result
	}
	return fail(fmt.Errorf("typeset chunk navigation did not settle"))
}
