// =============================================================================
// File: internal/app/pictureflow_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rohanthewiz/ced/internal/kittyimg"
)

// TestPictureFlow_KeepsALineFullAndNoMore sends a photo's worth down made-up lines,
// in made-up time, and holds it to both halves of the bargain: what a key pressed
// at any moment would have waited for, and how much longer the photo took than
// the line needs.
func TestPictureFlow_KeepsALineFullAndNoMore(t *testing.T) {
	const piece, pieces = 4 << 10, 450
	for name, line := range map[string]struct {
		perSecond int
		trip      time.Duration // there and back
		slower    float64       // than without waiting, at most
	}{
		"1 Mbit/s, 200 ms":  {125_000, 200 * time.Millisecond, 1.2},
		"1 Mbit/s, 20 ms":   {125_000, 20 * time.Millisecond, 1.2},
		"10 Mbit/s, 60 ms":  {1_250_000, 60 * time.Millisecond, 1.5},
		"5 Mbit/s, 300 ms":  {625_000, 300 * time.Millisecond, 2},
		"this machine, 0.1": {500_000_000, 100 * time.Microsecond, 1.5},
	} {
		var f pictureFlow
		start := time.Unix(1000, 0)
		now, free := start, start // free is when the line has nothing left to send
		takes := time.Duration(float64(piece) / float64(line.perSecond) * float64(time.Second))
		var answers []time.Time
		worst := time.Duration(0)
		for range pieces {
			for f.flowing >= max(f.window, pictureWindowMin) {
				now = later(now, answers[0])
				answers = answers[1:]
				f.answered(now)
			}
			for len(answers) > 0 && !answers[0].After(now) {
				f.answered(answers[0])
				answers = answers[1:]
			}
			f.ask(piece, now)
			free = later(free, now).Add(takes)
			answers = append(answers, free.Add(line.trip))
			worst = max(worst, free.Sub(now))
		}
		// Opening the window may overshoot by as much as is under way.
		if most := 2*pictureLag + line.trip + 2*takes; worst > most {
			t.Errorf("%s: a key waits %v, want %v at most", name, worst, most)
		}
		took, need := free.Add(line.trip).Sub(start), pieces*takes+line.trip
		if float64(took) > line.slower*float64(need) {
			t.Errorf("%s: took %v, the line needs %v", name, took, need)
		}
	}
}

// later is the later of two times.
func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// TestPictureFlow_ATerminalThatDoesNotAnswer gets its pictures all the same, and is
// asked no more. An answer nobody waits for changes nothing.
func TestPictureFlow_ATerminalThatDoesNotAnswer(t *testing.T) {
	var f pictureFlow
	f.answered(time.Now())
	if f.window != 0 || f.flowing != 0 {
		t.Errorf("an answer to nothing made the window %d, under way %d", f.window, f.flowing)
	}
	f.ask(pictureWindowMin, time.Now())
	full := func() bool { return f.flowing < pictureWindowMin }
	if !f.wait(nil, time.Now().Add(20*time.Millisecond), full) || !f.deaf {
		t.Error("the wait should end by giving the terminal up")
	}
	if f.ask(1, time.Now()) {
		t.Error("asked again")
	}
	if !f.room(nil) {
		t.Error("the rest has to go out")
	}
}

// TestPictureFlow_ClosingEndsTheWait: ced's exit doesn't wait for a window to open.
func TestPictureFlow_ClosingEndsTheWait(t *testing.T) {
	var f pictureFlow
	var closed atomic.Bool
	f.ask(pictureWindowMin, time.Now())
	done := make(chan bool)
	go func() { done <- f.room(&closed) }()
	closed.Store(true)
	f.poke()
	select {
	case ok := <-done:
		if ok {
			t.Error("room for more, though the line is closed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting")
	}
}

// slowWriter is a terminal at the end of a line: it answers only when it is told to.
type slowWriter struct {
	mu   sync.Mutex
	got  strings.Builder
	owed int
}

// Write implements io.Writer.
func (w *slowWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.owed += strings.Count(string(b), flowQuestion)
	return w.got.Write(b)
}

// state is how much has come, and how many questions are open.
func (w *slowWriter) state() (size, owed int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.got.Len(), w.owed
}

// TestPictureOut_WaitsForWhatIsUnderWay: an upload stops after its first pieces
// until they are answered for, then finishes; and the exit waits for the answers
// to the last ones.
func TestPictureOut_WaitsForWhatIsUnderWay(t *testing.T) {
	w := &slowWriter{}
	o := &pictureOut{w: w}
	data := make([]byte, 64<<10)
	done := make(chan error, 1)
	go func() { done <- o.upload(kittyimg.NewID(1, 0), 10, 5, data, false) }()
	waitFor(t, func() bool { _, owed := w.state(); return owed == 2 })
	time.Sleep(20 * time.Millisecond)
	if size, owed := w.state(); owed != 2 || size > 3*(4<<10) {
		t.Fatalf("%d bytes and %d questions went out unanswered", size, owed)
	}
	answer := func() {
		w.mu.Lock()
		n := w.owed
		w.owed = 0
		w.mu.Unlock()
		for range n {
			o.flow.answered(time.Now())
		}
	}
	for uploaded := false; !uploaded; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			uploaded = true
		case <-time.After(time.Millisecond):
			answer()
		}
	}
	answer()
	o.flow.ask(1, time.Now()) // one is still open
	shut := make(chan struct{})
	go func() { o.close(); close(shut) }()
	select {
	case <-shut:
		t.Error("gone before the last answer")
	case <-time.After(30 * time.Millisecond):
	}
	o.flow.answered(time.Now())
	select {
	case <-shut:
	case <-time.After(pictureCloseWait / 2):
		t.Error("the last answer is in, and it still waits")
	}
}

// TestPictureOut_AsksNothingThroughTmux: tmux would answer for itself, and take the
// terminal's answer for keys.
func TestPictureOut_AsksNothingThroughTmux(t *testing.T) {
	w := &slowWriter{}
	o := &pictureOut{w: w, wrap: true}
	if err := o.upload(kittyimg.NewID(1, 0), 10, 5, make([]byte, 64<<10), true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(w.got.String(), "[5n") {
		t.Error("a question went to tmux")
	}
}

var _ io.Writer = (*slowWriter)(nil)

// waitFor polls until ok holds.
func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited in vain")
		}
	}
}
