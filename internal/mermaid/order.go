// =============================================================================
// File: internal/mermaid/order.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// order.go puts the items of each rank in an order in which few arrows
// cross. Finding the best one is not feasible, and the usual way is good
// enough: go up and down the ranks a few times, each time sorting one by
// where its neighbours in the rank before are, then try swapping pairs.
//
// The sorts are stable and start from the order of the source, so what
// makes no difference stays as the author wrote it: "yes" before "no".

package mermaid

import "slices"

const (
	maxSweeps = 16
	maxSwaps  = 8
)

// sort orders the frame, and the frames inside it. Outside first: the order
// in which arrows come to a group is the order of the ports on its border.
func (f *frame) sort() {
	if !f.shelf {
		f.renumber()
		best, order := f.crossings(), f.snapshot()
		for s := 0; s < maxSweeps && best > 0; s++ {
			f.sweep(s%2 == 0)
			f.swap()
			if c := f.crossings(); c < best {
				best, order = c, f.snapshot()
			}
		}
		f.ranks = order
		f.renumber()
	}
	for _, it := range f.items {
		if it.kind != itemGroup {
			continue
		}
		if it.sub.top {
			sortPorts(it.sub.ranks[0], it.ups)
		}
		if it.sub.bottom {
			sortPorts(it.sub.ranks[len(it.sub.ranks)-1], it.downs)
		}
		it.sub.sort()
	}
}

// sortPorts orders the items on a border by where, outside, the arrows
// through them come from or go to.
func sortPorts(rank []*item, ports []*port) {
	at := map[*item]float64{}
	for _, p := range ports {
		if p.inner == nil {
			continue
		}
		for _, l := range p.links {
			o := l.up
			if o == p.it {
				o = l.low
			}
			at[p.inner] += float64(o.order) / float64(len(p.links))
		}
	}
	slices.SortStableFunc(rank, func(a, b *item) int { return compare(at[a], at[b]) })
}

// compare orders two numbers.
func compare(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// renumber writes the order of the ranks into their items.
func (f *frame) renumber() {
	for _, r := range f.ranks {
		for i, it := range r {
			it.order = i
		}
	}
}

// snapshot copies the ranks.
func (f *frame) snapshot() [][]*item {
	out := make([][]*item, len(f.ranks))
	for i, r := range f.ranks {
		out[i] = slices.Clone(r)
	}
	return out
}

// pinned reports whether rank i's order is not the frame's to choose.
func (f *frame) pinned(i int) bool {
	return i == 0 && f.top || i == len(f.ranks)-1 && f.bottom
}

// sweep sorts every rank by the one above it, or going up, below it.
func (f *frame) sweep(downward bool) {
	for k := range f.ranks {
		i := k
		if !downward {
			i = len(f.ranks) - 1 - k
		}
		if f.pinned(i) {
			continue
		}
		// An item without neighbours that way keeps its place, and the
		// others are sorted around it.
		at := map[*item]float64{}
		var free []int
		for j, it := range f.ranks[i] {
			ports := it.ups
			if !downward {
				ports = it.downs
			}
			sum, n := 0, 0
			for _, p := range ports {
				for _, l := range p.links {
					o := l.up
					if !downward {
						o = l.low
					}
					sum, n = sum+o.order, n+1
				}
			}
			if n > 0 {
				at[it] = float64(sum) / float64(n)
				free = append(free, j)
			}
		}
		moved := make([]*item, len(free))
		for j, at := range free {
			moved[j] = f.ranks[i][at]
		}
		slices.SortStableFunc(moved, func(a, b *item) int { return compare(at[a], at[b]) })
		for j, at := range free {
			f.ranks[i][at] = moved[j]
			moved[j].order = at
		}
	}
}

// swap exchanges neighbours wherever that takes a crossing away.
func (f *frame) swap() {
	for range maxSwaps {
		better := false
		for i, r := range f.ranks {
			if f.pinned(i) {
				continue
			}
			for j := 0; j+1 < len(r); j++ {
				a, b := r[j], r[j+1]
				if crossed(a, b) > crossed(b, a) {
					r[j], r[j+1] = b, a
					a.order, b.order = b.order, a.order
					better = true
				}
			}
		}
		if !better {
			return
		}
	}
}

// crossed counts the crossings between the arrows of two items of a rank if
// a is before b.
func crossed(a, b *item) int {
	n := 0
	count := func(pa, pb []*port, end func(*link) int) {
		for _, p := range pa {
			for _, l := range p.links {
				for _, q := range pb {
					for _, m := range q.links {
						if end(l) > end(m) {
							n++
						}
					}
				}
			}
		}
	}
	count(a.ups, b.ups, func(l *link) int { return l.up.order })
	count(a.downs, b.downs, func(l *link) int { return l.low.order })
	return n
}

// crossings counts all of them.
func (f *frame) crossings() int {
	n := 0
	for _, ls := range f.links {
		for i, l := range ls {
			for _, m := range ls[i+1:] {
				if (l.up.order-m.up.order)*(l.low.order-m.low.order) < 0 {
					n++
				}
			}
		}
	}
	return n
}
