// =============================================================================
// File: internal/app/trash.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// trash.go is the delete that can be taken back: Move to Trash, beside the
// permanent Delete rather than replacing it. Over SSH there may be no Trash
// anyone will ever open, and there Delete is still the right verb.
//
// It asks nothing, because it loses nothing, and it has to earn that:
//
//   - Unsaved edits are SAVED first, so they go to the Trash with the file.
//     Delete throws them away and so must warn; this one needn't.
//   - A failure is a failure. ced never falls back to deleting for good
//     (internal/trash).
//
// The move runs in the background (macOS's is a child process) and tabs
// close when it reports back. A tab typed into in that moment is kept: its
// text exists nowhere else.

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/trash"
)

// trashPut is trash.Put behind a seam: newTestApp refuses it, so no test can
// fill the developer's own Trash.
var trashPut = trash.Put

// trashDoneEvent reports a finished run.
type trashDoneEvent struct {
	when   time.Time
	moved  []string // paths now in the Trash
	failed []string // names still where they were, err the first reason
	err    error
}

// When satisfies the tcell.Event interface.
func (e *trashDoneEvent) When() time.Time { return e.when }

// trashPaths moves paths to the Trash, saving any unsaved tab among them.
func (a *App) trashPaths(paths []string) {
	var live []string
	for _, p := range outermostPaths(paths) {
		if pathInside(a.copyToRoot(), p) {
			a.flash("Can't move the open project's own folder to the Trash")
			return
		}
		if _, err := os.Lstat(p); err == nil {
			live = append(live, p)
		}
	}
	if len(live) == 0 {
		a.flash("Nothing to move to the Trash — it no longer exists")
		return
	}
	for _, t := range a.tabs {
		if !t.Dirty || !underAny(t.Path, live) {
			continue
		}
		// The file changed on disk too: which version goes to the Trash is
		// the user's call, and "Keep mine" carries on from here.
		if !a.saveGuard(t, func(app *App) { app.trashPaths(paths) }) {
			return
		}
		// Plain Save: no formatter or save hook for a file on its way out.
		if err := t.Save(); err != nil {
			a.flash("Not moved to the Trash: " + err.Error())
			return
		}
	}
	scr, put := a.screen, trashPut // read here, not in the goroutine (hostRunAsync)
	go func() {
		defer crash.Recover()
		done := &trashDoneEvent{}
		for _, p := range live {
			if err := put(p); err != nil {
				done.failed = append(done.failed, filepath.Base(p))
				if done.err == nil {
					done.err = err
				}
				continue
			}
			done.moved = append(done.moved, p)
		}
		done.when = time.Now()
		postResult(scr, done)
	}()
}

// underAny reports whether path is one of dirs or inside one.
func underAny(path string, dirs []string) bool {
	for _, d := range dirs {
		if tabPathRemoved(path, d) {
			return true
		}
	}
	return false
}

// handleTrashDone closes the tabs of what went, re-syncs, and says so.
func (a *App) handleTrashDone(e *trashDoneEvent) {
	for i := len(a.tabs) - 1; i >= 0; i-- {
		if t := a.tabs[i]; underAny(t.Path, e.moved) && !t.Dirty {
			a.closeTab(i)
		}
	}
	if underAny(a.activeFolder, e.moved) {
		a.setActiveFolder(a.rootDir)
	}
	if len(e.moved) > 0 {
		a.workspaceChanged()
	}
	why := ""
	if len(e.failed) > 0 {
		why = fmt.Sprintf("%s (%v)", strings.Join(e.failed, ", "), e.err)
	}
	switch {
	case len(e.moved) == 0:
		a.flash("Not moved to the Trash: " + why)
	case why != "":
		a.flash(fmt.Sprintf("Moved %s to the Trash; not moved: %s", fileClipLabel(e.moved), why))
	default:
		a.flash("Moved " + fileClipLabel(e.moved) + " to the Trash")
	}
}

// -----------------------------------------------------------------------------
// Doors
// -----------------------------------------------------------------------------

// menuTrashFile is ≡ File "Trash file": the active tab's file.
func (a *App) menuTrashFile() {
	a.closeMenu()
	if tab := a.activeTabPtr(); tab != nil && tab.Path != "" {
		a.trashPaths([]string{tab.Path})
	}
}

// menuTrashFolder is ≡ File "Trash folder (sub/)", never the project itself.
func (a *App) menuTrashFolder() {
	a.closeMenu()
	if a.hasActiveSubfolder() {
		a.trashPaths([]string{a.activeFolder})
	}
}

// trashFolderLabel names the folder, reusing deleteFolderLabel's suffix.
func (a *App) trashFolderLabel() string {
	return "Trash" + strings.TrimPrefix(a.deleteFolderLabel(), "Delete")
}

// ctxTrash moves the right-clicked entry to the Trash.
func ctxTrash(a *App, n *filetree.Node) { a.trashPaths([]string{n.Path}) }

// Compile-time check that trashDoneEvent really is a tcell.Event.
var _ tcell.Event = (*trashDoneEvent)(nil)
