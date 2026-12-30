// =============================================================================
// File: internal/app/focusmode.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// focusmode.go is one verb that leaves only the text (N-181): every tool
// window, a pinned Find-all list, the tab bar and the status bar go, and the
// same verb puts exactly that arrangement back.
//
//	┌──────┬───────────────┐          ┌──────────────────────┐
//	│ tree │ tabs          │          │ text                 │
//	│      ├───────────────┤  ≡ View  │                      │
//	│      │ text          │ ───────▶ │                      │
//	│      │               │ ◀─────── │                      │
//	├──────┴───────────────┤          │                      │
//	│ status               │          │        message, 3 s  │
//	└──────────────────────┘          └──────────────────────┘
//
// Design choices:
//
//   - The panels really close, through their own hide hooks, and are HELD
//     here by name. A flag that merely stopped them drawing would need every
//     rect, hit-test and focus check to know about it; a closed panel is a
//     state all of them already handle.
//   - The layout on disk stays the one being held (encodeToolLayout asks
//     toolHeld): a quit from focus mode must not cost the user their panels.
//     The mode itself is not saved. An editor that starts with no tabs, no
//     tree and no status bar looks broken to whoever forgot.
//   - A tool opened meanwhile (Esc ` for one command) opens as always. It is
//     gone again on the way out, since what comes back is the arrangement
//     that was there, not a mix of the two.
//   - Messages still have to be seen, "Saved" as much as "Save failed". They
//     are laid over the bottom row, at the right where a line of code seldom
//     reaches, and never on the row the caret is in. Laid over, not given a
//     row: nothing moves when one comes or goes.
//   - The way out has to work without the ≡ button, which goes with the tab
//     bar: Esc Esc, the palette, and a right-click row that exists only in
//     this mode. A bare Esc is not one of them, being how every leader starts.
//
// Inside cats the verb also asks for the whole window (catsfill.go).

package app

import (
	"maps"
	"slices"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
)

// focusState is what focus mode keeps until it ends.
type focusState struct {
	on bool
	// held are the tools that were on screen, in registry order.
	held []toolID
	// pin is the pinned Find-all list that was up, and pinTints the files a
	// project list had tinted.
	pin      *findAllModal
	pinTints []string
	// noteEnds is the end of the message a timer is already out for.
	noteEnds time.Time
}

// focusNoteExpireEvent ends a message's time on screen. Elsewhere an old
// message waits on the status bar for the next event; here it covers text.
type focusNoteExpireEvent struct{ when time.Time }

// When satisfies tcell.Event.
func (e *focusNoteExpireEvent) When() time.Time { return e.when }

var _ tcell.Event = (*focusNoteExpireEvent)(nil)

// -----------------------------------------------------------------------------
// The verb
// -----------------------------------------------------------------------------

// focusLeaveLabel is the way out's name in both menus.
const focusLeaveLabel = "Leave focus mode"

// focusHint greets whoever just lost every button on the screen.
const focusHint = `Focus mode. "` + focusLeaveLabel + `" is in the menu (Esc Esc, or right-click)`

// menuToggleFocusMode is the ≡ View row, the palette entry and the
// right-click row.
func (a *App) menuToggleFocusMode() {
	a.closeMenu()
	if a.focus.on {
		a.leaveFocusMode()
		return
	}
	a.enterFocusMode()
}

// focusModeLabel names the row by what picking it does.
func (a *App) focusModeLabel() string {
	if a.focus.on {
		return focusLeaveLabel
	}
	return "Focus mode"
}

// focusContextItems is the right-click way out, there only while there is
// something to leave: the one door for a mouse once the ≡ button is gone.
func (a *App) focusContextItems() []editorContextItem {
	if !a.focus.on {
		return nil
	}
	return []editorContextItem{
		editorCtxSplit(),
		{label: focusLeaveLabel, action: (*App).menuToggleFocusMode, enabled: alwaysTrue},
	}
}

// enterFocusMode puts everything but the text away and says how to get back.
func (a *App) enterFocusMode() {
	f := focusState{on: true, pin: a.findAllPin}
	for _, d := range toolDefs {
		if d.isOpen(a) {
			f.held = append(f.held, d.id)
			// The registry's hook rather than hideTool: that saves the
			// layout, and gives the tree back when the book's contents go.
			d.hide(a)
		}
	}
	if f.pin != nil {
		// Read before the drop, which hands the tints back.
		f.pinTints = slices.Collect(maps.Keys(a.projFindTints))
		a.dropFindAllPin()
	}
	a.focus = f
	a.catsFillWindow()
	a.flash(focusHint)
}

// leaveFocusMode puts the held arrangement back.
func (a *App) leaveFocusMode() {
	f := a.focus
	a.focus = focusState{}
	a.catsUnfillWindow()
	if a.statusMsg == focusHint {
		a.statusMsg = "" // how to leave, after leaving
	}
	for _, d := range toolDefs {
		if d.isOpen(a) && !slices.Contains(f.held, d.id) {
			d.hide(a)
		}
	}
	for _, id := range f.held {
		d, ok := toolDefFor(id)
		if !ok || d.isOpen(a) {
			continue
		}
		// The flag, not the show hook: that is the verb for opening a tool,
		// so it takes the keyboard, picks a row, asks what to compare. The
		// panel was never closed as far as the user is concerned. Claimed
		// first, in case a move put two held tools on one edge.
		a.claimDock(id)
		d.setOpen(a, true)
	}
	// What the panels show has moved on without them.
	if a.term.open {
		a.ensureTermSession()
	}
	if a.problems.open {
		a.refreshProblems()
	}
	if a.gitPanel.open || a.gitLog.open || a.conflictPanel.open {
		a.refreshGitStatus()
	}
	a.focusReturnPin(f)
	// A resize meanwhile was measured against a window without its bars.
	a.clampToolSizes()
	a.saveToolLayout()
}

// focusReturnPin puts the pinned Find-all list back with its tint. Not over
// a list pinned since, which is the newer work, nor for a file closed since.
func (a *App) focusReturnPin(f focusState) {
	m := f.pin
	if m == nil || a.findAllPin != nil {
		return
	}
	if !m.project {
		tab := m.tab(a)
		if tab == nil {
			return
		}
		m.borrowFind(tab)
	}
	a.findAllPin = m
	for _, path := range f.pinTints {
		if tab := a.tabByPath(path); tab != nil {
			a.tintForProjectFind(tab, m.query, m.opts)
		}
	}
}

// toolHeld reports whether a tool counts as shown in the arrangement the
// user will find again, on disk or on leaving focus mode.
func (a *App) toolHeld(d toolDef) bool {
	if a.focus.on {
		return slices.Contains(a.focus.held, d.id)
	}
	return d.isOpen(a)
}

// focusForget takes a tool out of the held arrangement, for a panel whose
// subject ended while it was away: the merge is done, the book is closed.
// The book's contents stood in for the tree, so the tree takes their place.
func (a *App) focusForget(id toolID) {
	i := slices.Index(a.focus.held, id)
	if i < 0 {
		return
	}
	if id == toolBook && a.book.tookTree {
		a.focus.held[i] = toolProject
	} else {
		a.focus.held = slices.Delete(a.focus.held, i, i+1)
	}
	a.saveToolLayout()
}

// -----------------------------------------------------------------------------
// The rows the bars take
// -----------------------------------------------------------------------------

// tabBarRows is the height of the tab bar: one row, none in focus mode.
func (a *App) tabBarRows() int {
	if a.focus.on {
		return 0
	}
	return 1
}

// bodyBottom is the row just below everything but the status bar: that bar's
// own row, or the end of the window in focus mode. Whatever stacks up from
// the bottom, or has to stay above the status bar, measures from here.
func (a *App) bodyBottom() int {
	if a.focus.on {
		return a.height
	}
	return a.height - 1
}

// -----------------------------------------------------------------------------
// Messages
// -----------------------------------------------------------------------------

// drawFocusNote lays the current message over the text, right-aligned and
// one column short of the edge, where the overflow marker is.
func (a *App) drawFocusNote() {
	msg := a.statusMessage()
	if msg == "" {
		return
	}
	a.armFocusNoteExpiry()
	msg = cells.Clip(" "+msg+" ", a.width-1)
	y := a.height - 1
	if a.focusRowTaken(y) {
		y = 0
	}
	style := tcell.StyleDefault.Background(a.theme.StatusBG).Foreground(a.theme.BG).Bold(true)
	drawAt(a.screen, a.width-1-runeLen(msg), y, msg, style)
}

// focusRowTaken reports whether row y is the one the user is working in: it
// holds the cursor, or the link picked in a preview, which hides the cursor.
func (a *App) focusRowTaken(y int) bool {
	// Read from the screen, since the caret may be the editor's, the
	// terminal's or a diff pane's. tcell.Screen can't be asked; frameScreen
	// and the simulation screen can.
	if scr, ok := a.screen.(interface{ GetCursor() (int, int, bool) }); ok {
		if x, cy, _ := scr.GetCursor(); x >= 0 && cy == y {
			return true
		}
	}
	link, ok := a.mdLinkPicked()
	if !ok {
		return false
	}
	_, ey, _, _ := a.editorRect()
	row := y - ey + a.activeTabPtr().MDScroll
	return row >= link.Row && row < link.Row+len(link.Runs)
}

// armFocusNoteExpiry sees that a frame is drawn when the message's time is
// up. Once per message, however many frames it is in. A lost tick costs
// nothing: the next event draws a frame as well. No check that there is time
// left: it can run out between reading the message and getting here, and then
// the tick is due at once.
func (a *App) armFocusNoteExpiry() {
	if a.screen == nil || a.focus.noteEnds.Equal(a.statusUntil) {
		return
	}
	a.focus.noteEnds = a.statusUntil
	scr := a.screen
	time.AfterFunc(time.Until(a.statusUntil)+10*time.Millisecond, func() {
		_ = scr.PostEvent(&focusNoteExpireEvent{when: time.Now()})
	})
}
