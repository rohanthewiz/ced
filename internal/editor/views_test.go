// =============================================================================
// File: internal/editor/views_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// twoViews is a tab on text and a second view of it, each with its caret where
// a "|" stands in its own copy of the text: twoViews(t, "ab|c", "|abc").
func twoViews(t *testing.T, first, second string) (a, b *Tab) {
	t.Helper()
	text, at := cutCaret(first)
	a = newScratchTab(text)
	b = a.NewView()
	a.MoveCursorTo(at, false)
	other, at := cutCaret(second)
	if other != text {
		t.Fatalf("the two texts differ: %q, %q", text, other)
	}
	b.MoveCursorTo(at, false)
	return a, b
}

// cutCaret takes the "|" out of text and says where it was.
func cutCaret(text string) (string, Position) {
	i := strings.Index(text, "|")
	before := text[:i]
	line := strings.Count(before, "\n")
	col := len([]rune(before[strings.LastIndex(before, "\n")+1:]))
	return before + text[i+1:], Position{Line: line, Col: col}
}

// withCaret is the view's text with a "|" at its caret.
func withCaret(v *Tab) string {
	lines := slices.Clone(v.Buffer.Lines)
	r := []rune(lines[v.Cursor.Line])
	lines[v.Cursor.Line] = string(r[:v.Cursor.Col]) + "|" + string(r[v.Cursor.Col:])
	return strings.Join(lines, "\n")
}

// TestNewView_SharesTheFileNotThePlace: text, history and dirty dot are one;
// caret, scroll and find are each view's own.
func TestNewView_SharesTheFileNotThePlace(t *testing.T) {
	a := newScratchTab("one\ntwo\nthree")
	a.MoveCursorTo(Position{Line: 1, Col: 1}, false)
	a.ScrollY = 1
	a.SetSoftWrap(true)
	b := a.NewView()
	if b.Cursor != a.Cursor || b.ScrollY != 1 || !b.IsSoftWrap() {
		t.Errorf("the new view starts at %v, scroll %d, wrap %v", b.Cursor, b.ScrollY, b.IsSoftWrap())
	}
	if a.ViewCount() != 2 || b.ViewCount() != 2 {
		t.Errorf("ViewCount = %d, %d", a.ViewCount(), b.ViewCount())
	}

	b.MoveCursorTo(Position{Line: 2, Col: 5}, false)
	b.SetFindQuery("t")
	if a.Cursor != (Position{Line: 1, Col: 1}) || a.FindQuery != "" {
		t.Error("moving in one view moved the other")
	}
	b.InsertRune('!')
	if got := a.Buffer.String(); got != "one\ntwo\nthree!" || !a.Dirty {
		t.Errorf("the other view reads %q, dirty %v", got, a.Dirty)
	}
	if !a.Undo() || b.Buffer.String() != "one\ntwo\nthree" || b.Dirty {
		t.Errorf("undone in the other view: %q, dirty %v", b.Buffer.String(), b.Dirty)
	}
}

// TestNewView_SavesOnce: a save through either view cleans both and records one
// version of the file.
func TestNewView_SavesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := NewTab(path)
	if err != nil {
		t.Fatal(err)
	}
	b := a.NewView()
	a.InsertString("new ")
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if a.Dirty || a.DiskChanged(info) {
		t.Errorf("after the other view's save: dirty %v, changed %v", a.Dirty, a.DiskChanged(info))
	}
	if data, _ := os.ReadFile(path); string(data) != "new x\n" {
		t.Errorf("the file holds %q", data)
	}
}

// TestViews_CaretFollowsAnEdit: where the other view's caret ends up, one edit
// at a time. a is the view edited, b the one that follows.
func TestViews_CaretFollowsAnEdit(t *testing.T) {
	sel := func(l1, c1, l2, c2 int) func(*Tab) {
		return func(v *Tab) {
			v.MoveCursorTo(Position{l1, c1}, false)
			v.MoveCursorTo(Position{l2, c2}, true)
		}
	}
	for _, c := range []struct {
		name    string
		a, b    string
		edit    func(*Tab)
		wantB   string
		prepare func(*Tab)
	}{
		{name: "typing before it on its line", a: "|foo bar", b: "foo b|ar",
			edit: func(v *Tab) { v.InsertRune('X') }, wantB: "Xfoo b|ar"},
		{name: "typing after it on its line", a: "foo bar|", b: "foo b|ar",
			edit: func(v *Tab) { v.InsertRune('X') }, wantB: "foo b|arX"},
		{name: "typing right at it", a: "foo |bar", b: "foo |bar",
			edit: func(v *Tab) { v.InsertString("XY") }, wantB: "foo |XYbar"},
		{name: "a line added above", a: "|foo\nbar", b: "foo\nb|ar",
			edit: func(v *Tab) { v.InsertString("new\n") }, wantB: "new\nfoo\nb|ar"},
		{name: "a line added below", a: "foo\nbar|", b: "f|oo\nbar",
			edit: func(v *Tab) { v.InsertString("\nnew") }, wantB: "f|oo\nbar\nnew"},
		{name: "its line split before it", a: "foo| bar", b: "foo b|ar",
			edit: func(v *Tab) { v.InsertString("\n") }, wantB: "foo\n b|ar"},
		{name: "its line split behind it", a: "foo b|ar", b: "f|oo bar",
			edit: func(v *Tab) { v.InsertString("\n") }, wantB: "f|oo b\nar"},
		{name: "its line joined to the one above", a: "foo\n|bar", b: "foo\nba|r",
			edit: func(v *Tab) { v.Backspace() }, wantB: "fooba|r"},
		{name: "wide characters count as one", a: "|日本語", b: "日本|語",
			edit: func(v *Tab) { v.InsertRune('é') }, wantB: "é日本|語"},
		{name: "inside text that is deleted", a: "|", b: "",
			prepare: sel(0, 1, 2, 1), edit: func(v *Tab) { v.DeleteSelection() }},
		{name: "its line duplicated", a: "f|oo\nbar", b: "fo|o\nbar",
			edit: func(v *Tab) { v.DuplicateLines() }, wantB: "fo|o\nfoo\nbar"},
		{name: "its line moved down", a: "f|oo\nbar\nbaz", b: "fo|o\nbar\nbaz",
			edit: func(v *Tab) { v.MoveLines(1) }, wantB: "bar\nfo|o\nbaz"},
		{name: "a line moved past it", a: "f|oo\nbar\nbaz", b: "foo\nba|r\nbaz",
			edit: func(v *Tab) { v.MoveLines(1) }, wantB: "ba|r\nfoo\nbaz"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.prepare != nil {
				c.a, c.b, c.wantB = "|abc\ndef\nghi", "abc\nde|f\nghi", "a|hi"
			}
			a, b := twoViews(t, c.a, c.b)
			if c.prepare != nil {
				c.prepare(a)
			}
			c.edit(a)
			if got := withCaret(b); got != c.wantB {
				t.Errorf("the other view: %q, want %q", got, c.wantB)
			}
			if b.cursorMoved && !a.cursorMoved {
				t.Error("following an edit asked the view to scroll to its caret")
			}
		})
	}
}

// TestViews_BlockCommentKeepsColumns: each line of a block is followed in the
// line that replaced it, so a caret in the middle of the block stays on its
// character.
func TestViews_BlockCommentKeepsColumns(t *testing.T) {
	a, b := twoViews(t, "|one\ntwo\nthree\nfour", "one\ntw|o\nthree\nfour")
	a.Path = "x.go"
	a.MoveCursorTo(Position{Line: 2, Col: 1}, true)
	a.ToggleLineComment()
	if got := withCaret(b); got != "// one\n// tw|o\n// three\nfour" {
		t.Errorf("commented out: %q", got)
	}
	a.ToggleLineComment()
	if got := withCaret(b); got != "one\ntw|o\nthree\nfour" {
		t.Errorf("and back: %q", got)
	}
}

// TestViews_TypingOverASelectionIsOneEdit: a caret right behind the selection
// is behind what replaced it.
func TestViews_TypingOverASelectionIsOneEdit(t *testing.T) {
	for _, typed := range []func(*Tab){
		func(v *Tab) { v.InsertString("\n") },
		func(v *Tab) { v.InsertRune('\n') },
	} {
		a, b := twoViews(t, "a|bc\ndef", "abc\nd|ef")
		b.ScrollY = 1
		a.MoveCursorTo(Position{Line: 1, Col: 1}, true)
		typed(a)
		if got := withCaret(b); got != "a\n|ef" || b.ScrollY != 1 {
			t.Errorf("the other view: %q, top line %d", got, b.ScrollY)
		}
	}
}

// TestViews_DeletedLine: the caret of a deleted line is at the start of the
// line that took its place, at the end of the file when none did, and on the
// line's twin when it had one beside it.
func TestViews_DeletedLine(t *testing.T) {
	cut := func(v *Tab, line int) {
		v.SelectLine(line)
		v.DeleteSelection()
	}
	a, b := twoViews(t, "|one\ntwo\nthree", "one\ntw|o\nthree")
	cut(a, 1)
	if got := withCaret(b); got != "one\n|three" {
		t.Errorf("a line deleted: %q", got)
	}
	a, b = twoViews(t, "|one\ntwo", "one\nt|wo")
	a.MoveCursorTo(Position{Line: 0, Col: 3}, false)
	a.MoveCursorTo(Position{Line: 1, Col: 3}, true)
	a.DeleteSelection()
	if got := withCaret(b); got != "one|" {
		t.Errorf("the last line deleted: %q", got)
	}
	a, b = twoViews(t, "|one\ntwin\ntwin\nend", "one\ntwin\ntw|in\nend")
	cut(a, 1)
	if got := withCaret(b); got != "one\ntw|in\nend" {
		t.Errorf("one of two equal lines deleted: %q", got)
	}
}

// TestViews_SelectionKeepsItsText: a selection in the other view covers the text
// it covered, whichever way it was made, and text typed at its edges stays out.
func TestViews_SelectionKeepsItsText(t *testing.T) {
	for _, backwards := range []bool{false, true} {
		a, b := twoViews(t, "|one two three", "|one two three")
		from, to := Position{0, 4}, Position{0, 7}
		if backwards {
			from, to = to, from
		}
		b.MoveCursorTo(from, false)
		b.MoveCursorTo(to, true)
		for _, at := range []int{4, 0, 0} {
			a.MoveCursorTo(Position{0, at}, false)
			a.InsertString("X\n")
		}
		if got := b.SelectionText(); got != "two" {
			t.Errorf("backwards %v: selected %q after typing before it", backwards, got)
		}
		end := b.Cursor
		if backwards {
			end = b.Anchor
		}
		a.MoveCursorTo(end, false)
		a.InsertString("Y")
		if got := b.SelectionText(); got != "two" {
			t.Errorf("backwards %v: selected %q after typing right behind it", backwards, got)
		}
		a.SelectAll()
		a.DeleteSelection()
		if b.HasSelection() || b.Cursor != (Position{}) {
			t.Errorf("backwards %v: %v to %v in an empty file", backwards, b.Anchor, b.Cursor)
		}
	}
}

// TestViews_CaretsFollowAndMerge: extra carets go along, and two that an edit
// brought to one place are one.
func TestViews_CaretsFollowAndMerge(t *testing.T) {
	a, b := twoViews(t, "|one\ntwo\nthree", "|one\ntwo\nthree")
	b.AddCaretAt(Position{Line: 1, Col: 1})
	b.AddCaretAt(Position{Line: 2, Col: 2})
	a.InsertString("new\n")
	if got := fmt.Sprint(b.AllCarets()); !strings.Contains(got, "{{2 1}") || !strings.Contains(got, "{{3 2}") || b.CaretCount() != 3 {
		t.Errorf("carets after a line above: %s", got)
	}
	a.SelectAll()
	a.DeleteSelection()
	if b.CaretCount() != 1 {
		t.Errorf("%d carets in an empty file", b.CaretCount())
	}
}

// TestViews_TopLineStays: the other view goes on showing the lines it showed.
func TestViews_TopLineStays(t *testing.T) {
	a := newScratchTab(numberedLines(100))
	b := a.NewView()
	b.ScrollY = 40
	for _, line := range []int{0, 40, 60} {
		top := b.Buffer.Lines[b.ScrollY]
		a.MoveCursorTo(Position{Line: line}, false)
		a.InsertString("a\nb\n")
		if got := b.Buffer.Lines[b.ScrollY]; got != top {
			t.Errorf("two lines put in at %d: the top line is %q, was %q", line, got, top)
		}
	}
	if b.ScrollY != 44 {
		t.Errorf("ScrollY = %d, want 44", b.ScrollY)
	}
}

// TestViews_FindTintsFollow: the other view's hits stay on their text, the one
// it stood on stays the current one, and those on a changed line go.
func TestViews_FindTintsFollow(t *testing.T) {
	a, b := twoViews(t, "|cat\ndog\ncat\ncat", "|cat\ndog\ncat\ncat")
	b.SetFindQuery("cat")
	before := b.FindMatches
	b.FindNext()
	a.InsertString("new\n")
	if len(b.FindMatches) != 3 || b.FindMatches[1].Line != 3 || b.FindIndex != 1 {
		t.Errorf("hits %v, current %d", b.FindMatches, b.FindIndex)
	}
	if before[0].Line != 0 {
		t.Error("the list the app may be holding was changed in place")
	}
	a.MoveCursorTo(Position{Line: 3, Col: 3}, false)
	a.InsertRune('s')
	if len(b.FindMatches) != 2 || b.FindIndex != 1 || b.FindMatches[1].Line != 4 {
		t.Errorf("after its line changed: hits %v, current %d", b.FindMatches, b.FindIndex)
	}
}

// TestViews_UndoPutsCaretsWhereTheyBelong: a step undone or redone through one
// view leaves that view where the step happened, and the other where it was.
func TestViews_UndoPutsCaretsWhereTheyBelong(t *testing.T) {
	a, b := twoViews(t, "one|\ntwo\nthree", "one\ntwo\nth|ree")
	a.InsertRune('!') // a's step, still open
	if !b.Undo() {
		t.Fatal("nothing to undo in the other view")
	}
	if got := withCaret(b); got != "one|\ntwo\nthree" {
		t.Errorf("undo leaves the view it was asked of at %q", got)
	}
	b.MoveCursorTo(Position{Line: 2, Col: 2}, false)
	if !b.Redo() {
		t.Fatal("nothing to redo")
	}
	// Where a's typing ended, not where b's caret happened to be.
	if got := withCaret(b); got != "one!|\ntwo\nthree" {
		t.Errorf("redo leaves it at %q", got)
	}
}

// TestViews_TypingInTwoIsTwoSteps: two bursts within the coalescing window are
// one step in one view and two in two.
func TestViews_TypingInTwoIsTwoSteps(t *testing.T) {
	a, b := twoViews(t, "|one\ntwo", "one\ntwo|")
	a.InsertRune('x')
	a.InsertRune('y')
	b.InsertRune('z')
	if got := a.UndoDepth(); got != 2 {
		t.Errorf("%d steps, want 2", got)
	}
	a.Undo()
	if got := a.Buffer.String(); got != "xyone\ntwo" {
		t.Errorf("after one undo: %q", got)
	}
}

// TestCloseView_TheOtherGoesOn: closing a view leaves the file as it is, its
// history whole, and the last view paying nothing for having had company.
func TestCloseView_TheOtherGoesOn(t *testing.T) {
	a, b := twoViews(t, "one|", "|one")
	b.InsertRune('x')
	at := b.Cursor
	b.CloseView()
	if a.ViewCount() != 1 || a.views != nil || a.viewLines != nil {
		t.Errorf("%d views, %d lines kept", a.ViewCount(), len(a.viewLines))
	}
	if got := withCaret(a); got != "xone|" {
		t.Errorf("the view that is left: %q", got)
	}
	a.Undo()
	a.Redo()
	if a.Buffer.String() != "xone" || a.Cursor != at {
		t.Errorf("redo after the close: %q at %v, want %v", a.Buffer.String(), a.Cursor, at)
	}
	a.CloseView() // the only view: closing the file is the app's business
	if a.ViewCount() != 1 {
		t.Error("the last view was closed")
	}
	// Three views, one closed: the other two still follow each other.
	c, d := a.NewView(), a.NewView()
	c.CloseView()
	a.MoveCursorTo(Position{}, false)
	d.MoveCursorTo(Position{Col: 2}, false)
	a.InsertRune('y')
	if d.Cursor.Col != 3 || a.ViewCount() != 2 {
		t.Errorf("the third view is at %v, %d views", d.Cursor, a.ViewCount())
	}
}

// TestViews_ReloadsFollow: a file read again from disk, by either of the ways a
// tab does it, moves the other view like any edit.
func TestViews_ReloadsFollow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	for name, reload := range map[string]func(*Tab) error{
		"Reload":         (*Tab).Reload,
		"ReloadUndoable": (*Tab).ReloadUndoable,
		"ReloadAsEdit":   func(v *Tab) error { _, err := v.ReloadAsEdit(); return err },
	} {
		if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		a, err := NewTab(path)
		if err != nil {
			t.Fatal(err)
		}
		b := a.NewView()
		b.MoveCursorTo(Position{Line: 2, Col: 3}, false)
		if err := os.WriteFile(path, []byte("zero\none\nthree\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := reload(a); err != nil {
			t.Fatal(err)
		}
		if got := withCaret(b); got != "zero\none\nthr|ee\n" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// TestViews_RenderSideBySide: both draw the shared text and grid at their own
// place, and a lex done for one serves the other.
func TestViews_RenderSideBySide(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	scr.SetSize(80, 5)
	a := newScratchTab("package main\n" + numberedLines(50))
	a.Path = "a.go"
	b := a.NewView()
	b.ScrollY = 30
	a.InsertString("// top\n")
	a.Render(scr, theme.Default(), 0, 0, 40, 5)
	if a.StyleStale {
		t.Fatal("drawing the first view left the grid stale")
	}
	b.Render(scr, theme.Default(), 40, 0, 40, 5)
	left, right := rowString(scr, 0, 0, 40), rowString(scr, 40, 0, 40)
	if !strings.Contains(left, "// top") || !strings.Contains(right, a.Buffer.Lines[31]) {
		t.Errorf("left %q\nright %q", left, right)
	}
}

// rowString is w cells of row y from x.
func rowString(scr tcell.Screen, x, y, w int) string {
	var sb strings.Builder
	for i := 0; i < w; i++ {
		r, _, _, _ := scr.GetContent(x+i, y)
		sb.WriteRune(r)
	}
	return sb.String()
}

// numberedLines is n lines, each different from the others.
func numberedLines(n int) string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	return strings.Join(lines, "\n")
}

// TestTextChanged_IsTheOnlyBump: a mutator that bumps EditRev by hand leaves the
// file's other views on the wrong lines, so none may.
func TestTextChanged_IsTheOnlyBump(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 20 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, ln := range strings.Split(string(data), "\n") {
			code, _, _ := strings.Cut(ln, "//")
			if strings.Contains(code, "EditRev++") && f != "views.go" {
				t.Errorf("%s:%d bumps EditRev itself; call textChanged", f, i+1)
			}
		}
	}
}

// viewSeeds is how many random runs TestViews_RandomEdits makes. Raise it to
// 100000 (half a minute) after touching how a view follows, then put it back.
const viewSeeds = 300

// TestViews_RandomEdits puts two views of a file through random edits, each made
// through one of them, and asks after every edit whether the other is still
// where it was IN THE TEXT.
//
// Every character typed is one that was never typed before, so "the text it was
// at" has one meaning: if the line it was on is still there, the caret is on it
// at the same column; if not, one of the two characters it stood between is
// still beside it, as long as either is left. The model never looks at hunks,
// lines moved or edits made: only at characters.
func TestViews_RandomEdits(t *testing.T) {
	for seed := int64(0); seed < viewSeeds; seed++ {
		randomViewEdits(t, seed, 120)
		if t.Failed() {
			return
		}
	}
}

// randomViewEdits is one run of TestViews_RandomEdits.
func randomViewEdits(t *testing.T, seed int64, steps int) {
	rng := rand.New(rand.NewSource(seed))
	next := rune(0x4E00) // characters nobody has typed yet
	fresh := func() string {
		next++
		return string(next)
	}
	word := func() string {
		s := ""
		for i := rng.Intn(4) + 1; i > 0; i-- {
			s += fresh()
		}
		return s
	}
	lines := make([]string, 8)
	for i := range lines {
		lines[i] = word() + word()
	}
	original := strings.Join(lines, "\n")
	a := newScratchTab(original)
	a.Path = "x.go" // for the comment marker
	views := []*Tab{a, a.NewView()}
	somewhere := func() Position {
		line := rng.Intn(a.Buffer.LineCount())
		return Position{line, rng.Intn(len(a.Buffer.LineRunes(line)) + 1)}
	}

	for step := 0; step < steps; step++ {
		k := rng.Intn(2)
		by, other := views[k], views[1-k]
		if rng.Intn(3) > 0 {
			by.MoveCursorTo(somewhere(), false)
		}
		other.MoveCursorTo(somewhere(), false)
		other.ScrollY = rng.Intn(a.Buffer.LineCount())
		before := slices.Clone(a.Buffer.Lines)
		caret, top := other.Cursor, other.ScrollY

		op := []string{"type", "type", "paste", "enter", "backspace", "delete", "delete selection",
			"duplicate", "move up", "move down", "comment", "undo", "redo", "carets"}[rng.Intn(14)]
		strict := true
		switch op {
		case "type":
			by.InsertRune([]rune(fresh())[0])
		case "paste":
			by.InsertString(word() + "\n" + word() + "\n" + word())
		case "enter":
			by.InsertString("\n")
		case "backspace":
			by.Backspace()
		case "delete":
			by.Delete()
		case "delete selection":
			by.MoveCursorTo(somewhere(), true)
			by.DeleteSelection()
		case "duplicate":
			by.DuplicateLines()
		case "move up":
			by.MoveLines(-1)
		case "move down":
			by.MoveLines(1)
		case "comment":
			by.ToggleLineComment()
		case "undo":
			by.Undo()
		case "redo":
			by.Redo()
		case "carets":
			// Two edits on one line with the caret between them have no
			// answer in terms of a front and a back; only the unchanged
			// lines are held to theirs.
			by.AddCaretAt(somewhere())
			by.InsertString(word())
			by.ClearCarets()
			strict = false
		}
		where := fmt.Sprintf("seed %d step %d: %s", seed, step, op)

		now := a.Buffer.Lines
		if !slices.Equal(a.viewLines, now) {
			t.Errorf("%s: viewLines is not the buffer", where)
			return
		}
		// (The scroll of the view edited is clamped when it is drawn.)
		for _, p := range []Position{by.Cursor, by.Anchor, other.Cursor, other.Anchor, {Line: other.ScrollY}} {
			if p != a.Buffer.Clamp(p) {
				t.Errorf("%s: %v is outside the text", where, p)
				return
			}
		}
		// Undo and redo take back several lines' worth of typing at once.
		if op == "undo" || op == "redo" {
			strict = false
		}
		if msg := misplaced(before, now, caret, other.Cursor, strict); msg != "" {
			t.Errorf("%s: caret %v → %v: %s\nbefore %q\nafter  %q", where, caret, other.Cursor, msg, before, now)
			return
		}
		if msg := misplaced(before, now, Position{Line: top}, Position{Line: other.ScrollY}, false); msg != "" {
			t.Errorf("%s: top line %d → %d: %s\nbefore %q\nafter  %q", where, top, other.ScrollY, msg, before, now)
			return
		}
	}
	for views[rng.Intn(2)].Undo() {
	}
	if got := a.Buffer.String(); got != original {
		t.Errorf("seed %d: everything undone leaves %q, want %q", seed, got, original)
	}
}

// misplaced says what is wrong with a view that was at from in before and is at
// to in now, or "".
func misplaced(before, now []string, from, to Position, strict bool) string {
	line := before[from.Line]
	same := 0
	for _, ln := range before {
		if ln == line {
			same++
		}
	}
	if strings.TrimSpace(line) == "" || same > 1 {
		return "" // one blank line is like another, and so is a duplicated one
	}
	was := strings.Join(before, "\n")
	if slices.Contains(now, line) {
		if now[to.Line] != line || to.Col != from.Col {
			return "its line is still there"
		}
		return ""
	}
	if !strict {
		return ""
	}
	l0, r0 := beside(line, from.Col)
	l1, r1 := beside(now[to.Line], to.Col)
	if l0 == "" && from == to && strings.HasPrefix(now[to.Line], string([]rune(line)[:from.Col])) {
		return "" // text put in where it stood, at the start of a line or behind its "// "
	}
	all := strings.Join(now, "\n")
	left := strings.Count(was, l0) == 1 && strings.Contains(all, l0)
	right := strings.Count(was, r0) == 1 && strings.Contains(all, r0)
	if (left || right) && (l0 == "" || l0 != l1) && (r0 == "" || r0 != r1) {
		return fmt.Sprintf("it stood between %q and %q, now %q and %q", l0, r0, l1, r1)
	}
	return ""
}

// beside is the characters on either side of col, "" where the line ends. The
// comment marker's are left out, being the only ones that occur twice.
func beside(line string, col int) (left, right string) {
	r := []rune(line)
	at := func(i int) string {
		if i < 0 || i >= len(r) || r[i] == '/' || r[i] == ' ' {
			return ""
		}
		return string(r[i])
	}
	return at(col - 1), at(col)
}

// BenchmarkViews_Type is typing in one of two views of a big file, against the
// same file with one.
func BenchmarkViews_Type(b *testing.B) {
	for _, n := range []int{1, 2} {
		b.Run(fmt.Sprintf("views=%d", n), func(b *testing.B) {
			a := newScratchTab(numberedLines(50000))
			if n == 2 {
				a.NewView().MoveCursorTo(Position{Line: 49000}, false)
			}
			a.MoveCursorTo(Position{Line: 25000}, false)
			for b.Loop() {
				a.InsertRune('x')
			}
		})
	}
}

// TestSwapViews: the two Tabs exchange their places in the file and nothing of
// the file itself, edits made after it are followed as before, and an undo step
// one of them has open still belongs to the caret that opened it.
func TestSwapViews(t *testing.T) {
	a, b := twoViews(t, "one\ntwo|", "|one\ntwo")
	a.SetSoftWrap(true)
	b.ScrollY = 1
	a.InsertRune('x') // a step a has open
	doc := a.Doc

	a.SwapViews(b)
	if got, other := withCaret(a), withCaret(b); got != "|one\ntwox" || other != "one\ntwox|" {
		t.Fatalf("after the swap: %q and %q", got, other)
	}
	if a.ScrollY != 1 || a.IsSoftWrap() || !b.IsSoftWrap() || a.Doc != doc || b.Doc != doc || a.ViewCount() != 2 {
		t.Error("scroll and wrap must change hands, the file must not")
	}
	a.InsertString("new\n")
	if got := withCaret(b); got != "new\none\ntwox|" {
		t.Errorf("an edit after the swap: the other view is at %q", got)
	}
	a.Undo()
	a.Undo()
	a.Redo()
	if got := withCaret(a); got != "one\ntwox|" {
		t.Errorf("redo of the step opened before the swap: %q", got)
	}

	c := newScratchTab("another file")
	a.SwapViews(c)
	a.SwapViews(a)
	if a.Doc != doc || c.Buffer.String() != "another file" {
		t.Error("views of two files were exchanged")
	}
}

// TestRenderIdle: a view nobody types into shows no caret, nor anything that says
// where it is, keeps its selection, and leaves the cursor to the view that has it.
func TestRenderIdle(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	scr.SetSize(60, 4)
	th := theme.Default()
	v := newScratchTab("word (x)\nword word\nplain")
	v.WordHighlight = true
	v.MoveCursorTo(Position{Line: 0, Col: 1}, false)
	v.AddCaretAt(Position{Line: 2, Col: 1})
	v.SetCaretNote(v.Cursor.Line, "a problem", th.Error)

	// shot is every cell with its style; cursor is hidden where nobody showed it.
	shot := func(draw func(tcell.Screen, theme.Theme, int, int, int, int)) (cells []tcell.SimCell, cursor bool) {
		scr.Clear()
		scr.HideCursor()
		draw(scr, th, 0, 0, 60, 4)
		scr.Show()
		c, _, _ := scr.GetContents()
		_, _, cursor = scr.GetCursor()
		return slices.Clone(c), cursor
	}
	busy, cursor := shot(v.Render)
	if !cursor {
		t.Fatal("setup: the view being worked in shows no cursor")
	}
	idle, cursor := shot(v.RenderIdle)
	if cursor {
		t.Error("the idle view placed the cursor")
	}
	if v.idle {
		t.Error("the view stayed idle after the frame")
	}
	// Nothing marks a line or a word, so every row is on the page's ground.
	for i, c := range idle {
		if _, bg, _ := c.Style.Decompose(); bg != th.BG {
			t.Fatalf("cell %d,%d (%q) of the idle view is marked", i%60, i/60, string(c.Runes))
		}
	}
	if slices.EqualFunc(busy, idle, func(a, b tcell.SimCell) bool { return a.Style == b.Style }) {
		t.Fatal("setup: the busy view marks nothing either")
	}
	if strings.Contains(rowString(scr, 0, 0, 60), "a problem") {
		t.Error("the note on the caret's line is there")
	}

	v.ClearCarets()
	v.MoveCursorTo(Position{Line: 2}, false)
	v.MoveCursorTo(Position{Line: 2, Col: 5}, true)
	idle, _ = shot(v.RenderIdle)
	if _, bg, _ := idle[2*60+gutterWidth+1].Style.Decompose(); bg == th.BG {
		t.Error("the selection is gone from the idle view")
	}
	scr.ShowCursor(3, 3)
	v.RenderIdle(scr, th, 0, 0, 60, 4)
	scr.Show()
	if x, y, _ := scr.GetCursor(); x != 3 || y != 3 {
		t.Errorf("the idle view moved the cursor to %d,%d", x, y)
	}
}
