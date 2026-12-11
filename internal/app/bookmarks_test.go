// =============================================================================
// File: internal/app/bookmarks_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-09-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/history"
)

// bmTestApp builds an app over a root with two small files and opens
// a.go. Returns the app and the two absolute paths.
func bmTestApp(t *testing.T) (*App, string, string) {
	t.Helper()
	root := t.TempDir()
	a := writeStatusTestFile(t, root, "a.go", "package a\n\nfunc A() {}\n\nfunc A2() {}\n")
	b := writeStatusTestFile(t, root, "b.go", "package b\n\nfunc B() {}\n")
	app := newTestApp(t, root)
	app.openFile(a)
	return app, a, b
}

// bmCaretTo parks the active tab's caret on line (col 0).
func bmCaretTo(a *App, line int) {
	a.activeTabPtr().MoveCursorTo(editor.Position{Line: line}, false)
}

// bookmarkSpots renders allBookmarks as "base:line1" strings.
func bookmarkSpots(a *App) []string {
	var out []string
	for _, r := range a.allBookmarks() {
		out = append(out, filepath.Base(r.path)+":"+strconv.Itoa(r.line+1))
	}
	return out
}

// TestMenuToggleBookmark_MarksTheCaretLineAndFlashes pins the ≡ row:
// on, flash, off, flash.
func TestMenuToggleBookmark_MarksTheCaretLineAndFlashes(t *testing.T) {
	a, _, _ := bmTestApp(t)
	bmCaretTo(a, 2)
	a.menuToggleBookmark()
	if !a.activeTabPtr().HasBookmark(2) || !strings.Contains(a.statusMsg, "Bookmarked line 3") {
		t.Fatalf("after toggle: has=%v flash=%q", a.activeTabPtr().HasBookmark(2), a.statusMsg)
	}
	a.menuToggleBookmark()
	if a.activeTabPtr().HasBookmark(2) || !strings.Contains(a.statusMsg, "Removed") {
		t.Errorf("after second toggle: has=%v flash=%q", a.activeTabPtr().HasBookmark(2), a.statusMsg)
	}
}

// TestMenuToggleBookmark_RefusesUntitledAndNoTab pins the two refusals,
// each of which says why.
func TestMenuToggleBookmark_RefusesUntitledAndNoTab(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.menuToggleBookmark()
	if !strings.Contains(a.statusMsg, "Open a file") {
		t.Errorf("no tab flash = %q", a.statusMsg)
	}
	tab, _ := editor.NewTab("")
	a.tabs = append(a.tabs, tab)
	a.activeTab = 0
	a.menuToggleBookmark()
	if tab.BookmarkCount() != 0 || !strings.Contains(a.statusMsg, "Save the file first") {
		t.Errorf("untitled: count=%d flash=%q", tab.BookmarkCount(), a.statusMsg)
	}
}

// TestToggleBookmark_RefusesPastTheCap pins MaxBookmarks: the bookmark
// that would pass it is refused out loud, removing one still works.
func TestToggleBookmark_RefusesPastTheCap(t *testing.T) {
	a, _, _ := bmTestApp(t)
	tab := a.activeTabPtr()
	tab.ToggleBookmark(0)
	parked := make([]editor.Bookmark, history.MaxBookmarks-1)
	for i := range parked {
		parked[i] = editor.Bookmark{Line: i}
	}
	a.bookmarks = map[string][]editor.Bookmark{"/elsewhere.go": parked}
	a.toggleBookmarkAt(tab, 2)
	if tab.HasBookmark(2) || !strings.Contains(a.statusMsg, "limit") {
		t.Errorf("past the cap: has=%v flash=%q", tab.HasBookmark(2), a.statusMsg)
	}
	a.toggleBookmarkAt(tab, 0)
	if tab.HasBookmark(0) {
		t.Error("removing a bookmark at the cap must still work")
	}
}

// TestStepBookmark_WalksTheProjectAndWraps pins Next / Previous: path
// then line order across open and parked files, past the caret's own
// bookmark, wrapping at both ends, with a "k/n" flash.
func TestStepBookmark_WalksTheProjectAndWraps(t *testing.T) {
	a, aPath, bPath := bmTestApp(t)
	a.activeTabPtr().ToggleBookmark(2)
	a.activeTabPtr().ToggleBookmark(4)
	a.bookmarks = map[string][]editor.Bookmark{bPath: {{Line: 2, Text: "func B() {}"}}}

	bmCaretTo(a, 2) // ON the first bookmark: next must move past it
	a.menuNextBookmark()
	if tab := a.activeTabPtr(); tab.Path != aPath || tab.Cursor.Line != 4 {
		t.Fatalf("next = %s:%d, want a.go:4", filepath.Base(tab.Path), tab.Cursor.Line)
	}
	if !strings.Contains(a.statusMsg, "Bookmark 2/3") {
		t.Errorf("flash = %q, want the position in the walk", a.statusMsg)
	}
	a.menuNextBookmark() // into the parked file: opens it
	if tab := a.activeTabPtr(); tab.Path != bPath || tab.Cursor.Line != 2 {
		t.Fatalf("next = %s:%d, want b.go:2", filepath.Base(tab.Path), tab.Cursor.Line)
	}
	if _, parked := a.bookmarks[bPath]; parked {
		t.Error("opening b.go should have handed its bookmarks to the tab")
	}
	a.menuNextBookmark() // wraps
	if tab := a.activeTabPtr(); tab.Path != aPath || tab.Cursor.Line != 2 {
		t.Fatalf("wrap = %s:%d, want a.go:2", filepath.Base(tab.Path), tab.Cursor.Line)
	}
	a.menuPrevBookmark() // wraps backwards
	if tab := a.activeTabPtr(); tab.Path != bPath || tab.Cursor.Line != 2 {
		t.Errorf("prev wrap = %s:%d, want b.go:2", filepath.Base(tab.Path), tab.Cursor.Line)
	}
}

// TestStepBookmark_RecordsNavAndExplainsEmpty pins that a jump within
// the file is a Go back step, and that with no bookmarks the verb says
// how to make one.
func TestStepBookmark_RecordsNavAndExplainsEmpty(t *testing.T) {
	a, _, _ := bmTestApp(t)
	a.menuNextBookmark()
	if !strings.Contains(a.statusMsg, "No bookmarks yet") {
		t.Fatalf("empty flash = %q", a.statusMsg)
	}
	a.activeTabPtr().ToggleBookmark(4)
	bmCaretTo(a, 0)
	a.menuNextBookmark()
	if !a.hasNavBack() {
		t.Fatal("a bookmark jump should be recorded in the nav history")
	}
	a.navBack()
	if line := a.activeTabPtr().Cursor.Line; line != 0 {
		t.Errorf("Go back landed on line %d, want 0", line)
	}
}

// TestStepBookmark_SkipsMissingFiles pins that a parked bookmark whose
// file is gone is stepped over (and kept), not jumped into.
func TestStepBookmark_SkipsMissingFiles(t *testing.T) {
	a, aPath, _ := bmTestApp(t)
	a.activeTabPtr().ToggleBookmark(2)
	gone := filepath.Join(filepath.Dir(aPath), "gone.go")
	a.bookmarks = map[string][]editor.Bookmark{gone: {{Line: 1}}}
	bmCaretTo(a, 2)
	a.menuNextBookmark()
	if tab := a.activeTabPtr(); tab.Path != aPath || tab.Cursor.Line != 2 {
		t.Errorf("next = %s:%d, want to stay on a.go:2 (the only reachable one)", filepath.Base(tab.Path), tab.Cursor.Line)
	}
	if len(a.bookmarks[gone]) != 1 {
		t.Error("a missing file's bookmark must be kept by the walk")
	}
}

// TestCloseAndReopen_ParksAndReanchors pins the two homes: closing the
// tab parks its bookmarks by path, and reopening the file after it
// changed on disk hands them back re-anchored by text.
func TestCloseAndReopen_ParksAndReanchors(t *testing.T) {
	a, aPath, _ := bmTestApp(t)
	a.activeTabPtr().ToggleBookmark(4) // "func A2() {}"
	a.closeTab(a.activeTab)
	if got := a.bookmarks[aPath]; len(got) != 1 || got[0].Text != "func A2() {}" {
		t.Fatalf("parked = %+v", got)
	}
	if err := os.WriteFile(aPath, []byte("package a\n\n// new\n// lines\nfunc A() {}\n\nfunc A2() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(aPath)
	if got := a.activeTabPtr().Bookmarks(); len(got) != 1 || got[0].Line != 6 {
		t.Errorf("adopted = %+v, want line 6 (moved down by two)", got)
	}
	if len(a.bookmarks) != 0 {
		t.Errorf("parked map should be empty once the file is open: %+v", a.bookmarks)
	}
}

// TestMenuBookmarks_ListsJumpsAndClears pins the picker: one row per
// bookmark with its line text, a jump on pick, and the clear rows.
func TestMenuBookmarks_ListsJumpsAndClears(t *testing.T) {
	a, _, bPath := bmTestApp(t)
	a.activeTabPtr().ToggleBookmark(2)
	a.bookmarks = map[string][]editor.Bookmark{bPath: {{Line: 2, Text: "func B() {}"}}}

	a.menuBookmarks()
	rows := pickerLabels(t, a)
	want := []string{"a.go:3  func A() {}", "b.go:3  func B() {}", "Clear bookmarks in a.go (1)", "Clear all bookmarks (2)"}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %q, want %q", rows, want)
	}
	pickByLabel(t, a, "b.go:3")
	if tab := a.activeTabPtr(); tab.Path != bPath || tab.Cursor.Line != 2 {
		t.Fatalf("pick landed on %s:%d", filepath.Base(tab.Path), tab.Cursor.Line)
	}

	a.menuBookmarks()
	pickByLabel(t, a, "Clear all bookmarks")
	c := confirmOf(a)
	if c == nil {
		t.Fatal("Clear all should confirm")
	}
	c.yes(a)
	if n := a.bookmarkTotal(); n != 0 {
		t.Errorf("after Clear all: %d bookmarks left", n)
	}
	a.menuBookmarks()
	if a.modal != nil || !strings.Contains(a.statusMsg, "No bookmarks yet") {
		t.Errorf("empty list should flash, not open: modal=%T flash=%q", a.modal, a.statusMsg)
	}
}

// TestMenuBookmarks_MissingFileRowRemoves pins the picker's answer for
// a parked bookmark whose file is gone: labelled, and picking removes it.
func TestMenuBookmarks_MissingFileRowRemoves(t *testing.T) {
	a, aPath, _ := bmTestApp(t)
	gone := filepath.Join(filepath.Dir(aPath), "gone.go")
	a.bookmarks = map[string][]editor.Bookmark{gone: {{Line: 0, Text: "x"}}}
	a.menuBookmarks()
	pickByLabel(t, a, "gone.go:1  (missing")
	if a.bookmarkTotal() != 0 || !strings.Contains(a.statusMsg, "file is gone") {
		t.Errorf("total=%d flash=%q", a.bookmarkTotal(), a.statusMsg)
	}
}

// TestClearTabBookmarks_OnlyThatFile pins the per-file clear.
func TestClearTabBookmarks_OnlyThatFile(t *testing.T) {
	a, _, bPath := bmTestApp(t)
	a.activeTabPtr().ToggleBookmark(0)
	a.activeTabPtr().ToggleBookmark(2)
	a.bookmarks = map[string][]editor.Bookmark{bPath: {{Line: 1}}}
	a.clearTabBookmarks(a.activeTabPtr())
	if got := bookmarkSpots(a); !reflect.DeepEqual(got, []string{"b.go:2"}) {
		t.Errorf("left = %v, want only b.go's", got)
	}
}

// TestBookmarks_WrittenThroughAndRestored pins persistence: a toggle is
// in the repository's history database at once (no Close needed), and a
// fresh app over the same root gets it back on the reopened tab — with
// the session toggle OFF too.
func TestBookmarks_WrittenThroughAndRestored(t *testing.T) {
	a, aPath, bPath := bmTestApp(t)
	dbPath := historyPathFn(a.rootDir)
	bmCaretTo(a, 2)
	a.menuToggleBookmark()

	h, err := history.Load(a.rootDir, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Bookmarks()[aPath]; !reflect.DeepEqual(got, []history.Bookmark{{Line: 2, Text: "func A() {}"}}) {
		t.Fatalf("on disk after one toggle = %+v", got)
	}
	a.bookmarks = map[string][]editor.Bookmark{bPath: {{Line: 2, Text: "func B() {}"}}}
	a.saveBookmarks()

	b := newTestApp(t, a.rootDir)
	historyPathFn = func(string) string { return dbPath }
	b.sessionEnabled = false
	b.loadBookmarks()
	b.openFile(aPath)
	if !b.activeTabPtr().HasBookmark(2) {
		t.Error("reopened a.go should carry its bookmark")
	}
	if got := bookmarkSpots(b); !reflect.DeepEqual(got, []string{"a.go:3", "b.go:3"}) {
		t.Errorf("restored = %v", got)
	}
}

// TestWriteHistory_CarriesBookmarkMoves pins that Close's history write
// stores where edits moved the bookmarks since the last toggle, and that
// clearing them all deletes the rows.
func TestWriteHistory_CarriesBookmarkMoves(t *testing.T) {
	a, aPath, _ := bmTestApp(t)
	dbPath := historyPathFn(a.rootDir)
	a.activeTabPtr().ToggleBookmark(2)
	bmCaretTo(a, 0)
	a.activeTabPtr().InsertString("// top\n")
	a.writeHistory()
	h, err := history.Load(a.rootDir, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Bookmarks()[aPath]; len(got) != 1 || got[0].Line != 3 {
		t.Fatalf("written = %+v, want line 3", got)
	}
	a.clearAllBookmarks()
	if h, _ = history.Load(a.rootDir, dbPath); len(h.Bookmarks()) != 0 {
		t.Errorf("after Clear all the rows should be gone: %+v", h.Bookmarks())
	}
}

// TestBookmarksLabel_SaysNotSaved pins the ≡ row's held notice: the same
// "(not saved)" the other history rows carry when the database cannot
// be written.
func TestBookmarksLabel_SaysNotSaved(t *testing.T) {
	a, _, _ := bmTestApp(t)
	if got := a.bookmarksLabel(); got != "Bookmarks…" {
		t.Errorf("label = %q", got)
	}
	a.historyProbed, a.historyNoSave = true, os.ErrPermission
	if got := a.bookmarksLabel(); got != "Bookmarks… (not saved)" {
		t.Errorf("label = %q, want the (not saved) suffix", got)
	}
}

// TestLineNumberDoubleClick_NoLongerBookmarks pins the retired gesture:
// a double-click on a line number selects the line (lineselect.go) and
// leaves its bookmark alone — the right-click row is the mouse door.
func TestLineNumberDoubleClick_NoLongerBookmarks(t *testing.T) {
	a, _, _ := bmTestApp(t)
	a.draw()
	ex, ey, _, _ := a.editorRect()
	tab := a.activeTabPtr()

	clickAt(a, ex+2, ey+2)
	clickAt(a, ex+2, ey+2)
	if tab.HasBookmark(2) {
		t.Fatal("a double click on a line number must not bookmark any more")
	}
	if !tab.LineSelected(2) {
		t.Error("the double click should have selected the line instead")
	}
}

// TestEditorContext_BookmarkRowAimsAtTheSelectedLine pins the reason the
// line selection's caret sits at the line's START: right-clicking the
// number of a line the double-click selected keeps the selection (the
// click is inside it), and the bookmark row must still mark THAT line,
// not the one below it.
func TestEditorContext_BookmarkRowAimsAtTheSelectedLine(t *testing.T) {
	a, _, _ := bmTestApp(t)
	a.draw()
	ex, ey, _, _ := a.editorRect()
	tab := a.activeTabPtr()

	clickAt(a, ex+2, ey+2)
	clickAt(a, ex+2, ey+2)
	if !tab.LineSelected(2) {
		t.Fatal("setup: the double click should select line 2")
	}
	m := openEditorContextAt(t, a, 2, 2)
	if !tab.LineSelected(2) {
		t.Error("a right-click inside the selection should keep it")
	}
	i := contextRowIndex(m, "Add bookmark")
	if i < 0 {
		t.Fatalf("no Add bookmark row in %v", m.items)
	}
	a.closeModal()
	m.items[i].action(a)
	if !tab.HasBookmark(2) || tab.HasBookmark(3) {
		t.Errorf("bookmarks = %v, want line 2 only", tab.Bookmarks())
	}
}

// TestEditorContext_BookmarkRowFollowsTheClickedLine pins the right-click
// row: labelled by state for the clicked line, and toggling that line.
func TestEditorContext_BookmarkRowFollowsTheClickedLine(t *testing.T) {
	a, _, _ := bmTestApp(t)
	a.draw()
	m := openEditorContextAt(t, a, 9, 2)
	i := contextRowIndex(m, "Add bookmark")
	if i < 0 {
		t.Fatalf("no Add bookmark row in %v", m.items)
	}
	a.closeModal()
	m.items[i].action(a)
	if !a.activeTabPtr().HasBookmark(2) {
		t.Fatal("the row should bookmark the clicked line")
	}
	m = openEditorContextAt(t, a, 9, 2)
	if contextRowIndex(m, "Remove bookmark") < 0 {
		t.Errorf("a bookmarked line should offer Remove bookmark")
	}
}

// TestBookmarksRenamed_RekeysParked pins the rename hook for a file and
// for a folder of parked bookmarks.
func TestBookmarksRenamed_RekeysParked(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.bookmarks = map[string][]editor.Bookmark{
		"/r/x.go":     {{Line: 1}},
		"/r/d/y.go":   {{Line: 2}},
		"/r/dz/z.go":  {{Line: 3}},
		"/r/other.go": {{Line: 4}},
	}
	a.bookmarksRenamed("/r/x.go", "/r/x2.go", false)
	a.bookmarksRenamed("/r/d", "/r/e", true)
	var keys []string
	for k := range a.bookmarks {
		keys = append(keys, k)
	}
	want := map[string]bool{"/r/x2.go": true, "/r/e/y.go": true, "/r/dz/z.go": true, "/r/other.go": true}
	if len(keys) != len(want) {
		t.Fatalf("keys = %v", keys)
	}
	for _, k := range keys {
		if !want[k] {
			t.Errorf("unexpected key %q (dz/ is not under d/)", k)
		}
	}
}

// TestRender_BookmarkFlagInTheApp pins that the flag reaches the real
// screen in the editor's gutter.
func TestRender_BookmarkFlagInTheApp(t *testing.T) {
	a, _, _ := bmTestApp(t)
	a.activeTabPtr().ToggleBookmark(2)
	a.draw()
	ex, ey, _, _ := a.editorRect()
	r, _, _, _ := a.screen.GetContent(ex, ey+2)
	if r != editor.BookmarkGlyph {
		t.Errorf("gutter cell = %q, want the bookmark flag", r)
	}
}

// bmSubmitPrompt types v into the open prompt and submits it.
func bmSubmitPrompt(t *testing.T, a *App, v string) *promptModal {
	t.Helper()
	pm, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("expected a prompt, got %T", a.modal)
	}
	pm.field = newTextField(v)
	pm.submit(a)
	return pm
}

// TestMenuLabelBookmark_NamesAndShowsTheName pins the ≡ row end to end:
// the prompt opens on the caret's bookmark with its current name, the
// submitted name is trimmed and flattened, and it shows in the picker
// (before the line text) and in Next's flash.
func TestMenuLabelBookmark_NamesAndShowsTheName(t *testing.T) {
	a, _, _ := bmTestApp(t)
	tab := a.activeTabPtr()
	tab.ToggleBookmark(2)
	bmCaretTo(a, 2)
	a.menuLabelBookmark()
	bmSubmitPrompt(t, a, "  entry\tpoint ")
	if b, _ := tab.BookmarkAt(2); b.Label != "entry point" {
		t.Fatalf("label = %q, want trimmed and tab-flattened", b.Label)
	}
	if !strings.Contains(a.statusMsg, `named "entry point"`) {
		t.Errorf("flash = %q", a.statusMsg)
	}

	// Re-opening pre-fills the current name.
	a.menuLabelBookmark()
	if pm := a.modal.(*promptModal); pm.field.String() != "entry point" {
		t.Errorf("prompt initial = %q, want the current name", pm.field.String())
	}
	a.closeModal()

	a.menuBookmarks()
	rows := pickerLabels(t, a)
	if rows[0] != "a.go:3  [entry point]  func A() {}" {
		t.Errorf("picker row = %q", rows[0])
	}
	a.closeModal()

	bmCaretTo(a, 0)
	a.menuNextBookmark()
	if !strings.HasSuffix(a.statusMsg, "· entry point") {
		t.Errorf("Next flash = %q, want the name at the end", a.statusMsg)
	}
}

// TestMenuLabelBookmark_AddsClearsAndRefuses pins the edges: naming an
// unmarked line bookmarks it, the clear button drops the name only, the
// cap refuses a NEW bookmark before the prompt opens, and a tab closed
// under the prompt is said rather than written.
func TestMenuLabelBookmark_AddsClearsAndRefuses(t *testing.T) {
	a, aPath, _ := bmTestApp(t)
	tab := a.activeTabPtr()
	bmCaretTo(a, 4)
	a.menuLabelBookmark()
	bmSubmitPrompt(t, a, "second")
	if b, ok := tab.BookmarkAt(4); !ok || b.Label != "second" {
		t.Fatalf("unmarked line: %+v %v, want bookmarked and named", b, ok)
	}
	a.menuLabelBookmark()
	pm, _ := a.modal.(*promptModal)
	if pm == nil || len(pm.extras) != 1 || pm.extras[0].key != 'c' {
		t.Fatalf("a named bookmark's prompt should carry the alt+c clear button: %+v", pm)
	}
	pm.extras[0].run(a)
	if b, ok := tab.BookmarkAt(4); !ok || b.Label != "" || !strings.Contains(a.statusMsg, "Cleared the name") || a.modal != nil {
		t.Errorf("clear: %+v %v flash=%q modal=%T", b, ok, a.statusMsg, a.modal)
	}
	a.menuLabelBookmark()
	if pm := a.modal.(*promptModal); len(pm.extras) != 0 {
		t.Error("an unnamed bookmark has no name to clear — no button")
	}
	a.closeModal()

	parked := make([]editor.Bookmark, history.MaxBookmarks)
	for i := range parked {
		parked[i] = editor.Bookmark{Line: i}
	}
	a.bookmarks = map[string][]editor.Bookmark{"/elsewhere.go": parked}
	bmCaretTo(a, 0)
	a.menuLabelBookmark()
	if a.modal != nil || !strings.Contains(a.statusMsg, "limit") {
		t.Errorf("past the cap: modal=%T flash=%q", a.modal, a.statusMsg)
	}
	// An existing bookmark can still be renamed at the cap.
	bmCaretTo(a, 4)
	a.menuLabelBookmark()
	if _, ok := a.modal.(*promptModal); !ok {
		t.Errorf("renaming at the cap should still prompt, got %T", a.modal)
	}
	a.closeModal()
	a.bookmarks = nil

	a.closeTab(a.tabIndexOf(tab))
	a.labelBookmarkAt(tab, 4, "late")
	if !strings.Contains(a.statusMsg, "was closed") {
		t.Errorf("closed tab flash = %q", a.statusMsg)
	}
	if bms := a.bookmarks[aPath]; len(bms) != 1 || bms[0].Label != "" {
		t.Errorf("a closed tab's parked bookmark must not be renamed: %+v", bms)
	}
}

// TestBookmarkLabel_ParkedPersistedAndRestored pins that the name rides
// every home: parked on close, written to the history database, and
// back on the reopened tab of a fresh app.
func TestBookmarkLabel_ParkedPersistedAndRestored(t *testing.T) {
	a, aPath, _ := bmTestApp(t)
	dbPath := historyPathFn(a.rootDir)
	bmCaretTo(a, 2)
	a.menuLabelBookmark()
	bmSubmitPrompt(t, a, "entry")
	a.closeTab(a.activeTab)
	if bms := a.bookmarks[aPath]; len(bms) != 1 || bms[0].Label != "entry" {
		t.Fatalf("parked = %+v", bms)
	}
	h, err := history.Load(a.rootDir, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Bookmarks()[aPath]; len(got) != 1 || got[0].Label != "entry" {
		t.Fatalf("on disk = %+v", got)
	}

	b := newTestApp(t, a.rootDir)
	historyPathFn = func(string) string { return dbPath }
	b.loadBookmarks()
	b.openFile(aPath)
	if bm, ok := b.activeTabPtr().BookmarkAt(2); !ok || bm.Label != "entry" {
		t.Errorf("restored = %+v %v", bm, ok)
	}
}

// TestEditorContext_LabelRowOnlyOnABookmarkedLine pins the right-click
// twin: offered on a bookmarked line, absent on a plain one.
func TestEditorContext_LabelRowOnlyOnABookmarkedLine(t *testing.T) {
	a, _, _ := bmTestApp(t)
	a.draw()
	m := openEditorContextAt(t, a, 9, 2)
	if contextRowIndex(m, "Label bookmark") >= 0 {
		t.Error("a plain line should not offer Label bookmark…")
	}
	a.closeModal()
	a.activeTabPtr().ToggleBookmark(2)
	m = openEditorContextAt(t, a, 9, 2)
	i := contextRowIndex(m, "Label bookmark")
	if i < 0 {
		t.Fatalf("no Label bookmark row in %v", m.items)
	}
	a.closeModal()
	m.items[i].action(a)
	if _, ok := a.modal.(*promptModal); !ok {
		t.Errorf("the row should open the label prompt, got %T", a.modal)
	}
}
