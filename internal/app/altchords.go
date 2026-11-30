// =============================================================================
// File: internal/app/altchords.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-06
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// altchords.go is the one shape for the Alt+<letter> chords that live
// INSIDE a keyboard-owning surface: a prompt's extras and its × clear,
// the find bar's Aa / |W| / .* / All, the cherry-pick dialog's buttons,
// the change view's Revert / Prev / Next / Side by side, and a picker
// heading's ⧉ copy.
//
// Those surfaces own the keyboard, so the ≡ menu (the keyboard twin of
// every other button) can't be reached from inside them, and each button
// owes an in-surface chord (the keyboard-owning-surface rule). Alt is
// safe there because the surface consumes the key before handleKey's
// Alt+rune leader branch can read it as a tmux-folded "Esc <rune>".
//
// Each surface used to answer its chords from a switch of its own, which
// left nothing to enumerate: the README could list the chords, but
// nothing could check the list (N-110). Now each surface's altChords
// method returns its table and its handleKey dispatches THROUGH that
// table, so the list a test reads is, by construction, the list a
// keystroke reaches:
//
//	Alt+<r> ──► surface.handleKey ──► fireAltChord(surface.altChords(a), r)
//	                                                  │ same table
//	README pin ──► surface.altChords(a) ──────────────┘
//
// The pin (TestREADME_AltChordTableListsEveryChord) opens every surface
// in a fixture and compares its table with README.md's
// "#### Alt chords inside dialogs", both ways. A NEW surface with Alt
// chords gets an altChords method here-shaped and a fixture entry there.
//
// The table carries no description. A button's own label is often its
// STATE ("[trailer: on]"), not what the chord does, and a second string
// per chord would be one more thing to keep in step for no runtime use;
// the README's "Does" column is the description, and the pin only asks
// that it says something.
//
// The tables are built on every Alt keystroke. They are a handful of
// closures on a surface that is already handling a key, so the cost is
// nothing next to the frame the key will draw, and building them fresh
// means a table can never go stale against state it closes over
// (prompt extras captured at open, a picker pane switched since).
//
// Alt+Enter is the one Alt chord that is NOT a rune, so it has no place
// in a table: the find bar answers it in its own Enter case ("close the
// bar and stay on the hit", stayFind) and the chat composer reads it as
// a line break. Both must see ONE spelling of it whatever the terminal
// sent, which foldAltEnter below provides. Every other keyboard-owning
// surface drops the legacy spelling unread (isLegacyAltEnter, N-152).

package app

import "github.com/gdamore/tcell/v2"

// altChord is one in-surface chord: Alt+key runs run. run may be nil
// (the chord is then answered and does nothing), which keeps a key
// reserved without inventing a no-op closure.
type altChord struct {
	key rune
	run func(*App)
}

// altChordRune reports the rune of an Alt+<rune> keystroke; ok is false
// for anything else (a plain rune, an Alt+arrow, a bare Esc). Every
// surface asks this one question before consulting its table, so "is
// this an Alt chord?" can't drift between them.
func altChordRune(ev *tcell.EventKey) (rune, bool) {
	if ev.Key() != tcell.KeyRune || ev.Modifiers()&tcell.ModAlt == 0 {
		return 0, false
	}
	return ev.Rune(), true
}

// fireAltChord runs the chord bound to r and reports whether there was
// one. The FIRST match wins, so a table's order is its precedence: the
// prompt lists its extras before its clear chord, so a prompt that ever
// binds x to an extra keeps it.
func fireAltChord(a *App, chords []altChord, r rune) bool {
	for _, c := range chords {
		if c.key != r {
			continue
		}
		if c.run != nil {
			c.run(a)
		}
		return true
	}
	return false
}

// isLegacyAltEnter reports whether ev is the legacy spelling of
// Alt+Enter: the RUNE 'm' carrying ModAlt|ModCtrl that tcell makes of
// ESC CR ('j' for the rare emulator that sends ESC LF).
//
// Alt+Enter never reaches tcell as itself on a legacy terminal (tmux
// included): the emulator writes ESC CR, and tcell's fold for
// ESC + control-char reports it as that rune. Left alone, the spelling
// reads as Alt+m everywhere: a bound leader rune in handleKey (it fired
// multicaret on the buffer behind the surface the user was typing into)
// and a printable 'm' in any textField (it typed an "m" into the find
// bar's query, and into a Go to line prompt).
//
// The one predicate behind both answers to it, so "which bytes are
// Alt+Enter" can't drift between them: foldAltEnter rewrites it for the
// surfaces where Alt+Enter has a meaning that loses nothing, and
// handleKey DROPS it for the keyboard-owning surfaces where it would
// have to guess (the modals, the pinned Find-all list's boxes, the git
// log's filter — see the drop there).
func isLegacyAltEnter(ev *tcell.EventKey) bool {
	return ev.Key() == tcell.KeyRune &&
		ev.Modifiers()&tcell.ModAlt != 0 && ev.Modifiers()&tcell.ModCtrl != 0 &&
		(ev.Rune() == 'm' || ev.Rune() == 'j')
}

// foldAltEnter rewrites the legacy spelling of Alt+Enter
// (isLegacyAltEnter) into the one a CSI-u terminal delivers
// (KeyEnter + ModAlt) and returns every other event unchanged.
//
// Two callers, on purpose not one hoisted to the top of handleKey:
// handleKey folds it just before its leader branches, and the find bar
// folds it for itself because it is dispatched ahead of that point.
//
// The other surfaces dispatched ahead of the fold DROP the legacy
// spelling instead (N-152), because inside tmux a quick "Esc, Enter"
// arrives as this very ESC CR — tmux holds a lone ESC for its
// escape-time and forwards "Esc, Enter" as M-Enter. So on a legacy
// terminal the bytes mean one of two things that point OPPOSITE ways:
//
//	deliberate Alt+Enter  → what a CSI-u terminal does with it: Enter,
//	                        i.e. SUBMIT the dialog's default
//	fast "Esc, Enter"     → CANCEL the dialog (then a newline)
//
// Folding to Enter guesses submit: the ✕ quit confirm opens on YES, so
// "Esc, Enter" would have quit the editor. Reading it as Esc guesses
// cancel: a deliberate Alt+Enter would throw away a half-typed commit
// message, and send the live find prompt BACK where a user trained by
// the find bar's Alt+Enter ("stay") meant the opposite. Doing nothing
// loses nothing, and the next key settles it. The find bar keeps the
// fold because its answer to the accident is only "close and stay",
// which also loses nothing.
func foldAltEnter(ev *tcell.EventKey) *tcell.EventKey {
	if isLegacyAltEnter(ev) {
		return tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModAlt)
	}
	return ev
}
