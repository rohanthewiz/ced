// =============================================================================
// File: internal/mermaid/place.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// place.go works out where on the cross axis everything goes, the order in
// each rank being settled.
//
// What makes such a picture readable is that arrows run straight, so each
// item wants to be where its neighbours in the ranks beside it are. Nearly
// all of it is one small problem, solved by settle: things in a row, each
// with a place it would like and a size, moved as little as possible so that
// they don't overlap and stay in the room there is.
//
//	wanted   ├──A──┤          A wants to be here, and B and C over each other
//	              ├──B──┤
//	               ├──C──┤
//	settled  ├──A──┤ ├──B──┤ ├──C──┤
//
// The ranks are settled in turn, each against the others as they are, over
// and over; every step makes the whole a little straighter and none can make
// it worse, so it comes to rest. Ports are settled the same way along the
// side of their box.

package mermaid

import (
	"math"
	"slices"
)

// Rounds of settling: first each way, looking only at the ranks already
// done, then with both sides at once.
const (
	oneWayRounds = 3
	bothRounds   = 20
)

// settle finds places for things of the given sizes, in this order and at
// least gap[i] after the one before, as near as possible to where they want
// to be: the least sum of weight × distance². All of it is at least 0 and
// ends by room, if it can.
//
// Taking the sizes and gaps of everything before it off each place turns
// "don't overlap" into "don't decrease", and what is nearest to a sequence
// under that rule comes of averaging every stretch of it that does (pool
// adjacent violators). Keeping to the room is then cutting off both ends.
func settle(want, weight []float64, size, gap []int, room int) []float64 {
	type pool struct {
		sum, weight float64
		n           int
	}
	n := len(want)
	before := make([]int, n+1)
	var pools []pool
	for i := range n {
		start := before[i]
		if i > 0 {
			start += gap[i]
		}
		before[i], before[i+1] = start, start+size[i]
		p := pool{(want[i] - float64(start)) * weight[i], weight[i], 1}
		for len(pools) > 0 {
			q := pools[len(pools)-1]
			if q.sum/q.weight <= p.sum/p.weight {
				break
			}
			p = pool{p.sum + q.sum, p.weight + q.weight, p.n + q.n}
			pools = pools[:len(pools)-1]
		}
		pools = append(pools, p)
	}
	most := math.Max(float64(room-before[n]), 0)
	out := make([]float64, 0, n)
	for _, p := range pools {
		z := math.Min(math.Max(p.sum/p.weight, 0), most)
		for range p.n {
			out = append(out, z+float64(before[len(out)]))
		}
	}
	return out
}

// round is the nearest whole place. Everything settle keeps apart by whole
// numbers stays that far apart.
func round(x float64) int { return int(math.Floor(x + 0.5)) }

// endless is the cross axis across the page: as long as it takes.
const endless = 1 << 20

// place lays the frame out in at most room columns. The sizes are settled,
// and so is that they fit; afterwards f.w and f.h are what it came to.
func (f *frame) place(room int) {
	inner := room - f.pad()
	for _, r := range f.ranks {
		groups := 0
		for _, it := range r {
			if it.kind == itemGroup {
				groups++
			}
		}
		// The room a rank leaves over goes to its groups, whose insides may
		// straighten out in it. They give back what they don't use.
		spare := 0
		if groups > 0 && !f.across {
			spare = max(inner-f.rankWidth(r), 0) / groups
		}
		for _, it := range r {
			if it.kind != itemGroup {
				continue
			}
			it.sub.place(it.w + spare)
			it.measure()
			for _, p := range slices.Concat(it.ups, it.downs) {
				if p.fixed {
					p.off = it.sub.origin() + p.inner.pos
				}
			}
		}
	}
	if f.across {
		inner = endless
	}
	f.spread(inner)
	for i := range f.links {
		f.setPorts(i)
		f.dodge(i)
	}
	f.route()
	f.extend()
}

// origin is where the cross axis of the inside starts in the frame.
func (f *frame) origin() int {
	switch {
	case f.n.in == nil:
		return 0
	case f.across:
		return 1 + f.titleRows()
	}
	return 2
}

// portOff is where a port is on its item, or will likely be.
func portOff(p *port) int {
	if p.fixed {
		return p.off
	}
	return p.it.middle()
}

// pull is how much a link wants to be straight. Long arrows most of all: a
// step in one is a step in the middle of nowhere. One of several from the
// same port least, as they can't all be; what it mostly does is to put the
// port in the middle of them.
func (l *link) pull() float64 {
	a, b := l.up.box(), l.low.box()
	switch {
	case len(l.a.links) > 1 || len(l.b.links) > 1:
		return 1
	case !a && !b:
		return 16
	case !a || !b:
		return 6
	}
	return 2
}

// spread gives every item its place in its rank.
func (f *frame) spread(room int) {
	for _, r := range f.ranks {
		at := 0
		for i, it := range r {
			if i > 0 {
				at += f.apart(r[i-1], it)
			}
			it.at = float64(at)
			at += it.cross()
		}
	}
	last := len(f.ranks) - 1
	for range oneWayRounds {
		for i := 1; i <= last; i++ {
			f.settleRank(i, true, false, room)
		}
		for i := last - 1; i >= 0; i-- {
			f.settleRank(i, false, true, room)
		}
	}
	for k := range bothRounds {
		for i := range f.ranks {
			if k%2 == 1 {
				i = last - i
			}
			f.settleRank(i, true, true, room)
		}
	}
	for _, r := range f.ranks {
		for _, it := range r {
			it.pos = round(it.at)
		}
	}
	f.straighten(room)
	first := endless
	for _, r := range f.ranks {
		if len(r) > 0 {
			first = min(first, r[0].pos)
		}
	}
	for _, r := range f.ranks {
		for _, it := range r {
			it.pos -= first
		}
	}
}

// settleRank moves rank i to where the rank above it, the one below, or both
// would have it.
func (f *frame) settleRank(i int, above, below bool, room int) {
	r := f.ranks[i]
	want, weight := make([]float64, len(r)), make([]float64, len(r))
	size, gap := make([]int, len(r)), make([]int, len(r))
	for j, it := range r {
		size[j] = it.cross()
		if j > 0 {
			gap[j] = f.apart(r[j-1], it)
		}
		// Hardly anything holds a thing in place that nothing pulls at.
		want[j], weight[j] = it.at*0.01, 0.01
		add := func(p *port, l *link, o *port) {
			w := l.pull()
			want[j] += w * (o.it.at + float64(portOff(o)-portOff(p)))
			weight[j] += w
		}
		if above {
			for _, p := range it.ups {
				for _, l := range p.links {
					add(p, l, l.a)
				}
			}
		}
		if below {
			for _, p := range it.downs {
				for _, l := range p.links {
					add(p, l, l.b)
				}
			}
		}
		want[j] /= weight[j]
	}
	for j, at := range settle(want, weight, size, gap, room) {
		r[j].at = at
	}
}

// straighten takes out the steps of a cell or two that rounding left in
// arrows past a rank. A box needs no help: its port can move.
func (f *frame) straighten(room int) {
	const small = 3
	move := func(p, q *port) {
		if p.it.box() {
			return
		}
		d := q.it.pos + portOff(q) - p.it.pos - portOff(p)
		if d == 0 || d > small || d < -small {
			return
		}
		r, i, to := f.ranks[p.it.rank], p.it.order, p.it.pos+d
		if i > 0 && to < r[i-1].pos+r[i-1].cross()+f.apart(r[i-1], r[i]) || to < 0 {
			return
		}
		if end := to + p.it.cross(); i+1 < len(r) && end+f.apart(r[i], r[i+1]) > r[i+1].pos || end > room {
			return
		}
		p.it.pos = to
	}
	for _, ls := range f.links {
		for _, l := range ls {
			if len(l.a.links) == 1 {
				move(l.b, l.a)
			}
		}
	}
	for i := len(f.links) - 1; i >= 0; i-- {
		for _, l := range f.links[i] {
			if len(l.b.links) == 1 {
				move(l.a, l.b)
			}
		}
	}
}

// reach is the first and the last place a port of the item can be.
func (it *item) reach() (lo, hi int) {
	if !it.box() || it.kind == itemNode && it.bare() {
		return it.pos + it.middle(), it.pos + it.middle()
	}
	return it.pos + 1, it.pos + it.span() - 2
}

// setPorts places the ports between ranks i and i+1, the upper side first;
// the lower one can then line up with it.
func (f *frame) setPorts(i int) {
	if i+1 >= len(f.ranks) {
		return
	}
	set := map[*port]bool{}
	for _, it := range f.ranks[i] {
		f.setSide(it, it.downs, set)
	}
	for _, it := range f.ranks[i+1] {
		f.setSide(it, it.ups, set)
	}
}

// setSide places the ports on one side of an item. Each would like its arrow
// to go straight, and one that is shared, the middle.
func (f *frame) setSide(it *item, ports []*port, set map[*port]bool) {
	if len(ports) == 0 {
		return
	}
	lo, hi := it.reach()
	mid := it.pos + it.middle()
	if it.kind == itemLabel && !it.in.across && len(ports[0].links) == 1 {
		// The line may meet a label anywhere near its middle. That is
		// better than a step of a cell or two just before it.
		p, l := ports[0], ports[0].links[0]
		o := l.b
		if o == p {
			o = l.a
		}
		slack, c := max(it.w/4, 1), o.it.pos+portOff(o)
		if (set[o] || o.fixed || !o.it.box()) && c >= max(mid-slack, it.pos) && c <= min(mid+slack, it.pos+it.w-1) {
			lo, hi = c, c
		}
	}
	if lo == hi {
		for _, p := range ports {
			p.off, set[p] = lo-it.pos, true
		}
		return
	}
	want := map[*port]float64{}
	for _, p := range ports {
		if p.fixed {
			want[p] = float64(p.at())
			continue
		}
		at := mid
		for _, l := range p.links {
			o := l.b
			if o == p {
				o = l.a
			}
			c := o.it.pos + portOff(o)
			switch olo, ohi := o.it.reach(); {
			case set[o]:
				c = o.at()
			case !o.fixed && len(o.links) == 1 && max(lo, olo) <= min(hi, ohi):
				// Two boxes facing each other: the place in both nearest to
				// halfway between their middles.
				c = min(max((mid+c)/2, lo, olo), hi, ohi)
			}
			switch {
			case len(p.links) > 1:
				// A shared one moves a cell or two, if that makes one of
				// its branches straight.
				if c >= mid-3 && c <= mid+3 {
					at = c
				}
			case lo <= c && c <= hi:
				at = c
			case len(ports) > 1 && c < lo:
				at = mid - it.span()/4
			case len(ports) > 1:
				at = mid + it.span()/4
			}
		}
		want[p] = float64(min(max(at, lo), hi))
	}
	ports = slices.Clone(ports)
	slices.SortStableFunc(ports, func(a, b *port) int { return compare(want[a], want[b]) })
	wants, weight := make([]float64, len(ports)), make([]float64, len(ports))
	size, gap := make([]int, len(ports)), make([]int, len(ports))
	for j, p := range ports {
		wants[j], weight[j], size[j], gap[j] = want[p]-float64(lo), 1, 1, f.portGap()
		if p.fixed {
			weight[j] = 1e6
		}
	}
	for j, at := range settle(wants, weight, size, gap, hi-lo+1) {
		if p := ports[j]; !p.fixed {
			p.off = lo - it.pos + round(at)
		}
		set[ports[j]] = true
	}
	// The fixed ones didn't really move aside for the others, so one that
	// ended up beside one of them takes the nearest place that is free.
	free := func(p *port, c int) bool {
		return !slices.ContainsFunc(ports, func(o *port) bool {
			return o != p && o.at() >= c-f.portGap() && o.at() <= c+f.portGap()
		})
	}
	for _, p := range ports {
		for d := 0; !p.fixed && d <= hi-lo; d++ {
			if c := p.at() - d; c >= lo && free(p, c) {
				p.off -= d
				break
			}
			if c := p.at() + d; c <= hi && free(p, c) {
				p.off += d
				break
			}
		}
	}
}

// portGap is the room between two ports. Side by side a cell between them
// keeps two arrowheads apart; one above the other they are apart as it is.
func (f *frame) portGap() int {
	if f.across {
		return 0
	}
	return 1
}

// dodge moves ports out of each other's way. Where one arrow comes down to a
// rank in the very column another left the one above in, the two share it,
// and only one order of their turns keeps them apart (route.go):
//
//	┌─┴─┐ ┌─┴─┐       two such pairs can ask for opposite
//	  │     │         orders, and a step aside is simpler
//	  └──┐  …         than finding out
func (f *frame) dodge(i int) {
	if i+1 >= len(f.ranks) {
		return
	}
	var ups, lows []*port
	for _, it := range f.ranks[i] {
		ups = append(ups, it.downs...)
	}
	for _, it := range f.ranks[i+1] {
		lows = append(lows, it.ups...)
	}
	// clear reports whether nobody unrelated is across from p at place c.
	clear := func(p *port, c int, others []*port) bool {
		for _, o := range others {
			if o.at() != c {
				continue
			}
			if !slices.ContainsFunc(p.links, func(l *link) bool { return l.a == o || l.b == o }) {
				return false
			}
		}
		return true
	}
	aside := func(p *port, side, others []*port) {
		if clear(p, p.at(), others) || p.fixed || !p.it.box() {
			return
		}
		lo, hi := p.it.reach()
		for _, d := range []int{1, -1, 2, -2, 3, -3} {
			c := p.at() + d
			if c < lo || c > hi || !clear(p, c, others) || slices.ContainsFunc(side, func(o *port) bool {
				return o != p && o.it == p.it && o.at() >= c-f.portGap() && o.at() <= c+f.portGap()
			}) {
				continue
			}
			p.off += d
			return
		}
	}
	for _, p := range lows {
		aside(p, lows, ups)
	}
	for _, p := range ups {
		aside(p, ups, lows)
	}
}
