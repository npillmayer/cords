package styled

import (
	"io"

	"github.com/npillmayer/cords/btree"
	"github.com/npillmayer/cords/cordext"
	"github.com/npillmayer/uax/bidi"
)

// Paragraph represents a styled paragraph of text. It usually is a substring of
// a styled text, but differs from a text insofar as it may be prepared for output.
// Outputting styled text in general includes identifying runs of bidirectional
// text, which is an operation defined on paragraphs (at least by Unicode Annex #9).
// Moreover, output of styled text may include breaking up paragraphs into lines.
// Linebreaking in turn interacts with the handling of runs of bidirectional text,
// which in a sense restricts line-breaking to paragraphs.
//
// After a styled paragraph has been created, e.g., by copying out a section from
// a styled text, it's textual content is not to change any more. However, it is
// allowed to change styles for spans of a paragraph's text.
//
// Offset is the paragraph's start position in terms of byte positions of the embedding
// text. It is provided when creating a paragraph and held solely for a client's
// bookkeeping purposes. The functions of this package do not in any way depend on it.
type Paragraph struct {
	text     *Text                // a Paragraph is a styled text
	Offset   uint64               // the paragraph's start position in terms of positions of the embedding text.
	cutoff   uint64               // cut off text due to line wrapping
	eBidiDir bidi.Direction       // embedding bidi text direction
	levels   *bidi.ResolvedLevels // legacy, mutable single-scope levels
	analysis *bidi.Analysis       // independent scopes in original paragraph coordinates
}

// ParagraphFromText creates a styled paragraph from a segment of a styled text.
// Parameters `from` and `to` denote the half-open byte interval in text.
// The paragraph keeps its own Text value, sharing the persistent text and style
// trees. Subsequent reassignment of the caller's Text does not change it.
//
// Paragraphs may contain left-to-right text as well as right-to-left text.
// Clients should provide the overall Bidi context to apply, together with an
// optional function providing directional isolate markup. BidiAnalysis returns
// independently resolved bidi scopes within this one layout paragraph. embBidi
// supplies the base direction for every scope; it is not first-strong detection.
// Apply any document whitespace processing before calling this function.
// Invalid UTF-8 and other bidi analysis errors return a nil paragraph and an error.
//
// Markup callback positions are UTF-8 byte offsets from the start of the selected
// paragraph, even when from is nonzero, and do not restart at internal scope
// boundaries. The callback may be called at scope starts and ends, including
// zero and the paragraph length. It returns bidi.Markup* constants or zero and
// must give a stable result for each position: the compatibility analysis may
// query positions again. Literal isolates end at bidi scope boundaries; callers
// must supply any continuing external isolates at each new scope boundary.
//
// A paragraph remembers the `from` parameter in member `Offset`.
func ParagraphFromText(text *Text, from, to uint64, embBidi bidi.Direction,
	m bidi.OutOfLineBidiMarkup) (*Paragraph, error) {
	//
	if text == nil {
		return nil, ErrIllegalArguments
	}
	para := &Paragraph{
		Offset:   from,
		eBidiDir: embBidi,
	}
	if from == 0 && to == text.Raw().Len() {
		snapshot := *text
		para.text = &snapshot
	} else {
		section, err := text.Section(from, to)
		if err != nil {
			return nil, err
		}
		para.text = &section
	}
	analysis, err := bidi.Analyze(para.text.Raw().Reader(), m, bidi.DefaultDirection(embBidi))
	if err != nil {
		return nil, err
	}
	para.analysis = analysis
	// Retain the old representation until BidiStyleRanges and WrapAt migrate.
	// It must not be used as a substitute for the independently resolved scopes.
	para.levels = bidi.ResolveParagraph(para.text.Raw().Reader(), m, bidi.DefaultDirection(embBidi), bidi.IgnoreParagraphSeparators(true))
	return para, nil
}

// Style styles a run of text of a styled paragraph, given the start and end position.
func (text *Paragraph) Style(style Style, from, to uint64) (*Paragraph, error) {
	t, err := text.text.Style(style, from, to)
	if err != nil {
		return nil, err
	}
	text.text = &t
	return text, nil
}

// Raw returns the underlying raw text of the paragraph.
func (text *Paragraph) Raw() cordext.CordEx[btree.NO_EXT] {
	return text.text.Raw()
}

// BidiAnalysis returns the reusable analysis of the original paragraph text.
// Positions in its logical segments, separators, and extracted lines are
// half-open UTF-8 byte intervals relative to the paragraph at construction.
// Add Offset to map them to the enclosing text. Positions do not restart at
// internal scope boundaries and are not rebased by WrapAt.
//
// Style changes and legacy level operations do not change this analysis.
// Analysis does not retain source text; keep the original Raw() cord if it is
// needed after consuming the paragraph with WrapAt. Extracted line levels are
// independent and may be modified. Treat the returned analysis as read-only.
// A nil or zero-value Paragraph has no analysis and returns nil.
func (para *Paragraph) BidiAnalysis() *bidi.Analysis {
	if para == nil {
		return nil
	}
	return para.analysis
}

// BidiLevels returns the legacy mutable levels for the remaining paragraph.
// This representation treats internal paragraph separators as whitespace;
// it does not represent independently resolved scopes. WrapAt consumes it.
//
// Deprecated: use BidiAnalysis for scope-aware analysis and line extraction.
func (text *Paragraph) BidiLevels() *bidi.ResolvedLevels {
	return text.levels
}

// StyleAt returns the active style at text position pos, together with an
// index relative to the start of the style run.
//
// Calls [StyleAt] from [styled.Text].
func (text *Paragraph) StyleAt(pos uint64) (Style, uint64, error) {
	sty, i, err := text.text.StyleAt(pos)
	if err != nil {
		return nil, pos, err
	}
	return sty, i, nil
}

// Reader returns an io.Reader for the raw text of the paragraph (without styles).
func (text *Paragraph) Reader() io.Reader {
	return text.text.Raw().Reader()
}

// WrapAt splits off a front segment (usually a “line”) from a paragraph.
// The returned text is the front segment, and the paragraph is updated to
// contain the remaining text.
//
// Style runs and Bidi levels are handled correctly in the returned text, as
// well as for the remaining text in the paragraph.
func (para *Paragraph) WrapAt(pos uint64) (*Text, *bidi.Ordering, error) {
	if para == nil || para.text == nil {
		return nil, nil, ErrIllegalArguments
	}
	if pos < para.cutoff {
		return nil, nil, ErrIndexOutOfBounds
	}
	pos -= para.cutoff
	if pos >= para.Raw().Len() {
		tracer().Infof("Paragraph.WrapAt(EOT)")
	}
	tracer().Infof("  Levels = %v", para.BidiLevels())
	line, p, err := para.text.Raw().Split(pos)
	if err != nil {
		return nil, nil, err
	}
	para.text.text = p
	text := &Text{
		text: line,
	}
	p_runs := pipeFor(para.text.runs)
	switch p_runs.err {
	case nil:
		lineRuns, paraRuns, splitErr := para.text.runs.SplitAt(pos)
		if splitErr != nil {
			return nil, nil, splitErr
		}
		text.runs = lineRuns
		para.text.runs = paraRuns
	case ErrVoidRuns:
		// Unstyled paragraph: keep both sides unstyled.
	default:
		return nil, nil, p_runs.err
	}
	var lineLev *bidi.ResolvedLevels
	lineLev, para.levels = para.levels.Split(pos, true)
	tracer().Infof("para.levels = %v", para.levels)
	lineRuns := lineLev.Reorder()
	para.cutoff += text.Raw().Len()
	return text, lineRuns, nil
}
