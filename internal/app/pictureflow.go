// =============================================================================
// File: internal/app/pictureflow.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// pictureflow.go keeps typing quick while a picture is on its way to the terminal
// (N-209).
//
// A write to the terminal returns long before the terminal has it. Over ssh two
// megabytes fit in between, in sshd and in the sockets, which is a whole photo. A
// key's echo then waits behind all of it: 15 seconds, on a line of 1 Mbit/s.
//
// So the picture is sent only as fast as it ARRIVES. Behind each piece goes a
// question every terminal has answered since the VT100, "are you all right?"
// (CSI 5n), and the answer, "yes" (CSI 0n), says that all before it is there:
//
//	piece ? piece ? piece ? · · · · · · · · wait · · · · piece ?
//	                    └── under way: at most window ──┘
//	      "yes" ···················▶ a piece has arrived, there is room for one
//
// How much may be under way follows from how long an answer takes:
//
//	window = what was under way ÷ how long it took × (quickest answer + pictureLag)
//	         └─────── the line's speed ──────────┘
//
// Once an answer takes pictureLag longer than the quickest, the window stays, and
// the line is full with that much waiting on it: what a key has to wait for, and
// no more. While answers come about as quickly as ever nothing is waiting, and
// each lets one piece more go out than has arrived, so the window doubles in the
// time of one answer. The formula alone would take a dozen of those on a long
// line. It needs no knowledge of the line, and with a terminal on this machine
// the window soon holds everything.
//
// TMUX answers for itself and at once, so it is not asked (pictureOut.wrap): a
// question passed on through it would come back to it, and it would take the answer
// for keys. A picture through tmux goes out as before.

package app

import (
	"sync"
	"sync/atomic"
	"time"
)

const (
	// flowQuestion is the question and flowAnswer what comes back (escTty).
	flowQuestion = "\x1b[5n"
	flowAnswer   = "\x1b[0n"

	// pictureLag is how long the pieces under way may keep the line busy beyond
	// the time it takes anyway. Less leaves gaps on it, more is felt in typing.
	pictureLag = 100 * time.Millisecond

	// pictureWindowMin is the least that may be under way, two pieces: with one,
	// the line would stand idle until its answer is back. Uploads start with it.
	pictureWindowMin = 8 << 10
	// pictureWindowMax is more than any picture.
	pictureWindowMax = 16 << 20

	// pictureDeafAfter is how long an answer may take. A terminal that needs
	// longer doesn't answer, and gets its pictures without being asked.
	pictureDeafAfter = 10 * time.Second
)

// pictureQuestion is one that is not answered yet: when it was asked, how many
// bytes went out since the one before it, and how many were under way in all.
type pictureQuestion struct {
	at             time.Time
	bytes, flowing int
}

// pictureFlow is how much of a picture is under way. The uploading goroutine asks
// and waits, tcell's input loop brings the answers. The zero value is ready.
type pictureFlow struct {
	mu      sync.Mutex
	asked   []pictureQuestion // oldest first, the order the answers come in
	flowing int
	window  int
	base    time.Duration // the quickest answer so far
	deaf    bool

	once sync.Once
	news chan struct{} // holds one when something has changed
}

// changed is the channel that says so.
func (f *pictureFlow) changed() chan struct{} {
	f.once.Do(func() { f.news = make(chan struct{}, 1) })
	return f.news
}

// poke wakes whoever waits.
func (f *pictureFlow) poke() {
	select {
	case f.changed() <- struct{}{}:
	default:
	}
}

// begin starts a picture. The line may be another than it was at the last one, so
// how quick it is is found out anew.
func (f *pictureFlow) begin() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.base = 0
}

// ask takes note of a piece of n bytes that goes out with a question behind it,
// and reports whether there is to be one. Call it before writing: the answer can
// be quicker than the write's return.
func (f *pictureFlow) ask(n int, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deaf {
		return false
	}
	f.flowing += n
	f.asked = append(f.asked, pictureQuestion{at: now, bytes: n, flowing: f.flowing})
	return true
}

// answered takes an answer, which is always to the oldest question.
func (f *pictureFlow) answered(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.asked) == 0 {
		return
	}
	q := f.asked[0]
	f.asked = f.asked[1:]
	f.flowing -= q.bytes
	took := max(now.Sub(q.at), time.Microsecond)
	if f.base == 0 || took < f.base {
		f.base = took
	}
	speed := float64(q.flowing) / float64(took)
	window := speed * float64(f.base+pictureLag)
	if took < f.base+pictureLag/2 {
		window = max(window, float64(max(f.window, pictureWindowMin)+q.bytes))
	}
	f.window = int(min(window, pictureWindowMax))
	f.poke()
}

// room waits until another piece may go out. It reports false when the line was
// closed meanwhile.
func (f *pictureFlow) room(closed *atomic.Bool) bool {
	return f.wait(closed, time.Now().Add(pictureDeafAfter), func() bool {
		return f.flowing < max(f.window, pictureWindowMin)
	})
}

// quiet waits until no question is open, or until end. An answer that comes when
// ced is gone would be typed into the shell.
func (f *pictureFlow) quiet(end time.Time) {
	f.wait(nil, end, func() bool { return len(f.asked) == 0 })
}

// wait returns once ok holds, nobody answers any more, or closed is set, and
// reports whether it is one of the first two. At end it gives the terminal up.
func (f *pictureFlow) wait(closed *atomic.Bool, end time.Time, ok func() bool) bool {
	for {
		f.mu.Lock()
		if time.Now().After(end) {
			f.deaf = true
		}
		done := f.deaf || ok()
		f.mu.Unlock()
		if closed != nil && closed.Load() {
			return false
		}
		if done {
			return true
		}
		timer := time.NewTimer(time.Until(end) + time.Millisecond)
		select {
		case <-f.changed():
		case <-timer.C:
		}
		timer.Stop()
	}
}
