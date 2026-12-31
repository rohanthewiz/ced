// =============================================================================
// File: internal/app/gitpanelkeys_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/session"
)

// pressKeys sends plain non-rune keys through the real router.
func pressKeys(a *App, keys ...tcell.Key) {
	for _, k := range keys {
		a.handleEvent(tcell.NewEventKey(k, 0, tcell.ModNone))
	}
}

// changedRepoApp is an App on a repository with f.txt and g.txt changed on their
// second line, and f.txt open.
func changedRepoApp(t *testing.T) (a *App, f, g string) {
	t.Helper()
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, f, g := twoFileRepo(t)
	writeFileT(t, f, "one\nF\n")
	writeFileT(t, g, "two\nG\n")
	a = newTestApp(t, repo)
	a.refreshGitStatus()
	a.openFile(f)
	return a, f, g
}

// TestGitPanelKeys_OpeningTakesTheArrows is the report this came from: straight
// after Esc-g the arrows move among the changed files, each one's diff loads, and
// neither they nor typing reach the file behind the panel.
func TestGitPanelKeys_OpeningTakesTheArrows(t *testing.T) {
	a, f, g := changedRepoApp(t)
	a.focusTree() // whatever had the keyboard gives it up
	a.leaderGitPanel()
	if !a.gitPanel.focused || a.treeFocus {
		t.Fatalf("panel focus %v, tree focus %v; want the panel alone", a.gitPanel.focused, a.treeFocus)
	}
	tab := a.activeTabPtr()
	before, caret := tab.Buffer.String(), tab.Cursor

	pressKeys(a, tcell.KeyDown)
	if sel, _ := a.gitPanelSelectedFile(); !samePath(sel.Path, g) {
		t.Fatalf("Down selected %q, want g.txt", sel.Path)
	}
	pumpAppEvents(t, a, func() bool { return strings.Contains(strings.Join(a.gitPanel.diffLines, "\n"), "+G") })
	pressKeys(a, tcell.KeyUp)
	if sel, _ := a.gitPanelSelectedFile(); !samePath(sel.Path, f) {
		t.Fatalf("Up selected %q, want f.txt", sel.Path)
	}

	a.handleEvent(tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone))
	if tab.Buffer.String() != before || tab.Cursor != caret {
		t.Error("keys aimed at the panel reached the buffer")
	}
}

// TestGitPanelKeys_ListEnds pins the moves that have an edge: no wrapping, Home
// and End, and a key held at the end leaving the diff where it was scrolled to.
func TestGitPanelKeys_ListEnds(t *testing.T) {
	a := walkTestApp(t)
	a.focusGitPanel()
	for _, step := range []struct {
		key  tcell.Key
		want int
	}{
		{tcell.KeyUp, 0}, {tcell.KeyEnd, 2}, {tcell.KeyDown, 2}, {tcell.KeyUp, 1}, {tcell.KeyHome, 0},
	} {
		pressKeys(a, step.key)
		if a.gitPanel.selected != step.want {
			t.Fatalf("%v went to row %d, want %d", tcell.KeyNames[step.key], a.gitPanel.selected, step.want)
		}
	}
	for range 60 {
		a.gitPanel.diffLines = append(a.gitPanel.diffLines, "+line")
	}
	pressKeys(a, tcell.KeyPgDn)
	at := a.gitPanel.diffScroll
	if at == 0 {
		t.Fatal("PgDn should page the diff")
	}
	pressKeys(a, tcell.KeyUp)
	if a.gitPanel.diffScroll != at {
		t.Error("Up on the first file scrolled its diff back to the top")
	}
}

// TestGitPanelKeys_EnterOpensAtTheChange pins the way into the file: the caret is
// on the changed line and the editor has the keyboard.
func TestGitPanelKeys_EnterOpensAtTheChange(t *testing.T) {
	a, _, g := changedRepoApp(t)
	a.leaderGitPanel()
	pressKeys(a, tcell.KeyDown)
	pumpAppEvents(t, a, func() bool { return samePath(a.gitPanel.diffPath, g) })
	pressKeys(a, tcell.KeyEnter)

	tab := a.activeTabPtr()
	if !samePath(tab.Path, g) || tab.Cursor.Line != 1 {
		t.Fatalf("opened %q at line %d, want g.txt at 1", tab.Path, tab.Cursor.Line)
	}
	if a.gitPanel.focused || !a.gitPanel.open {
		t.Errorf("focused %v open %v; want the panel up without the keyboard", a.gitPanel.focused, a.gitPanel.open)
	}
}

// TestGitPanelKeys_EnterOnADeletedFile pins that a file git lists as deleted is
// not opened as a new empty one under its name.
func TestGitPanelKeys_EnterOnADeletedFile(t *testing.T) {
	a := walkTestApp(t) // its paths don't exist
	a.focusGitPanel()
	pressKeys(a, tcell.KeyEnter)
	if len(a.tabs) != 0 || !strings.Contains(a.statusMsg, "nothing to open") {
		t.Errorf("%d tabs, flash %q", len(a.tabs), a.statusMsg)
	}
	if !a.gitPanel.focused {
		t.Error("the list should keep the keyboard when nothing opened")
	}
}

// TestLeaderGitPanel pins the three answers of Esc-g on an open panel: take the
// keyboard, close when it has it, and close a clean one, which can't take it.
func TestLeaderGitPanel(t *testing.T) {
	a, _, _ := changedRepoApp(t)
	a.leaderGitPanel()
	ex, ey, _, _ := a.editorRect()
	a.handleEvent(tcell.NewEventMouse(ex+8, ey, tcell.Button1, 0))
	a.handleEvent(tcell.NewEventMouse(ex+8, ey, tcell.ButtonNone, 0))
	if !a.gitPanel.open || a.gitPanel.focused {
		t.Fatal("a click in the editor should take the keyboard and leave the panel up")
	}
	a.leaderGitPanel()
	if !a.gitPanel.open || !a.gitPanel.focused {
		t.Fatal("Esc-g on an unfocused panel should focus it, not close it")
	}
	a.leaderGitPanel()
	if a.gitPanel.open || a.gitPanel.focused {
		t.Fatal("Esc-g on the focused panel should close it")
	}

	a.leaderGitPanel()
	a.setGitPanelFiles(nil)
	if a.gitPanel.focused {
		t.Fatal("an empty list must not hold the keyboard")
	}
	a.leaderGitPanel()
	if a.gitPanel.open {
		t.Fatal("Esc-g should still close an empty panel")
	}
}

// TestGitPanelKeys_ClickTakesTheKeyboard pins the mouse's way in, on a row and on
// its checkbox, and that the header's resize handle is not one.
func TestGitPanelKeys_ClickTakesTheKeyboard(t *testing.T) {
	a := walkTestApp(t)
	px, py, pw, _ := a.gitPanelRect()
	click := func(x, y int) {
		a.handleMouse(tcell.NewEventMouse(x, y, tcell.Button1, 0))
		a.handleMouse(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	}
	click(px+pw/2, py)
	if a.gitPanel.focused {
		t.Error("a press on the header rule took the keyboard")
	}
	click(px+gitPanelCheckboxW+4, py+2)
	if !a.gitPanel.focused || a.gitPanel.selected != 1 {
		t.Fatalf("row click: focused %v, row %d", a.gitPanel.focused, a.gitPanel.selected)
	}
	a.gitPanel.focused = false
	click(px+2, py+3)
	if !a.gitPanel.focused {
		t.Error("ticking a file should give the list the keyboard")
	}
	pressKeys(a, tcell.KeyDown)
	if a.gitPanel.selected != 2 {
		t.Errorf("Down after a click went to %d, want 2", a.gitPanel.selected)
	}
}

// TestGitPanelKeys_YieldsToTheEditor pins every door that takes the user to a
// file, or to a place in the open one: what is typed next belongs there.
func TestGitPanelKeys_YieldsToTheEditor(t *testing.T) {
	for name, goThere := range map[string]func(a *App, f, g string){
		"open a file":           func(a *App, f, g string) { a.openFile(g) },
		"open one that is open": func(a *App, f, g string) { a.openFile(f) },
		"switch tabs":           func(a *App, f, g string) { a.openFile(g); a.focusGitPanel(); a.menuNextTab() },
		"go to line": func(a *App, f, g string) {
			a.menuGoToLine()
			a.handleEvent(tcell.NewEventKey(tcell.KeyRune, '2', tcell.ModNone))
			pressKeys(a, tcell.KeyEnter)
		},
		"the tree": func(a *App, f, g string) { a.focusTree() },
	} {
		t.Run(name, func(t *testing.T) {
			a, f, g := changedRepoApp(t)
			a.sidebarShown = name == "the tree" // a jump must be seen without the tree too
			a.leaderGitPanel()
			a.draw()
			if !a.gitPanel.focused {
				t.Fatal("setup: the panel lost the keyboard by itself")
			}
			goThere(a, f, g)
			a.draw()
			if a.gitPanel.focused {
				t.Error("the git panel still has the keyboard")
			}
		})
	}
}

// TestGitPanelKeys_SurveyHandsOver pins the two owners apart: starting a survey
// from the list ends the list's focus, so Esc still leaves the editor typing.
func TestGitPanelKeys_SurveyHandsOver(t *testing.T) {
	a := walkTestApp(t)
	a.focusGitPanel()
	a.startGitPanelWalk()
	if a.gitPanel.focused || !a.gitPanelHasKeys() {
		t.Fatalf("focused %v, has keys %v; want the survey to have them", a.gitPanel.focused, a.gitPanelHasKeys())
	}
	pressKeys(a, tcell.KeyEsc)
	if a.gitPanelHasKeys() {
		t.Error("Esc should give the editor the keyboard")
	}
}

// TestGitPanelKeys_EditingTheDiff pins the third user of the panel: ticking a box
// leaves a diff being edited alone, and Esc-g goes from the edit to the list.
func TestGitPanelKeys_EditingTheDiff(t *testing.T) {
	a, f, _ := changedRepoApp(t)
	a.leaderGitPanel()
	pumpAppEvents(t, a, func() bool { return samePath(a.gitPanel.diffPath, f) })
	a.gitEditStart(diffEditAt{}, 0)
	pumpAppEvents(t, a, func() bool { return a.diffEditOn(diffSurfGit) })
	if a.gitPanel.focused {
		t.Fatal("the edit has the keyboard now")
	}
	px, py, _, _ := a.gitPanelRect()
	a.handleEvent(tcell.NewEventMouse(px+2, py+1, tcell.Button1, 0))
	a.handleEvent(tcell.NewEventMouse(px+2, py+1, tcell.ButtonNone, 0))
	if !a.diffEditOn(diffSurfGit) || a.gitPanelCheckedCount() != 1 {
		t.Fatal("ticking a box should not end the edit")
	}
	a.handleEvent(tcell.NewEventKey(tcell.KeyRune, 'g', tcell.ModAlt)) // tmux's Esc-g
	if a.diffEditOn(diffSurfGit) || !a.gitPanel.focused || !a.gitPanel.open {
		t.Errorf("editing %v focused %v open %v; want the list to have the keyboard",
			a.diffEditOn(diffSurfGit), a.gitPanel.focused, a.gitPanel.open)
	}
}

// TestGitPanelKeys_RestoredLayoutLeavesTheEditor pins that a panel a remembered
// layout opens doesn't take the keyboard from someone starting to type.
func TestGitPanelKeys_RestoredLayoutLeavesTheEditor(t *testing.T) {
	a, _, _ := changedRepoApp(t)
	a.applyToolLayout(&session.Layout{Open: []string{string(toolGit)}})
	if !a.gitPanel.open || len(a.gitPanel.files) == 0 {
		t.Fatal("setup: the layout should open the panel on its changes")
	}
	if a.gitPanel.focused {
		t.Error("a restored panel took the keyboard")
	}
}

// TestGitPanelKeys_PasteIsDropped pins both spellings of a paste: with a file
// open its text stays out of the buffer, and with none its line break is not
// taken for Enter.
func TestGitPanelKeys_PasteIsDropped(t *testing.T) {
	paste := func(a *App) {
		a.handleEvent(tcell.NewEventPaste(true))
		a.handleEvent(tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone))
		pressKeys(a, tcell.KeyEnter)
		a.handleEvent(tcell.NewEventPaste(false))
	}
	a, _, _ := changedRepoApp(t)
	a.leaderGitPanel()
	before := a.activeTabPtr().Buffer.String()
	paste(a)
	a.clipBuf, a.clipKind = "clip", clipText
	a.handleEvent(tcell.NewEventKey(tcell.KeyRune, 'v', tcell.ModMeta))
	if got := a.activeTabPtr().Buffer.String(); got != before {
		t.Errorf("a paste reached the buffer behind the panel: %q", got)
	}
	if a.statusMsg != gitPanelPasteNote {
		t.Errorf("flash = %q, want the reason", a.statusMsg)
	}

	a.tabs, a.activeTab = nil, 0
	paste(a)
	if len(a.tabs) != 0 || !a.gitPanel.focused {
		t.Error("a pasted line break was taken for Enter")
	}

	// A prompt over the panel gets its own paste, line break and all.
	got := ""
	a.openPrompt("Name", "", "", func(_ *App, v string) { got = v })
	paste(a)
	if got != "x" {
		t.Errorf("the prompt over the panel got %q, want its paste", got)
	}
}

// TestDrawGitPanel_ShowsWhoHasTheKeyboard pins what focus looks like: the caret
// in the highlighted row's first cell, gone with the keyboard, and no cursor
// blinking in the editor meanwhile.
func TestDrawGitPanel_ShowsWhoHasTheKeyboard(t *testing.T) {
	a := walkTestApp(t)
	target := filepath.Join(a.rootDir, "x.txt")
	writeFileT(t, target, "seed")
	a.openFile(target)
	px, py, _, _ := a.gitPanelRect()

	cursorShown := func() bool {
		_, _, shown := a.screen.(tcell.SimulationScreen).GetCursor()
		return shown
	}
	a.focusGitPanel()
	a.draw()
	a.screen.Show()
	if got := screenRow(t, a, py+1, px, 1); got != string(gitPanelWalkAtGlyph) {
		t.Errorf("focused row starts with %q, want the caret", got)
	}
	if cursorShown() {
		t.Error("the editor's cursor is still shown")
	}
	a.gitPanel.focused = false
	a.draw()
	a.screen.Show()
	if got := screenRow(t, a, py+1, px, 1); got != " " {
		t.Errorf("unfocused row starts with %q, want blank", got)
	}
	if !cursorShown() {
		t.Error("the editor should have its cursor back")
	}
}
