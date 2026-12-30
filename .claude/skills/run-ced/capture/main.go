// =============================================================================
// File: .claude/skills/run-ced/capture/main.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// capture runs ced on a real pseudo-terminal, plays a scripted sequence
// of keystrokes at it, and reconstructs the screen the editor painted.
//
// Why this exists: ced is a tcell app, so it does nothing useful without
// a terminal on the other end — `./bin/ced . < /dev/null` exits, and the
// test suite's SimulationScreen proves the draw functions run but not
// that the real binary starts, sizes itself, and paints. This is the
// gap: a genuine PTY, real keystrokes, and the actual ANSI byte stream
// replayed into a grid.
//
// Two outputs, for two different readers:
//
//   - -text writes the screen as plain text on stdout. This is the one
//     an agent should read: it makes "did the file open / did the panel
//     appear / what does the status bar say" a grep.
//   - -out writes the screen as HTML with every cell's real color. This
//     is the one a human should look at, and the only way to check
//     anything about the palette.
//
// The single most important flag is SNAP in the script. Quitting ced
// restores the terminal and clears it, so a capture taken after the quit
// key is a blank screen — always SNAP before you quit.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"html"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-runewidth"
	"golang.org/x/sys/unix"
)

// defaultScript opens the first Go-ish file the fuzzy finder matches and
// scrolls into it — enough that the capture shows a tree, a tab bar,
// line numbers, syntax colors, and a status bar all at once.
const defaultScript = `1500@;300@{esc}p;500@main.go;700@{enter};900@{down x12};900@SNAP;400@{esc}q;600@`

func main() {
	var (
		bin      = flag.String("bin", "./bin/ced", "path to the ced binary")
		dir      = flag.String("dir", ".", "project directory to open")
		out      = flag.String("out", "", "write the screen as HTML to this path")
		text     = flag.Bool("text", false, "write the screen as plain text to stdout")
		fragment = flag.Bool("fragment", false, "-out emits just the <pre> block, not a whole page")
		script   = flag.String("script", defaultScript, "keystroke script (see -help-script)")
		config   = flag.String("config", "", "config.json contents for a throwaway XDG_CONFIG_HOME")
		theme    = flag.String("theme", "", `shorthand for -config '{"theme":"NAME"}'`)
		seed     = flag.String("seed", "", "directory copied into the throwaway <XDG_CONFIG_HOME>/ced before launch")
		cols     = flag.Int("cols", 150, "terminal columns")
		rows     = flag.Int("rows", 44, "terminal rows")
		helpScr  = flag.Bool("help-script", false, "explain the script syntax and exit")
		raw      = flag.String("raw", "", "write EVERY byte the terminal received (the whole run) to this path")
		snapCmd  = flag.String("snapcmd", "", "at SNAP, run this shell command and print its stdout as the -text output (e.g. tmux capture-pane -p)")
		ulOut    = flag.String("underlines", "", "write every underlined run on the SNAP screen to this path (row/col, text, style, ink)")
	)
	flag.Parse()

	if *helpScr {
		fmt.Print(scriptHelp)
		return
	}

	// Every run gets a throwaway config home, so a capture can never read
	// or write the developer's own ~/.config/ced.
	home, err := os.MkdirTemp("", "ced-capture-")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(home)
	body := *config
	if body == "" && *theme != "" {
		body = `{"theme":"` + *theme + `"}`
	}
	if body == "" {
		// Keep captures deterministic and offline: no sidecar, no
		// background writes to the project being photographed.
		body = `{"copilot":"off","autosave":"off"}`
	}
	if err := os.MkdirAll(home+"/ced", 0o755); err != nil {
		fail(err)
	}
	if err := os.WriteFile(home+"/ced/config.json", []byte(body+"\n"), 0o644); err != nil {
		fail(err)
	}
	// Anything else the run needs under ~/.config/ced — a plugins/
	// directory, themes/, an mcp.json. Copied rather than symlinked so
	// the capture still can't write back into the source.
	if *seed != "" {
		if err := copyTree(*seed, home+"/ced"); err != nil {
			fail(err)
		}
	}

	steps, err := parseScript(*script)
	if err != nil {
		fail(err)
	}
	data, all, snapOut, err := run(*bin, *dir, home, *cols, *rows, steps, *snapCmd)
	if err != nil {
		fail(err)
	}
	if *raw != "" {
		if err := os.WriteFile(*raw, all, 0o644); err != nil {
			fail(err)
		}
	}

	sc := newScreen(*cols, *rows)
	sc.feed(data)

	if *text {
		// Under a multiplexer the screen is the multiplexer's to say:
		// -snapcmd asks it (tmux capture-pane) instead of replaying the
		// redraw stream through this emulator.
		if *snapCmd != "" {
			fmt.Print(snapOut)
		} else {
			fmt.Print(sc.text())
		}
	}
	if *out != "" {
		payload := sc.htmlFrag()
		if !*fragment {
			payload = sc.page()
		}
		if err := os.WriteFile(*out, []byte(payload), 0o644); err != nil {
			fail(err)
		}
		fmt.Fprintf(os.Stderr, "wrote %s (%d bytes of ANSI captured)\n", *out, len(data))
	}
	if *ulOut != "" {
		// Always from the replayed stream, never -snapcmd: under tmux that
		// stream is what tmux sent ITS terminal, which is the question —
		// did the attribute survive the multiplexer — rather than what
		// tmux believes the pane holds.
		if err := os.WriteFile(*ulOut, []byte(sc.underlines()), 0o644); err != nil {
			fail(err)
		}
	}
	if !*text && *out == "" && *ulOut == "" {
		fmt.Fprintln(os.Stderr, "nothing requested — pass -text, -out and/or -underlines")
		os.Exit(2)
	}
}

// fail reports a fatal error and exits non-zero.
func fail(err error) {
	fmt.Fprintln(os.Stderr, "capture:", err)
	os.Exit(1)
}

const scriptHelp = `Script syntax
=============

Steps are separated by ";". Each step is:

    [delayMs]@[payload]

The delay is how long to WAIT BEFORE the payload is sent (default 500ms).
An empty payload is a pure wait. A payload is literal text to type,
except for these tokens:

    SNAP            capture the screen at this point (see below)
    {esc} {enter} {tab} {bs} {space} {lf} {semi}
    {up} {down} {left} {right} {home} {end} {pgup} {pgdn}
    {esc}x          ced's leader form — e.g. {esc}p is "find file",
                    {esc}q quit, {esc}t sidebar, {esc}` + "`" + ` terminal,
                    {esc}g git panel, {esc}L git log, {esc}k palette
    {down x12}      repeat a key N times

{lf} is a BARE line feed, as opposed to {enter}'s carriage return. The
two are different bytes on the wire and terminals disagree about which
one a pasted newline becomes, so a bracketed paste is scripted as
  {esc}[200~line one{lf}line two{esc}[201~
and swapping {lf} for {enter} photographs the other host's flavor.

{semi} is a literal ";". A bare ";" always ends the step, and the mouse
reports ced reads are SGR sequences full of them, so a click at column
60, row 9 (1-based) is scripted as a press and a release:
  {esc}[<0{semi}60{semi}9M;50@{esc}[<0{semi}60{semi}9m
and a wheel-down there as {esc}[<65{semi}60{semi}9M (64 is wheel-up).

SNAP is the one you cannot skip. Quitting restores and clears the
terminal, so a capture taken after {esc}q is a blank screen. Put SNAP on
the step BEFORE the quit.

Examples

  open a file and photograph it (the default):
    1500@;300@{esc}p;500@main.go;700@{enter};900@{down x12};900@SNAP;400@{esc}q

  open the ≡ menu:
    1500@;400@{esc};120@{esc};800@SNAP;300@{esc}q

  open the theme picker and pick the 3rd row:
    1500@;400@{esc}k;500@theme:;800@{enter};700@{down x2};600@SNAP;400@{enter};900@SNAP

  show the git panel:
    1500@;500@{esc}g;900@SNAP;400@{esc}q
`

// --- script ----------------------------------------------------------

// step is one scripted interaction: wait, then either snapshot or send
// bytes. snap captures what has been received SO FAR, which is what
// makes photographing a live screen before the quit possible.
type step struct {
	wait time.Duration
	keys string
	snap bool
}

// parseScript turns the -script string into steps. Errors name the
// offending step so a typo in a long script is findable.
func parseScript(s string) ([]step, error) {
	var out []step
	for i, raw := range strings.Split(s, ";") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		wait := 500 * time.Millisecond
		payload := raw
		if at := strings.Index(raw, "@"); at >= 0 {
			if at > 0 {
				ms, err := strconv.Atoi(strings.TrimSpace(raw[:at]))
				if err != nil {
					return nil, fmt.Errorf("step %d (%q): bad delay: %w", i+1, raw, err)
				}
				wait = time.Duration(ms) * time.Millisecond
			}
			payload = raw[at+1:]
		}
		if strings.TrimSpace(payload) == "SNAP" {
			out = append(out, step{wait: wait, snap: true})
			continue
		}
		keys, err := expandKeys(payload)
		if err != nil {
			return nil, fmt.Errorf("step %d (%q): %w", i+1, raw, err)
		}
		out = append(out, step{wait: wait, keys: keys})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("script is empty")
	}
	return out, nil
}

// namedKeys maps the {token} names to the bytes a terminal sends.
var namedKeys = map[string]string{
	"esc": "\x1b", "enter": "\r", "tab": "\t", "bs": "\x7f", "space": " ", "lf": "\n", "semi": ";",
	"up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
	"home": "\x1b[H", "end": "\x1b[F", "pgup": "\x1b[5~", "pgdn": "\x1b[6~",
}

// expandKeys resolves {token} and {token xN} forms, leaving other text
// to be typed literally.
func expandKeys(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			b.WriteByte(s[i])
			continue
		}
		j := strings.IndexByte(s[i:], '}')
		if j < 0 {
			return "", fmt.Errorf("unclosed { in %q", s)
		}
		tok := strings.TrimSpace(s[i+1 : i+j])
		n := 1
		if x := strings.LastIndex(tok, " x"); x > 0 {
			cnt, err := strconv.Atoi(tok[x+2:])
			if err != nil || cnt < 1 {
				return "", fmt.Errorf("bad repeat in {%s}", tok)
			}
			n, tok = cnt, strings.TrimSpace(tok[:x])
		}
		seq, ok := namedKeys[strings.ToLower(tok)]
		if !ok {
			return "", fmt.Errorf("unknown key {%s}", tok)
		}
		b.WriteString(strings.Repeat(seq, n))
		i += j
	}
	return b.String(), nil
}

// withoutCats drops what a cats pane tells the programs in it. The driver is
// mostly run from such a pane, and the ced it starts would report its state to
// the live cats in that pane's name, and list that cats' agents.
func withoutCats(env []string) []string {
	return slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "CATS_") })
}

// --- PTY -------------------------------------------------------------

// run launches ced and plays the script, returning the bytes it painted
// (up to the SNAP step, when there is one).
//
// all is every byte received over the whole run (for -raw), and snapOut
// what snapCmd printed at the SNAP step.
func run(bin, dir, cfgHome string, cols, rows int, steps []step, snapCmd string) (snapData, all []byte, snapOut string, err error) {
	m, s, err := openPTY(cols, rows)
	if err != nil {
		return nil, nil, "", err
	}
	defer m.Close()

	cmd := exec.Command(bin, ".")
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = s, s, s
	cmd.Env = append(withoutCats(os.Environ()),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"XDG_CONFIG_HOME="+cfgHome,
		"LINES="+strconv.Itoa(rows),
		"COLUMNS="+strconv.Itoa(cols),
	)
	cmd.SysProcAttr = &unix.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, "", err
	}
	s.Close() // the child owns it now; keeping it open would hide the EOF

	var mu sync.Mutex
	var buf bytes.Buffer
	go func() {
		b := make([]byte, 1<<16)
		for {
			n, err := m.Read(b)
			if n > 0 {
				mu.Lock()
				buf.Write(b[:n])
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	var snap []byte
	for _, st := range steps {
		time.Sleep(st.wait)
		if st.snap {
			mu.Lock()
			snap = append([]byte(nil), buf.Bytes()...)
			mu.Unlock()
			if snapCmd != "" {
				c := exec.Command("sh", "-c", snapCmd)
				c.Env = append(os.Environ(), "XDG_CONFIG_HOME="+cfgHome)
				o, _ := c.Output()
				snapOut = string(o)
			}
		}
		if st.keys != "" {
			if _, err := m.WriteString(st.keys); err != nil {
				break
			}
		}
	}

	done := make(chan struct{})
	go func() { _, _ = cmd.Process.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
	}
	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	all = append([]byte(nil), buf.Bytes()...)
	if snap != nil {
		return snap, all, snapOut, nil
	}
	return all, all, snapOut, nil
}

// --- virtual screen --------------------------------------------------

// style is one cell's rendition.
//
// ul is the underline as SGR 4's sub-parameter spells it (0 none,
// 1 single, 2 double, 3 curly, 4 dotted, 5 dashed) and ulc its colour
// (SGR 58; "" = the text colour, which is also what a terminal does).
// Underline is recorded because ced draws meaning with it — struct-tag
// spelling, symbol uses, tab-group members — and a capture that drops
// it shows only the ink (N-145).
type style struct {
	fg, bg string // "" means the terminal default
	bold   bool
	rev    bool
	ul     int
	ulc    string
}

// cell is one screen position. A zero rune marks the trailing half of a
// double-width character.
type cell struct {
	r  rune
	st style
}

// screen is the virtual grid the ANSI stream is replayed into.
type screen struct {
	g    [][]cell
	x, y int
	cur  style
	w, h int
}

// newScreen builds a blank grid.
func newScreen(w, h int) *screen {
	s := &screen{w: w, h: h}
	s.g = make([][]cell, h)
	for i := range s.g {
		s.g[i] = make([]cell, w)
		for j := range s.g[i] {
			s.g[i][j] = cell{r: ' '}
		}
	}
	return s
}

// put writes a rune at the cursor and advances by its display width.
func (s *screen) put(r rune) {
	if s.y < 0 || s.y >= s.h || s.x >= s.w {
		return
	}
	w := runewidth.RuneWidth(r)
	if w == 0 {
		return
	}
	st := s.cur
	if st.rev {
		st.fg, st.bg = st.bg, st.fg
	}
	s.g[s.y][s.x] = cell{r: r, st: st}
	for k := 1; k < w && s.x+k < s.w; k++ {
		s.g[s.y][s.x+k] = cell{r: 0, st: st}
	}
	s.x += w
}

// clearAll blanks the grid with the current background.
func (s *screen) clearAll() {
	st := s.cur
	st.fg = ""
	for i := range s.g {
		for j := range s.g[i] {
			s.g[i][j] = cell{r: ' ', st: st}
		}
	}
}

// sgr applies a Select Graphic Rendition parameter list. Each entry is
// one ';'-separated field with its ':' sub-parameters: [4 3] is "4:3"
// (curly underline), [38 2 0 r g b] the ITU colon form of a truecolor
// foreground. The two spellings of extended colour differ in where the
// numbers live — "38;2;r;g;b" spends four MORE fields, "38:2::r:g:b"
// keeps them inside its own — so colour parsing (extColor) looks at the
// sub-parameters first and only then borrows the following fields.
func (s *screen) sgr(params [][]int) {
	if len(params) == 0 {
		params = [][]int{{0}}
	}
	for i := 0; i < len(params); i++ {
		f := params[i]
		p := f[0]
		switch {
		case p == 0:
			s.cur = style{}
		case p == 1:
			s.cur.bold = true
		case p == 22:
			s.cur.bold = false
		case p == 4:
			// Bare 4 is a single underline; 4:n picks the style and
			// 4:0 turns it off (kitty's extension, which tcell emits
			// for curly/dotted/dashed).
			s.cur.ul = 1
			if len(f) > 1 {
				s.cur.ul = f[1]
			}
		case p == 21:
			s.cur.ul = 2 // ECMA-48 doubly underlined
		case p == 24:
			s.cur.ul = 0
		case p == 7:
			s.cur.rev = true
		case p == 27:
			s.cur.rev = false
		case p == 39:
			s.cur.fg = ""
		case p == 49:
			s.cur.bg = ""
		case p == 59:
			s.cur.ulc = ""
		case p == 38 || p == 48 || p == 58:
			c, used := extColor(f, params[i+1:])
			i += used
			switch {
			case c == "":
			case p == 38:
				s.cur.fg = c
			case p == 48:
				s.cur.bg = c
			default:
				s.cur.ulc = c
			}
		case p >= 30 && p <= 37:
			s.cur.fg = basic16[p-30]
		case p >= 40 && p <= 47:
			s.cur.bg = basic16[p-40]
		case p >= 90 && p <= 97:
			s.cur.fg = basic16[p-90+8]
		case p >= 100 && p <= 107:
			s.cur.bg = basic16[p-100+8]
		}
	}
}

// extColor reads an extended colour (the tail of SGR 38/48/58) and says
// how many FOLLOWING fields it consumed. f is the introducer's own field
// with its sub-parameters; rest is every field after it.
//
//	38;2;r;g;b    semicolon form: f = [38], rest = [2] [r] [g] [b] → used 4
//	38;5;n                         f = [38], rest = [5] [n]         → used 2
//	38:2::r:g:b   colon form:      f = [38 2 0 r g b] (empty id = 0) → used 0
//	38:2:r:g:b    colon, no id:    f = [38 2 r g b]                  → used 0
//	38:5:n                         f = [38 5 n]                      → used 0
//
// An unreadable colour returns "" and consumes what it recognised, so a
// malformed tail never turns into a stray reset.
func extColor(f []int, rest [][]int) (string, int) {
	rgb := func(r, g, b int) string { return fmt.Sprintf("#%02x%02x%02x", r&0xff, g&0xff, b&0xff) }
	if len(f) > 1 {
		switch {
		case f[1] == 2 && len(f) >= 6:
			return rgb(f[3], f[4], f[5]), 0
		case f[1] == 2 && len(f) == 5:
			return rgb(f[2], f[3], f[4]), 0
		case f[1] == 5 && len(f) >= 3:
			return xterm256(f[2]), 0
		}
		return "", 0
	}
	if len(rest) >= 4 && rest[0][0] == 2 {
		return rgb(rest[1][0], rest[2][0], rest[3][0]), 4
	}
	if len(rest) >= 2 && rest[0][0] == 5 {
		return xterm256(rest[1][0]), 2
	}
	return "", 0
}

// basic16 is the standard ANSI palette, for the rare non-truecolor cell.
var basic16 = []string{
	"#000000", "#cc0000", "#4e9a06", "#c4a000", "#3465a4", "#75507b", "#06989a", "#d3d7cf",
	"#555753", "#ef2929", "#8ae234", "#fce94f", "#729fcf", "#ad7fa8", "#34e2e2", "#eeeeec",
}

// xterm256 maps an indexed color to hex.
func xterm256(n int) string {
	switch {
	case n < 16:
		return basic16[n]
	case n < 232:
		n -= 16
		lv := []int{0, 95, 135, 175, 215, 255}
		return fmt.Sprintf("#%02x%02x%02x", lv[n/36], lv[(n/6)%6], lv[n%6])
	default:
		v := 8 + (n-232)*10
		return fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
}

// feed replays an ANSI byte stream into the grid. It implements the
// subset tcell actually emits — absolute cursor moves, erases, SGR, and
// text — which is enough to reconstruct the painted screen exactly.
func (s *screen) feed(data []byte) {
	rs := []rune(string(data))
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; r {
		case 0x1b:
			if i+1 >= len(rs) {
				return
			}
			switch rs[i+1] {
			case '[':
				j := i + 2
				for j < len(rs) && !((rs[j] >= 'A' && rs[j] <= 'Z') || (rs[j] >= 'a' && rs[j] <= 'z')) {
					j++
				}
				if j >= len(rs) {
					return
				}
				s.csi(string(rs[i+2:j]), rs[j])
				i = j
			case ']': // OSC — title, clipboard; ends at BEL or ST
				j := i + 2
				for j < len(rs) && rs[j] != 0x07 {
					if rs[j] == 0x1b && j+1 < len(rs) && rs[j+1] == '\\' {
						j++
						break
					}
					j++
				}
				i = j
			case '(', ')', '#':
				i += 2
			default:
				i++
			}
		case '\r':
			s.x = 0
		case '\n':
			if s.y++; s.y >= s.h {
				s.y = s.h - 1
			}
		case '\b':
			if s.x > 0 {
				s.x--
			}
		case '\t':
			s.x = (s.x/8 + 1) * 8
		default:
			if r >= 0x20 {
				s.put(r)
			}
		}
	}
}

// csi dispatches one control sequence.
func (s *screen) csi(param string, final rune) {
	if strings.HasPrefix(param, "?") || strings.HasPrefix(param, ">") {
		return // private modes: mouse, alt screen, bracketed paste
	}
	// A field may carry ':' sub-parameters (SGR "4:3", "58:2::r:g:b").
	// Cursor moves and erases only ever read a field's first number, so
	// they keep a flat ps; SGR gets the whole structure. Splitting on ';'
	// alone and Atoi-ing "4:3" read it as 0 — a full SGR reset in the
	// middle of a styled run.
	var ps []int
	var fields [][]int
	for _, f := range strings.Split(param, ";") {
		var sub []int
		for _, x := range strings.Split(f, ":") {
			n, _ := strconv.Atoi(x) // "" (an empty colour-space id) is 0
			sub = append(sub, n)
		}
		fields = append(fields, sub)
		ps = append(ps, sub[0])
	}
	at := func(i, def int) int {
		if i < len(ps) && param != "" && ps[i] != 0 {
			return ps[i]
		}
		return def
	}
	switch final {
	case 'H', 'f':
		s.y, s.x = at(0, 1)-1, at(1, 1)-1
	case 'A':
		s.y -= at(0, 1)
	case 'B':
		s.y += at(0, 1)
	case 'C':
		s.x += at(0, 1)
	case 'D':
		s.x -= at(0, 1)
	case 'G':
		s.x = at(0, 1) - 1
	case 'J':
		if len(ps) > 0 && ps[0] == 2 {
			s.clearAll()
			s.x, s.y = 0, 0
		}
	case 'K':
		if s.y >= 0 && s.y < s.h {
			st := s.cur
			st.fg = ""
			for j := s.x; j < s.w; j++ {
				s.g[s.y][j] = cell{r: ' ', st: st}
			}
		}
	case 'm':
		if param == "" {
			fields = [][]int{{0}}
		}
		s.sgr(fields)
	}
	if s.x < 0 {
		s.x = 0
	}
	if s.y < 0 {
		s.y = 0
	}
}

// text renders the grid as plain text with trailing blanks trimmed —
// the form an agent greps to check what the editor actually shows.
func (s *screen) text() string {
	var b strings.Builder
	for _, row := range s.g {
		var line strings.Builder
		for _, c := range row {
			if c.r == 0 {
				continue
			}
			line.WriteRune(c.r)
		}
		b.WriteString(strings.TrimRight(line.String(), " "))
		b.WriteByte('\n')
	}
	return b.String()
}

// htmlFrag renders the grid as a <pre> block with one span per run of
// identical styling — the colors are the ones ced actually emitted.
func (s *screen) htmlFrag() string {
	var b strings.Builder
	b.WriteString(`<pre class="scr">`)
	for _, row := range s.g {
		var run strings.Builder
		var cur style
		open := false
		flush := func() {
			if !open {
				return
			}
			var sty []string
			if cur.fg != "" {
				sty = append(sty, "color:"+cur.fg)
			}
			if cur.bg != "" {
				sty = append(sty, "background:"+cur.bg)
			}
			if cur.bold {
				sty = append(sty, "font-weight:700")
			}
			if d := ulCSS(cur); d != "" {
				sty = append(sty, d)
			}
			fmt.Fprintf(&b, `<span style="%s">%s</span>`,
				strings.Join(sty, ";"), html.EscapeString(run.String()))
			run.Reset()
			open = false
		}
		for _, c := range row {
			if c.r == 0 {
				continue
			}
			if !open || c.st != cur {
				flush()
				cur, open = c.st, true
			}
			run.WriteRune(c.r)
		}
		flush()
		b.WriteByte('\n')
	}
	b.WriteString("</pre>")
	return b.String()
}

// ulCSS is a cell's underline as CSS text-decoration, "" for none. The
// browser's line is an approximation of a terminal's — thickness and
// offset are the font's — but its presence, style and colour are the
// ones ced emitted.
func ulCSS(st style) string {
	if st.ul == 0 {
		return ""
	}
	kind := map[int]string{1: "solid", 2: "double", 3: "wavy", 4: "dotted", 5: "dashed"}[st.ul]
	if kind == "" {
		kind = "solid"
	}
	d := "text-decoration:underline " + kind
	if st.ulc != "" {
		d += " " + st.ulc
	}
	return d
}

// underlines lists every underlined run on the grid, one line each:
//
//	row 7 col 22-25 "Nmae" ul=1 fg=#fabd2f ulc=-
//
// Rows and columns are 1-based (the way SGR mouse reports count, so a
// line here is also where a script would click). A run is a stretch of
// cells with identical styling; text is the cells' runes. This is the
// greppable form of what -out draws: "is that word underlined, and in
// what ink" becomes a grep instead of a look.
func (s *screen) underlines() string {
	var b strings.Builder
	for y, row := range s.g {
		for x := 0; x < len(row); {
			st := row[x].st
			if st.ul == 0 {
				x++
				continue
			}
			start := x
			var run strings.Builder
			for x < len(row) && row[x].st == st {
				if row[x].r != 0 {
					run.WriteRune(row[x].r)
				}
				x++
			}
			dash := func(v string) string {
				if v == "" {
					return "-"
				}
				return v
			}
			fmt.Fprintf(&b, "row %d col %d-%d %q ul=%d fg=%s ulc=%s\n",
				y+1, start+1, x, run.String(), st.ul, dash(st.fg), dash(st.ulc))
		}
	}
	return b.String()
}

// page wraps the fragment in a standalone document, so the -out file can
// be opened directly in a browser. Background comes from the grid's own
// first cell, so the page matches whatever theme was captured.
func (s *screen) page() string {
	bg, fg := "#111", "#ccc"
	if len(s.g) > 1 && len(s.g[1]) > 4 {
		if c := s.g[1][4]; c.st.bg != "" {
			bg = c.st.bg
		}
	}
	return `<!doctype html><meta charset="utf-8"><title>ced capture</title>
<style>
body{margin:0;background:#0d0e12;color:#ccc;
     font-family:ui-sans-serif,system-ui,sans-serif}
.well{overflow-x:auto;background:` + bg + `}
.scr{font-family:ui-monospace,"SF Mono",Menlo,Consolas,monospace;font-size:12px;
     line-height:1.28;margin:0;padding:14px;white-space:pre;display:inline-block;
     min-width:100%;color:` + fg + `;font-variant-ligatures:none}
</style>
<div class="well">` + s.htmlFrag() + `</div>
`
}

// copyTree recursively copies src into dst, creating dst as needed.
// Used by -seed to furnish the throwaway config home with whatever a
// run needs to find there (a plugins/ directory, say). Copies rather
// than symlinks so the captured ced still cannot write back into the
// source tree.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
