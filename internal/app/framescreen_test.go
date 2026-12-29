// =============================================================================
// File: internal/app/framescreen_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gdamore/tcell/v2"
	_ "github.com/gdamore/tcell/v2/terminfo/base" // xterm-256color, whatever TERM the test runs under
)

// countingTty is a terminal that keeps what is written to it and never sends
// anything, so a test can see what a frame costs on the wire. tcell's own
// SimulationScreen has no wire: it shows which cells are right, not how many
// were sent.
type countingTty struct {
	mu   sync.Mutex
	out  bytes.Buffer
	w, h int
	stop chan struct{}
	once sync.Once
}

func (c *countingTty) Start() error { return nil }
func (c *countingTty) Stop() error  { return nil }

// Drain ends the blocked Read, which is what tcell calls it for.
func (c *countingTty) Drain() error        { c.once.Do(func() { close(c.stop) }); return nil }
func (c *countingTty) NotifyResize(func()) {}
func (c *countingTty) Close() error        { return nil }
func (c *countingTty) Read([]byte) (int, error) {
	<-c.stop
	return 0, os.ErrClosed
}
func (c *countingTty) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(b)
}
func (c *countingTty) WindowSize() (tcell.WindowSize, error) {
	return tcell.WindowSize{Width: c.w, Height: c.h}, nil
}

// take returns what was written since the last call.
func (c *countingTty) take() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.out.String()
	c.out.Reset()
	return s
}

// newCountingScreen starts a real tcell terminal screen, unwrapped, on a
// countingTty.
func newCountingScreen(t testing.TB, w, h int) (tcell.Screen, *countingTty) {
	t.Helper()
	ti, err := tcell.LookupTerminfo("xterm-256color")
	if err != nil {
		t.Fatal(err)
	}
	tty := &countingTty{w: w, h: h, stop: make(chan struct{})}
	scr, err := tcell.NewTerminfoScreenFromTtyTerminfo(tty, ti)
	if err != nil {
		t.Fatal(err)
	}
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scr.Fini)
	return scr, tty
}

// simPair is two simulated terminals, one drawn to directly and one through a
// frameScreen.
func simPair(t *testing.T, w, h int) (direct tcell.SimulationScreen, sim tcell.SimulationScreen, wrapped *frameScreen) {
	t.Helper()
	mk := func() tcell.SimulationScreen {
		s := tcell.NewSimulationScreen("UTF-8")
		if err := s.Init(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Fini)
		s.SetSize(w, h)
		return s
	}
	direct, sim = mk(), mk()
	return direct, sim, newFrameScreen(sim)
}

// sameScreen fails unless both terminals show the same thing. The cell a wide
// character covers is passed over: tcell never draws it, so what the simulated
// terminal has there is whatever was last seen, and no terminal shows it.
func sameScreen(t *testing.T, when string, want, got tcell.SimulationScreen) {
	t.Helper()
	wc, w, h := want.GetContents()
	gc, gw, gh := got.GetContents()
	if w != gw || h != gh {
		t.Fatalf("%s: size %dx%d, want %dx%d", when, gw, gh, w, h)
	}
	covered := 0
	for i := range wc {
		if covered > 0 && i%w != 0 {
			covered--
			continue
		}
		_, _, width := want.Get(i%w, i/w)
		covered = width - 1
		if string(wc[i].Runes) != string(gc[i].Runes) || wc[i].Style != gc[i].Style {
			t.Fatalf("%s: cell (%d,%d) shows %q %v, want %q %v", when, i%w, i/w,
				string(gc[i].Runes), gc[i].Style, string(wc[i].Runes), wc[i].Style)
		}
	}
}

// TestFrameScreen_TypingSendsOnlyTheChange is N-179: a keystroke used to send
// every non-blank cell of the screen again, about 19 KB at 200×60.
func TestFrameScreen_TypingSendsOnlyTheChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	src := "package a\n" + strings.Repeat("// a line of text that fills some of the screen with words\n", 80)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	raw, tty := newCountingScreen(t, 200, 60)
	a.screen = newFrameScreen(raw)
	a.width, a.height = 200, 60
	a.openFile(path)
	frame := func() string { a.draw(); a.screen.Show(); return tty.take() }

	if first := len(frame()); first < 4000 {
		t.Fatalf("the first frame sent %d bytes; the screen looks empty, so the rest proves nothing", first)
	}
	a.handleEvent(tcell.NewEventKey(tcell.KeyRune, 'x', 0))
	frame() // the first edit also marks the tab dirty, in several places
	a.handleEvent(tcell.NewEventKey(tcell.KeyRune, 'y', 0))
	if sent := frame(); len(sent) > 1500 {
		t.Errorf("one typed character sent %d bytes, want a few cells' worth", len(sent))
	} else if !strings.Contains(sent, "y") {
		t.Errorf("the typed character is not in what was sent: %q", sent)
	}
	if sent := frame(); len(sent) > 200 {
		t.Errorf("a frame that changed nothing sent %d bytes: %q", len(sent), sent)
	}
}

// TestFrameScreen_ShowsWhatDirectDrawingShows draws the same random frames,
// wide characters included, both ways. Skipping cells is only right if the
// terminal can't tell.
func TestFrameScreen_ShowsWhatDirectDrawingShows(t *testing.T) {
	rng := rand.New(rand.NewSource(179))
	texts := []string{"a", "b", " ", "日", "本", "👍", "é", "│"}
	styles := []tcell.Style{
		tcell.StyleDefault,
		tcell.StyleDefault.Background(tcell.ColorNavy),
		tcell.StyleDefault.Foreground(tcell.ColorRed).Underline(true),
	}
	direct, sim, wrapped := simPair(t, 24, 6)
	for frame := range 400 {
		if frame%50 == 49 { // a resize now and then, smaller and larger
			w, h := 10+rng.Intn(20), 3+rng.Intn(6)
			for _, s := range []tcell.SimulationScreen{direct, sim} {
				s.SetSize(w, h)
				s.Sync()
			}
		}
		if frame%70 == 69 {
			st := tcell.StyleDefault.Background(tcell.Color(tcell.ColorValid + tcell.Color(rng.Intn(200))))
			direct.SetStyle(st)
			direct.Clear()
			direct.Sync() // drawn directly, StyleDefault cells need a push of their own
			wrapped.SetStyle(st)
		}
		direct.Clear()
		wrapped.Clear()
		w, h := direct.Size()
		for range rng.Intn(60) {
			x, y := rng.Intn(w), rng.Intn(h)
			s, st := texts[rng.Intn(len(texts))], styles[rng.Intn(len(styles))]
			_, n := direct.Put(x, y, s, st)
			wrapped.Put(x, y, s, st)
			if n > 1 { // whoever draws a wide character blanks the cell it covers
				direct.Put(x+1, y, " ", st)
				wrapped.Put(x+1, y, " ", st)
			}
		}
		direct.Show()
		wrapped.Show()
		sameScreen(t, fmt.Sprintf("frame %d", frame), direct, sim)
	}
}

// TestFrameScreen_EveryDrawingMethod checks that each way tcell.Screen has of
// drawing goes to the back buffer: nothing may reach the terminal's buffer
// before Show, and Show must bring all of it.
func TestFrameScreen_EveryDrawingMethod(t *testing.T) {
	st := tcell.StyleDefault.Bold(true)
	ops := map[string]func(tcell.Screen){
		"Put":          func(s tcell.Screen) { s.Put(1, 1, "日x", st) },
		"PutStr":       func(s tcell.Screen) { s.PutStr(1, 1, "日本 long enough to run off the edge") },
		"PutStrStyled": func(s tcell.Screen) { s.PutStrStyled(1, 1, "héllo", st) },
		"SetCell":      func(s tcell.Screen) { s.SetCell(1, 1, st, 'e', '\u0301'); s.SetCell(3, 1, st) },
		"SetContent":   func(s tcell.Screen) { s.SetContent(1, 1, 'e', []rune{'\u0301'}, st) },
		"Fill":         func(s tcell.Screen) { s.Fill('.', st) },
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			direct, sim, wrapped := simPair(t, 12, 3)
			direct.Clear()
			wrapped.Clear()
			op(direct)
			op(wrapped)
			if got, _, _ := sim.Get(1, 1); got != " " && got != "" {
				t.Errorf("%q reached the terminal's buffer before Show", got)
			}
			wantText, wantStyle, wantW := direct.Get(1, 1)
			if text, style, w := wrapped.Get(1, 1); text != wantText || style != wantStyle || w != wantW {
				t.Errorf("Get = %q %v %d, want %q %v %d", text, style, w, wantText, wantStyle, wantW)
			}
			wr, wc, _, _ := direct.GetContent(1, 1)
			if r, c, _, _ := wrapped.GetContent(1, 1); r != wr || string(c) != string(wc) {
				t.Errorf("GetContent = %q %q, want %q %q", r, string(c), wr, string(wc))
			}
			direct.Show()
			wrapped.Show()
			sameScreen(t, name, direct, sim)
		})
	}
}

// TestFrameScreen_RepaintsOnFocusAndStyle: the two times an unchanged cell
// still has to be sent. Focus coming back clears away what another program
// wrote over the screen; a new default style changes how StyleDefault looks.
func TestFrameScreen_RepaintsOnFocusAndStyle(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	raw, tty := newCountingScreen(t, 120, 40)
	scr := newFrameScreen(raw)
	a.screen = scr
	frame := func() string {
		scr.Clear()
		scr.PutStr(0, 0, "still here")
		scr.Show()
		return tty.take()
	}
	frame()
	if sent := frame(); strings.Contains(sent, "still here") {
		t.Fatalf("an unchanged frame sent its text again: %q", sent)
	}

	a.handleEvent(tcell.NewEventFocus(false))
	if sent := frame(); strings.Contains(sent, "still here") {
		t.Error("losing focus repainted the screen; only gaining it should")
	}
	a.handleEvent(tcell.NewEventFocus(true))
	if sent := frame(); !strings.Contains(sent, "still here") {
		t.Error("focus came back and the screen was not repainted")
	} else if strings.Contains(sent, "\x1b[2J") || strings.Contains(sent, "\x1b[H\x1b[J") {
		t.Error("the repaint blanked the screen first, which flashes")
	}

	scr.SetStyle(tcell.StyleDefault.Background(tcell.ColorNavy))
	if sent := frame(); !strings.Contains(sent, "still here") {
		t.Error("a new default style did not repaint the cells drawn in it")
	}
	if sent := frame(); strings.Contains(sent, "still here") {
		t.Error("the repaint was not a one-off")
	}
}

// BenchmarkFrame is a frame as the loop pays for it, draw and Show, on a
// terminal: straight to tcell as it was before N-179, and through the back
// buffer. sent-B/op is what goes down the wire.
func BenchmarkFrame(b *testing.B) {
	for _, mode := range []string{"direct", "backbuffer"} {
		b.Run(mode, func(b *testing.B) {
			a := benchApp(b)
			raw, tty := newCountingScreen(b, 200, 60)
			a.screen = raw
			if mode == "backbuffer" {
				a.screen = newFrameScreen(raw)
			}
			a.draw()
			a.screen.Show()
			tty.take()
			sent := 0
			for b.Loop() {
				a.draw()
				a.screen.Show()
				sent += len(tty.take())
			}
			b.ReportMetric(float64(sent)/float64(b.N), "sent-B/op")
		})
	}
}
