# The pointer works in both editor panes (N-182, step 5)

Session: `3b02ef29-4442-4798-9761-60a57a5b9a3a`

## Ask

"Continue with step 5": what draws over the editor answered only in the pane being
worked in, so the other one had to be clicked into first.

## What changed

- **Hovering**: problem messages, the language server's hover, the change bars'
  popup (with the wheel inside it), and the labels of preview links and of a book's
  footer answer in either pane. None of it moves the keyboard.
- **Clicking**: a click in the change popup opens that change in its own pane. A
  click on a line past an open Find-all list, or past its live prompt, goes to that
  line in the pane clicked. Conflict buttons, links and blame entries already took
  one click; tests hold that now.
- **`▴` / `▾`** stand in both panes. A click on one only scrolls its pane, like the
  wheel, and leaves the keyboard. At the left pane's edge it used to start a drag of
  the rule.
- **Blame** is asked for both files on the screen. So are inlay hints, ced's own
  JSON / CSV check and the spelling word list, which had the same gap: a file
  changed from outside while it stood beside lost its marks.

Two questions replace "the active tab, in the editor's rectangle"
(`internal/app/panes.go`): `viewAt(x, y)`, the view drawn at a cell, and `eachPane`,
for what stands in every pane.

## Decisions

- **The pane beside promises no keys.** Its markers don't take the "your cursor is
  that way" colour, a link picked with Tab isn't drawn as picked there, and link
  labels leave out the key line.
- **Past the Find-all list** the pane left keeps the hit it was showing, as after
  any click outside the list. **Past the live prompt** it goes back to where it was,
  that prompt's cancel. A press on a page or an image in the pane beside goes there
  too, and never opens a project list's highlighted row.
- **Plugins' edit event stays with the active file.** It runs shell commands for what
  the user typed, so it was not widened to the file beside.
- `requestFileBlame` notes what it asked, so opening a file with blame on runs
  `git blame` once. It ran twice before.

## Verification

- Suite with `-race`: 3,191 app tests pass and 2 skip, the other 35 packages pass.
  After that run only two comments changed.
- `TestPanes_RandomSessions`: 1,002 sessions pass. It now also rests the pointer in
  either pane, and what opens has to be about the line whose number is on that row of
  the screen; it clicks markers and past the list as well.
- 29 mutants, each with one safeguard taken out: all caught in the end. Two survived
  at first. One was a line that did nothing, now gone; the other got a test.
- `checks.sh` in real tmux has 134 checks, six of them new. The full run passed 133;
  the last one failed on its own pattern and passed once that was fixed.
- The real binary: hovering a change bar, a problem and a link beside, a click in the
  popup, on `▾` and past the list, blame in both panes.
- Not checked: two panes in cats. Language-server hover and conflict buttons in the
  pane beside are tested only on the simulated screen.

## Useful later

- With one file in both panes the file's `*Tab` stands for the view being worked in.
  Inside `withOtherPane` it stands for the other one, so a pointer taken in there and
  used after it means the wrong view. `viewAt` takes `split.view` from outside.
- An in-file list gives back its find tint BEFORE the panes change over, for the same
  reason.
- `go test -race -c` once, then six shards of the binary at a time beside the other
  packages, is about the fastest full run here.
- 35 columns are too few for the blame column, so a check of it in a 100-column
  window hides the tree first.

## Next

Closed: None. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-182 (step 5 built; step 6, the session, is next).
Full list: `ai_docs/todo/next-list.md`.
