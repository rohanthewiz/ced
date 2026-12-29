// =============================================================================
// File: internal/app/esctty_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"io"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// scriptTty hands out one write per Read, as a terminal does.
type scriptTty struct {
	tcell.Tty
	writes []string
}

// Read implements io.Reader.
func (s *scriptTty) Read(p []byte) (int, error) {
	if len(s.writes) == 0 {
		return 0, io.EOF
	}
	n := copy(p, s.writes[0])
	s.writes = s.writes[1:]
	return n, nil
}

// readAll reads a tty to its end through a buffer of size bytes.
func readAll(t *testing.T, tty io.Reader, size int) string {
	t.Helper()
	var out []byte
	for {
		p := make([]byte, size)
		n, err := tty.Read(p)
		out = append(out, p[:n]...)
		if err != nil {
			if err != io.EOF {
				t.Fatal(err)
			}
			return string(out)
		}
	}
}

// TestEscTty_Read pins which reads are rewritten: those that end in a double
// Esc, and no others.
func TestEscTty_Read(t *testing.T) {
	for name, tc := range map[string]struct {
		writes []string
		size   int
		want   string
	}{
		"double":            {[]string{"\x1b\x1b"}, 128, "\x1b[27;3u"},
		"after typing":      {[]string{"ab\x1b\x1b"}, 128, "ab\x1b[27;3u"},
		"key held down":     {[]string{"\x1b\x1b\x1b"}, 128, "\x1b\x1b[27;3u"},
		"small buffer":      {[]string{"\x1b\x1b", "x"}, 3, "\x1b[27;3ux"},
		"single":            {[]string{"\x1b", "\x1b"}, 128, "\x1b\x1b"},
		"alt+down, rxvt":    {[]string{"\x1b\x1b[B"}, 128, "\x1b\x1b[B"},
		"cut by the buffer": {[]string{"a\x1b\x1b", "[B"}, 3, "a\x1b\x1b[B"},
	} {
		if got := readAll(t, &escTty{Tty: &scriptTty{writes: tc.writes}}, tc.size); got != tc.want {
			t.Errorf("%s: read %q, want %q", name, got, tc.want)
		}
	}
}

// TestEscTty_TcellSeesTheDoubleTap runs the bytes through tcell's own parser:
// a double Esc in one write is one Alt+Esc, and the key after it is itself
// and not Alt+key.
func TestEscTty_TcellSeesTheDoubleTap(t *testing.T) {
	events := make(chan tcell.Event, 8)
	in := tcell.NewInputProcessor(events)
	in.ScanUTF8([]byte(readAll(t, &escTty{Tty: &scriptTty{writes: []string{"\x1b\x1b", "q"}}}, 128)))

	for _, want := range []struct {
		key tcell.Key
		mod tcell.ModMask
	}{{tcell.KeyEsc, tcell.ModAlt}, {tcell.KeyRune, tcell.ModNone}} {
		select {
		case ev := <-events:
			k, ok := ev.(*tcell.EventKey)
			if !ok || k.Key() != want.key || k.Modifiers() != want.mod {
				t.Fatalf("got %#v, want key %v with modifiers %v", ev, want.key, want.mod)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no event, want key %v", want.key)
		}
	}
}
