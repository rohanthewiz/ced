// =============================================================================
// File: internal/app/booksearch_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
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
)

// searchedBook is bookApp with "needle" on two of its pages, one hit of them
// in a closed block, and the results list open for it.
func searchedBook(t *testing.T) (*App, string, *findAllModal) {
	t.Helper()
	a, dir := bookApp(t)
	filler := strings.Repeat("Some text to read.\n\n", 30)
	for name, body := range map[string]string{
		"1-one.md":   "# One\n\n" + filler + "A `need`le, see [x](needle.md).\n\n" + filler,
		"3-three.md": "# Three\n\n" + filler + "<details>\n<summary>S</summary>\n\nthe needle\n\n</details>\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return a, dir, findInBook(t, a, "needle")
}

// findInBook runs a search through the goroutine and the event it posts.
func findInBook(t *testing.T, a *App, query string) *findAllModal {
	t.Helper()
	a.startBookSearch(query, a.findOptions())
	awaitBookSearch(t, a)
	a.draw()
	m, _ := a.modal.(*findAllModal)
	return m
}

// awaitBookSearch runs the main loop until no search is out.
func awaitBookSearch(t *testing.T, a *App) {
	t.Helper()
	deadline := time.Now().Add(testWait)
	for a.projectSearchActive > 0 {
		if time.Now().After(deadline) {
			t.Fatal("the search never answered")
		}
		if !a.screen.HasPendingEvent() {
			time.Sleep(time.Millisecond)
			continue
		}
		a.handleEvent(a.screen.PollEvent())
	}
}

// TestFindInBook_ListsAndTurns pins the feature end to end: hits in reading
// order under their chapters' titles, and a pick turning to the page, in the
// one reading tab, with the hit on screen even out of a closed block.
func TestFindInBook_ListsAndTurns(t *testing.T) {
	a, _, m := searchedBook(t)
	if m == nil || len(m.rows) != 2 {
		t.Fatalf("list %+v, want two hits", m)
	}
	if m.rows[0].label != "1. One" || m.rows[1].label != "3. Three" || m.rows[0].text != "A needle, see x." {
		t.Errorf("rows %+v", m.rows)
	}
	if got := m.titleText(); got != `Find in book "needle"` {
		t.Errorf("title = %q", got)
	}
	wantPage(t, a, "README.md", 1)
	m.selectRow(a, 1)
	m.jumpToSelected(a) // a click: the list stays
	a.draw()
	wantPage(t, a, "3-three.md", 1)
	if a.modal != m || !screenHasText(t, a, "the needle") {
		t.Errorf("the hit is not on screen (list still up: %v)", a.modal == m)
	}
	m.selectRow(a, 0)
	m.accept(a) // Enter: it goes
	a.draw()
	wantPage(t, a, "1-one.md", 1)
	tab := a.activeTabPtr()
	if cur, total := tab.FindCount(); a.modal != nil || cur != 1 || total != 1 || !screenHasText(t, a, "A needle") {
		t.Errorf("after Enter: modal %v, hit %d of %d", a.modal, cur, total)
	}
	a.navBack()
	wantPage(t, a, "3-three.md", 1)
}

// TestFindInBook_RevertAndRerun pins the way back to a page the book has
// closed since, and ⟳ asking the book again rather than the project.
func TestFindInBook_RevertAndRerun(t *testing.T) {
	a, dir := bookApp(t)
	a.bookJump(2)
	a.draw()
	a.activeTabPtr().MDScroll = 5
	m := findInBook(t, a, "end")
	if m == nil || len(m.rows) != 3 {
		t.Fatalf("list %+v, want a hit a chapter", m)
	}
	m.jumpToSelected(a)
	a.draw()
	wantPage(t, a, "1-one.md", 1)
	m.revertLocation(a)
	wantPage(t, a, "2-two.md", 1)
	if got := a.activeTabPtr().MDScroll; got != 5 || a.modal != nil {
		t.Errorf("↺ went to row %d, want 5 with the list closed", got)
	}

	m = findInBook(t, a, "end")
	if err := os.WriteFile(filepath.Join(dir, "3-three.md"), []byte("# Three\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seq := a.projectSearchSeq
	m.rerun(a)
	if a.projectSearchSeq != seq+1 {
		t.Fatalf("⟳ started nothing: %q", a.statusMsg)
	}
	awaitBookSearch(t, a)
	if a.modal != modal(m) || len(m.rows) != 2 {
		t.Errorf("⟳ left %T with %d rows, want the same list with two", a.modal, len(m.rows))
	}
}

// TestFindInBook_ReadsOpenPagesFromTheirTabs pins the buffer-before-disk rule.
func TestFindInBook_ReadsOpenPagesFromTheirTabs(t *testing.T) {
	a, _ := bookApp(t)
	a.activeTabPtr().InsertString("unsaved words\n\n")
	if m := findInBook(t, a, "unsaved words"); m == nil || len(m.rows) != 1 {
		t.Errorf("the page's unsaved text was not searched: %+v", m)
	}
}

// TestFindInBook_Refusals pins the answers that open no list: no book, a bad
// pattern, no hit, a dialog in the way, a book closed or a search overtaken.
func TestFindInBook_Refusals(t *testing.T) {
	a, dir := bookApp(t)
	if m := findInBook(t, a, "zebra"); m != nil || !strings.Contains(a.statusMsg, "no occurrences") {
		t.Errorf("a miss: list %v, said %q", m, a.statusMsg)
	}
	a.startBookSearch("(", editor.FindOptions{Regex: true})
	if a.projectSearchActive != 0 || !strings.Contains(a.statusMsg, "bad regex") {
		t.Errorf("a bad pattern: %q", a.statusMsg)
	}
	ev := &bookSearchEvent{seq: a.projectSearchSeq, dir: dir, query: "x", hits: []bookHit{{page: a.book.book.Pages[0]}}}
	a.openPrompt("Name", "", "", func(*App, string) {})
	a.handleBookSearch(ev)
	if _, ok := a.modal.(*promptModal); !ok || !strings.Contains(a.statusMsg, "run it again") {
		t.Errorf("over a dialog: modal %T, said %q", a.modal, a.statusMsg)
	}
	a.closeModal()
	ev.seq--
	if a.handleBookSearch(ev); a.modal != nil {
		t.Error("an overtaken search opened its list")
	}
	ev.seq++
	a.menuCloseBook()
	if a.handleBookSearch(ev); a.modal != nil {
		t.Error("a list opened for a book that is closed")
	}
	a.menuFindInBook()
	if a.modal != nil || a.statusMsg != bookNoneMsg {
		t.Errorf("with no book: modal %T, said %q", a.modal, a.statusMsg)
	}
}

// TestBookSearchList_HasOnlyTheFilter pins the list's furniture: no replace
// box or button, and Tab leaving the filter instead of looking for one.
func TestBookSearchList_HasOnlyTheFilter(t *testing.T) {
	a, _, m := searchedBook(t)
	if f := m.fieldsLayout(a); f.replace.w != 0 || f.button.w != 0 || f.filter.w == 0 {
		t.Errorf("fields = %+v", f)
	}
	m.focus = findAllFocusFilter
	m.handleKey(a, keyEv(tcell.KeyTab, 0))
	if m.focus != findAllFocusList {
		t.Errorf("Tab went to field %d", m.focus)
	}
}

// TestBookSearchRows_KeepsTheHitInView pins the cut in front of a match deep
// in a paragraph.
func TestBookSearchRows_KeepsTheHitInView(t *testing.T) {
	text := strings.Repeat("word ", 50) + "needle after"
	r := bookSearchRows([]bookHit{{MDFound: editor.MDFound{Text: text, Col: 250, Width: 6}}})[0]
	if r.hit != rowLeadMax || string([]rune(r.text)[r.hit:r.hit+r.hitW]) != "needle" || !strings.HasSuffix(r.text, "after") {
		t.Errorf("row %+v", r)
	}
}
