// =============================================================================
// File: internal/editor/syntax.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// syntax.go decides WHEN a tab re-runs Chroma, and keeps the cached style
// grid paintable in the meantime.
//
// The problem it solves: Highlight is O(file). It tokenises the whole
// buffer and allocates a per-rune style grid, and Render used to call it
// on every frame where StyleStale was set — which every buffer mutation
// sets. So a single typed rune re-lexed the entire file. Measured on
// ced's own internal/app/app.go (3831 lines): ~70ms and 36MB of garbage
// PER KEYSTROKE, which is ~14fps typing before any SSH latency is added.
//
// Chroma has no incremental API, so the fix is not incremental lexing —
// it's asking for the re-lex less often, and making the answer we paint
// from in the meantime indistinguishable from a fresh one:
//
//	 intra-line edit          structural edit
//	(typing, backspace)     (Enter, paste, undo,
//	       │                 line ops, reload…)
//	       ▼                        │
//	patch the grid                  │
//	in place, defer                 ▼
//	       │                  re-lex on the
//	       │                  next render
//	       ▼
//	── SyntaxSettle idle ──►  re-lex on the next render
//
// Two rules make that safe:
//
//   - ONLY intra-line edits defer. Anything that changes the line
//     structure — Enter, a multi-line paste, undo, a line op, a reload —
//     re-lexes immediately, because a grid whose rows no longer line up
//     with the buffer's rows would repaint the whole screen below the
//     edit in the wrong colors. That boundary is free: it's the same
//     "structural" cut the undo grouping already makes, and it means the
//     deferral covers exactly the keystrokes that arrive dozens per
//     second and skips the ones that arrive once a line.
//
//   - An intra-line edit PATCHES the row it touched (stylesAfterInsert /
//     stylesAfterDelete splice the row's style slice by the same number
//     of runes the buffer changed). Without that, everything after the
//     caret would smear one column sideways for the length of the settle
//     window. Newly typed runes inherit the style of their left
//     neighbour, which is what you want: a character typed inside a
//     string stays string-colored until the real lex confirms it.
//
// The settle timer itself lives in the app layer (app/syntax.go) — the
// editor has no event loop to wake itself from. It arms only while a tab
// is actually waiting, per the standing rule that an event-driven editor
// must never hold a repeating timer while idle.
//
// Since N-128 line splits and joins patch too (patchRowsInsert / Delete,
// below), and a buffer over InlineLexBytes is lexed OFF the loop, so
// "re-lex on the next render" became "re-lex in ~100-200 ms, painting the
// old grid meanwhile". For an edit no patch covers (undo, a line op, a
// reload, a multi-edit) the old grid's rows no longer line up with the
// buffer's, and every line below an inserted or removed one would wear
// its neighbour's colours for that moment. So InvalidateStyles REALIGNS
// the grid by content first (N-149):
//
//	classLines   a b c X d e      the text each row was lexed from
//	buffer       a b c Y Z d e    (kept in step by the patches)
//	                   └┬┘        lineHunks: the undo layer's prefix /
//	grid rows    a b c · · d e    suffix trim + patience middle
//
// Unchanged lines keep their rows, and so do lines the edit MOVED or
// DUPLICATED; a changed line keeps the classes of the runes it shares at
// its ends with the line it replaced, and the rest of it is plain until
// the lex lands (realignedGrid). A class only ever stays with the very
// character it was lexed for.
//
// The off-loop lex left one cost that grows with the file: CPU, and about
// 350KB of short-lived garbage per KB, paid on EVERY re-lex. Since N-150
// that cost is bounded per tab rather than by a small size cap. After a
// lex that took d, the next one waits lexBackoff×d (lexHold), so a big
// file keeps colours (MaxHighlightBytes is now 2MB) while its re-lexing
// takes at most about a quarter of one core.
package editor

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// SyntaxSettle is how long the buffer must be quiet before a deferred
// re-lex runs. 150ms is under the threshold where a color correction
// reads as a change rather than as lag, and comfortably longer than the
// gap between keystrokes in a typing burst — so a burst of any length
// pays for exactly one re-lex, at its end.
//
// A package var rather than a const purely so tests can collapse the
// window and assert the settled state without sleeping. It is not a user
// setting and nothing in the editor writes it.
var SyntaxSettle = 150 * time.Millisecond

// MaxHighlightBytes is the file size above which a tab is opened with
// highlighting off entirely (N-150: 2MB, raised from 512KB).
//
// The old 512KB cap guarded against two costs that no longer exist. A
// re-lex used to run ON the loop, a visible freeze (~270 ms at 512KB).
// Since N-128 anything over InlineLexBytes is lexed off the loop. The
// grid used to cost 72 bytes a rune, and since N-129 it costs one. What
// is left is the lex itself, which grows linearly with the file and is
// paid on every re-lex. Measured on synthetic Go (HighlightClasses, dev
// Mac):
//
//	size    lex      allocated   peak live heap   grid
//	512KB   436 ms   180 MB      ~10 MB           1.0 MB
//	2MB     1.7 s    715 MB      ~29 MB           4.1 MB
//	4MB     3.4 s    1.4 GB      —                8.2 MB
//
// The allocation is short-lived garbage, not memory the editor holds.
// Its RATE is what needs bounding, and the lex throttle does that
// (lexBackoff): however big the file, re-lexing takes at most about a
// quarter of one core. 2MB keeps a first open's plain-text wait under
// two seconds. Past it, plain text that is there at once beats colours
// that arrive seconds later and are seconds stale after every edit.
const MaxHighlightBytes = 2 << 20

// lexBackoff is the lex throttle (N-150). After an off-loop lex that
// took d, the tab's next one may not START until lexBackoff×d after the
// last one LANDED. The lexing goroutine therefore runs at most
// 1/(1+lexBackoff) of the time, a quarter of one core at 3, whether the
// lexes come from typing pauses or a burst of undos. (One lex in flight
// at a time already stopped them stacking up, but nothing stopped them
// running back to back.)
//
//	lex (d) ─┐      held: lexBackoff × d       ┌─ next lex may start
//	─────────┴─────────────────────────────────┴──────────────────►
//	       landed                            landed + 3d
//
// It scales itself. The measured cost is that lex on this machine under
// this load, so a slow machine waits longer and a fast one shorter, with
// no size table to tune. Small files never notice: a 64KB file lexes in
// ~50 ms, so it is held back ~150 ms, about the settle window it already
// waited. Only files that lex off the loop are throttled. Render's inline
// lex (≤ InlineLexBytes) is a frame or two and runs as soon as it is due.
//
// A big file's colours therefore catch up a few seconds after an edit
// instead of 150 ms after it. The patched / realigned grid (N-128, N-149)
// is what makes that wait look right.
const lexBackoff = 3

// InvalidateStyles marks the cached grid stale and requires a full
// re-lex on the next render. This is the DEFAULT contract for anything
// that mutates the buffer — the deferred path below is the opt-in, taken
// only by edits that provably keep the grid's rows aligned with the
// buffer's. Exported for callers outside the package that rewrite a
// tab's buffer behind its mutators.
//
// Every caller invalidates AFTER the mutation, which is what lets it
// realign the grid it leaves behind (N-149): a big buffer's lex runs off
// the loop, and the frames until it lands paint this grid. A small one
// is re-lexed by the very next Render, so its realign is wasted work —
// one O(lines) compare, kept rather than special-cased so there is a
// single path to reason about.
func (t *Tab) InvalidateStyles() {
	t.StyleStale = true
	t.styleDefer = false
	t.realignClasses()
}

// installClasses adopts grid as a fresh lex of the buffer as it stands
// now — Render's inline lex and AdoptClasses — and records the text it
// describes, which is what a later realign diffs against. classLines'
// own array is reused: it is private to this file.
func (t *Tab) installClasses(grid [][]SynClass) {
	t.Classes = grid
	t.classLines = append(t.classLines[:0], t.Buffer.Lines...)
	t.StyleStale = false
	t.styleDefer = false
}

// realignClasses re-fits the grid's rows to the buffer after an edit no
// row patch covered (N-149; the diagram is in the header). The diff is
// lineHunks — the undo layer's, not a second differ — between classLines
// and the buffer, so a pointer compare per untouched line for the common
// small edit, and the patience differ only for a large shifted middle (a
// formatter's reload). Afterwards classLines is the buffer: the realigned
// rows describe it, give or take the plain ones.
//
// Without a record of what the rows describe (a grid set by hand, or a
// record a patch had to drop) there is nothing to align against, and the
// grid is left as it was — the behaviour before N-149.
func (t *Tab) realignClasses() {
	if t.Classes == nil || t.Buffer == nil || t.SyntaxOff {
		return
	}
	old := t.classLines
	if len(old) != len(t.Classes) {
		return
	}
	now := t.Buffer.Lines
	if hunks := lineHunks(old, now); len(hunks) > 0 {
		t.Classes = realignedGrid(t.Classes, now, hunks)
	}
	// Refreshed even with no hunks: a whole-buffer rewrite (ReloadAsEdit)
	// re-creates equal lines as new strings, and holding the old ones
	// would keep the previous text alive and the next compare slow.
	t.classLines = append(old[:0], now...)
}

// realignedGrid builds the grid for now out of rows, the grid of the
// lines hunks were diffed from (lineHunks(old, now)). Lines outside every
// hunk keep their rows. A line a hunk inserted gets, in this order — and
// always so that a class stays with the very character it was lexed for:
//
//   - the row of a line the edit REMOVED with the same text: a MOVED line
//     (Move line up/down and its undo, a block a formatter reordered).
//     Searched across every hunk, because the patience differ reports a
//     move as an insertion in one place and a removal in another.
//   - inside a pure insertion, the row of the line len(inserted) above it
//     when that line has the same text: a DUPLICATED run (Duplicate line
//     puts the copy right below its source).
//   - a row CARRIED from the lines it replaced (carriedRow): the runes it
//     shares at the front with the hunk's removed line at the same offset
//     from the top, and at the back with the one at the same offset from
//     the bottom, keep their classes; the runes between are plain. That
//     makes the commonest undo — of a typing run, one line changed in
//     place — come back exact, and the undo of a mid-line Enter (two
//     lines joined) takes the head's classes from the first and the
//     tail's from the second, as patchRowsDelete does going forward.
//   - else nil: plain until the lex lands — the honest answer for text no
//     lex has seen. A row from a neighbour would paint colours that
//     belong to other characters, which is the very artifact this fixes.
//
// When no hunk changes the line count — the undo of a typing run, a line
// move, a comment toggle — every row keeps its index, so rows is
// rewritten IN PLACE: O(change), as the single-row patches are, instead
// of a fresh outer slice per Alt+Up (~200KB on a 256KB file). That is
// safe because the pool copied the removed rows' headers and each hunk's
// old rows are copied before it is overwritten, and nothing outside the
// tab holds the outer slice between frames. Otherwise the grid is rebuilt
// once, top to bottom.
func realignedGrid(rows [][]SynClass, now []string, hunks []undoHunk) [][]SynClass {
	pool := newRowPool(rows, hunks)
	if sameShape(hunks) {
		for _, h := range hunks {
			old := slices.Clone(rows[h.at : h.at+len(h.removed)])
			for k := range h.inserted {
				rows[h.at+k] = hunkRow(&pool, h, old, k, nil, false)
			}
		}
		return rows
	}
	out := make([][]SynClass, 0, len(now))
	pos := 0
	for _, h := range hunks {
		out = append(out, rows[pos:h.at]...)
		old := rows[h.at : h.at+len(h.removed)]
		// out mirrors now line for line, so its length is the hunk's
		// first line in now.
		start, n := len(out), len(h.inserted)
		for k, ln := range h.inserted {
			// The duplicate candidate: the line n above, already in out
			// (a kept row, or one an earlier line of this run took). A
			// COPY: the two lines must not share an array, because
			// patchRowDelete edits a row in place — a Backspace on the
			// copy would shift its source's colours too. (Every other
			// rule hands each old row to at most one line.)
			src := start + k - n
			dup := len(h.removed) == 0 && src >= 0 && now[src] == ln
			var dupRow []SynClass
			if dup {
				dupRow = slices.Clone(out[src])
			}
			out = append(out, hunkRow(&pool, h, old, k, dupRow, dup))
		}
		pos = h.at + len(h.removed)
	}
	return append(out, rows[pos:]...)
}

// hunkRow picks the row for h.inserted[k] by realignedGrid's rules:
// moved, duplicated (dup, its row dupRow — decided by the caller, which
// holds the lines above), carried, else nil. old is the grid's rows of
// h.removed, unmodified.
func hunkRow(pool *rowPool, h undoHunk, old [][]SynClass, k int, dupRow []SynClass, dup bool) []SynClass {
	ln := h.inserted[k]
	if row, ok := pool.take(ln); ok {
		return row
	}
	if dup {
		return dupRow
	}
	// Top-aligned for the prefix, bottom-aligned for the suffix: with as
	// many lines on both sides they are the same line.
	return carriedRow(ln, h.removed, old, k, len(h.removed)-len(h.inserted)+k)
}

// carriedRow builds a row for text out of the rows of the lines it
// replaced: the runes text shares at its FRONT with removed[pre] keep
// that row's classes, the runes it shares at its BACK with removed[suf]
// keep that one's, and the runes between are SynPlain. An index outside
// removed is no source; a source row that isn't one class per rune of its
// line (a patch left it short, or a realign left it nil) is no source
// either, because its classes can't be placed by rune. nil when nothing
// is shared — the caller's "plain".
//
//	removed[pre]  f o o ( a b c )      row 1 1 1 2 3 3 3 2
//	text          f o o ( )            row 1 1 1 2 2
//	                      └ suffix ")" from removed[suf] (same line here)
//
// The suffix is matched only against the part of text the prefix left,
// so the two never claim the same rune. Byte-wise matches are backed off
// to rune boundaries (é and è share a lead byte, not a character).
func carriedRow(text string, removed []string, old [][]SynClass, pre, suf int) []SynClass {
	source := func(i int) bool {
		return i >= 0 && i < len(removed) && len(old[i]) == utf8.RuneCountInString(removed[i])
	}
	pb, pr := 0, 0 // the prefix, in bytes and in runes
	if source(pre) {
		pb = commonPrefixLen(removed[pre], text)
		pr = utf8.RuneCountInString(text[:pb])
	}
	sb, sr := 0, 0 // the suffix, likewise
	if source(suf) {
		sb = commonSuffixLen(removed[suf], text[pb:])
		sr = utf8.RuneCountInString(text[len(text)-sb:])
	}
	if pr == 0 && sr == 0 {
		return nil
	}
	n := utf8.RuneCountInString(text)
	row := make([]SynClass, n)
	if pr > 0 {
		copy(row, old[pre][:pr])
	}
	if sr > 0 {
		from := old[suf]
		copy(row[n-sr:], from[len(from)-sr:])
	}
	return row
}

// commonPrefixLen is the length in bytes of the longest common prefix of
// a and b that ends on a rune boundary in both.
func commonPrefixLen(a, b string) int {
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	for p > 0 && ((p < len(a) && !utf8.RuneStart(a[p])) || (p < len(b) && !utf8.RuneStart(b[p]))) {
		p--
	}
	return p
}

// commonSuffixLen is the length in bytes of the longest common suffix of
// a and b that starts on a rune boundary in both.
func commonSuffixLen(a, b string) int {
	s := 0
	for s < len(a) && s < len(b) && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	for s > 0 && (!utf8.RuneStart(a[len(a)-s]) || !utf8.RuneStart(b[len(b)-s])) {
		s--
	}
	return s
}

// sameShape reports whether every hunk replaces as many lines as it
// removes, so no line below any of them moved.
func sameShape(hunks []undoHunk) bool {
	for _, h := range hunks {
		if len(h.removed) != len(h.inserted) {
			return false
		}
	}
	return true
}

// rowPool holds the rows of every line an edit removed, findable by the
// text they were lexed from — where realignedGrid finds a moved line's
// row. Repeated texts (blank lines, a lone "}") are chained and handed
// out top-down, so they keep their order. The zero value is an empty
// pool: a pure insertion builds no map at all.
type rowPool struct {
	head map[string]int // text → its first unused entry
	next []int          // entry → the next entry with the same text, -1 = none
	rows [][]SynClass   // entry → its row
}

// newRowPool fills a pool from the removed lines of hunks (rows is the
// grid of the lines the hunks were diffed from). Entries are filled from
// the bottom up, so each text's chain starts at its topmost copy.
func newRowPool(rows [][]SynClass, hunks []undoHunk) rowPool {
	n := 0
	for _, h := range hunks {
		n += len(h.removed)
	}
	if n == 0 {
		return rowPool{}
	}
	p := rowPool{head: make(map[string]int, n), next: make([]int, n), rows: make([][]SynClass, n)}
	e := n
	for hi := len(hunks) - 1; hi >= 0; hi-- {
		h := hunks[hi]
		for i := len(h.removed) - 1; i >= 0; i-- {
			e--
			ln := h.removed[i]
			p.rows[e] = rows[h.at+i]
			p.next[e] = -1
			if j, ok := p.head[ln]; ok {
				p.next[e] = j
			}
			p.head[ln] = e
		}
	}
	return p
}

// take hands out the row of the topmost unused removed line whose text
// is text, and reports whether there was one.
func (p *rowPool) take(text string) ([]SynClass, bool) {
	e, ok := p.head[text]
	if !ok || e < 0 {
		return nil, false
	}
	p.head[text] = p.next[e]
	return p.rows[e], true
}

// trackPatchedRows is the patches' half of the bargain realignClasses
// relies on: grid rows [lo, hi) were just replaced by n rows describing
// the buffer's lines [lo, lo+n), so classLines must say so — or the next
// realign would diff against text those rows no longer hold, and file an
// edit the patch already mirrored as a change. A same-height patch
// (typing, backspace) is an O(n) copy; a split or join replaces the run
// in place (slices.Replace grows the array only when it must).
//
// A record that doesn't fit the grid is dropped, never guessed:
// realignClasses then leaves the grid alone until the next lex installs
// a fresh one.
func (t *Tab) trackPatchedRows(lo, hi, n int) {
	cl := t.classLines
	if cl == nil {
		return
	}
	if lo < 0 || hi > len(cl) || lo+n > len(t.Buffer.Lines) || len(cl)-(hi-lo)+n != len(t.Classes) {
		t.classLines = nil
		return
	}
	if hi-lo == n {
		copy(cl[lo:hi], t.Buffer.Lines[lo:lo+n])
		return
	}
	t.classLines = slices.Replace(cl, lo, hi, t.Buffer.Lines[lo:lo+n]...)
}

// deferStyles marks the grid stale but still paintable: the row patch has
// already kept it aligned, so Render can keep using it until the buffer
// has been quiet for SyntaxSettle.
func (t *Tab) deferStyles() {
	t.StyleStale = true
	t.styleDefer = true
	t.lastEditAt = time.Now()
}

// stylesAfterInsert mirrors an insertion of s at at into the cached grid.
// A multi-line insert (Enter, a multi-line paste) SPLITS the row and
// defers too (N-128): it used to invalidate, and the next frame re-lexed
// the whole file on the main loop — 113 ms per Enter on a 256KB file.
func (t *Tab) stylesAfterInsert(at Position, s string) {
	if s == "" {
		return
	}
	var ok bool
	if strings.ContainsRune(s, '\n') {
		ok = t.patchRowsInsert(at, s)
	} else {
		ok = t.patchRowInsert(at.Line, at.Col, utf8.RuneCountInString(s))
	}
	if !ok {
		// The patch touched nothing, so classLines still describes the
		// rows and the invalidation's realign diffs against the truth.
		t.InvalidateStyles()
		return
	}
	t.trackPatchedRows(at.Line, at.Line+1, strings.Count(s, "\n")+1)
	t.deferStyles()
}

// stylesAfterDelete mirrors the removal of the range [from, to) into the
// cached grid. A range spanning lines JOINS the rows and defers (N-128).
func (t *Tab) stylesAfterDelete(from, to Position) {
	var ok bool
	if from.Line != to.Line {
		ok = t.patchRowsDelete(from, to)
	} else {
		ok = t.patchRowDelete(from.Line, from.Col, to.Col-from.Col)
	}
	if !ok {
		t.InvalidateStyles()
		return
	}
	t.trackPatchedRows(from.Line, to.Line+1, 1)
	t.deferStyles()
}

// patchRowsInsert mirrors a MULTI-LINE insertion of s at at: the row at
// at.Line splits at at.Col, the head keeps its classes and gains the
// first inserted line's, every further inserted line gets a row of its
// own, and the tail keeps its classes at the end of the last one.
//
//	before:  row L = [ head | tail ]          s = "x\ny\nz"
//	after:   row L   = [ head | x ]
//	         row L+1 = [ y ]
//	         row L+2 = [ z | tail ]
//
// Inserted runes take the class to the left of the insertion point, as
// typed text does in patchRowInsert — a newline typed inside a string
// leaves both halves string-coloured until the settle re-lex says
// otherwise. Reports false when the grid can't be patched (no grid, the
// row is out of range); the caller then invalidates.
func (t *Tab) patchRowsInsert(at Position, s string) bool {
	if t.Classes == nil || at.Line < 0 || at.Line >= len(t.Classes) {
		return false
	}
	row := t.Classes[at.Line]
	if at.Col < 0 || at.Col > len(row) {
		return false
	}
	fill := SynPlain
	switch {
	case at.Col > 0:
		fill = row[at.Col-1]
	case len(row) > 0:
		fill = row[0]
	}
	parts := strings.Split(s, "\n")
	rows := make([][]SynClass, len(parts))
	for k, part := range parts {
		n := utf8.RuneCountInString(part)
		var r []SynClass
		switch k {
		case 0:
			r = make([]SynClass, 0, at.Col+n)
			r = append(r, row[:at.Col]...)
		case len(parts) - 1:
			r = make([]SynClass, 0, n+len(row)-at.Col)
		}
		for range n {
			r = append(r, fill)
		}
		if k == len(parts)-1 {
			r = append(r, row[at.Col:]...)
		}
		rows[k] = r
	}
	t.Classes = spliceRows(t.Classes, at.Line, at.Line+1, rows)
	return true
}

// patchRowsDelete mirrors the removal of a range that spans lines: the
// head of from.Line's row and the tail of to.Line's row join into one,
// and the rows between go. Columns are clamped to what the rows hold —
// a row may be shorter than its line (see patchRowInsert).
func (t *Tab) patchRowsDelete(from, to Position) bool {
	if t.Classes == nil || from.Line < 0 || to.Line >= len(t.Classes) || from.Line > to.Line {
		return false
	}
	a, b := t.Classes[from.Line], t.Classes[to.Line]
	fc, tc := min(max(from.Col, 0), len(a)), min(max(to.Col, 0), len(b))
	joined := make([]SynClass, 0, fc+len(b)-tc)
	joined = append(joined, a[:fc]...)
	joined = append(joined, b[tc:]...)
	t.Classes = spliceRows(t.Classes, from.Line, to.Line+1, [][]SynClass{joined})
	return true
}

// spliceRows replaces grid[lo:hi] with rows, in a fresh slice: the old
// one may still be referenced by an async lex's caller, never mutated.
func spliceRows(grid [][]SynClass, lo, hi int, rows [][]SynClass) [][]SynClass {
	out := make([][]SynClass, 0, len(grid)-(hi-lo)+len(rows))
	out = append(out, grid[:lo]...)
	out = append(out, rows...)
	return append(out, grid[hi:]...)
}

// patchRowInsert widens row `line` by n class entries at col, filling them
// with the style of the rune to the left of the insertion point so typed
// text inherits the color of what it's being typed into. Reports whether
// the patch was possible; false means the caller must re-lex instead.
//
// A row with no cached styles at all is left alone and still counts as
// patched: Render already falls back to the theme's base style for any
// rune past the end of a cached row, which is the correct rendering for
// text nothing has lexed yet.
func (t *Tab) patchRowInsert(line, col, n int) bool {
	if t.Classes == nil || line < 0 || line >= len(t.Classes) || n <= 0 {
		return false
	}
	row := t.Classes[line]
	if col < 0 || col > len(row) {
		return false
	}
	if len(row) == 0 {
		return true
	}
	fill := row[0]
	if col > 0 {
		fill = row[col-1]
	}
	out := make([]SynClass, 0, len(row)+n)
	out = append(out, row[:col]...)
	for range n {
		out = append(out, fill)
	}
	t.Classes[line] = append(out, row[col:]...)
	return true
}

// patchRowDelete drops n style entries starting at col from row `line`.
// The count is clamped to what the row actually holds — a row can legally
// be shorter than its line (see patchRowInsert's empty-row case), and a
// short row is not a reason to throw the whole grid away.
func (t *Tab) patchRowDelete(line, col, n int) bool {
	if t.Classes == nil || line < 0 || line >= len(t.Classes) || n <= 0 {
		return false
	}
	row := t.Classes[line]
	if col < 0 || col > len(row) {
		return false
	}
	end := min(col+n, len(row))
	t.Classes[line] = append(row[:col], row[end:]...)
	return true
}

// needsRelex reports whether Render should re-run Chroma this frame.
// Deferred staleness waits out the settle window; everything else — an
// invalidation, or a tab that has no grid to paint from yet — is due now.
func (t *Tab) needsRelex() bool {
	if !t.StyleStale || t.SyntaxOff || t.IsImage() {
		return false
	}
	if !t.styleDefer || t.Classes == nil {
		return true
	}
	return time.Since(t.lastEditAt) >= SyntaxSettle
}

// InlineLexBytes is the largest buffer Render re-lexes itself (N-128).
// Chroma costs ~0.5-0.9 ms per KB, so 32KB is a frame or two; anything
// bigger is lexed OFF the main loop (BeginAsyncLex / AdoptClasses, run by
// the app) and the frame paints the patched — or, after a structural edit
// no patch covers, the realigned (N-149) — grid until the answer lands. A
// var only so tests can move the line.
var InlineLexBytes = 32 << 10

// lexInline reports whether this tab's re-lex may run inside Render. The
// byte count is summed from the lines (O(lines), only asked while a
// re-lex is due).
func (t *Tab) lexInline() bool {
	n := 0
	for _, ln := range t.Buffer.Lines {
		n += len(ln) + 1
		if n > InlineLexBytes {
			return false
		}
	}
	return true
}

// BeginAsyncLex hands the app a re-lex to run off the loop: the tab's
// path, a snapshot of its text, and the revision that text is. ok is
// false when nothing is due, the buffer is small enough for Render to
// lex inline, a lex for this tab is already out — ONE at a time, so a
// burst of undos on a big file can't stack 200ms lexes; the answer's
// arrival (AdoptClasses) clears the way for the next — or the throttle
// is still holding the next one back (lexHold, N-150). SyntaxSettleWait
// reports that hold, so the app's timer comes back for it.
func (t *Tab) BeginAsyncLex() (path, src string, rev int, ok bool) {
	if t.lexing || !t.needsRelex() || t.lexInline() || t.lexHold() > 0 {
		return "", "", 0, false
	}
	t.lexing = true
	return t.Path, t.Buffer.String(), t.EditRev, true
}

// AdoptClasses installs an async lex's grid if the buffer is still the
// text it was computed from (rev == EditRev), and reports whether it did.
// took is how long the lex itself ran, measured by the goroutine around
// HighlightClasses alone so event-queue latency doesn't count. It is
// recorded even for a stale answer, because the throttle (lexBackoff)
// limits CPU spent, and a discarded lex spent it too.
// Either way the tab is free to start another; the caller asks
// BeginAsyncLex again, which says whether one is due and not held.
func (t *Tab) AdoptClasses(rev int, grid [][]SynClass, took time.Duration) bool {
	t.lexing = false
	t.lexCost, t.lexLanded = took, time.Now()
	if rev != t.EditRev || t.SyntaxOff {
		return false
	}
	// rev == EditRev means no mutation ran since the snapshot, so the
	// buffer's lines ARE the text this grid was lexed from.
	t.installClasses(grid)
	return true
}

// lexHold is how much longer the throttle (lexBackoff) holds this tab's
// next off-loop lex back. It is zero while a lex is out (its landing asks
// again), before any lex has landed, and once lexBackoff × the last lex's
// cost has passed since it landed. Callers pair it with lexInline where
// that matters. A buffer Render lexes itself is never held.
func (t *Tab) lexHold() time.Duration {
	if t.lexing || t.lexCost <= 0 {
		return 0
	}
	return max(lexBackoff*t.lexCost-time.Since(t.lexLanded), 0)
}

// SyntaxSettleWait returns how long until a pending re-lex may run, or 0
// when nothing is waiting on the clock. The app arms its settle timer
// from this. Two clocks can hold a re-lex back, and the later one wins:
//
//   - the settle window, for a DEFERRED re-lex: the buffer must be quiet
//     for SyntaxSettle after a patched edit;
//   - the lex throttle, for an off-loop one (lexHold, N-150): after a big
//     file's lex lands, the next waits out lexBackoff × its cost. That
//     applies to an invalidated grid too, which is otherwise due at once.
//
// Zero covers the already-due case: the redraw that follows every
// dispatch re-lexes (Render inline, or the app's BeginAsyncLex), so no
// wake-up is needed for it.
func (t *Tab) SyntaxSettleWait() time.Duration {
	if !t.StyleStale || t.SyntaxOff {
		return 0
	}
	var settle time.Duration
	if t.styleDefer && t.Classes != nil {
		settle = max(SyntaxSettle-time.Since(t.lastEditAt), 0)
	}
	// lexInline is asked last and only under a live hold. It stops after
	// InlineLexBytes worth of lines, so it costs little anyway. Without
	// it, a file that shrank to inline size right after a big lex would
	// arm one pointless wake-up.
	hold := t.lexHold()
	if hold > 0 && t.lexInline() {
		hold = 0
	}
	return max(settle, hold)
}
