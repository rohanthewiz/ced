// =============================================================================
// File: internal/app/gitlog_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Tests for the git log panel: the format parser, the geometry clamps,
// the single-occupancy bottom-strip contract, detail-row jump mapping,
// and the identity-preserving refresh — the pure logic against fixtures,
// the loaders against a real `git init`'d repo (skipped when git is
// absent, same policy as the other git tests).

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// TestParseGitLogCommits pins the tab-separated decode: all seven fields
// land, a tab INSIDE the subject survives (the subject is the trailing
// SplitN field), decorations pass through, the parent list becomes Merge
// (two parents is a merge; one, or none for a root commit, is not), and
// malformed lines are skipped rather than erroring — the best-effort
// read contract.
func TestParseGitLogCommits(t *testing.T) {
	out := []byte(strings.Join([]string{
		"aaaa\ta1\tAlice\t2 hours ago\tHEAD -> main, tag: v1\tp1 p2\tfix: the thing",
		"bbbb\tb2\tBob\t3 days ago\t\tp1\tsubject with\ttab inside",
		"cccc\tc3\tCy\t4 days ago\t\t\troot commit",
		"not-a-commit-line",
		"",
	}, "\n"))
	commits := parseGitLogCommits(out)
	if len(commits) != 3 {
		t.Fatalf("parsed %d commits, want 3", len(commits))
	}
	first := commits[0]
	if first.Hash != "aaaa" || first.Short != "a1" || first.Author != "Alice" ||
		first.When != "2 hours ago" || first.Refs != "HEAD -> main, tag: v1" ||
		first.Subject != "fix: the thing" || !first.Merge {
		t.Errorf("first commit fields wrong: %+v", first)
	}
	if commits[1].Subject != "subject with\ttab inside" {
		t.Errorf("tab inside subject not preserved: %q", commits[1].Subject)
	}
	if commits[1].Refs != "" {
		t.Errorf("undecorated commit should have empty Refs, got %q", commits[1].Refs)
	}
	if commits[1].Merge || commits[2].Merge {
		t.Errorf("one-parent / root commits read as merges: %+v, %+v", commits[1], commits[2])
	}
	if commits[2].Subject != "root commit" {
		t.Errorf("root commit's empty parent field shifted the subject: %q", commits[2].Subject)
	}
}

// TestLoadGitLogCommits_MarksMerges pins Merge against real git: the
// loader's %P field flags exactly the two --no-ff merges in the fixture.
func TestLoadGitLogCommits_MarksMerges(t *testing.T) {
	repo := cherryPickMergeRepo(t)
	// The merges live on topic and HEAD is main, so walk every ref.
	commits, _ := loadGitLogCommits(repo, gitLogScopeAll)
	var merges []string
	for _, c := range commits {
		if c.Merge {
			merges = append(merges, c.Subject)
		}
	}
	if strings.Join(merges, ",") != "merge main,merge side" {
		t.Errorf("merges = %v, want [merge main merge side]", merges)
	}
}

// TestGitLogListWidth pins the commit-list column clamps: auto mode is
// two fifths of the panel, the ceiling is whatever leaves the detail
// pane its reserve (so a wide terminal really can hand the list more
// room), and the list's own floor is applied last so it wins on a panel
// too narrow for both.
func TestGitLogListWidth(t *testing.T) {
	if got := gitLogListWidth(100, 0); got != 40 {
		t.Errorf("auto on 100 cols = %d, want 40 (two fifths)", got)
	}
	if got := gitLogListWidth(100, 5); got != gitLogMinListW {
		t.Errorf("tiny desired = %d, want floor %d", got, gitLogMinListW)
	}
	// The reserve, not a constant, is the ceiling: on 200 columns the
	// list may take everything the detail pane can spare.
	if want := 200 - gitLogMinDetailW - 3; gitLogListWidth(200, 190) != want {
		t.Errorf("huge desired = %d, want %d (detail reserve)",
			gitLogListWidth(200, 190), want)
	}
	// A panel too narrow for both: the floor is applied last and wins.
	if got := gitLogListWidth(60, 50); got != gitLogMinListW {
		t.Errorf("narrow-panel desired 50 = %d, want floor %d", got, gitLogMinListW)
	}
}

// TestMenuToggleGitLog_SingleOccupancy verifies the bottom strip stays
// single-occupancy in every direction: opening the log evicts the
// changes panel and a bottom-docked terminal, opening either of those
// evicts the log, and a non-repo project makes the toggle a silent
// no-op (the leader contract).
func TestMenuToggleGitLog_SingleOccupancy(t *testing.T) {
	a := newTestApp(t, t.TempDir())

	// Non-repo: the toggle must not open the panel.
	a.gitIsRepo = false
	a.menuToggleGitLog()
	if a.gitLog.open {
		t.Fatal("git log opened outside a repo")
	}

	a.gitIsRepo = true
	a.gitPanel.open = true
	a.term.open = true // bottom-docked, the terminal's default edge
	a.menuToggleGitLog()
	if !a.gitLog.open {
		t.Fatal("git log did not open in a repo")
	}
	if a.gitPanel.open || a.term.open {
		t.Errorf("bottom strip not single-occupancy: gitPanel=%v term=%v",
			a.gitPanel.open, a.term.open)
	}

	// The changes panel reclaims the strip from the log.
	a.menuToggleGitPanel()
	if a.gitLog.open || !a.gitPanel.open {
		t.Errorf("changes panel should evict the log: log=%v panel=%v",
			a.gitLog.open, a.gitPanel.open)
	}

	// A left-docked terminal does NOT compete for the bottom.
	a.gitPanel.open = false
	a.moveTool(toolTerminal, dockLeft)
	a.term.open = true
	a.menuToggleGitLog()
	if !a.gitLog.open || !a.term.open {
		t.Errorf("left-docked terminal should coexist: log=%v term=%v",
			a.gitLog.open, a.term.open)
	}
}

// TestGitLogToggleLabel pins the action-not-state label convention the
// menu row shares with every other toggle.
func TestGitLogToggleLabel(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if got := a.gitLogToggleLabel(); got != "Show git log" {
		t.Errorf("closed label = %q, want Show git log", got)
	}
	a.gitLog.open = true
	if got := a.gitLogToggleLabel(); got != "Hide git log" {
		t.Errorf("open label = %q, want Hide git log", got)
	}
}

// TestLoadGitLogCommits_RealRepo exercises the loader end-to-end:
// newest first, fields populated, HEAD's commit decorated, and no
// truncation flag on a short history. Non-repos yield nil (the
// best-effort contract).
func TestLoadGitLogCommits_RealRepo(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	writeCommit(t, repo, "f.txt", "one\n", "first commit")
	writeCommit(t, repo, "f.txt", "one\ntwo\n", "second commit")

	commits, truncated := loadGitLogCommits(repo, gitLogScopeHead)
	if truncated {
		t.Error("two commits reported as truncated")
	}
	if len(commits) != 2 {
		t.Fatalf("loaded %d commits, want 2", len(commits))
	}
	if commits[0].Subject != "second commit" || commits[1].Subject != "first commit" {
		t.Errorf("order wrong: %q then %q", commits[0].Subject, commits[1].Subject)
	}
	if commits[0].Refs == "" || !strings.Contains(commits[0].Refs, "main") {
		t.Errorf("HEAD commit should be decorated with main, got %q", commits[0].Refs)
	}
	if commits[0].Author != "Test User" {
		t.Errorf("author = %q, want Test User", commits[0].Author)
	}
	if len(commits[0].Hash) != 40 || commits[0].Short == "" {
		t.Errorf("hash fields wrong: %q / %q", commits[0].Hash, commits[0].Short)
	}

	if got, _ := loadGitLogCommits(t.TempDir(), gitLogScopeHead); got != nil {
		t.Errorf("non-repo should yield nil, got %d commits", len(got))
	}
}

// TestRefreshGitLogCommits_PreservesSelectionByHash pins the
// identity-preserving refresh: a new commit arriving on top must not
// steal the highlight from the commit the user is reading — the same
// rule the file tree and the changes panel follow.
func TestRefreshGitLogCommits_PreservesSelectionByHash(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	writeCommit(t, repo, "f.txt", "one\n", "first commit")
	writeCommit(t, repo, "f.txt", "one\ntwo\n", "second commit")

	a := newTestApp(t, repo)
	a.gitIsRepo = true
	a.gitLog.open = true
	a.refreshGitLogCommits()
	if len(a.gitLog.commits) != 2 {
		t.Fatalf("loaded %d commits, want 2", len(a.gitLog.commits))
	}
	a.gitLog.selected = 1 // "first commit"
	watched := a.gitLog.commits[1].Hash

	writeCommit(t, repo, "f.txt", "one\ntwo\nthree\n", "third commit")
	a.refreshGitLogCommits()
	if len(a.gitLog.commits) != 3 {
		t.Fatalf("after new commit: %d commits, want 3", len(a.gitLog.commits))
	}
	if got := a.gitLog.commits[a.gitLog.selected].Hash; got != watched {
		t.Errorf("selection moved to %q, want it pinned on %q", got, watched)
	}
}

// TestLoadGitLogDetail_RealRepo verifies one `git show` fetch carries
// all three layers the detail pane promises: the metadata header
// (fuller pretty), the per-file stat, and the patch itself.
func TestLoadGitLogDetail_RealRepo(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	writeCommit(t, repo, "f.txt", "one\n", "first commit")
	commits, _ := loadGitLogCommits(repo, gitLogScopeHead)
	if len(commits) != 1 {
		t.Fatalf("setup: %d commits", len(commits))
	}

	lines := loadGitLogDetail(t.Context(), repo, commits[0].Hash, false)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"commit ", "Author:", "CommitDate:", "f.txt | 1 +", "+one"} {
		if !strings.Contains(joined, want) {
			t.Errorf("detail missing %q:\n%s", want, joined)
		}
	}
}

// TestHandleGitLogShow_DropsStale pins the async staleness rule: a
// detail fetch landing after the user clicked to another commit is
// discarded instead of painting the wrong commit's patch.
func TestHandleGitLogShow_DropsStale(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{{Hash: "current"}, {Hash: "stale"}}
	a.gitLog.selected = 0

	a.handleGitLogShow(&gitLogShowEvent{when: time.Now(), hash: "stale", lines: []string{"old"}})
	if a.gitLog.detailLines != nil {
		t.Error("stale detail was stored")
	}
	a.handleGitLogShow(&gitLogShowEvent{when: time.Now(), hash: "current", lines: []string{"new"}})
	if len(a.gitLog.detailLines) != 1 || a.gitLog.detailHash != "current" {
		t.Errorf("fresh detail not stored: hash=%q lines=%v",
			a.gitLog.detailHash, a.gitLog.detailLines)
	}
}

// TestGitLogDetailTarget maps detail-pane rows to (file, line) across a
// multi-file `git show` document: metadata and stat rows have no
// target, hunk rows track the new-side counter, and a second file's
// "+++ b/" header retargets the walk — the behavior double-click
// jumping is built on.
func TestGitLogDetailTarget(t *testing.T) {
	lines := []string{
		"commit abcd (HEAD -> main)", // 0
		"Author:     Test User",      // 1
		"",                           // 2
		"    the subject",            // 3
		"",                           // 4
		" a.txt | 2 +-",              // 5
		"diff --git a/a.txt b/a.txt", // 6
		"--- a/a.txt",                // 7
		"+++ b/a.txt",                // 8
		"@@ -1,2 +1,3 @@",            // 9
		" ctx1",                      // 10
		"+added",                     // 11
		" ctx2",                      // 12
		"diff --git a/b.txt b/b.txt", // 13
		"--- a/b.txt",                // 14
		"+++ b/b.txt",                // 15
		"@@ -10,2 +20,2 @@",          // 16
		" c1",                        // 17
		"-del",                       // 18
		"+add2",                      // 19
	}
	for _, idx := range []int{0, 1, 3, 5, 6, 7, 8, 14, 15} {
		if _, _, ok := gitLogDetailTarget(lines, idx); ok {
			t.Errorf("row %d (%q) should have no target", idx, lines[idx])
		}
	}
	cases := []struct {
		idx  int
		file string
		line int
	}{
		{9, "a.txt", 0},   // hunk header → hunk start
		{10, "a.txt", 0},  // context line
		{11, "a.txt", 1},  // the added line
		{12, "a.txt", 2},  // context after the add
		{16, "b.txt", 19}, // second file's hunk at +20
		{17, "b.txt", 19},
		{19, "b.txt", 20}, // add after a deletion: deletion held the counter
	}
	for _, c := range cases {
		file, line, ok := gitLogDetailTarget(lines, c.idx)
		if !ok || file != c.file || line != c.line {
			t.Errorf("row %d (%q): got (%q, %d, %v), want (%q, %d, true)",
				c.idx, lines[c.idx], file, line, ok, c.file, c.line)
		}
	}
	if _, _, ok := gitLogDetailTarget(lines, 99); ok {
		t.Error("out-of-range row should have no target")
	}
}

// TestDiffNewPath: every way git spells the new side's name comes back as the
// name itself, the octal one of an unconfigured git included.
func TestDiffNewPath(t *testing.T) {
	for in, want := range map[string]string{
		"+++ b/a/x.go":                         "a/x.go",
		"+++ b/my file.txt\t":                  "my file.txt",
		"+++ b/資料/日本語.txt":                     "資料/日本語.txt",
		`+++ "b/q\"uote.txt"`:                  `q"uote.txt`,
		`+++ "b/\350\263\207\346\226\231.txt"`: "資料.txt",
		"+++ /dev/null":                        "",
		`+++ "b/broken`:                        "",
	} {
		if got := diffNewPath(in); got != want {
			t.Errorf("diffNewPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestGitLog_UnusualFileNames: with a real git, a commit's text shows the
// names of its files as they are, and a double-click on a changed line opens
// that file (N-175). Three names git treats specially: outside ASCII, with a
// space, with a quote.
func TestGitLog_UnusualFileNames(t *testing.T) {
	names := []string{"資料/日本語.txt", "my file.txt", `q"uote.txt`}
	repo := initRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "資料"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		writeFileT(t, filepath.Join(repo, n), "one\n")
	}
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "names")

	a := newTestApp(t, repo)
	a.gitLog.toplevel = a.rootDir
	a.gitLog.detailLines = loadGitLogDetail(t.Context(), a.rootDir, "HEAD", false)
	text := strings.Join(a.gitLog.detailLines, "\n")
	if !strings.Contains(text, "+++ b/資料/日本語.txt") || !strings.Contains(text, " 資料/日本語.txt") {
		t.Errorf("the name is not shown as it is:\n%s", text)
	}
	opened := map[string]bool{}
	for i, ln := range a.gitLog.detailLines {
		if ln == "+one" {
			a.gitLogJumpToDetailRow(i)
			rel, _ := filepath.Rel(a.rootDir, a.activeTabPtr().Path)
			opened[filepath.ToSlash(rel)] = a.activeTabPtr().Buffer.Lines[0] == "one"
		}
	}
	for _, n := range names {
		if !opened[n] {
			t.Errorf("%s was not opened; got %v", n, opened)
		}
	}
}

// TestGitLogPress_ButtonsAndDrags drives the header hit-testing: the
// rule outside the buttons starts the height drag, the divider column
// starts the width drag, Actions opens the verb picker, and ✕
// collapses — all through the shared btnRect geometry.
func TestGitLogPress_ButtonsAndDrags(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{{Hash: "aaaa", Short: "a1", Subject: "s"}}

	// The height-drag handle is the header rule OUTSIDE the buttons —
	// the left-anchored chain (Actions ▾ / ↑ push / ⌕ search) now runs
	// past px+30, so the sample point sits in the title band.
	px, py, _, _ := a.gitLogRect()
	if got := a.gitLogPress(px+40, py); got != "gitlog" {
		t.Errorf("header rule press = %q, want gitlog drag", got)
	}
	if got := a.gitLogPress(a.gitLogDividerX(), py+2); got != "gitlogdiv" {
		t.Errorf("divider press = %q, want gitlogdiv drag", got)
	}

	actions := a.gitLogActionsRect()
	if got := a.gitLogPress(actions.x+1, actions.y); got != "" {
		t.Errorf("actions press should not start a drag, got %q", got)
	}
	if m, ok := a.modal.(*paletteModal); !ok || !strings.Contains(m.title, "a1") {
		t.Fatalf("actions press did not open the commit picker: %T", a.modal)
	}
	a.closeModal()

	closeBtn := a.gitLogCloseRect()
	a.gitLogPress(closeBtn.x+1, closeBtn.y)
	if a.gitLog.open {
		t.Error("✕ press did not collapse the panel")
	}
}

// TestGitLogClick_SelectsCommit verifies a list-row click moves the
// highlight (and only in-range rows count), while a detail-pane single
// click stays inert — the double-click jump is the only detail gesture.
func TestGitLogClick_SelectsCommit(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{
		{Hash: "aaaa", Short: "a1"}, {Hash: "bbbb", Short: "b2"},
	}
	px, py, pw, _ := a.gitLogRect()
	a.gitLogClick(px+2, py+2) // second visible row
	if a.gitLog.selected != 1 {
		t.Errorf("selected = %d, want 1", a.gitLog.selected)
	}
	a.gitLogClick(px+2, py+10) // past the list
	if a.gitLog.selected != 1 {
		t.Errorf("out-of-range click moved selection to %d", a.gitLog.selected)
	}
	a.gitLogClick(px+a.gitLogListW(pw)+2, py+1) // detail pane, single click
	if a.gitLog.selected != 1 {
		t.Errorf("detail click moved selection to %d", a.gitLog.selected)
	}
}

// TestDrawGitLog_Smoke renders the whole panel to the simulation screen
// and checks the header (title, Actions ▾, ⧉ hash, ⟳, ✕) and a commit
// row landed — the full paint path at once, per the UI-test convention.
func TestDrawGitLog_Smoke(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{
		{Hash: "aaaa", Short: "abc1234", Author: "Alice", When: "2 hours ago",
			Refs: "HEAD -> main", Subject: "fix: the thing"},
	}
	a.gitLog.detailLines = []string{"commit aaaa", "+added line"}
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()

	cells, w, _ := scr.GetContents()
	rowText := func(y int) string {
		var b strings.Builder
		for x := 0; x < w; x++ {
			c := cells[y*w+x]
			if len(c.Runes) > 0 {
				b.WriteRune(c.Runes[0])
			}
		}
		return b.String()
	}
	_, py, _, _ := a.gitLogRect()
	header := rowText(py)
	for _, want := range []string{"Actions ▾", "Git log · 1 commit", "⧉ hash", "⟳", "✕"} {
		if !strings.Contains(header, want) {
			t.Errorf("header row = %q, missing %q", header, want)
		}
	}
	body := rowText(py + 1)
	for _, want := range []string{"●", "abc1234", "fix: the thing", "commit aaaa"} {
		if !strings.Contains(body, want) {
			t.Errorf("first body row = %q, missing %q", body, want)
		}
	}
}

// writeCommit writes content to name under repo and commits it — the
// two-line fixture helper every real-repo test here shares.
func writeCommit(t *testing.T, repo, name, content, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", msg)
}

// TestGitLogDividerHit_ThreeColumnGrabZone pins the log seam's grab
// zone as the changes panel's: the divider column plus one cell each
// side, so the handle is findable with a mouse.
func TestGitLogDividerHit_ThreeColumnGrabZone(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitLog.open = true
	divX := a.gitLogDividerX()
	for _, dx := range []int{-1, 0, 1} {
		if !a.gitLogDividerHit(divX + dx) {
			t.Errorf("column divX%+d should be inside the grab zone", dx)
		}
	}
	for _, dx := range []int{-2, 2} {
		if a.gitLogDividerHit(divX + dx) {
			t.Errorf("column divX%+d should be outside the grab zone", dx)
		}
	}
	// Closed, there is no seam at all — no column may claim the drag.
	a.gitLog.open = false
	if a.gitLogDividerHit(divX) || a.gitLogDividerHit(-1) {
		t.Error("a closed log panel should own no grab zone")
	}
}

// TestHandleGitLogShow_DropsTheOtherWhitespaceSetting: a `git show`
// asked before the whitespace switch flipped is stale, like one for a
// commit the user has clicked away from.
func TestHandleGitLogShow_DropsTheOtherWhitespaceSetting(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{{Hash: "h1", Short: "h1"}}
	a.diffIgnoreWS = true
	a.handleGitLogShow(&gitLogShowEvent{when: time.Now(), hash: "h1", lines: []string{"old"}, ws: false})
	if a.gitLog.detailLines != nil {
		t.Fatal("stale whitespace answer installed")
	}
	a.handleGitLogShow(&gitLogShowEvent{when: time.Now(), hash: "h1", lines: []string{"new"}, ws: true})
	if len(a.gitLog.detailLines) != 1 || a.gitLog.detailLines[0] != "new" {
		t.Fatalf("detail = %v", a.gitLog.detailLines)
	}
}

// TestGitLogToolbar_DrawAndClickAgree: the log header carries the diff
// toolbar between its two button chains, painted where the router finds
// it; the ▼ button steps the detail pane.
func TestGitLogToolbar_DrawAndClickAgree(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{{Hash: "h1", Short: "h1"}}
	a.gitLog.detailLines = []string{"commit h1", "", "@@ -1 +1 @@", "-a", "+b"}
	a.draw()
	btns := a.gitLogToolbar()
	if len(btns) == 0 {
		t.Fatal("no toolbar on a 120-column log")
	}
	search := a.gitLogSearchRect()
	if btns[0].rect.x <= search.x+search.w || btns[len(btns)-1].rect.x >= a.gitLogCopyRect().x {
		t.Fatalf("toolbar %+v overlaps the header chains", btns)
	}
	for _, b := range btns {
		if got := screenRow(t, a, b.rect.y, b.rect.x, b.rect.w); got != diffToolLabel(b.kind) {
			t.Fatalf("drawn %q, want %q", got, diffToolLabel(b.kind))
		}
	}
	next := btns[1]
	a.gitLogPress(next.rect.x, next.rect.y)
	if a.gitLog.pane.cur != 0 || a.statusMsg != "Change 1 of 1" {
		t.Fatalf("▼: cur=%d flash=%q", a.gitLog.pane.cur, a.statusMsg)
	}
}

// gitLogSelFixture is a git log with one commit and a small detail
// loaded, drawn once so the panel's geometry is settled — the shared
// setup for the detail-selection tests.
func gitLogSelFixture(t *testing.T) *App {
	t.Helper()
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{{Hash: "h1", Short: "h1", Subject: "s"}}
	a.gitLog.detailHash = "h1"
	a.gitLog.detailLines = []string{"commit h1", "Author: A", "", "    update bi jobs", "@@ -1 +1 @@", "-a", "+b"}
	a.draw()
	return a
}

// TestGitLogSelection_DragCopiesOnRelease drives the real mouse path:
// a press on the detail text, a held-button motion, then the release —
// which copies the dragged text to the clipboard and keeps the
// highlight up. The panel captures the mouse, so without this the
// detail could not be copied at all (the reported bug).
func TestGitLogSelection_DragCopiesOnRelease(t *testing.T) {
	a := gitLogSelFixture(t)
	d := a.gitLogDetailPaint()
	a.handleMouse(tcell.NewEventMouse(d.x+4, d.y+3, tcell.Button1, tcell.ModNone)) // "update…"
	if a.dragMode != "gitlogsel" {
		t.Fatalf("press on the detail started drag %q, want gitlogsel", a.dragMode)
	}
	a.handleMouse(tcell.NewEventMouse(d.x+2, d.y+5, tcell.Button1, tcell.ModNone)) // "-a", whole
	a.handleMouse(tcell.NewEventMouse(d.x+2, d.y+5, tcell.ButtonNone, tcell.ModNone))
	if want := "update bi jobs\n@@ -1 +1 @@\n-a"; a.clipBuf != want {
		t.Fatalf("clipboard = %q, want %q", a.clipBuf, want)
	}
	if a.statusMsg != "3 lines copied" {
		t.Errorf("flash = %q, want \"3 lines copied\"", a.statusMsg)
	}
	if !a.gitLogHasSelection() {
		t.Error("the highlight did not survive the release")
	}
}

// TestGitLogSelection_PlainClickCopiesNothing: an ordinary click in the
// detail (press + release, no drag) must not touch the clipboard or
// flash — copy-on-release only fires for a real selection.
func TestGitLogSelection_PlainClickCopiesNothing(t *testing.T) {
	a := gitLogSelFixture(t)
	a.clipBuf = "keep"
	d := a.gitLogDetailPaint()
	a.handleMouse(tcell.NewEventMouse(d.x+4, d.y+3, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(d.x+4, d.y+3, tcell.ButtonNone, tcell.ModNone))
	if a.clipBuf != "keep" || a.statusMsg != "" {
		t.Fatalf("plain click: clipboard %q, flash %q", a.clipBuf, a.statusMsg)
	}
}

// TestGitLogSelection_EscAndOutsidePressClear: the highlight goes with
// Esc (a side effect — the key still reaches the leader) and with a
// press outside the panel, so a later ⌘C answers for the editor.
func TestGitLogSelection_EscAndOutsidePressClear(t *testing.T) {
	a := gitLogSelFixture(t)
	d := a.gitLogDetailPaint()
	sel := func() {
		a.gitLogSelStart(d.x, d.y)
		a.gitLogSelDrag(d.x+4, d.y)
	}
	sel()
	a.handleKey(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
	if a.gitLogHasSelection() {
		t.Error("Esc kept the selection")
	}
	sel()
	_, py, _, _ := a.gitLogRect()
	a.handleMouse(tcell.NewEventMouse(a.width/2, py-3, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(a.width/2, py-3, tcell.ButtonNone, tcell.ModNone))
	if a.gitLogHasSelection() {
		t.Error("a press outside the panel kept the selection")
	}
}

// TestGitLogSelection_CmdCCopiesTheSelection: ⌘C with a live detail
// selection copies IT — falling through to cmdCopy would replace the
// text the release just copied with the active file's path.
func TestGitLogSelection_CmdCCopiesTheSelection(t *testing.T) {
	a := gitLogSelFixture(t)
	d := a.gitLogDetailPaint()
	a.gitLogSelStart(d.x, d.y)
	a.gitLogSelDrag(d.x+6, d.y) // "commit"
	a.clipBuf = ""
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModMeta))
	if a.clipBuf != "commit" {
		t.Fatalf("⌘C copied %q, want \"commit\"", a.clipBuf)
	}
}

// holdLogReads opens a git log of n made-up commits and routes its `git show`
// reads to the returned channel, so a test sees each one start (heldRead,
// gitpaneldiff_test.go). A cancelled one answers as the real loader does: that
// the commit can't be loaded.
func holdLogReads(t *testing.T, n int) (*App, chan *heldRead) {
	t.Helper()
	a := newTestApp(t, t.TempDir())
	started := make(chan *heldRead, 64)
	prev := gitLogDetailLoad
	t.Cleanup(func() { gitLogDetailLoad = prev })
	gitLogDetailLoad = func(ctx context.Context, _, hash string, _ bool) []string {
		r := &heldRead{path: hash, ctx: ctx, answer: make(chan []string, 1)}
		started <- r
		select {
		case lines := <-r.answer:
			return lines
		case <-ctx.Done():
			return []string{"(unable to load commit " + hash + ")"}
		}
	}
	a.gitLog.open = true
	for i := range n {
		a.gitLog.commits = append(a.gitLog.commits, gitLogCommit{Hash: "h" + itoa(i)})
	}
	return a, started
}

// TestRequestGitLogDetail_HeldArrowReadsOnlyTheEnds is N-204: Down held in the
// log's filter box reads the first commit and the one it stops on, never two at a
// time, and what the cancelled read answers never reaches the pane.
func TestRequestGitLogDetail_HeldArrowReadsOnlyTheEnds(t *testing.T) {
	a, started := holdLogReads(t, 10)
	a.gitLog.filter.open, a.gitLog.filter.focused = true, true
	a.gitLog.detailHash, a.gitLog.detailLines = "h0", []string{"commit h0"}
	down := func() { a.handleEvent(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)) }
	down()
	first := nextRead(t, a, started)
	for range 8 {
		down()
	}
	if first.ctx.Err() == nil {
		t.Fatal("the read of the commit left behind is still running")
	}
	if len(started) != 0 {
		t.Fatal("a second read started before the first had landed")
	}

	last := nextRead(t, a, started)
	if last.path != "h9" {
		t.Fatalf("read %s, want the commit the highlight is on, h9", last.path)
	}
	if a.gitLog.detailHash != "h0" || a.gitLog.detailLines[0] != "commit h0" {
		t.Fatalf("a cancelled read reached the pane: %q %v", a.gitLog.detailHash, a.gitLog.detailLines)
	}
	last.answer <- []string{"commit h9"}
	pumpAppEvents(t, a, func() bool { return a.gitLog.detailHash == "h9" })
	if a.gitLog.reads.cur != nil || len(started) != 0 {
		t.Fatal("still reading after the last answer")
	}
}

// TestRequestGitLogDetail_ReloadOwesNothing: the tick reloads the list and asks
// again for a commit whose read is still out. That neither ends the read nor adds
// another after it, since a commit doesn't change.
func TestRequestGitLogDetail_ReloadOwesNothing(t *testing.T) {
	a, started := holdLogReads(t, 2)
	a.gitLogSelect(1)
	read := nextRead(t, a, started)
	a.applyGitLogCommits(a.gitLog.commits, false)
	if read.ctx.Err() != nil {
		t.Fatal("a reload cancelled the read of the same commit")
	}
	read.answer <- []string{"commit h1"}
	pumpAppEvents(t, a, func() bool { return a.gitLog.detailHash == "h1" })
	if a.gitLog.reads.cur != nil || len(started) != 0 {
		t.Fatal("the same commit was read twice")
	}
}

// TestRequestGitLogDetail_WhitespaceSwitch: the switch asks for the same commit
// with another patch, so that one is read again.
func TestRequestGitLogDetail_WhitespaceSwitch(t *testing.T) {
	a, started := holdLogReads(t, 2)
	a.gitLogSelect(1)
	first := nextRead(t, a, started)
	a.setDiffIgnoreWS(true)
	if first.ctx.Err() == nil {
		t.Fatal("the read with the old whitespace setting goes on")
	}
	nextRead(t, a, started).answer <- []string{"commit h1, -w"}
	pumpAppEvents(t, a, func() bool { return len(a.gitLog.detailLines) > 0 })
	if got := a.gitLog.detailLines[0]; got != "commit h1, -w" {
		t.Fatalf("detail = %q", got)
	}
}

// TestLandGitLogDetail_ClosedPanelAsksNothing: a panel closed with another read
// owed starts none.
func TestLandGitLogDetail_ClosedPanelAsksNothing(t *testing.T) {
	a, started := holdLogReads(t, 3)
	a.gitLogSelect(1)
	nextRead(t, a, started)
	a.gitLogSelect(2)
	a.gitLog.open = false
	pumpAppEvents(t, a, func() bool { return a.gitLog.reads.cur == nil })
	if len(started) != 0 {
		t.Fatal("a closed panel asked git for a commit")
	}
}
