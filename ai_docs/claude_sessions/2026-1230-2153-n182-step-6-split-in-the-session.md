# The session remembers the split (N-182, step 6)

Session: `cecd01bb-5759-45be-8c7b-8f6f1d147036`

## Ask

"Continue with step 6": the split, its width and the second view's place were gone
after a restart.

## What changed

- A folder reopens with its split: both views where they were, the rule where it
  was dragged, the keyboard in the view that had it. The view beside is one of the
  tabs, or a second place in the active one.
- It is written at once when the split is opened, closed or divided differently (a
  drag when it ends), so a `kill -9` doesn't lose it. Going from one view to the
  other is written at quit only, like a tab switch.
- When the file of either view is gone, there is one view.
- `session.Entry.Split` holds it (`internal/session/session.go`); `sessionSplit` and
  `restoreSplit` in `internal/app/panes.go` write and read it; `folder.go` decides
  when.

## Decisions

- **A markdown page comes back as a page, but only in a split.** Previews were left
  out of the session because they are a glance. A page beside its source is something
  the user set up.
- **In a split, book mode doesn't turn the reader's page back into one.** Both views
  are as they were left already, and the page's file may be the source beside it.
- **`ced foo.go` opens the file in the view last worked in**, beside the other one.
  So does the ced that "Open in split" starts in cats.
- **A page's saved place is the text below a blank top row** (`Tab.MDTopLine`). It
  was the start of the paragraph above, which could be a whole paragraph back. A
  book's saved place and the start of a search on a page use the same function.

## Verification

- Suite with `-race`: 3,198 app tests pass and 2 skip, the other 35 packages pass.
  After that run one test changed; its package passed again with `-race`.
- `TestPanes_RandomSessions` now ends every session in a restart through a real
  `state.json`. 1,000 sessions pass on the final code.
- 37 mutants, each with one safeguard taken out: all caught in the end. Of the
  first set eight got through: seven were gaps in the tests, one was a guard that did
  nothing and is gone.
- `checks.sh` in real tmux has 138 checks, four of them new. The full run passed 135:
  two of the new checks had wrong patterns, and N-141's timing check ran while the
  Mac slept. All three pass now.
- The real binary on the Mac: a quit and a `kill -9`, with two places, two files, a
  dragged rule and a page beside its source.
- Not checked: cats.

## Useful later

- The window has no size while the session is restored, so nothing in `restoreSplit`
  may ask for a rectangle.
- "Open folder" to another folder and back is two restarts inside one tmux check
  (`AWAY` and `BACK` in `checks.sh`). On the Mac, a wrapper script that starts ced
  twice does it, since the capture tool makes a new config folder for each run.
- On battery the Mac goes to sleep under a long background run. Timed checks then
  stall or fail, and a scripted ced can miss its quit key. Run them under
  `caffeinate -i`.

## Next

Closed: None. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-182 (step 6 built; what is left of step 7 is next).
Full list: `ai_docs/todo/next-list.md`.
