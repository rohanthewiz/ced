// =============================================================================
// File: internal/editor/markdownfootnote_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"strings"
	"testing"
)

// TestFootnote_LinksBothWays pins the pair: the mark in the text goes to the
// note, the note's own mark goes back, and both land on the right row.
func TestFootnote_LinksBothWays(t *testing.T) {
	rows := renderRows("# T\n\nIt is fast[^Bench 1].\n\nAnd so[^b%].\n\nAgain[^b%].\n\n[^b%]: On an M1.\n", 60)
	if got := docText(rows); !strings.Contains(got, "It is fast[^Bench 1].") {
		t.Errorf("a label can't hold a space, but this was read as one: %q", got)
	}
	links := strings.Join(linksOf(rows), " ")
	if links != "[b%]→#fn:b%25 [b%]→#fn:b%25 [b%]→#fnref:b%25" {
		t.Fatalf("links = %s", links)
	}
	for frag, want := range map[string]string{
		"fn:b%":    "[b%] On an M1.",
		"fnref:B%": "And so[b%].", // the first mention
	} {
		if row, ok := MDRowForAnchor(rows, frag); !ok || strings.TrimSpace(string(rows[row].Runes)) != want {
			t.Errorf("#%s lands on row %d (%v), want %q", frag, row, ok, want)
		}
	}
}

// TestFootnote_Text pins what is read: where marks are marks, and what stays
// as written.
func TestFootnote_Text(t *testing.T) {
	const def = "\n\n[^1]: n\n\n[g]: g.md\n"
	for src, want := range map[string]string{
		"a[^1][^1] b":           "a[1][1] b|[1] n",
		"a[^2]":                 "a[^2]|[1] n", // no such note
		"[g][^1]":               "g[1]|[1] n",  // a link, then a note; not a label
		"[^1](x.md)":            "^1|[1] n",
		"`[^1]` \\[^1]":         "[^1] [^1]|[1] n",
		"![^1]":                 "![1]|[1] n",
		"- item[^1]":            "• item[1]|[1] n",
		"| a[^1] |\n|---|\n| b": "| a[^1] ||---|| b|[1] n", // no closing cell, so no table
		"**bold[^1]**":          "bold[1]|[1] n",
	} {
		got := docText(renderRows(src+def, 60))
		if strings.HasPrefix(src, "|") {
			if !strings.Contains(got, "a[1]") {
				t.Errorf("%q reads %q, want the mark drawn", src, got)
			}
			continue
		}
		if got != want {
			t.Errorf("%q reads %q, want %q", src, got, want)
		}
	}
}

// TestFootnote_Body pins the note's own text: markdown, hanging from its
// mark, taking in the lines that carry on from it and no others.
func TestFootnote_Body(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"one line":       {"[^1]: a *b*\n\nend", "[1] a b\n\nend"},
		"stacked":        {"[^1]: a\n[^2]: b", "[1] a\n[2] b"},
		"ends a para":    {"text\n[^1]: a", "text\n[1] a"},
		"carried on":     {"[^1]: a\nb\n\nend", "[1] a b\n\nend"},
		"indented":       {"[^1]: a\n\n    b\n\n    - c\n\nend", "[1] a\n\n    b\n\n    • c\n\nend"},
		"text below":     {"[^1]:\n    a", "[1] a"},
		"code":           {"[^1]: a\n\n        x := 1\n", "[1] a\n\n     x := 1"},
		"empty":          {"[^1]:\n\nend", "[1]\n\nend"},
		"not by a rule":  {"[^1]: a\n---\nend", "[1] a\n\n" + strings.Repeat("─", 60) + "\n\nend"},
		"in a quote":     {"> [^1]: a\n> b", "▎ [1] a b"},
		"in a box":       {"!!! note\n    [^1]: a", "▎ Note\n▎ [1] a"},
		"code, not note": {"    [^1]: a", "\n [^1]: a"},
		"wraps":          {"[^1]: " + strings.Repeat("word ", 14), "[1] " + strings.TrimSpace(strings.Repeat("word ", 11)) + "\n    word word word"},
		"long label": {"[^a-label-as-long-as-a-line]: text",
			"[a-label-as-long-as-a-line]\n  text"},
	} {
		if got := foldText(c.src, nil); strings.Trim(got, "\n") != strings.Trim(c.want, "\n") {
			t.Errorf("%s drew\n%s\nwant\n%s", name, got, c.want)
		}
	}
}

// TestFootnote_InAFold pins that a note in a closed block still makes its
// marks links, and that a tag indented like the note closes the block.
func TestFootnote_InAFold(t *testing.T) {
	src := "a[^1]\n\n<details>\n<summary>S</summary>\n\n[^1]: n\n    </details>\nend"
	if got := foldText(src, nil); got != "a[1]\n\n▸ S\n\nend" {
		t.Errorf("closed:\n%s", got)
	}
	if got := foldText(src, map[int]bool{2: true}); got != "a[1]\n\n▾ S\n\n[1] n\n\nend" {
		t.Errorf("open:\n%s", got)
	}
}

// TestFootnote_NestingEnds pins the bound on notes opened inside notes on
// one line: past it the rest is one note's text.
func TestFootnote_NestingEnds(t *testing.T) {
	src := strings.Repeat("[^a]: ", 40) + "bottom"
	if got := docText(renderRows(src, 400)); !strings.HasSuffix(got, "[a]: bottom") {
		t.Errorf("drew %q", got)
	}
}

// TestFootnote_IsSearched pins that a note's text is one the page's find
// knows, whatever block it is in.
func TestFootnote_IsSearched(t *testing.T) {
	tab, draw := findPage(t, "a needle[^1]\n\n[^1]: the\n    needle `needle`\n", 40, 10)
	search(tab, "the needle needle")
	draw()
	if _, total := tab.FindCount(); total != 1 {
		t.Errorf("%d hits, want the phrase across the note's two lines", total)
	}
}

// FuzzFootnote: notes in and around the blocks they share lines with must
// lay out, name lines that exist and keep links on their rows.
func FuzzFootnote(f *testing.F) {
	f.Add("a[^1]\n[^1]: b\nc\n\n    > [^2]: d\n[^2]:\n===\n")
	f.Add("[^a]: [^b]: [^a]\n    ???+ tip\n        [^c]\n<details>\n[^c]: x\n    </details>\n")
	f.Fuzz(func(t *testing.T, src string) {
		lines := strings.Split(src, "\n")
		for _, width := range []int{mdMinContent, 60} {
			for i, r := range renderRows(src, width) {
				if len(r.Styles) != len(r.Runes) || r.Src >= len(lines) {
					t.Fatalf("row %d: %d runes, %d styles, line %d of %d", i, len(r.Runes), len(r.Styles), r.Src, len(lines))
				}
				for _, l := range r.Links {
					if l.Start < 0 || l.Start >= l.End || l.End > len(r.Runes) {
						t.Fatalf("row %d: link %+v outside its %d runes", i, l, len(r.Runes))
					}
				}
			}
		}
		texts := layoutTexts(t, src)
		if len(texts[0]) != len(texts[2]) || len(texts[1]) != len(texts[3]) {
			t.Fatalf("the width changed the texts: %d/%d, %d/%d", len(texts[0]), len(texts[2]), len(texts[1]), len(texts[3]))
		}
	})
}
