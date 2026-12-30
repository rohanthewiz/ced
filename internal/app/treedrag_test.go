// =============================================================================
// File: internal/app/treedrag_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// The gestures here go through handleEvent, press to release, because the
// faults this file guards against live in the router: which event owns the
// button, and what a held motion is taken for.

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// treeMouse sends one mouse report at a row of the tree and draws, as the
// event loop does.
func treeMouse(a *App, y int, btn tcell.ButtonMask) {
	sx, _, _, _ := a.sidebarRect()
	a.handleEvent(tcell.NewEventMouse(sx+6, y, btn, tcell.ModNone))
	a.draw()
}

// dragRow presses on one screen row, passes over the rows given, and leaves
// the button down on the last.
func dragRow(a *App, from int, over ...int) {
	treeMouse(a, from, tcell.Button1)
	for _, y := range over {
		treeMouse(a, y, tcell.Button1)
	}
}

// answerYes takes the open question's Yes.
func answerYes(t *testing.T, a *App) {
	t.Helper()
	m, ok := a.modal.(*confirmModal)
	if !ok {
		t.Fatalf("modal = %T, want a question; status %q", a.modal, a.statusMsg)
	}
	m.yes(a)
}

// TestTreeDrag_MovesAfterAsking is the whole gesture: nothing opens, the
// folder lights up, the drop asks, Yes moves, and Esc u brings it back.
func TestTreeDrag_MovesAfterAsking(t *testing.T) {
	a, idx := markApp(t)
	root := a.tree.Root.Path
	from, to := treeRowY(t, a, idx["a.txt"]), treeRowY(t, a, idx["sub"])
	dragRow(a, from, from-1, to)
	if len(a.tabs) != 0 {
		t.Errorf("%d tabs opened on the way", len(a.tabs))
	}
	if a.tree.DropDir != idx["sub"].Path {
		t.Errorf("DropDir = %q, want sub", a.tree.DropDir)
	}
	if got := a.statusMessage(); got != "Move a.txt to sub/ · esc cancels" {
		t.Errorf("status = %q", got)
	}
	treeMouse(a, to, tcell.ButtonNone)
	readString(t, filepath.Join(root, "a.txt")) // nothing moves while it asks
	m, ok := a.modal.(*confirmModal)
	if !ok {
		t.Fatalf("modal = %T, want a question", a.modal)
	}
	if want := "Move a.txt from " + filepath.Base(root) + "/ to sub/?"; m.message != want || m.hover != 0 {
		t.Errorf("question = %q (default %d), want %q on No", m.message, m.hover, want)
	}
	if a.dragMode != "" || a.tree.DropDir != "" {
		t.Errorf("the drag is still on: %q, %q", a.dragMode, a.tree.DropDir)
	}
	answerYes(t, a)
	gone(t, filepath.Join(root, "a.txt"))
	readString(t, filepath.Join(root, "sub/a.txt"))
	a.menuUndo()
	readString(t, filepath.Join(root, "a.txt"))
}

// TestTreeDrag_NoLeavesItAlone: the default answer moves nothing.
func TestTreeDrag_NoLeavesItAlone(t *testing.T) {
	a, idx := markApp(t)
	to := treeRowY(t, a, idx["sub"])
	dragRow(a, treeRowY(t, a, idx["a.txt"]), to)
	treeMouse(a, to, tcell.ButtonNone)
	a.handleEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if a.modal != nil {
		t.Fatalf("modal = %T after Enter", a.modal)
	}
	readString(t, idx["a.txt"].Path)
}

// TestTreeDrag_WhereADropGoes: a file's row stands for the folder around it,
// the project's row for the project, and a collapsed folder opens so the moved
// row can be seen.
func TestTreeDrag_WhereADropGoes(t *testing.T) {
	a, idx := markApp(t)
	root := a.tree.Root.Path
	onX := treeRowY(t, a, idx["x.txt"])
	dragRow(a, treeRowY(t, a, idx["b.txt"]), onX)
	treeMouse(a, onX, tcell.ButtonNone)
	answerYes(t, a)
	readString(t, filepath.Join(root, "sub/b.txt"))

	_, sy, _, sh := a.sidebarRect()
	off, _ := a.tree.ListRows(sh)
	project := sy + off - 1
	dragRow(a, treeRowY(t, a, idx["x.txt"]), project)
	treeMouse(a, project, tcell.ButtonNone)
	answerYes(t, a)
	readString(t, filepath.Join(root, "x.txt"))

	a.tree.Toggle(idx["sub"])
	to := treeRowY(t, a, idx["sub"])
	dragRow(a, treeRowY(t, a, idx["c.txt"]), to)
	treeMouse(a, to, tcell.ButtonNone)
	answerYes(t, a)
	readString(t, filepath.Join(root, "sub/c.txt"))
	if !idx["sub"].Expanded || a.tree.Selected != idx["sub"] {
		t.Error("the folder it went into is not open under the cursor")
	}
}

// TestTreeDrag_TickedRowsGoTogether: dragging one of the ticked rows takes
// them all and clears the ticks; dragging another row takes only itself.
func TestTreeDrag_TickedRowsGoTogether(t *testing.T) {
	a, idx := markApp(t)
	root := a.tree.Root.Path
	a.tree.SetMark(idx["a.txt"], true)
	a.tree.SetMark(idx["b.txt"], true)
	to := treeRowY(t, a, idx["sub"])
	dragRow(a, treeRowY(t, a, idx["c.txt"]), to)
	if got := a.statusMessage(); !strings.HasPrefix(got, "Move c.txt to") {
		t.Errorf("status = %q", got)
	}
	a.treeDragCancel()
	treeMouse(a, to, tcell.ButtonNone)

	dragRow(a, treeRowY(t, a, idx["b.txt"]), to)
	treeMouse(a, to, tcell.ButtonNone)
	answerYes(t, a)
	readString(t, filepath.Join(root, "sub/a.txt"))
	readString(t, filepath.Join(root, "sub/b.txt"))
	readString(t, filepath.Join(root, "c.txt"))
	if a.tree.MarkCount() != 0 {
		t.Errorf("%d ticks left on paths that are gone", a.tree.MarkCount())
	}
}

// TestTreeDrag_PlacesThatMoveNothing: the folder it is in, itself, the blank
// under the list and the editor. None lights up, asks, or moves.
func TestTreeDrag_PlacesThatMoveNothing(t *testing.T) {
	a, idx := markApp(t)
	sx, sy, sw, sh := a.sidebarRect()
	for _, c := range []struct {
		name, drag string
		x, y       int
		want       string
	}{
		{"the folder it is in", "a.txt", sx + 6, treeRowY(t, a, idx["b.txt"]), "already in"},
		{"itself", "sub", sx + 6, treeRowY(t, a, idx["x.txt"]), "into itself"},
		{"blank space", "a.txt", sx + 6, sy + sh - 1, "Nothing moved"},
		{"the editor", "a.txt", sx + sw + 10, treeRowY(t, a, idx["sub"]), "Nothing moved"},
	} {
		treeMouse(a, treeRowY(t, a, idx[c.drag]), tcell.Button1)
		a.handleEvent(tcell.NewEventMouse(c.x, c.y, tcell.Button1, tcell.ModNone))
		a.draw()
		if a.tree.DropDir != "" {
			t.Errorf("%s: %q is lit", c.name, a.tree.DropDir)
		}
		a.handleEvent(tcell.NewEventMouse(c.x, c.y, tcell.ButtonNone, tcell.ModNone))
		if a.modal != nil || !strings.Contains(a.statusMsg, c.want) {
			t.Errorf("%s: modal %T, status %q, want %q", c.name, a.modal, a.statusMsg, c.want)
		}
	}
	for _, n := range idx {
		if _, err := os.Lstat(n.Path); err != nil {
			t.Errorf("%s moved: %v", n.Name, err)
		}
	}
}

// TestTreeDrag_TakenNameAsksOnce: the keep-both question already says what
// moves and where, so it replaces the drop's own.
func TestTreeDrag_TakenNameAsksOnce(t *testing.T) {
	a, idx := markApp(t)
	if err := writeFile(filepath.Join(idx["sub"].Path, "a.txt"), "theirs"); err != nil {
		t.Fatal(err)
	}
	to := treeRowY(t, a, idx["sub"])
	dragRow(a, treeRowY(t, a, idx["a.txt"]), to)
	treeMouse(a, to, tcell.ButtonNone)
	if m, ok := a.modal.(*confirmModal); !ok || !strings.Contains(m.message, `"a copy.txt"`) {
		t.Fatalf("modal = %#v, want the keep-both question", a.modal)
	}
	answerYes(t, a)
	if a.modal != nil {
		t.Errorf("a second question: %T", a.modal)
	}
	readString(t, filepath.Join(idx["sub"].Path, "a copy.txt"))
}

// TestTreeDrag_EscCancels: Esc ends the drag, and the motion and release that
// follow, with the button still down, do nothing at all.
func TestTreeDrag_EscCancels(t *testing.T) {
	a, idx := markApp(t)
	to := treeRowY(t, a, idx["sub"])
	dragRow(a, treeRowY(t, a, idx["a.txt"]), to)
	a.handleEvent(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
	a.draw()
	if a.tree.DropDir != "" || a.treeDragStatus() != "" {
		t.Errorf("still dragging: %q, %q", a.tree.DropDir, a.treeDragStatus())
	}
	treeMouse(a, treeRowY(t, a, idx["c.txt"]), tcell.Button1)
	treeMouse(a, to, tcell.ButtonNone)
	if a.modal != nil || len(a.tabs) != 0 || !idx["sub"].Expanded || a.dragMode != "" {
		t.Errorf("after Esc: modal %T, %d tabs, sub open %v, mode %q", a.modal, len(a.tabs), idx["sub"].Expanded, a.dragMode)
	}
}

// TestTreePress_HeldMotionIsNotANewPress is the fault this found: a press in
// the tree claimed no gesture, so every row the pointer crossed with the
// button down was clicked, opening files and folding folders.
func TestTreePress_HeldMotionIsNotANewPress(t *testing.T) {
	a, idx := markApp(t)
	_, sy, _, sh := a.sidebarRect()
	below := sy + sh - 1
	treeMouse(a, below, tcell.Button1) // the blank space under the list
	for _, name := range []string{"c.txt", "b.txt", "a.txt", "sub"} {
		treeMouse(a, treeRowY(t, a, idx[name]), tcell.Button1)
	}
	treeMouse(a, treeRowY(t, a, idx["sub"]), tcell.ButtonNone)
	if len(a.tabs) != 0 || !idx["sub"].Expanded || a.modal != nil {
		t.Errorf("%d tabs opened, sub open %v, modal %T", len(a.tabs), idx["sub"].Expanded, a.modal)
	}
	// A shaky hand along one row is still a click on it.
	y, sx := treeRowY(t, a, idx["a.txt"]), 0
	sx, _, _, _ = a.sidebarRect()
	for _, x := range []int{6, 7, 5} {
		a.handleEvent(tcell.NewEventMouse(sx+x, y, tcell.Button1, tcell.ModNone))
	}
	a.handleEvent(tcell.NewEventMouse(sx+5, y, tcell.ButtonNone, tcell.ModNone))
	if len(a.tabs) != 1 || a.tabs[0].Path != idx["a.txt"].Path {
		t.Errorf("%d tabs, want a.txt opened by the click", len(a.tabs))
	}
}

// TestTreeMarks_SweepDownTheEdge: a press on the left edge ticks, and dragging
// on ticks the rows passed, the ones a fast pointer skipped too. Sliding off
// the edge opens nothing, and a sweep that began by unticking adds none.
func TestTreeMarks_SweepDownTheEdge(t *testing.T) {
	a, idx := markApp(t)
	sx, _, _, _ := a.sidebarRect()
	at := func(name string, dx int, btn tcell.ButtonMask) {
		a.handleEvent(tcell.NewEventMouse(sx+dx, treeRowY(t, a, idx[name]), btn, tcell.ModNone))
	}
	at("a.txt", 0, tcell.Button1)
	at("c.txt", 3, tcell.Button1)
	at("c.txt", 3, tcell.ButtonNone)
	if a.tree.MarkCount() != 3 || len(a.tabs) != 0 || a.modal != nil {
		t.Errorf("%d ticks, %d tabs, modal %T; want 3 ticks and no more", a.tree.MarkCount(), len(a.tabs), a.modal)
	}
	at("c.txt", 0, tcell.Button1)
	at("sub", 0, tcell.Button1)
	at("sub", 0, tcell.ButtonNone)
	if a.tree.MarkCount() != 2 || a.tree.IsMarked(idx["sub"]) {
		t.Errorf("%d ticks after unticking one", a.tree.MarkCount())
	}
}

// TestTreeDrag_WithoutMotionReports: a terminal that reports only the press
// and the release still drags, and lands on the release's row.
func TestTreeDrag_WithoutMotionReports(t *testing.T) {
	a, idx := markApp(t)
	treeMouse(a, treeRowY(t, a, idx["a.txt"]), tcell.Button1)
	treeMouse(a, treeRowY(t, a, idx["sub"]), tcell.ButtonNone)
	if m, ok := a.modal.(*confirmModal); !ok || !strings.HasSuffix(m.message, " to sub/?") {
		t.Fatalf("modal = %#v, want the drop's question", a.modal)
	}
}

// TestTreeDrag_EdgeScrolls: resting on the last row scrolls the list, the lit
// folder follows what is under the pointer NOW, and the end of the list stops
// the timer.
func TestTreeDrag_EdgeScrolls(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 80; i++ {
		if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("d%02d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a := newTestApp(t, root)
	a.draw()
	_, sy, _, sh := a.sidebarRect()
	off, rows := a.tree.ListRows(sh)
	last := sy + off + rows - 1
	dragRow(a, sy+off, last)
	if a.autoScrollDir != 1 {
		t.Fatalf("autoScrollDir = %d on the last row, want 1", a.autoScrollDir)
	}
	a.handleAutoScroll()
	a.draw()
	n, _ := a.tree.HitTest(0, off+rows-1)
	if a.tree.ScrollY != 1 || a.tree.DropDir != n.Path {
		t.Errorf("scrolled %d, lit %s with %s under the pointer", a.tree.ScrollY, a.tree.DropDir, n.Path)
	}
	for i := 0; i < 200 && a.autoScrollDir != 0; i++ {
		a.handleAutoScroll()
	}
	if want := a.tree.MaxScroll(rows); a.autoScrollDir != 0 || a.tree.ScrollY != want {
		t.Errorf("stopped at %d (dir %d), want %d", a.tree.ScrollY, a.autoScrollDir, want)
	}
	treeMouse(a, sy+off, tcell.Button1)
	if a.autoScrollDir != -1 {
		t.Errorf("autoScrollDir = %d on the first row, want -1", a.autoScrollDir)
	}
	a.handleEvent(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
	if a.autoScrollStop != nil {
		t.Error("the timer outlived the drag")
	}
}
