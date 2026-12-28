// =============================================================================
// File: internal/mermaid/stateparse_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"slices"
	"strings"
	"testing"
)

// TestParseState_Statements reads states, arrows, notes and composites.
func TestParseState_Statements(t *testing.T) {
	for src, want := range map[string][]string{
		"A --> B":                               {"A --> B"},
		"A --> B : why: so":                     {"A --> B: why: so"},
		"[*] --> A\nA --> [*]":                  {" --> A", "A --> "},
		"A : says this\nA --> B":                {"says this --> B"},
		"A : one\nA : two\nA --> B":             {"onetwo --> B"},
		"state \"a long name\" as A\nA --> B":   {"a long name --> B"},
		"state A\nB":                            nil,
		"note right of A : hm":                  {"A .. hm"},
		"note left of A\none\ntwo\nend note":    {"A .. onetwo"},
		"state A {\nB --> C\n}\nA --> D":        {"B --> C", "A --> D", "A { B C }"},
		"state A {\ndirection LR\n[*] --> B\n}": {" --> B", "A {  B }"},
		"classDef x fill:red\nclass A x\nA":     nil,
		"direction LR\nA --> B":                 {"A --> B"},
	} {
		d, err := Parse(strings.Split("stateDiagram-v2\n"+src, "\n"))
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		if got := spell(d.graph); !slices.Equal(got, want) {
			t.Errorf("%q reads %q, want %q", src, got, want)
		}
	}
}

// TestParseState_Shapes: a start and an end are two states, one pair for
// each composite, and a stereotype is a shape.
func TestParseState_Shapes(t *testing.T) {
	d := mustParse(t, "stateDiagram-v2\n[*] --> A\nA --> [*]\nstate A {\n[*] --> B\n}\nstate c <<choice>>\nstate f <<fork>>\nstate j <<join>>")
	if d.graph.count != 8 {
		t.Errorf("%d states, want 8", d.graph.count)
	}
	for id, want := range map[string]shape{"A": shapeRound, "c": shapeAsk, "f": shapeBar, "j": shapeBar} {
		if got := d.graph.nodes[id].shape; got != want {
			t.Errorf("%s has shape %d, want %d", id, got, want)
		}
	}
	if len(d.graph.nodes["f"].text) != 0 {
		t.Error("a fork has a text")
	}
}

// TestParseState_Refuses what has no drawing here, regions above all.
func TestParseState_Refuses(t *testing.T) {
	for _, src := range []string{
		"state A {\nB\n--\nC\n}", "state A {", "}", "A -> B", "note right of A\nnever ends", "state x <<cloud>>",
		"A --> B {", "direction UP", "state A {\n}\nstate A {\n}", "",
	} {
		if d, err := Parse(strings.Split("stateDiagram-v2\n"+src, "\n")); err == nil {
			t.Errorf("%q reads %q", src, spell(d.graph))
		}
	}
	if _, err := Parse([]string{"stateDiagram-v2 LR", "A"}); err == nil {
		t.Error("a header with more in it is read")
	}
}
