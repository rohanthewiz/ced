// =============================================================================
// File: internal/app/metakeys_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-13
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/readme"
)

// armMetaHost makes the ⌘ layer live for one test by claiming to be
// kitty, and clears the other emulators' markers so a developer running
// the suite from inside Ghostty or WezTerm doesn't get a different gate
// than CI does.
func armMetaHost(t *testing.T) {
	t.Helper()
	t.Setenv("TERM", "xterm-kitty")
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("WEZTERM_PANE", "")
}

// disarmMetaHost is its opposite: a plain terminal that speaks no
// keyboard protocol at all.
func disarmMetaHost(t *testing.T) {
	t.Helper()
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TERM_PROGRAM", "Apple_Terminal")
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("WEZTERM_PANE", "")
}

// metaKeyEv builds the event a kitty-protocol host sends for ⌘<rune>:
// the UNSHIFTED codepoint plus the super bit. This is the encoding the
// wire actually carries (CSI <cp>;9u), so the common case is tested in
// the spelling the common case arrives in.
func metaKeyEv(r rune, shift bool) *tcell.EventKey {
	mods := tcell.ModMeta
	if shift {
		mods |= tcell.ModShift
	}
	return tcell.NewEventKey(tcell.KeyRune, r, mods)
}

// ⌘S saves, which is the whole promise of the layer in one keystroke:
// a hand trained on any other editor lands on the right verb.
func TestMetaAccelSaves(t *testing.T) {
	armMetaHost(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte(""), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.handleKey(keyEv(tcell.KeyRune, 'a'))
	if !a.activeTabPtr().Dirty {
		t.Fatal("precondition: the tab should be dirty after typing")
	}

	a.handleKey(metaKeyEv('s', false))

	if a.activeTabPtr().Dirty {
		t.Fatal("Cmd+S did not save")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if string(got) != "a" {
		t.Fatalf("file on disk = %q, want %q", got, "a")
	}
}

// ⌘A selects the whole buffer: anchor at the origin, caret at the end of
// the last line. Pinned because it is the chord a user presses without
// thinking, so a regression here reads as the ⌘ layer being broken.
func TestMetaAccelSelectsAll(t *testing.T) {
	armMetaHost(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte("one\ntwo\nthree"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	a.handleKey(metaKeyEv('a', false))

	tab := a.activeTabPtr()
	if got := tab.SelectionText(); got != "one\ntwo\nthree" {
		t.Fatalf("Cmd+A selected %q, want the whole buffer", got)
	}
}

// ⌘E is the newest row and the only one with a picker built for it: the
// chord must open the recent-files list holding the file visited before
// this one, which is the gesture (⌘E, Enter) the row exists for. The ring
// itself is tested in recentfiles_test.go; this pins that the chord
// reaches that picker rather than one of the editor's several others.
func TestMetaAccelOpensRecentFiles(t *testing.T) {
	armMetaHost(t)
	dir := t.TempDir()
	first := filepath.Join(dir, "first.txt")
	second := filepath.Join(dir, "second.txt")
	for _, p := range []string{first, second} {
		if err := os.WriteFile(p, []byte("x\n"), 0644); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	a := newTestApp(t, dir)
	a.openFile(first)
	a.openFile(second)

	a.handleKey(metaKeyEv('e', false))

	m, ok := a.modal.(*paletteModal)
	if !ok {
		t.Fatalf("Cmd+E opened %T, want the recent-files picker", a.modal)
	}
	if len(m.items) != 1 || !strings.Contains(m.items[0].label, "first.txt") {
		t.Fatalf("first row should be the previously visited file, got %d rows", len(m.items))
	}
}

// TestMetaAccelOpensFileByPath pins ⌘O to the Open file prompt (the ≡
// File row's verb), not the fuzzy finder ⌘P already owns: the modal is
// the path prompt with its Tab completer.
func TestMetaAccelOpensFileByPath(t *testing.T) {
	armMetaHost(t)
	a := newTestApp(t, t.TempDir())

	a.handleKey(metaKeyEv('o', false))

	m, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("Cmd+O opened %T, want the Open file prompt", a.modal)
	}
	if m.title != "Open file" || m.complete == nil {
		t.Fatalf("Cmd+O opened %q (completer %v), want Open file with Tab completion", m.title, m.complete != nil)
	}
}

// TestMetaAccelGoesToLine pins ⌘L to the Go to line prompt (Esc-j's
// verb) — the GoLand keycap, which took the verb over from ⌘G.
func TestMetaAccelGoesToLine(t *testing.T) {
	armMetaHost(t)
	a := seedGotoApp(t, 37)

	a.handleKey(metaKeyEv('l', false))

	m, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("Cmd+L opened %T, want the Go to line prompt", a.modal)
	}
	if !strings.Contains(m.hint, "37") {
		t.Fatalf("hint = %q, want Go to line's range hint", m.hint)
	}
}

// TestMetaAccelTogglesGitPanel pins ⌘G to Esc-g's verb: the first press
// shows the git changes panel, the second hides it, and neither opens the
// Go to line prompt ⌘G used to mean.
func TestMetaAccelTogglesGitPanel(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	armMetaHost(t)
	repo, file := panelRepo(t)
	writeFileT(t, file, "one\nCHANGED\n")
	a := newTestApp(t, repo)
	a.refreshGitStatus()

	a.handleKey(metaKeyEv('g', false))
	if !a.gitPanel.open {
		t.Fatal("Cmd+G should show the git panel")
	}
	if a.modal != nil {
		t.Fatalf("Cmd+G opened %T — it is no longer Go to line", a.modal)
	}

	a.handleKey(metaKeyEv('g', false))
	if a.gitPanel.open {
		t.Fatal("a second Cmd+G should hide the git panel")
	}
}

// TestMetaAccelFindsAllInFile pins ⌘F to Find all in file, not the find
// bar: a single-line selection opens the list straight away on that
// text, and with nothing selected the chord asks through the Find-all
// prompt — the two halves of openFindAll, so a regression back to
// openFind (which opens neither) fails on both.
func TestMetaAccelFindsAllInFile(t *testing.T) {
	armMetaHost(t)
	a, tab := seedFindAllApp(t)

	// Selected text: the list opens silently on it.
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 7} // "package"
	a.handleKey(metaKeyEv('f', false))
	m, ok := a.modal.(*findAllModal)
	if !ok {
		t.Fatalf("Cmd+F with a selection opened %T, want the Find-all list", a.modal)
	}
	if m.query != "package" {
		t.Fatalf("Find-all query = %q, want %q", m.query, "package")
	}
	if a.findOpen {
		t.Fatal("Cmd+F opened the find bar; it should list every match instead")
	}
	a.closeAllModals()

	// No selection: the Find-all prompt asks what to look for.
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)
	a.handleKey(metaKeyEv('f', false))
	p, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("Cmd+F without a selection opened %T, want the Find-all prompt", a.modal)
	}
	if p.title != "Find all in file" {
		t.Fatalf("prompt title = %q, want %q", p.title, "Find all in file")
	}
}

// TestMetaAccelFindsAllInProject pins ⌘⇧F to the project-wide search, in
// both spellings of a shifted chord. ⌘F sits on the same key and is also a
// find, so a shift flag that got lost would still open A prompt, only over
// the wrong scope: the title is what tells the two apart.
func TestMetaAccelFindsAllInProject(t *testing.T) {
	armMetaHost(t)
	for name, ev := range map[string]*tcell.EventKey{
		"kitty, f + shift": metaKeyEv('f', true),
		"shifted rune F":   tcell.NewEventKey(tcell.KeyRune, 'F', tcell.ModMeta),
	} {
		a, _ := seedFindAllApp(t)
		a.handleKey(ev)
		p, ok := a.modal.(*promptModal)
		if !ok {
			t.Fatalf("%s: opened %T, want the project search prompt", name, a.modal)
		}
		if p.title != "Find all in project" {
			t.Fatalf("%s: prompt title = %q, want %q", name, p.title, "Find all in project")
		}
	}
}

// The shift half of the table, in BOTH spellings a host may send it in:
// kitty reports the unshifted codepoint with the shift bit (⌘⇧P =
// 'p'+Shift+Meta), while an emitter reporting the produced character
// sends 'P'. They are the same keycap and must reach the same verb —
// and neither may be confused with unshifted ⌘P, which is a different
// picker.
func TestMetaAccelShiftBothEncodings(t *testing.T) {
	armMetaHost(t)
	dir := t.TempDir()

	// kitty's spelling.
	a := newTestApp(t, dir)
	a.handleKey(metaKeyEv('p', true))
	if _, ok := a.modal.(*paletteModal); !ok {
		t.Fatalf("Cmd+Shift+P ('p' + shift) opened %T, want the command palette", a.modal)
	}

	// The shifted-rune spelling.
	a = newTestApp(t, dir)
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'P', tcell.ModMeta))
	if _, ok := a.modal.(*paletteModal); !ok {
		t.Fatalf("Cmd+Shift+P (rune 'P') opened %T, want the command palette", a.modal)
	}

	// Unshifted is the OTHER picker — a shift flag that leaked would
	// silently swap two chords that live one keycap apart.
	a = newTestApp(t, dir)
	a.handleKey(metaKeyEv('p', false))
	if _, ok := a.modal.(*finderModal); !ok {
		t.Fatalf("Cmd+P opened %T, want the file finder", a.modal)
	}
}

// The gate. In a terminal that cannot be trusted to distinguish Command
// from Meta the table must not fire — an Option-as-Meta misfire would
// turn a stray keystroke into a save or a duplicated line.
func TestMetaAccelSilentOnUnknownHost(t *testing.T) {
	disarmMetaHost(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte(""), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.handleKey(keyEv(tcell.KeyRune, 'a'))

	a.handleKey(metaKeyEv('s', false))

	if !a.activeTabPtr().Dirty {
		t.Fatal("Cmd+S fired outside a kitty-protocol host — the gate is open")
	}
	// ...and the refused chord must not become TEXT either.
	if got := a.activeTabPtr().Buffer.Lines[0]; got != "a" {
		t.Fatalf("the refused Cmd+S typed into the buffer: %q", got)
	}
}

// A Command chord this build doesn't bind is swallowed, not inserted.
// ⌘T is the case that matters: a kitty-protocol host that doesn't claim
// it for a new tab forwards it to us, and "my shortcut didn't work" must
// never mean "my shortcut typed a letter into my code".
func TestMetaUnboundChordIsNotText(t *testing.T) {
	armMetaHost(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte(""), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	a.handleKey(metaKeyEv('t', false))
	a.handleKey(metaKeyEv('n', false))

	if got := a.activeTabPtr().Buffer.Lines[0]; got != "" {
		t.Fatalf("unbound Cmd chords typed %q into the buffer", got)
	}
}

// Cmd+C / Cmd+V / Cmd+Z predate this table and are context-sensitive
// (the compare panel, the chat composer and the terminal each claim
// their own paste), which is why they stay in handleKey. The table must
// never shadow them.
func TestMetaAccelDoesNotShadowClipboardOrUndo(t *testing.T) {
	armMetaHost(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte(""), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.handleKey(keyEv(tcell.KeyRune, 'a'))

	a.handleKey(metaKeyEv('z', false))

	if got := a.activeTabPtr().Buffer.Lines[0]; got != "" {
		t.Fatalf("Cmd+Z should still undo, buffer = %q", got)
	}
}

// The reserved list is the contract with the host: cats owns ⌘K, ⌘B,
// ⌘V and the font chords, ced's own handleKey owns ⌘C/⌘V/⌘Z. Claiming
// one here would produce a chord that does two things at once — one of
// them invisible, in another program.
func TestMetaAccelsAvoidReserved(t *testing.T) {
	reserved := map[rune]bool{}
	for _, r := range metaReserved() {
		reserved[r] = true
	}
	for _, m := range metaAccels() {
		if reserved[m.key] {
			t.Errorf("⌘%c (%s) is on the reserved list — the host claims it first", m.key, m.label)
		}
	}
}

// No duplicate chords: two entries with the same (rune, shift) would
// make the table's ORDER decide which verb runs, which is not a thing a
// reader would expect to have to check.
func TestMetaAccelsAreUnique(t *testing.T) {
	type chord struct {
		r     rune
		shift bool
	}
	seen := map[chord]string{}
	for _, m := range metaAccels() {
		c := chord{m.key, m.shift}
		if prev, dup := seen[c]; dup {
			t.Errorf("⌘%c (shift=%v) is bound twice: %s and %s", m.key, m.shift, prev, m.label)
		}
		seen[c] = m.label
	}
}

// THE HOUSE RULE, MADE BINDING: never bind anything ⌘-only. Esc-leader
// works over SSH, in tmux and in every terminal ever shipped; ⌘ works in
// a handful of emulators. Every accelerator must therefore be a SECOND
// door onto a verb that already has an Esc key or a ≡ row, so a user who
// never learns this table loses nothing at all.
//
// Function values aren't comparable in Go, so the identity check goes
// through reflect's code pointer — which is exactly the question being
// asked: is this the same function the other surface calls?
func TestMetaAccelsAreNeverTheOnlyPath(t *testing.T) {
	fnKey := func(f func(*App)) uintptr { return reflect.ValueOf(f).Pointer() }

	reachable := map[uintptr]bool{}
	var walkLeader func(bs []leaderBinding)
	walkLeader = func(bs []leaderBinding) {
		for _, b := range bs {
			if b.action != nil {
				reachable[fnKey(b.action)] = true
			}
			walkLeader(b.sub)
		}
	}
	walkLeader(leaderBindings())

	// The ≡ menu is the other guaranteed surface — Duplicate line lives
	// there and not in the leader table, and that is a complete answer.
	a := newTestApp(t, t.TempDir())
	for _, g := range a.visibleMenuGroups() {
		for _, it := range g.items {
			if it.action != nil {
				reachable[fnKey(it.action)] = true
			}
		}
	}

	for _, m := range metaAccels() {
		if !reachable[fnKey(m.action)] {
			t.Errorf("⌘%c (%s) has no Esc-leader key and no menu row — "+
				"a ⌘-only binding is invisible to every user not on a kitty-protocol host", m.key, m.label)
		}
	}
}

// metaChord folds the two wire spellings of a shifted chord into one
// pair, and leaves an unshifted chord alone. Punctuation has no case, so
// ⌘/ must survive the fold untouched.
func TestMetaChordNormalizes(t *testing.T) {
	cases := []struct {
		name      string
		ev        *tcell.EventKey
		wantRune  rune
		wantShift bool
	}{
		{"kitty unshifted", tcell.NewEventKey(tcell.KeyRune, 'p', tcell.ModMeta), 'p', false},
		{"kitty shifted", tcell.NewEventKey(tcell.KeyRune, 'p', tcell.ModMeta|tcell.ModShift), 'p', true},
		{"shifted rune", tcell.NewEventKey(tcell.KeyRune, 'P', tcell.ModMeta), 'p', true},
		{"shifted rune + flag", tcell.NewEventKey(tcell.KeyRune, 'P', tcell.ModMeta|tcell.ModShift), 'p', true},
		{"punctuation", tcell.NewEventKey(tcell.KeyRune, '/', tcell.ModMeta), '/', false},
	}
	for _, tc := range cases {
		r, shift := metaChord(tc.ev)
		if r != tc.wantRune || shift != tc.wantShift {
			t.Errorf("%s: metaChord = (%q, %v), want (%q, %v)", tc.name, r, shift, tc.wantRune, tc.wantShift)
		}
	}
}

// The host sniff, one emulator per marker. Each of these is a terminal
// that reports Command as kitty's super bit; Terminal.app and iTerm2 are
// not (iTerm2 deliberately — see metaAccelArmed).
func TestMetaKittyHostDetection(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"kitty by TERM", map[string]string{"TERM": "xterm-kitty"}, true},
		{"kitty by window id", map[string]string{"TERM": "xterm-256color", "KITTY_WINDOW_ID": "3"}, true},
		{"ghostty by TERM", map[string]string{"TERM": "xterm-ghostty"}, true},
		{"ghostty by program", map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "ghostty"}, true},
		{"wezterm", map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "WezTerm"}, true},
		{"apple terminal", map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "Apple_Terminal"}, false},
		{"iterm2", map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "iTerm.app"}, false},
		{"bare tmux", map[string]string{"TERM": "screen-256color"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"TERM", "TERM_PROGRAM", "KITTY_WINDOW_ID", "GHOSTTY_RESOURCES_DIR", "WEZTERM_PANE"} {
				t.Setenv(k, tc.env[k])
			}
			if got := metaKittyHost(); got != tc.want {
				t.Fatalf("metaKittyHost() = %v, want %v", got, tc.want)
			}
		})
	}
}

// Tier 1 arms the layer on its own, even in a host whose env says
// nothing: inside cats the wire is the kitty protocol by construction,
// and the chords go live the day cats' front end stops holding them
// back (see the file comment). A gate that waited for that day would
// need a ced release to open it.
func TestMetaAccelArmedByTier1(t *testing.T) {
	disarmMetaHost(t)
	a := newTestApp(t, t.TempDir())
	if a.metaAccelArmed() {
		t.Fatal("precondition: a plain terminal must not arm the layer")
	}

	withCtlSpy(t, a)

	if !a.metaAccelArmed() {
		t.Fatal("Tier 1 should arm the ⌘ layer")
	}
}

// metaArrowEv builds the event a kitty-protocol host sends for ⌘←/⌘→.
// Arrows keep their legacy CSI spelling under the protocol (`CSI 1;9D`),
// which tcell's ss3 branch decodes to an arrow Key carrying ModMeta —
// so unlike metaKeyEv there is no rune, and no both-encodings question.
func metaArrowEv(k tcell.Key, shift bool) *tcell.EventKey {
	mods := tcell.ModMeta
	if shift {
		mods |= tcell.ModShift
	}
	return tcell.NewEventKey(k, 0, mods)
}

// metaLineTab opens a one-line file and parks the caret in the middle of
// it, which is the only starting position from which both halves of the
// chord can be seen to have moved.
func metaLineTab(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte("hello world"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.activeTabPtr().MoveCursorTo(editor.Position{Line: 0, Col: 5}, false)
	return a
}

// ⌘→ is end of line and ⌘← is start — the macOS spelling of End/Home,
// which is the pair a hand trained on any other editor reaches for.
func TestMetaLineMotionArrows(t *testing.T) {
	armMetaHost(t)
	a := metaLineTab(t)

	a.handleKey(metaArrowEv(tcell.KeyRight, false))
	if got := a.activeTabPtr().Cursor.Col; got != 11 {
		t.Fatalf("Cmd+Right left the caret at col %d, want 11 (end of line)", got)
	}

	a.handleKey(metaArrowEv(tcell.KeyLeft, false))
	if got := a.activeTabPtr().Cursor.Col; got != 0 {
		t.Fatalf("Cmd+Left left the caret at col %d, want 0 (start of line)", got)
	}
}

// Shift rides along for free — extend is already read off ModShift — so
// ⌘⇧→ selects to the end of the line rather than merely landing there.
// Worth pinning because the chord reaches MoveLineEnd through a branch
// that could just as easily have dropped the flag.
func TestMetaLineMotionExtendsSelection(t *testing.T) {
	armMetaHost(t)
	a := metaLineTab(t)

	a.handleKey(metaArrowEv(tcell.KeyRight, true))

	tab := a.activeTabPtr()
	if tab.Anchor.Col != 5 || tab.Cursor.Col != 11 {
		t.Fatalf("Cmd+Shift+Right selected %d..%d, want 5..11",
			tab.Anchor.Col, tab.Cursor.Col)
	}
}

// ⌘⇧← is the other half: select back to the start of the line, the
// anchor staying where the caret was. Arrives as `CSI 1;10D` (super +
// shift) from a kitty-protocol host — cats hands it down verbatim to a
// kitty pane rather than translating it the way it turns ⌘← into Home.
func TestMetaLineMotionExtendsSelectionLeft(t *testing.T) {
	armMetaHost(t)
	a := metaLineTab(t)

	a.handleKey(metaArrowEv(tcell.KeyLeft, true))

	tab := a.activeTabPtr()
	if tab.Anchor.Col != 5 || tab.Cursor.Col != 0 {
		t.Fatalf("Cmd+Shift+Left selected %d..%d, want 5..0",
			tab.Anchor.Col, tab.Cursor.Col)
	}
}

// Outside a host known to report Command distinctly the chord is not
// ours, and the arrow does what a bare arrow does. That is the whole
// point of the gate: a terminal folding Option into Meta must not turn
// a reflex Option+Left into a jump to column 0.
func TestMetaLineMotionSilentOnUnknownHost(t *testing.T) {
	disarmMetaHost(t)
	a := metaLineTab(t)

	a.handleKey(metaArrowEv(tcell.KeyRight, false))

	if got := a.activeTabPtr().Cursor.Col; got != 6 {
		t.Fatalf("Cmd+Right moved to col %d on an untrusted host, want 6 "+
			"(a plain one-column step)", got)
	}
}

// Alt+Left is nav history and must stay that way: the two chords sit one
// modifier bit apart, and a metaLineMotion that tested for "any
// modifier" would silently eat the older binding.
func TestMetaLineMotionDoesNotShadowNavHistory(t *testing.T) {
	armMetaHost(t)
	a := metaLineTab(t)

	a.handleKey(tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModAlt))

	if got := a.activeTabPtr().Cursor.Col; got != 5 {
		t.Fatalf("Alt+Left moved the caret to col %d — it is nav history, "+
			"not a line motion", got)
	}
}

// ⌘[ / ⌘] walk the navigation history. The pair earns its place on this
// layer more than any other row: Esc-[ and Esc-] can never be bound at
// all (CSI and OSC introducers — the terminal eats them), so these
// keycaps are reachable ONLY here, while the verbs themselves keep
// Esc-o/O and the ≡ rows as their guaranteed paths.
func TestMetaAccelNavigatesHistory(t *testing.T) {
	armMetaHost(t)
	dir := t.TempDir()
	paths := seedNavFiles(t, dir, 2)
	a := newTestApp(t, dir)
	a.openFile(paths[0])
	a.openFile(paths[1])

	a.handleKey(metaKeyEv('[', false))
	if got := a.activeTabPtr().Path; got != paths[0] {
		t.Fatalf("Cmd+[ landed on %s, want %s (go back)", got, paths[0])
	}

	a.handleKey(metaKeyEv(']', false))
	if got := a.activeTabPtr().Path; got != paths[1] {
		t.Fatalf("Cmd+] landed on %s, want %s (go forward)", got, paths[1])
	}
}

// The same chord on an untrusted host must do nothing — a terminal that
// folds Option into Meta would otherwise turn Option+[ into a file jump.
func TestMetaAccelNavIsGated(t *testing.T) {
	disarmMetaHost(t)
	dir := t.TempDir()
	paths := seedNavFiles(t, dir, 2)
	a := newTestApp(t, dir)
	a.openFile(paths[0])
	a.openFile(paths[1])

	a.handleKey(metaKeyEv('[', false))

	if got := a.activeTabPtr().Path; got != paths[1] {
		t.Fatalf("Cmd+[ navigated on an untrusted host (now on %s)", got)
	}
}

// metaFileTab opens a three-line file with the caret mid-file, so that
// both ⌘↑ and ⌘↓ have somewhere to go in BOTH axes — a chord that only
// changed the line (keeping the column) would be caught by the column
// checks.
func metaFileTab(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte("first line\nmiddle line\nlast"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.activeTabPtr().MoveCursorTo(editor.Position{Line: 1, Col: 3}, false)
	return a
}

// ⌘↑ is the top of the file and ⌘↓ the end of it — line AND column, the
// way every Mac text view answers the chord.
func TestMetaFileMotionArrows(t *testing.T) {
	armMetaHost(t)
	a := metaFileTab(t)

	a.handleKey(metaArrowEv(tcell.KeyUp, false))
	if got := a.activeTabPtr().Cursor; got != (editor.Position{}) {
		t.Fatalf("Cmd+Up left the caret at %+v, want 0:0 (top of file)", got)
	}

	a.handleKey(metaArrowEv(tcell.KeyDown, false))
	if got, want := a.activeTabPtr().Cursor, (editor.Position{Line: 2, Col: 4}); got != want {
		t.Fatalf("Cmd+Down left the caret at %+v, want %+v (end of file)", got, want)
	}
}

// ⌘⇧↑ selects from the caret to the top rather than merely landing there:
// the anchor stays where the caret was.
func TestMetaFileMotionExtendsSelection(t *testing.T) {
	armMetaHost(t)
	a := metaFileTab(t)

	a.handleKey(metaArrowEv(tcell.KeyUp, true))

	tab := a.activeTabPtr()
	if tab.Anchor != (editor.Position{Line: 1, Col: 3}) || tab.Cursor != (editor.Position{}) {
		t.Fatalf("Cmd+Shift+Up selected %+v..%+v, want 1:3..0:0", tab.Anchor, tab.Cursor)
	}
}

// The chord is a jump, so secondary carets are dropped — leaving them
// behind would let the next keystroke edit lines the user scrolled away
// from.
func TestMetaFileMotionDropsCarets(t *testing.T) {
	armMetaHost(t)
	a := metaFileTab(t)
	tab := a.activeTabPtr()
	tab.AddCaretAt(editor.Position{Line: 2, Col: 1})

	a.handleKey(metaArrowEv(tcell.KeyUp, false))

	if len(tab.Carets) != 0 {
		t.Fatalf("Cmd+Up kept %d secondary carets, want none", len(tab.Carets))
	}
}

// On an untrusted host ⌘↑ is not ours and steps one line like a bare Up.
func TestMetaFileMotionSilentOnUnknownHost(t *testing.T) {
	disarmMetaHost(t)
	a := metaFileTab(t)

	a.handleKey(metaArrowEv(tcell.KeyUp, false))

	if got := a.activeTabPtr().Cursor.Line; got != 0 {
		t.Fatalf("Cmd+Up on an untrusted host landed on line %d, want 0 "+
			"(a plain one-line step)", got)
	}
	if got := a.activeTabPtr().Cursor.Col; got != 3 {
		t.Fatalf("Cmd+Up on an untrusted host moved to col %d, want 3 "+
			"(the plain step keeps the column)", got)
	}
}

// Alt+Up is move-line and must stay that way on an armed host: the meta
// branch runs first in that case, and testing for "any modifier" there
// would swallow the older binding.
func TestMetaFileMotionDoesNotShadowMoveLine(t *testing.T) {
	armMetaHost(t)
	a := metaFileTab(t)

	a.handleKey(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModAlt))

	if got := a.activeTabPtr().Buffer.Lines[0]; got != "middle line" {
		t.Fatalf("Alt+Up left line 0 as %q, want the middle line moved up", got)
	}
}

// metaChordSpelling is how the README writes a table chord: ⌘, then ⇧
// for a shifted one, then the keycap upper-cased (⌘⇧P, ⌘/, ⌘[).
func metaChordSpelling(m metaAccel) string {
	s := "⌘"
	if m.shift {
		s += "⇧"
	}
	return s + strings.ToUpper(string(m.key))
}

// metaChordsOutsideTable are the ⌘ chords ced answers WITHOUT a metaAccels
// row — the arrows dispatch from the editing switch (metaLineMotion), and
// ⌘C / ⌘V / ⌘Z from handleKey, because each is context-sensitive. The
// README lists them in the same table; this set is what lets the pin
// below tell them from a stale row.
var metaChordsOutsideTable = map[string]bool{
	"⌘←": true, "⌘→": true, "⌘↑": true, "⌘↓": true,
	"⌘C": true, "⌘V": true, "⌘Z": true,
}

// TestREADME_CommandKeyTableListsEveryChord pins README.md's
// "#### Command-key accelerators" table to metaAccels, both ways (N-110):
// every table chord has a row whose Action is the entry's label and
// whose "Same as" names the other door (the never-the-only-path rule,
// stated where a reader sees it); every chord the README names is a
// table entry or one of the few dispatched outside it.
func TestREADME_CommandKeyTableListsEveryChord(t *testing.T) {
	doc, err := readme.LoadRepo()
	if err != nil {
		t.Fatalf("load README: %v", err)
	}
	sec, ok := doc.Section(4, "Command-key accelerators")
	if !ok {
		t.Fatal(`README has no "#### Command-key accelerators" section`)
	}
	tables := sec.Tables()
	if len(tables) != 1 {
		t.Fatalf("README line %d: the ⌘ section has %d tables, want 1", sec.Line, len(tables))
	}
	table := map[string]metaAccel{}
	for _, m := range metaAccels() {
		table[metaChordSpelling(m)] = m
		if metaChordsOutsideTable[metaChordSpelling(m)] {
			t.Errorf("%s is in metaAccels AND listed as dispatched outside it", metaChordSpelling(m))
		}
	}
	listed := map[string]bool{}
	for _, r := range tables[0].Rows {
		chords := readme.CodeSpans(r.Cell(0))
		if len(chords) == 0 {
			t.Errorf("README line %d: Chord cell %q names no chord in backticks", r.Line, r.Cell(0))
		}
		if strings.TrimSpace(r.Cell(2)) == "" {
			t.Errorf("README line %d: %q names no other door (Same as)", r.Line, r.Cell(0))
		}
		for _, c := range chords {
			listed[c] = true
			m, inTable := table[c]
			switch {
			case inTable && r.Cell(1) != m.label:
				t.Errorf("README line %d: %s Action = %q, want %q (its metaAccels label)", r.Line, c, r.Cell(1), m.label)
			case !inTable && !metaChordsOutsideTable[c]:
				t.Errorf("README line %d: %s is no ⌘ chord ced answers (removed or rebound?)", r.Line, c)
			}
		}
	}
	for c := range table {
		if !listed[c] {
			t.Errorf("metaAccels binds %s (%s), but the README table has no row for it", c, table[c].label)
		}
	}
	for c := range metaChordsOutsideTable {
		if !listed[c] {
			t.Errorf("ced answers %s outside metaAccels, but the README table has no row for it", c)
		}
	}
}
