// =============================================================================
// File: internal/mermaid/seqparse_test.go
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

// spellSeq writes a parsed sequence's steps down, for comparing.
func spellSeq(s *sequence) []string {
	name := func(i int) string { return string(s.actors[i].text[0].Runes) }
	var out []string
	for _, st := range s.steps {
		line := ""
		switch st.kind {
		case stepMessage:
			line = name(st.from) + " " + []string{"", "<"}[st.tail] + []string{"--", ".."}[st.st] + []string{"", ">", "x"}[st.head] + " " + name(st.to)
		case stepNote:
			line = fmt.Sprintf("note %d %s %s", st.side, name(st.from), name(st.to))
		case stepActive:
			line = "active " + name(st.from)
		default:
			line = []string{"", "", "open", "divide", "close"}[st.kind]
		}
		if st.active != 0 {
			line += fmt.Sprintf(" %+d", st.active)
		}
		if st.number > 0 {
			line += fmt.Sprintf(" #%d", st.number)
		}
		if st.text != nil {
			line += ": " + string(st.text.Runes)
		}
		out = append(out, line)
	}
	return out
}

// TestParseSequence_Statements reads each statement in the ways it can be
// written.
func TestParseSequence_Statements(t *testing.T) {
	for src, want := range map[string][]string{
		"A->>B: hi":                               {"A --> B: hi"},
		"A->B: a\nA-->B: b\nA-->>B: c":            {"A -- B: a", "A .. B: b", "A ..> B: c"},
		"A-xB: a\nA--xB: b\nA-)B: c\nA--)B: d":    {"A --x B: a", "A ..x B: b", "A --> B: c", "A ..> B: d"},
		"A<<->>B: a\nA<<-->>B: b":                 {"A <--> B: a", "A <..> B: b"},
		"A->>+B: a\nB-->>-A: b":                   {"A --> B +1: a", "B ..> A -1: b"},
		"A->>B:":                                  {"A --> B"},
		"A->>A: self":                             {"A --> A: self"},
		"participant A as front end\nA->>B: x: y": {"front end --> B: x: y"},
		"participant Alice\nactor Bob as Bob B\nAlice->>Bob: x":             {"Alice --> Bob B: x"},
		"front end->>back-end: x":                                           {"front end --> back-end: x"},
		"autonumber\nA->>B: x\nB->>A: y":                                    {"A --> B #1: x", "B --> A #2: y"},
		"activate A\ndeactivate A\nA->>B: x":                                {"active A +1", "active A -1", "A --> B: x"},
		"A->>B: x\nNote over B,A: n\nnote LEFT of A: l\nNote right of B: r": {"A --> B: x", "note 0 A B: n", "note -1 A A: l", "note 1 B B: r"},
		"loop often\nA->>B: x\nend":                                         {"open: loop often", "A --> B: x", "close"},
		"alt a\nA->>B: x\nelse b\nend":                                      {"open: alt a", "A --> B: x", "divide: else b", "close"},
		"par a\nA->>B: x\nand b\nend\ncritical c\noption d\nend":            {"open: par a", "A --> B: x", "divide: and b", "close", "open: critical c", "divide: option d", "close"},
		"rect rgb(1, 2, 3)\nA->>B: x\nend":                                  {"open", "A --> B: x", "close"},
	} {
		d, err := Parse(strings.Split("sequenceDiagram\n"+src, "\n"))
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		if got := spellSeq(d.seq); !slices.Equal(got, want) {
			t.Errorf("%q reads\n%q, want\n%q", src, got, want)
		}
	}
}

// TestParseSequence_Refuses what it doesn't draw and what is broken.
func TestParseSequence_Refuses(t *testing.T) {
	for _, src := range []string{
		"", "A->>B: x\nend", "loop x\nA->>B: x", "A->>B: x\nelse y", "loop x\nelse y\nend\nA->>B: x", "A=>B: x", "A->>: x",
		"box blue\nparticipant A\nend", "create participant A\nA->>B: x", "title: x\nA->>B: x", "Note left of A,B: x", "Note over A",
	} {
		if d, err := Parse(strings.Split("sequenceDiagram\n"+src, "\n")); err == nil {
			t.Errorf("%q reads %q", src, spellSeq(d.seq))
		}
	}
	deep := strings.Repeat("loop x\n", maxDepth+1) + "A->>B: x\n" + strings.Repeat("end\n", maxDepth+1)
	if _, err := Parse(strings.Split("sequenceDiagram\n"+strings.TrimSpace(deep), "\n")); err != errTooBig {
		t.Errorf("blocks %d deep: %v", maxDepth+1, err)
	}
}
