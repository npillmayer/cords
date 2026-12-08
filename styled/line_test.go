package styled

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/npillmayer/uax/bidi"
)

// These fixtures use single-rune graphemes, so rune reversal suffices to inspect
// visual order. Production shaping must use glyph/grapheme-aware placement.
func lineVisual(t *testing.T, text *Text, order *bidi.Ordering) string {
	t.Helper()
	source := text.Raw().String()
	var out strings.Builder
	for _, run := range order.Runs {
		for s := range run.Segments(run.IsOpposite(bidi.LeftToRight)) {
			if s.From >= s.To || s.To > uint64(len(source)) {
				t.Fatalf("segment is not line-local: %v in %q", s, source)
			}
			part := source[s.From:s.To]
			if !utf8.ValidString(part) || strings.ContainsAny(part, "\r\n\u2066\u2067\u2068\u2069") {
				t.Fatalf("invalid shaping segment %q", part)
			}
			runes := []rune(part)
			if s.Dir == bidi.RightToLeft {
				slices.Reverse(runes)
			}
			out.WriteString(string(runes))
		}
	}
	return out.String()
}

func TestParagraphLineL1(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		dir        bidi.Direction
		from, to   uint64 // zero to means EOF
		want       string
	}{
		{name: "soft wrap", text: "a אב  גד", to: 8, want: "a בא  "},
		{name: "RTL isolate", text: "a\u2067אב  גד\u2069z", to: 10, want: "aבא  "},
		{name: "nested isolate", text: "a\u2067אב\u2066cd  ef\u2069גד\u2069z", to: 15, want: "acdבא  "},
		{name: "final line with closing control", text: "a\u2067אב  \u2069", want: "aבא  "},
		{name: "internal tab", text: "a\u2067אב \tגד\u2069z", want: "aבא \tדגz"},
		{name: "RTL base", text: "אב ab  cd", dir: bidi.RightToLeft, to: 9, want: "  ab בא"},
		{name: "CRLF terminator", text: "אב  \r\n", want: "בא  "},
		{name: "nonzero scope offset", text: "x\nאב  \n", from: 2, want: "בא  "},
		{name: "content without terminator", text: "x\nאב  \n", from: 2, to: 8, want: "בא  "},
		{name: "whitespace only", text: " \t  ", want: " \t  "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := TextFromString(tc.text)
			para, err := ParagraphFromText(&text, 0, text.Raw().Len(), tc.dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			end := tc.to
			if end == 0 {
				end = text.Raw().Len()
			}
			before := slices.Collect(para.BidiAnalysis().LogicalSegments())
			for range 2 {
				line, order, err := para.Line(tc.from, end)
				if err != nil {
					t.Fatal(err)
				}
				if line.Raw().String() != tc.text[tc.from:end] {
					t.Fatalf("source bytes lost: %q", line.Raw().String())
				}
				if got := lineVisual(t, line, order); got != tc.want {
					t.Fatalf("visual=%q, want %q", got, tc.want)
				}
			}
			if para.cutoff != 0 || para.Raw().String() != tc.text || !slices.Equal(before, slices.Collect(para.BidiAnalysis().LogicalSegments())) {
				t.Fatal("line extraction changed paragraph or analysis")
			}
			if para.levels != nil {
				t.Fatal("line extraction triggered legacy resolution")
			}
		})
	}
}

func TestParagraphLineIndependentStylesAndWrapping(t *testing.T) {
	text := TextFromString("xxabCDxyzz")
	para, err := ParagraphFromText(&text, 2, 8, bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	bold, italic := teststyle("bold"), teststyle("italic")
	if _, err := para.Style(bold, 2, 4); err != nil {
		t.Fatal(err)
	}
	// Extract out of order. Both text and ordering use local coordinates.
	second, order, err := para.Line(3, 6)
	if err != nil {
		t.Fatal(err)
	}
	if got := lineVisual(t, second, order); got != "Dxy" {
		t.Fatalf("second line: %q", got)
	}
	wantRuns := []StyleChange{{Style: bold, Position: 0, Length: 1}, {Style: nil, Position: 1, Length: 2}}
	if got := second.StyleRuns(); !reflect.DeepEqual(got, wantRuns) {
		t.Fatalf("line styles=%v, want %v", got, wantRuns)
	}
	first, _, err := para.WrapAt(3)
	if err != nil || first.Raw().String() != "abC" {
		t.Fatalf("first wrap: %v", err)
	}
	// Styles applied after wrapping affect original positions of the remainder.
	if _, err := para.Style(italic, 0, 1); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(second.StyleRuns(), wantRuns) {
		t.Fatal("styling paragraph changed an extracted line")
	}
	if _, _, err := para.WrapAt(6); err != nil {
		t.Fatal(err)
	}
	for _, span := range [][2]uint64{{0, 3}, {3, 6}} {
		line, order, err := para.Line(span[0], span[1])
		if err != nil {
			t.Fatal(err)
		}
		if lineVisual(t, line, order) != "abCDxy"[span[0]:span[1]] {
			t.Fatal("cannot re-extract consumed text")
		}
		if span[0] == 3 && !equals(line.StyleRuns()[0].Style, italic) {
			t.Fatal("original styles were not updated")
		}
	}
	if para.Offset != 2 || text.Raw().String() != "xxabCDxyzz" || para.Raw().Len() != 0 || para.levels != nil {
		t.Fatal("wrapping changed source/offset or initialized legacy levels")
	}
}

func TestParagraphLineEmptyAndSeparatorOnly(t *testing.T) {
	for _, source := range []string{"", "A\r\n\nB", "\n"} {
		text := TextFromString(source)
		para, err := ParagraphFromText(&text, 0, text.Raw().Len(), bidi.RightToLeft, nil)
		if err != nil {
			t.Fatal(err)
		}
		spans := [][2]uint64{{0, 0}, {uint64(len(source)), uint64(len(source))}}
		for sep := range para.BidiAnalysis().Separators() {
			spans = append(spans, [2]uint64{sep.From, sep.To}, [2]uint64{sep.To, sep.To})
		}
		for _, span := range spans {
			line, order, err := para.Line(span[0], span[1])
			if err != nil {
				t.Fatalf("%q %v: %v", source, span, err)
			}
			if line.Raw().String() != source[span[0]:span[1]] || len(order.Runs) != 0 {
				t.Fatalf("empty/separator line has content runs: %v", order)
			}
		}
		if source == "" {
			if _, _, err := para.WrapAt(0); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestParagraphWrapValidationIsAtomic(t *testing.T) {
	text := TextFromString("אב\r\n\nC")
	para, err := ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := para.Style(teststyle("bold"), 0, 4); err != nil {
		t.Fatal(err)
	}
	legacy := para.BidiLevels().Clone()
	styles := para.StyleRuns()
	for _, pos := range []uint64{1, 5, 7, 9} { // UTF-8, CRLF, scope crossing, out of bounds
		if line, order, err := para.WrapAt(pos); err == nil || line != nil || order != nil {
			t.Fatalf("accepted invalid wrap %d: %v", pos, err)
		}
		if para.Raw().String() != text.Raw().String() || para.cutoff != 0 || !reflect.DeepEqual(styles, para.StyleRuns()) || !reflect.DeepEqual(legacy, para.BidiLevels()) {
			t.Fatalf("failed wrap %d changed paragraph", pos)
		}
	}
	for _, span := range [][2]uint64{{4, 3}, {0, 9}, {1, 4}, {5, 5}} {
		if _, _, err := para.Line(span[0], span[1]); err == nil {
			t.Fatalf("accepted invalid line %v", span)
		}
	}
	_, _, err = para.Line(0, 7)
	var crossing *bidi.ScopeBoundaryError
	if !errors.As(err, &crossing) || crossing.Boundary != 6 {
		t.Fatalf("missing scope boundary error: %v", err)
	}
	for _, pos := range []uint64{6, 7, 8} {
		line, order, err := para.WrapAt(pos)
		if err != nil {
			t.Fatal(err)
		}
		want := map[uint64]string{6: "בא", 7: "", 8: "C"}[pos]
		if got := lineVisual(t, line, order); got != want {
			t.Fatalf("wrap %d: %q, want %q", pos, got, want)
		}
	}
	if _, _, err := para.WrapAt(7); !errors.Is(err, ErrIndexOutOfBounds) {
		t.Fatalf("backward wrap: %v", err)
	}
	for _, p := range []*Paragraph{nil, {}} {
		if _, _, err := p.Line(0, 0); !errors.Is(err, ErrIllegalArguments) {
			t.Fatalf("uninitialized line: %v", err)
		}
	}
}

func TestParagraphLineDoesNotRepeatMarkup(t *testing.T) {
	text := TextFromString("abcdef")
	calls := 0
	para, err := ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, func(uint64) int {
		calls++
		return 0
	})
	if err != nil {
		t.Fatal(err)
	}
	before := calls
	if before == 0 {
		t.Fatal("construction did not query markup")
	}
	if _, _, err := para.Line(0, 3); err != nil {
		t.Fatal(err)
	}
	if _, _, err := para.WrapAt(3); err != nil {
		t.Fatal(err)
	}
	if calls != before || para.levels != nil {
		t.Fatal("line extraction re-resolved bidi")
	}
	legacy := para.BidiLevels()
	if calls == before || legacy == nil {
		t.Fatal("legacy compatibility was not resolved on demand")
	}
	before = calls
	if para.BidiLevels() != legacy || calls != before {
		t.Fatal("legacy cache was not reused")
	}
	segments := slices.Collect(legacy.LogicalSegments())
	if !slices.Equal(segments, []bidi.Segment{{Dir: bidi.LeftToRight, From: 0, To: 3}}) {
		t.Fatalf("lazy legacy levels did not rebase remaining text: %v", segments)
	}
}
