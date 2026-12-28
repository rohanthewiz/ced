// =============================================================================
// File: internal/mermaid/route.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// route.go takes the arrows through the gap between two ranks. An arrow that
// isn't straight goes along the main axis, turns, runs across the gap on a
// TRACK, and turns back:
//
//	└──┬──┘   └──┬──┘
//	   │      ┌──┴──────┐      track 0
//	   └──────│──┐      │      track 1
//	          ▼  ▼      ▼
//
// Arrows that share a port are one NET and share the track too. Each net
// gets one, and two may be on the same track when they don't meet there. The
// gap is as big as the tracks need.

package mermaid

import "slices"

// net is a set of links drawn as one line: one arrow, or all those that
// share a port.
type net struct {
	links []*link
	lo    int // the first and the last place it touches
	hi    int
	track int // -1 for a straight one
}

// netsOf groups links into nets. Because of the way attach shares ports, a
// net has one port on one side of the gap, whatever it has on the other.
func netsOf(links []*link) []*net {
	var out []*net
	of := map[*port]*net{}
	for _, l := range links {
		hub := l.a
		if len(l.b.links) > 1 {
			hub = l.b
		}
		n := of[hub]
		if n == nil {
			n = &net{}
			of[hub] = n
			out = append(out, n)
		}
		n.links = append(n.links, l)
	}
	return out
}

// route gives the nets of every gap their tracks, and the gap its size.
func (f *frame) route() {
	for i := range f.links {
		if i+1 >= len(f.ranks) {
			continue
		}
		var turning []*net
		for _, n := range f.nets[i] {
			n.lo, n.hi, n.track = endless, -1, -1
			for _, l := range n.links {
				n.lo = min(n.lo, l.a.at(), l.b.at())
				n.hi = max(n.hi, l.a.at(), l.b.at())
			}
			if n.lo != n.hi {
				turning = append(turning, n)
			}
		}
		f.gaps[i] = f.gapSize(i, assignTracks(turning))
	}
}

// assignTracks puts the nets on tracks and returns how many there are.
//
// Every two that would meet need an order. Where one leaves the rank above
// in the column another arrives in below, it has to turn first, or the two
// would lie on each other. Otherwise the order with fewer crossings is
// better. The orders make a graph, kept free of circles, and a net's track
// is the longest way to it.
func assignTracks(nets []*net) int {
	n := len(nets)
	first := make([][]bool, n) // first[a][b]: a turns before b
	for i := range first {
		first[i] = make([]bool, n)
	}
	var leads func(a, b int, seen []bool) bool
	leads = func(a, b int, seen []bool) bool {
		if a == b {
			return true
		}
		seen[a] = true
		for c, ok := range first[a] {
			if ok && !seen[c] && leads(c, b, seen) {
				return true
			}
		}
		return false
	}
	type choice struct {
		a, b   int // a first is better, or no worse
		better int
	}
	var choices []choice
	for a := range nets {
		for b := a + 1; b < n; b++ {
			if nets[a].lo > nets[b].hi+1 || nets[b].lo > nets[a].hi+1 {
				continue // they never meet
			}
			ab, ba := cost(nets[a], nets[b]), cost(nets[b], nets[a])
			if ab <= ba {
				choices = append(choices, choice{a, b, ba - ab})
			} else {
				choices = append(choices, choice{b, a, ab - ba})
			}
		}
	}
	slices.SortStableFunc(choices, func(x, y choice) int { return y.better - x.better })
	for _, c := range choices {
		if leads(c.b, c.a, make([]bool, n)) {
			c.a, c.b = c.b, c.a
		}
		first[c.a][c.b] = true
	}
	tracks := 0
	var depth func(b int) int
	depth = func(b int) int {
		if nets[b].track < 0 {
			t := 0
			for a := range nets {
				if first[a][b] {
					t = max(t, depth(a)+1)
				}
			}
			nets[b].track = t
			tracks = max(tracks, t+1)
		}
		return nets[b].track
	}
	for b := range nets {
		depth(b)
	}
	return tracks
}

// overlap is what it costs two nets to lie on each other: the picture.
const overlap = 1 << 16

// cost is how bad it is for net a to turn before net b does: a's ways down
// then cross b's track, and b's ways from above cross a's.
func cost(a, b *net) int {
	n := 0
	seen := map[*port]bool{}
	count := func(p *port, other *net, upper bool) {
		if seen[p] {
			return
		}
		seen[p] = true
		c := p.at()
		if c > other.lo && c < other.hi {
			n++
		}
		for _, l := range other.links {
			if upper && l.a.at() == c || !upper && l.b.at() == c {
				n += overlap
			}
		}
	}
	for _, l := range a.links {
		count(l.b, b, true)
	}
	for _, l := range b.links {
		count(l.a, a, false)
	}
	return n
}

// Between two tracks across the page there is a column to spare: vertical
// lines side by side are harder to tell apart than horizontal ones.
func (f *frame) trackAt(t int) int {
	if f.across {
		return 2 * t
	}
	return t
}

// gapSize is how big gap i is with the given number of tracks: enough to
// see a line before it turns, and an arrowhead after.
func (f *frame) gapSize(i, tracks int) int {
	straight, pre, post := 0, 0, 0
	for _, l := range f.links[i] {
		a, b := 0, 0 // what the two ends take
		if l.a.head != headNone {
			a = 1
		}
		if l.b.head != headNone {
			b = 1
		}
		up, low := l.up.box(), l.low.box()
		if f.across {
			if up {
				a++
			}
			if low {
				b++
			}
			line := a + b
			if up && low {
				line = max(line, 3)
			}
			straight = max(straight, line)
			if l.up.kind == itemLabel {
				a = 1
			}
			if l.low.kind == itemLabel {
				b = 1
			}
		} else {
			line := a + b
			switch {
			case up && low:
				line = max(2, a+b+1)
			case up && l.low.kind == itemLabel, low:
				line = max(1, line)
			}
			straight = max(straight, line)
		}
		pre, post = max(pre, a), max(post, b)
	}
	if tracks == 0 {
		return straight
	}
	return max(straight, pre+f.trackAt(tracks-1)+1+post)
}

// lead is how far into gap i its first track is.
func (f *frame) lead(i int) int {
	pre := 0
	for _, l := range f.links[i] {
		a := 0
		if l.a.head != headNone {
			a = 1
		}
		if f.across && !l.up.line() {
			a = max(a+1, 1)
			if l.up.kind == itemLabel {
				a = 1
			}
		}
		pre = max(pre, a)
	}
	return pre
}

// extend adds everything up: where each rank starts, and the frame's size.
func (f *frame) extend() {
	f.starts, f.sizes = make([]int, len(f.ranks)), make([]int, len(f.ranks))
	group := f.n.in != nil
	m, cross := 0, 0
	if group {
		m = 1 // the border, and across the page a blank
		if f.across {
			m = 2
		} else {
			m += f.titleRows()
		}
	}
	for i, r := range f.ranks {
		for _, it := range r {
			f.sizes[i] = max(f.sizes[i], it.main())
			cross = max(cross, it.pos+it.cross())
		}
		switch {
		case i == 0 && f.top:
			f.starts[0] = 0
			if m = 1 + f.gaps[0]; !f.across {
				m += f.titleRows()
			}
		default:
			f.starts[i] = m
			m += f.sizes[i]
			if i < len(f.ranks)-1 {
				m += f.gaps[i]
			}
		}
	}
	if group && !f.bottom {
		m++
		if f.across {
			m++
		}
	}
	if !f.across {
		f.w, f.h = max(cross+f.pad(), f.titleWidth(), f.least), m
		return
	}
	f.w, f.h = max(m, f.titleWidth()), cross
	if group {
		f.h += 2 + f.titleRows()
	}
	if f.bottom {
		f.starts[len(f.ranks)-1] = f.w - 1
	}
}
