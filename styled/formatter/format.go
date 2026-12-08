package formatter

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/npillmayer/cords/styled"
	"github.com/npillmayer/uax/bidi"
	"github.com/npillmayer/uax/grapheme"
	"github.com/npillmayer/uax/segment"
	"github.com/npillmayer/uax/uax11"
	"github.com/npillmayer/uax/uax14"
)

// Config represents a set of configuration parameters for formatting.
type Config struct {
	LineWidth int            // line width in terms of ‘en’s, i.e. fixed character width
	Justify   bool           // require output lines to be fully justified
	Debug     bool           // output additional information for debugging
	Context   *uax11.Context // language context
}

// Format is an interface for formatting drivers, given an io.Writer
type Format interface {
	Preamble(io.Writer)                         // output a preamble before a styled paragraph
	Postamble(io.Writer)                        // output a postamble
	StyledText(string, styled.Style, io.Writer) // output uniformly styled text run (item)
	LTR(io.Writer)                              // signal the start of a left-to-right run of text
	RTL(io.Writer)                              // signal the start of a right-to-left run of text
	Line(int, int, io.Writer)                   // signal for the start of a new line
	Newline(io.Writer)                          // output an end-of-line delimiter
	NeedsReordering() ReorderFlag               // what kind of re-ordering support does the formatter need?
}

// ReorderFlag is a hint from a Format whether it needs strings handed over reordered in
// some fashion.
type ReorderFlag int

// Different formatters have different capabilities regarding bidirectional text.
const (
	ReorderNone      ReorderFlag = iota // formatter does reordering on its own (e.g., browser)
	ReorderWords                        // formatter will handle RTL words, but not phrases
	ReorderGraphemes                    // formatter relies on application for reordering
)

// Output formats the remaining text of a styled paragraph without consuming it.
// Repeated calls may use different widths without reconstructing the paragraph.
// Mandatory line breaks and bidi scope boundaries always end a line. Separator
// bytes are not sent to StyledText; Newline is called once per selected line.
// Consecutive separators preserve empty lines. A trailing separator terminates
// its line but does not create an additional empty line. Empty input has no lines.
//
// None of the arguments may be nil, and config.LineWidth must be positive.
// A nil config.Context uses uax11.LatinContext without changing config.
func Output(para *styled.Paragraph, out io.Writer, config *Config, format Format) error {
	if para == nil || out == nil || config == nil || format == nil {
		return errors.New("illegal argument: nil")
	}
	if para.BidiAnalysis() == nil || config.LineWidth <= 0 {
		return errors.New("illegal argument: uninitialized paragraph or nonpositive line width")
	}
	context := config.Context
	if context == nil {
		context = uax11.LatinContext
	}
	lines, err := firstFit(para, config.LineWidth, context)
	if err != nil {
		return err
	}
	format.Preamble(out)
	for i, span := range lines {
		line, bidiRuns, err := para.Line(span.from, span.to)
		if err != nil {
			tracer().Errorf("error Paragraph.Line = %v", err)
			return err
		}
		tracer().Infof("[%3d] \"%s\"", i, line.Raw())
		tracer().Infof("    with styles    = %v", line.StyleRuns())
		tracer().Infof("    with bidi runs = %v", bidiRuns)
		for _, run := range bidiRuns.Runs {
			if run.Dir == bidi.RightToLeft {
				format.RTL(out)
			} else {
				format.LTR(out)
			}
			segit := run.SegmentIterator(run.IsOpposite(bidi.LeftToRight))
			for segit.Next() {
				dir, from, to := segit.Segment()
				// Line ordering is line-local. Unlike bidi-class B separators,
				// UAX#14-only terminators (e.g. U+2028) can still occur in runs.
				to = min(to, span.contentTo-span.from)
				if from >= to {
					continue
				}
				tracer().Infof("segment (%v): %d…%d", dir, from, to)
				section, err := line.Section(from, to)
				if err != nil {
					return err
				}
				for styleRun, byteReader := range section.StyleRanges() {
					text, err := io.ReadAll(byteReader)
					if err != nil {
						tracer().Errorf("failed to read style run %v: %v", styleRun, err)
						return err
					}
					from := styleRun.Position
					to := from + styleRun.Length
					tracer().Debugf("%v: %d…%d = \"%s\"", styleRun.Style, from, to, text)
					// An unmatched isolate can still be included in a visual
					// segment by bidi; never hand its control bytes to a device.
					s := withoutIsolateControls(string(text))
					if s == "" {
						continue
					}
					if run.IsOpposite(bidi.LeftToRight) {
						s = reorder(s, format.NeedsReordering())
					}
					format.StyledText(s, styleRun.Style, out)
				}
			}
		}
		format.Newline(out)
		tracer().Debugf("----------- 8< ---------------")
	}
	format.Postamble(out)
	return nil
}

// --- Line breaking ---------------------------------------------------------
// A formattedLine uses original-paragraph byte offsets. [contentTo,to) is the
// optional terminator: retained for bidi line extraction, omitted from output.
type formattedLine struct {
	from, contentTo, to uint64
}

// firstFit preserves whitespace and only soft-wraps at UAX#14 opportunities.
// An unbreakable fragment wider than linewidth stays intact on its own line.
// Each bidi scope is processed separately, including separators that are not
// UAX#14 hard breaks. No selected interval can cross a bidi scope boundary.
func firstFit(para *styled.Paragraph, linewidth int, context *uax11.Context) ([]formattedLine, error) {
	analysis, raw := para.BidiAnalysis(), para.Raw()
	base := analysis.Len() - raw.Len() // WrapAt may have consumed an initial prefix.
	var lines []formattedLine
	appendScope := func(from, contentTo, to uint64) error {
		segmenter := segment.NewSegmenter(uax14.NewLineWrap())
		segmenter.Init(bufio.NewReader(raw.BoundedReader(from-base, contentTo-base)))
		start, pos, width := from, from, 0
		for segmenter.Next() {
			frag := string(segmenter.Bytes())
			content := withoutHardBreak(frag)
			fragwidth := fragmentWidth(content, context)
			if width > 0 && fragwidth > 0 && width+fragwidth > linewidth {
				lines = append(lines, formattedLine{start, pos, pos})
				start, width = pos, 0
			}
			width += fragwidth
			pos += uint64(len(frag))
			if len(content) < len(frag) {
				end := pos - uint64(len(frag)-len(content))
				lines = append(lines, formattedLine{start, end, pos})
				start, width = pos, 0
			}
		}
		if err := segmenter.Err(); err != nil {
			return err
		}
		if start < to {
			lines = append(lines, formattedLine{start, contentTo, to})
		}
		return nil
	}
	from := base
	for sep := range analysis.Separators() {
		if sep.To <= base {
			continue
		}
		if err := appendScope(from, sep.From, sep.To); err != nil {
			return nil, err
		}
		from = sep.To
	}
	if from < analysis.Len() {
		if err := appendScope(from, analysis.Len(), analysis.Len()); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// Penalties from UAX#14 rules are aggregated, so even a mandatory break need
// not equal PenaltyForMustBreak. Recognize the terminating character instead.
// NewLineWrap has initialized the class tables before this helper is called.
func withoutHardBreak(frag string) string {
	r, size := utf8.DecodeLastRuneInString(frag)
	switch uax14.ClassForRune(r) {
	case uax14.BKClass, uax14.NLClass, uax14.CRClass, uax14.LFClass:
		content := frag[:len(frag)-size]
		if r == '\n' {
			content = strings.TrimSuffix(content, "\r")
		}
		return content
	}
	return frag
}

func fragmentWidth(text string, context *uax11.Context) int {
	if text == "" {
		return 0
	}
	graphemes := grapheme.StringFromString(text)
	width := 0
	for i := 0; i < graphemes.Len(); i++ {
		g := graphemes.Nth(i)
		r, _ := utf8.DecodeRuneInString(g)
		// Isolate controls participate in bidi resolution but have no glyphs.
		if r < '\u2066' || r > '\u2069' {
			width += uax11.Width([]byte(g), context)
		}
	}
	return width
}

func withoutIsolateControls(text string) string {
	return strings.Map(func(r rune) rune {
		if r >= '\u2066' && r <= '\u2069' {
			return -1
		}
		return r
	}, text)
}

// ---------------------------------------------------------------------------

func reorder(s string, how ReorderFlag) string {
	if how == ReorderNone {
		return s
	}
	if how == ReorderWords {
		tracer().Errorf("REVERSE WORDS: %s", s)
		seg := segment.NewSegmenter() // uses a simple word breaker
		seg.Init(strings.NewReader(s))
		out := make([]byte, len(s))
		cursor := len(out)
		for seg.Next() {
			word := seg.Bytes()
			cursor -= len(word)
			copy(out[cursor:], word)
		}
		return string(out)
	}
	// fully reorder by graphemes
	gstr := grapheme.StringFromString(s)
	n := gstr.Len()
	out := make([]byte, len(s))
	for i, j := n-1, 0; i >= 0; i-- {
		g := gstr.Nth(i)
		tracer().Infof("grapheme = '%s' (%d)", g, len(g))
		copy(out[j:], g)
		j += len(g)
	}
	return string(out)
}
