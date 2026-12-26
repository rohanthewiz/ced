// =============================================================================
// File: internal/search/rewrite_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package search

import (
	"path/filepath"
	"strings"
	"testing"
)

// to is a Step's replacement as the pointer the JSON decoder produces.
func to(s string) *string { return &s }

// mustRewriter compiles steps or fails the test.
func mustRewriter(t *testing.T, steps ...Step) *Rewriter {
	t.Helper()
	rw, err := NewRewriter(steps)
	if err != nil {
		t.Fatalf("NewRewriter: %v", err)
	}
	return rw
}

// TestRewriter_Line pins what one line becomes: groups, step order, the
// strict defaults, each option, and a replacement that adds lines.
func TestRewriter_Line(t *testing.T) {
	cases := []struct {
		name     string
		steps    []Step
		in, want string
	}{
		{"every hit on the line", []Step{{Find: `get_(\w+)`, Replace: to("Get$1")}},
			"get_a(get_b)", "Geta(Getb)"},
		{"a later step sees the earlier one's output",
			[]Step{{Find: "a", Replace: to("b")}, {Find: "b", Replace: to("c")}}, "ab", "cc"},
		{"case-sensitive by default", []Step{{Find: "id", Replace: to("x")}}, "id ID", "x ID"},
		{"ignoreCase", []Step{{Find: "id", Replace: to("x"), IgnoreCase: true}}, "id ID", "x x"},
		{"word", []Step{{Find: "id", Replace: to("x"), Word: true}}, "id idle", "x idle"},
		{"literal takes both sides as text",
			[]Step{{Find: "a.c", Replace: to("$1"), Literal: true}}, "abc a.c", "abc $1"},
		{"empty replacement deletes", []Step{{Find: `\s+$`, Replace: to("")}}, "x  ", "x"},
		{"anchors hold per line after a step adds one",
			[]Step{{Find: ";", Replace: to("\n")}, {Find: `^(\w)`, Replace: to("- $1")}},
			"a;b", "- a\n- b"},
		{"non-ASCII", []Step{{Find: "é", Replace: to("e"), Literal: true}}, "né été", "ne ete"},
		{"no hit leaves the line alone", []Step{{Find: "zzz", Replace: to("y")}}, "abc", "abc"},
	}
	for _, c := range cases {
		if got := mustRewriter(t, c.steps...).Line(c.in); got != c.want {
			t.Errorf("%s: %q became %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestNewRewriter_RefusesMistakes: a step that would silently match
// nothing, or delete text nobody asked it to, fails at compile and the
// message names the step.
func TestNewRewriter_RefusesMistakes(t *testing.T) {
	ok := Step{Find: "a", Replace: to("b")}
	cases := []struct {
		name  string
		steps []Step
		want  []string
	}{
		{"no steps", nil, []string{"no steps"}},
		{"empty find", []Step{ok, {Replace: to("x")}}, []string{"step 2", "empty"}},
		{"missing replace", []Step{{Find: "a"}}, []string{"step 1", "missing"}},
		{"line break in find", []Step{{Find: "a\nb", Replace: to("")}}, []string{"per line"}},
		{"bad regex", []Step{{Find: "(a", Replace: to("")}}, []string{"bad regex", "missing closing )"}},
		{"glued group", []Step{{Find: `(\w)`, Replace: to("$1_x")}}, []string{`"$1_x"`, "${1}x"}},
		{"no such number", []Step{{Find: `(\w)`, Replace: to("$2")}}, []string{`"$2"`}},
		{"no such name", []Step{{Find: `(?P<a>\w)`, Replace: to("${b}")}}, []string{`"${b}"`}},
	}
	for _, c := range cases {
		_, err := NewRewriter(c.steps)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: error %q does not say %q", c.name, err, w)
			}
		}
	}
	// The references that DO resolve, and dollars that aren't references.
	for _, tmpl := range []string{"$0", "${1}_x", "${a}", "$a", "$$5", "cost $", ""} {
		if _, err := NewRewriter([]Step{{Find: `(?P<a>\w)`, Replace: &tmpl}}); err != nil {
			t.Errorf("template %q refused: %v", tmpl, err)
		}
	}
	// A literal step has no groups, so its dollars are never references.
	if _, err := NewRewriter([]Step{{Find: "a", Replace: to("$9"), Literal: true}}); err != nil {
		t.Errorf("literal step's $9 refused: %v", err)
	}
}

// TestRewrite_ListsChangedLinesInOrder: one Change per line that differs,
// by path then line; binary and missing files are skipped.
func TestRewrite_ListsChangedLinesInOrder(t *testing.T) {
	root, _ := seedTree(t, map[string]string{
		"b.go": "old\nkeep\nold old\n", "a.go": "old\n", "bin": "old\x00", "none.go": "keep\n",
	})
	rw := mustRewriter(t, Step{Find: "old", Replace: to("new")})
	got, truncated := Rewrite(root, []string{"none.go", "b.go", "gone.go", "bin", "a.go"}, rw, RewriteOptions{})
	want := []Change{
		{filepath.Join(root, "a.go"), 0, "old", "new"},
		{filepath.Join(root, "b.go"), 0, "old", "new"},
		{filepath.Join(root, "b.go"), 2, "old old", "new new"},
	}
	if truncated || len(got) != len(want) {
		t.Fatalf("got %+v (truncated %v), want %+v", got, truncated, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("change %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestRewrite_ReadsTheUnsavedBuffer: the edit lands in the buffer, so its
// lines are the ones to number and quote — not the file's.
func TestRewrite_ReadsTheUnsavedBuffer(t *testing.T) {
	root, paths := seedTree(t, map[string]string{"a.go": "old\n"})
	rw := mustRewriter(t, Step{Find: "old", Replace: to("new")})
	got, _ := Rewrite(root, paths, rw, RewriteOptions{
		Buffers: map[string]string{filepath.Join(root, "a.go"): "typed\nold!\n"},
	})
	if len(got) != 1 || got[0].Line != 1 || got[0].Before != "old!" {
		t.Fatalf("got %+v, want the buffer's line 1", got)
	}
}

// TestRewrite_LimitIsReported: a cut answer must say it was cut.
func TestRewrite_LimitIsReported(t *testing.T) {
	root, paths := seedTree(t, map[string]string{"a.go": strings.Repeat("old\n", 5)})
	rw := mustRewriter(t, Step{Find: "old", Replace: to("new")})
	if got, truncated := Rewrite(root, paths, rw, RewriteOptions{Limit: 3}); len(got) != 3 || !truncated {
		t.Fatalf("got %d changes, truncated %v; want 3, true", len(got), truncated)
	}
	if got, truncated := Rewrite(root, paths, nil, RewriteOptions{}); got != nil || truncated {
		t.Fatalf("a nil rewriter answered %v, %v", got, truncated)
	}
}
