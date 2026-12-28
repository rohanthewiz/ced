// =============================================================================
// File: internal/mermaid/layout_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// layout_test.go checks layouts by READING THE PICTURE BACK: it finds the
// boxes among the drawn cells, follows every line that leaves one the way an
// eye would, and compares what is connected with the diagram's edges. It
// knows nothing of ranks, ports or nets, so whatever goes wrong in between
// shows up here, on random graphs by the thousand.

package mermaid

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// mustParse parses a diagram that is known to be right.
func mustParse(t testing.TB, src string) *Diagram {
	t.Helper()
	d, err := Parse(strings.Split(src, "\n"))
	if err != nil {
		t.Fatalf("%v in\n%s", err, src)
	}
	return d
}

// picture is drawn cells as text, without trailing blanks.
func picture(rows [][]Cell) string {
	var b strings.Builder
	for _, row := range rows {
		line := make([]rune, len(row))
		for i, c := range row {
			line[i] = c.R
		}
		b.WriteString(strings.TrimRight(string(line), " ") + "\n")
	}
	return b.String()
}

// reader reads a picture.
type reader struct {
	d      *Diagram
	rows   [][]Cell
	across bool
	node   map[[2]int]string // the text of the box a border cell belongs to
	found  map[string]bool
	wrong  []string
}

// at is a cell, a blank outside the picture.
func (r *reader) at(x, y int) Cell {
	if y < 0 || y >= len(r.rows) || x < 0 || x >= len(r.rows[y]) {
		return Cell{R: ' '}
	}
	return r.rows[y][x]
}

// armsOf is which ways a line character leads.
func armsOf(c rune) arms {
	switch c {
	case '┄':
		return horizontal
	case '┆':
		return vertical
	}
	for _, runes := range [][16]rune{lightRunes, heavyRunes} {
		// From the end: the whole line stands for the lone arms as well.
		for a := len(runes) - 1; a > 0; a-- {
			if runes[a] == c {
				return arms(a)
			}
		}
	}
	return 0
}

// text is a label's text as one line.
func (r *reader) text(label int) string {
	return strings.ReplaceAll(string(r.d.Labels()[label-1].Runes), "\n", " ")
}

// boxes finds the boxes, and the frames around some of them, by their
// corners.
func (r *reader) boxes() (out [][4]int) {
	kind := Border
	corner := func(c Cell, of string) bool { return c.Kind == kind && strings.ContainsRune(of, c.R) }
	taken := map[[2]int]bool{}
	for y, row := range r.rows {
		for x := range row {
			if kind = Border; row[x].Kind == Frame {
				kind = Frame
			}
			if !corner(row[x], "┌╭◇") || taken[[2]int{x, y}] {
				continue
			}
			x1, y1 := x+1, y+1
			for !corner(r.at(x1, y), "┐╮◇") {
				x1++
			}
			for !corner(r.at(x, y1), "└╰◇") {
				y1++
			}
			for _, c := range [][2]int{{x1, y}, {x, y1}, {x1, y1}} {
				taken[c] = true
			}
			name := ""
			inside := make([]int, 0, y1-y+1) // the rows its text can be in
			for i := y + 1; i < y1; i++ {
				inside = append(inside, i)
			}
			if kind == Frame {
				// A title is in either border, or else right under the top.
				inside = []int{y, y1, y + 1}
			}
			for _, i := range inside {
				for j := x + 1; j < x1 && name == ""; j++ {
					if c := r.at(j, i); c.Label > 0 && (kind == Border || c.Kind == Title) {
						name = r.text(c.Label)
					}
				}
			}
			for i := x; i <= x1; i++ {
				r.node[[2]int{i, y}], r.node[[2]int{i, y1}] = name, name
			}
			for i := y; i <= y1; i++ {
				r.node[[2]int{x, i}], r.node[[2]int{x1, i}] = name, name
			}
			out = append(out, [4]int{x, y, x1, y1})
		}
	}
	return out
}

var (
	stepX = map[arms]int{left: -1, right: 1}
	stepY = map[arms]int{up: -1, down: 1}
	turn  = map[arms]arms{up: down, down: up, left: right, right: left}
)

// way is what has been seen of an edge so far.
type way struct {
	from  string
	tail  bool // an arrowhead at the box it starts from
	label string
	on    arms // the way it runs, never back
}

// describe spells an edge the same way from either end.
func describe(a string, headA bool, b string, headB bool, label string) string {
	if a > b {
		a, headA, b, headB = b, headB, a, headA
	}
	s := a + " "
	if headA {
		s += "<"
	}
	s += "--"
	if headB {
		s += ">"
	}
	return s + " " + b + " : " + label
}

// follow goes on from x, y in direction dir.
func (r *reader) follow(w way, x, y int, dir arms, steps int) {
	if steps > 5000 {
		r.wrong = append(r.wrong, "a line from "+w.from+" goes in circles")
		return
	}
	x, y = x+stepX[dir], y+stepY[dir]
	c := r.at(x, y)
	if r.across && c.R == ' ' && r.at(x+1, y).Kind == Note {
		// Across the page a label is in the line, a blank on each side.
		w.label = r.text(r.at(x+1, y).Label)
		for x++; r.at(x, y).Kind == Note; x++ {
		}
		r.follow(w, x, y, dir, steps+1)
		return
	}
	switch c.Kind {
	case Border, Frame:
		r.found[describe(w.from, w.tail, r.node[[2]int{x, y}], false, w.label)] = true
	case Head:
		to, ok := r.node[[2]int{x + stepX[dir], y + stepY[dir]}]
		if !ok {
			r.wrong = append(r.wrong, fmt.Sprintf("the arrowhead at %d,%d points at nothing", x, y))
		}
		r.found[describe(w.from, w.tail, to, true, w.label)] = true
	case Note:
		// Down the page a label is between two pieces of line. The second
		// one starts somewhere under it.
		w.label = r.text(c.Label)
		for r.at(x, y+1).Kind == Note || r.near(x, y+1, c.Label) {
			y++
		}
		x0, x1 := r.extent(x, y, c.Label)
		for i := x0; i <= x1; i++ {
			below := r.at(i, y+1)
			if below.Kind == Line && armsOf(below.R)&up != 0 || below.Kind == Head {
				r.follow(w, i, y, down, steps+1)
				return
			}
		}
		r.wrong = append(r.wrong, "nothing goes on under "+w.label)
	case Line:
		a := armsOf(c.R)
		if a&turn[dir] == 0 {
			if a == vertical && dir&horizontal != 0 {
				r.follow(w, x, y, dir, steps+1) // over a bridge
				return
			}
			r.wrong = append(r.wrong, fmt.Sprintf("a line from %s runs into %c at %d,%d", w.from, c.R, x, y))
			return
		}
		for _, next := range []arms{up, down, left, right} {
			if a&next != 0 && next != turn[dir] && next != turn[w.on] {
				r.follow(w, x, y, next, steps+1)
			}
		}
	default:
		r.wrong = append(r.wrong, fmt.Sprintf("a line from %s ends at %d,%d", w.from, x, y))
	}
}

// near reports whether label is still going on in row y, not necessarily in
// column x: its last line may be a short one.
func (r *reader) near(x, y, label int) bool {
	for i := x - 40; i <= x+40; i++ {
		if c := r.at(i, y); c.Kind == Note && c.Label == label {
			return true
		}
	}
	return false
}

// extent is the columns a label covers in the rows down to y.
func (r *reader) extent(x, y, label int) (lo, hi int) {
	lo, hi = x, x
	for ; y >= 0 && r.near(x, y, label); y-- {
		for i := x - 40; i <= x+40; i++ {
			if c := r.at(i, y); c.Kind == Note && c.Label == label {
				lo, hi = min(lo, i), max(hi, i)
			}
		}
	}
	return lo, hi
}

// read returns the edges in the picture, and what is wrong with it.
func (r *reader) read() (map[string]bool, []string) {
	r.node, r.found = map[[2]int]string{}, map[string]bool{}
	for _, b := range r.boxes() {
		start := func(x, y int, dir arms) {
			w := way{from: r.node[[2]int{x, y}], on: dir}
			next := r.at(x+stepX[dir], y+stepY[dir])
			switch {
			case next.Kind == Head && next.R == headRune(headArrow, turn[dir]): // it points at the box
				w.tail = true
				x, y = x+stepX[dir], y+stepY[dir]
			case armsOf(r.at(x, y).R)&dir == 0 || r.at(x, y).Kind == Line: // or one that goes through a frame
				return
			}
			r.follow(w, x, y, dir, 0)
		}
		if r.across {
			for y := b[1]; y <= b[3]; y++ {
				start(b[2], y, right)
			}
			continue
		}
		for x := b[0]; x <= b[2]; x++ {
			start(x, b[3], down)
		}
	}
	return r.found, r.wrong
}

// randomFlow writes a flowchart of n nodes and m edges.
func randomFlow(r *rand.Rand, n, m int, groups bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "flowchart %s\n", []string{"TD", "LR", "BT", "RL"}[r.Intn(4)])
	words := []string{"alpha", "a longer label", "x", "two<br/>lines", "config.json and more words here"}
	open := 0
	ids := make([]string, n) // what an arrow may be tied to
	for i := range n {
		ids[i] = fmt.Sprintf("n%d", i)
		if groups && open < 4 && r.Intn(4) == 0 {
			fmt.Fprintf(&b, "subgraph s%d[\"group %d\"]\n", i, i)
			ids = append(ids, fmt.Sprintf("s%d", i))
			open++
		}
		fmt.Fprintf(&b, "n%d[\"%d %s\"]\n", i, i, words[r.Intn(len(words))])
		if open > 0 && r.Intn(3) == 0 {
			b.WriteString("end\n")
			open--
		}
	}
	b.WriteString(strings.Repeat("end\n", open))
	arrows := []string{"-->", "---", "-.->", "<-->", "-->|yes|", "-->|a longer text|", "==>"}
	for range m {
		fmt.Fprintf(&b, "%s %s %s\n", ids[r.Intn(len(ids))], arrows[r.Intn(len(arrows))], ids[r.Intn(len(ids))])
	}
	return b.String()
}

// edgesOf spells a diagram's edges the way the reader does, its loops aside.
func edgesOf(d *Diagram, labels bool) map[string]bool {
	flat := func(l *Label) string { return strings.ReplaceAll(string(l.Runes), "\n", " ") }
	name := func(n *node) string { return flat(n.text[0]) }
	out := map[string]bool{}
	for _, e := range d.graph.edges {
		label := ""
		if e.text != nil && labels {
			label = flat(e.text)
		}
		if e.from != e.to {
			out[describe(name(e.from), e.tail != headNone, name(e.to), e.head != headNone, label)] = true
		}
	}
	return out
}

// missing are the keys of a that aren't in b.
func missing(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// checkPicture compares a layout of a flowchart with its source.
func checkPicture(t *testing.T, src string, d *Diagram, rows [][]Cell, across bool) bool {
	t.Helper()
	// Across the page a label of several lines sits on its line, which the
	// reader takes for a plain one. So there it is compared without them.
	r := &reader{d: d, rows: rows, across: across}
	got, wrong := r.read()
	if across {
		plain := map[string]bool{}
		for k := range got {
			plain[k[:strings.LastIndex(k, " : ")+3]] = true
		}
		got = plain
	}
	want := edgesOf(d, !across)
	if lost, extra := missing(want, got), missing(got, want); len(lost)+len(extra)+len(wrong) > 0 {
		t.Errorf("not in the picture: %q\nonly in the picture: %q\nwrong: %q\n%s\n%s", lost, extra, wrong, src, picture(rows))
		return false
	}
	return true
}

// seeds is how many graphs of each size are drawn.
const seeds = 150

// TestLayout_PicturesSayWhatTheSourceDoes draws random graphs, flat and
// nested, both ways, and reads them back. It also holds the engine to
// drawing nearly all of them: a layout given up on is not a wrong picture,
// but it is no picture either.
func TestLayout_PicturesSayWhatTheSourceDoes(t *testing.T) {
	for _, c := range []struct {
		nodes, edges int
		groups       bool
		gaveUp       int // most layouts out of 100 that may be
	}{{5, 5, false, 0}, {8, 10, false, 2}, {12, 18, false, 5}, {8, 8, true, 4}, {12, 14, true, 8}, {20, 24, true, 20}} {
		t.Run(fmt.Sprintf("%d nodes, %d edges, groups %v", c.nodes, c.edges, c.groups), func(t *testing.T) {
			t.Parallel()
			tries, none := 0, 0
			for seed := range seeds {
				src := randomFlow(rand.New(rand.NewSource(int64(seed))), c.nodes, c.edges, c.groups)
				d, err := Parse(strings.Split(src, "\n"))
				if err != nil {
					continue // an arrow from a group to something in it
				}
				for _, across := range []bool{false, true} {
					tries++
					cv := d.graph.try(300, across, false)
					if cv == nil {
						none++
					} else if !checkPicture(t, src, d, cv.cells(), across) {
						return
					}
					// Where there may be no room for it, only what is drawn
					// counts.
					if cv = d.graph.try(70, across, true); cv != nil && !checkPicture(t, src, d, cv.cells(), across) {
						return
					}
				}
			}
			if none*100 > c.gaveUp*tries {
				t.Errorf("gave up on %d of %d", none, tries)
			}
		})
	}
}
