// =============================================================================
// File: internal/book/mkdocs.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// mkdocs.go reads the page order out of an mkdocs.yml. A documentation site
// has no contents list on its index page, because the site draws one from
// this file; without it such a folder would be read by file name.
//
//	repo/mkdocs.yml      docs_dir: docs, nav: …
//	repo/docs/           ◀── the folder read as a book, or one below it,
//	repo/docs/guide/         or the repo itself
//
// Only the two keys are read, by hand. The rest of a real mkdocs.yml is
// what a YAML library trips over (`!!python/name:` tags) and is of no
// interest here, and `nav` is a list of one shape:
//
//	nav:
//	  - page.md
//	  - Title: page.md
//	  - "Title: with a colon": page.md
//	  - Section:
//	      - Title: page.md
//
// What isn't written that way (a flow list, an anchor, a plugin's folder
// entry) names no page and is passed over. That can only cost the order:
// whatever the nav doesn't name, the folder still gives by the other rules.

package book

import (
	"path/filepath"
	"strconv"
	"strings"
)

// maxNavUp is how many folders above the book are looked in for the file.
const maxNavUp = 4

// findNav returns the pages of the folder dir that an mkdocs.yml names, in
// its order, and the file's path; path is "" when none names any.
//
// A file that names none of the folder's pages is somebody else's, and the
// search goes on past it.
func (l *loader) findNav(dir string) (pages []Page, path string) {
	for _, path := range navFiles(dir) {
		docs, entries := readNav(readLines(path, maxIndexBytes))
		if !filepath.IsAbs(docs) {
			docs = filepath.Join(filepath.Dir(path), filepath.FromSlash(docs))
		}
		if pages := l.pagesOf(docs, "", entries); len(pages) > 0 {
			return pages, path
		}
	}
	return nil, ""
}

// navFiles returns the mkdocs.yml files that may be about the folder dir,
// nearest first. The search goes up from dir and ends at the repository,
// since a file above that belongs to something else.
func navFiles(dir string) []string {
	var out []string
	at := dir
	for range maxNavUp + 1 {
		for _, name := range []string{"mkdocs.yml", "mkdocs.yaml"} {
			if path := filepath.Join(at, name); isRegular(path) {
				out = append(out, path)
			}
		}
		if exists(filepath.Join(at, ".git")) || filepath.Dir(at) == at {
			break
		}
		at = filepath.Dir(at)
	}
	return out
}

// readNav reads the documents folder and the nav's pages from the lines of
// an mkdocs.yml. A page is filed under the innermost section around it.
func readNav(lines []string) (docs string, out []entry) {
	docs = "docs" // mkdocs' own default
	// open is the chain of sections around the current line, each with the
	// column of its dash: a line belongs to those further left than itself.
	type section struct {
		col   int
		title string
	}
	var open []section
	inNav := false
	for _, line := range lines {
		text := strings.TrimLeft(line, " ")
		if text == "" || text[0] == '#' {
			continue
		}
		col := len(line) - len(text)
		item, isItem := strings.CutPrefix(text, "- ")
		// A key at the left edge ends the nav. A dash there doesn't: YAML
		// lets a list stand in the same column as its key.
		if col == 0 && !isItem {
			key, value := splitYAML(text)
			inNav = key == "nav"
			if key == "docs_dir" && value != "" {
				docs = value
			}
			continue
		}
		if !inNav || !isItem {
			continue
		}
		for len(open) > 0 && open[len(open)-1].col >= col {
			open = open[:len(open)-1]
		}
		title, dest := splitYAML(strings.TrimLeft(item, " "))
		title = plainText(title)
		if dest == "" {
			open = append(open, section{col, title})
			continue
		}
		if !IsPage(dest) || schemeRe.MatchString(dest) {
			continue
		}
		e := entry{dest: dest, title: title}
		if len(open) > 0 {
			e.part = open[len(open)-1].title
		}
		out = append(out, e)
	}
	return docs, out
}

// splitYAML splits "key: value" and unquotes both. Text that is no pair is
// a value without a key.
func splitYAML(s string) (key, value string) {
	head, rest := scalar(s, true)
	if after, ok := strings.CutPrefix(rest, ":"); ok {
		value, _ = scalar(strings.TrimLeft(after, " "), false)
		return head, value
	}
	return "", head
}

// scalar reads one plain or quoted YAML string off the front of s, up to a
// comment and, for a key, up to the colon that ends it.
func scalar(s string, key bool) (value, rest string) {
	if s == "" || (s[0] != '"' && s[0] != '\'') {
		end := len(s)
		for i := range len(s) {
			// Both marks need their space, or "a:b" and "C#" would be cut.
			if s[i] == '#' && (i == 0 || s[i-1] == ' ') ||
				key && s[i] == ':' && (i+1 == len(s) || s[i+1] == ' ') {
				end = i
				break
			}
		}
		return strings.TrimSpace(s[:end]), s[end:]
	}
	q := s[0]
	for i := 1; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++ // whatever is escaped, it isn't the end
		case s[i] != q:
		case q == '\'' && i+1 < len(s) && s[i+1] == q:
			i++ // '' is a quote inside single quotes
		default:
			value = s[1:i]
			if q == '\'' {
				value = strings.ReplaceAll(value, "''", "'")
			} else if u, err := strconv.Unquote(s[:i+1]); err == nil {
				value = u
			}
			return value, strings.TrimLeft(s[i+1:], " ")
		}
	}
	return s, "" // never closed: as written
}
