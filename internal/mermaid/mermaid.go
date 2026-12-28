// =============================================================================
// File: internal/mermaid/mermaid.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package mermaid draws mermaid diagrams as text: box-drawing characters on
// a grid of cells, for the markdown preview (internal/editor).
//
//	flowchart TD                         ┌─────────┐
//	  A["request"] --> B{"login?"}       │ request │
//	  B -->|"yes"| C["page"]             └────┬────┘
//	  B -->|"no"| D["401"]                    │
//	                                          ▼
//	                                      ◇────────◇
//	                                      │ login? │
//	                                      ◇───┬────◇
//	                                     ┌────┴────┐
//	                                    yes        no
//	                                     ▼         ▼
//	                                  ┌──────┐  ┌─────┐
//	                                  │ page │  │ 401 │
//	                                  └──────┘  └─────┘
//
// Nothing in Go draws mermaid without a browser or CGO, so this is a layout
// engine of ced's own. It covers what documentation uses: flowcharts with
// subgraphs, state diagrams (the same graphs, in other words) and sequence
// diagrams.
//
//	source ──Parse──▶ Diagram ──Draw(width)──▶ rows of Cells
//	                    │
//	                    └ Labels: every text in it, with where it was written
//
// Decisions:
//
//   - ALL OR NOTHING. A statement Parse doesn't know refuses the diagram, and
//     a layout in which two lines would run into each other is thrown away
//     (canvas.go). The caller then shows the source. A diagram missing an
//     arrow, or with one too many, is worse than no diagram: the reader has
//     no way to tell.
//
//   - LABELS DON'T DEPEND ON THE WIDTH. They are read off the source, in
//     source order, whether or not Draw finds room. The preview's find
//     numbers its hits by them.
//
//   - NO COLOURS. A Cell says what it is (Kind), and the caller has a theme.
package mermaid

import (
	"errors"
	"slices"
	"sort"
	"strings"
)

// Kind is what a cell is part of, for the caller to colour.
type Kind uint8

// The kinds.
const (
	Blank  Kind = iota
	Border      // a node's or a participant's box
	Text        // what is written in it
	Line        // an edge, a message, a lifeline
	Head        // an arrowhead
	Note        // what is written on a line, or in a note
	Frame       // a subgraph's or a loop's border
	Title       // what is written on that
)

// Cell is one screen cell of a drawn diagram. The one after a character that
// takes two cells holds cells.Filler. Label is 1 + the index in Labels of the
// text it belongs to, 0 for none, and Off the rune of that text it is.
type Cell struct {
	R     rune
	Kind  Kind
	Label int
	Off   int
}

// Label is one text of a diagram. Runes is the text as read, with '\n'
// where the author broke the line, Line the source line it is on (an index
// into what Parse was given) and Cols the column each rune was written at.
type Label struct {
	Runes []rune
	Line  int
	Cols  []int

	n int // 1 + its index in Labels, once the diagram is read
}

// Diagram is a parsed diagram: a graph or a sequence.
type Diagram struct {
	labels []*Label
	graph  *graph
	seq    *sequence
}

// errUnknown is Parse's answer to a kind of diagram it doesn't draw.
var errUnknown = errors.New("not a kind of diagram ced draws")

// Bounds on what is worth drawing in a terminal, and on what an absurd
// file can cost.
const (
	maxLines = 600
	maxNodes = 150
	maxEdges = 300
	maxDepth = 6 // subgraphs in subgraphs, loops in loops
)

// Parse reads a diagram: the lines of a ```mermaid block, without its
// fences.
func Parse(lines []string) (*Diagram, error) {
	if len(lines) > maxLines {
		return nil, errors.New("too long")
	}
	first := 0
	for first < len(lines) && ignorable(lines[first]) {
		first++
	}
	if first == len(lines) {
		return nil, errUnknown
	}
	word, _, _ := strings.Cut(strings.TrimRight(strings.TrimSpace(lines[first]), ";"), " ")
	d := &Diagram{}
	var err error
	switch word {
	case "flowchart", "graph":
		d.graph, err = parseFlow(lines, first)
	case "stateDiagram", "stateDiagram-v2":
		d.graph, err = parseState(lines, first)
	case "sequenceDiagram":
		d.seq, err = parseSequence(lines, first)
	default:
		return nil, errUnknown
	}
	if err != nil {
		return nil, err
	}
	if d.graph != nil {
		d.labels = d.graph.labels()
	} else {
		d.labels = d.seq.labels()
	}
	// Source order, which the graph's own order need not be: a node may be
	// named in an edge before the line that says what is written in it.
	sort.SliceStable(d.labels, func(i, j int) bool {
		a, b := d.labels[i], d.labels[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.col() < b.col()
	})
	// One text on several arrows, "A -->|yes| B & C", is one text.
	d.labels = slices.Compact(d.labels)
	for i, l := range d.labels {
		l.n = i + 1
	}
	return d, nil
}

// ignorable reports whether a line says nothing: blank, or a comment. A
// %%{init: …}%% directive is one too, setting a web page's colours.
func ignorable(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || strings.HasPrefix(s, "%%")
}

// Labels returns the diagram's texts in the order they were written.
func (d *Diagram) Labels() []*Label { return d.labels }

// Draw lays the diagram out in at most width columns. It reports false when
// that can't be done, and the diagram is best shown as its source.
func (d *Diagram) Draw(width int) ([][]Cell, bool) {
	if d.graph != nil {
		return d.graph.draw(width)
	}
	return d.seq.draw(width)
}
