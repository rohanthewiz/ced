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
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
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
// touching panes.go run it with 1000 (about a minute on four cores, a quarter each).
const paneSeeds = 40

// TestPanes_RandomSessions does whatever can be done to tabs and panes in random
// order. After each step the picture in panes.go's header holds; a file keeps its
// Tab as long as it is open; and nothing done in one pane changes what the other
// one shows, unless the text itself changed or its file was closed. One of the
// files is a markdown page, so that a page is taken from pane to pane as well.
func TestPanes_RandomSessions(t *testing.T) {
	a, files := paneApp(t, 4)
	md := filepath.Join(filepath.Dir(files[0]), "page.md")
	if err := os.WriteFile(md, []byte(strings.Repeat("some words\n\n", 60)), 0o644); err != nil {
		t.Fatal(err)
	}
	files = append(files, md)
	shows := func(v *editor.Tab) string {
		switch {
		case v == nil:
			return "nothing"
		case v.IsMarkdownView():
			return fmt.Sprint(v.Path, " page ", v.MDScroll)
		}
		return fmt.Sprint(v.Path, v.Cursor.Line, v.ScrollY)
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
			switch op := rnd.Intn(11); op {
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
