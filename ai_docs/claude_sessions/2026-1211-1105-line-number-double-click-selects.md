# Line-number double-click selects the line (bookmarks move to the right-click)

Session: `76bfdb7c-5ec3-44c6-a8b9-d3610da1e610`

## Ask

"Double clicking on a line number should toggle selection of that line.
Other features of the line like bookmark should be under the context menu."

Before this session, a double-click on a line number toggled the line's
BOOKMARK (`bookmarkGutterPress`, bookmarks.go). The editor's right-click menu
already had *Add / Remove bookmark*, *Label bookmark…* and *Copy reference*,
and a right-click on a line number already opens that menu aimed at the
clicked line (`HitTest` answers col 0 for gutter cells).

## Design

- **Toggle means "undo my own selection".** A double-click selects line L
  exactly. A double-click on L while the selection IS exactly line L clears
  it. Anywhere else (another line, or a wider selection covering L), it
  selects just L. ced has one contiguous selection, so there is no
  set-of-lines toggle to build.
- **Shape: the line plus its break, BACKWARDS.** `Tab.SelectLine(L)` sets the
  caret to `(L,0)` and the anchor to `(L+1,0)`. The last line runs to its
  text end, and an empty last line is refused. VS Code and IntelliJ select
  forwards, with the caret at the next line's start. That breaks the second
  half of the ask: a right-click inside a selection KEEPS it (contextmenu.go),
  and every caret-line verb (bookmark, label, copy reference, ≡ Nav Toggle
  bookmark) would then aim at L+1. Backwards keeps the caret on the selected
  line. Copy, Cut and typing see the same text either way. The line-range
  verbs (toggle comment, send to agent, chat context) already drop a
  selection end at col 0 of a later line.
  Cost: Shift+Down from a line selection collapses it rather than extending
  it. Shift+Up extends by lines.
- **The toggle state is read at press 1.** Press 1 is handed on to
  editorPress, which moves the caret and collapses the selection, so by press
  2 the answer is gone. `lineNumClickRecord` stamps
  `(cell, line, wasSelected)` at press 1. Press 2 uses `wasSelected` only if
  it hits the same line (a scroll between presses doesn't count).
  On a diagnosed line, press 1 is claimed by `diagGutterPress`, which does
  NOT move the caret. So the clear path calls `MoveCursorTo((L,0))`
  explicitly rather than trusting press 1 to have collapsed the selection.
- **Press 2 zeroes `lastClick`.** Without that, a quick third press would be
  read by editorPress as a word-select double-click of the line's first word.
- **`lineSelectDragMode` ("linesel").** handleMouse treats ANY left-button
  event while `dragMode == ""` as a new press. A held wiggle across a cell
  after press 2 would land as a press that moves the caret and drops the new
  selection. Press 2 sets the mode, an explicit branch swallows held motion,
  and release resets it. The branch is needed: an unknown mode falls through
  to the release code, which would clear it on the first motion. Drag-to-
  extend by whole lines was not built; the user didn't ask.
- **Ordering unchanged:** still ahead of `diagGutterPress` (the number cells
  are inside its gutter band), after `blameColumnPress`.

## Changes

- `internal/editor/tab.go`: `lineSelection` (shape), `SelectLine`,
  `LineSelected` (either direction counts, exact span only). Tests in
  `tab_test.go`.
- `internal/app/lineselect.go` (new) + `lineselect_test.go`:
  `lineNumberPress`, `toggleLineSelection`, `lineNumClickRecord`,
  `lineSelectDragMode`. The header has the press-1/press-2 diagram.
- `internal/app/app.go`: `bookmarkClick` field → `lineNumClick`. The router
  calls `lineNumberPress` and sets the drag mode, plus the swallow branch.
  The ≡ Nav bookmark comment was updated.
- `internal/app/bookmarks.go`: removed `bookmarkGutterPress` and the now-
  unused `time` import. The header's "Doors" text was rewritten.
  `bookmarksEmptyHint` → "…or right-click a line → Add bookmark".
- `internal/app/bookmarks_test.go`: the old double-click-bookmarks test was
  replaced by `TestLineNumberDoubleClick_NoLongerBookmarks` and
  `TestEditorContext_BookmarkRowAimsAtTheSelectedLine`. The second pins the
  reason for the backwards shape.
- `README.md`: feature bullets (mouse, bookmarks), the Bookmarks section, and
  a paragraph under the editor right-click table. No pinned table rows
  changed.
- `CLAUDE.md`: Bookmarks doors bullet, a new Editor-core rule for the
  gesture, and an architecture-map line.

## Verification

- `make test` (race) green, README pins included.
- Real binary via `run-ced` (capture driver, scratch project; numbers in
  screen cells):
  - Double-click line 6's number, type `X` → line 6 and its break were
    replaced (`X   fmt.Println("world")`).
  - Two double-clicks, then `X` → `X` inserted at line 6's start (toggled
    off).
  - Double-click, then right-click the same number → menu shows *Add
    bookmark* and *Copy reference*. Clicking *Add bookmark* → `⚑` on line 6,
    not 7.

## Notes

- `gofmt -l` flags `internal/app/app.go`: the `mdSel` field alignment from
  `ab7d835` (markdown drag-select). It was there before this session and was
  left untouched.

## Next

Closed: None. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
