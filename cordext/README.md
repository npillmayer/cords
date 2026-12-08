# cordext

`github.com/npillmayer/cords/cordext` provides `CordEx[E]`: persistent UTF-8 text
with the standard byte/rune/newline summaries and an optional application-defined
summary `E`. Choose `cords.Cord` for a simpler text-only API; use `CordEx` when
working with `styled`, `metrics`, or custom indexed properties.

## Attach a summary

This example counts ASCII question marks. Extension aggregation must be
associative, with `Zero` as its identity, and must preserve concatenation order.

```go
package main

import (
    "fmt"
    "strings"

    "github.com/npillmayer/cords/cordext"
)

type questions struct{}

func (questions) MagicID() string { return "example.question-count.v1" }
func (questions) Zero() uint64 { return 0 }
func (questions) Add(a, b uint64) uint64 { return a + b }
func (questions) FromSegment(s cordext.TextSegment) uint64 {
    return uint64(strings.Count(s.String(), "?"))
}

func main() {
    text, err := cordext.FromStringWithExtension[uint64]("Ready? Go?", questions{})
    if err != nil {
        panic(err)
    }
    count, available := text.Ext()
    fmt.Println(text.Len(), count, available) // 10 2 true

    prefix, _, err := text.Split(6)
    if err != nil {
        panic(err)
    }
    count, _ = prefix.Ext()
    fmt.Println(prefix.String(), count) // Ready? 1
}
```

Keep extension implementations deterministic and side-effect free. `MagicID`
identifies compatible semantics when combining cords; change it if those semantics
change. Extension values must also be treated as immutable. Construct even an
empty extension-enabled cord with `FromStringWithExtension` or
`NewBuilderWithExtension` so it carries the configuration.

## Text operations

`FromStringNoExt` creates `CordEx[btree.NO_EXT]` from valid UTF-8. For validated,
incremental input use `NewBuilderNoExt` or `NewBuilderWithExtension`, append with
`AppendString`, `AppendBytes`, or `AppendChunk`, then finalize with `Cord()`.
Finalization seals a builder; `Reset()` starts a new build.

`Insert`, `Split`, `Cut`, `Concat`, and `Substr` return new cords without modifying
their inputs. Keep the returned value. `Report(start,length)` returns a Go string;
`Substr(start,length)` returns a cord. Their lengths and offsets count bytes, and
structural edits must respect UTF-8 boundaries. `Len()` reports bytes;
`Summary().Chars` and `Summary().Lines` report runes and LF characters respectively.

Use `Reader()` or `BoundedReader(from,to)` to stream text rather than flattening
it. `RangeChunk` and `RangeTextSegment` traverse fragments. `ByteRangeBounded`
uses byte coordinates; `ChunkRangeBounded` and `PrefixExt` use tree item indices,
not bytes. `Tree()` exposes the underlying tree for lower-level queries; treat
shared items and summary values as read-only.

## Search a summary dimension

`NewExtCursor(text, dimension)` seeks through extension summaries using a
`btree.Dimension[E,K]`. For the example above, a count dimension can locate the
chunk containing the nth question mark. The cursor returns a **chunk**, not the
exact matching byte: inspect that chunk to locate individual occurrences.
See [btree](../btree/README.md) for seek coordinates and accumulation rules.

For ordinary bytes, runes, and LF counts, create a `btree.NewCursor` over
`text.Tree()` with the matching dimension from [chunk](../chunk/README.md).
