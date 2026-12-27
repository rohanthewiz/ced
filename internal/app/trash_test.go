// =============================================================================
// File: internal/app/trash_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeTrash points the seam at a temp folder and returns it.
func fakeTrash(t *testing.T) string {
	t.Helper()
	bin, prev := t.TempDir(), trashPut
	trashPut = func(p string) error { return os.Rename(p, filepath.Join(bin, filepath.Base(p))) }
	t.Cleanup(func() { trashPut = prev })
	return bin
}

// TestTrash_SavesEditsThenClosesTheTab: no question is asked, and the unsaved
// text is in the trashed file rather than lost.
func TestTrash_SavesEditsThenClosesTheTab(t *testing.T) {
	a, root, _ := copyToFixture(t)
	bin := fakeTrash(t)
	a.openFile(filepath.Join(root, "a.txt"))
	typeInto(a, "edited ")
	a.menuTrashFile()
	if a.modal != nil {
		t.Fatalf("asked a question: %T", a.modal)
	}
	a.handleTrashDone(waitForEvent[*trashDoneEvent](t, a))
	if got := readString(t, filepath.Join(bin, "a.txt")); got != "edited alpha\n" {
		t.Errorf("trashed %q, want the unsaved edit in it", got)
	}
	if len(a.tabs) != 0 || a.statusMsg != "Moved a.txt to the Trash" {
		t.Errorf("%d tabs, flash %q", len(a.tabs), a.statusMsg)
	}
}

// TestTrash_FolderClosesTabsInside, and the active folder falls back to the
// project so New file doesn't aim into the Trash's old path.
func TestTrash_FolderClosesTabsInside(t *testing.T) {
	a, root, _ := copyToFixture(t)
	fakeTrash(t)
	a.openFile(filepath.Join(root, "a.txt"))
	a.openFile(filepath.Join(root, "pkg/one.go"))
	if got := a.trashFolderLabel(); got != "Trash folder (pkg/)" {
		t.Errorf("label = %q", got)
	}
	a.menuTrashFolder()
	a.handleTrashDone(waitForEvent[*trashDoneEvent](t, a))
	gone(t, filepath.Join(root, "pkg"))
	if len(a.tabs) != 1 || a.activeFolder != a.rootDir {
		t.Errorf("%d tabs, active folder %s", len(a.tabs), a.activeFolder)
	}
}

// TestTrash_KeepsATabTypedIntoMeanwhile: text typed between the click and the
// answer exists only in that tab.
func TestTrash_KeepsATabTypedIntoMeanwhile(t *testing.T) {
	a, root, _ := copyToFixture(t)
	fakeTrash(t)
	a.openFile(filepath.Join(root, "a.txt"))
	a.menuTrashFile()
	e := waitForEvent[*trashDoneEvent](t, a)
	typeInto(a, "late")
	a.handleTrashDone(e)
	if len(a.tabs) != 1 || !a.tabs[0].Dirty {
		t.Error("the tab closed over unsaved text")
	}
}

// TestTrash_FailureNeverDeletes: the file stays, its tab stays, and the
// reason is shown. The project itself is refused outright.
func TestTrash_FailureNeverDeletes(t *testing.T) {
	a, root, _ := copyToFixture(t)
	src := filepath.Join(root, "a.txt")
	prev := trashPut
	trashPut = func(string) error { return errors.New("no Trash here") }
	t.Cleanup(func() { trashPut = prev })
	a.openFile(src)
	a.trashPaths([]string{src})
	a.handleTrashDone(waitForEvent[*trashDoneEvent](t, a))
	readString(t, src)
	if len(a.tabs) != 1 || a.statusMsg != "Not moved to the Trash: a.txt (no Trash here)" {
		t.Errorf("%d tabs, flash %q", len(a.tabs), a.statusMsg)
	}
	a.trashPaths([]string{root})
	if !strings.Contains(a.statusMsg, "open project") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestTrash_AsksWhenTheDiskMovedOn: a tab whose file also changed on disk is
// not saved over it silently; nothing is trashed until that is answered.
func TestTrash_AsksWhenTheDiskMovedOn(t *testing.T) {
	a, root, _ := copyToFixture(t)
	fakeTrash(t)
	src := filepath.Join(root, "a.txt")
	a.openFile(src)
	typeInto(a, "mine ")
	if err := os.WriteFile(src, []byte("someone else's longer text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.menuTrashFile()
	if a.modal == nil {
		t.Error("no question about the changed file")
	}
	if got := readString(t, src); got != "someone else's longer text\n" {
		t.Errorf("file = %q", got)
	}
}
