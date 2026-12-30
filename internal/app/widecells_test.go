// =============================================================================
// File: internal/app/widecells_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/diff"
	"github.com/rohanthewiz/ced/internal/lsp"
)

// shownRow reads w cells of screen row y from x on the way a terminal shows
// them: a character two cells wide covers the cell after it.
func shownRow(scr tcell.Screen, x, y, w int) string {
	var b strings.Builder
	for end := x + w; x < end; {
		s, _, n := scr.Get(x, y)
		b.WriteString(s)
		x += max(n, 1)
	}
	return b.String()
}

// shownScreen is every row of a's screen as a terminal shows it.
func shownScreen(a *App) string {
	w, h := a.screen.Size()
	rows := make([]string, h)
	for y := range rows {
		rows[y] = shownRow(a.screen, 0, y, w)
	}
	return strings.Join(rows, "\n")
}

// TestMendWideRunes pins the seam: a character half covered by something
// drawn later gives way to a blank, one that is whole stays.
func TestMendWideRunes(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	st := tcell.StyleDefault
	drawAt(a.screen, 0, 0, "日本語", st)
	a.screen.SetContent(3, 0, '│', nil, st) // the second half of 本
	drawAt(a.screen, 0, 1, "日本語", st)
	a.screen.SetContent(2, 1, '│', nil, st) // its first half: 本 is gone already
	a.mendWideRunes()
	if got, want := shownRow(a.screen, 0, 0, 6), "日 │語"; got != want {
		t.Errorf("covered second half: %q, want %q", got, want)
	}
	if got, want := shownRow(a.screen, 0, 1, 6), "日│ 語"; got != want {
		t.Errorf("covered first half: %q, want %q", got, want)
	}
}

// TestDraw_WideNamesAndTextShowEverywhere is N-174 over the whole window: a
// folder, a file and its text in Japanese are all readable in the tree, the
// tab, the editor and the status bar, with a menu's frame whole on top.
func TestDraw_WideNamesAndTextShowEverywhere(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "資料", "日本語.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("これは日本語の文章です。\n", 40)), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	a.RevealPath(path)
	a.draw()
	got := shownScreen(a)
	for _, want := range []string{"▾ 資料", "日本語.txt ×", "これは日本語の文章です。", "資料/"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not on screen:\n%s", want, got)
		}
	}
	// The ≡ menu over that text: its two sides must be whole, wherever
	// their columns cut the characters below.
	for dx := range 2 {
		a.openConfirm("保存", "ファイル「日本語.txt」を上書きしますか? 元に戻すことはできません。続けますか?", func(*App) {})
		m := a.modal.(*confirmModal)
		a.width += dx // moves the centred box by half a character
		a.draw()
		x, y, w, h := m.rect(a)
		for r := y + 1; r < y+h-1; r++ {
			row := shownRow(a.screen, x, r, w)
			if !strings.HasPrefix(row, "│") && !strings.HasPrefix(row, "├") ||
				!strings.HasSuffix(row, "│") && !strings.HasSuffix(row, "┤") {
				t.Errorf("row %d of the dialog lost a side: %q", r-y, row)
			}
		}
		body := strings.Join(m.confirmBody(), "")
		if want := strings.ReplaceAll(m.message, " ", ""); strings.ReplaceAll(body, " ", "") != want {
			t.Errorf("wrapped message = %q, want all of %q", body, want)
		}
		a.closeModal()
	}
}

// TestClips_CountCells pins the panels' clippers: never wider than asked,
// the cut marked, the right end kept.
func TestClips_CountCells(t *testing.T) {
	const s = "日本語のファイル.txt"
	for name, clip := range map[string]func(string, int) string{
		"clipRunes": clipRunes, "elide": elide, "gitPushClip": gitPushClip,
		"chatFitHeader": chatFitHeader, "chatFitPath": chatFitPath, "rowLabelText": rowLabelText,
	} {
		for w := 2; w <= runeLen(s); w++ {
			got := clip(s, w)
			if runeLen(got) > w || runeLen(got) < w-1 {
				t.Errorf("%s to %d cells = %q, %d wide", name, w, got, runeLen(got))
			}
			if (w < runeLen(s)) != strings.Contains(got, "…") {
				t.Errorf("%s to %d cells = %q: cut not marked", name, w, got)
			}
		}
	}
	if got := chatFitPath(s, 6); got != "….txt" {
		t.Errorf("a path keeps its end: %q", got)
	}
}

// TestLabelSuffix pins the ≡ rows' " (in folder)": whole when it fits, else
// the end of the path within maxLabelSuffix cells.
func TestLabelSuffix(t *testing.T) {
	if got := labelSuffix(" (in ", "src/app", ")"); got != " (in src/app)" {
		t.Errorf("short: %q", got)
	}
	for _, rel := range []string{strings.Repeat("folder/", 20) + "last", strings.Repeat("資料/", 20) + "last"} {
		got := labelSuffix(" (", rel, ")")
		if w := runeLen(got); w > maxLabelSuffix || w < maxLabelSuffix-1 {
			t.Errorf("%q is %d cells, want %d", got, w, maxLabelSuffix)
		}
		if !strings.HasPrefix(got, " (…") || !strings.HasSuffix(got, "last)") {
			t.Errorf("lost its brackets or its end: %q", got)
		}
	}
}

// TestTextField_WideCharacters walks the caret through a field too narrow
// for its value: the caret stays inside, sits before its character, and a
// click there brings it back.
func TestTextField_WideCharacters(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	const start, end = 2, 11
	f := newTextField("検索 the 日本語 文章")
	for f.cursor = len(f.value); f.cursor >= 0; f.cursor-- {
		f.draw(a.screen, 0, start, end, tcell.StyleDefault, true)
		x, _, vis := a.screen.(tcell.SimulationScreen).GetCursor()
		if !vis || x < start || x > end {
			t.Fatalf("caret %d drawn at %d (visible %v)", f.cursor, x, vis)
		}
		if f.cursor < len(f.value) && x < end-1 {
			if s, _, _ := a.screen.Get(x, 0); s != string(f.value[f.cursor]) {
				t.Errorf("caret %d stands on %q, want %q", f.cursor, s, string(f.value[f.cursor]))
			}
		}
		if x < end {
			g := f
			g.cursor = 0
			if g.clickAt(start, end, x); g.cursor != f.cursor {
				t.Errorf("click at the caret's cell gives %d, want %d", g.cursor, f.cursor)
			}
		}
	}
}

// TestTextField_Secret: a password is drawn as a * per character, the caret and
// clicks count those, and the value is what was typed.
func TestTextField_Secret(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	f := newTextField("pa 語ß")
	f.secret = true
	f.draw(a.screen, 0, 2, 20, tcell.StyleDefault, true)
	a.screen.Show()
	if got := screenRow(t, a, 0, 1, 10); got != " *****    " {
		t.Errorf("drawn as %q", got)
	}
	if x, _, _ := a.screen.(tcell.SimulationScreen).GetCursor(); x != 7 {
		t.Errorf("caret at %d, want 7", x)
	}
	if f.clickAt(2, 20, 6); f.cursor != 4 {
		t.Errorf("a click on the last * puts the caret at %d", f.cursor)
	}
	if f.String() != "pa 語ß" {
		t.Errorf("value = %q", f.String())
	}
}

// TestChatComposer_WideCharacters pins the composer's wrapping by cells and
// that caret and click agree in it.
func TestChatComposer_WideCharacters(t *testing.T) {
	c := newChatComposer("日本語 text です\nおわり")
	const w = 7
	for _, sp := range c.rows(w) {
		if n := runesWidth(c.value[sp[0]:sp[1]]); n > w {
			t.Errorf("row %q is %d cells", string(c.value[sp[0]:sp[1]]), n)
		}
	}
	for i := range len(c.value) + 1 {
		c.cursor = i
		row, col := c.caretRowCol(w)
		d := c
		d.clickAt(0, 0, w, col, row)
		if d.cursor != i {
			t.Errorf("caret %d is at (%d, %d), a click there gives %d", i, row, col, d.cursor)
		}
	}
	narrow := newChatComposer("日本")
	if n := narrow.rowCount(1); n != 2 {
		t.Errorf("one cell wide: %d rows, want one per character", n)
	}
}

// TestTooltip_WideCharactersWrap pins that a hover text keeps to its box and
// loses nothing.
func TestTooltip_WideCharactersWrap(t *testing.T) {
	ln := "  " + strings.Repeat("日本語の説明 with words ", 6)
	for w := 6; w < 40; w++ {
		rows, _ := tooltipLayout([]string{ln}, nil, w)
		for _, r := range rows {
			if runeLen(r) > w {
				t.Errorf("at %d: row %q is %d cells", w, r, runeLen(r))
			}
		}
		if got := strings.Join(rows, ""); strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(ln, " ", "") {
			t.Errorf("at %d: text changed: %q", w, got)
		}
	}
}

// TestSignatureTip_WideCharacters pins the active parameter's highlight
// across the wrap of a label with wide characters in it.
func TestSignatureTip_WideCharacters(t *testing.T) {
	label := `f(名前 string = "日本語", 値 int)`
	start := len([]rune(label[:strings.Index(label, "名前")]))
	want := `名前 string = "日本語"`
	for w := 3; w < 40; w++ {
		lines, emph := signatureTipLines(lsp.Signature{Label: label, ParamStart: start, ParamEnd: start + len([]rune(want))}, w)
		got := ""
		for _, e := range emph {
			got += string([]rune(lines[e.line])[e.start:e.end])
		}
		if got != want {
			t.Errorf("at %d: lit %q, want %q", w, got, want)
		}
	}
}

// TestDiffSel_WideCharacters pins a diff pane: what a drag lights is what it
// copies, without the filler the pane shows its text with.
func TestDiffSel_WideCharacters(t *testing.T) {
	lines := []string{"@@ -1 +1 @@", "-日本語\ttext", "+日本のtext"}
	d := diffPaint{x: 0, y: 0, w: 40, n: 3}
	var p diffPane
	rows := p.layout(lines, false)
	if !p.diffSelStart(lines, rows, d, 3, 1) { // "-日" is cells 0 to 2
		t.Fatal("press armed nothing")
	}
	p.diffSelExtend(lines, rows, d, 5, 2) // "+日本" is cells 0 to 4
	if got, want := p.diffSelText(lines, rows), "本語  text\n+日本"; got != want {
		t.Errorf("selection = %q, want %q", got, want)
	}
}

// TestDiffSpansToDisplay_WideCharacters pins the changed words of a split
// row: a span covers both cells of a wide character, tabs still count to
// their stops.
func TestDiffSpansToDisplay_WideCharacters(t *testing.T) {
	raw := "日\t本x"
	got := diffSpansToDisplay(raw, []diff.Span{{From: 0, To: 1}, {From: 2, To: 4}})
	if got[0] != (diff.Span{From: 0, To: 2}) || got[1] != (diff.Span{From: 4, To: 7}) {
		t.Errorf("spans = %v", got)
	}
	if shown := []rune(diffDisplayLine("+" + raw)[1:]); string(shown[4]) != "本" {
		t.Errorf("column 4 of the display line is %q", string(shown[4]))
	}
}

// TestDiffEditCols_WideCharacters pins caret and click in an edited pane.
func TestDiffEditCols_WideCharacters(t *testing.T) {
	const line = "日\t本語x"
	for i := range len([]rune(line)) + 1 {
		if got := diffEditRuneCol(line, diffEditDisplayCol(line, i)); got != i {
			t.Errorf("rune %d comes back as %d", i, got)
		}
	}
	if got := diffEditDisplayCol(line, 3); got != 6 {
		t.Errorf("語 is at cell %d, want 6", got)
	}
	if got := diffEditRuneCol(line, 1); got != 0 {
		t.Errorf("a click on the right half of 日 gives %d, want 日 itself", got)
	}
}

// TestChatRows_WideCharacters pins the transcript: rows within the panel,
// and a selection that copies the text and not its filler.
func TestChatRows_WideCharacters(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	const prose, code = "日本語の長い返事 with words です", "コード := 値の一覧()"
	a.chat.msgs = []chatMsg{{role: chatRoleAgent, text: prose + "\n```\n" + code + "\n```"}}
	const w = 9
	all := ""
	for _, r := range a.chatRows(w) {
		if n := runeLen(r.text); n > w {
			t.Errorf("row %q is %d cells", r.text, n)
		}
		all += cells.Strip(r.text)
	}
	if want := strings.ReplaceAll(prose+"```"+code+"```", " ", ""); strings.ReplaceAll(all, " ", "") != want {
		t.Errorf("rows hold %q, want %q", all, want)
	}
	a.chat.open = true
	rows := a.chatRows(a.chatRowWidth())
	a.chat.selActive = true
	a.chat.selHead = chatPos{row: 0, col: runeLen(rows[0].text)}
	if got := a.chatSelectionText(); strings.ContainsRune(got, cells.Filler) || !strings.HasPrefix(got, "日本語") {
		t.Errorf("copied %q", got)
	}
}

// TestJSONPreview_WideCharacters pins the pick-keys preview's rows.
func TestJSONPreview_WideCharacters(t *testing.T) {
	m := &jsonKeysModal{lines: []string{`{"名前":"日本語の長い値"}`}, built: true}
	const w = 9
	all := ""
	for _, r := range m.previewRows(w) {
		text, limit := m.lines[0][r.b0:r.b1], w
		if r.cont {
			limit -= jsonWrapIndent
		}
		if runeLen(text) > limit {
			t.Errorf("row %q is %d cells, want %d", text, runeLen(text), limit)
		}
		all += text
	}
	if all != m.lines[0] {
		t.Errorf("rows hold %q", all)
	}
}

// TestFindAll_WideCharacters pins a list row: the hit is lit where the text
// shows it, though characters two cells wide come before it.
func TestFindAll_WideCharacters(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("日本語 needle です\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	a.openFile(path)
	a.showFindAll("needle")
	m, ok := a.modal.(*findAllModal)
	if !ok {
		t.Fatalf("no list: %T", a.modal)
	}
	a.draw()
	x, y, w, h := m.rect(a)
	lit, found := "", false
	for r := y; r < y+h; r++ {
		row := shownRow(a.screen, x, r, w)
		if !strings.Contains(row, "日本語 needle です") {
			continue
		}
		found = true
		plain := tcell.StyleDefault
		for cx := x + w - 4; cx > x; cx-- { // the row's own style, from its blank end
			if s, st, _ := a.screen.Get(cx, r); s == " " {
				plain = st
				break
			}
		}
		for cx := x + 6; cx < x+w-4; cx++ {
			s, st, _ := a.screen.Get(cx, r)
			if st != plain && s != "│" {
				lit += s
			}
		}
	}
	if !found || lit != "needle" {
		t.Errorf("found %v, lit %q, want needle", found, lit)
	}
}

// BenchmarkMendWideRunes is what the pass adds to every frame, on a large
// window of plain text.
func BenchmarkMendWideRunes(b *testing.B) {
	a := newTestApp(b, b.TempDir())
	a.screen.(tcell.SimulationScreen).SetSize(200, 60)
	for y := range 60 {
		drawAt(a.screen, 0, y, strings.Repeat("some code ", 20), tcell.StyleDefault)
	}
	for b.Loop() {
		a.mendWideRunes()
	}
}
