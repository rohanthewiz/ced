// =============================================================================
// File: internal/editor/markdowncenter_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rohanthewiz/ced/internal/theme"
)

// centerRows is a document as drawn, 60 columns wide, one string per row.
func centerRows(src string, toggled map[int]bool) []string {
	var out []string
	for _, r := range renderMarkdownFolds(strings.Split(src, "\n"), 60, theme.Default(), toggled) {
		out = append(out, r.String())
	}
	return out
}

// TestCenter_PairsAreLeftOut pins what goes and, as much, what stays.
func TestCenter_PairsAreLeftOut(t *testing.T) {
	const logo = `<img src="a.png" alt="Logo">`
	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"on lines of their own": {"<p align=\"center\">\n  " + logo + "\n</p>", []string{"▣ Logo"}},
		"on the image's line":   {`<p align="center">` + logo + `</p>`, []string{"▣ Logo"}},
		"an indent of four is not code": {"<p align=\"center\">\n    " + logo + "\n    words\n</p>\n    more",
			[]string{"▣ Logo words", "", "more"}},
		"markdown in between": {"<div align=\"center\">\n\n# Ced\n\n![Logo](a.png)\n\n</div>\n\ntext",
			[]string{"Ced", strings.Repeat("━", 60), "", "▣ Logo", "", "text"}},
		"one in the other":     {"<div align=center>\n<p align=\"center\">\n" + logo + "\n</p></div>", []string{"▣ Logo"}},
		"the center tag":       {"<CENTER>" + logo + "</Center>", []string{"▣ Logo"}},
		"a style that centres": {`<div style="text-align: center;">` + logo + `</div>`, []string{"▣ Logo"}},
		"two lines are two paragraphs": {"<p align=\"center\">a</p>\n<p align=\"center\">b</p>\nc",
			[]string{"a", "b", "c"}},
		"no title for the rule below": {"<p align=\"center\">a</p>\n---", []string{"a", "", strings.Repeat("─", 60)}},
		"after a paragraph":           {"a\n<div align=\"center\">b</div>", []string{"a", "b"}},
		"in a quote":                  {"> <p align=\"center\">\n>     a\n> </p>\n\nb", []string{"▎ a", "", "b"}},
		"in a box":                    {"!!! note\n    <p align=\"center\">\n        a\n    </p>", []string{"▎ Note", "▎ a"}},
		"in a footnote":               {"a[^1]\n\n[^1]: b\n\n    <p align=\"center\">c</p>", []string{"a[1]", "", "[1] b", "", "    c"}},
		"others open in between":      {"<div align=\"center\">\n<p>\n\na\n\n</div>", []string{"<p>", "", "a"}},

		"never closed":           {"<p align=\"center\">\na", []string{`<p align="center"> a`}},
		"never opened":           {"a\n</p>", []string{"a </p>"}},
		"says something besides": {`<div class="grid" align="center">a</div>`, []string{`<div class="grid" align="center">a</div>`}},
		"a style besides":        {`<p style="text-align:center;color:red">a</p>`, []string{`<p style="text-align:center;color:red">a</p>`}},
		"a word besides":         {`<p align="center" hidden>a</p>`, []string{`<p align="center" hidden>a</p>`}},
		"doesn't align":          {"<div>a</div>", []string{"<div>a</div>"}},
		"in a sentence":          {`see <p align="center">a</p>`, []string{`see <p align="center">a</p>`}},
		"text after it":          {`<p align="center">a</p> b`, []string{`<p align="center">a</p> b`}},
		"a broken end":           {"<center>a\n</p  b</center>", []string{"a </p  b"}},
		"a tag in a tag":         {"<p align=\"center\" id=\"<div align=center>\">a</p>", []string{"a"}},
		"another tag's end": {"<div align=\"center\">\n<div class=\"x\">a</div>",
			[]string{`<div align="center"> <div class="x">a</div>`}},
		"in a code span": {"`<p align=\"center\">a</p>`", []string{`<p align="center">a</p>`}},
		"in code": {"```\n<p align=\"center\">a</p>\n```\n\n    <p align=\"center\">b</p>",
			[]string{` <p align="center">a</p>`, "", ` <p align="center">b</p>`}},
	} {
		got := centerRows(tc.src, nil)
		for i := range got {
			got[i] = strings.TrimRight(got[i], " ")
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
}

// TestCenter_KeepsTheAnchor: a link to the id of a tag that is left out still
// finds its place.
func TestCenter_KeepsTheAnchor(t *testing.T) {
	rows := RenderMarkdown(strings.Split("intro\n\n<div id=\"a&amp;b\" align=\"center\">\n\nLogo\n\n</div>", "\n"), 40, theme.Default())
	if i, ok := MDRowForAnchor(rows, "a&b"); !ok || rows[i].String() != "Logo" {
		t.Errorf("the anchor is on row %d, %v, of %q", i, ok, describe(rows))
	}
}

// TestCenter_SourceLinesStay: every row still names the line it is from, and the
// caller's lines are not touched.
func TestCenter_SourceLinesStay(t *testing.T) {
	src := []string{"a", `<p align="center">`, "    b", "</p>", "c", `<p align="center">d</p>`}
	before := slices.Clone(src)
	got := map[string]int{}
	for _, r := range RenderMarkdown(src, 40, theme.Default()) {
		if r.Src >= 0 {
			got[r.String()] = r.Src
		}
	}
	for text, line := range map[string]int{"a": 0, "b": 2, "c": 4, "d": 5} {
		if n, ok := got[text]; !ok || n != line {
			t.Errorf("%q is from line %d (%v), want %d", text, n, ok, line)
		}
	}
	if !slices.Equal(src, before) {
		t.Errorf("the source became %q", src)
	}
}

// TestCenter_ClosedBlocksFileTheSame: find counts the texts of a closed block, and
// the number of a text may not depend on whether it is open.
func TestCenter_ClosedBlocksFileTheSame(t *testing.T) {
	const body = "<p align=\"center\">a</p>\n<p align=\"center\">\n    b\n</p>\nc\n"
	for name, src := range map[string]string{
		"details": "<details>\n<summary>More</summary>\n\n" + body + "\n</details>",
		"box":     "??? note\n    " + strings.ReplaceAll(strings.TrimSpace(body), "\n", "\n    "),
	} {
		texts := func(toggled map[int]bool) (out []string) {
			for _, tx := range mdPlainTexts(strings.Split(src, "\n"), toggled).list {
				out = append(out, tx.s)
			}
			return out
		}
		closed, open := texts(nil), texts(map[int]bool{0: true})
		if !slices.Equal(closed, open) || !slices.Contains(open, "b") {
			t.Errorf("%s: closed %q, open %q", name, closed, open)
		}
	}
}

// TestCenter_ManyTagsAreQuick is a loose budget: tags that never close must not
// make every closing one look through all of them again, nor a tag on a long line
// have the line read again from its start. The tags are ones that can't be read,
// which keeps the rest of the work small.
func TestCenter_ManyTagsAreQuick(t *testing.T) {
	const n = 40_000
	for name, src := range map[string][]string{
		"on a line each": append(slices.Repeat([]string{`<div "`}, n), slices.Repeat([]string{"</p>"}, n)...),
		"on one line":    {strings.Repeat(`<div "`, n) + strings.Repeat("</p>", n)},
	} {
		r := newMDRenderer(src, 40, theme.Default(), nil)
		start := time.Now()
		r.uncenter(0)
		if d := time.Since(start); d > 12*time.Second { // 1s with the race detector, 5 on CI at its slowest; searching takes 40 there
			t.Errorf("%s: 80,000 tags took %v", name, d)
		}
	}
}
