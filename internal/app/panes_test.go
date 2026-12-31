// =============================================================================
// File: internal/app/panes_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/lsp"
	"github.com/rohanthewiz/ced/internal/session"
)

// paneApp is an app of 140x30 on a project of n files, f0.txt on, each of 60
// lines that say which file and line they are ("f0 line 3"). The first is open.
func paneApp(t *testing.T, n int) (a *App, files []string) {
	t.Helper()
	root := t.TempDir()
	for i := range n {
		var sb strings.Builder
		for l := range 60 {
			fmt.Fprintf(&sb, "f%d line %d\n", i, l)
		}
		p := filepath.Join(root, fmt.Sprintf("f%d.txt", i))
		if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	a = newTestApp(t, root)
	paneResize(a, 140)
	a.openFile(files[0])
	a.draw()
	return a, files
}

// paneResize gives the app a window w wide.
func paneResize(a *App, w int) {
	a.screen.(interface{ SetSize(int, int) }).SetSize(w, 30)
	a.width, a.height = w, 30
}

// paneText is what a pane shows, row by row.
func paneText(a *App, right bool) string {
	a.draw()
	a.screen.Show()
	x, y, w, h := a.paneRect(right)
	var sb strings.Builder
	for row := range h {
		for col := range w {
			r, _, _, _ := a.screen.GetContent(x+col, y+row)
			sb.WriteRune(r)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// panePress is a click on row, col of a pane's text (0-based; col from the
// pane's edge).
func panePress(a *App, right bool, col, row int) {
	a.draw()
	x, y, _, _ := a.paneRect(right)
	a.handleEvent(tcell.NewEventMouse(x+col, y+row, tcell.Button1, tcell.ModNone))
	a.handleEvent(tcell.NewEventMouse(x+col, y+row, tcell.ButtonNone, tcell.ModNone))
}

// typeKeys types s one key at a time.
func typeKeys(a *App, s string) {
	for _, r := range s {
		a.handleEvent(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
}

// checkPanes fails unless what panes.go promises about tabs and views is true.
func checkPanes(t *testing.T, a *App) {
	t.Helper()
	docs := map[*editor.Doc]bool{}
	for _, f := range a.tabs {
		if docs[f.Doc] {
			t.Fatalf("%s is on the strip twice", f.DisplayName())
		}
		docs[f.Doc] = true
		want := 1
		if v := a.split.view; v != nil && v != f && v.Doc == f.Doc {
			want = 2
		}
		if got := f.ViewCount(); got != want {
			t.Fatalf("%s has %d views, want %d", f.DisplayName(), got, want)
		}
	}
	v, cur := a.split.view, a.activeTabPtr()
	switch {
	case v == nil:
	case v == cur:
		t.Fatal("both panes hold the same Tab")
	case !docs[v.Doc]:
		t.Fatal("the pane beside shows a file that is closed")
	case a.isSecondView(v) != (v.Doc == cur.Doc):
		t.Fatal("a second view is there for no reason, or missing")
	}
}

// TestSplitEditor_TwoPlacesInOneFile: the new pane is at the right, has the
// keyboard and starts where the first one is; from there each goes its own way,
// and text typed in either is in both.
func TestSplitEditor_TwoPlacesInOneFile(t *testing.T) {
	a, _ := paneApp(t, 1)
	tab := a.activeTabPtr()
	tab.MoveCursorTo(editor.Position{Line: 2}, false)
	ax, _, aw, _ := a.editorRect()
	if !a.splitEditor() {
		t.Fatal("refused")
	}
	checkPanes(t, a)
	if a.activeTabPtr() != tab || len(a.tabs) != 1 {
		t.Error("the file has another Tab than before")
	}
	if tab.Cursor.Line != 2 || !a.split.right {
		t.Errorf("caret on line %d, right pane %v; want 2, true", tab.Cursor.Line, a.split.right)
	}
	lx, _, lw, _ := a.paneRect(false)
	rx, _, rw, _ := a.editorRect()
	if lx != ax || rx != lx+lw+paneSeamW || lw+paneSeamW+rw != aw || lw-rw > 1 || rw-lw > 1 {
		t.Errorf("panes %d+%d and %d+%d in %d+%d", lx, lw, rx, rw, ax, aw)
	}

	tab.MoveCursorTo(editor.Position{Line: 50}, false)
	left, right := paneText(a, false), paneText(a, true)
	if !strings.Contains(left, "f0 line 2 ") || strings.Contains(left, "f0 line 50") || !strings.Contains(right, "f0 line 50") {
		t.Fatalf("left:\n%s\nright:\n%s", left, right)
	}
	panePress(a, false, 7, 0) // line 0, at its start
	if a.split.right || tab != a.activeTabPtr() || tab.Cursor != (editor.Position{}) {
		t.Fatalf("after a click at the left: right pane %v, caret %v", a.split.right, a.activeTabPtr().Cursor)
	}
	typeKeys(a, "Z")
	tab.InsertString("\n")
	a.swapPanes()
	if got := a.activeTabPtr().Cursor.Line; got != 51 {
		t.Errorf("the caret at the right is on line %d after a line was put in above it, want 51", got)
	}
	a.swapPanes()
	left, right = paneText(a, false), paneText(a, true)
	if !strings.Contains(left, "1  Z ") || !strings.Contains(right, "52  f0 line 50 ") {
		t.Errorf("left:\n%s\nright:\n%s", left, right)
	}
	checkPanes(t, a)
	a.closeSplit()
	checkPanes(t, a)
	if x, _, w, _ := a.editorRect(); x != ax || w != aw || tab.ViewCount() != 1 {
		t.Errorf("after closing: %d+%d, %d views", x, w, tab.ViewCount())
	}
}

// TestSplitEditor_Refuses: with nothing open, twice, or without the room.
func TestSplitEditor_Refuses(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if a.splitEditor() {
		t.Error("split with no file open")
	}
	a, _ = paneApp(t, 1)
	if !a.splitEditor() || a.splitEditor() {
		t.Error("want one split and no second one")
	}
	a.closeSplit()
	paneResize(a, defaultSidebarWidth+2*paneMinCols)
	if a.splitEditor() || a.split.view != nil || a.statusMsg == "" {
		t.Error("split without the room, or without saying why not")
	}
}

// TestPanes_ATabGoesToThePaneBeingWorkedIn: what the pane beside shows stays,
// at its place, whatever is opened or switched to in this one, its own file too.
func TestPanes_ATabGoesToThePaneBeingWorkedIn(t *testing.T) {
	a, files := paneApp(t, 3)
	first := a.activeTabPtr()
	first.MoveCursorTo(editor.Position{Line: 40}, false)
	a.draw()
	a.splitEditor()
	a.openFile(files[1]) // at the right; f0 stays at the left
	checkPanes(t, a)
	left := paneText(a, false)
	if !strings.Contains(left, "f0 line 40") || !strings.Contains(paneText(a, true), "f1 line 0") {
		t.Fatalf("left:\n%s", left)
	}
	if a.split.view != first || first.ViewCount() != 1 {
		t.Error("f0 is up once and should be its own Tab again")
	}

	a.switchToTab(0) // f0 at the right as well
	checkPanes(t, a)
	if a.activeTabPtr() != first || first.Cursor.Line != 40 {
		t.Errorf("f0 opened at line %d, want where the pane beside is", first.Cursor.Line)
	}
	first.MoveCursorTo(editor.Position{Line: 5}, false)
	first.MarkJump()
	if got := paneText(a, false); got != left {
		t.Errorf("the pane beside moved:\n%s", got)
	}
	a.openFile(files[2]) // and away: f0's place is the left pane's again
	checkPanes(t, a)
	if got := paneText(a, false); got != left || first.Cursor.Line != 40 {
		t.Errorf("caret on line %d; the pane beside:\n%s", first.Cursor.Line, got)
	}
}

// TestPanes_ClosingFiles: a file goes from both panes at once; the one being
// worked in takes the next tab, never the file beside it, and the split ends with
// the file beside or when there is no other.
func TestPanes_ClosingFiles(t *testing.T) {
	for name, tc := range map[string]struct {
		open         int // files on the strip
		beside, here int
		close        int
		want         string // the active file, and the one beside
	}{
		"the file here":                  {3, 0, 1, 1, "f2 | f0"},
		"the file here, the last tab":    {3, 0, 2, 2, "f1 | f0"},
		"the next one is beside":         {3, 1, 0, 0, "f2 | f1"},
		"the next one is beside, last":   {3, 2, 1, 1, "f0 | f2"},
		"only the one beside is left":    {2, 0, 1, 1, "f0"},
		"the file beside":                {3, 0, 1, 0, "f1"},
		"in both panes":                  {3, 1, 1, 1, "f2"},
		"in both panes, nothing else":    {1, 0, 0, 0, ""},
		"one that is in neither, before": {4, 2, 3, 0, "f3 | f2"},
	} {
		t.Run(name, func(t *testing.T) {
			a, files := paneApp(t, 4)
			for _, f := range files[:tc.open] {
				a.openFile(f)
			}
			a.switchToTab(tc.beside)
			a.splitEditor()
			a.switchToTab(tc.here)
			checkPanes(t, a)
			a.closeTab(tc.close)
			checkPanes(t, a)
			a.draw()
			got := ""
			if cur := a.activeTabPtr(); cur != nil {
				got = strings.TrimSuffix(cur.DisplayName(), ".txt")
			}
			if v := a.split.view; v != nil {
				got += " | " + strings.TrimSuffix(v.DisplayName(), ".txt")
			}
			if got != tc.want {
				t.Errorf("shown: %q, want %q", got, tc.want)
			}
		})
	}
}

// TestPanes_PressAndWheel: a press goes to the pane under it before anything else
// is asked, with either button; the wheel turns that pane and leaves the keyboard
// where it is; and there is one cursor on the screen.
func TestPanes_PressAndWheel(t *testing.T) {
	a, files := paneApp(t, 2)
	a.splitEditor()
	a.openFile(files[1])
	a.draw()
	lx, ly, _, _ := a.paneRect(false)
	rx, _, rw, _ := a.paneRect(true)

	a.handleEvent(tcell.NewEventMouse(lx+10, ly+3, tcell.WheelDown, tcell.ModNone))
	if a.activeTabPtr().DisplayName() != "f1.txt" || a.activeTabPtr().ScrollY != 0 || a.split.view.ScrollY != wheelLines {
		t.Fatalf("the wheel over the pane beside: here %d, there %d", a.activeTabPtr().ScrollY, a.split.view.ScrollY)
	}
	if got := paneText(a, false); !strings.HasPrefix(strings.TrimSpace(got), fmt.Sprintf("%d  f0 line %d ", wheelLines+1, wheelLines)) {
		t.Errorf("the pane beside after the wheel:\n%s", got)
	}
	cursorIn := func(right bool) bool {
		a.draw()
		a.screen.Show()
		cx, _, _ := a.screen.(interface{ GetCursor() (int, int, bool) }).GetCursor()
		x, _, w, _ := a.paneRect(right)
		return cx >= x && cx < x+w
	}
	if !cursorIn(true) {
		t.Error("the cursor is not in the pane being worked in")
	}
	// Nor does the other pane wash its caret's line, which would pass for it.
	a.withOtherPane(func() { a.activeTabPtr().MoveCursorTo(editor.Position{Line: wheelLines + 1}, false) })
	a.draw()
	for right, want := range map[bool]tcell.Color{false: a.theme.BG, true: a.theme.LineHL} {
		x, y, _, _ := a.paneRect(right)
		row := 0
		if !right {
			row = 1
		}
		_, _, st, _ := a.screen.GetContent(x+30, y+row)
		if _, bg, _ := st.Decompose(); bg != want {
			t.Errorf("right pane %v: its caret's line is washed wrongly", right)
		}
	}
	panePress(a, false, 10, 4)
	if cur := a.activeTabPtr(); cur.DisplayName() != "f0.txt" || cur.Cursor.Line != wheelLines+4 || !cursorIn(false) {
		t.Errorf("a click at the left: %s, line %d", cur.DisplayName(), cur.Cursor.Line)
	}
	a.handleEvent(tcell.NewEventMouse(rx+rw/2, ly+2, tcell.ButtonSecondary, tcell.ModNone))
	if _, ok := a.modal.(*editorContextModal); !ok || a.activeTabPtr().DisplayName() != "f1.txt" {
		t.Errorf("a right-click at the right: %T on %s", a.modal, a.activeTabPtr().DisplayName())
	}
	checkPanes(t, a)
}

// TestPanes_Seam: the rule drags as far as both panes keep their minimum, a press
// on it moves no caret and no keyboard, and the division survives a window that
// has no room for two.
func TestPanes_Seam(t *testing.T) {
	a, _ := paneApp(t, 1)
	a.splitEditor()
	a.draw()
	ax, ay, aw, _ := a.editorArea()
	drag := func(from, to int) {
		a.handleEvent(tcell.NewEventMouse(from, ay+5, tcell.Button1, tcell.ModNone))
		a.handleEvent(tcell.NewEventMouse(to, ay+9, tcell.Button1, tcell.ModNone))
		a.draw()
		a.handleEvent(tcell.NewEventMouse(to, ay+9, tcell.ButtonNone, tcell.ModNone))
	}
	if r, _, _, _ := a.screen.GetContent(a.paneSeamX(), ay+1); r != splitterRule {
		t.Errorf("the rule is drawn as %q", r)
	}
	for _, off := range []int{0, 1} { // the rule, and the column before it
		at := a.paneSeamX()
		drag(at-off, at-off-12)
		if got := a.paneSeamX(); got != at-12 || !a.split.right || a.activeTabPtr().Cursor != (editor.Position{}) {
			t.Fatalf("dragged from %d by -12: at %d, right pane %v, caret %v", at-off, got, a.split.right, a.activeTabPtr().Cursor)
		}
	}
	drag(a.paneSeamX(), 0)
	if got := a.paneSeamX(); got != ax+paneMinCols {
		t.Errorf("dragged off the left: %d, want %d", got, ax+paneMinCols)
	}
	drag(a.paneSeamX(), 1000)
	if got := a.paneSeamX(); got != ax+aw-paneMinCols-1 {
		t.Errorf("dragged off the right: %d, want %d", got, ax+aw-paneMinCols-1)
	}

	drag(a.paneSeamX(), ax+30)
	was := a.paneSeamX()
	paneResize(a, 70)
	a.draw()
	if x, _, w, _ := a.editorRect(); a.splitShown() || a.paneSeamX() != -1 || x != ax || w != 70-ax {
		t.Errorf("a window of 70 columns: %d+%d, seam at %d", x, w, a.paneSeamX())
	}
	if a.otherPaneContains(ax+2, ay+2) || a.paneSeamHit(ax+30, ay+2) {
		t.Error("a pane that isn't there answers the mouse")
	}
	paneResize(a, 140)
	if a.paneSeamX() != was {
		t.Errorf("back at 140 columns the rule is at %d, was %d", a.paneSeamX(), was)
	}
}

// TestPanes_FindBarGoesAlong: the open bar searches the pane that has the
// keyboard, and leaves no tints behind in the other.
func TestPanes_FindBarGoesAlong(t *testing.T) {
	a, _ := paneApp(t, 1)
	a.splitEditor()
	a.openFind()
	typeKeys(a, "line 7")
	if a.activeTabPtr().Cursor.Line != 7 {
		t.Fatalf("setup: the hit is on line %d", a.activeTabPtr().Cursor.Line)
	}
	panePress(a, false, 7, 2)
	cur := a.activeTabPtr()
	if !a.findOpen || cur.FindQuery != "line 7" || len(cur.FindMatches) == 0 || cur.Cursor.Line != 2 {
		t.Errorf("at the left: bar %v, query %q, %d hits, caret on line %d", a.findOpen, cur.FindQuery, len(cur.FindMatches), cur.Cursor.Line)
	}
	if v := a.split.view; v.FindQuery != "" || len(v.FindMatches) != 0 || v.Cursor.Line != 7 {
		t.Errorf("at the right: query %q, %d hits, caret on line %d", v.FindQuery, len(v.FindMatches), v.Cursor.Line)
	}
	a.handleEvent(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if a.findOpen || a.activeTabPtr().Cursor.Line != 2 {
		t.Errorf("Esc took the caret to line %d, a place in the other pane", a.activeTabPtr().Cursor.Line)
	}
}

// TestPanes_FindBarEscStays: going to the other pane by a key or a row, without
// the press that also does it, makes the bar forget where it was opened. Both
// panes here show one file, so that place would pass for one in this pane.
func TestPanes_FindBarEscStays(t *testing.T) {
	a, _ := paneApp(t, 1)
	a.splitEditor()
	a.draw()
	a.openFind()
	typeKeys(a, "line 7")
	a.focusOtherPane()
	a.activeTabPtr().MoveCursorTo(editor.Position{Line: 20}, false)
	a.handleEvent(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	if a.findOpen || a.activeTabPtr().Cursor.Line != 20 {
		t.Errorf("bar %v, caret on line %d; want it closed and line 20", a.findOpen, a.activeTabPtr().Cursor.Line)
	}
}

// TestPanes_FindAllListSpansBoth: the list lies along the whole area's edge,
// above both panes or at the right of them.
func TestPanes_FindAllListSpansBoth(t *testing.T) {
	a, _ := paneApp(t, 1)
	x0, _, w0, _ := a.editorArea()
	a.splitEditor()
	a.showFindAll("line 1")
	m := a.findAllVisible()
	if m == nil {
		t.Fatal("setup: no list")
	}
	if x, _, w, _ := m.rect(a); x != x0 || w != w0 {
		t.Errorf("above: the list is %d+%d, the area %d+%d", x, w, x0, w0)
	}
	a.findAllDockRight = true
	ax, _, aw, _ := a.editorArea()
	if x, _, _, _ := m.rect(a); x != ax+aw+findAllSeamW || a.findAllSeamX() != ax+aw {
		t.Errorf("at the right: the list starts at %d, its seam is at %d, the area ends at %d", x, a.findAllSeamX(), ax+aw)
	}
	if rx, _, rw, _ := a.paneRect(true); rx+rw != ax+aw {
		t.Errorf("the right pane ends at %d, the area at %d", rx+rw, ax+aw)
	}
}

// TestPanes_BothTabsStandOut: both files on the screen are on the page's ground on
// the strip, one of them bold, and a folded group hides neither.
func TestPanes_BothTabsStandOut(t *testing.T) {
	a, files := paneApp(t, 3)
	a.splitEditor()
	a.openFile(files[2])
	a.openFile(files[1])
	a.draw()
	for _, r := range a.lastTabRects {
		_, _, st, _ := a.screen.GetContent(r.X+1, 0)
		_, bg, attr := st.Decompose()
		name := a.tabs[r.Index].DisplayName()
		want := map[string]struct{ page, bold bool }{"f0.txt": {true, false}, "f1.txt": {true, true}, "f2.txt": {}}[name]
		if (bg == a.theme.BG) != want.page || (attr&tcell.AttrBold != 0) != want.bold {
			t.Errorf("%s: on the page's ground %v, bold %v", name, bg == a.theme.BG, attr&tcell.AttrBold != 0)
		}
	}
	g := &tabGroup{name: "g", collapsed: true, members: map[*editor.Tab]bool{}, exclude: map[*editor.Tab]bool{}}
	for _, tab := range a.tabs {
		g.members[tab] = true
	}
	a.tabGroups = append(a.tabGroups, g)
	for i, tab := range a.tabs {
		if shown := tab.DisplayName() != "f2.txt"; a.tabHiddenByGroup(i) == shown {
			t.Errorf("%s: folded away %v", tab.DisplayName(), !shown)
		}
	}
	if n := a.tabGroupHiddenCount(g); n != 1 {
		t.Errorf("the chip counts %d hidden tabs, want 1", n)
	}
}

// TestPanes_PreviewBesideItsSource: a second view opens on the text, a new theme
// reaches both, and a page turned here leaves the page beside open.
func TestPanes_PreviewBesideItsSource(t *testing.T) {
	a, _ := bookApp(t)
	paneResize(a, 160)
	a.draw()
	page := a.activeTabPtr()
	if page == nil || !page.IsMarkdownView() {
		t.Fatal("setup: no page")
	}
	a.splitEditor()
	if a.activeTabPtr().IsMarkdownView() || !a.split.view.IsMarkdownView() {
		t.Fatal("want the text at the right, beside the page")
	}
	if left := paneText(a, false); !strings.Contains(left, "of 4") {
		t.Errorf("the page beside lost its footer:\n%s", left)
	}
	_, _, _, lh := a.paneRect(false)
	if _, _, _, h := a.editorRect(); h != lh {
		t.Errorf("the text is %d rows of %d: it has no footer", h, lh)
	}
	rows := a.split.view.MarkdownRows(a.theme, 40)
	a.restyleTabs()
	if again := a.split.view.MarkdownRows(a.theme, 40); &again[0] == &rows[0] {
		t.Error("the page beside keeps the old theme's rows")
	}

	a.closeSplit()
	page.SetMarkdownView(true)
	a.splitEditor()
	a.activeTabPtr().SetMarkdownView(true)
	a.bookTurn(1, false)
	checkPanes(t, a)
	if a.split.view == nil || !strings.Contains(paneText(a, false), "My Book") || !strings.Contains(paneText(a, true), "One") {
		t.Errorf("after a page turn:\n%s", paneText(a, false))
	}
}

// TestPanes_BigFileBesideGetsItsColours: files too big to be lexed in a frame are
// asked for whichever pane they are in.
func TestPanes_BigFileBesideGetsItsColours(t *testing.T) {
	a, files := paneApp(t, 1)
	big := filepath.Join(filepath.Dir(files[0]), "big.go")
	if err := os.WriteFile(big, []byte("package main\n"+strings.Repeat("// a comment\n", editor.InlineLexBytes/8)), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(big)
	tab := a.activeTabPtr()
	a.splitEditor()
	a.openFile(files[0])
	if got := a.tabsOnScreen(); len(got) != 2 || got[1] != tab {
		t.Fatalf("on the screen: %d files", len(got))
	}
	a.syntaxAfterEvent()
	// Asked for before waiting: waitForEvent has no way out when nothing comes.
	if _, _, _, due := tab.BeginAsyncLex(); due {
		t.Fatal("no lex was started for the file beside")
	}
	a.handleEvent(waitForEvent[*syntaxLexedEvent](t, a))
	if tab.StyleStale || len(tab.Classes) == 0 {
		t.Error("the file beside was never lexed")
	}
}

// paneSeeds is how many random sessions TestPanes_RandomSessions plays. After
// touching panes.go run it with 1000 (two to three minutes).
const paneSeeds = 40

// TestPanes_RandomSessions does whatever can be done to tabs and panes in random
// order. After each step the picture in panes.go's header holds; a file keeps its
// Tab as long as it is open; and nothing done in one pane changes what the other
// one shows, unless the text itself changed or its file was closed. One of the
// files is a markdown page, so that a page is taken from pane to pane as well.
//
// The pointer rests in either pane too. Every line has a problem or a change, so
// something opens on nearly every row, and what it is about has to be the line whose
// number stands on that row of the screen. That moves nothing in either pane.
//
// Every session ends in a restart, which brings it all back.
func TestPanes_RandomSessions(t *testing.T) {
	a, files := paneApp(t, 4)
	md := filepath.Join(filepath.Dir(files[0]), "page.md")
	if err := os.WriteFile(md, []byte(strings.Repeat("some words\n\n", 60)), 0o644); err != nil {
		t.Fatal(err)
	}
	files = append(files, md)
	texts := make([][]byte, len(files))
	for i, f := range files {
		texts[i], _ = os.ReadFile(f)
	}
	a.lsp.diags, a.fileDiffs = map[string][]lsp.Diagnostic{}, map[string][]diffHunk{}
	for _, f := range files {
		for l := 0; l < 60; l += 2 {
			a.lsp.diags[f] = append(a.lsp.diags[f], lsp.Diagnostic{Message: fmt.Sprintf("%s:%d.", f, l+1),
				Range: lsp.Range{Start: lsp.Position{Line: l}, End: lsp.Position{Line: l, Character: 9}}})
			a.fileDiffs[f] = append(a.fileDiffs[f], diffHunk{Start: l + 1, End: l + 1, Kind: diffAdded, Body: []string{"+x"}})
		}
	}
	shows := func(v *editor.Tab) string {
		switch {
		case v == nil:
			return "nothing"
		case v.IsMarkdownView():
			return fmt.Sprint(v.Path, " page ", v.MDScroll)
		}
		return fmt.Sprint(v.Path, v.Cursor.Line, v.ScrollY)
	}
	// rest puts the pointer on a cell of a pane, lets every layer that waits for
	// that open, and says what is wrong with the answer, "" for nothing.
	answers := 0
	rest := func(right bool, col, row int) string {
		a.closeHunkTip()
		a.closeDiagTip()
		pointAt(a, 0, 0)
		number := strings.Fields(strings.Split(paneText(a, right), "\n")[row] + " -")[0]
		view := a.activeTabPtr()
		if a.splitShown() && right != a.split.right {
			view = a.split.view
		}
		x, y, _, _ := a.paneRect(right)
		pointAt(a, x+col, y+row)
		a.handleEvent(&diagTipEvent{seq: a.diagTip.seq})
		a.handleEvent(&hunkTipEvent{seq: a.hunkTip.seq})
		a.handleEvent(&overflowTipEvent{seq: a.overflowTip.seq})
		a.handleEvent(&buttonTipEvent{seq: a.buttonTip.seq})
		if a.diagTip.open {
			answers++
			want := fmt.Sprintf("%s:%s.", view.Path, number)
			if got := strings.Join(a.diagTip.lines, ""); !strings.HasSuffix(strings.ReplaceAll(got, " ", ""), want[strings.LastIndex(want, "/")+1:]) {
				return fmt.Sprintf("the message is %q on line %s of %s", got, number, view.DisplayName())
			}
		}
		if a.hunkTip.open {
			answers++
			if got := a.hunkTip.hunk.Start + 1; fmt.Sprint(got) != number || a.hunkTip.path != view.Path {
				return fmt.Sprintf("the change is of line %d in %s on line %s of %s", got, a.hunkTip.path, number, view.DisplayName())
			}
		}
		return ""
	}
	for seed := range int64(paneSeeds) {
		rnd := rand.New(rand.NewSource(seed))
		for len(a.tabs) > 0 {
			a.closeTab(0)
		}
		a.split = editorSplit{}
		a.openFile(files[0])
		tabOf := map[string]*editor.Tab{}
		var log []string
		for range 60 {
			before, beside := a.split, ""
			if v := a.split.view; v != nil {
				beside = shows(v)
			}
			stays := true
			switch op := rnd.Intn(16); op {
			case 0, 1:
				f := files[rnd.Intn(len(files))]
				log = append(log, "open "+filepath.Base(f))
				a.openFile(f)
			case 2:
				i := rnd.Intn(len(a.tabs) + 1)
				log = append(log, fmt.Sprint("switch ", i))
				a.switchToTab(i)
			case 3:
				i := rnd.Intn(len(a.tabs) + 1)
				log = append(log, fmt.Sprint("close ", i))
				a.closeTab(i)
				stays = false
			case 4:
				log = append(log, "split")
				a.splitEditor()
				stays = false
			case 5:
				if rnd.Intn(3) == 0 {
					log = append(log, "unsplit")
					a.closeSplit()
					stays = false
				}
			case 6:
				right := rnd.Intn(2) == 0
				log = append(log, fmt.Sprint("press right=", right))
				if len(a.tabs) > 0 {
					panePress(a, right, 10, rnd.Intn(20))
				}
				stays = a.split.right == before.right
			case 7:
				if tab := a.activeTabPtr(); tab != nil {
					log = append(log, "move")
					tab.MoveCursorTo(editor.Position{Line: rnd.Intn(60)}, false)
				}
			case 8:
				if tab := a.activeTabPtr(); tab != nil && !tab.IsMarkdownView() {
					log = append(log, "type")
					tab.InsertRune('x') // on one line: nothing beside moves
					// But a letter on a blank line joins two paragraphs, and the
					// page of this file scrolls to keep its place
					// (TestMDPlaces_RandomEdits).
					v := a.split.view
					stays = v == nil || v.Doc != tab.Doc || !v.IsMarkdownView()
				}
			case 9:
				if tab := a.activeTabPtr(); tab != nil && tab.MarkdownCapable() {
					log = append(log, "preview or source")
					a.toggleMarkdownView()
				}
			case 10:
				if tab := a.activeTabPtr(); tab != nil && tab.IsMarkdownView() {
					log = append(log, "read on")
					a.markdownScroll(tab, rnd.Intn(30)-10)
				}
			case 11:
				right, col, row := rnd.Intn(2) == 0, rnd.Intn(12), rnd.Intn(20)
				log = append(log, fmt.Sprint("point right=", right, " ", col, ",", row))
				if a.activeTabPtr() == nil {
					break
				}
				here := shows(a.activeTabPtr())
				if wrong := rest(right, col, row); wrong != "" {
					t.Fatalf("seed %d: %s\n%s", seed, wrong, strings.Join(log, "\n"))
				}
				if got := shows(a.activeTabPtr()); got != here || a.split.right != before.right {
					t.Fatalf("seed %d: pointing moved the pane being worked in from %s to %s\n%s", seed, here, got, strings.Join(log, "\n"))
				}
			case 12:
				right := rnd.Intn(2) == 0
				log = append(log, fmt.Sprint("marker right=", right))
				if a.activeTabPtr() == nil {
					break
				}
				x, y, w, h := a.paneRect(right)
				y += rnd.Intn(2) * (h - 1)
				if _, ok := a.overflowMarkerAt(x+w-1, y); !ok {
					break
				}
				here, inHere := shows(a.activeTabPtr()), !a.splitShown() || right == a.split.right
				a.overflowClick = overflowClickRecord{} // not the second of a double
				pressAt(a, x+w-1, y)
				pointAt(a, x+w-1, y)
				if got := shows(a.activeTabPtr()); a.split.right != before.right || (got == here) == inHere {
					t.Fatalf("seed %d: a marker's click took the pane being worked in from %s to %s\n%s", seed, here, got, strings.Join(log, "\n"))
				}
				stays = inHere
			case 13:
				right, row := rnd.Intn(2) == 0, rnd.Intn(15)
				log = append(log, fmt.Sprint("list, press right=", right, " ", row))
				a.showFindAll("line 1")
				if a.findAllVisible() == nil {
					break
				}
				_, _, _, h := a.paneRect(right) // the list took some of it
				panePress(a, right, 12, min(row, h-1))
				if a.anyModalOpen() || a.splitShown() && a.split.right != right {
					t.Fatalf("seed %d: past the list to right=%v, in right=%v with %T up\n%s", seed, right, a.split.right, a.modal, strings.Join(log, "\n"))
				}
				stays = a.split.right == before.right
			case 14, 15:
				what, wrong := closeSomehow(t, a, rnd)
				log = append(log, what)
				if wrong != "" {
					t.Fatalf("seed %d: %s\n%s", seed, wrong, strings.Join(log, "\n"))
				}
				stays = false // looked at in there
			}
			a.draw() // as after every event
			checkPanes(t, a)
			if v := a.split.view; stays && beside != "" && shows(v) != beside {
				t.Fatalf("seed %d: the pane beside showed %s, now %s\n%s", seed, beside, shows(v), strings.Join(log, "\n"))
			}
			open := map[string]bool{}
			for _, tab := range a.tabs {
				open[tab.Path] = true
				if was := tabOf[tab.Path]; was != nil && was != tab {
					t.Fatalf("seed %d: %s has another Tab now\n%s", seed, tab.DisplayName(), strings.Join(log, "\n"))
				}
				tabOf[tab.Path] = tab
			}
			for p := range tabOf {
				if !open[p] {
					delete(tabOf, p)
				}
			}
		}
		// Quit, saving, and start again: every tab and both views where they were.
		if !a.saveAllDirty() {
			t.Fatal("not saved")
		}
		b := reopen(t, a)
		if was, is := a.sessionEntry(), b.sessionEntry(); !reflect.DeepEqual(was, is) {
			t.Fatalf("seed %d: quit with\n%+v beside %+v\nand came back with\n%+v beside %+v\n%s",
				seed, was.Tabs, was.Split, is.Tabs, is.Split, strings.Join(log, "\n"))
		}
		for i, f := range files { // the next one starts on the files as they were
			if err := os.WriteFile(f, texts[i], 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if answers < paneSeeds {
		t.Errorf("the pointer got %d answers in %d sessions", answers, paneSeeds)
	}
}

// closeSomehow closes some files at once, through a door picked at random. what is the
// step for the log, and wrong says how the screen is not what it should be, "" when
// it is:
//
//	the file here is still open     it is still here, at its place
//	it went, another is left        any file but the one beside is here
//	the file beside is still open   it is still there, at its place
//	it went, or it is all there is  one pane
//
// Closing all others but the file beside comes down to the same once the user has
// gone over there, which is what that verb has to do.
func closeSomehow(t *testing.T, a *App, rnd *rand.Rand) (what, wrong string) {
	if len(a.tabs) == 0 {
		return "close nothing", ""
	}
	var some []*editor.Tab
	for _, tab := range a.tabs {
		if rnd.Intn(2) == 0 {
			some = append(some, tab)
		}
	}
	at := func(v *editor.Tab) string {
		return fmt.Sprint(v.Path, v.IsMarkdownView(), v.MDScroll, v.Cursor.Line, v.ScrollY)
	}
	here, beside := a.activeTabPtr(), a.split.view
	clean := func(tab *editor.Tab) bool { return !tab.Dirty }
	all := func(*editor.Tab) bool { return true }
	var goes func(*editor.Tab) bool // of the files in some
	var shut func()
	var paths []string
	for _, tab := range some {
		paths = append(paths, tab.Path)
	}
	switch rnd.Intn(4) {
	case 0:
		keep := a.tabs[rnd.Intn(len(a.tabs))]
		what = "close all but " + keep.DisplayName()
		some, goes = nil, clean
		for _, tab := range a.tabs {
			if tab != keep {
				some = append(some, tab)
			}
		}
		shut = func() { a.closeOtherTabs(keep) }
		if keep == beside {
			here, beside = beside, here
		} else if keep != here {
			here = keep // and at its own place, which nothing has touched
		}
	case 1:
		what, goes = "close a group of", clean
		shut = func() {
			g := a.newTabGroup("g", "")
			for _, tab := range some {
				a.addTabToGroup(tab, g)
			}
			a.closeTabGroupTabs(g)
			if a.tabGroupLive(g) {
				a.ungroupTabGroup(g)
			}
		}
	case 2:
		what, goes = "trash", clean
		shut = func() { a.handleTrashDone(&trashDoneEvent{moved: paths}) }
	case 3:
		what, goes = "delete", all
		shut = func() {
			var was [][]byte
			for _, p := range paths {
				text, _ := os.ReadFile(p)
				was = append(was, text)
			}
			a.doDeletePaths(paths)
			for i, p := range paths { // for the next step to open again
				if err := os.WriteFile(p, was[i], 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	gone := map[*editor.Doc]bool{}
	for _, tab := range some {
		what += " " + tab.DisplayName()
		if goes(tab) {
			gone[tab.Doc] = true
		}
	}
	left := len(a.tabs) - len(gone)
	wasHere, hereDoc := at(here), here.Doc
	wasBeside, besideDoc := "", (*editor.Doc)(nil)
	if beside != nil {
		wasBeside, besideDoc = at(beside), beside.Doc
	}
	shut()

	cur, v := a.activeTabPtr(), a.split.view
	switch {
	case len(a.tabs) != left:
		return what, fmt.Sprintf("%d files are open, want %d", len(a.tabs), left)
	case left == 0:
		return what, ""
	case !gone[hereDoc] && at(cur) != wasHere:
		return what, fmt.Sprintf("worked in %s, now %s", wasHere, at(cur))
	case beside != nil && !gone[besideDoc] && (left > 1 || besideDoc == hereDoc):
		if v == nil || at(v) != wasBeside {
			return what, "beside was " + wasBeside + ", which it isn't now"
		}
	case v != nil:
		return what, "there are two panes for no reason, " + at(v) + " beside"
	}
	return what, ""
}

// reopen quits a and starts ced on its folder again: through state.json, and with a
// window that has no size until the session is back, as in New.
func reopen(t *testing.T, a *App) *App {
	t.Helper()
	if a.sessionStore == nil {
		seedSessionStore(a)
	}
	a.draw() // Run draws after every event; a caret is scrolled to there
	a.recordSession()
	a.writeHistory()
	b := newTestAppSharing(t, a)
	b.width, b.height = 0, 0
	b.loadSessionStore()
	b.restoreSession()
	paneResize(b, a.width)
	b.draw()
	checkPanes(t, b)
	return b
}

// samePanes fails unless b's screen says what a's does, in both panes, and the same
// one is worked in.
func samePanes(t *testing.T, a, b *App) {
	t.Helper()
	if !b.splitShown() || a.split.right != b.split.right {
		t.Fatalf("two panes: %v, worked in the right one: %v, was %v", b.splitShown(), b.split.right, a.split.right)
	}
	for _, right := range []bool{false, true} {
		if was, is := paneText(a, right), paneText(b, right); was != is {
			t.Errorf("right=%v showed\n%s\nand now\n%s", right, was, is)
		}
	}
	ax, ay, _ := a.screen.(tcell.SimulationScreen).GetCursor()
	if bx, by, _ := b.screen.(tcell.SimulationScreen).GetCursor(); ax != bx || ay != by {
		t.Errorf("the cursor was at %d,%d and is at %d,%d", ax, ay, bx, by)
	}
}

// TestSplitSession_TwoPlacesInOneFile: the second place in the active file comes
// back, as a view like any other: it follows an edit in the first, has the gutter's
// marks, and wraps by itself.
func TestSplitSession_TwoPlacesInOneFile(t *testing.T) {
	a, files := paneApp(t, 2)
	a.openFile(files[1])
	a.activeTabPtr().SetSoftWrap(true)
	a.splitEditor()
	a.activeTabPtr().SetSoftWrap(false)
	a.activeTabPtr().MoveCursorTo(editor.Position{Line: 50, Col: 3}, false)
	a.draw()
	a.dragSplitOffset = 0
	a.dragPaneSeamTo(a.paneSeamX() + 11)

	b := reopen(t, a)
	samePanes(t, a, b)
	v := b.split.view
	if len(b.tabs) != 2 || !b.isSecondView(v) || !v.IsSoftWrap() || b.activeTabPtr().IsSoftWrap() {
		t.Fatalf("%d tabs, second view %v, wrapped %v beside %v", len(b.tabs), b.isSecondView(v), v.IsSoftWrap(), b.activeTabPtr().IsSoftWrap())
	}
	if len(v.DecoSources) != len(b.activeTabPtr().DecoSources) {
		t.Error("the view beside was not wired")
	}
	b.activeTabPtr().MoveCursorTo(editor.Position{}, false)
	typeKeys(b, "new")
	if left := paneText(b, false); !strings.Contains(left, "newf1 line 0") {
		t.Errorf("typed at the right, and at the left:\n%s", left)
	}

	// The other way round: worked in the left one.
	a.focusOtherPane()
	samePanes(t, a, reopen(t, a))
}

// TestSplitSession_TwoFiles: each file is in its pane, and one named on the command
// line opens in the pane that was worked in.
func TestSplitSession_TwoFiles(t *testing.T) {
	a, files := paneApp(t, 3)
	a.splitEditor()
	a.openFile(files[1])
	a.activeTabPtr().MoveCursorTo(editor.Position{Line: 33}, false)
	a.draw()
	a.focusOtherPane()
	a.activeTabPtr().MoveCursorTo(editor.Position{Line: 44, Col: 2}, false)

	b := reopen(t, a)
	samePanes(t, a, b)
	if b.isSecondView(b.split.view) || b.split.view.ViewCount() != 1 {
		t.Error("another file beside needs no view of its own")
	}
	b.OpenFile(files[2])
	if left, right := paneText(b, false), paneText(b, true); !strings.Contains(left, "f2 line 0") || !strings.Contains(right, "f1 line 33") {
		t.Errorf("after ced f2.txt:\n%s\n%s", left, right)
	}

	// No room now, and there is again later.
	paneResize(a, 70)
	c := reopen(t, a)
	if c.splitShown() {
		t.Fatal("setup: 70 columns should be too few")
	}
	paneResize(a, 140)
	paneResize(c, 140)
	samePanes(t, a, c)
}

// TestSplitSession_Page: a page beside its source comes back as that, whichever is
// worked in, and in a book too, where the page is the reading tab. A page alone
// comes back as text.
func TestSplitSession_Page(t *testing.T) {
	for _, inBook := range []bool{false, true} {
		a, dir := bookApp(t)
		if !inBook {
			a.menuCloseBook()
			a.openFile(filepath.Join(dir, "1-one.md"))
			a.activeTabPtr().SetMarkdownView(true)
			if b := reopen(t, a); b.activeTabPtr().IsMarkdownView() || b.split.view != nil {
				t.Error("a page alone came back as one")
			}
		} else {
			a.bookJump(1)
		}
		paneResize(a, 160)
		a.draw()
		// To a row with text: a blank one at the top is gone afterwards.
		a.markdownScroll(a.activeTabPtr(), 13)
		a.draw()
		a.bookAfterEvent()
		a.splitEditor()
		a.activeTabPtr().MoveCursorTo(editor.Position{Line: 4}, false)
		a.draw()
		for range 2 {
			b := reopen(t, a)
			samePanes(t, a, b)
			if inBook && b.book.tab != b.activeTabPtr() {
				t.Error("the book has another reading tab")
			}
			if left := strings.Contains(paneText(b, false), "of 4"); left != inBook {
				t.Errorf("in a book: %v, a footer under the page: %v", inBook, left)
			}
			a.focusOtherPane()
		}

		// Both are pages, of one file, at two places.
		if a.split.right {
			a.focusOtherPane()
		}
		a.focusOtherPane()
		a.activeTabPtr().SetMarkdownView(true)
		a.draw()
		a.markdownScroll(a.activeTabPtr(), -10)
		a.draw()
		samePanes(t, a, reopen(t, a))
	}
}

// TestSplitSession_PageOfAnotherChapter: the pages of a book have its text width at
// the first frame, the one beside too, though the reader's place is on another.
func TestSplitSession_PageOfAnotherChapter(t *testing.T) {
	a, _ := bookApp(t)
	paneResize(a, 240)
	a.bookJump(1)
	a.splitEditor()
	a.activeTabPtr().SetMarkdownView(true)
	a.bookJump(2)
	a.bookAfterEvent()
	if a.split.view.Path == a.activeTabPtr().Path {
		t.Fatal("setup: want two chapters")
	}
	a.draw()
	b := reopen(t, a)
	samePanes(t, a, b)
	if b.split.view.MDMeasure != bookMeasure {
		t.Errorf("the page beside is %d wide", b.split.view.MDMeasure)
	}

	// The same without a place that names either of them.
	a.book.place.Page = filepath.Join(a.rootDir, "none.md")
	a.repoHistory().SetBookPlace(a.book.book.Dir, a.book.place)
	b = reopen(t, a)
	if b.split.view.MDMeasure != bookMeasure || b.activeTabPtr().MDMeasure != bookMeasure {
		t.Errorf("the pages are %d and %d wide", b.split.view.MDMeasure, b.activeTabPtr().MDMeasure)
	}
}

// TestSplitSession_BookPageAsText: the page of a book that the reader has turned to
// its text stays that in either pane, though a book's page alone comes back as one.
// So does it behind a split of two other files, as it would with one pane.
func TestSplitSession_BookPageAsText(t *testing.T) {
	a, dir := bookApp(t)
	paneResize(a, 160)
	a.bookJump(1)
	a.draw()
	a.bookAfterEvent() // the place is on this page
	one := a.activeTabPtr()
	one.SetMarkdownView(false)
	a.splitEditor()
	a.openFile(filepath.Join(dir, "2-two.md"))
	for _, side := range []string{"beside", "worked in"} {
		b := reopen(t, a)
		if p := b.tabForPath(one.Path); p == nil || p.IsMarkdownView() || b.split.view == nil {
			t.Errorf("%s: the text is a page again", side)
		}
		a.focusOtherPane()
	}
	a.openFile(filepath.Join(dir, "3-three.md"))
	if a.tabOnScreen(a.tabIndexOf(one)) {
		a.focusOtherPane()
		a.openFile(filepath.Join(dir, "3-three.md"))
	}
	if b := reopen(t, a); b.split.view == nil || !b.tabForPath(one.Path).IsMarkdownView() {
		t.Error("behind the split it should be a page")
	}
}

// TestSplitSession_FileGone: with the file of either pane deleted there is one pane,
// on the other's file. So there is when a pane shows a buffer that has no file.
func TestSplitSession_FileGone(t *testing.T) {
	for _, tc := range []struct{ gone, want int }{{0, 1}, {1, 0}} {
		a, files := paneApp(t, 2)
		a.splitEditor()
		a.openFile(files[1]) // at the right; f0 is beside
		if err := os.Remove(files[tc.gone]); err != nil {
			t.Fatal(err)
		}
		b := reopen(t, a)
		if b.split.view != nil || len(b.tabs) != 1 || b.activeTabPtr().Path != files[tc.want] {
			t.Errorf("without f%d: %d tabs, second pane %v", tc.gone, len(b.tabs), b.split.view != nil)
		}
	}

	a, files := paneApp(t, 2)
	seedSessionStore(a)
	a.splitEditor()
	a.openFile(files[1])
	for _, tab := range []*editor.Tab{a.activeTabPtr(), a.split.view} {
		was := tab.Path
		tab.Path = ""
		if e := a.sessionEntry(); e.Split != nil {
			t.Errorf("a split with a buffer without a file: %+v", e.Split)
		}
		tab.Path = was
	}
}

// TestSplitSession_WrittenAsItHappens: opening, closing and dividing the split are
// in state.json at once, so that a kill doesn't lose them; a drag is written when it
// ends. Going from one pane to the other is no reason to write.
func TestSplitSession_WrittenAsItHappens(t *testing.T) {
	a, files := paneApp(t, 2)
	seedSessionStore(a)
	a.splitEditor()
	a.openFile(files[1])
	a.closeSplit()
	a.armSessionTabs()
	path := sessionStatePathFn()
	// step does something and says what the file says of the split since: "" when
	// nothing was written.
	step := func(do func()) (e session.Entry, written bool) {
		t.Helper()
		_ = os.Remove(path)
		do()
		a.sessionAfterEvent()
		if _, err := os.Stat(path); err != nil {
			return e, false
		}
		st, err := session.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		e, _ = st.Find(a.rootDir)
		return e, true
	}

	if _, w := step(func() {}); w {
		t.Error("written for nothing")
	}
	if e, w := step(func() { a.splitEditor() }); !w || e.Split == nil || !e.Split.Right || e.Split.Beside.Path != files[1] {
		t.Errorf("after a split: %v %+v", w, e.Split)
	}
	a.draw()
	for name, do := range map[string]func(){
		"the other pane": a.focusOtherPane,
		"a move":         func() { a.activeTabPtr().MoveCursorTo(editor.Position{Line: 9}, false) },
		"a switch":       func() { a.switchToTab(0); a.draw() },
	} {
		if e, w := step(do); w {
			t.Errorf("%s was written: %+v", name, e.Split)
		}
	}

	x := a.paneSeamX()
	mouse := func(x int, b tcell.ButtonMask) func() {
		return func() { a.handleEvent(tcell.NewEventMouse(x, 9, b, tcell.ModNone)) }
	}
	for _, at := range []int{x, x - 5, x - 9} {
		if _, w := step(mouse(at, tcell.Button1)); w {
			t.Errorf("written with the rule still held, at %d", at)
		}
	}
	if e, w := step(mouse(x-9, tcell.ButtonNone)); !w || e.Split == nil || e.Split.Share != a.split.share || e.Split.Share == 0 {
		t.Errorf("after a drag: %v %+v, the share is %v", w, e.Split, a.split.share)
	}
	if e, w := step(a.closeSplit); !w || e.Split != nil {
		t.Errorf("after closing it: %v %+v", w, e.Split)
	}
}

// menuRow runs a row of the ≡ menu by its label, as a click on it does.
func menuRow(t *testing.T, a *App, label string) {
	t.Helper()
	a.openMenu()
	items, _, _ := a.menuLayout()
	for _, it := range items {
		if it.label == label {
			if !it.enabled(a) {
				t.Fatalf("≡ %q is dimmed", label)
			}
			it.action(a)
			if a.menuOpen {
				t.Fatalf("≡ %q leaves the menu open", label)
			}
			return
		}
	}
	t.Fatalf("no ≡ row %q", label)
}

// popupRow picks a row of the right-click menu that is up, and says which others
// there are when it isn't there.
func popupRow(t *testing.T, a *App, label string) {
	t.Helper()
	m, ok := a.modal.(*editorContextModal)
	if !ok {
		t.Fatalf("no right-click menu is up but %T", a.modal)
	}
	m.hover = contextRowIndex(m, label)
	if m.hover < 0 {
		t.Fatalf("no %q among %v", label, labelsOf(m))
	}
	m.activate(a)
}

// shownFiles names what the panes show, "f0 | f1*", the starred one being worked in.
func shownFiles(a *App) string {
	name := func(t *editor.Tab) string { return strings.TrimSuffix(t.DisplayName(), ".txt") }
	here := name(a.activeTabPtr()) + "*"
	switch v := a.split.view; {
	case v == nil:
		return here
	case a.split.right:
		return name(v) + " | " + here
	default:
		return here + " | " + name(v)
	}
}

// TestSplitMenu_Rows: the three ≡ rows do what they say, and with nothing to do
// each says why instead.
func TestSplitMenu_Rows(t *testing.T) {
	empty := newTestApp(t, t.TempDir())
	menuRow(t, empty, splitLabel)
	if empty.split.view != nil || !strings.Contains(empty.statusMsg, "No file") {
		t.Errorf("split with no file open: %q", empty.statusMsg)
	}

	a, files := paneApp(t, 2)
	for _, label := range []string{focusOtherLabel, closeSplitLabel} {
		a.statusMsg = ""
		menuRow(t, a, label)
		if a.split.view != nil || !strings.Contains(a.statusMsg, splitLabel) {
			t.Errorf("%s with one view: %q", label, a.statusMsg)
		}
	}
	menuRow(t, a, splitLabel)
	if got := shownFiles(a); got != "f0 | f0*" || a.statusMsg != splitHint {
		t.Fatalf("after the split: %s, %q", got, a.statusMsg)
	}
	a.openFile(files[1])
	menuRow(t, a, splitLabel)
	if got := shownFiles(a); got != "f0 | f1*" || !strings.Contains(a.statusMsg, "already") {
		t.Errorf("split twice: %s, %q", got, a.statusMsg)
	}
	menuRow(t, a, focusOtherLabel)
	if got := shownFiles(a); got != "f0* | f1" {
		t.Errorf("after going to the other view: %s", got)
	}
	menuRow(t, a, closeSplitLabel)
	if got := shownFiles(a); got != "f0*" || len(a.tabs) != 2 {
		t.Errorf("after closing the split: %s, %d tabs", got, len(a.tabs))
	}
	checkPanes(t, a)
}

// TestSplitMenu_WindowWithoutRoom: "Focus other view" is then the way to the view
// that isn't shown, and a second split says so.
func TestSplitMenu_WindowWithoutRoom(t *testing.T) {
	a, files := paneApp(t, 2)
	menuRow(t, a, splitLabel)
	a.openFile(files[1])
	paneResize(a, defaultSidebarWidth+2*paneMinCols)
	menuRow(t, a, splitLabel)
	if !strings.Contains(a.statusMsg, focusOtherLabel) {
		t.Errorf("split without the room: %q", a.statusMsg)
	}
	menuRow(t, a, focusOtherLabel)
	if got := paneText(a, true); !strings.Contains(got, "f0 line 0") || strings.Contains(got, "f1") {
		t.Errorf("the whole room shows:\n%s", got)
	}
}

// TestSplitMenu_TakesTheKeyboard: whatever else was being typed into, the next key
// goes to the view the row leads to.
func TestSplitMenu_TakesTheKeyboard(t *testing.T) {
	for name, focus := range map[string]func(a *App){
		"tree":           func(a *App) { a.focusTree() },
		"terminal":       func(a *App) { a.term.open, a.term.focused = true, true },
		"chat":           func(a *App) { a.chat.open, a.chat.focused = true, true },
		"git log filter": func(a *App) { a.gitLog.open, a.gitLog.filter.focused = true, true },
		"git walk":       func(a *App) { a.gitPanel.open, a.gitPanel.walk = true, true },
		"pinned list's filter": func(a *App) {
			a.showFindAll("line 1")
			a.findAllPin, a.modal = a.modal.(*findAllModal), nil
			a.findAllPin.focus = findAllFocusFilter
		},
	} {
		for _, row := range []string{splitLabel, focusOtherLabel} {
			t.Run(name+", "+row, func(t *testing.T) {
				a, _ := paneApp(t, 1)
				if row == focusOtherLabel {
					a.splitEditor()
				}
				focus(a)
				menuRow(t, a, row)
				typeKeys(a, "Z")
				if cur := a.activeTabPtr(); !strings.Contains(cur.Buffer.Lines[cur.Cursor.Line], "Z") {
					t.Errorf("a key after the row is not in the text: %q", cur.Buffer.Lines[cur.Cursor.Line])
				}
			})
		}
	}
}

// TestSplitMenu_EndsAnEditInADiff: text edited inside the compare panel has the
// caret of the view being left, also when the other view shows the same file.
func TestSplitMenu_EndsAnEditInADiff(t *testing.T) {
	for _, row := range []string{splitLabel, focusOtherLabel} {
		a, _ := paneApp(t, 1)
		if row == focusOtherLabel {
			a.splitEditor()
		}
		a.diffEdit.s = &diffEditSession{surf: diffSurfCompare, tab: a.activeTabPtr()}
		menuRow(t, a, row)
		if a.diffEdit.s != nil {
			t.Errorf("%s: the diff still has the keys", row)
		}
	}
}

// TestSplitContext_OverTheText: the right-click menu has "Split editor right" with
// one view and the other two with two. "The other" is the one not clicked in, and
// closing keeps the one that was.
func TestSplitContext_OverTheText(t *testing.T) {
	a, files := paneApp(t, 2)
	click := func(right bool) {
		a.draw()
		x, y, _, _ := a.paneRect(right)
		rightClick(a, x+10, y+3)
	}
	click(true)
	if m := a.modal.(*editorContextModal); contextRowIndex(m, focusOtherLabel) >= 0 || contextRowIndex(m, closeSplitLabel) >= 0 {
		t.Errorf("rows for a second view that isn't there: %v", labelsOf(m))
	}
	popupRow(t, a, splitLabel)
	a.openFile(files[1])
	if got := shownFiles(a); got != "f0 | f1*" {
		t.Fatalf("after the split: %s", got)
	}
	click(false)
	if m := a.modal.(*editorContextModal); contextRowIndex(m, splitLabel) >= 0 {
		t.Errorf("a third view is offered: %v", labelsOf(m))
	}
	popupRow(t, a, focusOtherLabel)
	if got := shownFiles(a); got != "f0 | f1*" {
		t.Errorf("clicked at the left, then the other: %s", got)
	}
	click(false)
	popupRow(t, a, closeSplitLabel)
	if got := shownFiles(a); got != "f0*" {
		t.Errorf("closed from the left: %s", got)
	}
	checkPanes(t, a)
}

// TestSplitContext_OnATab: the rows are about the tab clicked. It goes to the other
// view, whichever file that is, and the view the user was in stays as it is.
func TestSplitContext_OnATab(t *testing.T) {
	a, files := paneApp(t, 3)
	a.openFile(files[1])
	a.openFile(files[2])
	pick := func(file, row string) {
		t.Helper()
		a.draw()
		_, sy, _ := a.tabStripRect()
		rightClick(a, tabRectFor(t, a, file).X+2, sy)
		popupRow(t, a, row)
		checkPanes(t, a)
	}
	a.activeTabPtr().MoveCursorTo(editor.Position{Line: 9}, false)
	for _, step := range []struct {
		file int
		row  string
		want string
	}{
		{0, splitLabel, "f2 | f0*"},
		{1, "Show in other view", "f1* | f0"},
		{2, "Show in other view", "f1 | f2*"},
		{2, "Show in other view", "f2* | f2"}, // the one being worked in
		{2, "Show in other view", "f2 | f2*"},
		{0, closeSplitLabel, "f2*"},
		{2, splitLabel, "f2 | f2*"},
	} {
		pick(files[step.file], step.row)
		if got := shownFiles(a); got != step.want {
			t.Fatalf("%q on f%d: %s, want %s", step.row, step.file, got, step.want)
		}
	}
	if got := a.activeTabPtr().Cursor.Line; got != 9 {
		t.Errorf("f2's caret went to line %d on the way", got)
	}

	// A tab that closed while its menu was up.
	a.closeSplit()
	gone := a.tabs[0]
	a.closeTab(0)
	a.showInOtherPane(gone)
	if a.split.view != nil {
		t.Error("a split for a file that is closed")
	}
}

// TestSplitFromAPage: the page stays where it is, as the reader has it, and the
// source opens beside it at the passage being read, also when the file of the page
// beside is taken to this pane by its tab.
func TestSplitFromAPage(t *testing.T) {
	a, files := paneApp(t, 1)
	var sb strings.Builder
	for i := range 60 {
		fmt.Fprintf(&sb, "para %d\n\n", i) // on line 2*i
	}
	md := filepath.Join(filepath.Dir(files[0]), "doc.md")
	if err := os.WriteFile(md, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(md)
	page := a.activeTabPtr()
	page.SetMarkdownView(true)
	a.draw()
	page.MDScroll = 40
	a.draw()
	top := page.MDScroll

	check := func(when string) {
		t.Helper()
		checkPanes(t, a)
		left, right := paneText(a, false), paneText(a, true)
		if v := a.split.view; !v.IsMarkdownView() || v.MDScroll != top || !strings.HasPrefix(strings.TrimSpace(left), "para 20 ") {
			t.Fatalf("%s, the page: row %d, want %d\n%s", when, v.MDScroll, top, left)
		}
		if cur := a.activeTabPtr(); cur != page || cur.IsMarkdownView() || cur.Cursor.Line != 40 || !strings.HasPrefix(strings.TrimSpace(right), "41  para 20 ") {
			t.Fatalf("%s, the source: caret on line %d\n%s", when, cur.Cursor.Line, right)
		}
	}
	x, y, _, _ := a.editorRect()
	rightClick(a, x+10, y+3)
	popupRow(t, a, splitLabel)
	check("after the split")

	a.openFile(files[0])
	a.switchToTab(a.tabIndexOf(page))
	check("taken here by its tab")
}

// -----------------------------------------------------------------------------
// The pane beside, under the pointer
// -----------------------------------------------------------------------------

// besideCell is the screen cell where the pane beside draws a position.
func besideCell(t *testing.T, a *App, line, col int) (x, y int) {
	t.Helper()
	a.draw()
	a.withOtherPane(func() { x, y = cellFor(t, a, line, col) })
	return x, y
}

// pointAt is the pointer coming to rest on a cell, no button down.
func pointAt(a *App, x, y int) {
	a.handleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
}

// besideApp shows f0 at the left, scrolled down by ten lines, and at the right,
// being worked in, f0 again (same) or f1.
func besideApp(t *testing.T, same bool) (a *App, files []string) {
	t.Helper()
	a, files = paneApp(t, 2)
	a.splitEditor()
	if !same {
		a.openFile(files[1])
	}
	a.split.view.ScrollY = 10
	a.draw()
	return a, files
}

// checkStill fails unless the keyboard is in the right pane and its view is where
// besideApp put it.
func checkStill(t *testing.T, a *App, when string) {
	t.Helper()
	checkPanes(t, a)
	if cur := a.activeTabPtr(); !a.split.right || cur.ScrollY != 0 || cur.Cursor != (editor.Position{}) {
		t.Errorf("%s: right pane %v, scrolled to %d, caret %v", when, a.split.right, cur.ScrollY, cur.Cursor)
	}
}

// TestViewAt: a cell belongs to the view drawn there, one file in both panes or
// not, and to none on the rule, the tab strip and a book page's footer.
func TestViewAt(t *testing.T) {
	for _, same := range []bool{true, false} {
		a, _ := besideApp(t, same)
		for _, right := range []bool{false, true} {
			x, y, w, h := a.paneRect(right)
			want := a.split.view
			if right {
				want = a.activeTabPtr()
			}
			v, ok := a.viewAt(x+7, y+3)
			if !ok || v != (viewCell{tab: want, x: 7, y: 3, w: w, h: h}) {
				t.Errorf("same file %v, right %v: %+v, %v", same, right, v, ok)
			}
		}
		_, y, _, h := a.editorArea()
		for _, c := range [][2]int{{a.paneSeamX(), y + 3}, {a.paneSeamX() - 5, y - 1}, {a.paneSeamX() + 5, y + h}} {
			if _, ok := a.viewAt(c[0], c[1]); ok {
				t.Errorf("there is a view at %v", c)
			}
		}
	}

	a, _ := bookApp(t)
	paneResize(a, 160)
	a.splitEditor() // the page beside its source
	x, y, _, h := a.paneRect(false)
	if _, ok := a.viewAt(x+3, y+h-1); ok {
		t.Error("the footer of the page beside passes for its text")
	}
	if v, ok := a.viewAt(x+3, y+h-2); !ok || v.h != h-1 {
		t.Errorf("the last row of the page beside: %+v, %v", v, ok)
	}
}

// TestBeside_DiagnosticTooltip: the pointer resting on a problem in the pane beside
// opens its message, for the line THAT pane shows there, and moves nothing.
func TestBeside_DiagnosticTooltip(t *testing.T) {
	for _, same := range []bool{true, false} {
		a, files := besideApp(t, same)
		a.lsp.diags = map[string][]lsp.Diagnostic{files[0]: {{
			Range:   lsp.Range{Start: lsp.Position{Line: 12, Character: 3}, End: lsp.Position{Line: 12, Character: 7}},
			Message: "not a line",
		}}}
		x, y := besideCell(t, a, 12, 4)
		gx, _, _, _ := a.paneRect(false)
		for _, cx := range []int{x, gx} { // the word, and the gutter
			pointAt(a, cx, y)
			a.handleEvent(&diagTipEvent{seq: a.diagTip.seq})
			if !a.diagTip.open || !strings.Contains(paneText(a, false), "not a line") {
				t.Errorf("same file %v, column %d: no message", same, cx-gx)
			}
			checkStill(t, a, "after resting on a problem")
			pointAt(a, cx, y+3)
		}
		if a.diagTip.open || strings.Contains(paneText(a, false), "not a line") {
			t.Error("the message stays when the pointer leaves")
		}
		// The gutter's click door, which goes to the pane as any press does.
		a.handleEvent(tcell.NewEventMouse(gx, y, tcell.Button1, tcell.ModNone))
		if !a.diagTip.open || a.split.right || a.activeTabPtr().Path != files[0] {
			t.Errorf("a click on the gutter: open %v, right pane %v", a.diagTip.open, a.split.right)
		}
	}
}

// TestBeside_ChangePopup: a change bar in the pane beside answers the pointer, its
// popup can be entered and scrolled without going there, and a click in it opens
// the change of that file, in that pane.
func TestBeside_ChangePopup(t *testing.T) {
	for _, same := range []bool{true, false} {
		a, files := besideApp(t, same)
		var body []string
		for i := range 30 {
			body = append(body, fmt.Sprintf("-old %d", i))
		}
		body = append(body, "+f0 line 12")
		a.fileDiffs = map[string][]diffHunk{files[0]: {{Start: 12, End: 12, Kind: diffModified, Body: body}}}
		_, y := besideCell(t, a, 12, 0)
		px, _, _, _ := a.paneRect(false)
		_, annEnd := a.split.view.AnnotationCols()
		pointAt(a, px+annEnd, y)
		a.handleEvent(&hunkTipEvent{seq: a.hunkTip.seq})
		if left := paneText(a, false); !a.hunkTip.open || !strings.Contains(left, "-old 0") {
			t.Fatalf("same file %v: no popup\n%s", same, left)
		}
		bx, by := a.hunkTip.box.x+3, a.hunkTip.box.y+2
		pointAt(a, bx, by)
		a.handleEvent(tcell.NewEventMouse(bx, by, tcell.WheelDown, tcell.ModNone))
		if !strings.Contains(paneText(a, false), "-old 18") || a.split.view.ScrollY != 10 {
			t.Errorf("same file %v: the wheel in the popup scrolls it to %d, the text to %d", same, a.hunkTip.scroll, a.split.view.ScrollY)
		}
		checkStill(t, a, "after reading a change")

		pressAt(a, bx, by)
		m, ok := a.modal.(*hunkViewModal)
		if !ok || a.split.right || m.tab != a.activeTabPtr() || m.tab.Path != files[0] {
			t.Fatalf("same file %v: a click in the popup opens %T, right pane %v", same, a.modal, a.split.right)
		}
		m.revert(a)
		if got := m.tab.Buffer.Lines[12]; got != "old 0" {
			t.Errorf("reverted: line 12 is %q", got)
		}
		checkPanes(t, a)
	}
}

// TestBeside_ChangePopupGoesWithItsFile: the popup is about the file in the pane it
// was opened over, so it goes when that pane shows another one.
func TestBeside_ChangePopupGoesWithItsFile(t *testing.T) {
	a, files := besideApp(t, false)
	a.fileDiffs = map[string][]diffHunk{files[0]: {{Start: 12, End: 12, Kind: diffAdded, Body: []string{"+new"}}}}
	_, y := besideCell(t, a, 12, 0)
	px, _, _, _ := a.paneRect(false)
	_, annEnd := a.split.view.AnnotationCols()
	if !a.openHunkTipAt(px+annEnd, y) || !a.hunkTipVisible() {
		t.Fatal("setup: no popup")
	}
	a.swapPanes()
	a.split.right = !a.split.right // the two files have changed places
	if a.hunkTipVisible() {
		t.Error("the popup stays up over another file")
	}
}

// TestBeside_Hover: resting on a name in the pane beside asks about that name in
// that file, and shows the answer.
func TestBeside_Hover(t *testing.T) {
	a, fake, path := newDwellApp(t)
	paneResize(a, 140)
	other := filepath.Join(a.rootDir, "b.txt")
	writeFileT(t, other, "words\n")
	a.splitEditor()
	a.openFile(other) // which no server knows
	x, y := besideCell(t, a, 2, 7)
	pointAt(a, x, y)
	seq := dwellFire(t, a, fake)
	if pos, _ := fake.hoverAsked(); pos != (lsp.Position{Line: 2, Character: 7}) {
		t.Errorf("asked about %+v", pos)
	}
	dwellAnswer(a, path, seq, x, y, "func alpha() int")
	if !a.hoverDwell.open || a.activeTabPtr().Path != other {
		t.Errorf("open %v, working in %s", a.hoverDwell.open, a.activeTabPtr().Path)
	}
	// The other way round: over the text no server knows nothing is asked.
	_, before := fake.hoverAsked()
	pointAt(a, x, y+1)
	ox, oy := cellFor(t, a, 0, 1)
	pointAt(a, ox, oy)
	a.handleHoverDwellTick(&hoverDwellEvent{seq: a.hoverDwell.seq})
	if _, n := fake.hoverAsked(); n != before {
		t.Error("the server was asked about a file it doesn't have")
	}
}

// TestBeside_OverflowMarkers: both panes say that there is more, each for itself.
// A click on a marker of the pane beside turns that pane and leaves the keyboard,
// also at the left, where the marker stands in the zone that drags the rule; and
// the pane beside doesn't say that "the cursor" is that way.
func TestBeside_OverflowMarkers(t *testing.T) {
	for _, same := range []bool{true, false} {
		a, _ := besideApp(t, same)
		check := func(right, up bool) {
			t.Helper()
			a.draw()
			a.screen.Show()
			x, y, w, h := a.paneRect(right)
			for _, c := range []struct {
				y    int
				r    rune
				want bool
			}{{y, overflowUpRune, up}, {y + h - 1, overflowDownRune, true}} {
				if got := screenRuneAt(t, a, x+w-1, c.y) == c.r; got != c.want {
					t.Errorf("same file %v, right %v: %c is %v, want %v", same, right, c.r, got, c.want)
				}
			}
		}
		check(false, true)
		check(true, false)

		x, y, w, h := a.paneRect(false)
		// Its caret is on line 0, above what it shows.
		if m := markerAt(t, a, x+w-1, y); m.off.caret || m.off.lines != 10 {
			t.Errorf("above in the pane beside: %+v", m.off)
		}
		pressAt(a, x+w-1, y+h-1)
		// A page, but never past the last of the 61 lines.
		if got, want := a.split.view.ScrollY, 61-h; got != want || a.dragMode != "" {
			t.Errorf("a click on ▾: scrolled to %d, want %d; drag %q", got, want, a.dragMode)
		}
		checkStill(t, a, "after a click on a marker beside")
		pointAt(a, x+w-1, y)
		a.handleEvent(&overflowTipEvent{seq: a.overflowTip.seq})
		if !a.overflowTip.open || !strings.Contains(strings.Join(a.overflowTip.lines, " "), "lines above") {
			t.Errorf("resting on ▴: %q", a.overflowTip.lines)
		}
	}
}

// TestBeside_PageLinks: a link on a page beside says where it goes, without the
// keys that would pick one on the page being worked in, and takes one click.
func TestBeside_PageLinks(t *testing.T) {
	a := previewDoc(t, "[there](other.md) and more\n")
	other := writeFileAt(t, a.rootDir, "other.md", "# Other\n")
	paneResize(a, 140)
	x, y := mdLinkCell(t, a, "other.md")
	if tip, ok := a.buttonTipAt(x, y); !ok || tip.keys == "" {
		t.Fatalf("setup: with one pane the label is %+v", tip)
	}
	a.splitEditor() // the source, at the right
	a.draw()
	tip, ok := a.buttonTipAt(x, y)
	if !ok || tip.text[0] != "Open other.md" || tip.keys != "" || tip.keyFn != nil {
		t.Errorf("the label beside: %+v, %v", tip, ok)
	}
	pressAt(a, x, y)
	pointAt(a, x, y) // the release
	if cur := a.activeTabPtr(); cur.Path != other || a.split.right {
		t.Errorf("one click: %s, right pane %v", cur.Path, a.split.right)
	}
	checkPanes(t, a)
}

// TestBeside_PickedLink: the link picked with Tab is drawn as picked only while
// Enter would follow it, and is still the picked one on the way back.
func TestBeside_PickedLink(t *testing.T) {
	a := previewDoc(t, "[there](other.md) and more\n")
	paneResize(a, 140)
	a.splitEditor() // the source, at the right
	a.focusOtherPane()
	x, y := mdLinkCell(t, a, "other.md")
	pressKey(a, tcell.KeyTab)
	picked := func() bool {
		a.draw()
		_, _, st, _ := a.screen.GetContent(x, y)
		_, _, attr := st.Decompose()
		return attr&tcell.AttrReverse != 0
	}
	if !picked() {
		t.Fatal("setup: the link isn't drawn as picked")
	}
	a.focusOtherPane()
	if picked() {
		t.Error("the page beside still shows a picked link")
	}
	a.focusOtherPane()
	if !picked() || pickedDest(a) != "other.md" {
		t.Error("the pick is gone on the way back")
	}
}

// TestBeside_BookFooter: the page beside has a footer whose buttons say what they
// do and take one click.
func TestBeside_BookFooter(t *testing.T) {
	a, _ := bookApp(t)
	paneResize(a, 160)
	a.splitEditor()
	a.draw()
	var next btnRect
	a.withOtherPane(func() { f, _ := a.bookFooterLayout(); next = f.next })
	tip, ok := a.buttonTipAt(next.x+1, next.y)
	if !ok || tip.text[0] != "Next chapter" || tip.keys != "" {
		t.Fatalf("the label: %+v, %v", tip, ok)
	}
	pressAt(a, next.x+1, next.y)
	if left := paneText(a, false); a.split.right || !strings.Contains(left, "One") {
		t.Errorf("one click: right pane %v\n%s", a.split.right, left)
	}
	checkPanes(t, a)
}

// TestBeside_ConflictButtons: one click on a conflict's button settles it in the
// pane beside, where it was made for.
func TestBeside_ConflictButtons(t *testing.T) {
	a, paths := conflictTestApp(t, "c.go", "d.txt")
	paneResize(a, 200)
	a.splitEditor()
	a.openFile(paths[1])
	a.draw()
	a.screen.Show()
	x, y := lensCell(t, a, "Accept current") // the first on the row, so the left pane's
	if px, _, pw, _ := a.paneRect(false); x < px || x >= px+pw {
		t.Fatalf("setup: the button is at %d", x)
	}
	pressAt(a, x, y)
	cur := a.activeTabPtr()
	if a.split.right || cur.Path != paths[0] || len(cur.Conflicts()) != 0 || len(a.split.view.Conflicts()) != 1 {
		t.Errorf("right pane %v, %s: %d conflicts here, %d beside", a.split.right, cur.Path, len(cur.Conflicts()), len(a.split.view.Conflicts()))
	}
	if cur.Buffer.Lines[1] != "var a = 1" {
		t.Errorf("settled as %q", cur.Buffer.Lines[1])
	}
}

// TestBeside_ClickPastAList: with the Find-all list open a click on a line in the
// pane beside goes to that line there, as it does in this one. The caret here stays
// on the hit, and the tints go back to the view that lent them.
func TestBeside_ClickPastAList(t *testing.T) {
	for _, same := range []bool{true, false} {
		for _, dockRight := range []bool{false, true} {
			a, files := besideApp(t, same)
			paneResize(a, 220) // room for both panes and a list at the right
			a.findAllDockRight = dockRight
			here := a.activeTabPtr()
			here.SetFindQuery("line 9") // what the list borrows and gives back
			a.showFindAll("line 7")
			if a.findAllVisible() == nil || here.Cursor.Line != 7 {
				t.Fatalf("setup: caret on line %d", here.Cursor.Line)
			}
			x, y := besideCell(t, a, 15, 3)
			pressAt(a, x, y)
			cur, v := a.activeTabPtr(), a.split.view
			if a.modal != nil || a.split.right || cur.Path != files[0] || cur.Cursor != (editor.Position{Line: 15, Col: 3}) {
				t.Errorf("same file %v: %T, right pane %v, caret %v", same, a.modal, a.split.right, cur.Cursor)
			}
			if v.Cursor.Line != 7 || v.FindQuery != "line 9" || cur.FindQuery != "" {
				t.Errorf("same file %v: the pane left has its caret on line %d and looks for %q; here %q", same, v.Cursor.Line, v.FindQuery, cur.FindQuery)
			}
			checkPanes(t, a)
		}
	}
}

// TestBeside_ClickPastAListOnAPage: a pane without lines to land on is gone to all
// the same. A project list must not open its highlighted row instead.
func TestBeside_ClickPastAListOnAPage(t *testing.T) {
	a := previewDoc(t, "some words\n")
	page := a.activeTabPtr().Path
	other := writeFileAt(t, a.rootDir, "b.txt", "one\ntwo\n")
	paneResize(a, 140)
	a.splitEditor()
	a.openFile(other)
	a.openLocationsPanel("Uses", "one", []refLoc{{path: other, text: "one"}, {path: other, line: 1, text: "two"}}, false)
	if a.findAllVisible() == nil {
		t.Fatal("setup: no list")
	}
	a.draw()
	x, y, _, _ := a.paneRect(false)
	pressAt(a, x+5, y+3)
	if cur := a.activeTabPtr(); a.modal != nil || a.split.right || cur.Path != page || !cur.IsMarkdownView() {
		t.Errorf("%T is up, right pane %v, %s", a.modal, a.split.right, cur.Path)
	}
	checkPanes(t, a)
}

// TestBeside_ClickPastThePrompt: past the live prompt a click in the pane beside
// goes there and, for the pane left, cancels: its view is back where it was.
func TestBeside_ClickPastThePrompt(t *testing.T) {
	for _, same := range []bool{true, false} {
		a, _ := besideApp(t, same)
		here := a.activeTabPtr()
		m := openLiveFindAll(t, a, here, editor.Position{})
		retype(a, m, "line 50")
		a.draw()
		if here.Cursor.Line != 50 {
			t.Fatalf("setup: caret on line %d", here.Cursor.Line)
		}
		x, y := besideCell(t, a, 12, 3)
		pressAt(a, x, y)
		cur, v := a.activeTabPtr(), a.split.view
		if a.modal != nil || a.split.right || cur.Cursor != (editor.Position{Line: 12, Col: 3}) {
			t.Errorf("same file %v: %T, right pane %v, caret %v", same, a.modal, a.split.right, cur.Cursor)
		}
		if v.Cursor.Line != 0 || v.ScrollY != 0 || v.FindQuery != "" || cur.FindQuery != "" {
			t.Errorf("same file %v: the pane left is on line %d, scrolled to %d, looking for %q", same, v.Cursor.Line, v.ScrollY, v.FindQuery)
		}
		checkPanes(t, a)
	}
}

// -----------------------------------------------------------------------------
// Every door that closes tabs
// -----------------------------------------------------------------------------

// panesShow names what is shown, "f2 | f0": the file worked in, then the one
// beside. A markdown page is marked with a *.
func panesShow(a *App) string {
	name := func(v *editor.Tab) string {
		s := strings.TrimSuffix(v.DisplayName(), ".txt")
		if v.IsMarkdownView() {
			s += "*"
		}
		return s
	}
	if a.activeTabPtr() == nil {
		return ""
	}
	s := name(a.activeTabPtr())
	if a.split.view != nil {
		s += " | " + name(a.split.view)
	}
	return s
}

// paneDoors are the ways to close the one file t, all but the strip's own index
// (closeTab), which they end in.
var paneDoors = map[string]func(a *App, t *editor.Tab){
	"its ×": func(a *App, t *editor.Tab) {
		a.draw()
		for _, r := range a.lastTabRects {
			if r.Index == a.tabIndexOf(t) {
				pressAt(a, r.CloseX, 0)
				a.handleEvent(tcell.NewEventMouse(r.CloseX, 0, tcell.ButtonNone, tcell.ModNone))
			}
		}
	},
	"saved and closed": func(a *App, t *editor.Tab) { a.saveThenClose(t) },
	"its group closed": func(a *App, t *editor.Tab) {
		g := a.newTabGroup("g", "")
		a.addTabToGroup(t, g)
		a.closeTabGroupTabs(g)
	},
	"deleted":              func(a *App, t *editor.Tab) { a.doDeletePath(t.Path) },
	"deleted with others":  func(a *App, t *editor.Tab) { a.doDeletePaths([]string{t.Path}) },
	"deleted in git panel": func(a *App, t *editor.Tab) { a.gitPanelDoDelete([]string{t.Path}, "it") },
	"in the Trash":         func(a *App, t *editor.Tab) { a.handleTrashDone(&trashDoneEvent{moved: []string{t.Path}}) },
	"moved to a cats split": func(a *App, t *editor.Tab) {
		a.catsSplitMoved(&catsEvent{kind: catsKindSplitMoved, clipTab: t})
	},
}

// TestPanes_EveryDoorClosesAlike: whichever way a file goes, it goes from both panes,
// and what is left on the screen is what TestPanes_ClosingFiles says of closeTab.
func TestPanes_EveryDoorClosesAlike(t *testing.T) {
	for door, shut := range paneDoors {
		for name, tc := range map[string]struct {
			beside, here, close int
			want                string
		}{
			"the file here":     {0, 1, 1, "f2 | f0"},
			"the file beside":   {0, 1, 0, "f1"},
			"in both panes":     {1, 1, 1, "f2"},
			"one out of sight":  {0, 1, 2, "f1 | f0"},
			"the next is there": {1, 0, 0, "f2 | f1"},
		} {
			t.Run(door+"/"+name, func(t *testing.T) {
				a, files := paneApp(t, 3)
				for _, f := range files {
					a.openFile(f)
				}
				a.switchToTab(tc.beside)
				a.splitEditor()
				a.switchToTab(tc.here)
				gone := a.tabs[tc.close]
				shut(a, gone)
				a.draw()
				checkPanes(t, a)
				if a.tabIndexOf(gone) >= 0 || len(a.tabs) != 2 {
					t.Fatalf("still open: %d tabs", len(a.tabs))
				}
				if got := panesShow(a); got != tc.want {
					t.Errorf("shown: %q, want %q", got, tc.want)
				}
			})
		}
	}
}

// TestPanes_CloseAsksOnce: a file with unsaved text in both panes is one question,
// from the × and from quitting. The answer is about the file, so Cancel leaves
// both views and the other two close both.
func TestPanes_CloseAsksOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		answer func(m *dirtyModal, a *App)
		text   string // the file's first line afterwards
		want   string
	}{
		"save":    {(*dirtyModal).save, "xf0 line 0", "f1"},
		"discard": {(*dirtyModal).discard, "f0 line 0", "f1"},
		"cancel": {func(m *dirtyModal, a *App) {
			a.handleEvent(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
		}, "f0 line 0", "f0 | f0"},
	} {
		t.Run(name, func(t *testing.T) {
			a, files := paneApp(t, 2)
			a.openFile(files[1])
			a.openFile(files[0])
			a.splitEditor()
			typeKeys(a, "x")
			if n := a.dirtyTabCount(); n != 1 {
				t.Errorf("quitting would ask about %d files", n)
			}
			paneDoors["its ×"](a, a.activeTabPtr())
			m := dirtyOf(a)
			if m == nil {
				t.Fatal("no question")
			}
			tc.answer(m, a)
			if a.modal != nil {
				t.Fatalf("a second question: %T", a.modal)
			}
			a.draw()
			checkPanes(t, a)
			if got := panesShow(a); got != tc.want {
				t.Errorf("shown: %q, want %q", got, tc.want)
			}
			disk, _ := os.ReadFile(files[0])
			if first, _, _ := strings.Cut(string(disk), "\n"); first != tc.text {
				t.Errorf("the file begins with %q, want %q", first, tc.text)
			}
		})
	}
}

// TestPanes_CloseOtherTabs: the file that is kept is the one worked in afterwards and
// is there once. When it was beside, the user is taken to it, and what stood in the
// other pane stays there if it has unsaved text.
func TestPanes_CloseOtherTabs(t *testing.T) {
	for name, tc := range map[string]struct {
		beside, here, keep int
		dirty              []int
		want               string
	}{
		"the one here":                    {1, 0, 0, nil, "f0"},
		"the one beside":                  {1, 0, 1, nil, "f1"},
		"one out of sight":                {1, 0, 2, nil, "f2"},
		"in both panes":                   {0, 0, 0, nil, "f0 | f0"},
		"here, unsaved beside":            {1, 0, 0, []int{1}, "f0 | f1"},
		"beside, unsaved here":            {1, 0, 1, []int{0}, "f1 | f0"},
		"beside, unsaved out of sight":    {1, 0, 1, []int{2}, "f1"},
		"beside, after the unsaved":       {2, 1, 2, []int{0}, "f2"},
		"out of sight, unsaved beside":    {1, 0, 2, []int{1}, "f2 | f1"},
		"out of sight, unsaved both here": {1, 0, 2, []int{0, 1}, "f2 | f1"},
	} {
		t.Run(name, func(t *testing.T) {
			a, files := paneApp(t, 3)
			a.autoSaveEnabled = false // a switch would save the one left behind
			for _, f := range files {
				a.openFile(f)
			}
			a.switchToTab(tc.beside)
			a.splitEditor()
			a.switchToTab(tc.here)
			for _, i := range tc.dirty {
				a.tabs[i].InsertRune('x')
			}
			// The kept view stays where it was scrolled to.
			keep := a.tabs[tc.keep]
			keep.MoveCursorTo(editor.Position{Line: 40}, false)
			a.closeOtherTabs(keep)
			a.draw()
			checkPanes(t, a)
			if got := panesShow(a); got != tc.want {
				t.Errorf("shown: %q, want %q", got, tc.want)
			}
			if a.activeTabPtr() != keep || keep.Cursor.Line != 40 {
				t.Errorf("worked in: %s at line %d", a.activeTabPtr().DisplayName(), a.activeTabPtr().Cursor.Line)
			}
			if len(a.tabs) != 1+len(tc.dirty) {
				t.Errorf("%d tabs are left", len(a.tabs))
			}
		})
	}
}

// TestPanes_CloseGroup: a group that holds the file here, or both, goes as if its
// tabs were closed one by one; the pane goes on with a file that isn't in it.
func TestPanes_CloseGroup(t *testing.T) {
	for name, tc := range map[string]struct {
		beside, here int
		group        []int
		want         string
	}{
		"here and the next":  {0, 1, []int{1, 2}, "f3 | f0"},
		"both":               {0, 1, []int{0, 1}, "f2"},
		"all but the beside": {0, 1, []int{1, 2, 3}, "f0"},
		"beside and another": {3, 0, []int{2, 3}, "f0"},
	} {
		t.Run(name, func(t *testing.T) {
			a, files := paneApp(t, 4)
			for _, f := range files {
				a.openFile(f)
			}
			a.switchToTab(tc.beside)
			a.splitEditor()
			a.switchToTab(tc.here)
			g := a.newTabGroup("g", "")
			var in []*editor.Tab
			for _, i := range tc.group {
				in = append(in, a.tabs[i])
			}
			for _, tab := range in {
				a.addTabToGroup(tab, g)
			}
			a.closeTabGroupTabs(g)
			a.draw()
			checkPanes(t, a)
			if got := panesShow(a); got != tc.want {
				t.Errorf("shown: %q, want %q", got, tc.want)
			}
		})
	}
}

// TestPanes_CloseBook: the page the book opened goes with the book, except when the
// pane beside shows it or its source. The user set that up, and it is not what they
// are in and closing.
func TestPanes_CloseBook(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(a *App, dir string)
		want  string
	}{
		"alone": {func(a *App, dir string) {}, ""},
		"beside its source": {func(a *App, dir string) {
			a.splitEditor()
			a.focusOtherPane()
		}, "1-one.md* | 1-one.md"},
		"its source worked in": {func(a *App, dir string) { a.splitEditor() }, "1-one.md | 1-one.md*"},
		"with another file beside it": {func(a *App, dir string) {
			a.splitEditor()
			a.openFile(filepath.Join(dir, "2-two.md"))
			a.focusOtherPane()
		}, "2-two.md"},
		"beside another file": {func(a *App, dir string) {
			a.splitEditor()
			a.openFile(filepath.Join(dir, "2-two.md"))
			a.focusOtherPane()
			a.activeTabPtr().SetMarkdownView(true)
			a.focusOtherPane()
		}, "2-two.md | 1-one.md*"},
	} {
		t.Run(name, func(t *testing.T) {
			a, dir := bookApp(t)
			paneResize(a, 160)
			a.bookJump(1)
			tc.setup(a, dir)
			a.menuCloseBook()
			a.draw()
			checkPanes(t, a)
			if got := panesShow(a); got != tc.want {
				t.Errorf("shown: %q, want %q", got, tc.want)
			}
		})
	}
}

// TestPanes_QuestionGoesToItsFile: a save that is stopped because the file changed on
// disk puts the file in front of the user. When it is beside already that is the pane
// it is in, and the file being worked on stays in the other. Saving it was part of
// closing it, so "Keep mine" does both.
func TestPanes_QuestionGoesToItsFile(t *testing.T) {
	a, files := paneApp(t, 2)
	a.openFile(files[1])
	a.splitEditor()
	a.openFile(files[0])
	beside := a.split.view
	beside.InsertRune('x')
	externalWrite(t, files[1], "theirs\n", 60)

	paneDoors["its ×"](a, beside)
	dirtyOf(a).save(a)
	a.draw()
	checkPanes(t, a)
	m := conflictOf(a)
	if got := panesShow(a); m == nil || got != "f1 | f0" {
		t.Fatalf("shown: %q under %T", got, a.modal)
	}
	m.hover = 1 // [ Keep mine ]
	m.activate(a)
	a.draw()
	checkPanes(t, a)
	disk, _ := os.ReadFile(files[1])
	if got := panesShow(a); got != "f0" || !strings.HasPrefix(string(disk), "xf1 line 0\n") {
		t.Errorf("shown: %q, and the file begins with %.12q", got, disk)
	}
}
