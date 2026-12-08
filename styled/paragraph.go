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
	text     *Text                    // a Paragraph is a styled text
	original Text                     // complete paragraph, retained for independent line extraction
	Offset   uint64                   // the paragraph's start position in terms of positions of the embedding text.
	cutoff   uint64                   // cut off text due to line wrapping
	eBidiDir bidi.Direction           // embedding bidi text direction
	levels   *bidi.ResolvedLevels     // legacy, mutable single-scope levels
	analysis *bidi.Analysis           // independent scopes in original paragraph coordinates
	markup   bidi.OutOfLineBidiMarkup // retained only for the deprecated levels API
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
// must give a stable result for each position for the paragraph's lifetime:
// the deprecated BidiLevels method may query it again. Literal isolates end at
// bidi scope boundaries; callers must supply any continuing external isolates
// at each new scope boundary.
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
	para.original = *para.text
	para.markup = m
	return para, nil
}

// Style styles a run using byte offsets in the current remaining paragraph.
// It also updates the retained original styles used by subsequent Line calls;
// previously extracted lines keep their own style snapshots.
func (text *Paragraph) Style(style Style, from, to uint64) (*Paragraph, error) {
	if text == nil || text.text == nil {
		return nil, ErrIllegalArguments
	}
	t, err := text.text.Style(style, from, to)
	if err != nil {
		return nil, err
	}
	original := t
	if text.cutoff > 0 {
		// Style uses remaining-text coordinates and clamps the end to its length.
		original, err = text.original.Style(style, text.cutoff+from, text.cutoff+min(to, text.Raw().Len()))
		if err != nil {
			return nil, err
		}
	}
	text.original = original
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
// Paragraph retains its original text for Line, including after WrapAt. If using
// the analysis directly, keep the original Raw() cord for source slicing, since
// Raw() exposes only remaining text after wrapping. Extracted line levels are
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
// It is resolved lazily from the original text on first access, then cached.
//
// Deprecated: use BidiAnalysis for scope-aware analysis and line extraction.
func (text *Paragraph) BidiLevels() *bidi.ResolvedLevels {
	if text == nil || text.analysis == nil {
		return nil
	}
	if text.levels == nil {
		text.levels = bidi.ResolveParagraph(text.original.Raw().Reader(), text.markup,
			bidi.DefaultDirection(text.eBidiDir), bidi.IgnoreParagraphSeparators(true))
		if text.cutoff > 0 {
			_, text.levels = text.levels.Split(text.cutoff, true)
		}
		text.markup = nil
	}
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

// WrapAt consumes the next line, ending at original-paragraph byte offset pos.
// It uses Line to validate boundaries, apply L1, and return a line-local ordering.
// The remaining text and styles change only on success. Requests crossing bidi
// scope boundaries fail; callers must select mandatory breaks themselves.
// Line remains available for independent extraction of previously consumed text.
func (para *Paragraph) WrapAt(pos uint64) (*Text, *bidi.Ordering, error) {
	if para == nil || para.text == nil || para.analysis == nil {
		return nil, nil, ErrIllegalArguments
	}
	if pos < para.cutoff {
		return nil, nil, ErrIndexOutOfBounds
	}
	line, ordering, err := para.Line(para.cutoff, pos)
	if err != nil {
		return nil, nil, err
	}
	var rest Text
	if pos < para.analysis.Len() {
		rest, err = para.original.Section(pos, para.analysis.Len())
		if err != nil {
			return nil, nil, err
		}
	}
	if para.levels != nil {
		_, para.levels = para.levels.Split(pos-para.cutoff, true)
	}
	para.text = &rest
	para.cutoff = pos
	return line, ordering, nil
}
