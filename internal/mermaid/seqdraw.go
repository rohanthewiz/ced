// =============================================================================
// File: internal/mermaid/seqdraw.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// seqdraw.go draws a sequence diagram: a column per participant with a line
// down from its name, and the steps below each other across them.
//
//	  ┌─────────┐ ┌────────┐
//	  │ browser │ │ catway │
//	  └────┬────┘ └───┬────┘
//	       │  GET /   │           the text over the arrow
//	       ├─────────►│
//	┌─ loop until it answers ──┐  a block, around all the columns
//	│      │          ├─┐ look │  a message to oneself
//	│      │          │◄┘      │
//	└──────────────────────────┘
//	       │          │
//
// Height is free again, so all the thought goes into the columns. How far
// apart two of them are is up to the longest text between them. That gives a
// smallest width for any length the texts are wrapped to, and the longest
// one whose width fits the pane is taken.
//
// With many columns in a narrow pane no length is good: seven participants
// in 84 columns leave nine for a text. From there on texts run over the
// columns beside theirs instead. A column that is broken for a line is
// still a column; a sentence broken into nines isn't a sentence any more.

package mermaid

import "strconv"

// How texts are wrapped. minBetween is the shortest length at which they are
// kept between their columns, and overWrap the length of those that aren't,
// down to minOver where the edge is near.
const (
	maxBetween = 60
	minBetween = 18
	overWrap   = 44
	minOver    = 24
	noteWrap   = 40
)

// footFrom is how long a diagram is when the names are worth repeating at
// its lower end: a pane doesn't show both ends of it at once.
const footFrom = 30

// seqPainter draws one sequence.
type seqPainter struct {
	s     *sequence
	c     *canvas
	over  bool         // texts may run over the columns beside them
	names [][]textLine // what is in each box
	half  []int        // the width of a box to the left of its line
	wide  []int        // and all of it
	at    []int        // the column each line is in
	lo    int          // the first and the last place the steps may use
	hi    int
	y     int // the row being drawn

	lines  []int // each line's net
	active []int // how many times each is active
	busy   []map[int]bool
}

// draw lays the diagram out in at most width columns.
func (s *sequence) draw(width int) ([][]Cell, bool) {
	p := &seqPainter{s: s}
	margin := 2 * s.depth // on each side, for the borders of blocks
	room := width - 2*margin
	total := 0
	fits := func(length int, names ...int) bool {
		for _, n := range names {
			p.measure(n)
			if total = p.columns(length); total <= room {
				return true
			}
		}
		return false
	}
	ok := false
	for length := maxBetween; length >= minBetween && !ok; length -= 2 {
		ok = fits(length, 24, 16, 12)
	}
	if !ok {
		p.over = true
		// Now it is the names that need the room.
		for _, name := range []int{16, 12, 10, 9, 8, 7, 6} {
			for length := minBetween; length >= 0 && !ok; length -= 3 {
				ok = fits(length, name)
			}
		}
		if !ok {
			return nil, false
		}
		// What is left over goes between the columns, evenly.
		n := len(p.at)
		for i := range p.at {
			p.at[i] += (room - total) * i / n
		}
		total = room
	}
	for i := range p.at {
		p.at[i] += margin
	}
	p.lo, p.hi = margin, margin+total-1
	p.c = &canvas{w: total + 2*margin}
	p.paint()
	if p.c.clash {
		return nil, false
	}
	return p.c.cells(), true
}

// measure wraps the names to n columns and sizes their boxes.
func (p *seqPainter) measure(n int) {
	p.names, p.half, p.wide = nil, nil, nil
	for _, a := range p.s.actors {
		lines := a.text.wrap(n)
		w := widest(lines) + 4
		p.names, p.wide, p.half = append(p.names, lines), append(p.wide, w), append(p.half, (w-1)/2)
	}
}

// columns places the lines as close together as the names allow and texts
// of the given length, 0 for not minding the texts, and returns the width
// that takes. Every rule is of the form "this line at least so far after
// that one", so going from left to right once settles it.
func (p *seqPainter) columns(length int) int {
	n := len(p.s.actors)
	type rule struct{ from, dist int }
	rules := make([][]rule, n)
	first := make([]int, n) // at least so far from the left edge
	after := make([]int, n) // the room needed to the right of the last line
	apart := func(a, b, dist int) { rules[b] = append(rules[b], rule{a, dist}) }
	right := func(a, dist int) {
		if a+1 < n {
			apart(a, a+1, dist+1)
		}
		after[a] = max(after[a], dist)
	}
	left := func(a, dist int) {
		if a > 0 {
			apart(a-1, a, dist+1)
		} else {
			first[0] = max(first[0], dist)
		}
	}
	for i := range n {
		left(i, p.half[i])
		right(i, p.wide[i]-p.half[i])
		if i > 0 {
			apart(i-1, i, p.wide[i-1]-p.half[i-1]+p.half[i]+1)
		}
	}
	for _, st := range p.s.steps {
		if length == 0 || st.kind != stepMessage && st.kind != stepNote {
			continue
		}
		w := widest(st.lines(length))
		a, b := min(st.from, st.to), max(st.from, st.to)
		switch {
		case st.kind == stepMessage && a == b:
			right(a, 4+w)
		case st.kind == stepMessage:
			apart(a, b, w+3)
		case st.side > 0:
			right(a, w+6)
		case st.side < 0:
			left(a, w+6)
		case a == b:
			left(a, (w+3)/2)
			right(a, w/2+3)
		default:
			apart(a, b, w-1)
		}
	}
	p.at = make([]int, n)
	total := 0
	for i := range n {
		p.at[i] = first[i]
		for _, r := range rules[i] {
			p.at[i] = max(p.at[i], p.at[r.from]+r.dist)
		}
		// Only the last line's room to the right is the edge's business: the
		// others' has been given to the lines after them.
		total = max(total, p.at[i]+p.wide[i]-p.half[i])
	}
	return max(total, p.at[n-1]+after[n-1])
}

// lines wraps a step's text, with the message's number in front of it.
func (st *step) lines(width int) []textLine {
	if st.text == nil {
		if st.number == 0 {
			return nil
		}
		return []textLine{st.count()}
	}
	lines := text{st.text}.wrap(width)
	if st.number > 0 {
		lines[0] = append(append(st.count(), glyph{r: ' '}), lines[0]...)
	}
	return lines
}

// count is a message's number as it is drawn.
func (st *step) count() textLine {
	var l textLine
	for _, r := range strconv.Itoa(st.number) + "." {
		l = append(l, glyph{r: r})
	}
	return l
}

// seqBlock is a block being drawn: where its border started, and the rows
// its parts are divided at.
type seqBlock struct {
	top      int
	divided  []int
	captions map[int][]textLine // by the row their border is in
}

// paint draws everything, the lines last: they go on wherever nothing else
// was drawn.
func (p *seqPainter) paint() {
	n := len(p.s.actors)
	p.active, p.busy = make([]int, n), make([]map[int]bool, n)
	for i := range n {
		p.lines, p.busy[i] = append(p.lines, p.c.newNet()), map[int]bool{}
	}
	p.boxes(true)
	top := p.y
	var blocks []*seqBlock
	for _, st := range p.s.steps {
		from := p.y
		switch st.kind {
		case stepOpen, stepDivide:
			if st.kind == stepOpen {
				blocks = append(blocks, &seqBlock{top: p.y, captions: map[int][]textLine{}})
			}
			b := blocks[len(blocks)-1]
			if st.kind == stepDivide {
				b.divided = append(b.divided, p.y)
			}
			rows := 1
			if st.text != nil {
				edge := 2 * (len(blocks) - 1)
				b.captions[p.y] = text{st.text}.wrap(p.c.w - 2*edge - 6)
				rows = len(b.captions[p.y])
			}
			p.y += rows
		case stepClose:
			b := blocks[len(blocks)-1]
			p.block(b, 2*(len(blocks)-1))
			blocks = blocks[:len(blocks)-1]
			p.y++
		case stepNote:
			p.note(st)
		case stepMessage:
			p.message(st)
		}
		p.activate(st, from)
	}
	bottom := p.y
	if p.y-top >= footFrom {
		p.boxes(false)
	} else {
		bottom++ // a bit of line after the last step
	}
	for i, x := range p.at {
		for y := top; y < bottom; y++ {
			p.lifeline(i, x, y)
		}
	}
}

// boxes draws the names, all in boxes of one height.
func (p *seqPainter) boxes(above bool) {
	h := 0
	for _, l := range p.names {
		h = max(h, len(l))
	}
	for i, x := range p.at {
		x0, inner := x-p.half[i], p.wide[i]-4
		p.c.box(x0, p.y, p.wide[i], h+2, square, solid, Border)
		if above {
			p.c.join(x, p.y+h+1, down)
		} else {
			p.c.join(x, p.y, up)
		}
		for j, l := range p.names[i] {
			p.c.write(x0+2+(inner-len(l))/2, p.y+1+(h-len(p.names[i]))/2+j, l, Text)
		}
	}
	p.y += h + 2
}

// lifeline draws a cell of a participant's line, unless something is there
// already: a text or a border. A message passing by is crossed.
func (p *seqPainter) lifeline(i, x, y int) {
	s := p.c.at(x, y)
	if s == nil || s.R != 0 || s.arms != 0 && (s.Kind != Line || s.over || s.net == p.lines[i]) {
		return
	}
	p.c.line(x, y, vertical, p.weight(i, y), p.lines[i], Line)
}

// weight is how a participant's line is drawn in row y: heavy while it is
// active.
func (p *seqPainter) weight(i, y int) stroke {
	if p.busy[i][y] {
		return heavy
	}
	return solid
}

// activate notes which columns are active in the rows from row from on that
// a step took, and what the step changes about it.
func (p *seqPainter) activate(st *step, from int) {
	mark := func(from int) {
		for i, n := range p.active {
			for y := from; n > 0 && y < p.y; y++ {
				p.busy[i][y] = true
			}
		}
	}
	mark(from)
	if st.active == 0 {
		return
	}
	i := st.from
	if st.kind == stepMessage && st.active > 0 {
		i = st.to
	}
	p.active[i] = max(p.active[i]+st.active, 0)
	mark(p.y - 1) // from the arrow on, not from the row after it
}

// tee is the cell of a participant's line that a message leaves or, without
// an arrowhead, reaches.
func (p *seqPainter) tee(i, y int, a arms) {
	p.c.line(p.at[i], y, vertical|a, solid, p.lines[i], Line)
}

// message draws an arrow and its text.
func (p *seqPainter) message(st *step) {
	if st.from == st.to {
		p.loop(st)
		return
	}
	a, b := p.at[st.from], p.at[st.to]
	lo, hi := min(a, b), max(a, b)
	width := hi - lo - 3
	lines := st.lines(width)
	x := lo + 2
	if p.over && widest(st.lines(overWrap)) > width {
		// It starts at the arrow's left end and runs on to the right. Where
		// that leaves too little for a sentence, it ends at the edge.
		room := p.hi + 1 - x
		if room < minOver {
			room = p.hi + 1 - p.lo
		}
		lines = st.lines(max(width, min(overWrap, room)))
		width = widest(lines)
		x = max(min(x, p.hi+1-width), p.lo)
	}
	for _, l := range lines {
		at := x + (width-len(l))/2
		if p.over && width > hi-lo-3 {
			at = x
		}
		p.c.write(at, p.y, l, Note)
		p.y++
	}
	out, in, pointing, back := right, left, right, left
	if a > b {
		out, in, pointing, back = left, right, left, right
	}
	if st.tail == headNone {
		p.tee(st.from, p.y, out)
	}
	if st.head == headNone {
		p.tee(st.to, p.y, in)
	}
	net := p.c.newNet()
	for x := lo + 1; x < hi; x++ {
		switch {
		case st.head != headNone && (x == b-1 || x == b+1):
			p.c.put(x, p.y, Cell{R: headRune(st.head, pointing), Kind: Head})
		case st.tail != headNone && (x == a-1 || x == a+1):
			p.c.put(x, p.y, Cell{R: headRune(st.tail, back), Kind: Head})
		default:
			p.c.line(x, p.y, horizontal, st.st, net, Line)
		}
	}
	p.y++
}

// loop draws a message to oneself, its text to the right of it, or to the
// left where the right has no room for it.
func (p *seqPainter) loop(st *step) {
	i := st.from
	x := p.at[i]
	end := p.hi // the last column the text may use
	if !p.over && i+1 < len(p.at) {
		end = p.at[i+1] - 2
	}
	dir, room := 1, end-x-3
	if want := widest(st.lines(overWrap)); room < want && p.over && x-3-p.lo > room {
		dir, room = -1, x-3-p.lo
	}
	lines := st.lines(min(max(room, 1), overWrap+maxBetween*btoi(!p.over)))
	near, far := right, left
	if dir < 0 {
		near, far = left, right
	}
	net := p.c.newNet()
	p.tee(i, p.y, near)
	p.c.line(x+dir, p.y, horizontal, st.st, net, Line)
	p.c.line(x+2*dir, p.y, far|down, st.st, net, Line)
	p.c.line(x+2*dir, p.y+1, far|up, st.st, net, Line)
	if st.head != headNone {
		p.c.put(x+dir, p.y+1, Cell{R: headRune(st.head, far), Kind: Head})
	} else {
		p.tee(i, p.y+1, near)
		p.c.line(x+dir, p.y+1, horizontal, st.st, net, Line)
	}
	for j, l := range lines {
		at := x + 4
		if dir < 0 {
			at = x - 3 - len(l)
		}
		p.c.write(at, p.y+j, l, Note)
	}
	p.y += max(len(lines), 2)
}

// btoi is 1 for true.
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// note draws a note: a box over the lines it is about.
func (p *seqPainter) note(st *step) {
	a, b := p.at[st.from], p.at[st.to]
	most := p.hi - p.lo + 1
	switch {
	case st.side > 0:
		most = p.hi - a - 1
	case st.side < 0:
		most = a - 1 - p.lo
	}
	least := 0
	if st.side == 0 && b > a {
		least = b - a + 5
	}
	lines := st.lines(max(min(max(noteWrap, least-4), most-4), 1))
	w := max(widest(lines)+4, least)
	x := (a+b)/2 - (w-1)/2
	switch {
	case st.side > 0:
		x = a + 2
	case st.side < 0:
		x = a - 1 - w
	default:
		x = max(min(x, p.hi+1-w), p.lo)
	}
	p.c.box(x, p.y, w, len(lines)+2, square, dotted, Frame)
	for j, l := range lines {
		p.c.write(x+2+(w-4-len(l))/2, p.y+1+j, l, Note)
	}
	for j := range lines { // so that no line shows through beside the text
		for i := x + 1; i < x+w-1; i++ {
			if s := p.c.at(i, p.y+1+j); s != nil && s.R == 0 {
				s.R = ' '
			}
		}
	}
	p.y += len(lines) + 2
}

// block draws the border of a block that ends in this row. All blocks go
// around all the columns, one inside the other two further in: it is the
// rows a block is about.
func (p *seqPainter) block(b *seqBlock, edge int) {
	x, w := edge, p.c.w-2*edge
	c := p.c
	c.box(x, b.top, w, p.y-b.top+1, square, solid, Frame)
	for _, y := range b.divided {
		c.join(x, y, right)
		c.join(x+w-1, y, left)
		for i := x + 1; i < x+w-1; i++ {
			c.line(i, y, horizontal, dotted, 0, Frame)
		}
	}
	for y, lines := range b.captions {
		if !c.caption(x+2, x+w-1, y, lines[0]) {
			c.clash = true
		}
		for j, l := range lines[1:] {
			c.write(x+3, y+1+j, l, Title)
		}
	}
}
