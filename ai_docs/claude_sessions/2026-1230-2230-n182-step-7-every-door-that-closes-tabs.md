# Every door that closes tabs (N-182, step 7)

Session: `d70a9354-5bbf-4283-9b98-fc4e3d6d96b8`

## Ask

"Continue with step 7": what was left of it was to look at every door that closes
tabs, with two views open.

## What was found

Eleven doors close tabs. Nine left both views right already, since they all end in `closeTab`:
the ×, *Close tab*, *Save & close*, a group, the three deletes, the Trash and cats'
"Move to split". Fixed:

- **Close other tabs** on the file in the other view showed it in both views as soon
  as another tab had unsaved text. It goes to the file's own view first now
  (`closeOtherTabs`).
- **Close book** closed the page's source too when that stood beside it
  (`bookPutAwayTab`).
- **A save stopped because the file changed on disk** asks in the view the file is
  in. It used to replace the file being worked on (`goToTab` in `panes.go`).

With or without a split:

- **"Keep mine" could save another file** (N-199). The save it finishes was kept as a
  place in the tab bar, and tabs move.
- **Save in the dialog of the ×**, then "Keep mine", saved the file and left it open.
- **Save & close tab** had a shorter save of its own (N-200): no Go formatting, no
  reload of a theme or word list, no plugin hooks.

## Decisions

- `saveTab(tab, again)` takes the whole gesture, by tab. `saveThenClose` is the one
  way to save and close, for the menu row and the dialog.
- `goToTab` is for a question about a file, which has to be in sight. A click on a tab
  still shows the file in the view being worked in.
- When the file in the other view closes after such a question, its view goes on with
  the next tab, because the user is in it by then. Without the question the split
  would have ended.
- *Close book* still closes the page being read when another file is beside it, as it
  does without a split.

## Verification

- Suite with `-race` on the final code: all 36 packages pass.
- `TestPanes_EveryDoorClosesAlike` puts eight doors through the same five situations.
  `TestPanes_RandomSessions` closes several files at once too and checks what should
  be left. 1,000 sessions passed; only tests and comments changed after that.
- 18 mutants. One got through because of a gap in the tests, which has a test now. One
  is the same program in other words. The rest were caught.
- `checks.sh` in real tmux: 141 of 141, three new. Two of the three fail on the code
  from before; the third (one question for a file in both views) was right already.
- The real binary on the Mac, old and new beside each other: "Keep mine" from the
  dialog of the ×, and *Save & close* on an unformatted Go file.
- Not checked: cats. The wrong-file save was only seen in tests.

## Useful later

- To run new tmux checks against the code from before: `git archive HEAD | tar -x -C
  <dir>`, copy `checks.sh` over, and run it from there. No stash, no worktree.
- `go test -overlay` runs a mutant, or a test file with another seed count, without
  touching the checkout.
- `closeSomehow` in `panes_test.go` is where a new door that closes several files
  belongs, `paneDoors` one that closes a single file.

## Next

Closed: N-199, N-200. Declined: None. Raised: N-199, N-200 (both closed here).
Deferred: None. Promoted: None. Moved: N-182 → Validate.
Updated: N-182 (all seven steps built; left is to use it in cats).
Full list: `ai_docs/todo/next-list.md`.
