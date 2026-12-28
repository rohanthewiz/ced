// =============================================================================
// File: internal/mermaid/flowparse_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// spell writes a parsed graph's edges and groups down, for comparing.
func spell(g *graph) []string {
	name := func(n *node) string {
		s := ""
		for _, l := range n.text {
			s += string(l.Runes)
		}
		return s
	}
	heads := map[headKind]string{headNone: "", headArrow: ">", headCross: "x", headCircle: "o"}
	var out []string
	for _, e := range g.edges {
		s := name(e.from) + " " + strings.Replace(heads[e.tail], ">", "<", 1) + []string{"--", "..", "=="}[e.st] + heads[e.head] + " " + name(e.to)
		if e.text != nil {
			s += ": " + string(e.text.Runes)
		}
		out = append(out, s)
	}
	var walk func(n *node)
	walk = func(n *node) {
		for _, k := range n.kids {
			if k.group {
				s := name(k) + " {"
				for _, in := range k.kids {
					s += " " + name(in)
				}
				out = append(out, s+" }")
			}
			walk(k)
		}
	}
	walk(g.root)
	return out
}

// TestParseFlow_Statements reads each way to write an arrow, a node and a
// group.
func TestParseFlow_Statements(t *testing.T) {
	for src, want := range map[string][]string{
		"A --> B --> C":                              {"A --> B", "B --> C"},
		"A & B --> C & D":                            {"A --> C", "A --> D", "B --> C", "B --> D"},
		"A-->B;B-->C":                                {"A --> B", "B --> C"},
		"A --- B":                                    {"A -- B"},
		"A -.- B -.-> C -..-> D":                     {"A .. B", "B ..> C", "C ..> D"},
		"A === B ==> C":                              {"A == B", "B ==> C"},
		"A ----> B":                                  {"A --> B"},
		"A <--> B x--x C o--o D --o E":               {"A <--> B", "B x--x C", "C o--o D", "D --o E"},
		"A -->|yes| B":                               {"A --> B: yes"},
		`A -->|"a | b"| B`:                           {"A --> B: a | b"},
		"A -- yes --> B":                             {"A --> B: yes"},
		"A -- a-b --- B":                             {"A -- B: a-b"},
		"A -. maybe .-> B":                           {"A ..> B: maybe"},
		"A == sure ==> B":                            {"A ==> B: sure"},
		"A ~~~ B":                                    nil,
		"A --> B\nA --> B":                           {"A --> B"},
		`A["x (y) [z]"] --> B(round)`:                {"x (y) [z] --> round"},
		"A([a]) --> B[[b]] --> C[(c)]":               {"a --> b", "b --> c"},
		"A((a)) --> B{b} --> C{{c}}":                 {"a --> b", "b --> c"},
		"A>a] --> B[/b/] --> C[\\c/]":                {"a --> b", "b --> c"},
		"A[\"`md`\"] --> B:::big":                    {"md --> B"},
		"a-b.c --> d/e":                              {"a-b.c --> d/e"},
		"end-user --> style.css":                     {"end-user --> style.css"},
		"A --> B %% no comment":                      nil,
		"subgraph g\nA\nend":                         {"g { A }"},
		"subgraph g [the title]\nA\nend":             {"the title { A }"},
		"subgraph the title\nA\nend":                 {"the title { A }"},
		"subgraph \"the; title\"\nA\nend":            {"the; title { A }"},
		"A --> B\nsubgraph g\nB --> C\nend\ng --> D": {"A --> B", "B --> C", "g --> D", "g { B C }"},
		"subgraph g\ndirection LR\nsubgraph h\nA\nend\nend":                                                                      {"g { h }", "h { A }"},
		"A --> B\nclassDef x fill:#f9f;\nclass A x\nstyle B fill:red\nlinkStyle 0 stroke:red\nclick A \"http://x\"\naccTitle: t": {"A --> B"},
	} {
		d, err := Parse(strings.Split("flowchart TD\n"+src, "\n"))
		if want == nil && err != nil {
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		if got := spell(d.graph); !slices.Equal(got, want) {
			t.Errorf("%q reads %q, want %q", src, got, want)
		}
	}
}

// TestParseFlow_Refuses: a statement that isn't understood refuses all of it
// rather than being left out of the picture.
func TestParseFlow_Refuses(t *testing.T) {
	for _, src := range []string{
		"A --> --> B", "A -->", "--> B", "A -", "A -> B", "A B", "A[open", `A["open] --> B`, "A -->|open B",
		"A -- never closed B", "subgraph g\nA", "end", "subgraph\nA\nend", "subgraph g\nsubgraph g\nend\nend",
		"direction XX", "A@{ shape: cloud }", "A:::", "subgraph g\nA\nend\ng --> A", "accDescr {\nmore\n}",
		"subgraph g\nend\ng[again]",
	} {
		if d, err := Parse(strings.Split("flowchart TD\n"+src, "\n")); err == nil {
			t.Errorf("%q reads %q", src, spell(d.graph))
		}
	}
	var b strings.Builder
	for i := range maxNodes + 1 {
		fmt.Fprintf(&b, "\nn%d", i)
	}
	if _, err := Parse(strings.Split("graph TD"+b.String(), "\n")); err != errTooBig {
		t.Errorf("%d nodes: %v", maxNodes+1, err)
	}
}

// TestParseFlow_Direction reads the header's direction and a group's own.
func TestParseFlow_Direction(t *testing.T) {
	for word, want := range map[string]direction{"": dirDown, " TB": dirDown, " BT": dirUp, " LR": dirRight, " RL;": dirLeft} {
		d := mustParse(t, "graph"+word+"\nsubgraph g\ndirection LR\nA\nend")
		if d.graph.root.dir != want || d.graph.nodes["g"].dir != dirRight {
			t.Errorf("%q: %d and %d", word, d.graph.root.dir, d.graph.nodes["g"].dir)
		}
	}
	if !dirLeft.across() || !dirLeft.back() || dirDown.across() || dirDown.back() || !dirUp.back() {
		t.Error("the directions are mixed up")
	}
}
