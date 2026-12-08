# styled

`github.com/npillmayer/cords/styled` provides persistent UTF-8 text with style
ranges, paragraph discovery, and bidirectional text analysis. Use `Text` while
editing, then construct a `Paragraph` for shaping and line layout.

## Create styled text

This example uses predefined styles from `styled/inline`. Applications can
instead implement `Style` with their own `Equals(Style) bool` and `String() string`
methods. Treat style values as immutable when sharing snapshots.

```go
package main

import (
    "fmt"
    "io"

    "github.com/npillmayer/cords/styled"
    "github.com/npillmayer/cords/styled/inline"
    "github.com/npillmayer/uax/bidi"
    unicodebidi "golang.org/x/text/unicode/bidi"
)

func main() {
    builder := styled.NewTextBuilder()
    if err := builder.AppendString("Hello ", inline.PlainStyle); err != nil {
        panic(err)
    }
    if err := builder.AppendString("\u05d0\u05d1", inline.BoldStyle); err != nil {
        panic(err)
    }
    text := builder.Text()
    para, err := styled.ParagraphFromText(
        &text, 0, text.Raw().Len(), bidi.LeftToRight, nil,
    )
    if err != nil {
        panic(err)
    }
    for span, reader := range para.BidiStyleRanges() {
        content, err := io.ReadAll(reader)
        if err != nil {
            panic(err)
        }
        fmt.Printf("[%d,%d) rtl=%t style=%v text=%+q\n",
            span.Position, span.Position+span.Length,
            span.BidiDir == unicodebidi.RightToLeft, span.Style, content)
    }
}
```

`TextFromString` creates unstyled text; `TextFromCord` accepts a
`cordext.CordEx[btree.NO_EXT]`. `TextFromString` requires valid UTF-8; use the
builder's error-returning append methods for input that needs validation.
`builder.Text()` seals the builder; subsequent appends fail.

`Text.Style`, `InsertAt`, `DeleteRange`, `Concat`, and `Section` return new values.
Always retain their return value. For example, `text, err = text.Style(style,
from, to)` leaves an earlier copy of `text` unchanged. Ranges are half-open UTF-8
**byte** intervals, not rune, grapheme, or glyph indices. `StyleRanges()` yields
style spans and bounded readers in logical order, including a nil-style span
for nonempty unstyled text.

## Paragraph analysis and bidi levels

Call `ParagraphFromText` after document whitespace processing. The paragraph
retains a snapshot of the selected text and styles. Its text is fixed;
`Paragraph.Style` can update styles without repeating bidi analysis. Create a new
paragraph after editing the text.

A **layout paragraph** is the range selected by the application. It may contain
multiple **bidi scopes**: Unicode bidi-class B separators independently terminate
directional resolution. CRLF is one separator. Every scope uses the base
direction supplied to `ParagraphFromText`; this is not first-strong detection.
Layout paragraph discovery and bidi scope detection are separate operations.

`para.BidiAnalysis()` returns the reusable, read-only `*bidi.Analysis` for the
complete original paragraph:

- `Len()` includes all source bytes, including controls and separators.
- `LogicalSegments()` yields resolved directional intervals in source order,
  including text inside nested isolates. These are shaping intervals, not visual
  output order. Numbers inside RTL text may form LTR intervals.
- `Separators()` yields terminating `[From,To)` intervals, including consecutive
  and trailing separators. A trailing separator does not add another empty scope.
- Controls and separator bytes are omitted from logical shaping segments. Gaps
  between segments are therefore expected; adjacent equal-direction intervals
  need not be merged.

Clients normally do not need to manipulate numeric embedding levels. Use
`BidiStyleRanges()` to intersect resolved directions with styles before shaping,
and `Line()` for the visual ordering of a chosen line. Do not reorder the complete
paragraph once and then slice that ordering into lines: line boundaries affect
levels and ordering.

`BidiStyleRanges()` traverses logical order and supplies fresh bounded readers.
Its iterator captures the current text, styles, and remaining-text origin when
requested; it supports repeated traversal and early exit. It omits controls and
separators just like `LogicalSegments()`.

**Direction types differ:** `BidiStyleChange.BidiDir` is
`golang.org/x/text/unicode/bidi.Direction`. Constructors, analysis segments, and
visual runs use `github.com/npillmayer/uax/bidi.Direction`. Compare against the
constants from the appropriate package; they are distinct Go types.

## Extract and order a line

Choose a line boundary using your line-breaking and shaping logic, then call:

```go
lineFrom, lineTo := uint64(0), para.BidiAnalysis().Len()
line, order, err := para.Line(lineFrom, lineTo) // Whole paragraph only if one scope.
if err != nil {
    panic(err)
}
for _, run := range order.Runs {
    for segment := range run.Segments(run.IsOpposite(bidi.LeftToRight)) {
        // segment.From and segment.To index line, not the original paragraph.
        part, err := line.Section(segment.From, segment.To)
        if err != nil {
            panic(err)
        }
        fmt.Printf("visual interval [%d,%d) %v: %+q\n",
            segment.From, segment.To, segment.Dir, part.Raw().String())
    }
}
```

This continues the first example. `order.Runs` is in left-to-right visual order,
even for an RTL paragraph. `Run.Segments` visits the source intervals of each run
in the requested order without modifying the ordering. The bytes in each interval
remain in **logical** order. Supply their direction to your shaper; do not reverse
UTF-8 bytes. If subdividing by style, preserve the correct directional placement
of those subruns too. This diagnostic example is not a glyph renderer.

`Line` applies UAX #9 rule L1 from the original character classes before
reordering, including trailing whitespace and the final line. It does not choose
line breaks, enforce grapheme boundaries, shape glyphs, or measure them.

- The requested interval must stay within one bidi scope. Crossing a boundary
  returns `*bidi.ScopeBoundaryError`; use `BidiAnalysis().Separators()` when
  selecting mandatory boundaries.
- A line may include its terminating separator or end just before it. The raw
  `Text` retains included separator/control bytes, but visual segments omit them.
- Empty and separator-only lines are valid and may have no visual runs. Preserve
  their layout separately rather than relying on a run to represent an empty line.
- Reversed or out-of-bounds intervals, UTF-8 interiors, and CRLF interiors fail.
- Extraction is non-consuming. Lines can be requested repeatedly or out of order;
  returned text/style snapshots and orderings are independent.

The lower-level `BidiAnalysis().Line(from, to)` returns resolved levels in
original-paragraph coordinates, not the styled line-local result. Prefer
`Paragraph.Line` to also obtain styled text, automatic L1 handling, and reordering.

## Coordinate reference

All positions below are UTF-8 byte offsets. `Paragraph.Offset` records the start
of the selected paragraph in its enclosing text; it is not an input offset for
paragraph methods.

| API | Coordinate origin |
| --- | --- |
| `ParagraphFromText(&text, from, to, ...)` | Enclosing `Text` |
| `BidiAnalysis().LogicalSegments()` and `.Separators()` | Original paragraph |
| `Paragraph.Line(from, to)` inputs | Original paragraph, even after `WrapAt` |
| Returned line `Text` and `Ordering` | Start of that line |
| `Paragraph.Raw`, `Reader`, `Style`, `StyleRanges`, `BidiStyleRanges` | Current remaining paragraph |
| `Paragraph.WrapAt(pos)` endpoint | Original paragraph |

For a line-local position `p` extracted by `Line(lineFrom, lineTo)`:

```text
analysis position = lineFrom + p
enclosing source position = para.Offset + lineFrom + p
```

After consuming text with `WrapAt`, the remaining-text origin is
`cutoff = para.BidiAnalysis().Len() - para.Raw().Len()`. Add `cutoff` to a current
`BidiStyleRanges` position to recover the original-paragraph position. `Offset`
does not change when wrapping. `BidiAnalysis` still describes the full original
paragraph; if slicing its intervals yourself, retain the original `Raw()` value
before wrapping. `Line()` retains that source for you.

## Out-of-line isolate markup

Pass nil markup when the text already contains the relevant directional controls
or needs none. To describe isolates without inserting control bytes, provide a
`bidi.OutOfLineBidiMarkup` callback returning `bidi.MarkupLRI`, `MarkupRLI`,
`MarkupPDI`, `MarkupPDILRI`, `MarkupPDIRLI`, or zero.

```go
text := styled.TextFromString("a\u05d0\u05d1z")
markup := func(at uint64) int {
    switch at {
    case 1: // Start an RTL isolate before the two Hebrew letters.
        return bidi.MarkupRLI
    case 5: // Close it before z; each Hebrew letter occupies two UTF-8 bytes.
        return bidi.MarkupPDI
    default:
        return 0
    }
}
para, err := styled.ParagraphFromText(
    &text, 0, text.Raw().Len(), bidi.LeftToRight, markup,
)
if err != nil {
    panic(err)
}
fmt.Println(para.BidiAnalysis().Len()) // 6; markup adds no source bytes.
```

For `ParagraphFromText`, callback positions are local to the selected paragraph,
even if its `from` is nonzero. Positions do not restart at internal scope
boundaries. Callbacks may be queried at starts and ends, including zero and the
paragraph length; return stable results for the paragraph's lifetime.

Literal isolates end at a scope boundary. If an external document style spans
multiple bidi scopes or selected layout paragraphs, its owner must supply opening
markup at each new start. The package does not reconstruct enclosing CSS markup.
The bidi engine supports LRI/RLI/PDI isolates; FSI and legacy embedding/override
controls are not supported. Do not assume complete UAX #9 conformance.

## Discover layout paragraphs

`FindParagraphSpans`, `ParagraphAt`, and `ParagraphsInRange` expose the
[metrics paragraph policies](../metrics/README.md), including the documented
CRLF limitation of batch discovery. To construct paragraphs too:

```go
paragraphs, err := styled.ParagraphsFromText(&text, styled.ParagraphPolicy{
    Delimiters: styled.ParagraphByBlankLines,
    KeepEmpty:  false,
}, bidi.LeftToRight, nil)
if err != nil {
    panic(err)
}
for _, para := range paragraphs {
    fmt.Println(para.Offset, para.Raw().Len())
}
```

Unlike `ParagraphFromText`, a markup callback passed to `ParagraphsFromText`
receives **enclosing-source** offsets. Each result's analysis remains
paragraph-local. Discovery excludes delimiter bytes; blank-line mode may leave
single line breaks inside a layout paragraph, creating multiple bidi scopes.

## Consuming and compatibility APIs

`WrapAt(pos)` consumes `[cutoff,pos)` and returns the same line-local text and
ordering as `Line(cutoff,pos)`. Only a successful call advances the remaining
text and styles. It rejects scope-crossing requests rather than choosing an
earlier break. Use non-consuming `Line` for relayout at different widths or
independent access; it can still extract already consumed text.

`BidiLevels()` is deprecated. It lazily creates a mutable, flattened view for
the remaining text, treating internal paragraph separators as whitespace rather
than independent scopes. `WrapAt` consumes that view if it exists. It is not a
substitute for `BidiAnalysis` and should not be used by new layout code.

## Related packages and examples

- [inline](inline/README.md): import simple HTML inline styling, including a parsed DOM.
- [formatter](formatter/README.md): fixed-width line selection and output drivers.
- [Executable examples](example_test.go): logical shaping spans, scope boundaries,
  nonzero source offsets, independent lines, and external isolate markup.

Run the examples with `go test ./styled -run '^Example'` from the module root.
