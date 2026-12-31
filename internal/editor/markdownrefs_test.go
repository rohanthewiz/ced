// =============================================================================
// File: internal/editor/markdownrefs_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-23
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"strings"
	"testing"
)

// docText joins the text of every non-blank row with "|".
func docText(rows []MDRow) string {
	var out []string
	for _, r := range rows {
		if s := strings.TrimSpace(string(r.Runes)); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "|")
}

// TestRenderMarkdown_ReferenceLinks pins the three ways to refer, in every
// block that holds prose, with the definition after its use.
func TestRenderMarkdown_ReferenceLinks(t *testing.T) {
	const def = "\n\n[g]: docs/g.md \"Guide\"\n[the guide]: <my guide.md>\n"
	cases := map[string]struct{ src, want string }{
		"full":            {"see [the text][g] now", "the text→docs/g.md"},
		"collapsed":       {"see [the guide][] now", "the guide→my guide.md"},
		"shortcut":        {"see [the guide] now", "the guide→my guide.md"},
		"case, spaces":    {"[x][The\nGUIDE]", "x→my guide.md"},
		"list item":       {"- [x][g]", "x→docs/g.md"},
		"task":            {"- [x] [y][g]", "y→docs/g.md"},
		"heading":         {"## [x][g]", "x→docs/g.md"},
		"quote":           {"> > [x][g]", "x→docs/g.md"},
		"table":           {"| a |\n|---|\n| [x][g] |", "x→docs/g.md"},
		"emphasis":        {"**[x][g]**", "x→docs/g.md"},
		"styled":          {"[**b** `c`][g]", "b c→docs/g.md"},
		"image":           {"![alt][g]", "▣ alt→docs/g.md"},
		"image in link":   {"[![badge][g]][g]", "▣ badge→docs/g.md"},
		"possessive":      {"[g]'s and [g]: that", "g→docs/g.md|g→docs/g.md"},
		"nested":          {"[see [g] here]", "g→docs/g.md"},
		"inline is first": {"[g](other.md)", "g→other.md"},
	}
	for name, c := range cases {
		if got := strings.Join(linksOf(renderRows(c.src+def, 60)), "|"); got != c.want {
			t.Errorf("%s: links = %q, want %q", name, got, c.want)
		}
	}
}

// TestRenderMarkdown_ReferenceText pins what is READ: brackets go from a
// link and stay on everything that only looks like one.
func TestRenderMarkdown_ReferenceText(t *testing.T) {
	const def = "\n\n[g]: g.md\n"
	for src, want := range map[string]string{
		"a [b][g] c [g][] d [g] e": "a b c g d g e",
		"![alt][g]":                "▣ alt",
		"[sic] and [b][nope]":      "[sic] and [b][nope]",
		"[g][nope]":                "[g][nope]", // a broken link shows as broken
		"arr[i][j] `[g]` \\[g]":    "arr[i][j] [g] [g]",
		"- [ ] todo":               "• [ ] todo",
		"note[^1]":                 "note[^1]",
	} {
		if got := docText(renderRows(src+def, 60)); got != want {
			t.Errorf("%q reads %q, want %q", src, got, want)
		}
	}
}

// TestRenderMarkdown_TableColumnsFitReferences pins that a column is sized
// to the link's text, not to the brackets and label behind it.
func TestRenderMarkdown_TableColumnsFitReferences(t *testing.T) {
	rows := renderRows("| a |\n|---|\n| [xy][long-label] |\n\n[long-label]: x.md", 60)
	if got := docText(rows); !strings.Contains(got, "│ xy │") {
		t.Errorf("table = %q, want a two-cell column", got)
	}
}

// TestRenderMarkdown_WhereDefinitionsCount pins that the block walk, not a
// search for "]:", decides: found in a quote and under a list, first one
// wins, and nothing inside code, front matter or a paragraph counts.
func TestRenderMarkdown_WhereDefinitionsCount(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"in a quote":    {"[g]\n\n> [g]: q.md", "g→q.md"},
		"under a list":  {"- [g]\n\n  [g]: l.md", "g→l.md"},
		"first wins":    {"[g]\n\n[g]: 1.md\n[G]: 2.md", "g→1.md"},
		"fence":         {"[g]\n\n```\n[g]: f.md\n```", ""},
		"indented code": {"[g]\n\n    [g]: i.md", ""},
		"front matter":  {"---\n[g]: m.md\n---\n[g]", ""},
		"in prose":      {"text\n[g]: p.md", ""},
	} {
		if got := strings.Join(linksOf(renderRows(c.src, 60)), "|"); got != c.want {
			t.Errorf("%s: links = %q, want %q", name, got, c.want)
		}
	}
}

// TestRenderMarkdown_DefinitionsAreNotDrawn pins that a definition leaves
// no trace, no doubled blank line included, while the blocks around it and
// their source lines are untouched.
func TestRenderMarkdown_DefinitionsAreNotDrawn(t *testing.T) {
	rows := renderRows("one\n\n[a]: a.md\n[b]: b.md\n  'B'\n\ntwo\n\n[//]: # (a comment)", 60)
	if got := docText(rows); got != "one|two" || len(rows) != 3 {
		t.Errorf("rows = %q (%d), want one, a blank, two", got, len(rows))
	}
	if rows[2].Src != 6 {
		t.Errorf("\"two\" names source line %d, want 6", rows[2].Src)
	}
	// nil would send the viewer back to the source view.
	if rows := renderRows("[a]: a.md", 60); rows == nil || len(rows) != 0 {
		t.Errorf("a file of definitions gave %#v, want an empty document", rows)
	}
}

// TestMDLinkDef pins the grammar of a definition. A false match hides a
// line of the document, so the refusals matter most.
func TestMDLinkDef(t *testing.T) {
	for src, want := range map[string]struct {
		label, dest string
		n           int
	}{
		"[a]: x.md":                 {"a", "x.md", 1},
		"   [A  b]:x.md":            {"a b", "x.md", 1},
		"[a]: <x y.md> 'T'":         {"a", "x y.md", 1},
		"[a]: x.md (T)":             {"a", "x.md", 1},
		`[a\]]: x\_y.md`:            {`a\]`, "x_y.md", 1},
		"[a]:\n  x.md":              {"a", "x.md", 2},
		"[a]: x.md\n   \"T\"":       {"a", "x.md", 2},
		"[a]:\nx.md\n'T'":           {"a", "x.md", 3},
		"[a]: x.md\n\"T\" and more": {"a", "x.md", 1},
		"[//]: <> (text)":           {"//", "", 1},
		"[Note]: read this":         {},
		"[a]: x.md \"T\" more":      {},
		"[a]: x.md \"T":             {},
		"[a]: <x.md":                {},
		"[a]: <x>y":                 {},
		"[a]:":                      {},
		"[a]:\n":                    {},
		"[TODO]:\n- item":           {},
		"[TODO]:\n```":              {},
		"[Title]:\n---":             {},
		"[]: x.md":                  {},
		"[^1]: footnote":            {},
		"[a] : x.md":                {},
		"[a[b]]: x.md":              {},
		"    [a]: x.md":             {},
		"see [a]: x.md":             {},
		"":                          {},
	} {
		label, dest, n := mdLinkDef(strings.Split(src, "\n"), 0)
		if n != want.n || n > 0 && (label != want.label || dest != want.dest) {
			t.Errorf("mdLinkDef(%q) = %q, %q, %d; want %+v", src, label, dest, n, want)
		}
	}
}

// TestParseRefAt_NoTable pins that a line without a document (the hover
// tooltip's) reads brackets as brackets.
func TestParseRefAt_NoTable(t *testing.T) {
	if _, _, _, ok := parseRefAt([]rune("[a][b]"), 0, nil); ok {
		t.Error("a reference resolved without definitions")
	}
	if got := MarkdownInlineText("see [a][b] and [c]"); got != "see [a][b] and [c]" {
		t.Errorf("tooltip text = %q, want it unchanged", got)
	}
}

// FuzzRenderMarkdown feeds the renderer arbitrary documents (N-138): it
// must not panic, and what it reports must point inside what it drew.
func FuzzRenderMarkdown(f *testing.F) {
	f.Add("[a][b] [c] ![d][]\n\n[b]: x.md\n[c]:\n<y z>\n'T'\n")
	f.Add("> [a]\n> > <a name=\"x\"></a>\n\n- [b]\n\n  [a]: u\n")
	f.Add("| [a] |\n|---|\n| <a id=x>y</a> |\n\n[a]: <> (c)\n")
	f.Add("!!! tip\n\t[a]\n\n    ??? \"\"\n        [a]: x\n!!! note \"\"\n")
	f.Add("# <a name='q'></a>\n\n[]: x\n[\\]: y\n<a name=\"")
	f.Add("<a href=x><img src=a.png\nalt='b &#10; c'></a> <img src=\"\"> <img id=d src='e")
	f.Add("<div align=center id='a\"b'><p align=\"right\">\n\n[c]\n    [c]: d</p></div>\n---\n<center></center>")
	f.Add("<a href=x>a<br><br>b  \nc</a> <kbd>`</kbd>`</kbd>\n<h4 id='d'><em>e</h4>\n[f  \ng](h  \n'i')")
	f.Add("https://a.dev/&amp;b&copy;&nbsp;c <http://a&lt;b> [&#91;d](e&amp;\\&f) &#27;&shy;\n![&nbsp;](g&#32;h)\n\n[i&amp;]: &j;")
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
	})
}
