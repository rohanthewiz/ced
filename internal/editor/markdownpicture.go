// =============================================================================
// File: internal/editor/markdownpicture.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownpicture.go makes room on a preview's page for the images in it, where
// the terminal can show them (N-183). Elsewhere the page is what it always was:
//
//	See ▣ the floor plan for the exits.        the paragraph; ▣ is a link
//	┌──────────────────────────┐
//	│                          │                rows of blanks, each of them
//	│                          │                knowing which strip of which
//	└──────────────────────────┘                image goes there
//
// Decisions:
//
//   - THE LABEL STAYS, AS THE CAPTION. It is what find looks through, what Tab
//     picks and what a reader's place is remembered by, so none of those have
//     to know about images, and all of them work the same in a terminal that
//     shows none.
//
//   - BELOW THE TEXT, one under the other, also for an image in the middle of a
//     sentence. A line of text is one row high, and there is no writing beside
//     something twenty rows tall.
//
//   - ROWS, LIKE THE REST OF THE PAGE. Scrolling, folding, quoting and hit-tests
//     go by rows, and an image that is so many rows of blanks goes along with
//     all of it.
//
//   - THE APP SAYS HOW LARGE, AND PAINTS. Whether there is a file, what shape
//     it has and how many pixels a cell has aren't known here (MDPictureFunc).
//     Tables get no images: the app would have to make a column out of one.

package editor

// MDPicture is an image on the page. Path is the file, Dest what a click on it
// follows: the image, or the link around it. It covers Cols × Rows cells.
type MDPicture struct {
	Path, Dest string
	Cols, Rows int
}

// MDPictureFunc finds the image file an image's destination names and how many
// cells it takes, at most maxCols of them wide. It reports false for one that
// isn't to be shown.
type MDPictureFunc func(dest string, maxCols int) (path string, cols, rows int, ok bool)

// PictureCovers reports whether a column of the row is part of its image.
func (r MDRow) PictureCovers(col int) bool {
	return r.Picture != nil && col >= r.PictureCol && col < r.PictureCol+r.Picture.Cols
}

// pictures makes room for the images among spans, the text just emitted, indent
// columns in from the left.
func (r *mdRenderer) pictures(spans []mdSpan, indent int) {
	if r.picture == nil || len(r.closed) > 0 {
		return
	}
	first := true
	for _, sp := range spans {
		if sp.image == "" {
			continue
		}
		path, cols, rows, ok := r.picture(sp.image, r.width-indent)
		if !ok {
			continue
		}
		if !first {
			r.blank()
		}
		first = false
		pic := &MDPicture{Path: path, Dest: sp.link, Cols: cols, Rows: rows}
		for y := range rows {
			r.emit(-1, repeatCells(' ', indent+cols, r.pal.base))
			row := &r.out[len(r.out)-1]
			row.Picture, row.PictureRow, row.PictureCol = pic, y, indent
		}
	}
}
