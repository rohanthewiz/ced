// =============================================================================
// File: internal/app/lineselect.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-11
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// lineselect.go is the line-number gutter's double-click: it TOGGLES the
// selection of that whole line. A double-click on a number selects the
// line (with its break — editor.Tab.SelectLine); a double-click on the
// number of the line that is already selected, exactly, clears it again.
//
// # What it replaced
//
// The same gesture used to toggle a BOOKMARK. Selecting is what every
// editor has taught a press on the line numbers to mean, and the line's
// other verbs — Add / Remove bookmark, Label bookmark…, Copy reference —
// are rows of the editor's right-click menu, which a right-click on the
// number opens aimed at that line (contextmenu.go). The selection is
// shaped so that holds even ON the selected line: its caret sits at the
// line's START (see editor.Tab.lineSelection), and a right-click inside
// a selection keeps it, so the menu's caret-line rows aim at the line the
// user is pointing at, not the one below.
//
// # Why double, and how the toggle sees through the first press
//
// A single press in the gutter already has meanings — it places the
// caret, and on a line with a diagnostic it opens the message
// (diagtip.go) — so this is the SECOND press of a pair. The first is only
// stamped and handed on:
//
//	press 1 ──▶ lineNumberPress: stamp (cell, line, wasSelected) ──▶ false
//	            └▶ diagGutterPress / editorPress run as before
//	               (editorPress moves the caret: the selection is GONE)
//	press 2 ──▶ lineNumberPress: same cell, < doubleClickMs ──▶ true
//	            wasSelected ? clear to the line's start : SelectLine
//
// "Was this line selected?" must therefore be asked at press 1: by press
// 2, editorPress has already collapsed the selection (and on a diagnosed
// line it has not — the diagnostic press claims press 1 without moving
// the caret — so press 2 clears explicitly rather than trusting press 1
// to have done it).
//
// The record is its own (lineNumClick), not editorPress's lastClick:
// sharing one would make editorPress read the very press that stamped it
// as the second half of a word-select double-click. Press 2 also zeroes
// lastClick, so a quick third press is a fresh single click (caret)
// rather than a word-select of the line's first word.
//
// # Held button after the second press
//
// Press 2 sets lineSelectDragMode. handleMouse treats any left-button
// event while no drag mode is set as a new PRESS, so without it a wiggle
// across a cell boundary while the button is still down would land a
// stray press that moves the caret and wipes the selection that was just
// made. The mode does nothing but swallow those events until release.

package app

import (
	"time"

	"github.com/rohanthewiz/ced/internal/editor"
)

// lineSelectDragMode holds the button after a line-number double-click:
// held motion is swallowed until release (see the file header).
const lineSelectDragMode = "linesel"

// lineNumClickRecord is the first press of a line-number double-click:
// the cell, the buffer line it hit, and whether that line was the whole
// selection at that moment — the toggle's answer, which the press itself
// is about to destroy.
type lineNumClickRecord struct {
	clickRecord
	line        int
	wasSelected bool
}

// lineNumberPress is the line-number gutter's mouse door: a double-click
// on a line number toggles the selection of that line. The first press
// of the pair is stamped and handed on (it still places the caret, or
// opens a diagnostic's message); the second is claimed. Reports whether
// the press was claimed.
func (a *App) lineNumberPress(x, y int) bool {
	t := a.activeTabPtr()
	if t == nil || t.IsImage() || t.IsMarkdownView() || t.Buffer == nil {
		a.lineNumClick = lineNumClickRecord{}
		return false
	}
	ex, ey, ew, eh := a.editorRect()
	lx, ly := x-ex, y-ey
	// The line numbers are everything left of the annotation column
	// (which starts right after them); the mark cell and the blame
	// column have verbs of their own.
	numEnd, _ := t.AnnotationCols()
	if lx < 0 || lx >= numEnd || ly < 0 || ly >= eh {
		a.lineNumClick = lineNumClickRecord{}
		return false
	}
	// HitTest, never ScrollY+row: under soft wrap a line spans rows, and
	// a press on a continuation row's (blank) number means that line.
	pos, ok := t.HitTest(lx, ly, ew, eh)
	if !ok {
		a.lineNumClick = lineNumClickRecord{}
		return false
	}
	now := time.Now()
	prev := a.lineNumClick
	if prev.x == x && prev.y == y && now.Sub(prev.when) < doubleClickMs {
		a.lineNumClick = lineNumClickRecord{}
		a.lastClick = clickRecord{}
		// The stamp counts only for the line it was taken on: a scroll
		// between the presses puts another line under the same cell.
		a.toggleLineSelection(t, pos.Line, prev.wasSelected && prev.line == pos.Line)
		return true
	}
	a.lineNumClick = lineNumClickRecord{
		clickRecord: clickRecord{x: x, y: y, when: now},
		line:        pos.Line,
		wasSelected: t.LineSelected(pos.Line),
	}
	return false
}

// toggleLineSelection is the second press's answer: clear the line when
// it was the selection, select it otherwise. Clearing parks the caret at
// the line's start — where the selection's caret already was, so the
// caret does not jump. An empty last line has nothing to select;
// SelectLine refuses it and the caret stays where press 1 put it.
func (a *App) toggleLineSelection(t *editor.Tab, line int, wasSelected bool) {
	if wasSelected {
		t.MoveCursorTo(editor.Position{Line: line}, false)
		return
	}
	t.SelectLine(line)
}
