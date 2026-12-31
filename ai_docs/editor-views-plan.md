# Two editor views in one ced: the plan (N-182)

Written 2026-12-29. All seven steps were built on 2026-12-30: two views can be
opened, gone between and closed from the menus, the pointer works in both, they
are there again after a restart, and every way of closing files leaves the right
thing on the screen. It has been checked in tmux and on the Mac, not in cats.
The questions at the end are answered (2026-12-30): as planned.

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
(bookmarks do this, `remapBookmarks`), and it fits here. As built
(`internal/editor/views.go`):

- the document keeps the lines its views' positions are right for
  (`viewLines`), one copy for all of them, and only while there are two;
- `textChanged`, which every mutator ends in, compares them with the buffer
  (`lineHunks`, undo's differ) and moves the other views' carets, selections,
  top line and find tints across. The plan was to do this at the next draw. A
  view would then be wrong until it is drawn, and a key that reached it first
  would edit the wrong place;
- a caret in a changed line stays with the text in front of it or behind it,
  whichever the edit left alone.

`undoStep` stores a caret at both ends. Undo puts it in the view it was asked
of; the other one follows like after any edit. That is one shared history, so an
undo in one view can take back what was typed in the other. Typing in the second
view starts a step of its own.

A markdown PREVIEW beside its source keeps its place too (built 2026-12-30,
`internal/editor/markdownplace.go`): the text at the top stays at the top, the
blocks the reader opened stay open, and the current find hit stays the current
one. That also holds with one view, when the file is rewritten on disk or the
pane is resized.

## Steps, each one shippable

1. **`Doc` out of `Tab`.** (Built: `internal/editor/document.go`.) No visible change. The proof is the existing suite
   plus the undo and round-trip fuzzers. The riskiest step to review and the
   safest to run.
2. **A second view of a document**, in `internal/editor` only. (Built:
   `Tab.NewView`, `Tab.CloseView`, the mapping above, and a random-edit test
   that keeps two views in step.)
3. **Panes in the app.** (Built: `internal/app/panes.go`.) One or two; `activeTabPtr` and `editorRect` answer
   for the focused one. A press focuses the pane under it BEFORE the press is
   routed, so everything after works as now. The seam is a splitter like the
   docks'. Drawing loops over the panes; only the focused one shows a cursor.
4. **The verbs.** (Built, end of `internal/app/panes.go`.) ≡ View "Split editor
   right", "Focus other view", "Close split", with twins on the tab's and the
   editor's right-click menus.
5. **What draws over the editor.** (Built: `viewAt` and `eachPane` in
   `internal/app/panes.go`.) Overflow markers, hover and diagnostic tips, the
   change popup and the labels of links answer in the pane the pointer is over.
   So does a click on code beside an open Find-all list, and git blame is asked
   for both files.
6. **The session** remembers the split, its width and the second view's place.
   (Built: `session.Split`, and `sessionSplit` / `restoreSplit` in
   `internal/app/panes.go`.)
7. **`Close tab`** closes a file in both views; a file open in two views asks
   about unsaved text once. (Built. It came with step 3, as the panes needed an
   answer: the focused pane goes on with the next tab, never with the file beside
   it, and the split ends when there is no other or when the file beside is the one
   that was closed. The other doors that close tabs were gone through last.)

## As step 3 was built

- `a.tabs` holds one `*Tab` per file and that pointer never changes, since tab
  groups, disk conflicts, lists and the book hold on to it. Going from one view
  of a file to the other exchanges what the two hold (`Tab.SwapViews`).
- The pane beside is drawn, and scrolled by the wheel, by being the active one
  for the length of a call (`withOtherPane`). There is no second code path.
- It shows no caret, no washed line and nothing that lights up because of where
  the caret is (`Tab.RenderIdle`), so it is plain which pane takes the next key.
  Its file stands on the strip on the page's ground too, not in bold.
- An open find bar goes along to the pane the user goes to.
- Each pane has at least 24 columns. Without the room only the focused one is
  shown, and the other is back when there is.
- A file taken to a pane where it was before opens where the other pane is, not
  where it was left there.

## As step 4 was built

- The ≡ rows are always live and say why when there is nothing to do. A
  right-click menu has "Split editor right" with one view, the other two with two.
- On a tab the rows are about the file clicked. "Split editor right" puts it beside
  the file being read. With two views the row is "Show in other view", since
  "Focus other view" says nothing about a tab.
- "Close split" keeps the view being worked in. From the right-click menu that is
  the one clicked, as the click goes there first.
- Split from a markdown page, the page stays and its source opens at the passage
  being read (`Tab.mdTopLine`). The same when a page beside is taken to this pane
  by its tab; it used to turn into its source there, and move here.
- A row takes the keyboard from the terminal, the chat, the tree and whatever else
  had it, and ends an edit inside a diff. A click did that already.

## As step 5 was built

- Two questions replace "the active tab, in the editor's rectangle". `viewAt(x, y)`
  is the view drawn at a cell, for what the pointer is over. `eachPane` goes
  through both, for what stands in each: the markers, the labels of a page's links.
- Resting the pointer moves nothing. A press goes to its pane and then does its
  work, so one click is enough in either; that was already so for conflict buttons
  and links. A click on a marker only scrolls, like the wheel, and keeps the
  keyboard where it is.
- The pane beside promises no keys: its markers don't take the colour that means
  "your cursor is that way", its picked link isn't shown as picked, and its link
  labels leave out the key line.
- A click past an open Find-all list goes to the line clicked, in its pane. The
  pane left keeps the hit it was showing, as after any click outside the list.
  Past the live prompt that pane goes back to where it was, which is that prompt's
  cancel.
- Blame wasn't the only thing asked for the active file alone. Inlay hints, the
  JSON and CSV check and the spelling word list were too, so a file changed from
  outside while it stood beside lost its marks. All four ask for the files on the
  screen now.

## As step 6 was built

- `session.Entry` has a `Split`: what the pane beside shows and where in it, which
  side was worked in, and the left pane's share. The other view is the active tab,
  as before. The view beside is a file of the tab list or, when it is the active
  one, a second place in it.
- A markdown page in either view comes back as a page, at the line that was at the
  top. A page that is alone still comes back as text: previews were left out of the
  session because they are a glance, but a page beside its source is something the
  user set up.
- Opening, closing and dividing the split are written at once, like a tab opened or
  closed, and a drag when it ends. Going from one view to the other isn't, like a
  tab switch; quitting writes that.
- When the file of either view is gone, there is one view.
- A file named on the command line opens in the view that was worked in, beside the
  other. That goes for the ced that "Open in split" starts in cats too.
- The place on a page was the line of the paragraph above when a blank row stood at
  the top, which is up to a whole paragraph back. It is the text below now
  (`Tab.MDTopLine`), for a book's saved place as well.

## As step 7 was built

- Eleven doors close tabs, and nine were right already, since they all end in
  `closeTab`: the ×, *Close tab*, *Save & close*, a group, the three deletes, the
  Trash and cats' "Move to split".
- *Close other tabs* on the file beside showed that file in both views as soon as one
  of the others had unsaved text. It goes to the file's own view first now, and the
  unsaved one stays in the other.
- *Close book* closed the page's source too when that stood beside it. Both stay
  open now, as the reader set them up.
- A save that finds the file changed on disk asks in the view the file is in.
- Found on the way, with or without a split: "Keep mine" could save another file than
  the one it was about, when tabs had moved since the question came up. Save in the
  dialog of the × saved after that answer, but left the tab open. And *Save & close*
  wrote with a shorter save of its own, without Go's formatter, a theme's or a word
  list's reload, or plugin hooks.

## Left out of the first version

More than two panes, a split inside a split, dragging a tab into a pane.
Focus mode keeps the split (it is text).

## Questions for the user

All four were answered on 2026-12-30: as planned.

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
