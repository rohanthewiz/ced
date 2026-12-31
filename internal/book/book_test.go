// =============================================================================
// File: internal/book/book_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// write lays files out under a temp folder, "path" → content.
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// outline renders a book as "part|title|path" lines.
func outline(t *testing.T, dir string) []string {
	t.Helper()
	b, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var out []string
	for i, p := range b.Pages {
		if b.PageIndex(p.Path) != i {
			t.Errorf("PageIndex(%s) = %d, want %d", p.Path, b.PageIndex(p.Path), i)
		}
		rel, _ := filepath.Rel(dir, p.Path)
		out = append(out, p.Part+"|"+p.Title+"|"+filepath.ToSlash(rel))
	}
	return out
}

// want compares an outline.
func want(t *testing.T, got []string, lines ...string) {
	t.Helper()
	if !reflect.DeepEqual(got, lines) {
		t.Errorf("got:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(lines, "\n  "))
	}
}

// TestLoad_ContentsListOrdersTheBook pins the README form: list entries in
// order under their bold parts with their numbers, prose links ignored,
// links out of the folder ignored, spaces written either way, and an
// unlisted page kept at the end.
func TestLoad_ContentsListOrdersTheBook(t *testing.T) {
	dir := write(t, map[string]string{
		"book/README.md": "# The *Book*\n\nStart with [the end](z.md) or the [manual](../MANUAL.md).\n\n" +
			"```md\n1. [not this](extra.md)\n```\n\n## Contents\n\n**Part One: Why**\n\n1. [First `one`](z.md)\n2. [Second](a%20b.md#top): the hard part\n\n" +
			"**Part Two**\n\n3. [Third](sub/c.md)\n4. [Gone](missing.md)\n5. [Manual](../MANUAL.md)\n6. [Web](https://x.org/a.md)\n7. [Fourth](<c (d).md#x> \"t\"), last\n8. [Open](<z.md)\n\n[Appendix](<appendix.md>)\n",
		"book/z.md": "", "book/c (d).md": "", "book/a b.md": "", "book/sub/c.md": "", "book/appendix.md": "",
		"book/extra.md": "# Extra page\n", "MANUAL.md": "",
	})
	want(t, outline(t, filepath.Join(dir, "book")),
		"|The Book|README.md",
		"Part One: Why|1. First one|z.md",
		"Part One: Why|2. Second|a b.md",
		"Part Two|3. Third|sub/c.md",
		"Part Two|7. Fourth|c (d).md",
		"|Appendix|appendix.md",
		"|Extra page|extra.md")
}

// TestLoad_FileNamesOrderTheRest pins the folder with no contents list:
// numbers as numbers, titles from the first heading or the name, subfolders
// last under their own name, and tools' folders skipped.
func TestLoad_FileNamesOrderTheRest(t *testing.T) {
	dir := write(t, map[string]string{
		"10-ten.md": "```\n# not a title\n```\n", "2-two.md": "\ufeffTwo\n===\n", "1_one.markdown": "text\n",
		"notes.txt": "", "part/x.md": "# X", "part/index.md": "# Part cover", "other/y.md": "",
		"node_modules/dep/README.md": "# Dep", ".git/z.md": "",
	})
	want(t, outline(t, dir),
		"|1 one|1_one.markdown",
		"|Two|2-two.md",
		"|10 ten|10-ten.md",
		"other|y|other/y.md",
		"part|Part cover|part/index.md",
		"part|X|part/x.md")
}

// TestLoad_HeadingTagsAreTitles: a cover that centres its title can only do it with
// a tag, and the title is that all the same, not the first heading after it.
func TestLoad_HeadingTagsAreTitles(t *testing.T) {
	dir := write(t, map[string]string{
		"README.md": "<div align=\"center\"><h1 class=\"x\">My <b>Book</b></h1></div>\n\n## Install\n",
		"1.md":      "<h2 align=\"center\">\n  <img src=\"a.png\" alt=\"Logo\">\n  One<br>and\n  a half\n</h2>\n\n# Later\n",
		"2.md":      "<h1><img src=\"a.png\" alt=\"Logo\"></h1>\n\n# Two\n",
		"3.md":      "<h1>never closed\n\n# Three</h1>\n",
		"4.md":      "<h1>a</h2>\n# Four\n",
	})
	want(t, outline(t, dir), "|My Book|README.md", "|One and a half|1.md", "|Two|2.md", "|Three|3.md", "|Four|4.md")
}

// TestLoad_CommentsAreNotRead pins that a commented-out chapter is out of
// the list, that a comment above the title doesn't hide it, and that one
// left open, or shown in a code span, hides nothing.
func TestLoad_CommentsAreNotRead(t *testing.T) {
	dir := write(t, map[string]string{
		"README.md": "<!-- Generated.\n# Not this -->\n\n# Title <!-- omit -->\n\nHide with `<!--`.\n\n" +
			"- [B](b.md)<!-- - [X](a.md) -->\n<!--\n- [C first](c.md)\n-->\n- [A](a.md)\n<!-- never closed\n- [C](c.md)\n",
		"a.md": "", "b.md": "", "c.md": "",
	})
	want(t, outline(t, dir), "|Title|README.md", "|B|b.md", "|A|a.md", "|C|c.md")
}

// TestProseLines_FenceClosesOnABareMark pins that "```go" inside a fence is
// a line of it, not its end.
func TestProseLines_FenceClosesOnABareMark(t *testing.T) {
	got := proseLines([]string{"```md", "```go", "x", "```", "y", "~~~", "```", "z"})
	if want := []string{"", "", "", "", "y", "", "", ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestLoad_SummaryIsTheListNotAPage pins mdBook's layout.
func TestLoad_SummaryIsTheListNotAPage(t *testing.T) {
	dir := write(t, map[string]string{
		"SUMMARY.md": "# Summary\n\n[Intro](README.md)\n\n- [B](b.md)\n  - [A](a.md)\n",
		"README.md":  "# Welcome\n", "a.md": "", "b.md": "",
	})
	want(t, outline(t, dir), "|Welcome|README.md", "|B|b.md", "|A|a.md")
}

// TestLoad_ALonePartIsDropped pins that "## Contents" over one plain list
// is not repeated as a part.
func TestLoad_ALonePartIsDropped(t *testing.T) {
	dir := write(t, map[string]string{"README.md": "# T\n\n## Contents\n\n- [A](a.md)\n", "a.md": ""})
	want(t, outline(t, dir), "|T|README.md", "|A|a.md")
}

// TestLoad_Refusals pins the errors: no markdown, not a folder, not there.
func TestLoad_Refusals(t *testing.T) {
	dir := write(t, map[string]string{"a.txt": "", "sub/b.txt": ""})
	if _, err := Load(dir); !errors.Is(err, ErrNoPages) {
		t.Errorf("no markdown: %v", err)
	}
	if _, err := Load(filepath.Join(dir, "a.txt")); err == nil {
		t.Error("a file is not a book")
	}
	if _, err := Load(filepath.Join(dir, "nope")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing folder: %v", err)
	}
	if HasPages(dir) || HasPages(filepath.Join(dir, "nope")) {
		t.Error("HasPages said yes")
	}
	if (*Book)(nil).PageIndex("x") != -1 {
		t.Error("a nil book has no pages")
	}
}

// TestLoad_CapIsReported pins that a cut book says so.
func TestLoad_CapIsReported(t *testing.T) {
	files := map[string]string{}
	for i := 0; i < MaxPages+5; i++ {
		files[fmt.Sprintf("%d.md", i)] = ""
	}
	dir := write(t, files)
	b, err := Load(dir)
	if err != nil || len(b.Pages) != MaxPages || !b.Truncated {
		t.Fatalf("pages = %d, truncated = %v, err = %v", len(b.Pages), b.Truncated, err)
	}
	if !HasPages(dir) {
		t.Error("HasPages said no")
	}
}

// TestPlainText: a title reads as it does on its page.
func TestPlainText(t *testing.T) {
	for in, want := range map[string]string{
		"**Setup** and *use* of ~~it~~":       "Setup and use of it",
		"[The `x` flag](x.md)":                "The x flag",
		"Q&amp;A: a &lt; b":                   "Q&A: a < b",
		"The&nbsp;end &ast;":                  "The end *",
		"The `&nbsp;` in `__init__`":          "The &nbsp; in __init__",
		"R&D; &nothing;":                      "R&D; &nothing;",
		"my_file \\[1\\] <a id=\"x\"></a>end": "my_file [1] end",
	} {
		if got := plainText(in); got != want {
			t.Errorf("plainText(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestNaturalLess pins the ordering's corners.
func TestNaturalLess(t *testing.T) {
	sorted := []string{"1-a", "02-b", "2-c", "10-a", "a", "A2", "a10", "b"}
	for i := range sorted {
		for j := range sorted {
			if got := naturalLess(sorted[i], sorted[j]); got != (i < j) {
				t.Errorf("naturalLess(%q, %q) = %v", sorted[i], sorted[j], got)
			}
		}
	}
}

// FuzzReadContents checks that no index page panics the reader or yields an
// entry that is not a local markdown path.
func FuzzReadContents(f *testing.F) {
	f.Add("**P**\n1. [A](a.md)\n[B](<b.md> \"t\")\n```\n- [C](c.md)\n")
	f.Add("<!-->\n<!--->`<!--`<!-- a\n--> - [A](a.md) <!--\n")
	f.Fuzz(func(t *testing.T, src string) {
		p := filepath.Join(t.TempDir(), "README.md")
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, e := range readContents(p) {
			if !IsPage(e.dest) || strings.HasPrefix(e.dest, "/") {
				t.Errorf("entry %+v", e)
			}
		}
		pageTitle(p)
	})
}

// TestBook_OrderFiles pins what a caller has to watch: the list that isn't a
// page, and an mkdocs.yml that says nothing about the folder yet.
func TestBook_OrderFiles(t *testing.T) {
	root := write(t, map[string]string{
		"docs/README.md": "# T\n", "docs/SUMMARY.md": "- [a](a.md)\n", "docs/a.md": "",
		"docs/mkdocs.yaml": "nav:\n  - other.md\n", "mkdocs.yml": "site_name: x\n", ".git/HEAD": "",
	})
	b, err := Load(filepath.Join(root, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range b.OrderFiles() {
		rel, _ := filepath.Rel(root, p)
		got = append(got, filepath.ToSlash(rel))
	}
	if s := strings.Join(got, " "); s != "docs docs/README.md docs/SUMMARY.md docs/mkdocs.yaml mkdocs.yml" {
		t.Errorf("OrderFiles = %s", s)
	}
}
