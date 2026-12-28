// =============================================================================
// File: internal/mermaid/size.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// size.go decides how wide each text is wrapped, so that the whole fits the
// pane. Height is free, a preview scrolls; width is not.
//
// Every text starts out as wide as its author wrote it, and as long as
// something is too wide, the widest text IN THE WAY loses a column. Down the
// page that is the widest one in the rank that is too long; the other ranks
// keep their size. Across it every rank takes its share, so it is the widest
// one anywhere. Taking from the widest first is what makes boxes side by
// side come out alike.

package mermaid

import "slices"

// How wide a text may be before anything else is asked. Mermaid wraps
// nodes at about this length too.
const (
	nodeWrap  = 44
	labelWrap = 30
)

// measure works an item's size out from its text. A group's is its frame's.
func (it *item) measure() {
	across := it.in.across
	switch it.kind {
	case itemDummy, itemPort:
		it.w, it.h = 1, 1
	case itemGroup:
		it.w, it.h = it.sub.w, it.sub.h
		it.bw, it.bh = it.w, it.h
	case itemLabel:
		it.lines = it.text.wrap(it.cap)
		it.w, it.h = widest(it.lines), len(it.lines)
		if across {
			// In the line when it is one line, with a space on each side,
			// and else on top of it.
			it.w += 2
			if it.h > 1 {
				it.h++
			}
		}
	case itemNode:
		it.measureNode(across)
	}
}

// measureNode sizes a box and the loop beside or below it (paint.go).
func (it *item) measureNode(across bool) {
	it.lines = it.text.wrap(it.cap)
	ports := max(len(it.ups), len(it.downs))
	it.bw, it.bh = widest(it.lines)+4, max(len(it.lines), 1)+2
	switch it.n.shape {
	case shapeStart, shapeEnd:
		if it.bare() {
			it.bw, it.bh = 1, 1
		} else {
			it.bw = 5
		}
	case shapeBar:
		if it.bw, it.bh = max(7, 2*ports+1), 1; across {
			it.bw, it.bh = 1, max(3, ports+2)
		}
	}
	if !it.bare() {
		if across {
			it.bh = max(it.bh, ports+2)
		} else {
			it.bw = max(it.bw, 2*ports+1)
		}
	}
	it.w, it.h = it.bw, it.bh
	if !it.loop {
		return
	}
	it.loopLines = it.loopText.wrap(it.loopCap)
	lw, lh := widest(it.loopLines), max(len(it.loopLines), 2)
	if across {
		it.w, it.h = max(it.bw, 5), it.bh+lh
		if lw > 0 {
			it.w = max(it.bw, 5+lw)
		}
		return
	}
	it.bh = max(it.bh, lh+2)
	it.w, it.h = it.bw+2, it.bh
	if lw > 0 {
		it.w += 1 + lw
	}
}

// bare reports whether a node is a single character without a box: the dot a
// state diagram starts or ends with, unless arrows need more room than that
// to stay apart.
func (it *item) bare() bool {
	return (it.n.shape == shapeStart || it.n.shape == shapeEnd) && len(it.ups) <= 1 && len(it.downs) <= 1 && !it.loop
}

// span is how much of the cross axis an item's ports may be on.
func (it *item) span() int {
	switch {
	case it.kind == itemLabel || it.line():
		return it.cross()
	case it.in.across:
		return it.bh
	}
	return it.bw
}

// middle is where an item's port is when nothing speaks for another place.
func (it *item) middle() int {
	if it.kind == itemLabel && it.in.across {
		return it.h - 1 // the row its line is on
	}
	return (it.span() - 1) / 2
}

// cross and main are an item's sizes on the two axes.
func (it *item) cross() int {
	if it.in.across {
		return it.h
	}
	return it.w
}
func (it *item) main() int {
	if it.in.across {
		return it.w
	}
	return it.h
}

// apart is the room two neighbours in a rank need between them.
func (f *frame) apart(a, b *item) int {
	boxes := a.box() && b.box()
	switch {
	case f.across && a.line() && b.line():
		return 0
	case f.across, f.hard && !(a.kind == itemLabel && b.kind == itemLabel):
		return 1
	case boxes, !a.box() && !b.box():
		return 2
	}
	return 1
}

// shrink makes an item at least a column narrower, or reports that it can't
// be.
func (it *item) shrink() bool {
	switch it.kind {
	case itemGroup:
		w := it.w
		ok := it.sub.fit(w - 1)
		it.measure()
		return ok && it.w < w
	case itemNode, itemLabel:
		// Until the box really is narrower: the ports may be what holds it
		// apart, or the other one of its two texts.
		for w := it.w; it.w >= w; it.measure() {
			lw, bw := widest(it.loopLines), widest(it.lines)
			loop := it.loop && lw > it.loopText.floor(it.in.hard)
			body := bw > it.text.floor(it.in.hard) && len(it.text) > 0
			switch {
			case loop && (lw >= bw || !body):
				it.loopCap = lw - 1
			case body:
				it.cap = bw - 1
			default:
				return false
			}
		}
		return true
	}
	return false
}

// shrinkWidest shrinks the widest of some items that can be.
func shrinkWidest(items []*item) bool {
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b *item) int { return b.w - a.w })
	for _, it := range items {
		if it.shrink() {
			return true
		}
	}
	return false
}

// pad is what a group's border takes of the width.
func (f *frame) pad() int {
	if f.n.in == nil {
		return 0
	}
	return 4 // │ … │
}

// fit shrinks texts until the frame is at most limit columns wide, and
// reports whether it could.
func (f *frame) fit(limit int) bool {
	for _, it := range f.items {
		// The first time only; from then on frames only get narrower.
		if it.kind == itemGroup && (it.sub.w == 0 || it.sub.w > limit-f.pad()) && !it.sub.fit(limit-f.pad()) {
			return false
		}
	}
	f.setTitle(limit)
	for {
		for _, r := range f.ranks {
			for _, it := range r {
				it.measure()
			}
		}
		if f.shelf && !f.fillShelves(limit-f.pad()) {
			return false
		}
		if f.w = max(f.need()+f.pad(), f.titleWidth(), f.least); f.w <= limit {
			return true
		}
		if f.across {
			if !shrinkWidest(f.leaves(nil)) {
				return false
			}
			continue
		}
		wide := f.ranks[0]
		for _, r := range f.ranks {
			if f.rankWidth(r) > f.rankWidth(wide) {
				wide = r
			}
		}
		if !shrinkWidest(wide) {
			return false
		}
	}
}

// leaves are the items of a frame across the page that hold a text, or a
// layout of another kind.
func (f *frame) leaves(out []*item) []*item {
	for _, r := range f.ranks {
		for _, it := range r {
			switch {
			case it.kind == itemGroup && it.sub.across:
				out = it.sub.leaves(out)
			case !it.line():
				out = append(out, it)
			}
		}
	}
	return out
}

// need is how many columns the frame's inside takes as things are.
func (f *frame) need() int {
	if !f.across {
		w := 0
		for _, r := range f.ranks {
			w = max(w, f.rankWidth(r))
		}
		return w
	}
	w := 0
	for i, r := range f.ranks {
		if i < len(f.ranks)-1 {
			w += max(f.gaps[i], f.gapSize(i, 0))
		}
		if f.pinned(i) {
			w-- // on the border, so out of its padding
			continue
		}
		size := 0
		for _, it := range r {
			if it.kind == itemGroup && it.sub.across {
				it.sub.w = max(it.sub.need()+it.sub.pad(), it.sub.titleWidth(), it.sub.least)
				it.measure()
			}
			size = max(size, it.w)
		}
		w += size
	}
	return w
}

// rankWidth is how many columns a rank takes down the page.
func (f *frame) rankWidth(r []*item) int {
	w := 0
	for i, it := range r {
		if w += it.w; i > 0 {
			w += f.apart(r[i-1], it)
		}
	}
	return w
}

// fillShelves puts the items of a group without arrows into rows, as many in
// each as fit.
func (f *frame) fillShelves(room int) bool {
	f.ranks = nil
	w := 0
	for _, it := range f.items {
		for it.measure(); it.w > room; {
			if !it.shrink() {
				return false
			}
		}
		n := len(f.ranks)
		if n == 0 || w+2+it.w > room {
			f.ranks = append(f.ranks, nil)
			n, w = n+1, -2
		}
		w += 2 + it.w
		it.rank, it.order = n-1, len(f.ranks[n-1])
		f.ranks[n-1] = append(f.ranks[n-1], it)
	}
	f.links = make([][]*link, len(f.ranks))
	f.nets = make([][]*net, len(f.ranks))
	f.gaps = make([]int, len(f.ranks))
	return true
}

// setTitle wraps a group's title for a frame of at most limit columns. One
// line goes into the border and several go under it.
func (f *frame) setTitle(limit int) {
	f.title, f.inTop = nil, false
	if f.n.in != nil && len(f.n.text) > 0 {
		f.title = f.n.text.wrap(max(limit-6, 1))
		f.inTop = len(f.title) == 1
	}
}

// titleWidth is how wide the frame has to be for its title: "┌─ title ─┐".
func (f *frame) titleWidth() int {
	if len(f.title) == 0 {
		return 0
	}
	return widest(f.title) + 6
}

// titleRows is how many rows the title takes inside the frame.
func (f *frame) titleRows() int {
	if f.inTop {
		return 0
	}
	return len(f.title)
}

// captionWidth is how wide the frame has to be for its title to fit into the
// border beside the arrows that meet it there.
func (f *frame) captionWidth() int {
	if !f.inTop || f.as.in.across {
		return 0 // they meet it at the sides
	}
	side := func(ports []*port) int {
		var taken []int
		for _, p := range ports {
			if p.fixed || p.head == headNone { // an arrowhead stays outside
				taken = append(taken, p.off)
			}
		}
		slices.Sort(taken)
		free := 2
		for _, at := range taken {
			if at-free >= len(f.title[0])+2 {
				return 0
			}
			free = max(free, at+1)
		}
		return free + len(f.title[0]) + 3
	}
	w := side(f.as.ups)
	if f.low {
		w = min(w, side(f.as.downs))
	}
	return w
}

// settled reports whether every frame has room for its title. The ones that
// don't are given it, for the next try.
func (f *frame) settled() bool {
	ok := f.captionWidth() <= f.w
	if !ok {
		f.least = f.captionWidth()
	}
	for _, it := range f.items {
		if it.kind == itemGroup && !it.sub.settled() {
			ok = false
		}
	}
	return ok
}
