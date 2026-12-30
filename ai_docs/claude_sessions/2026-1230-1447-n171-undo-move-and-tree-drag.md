# Undo a move, and drag a row in the file tree (N-171)

Session: `a9fb0c1c-50b5-4726-9ce9-2ffffe94eba1`

## Ask

The next list item, N-171: a move can't be undone or dragged. It named the two
shapes to build: one slot for the undo, and a guard against accidental drops
over a slow SSH link.

## What changed

1. **Undo move** (`app/moveundo.go`): the last move goes back, however it was
   made. ≡ File "Undo move of …", or `Esc u` / `⌘Z` in the tree. Open tabs
   follow, and it crosses disks, because it is the move's own engine
   (`moveItems`, split out of `runMove`) with the pairs turned round.
2. **Drag** (`app/treedrag.go`, `filetree/drop.go`): a tree row, or all the
   ticked ones, onto a folder. The whole target folder lights up, the status bar
   names it, and the first and last rows scroll the list.
3. **Bug fixed: held motion in the tree was read as new clicks.** A press there
   claimed no gesture, so moving the mouse with the button down clicked every row
   it crossed, opening files and folding folders. Every press in the tree now
   owns the button until the release.
4. **A click in the tree acts on the release**, not the press: the press can't
   know yet whether it starts a drag.
5. A move's receipt names a folder in the project as the tree does (`docs/`), not
   by its absolute path.

## Decisions

- **Every drop asks, on No.** Over a slow link the row last seen lit need not be
  the one under the pointer when the button came up. A name already taken has a
  question of its own, which stands in for the drop's.
- **Plain undo means the move only while the tree has the keyboard and no text
  was edited since.** Clicking a folder focuses the tree, and undoing one's typing
  must not reverse an old move.
- **An undo never overwrites and never keeps both.** Coming back under another
  name is not an undo. What couldn't go back stays in the slot for another try.
- **One slot, no redo.** The slot follows later renames of either end.
- **Dropping on a file means the folder around it**, which is why the whole
  folder is lit and not the row under the pointer.
- Not built: opening a collapsed folder by hovering over it. Dropping on it works.

## Verification

- Full suite with `-race` on the final code: 3,134 app tests listed, no failures,
  and every other package. After it only docs and the list changed; the suite was
  run once more without `-race`.
- Six mutants, each with one safeguard taken out, are all caught. Two survived at
  first, because the tests didn't check that no question had opened.
- Real binary: the lit folder in a dark and a light theme, the question, Yes,
  `Esc u`, the ≡ row through the palette, Esc during a drag, a plain click.
- tmux in the Linux container: drag, drop, Yes, receipt.
- Not checked: a real slow link, a trackpad, `⌘Z` in a host that sends it.

## Useful later

- The receipt's "esc u takes it back" was cut off by the absolute path before it.
  Only the real binary showed it.
- What a pointer is over must be asked AFTER the tree is drawn: `HitTest` reads the
  rows of the last frame, so a wheel or edge scroll lit the folder of a frame ago.
- `WordHL` behind whole sidebar rows is only 1.20:1 on solarized-light. It has a
  floor of 1.35 there (`dropWash`); the other eight themes are untouched.
- `go test -c`, then four processes over disjoint `-test.run` lists with the other
  packages beside them, is still the quick way to run everything.

## Next

Closed: None. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: N-171 → Validate.
Updated: N-171 (built; a slow link, a trackpad and `⌘Z` are left to see by hand).
Full list: `ai_docs/todo/next-list.md`.
