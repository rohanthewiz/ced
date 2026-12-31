// =============================================================================
// File: internal/app/textpaste.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-15
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// textpaste.go implements bracketed-paste handling for the editor buffer.
// The screen enables paste mode (see App.New's scr.EnablePaste), so a
// terminal paste arrives wrapped in an EventPaste{start} … content-as-
// key-events … EventPaste{end} sequence instead of a raw stream of
// keystrokes. When an editable tab is the paste target we accumulate the
// content verbatim and splice it in as ONE InsertString.
//
// That single verbatim insert is the whole point. Replaying a paste as
// keystrokes ran each pasted tab through handleKey's `KeyTab →
// tab.IndentUnit` branch (so pasted code lost its exact indentation when
// the buffer's unit was spaces) and pushed every rune through the
// leader/shortcut machinery. Inserting the accumulated string once keeps
// tabs and newlines byte-for-byte and collapses the paste into a single
// undo step.
//
// Only the editor is gated. When a modal, the find bar, the menu, or a
// focused terminal owns the keyboard, `pasting` stays false and the
// content flows through handleKey as ordinary key events — exactly the
// pre-bracketed-paste behavior, so those single-line inputs are
// unaffected and there's no regression. Terminals that don't understand
// the enable sequence never send the markers, so the paste also arrives
// as raw keys there: the fix degrades silently, same contract as the
// formatter and LSP layers.
//
// All handling runs on the main loop; there is no locking here.

package app

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rohanthewiz/ced/internal/editor"
)

// handlePaste processes a bracketed-paste boundary event. A start marker
// arms accumulation only when a surface that wants the content whole is
// the focus target — an editable tab, the focused chat composer, or the
// focused terminal input; otherwise it leaves `pasting` false so the
// content flows as normal key events. An end marker flushes whatever was
// accumulated into that surface as a single insert.
func (a *App) handlePaste(ev *tcell.EventPaste) {
	if ev.Start() {
		a.pasting = a.comparePasteTarget() || a.chatPasteTarget() ||
			a.termPasteTarget() || a.gitPanelPasteTarget() || a.editorPasteTarget() != nil
		a.pasteBuf = a.pasteBuf[:0]
		a.pasteCR = false
		return
	}
	if !a.pasting {
		return
	}
	a.pasting = false
	if len(a.pasteBuf) == 0 {
		return
	}
	// Re-resolve the target rather than trust the one seen at start:
	// nothing can steal focus mid-paste (no events run between the
	// markers), but a nil-safe re-check means a flush never panics if
	// that assumption ever changes. Chat is checked before the terminal,
	// matching handleKey's focus tiebreak; all three predicates exclude
	// each other anyway, so the order is only a formality.
	switch {
	// An armed compare panel outranks every other surface: arming it was
	// the user's most recent deliberate act, and it can only be armed by
	// that act — so it never steals a paste nobody redirected.
	case a.comparePasteTarget():
		a.compareInsertPaste(string(a.pasteBuf))
	case a.chatPasteTarget():
		a.chatInsertPaste(string(a.pasteBuf))
	case a.termPasteTarget():
		a.termInsertPaste(string(a.pasteBuf))
	case a.gitPanelPasteTarget():
		a.flash(gitPanelPasteNote)
	default:
		if tab := a.editorPasteTarget(); tab != nil {
			tab.InsertString(string(a.pasteBuf))
		}
	}
	a.pasteBuf = a.pasteBuf[:0]
}

// accumulatePaste appends one key event's literal content to the paste
// buffer while a paste is in flight. Enter becomes a newline and Tab a
// literal tab — the exact characters raw handleKey would otherwise
// destroy (IndentUnit substitution, leader routing). Non-text keys inside
// a paste (arrows, control chars, a stray Esc from the parser) carry no
// insertable content and are dropped.
//
// BOTH line endings have to be caught here, and that is the whole
// subtlety. tcell's parser special-cases a CR into KeyEnter but sends a
// bare LF down the generic control-key path as KeyCtrlJ (KeyCtrlSpace+10,
// ModCtrl) — so matching KeyEnter alone silently DROPS every newline of a
// paste from a terminal that forwards the clipboard's bytes unchanged.
// Terminals disagree about this: xterm and its descendants translate LF
// to CR on the way in, while others do not, so a multi-line paste landed
// as one joined line in some hosts and correctly in others. A CRLF pair
// is two events that each mean "line break", hence the pasteCR fold — the
// same one-break-per-pair rule flattenPaste applies for single-line
// fields.
func (a *App) accumulatePaste(ev *tcell.EventKey) {
	wasCR := a.pasteCR
	a.pasteCR = false
	switch ev.Key() {
	case tcell.KeyRune:
		a.pasteBuf = append(a.pasteBuf, ev.Rune())
	case tcell.KeyEnter: // CR (0x0D)
		a.pasteBuf = append(a.pasteBuf, '\n')
		a.pasteCR = true
	case tcell.KeyCtrlJ: // LF (0x0A), which tcell reports as a control key
		if wasCR {
			return // second half of a CRLF pair; the CR already broke the line
		}
		a.pasteBuf = append(a.pasteBuf, '\n')
	case tcell.KeyTab:
		a.pasteBuf = append(a.pasteBuf, '\t')
	}
}

// chatPasteTarget reports whether the focused chat composer should
// receive a bracketed paste. It is the single source of truth for "is
// the chat prompt the paste target", used both to arm accumulation and
// to route the flush.
//
// This gate is the whole reason pasting into the prompt used to fail:
// the panel owns the keyboard while focused, but a paste still resolved
// to the active tab and silently landed in the file BEHIND the panel.
// The keyboard-owning surfaces (modal, find bar, menu) outrank the panel
// exactly as they do for the editor, so the same suppressions apply.
func (a *App) chatPasteTarget() bool {
	if a.modal != nil || a.findOpen || a.menuOpen {
		return false
	}
	if a.comparePasteTarget() {
		return false // an armed compare panel claims the paste
	}
	return a.chat.open && a.chat.focused
}

// termPasteTarget reports whether the focused terminal input should
// receive a bracketed paste — the termPasteClip gate, hoisted so the
// bracketed-paste path can share it. Same story as chatPasteTarget: the
// panel owns the keyboard while focused, so the paste belongs to its
// input line and not to the file behind it.
//
// Before this gate a paste here flowed through as raw key events, which
// meant every Enter inside a multi-line paste RAN the line before it —
// pasting a three-line snippet executed two commands nobody typed.
// Accumulating and flattening instead is what makes that impossible.
func (a *App) termPasteTarget() bool {
	if a.modal != nil || a.findOpen || a.menuOpen {
		return false
	}
	if a.comparePasteTarget() {
		return false // an armed compare panel claims the paste
	}
	if a.chat.open && a.chat.focused {
		return false // chat wins the tiebreak, as in handleKey
	}
	return a.term.open && a.term.focused
}

// flattenPaste folds text into something a single-line field can hold:
// line breaks and tabs each become one space (a CRLF pair counts once, so
// Windows-flavored text doesn't double-space), and the remaining control
// runes — which such a field can't render and no consumer wants — are
// dropped.
//
// The terminal panel is its remaining caller, per LINE: termInsertPaste
// splits a paste and runs the flattened lines in order, because there a
// break means Enter. The chat composer used to flatten a paste WHOLE,
// but it is multi-line now and keeps its breaks (chatcomposer.go's
// composerSanitize carries the control-noise half of this contract).
func flattenPaste(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	prevBreak := false
	for _, r := range text {
		switch {
		case r == '\r' || r == '\n':
			if !prevBreak {
				b.WriteRune(' ')
			}
			prevBreak = true
			continue
		case r == '\t':
			b.WriteRune(' ')
		case r < 0x20 || r == 0x7f:
			// Unrenderable in a single-line field; drop it.
		default:
			b.WriteRune(r)
		}
		prevBreak = false
	}
	return b.String()
}

// editorPasteTarget returns the tab a paste should land in, or nil when
// some other surface (modal, find bar, menu, or a focused terminal, chat
// or git panel) owns the keyboard or the active tab can't accept text
// (none open, or an image preview). It is the single source of truth for
// "is the editor the paste target", used both to arm accumulation and to
// flush it, so the two can never disagree.
func (a *App) editorPasteTarget() *editor.Tab {
	if a.modal != nil || a.findOpen || a.menuOpen {
		return nil
	}
	if a.comparePasteTarget() {
		return nil // an armed compare panel claims the paste
	}
	if a.term.open && a.term.focused {
		return nil
	}
	if a.chat.open && a.chat.focused {
		return nil
	}
	if a.gitPanelHasKeys() {
		return nil
	}
	tab := a.activeTabPtr()
	if tab == nil || tab.IsImage() {
		return nil
	}
	return tab
}
