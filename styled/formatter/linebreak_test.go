package formatter

import (
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/npillmayer/cords/styled"
	"github.com/npillmayer/cords/styled/inline"
	"github.com/npillmayer/uax/bidi"
	"github.com/npillmayer/uax/uax11"
)

type outputChunk struct {
	text  string
	style styled.Style
	dir   bidi.Direction
	line  int
}

// Record driver calls rather than interpreting terminal or HTML control codes.
type recordingFormat struct {
	lines                 []string
	chunks                []outputChunk
	pending               string
	dir                   bidi.Direction
	preambles, postambles int
}

func (f *recordingFormat) Preamble(io.Writer)           { f.preambles++ }
func (f *recordingFormat) Postamble(io.Writer)          { f.postambles++ }
func (f *recordingFormat) LTR(io.Writer)                { f.dir = bidi.LeftToRight }
func (f *recordingFormat) RTL(io.Writer)                { f.dir = bidi.RightToLeft }
func (f *recordingFormat) Line(int, int, io.Writer)     {}
func (f *recordingFormat) NeedsReordering() ReorderFlag { return ReorderGraphemes }
func (f *recordingFormat) StyledText(s string, style styled.Style, _ io.Writer) {
	f.pending += s
	f.chunks = append(f.chunks, outputChunk{s, style, f.dir, len(f.lines)})
}
func (f *recordingFormat) Newline(io.Writer) {
	f.lines = append(f.lines, f.pending)
	f.pending = ""
}

func paragraphForOutput(t *testing.T, source string, dir bidi.Direction) *styled.Paragraph {
	t.Helper()
	text := styled.TextFromString(source)
	para, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return para
}

func recordOutput(t *testing.T, para *styled.Paragraph, width int) *recordingFormat {
	t.Helper()
	f := &recordingFormat{}
	config := &Config{LineWidth: width}
	if err := Output(para, io.Discard, config, f); err != nil {
		t.Fatal(err)
	}
	if f.preambles != 1 || f.postambles != 1 || f.pending != "" {
		t.Fatalf("incomplete driver lifecycle: %+v", f)
	}
	if config.Context != nil {
		t.Fatal("Output changed the caller's config")
	}
	for _, chunk := range f.chunks {
		if strings.ContainsAny(chunk.text, "\r\n\v\f\x1c\x1d\x1e\u0085\u2028\u2029\u2066\u2067\u2068\u2069") {
			t.Fatalf("non-rendering separator or isolate control emitted as text: %q", chunk.text)
		}
	}
	return f
}

func TestOutputMandatoryBreaks(t *testing.T) {
	for _, sep := range []struct{ name, text string }{
		{"LF", "\n"}, {"CRLF", "\r\n"}, {"CR", "\r"}, {"NEL", "\u0085"},
		{"paragraph separator", "\u2029"}, {"line separator", "\u2028"},
		{"vertical tab", "\v"}, {"form feed", "\f"},
		// These end bidi scopes but are not UAX#14 mandatory line breaks.
		{"file separator", "\x1c"}, {"group separator", "\x1d"}, {"record separator", "\x1e"},
	} {
		t.Run(sep.name, func(t *testing.T) {
			for _, tc := range []struct {
				name, text string
				want       []string
			}{
				{"internal", "A" + sep.text + "B", []string{"A", "B"}},
				{"consecutive", "A" + sep.text + sep.text + "B", []string{"A", "", "B"}},
				{"leading", sep.text + "A", []string{"", "A"}},
				{"trailing", "A" + sep.text, []string{"A"}},
				{"consecutive trailing", "A" + sep.text + sep.text, []string{"A", ""}},
				{"separator only", sep.text, []string{""}},
				{"separators only", sep.text + sep.text, []string{"", ""}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					para := paragraphForOutput(t, tc.text, bidi.LeftToRight)
					for _, width := range []int{1, 80} {
						f := recordOutput(t, para, width)
						if !slices.Equal(f.lines, tc.want) {
							t.Fatalf("width %d: lines=%q, want %q", width, f.lines, tc.want)
						}
					}
					if para.Raw().String() != tc.text {
						t.Fatal("Output consumed the paragraph")
					}
				})
			}
		})
	}
}

func TestOutputFirstFit(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		width      int
		want       []string
	}{
		{"empty", "", 5, nil},
		{"exact fit", "ab cd", 5, []string{"ab cd"}},
		{"exact fit before hard break", "ab cd\nX", 5, []string{"ab cd", "X"}},
		{"oversized first fragment", "abcdef gh", 3, []string{"abcdef ", "gh"}},
		{"oversized last fragment", "ab abcdef", 3, []string{"ab ", "abcdef"}},
		{"oversized only fragment", "abcdef", 3, []string{"abcdef"}},
		{"oversized before hard break", "abcdef\nX", 3, []string{"abcdef", "X"}},
		{"soft and hard breaks", "ab cd ef\n\ngh ij", 5, []string{"ab ", "cd ef", "", "gh ij"}},
		{"space only line", "  \n", 2, []string{"  "}},
		{"non-bidi then bidi separator", "A\u2028\r\nB", 3, []string{"A", "", "B"}},
		{"bidi then non-bidi separator", "A\r\n\u2028B", 3, []string{"A", "", "B"}},
		{"CRLF then LF", "A\r\n\nB", 3, []string{"A", "", "B"}},
		{"isolate controls have no width", "a \u2066b\u2069 c", 5, []string{"a b c"}},
		{"controls only", "\u2066\u2069", 1, []string{""}},
		{"wide grapheme", "A \u4e16", 4, []string{"A \u4e16"}},
		{"combining grapheme", "e\u0301 x", 3, []string{"e\u0301 x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			para := paragraphForOutput(t, tc.text, bidi.LeftToRight)
			f := recordOutput(t, para, tc.width)
			if !slices.Equal(f.lines, tc.want) {
				t.Fatalf("lines=%q, want %q", f.lines, tc.want)
			}
		})
	}
}

func TestFirstFitOriginalCoordinates(t *testing.T) {
	para := paragraphForOutput(t, "\u03b1\r\n\nb\u2028\u2028c", bidi.LeftToRight)
	if _, _, err := para.WrapAt(4); err != nil {
		t.Fatal(err)
	}
	got, err := firstFit(para, 80, uax11.LatinContext)
	if err != nil {
		t.Fatal(err)
	}
	want := []formattedLine{{4, 4, 5}, {5, 6, 9}, {9, 9, 12}, {12, 13, 13}}
	if !slices.Equal(got, want) {
		t.Fatalf("lines=%v, want %v", got, want)
	}
}

func TestOutputPartiallyConsumedScope(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		cutoff     uint64
		want       []string
	}{
		{"inside scope", "ab cd\nX", 3, []string{"cd", "X"}},
		{"before terminator", "A\r\nB", 1, []string{"", "B"}},
		{"after non-bidi terminator", "A\u2028B", 4, []string{"B"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			para := paragraphForOutput(t, tc.text, bidi.LeftToRight)
			if _, _, err := para.WrapAt(tc.cutoff); err != nil {
				t.Fatal(err)
			}
			f := recordOutput(t, para, 80)
			if !slices.Equal(f.lines, tc.want) || para.Raw().String() != tc.text[tc.cutoff:] {
				t.Fatalf("lines=%q, want %q; remainder=%q", f.lines, tc.want, para.Raw().String())
			}
		})
	}
}

func TestOutputBidiScopesAndIsolates(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		dir        bidi.Direction
		width      int
		want       []string
	}{
		{"nested isolates", "a\u2067\u05d0\u05d1\u2066cd\u2069\u05d2\u05d3\u2069z\nQ", bidi.LeftToRight, 80,
			[]string{"a\u05d3\u05d2cd\u05d1\u05d0z", "Q"}},
		{"isolate ends at scope boundary", "a\u2067\u05d0\u05d1\nB", bidi.LeftToRight, 80,
			[]string{"a\u05d1\u05d0", "B"}},
		{"RTL scopes and numbers", "\u05d0\u05d1 12\n\u05d2\u05d3 34", bidi.RightToLeft, 80,
			[]string{"12 \u05d1\u05d0", "34 \u05d3\u05d2"}},
		{"soft wrap within nested isolates", "a\u2067\u05d0\u05d1\u2066cd  ef\u2069\u05d2\u05d3\u2069z", bidi.LeftToRight, 7,
			[]string{"acd\u05d1\u05d0  ", "\u05d3\u05d2efz"}},
		{"L1 at Unicode line separator", "\u05d0\u05d1  \u2028Q", bidi.LeftToRight, 80,
			[]string{"\u05d1\u05d0  ", "Q"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := recordOutput(t, paragraphForOutput(t, tc.text, tc.dir), tc.width)
			if !slices.Equal(f.lines, tc.want) {
				t.Fatalf("visual lines=%q, want %q", f.lines, tc.want)
			}
		})
	}
}

func TestOutputReusesAnalysisWithMarkup(t *testing.T) {
	text := styled.TextFromString("a\u05d0\u05d1cd\u05d2\u05d3z\nQ")
	calls := 0
	markup := func(at uint64) int {
		calls++
		return map[uint64]int{1: bidi.MarkupRLI, 5: bidi.MarkupLRI, 7: bidi.MarkupPDI, 11: bidi.MarkupPDI}[at]
	}
	para, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, markup)
	if err != nil {
		t.Fatal(err)
	}
	before := calls
	for range 2 {
		f := recordOutput(t, para, 80)
		if !slices.Equal(f.lines, []string{"a\u05d3\u05d2cd\u05d1\u05d0z", "Q"}) {
			t.Fatalf("visual lines with markup=%q", f.lines)
		}
		if calls != before {
			t.Fatal("Output re-analyzed paragraph or initialized legacy levels")
		}
	}
}

func TestOutputRepeatedLayout(t *testing.T) {
	para := paragraphForOutput(t, "ab cd\nX", bidi.LeftToRight)
	analysis := para.BidiAnalysis()
	segments := slices.Collect(analysis.LogicalSegments())
	separators := slices.Collect(analysis.Separators())
	for _, tc := range []struct {
		width int
		want  []string
	}{{3, []string{"ab ", "cd", "X"}}, {80, []string{"ab cd", "X"}}, {3, []string{"ab ", "cd", "X"}}} {
		f := recordOutput(t, para, tc.width)
		if !slices.Equal(f.lines, tc.want) {
			t.Fatalf("width %d: lines=%q, want %q", tc.width, f.lines, tc.want)
		}
		if para.Raw().String() != "ab cd\nX" || para.BidiAnalysis() != analysis ||
			!slices.Equal(segments, slices.Collect(analysis.LogicalSegments())) ||
			!slices.Equal(separators, slices.Collect(analysis.Separators())) {
			t.Fatal("Output changed paragraph text or analysis")
		}
	}
}

func TestOutputOffsetStylesAndConsumedPrefix(t *testing.T) {
	const prefix, source, suffix = "skip:", "\u03b1\r\n\u05d0\u05d1  \nZ", ":tail"
	text := styled.TextFromString(prefix + source + suffix)
	para, err := styled.ParagraphFromText(&text, uint64(len(prefix)), uint64(len(prefix+source)), bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := para.Style(inline.BoldStyle, 4, uint64(len(source))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := para.WrapAt(4); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f := recordOutput(t, para, 80)
		if !slices.Equal(f.lines, []string{"\u05d1\u05d0  ", "Z"}) {
			t.Fatalf("wrong line coordinates or L1 reset: %q", f.lines)
		}
		want := []outputChunk{
			{"\u05d1\u05d0", inline.BoldStyle, bidi.RightToLeft, 0},
			{"  ", inline.BoldStyle, bidi.LeftToRight, 0},
			{"Z", inline.BoldStyle, bidi.LeftToRight, 1},
		}
		if !reflect.DeepEqual(f.chunks, want) {
			t.Fatalf("styled chunks=%v, want %v", f.chunks, want)
		}
		if para.Raw().String() != source[4:] || para.Offset != uint64(len(prefix)) {
			t.Fatal("Output changed remainder or source offset")
		}
	}
	if _, _, err := para.WrapAt(uint64(len(source) - 1)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := para.WrapAt(uint64(len(source))); err != nil {
		t.Fatal(err)
	}
	if f := recordOutput(t, para, 80); len(f.lines) != 0 {
		t.Fatalf("fully consumed paragraph produced lines: %q", f.lines)
	}
}

func TestOutputInvalidArguments(t *testing.T) {
	para := paragraphForOutput(t, "ab", bidi.LeftToRight)
	for _, tc := range []struct {
		name   string
		para   *styled.Paragraph
		config *Config
	}{
		{"nil paragraph", nil, &Config{LineWidth: 3}},
		{"uninitialized paragraph", &styled.Paragraph{}, &Config{LineWidth: 3}},
		{"nil config", para, nil},
		{"zero width", para, &Config{}},
		{"negative width", para, &Config{LineWidth: -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &recordingFormat{}
			if err := Output(tc.para, io.Discard, tc.config, f); err == nil {
				t.Fatal("expected invalid-argument error")
			}
			if f.preambles != 0 {
				t.Fatal("invalid arguments produced output")
			}
		})
	}
	if err := Output(para, nil, &Config{LineWidth: 3}, &recordingFormat{}); err == nil {
		t.Fatal("expected nil-writer error")
	}
	if err := Output(para, io.Discard, &Config{LineWidth: 3}, nil); err == nil {
		t.Fatal("expected nil-format error")
	}
}
