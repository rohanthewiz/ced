// =============================================================================
// File: internal/history/books.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Books: where the reader stopped in each folder read as a book
// (app/book.go) — the page, and the source line at the top of it. Stored
// here because it is the bookmarks' kind of fact, a place in THIS
// checkout, and has to outlive closing the book.
//
//	books(dir PK, page, line, last)
//
// The line is a SOURCE line, not a display row: rows depend on the window's
// width, and a book left on a laptop is picked up on a monitor.
//
// `last` orders the books by use. Each place this instance touched is
// stamped past the highest number stored, inside the write's transaction,
// so sibling editors merge the way recent files do (db.go): a book this
// instance never opened is never written.
//
// Paths are relative inside the repository, the repository's own root
// being ".", and absolute outside it.

package history

import (
	"database/sql"
	"fmt"
	"sort"
)

// MaxBooks caps the places kept; the least recently read go first.
const MaxBooks = 50

// BookPlace is where a book was left: Page is absolute, Line 0-based.
type BookPlace struct {
	Page string
	Line int
}

// bookRow is a place with its stored order.
type bookRow struct {
	BookPlace
	last int64
}

// encodeBook is encodeFile with the root spelled ".": a repository that is
// itself a book must find its place again after being moved.
func (h *History) encodeBook(dir string) string {
	if rel, ok := relInside(h.root, dir); ok {
		return rel
	}
	return dir
}

// BookPlace returns where the book at dir was left.
func (h *History) BookPlace(dir string) (BookPlace, bool) {
	r, ok := h.books[dir]
	return r.BookPlace, ok
}

// LastBook returns the folder read most recently, "" when there is none.
func (h *History) LastBook() string {
	if n := len(h.bookTouched); n > 0 {
		return h.bookTouched[n-1]
	}
	best, last := "", int64(-1)
	for dir, r := range h.books {
		if r.last > last || (r.last == last && dir < best) {
			best, last = dir, r.last
		}
	}
	return best
}

// SetBookPlace records where the book at dir is now, making it the most
// recent one.
func (h *History) SetBookPlace(dir string, p BookPlace) {
	if dir == "" || p.Page == "" {
		return
	}
	p.Line = max(p.Line, 0)
	if n := len(h.bookTouched); n > 0 && h.bookTouched[n-1] == dir && h.books[dir].BookPlace == p {
		return
	}
	h.books[dir] = bookRow{BookPlace: p, last: h.books[dir].last}
	kept := h.bookTouched[:0]
	for _, d := range h.bookTouched {
		if d != dir {
			kept = append(kept, d)
		}
	}
	h.bookTouched = append(kept, dir)
}

// readBooks reads the stored rows.
func (h *History) readBooks(q interface {
	Query(string, ...any) (*sql.Rows, error)
}) (map[string]bookRow, error) {
	rows, err := q.Query(`SELECT dir, page, line, last FROM books`)
	if err != nil {
		return nil, fmt.Errorf("read books: %w", err)
	}
	defer rows.Close()
	out := map[string]bookRow{}
	for rows.Next() {
		var dir, page string
		var line, last int64
		if err := rows.Scan(&dir, &page, &line, &last); err != nil {
			return nil, fmt.Errorf("read book row: %w", err)
		}
		if dir != "" && page != "" {
			out[h.decodeFile(dir)] = bookRow{BookPlace{h.decodeFile(page), max(int(line), 0)}, last}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read books: %w", err)
	}
	return out, nil
}

// writeBooks stamps and stores the places touched since the last write,
// then trims the table to MaxBooks.
func (h *History) writeBooks(tx *sql.Tx) error {
	if len(h.bookTouched) == 0 {
		return nil
	}
	stored, err := h.readBooks(tx)
	if err != nil {
		return err
	}
	var top int64
	for _, r := range stored {
		top = max(top, r.last)
	}
	for _, dir := range h.bookTouched {
		top++
		r := h.books[dir]
		r.last = top
		stored[dir] = r
		if _, err := tx.Exec(`INSERT INTO books (dir, page, line, last) VALUES ($1, $2, $3, $4)
			ON CONFLICT (dir) DO UPDATE SET page = excluded.page, line = excluded.line, last = excluded.last`,
			h.encodeBook(dir), h.encodeFile(r.Page), int64(r.Line), top); err != nil {
			return fmt.Errorf("write book %s: %w", dir, err)
		}
	}
	if len(stored) <= MaxBooks {
		return nil
	}
	dirs := make([]string, 0, len(stored))
	for d := range stored {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool { return stored[dirs[i]].last > stored[dirs[j]].last })
	for _, d := range dirs[MaxBooks:] {
		if _, err := tx.Exec(`DELETE FROM books WHERE dir = $1`, h.encodeBook(d)); err != nil {
			return fmt.Errorf("trim books: %w", err)
		}
	}
	return nil
}
