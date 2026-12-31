// =============================================================================
// File: internal/app/gitpaneldiff.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// gitpaneldiff.go decides WHEN the git panel asks git for the highlighted
// file's diff: one read at a time, by paneread.go's rules. What it asks is
// loadGitPanelDiff, and what becomes of the answer is handleGitPanelDiff (both in
// gitpanel.go).
//
// A refresh of the file already being read is owed one more read, unlike in the
// git log: the file may have changed after git looked at it.

package app

import (
	"time"

	"github.com/rohanthewiz/ced/internal/crash"
)

// gitPanelDiffLoad is loadGitPanelDiff behind a seam, so a test can hold a read
// open. Read on the main loop only, at launch.
var gitPanelDiffLoad = loadGitPanelDiff

// requestGitPanelDiff asks for the diff of f, the highlighted file. The read runs
// on a goroutine and comes back as a gitPanelDiffEvent; with one already in
// flight, this only notes that another is wanted.
func (a *App) requestGitPanelDiff(f gitPanelFile) {
	if a.screen == nil || a.rootDir == "" {
		return
	}
	ws := a.diffIgnoreWS
	if a.gitPanel.reads.busy(f.Path, ws) {
		return
	}
	r, ctx := a.gitPanel.reads.begin(f.Path, ws)
	scr, root, load, cancel := a.screen, a.rootDir, gitPanelDiffLoad, r.cancel
	go func() {
		defer crash.Recover()
		defer cancel()
		lines, side := load(ctx, root, f, ws)
		postResult(scr, &gitPanelDiffEvent{when: time.Now(), path: f.Path, lines: lines, side: side, ws: ws, read: r})
	}()
}

// landGitPanelDiff takes a finished read: its answer goes to the pane unless the
// read was left, and the read that was asked for meanwhile starts now. A panel
// closed since then asks nothing; opening it does.
func (a *App) landGitPanelDiff(e *gitPanelDiffEvent) {
	current := a.gitPanel.reads.land(e.read)
	if !e.read.left {
		a.handleGitPanelDiff(e)
	}
	if !current || !e.read.again || !a.gitPanel.open {
		return
	}
	if f, ok := a.gitPanelSelectedFile(); ok {
		a.requestGitPanelDiff(f)
	}
}
