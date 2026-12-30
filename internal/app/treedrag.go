// =============================================================================
// File: internal/app/treedrag.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// treedrag.go drags a row of the file tree onto a folder, which moves it there
// (moveto.go). A ticked row takes every ticked row along.
//
// A press on a row can't know yet whether it is a click or the start of a
// drag, so the click waits for the release:
//
//	press on a row ──▶ armed ──release on that row──▶ click: open / fold
//	                     │
//	                     └─pointer leaves the row──▶ dragging ──release──▶ drop
//	                                                    │ Esc
//	                                                    └──▶ nothing
//
// Opening on the press would open every file on its way to somewhere else, and
// folding a folder would shift the rows the user is aiming at. The press still
// takes the focus and the cursor, so the row answers at once.
//
// Every press in the tree now OWNS the button until it is released, even one
// that can't start a drag. Before this file none did, and the router read each
// held motion as a new press: sliding down the tree with the button held
// opened every file on the way.
//
// EVERY DROP ASKS. Over a slow link the pointer's reports arrive late and in
// clumps, so the row under the pointer when the button came up need not be the
// one last seen lit. The question names what moves, from where, and into what,
// which is the only point where user and editor are sure to be looking at the
// same thing. It is asked on No, like every confirm that changes files. A move
// that was still wrong is one undo away (moveundo.go).
//
// Where a drop goes: a folder's row is that folder, a file's row is the folder
// around it, the project's row is the project. Anywhere else, the blank space
// under the list included, is a safe place to let go.
//
// The mouse is the only door on purpose: Move to… and Copy, then Move here, are
// the same verb from the keyboard.

package app

import (
	"fmt"
	"path/filepath"

	"github.com/rohanthewiz/ced/internal/filetree"
)

// The dragMode strings a press in the tree runs under.
const (
	treeDragMode = "treerow"  // armed on a row, or dragging it
	treeMarkMode = "treemark" // ticking rows down the left edge
	treeHoldMode = "treehold" // nothing more to do: swallow until the release
)

// treeDragState is the gesture in progress.
type treeDragState struct {
	node *filetree.Node // the row that was pressed
	y    int            // its screen row
	srcs []string       // what a drop moves; nil until the pointer leaves the row
	set  bool           // srcs is the ticked set
	px   int            // the pointer, last seen
	py   int
}

// sidebarPress is a press in the tree. It returns the dragMode that owns the
// button until the release, or "" when the press opened something that takes
// the mouse itself.
//
// The shift flag comes from THIS event's modifiers only, deliberately not
// through the modifierStickyWindow bridge the wheel handlers use: that window
// exists because terminals strip the modifier off a wheel event, and borrowing
// it here would make a plain click landing just after a shift+wheel silently
// extend a range.
func (a *App) sidebarPress(x, y int, shift bool) string {
	sx, sy, _, _ := a.sidebarRect()
	// Before the hit test, which answers "the project" for the star's row.
	if a.tree.RecentStarAt(x-sx, y-sy) {
		a.sidebarClick(x, y)
		return ""
	}
	n, ok := a.tree.HitTest(x-sx, y-sy)
	if !ok {
		return treeHoldMode
	}
	// A ticked row's sweep goes on ticking; an unticked one's does nothing
	// more, since the range verb only ever adds.
	if a.treeMarkPress(x, y, shift) {
		if a.tree.IsMarked(n) {
			a.treeDrag = treeDragState{node: n, y: y}
			return treeMarkMode
		}
		return treeHoldMode
	}
	if n == a.tree.Root {
		a.sidebarClick(x, y)
		return treeHoldMode
	}
	a.treeFocus = true
	a.tree.Selected = n
	a.treeDrag = treeDragState{node: n, y: y, px: x, py: y}
	return treeDragMode
}

// treeDragTo follows the pointer with the button held. The one report that
// turns a click into a drag is the first from another ROW: along the row a
// hand shakes, and the names there are what people press on.
func (a *App) treeDragTo(x, y int) {
	d := &a.treeDrag
	if a.dragMode == treeMarkMode {
		if n, ok := a.treeRowAt(x, y); ok && y != d.y && n != a.tree.Root {
			d.y = y
			a.tree.Selected = n
			a.tree.MarkRange(n) // fills in rows a fast pointer skipped
			a.flashTreeMarks()
		}
		return
	}
	if a.dragMode != treeDragMode {
		return
	}
	d.px, d.py = x, y
	if d.srcs == nil {
		if y == d.y && a.sidebarContains(x, y) {
			return
		}
		d.srcs = []string{d.node.Path}
		if a.tree.IsMarked(d.node) {
			d.srcs, d.set = treeMarkPaths(a.tree.MarkedNodes()), true
		}
	}
	a.treeDragEdge()
}

// treeRowAt is the tree row at a screen position. HitTest looks at the row
// alone, so the pointer is first held to the panel.
func (a *App) treeRowAt(x, y int) (*filetree.Node, bool) {
	if !a.sidebarContains(x, y) {
		return nil, false
	}
	sx, sy, _, _ := a.sidebarRect()
	return a.tree.HitTest(x-sx, y-sy)
}

// treeDragging reports whether a row is being dragged, as opposed to pressed.
func (a *App) treeDragging() bool {
	return a.dragMode == treeDragMode && a.treeDrag.srcs != nil
}

// treeDropAt is the folder a drop at the pointer would move into. why says
// what is wrong with it, "" when nothing is; dir is "" when there is no folder
// there at all.
//
// It goes by the paths alone, since it runs on every frame. The plan, which
// asks the disk, has the last word at the drop.
func (a *App) treeDropAt() (dir, why string) {
	n, ok := a.treeRowAt(a.treeDrag.px, a.treeDrag.py)
	if !ok {
		return "", ""
	}
	dir = n.Path
	if !n.IsDir {
		dir = filepath.Dir(n.Path)
	}
	there := 0
	for _, src := range a.treeDrag.srcs {
		if tabPathRemoved(dir, src) {
			return dir, "Can't move a folder into itself"
		}
		if filepath.Dir(src) == dir {
			there++
		}
	}
	if there == len(a.treeDrag.srcs) {
		is := " is"
		if there > 1 {
			is = " are"
		}
		return dir, fileClipLabel(a.treeDrag.srcs) + is + " already in " + a.relativeFolderLabel(dir)
	}
	return dir, ""
}

// treeDropWash is what the tree washes this frame: the folder under the
// pointer while a drop there would do something.
func (a *App) treeDropWash() string {
	if !a.treeDragging() {
		return ""
	}
	if dir, why := a.treeDropAt(); why == "" {
		return dir
	}
	return ""
}

// treeDragStatus is the status bar's line during a drag. Derived each frame,
// not flashed, so it can't outlive the drag or trail behind the pointer.
func (a *App) treeDragStatus() string {
	if !a.treeDragging() {
		return ""
	}
	dir, why := a.treeDropAt()
	switch {
	case dir == "":
		return "Moving " + fileClipLabel(a.treeDrag.srcs) + " · let go here to leave it · esc cancels"
	case why != "":
		return why + " · esc cancels"
	}
	return fmt.Sprintf("Move %s to %s · esc cancels", fileClipLabel(a.treeDrag.srcs), a.relativeFolderLabel(dir))
}

// treeDragEdge scrolls the list while the pointer rests on its first or last
// row, so a drag can reach a folder that is out of sight. It runs on the
// editor drag's timer, which stops by itself with the gesture.
func (a *App) treeDragEdge() {
	_, sy, _, sh := a.sidebarRect()
	off, rows := a.tree.ListRows(sh)
	first, last := sy+off, sy+off+rows-1
	switch d := &a.treeDrag; {
	case !a.sidebarContains(d.px, d.py):
		a.stopAutoScroll()
	case d.py == first && a.tree.ScrollY > 0:
		a.startAutoScroll(-1)
	case d.py == last && a.tree.ScrollY < a.tree.MaxScroll(rows):
		a.startAutoScroll(1)
	default:
		a.stopAutoScroll()
	}
}

// treeDragAutoScroll is one tick of that timer.
func (a *App) treeDragAutoScroll() {
	a.tree.Scroll(a.autoScrollDir)
	a.treeDragEdge() // the end of the list stops it
}

// treeDragCancel is Esc's side effect. The button is still down, so the rest
// of the gesture is swallowed rather than read as a new press.
func (a *App) treeDragCancel() {
	if a.dragMode == treeDragMode {
		a.dragMode, a.treeDrag = treeHoldMode, treeDragState{}
		a.stopAutoScroll()
	}
}

// treeDragRelease ends the gesture at (x, y): a click, or a drop. The router
// has already cleared dragMode, because either may open a dialog.
//
// The release position counts as a motion. A terminal that reports presses
// but no motion can drag too, and a link that dropped the last few reports
// must not drop on the row before last.
func (a *App) treeDragRelease(x, y int) {
	a.dragMode = treeDragMode
	a.treeDragTo(x, y)
	d := a.treeDrag
	dir, _ := a.treeDropAt()
	a.dragMode, a.treeDrag = "", treeDragState{}
	a.stopAutoScroll()
	switch {
	case d.node == nil:
	case d.srcs == nil:
		a.sidebarClickNode(d.node)
	case dir == "":
		a.flash("Nothing moved")
	default:
		a.askTreeDrop(d.srcs, dir, d.set)
	}
}

// askTreeDrop asks about a drop, and moves on Yes. When a name is taken there,
// startMove has a question of its own that says as much, and one is enough.
func (a *App) askTreeDrop(srcs []string, dir string, set bool) {
	plan, ok := a.planMoveOrRefuse(srcs, dir)
	if !ok {
		return
	}
	landed := func(app *App) {
		if set {
			app.tree.ClearMarks() // kept by path, and the paths are going
		}
		// Open the folder, so the row doesn't just vanish into it.
		if n, ok := app.tree.Reveal(dir); ok && n.IsDir && !n.Expanded {
			app.tree.Toggle(n)
		}
	}
	if len(plan.renamed) > 0 {
		a.startMove(srcs, dir, landed)
		return
	}
	a.openConfirm("Move", treeDropQuestion(a, planSources(plan.items), dir), func(app *App) {
		app.startMove(srcs, dir, landed)
	})
}

// treeDropQuestion names what moves, from where, and into what. Several items
// may come from several folders, so only one folder in common is named.
func treeDropQuestion(a *App, srcs []string, dir string) string {
	from := filepath.Dir(srcs[0])
	for _, src := range srcs {
		if filepath.Dir(src) != from {
			from = ""
			break
		}
	}
	q := "Move " + copyToWhat(srcs)
	if from != "" {
		q += " from " + a.relativeFolderLabel(from)
	}
	return q + " to " + a.relativeFolderLabel(dir) + "?"
}
