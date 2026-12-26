// =============================================================================
// File: internal/history/books_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Tests for the book places: the round trip, which book was last, and two
// instances keeping each other's.

package history

import (
	"path/filepath"
	"testing"
)

// TestBooks_RoundTrip pins that a place comes back by absolute path, for a
// folder in the repository, the repository itself, and one outside it.
func TestBooks_RoundTrip(t *testing.T) {
	root, outside := repo(t), t.TempDir()
	h := mustLoad(t, root)
	want := map[string]BookPlace{
		filepath.Join(root, "docs"): {Page: filepath.Join(root, "docs", "02.md"), Line: 41},
		root:                        {Page: filepath.Join(root, "README.md")},
		outside:                     {Page: filepath.Join(outside, "a.md"), Line: 7},
	}
	for dir, p := range want {
		h.SetBookPlace(dir, p)
	}
	h.SetBookPlace("", BookPlace{Page: "x"}) // ignored
	h.SetBookPlace(root+"x", BookPlace{})    // ignored
	if !h.Dirty() {
		t.Fatal("a new place should make the history dirty")
	}
	mustWrite(t, h, root, nil)
	if h.Dirty() {
		t.Error("the history should be clean after the write")
	}
	back := mustLoad(t, root)
	if len(back.books) != len(want) {
		t.Errorf("loaded %d books, want %d", len(back.books), len(want))
	}
	for dir, p := range want {
		if got, ok := back.BookPlace(dir); !ok || got != p {
			t.Errorf("place in %s = %+v, %v, want %+v", dir, got, ok, p)
		}
	}
}

// TestBooks_LastBook pins the recency: the book touched last, before and
// after a write, and through a place that did not move.
func TestBooks_LastBook(t *testing.T) {
	root := repo(t)
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	h := mustLoad(t, root)
	if got := h.LastBook(); got != "" {
		t.Fatalf("LastBook of an empty history = %q", got)
	}
	place := func(dir string, line int) BookPlace { return BookPlace{filepath.Join(dir, "x.md"), line} }
	h.SetBookPlace(a, place(a, 1))
	h.SetBookPlace(b, place(b, 1))
	h.SetBookPlace(a, place(a, 1)) // same place, but read again
	if got := h.LastBook(); got != a {
		t.Errorf("before the write: LastBook = %q, want %q", got, a)
	}
	mustWrite(t, h, root, nil)
	if got := h.LastBook(); got != mustLoad(t, root).LastBook() || len(mustLoad(t, root).books) != 2 {
		t.Errorf("in memory %q, on disk %q", got, mustLoad(t, root).LastBook())
	}
	if got := mustLoad(t, root).LastBook(); got != a {
		t.Errorf("after the write: LastBook = %q, want %q", got, a)
	}
}

// TestBooks_TwoInstancesAdd pins the merge: each instance writes only the
// books it moved in, and the later write is the more recent book.
func TestBooks_TwoInstancesAdd(t *testing.T) {
	root := repo(t)
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	one, two := mustLoad(t, root), mustLoad(t, root)
	one.SetBookPlace(a, BookPlace{Page: filepath.Join(a, "1.md"), Line: 3})
	two.SetBookPlace(b, BookPlace{Page: filepath.Join(b, "1.md"), Line: 4})
	mustWrite(t, one, root, nil)
	mustWrite(t, two, root, nil)
	got := mustLoad(t, root)
	if len(got.books) != 2 || got.LastBook() != b {
		t.Errorf("books = %v, last = %q", got.books, got.LastBook())
	}
}

// TestBooks_Trimmed pins the cap: the least recently read go.
func TestBooks_Trimmed(t *testing.T) {
	root := repo(t)
	h := mustLoad(t, root)
	name := func(i int) string { return filepath.Join(root, "b"+string(rune('A'+i/26))+string(rune('a'+i%26))) }
	for i := 0; i < MaxBooks+3; i++ {
		h.SetBookPlace(name(i), BookPlace{Page: filepath.Join(name(i), "x.md")})
	}
	mustWrite(t, h, root, nil)
	got := mustLoad(t, root)
	if len(got.books) != MaxBooks {
		t.Fatalf("kept %d books, want %d", len(got.books), MaxBooks)
	}
	if _, ok := got.BookPlace(name(2)); ok {
		t.Error("the oldest books should have been trimmed")
	}
	if _, ok := got.BookPlace(name(3)); !ok {
		t.Error("the 50 most recent should have been kept")
	}
}
