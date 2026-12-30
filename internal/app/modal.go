// =============================================================================
// File: internal/app/modal.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-08
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// modal.go defines the single-slot modal abstraction every secondary
// overlay (prompt, confirm, dirty-close, form, tree context menu, file
// finder) implements. Exactly one modal can be up at a time — App.modal
// holds it, nil means none — so the event router needs one dispatch
// instead of a per-modal precedence chain, and adding a new modal means
// implementing the interface rather than threading new fields through
// App, handleKey, handleMouse, closeAllModals, and draw in lockstep.
//
// Each modal struct owns its own state, so "capture the callback before
// closing" gymnastics are unnecessary: closing just clears App.modal
// while the method's receiver keeps the fields alive for the duration
// of the call.
//
// The file also hosts two small shared building blocks:
//
//   - btnRect: a clickable button rectangle. Draw code and mouse
//     hit-tests consume the same btnRect, which kills the old failure
//     mode where a button's drawn columns and its click columns were
//     hard-coded separately and drifted apart.
//   - textField: single-line text input state (value, caret, hscroll)
//     with shared key handling, click-to-position, and rendering.
//     Previously triplicated across the prompt, form, and finder.

package app

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rohanthewiz/ced/internal/cells"
)

// modal is the contract every secondary overlay implements. While a
// modal is open it owns the keyboard and the mouse: handleKey and
// handleMouse receive every event, and by convention Esc cancels and a
// click outside the modal's rectangle dismisses it. draw paints the
// modal above everything else; it runs last in App.draw.
type modal interface {
	handleKey(a *App, ev *tcell.EventKey)
	handleMouse(a *App, x, y int, btn tcell.ButtonMask)
	draw(a *App)
}

// replacedModal is the optional half of the contract for a modal that
// BORROWED editor state while it was up — the live Find-all prompt moves
// the view and tints the tab, the Find-all list tints it — and must hand
// it back however it goes. Its own exits (Esc, Enter, a click outside)
// already do. What they can't see is the slot being taken from under them:
// openModal from an arrival that didn't decline an occupied slot, or any
// other closeAllModals. closeAllModals calls replaced for that case, with
// the slot ALREADY cleared, so the hook can't be re-entered and needs no
// guard against its own exits (each clears the slot before acting, so
// none of them reaches here).
//
//	own exit:  Esc / Enter / click ──► closeModal ──► restore (its own)
//	replaced:  openModal(other) ──► closeAllModals ──► replaced ──► restore
//
// A hook must not open a modal itself (closeAllModals would recurse) and
// should be idempotent: the Find-all list's replace confirm, for one,
// displaces the list and then restores its tint by hand as well.
type replacedModal interface {
	modal
	replaced(a *App)
}

// openModal installs m as the active modal, dismissing any other modal
// (and the main menu / find bar) first so overlays stay mutually
// exclusive — the invariant the old per-modal open helpers each
// enforced by hand.
func (a *App) openModal(m modal) {
	a.closeAllModals()
	a.modal = m
}

// closeModal dismisses the active modal without running any callback.
// Kept tiny and symmetrical with openModal so intent reads clearly at
// call sites ("dismiss" vs "the modal finished its job").
func (a *App) closeModal() {
	a.modal = nil
}

// -----------------------------------------------------------------------------
// Buttons
// -----------------------------------------------------------------------------

// btnRect is a one-row button: origin plus width in cells. Modals
// compute their button rects in a single method that both draw and
// mouse hit-testing call, so geometry can't drift between the two.
type btnRect struct {
	x, y, w int
}

// contains reports whether the screen cell (x, y) falls inside the button.
func (b btnRect) contains(x, y int) bool {
	return y == b.y && x >= b.x && x < b.x+b.w
}

// -----------------------------------------------------------------------------
// Shared single-line text field
// -----------------------------------------------------------------------------

// textField is the state of a single-line text input: the value, the
// caret position (rune index), and the first visible rune, which moves to
// keep the caret in view when the value outgrows the field.
type textField struct {
	value  []rune
	cursor int
	scroll int
	// secret draws a * for every character: a password's field. String still
	// has the text.
	secret bool
}

// shown is the value as it is on the screen, one rune for one rune.
func (f *textField) shown() []rune {
	if !f.secret {
		return f.value
	}
	return []rune(strings.Repeat("*", len(f.value)))
}

// newTextField builds a field pre-filled with initial, caret at the end
// — the convention every input in the editor uses so the user can
// immediately append or select-all-and-retype.
func newTextField(initial string) textField {
	v := []rune(initial)
	return textField{value: v, cursor: len(v)}
}

// String returns the field's current value.
func (f *textField) String() string { return string(f.value) }

// handleKey applies one keystroke of standard single-line editing:
// Left/Right/Home/End caret motion, Backspace/Delete, printable rune
// insertion. Esc and Enter are deliberately not handled — those mean
// different things to different modals, so callers route them first.
// Returns handled=true when the key was consumed and edited=true when
// the value changed, so callers can refresh dependent state (e.g. the
// finder re-runs its query only on real edits).
func (f *textField) handleKey(ev *tcell.EventKey) (handled, edited bool) {
	switch ev.Key() {
	case tcell.KeyLeft:
		if f.cursor > 0 {
			f.cursor--
		}
		return true, false
	case tcell.KeyRight:
		if f.cursor < len(f.value) {
			f.cursor++
		}
		return true, false
	case tcell.KeyHome:
		f.cursor = 0
		return true, false
	case tcell.KeyEnd:
		f.cursor = len(f.value)
		return true, false
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if f.cursor > 0 {
			f.value = append(f.value[:f.cursor-1], f.value[f.cursor:]...)
			f.cursor--
			return true, true
		}
		return true, false
	case tcell.KeyDelete:
		if f.cursor < len(f.value) {
			f.value = append(f.value[:f.cursor], f.value[f.cursor+1:]...)
			return true, true
		}
		return true, false
	case tcell.KeyRune:
		r := ev.Rune()
		if r < 0x20 {
			return true, false
		}
		next := make([]rune, 0, len(f.value)+1)
		next = append(next, f.value[:f.cursor]...)
		next = append(next, r)
		next = append(next, f.value[f.cursor:]...)
		f.value = next
		f.cursor++
		return true, true
	}
	return false, false
}

// insertString splices s in at the caret and leaves the caret after it —
// the paste counterpart to handleKey's per-rune insertion, so a pasted
// blob costs one splice instead of one per character. The value is
// inserted verbatim: sanitizing (a single-line field has no meaning for
// newlines) belongs to the caller, which knows its own paste policy.
func (f *textField) insertString(s string) {
	if s == "" {
		return
	}
	add := []rune(s)
	next := make([]rune, 0, len(f.value)+len(add))
	next = append(next, f.value[:f.cursor]...)
	next = append(next, add...)
	next = append(next, f.value[f.cursor:]...)
	f.value = next
	f.cursor += len(add)
}

// clickAt moves the caret to the rune under a click at screen column x,
// given the field's visible span [fieldStart, fieldEnd). Clicks past
// the end of the value park the caret at the end.
func (f *textField) clickAt(fieldStart, fieldEnd, x int) {
	if x < fieldStart || x >= fieldEnd {
		return
	}
	f.scroll = clampInt(f.scroll, 0, len(f.value))
	f.cursor = f.scroll + runeAtCell(f.shown()[f.scroll:], x-fieldStart)
}

// adjustScroll slides the horizontal scroll window so the caret stays
// visible within a field of the given width.
func (f *textField) adjustScroll(width int) {
	if width <= 0 {
		f.scroll = 0
		return
	}
	if f.cursor < f.scroll {
		f.scroll = f.cursor
	}
	// Back from the caret, as far as the field reaches with a cell left for
	// the caret itself.
	shown := f.shown()
	first, room := f.cursor, width-1
	for first > 0 {
		if room -= cells.RuneWidth(shown[first-1]); room < 0 {
			break
		}
		first--
	}
	f.scroll = max(f.scroll, first, 0)
}

// draw renders the field on row y across [fieldStart, fieldEnd),
// including the one-cell inset on each side that every modal input
// paints, and places the terminal caret when showCaret is set (the
// focused field owns the real cursor; unfocused form rows don't).
func (f *textField) draw(scr tcell.Screen, y, fieldStart, fieldEnd int, style tcell.Style, showCaret bool) {
	width := fieldEnd - fieldStart
	f.adjustScroll(width)
	for cx := fieldStart - 1; cx <= fieldEnd; cx++ {
		scr.SetContent(cx, y, ' ', nil, style)
	}
	shown := f.shown()
	cells.Draw(scr, fieldStart, y, width, string(shown[min(f.scroll, len(shown)):]), style)
	if showCaret {
		caret := fieldStart + runesWidth(shown[f.scroll:f.cursor])
		if caret >= fieldStart && caret <= fieldEnd {
			scr.ShowCursor(caret, y)
		}
	}
}
