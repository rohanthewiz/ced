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
	"github.com/rohanthewiz/ced/internal/unpack"
)

// extracted is the outcome for one archive.
type extracted struct {
	src string
	res unpack.Result
	err error
}

// extractDoneEvent carries the outcome of a run, one entry per archive.
type extractDoneEvent struct {
	when time.Time
	runs []extracted
}

// When satisfies the tcell.Event interface.
func (e *extractDoneEvent) When() time.Time { return e.when }

// archivesIn filters paths down to the ones Extract handles.
func archivesIn(paths []string) []string {
	var out []string
	for _, p := range paths {
		if unpack.IsArchive(p) {
			out = append(out, p)
		}
	}
	return out
}

// startExtract unpacks the archives in the background, one after another:
// they share a disk, and running them together would only interleave it.
func (a *App) startExtract(paths []string) {
	if len(paths) == 0 {
		a.flash("Nothing to extract")
		return
	}
	a.flash("Extracting " + fileClipLabel(paths) + "…")
	scr, srcs := a.screen, append([]string(nil), paths...)
	go func() {
		defer crash.Recover()
		done := &extractDoneEvent{}
		for _, src := range srcs {
			res, err := unpack.Extract(src, func(base string, isDir bool) string {
				return uniquePastePath(filepath.Dir(src), base, isDir)
			})
			done.runs = append(done.runs, extracted{src: src, res: res, err: err})
		}
		done.when = time.Now()
		postResult(scr, done)
	}()
}

// handleExtractDone shows the result in the tree and flashes the receipt.
func (a *App) handleExtractDone(e *extractDoneEvent) {
	a.workspaceChanged()
	a.flash(extractReceipt(e.runs))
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
	var items []paletteItem
	for _, e := range entries {
		if p := filepath.Join(dir, e.Name()); !e.IsDir() && unpack.IsArchive(p) {
			items = append(items, paletteItem{label: e.Name(), run: func(app *App) { app.startExtract([]string{p}) }})
		}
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
	name := []rune(fileClipLabel(paths))
	if len(name) > maxLabelSuffix {
		name = append([]rune("…"), name[len(name)-maxLabelSuffix+1:]...)
	}
	return "Extract " + string(name)
}

// Compile-time check that extractDoneEvent really is a tcell.Event.
var _ tcell.Event = (*extractDoneEvent)(nil)
