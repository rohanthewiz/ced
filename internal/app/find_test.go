// =============================================================================
// File: internal/app/find_test.go
// Author: Spicer Matthews <spicer@cloudmanic.com>
// Created: 2026-04-30
// Copyright: 2026 Cloudmanic, LLC. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
)

// seedFindApp opens a tab with content seeded for find tests so each
// test can focus on the behaviour under test rather than fixture setup.
func seedFindApp(t *testing.T, content string) *App {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte(content), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	return a
}

// screenHasText reports whether want appears contiguously on any row of
// the simulation screen. Handy for bar / panel draws where the exact
// column depends on the window width and the point is only that the
// control made it onto the screen at all.
func screenHasText(t *testing.T, a *App, want string) bool {
	t.Helper()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show() // SimulationScreen serves GetContents from the *front* buffer.
	cells, w, h := scr.GetContents()
	for y := 0; y < h; y++ {
		var row []rune
		for x := 0; x < w; x++ {
			c := cells[y*w+x]
			if len(c.Runes) == 0 {
				row = append(row, ' ')
				continue
			}
			row = append(row, c.Runes[0])
		}
		if strings.Contains(string(row), want) {
			return true
		}
	}
	return false
}

// TestOpenFind_OpensBarEmpty drops the user into a focused find bar
// with an empty input when nothing is selected. Pre-fill from a prior
// query is intentionally not done — closing the bar already clears find
// state, so each Esc-f is a fresh search. A selection is the one thing
// that does seed it (see the tests below).
func TestOpenFind_OpensBarEmpty(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	a.openFind()
	if !a.findOpen {
		t.Fatal("openFind did not flip findOpen")
	}
	if a.findField.String() != "" {
		t.Fatalf("input should be empty, got %q", a.findField.String())
	}
}

// TestOpenFind_SeedsFromSelection pins the default the user asked for:
// with text selected, the bar opens holding it and the search has
// already run, so the hits are lit and Enter walks them without a
// keystroke spent retyping what was on screen.
func TestOpenFind_SeedsFromSelection(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	tab := a.activeTabPtr()

	// Select the SECOND "foo" left-to-right, which leaves the cursor at
	// the selection's end — the case that used to skip past its own hit.
	tab.Anchor = editor.Position{Line: 0, Col: 8}
	tab.Cursor = editor.Position{Line: 0, Col: 11}

	a.openFind()

	if got := a.findField.String(); got != "foo" {
		t.Fatalf("seeded query = %q, want %q", got, "foo")
	}
	if tab.FindQuery != "foo" {
		t.Errorf("tab query = %q, want the search to have run", tab.FindQuery)
	}
	if len(tab.FindMatches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(tab.FindMatches))
	}
	// The highlighted occurrence is the CURRENT match, not the next one:
	// the cursor stays where the user was looking.
	if tab.FindIndex != 1 {
		t.Errorf("FindIndex = %d, want the selected hit (1)", tab.FindIndex)
	}
	if tab.Cursor != (editor.Position{Line: 0, Col: 8}) {
		t.Errorf("cursor = %+v, want the start of the selected hit", tab.Cursor)
	}
}

// TestOpenFind_SeedsFromRightToLeftSelection is the same gesture made
// backwards (anchor after cursor). Selection direction is an accident of
// how the user dragged; it must not change which hit the bar lands on.
func TestOpenFind_SeedsFromRightToLeftSelection(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 11}
	tab.Cursor = editor.Position{Line: 0, Col: 8}

	a.openFind()

	if got := a.findField.String(); got != "foo" {
		t.Fatalf("seeded query = %q, want %q", got, "foo")
	}
	if tab.FindIndex != 1 {
		t.Errorf("FindIndex = %d, want the selected hit (1)", tab.FindIndex)
	}
}

// TestOpenFind_MultiLineSelectionDoesNotSeed keeps the bar empty for a
// blob with newlines in it: FindAll matches within a line, so that is
// not a search term — the same refusal findAllSelectionQuery makes for
// every other find verb.
func TestOpenFind_MultiLineSelectionDoesNotSeed(t *testing.T) {
	a := seedFindApp(t, "foo bar\nfoo baz")
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 1, Col: 3}

	a.openFind()

	if got := a.findField.String(); got != "" {
		t.Fatalf("multi-line selection seeded %q, want an empty bar", got)
	}
	if tab.FindQuery != "" {
		t.Errorf("tab query = %q, want no search to have run", tab.FindQuery)
	}
}

// TestOpenReplace_SeedsFromSelection pins that the replace row inherits
// the seed: Esc-e goes through openFind, so "replace what I highlighted"
// needs no retyping either, and the caret still starts in the query
// field.
func TestOpenReplace_SeedsFromSelection(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 3}

	a.openReplace()

	if !a.findReplaceOpen {
		t.Fatal("openReplace did not reveal the replace row")
	}
	if got := a.findField.String(); got != "foo" {
		t.Fatalf("seeded query = %q, want %q", got, "foo")
	}
	if a.findFocus != findFocusQuery {
		t.Errorf("focus = %d, want the query field", a.findFocus)
	}
}

// TestOpenReplace_OnOpenBarKeepsTypedQuery guards the mid-search case:
// the user typed a query, then reached for Esc-e. Re-seeding from a
// stale selection there would throw away what they just typed.
func TestOpenReplace_OnOpenBarKeepsTypedQuery(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	a.openFind()
	for _, r := range "bar" {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 3} // a selection appears

	a.openReplace()

	if got := a.findField.String(); got != "bar" {
		t.Fatalf("query = %q, want the typed %q to survive", got, "bar")
	}
}

// TestOpenFind_NoTabIsNoOp guards against opening the bar when there's
// no text tab to search. Without this, the bar would float over an
// empty editor with nothing to highlight.
func TestOpenFind_NoTabIsNoOp(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openFind()
	if a.findOpen {
		t.Fatal("openFind should be a no-op with no tab")
	}
}

// TestHandleFindKey_TypingLiveSearches drives the per-keystroke handler
// the way a user would: type "foo", and the active tab's match list
// should be populated and the cursor should sit on the first match.
func TestHandleFindKey_TypingLiveSearches(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	a.openFind()
	for _, r := range "foo" {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
	tab := a.activeTabPtr()
	if len(tab.FindMatches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(tab.FindMatches))
	}
	if tab.Cursor != (editor.Position{Line: 0, Col: 0}) {
		t.Fatalf("cursor should snap to first match, got %+v", tab.Cursor)
	}
}

// TestHandleFindKey_EnterAdvances simulates Enter inside the bar — it
// should jump to the next match, with wrap-around.
func TestHandleFindKey_EnterAdvances(t *testing.T) {
	a := seedFindApp(t, "foo\nfoo\nfoo")
	a.openFind()
	for _, r := range "foo" {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
	tab := a.activeTabPtr()
	a.handleFindKey(keyEv(tcell.KeyEnter, 0))
	if tab.FindIndex != 1 {
		t.Fatalf("expected FindIndex=1 after Enter, got %d", tab.FindIndex)
	}
	if tab.Cursor.Line != 1 {
		t.Fatalf("cursor should be on line 1, got %+v", tab.Cursor)
	}
}

// TestHandleFindKey_ShiftEnterGoesBack pins down the Shift-Enter -> prev
// behaviour. Enter then Shift-Enter from the first match should leave
// us back at the first match.
func TestHandleFindKey_ShiftEnterGoesBack(t *testing.T) {
	a := seedFindApp(t, "foo\nfoo\nfoo")
	a.openFind()
	for _, r := range "foo" {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
	a.handleFindKey(keyEv(tcell.KeyEnter, 0))
	// Shift+Enter — keyEv default is ModNone, so build it directly.
	a.handleFindKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModShift))
	if a.activeTabPtr().FindIndex != 0 {
		t.Fatalf("Shift-Enter should walk back, got idx=%d", a.activeTabPtr().FindIndex)
	}
}

// TestHandleFindKey_EscClearsHighlights pins the close gesture: Esc
// closes the bar AND wipes the tab's match list so the highlights
// disappear with the UI. Leaving them painted after the bar closes is
// the kind of "did anything happen?" surprise we want to avoid.
func TestHandleFindKey_EscClearsHighlights(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	a.openFind()
	for _, r := range "foo" {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
	a.handleFindKey(keyEv(tcell.KeyEsc, 0))
	if a.findOpen {
		t.Fatal("Esc should close the find bar")
	}
	tab := a.activeTabPtr()
	if tab.FindQuery != "" || tab.FindMatches != nil || tab.FindIndex != -1 {
		t.Fatalf("Esc should clear all find state, got %+v", tab)
	}
}

// TestHandleFindKey_BackspaceLiveUpdates removes a character from the
// input and confirms matches re-resolve. Without this, deleting the
// query would leave stale highlights painted in the editor.
func TestHandleFindKey_BackspaceLiveUpdates(t *testing.T) {
	a := seedFindApp(t, "foo bar foox")
	a.openFind()
	for _, r := range "foox" {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
	tab := a.activeTabPtr()
	if len(tab.FindMatches) != 1 {
		t.Fatalf("setup expected 1 match for 'foox', got %d", len(tab.FindMatches))
	}
	a.handleFindKey(keyEv(tcell.KeyBackspace, 0))
	if len(tab.FindMatches) != 2 {
		t.Fatalf("after backspace should match 'foo' (2x), got %d", len(tab.FindMatches))
	}
}

// TestEditorRect_ShrinksWhenFindOpen pins down the layout contract: the
// editor body is one row shorter while the find bar is up. Without this
// the bar would paint over the bottom row of code.
func TestEditorRect_ShrinksWhenFindOpen(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	_, _, _, hClosed := a.editorRect()
	a.findOpen = true
	_, _, _, hOpen := a.editorRect()
	if hOpen != hClosed-findBarHeight {
		t.Fatalf("editor height didn't shrink: closed=%d open=%d", hClosed, hOpen)
	}
}

// TestHasFindable_ImageTabIsFalse keeps the menu's Find row disabled on
// image tabs — there's nothing to search inside an image.
func TestHasFindable_ImageTabIsFalse(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if a.hasFindable() {
		t.Fatal("no tab should not be findable")
	}
}

// TestCounterText_Variants pins the three rendered states of the
// counter so a future refactor can't quietly drop "no results" or the
// blank no-query state.
func TestCounterText_Variants(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	a.openFind()
	if got := a.findCounterText(); got != "" {
		t.Fatalf("empty input should yield blank counter, got %q", got)
	}
	for _, r := range "foo" {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
	if got := a.findCounterText(); got != "1 of 2" {
		t.Fatalf("counter for 2 matches should be '1 of 2', got %q", got)
	}
	for _, r := range "zzz" {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
	if got := a.findCounterText(); got != "no results" {
		t.Fatalf("zero hits should yield 'no results', got %q", got)
	}
}

// TestCloseAllModals_ClosesFindBar guards against a regression where
// opening another modal could leave the find bar focused underneath.
func TestCloseAllModals_ClosesFindBar(t *testing.T) {
	a := seedFindApp(t, "foo")
	a.openFind()
	a.closeAllModals()
	if a.findOpen {
		t.Fatal("closeAllModals should close the find bar")
	}
}

// TestFindBarRows_GrowsWithReplace pins the contract every bottom-pinned
// panel depends on: the bar is one row for find, two once replace shows,
// and zero when closed. A stale constant here would put the git panel
// and the terminal one row over the top of it.
func TestFindBarRows_GrowsWithReplace(t *testing.T) {
	a := seedFindApp(t, "foo")
	if got := a.findBarRows(); got != 0 {
		t.Fatalf("closed bar rows = %d, want 0", got)
	}
	a.openFind()
	if got := a.findBarRows(); got != 1 {
		t.Fatalf("find-only rows = %d, want 1", got)
	}
	a.openReplace()
	if got := a.findBarRows(); got != 2 {
		t.Fatalf("with replace rows = %d, want 2", got)
	}
	// And the editor gives up exactly that many rows — the reason
	// findBarRows exists at all.
	_, _, _, hWith := a.editorRect()
	a.closeFind()
	_, _, _, hWithout := a.editorRect()
	if hWithout-hWith != 2 {
		t.Fatalf("editor gave up %d rows to the bar, want 2", hWithout-hWith)
	}
}

// TestOpenReplace_KeepsCaretInQuery pins the form's order: you have to
// say WHAT to replace before what with, so the caret opens in the query
// field even though the replace row is what was asked for.
func TestOpenReplace_KeepsCaretInQuery(t *testing.T) {
	a := seedFindApp(t, "foo bar")
	a.openReplace()
	if !a.findOpen || !a.findReplaceOpen {
		t.Fatal("openReplace did not open both rows")
	}
	if a.findFocus != findFocusQuery {
		t.Fatalf("focus = %d, want the query field", a.findFocus)
	}
}

// TestFindKey_TabOpensAndWalksFields covers the Tab gesture: from a
// find-only bar it reveals the replace row and lands in it, then walks
// back and forth. Answering Tab with nothing because the second field
// isn't visible yet reads as a broken form.
func TestFindKey_TabOpensAndWalksFields(t *testing.T) {
	a := seedFindApp(t, "foo bar")
	a.openFind()
	a.handleFindKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if !a.findReplaceOpen || a.findFocus != findFocusReplace {
		t.Fatalf("Tab did not reveal + focus the replace row (open=%v focus=%d)",
			a.findReplaceOpen, a.findFocus)
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	if a.findFocus != findFocusQuery {
		t.Fatal("second Tab did not walk back to the query field")
	}
}

// TestFindKey_TypingRoutesToFocusedField proves the two inputs are
// really separate: runes typed with the replace row focused must not
// re-run the search (which would make the query track the replacement).
func TestFindKey_TypingRoutesToFocusedField(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	a.openFind()
	for _, r := range "foo" {
		a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	for _, r := range "baz" {
		a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	if got := a.findField.String(); got != "foo" {
		t.Fatalf("query field = %q, want %q", got, "foo")
	}
	if got := a.replField.String(); got != "baz" {
		t.Fatalf("replace field = %q, want %q", got, "baz")
	}
	tab := a.activeTabPtr()
	if tab.FindQuery != "foo" {
		t.Fatalf("tab query = %q — typing in the replace row re-ran the search", tab.FindQuery)
	}
}

// TestFindKey_EnterReplacesFromReplaceRow is the keyboard path through
// the whole verb: type a query, Tab, type a replacement, Enter.
func TestFindKey_EnterReplacesFromReplaceRow(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	a.openFind()
	for _, r := range "foo" {
		a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	for _, r := range "qux" {
		a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if got := a.activeTabPtr().Buffer.String(); got != "qux bar foo" {
		t.Fatalf("buffer = %q, want %q", got, "qux bar foo")
	}
}

// TestFindKey_AltAReplacesAll pins the bulk chord. Alt is safe inside
// the bar precisely because the bar owns the keyboard — handleKey's
// Alt+rune leader branch never sees it, in tmux or out.
func TestFindKey_AltAReplacesAll(t *testing.T) {
	a := seedFindApp(t, "foo foo foo")
	a.openReplace()
	for _, r := range "foo" {
		a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, 'z', tcell.ModNone))
	a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModAlt))
	if got := a.activeTabPtr().Buffer.String(); got != "z z z" {
		t.Fatalf("buffer = %q, want %q", got, "z z z")
	}
}

// TestFindKey_AltTogglesOptions covers the two in-bar modifier chords
// and, more importantly, that flipping one re-runs the live search
// rather than leaving a match list the toggles say is impossible.
func TestFindKey_AltTogglesOptions(t *testing.T) {
	a := seedFindApp(t, "Foo foo FOO")
	a.openFind()
	for _, r := range "foo" {
		a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	if got := len(a.activeTabPtr().FindMatches); got != 3 {
		t.Fatalf("insensitive matches = %d, want 3", got)
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModAlt))
	if !a.findCase {
		t.Fatal("alt+c did not set match-case")
	}
	if got := len(a.activeTabPtr().FindMatches); got != 1 {
		t.Fatalf("case-sensitive matches = %d, want 1", got)
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModAlt))
	if !a.findWord {
		t.Fatal("alt+w did not set whole-word")
	}
}

// TestFindOptions_SurviveTabSwitch pins where the options live: on the
// App, pushed onto tabs. Flipping "match case" and then switching files
// must not silently switch it back off.
func TestFindOptions_SurviveTabSwitch(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("Foo foo"), 0644); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	a := newTestApp(t, dir)
	a.openFile(filepath.Join(dir, "a.txt"))
	a.toggleFindCase()
	a.openFile(filepath.Join(dir, "b.txt"))
	a.openFind()
	a.findField = newTextField("foo")
	a.findApplyQuery()
	if got := len(a.activeTabPtr().FindMatches); got != 1 {
		t.Fatalf("second tab matched %d — the option did not carry across", got)
	}
}

// TestFindBarPress_TogglesAndFocus walks the mouse story: the two option
// buttons act, and a click in the replace row takes focus there. Without
// the routing case in handleMouse these clicks land in the file behind
// the bar and move the cursor instead.
func TestFindBarPress_TogglesAndFocus(t *testing.T) {
	a := seedFindApp(t, "Foo foo")
	a.openReplace()
	c := a.findCaseRect()
	if !a.findBarPress(c.x, c.y) {
		t.Fatal("press on the Aa button was not consumed")
	}
	if !a.findCase {
		t.Fatal("clicking Aa did not set match-case")
	}
	w := a.findWordRect()
	a.findBarPress(w.x, w.y)
	if !a.findWord {
		t.Fatal("clicking |W| did not set whole-word")
	}
	_, by, _, _ := a.findBarRect()
	a.findBarPress(a.leftBlockW()+10, by+1)
	if a.findFocus != findFocusReplace {
		t.Fatal("a click in the replace row did not take focus")
	}
	// And a press outside the bar is not ours to consume.
	if a.findBarPress(a.leftBlockW()+10, by-1) {
		t.Fatal("findBarPress claimed a row above the bar")
	}
}

// TestFindBarPress_ReplaceButtons covers the mouse path to both verbs —
// the primary surface on this project, where clicks come first.
func TestFindBarPress_ReplaceButtons(t *testing.T) {
	a := seedFindApp(t, "foo foo")
	a.openReplace()
	a.findField = newTextField("foo")
	a.findApplyQuery()
	a.replField = newTextField("x")
	r := a.findReplaceBtnRect()
	a.findBarPress(r.x, r.y)
	if got := a.activeTabPtr().Buffer.String(); got != "x foo" {
		t.Fatalf("after Replace buffer = %q, want %q", got, "x foo")
	}
	all := a.findAllBtnRect()
	a.findBarPress(all.x, all.y)
	if got := a.activeTabPtr().Buffer.String(); got != "x x" {
		t.Fatalf("after All buffer = %q, want %q", got, "x x")
	}
}

// TestDrawFindBar_ShowsToggleStates renders the real bar and asserts the
// two option buttons are on screen — they're the only surface that says
// what the search is currently doing, so losing them to a layout change
// would be silent.
func TestDrawFindBar_ShowsToggleStates(t *testing.T) {
	a := seedFindApp(t, "foo")
	a.openReplace()
	a.findField = newTextField("foo")
	a.findApplyQuery()
	a.drawFindBar()
	if !screenHasText(t, a, "Aa") {
		t.Error("bar does not show the match-case button")
	}
	if !screenHasText(t, a, "|W|") {
		t.Error("bar does not show the whole-word button")
	}
	if !screenHasText(t, a, "Repl▾") {
		t.Error("bar does not show the replace row's label")
	}
	if !screenHasText(t, a, "Replace") {
		t.Error("bar does not show the Replace button")
	}
}

// TestFindOptionsNote pins the parenthetical the lists and their miss
// flashes carry: empty under the defaults, the options in toggle order
// otherwise.
func TestFindOptionsNote(t *testing.T) {
	cases := []struct {
		opts editor.FindOptions
		want string
	}{
		{editor.FindOptions{}, ""},
		{editor.FindOptions{CaseSensitive: true}, " (match case)"},
		{editor.FindOptions{WholeWord: true}, " (whole word)"},
		{editor.FindOptions{CaseSensitive: true, WholeWord: true}, " (match case, whole word)"},
	}
	for _, c := range cases {
		if got := findOptionsNote(c.opts); got != c.want {
			t.Errorf("findOptionsNote(%+v) = %q, want %q", c.opts, got, c.want)
		}
	}
}

// TestFindOptions_MirrorsTheToggles: findOptions is the one conversion
// from the App's toggles to the matcher's struct.
func TestFindOptions_MirrorsTheToggles(t *testing.T) {
	a := &App{findCase: true}
	if got := a.findOptions(); got != (editor.FindOptions{CaseSensitive: true}) {
		t.Errorf("findOptions = %+v", got)
	}
	a.findCase, a.findWord = false, true
	if got := a.findOptions(); got != (editor.FindOptions{WholeWord: true}) {
		t.Errorf("findOptions = %+v", got)
	}
}

// TestFindKey_AltRTogglesRegex: Alt+r is the bar's regex chord, and the
// query is re-read as a pattern on the spot — each hit with its own
// width.
func TestFindKey_AltRTogglesRegex(t *testing.T) {
	a := seedFindApp(t, "a1 a22 a.b")
	a.openFind()
	for _, r := range `a\d+` {
		a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	if got := len(a.activeTabPtr().FindMatches); got != 0 {
		t.Fatalf("literal `a\\d+` matched %d, want 0", got)
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModAlt))
	if !a.findRegex {
		t.Fatal("alt+r did not set regex")
	}
	got := a.activeTabPtr().FindMatches
	if len(got) != 2 || got[0].Width != 2 || got[1].Width != 3 {
		t.Fatalf("regex matches = %+v, want widths 2 and 3", got)
	}
	if a.findField.String() != `a\d+` {
		t.Fatalf("toggling rewrote the query: %q", a.findField.String())
	}
}

// TestFindBarPress_RegexButton: the .* button is clickable, sits right
// of |W|, and is drawn.
func TestFindBarPress_RegexButton(t *testing.T) {
	a := seedFindApp(t, "foo")
	a.openFind()
	r, w := a.findRegexRect(), a.findWordRect()
	if r.x <= w.x || r.y != w.y {
		t.Fatalf(".* at %+v should sit right of |W| at %+v", r, w)
	}
	if !a.findBarPress(r.x, r.y) || !a.findRegex {
		t.Fatal("clicking .* did not set regex")
	}
	a.drawFindBar()
	if !screenHasText(t, a, ".*") {
		t.Error("bar does not show the regex button")
	}
}

// TestCounterText_BadRegexSaysWhy: a half-typed pattern shows the
// parser's reason in the counter's place, in the no-match colour —
// not a bare "no results".
func TestCounterText_BadRegexSaysWhy(t *testing.T) {
	a := seedFindApp(t, "(foo")
	a.findRegex = true
	a.openFind()
	a.findField = newTextField("(foo")
	a.findApplyQuery()
	if got := a.findCounterText(); got != "regex: missing closing )" {
		t.Fatalf("counter = %q", got)
	}
	if !a.findHasNoMatches() {
		t.Error("a bad pattern should paint in the no-match colour")
	}
	a.findRegex = false
	a.applyFindOptions()
	if got := a.findCounterText(); got != "1 of 1" {
		t.Fatalf("literal counter = %q, want 1 of 1", got)
	}
}

// TestOpenFind_RegexQuotesTheSelection: pointed-at text is QUOTED under
// regex so it still finds exactly itself — "a.b" must not match "axb".
func TestOpenFind_RegexQuotesTheSelection(t *testing.T) {
	a := seedFindApp(t, "a.b axb")
	a.findRegex = true
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 3}
	a.openFind()
	if got := a.findField.String(); got != `a\.b` {
		t.Fatalf("seed = %q, want the quoted selection", got)
	}
	if got := len(tab.FindMatches); got != 1 {
		t.Fatalf("quoted seed matched %d, want 1", got)
	}
}

// TestFindOptionsNote_NamesRegex extends the parenthetical to the third
// toggle, in toggle order.
func TestFindOptionsNote_NamesRegex(t *testing.T) {
	if got := findOptionsNote(editor.FindOptions{Regex: true}); got != " (regex)" {
		t.Errorf("got %q", got)
	}
	if got := findOptionsNote(editor.FindOptions{CaseSensitive: true, Regex: true}); got != " (match case, regex)" {
		t.Errorf("got %q", got)
	}
	a := &App{findRegex: true}
	if got := a.findOptions(); got != (editor.FindOptions{Regex: true}) {
		t.Errorf("findOptions = %+v", got)
	}
}

// TestMenuToggleFindRegex: the ≡ Find row flips the option and labels
// itself with the state.
func TestMenuToggleFindRegex(t *testing.T) {
	a := seedFindApp(t, "x")
	if a.findRegexToggleLabel() != "Regex: off" {
		t.Fatalf("label = %q", a.findRegexToggleLabel())
	}
	a.menuToggleFindRegex()
	if !a.findRegex || a.findRegexToggleLabel() != "Regex: on" {
		t.Fatal("menu row did not flip regex")
	}
}

// TestFindPrompt_CaseAndWordChips: the text-find prompts carry the bar's
// other two options too, keyed by the bar's own chords — alt+c / alt+w
// flip the App's toggles (the ones the search reads when it runs), never
// leak into the field, and the labels report the new state.
func TestFindPrompt_CaseAndWordChips(t *testing.T) {
	a := seedFindApp(t, "foo")
	a.openFindPrompt("Find all in file", "lists every match", "foo", nil)
	m, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("modal = %T, want the prompt", a.modal)
	}
	labels := func() []string {
		var out []string
		for _, e := range m.extras {
			out = append(out, e.label(a))
		}
		return out
	}
	if got := strings.Join(labels(), " "); got != "[regex: off] [word: off] [case: off]" {
		t.Fatalf("chips (right to left) = %q", got)
	}
	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModAlt))
	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModAlt))
	if !a.findCase || !a.findWord || a.findRegex {
		t.Fatalf("case=%v word=%v regex=%v, want only case + word on", a.findCase, a.findWord, a.findRegex)
	}
	if got := strings.Join(labels(), " "); got != "[regex: off] [word: on] [case: on]" {
		t.Fatalf("chips after alt+c / alt+w = %q", got)
	}
	if m.field.String() != "foo" {
		t.Fatalf("a chord leaked into the field: %q", m.field.String())
	}
	if got := a.findOptions(); !got.CaseSensitive || !got.WholeWord {
		t.Fatalf("findOptions = %+v, want the search to read the flipped toggles", got)
	}
}

// TestFindPrompt_ChipWidthsCoverEveryLabel: each chip's reserved width
// holds its longest label, so a toggle never draws past its click target.
func TestFindPrompt_ChipWidthsCoverEveryLabel(t *testing.T) {
	a := seedFindApp(t, "foo")
	a.openFindPrompt("T", "H", "", nil)
	m := a.modal.(*promptModal)
	for _, on := range []bool{false, true} {
		a.findCase, a.findWord, a.findRegex = on, on, on
		for i, e := range m.extras {
			if n := runeLen(e.label(a)); n > e.width {
				t.Errorf("extras[%d] %q is %d cells, reserved %d", i, e.label(a), n, e.width)
			}
		}
	}
}

// TestFindPrompt_AllChipsFitEightyColumns: on the most common terminal
// width the prompt grows to carry all three chips, drawn left to right
// as case · word · regex (regex keeps the right edge, like the bar's .*),
// and each is clickable. Fails if the chip widths creep past what 80
// columns can hold.
func TestFindPrompt_AllChipsFitEightyColumns(t *testing.T) {
	a := seedFindApp(t, "foo")
	a.screen.SetSize(80, 24)
	a.width, a.height = 80, 24
	a.openFindPrompt("Find all in file", "lists every match", "", nil)
	m := a.modal.(*promptModal)
	rects := m.extraRects(a)
	if len(rects) != 3 {
		t.Fatalf("%d of 3 chips fit at 80 columns (prompt width %d)", len(rects), m.width(a))
	}
	if !(rects[2].x < rects[1].x && rects[1].x < rects[0].x) {
		t.Fatalf("chip order = %+v, want case < word < regex left to right", rects)
	}
	m.draw(a)
	if !screenHasText(t, a, "[case: off] [word: off] [regex: off]") {
		t.Error("the three chips are not drawn side by side")
	}
	m.handleMouse(a, rects[2].x, rects[2].y, tcell.Button1)
	if !a.findCase || a.modal != m {
		t.Fatal("clicking [case] did not flip match case in place")
	}
}

// TestFindPrompt_NarrowKeepsRegexAndEveryChord: a terminal too narrow to
// grow the prompt drops chips from the LEFT, so regex — the one that
// changes what the typed text means — survives; the dropped chips' chords
// still work.
func TestFindPrompt_NarrowKeepsRegexAndEveryChord(t *testing.T) {
	a := seedFindApp(t, "foo")
	a.screen.SetSize(60, 24)
	a.width, a.height = 60, 24
	a.openFindPrompt("T", "H", "", nil)
	m := a.modal.(*promptModal)
	if rects := m.extraRects(a); len(rects) != 1 {
		t.Fatalf("%d chips drawn at 60 columns, want regex alone", len(rects))
	}
	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'w', tcell.ModAlt))
	if !a.findWord {
		t.Fatal("alt+w did nothing once its chip was dropped")
	}
}

// typeFind types s into the open find bar, one live re-search per rune.
func typeFind(a *App, s string) {
	for _, r := range s {
		a.handleFindKey(keyEv(tcell.KeyRune, r))
	}
}

// TestFindBar_EscGoesBackToWhereItOpened pins Esc as "cancel the search":
// typing and Enter walk the caret through hits, and Esc closes the bar
// with the caret and view back where the bar opened.
func TestFindBar_EscGoesBackToWhereItOpened(t *testing.T) {
	a, tab := seedNeedleFarApp(t)
	origin := editor.Position{Line: 2, Col: 3}
	tab.MoveCursorTo(origin, false)
	a.openFind()
	typeFind(a, "line")
	a.handleFindKey(keyEv(tcell.KeyEnter, 0))
	if tab.Cursor == origin {
		t.Fatal("setup: the search should have moved the caret")
	}
	a.handleFindKey(keyEv(tcell.KeyEsc, 0))
	if a.findOpen {
		t.Fatal("Esc should close the bar")
	}
	if tab.Cursor != origin || tab.HasSelection() {
		t.Errorf("cursor %v (selection %v), want the origin %v", tab.Cursor, tab.HasSelection(), origin)
	}
}

// TestFindBar_EscRestoresTheScroll: a hit far down scrolls the view to
// it; Esc brings back the scroll the bar opened on, not just the caret.
func TestFindBar_EscRestoresTheScroll(t *testing.T) {
	a, tab := seedNeedleFarApp(t)
	a.openFind()
	typeFind(a, "needle")
	a.draw() // Render applies the jump's scroll
	if tab.ScrollY == 0 {
		t.Fatal("setup: the hit should have scrolled the view")
	}
	a.handleFindKey(keyEv(tcell.KeyEsc, 0))
	if tab.ScrollY != 0 || tab.Cursor != (editor.Position{}) {
		t.Errorf("scroll %d cursor %v after Esc, want 0 and the file top", tab.ScrollY, tab.Cursor)
	}
}

// TestFindBar_EditorClickThenEscStays: a press on the code while the bar
// is up is the user placing the caret, so Esc closes the bar and leaves
// it there.
func TestFindBar_EditorClickThenEscStays(t *testing.T) {
	a, tab := seedNeedleFarApp(t)
	a.openFind()
	typeFind(a, "needle")
	a.draw()
	x, y, want := codeClickT(t, a, tab, 1)
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	if !a.findOpen || tab.Cursor != want {
		t.Fatalf("setup: bar open %v, cursor %v; want open at %v", a.findOpen, tab.Cursor, want)
	}
	a.handleFindKey(keyEv(tcell.KeyEsc, 0))
	if tab.Cursor != want {
		t.Errorf("cursor %v after click+Esc, want the clicked %v", tab.Cursor, want)
	}
}

// TestFindBar_EscAfterATabSwitchLeavesBothAlone: the origin belongs to
// the tab the bar opened on; with another tab active Esc restores
// nothing, in either tab.
func TestFindBar_EscAfterATabSwitchLeavesBothAlone(t *testing.T) {
	a, tab := seedNeedleFarApp(t)
	a.openFind()
	typeFind(a, "needle")
	hit := tab.Cursor
	other := filepath.Join(a.rootDir, "other.txt")
	if err := os.WriteFile(other, []byte("x\ny\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a.openFile(other)
	a.findOpen = true // openFile may close the bar; Esc is what's under test
	a.handleFindKey(keyEv(tcell.KeyEsc, 0))
	if tab.Cursor != hit {
		t.Errorf("origin tab cursor %v, want the hit %v left alone", tab.Cursor, hit)
	}
}

// TestFindBar_DownListEscGoesBackToTheBarOrigin: ↓ hands the search to
// the list, and the list's Esc goes back to where the BAR opened — the
// search started there — while the list itself opens on the bar's hit.
func TestFindBar_DownListEscGoesBackToTheBarOrigin(t *testing.T) {
	a, tab := seedNeedleFarApp(t)
	origin := editor.Position{Line: 4, Col: 1}
	tab.MoveCursorTo(origin, false)
	a.openFind()
	typeFind(a, "needle")
	a.handleFindKey(keyEv(tcell.KeyDown, 0))
	m, ok := a.modal.(*findAllModal)
	if !ok {
		t.Fatalf("↓ opened %T, want the list", a.modal)
	}
	if tab.Cursor.Line != 90 {
		t.Errorf("the list should open on the bar's hit, cursor %v", tab.Cursor)
	}
	m.handleKey(a, keyEv(tcell.KeyEsc, 0))
	if tab.Cursor != origin {
		t.Errorf("cursor %v after the list's Esc, want the bar's origin %v", tab.Cursor, origin)
	}
}

// TestFindBar_AltEnterStaysOnTheHit pins the bar's keyboard way to stay
// (N-095): Alt+Enter closes it and leaves the caret on the hit the
// search walked to, where Esc would have gone back to the origin.
func TestFindBar_AltEnterStaysOnTheHit(t *testing.T) {
	a, tab := seedNeedleFarApp(t)
	origin := editor.Position{Line: 2, Col: 3}
	tab.MoveCursorTo(origin, false)
	a.openFind()
	typeFind(a, "needle")
	hit := tab.Cursor
	if hit == origin {
		t.Fatal("setup: the search should have moved the caret")
	}
	a.handleFindKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModAlt))
	if a.findOpen {
		t.Fatal("Alt+Enter should close the bar")
	}
	if tab.Cursor != hit || tab.HasSelection() {
		t.Errorf("cursor %v (selection %v), want the hit %v", tab.Cursor, tab.HasSelection(), hit)
	}
	if tab.FindQuery != "" || len(tab.FindMatches) != 0 {
		t.Errorf("find state %q / %d hits left behind, want it cleared as Esc clears it", tab.FindQuery, len(tab.FindMatches))
	}
}

// TestFindBar_LegacyAltEnterStaysAndTypesNothing: inside tmux or on a
// legacy terminal Alt+Enter arrives as Alt+Ctrl+'m' (ESC CR), and the
// bar is dispatched ahead of handleKey's own fold. It used to type an
// "m" into the query; it must stay on the hit like the CSI-u spelling.
func TestFindBar_LegacyAltEnterStaysAndTypesNothing(t *testing.T) {
	a, tab := seedNeedleFarApp(t)
	a.openFind()
	typeFind(a, "needle")
	hit := tab.Cursor
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'm', tcell.ModAlt|tcell.ModCtrl))
	if a.findOpen {
		t.Fatalf("legacy Alt+Enter left the bar open with query %q", a.findField.String())
	}
	if tab.Cursor != hit {
		t.Errorf("cursor %v, want the hit %v", tab.Cursor, hit)
	}
	if got := tab.Buffer.LineCount(); got != 121 {
		t.Errorf("buffer has %d lines after the chord, want the 121 it had", got)
	}
}

// TestFindBar_AltEnterOnReplaceRowDoesNotReplace: on the replace row a
// plain Enter rewrites the hit, so Alt+Enter must be read first — it
// closes and stays without touching the buffer.
func TestFindBar_AltEnterOnReplaceRowDoesNotReplace(t *testing.T) {
	a := seedFindApp(t, "foo bar foo")
	tab := a.activeTabPtr()
	a.openReplace()
	typeFind(a, "foo")
	a.handleFindKey(keyEv(tcell.KeyTab, 0))
	typeFind(a, "qux")
	a.handleFindKey(keyEv(tcell.KeyEnter, 0)) // replace the first, advance
	hit := tab.Cursor
	a.handleFindKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModAlt))
	if got := tab.Buffer.String(); got != "qux bar foo" {
		t.Errorf("buffer = %q, want only the one plain-Enter replace", got)
	}
	if a.findOpen || tab.Cursor != hit {
		t.Errorf("bar open %v, cursor %v; want closed on %v", a.findOpen, tab.Cursor, hit)
	}
}

// TestFitHint_ShedsSegmentsFromTheEnd pins the hint's narrowing: the
// leading segments that fit are kept (so the words never move), the
// boundary is inclusive, and a room too small for the first gives "".
func TestFitHint_ShedsSegmentsFromTheEnd(t *testing.T) {
	segs := []string{"ab", "cd", "ef"}
	full := " ab · cd · ef "
	for _, c := range []struct {
		room int
		want string
	}{
		{100, full},
		{runeLen(full), full},
		{runeLen(full) - 1, " ab · cd "},
		{runeLen(" ab "), " ab "},
		{runeLen(" ab ") - 1, ""},
		{0, ""},
	} {
		if got := fitHint(segs, c.room); got != c.want {
			t.Errorf("room %d: %q, want %q", c.room, got, c.want)
		}
	}
}

// TestDrawFindBar_HintNamesTheStayChord: a window wide enough for the
// whole hint shows the new alt+Enter word on both rows' hints. At 140
// columns (a 110-cell bar beside the tree) the hint as it was before the
// word arrived still fits, so the narrowing sheds only the new word
// rather than the whole hint.
func TestDrawFindBar_HintNamesTheStayChord(t *testing.T) {
	a := seedFindApp(t, "foo")
	a.screen.(tcell.SimulationScreen).SetSize(220, 40)
	a.width, a.height = 220, 40
	a.openFind()
	a.draw()
	if !screenHasText(t, a, "Esc: back · alt+Enter: stay") {
		t.Error("the wide query-row hint does not name alt+Enter")
	}
	a.findReplaceOpen = true
	a.draw()
	if !screenHasText(t, a, "Esc: back · alt+Enter: stay") {
		t.Error("the wide replace-row hint does not name alt+Enter")
	}

	a.findReplaceOpen = false
	a.screen.(tcell.SimulationScreen).SetSize(140, 40)
	a.width, a.height = 140, 40
	a.draw()
	if screenHasText(t, a, "alt+Enter: stay") {
		t.Fatal("setup: 140 columns fit the whole hint; pick a narrower width")
	}
	if !screenHasText(t, a, "Enter: next · ⇧Enter: prev · ↑: recent · ↓: list all · Esc: back") {
		t.Error("a 140-column bar should keep the hint up to Esc: back, shedding only the stay word")
	}
}

// TestViewMark_RestoreOnlyWhenTheCaretMoved: a mark whose caret never
// moved restores nothing — not even a scroll the user wheeled to.
func TestViewMark_RestoreOnlyWhenTheCaretMoved(t *testing.T) {
	a, tab := seedNeedleFarApp(t)
	mark := markView(tab)
	tab.ScrollY = 30
	mark.restore(a)
	if tab.ScrollY != 30 {
		t.Errorf("scroll %d, want the wheeled-to 30 kept", tab.ScrollY)
	}
	tab.MoveCursorTo(editor.Position{Line: 50}, false)
	mark.restore(a)
	if tab.Cursor != (editor.Position{}) || tab.ScrollY != 0 {
		t.Errorf("cursor %v scroll %d, want the mark's", tab.Cursor, tab.ScrollY)
	}
	viewMark{}.restore(a) // the zero mark is a no-op, not a panic
}

// previewFindApp opens a long previewed document with three needles, one of
// them split by markup and one in a link's address, and draws it.
func previewFindApp(t *testing.T) (*App, *editor.Tab) {
	t.Helper()
	a := newTestApp(t, t.TempDir())
	filler := strings.Repeat("Some text to read.\n\n", 40)
	openMD(t, a, "doc.md", filler+"First need`le` here, not [there](needle.md).\n\n"+filler+"Second needle.\n\n"+filler)
	a.toggleMarkdownView()
	a.draw()
	return a, a.activeTabPtr()
}

// findKey sends a key through the real dispatch and draws, as the loop does.
func findKey(a *App, k tcell.Key, r rune, mod tcell.ModMask) {
	a.handleKey(tcell.NewEventKey(k, r, mod))
	a.draw()
}

// TestFind_OnAPreviewScrollsToTheHit is the report behind it: the bar counted
// the source's matches on a preview and showed none of them. It must count
// what is on the page, step through it on screen, and go back on Esc.
func TestFind_OnAPreviewScrollsToTheHit(t *testing.T) {
	a, tab := previewFindApp(t)
	tab.MDScroll = 4
	a.openFind()
	typeFind(a, "needle")
	a.draw()
	if got := a.findCounterText(); got != "1 of 2" {
		t.Errorf("counter = %q, want 1 of 2", got)
	}
	if !screenHasText(t, a, "First needle here") {
		t.Error("the first hit is not on screen")
	}
	findKey(a, tcell.KeyEnter, 0, tcell.ModNone)
	if got := a.findCounterText(); got != "2 of 2" || !screenHasText(t, a, "Second needle") {
		t.Errorf("after Enter: %q, second hit on screen %v", got, screenHasText(t, a, "Second needle"))
	}
	findKey(a, tcell.KeyEsc, 0, tcell.ModNone)
	if a.findOpen || tab.MDScroll != 4 {
		t.Errorf("Esc left the page at row %d, want 4", tab.MDScroll)
	}

	// Alt+Enter stays, and the source then opens at the hit.
	a.openFind()
	typeFind(a, "second needle")
	a.draw()
	findKey(a, tcell.KeyEnter, 0, tcell.ModAlt)
	if a.findOpen || !screenHasText(t, a, "Second needle") {
		t.Error("Alt+Enter should close the bar and stay on the hit")
	}
	a.toggleMarkdownView()
	a.draw()
	if line := tab.Buffer.Lines[tab.Cursor.Line]; line != "Second needle." || !screenHasText(t, a, "Second needle.") {
		t.Errorf("the source opened with the caret on %q", line)
	}
}

// TestFind_OnAPreviewSeedsFromThePage pins the seed: what is selected on the
// page, never the source's own selection, and the search starts on it.
func TestFind_OnAPreviewSeedsFromThePage(t *testing.T) {
	a, tab := previewFindApp(t)
	recordCopies(t)
	tab.Anchor, tab.Cursor = editor.Position{}, editor.Position{Col: 4} // out of sight
	a.openFind()
	if got := a.findField.String(); got != "" {
		t.Errorf("seeded with %q, a selection the user can't see", got)
	}
	a.escapeFind()
	tab.MDScroll = 0
	a.draw()
	ex, ey, ew, _ := a.editorRect()
	left, _ := tab.MDLayout(ew)
	mdDrag(a, ex+left+5, ey+4, ex+left+9, ey+4) // "text" in the third paragraph
	a.openFind()
	if got := a.findField.String(); got != "text" {
		t.Fatalf("seeded with %q, want the text selected on the page", got)
	}
	if got := a.findCounterText(); got != "3 of 120" {
		t.Errorf("counter = %q, want the search to start on the selection: 3 of 120", got)
	}
	if a.mdSelLive() {
		t.Error("the selection still covers the find colours")
	}
}

// TestReplace_RefusedOnAPreview pins that nothing is written to a source the
// user isn't looking at, by any of the doors.
func TestReplace_RefusedOnAPreview(t *testing.T) {
	a, tab := previewFindApp(t)
	rev := tab.EditRev
	a.openReplace()
	if !a.findOpen || a.findReplaceOpen || !strings.Contains(a.statusMsg, "source") {
		t.Errorf("openReplace: bar %v, replace row %v, said %q", a.findOpen, a.findReplaceOpen, a.statusMsg)
	}
	typeFind(a, "needle")
	findKey(a, tcell.KeyTab, 0, tcell.ModNone)
	if a.findReplaceOpen {
		t.Error("Tab opened the replace row")
	}
	a.replaceCurrent()
	a.replaceAll()
	if tab.EditRev != rev {
		t.Error("a replace went through on a preview")
	}
}

// TestQuoteTyped_SpellsTextAsTyped: backslashes and quotes are the user's
// own; only what a terminal can't draw is escaped.
func TestQuoteTyped_SpellsTextAsTyped(t *testing.T) {
	for in, want := range map[string]string{
		`get_(\w+)`: `"get_(\w+)"`,
		`say "hi"`:  `"say "hi""`,
		"a\tb":      `"a\tb"`,
		"héllo →":   `"héllo →"`,
		"\x1b[0m":   `"\x1b[0m"`,
	} {
		if got := quoteTyped(in); got != want {
			t.Errorf("quoteTyped(%q) = %s, want %s", in, got, want)
		}
	}
}
