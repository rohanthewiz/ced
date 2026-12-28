// =============================================================================
// File: internal/mermaid/size_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"strings"
	"testing"
)

// widthOf is how wide a picture is.
func widthOf(pic string) int {
	w := 0
	for _, l := range strings.Split(pic, "\n") {
		w = max(w, len([]rune(l)))
	}
	return w
}

// TestFit_WrapsToTheWidth: the same diagram gets narrower with the pane, by
// wrapping its texts, until they would have to be cut to bits.
func TestFit_WrapsToTheWidth(t *testing.T) {
	src := "flowchart TD\nA[\"some words that can be wrapped\"] --> C\nB[\"and a few more of them here\"] --> C"
	d := mustParse(t, src)
	for _, w := range []int{80, 50, 40, 30, 24} {
		rows, ok := d.Draw(w)
		if !ok {
			t.Fatalf("not drawn in %d", w)
		}
		checkCells(t, d, rows, w)
	}
	if _, ok := d.Draw(6); ok {
		t.Error("drawn in 6 columns")
	}
	if pic := drawn(t, src, 80); !strings.Contains(pic, "│ some words that can be wrapped │") {
		t.Errorf("wrapped with room to spare:\n%s", pic)
	}
}

// TestFit_TurnsAWideChain: a chain across the page that doesn't fit goes down
// it instead of having its words cut.
func TestFit_TurnsAWideChain(t *testing.T) {
	src := "flowchart LR\nalpha --> beta --> gamma --> delta"
	if n := strings.Count(drawn(t, src, 60), "\n"); n != 3 {
		t.Errorf("%d rows with room to go across", n)
	}
	if pic := drawn(t, src, 30); !strings.Contains(pic, "▼") || !strings.Contains(pic, "│ gamma │") {
		t.Errorf("not turned:\n%s", pic)
	}
}

// TestFit_Shelves: the nodes of a group without arrows fill rows.
func TestFit_Shelves(t *testing.T) {
	checkDrawing(t, "flowchart TD\nsubgraph g [parts]\none\ntwo\nthree\nend", 24, `
┌─ parts ──────────┐
│ ┌─────┐  ┌─────┐ │
│ │ one │  │ two │ │
│ └─────┘  └─────┘ │
│ ┌───────┐        │
│ │ three │        │
│ └───────┘        │
└──────────────────┘
`)
}

// TestCaption_BesideTheArrow: a group is made wider for its title to go
// beside the arrow that comes in, and it goes to the bottom, or under the
// border, when there is no room for that.
func TestCaption_BesideTheArrow(t *testing.T) {
	src := "flowchart TD\nU[user] --> A\nsubgraph g [the server]\nA[api]\nend"
	if pic := drawn(t, src, 60); !strings.Contains(pic, "│ the server ") {
		t.Errorf("no title at the top:\n%s", pic)
	}
	if pic := drawn(t, src, 16); !strings.Contains(pic, "└─ the server ") {
		t.Errorf("no title at the bottom:\n%s", pic)
	}
	long := "flowchart TD\nsubgraph g [a title of more words than fit]\nA[api]\nend"
	if pic := drawn(t, long, 24); !strings.Contains(pic, "│ a title of more") || widthOf(pic) > 24 {
		t.Errorf("a long title:\n%s", pic)
	}
}

// TestShrink_StopsAtTheWords: an item gives columns up to a point.
func TestShrink_StopsAtTheWords(t *testing.T) {
	rs := []rune("three words here")
	f := &frame{n: &node{}}
	it := &item{kind: itemNode, n: &node{}, in: f, text: text{newLabel(0, rs, 0, len(rs))}, cap: nodeWrap}
	it.measure()
	last := it.w
	for it.shrink() {
		if it.w >= last {
			t.Fatalf("shrunk from %d to %d", last, it.w)
		}
		last = it.w
	}
	if last != len("three")+4 {
		t.Errorf("ends at %d columns", last)
	}
	f.hard = true
	if it.text = append(it.text, newLabel(0, []rune("incomprehensible"), 0, 16)); !it.shrink() && it.w > 12 {
		t.Errorf("a long word keeps it at %d", it.w)
	}
}
