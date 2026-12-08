# chunk

`github.com/npillmayer/cords/chunk` provides small UTF-8 text values with local
character-boundary and newline indexes. Most applications should use `cords` or
`cordext` for arbitrary-length text; use this package when working directly with
fragments or building a summarized tree.

## Construct and slice

```go
package main

import (
    "fmt"

    "github.com/npillmayer/cords/chunk"
)

func main() {
    c, err := chunk.New("a\u00e9\n")
    if err != nil {
        panic(err)
    }
    part, err := c.Slice(1, 3) // Byte range containing one two-byte rune.
    if err != nil {
        panic(err)
    }
    fmt.Printf("%+q: %d bytes, %d runes, %d newlines\n",
        part.String(), c.Summary().Bytes, c.Summary().Chars, c.Summary().Lines)
    // "\u00e9": 4 bytes, 3 runes, 1 newlines
}
```

`New` and `NewBytes` reject invalid UTF-8 and payloads exceeding `MaxBase`
(64 bytes). Split larger input at rune boundaries, or let a cord builder do it.
`Slice(start,end)` and `SplitAt(mid)` require valid UTF-8 boundaries and return
`ChunkSlice` views. Treat chunks and views as immutable, including byte slices
obtained from views. `Chunk.Bytes(buffer)` returns a copy and can reuse a buffer.

## Summaries and bitmaps

- `Summary.Bytes` counts UTF-8 bytes; `Summary.Chars` counts Unicode scalar values,
  not graphemes or display cells.
- `Summary.Lines` counts LF (`\n`) bytes, not displayed lines. Standalone CR and
  other Unicode separators are not counted.
- Bit `i` of `Chars()` marks a rune start at local byte offset `i`; bit `i` of
  `Newlines()` marks an LF. Slicing rebases these indexes to the slice origin.
- `IsCharBoundary` checks local slice/edit boundaries, including the end position.
- `Monoid` combines summaries. `ByteDimension`, `CharDimension`, and
  `LineDimension` adapt them for [btree cursors](../btree/README.md).
