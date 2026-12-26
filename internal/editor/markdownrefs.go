// =============================================================================
// File: internal/editor/markdownrefs.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-23
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownrefs.go resolves REFERENCE-STYLE links, the ones that keep their
// destination somewhere else in the document:
//
//	see [the guide][g], [g][] or just [g]      the three ways to refer
//
//	[g]: docs/guide.md "An optional title"     the definition
//
// The definition usually comes AFTER its uses, at the foot of the page, so
// the table has to exist before the first paragraph is laid out. Finding
// definitions with a scan of its own would mean a second opinion on what is
// a fence, a quote or front matter. Instead the block walk runs twice, the
// first time only to collect (mdRenderer.collect):
//
//	lines ──▶ walk, drawing nothing ──▶ mdRefs ──▶ walk ──▶ rows
//
// A document without a "]:" anywhere, which is most of them, skips the
// first walk.
//
// A definition draws nothing, as on GitHub. What it says is not lost: the
// destination is on every link that uses it, in the hover label and the
// status bar, which is where an inline link's destination is too. Because
// recognising one HIDES it, the reading is strict: a line that is not
// exactly a definition ("[Note]: read this first") stays prose.
//
// Footnotes ("[^1]") look like references and share the table, under labels
// that start with "^"; the rest of them is markdownfootnote.go's.
//
// Not covered: titles running over several lines, which show as written.

package editor

import "strings"

// mdRefs maps a normalized label (mdRefLabel) to its destination. The nil
// map is an empty table, for callers with a line and no document.
type mdRefs map[string]string

// define files a definition. The first one for a label wins, as in the
// spec, which also makes the second walk over the same lines a no-op.
func (m mdRefs) define(label, dest string) {
	if _, taken := m[label]; !taken {
		m[label] = dest
	}
}

// mdMayHaveRefs reports whether the document could hold a definition. It
// is only a gate for the collecting walk, so it errs towards yes.
func mdMayHaveRefs(lines []string) bool {
	for _, ln := range lines {
		if strings.Contains(ln, "]:") {
			return true
		}
	}
	return false
}

// mdRefLabel normalizes a label: case is ignored and any run of spaces
// counts as one, so a label broken over two source lines still matches.
// "" for a blank label, which no definition can have.
func mdRefLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// mdLabelEnd returns the index of the ']' closing the label that opens at
// rs[i], or -1. A label, unlike a link's text, may not hold brackets of
// its own unless they are escaped.
func mdLabelEnd(rs []rune, i int) int {
	if i >= len(rs) || rs[i] != '[' {
		return -1
	}
	for j := i + 1; j < len(rs); j++ {
		switch rs[j] {
		case '\\':
			j++
		case '[':
			return -1
		case ']':
			return j
		}
	}
	return -1
}

// mdLinkAt reads the link starting at the '[' in rs[i], inline or by
// reference, and returns its text, its resolved destination and the index
// just past it.
func mdLinkAt(rs []rune, i int, refs mdRefs) (text, dest string, next int, ok bool) {
	if text, dest, next, ok = parseLinkAt(rs, i); ok {
		return text, mdLinkDest(dest), next, true
	}
	return parseRefAt(rs, i, refs)
}

// parseRefAt reads "[text][label]", "[label][]" or "[label]" starting at
// rs[i]. Only a DEFINED label makes a link; brackets are ordinary
// punctuation otherwise, and every "[sic]" and "[ ]" must stay as written.
//
// "[text][label]" with an unknown label is not retried as a bare "[text]":
// the author named a definition that isn't there, and quietly going to
// another one would hide the mistake.
func parseRefAt(rs []rune, i int, refs mdRefs) (text, dest string, next int, ok bool) {
	if len(refs) == 0 || i+1 < len(rs) && rs[i+1] == '^' {
		return "", "", 0, false // no table, or a footnote's mark
	}
	end := closingBracket(rs, i)
	if end < 0 {
		return "", "", 0, false
	}
	text = string(rs[i+1 : end])
	label, next := text, end+1
	// "[text][^1]" is the text and then a footnote, not a label.
	if e := mdLabelEnd(rs, next); e >= 0 && rs[next+1] != '^' {
		if e > next+1 { // "[label][]" leaves the text to be the label
			label = string(rs[next+1 : e])
		}
		next = e + 1
	}
	if dest, ok = refs[mdRefLabel(label)]; !ok {
		return "", "", 0, false
	}
	return text, dest, next, true
}

// mdLinkDef reads a link definition starting at lines[i], returning the
// normalized label, the destination and how many lines it takes. n is 0
// when there is none. The destination may sit on the line below the label,
// and the title on the line below the destination, both of which people
// do to keep long URLs inside a margin.
func mdLinkDef(lines []string, i int) (label, dest string, n int) {
	if mdIndentOf(lines[i]) > 3 {
		return "", "", 0
	}
	rs := []rune(strings.TrimSpace(lines[i]))
	end := mdLabelEnd(rs, 0)
	if end < 0 || end+1 >= len(rs) || rs[end+1] != ':' || rs[1] == '^' {
		return "", "", 0
	}
	if label = mdRefLabel(string(rs[1:end])); label == "" {
		return "", "", 0
	}
	rest := strings.TrimSpace(string(rs[end+2:]))
	n = 1
	if rest == "" {
		if i+1 >= len(lines) {
			return "", "", 0
		}
		// "[TODO]:" above a fence, a list or an underline is prose, not a
		// label waiting for its URL.
		below := lines[i+1]
		if _, setext := mdSetextRule(below); setext || mdStartsBlock(below) {
			return "", "", 0
		}
		rest = strings.TrimSpace(below)
		n = 2
	}
	raw, title, ok := mdCutDest(rest)
	if !ok {
		return "", "", 0
	}
	switch {
	case title == "":
		if i+n < len(lines) && mdIsTitle(strings.TrimSpace(lines[i+n])) {
			n++
		}
	case !mdIsTitle(title):
		return "", "", 0
	}
	return label, mdLinkDest(raw), n
}

// mdCutDest splits a definition's right-hand side into the destination,
// still wrapped in any <angle brackets>, and what follows it.
func mdCutDest(s string) (dest, rest string, ok bool) {
	end := strings.IndexAny(s, " \t")
	if strings.HasPrefix(s, "<") {
		// Spaces are allowed in here. "<>" is a destination too, an empty
		// one: "[//]: <> (text)" is a common way to write a comment.
		if end = strings.IndexByte(s, '>') + 1; end == 0 {
			return "", "", false
		}
		if end < len(s) && s[end] != ' ' && s[end] != '\t' {
			return "", "", false
		}
	}
	if end < 0 {
		end = len(s)
	}
	return s[:end], strings.TrimSpace(s[end:]), s != ""
}

// mdIsTitle reports whether s is a link title and nothing more: wrapped in
// double quotes, single quotes or parentheses, with the closing mark
// nowhere but at the end.
func mdIsTitle(s string) bool {
	if len(s) < 2 {
		return false
	}
	closer := s[0]
	switch closer {
	case '"', '\'':
	case '(':
		closer = ')'
	default:
		return false
	}
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case closer:
			return i == len(s)-1
		}
	}
	return false
}
