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
// the skill describes, folds and all.
func TestCheck_CleanBook(t *testing.T) {
	got, n := run(t, map[string]string{
		"README.md": "# Book\n\n**Part One**\n\n1. [One](1.md)\n\n**Part Two**\n\n2. [Two](2.md#x)\n",
		"1.md":      "# 1. One\n\n<details>\n<summary>Answers</summary>\n\n```sh\nls\n```\n\n</details>\n\n[web](https://x.org/a.md)\n",
		"2.md":      "# 2. Two\n",
	})
	want := "Book — 3 pages\n    1  Book  (README.md)\n  [Part One]\n    2  1. One  (1.md)\n  [Part Two]\n    3  2. Two  (2.md)\n"
	if got != want || n != 0 {
		t.Errorf("%d to fix:\n%s", n, got)
	}
}

// TestCheck_Findings pins each finding, and which list it goes in.
func TestCheck_Findings(t *testing.T) {
	got, n := run(t, map[string]string{
		"README.md": "# Book\n\n- [One](1.md)\n- **[Two](2.md)**\n- [Gone](gone.md)\n- [Spaced](<a b.md>)\n",
		"1.md": "# One\n\n<!-- note -->\n\n!!! tip\n    x\n\n```\n[not a link](nope.md)\n" + strings.Repeat("x", 84) + "\n```\n\n" +
			"| a | b |\n|---|---|\n| " + strings.Repeat("word ", 20) + "| " + strings.Repeat("word ", 20) + "|\n",
		"2.md": "# Two\n", "3.md": "# Three\n", "a b.md": "# Spaced\n",
	})
	fix, look, ok := strings.Cut(got, "\nLook at (3):")
	if !ok || n != 4 {
		t.Fatalf("%d to fix:\n%s", n, got)
	}
	for _, s := range []string{"README.md:5: links to gone.md", "1.md:3: shown as typed: <!--", "1.md:5: shown as typed: !!! tip", "3.md: not in its folder's contents list"} {
		if !strings.Contains(fix, s) {
			t.Errorf("Fix lacks %q:\n%s", s, got)
		}
	}
	for _, s := range []string{"README.md:4: not read as a contents entry", "1.md:10: code line of 84", "1.md:15: table row too wide"} {
		if !strings.Contains(look, s) {
			t.Errorf("Look at lacks %q:\n%s", s, got)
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
	if n != 2 || !strings.Contains(got, "SUMMARY.md:3: links to gone.md") || !strings.Contains(got, "sub/c.md: not in") {
		t.Errorf("%d to fix:\n%s", n, got)
	}
}

// TestCheck_NotABook pins the refusal.
func TestCheck_NotABook(t *testing.T) {
	if _, err := check(&strings.Builder{}, t.TempDir()); err == nil {
		t.Error("an empty folder is not a book")
	}
}
