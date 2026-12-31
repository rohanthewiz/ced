// =============================================================================
// File: internal/editor/markdowninline.go
// Author: Rohan Allison
// Created: 2026-09-09
// Copyright: 2026 Cloudmanic, LLC. All rights reserved.
// =============================================================================

// markdowninline.go is the inline half of the markdown viewer: one line
// of markdown text in, a list of styled spans out. Block structure is
// markdownblocks.go's problem; everything here happens INSIDE a
// paragraph, a heading, a list item or a table cell.
//
// It is a hand-written scanner rather than a parser generator or a
// dependency, for the reason the frontmatter parser in internal/skills
// gives: the whole surface is a dozen delimiters, and the promise is one
// static binary with no CGO. A CommonMark library would bring a document
// model this viewer has no use for — it never round-trips, never emits
// HTML, and answers exactly one question per rune, "what color".
//
// Where it deliberately diverges from the spec:
//
//   - Emphasis is matched by SCANNING FORWARD for a closing delimiter on
//     the same line, not by CommonMark's left/right-flanking run
//     algorithm. On real prose the two agree; on a line of stray
//     asterisks the spec is righter and this is cheaper, and the cost of
//     being wrong is a few cells of italic.
//   - A link renders its TEXT, not its URL: repeating every href inline
//     would double the length of a link-dense document. The destination
//     rides on the span instead (markdownlinks.go), so the app can follow
//     it on a click and show it on hover. Autolinks and bare URLs are
//     their own text, so those are not hidden.
//   - Raw HTML is passed through as literal text. Hiding it would lose
//     content the author wrote; rendering it would need an HTML parser,
//     which is the dependency this file exists to avoid. The exceptions
//     lose nothing by it: <a href="x">text</a> is drawn as the link it is
//     and <img src="x" alt="text"> as the image, <a name="x"> becomes a "#x"
//     target and disappears (all markdownlinks.go), tags that markdown has a
//     twin for are drawn as that (markdownhtml.go), and comments
//     (markdowncomment.go) and the pair of tags that centres something
//     (markdowncenter.go) disappear.
//
// A '\n' in the text is a line break the author asked for, which mdJoinLines
// and <br> put there and wrapCells acts on. The ends of source lines never get
// here: they are spaces by then.
//
// A character reference, "&lt;" or "&nbsp;" (internal/entity), is the character
// it names and never markup: "&#42;a&#42;" is an a between two asterisks. That is
// so everywhere but in code, a link's destination included. In a <code> pair it
// holds as well, there being no other way to write a '<' there.

package editor

import (
	"strings"

	"unicode"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/entity"
)

// parseInline turns one line of markdown into styled spans, starting
// from base. refs are the document's link definitions, nil without a
// document. depth bounds the recursion emphasis nesting can cause.
func parseInline(s string, base tcell.Style, p mdPalette, refs mdRefs, depth int) []mdSpan {
	var out []mdSpan
	var lit strings.Builder

	// flush moves whatever plain text has accumulated into a span. Every
	// branch below calls it before emitting its own span, which is what
	// keeps the output in source order.
	flush := func() {
		if lit.Len() > 0 {
			out = append(out, mdSpan{text: lit.String(), style: base})
			lit.Reset()
		}
	}
	emit := func(spans []mdSpan) {
		flush()
		out = append(out, spans...)
	}

	rs := []rune(s)
	for i := 0; i < len(rs); {
		r := rs[i]

		// A backslash escapes the next punctuation rune. Checked first,
		// so "\*not em\*" is literal asterisks and nothing below sees a
		// delimiter at all.
		if r == '\\' && i+1 < len(rs) && isMDPunct(rs[i+1]) {
			lit.WriteRune(rs[i+1])
			i += 2
			continue
		}

		if r == '&' {
			if text, n := entityAt(rs, i); n > 0 {
				lit.WriteString(text)
				i += n
				continue
			}
		}

		// Code spans win over every other delimiter, per the spec and
		// for the obvious practical reason: "`**`" is a literal pair of
		// asterisks, and a reader looking at a document ABOUT markdown
		// is the person most likely to notice if it isn't.
		if r == '`' {
			run := runLen(rs, i, '`')
			if end := findRun(rs, i+run, '`', run); end >= 0 {
				body := strings.TrimSpace(strings.ReplaceAll(string(rs[i+run:end]), "\n", " "))
				emit([]mdSpan{{text: body, style: p.inline}})
				i = end + run
				continue
			}
		}

		// An image is a link with a bang, and has to be tested first or
		// the '[' branch would claim it and leave a stray '!' behind.
		if r == '!' && i+1 < len(rs) && rs[i+1] == '[' {
			if alt, dest, next, ok := mdLinkAt(rs, i+1, refs); ok {
				emit(mdImageSpans(mdUnescape(alt), dest, p))
				i = next
				continue
			}
		}

		if r == '[' {
			if text, dest, next, ok := mdLinkAt(rs, i, refs); ok {
				// The label is parsed as inline too — "[**bold** link]"
				// is ordinary — but forced onto the link style, so a
				// link always reads as one whatever it contains.
				emit(withLink(parseNested(text, p.link, p, refs, depth), dest))
				i = next
				continue
			}
			// After the links, as "[^1](x)" is one.
			if label, dest, next, ok := mdNoteRefAt(rs, i, refs); ok {
				emit(mdNoteSpans(label, dest, p))
				i = next
				continue
			}
		}

		// <https://example.com> — the text IS the URL, so nothing is
		// hidden by rendering it.
		if r == '<' {
			if next := inlineComment(rs, i); next > 0 {
				i = next
				continue
			}
			if end := indexRuneFrom(rs, i+1, '>'); end >= 0 {
				body := string(rs[i+1 : end])
				if isMDAutolink(body) {
					url := entity.Decode(body)
					emit([]mdSpan{{text: url, style: p.link, link: url}})
					i = end + 1
					continue
				}
			}
			if tag, ok := parseHTMLTag(rs, i); ok {
				for _, name := range tag.names {
					emit([]mdSpan{{anchor: name}})
				}
				if tag.href != "" {
					// Only a whole one, with something in it to click.
					// Dropping the tags of any other would lose the
					// destination and say nothing.
					if end := tagClose(rs, tag.next, "a"); end >= 0 && strings.TrimSpace(string(rs[tag.next:end])) != "" {
						emit(withLink(parseNested(string(rs[tag.next:end]), p.link, p, refs, depth), tag.href))
						i = end + mdTagEndLen("a")
						continue
					}
				}
				if tag.name == "img" && tag.src != "" {
					emit(mdImageSpans(tag.alt, tag.src, p))
					i = tag.next
					continue
				}
				if tag.anchor {
					i = tag.next
					if end := tagClose(rs, tag.next, "a"); end >= 0 {
						emit(parseNested(string(rs[tag.next:end]), base, p, refs, depth))
						i = end + mdTagEndLen("a")
					}
					continue
				}
				if tag.name == "br" {
					lit.WriteByte('\n')
					i = tag.next
					continue
				}
				if tag.name == "picture" {
					if img, next, ok := mdPictureAt(rs, tag.next, p.darkPage()); ok {
						emit(mdImageSpans(img.alt, img.src, p))
						i = next
						continue
					}
				}
				if st, ok := mdTagStyle(tag.name, base, p); ok && rs[tag.next-2] != '/' {
					if end := tagClose(rs, tag.next, tag.name); end >= 0 && strings.TrimSpace(string(rs[tag.next:end])) != "" {
						if mdIsHeadingName(tag.name) {
							lit.WriteByte('\n') // a line of its own
						}
						emit(parseNested(string(rs[tag.next:end]), st, p, refs, depth))
						if mdIsHeadingName(tag.name) {
							lit.WriteByte('\n')
						}
						i = end + mdTagEndLen(tag.name)
						continue
					}
				}
				// Any other tag is shown, so its '<' falls through to be
				// read as the literal text it always was.
			}
		}

		// A bare URL, the form people actually paste. Only at a word
		// boundary, or "see:https://" style text would light up mid-word.
		if (r == 'h' || r == 'H') && (i == 0 || isMDBoundary(rs[i-1])) {
			if n := bareURLLen(rs, i); n > 0 {
				url := entity.Decode(string(rs[i : i+n]))
				emit([]mdSpan{{text: url, style: p.link, link: url}})
				i += n
				continue
			}
		}

		if r == '~' && runLen(rs, i, '~') >= 2 {
			if end := findRun(rs, i+2, '~', 2); end >= 0 {
				emit(parseNested(string(rs[i+2:end]), base.StrikeThrough(true), p, refs, depth))
				i = end + 2
				continue
			}
		}

		if r == '*' || r == '_' {
			run := runLen(rs, i, r)
			// An intraword underscore is not emphasis — snake_case_names
			// are far more common in a code-adjacent document than
			// mid-word italics, and treating them as delimiters is the
			// single most visible way this renderer could be wrong.
			if r == '_' && i > 0 && !isMDBoundary(rs[i-1]) {
				lit.WriteRune(r)
				i++
				continue
			}
			// Three is bold+italic, two bold, one italic. Longer runs
			// fall back to the top of that ladder rather than being
			// treated as literal, which is what a decorative "*****"
			// separator would otherwise become.
			want := run
			if want > 3 {
				want = 3
			}
			for ; want >= 1; want-- {
				end := findRun(rs, i+want, r, want)
				if end < 0 {
					continue
				}
				st := base
				switch want {
				case 3:
					st = st.Bold(true).Italic(true)
				case 2:
					st = st.Bold(true)
				default:
					st = st.Italic(true)
				}
				emit(parseNested(string(rs[i+want:end]), st, p, refs, depth))
				i = end + want
				break
			}
			if want >= 1 {
				continue
			}
		}

		lit.WriteRune(r)
		i++
	}
	flush()
	return out
}

// mdImageSpans is what an image puts into the text it stands in, whichever
// way it was written: ![alt](dest) or <img src="dest" alt="alt">.
//
// ▣ marks it as a thing that is not here: the terminal may not be able to
// show the image and the file may not even be local, so saying so is more
// honest than printing the alt text alone as if it were prose. It is a link
// to the image, which is how the reader gets to its tab (N-183). In a link,
// "[![alt](a)](b)", the outer one wins, withLink's rule. Where the image can
// be shown it goes below the text, and this is its caption
// (markdownpicture.go).
func mdImageSpans(alt, dest string, p mdPalette) []mdSpan {
	label := strings.TrimSpace(strings.ReplaceAll(alt, "\n", " "))
	if label == "" {
		label = "image"
	}
	return withLink([]mdSpan{{text: "▣ " + label, style: p.image, image: dest}}, dest)
}

// MarkdownInlineText renders one line of markdown to the plain text a
// reader would see: escapes resolved, code-span and emphasis delimiters
// dropped, links reduced to their text. It is parseInline with the
// styles thrown away, so it exists for callers that draw markdown into
// a plain text box (the LSP hover tooltip) and should agree with the
// preview on every rune without keeping a second scanner in step.
//
// A <br> in it is a "\n" in the result, and a no-break space an ordinary one:
// servers write "&nbsp;" to indent, which the box does with spaces.
//
// It does not know about blocks: a list marker, heading marker or
// indentation passes through as the literal text it is.
func MarkdownInlineText(s string) string {
	var b strings.Builder
	for _, sp := range parseInline(s, tcell.StyleDefault, mdPalette{}, nil, 0) {
		b.WriteString(sp.text)
	}
	return strings.ReplaceAll(b.String(), string(entity.NoBreakSpace), " ")
}

// MarkdownLinkOnly reports whether s, trimmed, is exactly one inline
// link "[text](dest)" and nothing else, returning both halves. A line
// that is only a link is the one case where the destination IS the
// content — a "see the docs" footer — and a caller rendering to plain
// text may want to show the URL there rather than the label.
func MarkdownLinkOnly(s string) (text, dest string, ok bool) {
	rs := []rune(strings.TrimSpace(s))
	text, dest, next, ok := parseLinkAt(rs, 0)
	if !ok || next != len(rs) {
		return "", "", false
	}
	return text, mdLinkDest(dest), true
}

// parseNested recurses into the text inside a delimiter pair (emphasis, a
// link's label), or gives up and emits it flat once the depth bound is
// reached.
func parseNested(body string, st tcell.Style, p mdPalette, refs mdRefs, depth int) []mdSpan {
	if depth >= mdMaxInlineDepth {
		return []mdSpan{{text: body, style: st}}
	}
	return parseInline(body, st, p, refs, depth+1)
}

// parseLinkAt reads "[text](dest)" starting at the '[' in rs[i], and
// reports the label, the destination, and the index just past the
// closing paren. A reference-style link ("[text][ref]") is NOT matched
// here: that takes the document's definitions, which mdLinkAt adds and
// MarkdownLinkOnly, with a single line in hand, does without.
func parseLinkAt(rs []rune, i int) (text, dest string, next int, ok bool) {
	close := closingBracket(rs, i)
	if close < 0 || close+1 >= len(rs) || rs[close+1] != '(' {
		return "", "", 0, false
	}
	pdepth := 0
	end := -1
	for j := close + 1; j < len(rs); j++ {
		switch rs[j] {
		case '\\':
			j++
		case '(':
			pdepth++
		case ')':
			pdepth--
			if pdepth == 0 {
				end = j
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return "", "", 0, false
	}
	return string(rs[i+1 : close]), string(rs[close+2 : end]), end + 1, true
}

// closingBracket returns the index of the ']' that pairs with the '[' at
// rs[i], or -1. Nesting is tracked, so "[see [1]](x)" resolves to the
// outer pair.
func closingBracket(rs []rune, i int) int {
	if i >= len(rs) || rs[i] != '[' {
		return -1
	}
	depth := 0
	for j := i; j < len(rs); j++ {
		switch rs[j] {
		case '\\':
			j++
		case '[':
			depth++
		case ']':
			if depth--; depth == 0 {
				return j
			}
		}
	}
	return -1
}

// entityAt reads the character reference at rs[i]: the text it stands for, which
// may be none, and its length. n is 0 when there is none.
func entityAt(rs []rune, i int) (text string, n int) {
	if rs[i] != '&' {
		return "", 0
	}
	return entity.At(string(rs[i:min(i+entity.MaxLen, len(rs))]))
}

// runLen counts how many consecutive copies of r start at rs[i].
func runLen(rs []rune, i int, r rune) int {
	n := 0
	for i+n < len(rs) && rs[i+n] == r {
		n++
	}
	return n
}

// findRun locates the start of the next run of EXACTLY n copies of r at
// or after index from, skipping backslash-escaped runes. "Exactly" is
// what stops the closing "**" of a bold span being found inside a
// literal "***" further down the line.
func findRun(rs []rune, from int, r rune, n int) int {
	for j := from; j+n <= len(rs); j++ {
		if rs[j] == '\\' {
			j++
			continue
		}
		if rs[j] != r {
			continue
		}
		if runLen(rs, j, r) != n {
			// Skip the whole run, not one rune of it, or a "***" would
			// be re-examined at each of its three offsets.
			j += runLen(rs, j, r) - 1
			continue
		}
		if j == from {
			// An empty span ("**" immediately followed by "**") is not
			// emphasis; keep looking.
			continue
		}
		return j
	}
	return -1
}

// indexRuneFrom is strings.IndexRune over a rune slice, from an offset.
func indexRuneFrom(rs []rune, from int, r rune) int {
	for j := from; j < len(rs); j++ {
		if rs[j] == r {
			return j
		}
	}
	return -1
}

// isMDPunct reports whether r is a rune markdown lets a backslash
// escape. Deliberately the ASCII punctuation set the spec names rather
// than unicode.IsPunct: escaping a Unicode dash is not a thing markdown
// does, and treating it as one would eat the backslash.
func isMDPunct(r rune) bool {
	return strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", r)
}

// isMDBoundary reports whether r ends a word — used to keep underscores
// inside identifiers from opening emphasis, and to keep a bare URL from
// being recognised mid-word.
func isMDBoundary(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || strings.ContainsRune("([{<\"'*_~-,;:!?", r)
}

// isMDAutolink reports whether the body of a <…> is a URL rather than an
// HTML tag. Scheme-prefixed only, so "<div>" stays literal text.
func isMDAutolink(s string) bool {
	low := strings.ToLower(s)
	return strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") ||
		strings.HasPrefix(low, "mailto:") || strings.HasPrefix(low, "ftp://")
}

// bareURLLen reports the length in runes of an unmarked http(s) URL
// starting at rs[i], or 0 if there isn't one. Trailing punctuation is
// excluded so "see https://x.com." doesn't underline the sentence's
// full stop.
//
// A character reference counts as what it stands for, so "&amp;" is part of the
// URL and "&nbsp;" and "&gt;" end it. At the end it isn't part of it either,
// GitHub's rule: it is the "&copy;" after an address, not in it.
func bareURLLen(rs []rune, i int) int {
	low := strings.ToLower(string(rs[i:min(i+8, len(rs))]))
	var n int
	switch {
	case strings.HasPrefix(low, "https://"):
		n = 8
	case strings.HasPrefix(low, "http://"):
		n = 7
	default:
		return 0
	}
	for i+n < len(rs) && !isMDURLEnd(rs[i+n]) {
		if text, k := entityAt(rs, i+n); k > 0 {
			if c, _ := utf8.DecodeRuneInString(text); text == "" || isMDURLEnd(c) || unicode.IsSpace(c) {
				break
			}
			n += k
			continue
		}
		n++
	}
	for n > 0 && strings.ContainsRune(".,;:!?)]}'\"", rs[i+n-1]) {
		n -= max(1, entityBefore(rs[i:i+n]))
	}
	if n <= 8 {
		return 0
	}
	return n
}

// entityBefore is the length of the character reference rs ends with, or 0.
func entityBefore(rs []rune) int {
	if len(rs) == 0 || rs[len(rs)-1] != ';' {
		return 0
	}
	for k := 2; k <= min(len(rs), entity.MaxLen); k++ {
		if rs[len(rs)-k] == '&' {
			if _, n := entityAt(rs, len(rs)-k); n == k {
				return k
			}
			return 0
		}
	}
	return 0
}

// isMDURLEnd reports whether r terminates a bare URL.
func isMDURLEnd(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '<' || r == '>' || r == '`' || r == '"'
}
