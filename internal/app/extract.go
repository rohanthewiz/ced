// =============================================================================
// File: internal/app/extract.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// extract.go is Zip's other half: unpack an archive beside itself. The
// reading, and the distrust of what an archive says about itself, live in
// internal/unpack; this file is the doors, the goroutine and the receipt.
//
// The result lands next to the archive and never replaces anything: a taken
// name gets Paste's " copy" (uniquePastePath). The archive itself stays.
//
// Extract is offered by NAME (unpack.IsArchive), and only on files it works
// for: a row on every file that mostly said "not an archive" would be noise.
// The ≡ row can't point at a file, and an archive can't be the active tab
// (ced doesn't open binaries), so it takes the tree's ticked or selected
// archives, else lists the ones in the active folder.
//
// A password-protected zip can only be told by reading it, so it is tried like
// the others and the password asked for when the run comes back: one prompt per
// archive, and again after a wrong one. The prompt arrives by itself, so it
// stays away from a screen that shows a dialog or the menu; the receipt then
// says what the archive needs.

package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/unpack"
)

// extracted is the outcome for one archive.
type extracted struct {
	src string
	res unpack.Result
	err error
}

// locked reports whether this archive only lacks the right password.
func (e extracted) locked() bool {
	return errors.Is(e.err, unpack.ErrEncrypted) || errors.Is(e.err, unpack.ErrPassword)
}

// extractDoneEvent carries the outcome of a run, one entry per archive. waiting
// are the locked ones of an earlier run that haven't been asked about yet.
type extractDoneEvent struct {
	when    time.Time
	runs    []extracted
	waiting []extracted
	job     *fileJob
}

// When satisfies the tcell.Event interface.
func (e *extractDoneEvent) When() time.Time { return e.when }

// archivesIn filters paths down to the ones Extract handles. Of a .rar in several
// parts one is enough: any of them brings out the whole.
func archivesIn(paths []string) []string {
	var out []string
	for _, p := range paths {
		if unpack.IsArchive(p) {
			out = append(out, p)
		}
	}
	return unpack.OnePerSet(out)
}

// startExtract unpacks the archives in the background, one after another:
// they share a disk, and running them together would only interleave it.
func (a *App) startExtract(paths []string) {
	if len(paths) == 0 {
		a.flash("Nothing to extract")
		return
	}
	a.runExtract(paths, "", nil)
}

// runExtract is startExtract with a password for the archives in paths, and
// with the locked ones to ask about when it is done.
func (a *App) runExtract(paths []string, password string, waiting []extracted) {
	a.flash("Extracting " + fileClipLabel(paths) + "…")
	scr, srcs := a.screen, append([]string(nil), paths...)
	job := a.fileJobBegin("extracting " + fileClipLabel(paths))
	go func() {
		defer crash.Recover()
		done := &extractDoneEvent{waiting: waiting, job: job}
		for _, src := range srcs {
			res, err := unpack.ExtractLocked(src, password, func(base string, isDir bool) string {
				return uniquePastePath(filepath.Dir(src), base, isDir)
			})
			done.runs = append(done.runs, extracted{src: src, res: res, err: err})
		}
		done.when = time.Now()
		postResult(scr, done)
	}()
}

// handleExtractDone shows the result in the tree, flashes the receipt, and asks
// for the password of the first archive that needs one.
func (a *App) handleExtractDone(e *extractDoneEvent) {
	a.fileJobEnd(e.job)
	a.workspaceChanged()
	if a.modal != nil || a.menuOpen {
		a.flash(extractReceipt(append(e.runs, e.waiting...)))
		return
	}
	var done, locked []extracted
	for _, r := range append(e.runs, e.waiting...) {
		if r.locked() {
			locked = append(locked, r)
		} else {
			done = append(done, r)
		}
	}
	if len(done) > 0 {
		a.flash(extractReceipt(done))
	}
	if len(locked) == 0 {
		return
	}
	if len(done) == 0 { // or "Extracting …" would go on standing behind the prompt
		a.flash(filepath.Base(locked[0].src) + " wasn't extracted")
	}
	a.askExtractPassword(locked[0], locked[1:])
}

// askExtractPassword asks for r's password and tries again with it. Giving up
// leaves the archive as it was, and the others that wait with it.
func (a *App) askExtractPassword(r extracted, waiting []extracted) {
	a.openPasswordPrompt("Password for "+filepath.Base(r.src), r.err.Error(), func(app *App, password string) {
		app.runExtract([]string{r.src}, password, waiting)
	})
}

// extractReceipt says what appeared, and what was left out of it.
func extractReceipt(runs []extracted) string {
	var failed, skipped []string
	var last extracted
	ok := 0
	for _, r := range runs {
		if r.err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", filepath.Base(r.src), r.err))
			continue
		}
		ok++
		last = r
		skipped = append(skipped, r.res.Skipped...)
	}
	var parts []string
	switch {
	case ok == 1:
		to := filepath.Base(last.res.Path)
		if info, err := os.Stat(last.res.Path); err == nil && info.IsDir() {
			to += fmt.Sprintf("/ (%d files)", last.res.Files)
		}
		parts = append(parts, "Extracted "+filepath.Base(last.src)+" to "+to)
	case ok > 1:
		parts = append(parts, fmt.Sprintf("Extracted %d archives", ok))
	}
	if len(skipped) > 0 {
		parts = append(parts, fmt.Sprintf("left out %s (links leading outside, or devices)", fileClipLabel(skipped)))
	}
	if len(failed) > 0 {
		parts = append(parts, "Extract failed: "+strings.Join(failed, "; "))
	}
	return strings.Join(parts, "; ")
}

// -----------------------------------------------------------------------------
// Doors
// -----------------------------------------------------------------------------

// ctxExtract unpacks the right-clicked archive.
func ctxExtract(a *App, n *filetree.Node) { a.startExtract([]string{n.Path}) }

// treeArchives lists the archives among the tree's ticked rows, or its
// selected row when nothing is ticked.
func (a *App) treeArchives() []string { return archivesIn(treeMarkPaths(a.treeMarkTargets())) }

// menuExtract is ≡ File "Extract archive…".
func (a *App) menuExtract() {
	a.closeMenu()
	if paths := a.treeArchives(); len(paths) > 0 {
		a.startExtract(paths)
		return
	}
	dir := a.pasteTargetDir()
	where := a.relativeFolderLabel(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		a.flash("Extract failed: " + err.Error())
		return
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	var items []paletteItem
	for _, p := range archivesIn(files) {
		items = append(items, paletteItem{label: filepath.Base(p), run: func(app *App) { app.startExtract([]string{p}) }})
	}
	if len(items) == 0 {
		a.flash("No archives in " + where + " — ced extracts " + unpack.Formats)
		return
	}
	a.openPicker("Extract an archive in "+where, items)
}

// extractLabel names the archive when the tree already points at one, so
// the row says whether a click acts or asks.
func (a *App) extractLabel() string {
	paths := a.treeArchives()
	if len(paths) == 0 {
		return "Extract archive…"
	}
	return "Extract " + cells.ClipFront(fileClipLabel(paths), maxLabelSuffix)
}

// Compile-time check that extractDoneEvent really is a tcell.Event.
var _ tcell.Event = (*extractDoneEvent)(nil)
