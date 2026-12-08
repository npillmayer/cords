/*
Package styled provides persistent UTF-8 text with style ranges, paragraph
discovery, and bidirectional text analysis.

Build or edit a Text, then use ParagraphFromText to prepare a fixed text snapshot
for layout. Paragraph.BidiAnalysis exposes independently resolved bidi scopes;
Paragraph.BidiStyleRanges combines their logical shaping intervals with styles.
Paragraph.Line extracts a chosen line without consuming the paragraph, applies
line-specific bidi rules, and returns styled text and a visual ordering in
line-local byte coordinates.

Ranges use half-open UTF-8 byte coordinates. Paragraph analysis and Line inputs
refer to the original paragraph; add Paragraph.Offset for enclosing-source
positions. Line results are line-local. WrapAt consumes text, so Raw and style
iterators subsequently describe only the remaining paragraph. BidiLevels is a
deprecated flattened compatibility view, not the scope-aware analysis.

_________________________________________________________________________

# BSD 3-Clause License

# Copyright (c) Norbert Pillmayer

For details please refer to the LICENSE file.
*/
package styled

import (
	"github.com/npillmayer/schuko/tracing"
)

// tracer writes to trace with key 'cords.styles'
func tracer() tracing.Trace {
	return tracing.Select("cords.styles")
}

func assert(cond bool, msg string) {
	if !cond {
		panic(msg)
	}
}
