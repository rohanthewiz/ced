// =============================================================================
// File: internal/mermaid/canvas.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// canvas.go is the grid diagrams are drawn on. It joins lines, and it
// refuses to join the ones that have nothing to do with each other.
//
// A line cell doesn't hold a character but the ARMS that leave it (up, down,
// left, right); the character follows from them. Two strokes of one net that
// meet add up to a corner or a tee without anyone working out which:
//
//	│ + ─ to the right  →  ├
//
// A net is the set of lines that belong together: an arrow, or several that
// share their trunk. Lines of DIFFERENT nets may do one thing only, cross at
// a right angle, and that is drawn as a bridge, never as a ┼, which is what
// a real junction looks like:
//
//	──│──   crossing          ──┼──   joined
//
// Anything else (running along each other, turning on the same cell, going
// through a box) would show a connection that isn't in the diagram. It sets
// clash, and the layout is thrown away. So whatever mistakes the layout can
// make, a false picture isn't one of them.

package mermaid

// arms are the directions a line leaves a cell in.
type arms uint8

const (
	up arms = 1 << iota
	down
	left
	right

	vertical   = up | down
	horizontal = left | right
)

// stroke is how a line is drawn.
type stroke uint8

const (
	solid stroke = iota
	dotted
	heavy
)

// lightRunes and heavyRunes are the box-drawing characters by arms. A lone
// arm is drawn as the whole line: the half ones (╵╶) are missing from many
// fonts.
var (
	lightRunes = [16]rune{0, '│', '│', '│', '─', '┘', '┐', '┤', '─', '└', '┌', '├', '─', '┴', '┬', '┼'}
	heavyRunes = [16]rune{0, '┃', '┃', '┃', '━', '┛', '┓', '┫', '━', '┗', '┏', '┣', '━', '┻', '┳', '╋'}
)

// spot is a cell being drawn.
type spot struct {
	Cell
	arms arms
	st   stroke
	net  int  // the net its line belongs to, 0 for a box
	over bool // two nets cross here
}

// canvas is the grid. Rows are added as they are drawn on; the width is
// given, being the one thing a pane is short of.
type canvas struct {
	w     int
	rows  [][]spot
	clash bool // something was drawn that can't be
	nets  int
	late  []func() // what to draw once every line is there
}

// newNet numbers a net.
func (c *canvas) newNet() int {
	c.nets++
	return c.nets
}

// finish draws what had to wait.
func (c *canvas) finish() {
	for _, draw := range c.late {
		draw()
	}
	c.late = nil
}

// at returns a cell, nil (and a clash) outside the canvas.
func (c *canvas) at(x, y int) *spot {
	if x < 0 || x >= c.w || y < 0 {
		c.clash = true
		return nil
	}
	for len(c.rows) <= y {
		c.rows = append(c.rows, make([]spot, c.w))
	}
	return &c.rows[y][x]
}

// put writes a character no line may touch: text, a corner, an arrowhead.
func (c *canvas) put(x, y int, cell Cell) {
	s := c.at(x, y)
	if s == nil {
		return
	}
	if s.R != 0 || s.arms != 0 {
		c.clash = true
	}
	*s = spot{Cell: cell}
}

// write writes a line of text.
func (c *canvas) write(x, y int, l textLine, k Kind) {
	for i, g := range l {
		c.put(x+i, y, Cell{R: g.r, Kind: k, Label: g.label, Off: g.off})
	}
}

// line adds a net's arms to a cell.
func (c *canvas) line(x, y int, a arms, st stroke, net int, k Kind) {
	s := c.at(x, y)
	switch {
	case s == nil:
	case s.R != 0, s.arms != 0 && (s.net == 0) != (net == 0): // text, a box
		c.clash = true
	case s.arms == 0:
		s.arms, s.st, s.net, s.Kind = a, st, net, k
	case s.net == net && !s.over:
		s.arms |= a
		if s.st != st { // a dotted line leaving a solid one
			s.st = min(s.st, st)
		}
	case !s.over && (s.arms == vertical && a == horizontal || s.arms == horizontal && a == vertical):
		if a == vertical {
			s.st, s.Kind = st, k
		}
		s.arms, s.over = vertical, true
	default:
		c.clash = true
	}
}

// pierce lets a line through a frame's border: the cell is the line's now.
func (c *canvas) pierce(x, y int, a arms, st stroke, net int) {
	if s := c.at(x, y); s != nil {
		if s.Kind != Frame || s.R != 0 || s.net != 0 {
			c.clash = true
		}
		*s = spot{Cell: Cell{Kind: Line}, arms: a, st: st, net: net}
	}
}

// join adds an arm to a box's border, where a line leaves it. Not at a
// corner, which has a character of its own.
func (c *canvas) join(x, y int, a arms) {
	if s := c.at(x, y); s != nil {
		if s.R != 0 || s.arms == 0 || s.net != 0 {
			c.clash = true
		}
		s.arms |= a
	}
}

// box draws a border with the given corners, clockwise from the top left.
func (c *canvas) box(x, y, w, h int, corners [4]rune, st stroke, k Kind) {
	for i := x + 1; i < x+w-1; i++ {
		c.line(i, y, horizontal, st, 0, k)
		c.line(i, y+h-1, horizontal, st, 0, k)
	}
	for j := y + 1; j < y+h-1; j++ {
		c.line(x, j, vertical, st, 0, k)
		c.line(x+w-1, j, vertical, st, 0, k)
	}
	c.put(x, y, Cell{R: corners[0], Kind: k})
	c.put(x+w-1, y, Cell{R: corners[1], Kind: k})
	c.put(x+w-1, y+h-1, Cell{R: corners[2], Kind: k})
	c.put(x, y+h-1, Cell{R: corners[3], Kind: k})
}

// The corners of the boxes. A decision's are its shape: there is no room to
// draw a rhombus around a sentence.
var (
	square  = [4]rune{'┌', '┐', '┘', '└'}
	rounded = [4]rune{'╭', '╮', '╯', '╰'}
	diamond = [4]rune{'◇', '◇', '◇', '◇'}
)

// caption writes a frame's title into its top border, a space on each side
// of it, at the first place from x on where no line comes through. It
// reports false when there is none before column end.
func (c *canvas) caption(x, end, y int, l textLine) bool {
	free := 0
	for i := x; i < end && i < c.w; i++ {
		s := c.at(i, y)
		if s == nil || s.R != 0 || s.Kind != Frame || s.arms != horizontal {
			free = 0
			continue
		}
		if free++; free < len(l)+2 {
			continue
		}
		from := i - free + 1
		for j := from; j <= i; j++ {
			c.rows[y][j] = spot{}
		}
		c.put(from, y, Cell{R: ' ', Kind: Title})
		c.write(from+1, y, l, Title)
		c.put(i, y, Cell{R: ' ', Kind: Title})
		return true
	}
	return false
}

// cells turns the canvas into rows, without their trailing blanks.
func (c *canvas) cells() [][]Cell {
	out := make([][]Cell, len(c.rows))
	for y, row := range c.rows {
		n := len(row)
		for n > 0 && row[n-1].R == 0 && row[n-1].arms == 0 {
			n--
		}
		out[y] = make([]Cell, n)
		for x, s := range row[:n] {
			cell := s.Cell
			switch {
			case cell.R != 0:
			case s.arms == 0:
				cell.R = ' '
			case s.st == heavy:
				cell.R = heavyRunes[s.arms]
			case s.st == dotted && s.arms&horizontal == 0:
				cell.R = '┆'
			case s.st == dotted && s.arms&vertical == 0:
				cell.R = '┄'
			default:
				cell.R = lightRunes[s.arms]
			}
			out[y][x] = cell
		}
	}
	return out
}
