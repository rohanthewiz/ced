// =============================================================================
// File: internal/mermaid/route_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"strings"
	"testing"
)

// turning is a net of one arrow from column a to column b.
func turningNet(a, b int) *net {
	l := &link{a: &port{it: &item{pos: a}}, b: &port{it: &item{pos: b}}}
	l.a.links, l.b.links = []*link{l}, []*link{l}
	return &net{links: []*link{l}, lo: min(a, b), hi: max(a, b), track: -1}
}

// TestAssignTracks shares a track between nets that don't meet, and orders
// the ones that do so that none lies on another.
func TestAssignTracks(t *testing.T) {
	apart := []*net{turningNet(0, 5), turningNet(8, 12)}
	if n := assignTracks(apart); n != 1 {
		t.Errorf("%d tracks for two that never meet", n)
	}
	// The first arrives at 5, where the second leaves from: the second has
	// to have turned away by then.
	if below := []*net{turningNet(0, 5), turningNet(5, 9)}; assignTracks(below) != 2 || below[1].track != 0 || below[0].track != 1 {
		t.Errorf("tracks %d and %d", below[0].track, below[1].track)
	}
	nested := []*net{turningNet(0, 9), turningNet(3, 6)}
	if n := assignTracks(nested); n != 2 {
		t.Errorf("%d tracks for one inside the other", n)
	}
	if assignTracks(nil) != 0 {
		t.Error("tracks for nothing")
	}
}

// TestNetsOf groups the arrows that share an end.
func TestNetsOf(t *testing.T) {
	a, b, c, d := &port{}, &port{}, &port{}, &port{}
	fork1, fork2, single := &link{a: a, b: b}, &link{a: a, b: c}, &link{a: &port{}, b: d}
	a.links = []*link{fork1, fork2}
	single.a.links, d.links, b.links, c.links = []*link{single}, []*link{single}, []*link{fork1}, []*link{fork2}
	if nets := netsOf([]*link{fork1, single, fork2}); len(nets) != 2 || len(nets[0].links) != 2 {
		t.Errorf("%d nets", len(nets))
	}
}

// TestRoute_SharedOnlyWhereItReads: of A→C, A→D and B→C, the arrows of A
// split, and B's comes in by itself: joined to them it would lead to D too.
func TestRoute_SharedOnlyWhereItReads(t *testing.T) {
	src := "flowchart TD\nA --> C\nB --> C\nA --> D"
	if pic := drawn(t, src, 60); strings.Count(pic, "▼") != 3 {
		t.Errorf("want three arrowheads:\n%s", pic)
	}
	if pic := drawn(t, "flowchart TD\nA & B & C --> D", 60); strings.Count(pic, "▼") != 1 {
		t.Errorf("want one arrowhead where nothing splits:\n%s", pic)
	}
}
