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
//
// ANSWERS ABOUT PICTURES (N-183) come the same way as the keys, and tcell has no
// event for them: it reads past them. They are taken out here for whoever asked
// (onReply), before the above, so that an Esc typed just before one isn't lost
// to it either. While one is being sent there is a second kind, many times a
// second: that a piece of it has arrived (onAnswer, pictureflow.go).

package app

import (
	"bytes"
	"strings"
	"sync/atomic"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/kittyimg"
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
	// reply gets the answers about pictures; nil until somebody asks. It is
	// set on the main loop and read in tcell's input loop.
	reply atomic.Pointer[func(kittyimg.Reply)]
	cut   []byte // the start of an answer whose end is still to come
	// answer is told of every flowAnswer. begun is how much of one the last
	// read ended with.
	answer atomic.Pointer[func()]
	begun  int
}

// maxReply is the most of an answer that is waited for. They are a line long.
const maxReply = 512

// Read implements io.Reader.
func (t *escTty) Read(p []byte) (int, error) {
	for len(t.rest) == 0 { // a read may hold an answer and nothing else
		if t.raw == nil {
			t.raw = make([]byte, escTtyRead)
		}
		n, err := t.Tty.Read(t.raw)
		if n == 0 || err != nil {
			return copy(p, t.raw[:n]), err
		}
		if in := t.takeReplies(t.takeAnswers(t.raw[:n])); len(in) > 0 {
			t.rest = t.spell(in, n == escTtyRead)
		}
	}
	n := copy(p, t.rest)
	t.rest = t.rest[n:]
	return n, nil
}

// onReply hands every answer about a picture to fn from now on. fn is called in
// tcell's input loop.
func (t *escTty) onReply(fn func(kittyimg.Reply)) {
	t.reply.Store(&fn)
}

// onAnswer has fn called for every flowAnswer from now on, in tcell's input
// loop.
func (t *escTty) onAnswer(fn func()) {
	t.answer.Store(&fn)
}

// takeAnswers takes every whole flowAnswer out of a read. One that is cut in
// two is counted and left in: tcell has its first half, and reads past the rest.
// Holding the half back instead would hold back an Esc, which looks the same.
func (t *escTty) takeAnswers(in []byte) []byte {
	fn := t.answer.Load()
	if fn == nil {
		return in
	}
	var out []byte
	if t.begun > 0 {
		rest := flowAnswer[t.begun:]
		if len(in) < len(rest) && strings.HasPrefix(rest, string(in)) {
			t.begun += len(in)
			return in
		}
		t.begun = 0
		if bytes.HasPrefix(in, []byte(rest)) {
			(*fn)()
			out, in = append(out, rest...), in[len(rest):]
		}
	}
	for {
		before, after, ok := bytes.Cut(in, []byte(flowAnswer))
		out = append(out, before...)
		if !ok {
			break
		}
		(*fn)()
		in = after
	}
	for n := len(flowAnswer) - 1; n > 0 && t.begun == 0; n-- {
		if bytes.HasSuffix(in, []byte(flowAnswer[:n])) {
			t.begun = n
		}
	}
	return out
}

// takeReplies is what a read leaves for tcell once the answers in it are out.
//
// One that is cut in two is held until its end comes. An answer is printable
// text to its end, so the first byte that isn't shows that the end was lost, and
// what was held is dropped: tcell would go on looking for that end, and take
// everything typed for part of the answer.
//
// Cut after its very first byte, that ESC is with tcell already. Then the rest
// goes there too, for its parser to read past, and is only listened in on.
func (t *escTty) takeReplies(in []byte) []byte {
	fn := t.reply.Load()
	if fn == nil {
		return in
	}
	take := func(s []byte) {
		if r, ok := kittyimg.ParseReply(string(s)); ok {
			(*fn)(r)
		}
	}
	if rest, ok := bytes.CutPrefix(in, []byte(kittyimg.ReplyStart[1:])); ok && t.pending && len(t.cut) == 0 {
		if s, _, ok := bytes.Cut(rest, []byte(kittyimg.ReplyEnd)); ok {
			take(s)
		}
		return in
	}
	in = append(t.cut, in...)
	t.cut = nil
	var out []byte
	for {
		before, from, ok := bytes.Cut(in, []byte(kittyimg.ReplyStart))
		out = append(out, before...)
		if !ok {
			// Or the start itself is cut. Two bytes of it are held as well:
			// tcell reads them as the start of something long, not as a key.
			if half := kittyimg.ReplyStart[:2]; bytes.HasSuffix(out, []byte(half)) {
				t.cut = []byte(half)
				out = out[:len(out)-len(half)]
			}
			return out
		}
		n := 0
		for n < len(from) && from[n] >= ' ' && from[n] < 0x7f {
			n++
		}
		tail := from[n:]
		switch {
		case bytes.HasPrefix(tail, []byte(kittyimg.ReplyEnd)):
			take(from[:n])
			tail = tail[len(kittyimg.ReplyEnd):]
		case n <= maxReply && bytes.HasPrefix([]byte(kittyimg.ReplyEnd), tail): // none of the end yet, or half
			t.cut = bytes.Clone(in[len(before):])
			return out
		}
		in = tail
	}
}

// spell is one read from the terminal as tcell should see it; full says it was
// as much as is asked for at once. The header has the why of each case.
func (t *escTty) spell(in []byte, full bool) []byte {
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
	if !full && bytes.HasSuffix(tail, escEsc) {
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
