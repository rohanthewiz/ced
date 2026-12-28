// =============================================================================
// File: internal/mermaid/label.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// label.go reads the texts of a diagram and breaks them into lines.
//
// Every rune keeps the column it was written at. That is what lets a pane
// too narrow for the diagram show the source instead and still find the
// same words in it, at the same count.

package mermaid

import (
	"html"
	"regexp"
	"strings"
	"unicode"

	"github.com/rohanthewiz/ced/internal/cells"
)

// tagRe matches the markup a label may hold. Mermaid's labels are HTML, but
// a "<root>/<id>" in one is text, so only the tags that mean something in a
// label are taken for tags.
var tagRe = regexp.MustCompile(`(?i)^<(br\s*/?|/?(?:b|i|u|em|strong|small|code|sub|sup|span|div|p)(?:\s[^<>]*)?)>`)

// entityRe matches an HTML entity, or mermaid's own spelling of one with a
// '#' for the '&', which its grammar has another use for.
var entityRe = regexp.MustCompile(`^[&#](?:#?[0-9]{1,7}|[A-Za-z][A-Za-z0-9]{1,30});`)

// newLabel reads runes [from, to) of a source line as a label, or returns
// nil when there is no text in them.
func newLabel(line int, src []rune, from, to int) *Label {
	l := &Label{Line: line}
	add := func(r rune, col int) {
		if r == '\n' || unicode.IsSpace(r) || unicode.IsControl(r) {
			if r != '\n' {
				r = ' '
			}
			// No space beside a line break or another space: the box is
			// drawn to the text's size.
			if n := len(l.Runes); n == 0 || l.Runes[n-1] == '\n' || l.Runes[n-1] == ' ' {
				if n == 0 || r == ' ' || l.Runes[n-1] == '\n' {
					return
				}
				l.Runes, l.Cols = l.Runes[:n-1], l.Cols[:n-1]
			}
		}
		l.Runes, l.Cols = append(l.Runes, r), append(l.Cols, col)
	}
	for i := from; i < to; {
		switch rest := string(src[i:min(to, i+80)]); src[i] {
		case '<':
			if m := tagRe.FindStringSubmatch(rest); m != nil {
				if strings.HasPrefix(strings.ToLower(m[1]), "br") {
					add('\n', i)
				}
				i += len([]rune(m[0]))
				continue
			}
		case '&', '#':
			if m := entityRe.FindString(rest); m != "" {
				ref := "&" + m[1:]
				if src[i] == '#' && m[1] >= '0' && m[1] <= '9' {
					ref = "&#" + m[1:]
				}
				// Not one that only starts like an entity: HTML would read
				// "&nothing;" as "¬hing;".
				if s := html.UnescapeString(ref); s != ref && (s == ";" || !strings.HasSuffix(s, ";")) {
					for _, r := range s {
						add(r, i)
					}
					i += len(m) // an entity is ASCII
					continue
				}
			}
		case '\\': // a typed \n, which mermaid breaks the line at
			if i+1 < to && src[i+1] == 'n' {
				add('\n', i)
				i += 2
				continue
			}
		}
		add(src[i], i)
		i++
	}
	for n := len(l.Runes); n > 0 && unicode.IsSpace(l.Runes[n-1]); n-- {
		l.Runes, l.Cols = l.Runes[:n-1], l.Cols[:n-1]
	}
	if len(l.Runes) == 0 {
		return nil
	}
	return l
}

// col is where on its line a label starts.
func (l *Label) col() int { return l.Cols[0] }

// Glyph is one rune of a label on its way to a cell.
type glyph struct {
	r     rune
	label int
	off   int
}

// textLine is one line of a wrapped text, a glyph to a cell: a character two
// cells wide is followed by a cells.Filler with the same place in the label.
// So a line's length is its width, which is what boxes are sized by.
type textLine []glyph

// text is what is written in one place: usually one label, but a state may
// have several descriptions and a note several lines.
type text []*Label

// lines returns the text as its author broke it.
func (t text) lines() []textLine {
	var out []textLine
	for _, l := range t {
		line := textLine{}
		for i, r := range l.Runes {
			if r == '\n' {
				out = append(out, line)
				line = textLine{}
				continue
			}
			line = append(line, glyph{r, l.n, i})
			for n := cells.RuneWidth(r); n > 1; n-- {
				line = append(line, glyph{cells.Filler, l.n, i})
			}
		}
		out = append(out, line)
	}
	return out
}

// widest is the length of the longest of some lines.
func widest(lines []textLine) int {
	w := 0
	for _, l := range lines {
		w = max(w, len(l))
	}
	return w
}

// longWord is the length from which a word may be broken after punctuation,
// as paths and identifiers have to be.
const longWord = 14

// breaksAfter reports whether a long word may be broken after r.
func breaksAfter(r rune) bool { return strings.ContainsRune(" /-_.:,;|=&?)", r) }

// pieces cuts a word where it may be broken: after punctuation, and where a
// camelCase name goes up.
func pieces(word textLine) []textLine {
	var out []textLine
	from := 0
	for i := range word {
		// Not between two marks, so "://" and "..." stay in one piece, and
		// not inside a number, so an address does.
		if i+1 == len(word) || i-from < 2 {
			continue
		}
		a, b := word[i].r, word[i+1].r
		if breaksAfter(a) && !breaksAfter(b) && !unicode.IsDigit(b) || unicode.IsLower(a) && unicode.IsUpper(b) {
			out = append(out, word[from:i+1])
			from = i + 1
		}
	}
	return append(out, word[from:])
}

// words cuts a line at its spaces. A lone mark goes with the word before
// it: the "·" of "a · b" would look odd at the start of a line, and lost on
// one of its own.
func words(l textLine) []textLine {
	var out []textLine
	from := 0
	for i := 0; i <= len(l); i++ {
		if i < len(l) && (l[i].r != ' ' || i > from && lone(l[i+1:])) {
			continue
		}
		if i > from {
			out = append(out, l[from:i])
		}
		from = i + 1
	}
	return out
}

// lone reports whether rest starts with a character that is only a mark
// between words: no letter or digit, and a space after it.
func lone(rest textLine) bool {
	if len(rest) == 0 || unicode.IsLetter(rest[0].r) || unicode.IsDigit(rest[0].r) {
		return false
	}
	i := 1
	for i < len(rest) && rest[i].r == cells.Filler {
		i++
	}
	return i < len(rest) && rest[i].r == ' '
}

// split cuts at most width cells off the front of l, never through a wide
// character. Where not even one of those fits it is cut off whole: something
// has to be.
func (l textLine) split(width int) (head, rest textLine) {
	n := width
	for n > 0 && l[n].r == cells.Filler {
		n--
	}
	if n == 0 {
		for n = width; n < len(l) && l[n].r == cells.Filler; n++ {
		}
	}
	return l[:n:n], append(textLine(nil), l[n:]...)
}

// floor is the narrowest a text should be wrapped to: its longest word, or
// the longest piece of one that is long. hard is for when there is no room
// for that, and words are cut where the line ends.
func (t text) floor(hard bool) int {
	if hard {
		return 5
	}
	w := 0
	for _, l := range t.lines() {
		for _, word := range words(l) {
			if len(word) <= longWord {
				w = max(w, len(word))
				continue
			}
			w = max(w, longWord/2, widest(pieces(word)))
		}
	}
	return w
}

// wrap breaks the text into lines of at most width cells: at spaces, inside
// a long word after punctuation, and otherwise wherever the line ends.
func (t text) wrap(width int) []textLine {
	width = max(width, 1)
	var out []textLine
	for _, l := range t.lines() {
		if len(l) <= width {
			out = append(out, l)
			continue
		}
		var line textLine
		flush := func() {
			if len(line) > 0 {
				out = append(out, line)
				line = nil
			}
		}
		for _, word := range words(l) {
			// The space before a word is the label's own rune, so that a
			// search for two words lights up what is between them as well.
			gap := func() textLine {
				if len(line) == 0 {
					return nil
				}
				return textLine{{' ', word[0].label, word[0].off - 1}}
			}
			if sp := gap(); len(line)+len(sp)+len(word) <= width {
				line = append(append(line, sp...), word...)
				continue
			}
			if len(word) <= width {
				flush()
				line = append(line, word...)
				continue
			}
			for i, p := range pieces(word) {
				var sp textLine
				if i == 0 {
					sp = gap()
				}
				if len(line)+len(sp)+len(p) > width {
					flush()
					sp = nil
				}
				line = append(append(line, sp...), p...)
				for len(line) > width {
					var head textLine
					head, line = line.split(width)
					out = append(out, head)
				}
			}
		}
		flush()
	}
	return out
}
