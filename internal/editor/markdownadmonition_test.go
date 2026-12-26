// =============================================================================
// File: internal/editor/markdownadmonition_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"strings"
	"testing"

	"github.com/rohanthewiz/ced/internal/theme"
)

// TestAdmonition_DrawsABox pins the plain box: its title and its body, as
// markdown, behind one bar that the blank lines in it don't break, and the
// text after it outside.
func TestAdmonition_DrawsABox(t *testing.T) {
	got := foldText("before\n!!! note \"No `LastInsertId`\"\n\n    Use *this*:\n\n    ```sh\n    ls\n    ```\n\n    - one\n\nafter", nil)
	want := "before\n\n▎ No LastInsertId\n▎ Use this:\n▎\n▎ sh\n▎  ls\n▎\n▎ • one\n\nafter"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestAdmonition_Titles pins where the title comes from.
func TestAdmonition_Titles(t *testing.T) {
	for first, want := range map[string]string{
		"!!! warning":              "▎ Warning\n▎ body",
		"!!! note inline end":      "▎ Note\n▎ body",
		"!!!tip \"Do\"":            "▎ Do\n▎ body",
		"!!! note \"\"":            "▎ body",
		"!!! house-rule":           "▎ House-rule\n▎ body",
		"???+ note \"\"":           "▎ ▾ Note\n▎ body",
		"???+ \"Only a title\"":    "▎ ▾ Only a title\n▎ body",
		"   !!! note \"Indented\"": "▎ Indented\n▎ body",
	} {
		if got := foldText(first+"\n    body", nil); got != want {
			t.Errorf("%s drew\n%s\nwant\n%s", first, got, want)
		}
	}
}

// TestAdmonition_ProseIsNotABox pins the strictness, on its own and in the
// middle of a paragraph.
func TestAdmonition_ProseIsNotABox(t *testing.T) {
	for src, want := range map[string]string{
		"!!! look at this\nnow":          "!!! look at this now",
		"!!!":                            "!!!",
		"so\n??? who knows\nreally":      "so ??? who knows really",
		"!!! note\nnot indented":         "!!! note not indented",
		"    !!! note\n        in code":  "", // checked below: a code block
		"!!! note \"a\" and more\n\nend": "!!! note \"a\" and more\n\nend",
	} {
		got := foldText(src, nil)
		if want == "" && strings.Contains(got, "!!! note") {
			continue
		}
		if got != want {
			t.Errorf("%q drew\n%s\nwant\n%s", src, got, want)
		}
	}
}

// TestAdmonition_Folds pins ??? on the folds' machinery: closed until it is
// toggled by its source line, ???+ the other way round, and one inside
// another found by its own line.
func TestAdmonition_Folds(t *testing.T) {
	src := "x\n\n??? tip \"Why?\"\n    because\n\n    ???+ note\n        deep\n\nend"
	if got := foldText(src, nil); got != "x\n\n▎ ▸ Why?\n\nend" {
		t.Errorf("closed:\n%s", got)
	}
	if got := foldText(src, map[int]bool{2: true}); got != "x\n\n▎ ▾ Why?\n▎ because\n▎\n▎ ▎ ▾ Note\n▎ ▎ deep\n\nend" {
		t.Errorf("open:\n%s", got)
	}
	if got := foldText(src, map[int]bool{2: true, 5: true}); !strings.Contains(got, "▎ ▎ ▸ Note\n\nend") {
		t.Errorf("the inner one closed:\n%s", got)
	}
	for _, r := range renderRows(src, 40) {
		if strings.Contains(string(r.Runes), "Why?") {
			if l, ok := r.LinkAt(4); !ok || l.Dest != MDFoldPrefix+"2" || r.Src != 2 {
				t.Errorf("the title links to %q from line %d", l.Dest, r.Src)
			}
		}
	}
}

// TestAdmonition_FindOpensOne pins that a closed box is searched, and opens
// when the hit in it is the one to show.
func TestAdmonition_FindOpensOne(t *testing.T) {
	tab, draw := findPage(t, "a needle\n\n??? note\n    b needle\n\n    <details>\n    <summary>S</summary>\n    c needle\n    </details>\n", 40, 10)
	search(tab, "needle")
	draw()
	if _, total := tab.FindCount(); total != 3 {
		t.Fatalf("%d hits, want 3", total)
	}
	tab.FindNext()
	tab.FindNext()
	draw()
	if got := currentText(tab); got != "needle" {
		t.Errorf("the third hit is not on screen: %q is lit", got)
	}
	if state := tab.mdFoldState(); !state[2] || !state[5] {
		t.Errorf("open blocks: %v, want both", state)
	}
}

// TestAdmonition_AndTagsAroundIt pins the box and the <details> tags each
// keeping to their own: a tag indented like the body closes the block the box
// stands in, unless the box opened one itself.
func TestAdmonition_AndTagsAroundIt(t *testing.T) {
	src := "<details open>\n<summary>Out</summary>\n!!! note\n    a\n    <details open><summary>In</summary>\n    b\n    </details>\n    c\n    </details>\nend"
	want := "▾ Out\n\n▎ Note\n▎ a\n▎\n▎ ▾ In\n▎\n▎ b\n▎\n▎ c\n\nend"
	if got := strings.TrimLeft(foldText(src, nil), "\n"); got != want {
		t.Errorf("open:\n%s\nwant\n%s", got, want)
	}
	if got := strings.TrimLeft(foldText(src, map[int]bool{0: true}), "\n"); got != "▸ Out\n\nend" {
		t.Errorf("closed:\n%s", got)
	}
}

// TestAdmonition_ColoursSayTheKind pins the four inks, and that none is
// shared between kinds that ask for different attention.
func TestAdmonition_ColoursSayTheKind(t *testing.T) {
	ink := func(kind string) any {
		fg, _, _ := renderRows("!!! "+kind+"\n    x", 40)[0].Styles[0].Decompose()
		return fg
	}
	seen := map[any]string{}
	for _, kind := range []string{"note", "tip", "warning", "danger"} {
		if other, dup := seen[ink(kind)]; dup {
			t.Errorf("%s and %s look the same", kind, other)
		}
		seen[ink(kind)] = kind
	}
	if ink("whatever") != ink("note") || ink("Bug") != ink("danger") {
		t.Error("an unknown kind should be plain, and case not matter")
	}
	th := theme.Default()
	if pal := mdPaletteFor(th); pal.notes[mdNotePlain] != pal.bullet {
		t.Error("a plain box should wear the page's one accent")
	}
}

// TestAdmonition_NestingEnds pins the bound on boxes in boxes: past it the
// text is drawn as written rather than lost.
func TestAdmonition_NestingEnds(t *testing.T) {
	var b strings.Builder
	for i := range 12 {
		b.WriteString(strings.Repeat("    ", i) + "!!! note \"n\"\n")
	}
	b.WriteString(strings.Repeat("    ", 12) + "bottom\n")
	if got := foldText(b.String(), nil); !strings.Contains(got, "bottom") || !strings.Contains(got, "!!! note") {
		t.Errorf("drew\n%s", got)
	}
}

// TestAlert_DrawsABox pins GitHub's form: the tag line becomes the title,
// the rest is markdown behind the same bar, and the text after it is not.
func TestAlert_DrawsABox(t *testing.T) {
	got := foldText("before\n> [!WARNING]\n> Back *up*:\n>\n> - one\n>\n> > quoted\n\nafter", nil)
	want := "before\n\n▎ Warning\n▎ Back up:\n▎\n▎ • one\n▎\n▎ ▎ quoted\n\nafter"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	rows := renderRows("a\n\n> [!tip] \n>\n> b [l](x.md)", 40)
	last := rows[len(rows)-1]
	if last.Src != 4 || len(last.Links) != 1 {
		t.Errorf("the body's row is line %d with links %v, want line 4 and one", last.Src, last.Links)
	}
}

// TestAlert_OnlyGitHubsForm pins what stays the quote it was.
func TestAlert_OnlyGitHubsForm(t *testing.T) {
	for src, want := range map[string]string{
		"> [!NOTE]":              "▎ [!NOTE]",
		"> [!NOTE]\n>\n>":        "▎ [!NOTE]",
		"> [!NOTE] Title\n> x":   "▎ [!NOTE] Title x",
		"> [!HOUSE]\n> x":        "▎ [!HOUSE] x",
		"> text\n> [!NOTE]\n> x": "▎ text [!NOTE] x",
		"[!NOTE]\nx":             "[!NOTE] x",
		"> `[!NOTE]`\n> x":       "▎ [!NOTE] x",
	} {
		if got := strings.TrimRight(foldText(src, nil), "\n▎ "); got != want {
			t.Errorf("%q drew\n%s\nwant\n%s", src, got, want)
		}
	}
}

// TestAlert_ColoursSayTheKind pins GitHub's scale, where caution is worse
// than a warning, on the boxes' own inks.
func TestAlert_ColoursSayTheKind(t *testing.T) {
	bar := func(src string) any { return renderRows(src, 40)[0].Styles[0] }
	for alert, box := range map[string]string{
		"NOTE": "note", "TIP": "tip", "IMPORTANT": "warning", "WARNING": "warning", "CAUTION": "danger",
	} {
		if bar("> [!"+alert+"]\n> x") != bar("!!! "+box+"\n    x") {
			t.Errorf("%s isn't drawn in the ink of a %s box", alert, box)
		}
	}
}

// TestAlert_IsSearched pins that find knows the title and the body.
func TestAlert_IsSearched(t *testing.T) {
	tab, draw := findPage(t, "> [!NOTE]\n> a note\n", 40, 10)
	search(tab, "note")
	draw()
	if _, total := tab.FindCount(); total != 2 {
		t.Errorf("%d hits, want the title and the body", total)
	}
}
