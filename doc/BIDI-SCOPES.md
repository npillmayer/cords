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

Before PR 3, `WrapAt` consumed text and mutable levels, rebasing the remaining levels. The
formatter expects its returned ordering to use line-local offsets. This differs
from `Analysis.Line`, whose positions stay relative to the original paragraph.
That wrapping path did not apply UAX#9 L1 resets.

Before PR 4, the formatter's `firstFit` used fragment widths but ignored mandatory
breaks. A probe with `A\n\nB` at width 80 selected one wrapped line containing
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
yield no intervals. After PR 2, legacy levels were used only by `BidiLevels` and
`WrapAt`; PR 3 removes that dependency from wrapping.

### PR 3: Independent line extraction

Prefer a nonmutating paragraph line-extraction API backed by `Analysis.Line`.
Retain `WrapAt` as a compatibility adapter if required. Validate and extract a
line before changing paragraph state. Apply L1 to eligible intervals identified
from original character classes before reordering, including the final line.
Resolve the original-paragraph versus line-local coordinate conversion explicitly.
The original analysis should support repeated layout attempts without reanalysis.

Implemented in PR 3:

```go
line, ordering, err := paragraph.Line(from, to)
```

Inputs are original-paragraph byte offsets, excluding `Paragraph.Offset`.
Both the returned styled text and the ordering use line-local offsets. To map
an ordering segment back to analysis coordinates, add `from`; add `Offset` as
well for enclosing-text coordinates. This deliberate translation differs from
calling `BidiAnalysis().Line` directly, which preserves original offsets.

Each call validates through `Analysis.Line`, copies out persistent text/style
sections, identifies L1 intervals from original bidi classes, applies L1, rebases
the working levels, and reorders them. L1 resets whitespace and isolate-control
sequences at line end or before class S/B separators, including internal tabs.
Final lines receive the same treatment as soft-wrapped lines. Line extraction
does not choose legal grapheme or line-breaking opportunities for the client.

The paragraph retains its complete original Text over persistent trees, so
extraction can be repeated or performed out of order even after `WrapAt` has
consumed text. This retains the source trees for the paragraph's lifetime.
Styling still uses remaining-text coordinates and updates the retained original
styles as well; previously extracted lines remain independent snapshots.

`WrapAt(pos)` delegates to `Line(cutoff, pos)` and prepares the remaining section
before committing state. Invalid bounds, UTF-8/CRLF interiors, and scope crossings
leave text, styles, cutoff, and legacy levels unchanged. Scope crossings propagate
`*bidi.ScopeBoundaryError`. Empty intervals and separator-only lines are valid;
separators stay in the returned Text but do not become visual text. A trailing
separator does not create an additional line automatically.

Construction now performs only `Analyze`. The deprecated `BidiLevels` method
resolves and caches the old flattened representation on first explicit access.
It uses original markup coordinates and rebases to the current remainder. This
compatibility path can query markup again later, so its callback must remain
stable for the paragraph's lifetime. Neither `Line` nor `WrapAt` triggers it.

PR 3 also requires a companion fix in `uax/bidi`: visual flattening must omit
literal isolate delimiters. Tests revealed that their source bytes previously
appeared in visual runs even though `LogicalSegments` omitted them. Filtering
these non-rendering scraps in `extendRuns` preserves their role in resolution
and reordering while excluding them from run lengths and emitted intervals.
The companion tests update old control-inclusive run counts and explicitly
check omission, complete visible-byte coverage, and run lengths after L1.

After PR 3, formatter requests spanning preserved newlines failed validation
rather than silently reordering several scopes as one line. PR 4 supplies the
scope-aware line selection described below.

### PR 4: Formatter integration

Honor UAX#14 mandatory breaks and ensure selected lines never cross bidi scope
boundaries. Retain consecutive separators as empty lines, and avoid outputting
separator bytes again as ordinary text. Adapt source slicing to the line API's
coordinate contract. Decide explicitly whether a trailing separator creates an
extra layout line; bidi analysis does not make that decision.

Implemented in PR 4:

- `formatter.Output` uses nonmutating `Paragraph.Line` rather than `WrapAt`.
  It formats the current remainder and leaves text, styles, and analysis intact.
  Repeated calls can try different widths without reconstructing the paragraph
  or querying its bidi markup again. This changes the old consuming behavior.
- The first-fit breaker processes each interval ending at
  `BidiAnalysis().Separators()` separately. It appends that scope's separator to
  the last selected line, including separator-only scopes. This also enforces
  boundaries such as U+001C, which is bidi class B but not a UAX#14 hard break.
- UAX#14 supplies soft-break opportunities within each scope. Its hard-break
  classes BK, NL, CR, and LF force line endings regardless of available width.
  The breaker recognizes terminator characters rather than comparing penalties
  to `PenaltyForMustBreak`: rule penalties are aggregated, so even mandatory
  boundaries can have a different numeric penalty. This includes U+2028,
  vertical tab, and form feed, which need not end a bidi scope.
- Selected line records retain separate content and terminator endpoints in
  original-paragraph coordinates. The starting offset of a remaining paragraph
  is `BidiAnalysis().Len() - Raw().Len()`; `Paragraph.Offset` is not included.
  Extraction includes the terminator for bidi processing, then emitted visual
  intervals are clipped to the line-local content endpoint. Terminator bytes
  never reach `Format.StyledText`; `Format.Newline` is called once per line.
- Isolate controls have zero measured width and are excluded from emitted text.
  PR 4 added a defensive safeguard for unmatched isolate openers exposed by the
  sibling bidi implementation at scope boundaries. A subsequent `uax/bidi` fix
  now closes unclosed LRI/RLI isolates with zero-length internal markers,
  preserving nesting and omitting controls from logical and visual segments.
  The formatter filter remains as defense for older dependency revisions.
- Exact fits stay on their line. Unbreakable fragments wider than the target
  remain intact rather than generating duplicate or phantom lines. Whitespace
  is preserved, not collapsed or trimmed. Nonpositive line widths and nil or
  uninitialized arguments return an error; segmentation errors are propagated
  before calling the format driver. A nil language context uses the Latin
  default without assigning to the caller's configuration.

Line policy is explicit: `A\n\nB` emits three lines (`A`, empty, `B`), `A\n`
emits one, and `\n\n` emits two empty lines. CRLF counts as one separator.
A trailing separator never adds a further empty line, and empty or fully
consumed input produces no lines. Preamble and postamble are still emitted for
empty input. The same policy applies to UAX#14-only hard terminators.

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
  repeated queries throughout the paragraph's lifetime and handle scope starts and ends, including position zero
  and the paragraph length. Markup consumes no source bytes.
- Literal isolates terminate at scope boundaries. The markup owner must supply
  any required external closing/reopening markup when a CSS isolate continues
  across a boundary or when a selected paragraph begins inside such an isolate.
- Apply whitespace processing before paragraph construction. Analysis errors,
  including invalid UTF-8, return no paragraph. Base direction is explicit and
  applies equally to empty scopes.
- Paragraph construction takes its own Text value over persistent trees. Source
  reassignment does not alter the paragraph, and wrapping does not consume the
  caller's Text. Style changes do not invalidate analysis. PR 3 retains the full
  source for `Paragraph.Line`; `Raw()` still exposes only the remainder. Clients
  using analysis directly for source slicing should retain the original cord.
  Treat the returned analysis as read-only.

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
coordinates after scope boundaries. PR 3 covers independent and repeated line
extraction, styles and coordinates after consuming text, empty/separator-only
lines, L1 for nested isolates, trailing whitespace and internal tabs, atomic
failure, and lazy legacy resolution. PR 4 covers mandatory bidi and UAX#14-only
breaks, CRLF and mixed/consecutive/trailing terminators, exact-fit and oversized
fragments, nested isolates across soft wraps, scope-local RTL/numeric ordering,
L1 at hard breaks, multibyte and nonzero source/remainder offsets, retained
styles, omitted controls, repeated formatting at different widths, stable
markup queries, and invalid formatter arguments.
