// =============================================================================
// File: internal/app/bookpanel_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// panelLines is the contents panel as drawn, one trimmed string per row.
func panelLines(a *App) []string {
	a.draw()
	a.screen.Show()
	px, py, pw, ph := a.toolBodyRect(toolBook)
	cells, w, _ := a.screen.(tcell.SimulationScreen).GetContents()
	var out []string
	for y := py; y < py+ph; y++ {
		var sb strings.Builder
		for x := px; x < px+pw; x++ {
			sb.WriteString(string(cells[y*w+x].Runes))
		}
		out = append(out, strings.TrimSpace(sb.String()))
	}
	return out
}

// TestBookPanel_ListsPagesAndSections pins the rows: parts, pages, the mark
// on the one being read, and its sections under it alone.
func TestBookPanel_ListsPagesAndSections(t *testing.T) {
	a, _ := bookApp(t)
	a.bookJump(1)
	got := panelLines(a)[:9]
	want := []string{"My Book", "Part A", "▸ 1. One", "Early", "Late", "2. Two", "Part B", "3. Three", ""}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rows = %q, want %q", got, want)
		}
	}
	if title := a.toolHeaderTitle(toolBook); !strings.Contains(title, "Contents · 2/4") {
		t.Errorf("header = %q", title)
	}
}

// TestBookPanel_ClicksGoThere pins the two clickable kinds of row, and that
// a part's name is not one.
func TestBookPanel_ClicksGoThere(t *testing.T) {
	a, _ := bookApp(t)
	a.bookJump(1)
	a.draw()
	px, py, _, _ := a.toolBodyRect(toolBook)
	click := func(row int) {
		a.handleEvent(tcell.NewEventMouse(px+4, py+row, tcell.Button1, tcell.ModNone))
		a.handleEvent(tcell.NewEventMouse(px+4, py+row, tcell.ButtonNone, tcell.ModNone))
		a.draw()
	}
	click(4) // "Late"
	tab := a.activeTabPtr()
	if !tab.IsMarkdownView() || tab.MDScroll == 0 {
		t.Fatalf("the section click did not scroll")
	}
	for i, r := range a.bookRows() {
		if r.kind == bookRowSection && r.here != (i == 4) {
			t.Errorf("section row %d: here = %v", i, r.here)
		}
	}
	click(6) // "Part B"
	wantPage(t, a, "1-one.md", 1)
	click(7) // "3. Three"
	wantPage(t, a, "3-three.md", 1)
	click(20) // past the end
	wantPage(t, a, "3-three.md", 1)
}

// TestBookPanel_FollowsTheReaderNotTheWheel pins the scroll rule on a panel
// too short for the list: a page turn reveals the page, and a wheel over the
// panel is not undone by the next frame.
func TestBookPanel_FollowsTheReaderNotTheWheel(t *testing.T) {
	a, _ := bookApp(t)
	// On the bottom edge at its least height, for a list of eight rows.
	a.setToolDock(toolBook, dockBottom)
	a.setToolHeight(toolBook, toolMinBottomRows)
	a.bookJump(3)
	a.draw()
	if a.book.scroll == 0 {
		t.Fatal("the page being read should have been revealed")
	}
	px, py, _, _ := a.toolBodyRect(toolBook)
	a.scrollAt(px+1, py+1, -100)
	a.draw()
	if a.book.scroll != 0 {
		t.Error("the wheel was undone")
	}
	if markers := a.overflowMarkers(); len(markers) == 0 {
		t.Error("a list that runs on should say so")
	}
}

// TestBookPanel_DockManners pins the tree's side: another tool claiming the
// edge does not bring the tree back under it, and a refusal costs nothing.
func TestBookPanel_DockManners(t *testing.T) {
	a, _ := bookApp(t)
	a.setToolDock(toolProblems, dockLeft)
	a.showTool(toolProblems)
	if a.toolOpen(toolBook) || a.sidebarShown {
		t.Error("the edge shows one tool")
	}

	b := newTestApp(t, t.TempDir())
	b.menuToggleBookContents()
	if b.toolOpen(toolBook) || !b.sidebarShown || b.statusMsg != bookNoneMsg {
		t.Errorf("no book: panel %v, tree %v, %q", b.toolOpen(toolBook), b.sidebarShown, b.statusMsg)
	}
}

// TestBookPanel_ShowPicksUpTheLastBook pins the panel's own door: with no
// book open it lists the one read last, its place kept.
func TestBookPanel_ShowPicksUpTheLastBook(t *testing.T) {
	a, _ := bookApp(t)
	a.bookJump(2)
	a.bookAfterEvent()
	a.menuCloseBook()
	a.menuToggleBookContents()
	if !a.toolOpen(toolBook) || a.bookIndex() != 2 || len(a.tabs) != 0 {
		t.Errorf("panel %v, page %d, %d tabs", a.toolOpen(toolBook), a.bookIndex(), len(a.tabs))
	}
	if a.bookContentsToggleLabel() != "Hide book contents" {
		t.Error("label")
	}
}

// TestTreeContext_ReadAsBookOnlyOnMarkdownFolders pins the row's condition.
func TestTreeContext_ReadAsBookOnlyOnMarkdownFolders(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"docs", "src"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "a.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	for _, n := range a.tree.Root.Children {
		a.openTreeContext(n, 5, 5)
		has := false
		for _, it := range contextOf(a).items {
			has = has || it.label == "Read as a book"
		}
		if has != (n.Name == "docs") {
			t.Errorf("%s: offered = %v", n.Name, has)
		}
		a.closeModal()
	}
}
