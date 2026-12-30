// =============================================================================
// File: internal/editor/markdownfold_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"strings"
	"testing"

	"github.com/rohanthewiz/ced/internal/theme"
)

// foldText renders src and joins the rows' text, trailing blanks trimmed.
func foldText(src string, toggled map[int]bool) string {
	var out []string
	for _, r := range renderMarkdownFolds(strings.Split(src, "\n"), 60, theme.Default(), toggled) {
		out = append(out, strings.TrimRight(string(r.Runes), " "))
	}
	return strings.Join(out, "\n")
}

const foldSrc = "before\n<details>\n<summary>The <b>answers</b></summary>\n\n```sh\nls </details>\n</details>\n```\n\n# Inside\n\n</details>\nafter"

// TestFold_ClosedHidesTheBodyOnly pins the closed form: the summary, then
// what follows the block, and a closing tag inside a code fence ignored.
func TestFold_ClosedHidesTheBodyOnly(t *testing.T) {
	got := foldText(foldSrc, nil)
	if !strings.Contains(got, "▸ The") || !strings.Contains(got, "before") || !strings.Contains(got, "after") {
		t.Errorf("closed fold:\n%s", got)
	}
	for _, s := range []string{"Inside", "ls", "details", "summary"} {
		if strings.Contains(got, s) {
			t.Errorf("closed fold shows %q:\n%s", s, got)
		}
	}
}

// TestFold_OpenShowsMarkdown pins the open form: the body as markdown, no
// closing tag left behind.
func TestFold_OpenShowsMarkdown(t *testing.T) {
	got := foldText(foldSrc, map[int]bool{1: true})
	if !strings.Contains(got, "▾ The") || !strings.Contains(got, "ls </details>") || !strings.Contains(got, "Inside\n━") {
		t.Errorf("open fold:\n%s", got)
	}
	if strings.Contains(got, "\n</details>\nafter") {
		t.Errorf("the closing tag was drawn:\n%s", got)
	}
}

// TestFold_AuthorsOpenAndNesting pins <details open>, which starts open and
// toggles closed, and a fold inside a fold.
func TestFold_AuthorsOpenAndNesting(t *testing.T) {
	src := "<details open><summary>Out</summary>\none\n\n<details>\n<summary>In</summary>\ntwo\n</details>\n\nthree\n</details>\nend"
	got := foldText(src, nil)
	if !strings.Contains(got, "▾ Out") || !strings.Contains(got, "▸ In") || strings.Contains(got, "two") || !strings.Contains(got, "three") {
		t.Errorf("nested:\n%s", got)
	}
	got = foldText(src, map[int]bool{0: true})
	if !strings.Contains(got, "▸ Out") || strings.Contains(got, "three") || !strings.Contains(got, "end") {
		t.Errorf("closed by the reader:\n%s", got)
	}
}

// TestFold_MalformedIsDrawnAsWritten pins the strictness: text must never
// vanish behind a tag that isn't a whole block.
func TestFold_MalformedIsDrawnAsWritten(t *testing.T) {
	for _, src := range []string{
		"<details>\n<summary>S</summary>\nbody, never closed",
		"<details>\n<summary>S\nbody\n</details>",
		"</details>\nbody",
	} {
		if got := foldText(src, nil); !strings.Contains(got, "body") || !strings.Contains(got, "details>") {
			t.Errorf("%q drew:\n%s", src, got)
		}
	}
}

// TestFold_InsideAQuote pins the sub-renderer: source lines are still the
// document's, so the toggle finds the block.
func TestFold_InsideAQuote(t *testing.T) {
	src := "x\n\n> <details>\n> <summary>S</summary>\n>\n> body\n> </details>"
	if got := foldText(src, nil); strings.Contains(got, "body") {
		t.Errorf("closed:\n%s", got)
	}
	if got := foldText(src, map[int]bool{2: true}); !strings.Contains(got, "body") {
		t.Errorf("open:\n%s", got)
	}
}

// TestToggleMDFold pins the tab's half: the summary is a link whose
// destination toggles it, rewriting the block forgets the state (what an edit
// keeps is in markdownplace_test.go), and any other destination is refused.
func TestToggleMDFold(t *testing.T) {
	tab := &Tab{Doc: &Doc{Path: "/x/a.md", Buffer: &Buffer{Lines: strings.Split(foldSrc, "\n")}}, mdView: true}
	shows := func() bool {
		for _, r := range tab.MarkdownRows(theme.Default(), 60) {
			if strings.Contains(string(r.Runes), "Inside") {
				return true
			}
		}
		return false
	}
	var dest string
	for _, r := range tab.MarkdownRows(theme.Default(), 60) {
		if len(r.Links) > 0 {
			dest = r.Links[0].Dest
		}
	}
	if dest != MDFoldPrefix+"1" || shows() {
		t.Fatalf("dest = %q, shown = %v", dest, shows())
	}
	if !tab.ToggleMDFold(dest) || !shows() {
		t.Error("the first toggle should open it")
	}
	if !tab.ToggleMDFold(dest) || shows() {
		t.Error("the second toggle should close it")
	}
	tab.ToggleMDFold(dest)
	tab.Buffer.Lines[2] = "<summary>Something else</summary>"
	tab.textChanged()
	if shows() {
		t.Error("another block in its place should start closed")
	}
	if tab.ToggleMDFold("a.md") || tab.ToggleMDFold(MDFoldPrefix+"x") {
		t.Error("not a fold's destination")
	}
}
