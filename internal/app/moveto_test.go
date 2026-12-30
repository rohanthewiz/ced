// =============================================================================
// File: internal/app/moveto_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// waitForEvent drains the screen's queue until an event of type T arrives.
func waitForEvent[T tcell.Event](t *testing.T, a *App) T {
	t.Helper()
	deadline := time.Now().Add(testWait)
	for time.Now().Before(deadline) {
		if ev, ok := a.screen.PollEvent().(T); ok {
			return ev
		}
	}
	var none T
	t.Fatalf("timed out waiting for %T", none)
	return none
}

// otherDisk makes every rename answer EXDEV, as between two filesystems.
func otherDisk(t *testing.T) {
	t.Helper()
	prev := moveRename
	moveRename = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { moveRename = prev })
}

// gone fails unless nothing is at path.
func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("%s is still there (%v)", path, err)
	}
}

// typeInto edits the active tab so it has unsaved text.
func typeInto(a *App, text string) {
	a.activeTabPtr().InsertString(text)
}

// TestMoveTo_FileAndItsTab: the file moves, and its open tab goes along with
// its unsaved text still unsaved, so the next save lands in the new place.
func TestMoveTo_FileAndItsTab(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	src, dest := filepath.Join(root, "a.txt"), filepath.Join(elsewhere, "a.txt")
	a.openFile(src)
	typeInto(a, "new ")
	a.menuMoveFileTo()
	submitCopyTo(t, a, elsewhere)

	gone(t, src)
	if got := readString(t, dest); got != "alpha\n" {
		t.Errorf("moved content = %q", got)
	}
	tab := a.activeTabPtr()
	if tab.Path != dest || !tab.Dirty {
		t.Fatalf("tab at %s dirty=%v, want %s with its edit unsaved", tab.Path, tab.Dirty, dest)
	}
	if !a.saveTabAt(a.activeTab) {
		t.Fatalf("save after the move: %s", a.statusMsg)
	}
	if got := readString(t, dest); got != "new alpha\n" {
		t.Errorf("saved %q", got)
	}
	gone(t, src)
}

// TestMoveHere_MovesTheClipboard: Copy, then Move here on a folder row. The
// clipboard empties, so Paste isn't left offering paths that are gone.
func TestMoveHere_MovesTheClipboard(t *testing.T) {
	a, root, _ := copyToFixture(t)
	a.copyToFileClip(filepath.Join(root, "a.txt"))
	if got := a.moveHereLabel(); got != "Move a.txt here" {
		t.Errorf("label = %q", got)
	}
	n, ok := a.tree.Reveal(filepath.Join(root, "pkg"))
	if !ok {
		t.Fatal("pkg not in the tree")
	}
	ctxMoveHere(a, n)
	gone(t, filepath.Join(root, "a.txt"))
	readString(t, filepath.Join(root, "pkg", "a.txt"))
	if a.hasFileClip() || a.clipKind != clipNone {
		t.Error("the file clipboard still holds the moved path")
	}
	if !strings.HasPrefix(a.statusMsg, "Moved a.txt to ") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestMoveFolder_TakesTabsAndActiveFolder: everything ced knew by the old
// path follows a folder that stays in the project.
func TestMoveFolder_TakesTabsAndActiveFolder(t *testing.T) {
	a, root, _ := copyToFixture(t)
	a.openFile(filepath.Join(root, "pkg/deep/x.md")) // active folder: pkg/deep
	if err := os.Mkdir(filepath.Join(root, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	a.startMove([]string{filepath.Join(root, "pkg")}, filepath.Join(root, "lib"), nil)
	moved := filepath.Join(root, "lib/pkg/deep")
	if got := a.activeTabPtr().Path; got != filepath.Join(moved, "x.md") {
		t.Errorf("tab = %s", got)
	}
	if a.activeFolder != moved {
		t.Errorf("active folder = %s, want %s", a.activeFolder, moved)
	}
	// Out of the project, the active folder can't follow.
	a.startMove([]string{filepath.Join(root, "lib")}, t.TempDir(), nil)
	if a.activeFolder != a.rootDir {
		t.Errorf("active folder = %s, want the project", a.activeFolder)
	}
}

// TestMove_TakenNameAsks: a collision is a question that names the new name.
// No moves nothing; Yes keeps both.
func TestMove_TakenNameAsks(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	src := filepath.Join(root, "a.txt")
	if err := os.WriteFile(filepath.Join(elsewhere, "a.txt"), []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.startMove([]string{src}, elsewhere, nil)
	m, ok := a.modal.(*confirmModal)
	if !ok || !strings.Contains(m.message, `"a copy.txt"`) {
		t.Fatalf("modal = %#v, want a question naming the new name", a.modal)
	}
	readString(t, src) // nothing moved while it asks
	a.closeModal()
	m.callback(a)
	gone(t, src)
	if got := readString(t, filepath.Join(elsewhere, "a.txt")); got != "theirs" {
		t.Errorf("the file already there now reads %q", got)
	}
	if got := readString(t, filepath.Join(elsewhere, "a copy.txt")); got != "alpha\n" {
		t.Errorf("moved file = %q", got)
	}
	if !strings.HasSuffix(a.statusMsg, " as a copy.txt") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestMove_Refusals: each impossible move says why and touches nothing.
func TestMove_Refusals(t *testing.T) {
	a, root, _ := copyToFixture(t)
	pkg, file := filepath.Join(root, "pkg"), filepath.Join(root, "a.txt")
	for _, c := range []struct {
		src, dest, want string
	}{
		{pkg, filepath.Join(pkg, "deep"), "into itself"},
		{file, root, "already in"},
		{filepath.Join(root, "nope"), pkg, "no longer exists"},
		{root, t.TempDir(), "open project"},
	} {
		a.startMove([]string{c.src}, c.dest, nil)
		if !strings.Contains(a.statusMsg, c.want) || a.modal != nil {
			t.Errorf("%s → %s: flash %q, modal %T; want %q", c.src, c.dest, a.statusMsg, a.modal, c.want)
		}
	}
	a.moveToTyped([]string{pkg}, file, nil)
	if !strings.Contains(a.statusMsg, "is a file") {
		t.Errorf("flash = %q", a.statusMsg)
	}
	readString(t, filepath.Join(pkg, "one.go"))
	readString(t, file)
}

// TestMoveTo_CreatesTheFolderAfterAsking: a missing destination is created
// only on Yes.
func TestMoveTo_CreatesTheFolderAfterAsking(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	dest := filepath.Join(elsewhere, "new", "place")
	a.moveToTyped([]string{filepath.Join(root, "a.txt")}, dest, nil)
	m, ok := a.modal.(*confirmModal)
	if !ok {
		t.Fatalf("modal = %T, want a confirm", a.modal)
	}
	gone(t, dest)
	a.closeModal()
	m.callback(a)
	readString(t, filepath.Join(dest, "a.txt"))
}

// TestTreeMarks_MoveSet: a ticked folder and a file inside it are one move,
// and the marks clear with it.
func TestTreeMarks_MoveSet(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	for _, p := range []string{"pkg", "pkg/one.go", "a.txt"} {
		n, ok := a.tree.Reveal(filepath.Join(root, p))
		if !ok {
			t.Fatalf("%s not in the tree", p)
		}
		a.tree.SetMark(n, true)
	}
	actionItem(t, a.treeMarkActionItems(a.treeMarkTargets()), "Move 3 items to…").run(a)
	submitCopyTo(t, a, elsewhere)
	readString(t, filepath.Join(elsewhere, "a.txt"))
	readString(t, filepath.Join(elsewhere, "pkg/one.go"))
	if a.tree.MarkCount() != 0 || strings.Contains(a.statusMsg, "failed") {
		t.Errorf("marks = %d, flash = %q", a.tree.MarkCount(), a.statusMsg)
	}
}

// TestMove_AcrossDisks: copy, switch the tab, delete. A tab edited while the
// copy ran keeps its text and saves to the new file.
func TestMove_AcrossDisks(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	otherDisk(t)
	src := filepath.Join(root, "pkg")
	a.openFile(filepath.Join(src, "one.go"))
	a.startMove([]string{src}, elsewhere, nil)
	e := waitForEvent[*moveCopiedEvent](t, a)
	readString(t, filepath.Join(src, "one.go")) // still there until the tabs switch
	typeInto(a, "// x\n")
	a.handleMoveCopied(e)
	if got := a.activeTabPtr().Path; got != filepath.Join(elsewhere, "pkg/one.go") {
		t.Errorf("tab = %s", got)
	}
	a.handleMoveDone(waitForEvent[*moveDoneEvent](t, a))
	gone(t, src)
	readString(t, filepath.Join(elsewhere, "pkg/deep/x.md"))
	if _, changed := diskChangedUnderTab(a.activeTabPtr()); changed {
		t.Error("the moved tab thinks its file changed on disk")
	}
	if !strings.HasPrefix(a.statusMsg, "Moved pkg to ") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestMove_AcrossDisksKeepsAChangedFile is the data-loss guard end to end: a
// file saved while its copy was being made stays, its tab stays with it, and
// the receipt says so.
func TestMove_AcrossDisksKeepsAChangedFile(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	otherDisk(t)
	src := filepath.Join(root, "a.txt")
	a.openFile(src)
	a.startMove([]string{src}, elsewhere, nil)
	e := waitForEvent[*moveCopiedEvent](t, a)
	typeInto(a, "late ")
	if !a.saveTabAt(a.activeTab) {
		t.Fatal(a.statusMsg)
	}
	a.handleMoveCopied(e)
	a.handleMoveDone(waitForEvent[*moveDoneEvent](t, a))
	if got := readString(t, src); got != "late alpha\n" {
		t.Errorf("original = %q", got)
	}
	if got := a.activeTabPtr().Path; got != src {
		t.Errorf("tab = %s, want it to stay with the newer file", got)
	}
	if !strings.Contains(a.statusMsg, "original kept") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestPathMoved_TellsTheLanguageServer: the old document closes and the new
// one opens, for a rename as for a move. Rewriting Tab.Path alone left the
// server on the old file, and no later edit was sent for the new one.
func TestPathMoved_TellsTheLanguageServer(t *testing.T) {
	a, root, _ := copyToFixture(t)
	fake := &fakeLSPConn{}
	a.lsp.dead = false
	a.lspInstall(lspGoServerID, fake)
	was := filepath.Join(root, "pkg/one.go")
	a.openFile(was)
	a.doRenameFile(was, "two.go")
	now := filepath.Join(root, "pkg/two.go")
	fake.mu.Lock()
	calls := strings.Join(fake.calls, "\n")
	fake.mu.Unlock()
	// The fake records base names.
	if !strings.Contains(calls, "didClose:one.go") || !strings.Contains(calls, "didOpen:two.go") {
		t.Errorf("calls:\n%s", calls)
	}
	if _, open := a.lsp.versions[now]; !open {
		t.Error("the renamed file has no document, so its edits would never be sent")
	}
}

// TestMoveReceipt pins the wording of the mixed outcomes.
func TestMoveReceipt(t *testing.T) {
	one := []copyPlanItem{{src: "/s/a", dest: "/d/a"}}
	for want, run := range map[string]*moveRun{
		"Moved a to /d":                                                      {into: "/d", moved: one},
		"Move failed: b: permission denied":                                  {into: "/d", failed: []string{"b"}, err: syscall.EACCES},
		"Moved a to /d; failed: b (permission denied)":                       {into: "/d", moved: one, failed: []string{"b"}, err: syscall.EACCES},
		"Moved a to /d; the original couldn't be deleted: permission denied": {into: "/d", moved: one, delErr: syscall.EACCES},
		"Moved a to /d (2 already there) (1 no longer exist)":                {into: "/d", moved: one, already: 2, missing: 1},
	} {
		if got := moveReceipt(run, run.into); got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
}
