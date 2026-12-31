// =============================================================================
// File: internal/editor/views.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// views.go lets one file be looked at in two places (N-182): several Tabs that
// embed the same Doc. The text, its history and its dirty dot are shared by
// construction. What needs work is everything a view says in terms of LINES AND
// COLUMNS: an edit made through one view moves the text under the others, and
// their carets, selections and scroll positions have to go with it.
//
// # How a view follows
//
// The positions are worked out from what the text looks like before and after,
// never shifted by the edit that did it. That is the bookmarks' rule
// (bookmark.go) and holds for their reason: undo, a reload, a formatter run and
// MoveLines rewrite lines without going through any primitive that could report
// what it moved.
//
//	Doc.viewLines   the text every view's positions are right for
//	      │
//	      │  an edit through view A: A moves its own caret, as ever
//	      ▼
//	textChanged()   lineHunks(viewLines, buffer) → the lines that changed
//	      │
//	      ├──► every view but A: follow(hunks)
//	      └──► viewLines = the buffer
//
// # Why at the edit, not at the next draw
//
// Bookmarks catch up when they are next read. A view could do the same, but it
// would then be WRONG in between, and a view is not only read: it is typed
// into. A key that reached a view before it had caught up would edit the wrong
// place, and one whose caret had just been set by hand would have it "corrected"
// a second time. So the others follow inside textChanged, which every mutator
// has to call anyway for the revision to move. A file with one view pays a
// length check there.
//
// A view that shows the markdown PREVIEW is the exception, for the opposite
// reason: nothing is typed into it, and its places are found on rows that an edit
// hasn't made yet. They catch up when the page is next laid out
// (markdownplace.go).
//
// The cost with two is one compare per line and edit, by pointer for the lines
// the edit left alone. That is what a bookmarked file pays already.

package editor

import (
	"strings"
	"unicode/utf8"
)

// NewView returns another view of t's file, starting where t stands: same
// caret, selection and scroll position, same wrapping. The two share everything
// a Doc holds and go their own ways in everything else.
//
// It opens on the text even when t shows a markdown preview: a page beside its
// source is what a second view of one is for. It starts at what is at the top of
// the page then, since the caret of the text underneath is wherever it was before
// the reader scrolled. The app wires a view up like any tab (DecoSources); nothing
// about that is copied, since a source may have been made for t.
func (t *Tab) NewView() *Tab {
	v := &Tab{
		Doc:    t.Doc,
		Cursor: t.Cursor, Anchor: t.Anchor,
		ScrollY: t.ScrollY, ScrollX: t.ScrollX,
		softWrap:      t.softWrap,
		WordHighlight: t.WordHighlight,
	}
	if line, ok := t.mdTopLine(); ok {
		v.Cursor = Position{Line: line}
		v.Anchor = v.Cursor
		v.ScrollY, v.ScrollX = line, 0
	}
	if len(t.views) == 0 {
		t.views = []*Tab{t}
		t.viewLines = cloneLines(t.bufferLines())
	}
	t.views = append(t.views, v)
	return v
}

// CloseView takes t off its file, which the remaining views go on showing. It
// does nothing for a file's only view: closing that is closing the file. t must
// not be edited afterwards, as nothing would follow it.
func (t *Tab) CloseView() {
	if len(t.views) < 2 {
		return
	}
	// A step t left open needs nothing: undoOpenBy still has its caret, where
	// t's last edit left it, and the next edit is by another view and so
	// starts a step of its own.
	rest := make([]*Tab, 0, len(t.views)-1)
	for _, v := range t.views {
		if v != t {
			rest = append(rest, v)
		}
	}
	if len(rest) < 2 {
		rest, t.viewLines = nil, nil
	}
	t.views = rest
}

// SwapViews exchanges what t and o, two views of one file, show: caret,
// selection, scroll, find, everything a Tab holds and its Doc doesn't. The app
// keeps one *Tab per file for as long as the file is open, and much of it holds
// on to that pointer (tab groups, a list's origin, a disk conflict). So when the
// user goes from one view to the other it isn't the pointer that changes but what
// is behind it, and the file's Tab is always the view being worked in.
func (t *Tab) SwapViews(o *Tab) {
	if t == o || t.Doc != o.Doc {
		return
	}
	*t, *o = *o, *t
	// The one place that remembers a view by pointer means the caret in it.
	switch t.undoOpenBy {
	case t:
		t.undoOpenBy = o
	case o:
		t.undoOpenBy = t
	}
}

// ViewCount is how many views t's file has, t included.
func (t *Tab) ViewCount() int {
	return max(len(t.views), 1)
}

// textChanged is the last word of everything that changes what the buffer
// says: the revision moves on, and the file's other views follow. Call it once
// the buffer holds the new text. EditRev is bumped nowhere else
// (TestTextChanged_IsTheOnlyBump).
func (t *Tab) textChanged() {
	t.EditRev++
	t.syncViews()
}

// syncViews brings every other view of the file from viewLines to the buffer.
// It is put off while a multi-caret fan-out runs a primitive per caret
// (undoSuppress; applyAtCarets does it once at the end), and between the two
// halves of typing over a selection (viewsWait).
func (t *Tab) syncViews() {
	if len(t.views) < 2 || t.undoSuppress || t.viewsWait {
		return
	}
	now := t.bufferLines()
	hunks := lineHunks(t.viewLines, now)
	if len(hunks) == 0 {
		return
	}
	for _, v := range t.views {
		if v != t {
			v.follow(hunks)
		}
	}
	t.viewLines = applyHunks(t.viewLines, hunks, true)
}

// follow moves everything t knows by line and column across hunks, an edit made
// through another view. The buffer already holds the new text.
//
// cursorMoved is left as it is: the view shows what it showed, and must not
// scroll because somebody typed elsewhere.
func (t *Tab) follow(hunks []undoHunk) {
	now := t.bufferLines()
	if len(now) == 0 {
		return
	}
	t.Cursor, t.Anchor = moveCaret(t.Cursor, t.Anchor, hunks, now)
	for i, c := range t.Carets {
		t.Carets[i].Cursor, t.Carets[i].Anchor = moveCaret(c.Cursor, c.Anchor, hunks, now)
	}
	t.normalizeCarets()
	// The line at the top stays at the top. Lines put in right above it are
	// above the view.
	t.ScrollY = movePos(Position{Line: t.ScrollY}, hunks, now, false).Line
	t.followMatches(hunks)
	// Ghost text belongs to the revision it was asked for.
	t.Ghost = nil
}

// followMatches keeps the find tints on the text they were found in. Hits on a
// line that changed are dropped rather than looked for again: a search per key
// typed in the other view would be a scan of the whole file, and a hit nobody
// has searched for since the edit isn't shown in a file with one view either.
func (t *Tab) followMatches(hunks []undoHunk) {
	if len(t.FindMatches) == 0 {
		return
	}
	current := t.FindIndex
	t.FindIndex = -1
	// A new slice: the app holds on to a tab's list to put it back later.
	kept := make([]Match, 0, len(t.FindMatches))
	for i, m := range t.FindMatches {
		line, ok := unchangedLine(m.Line, hunks)
		if !ok {
			continue
		}
		if i == current {
			t.FindIndex = len(kept)
		}
		m.Line = line
		kept = append(kept, m)
	}
	t.FindMatches = kept
	if t.FindIndex < 0 {
		t.FindIndex = FirstMatchAtOrAfter(kept, t.Cursor)
	}
}

// moveCaret moves a caret and its selection across hunks. Text typed right at
// either end of a selection stays outside it, and text typed right at a bare
// caret goes after it: a caret moves only when something in front of it did.
func moveCaret(cursor, anchor Position, hunks []undoHunk, now []string) (Position, Position) {
	return movePos(cursor, hunks, now, posLess(cursor, anchor)),
		movePos(anchor, hunks, now, posLess(anchor, cursor))
}

// unchangedLine is where line went, or false if the edit touched it.
func unchangedLine(line int, hunks []undoHunk) (int, bool) {
	shift := 0
	for _, h := range hunks {
		if line < h.at {
			break
		}
		if line < h.at+len(h.removed) {
			return 0, false
		}
		shift += len(h.inserted) - len(h.removed)
	}
	return line + shift, true
}

// movePos is where p, a position in the text before hunks, is in now, the text
// after them. behind says which side of text put in exactly at p it ends up on:
// in front of it (false) or behind it (true).
func movePos(p Position, hunks []undoHunk, now []string, behind bool) Position {
	if line, ok := unchangedLine(p.Line, hunks); ok {
		p.Line = line
		return p
	}
	shift := 0
	for _, h := range hunks {
		if p.Line < h.at+len(h.removed) {
			at := h.at + shift
			if line, ok := movedLine(h.removed[p.Line-h.at], at+p.Line-h.at, hunks); ok {
				p.Line = line
				return p
			}
			return posInHunk(p, h, at, now, behind)
		}
		shift += len(h.inserted) - len(h.removed)
	}
	return p // not reached: unchangedLine has said p is in one of them
}

// movedLine looks for text among all the lines the edit put in, nearest to want:
// a line that left one place and is in another was moved (Alt+Up, or an undo of
// it). All the hunks, not just the one it left, because equal lines in a block
// that moved cut it into several. A blank line is the same as any other, so
// finding one says nothing.
func movedLine(text string, want int, hunks []undoHunk) (int, bool) {
	if strings.TrimSpace(text) == "" {
		return 0, false
	}
	best, off, shift := 0, -1, 0
	for _, h := range hunks {
		for k, ln := range h.inserted {
			if ln != text {
				continue
			}
			line := h.at + shift + k
			if d := max(line-want, want-line); off < 0 || d < off {
				best, off = line, d
			}
		}
		shift += len(h.inserted) - len(h.removed)
	}
	return best, off >= 0
}

// posInHunk is movePos for a line that isn't in the text any more; at is its
// hunk's first line in now.
//
// Nothing came in its place: if a line like it is left right beside the gap,
// that is where p is, since of two equal lines a diff can't say which was
// deleted. Else p is where the lines were.
//
// Something did: seen as one run of text, an edit leaves a front and a back
// alone, and p stays with whichever it is in.
//
//	removed   f o o ( a b c ) ;     p in the front: same line, same column
//	inserted  f o o ( x ⏎           p in the back: as far from the end of the
//	          y ) ;                 last line as it was
//	          └ front   └ back      p between: held to what is new there
//
// Where as many lines came as went, each is taken with the one in its place, so
// commenting out a block leaves a caret in the middle of it on its character.
func posInHunk(p Position, h undoHunk, at int, now []string, behind bool) Position {
	j := p.Line - h.at
	if len(h.inserted) == 0 {
		text := h.removed[j]
		switch {
		case at > 0 && now[at-1] == text:
			return Position{Line: at - 1, Col: p.Col}
		case at < len(now) && now[at] == text:
			return Position{Line: at, Col: p.Col}
		case at < len(now):
			return Position{Line: at}
		}
		last := len(now) - 1
		return Position{Line: last, Col: utf8.RuneCountInString(now[last])}
	}

	old, new := h.removed, h.inserted
	if len(old) == len(new) {
		old, new, at, j = old[j:j+1], new[j:j+1], at+j, 0
	}
	oldLast, newLast := len(old)-1, len(new)-1
	pre := commonPrefixLen(old[0], new[0])
	// What the front has taken can't be in the back too, on the side where
	// both are on one line.
	a, b := old[oldLast], new[newLast]
	if oldLast == 0 {
		a = a[pre:]
	}
	if newLast == 0 {
		b = b[pre:]
	}
	suf := commonSuffixLen(a, b)

	frontEnd := utf8.RuneCountInString(new[0][:pre])
	backLen := utf8.RuneCountInString(b[len(b)-suf:])
	newWidth := utf8.RuneCountInString(new[newLast])
	fromEnd := utf8.RuneCountInString(old[oldLast]) - p.Col
	inFront := j == 0 && p.Col <= frontEnd
	inBack := j == oldLast && fromEnd <= backLen
	if inBack && (behind || !inFront) {
		return Position{Line: at + newLast, Col: newWidth - fromEnd}
	}
	if inFront {
		return Position{Line: at, Col: p.Col}
	}

	// Between the two. Line for line and column for column as far as what is
	// new there reaches.
	q := Position{Line: min(j, newLast)}
	q.Col = min(p.Col, utf8.RuneCountInString(new[q.Line]))
	if lo := (Position{Line: 0, Col: frontEnd}); posLess(q, lo) {
		q = lo
	}
	if hi := (Position{Line: newLast, Col: newWidth - backLen}); posLess(hi, q) {
		q = hi
	}
	q.Line += at
	return q
}
