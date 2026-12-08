package styled

import (
	"io"
	"iter"
	"reflect"
	"slices"
	"testing"

	"github.com/npillmayer/uax/bidi"
	gobidi "golang.org/x/text/unicode/bidi"
)

type bidiPiece struct {
	from  int
	text  string
	dir   gobidi.Direction
	style Style
}

func collectBidiPieces(t *testing.T, seq iter.Seq2[BidiStyleChange, io.Reader]) []bidiPiece {
	t.Helper()
	var pieces []bidiPiece
	for span, reader := range seq {
		content, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if span.Length <= 0 || span.Length != len(content) {
			t.Fatalf("range %v does not match reader contents %q", span, content)
		}
		pieces = append(pieces, bidiPiece{span.Position, string(content), span.BidiDir, span.Style})
	}
	return pieces
}

func TestBidiStyleRangesLogicalIntersections(t *testing.T) {
	const ltr, rtl = gobidi.LeftToRight, gobidi.RightToLeft
	bold := teststyle("bold")
	for _, tc := range []struct {
		name       string
		content    string
		direction  bidi.Direction
		styleSpans [][2]uint64
		markup     bidi.OutOfLineBidiMarkup
		want       []bidiPiece
	}{
		{
			name: "nested isolates and overlapping style", content: "a\u2067אב\u2066cd\u2069גד\u2069z",
			styleSpans: [][2]uint64{{6, 18}},
			want: []bidiPiece{
				{0, "a", ltr, nil}, {4, "א", rtl, nil}, {6, "ב", rtl, bold},
				{11, "cd", ltr, bold}, {16, "ג", rtl, bold}, {18, "ד", rtl, nil}, {23, "z", ltr, nil},
			},
		},
		{
			name: "external nested isolates", content: "aאבcdגדz",
			styleSpans: [][2]uint64{{3, 9}},
			markup: func(at uint64) int {
				return map[uint64]int{1: bidi.MarkupRLI, 5: bidi.MarkupLRI, 7: bidi.MarkupPDI, 11: bidi.MarkupPDI}[at]
			},
			want: []bidiPiece{
				{0, "a", ltr, nil}, {1, "א", rtl, nil}, {3, "ב", rtl, bold},
				{5, "cd", ltr, bold}, {7, "ג", rtl, bold}, {9, "ד", rtl, nil}, {11, "z", ltr, nil},
			},
		},
		{
			name: "numbers in RTL", content: "אבג 123 דה", direction: bidi.RightToLeft,
			want: []bidiPiece{{0, "אבג ", rtl, nil}, {7, "123", ltr, nil}, {10, " דה", rtl, nil}},
		},
		{
			name: "CRLF empty scope and trailing separator", content: "A\r\n\nאב\n",
			styleSpans: [][2]uint64{{1, 6}},
			want:       []bidiPiece{{0, "A", ltr, nil}, {4, "א", rtl, bold}, {6, "ב", rtl, nil}},
		},
		{
			name: "styles only on controls", content: "a\u2067אב\u2069z",
			styleSpans: [][2]uint64{{1, 4}, {8, 11}},
			want:       []bidiPiece{{0, "a", ltr, nil}, {4, "אב", rtl, nil}, {11, "z", ltr, nil}},
		},
		{
			name: "equal direction isolate boundaries", content: "a\u2066b\u2069c",
			want: []bidiPiece{{0, "a", ltr, nil}, {4, "b", ltr, nil}, {8, "c", ltr, nil}},
		},
		{name: "empty"},
		{name: "only separators", content: "\r\n\n"},
		{name: "only controls", content: "\u2067\u2066\u2069\u2069"},
		{name: "styled only controls", content: "\u2067\u2069", styleSpans: [][2]uint64{{0, 6}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const prefix = "prefix:"
			text := TextFromString(prefix + tc.content + "suffix")
			para, err := ParagraphFromText(&text, uint64(len(prefix)), uint64(len(prefix)+len(tc.content)), tc.direction, tc.markup)
			if err != nil {
				t.Fatal(err)
			}
			for _, span := range tc.styleSpans {
				if _, err := para.Style(bold, span[0], span[1]); err != nil {
					t.Fatal(err)
				}
			}
			separators := slices.Collect(para.BidiAnalysis().Separators())
			logical := slices.Collect(para.BidiAnalysis().LogicalSegments())
			seq := para.BidiStyleRanges()
			for range 2 {
				if got := collectBidiPieces(t, seq); !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("pieces=%+v, want %+v", got, tc.want)
				}
			}
			if !slices.Equal(slices.Collect(para.BidiAnalysis().Separators()), separators) ||
				!slices.Equal(slices.Collect(para.BidiAnalysis().LogicalSegments()), logical) {
				t.Fatal("style iteration mutated bidi analysis")
			}
		})
	}
	for _, para := range []*Paragraph{nil, {}} {
		if got := collectBidiPieces(t, para.BidiStyleRanges()); len(got) != 0 {
			t.Fatalf("uninitialized paragraph yielded %v", got)
		}
	}
}

func TestBidiStyleRangesIndependentTraversal(t *testing.T) {
	text := TextFromString("aאבz")
	var err error
	text, err = text.Style(teststyle("bold"), 3, 5)
	if err != nil {
		t.Fatal(err)
	}
	para, err := ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	seq := para.BidiStyleRanges()
	want := collectBidiPieces(t, seq)
	// Stop after more than the first range to exercise both streams' cursors.
	count := 0
	for range seq {
		count++
		if count == 2 {
			break
		}
	}
	if got := collectBidiPieces(t, seq); !reflect.DeepEqual(got, want) {
		t.Fatalf("early exit changed subsequent traversal: %v", got)
	}
	count = 0
	var readers []io.Reader
	for _, reader := range seq {
		count++
		readers = append(readers, reader)
		if got := collectBidiPieces(t, seq); !reflect.DeepEqual(got, want) {
			t.Fatalf("nested traversal changed output: %v", got)
		}
	}
	if count != len(want) {
		t.Fatalf("outer traversal yielded %d ranges, want %d", count, len(want))
	}
	// Readers remain valid after advancing the iterator and can be consumed later.
	for i := len(readers) - 1; i >= 0; i-- {
		content, err := io.ReadAll(readers[i])
		if err != nil || string(content) != want[i].text {
			t.Fatalf("retained reader %d: %q, %v", i, content, err)
		}
	}
	_ = para.BidiLevels().Reorder()
	if got := collectBidiPieces(t, para.BidiStyleRanges()); !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy reordering affected shaping iterator: %v", got)
	}
}

func TestBidiStyleRangesSnapshotAndWrapCoordinates(t *testing.T) {
	text := TextFromString("abcאב\nz")
	para, err := ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	seq := para.BidiStyleRanges()
	want := collectBidiPieces(t, seq)
	bold := teststyle("bold")
	if _, err := para.Style(bold, 5, 9); err != nil {
		t.Fatal(err)
	}
	if _, _, err := para.WrapAt(2); err != nil {
		t.Fatal(err)
	}
	if got := collectBidiPieces(t, seq); !reflect.DeepEqual(got, want) {
		t.Fatalf("paragraph edits changed existing iterator: %v", got)
	}
	wantRemaining := []bidiPiece{
		{0, "c", gobidi.LeftToRight, nil}, {1, "א", gobidi.RightToLeft, nil},
		{3, "ב", gobidi.RightToLeft, bold}, {6, "z", gobidi.LeftToRight, bold},
	}
	if got := collectBidiPieces(t, para.BidiStyleRanges()); !reflect.DeepEqual(got, wantRemaining) {
		t.Fatalf("remaining-text coordinates: got %v, want %v", got, wantRemaining)
	}
	if _, _, err := para.WrapAt(8); err != nil {
		t.Fatal(err)
	}
	if got := collectBidiPieces(t, para.BidiStyleRanges()); !reflect.DeepEqual(got, []bidiPiece{{0, "z", gobidi.LeftToRight, bold}}) {
		t.Fatalf("iteration after scope boundary: %v", got)
	}
	if _, _, err := para.WrapAt(9); err != nil {
		t.Fatal(err)
	}
	if got := collectBidiPieces(t, para.BidiStyleRanges()); len(got) != 0 {
		t.Fatalf("consumed paragraph yielded %v", got)
	}
}

func TestStyleRangesReusable(t *testing.T) {
	text := TextFromString("abcdef")
	text, err := text.Style(teststyle("bold"), 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	seq := text.StyleRanges()
	for range 2 {
		count := 0
		for span, reader := range seq {
			content, err := io.ReadAll(reader)
			if err != nil || span.Position != uint64(count*2) || string(content) != "abcdef"[count*2:count*2+2] {
				t.Fatalf("range %d: %v, %q, %v", count, span, content, err)
			}
			count++
		}
		if count != 3 {
			t.Fatalf("got %d ranges, want 3", count)
		}
	}
}
