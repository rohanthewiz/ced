// =============================================================================
// File: internal/app/esctty.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// A double Esc that arrives in one write (N-186).
//
// Esc-Esc opens the ≡ menu, and tmux delivers a quick one as a single write
// of two bytes: it holds the first ESC for its escape-time to see whether a
// sequence follows. ssh does the same when two packets arrive together.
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

package app

import (
	"bytes"

	"github.com/gdamore/tcell/v2"
)

var (
	escEsc = []byte("\x1b\x1b")
	altEsc = []byte("\x1b[27;3u")
)

// escTty is a terminal whose reads never end in a bare ESC ESC.
type escTty struct {
	tcell.Tty
	// rest is what a rewritten read had no room for. Only tcell's input
	// loop reads, one call at a time, so it needs no lock.
	rest []byte
}

// Read implements io.Reader.
func (t *escTty) Read(p []byte) (int, error) {
	if len(t.rest) > 0 {
		n := copy(p, t.rest)
		t.rest = t.rest[n:]
		return n, nil
	}
	n, err := t.Tty.Read(p)
	// A full buffer may have been cut anywhere, so its end says nothing:
	// ESC ESC [ B is Alt+Down on some terminals.
	if err != nil || n == len(p) || !bytes.HasSuffix(p[:n], escEsc) {
		return n, err
	}
	keep := n - len(escEsc)
	put := copy(p[keep:], altEsc)
	t.rest = altEsc[put:]
	return keep + put, nil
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
