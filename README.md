# Cords

`github.com/npillmayer/cords` provides persistent UTF-8 text: a cord can be split,
joined, or edited without changing earlier values. Use it when clients need
text snapshots, incremental construction, or substring operations without
materializing the entire document as a Go string.

## Edit text

```go
package main

import (
    "fmt"

    "github.com/npillmayer/cords"
)

func main() {
    original := cords.FromString("Hello world")
    edited, err := cords.Insert(original, cords.FromString(","), 5)
    if err != nil {
        panic(err)
    }
    word, err := cords.Substr(edited, 7, 5) // Start byte and byte length.
    if err != nil {
        panic(err)
    }
    fmt.Println(original.String()) // Hello world
    fmt.Println(edited.String())   // Hello, world
    fmt.Println(word.String())     // world
}
```

`Concat`, `Insert`, `Split`, `Cut`, and `Substr` return new cords; keep their
results. `Cut(c,start,length)` returns both the remaining cord and the removed
section. A zero-value `Cord` is empty.

Positions and lengths are **UTF-8 byte counts**. Edits must not split a rune;
invalid boundaries and out-of-range positions return errors. `Len()` counts
bytes, `CharCount()` counts Unicode scalar values, and `LineCount()` counts LF
characters, not visual lines. Rune counts are not grapheme or display widths.
For rune-based navigation use `NewCharCursor`, `PosFromByte`, and `SplitRunes`.
A `Pos` belongs to the text snapshot whose coordinates it describes.

## Build and read

`FromString` requires valid UTF-8. For input validation and incremental
construction, use a builder:

```go
builder := cords.NewBuilder()
for _, part := range []string{"Hello", " ", "world"} {
    if err := builder.AppendString(part); err != nil {
        panic(err)
    }
}
text := builder.Cord()
fmt.Println(text.String()) // Hello world
```

The snippet uses the imports from the first example. `AppendBytes` also validates
UTF-8; each append must contain complete runes. `Cord()` seals the builder,
repeated calls return the same value, and `Reset()` starts another build.

`String()` materializes all text. Prefer `Reader()` for streaming,
`Report(start,length)` for a Go string containing a selected range, or `Substr`
for another cord. `RangeChunk` and `RangeTextSegment` expose fragment iteration
without flattening the document.

## Package guides

| Package | Use it for |
| --- | --- |
| [cords](README.md) | Plain persistent text and editing |
| [styled](styled/README.md) | Style ranges, bidi analysis, shaping intervals, and line extraction |
| [styled/inline](styled/inline/README.md) | Simple HTML inline-style import, including parsed DOM nodes |
| [styled/formatter](styled/formatter/README.md) | Fixed-width paragraph formatting and output drivers |
| [metrics](metrics/README.md) | Finding paragraph spans or the next separator |
| [textfile](textfile/README.md) | Loading UTF-8 files into cords |
| [cordext](cordext/README.md) | Cords with application-defined aggregate summaries |
| [chunk](chunk/README.md) | Small UTF-8 fragments and local boundary/newline bitmaps |
| [btree](btree/README.md) | Generic summarized sequences and dimension-based lookup |

For styled layout, start with the [paragraph and bidi guide](styled/README.md).
Each package README describes current client APIs and examples; design notes
live separately in `doc/`.

## Development

Use a Go toolchain compatible with [go.mod](go.mod). This checkout's local
`replace` directives select sibling development dependencies; configure those
paths for your environment before building. Run `go test ./...` from the module
root. The project is distributed under the [BSD 3-Clause License](LICENSE).
