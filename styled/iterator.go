package styled

import (
	"fmt"
	"io"
	"iter"
	"math"

	"github.com/npillmayer/uax/bidi"
	gobidi "golang.org/x/text/unicode/bidi"
)

// StyleChange holds a style and the text position where the style run starts.
type StyleChange struct {
	Style    Style
	Position uint64 // text position in bytes
	Length   uint64 // length of the run in bytes
}

func (bsc StyleChange) String() string {
	return fmt.Sprintf("StCh{St=%v, Pos=%d, Len=%d}",
		bsc.Style, bsc.Position, bsc.Length)
}

// EachStyleRun applies a function to each run of a single style.
// pos is the text position of this run of text within the overall
// styled text.
//
// This may be thought of as a “push”-interface to access style runs for a text.
// For a “pull”-interface please refer to interface `itemized.Iterator`.
func (t Text) EachStyleRun(fn func(content string, sty Style, pos uint64) error) error {
	if fn == nil {
		return ErrIllegalArguments
	} else if t.isUnstyled() {
		return nil
	}
	return t.eachStyleRun(0, func(content string, sty Style, pos, _ uint64) error {
		return fn(content, sty, pos)
	})
}

func (t Text) eachStyleRun(offset uint64,
	fn func(content string, sty Style, pos, length uint64) error) error {
	//
	if fn == nil {
		return ErrIllegalArguments
	} else if t.isUnstyled() {
		return nil
	}
	var pos uint64
	var err error
	t.runs.tree.ForEachItem(func(item Run) bool {
		if err != nil {
			return false
		}
		length := item.length
		content, reportErr := t.Raw().Report(pos, length)
		if reportErr != nil {
			err = reportErr
			return false
		}
		err = fn(content, item.style, offset+pos, length)
		pos += length
		return err == nil
	})
	return err
}

var voidIter = func(yield func(StyleChange, io.Reader) bool) {}

// StyleRanges is an iterator over the style runs of a styled text.
// It returns [StyleChange]s and [io.Reader]s for each run.
// Each traversal has independent state and readers and may stop early.
func (t Text) StyleRanges() iter.Seq2[StyleChange, io.Reader] {
	if t.IsVoid() {
		return voidIter
	}
	if t.isUnstyled() {
		return func(yield func(StyleChange, io.Reader) bool) {
			rnge := StyleChange{Style: nil, Position: 0, Length: t.text.Len()}
			yield(rnge, t.text.Reader())
		}
	}
	return func(yield func(StyleChange, io.Reader) bool) {
		var offset uint64
		t.runs.tree.ForEachItem(func(run Run) bool {
			rnge := StyleChange{
				Style:    run.style,
				Position: offset,
				Length:   run.length,
			}
			reader := t.text.BoundedReader(offset, offset+run.length)
			if !yield(rnge, reader) {
				return false
			}
			offset += run.length
			return true
		})
	}
}

// StyleRuns returns a slice of style runs for a styled text.
// This is a convenience function. If clients want to avoid slice allocation,
// they should use one of the iterators.
func (text *Text) StyleRuns() []StyleChange {
	if text == nil {
		return []StyleChange{}
	}
	var runs []StyleChange
	for run, _ := range text.StyleRanges() {
		runs = append(runs, run)
	}
	return runs
}

// ---Paragraph Iterators ----------------------------------------------------

// StyleRanges is an iterator over the style runs of a styled text.
// It returns [StyleChange]s and [io.Reader]s for each run.
func (para *Paragraph) StyleRanges() iter.Seq2[StyleChange, io.Reader] {
	return para.text.StyleRanges()
}

// BidiStyleChange describes a logical interval of one style and resolved direction.
type BidiStyleChange struct {
	Style    Style
	Position int // text position in bytes
	Length   int // length of the run in bytes
	BidiDir  gobidi.Direction
}

func (bsc BidiStyleChange) String() string {
	return fmt.Sprintf("BidiStCh{st=%v, pos=%d, len=%d, bidi=%v}",
		bsc.Style, bsc.Position, bsc.Length, (bidiDirString(bsc.BidiDir)))
}

func bidiDirString(d gobidi.Direction) string {
	switch d {
	case gobidi.LeftToRight:
		return "LTR"
	case gobidi.RightToLeft:
		return "RTL"
	default:
		return "?"
	}
}

// BidiStyleRanges intersects style runs with BidiAnalysis logical segments,
// including nested isolates, for shaping in source order. It omits separators
// and isolate controls, so returned intervals may have gaps. Separator metadata
// remains available through BidiAnalysis().Separators(). Isolate boundaries are
// preserved even when adjacent intervals have equal styles and directions.
//
// Positions are byte offsets in the current remaining paragraph, as in Raw().
// After WrapAt, add the consumed byte count to map them to BidiAnalysis offsets;
// additionally add Offset to obtain enclosing-text positions.
//
// The iterator captures the current text, styles, and consumed byte count when
// called. Each traversal is independent, may stop early, and yields fresh bounded
// readers. Later styling or wrapping does not change this snapshot. Nil or
// uninitialized paragraphs and paragraphs without shaping text yield no ranges.
func (para *Paragraph) BidiStyleRanges() iter.Seq2[BidiStyleChange, io.Reader] {
	if para == nil || para.text == nil || para.analysis == nil {
		return func(func(BidiStyleChange, io.Reader) bool) {}
	}
	text, analysis, cutoff := *para.text, para.analysis, para.cutoff
	return func(yield func(BidiStyleChange, io.Reader) bool) {
		if text.IsVoid() {
			return
		}
		next, stop := iter.Pull(analysis.LogicalSegments())
		defer stop()
		segment, ok := next()
		// Both streams are ordered. Retain a segment across style boundaries and
		// advance past gaps without treating their bytes as shaping text.
		for run, _ := range text.StyleRanges() {
			runFrom := cutoff + run.Position
			runTo := runFrom + run.Length
			for ok && segment.To <= runFrom {
				segment, ok = next()
			}
			for ok && segment.From < runTo {
				from := max(runFrom, segment.From) - cutoff
				to := min(runTo, segment.To) - cutoff
				if from < to {
					assert(to <= math.MaxInt, "paragraph length overflow")
					dir := gobidi.LeftToRight
					if segment.Dir == bidi.RightToLeft {
						dir = gobidi.RightToLeft
					}
					change := BidiStyleChange{
						Style: run.Style, Position: int(from), Length: int(to - from), BidiDir: dir,
					}
					if !yield(change, text.Raw().BoundedReader(from, to)) {
						return
					}
				}
				if segment.To >= runTo {
					break
				}
				segment, ok = next()
			}
			if !ok {
				return
			}
		}
	}
}

// EachStyleRun applies a function to each run of a single style.
// pos is the text position of this run of text within the overall
// styled text, i.e., its included [para.Offset].
//
// This may be thought of as a “push”-interface to access style runs for a text.
// For a “pull”-interface please refer to interface `itemized.Iterator`.
func (text *Paragraph) EachStyleRun(f func(content string, sty Style, pos, length uint64) error) error {
	if text == nil || text.text == nil {
		return nil
	}
	return text.text.eachStyleRun(text.Offset, f)
}

// StyleRuns returns a slice of style runs for a styled paragraph.
func (para *Paragraph) StyleRuns() []StyleChange {
	if para == nil || para.text == nil {
		return nil
	}
	var runs []StyleChange
	for run, _ := range para.text.StyleRanges() {
		run.Position += para.Offset
		runs = append(runs, run)
	}
	return runs
}
