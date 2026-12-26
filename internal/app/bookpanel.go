// =============================================================================
// File: internal/app/bookpanel.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// bookpanel.go is book mode's CONTENTS panel: the book's pages under their
// parts and, below the page being read, that page's own sections. A click
// goes there.
//
// It is an ordinary tool window (toolwindow.go), with the generic header,
// and by default takes the file tree's edge: the two answer the same
// question, "where am I and what is around it", about different things, and
// a reader wants the book's answer. The tree is given back when the panel is
// closed (bookGiveBackTree).
//
// Rows are DERIVED on every ask (bookRows) from the book and the preview's
// own layout, never stored: the sections change with the page, their rows
// with the window, and the mark with every scroll. Both sources are cached
// where they live, so a draw costs a walk over them.
//
// The panel holds no keyboard focus. Its keyboard twin is the "Go to
// chapter…" picker, which filters as well.

package app

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// bookRowKind says what a contents row is, which decides its look and what
// a click on it does.
type bookRowKind int

const (
	bookRowPart    bookRowKind = iota // a part's name; not clickable
	bookRowPage                       // a page of the book
	bookRowSection                    // a section of the page being read
	bookRowNote                       // the "there is more" line
)

// bookRow is one line of the panel. page is the page's index; line, for a
// section, its display row in the preview. here marks the reader's place.
type bookRow struct {
	kind bookRowKind
	text string
	page int
	line int
	here bool
}

// bookRows lists the contents as they stand.
func (a *App) bookRows() []bookRow {
	b := a.book.book
	if b == nil {
		return nil
	}
	cur, part := a.bookIndex(), ""
	rows := make([]bookRow, 0, len(b.Pages)+16)
	for i, p := range b.Pages {
		// A page after the last part and outside it (an appendix) gets a
		// blank row, or it would read as that part's last chapter.
		if p.Part != part {
			rows = append(rows, bookRow{kind: bookRowPart, text: p.Part, page: i})
		}
		part = p.Part
		rows = append(rows, bookRow{kind: bookRowPage, text: p.Title, page: i, here: i == cur})
		if i == cur {
			rows = append(rows, a.bookSections(i)...)
		}
	}
	if b.Truncated {
		rows = append(rows, bookRow{kind: bookRowNote, text: fmt.Sprintf("…more than these %d", len(b.Pages))})
	}
	return rows
}

// bookSections lists the second-level headings of page i, empty unless it is
// the page on screen. The one being read is the last to have reached the top
// of the pane or, at the end of the page where none can any more, the last
// one visible.
func (a *App) bookSections(i int) []bookRow {
	t, at := a.bookPage()
	if at != i {
		return nil
	}
	_, _, _, eh := a.editorRect()
	mdRows := a.markdownRows(t)
	reach := t.MDScroll + 1
	if t.MDScroll > 0 && t.MDScroll >= t.MDMaxScroll(len(mdRows), eh) {
		reach = t.MDScroll + eh - 1
	}
	var out []bookRow
	here := -1
	for n, r := range mdRows {
		if r.Level != 2 {
			continue
		}
		if n <= reach {
			here = len(out)
		}
		out = append(out, bookRow{kind: bookRowSection, page: i, line: n,
			text: strings.TrimSpace(string(r.Runes))})
	}
	if here >= 0 {
		out[here].here = true
	}
	return out
}

// -----------------------------------------------------------------------------
// The tool window
// -----------------------------------------------------------------------------

// showBookTool is the registry's show hook. With no book open it picks up
// the one read last in this project; it refuses when there is none, or when
// that one is gone.
func (a *App) showBookTool() bool {
	if a.book.book == nil {
		last := a.repoHistory().LastBook()
		if a.toolLayoutLoading || last == "" {
			a.flashUnlessLoading(bookNoneMsg)
			return false
		}
		if err := a.loadBook(last); err != nil {
			a.flash(bookErrorText(last, err))
			return false
		}
		a.book.place, _ = a.repoHistory().BookPlace(last)
	}
	a.book.open, a.book.follow = true, ""
	return true
}

// flashUnlessLoading flashes msg except while a saved layout is coming back,
// when nobody has asked for anything.
func (a *App) flashUnlessLoading(msg string) {
	if !a.toolLayoutLoading {
		a.flash(msg)
	}
}

// bookTookDock settles the file tree after showTool tried the panel. shown
// is whether it came up, and tree whether the tree was up before its edge
// was claimed: a refusal must not cost the user their tree, and a success
// remembers to give it back.
func (a *App) bookTookDock(shown, tree bool) {
	if !shown {
		a.sidebarShown = tree
		return
	}
	// After a restart nobody knows what stood here before; on the tree's
	// own edge, the tree is the answer that is nearly always right.
	a.book.tookTree = tree && !a.sidebarShown ||
		a.toolLayoutLoading && a.toolDock(toolBook) == a.toolDock(toolProject)
}

// bookGiveBackTree returns the edge to the file tree when the panel is
// CLOSED. Not in the registry's hide hook, which also runs when another tool
// claims the edge and must then find it empty.
func (a *App) bookGiveBackTree() {
	took := a.book.tookTree
	a.book.tookTree = false
	if _, busy := a.visibleTool(a.toolDock(toolProject)); took && !busy {
		a.sidebarShown = true
	}
}

// menuToggleBookContents is the ≡ row for the panel.
func (a *App) menuToggleBookContents() {
	a.closeMenu()
	a.toggleTool(toolBook)
}

// bookContentsToggleLabel names the state the row switches to.
func (a *App) bookContentsToggleLabel() string {
	if a.toolOpen(toolBook) {
		return "Hide book contents"
	}
	return "Show book contents"
}

// bookHeaderTitle is what the generic header adds after "Contents".
func (a *App) bookHeaderTitle() string {
	if a.book.book == nil {
		return ""
	}
	return fmt.Sprintf(" · %d/%d", a.bookIndex()+1, len(a.book.book.Pages))
}

// bookPanelContains reports whether (x, y) is in the panel's body; its
// header is routed before this.
func (a *App) bookPanelContains(x, y int) bool {
	if !a.book.open {
		return false
	}
	px, py, pw, ph := a.toolBodyRect(toolBook)
	return x >= px && x < px+pw && y >= py && y < py+ph
}

// bookPanelScroll is the wheel over the panel.
func (a *App) bookPanelScroll(delta int) {
	_, _, _, ph := a.toolBodyRect(toolBook)
	a.book.scroll = min(max(a.book.scroll+delta, 0), max(len(a.bookRows())-ph, 0))
}

// bookPanelPress goes to the row under a click.
func (a *App) bookPanelPress(x, y int) {
	_, py, _, _ := a.toolBodyRect(toolBook)
	rows := a.bookRows()
	i := a.book.scroll + y - py
	if i < 0 || i >= len(rows) {
		return
	}
	switch r := rows[i]; r.kind {
	case bookRowPage:
		a.bookJump(r.page)
	case bookRowSection:
		// Filed for Go back like any jump inside a page.
		if t, at := a.bookPage(); at == r.page {
			if from, ok := a.currentNavLoc(); ok {
				a.recordNav(from)
			}
			t.MDScrollTo(r.line)
		}
	}
}

// bookFollowReader scrolls the panel to the reader's place, but only when it
// has CHANGED since the last time: a panel wheeled away to look at a later
// part must not snap back on the next frame.
func (a *App) bookFollowReader(rows []bookRow, ph int) {
	at := -1
	for i, r := range rows {
		if r.here {
			at = i // the section's row wins over its page's, coming after it
		}
	}
	if at < 0 {
		return
	}
	key := fmt.Sprintf("%d/%d/%d", rows[at].page, rows[at].kind, rows[at].line)
	if key == a.book.follow {
		return
	}
	a.book.follow = key
	if at < a.book.scroll || at >= a.book.scroll+ph {
		a.book.scroll = at - ph/3
	}
}

// drawBookPanel paints the panel's body.
func (a *App) drawBookPanel() {
	px, py, pw, ph := a.toolBodyRect(toolBook)
	if pw <= 0 || ph <= 0 {
		return
	}
	rows := a.bookRows()
	a.bookFollowReader(rows, ph)
	a.bookPanelScroll(0) // clamp, for a book or a window that shrank
	th := a.theme
	base := tcell.StyleDefault.Background(th.SidebarBG)
	for y := 0; y < ph; y++ {
		var r bookRow
		st, indent := base, 0
		if i := a.book.scroll + y; i < len(rows) {
			r = rows[i]
			switch r.kind {
			case bookRowPart:
				st, indent = base.Foreground(th.Muted).Bold(true), 1
			case bookRowPage:
				st, indent = base.Foreground(th.Text), 3
				if r.here {
					st = base.Background(th.LineHL).Foreground(th.Accent).Bold(true)
				}
			case bookRowSection:
				st, indent = base.Foreground(th.Muted), 6
				if r.here {
					st = base.Foreground(th.Accent)
				}
			case bookRowNote:
				st, indent = base.Foreground(th.Muted), 3
			}
		}
		for x := px; x < px+pw; x++ {
			a.screen.SetContent(x, py+y, ' ', nil, st)
		}
		if r.here && r.kind == bookRowPage {
			drawAt(a.screen, px+1, py+y, "▸", st)
		}
		// The last column stays free for the overflow markers.
		drawStatusText(a.screen, px+indent, py+y, pw-indent-1, elide(r.text, max(pw-indent-1, 1)), st)
	}
}
