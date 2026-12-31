// =============================================================================
// File: internal/editor/markdownfind_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/theme"
)

// findPage is a previewed tab over src that has been drawn once, on a pane
// w by h.
func findPage(t *testing.T, src string, w, h int) (*Tab, func()) {
	t.Helper()
	tab := mdTab(t, src)
	tab.SetMarkdownView(true)
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scr.Fini)
	scr.SetSize(w, h)
	draw := func() { tab.Render(scr, theme.Default(), 0, 0, w, h) }
	draw()
	return tab, draw
}

// search is the find bar's gesture: set the query, show the first hit.
func search(tab *Tab, query string) {
	tab.SetFindQuery(query)
	tab.FocusCurrentMatch()
}

// currentText is the page text the current hit covers, read back from the
// rows' stamps rather than from the text it was found in.
func currentText(tab *Tab) string {
	f := tab.mdFinder()
	var b strings.Builder
	for _, r := range tab.mdRows {
		for i, at := range r.at {
			if k := f.at(at); k >= 0 && k == f.cur {
				b.WriteRune(r.Runes[i])
			}
		}
	}
	return b.String()
}

// checkStamps verifies that every stamped cell shows the rune its stamp
// names (a tab shows as spaces, and the filler behind a wide rune has that
// rune's stamp) and that furniture is all that has none.
func checkStamps(t *testing.T, x *mdTexts, rows []MDRow) {
	t.Helper()
	for i, r := range rows {
		if len(r.at) != len(r.Runes) {
			t.Fatalf("row %d: %d runes, %d stamps", i, len(r.Runes), len(r.at))
		}
		for j, at := range r.at {
			if at.text == 0 {
				continue
			}
			if r.Runes[j] == cells.Filler && j > 0 && r.at[j-1] == at {
				continue
			}
			rs := []rune(x.get(int(at.text)).s)
			if want := rs[at.off]; r.Runes[j] != want && (want != '\t' || r.Runes[j] != ' ') {
				t.Fatalf("row %d col %d shows %q, its stamp says %q", i, j, r.Runes[j], want)
			}
		}
	}
}

// TestMDFind_SearchesWhatIsDrawn pins the point of the feature: markup is
// not in the way of a match, and what isn't drawn doesn't match.
func TestMDFind_SearchesWhatIsDrawn(t *testing.T) {
	tab, _ := findPage(t, "Run the `ls` command, see [docs](http://lsof.example).\n\n<!-- ls -->\n", 60, 20)
	search(tab, "the ls command")
	if cur, total := tab.FindCount(); cur != 1 || total != 1 {
		t.Errorf("across a code span: %d of %d, want 1 of 1", cur, total)
	}
	search(tab, "ls")
	if _, total := tab.FindCount(); total != 1 {
		t.Errorf("%d hits for ls, want 1: not the URL's, not the comment's", total)
	}
	tab.SetFindQuery("nothing like it")
	if cur, total := tab.FindCount(); cur != 0 || total != 0 {
		t.Errorf("a miss counts %d of %d", cur, total)
	}
}

// TestMDFind_AcrossAWrap finds a phrase that breaks over two rows, in prose
// and in a table cell, where the rows between its halves hold other cells.
func TestMDFind_AcrossAWrap(t *testing.T) {
	src := "one two three four five six seven eight nine ten\n\n" +
		"| a | b |\n|---|---|\n| red green blue white black | up down left right north south |\n"
	tab, draw := findPage(t, src, 26, 30)
	for _, q := range []string{"four five six seven eight nine", "green blue white black", "down left right north"} {
		search(tab, q)
		draw()
		// The space a line breaks at is dropped, so compare without spaces.
		if got := currentText(tab); strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(q, " ", "") {
			t.Errorf("hit for %q covers %q", q, got)
		}
	}
}

// TestMDFind_StepsAndScrolls walks the hits of a long page: each one ends
// up on screen, the walk wraps, and one already in view moves nothing.
func TestMDFind_StepsAndScrolls(t *testing.T) {
	var b strings.Builder
	for i := range 60 {
		b.WriteString("paragraph " + strconv.Itoa(i) + "\n\n")
		if i%20 == 10 {
			b.WriteString("a needle here\n\n")
		}
	}
	tab, draw := findPage(t, b.String(), 60, 12)
	onScreen := func() bool {
		row := tab.MDHitRows(tab.mdRows)[tab.mdFind.cur]
		return row >= tab.MDScroll && row < tab.MDScroll+12
	}
	search(tab, "needle")
	for want := 1; want <= 3; want++ {
		draw()
		if cur, total := tab.FindCount(); cur != want || total != 3 || !onScreen() {
			t.Fatalf("step %d: %d of %d, on screen %v, scroll %d", want, cur, total, onScreen(), tab.MDScroll)
		}
		if line := tab.Buffer.Lines[tab.Cursor.Line]; line != "a needle here" {
			t.Errorf("step %d left the source caret on %q", want, line)
		}
		tab.FindNext()
	}
	draw()
	if cur, _ := tab.FindCount(); cur != 1 || !onScreen() {
		t.Errorf("past the last hit: %d, want the first again", cur)
	}
	at := tab.MDScroll
	tab.FocusCurrentMatch()
	draw()
	if tab.MDScroll != at {
		t.Errorf("a hit in view scrolled the page %d → %d", at, tab.MDScroll)
	}
	tab.FindPrev()
	draw()
	if cur, _ := tab.FindCount(); cur != 3 || !onScreen() {
		t.Errorf("back from the first hit: %d, want the last", cur)
	}
}

// TestMDFind_StartsWhereTheReaderIs pins the starting point: the top of the
// pane, and then the hit the last keystroke landed on.
func TestMDFind_StartsWhereTheReaderIs(t *testing.T) {
	src := strings.Repeat("alpha beta\n\n", 40)
	tab, draw := findPage(t, src, 60, 10)
	tab.MDScroll = 21 // a blank row; the paragraph under it is the 12th
	draw()
	for _, q := range []string{"a", "al", "alp"} {
		search(tab, q)
		draw()
		if got := tab.mdFind.hits[tab.mdFind.cur].at; got != (mdAt{12, 0}) {
			t.Fatalf("%q starts at %+v, want the start of text 12", q, got)
		}
	}
	tab.MDFindFrom(tab.mdRows, 40, 3)
	search(tab, "alph")
	if got := tab.mdFind.hits[tab.mdFind.cur].at.text; got != 22 {
		t.Errorf("from row 40, column 3 the search starts in text %d, want 22", got)
	}
}

// TestMDFind_OpensAClosedBlock pins that text in a closed block is found,
// and shown by opening the blocks around it, and only those.
func TestMDFind_OpensAClosedBlock(t *testing.T) {
	src := "<details>\n<summary>One</summary>\n\nbody\n\n<details>\n<summary>Two</summary>\n\nthe needle\n\n</details>\n</details>\n\n" +
		"<details>\n<summary>Three</summary>\n\nother\n\n</details>\n"
	tab, draw := findPage(t, src, 60, 30)
	search(tab, "needle")
	if rows := tab.MDHitRows(tab.mdRows); len(rows) != 1 {
		t.Fatalf("%d hits in a closed block, want 1", len(rows))
	}
	draw()
	page := docText(tab.mdRows)
	if !strings.Contains(page, "the needle") || strings.Contains(page, "other") {
		t.Errorf("after stepping to the hit:\n%s", page)
	}
	if got := currentText(tab); got != "needle" {
		t.Errorf("the hit covers %q", got)
	}
	if cur, total := tab.FindCount(); cur != 1 || total != 1 {
		t.Errorf("opening the blocks changed the count: %d of %d", cur, total)
	}
}

// TestMDFind_Paints pins the two colours, a tab in code included.
func TestMDFind_Paints(t *testing.T) {
	th := theme.Default()
	tab := mdTab(t, "needle\n\n```\nx\tneedle\n```\n")
	tab.SetMarkdownView(true)
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	scr.SetSize(40, 10)
	search(tab, "needle")
	tab.Render(scr, th, 0, 0, 40, 10)
	counts := map[tcell.Color]int{}
	for y := range 10 {
		for x := range 40 {
			_, _, st, _ := scr.GetContent(x, y)
			_, bg, _ := st.Decompose()
			counts[bg]++
		}
	}
	if counts[th.FindCurrent] != 6 || counts[th.FindMatch] != 6 {
		t.Errorf("painted %d current and %d other cells, want 6 and 6", counts[th.FindCurrent], counts[th.FindMatch])
	}
	tab.ClearFind()
	tab.SetFindQuery("x\tn")
	tab.Render(scr, th, 0, 0, 40, 10)
	if got := currentText(tab); got != "x"+strings.Repeat(" ", 3)+"n" {
		t.Errorf("a match over a tab covers %q", got)
	}
}

// TestMDFind_FollowsTheSource pins MarkJump on a preview: the page goes to
// the caret's line, and to the hit that is the source match under it.
func TestMDFind_FollowsTheSource(t *testing.T) {
	src := strings.Repeat("filler\n\n", 40) + "see needle [needle](needle.md)\nand a needle\n" + strings.Repeat("\nfiller\n", 40)
	tab, draw := findPage(t, src, 60, 10)
	tab.MoveCursorTo(Position{Line: 60}, false)
	tab.MarkJump()
	draw()
	if row := MDRowForLine(tab.mdRows, 60); row < tab.MDScroll || row >= tab.MDScroll+10 {
		t.Errorf("a jump to line 60 left the page at row %d, its row is %d", tab.MDScroll, row)
	}
	// Four source matches, one of them in the URL: three on the page.
	tab.SetFindQuery("needle")
	for i, want := range []int{0, 1, 2, 2} {
		tab.FindIndex = i
		tab.MoveCursorTo(MatchPosition(tab.FindMatches[i]), false)
		tab.MarkJump()
		draw()
		if tab.mdFind.cur != want {
			t.Errorf("source match %d shows page hit %d, want %d", i, tab.mdFind.cur, want)
		}
		if tab.Cursor != MatchPosition(tab.FindMatches[i]) {
			t.Errorf("source match %d: the caret was moved off it", i)
		}
	}
}

// TestMDFind_RevealAboveABox pins the live prompt's case: a hit goes above
// the rows the box covers, at the very end of the page too.
func TestMDFind_RevealAboveABox(t *testing.T) {
	tab, draw := findPage(t, strings.Repeat("filler\n\n", 40)+"needle", 60, 20)
	search(tab, "needle")
	tab.MDRevealAbove(8)
	draw()
	if row := tab.MDHitRows(tab.mdRows)[0]; row < tab.MDScroll || row >= tab.MDScroll+12 {
		t.Errorf("the hit is on row %d of the pane, under the box", row-tab.MDScroll)
	}
}

// TestMDPlace_GoesBack pins what Esc relies on: a place knows whether a
// search moved the page, and restores the scroll and the blocks.
func TestMDPlace_GoesBack(t *testing.T) {
	src := "<details>\n<summary>S</summary>\n\nneedle\n\n</details>\n\n" + strings.Repeat("filler\n\n", 40)
	tab, draw := findPage(t, src, 60, 10)
	tab.MDScroll = 30
	place := tab.MDPlace()
	tab.MDScrollBy(3, len(tab.mdRows), 10)
	if tab.MDJumpedFrom(place) {
		t.Error("wheeling counts as a jump")
	}
	search(tab, "needle")
	draw()
	if !tab.MDJumpedFrom(place) || tab.MDScroll != 0 || !strings.Contains(docText(tab.mdRows), "needle") {
		t.Fatalf("the search did not show its hit (scroll %d)", tab.MDScroll)
	}
	tab.ClearFind()
	tab.MDReturnTo(place)
	draw()
	if tab.MDScroll != 30 || strings.Contains(docText(tab.mdRows), "needle") {
		t.Errorf("back at row %d, want 30 with the block closed", tab.MDScroll)
	}
	tab.MDReturnTo(MDPlace{})
	if tab.MDScroll != 30 {
		t.Error("the zero place moved the page")
	}
}

// TestSearchMarkdown_NamesHitsForATab pins the search of an unopened page
// against the tab that then opens it: the same hit, by line and number,
// closed blocks, quotes, tables and code included.
func TestSearchMarkdown_NamesHitsForATab(t *testing.T) {
	src := "# needle\n\n> quoted needle and needle\n\n| needle | b |\n|---|---|\n| c | needle needle |\n\n" +
		"<details>\n<summary>S</summary>\n\n```go\n// needle\n```\n\n</details>\n"
	m, err := NewMatcher("needle", FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	found := SearchMarkdown(strings.Split(src, "\n"), m)
	var got []string
	for _, h := range found {
		got = append(got, strconv.Itoa(h.Src)+"/"+strconv.Itoa(h.Nth))
		if rs := []rune(h.Text); string(rs[h.Col:h.Col+h.Width]) != "needle" {
			t.Errorf("hit %+v does not cover its match", h)
		}
	}
	want := []string{"0/0", "2/0", "2/1", "4/0", "6/0", "6/1", "12/0"}
	if !slices.Equal(got, want) {
		t.Fatalf("hits %v, want %v", got, want)
	}
	tab, draw := findPage(t, src, 40, 12)
	tab.SetFindQuery("needle")
	for i, h := range found {
		tab.MDFocusFound(h.Src, h.Nth)
		draw()
		if tab.mdFind.cur != i {
			t.Errorf("hit %d (%+v) landed on %d", i, h, tab.mdFind.cur)
		}
	}
	// A page that no longer has the hit still goes to its line.
	tab.SetFindQuery("absent")
	tab.MDFocusFound(6, 0)
	if draw(); tab.Cursor.Line != 6 {
		t.Errorf("a hit that is gone left the caret on line %d", tab.Cursor.Line)
	}
}

// TestMDTexts_DontDependOnTheLayout pins what the hit numbers rest on: the
// same texts at any width, with every block open or closed.
func TestMDTexts_DontDependOnTheLayout(t *testing.T) {
	src := "---\ntitle: x\n---\n# H\n\n> q\n> - l\n\n1. [a][r] item\n   more\n\n| a | b |\n|---|---|\n| `c` | d e f g h i j k l |\n\n" +
		"<details>\n<summary>S <b>x</b></summary>\n\n---\n\ttext\n\n> quote\n</details>\n\n!!! tip \"T\"\n    - x\n\n??? note\n    ---\n    a: b\n    ---\n\n    ???+ bug \"B\"\n        y\n\n[r]: http://x\n"
	texts := layoutTexts(t, src)
	for i, got := range texts {
		if !slices.Equal(got, texts[0]) {
			t.Errorf("layout %d files\n%q, want\n%q", i, got, texts[0])
		}
	}
}

// layoutTexts renders src narrow with its blocks closed, narrow with them
// toggled, then wide in the same two states. It checks the stamps of each
// layout and returns the texts it filed.
func layoutTexts(t *testing.T, src string) (texts [4][]string) {
	t.Helper()
	lines := strings.Split(src, "\n")
	all := map[int]bool{}
	for i := range lines {
		all[i] = true
	}
	for i, toggled := range []map[int]bool{nil, all, nil, all} {
		r := newMDRenderer(lines, 24+30*(i/2), theme.Default(), toggled)
		r.plain = true
		rows := r.render()
		checkStamps(t, r.texts, rows)
		for _, tx := range r.texts.list {
			texts[i] = append(texts[i], strconv.Itoa(tx.src)+" "+tx.s)
		}
	}
	return texts
}

// FuzzMDTexts holds arbitrary documents to what the highlights rest on: a
// stamp names the rune it is on, and the width changes no text. Open and
// closed blocks are not compared: a broken <details> inside another ends
// the outer one sooner when it is open. That costs nothing, as the page is
// searched again once a block opens.
func FuzzMDTexts(f *testing.F) {
	f.Add("<details>\n<summary>a</summary>\n\n> q\n</details>\n- b\n  </details>")
	f.Add("<details>\n    code\n    </details>\n| a | b |\n|--|--|\n| c\td |")
	f.Add("<details open><summary>a</summary>\n<details>\n---\nx: y\n---\n</details>\n</details>")
	f.Add("???+ tip \"t\"\n    ---\n    a: b\n    ---\n\n    ??? note\n        x\n    > y\n!!! z\n  w")
	f.Add("> [!note]\n> ---\n> a: b\n> ---\n> > [!TIP]\n> <details>\n> x\n\n> [!CAUTION]\nlazy")
	f.Add("<details>\n!!! note\n    <details>\n    a\n    </details>\n    b\n    </details>\n")
	f.Add("> ```mermaid\n> graph LR\n> a[\"b &lt; c<br>d\"] -- e --> f\n> ```")
	f.Add("```mermaid\nsequenceDiagram\n\ta->>b: c\\nd\n\tb->>b: e\n```")
	f.Add("| <img src=a.png alt='b&#9;c d'> |\n|--|\n| [<img src=e>](f) |\n\n- <IMG\n  SRC=g ALT=h>")
	f.Add("<p align=center>\n    a\n</p>\n> <center>\n>     b</center>\n??? note\n    <div id=c align=left>\n        d</div>\n    e")
	f.Add("<h1>a  \n<br>b\n</h1>\n> <h2 id=c><b>d\\\n</b> <picture><source srcset=e><img src=f></picture></h2>\n<hr>")
	f.Add("<details>\n<summary><i>a</i><br></summary>\n<h3>b\n</details>\n</h3>\n| <code>c<br><br>d</code> |\n|--|\n- <br>  \n  e")
	f.Add("| &nbsp;&nbsp;a&nbsp;b&nbsp; | &emsp; |\n|--|--|\n| 日&nbsp;本&zwj;c | [d&nbsp;e](f) |\n\n&nbsp;\n\n- &lt;b&gt;&#10;<br>&nbsp;")
	f.Fuzz(func(t *testing.T, src string) {
		texts := layoutTexts(t, src)
		if !slices.Equal(texts[0], texts[2]) || !slices.Equal(texts[1], texts[3]) {
			t.Errorf("the width changed the texts:\n%q\n%q", texts[:2], texts[2:])
		}
	})
}
