// =============================================================================
// File: .claude/skills/run-ced/capture/main_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package main

import (
	"strings"
	"testing"
)

// TestSGR_UnderlineOnAndOff pins the plain underline tcell emits for
// Underline(true) (SGR 4) and its reset (SGR 24): only the cells drawn
// between them carry it.
func TestSGR_UnderlineOnAndOff(t *testing.T) {
	sc := newScreen(10, 1)
	sc.feed([]byte("\x1b[4mAB\x1b[24mC"))
	for i, want := range []int{1, 1, 0} {
		if got := sc.g[0][i].st.ul; got != want {
			t.Errorf("cell %d ul = %d, want %d", i, got, want)
		}
	}
}

// TestSGR_ColonSubParamsAreNotAReset pins the bug the colon parse fixed:
// "4:3" used to Atoi to 0 — a full SGR reset — so a curly underline after
// bold wiped the bold and drew nothing underlined.
func TestSGR_ColonSubParamsAreNotAReset(t *testing.T) {
	sc := newScreen(10, 1)
	sc.feed([]byte("\x1b[1m\x1b[4:3mX\x1b[4:0mY"))
	x, y := sc.g[0][0].st, sc.g[0][1].st
	if !x.bold || x.ul != 3 {
		t.Errorf("X = %+v, want bold with curly underline", x)
	}
	if !y.bold || y.ul != 0 {
		t.Errorf("Y = %+v, want bold, underline off (4:0)", y)
	}
}

// TestExtColor_EverySpelling pins the extended-colour forms terminals
// and tmux emit for 38/48/58, and how many following fields each spends.
func TestExtColor_EverySpelling(t *testing.T) {
	cases := []struct {
		name string
		f    []int
		rest [][]int
		want string
		used int
	}{
		{"semicolon rgb", []int{38}, [][]int{{2}, {250}, {189}, {47}, {1}}, "#fabd2f", 4},
		{"semicolon 256", []int{38}, [][]int{{5}, {196}}, "#ff0000", 2},
		{"colon rgb with id", []int{58, 2, 0, 250, 189, 47}, nil, "#fabd2f", 0},
		{"colon rgb no id", []int{58, 2, 250, 189, 47}, nil, "#fabd2f", 0},
		{"colon 256", []int{48, 5, 196}, nil, "#ff0000", 0},
		{"truncated", []int{38}, [][]int{{2}, {1}}, "", 0},
	}
	for _, c := range cases {
		got, used := extColor(c.f, c.rest)
		if got != c.want || used != c.used {
			t.Errorf("%s: got (%q, %d), want (%q, %d)", c.name, got, used, c.want, c.used)
		}
	}
}

// TestSGR_UnderlineColourAndReset pins SGR 58 (colon form, as tcell
// sends it) and 59, and that a semicolon-form foreground in the same
// sequence still lands.
func TestSGR_UnderlineColourAndReset(t *testing.T) {
	sc := newScreen(10, 1)
	sc.feed([]byte("\x1b[4;38;2;1;2;3;58:2::250:189:47mA\x1b[59mB"))
	a, b := sc.g[0][0].st, sc.g[0][1].st
	if a.fg != "#010203" || a.ulc != "#fabd2f" || a.ul != 1 {
		t.Errorf("A = %+v, want fg #010203, ulc #fabd2f, ul 1", a)
	}
	if b.ulc != "" || b.ul != 1 {
		t.Errorf("B = %+v, want ulc reset, still underlined", b)
	}
}

// TestUnderlines_ListsRunsOneBased pins the -underlines report: one line
// per underlined run, 1-based row/column, the run's text and ink.
func TestUnderlines_ListsRunsOneBased(t *testing.T) {
	sc := newScreen(20, 2)
	sc.feed([]byte("\x1b[2;3Hab\x1b[4;38;2;250;189;47mNmae\x1b[0mcd"))
	got := sc.underlines()
	want := "row 2 col 5-8 \"Nmae\" ul=1 fg=#fabd2f ulc=-\n"
	if got != want {
		t.Errorf("underlines() = %q, want %q", got, want)
	}
	if empty := newScreen(5, 1).underlines(); empty != "" {
		t.Errorf("a plain screen lists %q, want nothing", empty)
	}
}

// TestHTMLFrag_DrawsTheUnderline pins that -out carries the underline as
// CSS, with its style and colour.
func TestHTMLFrag_DrawsTheUnderline(t *testing.T) {
	sc := newScreen(10, 1)
	sc.feed([]byte("\x1b[4:3;58:2::1:2:3mX"))
	if h := sc.htmlFrag(); !strings.Contains(h, "text-decoration:underline wavy #010203") {
		t.Errorf("htmlFrag lacks the wavy coloured underline:\n%s", h)
	}
}

// TestWithoutCats pins that the ced under test is not told which cats pane the
// driver runs in.
func TestWithoutCats(t *testing.T) {
	got := withoutCats([]string{"HOME=/h", "CATS_ENV=1", "CATS_PANE_ID=w1:p2", "XCATS_=x"})
	if want := "HOME=/h XCATS_=x"; strings.Join(got, " ") != want {
		t.Errorf("withoutCats = %q, want %q", got, want)
	}
}
