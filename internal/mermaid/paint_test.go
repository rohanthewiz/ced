// =============================================================================
// File: internal/mermaid/paint_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import "testing"

// TestPaint_Shapes: a step, a round one, a decision and a store, and the
// three strokes.
func TestPaint_Shapes(t *testing.T) {
	checkDrawing(t, "flowchart LR\nA[\"box\"] --> B(\"round\") -.-> C{\"ask?\"} ==> D[(\"store\")]", 60, `
┌─────┐   ╭───────╮   ◇──────◇   ╭───────╮
│ box ├──►│ round ├┄┄►│ ask? ├━━►│ store │
└─────┘   ╰───────╯   ◇──────◇   ╰───────╯
`)
}

// TestPaint_Heads draws every end an arrow can have.
func TestPaint_Heads(t *testing.T) {
	checkDrawing(t, "flowchart TD\nA --x B\nC o--o D\nE <--> F\nG --- H", 60, `
┌───┐  ┌───┐  ┌───┐  ┌───┐
│ A │  │ C │  │ E │  │ G │
└─┬─┘  └───┘  └───┘  └─┬─┘
  │      ○      ▲      │
  │      │      │      │
  ×      ○      ▼      │
┌───┐  ┌───┐  ┌───┐  ┌─┴─┐
│ B │  │ D │  │ F │  │ H │
└───┘  └───┘  └───┘  └───┘
`)
}

// TestPaint_Backward: a graph that runs up has its source at the bottom.
func TestPaint_Backward(t *testing.T) {
	checkDrawing(t, "flowchart BT\nA --> B", 60, `
┌───┐
│ B │
└───┘
  ▲
  │
┌─┴─┐
│ A │
└───┘
`)
}

// TestPaint_Loops: an arrow from a box to itself, beside it or below it.
func TestPaint_Loops(t *testing.T) {
	checkDrawing(t, "flowchart TD\nA[poll] -->|again| A\nA --> B", 60, `
┌──────┐
│ poll ├─┐ again
│      │◄┘
└──┬───┘
   │
   ▼
 ┌───┐
 │ B │
 └───┘
`)
	checkDrawing(t, "flowchart LR\nA[poll] -->|again| A --> B", 60, `
┌──────┐     ┌───┐
│ poll ├────►│ B │
└┬─────┘     └───┘
 │ ▲ again
 └─┘
`)
}

// TestPaint_Group: an arrow goes through a frame to what is inside it, with
// the title beside it.
func TestPaint_Group(t *testing.T) {
	checkDrawing(t, "flowchart TD\nU[user] --> A\nsubgraph g [the server]\nA[api] --> S[store]\nend", 60, `
   ┌──────┐
   │ user │
   └──┬───┘
      │
      │
┌─────│ the server ┐
│     ▼            │
│  ┌─────┐         │
│  │ api │         │
│  └──┬──┘         │
│     │            │
│     ▼            │
│ ┌───────┐        │
│ │ store │        │
│ └───────┘        │
└──────────────────┘
`)
}

// TestPaint_Crossing: two arrows that cross do it on a bridge.
func TestPaint_Crossing(t *testing.T) {
	checkDrawing(t, "flowchart TD\nA & B --> D & E", 60, `
┌───┐  ┌───┐
│ A │  │ B │
└─┬─┘  └─┬─┘
 ┌┴─────┐│
 │ ┌────│┴┐
 ▼ ▼    ▼ ▼
┌───┐  ┌───┐
│ D │  │ E │
└───┘  └───┘
`)
}

// TestPaint_States: the dots a state diagram starts and ends with, and a
// note on its dotted line.
func TestPaint_States(t *testing.T) {
	checkDrawing(t, `stateDiagram-v2
  [*] --> Idle
  Idle --> Busy : work
  Busy --> Idle : done
  Busy --> [*]
  note right of Idle
    nothing runs
  end note`, 60, `
       ●
       │
       ▼
    ╭──────╮
    │ Idle │
    ╰─┬────╯
      │ ▲
 ┌────┴┄│┄┄┄┄┄┄┄┄┐
 │     ┌┘        ┆
work  done       ┆
 │   ┌─┘         ┆
 ▼   │           ┆
╭────┴─╮  ┌┄┄┄┄┄┄┴┄┄┄┄┄┄┄┐
│ Busy │  ┆ nothing runs ┆
╰──┬───╯  └┄┄┄┄┄┄┄┄┄┄┄┄┄┄┘
   │
   ▼
   ◉
`)
}

// TestHeadRune: every head in every direction is a character of its own.
func TestHeadRune(t *testing.T) {
	seen := map[rune]bool{}
	for _, a := range []arms{up, down, left, right} {
		seen[headRune(headArrow, a)] = true
	}
	if seen[headRune(headCross, up)] = true; len(seen) != 5 || headRune(headCircle, left) != '○' {
		t.Errorf("%d different ones", len(seen))
	}
}
