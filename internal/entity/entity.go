// =============================================================================
// File: internal/entity/entity.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package entity reads HTML's character references, "&nbsp;", "&lt;" and
// "&#8212;", in text that is on its way to a terminal: a markdown page, a
// chapter's title, a label in a diagram.
//
// The table of names is the standard library's (html.UnescapeString). What it
// can't be asked is whether there IS a reference: it goes by HTML's rules, where
// "&copy" needs no semicolon and "&notit;" is "¬it;". Markdown takes a whole
// one or none, so "?a=1&copy=2" in a link stays the address it is. The shapes
// are CommonMark's:
//
//	&name;      a name in the table
//	&#8212;     1 to 7 digits
//	&#x2014;    1 to 6 hex digits
//
// And some characters are no use in a terminal cell, so they are not handed on
// as they are:
//
//	a control character    not a reference: "&#27;" stays as written, since the
//	                       terminal would act on the character
//	a tab, a line's end    a space, which is what HTML shows for one
//	&ensp; &thinsp; …      a no-break space, or two for those that are as wide as
//	                       a Chinese character. People write them to indent and
//	                       to keep things apart, and an ordinary space at a line's
//	                       start is dropped
//	&zwj; &shy; …          nothing. They can't be seen, and ced would give each a
//	                       blank cell of its own
//
// An HTML tag's attributes are another matter, and are left to the standard
// library: HTML's rules do apply there.
package entity

import (
	"html"
	"strings"
	"unicode"
)

// MaxLen is the length of the longest reference, the name of an integral sign.
const MaxLen = len("&CounterClockwiseContourIntegral;")

// NoBreakSpace is what &nbsp; stands for, U+00A0.
const NoBreakSpace = '\u00a0'

// At reads the reference s begins with: the text to show for it, which may be
// none at all, and its length. n is 0 when s doesn't begin with one. Whatever has
// one is ASCII, so n counts bytes and characters alike.
func At(s string) (text string, n int) {
	if len(s) < len("&lt;") || s[0] != '&' {
		return "", 0
	}
	n = 1 + strings.IndexByte(s[:min(len(s), MaxLen)], ';')
	if n == 0 || !wellFormed(s[1:n-1]) {
		return "", 0
	}
	ref := s[:n]
	text = html.UnescapeString(ref)
	// A name that only starts like one in the table comes back with its tail.
	if text == ref || strings.HasSuffix(text, ";") && text != ";" {
		return "", 0
	}
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == '\f':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			return "", 0
		case r == '\u2001' || r == '\u2003' || r == '\u3000': // an em wide
			b.WriteRune(NoBreakSpace)
			b.WriteRune(NoBreakSpace)
		case r != ' ' && unicode.IsSpace(r):
			b.WriteRune(NoBreakSpace)
		case unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point):
		default:
			b.WriteRune(r)
		}
	}
	return b.String(), n
}

// wellFormed reports whether ref, the part between the '&' and the ';', has one
// of the three shapes.
func wellFormed(ref string) bool {
	digits, isDigit, most := ref, isAlnum, len(ref)
	if num, ok := strings.CutPrefix(ref, "#"); ok {
		digits, isDigit, most = num, isDecimal, 7
		if num != "" && num[0]|0x20 == 'x' {
			digits, isDigit, most = num[1:], isHex, 6
		}
	}
	if digits == "" || len(digits) > most {
		return false
	}
	for i := 0; i < len(digits); i++ {
		if !isDigit(digits[i]) {
			return false
		}
	}
	return true
}

// isDecimal, isHex and isAlnum are what the three shapes are made of.
func isDecimal(c byte) bool { return c >= '0' && c <= '9' }
func isHex(c byte) bool     { return isDecimal(c) || c|0x20 >= 'a' && c|0x20 <= 'f' }
func isAlnum(c byte) bool   { return isDecimal(c) || c|0x20 >= 'a' && c|0x20 <= 'z' }

// Decode puts the text for every reference in s in its place, and changes
// nothing else.
func Decode(s string) string {
	i := strings.IndexByte(s, '&')
	if i < 0 {
		return s
	}
	var b strings.Builder
	for ; i >= 0; i = strings.IndexByte(s, '&') {
		b.WriteString(s[:i])
		s = s[i:]
		text, n := At(s)
		if n == 0 {
			text, n = "&", 1
		}
		b.WriteString(text)
		s = s[n:]
	}
	b.WriteString(s)
	return b.String()
}
