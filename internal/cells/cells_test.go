// =============================================================================
// File: internal/cells/cells_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package cells

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestRuneWidth_AgreesWithTheScreen asks tcell how many cells it gives each
// rune, for every code point of the planes that hold wide ones. The answers
// must be the same: a rune tcell thinks wider than ced does hides its
// neighbour, which is the bug this package exists for.
func TestRuneWidth_AgreesWithTheScreen(t *testing.T) {
	var cb tcell.CellBuffer
	cb.Resize(8, 1)
	bad := 0
	for r := rune(0x20); r <= 0x3FFFF && bad < 10; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue // surrogates are no characters
		}
		cb.SetContent(0, 0, r, nil, tcell.StyleDefault)
		if _, _, w := cb.Get(0, 0); w != RuneWidth(r) {
			t.Errorf("U+%04X: ced says %d, tcell %d", r, RuneWidth(r), w)
			bad++
		}
	}
}

// TestFiller_IsDrawnBlank pins why Filler is the rune it is: a surface that
// draws it by accident shows a space, not a box or a stray mark.
func TestFiller_IsDrawnBlank(t *testing.T) {
	var cb tcell.CellBuffer
	cb.Resize(2, 1)
	cb.SetContent(0, 0, Filler, nil, tcell.StyleDefault)
	if s, _, w := cb.Get(0, 0); s != " " || w != 1 {
		t.Fatalf("Filler is drawn as %q, %d cells", s, w)
	}
	if RuneWidth(Filler) != 0 {
		t.Fatalf("Filler's width = %d, want 0", RuneWidth(Filler))
	}
}

// TestWidth covers the kinds of text a label holds.
func TestWidth(t *testing.T) {
	for s, want := range map[string]int{
		"":           0,
		"plain":      5,
		"日本語 text":   11,
		"한글":         4,
		"✅ ok":       5,
		"⚠ ok":       4, // drawn as text, one cell
		"café":       4,
		"cafe\u0301": 5, // a combining accent has a cell of its own
		"ｆｕｌｌ":       8,
		"⸺":          3, // the two-em dash
	} {
		if got := Width(s); got != want {
			t.Errorf("Width(%q) = %d, want %d", s, got, want)
		}
		if got := Width(Pad(s)); got != want {
			t.Errorf("Width(Pad(%q)) = %d, want %d", s, got, want)
		}
		if got := len([]rune(Pad(s))); got != want {
			t.Errorf("Pad(%q) is %d runes, want %d", s, got, want)
		}
		if got := Strip(Pad(s)); got != s {
			t.Errorf("Strip(Pad(%q)) = %q", s, got)
		}
		if got := Pad(Pad(s)); got != Pad(s) {
			t.Errorf("padding %q twice changes it", s)
		}
	}
}

// TestCuts pins that nothing is cut through the middle of a wide rune and
// that every result fits.
func TestCuts(t *testing.T) {
	for _, c := range []struct {
		f    func(string, int) string
		name string
		s    string
		w    int
		want string
	}{
		{Cut, "Cut", "日本語", 6, "日本語"},
		{Cut, "Cut", "日本語", 5, "日本"},
		{Cut, "Cut", "日本語", 1, ""},
		{Cut, "Cut", "abc", 2, "ab"},
		{Cut, "Cut", Pad("日本"), 3, Pad("日")},
		{CutFront, "CutFront", "日本語", 5, "本語"},
		{CutFront, "CutFront", "abc", 2, "bc"},
		{CutFront, "CutFront", "日本", 1, ""},
		{CutFront, "CutFront", Pad("日本"), 3, Pad("本")},
		{Clip, "Clip", "日本語", 6, "日本語"},
		{Clip, "Clip", "日本語", 5, "日本…"},
		{Clip, "Clip", "日本語", 4, "日…"},
		{Clip, "Clip", "abcd", 3, "ab…"},
		{Clip, "Clip", "abcd", 0, ""},
		{ClipFront, "ClipFront", "~/日本語", 6, "…本語"},
		{ClipFront, "ClipFront", "~/日本語", 5, "…本語"},
		{ClipFront, "ClipFront", "~/日本語", 4, "…語"},
		{ClipFront, "ClipFront", "~/a", 4, "~/a"},
	} {
		got := c.f(c.s, c.w)
		if got != c.want {
			t.Errorf("%s(%q, %d) = %q, want %q", c.name, c.s, c.w, got, c.want)
		}
		if Width(got) > c.w {
			t.Errorf("%s(%q, %d) takes %d cells", c.name, c.s, c.w, Width(got))
		}
	}
}

// TestColAndIndex pins the way there and back between a rune and its column.
func TestColAndIndex(t *testing.T) {
	const s = "a日b本"
	for i, col := range []int{0, 1, 3, 4, 6} {
		if got := Col(s, i); got != col {
			t.Errorf("Col(%d) = %d, want %d", i, got, col)
		}
	}
	for col, i := range []int{0, 1, 1, 2, 3, 3, 4, 4} {
		if got := Index(s, col); got != i {
			t.Errorf("Index(%d) = %d, want %d", col, got, i)
		}
	}
}

// TestTake pins hard wrapping: rows that fit, nothing lost, and an end even
// where a wide rune can't fit.
func TestTake(t *testing.T) {
	for _, s := range []string{"日本語 text", Pad("日本語 text"), "plain", ""} {
		for w := 1; w < 8; w++ {
			all, rows := "", 0
			for rest := s; rest != ""; rows++ {
				var row string
				row, rest = Take(rest, w)
				if row == "" || rows > 40 {
					t.Fatalf("Take(%q, %d) doesn't get on", s, w)
				}
				if w > 1 && Width(row) > w {
					t.Errorf("Take(%q, %d): %q takes %d cells", s, w, row, Width(row))
				}
				all += row
			}
			if all != s {
				t.Errorf("Take(%q, %d) lost some: %q", s, w, all)
			}
		}
	}
}

// TestDrop pins a horizontal scroll: what is left keeps its columns.
func TestDrop(t *testing.T) {
	for _, s := range []string{"a日b", Pad("a日b")} {
		for n, want := range []string{"a日b", "日b", " b", "b", "", ""} {
			if got := Strip(Drop(s, n)); got != want {
				t.Errorf("Drop(%q, %d) = %q, want %q", s, n, got, want)
			}
		}
	}
}

// TestDraw pins that plain and padded text are drawn the same, inside their
// room, with the covered cells blanked.
func TestDraw(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	scr.SetSize(12, 1)
	row := func() (out string) {
		for x := 0; x < 12; x++ {
			s, _, _ := scr.Get(x, 0)
			out += s
		}
		return out
	}
	for _, c := range []struct {
		w, took int
		want    string
	}{
		{12, 7, "a日 b本 cxxxxx"},
		{6, 6, "a日 b本 xxxxxx"},
		{5, 4, "a日 bxxxxxxxx"},
		{0, 0, "xxxxxxxxxxxx"},
	} {
		for _, s := range []string{"a日b本c", Pad("a日b本c")} {
			for x := 0; x < 12; x++ {
				scr.SetContent(x, 0, 'x', nil, tcell.StyleDefault)
			}
			if took := Draw(scr, 0, 0, c.w, s, tcell.StyleDefault); took != c.took {
				t.Errorf("Draw(%q) in %d took %d cells, want %d", s, c.w, took, c.took)
			}
			if got := row(); got != c.want {
				t.Errorf("Draw(%q) in %d: %q, want %q", s, c.w, got, c.want)
			}
		}
	}
}

// BenchmarkWidth_Wide measures the cached lookup: a frame asks for the
// width of every character it shows, several times over.
func BenchmarkWidth_Wide(b *testing.B) {
	const line = "日本語の文章は一文字で二つのセルを使います。"
	b.ReportAllocs()
	for b.Loop() {
		Width(line)
	}
}
