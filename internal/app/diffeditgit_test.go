// =============================================================================
// File: internal/app/diffeditgit_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-07
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// stubHeadRead answers diffEditReadHead with fixed bytes / error for the
// test's duration, counting the calls.
func stubHeadRead(t *testing.T, data string, err error) *int {
	t.Helper()
	calls := 0
	prev := diffEditReadHead
	diffEditReadHead = func(root, rel string) ([]byte, error) {
		calls++
		return []byte(data), err
	}
	t.Cleanup(func() { diffEditReadHead = prev })
	return &calls
}

// seedGitEdit builds an App whose git panel lists one modified file,
// f.txt ("one\ntwo\nthree\n" on disk, "one\nthree\n" in HEAD by the
// stub), with its review diff shown. The panel is drawn once.
func seedGitEdit(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	writeFileT(t, path, "one\ntwo\nthree\n")
	stubHeadRead(t, "one\nthree\n", nil)
	a := newTestApp(t, dir)
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: path, Rel: "f.txt", Code: " M"}}
	a.gitPanel.diffPath = path
	a.gitPanel.diffLines = []string{
		"diff --git a/f.txt b/f.txt", "--- a/f.txt", "+++ b/f.txt",
		"@@ -1,2 +1,3 @@", " one", "+two", " three",
	}
	a.gitPanel.diffSide = sideUnstaged
	a.draw()
	return a
}

// TestGitEditOldSide covers every answer a HEAD read can give: text,
// a missing path that git's status says is new (an empty side), a
// missing path that should exist (refused), too large, binary, and
// cp1252 bytes decoded the editor's way.
func TestGitEditOldSide(t *testing.T) {
	if old, why := gitEditOldSide([]byte("a\nb\n"), nil, " M", "f"); why != "" || !reflect.DeepEqual(old, []string{"a", "b"}) {
		t.Errorf("text: old=%q why=%q", old, why)
	}
	missing := errors.New("fatal: path 'f' does not exist in 'HEAD'")
	for _, code := range []string{"??", "A ", "AM", "R ", "C "} {
		if old, why := gitEditOldSide(nil, missing, code, "f"); why != "" || len(old) != 0 {
			t.Errorf("%q: old=%q why=%q, want an empty side", code, old, why)
		}
	}
	if _, why := gitEditOldSide(nil, missing, " M", "f"); !strings.Contains(why, "Couldn't read HEAD") {
		t.Errorf("tracked file's failed read: why=%q", why)
	}
	if _, why := gitEditOldSide(make([]byte, compareMaxBytes+1), nil, " M", "f"); !strings.Contains(why, "too large") {
		t.Errorf("oversize: why=%q", why)
	}
	if _, why := gitEditOldSide([]byte("a\x00b"), nil, " M", "f"); !strings.Contains(why, "binary") {
		t.Errorf("NUL: why=%q", why)
	}
	if old, _ := gitEditOldSide([]byte("caf\xe9\n"), nil, " M", "f"); len(old) != 1 || old[0] != "café" {
		t.Errorf("cp1252: old=%q, want [café]", old)
	}
}

// TestGitCodeNotInHEAD: only untracked, added, renamed and copied paths
// lack a committed copy under their name.
func TestGitCodeNotInHEAD(t *testing.T) {
	for code, want := range map[string]bool{
		"??": true, "A ": true, "AM": true, "R ": true, "C ": true,
		" M": false, "M ": false, "MM": false, " D": false, "UU": false,
	} {
		if got := gitCodeNotInHEAD(code); got != want {
			t.Errorf("gitCodeNotInHEAD(%q) = %v, want %v", code, got, want)
		}
	}
}

// TestGitEditStart_ClickOnTheDiffEditsTheFileAgainstHEAD is the git
// panel's door: a press on a "+" line's text opens the file, reads HEAD
// and starts editing there — the whole file listed against HEAD.
func TestGitEditStart_ClickOnTheDiffEditsTheFileAgainstHEAD(t *testing.T) {
	a := seedGitEdit(t)
	d := a.gitPanelDiffPaint()
	a.handleEvent(tcell.NewEventMouse(d.x+1, d.y+5, tcell.Button1, tcell.ModNone)) // "+two"
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no git edit session; flash %q", a.statusMsg)
	}
	s := a.diffEdit.s
	if tab := a.activeTabPtr(); tab != s.tab || tab.Path != a.gitPanel.files[0].Path {
		t.Fatal("the session is not on the file's active tab")
	}
	if s.tab.Cursor.Line != 1 {
		t.Errorf("caret on line %d, want 1 (the clicked +two)", s.tab.Cursor.Line)
	}
	if !reflect.DeepEqual(s.old, []string{"one", "three"}) {
		t.Errorf("old side = %q, want HEAD's", s.old)
	}
	want := []string{"@@ -1,3 +1,4 @@ ✎ HEAD ↔ f.txt", " one", "+two", " three", " "}
	if !reflect.DeepEqual(a.gitPanel.diffLines, want) {
		t.Errorf("listing = %q, want %q", a.gitPanel.diffLines, want)
	}
	if !a.gitPanelToolbar()[0].on {
		t.Error("the git panel's edit button is not lit")
	}
}

// TestGitEdit_HunkChipsStandDown: no stage / revert chips while the pane
// shows a diff of the unsaved buffer.
func TestGitEdit_HunkChipsStandDown(t *testing.T) {
	a := seedGitEdit(t)
	if len(a.gitPanelHunkChipsAt(3)) == 0 {
		t.Fatal("fixture: the review diff has no chips")
	}
	a.gitEditStart(diffEditAt{}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	for row := range a.gitPanel.diffLines {
		if len(a.gitPanelHunkChipsAt(row)) != 0 {
			t.Fatalf("row %d still has hunk chips while editing", row)
		}
	}
}

// TestGitEdit_GitAnswersAreDroppedWhileEditing: a git diff arriving while
// the pane is edited (a tick, an old request) must not replace the live
// listing.
func TestGitEdit_GitAnswersAreDroppedWhileEditing(t *testing.T) {
	a := seedGitEdit(t)
	a.gitEditStart(diffEditAt{}, -1)
	live := a.gitPanel.diffLines
	a.handleGitPanelDiff(&gitPanelDiffEvent{path: a.gitPanel.files[0].Path, lines: []string{"@@ -1 +1 @@", "+x"}})
	if !sameSlice(a.gitPanel.diffLines, live) || !a.diffEditOn(diffSurfGit) {
		t.Fatal("git's answer replaced the edited listing")
	}
}

// TestGitEdit_StaleHeadReadIsDropped: an answer for an older start, or
// for a file no longer selected, starts nothing.
func TestGitEdit_StaleHeadReadIsDropped(t *testing.T) {
	a := seedGitEdit(t)
	path := a.gitPanel.files[0].Path
	a.openFile(path)
	a.diffEdit.seq = 4
	a.diffEdit.pending = &diffEditPending{path: path}
	a.handleDiffEditHead(&diffEditHeadEvent{seq: 3, path: path, data: []byte("one\n")})
	if a.diffEdit.s != nil {
		t.Fatal("an older seq's answer started a session")
	}
	a.gitPanel.files = append(a.gitPanel.files, gitPanelFile{Path: filepath.Join(a.rootDir, "g.txt"), Rel: "g.txt", Code: " M"})
	a.gitPanel.selected = 1
	a.handleDiffEditHead(&diffEditHeadEvent{seq: 4, path: path, data: []byte("one\n")})
	if a.diffEdit.s != nil {
		t.Fatal("an answer for a file no longer selected started a session")
	}
}

// TestGitEditStart_RefusesWhatCannotBeEdited: a file gone from the work
// tree is refused before anything is read; a failed HEAD read of a
// tracked file is reported, not shown as "all added".
func TestGitEditStart_RefusesWhatCannotBeEdited(t *testing.T) {
	a := seedGitEdit(t)
	calls := stubHeadRead(t, "", errors.New("boom"))
	a.gitEditStart(diffEditAt{}, -1)
	if a.diffEdit.s != nil || !strings.Contains(a.statusMsg, "Couldn't read HEAD") {
		t.Fatalf("session=%v flash=%q", a.diffEdit.s != nil, a.statusMsg)
	}
	if err := os.Remove(a.gitPanel.files[0].Path); err != nil {
		t.Fatal(err)
	}
	*calls = 0
	a.gitEditStart(diffEditAt{}, -1)
	if *calls != 0 || !strings.Contains(a.statusMsg, "isn't in the working tree") {
		t.Fatalf("reads=%d flash=%q", *calls, a.statusMsg)
	}
}

// TestGitEdit_UntrackedFileIsAllAdded: a file HEAD doesn't have compares
// against nothing.
func TestGitEdit_UntrackedFileIsAllAdded(t *testing.T) {
	a := seedGitEdit(t)
	stubHeadRead(t, "", errors.New("fatal: path does not exist in HEAD"))
	a.gitPanel.files[0].Code = "??"
	a.gitEditStart(diffEditAt{}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	// Every line is an addition; the last row is the empty one after the
	// final newline, which both sides have (diffEditSides).
	body := a.gitPanel.diffLines[1:]
	for _, ln := range body[:len(body)-1] {
		if !strings.HasPrefix(ln, "+") {
			t.Fatalf("line %q is not an addition in %q", ln, body)
		}
	}
	if body[len(body)-1] != " " {
		t.Fatalf("last row = %q, want the trailing empty context row", body[len(body)-1])
	}
}

// TestGitEdit_SelectingAnotherFileEnds: walking the list to another file
// ends the edit of this one.
func TestGitEdit_SelectingAnotherFileEnds(t *testing.T) {
	a := seedGitEdit(t)
	other := filepath.Join(a.rootDir, "g.txt")
	writeFileT(t, other, "g\n")
	a.gitPanel.files = append(a.gitPanel.files, gitPanelFile{Path: other, Rel: "g.txt", Code: " M"})
	a.gitEditStart(diffEditAt{}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	a.gitPanelSelect(1)
	if a.diffEdit.s != nil {
		t.Fatal("selecting another file left the pane editing")
	}
}

// TestGitPanelLeaveEdit_FlushesTheBuffer: leaving saves the buffer
// (auto-save's departing-tab rule), so the diff git is asked for
// includes the edit, and asks for that diff to land on the caret's line.
// A real repository, since the save refreshes git's status inline.
func TestGitPanelLeaveEdit_FlushesTheBuffer(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	path := filepath.Join(repo, "f.txt")
	writeFileT(t, path, "one\nthree\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "init")
	writeFileT(t, path, "one\ntwo\nthree\n")

	a := newTestApp(t, repo)
	a.autoSaveEnabled = true
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: path, Rel: "f.txt", Code: " M"}}
	a.draw()
	a.gitEditStart(diffEditAt{line: 2, set: true}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	a.handleEvent(keyEvent(tcell.KeyRune, 'X'))
	a.diffEditEnd(true)
	got, _ := os.ReadFile(path)
	if string(got) != "one\ntwo\nXthree\n" {
		t.Fatalf("disk = %q, want the edit flushed", got)
	}
	if a.gitPanel.revealLine != 3 {
		t.Fatalf("revealLine = %d, want 3 (1 + caret line 2)", a.gitPanel.revealLine)
	}
}

// TestGitPanelLeaveEdit_UnsavedEditIsSaid (N-153): with auto-save off the
// leave writes nothing, so the review git sends back is the disk without
// the edit. The leave says so — naming the file and why — and the tab
// keeps its edit; nothing is written behind the user's back.
func TestGitPanelLeaveEdit_UnsavedEditIsSaid(t *testing.T) {
	a := seedGitEdit(t)
	a.autoSaveEnabled = false
	a.gitEditStart(diffEditAt{line: 2, set: true}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	a.handleEvent(keyEvent(tcell.KeyRune, 'X'))
	a.diffEditEnd(true)

	path := a.gitPanel.files[0].Path
	if got, _ := os.ReadFile(path); string(got) != "one\ntwo\nthree\n" {
		t.Fatalf("disk = %q, want it untouched with auto-save off", got)
	}
	if tab := a.tabForPath(path); tab == nil || !tab.Dirty {
		t.Fatal("the tab lost its unsaved edit")
	}
	if !strings.Contains(a.statusMsg, "f.txt isn't saved (auto-save is off)") {
		t.Fatalf("flash = %q, want the unsaved file and the reason", a.statusMsg)
	}
	if a.gitPanel.revealLine != 3 {
		t.Errorf("revealLine = %d, want 3 — the review still lands on the caret", a.gitPanel.revealLine)
	}
}

// TestGitPanelLeaveEdit_SavedEditIsNotFlashed: when the departing save
// lands there is nothing to say — the review that comes back has the edit.
func TestGitPanelLeaveEdit_SavedEditIsNotFlashed(t *testing.T) {
	a := seedGitEdit(t)
	a.autoSaveEnabled = true
	path := a.gitPanel.files[0].Path // the save's status refresh may empty the list
	a.gitEditStart(diffEditAt{line: 2, set: true}, -1)
	a.handleEvent(keyEvent(tcell.KeyRune, 'X'))
	a.statusMsg = ""
	a.diffEditEnd(true)
	if tab := a.tabForPath(path); tab == nil || tab.Dirty {
		t.Fatal("fixture: the departing auto-save did not land")
	}
	if strings.Contains(a.statusMsg, "isn't saved") {
		t.Fatalf("a saved edit was flashed as unsaved: %q", a.statusMsg)
	}
}

// TestGitPanelLeaveEdit_AnotherFileLandsAtItsTop: selecting another file
// ends the edit, and that file's review starts at its top — the edited
// file's caret line means nothing in it, and its unsaved edit is not
// what the pane is about to show, so it is not flashed either.
func TestGitPanelLeaveEdit_AnotherFileLandsAtItsTop(t *testing.T) {
	a := seedGitEdit(t)
	a.autoSaveEnabled = false
	other := filepath.Join(a.rootDir, "g.txt")
	writeFileT(t, other, "g\n")
	a.gitPanel.files = append(a.gitPanel.files, gitPanelFile{Path: other, Rel: "g.txt", Code: " M"})
	a.gitEditStart(diffEditAt{line: 2, set: true}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	a.handleEvent(keyEvent(tcell.KeyRune, 'X'))
	a.statusMsg = ""
	a.gitPanelSelect(1)
	if a.gitPanel.revealLine != 0 {
		t.Errorf("revealLine = %d, want 0 — g.txt's review would land on f.txt's caret line", a.gitPanel.revealLine)
	}
	if strings.Contains(a.statusMsg, "isn't saved") {
		t.Errorf("leaving for another file flashed f.txt: %q", a.statusMsg)
	}
}

// TestGitPanelReviewMissesEdits walks the notice's predicate: only a
// shown file whose open tab holds edits nothing is about to write — auto-
// save off, or a tab auto-save skips — and never while the pane is being
// edited (it shows the buffer then).
func TestGitPanelReviewMissesEdits(t *testing.T) {
	a := seedGitEdit(t)
	path := a.gitPanel.files[0].Path
	a.autoSaveEnabled = false
	if a.gitPanelReviewMissesEdits() {
		t.Fatal("no tab open, yet the review is said to miss edits")
	}
	a.openFile(path)
	tab := a.tabForPath(path)
	if tab == nil {
		t.Fatalf("fixture: openFile did not open %s; flash %q", path, a.statusMsg)
	}
	if a.gitPanelReviewMissesEdits() {
		t.Fatal("a clean tab is said to miss edits")
	}
	tab.InsertString("X")
	if !a.gitPanelReviewMissesEdits() {
		t.Fatal("dirty tab with auto-save off: the notice is missing")
	}

	a.autoSaveEnabled = true
	if a.gitPanelReviewMissesEdits() {
		t.Error("auto-save on: a dirty tab is seconds from saved, no notice")
	}
	tab.DiskGone = true
	if !a.gitPanelReviewMissesEdits() {
		t.Error("deleted on disk: auto-save skips it, the notice is missing")
	}
	tab.DiskGone = false
	tab.Encoding = "cp1252"
	tab.InsertString("✓") // no Windows-1252 byte for it
	if !a.gitPanelReviewMissesEdits() {
		t.Error("unencodable: auto-save skips it, the notice is missing")
	}
	tab.Encoding = ""

	a.autoSaveEnabled = false
	a.gitPanel.diffPath = filepath.Join(a.rootDir, "elsewhere.txt")
	if a.gitPanelReviewMissesEdits() {
		t.Error("the pane shows another file, yet the notice is up")
	}
	a.gitPanel.diffPath = path

	a.gitEditStart(diffEditAt{}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	if a.gitPanelReviewMissesEdits() {
		t.Error("while editing the pane shows the buffer — no notice")
	}
	a.diffEditEnd(true)
	a.gitPanel.open = false
	if a.gitPanelReviewMissesEdits() {
		t.Error("a closed panel has no review to qualify")
	}
}

// TestHandleGitPanelDiff_RevealsTheCaretAfterEditing: the first git diff
// after editing ends is scrolled so the caret's line is on screen, and
// the request is consumed.
func TestHandleGitPanelDiff_RevealsTheCaretAfterEditing(t *testing.T) {
	a := seedGitEdit(t)
	lines := []string{"diff --git a/f.txt b/f.txt", "--- a/f.txt", "+++ b/f.txt", "@@ -1,80 +1,80 @@"}
	for i := 0; i < 80; i++ {
		lines = append(lines, " l"+itoa(i))
	}
	a.gitPanel.revealLine = 61
	a.handleGitPanelDiff(&gitPanelDiffEvent{path: a.gitPanel.files[0].Path, lines: lines, ws: a.diffIgnoreWS})
	if a.gitPanel.revealLine != 0 {
		t.Error("revealLine not consumed")
	}
	_, _, _, ph := a.gitPanelRect()
	if r := 4 + 60; r < a.gitPanel.diffScroll || r >= a.gitPanel.diffScroll+ph-1 {
		t.Fatalf("row %d not on screen (scroll %d, %d rows)", r, a.gitPanel.diffScroll, ph-1)
	}
}

// TestGitEditStart_RealRepository runs the HEAD read against a real
// repository: a committed file edited on disk compares against its
// committed text, and a file in a subfolder resolves from the root.
func TestGitEditStart_RealRepository(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	sub := filepath.Join(repo, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(sub, "f.txt")
	writeFileT(t, path, "one\nthree\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "init")
	writeFileT(t, path, "one\ntwo\nthree\n")

	a := newTestApp(t, repo)
	a.gitPanel.open = true
	a.gitPanel.files = []gitPanelFile{{Path: path, Rel: "pkg/f.txt", Code: " M"}}
	a.draw()
	a.gitEditStart(diffEditAt{}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	if !reflect.DeepEqual(a.diffEdit.s.old, []string{"one", "three"}) {
		t.Fatalf("old side = %q, want HEAD's text", a.diffEdit.s.old)
	}
	if got := strings.Join(a.gitPanel.diffLines, "\n"); !strings.Contains(got, "\n+two\n") {
		t.Fatalf("listing:\n%s", got)
	}
}

// TestGitEdit_EmptiedListKeepsTheEditedPane: an edit that reverts the
// file to HEAD empties the panel's list once auto-save lands it; the
// pane being edited must keep its text rather than throw the user out.
func TestGitEdit_EmptiedListKeepsTheEditedPane(t *testing.T) {
	a := seedGitEdit(t)
	a.gitEditStart(diffEditAt{}, -1)
	if !a.diffEditOn(diffSurfGit) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	live := a.gitPanel.diffLines
	a.setGitPanelFiles(nil)
	if !sameSlice(a.gitPanel.diffLines, live) {
		t.Fatal("an emptied file list cleared the edited pane")
	}
	a.diffEditAfterEvent()
	if !a.diffEditOn(diffSurfGit) {
		t.Fatal("an emptied file list ended editing")
	}
}
