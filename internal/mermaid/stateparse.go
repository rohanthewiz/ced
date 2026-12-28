// =============================================================================
// File: internal/mermaid/stateparse.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// stateparse.go reads a state diagram into the graph a flowchart is:
//
//	stateDiagram-v2
//	  [*] --> Idle                    ● ──▶ Idle
//	  Idle --> Busy : work arrives    an edge with a text
//	  note right of Idle              a node of its own, tied to
//	    nothing is scanned            Idle with a dotted line
//	  end note
//	  state Busy { … }                a group
//
// "[*]" is two things, a start where an arrow leaves it and an end where one
// arrives, and each composite state has its own pair.

package mermaid

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	stateEdgeRe = regexp.MustCompile(`^\s*(\[\*\]|[\p{L}\p{N}_.-]+?)\s*-->\s*(\[\*\]|[\p{L}\p{N}_.-]+)\s*(?::(.*))?$`)
	stateDeclRe = regexp.MustCompile(`^\s*state\s+(?:"([^"]*)"\s+as\s+)?([\p{L}\p{N}_.-]+)\s*(<<\w+>>|\{)?\s*$`)
	stateDescRe = regexp.MustCompile(`^\s*([\p{L}\p{N}_.-]+)\s*:(.*)$`)
	stateIDRe   = regexp.MustCompile(`^\s*([\p{L}\p{N}_.-]+)\s*$`)
	stateNoteRe = regexp.MustCompile(`^\s*note\s+(?:right|left)\s+of\s+([\p{L}\p{N}_.-]+)\s*(?::(.*))?$`)
	stateSkipRe = regexp.MustCompile(`^\s*(?:classDef|class|style|hide\s+empty\s+description|scale\s+\d+)\b`)
)

// stateParser is the state of the walk.
type stateParser struct {
	g    *graph
	in   *node // the composite state the line is in
	line int
	src  string
	said map[*node]bool // states whose text is a description, not their id
}

// parseState reads the state diagram whose header is lines[first].
func parseState(lines []string, first int) (*graph, error) {
	if len(strings.Fields(lines[first])) != 1 {
		return nil, errSyntax
	}
	p := &stateParser{g: newGraph(dirDown), said: map[*node]bool{}}
	p.in = p.g.root
	var note *node // the note being read, up to its "end note"
	for i := first + 1; i < len(lines); i++ {
		p.line, p.src = i, lines[i]
		switch {
		case note != nil && strings.Join(strings.Fields(p.src), " ") == "end note":
			note = nil
		case note != nil:
			note.text = p.add(note.text, 0, len(p.src))
		case ignorable(p.src):
		default:
			if m := stateNoteRe.FindStringSubmatchIndex(p.src); m != nil {
				n := p.note(p.state(m[2], m[3]))
				if m[4] < 0 {
					note = n
				} else {
					n.text = p.add(nil, m[4], m[5])
				}
				break
			}
			if !p.statement() {
				return nil, unknown(p.src)
			}
		}
		if p.g.count > maxNodes || len(p.g.edges) > maxEdges {
			return nil, errTooBig
		}
	}
	if p.in != p.g.root || note != nil {
		return nil, errSyntax
	}
	return p.g, p.g.check()
}

// add appends bytes [from, to) of the line to a text.
func (p *stateParser) add(t text, from, to int) text {
	at := utf8.RuneCountInString(p.src[:from])
	if l := newLabel(p.line, []rune(p.src), at, at+utf8.RuneCountInString(p.src[from:to])); l != nil {
		t = append(t, l)
	}
	return t
}

// state returns the state named by bytes [from, to) of the line, made on
// its first mention. Its name is what is written in it until a description
// comes along.
func (p *stateParser) state(from, to int) *node {
	id := p.src[from:to]
	n := p.g.nodes[id]
	if n == nil {
		n = p.g.add(id, p.in)
		n.shape, n.text = shapeRound, p.add(nil, from, to)
	}
	return n
}

// end returns the state an arrow leaves or reaches, "[*]" being the start or
// the end of the composite state the line is in.
func (p *stateParser) end(from, to int, sh shape) *node {
	if p.src[from:to] != "[*]" {
		return p.state(from, to)
	}
	// Not an id anyone can write, so it can't collide with a state's.
	id := p.in.id + "[*]" + strconv.Itoa(int(sh))
	n := p.g.nodes[id]
	if n == nil {
		n = p.g.add(id, p.in)
		n.shape = sh
	}
	return n
}

// note ties a new, empty note to a state, in the group the state is in.
func (p *stateParser) note(of *node) *node {
	n := p.g.add("[note]"+strconv.Itoa(p.line), of.in)
	n.shape = shapeNote
	p.g.connect(&edge{from: of, to: n, st: dotted})
	return n
}

// statement reads a line, reporting false when it isn't one.
func (p *stateParser) statement() bool {
	src := p.src
	if stateSkipRe.MatchString(src) {
		return true
	}
	if m := stateEdgeRe.FindStringSubmatchIndex(src); m != nil {
		e := &edge{from: p.end(m[2], m[3], shapeStart), to: p.end(m[4], m[5], shapeEnd), head: headArrow}
		if m[6] >= 0 {
			if t := p.add(nil, m[6], m[7]); len(t) > 0 {
				e.text = t[0]
			}
		}
		p.g.connect(e)
		return true
	}
	if word := strings.Fields(src); word[0] == "}" {
		if len(word) > 1 || p.in == p.g.root {
			return false
		}
		p.in = p.in.in
		return true
	} else if word[0] == "direction" && len(word) == 2 {
		p.in.dir = directions[word[1]]
		return p.in.dir != dirNone
	}
	if m := stateDeclRe.FindStringSubmatchIndex(src); m != nil {
		n := p.state(m[4], m[5])
		if m[2] >= 0 {
			n.text, p.said[n] = p.add(nil, m[2], m[3]), true
		}
		if m[6] < 0 {
			return true
		}
		switch src[m[6]:m[7]] {
		case "{":
			if n.group || n.in != p.in {
				return false
			}
			n.group, p.in = true, n
		case "<<choice>>":
			n.shape = shapeAsk // with its name in it, which a web page leaves out
		case "<<fork>>", "<<join>>":
			n.shape, n.text = shapeBar, nil
		default:
			return false
		}
		return true
	}
	if m := stateDescRe.FindStringSubmatchIndex(src); m != nil {
		n := p.state(m[2], m[3])
		if !p.said[n] {
			n.text, p.said[n] = nil, true
		}
		n.text = p.add(n.text, m[4], m[5])
		return true
	}
	if m := stateIDRe.FindStringSubmatchIndex(src); m != nil && strings.Trim(src, " \t-") != "" {
		p.state(m[2], m[3])
		return true
	}
	return false // "--", which splits a state into regions, among others
}
