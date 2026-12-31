// =============================================================================
// File: internal/mermaid/label_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"slices"
	"testing"
)

// TestNewLabel decodes what a label may hold, and leaves alone what only
// looks like markup.
func TestNewLabel(t *testing.T) {
	for src, want := range map[string]string{
		"plain":                    "plain",
		"  spaces  between ":       "spaces between",
		"a<br/>b<BR>c<br />d":      "a\nb\nc\nd",
		"a <br/> b":                "a\nb",
		`a\nb`:                     "a\nb",
		"<b>bold</b> <i>it</i>":    "bold it",
		"<root>/<id>":              "<root>/<id>",
		"a &lt; b &amp;&amp; c":    "a < b && c",
		"#quot;x#quot; #35;1":      `"x" #1`,
		"R&D, #1 and &nothing;":    "R&D, #1 and &nothing;",
		"a&#x3c;b #lt; &#35; #;":   "a<b < # #;",
		"a&nbsp;&nbsp;b&#8203;c":   "a bc",
		"tab\there":                "tab here",
		"<br/>first<br/><br/>last": "first\nlast",
	} {
		rs := []rune(src)
		l := newLabel(3, rs, 0, len(rs))
		if l == nil {
			t.Errorf("%q is no label", src)
			continue
		}
		if string(l.Runes) != want {
			t.Errorf("%q reads %q, want %q", src, string(l.Runes), want)
		}
		if l.Line != 3 || len(l.Cols) != len(l.Runes) || !slices.IsSorted(l.Cols) {
			t.Errorf("%q: line %d, columns %v", src, l.Line, l.Cols)
		}
	}
	for _, src := range []string{"", "  ", "<br/>", "<b></b>"} {
		if l := newLabel(0, []rune(src), 0, len([]rune(src))); l != nil {
			t.Errorf("%q is a label: %q", src, string(l.Runes))
		}
	}
}

// TestNewLabel_Columns: each rune knows the column it was written at.
func TestNewLabel_Columns(t *testing.T) {
	src := []rune(`A["é <b>x</b><br/>&lt;y"]`)
	l := newLabel(0, src, 3, len(src)-2)
	if string(l.Runes) != "é x\n<y" || !slices.Equal(l.Cols, []int{3, 4, 8, 13, 18, 22}) {
		t.Errorf("%q at %v", string(l.Runes), l.Cols)
	}
}

// wrapped wraps a string and returns the lines.
func wrapped(s string, width int) []string {
	rs := []rune(s)
	var out []string
	for _, l := range (text{newLabel(0, rs, 0, len(rs))}).wrap(width) {
		line := ""
		for _, g := range l {
			line += string(g.r)
		}
		out = append(out, line)
	}
	return out
}

// TestWrap breaks at spaces, inside long words after punctuation, and
// otherwise where the line ends. It keeps the author's own breaks.
func TestWrap(t *testing.T) {
	for _, c := range []struct {
		text  string
		width int
		want  []string
	}{
		{"one two three", 20, []string{"one two three"}},
		{"one two three", 8, []string{"one two", "three"}},
		{"one two<br/>three", 20, []string{"one two", "three"}},
		{"internal/editor/markdown.go", 16, []string{"internal/editor/", "markdown.go"}},
		{"see internal/editor/markdown.go", 16, []string{"see internal/", "editor/markdown.", "go"}},
		{"requestDidArrive", 12, []string{"requestDid", "Arrive"}},
		{"unbreakable", 4, []string{"unbr", "eaka", "ble"}},
		{"127.0.0.1:8080 x", 14, []string{"127.0.0.1:8080", "x"}},
		{"a · b", 3, []string{"a ·", "b"}},
		{"abc", 0, []string{"a", "b", "c"}},
	} {
		if got := wrapped(c.text, c.width); !slices.Equal(got, c.want) {
			t.Errorf("%q in %d: %q, want %q", c.text, c.width, got, c.want)
		}
	}
}

// TestFloor is how far a text can be narrowed before its words suffer.
func TestFloor(t *testing.T) {
	for s, want := range map[string]int{"one three": 5, "internal/editor/markdown": 9, "supercalifragilistic": 20} {
		rs := []rune(s)
		tx := text{newLabel(0, rs, 0, len(rs))}
		if got := tx.floor(false); got != want {
			t.Errorf("%q: %d, want %d", s, got, want)
		}
		if got := tx.floor(true); got != 5 {
			t.Errorf("%q cut hard: %d", s, got)
		}
	}
}
