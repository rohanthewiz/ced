# Reference-style links and HTML anchors in the markdown preview

Session: `b0fc838c-c961-4669-8525-7b588b41a7e9`

## Ask

N-157: `[text][ref]` and `[ref]` were shown as written, neither styled nor
clickable, because resolving one needs a table of the document's
`[ref]: url` definitions. HTML anchors (`<a name="x">`) were not `#x`
targets either.

## What it does

| Written | Preview |
|---|---|
| `[text][ref]`, `[ref][]`, `[ref]` | a link like any other: click, `Tab` + `Enter`, hover label |
| `![alt][ref]` | `▣ alt` |
| `[ref]: url "title"` | not drawn; may be anywhere, a quote or under a list included |
| `[text][nope]`, `[sic]`, `[^1]` | as written, brackets and all |
| `<a name="x">`, `<a id="x">` | not drawn; a `#x` target |
| `<h2 id="x">` and other tags | drawn as before; a `#x` target |

A dead fragment now flashes "No heading or anchor #x in …".

## Design

- **The block walk finds the definitions** (editor/markdownrefs.go). A
  separate search for `]:` would need its own opinion on fences, front
  matter and quotes. The walk runs twice instead, first with
  `mdRenderer.collect` set: no text parsed, no Chroma, rows thrown away.
  Skipped when no line holds `]:`. 18k lines with 2,000 definitions: 118ms
  against 106ms for a comparable inline-link document.
- **Definitions draw nothing**, as on GitHub; the destination is on every
  link that uses it. Hiding makes a false match costly, so `mdLinkDef` is
  strict (`[Note]: read this first` is prose). The destination may sit on
  the next line, and the title on the one after.
- **An unknown label is not retried** as a bare `[text]`: a broken link
  should look broken.
- **Anchors land on their block's first row**, not the exact wrapped row
  (`mdSpan.anchor` → `mdRenderer.pending` → next row emitted). A jump puts
  the row at the top, and a passage reads from its beginning. One that
  stands alone marks whatever is drawn next, or the last row at the end of
  the file.
- `r.inline` is now the renderer's one door to `parseInline`; only
  `mdVisibleLen` calls it directly, since it measures and must not collect
  anchors. The paragraph's "what interrupts me" list became
  `mdStartsBlock`, shared with `mdLinkDef`.

## Found on the way

`- [x](url)` and `- [x][ref]` were drawn as a ticked task box. `mdTaskBox`
now needs a space (or nothing) after the box
(`TestMDTaskBox_IsNotALink`).

Fuzzing looked hung (0 execs/sec for 27s). It was Go's input minimiser, not
the renderer: `-fuzzminimizetime 5x` ran 431k inputs in 25s, and a separate
timed search over 35k random documents found nothing slower than 85ms.

## Verification

- New tests: markdownrefs_test.go (links, text, where definitions count,
  the definition grammar, `FuzzRenderMarkdown`),
  `TestMDRowForAnchor_FindsHTMLAnchors`,
  `TestRenderMarkdown_AnchorTagsAreNotDrawn`,
  `TestMDLink_ReferenceToAnHTMLAnchor` (app: click, and Tab + Enter).
- Real binary (`run-ced`): the page, `Tab` onto a reference, following one
  to another file, and a jump to an `<a name>`.
- `-race`, all packages, `internal/app` in three parallel shards: 2,978
  passed, two skipped, none failed. Under 3 minutes.

README ("Links in the markdown preview") and CLAUDE.md updated.

## Next

Closed: N-157. Declined: None. Raised: N-161.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
