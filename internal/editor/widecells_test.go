// =============================================================================
// File: internal/editor/widecells_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/theme"
)

// wideTab is an unsaved text tab holding lines, drawn once at w by h.
func wideTab(t *testing.T, w, h int, lines ...string) (*Tab, tcell.SimulationScreen) {
	t.Helper()
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scr.Fini)
	scr.SetSize(w, h)
	tab := &Tab{Doc: &Doc{Path: "x.txt", Buffer: NewBuffer(strings.Join(lines, "\n"))}}
	tab.Render(scr, theme.Default(), 0, 0, w, h)
	return tab, scr
}

// shown reads row y of the screen the way a terminal shows it: a character
// two cells wide covers the cell after it, whatever is in there.
func shown(scr tcell.Screen, y int) string {
	w, _ := scr.Size()
	var b strings.Builder
	for x := 0; x < w; {
		s, _, n := scr.Get(x, y)
		b.WriteString(s)
		x += max(n, 1)
	}
	return strings.TrimRight(b.String(), " ")
}

// TestRender_WideCharactersAllShow is N-174: "日本語 text" was drawn as
// "日語text", each wide character hiding the one after it.
func TestRender_WideCharactersAllShow(t *testing.T) {
	for _, line := range []string{"日本語 text", "a日b本c", "한글 ok", "✅ done ✅", "\t日\t本"} {
		for _, wrap := range []bool{false, true} {
			tab, scr := wideTab(t, 60, 4, line)
			tab.SetSoftWrap(wrap)
			tab.Render(scr, theme.Default(), 0, 0, 60, 4)
			got := shown(scr, 0)
			want := strings.ReplaceAll(line, "\t", "")
			for _, r := range want {
				if !strings.ContainsRune(got, r) {
					t.Errorf("wrap=%v: %q is missing %q: %q", wrap, line, r, got)
				}
			}
			if !strings.Contains(line, "\t") && !strings.HasSuffix(got, line) {
				t.Errorf("wrap=%v: drawn %q, want %q at the end", wrap, got, line)
			}
		}
	}
}

// TestMaxScrollX_WideCharacters pins that a line scrolled as far as it goes
// shows its last character, whichever column the edge falls on.
func TestMaxScrollX_WideCharacters(t *testing.T) {
	for w := 20; w < 26; w++ {
		tab, scr := wideTab(t, w, 3, strings.Repeat("日", 40)+"終")
		tab.ScrollX = tab.MaxScrollX()
		tab.Render(scr, theme.Default(), 0, 0, w, 3)
		if got := shown(scr, 0); !strings.HasSuffix(got, "日終") {
			t.Errorf("%d wide, scrolled to %d: %q", w, tab.ScrollX, got)
		}
	}
}

// TestWide_CaretAndClickAgree walks the caret through a line of narrow and
// wide characters: a click on either cell of a character puts the caret on
// it, and the caret is drawn on its first cell.
func TestWide_CaretAndClickAgree(t *testing.T) {
	const line = "a日b本語"
	for _, wrap := range []bool{false, true} {
		tab, scr := wideTab(t, 60, 4, line)
		tab.SetSoftWrap(wrap)
		tab.Render(scr, theme.Default(), 0, 0, 60, 4)
		left := tab.gutterCols() + 1
		x := left
		for col, r := range []rune(line) {
			tab.Cursor = Position{Col: col}
			dx, _, ok := tab.CursorScreenCell(60, 4)
			if !ok || dx != x {
				t.Errorf("wrap=%v: caret on %q at %d, want %d", wrap, r, dx, x)
			}
			for k := 0; k < cells.RuneWidth(r); k++ {
				if p, ok := tab.HitTest(x+k, 0, 60, 4); !ok || p.Col != col {
					t.Errorf("wrap=%v: a click on cell %d of %q goes to %d, want %d", wrap, k, r, p.Col, col)
				}
			}
			x += cells.RuneWidth(r)
		}
	}
}

// TestWide_LongLineStaysInItsPane pins the right edge, scrolled and not: a
// wide character with room for only half of it is not drawn over what is
// beside the pane, and the arrow that says there is more is not hidden.
func TestWide_LongLineStaysInItsPane(t *testing.T) {
	line := strings.Repeat("日本語", 40)
	for w := 30; w < 34; w++ { // both parities
		tab, scr := wideTab(t, 50, 2, line)
		for y := 0; y < 2; y++ {
			scr.SetContent(w, y, '│', nil, tcell.StyleDefault)
		}
		for _, x := range []int{0, 1, 7} {
			tab.ScrollX = x
			tab.cursorMoved = false
			tab.Render(scr, theme.Default(), 0, 0, w, 2)
			if s, _, _ := scr.Get(w, 0); s != "│" {
				t.Fatalf("w=%d: the neighbour's cell holds %q", w, s)
			}
			if s, _, n := scr.Get(w-2, 0); n > 1 && x == 0 {
				// The app's widecells pass blanks it; here it only must
				// not reach further than the arrow's own cell.
				if next, _, _ := scr.Get(w-1, 0); next != "›" {
					t.Errorf("w=%d: %q before %q", w, s, next)
				}
			}
			if s, _, n := scr.Get(w-1, 0); n != 1 {
				t.Errorf("w=%d scroll=%d: %q in the last cell takes %d", w, x, s, n)
			}
		}
	}
}

// TestScrollXToShow covers the horizontal scroll in cells. Plain text must
// get the answer the rune arithmetic always gave.
func TestScrollXToShow(t *testing.T) {
	plain := strings.Repeat("x", 100)
	wide := strings.Repeat("日", 100)
	for _, c := range []struct {
		name               string
		line               string
		scroll, col, viewW int
		want               int
	}{
		{"in view", plain, 0, 10, 20, 0},
		{"last cell", plain, 0, 19, 20, 0},
		{"one past", plain, 0, 20, 20, 1},
		{"far right", plain, 0, 100, 20, 81},
		{"back left", plain, 50, 10, 20, 10},
		{"no scroll needed", plain, 50, 60, 20, 50},
		{"wide in view", wide, 0, 9, 20, 0},
		{"wide one past", wide, 0, 10, 20, 1},
		{"wide end of line", wide, 0, 100, 20, 91},
		{"wide odd view", wide, 0, 10, 21, 1},
		{"tabs", "\t\t\t\tx", 0, 4, 10, 2},
		{"empty line", "", 7, 0, 20, 0},
	} {
		if got := scrollXToShow(c.line, c.scroll, c.col, c.viewW); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// TestWide_CaretStaysOnScreen types along a Japanese line longer than the
// pane: the caret was scrolled by characters, so it left the pane halfway.
func TestWide_CaretStaysOnScreen(t *testing.T) {
	line := strings.Repeat("日本語a", 30)
	tab, scr := wideTab(t, 40, 3, line)
	for col := 0; col <= len([]rune(line)); col++ {
		tab.MoveCursorTo(Position{Col: col}, false)
		tab.Render(scr, theme.Default(), 0, 0, 40, 3)
		if _, _, ok := tab.CursorScreenCell(40, 3); !ok {
			t.Fatalf("the caret at %d is off screen (scroll %d)", col, tab.ScrollX)
		}
	}
}

// TestWide_SoftWrapFillsTheRow pins that rows are cut by cells and that no
// character is lost or cut in half at a break.
func TestWide_SoftWrapFillsTheRow(t *testing.T) {
	runes := []rune(strings.Repeat("日本語a", 12))
	for _, width := range []int{2, 7, 10, 11} {
		starts := wrapStarts(runes, width)
		for i := range starts {
			row := string(runes[starts[i]:wrapRowEnd(starts, i, len(runes))])
			if w := cells.Width(row); w > width || w < width-1 && i < len(starts)-1 && width > 2 {
				t.Errorf("width %d: row %d takes %d cells", width, i, w)
			}
		}
	}
}

// TestLineNote_WideText pins notes by width: complete when they fit, cut
// before the pane's last cell when they don't.
func TestLineNote_WideText(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	scr.SetSize(40, 1)
	for _, w := range []int{40, 20, 21} {
		scr.Clear()
		paintNoteText(scr, "未定義: 名前が違います", tcell.StyleDefault, 0, 0, w, 0)
		got := shown(scr, 0)
		if w == 40 && got != "  未定義: 名前が違います" {
			t.Errorf("w=%d: %q", w, got)
		}
		if w < 40 && (!strings.HasSuffix(got, "…") || cells.Width(got) > w-1) {
			t.Errorf("w=%d: %q takes %d", w, got, cells.Width(got))
		}
	}
}

// mdPage renders lines as the page a preview shows at width.
func mdPage(width int, lines ...string) []MDRow {
	return RenderMarkdown(lines, width, theme.Default())
}

// checkRows fails when a row is wider than the page, or parts a wide
// character from its filler.
func checkRows(t *testing.T, rows []MDRow, width int) {
	t.Helper()
	for i, row := range rows {
		if len(row.Runes) > width {
			t.Errorf("row %d is %d cells, the page %d: %q", i, len(row.Runes), width, row)
		}
		if row.Runes == nil {
			continue
		}
		if got := cells.Pad(row.String()); got != string(row.Runes) {
			t.Errorf("row %d: a character and its cells don't match: %q", i, row)
		}
	}
}

// TestPreview_WideParagraphs wraps mixed text at every width a page can
// have: nothing is lost, nothing sticks out.
func TestPreview_WideParagraphs(t *testing.T) {
	const text = "ced は端末の editor です。日本語の文章も正しく折り返します ✅ と言いました"
	for width := mdMinContent; width < 60; width++ {
		rows := mdPage(width, text, "", "> "+text, "", "- "+text, "", "```", text, "```")
		checkRows(t, rows, width)
		var all strings.Builder
		for _, r := range rows {
			all.WriteString(r.String())
		}
		joined := strings.NewReplacer(" ", "", "▎", "", "•", "").Replace(all.String())
		if n := strings.Count(joined, strings.ReplaceAll(text, " ", "")); n != 4 {
			t.Errorf("width %d: the text is there %d times, want 4", width, n)
		}
	}
}

// TestPreview_WideTableLinesUp pins a table's borders under each other,
// which is what a wide character in a cell used to break.
func TestPreview_WideTableLinesUp(t *testing.T) {
	src := []string{"| 言語 | note |", "|---|--:|", "| 日本語 | wide ✅ |", "| Go | 速い |"}
	for width := mdMinContent; width < 50; width++ {
		rows := mdPage(width, src...)
		checkRows(t, rows, width)
		var bars []int
		for i, row := range rows {
			var at []int
			for x, r := range row.Runes {
				if strings.ContainsRune("│├┼┤", r) {
					at = append(at, x)
				}
			}
			if i == 0 {
				bars = at
			}
			if len(at) != 3 || at[0] != bars[0] || at[1] != bars[1] || at[2] != bars[2] {
				t.Errorf("width %d, row %d: bars at %v, want %v: %q", width, i, at, bars, row)
			}
		}
	}
}

// TestPreview_WideFindAndLinks pins the stamps of a wide character's second
// cell: a hit covers both, and a link is one run.
func TestPreview_WideFindAndLinks(t *testing.T) {
	tab := mdTab(t, "見る [日本語](a.md) の本")
	rows := tab.MarkdownRows(theme.Default(), 60)
	if len(rows) != 1 || len(rows[0].Links) != 1 {
		t.Fatalf("rows = %v", rows)
	}
	if l := rows[0].Links[0]; l.Start != 5 || l.End != 11 {
		t.Errorf("the link covers cells %d to %d, want 5 to 11", l.Start, l.End)
	}
	tab.SetFindQuery("本")
	f := tab.mdFinder()
	var hit []int
	for x := range rows[0].Runes {
		if f.at(rows[0].at[x]) >= 0 {
			hit = append(hit, x)
		}
	}
	if want := []int{7, 8, 14, 15}; !slicesEqual(hit, want) {
		t.Errorf("hits cover cells %v, want %v", hit, want)
	}
}

// slicesEqual compares two int slices.
func slicesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestSplitCells pins the cut, and that a column one cell wide ends.
func TestSplitCells(t *testing.T) {
	cs := styleCells("a日本", tcell.StyleDefault)
	row, rest := splitCells(cs, 2)
	if len(row) != 1 || len(rest) != 4 {
		t.Errorf("cut at 2: %d and %d cells, want 1 and 4", len(row), len(rest))
	}
	if row, rest = splitCells(cs, 3); len(row) != 3 || len(rest) != 2 {
		t.Errorf("cut at 3: %d and %d cells, want 3 and 2", len(row), len(rest))
	}
	if got := hardWrap(cs, 1); len(got) != 3 || got[1][0].r != '…' {
		t.Errorf("one cell a row: %v", got)
	}
}

// TestPreview_WideDiagram pins a box around wide text: its borders meet.
func TestPreview_WideDiagram(t *testing.T) {
	rows := mdPage(60, "```mermaid", "flowchart TD", "A[日本語の箱] --> B[次 ✅ 箱]", "```")
	checkRows(t, rows, 60)
	page := ""
	for _, r := range rows {
		page += r.String() + "\n"
	}
	for _, want := range []string{"│ 日本語の箱 │", "│ 次 ✅ 箱 │"} {
		if !strings.Contains(page, want) {
			t.Fatalf("%q is not in the picture:\n%s", want, page)
		}
	}
}
