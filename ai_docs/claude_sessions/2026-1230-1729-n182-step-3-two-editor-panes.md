# Two editor panes on one tab strip (N-182, step 3)

Session: `fa4cce5d-e5db-468b-8890-46f0c5596d93` (third part; before it
`2026-1230-1645-n078-n195-n196-ssh-checks-lost-esc` and
`2026-1230-1650-n173-n197-n198-moves-to-other-disks`)

## Ask

"Go with the plan's answers for N-182 and build step 3." That settles the plan's
four questions: one tab strip over both panes, side by side only, the name "Split
editor right", no key.

## What changed

The app can show two panes, on two files or on two places in one
(`internal/app/panes.go`). **Nothing the user can press opens the second one yet**:
that is step 4. `splitEditor`, `focusOtherPane` and `closeSplit` are there for it.

- A press goes to the pane under it before anything else is asked. The wheel turns
  that pane and leaves the keyboard where it is.
- The rule between the panes drags. Each keeps 24 columns; without the room only
  the active one is shown, and the other is back when there is.
- Only the active pane has a cursor, a washed caret line and what lights up
  because of the caret (`Tab.RenderIdle`). On the strip both files stand on the
  page's ground, the active one in bold.
- Closing a file closes it in both panes, which is most of step 7.
- An open find bar goes along to the pane the user goes to.

## Decisions

- **A file's `*Tab` never changes.** Tab groups, disk conflicts, lists and the book
  hold on to that pointer. Going from one view of a file to the other exchanges
  what the two hold (`Tab.SwapViews`), so the pointer in `a.tabs` is always the
  view being worked in.
- **No second code path for the other pane.** It is drawn and scrolled by being the
  active one for the length of a call (`withOtherPane`).
- **The active pane never takes the file beside it** when its own is closed; it goes
  on with the next tab. With no other file left the split ends.
- **Going to the other pane is not a step in the navigation history.** Go back would
  open that pane's file in this one.
- **A file taken back to a pane opens where the other pane is**, not where it was
  left there.

## Verification

- Suite with `-race`: 3,165 app tests pass and 2 skip, the other 35 packages pass.
- `TestPanes_RandomSessions`: 1,000 random sessions of opening, switching, closing,
  splitting, clicking and typing, checked after each step.
- 19 mutants, each with one safeguard taken out: all caught. Two survived at first
  and got a test each.
- All 120 checks in `checks.sh`, in real tmux.
- The real binary, built with three test keys: one file twice, two files, a page
  beside its source on a light theme, the seam dragged.
- Not checked: two panes in tmux or cats.

## Useful later

- `go build -overlay` with a changed `leader.go` gives a throwaway ced with extra
  keys, for a feature that has no door yet.
- `waitForEvent` blocks for good when no event comes, so a test that should fail
  hangs. Ask first whether the work was started.
- Hover labels, `▴`/`▾`, the change popup and conflict buttons are silent in the
  pane beside until it is clicked. That is step 5, with blame and a click on code
  beside an open Find-all list.

## Next

Closed: None. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-182 (questions answered, step 3 built; step 4, the menu rows, is next).
Full list: `ai_docs/todo/next-list.md`.
