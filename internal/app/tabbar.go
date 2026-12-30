// =============================================================================
// File: internal/app/tabbar.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// tabbar.go owns the strip of open files across the top of the editor:
// its geometry, its painting, its click handling, and — new here — its
// scrolling and the keyboard paths to it.
//
// What this replaced: layoutTabs walked the tabs left to right without
// bound and drawTabBar clipped whatever ran past the band edge. Open a
// dozen files and the tabs simply ran off the screen — including,
// routinely, the ACTIVE one, which then had no affordance at all. There
// was also no key binding to switch tabs, of any kind, which in an editor
// whose own notes say macOS Terminal can swallow right-click meant the tab
// strip could become entirely unreachable.
//
// The model now:
//
//	≡ │ main.go × │ app.go × │ tab.go ×          … │ +4 │
//	  └── tabScroll ──┴── drawn while they fit ──┘  └ hidden count,
//	                                                  click to pick
//
// The three rules behind it:
//
//   - tabScroll is the index of the leftmost DRAWN tab. It is derived,
//     never a user setting: ensureActiveTabVisible pushes it just far
//     enough that the active tab fits, and pulls it back when closing
//     tabs leaves dead space on the right.
//   - The overflow button reports how many tabs aren't drawn (both sides
//     summed) and opens the switcher when clicked, which is what makes
//     the hidden ones reachable by mouse. Its geometry is one rect shared
//     by draw and hit-test, per the btnRect rule.
//   - Switching goes through switchToTab so the navigation history is
//     recorded in exactly one place — the click path used to do that
//     inline, and every new surface would have had to remember to.
package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/icons"
)

// tabOverflowGap is the blank column kept between the last drawn tab and
// the overflow button, so a full strip doesn't read as one run-on word.
const tabOverflowGap = 1

// tabStripRect returns where tabs may be drawn: the tab bar minus the ✕
// and ≡ buttons on the left (tabBarLeadW), and minus the overflow button on the right when one
// is showing. Everything else in this file measures against it.
func (a *App) tabStripRect() (x, y, w int) {
	tx, ty, tw, _ := a.tabBarRect()
	x = tx + tabBarLeadW
	w = tw - tabBarLeadW - a.tabOverflowReserve()
	return x, ty, max(w, 0)
}

// tabOverflowReserve is how many columns the overflow button takes, or 0
// when every tab fits. Reserved against the WIDEST label the button could
// end up showing (every tab hidden) rather than the count it will
// actually show, because the count depends on the scroll and the scroll
// depends on the space left over — one cell of slack beats a fixed point.
func (a *App) tabOverflowReserve() int {
	if len(a.tabs) == 0 {
		return 0
	}
	tx, _, tw, _ := a.tabBarRect()
	_ = tx
	if a.widthOfTabs(0, len(a.tabs)-1) <= tw-tabBarLeadW {
		return 0
	}
	return tabOverflowGap + len(fmt.Sprintf(" +%d ", len(a.tabs)))
}

// tabWidth is tab i's slot width with the strip unscrolled — see
// tabSlotWidth, which is what layout measures with.
func (a *App) tabWidth(i int) int { return a.tabSlotWidth(i, 0) }

// tabSlotWidth is the width tab i takes when the strip's first drawn tab
// is first: its group chip, if it carries one (tabgroups.go), plus its
// body, which is 0 when a collapsed group folds it away. The chip is
// counted HERE, inside the tab's slot, so tabScroll stays an index of
// tabs and the scroll arithmetic never has to know chips exist.
func (a *App) tabSlotWidth(i, first int) int {
	w := 0
	if text, _, ok := a.tabChip(i, first); ok {
		w += runeLen(text)
	}
	if !a.tabHiddenByGroup(i) {
		w += a.tabBodyWidth(i)
	}
	return w
}

// tabBodyWidth is the rendered width of one tab:
//
//	" <dirty><icon? ><label> × " — a single space pad, two-cell dirty slot
//	(dot+space, or two spaces), an optional Nerd Font glyph + 1-space
//	separator (only when icons are enabled), the tab's LABEL, a separator
//	space, the close ×, and a trailing space.
//
// The label is a.tabLabel, not the bare basename: two open files with the
// same name are drawn with as much of their directory as it takes to tell
// them apart (tablabel.go), and a width measured against the basename
// would leave the difference clipped off the end — the one part of the
// label that carries the information.
func (a *App) tabBodyWidth(i int) int {
	if i < 0 || i >= len(a.tabs) {
		return 0
	}
	iconW := 0
	if a.iconsOn() {
		iconW = 2 // glyph + space
	}
	nameLen := runeLen(a.tabLabel(i))
	return 1 + 2 + iconW + nameLen + 1 + 1 + 1
}

// ensureActiveTabVisible adjusts tabScroll so the active tab is drawn in
// full. Two directions, and both matter: scroll forward until the active
// tab's right edge fits, then back off while the tabs from one earlier
// would still all fit — otherwise closing tabs would leave the strip
// scrolled with empty space trailing it.
func (a *App) ensureActiveTabVisible() {
	if len(a.tabs) == 0 {
		a.tabScroll = 0
		return
	}
	a.tabScroll = clampInt(a.tabScroll, 0, len(a.tabs)-1)
	_, _, avail := a.tabStripRect()

	if a.activeTab < a.tabScroll {
		a.tabScroll = max(a.activeTab, 0)
	}
	for a.tabScroll < a.activeTab && a.widthOfTabs(a.tabScroll, a.activeTab) > avail {
		a.tabScroll++
	}
	for a.tabScroll > 0 && a.widthOfTabs(a.tabScroll-1, len(a.tabs)-1) <= avail {
		a.tabScroll--
	}
}

// widthOfTabs sums the rendered widths of tabs [first, last], measured
// as if first were the leftmost drawn tab (it carries its group's chip).
func (a *App) widthOfTabs(first, last int) int {
	total := 0
	for i := max(first, 0); i <= last && i < len(a.tabs); i++ {
		total += a.tabSlotWidth(i, first)
	}
	return total
}

// layoutTabs computes the tabRect geometry for the tabs that fit, starting
// at tabScroll. A tab that would overrun the strip is simply not laid out
// — which is what makes hit-testing honest, since lastTabRects then holds
// exactly what the user can see and click.
func (a *App) layoutTabs() []tabRect {
	// Groups first: arranging reorders a.tabs, and every measurement
	// below indexes into it (tabgroups.go).
	a.arrangeTabGroups()
	a.ensureActiveTabVisible()
	sx, _, sw := a.tabStripRect()
	out := make([]tabRect, 0, len(a.tabs))
	iconW := 0
	if a.iconsOn() {
		iconW = 2
	}
	cursor := sx
	for i := a.tabScroll; i < len(a.tabs); i++ {
		w := a.tabSlotWidth(i, a.tabScroll)
		if cursor+w > sx+sw {
			// The active tab must always make it in: on a strip too
			// narrow for even one tab, draw it clipped rather than
			// leaving the bar blank.
			if i != a.activeTab || cursor > sx {
				break
			}
		}
		r := tabRect{Index: i, ChipX: cursor}
		if text, g, ok := a.tabChip(i, a.tabScroll); ok {
			r.ChipW = runeLen(text)
			r.Group = g
		} else if len(a.tabGroups) > 0 {
			r.Group = a.tabGroupOf(a.tabs[i])
		}
		body := cursor + r.ChipW
		nameLen := runeLen(a.tabLabel(i))
		r.X = body
		if !a.tabHiddenByGroup(i) {
			r.Width = w - r.ChipW
		}
		r.MarkerX = body + 1 // one pad column, then the status slot.
		r.CloseX = body + 1 + 2 + iconW + nameLen + 1
		out = append(out, r)
		cursor += w
	}
	return out
}

// tabOverflowRect returns the overflow button's geometry and the number
// of tabs it stands for, or ok=false when everything is on screen. The
// single source draw and hit-testing share, per the btnRect rule.
func (a *App) tabOverflowRect() (x, y, w, hidden int, ok bool) {
	reserve := a.tabOverflowReserve()
	if reserve == 0 || a.tabBarRows() == 0 {
		return 0, 0, 0, 0, false
	}
	drawn := len(a.lastTabRects)
	hidden = len(a.tabs) - drawn
	if hidden <= 0 {
		return 0, 0, 0, 0, false
	}
	label := a.tabOverflowLabel(hidden)
	tx, ty, tw, _ := a.tabBarRect()
	w = runeLen(label)
	return tx + tw - w, ty, w, hidden, true
}

// tabOverflowLabel is the button's text — the count of tabs not currently
// drawn, on either side of the visible run.
func (a *App) tabOverflowLabel(hidden int) string {
	return fmt.Sprintf(" +%d ", hidden)
}

// drawTabBar paints the tab bar across the top of the editor area: the
// menu button (≡), the tabs that fit, and the overflow button.
func (a *App) drawTabBar() {
	tx, ty, tw, th := a.tabBarRect()
	if th == 0 {
		// Focus mode. The layout still runs, since it keeps a group's tabs
		// together, the order Esc , and Esc . walk; nothing of it is drawn,
		// and nothing may be clicked.
		a.layoutTabs()
		a.lastTabRects = nil
		return
	}
	// TabBarBG, not SidebarBG: the strip carries a faint red cast of its
	// own (theme/palette.go "tabbar-bg") so it doesn't read as the top
	// row of the tree beside it. Every cell painted on this row — ✕, ≡,
	// inactive tabs, +N — must use the same ground or the strip breaks
	// into patches.
	barStyle := tcell.StyleDefault.Background(a.theme.TabBarBG).Foreground(a.theme.Muted)
	for cx := tx; cx < tx+tw; cx++ {
		a.screen.SetContent(cx, ty, ' ', nil, barStyle)
	}

	a.drawQuitButton()
	a.drawMenuButton()

	rects := a.layoutTabs()
	a.lastTabRects = rects
	for _, r := range rects {
		if r.ChipW > 0 {
			a.drawTabGroupChip(r)
		}
		if r.Width == 0 {
			continue // folded into a collapsed group
		}
		active := r.Index == a.activeTab
		bg := a.theme.TabBarBG
		fg := a.theme.Muted
		// Both files on the screen stand on the page's ground; the one
		// being worked in is the bold one (panes.go).
		if active || a.tabOnScreen(r.Index) {
			bg = a.theme.BG
			fg = a.theme.Text
		}
		st := tcell.StyleDefault.Background(bg).Foreground(fg)
		if active {
			st = st.Bold(true)
		}
		// A group member is underlined end to end — the strip has one
		// row, so the line under the tabs is the only place membership
		// can be drawn without costing a column. The chip in front says
		// WHICH group; the underline says how far it runs. It takes the
		// group's colour only where undercolor.go vouches for the
		// terminal: a coloured underline is the colon-form SGR 58, which a
		// terminal that splits colons like semicolons would read as
		// blink plus a stray colour code. Everywhere else it is plain.
		if r.Group != nil {
			if a.underlineColor {
				st = st.Underline(tcell.UnderlineStyleSolid, a.tabGroupColor(r.Group))
			} else {
				st = st.Underline(true)
			}
		}
		// Background.
		for cx := r.X; cx < r.X+r.Width; cx++ {
			if cx >= tx+tw {
				break
			}
			a.screen.SetContent(cx, ty, ' ', nil, st)
		}
		tab := a.tabs[r.Index]
		col := r.MarkerX
		// The leading slot carries the tab's worst news: ⊘ deleted on
		// disk, ⚠ disagreeing with disk, ● merely unsaved. See
		// reconcile.go for the precedence and for why one slot serves
		// all three (the strip has no column to spare, and a conflicted
		// tab is always dirty too — saying so twice adds nothing).
		if marker, mfg, ok := a.tabMarker(tab); ok {
			a.screen.SetContent(col, ty, marker, nil, st.Foreground(mfg))
		}
		col += 2 // skip marker slot.
		// Per-language Nerd Font glyph between the dirty dot and the
		// filename — only when icons are enabled. Coloured the same
		// way the file tree glyphs are (icons.ColorFor) so the eye
		// connects "this tab" to "that row in the tree" instantly.
		if a.iconsOn() {
			name := tab.DisplayName()
			glyph := icons.For(name, false, false)
			gfg := icons.ColorFor(name, false, fg)
			// Derived from st (not built fresh) so a group member's
			// underline runs under the glyph too instead of breaking
			// there; st already carries the background and the bold.
			gst := st.Foreground(gfg)
			for _, gr := range glyph {
				if col >= tx+tw {
					break
				}
				a.screen.SetContent(col, ty, gr, nil, gst)
				col++
			}
			col++ // separator space after glyph
		}
		// The LABEL, which is the basename until another open tab claims
		// it — see tablabel.go. The icon above still keys off the real
		// file name: a glyph is chosen by extension, not by how much
		// path the strip had to show.
		//
		// An UNMERGED file's label takes the error colour, the same rule
		// the tree applies to its row (filetree.drawNodeRow): the file
		// blocks every commit until it is settled. The colour goes on the
		// label rather than the marker slot because that slot already
		// carries the tab's disk state (⊘ / ⚠ / ●), and a merge conflict
		// is orthogonal to it — an unmerged file is usually saved.
		labelSt := st
		if a.tabGitConflicted(tab) {
			labelSt = st.Foreground(a.theme.Error)
		}
		col += cells.Draw(a.screen, col, ty, tx+tw-col, a.tabLabel(r.Index), labelSt)
		col++ // separator space before ×
		if col < tx+tw {
			// Loudness follows REACHABILITY: the × on the front tab is
			// the one the user is about to click, so it takes the tab's
			// own text color (bold, via st) and reads as a button. The
			// inactive ones stay Muted — a strip of eight equally bright
			// ×s reads as a row of buttons rather than as tabs. This was
			// inverted: the active tab drew its × in Subtle, which is
			// the LINE color (see palette.go's derivation table), i.e.
			// the separator tone, so the one close button that mattered
			// was the faintest thing on the strip.
			closeStyle := st.Foreground(a.theme.Muted)
			if active {
				closeStyle = st.Foreground(a.theme.Text)
			}
			a.screen.SetContent(col, ty, '×', nil, closeStyle)
		}
	}

	a.drawTabOverflow()
}

// tabGitConflicted reports whether a tab's file is in git's unmerged set
// (the snapshot refreshGitStatus keeps in a.gitConflicted, keyed by the
// same absolute paths tabs carry). Untitled tabs never are.
func (a *App) tabGitConflicted(tab *editor.Tab) bool {
	return tab != nil && tab.Path != "" && a.gitConflicted[tab.Path]
}

// drawTabGroupChip paints a group's chip: its name on the group colour,
// bold, in whichever of background/text reads better there. Clipped to
// the bar like the tabs are.
func (a *App) drawTabGroupChip(r tabRect) {
	tx, ty, tw, _ := a.tabBarRect()
	bg := a.tabGroupColor(r.Group)
	st := tcell.StyleDefault.Background(bg).Foreground(a.tabGroupChipFG(bg)).Bold(true)
	cells.Draw(a.screen, r.ChipX, ty, tx+tw-r.ChipX, a.tabChipText(r.Group), st)
}

// drawTabOverflow paints the "+N" button at the right edge of the tab bar
// when some tabs aren't drawn. Accent-colored: it is the only thing on
// screen saying files are open that you can't see, and it must not read
// as chrome.
func (a *App) drawTabOverflow() {
	x, y, _, hidden, ok := a.tabOverflowRect()
	if !ok {
		return
	}
	st := tcell.StyleDefault.Background(a.theme.TabBarBG).
		Foreground(a.theme.Accent).Bold(true)
	drawAt(a.screen, x, y, a.tabOverflowLabel(hidden), st)
}

// tabBarClick dispatches clicks in the tab bar: the ✕ in the leftmost
// cells asks to quit (quitbutton.go), the ≡ beside it opens the action menu, the overflow button opens the switcher, and
// remaining cells switch, close, or (on the ⚠ slot) re-ask a tab's deferred
// disk-conflict question, based on where the click landed within their
// rendered geometry.
func (a *App) tabBarClick(x, _ int) {
	if qx, _, qw, _ := a.quitButtonRect(); x >= qx && x < qx+qw {
		a.requestQuitFromButton()
		return
	}
	mx, _, mw, _ := a.menuButtonRect()
	if x >= mx && x < mx+mw {
		a.openMenu()
		return
	}
	// Tested before the tabs: the button sits past the last drawn tab, so
	// the two can't overlap, but checking it first keeps that independent
	// of how the strip happened to be laid out.
	if ox, _, ow, _, ok := a.tabOverflowRect(); ok && x >= ox && x < ox+ow {
		a.menuSwitchTab()
		return
	}
	for _, r := range a.lastTabRects {
		// A chip folds or unfolds its group; its right-click menu holds
		// the rest (tabcontext.go → openTabGroupMenu).
		if r.ChipW > 0 && x >= r.ChipX && x < r.ChipX+r.ChipW {
			a.toggleTabGroupCollapsed(r.Group)
			return
		}
		if x >= r.X && x < r.X+r.Width {
			if x == r.CloseX {
				a.requestCloseTab(r.Index)
				return
			}
			// The status slot is a click target only when there is a
			// question behind it. ⚠ has one — the prompt the user
			// deferred, whose only other route back was an explicit save
			// — so clicking it re-asks. ⊘ and ● do not: a deleted file is
			// answered by saving and an unsaved buffer by the save verb
			// itself, and a marker that quietly WROTE on click would be
			// the tab strip's one destructive cell. Those fall through to
			// the switch below, which is what a click on a tab means.
			if x == r.MarkerX && a.raiseConflictForTab(r.Index) {
				return
			}
			a.switchToTab(r.Index)
			return
		}
	}
}

// switchToTab makes idx active and records the departure into the
// navigation history. Every tab-switching surface goes through here: the
// click path used to record inline, which meant each new surface had to
// remember to, and the keyboard ones would have quietly not.
//
// A switch to the tab already showing is not navigation and records
// nothing — otherwise Go back would spend its first press on a no-op.
func (a *App) switchToTab(idx int) {
	if idx < 0 || idx >= len(a.tabs) || idx == a.activeTab {
		return
	}
	if from, ok := a.currentNavLoc(); ok && from.path != a.tabs[idx].Path {
		a.recordNav(from)
	}
	// Being the one funnel is what lets the departing tab be flushed from
	// exactly here: leaving a file is the in-editor twin of leaving the
	// window, and a tab you can no longer see should not still own a
	// countdown. Every switching surface — clicks, Esc-, / Esc-., the
	// switcher, the overflow button — gets it for free. See autosave.go.
	a.autoSaveDepartingTab(a.activeTab)
	a.activeTab = idx
	a.settleSplit()     // shown in the pane being worked in (panes.go)
	a.treeFocus = false // the user went to a file (treenav.go's focus rules)
	// Being the one funnel is also why the recent-files ring is touched
	// here rather than in each surface: a tab switched to by ANY means is
	// a file visited, and the ring's head has to stay the file on screen
	// for the picker's first row to be the one before it (recentfiles.go).
	a.touchRecentFile(a.tabs[idx].Path)
}

// menuNextTab / menuPrevTab step through the open files, wrapping at the
// ends. Wrapping is deliberate: with the strip scrolled, "next" is a
// gesture you repeat without looking, and stopping dead at the last tab
// reads as a stuck key.
func (a *App) menuNextTab() {
	a.closeMenu()
	if len(a.tabs) < 2 {
		return
	}
	a.switchToTab((a.activeTab + 1) % len(a.tabs))
}

// menuPrevTab is the backwards twin of menuNextTab.
func (a *App) menuPrevTab() {
	a.closeMenu()
	if len(a.tabs) < 2 {
		return
	}
	a.switchToTab((a.activeTab - 1 + len(a.tabs)) % len(a.tabs))
}

// menuSwitchTab opens the open-file list as a fuzzy picker — the house
// rule that every choose-one-from-a-list UI reuses the palette, and the
// surface that scales when the strip can no longer show everything.
//
// Unlike the theme picker, the current tab is left OUT: picking it is the
// one choice guaranteed to do nothing, and the title already names it.
func (a *App) menuSwitchTab() {
	a.closeMenu()
	if len(a.tabs) < 2 {
		a.flash("No other tabs")
		return
	}
	items := make([]paletteItem, 0, len(a.tabs))
	for i, t := range a.tabs {
		if i == a.activeTab {
			continue
		}
		idx := i
		items = append(items, paletteItem{
			label: a.tabPickerLabel(t.DisplayName(), t.Path, t.Dirty),
			run:   func(app *App) { app.switchToTab(idx) },
		})
	}
	title := "Switch tab"
	if cur := a.activeTabPtr(); cur != nil {
		title += " (current: " + cur.DisplayName() + ")"
	}
	a.openPicker(title, items)
}

// tabPickerLabel renders one row of the switcher: the dirty marker, the
// file name, and its directory relative to the project root. The
// directory is what disambiguates the four main.go files a Go project
// tends to have open at once, so it is not decoration.
func (a *App) tabPickerLabel(name, path string, dirty bool) string {
	var b strings.Builder
	if dirty {
		b.WriteString("● ")
	}
	b.WriteString(name)
	if dir := a.tabPickerDir(path); dir != "" {
		b.WriteString("  ")
		b.WriteString(dir)
	}
	return b.String()
}

// tabPickerDir is the tab's directory relative to the project root, or ""
// for an untitled tab, a file at the root, or anything outside it (where
// a "../../.." chain would be noise rather than context).
func (a *App) tabPickerDir(path string) string {
	if path == "" {
		return ""
	}
	rel, err := filepath.Rel(a.rootDir, filepath.Dir(path))
	if err != nil || rel == "." || relEscapes(rel) {
		return ""
	}
	return rel
}

// hasMultipleTabs gates the switching menu rows — every one of them is a
// no-op with fewer than two files open.
func (a *App) hasMultipleTabs() bool { return len(a.tabs) > 1 }

// clampInt confines v to [lo, hi].
func clampInt(v, lo, hi int) int {
	return min(max(v, lo), hi)
}
