// =============================================================================
// File: internal/app/moveundo_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// movedFixture is copyToFixture with a.txt open and already moved into pkg/.
func movedFixture(t *testing.T) (a *App, root string) {
	t.Helper()
	a, root, _ = copyToFixture(t)
	a.openFile(filepath.Join(root, "a.txt"))
	a.startMove([]string{filepath.Join(root, "a.txt")}, filepath.Join(root, "pkg"), nil)
	gone(t, filepath.Join(root, "a.txt"))
	return a, root
}

// TestUndoMove_TakesTheTabAlong: the file goes back and so does its tab, with
// text typed since the move still in it. The row then has nothing left.
func TestUndoMove_TakesTheTabAlong(t *testing.T) {
	a, root := movedFixture(t)
	typeInto(a, "new ")
	if got := a.undoMoveLabel(); got != "Undo move of a.txt" || !a.hasMoveUndo() {
		t.Errorf("row = %q, enabled %v", got, a.hasMoveUndo())
	}
	a.menuUndoMove()
	was := filepath.Join(root, "a.txt")
	gone(t, filepath.Join(root, "pkg/a.txt"))
	if got := readString(t, was); got != "alpha\n" {
		t.Errorf("content = %q", got)
	}
	if tab := a.activeTabPtr(); tab.Path != was || !tab.Dirty {
		t.Errorf("tab at %s dirty=%v, want %s with its edit unsaved", tab.Path, tab.Dirty, was)
	}
	if want := "Moved a.txt back to " + filepath.Base(root) + "/"; a.statusMsg != want {
		t.Errorf("flash = %q, want %q", a.statusMsg, want)
	}
	if a.hasMoveUndo() || a.undoMoveLabel() != "Undo move" {
		t.Error("the slot is still full after the undo")
	}
	a.undoMove()
	if a.statusMsg != "No move to undo" {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestUndoMove_NewNameGoesBackToTheOldOne: a move that had to rename to keep
// both gives the file its own name again.
func TestUndoMove_NewNameGoesBackToTheOldOne(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	if err := os.WriteFile(filepath.Join(elsewhere, "a.txt"), []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.startMove([]string{filepath.Join(root, "a.txt")}, elsewhere, nil)
	m := a.modal.(*confirmModal)
	a.closeModal()
	m.callback(a)
	readString(t, filepath.Join(elsewhere, "a copy.txt"))
	a.undoMove()
	gone(t, filepath.Join(elsewhere, "a copy.txt"))
	if got := readString(t, filepath.Join(root, "a.txt")); got != "alpha\n" {
		t.Errorf("a.txt = %q", got)
	}
	if got := readString(t, filepath.Join(elsewhere, "a.txt")); got != "theirs" {
		t.Errorf("the other a.txt now reads %q", got)
	}
}

// TestUndoMove_NeverOverwrites: a name taken since is a refusal that leaves
// both files alone, and the undo works once the name is free again.
func TestUndoMove_NeverOverwrites(t *testing.T) {
	a, root := movedFixture(t)
	was, now := filepath.Join(root, "a.txt"), filepath.Join(root, "pkg/a.txt")
	if err := os.WriteFile(was, []byte("newer"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.undoMove()
	if got := readString(t, was); got != "newer" {
		t.Fatalf("the undo overwrote a file: %q", got)
	}
	readString(t, now)
	if !strings.HasPrefix(a.statusMsg, "Move not undone: a.txt: a.txt already exists") {
		t.Errorf("flash = %q", a.statusMsg)
	}
	if err := os.Remove(was); err != nil {
		t.Fatal(err)
	}
	a.undoMove()
	gone(t, now)
	if got := readString(t, was); got != "alpha\n" {
		t.Errorf("a.txt = %q", got)
	}
}

// TestUndoMove_WhatCantGoBack: a moved file deleted since, and a folder to
// return to that no longer exists. Each says which it is.
func TestUndoMove_WhatCantGoBack(t *testing.T) {
	a, root := movedFixture(t)
	if err := os.Remove(filepath.Join(root, "pkg/a.txt")); err != nil {
		t.Fatal(err)
	}
	a.undoMove()
	if !strings.Contains(a.statusMsg, "a.txt is no longer where it was moved to") || a.hasMoveUndo() {
		t.Errorf("flash = %q, slot full = %v", a.statusMsg, a.hasMoveUndo())
	}

	deep := filepath.Join(root, "pkg/deep")
	a.startMove([]string{filepath.Join(deep, "x.md")}, root, nil)
	if err := os.Remove(deep); err != nil {
		t.Fatal(err)
	}
	a.undoMove()
	if want := "Move not undone: x.md: " + displayPath(deep) + " no longer exists"; a.statusMsg != want {
		t.Errorf("flash = %q, want %q", a.statusMsg, want)
	}
	readString(t, filepath.Join(root, "x.md"))
	if !a.hasMoveUndo() {
		t.Error("the way back was dropped with the file still out of place")
	}
}

// TestUndoMove_FollowsRenames: renaming the folder a file went to, and the
// folder it came from, moves both ends of the way back. A different file that
// took the old name and was renamed does not.
func TestUndoMove_FollowsRenames(t *testing.T) {
	a, root, _ := copyToFixture(t)
	a.startMove([]string{filepath.Join(root, "pkg/deep/x.md")}, root, nil)
	a.doRenameFolder(filepath.Join(root, "pkg/deep"), "inner")
	a.doRenameFile(filepath.Join(root, "x.md"), "y.md")
	a.undoMove()
	if got := readString(t, filepath.Join(root, "pkg/inner/x.md")); got != "# x\n" {
		t.Errorf("x.md = %q", got)
	}
	gone(t, filepath.Join(root, "y.md"))

	a, root = movedFixture(t)
	was := filepath.Join(root, "a.txt")
	if err := os.WriteFile(was, []byte("another"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.doRenameFile(was, "b.txt")
	a.undoMove()
	if got := readString(t, was); got != "alpha\n" {
		t.Errorf("a.txt = %q", got)
	}
	if got := readString(t, filepath.Join(root, "b.txt")); got != "another" {
		t.Errorf("b.txt = %q", got)
	}
}

// TestUndoMove_SeveralFolders: items gathered from different folders each go
// back to their own, and the receipt names no single one.
func TestUndoMove_SeveralFolders(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	srcs := []string{filepath.Join(root, "a.txt"), filepath.Join(root, "pkg/one.go")}
	a.startMove(srcs, elsewhere, nil)
	if got := a.undoMoveLabel(); got != "Undo move of 2 items" {
		t.Errorf("row = %q", got)
	}
	a.undoMove()
	for _, p := range srcs {
		readString(t, p)
	}
	if a.statusMsg != "Moved 2 items back to where they were" {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestUndoMove_AcrossDisks: the way back crosses disks as the move did. While
// a cross-disk move runs, the one before it can't be undone.
func TestUndoMove_AcrossDisks(t *testing.T) {
	a, root := movedFixture(t)
	otherDisk(t)
	elsewhere, src := t.TempDir(), filepath.Join(root, "pkg/deep")
	a.startMove([]string{src}, elsewhere, nil)
	if a.hasMoveUndo() {
		t.Error("an earlier move is offered for undo while this one runs")
	}
	finish := func() {
		a.handleMoveCopied(waitForEvent[*moveCopiedEvent](t, a))
		a.handleMoveDone(waitForEvent[*moveDoneEvent](t, a))
	}
	finish()
	gone(t, src)
	a.undoMove()
	finish()
	gone(t, filepath.Join(elsewhere, "deep"))
	readString(t, filepath.Join(src, "x.md"))
	if !strings.HasPrefix(a.statusMsg, "Moved deep back to ") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestUndoMove_KeptOriginalIsNotOffered: a cross-disk move that left the
// original behind, because it changed, has no free place to go back to.
func TestUndoMove_KeptOriginalIsNotOffered(t *testing.T) {
	a, root, elsewhere := copyToFixture(t)
	otherDisk(t)
	src := filepath.Join(root, "a.txt")
	a.startMove([]string{src}, elsewhere, nil)
	e := waitForEvent[*moveCopiedEvent](t, a)
	if err := os.WriteFile(src, []byte("changed since"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.handleMoveCopied(e)
	a.handleMoveDone(waitForEvent[*moveDoneEvent](t, a))
	if a.hasMoveUndo() {
		t.Errorf("offered: %q", a.undoMoveLabel())
	}
}

// TestPlainUndo_MeansTheMoveOnlyInTheTree: Esc u takes the move back while the
// tree has the keyboard and no text was edited since. Otherwise it is the
// text's, as it always was.
func TestPlainUndo_MeansTheMoveOnlyInTheTree(t *testing.T) {
	a, root := movedFixture(t)
	moved := filepath.Join(root, "pkg/a.txt")
	if a.hasUndo() {
		t.Error("Undo is offered from the editor, where nothing was edited")
	}
	a.menuUndo()
	readString(t, moved)

	// An edit after the move: a later click into the tree changes nothing.
	typeInto(a, "typo ")
	a.treeFocus = true
	a.menuUndo()
	readString(t, moved)
	if got := a.activeTabPtr().Buffer.String(); got != "alpha\n" {
		t.Errorf("text = %q, want the typing undone", got)
	}

	// With the move the last thing that happened, it is the move's, and the
	// receipt had said so.
	a.startMove([]string{filepath.Join(root, "pkg/one.go")}, root, nil)
	if !strings.HasSuffix(a.statusMsg, "esc u takes it back") {
		t.Errorf("receipt = %q", a.statusMsg)
	}
	if !a.hasUndo() {
		t.Error("the Undo row is off")
	}
	a.menuUndo()
	readString(t, filepath.Join(root, "pkg/one.go"))
	gone(t, filepath.Join(root, "one.go"))
}
