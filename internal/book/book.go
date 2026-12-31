// =============================================================================
// File: internal/book/book.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package book turns a folder of markdown files into a BOOK: its pages in
// reading order, each with the title a table of contents would give it.
// It knows nothing about the editor; app/book.go does the reading.
//
// There is no manifest to write. A folder of chapters nearly always says
// what order it is in already, in one of three ways:
//
//  1. The CONTENTS LIST on its index page (SUMMARY.md, README.md or
//     index.md): the links that stand as entries, not the ones in prose.
//  2. The nav of an MKDOCS.YML, for a folder that is a documentation site
//     (mkdocs.go). It is asked for the whole folder at once, and used when
//     it names more of the pages than the cover's list does: an index page
//     often lists a few places to start, and a book inside a site has its
//     own full list, with its own numbers and parts.
//  3. The FILE NAMES, numbers compared as numbers, so "2-x" is before
//     "10-x".
//
// (3) also files whatever the others forgot, at the end: a chapter the
// author has not listed yet is still in the folder and must be reachable.
// Subfolders come last and are read by (1) and (3) again, so a folder of
// books is a book too:
//
//	docs/README.md ──▶ cover
//	  its entries  ──▶ chapters, under the bold line or heading above them
//	  other *.md   ──▶ more chapters, by name
//	  part2/       ──▶ the same again, filed under "part2"
//
// Why not gkdocs, which serves the same kind of folder: its output is HTML
// over HTTP and it needs an mkdocs.yml. ced draws in terminal cells, has
// its own markdown renderer, and is mostly run over SSH where there is no
// browser; and many folders of chapters carry no mkdocs.yml.
//
// Everything is BOUNDED (MaxPages, maxDirs, maxDepth), because the caller
// loads on its event loop and "read this as a book" can be asked of a
// repository's root. A cut is reported in Book.Truncated, never silent.
package book

import (
	"bufio"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rohanthewiz/ced/internal/entity"
)

const (
	// MaxPages caps a book's length.
	MaxPages = 500
	// maxDirs and maxDepth bound the walk itself: a tree of folders with no
	// markdown in it would otherwise be walked to the end for nothing.
	maxDirs  = 400
	maxDepth = 6
	// maxIndexBytes is how much of an index page is read for its contents
	// list, and maxHeadBytes how much of a chapter for its title.
	maxIndexBytes = 256 << 10
	maxHeadBytes  = 8 << 10
	// maxHeadingLines bounds a heading written as a tag.
	maxHeadingLines = 20
)

// ErrNoPages is returned for a folder with no markdown anywhere in it.
var ErrNoPages = errors.New("no markdown files")

// Page is one file of the book.
type Page struct {
	Path  string // absolute, spelled under Book.Dir
	Title string // as a contents list would show it, number included
	Part  string // the group it is filed under, "" for none

	// Listed is set when a contents list or a nav put the page where it is,
	// rather than its name or its being a cover. For the check an author
	// runs (.claude/skills/ced-book).
	Listed bool
}

// Book is a folder's pages in reading order.
type Book struct {
	Dir       string
	Title     string
	Pages     []Page
	Truncated bool // a cap was hit: there is more in the folder

	// Nav is the mkdocs.yml that names the folder's pages, "" for none. Set
	// even when the cover's list won: after an edit it might not.
	Nav string

	// contents is the page whose list ordered the folder, "" for none: the
	// cover, or a SUMMARY.md, which is no page of the book.
	contents string

	// index finds a page by path. The editor asks on every event and frame.
	index map[string]int
}

// PageIndex returns the position of path in the reading order, or -1.
func (b *Book) PageIndex(path string) int {
	if b == nil {
		return -1
	}
	if i, ok := b.index[path]; ok {
		return i
	}
	return -1
}

// IsPage reports whether a file name is one a book can hold.
func IsPage(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".mdown", ".mkd", ".mkdn", ".mdwn":
		return true
	}
	return false
}

// HasPages reports whether dir holds markdown files itself, the cheap test
// for offering to read it; Load looks in its subfolders too.
func HasPages(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && IsPage(e.Name()) {
			return true
		}
	}
	return false
}

// Load reads the folder at dir as a book. dir must be absolute.
func Load(dir string) (*Book, error) {
	dir = filepath.Clean(dir)
	if fi, err := os.Stat(dir); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, &os.PathError{Op: "read", Path: dir, Err: errors.New("not a folder")}
	}
	l := loader{book: &Book{Dir: dir}, seen: map[string]bool{}}
	if err := l.folder(dir, 0); err != nil {
		return nil, err
	}
	if len(l.book.Pages) == 0 {
		return nil, ErrNoPages
	}
	if l.book.Title == "" {
		l.book.Title = prettyName(filepath.Base(dir))
	}
	l.dropLonePart()
	l.book.index = make(map[string]int, len(l.book.Pages))
	for i, p := range l.book.Pages {
		l.book.index[p.Path] = i
	}
	return l.book, nil
}

// loader is one Load in progress. seen holds the paths already placed, so
// a chapter linked twice, or linked and then met in the folder, appears
// once, where it was first named.
type loader struct {
	book *Book
	seen map[string]bool
	dirs int
}

// folder appends dir's pages by the two rules in the package comment.
//
// An unreadable SUBfolder is skipped rather than failing the book; only
// the folder the user pointed at has to be readable.
func (l *loader) folder(dir string, depth int) error {
	if l.dirs++; l.dirs > maxDirs || depth > maxDepth {
		l.book.Truncated = true
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if depth > 0 {
			return nil
		}
		return err
	}
	var files, subs []string
	for _, e := range entries {
		name := e.Name()
		// Dot folders hold tools' files, and the other two hold other
		// people's documents: a README per dependency is not a chapter.
		if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" {
			continue
		}
		switch {
		case e.IsDir():
			subs = append(subs, name)
		case IsPage(name):
			// Stat follows a symlink, and refuses a fifo named x.md, whose
			// read would block for good.
			if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && fi.Mode().IsRegular() {
				files = append(files, name)
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return naturalLess(files[i], files[j]) })
	sort.Slice(subs, func(i, j int) bool { return naturalLess(subs[i], subs[j]) })

	// Pages found here without a part of their own are filed under the
	// folder's name, except at the top, where that would be the book's.
	part := ""
	if depth > 0 {
		if rel, err := filepath.Rel(l.book.Dir, dir); err == nil {
			part = filepath.ToSlash(rel)
		}
	}

	cover, contents := indexPages(files)
	if cover != "" {
		path := filepath.Join(dir, cover)
		title := pageTitle(path)
		if depth == 0 {
			l.book.Title = title
		}
		l.add(Page{Path: path, Title: title, Part: part})
	}
	var listed []Page
	if contents != "" {
		path := filepath.Join(dir, contents)
		if depth == 0 {
			l.book.contents = path
		}
		// mdBook's SUMMARY.md is nothing but the list, which the contents
		// panel already shows: it orders the book and is not a page of it.
		if contents != cover {
			l.seen[path] = true
		}
		listed = l.pagesOf(dir, part, readContents(path))
	}
	// A SUMMARY.md is written for this one purpose and is not second-guessed.
	if depth == 0 && contents == cover {
		var nav []Page
		if nav, l.book.Nav = l.findNav(dir); len(nav) > len(listed) {
			listed = append(nav, listed...) // what only the cover lists comes next
		}
	}
	for _, p := range listed {
		l.add(p)
	}
	for _, name := range files {
		path := filepath.Join(dir, name)
		if l.seen[path] {
			continue
		}
		l.add(Page{Path: path, Title: pageTitle(path), Part: part})
	}
	for _, name := range subs {
		if l.book.Truncated {
			break
		}
		if err := l.folder(filepath.Join(dir, name), depth+1); err != nil {
			return err
		}
	}
	return nil
}

// pagesOf turns a list's entries, whose links are relative to dir, into the
// pages they name: each once, without those already placed. Entries with no
// part of their own are filed under part.
//
// Confined to the book: a contents list may also point at the reference
// manual next door, and that is a link, not a chapter.
func (l *loader) pagesOf(dir, part string, entries []entry) []Page {
	var out []Page
	seen := map[string]bool{}
	for _, e := range entries {
		target := filepath.Join(dir, filepath.FromSlash(e.dest))
		if seen[target] || l.seen[target] || !inside(l.book.Dir, target) || !isRegular(target) {
			continue
		}
		seen[target] = true
		p := Page{Path: target, Title: e.title, Part: e.part, Listed: true}
		if p.Title == "" {
			p.Title = pageTitle(target)
		}
		if p.Part == "" {
			p.Part = part
		}
		out = append(out, p)
	}
	return out
}

// add places one page, once, within the cap.
func (l *loader) add(p Page) {
	if l.seen[p.Path] {
		return
	}
	if len(l.book.Pages) >= MaxPages {
		l.book.Truncated = true
		return
	}
	l.seen[p.Path] = true
	l.book.Pages = append(l.book.Pages, p)
}

// dropLonePart clears the parts of a book that has only one. The usual
// case is a plain list under "## Contents": the heading names the list
// itself, and repeating it over the chapters says nothing.
func (l *loader) dropLonePart() {
	parts := map[string]bool{}
	for _, p := range l.book.Pages {
		if p.Part != "" {
			parts[p.Part] = true
		}
	}
	if len(parts) != 1 {
		return
	}
	for i := range l.book.Pages {
		l.book.Pages[i].Part = ""
	}
}

// OrderFiles returns what the book's order was read from, for a caller that
// wants to notice a change: the folder, its first page, its contents list,
// and every mkdocs.yml where Load looks for one, whether it named a page or
// not. Any of them appearing, going or being edited may change the order.
//
// Subfolders are left out. There can be hundreds, and a caller asks often.
func (b *Book) OrderFiles() []string {
	out := []string{b.Dir, b.Pages[0].Path}
	if b.contents != "" && b.contents != b.Pages[0].Path {
		out = append(out, b.contents)
	}
	return append(out, navFiles(b.Dir)...)
}

// indexPages picks a folder's cover (README.md, else index.md) and the
// page its contents list is on: SUMMARY.md when there is one, else the
// cover. Either may be "".
func indexPages(files []string) (cover, contents string) {
	find := func(stem string) string {
		for _, f := range files {
			if strings.EqualFold(strings.TrimSuffix(f, filepath.Ext(f)), stem) {
				return f
			}
		}
		return ""
	}
	if cover = find("readme"); cover == "" {
		cover = find("index")
	}
	if contents = find("summary"); contents == "" {
		contents = cover
	}
	return cover, contents
}

// ---------------------------------------------------------------------
// The contents list
// ---------------------------------------------------------------------

// entry is one line of a contents list: where it points, relative to the
// page it is on, and what it is called and filed under there.
type entry struct{ dest, title, part string }

var (
	// entryRe is a line that IS a link: an optional list marker, then the
	// link, then for a list item anything ("[Setup](setup.md): the parts
	// you need"). Groups: marker, label, destination in angle brackets,
	// which may hold spaces, or without them, tail.
	entryRe = regexp.MustCompile(`^\s*([-*+]\s+|\d{1,9}[.)]\s+)?\[((?:[^\[\]\\]|\\.)+)\]\(\s*(?:<([^<>]+)>|([^)<>\s]+))(?:\s+["'(][^)]*)?\)(.*)$`)
	// boldRe is a line that is all bold, how most hand-written contents
	// lists name their parts.
	boldRe    = regexp.MustCompile(`^\s*(?:\*\*(.+?)\*\*|__(.+?)__):?\s*$`)
	headingRe = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	fenceRe   = regexp.MustCompile("^ {0,3}(```+|~~~+)(.*)$")
	// headTagRe is a line that starts with an <h1> … <h6>, which one that
	// centres may stand before, and headPairRe such a heading to its end.
	headTagRe  = regexp.MustCompile(`(?i)^ {0,3}(?:<(?:p|div|center)(?:\s[^<>]*)?>\s*)*<h[1-6][\s>]`)
	headPairRe = regexp.MustCompile(`(?i)<h([1-6])(?:\s[^<>]*)?>(.*?)</h([1-6])\s*>`)
	schemeRe   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]+:`)
)

// readContents lists the entries of a page's contents list.
//
// The links of a page's PROSE must not count: "start with [chapter
// 5](05.md) if you know Go" would move chapter 5 to the front. So an entry
// is a list item that opens with its link, or a line that is a link and
// nothing else. The second kind stands outside the parts, as an appendix
// after the last list does.
func readContents(path string) []entry {
	var out []entry
	part := ""
	for _, line := range proseLines(readLines(path, maxIndexBytes)) {
		if m := headingRe.FindStringSubmatch(line); m != nil {
			// The page's own title is over everything and names no part.
			part = ""
			if len(m[1]) > 1 || len(out) > 0 {
				part = plainText(m[2])
			}
			continue
		}
		if m := boldRe.FindStringSubmatch(line); m != nil {
			part = plainText(m[1] + m[2])
			continue
		}
		m := entryRe.FindStringSubmatch(line)
		if m == nil || (m[1] == "" && strings.TrimSpace(m[5]) != "") {
			continue
		}
		link := entity.Decode(m[3] + m[4]) // one of the two is empty
		dest, _, _ := strings.Cut(link, "#")
		dest = unescapePath(dest)
		if !IsPage(dest) || schemeRe.MatchString(link) || strings.HasPrefix(dest, "/") {
			continue
		}
		e := entry{dest: dest, title: plainText(m[2]), part: part}
		switch marker := strings.TrimSpace(m[1]); {
		case marker == "":
			e.part = ""
		case marker[0] >= '0' && marker[0] <= '9':
			// The number is the list's, not the link's, and readers know
			// their chapters by it.
			e.title = strings.TrimRight(marker, ".)") + ". " + e.title
		}
		out = append(out, e)
	}
	return out
}

// proseLines blanks, in place, what a page holds but does not SAY: fenced
// code and HTML comments. An example of a contents list is not one, and a
// chapter the author commented out is not in the book. Line numbers stay as
// they were, so a caller can still look at the line above.
//
// The rules are the preview's (editor/markdowncomment.go): a comment that is
// never closed, or that starts inside a code span, is text.
func proseLines(lines []string) []string {
	fence := ""
	closed := true // false once a search has found no closing mark: none is left
	for i := 0; i < len(lines); i++ {
		m := fenceRe.FindStringSubmatch(lines[i])
		if fence != "" {
			if m != nil && strings.HasPrefix(m[1], fence) && strings.TrimSpace(m[2]) == "" {
				fence = ""
			}
			lines[i] = ""
			continue
		}
		if m != nil {
			fence, lines[i] = m[1], ""
			continue
		}
		for from := 0; ; {
			at := strings.Index(lines[i][from:], "<!--")
			if at < 0 {
				break
			}
			at += from
			if strings.Count(lines[i][:at], "`")%2 == 1 {
				from = at + 1
				continue
			}
			// The end may be lines further down. All of them go, except what
			// follows the closing mark, which stays on ITS line and is looked
			// at when the walk gets there.
			//
			// Searching from the opening mark's own dashes is what makes
			// "<!-->" a whole comment, as HTML has it.
			head, end := lines[i][:at], strings.Index(lines[i][at+2:], "-->")
			if end >= 0 {
				lines[i] = head + lines[i][at+2+end+3:]
				continue
			}
			k := i + 1
			for closed && k < len(lines) && !strings.Contains(lines[k], "-->") {
				k++
			}
			if closed = closed && k < len(lines); !closed {
				break
			}
			_, lines[k], _ = strings.Cut(lines[k], "-->")
			for j := i + 1; j < k; j++ {
				lines[j] = ""
			}
			lines[i] = head
			break
		}
	}
	return lines
}

// ---------------------------------------------------------------------
// Titles and names
// ---------------------------------------------------------------------

// pageTitle is a page's first heading, or its file name made readable.
// Only the head of the file is read: a title further down than that is
// not one.
func pageTitle(path string) string {
	lines := proseLines(readLines(path, maxHeadBytes))
	for i, line := range lines {
		if m := headingRe.FindStringSubmatch(line); m != nil {
			if t := plainText(m[2]); t != "" {
				return t
			}
		}
		if t := tagHeading(lines[i:]); t != "" {
			return t
		}
		// Setext: a line of text underlined with "=".
		if i > 0 {
			under := strings.TrimSpace(line)
			if t := plainText(lines[i-1]); t != "" && len(under) > 1 && strings.Trim(under, "=") == "" {
				return t
			}
		}
	}
	base := filepath.Base(path)
	return prettyName(strings.TrimSuffix(base, filepath.Ext(base)))
}

// tagHeading is the text of a heading written as a tag, <h1 align="center">, that
// starts on the first of lines, or "". Covers have them, to centre the title, and
// the page draws them as headings (editor/markdownhtml.go). As there, a blank line
// ends the search for the closing tag; no title is maxHeadingLines long.
func tagHeading(lines []string) string {
	if !headTagRe.MatchString(lines[0]) {
		return ""
	}
	end := 1
	for end < min(len(lines), maxHeadingLines) && strings.TrimSpace(lines[end]) != "" {
		end++
	}
	m := headPairRe.FindStringSubmatch(strings.Join(lines[:end], " "))
	if m == nil || m[1] != m[3] {
		return ""
	}
	return plainText(m[2])
}

// prettyName turns "03-getting_started" into "03 getting started".
func prettyName(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '-' || r == '_' {
			return ' '
		}
		return r
	}, s))
}

var (
	mdLinkRe  = regexp.MustCompile(`!?\[([^\[\]]*)\]\([^)]*\)`)
	mdTagRe   = regexp.MustCompile(`</?[A-Za-z][^>]*>`)
	mdBreakRe = regexp.MustCompile(`(?i)<br\s*/?>`)
	// mdMarkRe is what a text's characters are written with: a code span, a
	// character reference, and the marks of emphasis. A single underscore is
	// not one: it is far more often part of a name.
	mdMarkRe = regexp.MustCompile("`+[^`]+`+|&[#0-9A-Za-z]+;|\\*+|__|`+|~~")
)

// plainText strips the inline markdown a title is likely to carry. The
// panel draws titles as plain text, so the marks would show as noise.
//
// In one go, so that "&ast;" stays the asterisk it is, and what is in a code
// span stays as written: a chapter on `&nbsp;` is called that.
func plainText(s string) string {
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = mdBreakRe.ReplaceAllString(s, " ")
	s = mdTagRe.ReplaceAllString(s, "")
	s = mdMarkRe.ReplaceAllStringFunc(s, func(m string) string {
		switch m[0] {
		case '&':
			return entity.Decode(m)
		case '`':
			return strings.Trim(m, "`")
		}
		return ""
	})
	s = strings.NewReplacer(`\[`, "[", `\]`, "]", `\_`, "_", `\#`, "#").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// naturalLess orders names the way a reader counts: digit runs compare as
// numbers, everything else ignoring case. Names equal under that fall back
// to the plain comparison, so the order is always total.
func naturalLess(a, b string) bool {
	x, y := strings.ToLower(a), strings.ToLower(b)
	for x != "" && y != "" {
		dx, dy := digits(x), digits(y)
		if dx > 0 && dy > 0 {
			// Compared as text once the zeros are off, so a date or a hash
			// longer than an int still orders.
			nx, ny := strings.TrimLeft(x[:dx], "0"), strings.TrimLeft(y[:dy], "0")
			if len(nx) != len(ny) {
				return len(nx) < len(ny)
			}
			if nx != ny {
				return nx < ny
			}
			x, y = x[dx:], y[dy:]
			continue
		}
		if x[0] != y[0] {
			return x[0] < y[0]
		}
		x, y = x[1:], y[1:]
	}
	if len(x) != len(y) {
		return len(x) < len(y)
	}
	return a < b
}

// digits is the length of the digit run s starts with.
func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// ---------------------------------------------------------------------
// Files
// ---------------------------------------------------------------------

// readLines returns the lines in the first limit bytes of a file, without
// their endings. A file that can't be read has none: its page is listed by
// name, and opening it says what is wrong.
func readLines(path string, limit int64) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, limit))
	sc.Buffer(make([]byte, 0, 4096), int(limit)+1)
	var out []string
	for sc.Scan() {
		out = append(out, strings.TrimSuffix(sc.Text(), "\r"))
	}
	if len(out) > 0 {
		out[0] = strings.TrimPrefix(out[0], "\ufeff")
	}
	return out
}

// unescapePath resolves the percent escapes of a link's path. A bad escape
// leaves it as written: a literal % is legal in a file name.
func unescapePath(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

// isRegular reports whether path is a plain file (or a link to one).
func isRegular(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// exists reports whether there is anything at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// inside reports whether path is under dir, by spelling.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
