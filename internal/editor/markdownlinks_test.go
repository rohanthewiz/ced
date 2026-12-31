// =============================================================================
// File: internal/editor/markdownlinks_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-22
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"strings"
	"testing"

	"github.com/rohanthewiz/ced/internal/theme"
)

// linksOf lists every link run in rows as "text→dest".
func linksOf(rows []MDRow) []string {
	var out []string
	for _, r := range rows {
		for _, l := range r.Links {
			out = append(out, string(r.Runes[l.Start:l.End])+"→"+l.Dest)
		}
	}
	return out
}

// TestRenderMarkdown_LinksCarryTheirDestination pins that a destination
// survives every block that lays text out its own way.
func TestRenderMarkdown_LinksCarryTheirDestination(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"paragraph":   {"see [the guide](docs/g.md) now", "the guide→docs/g.md"},
		"list item":   {"1. [The script](01-s.md)", "The script→01-s.md"},
		"heading":     {"## [Title](t.md)", "Title→t.md"},
		"quote":       {"> a [q](q.md) b", "q→q.md"},
		"table":       {"| a | b |\n|---|:-:|\n| x | [cell](c.md) |", "cell→c.md"},
		"styled":      {"[**bold** `code`](s.md)", "bold code→s.md"},
		"in emphasis": {"**[b](b.md)**", "b→b.md"},
		"image":       {"see ![the plan](img/plan.png)", "▣ the plan→img/plan.png"},
		"image label": {"[![badge](b.svg)](https://ci.dev)", "▣ badge→https://ci.dev"},
		"autolink":    {"<https://a.dev/x>", "https://a.dev/x→https://a.dev/x"},
		"bare url":    {"go to https://a.dev/x.", "https://a.dev/x→https://a.dev/x"},
		"outer wins":  {"[https://a.dev](https://b.dev)", "https://a.dev→https://b.dev"},
	}
	for name, c := range cases {
		if got := strings.Join(linksOf(renderRows(c.src, 60)), "|"); got != c.want {
			t.Errorf("%s: links = %q, want %q", name, got, c.want)
		}
	}
}

// TestRenderMarkdown_NoLinkWhereNoneIsWritten pins the quiet cases: code
// is not scanned for links, and an empty destination goes nowhere.
func TestRenderMarkdown_NoLinkWhereNoneIsWritten(t *testing.T) {
	for _, src := range []string{"plain", "`[a](b.md)`", "```\n[a](b.md)\n```", "[a]()", "[a][ref]"} {
		if got := linksOf(renderRows(src, 60)); len(got) != 0 {
			t.Errorf("%q produced links %v", src, got)
		}
	}
}

// TestRenderMarkdown_WrappedLinkIsClickableOnEveryRow pins that a link
// broken over rows keeps its destination on each, spaces included.
func TestRenderMarkdown_WrappedLinkIsClickableOnEveryRow(t *testing.T) {
	rows := renderRows("[one two three four five six](x.md)", 20)
	if len(rows) < 2 {
		t.Fatalf("the link did not wrap: %d rows", len(rows))
	}
	for i, r := range rows {
		if len(r.Links) != 1 || r.Links[0].Start != 0 || r.Links[0].End != len(r.Runes) {
			t.Errorf("row %d %q links = %+v, want one covering the row", i, string(r.Runes), r.Links)
		}
	}
}

// TestLinkAt_Edges pins the half-open column range.
func TestLinkAt_Edges(t *testing.T) {
	row := renderRows("a [bc](x.md) d", 40)[0]
	for col, want := range map[int]bool{-1: false, 1: false, 2: true, 3: true, 4: false, 99: false} {
		if _, ok := row.LinkAt(col); ok != want {
			t.Errorf("LinkAt(%d) = %v, want %v", col, ok, want)
		}
	}
}

// TestMDLinkDest pins how the text between the parentheses is unwrapped.
func TestMDLinkDest(t *testing.T) {
	cases := map[string]string{
		"a.md":                  "a.md",
		` a.md "The title" `:    "a.md",
		"a.md 'title'":          "a.md",
		"<my notes.md>":         "my notes.md",
		`<my notes.md> "title"`: "my notes.md",
		"my notes.md":           "my notes.md",
		`a\_b.md`:               "a_b.md",
		"":                      "",
		"  ":                    "",
	}
	for raw, want := range cases {
		if got := mdLinkDest(raw); got != want {
			t.Errorf("mdLinkDest(%q) = %q, want %q", raw, got, want)
		}
	}
}

// TestMDSlug pins GitHub's spelling, uncollapsed hyphens included.
func TestMDSlug(t *testing.T) {
	cases := map[string]string{
		"Who this is for":           "who-this-is-for",
		"Which language is this?":   "which-language-is-this",
		"A & B":                     "a--b",
		"The ≡ menu, row by row":    "the--menu-row-by-row",
		"snake_case and kebab-case": "snake_case-and-kebab-case",
		"Über uns":                  "über-uns",
	}
	for text, want := range cases {
		if got := mdSlug(text); got != want {
			t.Errorf("mdSlug(%q) = %q, want %q", text, got, want)
		}
	}
}

// TestMDRowForAnchor_FindsHeadings pins the anchor table: markup is not
// part of a slug, repeats are numbered across a quote, setext headings
// count, and a "# " inside a fence does not.
func TestMDRowForAnchor_FindsHeadings(t *testing.T) {
	rows := renderRows("# The `ls` command\n\n```\n# fenced\n```\n\n"+
		"> ## Setup\n\n## Setup\n\nPlain title\n---\n", 60)
	for frag, want := range map[string]string{
		"the-ls-command": "The ls command",
		"The-LS-Command": "The ls command",
		"setup":          "▎ Setup",
		"setup-1":        "Setup",
		"plain-title":    "Plain title",
	} {
		row, ok := MDRowForAnchor(rows, frag)
		if !ok || string(rows[row].Runes) != want {
			t.Errorf("anchor %q → row %d ok=%v, want the row %q", frag, row, ok, want)
		}
	}
	for _, frag := range []string{"", "fenced", "nope"} {
		if _, ok := MDRowForAnchor(rows, frag); ok {
			t.Errorf("anchor %q resolved", frag)
		}
	}
}

// TestMDRowForAnchor_FindsHTMLAnchors pins where each place an anchor can
// be written puts it: on its own block's first row, or on the next row
// drawn when it stands alone.
func TestMDRowForAnchor_FindsHTMLAnchors(t *testing.T) {
	for name, c := range map[string]struct{ src, frag, want string }{
		"above a heading":  {"p\n\n<a name=\"x\"></a>\n## Setup", "x", "Setup"},
		"blank between":    {"p\n\n<a name='x'/>\n\ntext", "X", "text"},
		"in the heading":   {"p\n\n## <a id=x></a>Setup", "x", "Setup"},
		"its slug is kept": {"p\n\n## <a id=x></a>Setup", "setup", "Setup"},
		"round the text":   {"p\n\n### <a name=\"x\">Setup</a>", "x", "Setup"},
		"two at once":      {"p\n\n<a name=x></a><a name=y></a>text", "y", "text"},
		"in a list":        {"p\n\n- a\n- <a name=x></a>b", "x", "• b"},
		"in a table":       {"| a |\n|---|\n| <a name=x></a>b |", "x", "│ b │"},
		"in a quote":       {"p\n\n> q\n>\n> <a name=x></a>b", "x", "▎ b"},
		"above a quote":    {"p\n\n<a name=x></a>\n\n> q", "x", "▎ q"},
		"ends a quote":     {"> q\n>\n> <a name=x></a>\n\ntext", "x", "text"},
		"above code":       {"p\n\n<a name=x></a>\n\n    code", "x", "code"},
		"at the end":       {"p\n\nlast\n\n<a name=\"x\"></a>", "x", "last"},
		"a heading's tag":  {"p\n\n<h2 id=\"x\">T</h2>", "x", "T"},
		"another element":  {"p\n\n<u id=\"x\">T</u>", "x", "<u id=\"x\">T</u>"},
		"a heading first":  {"# X\n\n<a name=x></a>text", "x", "X"},
		"spaced name":      {"p\n\n<a name=\"x y\"></a>text", "x y", "text"},
	} {
		rows := renderRows(c.src, 60)
		row, ok := MDRowForAnchor(rows, c.frag)
		if !ok || strings.TrimSpace(string(rows[row].Runes)) != c.want {
			t.Errorf("%s: #%s → row %d ok=%v of %q, want the row %q", name, c.frag, row, ok, docText(rows), c.want)
		}
	}
	for _, src := range []string{"`<a name=\"x\">`", "```\n<a name=\"x\">\n```", "<p name=\"x\">",
		"<a title=' id=\"x\"'>", "<a data-id=\"x\">", "a <a name=\"x\""} {
		if _, ok := MDRowForAnchor(renderRows(src, 60), "x"); ok {
			t.Errorf("%q defined #x", src)
		}
	}
}

// TestRenderMarkdown_AnchorTagsAreNotDrawn pins what disappears (a tag
// that is only an anchor, and its own closing tag) and what still shows.
func TestRenderMarkdown_AnchorTagsAreNotDrawn(t *testing.T) {
	for src, want := range map[string]string{
		"one\n\n<a name=\"x\"></a>\n\ntwo":      "one|two",
		"a <a name=\"x\">**b**</a> c":           "a b c",
		"<a name=\"x\">unclosed":                "unclosed",
		"<a name=x> <a href=y>z</a>":            "z",
		"<a id=\"x\" href=\"y\">z</a>":          "z",
		"a < b, <u>c</u>, <a>d</a>":             "a < b, <u>c</u>, <a>d</a>",
		"[<a name=\"x\"></a>text](u.md)":        "text",
		"<a name=\"a_b\"></a>x_y <a name='>'>z": "x_y z",
	} {
		if got := docText(renderRows(src, 60)); got != want {
			t.Errorf("%q reads %q, want %q", src, got, want)
		}
	}
	// A lone anchor leaves no row behind, not even a blank one.
	if n := len(renderRows("one\n\n<a name=\"x\"></a>\n\ntwo", 60)); n != 3 {
		t.Errorf("%d rows, want 3", n)
	}
}

// TestRenderMarkdown_HTMLLinks pins <a href> as a link like any other, and
// the ones that are left as written: nothing to click, or no end.
func TestRenderMarkdown_HTMLLinks(t *testing.T) {
	for src, want := range map[string]string{
		`see <a href="x.md">the **guide**</a> now`:      "the guide→x.md",
		`<A class=b HREF='x.md?a=1&amp;b=2'>t</A>`:      "t→x.md?a=1&b=2",
		`<a href="x.md" id="here">t</a>`:                "t→x.md",
		"## <a href=x.md>t</a>":                         "t→x.md",
		"<a\n href=\"x.md\">t</a>":                      "t→x.md",
		"| a |\n|---|\n| <a href=x.md>t</a> |":          "t→x.md",
		`<a href="x.md">[t](y.md)</a>`:                  "t→x.md",
		`<a href="x.md">one</a> <a href="y.md">two</a>`: "one→x.md|two→y.md",
		`<a href="x.md">open <a href="y.md">closed</a>`: "closed→y.md",
		`<a href="x.md"></a>`:                           "",
		`<a href="x.md">never closed`:                   "",
		`<a href="">t</a>`:                              "",
		`<u href="x.md">t</u>`:                          "",
		"`<a href=\"x.md\">t</a>`":                      "",
	} {
		rows := renderRows(src, 60)
		if got := strings.Join(linksOf(rows), "|"); got != want {
			t.Errorf("%s: links = %q, want %q", src, got, want)
		}
		if want == "" && !strings.Contains(docText(rows), "href") {
			t.Errorf("%s lost its tag: %q", src, docText(rows))
		}
	}
	if _, ok := MDRowForAnchor(renderRows(`<a href="x.md" id="here">t</a>`, 60), "here"); !ok {
		t.Error("a link's id is no longer a target")
	}
}

// TestRenderMarkdown_HTMLImages pins <img> as the image ![alt](src) is: the
// same label, a link to the file, whatever else the tag says. One that names
// no file, or isn't a whole tag, is left as written.
func TestRenderMarkdown_HTMLImages(t *testing.T) {
	for src, want := range map[string]string{
		`see <img src="a.png" alt="the plan"> now`:               "▣ the plan→a.png",
		`<img width="400" height=300 alt='a > b' src='a.png' />`: "▣ a > b→a.png",
		`<IMG SRC=a.png>`:                                     "▣ image→a.png",
		`<img src="a.png" alt=" ">`:                           "▣ image→a.png",
		`<img src="a.png?x=1&amp;y=2" alt="R&amp;D">`:         "▣ R&D→a.png?x=1&y=2",
		"<img\n  src=\"a.png\"\n  alt=\"plan\"\n/>":           "▣ plan→a.png",
		"## <img src=a.png alt=plan> Title":                   "▣ plan→a.png",
		"| a |\n|---|\n| <img src=a.png alt=x> |":             "▣ x→a.png",
		`<img src="snake_case_name.png" alt="a_b_c">`:         "▣ a_b_c→snake_case_name.png",
		`<img src="https://x.dev/a.png" alt="web">`:           "▣ web→https://x.dev/a.png",
		`<img src="a.png" alt="a"> <img src="b.png" alt="b">`: "▣ a→a.png|▣ b→b.png",
		`<a href="x.md"><img src="a.png" alt="plan"></a>`:     "▣ plan→x.md",
		`[<img src="a.png" alt="plan">](x.md)`:                "▣ plan→x.md",
		`<img src="a.png" alt=" two&#10;lines ">`:             "▣ two lines→a.png",
		`<img alt="plan">`:                                    "",
		`<img src="" alt="plan">`:                             "",
		`<img src="a.png" alt="plan`:                          "",
		`<image src="a.png">`:                                 "",
		`<b src="a.png" alt="plan">`:                          "",
		"`<img src=\"a.png\">`":                               "",
		`\<img src="a.png">`:                                  "",
	} {
		rows := renderRows(src, 80)
		if got := strings.Join(linksOf(rows), "|"); got != want {
			t.Errorf("%s: links = %q, want %q", src, got, want)
		}
		if drawn := strings.Contains(docText(rows), "<"); drawn != (want == "") {
			t.Errorf("%s reads %q", src, docText(rows))
		}
	}
	if _, ok := MDRowForAnchor(renderRows(`<img src="a.png" id="here">`, 60), "here"); !ok {
		t.Error("an image's id is no longer a target")
	}
}

// TestMDScrollTo_BeatsThePendingSync pins that an explicit target is not
// overruled by the toggle's "open where the cursor was" at the next draw.
func TestMDScrollTo_BeatsThePendingSync(t *testing.T) {
	tab := &Tab{Doc: &Doc{Path: "a.md"}}
	tab.SetMarkdownView(true)
	tab.MDScrollTo(7)
	if tab.mdPendingSync || tab.MDScroll != 7 {
		t.Errorf("pending=%v scroll=%d, want false, 7", tab.mdPendingSync, tab.MDScroll)
	}
	tab.MDScrollTo(-3)
	if tab.MDScroll != 0 {
		t.Errorf("negative row left scroll at %d", tab.MDScroll)
	}
}

// stopTexts lists every stop as its rows' text joined by "/".
func stopTexts(rows []MDRow) []string {
	var out []string
	for _, s := range MDLinkStops(rows) {
		var parts []string
		for i, l := range s.Runs {
			parts = append(parts, string(rows[s.Row+i].Runes[l.Start:l.End]))
		}
		out = append(out, strings.Join(parts, "/"))
	}
	return out
}

// TestMDLinkStops_OneStopPerLink pins what Tab counts: a wrapped link is
// one stop in every block that wraps, and links that merely sit on
// neighbouring rows stay apart even when they go to the same place.
func TestMDLinkStops_OneStopPerLink(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"wrapped":           {"[one two three four five six](x.md)", "one two three four/five six"},
		"wrapped in a list": {"- [one two three four five six](x.md)", "one two three four/five six"},
		"wrapped in quotes": {"> > [one two three four five](x.md)", "one two three/four five"},
		"wrapped, then two": {"[one two three four five](x.md) and [b](b.md)", "one two three four/five|b"},
		"same place, rows":  {"- [a](x.md)\n- [b](x.md)", "a|b"},
		"same place, prose": {"aaaa bbbb cccc [a](x.md) dddd [b](x.md)", "a|b"},
		"table":             {"| a |\n|---|\n| [p](x.md) |\n| [q](x.md) |", "p|q"},
	}
	for name, c := range cases {
		if got := strings.Join(stopTexts(renderRows(c.src, 20)), "|"); got != c.want {
			t.Errorf("%s: stops = %q, want %q", name, got, c.want)
		}
	}
	if s := MDLinkStops(renderRows("[a](a.md) [b](b.md)", 40)); s[1].N != 2 || s[1].Total != 2 {
		t.Errorf("second stop is %d of %d, want 2 of 2", s[1].N, s[1].Total)
	}
}

// pickTab previews src in a tab, scrolled to the top.
func pickTab(src string) (*Tab, []MDRow) {
	tab := &Tab{Doc: &Doc{Path: "a.md", Buffer: NewBuffer(src)}}
	tab.SetMarkdownView(true)
	tab.MDScrollTo(0)
	return tab, tab.MarkdownRows(theme.Default(), 40)
}

// TestMDPickLink_StartsFromTheViewport pins the first Tab: the link in
// front of the reader, not the document's first, and the last visible one
// for Shift-Tab. A pick scrolled away counts as none.
func TestMDPickLink_StartsFromTheViewport(t *testing.T) {
	tab, rows := pickTab(strings.Repeat("[x](x.md)\n\n", 50)) // a link every 2nd row
	picked := func() int {
		t.Helper()
		s, ok := tab.MDPickedLink(10)
		if !ok {
			t.Fatal("no pick on screen")
		}
		return s.N
	}
	tab.MDScroll = 20 // rows 20..29 hold links 11..15
	tab.MDPickLink(rows, 10, 1)
	if n := picked(); n != 11 {
		t.Errorf("Tab picked link %d, want 11", n)
	}
	tab.MDPickLink(rows, 10, 1)
	if n := picked(); n != 12 || tab.MDScroll != 20 {
		t.Errorf("second Tab: link %d at scroll %d, want 12 with the page still", n, tab.MDScroll)
	}
	tab.MDScroll = 60 // rows 60..69 hold links 31..35
	if _, ok := tab.MDPickedLink(10); ok {
		t.Error("a pick scrolled off the screen still counts")
	}
	tab.MDPickLink(rows, 10, -1)
	if n := picked(); n != 35 {
		t.Errorf("Shift-Tab picked link %d, want 35", n)
	}
}

// TestMDPickLink_ScrollsAndWraps pins the walk past the screen's edge and
// past the document's: the pick is always on screen, all of it.
func TestMDPickLink_ScrollsAndWraps(t *testing.T) {
	filler := strings.Repeat("filler\n\n", 40)
	tab, rows := pickTab("[first](a.md)\n\n" + filler +
		"[one two three four five six seven eight nine](b.md)\n\n" + filler)
	for i, want := range []string{"a.md", "b.md", "a.md"} {
		if !tab.MDPickLink(rows, 10, 1) {
			t.Fatal("no links found")
		}
		s, ok := tab.MDPickedLink(10)
		if !ok || s.Dest != want || s.Row < tab.MDScroll || s.lastRow() >= tab.MDScroll+10 {
			t.Errorf("step %d: %+v ok=%v at scroll %d, want all of %s on screen", i, s, ok, tab.MDScroll, want)
		}
	}
	tab.MDPickLink(rows, 10, -1)
	if s, _ := tab.MDPickedLink(10); s.Dest != "b.md" || len(s.Runs) != 2 {
		t.Errorf("Shift-Tab from the first link = %+v, want the wrapped last one", s)
	}
}

// TestMDPickedLink_DiesWithItsLayout pins that rows and columns of an old
// layout are never read against a new one, and that a document without
// links has nothing to pick.
func TestMDPickedLink_DiesWithItsLayout(t *testing.T) {
	for name, change := range map[string]func(*Tab){
		"edit":   func(tab *Tab) { tab.EditRev++ },
		"resize": func(tab *Tab) { tab.MarkdownRows(theme.Default(), 30) },
		"toggle": func(tab *Tab) { tab.SetMarkdownView(false); tab.SetMarkdownView(true) },
		"unpick": (*Tab).MDUnpickLink,
	} {
		tab, rows := pickTab("[a](a.md)\n")
		tab.MDPickLink(rows, 10, 1)
		if _, ok := tab.MDPickedLink(10); !ok {
			t.Fatalf("%s: nothing was picked", name)
		}
		if change(tab); name == "toggle" {
			tab.MarkdownRows(theme.Default(), 40) // the same layout again
		}
		if _, ok := tab.MDPickedLink(10); ok {
			t.Errorf("%s left the pick alive", name)
		}
	}
	tab, rows := pickTab("plain\n")
	if tab.MDPickLink(rows, 10, 1) {
		t.Error("picked a link in a document without one")
	}
}

// TestMDLinkStops_WrappedInsideATable pins that two links wrapping side by
// side stay two stops of two halves each, even when they go to one place:
// the halves alternate on the rows, so order alone would cross them.
func TestMDLinkStops_WrappedInsideATable(t *testing.T) {
	const src = "| a | b |\n| --- | --- |\n" +
		"| [first long label here](x.md) | [other long label here](x.md) |"
	for name, text := range map[string]string{"plain": src, "quoted": "> " + strings.ReplaceAll(src, "\n", "\n> ")} {
		rows := renderRows(text, 35)
		stops := MDLinkStops(rows)
		if len(stops) != 2 {
			t.Fatalf("%s: %d stops, want 2: %+v", name, len(stops), stops)
		}
		for i, want := range []string{"first long label here", "other long label here"} {
			var got []string
			for k, run := range stops[i].Runs {
				got = append(got, string(rows[stops[i].Row+k].Runes[run.Start:run.End]))
			}
			if len(got) < 2 || strings.Join(got, " ") != want {
				t.Errorf("%s: stop %d reads %q, want %q in pieces", name, i, got, want)
			}
		}
	}
}

// TestMDLinkStops_WrappedFoldLabel pins that a collapsible block's summary
// is one stop however long it is: the arrow in front is not part of the
// label's text, and used to be all the first half was known by.
func TestMDLinkStops_WrappedFoldLabel(t *testing.T) {
	rows := renderRows("<details>\n<summary>a summary long enough to need two rows</summary>\n\nbody\n</details>", 24)
	if stops := MDLinkStops(rows); len(stops) != 1 || len(stops[0].Runs) != 2 {
		t.Errorf("stops = %+v, want one of two runs", stops)
	}
}

// TestMDTopLine_BlankRow: a page with a blank row at its top is at the text below,
// not at the start of the long paragraph that has just left the pane. So a place
// that is saved and gone back to moves by that blank row at most.
func TestMDTopLine_BlankRow(t *testing.T) {
	long := strings.Repeat("many words ", 60) // ten rows and more
	tab := &Tab{Doc: &Doc{Path: "/x/a.md", Buffer: &Buffer{Lines: []string{long, "", long, "", "end", ""}}}, mdView: true}
	rows := tab.MarkdownRows(theme.Default(), 60)
	second := MDRowForLine(rows, 2)
	if second < 10 {
		t.Fatalf("setup: the second paragraph starts on row %d", second)
	}
	for row, want := range map[int]int{0: 0, 3: 0, second - 1: 2, second: 2, second + 3: 2} {
		tab.MDScrollTo(row)
		if got := tab.MDTopLine(rows); got != want {
			t.Errorf("row %d is line %d, want %d", row, got, want)
		}
	}
	// A page that hasn't been scrolled is at its first line, text or not.
	rule := &Tab{Doc: &Doc{Path: "/x/b.md", Buffer: &Buffer{Lines: []string{"***", "", "text"}}}, mdView: true}
	if got := rule.MDTopLine(rule.MarkdownRows(theme.Default(), 60)); got != 0 {
		t.Errorf("a page that starts with a rule is at line %d", got)
	}
	// Nothing but blanks from here on: the text above, as there is no other.
	tab.MDScrollTo(len(rows))
	if got := tab.MDTopLine(append(rows, MDRow{Src: -1})); got != 4 {
		t.Errorf("the end is line %d, want 4", got)
	}
}
