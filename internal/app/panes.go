// =============================================================================
// File: internal/app/panes.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// panes.go puts two editors side by side on ONE tab list (N-182): two files, or
// two places in one.
//
//	┌ tab bar: one, over both ───────────────────────┐
//	│ left pane            ┃ right pane              │   editorArea
//	│ (worked in: cursor)  ┃ (beside it: split.view) │
//	└──────────────────────┸─────────────────────────┘
//
// # One pane is THE editor
//
// Some 250 places ask activeTabPtr for "the file the user is working in" and 60
// ask editorRect where it is. Both answer for the pane that has the keyboard, and
// nearly all of those places never learn that there is another. The pane beside it
// needs three things of its own, and gets them by being the active one for the
// length of a call (withOtherPane): to be drawn, to be scrolled by the wheel, and
// to be handed the keyboard by a press.
//
// # What the pointer is over
//
// The pointer may rest on the pane beside, and nobody has clicked. So whatever
// belongs to a CELL asks for the pane drawn there, never for the one being worked
// in:
//
//	what is under the pointer      viewAt: the tooltips, the change popup, a
//	                               click on code past an open Find-all list
//	what stands in every pane      eachPane: overflow markers, the labels of a
//	                               page's links and of a book's footer
//	what a file on screen shows    tabsOnScreen: blame, inlay hints, ced's own
//	                               syntax check, the spelling word list
//
// None of these moves the keyboard. A press does, before it is routed
// (focusPaneAt), so what a press lands on is always in the pane being worked in:
// a conflict's buttons and a link take one click in either pane. The markers are
// the exception. They only scroll, like the wheel, and leave the keyboard alone.
//
// # What a pane shows
//
//	a.tabs[i]     one *Tab per open file, for as long as it is open
//	a.activeTab   what the pane being worked in shows
//	split.view    what the other one shows: another file's Tab, out of a.tabs, or
//	              a second view of the active file, which is in no list
//
// The *Tab in a.tabs is the file's identity all over the app: tab groups, a disk
// conflict, the origin of a list, a book's page all hold on to the pointer. So it
// never changes. Going from one view of a file to the other exchanges what the two
// Tabs hold (editor.SwapViews), and the file's own Tab is again the view being
// worked in.
//
// settleSplit restores that picture after a tab was opened, switched or closed:
//
//	both panes want one *Tab      the one beside gets a second view, at the
//	                              same place, so nothing moves on the screen
//	                              (a page: see below)
//	a second view whose file the  it moves into the file's own Tab, and the
//	other pane has left           view that nobody shows any more is closed
//
// A second view of a markdown page opens on its source, not on the page again. The page
// stays in the pane it is in, scrolled and unfolded as the reader has it, and the
// pane being worked in is the one that gets the source.
//
// # Which pane a tab goes to
//
// The one being worked in; that is all a single strip can mean. Closing a file
// closes it in both. The pane being worked in goes on with the next tab, and the
// split ends when there is none but the one beside, or when the file beside is
// the one that was closed. That is closeTab's doing, so it is the same for every
// door that ends there: the ×, delete, the Trash, a group, "Move to split".
//
// Two doors are about a file that is to STAY, and it may be the one beside: "Close
// other tabs", and the question a save has to ask first. Both take the user to the
// pane it is in. Showing it in the pane being worked in, as a click on its tab
// does, would have it on the screen twice and put away what was there (goToTab).
//
// The left pane's width is kept as a share of the area, so the window, the tree or
// a docked panel can change size without one pane paying for it alone. When there
// is no room for two (paneMinCols each), only the one being worked in is shown,
// and the other is back when there is.
//
// # The session
//
// The split is part of what a folder reopens with: which file, or which second
// place in the active one, is in the pane beside, where its caret and scroll are,
// which side is worked in, and the left pane's share. State.json has it with the
// tabs, written when it is opened, closed or divided differently (folder.go).
//
// A markdown page comes back as a page here, though a file alone comes back as
// text. A preview is a glance as a rule, but a page beside its source is something
// the user set up.
//
// One pane comes back when the file of either one is gone.
//
// # The verbs
//
//	≡ View                 tab, right-click        text or page, right-click
//	Split editor right     Split editor right      Split editor right
//	Focus other view       Show in other view      Focus other view
//	Close split            Close split             Close split
//
// The ≡ rows are always live and say why when there is nothing to do. A
// right-click menu has the first row with one pane and the other two with two:
// it is long enough without rows that can only refuse. On a tab the verbs are
// about the file CLICKED, which is how a file is put beside the one being read
// without leaving that one first.
//
// No leader: the flat table is out of letters. A click goes to a pane anyway.

package app

import (
	"fmt"
	"math"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/session"
)

const (
	// paneMinCols is the least a pane is given: the gutter and some twenty
	// characters. 80 columns with the tree open just hold two.
	paneMinCols = 24
	// paneSeamW is the rule between them.
	paneSeamW = 1
	// paneSeamDragMode is App.dragMode while that rule is dragged.
	paneSeamDragMode = "panesplit"
)

// editorSplit is the second pane; the zero value is a window with one.
type editorSplit struct {
	view  *editor.Tab // what the pane NOT being worked in shows; nil = one pane
	right bool        // the pane being worked in is the right one
	share float64     // the left pane's part of the text columns; 0 = half
}

// -----------------------------------------------------------------------------
// Geometry
// -----------------------------------------------------------------------------

// editorArea is all the room there is for editing, whether one pane fills it or
// two share it: the column band between the docked side blocks, between the tab
// bar and the status bar, minus whatever the strips around it claimed.
//
// The Find-all popup is the only one that costs the editor rows off the
// TOP or columns off the RIGHT (its two dock modes — see findall.go):
// it displaces the editor rather than floating over it, so the
// shortened viewport still scrolls the line it's previewing into view.
func (a *App) editorArea() (x, y, w, h int) {
	top := a.findAllPanelHeight()
	return a.leftBlockW(), a.tabBarRows() + top,
		a.editorBandCols() - a.findAllPanelWidth(), a.editorBandRows() - top
}

// leftPaneCols is the left pane's width in an area w wide; ok is false when there
// is one pane, or no room for two.
func (a *App) leftPaneCols(w int) (cols int, ok bool) {
	text := w - paneSeamW
	if a.split.view == nil || text < 2*paneMinCols {
		return 0, false
	}
	share := a.split.share
	if share == 0 {
		share = 0.5
	}
	return clampInt(int(math.Round(share*float64(text))), paneMinCols, text-paneMinCols), true
}

// splitShown reports whether two panes are on the screen.
func (a *App) splitShown() bool {
	_, _, w, _ := a.editorArea()
	_, ok := a.leftPaneCols(w)
	return ok
}

// paneRect is the rectangle of the left or the right pane, a book page's footer
// included. Without a second pane on the screen either one is the whole area.
func (a *App) paneRect(right bool) (x, y, w, h int) {
	x, y, w, h = a.editorArea()
	left, ok := a.leftPaneCols(w)
	switch {
	case !ok:
		return x, y, w, h
	case right:
		return x + left + paneSeamW, y, w - left - paneSeamW, h
	}
	return x, y, left, h
}

// otherPaneContains reports whether (x, y) is in the pane that is not being
// worked in.
func (a *App) otherPaneContains(x, y int) bool {
	if !a.splitShown() {
		return false
	}
	px, py, pw, ph := a.paneRect(!a.split.right)
	return x >= px && x < px+pw && y >= py && y < py+ph
}

// viewCell is one cell of a view on the screen: which view, the cell counted from
// the view's corner, and the view's size, as Tab.HitTest wants them.
type viewCell struct {
	tab        *editor.Tab
	x, y, w, h int
}

// viewAt is the view drawn at (x, y), in whichever pane; ok is false where there is
// none. The tab may be a second view, so it is in no list and says nothing about
// which tab is active. Ask it for what the pointer is over.
func (a *App) viewAt(x, y int) (c viewCell, ok bool) {
	tab, rect := a.activeTabPtr(), a.editorRect
	if a.otherPaneContains(x, y) {
		// Taken from here and not from inside the swap below: there the other
		// view of the SAME file stands behind the active Tab's pointer.
		tab = a.split.view
		rect = func() (ex, ey, ew, eh int) {
			a.withOtherPane(func() { ex, ey, ew, eh = a.editorRect() })
			return
		}
	}
	ex, ey, ew, eh := rect()
	if tab == nil || x < ex || x >= ex+ew || y < ey || y >= ey+eh {
		return viewCell{}, false
	}
	return viewCell{tab: tab, x: x - ex, y: y - ey, w: ew, h: eh}, true
}

// paneSeamX is the column of the rule between the panes, -1 without one.
func (a *App) paneSeamX() int {
	x, _, w, _ := a.editorArea()
	left, ok := a.leftPaneCols(w)
	if !ok {
		return -1
	}
	return x + left
}

// paneSeamHit reports whether a press at (x, y) takes hold of the rule. The zone
// is the house's: the rule and the column on its left (splitter.go). Here that is
// the left pane's last column of text, where a press has little else to do. The
// overflow marker that can stand there is asked before the seam.
func (a *App) paneSeamHit(x, y int) bool {
	_, ay, _, ah := a.editorArea()
	return y >= ay && y < ay+ah && splitterHit(a.paneSeamX(), x)
}

// dragPaneSeamTo puts the rule at the pointer, less where in the zone it was
// taken hold of, as far as both panes keep their minimum.
func (a *App) dragPaneSeamTo(x int) {
	ax, _, aw, _ := a.editorArea()
	if _, ok := a.leftPaneCols(aw); !ok {
		return
	}
	text := aw - paneSeamW
	left := clampInt(x-a.dragSplitOffset-ax, paneMinCols, text-paneMinCols)
	a.split.share = float64(left) / float64(text)
}

// -----------------------------------------------------------------------------
// What the panes show
// -----------------------------------------------------------------------------

// splitEditor opens a second pane at the right, on the file and at the place the
// user is at, and moves there. It reports false, saying why, when it can't.
func (a *App) splitEditor() bool {
	cur := a.activeTabPtr()
	switch _, _, w, _ := a.editorArea(); {
	case cur == nil:
		a.flash("No file is open to split the editor on")
		return false
	case a.split.view != nil && !a.splitShown():
		a.flash(`No room to show both views. "` + focusOtherLabel + `" goes to the other`)
		return false
	case a.split.view != nil:
		a.flash("There are two views already")
		return false
	case w < 2*paneMinCols+paneSeamW:
		a.flash(fmt.Sprintf("No room for two views: they need %d columns and there are %d", 2*paneMinCols+paneSeamW, w))
		return false
	}
	a.leavePane()
	// Both want the active Tab now, and settling that is what makes the second
	// view. The one being worked in is the new one, at the right.
	a.split = editorSplit{view: cur, right: true, share: a.split.share}
	a.settleSplit()
	a.enterPane(cur.Path)
	return true
}

// closeSplit goes back to one pane, the one being worked in.
func (a *App) closeSplit() {
	if v := a.split.view; v != nil && a.isSecondView(v) {
		v.CloseView()
	}
	// The share stays: a split opened again is divided as it was.
	a.split = editorSplit{share: a.split.share}
}

// isSecondView reports whether t is a view beside its file's own Tab, not that
// Tab itself.
func (a *App) isSecondView(t *editor.Tab) bool { return a.tabIndexOf(t) < 0 }

// fileTab is the Tab in a.tabs that stands for t's file, nil once it is closed.
// It is t itself unless t is a second view.
func (a *App) fileTab(t *editor.Tab) *editor.Tab {
	for _, f := range a.tabs {
		if f.Doc == t.Doc {
			return f
		}
	}
	return nil
}

// settleSplit makes split.view right again after the active tab changed or a tab
// was closed; the header says how. Whatever sets activeTab calls it at once, not
// at the next frame: a jump that opens a file moves its caret right after, and
// that must not be the caret of the pane beside.
func (a *App) settleSplit() {
	v := a.split.view
	if v == nil {
		return
	}
	file, cur := a.fileTab(v), a.activeTabPtr()
	if file == nil || cur == nil {
		a.closeSplit()
		return
	}
	if v != file && file != cur {
		file.SwapViews(v)
		v.CloseView()
		a.split.view, v = file, file
	}
	if v == cur {
		v = cur.NewView()
		a.wireView(v)
		if cur.IsMarkdownView() {
			cur.SwapViews(v) // the page is the one that stays where it is
		}
		a.split.view = v
	}
}

// splitForgetTab ends the split when the pane beside shows t's file, which is
// about to be closed. Before t leaves a.tabs.
func (a *App) splitForgetTab(t *editor.Tab) {
	if v := a.split.view; v != nil && v.Doc == t.Doc {
		a.closeSplit()
	}
}

// splitAfterClose gives the pane being worked in a file of its own when closing
// its tab left it with the one beside: the next to the right, as ever, else to the
// left. When there is no other file left, neither is there a reason for two panes.
func (a *App) splitAfterClose() {
	if a.split.view == nil || a.split.view != a.activeTabPtr() {
		return
	}
	switch {
	case a.activeTab+1 < len(a.tabs):
		a.activeTab++
	case a.activeTab > 0:
		a.activeTab--
	default:
		a.closeSplit()
	}
}

// tabOnScreen reports whether tab i is shown in either pane.
func (a *App) tabOnScreen(i int) bool {
	if i == a.activeTab {
		return true
	}
	return i >= 0 && i < len(a.tabs) && a.tabs[i] == a.split.view && a.splitShown()
}

// tabsOnScreen lists the open files that are shown, the active one first. A file
// shown twice is there once.
func (a *App) tabsOnScreen() []*editor.Tab {
	var out []*editor.Tab
	if t := a.activeTabPtr(); t != nil {
		out = append(out, t)
	}
	if v := a.split.view; v != nil && !a.isSecondView(v) && a.splitShown() {
		out = append(out, v)
	}
	return out
}

// tabViews is every view there is: each file's Tab, and the second view when
// there is one. For what is stamped on a view and not on its file.
func (a *App) tabViews() []*editor.Tab {
	if v := a.split.view; v != nil && a.isSecondView(v) {
		return append(a.tabs[:len(a.tabs):len(a.tabs)], v)
	}
	return a.tabs
}

// -----------------------------------------------------------------------------
// Going from one to the other
// -----------------------------------------------------------------------------

// swapPanes makes the other pane the active one, and nothing else: its own
// inverse, and free of side effects.
func (a *App) swapPanes() {
	v, cur := a.split.view, a.activeTabPtr()
	if v == nil || cur == nil {
		return
	}
	if v.Doc == cur.Doc {
		cur.SwapViews(v)
	} else {
		a.activeTab, a.split.view = a.tabIndexOf(v), cur
	}
	a.split.right = !a.split.right
}

// withOtherPane runs fn with the other pane as the active one.
func (a *App) withOtherPane(fn func()) {
	a.swapPanes()
	defer a.swapPanes()
	fn()
}

// eachPane runs fn with each pane on the screen as the active one, the one being
// worked in first. beside is true for the other.
func (a *App) eachPane(fn func(beside bool)) {
	fn(false)
	if a.splitShown() {
		a.withOtherPane(func() { fn(true) })
	}
}

// focusOtherPane gives the other pane the keyboard.
//
// It isn't a step in the navigation history. Go back would then open the file of
// the pane just left in this one.
func (a *App) focusOtherPane() {
	from := a.activeTabPtr()
	if a.split.view == nil || from == nil {
		return
	}
	a.leavePane()
	was := from.Path
	a.swapPanes()
	a.enterPane(was)
}

// goToTab takes the user to t: into the pane that shows it, or else by showing it in
// the one being worked in. For a question about a file, which has to be in sight
// while it is asked. switchToTab, a click on a tab, always takes the second way: in
// a split that would show the file twice and put away the one being worked on.
func (a *App) goToTab(t *editor.Tab) {
	if t != nil && t == a.split.view {
		a.focusOtherPane()
		return
	}
	a.switchToTab(a.tabIndexOf(t))
}

// leavePane takes away what belongs to the caret of the pane being left: a
// completion list, ghost text, the selection dragged over a preview, the place the
// find bar's Esc would go back to, and that bar's tints.
//
// It also takes the keyboard from whatever else has it. A press does that by
// itself; a menu row has to, or "Focus other view" with the terminal focused would
// go on typing there.
func (a *App) leavePane() {
	if a.completion.open {
		a.completionClose()
	}
	a.copilotClearGhost()
	a.mdSelClear()
	a.findFrom = viewMark{}
	if a.findOpen {
		a.activeTabPtr().ClearFind()
	}

	a.listsYieldKeys()
	a.term.focused = false
	a.chat.focused = false
	a.gitLog.filter.focused = false
	if a.findAllPin != nil {
		a.findAllPin.focus = findAllFocusList
	}
	a.stopGitPanelWalk()
	// Text edited inside a diff is this pane's file, with this pane's caret.
	// Ended here, not by the check after the event: that sees the same Tab as
	// before when both panes show one file.
	a.diffEditEnd(true)
}

// enterPane starts the pane just gone to; was is the file the user comes from.
//
// An open find bar comes along: it searches the pane being worked in, so it looks
// there for what it looked for in the other. The caret is left where it is, since
// the user has just put it there, or is about to.
func (a *App) enterPane(was string) {
	to := a.activeTabPtr()
	if to.Path != was {
		a.touchRecentFile(to.Path)
	}
	switch {
	case !a.findOpen:
	case to.IsImage():
		a.closeFind()
	default:
		a.applyFindOptions()
		to.SetFindQuery(a.findField.String())
	}
}

// focusPaneAt is a press at (x, y): in the pane beside, it goes there first, so
// that everything after it answers for the pane under the pointer.
func (a *App) focusPaneAt(x, y int) {
	if !a.paneSeamHit(x, y) && a.otherPaneContains(x, y) {
		a.focusOtherPane()
	}
}

// -----------------------------------------------------------------------------
// The session
// -----------------------------------------------------------------------------

// sessionSplit is the second pane as the session keeps it, nil without one. A
// view of a buffer that has no file can't be opened again, in either pane.
func (a *App) sessionSplit() *session.Split {
	cur, v := a.activeTabPtr(), a.split.view
	if cur == nil || v == nil || cur.Path == "" || v.Path == "" {
		return nil
	}
	s := &session.Split{Right: a.split.right, Share: a.split.share}
	a.withOtherPane(func() { s.Beside = a.paneState() })
	return s
}

// paneState is what the session keeps of the view in the pane being worked in: the
// place in the text, and on a page the line at the top.
func (a *App) paneState() session.TabState {
	t := a.activeTabPtr()
	st := tabState(t)
	if t.IsMarkdownView() {
		st.Page, st.PageLine = true, max(t.MDTopLine(a.markdownRows(t)), 0)
	}
	return st
}

// restoreSplit opens the second pane again, beside the active tab. That has to be
// the one the split was recorded with, and in its place already.
//
// The window has no size yet, so nothing here may ask for one. Whether there is
// room for two is asked at every draw anyway.
func (a *App) restoreSplit(s *session.Split) {
	cur := a.activeTabPtr()
	if s == nil || cur == nil {
		return
	}
	v := a.tabForPath(s.Beside.Path)
	if v == nil {
		return
	}
	if v == cur {
		v = cur.NewView()
		a.wireView(v)
	}
	applyTabState(v, s.Beside)
	a.split = editorSplit{view: v, right: s.Right, share: s.Share}
}

// splitMark is what sessionAfterEvent compares of the split: the left pane's
// share, -1 with one pane.
func (a *App) splitMark() float64 {
	if a.split.view == nil {
		return -1
	}
	return a.split.share
}

// inSplit reports whether t's file is in either of two panes.
func (a *App) inSplit(t *editor.Tab) bool {
	v := a.split.view
	return v != nil && (t == a.activeTabPtr() || v.Doc == t.Doc)
}

// -----------------------------------------------------------------------------
// The verbs
// -----------------------------------------------------------------------------

const (
	splitLabel      = "Split editor right"
	focusOtherLabel = "Focus other view"
	closeSplitLabel = "Close split"

	// splitHint greets a second view. That the strip belongs to both, and fills
	// the one being worked in, is the one thing the screen doesn't say.
	splitHint = "Two views. A file opens in the one you are working in"
	// oneViewNote answers the two rows that need a second view.
	oneViewNote = `There is only one view. "` + splitLabel + `" opens a second`
)

// menuSplitEditor is ≡ View "Split editor right".
func (a *App) menuSplitEditor() {
	a.closeMenu()
	if a.splitEditor() {
		a.flash(splitHint)
	}
}

// menuFocusOtherView is ≡ View "Focus other view": the keyboard's way there, and
// the only one while the window shows just one of the two.
func (a *App) menuFocusOtherView() {
	a.closeMenu()
	if a.split.view == nil {
		a.flash(oneViewNote)
		return
	}
	a.focusOtherPane()
}

// menuCloseSplit is ≡ View "Close split". The view being worked in stays, which
// from the right-click menu is the one clicked in.
func (a *App) menuCloseSplit() {
	a.closeMenu()
	if a.split.view == nil {
		a.flash(oneViewNote)
		return
	}
	a.closeSplit()
}

// showInOtherPane shows t in the pane not being worked in, and goes there. With one
// pane it opens the second.
func (a *App) showInOtherPane(t *editor.Tab) {
	if a.tabIndexOf(t) < 0 {
		return // closed while the menu was up
	}
	if a.split.view != nil {
		a.focusOtherPane()
	} else if a.splitEditor() {
		a.flash(splitHint)
	} else {
		return
	}
	a.switchToTab(a.tabIndexOf(t))
}

// splitContextItems are the rows of the right-click menu over a text or a page.
func (a *App) splitContextItems() []editorContextItem {
	if a.split.view == nil {
		return []editorContextItem{{label: splitLabel, action: (*App).menuSplitEditor, enabled: alwaysTrue}}
	}
	return []editorContextItem{
		{label: focusOtherLabel, action: (*App).menuFocusOtherView, enabled: alwaysTrue},
		{label: closeSplitLabel, action: (*App).menuCloseSplit, enabled: alwaysTrue},
	}
}

// splitTabItems are the rows of the right-click menu on tab t.
func (a *App) splitTabItems(t *editor.Tab) []editorContextItem {
	show := func(app *App) { app.showInOtherPane(t) }
	if a.split.view == nil {
		return []editorContextItem{{label: splitLabel, action: show, enabled: alwaysTrue}}
	}
	return []editorContextItem{
		{label: "Show in other view", action: show, enabled: alwaysTrue},
		{label: closeSplitLabel, action: (*App).menuCloseSplit, enabled: alwaysTrue},
	}
}

// -----------------------------------------------------------------------------
// Drawing
// -----------------------------------------------------------------------------

// drawOtherPane paints the pane that is not being worked in, and the rule between
// the two. Before the active one, whose cursor is then the last word.
func (a *App) drawOtherPane() {
	if !a.splitShown() {
		return
	}
	a.withOtherPane(func() {
		x, y, w, h := a.editorRect()
		a.activeTabPtr().RenderIdle(a.screen, a.theme, x, y, w, h)
		a.paintPictures()
		a.drawBookFooter()
	})
	_, y, _, h := a.editorArea()
	a.drawVSplitterSpan(a.paneSeamX(), y, h, a.dragMode == paneSeamDragMode)
}
