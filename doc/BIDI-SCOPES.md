# Bidi Scopes in Styled Paragraphs

## Findings

The sibling module `uax` provides `bidi.Analyze(reader, markup, options...)`.
It is a suitable foundation for `styled.Paragraph`, especially when a layout
paragraph contains preserved newlines or nested directional isolates.

A layout paragraph and a bidi scope are different concepts. `Analyze` retains
one input while independently resolving scopes terminated by Unicode bidi-class
`B` separators. CRLF forms one separator. Consecutive and trailing separators
remain represented, but a trailing separator does not create another empty
scope. Nested isolates are resolved within each scope. The supplied base
direction applies to every scope; this is not first-strong detection.

The main APIs are:

- `LogicalSegments()`: shaping intervals in logical order, descending into
  nested isolates. Separators and isolate controls are omitted, leaving gaps.
- `Separators()`: explicit separator intervals, including consecutive ones.
- `Line(from, to)`: independent working levels for one selected line. It rejects
  invalid byte endpoints, CRLF interiors, and intervals crossing scope boundaries.
- `Len()` and `ParagraphDirection()`: input length and supplied base direction.

All positions are half-open UTF-8 byte intervals in the original analysis input.
Line extraction does not rebase them. Analysis is reusable; splitting, applying
L1, and reordering extracted levels do not alter it. The caller retains the text.

### Existing integration and observed limitations

Before this migration, `ParagraphFromText` called `ResolveParagraph` with
`IgnoreParagraphSeparators(true)`. This treats separators as whitespace and
permits bidi context to continue across them. `Analyze` rejects that option.

Before PR 2, `BidiStyleRanges` read `ResolvedLevels.Range()`, a shallow view of the outer
level structure. A probe using `a\u2067אב\u2066cd\u2069גד\u2069z` produced
one LTR range covering all 24 bytes through the pre-migration styled iterator.
`Analyze.LogicalSegments()` instead produced:

| Bytes | Direction |
| --- | --- |
| [0,1) | LTR |
| [4,8) | RTL |
| [11,13) | LTR |
| [16,20) | RTL |
| [23,24) | LTR |

The gaps contain isolate controls and must not become shaping text.

`WrapAt` consumes text and mutable levels, rebasing the remaining levels. The
formatter expects its returned ordering to use line-local offsets. This differs
from `Analysis.Line`, whose positions stay relative to the original paragraph.
The existing wrapping path also does not apply UAX#9 L1 resets.

The formatter's `firstFit` uses fragment widths but ignores mandatory-break
penalties. A probe with `A\n\nB` at width 80 selected one wrapped line containing
all four bytes. `Analysis.Line(0, 4)` rejects this interval because it crosses a
scope boundary at byte 2. A correct layout must preserve the intervening empty
line while excluding separator bytes from shaped output.

Baseline tests in `styled/...`, `metrics`, and sibling `uax/bidi` passed during
evaluation; these probes expose behaviors not covered by those baseline tests.

## Adaptation Plan

### PR 1: Paragraph analysis and coordinates

Construct a `bidi.Analysis` for each `styled.Paragraph`, propagate analysis
errors, and expose it through `BidiAnalysis()`. Keep the layout paragraph intact.
Document paragraph-relative positions, source offsets, and external markup.

For this transitional PR, retain separately resolved legacy levels for
`BidiLevels`, `BidiStyleRanges`, and `WrapAt`. Deprecate `BidiLevels`: flattening
independent scopes into one legacy result would misrepresent them. This bridge
temporarily incurs two resolutions and may query markup positions repeatedly.
Remove it as consumers migrate; the new accessor alone does not fix the legacy
iterator or formatter. No scope-aware guarantees are added to those consumers
in PR 1.

### PR 2: Bidi and style intersection

Intersect style spans with `Analysis.LogicalSegments()` using explicit interval
bounds: `max(styleFrom, segment.From)` to `min(styleTo, segment.To)`. Emit only
nonempty intersections and obtain text with bounded readers. Do not assume bidi
segments cover every source byte. Keep iteration state inside each traversal so
reuse, early exit, and independent iteration work correctly. Preserve separator
metadata separately for the line breaker.

Implemented in PR 2: `BidiStyleRanges` now streams the intersection using a
pull iterator over logical segments and a forward traversal of style runs.
Neither stream is materialized into a slice, and bounded cord readers replace
the previous whole-style-run copies. Direction comes directly from each resolved
segment, including LTR number runs inside RTL scopes. Equal-direction isolate
boundaries remain separate; empty intersections are never emitted.

The iterator captures a snapshot of the current text, styles, and consumed byte
count when requested. Repeated, nested, and early-stopped traversals have their
own state and fresh readers. Returned readers can also be consumed after
iteration. `Text.StyleRanges` now keeps its offset inside the traversal closure,
fixing reuse of that iterator as well.

For compatibility, `BidiStyleChange.Position` stays relative to the remaining
paragraph after `WrapAt`, matching `Raw()`. Intersection is computed in original
analysis coordinates and then translated by the consumed byte count. Add that
count to map a returned position to `BidiAnalysis`, and add `Offset` as well for
the enclosing source text. An iterator obtained before wrapping or styling keeps
its earlier snapshot. The existing public `int` position/length fields and
`golang.org/x/text/unicode/bidi.Direction` type are preserved.

Separator information remains in `BidiAnalysis().Separators()` and is unchanged
by style iteration. Nil, zero-value, consumed, and shaping-text-free paragraphs
yield no intervals. Legacy levels are now used only by `BidiLevels` and `WrapAt`;
their temporary extra resolution remains until the line API migration.

### PR 3: Independent line extraction

Prefer a nonmutating paragraph line-extraction API backed by `Analysis.Line`.
Retain `WrapAt` as a compatibility adapter if required. Validate and extract a
line before changing paragraph state. Apply L1 to eligible intervals identified
from original character classes before reordering, including the final line.
Resolve the original-paragraph versus line-local coordinate conversion explicitly.
The original analysis should support repeated layout attempts without reanalysis.

### PR 4: Formatter integration

Honor UAX#14 mandatory breaks and ensure selected lines never cross bidi scope
boundaries. Retain consecutive separators as empty lines, and avoid outputting
separator bytes again as ordinary text. Adapt source slicing to the line API's
coordinate contract. Decide explicitly whether a trailing separator creates an
extra layout line; bidi analysis does not make that decision.

## Coordinate and Markup Contract (PR 1)

- `ParagraphFromText(text, from, to, direction, markup)` selects `[from,to)`
  in the supplied text. Its markup callback receives offsets relative to the
  selected paragraph, preserving the existing single-paragraph convention.
- `ParagraphsFromText` accepts markup in complete source-text coordinates and
  translates it for each discovered paragraph. This clarifies and changes its
  old behavior, which forwarded the same callback without translation.
- Analysis segment, separator, and line positions are relative to the original
  selected paragraph, never an internal scope. Add `Paragraph.Offset` for source
  coordinates. After `WrapAt`, analysis positions still refer to the original
  paragraph even though `Raw()` contains only the remaining text.
- Callbacks return `bidi.Markup*` constants or zero. They must be stable for
  repeated queries and handle scope starts and ends, including position zero
  and the paragraph length. Markup consumes no source bytes.
- Literal isolates terminate at scope boundaries. The markup owner must supply
  any required external closing/reopening markup when a CSS isolate continues
  across a boundary or when a selected paragraph begins inside such an isolate.
- Apply whitespace processing before paragraph construction. Analysis errors,
  including invalid UTF-8, return no paragraph. Base direction is explicit and
  applies equally to empty scopes.
- Paragraph construction takes its own Text value over persistent trees. Source
  reassignment does not alter the paragraph, and wrapping does not consume the
  caller's Text. Style changes do not invalidate analysis. Clients retaining an
  analysis after consuming a paragraph must also retain the original source cord
  if they need its text. Treat the returned analysis as read-only.

## Scope and Follow-up Validation

`metrics` remains responsible for application-level paragraph discovery.
`ParagraphByBlankLines` may intentionally leave single newlines inside one layout
paragraph. Its LF/CRLF convention is narrower than Unicode bidi-class `B`, which
also includes standalone CR and other separators. Do not redefine paragraph
discovery to mirror bidi scopes. No adaptation is required in `cordext`, `btree`,
or `chunk` for this API migration.

HTML/CSS processing remains a client responsibility. `styled/inline` does not
currently implement CSS bidi markup or whitespace normalization; `Analyze` does
not provide those features automatically.

Regression coverage should include nested isolates, numbers within RTL text,
nonzero paragraph offsets, external markup at scope starts, repeated and empty
separators, CRLF, empty input, invalid UTF-8, independent line extraction, L1
resets, repeated iterator traversal, and failed line extraction without mutation.
PR 1 covers analysis construction, its coordinate/markup contracts, rejection
of invalid section boundaries, and independence from legacy operations. Cord
constructors already reject malformed UTF-8; the sibling `uax/bidi` tests cover
analysis failures for malformed input and reader errors. PR 2 covers nested and
external isolates, styles crossing directional boundaries, numbers in RTL text,
control-only styles, separator gaps, empty input, equal-direction isolate
boundaries, nonzero paragraph offsets, reusable/nested/early-stopped iteration,
retained readers, snapshots across styling and wrapping, and remaining-text
coordinates after scope boundaries. Line-layout and formatter behavior belong
to the subsequent PRs.
