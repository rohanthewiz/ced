// =============================================================================
// File: internal/app/book.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// book.go is BOOK MODE: reading a folder of markdown files as one book.
// internal/book decides which files are its pages and in what order; the
// pages are drawn by the ordinary markdown preview; this file turns them.
// The contents panel is bookpanel.go.
//
//	┌─ Contents · 5/20 ───┬──────────────────────────────────────────┐
//	│ One Prompt, Two La… │        5. A little Go                    │
//	│ Part Two            │        ━━━━━━━━━━━━━━━━━━━━━━━━━         │
//	│   4. It is just a … │                                          │
//	│ ▸ 5. A little Go    │        You need surprisingly little …    │
//	│       Values        │                                          │
//	│       Functions     │                                          │
//	│   6. Which langua…  │ ‹ 4. It is just a shell   5 of 20   6. … › │
//	└─────────────────────┴──────────────────────────────────────────┘
//
// Decisions:
//
//   - A PAGE IS A TAB, in the preview every markdown file has. Selecting,
//     following links, folding, going back and flipping to the source
//     (Esc v, or a double-click on the line to fix) all work in a book
//     because nothing about them changed.
//
//   - ONE READING TAB. Twenty chapters must not leave twenty tabs behind,
//     so turning the page closes the page the book opened before it and
//     puts the new one in its place on the strip. Only that one: a tab the
//     user opened, edited, or flipped to its source is theirs and stays
//     (bookMayClose). So does one that the pane beside shows, as the page
//     or as its source.
//
//   - THE BOOK IS WHAT IS OPEN, not a mode the editor is in. Its keys and
//     its footer apply exactly while the tab in front is a page of it in
//     preview (bookPage); on any other tab ced is as it was, and the book
//     waits with its place kept.
//
//   - NO LEADER, per CLAUDE.md. ← and → had no meaning in a preview, and
//     Space / PgDn read on into the next chapter at the end of one, which
//     makes one key enough for a whole book.
//
// The place (page + source line) is held here, handed to the repository's
// history as it moves (history/books.go) and written with it at Close.
// Whether a book was open at all is the session's to remember, beside the
// tabs (session.Entry.Book).

package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/book"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/history"
)

const (
	// bookMeasure is a page's text width on a wide window. Lines much
	// longer than this are hard to track back from; it stops a little past
	// 80 because code hard-wraps, and code samples are written to 80.
	bookMeasure = 84
	// bookMinRows is the editor height below which the footer gives its
	// row back to the text.
	bookMinRows = 8
)

// bookState is the open book, or its zero value.
type bookState struct {
	book  *book.Book
	stamp bookStamp

	// tab is the page the BOOK opened, the one the next page may replace.
	// nil when the page on screen was the user's own tab.
	tab *editor.Tab
	// place is where the reader is, as last handed to the history.
	place history.BookPlace

	// The contents panel (bookpanel.go). follow is the row key it last
	// scrolled to, and tookTree that it stands where the file tree was.
	open     bool
	scroll   int
	follow   string
	tookTree bool
}

// bookStamp is what bookRefresh compares to notice a chapter added, or the
// contents list rewritten: the files a book's order comes from
// (book.OrderFiles) with their times. Their names are in it, so that one
// created or deleted while the book is open counts as well.
type bookStamp string

// -----------------------------------------------------------------------------
// Opening and closing
// -----------------------------------------------------------------------------

// ctxReadAsBook is the file tree's door, on a folder with markdown in it.
func ctxReadAsBook(a *App, n *filetree.Node) { a.readBook(n.Path, "") }

// menuReadBook is the ≡ door: a prompt, because the book worth reading is
// often in another project, where the tree does not reach.
func (a *App) menuReadBook() {
	a.closeMenu()
	a.promptReadBook(a.bookPathSeed(), "")
}

// promptReadBook asks for the folder, with Tab completing the path the way
// Open file… does (openfile.go). note is a refusal's reason.
func (a *App) promptReadBook(initial, note string) {
	a.openModal(&promptModal{
		title:        "Read a folder as a book",
		hint:         openPathHint,
		field:        newTextField(initial),
		callback:     func(app *App, v string) { app.readBookTyped(v) },
		complete:     func(app *App, v string) (string, string) { return app.completeOpenPath(v) },
		completeNote: note,
	})
}

// bookPathSeed is the prompt's initial value: the folder last clicked when
// it could be a book, else the book read last, else what Open file… offers.
func (a *App) bookPathSeed() string {
	dir := a.repoHistory().LastBook()
	if a.hasActiveSubfolder() && book.HasPages(a.activeFolder) {
		dir = a.activeFolder
	}
	if dir == "" {
		return a.openPathSeed()
	}
	return strings.TrimSuffix(displayPath(dir), "/") + "/"
}

// readBookTyped is the prompt's callback. A markdown file is taken as "this
// folder, from this page"; anything else bounces back with the reason.
func (a *App) readBookTyped(value string) {
	path := a.expandOpenPath(strings.TrimSpace(value))
	info, err := os.Stat(path)
	switch {
	case err != nil:
		a.promptReadBook(value, "No such folder")
	case info.IsDir():
		if err := a.readBook(path, ""); err != nil {
			a.promptReadBook(value, bookErrorText(path, err))
		}
	case book.IsPage(path) && info.Mode().IsRegular():
		_ = a.readBook(filepath.Dir(path), path)
	default:
		a.promptReadBook(value, "Not a folder of markdown files")
	}
}

// bookErrorText says why a folder can't be read as a book.
func bookErrorText(dir string, err error) string {
	if errors.Is(err, book.ErrNoPages) {
		return "No markdown files in " + filepath.Base(dir) + string(filepath.Separator)
	}
	return "Can't read it: " + err.Error()
}

// readBook opens the folder at dir as a book: at page when one is named,
// else where the reader left it, else at the cover.
func (a *App) readBook(dir, page string) error {
	dir = absolutePathFor(dir)
	if err := a.loadBook(dir); err != nil {
		a.flash(bookErrorText(dir, err))
		return err
	}
	b := a.book.book
	place, resumed := a.repoHistory().BookPlace(dir)
	if page != "" {
		place, resumed = history.BookPlace{Page: page}, false
	}
	i := b.PageIndex(place.Page)
	if i < 0 {
		i, resumed = 0, false
	}
	t := a.bookOpenPage(i)
	if t == nil {
		return nil // openFile said why
	}
	a.showTool(toolBook)
	t.MDScrollToLine(0)
	msg := "Reading " + b.Title + " — ← → turn the page, space reads on"
	if resumed && (i > 0 || place.Line > 0) {
		t.MDScrollToLine(place.Line)
		msg = "Reading " + b.Title + " from where you left it"
	}
	if b.Truncated {
		msg = fmt.Sprintf("Reading the first %d pages of %s — the folder holds more", len(b.Pages), b.Title)
	}
	a.flash(msg)
	return nil
}

// loadBook makes the folder at dir the open book, without showing any of
// it. The page the previous book opened is put away with it.
func (a *App) loadBook(dir string) error {
	b, err := book.Load(dir)
	if err != nil {
		return err
	}
	if old := a.book.book; old != nil && old.Dir != dir {
		a.bookPutAwayTab(nil)
		a.book.place = history.BookPlace{}
	}
	a.book.book, a.book.stamp = b, bookStampOf(b)
	a.book.follow = ""
	a.bookStampTabs()
	return nil
}

// menuCloseBook ends the reading: the panel, the footer and the page the
// book opened all go. The place is kept for next time.
func (a *App) menuCloseBook() {
	a.closeMenu()
	b := a.book.book
	if b == nil {
		a.flash(bookNoneMsg)
		return
	}
	a.bookNotePlace()
	a.hideTool(toolBook)
	a.bookPutAwayTab(nil)
	a.book = bookState{}
	a.bookStampTabs()
	a.flash("Closed " + b.Title + " — your place is kept")
}

// bookNoneMsg is what every book row says with no book open.
const bookNoneMsg = "No book open — ≡ View ▸ Book ▸ Read a folder as a book…, or right-click a folder"

// -----------------------------------------------------------------------------
// Pages
// -----------------------------------------------------------------------------

// bookPage returns the page in front of the reader: the active tab, when it
// is a page of the open book being drawn as a preview, and its index. This
// is the one test of "is a book being read right now".
func (a *App) bookPage() (*editor.Tab, int) {
	if a.book.book == nil {
		return nil, -1
	}
	t := a.markdownTab()
	if t == nil {
		return nil, -1
	}
	i := a.book.book.PageIndex(t.Path)
	if i < 0 {
		return nil, -1
	}
	return t, i
}

// bookIndex is the page the reader is on or, from another tab, the one they
// left. -1 with no book open.
func (a *App) bookIndex() int {
	if a.book.book == nil {
		return -1
	}
	if _, i := a.bookPage(); i >= 0 {
		return i
	}
	return max(a.book.book.PageIndex(a.book.place.Page), 0)
}

// bookOpenPage shows page i and returns its tab, nil when it can't be
// opened. Where the page scrolls to is the caller's business.
func (a *App) bookOpenPage(i int) *editor.Tab {
	b := a.book.book
	if b == nil || i < 0 || i >= len(b.Pages) {
		return nil
	}
	path := b.Pages[i].Path
	a.bookNotePlace()
	wasOpen := a.hasTabForPath(path)
	// openFile takes a missing path for a new file (gotoNavLoc's guard).
	if !wasOpen {
		if _, err := os.Stat(path); err != nil {
			a.flash("That page is gone: " + a.relativePathFor(path))
			return nil
		}
	}
	a.openFile(path)
	t := a.activeTabPtr()
	if t == nil || t.Path != path || !t.MarkdownCapable() {
		return nil
	}
	t.SetMarkdownView(true)
	a.mdSelClear()
	if t != a.book.tab {
		a.bookPutAwayTab(t)
		if !wasOpen {
			a.book.tab = t
		}
	}
	a.bookStampTabs()
	a.statusMsg = "" // "Opened 05-a-little-go.md": the page says it better
	return t
}

// bookPutAwayTab closes the page the book opened last, if it is still the
// book's to close, and gives its place on the strip to next.
func (a *App) bookPutAwayTab(next *editor.Tab) {
	old := a.book.tab
	a.book.tab = nil
	idx := a.tabIndexOf(old)
	// A page in the pane beside is being read there. So is one whose source is:
	// the user split the editor on it, and closing a file closes it in both.
	beside := a.split.view != nil && old != nil && a.split.view.Doc == old.Doc
	if old == nil || old == next || idx < 0 || beside || !bookMayClose(old) {
		return
	}
	// A page just opened is at the end of the strip; moved beside the old
	// one, it inherits the slot when that closes. A page that was open
	// already stays where the user has it.
	if last := len(a.tabs) - 1; next != nil && a.tabs[last] == next && a.activeTab == last && idx < last {
		copy(a.tabs[idx+2:], a.tabs[idx+1:last])
		a.tabs[idx+1] = next
		a.activeTab = idx + 1
	}
	a.closeTab(idx)
}

// bookMayClose reports whether a page the book opened is untouched since:
// still a preview, and with no edit in it, saved or not — closing a tab
// drops its undo history.
func bookMayClose(t *editor.Tab) bool {
	return t != nil && !t.Dirty && t.IsMarkdownView() && t.UndoDepth() == 0
}

// bookTurn goes dir pages on, to the top of the page or, reading backwards
// across the join, to its end. It says so when the book has no such page.
func (a *App) bookTurn(dir int, toEnd bool) {
	if a.book.book == nil {
		a.flash(bookNoneMsg)
		return
	}
	i := a.bookIndex() + dir
	switch {
	case i < 0:
		a.flash("This is the first page")
		return
	case i >= len(a.book.book.Pages):
		a.flash("This is the last page")
		return
	}
	t := a.bookOpenPage(i)
	if t == nil {
		return
	}
	if toEnd {
		_, _, _, eh := a.editorRect()
		t.MDScrollTo(len(a.markdownRows(t)) - eh)
		return
	}
	t.MDScrollTo(0)
}

// menuBookNext and menuBookPrev are the ≡ twins of → and ←.
func (a *App) menuBookNext() {
	a.closeMenu()
	a.bookTurn(1, false)
}

// menuBookPrev turns back one page.
func (a *App) menuBookPrev() {
	a.closeMenu()
	a.bookTurn(-1, false)
}

// menuBookGoTo lists the pages in a picker: the keyboard's contents panel.
func (a *App) menuBookGoTo() {
	a.closeMenu()
	b := a.book.book
	if b == nil {
		a.flash(bookNoneMsg)
		return
	}
	cur := a.bookIndex()
	items := make([]paletteItem, 0, len(b.Pages))
	for i, p := range b.Pages {
		label := p.Title
		if p.Part != "" {
			label += "  ·  " + p.Part
		}
		if i == cur {
			label += "  (here)"
		}
		items = append(items, paletteItem{label: label, run: func(app *App) { app.bookJump(i) }})
	}
	a.openPicker("Go to chapter — "+b.Title, items)
}

// bookJump opens page i at its top.
func (a *App) bookJump(i int) {
	if t := a.bookOpenPage(i); t != nil {
		t.MDScrollTo(0)
	}
}

// bookFollowLink is openMarkdownTarget's first refusal: a link from one
// page of the book to another turns the page rather than adding a tab.
func (a *App) bookFollowLink(path, frag string) bool {
	if _, i := a.bookPage(); i < 0 {
		return false
	}
	i := a.book.book.PageIndex(path)
	if i < 0 {
		return false
	}
	t := a.bookOpenPage(i)
	if t == nil {
		return true // refused, and said why
	}
	t.MDScrollTo(0)
	if frag != "" {
		a.scrollMarkdownTo(t, frag)
	}
	return true
}

// bookReopen is Go back / Go forward's half: a page the book closed when it
// was turned comes back as the reading tab, in the place of the page that
// followed it. It reports false for anything else.
func (a *App) bookReopen(loc navLoc) bool {
	if !loc.mdView || a.book.book == nil {
		return false
	}
	i := a.book.book.PageIndex(loc.path)
	return i >= 0 && a.bookOpenPage(i) != nil
}

// handleBookKey claims the keys a page has on top of the preview's own.
// total is the page's row count and eh the pane's height.
func (a *App) handleBookKey(t *editor.Tab, ev *tcell.EventKey, total, eh int) bool {
	if p, _ := a.bookPage(); p != t || ev.Modifiers() != tcell.ModNone {
		return false
	}
	atEnd, atTop := t.MDScroll+eh >= total, t.MDScroll <= 0
	switch {
	case ev.Key() == tcell.KeyRight:
		a.bookTurn(1, false)
	case ev.Key() == tcell.KeyLeft:
		a.bookTurn(-1, false)
	case atEnd && (ev.Key() == tcell.KeyPgDn || ev.Key() == tcell.KeyRune && ev.Rune() == ' '):
		a.bookTurn(1, false)
	case atTop && ev.Key() == tcell.KeyPgUp:
		a.bookTurn(-1, true)
	default:
		return false
	}
	return true
}

// -----------------------------------------------------------------------------
// Upkeep
// -----------------------------------------------------------------------------

// bookAfterEvent runs after every event: it gives the book's pages their
// measure, whichever door previewed them, and keeps the reader's place.
func (a *App) bookAfterEvent() {
	if a.book.book == nil {
		return
	}
	a.bookStampTabs()
	a.bookNotePlace()
}

// bookStampTabs sets the reading measure on the open book's pages and takes
// it off every other tab.
func (a *App) bookStampTabs() {
	for _, t := range a.tabViews() {
		if t.MDMeasure = 0; a.book.book.PageIndex(t.Path) >= 0 {
			t.MDMeasure = bookMeasure
		}
	}
}

// bookNotePlace hands the history the page and line in front of the reader
// when they have moved. Off the book it does nothing: looking something up
// in another tab is not leaving one's place.
func (a *App) bookNotePlace() {
	t, i := a.bookPage()
	if i < 0 {
		return
	}
	p := history.BookPlace{Page: t.Path, Line: t.MDTopLine(a.markdownRows(t))}
	if p != a.book.place {
		a.book.place = p
		a.repoHistory().SetBookPlace(a.book.book.Dir, p)
	}
}

// bookStampOf reads a book's stamp from disk; a missing file has no time.
func bookStampOf(b *book.Book) bookStamp {
	var st strings.Builder
	for _, path := range b.OrderFiles() {
		st.WriteString(path)
		if fi, err := os.Stat(path); err == nil {
			fmt.Fprintf(&st, " %d", fi.ModTime().UnixNano())
		}
		st.WriteByte('\n')
	}
	return bookStamp(st.String())
}

// bookRefresh re-reads the folder when a chapter came or went or the cover
// changed. It rides the tree's refresh tick: some twenty stats at most, and
// only with a book open. A folder that no longer reads as a book keeps the last list.
func (a *App) bookRefresh() {
	old := a.book.book
	if old == nil || bookStampOf(old) == a.book.stamp {
		return
	}
	a.book.stamp = bookStampOf(old)
	if b, err := book.Load(old.Dir); err == nil {
		a.book.book, a.book.stamp = b, bookStampOf(b)
		a.bookStampTabs()
	}
}

// restoreBook reopens the book the last session had open, before its layout
// and tabs come back: the contents panel needs a book to list. Quiet when
// the folder is gone.
func (a *App) restoreBook(dir string) {
	if dir == "" || a.loadBook(dir) != nil {
		return
	}
	a.book.place, _ = a.repoHistory().BookPlace(dir)
}

// restoreBookPage puts the reader's page back to being one, once the tabs
// are up; a restored tab comes back as source. Not in a split: both of its
// views are as they were left already (restoreSplit), and the page's file may
// well be the source beside it.
func (a *App) restoreBookPage() {
	defer a.bookStampTabs()
	t := a.tabForPath(a.book.place.Page)
	if a.book.book == nil || t == nil || a.book.book.PageIndex(t.Path) < 0 {
		return
	}
	a.book.tab = t
	if !a.inSplit(t) {
		t.SetMarkdownView(true)
		t.MDScrollToLine(a.book.place.Line)
	}
}

// -----------------------------------------------------------------------------
// The footer
// -----------------------------------------------------------------------------

// bookFooterRows is the height the footer takes off the bottom of the
// editor: one row while a page is in front and the pane, h rows without
// it, can spare one.
func (a *App) bookFooterRows(h int) int {
	if _, i := a.bookPage(); i < 0 || h < bookMinRows {
		return 0
	}
	return 1
}

// bookFooter is the footer's geometry and text, for draw, clicks and hover
// labels alike. A missing neighbour has a zero rect.
type bookFooter struct {
	x, y, w           int
	prev, count, next btnRect
	prevText, nextText,
	countText string
}

// bookFooterLayout measures the footer; ok is false while there is none.
// The count is centred and the titles share what is left, so the count
// stays put from page to page.
func (a *App) bookFooterLayout() (f bookFooter, ok bool) {
	ex, ey, ew, eh := a.editorRect()
	_, i := a.bookPage()
	if i < 0 || ew < 20 || a.bookFooterRows(a.editorBandRows()-a.findAllPanelHeight()) == 0 {
		return f, false
	}
	pages := a.book.book.Pages
	f = bookFooter{x: ex, y: ey + eh, w: ew}
	f.countText = fmt.Sprintf(" %d of %d ", i+1, len(pages))
	cw := runeLen(f.countText)
	f.count = btnRect{x: ex + (ew-cw)/2, y: f.y, w: cw}
	side := (ew-cw)/2 - 2
	if i > 0 && side > 4 {
		f.prevText = " ‹ " + elide(pages[i-1].Title, side-4) + " "
		f.prev = btnRect{x: ex, y: f.y, w: runeLen(f.prevText)}
	}
	if i+1 < len(pages) && side > 4 {
		f.nextText = " " + elide(pages[i+1].Title, side-4) + " › "
		w := runeLen(f.nextText)
		f.next = btnRect{x: ex + ew - w, y: f.y, w: w}
	}
	return f, true
}

// drawBookFooter paints the row under the page.
func (a *App) drawBookFooter() {
	f, ok := a.bookFooterLayout()
	if !ok {
		return
	}
	st := tcell.StyleDefault.Background(a.theme.SidebarBG).Foreground(a.theme.Muted)
	for x := f.x; x < f.x+f.w; x++ {
		a.screen.SetContent(x, f.y, ' ', nil, st)
	}
	link := st.Foreground(a.theme.Text)
	drawAt(a.screen, f.prev.x, f.y, f.prevText, link)
	drawAt(a.screen, f.count.x, f.y, f.countText, st)
	drawAt(a.screen, f.next.x, f.y, f.nextText, link)
}

// bookFooterPress routes a click on the footer, reporting whether it was
// one. The whole row is claimed, so a near miss does nothing.
func (a *App) bookFooterPress(x, y int) bool {
	f, ok := a.bookFooterLayout()
	if !ok || y != f.y || x < f.x || x >= f.x+f.w {
		return false
	}
	switch {
	case f.prev.contains(x, y):
		a.bookTurn(-1, false)
	case f.next.contains(x, y):
		a.bookTurn(1, false)
	case f.count.contains(x, y):
		a.menuBookGoTo()
	}
	return true
}

// bookButtonTips labels the footer's three buttons (buttontip.go).
func (a *App) bookButtonTips() []buttonTip {
	f, ok := a.bookFooterLayout()
	if !ok {
		return nil
	}
	tips := []buttonTip{{rect: f.count, text: []string{"Go to chapter…"}}}
	if f.prev.w > 0 {
		tips = append(tips, buttonTip{rect: f.prev, text: []string{"Previous chapter"}, keys: "←"})
	}
	if f.next.w > 0 {
		tips = append(tips, buttonTip{rect: f.next, text: []string{"Next chapter"}, keys: "→  or space at the end"})
	}
	return tips
}
