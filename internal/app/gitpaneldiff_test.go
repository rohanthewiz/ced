// =============================================================================
// File: internal/app/gitpaneldiff_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// heldRead is one read a test keeps open: it ends when the test answers it or
// when ced cancels it, like the git it stands for.
type heldRead struct {
	path   string
	ctx    context.Context
	answer chan []string
}

// holdPanelReads puts an open git panel over n made-up files and routes its diff
// reads to the returned channel, so a test sees each one start.
func holdPanelReads(t *testing.T, n int) (*App, chan *heldRead) {
	t.Helper()
	a := newTestApp(t, t.TempDir())
	started := make(chan *heldRead, 64)
	prev := gitPanelDiffLoad
	t.Cleanup(func() { gitPanelDiffLoad = prev })
	gitPanelDiffLoad = func(ctx context.Context, _ string, f gitPanelFile, _ bool) ([]string, diffSide) {
		r := &heldRead{path: f.Path, ctx: ctx, answer: make(chan []string, 1)}
		started <- r
		select {
		case lines := <-r.answer:
			return lines, sideUnstaged
		case <-ctx.Done():
			return nil, sideNone
		}
	}
	a.gitPanel.open = true
	for i := range n {
		name := string(rune('a'+i)) + ".txt"
		a.gitPanel.files = append(a.gitPanel.files, gitPanelFile{Path: filepath.Join(a.rootDir, name), Rel: name, Code: " M"})
	}
	return a, started
}

// nextRead waits for a read to start, handling ced's events meanwhile.
func nextRead(t *testing.T, a *App, started chan *heldRead) *heldRead {
	t.Helper()
	pumpAppEvents(t, a, func() bool { return len(started) > 0 })
	return <-started
}

// TestRequestGitPanelDiff_HeldArrowReadsOnlyTheEnds is N-203: an arrow held down
// over ten files reads the first and the one it stops on, never two at a time,
// and the slow first read is ended rather than waited for.
func TestRequestGitPanelDiff_HeldArrowReadsOnlyTheEnds(t *testing.T) {
	a, started := holdPanelReads(t, 10)
	a.gitPanelSelect(0)
	first := nextRead(t, a, started)
	for i := 1; i < 10; i++ {
		a.gitPanelMoveTo(i)
	}
	if first.ctx.Err() == nil {
		t.Fatal("the read of the row left behind is still running")
	}
	if len(started) != 0 {
		t.Fatal("a second read started before the first had landed")
	}

	last := nextRead(t, a, started) // nothing answered `first`: the cancel did
	if want := a.gitPanel.files[9].Path; last.path != want {
		t.Fatalf("read %s, want the row the highlight is on, %s", last.path, want)
	}
	last.answer <- []string{"+last"}
	pumpAppEvents(t, a, func() bool { return a.gitPanel.diffPath == last.path })
	if a.gitPanel.reads.cur != nil || len(started) != 0 {
		t.Fatalf("still reading after the last answer: %+v, %d started", a.gitPanel.reads.cur, len(started))
	}
}

// TestRequestGitPanelDiff_RefreshLetsTheReadFinish: the tick asking again for the
// same file must not end the read under way, or a diff slower than the tick would
// never be shown. Its answer lands, and one more read follows however many asked.
func TestRequestGitPanelDiff_RefreshLetsTheReadFinish(t *testing.T) {
	a, started := holdPanelReads(t, 2)
	a.gitPanelSelect(0)
	first := nextRead(t, a, started)
	for range 3 {
		a.setGitPanelFiles(a.gitPanel.files)
	}
	if first.ctx.Err() != nil {
		t.Fatal("a refresh of the same file cancelled its read")
	}
	first.answer <- []string{"+old"}
	again := nextRead(t, a, started)
	if len(a.gitPanel.diffLines) != 1 || a.gitPanel.diffLines[0] != "+old" {
		t.Fatalf("the finished read wasn't shown: %v", a.gitPanel.diffLines)
	}
	again.answer <- []string{"+new"}
	pumpAppEvents(t, a, func() bool { return a.gitPanel.reads.cur == nil })
	if a.gitPanel.diffLines[0] != "+new" || len(started) != 0 {
		t.Fatalf("diff = %v, %d more reads", a.gitPanel.diffLines, len(started))
	}
}

// TestRequestGitPanelDiff_ThereAndBack: down and up again before the first read
// lands. The cancelled read is for the highlighted file, but it was cut short, so
// showing it would say "no changes" about a file that has some.
func TestRequestGitPanelDiff_ThereAndBack(t *testing.T) {
	a, started := holdPanelReads(t, 2)
	a.gitPanel.diffLines = []string{"+before"}
	a.gitPanelSelect(0)
	nextRead(t, a, started)
	a.gitPanelMoveTo(1)
	a.gitPanelMoveTo(0)
	again := nextRead(t, a, started)
	if again.path != a.gitPanel.files[0].Path {
		t.Fatalf("read %s, want the highlighted file", again.path)
	}
	if len(a.gitPanel.diffLines) != 1 || a.gitPanel.diffLines[0] != "+before" {
		t.Fatalf("a cancelled read reached the pane: %v", a.gitPanel.diffLines)
	}
	again.answer <- []string{"+fresh"}
	pumpAppEvents(t, a, func() bool { return a.gitPanel.diffPath == again.path })
}

// TestRequestGitPanelDiff_WhitespaceSwitch: the switch asks another question about
// the same file, so the read under way is as useless as one for another file.
func TestRequestGitPanelDiff_WhitespaceSwitch(t *testing.T) {
	a, started := holdPanelReads(t, 1)
	a.gitPanelSelect(0)
	first := nextRead(t, a, started)
	a.setDiffIgnoreWS(true)
	if first.ctx.Err() == nil {
		t.Fatal("the read with the old whitespace setting goes on")
	}
	nextRead(t, a, started).answer <- []string{"+x"}
	pumpAppEvents(t, a, func() bool { return a.gitPanel.diffWS })
}

// TestLandGitPanelDiff_ClosedPanelAsksNothing: a panel closed with another read
// owed starts none, and reading works again once it is opened.
func TestLandGitPanelDiff_ClosedPanelAsksNothing(t *testing.T) {
	a, started := holdPanelReads(t, 2)
	a.gitPanelSelect(0)
	nextRead(t, a, started)
	a.gitPanelMoveTo(1)
	a.gitPanel.open = false
	pumpAppEvents(t, a, func() bool { return a.gitPanel.reads.cur == nil })
	if len(started) != 0 {
		t.Fatal("a closed panel asked git for a diff")
	}
	a.gitPanel.open = true
	a.gitPanelSelect(1)
	nextRead(t, a, started).answer <- nil
	pumpAppEvents(t, a, func() bool { return a.gitPanel.reads.cur == nil })
}

// TestRequestGitPanelDiff_LostAnswerDoesNotWedge: a read out for longer than
// paneReadStale no longer holds the next one back, and if its answer does
// come it doesn't end the count of the one that took its place.
func TestRequestGitPanelDiff_LostAnswerDoesNotWedge(t *testing.T) {
	a, started := holdPanelReads(t, 1)
	a.gitPanelSelect(0)
	lost := nextRead(t, a, started)
	a.gitPanel.reads.cur.startedAt = time.Now().Add(-2 * paneReadStale)
	a.gitPanelSelect(0)
	second := nextRead(t, a, started)
	current := a.gitPanel.reads.cur
	lost.answer <- []string{"+late"}
	pumpAppEvents(t, a, func() bool { return a.gitPanel.diffPath == lost.path })
	if a.gitPanel.reads.cur != current {
		t.Fatal("the late answer ended the newer read's turn")
	}
	second.answer <- []string{"+x"}
	pumpAppEvents(t, a, func() bool { return a.gitPanel.reads.cur == nil })
}

// TestLoadGitPanelDiff_Cancelled: a read nobody wants stops at once, the untracked
// file's own content included, which no git command stands in front of.
func TestLoadGitPanelDiff_Cancelled(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, _ := panelRepo(t)
	fresh := filepath.Join(repo, "fresh.txt")
	writeFileT(t, fresh, "new\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if lines, _ := loadGitPanelDiff(ctx, repo, gitPanelFile{Path: fresh, Rel: "fresh.txt", Code: "??"}, false); lines != nil {
		t.Fatalf("a cancelled read answered: %v", lines)
	}
}
