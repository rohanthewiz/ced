// =============================================================================
// File: internal/format/jsonexplain_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-09-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package format

import (
	"strings"
	"testing"
)

// TestExplainJSON_PointsAtTheMistake walks the shapes people actually
// type and pins, for each, both halves of the answer: the message names
// the mistake, and the mark lands on the character to fix — which for a
// trailing or missing comma is NOT the one the parser rejected.
func TestExplainJSON_PointsAtTheMistake(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		line, col int    // zero-based, runes
		want      string // substring of the message
	}{
		{"trailing comma in array", `{"tags": ["a", "b",]}`, 0, 18, "trailing comma"},
		{"trailing comma in object", "{\n  \"a\": 1,\n}\n", 1, 8, "trailing comma"},
		{"missing comma between members", "{\n  \"a\": 1\n  \"b\": 2\n}\n", 1, 7, "missing ','"},
		{"missing comma in array", `[1 2]`, 0, 1, "missing ','"},
		{"line comment", "{\n  // note\n  \"a\": 1\n}", 1, 2, "comments"},
		{"single-quoted string", `{"a": 'x'}`, 0, 6, "double quotes"},
		{"single-quoted key", `{'a': 1}`, 0, 1, "keys need double quotes"},
		{"unquoted key", `{a: 1}`, 0, 1, "keys must be in double quotes"},
		{"unquoted word", `{"a": NaN}`, 0, 6, "unquoted word"},
		{"missing colon", `{"a" 1}`, 0, 5, "missing ':'"},
		{"mismatched closer", "{\n  \"a\": [1, 2}\n", 1, 12, "opened on line 2"},
		{"double comma", `[1,,2]`, 0, 3, "extra ','"},
		{"text after document", `{} x`, 0, 3, "extra text"},
		{"stray closer after document", `{}}`, 0, 2, "no matching opener"},
		{"line break in string", "{\"a\": \"abc\n\"}", 0, 9, "line break inside a string"},
		{"bad escape", `{"a": "\q"}`, 0, 8, "unknown escape"},
		{"bad escape, not ASCII", `["\\é", "\é"]`, 0, 10, `unknown escape '\é'`},
		{"bad hex digit", `{"a\\u": "\u12G4"}`, 0, 14, "four hex digits"},
		{"hex digits cut short", `["\u12"]`, 0, 6, "four hex digits"},
		{"escaped line break", "[\"ab\\\n\"]", 0, 4, "line break inside a string"},
	}
	for _, c := range cases {
		got := Validate("/proj/data.json", []byte(c.src))
		if len(got) != 1 {
			t.Errorf("%s: Validate = %v, want one problem", c.name, got)
			continue
		}
		p := got[0]
		if p.Line != c.line || p.Col != c.col {
			t.Errorf("%s: at line %d col %d, want line %d col %d", c.name, p.Line, p.Col, c.line, c.col)
		}
		if !strings.Contains(p.Message, c.want) {
			t.Errorf("%s: message %q, want it to contain %q", c.name, p.Message, c.want)
		}
	}
}

// TestExplainJSON_BothWordings pins the errors Go 1.27 words, and places,
// differently from 1.26: the reader gets the same answer from either.
func TestExplainJSON_BothWordings(t *testing.T) {
	for _, c := range []struct {
		src      string
		old, new string // the parser's text
		oldOff   int    // the parser's offset
		newOff   int
		at       int
		want     string
	}{
		{"\"ab\n\"", `invalid character '\n' in string literal`, `invalid character '\n' in string`, 4, 4, 2, "line break inside a string"},
		{"\"a\tb\"", `invalid character '\t' in string literal`, `invalid character '\t' in string`, 3, 3, 2, "raw tab"},
		{`"\q"`, `invalid character 'q' in string escape code`, "invalid escape sequence `\\q` in string", 3, 3, 2, "unknown escape '\\q'"},
		{`"ab\u12G4"`, `invalid character 'G' in \u hexadecimal character escape`, "invalid escape sequence `\\u12G4` in string", 8, 9, 7, "four hex digits"},
		{`"\u12"x`, `invalid character '"' in \u hexadecimal character escape`, "invalid escape sequence `\\u12\"x` in string", 6, 7, 5, "four hex digits"},
	} {
		for name, p := range map[string]struct {
			raw string
			off int
		}{"old": {c.old, c.oldOff}, "new": {c.new, c.newOff}} {
			msg, at := explainJSONError([]byte(c.src), p.raw, p.off)
			if at != c.at || !strings.Contains(msg, c.want) {
				t.Errorf("%q, %s wording: %q at %d, want %q at %d", c.src, name, msg, at, c.want, c.at)
			}
		}
	}
}

// TestExplainJSON_UnclosedNamesTheOpener pins the end-of-file case: the
// mark moves from the last byte of the file to the bracket (or quote)
// that was never closed, because "the file ended" says nothing about
// which of many braces lost its partner.
func TestExplainJSON_UnclosedNamesTheOpener(t *testing.T) {
	src := "{\n  \"a\": [\n    1,\n    2\n}"
	// Parsing stops at the '}' that does not match '[', which is the
	// mismatch shape, not EOF — so make a true EOF: drop the '}'.
	src = strings.TrimSuffix(src, "}")
	got := Validate("/proj/data.json", []byte(src))
	if len(got) != 1 {
		t.Fatalf("Validate = %v, want one problem", got)
	}
	if got[0].Line != 1 || got[0].Col != 7 {
		t.Errorf("at line %d col %d, want line 1 col 7 (the unclosed '[')", got[0].Line, got[0].Col)
	}
	if !strings.Contains(got[0].Message, "never closed") || !strings.Contains(got[0].Message, "']'") {
		t.Errorf("message %q, want the unclosed '[' and its missing ']' named", got[0].Message)
	}

	// An unterminated string points at its opening quote.
	got = Validate("/proj/data.json", []byte(`{"a": "abc`))
	if len(got) != 1 || got[0].Col != 6 || !strings.Contains(got[0].Message, "string is never closed") {
		t.Errorf("unterminated string: %v, want col 6 and 'string is never closed'", got)
	}
}

// TestExplainJSON_BracesInsideStringsAreText pins the scanner's string
// awareness: a '{' inside a value must not be counted as an unclosed
// bracket, or the EOF answer would point into the middle of a string.
func TestExplainJSON_BracesInsideStringsAreText(t *testing.T) {
	stack, str := jsonOpeners([]byte(`[ "a {b} \" [", {`), len(`[ "a {b} \" [", {`))
	if str != -1 {
		t.Fatalf("strStart = %d, want -1 (every string closed)", str)
	}
	if len(stack) != 2 || stack[0] != 0 || stack[1] != 16 {
		t.Errorf("stack = %v, want [0 16] (the '[' and the final '{' only)", stack)
	}
}

// TestExplainJSON_UnknownShapesKeepTheParserWording pins the fallback:
// an error this file has no story for keeps encoding/json's message and
// position — a vague true answer beats a confident wrong one.
func TestExplainJSON_UnknownShapesKeepTheParserWording(t *testing.T) {
	got := Validate("/proj/data.json", []byte(`[1.e5]`))
	if len(got) != 1 {
		t.Fatalf("Validate = %v, want one problem", got)
	}
	if !strings.Contains(got[0].Message, "invalid character") {
		t.Errorf("message %q, want the parser's own wording", got[0].Message)
	}
	if got[0].Col != 3 {
		t.Errorf("col = %d, want 3 (the 'e' the parser rejected)", got[0].Col)
	}
}

// TestPrevNonBlank pins the helper's edges: blanks of every kind are
// skipped, and running off the front is -1 rather than a panic.
func TestPrevNonBlank(t *testing.T) {
	src := []byte("a \t\r\n b")
	if got := prevNonBlank(src, 6); got != 0 {
		t.Errorf("prevNonBlank = %d, want 0", got)
	}
	if got := prevNonBlank([]byte("   x"), 3); got != -1 {
		t.Errorf("prevNonBlank over all-blank prefix = %d, want -1", got)
	}
}

// FuzzValidateJSON feeds the JSON check — and through it the explainer,
// which moves the mark to the mistake — arbitrary bytes (N-138). No
// panic, at most one problem, and its mark inside the document (Line and
// Col are ZERO-based, Col in runes; it may sit one past a line's end,
// where the missing token goes).
func FuzzValidateJSON(f *testing.F) {
	f.Add([]byte(`{"a": [1, 2,], "b": tru}`))
	f.Add([]byte(`{"a": 1 "b": 2}`))
	f.Add([]byte(`[{"x": "unterminated`))
	f.Add([]byte("{\n  \"k\": 1,\n}\n"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, src []byte) {
		probs := Validate("f.json", src)
		if len(probs) > 1 {
			t.Fatalf("%d problems, want at most one", len(probs))
		}
		for _, p := range probs {
			lines := strings.Split(string(src), "\n")
			if p.Line < 0 || p.Line >= len(lines) || p.Col < 0 || p.Col > len([]rune(lines[p.Line])) {
				t.Fatalf("mark %d:%d outside %q", p.Line, p.Col, src)
			}
		}
	})
}
