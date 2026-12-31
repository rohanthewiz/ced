// =============================================================================
// File: internal/app/contextmenu_test.go
// Author: Rohan Allison
// =============================================================================

// Tests for the editor's right-click context menu: open/decline routing,
// the caret-placement contract (click sets the caret unless it lands in
// the selection), row gating, the word-under-caret seed, and the armed
// selection-vs-paste compare flow.

package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cats"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/lsp"
	"github.com/rohanthewiz/ced/internal/readme"
	"github.com/rohanthewiz/ced/internal/spell"
)

// openEditorContextAt right-clicks the editor at buffer-ish local
// coordinates and returns the opened modal, failing the test when the
// click was declined.
func openEditorContextAt(t *testing.T, a *App, lx, ly int) *editorContextModal {
	t.Helper()
	ex, ey, _, _ := a.editorRect()
	if !a.tryEditorContextClick(ex+lx, ey+ly) {
		t.Fatalf("context click at local (%d,%d) declined", lx, ly)
	}
	m, ok := a.modal.(*editorContextModal)
	if !ok {
		t.Fatalf("expected editorContextModal, got %T", a.modal)
	}
	return m
}

// contextRowIndex finds the row whose label starts with prefix, or -1.
func contextRowIndex(m *editorContextModal, prefix string) int {
	for i, it := range m.items {
		if strings.HasPrefix(it.label, prefix) {
			return i
		}
	}
	return -1
}

func TestEditorContextClickOpensAndPlacesCaret(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "ctx.go", "package main\n\nfunc hello() {}\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()

	ex, ey, ew, eh := a.editorRect()
	want, ok := tab.HitTest(8, 2, ew, eh)
	if !ok {
		t.Fatal("hit test failed on known content")
	}
	m := openEditorContextAt(t, a, 8, 2)
	if tab.Cursor != want {
		t.Fatalf("caret should follow the click: got %+v want %+v", tab.Cursor, want)
	}
	// The popup anchors at (or near) the click point.
	mx, my, _, _ := m.rect(a)
	if mx < 0 || my < 0 || mx >= ex+ew || my >= ey+eh+2 {
		t.Fatalf("popup anchored off-screen: (%d,%d)", mx, my)
	}
}

func TestEditorContextClickDeclinedWithoutTab(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	ex, ey, _, _ := a.editorRect()
	if a.tryEditorContextClick(ex+2, ey+2) {
		t.Fatal("context click should decline with no tab open")
	}
}

func TestEditorContextClickInsideSelectionKeepsIt(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "sel.txt", "alpha beta gamma\nsecond line\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()

	// Select "beta" by hand and right-click inside it.
	tab.Anchor = editor.Position{Line: 0, Col: 6}
	tab.Cursor = editor.Position{Line: 0, Col: 10}
	_, _, ew, eh := a.editorRect()
	// Find the local x that maps to buffer col 8 (inside the selection).
	lx := -1
	for x := 0; x < ew; x++ {
		if pos, ok := tab.HitTest(x, 0, ew, eh); ok && pos.Line == 0 && pos.Col == 8 {
			lx = x
			break
		}
	}
	if lx < 0 {
		t.Fatal("could not locate buffer col 8 on screen")
	}
	openEditorContextAt(t, a, lx, 0)
	if !tab.HasSelection() || tab.SelectionText() != "beta" {
		t.Fatalf("selection should survive a right-click inside it; got %q", tab.SelectionText())
	}
}

func TestEditorContextCopyAndSearchRows(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "copy.txt", "alpha beta gamma\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 6}
	tab.Cursor = editor.Position{Line: 0, Col: 10}

	m := openEditorContextAt(t, a, 2, 0) // outside the selection…
	// …which moved the caret and dropped it. Re-select for the row test.
	if tab.HasSelection() {
		t.Fatal("click outside the selection should have collapsed it")
	}
	a.closeModal()
	tab.Anchor = editor.Position{Line: 0, Col: 6}
	tab.Cursor = editor.Position{Line: 0, Col: 10}
	// Find the local x that maps to buffer col 8 — inside the selection
	// (the gutter shifts screen x against buffer col).
	_, _, ew, eh := a.editorRect()
	lx := -1
	for x := 0; x < ew; x++ {
		if pos, ok := tab.HitTest(x, 0, ew, eh); ok && pos.Line == 0 && pos.Col == 8 {
			lx = x
			break
		}
	}
	if lx < 0 {
		t.Fatal("could not locate buffer col 8 on screen")
	}
	m = openEditorContextAt(t, a, lx, 0) // inside this time

	// The search row is seeded from the selection and says so.
	si := contextRowIndex(m, "Search project for")
	if si < 0 {
		t.Fatalf("no search row; rows: %v", labelsOf(m))
	}
	if !strings.Contains(m.items[si].label, `"beta"`) {
		t.Fatalf("search row should quote the selection: %q", m.items[si].label)
	}

	ci := contextRowIndex(m, "Copy")
	if ci < 0 {
		t.Fatal("no Copy row")
	}
	m.hover = ci
	m.activate(a)
	if a.clipBuf != "beta" {
		t.Fatalf("Copy row should copy the selection; clip = %q", a.clipBuf)
	}
	if a.modal != nil {
		t.Fatal("activating a row should close the popup")
	}
}

// TestEditorContextSelectAllRow pins the right-click Select all row: it is
// in the fixed vocabulary, enabled, and selects the whole buffer — even
// though the right-click itself just collapsed any selection by moving
// the caret to the click point.
func TestEditorContextSelectAllRow(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "all.txt", "alpha beta\ngamma\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()

	m := openEditorContextAt(t, a, 2, 0)
	i := contextRowIndex(m, "Select all")
	if i < 0 {
		t.Fatalf("no Select all row; rows: %v", labelsOf(m))
	}
	if !m.items[i].enabled(a) {
		t.Fatal("Select all row should be enabled on a text tab")
	}
	m.hover = i
	m.activate(a)
	if a.modal != nil {
		t.Fatal("activating Select all should close the popup")
	}
	if got := tab.SelectionText(); got != "alpha beta\ngamma\n" {
		t.Fatalf("selection = %q, want the whole buffer", got)
	}
}

// labelsOf lists the popup's row labels for failure messages.
func labelsOf(m *editorContextModal) []string {
	out := make([]string, len(m.items))
	for i, it := range m.items {
		out[i] = it.label
	}
	return out
}

func TestEditorContextDisabledRowSwallowsActivate(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "dim.txt", "words here\n")
	a := newTestApp(t, root)
	a.openFile(p) // lsp.dead in tests → LSP rows disabled

	m := openEditorContextAt(t, a, 1, 0)
	gi := contextRowIndex(m, "Go to definition")
	if gi < 0 {
		t.Fatal("no Go to definition row")
	}
	if m.items[gi].enabled(a) {
		t.Fatal("LSP row should be disabled with no server")
	}
	m.hover = gi
	m.activate(a)
	if a.modal == nil {
		t.Fatal("activating a disabled row should keep the popup open")
	}
}

func TestWordAt(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "w.txt", "foo bar_baz  qux\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()

	cases := []struct {
		col  int
		want string
	}{
		{0, "foo"}, {2, "foo"}, {3, "foo"}, // end-of-word col still finds it
		{5, "bar_baz"}, {11, "bar_baz"},
		{12, ""}, // whitespace gap
		{14, "qux"},
	}
	for _, c := range cases {
		got := wordAt(tab, editor.Position{Line: 0, Col: c.col})
		if got != c.want {
			t.Errorf("wordAt col %d = %q, want %q", c.col, got, c.want)
		}
	}
}

func TestPosInSelection(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "ps.txt", "0123456789\nabcdefghij\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()

	// Reversed anchor/cursor must behave identically to forward.
	tab.Anchor = editor.Position{Line: 1, Col: 4}
	tab.Cursor = editor.Position{Line: 0, Col: 2}

	in := []editor.Position{{Line: 0, Col: 2}, {Line: 0, Col: 9}, {Line: 1, Col: 0}, {Line: 1, Col: 3}}
	out := []editor.Position{{Line: 0, Col: 1}, {Line: 1, Col: 4}, {Line: 1, Col: 9}}
	for _, pos := range in {
		if !posInSelection(tab, pos) {
			t.Errorf("%+v should be inside the selection", pos)
		}
	}
	for _, pos := range out {
		if posInSelection(tab, pos) {
			t.Errorf("%+v should be outside the selection", pos)
		}
	}
}

func TestCompareSelectionWithPaste(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "cmp.txt", "one\ntwo\nthree\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 1, Col: 3} // "one\ntwo"

	a.compareSelectionWithPaste()
	if !a.compare.open || !a.compare.awaitPaste || a.compare.selPending == nil {
		t.Fatal("compare panel should be open and armed for the selection")
	}

	a.compareInsertPaste("one\nTWO")
	if a.compare.awaitPaste || a.compare.selPending != nil {
		t.Fatal("paste arrival should disarm the snapshot")
	}
	if a.compare.newLabel != "selection" {
		t.Fatalf("new side should be labeled selection, got %q", a.compare.newLabel)
	}
	if a.compare.identical {
		t.Fatal("differing texts should not report identical")
	}
	joined := strings.Join(a.compare.lines, "\n")
	if !strings.Contains(joined, "-TWO") || !strings.Contains(joined, "+two") {
		t.Fatalf("diff should show the changed line; got:\n%s", joined)
	}
	// A snapshot compare has nothing to refresh — ⟳ must be a no-op.
	before := strings.Join(a.compare.lines, "\n")
	tab.InsertString("mutate the buffer")
	a.compareRefresh()
	if strings.Join(a.compare.lines, "\n") != before {
		t.Fatal("refresh must not recompute a snapshot-vs-snapshot diff")
	}
}

func TestCompareSelectionIdenticalPaste(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "same.txt", "same text\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 9}

	a.compareSelectionWithPaste()
	a.compareInsertPaste("same text")
	if !a.compare.identical {
		t.Fatal("identical selection and paste should report identical")
	}
}

func TestCloseComparePanelDisarmsSelection(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "dis.txt", "abc\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 3}

	a.compareSelectionWithPaste()
	a.closeComparePanel()
	if a.compare.selPending != nil {
		t.Fatal("closing the panel must drop the armed selection snapshot")
	}
}

func TestPlaceContextSizedFlips(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	// Bottom-right corner: the popup must flip up and left to stay on.
	cx, cy := a.placeContextSized(a.width-1, a.height-1, 10, 30)
	if cx+30 > a.width || cy+12 > a.height {
		t.Fatalf("popup runs off screen: origin (%d,%d)", cx, cy)
	}
	// Top-left corner: no flip, clamped at zero.
	cx, cy = a.placeContextSized(0, 0, 10, 30)
	if cx != 0 || cy != 0 {
		t.Fatalf("expected origin (0,0), got (%d,%d)", cx, cy)
	}
}

// TestEditorContext_PreviewRowOnMarkdownOnly pins the conditional
// append: a document offers Preview, a source file does not carry a
// permanently dead row for a viewer that could never render it.
func TestEditorContext_PreviewRowOnMarkdownOnly(t *testing.T) {
	root := t.TempDir()
	md := writeStatusTestFile(t, root, "doc.md", "# Title\n\nbody text\n")
	code := writeStatusTestFile(t, root, "code.go", "package main\n")
	a := newTestApp(t, root)

	a.openFile(md)
	m := openEditorContextAt(t, a, 1, 0)
	if contextRowIndex(m, "Preview") < 0 {
		t.Errorf("markdown file has no Preview row: %v", labelsOf(m))
	}
	a.closeModal()

	a.openFile(code)
	m = openEditorContextAt(t, a, 1, 0)
	if contextRowIndex(m, "Preview") >= 0 {
		t.Errorf("Preview offered on a .go file: %v", labelsOf(m))
	}
}

// TestEditorContext_InsidePreviewOffersOnlyTheWayOut pins the short popup: a
// rendered document has no caret for the code verbs to aim at. Stop Preview is the
// row a reader who arrived from the tree needs, and it comes first; under it, the
// source beside the page.
func TestEditorContext_InsidePreviewOffersOnlyTheWayOut(t *testing.T) {
	root := t.TempDir()
	md := writeStatusTestFile(t, root, "doc.md", "# Title\n\nbody text\n")
	a := newTestApp(t, root)
	a.openFile(md)
	a.toggleMarkdownView()

	m := openEditorContextAt(t, a, 1, 0)
	if got := strings.Join(labelsOf(m), "|"); got != "Stop Preview|"+splitLabel {
		t.Fatalf("preview popup should be exactly the way out and the split, got %v", got)
	}
	m.activate(a)
	if a.markdownTab() != nil {
		t.Error("Stop Preview left the tab in preview")
	}
}

// TestEditorContext_PreviewRowTogglesIn pins the other direction: the
// row on a source view turns the preview on, so the pair is reachable
// from the editor body alone.
func TestEditorContext_PreviewRowTogglesIn(t *testing.T) {
	root := t.TempDir()
	md := writeStatusTestFile(t, root, "doc.md", "# Title\n\nbody text\n")
	a := newTestApp(t, root)
	a.openFile(md)

	m := openEditorContextAt(t, a, 1, 0)
	i := contextRowIndex(m, "Preview")
	if i < 0 {
		t.Fatalf("no Preview row: %v", labelsOf(m))
	}
	m.hover = i
	m.activate(a)
	if a.markdownTab() == nil {
		t.Error("the Preview row did not turn the preview on")
	}
}

// TestEditorContext_FormatFileRowSitsUnderSoftWrap pins the row's place
// and that it runs the ≡ File verb: directly under Soft Wrap (no split
// between — one "this file's shape" run), and on a JSON file the click
// formats the file on disk and the buffer adopts the result.
func TestEditorContext_FormatFileRowSitsUnderSoftWrap(t *testing.T) {
	useTestTrustFile(t)
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "data.json", `{"a":1,"b":[2,3]}`)
	a := newTestApp(t, root)
	a.openFile(p)

	m := openEditorContextAt(t, a, 1, 0)
	wrap, fmtRow := contextRowIndex(m, "Soft Wrap"), contextRowIndex(m, "Format file")
	if wrap < 0 || fmtRow != wrap+1 {
		t.Fatalf("Format file at %d, want directly under Soft Wrap (%d): %v", fmtRow, wrap, labelsOf(m))
	}
	if !m.items[fmtRow].usable(a) {
		t.Fatal("Format file is dimmed on a saved text file")
	}
	m.hover = fmtRow
	m.activate(a)

	ev := waitForFormatEvent(t, a)
	if ev.err != nil {
		t.Fatalf("format err: %v", ev.err)
	}
	a.handleFormatDone(ev)
	const want = "{\n  \"a\": 1,\n  \"b\": [\n    2,\n    3\n  ]\n}\n"
	if got, _ := os.ReadFile(p); string(got) != want {
		t.Fatalf("disk:\ngot  %q\nwant %q", got, want)
	}
	if got := a.activeTabPtr().Buffer.String(); got != want {
		t.Fatalf("buffer:\ngot  %q\nwant %q", got, want)
	}
}

// TestEditorContext_FormatFileRowExplainsUntitled pins the row's refusal:
// on a buffer with no file it stays live and the click says why (save
// first) rather than the row dimming with no reason given.
func TestEditorContext_FormatFileRowExplainsUntitled(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab, _ := editor.NewTab("")
	a.tabs = append(a.tabs, tab)
	a.activeTab = 0

	m := openEditorContextAt(t, a, 1, 0)
	i := contextRowIndex(m, "Format file")
	if i < 0 {
		t.Fatalf("no Format file row on an untitled buffer: %v", labelsOf(m))
	}
	if !m.items[i].usable(a) {
		t.Fatal("Format file is dimmed on an untitled buffer; it should explain instead")
	}
	a.statusMsg = ""
	m.hover = i
	m.activate(a)
	if !strings.Contains(a.statusMsg, "Save the file first") {
		t.Errorf("statusMsg = %q, want the save-first explanation", a.statusMsg)
	}
}

// TestEditorContextLeadsWithConflictRows pins the conflict rows' place:
// a right-click inside a live conflict opens with the ways to settle it,
// ahead of the code vocabulary; outside one they are absent.
func TestEditorContextLeadsWithConflictRows(t *testing.T) {
	a, _ := conflictTestApp(t, "a.go")
	m := openEditorContextAt(t, a, 8, 2) // inside the block (line 2: current side)
	if m.items[0].label != "Accept current" || m.items[1].label != "Accept incoming" {
		t.Errorf("first rows = %q, %q", m.items[0].label, m.items[1].label)
	}
	a.closeModal()
	m = openEditorContextAt(t, a, 8, 0) // line 0: outside
	if contextRowIndex(m, "Accept") >= 0 {
		t.Error("conflict rows offered outside a conflict")
	}
}

// TestEditorContextMenuWidth_SharesTheTreeRule pins every editor-chassis
// popup (editor, preview, tab, group, problems, git log, conflicts) to
// the tree popup's sizing: the classic width as a floor, grown to the
// widest label, clamped to a measured screen — so no row can run over
// the right border and the menus can't drift apart again.
func TestEditorContextMenuWidth_SharesTheTreeRule(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if got := a.editorContextMenuWidth([]editorContextItem{{label: "Stop Preview"}}); got != contextMenuWidth {
		t.Fatalf("short label: width %d, want the floor %d", got, contextMenuWidth)
	}
	long := "Delete (both sides deleted it)"
	items := []editorContextItem{{label: "Copy path"}, {label: long}}
	if got := a.editorContextMenuWidth(items); got != runeLen(long)+6 {
		t.Fatalf("long label: width %d, want %d", got, runeLen(long)+6)
	}
	if got, want := a.editorContextMenuWidth(items), a.contextMenuWidthFor([]contextItem{{label: long}}); got != want {
		t.Fatalf("editor chassis %d != tree chassis %d for the same label", got, want)
	}
	a.width = 15
	if got := a.editorContextMenuWidth(items); got != 15 {
		t.Fatalf("narrow screen: width %d, want 15", got)
	}
}

// TestCtxScroll_OffsetRevealAndScrollBy pins the clipped-popup window
// arithmetic: the stored offset is re-clamped on every read, reveal moves
// it only as far as the target row needs, and scrollBy never runs past
// either end.
func TestCtxScroll_OffsetRevealAndScrollBy(t *testing.T) {
	var s ctxScroll
	// 20 items, 6 visible: valid offsets are 0..14.
	s.top = 99
	if got := s.offset(20, 6); got != 14 {
		t.Fatalf("offset should clamp to count-rows: got %d want 14", got)
	}
	s.top = -3
	if got := s.offset(20, 6); got != 0 {
		t.Fatalf("offset should floor at 0: got %d", got)
	}
	// Everything fits: always 0, whatever is stored.
	s.top = 4
	if got := s.offset(5, 9); got != 0 {
		t.Fatalf("a popup that fits never scrolls: got %d", got)
	}

	s.top = 0
	s.reveal(3, 20, 6) // already on screen
	if s.top != 0 {
		t.Fatalf("reveal of a visible row moved the window to %d", s.top)
	}
	s.reveal(10, 20, 6) // below: lands as the last visible row
	if s.top != 5 {
		t.Fatalf("reveal below: top = %d, want 5", s.top)
	}
	s.reveal(2, 20, 6) // above: lands as the first visible row
	if s.top != 2 {
		t.Fatalf("reveal above: top = %d, want 2", s.top)
	}

	s.scrollBy(100, 20, 6)
	if s.top != 14 {
		t.Fatalf("scrollBy past the end: top = %d, want 14", s.top)
	}
	s.scrollBy(-100, 20, 6)
	if s.top != 0 {
		t.Fatalf("scrollBy past the start: top = %d, want 0", s.top)
	}
}

// TestCtxMenuRows_ClipsToWindow pins the visible-row count: all items
// when they fit below the anchor, the window's remainder when they do
// not, and never less than one row.
func TestCtxMenuRows_ClipsToWindow(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 12
	if got := a.ctxMenuRows(0, 5); got != 5 {
		t.Fatalf("fits: got %d want 5", got)
	}
	if got := a.ctxMenuRows(0, 18); got != 10 {
		t.Fatalf("clipped at row 0: got %d want 10", got)
	}
	if got := a.ctxMenuRows(4, 18); got != 6 {
		t.Fatalf("clipped at row 4: got %d want 6", got)
	}
	a.height = 2
	if got := a.ctxMenuRows(0, 18); got != 1 {
		t.Fatalf("degenerate window should still show one row: got %d", got)
	}
}

// TestPlaceContextSized_TallMenuStaysOnScreen is the N-039 regression: a
// menu taller than the window used to be placed by its FULL height, clamp
// to row 0 and run off the bottom. Placed by the clipped height, its box
// now ends inside the window wherever the click landed.
func TestPlaceContextSized_TallMenuStaysOnScreen(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 14
	for _, y := range []int{0, 5, 13} {
		_, cy := a.placeContextSized(10, y, 18, 30)
		h := a.ctxMenuRows(cy, 18) + 2
		if cy < 0 || cy+h > a.height {
			t.Fatalf("click row %d: popup rows %d..%d leave a %d-row window", y, cy, cy+h-1, a.height)
		}
	}
}

// longEditorMenu opens a synthetic editorContextModal of n enabled rows
// anchored at (x, y) through the real placement, so the popup is clipped
// exactly as a real overlong menu would be. Each row records its label in
// *ran when it runs.
func longEditorMenu(a *App, n, x, y int, ran *string) *editorContextModal {
	items := make([]editorContextItem, n)
	for i := range items {
		label := "row " + itoa(i)
		items[i] = editorContextItem{label: label, enabled: alwaysTrue,
			action: func(*App) { *ran = label }}
	}
	w := a.editorContextMenuWidth(items)
	cx, cy := a.placeContextSized(x, y, n, w)
	m := &editorContextModal{x: cx, y: cy, w: w, items: items}
	a.openModal(m)
	return m
}

// TestEditorContextModal_ScrollsWhenTallerThanTheWindow drives the
// editor chassis at the smallest window ced draws (minHeight) with more
// rows than fit — reachable today by the editor menu on a conflict inside
// cats, with a bookmark and a search word. The box stays on screen, ▼
// announces the rest, the arrows reach the last row with the window
// following, and ▲ then says the top has scrolled away.
func TestEditorContextModal_ScrollsWhenTallerThanTheWindow(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = minHeight
	ran := ""
	m := longEditorMenu(a, 30, 10, 10, &ran)
	mx, my, mw, mh := m.rect(a)
	if my < 0 || my+mh > a.height {
		t.Fatalf("menu rows %d..%d leave a %d-row window", my, my+mh-1, a.height)
	}
	if mh-2 >= len(m.items) {
		t.Fatalf("test needs a clipped menu: %d rows shown of %d", mh-2, len(m.items))
	}
	a.draw()
	if top := screenRow(t, a, my, mx, mw); strings.Contains(top, "▲") {
		t.Fatalf("nothing is hidden above yet, top border = %q", top)
	}
	if bottom := screenRow(t, a, my+mh-1, mx, mw); !strings.Contains(bottom, "▼") {
		t.Fatalf("bottom border should announce hidden rows, got %q", bottom)
	}

	// Walk to the end with the keyboard; the window must follow.
	for range m.items {
		m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	}
	if m.hover != len(m.items)-1 {
		t.Fatalf("Down should reach the last row, hover = %d", m.hover)
	}
	a.draw()
	if got := screenRow(t, a, my+mh-2, mx, mw); !strings.Contains(got, "row 29") {
		t.Fatalf("hovered last row should sit on the popup's last line, got %q", got)
	}
	if top := screenRow(t, a, my, mx, mw); !strings.Contains(top, "▲") {
		t.Fatalf("top border should announce rows scrolled away, got %q", top)
	}
	if bottom := screenRow(t, a, my+mh-1, mx, mw); strings.Contains(bottom, "▼") {
		t.Fatalf("nothing is hidden below any more, bottom border = %q", bottom)
	}
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if ran != "row 29" {
		t.Fatalf("Enter on the scrolled-to row ran %q", ran)
	}
}

// TestEditorContextModal_WheelAndBorderPage pins the two pointer doors
// into a clipped popup: the wheel scrolls it with the hover re-read under
// the pointer, and a press on a ▼/▲ border turns a page without closing
// the menu or running a row.
func TestEditorContextModal_WheelAndBorderPage(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = minHeight
	ran := ""
	m := longEditorMenu(a, 60, 0, 0, &ran)
	mx, my, mw, mh := m.rect(a)
	rows := mh - 2

	m.handleMouse(a, mx+3, my+1, tcell.WheelDown)
	if got := m.scroll.offset(60, rows); got != wheelLines {
		t.Fatalf("wheel down: offset %d, want %d", got, wheelLines)
	}
	if m.hover != wheelLines {
		t.Fatalf("hover should follow the pointer's new row: got %d", m.hover)
	}
	// The wheel outside the popup leaves it alone.
	m.handleMouse(a, mx+mw+5, my+1, tcell.WheelDown)
	if got := m.scroll.offset(60, rows); got != wheelLines {
		t.Fatalf("wheel outside moved the popup to %d", got)
	}

	m.handleMouse(a, mx+mw/2, my+mh-1, tcell.Button1) // ▼ border
	if a.modal != m || ran != "" {
		t.Fatalf("border press must page, not close or run (modal %T, ran %q)", a.modal, ran)
	}
	if got := m.scroll.offset(60, rows); got != wheelLines+rows-1 {
		t.Fatalf("border page down: offset %d, want %d", got, wheelLines+rows-1)
	}
	m.handleMouse(a, mx+mw/2, my, tcell.Button1) // ▲ border
	if got := m.scroll.offset(60, rows); got != wheelLines {
		t.Fatalf("border page up: offset %d, want %d", got, wheelLines)
	}

	// A press on a body row runs the item drawn THERE, not items[row].
	m.handleMouse(a, mx+3, my+2, tcell.Button1)
	if want := "row " + itoa(wheelLines+1); ran != want {
		t.Fatalf("click ran %q, want %q", ran, want)
	}
}

// TestTreeContext_ScrollsWhenTallerThanTheWindow pins the tree's menu,
// which shares ctxScroll: an overlong row list clips to the window, the
// arrows keep the hover visible, ▲ appears once the top scrolls away,
// and Enter runs the row the user scrolled to.
func TestTreeContext_ScrollsWhenTallerThanTheWindow(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = minHeight
	ran := ""
	items := make([]contextItem, 30)
	for i := range items {
		label := "row " + itoa(i)
		items[i] = contextItem{label: label, action: func(*App, *filetree.Node) { ran = label }}
	}
	cx, cy := a.placeContextSized(5, 5, len(items), 30)
	m := &contextModal{x: cx, y: cy, w: 30, node: a.tree.Root, items: items}
	a.openModal(m)
	mx, my, mw, mh := m.rect(a)
	if my+mh > a.height || mh-2 >= len(m.items) {
		t.Fatalf("want a clipped, on-screen popup: rows %d..%d of %d, %d items",
			my, my+mh-1, a.height, len(m.items))
	}
	for range m.items {
		m.handleKey(a, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	}
	a.draw()
	if got := screenRow(t, a, my+mh-2, mx, mw); !strings.Contains(got, "row 29") {
		t.Fatalf("last row should be drawn on the popup's last line, got %q", got)
	}
	if top := screenRow(t, a, my, mx, mw); !strings.Contains(top, "▲") {
		t.Fatalf("top border should announce rows scrolled away, got %q", top)
	}
	m.handleKey(a, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if ran != "row 29" {
		t.Fatalf("Enter on the scrolled-to row ran %q", ran)
	}
}

// openEditorGitPicker right-clicks local (lx, ly), runs the popup's
// "Git…" row and returns the picker it opened.
func openEditorGitPicker(t *testing.T, a *App, lx, ly int) *paletteModal {
	t.Helper()
	m := openEditorContextAt(t, a, lx, ly)
	i := contextRowIndex(m, "Git…")
	if i < 0 {
		t.Fatalf("no Git… row; rows: %v", labelsOf(m))
	}
	m.hover = i
	m.activate(a)
	pm, ok := a.modal.(*paletteModal)
	if !ok {
		t.Fatalf("modal after the Git… row = %T, want the picker", a.modal)
	}
	return pm
}

// TestEditorContextGitRow pins the right-click repo door (N-081): absent
// outside a git work tree (no dead rows), ONE "Git…" row last inside
// one — the four git verbs no longer sit in the popup themselves — and
// its picker is titled with the clicked line, ends Git status then New
// branch, and New branch opens the same prompt as the ≡ Git row.
func TestEditorContextGitRow(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "br.txt", "alpha\n")
	a := newTestApp(t, root)
	a.openFile(p)

	m := openEditorContextAt(t, a, 1, 0)
	if i := contextRowIndex(m, "Git"); i >= 0 {
		t.Fatalf("Git… offered outside a repo: %v", labelsOf(m))
	}
	a.closeModal()

	a.gitIsRepo = true
	m = openEditorContextAt(t, a, 1, 0)
	if i := contextRowIndex(m, "Git…"); i != len(m.items)-1 {
		t.Fatalf("Git… row at %d, want last; rows: %v", i, labelsOf(m))
	}
	for _, folded := range []string{"Show change", "Blame this line", "Git status", "New branch"} {
		if i := contextRowIndex(m, folded); i >= 0 {
			t.Fatalf("%q still in the popup; it belongs in the Git… picker: %v", folded, labelsOf(m))
		}
	}
	a.closeModal()

	pm := openEditorGitPicker(t, a, 1, 0)
	if pm.title != "Git · br.txt:1" {
		t.Errorf("picker title = %q, want it to name the clicked line", pm.title)
	}
	rows := pickerRows(t, a)
	if n := len(rows); n < 2 || rows[n-2] != "Git status…" || rows[n-1] != "New branch…" {
		t.Fatalf("picker rows = %v, want …, Git status…, New branch…", rows)
	}
	pickByLabel(t, a, "New branch")
	pr, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("modal after New branch = %T, want the New branch prompt", a.modal)
	}
	if pr.title != "New branch" {
		t.Fatalf("prompt title = %q, want New branch", pr.title)
	}
}

// TestEditorGitPicker_UntitledBuffer pins the picker's shape on a buffer
// with no file: no line to name in the title, and no Blame row — an
// untitled buffer has no history — but the two repo rows remain.
func TestEditorGitPicker_UntitledBuffer(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	tab, _ := editor.NewTab("")
	a.tabs = append(a.tabs, tab)
	a.activeTab = 0
	a.editorGitPicker(tab)
	pm, ok := a.modal.(*paletteModal)
	if !ok {
		t.Fatalf("modal = %T, want the picker", a.modal)
	}
	if pm.title != "Git" {
		t.Errorf("title = %q, want plain Git", pm.title)
	}
	if got := strings.Join(pickerRows(t, a), " | "); got != "Git status… | New branch…" {
		t.Errorf("rows = %q, want only the repo rows", got)
	}
}

// TestEditorContextGitStatusRow runs "Git status…" from the right-click
// Git… picker against a real repo: the popup and then the picker give up
// the modal slot first, so the report (which declines an occupied slot)
// lands in the info modal.
func TestEditorContextGitStatusRow(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	p := writeStatusTestFile(t, repo, "st.txt", "alpha\n")
	a := newTestApp(t, repo)
	a.refreshGitStatus()
	a.openFile(p)

	openEditorGitPicker(t, a, 1, 0)
	pickByLabel(t, a, "Git status")
	pumpAppEvents(t, a, func() bool {
		cm, ok := a.modal.(*confirmModal)
		return ok && cm.info
	})
	if cm := a.modal.(*confirmModal); cm.title != "Git status" {
		t.Fatalf("info title = %q, want Git status", cm.title)
	}
}

// localXForCol finds the editor-local screen x that maps to buffer
// (line 0, col), so a right-click can land inside a selection whatever
// the gutter width.
func localXForCol(t *testing.T, a *App, tab *editor.Tab, col int) int {
	t.Helper()
	_, _, ew, eh := a.editorRect()
	for x := 0; x < ew; x++ {
		if pos, ok := tab.HitTest(x, 0, ew, eh); ok && pos.Line == 0 && pos.Col == col {
			return x
		}
	}
	t.Fatalf("could not locate buffer col %d on screen", col)
	return -1
}

// TestEditorContextToggleCommentRow pins the right-click comment row:
// offered only where the language has a line-comment prefix, and
// activating it comments the clicked line.
func TestEditorContextToggleCommentRow(t *testing.T) {
	root := t.TempDir()
	txt := writeStatusTestFile(t, root, "plain.txt", "alpha\n")
	src := writeStatusTestFile(t, root, "code.go", "package main\n")
	a := newTestApp(t, root)

	a.openFile(txt)
	m := openEditorContextAt(t, a, 1, 0)
	if i := contextRowIndex(m, "Toggle line comment"); i >= 0 {
		t.Fatalf("comment row offered on a .txt: %v", labelsOf(m))
	}
	a.closeModal()

	a.openFile(src)
	tab := a.activeTabPtr()
	m = openEditorContextAt(t, a, 1, 0)
	i := contextRowIndex(m, "Toggle line comment")
	if i < 0 {
		t.Fatalf("no comment row on a .go file: %v", labelsOf(m))
	}
	m.hover = i
	m.activate(a)
	if got := tab.Buffer.Lines[0]; !strings.HasPrefix(got, "//") {
		t.Fatalf("line 0 = %q, want it commented", got)
	}
}

// TestEditorContextBlameFileRow pins the blame row of the right-click
// Git… picker: "Blame this file" on a saved, unchanged line, leading the
// picker (Blame, Git status, New branch); picking it turns the blame
// column on, after which the same row reads "Hide blame" and turns it
// back off — the Esc A toggle behind a pointer door.
func TestEditorContextBlameFileRow(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "b.txt", "alpha\n")
	a := newTestApp(t, root)
	a.openFile(p)
	a.gitIsRepo = true

	openEditorGitPicker(t, a, 1, 0)
	if got := strings.Join(pickerRows(t, a), " | "); got != "Blame this file | Git status… | New branch…" {
		t.Fatalf("picker rows = %q, want Blame this file, Git status, New branch", got)
	}
	pickByLabel(t, a, "Blame this file")
	if !a.blameOn {
		t.Fatal("Blame this file should switch the blame column on")
	}

	openEditorGitPicker(t, a, 1, 0)
	if rows := pickerRows(t, a); rows[0] != "Hide blame" {
		t.Fatalf("with blame on the row = %q, want Hide blame", rows[0])
	}
	pickByLabel(t, a, "Hide blame")
	if a.blameOn {
		t.Fatal("Hide blame should switch the column off")
	}
}

// TestEditorContextSelectionHandOffRows pins the Summarize / GoNotes
// rows: present only while the right-click keeps a selection (it landed
// inside one), labelled for the selection, and gone after a click
// elsewhere collapses it — the whole-file forms stay ≡ AI rows.
func TestEditorContextSelectionHandOffRows(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "sel.txt", "alpha beta gamma\n")
	a := newTestApp(t, root)
	a.openFile(p)
	tab := a.activeTabPtr()

	m := openEditorContextAt(t, a, 1, 0)
	for _, prefix := range []string{"Summarize", "Send selection to GoNotes"} {
		if i := contextRowIndex(m, prefix); i >= 0 {
			t.Fatalf("%q row offered with no selection: %v", prefix, labelsOf(m))
		}
	}
	a.closeModal()

	tab.Anchor = editor.Position{Line: 0, Col: 6}
	tab.Cursor = editor.Position{Line: 0, Col: 10}
	m = openEditorContextAt(t, a, localXForCol(t, a, tab, 8), 0)
	if i := contextRowIndex(m, "Summarize selection (1 line)"); i < 0 {
		t.Fatalf("no Summarize selection row: %v", labelsOf(m))
	}
	gi := contextRowIndex(m, "Send selection to GoNotes")
	if gi < 0 {
		t.Fatalf("no GoNotes row: %v", labelsOf(m))
	}
	// The GoNotes row opens its title prompt (no network until submit).
	m.hover = gi
	m.activate(a)
	if _, ok := a.modal.(*promptModal); !ok {
		t.Fatalf("modal after the GoNotes row = %T, want the note prompt", a.modal)
	}
}

// TestTrimCtxSplits pins the tidy-up every builder relies on: a split is
// dropped before the first real row, after the last, and after another
// split, so a builder may place one at every group boundary even when a
// conditional row left the group empty.
func TestTrimCtxSplits(t *testing.T) {
	isSplit := func(s string) bool { return s == "-" }
	cases := []struct{ in, want string }{
		{"-a-b-", "a-b"},
		{"a--b", "a-b"},
		{"a---", "a"},
		{"---", ""},
		{"ab", "ab"},
		{"", ""},
	}
	for _, tc := range cases {
		in := strings.Split(tc.in, "")
		if tc.in == "" {
			in = nil
		}
		if got := strings.Join(trimCtxSplits(in, isSplit), ""); got != tc.want {
			t.Errorf("trim(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestEditorContext_SplitRowsAreInert pins N-108's contract on the editor
// chassis: the menu carries split rows between its runs, the arrows walk
// over them, the pointer resting on one highlights nothing, a click on
// one leaves the popup up, and the row is painted as the dotted rule.
func TestEditorContext_SplitRowsAreInert(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "s.go", "package main\n\nfunc hello() {}\n")
	a := newTestApp(t, root)
	a.openFile(p)
	m := openEditorContextAt(t, a, 8, 2)

	split := -1
	for i, it := range m.items {
		if it.split {
			split = i
			break
		}
	}
	if split <= 0 || m.items[split-1].label != "Code actions…" {
		t.Fatalf("first split at %d, want right after the LSP run: %v", split, labelsOf(m))
	}

	// Walk down from the row above: the next enabled row past the split.
	m.hover = split - 1
	m.moveHover(a, 1)
	if m.hover <= split || m.items[m.hover].split {
		t.Errorf("arrow landed on %d (%q), want past the split at %d", m.hover, m.items[m.hover].label, split)
	}

	// Press on the split's screen row: hovered, inert, popup stays.
	mx, my, _, mh := m.rect(a)
	cy := my + 1 + split - m.scroll.offset(len(m.items), mh-2)
	m.handleMouse(a, mx+4, cy, tcell.Button1)
	if a.modal != m {
		t.Fatalf("a click on a split closed the menu (modal = %T)", a.modal)
	}

	a.draw()
	if r, _, _, _ := a.screen.GetContent(mx+5, cy); r != '┄' {
		t.Errorf("split row paints %q at its label column, want the dotted rule", r)
	}
}

// TestEditorContextSymbolRows pins the three LSP verbs N-081 brought into
// the right-click menu: they sit in the LSP run in ≡ Code's order
// (definition, references, symbol uses, implementation, type definition)
// ahead of the rows that answer in place, they are live with a server up,
// and each runs its ≡ Code verb at the CLICKED symbol — the request
// reaches the server under its own method.
func TestEditorContextSymbolRows(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	a.draw()
	tab := a.activeTabPtr()
	_, _, ew, eh := a.editorRect()
	// "main" in "func main() {" — line 2, col 6. The caret starts at the
	// top of the file, so the right-click is what aims the verbs.
	cx, cy, ok := tab.PosScreenCell(editor.Position{Line: 2, Col: 6}, ew, eh)
	if !ok {
		t.Fatal("line 2 is not on screen")
	}

	m := openEditorContextAt(t, a, cx, cy)
	want := []string{
		"Completions", "Go to definition", "Find references",
		"Highlight symbol uses", "Go to implementation", "Go to type definition",
		"Rename symbol…", "Hover info", "Code actions…",
	}
	if got := labelsOf(m); len(got) < len(want) || strings.Join(got[:len(want)], " | ") != strings.Join(want, " | ") {
		t.Fatalf("LSP run = %v, want it to open with %v", got, want)
	}
	for _, row := range want[3:6] {
		if !m.items[contextRowIndex(m, row)].usable(a) {
			t.Errorf("%q is dimmed with a server up", row)
		}
	}
	a.closeModal()

	for _, tc := range []struct{ row, call string }{
		{"Highlight symbol uses", "documentHighlight:main.go"},
		{"Go to implementation", "locations:" + lsp.MethodImplementation + ":main.go"},
		{"Go to type definition", "locations:" + lsp.MethodTypeDefinition + ":main.go"},
	} {
		tab.MoveCursorTo(editor.Position{}, false) // the click must re-aim it
		m := openEditorContextAt(t, a, cx, cy)
		m.hover = contextRowIndex(m, tc.row)
		m.activate(a)
		if a.modal != nil {
			t.Fatalf("%s: modal %T still up after the row ran", tc.row, a.modal)
		}
		pumpAppEvents(t, a, func() bool { return slices.Contains(fake.callLog(), tc.call) })
		if got := tab.Cursor; got != (editor.Position{Line: 2, Col: 6}) {
			t.Errorf("%s: caret = %+v, want the clicked symbol", tc.row, got)
		}
	}
}

// pinRightClickREADME checks the "#### <sub>" table of README.md's
// "### Right-click menus" against labels — every row the menu builder
// produced across a test's fixture states — both ways, with the ≡
// reference's rules (TestREADME_MenuReferenceListsEveryRow):
//
//   - every label matches exactly one README row: an exact code span
//     first, a "<…>" placeholder form only when no row spells it out;
//     the row's last cell (What it does) must say something;
//   - every README row was matched by some label, so a renamed or
//     removed row can't linger. Only ONE form of a row has to be reached;
//     the others ("Stop Preview" beside "Preview") document states the
//     fixture needn't visit.
//
// The menus are built from state, so the caller's fixture is what makes
// leg one meaningful: a row the fixture never reaches is unpinned, and
// leg two then fails for its README row — which is the prompt to extend
// the fixture rather than drop the row.
func pinRightClickREADME(t *testing.T, sub string, labels []string) {
	t.Helper()
	doc, err := readme.LoadRepo()
	if err != nil {
		t.Fatalf("load README: %v", err)
	}
	sec, ok := doc.Section(3, "Right-click menus")
	if !ok {
		t.Fatal(`README has no "### Right-click menus" section`)
	}
	type readmeRow struct {
		row   readme.Row
		forms []string
		used  bool
	}
	var rows []*readmeRow
	found := false
	for _, ss := range sec.Subsections() {
		if ss.Title != sub {
			continue
		}
		found = true
		tables := ss.Tables()
		if len(tables) != 1 {
			t.Fatalf("README line %d: \"#### %s\" has %d tables, want 1", ss.Line, sub, len(tables))
		}
		for _, r := range tables[0].Rows {
			forms := readme.CodeSpans(r.Cell(0))
			if len(forms) == 0 {
				t.Errorf("README line %d: Row cell %q names no label in backticks", r.Line, r.Cell(0))
				continue
			}
			rows = append(rows, &readmeRow{row: r, forms: forms})
		}
	}
	if !found {
		t.Fatalf("README \"### Right-click menus\" has no \"#### %s\" table", sub)
	}
	seen := map[string]bool{}
	for _, label := range labels {
		if label == "" || seen[label] {
			continue // a split row, or a label already checked
		}
		seen[label] = true
		// Exact forms first. Among placeholder forms the most SPECIFIC
		// wins — the one with the most literal text — so
		// `Accept both, <side> first` takes "Accept both, incoming first"
		// from `Accept <side>`, which matches it too.
		var exact, loose []*readmeRow
		best := -1
		for _, r := range rows {
			for _, f := range r.forms {
				if f == label {
					exact = append(exact, r)
					break
				}
				if re := readmeLabelPattern(f); re != nil && re.MatchString(label) {
					switch lit := readmeFormLiteralLen(f); {
					case lit > best:
						best, loose = lit, []*readmeRow{r}
					case lit == best:
						loose = append(loose, r)
					}
					break
				}
			}
		}
		match := exact
		if len(match) == 0 {
			match = loose
		}
		switch len(match) {
		case 0:
			t.Errorf("%s menu row %q has no row in README's \"#### %s\" table", sub, label, sub)
			continue
		case 1:
		default:
			t.Errorf("%s menu row %q matches %d README rows; make the forms distinct", sub, label, len(match))
			continue
		}
		match[0].used = true
		if r := match[0].row; strings.TrimSpace(r.Cell(2)) == "" {
			t.Errorf("README line %d: %s menu row %q has no description", r.Line, sub, label)
		}
	}
	for _, r := range rows {
		if !r.used {
			t.Errorf("README line %d: %s menu row %q matches no row the menu builds (renamed, removed, or the fixture misses it?)",
				r.row.Line, sub, r.row.Cell(0))
		}
	}
}

// readmeFormLiteralLen is how much of a README label form is literal text
// — its runes minus every "<…>" placeholder — the specificity
// pinRightClickREADME ranks competing placeholder forms by.
func readmeFormLiteralLen(form string) int {
	n, depth := 0, 0
	for _, r := range form {
		switch {
		case r == '<':
			depth++
		case r == '>' && depth > 0:
			depth--
		case depth == 0:
			n++
		}
	}
	return n
}

// editorMenuLabels is every row editorContextItems builds across states
// chosen to reach them all: a merge conflict (plain and diff3) in a
// repository with a change and a bookmark at the caret, a selection
// inside cats with an agent pane beside it, a Markdown file, a misspelled
// struct-tag word under the caret, focus mode, and two views.
func editorMenuLabels(t *testing.T) []string {
	t.Helper()
	var out []string
	collect := func(a *App) {
		for _, it := range a.editorContextItems(a.activeTabPtr()) {
			out = append(out, it.label)
		}
	}

	// A conflict, a change and a bookmark under the caret, in a repo.
	a, paths := conflictTestApp(t, "a.go")
	tab := a.activeTabPtr()
	tab.Cursor = editor.Position{Line: 4, Col: 5} // "var a = 2", on "a"
	a.fileDiffs = map[string][]diffHunk{paths[0]: {{Start: 4, End: 4}}}
	tab.ToggleBookmark(4)
	collect(a)

	// A diff3 block, for the base side.
	base := filepath.Join(a.rootDir, "base.go")
	writeFileT(t, base, "package x\n<<<<<<< HEAD\nvar b = 1\n||||||| base\nvar b = 0\n=======\nvar b = 2\n>>>>>>> other\n")
	a.gitConflicted[base] = true
	a.openFile(base)
	a.activeTabPtr().Cursor = editor.Position{Line: 2}
	collect(a)

	// A selection, inside cats, with an agent in another pane.
	withCtlSpy(t, a)
	a.cats.panes = []cats.PaneInfo{{Pane: 3, Handle: "w1:p3", Agent: "claude"}}
	sel := openTestFileTab(t, a, "sel.go")
	st := a.tabByPath(sel)
	st.Anchor = editor.Position{Line: 0, Col: 0}
	st.Cursor = editor.Position{Line: 0, Col: 7}
	collect(a)

	// A Markdown file.
	md := filepath.Join(a.rootDir, "notes.md")
	writeFileT(t, md, "# notes\n")
	a.openFile(md)
	collect(a)

	// A misspelled struct-tag word under the caret, with the check on and
	// a dictionary that knows the rest of the line.
	a.spell.on = true
	a.spell.dict = spell.New("user", "name")
	tags := filepath.Join(a.rootDir, "tags.go")
	writeFileT(t, tags, "package x\n\ntype T struct {\n\tN string `json:\"userNmae\"`\n}\n")
	a.openFile(tags)
	a.activeTabPtr().Cursor = editor.Position{Line: 3, Col: 22} // inside "Nmae" (cols 21–25)
	collect(a)

	// In focus mode, for the way out of it.
	a.menuToggleFocusMode()
	collect(a)

	if !a.splitEditor() {
		t.Fatal("setup: no split")
	}
	collect(a)
	return out
}

// TestREADME_EditorMenuTableListsEveryRow pins README.md's editor
// right-click table to editorContextItems, both ways (N-110).
func TestREADME_EditorMenuTableListsEveryRow(t *testing.T) {
	pinRightClickREADME(t, "Editor", editorMenuLabels(t))
}
