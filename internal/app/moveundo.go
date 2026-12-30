// =============================================================================
// File: internal/app/moveundo.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// moveundo.go takes the last move back: Finder's ⌘Z, after Move here, Move
// to… or a drag in the tree. One slot, not a stack. A list of old moves would
// have to be right about folders that have been renamed, deleted and refilled
// since, and the move people regret is the one they just made.
//
// The way back is the move engine again with the pairs turned round
// (moveItems), so it follows open tabs, crosses disks, and never overwrites,
// for free. It differs from a move in two ways:
//
//   - It asks nothing. A name taken at the old place is a refusal, not a "keep
//     both?": coming back under another name is not an undo.
//   - What couldn't go back stays in the slot, so clearing the obstacle and
//     asking again works.
//
// Two doors, because they answer different questions:
//
//	≡ File "Undo move of <name>"   always the last move, however old
//	Esc u / ⌘Z                     the move only while the TREE has the keyboard
//	                               and no text was edited since; else the text
//
// The second is what keeps plain undo honest. Clicking a folder gives the tree
// the keyboard, and someone who then undoes their typing must not find that an
// hour-old move was reversed instead.

package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/rohanthewiz/ced/internal/cells"
)

// moveUndo is the last finished move.
type moveUndo struct {
	items []copyPlanItem // as the move ran: from src, now at dest
	edits int            // editRevSum when it landed
}

// noteMoveUndo files a finished run as the one to take back. A run that moved
// nothing leaves the slot alone: the move before it is still the last one.
func (a *App) noteMoveUndo(run *moveRun) {
	var items []copyPlanItem
	switch {
	case run.undo:
		// What is still where the move put it, turned round again.
		for i := len(run.stuck) - 1; i >= 0; i-- {
			it := run.stuck[i]
			items = append(items, copyPlanItem{src: it.dest, dest: it.src})
		}
	case len(run.moved) == 0:
		return
	default:
		for _, it := range run.moved {
			// A move between disks keeps an original that changed under it.
			// Its place is not free, so there is nothing to go back to.
			if _, err := os.Lstat(it.src); err != nil {
				items = append(items, it)
			}
		}
	}
	a.lastMove = nil
	if len(items) > 0 {
		a.lastMove = &moveUndo{items: items, edits: a.editRevSum()}
	}
}

// moveUndoFollow keeps the slot true when something is renamed or moved after
// the move: a renamed destination folder takes the moved file along, and a
// renamed source folder is where it should now go back to. Called from
// pathMoved, the one place a path change is applied.
func (a *App) moveUndoFollow(oldPath, newPath string) {
	if a.lastMove == nil {
		return
	}
	for i := range a.lastMove.items {
		it := &a.lastMove.items[i]
		if tabPathRemoved(it.dest, oldPath) {
			it.dest = filepath.Join(newPath, it.dest[len(oldPath):])
		}
		// The folder it came from, not src itself: whatever is AT src now is
		// some other file that has taken the name since.
		if tabPathRemoved(filepath.Dir(it.src), oldPath) {
			it.src = filepath.Join(newPath, it.src[len(oldPath):])
		}
	}
}

// editRevSum is the sum of every tab's EditRev, a cheap "has any text been
// edited since?" (autoSaveAfterEvent's signature).
func (a *App) editRevSum() int {
	sum := 0
	for _, t := range a.tabs {
		sum += t.EditRev
	}
	return sum
}

// moveClaimsUndo reports whether plain undo means the last move; the file
// header says why it has to be asked.
func (a *App) moveClaimsUndo() bool {
	return a.treeFocus && a.sidebarShown && a.lastMove != nil && a.lastMove.edits == a.editRevSum()
}

// undoMove takes the last move back.
func (a *App) undoMove() {
	u := a.lastMove
	if u == nil {
		a.flash("No move to undo")
		return
	}
	// Emptied first: each rename below runs through pathMoved, which would
	// otherwise rewrite the very pairs being worked through.
	a.lastMove = nil
	run := &moveRun{undo: true}
	var back []copyPlanItem
	into := map[string]bool{}
	for i := len(u.items) - 1; i >= 0; i-- {
		it := copyPlanItem{src: u.items[i].dest, dest: u.items[i].src}
		if _, err := os.Lstat(it.src); err != nil {
			run.missing++
			continue
		}
		dir := filepath.Dir(it.dest)
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			// rename(2) would say "no such file or directory" and leave the
			// user to work out which of the two it means.
			run.fail(it, fmt.Errorf("%s no longer exists", displayPath(dir)))
			continue
		}
		into[dir], run.into = true, dir
		back = append(back, it)
	}
	if run.missing == len(u.items) {
		a.flash("Move not undone: " + moveUndoWhat(u) + " is no longer where it was moved to")
		return
	}
	if len(into) > 1 {
		run.into = "" // no one folder to name
	}
	a.moveItems(run, back)
}

// moveUndoWhat names what a move took along: its name, or a count.
func moveUndoWhat(u *moveUndo) string {
	paths := make([]string, len(u.items))
	for i, it := range u.items {
		paths[i] = it.dest
	}
	return fileClipLabel(paths)
}

// menuUndoMove is ≡ File "Undo move of <name>".
func (a *App) menuUndoMove() {
	a.closeMenu()
	a.undoMove()
}

// hasMoveUndo gates the row.
func (a *App) hasMoveUndo() bool { return a.lastMove != nil }

// undoMoveLabel names what would go back.
func (a *App) undoMoveLabel() string {
	if a.lastMove == nil {
		return "Undo move"
	}
	const lead = "Undo move of "
	return lead + cells.ClipFront(moveUndoWhat(a.lastMove), maxLabelSuffix+len("Extract ")-len(lead))
}
