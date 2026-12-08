package styled

import (
	"slices"
	"testing"

	"github.com/npillmayer/uax/bidi"
)

func TestParagraphBidiAnalysis(t *testing.T) {
	for _, tc := range []struct {
		name       string
		content    string
		direction  bidi.Direction
		segments   []bidi.Segment
		separators []bidi.Separator
	}{
		{
			name: "CRLF and empty scope", content: "A\r\n\nאב",
			segments:   []bidi.Segment{{Dir: bidi.LeftToRight, From: 0, To: 1}, {Dir: bidi.RightToLeft, From: 4, To: 8}},
			separators: []bidi.Separator{{From: 1, To: 3, Dir: bidi.LeftToRight}, {From: 3, To: 4, Dir: bidi.LeftToRight}},
		},
		{
			name: "nested isolates", content: "a\u2067אב\u2066cd\u2069גד\u2069z",
			segments: []bidi.Segment{
				{Dir: bidi.LeftToRight, From: 0, To: 1}, {Dir: bidi.RightToLeft, From: 4, To: 8},
				{Dir: bidi.LeftToRight, From: 11, To: 13}, {Dir: bidi.RightToLeft, From: 16, To: 20},
				{Dir: bidi.LeftToRight, From: 23, To: 24},
			},
		},
		{
			name: "separator-only RTL", content: "\n\n", direction: bidi.RightToLeft,
			separators: []bidi.Separator{{From: 0, To: 1, Dir: bidi.RightToLeft}, {From: 1, To: 2, Dir: bidi.RightToLeft}},
		},
		{name: "empty RTL", direction: bidi.RightToLeft},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const prefix = "prefix:"
			text := TextFromString(prefix + tc.content + "suffix")
			para, err := ParagraphFromText(&text, uint64(len(prefix)), uint64(len(prefix)+len(tc.content)), tc.direction, nil)
			if err != nil {
				t.Fatal(err)
			}
			a := para.BidiAnalysis()
			if a == nil || a.Len() != uint64(len(tc.content)) || a.ParagraphDirection() != tc.direction {
				t.Fatalf("unexpected analysis: %+v", a)
			}
			if para.Offset != uint64(len(prefix)) || para.Raw().String() != tc.content {
				t.Fatal("paragraph section or source offset changed")
			}
			for range 2 {
				if got := slices.Collect(a.LogicalSegments()); !slices.Equal(got, tc.segments) {
					t.Fatalf("segments=%v, want %v", got, tc.segments)
				}
				if got := slices.Collect(a.Separators()); !slices.Equal(got, tc.separators) {
					t.Fatalf("separators=%v, want %v", got, tc.separators)
				}
			}
		})
	}
	if (*Paragraph)(nil).BidiAnalysis() != nil || new(Paragraph).BidiAnalysis() != nil {
		t.Fatal("uninitialized paragraph has analysis")
	}
}

func TestParagraphAnalysisMarkupCoordinates(t *testing.T) {
	// The selected paragraph starts at byte 6, but the single-paragraph callback
	// sees local positions. Reopen an external LTR isolate in each RTL scope.
	text := TextFromString("skip\n\n  \n  ")
	var calls []uint64
	markup := func(at uint64) int {
		calls = append(calls, at)
		switch at {
		case 0, 3:
			return bidi.MarkupLRI
		case 2, 5:
			return bidi.MarkupPDI
		}
		return 0
	}
	para, err := ParagraphFromText(&text, 6, text.Raw().Len(), bidi.RightToLeft, markup)
	if err != nil {
		t.Fatal(err)
	}
	want := []bidi.Segment{{Dir: bidi.LeftToRight, From: 0, To: 2}, {Dir: bidi.LeftToRight, From: 3, To: 5}}
	if got := slices.Collect(para.BidiAnalysis().LogicalSegments()); !slices.Equal(got, want) {
		t.Fatalf("paragraph-local markup: got %v, want %v", got, want)
	}
	for _, at := range []uint64{0, 2, 3, 5} {
		if !slices.Contains(calls, at) {
			t.Fatalf("markup was not queried at boundary %d: %v", at, calls)
		}
	}
	for _, at := range calls {
		if at > 5 {
			t.Fatalf("markup received non-local offset %d", at)
		}
	}

	// Batch discovery accepts the same markup in complete source coordinates.
	paras, err := ParagraphsFromText(&text, ParagraphPolicy{Delimiters: ParagraphByBlankLines}, bidi.RightToLeft, func(at uint64) int {
		if at < 6 {
			return 0
		}
		return markup(at - 6)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(paras) != 2 || paras[1].Offset != 6 {
		t.Fatalf("unexpected discovered paragraphs: %+v", paras)
	}
	if got := slices.Collect(paras[1].BidiAnalysis().LogicalSegments()); !slices.Equal(got, want) {
		t.Fatalf("source-relative markup: got %v, want %v", got, want)
	}
}

func TestParagraphAnalysisRejectsInvalidSection(t *testing.T) {
	// Cord constructors already reject invalid UTF-8. Paragraph selection must
	// also reject byte ranges that split a character or exceed the source bounds.
	text := TextFromString("אב")
	for _, span := range [][2]uint64{{1, 4}, {0, 3}, {3, 2}, {0, 5}} {
		if para, err := ParagraphFromText(&text, span[0], span[1], bidi.LeftToRight, nil); err == nil || para != nil {
			t.Fatalf("invalid section %v: para=%v err=%v", span, para, err)
		}
	}
}

func TestParagraphAnalysisSurvivesLegacyWrapping(t *testing.T) {
	text := TextFromString("abcdef")
	para, err := ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := para.BidiAnalysis()
	want := slices.Collect(a.LogicalSegments())
	if _, err := para.Style(teststyle("bold"), 1, 4); err != nil {
		t.Fatal(err)
	}
	if _, _, err := para.WrapAt(3); err != nil {
		t.Fatal(err)
	}
	if text.Raw().String() != "abcdef" || para.Raw().String() != "def" {
		t.Fatal("wrapping did not preserve source text and remaining paragraph")
	}
	text = TextFromString("replacement")
	if para.Raw().String() != "def" {
		t.Fatal("source reassignment changed paragraph")
	}
	if a != para.BidiAnalysis() || a.Len() != 6 || !slices.Equal(slices.Collect(a.LogicalSegments()), want) {
		t.Fatal("style change or wrapping changed the original analysis")
	}
	line, err := a.Line(3, 6)
	if err != nil {
		t.Fatal(err)
	}
	lineWant := []bidi.Segment{{Dir: bidi.LeftToRight, From: 3, To: 6}}
	if got := slices.Collect(line.LogicalSegments()); !slices.Equal(got, lineWant) {
		t.Fatalf("line lost original coordinates: %v", got)
	}
	_ = line.Reorder()
	_ = para.BidiLevels().Reorder()
	if !slices.Equal(slices.Collect(a.LogicalSegments()), want) {
		t.Fatal("working levels mutated analysis")
	}
}

func TestParagraphConstructionSnapshotsWholeText(t *testing.T) {
	text := TextFromString("abcdef")
	para, err := ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := para.WrapAt(3); err != nil {
		t.Fatal(err)
	}
	if text.Raw().String() != "abcdef" {
		t.Fatal("wrapping consumed the caller's Text")
	}
	text = TextFromString("replacement")
	if para.Raw().String() != "def" || para.BidiAnalysis().Len() != 6 {
		t.Fatal("source reassignment invalidated paragraph analysis")
	}
}
