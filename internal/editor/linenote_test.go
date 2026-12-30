// =============================================================================
// File: internal/editor/linenote_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-09-21
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// noteRow reads one row of a simulation screen back as text.
func noteRow(scr tcell.SimulationScreen, y, w int) string {
	var b strings.Builder
	for x := 0; x < w; x++ {
		r, _, _, _ := scr.GetContent(x, y)
		if r == 0 {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}

// noteScreen renders tab into a w×h simulation screen.
func noteScreen(t *testing.T, tab *Tab, w, h int) tcell.SimulationScreen {
	t.Helper()
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatalf("init: %v", err)
	}
	t.Cleanup(scr.Fini)
	scr.SetSize(w, h)
	tab.Render(scr, theme.Default(), 0, 0, w, h)
	return scr
}

// TestLineNote_PaintsAfterTheLine pins the placement: the note follows
// the line's text after a gap, on that line's row only.
func TestLineNote_PaintsAfterTheLine(t *testing.T) {
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer("x := f()\ny := 2\n")}}
	tab.SetLineNotes(map[int]string{0: "x: int"})
	scr := noteScreen(t, tab, 60, 4)

	if row := noteRow(scr, 0, 60); !strings.Contains(row, "x := f()  » x: int") {
		t.Errorf("row 0 = %q", row)
	}
	if row := noteRow(scr, 1, 60); strings.Contains(row, "»") {
		t.Errorf("row 1 has a note it was never given: %q", row)
	}
}

// TestLineNote_CostsNoGeometry pins the whole reason notes live past
// end-of-line: a click on the note lands at the end of the line, and the
// caret's cell is where it would be with no notes at all.
func TestLineNote_CostsNoGeometry(t *testing.T) {
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer("x := f()\n")}}
	bx, by, _ := tab.PosScreenCell(Position{Line: 0, Col: 8}, 60, 4)
	tab.SetLineNotes(map[int]string{0: "x: int"})
	noteScreen(t, tab, 60, 4)

	ax, ay, _ := tab.PosScreenCell(Position{Line: 0, Col: 8}, 60, 4)
	if ax != bx || ay != by {
		t.Errorf("end-of-line cell moved: (%d,%d) → (%d,%d)", bx, by, ax, ay)
	}
	if pos, ok := tab.HitTest(ax+6, ay, 60, 4); !ok || pos != (Position{Line: 0, Col: 8}) {
		t.Errorf("a click on the note = %+v, want end of line", pos)
	}
}

// TestLineNote_DroppedWhenThereIsNoRoom pins the no-squeeze rule, and
// that a note too long for its room is cut with a mark rather than
// running into the last column.
func TestLineNote_DroppedWhenThereIsNoRoom(t *testing.T) {
	long := strings.Repeat("a", 50)
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer(long + "\n")}}
	tab.SetLineNotes(map[int]string{0: "x: int"})
	scr := noteScreen(t, tab, 60, 3)
	if row := noteRow(scr, 0, 60); strings.Contains(row, "»") {
		t.Errorf("a full line still drew a note: %q", row)
	}

	tab = &Tab{Doc: &Doc{Buffer: NewBuffer("ab\n")}}
	tab.SetLineNotes(map[int]string{0: strings.Repeat("n", 200)})
	scr = noteScreen(t, tab, 40, 3)
	row := noteRow(scr, 0, 40)
	if !strings.Contains(row, "…") {
		t.Errorf("an over-long note should be cut with a mark: %q", row)
	}
	if r, _, _, _ := scr.GetContent(39, 0); r != ' ' && r != 0 {
		t.Errorf("the last column must stay free, got %q", r)
	}
}

// TestLineNote_DiesWithTheRevision pins staleness: an edit retires the
// set, so a note never describes text the server did not see.
func TestLineNote_DiesWithTheRevision(t *testing.T) {
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer("x := f()\n")}}
	tab.SetLineNotes(map[int]string{0: "x: int"})
	tab.InsertRune('z')
	if tab.LiveLineNotes() != nil {
		t.Error("an edit should retire the notes")
	}
	if row := noteRow(noteScreen(t, tab, 60, 3), 0, 60); strings.Contains(row, "»") {
		t.Errorf("a stale note was painted: %q", row)
	}
}

// TestCaretNote_PaintsOnTheCaretLineInItsColour pins the caret note: it
// sits after the caret's line in the colour it was given, upright and
// without the inlay `»`, and takes that line's slot from an inlay note.
func TestCaretNote_PaintsOnTheCaretLineInItsColour(t *testing.T) {
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer("x := f()\ny := 2\n")}}
	tab.SetLineNotes(map[int]string{0: "x: int", 1: "y: int"})
	red := tcell.NewRGBColor(0xf7, 0x76, 0x8e)
	tab.SetCaretNote(0, "✗ broken", red)
	scr := noteScreen(t, tab, 60, 4)

	row := noteRow(scr, 0, 60)
	if !strings.Contains(row, "x := f()  ✗ broken") || strings.Contains(row, "x: int") {
		t.Errorf("row 0 = %q, want the caret note in place of the inlay note", row)
	}
	_, _, st, _ := scr.GetContent(len([]rune(row[:strings.Index(row, "✗")])), 0)
	if fg, _, attr := st.Decompose(); fg != red || attr&tcell.AttrItalic != 0 {
		t.Errorf("caret note style fg=%v italic=%v, want the given colour, upright", fg, attr&tcell.AttrItalic != 0)
	}
	// The other line keeps its inlay note.
	if row := noteRow(scr, 1, 60); !strings.Contains(row, "» y: int") {
		t.Errorf("row 1 = %q, want its inlay note untouched", row)
	}
}

// TestCaretNote_FollowsTheCaretAndTheRevision pins the two staleness
// guards: a note stamped for a line the caret has since left is not
// painted, nor is one stamped against an older buffer.
func TestCaretNote_FollowsTheCaretAndTheRevision(t *testing.T) {
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer("aaa\nbbb\n")}}
	tab.SetCaretNote(0, "✗ note", tcell.ColorRed)
	tab.Cursor = Position{Line: 1}
	if row := noteRow(noteScreen(t, tab, 40, 3), 0, 40); strings.Contains(row, "note") {
		t.Errorf("note painted on a line the caret left: %q", row)
	}

	tab.Cursor = Position{Line: 0}
	tab.EditRev++
	if row := noteRow(noteScreen(t, tab, 40, 3), 0, 40); strings.Contains(row, "note") {
		t.Errorf("note painted against a newer revision: %q", row)
	}

	tab.SetCaretNote(0, "", tcell.ColorRed)
	if row := noteRow(noteScreen(t, tab, 40, 3), 0, 40); strings.Contains(row, "note") {
		t.Errorf("an empty note still painted: %q", row)
	}
}

// fakeNoteSource labels fixed lines and paints nothing else.
type fakeNoteSource struct {
	byLine map[int][]NoteRun
}

// Decorations satisfies DecorationSource with nothing to paint.
func (fakeNoteSource) Decorations(*Tab, theme.Theme, int, int) ([]Span, []GutterMark) {
	return nil, nil
}

// Notes returns the fixed labels.
func (s fakeNoteSource) Notes(*Tab, theme.Theme, int, int) map[int][]NoteRun { return s.byLine }

// TestSourceNote_PaintsRunsInTheirColours pins a source note's placement
// (the note slot after the line) and that each run keeps its own colour,
// upright.
func TestSourceNote_PaintsRunsInTheirColours(t *testing.T) {
	green := tcell.NewRGBColor(0x9e, 0xce, 0x6a)
	mauve := tcell.NewRGBColor(0xbb, 0x9a, 0xf7)
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer("a\n=======\nb\n")}}
	tab.DecoSources = []DecorationSource{fakeNoteSource{byLine: map[int][]NoteRun{
		1: {{Text: "▲ yours", FG: green}, {Text: "  ▼ picked", FG: mauve}},
	}}}
	scr := noteScreen(t, tab, 60, 4)

	row := noteRow(scr, 1, 60)
	if !strings.Contains(row, "=======  ▲ yours  ▼ picked") {
		t.Fatalf("row 1 = %q", row)
	}
	col := func(sub string) int { return len([]rune(row[:strings.Index(row, sub)])) }
	for _, c := range []struct {
		at   string
		want tcell.Color
	}{{"▲", green}, {"▼", mauve}} {
		_, _, st, _ := scr.GetContent(col(c.at), 1)
		if fg, _, attr := st.Decompose(); fg != c.want || attr&tcell.AttrItalic != 0 {
			t.Errorf("%s fg=%v italic=%v, want %v upright", c.at, fg, attr&tcell.AttrItalic != 0, c.want)
		}
	}
	if row := noteRow(scr, 0, 60); strings.Contains(row, "▲") {
		t.Errorf("row 0 has a note it was never given: %q", row)
	}
}

// TestSourceNote_Precedence pins the note slot's order: a lens beats a
// source note, and a source note beats both the caret's diagnostic note
// and an inlay hint.
func TestSourceNote_Precedence(t *testing.T) {
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer("<<<<<<< HEAD\n=======\n>>>>>>> x\n")}}
	runs := []NoteRun{{Text: "▲ yours", FG: tcell.ColorWhite}}
	tab.DecoSources = []DecorationSource{
		fakeNoteSource{byLine: map[int][]NoteRun{0: runs, 1: runs}},
		fakeLensSource{byLine: map[int][]Lens{0: threeLenses()}},
	}
	tab.SetLineNotes(map[int]string{1: "inlay"})
	tab.Cursor = Position{Line: 1}
	tab.SetCaretNote(1, "✗ expected statement", tcell.ColorRed)
	scr := noteScreen(t, tab, 90, 4)

	if row := noteRow(scr, 0, 90); !strings.Contains(row, "Accept current") || strings.Contains(row, "▲") {
		t.Errorf("row 0 = %q, want the lens and no source note", row)
	}
	row := noteRow(scr, 1, 90)
	if !strings.Contains(row, "=======  ▲ yours") || strings.Contains(row, "expected") || strings.Contains(row, "inlay") {
		t.Errorf("row 1 = %q, want the source note over the caret and inlay notes", row)
	}
}

// TestSourceNote_CutLikeAnyNote pins the shared placement rule for
// coloured runs: too long for the room → cut with a mark, the last column
// left free; a full line → no note at all.
func TestSourceNote_CutLikeAnyNote(t *testing.T) {
	tab := &Tab{Doc: &Doc{Buffer: NewBuffer("=======\n")}}
	tab.DecoSources = []DecorationSource{fakeNoteSource{byLine: map[int][]NoteRun{
		0: {{Text: strings.Repeat("▲", 100), FG: tcell.ColorWhite}},
	}}}
	scr := noteScreen(t, tab, 40, 2)
	if row := noteRow(scr, 0, 40); !strings.Contains(row, "…") {
		t.Errorf("an over-long source note should be cut with a mark: %q", row)
	}
	if r, _, _, _ := scr.GetContent(39, 0); r != ' ' && r != 0 {
		t.Errorf("the last column must stay free, got %q", r)
	}

	tab = &Tab{Doc: &Doc{Buffer: NewBuffer(strings.Repeat("=", 50) + "\n")}}
	tab.DecoSources = []DecorationSource{fakeNoteSource{byLine: map[int][]NoteRun{
		0: {{Text: "▲ yours", FG: tcell.ColorWhite}},
	}}}
	scr = noteScreen(t, tab, 60, 2)
	if row := noteRow(scr, 0, 60); strings.Contains(row, "▲") {
		t.Errorf("a full line still drew a source note: %q", row)
	}
}
