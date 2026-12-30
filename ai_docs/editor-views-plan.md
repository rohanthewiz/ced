# Two editor views in one ced: the plan (N-182)

Written 2026-12-29. Step 1 was built on 2026-12-30. The questions at the end are
the user's; steps 1 and 2 don't depend on the answers.

## What is wanted

Two editors side by side on ONE tab list: another file beside this one, or
two places in the same file. Today "Open in split" starts a second ced in a
cats pane. The two have separate undo, don't see each other's unsaved text,
and outside cats there is no split at all.

## What stands in the way

| Assumption | Where (2026-12-29, tests not counted) |
| --- | --- |
| there is one active tab | `activeTabPtr()`: 250 uses in 93 files |
| there is one editor rect | `editorRect()`: 59 uses in 28 files |
| a file has one caret, scroll and selection | fields of `editor.Tab`, beside its text |
| a file is open once | `openFile` switches to the tab that has the path |

The first two look worse than they are. Nearly every use means "the editor
the user is working in", and that stays true with two: both answer for the
FOCUSED view, and only drawing and hit-testing need to know there is another.

The third is the real work.

## The central choice: `Tab` becomes a view, with the document embedded

```go
type Doc struct { Path; Buffer; EditRev; Dirty; undo…; disk stamp…; Classes…; bookmarks… }

type Tab struct {
	*Doc                    // shared by every view of the file
	Cursor, Anchor; Carets; ScrollX, ScrollY; find…; preview…; wrap…
}
```

Go promotes the fields of an embedded pointer, so `tab.Buffer`, `tab.Dirty`
and `t.EditRev++` go on compiling and mean the shared thing. Only the struct
literals change: 2 in the code, about 100 in tests, which can go through a
helper.

The other way round (`Tab` keeps everything and gets a list of extra views)
was considered and dropped: every method on `Tab` reads `t.Cursor`, so each
would need to be told which view it is for.

| Goes to `Doc` | Stays on `Tab` (per view) |
| --- | --- |
| Path, Buffer, EditRev, Dirty, savedLines | Cursor, Anchor, Carets, cursorMoved, jumpReveal |
| undo and redo stacks, undoBase | ScrollX, ScrollY, lastViewH, lastContentW, annCols |
| disk stamp, line ending, BOM, encoding | softWrap, wrapW |
| Classes, classLines, lex state | mdView, MDScroll, folds, rows (cached by width) |
| bookmarks, conflict scan, line notes | find query, matches, index |
| Image, IndentUnit | caretNote, Ghost, lensHits (stamped by Render) |

## The one new mechanism: the other view's positions

An edit in one view moves lines under the other. The house rule is that
positions are re-derived from content, never shifted by per-edit hooks
(bookmarks do this, `remapBookmarks`), and it fits here:

- each view remembers the `EditRev` and the lines it last drew with;
- when the revision has moved and the view is not the one that made the edit,
  `lineHunks` (undo's differ) maps its caret, anchor and top line across;
- a caret inside a changed line keeps its column, clamped.

`undoStep` stores a caret at both ends. Undo puts it in the focused view; the
other one is mapped like after any edit. That is one shared history, so an
undo in one view can take back what was typed in the other.

## Steps, each one shippable

1. **`Doc` out of `Tab`.** (Built: `internal/editor/document.go`.) No visible change. The proof is the existing suite
   plus the undo and round-trip fuzzers. The riskiest step to review and the
   safest to run.
2. **A second view of a document**, in `internal/editor` only: `NewView(doc)`,
   the mapping above, and a random-edit test that keeps two views in step.
3. **Panes in the app.** One or two; `activeTabPtr` and `editorRect` answer
   for the focused one. A press focuses the pane under it BEFORE the press is
   routed, so everything after works as now. The seam is a splitter like the
   docks'. Drawing loops over the panes; only the focused one shows a cursor.
4. **The verbs.** ≡ View "Split editor right", "Focus other view", "Close
   split", with twins on the tab's and the editor's right-click menus.
5. **What draws over the editor**: overflow markers, hover and diagnostic
   tips, the change popup, conflict buttons. Each asks `editorRect` for the
   place of something the pointer may be over in the OTHER pane.
6. **The session** remembers the split, its width and the second view's place.
7. **`Close tab`** closes a file in both views; a file open in two views asks
   about unsaved text once.

## Left out of the first version

More than two panes, a split inside a split, dragging a tab into a pane.
Focus mode keeps the split (it is text).

## Questions for the user

1. **One tab strip or two?** Plan: ONE, over both panes; clicking a tab shows
   it in the focused pane. Two strips (as in VS Code) make "which tabs belong
   to which pane" a second thing to manage, and take twice the clicks to tidy.
2. **Side by side only, or also one above the other?** Plan: side by side
   first. The second needs its own seam and minimum height, not new ideas.
3. **What should "Open in split →" do inside cats** once this exists? Plan:
   leave it (a second process has its own terminal, chat and panels) and give
   the new verb another name, "Split editor right".
4. **A key?** The leader table has no letter left that says "split", and
   `Ctrl+` is out. Plan: ≡ rows and the palette only, plus a click to focus.
