// =============================================================================
// File: internal/editor/markdownfind.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownfind.go is FIND ON A PREVIEW: the find bar's query, matched
// against the page as it is drawn, with the hits painted and scrolled to.
//
// Searching the source instead, which is what the bar used to do here,
// counts hits nobody can see (inside a URL, in a comment) and misses ones
// they can: "the `ls` command" reads as "the ls command". And a source hit
// has no place on the page to scroll to.
//
// Searching the display rows is no better, because they are what wrapping
// left: a phrase that breaks across two rows is on neither, and in a table
// a row is one line of several unrelated cells. So the unit is the LOGICAL
// TEXT: a paragraph, a heading, a list item, one table cell, one line of
// code. The renderer files each one as it lays it out and stamps every cell
// it makes of it with where in that text it came from:
//
//	texts[7] = "Press space to read on"      searched: one string
//	                   │
//	                   ▼ wrapped, prefixed, padded, quoted
//	row 41   ▎ Press space     cells carry (7,0) (7,1) … (7,10)
//	row 42   ▎ to read on      cells carry (7,12) … (7,21)
//
// A hit is a run of one text. A cell is part of it when its stamp falls in
// the run, so painting, and finding the row a hit is on, need no knowledge
// of how the block was laid out.
//
// Decisions:
//
//   - CLOSED BLOCKS ARE SEARCHED TOO. Their text is filed with the folds it
//     is inside of, and stepping to a hit in one opens them, as browsers
//     do. Anything else says "no results" about a word that is on the page.
//
//   - STEPPING ALSO MOVES THE SOURCE CARET, to the line the text starts on.
//     It is invisible here, and it is where Esc v then lands: find the
//     typo, flip, fix it.
//
//   - A JUMP MADE IN THE SOURCE'S TERMS (the Find-all list, Go to line)
//     moves the page as well: MarkJump asks for the caret's line, and for
//     the hit that corresponds to it when the caret is on one.
//
//   - THE SCROLL IS SETTLED BY THE DRAW. Which row a hit is on depends on
//     the pane's width, so a step only notes what to show (mdReveal) and
//     renderMarkdown does it, as it does for the toggle's own sync.

package editor

import (
	"maps"
	"slices"
	"sort"

	"github.com/rohanthewiz/ced/internal/theme"
)

// mdText is one logical text of a page, as drawn. src is the source line it
// starts on, in the buffer's numbering, and closed the source lines of the
// closed blocks around it, outermost first.
type mdText struct {
	src    int
	s      string
	closed []int
}

// mdTexts are a page's texts in reading order. A text's number is its place
// in the list counted from 1, so that 0 can mean "furniture": a bullet, a
// border, padding. Numbers don't depend on the pane's width or on which
// blocks are open.
//
// folds are its collapsible blocks, open or not, in the order they start: what
// an opened one is found again by after an edit (markdownplace.go).
type mdTexts struct {
	list  []mdText
	folds []mdFoldSpan
}

// add files a text and returns its number.
func (x *mdTexts) add(t mdText) int {
	x.list = append(x.list, t)
	return len(x.list)
}

// get returns text n.
func (x *mdTexts) get(n int) mdText { return x.list[n-1] }

// mdAt is where a drawn cell comes from: rune off of text number text, or
// the zero value for furniture. Kept to eight bytes, one per cell.
type mdAt struct{ text, off int32 }

// before orders two places in reading order.
func (p mdAt) before(q mdAt) bool {
	return p.text < q.text || p.text == q.text && p.off < q.off
}

// mdHit is one match: width runes of a text from at on.
type mdHit struct {
	at    mdAt
	width int
}

// mdFind is a tab's search over its page: the hits, and the current one's
// index, -1 for none. query, opts and gen are what they were computed from.
//
// from is where the search goes on from when the hits change: the hit last
// stepped to. Typing another letter must not walk the reader down the page,
// so each query starts looking where the previous one landed.
type mdFind struct {
	valid   bool
	query   string
	opts    FindOptions
	gen     int
	rev     int // the text's revision; a gen is one reading of it
	hits    []mdHit
	rows    []int // each hit's display row, -1 in a closed block; nil = not worked out
	cur     int
	from    mdAt
	fromSet bool
}

// mdReveal is what the next draw should bring into view.
type mdReveal uint8

const (
	mdRevealNone mdReveal = iota
	mdRevealHit           // the current hit
	mdRevealLine          // the caret's source line
)

// ---------------------------------------------------------------------
// The texts
// ---------------------------------------------------------------------

// mdPlainTexts reads a document's texts without drawing it: no theme, no
// syntax colouring, a width that only has to be legal.
func mdPlainTexts(lines []string, toggled map[int]bool) *mdTexts {
	r := newMDRenderer(lines, 80, theme.Default(), toggled)
	r.plain = true
	r.render()
	return r.texts
}

// mdPageTexts are the texts of the page as it stands: the ones a draw
// filed, or a plain reading when none has happened since the page changed.
func (t *Tab) mdPageTexts() *mdTexts {
	if t.mdText == nil || t.mdTextRev != t.EditRev {
		t.mdMarkTop()
		t.setMDTexts(mdPlainTexts(t.Buffer.Lines, t.mdFoldState()))
	}
	return t.mdText
}

// setMDTexts installs the texts read from the buffer as it is now.
func (t *Tab) setMDTexts(x *mdTexts) {
	t.mdPlacesFollow(x)
	t.mdText, t.mdTextRev = x, t.EditRev
	t.mdTextGen++
}

// mdSearch returns every hit of m in x.
func mdSearch(x *mdTexts, m *Matcher) []mdHit {
	if m == nil {
		return nil
	}
	var out []mdHit
	for i, tx := range x.list {
		for _, h := range m.Line(0, tx.s) {
			out = append(out, mdHit{at: mdAt{int32(i + 1), int32(h.Col)}, width: h.Width})
		}
	}
	return out
}

// ---------------------------------------------------------------------
// The tab's search
// ---------------------------------------------------------------------

// mdFinder brings the tab's page search up to date with its query and its
// text, and returns it. Every reader comes through here, so a count and
// the highlights it counts can't disagree.
func (t *Tab) mdFinder() *mdFind {
	f := &t.mdFind
	texts := t.mdPageTexts()
	same := f.valid && f.query == t.FindQuery && f.opts == t.FindOpts
	if same && f.gen == t.mdTextGen {
		return f
	}
	m, _ := NewMatcher(t.FindQuery, t.FindOpts) // a bad pattern matches nothing
	cur, rev := f.cur, f.rev
	*f = mdFind{valid: true, query: t.FindQuery, opts: t.FindOpts, gen: t.mdTextGen, rev: t.mdTextRev,
		hits: mdSearch(texts, m), from: f.from, fromSet: f.fromSet}
	// A new layout of the same page (a resize, a block opened) has the same
	// hits, and the current one stays current. After an edit they may not be the
	// same ones, and from says where it was (mdPlacesFollow).
	if same && rev == t.mdTextRev && cur < len(f.hits) {
		f.cur = cur
		return f
	}
	from := f.from
	if !f.fromSet {
		from = t.mdTopAt()
	}
	f.cur = mdHitFrom(f.hits, from)
	return f
}

// mdHitFrom is the first hit at or after a place, wrapping to the first
// one, or -1 without any.
func mdHitFrom(hits []mdHit, from mdAt) int {
	if len(hits) == 0 {
		return -1
	}
	i := sort.Search(len(hits), func(i int) bool { return !hits[i].at.before(from) })
	return i % len(hits)
}

// mdTopAt is the first text at the top of the pane: where a fresh search
// starts, there being no caret to start from.
func (t *Tab) mdTopAt() mdAt {
	if !t.mdValid || t.mdRev != t.EditRev {
		return mdAt{}
	}
	at, _ := mdFirstAt(t.mdRows, t.MDScroll)
	return at
}

// MDFindFrom makes the search start at a cell of the page, a display row
// and a column of it, rather than at the top of the pane: the start of the
// text the user selected and is now searching for.
func (t *Tab) MDFindFrom(rows []MDRow, row, col int) {
	if row < 0 || row >= len(rows) || col < 0 || col >= len(rows[row].at) {
		return
	}
	if at := rows[row].at[col]; at.text != 0 {
		t.mdFind.from, t.mdFind.fromSet = at, true
	}
}

// mdFindStep makes the hit dir away from the current one current and shows
// it; dir 0 shows the one that is.
func (t *Tab) mdFindStep(dir int) {
	f := t.mdFinder()
	n := len(f.hits)
	if n == 0 {
		return
	}
	t.mdShowHit((max(f.cur, 0) + dir + n) % n)
}

// mdShowHit makes hit i current: any closed block around it opens, the
// caret goes to its source line, and the next draw brings it into view.
func (t *Tab) mdShowHit(i int) {
	f := t.mdFinder()
	h := f.hits[i]
	f.cur, f.from, f.fromSet = i, h.at, true
	tx := t.mdText.get(int(h.at.text))
	for _, line := range tx.closed {
		t.toggleMDFold(line)
	}
	t.Cursor = t.Buffer.Clamp(Position{Line: tx.src})
	t.Anchor = t.Cursor
	t.Carets = nil
	// For the source view, should the reader flip to it (jumpmargin.go).
	t.cursorMoved, t.jumpReveal = true, true
	t.mdAskReveal(mdRevealHit)
}

// mdAskReveal notes what the next draw should show.
func (t *Tab) mdAskReveal(what mdReveal) {
	t.mdReveal, t.mdRevealAbove = what, 0
	t.mdPendingSync, t.mdPendingTop = false, 0
	t.mdJumps++
}

// mdFollowCursor is MarkJump's preview half: something moved the caret to a
// place in the source, and the page goes there too. On a source hit of the
// query, that means the same hit as the page has it.
func (t *Tab) mdFollowCursor() {
	if i := t.FindIndex; i >= 0 && i < len(t.FindMatches) && MatchPosition(t.FindMatches[i]) == t.Cursor {
		if h := t.mdHitOfMatch(i); h >= 0 {
			cursor := t.Cursor
			t.mdShowHit(h)
			t.Cursor, t.Anchor = cursor, cursor // it was put there on purpose
			return
		}
	}
	t.mdAskReveal(mdRevealLine)
}

// mdHitOfMatch finds the page's counterpart of source match i, or -1.
//
// Both sides count the matches belonging to one block of source lines, so
// the third one in a paragraph's source is the third in its text. Markup
// can spoil the count (a match inside a URL is in the source only), and
// then the answer is a neighbour in the same paragraph.
func (t *Tab) mdHitOfMatch(i int) int {
	f, line := t.mdFinder(), t.FindMatches[i].Line
	list := t.mdText.list
	// The block is the last text starting at or above the line. The cells
	// of a table row are several texts with one source line.
	k := sort.Search(len(list), func(k int) bool { return list[k].src > line }) - 1
	if k < 0 {
		return -1
	}
	src := list[k].src
	nth := 0
	for j := i - 1; j >= 0 && t.FindMatches[j].Line >= src; j-- {
		nth++
	}
	return mdNthHit(t.mdText, f.hits, src, nth)
}

// mdNthHit is the index of the nth hit, counted from 0, in the texts that
// start on source line src: the last one there when there are fewer, -1
// when there are none.
func mdNthHit(x *mdTexts, hits []mdHit, src, nth int) int {
	i := sort.Search(len(hits), func(i int) bool { return x.get(int(hits[i].at.text)).src >= src })
	best := -1
	for ; i < len(hits) && nth >= 0 && x.get(int(hits[i].at.text)).src == src; i++ {
		best = i
		nth--
	}
	return best
}

// MDFocusFound shows a hit SearchMarkdown reported, under the query the tab
// now has. A page edited since may not have it any more; the caret's line
// is then the best answer there is.
func (t *Tab) MDFocusFound(src, nth int) {
	if t == nil || t.Buffer == nil {
		return
	}
	f := t.mdFinder()
	if i := mdNthHit(t.mdText, f.hits, src, nth); i >= 0 {
		t.mdShowHit(i)
		return
	}
	t.MoveCursorTo(Position{Line: src}, false)
	t.mdAskReveal(mdRevealLine)
}

// FindCount is the find bar's "cur of total" for the view on screen, cur
// counted from 1: the page's hits on a preview, the buffer's otherwise.
func (t *Tab) FindCount() (cur, total int) {
	if !t.mdView {
		return t.FindIndex + 1, len(t.FindMatches)
	}
	f := t.mdFinder()
	return f.cur + 1, len(f.hits)
}

// ---------------------------------------------------------------------
// Hits on the page
// ---------------------------------------------------------------------

// MDHitRows is the display row of every hit, -1 for one in a closed block.
// It is worked out once per layout: the overflow markers ask every frame.
func (t *Tab) MDHitRows(rows []MDRow) []int {
	f := t.mdFinder()
	if len(f.hits) == 0 {
		return nil
	}
	if f.rows == nil {
		f.rows = mdRowsOf(rows, f.hits)
	}
	return f.rows
}

// mdRowsOf finds the first display row of every hit.
func mdRowsOf(rows []MDRow, hits []mdHit) []int {
	out := make([]int, len(hits))
	first := map[int32]int{} // a text's first hit
	for i := len(hits) - 1; i >= 0; i-- {
		out[i] = -1
		first[hits[i].at.text] = i
	}
	for i, r := range rows {
		text, from := int32(0), -1
		for _, at := range r.at {
			if at.text != text { // most cells carry on the text before them
				text, from = at.text, -1
				if k, ok := first[text]; ok {
					from = k
				}
			}
			if from < 0 {
				continue
			}
			for k := from; k < len(hits) && !at.before(hits[k].at); k++ {
				if out[k] < 0 && hits[k].holds(at) {
					out[k] = i
				}
			}
		}
	}
	return out
}

// holds reports whether a cell is part of the hit.
func (h mdHit) holds(at mdAt) bool {
	return at.text == h.at.text && at.off >= h.at.off && int(at.off-h.at.off) < h.width
}

// at is the index of the hit a cell is part of, or -1.
func (f *mdFind) at(at mdAt) int {
	if at.text == 0 {
		return -1
	}
	i := sort.Search(len(f.hits), func(i int) bool { return at.before(f.hits[i].at) }) - 1
	if i < 0 || !f.hits[i].holds(at) {
		return -1
	}
	return i
}

// MDRevealAbove tells the draw that a box covers the last n rows of the
// pane, so what it was asked to show has to end up above them. It belongs
// to the reveal just asked for and is forgotten with it.
func (t *Tab) MDRevealAbove(n int) { t.mdRevealAbove = max(n, 0) }

// mdSettleReveal scrolls the page, h rows high, to what was asked for. A
// row in view with some context stays where it is; anything else goes a
// third of the way down, the toggle's rule. It never scrolls past the last
// page to manage that: blank rows are not context.
func (t *Tab) mdSettleReveal(rows []MDRow, h int) {
	what := t.mdReveal
	t.mdReveal = mdRevealNone
	row := -1
	switch what {
	case mdRevealHit:
		if hr := t.MDHitRows(rows); t.mdFind.cur >= 0 && t.mdFind.cur < len(hr) {
			row = hr[t.mdFind.cur]
		}
	case mdRevealLine:
		row = MDRowForLine(rows, t.Cursor.Line)
	}
	if row < 0 {
		return
	}
	vis := h - t.mdRevealAbove
	if vis < 1 {
		vis = h
	}
	margin := jumpMarginFor(JumpMargin, vis)
	if row >= t.MDScroll+margin && row < t.MDScroll+vis-margin {
		return
	}
	// The covered rows count as pane at the end of the page: scrolling on
	// is the only way to lift its last lines out from under the box.
	t.MDScroll = max(min(row-vis/3, len(rows)-vis), 0)
}

// ---------------------------------------------------------------------
// Going back
// ---------------------------------------------------------------------

// MDPlace is where a reader is on a preview: the scroll, and which blocks
// are open. The find surfaces take one before they move the page, beside
// the caret and scroll of the source view. The zero value restores nothing.
//
// top is the text the scroll means, since the row number is only good for the
// layout it was read from: a list docked beside the page makes it narrower.
type MDPlace struct {
	set    bool
	scroll int
	top    mdTopMark
	folds  map[int]bool
	rev    int
	jumps  int
}

// MDPlace returns the reader's place, the zero value off a preview.
func (t *Tab) MDPlace() MDPlace {
	if t == nil || !t.mdView {
		return MDPlace{}
	}
	t.mdMarkTop()
	return MDPlace{set: true, scroll: t.MDScroll, top: t.mdTop, folds: maps.Clone(t.mdFoldState()), rev: t.EditRev, jumps: t.mdJumps}
}

// MDJumpedFrom reports whether a search or a jump has moved the page since
// p was taken. Wheeling away does not count: the user did that themselves.
func (t *Tab) MDJumpedFrom(p MDPlace) bool {
	return t.mdView && p.set && t.mdJumps != p.jumps
}

// MDReturnTo puts the page back to p. It does nothing on a tab that is no
// longer a preview.
func (t *Tab) MDReturnTo(p MDPlace) {
	if t == nil || !t.mdView || !p.set {
		return
	}
	if p.rev == t.EditRev && !maps.Equal(p.folds, t.mdFoldState()) {
		t.mdFolds, t.mdFoldsRev = maps.Clone(p.folds), t.EditRev
		t.InvalidateMarkdown()
	}
	t.mdReveal = mdRevealNone
	t.MDScrollTo(p.scroll)
	if p.rev != t.EditRev || !p.top.set || t.mdSeen.rev != p.rev {
		return
	}
	t.mdTop = p.top
	if t.mdValid {
		t.mdRestoreTop() // else the next layout does
	}
}

// ---------------------------------------------------------------------
// Searching a page that isn't open
// ---------------------------------------------------------------------

// MDFound is one hit on a page: the source line its text starts on, which
// of that line's hits it is, and the text with the match in it. Src and Nth
// are what MDFocusFound takes, being true of the page at any width.
type MDFound struct {
	Src, Nth   int
	Text       string
	Col, Width int
}

// SearchMarkdown finds every hit of m on the page lines would be drawn as,
// closed blocks included. It touches no tab, so it may run anywhere.
func SearchMarkdown(lines []string, m *Matcher) []MDFound {
	x := mdPlainTexts(lines, nil)
	var out []MDFound
	for _, h := range mdSearch(x, m) {
		tx := x.get(int(h.at.text))
		nth := 0
		if n := len(out); n > 0 && out[n-1].Src == tx.src {
			nth = out[n-1].Nth + 1
		}
		out = append(out, MDFound{Src: tx.src, Nth: nth, Text: tx.s, Col: int(h.at.off), Width: h.width})
	}
	return out
}

// closedWith is the closed blocks around a text inside one more of them.
func closedWith(outer []int, line int) []int {
	return append(slices.Clip(outer), line)
}
