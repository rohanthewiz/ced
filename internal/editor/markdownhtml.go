// =============================================================================
// File: internal/editor/markdownhtml.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownhtml.go draws the HTML tags that markdown has a twin for. Raw HTML is
// otherwise shown as written (markdowninline.go), because hiding it could lose
// something the author meant to be read. Nothing is lost here: the page says with
// a heading, a line break or bold what the tag said, as it would have for the
// markdown the author couldn't use between two centring tags.
//
//	<h1 align="center">Ced</h1>          # Ced
//	<br>                                 two spaces at the end of a line
//	<b> <strong>   <i> <em>              **bold**   *italic*
//	<s> <del> <strike>                   ~~struck~~
//	<code> <kbd> <samp> <tt>             `code`
//	<hr>                                 ---
//	<picture>…<img …></picture>          ![alt](src)
//
// The two that have a line to themselves, headings and rules, are blocks. The
// others are inline and are read by the inline scanner, so they work in a table,
// a list and a link's label alike.
//
// A heading tag where no block can be, inside a link or in a list item, is bold on
// a line of its own: <a href="x"><h1>Ced</h1></a> is one link, and stays one.
//
// Attributes are ignored, but for an id, which stays as an anchor: on these tags
// they say how a web page should look.
//
// STRICT, as a fold is (markdownfold.go): only a whole pair counts, with something
// in it. "Vec<i>" in a sentence and a <picture> holding anything unexpected are
// drawn as written. So are tags without a twin, <sup> among them: x<sup>2</sup>
// without its tags is another number.

package editor

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// mdMaxHeadingLines bounds how far down a heading may close. One with a logo of
// three sources and a line of text in it takes ten.
const mdMaxHeadingLines = 20

var (
	// mdHeadingEndRe is a heading's closing tag.
	mdHeadingEndRe = regexp.MustCompile(`(?i)</h([1-6])\s*>`)

	// mdRuleTagRe is a line with a rule on it and nothing else.
	mdRuleTagRe = regexp.MustCompile(`(?i)^<hr(?:\s[^<>]*)?/?>$`)

	// mdSchemeRe is the condition a <source> for dark or light pages has.
	mdSchemeRe = regexp.MustCompile(`(?i)^\s*\(\s*prefers-color-scheme\s*:\s*(dark|light)\s*\)\s*$`)
)

// ---------------------------------------------------------------------
// Blocks
// ---------------------------------------------------------------------

// mdHeadingTag reads the <h1> … <h6> a line begins with: its level, the tag as
// written and what follows it.
func mdHeadingTag(s string) (level int, tag, rest string, ok bool) {
	t := strings.TrimLeft(s, " \t")
	// Asked of every line of a paragraph, so the cheap question comes first.
	if len(t) < len("<h1>") || t[0] != '<' || t[1]|0x20 != 'h' || t[2] < '1' || t[2] > '6' || mdIndentOf(s) > 3 {
		return 0, "", "", false
	}
	m := mdHTMLTagRe.FindStringSubmatch(t[:min(mdMaxTagLen, len(t))])
	if m == nil || len(m[1]) != len("h1") || strings.HasSuffix(m[0], "/>") {
		return 0, "", "", false
	}
	return int(t[2] - '0'), m[0], t[len(m[0]):], true
}

// htmlHeading renders the heading whose tag begins line i, reporting false when
// there is none. next is where the walk goes on.
//
// It may be over several lines, as one with a logo in it usually is. Paragraphs in
// there each start a line of it, whether a blank line parts them or centring tags
// did (markdowncenter.go). Any other block means it isn't the simple thing this is
// for.
func (r *mdRenderer) htmlHeading(i int) (next int, ok bool) {
	level, tag, ln, ok := mdHeadingTag(r.lines[i])
	if !ok {
		return 0, false
	}
	var body strings.Builder
	sep := byte(' ')
	for j := i; j < min(len(r.lines), i+mdMaxHeadingLines); j++ {
		if j > i {
			if ln = r.lines[j]; mdStartsBlock(ln) {
				return 0, false
			}
			if r.breaks[j+r.srcBase] || strings.TrimSpace(ln) == "" {
				sep = '\n'
			}
		}
		text := ln
		end := mdHeadingEndRe.FindStringSubmatchIndex(ln)
		if end != nil {
			text = ln[:end[0]]
		}
		if text = strings.TrimSpace(text); text != "" {
			if body.Len() > 0 {
				body.WriteByte(sep)
			}
			body.WriteString(text)
			sep = ' '
		}
		if end == nil {
			continue
		}
		if int(ln[end[2]]-'0') != level || strings.TrimSpace(ln[end[1]:]) != "" || body.Len() == 0 {
			return 0, false
		}
		if t, ok := parseHTMLTag([]rune(tag), 0); ok {
			r.pending = append(r.pending, t.names...)
		}
		r.heading(i, level, body.String())
		return j + 1, true
	}
	return 0, false
}

// mdLinkStaysOpen reports whether an <a> is open after line ln of a paragraph,
// given whether one was before it. A heading tag in a link can't end the paragraph
// the link is in, or neither half of it would be a link.
func mdLinkStaysOpen(ln string, open bool) bool {
	if !strings.Contains(ln, "<") {
		return open
	}
	ln = strings.ToLower(ln)
	begins, ends := strings.LastIndex(ln, "<a "), strings.LastIndex(ln, "</a>")
	return begins > ends || open && ends < 0
}

// ---------------------------------------------------------------------
// Inline
// ---------------------------------------------------------------------

// mdTagStyle is how the text in a pair of tags is drawn, on top of the style
// around it, and false for a tag that isn't about that.
func mdTagStyle(name string, base tcell.Style, p mdPalette) (tcell.Style, bool) {
	switch name {
	case "b", "strong":
		return base.Bold(true), true
	case "i", "em":
		return base.Italic(true), true
	case "s", "del", "strike":
		return base.StrikeThrough(true), true
	case "code", "kbd", "samp", "tt":
		return p.inline, true
	}
	return base.Bold(true), mdIsHeadingName(name)
}

// mdIsHeadingName reports whether an element is h1 … h6.
func mdIsHeadingName(name string) bool {
	return len(name) == len("h1") && name[0] == 'h' && name[1] >= '1' && name[1] <= '6'
}

// tagAt reports whether the tag name, "b" or "/b", is at rs[i].
func tagAt(rs []rune, i int, name string) bool {
	if i >= len(rs) || rs[i] != '<' {
		return false
	}
	i++
	for _, want := range name {
		if i >= len(rs) || unicode.ToLower(rs[i]) != want {
			return false
		}
		i++
	}
	return i < len(rs) && (rs[i] == '>' || name[0] != '/' && (rs[i] == '/' || unicode.IsSpace(rs[i])))
}

// tagClose finds the closing tag of the element whose opening tag stops at from,
// or -1. It takes up mdTagEndLen(name) runes.
//
// Tags in code spans don't count. Nor is one taken from beyond the next opening
// tag of the same name: none of these elements goes into itself, old documents
// leave anchors unclosed, and a line of nothing but opening tags takes no longer
// than any other.
func tagClose(rs []rune, from int, name string) int {
	for j := from; j < len(rs); j++ {
		switch rs[j] {
		case '\\':
			j++
		case '`':
			run := runLen(rs, j, '`')
			if end := findRun(rs, j+run, '`', run); end >= 0 {
				j = end
			}
			j += run - 1
		case '<':
			if tagAt(rs, j, "/"+name) {
				return j
			}
			if tagAt(rs, j, name) {
				return -1
			}
		}
	}
	return -1
}

// mdTagEndLen is the length of an element's closing tag.
func mdTagEndLen(name string) int { return len("</>") + len(name) }

// mdPictureAt reads what is left of a <picture> whose opening tag stops at from:
// any number of sources and one image, which is the one to draw.
//
// A source for dark or light pages takes the image's place when this page is one,
// the first that fits, as in a browser. It is what authors use the element for: a
// black logo on this page's dark background can't be seen. Sources that ask for
// anything else, a width or a file type, ask about a browser.
func mdPictureAt(rs []rune, from int, dark bool) (img mdHTMLTag, next int, ok bool) {
	src := ""
	for j := from; ; {
		for j < len(rs) && unicode.IsSpace(rs[j]) {
			j++
		}
		if tagAt(rs, j, "/picture") {
			if src != "" {
				img.src = src
			}
			return img, j + mdTagEndLen("picture"), img.name != ""
		}
		tag, ok := parseHTMLTag(rs, j)
		switch {
		case ok && tag.name == "source":
			if src == "" && (dark && tag.scheme == "dark" || !dark && tag.scheme == "light") {
				src = tag.src
			}
		case ok && tag.name == "img" && tag.src != "" && img.name == "":
			img = tag
		default:
			return mdHTMLTag{}, 0, false
		}
		j = tag.next
	}
}

// mdFirstOfSet is the first image of a srcset, "a.png 1x, b.png 2x".
func mdFirstOfSet(set string) string {
	if f := strings.Fields(set); len(f) > 0 {
		return strings.TrimRight(f[0], ",")
	}
	return ""
}

// darkPage reports whether text of a palette is drawn on a dark background.
func (p mdPalette) darkPage() bool {
	_, bg, _ := p.base.Decompose()
	return theme.RelLuminance(bg) < 0.5
}
