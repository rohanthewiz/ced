// =============================================================================
// File: internal/app/focusmode_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/session"
)

// focusApp is an App with a 60-line file open and a panel on every edge: the
// tree on the left, git at the bottom, the problems list on the right.
func focusApp(t *testing.T) *App {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	var text strings.Builder
	for i := range 60 {
		fmt.Fprintf(&text, "line %d\n", i+1)
	}
	if err := writeFile(path, text.String()); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	a.width, a.height = 120, 40
	a.openFile(path)
	a.moveTool(toolProblems, dockRight)
	a.showTool(toolProblems)
	a.showTool(toolGit)
	return a
}

// openTools lists what is on screen, in registry order.
func openTools(a *App) []toolID {
	var out []toolID
	for _, d := range toolDefs {
		if d.isOpen(a) {
			out = append(out, d.id)
		}
	}
	return out
}

// focusScreenRow is row y of the last drawn frame as text.
func focusScreenRow(a *App, y int) string {
	var row strings.Builder
	for x := range a.width {
		r, _, _, _ := a.screen.GetContent(x, y)
		row.WriteRune(r)
	}
	return row.String()
}

// TestFocusMode_ThereAndBack is the feature: the text gets the whole window,
// and the same verb puts every panel and bar back where it was.
func TestFocusMode_ThereAndBack(t *testing.T) {
	a := focusApp(t)
	a.draw()
	wantTools := openTools(a)
	if len(wantTools) != 3 {
		t.Fatalf("fixture shows %v, want three panels", wantTools)
	}
	rects := func() (out [][4]int) {
		add := func(x, y, w, h int) { out = append(out, [4]int{x, y, w, h}) }
		add(a.editorRect())
		add(a.tabBarRect())
		add(a.statusRect())
		for _, id := range wantTools {
			add(a.toolRect(id))
		}
		return out
	}
	before := rects()

	a.menuToggleFocusMode()
	if a.statusMessage() != focusHint {
		t.Errorf("entering said %q, want how to get back", a.statusMessage())
	}
	a.statusMsg = "" // where it shows is TestFocusNote's
	a.draw()
	if got := openTools(a); len(got) != 0 {
		t.Errorf("focus mode left %v on screen", got)
	}
	if x, y, w, h := a.editorRect(); x != 0 || y != 0 || w != a.width || h != a.height {
		t.Errorf("editorRect = %d,%d %d×%d, want the whole window", x, y, w, h)
	}
	for _, y := range []int{0, a.height - 1} {
		if row, want := focusScreenRow(a, y), fmt.Sprintf("line %d ", y+1); !strings.Contains(row, want) {
			t.Errorf("row %d = %q, want %q", y, row, want)
		}
	}
	if tips := a.tabBarButtonTips(); len(tips) != 0 || len(a.statusSegs) != 0 || len(a.lastTabRects) != 0 {
		t.Errorf("hidden bars still have buttons: %d tips, %d segments, %d tabs", len(tips), len(a.statusSegs), len(a.lastTabRects))
	}
	if a.focusModeLabel() != focusLeaveLabel {
		t.Errorf("the row reads %q in focus mode", a.focusModeLabel())
	}

	a.menuToggleFocusMode()
	a.draw()
	if got := openTools(a); !reflect.DeepEqual(got, wantTools) {
		t.Errorf("came back with %v, want %v", got, wantTools)
	}
	if got := rects(); !reflect.DeepEqual(got, before) {
		t.Errorf("rects came back as %v, want %v", got, before)
	}
	if a.term.focused || a.treeFocus {
		t.Error("coming back took the keyboard from the text")
	}
	a.menuToggleFocusMode()
	a.menuToggleFocusMode()
	if got := a.statusMessage(); got == focusHint {
		t.Error("the hint on how to leave outlived the mode")
	}
}

// TestFocusMode_EdgeRowsAreText presses the two rows the bars gave up: they
// place the caret like any other, and open neither the menu nor the quit
// question that lived in the corner.
func TestFocusMode_EdgeRowsAreText(t *testing.T) {
	a := focusApp(t)
	a.menuToggleFocusMode()
	a.draw()
	for _, y := range []int{0, a.height - 1} {
		a.handleMouse(tcell.NewEventMouse(1, y, tcell.Button1, tcell.ModNone))
		a.handleMouse(tcell.NewEventMouse(1, y, tcell.ButtonNone, tcell.ModNone))
		if got := a.activeTabPtr().Cursor.Line; got != y {
			t.Errorf("a press on row %d put the caret on line %d", y, got)
		}
		if a.modal != nil || a.menuOpen {
			t.Fatalf("a press on row %d opened something: %T, menu %v", y, a.modal, a.menuOpen)
		}
	}
}

// TestFocusMode_SavesTheHeldLayout pins that the layout on disk is the one
// being held, whatever is on screen: a quit from focus mode must not lose
// the panels, nor keep the one opened for a moment.
func TestFocusMode_SavesTheHeldLayout(t *testing.T) {
	a := focusApp(t)
	a.sessionEnabled = true
	want := a.encodeToolLayout()

	a.menuToggleFocusMode()
	if got := a.encodeToolLayout(); !reflect.DeepEqual(got.Open, want.Open) {
		t.Errorf("in focus mode the layout says %v is open, want %v", got.Open, want.Open)
	}
	a.showTool(toolGitLog) // saves, as every layout gesture does
	store, err := session.Load(sessionStatePathFn())
	if err != nil {
		t.Fatal(err)
	}
	e, ok := store.Find(session.Normalize(a.rootDir))
	if !ok || e.Layout == nil {
		t.Fatal("no layout was saved")
	}
	if !reflect.DeepEqual(e.Layout.Open, want.Open) {
		t.Errorf("saved %v, want %v", e.Layout.Open, want.Open)
	}

	// The one opened meanwhile was on git's edge; git has it again.
	a.menuToggleFocusMode()
	if a.gitLog.open || !a.gitPanel.open {
		t.Errorf("on the way out: log open %v, git open %v; want git back", a.gitLog.open, a.gitPanel.open)
	}
}

// TestFocusMode_ForgetsWhatEnded pins the panels whose subject went away
// while they were hidden: hiding one again means it stays gone, and the
// book's contents leave their edge to the tree they had replaced.
func TestFocusMode_ForgetsWhatEnded(t *testing.T) {
	a := focusApp(t)
	a.showTool(toolConflicts)
	a.menuToggleFocusMode()
	a.hideTool(toolConflicts)
	a.menuToggleFocusMode()
	if a.conflictPanel.open {
		t.Error("the conflicts panel came back after it was closed")
	}

	a.sidebarShown, a.book.open, a.book.tookTree = false, true, true
	a.menuToggleFocusMode()
	a.hideTool(toolBook)
	a.menuToggleFocusMode()
	if a.book.open || !a.sidebarShown {
		t.Errorf("contents open %v, tree shown %v; want the tree in its place", a.book.open, a.sidebarShown)
	}
}

// TestFocusMode_ResetLeavesIt pins that asking for the default layout gets
// it, tab bar included, not the arrangement being held.
func TestFocusMode_ResetLeavesIt(t *testing.T) {
	a := focusApp(t)
	a.menuToggleFocusMode()
	a.menuResetToolLayout()
	if a.focus.on || a.tabBarRows() != 1 {
		t.Error("reset left focus mode on")
	}
	if got := openTools(a); !reflect.DeepEqual(got, []toolID{toolProject}) {
		t.Errorf("reset shows %v, want the tree alone", got)
	}
}

// TestFocusMode_PinnedListComesBack pins the panel that is not a tool
// window: put away with its tint, and back with both, unless a newer list
// was pinned meanwhile or its file has been closed.
func TestFocusMode_PinnedListComesBack(t *testing.T) {
	setup := func(t *testing.T) (*App, *findAllModal) {
		a, _ := seedFindAllApp(t)
		m := openFindAllT(t, a, "count")
		m.togglePin(a)
		a.menuToggleFocusMode()
		if a.findAllPin != nil || a.activeTabPtr().FindQuery != "" {
			t.Fatal("the pinned list or its tint is still there")
		}
		if _, y, _, h := a.editorRect(); y != 0 || h != a.height {
			t.Fatalf("the list still takes rows: y %d, h %d", y, h)
		}
		return a, m
	}
	t.Run("back", func(t *testing.T) {
		a, m := setup(t)
		a.menuToggleFocusMode()
		if tab := a.activeTabPtr(); a.findAllPin != m || tab.FindQuery != "count" {
			t.Errorf("pin back %v, tint %q", a.findAllPin == m, tab.FindQuery)
		}
	})
	t.Run("newer list wins", func(t *testing.T) {
		a, _ := setup(t)
		newer := openFindAllT(t, a, "func")
		newer.togglePin(a)
		a.menuToggleFocusMode()
		if a.findAllPin != newer || a.activeTabPtr().FindQuery != "func" {
			t.Error("the older list came back over the newer one")
		}
	})
	t.Run("file closed", func(t *testing.T) {
		a, _ := setup(t)
		a.closeTab(0)
		a.menuToggleFocusMode()
		if a.findAllPin != nil {
			t.Error("a list came back for a file that is closed")
		}
	})
}

// TestFocusNote pins how messages show without a status bar: over the bottom
// row, off to the right, on the top row when the caret is in the bottom one,
// and gone by themselves.
func TestFocusNote(t *testing.T) {
	for name, wrap := range map[string]func(tcell.Screen) tcell.Screen{
		"bare":  func(s tcell.Screen) tcell.Screen { return s },
		"frame": func(s tcell.Screen) tcell.Screen { return newFrameScreen(s) },
	} {
		t.Run(name, func(t *testing.T) {
			a := focusApp(t)
			a.screen = wrap(a.screen)
			a.menuToggleFocusMode()
			a.flash("Saved a.txt")
			a.draw()
			bottom := focusScreenRow(a, a.height-1)
			if !strings.HasSuffix(bottom, " Saved a.txt ▾") || !strings.Contains(bottom, "line 40") {
				t.Errorf("bottom row = %q, want the message at the right of the text", bottom)
			}

			_, _, w, h := a.editorRect()
			tab := a.activeTabPtr()
			tab.Cursor.Line = h - 1
			a.draw()
			if row := focusScreenRow(a, a.height-1); strings.Contains(row, "Saved") {
				t.Errorf("the message covers the caret's row: %q", row)
			}
			if row := focusScreenRow(a, 0); !strings.Contains(row, "Saved") {
				t.Errorf("row 0 = %q, want the message there (%d×%d)", row, w, h)
			}
		})
	}
}

// TestFocusNote_WakesTheLoop pins that a message leaves without waiting for
// a key: one tick, however many frames it was drawn in.
func TestFocusNote_WakesTheLoop(t *testing.T) {
	a := focusApp(t)
	a.menuToggleFocusMode()
	// Short, so the test is; longer again where a frame takes that long to
	// draw (a loaded machine under -race) and the message was over by then.
	for life := 20 * time.Millisecond; !a.focus.noteEnds.Equal(a.statusUntil) || a.statusUntil.IsZero(); life *= 2 {
		if life > testWait {
			t.Fatal("a message on screen armed no tick")
		}
		a.flash("Saved")
		a.statusUntil = time.Now().Add(life)
		a.draw()
	}
	a.draw()
	ticks := 0
	drain := func() {
		for a.screen.HasPendingEvent() {
			if _, ok := a.screen.PollEvent().(*focusNoteExpireEvent); ok {
				ticks++
			}
		}
	}
	for deadline := time.Now().Add(testWait); ticks == 0; drain() {
		if time.Now().After(deadline) {
			t.Fatal("nothing woke the loop when the message was over")
		}
		time.Sleep(time.Millisecond)
	}
	a.draw()
	if row := focusScreenRow(a, a.height-1); strings.Contains(row, "Saved") {
		t.Errorf("the message is still up: %q", row)
	}
	// A second tick, had the second frame asked for one, would be here by now.
	time.Sleep(30 * time.Millisecond)
	if drain(); ticks != 1 {
		t.Errorf("%d ticks for one message", ticks)
	}
}

// TestFocusMode_RightClickLeaves pins the mouse's way out, on code and on a
// preview, and that the row isn't there when there is nothing to leave.
func TestFocusMode_RightClickLeaves(t *testing.T) {
	a := focusApp(t)
	md := filepath.Join(a.rootDir, "a.md")
	if err := writeFile(md, "# Title\n\nBody.\n"); err != nil {
		t.Fatal(err)
	}
	leaveRow := func() int {
		x, y, _, _ := a.editorRect()
		a.handleMouse(tcell.NewEventMouse(x+10, y+1, tcell.ButtonSecondary, tcell.ModNone))
		m, ok := a.modal.(*editorContextModal)
		if !ok {
			t.Fatalf("modal = %T, want the right-click menu", a.modal)
		}
		for i, it := range m.items {
			if it.label == focusLeaveLabel {
				m.hover = i
				return i
			}
		}
		return -1
	}
	for _, preview := range []bool{false, true} {
		if preview {
			a.openFile(md)
			a.toggleMarkdownView()
		}
		if leaveRow() >= 0 {
			t.Errorf("preview %v: the row is there outside focus mode", preview)
		}
		a.closeModal()
		a.menuToggleFocusMode()
		if leaveRow() < 0 {
			t.Fatalf("preview %v: no way out on right-click", preview)
		}
		a.modal.(*editorContextModal).activate(a)
		if a.focus.on {
			t.Errorf("preview %v: the row didn't leave focus mode", preview)
		}
	}
}
