// =============================================================================
// File: internal/filetree/drop.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// drop.go paints where a dragged row would land. The app decides that
// (app/treedrag.go) and sets Tree.DropDir; the tree only shows it.
//
// The WHOLE folder is washed, its own row and every visible row below it,
// rather than the one row under the pointer. The pointer is often on a file,
// and a lit file would say "onto this file" when the drop goes into the folder
// around it, whose own row may be scrolled out of sight.

package filetree

import (
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

const (
	// dropInk is the least contrast a row's text keeps on the wash.
	dropInk = 4.5
	// dropWashFloor is how far the wash must stand off the sidebar. WordHL
	// was made for a word on the editor's page; behind whole rows of the
	// solarized sidebars it all but vanished (1.20:1).
	dropWashFloor = 1.35
)

// dropWash is the fill behind the folder's rows: neutral, so it is not taken
// for the cursor's blue on the row being dragged.
func dropWash(th theme.Theme) tcell.Color {
	return theme.LiftToContrast(th.WordHL, th.SidebarBG, dropWashFloor)
}

// inDrop reports whether the row for n belongs to the folder a drop would go
// into.
func (t *Tree) inDrop(n *Node) bool {
	if t.DropDir == "" || n == nil {
		return false
	}
	return n.Path == t.DropDir || strings.HasPrefix(n.Path, t.DropDir+string(filepath.Separator))
}

// paintDrop washes one finished row, keeping its text. It runs over the cells
// already drawn, so the row's own colour rules stay in drawNodeRow alone. Text
// is lifted where the wash takes its contrast, and the folder itself is bold.
func (t *Tree) paintDrop(scr tcell.Screen, th theme.Theme, x, y, w int, n *Node) {
	wash := dropWash(th)
	for cx := x; cx < x+w; {
		r, comb, st, cw := scr.GetContent(cx, y)
		fg, _, _ := st.Decompose()
		st = st.Background(wash).Foreground(theme.LiftToContrast(fg, wash, dropInk))
		if n.Path == t.DropDir {
			st = st.Bold(true)
		}
		scr.SetContent(cx, y, r, comb, st)
		cx += max(cw, 1) // a wide character owns the cell after it too
	}
}
