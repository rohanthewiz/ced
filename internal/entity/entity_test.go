// =============================================================================
// File: internal/entity/entity_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package entity

import (
	"html"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// TestAt covers the three shapes, what only looks like one, and the characters
// that aren't handed on as they are.
func TestAt(t *testing.T) {
	for ref, want := range map[string]string{
		"&lt;": "<", "&gt;": ">", "&amp;": "&", "&quot;": `"`, "&semi;": ";", "&copy;": "©", "&larr;": "←",
		"&#8212;": "—", "&#x2014;": "—", "&#X2014;": "—", "&#59;": ";", "&#x1F600;": "😀",
		"&#0;": "\ufffd", "&#xD800;": "\ufffd", "&#9999999;": "\ufffd",
		"&#150;":                            "–", // Windows' dash, as browsers read it
		"&fjlig;":                           "fj",
		"&CounterClockwiseContourIntegral;": "∳",

		"&nbsp;": "\u00a0", "&#160;": "\u00a0", "&ensp;": "\u00a0", "&thinsp;": "\u00a0",
		"&emsp;": "\u00a0\u00a0", "&#12288;": "\u00a0\u00a0",
		"&#32;": " ", "&Tab;": " ", "&NewLine;": " ", "&#13;": " ",
		"&zwj;": "", "&zwnj;": "", "&shy;": "", "&#8203;": "", "&#xFE0F;": "", "&#x202E;": "", "&#xE0FFF;": "",
	} {
		if got, n := At(ref + "x;"); n != len(ref) || got != want {
			t.Errorf("At(%q) = %q, %d; want %q", ref, got, n, want)
		}
	}
	for _, s := range []string{
		"", "&", "&;", "&#;", "&#x;", "&lt", "&lt ;", "& lt;", "x&lt;", "&nothing;", "&notit;", "&LTx;",
		"&#12345678;", "&#x1234567;", "&#12a;", "&#xg;", "&é;", "&#27;", "&#x7f;", "&#129;",
		"&" + strings.Repeat("a", 200) + ";",
	} {
		if got, n := At(s); n != 0 {
			t.Errorf("At(%q) = %q, %d; want none", s, got, n)
		}
	}
}

// TestDecode: what is no reference stays, and a result isn't read again.
func TestDecode(t *testing.T) {
	for in, want := range map[string]string{
		"":                         "",
		"plain":                    "plain",
		"a &lt; b &amp;&amp; c":    "a < b && c",
		"&amp;lt;":                 "&lt;",
		"x?a=1&amp;b=2&copy=3&c;d": "x?a=1&b=2&copy=3&c;d",
		"R&D&":                     "R&D&",
		"&&lt;&":                   "&<&",
		"日本&middot;語":              "日本·語",
	} {
		if got := Decode(in); got != want {
			t.Errorf("Decode(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestMaxLen: the bound cuts no name off. The table can't be listed from here; this
// is its longest name as of Go 1.26, and HTML's list of names is closed.
func TestMaxLen(t *testing.T) {
	const longest = "&CounterClockwiseContourIntegral;"
	if html.UnescapeString(longest) == longest {
		t.Fatalf("%s is no reference", longest)
	}
	if _, n := At(longest); n != len(longest) || MaxLen != len(longest) {
		t.Errorf("read %d of %d, MaxLen %d", n, len(longest), MaxLen)
	}
}

// FuzzAt: a reference is short ASCII from '&' to ';', and nothing a terminal
// would act on comes out of one.
func FuzzAt(f *testing.F) {
	for _, s := range []string{"&lt;", "&#x1b;", "&#8203;", "&notit;", "&#9;x", "&&amp;", "&\xff;"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		text, n := At(s)
		if n == 0 {
			if text != "" {
				t.Fatalf("At(%q) = %q for no reference", s, text)
			}
			return
		}
		if n > MaxLen || s[0] != '&' || s[n-1] != ';' || strings.IndexFunc(s[:n], func(r rune) bool { return r >= utf8.RuneSelf }) >= 0 {
			t.Fatalf("At(%q) took %d", s, n)
		}
		if !utf8.ValidString(text) || strings.IndexFunc(text, unicode.IsControl) >= 0 {
			t.Fatalf("At(%q) = %q", s, text)
		}
		if Decode(s[:n]) != text {
			t.Fatalf("Decode(%q) = %q, At says %q", s[:n], Decode(s[:n]), text)
		}
	})
}
