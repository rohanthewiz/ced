// =============================================================================
// File: internal/mermaid/seqdraw_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"strings"
	"testing"
)

// TestSequence_Drawing has one of nearly everything: numbers, a message to
// oneself, a note, a block of two parts, and a stretch of activity.
func TestSequence_Drawing(t *testing.T) {
	checkDrawing(t, `sequenceDiagram
  autonumber
  participant B as browser
  participant S as server
  B->>+S: GET /
  S->>S: look it up
  Note over B,S: a note
  alt found
    S-->>-B: 200
  else not
    S--xB: 404
  end`, 60, `
  ┌─────────┐ ┌────────┐
  │ browser │ │ server │
  └────┬────┘ └───┬────┘
       │ 1. GET / │
       ├─────────►┃
       │          ├─┐ 2. look it up
       │          ┃◄┘
     ┌┄┄┄┄┄┄┄┄┄┄┄┄┄┄┐
     ┆    a note    ┆
     └┄┄┄┄┄┄┄┄┄┄┄┄┄┄┘
┌─ alt found ───────────────────────┐
│      │  3. 200  ┃                 │
│      │◄┄┄┄┄┄┄┄┄┄┤                 │
├┄ else not ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┤
│      │  4. 404  │                 │
│      │×┄┄┄┄┄┄┄┄┄┤                 │
└───────────────────────────────────┘
       │          │
`)
}

// TestSequence_Sides: notes beside the first and the last line, and an arrow
// with a head on both ends.
func TestSequence_Sides(t *testing.T) {
	checkDrawing(t, `sequenceDiagram
  A->B: open
  Note left of A: left
  Note right of B: right
  B-)A: async
  rect rgb(0, 0, 0)
    A<<->>B: both
  end`, 60, `
          ┌───┐   ┌───┐
          │ A │   │ B │
          └─┬─┘   └─┬─┘
            │ open  │
            ├───────┤
   ┌┄┄┄┄┄┄┐ │       │
   ┆ left ┆ │       │
   └┄┄┄┄┄┄┘ │       │
            │       │ ┌┄┄┄┄┄┄┄┐
            │       │ ┆ right ┆
            │       │ └┄┄┄┄┄┄┄┘
            │ async │
            │◄──────┤
┌───────────────────────────────┐
│           │ both  │           │
│           │◄─────►│           │
└───────────────────────────────┘
            │       │
`)
}

// TestSequence_LongTextsRunOver: with too many columns for the pane a text
// goes over the ones beside it rather than being cut into threes, and it is
// whole at any width that is drawn.
func TestSequence_LongTextsRunOver(t *testing.T) {
	src := `sequenceDiagram
  participant A as one
  participant B as two
  participant C as three
  participant D as four
  A->>B: a sentence that is much longer than there is room for
  C->>D: another long one that has to start at its arrow
  D->>D: and one more that stands on the other side`
	d := mustParse(t, src)
	for w := 20; w < 200; w++ {
		if rows, ok := d.Draw(w); ok {
			checkCells(t, d, rows, w)
		} else if w > 40 {
			t.Errorf("not drawn in %d", w)
		}
	}
	if pic := drawn(t, src, 48); !strings.Contains(pic, "│ a sentence that is much longer than") {
		t.Errorf("cut short:\n%s", pic)
	}
}

// TestSequence_NamesComeBack at the lower end of a long diagram, where the
// ones at the top have scrolled away.
func TestSequence_NamesComeBack(t *testing.T) {
	short := "sequenceDiagram\nA->>B: x"
	long := short + strings.Repeat("\nB->>A: y", footFrom)
	if a, b := strings.Count(drawn(t, short, 60), "│ A │"), strings.Count(drawn(t, long, 60), "│ A │"); a != 1 || b != 2 {
		t.Errorf("named %d and %d times", a, b)
	}
}

// TestSequence_ActivityEnds: a line is heavy from the message that activates
// it to the one that ends it, however often it is activated in between.
func TestSequence_ActivityEnds(t *testing.T) {
	pic := drawn(t, "sequenceDiagram\nA->>+B: a\nA->>+B: b\nB-->>-A: c\nB-->>-A: d\nA->>B: e", 60)
	rows := strings.Split(pic, "\n")
	last := 0
	for i, r := range rows {
		if strings.Contains(r, "┃") {
			last = i
		}
	}
	if !strings.Contains(rows[last], " d ") {
		t.Errorf("active up to %q:\n%s", rows[last], pic)
	}
}
