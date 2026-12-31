// =============================================================================
// File: internal/editor/markdownfootnote.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownfootnote.go draws footnotes, as a pair of links to each other:
//
//	It is fast[^1].              It is fast[1].
//
//	[^1]: On an M1, see          [1] On an M1, see the table.
//	    the table.
//
// The mark in the text goes to the note, and the mark in front of the note
// goes back. (Go back does too, and to the exact row; the mark is there for
// a reader who scrolled down to the notes on their own.)
//
// Everything after that is markdownlinks.go's: a mark is a link to a
// "#fragment", the note's first row and the first mention's row carry the
// names those fragments look for, so clicking, Tab and the hover label need
// nothing new. The definitions share the reference links' table as well
// (markdownrefs.go), under "^label", which no link label can be: mdLinkDef
// turns those away. So a note is found by the same first walk, and a mark
// with no note behind it stays as written, like any broken reference.
//
// Two differences from GitHub, both on purpose:
//
//   - The note is drawn WHERE IT IS WRITTEN, not collected at the end of the
//     page. Every row names its source line and those lines go up the page in
//     order, which scrolling and "edit this passage" rest on. Authors write
//     their notes at the bottom anyway.
//   - The mark shows the author's LABEL, not a running number. "[^bench]"
//     reads "[bench]", and the two ends can be matched by eye.

package editor

import (
	"net/url"
	"regexp"
)

// The destinations of the two marks; the note's label follows, lower case and
// percent-encoded. The spelling is Python-Markdown's, so a hand-written link
// to "#fn:1" in a page meant for MkDocs works here too.
const (
	MDNotePrefix     = "#fn:"
	MDNoteBackPrefix = "#fnref:"
)

// mdNoteDefRe takes a note's first line apart: the label, which holds no
// spaces, and the text on the same line, if any.
var mdNoteDefRe = regexp.MustCompile(`^ {0,3}\[\^([^\[\]\s]+)\]:[ \t]*(.*)$`)

// mdNoteStarts reports whether a line begins a note. Notes are written one
// under the other without blank lines, so this ends the one above.
func mdNoteStarts(s string) bool { return mdNoteDefRe.MatchString(s) }

// mdNoteKey is a label's key in the table of definitions, "^" included.
func mdNoteKey(label string) string { return mdRefLabel("^" + label) }

// mdNoteRefAt reads a footnote's mark, "[^label]", starting at rs[i]. Only a
// label with a note is one.
func mdNoteRefAt(rs []rune, i int, refs mdRefs) (label, dest string, next int, ok bool) {
	if i+1 >= len(rs) || rs[i] != '[' || rs[i+1] != '^' {
		return "", "", 0, false
	}
	end := mdLabelEnd(rs, i)
	if end < 0 {
		return "", "", 0, false
	}
	label = string(rs[i+2 : end])
	if dest, ok = refs[mdNoteKey(label)]; !ok {
		return "", "", 0, false
	}
	return label, dest, end + 1, true
}

// mdNoteSpans draws a mark in the text: an anchor for the way back, which
// only the first mention's is ever found by, and the link.
func mdNoteSpans(label, dest string, p mdPalette) []mdSpan {
	return []mdSpan{
		{anchor: "fnref:" + mdNoteKey(label)[1:]},
		{text: "[" + label + "]", style: p.link, link: dest},
	}
}

// footnote renders the note at line i, reporting false when there is none.
// next is where the walk goes on. Its body is any markdown, indented by four
// after the first line, and hangs from the mark as a list item's does.
func (r *mdRenderer) footnote(i int) (next int, ok bool) {
	m := mdNoteDefRe.FindStringSubmatch(r.lines[i])
	// "[^a]: [^b]: …" nests in one line, so the depth has to end somewhere.
	if m == nil || r.depth >= mdMaxQuoteDepth {
		return 0, false
	}
	body, next := r.indentedBody(i, m[2] != "")
	name := mdNoteKey(m[1])[1:]
	r.refs.define("^"+name, MDNotePrefix+url.PathEscape(name))
	r.pending = append(r.pending, "fn:"+name)

	mark := styleCells("["+m[1]+"]", r.pal.link)
	for k := range mark {
		mark[k].link = MDNoteBackPrefix + url.PathEscape(name)
	}
	// A long label gets a row of its own, or it would push its own text into
	// a ribbon at the right.
	first := append(mark, mdCell{r: ' ', st: r.pal.base})
	apart := len(mark) >= r.width/3
	if apart {
		r.emit(i, mark)
		first = styleCells("  ", r.pal.base)
	}
	sub := r.sub(append([]string{m[2]}, body...), i, r.width-len(first))
	sub.depth++
	sub.uncenter(0)
	sub.walk(0) // not run: a "---" in a note is a rule, never front matter
	sub.trimTrailingBlanks()
	if len(sub.out) == 0 && !apart {
		r.emit(i, first) // an empty note still has a mark to come back from
	}
	r.emitSub(sub, first, repeatCells(' ', len(first), r.pal.base))
	return next, true
}
