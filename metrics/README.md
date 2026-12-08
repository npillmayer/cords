# metrics

`github.com/npillmayer/cords/metrics` locates layout paragraphs in a
`cordext.CordEx[btree.NO_EXT]`. Results use half-open UTF-8 byte ranges and exclude
paragraph delimiter bytes. Styled-text clients can also use the convenience
functions in [styled](../styled/README.md).

## Process one paragraph at a time

Use `NextParagraphBreak(text, from, mode)` to resume searching after each processed
separator. It uses line summaries and newline bitmaps to locate candidates,
instead of rescanning every byte from the start.

```go
package main

import (
    "fmt"

    "github.com/npillmayer/cords/cordext"
    "github.com/npillmayer/cords/metrics"
)

func main() {
    text := cordext.FromStringNoExt("first\ncontinued\n\nsecond")
    for from := uint64(0); from < text.Len(); {
        br, found, err := metrics.NextParagraphBreak(
            text, from, metrics.ParagraphByBlankLines,
        )
        if err != nil {
            panic(err)
        }
        end := text.Len() // Final paragraph need not have a separator.
        if found {
            end = br.AtByte
        }
        if end > from { // This example skips empty paragraphs.
            paragraph, err := text.Substr(from, end-from)
            if err != nil {
                panic(err)
            }
            fmt.Printf("%q\n", paragraph.String())
        }
        if !found {
            break
        }
        from = br.AtByte + uint64(br.Length)
    }
    // "first\ncontinued"
    // "second"
}
```

`BreakPos{AtByte, Length}` describes the **separator**, not the paragraph text.
The returned boolean reports whether one was found. `from == text.Len()` is a
valid exhausted search; `from > text.Len()` returns an error. Start at a paragraph
boundary when extracting whole paragraphs: searching from an arbitrary byte does
not look backward to recover the start of the containing paragraph. Advance past
the whole separator when resuming, including both bytes of CRLF.

`BreakPos.Length` is a `uint16`. In blank-line mode, separator runs must fit in
65,535 bytes; longer runs are not representable and the current API does not
report overflow.

## Choose delimiter semantics

- `ParagraphByLineBreak` (the zero value) splits at LF or CRLF. Standalone CR is
  ordinary content, not a delimiter.
- `ParagraphByBlankLines` splits at a contiguous run of at least two recognized
  line breaks. A line containing spaces or tabs is not an empty line for this
  policy. Single line breaks remain in paragraph text.
- Other Unicode paragraph separators are not recognized by these policies.
  This differs from Unicode bidi scope boundaries used by `styled.Paragraph`.

`ParagraphPolicy` combines a delimiter mode with `KeepEmpty`. Use it with
`FindParagraphs`, `ParagraphAt`, and `ParagraphsInRange`. `KeepEmpty` controls empty
spans at separators/boundaries, not the detection of separators; therefore
`NextParagraphBreak` takes only a `ParagraphDelimiterPolicy`. Empty input produces
no paragraph spans.

**Current CRLF limitation:** the batch discovery helpers can return incorrect
bounds for CRLF input in blank-line mode or with `KeepEmpty: true`. For example,
blank-line discovery on `"a\r\n\r\nb"` includes the first CR in the first span.
Use the incremental `NextParagraphBreak` path for these inputs, with any empty
paragraph bookkeeping in the caller. The styled discovery wrappers share this
limitation. This does not affect bidi scope analysis in `ParagraphFromText`.

## Query spans

```go
spans := metrics.FindParagraphs(text, metrics.ParagraphPolicy{
    Delimiters: metrics.ParagraphByBlankLines,
    KeepEmpty:  false,
})
for _, span := range spans {
    fmt.Println(span.From, span.To)
}
```

This continues the example above. `ParagraphAt(text,pos,policy)` returns the span
containing `pos`; a delimiter position or EOF is not inside a paragraph and
returns an error. `ParagraphsInRange(text,from,to,policy)` returns overlapping
paragraphs with their full bounds, not clipped to the query interval.
