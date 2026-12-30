// =============================================================================
// File: internal/app/moveto.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// moveto.go moves files and folders, the verb between Copy (which leaves the
// original) and Rename (which can't leave the folder). Two gestures:
//
//   - **Move here** is Finder's ⌘C then ⌥⌘V: Copy as usual, then choose Move
//     here instead of Paste. There is no separate Cut, so nothing sits in a
//     half-removed state between the two halves, and changing your mind costs
//     nothing.
//   - **Move to…** asks for a folder anywhere on disk: Copy to…'s prompt
//     (copyto.go), sharing its destination history, since "where do things go
//     from this project" has one answer for both.
//
// A rename does the work when source and destination share a disk. When they
// don't, the move is a copy and then a delete, split by a stop on the main
// loop (internal/transfer explains the guard on the delete):
//
//	startMove ─▶ plan ─▶ rename each ──────────────────────────▶ finishMove
//	  (main loop)          │ EXDEV                                    ▲
//	                       └▶ copy ─▶ moveCopiedEvent ─▶ delete ─▶ moveDoneEvent
//	                      (goroutine)  tabs switch to   (goroutine)
//	                                   the copy HERE
//
// Tabs switch between the two halves so a save during the delete goes to the
// new file. Switching after it would let that save re-create the old one.
//
// Nothing is ever overwritten. A taken name is a question ("move it as
// "main copy.go"?") rather than Paste's silent new name: a pasted copy is
// expected to be called something else, but a moved file that changed its
// name without being asked looks like it went missing.
//
// Two more files build on this one: treedrag.go (a row dragged onto a folder
// is startMove behind a question) and moveundo.go (the way back is the same
// engine, moveItems, with the pairs turned round).

package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/history"
	"github.com/rohanthewiz/ced/internal/transfer"
)

// moveRename is os.Rename behind a seam: a test has one disk, and answers
// EXDEV here to reach the other path.
var moveRename = os.Rename

// moveRun is one move from start to receipt. It is built on the main loop,
// handed to a goroutine and back inside events, and only ever touched by
// whichever of the two currently holds it.
type moveRun struct {
	into    string         // destination folder ("" for an undo into several)
	undo    bool           // this run takes the last one back (moveundo.go)
	moved   []copyPlanItem // items that arrived
	stuck   []copyPlanItem // items that didn't…
	failed  []string       // …their names, with err the first reason
	err     error
	already int      // items that were in the folder to begin with
	missing int      // items that no longer exist
	kept    []string // originals left because they changed during the copy
	delErr  error    // the copy arrived but its original wouldn't delete
	job     *fileJob // the background half, on another disk
}

// fail records an item that didn't move.
func (r *moveRun) fail(it copyPlanItem, err error) {
	r.stuck = append(r.stuck, it)
	r.failed = append(r.failed, filepath.Base(it.src))
	if r.err == nil {
		r.err = err
	}
}

// moveCopiedEvent says the copies for a cross-disk move are complete, and
// their originals still in place.
type moveCopiedEvent struct {
	when   time.Time
	run    *moveRun
	copies []*transfer.Copied
}

// When satisfies the tcell.Event interface.
func (e *moveCopiedEvent) When() time.Time { return e.when }

// moveDoneEvent says the originals of a cross-disk move have been dealt with.
type moveDoneEvent struct {
	when time.Time
	run  *moveRun
}

// When satisfies the tcell.Event interface.
func (e *moveDoneEvent) When() time.Time { return e.when }

// -----------------------------------------------------------------------------
// Planning
// -----------------------------------------------------------------------------

// movePlan is what a move would do, worked out before anything is touched.
type movePlan struct {
	items   []copyPlanItem
	renamed []copyPlanItem // the items whose name is taken at the destination
	already []string       // names already in that folder
	missing []string       // names that no longer exist
}

// outermostPaths drops every path that lies inside another one of the set
// (and repeats). Ticking a folder and a file in it is one move, not two: the
// folder takes the file along, and looking for it afterwards would report a
// failure for something that worked.
func outermostPaths(paths []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		p = filepath.Clean(p)
		inside := seen[p]
		for _, q := range paths {
			if q = filepath.Clean(q); q != p && tabPathRemoved(p, q) {
				inside = true
			}
		}
		if !inside {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// planMoveInto plans moving srcs into destDir, which need not exist yet. It
// refuses only a folder moved into itself (errCopyIntoSelf).
func planMoveInto(srcs []string, destDir string) (movePlan, error) {
	var plan movePlan
	taken := map[string]bool{}
	realDest := resolveExisting(destDir)
	for _, src := range outermostPaths(srcs) {
		name := filepath.Base(src)
		info, err := os.Lstat(src)
		if err != nil {
			plan.missing = append(plan.missing, name)
			continue
		}
		// Resolved on both sides: "~/link" can be the folder it is in.
		if resolveExisting(filepath.Dir(src)) == realDest {
			plan.already = append(plan.already, name)
			continue
		}
		if info.IsDir() && copyIntoOwnSubtree(src, destDir) {
			return movePlan{}, errCopyIntoSelf
		}
		it := copyPlanItem{src: src, dest: uniquePastePathExcept(destDir, name, info.IsDir(), taken)}
		taken[it.dest] = true
		plan.items = append(plan.items, it)
		if filepath.Base(it.dest) != name {
			plan.renamed = append(plan.renamed, it)
		}
	}
	return plan, nil
}

// planMoveOrRefuse is planMoveInto with its refusals flashed. ok is false
// when there is nothing left to do.
func (a *App) planMoveOrRefuse(srcs []string, destDir string) (plan movePlan, ok bool) {
	for _, src := range srcs {
		if pathInside(a.copyToRoot(), filepath.Clean(src)) {
			// The tree, git and the language server are all rooted there.
			a.flash("Can't move the open project's own folder")
			return plan, false
		}
	}
	plan, err := planMoveInto(srcs, destDir)
	switch {
	case err != nil:
		a.flash("Can't move a folder into itself")
	case len(plan.items) > 0:
		return plan, true
	case len(plan.already) == 1:
		a.flash(plan.already[0] + " is already in " + displayPath(destDir))
	case len(plan.already) > 1:
		a.flash(fmt.Sprintf("All %d items are already in %s", len(plan.already), displayPath(destDir)))
	case len(plan.missing) > 0:
		a.flash("Move failed: " + strings.Join(plan.missing, ", ") + " no longer exists")
	default:
		a.flash("Nothing to move")
	}
	return plan, false
}

// -----------------------------------------------------------------------------
// The move
// -----------------------------------------------------------------------------

// startMove moves srcs into destDir (which exists), asking first when a name
// is taken there. onStart, if set, runs once the move is really under way,
// for the caller to drop the selection or clipboard that named the sources.
func (a *App) startMove(srcs []string, destDir string, onStart func(*App)) {
	plan, ok := a.planMoveOrRefuse(srcs, destDir)
	if !ok {
		return
	}
	if len(plan.renamed) == 0 {
		a.runMove(plan, destDir, onStart)
		return
	}
	a.openConfirm("Name already taken", moveKeepBothQuestion(plan.renamed, destDir), func(app *App) {
		// Planned again: the question can sit open for minutes, and the new
		// names must be free when the move runs, not when it was asked.
		if plan, ok := app.planMoveOrRefuse(srcs, destDir); ok {
			app.runMove(plan, destDir, onStart)
		}
	})
}

// moveKeepBothQuestion words the taken-name question, giving the new name.
func moveKeepBothQuestion(renamed []copyPlanItem, destDir string) string {
	was, now := filepath.Base(renamed[0].src), filepath.Base(renamed[0].dest)
	if len(renamed) == 1 {
		return fmt.Sprintf("%s already has a %s. Move this one as \"%s\" and keep both?", displayPath(destDir), was, now)
	}
	return fmt.Sprintf("%s already has %d of these names. Move them under new names (%s as \"%s\") and keep both?",
		displayPath(destDir), len(renamed), was, now)
}

// runMove carries out a plan.
func (a *App) runMove(plan movePlan, destDir string, onStart func(*App)) {
	if onStart != nil {
		onStart(a)
	}
	// Recorded where it RUNS, in display form (startCopyTo's rules).
	a.recordSearch(history.CopyDestinations, displayPath(destDir))
	run := &moveRun{into: destDir, already: len(plan.already), missing: len(plan.missing)}
	a.moveItems(run, plan.items)
}

// moveItems is the engine under a move and its undo: renames on the spot, and
// a copy in the background for whatever lives on another disk. A failure
// doesn't stop the rest (doDeletePaths's rule): the items are independent.
func (a *App) moveItems(run *moveRun, items []copyPlanItem) {
	var far []copyPlanItem
	for _, it := range items {
		err := renameNoClobber(it.src, it.dest)
		switch {
		case err == nil:
			a.pathMoved(it.src, it.dest, nil)
			run.moved = append(run.moved, it)
		case errors.Is(err, syscall.EXDEV):
			far = append(far, it)
		default:
			run.fail(it, err)
		}
	}
	if len(far) == 0 {
		a.finishMove(run)
		return
	}
	// The run ends minutes from now. Until then the move before it is no
	// longer the last one, and undoing it could cross this one's copies.
	a.lastMove = nil
	what := copyToWhat(planSources(far))
	a.flash("Moving to another disk: copying " + what + "…")
	run.job = a.fileJobBegin("moving " + what + " to another disk")
	scr := a.screen
	go func() {
		defer crash.Recover()
		var copies []*transfer.Copied
		for _, it := range far {
			c, err := transfer.Copy(it.src, it.dest)
			if err != nil {
				run.fail(it, err)
				continue
			}
			copies = append(copies, c)
		}
		postResult(scr, &moveCopiedEvent{when: time.Now(), run: run, copies: copies})
	}()
}

// planSources lists the source paths of plan items.
func planSources(items []copyPlanItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.src
	}
	return out
}

// renameNoClobber renames src to dest unless dest exists. The plan chose a
// free name, but rename(2) replaces a file without a word, so it is asked
// once more at the last moment.
func renameNoClobber(src, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("%s already exists", filepath.Base(dest))
	}
	return moveRename(src, dest)
}

// handleMoveCopied is the stop between the halves of a cross-disk move: tabs
// switch to the copies, then the originals are deleted in the background.
func (a *App) handleMoveCopied(e *moveCopiedEvent) {
	for _, c := range e.copies {
		// A file saved since it was copied is newer than its copy. It is
		// about to be kept, so its tab stays with it.
		a.pathMoved(c.Src, c.Dst, func(t *editor.Tab) bool {
			_, err := os.Lstat(t.Path)
			return err == nil && !c.Unchanged(t.Path)
		})
		e.run.moved = append(e.run.moved, copyPlanItem{src: c.Src, dest: c.Dst})
	}
	scr, run, copies := a.screen, e.run, e.copies
	go func() {
		defer crash.Recover()
		for _, c := range copies {
			kept, err := c.RemoveSource()
			run.kept = append(run.kept, kept...)
			if run.delErr == nil {
				run.delErr = err
			}
		}
		postResult(scr, &moveDoneEvent{when: time.Now(), run: run})
	}()
}

// handleMoveDone lands a cross-disk move.
func (a *App) handleMoveDone(e *moveDoneEvent) {
	a.fileJobEnd(e.run.job)
	a.finishMove(e.run)
}

// finishMove re-syncs the workspace, remembers the way back, and flashes the
// receipt. The key is named only while it really means this move.
func (a *App) finishMove(run *moveRun) {
	if len(run.moved) > 0 {
		a.workspaceChanged()
	}
	a.noteMoveUndo(run)
	msg := moveReceipt(run, a.movePlace(run.into))
	if !run.undo && len(run.moved) > 0 && a.moveClaimsUndo() {
		msg += " · esc u takes it back"
	}
	a.flash(msg)
}

// movePlace names a folder for a receipt: as the tree shows it when it is in
// the project, so that the end of the line, where the news is, still fits.
func (a *App) movePlace(dir string) string {
	if pathInside(dir, a.copyToRoot()) {
		return a.relativeFolderLabel(dir)
	}
	return displayPath(dir)
}

// moveReceipt says what moved, where, and everything that didn't go to plan.
// A move that half worked must read that way: the user's next step is often
// to unplug the disk. An undo says "back", and only that.
func moveReceipt(run *moveRun, where string) string {
	to, nothing := "to "+where, "Move failed"
	if run.undo {
		to, nothing = "back "+to, "Move not undone"
		if run.into == "" {
			to = "back to where they were"
		}
	}
	var b strings.Builder
	switch len(run.moved) {
	case 0:
		return fmt.Sprintf("%s: %s: %v", nothing, strings.Join(run.failed, ", "), run.err)
	case 1:
		it := run.moved[0]
		fmt.Fprintf(&b, "Moved %s %s", filepath.Base(it.src), to)
		if to := filepath.Base(it.dest); to != filepath.Base(it.src) {
			b.WriteString(" as " + to)
		}
	default:
		fmt.Fprintf(&b, "Moved %d items %s", len(run.moved), to)
	}
	if len(run.failed) > 0 {
		fmt.Fprintf(&b, "; failed: %s (%v)", strings.Join(run.failed, ", "), run.err)
	}
	if len(run.kept) > 0 {
		fmt.Fprintf(&b, "; original kept, it changed meanwhile: %s", fileClipLabel(run.kept))
	}
	if run.delErr != nil {
		fmt.Fprintf(&b, "; the original couldn't be deleted: %v", run.delErr)
	}
	if run.already > 0 {
		fmt.Fprintf(&b, " (%d already there)", run.already)
	}
	if run.missing > 0 {
		fmt.Fprintf(&b, " (%d no longer exist)", run.missing)
	}
	return b.String()
}

// -----------------------------------------------------------------------------
// Move to…: the typed destination
// -----------------------------------------------------------------------------

// promptMoveTo asks where to move paths, then moves them there.
func (a *App) promptMoveTo(paths []string, onStart func(*App)) {
	if len(paths) == 0 {
		a.flash("Nothing to move")
		return
	}
	srcs := append([]string(nil), paths...) // the selection can change meanwhile
	a.openSearchPrompt("Move "+copyToWhat(srcs)+" to folder", copyToHint, a.copyToSeed(srcs),
		history.CopyDestinations,
		func(app *App, value string) { app.moveToTyped(srcs, value, onStart) })
}

// moveToTyped resolves the typed folder and routes on what is there, as
// copyToTyped does: it exists, it is missing (ask), or it isn't a folder.
func (a *App) moveToTyped(paths []string, value string, onStart func(*App)) {
	dest := a.resolveCopyDest(value)
	info, err := os.Stat(dest)
	switch {
	case err == nil && info.IsDir():
		a.startMove(paths, dest, onStart)
	case err == nil:
		a.flash(displayPath(dest) + " is a file — Move to… takes a folder")
	case errors.Is(err, fs.ErrNotExist):
		// Planned first, so a move that can't happen is refused before the
		// user is asked to create somewhere for it.
		if _, ok := a.planMoveOrRefuse(paths, dest); !ok {
			return
		}
		a.openConfirmLines("Create folder", []string{
			"This folder does not exist yet:",
			displayPath(dest),
			"Create it and move " + copyToWhat(paths) + " into it?",
		}, func(app *App) {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				app.flash("Move failed: " + err.Error())
				return
			}
			app.startMove(paths, dest, onStart)
		})
	default:
		a.flash("Move failed: " + err.Error())
	}
}

// -----------------------------------------------------------------------------
// Doors
// -----------------------------------------------------------------------------

// moveClipInto is Move here: the files copied last, here or elsewhere, move
// into dir. ced's own list of them empties, since they are no longer there.
func (a *App) moveClipInto(dir string) {
	a.withCopiedFiles(copiedFilesUse{asks: true, run: func(app *App, srcs []string) {
		if len(srcs) == 0 {
			app.flash(nothingCopied("move"))
			return
		}
		app.startMove(srcs, dir, func(app *App) { app.forgetFileClip(srcs) })
	}})
}

// menuMoveHere is ≡ File "Move file/folder here", into Paste's target folder.
func (a *App) menuMoveHere() {
	a.closeMenu()
	a.moveClipInto(a.pasteTargetDir())
}

// menuMoveFileTo is ≡ File "Move file to…": the active tab's file.
func (a *App) menuMoveFileTo() {
	a.closeMenu()
	if tab := a.activeTabPtr(); tab != nil && tab.Path != "" {
		a.promptMoveTo([]string{tab.Path}, nil)
	}
}

// menuMoveFolderTo is ≡ File "Move folder (sub/) to…". Never the project:
// ced is running in it.
func (a *App) menuMoveFolderTo() {
	a.closeMenu()
	if a.hasActiveSubfolder() {
		a.promptMoveTo([]string{a.activeFolder}, nil)
	}
}

// moveFolderToLabel names the folder, reusing copyFolderLabel's suffix.
func (a *App) moveFolderToLabel() string {
	return "Move" + strings.TrimPrefix(a.copyFolderLabel(), "Copy") + " to…"
}

// ctxMoveTo moves the right-clicked entry to a typed folder.
func ctxMoveTo(a *App, n *filetree.Node) { a.promptMoveTo([]string{n.Path}, nil) }

// ctxMoveHere moves the file clipboard to the right-clicked row's folder.
func ctxMoveHere(a *App, n *filetree.Node) { a.moveClipInto(a.treeDropDir(n)) }

// Compile-time checks that the events really are tcell.Events.
var (
	_ tcell.Event = (*moveCopiedEvent)(nil)
	_ tcell.Event = (*moveDoneEvent)(nil)
)
