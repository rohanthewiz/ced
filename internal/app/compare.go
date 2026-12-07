// =============================================================================
// File: internal/app/compare.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// compare.go is the diff viewer: a unified diff of the file you're
// editing against something else — another file, its own saved copy, or
// a block of text you just pasted. It is the fourth occupant of the
// bottom strip, under the same single-occupancy rule as the git panels
// and a bottom-docked terminal.
//
// House rules:
//
//   - THE ACTIVE BUFFER IS THE NEW SIDE. Everything else is "old". That
//     ordering is not cosmetic: it makes the "+" lines the ones that
//     exist in the open file, so `diffTargetLine` — written for the git
//     panel — maps a display row straight to a line in the tab, and a
//     double-click jumps there for free. It also reads the way the
//     question is asked ("what have I got that the saved copy hasn't?").
//     Two sources compare TWO SLICES instead of the whole buffer — a
//     selection against a paste, and the sides of one conflict block
//     (conflictcompare.go) — and both go through compareTexts, the
//     general form. The conflict sides are still lines OF the tab, so
//     they keep the double-click by naming where the "+" side starts
//     (newLineBase); the selection is a snapshot and has no such home.
//   - THE LEFT SIDE COMES FROM THE BUFFER, not the disk copy, whenever
//     the file is open. Comparing the stale on-disk text of the file you
//     just edited is the one answer that would be quietly wrong — the
//     same rule the chat attachments follow.
//   - PASTE IS A REAL SOURCE, because ced cannot READ the system
//     clipboard (clipboard.go is OSC 52 write-only, and that is correct
//     for an SSH-first editor). "Compare with pasted text" arms the panel
//     and the next bracketed paste — or Cmd+V from the internal
//     clipboard — becomes the old side. That covers text from anywhere,
//     which is strictly more useful than a clipboard read would have
//     been.
//   - DIFFING IS PURE GO (internal/diff), not `git diff --no-index`. The
//     sources here are buffers, so shelling out would mean temp files,
//     and neither git nor the repository it wants is guaranteed to be
//     there. Same argument the project search made against ripgrep.
//   - BOTH SIDES ARE KEPT (sideOld / sideNew), so the shared switches
//     (diffview.go) re-diff without re-reading anything: ignore
//     whitespace is a different QUESTION about the same two texts, and
//     side by side a different layout of the same answer.
//   - A HUNK CAN BE REVERTED when the "+" side is a whole open buffer
//     (every file and paste source; not a selection snapshot or a
//     conflict's sides). The [↺] chip on the hunk's "@@" row — and the ≡
//     "Revert a change in the compare view…" picker for the keyboard —
//     puts the old side's lines back into the BUFFER as one undo step,
//     unsaved, no confirm: hunkview.go's contract, for the same reason
//     (Undo is the way back). The buffer is VERIFIED against the hunk's
//     "+" lines first, so a buffer edited since the diff is refused
//     rather than patched in the wrong place, and the comparison re-runs
//     afterwards so every other hunk's numbers are fresh.
//
// State lives on App.compare and is mutated only on the main loop.

package app

import (
	"os"
	"path/filepath"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/diff"
	"github.com/rohanthewiz/ced/internal/editor"
)

const (
	// Same vertical band as the other bottom panels — they swap in one
	// strip, so sharing the floor and cap keeps the swap seamless.
	comparePanelMinHeight = 6
	comparePanelMaxHeight = 20

	// The editor stays primary, and resize steps match the neighbours.
	comparePanelMinEditorRows = 5
	comparePanelResizeStep    = 2

	// compareContext is how many unchanged lines frame each hunk. Three
	// is git's default and the number every reader's eye is trained on.
	compareContext = 3

	// compareMaxBytes caps a side. The differ is O(anchors) on ordinary
	// text but a comparison is an interactive gesture, and a user who
	// picks a 40MB log from the picker deserves a sentence rather than a
	// frozen editor. Matches the "guard before the read" rule fileio
	// applies at open time.
	compareMaxBytes = 8 << 20
)

// compareState is the panel's whole state.
type compareState struct {
	open bool
	// The panel's SIZE lives in the tool layout (toolwindow.go), per
	// tool and per axis; read it through comparePanelHeight.

	// oldLabel / newLabel name the two sides in the header and in the
	// diff's --- / +++ lines.
	oldLabel string
	newLabel string
	// newPath is the absolute path of the tab the "+" side came from, so
	// a double-click on a row can open it and jump. Empty for an
	// untitled buffer, which simply makes the jump a no-op.
	newPath string
	// oldPath is where the old side came FROM, so ⟳ can re-read it —
	// empty when the old side was pasted, which is the case that has
	// nothing to re-read and re-diffs the held lines instead. Keeping
	// the source here rather than reconstructing it from oldLabel is
	// what stops a refresh from guessing: the label is prose (it carries
	// "(saved)"), and a path outside the project root doesn't survive
	// the round trip through a relative rendering.
	oldPath  string
	oldLines []string

	// newLineBase is the buffer line the "+" side's FIRST line sits on
	// in the tab at newPath. Zero for a whole-buffer compare; a conflict
	// compare's new side is a slice starting mid-file, and without the
	// offset a double-click would land that many lines too high.
	newLineBase int

	// conflict is set when the two sides came from one conflict block,
	// so ⟳ re-reads that block from the buffer rather than re-diffing
	// the whole file against a slice of itself. nil for every other
	// source.
	conflict *compareConflict

	// sideOld / sideNew are the two texts lines was computed from, kept
	// so a switch of the whitespace option re-diffs exactly what was
	// compared — even a paste or a selection snapshot, which nothing
	// could read again.
	sideOld []string
	sideNew []string

	lines []string
	// scroll counts DISPLAY rows (diffview.go): equal to lines in the
	// unified layout, fewer when side by side pairs them up.
	scroll int
	added  int
	remove int
	// pane is the layout cache and change cursor diffview.go keeps for
	// this surface.
	pane diffPane

	// identical records that the comparison RAN and found no
	// differences. Distinct from an empty lines slice, which is also
	// what "nothing has been compared yet" looks like — and telling the
	// user "no differences" is the entire result in that case.
	identical bool

	// awaitPaste is set between "Compare with pasted text" and the paste
	// that answers it. While it's set the panel shows the instruction and
	// comparePasteTarget claims the next bracketed paste.
	awaitPaste bool

	// selPending is a snapshot of the editor selection armed by "Compare
	// selection with paste…" (contextmenu.go): when the awaited paste
	// arrives it diffs against these lines instead of the whole buffer.
	// A snapshot rather than a re-read on arrival, because the paste
	// gesture itself (⌘V into the panel) must not be able to disturb
	// the selection it is about to be compared with. nil when the armed
	// paste is the ordinary whole-buffer kind.
	selPending []string
}

// -----------------------------------------------------------------------------
// Entry points
// -----------------------------------------------------------------------------

// menuCompareFile asks which file to compare the active buffer against.
// A palette picker over the finder's index, per the house rule that
// every choose-one-from-a-list UI reuses the palette.
func (a *App) menuCompareFile() {
	a.closeMenu()
	if !a.hasComparable() {
		a.flash("Nothing to compare — open a file first")
		return
	}
	if a.finder == nil {
		a.flash("File index unavailable")
		return
	}
	paths := a.finder.Paths()
	if len(paths) == 0 {
		a.flash("File index is still building — try again in a moment")
		return
	}
	items := make([]paletteItem, 0, len(paths))
	for _, rel := range paths {
		rel := rel // capture per-iteration for the closure
		items = append(items, paletteItem{
			label: rel,
			run: func(app *App) {
				app.compareWithFile(filepath.Join(app.rootDir, rel))
			},
		})
	}
	a.openPicker("Compare current file with", items)
}

// menuCompareSaved diffs the buffer against its own file on disk — "what
// have I changed since the last save?". It is the same code path as
// comparing with any other file, with the path already known, which is
// why it costs a row rather than a feature.
func (a *App) menuCompareSaved() {
	a.closeMenu()
	tab := a.activeTabPtr()
	if tab == nil || tab.Path == "" {
		a.flash("This buffer has never been saved")
		return
	}
	a.compareWithFile(tab.Path)
}

// menuComparePaste arms the panel for a paste. It opens the panel first,
// showing the instruction: a mode you can't see is a mode nobody knows
// they're in, and the next paste going somewhere surprising is exactly
// the failure to avoid.
func (a *App) menuComparePaste() {
	a.closeMenu()
	if !a.hasComparable() {
		a.flash("Nothing to compare — open a file first")
		return
	}
	a.openComparePanel()
	a.compare.awaitPaste = true
	a.compare.lines = nil
	a.compare.identical = false
	a.compare.oldLabel = "pasted text"
	a.compare.newLabel = a.compareNewLabel()
	a.flash("Paste now to compare (⌘V or a terminal paste) · Esc cancels")
}

// menuToggleCompare is the show/hide row. Hiding keeps the comparison,
// so re-showing puts the user back on the diff they were reading — the
// same contract the git panels' collapse has.
func (a *App) menuToggleCompare() {
	a.closeMenu()
	if a.compare.open {
		a.closeComparePanel()
		return
	}
	a.openComparePanel()
}

// compareToggleLabel reads as the action the row performs.
func (a *App) compareToggleLabel() string {
	if a.compare.open {
		return "Hide compare panel"
	}
	return "Show compare panel"
}

// hasComparable gates the compare rows: there has to be a text buffer to
// be the new side.
func (a *App) hasComparable() bool {
	t := a.activeTabPtr()
	return t != nil && t.Buffer != nil && !t.IsImage()
}

// hasCompareResult reports whether a comparison has been computed, so
// the Hide row can dim when there's nothing behind it.
func (a *App) hasCompareResult() bool {
	return a.compare.open || len(a.compare.lines) > 0 || a.compare.identical
}

// -----------------------------------------------------------------------------
// Running a comparison
// -----------------------------------------------------------------------------

// compareWithFile diffs the active buffer against path. When path is a
// file that's already open, its BUFFER is used rather than the disk copy
// — you compare what you're looking at, including unsaved edits.
func (a *App) compareWithFile(path string) {
	tab := a.activeTabPtr()
	if tab == nil || tab.Buffer == nil {
		return
	}
	abs := absolutePathFor(path)
	text, err := a.compareSideText(abs)
	if err != nil {
		a.flash("Compare: " + err.Error())
		return
	}
	label := a.relativePathFor(abs)
	if abs == tab.Path {
		// Comparing a file with itself only makes sense against the SAVED
		// copy, so this side deliberately reads from disk — and says so,
		// since "t.txt ↔ t.txt" would look like a bug.
		disk, derr := readCompareFile(abs)
		if derr != nil {
			a.flash("Compare: " + derr.Error())
			return
		}
		text = disk
		label += " (saved)"
	}
	a.runCompare(label, abs, diff.SplitLines(text))
}

// compareWithText diffs the active buffer against a literal block of
// text — the paste path. No source path: there is nothing to re-read.
func (a *App) compareWithText(label, text string) {
	a.runCompare(label, "", diff.SplitLines(text))
}

// runCompare diffs the WHOLE active buffer (the new side) against
// oldLines, and records where the old side came from so ⟳ can re-read
// it. The buffer-vs-something form every file and paste source uses.
func (a *App) runCompare(oldLabel, oldPath string, oldLines []string) {
	tab := a.activeTabPtr()
	if tab == nil || tab.Buffer == nil {
		return
	}
	a.compareTexts(oldLabel, oldLines, a.compareNewLabel(), diff.SplitLines(tab.Buffer.String()))
	// Source bookkeeping AFTER compareTexts, which resets it: the
	// general form knows nothing about where either text came from.
	a.compare.oldPath = oldPath
	a.compare.oldLines = oldLines
	a.compare.newPath = tab.Path
}

// compareTexts is the single place a comparison is computed and
// installed — two arbitrary texts, old and new — so every source
// produces the same shape of result and the same header. It RESETS the
// source fields (oldPath, oldLines, newPath, newLineBase, conflict):
// a caller that has a source to remember sets them after this returns,
// and one that doesn't gets a comparison ⟳ and double-click leave
// alone, never one that inherits the previous comparison's file.
func (a *App) compareTexts(oldLabel string, oldLines []string, newLabel string, newLines []string) {
	a.compare.awaitPaste = false
	a.compare.selPending = nil // any ordinary compare supersedes an armed selection
	a.compare.oldLabel = oldLabel
	a.compare.oldPath = ""
	a.compare.oldLines = nil
	a.compare.newLabel = newLabel
	a.compare.newPath = ""
	a.compare.newLineBase = 0
	a.compare.conflict = nil
	a.compareInstall(oldLines, newLines)
	a.compare.scroll = 0
	a.openComparePanel()
	if a.compare.identical {
		a.flash(a.compareIdenticalText())
	}
}

// compareInstall diffs two texts under the current whitespace option and
// installs the result — lines, stats, the identical flag and the sides
// themselves. Shared by compareTexts (a new comparison) and
// compareRediff (the same comparison, asked again).
func (a *App) compareInstall(oldLines, newLines []string) {
	edits := diff.DiffWith(oldLines, newLines, diff.Options{IgnoreWhitespace: a.diffIgnoreWS})
	a.compare.sideOld, a.compare.sideNew = oldLines, newLines
	a.compare.lines = diff.Unified(edits, a.compare.oldLabel, a.compare.newLabel, compareContext)
	a.compare.identical = len(a.compare.lines) == 0
	a.compare.added, a.compare.remove = diff.Stats(edits)
}

// compareRediff re-runs the comparison on the texts it already holds —
// the whitespace switch's answer. Source fields, labels and (clamped)
// scroll all stay: it is the same comparison, asked differently.
func (a *App) compareRediff() {
	// An armed paste has dropped the last result on purpose (the panel
	// is showing the instruction); re-diffing the held sides would bring
	// back a comparison the user has already moved on from.
	if a.compare.awaitPaste || (a.compare.sideOld == nil && a.compare.sideNew == nil) {
		return
	}
	// While the pane is being edited its listing is the edit session's
	// (diffedit.go), which notices the switch itself and re-diffs the
	// whole file; installing hunks here would end the session.
	if a.diffEditOn(diffSurfCompare) {
		return
	}
	a.compareInstall(a.compare.sideOld, a.compare.sideNew)
	a.compareClampScroll()
}

// compareIdenticalText is the "nothing differs" sentence, which has to
// admit when whitespace was part of why.
func (a *App) compareIdenticalText() string {
	if a.diffIgnoreWS {
		return "No differences (ignoring whitespace)"
	}
	return "No differences"
}

// compareNewLabel names the buffer side: its project-relative path, or
// the tab's display name for an untitled buffer, marked when it carries
// unsaved edits — which is the difference the diff is often about.
func (a *App) compareNewLabel() string {
	return a.compareLabelFor(a.activeTabPtr())
}

// compareLabelFor is compareNewLabel for a given tab — leaving an edit
// relabels the tab that WAS edited, which need not be the active one by
// then (the session may have ended because the user switched tabs).
func (a *App) compareLabelFor(tab *editor.Tab) string {
	if tab == nil {
		return "(nothing)"
	}
	name := tab.DisplayName()
	if tab.Path != "" {
		name = a.relativePathFor(tab.Path)
	}
	if tab.Dirty {
		name += " (unsaved)"
	}
	return name
}

// compareSideText returns the text to diff against for a path: the open
// tab's buffer when there is one, the file on disk otherwise.
func (a *App) compareSideText(abs string) (string, error) {
	for i := range a.tabs {
		if a.tabs[i].Path == abs && a.tabs[i].Buffer != nil && !a.tabs[i].IsImage() {
			return a.tabs[i].Buffer.String(), nil
		}
	}
	return readCompareFile(abs)
}

// readCompareFile reads a file for the old side, refusing what the
// editor itself would refuse to open. The guard runs on the STAT, before
// the read — a limit checked afterwards has already paid for the damage,
// which is the rule fileio.go established for opening files.
func readCompareFile(abs string) (string, error) {
	st, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", errCompare(filepath.Base(abs) + " is a directory")
	}
	if st.Size() > compareMaxBytes {
		return "", errCompare(filepath.Base(abs) + " is too large to compare")
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	// Same one-NUL-in-the-first-8KB sniff the open path uses: a binary
	// file has no lines to compare, and rendering its bytes into the
	// panel would be noise at best.
	head := b
	if len(head) > 8192 {
		head = head[:8192]
	}
	for _, c := range head {
		if c == 0 {
			return "", errCompare(filepath.Base(abs) + " looks like a binary file")
		}
	}
	// Decoded by the rule the editor opens files with (a Windows-1252
	// file reads as its text, not as bytes), so "compare with saved copy"
	// of such a file shows only the real edits.
	text, _ := editor.DecodeBytes(b)
	return text, nil
}

// errCompare is a tiny error type so the messages above read as
// sentences at the call site without importing a formatting helper.
type errCompare string

// Error satisfies the error interface.
func (e errCompare) Error() string { return string(e) }

// -----------------------------------------------------------------------------
// Paste plumbing
// -----------------------------------------------------------------------------

// comparePasteTarget reports whether an armed compare panel should claim
// the next bracketed paste. It outranks the editor, the chat composer
// and the terminal because arming it was the user's most recent
// deliberate act — and it can only be armed by that act, so it never
// steals a paste nobody redirected.
func (a *App) comparePasteTarget() bool {
	if a.modal != nil || a.menuOpen {
		return false
	}
	return a.compare.open && a.compare.awaitPaste
}

// compareInsertPaste turns a pasted block into the old side. Unlike the
// chat composer and the terminal, nothing is flattened or split: the
// point of the gesture is to compare the text EXACTLY as it arrived.
// An armed selection snapshot outranks the whole buffer as the new side.
func (a *App) compareInsertPaste(text string) {
	if a.compare.selPending != nil {
		a.compareTextWithSelection("pasted text", text)
		return
	}
	a.compareWithText("pasted text", text)
}

// comparePasteClip is the Cmd+V twin, using the internal clipboard —
// the only clipboard ced can read, since OSC 52 is write-only.
func (a *App) comparePasteClip() {
	if a.clipBuf == "" {
		a.flash("Clipboard is empty")
		return
	}
	if a.compare.selPending != nil {
		a.compareTextWithSelection("clipboard", a.clipBuf)
		return
	}
	a.compareWithText("clipboard", a.clipBuf)
}

// compareSelectionWithPaste arms the panel to diff the CURRENT SELECTION
// against the next paste — "is the block the agent proposed the same as
// the block I have?" without leaving the editor. Same visible-mode rules
// as menuComparePaste: the panel opens first and shows the instruction.
func (a *App) compareSelectionWithPaste() {
	tab := a.activeTabPtr()
	if tab == nil || !tab.HasSelection() {
		a.flash("Select the text to compare first")
		return
	}
	a.openComparePanel()
	a.compare.awaitPaste = true
	a.compare.selPending = diff.SplitLines(tab.SelectionText())
	a.compare.lines = nil
	a.compare.identical = false
	a.compare.oldLabel = "pasted text"
	a.compare.newLabel = "selection"
	a.flash("Paste now to compare with the selection (⌘V or a terminal paste) · Esc cancels")
}

// compareTextWithSelection resolves an armed selection compare: the
// arrived text is the old side, the snapshot the new. Deliberately NOT
// routed through runCompare — that reads the whole buffer as the new
// side. compareTexts leaves no source behind, so ⟳ has nothing to
// re-run: neither side of a snapshot-vs-snapshot diff can be refreshed
// into anything but lies.
func (a *App) compareTextWithSelection(oldLabel, text string) {
	newLines := a.compare.selPending // read before compareTexts clears it
	a.compareTexts(oldLabel, diff.SplitLines(text), "selection", newLines)
}

// -----------------------------------------------------------------------------
// Open / close
// -----------------------------------------------------------------------------

// openComparePanel puts the diff on screen, claiming whichever edge it
// is docked to from whatever that edge was showing. Which edge that is,
// and who yields, is the tool-window layer's answer — see claimDock.
func (a *App) openComparePanel() {
	a.claimDock(toolCompare)
	a.compare.open = true
}

// closeComparePanel collapses the panel and disarms any pending paste —
// a mode the user can no longer see must not still be claiming pastes.
// The armed selection snapshot goes with it, for the same reason.
func (a *App) closeComparePanel() {
	a.compare.open = false
	a.compare.awaitPaste = false
	a.compare.selPending = nil
}

// -----------------------------------------------------------------------------
// Geometry — one source for draw AND mouse routing
// -----------------------------------------------------------------------------

// comparePanelHeight returns the panel's row count when docked to the
// bottom edge. A thin read of the tool layer, which owns the stored number and the one
// clamp every tool goes through — see toolwindow.go.
func (a *App) comparePanelHeight() int { return a.toolHeight(toolCompare) }

// resizeComparePanel records a user-chosen height and re-clamps the
// scroll offset against the new viewport.
func (a *App) resizeComparePanel(target int) {
	a.setToolHeight(toolCompare, target)
	a.compareClampScroll()
}

// dragComparePanelTo resizes the panel so its header rule tracks the
// mouse row during a drag. Only the bottom edge has a header-rule
// handle; a vertical dock resizes by its seam instead.
func (a *App) dragComparePanelTo(y int) {
	a.dragDockTo(dockBottom, y)
}

// growComparePanel / shrinkComparePanel are the Esc-= / Esc-- targets
// while the compare panel is the tool being resized. Silent no-ops while
// collapsed, per the leader contract.
func (a *App) growComparePanel() {
	if !a.compare.open {
		return
	}
	a.growDock(a.toolDock(toolCompare), comparePanelResizeStep)
}

// shrinkComparePanel steps the panel smaller; see growComparePanel.
func (a *App) shrinkComparePanel() {
	if !a.compare.open {
		return
	}
	a.shrinkDock(a.toolDock(toolCompare), comparePanelResizeStep)
}

// comparePanelRect returns the panel's on-screen rectangle, wherever it
// is docked — see toolRect.
func (a *App) comparePanelRect() (x, y, w, h int) { return a.toolRect(toolCompare) }

// comparePanelContains reports whether (x, y) falls inside the panel.
func (a *App) comparePanelContains(x, y int) bool {
	if !a.compare.open {
		return false
	}
	px, py, pw, ph := a.comparePanelRect()
	return x >= px && x < px+pw && y >= py && y < py+ph
}

// compareCloseRect is the ✕ collapse button (btnRect house rule: one
// source for draw and hit-test).
func (a *App) compareCloseRect() btnRect {
	px, py, pw, _ := a.comparePanelRect()
	return btnRect{x: px + pw - 4, y: py, w: 3}
}

// compareRefreshRect is the ⟳ button — recompute against the buffer as
// it is NOW. A diff is a snapshot, and the buffer moves under it with
// every keystroke; this is how the user says "again".
func (a *App) compareRefreshRect() btnRect {
	c := a.compareCloseRect()
	return btnRect{x: c.x - 4, y: c.y, w: 3}
}

// compareClampScroll pins the scroll offset into range. Hard clamp, no
// overscroll — it's a viewer, same as the git panels.
func (a *App) compareClampScroll() {
	_, _, _, ph := a.comparePanelRect()
	a.compare.scroll = clampDiffScroll(a.compare.scroll, len(a.compareRows()), ph-1)
}

// compareRows is the panel's display rows in the current layout.
func (a *App) compareRows() []diffRow {
	return a.compare.pane.layout(a.compare.lines, a.diffSplit)
}

// comparePanelScroll wheels the diff text.
func (a *App) comparePanelScroll(delta int) {
	a.noteDiffSurface(diffSurfCompare)
	a.compare.scroll += delta
	a.compareClampScroll()
}

// -----------------------------------------------------------------------------
// Mouse
// -----------------------------------------------------------------------------

// comparePanelPress routes an initial left press and reports the drag it
// started, if any. The header rule outside the buttons is the height
// handle; a double-click on a diff row jumps the editor to that line.
func (a *App) comparePanelPress(x, y int) (dragMode string) {
	_, py, _, _ := a.comparePanelRect()
	a.noteDiffSurface(diffSurfCompare)
	if y == py {
		if a.compareCloseRect().contains(x, y) {
			a.closeComparePanel()
			return ""
		}
		if a.compareRefreshRect().contains(x, y) {
			a.compareRefresh()
			return ""
		}
		if a.diffToolbarPress(diffSurfCompare, a.compareToolbar(), x, y) {
			return ""
		}
		return "comparepanel"
	}
	row := a.compare.scroll + (y - py - 1)
	// A pane being edited is the edit session's: caret, selection drag,
	// per-change chips (diffedit.go).
	if a.diffEditOn(diffSurfCompare) {
		return a.diffEditPress(x, y)
	}
	// A revert chip claims its press before the double-click record
	// sees it, so a verb click never doubles as half a jump.
	if chip, ok := a.compareRevertChipAt(row); ok && chip.contains(x, y) {
		a.compareRevertHunk(a.compare.pane.lineAt(row))
		return ""
	}
	// A press on the NEW side's text of an editable comparison puts the
	// caret there and starts editing — IntelliJ's diff, where the right
	// side is simply an editor. The clicked line stays on the row it was
	// clicked on while the pane re-lays to the whole file, and the click
	// is recorded so a quick second one selects the word. The old side
	// and the headers keep their review gestures below.
	if a.compareEditBlocked() == "" {
		rows := a.compareRows()
		if at, ok := diffEditTargetAt(a.compare.lines, &a.compare.pane, rows, a.comparePaint(), row, x); ok {
			a.compareEditStart(at, y-py-1)
			a.lastClick = clickRecord{x: x, y: y, when: time.Now()}
			if a.diffEditOn(diffSurfCompare) {
				return diffEditDragMode
			}
			return ""
		}
	}
	// Body: single clicks are inert, a double-click jumps — the same
	// gesture (and the same lastClick record) as the git panel's diff.
	now := time.Now()
	if a.lastClick.x == x && a.lastClick.y == y && now.Sub(a.lastClick.when) < doubleClickMs {
		a.lastClick = clickRecord{}
		a.compareRows()
		if line := a.compare.pane.lineAt(row); line >= 0 {
			a.compareJumpToRow(line)
		}
		return ""
	}
	a.lastClick = clickRecord{x: x, y: y, when: now}
	// A single press on the text also arms a drag-select (N-087) — after
	// the revert chip had its refusal above, so a verb click never starts
	// one, and after the double-click record, so the jump still works.
	if a.diffSelArm("comparesel", x, y) {
		return "comparesel"
	}
	return ""
}

// compareRefresh re-runs the comparison against the buffer as it is
// NOW — a diff is a snapshot and the buffer moves under it with every
// keystroke. A file-backed old side is RE-READ (it may have moved too);
// a pasted one re-diffs the lines it's holding, since there is nothing
// to read it from again. A conflict compare re-reads its BLOCK — both
// sides are buffer text, and either may have been edited since.
func (a *App) compareRefresh() {
	if a.diffEditOn(diffSurfCompare) {
		a.compareEditRefresh()
		return
	}
	switch {
	case a.compare.conflict != nil:
		a.compareConflictRefresh()
	case a.compare.oldPath != "":
		a.compareWithFile(a.compare.oldPath)
	case a.compare.oldLines != nil:
		a.runCompare(a.compare.oldLabel, "", a.compare.oldLines)
	}
}

// compareJumpToRow opens the "+" side's file and moves the cursor to the
// buffer line behind diff row idx. Best-effort, exactly like the git
// panel's: rows with no line mapping (headers, an empty pane) do
// nothing, and a line past EOF clamps.
func (a *App) compareJumpToRow(idx int) {
	if a.compare.newPath == "" {
		return
	}
	line, ok := diffTargetLine(a.compare.lines, idx)
	if !ok {
		return
	}
	// diffTargetLine counts within the "+" TEXT; a side that starts
	// mid-file (a conflict block's) is shifted onto its buffer line.
	line += a.compare.newLineBase
	a.openFile(a.compare.newPath)
	t := a.activeTabPtr()
	if t == nil || t.Path != a.compare.newPath {
		return // open failed — openFile flashed why
	}
	if lc := t.Buffer.LineCount(); line >= lc {
		line = lc - 1
	}
	a.goToLine(line, 0)
}

// -----------------------------------------------------------------------------
// Drawing
// -----------------------------------------------------------------------------

// drawComparePanel paints the header rule (labels, +/− stats, ⟳ and ✕)
// and the unified diff below it, colored by the same function the git
// panels use.
func (a *App) drawComparePanel() {
	px, py, pw, ph := a.comparePanelRect()
	th := a.theme

	headerSt := tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Subtle)
	titleSt := tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Accent).Bold(true)
	bodyBG := tcell.StyleDefault.Background(th.BG)

	ruleSt := headerSt
	if a.dragMode == "comparepanel" {
		ruleSt = tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Accent)
	}
	for cx := px; cx < px+pw; cx++ {
		a.screen.SetContent(cx, py, '─', nil, ruleSt)
	}
	closeBtn := a.compareCloseRect()
	drawAt(a.screen, closeBtn.x, closeBtn.y, " ✕ ", titleSt)
	refresh := a.compareRefreshRect()
	drawAt(a.screen, refresh.x, refresh.y, " ⟳ ", titleSt)
	toolbar := a.compareToolbar()
	a.drawDiffToolbar(toolbar)

	// Header: "Compare · old ↔ new" then the +/− counts, dropped in that
	// order when the panel is too narrow — the labels are what identify
	// the comparison, the counts are a summary of what's already drawn.
	// Both sit left of the diff toolbar, which is a control and so wins
	// the room (it sheds its own buttons first; see diffToolbar).
	title := " Compare · " + a.compare.oldLabel + " ↔ " + a.compare.newLabel + " "
	rightEdge := diffToolbarLeft(toolbar, refresh.x)
	if a.compare.added > 0 || a.compare.remove > 0 {
		stats := "+" + itoa(a.compare.added) + " −" + itoa(a.compare.remove) + " "
		if cx := rightEdge - runeLen(stats) - 1; cx > px+runeLen(title) {
			drawAt(a.screen, cx, py, stats,
				tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.GitModified))
			rightEdge = cx
		}
	}
	if px+1+runeLen(title) <= rightEdge {
		drawAt(a.screen, px+1, py, title, titleSt)
	}

	// Body.
	for row := 0; row < ph-1; row++ {
		ry := py + 1 + row
		for cx := px; cx < px+pw; cx++ {
			a.screen.SetContent(cx, ry, ' ', nil, bodyBG)
		}
	}
	if msg := a.compareEmptyMessage(); msg != "" {
		drawAt(a.screen, px+2, py+1, msg,
			tcell.StyleDefault.Background(th.BG).Foreground(th.Muted))
		return
	}
	// The rows — unified or side by side, one painter for every pane —
	// then the revert chips over the right end of each hunk header.
	rows := a.compareRows()
	a.drawDiffRows(a.compare.lines, &a.compare.pane, rows, a.comparePaint())
	for row := 0; row < ph-1; row++ {
		if chip, ok := a.compareRevertChipAt(a.compare.scroll + row); ok {
			drawAt(a.screen, chip.x, chip.y, gitHunkChipLabel(hunkRevert), a.compareRevertChipStyle())
		}
	}
	// Editing adds the tab's selection and the per-change chips.
	a.drawDiffEditOverlay(diffSurfCompare)
}

// comparePaint is the panel body's paint geometry — the ONE source for the
// painter and the drag-select hit-test (diffSelSurfaces), so a drag lands
// on the cell it was drawn in. Text starts two columns in (the gap
// carries the ▸ change marker) and stops one short of the edge. While
// the pane is being edited the chip lane comes off the width and the
// body scrolls sideways (diffEditNarrow).
func (a *App) comparePaint() diffPaint {
	px, py, pw, ph := a.comparePanelRect()
	th := a.theme
	return a.diffEditNarrow(diffSurfCompare, diffPaint{
		x: px + 2, y: py + 1, w: pw - 3, n: ph - 1, scroll: a.compare.scroll,
		style: func(line string) tcell.Style { return gitPanelDiffStyle(line, th) },
		bg:    th.BG,
	})
}

// compareToolbar lays out the shared diff toolbar (▲ ▼ split ws) in the
// header, right-aligned against ⟳. It may start no further left than the
// header's first cell; the title yields to it.
func (a *App) compareToolbar() []diffToolBtn {
	px, py, _, _ := a.comparePanelRect()
	return diffToolbarEdit(px+1, a.compareRefreshRect().x-1, py, a.diffEditOn(diffSurfCompare))
}

// compareEmptyMessage is what the body says when there's no diff to
// draw: the armed-for-paste instruction, the "no differences" result, or
// the nothing-compared-yet prompt. Returns "" when there ARE lines.
func (a *App) compareEmptyMessage() string {
	switch {
	case len(a.compare.lines) > 0:
		return ""
	case a.compare.awaitPaste:
		return "Paste now to compare against " + a.compare.newLabel +
			"  (⌘V, or your terminal's paste) · Esc cancels"
	case a.compare.identical:
		return a.compareIdenticalText()
	default:
		return "Nothing compared yet — use ≡ → Compare"
	}
}

// compareCancelPaste disarms a pending "paste to compare", reporting
// whether it had anything to do. Wired into the Esc branch as a side
// effect (like clearing the ghost or the chat highlight): a mode that
// silently claims the next paste has to be escapable, and Esc must
// still fall through to the menu / leader handling underneath.
func (a *App) compareCancelPaste() bool {
	if !a.compare.awaitPaste {
		return false
	}
	a.compare.awaitPaste = false
	a.flash("Compare with pasted text: cancelled")
	return true
}

// hasSavedCopy gates "Compare with saved copy": there has to be a file
// on disk for the buffer to be compared against.
func (a *App) hasSavedCopy() bool {
	t := a.activeTabPtr()
	return t != nil && t.Path != "" && t.Buffer != nil && !t.IsImage()
}

// -----------------------------------------------------------------------------
// Editing in place (diffedit.go)
// -----------------------------------------------------------------------------

// compareEditBlocked says why the comparison can't be edited in the pane,
// or "" when it can. Editing needs what a revert needs — a new side that
// is a whole OPEN buffer — plus a comparison that has actually run: an
// armed paste is still waiting for its old side.
func (a *App) compareEditBlocked() string {
	switch {
	case a.compare.awaitPaste:
		return "Paste the text to compare first — then the file can be edited here"
	case a.compare.conflict != nil:
		return "Conflict sides are settled with the conflict buttons, not edited here"
	case a.compare.newPath == "":
		return "Nothing to edit — this comparison's new side isn't an open file"
	case a.compareTabIndex() < 0:
		return "Open " + a.relativePathFor(a.compare.newPath) + " to edit it here"
	case len(a.compare.lines) == 0 && !a.compare.identical:
		return "Nothing compared yet — use ≡ → Compare"
	}
	return ""
}

// compareEditStart starts editing the comparison's new side in the pane:
// at the clicked place when at is set, else at the tab's own caret;
// screenRow as diffEditBegin takes it. The old side is the one the
// comparison holds (sideOld), so a paste or a saved copy is edited
// against exactly what was compared.
func (a *App) compareEditStart(at diffEditAt, screenRow int) {
	if why := a.compareEditBlocked(); why != "" {
		a.flash(why)
		return
	}
	t := a.tabs[a.compareTabIndex()]
	if t.IsMarkdownView() {
		a.flash("Leave the markdown preview first (Esc v) — a preview has no caret")
		return
	}
	label := a.compare.oldLabel + " ↔ " + a.relativePathFor(t.Path)
	a.diffEditBegin(diffSurfCompare, t, a.compare.sideOld, label, at.pos(t), screenRow)
}

// compareEditRefresh is ⟳ while editing: the new side is already live,
// so only the OLD side can have moved — a file-backed one is re-read (a
// file compared with itself from its saved copy, as compareWithFile
// does) and the listing re-diffs. A pasted old side has nothing to read
// again; the re-diff is the whole answer.
func (a *App) compareEditRefresh() {
	s := a.diffEdit.s
	if p := a.compare.oldPath; p != "" {
		text, err := a.compareSideText(p)
		if p == s.tab.Path {
			text, err = readCompareFile(p)
		}
		if err != nil {
			a.flash("Compare: " + err.Error())
			return
		}
		lines := diff.SplitLines(text)
		a.compare.sideOld, a.compare.oldLines, s.old = lines, lines, lines
	}
	s.rev = -1 // stale: the next frame re-diffs
	a.flash("Re-read " + a.compare.oldLabel)
}

// compareLeaveEdit puts the pane back to hunks when editing ends: the
// same comparison, diffed against the buffer as it is NOW (the review
// pane would otherwise show the text from before the edit), scrolled to
// the hunk the caret was in.
func (a *App) compareLeaveEdit(t *editor.Tab) {
	a.compare.newLabel = a.compareLabelFor(t)
	a.compareInstall(a.compare.sideOld, diff.SplitLines(t.Buffer.String()))
	a.compare.scroll = 0
	a.compareRows()
	if r := diffRowNearNewLine(&a.compare.pane, a.compare.lines, t.Cursor.Line); r >= 0 {
		_, _, _, ph := a.comparePanelRect()
		a.compare.scroll = r - (ph-1)/2
	}
	a.compareClampScroll()
}
