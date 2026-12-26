// =============================================================================
// File: .claude/skills/ced-book/check/main.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Command check prints how ced's book mode will read a folder, then what in
// it needs fixing (a dead link, a page out of the list, markup shown as
// typed) and what is only worth a look (wide code and tables):
//
//	go -C <ced checkout> run ./.claude/skills/ced-book/check <book folder>
//
// It calls the real loader (internal/book) and the real preview renderer
// (internal/editor), which is why it lives in this module: a copy of their
// rules would be wrong the first time one of them changed. Being under a dot
// folder keeps it out of ./... and so out of ced's own build and tests; run
// its tests by naming the package.
//
// Exit status: 0 nothing to fix, 1 something to fix, 2 not a readable book.
package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rohanthewiz/ced/internal/book"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/theme"
)

// width is the text column of a page on a wide window (bookMeasure in
// internal/app/book.go), and codeWidth what a code line has of it.
const (
	width     = 84
	codeWidth = width - 1
)

var (
	// linkRe captures a link's destination without its #fragment, from either
	// spelling: (<with spaces.md>) or (plain.md "title").
	linkRe  = regexp.MustCompile(`\]\(\s*(?:<([^>#]+)[^>]*>|([^)<>#\s]+))[^)]*\)`)
	fenceRe = regexp.MustCompile("^\\s*(```|~~~)")
	// rawRe is markup the preview has no drawing for and shows as typed.
	rawRe = regexp.MustCompile(`^\s*(!!!|\?\?\?\+?)\s|^>\s*\[!\w+\]|^<!--|^\s*</?details|^\s*<summary`)
	// buriedRe is a list item or table row with a page link that does not
	// open it, which the contents list passes over: "- **[A](a.md)**".
	buriedRe = regexp.MustCompile(`^\s*(?:(?:[-*+]|\d+[.)])\s+[^\[\s]|\|).*\]\([^)]*\.(?:md|markdown)[)#]`)
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: check <book folder>")
		os.Exit(2)
	}
	dir, err := filepath.Abs(os.Args[1])
	if err == nil {
		var n int
		if n, err = check(os.Stdout, dir); err == nil {
			if n > 0 {
				os.Exit(1)
			}
			return
		}
	}
	fmt.Fprintln(os.Stderr, "check:", err)
	os.Exit(2)
}

// report collects the findings of one run.
type report struct{ fix, look []finding }

// finding is one line of the report; line 0 is about the whole page.
type finding struct {
	page string
	line int
	text string
}

// print writes a list in page order, as the reader would meet it. The lists
// are built page by page, so a stable sort by line within a page is enough.
func (r *report) print(w io.Writer, title string, list []finding) {
	if len(list) == 0 {
		return
	}
	sort.SliceStable(list, func(i, j int) bool {
		return list[i].page == list[j].page && list[i].line < list[j].line
	})
	fmt.Fprintf(w, "\n%s (%d):\n", title, len(list))
	for _, f := range list {
		at := f.page
		if f.line > 0 {
			at = fmt.Sprintf("%s:%d", f.page, f.line)
		}
		fmt.Fprintf(w, "  %s: %s\n", at, f.text)
	}
}

// check writes the outline and the findings for the book at dir, and returns
// how many things need fixing.
func check(w io.Writer, dir string) (int, error) {
	b, err := book.Load(dir)
	if err != nil {
		return 0, err
	}
	rel := func(p string) string {
		if r, err := filepath.Rel(dir, p); err == nil {
			return r
		}
		return p
	}
	fmt.Fprintf(w, "%s — %d pages\n", b.Title, len(b.Pages))
	part := ""
	for i, p := range b.Pages {
		if p.Part != part {
			part = p.Part
			if part == "" {
				fmt.Fprintln(w) // back out of the parts, as the panel shows it
			} else {
				fmt.Fprintf(w, "  [%s]\n", part)
			}
		}
		fmt.Fprintf(w, "  %3d  %s  (%s)\n", i+1, p.Title, rel(p.Path))
	}

	var r report
	if b.Truncated {
		r.fix = append(r.fix, finding{".", 0, fmt.Sprintf("holds more than a book can; only %d pages were taken", len(b.Pages))})
	}
	for _, p := range b.Pages {
		r.checkPage(rel(p.Path), p.Path)
	}
	// Each folder is ordered by its own list, as the loader does it, so a page
	// is only missing from the list of the folder it is in. One link is not a
	// list: a cover that mentions one page is still a folder read by name.
	lists := map[string]map[string]bool{}
	for _, p := range b.Pages {
		d := filepath.Dir(p.Path)
		if lists[d] == nil {
			lists[d] = map[string]bool{}
			if c := contentsOf(d); c != "" {
				lists[d][c] = true // the cover is placed by being the cover
				if isSummary(c) {
					r.checkPage(rel(c), c) // it is no page, but its links count
				}
				for _, t := range pageLinks(c) {
					if filepath.Dir(t) == d {
						lists[d][t] = true
					}
				}
			}
		}
		if len(lists[d]) > 2 && !lists[d][p.Path] && !isCover(p.Path) {
			r.fix = append(r.fix, finding{rel(p.Path), 0, "not in its folder's contents list, so it is placed by file name"})
		}
	}
	r.print(w, "Fix", r.fix)
	r.print(w, "Look at", r.look)
	return len(r.fix), nil
}

// isSummary and isCover name the files a folder's order comes from.
func isSummary(path string) bool { return strings.EqualFold(filepath.Base(path), "SUMMARY.md") }
func isCover(path string) bool {
	b := filepath.Base(path)
	return strings.EqualFold(b, "README.md") || strings.EqualFold(b, "index.md")
}

// contentsOf returns the file holding a folder's contents list, in the
// loader's order of preference, or "".
func contentsOf(dir string) string {
	found := map[string]string{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		found[strings.ToLower(e.Name())] = filepath.Join(dir, e.Name())
	}
	for _, name := range []string{"summary.md", "readme.md", "index.md"} {
		if p := found[name]; p != "" {
			return p
		}
	}
	return ""
}

// readLines returns a file's lines, none when it can't be read.
func readLines(path string) []string {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
}

// fileExists reports whether anything is at path.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// target resolves one link written on the page at path, "" for one that is
// not to a file beside it: the web, or a path from the repository's top.
func target(path, dest string) string {
	if u, err := url.PathUnescape(dest); err == nil {
		dest = u
	}
	if strings.Contains(dest, ":") || strings.HasPrefix(dest, "/") {
		return ""
	}
	return filepath.Join(filepath.Dir(path), filepath.FromSlash(dest))
}

// pageLinks lists the files the page at path links to outside its code.
func pageLinks(path string) (out []string) {
	fence := false
	for _, l := range readLines(path) {
		if fenceRe.MatchString(l) {
			fence = !fence
		} else if !fence {
			for _, m := range linkRe.FindAllStringSubmatch(l, -1) {
				out = append(out, target(path, m[1]+m[2]))
			}
		}
	}
	return out
}

// checkPage reports on one page.
func (r *report) checkPage(name, path string) {
	lines := readLines(path)
	contents := isSummary(path) || isCover(path)
	fence := false
	for i, l := range lines {
		if fenceRe.MatchString(l) {
			fence = !fence
			continue
		}
		if fence {
			if c := len([]rune(strings.ReplaceAll(l, "\t", "    "))); c > codeWidth {
				r.look = append(r.look, finding{name, i + 1, fmt.Sprintf("code line of %d columns wraps (%d fit)", c, codeWidth)})
			}
			continue
		}
		for _, m := range linkRe.FindAllStringSubmatch(l, -1) {
			dest := m[1] + m[2] // one of the two is empty
			if t := target(path, dest); t != "" && !fileExists(t) {
				r.fix = append(r.fix, finding{name, i + 1, "links to " + dest + ", which does not exist"})
			}
		}
		if contents && buriedRe.MatchString(l) {
			r.look = append(r.look, finding{name, i + 1, "not read as a contents entry: the link has to open the list item"})
		}
	}
	// The rest is asked of the renderer: what it cut, and what it could only
	// show as typed.
	seen := map[int]bool{}
	for _, row := range editor.RenderMarkdown(lines, width, theme.Default()) {
		if row.Src < 0 || row.Src >= len(lines) || seen[row.Src] {
			continue
		}
		text, src := string(row.Runes), lines[row.Src]
		switch {
		case strings.HasPrefix(text, "│ ") && strings.Contains(text, "…") && !strings.Contains(src, "…"):
			seen[row.Src] = true
			r.look = append(r.look, finding{name, row.Src + 1, "table row too wide: a cell is cut with …"})
		case rawRe.MatchString(src) && len(row.Links) == 0:
			seen[row.Src] = true
			r.fix = append(r.fix, finding{name, row.Src + 1, "shown as typed: " + strings.TrimSpace(src)})
		}
	}
}
