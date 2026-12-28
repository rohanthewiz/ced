// =============================================================================
// File: internal/mermaid/graph.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// graph.go is what a flowchart and a state diagram have in common: nodes,
// some of them holding other nodes, and edges between any two. The parsers
// (flowparse.go, stateparse.go) build it and the layout (layout.go) only
// reads it, so drawing one twice, at two widths, needs no copying.

package mermaid

import (
	"errors"
	"fmt"
	"strings"
)

// shape is how a node is drawn.
type shape uint8

const (
	shapeBox   shape = iota
	shapeRound       // (…), ([…]), ((…)), and the like: what isn't a step
	shapeAsk         // {…}, a decision
	shapeNote        // a state diagram's note
	shapeStart       // [*] as a source
	shapeEnd         // [*] as a target
	shapeBar         // a fork or a join
)

// node is a node or, when kids is not empty, a group: a subgraph, a
// composite state.
type node struct {
	id    string
	text  text // what is in the box, or the group's title
	shape shape
	in    *node // the group it is in; the root's is nil
	kids  []*node
	dir   direction // a group's own, dirNone for its parent's
	group bool      // written as one
}

// depth is how many groups are around n.
func (n *node) depth() int {
	d := 0
	for p := n.in; p != nil; p = p.in {
		d++
	}
	return d
}

// inside returns the child of group g that n is in, which may be n itself,
// or nil when n is not in g.
func (n *node) inside(g *node) *node {
	for ; n != nil; n = n.in {
		if n.in == g {
			return n
		}
	}
	return nil
}

// headKind is what an end of an edge is drawn with.
type headKind uint8

const (
	headNone headKind = iota
	headArrow
	headCross
	headCircle
)

// edge is an arrow. tail is the head at its from end, if it has one there.
type edge struct {
	from, to   *node
	text       *Label
	tail, head headKind
	st         stroke
}

// direction is which way a graph runs. The two backward ones are drawn as
// their forward twins with the arrows pointing the other way.
type direction uint8

const (
	dirNone direction = iota
	dirDown
	dirRight
	dirUp
	dirLeft
)

// directions are the words for them.
var directions = map[string]direction{
	"TB": dirDown, "TD": dirDown, "BT": dirUp, "LR": dirRight, "RL": dirLeft,
}

// across reports whether the direction is a horizontal one, and back
// whether it runs up or to the left.
func (d direction) across() bool { return d == dirRight || d == dirLeft }
func (d direction) back() bool   { return d == dirUp || d == dirLeft }

// graph is a parsed flowchart or state diagram.
type graph struct {
	root  *node // the group everything is in; its dir is never dirNone
	nodes map[string]*node
	edges []*edge
	count int // nodes made so far
}

// newGraph returns an empty graph running in direction dir.
func newGraph(dir direction) *graph {
	return &graph{root: &node{dir: dir, group: true}, nodes: map[string]*node{}}
}

var (
	errTooBig = errors.New("too big to draw")
	errSyntax = errors.New("a statement ced doesn't know")
)

// unknown is errSyntax with the statement in it, for whoever wrote it.
func unknown(line string) error {
	return fmt.Errorf("%w: %s", errSyntax, strings.TrimSpace(line))
}

// add makes a node in group g.
func (g *graph) add(id string, in *node) *node {
	n := &node{id: id, in: in}
	in.kids = append(in.kids, n)
	g.nodes[id] = n
	g.count++
	return n
}

// move puts a node into another group.
func (g *graph) move(n, in *node) {
	kids := n.in.kids
	for i, k := range kids {
		if k == n {
			n.in.kids = append(kids[:i:i], kids[i+1:]...)
			break
		}
	}
	n.in = in
	in.kids = append(in.kids, n)
}

// connect adds an edge, unless the same one is there already: a second line
// beside the first would say nothing.
func (g *graph) connect(e *edge) {
	if e.text == nil {
		for _, o := range g.edges {
			if o.from == e.from && o.to == e.to && o.text == nil && o.st == e.st && o.head == e.head && o.tail == e.tail {
				return
			}
		}
	}
	g.edges = append(g.edges, e)
}

// check refuses what the layout can't take: a graph too big, and an edge
// between a group and something in it, which has no outside to go around.
func (g *graph) check() error {
	if g.count == 0 {
		return errSyntax
	}
	if g.count > maxNodes || len(g.edges) > maxEdges {
		return errTooBig
	}
	for _, n := range g.nodes {
		if n.depth() > maxDepth {
			return errTooBig
		}
	}
	for _, e := range g.edges {
		if e.to.inside(e.from) != nil || e.from.inside(e.to) != nil || e.from == e.to && len(e.from.kids) > 0 {
			return errSyntax
		}
	}
	return nil
}

// labels collects the texts that are drawn.
func (g *graph) labels() []*Label {
	var out []*Label
	var walk func(n *node)
	walk = func(n *node) {
		out = append(out, n.text...)
		for _, k := range n.kids {
			walk(k)
		}
	}
	walk(g.root)
	for _, e := range g.edges {
		if e.text != nil {
			out = append(out, e.text)
		}
	}
	return out
}
