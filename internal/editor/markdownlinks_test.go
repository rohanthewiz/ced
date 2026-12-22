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

// TestMDScrollTo_BeatsThePendingSync pins that an explicit target is not
// overruled by the toggle's "open where the cursor was" at the next draw.
func TestMDScrollTo_BeatsThePendingSync(t *testing.T) {
	tab := &Tab{Path: "a.md"}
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
