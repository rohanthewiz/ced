// =============================================================================
// File: internal/app/framescreen.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Sending the terminal only what changed (N-179).
//
// draw() is immediate mode: it clears the screen and paints everything
// again, every frame. That is meant to be cheap, because tcell compares the
// result with what the terminal already shows and sends the difference. It
// wasn't. tcell marks a cell dirty when its text differs from what the BUFFER
// held a moment ago, not from what the terminal shows, and just after a
// Clear the buffer holds blanks:
//
//	                    cell 'f', already on the terminal
//	Clear()             buffer ' '
//	SetContent('f')     ' ' → 'f': "changed" → dirty → sent again
//
// So every non-blank cell went out on every frame. At 200×60 one typed
// character cost about 19 KB. A local terminal hides that; ssh doesn't.
//
// frameScreen puts a buffer in between. draw() clears and paints THAT, and
// Show hands tcell only the cells that differ from what it holds:
//
//	draw ──▶ back ──Show: compare──▶ tcell's buffer ──▶ terminal
//	         (cleared each frame)    (never cleared)
//
// Design choices:
//
//   - A wrapper around tcell.Screen, not a change to draw(). Dropping the
//     Clear would mean proving that every surface paints every cell it owns
//     in every state; a frame that starts blank has no such rule to break.
//   - tcell's own buffer is the record of what was sent, so there is no
//     third copy to fall out of step with it, and tcell still settles what
//     only it can: resizes, and the cell a wide character covers.
//   - EVERY method that draws or reads cells is overridden. One left to the
//     embedded Screen would paint tcell's buffer behind this one's back and
//     be erased by the next Show (TestFrameScreen_EveryDrawingMethod).
//   - Sending everything had one use: it cleaned up what ANOTHER program
//     wrote over the screen (a background job of the shell ced was started
//     from, a `wall`), at the next keystroke. repaintAll keeps that, when
//     the pane gets focus back; a resize already repaints. It marks cells
//     rather than calling Sync, which blanks the screen first and flashes on
//     a terminal without synchronized output.
//
// Tests build App on a bare SimulationScreen, which shows the same cells
// either way.

package app

import (
	"github.com/gdamore/tcell/v2"
)

// frameScreen is a tcell.Screen whose drawing goes to a back buffer until
// Show. Everything that isn't about cells (events, modes, the cursor) is the
// embedded Screen's; the cursor's place is noted on the way through, because
// tcell won't say where it put it.
type frameScreen struct {
	tcell.Screen
	back tcell.CellBuffer
	// repaint asks the next Show to send every cell, changed or not.
	repaint bool
	// fresh says tcell's buffer may hold cells nobody has drawn yet, as it
	// does at the start and after a resize. Get reports such a cell as a
	// space, so a blank would compare equal and never be drawn, and no
	// repaint could reach it either: to tcell it has nothing to show.
	fresh bool
	// cursorX, cursorY is where the cursor was last put, x -1 when hidden.
	cursorX, cursorY int
	// beforeFini runs once, before the terminal is handed back, whichever way
	// ced ends (pictures.go).
	beforeFini func()
}

// newFrameScreen wraps scr.
func newFrameScreen(scr tcell.Screen) *frameScreen {
	return &frameScreen{Screen: scr, cursorX: -1, cursorY: -1}
}

// Clear blanks the back buffer; the terminal keeps its picture until Show.
func (f *frameScreen) Clear() {
	f.Fill(' ', tcell.StyleDefault)
}

// Fill also fits the back buffer to the window. That is enough, since every
// frame starts with a Clear: a resize that lands mid-frame leaves this one
// short, and its EventResize brings the next.
func (f *frameScreen) Fill(r rune, style tcell.Style) {
	w, h := f.Screen.Size()
	if bw, bh := f.back.Size(); bw != w || bh != h {
		f.back.Resize(w, h)
		f.fresh = true
	}
	f.back.Fill(r, style)
}

// Put draws one grapheme, as tcell.Screen's does.
func (f *frameScreen) Put(x, y int, str string, style tcell.Style) (string, int) {
	return f.back.Put(x, y, str, style)
}

// PutStr draws str in the default style.
func (f *frameScreen) PutStr(x, y int, str string) {
	f.PutStrStyled(x, y, str, tcell.StyleDefault)
}

// PutStrStyled draws str from (x, y) up to the edge of the screen.
func (f *frameScreen) PutStrStyled(x, y int, str string, style tcell.Style) {
	cols, rows := f.back.Size()
	for width := 0; str != "" && x < cols && y < rows; x += width {
		if str, width = f.back.Put(x, y, str, style); width == 0 {
			return
		}
	}
}

// SetCell is SetContent's older form; no rune means a blank.
func (f *frameScreen) SetCell(x, y int, style tcell.Style, ch ...rune) {
	if len(ch) == 0 {
		ch = []rune{' '}
	}
	f.back.Put(x, y, string(ch), style)
}

// SetContent draws one character with its combining marks.
func (f *frameScreen) SetContent(x, y int, mainc rune, combc []rune, style tcell.Style) {
	f.back.SetContent(x, y, mainc, combc, style)
}

// Get reads a cell of the frame being drawn, not of the one on the terminal:
// an overlay asks what it is about to cover.
func (f *frameScreen) Get(x, y int) (string, tcell.Style, int) {
	return f.back.Get(x, y)
}

// GetContent is Get in runes.
func (f *frameScreen) GetContent(x, y int) (rune, []rune, tcell.Style, int) {
	return f.back.GetContent(x, y)
}

// ShowCursor puts the cursor at (x, y).
func (f *frameScreen) ShowCursor(x, y int) {
	f.cursorX, f.cursorY = x, y
	f.Screen.ShowCursor(x, y)
}

// HideCursor takes the cursor off the screen.
func (f *frameScreen) HideCursor() {
	f.cursorX, f.cursorY = -1, -1
	f.Screen.HideCursor()
}

// GetCursor reports where this frame has put the cursor so far, in the shape
// of the simulation screen's method, so a caller can ask either.
func (f *frameScreen) GetCursor() (x, y int, visible bool) {
	return f.cursorX, f.cursorY, f.cursorX >= 0
}

// SetStyle changes what tcell.StyleDefault looks like. tcell compares cells
// by style, so one drawn in StyleDefault reads as unchanged and would keep
// the old theme's colors: send them all.
func (f *frameScreen) SetStyle(style tcell.Style) {
	f.Screen.SetStyle(style)
	f.repaint = true
}

// Sync redraws the terminal from tcell's buffer, which it first fits to the
// window (the loop calls it on a resize).
func (f *frameScreen) Sync() {
	f.Screen.Sync()
	f.fresh = true
}

// Show sends the frame: the cells that differ from the last one, or all of
// them after repaintAll.
func (f *frameScreen) Show() {
	if f.fresh {
		f.fresh = false
		f.Screen.Fill(' ', tcell.StyleDefault)
	}
	w, h := f.back.Size()
	for y := range h {
		for x := range w {
			str, style, width := f.back.Get(x, y)
			oldStr, oldStyle, oldWidth := f.Screen.Get(x, y)
			if str != oldStr || style != oldStyle || width != oldWidth {
				f.Screen.Put(x, y, str, style)
			}
		}
	}
	if f.repaint {
		f.repaint = false
		// Unlocking a region is tcell's one public way to mark cells dirty
		// without blanking the terminal. ced locks none.
		f.Screen.LockRegion(0, 0, w, h, false)
	}
	f.Screen.Show()
}

// Fini hands the terminal back.
func (f *frameScreen) Fini() {
	if fn := f.beforeFini; fn != nil {
		f.beforeFini = nil
		fn()
	}
	f.Screen.Fini()
}

// repaintAll makes the next Show send every cell.
func (f *frameScreen) repaintAll() {
	f.repaint = true
}

// repaintOnFocusIn repaints the whole screen when the pane gets focus, to
// clear away anything another program wrote over it (see the header). A
// screen that isn't a frameScreen (tests) has nothing to repaint.
func (a *App) repaintOnFocusIn(focused bool) {
	if f, ok := a.screen.(*frameScreen); ok && focused {
		f.repaintAll()
	}
}
