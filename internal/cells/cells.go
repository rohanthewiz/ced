// =============================================================================
// File: internal/cells/cells.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package cells answers how many terminal cells a text takes, and cuts and
// lays texts out by that instead of by their number of characters (N-174).
//
// Most characters take one cell. Chinese, Japanese and Korean ones, and most
// emoji, take two. A surface that puts rune i at column x+i draws the second
// character of "日本語" into the cell the first one already covers, and the
// screen drops it: "日語".
//
// There are two ways to be right, and ced uses both:
//
//	by width    Width, Cut, Clip, and a draw loop that steps by RuneWidth.
//	            For labels, titles, buttons: text that is measured, cut and
//	            drawn, and never asked "which character is at column n?".
//
//	by filler   Pad puts a Filler rune after each wide one:
//
//	                text    日 本 語 _ a          5 runes
//	                padded  日 ▯ 本 ▯ 語 ▯ _ a    8 runes, 8 cells
//
//	            Now rune index = column again, and every surface built on
//	            that (selections, hit-tests, highlights, wrapped rows) is
//	            right without knowing about widths. What it must do is Strip
//	            the text before it leaves the screen (a copy), and not cut
//	            between a rune and its filler (Cut, Drop).
//
// The two agree: a Filler has width 0, so Width(Pad(s)) == Width(s), and a
// loop stepping by RuneWidth draws a padded text the same as a plain one.
//
// A zero-width character (a combining accent, a joiner, a variation
// selector) counts as ONE cell, and is drawn as a blank one. That is what
// ced has always done: each rune is drawn into a cell of its own, and the
// caret can stand on each. Joining them to the character before is another
// matter, and hides nothing today.
package cells

import (
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

// Filler stands in the cells a wide rune covers beyond its first. It is a
// code point Unicode reserves for good and gives no width, so no text holds
// it, and a surface that draws it anyway draws a blank: tcell shows a cell
// with nothing but zero-width runes in it as a space.
const Filler = '\U000E0FFF'

// firstWide is the first code point that takes more than one cell (Hangul
// Jamo). Everything below, which is nearly all text, needs no lookup.
const firstWide = 0x1100

// pageCount covers the planes wide characters live in (0 to 3, U+3FFFF).
const pageCount = 0x40000 >> 8

// pages caches the widths, 256 runes to a page, each filled on first use:
// a lookup in uniseg's tables is a binary search or three, and a screen of
// Chinese asks thousands of times per frame. Filling one twice at the same
// moment is harmless, both write the same.
var pages [pageCount]atomic.Pointer[[256]uint8]

// RuneWidth is the number of cells r takes when drawn by itself: 2 for a
// wide character, 0 for Filler, 1 for all others. It is uniseg's answer for
// the single rune because tcell asks the same library the same question to
// decide which cells a rune covers. Another opinion, however right, would
// put the next character where tcell hides it.
//
// Two dashes, U+2E3A and U+2E3B, are 3 and 4, so callers must not take
// "wide" to mean two.
func RuneWidth(r rune) int {
	if r < firstWide {
		return 1
	}
	if r == Filler {
		return 0
	}
	p := int(r >> 8)
	if p >= pageCount {
		return 1
	}
	page := pages[p].Load()
	if page == nil {
		page = new([256]uint8)
		for i := range page {
			_, _, w, _ := uniseg.FirstGraphemeClusterInString(string(rune(p<<8|i)), -1)
			page[i] = uint8(max(w, 1))
		}
		pages[p].Store(page)
	}
	return int(page[r&0xff])
}

// Width is the number of cells s takes.
func Width(s string) int {
	n := 0
	for _, r := range s {
		n += RuneWidth(r)
	}
	return n
}

// Wide reports whether s holds a rune of more than one cell, which is when
// its columns and its rune indexes part.
func Wide(s string) bool {
	for _, r := range s {
		if RuneWidth(r) > 1 {
			return true
		}
	}
	return false
}

// Cut is the longest start of s that fits in w cells. A wide rune that would
// stand half outside is left out, so the result may be a cell short.
func Cut(s string, w int) string {
	n := 0
	for i, r := range s {
		if n += RuneWidth(r); n > w {
			return s[:i]
		}
	}
	return s
}

// CutFront is Cut from the other end: the longest tail of s that fits.
func CutFront(s string, w int) string {
	from := Width(s) - w
	if from <= 0 {
		return s
	}
	n := 0
	for i, r := range s {
		// A Filler stays with the rune before it, never at the front.
		if n >= from && r != Filler {
			return s[i:]
		}
		n += RuneWidth(r)
	}
	return ""
}

// Clip returns s, or as much of it as fits in w cells with a "…" to say
// that there was more.
func Clip(s string, w int) string {
	switch {
	case w <= 0:
		return ""
	case Width(s) <= w:
		return s
	}
	return Cut(s, w-1) + "…"
}

// ClipFront is Clip for texts whose end matters more, such as paths.
func ClipFront(s string, w int) string {
	switch {
	case w <= 0:
		return ""
	case Width(s) <= w:
		return s
	}
	return "…" + CutFront(s, w-1)
}

// Pad returns s with a Filler after each wide rune (two or three after the
// widest), so that a rune's index is its column. Text without wide runes
// comes back as it is, uncopied; so does text already padded.
func Pad(s string) string {
	if !Wide(s) {
		return s
	}
	s = Strip(s)
	var b strings.Builder
	b.Grow(len(s) * 2)
	for _, r := range s {
		b.WriteRune(r)
		for n := RuneWidth(r); n > 1; n-- {
			b.WriteRune(Filler)
		}
	}
	return b.String()
}

// Strip undoes Pad. Every text leaving a padded surface goes through it: a
// copy to the clipboard, a search, a path to open.
func Strip(s string) string {
	if !strings.ContainsRune(s, Filler) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r == Filler {
			return -1
		}
		return r
	}, s)
}

// Col is the column that rune i of a plain text has in its padded form.
func Col(s string, i int) int {
	n := 0
	for _, r := range s {
		if i <= 0 {
			break
		}
		n += RuneWidth(r)
		i--
	}
	return n
}

// Index is the reverse of Col: the rune of the plain text that column col
// falls on, or the text's length in runes past its end.
func Index(s string, col int) int {
	n, i := 0, 0
	for _, r := range s {
		if n += RuneWidth(r); col < n {
			return i
		}
		i++
	}
	return i
}

// Take cuts the first row of w cells off s, for hard-wrapping. It always
// takes at least one rune, or a wide one in a column one cell wide would keep
// its caller going for ever.
func Take(s string, w int) (row, rest string) {
	row = Cut(s, w)
	if row == "" && s != "" {
		_, n := utf8.DecodeRuneInString(s)
		for n < len(s) && strings.HasPrefix(s[n:], string(Filler)) {
			n += utf8.RuneLen(Filler)
		}
		row = s[:n]
	}
	return row, s[len(row):]
}

// Drop is what is left of s when its first n cells have scrolled off. When
// the edge goes through a wide rune, its other half is a blank, so what
// follows stays in its column.
func Drop(s string, n int) string {
	if n <= 0 {
		return s
	}
	rest := strings.TrimLeft(CutFront(s, Width(s)-n), string(Filler))
	if n > Width(s) {
		return ""
	}
	return strings.Repeat(" ", max(Width(s)-n-Width(rest), 0)) + rest
}

// Draw writes s from (x, y) on in one style, at most w cells of it, and
// returns the cells it took. A wide rune with room for half of it is left
// out: it would cover the cell after the last.
func Draw(scr tcell.Screen, x, y, w int, s string, st tcell.Style) int {
	return DrawFunc(scr, x, y, w, s, func(int) tcell.Style { return st })
}

// DrawFunc is Draw with a style for each rune, asked for by its index in s.
//
// The cells a wide rune covers are written too, as blanks in its style. They
// are never seen, but what was in them has to go: a letter there would mean
// that something was drawn over the rune (app/widecells.go).
func DrawFunc(scr tcell.Screen, x, y, w int, s string, style func(i int) tcell.Style) int {
	col, i := 0, -1
	for _, r := range s {
		i++
		n := RuneWidth(r)
		if n == 0 {
			continue // a Filler: its rune has written this cell
		}
		if col+n > w {
			break
		}
		st := style(i)
		scr.SetContent(x+col, y, r, nil, st)
		for k := 1; k < n; k++ {
			scr.SetContent(x+col+k, y, ' ', nil, st)
		}
		col += n
	}
	return col
}
