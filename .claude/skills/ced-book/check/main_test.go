// =============================================================================
// File: .claude/skills/ced-book/check/main_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// run writes files into a folder and returns check's report on it.
func run(t *testing.T, files map[string]string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var sb strings.Builder
	n, err := check(&sb, dir)
	if err != nil {
		t.Fatal(err)
	}
	return sb.String(), n
}

// TestCheck_CleanBook pins the outline, and silence about a book that is as
// the skill describes: folds, boxes, comments, a table that wraps.
func TestCheck_CleanBook(t *testing.T) {
	got, n := run(t, map[string]string{
		"README.md": "# Book\n\n**Part One**\n\n1. [One](1.md)\n\n**Part Two**\n\n2. [Two](2.md#x)\n",
		"1.md":      "# 1. One\n\n<details>\n<summary>Answers</summary>\n\n```sh\nls\n```\n\n</details>\n\n[web](https://x.org/a.md)\n",
		"2.md": "<!-- Generated. -->\n# 2. Two\n\n!!! tip \"T\"\n    x\n\n??? note\n    y\n\n> [!TIP]\n> z\n\n```md\n!!! shown\n```\n\n" +
			"| a | b |\n|---|---|\n| " + strings.Repeat("word ", 20) + "| " + strings.Repeat("word ", 20) + "|\n",
	})
	want := "Book — 3 pages\n    1  Book  (README.md)\n  [Part One]\n    2  1. One  (1.md)\n  [Part Two]\n    3  2. Two  (2.md)\n"
	if got != want || n != 0 {
		t.Errorf("%d to fix:\n%s", n, got)
	}
}

// TestCheck_Findings pins each finding, and which list it goes in.
func TestCheck_Findings(t *testing.T) {
	got, n := run(t, map[string]string{
		"README.md": "# Book\n\n- [One](1.md)\n- **[Two](2.md)**\n- [Gone](gone.md)\n- [Spaced](<a b.md>)\n\nAgain: [here](a%20b.md).\n",
		"1.md": "# One\n\n<!-- never closed\n\n!!! tip\nnot indented\n\n```\n[not a link](nope.md)\n" + strings.Repeat("x", 84) + "\n```\n\n" +
			"> [!NOTE] Title\n> x\n\n<h2>no end\n\n<details>\nno end\n",
		"2.md": "# Two\n", "3.md": "# Three\n", "a b.md": "# Spaced\n",
	})
	fix, look, ok := strings.Cut(got, "\nLook at (2):")
	if !ok || n != 8 {
		t.Fatalf("%d to fix:\n%s", n, got)
	}
	for _, s := range []string{"README.md:5: links to gone.md", "1.md:3: shown as typed: <!--", "1.md:5: shown as typed: !!! tip",
		"1.md:13: shown as typed: > [!NOTE] Title", "1.md:16: shown as typed: <h2>", "1.md:18: shown as typed: <details>", "2.md: in no contents list", "3.md: in no contents list"} {
		if !strings.Contains(fix, s) {
			t.Errorf("Fix lacks %q:\n%s", s, got)
		}
	}
	for _, s := range []string{"README.md:4: not read as a contents entry", "1.md:10: code line of 84"} {
		if !strings.Contains(look, s) {
			t.Errorf("Look at lacks %q:\n%s", s, got)
		}
	}
}

// TestCheck_Diagrams: one that is drawn is no finding, however long its lines
// are, and one that isn't is, with the reason.
func TestCheck_Diagrams(t *testing.T) {
	long := "A[\"" + strings.Repeat("some words ", 12) + "\"]"
	got, n := run(t, map[string]string{
		"README.md": "# Book\n\n```mermaid\nflowchart TD\n" + long + " --> B\n```\n\n```mermaid\npie\n" + long + "\n```\n\n" +
			"```mermaid\nflowchart TD\nA@{ shape: x }\n```\n\n```\n" + long + "\n```\n",
	})
	if n != 0 || !strings.Contains(got, "Look at (3):") {
		t.Fatalf("%d to fix:\n%s", n, got)
	}
	for _, s := range []string{"README.md:8: diagram shown as its source: not a kind", "README.md:13: diagram shown as its source: a statement ced doesn't know: A@{ shape: x }", "README.md:19: code line of"} {
		if !strings.Contains(got, s) {
			t.Errorf("no %q:\n%s", s, got)
		}
	}
}

// TestCheck_EachFolderByItsOwnList: a page is missing from the list of the
// folder it is in, not from the book's cover, and a folder without a list has
// nothing to be missing from. SUMMARY.md is checked though it is no page.
func TestCheck_EachFolderByItsOwnList(t *testing.T) {
	got, n := run(t, map[string]string{
		"SUMMARY.md": "- [One](1.md)\n- [Two](2.md)\n- [Gone](gone.md)\n",
		"README.md":  "# Book\n", "1.md": "# One\n", "2.md": "# Two\n",
		"sub/index.md": "# Sub\n\n- [A](a.md)\n- [B](b.md)\n",
		"sub/a.md":     "# A\n", "sub/b.md": "# B\n", "sub/c.md": "# C\n",
		"loose/x.md": "# X\n", "loose/y.md": "# Y\n",
	})
	if n != 2 || !strings.Contains(got, "SUMMARY.md:3: links to gone.md") || !strings.Contains(got, "sub/c.md: in no") {
		t.Errorf("%d to fix:\n%s", n, got)
	}
}

// TestCheck_OrderedByANav pins a site: the nav's order, no complaint about an
// index page whose links open no entries, and one about a page left out.
func TestCheck_OrderedByANav(t *testing.T) {
	got, n := run(t, map[string]string{
		"mkdocs.yml": "docs_dir: .\nnav:\n  - Home: index.md\n  - Use:\n      - B: b.md\n      - A: a.md\n",
		"index.md":   "# Site\n\n- **[A](a.md)**\n- **[C](c.md)**\n", "a.md": "", "b.md": "", "c.md": "",
	})
	if !strings.Contains(got, "    2  B  (b.md)\n    3  A  (a.md)\n    4  c  (c.md)") || n != 1 || !strings.Contains(got, "c.md: in no contents list") {
		t.Errorf("%d to fix:\n%s", n, got)
	}
	if strings.Contains(got, "index.md:3") || !strings.Contains(got, "index.md:4: not read as a contents entry") {
		t.Errorf("only the link to the page left out matters:\n%s", got)
	}
}

// TestCheck_NotABook pins the refusal.
func TestCheck_NotABook(t *testing.T) {
	if _, err := check(&strings.Builder{}, t.TempDir()); err == nil {
		t.Error("an empty folder is not a book")
	}
}
