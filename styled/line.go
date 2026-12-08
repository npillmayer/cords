package styled

import (
	"bufio"
	"io"

	"github.com/npillmayer/uax/bidi"
	unicodebidi "golang.org/x/text/unicode/bidi"
)

// Line extracts [from,to) without consuming the paragraph. Inputs are UTF-8 byte
// offsets in the original paragraph, excluding Paragraph.Offset, even after
// WrapAt. The returned Text and Ordering both use line-local byte coordinates.
// Add from to recover analysis positions and Offset+from for source positions.
//
// Each call returns independent text/style values and a fresh visual ordering.
// Line applies UAX#9 L1 using original character classes before reordering,
// including on the final line. It does not choose line or grapheme boundaries.
// Styles reflect the paragraph's current styles; later styling or wrapping does
// not alter an already extracted line. The original source is retained so lines
// can be extracted repeatedly or out of order, including after WrapAt.
//
// A line may include its terminating separator or omit it. Separator bytes stay
// in the returned Text but are omitted, along with isolate controls, from visual
// segments. Empty and separator-only lines are valid and may have no visual runs.
// Reversed/out-of-bounds intervals, UTF-8/CRLF interiors, and intervals crossing
// bidi scopes are rejected. Scope crossings return *bidi.ScopeBoundaryError.
func (para *Paragraph) Line(from, to uint64) (*Text, *bidi.Ordering, error) {
	if para == nil || para.text == nil || para.analysis == nil {
		return nil, nil, ErrIllegalArguments
	}
	if from > to || to > para.analysis.Len() {
		return nil, nil, ErrIndexOutOfBounds
	}
	levels, err := para.analysis.Line(from, to)
	if err != nil {
		return nil, nil, err
	}
	var line Text
	if from < to {
		line, err = para.original.Section(from, to)
		if err != nil {
			return nil, nil, err
		}
	}
	if err := applyLineL1(levels, line.Raw().Reader(), from, to); err != nil {
		return nil, nil, err
	}
	// Split at the start keeps the whole nonempty line in the suffix and rebases
	// nested isolate positions too. Empty lines have no visual segments to rebase.
	if from < to {
		_, levels = levels.Split(from, true)
	}
	return &line, levels.Reorder(), nil
}

// applyLineL1 identifies eligible spans from original bidi classes, not resolved
// directions. Reset whitespace/isolate sequences at line end and before each
// segment or paragraph separator, including internal tabs (class S).
func applyLineL1(levels *bidi.ResolvedLevels, input io.Reader, from, to uint64) error {
	reader := bufio.NewReader(input)
	pos, resetFrom := from, from
	for {
		r, size, err := reader.ReadRune()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		pos += uint64(size)
		props, _ := unicodebidi.LookupRune(r)
		switch props.Class() {
		case unicodebidi.WS, unicodebidi.LRI, unicodebidi.RLI, unicodebidi.FSI, unicodebidi.PDI:
			// Keep the start of the potential reset sequence.
		case unicodebidi.S, unicodebidi.B:
			if err := levels.ApplyL1(resetFrom, pos); err != nil {
				return err
			}
			resetFrom = pos
		default:
			resetFrom = pos
		}
	}
	return levels.ApplyL1(resetFrom, to)
}
