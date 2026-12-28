# Bulk delete with nested ticks, and wide characters (N-170, N-174)

Session: `928a3c85-3dc8-4dd9-a1f9-4792a6d437fe`

## Ask

`/work-next-list`: do every item of the next list that needs no input from
the owner. This doc covers the first two.

## What changed

1. **N-170, delete** (`b96ecd6`). Ticking a folder and a file inside it, then
   deleting, removed the folder and then reported the file as failed.
   `doDeletePaths` now drops paths that lie inside another one
   (`outermostPaths`, which Move already used).
2. **N-174, wide characters** (`55bdde3`). `日本語 text` was drawn `日語text`:
   ced put rune *i* in column *i*, while CJK characters and most emoji take
   two cells, and tcell skips the cell after one.
   - New package `internal/cells`: width, cut, clip, wrap and draw by
     terminal cells.
   - Everything that draws text uses it: editor, preview, tables, diagrams,
     tree, tabs, status bar, lists, panels, tooltips, fields, dialogs.
   - CLAUDE.md has the rule ("Cells are not runes") and the new files.

## Decisions

- **Two ways to be right.** Labels and lists step by width. Surfaces the user
  drags over (preview, diffs, chat) hold their text *padded*, with a
  zero-width filler after each wide rune, so a column is still a rune index
  and find, selection and emphasis keep their arithmetic. Copies are stripped
  of it.
- **Popups over half a character.** tcell would drop that piece of the
  popup's border. One pass over the finished frame blanks such characters
  (`mendWideRunes`, 0.3 ms at 200×60), rather than a rule for each overlay.
- **Either half of a wide character is that character** for a click, in the
  editor and in an edited diff pane.
- **Combining marks keep their own cell**, as before (now N-176).

Two small bugs went with it: the ≡ rows that name a folder cut its path by
bytes and could break a character, and so did the unsaved-changes question.

## Verification

- `internal/cells` agrees with tcell for every code point from U+0020 to
  U+3FFFF.
- New tests on each surface, among them a whole window with a Japanese folder,
  file, text and dialog.
- Full suite with `-race`: 3,067 app tests and every other package, 0
  failures.
- Real binary (`run-ced`): source, preview with table and diagram, find, git
  panel (unified and split), git log, tree, tabs, a dialog.
- Not checked: a real terminal's font, and Linux (a CI run was started right
  after the push).

## Useful later

- The app suite takes about two minutes as eight shards of one test binary
  beside the other packages. As a single process it ran past ten.
- Its time goes into file-system calls (7% CPU), so shards help far more than
  a faster CPU would.

## Next

Closed: N-170, N-174. Declined: None. Raised: N-175, N-176.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
