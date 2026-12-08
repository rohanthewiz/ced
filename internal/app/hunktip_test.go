// =============================================================================
// File: internal/app/hunktip_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-10-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Tests for the change popup: its text (title, rows, clipping), the
// cell → hunk resolution and its refusals, the hover lifecycle including
// entering and scrolling the box, the click door, and what is painted.

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/lsp"
)

// hunkTipTestApp opens a 40-line file whose lines 3–4 (0-based 2–3) are
// marked changed by a hunk with a 20-row body — taller than the popup,
// so it scrolls — and draws once to settle the geometry. Returns the app
// and the screen cell of line 2's change bar.
func hunkTipTestApp(t *testing.T) (a *App, barX, barY int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "f.go")
	var src strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&src, "line %d\n", i+1)
	}
	writeFileT(t, path, src.String())

	a = newTestApp(t, dir)
	a.width, a.height = 120, 40
	a.openFile(path)
	var body []string
	for i := 0; i < 10; i++ {
		body = append(body, fmt.Sprintf("-old %d", i))
	}
	for i := 0; i < 10; i++ {
		body = append(body, fmt.Sprintf("+\tnew %d", i))
	}
	a.fileDiffs = map[string][]diffHunk{path: {{Start: 2, End: 3, Kind: diffModified, Body: body}}}
	a.draw()

	tab := a.activeTabPtr()
	ex, ey, ew, eh := a.editorRect()
	_, dy, ok := tab.PosScreenCell(editor.Position{Line: 2}, ew, eh)
	if !ok {
		t.Fatal("line 2 is not on screen")
	}
	_, annEnd := tab.AnnotationCols()
	return a, ex + annEnd, ey + dy
}

// TestHunkTipTitle names each kind in the gutter's terms, with 1-based
// line numbers and the −/+ size.
func TestHunkTipTitle(t *testing.T) {
	cases := []struct {
		h    diffHunk
		want string
	}{
		{diffHunk{Start: 4, End: 4, Kind: diffAdded, Body: []string{"+a"}}, "Added · line 5  +1"},
		{diffHunk{Start: 4, End: 6, Kind: diffModified, Body: []string{"-a", "+b", "+c", "+d"}}, "Changed · lines 5–7  −1 +3"},
		{diffHunk{Start: 9, End: 9, Kind: diffDeleted, Body: []string{"-a", "-b"}}, "Removed · below line 10  −2"},
		{diffHunk{Start: 0, End: 0, Kind: diffDeleted, Top: true, Body: []string{"-a"}}, "Removed · above line 1  −1"},
	}
	for _, c := range cases {
		if got := hunkTipTitle(c.h); got != c.want {
			t.Errorf("title = %q, want %q", got, c.want)
		}
	}
}

// TestHunkTipLines keeps the prefixes, expands tabs and drops CRs.
func TestHunkTipLines(t *testing.T) {
	got := hunkTipLines(diffHunk{Body: []string{"-\tx\r", "+y"}})
	if len(got) != 2 || got[0] != "-    x" || got[1] != "+y" {
		t.Fatalf("rows = %q", got)
	}
}

// TestClipRunesAndScrollClamp pins the two small helpers the painter
// leans on: clipping marks its cut, the scroll stays inside the content.
func TestClipRunesAndScrollClamp(t *testing.T) {
	if got := clipRunes("abcdef", 4); got != "abc…" {
		t.Errorf("clip = %q", got)
	}
	if got := clipRunes("abc", 4); got != "abc" {
		t.Errorf("short clip = %q", got)
	}
	if got := clampHunkTipScroll(50, 20, 16); got != 4 {
		t.Errorf("clamp high = %d, want 4", got)
	}
	if got := clampHunkTipScroll(-3, 20, 16); got != 0 {
		t.Errorf("clamp low = %d, want 0", got)
	}
	if got := clampHunkTipScroll(2, 5, 16); got != 0 {
		t.Errorf("content that fits must not scroll, got %d", got)
	}
}

// TestHunkAtCell answers only on the bar itself: the mark cell of a
// changed line. The code beside it, an unchanged line's mark cell, and a
// changed line whose mark cell shows a diagnostic dot are all refused.
func TestHunkAtCell(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	if h, ok := a.hunkAtCell(barX, barY); !ok || h.Start != 2 {
		t.Fatalf("bar cell → %+v, %v", h, ok)
	}
	if _, ok := a.hunkAtCell(barX, barY+1); !ok {
		t.Error("the hunk's second line has a bar too")
	}
	if _, ok := a.hunkAtCell(barX+1, barY); ok {
		t.Error("the code beside the bar answered")
	}
	if _, ok := a.hunkAtCell(barX-1, barY); ok {
		t.Error("the line number answered")
	}
	if _, ok := a.hunkAtCell(barX, barY+5); ok {
		t.Error("an unchanged line's mark cell answered")
	}

	path := a.activeTabPtr().Path
	a.lsp.diags = map[string][]lsp.Diagnostic{path: {{
		Range:    lsp.Range{Start: lsp.Position{Line: 2}, End: lsp.Position{Line: 2, Character: 1}},
		Severity: lsp.SeverityError, Message: "boom",
	}}}
	if _, ok := a.hunkAtCell(barX, barY); ok {
		t.Error("a line whose mark cell shows a dot answered with the change")
	}
}

// TestHunkTip_Lifecycle walks the hover path: a rest on the bar arms and
// the tick opens; the box hangs off the anchor without covering it;
// motion INTO the box keeps it and is claimed; the wheel inside scrolls
// (clamped) and is claimed; the wheel outside closes and falls through.
func TestHunkTip_Lifecycle(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)

	before := a.hunkTip.seq
	a.noteHunkTipPointer(barX+3, barY, tcell.ButtonNone)
	if a.hunkTip.seq != before {
		t.Error("a pointer over code armed the popup")
	}
	a.noteHunkTipPointer(barX, barY, tcell.ButtonNone)
	if a.hunkTip.seq == before {
		t.Fatal("a pointer on the bar armed nothing")
	}
	stale := a.hunkTip.seq - 1
	a.handleHunkTipTick(&hunkTipEvent{seq: stale})
	if a.hunkTip.open {
		t.Fatal("a stale tick opened the popup")
	}
	a.handleHunkTipTick(&hunkTipEvent{seq: a.hunkTip.seq})
	if !a.hunkTip.open || len(a.hunkTip.lines) != 20 {
		t.Fatalf("tick left the popup %+v", a.hunkTip)
	}

	a.draw()
	b := a.hunkTip.box
	if b.w == 0 || b.h != hunkTipMaxRows+2 {
		t.Fatalf("box = %+v, want %d rows tall", b, hunkTipMaxRows+2)
	}
	if a.hunkTipContains(barX, barY) {
		t.Error("the popup covers the bar it describes")
	}

	// The trip from the bar into the box: the cell below the anchor.
	if !a.noteHunkTipPointer(barX, barY+1, tcell.ButtonNone) || !a.hunkTip.open {
		t.Fatal("moving into the box should keep it open and be claimed")
	}
	if !a.noteHunkTipPointer(barX+5, barY+4, tcell.WheelDown) {
		t.Fatal("the wheel inside the box was not claimed")
	}
	if a.hunkTip.scroll != wheelLines {
		t.Errorf("scroll = %d, want %d", a.hunkTip.scroll, wheelLines)
	}
	for i := 0; i < 10; i++ {
		a.noteHunkTipPointer(barX+5, barY+4, tcell.WheelDown)
	}
	if want := 20 - hunkTipMaxRows; a.hunkTip.scroll != want {
		t.Errorf("scroll ran to %d, want clamp at %d", a.hunkTip.scroll, want)
	}

	if a.noteHunkTipPointer(b.x+b.w+2, barY, tcell.WheelDown) {
		t.Error("the wheel outside the box was claimed")
	}
	if a.hunkTip.open {
		t.Error("the wheel outside the box left it open")
	}
}

// TestHunkTip_MotionOffCloses: leaving both the bar and the box does not
// close the popup at once — it starts the leave grace, without claiming
// the motion — and the grace's tick closes it. A stale tick does not.
func TestHunkTip_MotionOffCloses(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	a.openHunkTipAt(barX, barY)
	a.draw()
	if a.noteHunkTipPointer(barX+3, barY, tcell.ButtonNone) {
		t.Error("motion off the popup was claimed")
	}
	if !a.hunkTip.open || !a.hunkTip.leaving {
		t.Fatalf("the first step off closed the popup (open=%v leaving=%v)",
			a.hunkTip.open, a.hunkTip.leaving)
	}
	a.handleHunkTipLeaveTick(&hunkTipLeaveEvent{seq: a.hunkTip.leaveSeq - 1})
	if !a.hunkTip.open {
		t.Error("a stale grace tick closed the popup")
	}
	a.handleHunkTipLeaveTick(&hunkTipLeaveEvent{seq: a.hunkTip.leaveSeq})
	if a.hunkTip.open {
		t.Error("the grace ran out with the pointer away and the popup stayed")
	}
}

// TestHunkTip_CurvedTripReachesTheBox is the reported bug: a pointer
// heading for the popup's text first lands on the code to the bar's
// right, or wobbles onto the next line's number left of the box, and the
// popup used to close on that first cell — so the click into the change
// view (Revert) could never land. Driven through the real router: the
// popup survives the trip, the grace armed on the way is stale once the
// box is reached, and a left click inside opens the change view.
func TestHunkTip_CurvedTripReachesTheBox(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	a.openHunkTipAt(barX, barY)
	a.draw()
	move := func(x, y int) {
		a.handleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	}
	inX, inY := barX+2, barY+3
	if !a.hunkTipContains(inX, inY) || a.hunkTipContains(barX-1, barY+1) {
		t.Fatalf("fixture: box %+v vs the path cells", a.hunkTip.box)
	}

	move(barX+2, barY) // right along the changed line, toward the text
	armed := a.hunkTip.leaveSeq
	move(barX-1, barY+1) // a wobble onto the next line's number
	if !a.hunkTip.open {
		t.Fatal("the popup closed on the way to it")
	}
	move(inX, inY)
	if !a.hunkTip.open || a.hunkTip.leaving {
		t.Fatalf("in the box: open=%v leaving=%v", a.hunkTip.open, a.hunkTip.leaving)
	}
	a.handleHunkTipLeaveTick(&hunkTipLeaveEvent{seq: armed})
	if !a.hunkTip.open {
		t.Fatal("the grace armed on the way in closed the popup being read")
	}

	a.handleEvent(tcell.NewEventMouse(inX, inY, tcell.Button1, tcell.ModNone))
	if _, ok := a.modal.(*hunkViewModal); !ok {
		t.Fatalf("a click inside the popup opened %T, want the change view", a.modal)
	}
}

// TestHunkTip_BackOnTheBarCancelsTheGrace: a wobble off the bar and back
// is not a departure. The wobble's tick is stale, and the next departure
// starts a grace of its own.
func TestHunkTip_BackOnTheBarCancelsTheGrace(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	a.openHunkTipAt(barX, barY)
	a.draw()
	a.noteHunkTipPointer(barX-1, barY, tcell.ButtonNone)
	wobble := a.hunkTip.leaveSeq
	a.noteHunkTipPointer(barX, barY, tcell.ButtonNone)
	if a.hunkTip.leaving {
		t.Error("back on the bar, the grace is still running")
	}
	a.handleHunkTipLeaveTick(&hunkTipLeaveEvent{seq: wobble})
	if !a.hunkTip.open {
		t.Fatal("the wobble's tick closed a popup the pointer came back to")
	}
	a.noteHunkTipPointer(barX+1, barY, tcell.ButtonNone)
	if !a.hunkTip.leaving || a.hunkTip.leaveSeq == wobble {
		t.Errorf("a fresh departure did not start its own grace (seq %d)", a.hunkTip.leaveSeq)
	}
}

// TestHunkTip_LateMotionClosesWithoutTheTick: the deadline runs from the
// FIRST step off — motion inside it keeps the popup, and motion after it
// closes the popup by itself, so a lost grace tick never leaves a popup
// stuck open.
func TestHunkTip_LateMotionClosesWithoutTheTick(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	a.openHunkTipAt(barX, barY)
	a.draw()
	a.noteHunkTipPointer(barX+3, barY, tcell.ButtonNone)
	a.noteHunkTipPointer(barX+4, barY, tcell.ButtonNone)
	if !a.hunkTip.open {
		t.Fatal("motion inside the grace closed the popup")
	}
	a.hunkTip.leftAt = time.Now().Add(-2 * hunkTipLeaveGrace) // the tick never came
	if a.noteHunkTipPointer(barX+5, barY, tcell.ButtonNone) {
		t.Error("the closing motion was claimed")
	}
	if a.hunkTip.open {
		t.Error("motion past the deadline left the popup open")
	}
}

// TestHunkTip_GraceExpiryArmsTheBarItLandedOn: a pointer that left one
// change and came to rest on another change's bar gets THAT bar's popup
// once the first one's grace runs out — its arrival was not armed while
// the first popup was up.
func TestHunkTip_GraceExpiryArmsTheBarItLandedOn(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	tab := a.activeTabPtr()
	a.fileDiffs[tab.Path] = append(a.fileDiffs[tab.Path],
		diffHunk{Start: 30, End: 30, Kind: diffAdded, Body: []string{"+line 31"}})
	_, ey, ew, eh := a.editorRect()
	_, dy, ok := tab.PosScreenCell(editor.Position{Line: 30}, ew, eh)
	if !ok {
		t.Fatal("fixture: line 30 is not on screen")
	}
	otherY := ey + dy

	a.openHunkTipAt(barX, barY)
	a.draw()
	if a.hunkTipContains(barX, otherY) {
		t.Fatal("fixture: the popup covers the second bar")
	}
	a.noteHunkTipPointer(barX, otherY, tcell.ButtonNone)
	a.handleHunkTipLeaveTick(&hunkTipLeaveEvent{seq: a.hunkTip.leaveSeq})
	if a.hunkTip.open {
		t.Fatal("the grace ran out and the first popup stayed")
	}
	a.handleHunkTipTick(&hunkTipEvent{seq: a.hunkTip.seq})
	if !a.hunkTip.open || a.hunkTip.hunk.Start != 30 {
		t.Errorf("after the grace the resting bar's popup did not open: %+v", a.hunkTip.hunk)
	}
}

// TestHunkTip_AnotherTooltipTakesOverDuringTheGrace: one box at a time.
// A diagnostic dwell armed while crossing code on the way INTO the box
// is cancelled there, so nothing stacks on the box being read; but a
// pointer that leaves and rests long enough for another box — the
// diagnostic tooltip, an LSP hover answer, an overflow count — gets that
// box, and the lingering change popup closes.
func TestHunkTip_AnotherTooltipTakesOverDuringTheGrace(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	tab := a.activeTabPtr()
	// A diagnostic on line 1's code, two rows above the bar: off the
	// popup, and not on the changed line (a dot there would refuse it).
	a.lsp.diags = map[string][]lsp.Diagnostic{tab.Path: {{
		Range:    lsp.Range{Start: lsp.Position{Line: 0}, End: lsp.Position{Line: 0, Character: 4}},
		Severity: lsp.SeverityError, Message: "boom",
	}}}
	diagX, diagY := barX+1, barY-2
	move := func(x, y int) {
		a.handleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	}

	a.openHunkTipAt(barX, barY)
	a.draw()
	before := a.diagTip.seq
	move(diagX, diagY)
	armed := a.diagTip.seq
	if armed == before {
		t.Fatal("fixture: crossing the diagnosed code armed no diagnostic dwell")
	}
	move(barX+2, barY+3) // into the box
	a.handleDiagTipTick(&diagTipEvent{seq: armed})
	if a.diagTip.open {
		t.Error("a dwell armed on the way in stacked a box on the popup being read")
	}
	if !a.hunkTip.open {
		t.Fatal("reaching the box closed it")
	}

	// Leave again and rest on the diagnostic: it takes over.
	move(diagX, diagY)
	a.handleDiagTipTick(&diagTipEvent{seq: a.diagTip.seq})
	if !a.diagTip.open {
		t.Fatal("fixture: the diagnostic tooltip did not open")
	}
	if a.hunkTip.open {
		t.Error("the diagnostic tooltip opened under a lingering change popup")
	}

	// An LSP hover answer for code beside the bar.
	a.closeDiagTip()
	a.openHunkTipAt(barX, barY)
	a.draw()
	a.noteHunkTipPointer(barX+1, barY, tcell.ButtonNone)
	a.handleHoverDwellResult(&lspHoverEvent{
		seq: a.hoverDwell.seq, path: tab.Path, text: "func f()",
		dwell: true, ax: barX + 1, ay: barY,
	})
	if !a.hoverDwell.open {
		t.Fatal("fixture: the hover answer opened nothing")
	}
	if a.hunkTip.open {
		t.Error("the LSP hover opened under a lingering change popup")
	}

	// An overflow marker's count.
	a.closeHoverDwell()
	a.openHunkTipAt(barX, barY)
	a.draw()
	markers := a.overflowMarkers()
	if len(markers) == 0 {
		t.Fatal("fixture: no overflow marker on a 40-line file")
	}
	a.overflowTip.x, a.overflowTip.y = markers[0].x, markers[0].y
	a.handleOverflowTipTick(&overflowTipEvent{seq: a.overflowTip.seq})
	if !a.overflowTip.open {
		t.Fatal("fixture: the overflow popup did not open")
	}
	if a.hunkTip.open {
		t.Error("the overflow popup opened under a lingering change popup")
	}
}

// TestHunkGutterPress pins the click door: a press on the bar opens the
// popup without moving the caret, the release keeps it, a second click
// closes it, and a press on code is left to the caret.
func TestHunkGutterPress(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	tab := a.activeTabPtr()
	start := tab.Cursor
	press := func(x, y int) bool {
		a.noteHunkTipPointer(x, y, tcell.Button1) // the router's order
		return a.hunkGutterPress(x, y)
	}
	if press(barX+3, barY) {
		t.Error("a press on code was claimed")
	}
	if !press(barX, barY) || !a.hunkTip.open {
		t.Fatalf("bar press left the popup %+v", a.hunkTip)
	}
	if tab.Cursor != start {
		t.Errorf("cursor moved to %+v", tab.Cursor)
	}
	a.noteHunkTipPointer(barX, barY, tcell.ButtonNone) // the release
	if !a.hunkTip.open {
		t.Error("the release closed the popup it opened")
	}
	if !press(barX, barY) || a.hunkTip.open {
		t.Error("a second click on the bar should be claimed and close it")
	}
}

// TestHunkTip_DrawsDiffAndPosition reads the painted popup: the title in
// the top border, colored -/+ rows, the ▾ marker, and the "a–b of n"
// position in the bottom border; scrolling moves both.
func TestHunkTip_DrawsDiffAndPosition(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	a.openHunkTipAt(barX, barY)
	a.draw()
	b := a.hunkTip.box

	top := screenRow(t, a, b.y, b.x, b.w)
	if !strings.Contains(top, "Changed · lines 3–4  −10 +10") {
		t.Errorf("top border = %q", top)
	}
	first := screenRow(t, a, b.y+1, b.x, b.w)
	if !strings.Contains(first, "-old 0") {
		t.Errorf("first row = %q", first)
	}
	_, _, st, _ := a.screen.GetContent(b.x+2, b.y+1)
	if fg, _, _ := st.Decompose(); fg != a.theme.GitDeleted {
		t.Errorf("a removed row is not drawn in GitDeleted")
	}
	if r, _, _, _ := a.screen.GetContent(b.x+b.w-1, b.y+b.h-2); r != overflowDownRune {
		t.Errorf("no ▾ on the border with rows below (got %q)", r)
	}
	if bottom := screenRow(t, a, b.y+b.h-1, b.x, b.w); !strings.Contains(bottom, "1–16 of 20") {
		t.Errorf("bottom border = %q", bottom)
	}

	a.scrollHunkTip(100)
	a.draw()
	if bottom := screenRow(t, a, b.y+b.h-1, b.x, b.w); !strings.Contains(bottom, "5–20 of 20") {
		t.Errorf("scrolled bottom border = %q", bottom)
	}
	last := screenRow(t, a, b.y+b.h-2, b.x, b.w)
	if !strings.Contains(last, "+    new 9") {
		t.Errorf("last row = %q (tabs should expand)", last)
	}
	if r, _, _, _ := a.screen.GetContent(b.x+b.w-1, b.y+1); r != overflowUpRune {
		t.Errorf("no ▴ on the border with rows above (got %q)", r)
	}
}

// TestHunkTip_KeyAndTabSwitchHide: a key closes the popup (the passive
// contract), and a popup for another tab is never drawn over this one.
func TestHunkTip_KeyAndTabSwitchHide(t *testing.T) {
	a, barX, barY := hunkTipTestApp(t)
	a.openHunkTipAt(barX, barY)
	a.handleEvent(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	if a.hunkTip.open {
		t.Error("a key left the popup open")
	}

	a.openHunkTipAt(barX, barY)
	a.hunkTip.path = "/somewhere/else.go"
	if a.hunkTipVisible() {
		t.Error("a popup for another file is visible over this tab")
	}
}

// TestLoadFileDiff_CarriesHunkBodies runs real git: the hunks the gutter
// gets now carry the text the popup shows.
func TestLoadFileDiff_CarriesHunkBodies(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	dir, file := initTestRepo(t)
	if err := os.WriteFile(file, []byte("one\nTWO\nthree\nfour\n"), 0644); err != nil {
		t.Fatal(err)
	}
	hunks := loadFileDiff(dir, file)
	if len(hunks) != 1 || strings.Join(hunks[0].Body, "|") != "-two|+TWO" {
		t.Fatalf("hunks = %+v", hunks)
	}
}
