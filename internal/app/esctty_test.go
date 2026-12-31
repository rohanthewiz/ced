// =============================================================================
// File: internal/app/esctty_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/kittyimg"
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
// Esc, those with an Esc in front of a report, and no others.
func TestEscTty_Read(t *testing.T) {
	const mark = "\x1b[27;17u"
	full := strings.Repeat("a", escTtyRead-2)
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
		"cut by the buffer": {[]string{full + "\x1b\x1b", "[B"}, 128, full + "\x1b\x1b[B"},

		"esc, mouse":             {[]string{"\x1b\x1b[<35;6;4M"}, 128, "\x1b" + mark + "\x1b[<35;6;4M"},
		"esc, mouse, two reads":  {[]string{"\x1b", "\x1b[<35;6;4M"}, 128, "\x1b" + mark + "\x1b[<35;6;4M"},
		"esc, focus out":         {[]string{"\x1b\x1b[O"}, 128, "\x1b" + mark + "\x1b[O"},
		"esc, focus in":          {[]string{"\x1b", "\x1b[I"}, 128, "\x1b" + mark + "\x1b[I"},
		"double, mouse":          {[]string{"\x1b\x1b\x1b[<35;6;4M"}, 128, "\x1b[27;3u\x1b[<35;6;4M"},
		"double, then the mouse": {[]string{"\x1b\x1b", "\x1b[<35;6;4M"}, 128, "\x1b[27;3u\x1b[<35;6;4M"},
		"mouse, esc, mouse": {[]string{"\x1b[<35;5;4M\x1b\x1b[<35;6;4M"}, 128,
			"\x1b[<35;5;4M\x1b" + mark + "\x1b[<35;6;4M"},
		"mouse alone":            {[]string{"\x1b[<35;5;4M", "\x1b[<35;6;4M"}, 128, "\x1b[<35;5;4M\x1b[<35;6;4M"},
		"a report cut after esc": {[]string{"\x1b", "[<35;6;4M"}, 128, "\x1b[<35;6;4M"},
		"esc, down, two reads":   {[]string{"\x1b", "\x1b[B"}, 128, "\x1b\x1b[B"},
	} {
		if got := readAll(t, &escTty{Tty: &scriptTty{writes: tc.writes}}, tc.size); got != tc.want {
			t.Errorf("%s: read %q, want %q", name, got, tc.want)
		}
	}
}

// TestEscTty_Replies: an answer about a picture goes to whoever asked and not to
// tcell, however it is cut up, and never takes anything typed with it.
func TestEscTty_Replies(t *testing.T) {
	const ok, bad = "\x1b_Gi=31;OK\x1b\\", "\x1b_Gi=7,p=1;ENOENT:gone\x1b\\"
	const mark = "\x1b[27;17u"
	for name, tc := range map[string]struct {
		writes []string
		want   string // for tcell
		ids    string
	}{
		"alone":                  {[]string{ok, "q"}, "q", "31 "},
		"between keys":           {[]string{"a" + ok + "b"}, "ab", "31 "},
		"two":                    {[]string{ok + bad}, "", "31 7!"},
		"cut":                    {[]string{ok[:6], ok[6:] + "b"}, "b", "31 "},
		"cut in its start":       {[]string{"a" + ok[:2], ok[2:]}, "a", "31 "},
		"cut in its end":         {[]string{ok[:len(ok)-1], "\\b"}, "b", "31 "},
		"cut after the esc":      {[]string{"\x1b", ok[1:]}, ok, "31 "},
		"after an esc":           {[]string{"\x1b" + ok}, "\x1b", "31 "},
		"after a double esc":     {[]string{"\x1b\x1b" + ok, "q"}, "\x1b[27;3uq", "31 "},
		"esc, answer, mouse":     {[]string{"\x1b" + ok + "\x1b[<35;6;4M"}, "\x1b" + mark + "\x1b[<35;6;4M", "31 "},
		"its end lost, a key":    {[]string{"\x1b_Gi=31;O", "\r", "x"}, "\rx", ""},
		"its end lost, a mouse":  {[]string{"\x1b_Gi=31;O", "\x1b[<35;6;4M"}, "\x1b[<35;6;4M", ""},
		"its end lost, typing":   {[]string{"\x1b_Gi=31;O", strings.Repeat("x", maxReply), "y"}, "y", ""},
		"no answer, some letter": {[]string{"\x1b_x"}, "\x1b_x", ""},
	} {
		tty := &escTty{Tty: &scriptTty{writes: tc.writes}}
		ids := ""
		tty.onReply(func(r kittyimg.Reply) {
			ids += fmt.Sprintf("%d%s", r.ID, map[bool]string{true: "!", false: " "}[r.Err != ""])
		})
		if got := readAll(t, tty, 128); got != tc.want || ids != tc.ids {
			t.Errorf("%s: tcell gets %q and the answers are %q, want %q and %q", name, got, ids, tc.want, tc.ids)
		}
	}
	// With nobody asking, everything goes by as it always did.
	if got := readAll(t, &escTty{Tty: &scriptTty{writes: []string{ok}}}, 128); got != ok {
		t.Errorf("read %q, want it untouched", got)
	}
}

// TestEscTty_Answers pins what becomes of the answers that come while a picture is
// sent, many times a second: each counts once and tcell sees none that is whole.
func TestEscTty_Answers(t *testing.T) {
	const yes = flowAnswer
	for name, tc := range map[string]struct {
		writes []string
		want   string // for tcell
		n      int
	}{
		"alone":                 {[]string{yes, "q"}, "q", 1},
		"two between keys":      {[]string{"a" + yes + yes + "b"}, "ab", 2},
		"after an esc":          {[]string{"\x1b" + yes}, "\x1b", 1},
		"after an esc, apart":   {[]string{"\x1b", yes}, "\x1b", 1},
		"cut after the esc":     {[]string{"\x1b", "[0n", "q"}, yes + "q", 1},
		"cut later, and again":  {[]string{"a\x1b[", "0", "n" + yes + "b"}, "a" + yes + "b", 2},
		"cut before the end":    {[]string{"\x1b[0", "n"}, yes, 1},
		"another's start":       {[]string{"\x1b[", "B" + yes}, "\x1b[B", 1},
		"with a picture's":      {[]string{"\x1b_Gi=3;OK\x1b\\" + yes + "c"}, "c", 1},
		"in front of the mouse": {[]string{"\x1b" + yes + "\x1b[<35;6;4M"}, "\x1b\x1b[27;17u\x1b[<35;6;4M", 1},
	} {
		tty := &escTty{Tty: &scriptTty{writes: tc.writes}}
		n := 0
		tty.onReply(func(kittyimg.Reply) {})
		tty.onAnswer(func() { n++ })
		if got := readAll(t, tty, 128); got != tc.want || n != tc.n {
			t.Errorf("%s: tcell gets %q and there were %d answers, want %q and %d", name, got, n, tc.want, tc.n)
		}
	}
	if got := readAll(t, &escTty{Tty: &scriptTty{writes: []string{yes}}}, 128); got != yes {
		t.Errorf("read %q with nobody asking, want it untouched", got)
	}
}

// TestEscTty_TcellReadsPastACutAnswer: the one that does reach tcell makes no key.
func TestEscTty_TcellReadsPastACutAnswer(t *testing.T) {
	events := make(chan tcell.Event, 8)
	in := tcell.NewInputProcessor(events)
	in.ScanUTF8([]byte("\x1b[0"))
	in.ScanUTF8([]byte("nq"))
	select {
	case ev := <-events:
		if k, ok := ev.(*tcell.EventKey); !ok || k.Rune() != 'q' {
			t.Errorf("got %#v, want the q behind it", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
}

// FuzzEscTty_Answers: wherever the reads cut, each answer counts once and nothing
// else is touched.
func FuzzEscTty_Answers(f *testing.F) {
	f.Add("abc", "def", uint8(3))
	f.Add("[0", "n", uint8(1))
	f.Fuzz(func(t *testing.T, before, after string, step uint8) {
		if strings.Contains(before+after, "\x1b") || step == 0 {
			t.Skip()
		}
		var writes []string
		for s := before + flowAnswer + flowAnswer + after; s != ""; {
			n := min(int(step), len(s))
			writes, s = append(writes, s[:n]), s[n:]
		}
		tty, n := &escTty{Tty: &scriptTty{writes: writes}}, 0
		tty.onAnswer(func() { n++ })
		got := readAll(t, tty, 128)
		if n != 2 || strings.ReplaceAll(got, flowAnswer, "") != before+after {
			t.Errorf("tcell gets %q and there were %d answers, want %q and 2", got, n, before+after)
		}
	})
}

// FuzzEscTty_Replies: with an answer put anywhere among other input, in reads cut
// anywhere, the answer arrives once and tcell gets all the rest in order.
func FuzzEscTty_Replies(f *testing.F) {
	f.Add("abc", "def", uint8(3))
	f.Add("\r\n", "[B", uint8(1))
	f.Fuzz(func(t *testing.T, before, after string, step uint8) {
		// Input with an ESC in it is respelled on purpose; other tests have that.
		if strings.Contains(before+after, "\x1b") || step == 0 {
			t.Skip()
		}
		var writes []string
		for s := before + "\x1b_Gi=31;OK\x1b\\" + after; s != ""; {
			n := min(int(step), len(s))
			if strings.HasPrefix(s[n:], "_G") {
				n++ // after its ESC: that one tcell sees (TestEscTty_Replies)
			}
			writes, s = append(writes, s[:n]), s[n:]
		}
		tty, answers := &escTty{Tty: &scriptTty{writes: writes}}, 0
		tty.onReply(func(kittyimg.Reply) { answers++ })
		if got := readAll(t, tty, 128); got != before+after || answers != 1 {
			t.Errorf("tcell gets %q and there were %d answers, want %q and 1", got, answers, before+after)
		}
	})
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

// escEvents runs reads through escTty and tcell's own parser, and names the
// events ced would act on. between is called after each read has been parsed.
func escEvents(t *testing.T, reads []string, between func()) string {
	t.Helper()
	events := make(chan tcell.Event, 64)
	in := tcell.NewInputProcessor(events)
	in.SetSize(100, 30)
	<-events // the resize; without a size every report is clipped to nothing
	src := &scriptTty{writes: reads}
	tty := &escTty{Tty: src}
	for p := make([]byte, 128); ; {
		n, err := tty.Read(p)
		if err != nil {
			break
		}
		in.ScanUTF8(p[:n])
		if len(tty.rest) == 0 {
			between()
		}
	}
	var out []string
	for {
		select {
		case ev := <-events:
			switch e := ev.(type) {
			case *tcell.EventKey:
				if e = settleEscMark(e); e != nil {
					out = append(out, e.Name())
				}
			case *tcell.EventMouse:
				x, y := e.Position()
				out = append(out, fmt.Sprintf("mouse %d,%d", x, y))
			default:
				out = append(out, fmt.Sprintf("%T", ev))
			}
		default:
			return strings.Join(out, " · ")
		}
	}
}

// TestEscTty_EscWithTheMouseMoving is N-195: an Esc with mouse reports around it
// is an Esc, wherever the terminal's writes are cut in two. Two cuts are left
// out: right behind the report's own ESC, where the first half can't be told
// from a double tap, and behind the "[" after it. A terminal writes a report in
// one piece, so only a full buffer on the way could cut it there.
func TestEscTty_EscWithTheMouseMoving(t *testing.T) {
	const bytes = "a\x1b[<35;5;4M\x1b\x1b[<35;6;4Mb"
	const want = "Rune[a] · mouse 4,3 · Esc · mouse 5,3 · Rune[b]"
	report := strings.LastIndex(bytes, "\x1b")
	for cut := 0; cut <= len(bytes); cut++ {
		if cut == report+1 || cut == report+2 {
			continue
		}
		reads := []string{bytes[:cut], bytes[cut:]}
		if cut == 0 || cut == len(bytes) {
			reads = []string{bytes}
		}
		if got := escEvents(t, reads, func() {}); got != want {
			t.Errorf("cut at %d, %q: got %s, want %s", cut, reads, got, want)
		}
	}
}

// TestEscTty_EscEndedByTheTimer is the other half: tcell has already made a key
// of the Esc when the report comes, and it must not become two.
func TestEscTty_EscEndedByTheTimer(t *testing.T) {
	got := escEvents(t, []string{"\x1b", "\x1b[<35;6;4M"}, func() { time.Sleep(150 * time.Millisecond) })
	if want := "Esc · mouse 5,3"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// TestHandleEvent_EscMark checks the way in: the mark with Alt closes a dialog as
// Esc does, and on its own it does nothing.
func TestHandleEvent_EscMark(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openConfirm("Really?", "A question.", func(*App) {})
	a.handleEvent(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModHyper))
	if a.modal == nil {
		t.Fatal("a mark on its own closed the dialog")
	}
	a.handleEvent(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModHyper|tcell.ModAlt))
	if a.modal != nil {
		t.Error("the Esc in front of a mouse report did not close the dialog")
	}
	if a.menuOpen {
		t.Error("the Esc was read as a double tap")
	}
}
