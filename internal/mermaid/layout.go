// =============================================================================
// File: internal/mermaid/layout.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// layout.go lays a graph out the way such pictures are usually made (after
// Sugiyama): nodes in RANKS, every arrow going from one rank to a later one,
// the ranks then ordered so that few arrows cross.
//
//	build   (here)      which rank everything is in
//	fit     (size.go)   how wide the text may be for it all to fit
//	order   (order.go)  the order inside each rank
//	place   (place.go)  where in its rank each item sits
//	route   (route.go)  the way the arrows take between two ranks
//	paint   (paint.go)  onto the canvas
//
// Down the page or across it is the same job with the axes swapped, so
// nothing up to paint knows x from y. The MAIN axis is the way the arrows go
// and the CROSS axis is along a rank:
//
//	flowchart TD:  main ↓  cross →        flowchart LR:  main →  cross ↓
//
// Between ranks, everything is an item, which is what keeps the steps short:
//
//	rank 0   ┌───┐ ┌───┐     a node
//	         └─┬─┘ └─┬─┘
//	rank 1    yes    │       a label: it has a size, so it gets a place, and
//	           ▼     │       nothing can be drawn over it
//	rank 2   ┌───┐   │       a dummy, holding the way open for an arrow that
//	         └───┘   │       goes on past this rank
//	rank 3           ▼
//
// A SUBGRAPH is a FRAME: a layout of its own, which the one around it sees as
// one big item. An arrow to a node inside goes through the frame's border at
// a port, an item in a rank that lies on the border, and the two layouts
// agree on where that is:
//
//	  │         the outer layout ends here,
//	──│──────   at the port,
//	  ▼         and the inner one goes on
//	┌───┐
//
// Everything here is rebuilt for each try; only the graph is kept.

package mermaid

import "slices"

// itemKind is what an item stands for.
type itemKind uint8

const (
	itemNode itemKind = iota
	itemGroup
	itemLabel
	itemDummy
	itemPort
)

// item is one thing with a place in a rank.
type item struct {
	kind  itemKind
	n     *node // a node's or a group's
	sub   *frame
	in    *frame
	rank  int
	order int     // its index in the rank
	pos   int     // where it starts on the cross axis
	at    float64 // the same, while that is still being worked out

	ups, downs []*port // where arrows arrive from, and leave to, the ranks beside it

	text  text // what is written in it, wrapped to lines
	cap   int
	lines []textLine

	loop      bool // a node with an arrow to itself
	loopText  text
	loopCap   int
	loopLines []textLine

	w, h   int // its size
	bw, bh int // a node's box, without its loop
}

// line reports whether the item is a line passing through.
func (it *item) line() bool { return it.kind == itemDummy || it.kind == itemPort }

// box reports whether the item has a border.
func (it *item) box() bool { return it.kind == itemNode || it.kind == itemGroup }

// port is where arrows meet an item. All the arrows a node sends the same
// way share one, and so do those it receives, as long as that can't be
// misread (see attach).
type port struct {
	it    *item
	end   *node    // the node or group the arrows are really tied to
	head  headKind // drawn here, when it is the item itself
	off   int      // from the item's start, on the cross axis
	fixed bool     // off is not for the outer layout to choose
	links []*link
	inner *item // the item of the frame inside that carries it on
}

// at is the port's place on the cross axis.
func (p *port) at() int { return p.it.pos + p.off }

// link is one arrow's way, or the shared way of several, from a rank to the
// next.
type link struct {
	up, low *item
	edges   []*edge
	a, b    *port // on up, and on low
}

// stroke is how the link is drawn: plainly, unless all of it is not.
func (l *link) stroke() stroke {
	st := l.edges[0].st
	for _, e := range l.edges[1:] {
		if e.st != st {
			return solid
		}
	}
	return st
}

// frame is the layout of one group's inside, the root's being the diagram.
type frame struct {
	n      *node
	as     *item // what it is in the frame around it, nil for the root's
	across bool  // main is x
	hard   bool  // cut words and close gaps rather than give up
	low    bool  // the title may go into the lower border
	shelf  bool  // no arrows, so its items just fill rows (size.go)
	items  []*item
	ranks  [][]*item
	links  [][]*link // links[i] join ranks i and i+1
	top    bool      // ranks[0] is the ports on the border
	bottom bool      // and so is the last rank

	title  []textLine
	inTop  bool  // the title fits into the border
	least  int   // the width that takes, with the ports where they are
	gaps   []int // gaps[i] is the room between ranks i and i+1
	starts []int // where each rank starts on the main axis
	sizes  []int // and its size on it
	nets   [][]*net
	w, h   int
}

// flow is an edge as it runs through the ranks: up is the node on its upper
// end, which is not always the one the arrow comes from.
type flow struct {
	up, low         *node
	headUp, headLow headKind
}

// builder makes the frames of one try.
type builder struct {
	g     *graph
	hard  bool
	low   bool              // titles may go into the lower border
	room  int               // the width there is
	edges map[*node][]*edge // by the innermost group around both ends
	flows map[*edge]flow
}

// draw lays the graph out in at most width columns, in the direction its
// author chose if it fits that way, and else in the other: a chain of six
// boxes that is a banner on a web page is a column in a terminal. Cutting
// words comes last.
func (g *graph) draw(width int) ([][]Cell, bool) {
	across := g.root.dir.across()
	for _, hard := range []bool{false, true} {
		for _, a := range []bool{across, !across} {
			if c := g.try(width, a, hard); c != nil {
				return c.cells(), true
			}
		}
	}
	return nil, false
}

// maxRefits bounds how often a layout is made again because something turned
// out to need more columns than were set aside for it: the arrows between two
// ranks, or a title that has to find a place between them.
const maxRefits = 6

// try lays the graph out one way, returning nil when it can't be. A group
// whose title is in the way of an arrow is made wider for it, or if there is
// no room for that, gets its title at the bottom.
func (g *graph) try(width int, across, hard bool) *canvas {
	for _, low := range []bool{false, true} {
		b := &builder{g: g, hard: hard, low: low, room: width, edges: map[*node][]*edge{}, flows: map[*edge]flow{}}
		for _, e := range g.edges {
			in := e.from.in
			for e.to.inside(in) == nil {
				in = in.in
			}
			b.edges[in] = append(b.edges[in], e)
		}
		f := b.frame(g.root, nil, across, g.root.dir.back())
		f.sort()
		moved := false // whether a title was in the way at all
		for range maxRefits {
			if !f.fit(width) {
				break
			}
			f.place(width)
			if ok := f.settled(); ok && f.w <= width {
				c := &canvas{w: width}
				f.paint(c, 0, 0)
				if c.finish(); !c.clash {
					return c
				}
				break
			} else if !ok {
				moved = true
			}
		}
		if !moved {
			return nil
		}
	}
	return nil
}

// frame builds the layout of group n. through are the ports of its item in
// the outer layout that lead to something inside it.
//
// Ranks are counted in slots first, so that there is a place for labels
// between any two ranks of nodes, and the slots nobody used are left out:
//
//	slot 0      ports on the upper border
//	slot 2r+1   nodes of rank r
//	slot 2r+2   labels of the arrows leaving them
//	slot 2R     ports on the lower border
func (b *builder) frame(n *node, through []*port, across, back bool) *frame {
	f := &frame{n: n, across: across, hard: b.hard, low: b.low}
	of := map[*node]*item{}
	for _, k := range n.kids {
		it := &item{kind: itemNode, n: k, in: f, text: k.text, cap: nodeWrap}
		if len(k.kids) > 0 {
			it.kind, it.text = itemGroup, nil
		}
		f.items = append(f.items, it)
		of[k] = it
	}

	edges := b.edges[n]
	rank, last := b.rankItems(f, of, edges, through, back)
	if f.shelf {
		b.subframes(f, across, back)
		f.across = false // rows of boxes, whichever way the diagram runs
		return f
	}

	// Which slots are used.
	used := make([]bool, 2*last+3)
	for r := 0; r <= last; r++ {
		used[2*r+1] = true
	}
	slotOf := func(k *node) int { return 2*rank[of[k.inside(n)]] + 1 }
	labelSlot := map[*edge]int{}
	for _, e := range edges {
		fl, ok := b.flows[e]
		if !ok || e.text == nil {
			continue
		}
		// Next to where the arrow comes from: a "yes" belongs to the
		// question.
		s := slotOf(fl.up) + 1
		if fl.up != e.from {
			s = slotOf(fl.low) - 1
		}
		labelSlot[e], used[s] = s, true
	}
	for _, p := range through {
		if isUp(p) {
			f.top, used[0] = true, true
		} else {
			f.bottom, used[2*last+2] = true, true
		}
	}
	index := make([]int, len(used))
	for s, u := range used {
		if u {
			index[s] = len(f.ranks)
			f.ranks = append(f.ranks, nil)
		}
	}
	f.links = make([][]*link, len(f.ranks))
	put := func(it *item, r int) {
		it.rank, it.in = r, f
		f.ranks[r] = append(f.ranks[r], it)
	}
	for _, it := range f.items {
		put(it, index[2*rank[it]+1])
	}

	// chain leads some edges from one item to another, through an item in
	// every rank between them.
	chain := func(from, to *item, es []*edge, label int) {
		for r := from.rank + 1; r <= to.rank; r++ {
			next := to
			if r < to.rank {
				next = &item{kind: itemDummy}
				if r == label {
					next.kind, next.text, next.cap = itemLabel, text{es[0].text}, labelWrap
				}
				put(next, r)
			}
			f.links[r-1] = append(f.links[r-1], &link{up: from, low: next, edges: es})
			from = next
		}
	}
	for _, p := range through {
		p.inner = &item{kind: itemPort}
		inside := of[p.end.inside(n)]
		var es []*edge
		for _, l := range p.links {
			es = append(es, l.edges...)
		}
		if isUp(p) {
			put(p.inner, 0)
			chain(p.inner, inside, es, -1)
		} else {
			put(p.inner, len(f.ranks)-1)
			chain(inside, p.inner, es, -1)
		}
	}
	for _, e := range edges {
		if fl, ok := b.flows[e]; ok {
			label := -1
			if s, ok := labelSlot[e]; ok {
				label = index[s]
			}
			chain(of[fl.up.inside(n)], of[fl.low.inside(n)], []*edge{e}, label)
		}
	}
	for _, ls := range f.links {
		b.attach(ls)
	}
	b.subframes(f, across, back)
	f.gaps = make([]int, len(f.ranks))
	f.nets = make([][]*net, len(f.ranks))
	for i := range f.links {
		f.nets[i] = netsOf(f.links[i])
	}
	return f
}

// isUp reports whether a port is on its item's upper side.
func isUp(p *port) bool { return slices.Contains(p.it.ups, p) }

// subframes builds the frames of f's groups. A group may run in a direction
// of its own as long as no arrow goes through its border: the two layouts
// would have to agree on where, and theirs would be different borders.
func (b *builder) subframes(f *frame, across, back bool) {
	for _, it := range f.items {
		if it.kind != itemGroup {
			continue
		}
		var through []*port
		for _, p := range slices.Concat(it.ups, it.downs) {
			if p.end != it.n {
				p.fixed = true
				through = append(through, p)
			}
		}
		across, back := across, back
		if d := it.n.dir; d != dirNone && len(through) == 0 {
			across, back = d.across(), d.back()
		}
		it.sub = b.frame(it.n, through, across, back)
		it.sub.as = it
	}
}

// rankItems gives every item of f a rank, the last of which is last, and
// settles which way each edge runs.
func (b *builder) rankItems(f *frame, of map[*node]*item, edges []*edge, through []*port, back bool) (rank map[*item]int, last int) {
	rank = map[*item]int{}
	linked := map[*item]bool{}
	for _, p := range through {
		linked[of[p.end.inside(f.n)]] = true
	}
	out := map[*item][]*item{}
	ins := map[*item]int{}
	type pair struct{ up, low *item }
	ends := func(e *edge) pair {
		p := pair{of[e.from.inside(f.n)], of[e.to.inside(f.n)]}
		if back {
			p.up, p.low = p.low, p.up
		}
		return p
	}
	for _, e := range edges {
		p := ends(e)
		if p.up == p.low {
			it := p.up
			it.loop, it.loopCap = true, labelWrap
			if e.text != nil {
				it.loopText = append(it.loopText, e.text)
			}
			continue
		}
		linked[p.up], linked[p.low] = true, true
		out[p.up] = append(out[p.up], p.low)
		ins[p.low]++
	}
	if f.shelf = len(linked) == 0; f.shelf {
		return rank, 0
	}

	// An arrow back to a node the walk is still under closes a circle, and
	// is run the other way round. The walk starts at the nodes nothing leads
	// to, so that it goes the way the reader does.
	const (
		under = 1
		done  = 2
	)
	state := map[*item]int{}
	turned := map[pair]bool{}
	var walk func(it *item)
	var topo []*item // the last first
	walk = func(it *item) {
		state[it] = under
		for _, o := range out[it] {
			switch state[o] {
			case 0:
				walk(o)
			case under:
				turned[pair{it, o}] = true
			}
		}
		state[it] = done
		topo = append(topo, it)
	}
	for _, roots := range []bool{true, false} {
		for _, it := range f.items {
			if state[it] == 0 && (!roots || ins[it] == 0) {
				walk(it)
			}
		}
	}
	down := map[*item][]*item{} // out, without circles
	for _, e := range edges {
		p := ends(e)
		if p.up == p.low {
			continue
		}
		fl := flow{up: e.from, low: e.to, headUp: e.tail, headLow: e.head}
		if back != turned[p] {
			fl = flow{up: e.to, low: e.from, headUp: e.head, headLow: e.tail}
		}
		b.flows[e] = fl
		if turned[p] {
			p.up, p.low = p.low, p.up
		}
		down[p.up] = append(down[p.up], p.low)
	}
	// Each as far up as what leads to it allows. The order of topo is still
	// right with the circles turned: the walk had left p.low before p.up.
	for i := len(topo) - 1; i >= 0; i-- {
		for _, o := range down[topo[i]] {
			rank[o] = max(rank[o], rank[topo[i]]+1)
		}
	}
	// And one that nothing leads to down to just above what it leads to.
	led := map[*item]bool{}
	for _, os := range down {
		for _, o := range os {
			led[o] = true
		}
	}
	for _, it := range f.items {
		if !led[it] && len(down[it]) > 0 {
			r := rank[down[it][0]]
			for _, o := range down[it] {
				r = min(r, rank[o])
			}
			rank[it] = r - 1
		}
		last = max(last, rank[it])
	}
	b.fillIn(f, linked, rank, &last)
	return rank, last
}

// fillIn finds ranks for the items no arrow touches. Across the page they go
// where a column is short. Down it they go where a row has room, and rows
// are added when none has.
func (b *builder) fillIn(f *frame, linked map[*item]bool, rank map[*item]int, last *int) {
	room := b.room - 4*f.n.depth()
	used := make([]int, *last+1)
	size := func(it *item) int {
		switch {
		case f.across:
			return 1
		case it.kind == itemGroup:
			return room // it can be any width, so it gets a row
		}
		return widest(it.text.wrap(nodeWrap)) + 6
	}
	for _, it := range f.items {
		if linked[it] {
			used[rank[it]] += size(it)
		}
	}
	for _, it := range f.items {
		if linked[it] {
			continue
		}
		best := -1
		for r, u := range used {
			if f.across && (best < 0 || u < used[best]) || !f.across && best < 0 && u+size(it) <= room {
				best = r
			}
		}
		if best < 0 {
			best = len(used)
			used = append(used, 0)
			*last = best
		}
		rank[it] = best
		used[best] += size(it)
	}
}

// attach gives the links between two ranks their ports. Arrows that share a
// port share the way to it, so the question is which may:
//
//	   A         A   B        A   B
//	┌──┴──┐      └─┬─┘        ├─┐ │      A→C and A→D, but B→D only.
//	▼     ▼        ▼          ▼ ▼ ▼      Joined at D, B would seem to
//	C     D        C          C  D       lead to C as well.
//
// All that leave a node may: the way splits, and every branch is A's. Of
// those that arrive, only the ones that aren't themselves a branch may, so
// no way both splits and joins between two ranks. The head has to be the
// same too, being drawn once.
func (b *builder) attach(links []*link) {
	type key struct {
		it   *item
		end  *node
		head headKind
		solo *link
	}
	ports := map[key]*port{}
	get := func(k key, l *link, side *[]*port) *port {
		p := ports[k]
		if p == nil {
			p = &port{it: k.it, end: k.end}
			if k.it.n == k.end {
				p.head = k.head
			}
			ports[k] = p
			*side = append(*side, p)
		}
		p.links = append(p.links, l)
		return p
	}
	for _, l := range links {
		k := key{it: l.up}
		if l.up.box() {
			fl := b.flows[l.edges[0]]
			k.end, k.head = fl.up, fl.headUp
		}
		l.a = get(k, l, &l.up.downs)
	}
	clear(ports)
	for _, l := range links {
		k := key{it: l.low}
		if l.low.box() {
			fl := b.flows[l.edges[0]]
			k.end, k.head = fl.low, fl.headLow
			if len(l.a.links) > 1 {
				k.solo = l
			}
		}
		l.b = get(k, l, &l.low.ups)
	}
}
