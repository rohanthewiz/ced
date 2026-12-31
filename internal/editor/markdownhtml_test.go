// =============================================================================
// File: internal/editor/markdownhtml_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// htmlRows is a document as drawn, 60 columns wide, without the blanks that pad
// its rows.
func htmlRows(src string) []string {
	out := centerRows(src, nil)
	for i := range out {
		out[i] = strings.TrimRight(out[i], " ")
	}
	return out
}

// TestHTML_DrawnAsTheTwin: a tag with a twin in markdown gives the very rows the
// twin gives, styles, links and texts included.
func TestHTML_DrawnAsTheTwin(t *testing.T) {
	for _, c := range []struct{ html, md string }{
		{"a <b>b</b> <strong class=\"x\">c d</strong>", "a **b** **c d**"},
		{"a <i>b</i> <EM>c</Em>", "a *b* *c*"},
		{"<s>a</s> <del>b</del> <strike>c</strike>", "~~a~~ ~~b~~ ~~c~~"},
		{"<code>a_b</code> <kbd>Ctrl</kbd>+<kbd>C</kbd> <samp>d</samp> <tt>e</tt>", "`a_b` `Ctrl`+`C` `d` `e`"},
		{"<b>a <i>b</i> [c](d.md)</b>", "**a *b* [c](d.md)**"},
		{"<a href=\"x.md\"><strong>Docs</strong></a>", "[**Docs**](x.md)"},
		{"[<code>f</code>](x.md)", "[`f`](x.md)"},
		{"- <b>a</b>", "- **a**"},
		{"| <b>a</b> |\n|---|\n| <code>b</code> |", "| **a** |\n|---|\n| `b` |"},
		{"<b>a `</b>` b</b>", "**a `</b>` b**"},
		{"a<br>b", "a  \nb"},
		{"a<br/>b<BR />c", "a\\\nb  \nc"},
		{"<h1>Ced</h1>", "# Ced"},
		{"<h2 align=\"center\">\n  Ced <code>x</code>\n</h2>\ntext", "## Ced `x`\ntext"},
		{"text\n<h3>Ced</h3>", "text\n### Ced"},
		{"> <H6>Ced</H6>", "> ###### Ced"},
		{"a\n<hr>\nb", "a\n***\nb"},
		{"a\n\n<hr class=\"x\"/>", "a\n\n---"},
		{"<picture><img src=\"a.png\" alt=\"Logo\"></picture>", "![Logo](a.png)"},
		{"<a href=\"x.md\"><picture>\n<img alt=\"Logo\" src=\"a.png\">\n</picture></a>", "[![Logo](a.png)](x.md)"},
	} {
		html := RenderMarkdown(strings.Split(c.html, "\n"), 60, theme.Default())
		md := RenderMarkdown(strings.Split(c.md, "\n"), 60, theme.Default())
		if len(html) != len(md) {
			t.Errorf("%q is drawn as %q, %q as %q", c.html, describe(html), c.md, describe(md))
			continue
		}
		for i := range html {
			html[i].Src, md[i].Src = 0, 0 // the tags take more lines, or fewer
			if !reflect.DeepEqual(html[i], md[i]) {
				t.Errorf("%q, row %d:\n got %q %+v\nwant %q %+v", c.html, i, html[i].String(), html[i].Links, md[i].String(), md[i].Links)
			}
		}
	}
}

// TestHTML_ShownAsWritten pins what is not touched: half a pair, an empty one, a
// tag without a twin, anything in code, and shapes that aren't quite one.
func TestHTML_ShownAsWritten(t *testing.T) {
	for _, src := range []string{
		"a Vec<i> and a Map<b>", "a</b>", "<b></b> a", "<b> </b> a", "<b/>a</b>", "<bold>a</bold>",
		"<b>a <b>b", "x<sup>2</sup>", "<u>a</u>", "a <brx> b",
		"<h1>a", "<h1>a</h2>", "<h1></h1>", "<h7>a</h7>", "<h1/>a</h1>",
		"a <hr> b", "<hr", "<picture>a</picture>", "<picture></picture>", "<picture><img src=\"a.png\">",
		"<picture><source srcset=\"a.png\"></picture>", "<picture><img alt=\"a\"></picture>",
		"<picture><b>a</b></picture>",
	} {
		// An image or a pair in there that is good by itself is still drawn.
		want := []string{src}
		switch {
		case strings.HasSuffix(src, "<img src=\"a.png\">"):
			want = []string{"<picture>▣ image"}
		case strings.Contains(src, "<picture><b>"):
			want = []string{"<picture>a</picture>"}
		}
		if got := htmlRows(src); !slices.Equal(got, want) {
			t.Errorf("%q is drawn as %q", src, got)
		}
	}
	for src, want := range map[string][]string{
		"`a<br>b <b>c</b>`":                          {"a<br>b <b>c</b>"},
		"```\n<h1>a</h1>\n<hr>\n```":                 {" <h1>a</h1>", " <hr>"},
		"    <h1>a</h1>":                             {" <h1>a</h1>"},
		"\\<b>a</b>":                                 {"<b>a</b>"},
		"<h1>" + strings.Repeat("\n", 20) + "a</h1>": {"<h1>", "", "a</h1>"},
		"<h1>\n- a\n</h1>":                           {"<h1>", "• a", "</h1>"},
	} {
		if got := htmlRows(src); !slices.Equal(got, want) {
			t.Errorf("%q is drawn as %q, want %q", src, got, want)
		}
	}
}

// TestHTML_HeadingShapes: a heading may hold paragraphs, and where it can't be a
// block it is bold on its own line, with what is around it left whole.
func TestHTML_HeadingShapes(t *testing.T) {
	rule := strings.Repeat("━", 60)
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"blank lines in it": {"<h1>\n\na\n\nb\nc\n</h1>", []string{"a", "b c", rule}},
		"centred in it": {"<h1>\n<p align=\"center\">\n  <img src=\"a.png\" alt=\"Logo\">\n  <br>Ghostty\n</h1>\n  <p align=\"center\">\n    b\n  </p>\n</p>",
			[]string{"▣ Logo", "Ghostty", rule, "", "b"}},
		"two centred lines":  {"<h1>\n<p align=\"center\">a</p>\n<p align=\"center\">b</p>\n</h1>", []string{"a", "b", rule}},
		"in a link":          {"<a href=\"x.md\">\n  <img src=\"a.png\" alt=\"Logo\">\n  <h3>Ced</h3>\n</a>\n<h3>b</h3>", []string{"▣ Logo", "Ced", "", "b"}},
		"in a sentence":      {"a <h1>b</h1> c", []string{"a", "b", "c"}},
		"two on a line":      {"<h1>a</h1><h2>b</h2>", []string{"a", "", "b"}},
		"in a list":          {"- <h3>a</h3>\n  b", []string{"• a", "  b"}},
		"in a block's title": {"<details>\n<summary><h2>a</h2></summary>\nb\n</details>", []string{"▸ a"}},
	} {
		if got := htmlRows(c.src); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
	rows := RenderMarkdown(strings.Split("<a href=\"x.md\">\n<h3>Ced</h3>\nb\n</a>", "\n"), 60, theme.Default())
	if stops := MDLinkStops(rows); len(stops) != 1 || len(stops[0].Runs) != 2 {
		t.Errorf("a link round a heading is %+v", stops)
	}
}

// TestHTML_LineBreaks pins where a break leaves its mark and where it doesn't.
func TestHTML_LineBreaks(t *testing.T) {
	rule := strings.Repeat("━", 60)
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"any number is one blank":  {"a<br><br><br> <br>b", []string{"a", "", "b"}},
		"none at the ends":         {"<br>a<br>", []string{"a"}},
		"alone between two blocks": {"a\n\n<br>\n\nb", []string{"a", "", "b"}},
		"alone between two lines":  {"a\n<br>\nb", []string{"a", "b"}},
		"nothing else on the page": {"<br>", nil},
		"in a list item":           {"- a<br>b\n- c  \n  d", []string{"• a", "  b", "• c", "  d"}},
		"in an empty item":         {"- <br>", []string{"•"}},
		"in a quote":               {"> a  \n> b", []string{"▎ a", "▎ b"}},
		"in a heading":             {"# a<br>b", []string{"a", "b", rule}},
		"above a rule for a title": {"a  \nb\n===", []string{"a", "b", rule}},
		"in a table": {"| a | b |\n|---|---|\n| c<br>dd | e<br><br>f |",
			[]string{"│ a  │ b │", "├────┼───┤", "│ c  │ e │", "│ dd │   │", "│    │ f │"}},
		"in emphasis":              {"**a  \nb**", []string{"a", "b"}},
		"a line's end is none":     {"a\nb \nc", []string{"a b c"}},
		"nor is the last line's":   {"a  \n\nb\\", []string{"a", "", "b\\"}},
		"an escaped backslash":     {"a\\\\\nb", []string{"a\\ b"}},
		"nor one in a code span":   {"`a  \nb`", []string{"a b"}},
		"nor one inside a tag":     {"<img alt=\"a  \nb\"  \nsrc=\"c.png\">", []string{"▣ a b"}},
		"nor one inside a label":   {"![a  \nb](c.png)", []string{"▣ a b"}},
		"a URL ends at one":        {"https://a.dev/x  \nb", []string{"https://a.dev/x", "b"}},
		"an underscore starts one": {"a  \n_b_", []string{"a", "b"}},
	} {
		if got := htmlRows(c.src); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}

// TestHTML_BreakIsASpaceToFind: a phrase is found across a break as it is across
// the end of any row, and a link with a break in it is one link.
func TestHTML_BreakIsASpaceToFind(t *testing.T) {
	texts := mdPlainTexts([]string{"one<br>two  ", "three"}, nil)
	if len(texts.list) != 1 || texts.list[0].s != "one two three" {
		t.Fatalf("texts %+v", texts.list)
	}
	m, _ := NewMatcher("one two", FindOptions{})
	if hits := mdSearch(texts, m); len(hits) != 1 {
		t.Errorf("%d hits", len(hits))
	}
	rows := RenderMarkdown([]string{`<a href="x.md">one<br>two</a>`}, 60, theme.Default())
	if stops := MDLinkStops(rows); len(stops) != 1 || len(stops[0].Runs) != 2 {
		t.Errorf("stops %+v", stops)
	}
}

// TestHTML_TableColumnsFitTheirLines: the width of a cell with breaks is that of
// its longest line, so it isn't given room it has no use for.
func TestHTML_TableColumnsFitTheirLines(t *testing.T) {
	src := "| a | b |\n|---|---|\n| " + strings.TrimSuffix(strings.Repeat("ten chars.<br>", 8), "<br>") +
		" | " + strings.Repeat("word ", 8) + "|"
	rows := RenderMarkdown(strings.Split(src, "\n"), 60, theme.Default())
	if want := "│ ten chars. │ " + strings.TrimSpace(strings.Repeat("word ", 8)) + " │"; rows[2].String() != want || len(rows) != 10 {
		t.Errorf("%d rows, the first of them %q, want %q", len(rows), rows[2].String(), want)
	}
}

// TestHTML_HeadingIsOne: what goes by headings finds the ones written as tags, by
// the text's slug and by the tag's id, on the line the tag is on.
func TestHTML_HeadingIsOne(t *testing.T) {
	rows := RenderMarkdown(strings.Split("a\n\n<h2 id=\"go\" align=\"center\">\n  Getting <em>started</em>\n</h2>\n\nb", "\n"), 60, theme.Default())
	for _, frag := range []string{"getting-started", "go"} {
		i, ok := MDRowForAnchor(rows, frag)
		if !ok || rows[i].String() != "Getting started" || rows[i].Level != 2 || rows[i].Src != 2 {
			t.Errorf("#%s is on row %d, %v, of %q", frag, i, ok, describe(rows))
		}
	}
	if row := MDRowForLine(rows, 6); rows[row].String() != "b" {
		t.Errorf("line 6 is on row %d of %q", row, describe(rows))
	}
}

// TestHTML_LogoInAHeading is the top of a README: the logo's room is there, below
// the heading that holds it.
func TestHTML_LogoInAHeading(t *testing.T) {
	src := "<div align=\"center\">\n\t<h1><img alt=\"Logo\" src=\"a.png\" height=\"300\" /><br />\n\t\tThe advanced Go linter\n\t</h1>\n</div>"
	got := describe(pictureRows(src, 40))
	want := []string{"▣ Logo", "The advanced Go linter", strings.Repeat("━", 40),
		"/doc/a.png→a.png 8x3@0:0", "/doc/a.png→a.png 8x3@0:1", "/doc/a.png→a.png 8x3@0:2"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// TestHTML_PictureSuitsThePage: the source for pages as dark, or as light, as the
// theme makes this one stands in for the image, and no other does.
func TestHTML_PictureSuitsThePage(t *testing.T) {
	const dark, light = `<source media="(prefers-color-scheme: dark)" srcset="d.png 1x, d2.png 2x">`,
		`<source media="(prefers-color-scheme:light)" srcset="l.png, l2.png 2x">`
	for name, c := range map[string]struct{ sources, onDark, onLight string }{
		"both":           {dark + "\n" + light, "d.png", "l.png"},
		"one":            {dark, "d.png", "a.png"},
		"the first fits": {dark + `<source media="(prefers-color-scheme: dark)" srcset="e.png">`, "d.png", "a.png"},
		"without a file": {`<source media="(prefers-color-scheme: dark)">` + dark, "d.png", "a.png"},
		"a width":        {`<source media="(min-width: 600px)" srcset="w.png">`, "a.png", "a.png"},
		"a type":         {`<source type="image/webp" srcset="w.webp">`, "a.png", "a.png"},
		"none":           {"", "a.png", "a.png"},
	} {
		lines := strings.Split("<picture>\n  "+c.sources+"<img src=\"a.png\" alt=\"Logo\">\n</picture>", "\n")
		th := theme.Default()
		for i, want := range []string{c.onDark, c.onLight} {
			if i == 1 {
				th.BG, th.Text = tcell.NewRGBColor(250, 250, 250), tcell.NewRGBColor(20, 20, 20)
			}
			rows := RenderMarkdown(lines, 60, th)
			if len(rows) != 1 || rows[0].String() != "▣ Logo" || len(rows[0].Links) != 1 || rows[0].Links[0].Dest != want {
				t.Errorf("%s, page %d: %q %+v, want %s", name, i, describe(rows), rows[0].Links, want)
			}
		}
	}
}

// TestHTML_ClosedBlocksFileTheSame: a heading's search for its closing tag may not
// go past the end of the closed block it is in, or opening the block would change
// the numbers find goes by.
func TestHTML_ClosedBlocksFileTheSame(t *testing.T) {
	src := strings.Split("<details>\n<h1>a\n</details>\nb</h1>\n\n<h2>c</h2>", "\n")
	texts := func(toggled map[int]bool) (out []string) {
		for _, tx := range mdPlainTexts(src, toggled).list {
			out = append(out, tx.s)
		}
		return out
	}
	if closed, open := texts(nil), texts(map[int]bool{0: true}); !slices.Equal(closed, open) || !slices.Contains(open, "c") {
		t.Errorf("closed %q, open %q", closed, open)
	}
}

// TestHTML_ManyTagsAreQuick is a loose budget: tags that never close must not have
// the rest of the line, or of the page, searched for each of them.
func TestHTML_ManyTagsAreQuick(t *testing.T) {
	const n = 20_000
	for name, src := range map[string][]string{
		"open styles":   {strings.Repeat("<b>x<i>y", n)},
		"open anchors":  {strings.Repeat("<a href=x>", n)},
		"open pictures": {strings.Repeat("<picture>", n)},
		"open headings": slices.Repeat([]string{"<h1>a"}, n),
		"in a link":     append([]string{"<a href=x>"}, slices.Repeat([]string{"<h1>a"}, n)...),
		"breaks":        {strings.Repeat("a<br>", n)},
	} {
		start := time.Now()
		RenderMarkdown(src, 60, theme.Default())
		if d := time.Since(start); d > 20*time.Second {
			t.Errorf("%s: %v", name, d)
		} else {
			t.Logf("%s: %v", name, d)
		}
	}
}
