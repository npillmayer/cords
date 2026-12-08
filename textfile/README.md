# textfile

`github.com/npillmayer/cords/textfile` loads a regular UTF-8 file into a
`cords.Cord`. `Load` is synchronous: a successful return contains the entire file,
ready for substring operations, editing, or streaming through `Reader()`.

## Load a file

```go
package main

import (
    "fmt"
    "os"

    "github.com/npillmayer/cords/textfile"
)

func main() {
    if len(os.Args) != 2 {
        fmt.Fprintln(os.Stderr, "usage: readcord FILE")
        return
    }
    text, err := textfile.Load(os.Args[1], 0, 0, nil)
    if err != nil {
        fmt.Fprintln(os.Stderr, err)
        os.Exit(1)
    }
    fmt.Printf("%d bytes, %d runes, %d newline characters\n",
        text.Len(), text.CharCount(), text.LineCount())
}
```

## Arguments and lifecycle

The signature is `Load(name string, initialPos, fragSize int64,
wg *sync.WaitGroup) (cords.Cord, error)`.

- `name` must identify a regular file. Directories and other nonregular files
  are rejected.
- `initialPos` is ignored; the complete file is always loaded from its start.
- `fragSize` selects a read-buffer size in bytes, not the size of cord fragments.
  Values from 1 through 10240 are accepted; other values select an automatic size.
- `wg` may be nil. When non-nil, `Load` adds one and defers `Done` for this call.
  It does not make the call asynchronous. For caller-managed goroutines, prefer
  your own surrounding `Add`/`Done` and pass nil here.

The loader closes its file before returning, validates UTF-8 across read-buffer
boundaries, and returns an empty cord for an empty file. Opening, reading, or
validation failures return an error and no partial text. The result is a snapshot,
not a live view of subsequent file edits.

There is no public progressive-loading, cancellation, or partial-snapshot API.
For text already held in memory or supplied by another reader, use a
[cord builder](../README.md#build-and-read), preserving complete UTF-8 sequences
across appends.
