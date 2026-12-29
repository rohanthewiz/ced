// =============================================================================
// File: internal/app/cursorstyle.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// cursorstyle.go picks the shape of the terminal's own cursor (DECSCUSR,
// N-180). ced shows that cursor in one kind of place: where typing goes in
// (the editor, a dialog's field, the chat box, the terminal strip). There is
// no command mode in which it would sit ON a character, so it is a bar, the
// mark for "between these two", everywhere it appears.
//
//   - Blinking, because most terminals' default cursor is, and the extra
//     carets of a multi-caret edit blink too (multicaret.go).
//   - Those extra carets are painted cells, since a terminal has one cursor.
//     A cell can only be painted whole, so while there are any the cursor is
//     a block as well: one bar among blocks would look like a different thing.
//   - "cursor": "terminal" in config.json leaves the terminal's own shape,
//     for someone who has set one on purpose. A terminal that doesn't know the
//     sequence ignores it, and tcell restores the default on the way out.

package app

import (
	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/userconfig"
)

// resolveCursorStyle turns the "cursor" setting into tcell's style. The
// default style means "don't touch it".
func resolveCursorStyle(mode userconfig.CursorMode) tcell.CursorStyle {
	if mode == userconfig.CursorBar {
		return tcell.CursorStyleBlinkingBar
	}
	return tcell.CursorStyleDefault
}

// applyCursorStyle sets the cursor's shape for the frame being drawn. Per
// frame because carets come and go without telling anyone; tcell sends the
// shape with every cursor move anyway, so this costs nothing on the wire.
func (a *App) applyCursorStyle() {
	style := a.cursorStyle
	if tab := a.activeTabPtr(); style != tcell.CursorStyleDefault && tab != nil && tab.HasCarets() {
		style = tcell.CursorStyleBlinkingBlock
	}
	a.screen.SetCursorStyle(style)
}
