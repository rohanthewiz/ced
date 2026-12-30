# The star that began a resize, and line numbers lost on a conflict's wash

Session: `ced6423b-44c4-42cf-80ee-f6dae3d9463b` (fourth and last part; before it
`2026-1229-1750-n013-n188-rust-zig-inlay-range`)

## Ask

`/work-next-list`, continued: the "by eye" and "by hand" items that a scratch
cats and tmux in Docker can answer.

## What changed

**N-189, the star didn't answer** (`app.go`). A click on the tree's `⭑` opens
Recent folders, except when the project's name fills the panel: the star is
then in the last column, which is half of the splitter's grab zone, and the
press began a resize. Auto-fit makes the panel as wide as its longest row, so a
long project name was enough. The router asks the star first now.

**N-190, line numbers on a wash** (`editor/decoration.go`). `Muted` was chosen
against the page. On a conflict's washed rows 1.15:1 was left on cool-blue and
1.25:1 on Tokyo Night. `washedNumberInk` lifts it to what the page gives.

**checks.sh**: checks for the star and the diagnostic tooltip, and a summary
that no longer says "0 passed" when only one check ran.

## Verification

- Both fixes have a test that fails without them. The star's goes through the
  router; the older one called `sidebarPress` itself, which is how it missed.
- Whole suite with `-race` before each commit.
- cats, a scratch instance with headless Chrome: real clicks and keys, and
  screenshots on six dark and both light themes.
- tmux: the five checks that were touched or sit beside them.

## Useful later

- Two copies of the browser driver at once both take the newest pane as theirs
  and type into each other's shell. One process, several pages.
- A headless browser shows that a page hands a ⌘ chord on. It can't show that
  Chrome's menu or the Mac app lets the page have it.
- A pattern in a check must match only what it is about: the first try at the
  tooltip also matched the caret-line note and passed while pointing beside it.

## Next

Closed: N-070, N-104, N-105, N-106, N-189, N-190. Declined: None.
Raised: N-189, N-190. Deferred: None. Promoted: None. Moved: None.
Updated: N-010, N-026, N-047, N-066, N-088, N-100.
Full list: `ai_docs/todo/next-list.md`.
