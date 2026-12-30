// =============================================================================
// File: internal/editor/syntax_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// syntaxTab builds a tab over content, gives it a real highlighted grid,
// and parks the cursor at the origin — the shared fixture for the settle
// tests, which all need a grid to defer against. The grid goes in the way
// a lex's does (installClasses), so it carries the record of the text it
// describes that the realign (N-149) diffs against.
func syntaxTab(t *testing.T, name, content string) *Tab {
	t.Helper()
	tab := &Tab{Doc: &Doc{Path: name, Buffer: NewBuffer(content), StyleStale: true}}
	tab.initUndo()
	tab.installClasses(HighlightClasses(name, content))
	return tab
}

// TestSyntaxDefer_TypingDoesNotRelexPerKeystroke is the whole point of
// the settle policy: an intra-line edit leaves the grid stale but still
// paintable, so Render skips the O(file) Chroma pass while the user is
// mid-burst.
func TestSyntaxDefer_TypingDoesNotRelexPerKeystroke(t *testing.T) {
	tab := syntaxTab(t, "x.go", "package main\n\nfunc main() {}\n")
	tab.Cursor = Position{Line: 2, Col: 5}
	tab.Anchor = tab.Cursor

	tab.InsertRune('X')
	if !tab.StyleStale {
		t.Fatal("an edit must mark the grid stale")
	}
	if tab.needsRelex() {
		t.Fatal("a fresh intra-line edit must defer the re-lex, not demand one")
	}

	// Once the buffer has been quiet for the settle window, it comes due.
	tab.lastEditAt = time.Now().Add(-2 * SyntaxSettle)
	if !tab.needsRelex() {
		t.Fatal("re-lex must come due after the settle window elapses")
	}
}

// TestSyntaxDefer_StructuralEditRelexesNow pins the boundary the deferral
// stops at. An edit no row patch covers (undo, line ops, a comment
// toggle) would leave the grid's rows misaligned with the buffer's,
// which repaints everything below the edit in the wrong colors — so it
// re-lexes immediately. (Enter, a multi-line paste and a line join DO
// have patches since N-128: TestSyntaxPatch_LineSplitsAndJoinsDefer.)
func TestSyntaxDefer_StructuralEditRelexesNow(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Tab)
	}{
		{"undo", func(tb *Tab) { tb.InsertRune('X'); tb.Undo() }},
		{"line duplicate", func(tb *Tab) { tb.DuplicateLines() }},
		{"comment toggle", func(tb *Tab) { tb.ToggleLineComment() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tab := syntaxTab(t, "x.go", "package main\n\nfunc main() {}\n")
			tab.Cursor = Position{Line: 2, Col: 5}
			tab.Anchor = tab.Cursor

			tc.edit(tab)
			if !tab.needsRelex() {
				t.Fatalf("%s must force an immediate re-lex", tc.name)
			}
			if tab.styleDefer {
				t.Fatalf("%s must clear the defer flag", tc.name)
			}
		})
	}
}

// TestSyntaxPatch_InsertKeepsTailAligned covers the artifact the patch
// exists to prevent: without it, everything to the right of the caret
// would wear its neighbour's color for the length of the settle window.
// The inserted rune inherits the style to its left; the tail is untouched.
func TestSyntaxPatch_InsertKeepsTailAligned(t *testing.T) {
	tab := syntaxTab(t, "x.go", `x := "hello world"`)
	before := append([]SynClass(nil), tab.Classes[0]...)
	tab.Cursor = Position{Line: 0, Col: 7} // inside the string literal
	tab.Anchor = tab.Cursor

	tab.InsertRune('Z')

	row := tab.Classes[0]
	if len(row) != len(before)+1 {
		t.Fatalf("row should grow by one style: got %d want %d", len(row), len(before)+1)
	}
	if row[7] != before[6] {
		t.Fatal("an inserted rune must inherit the style of its left neighbour")
	}
	for i := 8; i < len(row); i++ {
		if row[i] != before[i-1] {
			t.Fatalf("tail style at %d shifted; the patch failed to keep it aligned", i)
		}
	}
}

// TestSyntaxPatch_DeleteKeepsTailAligned is the delete-side twin.
func TestSyntaxPatch_DeleteKeepsTailAligned(t *testing.T) {
	tab := syntaxTab(t, "x.go", `x := "hello world"`)
	before := append([]SynClass(nil), tab.Classes[0]...)
	tab.Cursor = Position{Line: 0, Col: 8}
	tab.Anchor = tab.Cursor

	tab.Backspace()

	row := tab.Classes[0]
	if len(row) != len(before)-1 {
		t.Fatalf("row should shrink by one style: got %d want %d", len(row), len(before)-1)
	}
	for i := 7; i < len(row); i++ {
		if row[i] != before[i+1] {
			t.Fatalf("tail style at %d shifted after delete", i)
		}
	}
}

// TestSyntaxPatch_SelectionDeleteOnOneLine pins that a selection delete
// within a single line stays on the cheap path — it's the common
// select-a-word-and-retype gesture, which would otherwise re-lex twice
// (once for the delete, once for the first replacement rune).
func TestSyntaxPatch_SelectionDeleteOnOneLine(t *testing.T) {
	tab := syntaxTab(t, "x.go", "alpha bravo charlie")
	tab.Anchor = Position{Line: 0, Col: 6}
	tab.Cursor = Position{Line: 0, Col: 11}

	tab.DeleteSelection()

	if tab.Buffer.Lines[0] != "alpha  charlie" {
		t.Fatalf("unexpected buffer: %q", tab.Buffer.Lines[0])
	}
	if tab.needsRelex() {
		t.Fatal("a single-line selection delete should defer, not force")
	}
	if got, want := len(tab.Classes[0]), len("alpha  charlie"); got != want {
		t.Fatalf("style row out of step with the line: got %d want %d", got, want)
	}
}

// TestSyntaxPatch_BackwardSelectionDelete guards the ordering: a
// selection dragged right-to-left arrives with Anchor after Cursor, and
// an unordered range would compute a negative width and silently throw
// the grid away.
func TestSyntaxPatch_BackwardSelectionDelete(t *testing.T) {
	tab := syntaxTab(t, "x.go", "alpha bravo charlie")
	tab.Anchor = Position{Line: 0, Col: 11}
	tab.Cursor = Position{Line: 0, Col: 6}

	tab.DeleteSelection()

	if tab.needsRelex() {
		t.Fatal("a backward single-line selection delete should still defer")
	}
	if got, want := len(tab.Classes[0]), len("alpha  charlie"); got != want {
		t.Fatalf("style row out of step with the line: got %d want %d", got, want)
	}
}

// TestSyntaxOff_LargeFileNeverHighlights pins the size threshold: past
// MaxHighlightBytes the tab opens with highlighting off and never asks
// for a re-lex, however much it is edited.
func TestSyntaxOff_LargeFileNeverHighlights(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.go")
	big := strings.Repeat("// filler line to push this file over the limit\n", (MaxHighlightBytes/47)+64)
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}

	tab, err := NewTab(path)
	if err != nil {
		t.Fatal(err)
	}
	if !tab.SyntaxOff {
		t.Fatalf("a %d-byte file must open with highlighting off", len(big))
	}
	tab.InsertRune('x')
	if tab.needsRelex() {
		t.Fatal("a syntax-off tab must never re-lex")
	}
	if tab.SyntaxSettleWait() != 0 {
		t.Fatal("a syntax-off tab must never ask the app for a settle timer")
	}
}

// TestSyntaxSettleWait_OnlyWhileDeferred pins the timer contract the app
// side depends on: a wake-up is requested only while a deferred re-lex is
// genuinely waiting on the clock. Anything else returns zero, because an
// event-driven loop must not hold timers it has no use for.
func TestSyntaxSettleWait_OnlyWhileDeferred(t *testing.T) {
	tab := syntaxTab(t, "x.go", "package main\n")
	if got := tab.SyntaxSettleWait(); got != 0 {
		t.Fatalf("a clean tab must want no timer, got %v", got)
	}

	tab.InsertRune('X')
	if got := tab.SyntaxSettleWait(); got <= 0 || got > SyntaxSettle {
		t.Fatalf("a fresh edit should want a wake-up inside the settle window, got %v", got)
	}

	// Already due: the redraw that follows this dispatch will re-lex, so
	// arming a timer for it would be a wasted wake-up.
	tab.lastEditAt = time.Now().Add(-2 * SyntaxSettle)
	if got := tab.SyntaxSettleWait(); got != 0 {
		t.Fatalf("an already-due re-lex needs no timer, got %v", got)
	}

	tab.InvalidateStyles()
	if got := tab.SyntaxSettleWait(); got != 0 {
		t.Fatalf("an invalidated grid re-lexes on the next render, got %v", got)
	}
}

// TestSyntaxDefer_RenderPaintsPatchedGrid is the end-to-end check: a
// character typed mid-burst renders in the color of what it was typed
// into, straight from the patched grid, with no re-lex in between.
func TestSyntaxDefer_RenderPaintsPatchedGrid(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	scr.SetSize(60, 6)

	th := theme.Default()
	tab := syntaxTab(t, "x.go", "x := \"hello\"\n")
	tab.Cursor = Position{Line: 0, Col: 9} // inside the string
	tab.Anchor = tab.Cursor
	tab.InsertRune('Z')
	if tab.needsRelex() {
		t.Fatal("precondition: the edit should be deferred")
	}
	tab.Render(scr, th, 0, 0, 60, 5)
	scr.Show()

	// The typed rune must carry the string literal's color, not the
	// editor's plain foreground.
	cells, _, _ := scr.GetContents()
	const contentX = gutterWidth + 1
	got := cells[contentX+9]
	if got.Runes[0] != 'Z' {
		t.Fatalf("expected the typed rune at the caret, got %q", got.Runes[0])
	}
	// Compared against the neighbour actually on screen rather than a
	// theme constant: the contract is "inherits the color of what it was
	// typed into", and pinning a literal color would just re-assert
	// Chroma's classification of the fixture.
	fg, _, _ := got.Style.Decompose()
	neighbourFG, _, _ := cells[contentX+8].Style.Decompose()
	if fg != neighbourFG {
		t.Fatalf("typed rune should inherit its left neighbour's color %v, got %v", neighbourFG, fg)
	}
	if plain, _, _ := cells[contentX].Style.Decompose(); fg == plain {
		t.Fatal("fixture is not actually highlighted — the assertion above proves nothing")
	}
	if !tab.StyleStale {
		t.Fatal("render must not have consumed the staleness before the settle window")
	}
}

// TestSyntaxPatch_LineSplitsAndJoinsDefer is N-128's part (a): Enter, a
// multi-line paste and a line join patch the grid's ROWS and defer like
// typing, instead of forcing a whole-file re-lex on the next frame. The
// grid stays one row per line, each row as long as its line, and the
// classes around the edit stay where they were.
func TestSyntaxPatch_LineSplitsAndJoinsDefer(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Tab)
	}{
		{"newline", func(tb *Tab) { tb.InsertString("\n") }},
		{"multi-line paste", func(tb *Tab) { tb.InsertString("a\nbb\nccc") }},
		{"join lines", func(tb *Tab) {
			tb.Cursor = Position{Line: 2, Col: 0}
			tb.Anchor = tb.Cursor
			tb.Backspace()
		}},
		{"multi-line selection delete", func(tb *Tab) {
			tb.Anchor = Position{Line: 0, Col: 3}
			tb.Cursor = Position{Line: 2, Col: 5}
			tb.DeleteSelection()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tab := syntaxTab(t, "x.go", "package main\n\nfunc main() { s := \"str\" }\n")
			tab.Cursor = Position{Line: 2, Col: 5}
			tab.Anchor = tab.Cursor
			kwBefore := tab.Classes[0][0] // `package`

			tc.edit(tab)
			if tab.needsRelex() || !tab.styleDefer {
				t.Fatalf("%s must defer (patch), not force a re-lex", tc.name)
			}
			if len(tab.Classes) != tab.Buffer.LineCount() {
				t.Fatalf("%s: %d grid rows for %d lines", tc.name, len(tab.Classes), tab.Buffer.LineCount())
			}
			for i, ln := range tab.Buffer.Lines {
				if len(tab.Classes[i]) != len([]rune(ln)) {
					t.Fatalf("%s: row %d holds %d classes for %q", tc.name, i, len(tab.Classes[i]), ln)
				}
			}
			if tc.name != "multi-line selection delete" && tab.Classes[0][0] != kwBefore {
				t.Errorf("%s: the untouched first line lost its classes", tc.name)
			}
		})
	}
}

// TestSyntaxPatch_SplitKeepsTheTailsClasses: Enter in front of a string
// literal carries the literal's classes down to the new line intact.
func TestSyntaxPatch_SplitKeepsTheTailsClasses(t *testing.T) {
	tab := syntaxTab(t, "x.go", `x := "hello"`)
	strCol := 5 // the opening quote
	want := append([]SynClass(nil), tab.Classes[0][strCol:]...)
	tab.Cursor = Position{Line: 0, Col: strCol}
	tab.Anchor = tab.Cursor
	tab.InsertString("\n")
	if got := tab.Classes[1]; string(classBytes(got)) != string(classBytes(want)) {
		t.Errorf("tail classes %v, want %v", got, want)
	}
}

// classBytes turns a class row into bytes for comparison.
func classBytes(r []SynClass) []byte {
	b := make([]byte, len(r))
	for i, c := range r {
		b[i] = byte(c)
	}
	return b
}

// TestAsyncLex_BigBufferIsLexedOffTheLoop is N-128's part (b) at the
// editor's seam: over InlineLexBytes, Render no longer lexes; the app
// takes the work with BeginAsyncLex (one at a time) and AdoptClasses
// installs the answer only for the revision it was computed from.
func TestAsyncLex_BigBufferIsLexedOffTheLoop(t *testing.T) {
	old := InlineLexBytes
	InlineLexBytes = 16
	t.Cleanup(func() { InlineLexBytes = old })

	tab := &Tab{Doc: &Doc{Path: "x.go", Buffer: NewBuffer("package main\n\nfunc main() {}\n"), StyleStale: true}}
	tab.initUndo()
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	tab.Render(scr, theme.Default(), 0, 0, 40, 10)
	if tab.Classes != nil || !tab.StyleStale {
		t.Fatal("Render lexed a buffer over InlineLexBytes")
	}

	path, src, rev, ok := tab.BeginAsyncLex()
	if !ok || path != "x.go" || src != tab.Buffer.String() || rev != tab.EditRev {
		t.Fatalf("BeginAsyncLex = %q %q %d %v", path, src, rev, ok)
	}
	if _, _, _, again := tab.BeginAsyncLex(); again {
		t.Fatal("a second lex started while one was out")
	}

	// The buffer moved while the lex ran: its answer is for old text.
	tab.InsertRune('x')
	if tab.AdoptClasses(rev, HighlightClasses(path, src), 0) {
		t.Fatal("a stale lex was adopted")
	}
	_, src, rev, ok = tab.BeginAsyncLex()
	if !ok {
		t.Fatal("no new lex offered after the stale one")
	}
	if !tab.AdoptClasses(rev, HighlightClasses("x.go", src), 0) || tab.StyleStale || tab.Classes == nil {
		t.Fatal("a current lex was not adopted")
	}
}

// TestLexThrottle_HoldsTheNextOffLoopLexBack is N-150's bound. After an
// off-loop lex that took d, the tab's next one may not start until
// lexBackoff×d after it landed, and SyntaxSettleWait reports that hold so
// the app's timer comes back for it. A STALE answer starts the hold too,
// because its CPU was spent all the same. Once the hold has passed, the
// lex goes. The cost is handed in, so nothing here depends on how fast
// this machine lexes.
func TestLexThrottle_HoldsTheNextOffLoopLexBack(t *testing.T) {
	old := InlineLexBytes
	InlineLexBytes = 16
	t.Cleanup(func() { InlineLexBytes = old })
	// Long enough that no scheduler stall inside the test can run the
	// hold out by accident.
	const took = time.Minute

	tab := &Tab{Doc: &Doc{Path: "x.go", Buffer: NewBuffer("package main\n\nfunc main() {}\n"), StyleStale: true}}
	tab.initUndo()

	// No cost on record yet, so a first open's lex starts at once.
	path, src, rev, ok := tab.BeginAsyncLex()
	if !ok {
		t.Fatal("the first off-loop lex was held back")
	}
	if !tab.AdoptClasses(rev, HighlightClasses(path, src), took) {
		t.Fatal("a current lex was not adopted")
	}

	// An unpatched edit is due at once, but the throttle holds it, and the
	// wait it reports is the hold's remainder.
	tab.InvalidateStyles()
	if _, _, _, ok := tab.BeginAsyncLex(); ok {
		t.Fatal("a lex started inside the throttle's hold")
	}
	if w := tab.SyntaxSettleWait(); w <= 0 || w > lexBackoff*took {
		t.Fatalf("SyntaxSettleWait = %v, want the hold (0, %v]", w, lexBackoff*took)
	}

	// The hold has run out: no wait left, and the lex goes.
	tab.lexLanded = time.Now().Add(-lexBackoff*took - time.Second)
	if w := tab.SyntaxSettleWait(); w != 0 {
		t.Fatalf("SyntaxSettleWait = %v after the hold ran out", w)
	}
	path, src, rev, ok = tab.BeginAsyncLex()
	if !ok {
		t.Fatal("the lex was still held after its hold ran out")
	}

	// The buffer moves under the running lex. Its answer is dropped and
	// still holds the next one back.
	tab.InsertRune('x')
	if tab.AdoptClasses(rev, HighlightClasses(path, src), took) {
		t.Fatal("a stale lex was adopted")
	}
	tab.lastEditAt = time.Now().Add(-2 * SyntaxSettle) // only the hold is left
	if _, _, _, ok := tab.BeginAsyncLex(); ok {
		t.Fatal("a stale answer's cost did not hold the next lex back")
	}
	if w := tab.SyntaxSettleWait(); w <= 0 {
		t.Fatal("the hold after a stale answer asked for no wake-up")
	}
}

// TestLexThrottle_SettleAndHoldTheLaterWins pins how the two clocks
// combine. A typing pause on a big file waits for whichever of the
// settle window and the throttle's hold ends LATER, so a long hold is
// never cut short by a short settle, and a fresh edit's settle is never
// cut short by a hold that is about to end.
func TestLexThrottle_SettleAndHoldTheLaterWins(t *testing.T) {
	old := InlineLexBytes
	InlineLexBytes = 16
	t.Cleanup(func() { InlineLexBytes = old })

	tab := syntaxTab(t, "x.go", "package main\n\nfunc main() {}\n")
	tab.InsertRune('x') // patched: a deferred re-lex with a fresh settle window

	tab.lexCost, tab.lexLanded = time.Minute, time.Now()
	if w := tab.SyntaxSettleWait(); w <= SyntaxSettle {
		t.Fatalf("SyntaxSettleWait = %v, want the minutes-long hold", w)
	}

	tab.lexCost, tab.lexLanded = time.Millisecond, time.Now()
	if w := tab.SyntaxSettleWait(); w <= lexBackoff*time.Millisecond || w > SyntaxSettle {
		t.Fatalf("SyntaxSettleWait = %v, want the settle window (%v]", w, SyntaxSettle)
	}
}

// TestLexThrottle_InlineBufferIsNeverHeld scopes the throttle to the
// OFF-loop lex. A buffer Render lexes itself (≤ InlineLexBytes) costs a
// frame or two and re-lexes as soon as it is due, even right after a slow
// lex landed, e.g. when the file just shrank under the line. A hold there
// would leave its colours stale for nothing.
func TestLexThrottle_InlineBufferIsNeverHeld(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()

	tab := syntaxTab(t, "x.go", "package main\n")
	tab.lexCost, tab.lexLanded = time.Minute, time.Now()
	tab.InvalidateStyles()
	if w := tab.SyntaxSettleWait(); w != 0 {
		t.Fatalf("an inline-size buffer asked to wait %v", w)
	}
	tab.Render(scr, theme.Default(), 0, 0, 40, 5)
	if tab.StyleStale {
		t.Fatal("Render did not re-lex an inline-size buffer under a hold")
	}
}

// TestSyntaxOff_MegabyteFileHighlights is N-150's cap from below. A file
// past the old 512KB limit but under MaxHighlightBytes now opens WITH
// highlighting, since its lex runs off the loop and is throttled. If the
// cap drifted back down, such files would lose their colours again
// without a word.
func TestSyntaxOff_MegabyteFileHighlights(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mid.go")
	line := "// filler line to push this file past the old cap\n"
	mid := strings.Repeat(line, (1<<20)/len(line))
	if len(mid) <= 512<<10 || len(mid) > MaxHighlightBytes {
		t.Fatalf("fixture is %d bytes, want between 512KB and the cap", len(mid))
	}
	if err := os.WriteFile(path, []byte(mid), 0o644); err != nil {
		t.Fatal(err)
	}
	tab, err := NewTab(path)
	if err != nil {
		t.Fatal(err)
	}
	if tab.SyntaxOff {
		t.Fatalf("a %d-byte file opened with highlighting off", len(mid))
	}
}

// realignSrc is the realign tests' fixture: every line lexes the same
// wherever it sits (no block comment or raw string spans a line), so a
// row realigned by content must equal what a fresh lex gives that line.
const realignSrc = "package main\n\n// a comment\nfunc main() {\n\ts := \"str\"\n\t_ = s\n}\n"

// checkRealigned compares tab's grid with a fresh lex of its buffer: one
// row per line, and every row exactly the fresh one except on the lines
// named in changed — text the old grid never held whole — where nil
// (plain) or any row of one class per rune (a carried row, its middle
// plain) is fine. A row left misaligned, the N-149 artifact, differs from
// the fresh row, or is the wrong length for its line.
func checkRealigned(t *testing.T, tab *Tab, changed ...int) {
	t.Helper()
	fresh := HighlightClasses(tab.Path, tab.Buffer.String())
	if len(tab.Classes) != len(fresh) {
		t.Fatalf("%d grid rows for %d lines", len(tab.Classes), len(fresh))
	}
	for i, row := range tab.Classes {
		if slices.Contains(changed, i) {
			if row != nil && len(row) != len(fresh[i]) {
				t.Errorf("changed row %d (%q) holds %d classes for %d runes", i, tab.Buffer.Lines[i], len(row), len(fresh[i]))
			}
			continue
		}
		if !slices.Equal(row, fresh[i]) {
			t.Errorf("row %d (%q) = %v, a fresh lex says %v", i, tab.Buffer.Lines[i], row, fresh[i])
		}
	}
	if !slices.Equal(tab.classLines, tab.Buffer.Lines) {
		t.Error("the record of what the rows describe is not the buffer")
	}
}

// TestRealign_UnpatchedEditKeepsTheRowsAroundIt is N-149: an edit no row
// patch covers (undo, a line op, a multi-edit) used to leave the previous
// grid in place, so on a buffer lexed off the loop every line below an
// inserted or removed line wore its neighbour's colours until the lex
// landed. Now the grid is realigned by content: untouched lines keep
// their rows, moved and duplicated lines take theirs along, a line
// changed in place keeps the classes of what it shares with its old self
// (so undoing typing comes back exact), and only text no lex has seen is
// plain.
func TestRealign_UnpatchedEditKeepsTheRowsAroundIt(t *testing.T) {
	at := func(tb *Tab, line, col int) {
		tb.Cursor = Position{Line: line, Col: col}
		tb.Anchor = tb.Cursor
	}
	cases := []struct {
		name    string
		edit    func(*Tab)
		changed []int
	}{
		{"undo of typing", func(tb *Tab) {
			at(tb, 4, 7)
			for _, r := range "abc" {
				tb.InsertRune(r)
			}
			tb.Undo()
		}, nil},
		{"undo of Enter", func(tb *Tab) { at(tb, 3, 0); tb.InsertString("\n"); tb.Undo() }, nil},
		{"undo of a mid-line Enter", func(tb *Tab) { at(tb, 4, 3); tb.InsertString("\n"); tb.Undo() }, nil},
		{"undo of a multi-line paste", func(tb *Tab) { at(tb, 4, 1); tb.InsertString("a := 1\n\t"); tb.Undo() }, nil},
		{"undo of a deleted line", func(tb *Tab) {
			tb.Anchor = Position{Line: 2}
			tb.Cursor = Position{Line: 3}
			tb.DeleteSelection()
			tb.Undo()
		}, []int{2}}, // the restored comment: text this grid never held
		{"move line down", func(tb *Tab) { at(tb, 2, 0); tb.MoveLines(1) }, nil},
		{"move line up, twice", func(tb *Tab) { at(tb, 5, 0); tb.MoveLines(-1); tb.MoveLines(-1) }, nil},
		{"duplicate line", func(tb *Tab) { at(tb, 4, 1); tb.DuplicateLines() }, nil},
		{"duplicate a block", func(tb *Tab) {
			tb.Anchor = Position{Line: 4}
			tb.Cursor = Position{Line: 5, Col: 2}
			tb.DuplicateLines()
		}, nil},
		{"comment toggle", func(tb *Tab) { at(tb, 4, 1); tb.ToggleLineComment() }, []int{4}},
		{"multi-edit that adds a line", func(tb *Tab) {
			tb.ApplyMultiEdit([]Edit{{Start: Position{Line: 2}, End: Position{Line: 2, Col: 12}, NewText: "// one\n// two"}})
		}, []int{2, 3}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tab := syntaxTab(t, "x.go", realignSrc)
			tc.edit(tab)
			if !tab.StyleStale {
				t.Fatal("precondition: the edit must leave a re-lex due")
			}
			checkRealigned(t, tab, tc.changed...)
		})
	}
}

// TestRealign_DuplicatedRowIsNotShared: the duplicate rule gives the copy
// its source's classes, but in an array of its own — patchRowDelete edits
// a row in place, so a shared one would let a Backspace on the copy shift
// the source line's colours too.
func TestRealign_DuplicatedRowIsNotShared(t *testing.T) {
	tab := syntaxTab(t, "x.go", realignSrc)
	tab.Cursor = Position{Line: 4, Col: 1}
	tab.Anchor = tab.Cursor
	tab.DuplicateLines() // the copy is line 5, the caret on it
	source := slices.Clone(tab.Classes[4])
	tab.Cursor = Position{Line: 5, Col: 3}
	tab.Anchor = tab.Cursor
	tab.Backspace()
	if !slices.Equal(tab.Classes[4], source) {
		t.Fatalf("a Backspace on the copy changed its source's row: %v, was %v", tab.Classes[4], source)
	}
}

// TestRealign_ReloadKeepsUnchangedLinesBetweenChanges covers the patience
// half of lineHunks: a formatter's rewrite (ReloadAsEdit) adds a line near
// the top, changes one in the middle and drops one near the bottom, so
// everything between is SHIFTED and no prefix/suffix trim reaches it.
// Those lines still keep their rows; only the added and changed ones are
// plain.
func TestRealign_ReloadKeepsUnchangedLinesBetweenChanges(t *testing.T) {
	var before []string
	before = append(before, "package main", "")
	for i := range 60 {
		before = append(before, fmt.Sprintf("var v%d = \"s%d\" // c%d", i, i, i))
	}
	before = append(before, "")
	after := slices.Clone(before)
	after[40] = "var changed = 40"
	after = slices.Delete(after, 55, 56)
	after = slices.Insert(after, 5, "func added() {}")

	path := filepath.Join(t.TempDir(), "x.go")
	if err := os.WriteFile(path, []byte(strings.Join(before, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	tab, err := NewTab(path)
	if err != nil {
		t.Fatal(err)
	}
	tab.installClasses(HighlightClasses(path, tab.Buffer.String()))
	if err := os.WriteFile(path, []byte(strings.Join(after, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := tab.ReloadAsEdit(); err != nil || !changed {
		t.Fatalf("ReloadAsEdit = %v, %v", changed, err)
	}
	// The added function and the rewritten var; everything between them
	// moved down a line and must still wear its own row.
	checkRealigned(t, tab, 5, 41)
}

// TestRealign_PatchesKeepTheRecordInStep pins the other half of the
// bargain: the row patches (typing, Enter, a join, a multi-line delete,
// multi-caret typing) keep classLines describing the rows, so a realign
// after them finds only the change that is really new — here none.
func TestRealign_PatchesKeepTheRecordInStep(t *testing.T) {
	tab := syntaxTab(t, "x.go", realignSrc)
	steps := []struct {
		name string
		edit func()
	}{
		{"type", func() { tab.Cursor = Position{Line: 4, Col: 2}; tab.Anchor = tab.Cursor; tab.InsertRune('x') }},
		{"enter", func() { tab.InsertString("\n") }},
		{"multi-line paste", func() { tab.InsertString("a\nb\n") }},
		{"join", func() { tab.Cursor = Position{Line: 5}; tab.Anchor = tab.Cursor; tab.Backspace() }},
		{"multi-line delete", func() {
			tab.Anchor = Position{Line: 1}
			tab.Cursor = Position{Line: 3, Col: 1}
			tab.DeleteSelection()
		}},
		{"multi-caret typing", func() {
			tab.Cursor = Position{Line: 0, Col: 0}
			tab.Anchor = tab.Cursor
			tab.AddCaretAt(Position{Line: 2, Col: 0})
			tab.InsertRune('z')
			tab.Carets = nil
		}},
	}
	for _, st := range steps {
		st.edit()
		if !slices.Equal(tab.classLines, tab.Buffer.Lines) || len(tab.Classes) != len(tab.classLines) {
			t.Fatalf("after %s the record drifted from the buffer:\n%q\n%q", st.name, tab.classLines, tab.Buffer.Lines)
		}
	}
	grid := tab.Classes
	tab.InvalidateStyles()
	if &tab.Classes[0] != &grid[0] {
		t.Error("a realign with nothing to move rebuilt the grid")
	}
}

// TestRealign_NoRecordLeavesTheGrid is the failure side: a grid installed
// without a record of its text (set by hand), or one whose record a patch
// had to drop because it no longer fit, is left exactly as it was — there
// is nothing to align against, and guessing would paint rows on the wrong
// lines with confidence.
func TestRealign_NoRecordLeavesTheGrid(t *testing.T) {
	t.Run("set by hand", func(t *testing.T) {
		tab := &Tab{Doc: &Doc{Path: "x.go", Buffer: NewBuffer(realignSrc)}}
		tab.initUndo()
		tab.Classes = HighlightClasses("x.go", realignSrc)
		rows := len(tab.Classes)
		tab.DuplicateLines()
		if len(tab.Classes) != rows {
			t.Fatalf("grid went from %d to %d rows with no record to align by", rows, len(tab.Classes))
		}
	})
	t.Run("record that no longer fits", func(t *testing.T) {
		tab := syntaxTab(t, "x.go", realignSrc)
		tab.classLines = tab.classLines[:2] // out of step with the grid
		tab.Cursor = Position{Line: 3}
		tab.Anchor = tab.Cursor
		tab.InsertString("\n")
		if tab.classLines != nil {
			t.Fatalf("a record that did not fit was kept: %q", tab.classLines)
		}
		rows := len(tab.Classes)
		tab.DuplicateLines()
		if len(tab.Classes) != rows {
			t.Fatal("realigned against a dropped record")
		}
	})
}

// TestRealignedGrid_ByContent drives the row builder directly with
// one-class marker rows, so each case reads as "which old row went
// where": kept around a change, nil (0) for unseen text, taken along by a
// moved line, copied for a duplicated run.
func TestRealignedGrid_ByContent(t *testing.T) {
	old := []string{"a", "b", "c", "d"}
	rows := [][]SynClass{{1}, {2}, {3}, {4}}
	cases := []struct {
		name string
		now  []string
		want []SynClass // the marker of each row; 0 = nil
	}{
		{"unchanged", []string{"a", "b", "c", "d"}, []SynClass{1, 2, 3, 4}},
		{"line inserted", []string{"a", "x", "b", "c", "d"}, []SynClass{1, 0, 2, 3, 4}},
		{"line removed", []string{"a", "c", "d"}, []SynClass{1, 3, 4}},
		{"line changed", []string{"a", "B", "c", "d"}, []SynClass{1, 0, 3, 4}},
		{"lines swapped", []string{"a", "c", "b", "d"}, []SynClass{1, 3, 2, 4}},
		{"line moved to the top", []string{"d", "a", "b", "c"}, []SynClass{4, 1, 2, 3}},
		{"run duplicated", []string{"a", "b", "c", "b", "c", "d"}, []SynClass{1, 2, 3, 2, 3, 4}},
		{"everything new", []string{"w", "x"}, []SynClass{0, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A copy per case: a same-shape edit rewrites the rows in place.
			got := realignedGrid(slices.Clone(rows), tc.now, lineHunks(old, tc.now))
			marks := make([]SynClass, len(got))
			for i, r := range got {
				if r != nil {
					marks[i] = r[0]
				}
			}
			if !slices.Equal(marks, tc.want) {
				t.Errorf("rows %v, want %v", marks, tc.want)
			}
		})
	}
}

// TestCarriedRow_KeepsClassesWithTheirCharacters drives the in-line
// carry directly with hand-made rows: a shared front and back keep their
// classes rune for rune and the middle is plain (0); prefix and suffix may
// come from different lines (a join); nothing shared, a source row that
// isn't one class per rune, or a shared lead BYTE that isn't a shared
// character all carry nothing.
func TestCarriedRow_KeepsClassesWithTheirCharacters(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		removed  []string
		old      [][]SynClass
		pre, suf int
		want     []SynClass // nil = nothing carried
	}{
		{"typing undone", "foo()", []string{"foo(abc)"}, [][]SynClass{{1, 1, 1, 2, 3, 3, 3, 2}}, 0, 0, []SynClass{1, 1, 1, 2, 2}},
		{"typing", "aXb", []string{"ab"}, [][]SynClass{{1, 2}}, 0, 0, []SynClass{1, 0, 2}},
		{"join takes head and tail", "headtail", []string{"head", "tail"}, [][]SynClass{{1, 1, 1, 1}, {2, 2, 2, 2}}, 0, 1, []SynClass{1, 1, 1, 1, 2, 2, 2, 2}},
		{"suffix never re-claims the prefix", "aa", []string{"a"}, [][]SynClass{{3}}, 0, 0, []SynClass{3, 3}},
		{"nothing shared", "xyz", []string{"abc"}, [][]SynClass{{1, 2, 3}}, 0, 0, nil},
		{"no source", "abc", []string{"abc"}, [][]SynClass{{1, 2, 3}}, -1, 5, nil},
		{"short source row", "ab!", []string{"ab"}, [][]SynClass{{1}}, 0, 0, nil},
		{"a lead byte is not a character", "è", []string{"é"}, [][]SynClass{{1}}, 0, 0, nil},
		{"multi-byte runes", "é=è", []string{"é:è"}, [][]SynClass{{1, 2, 3}}, 0, 0, []SynClass{1, 0, 3}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := carriedRow(tc.text, tc.removed, tc.old, tc.pre, tc.suf)
			if (got == nil) != (tc.want == nil) || !slices.Equal(got, tc.want) {
				t.Errorf("carriedRow = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRowPool_HandsOutRepeatsTopDown pins the pool's order: repeated
// texts (blank lines, a lone "}") come out topmost first, each once, and
// an empty pool — a pure insertion's — answers nothing without a map.
func TestRowPool_HandsOutRepeatsTopDown(t *testing.T) {
	rows := [][]SynClass{{9}, {1}, {2}, {3}}
	p := newRowPool(rows, []undoHunk{{at: 1, removed: []string{"x", "y", "x"}}})
	for _, want := range []struct {
		text string
		mark SynClass
		ok   bool
	}{{"x", 1, true}, {"x", 3, true}, {"x", 0, false}, {"y", 2, true}, {"z", 0, false}} {
		row, ok := p.take(want.text)
		if ok != want.ok || (ok && row[0] != want.mark) {
			t.Errorf("take(%q) = %v, %v; want mark %d, %v", want.text, row, ok, want.mark, want.ok)
		}
	}
	var empty rowPool
	if _, ok := empty.take("x"); ok {
		t.Error("the empty pool handed out a row")
	}
}

// TestRealign_BigBufferFramePaintsWhatALexWould is the end-to-end check
// at the Render seam: over InlineLexBytes the frame after an Undo cannot
// lex, and it must still paint every line exactly as a freshly lexed tab
// does — before N-149 everything below the undone Enter was one row off.
func TestRealign_BigBufferFramePaintsWhatALexWould(t *testing.T) {
	old := InlineLexBytes
	InlineLexBytes = 16
	t.Cleanup(func() { InlineLexBytes = old })
	th := theme.Default()
	frame := func(tab *Tab) []tcell.SimCell {
		scr := tcell.NewSimulationScreen("UTF-8")
		if err := scr.Init(); err != nil {
			t.Fatal(err)
		}
		defer scr.Fini()
		scr.SetSize(40, 10)
		tab.Render(scr, th, 0, 0, 40, 10)
		scr.Show()
		cells, _, _ := scr.GetContents()
		return cells
	}

	tab := syntaxTab(t, "x.go", realignSrc)
	tab.Cursor = Position{Line: 3}
	tab.Anchor = tab.Cursor
	tab.InsertString("\n")
	tab.Undo()
	got := frame(tab)
	if !tab.StyleStale {
		t.Fatal("precondition: Render lexed a buffer over InlineLexBytes")
	}

	ref := syntaxTab(t, "x.go", realignSrc)
	ref.Cursor = tab.Cursor
	ref.Anchor = tab.Anchor
	want := frame(ref)
	for i := range want {
		if got[i].Style != want[i].Style || !slices.Equal(got[i].Runes, want[i].Runes) {
			t.Fatalf("cell (%d,%d) %q %v; a fresh lex paints %q %v", i%40, i/40, got[i].Runes, got[i].Style, want[i].Runes, want[i].Style)
		}
	}
}

// BenchmarkMoveLines_BigBuffer is the gesture N-149 added work to: a line
// move on a 256KB file invalidates the grid, and the realign diffs the
// grid's text against the buffer (a pointer compare per untouched line)
// and rebuilds the outer slice. Paired moves keep the buffer stable.
func BenchmarkMoveLines_BigBuffer(b *testing.B) {
	tab, _ := benchTab(b, "bench.go", benchGoSource(256))
	tab.initUndo()
	tab.Cursor = Position{Line: tab.Buffer.LineCount() / 2}
	tab.Anchor = tab.Cursor
	b.ReportAllocs()
	for b.Loop() {
		tab.MoveLines(1)
		tab.MoveLines(-1)
	}
}

// TestMoveLines_RealignStaysInPlace is the loose budget beside
// BenchmarkMoveLines_BigBuffer: a line move keeps the line count, so its
// realign rewrites the two rows in place, where a rebuilt outer grid on a
// 256KB file costs ~200KB a move (at key repeat, megabytes a second).
// Measured in bytes allocated (deterministic), not time. The moves cancel
// out, so every row must also be back where it started.
func TestMoveLines_RealignStaysInPlace(t *testing.T) {
	src := benchGoSource(256)
	tab := &Tab{Doc: &Doc{Path: "bench.go", Buffer: NewBuffer(src)}}
	tab.initUndo()
	tab.installClasses(HighlightClasses("bench.go", src))
	orig := slices.Clone(tab.Classes)
	tab.Cursor = Position{Line: tab.Buffer.LineCount() / 2}
	tab.Anchor = tab.Cursor
	tab.MoveLines(1) // warm: the undo step opens here
	tab.MoveLines(-1)

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	const moves = 20
	for range moves / 2 {
		tab.MoveLines(1)
		tab.MoveLines(-1)
	}
	runtime.ReadMemStats(&after)
	if per := (after.TotalAlloc - before.TotalAlloc) / moves; per > 32<<10 {
		t.Errorf("a line move allocated %d bytes; the budget is 32KB (a rebuilt grid is ~200KB)", per)
	}
	for i := range orig {
		if !slices.Equal(tab.Classes[i], orig[i]) {
			t.Fatalf("row %d did not come back with its line", i)
		}
	}
}
