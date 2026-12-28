// =============================================================================
// File: internal/app/widecells.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// CJK characters and most emoji take two cells of the terminal. Everything
// here that measures, cuts or places text counts CELLS (internal/cells);
// what counts RUNES is an index into a text, and says so with
// utf8.RuneCountInString. This file holds what the panels share for that:
//
//	runeLen, clipRunes, elide …   by cells, in the files they grew up in
//	labelSuffix                   " (some/folder)" of a ≡ row, cut to fit
//	cutIndex                      how many runes of a line fit in w cells
//	mendWideRunes                 the seam where something is drawn over
//	                              half of a wide character
//
// A surface where the user points at characters (a diff, the chat) shows
// its text PADDED instead (cells.Pad), so that a column is a rune index
// there; copies leave through cells.Strip.

package app

import (
	"github.com/rohanthewiz/ced/internal/cells"
)

// mendWideRunes blanks every wide character that something was drawn over
// the second half of: the border of a popup, a panel's edge, an overflow
// marker. The terminal can't show half a character, and tcell settles it for
// the character: it skips the cell after a wide one, so the popup would lose
// that piece of its border.
//
//	text     日 本 語       text with a box over the last half of 本
//	box         │ x │      tcell alone:  日本 x │    (its border is gone)
//	                       mended:       日 │ x │
//
// It runs once over the finished frame rather than in every overlay: which
// character an overlay ends up cutting depends on all that was drawn before.
// Whoever draws a wide character blanks the cells it covers (cells.DrawFunc,
// Tab.Render), so anything else in one of them came later.
func (a *App) mendWideRunes() {
	w, h := a.screen.Size()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			_, st, n := a.screen.Get(x, y)
			for k := 1; k < n && x+k < w; k++ {
				if over, _, _ := a.screen.Get(x+k, y); over != " " && over != "" {
					a.screen.SetContent(x, y, ' ', nil, st)
					break
				}
			}
		}
	}
}

// labelSuffix is the part of a ≡ row's label that names what the row acts
// on, such as " (in src/app)": rel between open and end, cut from the front
// to maxLabelSuffix cells with the brackets, because the last folder of a
// path is the one that tells.
func labelSuffix(open, rel, end string) string {
	return open + cells.ClipFront(rel, maxLabelSuffix-runeLen(open+end)) + end
}

// cutIndex is how many of the runes in r fit in w cells. At least one, so a
// caller that wraps gets on even where a wide rune can't fit.
func cutIndex(r []rune, w int) int {
	n := 0
	for i, c := range r {
		if n += cells.RuneWidth(c); n > w {
			return max(i, 1)
		}
	}
	return len(r)
}

// runesWidth is runeLen for the rune slices the input fields hold.
func runesWidth(r []rune) int {
	n := 0
	for _, c := range r {
		n += cells.RuneWidth(c)
	}
	return n
}

// runeAtCell is the index of the rune that cell col of r's text shows, or
// len(r) past its end: a click, read as a caret position.
func runeAtCell(r []rune, col int) int {
	return cells.Index(string(r), col)
}
