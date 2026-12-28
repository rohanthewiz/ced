// =============================================================================
// File: internal/mermaid/graph_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import "testing"

// chainOf returns a group in a group in g, and a node in the inner one.
func chainOf(g *graph) (outer, inner, leaf *node) {
	outer = g.add("outer", g.root)
	inner = g.add("inner", outer)
	return outer, inner, g.add("leaf", inner)
}

// TestNode_Inside finds the part of a group a node is in.
func TestNode_Inside(t *testing.T) {
	g := newGraph(dirDown)
	outer, inner, leaf := chainOf(g)
	other := g.add("other", g.root)
	if leaf.inside(g.root) != outer || leaf.inside(outer) != inner || leaf.inside(inner) != leaf {
		t.Error("leaf is in the wrong place")
	}
	if other.inside(outer) != nil || outer.inside(outer) != nil {
		t.Error("a node is in a group it isn't in")
	}
	if g.root.depth() != 0 || leaf.depth() != 3 {
		t.Errorf("depths %d and %d", g.root.depth(), leaf.depth())
	}
}

// TestGraph_Move takes a node from one group to another.
func TestGraph_Move(t *testing.T) {
	g := newGraph(dirDown)
	outer, inner, leaf := chainOf(g)
	g.move(leaf, outer)
	if leaf.in != outer || len(inner.kids) != 0 || len(outer.kids) != 2 || outer.kids[1] != leaf {
		t.Errorf("inner has %d, outer %d", len(inner.kids), len(outer.kids))
	}
}

// TestGraph_Connect drops an arrow that repeats another, but not one that
// says something else.
func TestGraph_Connect(t *testing.T) {
	g := newGraph(dirDown)
	a, b := g.add("a", g.root), g.add("b", g.root)
	yes := newLabel(0, []rune("yes"), 0, 3)
	for _, e := range []*edge{
		{from: a, to: b, head: headArrow}, {from: a, to: b, head: headArrow},
		{from: b, to: a, head: headArrow}, {from: a, to: b, head: headArrow, st: dotted},
		{from: a, to: b, head: headArrow, text: yes},
	} {
		g.connect(e)
	}
	if len(g.edges) != 4 {
		t.Errorf("%d edges, want 4", len(g.edges))
	}
}

// TestGraph_Check refuses what has no layout.
func TestGraph_Check(t *testing.T) {
	if newGraph(dirDown).check() == nil {
		t.Error("an empty graph passes")
	}
	g := newGraph(dirDown)
	outer, _, leaf := chainOf(g)
	if err := g.check(); err != nil {
		t.Error(err)
	}
	g.connect(&edge{from: outer, to: leaf})
	if g.check() == nil {
		t.Error("an arrow from a group into itself passes")
	}
	deep := newGraph(dirDown)
	for i, in := 0, deep.root; i <= maxDepth; i++ {
		in = deep.add(string(rune('a'+i)), in)
	}
	if deep.check() == nil {
		t.Error("any depth passes")
	}
}
