// =============================================================================
// File: internal/app/gitpanelkeys.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// gitpanelkeys.go gives the git panel the keyboard: arrows walk the list of
// changed files, and the diff beside it follows.
//
// The panel was mouse-only outside the review survey (gitpanelwalk.go), so
// opening it with Esc-g left the arrows moving a caret in the file behind it.
// It now holds focus on the terms the file tree, the terminal and the chat do:
//
//	taken    opening the panel, asking for one file's changes, a click in the
//	         body, or Esc-g on a panel that is open without the keyboard
//	given up Enter (it goes to the file), a click anywhere else, any other door
//	         that takes the user to a file or a place in one (treenav.go's
//	         rule), closing the panel, and the last change leaving the list
//
// Design choices:
//
//   - THE SURVEY IS A SEPARATE OWNER. `walk` claims a pager's keys (n / p /
//     space) and marks what it leaves as read; `focused` only moves a
//     highlight. Starting a survey takes the keyboard from the list, and ending
//     one gives it to the editor, as it always has: Esc there must never leave
//     the user typing into a panel.
//   - ESC DOES NOT GIVE IT UP. Esc stays the leader (Esc-s saves from here, and
//     Esc-g can only tell "close" from "focus" while the flag stands), which is
//     how the tree and the terminal have it.
//   - AN EMPTY LIST NEVER HOLDS IT. There is nothing to move among, and a panel
//     reading "(clean)" that swallows typing would look like a hang.
//   - A RESTORED LAYOUT DOESN'T TAKE IT. The user opened a project, not the
//     panel.
//   - EVERY OTHER KEY IS SWALLOWED, pastes too: text aimed at a panel must not
//     land in the buffer behind it.

package app

import (
	"os"

	"github.com/gdamore/tcell/v2"
)

// focusGitPanel gives the changed-file list the keyboard, taking it from
// whatever else has it. Nothing happens without a list to move in.
func (a *App) focusGitPanel() {
	if !a.gitPanel.open || len(a.gitPanel.files) == 0 {
		return
	}
	a.treeFocus = false
	a.term.focused = false
	a.chat.focused = false
	a.gitLog.filter.focused = false
	if a.findAllPin != nil {
		a.findAllPin.focus = findAllFocusList
	}
	a.gitPanel.focused = true
	// The ≡ diff steppers act on the diff the user is working with.
	a.noteDiffSurface(diffSurfGit)
}

// gitPanelHasKeys reports whether a plain keystroke goes to the panel, the list
// or the survey. It repeats handleKey's order: the flag of a surface further
// down that order may still stand while one above it is typed into. A modal, the
// menu and the find bar are not asked about, since they borrow the keyboard and
// bring it back.
func (a *App) gitPanelHasKeys() bool {
	if !a.gitPanel.open || !(a.gitPanel.focused || a.gitPanel.walk) {
		return false
	}
	switch {
	case a.findAllPin != nil && a.findAllPin.focus != findAllFocusList,
		a.gitLog.open && a.gitLog.filter.focused,
		a.chat.open && a.chat.focused,
		a.term.open && a.term.focused,
		a.sidebarShown && a.treeFocus:
		return false
	}
	return true
}

// leaderGitPanel is Esc-g and ⌘G: a panel that is open without the keyboard
// takes it, and otherwise it opens or closes. The terminal's leader does the
// same (leaderTerminal). An empty list can't take it, so there the second press
// goes on closing the panel.
func (a *App) leaderGitPanel() {
	if a.gitPanel.open && len(a.gitPanel.files) > 0 && !a.gitPanelHasKeys() {
		a.closeMenu()
		a.focusGitPanel()
		return
	}
	a.menuToggleGitPanel()
}

// handleGitPanelKey is the focused list's key router. handleKey calls it after
// the Esc, leader and menu blocks, so those work from in here.
//
//	↑ ↓         previous / next changed file, stopping at the ends
//	Home End    first / last file
//	PgUp PgDn   page the diff, as in the survey
//	Enter       open the file at the change on screen
func (a *App) handleGitPanelKey(ev *tcell.EventKey) {
	switch ev.Key() {
	case tcell.KeyUp:
		a.gitPanelMoveTo(a.gitPanel.selected - 1)
	case tcell.KeyDown:
		a.gitPanelMoveTo(a.gitPanel.selected + 1)
	case tcell.KeyHome:
		a.gitPanelMoveTo(0)
	case tcell.KeyEnd:
		a.gitPanelMoveTo(len(a.gitPanel.files) - 1)
	case tcell.KeyPgUp:
		a.gitPanelWalkPage(-1)
	case tcell.KeyPgDn:
		a.gitPanelWalkPage(1)
	case tcell.KeyEnter:
		a.gitPanelOpenSelected()
	}
}

// gitPanelMoveTo highlights row idx, clamped to the list. Staying on the same
// row does nothing: selecting it again would scroll the diff back to its top and
// ask git for it once more, on every repeat of a key held at the end.
func (a *App) gitPanelMoveTo(idx int) {
	idx = clampInt(idx, 0, len(a.gitPanel.files)-1)
	if idx != a.gitPanel.selected {
		a.gitPanelSelect(idx)
	}
}

// gitPanelOpenSelected opens the highlighted file at the change the diff pane is
// showing, the keyboard's twin of a double-click on the diff. openFile hands the
// keyboard to the editor.
//
// The file is checked first, because opening a path that isn't there starts a
// NEW file under that name, and a deleted file is an ordinary row of this list.
func (a *App) gitPanelOpenSelected() {
	f, ok := a.gitPanelSelectedFile()
	if !ok {
		return
	}
	if st, err := os.Stat(f.Path); err != nil || !st.Mode().IsRegular() {
		a.flash(a.relativePathFor(f.Path) + " isn't a file in the working tree — nothing to open")
		return
	}
	if line := a.gitPanelShownChange(f); line >= 0 {
		if _, ok := diffTargetLine(a.gitPanel.diffLines, line); ok {
			a.gitPanelJumpToDiffRow(line)
			return
		}
	}
	a.openFile(f.Path)
}

// gitPanelShownChange is the unified diff line of the change being looked at:
// the one ▲ / ▼ stepped to while it is on screen, else the first from the top of
// the pane down, else the last one above. -1 when there is none, or when the
// pane still shows another file's diff (git's answer for f is on its way).
func (a *App) gitPanelShownChange(f gitPanelFile) int {
	if a.gitPanel.diffPath != f.Path {
		return -1
	}
	a.gitPanelDiffRows() // the change list belongs to the current layout
	p := &a.gitPanel.pane
	_, _, _, ph := a.gitPanelRect()
	top := a.gitPanel.diffScroll
	if p.cur >= 0 && p.cur < len(p.starts) {
		if r := p.starts[p.cur]; r >= top && r < top+ph-1 {
			return p.lineAt(r)
		}
	}
	last := -1
	for _, r := range p.starts {
		last = r
		if r >= top {
			break
		}
	}
	return p.lineAt(last)
}

// gitPanelPasteTarget reports whether a paste is aimed at the panel, which has
// no use for text: it is dropped with gitPanelPasteNote. Left to arrive as
// keystrokes, its first line break would be Enter, and the rest would be typed
// into the file that opened.
func (a *App) gitPanelPasteTarget() bool {
	return a.modal == nil && !a.findOpen && !a.menuOpen && !a.comparePasteTarget() && a.gitPanelHasKeys()
}

// gitPanelPasteNote says where the paste went, and how to get it in.
const gitPanelPasteNote = "The git panel has the keyboard — click in the editor to paste there"
