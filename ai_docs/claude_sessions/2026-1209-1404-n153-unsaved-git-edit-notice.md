# N-153: say when the git panel's review is missing unsaved edits

Session: `b4330b11-9be9-495d-9c37-a4ba5fd3d6c8`

## Ask

Pick up next-list item **N-153**: leaving a git-panel diff edit with
auto-save OFF drops the edit from the review. Ending the edit flushes the
buffer only through `autoSaveDepartingTab` (gated on the toggle), then asks
git for its diff, which reads the disk. The hunks that come back lack what
was just typed although the tab is still dirty. Two options were offered:
keep ced's buffer-vs-HEAD listing while dirty, or flash that the review
shows the saved file.

## Design

Chose the second road, made durable: **say it, don't paper over it.**

- **Keyed on the outcome, not the toggle.** The departing flush is
  auto-save's, so it also skips what auto-save skips: read-only file,
  unencodable rune in a cp1252 file, deleted / rewritten on disk, a
  dialog on screen. The leave asks "is the tab still dirty?" after the
  flush attempt, which covers every one of those.
- **Flash at the moment, notice for the duration.**
  - `gitPanelLeaveEdit` flashes `<file> isn't saved (auto-save is off) —
    the review shows the copy on disk until it is` (the parenthetical only
    when the toggle is the reason). Only when the review coming back is for
    the edited file, and only when its tab is still open (a closed tab was
    saved or discarded, so disk is the truth).
  - The git panel header carries `● unsaved edits aren't in this diff`
    (short form `● unsaved`) in DiagWarning bold on SidebarBG, DERIVED per
    frame by `gitPanelReviewMissesEdits`. It holds no state, so it can't go stale.
    It clears the moment the tab is clean, and the save's status refresh
    re-asks the diff.
- **Notice gated on "nothing is about to write it".** Auto-save off, or a
  tab auto-save skips that can be told without the disk (`!autoSavable`:
  DiskGone; `Unencodable()`, memoised). With auto-save on, a dirty tab is
  seconds from saved and the review catches up itself. A notice blinking at
  every typing pause would be noise. Read-only is the one miss (needs a
  stat; draw never stats); the leave flash still covers that moment.
- **Header room (`gitPanelHeaderLabels`, pure):** title + long notice →
  long notice alone (it qualifies the diff, a file count doesn't) → title
  + short → short alone → title alone. Never over a control.
- **Why not option 1 (buffer-vs-HEAD listing while dirty):** a dirty file
  would read one way after an edit and another when merely selected. It
  would need a live re-diff outside any session, and it would drop the
  staged / unstaged split exactly when the user went back to review. The
  review stays git's, which is what a commit takes.
- **Found on the way:** selecting ANOTHER file mid-edit
  (`gitPanelSelect` moves the highlight first, then ends the session) set
  `revealLine` to the edited file's caret line, so the other file's review
  landed at an unrelated line. `revealLine` is now set only when the review
  is for the edited file, else zeroed.

## Changes

- `internal/app/diffeditgit.go`: header design note (N-153 bullet);
  `gitPanelLeaveEdit` tracks whether the tab is still open, sets
  `revealLine` / flashes only for the edited file; new
  `gitPanelUnsavedNotes` and `gitPanelReviewMissesEdits`.
- `internal/app/gitpanel.go`: `drawGitPanel` draws the notice in the
  title's run; new `gitPanelHeaderLabels`.
- `README.md`: the git-panel editing paragraph now says what happens with
  auto-save off (the header notice, save to catch up).
- Tests:
  - `diffeditgit_test.go`: `TestGitPanelLeaveEdit_UnsavedEditIsSaid`,
    `TestGitPanelLeaveEdit_SavedEditIsNotFlashed`,
    `TestGitPanelLeaveEdit_AnotherFileLandsAtItsTop`,
    `TestGitPanelReviewMissesEdits`.
  - `gitpanel_test.go`: `TestGitPanelHeaderLabels`,
    `TestDrawGitPanelHeader_ShowsUnsavedNotice`.

## Verification

- With the two source files reverted (stubs for the new names), four of
  the new tests FAIL: UnsavedEditIsSaid, AnotherFileLandsAtItsTop,
  ReviewMissesEdits, ShowsUnsavedNotice. All pass with the fix.
  SavedEditIsNotFlashed is a guard and passes both ways.
- `make test` (race): all packages ok; `gofmt -l` clean; `go vet` clean.
- Real binary (run-ced capture, scratch repo, one modified file):
  - Auto-save off: click `+BETA2` in the git diff, type `Z`, click the
    editor. Disk untouched; status bar `notes.txt isn't saved (auto-save
    is off) — the review shows the copy on disk until it is`; header
    `Git changes · 1 file  ● unsaved edits aren't in this diff`.
  - Then `Esc s`: `Saved notes.txt`, notice gone, review shows
    `+BETA2Z`.
  - Auto-save on: same flow saves on leave, no flash, no notice.

## Next

Closed: N-153. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
