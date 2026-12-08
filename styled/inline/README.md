# inline

`github.com/npillmayer/cords/styled/inline` imports simple HTML inline styling as
`styled.Text`. Use `TextFromHTML(io.Reader)` to parse markup, or
`InnerText(*html.Node)` when you already have a parsed DOM node.

## Import a parsed element

```go
package main

import (
    "fmt"
    "io"
    "strings"

    "github.com/npillmayer/cords/styled/inline"
    "golang.org/x/net/html"
)

func main() {
    doc, err := html.Parse(strings.NewReader("<p>Hello <b>world</b></p>"))
    if err != nil {
        panic(err)
    }
    var findParagraph func(*html.Node) *html.Node
    findParagraph = func(n *html.Node) *html.Node {
        if n.Type == html.ElementNode && n.Data == "p" {
            return n
        }
        for child := n.FirstChild; child != nil; child = child.NextSibling {
            if found := findParagraph(child); found != nil {
                return found
            }
        }
        return nil
    }
    paragraph := findParagraph(doc)
    if paragraph == nil {
        panic("missing paragraph element")
    }
    text, err := inline.InnerText(paragraph)
    if err != nil {
        panic(err)
    }
    for span, reader := range text.StyleRanges() {
        content, err := io.ReadAll(reader)
        if err != nil {
            panic(err)
        }
        fmt.Printf("%q: style=%v\n", content, span.Style)
    }
}
```

For a reader containing the markup, the shorter entry point is
`inline.TextFromHTML(strings.NewReader("<p>Hello <b>world</b></p>"))`.
Both functions return a `styled.Text`, not a bidi-analyzed paragraph. Apply any
document whitespace processing, then use
[styled.ParagraphFromText](../README.md#paragraph-analysis-and-bidi-levels).

## Styles and scope

The predefined `Style` values implement `styled.Style`: `PlainStyle`, `BoldStyle`,
`ItalicsStyle`, `StrongStyle`, `EmStyle`, `SmallStyle`, and `MarkedStyle`.
`StyleFromHTMLName` recognizes `b`, `i`, `strong`, `em`, `small`, and the literal
tag name `marked` (not HTML's `mark`). `Add` and `Minus` combine/remove style flags
when creating styles directly.

This is a small text-and-style importer, not browser HTML/CSS rendering:

- Text descendants are collected; unknown elements retain the inherited style.
- A nested recognized style replaces the active style rather than computing a
  CSS cascade or automatically combining flags.
- There is no whitespace collapsing, block-layout reconstruction, or automatic
  newline insertion for `br` and paragraph tags.
- CSS visibility is not evaluated, so choose the intended content node rather
  than expecting hidden text or script/style content to be filtered.
- HTML `dir`, `bdi`, and CSS `unicode-bidi` are not converted into isolate markup.
  Supply the required bidi context and out-of-line markup when creating a
  `styled.Paragraph`.
