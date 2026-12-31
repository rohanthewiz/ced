// =============================================================================
// File: internal/editor/markdownpicture_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rohanthewiz/ced/internal/theme"
)

// pictureRows lays a document out with every local .png shown in 8 × 3 cells,
// or as many columns as there is room for.
func pictureRows(src string, width int) []MDRow {
	r := newMDRenderer(strings.Split(src, "\n"), width, theme.Default(), nil)
	r.picture = func(dest string, maxCols int) (string, int, int, bool) {
		return "/doc/" + dest, min(8, maxCols), 3, strings.HasSuffix(dest, ".png")
	}
	return r.render()
}

// describe writes the rows out, a picture's as "path→dest cols×rows@col:row".
func describe(rows []MDRow) []string {
	var out []string
	for _, r := range rows {
		s := r.String()
		if p := r.Picture; p != nil {
			s = fmt.Sprintf("%s→%s %dx%d@%d:%d", p.Path, p.Dest, p.Cols, p.Rows, r.PictureCol, r.PictureRow)
		}
		out = append(out, s)
	}
	return out
}

// TestMDPictures_WhereTheyGo pins the layout: below the text that names them,
// indented with it, one under the other, and only for an image that is one.
func TestMDPictures_WhereTheyGo(t *testing.T) {
	pic := func(name, dest string, cols, col int) []string {
		var out []string
		for y := range 3 {
			out = append(out, fmt.Sprintf("/doc/%s→%s %dx3@%d:%d", name, dest, cols, col, y))
		}
		return out
	}
	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"alone":         {"![plan](a.png)", append([]string{"▣ plan"}, pic("a.png", "a.png", 8, 0)...)},
		"in a sentence": {"See ![plan](a.png) now.", append([]string{"See ▣ plan now."}, pic("a.png", "a.png", 8, 0)...)},
		"by reference":  {"![plan][p]\n\n[p]: a.png", append([]string{"▣ plan"}, pic("a.png", "a.png", 8, 0)...)},
		"in a link":     {"[![plan](a.png)](https://x.dev)", append([]string{"▣ plan"}, pic("a.png", "https://x.dev", 8, 0)...)},
		"in a list":     {"- ![plan](a.png)", append([]string{"• ▣ plan"}, pic("a.png", "a.png", 8, 2)...)},
		"in a heading":  {"# ![plan](a.png)", append([]string{"▣ plan", strings.Repeat("━", 40)}, pic("a.png", "a.png", 8, 0)...)},
		"in a quote":    {"> ![plan](a.png)", append([]string{"▎ ▣ plan"}, pic("a.png", "a.png", 8, 2)...)},
		"two": {"![a](a.png) ![b](b.png)", slices.Concat([]string{"▣ a ▣ b"},
			pic("a.png", "a.png", 8, 0), []string{""}, pic("b.png", "b.png", 8, 0))},
		"not an image file": {"![plan](a.svg)", []string{"▣ plan"}},
		"in code":           {"`![plan](a.png)`", []string{"![plan](a.png)"}},
		"as a tag":          {`<img src="a.png" alt="plan" width="400">`, append([]string{"▣ plan"}, pic("a.png", "a.png", 8, 0)...)},
		"a tag in a link":   {`<a href="x.md"><img src="a.png" alt="plan"></a>`, append([]string{"▣ plan"}, pic("a.png", "x.md", 8, 0)...)},
	} {
		if got := describe(pictureRows(tc.src, 40)); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
	// In a table the label is all there is.
	for _, r := range pictureRows("| a |\n|---|\n| ![plan](a.png) |", 40) {
		if r.Picture != nil {
			t.Error("a table has a picture")
		}
	}
}

// TestMDPictures_ClosedBlock: an image in a closed block takes no rows, and is
// there when the block is opened.
func TestMDPictures_ClosedBlock(t *testing.T) {
	count := func(open string) (n int) {
		for _, r := range pictureRows("<details"+open+">\n<summary>More</summary>\n\n![plan](a.png)\n\n</details>", 40) {
			if r.Picture != nil {
				n++
			}
		}
		return n
	}
	if closed, open := count(""), count(" open"); closed != 0 || open != 3 {
		t.Errorf("closed %d rows, open %d; want 0 and 3", closed, open)
	}
}

// TestMDPictures_LeaveTheTextAlone: with and without images the page has the
// same texts, links and source lines, which is what find, Tab and a click go by.
func TestMDPictures_LeaveTheTextAlone(t *testing.T) {
	src := "# T\n\nSee ![plan](a.png) and [x](y.md).\n\n- ![b](b.png)\n- c\n\n> ![d](d.png) e"
	with := pictureRows(src, 40)
	without := RenderMarkdown(strings.Split(src, "\n"), 40, theme.Default())
	if a, b := MDLinkStops(with), MDLinkStops(without); len(a) != len(b) {
		t.Errorf("%d links with images, %d without", len(a), len(b))
	}
	rest := slices.DeleteFunc(slices.Clone(with), func(r MDRow) bool { return r.Picture != nil })
	if len(with)-len(rest) != 9 {
		t.Errorf("%d rows of images, want 9", len(with)-len(rest))
	}
	for i := range min(len(rest), len(without)) {
		a, b := rest[i], without[i]
		if a.String() != b.String() || a.Src != b.Src || !slices.Equal(a.at, b.at) {
			t.Errorf("row %d: %q from %d, without images %q from %d", i, a.String(), a.Src, b.String(), b.Src)
		}
	}
	for i, r := range with {
		if r.Picture != nil && MDLineForRow(with, i) < 2 {
			t.Errorf("row %d of an image belongs to line %d", i, MDLineForRow(with, i))
		}
	}
}

// TestMDPictures_KeepTheReadersPlace: images that turn up above and below what
// is being read (the terminal has just said it can show them) don't move it.
func TestMDPictures_KeepTheReadersPlace(t *testing.T) {
	tab := &Tab{Doc: &Doc{Path: "/doc/a.md", Buffer: NewBuffer("![a](a.png)\n\n" + strings.Repeat("some words\n\n", 30) + "the place\n\n![b](b.png)\n\n" + strings.Repeat("more\n\n", 30))}}
	tab.SetMarkdownView(true)
	at := func() int {
		return slices.IndexFunc(tab.MarkdownRows(theme.Default(), 40), func(r MDRow) bool { return r.String() == "the place" })
	}
	tab.MDScroll = at()
	tab.MDPictureFor = func(dest string, maxCols int) (string, int, int, bool) { return dest, 5, 7, true }
	tab.InvalidateMarkdown()
	if row := at(); row < 7 || tab.MDScroll != row {
		t.Errorf("the place is on row %d and the top of the page at %d", row, tab.MDScroll)
	}
}

// TestMDRow_PictureCovers pins which columns of a row are the image.
func TestMDRow_PictureCovers(t *testing.T) {
	r := MDRow{Picture: &MDPicture{Cols: 3, Rows: 1}, PictureCol: 2}
	for col, want := range map[int]bool{1: false, 2: true, 4: true, 5: false} {
		if r.PictureCovers(col) != want {
			t.Errorf("column %d: %v", col, !want)
		}
	}
	if (MDRow{}).PictureCovers(0) {
		t.Error("a row without an image covers nothing")
	}
}
