// =============================================================================
// File: internal/app/diffedit.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-07
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// diffedit.go makes a diff pane EDITABLE, the way IntelliJ's diff viewer
// is: click into the new side's text and type there. Two surfaces offer
// it — the compare panel (compare.go, whose new side is always an open
// buffer) and the git panel's diff pane (diffeditgit.go, which compares
// the working file against HEAD while it is being edited). The git log's
// commit detail does not: a commit has nothing to edit.
//
//	 review (hunks, 3 lines of context)      editing (the whole file, live)
//	 ─────────────────────────────────       ──────────────────────────────────
//	 @@ -9,4 +9,5 @@ func run()               @@ -1,40 +1,41 @@ ✎ old.go ↔ main.go
//	  x := 1                                   package main
//	 -y := 2                                   …every line of the file…
//	 +y := 20                                 -y := 2                     [↺]
//	 +z := 3                                  +y := 20█   ← the tab's caret
//	                                          +z := 3
//
// Design choices:
//
//   - THE TAB IS THE EDITOR. The pane owns no text and no caret: the
//     session binds it to an open editor.Tab, makes that tab the active
//     one, and lets every key fall through handleKey's ordinary editing
//     switch onto it. Undo, paste, multi-caret, auto-indent, ⌘ chords,
//     format-on-save, LSP sync and auto-save are therefore the editor's
//     own, not a second implementation that could disagree. The pane is
//     a VIEW of the tab: it maps the caret onto its rows, paints the
//     selection, and turns its clicks into tab positions. The main
//     editor shows the same tab and follows the same caret, which is
//     also what replaces the review pane's double-click jump.
//
//   - THE WHOLE FILE WHILE EDITING. A hunk listing shows a few lines of
//     context, and a caret that walks off the last of them would have
//     nowhere to be drawn. Editing switches the pane to a whole-file
//     listing (diffEditListing: every line of the old side and every
//     line of the buffer, one "@@" header), and leaving switches it back
//     to hunks diffed against the buffer as it is then.
//
//   - LIVE, BUT ONCE PER FRAME. The listing is re-diffed whenever the
//     tab's EditRev moves — lazily, in diffEditPrepare, which draw and
//     the pane's own press handlers call — so a burst of keys costs one
//     diff per painted frame, not one per key. internal/diff is pure Go
//     and the sides are already in memory (the old side held, the new
//     side the buffer's own []string), so nothing forks or reads disk.
//
//   - THE UNIFIED LISTING STAYS THE MODEL (diffview.go's rule). The
//     session writes its listing into the surface's own lines field, so
//     the layout cache, split view, ▲/▼, the overflow markers and the
//     ws switch all work unchanged. Two maps translate between that
//     listing and the buffer: lineRow (buffer line → unified line) and
//     bufLine (unified line → buffer line, -1 for removed lines and the
//     header). Display rows are reached through the pane's own rowOfLine
//     / rows, never "scroll + y" (the soft-wrap rule, again).
//
//   - THE VIEW HOLDS STILL. A re-diff keeps the buffer line at the top
//     of the pane on its screen row (diffEditTopAnchor), then scrolls
//     only as far as it takes to keep the caret visible — typing never
//     makes the pane jump, it only grows a removed line above the one
//     being edited.
//
//   - HORIZONTAL SCROLL ONLY WHILE EDITING. Review panes clip long lines
//     with …; a caret must reach the end of any line, so the edited pane
//     scrolls its body rows sideways (diffPaint.hscroll), following the
//     caret. Headers and the +/- prefix column stay put.
//
//   - PER-CHANGE REVERT, IN A LANE OF ITS OWN. In a whole-file listing
//     the old per-hunk chip would revert the entire file, so editing
//     offers a [↺] beside each CHANGE (the unit ▲/▼ walk) instead —
//     IntelliJ's per-change arrows. The chips get a four-column lane on
//     the right that the text never runs under (diffEditLane), so a chip
//     can never sit on top of the character being typed. A revert is a
//     buffer edit like any other (one Undo step) and is VERIFIED against
//     the buffer first, never guessed.
//
//   - FOCUS IS THE MOUSE'S, LIKE EVERY PANEL. A press outside the pane
//     ends editing (the terminal panel's rule); so do closing the pane,
//     switching tabs, and anything else taking the keyboard (the tree,
//     the terminal, chat, the git panel's review walk). Esc does NOT end
//     it: Esc-s must still save, and Esc-u still undo, while editing.
//
// Doors (no feature exists only behind the mouse): a click on the new
// side's text, the header toolbar's " edit " toggle, and ≡ View "Diff
// view: edit the file" / "Diff view: stop editing".

package app

import (
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/diff"
	"github.com/rohanthewiz/ced/internal/editor"
)

const (
	// diffEditLane is how many columns right of the text an edited pane
	// keeps for its [↺] chips: one gap cell and the three-cell chip.
	diffEditLane = 4
	// diffEditDragMode is the drag a press on the edited text starts; its
	// continuation extends the TAB's selection (diffEditDrag).
	diffEditDragMode = "diffedit"
)

// diffEditState is App's handle on in-place diff editing: the live
// session, if any, plus the git panel's pending start (diffeditgit.go),
// which outlives a session ending because it describes the NEXT one.
type diffEditState struct {
	s *diffEditSession
	// seq numbers git-panel starts; a HEAD read answering an older seq
	// is stale (the generation-check rule for anything that opens a view).
	seq int
	// pending is the start a HEAD read in flight will complete, nil when
	// none is.
	pending *diffEditPending
}

// diffEditSession is one live edit: which surface, which tab, the old
// side it is compared with, and the listing last installed.
type diffEditSession struct {
	surf diffSurface
	tab  *editor.Tab
	// old is the old side in diff.SplitLines form (no phantom last line);
	// diffEditSides aligns it with the buffer's line model at each diff.
	old []string
	// label names the comparison on the listing's "@@" row ("old ↔ new").
	label string
	// rev and ws are what the installed listing was computed under; a
	// difference from the tab's EditRev or the ws switch means stale.
	rev int
	ws  bool
	// lines is the listing installed into the surface. Holding it lets
	// the session notice someone else replacing the pane's text (a new
	// comparison) and stand down without "restoring" over it.
	lines   []string
	lineRow []int
	bufLine []int
	// seenCur / seenRev are the caret and revision the pane last
	// revealed, so it scrolls to the caret only when the caret MOVED —
	// the editor's cursorMoved rule: a wheel-scrolled pane must not snap
	// back on the next frame.
	seenCur editor.Position
	seenRev int
	// hscroll is the body rows' horizontal scroll, in display cells.
	hscroll int
}

// diffEditOn reports whether surface s is being edited.
func (a *App) diffEditOn(s diffSurface) bool {
	return a.diffEdit.s != nil && a.diffEdit.s.surf == s
}

// -----------------------------------------------------------------------------
// The listing
// -----------------------------------------------------------------------------

// diffEditDoc is a whole-file listing and its two maps.
type diffEditDoc struct {
	lines []string
	// lineRow[k] is the unified line showing buffer line k.
	lineRow []int
	// bufLine[i] is the buffer line unified line i shows, -1 for a
	// removed line and for the header.
	bufLine        []int
	added, removed int
}

// diffEditSides aligns the held old side with the buffer's line model.
// A buffer is bare-LF lines, so a file ending in "\n" carries an empty
// last line the caret can stand on — and that line needs a row. The old
// side comes in diff.SplitLines form, which dropped exactly that line;
// giving it back whenever the buffer has one keeps the trailing empty
// line a context row instead of a phantom addition. The price is that a
// difference in the final newline alone is invisible, exactly as it is
// in every review pane built on SplitLines.
func diffEditSides(old, buf []string) []string {
	if n := len(buf); n > 0 && buf[n-1] == "" {
		// Full-slice expression: append must never write into the held
		// slice's spare capacity, which a later diff would then read.
		return append(old[:len(old):len(old)], "")
	}
	return old
}

// diffEditRange is one side's "@@" range for a whole-file hunk, spelled
// the way git (and internal/diff) spell it: an empty side is "0,0", a
// one-line side omits its count.
func diffEditRange(n int) string {
	switch n {
	case 0:
		return "0,0"
	case 1:
		return "1"
	}
	return "1," + itoa(n)
}

// diffEditListing diffs old against cur (the buffer's lines, verbatim)
// and renders EVERY line of both under one "@@" header — the shape
// classifyDiffLines reads for its line numbers, with the comparison's
// label riding where git puts a function name. Unlike diff.Unified it
// renders an identical pair too: a pane being edited must still show
// the file when nothing differs. Under ws, equal lines carry the NEW
// side's text (diff.DiffWith), which is the text the caret indexes.
func diffEditListing(old, cur []string, ws bool, label string) diffEditDoc {
	edits := diff.DiffWith(old, cur, diff.Options{IgnoreWhitespace: ws})
	doc := diffEditDoc{
		lines:   make([]string, 0, len(edits)+1),
		lineRow: make([]int, len(cur)),
		bufLine: make([]int, 0, len(edits)+1),
	}
	header := "@@ -" + diffEditRange(len(old)) + " +" + diffEditRange(len(cur)) + " @@"
	if label != "" {
		header += " ✎ " + label
	}
	doc.lines = append(doc.lines, header)
	doc.bufLine = append(doc.bufLine, -1)
	k := 0 // next buffer line
	for _, e := range edits {
		switch e.Op {
		case diff.OpEqual, diff.OpInsert:
			prefix := " "
			if e.Op == diff.OpInsert {
				prefix = "+"
			}
			if k < len(doc.lineRow) {
				doc.lineRow[k] = len(doc.lines)
			}
			doc.lines = append(doc.lines, prefix+e.Text)
			doc.bufLine = append(doc.bufLine, k)
			k++
		case diff.OpDelete:
			doc.lines = append(doc.lines, "-"+e.Text)
			doc.bufLine = append(doc.bufLine, -1)
		}
	}
	doc.added, doc.removed = diff.Stats(edits)
	return doc
}

// diffEditChange is one change of a listing: the unified lines [from,
// to), a maximal run of removed / added lines with no context between —
// the same unit the ▲/▼ stepper stops on.
type diffEditChange struct{ from, to int }

// diffEditChanges lists a listing's changes in order. Line 0 is the
// header and every other line carries a one-byte prefix.
func diffEditChanges(lines []string) []diffEditChange {
	var out []diffEditChange
	for i := 1; i < len(lines); i++ {
		if !diffEditChanged(lines[i]) {
			continue
		}
		j := i
		for j < len(lines) && diffEditChanged(lines[j]) {
			j++
		}
		out = append(out, diffEditChange{from: i, to: j})
		i = j
	}
	return out
}

// diffEditChanged reports whether a listing line is a removal or an
// addition.
func diffEditChanged(ln string) bool {
	return ln != "" && (ln[0] == '-' || ln[0] == '+')
}

// -----------------------------------------------------------------------------
// Columns: buffer runes ↔ display cells
// -----------------------------------------------------------------------------

// diffEditDisplayCol is the display cell rune col of line starts at,
// counted from the cell after the prefix — the painters' tab expansion
// (diffDisplayLine: stops every hunkTipTabWidth). A col past the end
// counts one cell per missing rune, so a caret after the last character
// sits one cell right of it.
func diffEditDisplayCol(line string, col int) int {
	c, i := 0, 0
	for _, r := range line {
		if i >= col {
			break
		}
		if r == '\t' {
			c += hunkTipTabWidth - c%hunkTipTabWidth
		} else {
			c += cells.RuneWidth(r)
		}
		i++
	}
	return c + max(col-i, 0)
}

// diffEditRuneCol is diffEditDisplayCol's inverse for a click: the rune
// whose cells hold dcol, or the end of the line past it. A click on the
// right half of a tab's expansion lands after the tab; either half of a wide
// character is that character, as in the editor (RuneColAtVisual).
func diffEditRuneCol(line string, dcol int) int {
	c, i := 0, 0
	for _, r := range line {
		w := cells.RuneWidth(r)
		if r == '\t' {
			w = hunkTipTabWidth - c%hunkTipTabWidth
		}
		if dcol < c+w {
			if r == '\t' && w > 1 && dcol-c >= (w+1)/2 {
				return i + 1
			}
			return i
		}
		c += w
		i++
	}
	return i
}

// -----------------------------------------------------------------------------
// Surface plumbing
// -----------------------------------------------------------------------------

// diffEditSurfaceLines is the text surface s currently shows.
func (a *App) diffEditSurfaceLines(s diffSurface) []string {
	switch s {
	case diffSurfCompare:
		return a.compare.lines
	case diffSurfGit:
		return a.gitPanel.diffLines
	}
	return nil
}

// diffEditPaint is the edited surface's paint geometry — the surface's
// own method, which narrows itself by the chip lane and carries hscroll
// while it is being edited (comparePaint, gitPanelDiffPaint). One
// source for draw, hit-test and caret, the btnRect rule.
func (a *App) diffEditPaint() diffPaint {
	if a.diffEdit.s != nil && a.diffEdit.s.surf == diffSurfGit {
		return a.gitPanelDiffPaint()
	}
	return a.comparePaint()
}

// diffEditNarrow applies editing to a surface's paint: the chip lane
// comes off the text's width and the body rows take the session's
// horizontal scroll. A no-op unless surface s is being edited.
func (a *App) diffEditNarrow(s diffSurface, d diffPaint) diffPaint {
	if !a.diffEditOn(s) {
		return d
	}
	d.w = max(d.w-diffEditLane, 0)
	d.hscroll = a.diffEdit.s.hscroll
	return d
}

// diffEditInstall puts a listing on the session's surface — the same
// fields the surface's own diff fills, so every reader of them (layout,
// stepper, markers, ⟳ counts) sees an ordinary diff.
func (a *App) diffEditInstall(doc diffEditDoc) {
	s := a.diffEdit.s
	switch s.surf {
	case diffSurfCompare:
		a.compare.lines = doc.lines
		a.compare.added, a.compare.remove = doc.added, doc.removed
		a.compare.identical = false
	case diffSurfGit:
		a.gitPanel.diffLines = doc.lines
		a.gitPanel.diffPath = s.tab.Path
		// No side: the listing is ced's own (HEAD vs the BUFFER), and no
		// git apply can address its hunks — the stage/revert chips stand
		// down for sideNone already, and are gated on editing as well.
		a.gitPanel.diffSide = sideNone
		a.gitPanel.diffWS = a.diffIgnoreWS
	}
}

// diffEditTabIndex is the session tab's index in a.tabs, -1 when it has
// been closed.
func (a *App) diffEditTabIndex(t *editor.Tab) int {
	for i, x := range a.tabs {
		if x == t {
			return i
		}
	}
	return -1
}

// -----------------------------------------------------------------------------
// Starting and ending
// -----------------------------------------------------------------------------

// diffEditBegin starts editing surface surf: tab t against old, the caret
// at at, and the row holding at's line on screen row screenRow of the
// pane (-1 centres it). Every door ends here — the click, the toolbar,
// the ≡ row, the git panel's HEAD read.
//
// The screen row is what makes a click feel like a click: entering
// re-lays the pane from hunks to the whole file, and keeping the clicked
// line under the pointer is the difference between "the caret went where
// I clicked" and "the panel jumped".
func (a *App) diffEditBegin(surf diffSurface, t *editor.Tab, old []string, label string, at editor.Position, screenRow int) {
	idx := a.diffEditTabIndex(t)
	if idx < 0 || t.Buffer == nil {
		return
	}
	// One keyboard, one session.
	a.diffEditEnd(true)
	if a.activeTab != idx {
		a.switchToTab(idx)
	}
	// The keys go to the tab now: take them from every surface that could
	// be holding them (the click-where-you-type rule, done for a door
	// that may not be a click).
	a.listsYieldKeys()
	a.term.focused = false
	a.chat.focused = false
	a.stopGitPanelWalk()
	a.diffSelClearAll()

	a.diffEdit.s = &diffEditSession{surf: surf, tab: t, old: old, label: label, rev: -1, seenRev: -1}
	a.diffEditRebuild(false)

	at.Line = clampInt(at.Line, 0, t.Buffer.LineCount()-1)
	at.Col = clampInt(at.Col, 0, len([]rune(t.Buffer.Lines[at.Line])))
	t.MoveCursorTo(at, false)

	v, ok := a.diffViewOf(surf)
	if !ok {
		return
	}
	rows := v.rows(a)
	if r := a.diffEditRowOf(at.Line); r >= 0 {
		if screenRow < 0 || screenRow >= v.visible {
			screenRow = v.visible / 2
		}
		*v.scroll = clampDiffScroll(r-screenRow, len(rows), v.visible)
	}
	a.diffEditReveal()
	a.noteDiffSurface(surf)
}

// diffEditEnd ends the live session, if any. With restore, a surface
// still showing the session's listing goes back to its review form — the
// compare panel to hunks of the buffer as it is now, the git panel to
// git's own diff (after flushing the buffer to disk, so the diff it reads
// is the one just typed). A surface whose text was replaced meanwhile (a
// new comparison) is left alone: restoring would clobber it.
func (a *App) diffEditEnd(restore bool) {
	s := a.diffEdit.s
	if s == nil {
		return
	}
	a.diffEdit.s = nil
	if a.dragMode == diffEditDragMode {
		a.dragMode = ""
	}
	if !restore || !sameSlice(a.diffEditSurfaceLines(s.surf), s.lines) {
		return
	}
	switch s.surf {
	case diffSurfCompare:
		a.compareLeaveEdit(s.tab)
	case diffSurfGit:
		a.gitPanelLeaveEdit(s.tab)
	}
}

// diffEditLost reports whether the live session can no longer stand:
// its pane closed, its tab closed or no longer active, the tab turned
// into a view with no caret, the keyboard taken by another surface, or
// the pane's text replaced by somebody else.
func (a *App) diffEditLost() bool {
	s := a.diffEdit.s
	if _, ok := a.diffViewOf(s.surf); !ok {
		return true
	}
	if a.activeTabPtr() != s.tab || s.tab.Buffer == nil || s.tab.IsImage() || s.tab.IsMarkdownView() {
		return true
	}
	if a.treeFocus || (a.term.open && a.term.focused) || (a.chat.open && a.chat.focused) ||
		(a.gitPanel.open && (a.gitPanel.walk || a.gitPanel.focused)) {
		return true
	}
	return s.lines != nil && !sameSlice(a.diffEditSurfaceLines(s.surf), s.lines)
}

// diffEditAfterEvent ends a session the event just made impossible. Runs
// after every dispatch (app.go), where side effects are welcome — ending
// may flush the buffer to disk and ask git for a diff, which draw must
// never do.
func (a *App) diffEditAfterEvent() {
	if a.diffEdit.s != nil && a.diffEditLost() {
		a.diffEditEnd(true)
	}
}

// -----------------------------------------------------------------------------
// Keeping the listing live
// -----------------------------------------------------------------------------

// diffEditPrepare brings the live listing up to date with the tab and
// the pane up to date with the caret. Called at the top of the frame and
// by the pane's own press handlers (whose hit-tests need a current
// listing); cheap when nothing moved — two integer compares.
func (a *App) diffEditPrepare() {
	s := a.diffEdit.s
	if s == nil || a.diffEditLost() {
		return // the after-event hook ends it; a frame only paints
	}
	if s.lines == nil || s.tab.EditRev != s.rev || a.diffIgnoreWS != s.ws {
		a.diffEditRebuild(true)
	}
	if s.tab.Cursor != s.seenCur || s.tab.EditRev != s.seenRev {
		a.diffEditReveal()
	}
}

// diffEditRebuild re-diffs the old side against the buffer and installs
// the listing. With keep, the buffer line at the top of the pane stays
// on its screen row across the re-layout (see the file comment).
func (a *App) diffEditRebuild(keep bool) {
	s := a.diffEdit.s
	v, ok := a.diffViewOf(s.surf)
	if !ok {
		return
	}
	anchor, off := -1, 0
	if keep && s.lines != nil {
		anchor, off = a.diffEditTopAnchor(v)
	}
	buf := s.tab.Buffer.Lines
	doc := diffEditListing(diffEditSides(s.old, buf), buf, a.diffIgnoreWS, s.label)
	s.lines, s.lineRow, s.bufLine = doc.lines, doc.lineRow, doc.bufLine
	s.rev, s.ws = s.tab.EditRev, a.diffIgnoreWS
	a.diffEditInstall(doc)

	v, _ = a.diffViewOf(s.surf) // re-read: the view's lines changed
	rows := v.rows(a)
	if anchor >= 0 && anchor < len(s.lineRow) {
		if r := v.pane.rowOfLine(s.lineRow[anchor]); r >= 0 {
			*v.scroll = r - off
		}
	}
	*v.scroll = clampDiffScroll(*v.scroll, len(rows), v.visible)
}

// diffEditTopAnchor is the first buffer line visible in the pane and its
// screen offset under the CURRENT (pre-rebuild) listing; -1 when the
// visible rows hold only removed lines and the header.
func (a *App) diffEditTopAnchor(v diffView) (line, off int) {
	s := a.diffEdit.s
	rows := v.rows(a)
	for r := *v.scroll; r < len(rows) && r < *v.scroll+v.visible; r++ {
		if i := rows[r].line(); i >= 0 && i < len(s.bufLine) && s.bufLine[i] >= 0 {
			return s.bufLine[i], r - *v.scroll
		}
	}
	return -1, 0
}

// diffEditRowOf is the display row showing buffer line k, or -1.
func (a *App) diffEditRowOf(k int) int {
	s := a.diffEdit.s
	if s == nil || k < 0 || k >= len(s.lineRow) {
		return -1
	}
	v, ok := a.diffViewOf(s.surf)
	if !ok {
		return -1
	}
	v.rows(a)
	return v.pane.rowOfLine(s.lineRow[k])
}

// diffEditReveal scrolls the pane, minimally, until the caret is on
// screen — vertically by rows, horizontally by cells — and records the
// caret it revealed.
func (a *App) diffEditReveal() {
	s := a.diffEdit.s
	t := s.tab
	s.seenCur, s.seenRev = t.Cursor, t.EditRev
	v, ok := a.diffViewOf(s.surf)
	if !ok {
		return
	}
	rows := v.rows(a)
	r := a.diffEditRowOf(t.Cursor.Line)
	if r < 0 {
		return
	}
	switch {
	case r < *v.scroll:
		*v.scroll = r
	case r >= *v.scroll+v.visible:
		*v.scroll = r - v.visible + 1
	}
	*v.scroll = clampDiffScroll(*v.scroll, len(rows), v.visible)

	// Sideways: keep the caret's cell inside the text, short of the last
	// cell (which a clipped line spends on its …).
	_, tw := a.diffEditTextRect(rows[r], a.diffEditPaint())
	if tw <= 2 {
		return
	}
	dcol := diffEditDisplayCol(t.Buffer.Lines[t.Cursor.Line], t.Cursor.Col)
	switch {
	case dcol < s.hscroll:
		s.hscroll = dcol
	case dcol > s.hscroll+tw-2:
		s.hscroll = dcol - (tw - 2)
	}
}

// -----------------------------------------------------------------------------
// Geometry
// -----------------------------------------------------------------------------

// diffEditTextRect is where the NEW side's text starts on row r under
// paint d, and how many cells it gets: after the prefix cell on a full
// (unified) row, the right half minus its number gutter on a split row
// (diffSelTextRect, the painter's mirror).
func (a *App) diffEditTextRect(r diffRow, d diffPaint) (x, w int) {
	return a.diffEditSideRect(r, d, true)
}

// diffEditSideRect is diffEditTextRect for either split half — a press
// on the left (old) half is mapped through the left text's origin.
func (a *App) diffEditSideRect(r diffRow, d diffPaint, right bool) (x, w int) {
	if r.full {
		return d.x + 1, max(d.w-1, 0)
	}
	v, _ := a.diffViewOf(a.diffEdit.s.surf)
	return v.pane.diffSelTextRect(r, right, d)
}

// diffEditCaretCell is the screen cell of the tab's caret in the pane,
// ok=false when its row or column is scrolled out of view.
func (a *App) diffEditCaretCell() (x, y int, ok bool) {
	s := a.diffEdit.s
	if s == nil {
		return 0, 0, false
	}
	v, vok := a.diffViewOf(s.surf)
	if !vok {
		return 0, 0, false
	}
	rows := v.rows(a)
	t := s.tab
	r := a.diffEditRowOf(t.Cursor.Line)
	if r < 0 || r < *v.scroll || r >= *v.scroll+v.visible {
		return 0, 0, false
	}
	d := a.diffEditPaint()
	tx, tw := a.diffEditTextRect(rows[r], d)
	dc := diffEditDisplayCol(t.Buffer.Lines[t.Cursor.Line], t.Cursor.Col) - s.hscroll
	if dc < 0 || dc >= tw {
		return 0, 0, false
	}
	return tx + dc, d.y + r - *v.scroll, true
}

// diffEditPosAt maps a screen cell of the pane to a buffer position.
// With clamp (a drag), a cell outside the body lands on the nearest
// visible row; without it (a press) it reports false. A row with no
// buffer line — a removal, the header — answers the line the removal
// sits before, at its start: the place the old text would come back.
// A press on a split row's LEFT half is read through that half's text
// and lands on the row's new line, so the old side is a ruler, not a
// dead zone.
func (a *App) diffEditPosAt(x, y int, clamp bool) (editor.Position, bool) {
	s := a.diffEdit.s
	if s == nil {
		return editor.Position{}, false
	}
	v, ok := a.diffViewOf(s.surf)
	if !ok {
		return editor.Position{}, false
	}
	rows := v.rows(a)
	d := a.diffEditPaint()
	if len(rows) == 0 || d.n <= 0 {
		return editor.Position{}, false
	}
	ry := y - d.y
	if clamp {
		ry = clampInt(ry, 0, d.n-1)
	} else if ry < 0 || ry >= d.n {
		return editor.Position{}, false
	}
	r := *v.scroll + ry
	buf := s.tab.Buffer.Lines
	if r >= len(rows) {
		if !clamp {
			// Below the last row: the end of the file, as an editor reads
			// a click under its last line.
			last := len(buf) - 1
			return editor.Position{Line: last, Col: len([]rune(buf[last]))}, true
		}
		r = len(rows) - 1
	}
	row := rows[r]
	right := true
	if !row.full && x < d.x+(d.w-1)/2+1 {
		right = false
	}
	i := row.line()
	if !row.full {
		i = row.right
	}
	if i >= 0 && i < len(s.bufLine) && s.bufLine[i] >= 0 {
		k := s.bufLine[i]
		tx, _ := a.diffEditSideRect(row, d, right)
		return editor.Position{Line: k, Col: diffEditRuneCol(buf[k], max(x-tx, 0)+s.hscroll)}, true
	}
	if i < 0 {
		i = row.left
	}
	return editor.Position{Line: diffEditBoundary(s.bufLine, i, len(buf))}, true
}

// diffEditBoundary is the buffer line a removed (or header) unified line
// i sits before: the next line down that exists in the buffer, else the
// last line.
func diffEditBoundary(bufLine []int, i, n int) int {
	for j := i + 1; j < len(bufLine); j++ {
		if bufLine[j] >= 0 {
			return bufLine[j]
		}
	}
	return max(n-1, 0)
}

// -----------------------------------------------------------------------------
// Mouse
// -----------------------------------------------------------------------------

// diffEditPress is a left press on the body of the pane being edited,
// reporting the drag it starts. A chip reverts its change; anywhere else
// places the caret (a double-click selects the word, the editor's
// gesture), and the drag that follows extends the tab's selection.
func (a *App) diffEditPress(x, y int) string {
	a.diffEditPrepare()
	s := a.diffEdit.s
	if s == nil {
		return ""
	}
	for _, c := range a.diffEditChips() {
		if c.rect.contains(x, y) {
			a.diffEditRevertChange(c.from)
			return ""
		}
	}
	pos, ok := a.diffEditPosAt(x, y, false)
	if !ok {
		return ""
	}
	now := time.Now()
	if a.lastClick.x == x && a.lastClick.y == y && now.Sub(a.lastClick.when) < doubleClickMs {
		a.lastClick = clickRecord{}
		a.selectWordAt(s.tab, pos)
		return ""
	}
	a.lastClick = clickRecord{x: x, y: y, when: now}
	s.tab.MoveCursorTo(pos, false)
	return diffEditDragMode
}

// diffEditDrag extends the tab's selection to the pointer. Past the
// pane's top or bottom edge it scrolls one row that way per report — the
// pane's short answer to the editor's auto-scroll timer, which a strip
// of a dozen rows doesn't need.
func (a *App) diffEditDrag(x, y int) {
	s := a.diffEdit.s
	if s == nil {
		return
	}
	v, ok := a.diffViewOf(s.surf)
	if !ok {
		return
	}
	d := a.diffEditPaint()
	switch {
	case y < d.y:
		*v.scroll = clampDiffScroll(*v.scroll-1, len(v.rows(a)), v.visible)
	case y >= d.y+d.n:
		*v.scroll = clampDiffScroll(*v.scroll+1, len(v.rows(a)), v.visible)
	}
	if pos, ok := a.diffEditPosAt(x, y, true); ok {
		s.tab.MoveCursorTo(pos, true)
	}
}

// diffEditContains reports whether (x, y) is on the edited surface — the
// "press outside ends editing" test.
func (a *App) diffEditContains(x, y int) bool {
	s := a.diffEdit.s
	if s == nil {
		return false
	}
	if s.surf == diffSurfGit {
		return a.gitPanelContains(x, y)
	}
	return a.comparePanelContains(x, y)
}

// diffEditScrollH scrolls the edited pane sideways — Shift+wheel over
// it, the editor's own gesture — reporting whether it claimed the event.
func (a *App) diffEditScrollH(x, y, delta int) bool {
	s := a.diffEdit.s
	if s == nil || !a.diffEditContains(x, y) {
		return false
	}
	s.hscroll = max(s.hscroll+delta, 0)
	return true
}

// -----------------------------------------------------------------------------
// Painting
// -----------------------------------------------------------------------------

// drawDiffEditOverlay paints what editing adds over the rows the shared
// painter drew: the tab's selection on the new side, and the [↺] chips
// in their lane. The caret is the terminal's own cursor
// (drawDiffEditCursor), as it is in the editor.
func (a *App) drawDiffEditOverlay(surf diffSurface) {
	if !a.diffEditOn(surf) {
		return
	}
	a.paintDiffEditSelection()
	st := tcell.StyleDefault.Background(a.theme.Selection).
		Foreground(gitHunkChipColor(hunkRevert, a.theme)).Bold(true)
	for _, c := range a.diffEditChips() {
		drawAt(a.screen, c.rect.x, c.rect.y, gitHunkChipLabel(hunkRevert), st)
	}
}

// paintDiffEditSelection re-backgrounds the cells of the tab's selection
// that the pane shows — the overlay technique paintDiffSelection uses,
// so the diff colours and emphasis underneath keep their glyphs and
// foregrounds. A line wholly inside a multi-line selection lights one
// cell past its end for the newline, the way the editor does.
func (a *App) paintDiffEditSelection() {
	s := a.diffEdit.s
	t := s.tab
	if !t.HasSelection() {
		return
	}
	start, end := t.Anchor, t.Cursor
	if end.Line < start.Line || (end.Line == start.Line && end.Col < start.Col) {
		start, end = end, start
	}
	v, ok := a.diffViewOf(s.surf)
	if !ok {
		return
	}
	rows := v.rows(a)
	d := a.diffEditPaint()
	sel := a.theme.Selection
	for vis := 0; vis < d.n; vis++ {
		r := *v.scroll + vis
		if r >= len(rows) {
			break
		}
		i := rows[r].right
		if i < 0 || i >= len(s.bufLine) || s.bufLine[i] < 0 {
			continue
		}
		k := s.bufLine[i]
		if k < start.Line || k > end.Line {
			continue
		}
		line := t.Buffer.Lines[k]
		from, to := 0, len([]rune(line))+1
		if k == start.Line {
			from = start.Col
		}
		if k == end.Line {
			to = end.Col
		}
		tx, tw := a.diffEditTextRect(rows[r], d)
		c0 := diffEditDisplayCol(line, from) - s.hscroll
		c1 := diffEditDisplayCol(line, to) - s.hscroll
		for c := max(c0, 0); c < min(c1, tw); c++ {
			mainc, comb, cst, _ := a.screen.GetContent(tx+c, d.y+vis)
			a.screen.SetContent(tx+c, d.y+vis, mainc, comb, cst.Background(sel))
		}
	}
}

// drawDiffEditCursor puts the terminal's cursor on the caret's cell in
// the edited pane, or hides it when that cell is scrolled away — a
// cursor left blinking in the editor would say the keys go there. Called
// after the panels draw and before any surface that owns the keyboard
// outright (the find bar, a modal), whose own cursor then wins.
func (a *App) drawDiffEditCursor() {
	if a.diffEdit.s == nil {
		return
	}
	if x, y, ok := a.diffEditCaretCell(); ok {
		a.screen.ShowCursor(x, y)
		return
	}
	a.screen.HideCursor()
}

// -----------------------------------------------------------------------------
// Reverting one change
// -----------------------------------------------------------------------------

// diffEditChip is one visible [↺]: where it is and the change (by its
// first unified line) it reverts.
type diffEditChip struct {
	rect btnRect
	from int
}

// diffEditChips lays out the chips of the changes whose first row is on
// screen, in the lane right of the text. A pane too narrow to keep a
// readable stub of text beside the lane gets none; the ≡ picker
// (menuCompareRevertPick) is still there.
func (a *App) diffEditChips() []diffEditChip {
	s := a.diffEdit.s
	if s == nil {
		return nil
	}
	v, ok := a.diffViewOf(s.surf)
	if !ok {
		return nil
	}
	v.rows(a)
	d := a.diffEditPaint()
	if d.w < 8 {
		return nil
	}
	var out []diffEditChip
	for _, ch := range diffEditChanges(s.lines) {
		r := v.pane.rowOfLine(ch.from)
		if r < *v.scroll || r >= *v.scroll+v.visible {
			continue
		}
		out = append(out, diffEditChip{rect: btnRect{x: d.x + d.w + 1, y: d.y + r - *v.scroll, w: 3}, from: ch.from})
	}
	return out
}

// diffEditChipTips labels the visible chips for buttontip.go.
func (a *App) diffEditChipTips() []buttonTip {
	var tips []buttonTip
	for _, c := range a.diffEditChips() {
		tips = append(tips, buttonTip{rect: c.rect,
			text: []string{"Revert this change to the old side", "(edits the buffer — Undo brings it back)"}})
	}
	return tips
}

// diffEditRevertEdit builds the one buffer edit that puts the old side of
// the change starting at unified line from back: its removed lines
// replace its added ones. buf is the buffer's lines, lines / bufLine the
// listing they were diffed into. VERIFIED, never guessed — every added
// line must still be the buffer's text where the listing says it is, or
// the edit is refused with the reason.
//
// Buffer geometry (0-based lines, rune columns):
//
//	adds + dels   replace lines k0..k0+nA-1's text with the old lines
//	adds only     delete those lines AND one newline (the next one, or the
//	              previous one when they run to the end of the buffer)
//	dels only     insert the old lines before line k (the first line after
//	              the change), or after the last line when there is none
func diffEditRevertEdit(buf, lines []string, bufLine []int, from int) (editor.Edit, string) {
	if from <= 0 || from >= len(lines) || !diffEditChanged(lines[from]) || len(bufLine) != len(lines) {
		return editor.Edit{}, "That row isn't a change"
	}
	if len(buf) == 0 {
		return editor.Edit{}, compareStaleReason
	}
	to := from
	var dels []string
	k0, nA := -1, 0
	for ; to < len(lines) && diffEditChanged(lines[to]); to++ {
		ln := lines[to]
		if ln[0] == '-' {
			dels = append(dels, ln[1:])
			continue
		}
		k := bufLine[to]
		if k0 < 0 {
			k0 = k
		}
		// Adds are contiguous in the buffer: no context line between them.
		if k != k0+nA || k < 0 || k >= len(buf) || buf[k] != ln[1:] {
			return editor.Edit{}, compareStaleReason
		}
		nA++
	}
	old := strings.Join(dels, "\n")
	last := len(buf) - 1
	endOf := func(k int) editor.Position { return editor.Position{Line: k, Col: len([]rune(buf[k]))} }
	switch {
	case nA > 0 && len(dels) > 0:
		return editor.Edit{Start: editor.Position{Line: k0}, End: endOf(k0 + nA - 1), NewText: old}, ""
	case nA > 0:
		switch {
		case k0+nA <= last:
			return editor.Edit{Start: editor.Position{Line: k0}, End: editor.Position{Line: k0 + nA}}, ""
		case k0 > 0:
			return editor.Edit{Start: endOf(k0 - 1), End: endOf(last)}, ""
		}
		return editor.Edit{Start: editor.Position{}, End: endOf(last)}, ""
	}
	k := diffEditBoundary(bufLine, to-1, len(buf))
	if to < len(lines) {
		return editor.Edit{Start: editor.Position{Line: k}, End: editor.Position{Line: k}, NewText: old + "\n"}, ""
	}
	return editor.Edit{Start: endOf(last), End: endOf(last), NewText: "\n" + old}, ""
}

// diffEditRevertChange reverts the change starting at unified line from
// in the live listing: the chip's and the picker's shared verb. One undo
// step (ApplyMultiEdit), unsaved, no confirm — the compare panel's revert
// contract. The listing re-diffs on the next frame like after any edit.
func (a *App) diffEditRevertChange(from int) {
	a.diffEditPrepare()
	s := a.diffEdit.s
	if s == nil {
		return
	}
	t := s.tab
	e, why := diffEditRevertEdit(t.Buffer.Lines, s.lines, s.bufLine, from)
	if why != "" {
		a.flash(why)
		return
	}
	if _, ok := t.ApplyMultiEdit([]editor.Edit{e}); !ok {
		a.flash("The change could not be reverted")
		return
	}
	t.MoveCursorTo(editor.Position{Line: e.Start.Line}, false)
	a.flash("Reverted the change — Undo brings it back")
}

// diffEditRevertPick lists the live listing's changes in a picker — the
// keyboard's door to the chips.
func (a *App) diffEditRevertPick() {
	a.diffEditPrepare()
	s := a.diffEdit.s
	if s == nil {
		return
	}
	var items []paletteItem
	for _, ch := range diffEditChanges(s.lines) {
		from := ch.from
		k := diffEditBoundary(s.bufLine, from-1, len(s.tab.Buffer.Lines))
		add, del := 0, 0
		for i := ch.from; i < ch.to; i++ {
			if s.lines[i][0] == '+' {
				add++
			} else {
				del++
			}
		}
		items = append(items, paletteItem{
			label: "Revert the change at line " + itoa(k+1) + "  (+" + itoa(add) + " −" + itoa(del) + ")",
			run:   func(app *App) { app.diffEditRevertChange(from) },
		})
	}
	if len(items) == 0 {
		a.flash("Nothing to revert — no differences")
		return
	}
	a.openPicker("Revert a change · "+a.relativePathFor(s.tab.Path), items)
}

// -----------------------------------------------------------------------------
// Toggle + ≡ row
// -----------------------------------------------------------------------------

// diffEditToggle is the toolbar's " edit " button on surface s: stop
// editing it, or start at the tab's own caret with the caret's row
// centred (there was no click to keep under the pointer).
func (a *App) diffEditToggle(s diffSurface) {
	if a.diffEditOn(s) {
		a.diffEditEnd(true)
		a.flash("Back to the hunks")
		return
	}
	switch s {
	case diffSurfCompare:
		a.compareEditStart(diffEditAt{}, -1)
	case diffSurfGit:
		a.gitEditStart(diffEditAt{}, -1)
	default:
		a.flash("A commit can't be edited — the compare panel and the git panel's diff can")
	}
}

// diffEditMenuSurface is the surface the ≡ row acts on: the editable one
// last touched while it is still open, else the first open one. Unlike
// activeDiffSurface it accepts a pane with no lines — a comparison that
// found no differences can still be edited.
func (a *App) diffEditMenuSurface() diffSurface {
	if a.lastDiffSurf == diffSurfCompare || a.lastDiffSurf == diffSurfGit {
		if _, ok := a.diffViewOf(a.lastDiffSurf); ok {
			return a.lastDiffSurf
		}
	}
	for _, s := range []diffSurface{diffSurfCompare, diffSurfGit} {
		if _, ok := a.diffViewOf(s); ok {
			return s
		}
	}
	return diffSurfNone
}

// menuDiffEdit is the ≡ View row: stop the session, or start one on the
// diff pane last used. Explains itself rather than dimming when there is
// nothing to edit (the house rule: the fix — opening a pane — is the
// user's to make).
func (a *App) menuDiffEdit() {
	a.closeMenu()
	if s := a.diffEdit.s; s != nil {
		a.diffEditToggle(s.surf)
		return
	}
	s := a.diffEditMenuSurface()
	if s == diffSurfNone {
		a.flash("No diff to edit — open the compare panel or the git panel")
		return
	}
	a.diffEditToggle(s)
}

// diffEditMenuLabel reads as what the row will do.
func (a *App) diffEditMenuLabel() string {
	if a.diffEdit.s != nil {
		return "Diff view: stop editing"
	}
	return "Diff view: edit the file"
}

// diffEditAt is where an edit should start: a buffer line and a DISPLAY
// column on it, as a click on a review pane names them. It is resolved
// against the tab only once the tab is known — the git panel may have
// to open the file first — and an unset one means "the tab's own caret"
// (the toolbar and the ≡ row, which have no click to honour).
type diffEditAt struct {
	line, dcol int
	set        bool
}

// pos resolves the target on tab t, clamped into its buffer (a review
// diff may predate the latest keystroke, so the line may be past EOF).
func (at diffEditAt) pos(t *editor.Tab) editor.Position {
	if !at.set {
		return t.Cursor
	}
	line := clampInt(at.line, 0, t.Buffer.LineCount()-1)
	return editor.Position{Line: line, Col: diffEditRuneCol(t.Buffer.Lines[line], at.dcol)}
}

// diffEditTargetAt maps a press on a REVIEW pane (hunks, not editing) to
// the place it points at, when it is on the new side's text: a context
// or "+" row when unified, the right half of a split row. ok is false
// anywhere else — the old side, a header — so those presses keep their
// review gestures (drag to copy, double-click to jump). lines / pane /
// rows / d are the review pane's; the line comes from diffTargetLine,
// the double-click jump's own mapper.
func diffEditTargetAt(lines []string, pane *diffPane, rows []diffRow, d diffPaint, row, x int) (diffEditAt, bool) {
	if row < 0 || row >= len(rows) {
		return diffEditAt{}, false
	}
	r := rows[row]
	var i, tx int
	if r.full {
		i = r.left
		if !pane.isBody(i) || lines[i][0] == '-' {
			return diffEditAt{}, false
		}
		tx = d.x + 1
	} else {
		if r.right < 0 || x < d.x+(d.w-1)/2+1 {
			return diffEditAt{}, false
		}
		i = r.right
		tx, _ = pane.diffSelTextRect(r, true, d)
	}
	line, ok := diffTargetLine(lines, i)
	if !ok {
		return diffEditAt{}, false
	}
	return diffEditAt{line: line, dcol: max(x-tx, 0), set: true}, true
}

// diffRowNearNewLine is the display row of a review listing closest to
// buffer line k: the first body row showing a new-side line at or past
// it. Where leaving an edit puts the review pane, so the hunk you were
// typing in is the one on screen. -1 when the listing has no such row.
func diffRowNearNewLine(p *diffPane, lines []string, k int) int {
	_, _, newNos, _ := classifyDiffLines(lines)
	kinds := p.kinds
	for i := range lines {
		if i < len(kinds) && (kinds[i] == diffLineContext || kinds[i] == diffLineAdd) && newNos[i]-1 >= k {
			return p.rowOfLine(i)
		}
	}
	return -1
}

// menuButtonRectContains reports whether (x, y) is on the ≡ button — one
// of the presses that does not end an edit (the menu is how a keyboard
// user reaches Undo, or "Diff view: stop editing").
func (a *App) menuButtonRectContains(x, y int) bool {
	mx, my, mw, mh := a.menuButtonRect()
	return x >= mx && x < mx+mw && y >= my && y < my+mh
}
