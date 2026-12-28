// =============================================================================
// File: internal/mermaid/seqparse.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// seqparse.go reads a sequence diagram:
//
//	sequenceDiagram
//	  participant B as browser
//	  B->>S: GET /                a message; S is made by being named
//	  Note over B,S: a note
//	  loop until it answers       a block, with any of these inside it
//	    S-->>B: 302
//	  end
//
// It comes out as a list of steps from top to bottom, which is what the
// picture is. A block is a step where it opens and one where it closes.

package mermaid

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// actor is a participant: a column.
type actor struct{ text text }

// stepKind is what a step draws.
type stepKind uint8

const (
	stepMessage stepKind = iota
	stepNote
	stepOpen   // a block starts
	stepDivide // its next part: else, and, option
	stepClose
	stepActive // activate, deactivate
)

// step is one thing on the way down.
type step struct {
	kind       stepKind
	from, to   int // columns; the same one for a message to oneself
	text       *Label
	number     int // the message's, 0 when they aren't numbered
	st         stroke
	tail, head headKind
	side       int // a note's: -1 left of from, 1 right of it, 0 over from…to

	// What a message does to the columns: +1 makes its target active, -1
	// ends that of its source. An activate step does one of them to from.
	active int
}

// sequence is a parsed sequence diagram.
type sequence struct {
	actors []*actor
	steps  []*step
	depth  int // the most blocks inside each other
}

// seqID matches a name, which may be several words, and as few characters of
// it as will do: the " as browser" after one isn't part of it.
const seqID = `[\p{L}\p{N}_](?:[\p{L}\p{N}_ .-]*?[\p{L}\p{N}_])??`

var (
	seqWhoRe  = regexp.MustCompile(`^\s*(?:participant|actor)\s+(` + seqID + `)(?:\s+as\s+(.*?))?\s*$`)
	seqMsgRe  = regexp.MustCompile(`^\s*(` + seqID + `)\s*(<<-->>|<<->>|-->>|->>|-->|->|--x|-x|--\)|-\))\s*([+-]?)\s*(` + seqID + `)\s*(?::(.*))?$`)
	seqNoteRe = regexp.MustCompile(`(?i)^\s*note\s+(over|left\s+of|right\s+of)\s+(` + seqID + `)\s*(?:,\s*(` + seqID + `)\s*)?:(.*)$`)
	seqActRe  = regexp.MustCompile(`^\s*(activate|deactivate)\s+(` + seqID + `)\s*$`)
	seqWordRe = regexp.MustCompile(`^\s*(loop|alt|opt|par|critical|break|rect|else|and|option|end)(?:\s+(.*?))?\s*$`)
	seqSkipRe = regexp.MustCompile(`^\s*(?:accTitle|accDescr)\s*:`)
)

// seqParser is the state of the walk.
type seqParser struct {
	s    *sequence
	of   map[string]int // the columns by name
	line int
	src  string
}

// parseSequence reads the sequence diagram whose header is lines[first].
func parseSequence(lines []string, first int) (*sequence, error) {
	if strings.TrimRight(strings.TrimSpace(lines[first]), ";") != "sequenceDiagram" {
		return nil, errSyntax
	}
	p := &seqParser{s: &sequence{}, of: map[string]int{}}
	var open []string // the words of the blocks the line is in
	number := 0
	for i := first + 1; i < len(lines); i++ {
		if p.line, p.src = i, lines[i]; ignorable(p.src) || seqSkipRe.MatchString(p.src) {
			continue
		}
		if strings.TrimSpace(p.src) == "autonumber" {
			number = 1
			continue
		}
		// Blocks first: "end" and "loop" could be names, but mermaid won't
		// have them as such either.
		if m := seqWordRe.FindStringSubmatchIndex(p.src); m != nil {
			word := p.src[m[2]:m[3]]
			st := &step{kind: stepOpen}
			switch word {
			case "end":
				if len(open) == 0 || m[4] >= 0 && m[4] < m[5] {
					return nil, unknown(p.src)
				}
				open, st.kind = open[:len(open)-1], stepClose
			case "else", "and", "option":
				belongs := map[string]string{"else": "alt", "and": "par", "option": "critical"}
				if len(open) == 0 || open[len(open)-1] != belongs[word] {
					return nil, unknown(p.src)
				}
				st.kind = stepDivide
			default:
				open = append(open, word)
				p.s.depth = max(p.s.depth, len(open))
			}
			// The word is part of the text: "loop until it answers". But
			// what follows "rect" is a colour.
			if word != "end" && word != "rect" {
				st.text = p.label(m[2], len(p.src))
			}
			p.s.steps = append(p.s.steps, st)
			continue
		}
		if !p.statement(&number) {
			return nil, unknown(p.src)
		}
		if len(p.s.actors) > maxNodes || p.s.depth > maxDepth {
			return nil, errTooBig
		}
	}
	if len(open) > 0 || len(p.s.actors) == 0 {
		return nil, errSyntax
	}
	return p.s, nil
}

// label reads bytes [from, to) of the line as a text.
func (p *seqParser) label(from, to int) *Label {
	at := utf8.RuneCountInString(p.src[:from])
	return newLabel(p.line, []rune(p.src), at, at+utf8.RuneCountInString(p.src[from:to]))
}

// actor returns the column of the participant named by bytes [from, to) of
// the line, made on its first mention with its name for a text.
func (p *seqParser) actor(from, to int) int {
	id := p.src[from:to]
	i, ok := p.of[id]
	if !ok {
		i = len(p.s.actors)
		p.of[id] = i
		p.s.actors = append(p.s.actors, &actor{text: text{p.label(from, to)}})
	}
	return i
}

// statement reads a line, reporting false when it isn't one.
func (p *seqParser) statement(number *int) bool {
	if m := seqWhoRe.FindStringSubmatchIndex(p.src); m != nil {
		i := p.actor(m[2], m[3])
		if m[4] >= 0 {
			if l := p.label(m[4], m[5]); l != nil {
				p.s.actors[i].text = text{l}
			}
		}
		return true
	}
	if m := seqActRe.FindStringSubmatchIndex(p.src); m != nil {
		st := &step{kind: stepActive, from: p.actor(m[4], m[5]), active: 1}
		if p.src[m[2]:m[3]] == "deactivate" {
			st.active = -1
		}
		p.s.steps = append(p.s.steps, st)
		return true
	}
	if m := seqNoteRe.FindStringSubmatchIndex(p.src); m != nil {
		st := &step{kind: stepNote, from: p.actor(m[4], m[5]), text: p.label(m[8], m[9])}
		st.to = st.from
		switch p.src[m[2]] {
		case 'l', 'L':
			st.side = -1
		case 'r', 'R':
			st.side = 1
		}
		if m[6] >= 0 {
			if st.side != 0 {
				return false
			}
			a, b := st.from, p.actor(m[6], m[7])
			st.from, st.to = min(a, b), max(a, b)
		}
		if st.text != nil {
			p.s.steps = append(p.s.steps, st)
		}
		return true
	}
	m := seqMsgRe.FindStringSubmatchIndex(p.src)
	if m == nil {
		return false // box, create, title and the like
	}
	st := &step{from: p.actor(m[2], m[3]), to: p.actor(m[8], m[9])}
	if m[10] >= 0 {
		st.text = p.label(m[10], m[11])
	}
	switch arrow := p.src[m[4]:m[5]]; {
	case strings.HasSuffix(arrow, "x"):
		st.head = headCross
	case strings.HasSuffix(arrow, ">>") || strings.HasSuffix(arrow, ")"):
		st.head = headArrow
	}
	if arrow := p.src[m[4]:m[5]]; strings.Contains(arrow, "--") {
		st.st = dotted
	}
	if p.src[m[4]] == '<' {
		st.tail = headArrow
	}
	switch p.src[m[6]:m[7]] {
	case "+":
		st.active = 1
	case "-":
		st.active = -1
	}
	if *number > 0 {
		st.number = *number
		*number++
	}
	p.s.steps = append(p.s.steps, st)
	return true
}

// labels collects the texts that are drawn.
func (s *sequence) labels() []*Label {
	var out []*Label
	for _, a := range s.actors {
		out = append(out, a.text...)
	}
	for _, st := range s.steps {
		if st.text != nil {
			out = append(out, st.text)
		}
	}
	return out
}
