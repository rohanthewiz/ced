// =============================================================================
// File: internal/app/findall_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-02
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

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/history"
)

// findAllFixture is a small Go-shaped file with the token "count" on
// four separate lines, two of them indented — enough to exercise the
// row compaction, the line-number column, and multi-row scrolling
// without any test having to reason about a big buffer.
const findAllFixture = `package main

func count() int {
	count := 0
	for range 3 {
		count++
	}
	return count
}
`

// seedFindAllApp opens a tab on the fixture and returns the app plus the
// tab pointer, which nearly every assertion below needs.
func seedFindAllApp(t *testing.T) (*App, *editor.Tab) {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "count.go")
	if err := os.WriteFile(target, []byte(findAllFixture), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	if tab == nil {
		t.Fatal("fixture did not open")
	}
	return a, tab
}

// seedFindAllLongApp opens a tab on a file long enough that the popup
// can't show every hit at once — the fixture the scrolling tests need.
// Every fourth line carries the token, so the match count (30) comfortably
// exceeds findAllVisibleRows.
func seedFindAllLongApp(t *testing.T) (*App, *editor.Tab) {
	t.Helper()
	var b strings.Builder
	for i := 0; i < 120; i++ {
		if i%4 == 0 {
			b.WriteString("\tcount++ // hit\n")
		} else {
			b.WriteString("filler line\n")
		}
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "long.go")
	if err := os.WriteFile(target, []byte(b.String()), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	if tab == nil {
		t.Fatal("fixture did not open")
	}
	return a, tab
}

// openFindAllT opens the list on query and returns the modal, failing the
// test if the popup didn't come up — every interaction test starts here.
func openFindAllT(t *testing.T, a *App, query string) *findAllModal {
	t.Helper()
	a.showFindAll(query)
	m, ok := a.modal.(*findAllModal)
	if !ok {
		t.Fatalf("showFindAll(%q) did not open the list (modal = %T)", query, a.modal)
	}
	return m
}

// TestFindAll_RowsCarryLineAndCompactedText pins the row model: one row
// per occurrence, in document order, each carrying its buffer line and
// the line's text with the indentation stripped — the "compacted" part
// of the feature.
func TestFindAll_RowsCarryLineAndCompactedText(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")

	if len(m.rows) != 4 {
		t.Fatalf("rows = %d, want 4 (func count, count :=, count++, return count)", len(m.rows))
	}
	// Lines are 0-based in the buffer; the fixture puts the declaration
	// on line 2 and the last use on line 7.
	if m.rows[0].line != 2 {
		t.Errorf("first row line = %d, want 2", m.rows[0].line)
	}
	if got := m.rows[len(m.rows)-1].line; got != 7 {
		t.Errorf("last row line = %d, want 7", got)
	}
	// Row 1 is the tab-indented "\tcount := 0": the display text must
	// have lost the indent entirely.
	if got := m.rows[1].text; got != "count := 0" {
		t.Errorf("compacted text = %q, want %q", got, "count := 0")
	}
	// …and the hit must have moved with it, so the highlight lands on
	// the word rather than where it sat in the raw line.
	if m.rows[1].hit != 0 || m.rows[1].hitW != 5 {
		t.Errorf("hit = (%d,%d), want (0,5)", m.rows[1].hit, m.rows[1].hitW)
	}
}

// TestCompactLine_TabsBecomeOneSpace covers the mapping rule the row
// highlight depends on: trimming reports its own width and interior tabs
// stay one rune wide, so a buffer column maps to a display column by
// subtracting the trim and nothing else.
func TestCompactLine_TabsBecomeOneSpace(t *testing.T) {
	text, trimmed := compactLine("\t\tif x\t== 1 {")
	if trimmed != 2 {
		t.Errorf("trimmed = %d, want 2", trimmed)
	}
	if text != "if x == 1 {" {
		t.Errorf("text = %q, want %q", text, "if x == 1 {")
	}
	if runeLen(text) != runeLen("\t\tif x\t== 1 {")-trimmed {
		t.Error("compaction changed the rune count — column mapping would drift")
	}
}

// TestFindAll_NoMatchesFlashesInsteadOfOpening keeps the popup honest:
// an empty list is a dialog the user has to dismiss to be told "no".
func TestFindAll_NoMatchesFlashesInsteadOfOpening(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.showFindAll("zzzznotthere")
	if a.modal != nil {
		t.Fatalf("empty result set should not open a modal, got %T", a.modal)
	}
	if !strings.Contains(a.statusMsg, "no occurrences") {
		t.Errorf("statusMsg = %q, want a no-occurrences flash", a.statusMsg)
	}
}

// TestFindAll_OpensOnNearestMatch pins the "nearest, not first" rule the
// find bar already follows: opening the list from halfway down a file
// highlights the hit at or after the cursor.
func TestFindAll_OpensOnNearestMatch(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 5, Col: 0}, false) // the "count++" line
	m := openFindAllT(t, a, "count")

	if m.rows[m.selected].line != 5 {
		t.Errorf("selected row line = %d, want 5 (the hit at the cursor)", m.rows[m.selected].line)
	}
	if tab.Cursor.Line != 5 {
		t.Errorf("cursor line = %d, want 5 — opening previews the selection", tab.Cursor.Line)
	}
}

// TestFindAll_ArrowsPreviewAndRevertRestores is the feature's core loop:
// walking the list moves the editor's cursor live, and ↺ revert loc (r)
// puts the view back exactly where it started. (Esc after a walk STAYS —
// the walk was a pick; TestFindAll_ArrowWalkPicksTheRow.)
func TestFindAll_ArrowsPreviewAndRevertRestores(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 3}, false)
	tab.ScrollY = 0
	origin, originScroll := tab.Cursor, tab.ScrollY

	m := openFindAllT(t, a, "count")
	m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))

	if m.selected != 2 {
		t.Fatalf("selected = %d, want 2 after two Downs", m.selected)
	}
	want := m.rows[2]
	if tab.Cursor.Line != want.line || tab.Cursor.Col != want.col {
		t.Fatalf("preview cursor = %v, want line %d col %d", tab.Cursor, want.line, want.col)
	}

	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone))
	if a.modal != nil {
		t.Error("r should close the list")
	}
	if tab.Cursor != origin {
		t.Errorf("cursor = %v after abort, want the original %v", tab.Cursor, origin)
	}
	if tab.ScrollY != originScroll {
		t.Errorf("ScrollY = %d after abort, want %d", tab.ScrollY, originScroll)
	}
}

// TestFindAll_AbortRestoresScrollWithoutSnapping guards the reason the
// restore writes Cursor/Anchor directly instead of calling MoveCursorTo:
// a user who wheeled away from their own cursor before opening the list
// must get that scrolled-away view back, not a viewport yanked to the
// cursor by the next Render.
func TestFindAll_AbortRestoresScrollWithoutSnapping(t *testing.T) {
	a, tab := seedFindAllLongApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)
	tab.ScrollY = 40 // wheeled far down, away from the cursor

	// No walk: the open's own preview (centering the hit at line 0) is
	// the only motion, so Esc is still the abort — a walk would pick.
	m := openFindAllT(t, a, "count")
	if tab.ScrollY == 40 {
		t.Fatal("setup: the open's preview should have moved the view")
	}
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))

	if tab.ScrollY != 40 {
		t.Fatalf("ScrollY = %d after abort, want the restored 40", tab.ScrollY)
	}
	// Render consumes cursorMoved; a restore that set it would scroll
	// back to the cursor here.
	ex, ey, ew, eh := a.editorRect()
	tab.Render(a.screen, a.theme, ex, ey, ew, eh)
	if tab.ScrollY != 40 {
		t.Errorf("ScrollY = %d after a render, want 40 — the restore armed EnsureVisible", tab.ScrollY)
	}
}

// TestFindAll_EnterAcceptsPosition pins the other exit: Enter closes the
// list and leaves the cursor on the previewed hit.
func TestFindAll_EnterAcceptsPosition(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)

	m := openFindAllT(t, a, "count")
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	last := m.rows[len(m.rows)-1]
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))

	if a.modal != nil {
		t.Error("Enter should close the list")
	}
	if tab.Cursor.Line != last.line || tab.Cursor.Col != last.col {
		t.Errorf("cursor = %v after accept, want line %d col %d", tab.Cursor, last.line, last.col)
	}
}

// TestFindAll_ClickPreviewsAndKeepsListOpen is the non-modal half of the
// contract: a single click on a row moves the editor but must NOT
// dismiss the popup the way every other list modal's click does.
func TestFindAll_ClickPreviewsAndKeepsListOpen(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	mx, my, _, _ := m.rect(a)

	m.handleMouse(a, mx+8, my+4+2, tcell.Button1) // third visible row
	if a.modal == nil {
		t.Fatal("a click on a row must leave the list open")
	}
	if m.selected != 2 {
		t.Fatalf("selected = %d, want 2 (the clicked row)", m.selected)
	}
	if tab.Cursor.Line != m.rows[2].line {
		t.Errorf("cursor line = %d, want %d — the click should preview", tab.Cursor.Line, m.rows[2].line)
	}
}

// TestFindAll_DoubleClickAccepts pins the mouse twin of Enter: a second
// click on the same cell inside the double-click window commits.
func TestFindAll_DoubleClickAccepts(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	mx, my, _, _ := m.rect(a)
	x, y := mx+8, my+4+1

	m.handleMouse(a, x, y, tcell.Button1)
	if a.modal == nil {
		t.Fatal("first click should not close the list")
	}
	m.handleMouse(a, x, y, tcell.Button1)
	if a.modal != nil {
		t.Fatal("double click should accept and close")
	}
	if tab.Cursor.Line != m.rows[1].line {
		t.Errorf("cursor line = %d, want %d", tab.Cursor.Line, m.rows[1].line)
	}
}

// TestFindAll_SlowSecondClickIsNotADoubleClick keeps the accept gesture
// deliberate: two clicks either side of the window are two previews.
func TestFindAll_SlowSecondClickIsNotADoubleClick(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	mx, my, _, _ := m.rect(a)
	x, y := mx+8, my+4+1

	m.handleMouse(a, x, y, tcell.Button1)
	a.lastClick.when = time.Now().Add(-2 * doubleClickMs)
	m.handleMouse(a, x, y, tcell.Button1)

	if a.modal == nil {
		t.Fatal("a slow second click should still be a preview, not an accept")
	}
}

// TestFindAll_ClickOutsideAccepts pins the dismissal rule for a click
// that lands on no line of code (here the file tree): it settles where
// the preview left you (Esc is the one gesture that means "put it back";
// a click on the code goes to that line, ClickOnCodeGoesToThatLine).
func TestFindAll_ClickOutsideAccepts(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)
	m := openFindAllT(t, a, "count")
	m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	previewed := tab.Cursor

	m.handleMouse(a, 2, 2, tcell.Button1) // over the file tree
	if a.modal != nil {
		t.Fatal("a click outside should close the list")
	}
	if tab.Cursor != previewed {
		t.Errorf("cursor = %v, want the previewed %v kept", tab.Cursor, previewed)
	}
}

// TestFindAll_WheelScrollsListWithoutMovingCursor separates reading the
// list from driving the editor — the wheel does the former only.
func TestFindAll_WheelScrollsListWithoutMovingCursor(t *testing.T) {
	a, tab := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	m.selected, m.scroll = 0, 0
	m.preview(a)
	before := tab.Cursor

	mx, my, _, _ := m.rect(a)
	m.handleMouse(a, mx+2, my+4, tcell.WheelDown)

	if m.scroll == 0 {
		t.Fatalf("wheel did not scroll the list (visible rows = %d)", m.visibleRows(a))
	}
	if m.selected != 0 || tab.Cursor != before {
		t.Error("the wheel must not move the selection or the cursor")
	}
}

// TestFindAll_WheelOverEditorScrollsTheCode is the regression for "scroll
// breaks once a selection is made": picking a row previews it in the code
// under the strip, and wheeling over that code to read around the hit
// must scroll the CODE. The unpinned list owns the modal slot, so it used
// to swallow the wheel everywhere and move itself instead.
func TestFindAll_WheelOverEditorScrollsTheCode(t *testing.T) {
	a, tab := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	a.draw()
	mx, my, _, _ := m.rect(a)
	m.handleMouse(a, mx+10, my+6, tcell.Button1) // pick a row
	a.draw()
	scroll, list := tab.ScrollY, m.scroll

	ex, ey, ew, eh := a.editorRect()
	a.handleMouse(tcell.NewEventMouse(ex+ew/2, ey+eh/2, tcell.WheelDown, tcell.ModNone))

	if tab.ScrollY == scroll {
		t.Fatal("a wheel over the editor must scroll the code")
	}
	if m.scroll != list {
		t.Fatalf("a wheel over the editor moved the list from %d to %d", list, m.scroll)
	}
	if a.modal != m {
		t.Fatalf("the wheel must not dismiss the list, modal = %T", a.modal)
	}

	// Over the list itself the wheel still belongs to the list.
	a.handleMouse(tcell.NewEventMouse(mx+10, my+6, tcell.WheelDown, tcell.ModNone))
	if m.scroll == list {
		t.Fatal("a wheel over the list must still scroll the list")
	}
}

// TestFindAll_ScrollFollowsSelection covers the other direction: moving
// the highlight past the visible window pulls the window along.
func TestFindAll_ScrollFollowsSelection(t *testing.T) {
	a, _ := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	vis := m.visibleRows(a)
	if vis >= len(m.rows) {
		t.Skipf("popup fits all %d rows at this size — nothing to scroll", len(m.rows))
	}
	m.selectRow(a, 0)
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))

	if m.selected != len(m.rows)-1 {
		t.Fatalf("selected = %d, want the last row", m.selected)
	}
	if m.selected < m.scroll || m.selected >= m.scroll+vis {
		t.Errorf("selection %d outside the visible window [%d,%d)", m.selected, m.scroll, m.scroll+vis)
	}
}

// TestFindAll_ShrinksEditorAndSitsAboveIt pins the geometry decision: the
// popup takes its rows OUT of the editor band rather than floating over
// it, and takes them off the TOP — pinned under the tab bar with the
// editor pushed down beneath it. That's what keeps the previewed line
// visible.
func TestFindAll_ShrinksEditorAndSitsAboveIt(t *testing.T) {
	a, _ := seedFindAllApp(t)
	_, beforeY, _, before := a.editorRect()
	if beforeY != 1 {
		t.Fatalf("editor y = %d with no popup, want 1 (under the tab bar)", beforeY)
	}

	m := openFindAllT(t, a, "count")
	ex, ey, ew, eh := a.editorRect()
	mx, my, mw, mh := m.rect(a)

	if eh != before-mh {
		t.Errorf("editor height = %d, want %d (band %d minus popup %d)", eh, before-mh, before, mh)
	}
	if my != 1 {
		t.Errorf("popup y = %d, want 1 (directly under the tab bar)", my)
	}
	if ey != my+mh {
		t.Errorf("editor y = %d, want %d (pushed down below the popup)", ey, my+mh)
	}
	if mx != ex || mw != ew {
		t.Errorf("popup column band = (%d,%d), want the editor's (%d,%d)", mx, mw, ex, ew)
	}
	if eh < findAllMinEditorRows {
		t.Errorf("editor left with %d rows, want at least %d", eh, findAllMinEditorRows)
	}
	// Closing gives the rows back.
	m.accept(a)
	if _, _, _, after := a.editorRect(); after != before {
		t.Errorf("editor height = %d after close, want the original %d", after, before)
	}
}

// TestFindAll_PreviewCentersAnOffscreenHit pins the peek scroll: a hit
// outside the band lands mid-band with context on both sides, not parked
// on the edge a minimal scroll would have chosen. The row it lands on has
// to be measured against the SHORTENED band — the popup is open.
func TestFindAll_PreviewCentersAnOffscreenHit(t *testing.T) {
	a, tab := seedFindAllLongApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)

	m := openFindAllT(t, a, "count")
	_, _, _, eh := a.editorRect()
	m.selectRow(a, 15) // line 60 — well past the band from a ScrollY of 0

	row := tab.Cursor.Line - tab.ScrollY
	if want := eh / 2; row != want {
		t.Errorf("previewed hit drawn on band row %d of %d, want the middle row %d", row, eh, want)
	}
}

// TestFindAll_PreviewLeavesAnOnscreenHitInPlace is the other half of the
// rule: a hit the user can already see must not scroll the code out from
// under them. Walking a cluster of nearby hits holds the view still.
func TestFindAll_PreviewLeavesAnOnscreenHitInPlace(t *testing.T) {
	a, tab := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	m.selectRow(a, 15) // off-screen: this one centers
	settled := tab.ScrollY

	_, _, _, eh := a.editorRect()
	m.selectRow(a, 16) // the next hit, four lines down — still inside the band
	if !tab.CursorLineVisible(eh) {
		t.Fatalf("fixture drifted: hit on line %d isn't visible at ScrollY %d (band %d)",
			tab.Cursor.Line, tab.ScrollY, eh)
	}
	if tab.ScrollY != settled {
		t.Errorf("ScrollY = %d, want %d held still — an on-screen hit re-centered", tab.ScrollY, settled)
	}
}

// TestFindAll_PreviewNearTopOfFileDoesNotScrollPastIt keeps centering
// honest at the edge: a hit in the first few lines can't be centered, and
// must not push the buffer up to fake it. Jumping there from far down the
// file is what makes it an off-screen (i.e. centering) preview.
func TestFindAll_PreviewNearTopOfFileDoesNotScrollPastIt(t *testing.T) {
	a, tab := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	m.selectRow(a, 20) // scroll away first
	if tab.ScrollY == 0 {
		t.Fatal("fixture drifted: previewing row 20 should have scrolled")
	}
	m.selectRow(a, 0) // back to the hit on line 0

	if tab.ScrollY != 0 {
		t.Errorf("ScrollY = %d previewing the first line, want 0", tab.ScrollY)
	}
}

// TestFindAll_RightDockTakesColumnsNotRows pins the alternate layout:
// the list becomes a full-height column at the far end of the editor's
// band, the editor keeps its rows and loses columns instead, and the two
// still don't overlap.
func TestFindAll_RightDockTakesColumnsNotRows(t *testing.T) {
	a, _ := seedFindAllApp(t)
	_, _, beforeW, beforeH := a.editorRect()

	a.findAllDockRight = true
	m := openFindAllT(t, a, "count")
	ex, ey, ew, eh := a.editorRect()
	mx, my, mw, mh := m.rect(a)

	if eh != beforeH {
		t.Errorf("editor height = %d, want %d unchanged — the right dock costs columns", eh, beforeH)
	}
	if ey != 1 {
		t.Errorf("editor y = %d, want 1 — nothing is pushing it down", ey)
	}
	// The seam column sits between the two: editor + seam + frame is the
	// whole band, and the frame starts one past the seam.
	if ew != beforeW-mw-findAllSeamW {
		t.Errorf("editor width = %d, want %d (band %d minus seam and column %d)", ew, beforeW-mw-findAllSeamW, beforeW, mw)
	}
	if sx := a.findAllSeamX(); sx != ex+ew {
		t.Errorf("seam x = %d, want %d (the editor's right edge)", sx, ex+ew)
	}
	if mx != ex+ew+findAllSeamW {
		t.Errorf("column x = %d, want %d (just past the seam)", mx, ex+ew+findAllSeamW)
	}
	if my != 1 || mh != beforeH {
		t.Errorf("column = y%d h%d, want the full band y1 h%d", my, mh, beforeH)
	}
	if ew < findAllMinEditorCols {
		t.Errorf("editor left with %d columns, want at least %d", ew, findAllMinEditorCols)
	}
	// A tall column shows more hits than the strip does — the point of it.
	if got := m.visibleRows(a); got <= findAllVisibleRows {
		t.Errorf("visible rows = %d, want more than the strip's %d", got, findAllVisibleRows)
	}
}

// TestFindAll_RightDockWidthClamps pins the width band and its
// precedence. On a normal window the editor's reserve is what binds; on
// a band too narrow for both, the list keeps its own floor and the
// editor eats the difference — the git panel's rule, because a column
// too narrow to read is worse than a narrow editor.
func TestFindAll_RightDockWidthClamps(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findAllDockRight = true
	m := openFindAllT(t, a, "count")

	if _, _, ew, _ := a.editorRect(); ew < findAllMinEditorCols {
		t.Errorf("editor columns = %d on a 120-col window, want >= %d", ew, findAllMinEditorCols)
	}

	a.width = 70 // band of 40 with the sidebar open: both can't fit
	if w := m.width(a); w != findAllMinWidth {
		t.Errorf("column width = %d on a cramped band, want the floor %d", w, findAllMinWidth)
	}
	if _, _, ew, _ := a.editorRect(); ew != a.editorBandCols()-findAllMinWidth {
		t.Errorf("editor columns = %d, want the remainder %d", ew, a.editorBandCols()-findAllMinWidth)
	}
}

// TestFindAll_DockButtonFlipsTheLayout drives the ◨ button: a click on it
// swaps the dock, leaves the list open, and is not mistaken for a row
// click (which would preview) or half a double-click (which would accept).
func TestFindAll_DockButtonFlipsTheLayout(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	before := tab.Cursor

	btn := m.dockRect(a)
	m.handleMouse(a, btn.x+1, btn.y, tcell.Button1)

	if !a.findAllDockRight {
		t.Fatal("clicking the dock button should have flipped the layout")
	}
	if a.modal == nil {
		t.Fatal("the list must stay open across a dock flip")
	}
	if tab.Cursor != before {
		t.Errorf("cursor = %v, want %v — the button is not a row", tab.Cursor, before)
	}
	// Clicking it again flips back, which proves it wasn't recorded as
	// the first half of a double-click accept either.
	btn = m.dockRect(a)
	m.handleMouse(a, btn.x+1, btn.y, tcell.Button1)
	if a.findAllDockRight {
		t.Error("a second click should have flipped it back")
	}
	if a.modal == nil {
		t.Error("two clicks on the button must not accept")
	}
}

// TestFindAll_DockKeyIsTheKeyboardTwin covers `d`. It exists because a
// modal owns the keyboard, so the ≡ row can't be reached from inside the
// list — the button would otherwise be the only way in.
func TestFindAll_DockKeyIsTheKeyboardTwin(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")

	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'd', tcell.ModNone))
	if !a.findAllDockRight {
		t.Fatal("d should flip the dock")
	}
	if a.modal == nil {
		t.Fatal("d must not close the list")
	}
	// Any other rune stays inert — the list has no input field.
	before := m.selected
	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone))
	if m.selected != before || !a.findAllDockRight {
		t.Error("an unbound rune should do nothing at all")
	}
}

// TestFindAll_DockPersistsAndMenuRowMatches pins the preference: the
// choice is written to config.json (so it survives a restart) and the ≡
// row names the layout it will switch TO.
func TestFindAll_DockPersistsAndMenuRowMatches(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, _ := seedFindAllApp(t)

	if got := a.findAllDockToggleLabel(); got != "Dock find-all results right" {
		t.Errorf("label = %q, want the action, not the state", got)
	}
	a.menuToggleFindAllDock()
	if !a.findAllDockRight {
		t.Fatal("the ≡ row should flip the dock")
	}
	if got := a.findAllDockToggleLabel(); got != "Dock find-all results at top" {
		t.Errorf("flipped label = %q", got)
	}

	data, err := os.ReadFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "ced", "config.json"))
	if err != nil {
		t.Fatalf("config not written: %v", err)
	}
	if !strings.Contains(string(data), `"findalldock": "right"`) {
		t.Errorf("config.json = %s, want the findalldock key", data)
	}
}

// TestFindAll_DockGlyphNamesTheTarget keeps the button honest: it shows
// the layout a click produces, not the one in force.
func TestFindAll_DockGlyphNamesTheTarget(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if got := a.findAllDockGlyph(); got != " ◨ " {
		t.Errorf("glyph = %q while docked top, want the right-column mark", got)
	}
	a.findAllDockRight = true
	if got := a.findAllDockGlyph(); got != " ⬒ " {
		t.Errorf("glyph = %q while docked right, want the top-strip mark", got)
	}
}

// TestFindAll_DrawsInRightDock smoke-tests the alternate layout end to
// end: the frame, a row, and the dock glyph all land on screen.
func TestFindAll_DrawsInRightDock(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findAllDockRight = true
	openFindAllT(t, a, "count")
	a.draw()
	a.screen.Show()
	out := screenText(a)

	if !strings.Contains(out, "4 │ count := 0") {
		t.Errorf("row not drawn in the right dock:\n%s", out)
	}
	if !strings.Contains(out, "⬒") {
		t.Errorf("dock glyph missing:\n%s", out)
	}
}

// TestFindAll_HeightClampsOnShortWindow makes sure a cramped terminal
// still leaves the editor its working rows instead of the popup taking
// the whole band.
func TestFindAll_HeightClampsOnShortWindow(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.height = 16
	m := openFindAllT(t, a, "count")

	if _, _, _, eh := a.editorRect(); eh < findAllMinEditorRows {
		t.Errorf("editor rows = %d on a 16-row window, want >= %d", eh, findAllMinEditorRows)
	}
	if h := m.height(a); h < findAllMinHeight {
		t.Errorf("popup height = %d, want at least %d", h, findAllMinHeight)
	}
}

// TestFindAll_DrawsLineNumbersAndText renders the popup and asserts the
// two things the user actually reads: the line number leading each row,
// and the compacted code beside it.
func TestFindAll_DrawsLineNumbersAndText(t *testing.T) {
	a, _ := seedFindAllApp(t)
	openFindAllT(t, a, "count")
	a.draw()
	a.screen.Show()
	out := screenText(a)

	if !strings.Contains(out, `Find all "count"`) {
		t.Errorf("title missing from the drawn screen:\n%s", out)
	}
	// The fixture's "\tcount := 0" is buffer line 3 → displayed as 4,
	// with its indentation compacted away.
	if !strings.Contains(out, "4 │ count := 0") {
		t.Errorf("row %q not drawn:\n%s", "4 │ count := 0", out)
	}
	if !strings.Contains(out, "1/4") {
		t.Errorf("position counter missing:\n%s", out)
	}
}

// TestFindAll_BorrowsAndReturnsFindState covers the highlight loan: the
// editor tints every occurrence while the list explains them, and the
// tint leaves with the list.
func TestFindAll_BorrowsAndReturnsFindState(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")

	if tab.FindQuery != "count" || len(tab.FindMatches) != len(m.rows) {
		t.Fatalf("tab find state = %q/%d, want the popup's query and %d matches",
			tab.FindQuery, len(tab.FindMatches), len(m.rows))
	}
	if tab.FindIndex != m.selected {
		t.Errorf("FindIndex = %d, want the previewed row %d", tab.FindIndex, m.selected)
	}
	m.accept(a)
	if tab.FindQuery != "" || tab.FindMatches != nil {
		t.Errorf("find state survived the popup: %q/%d", tab.FindQuery, len(tab.FindMatches))
	}
}

// TestFindAll_SelectionQueryIsTheOnlySilentSeed pins the one input a
// find verb acts on without asking: a single-line selection. A word
// under a bare cursor and a multi-line selection are both guesses, so
// neither may answer for the user.
func TestFindAll_SelectionQueryIsTheOnlySilentSeed(t *testing.T) {
	a, tab := seedFindAllApp(t)

	// A bare cursor inside a word is an implication, not a request.
	tab.MoveCursorTo(editor.Position{Line: 2, Col: 7}, false) // inside "count"
	if got := a.findAllSelectionQuery(); got != "" {
		t.Errorf("silent seed from a bare cursor = %q, want none", got)
	}

	// A single-line selection is the user pointing at the exact text.
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 7}
	if got := a.findAllSelectionQuery(); got != "package" {
		t.Errorf("silent seed from selection = %q, want %q", got, "package")
	}

	// A multi-line selection isn't a search term (FindAll is per line).
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 2, Col: 3}
	if got := a.findAllSelectionQuery(); got != "" {
		t.Errorf("silent seed from a multi-line selection = %q, want none", got)
	}
}

// TestFindAll_PromptSeedIsTheBarOnly pins what pre-fills the prompt when
// there's nothing selected: the find bar's text (the user typed it), and
// NOT the word under the cursor, which the live prompt would otherwise
// search the moment it opened.
func TestFindAll_PromptSeedIsTheBarOnly(t *testing.T) {
	a, tab := seedFindAllApp(t)

	tab.MoveCursorTo(editor.Position{Line: 2, Col: 7}, false) // inside "count"
	if got := a.findAllPromptSeed(); got != "" {
		t.Errorf("prompt seed from cursor = %q, want none", got)
	}

	a.openFind()
	a.findField = newTextField("int")
	if got := a.findAllPromptSeed(); got != "int" {
		t.Errorf("prompt seed from bar = %q, want %q", got, "int")
	}
}

// TestFindAll_AsksWhenNothingIsSelected covers the headline rule: with
// no selection, find-all opens a prompt rather than searching for the
// word the cursor happens to be in — and the prompt opens BLANK, so that
// word isn't searched (and the caret isn't moved to a preview) either.
func TestFindAll_AsksWhenNothingIsSelected(t *testing.T) {
	a, tab := seedFindAllApp(t)
	origin := editor.Position{Line: 2, Col: 7} // inside "count"
	tab.MoveCursorTo(origin, false)
	a.openFindAll()

	m, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("modal = %T, want a promptModal asking for the query", a.modal)
	}
	if got := m.field.String(); got != "" {
		t.Errorf("prompt pre-fill = %q, want it blank (the caret word is not selected)", got)
	}
	if tab.Cursor != origin || len(tab.FindMatches) != 0 {
		t.Errorf("cursor %v, %d tinted; want the caret left alone and no tint", tab.Cursor, len(tab.FindMatches))
	}
}

// TestFindAll_SelectedWordStillSearches: the same word, once SELECTED,
// is the query — the list opens on it without a prompt.
func TestFindAll_SelectedWordStillSearches(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.Anchor = editor.Position{Line: 2, Col: 5}
	tab.Cursor = editor.Position{Line: 2, Col: 10} // "count" selected
	a.openFindAll()

	m, ok := a.modal.(*findAllModal)
	if !ok {
		t.Fatalf("modal = %T, want the find-all list", a.modal)
	}
	if m.query != "count" {
		t.Errorf("query = %q, want the selection %q", m.query, "count")
	}
}

// TestFindAll_SeedFallsBackToPrompt covers the empty ladder: a cursor in
// whitespace has nothing to suggest, so the prompt opens blank.
func TestFindAll_SeedFallsBackToPrompt(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 1, Col: 0}, false) // the blank line
	a.openFindAll()

	m, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("modal = %T, want a promptModal asking for the query", a.modal)
	}
	if got := m.field.String(); got != "" {
		t.Errorf("prompt pre-fill = %q, want it blank", got)
	}
}

// TestFindAll_FindBarDownOpensTheList pins the bar's Down gesture: the
// typed query carries over and the bar gives way to the list.
func TestFindAll_FindBarDownOpensTheList(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.openFind()
	for _, r := range "count" {
		a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))

	m, ok := a.modal.(*findAllModal)
	if !ok {
		t.Fatalf("modal = %T, want the find-all list", a.modal)
	}
	if m.query != "count" {
		t.Errorf("query = %q, want the bar's %q", m.query, "count")
	}
	if a.findOpen {
		t.Error("the find bar should close as the list opens")
	}
}

// TestFindAll_LeaderAndMenuRowExist keeps the two documented surfaces
// wired: Esc-F and the ≡ Search row must both reach the same action.
func TestFindAll_LeaderAndMenuRowExist(t *testing.T) {
	if leaderActionFor('F') == nil {
		t.Error("Esc-F is not bound")
	}
	a := newTestApp(t, t.TempDir())
	found := false
	for _, g := range a.visibleMenuGroups() {
		for _, it := range g.items {
			if it.label == "Find all in file" {
				found = true
				if it.shortcut != "esc F" {
					t.Errorf("menu shortcut hint = %q, want %q", it.shortcut, "esc F")
				}
			}
		}
	}
	if !found {
		t.Error("no ≡ row labelled \"Find all in file\"")
	}
}

// TestFindAll_ImageTabIsInert — image tabs have no buffer to search, and
// the row's enable predicate says so.
func TestFindAll_ImageTabIsInert(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if a.hasFindAll() {
		t.Error("hasFindAll should be false with no tab open")
	}
	a.openFindAll()
	if a.modal != nil {
		t.Errorf("openFindAll with no tab opened %T", a.modal)
	}
}

// -----------------------------------------------------------------------------
// Interactive layer: filter, dismiss, pin, re-run, replace (Phase 1.6)
// -----------------------------------------------------------------------------

// typeFindAllFilter routes runes through the modal's own key handler so
// the focus plumbing is what's being exercised, not the field directly.
func typeFindAllFilter(a *App, m *findAllModal, s string) {
	m.focus = findAllFocusFilter
	for _, r := range s {
		m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
}

func TestFindAll_FilterNarrowsView(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	total := len(m.view)
	if total != len(m.rows) {
		t.Fatalf("fresh list: view (%d) should cover all rows (%d)", total, len(m.rows))
	}

	typeFindAllFilter(a, m, "++")
	if len(m.view) == 0 || len(m.view) >= total {
		t.Fatalf("filter should narrow the view: %d of %d", len(m.view), total)
	}
	for _, ri := range m.view {
		if !strings.Contains(m.rows[ri].text, "++") {
			t.Fatalf("surviving row %q does not match the filter", m.rows[ri].text)
		}
	}
	// Backspace the filter away: everything returns.
	m.handleKey(a, tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone))
	m.handleKey(a, tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone))
	if len(m.view) != total {
		t.Fatalf("clearing the filter should restore the view: %d of %d", len(m.view), total)
	}
}

// TestFindAll_FilterSeedsWithTheQuery pins the pre-fill: the box opens
// holding the search expression with the caret at its end, so "/" plus a
// keystroke keeps narrowing the same question instead of restating it —
// and the seed itself narrows nothing, so the list opens whole.
func TestFindAll_FilterSeedsWithTheQuery(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")

	if got := m.filter.String(); got != "count" {
		t.Fatalf("filter = %q, want the query pre-filled", got)
	}
	if m.filter.cursor != len("count") {
		t.Errorf("caret = %d, want the end of the seed (%d)", m.filter.cursor, len("count"))
	}
	if len(m.view) != len(m.rows) {
		t.Fatalf("the seed must narrow nothing: view %d of %d rows", len(m.view), len(m.rows))
	}

	// Typing on carries the question forward: "count" → "count++" is one
	// of the four hits.
	typeFindAllFilter(a, m, "++")
	if len(m.view) != 1 {
		t.Fatalf("extending the seed should narrow to the one hit, got %d", len(m.view))
	}
	// …and backing out to the seed restores the whole answer.
	m.handleKey(a, tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone))
	m.handleKey(a, tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModNone))
	if len(m.view) != len(m.rows) {
		t.Fatalf("back at the seed: view %d of %d rows", len(m.view), len(m.rows))
	}
}

// TestFindAll_SeededFilterSurvivesAnUncompactableQuery is why the seed is
// inert rather than just another filter string. A row's display text has
// its indentation stripped, so a query that matched inside that
// indentation is not present in its own results — filtering by it would
// open the list empty on the very search that filled it.
func TestFindAll_SeededFilterSurvivesAnUncompactableQuery(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "\tcount")

	if len(m.rows) == 0 {
		t.Fatal("precondition: the indented occurrences should be found")
	}
	if len(m.view) != len(m.rows) {
		t.Fatalf("the seed must not hide its own rows: view %d of %d", len(m.view), len(m.rows))
	}
	// One edit and the ordinary contains rule takes over, tab and all.
	typeFindAllFilter(a, m, "x")
	if len(m.view) != 0 {
		t.Fatalf("an edited filter should apply normally, got %d rows", len(m.view))
	}
}

func TestFindAll_DismissRowShrinksWorklist(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	total := len(m.view)
	first := m.view[0]

	m.selectRow(a, 0)
	m.handleKey(a, tcell.NewEventKey(tcell.KeyDelete, 0, tcell.ModNone))
	if len(m.view) != total-1 {
		t.Fatalf("dismiss should drop one row: %d of %d", len(m.view), total)
	}
	for _, ri := range m.view {
		if ri == first {
			t.Fatal("the dismissed row is still in the view")
		}
	}
	if !m.rows[first].dismissed {
		t.Fatal("the row should be marked, not deleted")
	}
	// Re-run resurrects the worklist.
	m.rerun(a)
	if len(m.view) != total {
		t.Fatalf("re-run should reset dismissals: %d of %d", len(m.view), total)
	}
}

func TestFindAll_PinMovesToPanelAndBack(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")

	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'p', tcell.ModNone))
	if a.modal != nil {
		t.Fatal("pinning should free the modal slot")
	}
	if a.findAllPin != m || !m.pinned {
		t.Fatal("pinning should install the panel")
	}
	if a.findAllPanelHeight() == 0 {
		t.Fatal("the pinned panel should still displace the editor band")
	}
	// The editor owns the keyboard again: a rune types into the buffer.
	before := tab.Buffer.String()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone))
	if tab.Buffer.String() == before {
		t.Fatal("editing must work while the list is pinned")
	}
	// The panel survived the edit.
	if a.findAllPin == nil {
		t.Fatal("the pinned panel must survive editor keystrokes")
	}
	// Unpin: back into the modal slot.
	m.togglePin(a)
	if a.findAllPin != nil || a.modal != m || m.pinned {
		t.Fatal("unpinning should re-enter the modal slot")
	}
}

func TestFindAll_PinnedClickPreviewsWithoutClosing(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	m.togglePin(a)
	mx, my, _, _ := m.rect(a)

	m.handleMouse(a, mx+8, my+4+2, tcell.Button1) // third visible row
	if a.findAllPin == nil {
		t.Fatal("a click on a pinned row must leave the panel up")
	}
	if m.selected != 2 {
		t.Fatalf("selected = %d, want 2", m.selected)
	}
	if tab.Cursor.Line != m.rows[m.view[2]].line {
		t.Error("the click should still preview the row")
	}
	// The ✕ button closes the panel and returns the borrowed tint.
	cl := m.closePinRect(a)
	m.handleMouse(a, cl.x, cl.y, tcell.Button1)
	if a.findAllPin != nil {
		t.Fatal("✕ should close the pinned panel")
	}
	if tab.FindQuery == "count" {
		t.Fatal("closing should hand back the borrowed find state")
	}
}

func TestFindAll_RowStaleAfterEdit(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	r := m.rows[m.view[0]]
	if m.rowStale(a, r) {
		t.Fatal("a fresh row must not read as stale")
	}
	// Rewrite the matched line out from under the row.
	tab.MoveCursorTo(editor.Position{Line: r.line, Col: 0}, false)
	tab.MoveLineEnd(true)
	tab.InsertString("rewritten")
	if !m.rowStale(a, r) {
		t.Fatal("a row whose match text is gone must read as stale")
	}
}

func TestFindAll_ReplaceInResults(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	total := len(m.view)

	// Dismiss the first row: replace must honor the worklist.
	m.selectRow(a, 0)
	m.dismissRow(a, 0)

	m.replace = newTextField("tally")
	plan, skipped, err := m.buildReplacePlan(a, "tally")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("nothing is stale yet, skipped = %d", skipped)
	}
	if plan.count != total-1 {
		t.Fatalf("plan should cover the %d surviving rows, got %d", total-1, plan.count)
	}
	if len(plan.files) != 1 || plan.toDisk != 0 {
		t.Fatalf("one open file expected: files=%d toDisk=%d", len(plan.files), plan.toDisk)
	}

	if ok, reason := a.commitWorkspaceEdit(plan); !ok {
		t.Fatalf("commit failed: %s", reason)
	}
	text := tab.Buffer.String()
	if !strings.Contains(text, "tally") {
		t.Fatal("replacement text should be in the buffer")
	}
	if strings.Count(text, "count") != 1 {
		// exactly the dismissed occurrence survives
		t.Fatalf("dismissed row should be untouched; %d 'count' left", strings.Count(text, "count"))
	}
	// One undo gesture: the workspace-edit journal owns it.
	if !a.wsUndoAvailable() {
		t.Fatal("replace should arm the one-gesture undo")
	}
}

func TestFindAll_ReplaceSkipsStaleRows(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")

	// Invalidate the first surviving row by rewriting its line.
	r := m.rows[m.view[0]]
	tab.MoveCursorTo(editor.Position{Line: r.line, Col: 0}, false)
	tab.MoveLineEnd(true)
	tab.InsertString("rewritten")

	_, skipped, err := m.buildReplacePlan(a, "tally")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if skipped == 0 {
		t.Fatal("the rewritten row should be skipped as stale")
	}
}

func TestFindAll_FreshSearchDropsPinnedPanel(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	m.togglePin(a)
	if a.findAllPin == nil {
		t.Fatal("precondition: pinned")
	}
	a.showFindAll("count")
	if a.findAllPin != nil {
		t.Fatal("a fresh search should replace the pinned survivor")
	}
	if _, ok := a.modal.(*findAllModal); !ok {
		t.Fatal("the fresh search should own the modal slot")
	}
}

// TestFindAllRowClick_MarkerIsNotADismiss pins the one cell where this
// panel's worklist gesture and the overflow marker overlap. The marker
// shares the blank column left of the ✕, which is inside the three-cell
// dismiss zone — and a marker is a report, not a verb: striking a row off
// because the user pointed at "20 results below" is the one way an
// annotation nobody asked for could cost them something. What the press
// DOES mean is the marker's own gesture — page the list that way — which
// leaves the selection exactly where it was. The ✕ itself is untouched,
// so those rows are still dismissable.
func TestFindAllRowClick_MarkerIsNotADismiss(t *testing.T) {
	a, _ := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	mx, my, mw, _ := m.rect(a)
	vis := m.visibleRows(a)
	if vis <= 2 || vis >= len(m.view) {
		t.Skipf("fixture shows %d of %d rows — no marker is drawn", vis, len(m.view))
	}
	bot := my + 4 + vis - 1
	if _, ok := a.overflowMarkerAt(mx+mw-3, bot); !ok {
		t.Fatalf("fixture drew no marker at (%d, %d)", mx+mw-3, bot)
	}

	before := len(m.view)
	sel, scroll := m.selected, m.scroll
	m.handleMouse(a, mx+mw-3, bot, tcell.Button1)
	if len(m.view) != before {
		t.Fatalf("a press on the marker dismissed a row (%d → %d)", before, len(m.view))
	}
	if m.selected != sel {
		t.Errorf("marker press moved the selection to %d, want it left at %d", m.selected, sel)
	}
	if m.scroll <= scroll {
		t.Errorf("marker press scrolled to %d, want a page below %d", m.scroll, scroll)
	}

	// The ✕ beside it still means what it always did.
	m.handleMouse(a, mx+mw-2, bot, tcell.Button1)
	if len(m.view) != before-1 {
		t.Errorf("the ✕ stopped dismissing: %d rows, want %d", len(m.view), before-1)
	}
}

// TestFindAllResize_BottomRuleDragsTheHeight pins the seam's whole
// gesture in the shape a user makes it: press the strip's bottom border,
// move down, release. The height has to follow the pointer (the handle IS
// the last row, so the row under the mouse is the height being asked
// for), the editor below has to give up exactly those rows, and the drag
// has to end on the release rather than latching.
func TestFindAllResize_BottomRuleDragsTheHeight(t *testing.T) {
	a, _ := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")

	mx, _, _, before := m.rect(a)
	_, _, _, editorBefore := a.editorRect()
	sy := a.findAllSplitterY()
	if sy != before { // rect starts at y=1, so the last row IS the height
		t.Fatalf("splitter row = %d, want %d (the strip's bottom border)", sy, before)
	}

	// Press the rule, then drag it three rows further down.
	m.handleMouse(a, mx+10, sy, tcell.Button1)
	if a.dragMode != findAllDragMode {
		t.Fatalf("press on the rule started drag %q, want %q", a.dragMode, findAllDragMode)
	}
	m.handleMouse(a, mx+10, sy+3, tcell.Button1)

	_, _, _, after := m.rect(a)
	if after != before+3 {
		t.Fatalf("height = %d after dragging down 3, want %d", after, before+3)
	}
	if _, _, _, eh := a.editorRect(); eh != editorBefore-3 {
		t.Errorf("editor height = %d, want %d — the strip must take its rows FROM the editor", eh, editorBefore-3)
	}
	if got := a.findAllSplitterY(); got != after {
		t.Errorf("handle row = %d after the drag, want %d (it follows the bottom edge)", got, after)
	}

	// Release ends the gesture — a latched drag would resize on every
	// later motion over the panel.
	m.handleMouse(a, mx+10, sy+3, tcell.ButtonNone)
	if a.dragMode != "" {
		t.Errorf("drag mode = %q after release, want cleared", a.dragMode)
	}
}

// TestFindAllResize_SurvivesReopening pins that the dragged size is a
// property of the STRIP, not of one popup: the peek is transient, the
// height the user chose for it is not.
func TestFindAllResize_SurvivesReopening(t *testing.T) {
	a, _ := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	mx, _, _, before := m.rect(a)

	sy := a.findAllSplitterY()
	m.handleMouse(a, mx+10, sy, tcell.Button1)
	m.handleMouse(a, mx+10, sy+4, tcell.Button1)
	m.handleMouse(a, mx+10, sy+4, tcell.ButtonNone)
	m.accept(a)

	m2 := openFindAllT(t, a, "count")
	if _, _, _, h := m2.rect(a); h != before+4 {
		t.Errorf("reopened at height %d, want the dragged %d", h, before+4)
	}
}

// TestFindAllResize_ClampsBothEnds pins the two refusals. A drag past the
// editor's reserve must STORE the clamped size, not the pointer's — a
// banked overshoot is dead space the user has to drag back up through
// before the seam appears to move again — and the strip may never be
// squeezed below a single result row.
func TestFindAllResize_ClampsBothEnds(t *testing.T) {
	a, _ := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")

	a.dragFindAllTo(a.height * 2) // far below the window
	if _, _, _, eh := a.editorRect(); eh < findAllMinEditorRows {
		t.Errorf("editor left with %d rows, want at least %d", eh, findAllMinEditorRows)
	}
	maxRows := a.editorBandRows() - findAllMinEditorRows - findAllChromeRows
	if a.findAllRows != maxRows {
		t.Errorf("stored rows = %d after an overshoot, want the clamped %d", a.findAllRows, maxRows)
	}

	a.dragFindAllTo(0) // above the strip's own top
	if a.findAllRows != 1 {
		t.Errorf("stored rows = %d after dragging up past the floor, want 1", a.findAllRows)
	}
	if _, _, _, h := m.rect(a); h < findAllMinHeight {
		t.Errorf("height = %d, want at least the floor %d", h, findAllMinHeight)
	}
}

// TestFindAllResize_RightDockHasNoHandle pins the one place the ROW seam
// does not exist: docked right the strip is full height by design, and
// its bottom edge is the band's own — draggable by nobody. (That mode
// resizes on its side seam instead — the TestFindAllSeam_* tests.)
func TestFindAllResize_RightDockHasNoHandle(t *testing.T) {
	a, _ := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	a.findAllDockRight = true

	if got := a.findAllSplitterY(); got != -1 {
		t.Errorf("right-docked handle row = %d, want -1 (no seam)", got)
	}
	_, _, _, before := m.rect(a)
	a.dragFindAllTo(5)
	if _, _, _, after := m.rect(a); after != before {
		t.Errorf("a right-docked column resized to %d from %d", after, before)
	}
}

// TestFindAllResize_GripMarksTheRule pins the affordance: without a
// visible grip the bottom border is just a border, and a seam nobody can
// see is one nobody finds. Weight, not hue alone — the glyph differs
// from the rule's own.
func TestFindAllResize_GripMarksTheRule(t *testing.T) {
	a, _ := seedFindAllLongApp(t)
	m := openFindAllT(t, a, "count")
	m.draw(a)

	mx, _, mw, _ := m.rect(a)
	sy := a.findAllSplitterY()
	found := 0
	for x := mx; x < mx+mw; x++ {
		if ch, _, _, _ := a.screen.GetContent(x, sy); ch == findAllGripGlyph {
			found++
		}
	}
	if found != findAllResizeGrip {
		t.Errorf("grip cells on the bottom rule = %d, want %d", found, findAllResizeGrip)
	}
}

// -----------------------------------------------------------------------------
// Replacement history (N-031)
// -----------------------------------------------------------------------------

// TestFindAll_ReplaceBoxUpRecallsWithoutReplacing pins the key path: Up
// in the replace box opens the replacement history (the list the
// confirmed replace records into), and Enter FILLS the box — it never
// runs "Replace in N", which would rewrite the file on a recall.
func TestFindAll_ReplaceBoxUpRecallsWithoutReplacing(t *testing.T) {
	a, tab := seedFindAllApp(t)
	seedSearches(a, history.SearchReplace, "tally", "total")
	m := openFindAllT(t, a, "count")
	before := tab.Buffer.String()

	m.focus = findAllFocusReplace
	m.handleKey(a, keyEv(tcell.KeyUp, 0))
	if !m.replHist.open || m.replHist.kind != history.SearchReplace {
		t.Fatalf("Up in the replace box: open=%v kind=%q", m.replHist.open, m.replHist.kind)
	}
	if !m.replHistGeom(a).ok() {
		t.Fatal("the dropdown has no room in the default window")
	}
	// Newest first, and the list opens below the box, so Down is older.
	m.handleKey(a, keyEv(tcell.KeyDown, 0))
	m.handleKey(a, keyEv(tcell.KeyEnter, 0))
	if m.replHist.open || m.replace.String() != "tally" {
		t.Fatalf("after pick: open=%v replace=%q", m.replHist.open, m.replace.String())
	}
	if m.focus != findAllFocusReplace {
		t.Fatalf("a pick should leave the replace box focused, focus=%d", m.focus)
	}
	if tab.Buffer.String() != before {
		t.Fatal("a pick ran the replace")
	}
	if a.modal != m {
		t.Fatal("the list closed on a pick")
	}
}

// TestFindAll_ReplaceHistEscClosesOnlyTheList pins that Esc with the
// dropdown open drops the dropdown and nothing else: the box keeps the
// keyboard and the list keeps the modal slot.
func TestFindAll_ReplaceHistEscClosesOnlyTheList(t *testing.T) {
	a, _ := seedFindAllApp(t)
	seedSearches(a, history.SearchReplace, "tally")
	m := openFindAllT(t, a, "count")
	m.focus = findAllFocusReplace
	m.handleKey(a, keyEv(tcell.KeyUp, 0))
	m.handleKey(a, keyEv(tcell.KeyEsc, 0))
	if m.replHist.open || m.focus != findAllFocusReplace || a.modal != m {
		t.Fatalf("after Esc: open=%v focus=%d modal=%T", m.replHist.open, m.focus, a.modal)
	}
}

// TestFindAll_FilterBoxHasNoHistory pins the half of N-031 that was
// declined: the filter narrows results already in hand, it does not
// search, so Up there opens nothing and says nothing.
func TestFindAll_FilterBoxHasNoHistory(t *testing.T) {
	a, _ := seedFindAllApp(t)
	seedSearches(a, history.SearchFind, "count")
	seedSearches(a, history.SearchReplace, "tally")
	m := openFindAllT(t, a, "count")
	m.focus = findAllFocusFilter
	a.statusMsg = ""
	m.handleKey(a, keyEv(tcell.KeyUp, 0))
	if m.replHist.open {
		t.Fatal("Up in the filter box opened a history")
	}
	if a.statusMsg != "" {
		t.Fatalf("Up in the filter box flashed %q", a.statusMsg)
	}
}

// TestFindAll_ReplaceHistEmptyExplains pins the unavailable-control
// rule on this box too: no box opens, and the status bar says why.
func TestFindAll_ReplaceHistEmptyExplains(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	m.focus = findAllFocusReplace
	m.handleKey(a, keyEv(tcell.KeyUp, 0))
	if m.replHist.open {
		t.Fatal("an empty history opened a box")
	}
	if !strings.Contains(a.statusMsg, "No recent replacements") {
		t.Fatalf("flash = %q", a.statusMsg)
	}
}

// TestFindAll_ReplaceLabelClickTogglesAndRowClickFills pins the mouse
// path on the unpinned list: the ⇄▾ label opens the dropdown and focuses
// the box, a second click puts it away, and a click on a row fills the
// box without replacing — even though the row hangs over result rows
// the click would otherwise have previewed.
func TestFindAll_ReplaceLabelClickTogglesAndRowClickFills(t *testing.T) {
	a, tab := seedFindAllApp(t)
	seedSearches(a, history.SearchReplace, "tally")
	m := openFindAllT(t, a, "count")
	before := tab.Buffer.String()
	f := m.fieldsLayout(a)
	if f.replace.w <= 0 {
		t.Fatal("precondition: the replace box fits the default window")
	}

	clickAt(a, f.replace.x-2, f.y)
	if !m.replHist.open || m.focus != findAllFocusReplace {
		t.Fatalf("label click: open=%v focus=%d", m.replHist.open, m.focus)
	}
	clickAt(a, f.replace.x-1, f.y)
	if m.replHist.open {
		t.Fatal("a second label click left the list open")
	}

	m.openReplHist(a)
	g := m.replHistGeom(a)
	if g.up || g.y != f.y+1 {
		t.Fatalf("the dropdown should hang below the box: %+v (box row %d)", g, f.y)
	}
	pressAt(a, g.x+2, g.y+1) // the newest row, nearest the box
	if m.replHist.open || m.replace.String() != "tally" {
		t.Fatalf("row click: open=%v replace=%q", m.replHist.open, m.replace.String())
	}
	if a.modal != m || tab.Buffer.String() != before {
		t.Fatal("a row click must fill the box, not accept the list or replace")
	}
}

// TestFindAll_PinnedReplaceHistHangsOverTheEditor pins the pinned route.
// The router only sends the panel clicks inside its frame, so a dropdown
// row hanging below the panel must be claimed first
// (findAllPinHistMouse) — or the click would land in the editor and move
// the cursor instead of filling the box. It is painted from the overlay
// pass, above the editor.
func TestFindAll_PinnedReplaceHistHangsOverTheEditor(t *testing.T) {
	a, tab := seedFindAllApp(t)
	seedSearches(a, history.SearchReplace, "a", "b", "c", "d", "e", "f")
	// A short strip (the user dragged it down to three rows), so the
	// six-entry list reaches past the panel's bottom border.
	a.findAllRows = 3
	m := openFindAllT(t, a, "count")
	m.togglePin(a)
	if a.findAllPin != m {
		t.Fatal("precondition: pinned")
	}
	m.focus = findAllFocusReplace
	a.handleKey(keyEv(tcell.KeyUp, 0)) // the router's pinned-field branch
	if !m.replHist.open {
		t.Fatal("Up in the pinned replace box did not open the dropdown")
	}
	g := m.replHistGeom(a)
	_, my, _, mh := m.rect(a)
	lastY := g.y + g.rows // the oldest visible row, just above the bottom border
	if lastY < my+mh {
		t.Fatalf("precondition: dropdown %+v should reach past the panel (rows %d-%d)", g, my, my+mh-1)
	}

	a.draw()
	a.screen.Show()
	if got := screenRow(t, a, lastY, g.x, g.w); !strings.Contains(got, "a") || !strings.Contains(got, "×") {
		t.Fatalf("dropdown row below the panel not painted over the editor: %q", got)
	}
	if got := screenRow(t, a, g.y, g.x, g.w); !strings.Contains(got, "recent replacements") {
		t.Fatalf("dropdown title not painted over the frame: %q", got)
	}

	cursor := tab.Cursor
	pressAt(a, g.x+2, lastY)
	if m.replHist.open || m.replace.String() != "a" {
		t.Fatalf("click below the panel: open=%v replace=%q", m.replHist.open, m.replace.String())
	}
	if tab.Cursor != cursor {
		t.Fatal("the click fell through to the editor")
	}
}

// TestCloseAllModals_ClosesThePinnedReplaceHist pins that a modal
// opening over the pinned panel takes the panel's dropdown with it, the
// way it takes the find bar's — the panel itself stays.
func TestCloseAllModals_ClosesThePinnedReplaceHist(t *testing.T) {
	a, _ := seedFindAllApp(t)
	seedSearches(a, history.SearchReplace, "tally")
	m := openFindAllT(t, a, "count")
	m.togglePin(a)
	m.focus = findAllFocusReplace
	m.openReplHist(a)
	a.closeAllModals()
	if m.replHist.open {
		t.Fatal("closeAllModals left the pinned panel's dropdown open")
	}
	if a.findAllPin != m {
		t.Fatal("closeAllModals must not close the pinned panel")
	}
}

// seedFindAllCaseApp opens a tab whose one line holds "count" in three
// shapes the two toggles tell apart: a capitalized variant, the exact
// word, and the word inside a longer identifier.
func seedFindAllCaseApp(t *testing.T) (*App, *editor.Tab) {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "case.go")
	if err := os.WriteFile(target, []byte("Count count counter\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	if tab == nil {
		t.Fatal("fixture did not open")
	}
	return a, tab
}

// TestFindAll_HonoursTheBarsOptions pins N-035: the list used to call
// editor.FindAll and match a case-insensitive substring whatever the
// bar's Aa / |W| said, so a narrowed search turned into a list quietly
// widened. It must now list only what the toggles allow, tint the same
// set in the editor, and say which options it ran under in the title.
func TestFindAll_HonoursTheBarsOptions(t *testing.T) {
	a, tab := seedFindAllCaseApp(t)
	a.findCase, a.findWord = true, true
	m := openFindAllT(t, a, "count")

	if len(m.rows) != 1 || m.rows[0].col != 6 {
		t.Fatalf("rows = %+v, want only the exact word at col 6", m.rows)
	}
	// The borrowed tint must be the same set, or the "current" hit the
	// preview paints (FindIndex = row index) lands on another match.
	if len(tab.FindMatches) != 1 {
		t.Errorf("editor tint = %d matches, want 1 (the list's set)", len(tab.FindMatches))
	}
	if got := m.titleText(); !strings.Contains(got, "(match case, whole word)") {
		t.Errorf("title %q should name the options it searched under", got)
	}
}

// TestFindAll_DefaultTitleHasNoOptionsNote keeps the common case quiet:
// the parenthetical appears only when an option narrows the search.
func TestFindAll_DefaultTitleHasNoOptionsNote(t *testing.T) {
	a, _ := seedFindAllCaseApp(t)
	m := openFindAllT(t, a, "count")
	if len(m.rows) != 3 {
		t.Fatalf("default search should list all 3 substrings, got %d", len(m.rows))
	}
	if got := m.titleText(); got != `Find all "count"` {
		t.Errorf("title = %q, want no options note", got)
	}
}

// TestFindAll_MissNamesTheOptions: "no occurrences" of a word the user
// can see on screen is baffling unless the flash says the search was
// case-sensitive.
func TestFindAll_MissNamesTheOptions(t *testing.T) {
	a, _ := seedFindAllCaseApp(t)
	a.findCase = true
	a.showFindAll("COUNT")
	if a.modal != nil {
		t.Fatalf("a case-sensitive miss should not open the list, got %T", a.modal)
	}
	if !strings.Contains(a.statusMsg, "(match case)") {
		t.Errorf("statusMsg = %q, want the options named", a.statusMsg)
	}
}

// TestFindAll_CaseVariantRowsAreNotStale is the bug the options work
// exposed: the stale check compared the row's text to the query byte for
// byte, so in a case-insensitive list the "Count" hit for "count" was
// dimmed as stale and Replace silently skipped it. Fails before the fix.
func TestFindAll_CaseVariantRowsAreNotStale(t *testing.T) {
	a, _ := seedFindAllCaseApp(t)
	m := openFindAllT(t, a, "count")
	for _, r := range m.rows {
		if m.rowStale(a, r) {
			t.Errorf("fresh row at col %d reads as stale", r.col)
		}
	}
	plan, skipped, err := m.buildReplacePlan(a, "n")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if skipped != 0 || plan.count != 3 {
		t.Errorf("replace plan = %d edits, %d skipped; want 3 and 0", plan.count, skipped)
	}
}

// TestFindAll_StaleCheckUsesTheListsOptions: under whole word, text that
// grows into a longer identifier is no longer a hit, so the row must go
// stale even though the query's letters are still there.
func TestFindAll_StaleCheckUsesTheListsOptions(t *testing.T) {
	a, tab := seedFindAllCaseApp(t)
	a.findWord = true
	m := openFindAllT(t, a, "count")
	if len(m.rows) != 2 {
		t.Fatalf("whole-word rows = %d, want 2", len(m.rows))
	}
	tab.Buffer.Lines[0] = "Count counts counter"
	if !m.rowStale(a, m.rows[1]) {
		t.Error("\"counts\" is not a whole-word hit — the row should be stale")
	}
	if m.rowStale(a, m.rows[0]) {
		t.Error("the untouched \"Count\" row should stay live")
	}
}

// TestFindAll_RerunKeepsTheSnapshotOptions: ⟳ is "the same question
// again", so a toggle flipped after the list opened must not change what
// the re-run matches.
func TestFindAll_RerunKeepsTheSnapshotOptions(t *testing.T) {
	a, tab := seedFindAllCaseApp(t)
	a.findCase = true
	m := openFindAllT(t, a, "count")
	a.findCase = false

	m.rerun(a)

	if len(m.rows) != 2 {
		t.Fatalf("re-run rows = %d, want the 2 case-sensitive hits", len(m.rows))
	}
	if len(tab.FindMatches) != 2 {
		t.Errorf("re-run tint = %d matches, want 2", len(tab.FindMatches))
	}
}

// TestFindAll_RestoreGivesBackTheTabsOptions: the list borrows the tab's
// options along with its query, so closing it must return both — else
// the tab's own search would silently re-run under the list's options
// the next time anything re-scans it.
func TestFindAll_RestoreGivesBackTheTabsOptions(t *testing.T) {
	a, tab := seedFindAllCaseApp(t)
	tab.SetFindQuery("counter")
	a.findCase = true
	m := openFindAllT(t, a, "count")
	if !tab.FindOpts.CaseSensitive {
		t.Fatal("while the list is up the tab should carry its options")
	}

	m.abort(a)

	if tab.FindOpts != (editor.FindOptions{}) {
		t.Errorf("tab options after close = %+v, want the prior zero value", tab.FindOpts)
	}
	if tab.FindQuery != "counter" || len(tab.FindMatches) != 1 {
		t.Errorf("tab find state = %q/%d, want its own \"counter\" search back", tab.FindQuery, len(tab.FindMatches))
	}
}

// TestFindAll_RegexListsVariableWidthHits: with the regex toggle on, the
// list matches a pattern, each row carries its own hit width, the title
// says "(regex)", and the filter box opens EMPTY — a pattern is not a
// substring the box could keep narrowing by.
func TestFindAll_RegexListsVariableWidthHits(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findRegex = true
	m := openFindAllT(t, a, `count( :=|\+\+)`)
	if len(m.rows) != 2 {
		t.Fatalf("rows = %d, want 2 (count := and count++)", len(m.rows))
	}
	if m.rows[0].width != 8 || m.rows[1].width != 7 {
		t.Errorf("widths = %d, %d, want 8, 7", m.rows[0].width, m.rows[1].width)
	}
	if !strings.Contains(m.titleText(), "(regex)") {
		t.Errorf("title %q does not name the regex option", m.titleText())
	}
	if m.filter.String() != "" || m.seed != "" {
		t.Errorf("filter seeded with %q under regex", m.filter.String())
	}
	for _, r := range m.rows {
		if m.rowStale(a, r) {
			t.Errorf("fresh regex row at line %d reads stale", r.line)
		}
	}
}

// TestFindAll_BadRegexExplainsInsteadOfMissing: a pattern that doesn't
// compile flashes the reason and opens nothing — never "no occurrences".
func TestFindAll_BadRegexExplainsInsteadOfMissing(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findRegex = true
	a.showFindAll(`count(`)
	if a.modal != nil {
		t.Fatalf("a bad pattern opened %T", a.modal)
	}
	if !strings.Contains(a.statusMsg, "bad regex") || strings.Contains(a.statusMsg, "no occurrences") {
		t.Fatalf("flash = %q, want the regex error", a.statusMsg)
	}
}

// TestFindAll_RegexReplaceExpandsCaptures: "Replace in N" under regex
// expands $1 per row, against the buffer it edits.
func TestFindAll_RegexReplaceExpandsCaptures(t *testing.T) {
	a, tab := seedFindAllApp(t)
	a.findRegex = true
	a.findCase = true
	m := openFindAllT(t, a, `(count)(\+\+)`)
	plan, skipped, err := m.buildReplacePlan(a, "${1} += 1 // was $2")
	if err != nil || skipped != 0 || plan.count != 1 {
		t.Fatalf("plan = %+v, skipped %d, err %v", plan, skipped, err)
	}
	if ok, reason := a.commitWorkspaceEdit(plan); !ok {
		t.Fatalf("commit failed: %s", reason)
	}
	if !strings.Contains(tab.Buffer.String(), "count += 1 // was ++") {
		t.Fatalf("buffer did not get the expanded text:\n%s", tab.Buffer.String())
	}
}

// TestFindAll_RegexReplaceWithQueryTextIsAllowed: the "replacement is
// the search text" refusal is a literal-mode rule — under regex,
// replacing what `c.unt` found with "c.unt" is a real edit.
func TestFindAll_RegexReplaceWithQueryTextIsAllowed(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findRegex = true
	m := openFindAllT(t, a, `c.unt`)
	m.replace = newTextField(`c.unt`)
	m.confirmReplace(a)
	if strings.Contains(a.statusMsg, "is the search text") {
		t.Fatalf("regex replace refused as a no-op: %q", a.statusMsg)
	}
}

// TestFindAll_EscAfterClickKeepsTheClickedRow pins the click-then-Esc
// rule: once a row was picked with a single click, Esc closes the list
// and leaves the cursor on that row instead of restoring the origin.
func TestFindAll_EscAfterClickKeepsTheClickedRow(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)
	m := openFindAllT(t, a, "count")
	mx, my, _, _ := m.rect(a)

	m.handleMouse(a, mx+8, my+4+2, tcell.Button1) // third visible row
	if !m.picked {
		t.Fatal("a single click on a row should mark the list picked")
	}
	want := m.rows[2]
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))

	if a.modal != nil {
		t.Fatal("Esc should still close the list")
	}
	if tab.Cursor.Line != want.line || tab.Cursor.Col != want.col {
		t.Errorf("cursor = %v after click+Esc, want the clicked line %d col %d", tab.Cursor, want.line, want.col)
	}
	if tab.FindQuery == "count" {
		t.Error("closing should hand back the borrowed find state")
	}
}

// TestFindAll_EscAfterClickThenArrowsKeepsTheCurrentRow: the click only
// switches Esc's meaning; where it lands is wherever the list is NOW,
// so arrowing on after the click keeps the row walked to.
func TestFindAll_EscAfterClickThenArrowsKeepsTheCurrentRow(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)
	m := openFindAllT(t, a, "count")
	mx, my, _, _ := m.rect(a)

	m.handleMouse(a, mx+8, my+4+1, tcell.Button1)
	m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	want := m.rows[2]
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))

	if tab.Cursor.Line != want.line || tab.Cursor.Col != want.col {
		t.Errorf("cursor = %v, want the walked-to line %d col %d", tab.Cursor, want.line, want.col)
	}
}

// TestFindAll_ArrowWalkPicksTheRow pins N-092: walking the highlight with
// the keyboard is a pick like a click, so Esc keeps the row walked to —
// for every walking key, not just the arrows.
func TestFindAll_ArrowWalkPicksTheRow(t *testing.T) {
	for _, k := range []tcell.Key{tcell.KeyDown, tcell.KeyUp, tcell.KeyPgDn, tcell.KeyPgUp, tcell.KeyHome, tcell.KeyEnd} {
		a, tab := seedFindAllApp(t)
		tab.MoveCursorTo(editor.Position{Line: 0, Col: 1}, false)
		m := openFindAllT(t, a, "count")
		m.handleKey(a, tcell.NewEventKey(k, 0, tcell.ModNone))
		if !m.picked {
			t.Errorf("%v must mark the list picked", tcell.KeyNames[k])
			continue
		}
		want := m.rows[m.view[m.selected]]
		m.handleKey(a, tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
		if a.modal != nil {
			t.Errorf("%v then Esc should close the list", tcell.KeyNames[k])
		}
		if tab.Cursor.Line != want.line || tab.Cursor.Col != want.col {
			t.Errorf("%v then Esc: cursor = %v, want the walked-to line %d col %d",
				tcell.KeyNames[k], tab.Cursor, want.line, want.col)
		}
	}
}

// TestFindAll_EscWithoutAPickRestores: with no click and no walk the only
// thing that moved the cursor is the open's own nearest-hit preview, and
// Esc takes that back — the peek contract for "I looked, never mind".
func TestFindAll_EscWithoutAPickRestores(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 3}, false)
	origin := tab.Cursor
	m := openFindAllT(t, a, "count")
	if tab.Cursor == origin {
		t.Fatal("setup: opening should preview the nearest hit")
	}
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
	if a.modal != nil || tab.Cursor != origin {
		t.Errorf("Esc with no pick: modal=%v cursor=%v, want closed at %v", a.modal != nil, tab.Cursor, origin)
	}
}

// TestFindAll_ReplacedHandsBackTheTint pins N-093's list half: a list
// displaced by another modal is one of the "other dismissals", so it
// ACCEPTS — the caret stays on the previewed hit — and, like every
// accept, takes its borrowed tint with it rather than leaving it on the
// tab.
func TestFindAll_ReplacedHandsBackTheTint(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.SetFindQuery("int")
	prior := len(tab.FindMatches)
	openFindAllT(t, a, "count")
	if tab.FindQuery != "count" {
		t.Fatalf("setup: the list should tint its query, tint is %q", tab.FindQuery)
	}
	previewed := tab.Cursor

	a.openConfirm("Arrival", "something unprompted", func(*App) {})
	if tab.FindQuery != "int" || len(tab.FindMatches) != prior {
		t.Errorf("find state: %q ×%d, want int ×%d handed back", tab.FindQuery, len(tab.FindMatches), prior)
	}
	if tab.Cursor != previewed {
		t.Errorf("cursor = %v, want it left on the preview %v (an accept)", tab.Cursor, previewed)
	}
}

// TestFindAll_RerunAndDismissDoNotPick: the list's OWN highlight moves —
// ⟳ re-anchoring, a dismissal sliding the highlight down — are not the
// user choosing a row, so Esc is still the restore after them.
func TestFindAll_RerunAndDismissDoNotPick(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	m.rerun(a)
	m.handleKey(a, tcell.NewEventKey(tcell.KeyDelete, 0, tcell.ModNone))
	if m.picked {
		t.Fatal("⟳ and a dismissal must not mark the list picked")
	}
}

// TestFindAll_ButtonClicksDoNotArmEsc: flipping a control is not picking a
// row — the dock button leaves Esc as the restore.
func TestFindAll_ButtonClicksDoNotArmEsc(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	btn := m.dockRect(a)
	m.handleMouse(a, btn.x+1, btn.y, tcell.Button1)
	if m.picked {
		t.Fatal("a title-button click must not mark the list picked")
	}
}

// codeClickT returns a screen cell on the code (past the gutter) of the
// editor row `row` rows into the band, and the position HitTest gives it
// against the layout on screen now — what a click there aims at.
func codeClickT(t *testing.T, a *App, tab *editor.Tab, row int) (x, y int, want editor.Position) {
	t.Helper()
	ex, ey, ew, eh := a.editorRect()
	x, y = ex+ew/2, ey+row
	want, ok := tab.HitTest(x-ex, y-ey, ew, eh)
	if !ok {
		t.Fatalf("setup: editor row %d is not on a line", row)
	}
	return x, y, want
}

// TestFindAll_ClickOnCodeGoesToThatLine pins the click-away door: a press
// outside the list that lands on a line of code closes the list and puts
// the caret on the line clicked — resolved against the band the user
// aimed at, with the list still taking its rows, in both docks — and
// hands the borrowed tint back.
func TestFindAll_ClickOnCodeGoesToThatLine(t *testing.T) {
	for _, right := range []bool{false, true} {
		a, tab := seedFindAllLongApp(t)
		a.findAllDockRight = right
		tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)
		m := openFindAllT(t, a, "count")
		m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
		x, y, want := codeClickT(t, a, tab, 3)
		if want.Line == tab.Cursor.Line {
			t.Fatalf("right=%v setup: the clicked line is the previewed one", right)
		}

		m.handleMouse(a, x, y, tcell.Button1)

		if a.modal != nil {
			t.Fatalf("right=%v: a click on the code should close the list", right)
		}
		if tab.Cursor != want || tab.HasSelection() {
			t.Errorf("right=%v: cursor = %v (selection %v), want the clicked %v", right, tab.Cursor, tab.HasSelection(), want)
		}
		if tab.FindQuery == "count" {
			t.Errorf("right=%v: closing should hand back the borrowed find state", right)
		}
	}
}

// TestFindAll_ClickOnCodeInProjectModeGoesThere: project mode's
// click-away lands in whatever file is active (the one a row click
// opened) and clears the tints the list lit.
func TestFindAll_ClickOnCodeInProjectModeGoesThere(t *testing.T) {
	a, root := projectSearchApp(t)
	runProjectSearch(t, a, root, "needle", []string{"alpha.go", "sub/bravo.go"})
	m := a.modal.(*findAllModal)
	m.selected = 0
	m.jumpToSelected(a)
	tab := a.activeTabPtr()
	x, y, want := codeClickT(t, a, tab, 0)

	m.handleMouse(a, x, y, tcell.Button1)

	if a.modal != nil {
		t.Fatal("a click on the code should close the list")
	}
	if a.activeTabPtr() != tab || tab.Cursor != want {
		t.Errorf("cursor = %v in %s, want %v in the jumped-to file", tab.Cursor, a.activeTabPtr().Path, want)
	}
	if tab.FindQuery == "needle" {
		t.Error("the click-away should clear the list's tint")
	}
}

// TestFindAll_ClickPastTheLastLineAccepts: a press in the editor band
// that hits no line is not "go there" — it settles on the preview, the
// rule every other outside click keeps.
func TestFindAll_ClickPastTheLastLineAccepts(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)
	m := openFindAllT(t, a, "count")
	m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	previewed := tab.Cursor
	ex, ey, ew, eh := a.editorRect()
	y := ey + eh - 1
	if _, ok := tab.HitTest(ew/2, eh-1, ew, eh); ok {
		t.Fatal("setup: the band's last row should be past the fixture's end")
	}

	m.handleMouse(a, ex+ew/2, y, tcell.Button1)

	if a.modal != nil {
		t.Fatal("an outside click should close the list")
	}
	if tab.Cursor != previewed {
		t.Errorf("cursor = %v, want the previewed %v kept", tab.Cursor, previewed)
	}
}

// TestEditorLineAt_RefusesOffTheCode: the click-away helper answers only
// for a cell on a line of the active editor — not the tree, not the tab
// bar, not a markdown preview (no caret to place).
func TestEditorLineAt_RefusesOffTheCode(t *testing.T) {
	a, tab := seedFindAllApp(t)
	ex, ey, ew, _ := a.editorRect()
	if pos, ok := a.editorLineAt(ex+ew/2, ey); !ok || pos.Line != tab.ScrollY {
		t.Errorf("first editor row = %v, %v; want line %d", pos, ok, tab.ScrollY)
	}
	if _, ok := a.editorLineAt(2, 2); ok {
		t.Error("a cell over the file tree answered a line")
	}
	if _, ok := a.editorLineAt(ex+ew/2, 0); ok {
		t.Error("the tab bar answered a line")
	}
	tab.SetMarkdownView(true)
	if _, ok := a.editorLineAt(ex+ew/2, ey); ok {
		t.Error("a markdown preview answered a line")
	}
}

// TestFindAll_RevertButtonRestoresOriginAndCloses pins ↺ revert loc
// unpinned: after a click (so Esc would keep the row), the button still
// puts cursor AND scroll back to the origin and closes the list.
func TestFindAll_RevertButtonRestoresOriginAndCloses(t *testing.T) {
	a, tab := seedFindAllLongApp(t)
	tab.MoveCursorTo(editor.Position{Line: 1, Col: 2}, false)
	tab.ScrollY = 0
	origin := tab.Cursor

	m := openFindAllT(t, a, "count")
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	mx, my, _, _ := m.rect(a)
	m.handleMouse(a, mx+8, my+4, tcell.Button1) // a row: Esc would now keep it
	if tab.Cursor == origin {
		t.Fatal("setup: the click should have moved the cursor")
	}

	r := m.revertRect(a)
	m.handleMouse(a, r.x+1, r.y, tcell.Button1)

	if a.modal != nil {
		t.Fatal("revert loc should close an unpinned list")
	}
	if tab.Cursor != origin {
		t.Errorf("cursor = %v after revert, want the origin %v", tab.Cursor, origin)
	}
	if tab.ScrollY != 0 {
		t.Errorf("ScrollY = %d after revert, want the origin 0", tab.ScrollY)
	}
	if tab.FindQuery == "count" {
		t.Error("revert should hand back the borrowed find state")
	}
}

// TestFindAll_RevertKeyIsTheKeyboardTwin: the list owns the keyboard, so
// the ≡ menu can't reach the button — r must.
func TestFindAll_RevertKeyIsTheKeyboardTwin(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 1}, false)
	origin := tab.Cursor
	m := openFindAllT(t, a, "count")
	m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))

	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone))
	if a.modal != nil {
		t.Fatal("r should close the list")
	}
	if tab.Cursor != origin {
		t.Errorf("cursor = %v after r, want the origin %v", tab.Cursor, origin)
	}
}

// TestFindAll_PinnedRevertStaysOpenAndReturnsToOriginTab: pinned, the
// panel outlives tab switches, so revert must switch back to the tab the
// list was opened from, restore its view, and leave the panel up.
func TestFindAll_PinnedRevertStaysOpenAndReturnsToOriginTab(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 2}, false)
	origin := tab.Cursor
	m := openFindAllT(t, a, "count")
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	m.togglePin(a)

	other := filepath.Join(filepath.Dir(tab.Path), "other.go")
	if err := os.WriteFile(other, []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a.openFile(other)
	if a.activeTabPtr() == tab {
		t.Fatal("setup: a second tab should be active")
	}

	r := m.revertRect(a)
	m.handleMouse(a, r.x+1, r.y, tcell.Button1)

	if a.findAllPin != m {
		t.Fatal("revert must leave a pinned panel up")
	}
	if a.activeTabPtr() != tab {
		t.Fatal("revert should switch back to the tab the list was opened from")
	}
	if tab.Cursor != origin {
		t.Errorf("cursor = %v after revert, want the origin %v", tab.Cursor, origin)
	}
}

// TestFindAll_RevertWithClosedOriginTabFlashes: a pinned list can outlive
// its tab; revert then explains rather than jumping somewhere arbitrary.
func TestFindAll_RevertWithClosedOriginTabFlashes(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	m.togglePin(a)
	m.originTab = &editor.Tab{Doc: &editor.Doc{}} // stands in for a tab since closed

	m.revertLocation(a)
	if !strings.Contains(a.statusMsg, "closed") {
		t.Errorf("flash = %q, want it to say the origin tab is closed", a.statusMsg)
	}
}

// TestFindAll_RevertButtonIsDrawnAndShrinksWhenNarrow pins the label: the
// spelled-out form across the top strip, the bare glyph on a column too
// narrow to pay for it — and the rect always matches what is drawn.
func TestFindAll_RevertButtonIsDrawnAndShrinksWhenNarrow(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	a.draw()
	a.screen.Show()
	if !strings.Contains(screenText(a), "↺ revert loc") {
		t.Fatalf("top strip should spell the button out:\n%s", screenText(a))
	}
	if r := m.revertRect(a); r.w != runeLen(m.revertLabel(a)) {
		t.Errorf("revertRect width %d != label width %d", r.w, runeLen(m.revertLabel(a)))
	}

	a.findAllDockRight = true
	a.width = 70 // cramped band: the column sits at its floor
	if _, _, mw, _ := m.rect(a); mw >= findAllRevertFullW {
		t.Fatalf("setup: column width %d did not narrow below %d", mw, findAllRevertFullW)
	}
	if got := m.revertLabel(a); got != " ↺ " {
		t.Errorf("narrow label = %q, want the bare glyph", got)
	}
}

// TestFindAll_FooterHintNamesEscsCurrentMeaning: the hint is the only
// place the click rule shows, so it must flip from "back" to "stay".
func TestFindAll_FooterHintNamesEscsCurrentMeaning(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	if h := m.footerHints()[0]; !strings.Contains(h, "esc back") || !strings.Contains(h, "r revert loc") {
		t.Errorf("hint before a click = %q, want esc back and r revert loc", h)
	}
	m.picked = true
	if h := m.footerHints()[0]; !strings.Contains(h, "esc stay") {
		t.Errorf("hint after a click = %q, want esc stay", h)
	}
}

// TestFindAllSeam_OnlyInTheRightDock: the side seam exists beside a
// right-docked list and nowhere else — the top strip resizes on its
// bottom rule, and no list means no handle to claim a press.
func TestFindAllSeam_OnlyInTheRightDock(t *testing.T) {
	a, _ := seedFindAllApp(t)
	if got := a.findAllSeamX(); got != -1 {
		t.Fatalf("seam x with no list = %d, want -1", got)
	}
	m := openFindAllT(t, a, "count")
	if got := a.findAllSeamX(); got != -1 {
		t.Errorf("top-docked seam x = %d, want -1", got)
	}
	a.findAllDockRight = true
	sx := a.findAllSeamX()
	mx, my, _, mh := m.rect(a)
	if sx != mx-1 {
		t.Fatalf("seam x = %d, want %d (just left of the frame)", sx, mx-1)
	}
	// The grab zone is the seam and the frame's left border, on the
	// list's rows — never the editor's last column, never the tab bar.
	for _, c := range []struct {
		x, y int
		want bool
	}{
		{sx, my + 3, true},
		{sx + 1, my + 3, true},
		{sx - 1, my + 3, false},
		{sx + 2, my + 3, false},
		{sx, 0, false},
		{sx, my + mh - 1, true},
	} {
		if got := a.findAllSeamHit(c.x, c.y); got != c.want {
			t.Errorf("findAllSeamHit(%d, %d) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

// TestFindAllSeam_DragResizesTheColumn drives the unpinned gesture end to
// end through the modal's own mouse handler: press on the seam, move,
// release. The list must stay open (an outside press would accept it),
// the column follow the pointer, and the editor take back the slack.
func TestFindAllSeam_DragResizesTheColumn(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findAllDockRight = true
	m := openFindAllT(t, a, "count")
	sx := a.findAllSeamX()
	_, my, _, _ := m.rect(a)
	before := m.width(a)
	_, _, ewBefore, _ := a.editorRect()

	m.handleMouse(a, sx, my+5, tcell.Button1)
	if a.dragMode != findAllColsDragMode {
		t.Fatalf("dragMode = %q after a press on the seam, want %q", a.dragMode, findAllColsDragMode)
	}
	if a.modal != m {
		t.Fatal("seizing the seam must not close the list")
	}
	m.handleMouse(a, sx+6, my+5, tcell.Button1)
	m.handleMouse(a, sx+6, my+5, tcell.ButtonNone)

	if a.dragMode != "" {
		t.Errorf("dragMode = %q after release, want cleared", a.dragMode)
	}
	if got := m.width(a); got != before-6 {
		t.Errorf("width = %d after dragging the seam 6 right, want %d", got, before-6)
	}
	if _, _, ew, _ := a.editorRect(); ew != ewBefore+6 {
		t.Errorf("editor width = %d, want %d", ew, ewBefore+6)
	}
	if got := a.findAllSeamX(); got != sx+6 {
		t.Errorf("seam x = %d, want it to follow the pointer to %d", got, sx+6)
	}
}

// TestFindAllSeam_GrabbingTheBorderIsANoOp pins the carried offset: a
// press on the borrowed border cell that never moves must not shift the
// seam by the cell between them.
func TestFindAllSeam_GrabbingTheBorderIsANoOp(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findAllDockRight = true
	m := openFindAllT(t, a, "count")
	sx := a.findAllSeamX()
	_, my, _, _ := m.rect(a)
	before := m.width(a)

	m.handleMouse(a, sx+1, my+2, tcell.Button1)
	m.handleMouse(a, sx+1, my+2, tcell.Button1) // a motion report, unmoved
	if got := m.width(a); got != before {
		t.Errorf("width = %d after an unmoved grab of the border, want %d", got, before)
	}
}

// TestFindAllSeam_DragClampsBothEnds: dragged far left the editor keeps
// its reserve; far right the column keeps its floor — and the stored
// number is the clamped one, so there is no dead travel coming back.
func TestFindAllSeam_DragClampsBothEnds(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findAllDockRight = true
	m := openFindAllT(t, a, "count")

	a.dragFindAllColsTo(0)
	if _, _, ew, _ := a.editorRect(); ew != findAllMinEditorCols {
		t.Errorf("editor width = %d after a drag to the far left, want the reserve %d", ew, findAllMinEditorCols)
	}
	if a.findAllCols != a.editorBandCols()-findAllMinEditorCols {
		t.Errorf("stored width = %d, want the clamped %d", a.findAllCols, a.editorBandCols()-findAllMinEditorCols)
	}
	a.dragFindAllColsTo(a.width + 50)
	if got := m.width(a); got != findAllMinWidth {
		t.Errorf("width = %d after a drag past the right edge, want the floor %d", got, findAllMinWidth)
	}
}

// TestFindAllSeam_PinnedPressRoutesThroughTheApp: pinned, the seam sits
// outside the panel's rect, so the App's press dispatch must claim it
// (and its drag chain continue it) or the column could not be resized.
func TestFindAllSeam_PinnedPressRoutesThroughTheApp(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findAllDockRight = true
	m := openFindAllT(t, a, "count")
	m.togglePin(a)
	sx := a.findAllSeamX()
	_, my, _, _ := m.rect(a)
	before := m.width(a)

	a.handleMouse(tcell.NewEventMouse(sx, my+4, tcell.Button1, tcell.ModNone))
	if a.dragMode != findAllColsDragMode {
		t.Fatalf("dragMode = %q after a press on the pinned seam, want %q", a.dragMode, findAllColsDragMode)
	}
	// Rightward: the column opens at the editor's reserve on this band,
	// so only narrowing it is free of the clamp.
	a.handleMouse(tcell.NewEventMouse(sx+4, my+4, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(sx+4, my+4, tcell.ButtonNone, tcell.ModNone))

	if got := m.width(a); got != before-4 {
		t.Errorf("width = %d after dragging the pinned seam 4 right, want %d", got, before-4)
	}
	if a.findAllPin != m {
		t.Error("the pinned panel must survive its own resize")
	}
}

// TestFindAllSeam_DrawsTheGrip pins the affordance: a rule with the heavy
// ┃ grip on its middle rows, at the seam column — the window seams' look.
func TestFindAllSeam_DrawsTheGrip(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.findAllDockRight = true
	m := openFindAllT(t, a, "count")
	a.draw()
	a.screen.Show()
	sx := a.findAllSeamX()
	_, my, _, mh := m.rect(a)

	grip, rule := 0, 0
	for y := my; y < my+mh; y++ {
		r, _, _, _ := a.screen.GetContent(sx, y)
		switch r {
		case splitterGrip:
			grip++
		case splitterRule:
			rule++
		default:
			t.Errorf("seam cell (%d, %d) = %q, want a rule or grip glyph", sx, y, r)
		}
	}
	if grip != 3 || rule != mh-3 {
		t.Errorf("seam = %d grip + %d rule cells, want 3 + %d", grip, rule, mh-3)
	}
}

// TestFindAll_RerunKeyIsTheKeyboardTwin pins N-091's first half: the list
// owns the keyboard, so ⟳ needs a key of its own — `a` ("again"). It
// re-asks the same question of the buffer as it is now.
func TestFindAll_RerunKeyIsTheKeyboardTwin(t *testing.T) {
	a, tab := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	before := len(m.rows)
	tab.Buffer.Lines = append(tab.Buffer.Lines, "count again")
	tab.EditRev++

	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModNone))
	if len(m.rows) != before+1 {
		t.Errorf("rows = %d after a, want %d — the new occurrence", len(m.rows), before+1)
	}
	if a.modal != m {
		t.Error("re-running must keep the list open")
	}
	if !strings.Contains(m.footerHints()[0], "a re-run") {
		t.Errorf("widest hint %q should teach a re-run", m.footerHints()[0])
	}
}

// TestFindAll_MenuRevertRowServesThePinnedPanel pins N-091's second half:
// pinned, the editor owns the keys, so ≡ Find "Find all: revert location"
// is ↺'s keyboard door — it restores the origin and leaves the panel up.
func TestFindAll_MenuRevertRowServesThePinnedPanel(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 2}, false)
	origin := tab.Cursor
	m := openFindAllT(t, a, "count")
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone))
	m.togglePin(a)
	if tab.Cursor == origin {
		t.Fatal("setup: the walk should have moved the cursor")
	}

	a.menuFindAllRevert()
	if tab.Cursor != origin {
		t.Errorf("cursor = %v after the ≡ row, want the origin %v", tab.Cursor, origin)
	}
	if a.findAllPin != m {
		t.Error("the ≡ row must leave a pinned panel up, like its ↺ button")
	}
}

// TestFindAll_MenuRevertRowExplainsWithNoList: the row is never dimmed;
// with nothing to revert it says so (the unavailable-row house rule).
func TestFindAll_MenuRevertRowExplainsWithNoList(t *testing.T) {
	a, _ := seedFindAllApp(t)
	a.menuFindAllRevert()
	if !strings.Contains(a.statusMsg, "no Find all list is open") {
		t.Errorf("flash = %q, want the reason", a.statusMsg)
	}
	found := false
	for _, g := range builtinMenuGroups() {
		for _, it := range g.items {
			if it.label == "Find all: revert location" && g.title == "Find" {
				found = true
			}
		}
	}
	if !found {
		t.Error("≡ Find should carry the \"Find all: revert location\" row")
	}
}

// TestFindAll_WalksAPreview pins the list over a preview: its rows are lines
// of the source, and walking them moves the page. Esc before a pick and ↺
// both bring it back.
func TestFindAll_WalksAPreview(t *testing.T) {
	a, tab := previewFindApp(t)
	tab.MDScroll = 2
	a.showFindAll("needle")
	m, ok := a.modal.(*findAllModal)
	if !ok || len(m.rows) != 2 {
		t.Fatalf("modal %T; the source has two matches", a.modal)
	}
	a.draw()
	if !screenHasText(t, a, "First needle here") {
		t.Error("the list's first row is not shown on the page")
	}
	m.selectRow(a, 1)
	a.draw()
	if cur, _ := tab.FindCount(); cur != 2 || !screenHasText(t, a, "Second needle.") {
		t.Errorf("the second row shows hit %d", cur)
	}
	m.revertLocation(a)
	a.draw()
	if tab.MDScroll != 2 {
		t.Errorf("↺ left the page at row %d, want 2", tab.MDScroll)
	}
}

// TestFindAll_ReplaceNoBringsTheListBack is the in-file half of N-164: after
// No the list is back on its row with every hit lit, and Esc still returns
// to where the list was opened from.
func TestFindAll_ReplaceNoBringsTheListBack(t *testing.T) {
	a, tab := seedFindAllApp(t)
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)
	m := openFindAllT(t, a, "count")
	m.selectRow(a, 2)
	m.replace = newTextField("tally")
	m.confirmReplace(a)
	cm, ok := a.modal.(*confirmModal)
	if !ok {
		t.Fatalf("Replace opened %T", a.modal)
	}
	cm.cancel(a)
	if a.modal != m || m.selected != 2 {
		t.Fatalf("after No: modal %T, selected %d", a.modal, m.selected)
	}
	if tab.FindQuery != "count" || tab.FindIndex != 2 || len(tab.FindMatches) != len(m.rows) {
		t.Errorf("tint = %q at %d of %d", tab.FindQuery, tab.FindIndex, len(tab.FindMatches))
	}
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
	if a.modal != nil || tab.FindQuery != "" || tab.Cursor != (editor.Position{}) {
		t.Errorf("Esc after No: modal %T, tint %q, cursor %v", a.modal, tab.FindQuery, tab.Cursor)
	}
}

// TestPinnedList_StaysWithItsFile pins what a pinned in-file list belongs
// to: its file, not a place in the tab strip. Closing a tab to its left used
// to aim every row, and Replace, at the next file along. With its own file
// closed the list has nothing left to point at, so it goes.
func TestPinnedList_StaysWithItsFile(t *testing.T) {
	root := t.TempDir()
	a := newTestApp(t, root)
	for _, name := range []string{"left.txt", "mine.txt", "right.txt"} {
		p := filepath.Join(root, name)
		if err := writeFile(p, "needle "+name+"\nneedle\n"); err != nil {
			t.Fatal(err)
		}
		a.openFile(p)
	}
	a.switchToTab(1)
	mine := a.activeTabPtr()
	a.showFindAll("needle")
	m, ok := a.modal.(*findAllModal)
	if !ok {
		t.Fatalf("modal = %T, want the find-all list", a.modal)
	}
	m.togglePin(a)

	a.closeTab(0)
	if got := m.tab(a); got != mine {
		t.Fatalf("after closing a tab to the left the list is about %v, want mine.txt", got)
	}
	a.closeTab(a.tabIndexOf(mine))
	if a.findAllPin != nil {
		t.Error("the list outlived the file it lists")
	}
	if got := a.activeTabPtr(); got == nil || got.FindQuery != "" {
		t.Errorf("the neighbour picked up the list's tint: %+v", got)
	}
}

// TestFindAll_FreshSearchTakesOverThePinnedTint pins the order in which a new
// list takes the file from a pinned one. The pinned list gives its tint back
// as it goes; done after the new tint was on, that wiped it, and closing the
// new list then left the old one's tint in the file for good.
func TestFindAll_FreshSearchTakesOverThePinnedTint(t *testing.T) {
	a, _ := seedFindAllApp(t)
	openFindAllT(t, a, "count").togglePin(a)
	tab := a.activeTabPtr()

	a.showFindAll("func")
	m, ok := a.modal.(*findAllModal)
	if !ok {
		t.Fatalf("modal = %T, want the new list", a.modal)
	}
	if tab.FindQuery != "func" || len(tab.FindMatches) != len(m.rows) {
		t.Errorf("tint = %q with %d hits, want the new list's %d", tab.FindQuery, len(tab.FindMatches), len(m.rows))
	}
	m.abort(a)
	if tab.FindQuery != "" {
		t.Errorf("the file kept the tint of %q after both lists closed", tab.FindQuery)
	}
}
