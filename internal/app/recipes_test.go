// =============================================================================
// File: internal/app/recipes_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/plugins"
	"github.com/rohanthewiz/ced/internal/search"
)

// needleRecipe renames projectSearchApp's needle in Go files, in two
// steps so the second depends on the first.
func needleRecipe() plugins.Command {
	pin, call := "pin", "pin()"
	return plugins.Command{
		ID: "r", Label: "needle to pin", Glob: "*.go",
		Rewrite: []search.Step{
			{Find: `\bneedle\b`, Replace: &pin},
			{Find: `\bpin$`, Replace: &call},
		},
	}
}

// recipeApp is projectSearchApp with plugins on and the file index
// answered from disk rather than built in the background.
func recipeApp(t *testing.T) (*App, string) {
	t.Helper()
	a, root := projectSearchApp(t)
	a.plugins.enabled = true
	return a, root
}

// scanRecipe delivers a finished scan the way the goroutine would, over
// the given paths, reading dirty tabs from their buffers.
func scanRecipe(t *testing.T, a *App, root string, c plugins.Command, paths ...string) *findAllModal {
	t.Helper()
	rw, err := search.NewRewriter(c.Rewrite)
	if err != nil {
		t.Fatal(err)
	}
	buffers := map[string]string{}
	for _, tab := range a.tabs {
		if tab.Dirty {
			buffers[tab.Path] = tab.Buffer.String()
		}
	}
	changes, truncated := search.Rewrite(root, paths, rw, search.RewriteOptions{Buffers: buffers})
	a.projectSearchSeq++
	a.handleRecipeScan(&recipeScanEvent{
		when: time.Now(), seq: a.projectSearchSeq, run: recipeRun{cmd: c},
		scanned: len(paths), changes: changes, truncated: truncated,
	})
	m, _ := a.modal.(*findAllModal)
	return m
}

// recipePaths are the files projectSearchApp seeds.
var recipePaths = []string{"alpha.go", "sub/bravo.go", "sub/charlie.txt"}

// readFile returns a project file's text.
func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestRecipe_ListsOldAndNewPerLine: the list is the review, so each row
// spells what its line becomes, and nothing has been written yet.
func TestRecipe_ListsOldAndNewPerLine(t *testing.T) {
	a, root := recipeApp(t)
	before := readFile(t, root, "alpha.go")
	m := scanRecipe(t, a, root, needleRecipe(), recipePaths...)
	if m == nil || !m.project || m.recipe == nil {
		t.Fatalf("modal = %T, want the project list carrying the recipe", a.modal)
	}
	want := []string{
		"func needle → pin() {}",
		"if needle → pin != nil {",
		"return needle → pin()",
	}
	if len(m.rows) != len(want) {
		t.Fatalf("%d rows, want %d: %+v", len(m.rows), len(want), m.rows)
	}
	for i, w := range want {
		if m.rows[i].text != w {
			t.Errorf("row %d reads %q, want %q", i, m.rows[i].text, w)
		}
	}
	r := m.rows[0]
	if lit := string([]rune(r.text)[r.hit : r.hit+r.hitW]); lit != "needle → pin" {
		t.Errorf("lit span = %q, want the edit", lit)
	}
	if got := m.titleText(); got != `Rewrite "needle to pin"` {
		t.Errorf("title = %q", got)
	}
	if got := m.replaceBtnLabel(); got != "[ Apply to 3 ]" {
		t.Errorf("button = %q", got)
	}
	if readFile(t, root, "alpha.go") != before {
		t.Error("listing a recipe wrote to disk")
	}
}

// TestRecipe_ApplyWritesTheListedLinesAndUndoesAsOne is the whole gesture:
// strike a line off, y, Yes — the rest is written, the struck line is not,
// and one undo puts every file back.
func TestRecipe_ApplyWritesTheListedLinesAndUndoesAsOne(t *testing.T) {
	a, root := recipeApp(t)
	alpha, bravo := readFile(t, root, "alpha.go"), readFile(t, root, "sub/bravo.go")
	m := scanRecipe(t, a, root, needleRecipe(), recipePaths...)
	m.dismissRow(a, 1) // the `if needle != nil` line

	pressRune(a, 'y')
	cm, ok := a.modal.(*confirmModal)
	if !ok {
		t.Fatalf("y opened %T, want the confirmation", a.modal)
	}
	if body := strings.Join(cm.confirmBody(), " "); !strings.Contains(body, "2 lines in 2 files") ||
		!strings.Contains(body, "2 files not open in a tab will be written to disk now.") {
		t.Errorf("confirmation does not say what it reaches: %q", body)
	}
	cm.yes(a)

	if got := readFile(t, root, "alpha.go"); got != strings.Replace(alpha, "needle", "pin", 1) {
		t.Errorf("alpha.go = %q", got)
	}
	if got, want := readFile(t, root, "sub/bravo.go"), "\tif needle != nil {\n\t\treturn pin()\n\t}\n"; got != want {
		t.Errorf("bravo.go = %q, want %q (the struck line kept)", got, want)
	}
	if !a.wsUndoAvailable() {
		t.Fatal("no one-gesture undo armed")
	}
	a.closeModal() // the receipt
	a.undoWorkspaceGroup()
	if readFile(t, root, "alpha.go") != alpha || readFile(t, root, "sub/bravo.go") != bravo {
		t.Error("one undo did not put every file back")
	}
}

// TestRecipe_DirtyTabIsReadAndEditedInItsBuffer: an open file's unsaved
// text is what is scanned and what is edited; its disk copy is untouched.
func TestRecipe_DirtyTabIsReadAndEditedInItsBuffer(t *testing.T) {
	a, root := recipeApp(t)
	a.openFile(filepath.Join(root, "alpha.go"))
	tab := a.activeTabPtr()
	tab.MoveCursorTo(editor.Position{}, false)
	tab.InsertString("// needle\n")
	disk := readFile(t, root, "alpha.go")

	m := scanRecipe(t, a, root, needleRecipe(), "alpha.go")
	if m == nil || len(m.rows) != 2 || m.rows[1].line != 3 {
		t.Fatalf("rows not taken from the buffer: %+v", m)
	}
	m.confirmReplace(a)
	a.modal.(*confirmModal).yes(a)
	if got := tab.Buffer.String(); !strings.HasPrefix(got, "// pin()\n") || !strings.Contains(got, "func pin() {}") {
		t.Errorf("buffer = %q", got)
	}
	if !tab.Dirty || readFile(t, root, "alpha.go") != disk {
		t.Error("an open tab must be left unsaved, its file untouched")
	}
}

// TestRecipe_ChangedLineIsSkipped: a line edited after the scan is left
// alone — its replacement was computed from text that is gone — and when
// none are live there is nothing to confirm.
func TestRecipe_ChangedLineIsSkipped(t *testing.T) {
	a, root := recipeApp(t)
	m := scanRecipe(t, a, root, needleRecipe(), recipePaths...)
	edited := "package alpha\n\nfunc needle(x int) {}\n"
	if err := os.WriteFile(filepath.Join(root, "alpha.go"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	m.confirmReplace(a)
	cm, ok := a.modal.(*confirmModal)
	if !ok || !strings.Contains(strings.Join(cm.confirmBody(), " "), "1 stale row skipped") {
		t.Fatalf("the skipped line is not announced: %+v", a.modal)
	}
	cm.yes(a)
	if got := readFile(t, root, "alpha.go"); got != edited {
		t.Errorf("a stale line was rewritten: %q", got)
	}
	a.closeModal()

	m = scanRecipe(t, a, root, needleRecipe(), "alpha.go")
	if err := os.WriteFile(filepath.Join(root, "alpha.go"), []byte("package alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.confirmReplace(a)
	if _, asked := a.modal.(*confirmModal); asked || !strings.Contains(a.statusMsg, "none of these lines") {
		t.Errorf("nothing live: modal %T, flash %q", a.modal, a.statusMsg)
	}
}

// TestRecipe_ScanAnswersThatOpenNothing: superseded scans are dropped, an
// empty one says so, and one landing on a dialog never takes its slot.
func TestRecipe_ScanAnswersThatOpenNothing(t *testing.T) {
	a, root := recipeApp(t)
	a.projectSearchSeq = 5
	a.projectSearchActive = 1
	a.handleRecipeScan(&recipeScanEvent{seq: 4, changes: []search.Change{{}}})
	if a.modal != nil || a.projectSearchActive != 0 {
		t.Errorf("stale scan: modal %T, active %d", a.modal, a.projectSearchActive)
	}
	if scanRecipe(t, a, root, needleRecipe(), "sub/charlie.txt"); a.modal != nil ||
		!strings.Contains(a.statusMsg, "nothing to change in 1 file") {
		t.Errorf("empty scan: modal %T, flash %q", a.modal, a.statusMsg)
	}
	a.openInfo("busy", []string{"x"})
	if m := scanRecipe(t, a, root, needleRecipe(), recipePaths...); m != nil ||
		!strings.Contains(a.statusMsg, "3 lines to change") {
		t.Errorf("busy screen: modal %T, flash %q", a.modal, a.statusMsg)
	}
}

// TestRecipe_StartExplainsWhyItCannotRun: no index, and a glob nothing
// matches, are answered with the reason; the kill switch is honoured.
func TestRecipe_StartExplainsWhyItCannotRun(t *testing.T) {
	a, _ := recipeApp(t)
	a.finder = nil
	a.runPluginCommand(plugins.Plugin{Name: "p"}, needleRecipe())
	if !strings.Contains(a.statusMsg, "no file index yet") {
		t.Errorf("no index: flash %q", a.statusMsg)
	}
	a.plugins.enabled = false
	a.runPluginCommand(plugins.Plugin{Name: "p"}, needleRecipe())
	if !strings.Contains(a.statusMsg, "disabled") || a.projectSearchActive != 0 {
		t.Errorf("kill switch: flash %q, %d scans", a.statusMsg, a.projectSearchActive)
	}
}

// TestRecipe_RerunRefillsAPinnedList: a recipe's ⟳ keeps the pin too, and the
// list still applies what it now shows (N-178).
func TestRecipe_RerunRefillsAPinnedList(t *testing.T) {
	a, root := recipeApp(t)
	m := scanRecipe(t, a, root, needleRecipe(), recipePaths...)
	rows := len(m.rows)
	m.togglePin(a)
	m.dismissRow(a, 0)
	m.rerunSeq = a.projectSearchSeq + 1 // what rerun notes of the scan it starts
	scanRecipe(t, a, root, needleRecipe(), recipePaths...)
	if a.findAllPin != m || !m.pinned || a.modal != nil || len(m.view) != rows {
		t.Fatalf("pin %v, dialog %T, %d of %d rows", a.findAllPin == m, a.modal, len(m.view), rows)
	}
	m.confirmReplace(a)
	cm, ok := a.modal.(*confirmModal)
	if !ok {
		t.Fatalf("Apply opened %T", a.modal)
	}
	cm.yes(a)
	if got := readFile(t, root, "alpha.go"); strings.Contains(got, "needle") {
		t.Errorf("alpha.go = %q", got)
	}
}

// TestRecipe_ListHasNoReplaceBox: the replacement is decided, so the row
// is a filter and the button; Tab leaves the filter; y means nothing on an
// ordinary list.
func TestRecipe_ListHasNoReplaceBox(t *testing.T) {
	a, root := recipeApp(t)
	m := scanRecipe(t, a, root, needleRecipe(), recipePaths...)
	f := m.fieldsLayout(a)
	if f.replace.w != 0 || f.button.w == 0 || f.filter.x+f.filter.w > f.button.x {
		t.Errorf("fields = %+v", f)
	}
	pressRune(a, '/')
	a.handleKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if m.focus != findAllFocusList {
		t.Errorf("Tab left focus on field %d", m.focus)
	}
	m.draw(a)
	if row := screenRow(t, a, f.y, 0, a.width); !strings.Contains(row, "[ Apply to 3 ]") || strings.Contains(row, "⇄") {
		t.Errorf("fields row = %q", row)
	}
	a.closeModal()

	runProjectSearch(t, a, root, "needle", recipePaths)
	pressRune(a, 'y')
	if _, still := a.modal.(*findAllModal); !still {
		t.Errorf("y on a text search opened %T", a.modal)
	}
}

// TestRecipe_OpeningARowSelectsTheOldText: the jump lands on the change
// with the text it would replace selected, and leaves no find tint.
func TestRecipe_OpeningARowSelectsTheOldText(t *testing.T) {
	a, root := recipeApp(t)
	m := scanRecipe(t, a, root, needleRecipe(), recipePaths...)
	m.accept(a)
	tab := a.activeTabPtr()
	if tab == nil || filepath.Base(tab.Path) != "alpha.go" {
		t.Fatalf("active tab = %+v", tab)
	}
	start, end := editor.PosOrdered(tab.Anchor, tab.Cursor)
	if got := tab.Buffer.Substring(start, end); got != "needle" {
		t.Errorf("selected %q, want the old text", got)
	}
	if tab.FindQuery != "" {
		t.Errorf("find tint %q left behind", tab.FindQuery)
	}
}

// TestChangedSpan: applying the span to before must give after exactly,
// and the span covers whole words.
func TestChangedSpan(t *testing.T) {
	cases := []struct{ before, after, old, becomes string }{
		{"func get_name() {}", "func GetName() {}", "get_name", "GetName"},
		{"a, b", "a, c", "b", "c"},
		{"x  ", "x", "  ", ""},
		{"x", "// x", "", "// "},
		{"aa", "aaa", "aa", "aaa"},
		{"foo(a, b)", "foo(b)", "a, ", ""},
		{"né été", "ne ete", "né été", "ne ete"},
		{"a;b", "a\nb", ";", "\n"},
		{"", "new", "", "new"},
	}
	for _, c := range cases {
		col, width, becomes := changedSpan(c.before, c.after)
		b := []rune(c.before)
		if got := string(b[:col]) + becomes + string(b[col+width:]); got != c.after {
			t.Errorf("%q → %q: the span rebuilds %q", c.before, c.after, got)
		}
		if old := string(b[col : col+width]); old != c.old || becomes != c.becomes {
			t.Errorf("%q → %q: span %q → %q, want %q → %q", c.before, c.after, old, becomes, c.old, c.becomes)
		}
	}
}

// TestRecipeRows_KeepTheChangeOnScreen: a long lead is cut from the front,
// an empty side is spelled, and an added line break is a mark.
func TestRecipeRows_KeepTheChangeOnScreen(t *testing.T) {
	a, root := recipeApp(t)
	rows := a.recipeRows([]search.Change{
		{Path: filepath.Join(root, "a"), Before: strings.Repeat("- ", 100) + "old", After: strings.Repeat("- ", 100) + "new"},
		{Path: filepath.Join(root, "a"), Before: "x = 1;", After: "x = 1"},
		{Path: filepath.Join(root, "a"), Before: "\ta;b", After: "\ta\nb"},
	})
	if r := rows[0]; r.hit != rowLeadMax || !strings.HasPrefix(r.text, "…") || !strings.HasSuffix(r.text, "old → new") {
		t.Errorf("long lead: hit %d, text %q", r.hit, r.text)
	}
	if got := rows[1].text; got != "x = 1; → (nothing)" {
		t.Errorf("deletion reads %q", got)
	}
	if got := rows[2].text; got != "a; → ⏎b" {
		t.Errorf("added line reads %q", got)
	}
}
