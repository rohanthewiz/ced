// =============================================================================
// File: internal/app/gitpaneldiff.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// gitpaneldiff.go decides WHEN the git panel asks git for the highlighted
// file's diff. What it asks is loadGitPanelDiff, and what becomes of the
// answer is handleGitPanelDiff (both in gitpanel.go).
//
// Every move of the highlight wants a diff: an arrow, the survey's `n`, the
// wheel, a click. Each used to start its own read, and an answer for a row
// already left was dropped only when it arrived. With an arrow held down that
// is thirty reads a second, two git commands each. Where git answers between two
// key repeats nothing piles up (60,000 files did not do it), but with a git
// taking 150ms a command, ten were running at once (N-203).
//
// So ONE READ IS IN FLIGHT, and what the highlight passes meanwhile is never
// asked about:
//
//	↓ a.go ─▶ read a.go ──────✗ cancelled ─▶ lands: dropped, read d.go ─▶ shown
//	↓ b.go ────────────▶ left a.go: cancel it, ask again when it lands
//	↓ c.go ────────────▶ (already asked)
//	↓ d.go ────────────▶ (already asked)
//
// Design choices:
//
//   - A READ THAT WAS LEFT IS CANCELLED, not waited for. Waiting would put a
//     small file's diff behind the slow one the user just stepped off, which
//     separate reads never did. It is a read, so ending it leaves nothing half
//     done (gitexec.go).
//   - THE NEXT READ WAITS FOR THE CANCELLED ONE TO LAND, a few milliseconds.
//     Starting it at once would be simpler, but then only the kills would bound
//     how many run, and a held key would again start one for every row.
//   - A REFRESH OF THE SAME FILE CANCELS NOTHING. The tick asks every ten
//     seconds; if that ended the read under way, a diff slower than the tick
//     would never be shown. Its answer is shown, and one more read follows,
//     since the file may have changed after git looked at it.
//   - THE NEXT READ IS FOR THE HIGHLIGHT AS IT IS THEN, not for the row that
//     asked. Rows between the two are what this file exists to skip.
//   - A LOST ANSWER can't wedge it: past gitPanelReadStale the read is taken for
//     lost and the next request starts another (gitsnapshot.go's rule).

package app

import (
	"context"
	"time"

	"github.com/rohanthewiz/ced/internal/crash"
)

// gitPanelReadStale is how long a read may be out before a new request stops
// waiting for it. A cancelled read is back at once, so this is for an answer
// that was dropped on the way, or a git no signal can end (a dead network
// mount). A read that is only slow is not harmed: its answer still counts when
// it comes.
const gitPanelReadStale = 30 * time.Second

// gitPanelDiffLoad is loadGitPanelDiff behind a seam, so a test can hold a read
// open. Read on the main loop only, at launch.
var gitPanelDiffLoad = loadGitPanelDiff

// gitPanelRead is one read of a file's diff, from its launch to its answer. The
// event brings the pointer back, so "is this the read in flight?" is a compare.
// Main loop only; the goroutine is given copies and never looks inside.
type gitPanelRead struct {
	path      string
	ws        bool // asked with -w
	startedAt time.Time
	cancel    context.CancelFunc
	// again asks for one more read when this one lands.
	again bool
	// left is set when the highlight (or the whitespace switch) moved on and the
	// read was cancelled. Its answer is dropped even if the highlight has come
	// back to the file since: a git ended half way reads as "no changes".
	left bool
}

// requestGitPanelDiff asks for the diff of f, the highlighted file. The read runs
// on a goroutine and comes back as a gitPanelDiffEvent; with one already in
// flight, this only notes that another is wanted (see the file header).
func (a *App) requestGitPanelDiff(f gitPanelFile) {
	if a.screen == nil || a.rootDir == "" {
		return
	}
	if r := a.gitPanel.read; r != nil && time.Since(r.startedAt) < gitPanelReadStale {
		r.again = true
		if r.path != f.Path || r.ws != a.diffIgnoreWS {
			r.left = true
			r.cancel()
		}
		return
	}
	a.launchGitPanelDiff(f)
}

// launchGitPanelDiff starts the read. Its context descends from the one App.Close
// cancels, so leaving the row and leaving the editor end it the same way.
func (a *App) launchGitPanelDiff(f gitPanelFile) {
	ctx, cancel := context.WithCancel(gitReadLife())
	r := &gitPanelRead{path: f.Path, ws: a.diffIgnoreWS, startedAt: time.Now(), cancel: cancel}
	a.gitPanel.read = r
	scr, root, ws, load := a.screen, a.rootDir, a.diffIgnoreWS, gitPanelDiffLoad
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
	current := e.read == a.gitPanel.read
	if current {
		a.gitPanel.read = nil
	}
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
