// =============================================================================
// File: .claude/skills/ced-book/check/main.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Command check prints how ced's book mode will read a folder, then what in
// it needs fixing (a dead link, a page out of the list, markup shown as
// typed) and what is only worth a look (wide code, links passed over):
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
	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/mermaid"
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
	// diagramRe is the opening fence of a diagram.
	diagramRe = regexp.MustCompile("^\\s*(?:```+|~~~+)\\s*(?i:mermaid)\\b")
	// rawRe is a DRAWN row that still has its markup: a box, GitHub alert,
	// fold, comment or heading tag that isn't written quite right. Quote bars may stand before it. A space may not: code rows
	// have one, and markup shown in code is meant to be seen.
	rawRe = regexp.MustCompile(`^(?:▎ )*(?:!!!|\?\?\?\+?|\[!\w+\]|<!--|</?details|<summary|</?h[1-6])(?:[\s>]|$)`)
	// buriedRe is a list item or table row with a page link that does not
	// open it, which the contents list passes over: "- **[A](a.md)**".
	buriedRe = regexp.MustCompile(`^\s*(?:(?:[-*+]|\d+[.)])\s+[^\[\s]|\|).*\]\([^)]*\.(?:md|markdown)[)#>]`)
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
		r.checkPage(b, rel(p.Path), p.Path)
	}
	// A page is missing from a list only where there is one: a folder read by
	// name has nothing to be missing from. One page is not a list either; a
	// cover that mentions one is still a folder read by name.
	listed := map[string]int{}
	for _, p := range b.Pages {
		if d := filepath.Dir(p.Path); p.Listed {
			listed[d]++
		} else if _, ok := listed[d]; !ok {
			listed[d] = 0
		}
	}
	for _, p := range b.Pages {
		if listed[filepath.Dir(p.Path)] > 1 && !p.Listed && !isCover(p.Path) {
			r.fix = append(r.fix, finding{rel(p.Path), 0, "in no contents list, so it is placed by its file name"})
		}
	}
	for d := range listed {
		if s := summaryOf(d); s != "" {
			r.checkPage(b, rel(s), s) // it is no page, but its links count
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

// summaryOf returns a folder's SUMMARY.md, however it is spelled, or "".
func summaryOf(dir string) string {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if isSummary(e.Name()) {
			return filepath.Join(dir, e.Name())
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

// passedOver reports whether a link on line l of the page at path goes to a
// page that no list placed. A link that opens no entry does no harm when the
// page is listed anyway, by the nav of an mkdocs.yml say.
func passedOver(b *book.Book, path, l string) bool {
	for _, m := range linkRe.FindAllStringSubmatch(l, -1) {
		if i := b.PageIndex(target(path, m[1]+m[2])); i >= 0 && !b.Pages[i].Listed {
			return true
		}
	}
	return false
}

// notDrawn is why the preview shows a diagram as its source, "" when it
// draws it.
func notDrawn(body []string) string {
	d, err := mermaid.Parse(body)
	if err != nil {
		return err.Error()
	}
	if _, ok := d.Draw(width); !ok {
		return fmt.Sprintf("it needs more than %d columns", width)
	}
	return ""
}

// checkPage reports on one page.
func (r *report) checkPage(b *book.Book, name, path string) {
	lines := readLines(path)
	contents := isSummary(path) || isCover(path)
	fence, diagram := false, -1 // the line a diagram's fence is on
	for i, l := range lines {
		if fenceRe.MatchString(l) {
			if diagram >= 0 {
				if why := notDrawn(lines[diagram+1 : i]); why != "" {
					r.look = append(r.look, finding{name, diagram + 1, "diagram shown as its source: " + why})
				}
			}
			if fence, diagram = !fence, -1; fence && diagramRe.MatchString(l) {
				diagram = i
			}
			continue
		}
		if fence && diagram >= 0 {
			continue // its lines are as long as they like, once it is drawn
		}
		if fence {
			if c := cells.Width(strings.ReplaceAll(l, "\t", "    ")); c > codeWidth {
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
		if contents && buriedRe.MatchString(l) && passedOver(b, path, l) {
			r.look = append(r.look, finding{name, i + 1, "not read as a contents entry: the link has to open the list item"})
		}
	}
	// The rest is asked of the renderer: what it could only show as typed.
	for _, row := range editor.RenderMarkdown(lines, width, theme.Default()) {
		if row.Src >= 0 && row.Src < len(lines) && rawRe.MatchString(string(row.Runes)) {
			r.fix = append(r.fix, finding{name, row.Src + 1, "shown as typed: " + strings.TrimSpace(lines[row.Src])})
		}
	}
}
