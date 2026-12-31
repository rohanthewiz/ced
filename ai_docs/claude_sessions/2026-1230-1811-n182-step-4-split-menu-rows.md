# The menu rows for two editor views (N-182, step 4)

Session: `a02cd259-b5e4-4f1c-9a69-cb799b16fccd`

## Ask

"Move on to step 4, the menu rows": the plan's verbs for the two panes that
step 3 built and nothing could open.

## What changed

| Where | With one view | With two |
| --- | --- | --- |
| ≡ View, palette | *Split editor right*, *Focus other view*, *Close split*, always live | the same |
| Right-click in the text or a preview | *Split editor right* | *Focus other view*, *Close split* |
| Right-click on a tab | *Split editor right* | *Show in other view*, *Close split* |

- The code is at the end of `internal/app/panes.go`. The ≡ rows are a run of their
  own below *Focus mode*. The README has a section, "Two views side by side".
- Going to a pane now takes the keyboard from the terminal, the chat, the tree, the
  git log's filter, a pinned list's box and a git review, and ends an edit inside a
  diff (`leavePane`). A press did that already; a row didn't.
- Splitting a markdown preview: the page stays, and its source opens beside it at
  the passage being read (`Tab.mdTopLine`, used by `NewView`).

## Decisions

- **The ≡ rows never dim**; with nothing to do they say why. The right-click menus
  show only the rows that can act, being long already.
- **On a tab the rows are about the file clicked**, which is how a file is put beside
  the one being read. With two views the row is *Show in other view*, not the plan's
  *Focus other view*, which says nothing about a tab.
- **Close split keeps the view being worked in.** From a right-click that is the one
  clicked, as the click goes there first.
- **A page never leaves its pane** when its file is taken to the other one by its tab.
  Before, it turned into its source there and the page moved over (`settleSplit`).

## Verification

- Suite with `-race`: 3,172 app tests pass and 2 skip, the other 35 packages pass.
- `TestPanes_RandomSessions`, now with a markdown page among its files: 1,000
  sessions pass. The first run failed on a rule of the test: a letter typed on a
  blank line joins two paragraphs, and the page beside scrolls to keep its place.
- `TestMDPlaces_RandomEdits` with 5,000 seeds passes.
- 24 mutants, each with one safeguard taken out: all caught, five of them only after
  tests were added for them.
- All 128 checks in `checks.sh`, in real tmux; 8 are new and are the first look at two
  panes there. One old check clicks *Git…* one row higher now.
- The real binary: the split, the tab's row, both right-click menus, a page beside its
  source.
- Not checked: two views in cats.

## Useful later

- `go test … | tail` exits 0 when the tests fail. Read the output, or keep the exit
  code, before calling a run a pass.
- The race suite runs in about a third of the time as three shards of one compiled
  test binary (`go test -race -c`, then `-test.run` on every third name), run from
  `internal/app`.
- Mutants run well as `go test -overlay` files, four at a time, with the working tree
  untouched.
- In a right-click menu the arrows skip dimmed rows, so `{down x4}` in a script
  counts live ones only.

## Next

Closed: None. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-182 (step 4 built; step 5, what draws over the editor, is next).
Full list: `ai_docs/todo/next-list.md`.
