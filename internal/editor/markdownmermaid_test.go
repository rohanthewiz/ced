// =============================================================================
// File: internal/editor/markdownmermaid_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/mermaid"
	"github.com/rohanthewiz/ced/internal/theme"
)

// mdFlow is a page with a flowchart that is written in another order than it
// is drawn in: the last line's box comes out on top.
const mdFlow = "Before.\n\n```mermaid\nflowchart TD\n  B[\"the middle\"] --> C[\"the end\"]\n  C -->|\"or else\"| D[\"a fourth<br/>box\"]\n  A[\"the start\"] --> B\n```\n\nAfter.\n"

// TestMermaid_IsDrawn: the block is a picture on the page, with nothing of
// its source left, and what is around it stands apart from it.
func TestMermaid_IsDrawn(t *testing.T) {
	rows := renderMD(mdFlow, 60)
	page := strings.Join(rows, "\n")
	for _, want := range []string{"│ the start │", "│ the middle │", "or else", "▼", "│ a fourth │\n"} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q in\n%s", want, page)
		}
	}
	for _, not := range []string{"flowchart", "-->", "mermaid", "<br"} {
		if strings.Contains(page, not) {
			t.Errorf("%q is left of the source in\n%s", not, page)
		}
	}
	if rows[0] != "Before." || rows[1] != "" || rows[len(rows)-2] != "" || rows[len(rows)-1] != "After." {
		t.Errorf("not set apart from the text:\n%s", page)
	}
}

// TestMermaid_OtherDiagramsStayCode: what ced can't read, and a block that
// is never closed, show as they did before there were diagrams.
func TestMermaid_OtherDiagramsStayCode(t *testing.T) {
	for name, src := range map[string]string{
		"another kind": "```mermaid\npie title Pets\n  \"Dogs\" : 386\n```",
		"a mistake":    "```mermaid\nflowchart TD\n  A --> --> B\n```",
		"never closed": "```mermaid\nflowchart TD\n  A --> B",
		"not mermaid":  "```text\nflowchart TD\n  A --> B\n```",
		"empty":        "```mermaid\n```",
	} {
		rows := renderMD(src, 60)
		if name == "empty" {
			if len(rows) != 0 {
				t.Errorf("empty: %q", rows)
			}
			continue
		}
		want := strings.Split(strings.Trim(src, "`"), "\n")
		if rows[0] != want[0] || rows[1] != " "+want[1] || rows[2] != " "+want[2] {
			t.Errorf("%s: %q", name, rows)
		}
	}
}

// TestMermaid_TooNarrowShowsTheSource: no room for the picture gives the
// source and says that a wider window helps.
func TestMermaid_TooNarrowShowsTheSource(t *testing.T) {
	src := "```mermaid\nsequenceDiagram\n  participant A as one\n  participant B as two\n  participant C as three\n  A->>C: hello there\n```"
	rows := renderMD(src, 20)
	page := strings.Join(rows, "\n")
	if !strings.HasPrefix(rows[0], mermaidLang) || !strings.Contains(page, "sequenceDiagram") {
		t.Errorf("got\n%s", page)
	}
	if !hasRow(renderMD(src, 60), "┌─────┐   ┌─────┐   ┌───────┐") && !strings.Contains(strings.Join(renderMD(src, 60), "\n"), "│ three │") {
		t.Errorf("not drawn at 60:\n%s", strings.Join(renderMD(src, 60), "\n"))
	}
}

// TestMermaid_FindIsTheSameAtAnyWidth: the hits are the labels', counted in
// source order, drawn or not. Each is on a row and spelled out by the cells
// it lights up.
func TestMermaid_FindIsTheSameAtAnyWidth(t *testing.T) {
	src := "```mermaid\nsequenceDiagram\n  participant A as one box\n  participant B as two\n  participant C as a box\n  A->>C: hello box\n  C->>A: bye &lt;box&gt;\n```\n\nThe last box.\n"
	for _, w := range []int{22, 90} {
		tab, draw := findPage(t, src, w, 40)
		draw()
		drawn := !strings.Contains(strings.Join(renderMD(src, w-2), "\n"), "sequenceDiagram")
		if drawn != (w == 90) {
			t.Fatalf("width %d: drawn is %v", w, drawn)
		}
		search(tab, "box")
		for i, line := range []int{2, 4, 5, 6, 9} {
			draw()
			cur, total := tab.FindCount()
			if cur != i+1 || total != 5 || tab.Cursor.Line != line {
				t.Errorf("width %d: %d of %d on line %d, want %d of 5 on %d", w, cur, total, tab.Cursor.Line, i+1, line)
			}
			if got := currentText(tab); !strings.HasPrefix(got, "box") {
				t.Errorf("width %d: hit %d covers %q", w, i+1, got)
			}
			tab.FindNext()
		}
		search(tab, "sequenceDiagram")
		if _, total := tab.FindCount(); total != 0 {
			t.Errorf("width %d: %d hits for the keyword", w, total)
		}
	}
}

// TestMermaid_RowsNameLinesInOrder: a page's source lines go up from row to
// row whatever order the boxes come out in, in a quote as well.
func TestMermaid_RowsNameLinesInOrder(t *testing.T) {
	quoted := "Before.\n\n> " + strings.ReplaceAll(strings.TrimSpace(mdFlow[len("Before.\n\n"):]), "\n", "\n> ")
	for _, src := range []string{mdFlow, quoted} {
		rows, last, first := renderRows(src, 60), -1, false
		for i, r := range rows {
			if r.Src < 0 {
				continue
			}
			if r.Src <= last {
				t.Errorf("row %d is line %d, after line %d", i, r.Src, last)
			}
			last, first = r.Src, first || r.Src == 3
		}
		if !first {
			t.Error("no row has the diagram's first line")
		}
	}
}

// TestMDLineAt: a double-click on a box means the line the box's text is on,
// and one beside it the row's.
func TestMDLineAt(t *testing.T) {
	tab, draw := findPage(t, mdFlow, 60, 40)
	draw()
	lines := map[string]int{"the start": 6, "the middle": 4, "the end": 4, "or else": 5, "a fourth": 5, "After.": 9}
	for i, r := range tab.mdRows {
		for text, line := range lines {
			at := strings.Index(string(r.Runes), text)
			if at < 0 {
				continue
			}
			col := len([]rune(string(r.Runes)[:at]))
			if got := tab.MDLineAt(tab.mdRows, i, col); got != line {
				t.Errorf("%q is on line %d, want %d", text, got, line)
			}
			delete(lines, text)
		}
		if got := tab.MDLineAt(tab.mdRows, i, 500); got != MDLineForRow(tab.mdRows, i) {
			t.Errorf("beside row %d: line %d", i, got)
		}
	}
	if len(lines) > 0 {
		t.Errorf("not on the page: %v", lines)
	}
	if got := tab.MDLineAt(tab.mdRows, -1, 0); got != -1 {
		t.Errorf("above the page: line %d", got)
	}
}

// TestMermaid_ColoursReadOnEveryBuiltin: the arrows can be followed and the
// frames seen on every theme, neither as loud as the words.
func TestMermaid_ColoursReadOnEveryBuiltin(t *testing.T) {
	for _, spec := range theme.Builtins() {
		th, err := spec.Resolve()
		if err != nil {
			t.Fatalf("resolve %s: %v", spec.Name, err)
		}
		pal := mdPaletteFor(th)
		contrast := func(k mermaid.Kind) float64 {
			fg, bg, _ := pal.diagram[k].Decompose()
			if bg != th.BG {
				t.Errorf("%s: kind %d isn't on the page", spec.Name, k)
			}
			return theme.ContrastRatio(fg, bg)
		}
		line, frame, text := contrast(mermaid.Line), contrast(mermaid.Frame), contrast(mermaid.Text)
		if line < mdDiagramLine-0.01 || frame < mdDiagramFrame-0.01 {
			t.Errorf("%s: lines read at %.1f:1, frames at %.1f:1", spec.Name, line, frame)
		}
		if line > text || frame > text {
			t.Errorf("%s: lines %.1f:1 and frames %.1f:1 are louder than the text, %.1f:1", spec.Name, line, frame, text)
		}
		for _, k := range []mermaid.Kind{mermaid.Head, mermaid.Note, mermaid.Title} {
			if c := contrast(k); c < inkFloor(th)-0.01 {
				t.Errorf("%s: kind %d reads at %.1f:1", spec.Name, k, c)
			}
		}
	}
}

// TestMermaid_FindPaintsADrawnLabel takes a hit all the way to the screen.
func TestMermaid_FindPaintsADrawnLabel(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	scr.SetSize(60, 40)
	tab, _ := findPage(t, mdFlow, 60, 40)
	search(tab, "or else")
	th := theme.Default()
	tab.Render(scr, th, 0, 0, 60, 40)
	var lit []rune
	for y := range 40 {
		for x := range 60 {
			r, _, st, _ := scr.GetContent(x, y)
			if _, bg, _ := st.Decompose(); bg == th.FindCurrent {
				lit = append(lit, r)
			}
		}
	}
	if string(lit) != "or else" {
		t.Errorf("lit: %q", string(lit))
	}
}

// TestMermaid_TextsDontDependOnTheLayout is TestMDTexts_DontDependOnTheLayout
// for diagrams, in the places a fence can be in.
func TestMermaid_TextsDontDependOnTheLayout(t *testing.T) {
	flow := strings.TrimSpace(mdFlow[len("Before.\n\n"):])
	src := flow + "\n\n> " + strings.ReplaceAll(flow, "\n", "\n> ") +
		"\n\n<details>\n<summary>S</summary>\n\n" + flow + "\n\n</details>\n\n" +
		"```mermaid\nsequenceDiagram\n\tA->>B: a &amp; b<br>c\n\tNote over A,B: n\n```\n"
	texts := layoutTexts(t, src)
	for i, got := range texts {
		if !slices.Equal(got, texts[0]) {
			t.Errorf("layout %d files\n%q, want\n%q", i, got, texts[0])
		}
	}
}
