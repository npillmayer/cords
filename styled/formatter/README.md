# formatter

`github.com/npillmayer/cords/styled/formatter` selects fixed-width lines from a
`styled.Paragraph` and sends styled directional spans to an output driver. Use
`Output` with your own `io.Writer`, a console driver, or an implementation of
`Format`.

## Write a paragraph

```go
package main

import (
    "bytes"
    "fmt"

    "github.com/npillmayer/cords/styled"
    "github.com/npillmayer/cords/styled/formatter"
    "github.com/npillmayer/uax/bidi"
)

func main() {
    text := styled.TextFromString("First line\nSecond line")
    para, err := styled.ParagraphFromText(
        &text, 0, text.Raw().Len(), bidi.LeftToRight, nil,
    )
    if err != nil {
        panic(err)
    }
    driver := formatter.NewConsoleFixedWidthFormat(
        &formatter.EmptyCodes, nil, formatter.ReorderNone,
    )
    var out bytes.Buffer
    if err := formatter.Output(para, &out, &formatter.Config{
        LineWidth: 40,
    }, driver); err != nil {
        panic(err)
    }
    fmt.Print(out.String())
    // First line
    // Second line
}
```

`Output` does not consume the paragraph. Repeat it with another width without
reconstructing the paragraph; if you previously called `WrapAt`, it formats only
the remainder. It uses `Paragraph.Line` to obtain line-local bidi ordering and
apply line-specific rules. See the [styled guide](../README.md) for lower-level
layout and shaping access.

## Width and line boundaries

Pass non-nil paragraph, writer, configuration, and driver values. `LineWidth`
must be positive and measures fixed-width character cells rather than glyph
advance widths. A nil `Context` uses `uax11.LatinContext` without changing the
configuration. Set `Context` explicitly when another width context is needed.
`Justify` and `Debug` are not currently acted on by `Output`.

Line selection uses a first-fit policy with Unicode line-break opportunities.
Mandatory line breaks and bidi scope boundaries always end a line. An oversized
unbreakable fragment is kept intact; width is not a hard truncation limit.
Whitespace is preserved rather than trimmed.

Separator and isolate-control bytes are not sent as ordinary `StyledText`.
`Newline` is called once per selected line, including empty lines from consecutive
separators. A trailing separator ends its line but does not add another empty
line. Empty input emits no lines, though preamble/postamble callbacks still run.

## Output drivers

`NewConsoleFixedWidthFormat(codes, colors, reorder)` accepts terminal control
sequences, an optional map from styles to `*color.Color`, and a reordering hint.
`EmptyCodes` emits only newline delimiters; `StandardCodes` supplies bidi terminal
control sequences, and `WindowsCodes` uses CRLF. Use `driver.Print` for stdout,
or `Output` to choose another writer.

- `ReorderNone`: the output device handles character reordering inside supplied
  directional spans. This is not a raw-source pass-through of the whole paragraph.
- `ReorderWords`: the device handles RTL words but needs phrase-level assistance.
- `ReorderGraphemes`: the application reverses grapheme order for RTL spans.

Select these according to the actual terminal/device. Reordering is not glyph
shaping; this package is not a proportional-font layout engine. `NewHTML` provides
an additional basic HTML driver, not a document/CSS renderer.

A custom `Format` receives `Preamble`, direction notifications (`LTR`/`RTL`),
`StyledText`, `Newline`, and `Postamble`. The interface also declares `Line`, but
`Output` does not currently call it. Driver callbacks have no error return;
custom drivers must retain writer errors themselves if those need reporting.
