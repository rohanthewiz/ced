// =============================================================================
// File: internal/app/esctty.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// An Esc that arrives together with something else: a second Esc (N-186), or
// the terminal's own reports (N-195).
//
// TWO ESCS. Esc-Esc opens the ≡ menu, and tmux delivers a quick one as a single
// write of two bytes: it holds the first ESC for its escape-time to see whether
// a sequence follows. ssh does the same when two packets arrive together.
//
//	written apart    ESC · · · ESC      tcell: Esc, Esc
//	written at once  ESC ESC            tcell: nothing (2.13.9 and 2.13.10)
//
// tcell takes the second byte as "Alt, with the key still to come", and it
// starts the timer that ends a lone ESC only for the first byte of a
// sequence, when nothing follows it in the buffer. So both presses are gone,
// and the NEXT key becomes Alt+key, which ced reads as a leader: Esc, Esc, q
// quits the editor instead of showing the menu.
//
// Hence a layer between the terminal and tcell. When a read ends in ESC ESC,
// the pair goes on as CSI 27;3u, the kitty protocol's spelling of Alt+Esc.
// tcell's parser knows it, it can't be the start of anything longer, and
// handleKey already reads Alt+Esc as the double tap.
//
// Two bytes that come a few milliseconds apart, in two reads, are left alone:
// tcell reports one Esc for them. Completing the sequence it has begun would
// race its timer, and losing that race types "[27;3u" into the file.
//
// AN ESC AND A REPORT. ced asks for every movement of the mouse, so while the
// pointer moves, a report is behind an Esc within tcell's 50ms more often than
// not. A report starts with an ESC of its own, and tcell again takes the two for
// "Alt + something". A mouse event has no key to put the Alt on, so the Esc was
// simply gone: a dialog stayed open, a drag in the tree went on to its drop, and
// "Esc s" typed an s.
//
// Here the pair may well come in two reads, and whether tcell's timer has ended
// the Esc by then can't be known. So what goes in between must be right either
// way. It is escMark, an Esc with a modifier that no keyboard here sends:
//
//	the Esc is still pending   ESC │ mark report    tcell: Alt+mark, mouse
//	its timer has ended it     ESC │ mark report    tcell: Esc, mark, mouse
//
// settleEscMark, where key events enter ced, reads Alt+mark as the Esc that was
// pending and drops a mark on its own.
//
// Only what a terminal sends by itself is a report here: the mouse and the
// focus. ESC in front of any other sequence is how some terminals spell Alt with
// an arrow key, and stays what it was.

package app

import (
	"bytes"

	"github.com/gdamore/tcell/v2"
)

var (
	escEsc = []byte("\x1b\x1b")
	altEsc = []byte("\x1b[27;3u")
	// escMark is Esc with kitty's Hyper bit (17 = 1 + 16).
	escMark = []byte("\x1b[27;17u")
	// escReports are the starts of what a terminal sends unasked: a mouse
	// report, focus gained, focus lost.
	escReports = [][]byte{[]byte("\x1b[<"), []byte("\x1b[I"), []byte("\x1b[O")}
)

// escTtyRead is how much is asked of the terminal at once. tcell reads 128 bytes
// at a time, about ten mouse reports, so while the mouse moves its reads end
// anywhere, between an Esc and its report too. A terminal device hands over no
// more than this in one go.
const escTtyRead = 4096

// escTty is a terminal whose reads never end in a bare ESC ESC, and never hold
// an Esc right in front of a report.
type escTty struct {
	tcell.Tty
	// rest is what a read had no room for. Only tcell's input loop reads,
	// one call at a time, so nothing here needs a lock.
	rest []byte
	raw  []byte // escTtyRead bytes, made at the first read
	// pending is set while the last thing the terminal sent is a bare ESC.
	pending bool
}

// Read implements io.Reader.
func (t *escTty) Read(p []byte) (int, error) {
	if len(t.rest) == 0 {
		if t.raw == nil {
			t.raw = make([]byte, escTtyRead)
		}
		n, err := t.Tty.Read(t.raw)
		if n == 0 || err != nil {
			return copy(p, t.raw[:n]), err
		}
		t.rest = t.spell(t.raw[:n])
	}
	n := copy(p, t.rest)
	t.rest = t.rest[n:]
	return n, nil
}

// spell is one read from the terminal as tcell should see it. The header has
// the why of each case.
func (t *escTty) spell(in []byte) []byte {
	out := make([]byte, 0, len(in)+len(escMark))
	from := 0 // in[:from] is in out already
	for i := range in {
		if in[i] != '\x1b' || !isEscReport(in[i:]) {
			continue
		}
		switch before := in[from:i]; {
		case bytes.HasSuffix(before, escEsc): // a double tap, then the report
			out = append(append(out, before[:len(before)-len(escEsc)]...), altEsc...)
		case i == 0 && t.pending, bytes.HasSuffix(before, escEsc[:1]):
			out = append(append(out, before...), escMark...)
		default:
			out = append(out, before...)
		}
		from = i
	}
	tail := in[from:]
	t.pending = tail[len(tail)-1] == '\x1b'
	// A full read may have been cut anywhere, so its end says nothing:
	// ESC ESC [ B is Alt+Down on some terminals.
	if len(in) < escTtyRead && bytes.HasSuffix(tail, escEsc) {
		t.pending = false
		return append(append(out, tail[:len(tail)-len(escEsc)]...), altEsc...)
	}
	return append(out, tail...)
}

// isEscReport reports whether b starts with something the terminal sends unasked.
func isEscReport(b []byte) bool {
	for _, r := range escReports {
		if bytes.HasPrefix(b, r) {
			return true
		}
	}
	return false
}

// settleEscMark gives the key an escMark stands for: with Alt it is the Esc in
// front of it, which tcell had not made a key of yet. On its own it is nil, that
// Esc having arrived already. Any other key is returned as it is.
func settleEscMark(ev *tcell.EventKey) *tcell.EventKey {
	switch {
	case ev.Key() != tcell.KeyEsc || ev.Modifiers()&tcell.ModHyper == 0:
		return ev
	case ev.Modifiers()&tcell.ModAlt != 0:
		return tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone)
	}
	return nil
}

// newTerminal opens the terminal ced runs in. It is tcell.NewScreen with
// escTty in between; without a terminal to open, the error is tcell's own.
func newTerminal() (tcell.Screen, error) {
	tty, err := tcell.NewDevTty()
	if err != nil {
		return tcell.NewScreen()
	}
	return tcell.NewTerminfoScreenFromTty(&escTty{Tty: tty})
}
