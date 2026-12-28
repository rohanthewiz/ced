// =============================================================================
// File: internal/mermaid/paint.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// paint.go puts a layout onto the canvas. It is the only step that knows
// which axis is which, through pt and the four arms.

package mermaid

// painter paints one frame with its corner at x, y.
type painter struct {
	f    *frame
	c    *canvas
	x, y int

	// The arms along the main axis and the cross axis, forward and back.
	on, off, right, left arms
}

// paint draws the frame.
func (f *frame) paint(c *canvas, x, y int) {
	p := &painter{f: f, c: c, x: x, y: y, on: down, off: up, right: right, left: left}
	if f.across {
		p.on, p.off, p.right, p.left = right, left, down, up
	}
	if f.n.in != nil {
		c.box(x, y, f.w, f.h, square, solid, Frame)
	}
	for i, r := range f.ranks {
		for _, it := range r {
			p.item(it, i)
		}
	}
	for i := range f.nets {
		for _, n := range f.nets[i] {
			p.net(i, n)
		}
	}
	if !f.inTop {
		for i, l := range f.title {
			c.write(x+2, y+1+i, l, Title)
		}
		return
	}
	// Not before the arrows of the frame around this one: they end at this
	// border, or go through it, and the title has to go between them. The
	// border at the bottom will do when they come in all along the top.
	c.late = append(c.late, func() {
		if !c.caption(x+2, x+f.w-1, y, f.title[0]) && !c.caption(x+2, x+f.w-1, y+f.h-1, f.title[0]) {
			c.clash = true
		}
	})
}

// pt is where on the canvas a place in the frame is: m along the main axis,
// k across.
func (p *painter) pt(m, k int) (x, y int) {
	k += p.f.origin()
	if p.f.across {
		return p.x + m, p.y + k
	}
	return p.x + k, p.y + m
}

// item draws what is in rank i.
func (p *painter) item(it *item, i int) {
	start := p.f.starts[i]
	x, y := p.pt(start, it.pos)
	switch it.kind {
	case itemGroup:
		it.sub.paint(p.c, x, y)
	case itemNode:
		p.node(it, x, y)
	case itemLabel:
		for j, l := range it.lines {
			p.c.write(x+(it.w-len(l))/2, y+j, l, Note)
		}
		if p.f.across && len(it.lines) > 1 {
			net := p.c.newNet()
			for m := range it.w {
				p.c.line(x+m, y+it.h-1, horizontal, it.downs[0].links[0].stroke(), net, Line)
			}
		}
	case itemPort:
		// A frame's border, which the line goes through.
		st, net := p.stroke(it), p.c.newNet()
		p.c.pierce(x, y, p.on|p.off, st, net)
	case itemDummy:
		st, net := p.stroke(it), p.c.newNet()
		for m := range p.f.sizes[i] {
			x, y := p.pt(start+m, it.pos)
			p.c.line(x, y, p.on|p.off, st, net, Line)
		}
	}
}

// stroke is how the line an item stands for is drawn.
func (p *painter) stroke(it *item) stroke {
	if len(it.ups) > 0 {
		return it.ups[0].links[0].stroke()
	}
	return it.downs[0].links[0].stroke()
}

// node draws a node's box and its text, in the middle of it.
func (p *painter) node(it *item, x, y int) {
	corners, st, kind := square, solid, Text
	switch it.n.shape {
	case shapeRound:
		corners = rounded
	case shapeAsk:
		corners = diamond
	case shapeNote:
		st, kind = dotted, Note
	case shapeBar:
		for i := range it.bw {
			for j := range it.bh {
				r := '━'
				if p.f.across {
					r = '┃'
				}
				p.c.put(x+i, y+j, Cell{R: r, Kind: Border})
			}
		}
		return
	case shapeStart, shapeEnd:
		dot := '●'
		if it.n.shape == shapeEnd {
			dot = '◉'
		}
		p.c.put(x+it.bw/2, y+it.bh/2, Cell{R: dot, Kind: Border})
		if it.bare() {
			return
		}
		corners = rounded
	}
	p.c.box(x, y, it.bw, it.bh, corners, st, Border)
	top := y + 1 + (it.bh-2-len(it.lines))/2
	for j, l := range it.lines {
		p.c.write(x+2+(it.bw-4-len(l))/2, top+j, l, kind)
	}
	if it.loop {
		p.loop(it, x, y)
	}
}

// loop draws a node's arrow to itself, where no other arrows are: beside the
// box when they run down the page, and below it when they run across.
//
//	│ Running ├─┐ still        │ Running │
//	│         │◄┘ going        └─┬───────┘
//	└─────────┘                  │ ▲ still
//	                             └─┘ going
func (p *painter) loop(it *item, x, y int) {
	c, net := p.c, p.c.newNet()
	if p.f.across {
		y += it.bh
		c.join(x+1, y-1, down)
		c.line(x+1, y, vertical, solid, net, Line)
		c.put(x+3, y, Cell{R: '▲', Kind: Head})
		c.line(x+1, y+1, up|right, solid, net, Line)
		c.line(x+2, y+1, horizontal, solid, net, Line)
		c.line(x+3, y+1, up|left, solid, net, Line)
		x += 5
	} else {
		x, y = x+it.bw, y+1
		c.join(x-1, y, right)
		c.line(x, y, horizontal, solid, net, Line)
		c.line(x+1, y, left|down, solid, net, Line)
		c.put(x, y+1, Cell{R: '◄', Kind: Head})
		c.line(x+1, y+1, left|up, solid, net, Line)
		x += 3
	}
	for i, l := range it.loopLines {
		c.write(x, y+i, l, Note)
	}
}

// net draws the lines of one net through gap i. Each link is walked from end
// to end and the arms add up, so what they share comes out as one line. The
// canvas gets the sum: seeing the net cross another one twice, it would take
// the second time for a third net.
func (p *painter) net(i int, n *net) {
	f := p.f
	turn := -1
	if n.track >= 0 {
		turn = f.starts[i] + f.sizes[i] + f.lead(i) + f.trackAt(n.track)
	}
	type cell struct{ m, k int }
	type ink struct {
		arms arms
		st   stroke
	}
	var order []cell // the map's, to draw the same picture every time
	inks := map[cell]ink{}
	heads := map[*port]bool{}
	for _, l := range n.links {
		st := l.stroke()
		from, to := f.starts[i]+f.sizes[i], f.starts[i+1]
		if l.up.box() {
			from = f.starts[i] + l.up.boxMain()
		} else if !l.up.line() {
			from = f.starts[i] + l.up.main()
		}
		a, b := l.a.at(), l.b.at()
		line := func(m, k int, ar arms) {
			// An arrowhead is the end of the line, not a cell of it.
			if m == from && k == a && l.a.head != headNone || m == to-1 && k == b && l.b.head != headNone {
				return
			}
			at := cell{m, k}
			got, ok := inks[at]
			if !ok {
				order = append(order, at)
				got.st = st
			}
			// A dotted branch leaves a plain trunk.
			inks[at] = ink{got.arms | ar, min(got.st, st)}
		}
		for m := from; m < to; m++ {
			switch {
			case turn < 0 || m < turn:
				line(m, a, p.on|p.off)
			case m > turn:
				line(m, b, p.on|p.off)
			default:
				for k := min(a, b); k <= max(a, b); k++ {
					var ar arms
					if k > min(a, b) {
						ar |= p.left
					}
					if k < max(a, b) {
						ar |= p.right
					}
					if k == a {
						ar |= p.off
					}
					if k == b {
						ar |= p.on
					}
					line(m, k, ar)
				}
			}
		}
		p.end(l.a, from, from-1, p.on, p.off, heads)
		p.end(l.b, to-1, to, p.off, p.on, heads)
	}
	id := p.c.newNet()
	for _, at := range order {
		x, y := p.pt(at.m, at.k)
		p.c.line(x, y, inks[at].arms, inks[at].st, id, Line)
	}
}

// boxMain is a box's size on the main axis, its loop aside.
func (it *item) boxMain() int {
	if it.in.across {
		return it.bw
	}
	return it.bh
}

// end finishes a line where it meets an item: with an arrowhead in cell m,
// or by growing an arm toward the line out of the border in cell edge.
func (p *painter) end(q *port, m, edge int, toward, away arms, done map[*port]bool) {
	if done[q] || !q.it.box() {
		return
	}
	done[q] = true
	if q.head != headNone {
		x, y := p.pt(m, q.at())
		p.c.put(x, y, Cell{R: headRune(q.head, away), Kind: Head})
		return
	}
	if q.fixed || q.it.kind == itemNode && (q.it.bare() || q.it.n.shape == shapeBar) {
		return
	}
	x, y := p.pt(edge, q.at())
	p.c.join(x, y, toward)
}

// headRune is the character for a head pointing in direction a. These four
// triangles are in every font that has the box-drawing characters, and none
// of them is an emoji.
func headRune(h headKind, a arms) rune {
	switch h {
	case headCross:
		return '×'
	case headCircle:
		return '○'
	}
	switch a {
	case up:
		return '▲'
	case left:
		return '◄'
	case right:
		return '►'
	}
	return '▼'
}
