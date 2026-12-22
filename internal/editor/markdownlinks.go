// =============================================================================
// File: internal/editor/markdownlinks.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-22
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownlinks.go is what makes a rendered link more than a colour: it
// carries each link's DESTINATION from the inline parser to the display
// row, and lets a "#section" fragment find the heading it names.
//
// The destination travels on the cells themselves:
//
//	parseInline ──▶ mdSpan.link ──▶ mdCell.link ──▶ wrap / align / quote
//	                                                      │
//	                              MDRow.Links  ◀── emit ──┘
//
// Every layout step (word wrap, table columns, a quote's bar) moves whole
// cells about, so a link that wraps over two rows, or sits in a centred
// column, ends up with the right columns without any step knowing links
// exist. Computing positions separately would mean replaying all of them.
//
// Anchors take the same route for the same reason. The heading emitter
// stamps its slug on the row it produced, so "which lines are headings" is
// decided once, by the renderer — a second scan of the source would have
// to re-learn that a "# " inside a fence is code.
//
// What a destination MEANS (a file, a web page, a place in this document)
// is the app's business: it knows the project and the desktop. This file
// only reports what the author wrote, unwrapped from markdown's syntax.

package editor

import (
	"strconv"
	"strings"
	"unicode"
)

// MDLink is one clickable run on a display row: rune columns [Start, End)
// of MDRow.Runes, and the destination as written (still percent-encoded).
// A link that wraps has one MDLink per row.
type MDLink struct {
	Start, End int
	Dest       string
}

// LinkAt returns the link covering a rune column of the row.
func (r MDRow) LinkAt(col int) (MDLink, bool) {
	for _, l := range r.Links {
		if col >= l.Start && col < l.End {
			return l, true
		}
	}
	return MDLink{}, false
}

// linkRuns collects the runs of neighbouring cells that share a
// destination. Nil for the ordinary row with no link on it.
func linkRuns(cells []mdCell) []MDLink {
	var out []MDLink
	for i, c := range cells {
		if c.link == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].End == i && out[n-1].Dest == c.link {
			out[n-1].End = i + 1
			continue
		}
		out = append(out, MDLink{Start: i, End: i + 1, Dest: c.link})
	}
	return out
}

// withLink stamps dest on every span of a link's label. It overwrites:
// in "[https://a](https://b)" the label parses as a link of its own, and
// the destination the author spelled out is the one that counts.
func withLink(spans []mdSpan, dest string) []mdSpan {
	for i := range spans {
		spans[i].link = dest
	}
	return spans
}

// mdLinkDest reduces what sits between a link's parentheses to its
// destination: a trailing "title" is dropped, <angle brackets> come off,
// and backslash escapes are resolved.
//
// A space followed by anything but a title is kept. The spec says such a
// thing is not a link at all, but "[notes](my notes.md)" is a common slip
// and what it means is plain.
func mdLinkDest(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "<") {
		if end := strings.IndexByte(s, '>'); end > 0 {
			return mdUnescape(s[1:end])
		}
	}
	if i := strings.IndexAny(s, " \t"); i > 0 {
		if rest := strings.TrimSpace(s[i:]); strings.ContainsRune("\"'(", rune(rest[0])) {
			s = s[:i]
		}
	}
	return mdUnescape(s)
}

// mdUnescape drops the backslash from every escaped punctuation rune.
func mdUnescape(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	rs := []rune(s)
	var b strings.Builder
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\\' && i+1 < len(rs) && isMDPunct(rs[i+1]) {
			i++
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

// mdSlug turns a heading's rendered text into its anchor, GitHub's way:
// lower case, spaces to hyphens, and everything that is not a letter,
// mark, digit, hyphen or underscore removed. Runs of hyphens are NOT
// collapsed ("A & B" is "a--b"), because GitHub doesn't, and tables of
// contents are written against what GitHub generates.
func mdSlug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// uniqueAnchors numbers repeated anchors in document order: "setup",
// "setup-1", "setup-2". It runs over the finished rows rather than as
// headings are emitted, since a block quote renders its headings through
// a renderer of its own and the count has to span both.
func uniqueAnchors(rows []MDRow) {
	seen := map[string]int{}
	for i := range rows {
		slug := rows[i].Anchor
		if slug == "" {
			continue
		}
		if n := seen[slug]; n > 0 {
			rows[i].Anchor = slug + "-" + strconv.Itoa(n)
		}
		seen[slug]++
	}
}

// MDRowForAnchor finds the display row of the heading a "#fragment" names
// (given without the #). Case is ignored: hand-written fragments often
// keep the heading's capitals, and no two anchors differ by case alone.
func MDRowForAnchor(rows []MDRow, fragment string) (int, bool) {
	want := strings.ToLower(fragment)
	if want == "" {
		return 0, false
	}
	for i, r := range rows {
		if r.Anchor == want {
			return i, true
		}
	}
	return 0, false
}

// MDScrollTo parks the preview with row at the top of the pane. It
// cancels the toggle's pending "open on the cursor's passage", which would
// otherwise win at the next draw. Out-of-range rows are clamped there.
func (t *Tab) MDScrollTo(row int) {
	if t == nil {
		return
	}
	t.mdPendingSync = false
	t.MDScroll = max(row, 0)
}
