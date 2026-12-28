// =============================================================================
// File: internal/editor/markdownmermaid.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownmermaid.go puts a ```mermaid block on the page as the diagram it
// describes. internal/mermaid reads it and lays it out; what is left to do
// here is what makes it part of a preview: colours, source lines, and the
// texts find looks through.
//
//	the block     what the page shows              what is searched
//	-----------   ------------------------------   ----------------
//	drawn         the diagram                      its labels
//	too wide      the source, and a note why       its labels
//	not read      the source, as any other code    the source's lines
//
// Decisions:
//
//   - LABELS ARE THE TEXTS, IN SOURCE ORDER, also when the pane is too narrow
//     and the source is shown. Hits are numbered by text (markdownfind.go),
//     and a number may not depend on the pane's width. So in the second case
//     the cells of the source are stamped with the label they spell, and a
//     hit is lit in it just the same. The price is that "flowchart" isn't
//     found while it is on screen there.
//
//   - WHICH OF THE FIRST TWO IT IS depends on the width, so it is settled in
//     each layout. Whether a diagram is read doesn't, so the third is a code
//     block at any width.
//
//   - ON THE PAGE, NOT ON THE CODE SLAB. It is a picture in the document, and
//     its boxes set it apart as they do a table.
//
//   - A FENCE THAT IS NEVER CLOSED stays code: the block then runs to the end
//     of the file, and what is in it is anyone's guess.

package editor

import (
	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/mermaid"
	"github.com/rohanthewiz/ced/internal/theme"
)

// mermaidLang is the info string of a diagram's fence.
const mermaidLang = "mermaid"

// mermaidTooWide is the chip above a diagram shown as source for want of
// room. It says so because making the pane wider helps.
const mermaidTooWide = mermaidLang + " · needs a wider window to be drawn"

// The contrast of what a diagram is drawn with. A table's rules may be faint,
// the columns say the same thing; an arrow is all there is to say that one
// box leads to another, so it has to be easy to follow. A frame around some
// boxes comes in between.
const (
	mdDiagramLine  = 4.5
	mdDiagramFrame = 3.0
)

// diagramStyles are the styles of a diagram's cells by what they are part
// of. The words keep the inks they have elsewhere on the page: a box holds
// body text, a note on an arrow is an aside, a frame's title is a heading.
func diagramStyles(base tcell.Style, th theme.Theme, accent, muted tcell.Color) [mermaid.Title + 1]tcell.Style {
	line := base.Foreground(theme.LiftToContrast(th.Muted, th.BG, mdDiagramLine))
	return [...]tcell.Style{
		mermaid.Blank:  base,
		mermaid.Border: line,
		mermaid.Text:   base,
		mermaid.Line:   line,
		mermaid.Head:   base.Foreground(accent),
		mermaid.Note:   base.Foreground(muted),
		mermaid.Frame:  base.Foreground(theme.LiftToContrast(th.Subtle, th.BG, mdDiagramFrame)),
		mermaid.Title:  base.Foreground(accent).Bold(true),
	}
}

// mermaidBlock draws the diagram in body, whose lines are srcs of r's. It
// reports false when it isn't one that can be read, having drawn nothing.
func (r *mdRenderer) mermaidBlock(body []string, srcs []int) bool {
	if r.collect {
		return true // it defines no links, whatever it is
	}
	d, err := mermaid.Parse(body)
	if err != nil {
		return false
	}
	labels := d.Labels()
	texts := make([]int, len(labels)) // the number of each as a text
	for i, l := range labels {
		texts[i] = r.texts.add(mdText{src: srcs[l.Line] + r.srcBase, s: labelText(l), closed: r.closed})
	}
	rows, ok := d.Draw(r.width)
	if !ok {
		r.mermaidSource(body, srcs, labels, texts)
		return true
	}
	r.blank()
	// The rows' source lines have to go up, as they do on the rest of the
	// page, and boxes needn't: one written first may be drawn last. So a row
	// has the line of the first text in it if that is further on than the
	// rows above got, and no line if it isn't. The first one starts the
	// block.
	last := -1
	for y, row := range rows {
		cells, line := make([]mdCell, len(row)), len(body)
		for x, c := range row {
			cells[x] = mdCell{r: c.R, st: r.pal.diagram[c.Kind]}
			if c.Label > 0 {
				cells[x].at = mdAt{int32(texts[c.Label-1]), int32(c.Off)}
				line = min(line, labels[c.Label-1].Line)
			}
		}
		if y == 0 {
			line = 0
		}
		if line == len(body) || line <= last {
			r.emit(-1, cells)
			continue
		}
		r.emit(srcs[line], cells)
		last = line
	}
	r.blank()
	return true
}

// labelText is a label as one line of text. Rune for rune it is the label:
// the cells of a diagram count by that.
func labelText(l *mermaid.Label) string {
	rs := make([]rune, len(l.Runes))
	for i, c := range l.Runes {
		if c == '\n' {
			c = ' '
		}
		rs[i] = c
	}
	return string(rs)
}

// mermaidSource shows a diagram there is no room for as its source, the
// labels in it stamped as what they are. A character that is written
// another way than it reads ("&lt;", "<br/>") gets no stamp.
func (r *mdRenderer) mermaidSource(body []string, srcs []int, labels []*mermaid.Label, texts []int) {
	type place struct{ line, col int }
	at := map[place]mdAt{}
	for i, l := range labels {
		src := []rune(body[l.Line])
		for off, col := range l.Cols {
			if src[col] == l.Runes[off] {
				at[place{l.Line, col}] = mdAt{int32(texts[i]), int32(off)}
			}
		}
	}
	r.codeBlock(body, srcs, mermaidLang, mermaidTooWide, func(n int, cells []mdCell) {
		for i, c := range cells {
			cells[i].at = at[place{n, int(c.at.off)}]
		}
	})
}

// MDLineAt is the source line of what is drawn at a cell of the preview:
// the line its text starts on, and beside any text, the row's line. The two
// differ in a diagram, where one row goes through boxes from all over the
// block.
func (t *Tab) MDLineAt(rows []MDRow, row, col int) int {
	if row >= 0 && row < len(rows) && col >= 0 && col < len(rows[row].at) {
		if at := rows[row].at[col]; at.text > 0 && t.mdText != nil && int(at.text) <= len(t.mdText.list) {
			return t.mdText.get(int(at.text)).src
		}
	}
	return MDLineForRow(rows, row)
}
