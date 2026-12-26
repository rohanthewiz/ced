// =============================================================================
// File: internal/editor/markdowncomment.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdowncomment.go keeps HTML comments out of the preview. Raw HTML is
// otherwise shown as written (markdowninline.go), because hiding it could
// lose something the author meant to be read. A comment is the one piece
// that says of itself it is not: "<!-- Generated from docs/src, do not
// edit -->" is addressed to whoever opens the source, and generators put it
// above the title of every page they write.
//
// Comments come in two sizes, and each is handled where text of that size
// is:
//
//	<!-- one or                 a BLOCK: whole lines, blank ones included,
//	     more lines -->         jumped over by the walk (mdCommentAt)
//
//	## Setup <!-- omit -->      INLINE: skipped by the inline scanner, which
//	                            knows a code span when it sees one
//
// STRICT like the folds and link definitions, for the same reason: a "<!--"
// that is never closed hides nothing. Browsers would drop the rest of the
// page.

package editor

import "strings"

const (
	mdCommentOpen  = "<!--"
	mdCommentClose = "-->"

	// mdMaxCommentLines bounds the search for the closing mark. It has to be
	// bounded by something: in a file of nothing but "<!--" every line would
	// look through all the others.
	mdMaxCommentLines = 1000
)

// mdCommentEnd returns the index just past the comment s starts with, or -1
// when it doesn't close within s. "<!-->" and "<!--->" are whole comments,
// an oddity of HTML the spec repeats: the opening mark's dashes may serve
// the closing one too.
func mdCommentEnd(s string) int {
	for _, short := range []string{"<!-->", "<!--->"} {
		if strings.HasPrefix(s, short) {
			return len(short)
		}
	}
	at := strings.Index(s[len(mdCommentOpen):], mdCommentClose)
	if at < 0 {
		return -1
	}
	return len(mdCommentOpen) + at + len(mdCommentClose)
}

// mdCommentAt reports whether lines[i] starts a comment that has its lines
// to itself, or several in a row, and which line comes after it. With text
// behind the closing mark it is not one: that text is a paragraph, and the
// inline scanner takes the comment out of it.
func mdCommentAt(lines []string, i int) (next int, ok bool) {
	text := strings.TrimSpace(lines[i])
	if mdIndentOf(lines[i]) > 3 || !strings.HasPrefix(text, mdCommentOpen) {
		return 0, false
	}
	for j := i; strings.HasPrefix(text, mdCommentOpen); {
		end := mdCommentEnd(text)
		for end < 0 {
			if j++; j >= len(lines) || j-i > mdMaxCommentLines {
				return 0, false
			}
			if at := strings.Index(lines[j], mdCommentClose); at >= 0 {
				text, end = lines[j], at+len(mdCommentClose)
			}
		}
		if text = strings.TrimSpace(text[end:]); text == "" {
			return j + 1, true
		}
	}
	return 0, false
}

// mdCommentOpens reports whether a line would start such a comment, judged
// from the line alone: what mdStartsBlock needs to end the paragraph above.
// "<!-- x --> and on" does not, or it would cut the sentence in two.
func mdCommentOpens(s string) bool {
	if mdIndentOf(s) > 3 {
		return false
	}
	text := strings.TrimSpace(s)
	if !strings.HasPrefix(text, mdCommentOpen) {
		return false
	}
	for strings.HasPrefix(text, mdCommentOpen) {
		end := mdCommentEnd(text)
		if end < 0 {
			return true
		}
		text = strings.TrimSpace(text[end:])
	}
	return text == ""
}

// inlineComment returns the index just past the comment at rs[i], or 0 when
// there is none. A comment between two spaces takes one of them along, so
// "a <!-- x --> b" reads "a b" as it does in a browser.
func inlineComment(rs []rune, i int) int {
	if !strings.HasPrefix(string(rs[i:min(i+len(mdCommentOpen), len(rs))]), mdCommentOpen) {
		return 0
	}
	rest := string(rs[i:])
	end := mdCommentEnd(rest)
	if end < 0 {
		return 0
	}
	next := i + len([]rune(rest[:end]))
	if next < len(rs) && rs[next] == ' ' && (i == 0 || rs[i-1] == ' ') {
		next++
	}
	return next
}
