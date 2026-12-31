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
// to re-learn that a "# " inside a fence is code. HTML anchors, which
// authors write where GitHub's slug won't do, ride on a span as far as the
// block and are stamped on its first row (mdRenderer.pending). That is
// coarser than the exact row of a long paragraph, and better: a jump puts
// the row at the top of the pane, and a passage reads from its beginning.
//
// Reference-style links ("[text][ref]") join the route at its start: the
// parser looks the destination up (markdownrefs.go), and from there on
// they are links like any other. So do footnotes (markdownfootnote.go) and
// HTML's own <a href="x">text</a>, common in READMEs that centre their
// links, where markdown's form can't be used. An <img> is read by the same
// parser, and is the image markdown would have written (mdImageSpans).
//
// A link can also be PICKED from the keyboard (MDPickLink), which needs
// whole links rather than runs: one that wraps is one stop, not two. The
// wrapper is the only code that breaks a link over rows, so it marks the
// second half (MDLink.Cont) and nobody has to guess from the columns.
// Nor from the order: in a table two columns can each hold half a link on
// the same row, so a half also says which text it is from.
//
// What a destination MEANS (a file, a web page, a place in this document)
// is the app's business: it knows the project and the desktop. This file
// only reports what the author wrote, unwrapped from markdown's syntax.

package editor

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rohanthewiz/ced/internal/entity"
)

// MDLink is one clickable run on a display row: rune columns [Start, End)
// of MDRow.Runes, and the destination as written (still percent-encoded).
// A link that wraps has one MDLink per row; Cont marks every one after the
// first, and text is the logical text they all belong to (mdCell.at), so
// the pieces can be put back together (MDLinkStops).
type MDLink struct {
	Start, End int
	Dest       string
	Cont       bool
	text       int32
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
			if out[n-1].text == 0 {
				// A fold's arrow is furniture, its label isn't: the run is
				// the label's, or a label that wraps would lose its half.
				out[n-1].text = c.at.text
			}
			continue
		}
		out = append(out, MDLink{Start: i, End: i + 1, Dest: c.link, Cont: c.cont, text: c.at.text})
	}
	return out
}

// linkContinues reports whether the wrap between two chunks of one block
// fell inside a link: it ends the first and starts the second. Two
// neighbouring links to the SAME place pass too, which is harmless — they
// become one stop that goes where both of them go.
func linkContinues(prev, next []mdCell) bool {
	if len(prev) == 0 || len(next) == 0 {
		return false
	}
	l := next[0].link
	return l != "" && prev[len(prev)-1].link == l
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
// and backslash escapes and character references are resolved.
//
// A space followed by anything but a title is kept. The spec says such a
// thing is not a link at all, but "[notes](my notes.md)" is a common slip
// and what it means is plain.
func mdLinkDest(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\n", " ")) // no line break here (mdJoinLines)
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

// mdUnescape is the plain text of a link's destination or an image's label: the
// backslash is dropped from every escaped punctuation rune, and a character
// reference is what it stands for. In one pass, as "\&amp;" is an escaped '&'
// and no reference.
func mdUnescape(s string) string {
	if !strings.ContainsAny(s, `\&`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) && isMDPunct(rune(s[i+1])) {
			b.WriteByte(s[i+1])
			i += 2
			continue
		}
		if text, n := entity.At(s[i:]); n > 0 {
			b.WriteString(text)
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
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

// mdHTMLTagRe matches an opening HTML tag at the start of the text: its
// name, then its attributes. A quoted value may hold a '>'.
var mdHTMLTagRe = regexp.MustCompile(
	`^<([A-Za-z][A-Za-z0-9-]*)((?:\s+[^\s"'<>/=]+(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'=<>]+))?)*)\s*/?>`)

// mdHTMLAttrRe matches one attribute with a value, quoted or not. Each
// match eats its whole value, so an id="x" inside a title is not seen.
var mdHTMLAttrRe = regexp.MustCompile(`\s([^\s"'<>/=]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>]+))`)

// mdMaxTagLen bounds the text the tag patterns are tried on, so a long
// line full of '<' costs its length and not its square.
const mdMaxTagLen = 1000

// mdHTMLTag is what the preview takes from an opening HTML tag: the
// "#fragment" names it defines (an id on any element, or a name on an <a>),
// where an <a href> goes, the file and label of an <img>, and the file of a
// <source> with the pages it is for, "dark" or "light" (markdownhtml.go). name
// is the element's, in lower case, and next the index just past the tag.
//
// anchor says the tag is an anchor and nothing else, <a name="x">, with
// nothing for a reader to see.
type mdHTMLTag struct {
	name     string
	names    []string
	href     string
	src, alt string
	scheme   string
	anchor   bool
	next     int
}

// parseHTMLTag reads the opening HTML tag at rs[i], reporting false when there
// is none. What to make of it is the caller's business: most elements keep
// showing, like the rest of the document's HTML.
//
// An <img>'s width and height are left aside: they are pixels on a web page,
// and the page here gives every image the room its shape needs
// (markdownpicture.go).
func parseHTMLTag(rs []rune, i int) (mdHTMLTag, bool) {
	if i+1 >= len(rs) || !unicode.IsLetter(rs[i+1]) {
		return mdHTMLTag{}, false
	}
	// A line break in the text (mdJoinLines) is only space inside a tag.
	m := mdHTMLTagRe.FindStringSubmatch(strings.ReplaceAll(string(rs[i:min(i+mdMaxTagLen, len(rs))]), "\n", " "))
	if m == nil {
		return mdHTMLTag{}, false
	}
	tag := mdHTMLTag{name: strings.ToLower(m[1]), next: i + utf8.RuneCountInString(m[0])}
	isA, isImg, isSource := tag.name == "a", tag.name == "img", tag.name == "source"
	isLink := false
	for _, attr := range mdHTMLAttrRe.FindAllStringSubmatch(m[2], -1) {
		// Only one of the three groups took part. "&amp;" is how a URL's
		// "&" is written in an attribute.
		val := html.UnescapeString(attr[2] + attr[3] + attr[4])
		switch key := strings.ToLower(attr[1]); {
		case key == "href" && isA:
			isLink, tag.href = true, strings.TrimSpace(val)
		case key == "src" && isImg:
			tag.src = strings.TrimSpace(val)
		case key == "alt" && isImg:
			// One line, like a fold's summary: "&#10;" is a line break here.
			tag.alt = strings.Join(strings.Fields(val), " ")
		case key == "srcset" && isSource:
			tag.src = mdFirstOfSet(val)
		case key == "media" && isSource:
			if m := mdSchemeRe.FindStringSubmatch(val); m != nil {
				tag.scheme = strings.ToLower(m[1])
			}
		case val != "" && (key == "id" || key == "name" && isA):
			tag.names = append(tag.names, val)
		}
	}
	tag.anchor = isA && !isLink && len(tag.names) > 0
	return tag, true
}

// MDRowForAnchor finds the display row a "#fragment" names (given without
// the #): a heading's or an HTML anchor's, whichever comes first, as in a
// browser. Case is ignored: hand-written fragments often keep the
// heading's capitals, and no two anchors differ by case alone.
func MDRowForAnchor(rows []MDRow, fragment string) (int, bool) {
	if fragment == "" {
		return 0, false
	}
	want := strings.ToLower(fragment)
	for i, r := range rows {
		if r.Anchor == want {
			return i, true
		}
		for _, name := range r.Names {
			if strings.EqualFold(name, fragment) {
				return i, true
			}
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
	t.mdPendingSync, t.mdPendingTop, t.mdReveal = false, 0, mdRevealNone
	t.MDScroll, t.mdTop = max(row, 0), mdTopMark{}
}

// MDScrollToLine is MDScrollTo for a SOURCE line. It takes effect at the
// next draw, which knows the pane's width and so which row the line is on;
// a place saved in another session has no better answer before that.
func (t *Tab) MDScrollToLine(line int) {
	if t == nil {
		return
	}
	t.mdPendingSync, t.mdPendingTop, t.mdReveal = false, max(line, 0)+1, mdRevealNone
}

// MDTopLine is the source line at the top of the preview, or the one the
// next draw will put there: MDScrollToLine's other half.
//
// With a blank row at the top it is the line of the text below. The blank belongs
// to the paragraph above, which has left the pane, and coming back to the start of
// that one would be a jump of as many rows as it has.
func (t *Tab) MDTopLine(rows []MDRow) int {
	if t.mdPendingTop > 0 {
		return t.mdPendingTop - 1
	}
	top := t.MDScroll
	if top > 0 {
		if at, row := mdFirstAt(rows, top); at.text != 0 {
			top = row
		}
	}
	return MDLineForRow(rows, top)
}

// ---------------------------------------------------------------------
// Picking a link from the keyboard
// ---------------------------------------------------------------------

// MDLinkStop is one whole link as Tab sees it: Runs[i] is its piece on
// display row Row+i, so an unwrapped link has exactly one. It is link N of
// Total in the document, counted from 1.
type MDLinkStop struct {
	Row      int
	Runs     []MDLink
	Dest     string
	N, Total int
}

// lastRow is the display row the link ends on.
func (s MDLinkStop) lastRow() int { return s.Row + len(s.Runs) - 1 }

// covers reports whether column col of a display row is part of the link.
func (s MDLinkStop) covers(row, col int) bool {
	i := row - s.Row
	return i >= 0 && i < len(s.Runs) && col >= s.Runs[i].Start && col < s.Runs[i].End
}

// MDLinkStops lists the document's links in reading order. A Cont run
// belongs to the stop that reaches the row above it from the same text.
// Usually that is the last one collected; in a table, stops from the
// columns to the right come between, so the search goes back through the
// ones that end on that row.
func MDLinkStops(rows []MDRow) []MDLinkStop {
	var out []MDLinkStop
	for i, r := range rows {
		for _, l := range r.Links {
			if n := mdStopFor(out, i, l); n >= 0 {
				out[n].Runs = append(out[n].Runs, l)
				continue
			}
			out = append(out, MDLinkStop{Row: i, Runs: []MDLink{l}, Dest: l.Dest, N: len(out) + 1})
		}
	}
	for i := range out {
		out[i].Total = len(out)
	}
	return out
}

// mdStopFor finds the stop that l, a run on the given row, carries on from,
// or -1 when it starts a link of its own. Searching from the end finds it
// at once in prose and within the current table row otherwise.
func mdStopFor(stops []MDLinkStop, row int, l MDLink) int {
	if !l.Cont {
		return -1
	}
	for n := len(stops) - 1; n >= 0; n-- {
		s := &stops[n]
		if last := s.Runs[len(s.Runs)-1]; s.lastRow() == row-1 && last.text == l.text && last.Dest == l.Dest {
			return n
		}
	}
	return -1
}

// mdLinkPick is the link picked on a preview. It lives on the Tab, beside
// MDScroll, because it is part of where the reader is on THAT page: going
// back to a table of contents finds the entry they left by still picked.
//
// rev and width name the layout the stop's rows and columns belong to. A
// pick from any other layout is ignored rather than repaired.
type mdLinkPick struct {
	set        bool
	rev, width int
	stop       MDLinkStop
}

// MDPickedLink returns the picked link while any of it is on screen.
// One scrolled out of view does not count: what is highlighted has to be
// what Enter follows, and nobody remembers a highlight they can't see.
func (t *Tab) MDPickedLink(viewH int) (MDLinkStop, bool) {
	if t == nil || !t.mdView {
		return MDLinkStop{}, false
	}
	p := t.mdPick
	if !p.set || p.rev != t.EditRev || p.width != t.mdWidth ||
		p.stop.lastRow() < t.MDScroll || p.stop.Row >= t.MDScroll+viewH {
		return MDLinkStop{}, false
	}
	return p.stop, true
}

// MDPickLink picks the next link (dir > 0) or the previous one, wrapping
// at the ends of the document and scrolling only when the new pick is not
// wholly on screen. With nothing picked it starts from the VIEWPORT: the
// first link the reader can see, or the last one going backwards.
//
// It reports false for a document without links. rows must be the tab's
// current rows (MarkdownRows), viewH the pane's height.
func (t *Tab) MDPickLink(rows []MDRow, viewH, dir int) bool {
	stops := MDLinkStops(rows)
	total := len(stops)
	if t == nil || total == 0 {
		return false
	}
	var i int
	picked, ok := t.MDPickedLink(viewH)
	switch {
	case ok && dir > 0:
		i = picked.N // N counts from 1, so this is the one after
	case ok:
		i = picked.N - 2
	case dir > 0:
		for i < total && stops[i].Row < t.MDScroll {
			i++
		}
	default:
		i = total - 1
		for i >= 0 && stops[i].Row >= t.MDScroll+viewH {
			i--
		}
	}
	stop := stops[(i+total)%total]
	t.mdPick = mdLinkPick{set: true, rev: t.EditRev, width: t.mdWidth, stop: stop}
	if stop.Row < t.MDScroll || stop.lastRow() >= t.MDScroll+viewH {
		// A third of the way down, where the toggle parks its passage too:
		// a link is read with the sentence above it.
		t.MDScrollTo(stop.Row - viewH/3)
		t.MDScrollBy(0, len(rows), viewH) // clamp to the document
	}
	return true
}

// MDUnpickLink drops the pick.
func (t *Tab) MDUnpickLink() {
	if t != nil {
		t.mdPick = mdLinkPick{}
	}
}
