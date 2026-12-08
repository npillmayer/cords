package styled_test

import (
	"errors"
	"fmt"
	"io"

	"github.com/npillmayer/cords/styled"
	"github.com/npillmayer/cords/styled/inline"
	"github.com/npillmayer/uax/bidi"
	unicodebidi "golang.org/x/text/unicode/bidi"
)

func ExampleParagraph_BidiStyleRanges() {
	// The literal RLI/PDI controls occupy bytes but are not shaping text.
	text := styled.TextFromString("a\u2067\u05d0\u05d1\u2069z")
	text, err := text.Style(inline.BoldStyle, 6, 8)
	if err != nil {
		panic(err)
	}
	para, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		panic(err)
	}
	for span, reader := range para.BidiStyleRanges() {
		content, err := io.ReadAll(reader)
		if err != nil {
			panic(err)
		}
		fmt.Printf("[%d,%d) rtl=%t bold=%t %+q\n",
			span.Position, span.Position+span.Length,
			span.BidiDir == unicodebidi.RightToLeft, span.Style == inline.BoldStyle, content)
	}
	// Output:
	// [0,1) rtl=false bold=false "a"
	// [4,6) rtl=true bold=false "\u05d0"
	// [6,8) rtl=true bold=true "\u05d1"
	// [11,12) rtl=false bold=false "z"
}

func ExampleParagraph_Line() {
	const prefix = "prefix:"
	text := styled.TextFromString(prefix + "abc\na\u05d0\u05d1z")
	para, err := styled.ParagraphFromText(&text, uint64(len(prefix)), text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		panic(err)
	}
	const lineFrom, lineTo = uint64(4), uint64(10)
	line, order, err := para.Line(lineFrom, lineTo)
	if err != nil {
		panic(err)
	}
	fmt.Printf("line: %+q\n", line.Raw().String())
	for _, run := range order.Runs {
		for segment := range run.Segments(run.IsOpposite(bidi.LeftToRight)) {
			fmt.Printf("%v line=[%d,%d) source=[%d,%d)\n",
				segment.Dir, segment.From, segment.To,
				para.Offset+lineFrom+segment.From, para.Offset+lineFrom+segment.To)
		}
	}
	// Non-consuming extraction also allows requesting an earlier line afterward.
	first, _, err := para.Line(0, 4)
	if err != nil {
		panic(err)
	}
	fmt.Printf("first: %q; paragraph still has %d bytes\n", first.Raw().String(), para.Raw().Len())
	// Output:
	// line: "a\u05d0\u05d1z"
	// L2R line=[0,1) source=[11,12)
	// R2L line=[1,5) source=[12,16)
	// L2R line=[5,6) source=[16,17)
	// first: "abc\n"; paragraph still has 10 bytes
}

func ExampleParagraph_BidiAnalysis() {
	text := styled.TextFromString("A\r\n\n\u05d0\u05d1\n")
	para, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		panic(err)
	}
	analysis := para.BidiAnalysis()
	for segment := range analysis.LogicalSegments() {
		fmt.Printf("logical [%d,%d) %v\n", segment.From, segment.To, segment.Dir)
	}
	_, _, err = para.Line(0, analysis.Len())
	var crossing *bidi.ScopeBoundaryError
	fmt.Println("crosses scopes:", errors.As(err, &crossing))

	// This example takes one line per scope, including each terminating separator.
	// A width-based layout may choose additional breaks inside these intervals.
	var from uint64
	for separator := range analysis.Separators() {
		line, order, err := para.Line(from, separator.To)
		if err != nil {
			panic(err)
		}
		fmt.Printf("line [%d,%d) %+q: %d visual runs\n",
			from, separator.To, line.Raw().String(), len(order.Runs))
		from = separator.To
	}
	if from < analysis.Len() {
		line, _, err := para.Line(from, analysis.Len())
		if err != nil {
			panic(err)
		}
		fmt.Printf("unterminated final line: %+q\n", line.Raw().String())
	}
	// Output:
	// logical [0,1) L2R
	// logical [4,8) R2L
	// crosses scopes: true
	// line [0,3) "A\r\n": 1 visual runs
	// line [3,4) "\n": 0 visual runs
	// line [4,9) "\u05d0\u05d1\n": 1 visual runs
}

func ExampleParagraphFromText_markup() {
	text := styled.TextFromString("prefix:a\u05d0\u05d1z")
	markup := func(at uint64) int {
		switch at { // Local to the selected paragraph, not to the source text.
		case 1:
			return bidi.MarkupRLI
		case 5:
			return bidi.MarkupPDI
		default:
			return 0
		}
	}
	para, err := styled.ParagraphFromText(&text, 7, text.Raw().Len(), bidi.LeftToRight, markup)
	if err != nil {
		panic(err)
	}
	fmt.Println("source offset:", para.Offset, "paragraph bytes:", para.BidiAnalysis().Len())
	for segment := range para.BidiAnalysis().LogicalSegments() {
		fmt.Printf("[%d,%d) %v\n", segment.From, segment.To, segment.Dir)
	}
	// Output:
	// source offset: 7 paragraph bytes: 6
	// [0,1) L2R
	// [1,5) R2L
	// [5,6) L2R
}

func ExampleParagraph_WrapAt() {
	text := styled.TextFromString("one\ntwo")
	para, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		panic(err)
	}
	line, _, err := para.WrapAt(4) // Endpoint in the original paragraph.
	if err != nil {
		panic(err)
	}
	fmt.Printf("consumed: %q; remaining: %q\n", line.Raw().String(), para.Raw().String())
	cutoff := para.BidiAnalysis().Len() - para.Raw().Len()
	for span := range para.BidiStyleRanges() {
		fmt.Printf("remaining position %d = original position %d\n",
			span.Position, cutoff+uint64(span.Position))
	}
	firstAgain, _, err := para.Line(0, 4)
	if err != nil {
		panic(err)
	}
	fmt.Printf("independent extraction: %q\n", firstAgain.Raw().String())
	// Output:
	// consumed: "one\n"; remaining: "two"
	// remaining position 0 = original position 4
	// independent extraction: "one\n"
}
