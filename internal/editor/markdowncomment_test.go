// =============================================================================
// File: internal/editor/markdowncomment_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"slices"
	"strings"
	"testing"
)

// TestRenderMarkdown_CommentsAreHidden pins which comments vanish and what
// is left of the text around them.
func TestRenderMarkdown_CommentsAreHidden(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"above the title, with its blank line", "<!-- Generated. -->\n\n# T", []string{"T", strings.Repeat("━", 24)}},
		{"several lines, blank ones too", "a\n\n<!-- one\n\n# two\n-->\n\nb", []string{"a", "", "b"}},
		{"two on a line, then one more", "<!-- a --> <!-- b\nc --><!---->\nx", []string{"x"}},
		{"ends the paragraph above", "a\n<!-- c -->\nb", []string{"a", "b"}},
		{"inside a sentence", "a <!-- x --> b<!-- y -->, c", []string{"a b, c"}},
		{"over a line break of a paragraph", "a <!-- x\ny --> b", []string{"a b"}},
		{"before a sentence", "a\n<!-- x --> b", []string{"a b"}},
		{"in a list item", "- a <!-- x -->\n- b", []string{"• a", "• b"}},
		{"in a quote", "> <!-- x -->\n> a", []string{"▎ a"}},
		{"in a table", "| a |\n| --- |\n| b <!-- x --> |", []string{"│ a  │", "├────┤", "│ b  │"}},
		{"the short forms", "a <!--> b <!---> c", []string{"a b c"}},
	} {
		got := renderMD(c.src, 24)
		if !slices.Equal(slices.DeleteFunc(got, func(s string) bool { return s == "" && !slices.Contains(c.want, "") }), c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestRenderMarkdown_NotAComment pins what stays as written: a mark that is
// never closed, and the same characters inside code.
func TestRenderMarkdown_NotAComment(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"unclosed", "<!-- a\n\nstill here", "still here"},
		{"unclosed, the mark itself", "<!-- a", "<!-- a"},
		{"a code span", "write `<!-- x -->`", "write <!-- x -->"},
		{"a fence", "```\n<!-- x -->\n```", " <!-- x -->"},
		{"indented code", "    <!-- x -->", " <!-- x -->"},
		{"escaped", `\<!-- x -->`, "<!-- x -->"},
	} {
		if rows := renderMD(c.src, 40); !hasRow(rows, c.want) {
			t.Errorf("%s: %q has no row %q", c.name, rows, c.want)
		}
	}
}

// TestRenderMarkdown_CommentedHeadingSlug pins that a heading with a comment
// behind it keeps the anchor it would have without: "<!-- omit in toc -->"
// is a note to the tool that builds the list linking there.
func TestRenderMarkdown_CommentedHeadingSlug(t *testing.T) {
	rows := renderRows("## Set up <!-- omit in toc -->", 40)
	if rows[0].Anchor != "set-up" {
		t.Errorf("anchor = %q", rows[0].Anchor)
	}
}

// TestMDFoldAt_IgnoresCommentedTags pins that a closing tag in a comment
// doesn't close the block.
func TestMDFoldAt_IgnoresCommentedTags(t *testing.T) {
	lines := strings.Split("<details>\n<summary>s</summary>\n<!--\n</details>\n-->\nbody\n</details>", "\n")
	if f, ok := mdFoldAt(lines, 0); !ok || f.end != 6 {
		t.Errorf("fold = %+v, %v", f, ok)
	}
}

// TestMDCommentAt_IsBounded pins that the search for a closing mark gives up.
func TestMDCommentAt_IsBounded(t *testing.T) {
	lines := append([]string{"<!--"}, make([]string, mdMaxCommentLines+5)...)
	lines[len(lines)-1] = "-->"
	if _, ok := mdCommentAt(lines, 0); ok {
		t.Error("found a closing mark past the bound")
	}
}
