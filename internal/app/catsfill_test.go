// =============================================================================
// File: internal/app/catsfill_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"io"
	"net"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/rohanthewiz/ced/internal/cats"
)

// The two requests as they have to look on the wire: ced's own pane, named.
const (
	fillOn  = `{"pane":9,"on":true}`
	fillOff = `{"pane":9,"on":false}`
)

// fills returns the params of every pane.fill the spy has seen, in order.
func (s *ctlSpy) fills() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, c := range s.calls {
		if c.Method == cats.MethodPaneFill {
			out = append(out, string(c.Params))
		}
	}
	return out
}

// waitFills waits for the requests sent so far to be answered, and checks
// what the host was asked.
func waitFills(t *testing.T, a *App, s *ctlSpy, want ...string) {
	t.Helper()
	if a.cats.fillDone != nil {
		select {
		case <-a.cats.fillDone:
		case <-time.After(testWait):
			t.Fatal("a pane.fill was never answered")
		}
	}
	if got := s.fills(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the host was asked %v, want %v", got, want)
	}
}

// TestCatsFill_FollowsFocusMode is the feature: entering asks for the window,
// and both ways out give it back, once.
func TestCatsFill_FollowsFocusMode(t *testing.T) {
	a := focusApp(t)
	s := withCtlSpy(t, a)
	a.menuToggleFocusMode()
	waitFills(t, a, s, fillOn)
	if a.statusMessage() != focusHint {
		t.Errorf("entering said %q, want how to get back", a.statusMessage())
	}
	a.menuToggleFocusMode()
	waitFills(t, a, s, fillOn, fillOff)

	a.menuToggleFocusMode()
	a.menuResetToolLayout()
	waitFills(t, a, s, fillOn, fillOff, fillOn, fillOff)
	a.menuResetToolLayout() // nothing to give back any more
	waitFills(t, a, s, fillOn, fillOff, fillOn, fillOff)
}

// TestCatsFill_KeepsItsOrder pins that a quick there-and-back can't arrive
// the wrong way round and leave the window filled for good.
func TestCatsFill_KeepsItsOrder(t *testing.T) {
	a := focusApp(t)
	s := withCtlSpy(t, a)
	var want []string
	for range 20 {
		a.menuToggleFocusMode()
		a.menuToggleFocusMode()
		want = append(want, fillOn, fillOff)
	}
	waitFills(t, a, s, want...)
}

// TestCatsFill_CloseGivesTheWindowBack pins the exits from inside focus mode:
// the request has been answered by the time the exit goes on, since nothing
// outlives the process to send it later.
func TestCatsFill_CloseGivesTheWindowBack(t *testing.T) {
	defer func(d time.Duration) { catsFillCloseWait = d }(catsFillCloseWait)
	catsFillCloseWait = testWait // a loaded machine is not a wedged host
	exits := map[string]func(*App){
		"quit":  (*App).catsClose,
		"panic": func(a *App) { a.crashRescue("boom") },
	}
	for name, exit := range exits {
		t.Run(name, func(t *testing.T) {
			a := focusApp(t)
			s := withCtlSpy(t, a)
			a.menuToggleFocusMode()
			exit(a)
			if got := s.fills(); !reflect.DeepEqual(got, []string{fillOn, fillOff}) {
				t.Errorf("by the end of the exit the host was asked %v", got)
			}
		})
	}
}

// TestCatsFill_OnlyWhatWasAsked pins the cases with nothing to say: a ced
// that was never in focus mode leaves a window the user filled by hand alone,
// and one that can't name its own pane doesn't ask for whichever has the focus.
func TestCatsFill_OnlyWhatWasAsked(t *testing.T) {
	a := focusApp(t)
	s := withCtlSpy(t, a)
	a.catsClose()
	waitFills(t, a, s)

	a.cats.selfOK = false
	a.menuToggleFocusMode()
	a.menuToggleFocusMode()
	waitFills(t, a, s)

	b := focusApp(t) // no cats at all
	b.menuToggleFocusMode()
	b.menuToggleFocusMode()
	b.catsClose()
	if b.cats.fillDone != nil {
		t.Error("a request went out in a plain terminal")
	}
}

// TestCatsFill_WedgedHost pins that a host which takes the request and never
// answers costs a quit no more than the wait, and focus mode nothing.
func TestCatsFill_WedgedHost(t *testing.T) {
	defer func(d time.Duration) { catsFillCloseWait = d }(catsFillCloseWait)
	catsFillCloseWait = 20 * time.Millisecond

	a := focusApp(t)
	s := withCtlSpy(t, a)
	path := filepath.Join(filepath.Dir(s.path), "w")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(io.Discard, conn) }()
		}
	}()
	a.cats.client = &cats.Client{Socket: path, Timeout: testWait}

	a.menuToggleFocusMode()
	if len(openTools(a)) != 0 || !a.focus.on {
		t.Error("focus mode waited for the host")
	}
	start := time.Now()
	a.catsClose()
	if took := time.Since(start); took > testWait/2 {
		t.Errorf("a wedged host held the exit up for %v", took)
	}
}
