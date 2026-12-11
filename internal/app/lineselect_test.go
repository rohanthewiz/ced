// =============================================================================
// File: internal/app/lineselect_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-11
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// lineSelTestApp opens a five-line Go file, draws once so the geometry
// is settled, and returns the app with the screen cell of the first
// line-number column and the editor's top row.
func lineSelTestApp(t *testing.T) (a *App, numX, topY int) {
	t.Helper()
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "a.go", "package a\n\nfunc A() {}\n\nfunc A2() {}\n")
	a = newTestApp(t, root)
	a.openFile(p)
	a.draw()
	ex, ey, _, _ := a.editorRect()
	return a, ex, ey
}

// TestLineNumberPress_DoubleClickTogglesTheLine pins the gesture through
// the real router: one press only places the caret, a second on the same
// cell selects the line, a second double-click clears it again, and a
// slow second press is two single clicks.
func TestLineNumberPress_DoubleClickTogglesTheLine(t *testing.T) {
	a, numX, topY := lineSelTestApp(t)
	tab := a.activeTabPtr()

	clickAt(a, numX, topY+2)
	if tab.HasSelection() {
		t.Fatal("a single click on a line number must not select")
	}
	if tab.Cursor.Line != 2 {
		t.Errorf("a single click should still place the caret: line %d", tab.Cursor.Line)
	}
	clickAt(a, numX, topY+2)
	if !tab.LineSelected(2) {
		t.Fatalf("a double click should select line 2: anchor %+v cursor %+v", tab.Anchor, tab.Cursor)
	}
	if got := tab.SelectionText(); got != "func A() {}\n" {
		t.Errorf("selected %q, want the whole line with its break", got)
	}

	// The same gesture again takes the selection away, caret left at
	// the line's start where the selection had it.
	a.lineNumClick.when = time.Now().Add(-time.Second)
	clickAt(a, numX, topY+2)
	clickAt(a, numX, topY+2)
	if tab.HasSelection() {
		t.Fatal("a double click on the selected line should clear it")
	}
	if tab.Cursor.Line != 2 || tab.Cursor.Col != 0 {
		t.Errorf("caret after clearing = %+v, want (2,0)", tab.Cursor)
	}

	// A slow second press is two single clicks. Both stamps age, as
	// they would in real time: editorPress's own word-select record
	// was taken by the same first press.
	clickAt(a, numX, topY+2)
	a.lineNumClick.when = time.Now().Add(-time.Second)
	a.lastClick.when = time.Now().Add(-time.Second)
	clickAt(a, numX, topY+2)
	if tab.HasSelection() {
		t.Error("a slow second press must not select")
	}
}

// TestLineNumberPress_AnotherLineMovesTheSelection pins the toggle's
// scope: it undoes its OWN selection only. A double-click on another
// line's number selects that line instead, and a wider selection that
// merely covers the line is replaced, not cleared.
func TestLineNumberPress_AnotherLineMovesTheSelection(t *testing.T) {
	a, numX, topY := lineSelTestApp(t)
	tab := a.activeTabPtr()

	clickAt(a, numX, topY+2)
	clickAt(a, numX, topY+2)
	a.lineNumClick.when = time.Now().Add(-time.Second)
	clickAt(a, numX, topY+4)
	clickAt(a, numX, topY+4)
	if !tab.LineSelected(4) {
		t.Fatalf("double click on line 4 should select it: anchor %+v cursor %+v", tab.Anchor, tab.Cursor)
	}

	tab.SelectAll()
	a.lineNumClick.when = time.Now().Add(-time.Second)
	clickAt(a, numX, topY+2)
	clickAt(a, numX, topY+2)
	if !tab.LineSelected(2) {
		t.Error("a double click inside a wider selection should select just the line")
	}
}

// TestLineNumberPress_CodeAndQuickThirdPress pins the neighbours: a
// double-click in the CODE still selects a word, and a quick third press
// on the number is a fresh single click — not editorPress reading the
// first press's stamp as a word-select of the line's first word.
func TestLineNumberPress_CodeAndQuickThirdPress(t *testing.T) {
	a, numX, topY := lineSelTestApp(t)
	tab := a.activeTabPtr()

	codeX := numX + 10
	clickAt(a, codeX, topY+2)
	clickAt(a, codeX, topY+2)
	if !tab.HasSelection() || tab.LineSelected(2) {
		t.Fatalf("a double click in the code should select a word, got %q", tab.SelectionText())
	}

	a.lastClick = clickRecord{}
	clickAt(a, numX, topY+2)
	clickAt(a, numX, topY+2)
	clickAt(a, numX, topY+2)
	if tab.HasSelection() {
		t.Errorf("a quick third press should be a plain click, selection %q", tab.SelectionText())
	}
}

// TestLineNumberPress_HeldWiggleKeepsTheSelection pins the drag mode:
// with the button still down after the second press, motion onto
// another cell is swallowed instead of landing as a new press that
// would move the caret, and the release ends the mode.
func TestLineNumberPress_HeldWiggleKeepsTheSelection(t *testing.T) {
	a, numX, topY := lineSelTestApp(t)
	tab := a.activeTabPtr()

	clickAt(a, numX, topY+2)
	a.handleMouse(tcell.NewEventMouse(numX, topY+2, tcell.Button1, 0))
	if a.dragMode != lineSelectDragMode {
		t.Fatalf("dragMode = %q after the second press", a.dragMode)
	}
	a.handleMouse(tcell.NewEventMouse(numX+8, topY+3, tcell.Button1, 0))
	if !tab.LineSelected(2) {
		t.Errorf("a held wiggle dropped the selection: anchor %+v cursor %+v", tab.Anchor, tab.Cursor)
	}
	a.handleMouse(tcell.NewEventMouse(numX+8, topY+3, tcell.ButtonNone, 0))
	if a.dragMode != "" {
		t.Errorf("dragMode = %q after release", a.dragMode)
	}
}

// TestLineNumberPress_DiagnosedLine pins the line whose first press the
// diagnostic tooltip claims (no caret move): the double-click still
// selects it, and on the selected line still clears it.
func TestLineNumberPress_DiagnosedLine(t *testing.T) {
	a, gutterX, _, rowY := diagTipTestApp(t)
	tab := a.activeTabPtr()

	press := func() {
		a.noteDiagPointer(gutterX, rowY, tcell.Button1) // the router's order
		clickAt(a, gutterX, rowY)
	}
	press()
	press()
	if !tab.HasSelection() {
		t.Fatal("double click on a diagnosed line's number should select it")
	}
	// The selection's caret sits at the start of the line it selected.
	line := tab.Cursor.Line
	if !tab.LineSelected(line) {
		t.Fatalf("selection is not line %d: anchor %+v cursor %+v", line, tab.Anchor, tab.Cursor)
	}
	a.lineNumClick.when = time.Now().Add(-time.Second)
	press()
	press()
	if tab.HasSelection() {
		t.Error("double click on the selected diagnosed line should clear it")
	}
}

// TestLineNumberPress_DeclinesOutsideTheNumbers pins the claim's edges:
// presses in the code, on an empty last line with nothing to select, and
// on a markdown preview are never claimed.
func TestLineNumberPress_DeclinesOutsideTheNumbers(t *testing.T) {
	a, numX, topY := lineSelTestApp(t)
	tab := a.activeTabPtr()

	if a.lineNumberPress(numX+10, topY+2) || a.lineNumberPress(numX+10, topY+2) {
		t.Error("presses in the code were claimed")
	}

	// The buffer's empty last line (after the trailing newline): the
	// second press is claimed (it IS the gesture) but selects nothing.
	last := tab.Buffer.LineCount() - 1
	clickAt(a, numX, topY+last)
	clickAt(a, numX, topY+last)
	if tab.HasSelection() {
		t.Errorf("an empty last line selected %q", tab.SelectionText())
	}

	a.lineNumClick = lineNumClickRecord{}
	tab.Path = tab.Path[:len(tab.Path)-3] + ".md"
	tab.SetMarkdownView(true)
	if a.lineNumberPress(numX, topY+2) || a.lineNumberPress(numX, topY+2) {
		t.Error("a markdown preview has no line numbers to double-click")
	}
}
