// =============================================================================
// File: internal/editor/markdownplace_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/rohanthewiz/ced/internal/theme"
)

// rewrite gives a tab other text, as a reload does.
func rewrite(tab *Tab, src string) {
	tab.Buffer = NewBuffer(src)
	tab.textChanged()
}

// topText is the text of the page's top row.
func topText(tab *Tab) string {
	if tab.MDScroll >= len(tab.mdRows) {
		return ""
	}
	return strings.TrimSpace(string(tab.mdRows[tab.MDScroll].Runes))
}

// paragraphs is n paragraphs of their own words, "p3 is here".
func paragraphs(from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "p%d is here\n\n", i)
	}
	return b.String()
}

// scrollToText puts the first row holding want at the top.
func scrollToText(t *testing.T, tab *Tab, want string) {
	t.Helper()
	for i, r := range tab.mdRows {
		if strings.Contains(string(r.Runes), want) {
			tab.MDScrollTo(i)
			return
		}
	}
	t.Fatalf("no row holds %q", want)
}

// TestMDPlaces_TopStaysAcrossAnEdit pins the scroll: whatever happens above the
// pane, the text at its top is still there. A deleted one gives way to what
// stood below it.
func TestMDPlaces_TopStaysAcrossAnEdit(t *testing.T) {
	src := paragraphs(0, 40)
	cases := []struct{ name, now, want string }{
		{"text put in above", "# New\n\n- a\n- b\n\n" + src, "p20 is here"},
		{"text taken out above", paragraphs(12, 40), "p20 is here"},
		{"below", strings.Replace(src, "p30", "a changed p30", 1), "p20 is here"},
		{"in it", strings.Replace(src, "p20 is here", "p20 is over there", 1), "p20 is over there"},
		{"it is gone", strings.Replace(src, "p20 is here\n\n", "", 1), "p21 is here"},
		{"above and below", "x\n\n" + strings.Replace(src, "p35 is here\n\n", "", 1), "p20 is here"},
		{"joined to the one above", strings.Replace(src, "p19 is here\n\np20", "p19 is here\np20", 1), "p19 is here p20 is here"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tab, draw := findPage(t, src, 60, 10)
			scrollToText(t, tab, "p20")
			rewrite(tab, c.now)
			draw()
			if got := topText(tab); got != c.want {
				t.Errorf("top is %q, want %q", got, c.want)
			}
		})
	}
	t.Run("nothing left", func(t *testing.T) {
		tab, draw := findPage(t, src, 60, 10)
		scrollToText(t, tab, "p20")
		rewrite(tab, "")
		draw()
		if tab.MDScroll != 0 {
			t.Errorf("an empty page is scrolled to %d", tab.MDScroll)
		}
	})
}

// TestMDPlaces_StartStaysTheStart pins the exception: a reader who hasn't
// scrolled sees what is put in at the top of the document.
func TestMDPlaces_StartStaysTheStart(t *testing.T) {
	tab, draw := findPage(t, paragraphs(0, 40), 60, 10)
	rewrite(tab, "first words\n\n"+paragraphs(0, 40))
	draw()
	if got := topText(tab); got != "first words" {
		t.Errorf("top is %q", got)
	}
}

// TestMDPlaces_TableCells pins a line that is several texts: the row at the top
// is found again by the cell it starts with, not by a neighbour of it.
func TestMDPlaces_TableCells(t *testing.T) {
	src := paragraphs(0, 10) + "| a | b |\n|---|---|\n| one | two |\n| three | four |\n\n" + paragraphs(10, 40)
	tab, draw := findPage(t, src, 60, 10)
	scrollToText(t, tab, "three")
	before := topText(tab)
	rewrite(tab, "new\n\n"+src)
	draw()
	if got := topText(tab); got != before {
		t.Errorf("top is %q, want %q", got, before)
	}
}

// TestMDPlaces_TopStaysAcrossWidths pins a resize: the same words are at the top
// at every width of a drag, and where it ends where it began, so does the page.
func TestMDPlaces_TopStaysAcrossWidths(t *testing.T) {
	var words []string
	for i := range 600 {
		words = append(words, fmt.Sprintf("w%d", i))
	}
	tab, _ := findPage(t, "# Title\n\n"+strings.Join(words, " "), 80, 10)
	tab.MDScrollTo(20)
	first := strings.Fields(topText(tab))[0]
	for _, w := range []int{70, 55, 41, 30, 33, 47, 62, 79, 78} {
		tab.MarkdownRows(theme.Default(), w)
		if !strings.Contains(topText(tab)+" ", first+" ") {
			t.Errorf("at width %d the top is %q, want it to hold %q", w, topText(tab), first)
		}
	}
	if tab.MDScroll != 20 {
		t.Errorf("back at the first width the page is at row %d, want 20", tab.MDScroll)
	}
	// A scroll in between is a new place, not the old one come back.
	tab.MDScrollBy(5, len(tab.mdRows), 10)
	first = strings.Fields(topText(tab))[0]
	tab.MarkdownRows(theme.Default(), 40)
	if !strings.Contains(topText(tab)+" ", first+" ") {
		t.Errorf("after a scroll the top is %q, want it to hold %q", topText(tab), first)
	}
}

// TestMDPlace_GoesBackAtAnotherWidth pins what a docked list does to Esc: the
// place was taken on a wide page and is returned to on a narrow one, and is
// right when the page is wide again.
func TestMDPlace_GoesBackAtAnotherWidth(t *testing.T) {
	long := strings.Repeat("some words that wrap when it is narrow ", 6)
	var src string
	for i := range 30 {
		src += fmt.Sprintf("s%d %s\n\n", i, long)
	}
	tab, _ := findPage(t, src, 80, 10)
	scrollToText(t, tab, "s9 ")
	want, place := tab.MDScroll, tab.MDPlace()
	tab.MarkdownRows(theme.Default(), 40) // the list opens
	tab.MDScrollTo(0)                     // and shows a hit
	tab.MDReturnTo(place)
	if !strings.HasPrefix(topText(tab), "s9 ") {
		t.Errorf("on the narrow page the top is %q", topText(tab))
	}
	tab.MarkdownRows(theme.Default(), 78)
	if tab.MDScroll != want {
		t.Errorf("back at row %d, want %d", tab.MDScroll, want)
	}
}

// openFold opens the block whose summary holds label.
func openFold(t *testing.T, tab *Tab, label string) {
	t.Helper()
	for _, r := range tab.mdRows {
		if strings.Contains(string(r.Runes), label) && len(r.Links) > 0 {
			tab.ToggleMDFold(r.Links[0].Dest)
			return
		}
	}
	t.Fatalf("no block %q", label)
}

// answer is an exercise's answer, hidden behind a summary like all the others.
func answer(text string) string {
	return "<details>\n<summary>Answer</summary>\n\n" + text + "\n\n</details>\n\n"
}

// TestMDPlaces_OpenedBlocks pins which blocks are still open after an edit. The
// cases that must close are the ones with a neighbour a diff can't tell from the
// block that was opened: showing its answer is the mistake to avoid.
func TestMDPlaces_OpenedBlocks(t *testing.T) {
	one, two, three := answer("the first"), answer("the second"), answer("the third")
	box := func(text string) string { return "??? question \"Answer\"\n    " + text + "\n\n" }
	quoted := "> <details>\n> <summary>Answer</summary>\n>\n> the second\n> </details>\n\n"
	cases := []struct {
		name, src, open, now string
		shown                string // of first, second, third
	}{
		{"text above", one + two + three, "second", "new\n\n" + one + two + three, "second"},
		{"a block above", two + three, "second", one + two + three, "second"},
		{"its answer edited", one + two + three, "second", one + answer("the second, corrected") + three, "second"},
		{"its answer longer", one + two + three, "second", one + answer("the second\n\nand more") + three, "second"},
		{"its answer rewritten as two lines", two, "second", answer("not the same\n\nas the second"), "second"},
		{"it is deleted, the next stays shut", one + two + three, "second", one + three, ""},
		{"the first is deleted", one + two + three, "first", two + three, ""},
		{"another is deleted", one + two + three, "third", one + three, "third"},
		{"the summary changed", one + two, "second", one + strings.Replace(two, "Answer", "Solution", 1), ""},
		{"a box, text above", box("the first") + box("the second"), "second", "new\n\n" + box("the first") + box("the second"), "second"},
		{"a box is deleted", box("the first") + box("the second"), "first", box("the second"), ""},
		{"a box's answer edited", box("the first") + box("the second"), "second", box("the first") + box("the second, corrected"), "second"},
		{"in a quote", quoted, "second", "new\n\n" + quoted, "second"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tab, draw := findPage(t, c.src, 60, 40)
			// Opened by looking in it, as a search does: the summaries are alike.
			search(tab, c.open)
			draw()
			tab.ClearFind()
			if !strings.Contains(docText(tab.mdRows), c.open) {
				t.Fatal("the block didn't open")
			}
			rewrite(tab, c.now)
			draw()
			page := docText(tab.mdRows)
			for _, s := range []string{"first", "second", "third"} {
				if got, want := strings.Contains(page, s), s == c.shown; got != want {
					t.Errorf("%q shown = %v, want %v\n%s", s, got, want, page)
				}
			}
		})
	}
}

// TestMDPlaces_BlockInsideABlock pins the two that open alike, one in the other:
// the one the reader closed is the one that stays closed.
func TestMDPlaces_BlockInsideABlock(t *testing.T) {
	inner := "<details open>\n<summary>S</summary>\n\ninner\n\n</details>\n"
	src := "<details open>\n<summary>S</summary>\n\nouter\n\n" + inner + "\n</details>\n"
	for _, c := range []struct {
		line int // the block closed
		want string
	}{{0, ""}, {5, "outer"}} {
		tab, draw := findPage(t, src, 60, 40)
		tab.toggleMDFold(c.line)
		rewrite(tab, "new\n\n"+src)
		draw()
		page := docText(tab.mdRows)
		if strings.Contains(page, "outer") != (c.want == "outer") || strings.Contains(page, "inner") {
			t.Errorf("with line %d closed:\n%s", c.line, page)
		}
	}
}

// TestMDPlaces_BlocksOutliveALookAtTheSource pins the round trip a reader makes
// to fix a word: out of the preview, an edit, and back.
func TestMDPlaces_BlocksOutliveALookAtTheSource(t *testing.T) {
	tab, draw := findPage(t, "intro\n\n"+answer("the first"), 60, 20)
	openFold(t, tab, "Answer")
	tab.SetMarkdownView(false)
	tab.MoveCursorTo(Position{}, false)
	tab.InsertString("An\nother ")
	tab.SetMarkdownView(true)
	draw()
	if !strings.Contains(docText(tab.mdRows), "the first") {
		t.Error("the block closed while the source was being edited")
	}
	// With nothing opened there is nothing to remember it by.
	openFold(t, tab, "Answer")
	tab.SetMarkdownView(false)
	if tab.mdSeen.texts != nil {
		t.Error("a closed preview holds on to its text")
	}
}

// TestMDPlaces_CurrentHitStays pins find: a hit put in above the current one
// doesn't make its neighbour the current one.
func TestMDPlaces_CurrentHitStays(t *testing.T) {
	src := "a needle\n\nb needle\n\nc needle\n"
	tab, draw := findPage(t, src, 60, 10)
	search(tab, "needle")
	tab.FindNext()
	draw()
	rewrite(tab, "new needle\n\n"+src)
	draw()
	if cur, total := tab.FindCount(); cur != 3 || total != 4 {
		t.Errorf("hit %d of %d, want 3 of 4", cur, total)
	}
	rewrite(tab, "new needle\n\na needle\n\nc needle\n")
	draw()
	if cur, total := tab.FindCount(); cur != 3 || total != 3 {
		t.Errorf("with the hit gone, %d of %d, want the next one, 3 of 3", cur, total)
	}
}

// TestMDPlaces_PageBesideItsSource pins the pair N-182 is after: typing in one
// view leaves the page in the other where it was.
func TestMDPlaces_PageBesideItsSource(t *testing.T) {
	page, draw := findPage(t, paragraphs(0, 10)+answer("the first")+paragraphs(10, 40), 60, 10)
	openFold(t, page, "Answer")
	draw()
	scrollToText(t, page, "p20")
	source := page.NewView()
	source.MoveCursorTo(Position{}, false)
	for _, s := range []string{"# T", "\n", "\n", "words and more", "\n\n"} {
		source.InsertString(s)
		draw()
		if got := topText(page); got != "p20 is here" {
			t.Fatalf("after typing %q the top is %q", s, got)
		}
	}
	if !strings.Contains(docText(page.mdRows), "the first") {
		t.Error("typing beside the page closed its block")
	}
}

// placeSeeds is how many random pages TestMDPlaces_RandomEdits edits. Put 5000
// here after touching markdownplace.go.
const placeSeeds = 100

// TestMDPlaces_RandomEdits checks the scroll on pages of every kind of block
// under edits of whole blocks: when the top block is still in the document, it
// is still where it was. Every block's words are its own, so there is one right
// answer.
//
// It runs in parts, side by side: the long run is then seconds, not a minute.
func TestMDPlaces_RandomEdits(t *testing.T) {
	const parts = 8
	for part := range int64(parts) {
		t.Run(fmt.Sprint(part), func(t *testing.T) {
			t.Parallel()
			for seed := part; seed < placeSeeds; seed += parts {
				randomPageEdits(t, seed)
			}
		})
	}
}

// randomPageEdits is one page of TestMDPlaces_RandomEdits.
func randomPageEdits(t *testing.T, seed int64) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	next := 0
	block := func() string {
		next++
		w := fmt.Sprintf("uq%d", next)
		switch rng.Intn(7) {
		case 0:
			return "## " + w
		case 1:
			return "- " + w + "\n- and " + w
		case 2:
			return "```go\nvar " + w + " = 1\n```"
		case 3:
			return "> " + w + " " + strings.Repeat("said so ", 12)
		case 4:
			return "| " + w + " | b |\n|---|---|\n| c | d |"
		case 5:
			return "!!! note \"" + w + "\"\n    body"
		}
		return w + " " + strings.Repeat("and so on ", rng.Intn(20))
	}
	var blocks []string
	for range 30 {
		blocks = append(blocks, block())
	}
	join := func() string { return strings.Join(blocks, "\n\n") + "\n" }
	tab := mdTab(t, join())
	tab.SetMarkdownView(true)
	tab.mdPendingSync = false // the draw's; there is none here
	width := func() int { return 30 + rng.Intn(60) }
	rows := tab.MarkdownRows(theme.Default(), width())
	tab.MDScrollTo(1 + rng.Intn(len(rows)-1))
	for step := range 8 {
		// The first text may be a row or two down, under a border or a rule.
		at, row := mdFirstAt(tab.mdRows, tab.MDScroll)
		if at.text == 0 {
			break // nothing but the page's last border is left on screen
		}
		down := row - tab.MDScroll
		src := tab.mdSeen.texts.get(int(at.text))
		for range 1 + rng.Intn(3) {
			i := rng.Intn(len(blocks))
			if rng.Intn(2) == 0 && len(blocks) > 5 {
				blocks = append(blocks[:i:i], blocks[i+1:]...)
			} else {
				blocks = append(blocks[:i:i], append([]string{block()}, blocks[i:]...)...)
			}
		}
		scrolled := tab.MDScroll > 0
		rewrite(tab, join())
		tab.MarkdownRows(theme.Default(), width())
		if !strings.Contains(src.s, "uq") || !scrolled {
			continue
		}
		word := src.s[strings.Index(src.s, "uq"):]
		word, _, _ = strings.Cut(word, " ")
		if !strings.Contains(" "+join(), word+" ") && !strings.Contains(join(), word+"\n") {
			continue // deleted
		}
		if tab.MDScroll == 0 {
			continue // too little is left above it to scroll away
		}
		got, _ := mdFirstAt(tab.mdRows, tab.MDScroll+down)
		if g := tab.mdSeen.texts.get(int(got.text)); g.s != src.s {
			t.Fatalf("seed %d step %d: the top was %q, is %q", seed, step, src.s, g.s)
		}
	}
}

// BenchmarkMDPlaces_Type is a key typed beside a long page, whose layout is most
// of the cost. With a block open the page is read once more, to find it.
func BenchmarkMDPlaces_Type(b *testing.B) {
	b.Run("nothing open", func(b *testing.B) { typeBeside(b, false) })
	b.Run("a block open", func(b *testing.B) { typeBeside(b, true) })
}

func typeBeside(b *testing.B, open bool) {
	page := &Tab{Doc: &Doc{Path: "/x/a.md", Buffer: NewBuffer(paragraphs(0, 1500) + answer("the first") + paragraphs(1500, 3000))}}
	page.initUndo()
	page.SetMarkdownView(true)
	page.MarkdownRows(theme.Default(), 80)
	if open {
		page.toggleMDFold(3000)
	}
	page.MarkdownRows(theme.Default(), 80)
	page.MDScrollTo(3000)
	source := page.NewView()
	source.MoveCursorTo(Position{}, false)
	b.ResetTimer()
	for range b.N {
		source.InsertRune('x')
		page.MarkdownRows(theme.Default(), 80)
	}
}

// TestNewView_OfAPage: the source beside a page starts at what is at the top of the
// page, whatever the caret underneath was at, and the page itself is left alone. A
// page that is still to be laid out or scrolled has no top to go by; the caret
// says where that will be.
func TestNewView_OfAPage(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("<!-- draws nothing -->\n\n")
	for i := range 40 {
		fmt.Fprintf(&sb, "para %d\n\n", i) // on line 2*i+2, and on row 2*i
	}
	caret := Position{Line: 60, Col: 3}
	for name, tc := range map[string]struct {
		scroll int
		then   func(page *Tab) // after it was laid out and scrolled
		want   Position
		top    int // the source's own scroll
	}{
		"never scrolled":      {0, nil, Position{}, 0},
		"scrolled to a text":  {20, nil, Position{Line: 22}, 22},
		"to the blank above":  {21, nil, Position{Line: 24}, 24},
		"to the last text":    {78, nil, Position{Line: 80}, 80},
		"not laid out":        {20, func(p *Tab) { p.InvalidateMarkdown() }, caret, 0},
		"edited since":        {20, func(p *Tab) { p.textChanged() }, caret, 0},
		"to go to the caret":  {0, func(p *Tab) { p.mdPendingSync = true }, caret, 0},
		"to go to an address": {0, func(p *Tab) { p.mdPendingTop = 9 }, caret, 0},
	} {
		page := mdTab(t, sb.String())
		page.MoveCursorTo(caret, false)
		page.Anchor = Position{Line: 62}
		page.SetMarkdownView(true)
		if n := len(page.MarkdownRows(theme.Default(), 40)); n < 79 {
			t.Fatalf("setup: the page is %d rows", n)
		}
		page.mdPendingSync = false // the draw's; there is none here
		page.MDScroll = tc.scroll
		if tc.then != nil {
			tc.then(page)
		}
		v := page.NewView()
		if v.Cursor != tc.want || v.ScrollY != tc.top || v.IsMarkdownView() {
			t.Errorf("%s: caret at %v, scrolled to %d; want %v, %d", name, v.Cursor, v.ScrollY, tc.want, tc.top)
		}
		if tc.then == nil && v.Anchor != v.Cursor {
			t.Errorf("%s: something is selected, from %v", name, v.Anchor)
		}
		if page.MDScroll != tc.scroll || page.Cursor != caret || !page.IsMarkdownView() {
			t.Errorf("%s: the page moved", name)
		}
	}
}
