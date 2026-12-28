// =============================================================================
// File: internal/mermaid/flowparse.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// flowparse.go reads a flowchart:
//
//	flowchart LR
//	  subgraph gw["catway"]
//	    A["a box"] --> B{"a decision?"}
//	  end
//	  B -- yes --> C & D
//	  B -.->|"no"| E(["round"])
//
// It is a scanner over one line at a time, that being the unit mermaid's own
// grammar works in, and it knows columns, which the labels need.
//
// Statements that only style the picture (classDef, style, linkStyle, …) or
// give it links are read and dropped. Anything else it doesn't recognise
// refuses the diagram; see the package comment for why.

package mermaid

import (
	"strings"
	"unicode"
)

// flowParser is the state of the walk.
type flowParser struct {
	g    *graph
	in   *node // the subgraph the line is in
	line int
	s    []rune
	p    int
}

// parseFlow reads the flowchart whose header is lines[first].
func parseFlow(lines []string, first int) (*graph, error) {
	head := strings.Fields(strings.TrimRight(strings.TrimSpace(lines[first]), "; "))
	dir := dirDown
	if len(head) > 1 {
		if dir = directions[head[1]]; dir == dirNone || len(head) > 2 {
			return nil, errSyntax
		}
	}
	f := &flowParser{g: newGraph(dir)}
	f.in = f.g.root
	for i := first + 1; i < len(lines); i++ {
		if ignorable(lines[i]) {
			continue
		}
		f.line, f.s, f.p = i, []rune(lines[i]), 0
		for f.skip(); f.p < len(f.s); f.skip() {
			if !f.statement() {
				return nil, unknown(lines[i])
			}
			if f.g.count > maxNodes || len(f.g.edges) > maxEdges {
				return nil, errTooBig
			}
		}
	}
	if f.in != f.g.root {
		return nil, errSyntax // a subgraph that never ends
	}
	return f.g, f.g.check()
}

// skip passes over spaces and statement separators.
func (f *flowParser) skip() {
	for f.p < len(f.s) && (unicode.IsSpace(f.s[f.p]) || f.s[f.p] == ';') {
		f.p++
	}
}

// space passes over spaces only.
func (f *flowParser) space() {
	for f.p < len(f.s) && unicode.IsSpace(f.s[f.p]) {
		f.p++
	}
}

// has reports whether what follows starts with s.
func (f *flowParser) has(s string) bool {
	r := []rune(s)
	return len(f.s)-f.p >= len(r) && string(f.s[f.p:f.p+len(r)]) == s
}

// find returns the position of the next s, -1 without one.
func (f *flowParser) find(s string) int {
	r := []rune(s)
	for i := f.p; i+len(r) <= len(f.s); i++ {
		if string(f.s[i:i+len(r)]) == s {
			return i
		}
	}
	return -1
}

// ended reports whether the statement is over.
func (f *flowParser) ended() bool {
	f.space()
	return f.p >= len(f.s) || f.s[f.p] == ';'
}

// statement reads one, reporting false when it isn't one.
func (f *flowParser) statement() bool {
	start := f.p
	word := f.word()
	// A keyword is one only on its own: "end-user" and "style.css" are ids.
	if f.p >= len(f.s) || unicode.IsSpace(f.s[f.p]) || f.s[f.p] == ';' {
		switch word {
		case "subgraph":
			return f.subgraph()
		case "end":
			if f.in == f.g.root || !f.ended() {
				return false
			}
			f.in = f.in.in
			return true
		case "direction":
			f.space()
			f.in.dir = directions[f.word()]
			return f.in.dir != dirNone && f.ended()
		case "style", "classDef", "class", "linkStyle", "click":
			f.p = len(f.s) // its own colons and semicolons and all
			return true
		}
	}
	if (word == "accTitle" || word == "accDescr") && !strings.Contains(string(f.s[f.p:]), "{") {
		f.p = len(f.s) // for a screen reader
		return true
	}
	f.p = start
	return f.chain()
}

// word reads a run of letters.
func (f *flowParser) word() string {
	from := f.p
	for f.p < len(f.s) && unicode.IsLetter(f.s[f.p]) {
		f.p++
	}
	return string(f.s[from:f.p])
}

// subgraph reads what follows the keyword: an id, a title, or both.
func (f *flowParser) subgraph() bool {
	f.space()
	from := f.p
	id := f.id()
	f.space()
	var title *Label
	switch {
	case id != "" && f.ended():
		title = newLabel(f.line, f.s, from, from+len([]rune(id)))
	case id != "" && f.s[f.p] == '[':
		var ok bool
		if _, title, ok = f.shape(); !ok {
			return false
		}
	default: // a title of several words, or in quotes, is the id as well
		f.p = from
		end := len(f.s)
		if i := f.find(";"); i >= 0 && f.s[from] != '"' {
			end = i
		}
		a, b := unquote(f.s, from, end)
		if title = newLabel(f.line, f.s, a, b); title == nil {
			return false
		}
		id = string(title.Runes)
		f.p = end
	}
	if !f.ended() {
		return false
	}
	n := f.g.nodes[id]
	switch {
	case n == nil:
		n = f.g.add(id, f.in)
	case len(n.kids) > 0 || n.group:
		return false // opened twice, or inside itself
	case n.in != f.in:
		f.g.move(n, f.in) // an edge named it before it was opened
	}
	n.group, n.text = true, nil
	if title != nil {
		n.text = text{title}
	}
	f.in = n
	return true
}

// id reads a node's name. A '-' or '.' may be part of one, but not where a
// link starts.
func (f *flowParser) id() string {
	from := f.p
	name := func(i int) bool {
		return i < len(f.s) && (unicode.IsLetter(f.s[i]) || unicode.IsDigit(f.s[i]) || f.s[i] == '_')
	}
	for name(f.p) || f.p > from && f.p < len(f.s) && strings.ContainsRune("-./", f.s[f.p]) && name(f.p+1) {
		f.p++
	}
	return string(f.s[from:f.p])
}

// chain reads nodes and the links between them: A & B --> C --> D.
func (f *flowParser) chain() bool {
	from, ok := f.nodes()
	if !ok {
		return false
	}
	for !f.ended() {
		lk, ok := f.link()
		if !ok {
			return false
		}
		to, ok := f.nodes()
		if !ok {
			return false
		}
		for _, a := range from {
			for _, b := range to {
				if lk.hidden {
					continue // ~~~ only pushes nodes about on a web page
				}
				e := lk.edge
				e.from, e.to = a, b
				f.g.connect(&e)
			}
		}
		from = to
	}
	return true
}

// nodes reads one or more nodes joined by '&'.
func (f *flowParser) nodes() ([]*node, bool) {
	var out []*node
	for {
		n := f.node()
		if n == nil {
			return nil, false
		}
		out = append(out, n)
		if f.space(); f.p >= len(f.s) || f.s[f.p] != '&' {
			return out, true
		}
		f.p++
	}
}

// node reads a mention of a node, with or without its text.
func (f *flowParser) node() *node {
	f.space()
	from := f.p
	id := f.id()
	if id == "" {
		return nil
	}
	end := f.p
	n := f.g.nodes[id]
	if n == nil {
		n = f.g.add(id, f.in)
		if l := newLabel(f.line, f.s, from, end); l != nil {
			n.text = text{l}
		}
	} else if n.in == f.g.root && f.in != f.g.root && !n.group {
		f.g.move(n, f.in) // a subgraph takes in the nodes it names
	}
	if f.p < len(f.s) && strings.ContainsRune("[({>", f.s[f.p]) {
		sh, l, ok := f.shape()
		if !ok {
			return nil
		}
		if n.group {
			return nil
		}
		n.shape, n.text = sh, nil
		if l != nil {
			n.text = text{l}
		}
	}
	if f.has(":::") {
		f.p += 3
		if f.id() == "" {
			return nil
		}
	}
	if f.has("@") {
		return nil // A@{ shape: … }, the newer way to write a node
	}
	return n
}

// shapes are the brackets around a node's text, the longer ones first.
var shapes = []struct {
	open, close string
	shape       shape
}{
	{"(((", ")))", shapeRound}, {"((", "))", shapeRound}, {"([", "])", shapeRound},
	{"[(", ")]", shapeRound}, {"[[", "]]", shapeBox}, {"{{", "}}", shapeBox},
	{"[/", "/]", shapeBox}, {"[/", "\\]", shapeBox}, {"[\\", "\\]", shapeBox}, {"[\\", "/]", shapeBox},
	{"[", "]", shapeBox}, {"(", ")", shapeRound}, {"{", "}", shapeAsk}, {">", "]", shapeBox},
}

// shape reads a node's text with its brackets.
func (f *flowParser) shape() (shape, *Label, bool) {
	start := f.p
	for _, sh := range shapes {
		if f.p = start; !f.has(sh.open) {
			continue
		}
		f.p += len(sh.open)
		f.space()
		from, end := f.p, -1
		if f.p < len(f.s) && f.s[f.p] == '"' {
			// In quotes the text may hold any bracket.
			f.p++
			q := f.find(`"`)
			if q < 0 {
				return 0, nil, false
			}
			end, f.p = q+1, q+1
			if f.space(); !f.has(sh.close) {
				continue // "[(" was "[" and a text starting with "("
			}
		} else {
			if end = f.find(sh.close); end < 0 {
				continue
			}
			f.p = end
		}
		f.p += len(sh.close)
		a, b := unquote(f.s, from, end)
		return sh.shape, newLabel(f.line, f.s, a, b), true
	}
	return 0, nil, false
}

// unquote narrows [from, to) to what is inside its quotes, and inside the
// backticks of a markdown string.
func unquote(s []rune, from, to int) (int, int) {
	for from < to && unicode.IsSpace(s[from]) {
		from++
	}
	for to > from && unicode.IsSpace(s[to-1]) {
		to--
	}
	for _, q := range `"` + "`" {
		if to-from >= 2 && s[from] == q && s[to-1] == q {
			from, to = from+1, to-1
		}
	}
	return from, to
}

// flowLink is a link read, not yet between two nodes.
type flowLink struct {
	edge
	hidden bool
}

// link reads an arrow and its text, which may be in the middle of it or
// between bars after it.
func (f *flowParser) link() (flowLink, bool) {
	f.space()
	var lk flowLink
	if f.p+1 < len(f.s) && strings.ContainsRune("<xo", f.s[f.p]) && strings.ContainsRune("-=", f.s[f.p+1]) {
		lk.tail = headOf(f.s[f.p])
		f.p++
	}
	switch {
	case f.has("~~~"):
		for f.p < len(f.s) && f.s[f.p] == '~' {
			f.p++
		}
		lk.hidden = true
		return lk, lk.tail == headNone
	case f.has("--"):
		lk.st = solid
	case f.has("=="):
		lk.st = heavy
	case f.has("-."):
		lk.st = dotted
	default:
		return lk, false
	}
	if !f.arrow(&lk) {
		// "-- text -->": what was read is the opening half.
		f.p += 2
		from := f.p
		for {
			if f.p >= len(f.s) {
				return lk, false
			}
			end := f.p
			if f.closes(lk.st) && f.arrow(&lk) {
				a, b := unquote(f.s, from, end)
				lk.text = newLabel(f.line, f.s, a, b)
				return lk, true
			}
			f.p++
		}
	}
	if f.space(); f.p < len(f.s) && f.s[f.p] == '|' {
		f.p++
		end := f.find("|")
		if f.space(); f.p < len(f.s) && f.s[f.p] == '"' {
			// A bar inside quotes doesn't end the text.
			f.p++
			if q := f.find(`"`); q >= 0 {
				f.p--
				from := f.p
				if f.p = q + 1; f.ended() || f.s[f.p] != '|' {
					return lk, false
				}
				end, f.p = f.p, from
			}
		}
		if end < 0 {
			return lk, false
		}
		a, b := unquote(f.s, f.p, end)
		lk.text = newLabel(f.line, f.s, a, b)
		f.p = end + 1
	}
	return lk, true
}

// closes reports whether an arrow of the given stroke could be starting
// here, as the closing half of one with a text in it.
func (f *flowParser) closes(st stroke) bool {
	switch st {
	case heavy:
		return f.has("==")
	case dotted:
		return f.has(".-") || f.has("..") || f.has("-.")
	}
	return f.has("--")
}

// arrow reads a whole arrow, "-->", "---", "-.->", "==>", and moves past it.
// It reports false, not moving, at what can only be the first half of one.
func (f *flowParser) arrow(lk *flowLink) bool {
	p := f.p
	run := func(r rune) int {
		from := p
		for p < len(f.s) && f.s[p] == r {
			p++
		}
		return p - from
	}
	n := 0
	switch lk.st {
	case solid:
		n = run('-')
	case heavy:
		n = run('=')
	case dotted:
		run('-')
		if run('.') == 0 || run('-') == 0 {
			return false
		}
		n = 3 // an open link as it stands
	}
	if n < 2 {
		return false
	}
	if p < len(f.s) && strings.ContainsRune(">xo", f.s[p]) {
		lk.head = headOf(f.s[p])
		p++
	} else if n < 3 {
		return false
	}
	f.p = p
	return true
}

// headOf is the head a character of an arrow stands for.
func headOf(r rune) headKind {
	switch r {
	case 'x':
		return headCross
	case 'o':
		return headCircle
	}
	return headArrow
}
