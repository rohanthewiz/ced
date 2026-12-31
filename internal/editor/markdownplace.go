// =============================================================================
// File: internal/editor/markdownplace.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownplace.go keeps a reader's PLACE on a preview while the page changes
// under them: which text is at the top of the pane, which blocks they opened,
// and which find hit is the current one.
//
// All three are kept in terms that a new layout or an edit makes wrong. The
// scroll is a display row, a hit is the number of a text, an opened block is a
// source line. So a resize sent the page somewhere else, and an agent rewriting
// the document being read moved it and closed its blocks. The same goes for the
// page beside its source in a second view (N-182), once per key typed.
//
// # The place is a piece of text
//
// The renderer stamps every cell with the text it is from and how far into it
// (mdAt, markdownfind.go), and those numbers don't depend on the width or on
// which blocks are open. So the top of the page is a stamp, and a new layout is
// scrolled to the row that holds it:
//
//	            old rows            new rows
//	MDScroll →  ▎ to read on   ┐    Press space to
//	            (7,12)         └──► read on              ← MDScroll
//
// An edit renumbers the texts. A text knows its source line, though, and lines
// can be followed across a change by content, as everything else in this
// package is (lineHunks, views.go): stamp → line → line after the edit → stamp.
//
// # When
//
// When the page is next laid out or its texts are next read, not at the edit
// (which is what follow in views.go does for a caret). The other way round is
// needed there because a view is typed into and must never be wrong. Nothing is
// typed into a page, its places are read only together with its rows, and at the
// edit there are no new rows to find a place on.
//
// # Blocks err towards closed
//
// A closed block may hold the answer to an exercise, so opening the wrong one is
// worse than closing the right one. Every block's tag looks alike, and in a
// book of exercises so does every summary; a diff that sees one of two such
// blocks deleted can't say which. An opened block therefore has to be recognised
// by what is IN it (mdCarryFolds).

package editor

import (
	"slices"
	"sort"
	"strings"
)

// mdSeen is the text the places on a tab's page are right for: the source, and
// the page's texts read from it.
type mdSeen struct {
	lines []string
	texts *mdTexts // nil when nothing has been read yet
	rev   int
}

// mdTopMark is the text at the top of the page as last laid out: the first one
// at or below the top row, delta rows down. scroll is the MDScroll it goes with;
// any other means the reader has scrolled since and the mark is out of date.
//
// It is kept, not worked out again for each layout, because that would lose a
// little every time: the row holding the middle of a sentence starts before it,
// so a mark taken from that row is earlier in the text. Dragging a pane's edge
// lays the page out dozens of times and would creep towards its start.
type mdTopMark struct {
	set    bool
	at     mdAt
	delta  int
	scroll int
}

// mdFoldSpan is one collapsible block of a document, by source line: its opening
// is [line, body), what it holds is [body, end). The closing tag, where the
// block has one, is the last line of that.
type mdFoldSpan struct{ line, body, end int }

// ---------------------------------------------------------------------
// The top of the page
// ---------------------------------------------------------------------

// mdMarkTop notes the text at the top of the page. Call it while the rows on
// screen are still there and before anything replaces them.
//
// A page at its very top has no mark: it stays there. Somebody who hasn't
// scrolled is at the start of the document, whatever is put in there.
func (t *Tab) mdMarkTop() {
	if t.MDScroll > 0 && t.mdTop.set && t.mdTop.scroll == t.MDScroll {
		return
	}
	t.mdTop = mdTopMark{}
	if t.MDScroll <= 0 || !t.mdValid || t.mdSeen.rev != t.mdRev {
		return
	}
	if at, row := mdFirstAt(t.mdRows, t.MDScroll); at.text != 0 {
		t.mdTop = mdTopMark{set: true, at: at, delta: row - t.MDScroll, scroll: t.MDScroll}
	}
}

// mdRestoreTop scrolls the rows just laid out to the mark.
func (t *Tab) mdRestoreTop() {
	if !t.mdTop.set {
		return
	}
	row := mdRowHolding(t.mdRows, t.mdTop.at)
	if row < 0 { // in a block that is closed now
		row = MDRowForLine(t.mdRows, t.mdSeen.texts.get(int(t.mdTop.at.text)).src)
	}
	t.MDScroll = max(row-t.mdTop.delta, 0)
	t.mdTop.scroll = t.MDScroll
	// Text put in between the top row, a border or a blank, and the marked text
	// is what the reader has at the top now. Holding on to the old mark would
	// push the page down as that text grows.
	if at, _ := mdFirstAt(t.mdRows, t.MDScroll); at.text != t.mdTop.at.text {
		t.mdTop = mdTopMark{}
	}
}

// mdTopLine is the source line of what is at the top of the page: line 0 for a
// page that hasn't been scrolled, for mdMarkTop's reason. It reports false when t
// shows no page, or one that is still to be laid out or scrolled.
func (t *Tab) mdTopLine() (int, bool) {
	if !t.mdView || !t.mdValid || t.mdRev != t.EditRev || t.mdPendingSync || t.mdPendingTop > 0 {
		return 0, false
	}
	if t.MDScroll <= 0 {
		return 0, true
	}
	if at, _ := mdFirstAt(t.mdRows, t.MDScroll); at.text != 0 {
		return t.mdText.get(int(at.text)).src, true
	}
	return max(MDLineForRow(t.mdRows, t.MDScroll), 0), true
}

// mdFirstAt is the first stamped cell at or below a row, and the row it is on.
func mdFirstAt(rows []MDRow, from int) (mdAt, int) {
	for i := max(from, 0); i < len(rows); i++ {
		for _, at := range rows[i].at {
			if at.text != 0 {
				return at, i
			}
		}
	}
	return mdAt{}, 0
}

// mdRowHolding is the row a place in a text was laid out on, -1 when the text
// isn't drawn. Wrapping drops the blanks it breaks at, so the place itself may
// have no cell; the row is the last one that starts at or before it.
func mdRowHolding(rows []MDRow, want mdAt) int {
	found := -1
	for i, r := range rows {
		for _, at := range r.at {
			if at.text != want.text {
				continue
			}
			if at.off <= want.off || found < 0 {
				found = i
			}
			break // the row's first cell of this text says it all
		}
	}
	return found
}

// ---------------------------------------------------------------------
// Across an edit
// ---------------------------------------------------------------------

// mdPlacesFollow moves the tab's places to x, the texts of the buffer as it is
// now. Everything that installs new texts comes through setMDTexts and so here.
func (t *Tab) mdPlacesFollow(x *mdTexts) {
	was, lines := t.mdSeen, t.bufferLines()
	if was.texts != nil && was.rev == t.EditRev {
		return // the same text, laid out again: its places are still right
	}
	t.mdSeen = mdSeen{lines: cloneLines(lines), texts: x, rev: t.EditRev}
	if was.texts == nil {
		return
	}
	hunks := lineHunks(was.lines, lines)
	move := func(at mdAt) mdAt { return mdMoveAt(at, was.texts, x, hunks, lines) }
	if t.mdTop.set {
		t.mdTop.at = move(t.mdTop.at)
		t.mdTop.set = t.mdTop.at.text != 0
	}
	// The search goes on from the hit it was at, stepped to or not: the reader
	// saw that one marked.
	f := &t.mdFind
	if f.valid && f.cur >= 0 && f.cur < len(f.hits) {
		f.from, f.fromSet = f.hits[f.cur].at, true
	}
	if f.fromSet {
		f.from = move(f.from)
	}
}

// mdMoveAt is where a place in the texts was is in the texts now, given the
// hunks between their sources and the source as it is now (lines). It is the
// zero value only when the page has no text left.
func mdMoveAt(at mdAt, was, now *mdTexts, hunks []undoHunk, lines []string) mdAt {
	if at.text == 0 || int(at.text) > len(was.list) || len(now.list) == 0 {
		return mdAt{}
	}
	if len(hunks) == 0 {
		return at
	}
	old := was.get(int(at.text))
	line := movePos(Position{Line: old.src}, hunks, lines, false).Line
	first := sort.Search(len(now.list), func(k int) bool { return now.list[k].src >= line })
	if first == len(now.list) || now.list[first].src != line {
		// No text starts on that line. A blank one is what a deleted block left,
		// and what stood below it moves up. Any other is inside the text that
		// starts above it, which its block was joined to.
		if first > 0 && (first == len(now.list) || strings.TrimSpace(lines[line]) != "") {
			first--
		}
		return mdAt{text: int32(first + 1)}
	}
	// The cells of a table row are several texts on one line.
	k := first
	for i := int(at.text) - 1; i > 0 && was.list[i-1].src == old.src; i-- {
		if k+1 < len(now.list) && now.list[k+1].src == line {
			k++
		}
	}
	off := int(at.off)
	if s := now.list[k].s; s != old.s {
		// A caret in a changed line has the same question to answer.
		edit := []undoHunk{{removed: []string{old.s}, inserted: []string{s}}}
		off = movePos(Position{Col: off}, edit, []string{s}, false).Col
	}
	return mdAt{text: int32(k + 1), off: int32(off)}
}

// ---------------------------------------------------------------------
// The blocks the reader opened
// ---------------------------------------------------------------------

// mdCarryFolds is the toggled set for the text as it is now, worked out from
// the one for the text it was made on.
//
// A block is the same one when it opens with the same lines and either some
// line it holds is still in it, or both its ends are still where the edit left
// them. The first alone would lose a block whose one line was rewritten; the
// second alone would take a neighbour for a deleted block, as every tag is the
// same line.
func (t *Tab) mdCarryFolds() map[int]bool {
	was := t.mdSeen
	if len(t.mdFolds) == 0 || was.texts == nil || was.rev != t.mdFoldsRev {
		return nil
	}
	now := t.bufferLines()
	hunks := lineHunks(was.lines, now)
	out := map[int]bool{}
	var spans []mdFoldSpan // the blocks there are now, read when first needed
	for _, f := range was.texts.folds {
		if !t.mdFolds[f.line] {
			continue
		}
		// An edit somewhere else, or within one of its lines, is the usual one,
		// and takes no reading of the page.
		if line, ok := mdFoldWhole(was.lines, now, f, hunks); ok {
			out[line] = true
			continue
		}
		if spans == nil {
			spans = mdPlainTexts(now, nil).folds
		}
		best, held := -1, 0
		for i, g := range spans {
			if !slices.Equal(was.lines[f.line:f.body], now[g.line:g.body]) {
				continue
			}
			// Of a block and one inside it that opens the same way, the outer
			// holds at least as much; the inner is the better answer to a tie.
			n := mdFoldKept(was.lines, f, g, hunks)
			if n > held || n > 0 && n == held && g.end-g.body < spans[best].end-spans[best].body {
				best, held = i, n
			}
		}
		if best >= 0 {
			out[spans[best].line] = true
		}
	}
	return out
}

// mdFoldWhole is where block f went when it went as one piece, with its opening
// as it was.
func mdFoldWhole(was, now []string, f mdFoldSpan, hunks []undoHunk) (int, bool) {
	line, _ := keptLine(f.line, hunks)
	for k := f.line; k < f.end; k++ {
		if to, ok := keptLine(k, hunks); !ok || to != line+k-f.line {
			return 0, false
		}
	}
	return line, slices.Equal(was[f.line:f.body], now[line:line+f.body-f.line])
}

// mdFoldKept counts the lines block f held that g holds now. Blank lines and
// the closing tag say nothing about which block it is; two blocks whose ends
// both stayed put count as sharing one line, for want of better.
func mdFoldKept(was []string, f, g mdFoldSpan, hunks []undoHunk) int {
	n := 0
	for k := f.body; k < f.end; k++ {
		if s := strings.TrimSpace(was[k]); s == "" || strings.HasSuffix(strings.ToLower(s), "</details>") {
			continue
		}
		if to, ok := keptLine(k, hunks); ok && to >= g.body && to < g.end {
			n++
		}
	}
	if n > 0 {
		return n
	}
	head, okHead := unchangedLine(f.line, hunks)
	tail, okTail := unchangedLine(f.end-1, hunks)
	if okHead && okTail && head == g.line && tail == g.end-1 {
		return 1
	}
	return 0
}

// keptLine is where a line went: unchangedLine, or its own place among as many
// lines as came instead of it, which is a line edited rather than replaced.
func keptLine(line int, hunks []undoHunk) (int, bool) {
	shift := 0
	for _, h := range hunks {
		if line < h.at {
			break
		}
		if line < h.at+len(h.removed) {
			return line + shift, len(h.removed) == len(h.inserted)
		}
		shift += len(h.inserted) - len(h.removed)
	}
	return line + shift, true
}
