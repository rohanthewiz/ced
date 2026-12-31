// =============================================================================
// File: internal/app/mdselect.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-11
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// mdselect.go is drag-to-select over a markdown PREVIEW (markdown.go).
// ced captures the mouse, so the terminal's own drag-select never
// reaches the rendered document; without this the preview was the one
// text surface whose words could not be lifted at all. It follows the
// diff panes' design (diffselect.go) rather than the editor's, because a
// preview has no caret and no buffer positions — only display rows:
//
//   - SELECTION LIVES IN DISPLAY-ROW SPACE: (index into the preview's
//     rows, rune column of that row). Scrolling never shifts it. It is
//     stamped with the tab, its EditRev and the layout width, and any
//     mismatch drops it — a selection over rows that are no longer the
//     rows on screen cannot survive by accident.
//
//   - WHAT YOU SEE IS WHAT YOU COPY: the rendered text (no `**`, no
//     fence markers), one line per display row, trailing padding
//     trimmed. A wrapped paragraph copies as the lines it shows.
//
//   - COPY ON RELEASE (⌘C rarely crosses tmux), the diff panes' rule;
//     ⌘C with a live selection copies it again, Esc clears it, a plain
//     click selects nothing. The double-click "edit this line" gesture
//     is untouched: its first press merely arms an empty anchor.
//
//   - The drag runs under the editor's own dragMode ("editor") and its
//     edge auto-scroll, branching on the preview at each step, so no
//     new drag mode has to be threaded through handleMouse.

package app

import (
	"strings"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/editor"
)

// mdSelState is the preview's drag selection. tab / rev / width say
// which layout the row indices belong to; active is set by the press
// even though nothing is selected until the pointer moves.
type mdSelState struct {
	active       bool
	tab          *editor.Tab
	rev, width   int
	anchor, head diffSelPos
}

// mdSelClear drops the preview selection — Esc's side effect, a toggle,
// and a press outside the editor.
func (a *App) mdSelClear() { a.mdSel = mdSelState{} }

// mdSelLayoutWidth is the content width the preview is laid out at, the
// same question markdownRows asks.
func (a *App) mdSelLayoutWidth() int {
	_, _, ew, _ := a.editorRect()
	_, width := a.markdownTab().MDLayout(ew)
	return width
}

// mdSelRange returns the live selection ordered start → end, or ok=false
// when there is none, it is empty, or it belongs to a layout that is no
// longer on screen (another tab, an edit, a resize, the preview closed).
func (a *App) mdSelRange() (start, end diffSelPos, ok bool) {
	s := a.mdSel
	if !s.active || s.tab == nil || a.markdownTab() != s.tab ||
		s.tab.EditRev != s.rev || a.mdSelLayoutWidth() != s.width {
		return diffSelPos{}, diffSelPos{}, false
	}
	start, end = s.anchor, s.head
	if end.before(start) {
		start, end = end, start
	}
	if start == end {
		return start, end, false
	}
	return start, end, true
}

// mdSelPosAt maps a screen cell to a selection position, clamped into
// the pane and onto real rows, so a drag that wanders outside keeps
// extending sensibly. Column 0 of a row is the cell after the preview's
// left margin (MDLayout).
func (a *App) mdSelPosAt(t *editor.Tab, rows []editor.MDRow, x, y int) diffSelPos {
	ex, ey, ew, eh := a.editorRect()
	ly := y - ey
	if ly < 0 {
		ly = 0
	}
	if ly >= eh {
		ly = eh - 1
	}
	row := t.MDScroll + ly
	if row >= len(rows) {
		row = len(rows) - 1
	}
	if row < 0 {
		return diffSelPos{}
	}
	lx := x - ex
	if lx >= ew {
		lx = ew - 1
	}
	left, _ := t.MDLayout(ew)
	col := lx - left
	if col < 0 {
		col = 0
	}
	if n := len(rows[row].Runes); col > n {
		col = n
	}
	return diffSelPos{row: row, col: col}
}

// mdSelStart arms a selection at the press — a new anchor that selects
// nothing, which is also how a plain click clears the old highlight.
func (a *App) mdSelStart(t *editor.Tab, x, y int) {
	rows := a.markdownRows(t)
	if len(rows) == 0 {
		a.mdSelClear()
		return
	}
	p := a.mdSelPosAt(t, rows, x, y)
	a.mdSel = mdSelState{
		active: true, tab: t, rev: t.EditRev, width: a.mdSelLayoutWidth(),
		anchor: p, head: p,
	}
}

// mdSelExtend moves the selection's head to the pointer.
func (a *App) mdSelExtend(t *editor.Tab, x, y int) {
	if !a.mdSel.active || a.mdSel.tab != t {
		return
	}
	rows := a.markdownRows(t)
	if len(rows) == 0 {
		return
	}
	a.mdSel.head = a.mdSelPosAt(t, rows, x, y)
}

// markdownDrag is the editor drag's preview branch: extend the
// selection, with the editor's edge auto-scroll when the pointer leaves
// the pane above or below (handleAutoScroll calls back into the preview).
func (a *App) markdownDrag(t *editor.Tab, x, y int) {
	_, ey, _, eh := a.editorRect()
	a.lastDragX, a.lastDragY = x, y
	switch {
	case y < ey:
		a.startAutoScroll(-1)
	case y >= ey+eh:
		a.startAutoScroll(1)
	default:
		a.stopAutoScroll()
	}
	a.mdSelExtend(t, x, y)
}

// markdownAutoScroll is one auto-scroll tick over a preview: scroll a
// row, then extend the selection to the edge row it uncovered.
func (a *App) markdownAutoScroll(t *editor.Tab) {
	a.markdownScroll(t, a.autoScrollDir)
	_, ey, _, eh := a.editorRect()
	y := ey + eh - 1
	if a.autoScrollDir < 0 {
		y = ey
	}
	a.mdSelExtend(t, a.lastDragX, y)
}

// mdSelText is the selected text: each row's runes between the ends,
// trailing padding trimmed (code rows are padded to the slab's width),
// one line per display row. The rows of an image have no text and are left out:
// its label is copied, and twenty empty lines under it would be in the way.
func (a *App) mdSelText() string {
	start, end, ok := a.mdSelRange()
	if !ok {
		return ""
	}
	rows := a.markdownRows(a.mdSel.tab)
	var b strings.Builder
	first := true
	for r := start.row; r <= end.row && r < len(rows); r++ {
		if rows[r].Picture != nil {
			continue
		}
		rs := rows[r].Runes
		from, to := 0, len(rs)
		if r == start.row {
			from = min(start.col, len(rs))
		}
		if r == end.row {
			to = min(end.col, len(rs))
		}
		if !first {
			b.WriteByte('\n')
		}
		first = false
		if from < to {
			// Stripped: a selected wide character comes with the
			// filler that holds its second cell.
			b.WriteString(strings.TrimRight(cells.Strip(string(rs[from:to])), " "))
		}
	}
	return b.String()
}

// mdSelCopy puts the selection on both clipboards (chatCopy, the shared
// path). hint makes an empty selection say how to select — the ⌘C door
// wants that; the release doesn't.
func (a *App) mdSelCopy(hint bool) {
	text := a.mdSelText()
	if text == "" {
		if hint {
			a.flash("Drag across the preview to select text — it copies on release")
		}
		return
	}
	a.chatCopy(text, plural(strings.Count(text, "\n")+1, "line", "lines"))
}

// mdSelLive reports whether the preview holds a non-empty selection —
// ⌘C's test for whether the preview, not cmdCopy, owns the copy.
func (a *App) mdSelLive() bool {
	_, _, ok := a.mdSelRange()
	return ok
}

// mdFindFromSelection makes a search of t's page start at the selection it
// was opened on, the way the source view's starts at the caret's. The
// highlight goes: the find colours are about to say the same thing, and it
// would cover them.
func (a *App) mdFindFromSelection(t *editor.Tab) {
	if start, _, ok := a.mdSelRange(); ok {
		t.MDFindFrom(a.markdownRows(t), start.row, start.col)
	}
	a.mdSelClear()
}

// paintMarkdownSelection washes the selected cells with the selection
// background, over what renderMarkdown drew — the editor's selection
// colour, so a highlight reads the same in both views.
func (a *App) paintMarkdownSelection() {
	start, end, ok := a.mdSelRange()
	if !ok {
		return
	}
	t := a.mdSel.tab
	rows := a.markdownRows(t)
	ex, ey, ew, eh := a.editorRect()
	left, _ := t.MDLayout(ew)
	for i := 0; i < eh; i++ {
		r := t.MDScroll + i
		if r < start.row || r > end.row || r >= len(rows) {
			continue
		}
		from, to := 0, len(rows[r].Runes)
		if r == start.row {
			from = start.col
		}
		if r == end.row {
			to = min(end.col, to)
		}
		for c := from; c < to; c++ {
			cx := ex + left + c
			if cx >= ex+ew {
				break
			}
			mainc, comb, st, _ := a.screen.GetContent(cx, ey+i)
			a.screen.SetContent(cx, ey+i, mainc, comb, st.Background(a.theme.Selection))
		}
	}
}

// mdSelClearOutside drops the highlight when a press lands outside the
// editor pane, so ⌘C after clicking elsewhere copies that surface's text,
// not a preview selection the user moved on from.
func (a *App) mdSelClearOutside(x, y int) {
	ex, ey, ew, eh := a.editorRect()
	if x < ex || x >= ex+ew || y < ey || y >= ey+eh {
		a.mdSelClear()
	}
}
