// =============================================================================
// File: internal/editor/markdownadmonition.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownadmonition.go draws the boxed notes documentation sites are
// written with (MkDocs calls them admonitions):
//
//	!!! warning "Back up first"        ▎ Back up first     ← in the kind's colour
//	                                   ▎ The file is rewritten in place.
//	    The file is rewritten in
//	    place.
//
//	??? note "Why?"                    ▎ ▸ Why?            ← closed; ???+ is open
//
// The body is any markdown, indented by four: without this it would be
// drawn as a code block under a line of punctuation.
//
// It is made of parts that exist. The body goes through a sub-renderer and
// comes back behind a bar, as a quote's does (markdownblocks.go). A ??? box
// is a fold with another way of saying where it ends (markdownfold.go): same
// link on its title, same set of toggled lines, so clicking, Tab, find and
// Go back need nothing new.
//
// STRICT, as a fold is: "!!! look at this" in someone's prose is prose. A
// box needs a body under it, or a title in quotes.
//
// GitHub's alerts are boxes too, written as a quote whose first line is the
// kind and nothing else:
//
//	> [!WARNING]                       ▎ Warning
//	> The file is rewritten.           ▎ The file is rewritten.
//
// GitHub knows five kinds and no titles or folds, so that is what is read.
// "> [!NOTE] Title" (Obsidian's form) stays the quote GitHub shows it as.

package editor

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

// mdAdmonitionRe takes a box's first line apart: the mark, the kind (more
// words are style names, for a web page), and the title in its quotes.
var mdAdmonitionRe = regexp.MustCompile(`^ {0,3}(!!!|\?\?\?\+?) ?([\w-]+(?: +[\w-]+)*)?(?: *("(.*)"))?\s*$`)

// mdNote is what kind of attention a box asks for, which is all its colour
// says.
type mdNote uint8

const (
	mdNotePlain mdNote = iota
	mdNoteGood
	mdNoteWarn
	mdNoteBad
)

// mdNoteKinds are the names Material for MkDocs knows. A site may add its
// own, and those are drawn plain.
var mdNoteKinds = map[string]mdNote{
	"note": mdNotePlain, "abstract": mdNotePlain, "summary": mdNotePlain, "tldr": mdNotePlain,
	"info": mdNotePlain, "todo": mdNotePlain, "question": mdNotePlain, "help": mdNotePlain, "faq": mdNotePlain,
	"example": mdNotePlain, "quote": mdNotePlain, "cite": mdNotePlain,
	"tip": mdNoteGood, "hint": mdNoteGood, "success": mdNoteGood, "check": mdNoteGood, "done": mdNoteGood,
	"warning": mdNoteWarn, "caution": mdNoteWarn, "attention": mdNoteWarn, "important": mdNoteWarn,
	"danger": mdNoteBad, "error": mdNoteBad, "bug": mdNoteBad,
	"failure": mdNoteBad, "fail": mdNoteBad, "missing": mdNoteBad,
}

// mdAlertKinds are GitHub's five. Not looked up in mdNoteKinds, where
// "caution" is another word for a warning: here it is the one above it.
var mdAlertKinds = map[string]mdAdmonition{
	"[!NOTE]":      {note: mdNotePlain, title: "Note"},
	"[!TIP]":       {note: mdNoteGood, title: "Tip"},
	"[!IMPORTANT]": {note: mdNoteWarn, title: "Important"},
	"[!WARNING]":   {note: mdNoteWarn, title: "Warning"},
	"[!CAUTION]":   {note: mdNoteBad, title: "Caution"},
}

// mdAlert reads the inside of a quote as an alert, reporting false when it
// is a plain quote. An alert without a text is one: there is nothing to box.
func mdAlert(inner []string) (mdAdmonition, bool) {
	a, ok := mdAlertKinds[strings.ToUpper(strings.TrimSpace(inner[0]))]
	if !ok || strings.TrimSpace(strings.Join(inner[1:], "")) == "" {
		return mdAdmonition{}, false
	}
	return a, true
}

// alert renders the alert whose quote starts at line i and holds inner.
func (r *mdRenderer) alert(i int, a mdAdmonition, inner []string) {
	bar, title := r.noteInk(a.note)
	r.blank()
	r.emitWrapped(i, bar, bar, r.inline(a.title, title))
	r.noteBody(i+1, bar, inner[1:])
	r.blank()
}

// noteInk is a box's bar and the style of its title.
func (r *mdRenderer) noteInk(n mdNote) (bar []mdCell, title tcell.Style) {
	ink := r.pal.notes[n]
	return []mdCell{{r: '▎', st: ink}, {r: ' ', st: r.pal.base}}, ink.Bold(true)
}

// noteBody draws a box's body, whose first line is line i, behind its bar.
func (r *mdRenderer) noteBody(i int, bar []mdCell, body []string) {
	sub := r.sub(body, i, r.width-len(bar))
	sub.depth++
	sub.uncenter(0)
	sub.walk(0) // not run: a "---" in a box is a rule, never front matter
	sub.trimTrailingBlanks()
	r.emitSub(sub, bar, bar)
}

// mdAdmonition is a box's first line, read.
type mdAdmonition struct {
	note   mdNote
	title  string // "" for a box without a title row
	quoted bool   // the title was written out
	known  bool   // the kind is one of mdNoteKinds
	fold   bool   // a ??? box
	open   bool   // ???+, the author's own state
}

// mdAdmonitionLine reads a box's first line.
func mdAdmonitionLine(s string) (mdAdmonition, bool) {
	m := mdAdmonitionRe.FindStringSubmatch(s)
	if m == nil || (m[2] == "" && m[3] == "") {
		return mdAdmonition{}, false
	}
	kind, _, _ := strings.Cut(m[2], " ")
	a := mdAdmonition{quoted: m[3] != "", fold: m[1][0] == '?', open: m[1] == "???+"}
	a.note, a.known = mdNoteKinds[strings.ToLower(kind)]
	// "" asks for no title. A fold has to have one, being what is clicked.
	if a.title = strings.TrimSpace(m[4]); a.title == "" && (a.fold || !a.quoted) {
		if kind == "" {
			kind = "details"
		}
		first, n := utf8.DecodeRuneInString(kind)
		a.title = string(unicode.ToUpper(first)) + kind[n:]
	}
	return a, true
}

// mdAdmonitionStarts reports whether a line ends the paragraph above it. One
// line can't show that a body follows, so it has to look the part.
func mdAdmonitionStarts(s string) bool {
	a, ok := mdAdmonitionLine(s)
	return ok && (a.known || a.quoted)
}

// indentedBody returns the lines that belong to the block opening at line i
// by being indented under it, without their indent, and where the walk goes
// on. Blank lines belong to the body when more of it follows. A box has such
// a body, and a footnote (markdownfootnote.go).
//
// lazy also takes in lines that are not indented but carry straight on from
// the one above, as a paragraph in a note may. A box can't have them: they
// are what tells "!!! note" in prose from a box.
func (r *mdRenderer) indentedBody(i int, lazy bool) (body []string, next int) {
	next = i + 1
	folds := 0 // blocks opened inside the body, whose closing tags are its own
	for j := i + 1; j < len(r.lines); j++ {
		ln := r.lines[j]
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if folds == 0 && r.closesFold(ln) {
			break
		}
		if mdIndentOf(ln) < 4 {
			_, setext := mdSetextRule(ln)
			if carriesOn := next == j && !setext && !r.startsBlock(j); !lazy || !carriesOn {
				break
			}
		}
		switch {
		case mdDetailsRe.MatchString(strings.TrimLeft(ln, " \t")):
			folds++
		case mdFoldCloses(ln) && folds > 0:
			folds--
		}
		for ; next <= j; next++ {
			body = append(body, mdStripIndent(r.lines[next], 4))
		}
	}
	return body, next
}

// admonition renders the box at line i, reporting false when there is none.
// next is where the walk goes on.
func (r *mdRenderer) admonition(i int) (next int, ok bool) {
	a, ok := mdAdmonitionLine(r.lines[i])
	// Bars run out where a quote's do. Text nested deeper stays as written.
	if !ok || r.depth >= mdMaxQuoteDepth {
		return 0, false
	}
	body, next := r.indentedBody(i, false)
	if len(body) == 0 && !a.quoted {
		return 0, false
	}
	bar, title := r.noteInk(a.note)
	line := i + r.srcBase
	r.blank()
	open := true
	switch {
	case a.fold:
		open = a.open != r.toggled[line]
		r.fileFold(i, i+1, next)
		r.foldTitle(i, bar, open, title, r.inline(a.title, title.Underline(true)))
	case a.title != "":
		r.emitWrapped(i, bar, bar, r.inline(a.title, title))
	}
	// The collecting walk reads closed bodies too, as it does a fold's.
	if !open && !r.collect {
		sub := r.sub(body, i+1, r.width-len(bar))
		sub.depth++
		sub.uncenter(0)
		sub.fileOnly(line)
	} else {
		r.noteBody(i+1, bar, body)
	}
	r.blank()
	return next, true
}

// noteStyles are the ink of a box's bar and title by mdNote. These are the
// theme's status colours, never its syntax ones, each lifted by the caller's
// rule until it reads on the page.
func noteStyles(base tcell.Style, plain, good, warn, bad tcell.Color) [4]tcell.Style {
	return [4]tcell.Style{
		mdNotePlain: base.Foreground(plain), mdNoteGood: base.Foreground(good),
		mdNoteWarn: base.Foreground(warn), mdNoteBad: base.Foreground(bad),
	}
}
