// =============================================================================
// File: internal/app/booksearch.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// booksearch.go is "Find in book": every place a query matches in the open
// book, in reading order, listed in the panel Find all in project uses.
//
// Find all in project can't stand in for it. It reads the source, so it finds
// words in link addresses and comments and misses a phrase with a code span
// in it; it orders by file name rather than by chapter; it opens files as
// source, in tabs; and it stops at the project, which a book often isn't in.
//
//	≡ View ▸ Book ▸ Find in book… ─▶ prompt ─▶ goroutine: each page's text,
//	                                             as drawn (editor.SearchMarkdown)
//	                                                    │
//	   page turned, blocks opened, ◀── a row picked ◀── list, by chapter
//	   hit on screen (bookLandOn)
//
// A hit is named by the source line its text starts on and its number among
// that line's hits. Unlike a row on the screen, that holds for a page nobody
// has laid out yet, whatever width it is then opened at.
//
// It shares the project search's generation counter: both end by opening the
// same list, so whichever was asked for last is the one that may.

package app

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rohanthewiz/ced/internal/book"
	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/history"
	"github.com/rohanthewiz/ced/internal/search"
)

// bookSearchLabelMax is how much of a chapter's title a result row shows.
// The list cuts labels at the FRONT, which suits a path and not a title.
const bookSearchLabelMax = 32

// bookHit is one result: a page of the book and the hit on it.
type bookHit struct {
	page book.Page
	editor.MDFound
}

// bookSearchEvent carries a finished search back to the main loop. dir says
// which book it was over.
type bookSearchEvent struct {
	when      time.Time
	seq       int
	dir       string
	query     string
	opts      editor.FindOptions
	hits      []bookHit
	truncated bool
}

// When satisfies the tcell.Event interface.
func (e *bookSearchEvent) When() time.Time { return e.when }

// menuFindInBook is the ≡ row: ask what to look for, seeded the way Find all in
// project is, with the text selected on the page first in line.
func (a *App) menuFindInBook() {
	a.closeMenu()
	if a.book.book == nil {
		a.flash(bookNoneMsg)
		return
	}
	seed := a.projectSearchSeed() // before the prompt closes the find bar
	a.openFindPrompt("Find in book", "searches every page", seed, func(app *App, v string) {
		app.startBookSearch(v, app.findOptions())
	})
}

// startBookSearch reads the book off the main loop and posts what it finds.
func (a *App) startBookSearch(query string, opts editor.FindOptions) {
	b := a.book.book
	if b == nil {
		a.flash(bookNoneMsg)
		return
	}
	if query == "" || a.screen == nil {
		return
	}
	if err := editor.FindQueryError(query, opts); err != nil {
		a.flash(fmt.Sprintf("Find in book: bad regex %s: %v", quoteTyped(query), err))
		return
	}
	// A page that is open is searched as it stands in its tab. The lines
	// are copied here because the goroutine may not look at a buffer.
	open := map[string][]string{}
	for _, t := range a.tabs {
		if t.MarkdownCapable() && b.PageIndex(t.Path) >= 0 {
			open[t.Path] = slices.Clone(t.Buffer.Lines)
		}
	}
	a.recordSearch(history.SearchFind, query)
	a.projectSearchSeq++
	a.projectSearchActive++
	ev := &bookSearchEvent{seq: a.projectSearchSeq, dir: b.Dir, query: query, opts: opts}
	scr, pages := a.screen, b.Pages
	go func() {
		defer crash.Recover()
		ev.hits, ev.truncated = searchBook(pages, open, query, opts)
		ev.when = time.Now()
		postResult(scr, ev)
	}()
}

// searchBook finds query on every page, in the book's order. open holds the
// lines of the pages that are not to be read from disk.
func searchBook(pages []book.Page, open map[string][]string, query string, opts editor.FindOptions) (hits []bookHit, truncated bool) {
	m, err := editor.NewMatcher(query, opts)
	if err != nil || m == nil {
		return nil, false
	}
	for _, p := range pages {
		lines, ok := open[p.Path]
		if !ok {
			buf := search.ReadFile(p.Path)
			if buf == nil {
				continue // gone, or no text: the other pages still count
			}
			lines = buf.Lines
		}
		for _, h := range editor.SearchMarkdown(lines, m) {
			if len(hits) == search.DefaultLimit {
				return hits, true
			}
			hits = append(hits, bookHit{page: p, MDFound: h})
		}
	}
	return hits, false
}

// handleBookSearch opens the list on the main loop, under the project
// search's rules: a superseded search is dropped, and one that lands while
// the user is in a dialog says so rather than taking the slot.
func (a *App) handleBookSearch(e *bookSearchEvent) {
	if a.projectSearchActive > 0 {
		a.projectSearchActive--
	}
	if e.seq != a.projectSearchSeq || a.book.book == nil || a.book.book.Dir != e.dir {
		return
	}
	if len(e.hits) == 0 {
		a.flash(fmt.Sprintf("Find in book: no occurrences of %s%s", quoteTyped(e.query), findOptionsNote(e.opts)))
	}
	if old := a.listAwaiting(); old != nil {
		old.refill(a, bookSearchRows(e.hits), e.truncated)
		return
	}
	if len(e.hits) == 0 {
		return
	}
	if a.modal != nil || a.menuOpen {
		a.flash(fmt.Sprintf("Find in book: %s for %s — run it again", plural(len(e.hits), "hit", "hits"), quoteTyped(e.query)))
		return
	}
	m := &findAllModal{
		query:     e.query,
		tabIdx:    -1, // no single tab behind this list
		project:   true,
		book:      true,
		truncated: e.truncated,
		opts:      e.opts,
		rows:      bookSearchRows(e.hits),
		filter:    newTextField(findAllFilterSeed(e.query, e.opts)),
		seed:      findAllFilterSeed(e.query, e.opts),
	}
	m.captureOrigin(a)
	// By place as well: the page the search was asked from is a tab the book
	// closes as soon as a hit on another page is opened.
	m.originLoc, _ = a.currentNavLoc()
	a.showProjectList(m)
}

// bookSearchRows builds one row per hit: the chapter, then the text around
// the match. The text is a whole paragraph, so what comes before the match
// is cut to rowLeadMax or the match would often be off the list's edge.
func bookSearchRows(hits []bookHit) []findAllRow {
	rows := make([]findAllRow, 0, len(hits))
	for _, h := range hits {
		rs := []rune(h.Text)
		lead := rowLead(string(rs[:h.Col]))
		rows = append(rows, findAllRow{
			line: h.Src, nth: h.Nth, width: h.Width,
			text: lead + strings.ReplaceAll(string(rs[h.Col:]), "\t", " "),
			hit:  utf8.RuneCountInString(lead), hitW: h.Width,
			path:  h.page.Path,
			label: elide(h.page.Title, bookSearchLabelMax),
		})
	}
	return rows
}

// bookLandOn turns to the page a row names and shows its hit, lit up with
// the others on that page until the list goes (projFindTints).
func (a *App) bookLandOn(m *findAllModal, r findAllRow) {
	if a.book.book == nil {
		a.flash(bookNoneMsg)
		return
	}
	i := a.book.book.PageIndex(r.path)
	if i < 0 {
		a.flash("That page is no longer in the book")
		return
	}
	t := a.bookOpenPage(i)
	if t == nil {
		return // refused, and said why
	}
	a.tintForProjectFind(t, m.query, m.opts)
	t.MDFocusFound(r.line, r.nth)
}
