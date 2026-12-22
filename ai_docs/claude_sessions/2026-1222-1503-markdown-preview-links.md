# Links in the markdown preview are clickable

Session: `7aa20805-edc3-4797-a8c4-5cf131135737`

## Ask

"In file preview mode for markdown files, make markdown links clickable.
Use @../grsh/docs/book/README.md as an example."

The preview already drew links underlined, but `parseInline` threw the
destination away, so there was nothing to follow.

## What a click does

| Link | Outcome |
|---|---|
| `other.md`, `other.md#section` | opens as a PREVIEW, at the heading |
| `#section` | scrolls this preview; `#` / `#top` = the start |
| `main.go#L42` | opens source, caret on the line |
| `docs/` | reveals the folder in the tree (`RevealPath`) |
| `http(s):`, `mailto:` | browser; copied when the host has no desktop |
| any other scheme | refused with a flash |
| missing file | refused with a flash, never created |

Relative paths start from the document's folder. A leading `/` is the top
of the document's repository, then the filesystem root.

## Design

- **The destination rides on the cells** (editor/markdownlinks.go):
  `mdSpan.link` → `mdCell.link` → `MDRow.Links`, collected in `emit`.
  Wrapping, table alignment and quote bars move whole cells, so none of
  them had to learn about links. In a nested link the outer one wins.
- **Anchors are stamped by the renderer** (`MDRow.Anchor`, GitHub slugs,
  repeats numbered over the finished rows), so a `# ` inside a fence is
  never a target.
- **The release follows, not the press** (app/mdlinks.go): the press also
  arms the drag-select, so a drag from a link still selects its text.
- **A second click right after a follow is swallowed.** Otherwise a
  double-click opens the browser twice or clicks something on the new
  page. The cost: double-click-to-edit works beside a link, not on it.
- **Go back restores the reading position**: `navLoc` gained `mdView` /
  `mdScroll`. In-page jumps record themselves, since `openFile` only
  records changes of file. A preview closed since then reopens as one.
- **Scheme allowlist**: `open` launches whatever app claims a scheme, so a
  document must not reach it with `file:` or app links.
- **Hover label** through `buttonTips` (`mdLinkTips`), as the rendered
  text hides where a link goes.

Also fixed: `blameColumnPress` had no preview check, so with blame on its
undrawn column could swallow clicks over rendered text.

README (new section "Links in the markdown preview") and CLAUDE.md updated.

## Verification

- New tests: `markdownlinks_test.go`, `mdlinks_test.go`.
- Real binary (`run-ced`, on a copy of the grsh docs so no `.ced/` lands
  in that repo): chapter link, `../LANGUAGE.md`, Go back, hover label.
- `-race`, every package but `internal/app`: pass. `internal/app` in four
  parallel shards: 2,972 of 2,974 passed. The two failures are 3s
  timeouts in git tests that don't use this code, at load average ~250.
  Rerun alone 8 times each, one passed throughout and
  `TestCommitReceipt_EndToEnd` failed once more. Load is the likely cause
  but was not proven; see N-158.

A test trap worth remembering: `newTestApp` pins the host and clipboard
seams, so a test's own `withHost` / `recordHostRun` / `recordCopies` must
come AFTER it. Set earlier they are silently replaced, and a "nothing ran"
assertion passes without checking anything.

## Next

Closed: None. Declined: None. Raised: N-156, N-157, N-158, N-159.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
