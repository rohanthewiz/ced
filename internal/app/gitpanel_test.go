// =============================================================================
// File: internal/app/gitpanel_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-09
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// panelRepo builds a repo with one committed file, returning both
// paths — the shared fixture most panel tests start from.
func panelRepo(t *testing.T) (repo, file string) {
	t.Helper()
	repo = initRepo(t)
	file = filepath.Join(repo, "f.txt")
	writeFileT(t, file, "one\ntwo\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "init")
	return repo, file
}

// TestMenuToggleGitPanel pins the toggle contract: opening loads the
// changed-file list immediately (not on the next tick), collapsing
// keeps state, and the menu label flips with the panel.
func TestMenuToggleGitPanel(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, file := panelRepo(t)
	writeFileT(t, file, "one\nCHANGED\n")

	a := newTestApp(t, repo)
	a.refreshGitStatus()
	if a.gitPanelToggleLabel() != "Show git panel" {
		t.Fatalf("label = %q", a.gitPanelToggleLabel())
	}

	a.menuToggleGitPanel()
	if !a.gitPanel.open {
		t.Fatal("toggle should open the panel")
	}
	if len(a.gitPanel.files) != 1 || a.gitPanel.files[0].Rel != "f.txt" {
		t.Fatalf("panel files = %+v, want f.txt", a.gitPanel.files)
	}
	if a.gitPanelToggleLabel() != "Hide git panel" {
		t.Fatalf("open label = %q", a.gitPanelToggleLabel())
	}

	a.menuToggleGitPanel()
	if a.gitPanel.open {
		t.Fatal("second toggle should collapse")
	}
}

// TestEditorRect_ShrinksForGitPanel pins the layout contract: the
// panel's rows come out of the editor, and the panel sits directly
// above the status bar (above the find bar too when that's open).
func TestEditorRect_ShrinksForGitPanel(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	_, _, _, hBefore := a.editorRect()

	a.gitPanel.open = true
	_, _, _, hAfter := a.editorRect()
	if hAfter != hBefore-a.gitPanelHeight() {
		t.Fatalf("editor h = %d, want %d", hAfter, hBefore-a.gitPanelHeight())
	}

	_, py, _, ph := a.gitPanelRect()
	if py+ph != a.height-1 {
		t.Fatalf("panel bottom = %d, want flush against status bar at %d", py+ph, a.height-1)
	}

	// The find bar now sits ABOVE the bottom dock rather than below it —
	// it is about the file in front of you, so it hugs the editor — which
	// means the panel stays flush against the status bar and the bar
	// comes out of the EDITOR's rows instead.
	a.findOpen = true
	_, py, _, ph = a.gitPanelRect()
	if py+ph != a.height-1 {
		t.Fatalf("with find bar: panel bottom = %d, want it still flush at %d", py+ph, a.height-1)
	}
	_, _, _, hFind := a.editorRect()
	if hFind != hAfter-findBarHeight {
		t.Fatalf("editor h with find bar = %d, want %d", hFind, hAfter-findBarHeight)
	}
}

// TestLoadGitStatusFiles_CodesAndScope verifies the list parse: codes
// survive, renames keep the new path, and entries outside the
// editor's root are filtered even when the repo is bigger.
func TestLoadGitStatusFiles_CodesAndScope(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFileT(t, filepath.Join(repo, "outside.txt"), "x\n")
	writeFileT(t, filepath.Join(sub, "tracked.txt"), "x\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "init")

	writeFileT(t, filepath.Join(repo, "outside.txt"), "changed\n") // outside sub
	writeFileT(t, filepath.Join(sub, "tracked.txt"), "changed\n")  // modified
	writeFileT(t, filepath.Join(sub, "brand-new.txt"), "fresh\n")  // untracked

	files := loadGitStatusFiles(sub)
	if len(files) != 2 {
		t.Fatalf("files = %+v, want 2 entries scoped to sub/", files)
	}
	byRel := map[string]gitPanelFile{}
	for _, f := range files {
		byRel[f.Rel] = f
	}
	if f, ok := byRel["tracked.txt"]; !ok || strings.TrimSpace(f.Code) != "M" {
		t.Fatalf("tracked.txt = %+v, want code M", byRel)
	}
	if f, ok := byRel["brand-new.txt"]; !ok || f.Code != "??" {
		t.Fatalf("brand-new.txt = %+v, want code ??", byRel)
	}

	if got := loadGitStatusFiles(t.TempDir()); got != nil {
		t.Fatalf("non-repo = %+v, want nil", got)
	}
}

// TestGitPanelFilesFrom_ScopeLabelsAndRenames pins the row builder the
// snapshot and loadGitStatusFiles share: entries outside rootDir are
// dropped, labels are rootDir-relative, a rename is listed under its NEW
// path, and the code is passed through verbatim.
func TestGitPanelFilesFrom_ScopeLabelsAndRenames(t *testing.T) {
	entries := []porcelainEntry{
		{XY: " M", Path: "sub/a.txt"},
		{XY: "R ", Path: "sub/new.txt", Orig: "sub/old.txt"},
		{XY: " M", Path: "outside.txt"},
		{XY: "??", Path: ""},
	}
	got := gitPanelFilesFrom(entries, "/repo", "/repo/sub")
	want := []gitPanelFile{
		{Path: "/repo/sub/a.txt", Rel: "a.txt", Code: " M"},
		{Path: "/repo/sub/new.txt", Rel: "new.txt", Code: "R "},
	}
	if len(got) != len(want) {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if gitPanelFilesFrom(nil, "/repo", "/repo") != nil {
		t.Error("no entries should build no rows (nil)")
	}
}

// TestLoadGitPanelDiff_ModifiedAndUntracked exercises the two fetch
// paths: a tracked edit produces a real unified diff, and an untracked
// file falls back to synthesized all-added lines.
func TestLoadGitPanelDiff_ModifiedAndUntracked(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, file := panelRepo(t)
	writeFileT(t, file, "one\nCHANGED\n")

	lines, side := loadGitPanelDiff(t.Context(), repo, gitPanelFile{Path: file, Rel: "f.txt", Code: " M"}, false)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "-two") || !strings.Contains(joined, "+CHANGED") {
		t.Fatalf("diff missing change lines:\n%s", joined)
	}
	// An unstaged edit came from `git diff` alone, so it is addressable
	// by the hunk verbs and carries no section marker.
	if side != sideUnstaged {
		t.Fatalf("side = %v, want sideUnstaged", side)
	}
	if strings.Contains(joined, gitPanelStagedMarker) || strings.Contains(joined, gitPanelUnstagedMarker) {
		t.Fatalf("one-sided diff should carry no section marker:\n%s", joined)
	}

	newFile := filepath.Join(repo, "fresh.txt")
	writeFileT(t, newFile, "alpha\nbeta\n")
	lines, side = loadGitPanelDiff(t.Context(), repo, gitPanelFile{Path: newFile, Rel: "fresh.txt", Code: "??"}, false)
	joined = strings.Join(lines, "\n")
	if side != sideNone {
		t.Fatalf("untracked side = %v, want sideNone (nothing to apply against)", side)
	}
	if !strings.Contains(joined, "+alpha") || !strings.Contains(joined, "+beta") {
		t.Fatalf("untracked fallback missing +lines:\n%s", joined)
	}
	if !strings.Contains(joined, "untracked") {
		t.Fatalf("untracked fallback should label itself:\n%s", joined)
	}
}

// TestGitPanel_DiffAsyncRoundTrip drives the production pipeline:
// opening the panel requests the selected file's diff on a goroutine,
// the event lands, and the diff text is ready to draw.
func TestGitPanel_DiffAsyncRoundTrip(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, file := panelRepo(t)
	writeFileT(t, file, "one\nCHANGED\n")

	a := newTestApp(t, repo)
	a.refreshGitStatus()
	a.menuToggleGitPanel()

	pumpAppEvents(t, a, func() bool {
		return strings.Contains(strings.Join(a.gitPanel.diffLines, "\n"), "+CHANGED")
	})
	if a.gitPanel.diffPath != file {
		t.Fatalf("diffPath = %q, want %q", a.gitPanel.diffPath, file)
	}
}

// TestHandleGitPanelDiff_DropsStaleResults pins the staleness rule: a
// diff arriving for a file the user already clicked away from must
// not overwrite the current selection's pane.
func TestHandleGitPanelDiff_DropsStaleResults(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{
		{Path: "/p/a.txt", Rel: "a.txt", Code: " M"},
		{Path: "/p/b.txt", Rel: "b.txt", Code: " M"},
	}
	a.gitPanel.selected = 1

	a.handleGitPanelDiff(&gitPanelDiffEvent{when: time.Now(), path: "/p/a.txt", lines: []string{"+stale"}})
	if len(a.gitPanel.diffLines) != 0 {
		t.Fatalf("stale diff stored: %v", a.gitPanel.diffLines)
	}

	a.handleGitPanelDiff(&gitPanelDiffEvent{when: time.Now(), path: "/p/b.txt", lines: []string{"+fresh"}})
	if len(a.gitPanel.diffLines) != 1 || a.gitPanel.diffLines[0] != "+fresh" {
		t.Fatalf("selected diff not stored: %v", a.gitPanel.diffLines)
	}
}

// TestGitPanelClick_SelectsAndCloses covers the mouse contract: a
// click on a list row selects it, the header ✕ collapses the panel,
// and clicks on the diff side change nothing.
func TestGitPanelClick_SelectsAndCloses(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{
		{Path: "/p/a.txt", Rel: "a.txt", Code: " M"},
		{Path: "/p/b.txt", Rel: "b.txt", Code: " M"},
	}

	px, py, pw, _ := a.gitPanelRect()
	// Click past the checkbox gutter — the gutter toggles staging
	// instead of selecting (covered by its own test).
	a.gitPanelClick(px+gitPanelCheckboxW+1, py+2) // second list row
	if a.gitPanel.selected != 1 {
		t.Fatalf("selected = %d, want 1", a.gitPanel.selected)
	}

	a.gitPanelClick(px+pw-2, py+3) // diff pane — inert
	if a.gitPanel.selected != 1 || !a.gitPanel.open {
		t.Fatal("diff-pane click must not change state")
	}

	btn := a.gitPanelCloseRect()
	a.gitPanelClick(btn.x+1, btn.y)
	if a.gitPanel.open {
		t.Fatal("✕ click should collapse the panel")
	}
}

// TestGitPanelScroll_SplitsByColumn pins wheel routing inside the
// panel: the list half scrolls the list, the diff half scrolls the
// diff, and both clamp to their content.
func TestGitPanelScroll_SplitsByColumn(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	for i := 0; i < 40; i++ {
		a.gitPanel.files = append(a.gitPanel.files,
			gitPanelFile{Path: "/p/f", Rel: "f", Code: " M"})
		a.gitPanel.diffLines = append(a.gitPanel.diffLines, "+x")
	}

	px, py, pw, _ := a.gitPanelRect()
	a.gitPanelScroll(px+1, py+2, 5)
	if a.gitPanel.listScroll != 5 || a.gitPanel.diffScroll != 0 {
		t.Fatalf("list wheel: list=%d diff=%d", a.gitPanel.listScroll, a.gitPanel.diffScroll)
	}
	a.gitPanelScroll(px+pw-2, py+2, 7)
	if a.gitPanel.diffScroll != 7 {
		t.Fatalf("diff wheel: diff=%d", a.gitPanel.diffScroll)
	}
	a.gitPanelScroll(px+pw-2, py+2, 999)
	if max := len(a.gitPanel.diffLines) - (a.gitPanelHeight() - 1); a.gitPanel.diffScroll != max {
		t.Fatalf("diff scroll = %d, want clamped to %d", a.gitPanel.diffScroll, max)
	}
	a.gitPanelScroll(px+1, py+2, -999)
	if a.gitPanel.listScroll != 0 {
		t.Fatalf("list scroll = %d, want clamped to 0", a.gitPanel.listScroll)
	}
}

// TestDrawGitPanel_Smoke renders the panel on the simulation screen
// and asserts the load-bearing strings land: header title, file row,
// and a diff line. Catches row-offset regressions the logic tests
// can't see.
func TestDrawGitPanel_Smoke(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: "/p/main.go", Rel: "main.go", Code: " M"}}
	a.gitPanel.diffLines = []string{"@@ -1 +1 @@", "-old line", "+new line"}

	a.draw()
	a.screen.Show()
	content := screenText(a)
	// "[ ]" is the unticked selection box for the untouched row.
	for _, want := range []string{"Actions ▾", "Git changes", "[ ]", "main.go", "+new line", "-old line", "✕"} {
		if !strings.Contains(content, want) {
			t.Fatalf("drawn panel missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "selected") {
		t.Fatalf("no ticks, yet the header shows a count:\n%s", content)
	}
}

// TestDrawGitPanelHeader_ShowsTickCount pins the header's feedback loop:
// once a box is ticked the count appears beside the ✕, so the user can
// see what Actions ▾ is about to operate on. The row itself flips to the
// ticked glyph.
func TestDrawGitPanelHeader_ShowsTickCount(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{
		{Path: "/p/main.go", Rel: "main.go", Code: " M"},
		{Path: "/p/other.go", Rel: "other.go", Code: "M "},
	}
	a.gitPanelSelectAll()

	a.draw()
	a.screen.Show()
	content := screenText(a)
	if !strings.Contains(content, "2 selected") {
		t.Fatalf("header missing the tick count:\n%s", content)
	}
	if !strings.Contains(content, "[x]") {
		t.Fatalf("ticked row missing the [x] glyph:\n%s", content)
	}
	// The porcelain code is drawn verbatim so " M" (unstaged) and "M "
	// (staged) stay distinguishable — that column is now the panel's
	// only staged indicator.
	if !strings.Contains(content, "[x]  M ") {
		t.Fatalf("unstaged row lost its leading-space code:\n%s", content)
	}
}

// TestGitPanelHeaderLabels pins who yields in the header's label run:
// title and notice together when both fit, then the notice alone (it
// qualifies the diff, a file count does not), then its short spelling,
// and never a label wider than the room.
func TestGitPanelHeaderLabels(t *testing.T) {
	title := "0123456789" // 10 cells
	notes := []string{"LONGNOTE", "S"}
	cases := []struct {
		name      string
		notes     []string
		room      int
		wantTitle bool
		wantNote  string
	}{
		{"no notice, title fits", nil, 10, true, ""},
		{"no notice, title doesn't fit", nil, 9, false, ""},
		{"both fit", notes, 18, true, "LONGNOTE"},
		{"long notice displaces the title", notes, 17, false, "LONGNOTE"},
		{"long notice alone", notes, 8, false, "LONGNOTE"},
		{"short notice beside the title", []string{"LONGLONGNOTE", "S"}, 11, true, "S"},
		{"short notice alone", notes, 1, false, "S"},
		{"nothing fits", notes, 0, false, ""},
	}
	for _, c := range cases {
		gotTitle, gotNote := gitPanelHeaderLabels(title, c.notes, c.room)
		if gotTitle != c.wantTitle || gotNote != c.wantNote {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", c.name, gotTitle, gotNote, c.wantTitle, c.wantNote)
		}
	}
}

// TestDrawGitPanelHeader_ShowsUnsavedNotice (N-153): while the shown
// file's tab holds edits auto-save won't write, the header says the diff
// is missing them — and stops saying it once the tab is clean.
func TestDrawGitPanelHeader_ShowsUnsavedNotice(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	writeFileT(t, path, "one\n")
	a := newTestApp(t, dir)
	a.autoSaveEnabled = false
	a.openFile(path)
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: path, Rel: "f.txt", Code: " M"}}
	a.gitPanel.diffPath = path
	a.gitPanel.diffLines = []string{"@@ -1 +1 @@", "-uno", "+one"}

	_, py, _, _ := a.gitPanelRect()
	header := func() string {
		a.draw()
		a.screen.Show()
		w, _ := a.screen.Size()
		return screenRow(t, a, py, 0, w)
	}
	if h := header(); strings.Contains(h, "unsaved") {
		t.Fatalf("clean tab, yet the header has the notice:\n%s", h)
	}
	a.activeTabPtr().InsertString("X")
	h := header()
	if !strings.Contains(h, "● unsaved edits aren't in this diff") {
		t.Fatalf("dirty tab with auto-save off: header lacks the notice:\n%s", h)
	}
	if !strings.Contains(h, "Git changes") {
		t.Errorf("a wide header dropped the title for the notice:\n%s", h)
	}
	if err := a.activeTabPtr().Save(); err != nil {
		t.Fatal(err)
	}
	if h := header(); strings.Contains(h, "unsaved") {
		t.Fatalf("saved tab, yet the header keeps the notice:\n%s", h)
	}
}

// TestGitPanel_RefreshPreservesSelectionByPath pins the identity rule
// borrowed from the tree refresh: a status reload keeps the selected
// file selected even when its index shifts.
func TestGitPanel_RefreshPreservesSelectionByPath(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, file := panelRepo(t)
	writeFileT(t, file, "one\nCHANGED\n")

	a := newTestApp(t, repo)
	a.refreshGitStatus()
	a.menuToggleGitPanel()
	if len(a.gitPanel.files) != 1 {
		t.Fatalf("files = %+v", a.gitPanel.files)
	}

	// A new untracked file sorts before f.txt in porcelain order —
	// the selection must follow f.txt to its new index.
	writeFileT(t, filepath.Join(repo, "aaa.txt"), "x\n")
	a.refreshGitStatus()
	if len(a.gitPanel.files) != 2 {
		t.Fatalf("files after refresh = %+v", a.gitPanel.files)
	}
	sel, ok := a.gitPanelSelectedFile()
	if !ok || sel.Path != file {
		t.Fatalf("selection = %+v, want it pinned to %s", sel, file)
	}
}

// TestLeader_GTogglesGitPanel pins the Esc-g binding to the panel
// toggle — and the leader contract that it silently no-ops outside a
// git repository instead of opening a panel with nothing to show.
func TestLeader_GTogglesGitPanel(t *testing.T) {
	action := leaderActionFor('g')
	if action == nil {
		t.Fatal("Esc-g should be bound")
	}
	a := newTestApp(t, t.TempDir())
	action(a)
	if a.gitPanel.open {
		t.Fatal("Esc-g outside a repo should be a no-op")
	}
	a.gitIsRepo = true
	action(a)
	if !a.gitPanel.open {
		t.Fatal("Esc-g should open the git panel inside a repo")
	}
	action(a)
	if a.gitPanel.open {
		t.Fatal("Esc-g should collapse the open panel")
	}
}

// TestDiffTargetLine pins the diff-row → buffer-line mapping across
// every row kind: file headers have no target, hunk headers land on
// the hunk start, added/context rows track the new-side counter,
// deleted rows land on the boundary line, and the synthetic untracked
// view maps rows 1:1.
func TestDiffTargetLine(t *testing.T) {
	lines := []string{
		"diff --git a/f.txt b/f.txt", // 0
		"index 1234567..89abcde 100644",
		"--- a/f.txt",
		"+++ b/f.txt",
		"@@ -1,3 +1,4 @@",   // 4
		" one",              // 5 → line 0
		"+NEW",              // 6 → line 1
		" two",              // 7 → line 2
		"-gone",             // 8 → boundary: line 3 (the row after the deletion)
		" three",            // 9 → line 3
		"@@ -10,2 +12,2 @@", // 10 → line 11
		" ctx",              // 11 → line 11
	}
	cases := []struct {
		idx    int
		want   int
		wantOK bool
	}{
		{0, 0, false}, {1, 0, false}, {2, 0, false}, {3, 0, false},
		{4, 0, true},
		{5, 0, true},
		{6, 1, true},
		{7, 2, true},
		{8, 3, true},
		{9, 3, true},
		{10, 11, true},
		{11, 11, true},
		{99, 0, false},
		{-1, 0, false},
	}
	for _, tc := range cases {
		got, ok := diffTargetLine(lines, tc.idx)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("idx %d (%q): got (%d,%v), want (%d,%v)",
				tc.idx, lines[max(0, min(tc.idx, len(lines)-1))], got, ok, tc.want, tc.wantOK)
		}
	}

	synth := []string{gitPanelUntrackedHeader, "+alpha", "+beta"}
	if _, ok := diffTargetLine(synth, 0); ok {
		t.Error("untracked label row must have no target")
	}
	if got, ok := diffTargetLine(synth, 2); !ok || got != 1 {
		t.Errorf("untracked row 2: got (%d,%v), want (1,true)", got, ok)
	}
	if _, ok := diffTargetLine(nil, 0); ok {
		t.Error("empty pane must have no target")
	}
}

// TestGitPanelDoubleClick_JumpsToEditor drives the gesture end to end:
// a single click on a diff row is inert, the second click within the
// double-click window opens the file and parks the cursor on the line
// the diff row describes.
func TestGitPanelDoubleClick_JumpsToEditor(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	writeFileT(t, file, "one\nNEW\ntwo\nthree\n")

	a := newTestApp(t, dir)
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: file, Rel: "f.txt", Code: " M"}}
	a.gitPanel.diffLines = []string{
		"@@ -1,3 +1,4 @@",
		" one",
		"+NEW",
		" two",
	}

	px, py, pw, _ := a.gitPanelRect()
	// Diff row index 2 ("+NEW") renders at panel row 3 (header + 2).
	cx, cy := px+a.gitPanelListW(pw)+3, py+3

	a.gitPanelClick(cx, cy)
	if a.activeTabPtr() != nil {
		t.Fatal("single click must not open anything")
	}
	a.gitPanelClick(cx, cy)
	tab := a.activeTabPtr()
	if tab == nil || tab.Path != file {
		t.Fatalf("double click should open %s, active = %+v", file, tab)
	}
	if tab.Cursor.Line != 1 || tab.Cursor.Col != 0 {
		t.Fatalf("cursor = %+v, want line 1 col 0", tab.Cursor)
	}
	if !a.gitPanel.open {
		t.Fatal("jumping must keep the panel open — the user is mid-review")
	}
}

// TestResizeGitPanel_ClampsAndOverridesAuto pins the height rules: a
// user height beats auto mode, both ends clamp, and a terminal shrink
// re-clamps a remembered height instead of squeezing the editor out.
func TestResizeGitPanel_ClampsAndOverridesAuto(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true

	auto := a.gitPanelHeight()
	if auto != 13 { // 40/3, within [6,18]
		t.Fatalf("auto height = %d, want 13", auto)
	}

	a.resizeGitPanel(16)
	if got := a.gitPanelHeight(); got != 16 {
		t.Fatalf("user height = %d, want 16", got)
	}

	a.resizeGitPanel(100)
	if got, max := a.gitPanelHeight(), a.height-2-gitPanelMinEditorRows; got != max {
		t.Fatalf("over-grow = %d, want clamped to %d", got, max)
	}

	a.resizeGitPanel(1)
	if got := a.gitPanelHeight(); got != gitPanelMinHeight {
		t.Fatalf("over-shrink = %d, want %d", got, gitPanelMinHeight)
	}

	a.resizeGitPanel(30)
	a.height = 20 // terminal shrank under a remembered height of 30
	if got, max := a.gitPanelHeight(), 20-2-gitPanelMinEditorRows; got != max {
		t.Fatalf("after shrink = %d, want re-clamped to %d", got, max)
	}
}

// TestHandleMouse_GitPanelHeaderDrag verifies the full drag pipeline
// through the real mouse router: press on the header rule arms the
// drag, moving with the button held resizes live, release disarms.
func TestHandleMouse_GitPanelHeaderDrag(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	// One entry so the Actions picker has rows to show — an empty panel
	// flashes instead of opening, which isn't what this test is about.
	a.gitPanel.files = []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}
	_, py, _, _ := a.gitPanelRect()

	// Bare rule, clear of every header button — Actions ▾, the survey
	// button beside it, and the ✕ at the far end.
	grab := a.gitPanelReviewRect()
	if grab.w == 0 {
		grab = a.gitPanelActionsRect()
	}
	gx := grab.x + grab.w + 1
	a.handleMouse(tcell.NewEventMouse(gx, py, tcell.Button1, 0))
	if a.dragMode != "gitpanel" {
		t.Fatalf("dragMode = %q, want gitpanel", a.dragMode)
	}
	a.handleMouse(tcell.NewEventMouse(gx, py-3, tcell.Button1, 0))
	if got := a.gitPanelHeight(); got != a.height-1-(py-3) {
		t.Fatalf("dragged height = %d, want %d", got, a.height-1-(py-3))
	}
	a.handleMouse(tcell.NewEventMouse(gx, py-3, tcell.ButtonNone, 0))
	if a.dragMode != "" {
		t.Fatalf("dragMode after release = %q, want cleared", a.dragMode)
	}

	// Actions ▾ is exempt from the grab handle — pressing it opens the
	// picker rather than seizing the rule. Re-read the rect: the drag
	// above moved the header row.
	grab = a.gitPanelActionsRect()
	a.handleMouse(tcell.NewEventMouse(grab.x+1, grab.y, tcell.Button1, 0))
	if a.dragMode != "" {
		t.Fatalf("Actions press started drag %q", a.dragMode)
	}
	if _, ok := a.modal.(*paletteModal); !ok {
		t.Fatalf("Actions press opened %T, want the action picker", a.modal)
	}
	a.closeModal()

	// The ✕ is exempt too — pressing it collapses.
	btn := a.gitPanelCloseRect()
	a.handleMouse(tcell.NewEventMouse(btn.x+1, btn.y, tcell.Button1, 0))
	if a.gitPanel.open || a.dragMode != "" {
		t.Fatal("✕ press should collapse, not start a drag")
	}
}

// TestGitPanelListWidth_ClampsAndOverridesAuto pins the file-list column
// rules, the horizontal twin of the height test: a user width beats the
// auto third and both ends clamp to the legal band.
func TestGitPanelListWidth_ClampsAndOverridesAuto(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	_, _, pw, _ := a.gitPanelRect()

	// The bottom dock spans the WHOLE window (it wins the corners — the
	// side docks stop above it), so pw is the full 120 rather than the
	// editor band's 90. Auto is a third of it, capped by the diff pane's
	// reserve.
	auto := a.gitPanelListW(pw)
	if want := gitPanelListWidth(pw, 0); auto != want {
		t.Fatalf("auto list width = %d, want %d (panel width %d)", auto, want, pw)
	}

	a.resizeGitPanelListWidth(36)
	if got := a.gitPanelListW(pw); got != 36 {
		t.Fatalf("user list width = %d, want 36", got)
	}

	// The ceiling is the diff pane's reserve rather than a fixed cap:
	// asking for the world leaves exactly gitPanelMinDiffW columns of
	// diff text, so a wide panel really can grow the list.
	a.resizeGitPanelListWidth(100)
	if want := pw - gitPanelMinDiffW - 3; a.gitPanelListW(pw) != want {
		t.Fatalf("over-grow = %d, want %d (diff reserve)", a.gitPanelListW(pw), want)
	}

	a.resizeGitPanelListWidth(1)
	if got := a.gitPanelListW(pw); got != gitPanelMinListW {
		t.Fatalf("over-shrink = %d, want %d", got, gitPanelMinListW)
	}
}

// TestHandleMouse_GitListDividerDrag verifies the list/diff divider is a
// real mouse resize handle: a body-row press on the divider column arms a
// "gitlistdiv" drag, moving with the button held reshapes the columns
// live, and release disarms — while a press on the divider column of the
// header row still starts a height drag, not a width one.
func TestHandleMouse_GitListDividerDrag(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	px, py, pw, _ := a.gitPanelRect()
	divX := a.gitPanelDividerX()
	if divX != px+a.gitPanelListW(pw) {
		t.Fatalf("dividerX = %d, want %d", divX, px+a.gitPanelListW(pw))
	}

	// Press on the divider, one body row down, arms the width drag.
	a.handleMouse(tcell.NewEventMouse(divX, py+2, tcell.Button1, 0))
	if a.dragMode != "gitlistdiv" {
		t.Fatalf("dragMode = %q, want gitlistdiv", a.dragMode)
	}
	// Drag right: the list column should follow the mouse x.
	a.handleMouse(tcell.NewEventMouse(px+36, py+2, tcell.Button1, 0))
	if got := a.gitPanelListW(pw); got != 36 {
		t.Fatalf("dragged list width = %d, want 36", got)
	}
	a.handleMouse(tcell.NewEventMouse(px+36, py+2, tcell.ButtonNone, 0))
	if a.dragMode != "" {
		t.Fatalf("dragMode after release = %q, want cleared", a.dragMode)
	}

	// Same column on the header row is the HEIGHT handle, not the width
	// one — the divider only exists on body rows.
	if got := a.gitPanelPress(divX, py); got != "gitpanel" {
		t.Fatalf("header-row press on divider col = %q, want gitpanel", got)
	}
}

// TestDrawGitPanel_HandlesBrightenWhileDragging pins the grab-handle
// affordance: the header rule and the list/diff divider each sit in
// Subtle when idle and light up in Accent only while their own drag is
// active — so a grabbed handle is unmistakable and the other stays quiet.
func TestDrawGitPanel_HandlesBrightenWhileDragging(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: "/p/main.go", Rel: "main.go", Code: " M"}}
	_, py, _, _ := a.gitPanelRect()
	divX := a.gitPanelDividerX()
	// Plain header rule: the one-cell gap between the diff toolbar and
	// the ✕, clear of every label and button.
	ruleX := a.gitPanelCloseRect().x - 1

	handleFgs := func(mode string) (divFg, ruleFg tcell.Color) {
		a.dragMode = mode
		a.draw()
		a.screen.Show()
		cells, w, _ := a.screen.(tcell.SimulationScreen).GetContents()
		divFg, _, _ = cells[(py+2)*w+divX].Style.Decompose()
		ruleFg, _, _ = cells[py*w+ruleX].Style.Decompose()
		return
	}

	div, rule := handleFgs("")
	if div != a.theme.Subtle || rule != a.theme.Subtle {
		t.Fatalf("idle: divider=%v rule=%v, both want Subtle %v", div, rule, a.theme.Subtle)
	}

	div, rule = handleFgs("gitlistdiv")
	if div != a.theme.Accent {
		t.Fatalf("dragging divider: divider fg=%v, want Accent %v", div, a.theme.Accent)
	}
	if rule != a.theme.Subtle {
		t.Fatalf("dragging divider: header rule fg=%v, want it to stay Subtle", rule)
	}

	div, rule = handleFgs("gitpanel")
	if rule != a.theme.Accent {
		t.Fatalf("dragging header: rule fg=%v, want Accent %v", rule, a.theme.Accent)
	}
	if div != a.theme.Subtle {
		t.Fatalf("dragging header: divider fg=%v, want it to stay Subtle", div)
	}
}

// TestLeaders_ResizeGitPanel pins Esc-= / Esc-- to grow/shrink while
// open and to do nothing while collapsed.
func TestLeaders_ResizeGitPanel(t *testing.T) {
	grow, shrink := leaderActionFor('='), leaderActionFor('-')
	if grow == nil || shrink == nil {
		t.Fatal("Esc-= and Esc-- should be bound")
	}
	a := newTestApp(t, t.TempDir())

	grow(a)
	if a.tools().size[toolGit].H != 0 {
		t.Fatal("resize leaders must no-op while the panel is collapsed")
	}

	a.gitPanel.open = true
	base := a.gitPanelHeight()
	grow(a)
	if got := a.gitPanelHeight(); got != base+gitPanelResizeStep {
		t.Fatalf("grow: %d → %d, want %d", base, got, base+gitPanelResizeStep)
	}
	shrink(a)
	if got := a.gitPanelHeight(); got != base {
		t.Fatalf("shrink: got %d, want back to %d", got, base)
	}
}

// TestGitPanelStageState pins the porcelain-XY → checkbox-state map:
// index-only changes read as fully staged, work-tree-only and untracked
// as unstaged, and mixed index+work-tree codes as partial. Short or
// empty codes (defensive) read as unstaged.
func TestGitPanelStageState(t *testing.T) {
	cases := []struct {
		code string
		want gitStageState
	}{
		{"??", stageNone},
		{" M", stageNone},
		{" D", stageNone},
		{"M ", stageFull},
		{"A ", stageFull},
		{"D ", stageFull},
		{"R ", stageFull},
		{"MM", stagePartial},
		{"AM", stagePartial},
		{"", stageNone},
		{"M", stageNone},
	}
	for _, c := range cases {
		if got := gitPanelStageState(c.code); got != c.want {
			t.Errorf("gitPanelStageState(%q) = %d, want %d", c.code, got, c.want)
		}
	}
}

// TestGitPanelCheckbox pins the two glyphs — draw and hit-test both
// assume the box is exactly three cells wide.
func TestGitPanelCheckbox(t *testing.T) {
	if got := gitPanelCheckbox(true); got != "[x]" {
		t.Errorf("checkbox(true) = %q, want [x]", got)
	}
	if got := gitPanelCheckbox(false); got != "[ ]" {
		t.Errorf("checkbox(false) = %q, want [ ]", got)
	}
}

// TestGitPanelCheckboxClick_TogglesSelection pins the checkbox's new
// job: a click in the gutter ticks and unticks the row's multi-select
// entry without running any git command and without moving the
// highlight — ticking boxes is not browsing, and it is not staging.
func TestGitPanelCheckboxClick_TogglesSelection(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{
		{Path: "/p/a.go", Rel: "a.go", Code: " M"},
		{Path: "/p/b.go", Rel: "b.go", Code: "M "},
	}

	px, py, _, _ := a.gitPanelRect()
	a.gitPanelClick(px+1, py+2) // second row's checkbox gutter
	if !a.gitPanelIsChecked("/p/b.go") || a.gitPanelCheckedCount() != 1 {
		t.Fatalf("after tick: checked = %v", a.gitPanel.checked)
	}
	if a.gitPanel.selected != 0 {
		t.Fatalf("selected = %d, checkbox clicks must not move the highlight", a.gitPanel.selected)
	}

	a.gitPanelClick(px+1, py+2) // same box again
	if a.gitPanelCheckedCount() != 0 {
		t.Fatalf("after untick: checked = %v", a.gitPanel.checked)
	}
}

// TestGitPanelPruneChecked pins the staleness rule: a tick whose file
// left the change list (committed, discarded) is dropped on refresh, so
// it can't ride along invisibly in the next bulk action.
func TestGitPanelPruneChecked(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}
	a.gitPanelToggleChecked("/p/a.go")
	a.gitPanelToggleChecked("/p/gone.go")

	a.gitPanelPruneChecked()
	if !a.gitPanelIsChecked("/p/a.go") {
		t.Error("a live tick must survive pruning")
	}
	if a.gitPanelIsChecked("/p/gone.go") {
		t.Error("a tick for a file no longer listed must be pruned")
	}
}

// TestGitPanelSelectAllAndClear pins the two bulk-selection verbs the
// Actions picker exposes.
func TestGitPanelSelectAllAndClear(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.files = []gitPanelFile{
		{Path: "/p/a.go", Rel: "a.go", Code: " M"},
		{Path: "/p/b.go", Rel: "b.go", Code: "??"},
	}
	a.gitPanelSelectAll()
	if a.gitPanelCheckedCount() != 2 {
		t.Fatalf("select all → %d checked, want 2", a.gitPanelCheckedCount())
	}
	a.gitPanelClearChecked()
	if a.gitPanelCheckedCount() != 0 {
		t.Fatalf("clear → %d checked, want 0", a.gitPanelCheckedCount())
	}
}

// TestGitPanelDividerHit_ThreeColumnGrabZone pins the widened grab zone:
// the seam answers to its own column plus one cell each side, because a
// one-column target is a coin flip with a mouse. Both neighbours are
// free — the list truncates a column short of the divider and the diff
// pane leaves a blank gutter — so nothing else loses a click. Two cells
// out is NOT the handle; the zone must not start eating real clicks.
func TestGitPanelDividerHit_ThreeColumnGrabZone(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	_, py, _, _ := a.gitPanelRect()
	divX := a.gitPanelDividerX()

	for _, dx := range []int{-1, 0, 1} {
		if !a.gitPanelDividerHit(divX + dx) {
			t.Errorf("column divX%+d should be inside the grab zone", dx)
		}
		a.dragMode = ""
		if got := a.gitPanelPress(divX+dx, py+2); got != "gitlistdiv" {
			t.Errorf("press at divX%+d = %q, want gitlistdiv", dx, got)
		}
	}
	for _, dx := range []int{-2, 2} {
		if a.gitPanelDividerHit(divX + dx) {
			t.Errorf("column divX%+d should be outside the grab zone", dx)
		}
	}
}

// TestDrawGitPanel_DividerCarriesAGrip verifies the affordance actually
// reaches the screen: the seam's middle rows paint the heavy grip glyph
// a step brighter than the rule, while an ordinary row stays a plain
// line — a border and a handle have to be tellable apart at a glance.
func TestDrawGitPanel_DividerCarriesAGrip(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	_, py, _, ph := a.gitPanelRect()
	divX := a.gitPanelDividerX()
	rows := ph - 1

	gripRow := -1
	for row := 0; row < rows; row++ {
		if splitterIsGrip(row, rows) {
			gripRow = row
			break
		}
	}
	if gripRow < 0 {
		t.Fatalf("test panel of %d body rows is too short to carry a grip", rows)
	}

	a.draw()
	a.screen.Show()
	cells, w, _ := a.screen.(tcell.SimulationScreen).GetContents()
	at := func(row int) (rune, tcell.Color) {
		c := cells[(py+1+row)*w+divX]
		fg, _, _ := c.Style.Decompose()
		return c.Runes[0], fg
	}

	if r, fg := at(gripRow); r != splitterGrip || fg != a.theme.Muted {
		t.Errorf("grip row: rune=%q fg=%v, want %q in Muted %v",
			r, fg, splitterGrip, a.theme.Muted)
	}
	if r, fg := at(0); r != '│' || fg != a.theme.Subtle {
		t.Errorf("plain row: rune=%q fg=%v, want │ in Subtle %v", r, fg, a.theme.Subtle)
	}
}

// twoFileRepo commits f.txt and g.txt, the fixture for picking ONE
// file's changes out of several.
func twoFileRepo(t *testing.T) (repo, f, g string) {
	t.Helper()
	repo = initRepo(t)
	f, g = filepath.Join(repo, "f.txt"), filepath.Join(repo, "g.txt")
	writeFileT(t, f, "one\n")
	writeFileT(t, g, "two\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "init")
	return repo, f, g
}

// TestGitPanelRevealFile_SelectsTheFile pins the tab menu's "Show
// uncommitted changes": the panel opens with THAT file selected (not the
// first changed one) and its diff loads.
func TestGitPanelRevealFile_SelectsTheFile(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, f, g := twoFileRepo(t)
	writeFileT(t, f, "one\nF\n")
	writeFileT(t, g, "two\nG\n")
	a := newTestApp(t, repo)
	a.refreshGitStatus()

	a.gitPanelRevealFile(g)

	if !a.gitPanel.open {
		t.Fatal("the panel should open")
	}
	sel, ok := a.gitPanelSelectedFile()
	if !ok || !samePath(sel.Path, g) {
		t.Fatalf("selected = %+v, want g.txt", sel)
	}
	pumpAppEvents(t, a, func() bool {
		return strings.Contains(strings.Join(a.gitPanel.diffLines, "\n"), "+G")
	})
}

// TestGitPanelRevealFile_CleanFileSaysSo pins the no-changes answer: a
// flash naming the file, and a panel opened only to look is put away.
// A dirty buffer adds why git cannot see its edits.
func TestGitPanelRevealFile_CleanFileSaysSo(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, f, g := twoFileRepo(t)
	writeFileT(t, f, "one\nF\n")
	a := newTestApp(t, repo)
	a.refreshGitStatus()
	a.openFile(g)
	a.activeTabPtr().Dirty = true

	a.gitPanelRevealFile(g)

	if a.gitPanel.open {
		t.Error("a panel opened only to look should close again")
	}
	if !strings.Contains(a.statusMsg, "No uncommitted changes in g.txt") ||
		!strings.Contains(a.statusMsg, "unsaved edits") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestGitPanelRevealFile_OutsideARepo pins the refusal outside git.
func TestGitPanelRevealFile_OutsideARepo(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanelRevealFile(filepath.Join(a.rootDir, "x.txt"))
	if a.gitPanel.open || a.statusMsg != "Not a git repository" {
		t.Errorf("open=%v flash=%q", a.gitPanel.open, a.statusMsg)
	}
}

// TestSamePath_LooksThroughSymlinks pins the path comparison git paths
// need: equal spellings, a symlinked spelling of the same file, and two
// different files.
func TestSamePath_LooksThroughSymlinks(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(real, "a.txt"), "a")
	writeFileT(t, filepath.Join(real, "b.txt"), "b")
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	if !samePath(filepath.Join(real, "a.txt"), filepath.Join(link, "a.txt")) {
		t.Error("a symlinked spelling should match")
	}
	if samePath(filepath.Join(real, "a.txt"), filepath.Join(real, "b.txt")) {
		t.Error("different files matched")
	}
}

// TestDiffDisplayLine_ExpandsTabsAfterThePrefixColumn pins N-059: a
// tab-indented diff line keeps its depth (one tab = hunkTipTabWidth
// cells), the +/-/space column survives verbatim, stops are counted
// from the cell after it, and lines with no prefix column expand from
// cell 0.
func TestDiffDisplayLine_ExpandsTabsAfterThePrefixColumn(t *testing.T) {
	cases := []struct{ in, want string }{
		{"+\t\treturn nil", "+        return nil"},
		{"-\tx := 1", "-    x := 1"},
		{" \tctx", "     ctx"},
		// Mid-line tab pads to the next stop, not a fixed width.
		{"+ab\tc", "+ab  c"},
		{"+abcd\te", "+abcd    e"},
		// No prefix column: stops from cell 0.
		{"\tmsg", "    msg"},
		// Nothing to expand; CR dropped either way.
		{"+plain", "+plain"},
		{"+crlf\r", "+crlf"},
		{"", ""},
	}
	for _, c := range cases {
		if got := diffDisplayLine(c.in); got != c.want {
			t.Errorf("diffDisplayLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestDiffDisplayLineCols_CombinedDiff pins N-062: a combined diff
// (`diff --cc`, an unmerged file or a merge commit) has one prefix column
// per parent, and the tab stops count from after ALL of them — found in
// the real binary, where an unmerged Go file's `  \tif` drew three cells
// of indent instead of four.
func TestDiffDisplayLineCols_CombinedDiff(t *testing.T) {
	lines := []string{
		"diff --cc c.go",
		"@@@ -2,6 -2,6 +2,10 @@@ package",
		"  \tif true {",
		"++\t\tx()",
		"diff --git a/o.go b/o.go",
		"@@ -2,6 +2,6 @@ package x",
		" \tfor {",
	}
	if got := diffPrefixColsAt(lines, 2); got != 2 {
		t.Errorf("cols under @@@ = %d, want 2", got)
	}
	if got := diffPrefixColsAt(lines, 6); got != 1 {
		t.Errorf("cols under @@ = %d, want 1", got)
	}
	if got := diffPrefixColsAt(lines, 0); got != 1 {
		t.Errorf("cols on a file header = %d, want 1", got)
	}
	if got := diffDisplayLineCols(lines[2], 2); got != "      if true {" {
		t.Errorf("combined context = %q, want 2 prefix cells + 4", got)
	}
	if got := diffDisplayLineCols(lines[3], 2); got != "++        x()" {
		t.Errorf("combined addition = %q, want ++ + 8", got)
	}
	// A header line keeps no prefix even when cols says 2.
	if got := diffDisplayLineCols("x\ty", 2); got != "x   y" {
		t.Errorf("non-prefixed line = %q", got)
	}
}

// TestLoadGitPanelDiff_IgnoreWhitespace: with ws set, a whitespace-only
// edit leaves no hunk to read, while the same edit shows without it.
func TestLoadGitPanelDiff_IgnoreWhitespace(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, file := panelRepo(t)
	writeFileT(t, file, "one\n  two\n")
	f := gitPanelFile{Path: file, Rel: "f.txt", Code: " M"}
	plain, _ := loadGitPanelDiff(t.Context(), repo, f, false)
	if !strings.Contains(strings.Join(plain, "\n"), "+  two") {
		t.Fatalf("plain diff should show the re-indent:\n%s", strings.Join(plain, "\n"))
	}
	blind, _ := loadGitPanelDiff(t.Context(), repo, f, true)
	for _, ln := range blind {
		if strings.HasPrefix(ln, "@@") {
			t.Fatalf("ws diff still has a hunk:\n%s", strings.Join(blind, "\n"))
		}
	}
}

// TestHandleGitPanelDiff_WhitespaceStalenessAndVerbs: an answer asked
// under the other whitespace setting is dropped, and a -w diff on screen
// carries no hunk verbs (its hunks don't apply) — the picker says why.
func TestHandleGitPanelDiff_WhitespaceStalenessAndVerbs(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: "/p/f.txt", Rel: "f.txt", Code: " M"}}
	lines := []string{"diff --git a/f.txt b/f.txt", "--- a/f.txt", "+++ b/f.txt", "@@ -1 +1 @@", "-a", "+b"}

	a.diffIgnoreWS = true
	a.handleGitPanelDiff(&gitPanelDiffEvent{when: time.Now(), path: "/p/f.txt", lines: lines, side: sideUnstaged, ws: false})
	if a.gitPanel.diffLines != nil {
		t.Fatal("an answer for the other whitespace setting was installed")
	}
	a.handleGitPanelDiff(&gitPanelDiffEvent{when: time.Now(), path: "/p/f.txt", lines: lines, side: sideUnstaged, ws: true})
	if !a.gitPanel.diffWS || len(a.gitPanel.diffLines) != len(lines) {
		t.Fatalf("ws answer not installed: ws=%v lines=%d", a.gitPanel.diffWS, len(a.gitPanel.diffLines))
	}
	if chips := a.gitPanelHunkChipsAt(3); len(chips) != 0 {
		t.Fatalf("chips on a -w diff: %+v", chips)
	}
	a.openGitPanelHunks()
	if !strings.Contains(a.statusMsg, "whitespace is hidden") {
		t.Fatalf("flash = %q", a.statusMsg)
	}
}

// TestGitPanelHunkChips_FollowTheHeaderSideBySide: side by side, the hunk
// header is still a full row of its own, and its chips ride on it — the
// display row, not the line index, is what the chips are keyed by.
func TestGitPanelHunkChips_FollowTheHeaderSideBySide(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: "/p/f.txt", Rel: "f.txt", Code: " M"}}
	a.gitPanel.diffLines = []string{
		"diff --git a/f.txt b/f.txt", "--- a/f.txt", "+++ b/f.txt",
		"@@ -1,2 +1,2 @@", "-a", "+A", " b",
		"@@ -9 +9 @@", "-x", "+y",
	}
	a.gitPanel.diffSide = sideUnstaged
	a.diffSplit = true
	// Rows: 3 headers, @@, (a│A), (b│b), @@, (x│y) — the second header is
	// display row 6, though it is line 7.
	if chips := a.gitPanelHunkChipsAt(6); len(chips) != 2 || chips[0].span.header != 7 {
		t.Fatalf("chips at row 6 = %+v", chips)
	}
	if chips := a.gitPanelHunkChipsAt(7); len(chips) != 0 {
		t.Fatalf("a paired body row carries chips: %+v", chips)
	}
}
