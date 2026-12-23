# Links in the markdown preview, from the keyboard

Session: `f2d14ab6-626a-40dc-bae4-bc128b7ba71d`

## Ask

N-156: links in a markdown preview were click-only. The item offered two
ways in: `Tab` / `Shift-Tab` with `Enter`, or a ≡ Nav "Follow link…"
picker. Built the first: it works on the page being read and needs no new
menu row.

## What the keys do

| Key | Outcome |
|---|---|
| `Tab` / `Shift-Tab` | picks the next / previous link, starting from what is on screen; scrolls when the next one isn't; wraps at the document's ends |
| `Enter` | follows the picked link if any of it is on screen, else leaves the preview as before |
| `Esc` | drops the pick (side effect; `Esc v`, `Esc o` still run) |
| click in the preview | drops the pick |

The pick is drawn reversed. The status bar reads
`Link 2/5  ·  enter: Open book/02.md  ·  esc clears`. A link's hover label
gained the line "Tab, then Enter".

## Design

- **The unit is a whole link** (`MDLinkStop`, editor/markdownlinks.go): a
  wrapped link is one stop. Only `emitWrapped` knows a wrap fell inside a
  link, so it marks the later rows (`MDLink.Cont`); the block quote, which
  re-emits its rows, copies the mark. Guessing from columns would merge
  two list items that link to the same place.
- **The pick lives on the Tab** (`mdPick`, beside `MDScroll`), stamped with
  EditRev + layout width, and survives a follow. Go back finds it, so
  `Tab`, `Enter`, `Esc o`, `Tab` reads down a table of contents.
- **It counts only while on screen** (`MDPickedLink`). What is highlighted
  is what `Enter` follows. `Esc` uses the same test: `Esc o` starts with
  Esc, and after an in-page jump it must not drop the pick it returns to.
- **The status line is derived, not flashed** (`mdLinkStatus`). First built
  as a flash, which ran on for 3s after the pick was gone, promising an
  `Enter` that by then left the preview. `Tab` clears a live flash, which
  would otherwise cover the line.
- **Reverse video** for the paint: link ink already clears the reading
  contrast on the page, so the swap does too on any theme.

README ("Links in the markdown preview", the `Preview markdown` row) and
CLAUDE.md updated.

## Verification

- New tests: `TestMDLinkStops_OneStopPerLink`, `TestMDPickLink_*`,
  `TestMDPickedLink_DiesWithItsLayout` (editor), `TestMDLinkKeys_*` (app).
- Real binary (`run-ced`): pick, wrapped link reversed on both rows, a link
  in a quote, follow, `Esc o` then `Tab`, `Shift-Tab`. Not run in tmux or
  cats: N-160.
- `-race`, all packages, `internal/app` in four parallel shards: 2,979 of
  2,979 ran, no failures, two skips in dock-layout tests whose code is
  untouched. About 6 minutes, with the load average reaching 76. The two
  git tests of N-158 passed in this run, which is one pass, not the quiet
  `-count=10` that item asks for.

## Next

Closed: N-156. Declined: None. Raised: N-160.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
