// =============================================================================
// File: internal/editor/widecells.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// widecells.go is what the editor package needs for characters two cells
// wide (N-174), beyond asking RuneVisualWidth.
//
// The two views of a file take the two routes internal/cells describes. The
// source view keeps the buffer's runes and converts between rune and column,
// as it always had to for tabs. The markdown preview lays CELLS out, one
// mdCell per screen cell, so a wide character is followed by a cell holding
// cells.Filler: wrapping, tables, link runs, find stamps and the drag
// selection all go on counting cells and stay right.
//
//	mdCell   日   ▯   本   ▯   ·
//	at.off   0    0    1    1    2     a filler is stamped as its character

package editor

import "github.com/rohanthewiz/ced/internal/cells"

// appendWide appends c to out, with the fillers that make a wide character
// as many cells long as it is drawn.
func appendWide(out []mdCell, c mdCell) []mdCell {
	out = append(out, c)
	for n := cells.RuneWidth(c.r); n > 1; n-- {
		out = append(out, mdCell{r: cells.Filler, st: c.st, link: c.link, at: c.at})
	}
	return out
}

// splitCells cuts a row of at most width cells off the front of cs. A wide
// character that would be cut in half goes to the rest, which leaves the row
// a cell short. One that can never fit, in a column a single cell wide, is
// drawn as "…": the row has to get shorter, or its caller would never end.
func splitCells(cs []mdCell, width int) (row, rest []mdCell) {
	if len(cs) <= width {
		return cs, nil
	}
	cut := width
	for cut > 0 && cs[cut].r == cells.Filler {
		cut--
	}
	if cut > 0 {
		return cs[:cut:cut], cs[cut:]
	}
	rest = cs[1:]
	for len(rest) > 0 && rest[0].r == cells.Filler {
		rest = rest[1:]
	}
	c := cs[0]
	c.r = '…'
	return []mdCell{c}, rest
}

// String is the row's text, as it reads.
func (r MDRow) String() string { return cells.Strip(string(r.Runes)) }

// scrollXToShow is the horizontal scroll at which the caret at rune col of
// line is inside a view contentW cells wide, moving as little as possible
// from the scroll there is. Both are rune indexes and the view is measured
// in cells, so on a line of tabs or wide characters it takes a walk: by rune
// count alone the caret of a Japanese line runs off the right edge halfway
// through it.
func scrollXToShow(line string, scrollX, col, contentW int) int {
	if col < scrollX {
		return col
	}
	// The caret needs its character whole, but only the first cell of a tab.
	end, i := 0, 0
	need := 1
	for _, r := range line {
		if i == col {
			if r != '\t' {
				need = RuneVisualWidth(r, end)
			}
			break
		}
		end += RuneVisualWidth(r, end)
		i++
	}
	end += need
	visual, i := 0, 0
	for _, r := range line {
		if i >= col || i >= scrollX && end-visual <= contentW {
			break
		}
		visual += RuneVisualWidth(r, visual)
		i++
	}
	return max(i, scrollX)
}
