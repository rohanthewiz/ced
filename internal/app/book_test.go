// =============================================================================
// File: internal/app/book_test.go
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
	"github.com/rohanthewiz/ced/internal/session"
)

// bookApp opens a three-chapter book under <root>/docs, with its cover in
// front: README.md, 1-one.md, 2-two.md, 3-three.md. Every chapter is longer
// than the pane and has two sections.
func bookApp(t *testing.T) (*App, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "docs")
	chapter := func(name string) string {
		long := strings.Repeat("Some text to read.\n\n", 30)
		return "# " + name + "\n\n" + long + "## Early\n\n" + long + "## Late\n\nThe end.\n"
	}
	files := map[string]string{
		"README.md": "# My Book\n\n**Part A**\n\n1. [One](1-one.md)\n2. [Two](2-two.md)\n\n**Part B**\n\n3. [Three](3-three.md)\n",
		"1-one.md":  chapter("One") + "\n[on](2-two.md#late)\n",
		"2-two.md":  chapter("Two"), "3-three.md": chapter("Three"),
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := newTestApp(t, root)
	if err := a.readBook(filepath.Join(a.rootDir, "docs"), ""); err != nil {
		t.Fatalf("readBook: %v", err)
	}
	a.draw()
	return a, filepath.Join(a.rootDir, "docs")
}

// bookKey sends one key through the real dispatch and settles the frame.
func bookKey(a *App, k tcell.Key, r rune) {
	a.handleEvent(tcell.NewEventKey(k, r, tcell.ModNone))
	a.bookAfterEvent()
	a.draw()
}

// wantPage checks which file is in front, as a preview, and how many tabs
// are open.
func wantPage(t *testing.T, a *App, name string, tabs int) {
	t.Helper()
	p, _ := a.bookPage()
	if p == nil || filepath.Base(p.Path) != name || len(a.tabs) != tabs {
		var open []string
		for _, tab := range a.tabs {
			open = append(open, filepath.Base(tab.Path))
		}
		t.Fatalf("want page %s of %d tabs; tabs %v, active %d", name, tabs, open, a.activeTab)
	}
}

// TestReadBook_OpensTheCoverAndContents pins the way in: the cover in
// preview, the panel in the tree's place, and Close book putting it back.
func TestReadBook_OpensTheCoverAndContents(t *testing.T) {
	a, _ := bookApp(t)
	wantPage(t, a, "README.md", 1)
	if !a.toolOpen(toolBook) || a.sidebarShown {
		t.Error("the contents panel should stand where the tree was")
	}
	a.menuCloseBook()
	if a.book.book != nil || a.toolOpen(toolBook) || !a.sidebarShown || len(a.tabs) != 0 {
		t.Errorf("after closing: book %v, tree %v, %d tabs", a.book.book, a.sidebarShown, len(a.tabs))
	}
	a.menuBookNext()
	if a.statusMsg != bookNoneMsg {
		t.Errorf("with no book open: %q", a.statusMsg)
	}
}

// TestBookTurn_OneReadingTab pins the tab rule: the page read is replaced in
// its place on the strip, and the user's own tabs are never touched.
func TestBookTurn_OneReadingTab(t *testing.T) {
	a, dir := bookApp(t)
	other := filepath.Join(a.rootDir, "x.txt")
	if err := os.WriteFile(other, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(other)
	a.switchToTab(0)
	bookKey(a, tcell.KeyRight, 0)
	wantPage(t, a, "1-one.md", 2)
	if a.activeTab != 0 {
		t.Errorf("the new page is at %d, want the old one's place", a.activeTab)
	}
	bookKey(a, tcell.KeyLeft, 0)
	wantPage(t, a, "README.md", 2)
	bookKey(a, tcell.KeyLeft, 0)
	wantPage(t, a, "README.md", 2) // the first page: nowhere to go

	// A page the user edited is theirs, and so is one flipped to source.
	a.activeTabPtr().InsertString("x")
	bookKey(a, tcell.KeyRight, 0)
	wantPage(t, a, "1-one.md", 3)
	a.toggleMarkdownView()
	a.bookTurn(1, false)
	wantPage(t, a, "2-two.md", 4)
	if a.tabForPath(filepath.Join(dir, "1-one.md")) == nil {
		t.Error("the page open as source was closed")
	}
}

// TestBookKeys_ReadOnAcrossPages pins Space and PgUp at the joins: on at the
// end of a page, back to the END of the one before, and not in mid-page.
func TestBookKeys_ReadOnAcrossPages(t *testing.T) {
	a, _ := bookApp(t)
	a.bookJump(1)
	a.draw()
	bookKey(a, tcell.KeyRune, ' ')
	wantPage(t, a, "1-one.md", 1)
	tab := a.activeTabPtr()
	if tab.MDScroll == 0 {
		t.Fatal("space should have scrolled")
	}
	bookKey(a, tcell.KeyEnd, 0)
	bookKey(a, tcell.KeyRune, ' ')
	wantPage(t, a, "2-two.md", 1)
	if a.activeTabPtr().MDScroll != 0 {
		t.Error("a new page starts at its top")
	}
	bookKey(a, tcell.KeyPgUp, 0)
	wantPage(t, a, "1-one.md", 1)
	_, _, _, eh := a.editorRect()
	if tab, rows := a.activeTabPtr(), len(a.markdownRows(a.activeTabPtr())); tab.MDScroll != rows-eh {
		t.Errorf("scroll = %d, want the last screen, %d", tab.MDScroll, rows-eh)
	}
}

// TestBookLinks_TurnThePage pins links between chapters, fragment included,
// and Go back returning to the page and the row the link was on.
func TestBookLinks_TurnThePage(t *testing.T) {
	a, _ := bookApp(t)
	a.bookJump(1)
	a.draw()
	bookKey(a, tcell.KeyEnd, 0)
	from := a.activeTabPtr().MDScroll
	a.followMarkdownLink(a.activeTabPtr(), "2-two.md#late")
	wantPage(t, a, "2-two.md", 1)
	tab := a.activeTabPtr()
	if got := a.markdownRows(tab)[tab.MDScroll]; got.Anchor != "late" {
		t.Errorf("landed on %q", string(got.Runes))
	}
	a.navBack()
	wantPage(t, a, "1-one.md", 1)
	if got := a.activeTabPtr().MDScroll; got != from {
		t.Errorf("back at row %d, want %d", got, from)
	}
	a.navForward()
	wantPage(t, a, "2-two.md", 1)
}

// TestReadBook_ResumesWhereItWasLeft pins the saved place through a close,
// a write to disk, and a fresh App.
func TestReadBook_ResumesWhereItWasLeft(t *testing.T) {
	a, dir := bookApp(t)
	a.bookJump(2)
	a.draw()
	bookKey(a, tcell.KeyPgDn, 0)
	line := a.activeTabPtr().MDTopLine(a.markdownRows(a.activeTabPtr()))
	if line == 0 {
		t.Fatal("fixture: the page did not scroll")
	}
	a.menuCloseBook()
	a.writeHistory()

	b := newTestAppSharing(t, a)
	if got := b.bookPathSeed(); !strings.HasSuffix(got, "/docs/") {
		t.Errorf("the prompt offers %q", got)
	}
	if err := b.readBook(dir, ""); err != nil {
		t.Fatal(err)
	}
	b.draw()
	wantPage(t, b, "2-two.md", 1)
	if got := b.activeTabPtr().MDTopLine(b.markdownRows(b.activeTabPtr())); got != line {
		t.Errorf("resumed at line %d, want %d", got, line)
	}
}

// newTestAppSharing is a second App on the first one's root, reading the
// history and session files the first one wrote.
func newTestAppSharing(t *testing.T, a *App) *App {
	t.Helper()
	hist, state := historyPathFn, sessionStatePathFn
	b := newTestApp(t, a.rootDir)
	historyPathFn, sessionStatePathFn = hist, state
	return b
}

// TestBookSession_Restores pins the restart: the panel, the page as a
// preview at its line, and the tree handed back when the panel is closed.
func TestBookSession_Restores(t *testing.T) {
	a, _ := bookApp(t)
	a.sessionStore = &session.Store{}
	a.bookJump(3)
	a.draw()
	bookKey(a, tcell.KeyPgDn, 0)
	line := a.book.place.Line
	e := a.sessionEntry()
	a.writeHistory()

	b := newTestAppSharing(t, a)
	b.sessionStore = &session.Store{}
	b.sessionStore.Record(e)
	b.restoreSession()
	b.draw()
	wantPage(t, b, "3-three.md", 1)
	if !b.toolOpen(toolBook) || b.sidebarShown || b.book.place.Line != line || b.book.tab != b.tabs[0] {
		t.Errorf("restored: panel %v, tree %v, place %+v", b.toolOpen(toolBook), b.sidebarShown, b.book.place)
	}
	b.hideTool(toolBook)
	if !b.sidebarShown {
		t.Error("closing the panel should bring the tree back")
	}
}

// TestBookSession_FolderGone pins the quiet failure: no book, and the tree
// not lost to a panel that has nothing to show.
func TestBookSession_FolderGone(t *testing.T) {
	a, dir := bookApp(t)
	e := a.sessionEntry()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	b := newTestAppSharing(t, a)
	b.sessionStore = &session.Store{}
	b.sessionStore.Record(e)
	b.sidebarShown = true
	b.restoreSession()
	if b.book.book != nil || b.toolOpen(toolBook) {
		t.Error("a book came back from a missing folder")
	}
}

// TestBookMeasureAndFooter pins the page's shape: the text column is capped,
// the footer takes one editor row, and both go with the book.
func TestBookMeasureAndFooter(t *testing.T) {
	a, _ := bookApp(t)
	a.width, a.height = 200, 40
	a.screen.(tcell.SimulationScreen).SetSize(200, 40)
	a.draw()
	tab := a.activeTabPtr()
	_, _, ew, eh := a.editorRect()
	if _, w := tab.MDLayout(ew); w != bookMeasure {
		t.Errorf("text width = %d, want %d", w, bookMeasure)
	}
	if want := a.editorBandRows() - 1; eh != want {
		t.Errorf("editor height = %d, want %d", eh, want)
	}
	f, ok := a.bookFooterLayout()
	if !ok || f.prev.w != 0 || f.next.w == 0 || !strings.Contains(f.nextText, "1. One") || !strings.Contains(f.countText, "1 of 4") {
		t.Fatalf("footer = %+v, %v", f, ok)
	}
	if n := len(a.bookButtonTips()); n != 2 {
		t.Errorf("%d button labels, want 2", n)
	}
	if !a.bookFooterPress(f.next.x+1, f.y) {
		t.Error("the click was not claimed")
	}
	wantPage(t, a, "1-one.md", 1)

	// Too short a window gives the row back, and nothing is drawn there.
	a.height = bookMinRows + 1
	if _, ok := a.bookFooterLayout(); ok || a.bookFooterPress(f.next.x+1, a.height-2) {
		t.Error("a short window should have no footer")
	}
	a.height = 40
	a.toggleMarkdownView()
	if _, ok := a.bookFooterLayout(); ok {
		t.Error("the source of a page has no footer")
	}
}

// TestReadBookTyped pins the prompt: a refusal comes back with its reason, a
// page's own path opens the book there, and the tree row does the same job.
func TestReadBookTyped(t *testing.T) {
	a, dir := bookApp(t)
	a.menuCloseBook()
	empty := filepath.Join(a.rootDir, "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	for value, reason := range map[string]string{
		"nope": "No such folder", "empty": "No markdown files in empty/",
	} {
		a.readBookTyped(value)
		m, ok := a.modal.(*promptModal)
		if !ok || m.completeNote != reason {
			t.Errorf("%q: modal %T, want the prompt saying %q", value, a.modal, reason)
		}
		a.closeAllModals()
	}
	a.readBookTyped("docs/2-two.md")
	wantPage(t, a, "2-two.md", 1)
	a.menuCloseBook()
	n := a.tree.Root
	if n.Path != a.rootDir {
		t.Fatal("fixture")
	}
	ctxReadAsBook(a, n)
	if a.book.book == nil || a.book.book.Dir != a.rootDir {
		t.Errorf("the tree row read %v, want %s", a.book.book, filepath.Dir(dir))
	}
}

// TestBookRefresh_NoticesANewChapter pins the tick: a chapter written while
// the book is open joins it, with the page being read unmoved.
func TestBookRefresh_NoticesANewChapter(t *testing.T) {
	a, dir := bookApp(t)
	a.bookJump(3)
	before := a.book.book
	a.bookRefresh()
	if a.book.book != before {
		t.Error("nothing changed, yet the folder was read again")
	}
	if err := os.WriteFile(filepath.Join(dir, "4-four.md"), []byte("# Four\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.book.stamp = "" // a coarse clock may not have moved
	a.bookRefresh()
	if len(a.book.book.Pages) != 5 {
		t.Errorf("pages = %d, want 5", len(a.book.book.Pages))
	}
	wantPage(t, a, "3-three.md", 1)
}

// TestBookRefresh_NoticesTheNavChange pins the tick watching the mkdocs.yml a
// site's order comes from, which is outside the folder being read.
func TestBookRefresh_NoticesTheNavChange(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string, age time.Duration) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("docs/index.md", "# Site\n", time.Hour)
	write("docs/a.md", "", time.Hour)
	write("docs/b.md", "", time.Hour)
	write("mkdocs.yml", "nav:\n  - b.md\n  - a.md\n", time.Hour)
	a := newTestApp(t, root)
	if err := a.readBook(filepath.Join(a.rootDir, "docs"), ""); err != nil {
		t.Fatal(err)
	}
	second := func() string { return filepath.Base(a.book.book.Pages[1].Path) }
	if second() != "b.md" {
		t.Fatalf("the nav did not order the book: %s is second", second())
	}
	write("mkdocs.yml", "nav:\n  - a.md\n  - b.md\n", time.Minute)
	a.bookRefresh()
	if second() != "a.md" {
		t.Errorf("after the nav changed, %s is still second", second())
	}
	// One created while the book is open, nearer than the one in use, and
	// then taken away again.
	write("docs/mkdocs.yml", "docs_dir: .\nnav:\n  - b.md\n  - a.md\n", time.Minute)
	keepDirTime := func() { // the folder's own time must not be what gives it away
		at := time.Now().Add(-time.Hour)
		if err := os.Chtimes(filepath.Join(root, "docs"), at, at); err != nil {
			t.Fatal(err)
		}
	}
	keepDirTime()
	a.bookRefresh()
	if second() != "b.md" {
		t.Errorf("a new mkdocs.yml went unnoticed: %s is second", second())
	}
	if err := os.Remove(filepath.Join(root, "docs", "mkdocs.yml")); err != nil {
		t.Fatal(err)
	}
	keepDirTime()
	a.bookRefresh()
	if second() != "a.md" {
		t.Errorf("a deleted mkdocs.yml still counts: %s is second", second())
	}
}

// TestBookRefresh_NoticesTheFirstNav pins an mkdocs.yml written above the
// folder when there was none: nothing the book was made of has changed.
func TestBookRefresh_NoticesTheFirstNav(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"index.md", "a.md", "b.md"} {
		writeFileAt(t, root, "docs/"+name, "")
	}
	a := newTestApp(t, root)
	if err := a.readBook(filepath.Join(a.rootDir, "docs"), ""); err != nil {
		t.Fatal(err)
	}
	writeFileAt(t, root, "mkdocs.yml", "nav:\n  - b.md\n  - a.md\n")
	a.bookRefresh()
	if got := filepath.Base(a.book.book.Pages[1].Path); got != "b.md" {
		t.Errorf("%s is second, want the new nav's b.md", got)
	}
}

// TestBookGoTo_ListsThePages pins the keyboard's contents.
func TestBookGoTo_ListsThePages(t *testing.T) {
	a, _ := bookApp(t)
	a.menuBookGoTo()
	m, ok := a.modal.(*paletteModal)
	if !ok || len(m.matches) != 4 || !strings.Contains(m.matches[0].item.label, "(here)") {
		t.Fatalf("modal %T", a.modal)
	}
	run := m.matches[3].item.run
	a.closeAllModals()
	run(a)
	wantPage(t, a, "3-three.md", 1)
}

// TestMarkdownFold_ClickAndEnter pins the app's half of a collapsible block:
// its summary opens it in place, with no file or browser involved.
func TestMarkdownFold_ClickAndEnter(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	openMD(t, a, "x.md", "<details>\n<summary>Answers</summary>\n\nForty-two\n\n</details>\n")
	a.toggleMarkdownView()
	a.draw()
	tab := a.activeTabPtr()
	has := func() bool {
		for _, r := range a.markdownRows(tab) {
			if strings.Contains(string(r.Runes), "Forty-two") {
				return true
			}
		}
		return false
	}
	if has() {
		t.Fatal("the answer should start hidden")
	}
	a.handleEvent(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	a.handleEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if !has() {
		t.Error("Tab, Enter should open it")
	}
	ex, ey, ew, _ := a.editorRect()
	left, _ := tab.MDLayout(ew)
	row := 0
	for i, r := range a.markdownRows(tab) {
		if len(r.Links) > 0 {
			row = i
		}
	}
	x, y := ex+left+3, ey+row-tab.MDScroll
	a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	a.handleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	if has() || len(a.tabs) != 1 {
		t.Error("a click should close it again")
	}
	if got := mdLinkTipText(editor.MDFoldPrefix + "0"); strings.Contains(got, "ced-fold") {
		t.Errorf("label = %q", got)
	}
}
