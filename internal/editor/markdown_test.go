// =============================================================================
// File: internal/editor/markdown_test.go
// Author: Rohan Allison
// Created: 2026-09-09
// Copyright: 2026 Cloudmanic, LLC. All rights reserved.
// =============================================================================

package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// mdTab builds a saved .md tab holding src.
func mdTab(t *testing.T, src string) *Tab {
	t.Helper()
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	tab, err := NewTab(path)
	if err != nil {
		t.Fatalf("NewTab: %v", err)
	}
	return tab
}

// TestIsMarkdownPath pins the extension set, including the negative that
// matters — a file merely CONTAINING markdown is not offered the view,
// because guessing wrong shows a preview where source was expected.
func TestIsMarkdownPath(t *testing.T) {
	for _, p := range []string{"a.md", "A.MD", "notes.markdown", "x.mkd"} {
		if !IsMarkdownPath(p) {
			t.Errorf("IsMarkdownPath(%q) = false, want true", p)
		}
	}
	for _, p := range []string{"a.go", "README", "a.md.go", "", "a.txt"} {
		if IsMarkdownPath(p) {
			t.Errorf("IsMarkdownPath(%q) = true, want false", p)
		}
	}
}

// TestMarkdownCapable_RejectsImageAndUntitled pins the two tabs that
// have nothing to preview: an image has no text, an untitled buffer has
// no name to judge by.
func TestMarkdownCapable_RejectsImageAndUntitled(t *testing.T) {
	if (&Tab{Doc: &Doc{Mode: imageMode, Path: "a.md"}}).MarkdownCapable() {
		t.Error("an image tab claimed to be previewable")
	}
	if (&Tab{Doc: &Doc{Buffer: NewBuffer("")}}).MarkdownCapable() {
		t.Error("an untitled tab claimed to be previewable")
	}
	if !mdTab(t, "# hi").MarkdownCapable() {
		t.Error("a real .md tab was refused")
	}
}

// TestSetMarkdownView_LeavesTheBufferAlone is the feature's central
// promise: the preview is a way of LOOKING at the file, so toggling it
// must not touch the text, the dirty flag, the undo history or the
// caret. A view that quietly edited would be the worst possible bug
// here, and it is one a rendering change could introduce silently.
func TestSetMarkdownView_LeavesTheBufferAlone(t *testing.T) {
	tab := mdTab(t, "# Title\n\nbody\n")
	tab.InsertRune('x')
	before := tab.Buffer.String()
	rev, dirty, cur := tab.EditRev, tab.Dirty, tab.Cursor
	depth := tab.UndoDepth()

	tab.SetMarkdownView(true)
	tab.SetMarkdownView(false)

	if tab.Buffer.String() != before {
		t.Errorf("the buffer changed:\n got %q\nwant %q", tab.Buffer.String(), before)
	}
	if tab.EditRev != rev || tab.Dirty != dirty || tab.Cursor != cur {
		t.Errorf("tab state moved: rev %d→%d dirty %v→%v cursor %v→%v",
			rev, tab.EditRev, dirty, tab.Dirty, cur, tab.Cursor)
	}
	if tab.UndoDepth() != depth {
		t.Errorf("undo depth moved: %d → %d", depth, tab.UndoDepth())
	}
}

// TestSetMarkdownView_PreservesTheEditViewport pins why MDScroll is a
// separate counter: scrolling the preview must not rewrite the position
// the source view is restored to.
func TestSetMarkdownView_PreservesTheEditViewport(t *testing.T) {
	tab := mdTab(t, strings.Repeat("a line of prose\n", 200))
	tab.ScrollY = 57

	tab.SetMarkdownView(true)
	tab.MDScroll = 3
	tab.MDScrollBy(40, 500, 20)
	tab.SetMarkdownView(false)

	if tab.ScrollY != 57 {
		t.Errorf("ScrollY = %d, want 57 — the preview's scroll leaked into the source view", tab.ScrollY)
	}
}

// TestMarkdownRows_CachedUntilTheContentOrWidthMoves pins the memo. A
// re-render per frame would put an O(document) Chroma pass in the draw,
// which is the exact cost syntax.go's settle policy exists to avoid.
func TestMarkdownRows_CachedUntilTheContentOrWidthMoves(t *testing.T) {
	tab := mdTab(t, "# Title\n\nbody text\n")
	th := theme.Default()

	first := tab.MarkdownRows(th, 40)
	if &first[0] != &tab.MarkdownRows(th, 40)[0] {
		t.Error("a second call at the same width re-rendered")
	}
	if &first[0] == &tab.MarkdownRows(th, 30)[0] {
		t.Error("a width change did not re-flow")
	}
	tab.InsertRune('z')
	if &first[0] == &tab.MarkdownRows(th, 40)[0] {
		t.Error("an edit did not invalidate the cache")
	}
	tab.InvalidateMarkdown()
	if tab.mdValid {
		t.Error("InvalidateMarkdown left the cache marked valid")
	}
}

// TestMarkdownRows_RefusesAWindowTooNarrow pins the degradation: prose
// wrapped into a six-column column is unreadable, so the view declines
// and Render falls back to the source rather than painting a mess.
func TestMarkdownRows_RefusesAWindowTooNarrow(t *testing.T) {
	tab := mdTab(t, "# Title\n\nbody\n")
	if rows := tab.MarkdownRows(theme.Default(), 4); rows != nil {
		t.Errorf("got %d rows at width 4, want none", len(rows))
	}
}

// TestMDMaxScroll_KeepsTheOverscrollPad pins that the preview scrolls
// the way the source view does — the last row can be pulled toward the
// middle rather than stopping dead at the bottom.
func TestMDMaxScroll_KeepsTheOverscrollPad(t *testing.T) {
	tab := &Tab{Doc: &Doc{}}
	if got, want := tab.MDMaxScroll(100, 20), 90; got != want {
		t.Errorf("MDMaxScroll = %d, want %d", got, want)
	}
	// A document shorter than the viewport cannot scroll at all.
	if got := tab.MDMaxScroll(5, 20); got != 0 {
		t.Errorf("MDMaxScroll on a short document = %d, want 0", got)
	}
}

// TestMDScrollBy_Clamps pins both ends of the range.
func TestMDScrollBy_Clamps(t *testing.T) {
	tab := &Tab{Doc: &Doc{}}
	tab.MDScrollBy(-50, 100, 20)
	if tab.MDScroll != 0 {
		t.Errorf("scrolled above the top: %d", tab.MDScroll)
	}
	tab.MDScrollBy(9999, 100, 20)
	if want := tab.MDMaxScroll(100, 20); tab.MDScroll != want {
		t.Errorf("MDScroll = %d, want the clamp %d", tab.MDScroll, want)
	}
}

// TestRender_MarkdownViewDrawsTheDocumentNotTheSource is the end-to-end
// pin: with the view on, Tab.Render must paint prose — no hashes, no
// line-number gutter.
func TestRender_MarkdownViewDrawsTheDocumentNotTheSource(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatalf("init: %v", err)
	}
	defer scr.Fini()
	scr.SetSize(60, 20)

	tab := mdTab(t, "# Heading\n\nsome body text\n")
	tab.SetMarkdownView(true)
	tab.Render(scr, theme.Default(), 0, 0, 60, 20)

	screen := simText(scr, 60, 20)
	if strings.Contains(screen, "#") {
		t.Errorf("the source's hash was painted:\n%s", screen)
	}
	if !strings.Contains(screen, "Heading") || !strings.Contains(screen, "some body text") {
		t.Errorf("the document did not render:\n%s", screen)
	}
	if strings.Contains(screen, "  1 ") {
		t.Errorf("the line-number gutter was drawn in the preview:\n%s", screen)
	}
}

// TestRender_MarkdownViewOpensNearTheCursor pins the toggle's courtesy:
// the preview shows the passage that was being edited, not the top of a
// long file.
func TestRender_MarkdownViewOpensNearTheCursor(t *testing.T) {
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatalf("init: %v", err)
	}
	defer scr.Fini()
	scr.SetSize(60, 20)

	// Separate paragraphs, not one wall of text: consecutive non-blank
	// lines are ONE markdown paragraph, so a wall would render as a
	// single wrapped block whose rows all trace back to its first line.
	var b strings.Builder
	for i := 0; i < 300; i++ {
		b.WriteString("filler line\n\n")
	}
	b.WriteString("THE MARKER LINE\n")
	tab := mdTab(t, b.String())
	tab.MoveCursorTo(Position{Line: 600}, false)
	tab.SetMarkdownView(true)
	tab.Render(scr, theme.Default(), 0, 0, 60, 20)

	if !strings.Contains(simText(scr, 60, 20), "THE MARKER LINE") {
		t.Error("the preview opened at the top instead of near the cursor")
	}
}

// simText reads the simulation screen back as text, one line per row.
func simText(scr tcell.Screen, w, h int) string {
	var b strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, _, _, _ := scr.GetContent(x, y)
			b.WriteRune(r)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// mdBuiltin resolves a built-in theme by name for the palette tests.
func mdBuiltin(t *testing.T, name string) theme.Theme {
	t.Helper()
	spec, ok := theme.Find(theme.Builtins(), name)
	if !ok {
		t.Fatalf("no built-in theme %q", name)
	}
	th, err := spec.Resolve()
	if err != nil {
		t.Fatalf("resolve %s: %v", name, err)
	}
	return th
}

// TestMDPalette_TextRolesReadOnEveryBuiltin is the screenshot bug:
// Darcula painted inline code at 2.85:1 (syn-constant purple on the
// code slab), with h3/bullets and quotes under 4.5 across several
// themes. Every role that paints TEXT must reach inkFloor on the
// surface it actually sits on, in every built-in.
func TestMDPalette_TextRolesReadOnEveryBuiltin(t *testing.T) {
	for _, spec := range theme.Builtins() {
		th, err := spec.Resolve()
		if err != nil {
			t.Fatalf("resolve %s: %v", spec.Name, err)
		}
		pal := mdPaletteFor(th)
		floor := inkFloor(th)
		roles := map[string]tcell.Style{
			"inline": pal.inline, "code": pal.code, "h1": pal.h1, "h2": pal.h2,
			"h3": pal.h3, "quote": pal.quote, "link": pal.link, "image": pal.image,
			"meta": pal.meta, "tblHead": pal.tblHead, "bullet": pal.bullet,
			"check": pal.check, "note": pal.notes[mdNotePlain], "tip": pal.notes[mdNoteGood],
			"warning": pal.notes[mdNoteWarn], "danger": pal.notes[mdNoteBad],
		}
		for name, st := range roles {
			fg, bg, _ := st.Decompose()
			// 0.01 slack: the floor is itself a measured ratio, and
			// float rounding must not fail a colour sitting exactly on it.
			if c := theme.ContrastRatio(fg, bg); c < floor-0.01 {
				t.Errorf("%s: %s reads at %.2f:1, floor %.2f", spec.Name, name, c, floor)
			}
		}
	}
}

// TestMDPalette_BodyTextReachesItsTierOnEveryBuiltin pins the raised
// body target: the prose reaches mdBodyContrast in every built-in, the
// themes that used to sit under it (Darcula, Solarized) included.
func TestMDPalette_BodyTextReachesItsTierOnEveryBuiltin(t *testing.T) {
	for _, spec := range theme.Builtins() {
		th, err := spec.Resolve()
		if err != nil {
			t.Fatalf("resolve %s: %v", spec.Name, err)
		}
		fg, bg, _ := mdPaletteFor(th).base.Decompose()
		if c := theme.ContrastRatio(fg, bg); c < mdBodyContrast-0.01 {
			t.Errorf("%s: body text reads at %.2f:1, want %.1f", spec.Name, c, mdBodyContrast)
		}
	}
}

// TestMDPalette_ReadableColoursUntouched pins the other half: the lift
// only touches colours under their target. Tokyo Night's fg already
// clears the body tier, so its prose must keep the theme's exact colour.
func TestMDPalette_ReadableColoursUntouched(t *testing.T) {
	th := mdBuiltin(t, "tokyo-night")
	fg, _, _ := mdPaletteFor(th).base.Decompose()
	if fg != th.Text {
		t.Errorf("readable body text was altered: %v, want %v", fg, th.Text)
	}
}

// TestMDPalette_ProseWearsNoSyntaxHue is the magenta bug: Darcula's
// #9876aa (accent-soft and syn-constant) tinted inline code, h2 rules,
// h3s, bullets and the quote bar. Inline code must be the code slab's
// neutral ink, and the heading structure must share the one accent.
func TestMDPalette_ProseWearsNoSyntaxHue(t *testing.T) {
	th := mdBuiltin(t, "darcula")
	pal := mdPaletteFor(th)
	if pal.inline != pal.code {
		t.Errorf("inline code %v differs from the slab's neutral ink %v", pal.inline, pal.code)
	}
	accent, _, _ := pal.h1.Decompose()
	for name, st := range map[string]tcell.Style{
		"h3": pal.h3, "rule2": pal.rule2, "bullet": pal.bullet,
	} {
		if fg, _, _ := st.Decompose(); fg != accent {
			t.Errorf("%s = %v, want the heading accent %v", name, fg, accent)
		}
	}
	if fg, _, _ := pal.bar.Decompose(); fg != th.Accent {
		t.Errorf("quote bar = %v, want the raw accent %v", fg, th.Accent)
	}
}

// TestInkFloor_FollowsAnUnreachableBody pins the carve-out: on a mid-grey
// background even pure white cannot reach the targets, so the floor drops
// to what the body achieves and headings are never aimed past the prose.
// A normal theme gets the plain target.
func TestInkFloor_FollowsAnUnreachableBody(t *testing.T) {
	grey := theme.Theme{
		BG:   tcell.NewRGBColor(0x80, 0x80, 0x80),
		Text: tcell.NewRGBColor(0xf0, 0xf0, 0xf0),
	}
	body := theme.ContrastRatio(mdBodyInk(grey), grey.BG)
	if body >= mdInkContrast {
		t.Fatalf("fixture premise gone: body reaches %.2f:1 on mid-grey", body)
	}
	if f := inkFloor(grey); f != body {
		t.Errorf("floor = %.2f, want body contrast %.2f", f, body)
	}
	if f := inkFloor(mdBuiltin(t, "tokyo-night")); f != mdInkContrast {
		t.Errorf("high-contrast theme floor = %.2f, want %.1f", f, mdInkContrast)
	}
}

// TestMDLayout_MeasureCentresAWidePane pins the reading measure: a wide pane
// centres the column, a narrow one and a tab without a measure are as ever.
func TestMDLayout_MeasureCentresAWidePane(t *testing.T) {
	plain, page := &Tab{Doc: &Doc{}}, &Tab{Doc: &Doc{}, MDMeasure: 80}
	for _, c := range []struct {
		tab         *Tab
		pane        int
		left, width int
	}{{plain, 122, 1, 120}, {page, 122, 21, 80}, {page, 82, 1, 80}, {page, 60, 1, 58}, {nil, 60, 1, 58}} {
		if l, w := c.tab.MDLayout(c.pane); l != c.left || w != c.width {
			t.Errorf("MDLayout(%d) = %d, %d, want %d, %d", c.pane, l, w, c.left, c.width)
		}
	}
}

// TestMDScrollToLine_WaitsForTheDraw pins a saved place: MDTopLine answers
// with it at once, the draw turns it into a row, and a later scroll wins.
func TestMDScrollToLine_WaitsForTheDraw(t *testing.T) {
	tab := &Tab{Doc: &Doc{Path: "/x/a.md", Buffer: &Buffer{Lines: strings.Split(strings.Repeat("para\n\n", 60), "\n")}}, mdView: true}
	rows := tab.MarkdownRows(theme.Default(), 60)
	tab.MDScrollToLine(40)
	if tab.MDScroll != 0 || tab.MDTopLine(rows) != 40 {
		t.Fatalf("before: scroll %d, top line %d", tab.MDScroll, tab.MDTopLine(rows))
	}
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	tab.Render(scr, theme.Default(), 0, 0, 62, 10)
	if tab.MDTopLine(rows) != 40 || rows[tab.MDScroll].Src != 40 {
		t.Errorf("after: scroll %d, top line %d", tab.MDScroll, tab.MDTopLine(rows))
	}
	tab.MDScrollToLine(10)
	tab.MDScrollTo(3)
	if got := tab.MDTopLine(rows); got != 4 { // row 3 is the blank above line 4
		t.Errorf("a scroll should drop the pending place, the top line is %d", got)
	}
}
