// =============================================================================
// File: internal/mermaid/order_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"strings"
	"testing"
)

// ordered builds and orders a flowchart's root frame.
func ordered(t *testing.T, src string) *frame {
	t.Helper()
	g := mustParse(t, src).graph
	b := &builder{g: g, room: 200, edges: map[*node][]*edge{g.root: g.edges}, flows: map[*edge]flow{}}
	f := b.frame(g.root, nil, false, false)
	f.sort()
	return f
}

// TestSort_Uncrosses: arrows written crosswise are drawn side by side.
func TestSort_Uncrosses(t *testing.T) {
	f := ordered(t, "flowchart TD\nA & B & C\nx\ny\nz\nA --> z\nB --> y\nC --> x\nz --> 1\ny --> 2\nx --> 3")
	if n := f.crossings(); n != 0 {
		t.Errorf("%d crossings are left", n)
	}
	if k := ordered(t, "flowchart TD\nA & B & C --> x & y & z").crossings(); k == 0 {
		t.Error("nothing crosses in a graph that can't be drawn without")
	}
}

// TestSort_KeepsTheAuthorsOrder where it makes no difference.
func TestSort_KeepsTheAuthorsOrder(t *testing.T) {
	f := ordered(t, "flowchart TD\nQ -->|yes| A\nQ -->|no| B\nQ -->|perhaps| C")
	var got []string
	for _, it := range f.ranks[len(f.ranks)-1] {
		got = append(got, it.n.id)
	}
	if strings.Join(got, "") != "ABC" {
		t.Errorf("came out as %v", got)
	}
}

// TestSort_PortsFollowTheOutside: arrows into a group come through its border
// in the order of where they are from.
func TestSort_PortsFollowTheOutside(t *testing.T) {
	src := "flowchart TD\nsubgraph g\nx\ny\nend\nA & B\nB --> x\nA --> y"
	d := mustParse(t, src)
	pic := drawn(t, src, 80)
	if c := d.graph.try(80, false, false); c == nil || !checkPicture(t, src, d, c.cells(), false) {
		t.Error("read back wrong")
	}
	// Two arrows, a frame and no bridge but the two through its border.
	if n := strings.Count(pic, "─│─"); n > 2 {
		t.Errorf("they cross:\n%s", pic)
	}
}

// TestCompare is the order the sorts use.
func TestCompare(t *testing.T) {
	if compare(1, 2) != -1 || compare(2, 1) != 1 || compare(1, 1) != 0 {
		t.Error("numbers are out of order")
	}
}
