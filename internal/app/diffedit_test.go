// =============================================================================
// File: internal/app/diffedit_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-07
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rohanthewiz/ced/internal/editor"
)

// seedEditCompare opens mine.txt, compares it with other.txt, draws once
// so the pane has geometry, and returns the app. The two files differ on
// line 2 ("B" / "b") and line 10 ("J" / "j").
func seedEditCompare(t *testing.T) *App {
	t.Helper()
	a := seedDiffApp(t)
	a.draw()
	return a
}

// compareRowOf is the display row of the first unified line equal to ln.
func compareRowOf(t *testing.T, a *App, ln string) int {
	t.Helper()
	rows := a.compareRows()
	for i, r := range rows {
		if r.full && a.compare.lines[r.left] == ln {
			return i
		}
		if !r.full && r.right >= 0 && a.compare.lines[r.right] == ln {
			return i
		}
	}
	t.Fatalf("no row shows %q in %q", ln, a.compare.lines)
	return -1
}

// diffEditClick sends a left press and its release at (x, y) through the event
// dispatcher, so the after-event hooks run as they do for a real click.
func diffEditClick(a *App, x, y int) {
	a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	a.handleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
}

// TestDiffEditListing_RendersEveryLineAndMapsBothWays pins the whole-file
// listing: one header carrying the label, every line of both sides with
// its prefix, and the two maps between it and the buffer.
func TestDiffEditListing_RendersEveryLineAndMapsBothWays(t *testing.T) {
	old := []string{"a", "b", "c", ""}
	cur := []string{"a", "B", "c", "d", ""}
	doc := diffEditListing(old, cur, false, "x ↔ y")
	want := []string{"@@ -1,4 +1,5 @@ ✎ x ↔ y", " a", "-b", "+B", " c", "+d", " "}
	if !reflect.DeepEqual(doc.lines, want) {
		t.Fatalf("lines = %q, want %q", doc.lines, want)
	}
	if !reflect.DeepEqual(doc.lineRow, []int{1, 3, 4, 5, 6}) {
		t.Errorf("lineRow = %v", doc.lineRow)
	}
	if !reflect.DeepEqual(doc.bufLine, []int{-1, 0, -1, 1, 2, 3, 4}) {
		t.Errorf("bufLine = %v", doc.bufLine)
	}
	if doc.added != 2 || doc.removed != 1 {
		t.Errorf("stats = +%d −%d, want +2 −1", doc.added, doc.removed)
	}
}

// TestDiffEditListing_IdenticalSidesStillShowTheFile: unlike a unified
// diff, a pane being edited must show the file when nothing differs.
func TestDiffEditListing_IdenticalSidesStillShowTheFile(t *testing.T) {
	doc := diffEditListing([]string{"a"}, []string{"a"}, false, "")
	if want := []string{"@@ -1 +1 @@", " a"}; !reflect.DeepEqual(doc.lines, want) {
		t.Fatalf("lines = %q, want %q", doc.lines, want)
	}
	empty := diffEditListing(nil, []string{""}, false, "")
	if want := []string{"@@ -0,0 +1 @@", "+"}; !reflect.DeepEqual(empty.lines, want) {
		t.Fatalf("empty old: lines = %q, want %q", empty.lines, want)
	}
}

// TestDiffEditListing_IgnoreWSCarriesTheBufferText: under ws a re-spaced
// line is context, and its text is the BUFFER's — the text the caret
// indexes into.
func TestDiffEditListing_IgnoreWSCarriesTheBufferText(t *testing.T) {
	doc := diffEditListing([]string{"a  b"}, []string{"a b"}, true, "")
	if want := []string{"@@ -1 +1 @@", " a b"}; !reflect.DeepEqual(doc.lines, want) {
		t.Fatalf("lines = %q, want %q", doc.lines, want)
	}
}

// TestDiffEditSides_TrailingLineOnlyWhenTheBufferHasOne pins the newline
// model: the old side gains the empty last line only when the buffer
// ends in one, and the held slice's spare capacity is never written.
func TestDiffEditSides_TrailingLineOnlyWhenTheBufferHasOne(t *testing.T) {
	backing := []string{"a", "b", "SENTINEL"}
	old := backing[:2]
	got := diffEditSides(old, []string{"a", ""})
	if !reflect.DeepEqual(got, []string{"a", "b", ""}) {
		t.Fatalf("sides = %q", got)
	}
	if backing[2] != "SENTINEL" {
		t.Fatal("diffEditSides wrote into the held slice's capacity")
	}
	if got := diffEditSides(old, []string{"a", "b"}); !reflect.DeepEqual(got, old) {
		t.Fatalf("no final newline: sides = %q, want the old side as held", got)
	}
}

// TestDiffEditRange spells ranges the way git does.
func TestDiffEditRange(t *testing.T) {
	for n, want := range map[int]string{0: "0,0", 1: "1", 7: "1,7"} {
		if got := diffEditRange(n); got != want {
			t.Errorf("diffEditRange(%d) = %q, want %q", n, got, want)
		}
	}
}

// TestDiffEditChanges finds maximal runs of removals and additions, the
// units the chips revert, skipping the header.
func TestDiffEditChanges(t *testing.T) {
	lines := []string{"@@ -1,5 +1,5 @@", " a", "-b", "+B", "+C", " c", "-d", " e"}
	want := []diffEditChange{{from: 2, to: 5}, {from: 6, to: 7}}
	if got := diffEditChanges(lines); !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %v, want %v", got, want)
	}
	if got := diffEditChanges([]string{"@@ -1 +1 @@", " a"}); len(got) != 0 {
		t.Fatalf("no changes expected, got %v", got)
	}
}

// TestDiffEditColumns_RoundTripThroughTabs: the display column of a rune
// and the rune under a display column agree, tabs expanded to the
// painters' stops; a click on a tab's right half lands after it.
func TestDiffEditColumns_RoundTripThroughTabs(t *testing.T) {
	line := "\tab\tc"
	for col := 0; col <= len([]rune(line)); col++ {
		if got := diffEditRuneCol(line, diffEditDisplayCol(line, col)); got != col {
			t.Errorf("rune col %d → display %d → rune %d", col, diffEditDisplayCol(line, col), got)
		}
	}
	if got := diffEditDisplayCol(line, 1); got != hunkTipTabWidth {
		t.Errorf("after the leading tab: display col %d, want %d", got, hunkTipTabWidth)
	}
	if got := diffEditRuneCol(line, hunkTipTabWidth-1); got != 1 {
		t.Errorf("right half of the tab: rune %d, want 1", got)
	}
	if got := diffEditRuneCol(line, 99); got != len([]rune(line)) {
		t.Errorf("past the end: rune %d, want the end", got)
	}
	if got := diffEditDisplayCol("ab", 4); got != 4 {
		t.Errorf("a col past the end counts a cell per rune: got %d", got)
	}
}

// TestDiffEditRevertEdit_PutsTheOldSideBack applies the revert of the one
// change in each pair to a buffer holding the new text and checks the
// buffer comes out as the old text — replacement, pure addition (middle
// and end), pure removal (middle and end), with and without a final
// newline.
func TestDiffEditRevertEdit_PutsTheOldSideBack(t *testing.T) {
	cases := []struct{ name, old, cur string }{
		{"replace", "a\nb\nc\n", "a\nB\nc\n"},
		{"replace two with one", "a\nb\nc\nd\n", "a\nX\nd\n"},
		{"added in the middle", "a\nc\n", "a\nb\nc\n"},
		{"added at the end, no newline", "a", "a\nb"},
		{"added at the end, newline", "a\n", "a\nb\n"},
		{"added everything", "", "x\ny"},
		{"removed in the middle", "a\nb\nc\n", "a\nc\n"},
		{"removed at the end, no newline", "a\nb", "a"},
		{"removed at the end, newline", "a\nb\n", "a\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tab, _ := editor.NewTab("")
			tab.Buffer = editor.NewBuffer(tc.cur)
			buf := tab.Buffer.Lines
			doc := diffEditListing(diffEditSides(splitOld(tc.old), buf), buf, false, "")
			chs := diffEditChanges(doc.lines)
			if len(chs) != 1 {
				t.Fatalf("fixture: %d changes in %q", len(chs), doc.lines)
			}
			e, why := diffEditRevertEdit(buf, doc.lines, doc.bufLine, chs[0].from)
			if why != "" {
				t.Fatalf("refused: %s", why)
			}
			if _, ok := tab.ApplyMultiEdit([]editor.Edit{e}); !ok {
				t.Fatalf("edit %+v did not apply", e)
			}
			if got := tab.Buffer.String(); got != tc.old {
				t.Fatalf("buffer = %q, want %q (edit %+v)", got, tc.old, e)
			}
		})
	}
}

// splitOld is the old side as the session holds it (diff.SplitLines).
func splitOld(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// TestDiffEditRevertEdit_RefusesAStaleBuffer: verify, never guess — a
// buffer that no longer holds the change's added lines is refused.
func TestDiffEditRevertEdit_RefusesAStaleBuffer(t *testing.T) {
	buf := []string{"a", "B", "c", ""}
	doc := diffEditListing([]string{"a", "b", "c", ""}, buf, false, "")
	stale := []string{"a", "typed since", "c", ""}
	if _, why := diffEditRevertEdit(stale, doc.lines, doc.bufLine, 2); why != compareStaleReason {
		t.Fatalf("why = %q, want the stale refusal", why)
	}
	if _, why := diffEditRevertEdit(buf, doc.lines, doc.bufLine, 1); why == "" {
		t.Fatal("a context row was accepted as a change")
	}
}

// TestDiffEditBegin_ClickOnTheNewSideStartsAtTheClick pins the main door:
// a press on a "+" row's text of an editable comparison starts editing
// with the caret at that character, the pane showing the WHOLE file, and
// the clicked line still on the screen row that was clicked.
func TestDiffEditBegin_ClickOnTheNewSideStartsAtTheClick(t *testing.T) {
	a := seedEditCompare(t)
	d := a.comparePaint()
	r := compareRowOf(t, a, "+B")
	vis := r - a.compare.scroll
	a.handleEvent(tcell.NewEventMouse(d.x+1, d.y+vis, tcell.Button1, tcell.ModNone))
	if !a.diffEditOn(diffSurfCompare) {
		t.Fatalf("no edit session; flash %q", a.statusMsg)
	}
	if a.dragMode != diffEditDragMode {
		t.Errorf("dragMode = %q, want %q", a.dragMode, diffEditDragMode)
	}
	tab := a.activeTabPtr()
	if tab.Cursor != (editor.Position{Line: 1, Col: 0}) {
		t.Fatalf("caret = %+v, want line 1 col 0", tab.Cursor)
	}
	if len(a.compare.lines) < tab.Buffer.LineCount() {
		t.Fatalf("listing has %d lines for a %d-line buffer — not the whole file", len(a.compare.lines), tab.Buffer.LineCount())
	}
	// The pane can't scroll above its first row, so a line with fewer
	// rows above it than the click's screen row lands as low as it can.
	want := min(vis, a.diffEditRowOf(1))
	if got := a.diffEditRowOf(1) - a.compare.scroll; got != want {
		t.Errorf("clicked line moved from screen row %d to %d, want %d", vis, got, want)
	}
}

// TestDiffEdit_TypingGoesToTheTabAndRediffsLive: keys go through the
// editor's own switch onto the tab, and the next frame's listing shows
// the edit — no ⟳ needed.
func TestDiffEdit_TypingGoesToTheTabAndRediffsLive(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{line: 0, set: true}, -1)
	if !a.diffEditOn(diffSurfCompare) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	a.handleEvent(keyEvent(tcell.KeyRune, 'Z'))
	a.draw()
	tab := a.activeTabPtr()
	if !strings.HasPrefix(tab.Buffer.Lines[0], "Z") {
		t.Fatalf("the key did not reach the tab: %q", tab.Buffer.Lines[0])
	}
	// Line 0's edit touches line 1's existing change, so the two merge
	// into one run: -a -b +Za +B.
	joined := strings.Join(a.compare.lines, "\n")
	if !strings.Contains(joined, "\n-a\n") || !strings.Contains(joined, "\n+Za\n") {
		t.Fatalf("listing did not re-diff:\n%s", joined)
	}
	if a.compare.added != 3 || a.compare.remove != 3 {
		t.Errorf("stats = +%d −%d, want +3 −3", a.compare.added, a.compare.remove)
	}
}

// TestDiffEdit_CaretIsTheTerminalCursor: the frame moves the terminal's
// cursor off the editor onto the caret's cell in the pane.
func TestDiffEdit_CaretIsTheTerminalCursor(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{line: 1, dcol: 1, set: true}, -1)
	a.draw()
	x, y, ok := a.diffEditCaretCell()
	if !ok {
		t.Fatal("caret cell not on screen")
	}
	cx, cy, visible := a.screen.(tcell.SimulationScreen).GetCursor()
	if !visible || cx != x || cy != y {
		t.Fatalf("cursor at (%d,%d) visible=%v, want (%d,%d)", cx, cy, visible, x, y)
	}
	if got := screenRow(t, a, y, x-1, 2); got != "B" && !strings.HasPrefix(got, "B") {
		// The caret sits after "B" on its line ("B" then end of line).
		t.Logf("cells around the caret: %q", got)
	}
}

// TestDiffEdit_PressOutsideEndsAndBringsBackHunks: a press in the editor
// ends editing, and the pane goes back to hunks diffed against the
// buffer as it is NOW — the edit made in the pane included.
func TestDiffEdit_PressOutsideEndsAndBringsBackHunks(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{line: 0, set: true}, -1)
	a.handleEvent(keyEvent(tcell.KeyRune, 'Z'))
	a.draw()
	ex, ey, _, _ := a.editorRect()
	diffEditClick(a, ex+2, ey+1)
	if a.diffEdit.s != nil {
		t.Fatal("a press in the editor left the pane editing")
	}
	if len(a.compare.lines) == 0 || !strings.HasPrefix(a.compare.lines[0], "--- ") {
		t.Fatalf("pane is not back to hunks: %q", a.compare.lines)
	}
	if !strings.Contains(strings.Join(a.compare.lines, "\n"), "+Za") {
		t.Fatalf("the hunks don't include the edit made in the pane:\n%s", strings.Join(a.compare.lines, "\n"))
	}
}

// TestDiffEdit_EscKeepsEditing: Esc is the leader, not a way out — Esc-s
// must save while the pane is being edited.
func TestDiffEdit_EscKeepsEditing(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{}, -1)
	a.handleEvent(keyEvent(tcell.KeyEsc, 0))
	if !a.diffEditOn(diffSurfCompare) {
		t.Fatal("Esc ended editing")
	}
}

// TestDiffEdit_TabSwitchEndsEditing: the session's tab must be the active
// one; switching away ends it on that event.
func TestDiffEdit_TabSwitchEndsEditing(t *testing.T) {
	a := seedEditCompare(t)
	a.openFile(filepath.Join(a.rootDir, "other.txt"))
	a.switchToTab(0)
	a.compareEditStart(diffEditAt{}, -1)
	if !a.diffEditOn(diffSurfCompare) {
		t.Fatalf("no session; flash %q", a.statusMsg)
	}
	a.switchToTab(1)
	a.diffEditAfterEvent()
	if a.diffEdit.s != nil {
		t.Fatal("switching tabs left the pane editing")
	}
}

// TestDiffEdit_KeyboardTakenElsewhereEnds: focusing the tree (or any
// surface that takes the keys) ends the session.
func TestDiffEdit_KeyboardTakenElsewhereEnds(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{}, -1)
	a.treeFocus = true
	a.diffEditAfterEvent()
	if a.diffEdit.s != nil {
		t.Fatal("the focused tree left the pane editing")
	}
}

// TestDiffEdit_NewComparisonIsNotClobbered: a comparison started while
// editing replaces the pane's text; ending the session must NOT restore
// the old comparison's hunks over it.
func TestDiffEdit_NewComparisonIsNotClobbered(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{}, -1)
	a.compareTexts("left", []string{"p"}, "right", []string{"q"})
	a.diffEditAfterEvent()
	if a.diffEdit.s != nil {
		t.Fatal("session survived its pane's text being replaced")
	}
	if !strings.Contains(strings.Join(a.compare.lines, "\n"), "+q") {
		t.Fatalf("the new comparison was clobbered: %q", a.compare.lines)
	}
}

// TestDiffEdit_WSSwitchRediffsWithoutEnding: flipping ignore-whitespace
// re-diffs the whole-file listing; it must not install hunks over it.
func TestDiffEdit_WSSwitchRediffsWithoutEnding(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{}, -1)
	a.setDiffIgnoreWS(true)
	a.diffEditAfterEvent()
	a.draw()
	if !a.diffEditOn(diffSurfCompare) || !a.diffEdit.s.ws {
		t.Fatalf("session=%v ws=%v", a.diffEdit.s != nil, a.diffEdit.s != nil && a.diffEdit.s.ws)
	}
}

// TestDiffEdit_RevertChipPutsTheOldLineBack: the [↺] beside a change
// puts the old side back as one undo step.
func TestDiffEdit_RevertChipPutsTheOldLineBack(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{line: 0, set: true}, 0)
	a.draw()
	// The chip sits on its change's FIRST row — here "-b".
	var c diffEditChip
	found := false
	for _, ch := range a.diffEditChips() {
		if a.diffEdit.s.lines[ch.from] == "-b" {
			c, found = ch, true
		}
	}
	if !found {
		t.Fatalf("no chip for the -b change on screen (%d chips)", len(a.diffEditChips()))
	}
	if got := screenRow(t, a, c.rect.y, c.rect.x, c.rect.w); got != gitHunkChipLabel(hunkRevert) {
		t.Fatalf("chip drawn as %q", got)
	}
	diffEditClick(a, c.rect.x+1, c.rect.y)
	tab := a.activeTabPtr()
	if tab.Buffer.Lines[1] != "b" {
		t.Fatalf("line 1 = %q, want the old side's %q", tab.Buffer.Lines[1], "b")
	}
	if !a.diffEditOn(diffSurfCompare) {
		t.Fatal("a chip press ended editing")
	}
	a.menuUndo()
	if tab.Buffer.Lines[1] != "B" {
		t.Fatalf("Undo did not bring the change back: %q", tab.Buffer.Lines[1])
	}
}

// TestDiffEdit_DragSelectsInTheTab: a drag after the press extends the
// TAB's selection, painted in the pane.
func TestDiffEdit_DragSelectsInTheTab(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{line: 0, set: true}, 0)
	a.draw()
	d := a.comparePaint()
	r0 := a.diffEditRowOf(0) - a.compare.scroll
	r2 := a.diffEditRowOf(2) - a.compare.scroll
	a.handleEvent(tcell.NewEventMouse(d.x+1, d.y+r0, tcell.Button1, tcell.ModNone))
	a.handleEvent(tcell.NewEventMouse(d.x+2, d.y+r2, tcell.Button1, tcell.ModNone))
	a.handleEvent(tcell.NewEventMouse(d.x+2, d.y+r2, tcell.ButtonNone, tcell.ModNone))
	tab := a.activeTabPtr()
	if got := tab.SelectionText(); got != "a\nB\nc" {
		t.Fatalf("selection = %q, want %q", got, "a\nB\nc")
	}
	a.draw()
	_, _, st, _ := a.screen.GetContent(d.x+1, d.y+r0)
	if _, bg, _ := st.Decompose(); bg != a.theme.Selection {
		t.Error("the selection is not painted in the pane")
	}
}

// TestDiffEdit_SplitLeftHalfLandsOnTheNewLine: in side by side, a press
// on the old half of a paired row puts the caret on that row's new line.
func TestDiffEdit_SplitLeftHalfLandsOnTheNewLine(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := seedEditCompare(t)
	a.setDiffSplit(true)
	a.compareEditStart(diffEditAt{line: 0, set: true}, 0)
	a.draw()
	d := a.comparePaint()
	r := a.diffEditRowOf(1) - a.compare.scroll
	pos, ok := a.diffEditPosAt(d.x+d.w/4, d.y+r, false)
	if !ok || pos.Line != 1 {
		t.Fatalf("left-half press → %+v ok=%v, want line 1", pos, ok)
	}
}

// TestDiffEdit_RemovedRowLandsBeforeItsBoundary: a press on a removed
// line (unified) puts the caret at the start of the line it sits before.
func TestDiffEdit_RemovedRowLandsBeforeItsBoundary(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{line: 0, set: true}, 0)
	a.draw()
	d := a.comparePaint()
	r := compareRowOf(t, a, "-b") - a.compare.scroll
	pos, ok := a.diffEditPosAt(d.x+3, d.y+r, false)
	if !ok || pos != (editor.Position{Line: 1}) {
		t.Fatalf("press on -b → %+v ok=%v, want line 1 col 0", pos, ok)
	}
}

// TestDiffEdit_HScrollFollowsTheCaret: a caret past the pane's width
// scrolls the body sideways, and the caret cell stays on screen.
func TestDiffEdit_HScrollFollowsTheCaret(t *testing.T) {
	long := strings.Repeat("x", 300)
	a := seedCompareApp(t, map[string]string{"mine.txt": long + "\n", "other.txt": "y\n"}, "mine.txt")
	a.compareWithFile(filepath.Join(a.rootDir, "other.txt"))
	a.draw()
	a.compareEditStart(diffEditAt{line: 0, set: true}, 0)
	a.handleEvent(keyEvent(tcell.KeyEnd, 0))
	a.draw()
	if a.diffEdit.s.hscroll == 0 {
		t.Fatal("caret at column 300 did not scroll the pane")
	}
	if _, _, ok := a.diffEditCaretCell(); !ok {
		t.Fatal("caret cell is off screen after the scroll")
	}
	a.handleEvent(keyEvent(tcell.KeyHome, 0))
	a.draw()
	if a.diffEdit.s.hscroll != 0 {
		t.Fatalf("Home left hscroll at %d", a.diffEdit.s.hscroll)
	}
}

// TestDiffEdit_ViewHoldsStillWhileTyping: side by side (where an edit
// adds no rows), typing on a line keeps every visible row where it was.
func TestDiffEdit_ViewHoldsStillWhileTyping(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := seedEditCompare(t)
	a.setDiffSplit(true)
	a.compareEditStart(diffEditAt{line: 5, set: true}, 3)
	a.draw()
	before := a.compare.scroll
	a.handleEvent(keyEvent(tcell.KeyRune, 'Q'))
	a.draw()
	if a.compare.scroll != before {
		t.Fatalf("scroll moved %d → %d while typing", before, a.compare.scroll)
	}
}

// TestDiffEdit_WheelDoesNotSnapBack: a wheel-scrolled pane stays where
// the wheel left it — the caret is revealed only when it MOVES.
func TestDiffEdit_WheelDoesNotSnapBack(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{line: 0, set: true}, 0)
	a.draw()
	a.comparePanelScroll(3)
	at := a.compare.scroll
	a.draw()
	if a.compare.scroll != at {
		t.Fatalf("scroll snapped back from %d to %d", at, a.compare.scroll)
	}
}

// TestDiffEditToggle_AndTheMenuRow: the toolbar toggle and the ≡ row
// start and stop a session; with no diff pane the row explains itself.
func TestDiffEditToggle_AndTheMenuRow(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if got := a.diffEditMenuLabel(); got != "Diff view: edit the file" {
		t.Fatalf("label = %q", got)
	}
	a.menuDiffEdit()
	if !strings.Contains(a.statusMsg, "No diff to edit") {
		t.Fatalf("flash = %q", a.statusMsg)
	}

	a = seedEditCompare(t)
	a.menuDiffEdit()
	if !a.diffEditOn(diffSurfCompare) {
		t.Fatalf("≡ row did not start editing; flash %q", a.statusMsg)
	}
	if got := a.diffEditMenuLabel(); got != "Diff view: stop editing" {
		t.Fatalf("label while editing = %q", got)
	}
	if !a.compareToolbar()[0].on {
		t.Error("the edit button is not lit while editing")
	}
	a.diffEditToggle(diffSurfCompare)
	if a.diffEdit.s != nil {
		t.Fatal("the toggle did not stop editing")
	}
	a.diffEditToggle(diffSurfLog)
	if !strings.Contains(a.statusMsg, "can't be edited") {
		t.Fatalf("log toggle flash = %q", a.statusMsg)
	}
}

// TestDiffEdit_PickerListsChanges: the ≡ Compare revert picker lists the
// live listing's changes while editing, and a pick reverts one.
func TestDiffEdit_PickerListsChanges(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{}, -1)
	a.menuCompareRevertPick()
	m, ok := a.modal.(*paletteModal)
	if !ok {
		t.Fatalf("no picker (modal %T, flash %q)", a.modal, a.statusMsg)
	}
	if len(m.items) != 2 || !strings.Contains(m.items[0].label, "line 2") {
		t.Fatalf("items = %+v", m.items)
	}
	a.closeAllModals()
	m.items[1].run(a)
	if got := a.activeTabPtr().Buffer.Lines[9]; got != "j" {
		t.Fatalf("line 10 = %q, want the old side's %q", got, "j")
	}
}

// TestDiffRowNearNewLine finds the first body row at or past a buffer
// line in a hunk listing.
func TestDiffRowNearNewLine(t *testing.T) {
	lines := []string{"--- a", "+++ b", "@@ -5,3 +5,3 @@", " e", "-f", "+F", " g"}
	var p diffPane
	p.layout(lines, false)
	if got := diffRowNearNewLine(&p, lines, 5); got != 5 {
		t.Fatalf("row for line 5 = %d, want 5 (the +F row)", got)
	}
	if got := diffRowNearNewLine(&p, lines, 0); got != 3 {
		t.Fatalf("row for line 0 = %d, want the first body row", got)
	}
	if got := diffRowNearNewLine(&p, lines, 99); got != -1 {
		t.Fatalf("row past the end = %d, want -1", got)
	}
}

// TestDiffEditTargetAt_OnlyTheNewSidesText: review-pane presses become
// edit targets only on context / "+" text; "-" rows and headers keep
// their review gestures.
func TestDiffEditTargetAt_OnlyTheNewSidesText(t *testing.T) {
	a := seedEditCompare(t)
	d := a.comparePaint()
	rows := a.compareRows()
	at, ok := diffEditTargetAt(a.compare.lines, &a.compare.pane, rows, d, compareRowOf(t, a, "+B"), d.x+1)
	if !ok || at.line != 1 || at.dcol != 0 {
		t.Fatalf("+B → %+v ok=%v", at, ok)
	}
	if _, ok := diffEditTargetAt(a.compare.lines, &a.compare.pane, rows, d, compareRowOf(t, a, "-b"), d.x+1); ok {
		t.Error("a removed line became an edit target")
	}
	if _, ok := diffEditTargetAt(a.compare.lines, &a.compare.pane, rows, d, 0, d.x+1); ok {
		t.Error("the file header became an edit target")
	}
}

// TestDiffEdit_ClickOnTheOldSideStillSelectsToCopy: not editing, a press
// on a removed line keeps the review pane's drag-to-copy.
func TestDiffEdit_ClickOnTheOldSideStillSelectsToCopy(t *testing.T) {
	a := seedEditCompare(t)
	d := a.comparePaint()
	r := compareRowOf(t, a, "-b") - a.compare.scroll
	a.handleEvent(tcell.NewEventMouse(d.x, d.y+r, tcell.Button1, tcell.ModNone))
	if a.diffEdit.s != nil || a.dragMode != "comparesel" {
		t.Fatalf("session=%v dragMode=%q, want copy-select", a.diffEdit.s != nil, a.dragMode)
	}
}

// TestDiffEdit_DoubleClickSelectsTheWord: the click that started editing
// is recorded, so a quick second one selects the word under it.
func TestDiffEdit_DoubleClickSelectsTheWord(t *testing.T) {
	a := seedCompareApp(t, map[string]string{"mine.txt": "alpha beta\n", "other.txt": "alpha\n"}, "mine.txt")
	a.compareWithFile(filepath.Join(a.rootDir, "other.txt"))
	a.draw()
	d := a.comparePaint()
	r := compareRowOf(t, a, "+alpha beta") - a.compare.scroll
	x, y := d.x+1+7, d.y+r // on "beta"
	diffEditClick(a, x, y)
	a.draw()
	// The pane re-laid out; find the same line's row again.
	y = d.y + a.diffEditRowOf(0) - a.compare.scroll
	a.lastClick = clickRecord{x: x, y: y, when: time.Now()}
	diffEditClick(a, x, y)
	if got := a.activeTabPtr().SelectionText(); got != "beta" {
		t.Fatalf("double-click selected %q, want %q", got, "beta")
	}
}

// BenchmarkDiffEditListing measures the per-frame re-diff an edited pane
// pays after a keystroke: a synthetic 5,000-line file against a copy
// with a scattering of edits.
func BenchmarkDiffEditListing(b *testing.B) {
	old, cur := benchEditSides(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		diffEditListing(old, cur, false, "bench")
	}
}

// TestDiffEditListing_Budget is the loose ceiling beside the benchmark:
// a 20,000-line file must re-diff well inside a second even under the
// race detector, or typing in a big file would stall the pane.
func TestDiffEditListing_Budget(t *testing.T) {
	old, cur := benchEditSides(20000)
	start := time.Now()
	doc := diffEditListing(old, cur, false, "budget")
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("20k-line re-diff took %v", el)
	}
	if len(doc.lineRow) != len(cur) {
		t.Fatalf("lineRow covers %d of %d lines", len(doc.lineRow), len(cur))
	}
}

// benchEditSides builds a synthetic n-line Go-ish file and an edited copy
// (every 97th line changed, every 211th removed, a line added every 307).
func benchEditSides(n int) (old, cur []string) {
	for i := 0; i < n; i++ {
		ln := "\tx" + itoa(i) + " := compute(" + itoa(i%17) + ", \"value\")"
		old = append(old, ln)
		switch {
		case i%211 == 0:
			continue
		case i%97 == 0:
			cur = append(cur, ln+" // edited")
		default:
			cur = append(cur, ln)
		}
		if i%307 == 0 {
			cur = append(cur, "\t// added "+itoa(i))
		}
	}
	return append(old, ""), append(cur, "")
}

// TestDiffEdit_ShiftWheelScrollsSideways: a sideways scroll over the
// edited pane moves its text, never below zero; elsewhere it is not
// claimed.
func TestDiffEdit_ShiftWheelScrollsSideways(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{}, -1)
	a.draw()
	d := a.comparePaint()
	a.scrollAtH(d.x+2, d.y+1, 4)
	if a.diffEdit.s.hscroll != 4 {
		t.Fatalf("hscroll = %d, want 4", a.diffEdit.s.hscroll)
	}
	a.scrollAtH(d.x+2, d.y+1, -10)
	if a.diffEdit.s.hscroll != 0 {
		t.Fatalf("hscroll = %d, want clamped to 0", a.diffEdit.s.hscroll)
	}
	ex, ey, _, _ := a.editorRect()
	if a.diffEditScrollH(ex+1, ey+1, 3) {
		t.Fatal("a scroll over the editor was claimed by the pane")
	}
}

// TestDiffEdit_ChipsHaveHoverLabels: every visible [↺] is listed by the
// one button-label enumerator.
func TestDiffEdit_ChipsHaveHoverLabels(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{line: 0, set: true}, 0)
	a.draw()
	chips := a.diffEditChips()
	if len(chips) == 0 {
		t.Fatal("fixture: no chips on screen")
	}
	tips := a.buttonTips()
	for _, c := range chips {
		found := false
		for _, tip := range tips {
			if tip.rect == c.rect {
				found = true
			}
		}
		if !found {
			t.Errorf("chip at %+v has no hover label", c.rect)
		}
	}
}

// TestDiffEdit_MenuButtonDoesNotEndEditing: the ≡ button is how a
// keyboard user reaches Undo or "stop editing", so pressing it keeps the
// session; the menu's row then ends it.
func TestDiffEdit_MenuButtonDoesNotEndEditing(t *testing.T) {
	a := seedEditCompare(t)
	a.compareEditStart(diffEditAt{}, -1)
	mx, my, _, _ := a.menuButtonRect()
	a.handleEvent(tcell.NewEventMouse(mx, my, tcell.Button1, tcell.ModNone))
	if !a.diffEditOn(diffSurfCompare) {
		t.Fatal("pressing ≡ ended editing")
	}
	a.closeAllModals()
	a.menuOpen = false
	a.menuDiffEdit()
	if a.diffEdit.s != nil {
		t.Fatal("the ≡ row did not stop editing")
	}
}
