# btree

`github.com/npillmayer/cords/btree` is a persistent summarized sequence, not a
key/value map. Store items with an associative summary, edit by item index, and
use a dimension to seek by a cumulative property such as byte count.

## Build and seek

```go
package main

import (
    "fmt"

    "github.com/npillmayer/cords/btree"
    "github.com/npillmayer/cords/chunk"
)

func main() {
    tree, err := btree.New(btree.Config[chunk.Chunk, chunk.Summary, btree.NO_EXT]{
        Monoid: chunk.Monoid{},
    })
    if err != nil {
        panic(err)
    }
    first, err := chunk.New("ab")
    if err != nil {
        panic(err)
    }
    second, err := chunk.New("cde")
    if err != nil {
        panic(err)
    }
    tree, err = tree.InsertAt(0, first, second)
    if err != nil {
        panic(err)
    }
    cursor, err := btree.NewCursor(tree, chunk.ByteDimension{})
    if err != nil {
        panic(err)
    }
    // Byte offset 2 is the third byte; seek its cumulative count, 3.
    index, item, reached, found, err := cursor.SeekItem(uint64(2 + 1))
    if err != nil {
        panic(err)
    }
    fmt.Println(index, item.String(), reached, found) // 1 cde 5 true
}
```

The generic parameters of `Tree[I,S,E]` and `Config[I,S,E]` are the item, summary,
and optional extension types. Items implement `Summary() S`; the configuration's
`Monoid` implements `Zero() S` and associative `Add(S,S) S`. Use `NO_EXT` when no
extension is needed. Treat items, summaries, and extension values as immutable.

## Edit a sequence

`InsertAt`, `DeleteAt`, `DeleteRange`, `SplitAt`, and `Concat` return new trees
while sharing unchanged structure. Keep their results; the input tree remains a
snapshot. `Clone()` also creates a shared snapshot.

All item indices are zero-based `int64`, not bytes. `DeleteRange(index,count)`
takes a count; `ItemRange(from,to)` uses a half-open interval and returns indices
with items. `At(index)` retrieves one item. `PrefixSummary(index)` aggregates
items strictly before `index`; `Summary()` aggregates the whole tree. `Check()`
validates tree invariants and is useful in tests.

## Dimensions and cursor coordinates

A `Dimension[S,K]` defines `Zero() K`, `Add(K,S) K`, and `Compare(K,K) int`.
Accumulation must be consistent with summary aggregation and monotone in the
chosen ordering so whole subtrees can be skipped. `K` need not be an integer.

`SeekItem(target)` finds the first item whose **inclusive prefix** reaches the
target. It returns a zero-based item index, the item, the accumulated value
through that item, and a `found` flag. The accumulated value is not a local
position inside the item. For additive byte counts:

```text
chunk start = reached - item byte length
local byte = requested byte offset - chunk start
```

`Seek(target)` returns the same index and accumulated value without the item or
`found` flag. Both return `Len()` and the total when the target exceeds the total.
For `target <= Zero()` or an empty tree, the index is zero and accumulation is
`Zero()`; `SeekItem` reports `found == false`.

For byte offset `p < totalBytes`, seek `p+1`: seeking `p` would choose the preceding
item at an exact boundary. For the nth LF, seek `n` with `chunk.LineDimension`,
then inspect that item's newline bitmap to locate the byte. Repeated seeks are
independent queries, not an automatically advancing match iterator. To find all
matches, inspect all matches in a candidate item and then seek the next cumulative
count, or traverse `ItemRange` after an initial seek.

## Extension summaries

A `SumExtension[I,S,E]` provides `MagicID`, `Zero`, `FromItem`, and `Add` for an
additional aggregate. Set `Config.Extension` and use `Ext`, `PrefixExt`, and
`NewExtCursor` to query it. `MagicID` identifies compatible extension semantics.
For text-specific extension construction, see [cordext](../cordext/README.md).
