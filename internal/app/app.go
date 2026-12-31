// =============================================================================
// File: internal/app/app.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-04-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// Portions copyright 2026 Cloudmanic, LLC. Original author: Spicer Matthews.
// =============================================================================

// Package app is the editor's top-level glue: it owns the tcell screen,
// the file tree, the open tabs, and the event loop. The drawing is split
// into four panels (sidebar / tab bar / editor body / status bar) and the
// mouse dispatcher routes presses, drags, and wheel events to whichever
// panel the cursor is over.
//
// The editor is mouse-first by design — there are no Ctrl-keyed shortcuts
// because they collide with terminal flow control (Ctrl-S/Q) and tmux/zellij
// prefixes. Instead, every action lives behind a click on the ≡ icon at
// the top-left of the tab bar, which opens a centered modal of actions.
package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/child"
	"github.com/rohanthewiz/ced/internal/clipboard"
	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/customactions"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/finder"
	"github.com/rohanthewiz/ced/internal/history"
	"github.com/rohanthewiz/ced/internal/icons"
	"github.com/rohanthewiz/ced/internal/plugins"
	"github.com/rohanthewiz/ced/internal/session"
	"github.com/rohanthewiz/ced/internal/theme"
	"github.com/rohanthewiz/ced/internal/userconfig"
	"github.com/rohanthewiz/ced/internal/version"
)

// Layout, behavior, and feel constants. Constants instead of config —
// the editor is opinionated by design.
const (
	defaultSidebarWidth = 30
	minSidebarWidth     = 18
	minEditorAfterDrag  = 40
	minWidth            = 50
	minHeight           = 24
	statusFlashFor      = 3 * time.Second
	doubleClickMs       = 500 * time.Millisecond
	doubleEscMs         = 500 * time.Millisecond
	// leaderWindow is how long a lone Esc stays armed waiting for its
	// leader rune. Deliberately longer than doubleEscMs: that one times
	// a reflexive double-TAP, while "Esc, then a letter" moves the hand
	// — and a shifted leader (Esc P, Esc F, Esc %) moves it to Shift
	// first. Measured in the cats mac app: Esc→p took 432ms and Esc→P
	// 1125ms, so a 500ms window made every shifted leader type its
	// letter into the buffer instead. The cost of the longer window is
	// that a bound letter typed within it after a DISMISSING Esc fires
	// the leader rather than inserting — accepted by the owner over
	// shifted leaders being unreachable at normal speed. Chained
	// repeats ("Esc z z z") keep doubleEscMs; see handleKey.
	leaderWindow = 1200 * time.Millisecond
	wheelLines   = 3
	wheelCols    = 6 // horizontal step per WheelLeft/WheelRight event

	// modifierStickyWindow is how long a previously-seen Shift modifier
	// state is allowed to persist forward onto the next wheel event.
	// Some terminals (Zellij + macOS Terminal among them) emit the
	// Shift state as a separate ButtonNone+Shift event right before
	// firing the WheelUp/WheelDown without the modifier — so without
	// this carry-forward, shift+wheel reads as plain wheel. 250ms is
	// long enough to bridge the gap and short enough that releasing
	// Shift before scrolling reliably reverts to vertical scroll.
	modifierStickyWindow = 250 * time.Millisecond

	// treeRefreshInterval is how often the background goroutine kicks off
	// a file-tree reload so the sidebar stays in sync with on-disk changes
	// made by other tools (git, mv, another tmux pane, etc.). 10s feels
	// "fresh enough" while costing only a handful of ReadDir syscalls.
	treeRefreshInterval = 10 * time.Second

	// menuButtonWidth is how many cells the ≡ icon occupies at the top-left
	// of the tab bar. Tabs render starting just after it.
	menuButtonWidth = 4

	// modalWidth is the action modal's column count. Sized to comfortably
	// fit the longest dynamic label — "Rename folder (subdir/)" with a
	// folder name up to maxLabelSuffix runes — plus the leading "▸ "
	// chevron and one cell of right padding. Very long custom-action
	// labels will still clip but won't break layout. Height is computed
	// dynamically from the visible groups — see menuLayout.
	modalWidth = 48

	// maxLabelSuffix is the rune budget that newFileLabel /
	// renameFolderLabel / deleteFolderLabel use when truncating their
	// "(in subdir/)" / "(subdir/)" suffix. Pinned alongside modalWidth
	// so the two stay in lockstep — bumping the modal without bumping
	// the suffix budget leaves dead space, and shrinking the modal
	// without shrinking the suffix budget reintroduces the overflow
	// bug where folder names bled into the editor underneath.
	maxLabelSuffix = 30

	// autoScrollTick is how often the auto-scroll goroutine emits a tick
	// while the user is drag-selecting with the cursor parked outside the
	// editor's vertical edges. ~16 ticks/sec feels responsive without
	// overshooting on small files.
	autoScrollTick = 60 * time.Millisecond
)

// autoScrollEvent is the custom tcell event our auto-scroll goroutine
// posts at autoScrollTick intervals while the user is drag-selecting past
// the top or bottom edge of the editor pane.
type autoScrollEvent struct {
	when time.Time
}

// When satisfies the tcell.Event interface.
func (e *autoScrollEvent) When() time.Time { return e.when }

// treeRefreshEvent is the custom tcell event the background tree-refresh
// goroutine posts every treeRefreshInterval. The main loop reacts by
// asking the file tree to re-read every loaded directory.
type treeRefreshEvent struct {
	when time.Time
}

// When satisfies the tcell.Event interface.
func (e *treeRefreshEvent) When() time.Time { return e.when }

// customActionDoneEvent is posted by runCustomAction when its background
// shell-out finishes. Carries the label and any error so the main loop
// can flash a sensible status message — running scp / ssh inline would
// freeze the UI for the duration of the network round-trip.
type customActionDoneEvent struct {
	when   time.Time
	label  string
	err    error
	output []byte // combined stdout+stderr from the action's shell run
}

// When satisfies the tcell.Event interface.
func (e *customActionDoneEvent) When() time.Time { return e.when }

// tabRect remembers where each tab was drawn so click handling can hit-test
// against the actual rendered geometry rather than re-deriving it.
type tabRect struct {
	Index int
	// X, Width are the tab's BODY. Width is 0 for a tab folded into a
	// collapsed group: it still gets a rect so "+N" counts only tabs
	// scrolled off the strip, but the rect can never be hit.
	X, Width int
	// ChipX, ChipW are the group chip drawn in front of the body, when
	// this tab carries it (tabgroups.go); ChipW is 0 otherwise. Group is
	// the tab's group (nil when ungrouped), which the painter also uses
	// for the member underline.
	ChipX, ChipW int
	Group        *tabGroup
	CloseX       int // Cell column of the × close button.
	// MarkerX is the leading status slot (⊘ / ⚠ / ●, see reconcile.go).
	// It is a rect rather than a redundant "+1" in two places because it
	// is a click target now: the ⚠ re-raises the conflict prompt a
	// "Decide later" deferred, and a marker the hit-test located one cell
	// away from where the painter put it would open the wrong tab's
	// question.
	MarkerX int
}

// clickRecord tracks the last mouse-press location and time so we can
// detect double-clicks (and select the word under the cursor).
type clickRecord struct {
	x, y int
	when time.Time
}

// menuItemDef describes one row in the action modal: the label shown to
// the user, the y-offset it lives at inside the modal, the action it runs
// when clicked, and a predicate that returns true when the action is
// applicable in the current context (so we can dim non-applicable rows).
//
// labelFor is an optional dynamic-label hook: when non-nil, drawMenu calls
// it instead of using the static label string. Used by toggle-style rows
// whose label depends on app state ("Show / Hide file explorer").
//
// shortcut is the row's keyboard binding rendered right-aligned in the
// row, muted, like a GUI menu's accelerator column ("esc s", "alt+←").
// Purely informational — the actual dispatch lives in the leader table
// and handleKey; keep the two in sync when rebinding. Empty means the
// action is menu/mouse-only and the column stays blank.
//
// header marks a collapsible section-title row rather than an action:
// menuLayout stamps one at the top of every collapsible group, its
// action toggles that section's collapsed state (keyed by label), and
// drawMenu paints it with a fold chevron instead of a plain row.
type menuItemDef struct {
	label    string
	shortcut string
	relY     int
	action   func(*App)
	enabled  func(*App) bool
	labelFor func(*App) string
	header   bool
	// depth is the row's nesting level, stamped by menuLayout: 0 for a
	// top-level section's header and rows, 1 for a sub-section's. Draw
	// indents by it so a nested section reads as belonging to the one
	// above it.
	depth int
	// paletteTwin marks a row that deliberately repeats another ≡ row
	// in a second section (Select all in File as well as Edit). The
	// menu draws it; the command palette skips it so the verb is listed
	// once. An explicit flag rather than dedupe-by-label-and-func: plugin
	// and custom-action rows are closures from one func literal, so
	// comparing code pointers would merge distinct commands that share
	// a label.
	paletteTwin bool
	// splitAbove draws a light rule above this row, setting it and the
	// rows after it (up to the next split or the end of the section) off
	// as a run of related verbs. A flag on a REAL row rather than a
	// separator row of its own, so every walk over a group's items — the
	// palette, the tests that look a row up, the section counts — goes on
	// seeing actions only; menuGeometry alone turns it into a layout row.
	// Ignored on a section's first row, where the header already divides.
	splitAbove bool
	// input marks the pinned command-palette row, which drawMenu paints
	// as a search box (placeholder + caret) instead of a label: typing
	// while the menu is up already lands in the palette (menuSearchFrom),
	// and a box is what says so without a click to find out.
	input bool
}

// menuGroup is a titled block of action rows in the ≡ menu. Collapsible
// groups get a clickable header row (fold chevron + title) and hide
// their items while collapsed; a non-collapsible group (Quit) renders
// its items directly, set off by a divider instead of a header.
type menuGroup struct {
	title       string
	items       []menuItemDef
	collapsible bool
	// parent names the top-level section this one folds inside ("" for
	// a top-level section). One level only: a parent is always a
	// top-level group, and the child must follow it directly in the
	// group list. Kept as a field on a FLAT list, rather than a tree of
	// groups, so every consumer that just wants "all the rows" — the
	// palette, the tests that look a row up by its section — goes on
	// walking one slice.
	parent string
}

// builtinMenuGroups returns the editor's built-in action groups in
// display order. Custom actions loaded from
// ~/.config/ced/actions.json get spliced in as their own group in
// menuLayout — they're not included here so toggling them on or off
// doesn't require touching this table.
//
// Each group renders as a titled, collapsible block: menuLayout stamps
// a fold header above it, hides its rows while the section is collapsed,
// and recomputes every relY. Quit is intentionally NOT collapsible — a
// one-row section you could fold away the exit from reads as a bug, so
// it renders headerless, set off by a divider. The relY field is left
// zero here on purpose — it gets stamped at layout time.
//
// Inside a section, splitAbove marks where one run of related rows ends
// and the next begins (a light inset rule, see menuGeometry). A run is
// "rows a user scans as one question" — open / create / save / close in
// File, clipboard vs line ops vs carets in Edit. Sections of three rows
// or so carry none: the header is divider enough.
func builtinMenuGroups() []menuGroup {
	return []menuGroup{
		// Top level reads like a desktop app's menu bar turned on its
		// side — File, Edit, View, Find, Nav, Code, Git, AI, Tools — so a
		// row is where a user who has never opened this menu already looks
		// for it. A group with a parent is a SUB-section: it folds inside
		// its parent and must follow it (and its siblings) directly in
		// this table, which TestBuiltinMenuGroups_ChildrenFollowParent pins.
		{title: "File", collapsible: true, items: []menuItemDef{
			// Workspace rows first — the File>Open Folder convention every
			// editor teaches, and the only surface for a root switch (it
			// gets no leader key: the flat table is out of mnemonic
			// letters and this is a once-an-hour action, not a once-a-
			// minute one). See folder.go for why a switch is a restart.
			// Open a file by typed path, anywhere on disk (openfile.go) —
			// the one door to a file outside the root that doesn't re-root.
			// Above Open folder: the File > Open… / Open Folder… pair every
			// desktop editor teaches. ⌘O's guaranteed twin; no leader (the
			// flat table is out of letters).
			{label: "Open file…", action: (*App).menuOpenFileByPath, enabled: alwaysTrue},
			{label: "Open folder…", action: (*App).menuOpenFolder, enabled: alwaysTrue},
			{label: "Recent folders…", action: (*App).menuRecentFolders, enabled: (*App).hasRecentFolders},
			// Maintaining the favorites file (favmanage.go). A File row
			// rather than a Nav one: Nav carries "Go to
			// favorite…", which is about USING one, while this is about
			// the file behind them — the same split as Open folder
			// living here and Go back living there. In the workspace run,
			// under Recent folders, because both are lists of places to
			// start from; it used to sit alone between the clipboard rows
			// and the hand-off rows, a one-row run no split could place.
			{label: "Manage favorites…", action: (*App).menuManageFavorites, enabled: alwaysTrue},
			{action: (*App).menuToggleSession, enabled: alwaysTrue, labelFor: (*App).sessionToggleLabel},
			// Rescued edits (recovered.go, N-144) — what ced saved aside
			// when it could not ask, beside the row about what it reopens.
			// The label's count is the only notice a rescue gets.
			{action: (*App).menuRecoveredEdits, enabled: alwaysTrue, labelFor: (*App).recoveredEditsLabel},
			// Whether another pane's `ced --remote` / `ced --wait` can
			// hand this instance a file (remote.go). A workspace row, not
			// a View one: what it scopes is which files this ROOT accepts.
			// The label doubles as the feature's only status surface —
			// "unavailable" is how a user learns the socket never bound.
			{action: (*App).menuToggleRemote, enabled: alwaysTrue, labelFor: (*App).remoteToggleLabel},
			// ── Create ──
			{splitAbove: true, shortcut: "esc n", action: (*App).menuNewFile, enabled: alwaysTrue, labelFor: (*App).newFileLabel},
			// New folder has no shortcut: the shifted twin of esc-n is
			// SS2, which the terminal eats before the leader table sees
			// it (see fileops.go's menuNewFolder).
			{action: (*App).menuNewFolder, enabled: alwaysTrue, labelFor: (*App).newFolderLabel},
			// The active file's save/close lifecycle, after the rows that
			// create one — the File > Save / Close / Revert block every
			// desktop editor has. Auto-save is the preference that governs
			// the Save row, so it sits under it.
			// ── The file's content: save, format, check, revert ──
			{splitAbove: true, label: "Save", shortcut: "esc s", action: (*App).menuSave, enabled: (*App).hasSavableTab},
			// The explicit formatter (format.go). Directly under Save
			// because only Go formats AS PART of a save; every other
			// kind — JSON, format.json entries — is formatted here, on
			// request. No leader: the flat table is out of mnemonic
			// letters, and the palette reaches it for free.
			{label: "Format file", action: (*App).menuFormatFile, enabled: (*App).hasSavableTab},
			// Its checking twin (validate.go's validateFile): ced's own
			// parse plus whatever the language server and plugins last
			// said, on request. The ≡ door of the tab menu's row.
			{label: "Validate file", action: (*App).menuValidateFile, enabled: (*App).hasSavableTab},
			// Pick which top-level keys JSON records keep, with a live
			// preview (jsonkeys.go) — a log's fifteen keys down to the
			// three worth reading. In the content run beside Format: it
			// rewrites the buffer's text (one undo step) or copies the
			// result. Live on any text tab, untitled included; text that
			// isn't JSON records flashes the parser's reason rather than
			// the row dimming, since "why not?" is the useful answer. No
			// leader: the flat table is out of mnemonic letters.
			{label: "Reformat JSON (pick keys)…", action: (*App).menuReformatJSON, enabled: (*App).hasEditableTab},
			// The way out of a file held as Windows-1252 (encoding.go):
			// ask, then write UTF-8 from the next save. In the content run
			// because it is about the bytes a save writes. A UTF-8 file
			// flashes that it already is, rather than the row hiding.
			{label: "Convert file to UTF-8…", action: (*App).menuConvertToUTF8, enabled: (*App).hasSavableTab},
			// Revert and the auto-save switch close the content run: Revert
			// is the save's inverse (reload what is on disk), and auto-save
			// is the preference that governs Save. They used to sit after the
			// tab-group rows, splitting the save run from its own setting.
			{label: "Revert file", action: (*App).menuRevert, enabled: (*App).hasRevert},
			{action: (*App).menuToggleAutoSave, enabled: alwaysTrue, labelFor: (*App).autoSaveToggleLabel},
			// ── Tabs: close and group ──
			{splitAbove: true, label: "Save & close tab", action: (*App).menuSaveAndClose, enabled: (*App).hasSavableTab},
			{label: "Close tab", shortcut: "esc w", action: (*App).menuClose, enabled: (*App).hasTab},
			// The ≡ twin of the tab menu's row (tabcontext.go): every
			// tab but the active one, unsaved tabs kept.
			{label: "Close other tabs", action: (*App).menuCloseOtherTabs, enabled: (*App).hasMultipleTabs},
			// Tab groups (tabgroups.go): the ≡ twins of the tab menu's
			// "Add to group…" and of the chip's right-click menu, which
			// a terminal that swallows the right button never shows.
			// "Tab groups…" stays clickable with none and says how to
			// make one.
			{label: "Add tab to group…", action: (*App).menuAddActiveTabToGroup, enabled: (*App).hasTab},
			{label: "Tab groups…", action: (*App).menuTabGroups, enabled: alwaysTrue},
			// ── Rename / delete, file then folder ──
			{splitAbove: true, label: "Rename file", action: (*App).menuRename, enabled: (*App).hasFileTab},
			// Trash (trash.go) sits above Delete in both pairs: the delete
			// that can be taken back is the one to meet first.
			{label: "Trash file", action: (*App).menuTrashFile, enabled: (*App).hasFileTab},
			{label: "Delete file", action: (*App).menuDelete, enabled: (*App).hasFileTab},
			{action: (*App).menuRenameFolder, enabled: (*App).hasActiveSubfolder, labelFor: (*App).renameFolderLabel},
			{action: (*App).menuTrashFolder, enabled: (*App).hasActiveSubfolder, labelFor: (*App).trashFolderLabel},
			{action: (*App).menuDeleteFolder, enabled: (*App).hasActiveSubfolder, labelFor: (*App).deleteFolderLabel},
			// ── Copy / move / paste / zip the file or folder itself ──
			{splitAbove: true, label: "Copy file", action: (*App).menuCopyFile, enabled: (*App).hasFileTab},
			// Copy to… (copyto.go): the same copy into a TYPED folder,
			// anywhere on disk — Paste can only land where the tree
			// points. Each sits under its clipboard sibling so the pair
			// reads as "copy it here later" / "copy it there now". The
			// folder row is always live: with no active subfolder it
			// copies the whole project, which Copy folder cannot.
			{label: "Copy file to…", action: (*App).menuCopyFileTo, enabled: (*App).hasFileTab},
			// Move (moveto.go) mirrors Copy: a typed folder here and for the
			// folder below, and "Move … here" beside Paste, which takes
			// what Copy picked up without leaving the original.
			{label: "Move file to…", action: (*App).menuMoveFileTo, enabled: (*App).hasFileTab},
			{action: (*App).menuCopyFolder, enabled: (*App).hasActiveSubfolder, labelFor: (*App).copyFolderLabel},
			{action: (*App).menuCopyFolderTo, enabled: alwaysTrue, labelFor: (*App).copyFolderToLabel},
			{action: (*App).menuMoveFolderTo, enabled: (*App).hasActiveSubfolder, labelFor: (*App).moveFolderToLabel},
			// Always live: the files may have been copied in Finder or in
			// another ced, which is only looked up on the click (fileclip.go).
			{label: "Paste file/folder", action: (*App).menuPasteItem, enabled: alwaysTrue},
			{label: "Move file/folder here", action: (*App).menuMoveHere, enabled: alwaysTrue},
			// The way back for the last move, however it was asked for
			// (moveundo.go). The row names what would go back, since the
			// move may be an hour old.
			{action: (*App).menuUndoMove, enabled: (*App).hasMoveUndo, labelFor: (*App).undoMoveLabel},
			{label: "Zip file", action: (*App).menuZipFile, enabled: (*App).hasFileTab},
			{action: (*App).menuZipFolder, enabled: alwaysTrue, labelFor: (*App).zipFolderLabel},
			// Always live (extract.go): with no archive to hand it says so,
			// and names the kinds it takes.
			{action: (*App).menuExtract, enabled: alwaysTrue, labelFor: (*App).extractLabel},
			// ── Its name, paths and text onto the clipboard ──
			{splitAbove: true, label: "Copy file name", action: (*App).menuCopyFileName, enabled: (*App).hasFileTab},
			{label: "Copy relative path", action: (*App).menuCopyRelativePath, enabled: (*App).hasFileTab},
			{label: "Copy absolute path", action: (*App).menuCopyAbsolutePath, enabled: (*App).hasFileTab},
			// "<absolute path>:<caret line>" (copyref.go) — the ≡ twin of
			// the editor and tab right-click rows of the same label.
			{label: copyReferenceLabel, action: (*App).menuCopyReference, enabled: (*App).hasFileTab},
			// A twin of the ≡ Edit row, for the user who reads "select the
			// whole FILE" as a file verb and looks here first. Same action
			// and predicate as the Edit row, so the two can't drift; it sits
			// under the Copy-path rows because, like them, it exists to feed
			// the clipboard. paletteTwin keeps the palette to one entry.
			{label: "Select all", action: (*App).menuSelectAll, enabled: (*App).hasSelectableTab, paletteTwin: true},
			// ── Hand it to something outside ced ──
			// Hand the active file (or the root) to $VISUAL / $EDITOR
			// (openineditor.go). The keyboard twin of the tree's row, and
			// the path that survives a terminal which swallows
			// right-click. Clickable even with nothing configured, for
			// menuCopilotAuth's reason: the verdict is "you never
			// exported a variable", which a dimmed row cannot say and a
			// flash can. The label names the variable in that state.
			{splitAbove: true, action: (*App).menuOpenInEditor, enabled: alwaysTrue, labelFor: (*App).openInEditorLabel},
			// The other three "hand it to something outside ced" verbs,
			// twins of the tree's right-click rows and on the same target
			// (active file, else the root). Always live: each one's
			// failure is a reason the user can act on — no desktop over
			// SSH, a busy panel — which a flash can say and a dimmed row
			// cannot. "Open in terminal" picks its terminal from the
			// "terminal" config key (openterminal.go); Shell command… runs
			// a {{DIR_ENTRY}} template in ced's panel (entrycmd.go).
			{action: (*App).menuRevealInFileManager, enabled: alwaysTrue, labelFor: func(*App) string { return fileManagerLabel() }},
			{label: "Open in terminal", action: (*App).menuOpenTerminal, enabled: alwaysTrue},
			{action: (*App).menuEntryCommand, enabled: alwaysTrue, labelFor: (*App).entryCommandLabel},
			// The file tree's multi-selection (treemarks.go). A File row
			// because every verb behind it is a file verb, and the path
			// that survives a terminal which swallows right-click — the
			// project's rule that every file action lives in the main
			// menu first. The label carries the count, so the menu is
			// also where a user learns they still have six rows ticked
			// from ten minutes ago; the tree's own header count is
			// invisible while the sidebar is hidden. Always enabled: the
			// picker falls back to the cursor's row, and its refusal
			// names the gesture that builds a set, which a dimmed row
			// could not.
			// ── The tree's marked set, and running the file ──
			{splitAbove: true, action: (*App).menuTreeMarkActions, enabled: alwaysTrue,
				labelFor: (*App).treeMarkActionsLabel},
			// Running the open file in the terminal panel (runexec.go).
			// A File row rather than a View one — View holds the panel's
			// toggles, this one is a verb about the FILE, and it belongs
			// with the other rows that act on it. Its ≡ twin in the tree
			// is the right-click row; this is the path that survives a
			// terminal which eats right-click. No leader key: the flat
			// table is out of mnemonic letters.
			{action: (*App).menuRunExecutable, enabled: (*App).hasRunnableTab, labelFor: (*App).runExecutableLabel},
		}},
		// Diff viewer (compare.go), a sub-section of File: every source it
		// takes is a file or a buffer — the one in front of you, another
		// in the tree, its own saved copy — so File is where it is looked
		// for. Its own section rather than rows under Git, because none of
		// it needs a repository.
		{title: "Compare", collapsible: true, parent: "File", items: []menuItemDef{
			{label: "Compare with file…", action: (*App).menuCompareFile, enabled: (*App).hasComparable},
			{label: "Compare with saved copy", action: (*App).menuCompareSaved, enabled: (*App).hasSavedCopy},
			// Inside cats this reads the HOST's clipboard and opens the panel
			// already populated; outside it, ced's own; and with neither it
			// becomes the row below it (catsclip.go). One row rather than two,
			// because "compare with what I copied" is one question — a second
			// row would make the user choose between two clipboards they have
			// no way to look at.
			{label: "Compare with clipboard", action: (*App).menuCatsCompareClipboard, enabled: (*App).hasComparable},
			{label: "Compare with pasted text", action: (*App).menuComparePaste, enabled: (*App).hasComparable},
			// ── The panel a comparison landed in ──
			{splitAbove: true, action: (*App).menuToggleCompare, enabled: (*App).hasCompareResult, labelFor: (*App).compareToggleLabel},
			// The keyboard's door to the panel's per-hunk [↺] chips
			// (comparerevert.go). Enabled with any result; a comparison
			// that can't take a revert (a selection snapshot, conflict
			// sides) says why instead of dimming.
			{label: "Revert a change in the compare view…", action: (*App).menuCompareRevertPick, enabled: (*App).hasCompareResult},
		}},
		{title: "Edit", collapsible: true, items: []menuItemDef{
			// Undo / redo head Edit, the menu-bar convention (the old History
			// group). Revert moved to File: it reloads the FILE, which is a
			// file lifecycle verb, not an edit.
			{label: "Undo", shortcut: "esc u", action: (*App).menuUndo, enabled: (*App).hasUndo},
			{label: "Redo", shortcut: "esc r", action: (*App).menuRedo, enabled: (*App).hasRedo},
			// ── Clipboard ──
			{splitAbove: true, label: "Copy selection", shortcut: "cmd+c", action: (*App).menuCopy, enabled: (*App).hasSelection},
			{label: "Cut selection", action: (*App).menuCut, enabled: (*App).hasSelection},
			{label: "Paste", shortcut: "cmd+v", action: (*App).menuPaste, enabled: (*App).hasClipboard},
			// Whole-buffer selection, beside the clipboard verbs it feeds:
			// select all, then Copy / Cut / Compare. No leader key (the flat
			// table is out of mnemonic letters); the row gives the command
			// palette its entry for free.
			{label: "Select all", action: (*App).menuSelectAll, enabled: (*App).hasSelectableTab},
			// ── Whole-line operations ──
			{splitAbove: true, label: "Toggle line comment", shortcut: "esc /", action: (*App).menuToggleLineComment, enabled: (*App).hasCommentableTab},
			{label: "Duplicate line", shortcut: "ctrl+d", action: (*App).menuDuplicateLines, enabled: (*App).hasEditableTab},
			{label: "Move line up", shortcut: "alt+↑", action: (*App).menuMoveLinesUp, enabled: (*App).hasEditableTab},
			{label: "Move line down", shortcut: "alt+↓", action: (*App).menuMoveLinesDown, enabled: (*App).hasEditableTab},
			// Multi-line editing (multicaret.go). The mouse gesture is
			// Alt+click, which has no menu row it could be — these are
			// the keyboard paths, and the Clear row is the way back for
			// anyone who got here by accident.
			{splitAbove: true, label: "Add caret below", shortcut: "esc m", action: (*App).menuAddCaretBelow, enabled: (*App).hasEditableTab},
			{label: "Add caret above", shortcut: "esc M", action: (*App).menuAddCaretAbove, enabled: (*App).hasEditableTab},
			{label: "Add next occurrence", shortcut: "esc *", action: (*App).menuAddNextOccurrence, enabled: (*App).hasMultiCaretTarget},
			{label: "Select all occurrences", shortcut: "esc &", action: (*App).menuSelectAllOccurrences, enabled: (*App).hasMultiCaretTarget},
			{label: "Clear extra carets", shortcut: "esc", action: (*App).menuClearCarets, enabled: (*App).hasCarets},
		}},
		// View toggles. Third on the bar, as in any desktop app, and
		// Show terminal is reached for far too often to bury: with only
		// View unfolded (from the collapsed default) its terminal rows
		// must fit on a 24-row window, which
		// TestMenuLayout_TerminalRowsAboveTheFold pins.
		{title: "View", collapsible: true, items: []menuItemDef{
			{shortcut: "esc t", action: (*App).menuToggleSidebar, enabled: alwaysTrue, labelFor: (*App).sidebarToggleLabel},
			// Keyboard focus for the tree (treenav.go) — sits under the
			// row that shows/hides it, same subject one step deeper.
			{label: "Focus file tree", shortcut: "esc T", action: (*App).menuFocusTree, enabled: alwaysTrue},
			// On-demand refresh (refreshTreeVerb): twin of the tree
			// popup's Refresh row, since right-click is never the only
			// path. No leader — the flat table is out of letters.
			{label: "Refresh file tree", action: (*App).menuRefreshTree, enabled: alwaysTrue},
			// Auto-fit sits under the tree rows it governs, above the
			// exec-marks row: all three are about the sidebar, and this
			// one is the only path back after a splitter drag turned it
			// off (the drag persists the change, so it outlives the
			// session). See treeautofit.go.
			{action: (*App).menuToggleTreeAutoFit, enabled: alwaysTrue, labelFor: (*App).treeAutoFitToggleLabel},
			{action: (*App).menuToggleExecMarks, enabled: alwaysTrue, labelFor: (*App).execMarksToggleLabel},
			// ── How the window is arranged: terminal, tool windows, docks ──
			// The split above the terminal row costs one row of the
			// above-the-fold budget; moving the word-highlight toggle down
			// to the other "how is code drawn" rows paid for it, so the
			// terminal rows sit exactly where they did.
			{splitAbove: true, shortcut: "esc `", action: (*App).menuToggleTerminal, enabled: alwaysTrue, labelFor: (*App).termToggleLabel},
			{action: (*App).menuToggleTermDock, enabled: alwaysTrue, labelFor: (*App).termDockToggleLabel},
			// The tool-window rows sit directly under the terminal's,
			// because the terminal dock row above them is the one-verb
			// special case of what they do generally (toolmenu.go) — and
			// inside View for the reason the terminal rows are: this is
			// where a user goes looking for "how the window is arranged",
			// and the group is deliberately three rows so it costs the
			// above-the-fold budget as little as a subject this size can.
			{action: (*App).menuToolWindows, enabled: alwaysTrue, labelFor: (*App).toolWindowsLabel},
			{label: "Move tool window…", action: (*App).menuMoveToolWindow, enabled: alwaysTrue},
			{label: "Reset tool layout", action: (*App).menuResetToolLayout, enabled: alwaysTrue},
			// The Find-all list's edge. Here rather than in Search
			// because it's a layout preference like the terminal dock
			// above it — and because it's the only keyboard path to the
			// setting while the list itself is open (a modal owns the
			// keyboard, so the menu is unreachable from inside it). It
			// closes the arrangement run: the list is docked like a tool
			// window even though it isn't one.
			{action: (*App).menuToggleFindAllDock, enabled: alwaysTrue, labelFor: (*App).findAllDockToggleLabel},
			// Focus mode (focusmode.go) ends the run because it acts on
			// everything the rows above arrange. The same row leads back.
			{action: (*App).menuToggleFocusMode, enabled: alwaysTrue, labelFor: (*App).focusModeLabel},
			// ── Two views of the editor (panes.go) ──
			// A run of its own, not part of the arrangement above: those rows
			// put things around the text, these divide it. Always live: with
			// one view, two of them say how to get a second.
			{splitAbove: true, label: splitLabel, action: (*App).menuSplitEditor, enabled: alwaysTrue},
			{label: focusOtherLabel, action: (*App).menuFocusOtherView, enabled: alwaysTrue},
			{label: closeSplitLabel, action: (*App).menuCloseSplit, enabled: alwaysTrue},
			// ── How the file in front of you is drawn ──
			// The markdown preview is a VIEW of the active file, so it
			// sits with the other rows that change how something is
			// drawn rather than in Tab (which is about which file) or
			// Code (which is about what a language server knows). It
			// goes BELOW the terminal rows, not above them: those two
			// are pinned above the fold on a short window by
			// TestMenuLayout_TerminalRowsAboveTheFold, and every row
			// inserted before them spends that budget. It dims on a
			// non-markdown file — there is nothing to say beyond "this
			// isn't one", which the filename already says.
			{splitAbove: true, shortcut: "esc v", action: (*App).menuToggleMarkdownView,
				enabled: (*App).hasMarkdownPreview, labelFor: (*App).markdownToggleLabel},
			// Soft wrap (softwrap.go) — the other "how is this file drawn"
			// toggle, so it sits under Preview, below the fold-pinned
			// terminal rows for the same reason. The ≡ twin of the tree's
			// and the editor's right-click rows, for the terminal that
			// swallows right-click. Dims with no text tab in front.
			{action: (*App).menuToggleSoftWrap,
				enabled: (*App).hasSoftWrapTarget, labelFor: (*App).softWrapToggleLabel},
			// The ambient word highlight (wordhl.go). It used to sit above
			// the terminal rows, alone between the tree run and the
			// arrangement run; here it is with the other ambient marks on
			// the code, and its old row pays for the split above Show
			// terminal.
			{action: (*App).menuToggleWordHighlight, enabled: alwaysTrue, labelFor: (*App).wordHighlightToggleLabel},
			// Inferred types and parameter names as end-of-line notes
			// (lspinlay.go): ambient text about the code, with an off switch
			// for the people who find that noisy. Beside the word-highlight
			// toggle, below the terminal rows: every row above those spends
			// the above-the-fold budget TestMenuLayout_TerminalRowsAboveTheFold
			// pins.
			{action: (*App).menuToggleInlayHints, enabled: alwaysTrue, labelFor: (*App).inlayHintsToggleLabel},
			// The caret-line diagnostic note (diagnote.go) shares the
			// inlay notes' end-of-line slot, so its switch sits beside
			// theirs, below the fold for the same budget reason.
			{action: (*App).menuToggleDiagNote, enabled: alwaysTrue, labelFor: (*App).diagNoteToggleLabel},
			// The struct-tag spell check's switch (spellcheck.go): ambient
			// marks on the code, beside the other ambient switches and
			// below the fold for the same budget reason.
			{action: (*App).menuToggleSpellcheck, enabled: alwaysTrue, labelFor: (*App).spellcheckToggleLabel},
			// ── Diff panes ──
			// The diff panes' shared switches and stepper (diffview.go) —
			// the ≡ twins of the ▲ ▼ split ws toolbar every diff panel
			// carries in its header, for the terminal that eats clicks.
			// In View because they change how something is DRAWN, and
			// they cover the compare panel, the git panel and the git log
			// alike, so no one panel's section owns them. The steppers act
			// on the pane last touched and explain themselves when none is
			// open.
			{splitAbove: true, action: (*App).menuToggleDiffSplit, enabled: alwaysTrue, labelFor: (*App).diffSplitToggleLabel},
			{action: (*App).menuToggleDiffIgnoreWS, enabled: alwaysTrue, labelFor: (*App).diffIgnoreWSToggleLabel},
			{label: "Diff view: next change", action: (*App).menuDiffNextChange, enabled: alwaysTrue},
			{label: "Diff view: previous change", action: (*App).menuDiffPrevChange, enabled: alwaysTrue},
			// In-place editing of the compare panel / the git panel's diff
			// (diffedit.go) — the keyboard's door beside the click and the
			// header's " edit " button. Acts on the pane last touched, and
			// explains itself when there is none.
			{action: (*App).menuDiffEdit, enabled: alwaysTrue, labelFor: (*App).diffEditMenuLabel},
			// Color themes (theme.go). They live in View rather than in a
			// group of their own for the same above-the-fold reason the
			// terminal rows do: the menu scrolls on short windows, and a
			// theme picker buried under Git is a theme picker nobody
			// finds. The label names the theme in force, so this row also
			// answers "what am I looking at?" without being clicked.
			{splitAbove: true, action: (*App).menuTheme, enabled: alwaysTrue, labelFor: (*App).themeMenuLabel},
			{label: "Customize theme…", action: (*App).menuThemeCustomize, enabled: alwaysTrue},
			{label: "Reload themes", action: (*App).menuThemeReload, enabled: alwaysTrue},
		}},
		// Book mode (book.go): a folder of markdown read as a book. Under
		// View because it is a way of LOOKING at files; its own section
		// because seven rows would bury the rest of View. Every row stays
		// live and says how to start when no book is open.
		{title: "Book", collapsible: true, parent: "View", items: []menuItemDef{
			{label: "Read a folder as a book…", action: (*App).menuReadBook, enabled: alwaysTrue},
			{label: "Go to chapter…", action: (*App).menuBookGoTo, enabled: alwaysTrue},
			{label: "Find in book…", action: (*App).menuFindInBook, enabled: alwaysTrue},
			{label: "Next chapter", shortcut: "→", action: (*App).menuBookNext, enabled: alwaysTrue},
			{label: "Previous chapter", shortcut: "←", action: (*App).menuBookPrev, enabled: alwaysTrue},
			{action: (*App).menuToggleBookContents, enabled: alwaysTrue, labelFor: (*App).bookContentsToggleLabel},
			{label: "Close book", action: (*App).menuCloseBook, enabled: alwaysTrue},
		}},
		// Command palette lives OUTSIDE this group — it's promoted to the
		// pinned top zone in menuLayout so it stays the menu's headline
		// entry even when every section is folded (the startup default).
		{title: "Find", collapsible: true, items: []menuItemDef{
			{label: "Find in file", shortcut: "esc f", action: (*App).menuFind, enabled: (*App).hasFindable},
			{label: "Find all in file", shortcut: "esc F", action: (*App).menuFindAll, enabled: (*App).hasFindAll},
			// ↺ revert loc for a PINNED list, whose `r` the editor owns
			// (findall.go, menuFindAllRevert). Always enabled: with no
			// list up it flashes why rather than dimming.
			{label: "Find all: revert location", action: (*App).menuFindAllRevert, enabled: alwaysTrue},
			// Replace opens the same bar with its second row showing —
			// one surface, two rows, rather than a separate dialog.
			{label: "Replace in file", shortcut: "esc e", action: (*App).menuReplace, enabled: (*App).hasReplaceable},
			// The three search modifiers. They have buttons in the bar, but
			// the bar OWNS the keyboard while it's open, so these rows are
			// the only way to set one from the menu — and the only path at
			// all on a terminal that eats clicks (the macOS-Terminal rule).
			{splitAbove: true, action: (*App).menuToggleFindCase, enabled: alwaysTrue, labelFor: (*App).findCaseToggleLabel},
			{action: (*App).menuToggleFindWord, enabled: alwaysTrue, labelFor: (*App).findWordToggleLabel},
			{action: (*App).menuToggleFindRegex, enabled: alwaysTrue, labelFor: (*App).findRegexToggleLabel},
			// ── Beyond this file: the project, a folder ──
			{splitAbove: true, label: "Find file in project", shortcut: "esc p", action: (*App).menuFindFile, enabled: (*App).hasFinder},
			// Text across the whole tree, listed in the same panel the
			// in-file list uses (projectsearch.go). Sits under its
			// filename twin because they answer the same question at two
			// scopes, and the shifted leader says so.
			{label: "Find all in project", shortcut: "esc P", action: (*App).menuFindInProject, enabled: (*App).hasProjectSearch},
			// The same search narrowed to the active folder — the ≡ twin
			// of the tree folder row "Find all in folder…". Labelled with
			// the folder it will search; with none active it explains
			// how to pick one rather than dimming (projectsearch.go).
			{action: (*App).menuFindInFolder, enabled: (*App).hasProjectSearch, labelFor: (*App).findInFolderLabel},
			// The file finder narrowed to the active folder — ≡ twin of
			// the tree folder row "Find files in folder…" (finder.go).
			// Last, so the two folder-scoped rows sit together under the
			// project-wide pair they narrow.
			{action: (*App).menuFindFilesInFolder, enabled: (*App).hasFinder, labelFor: (*App).findFilesInFolderLabel},
		}},
		// Nav — getting somewhere else: back/forward through the file
		// history (tree, tabs, finder and definition jumps all feed it),
		// other open files, and fixed places in the current one. The
		// language-server jumps stay in Code, where they dim together
		// when there is no server.
		{title: "Nav", collapsible: true, items: []menuItemDef{
			{label: "Go back", shortcut: "esc o / alt+←", action: (*App).menuNavBack, enabled: (*App).hasNavBack},
			{label: "Go forward", shortcut: "esc O / alt+→", action: (*App).menuNavForward, enabled: (*App).hasNavForward},
			// Tab switching (tabbar.go). These are the ONLY keyboard path
			// to another open file — the strip is mouse-driven, and on a
			// narrow window or with a dozen files open the tab you want
			// may not be drawn at all.
			{splitAbove: true, label: "Next tab", shortcut: "esc .", action: (*App).menuNextTab, enabled: (*App).hasMultipleTabs},
			{label: "Previous tab", shortcut: "esc ,", action: (*App).menuPrevTab, enabled: (*App).hasMultipleTabs},
			{label: "Switch tab…", shortcut: "esc b", action: (*App).menuSwitchTab, enabled: (*App).hasMultipleTabs},
			// "Where is this file?" — the active tab's row selected and
			// scrolled to in the tree, folders expanded, sidebar shown.
			// Twin of the tab menu's Reveal row (tabcontext.go). No leader:
			// the flat table is out of mnemonic letters.
			{label: "Reveal file in tree", action: (*App).menuRevealActiveFile, enabled: (*App).hasFileTab},
			// Recent files sits under Switch tab because it answers the
			// same question — "get me to another file" — over a wider set:
			// the ones no longer open (recentfiles.go).
			// Both rows are faces of the per-repo history, so both carry
			// "(not saved)" when it cannot reach disk (historyRowLabel) and
			// stay clickable then, to say why.
			{shortcut: "esc B", action: (*App).menuRecentFiles, enabled: (*App).hasRecentFilesRow,
				labelFor: (*App).recentFilesLabel},
			{action: (*App).menuRecentLocations, enabled: (*App).hasRecentLocationsRow,
				labelFor: (*App).recentLocationsLabel},
			// ── Fixed places: a line number, a named favorite ──
			{splitAbove: true, label: "Go to line…", shortcut: "esc j", action: (*App).menuGoToLine, enabled: (*App).hasGoToLine},
			// Named locations (favorites.go) — the mid-session twin of
			// `ced fav <name>`. It belongs to this group's question
			// exactly: the two rows above walk the trail you made, this
			// one jumps to the places you named in advance. A browser's
			// pairing — history beside bookmarks. Deliberately always
			// enabled: a dimmed row on a machine with no favorites.json
			// is a dead end that cannot explain itself, and the honest
			// predicate is a file read, which menuLayout runs on every
			// frame the menu is open.
			{label: "Go to favorite…", action: (*App).menuGoToFavorite, enabled: alwaysTrue},
			// Line bookmarks (bookmarks.go), beside favorites: those are
			// places named in advance, these are lines marked as you
			// read. No leader (the flat table is out of letters); the
			// mouse door is the editor's right-click menu (a right-click
			// on a line number aims at that line). Next / Previous / the
			// list stay clickable with none, to say how to make one.
			{splitAbove: true, label: "Toggle bookmark", action: (*App).menuToggleBookmark, enabled: (*App).hasFileTab},
			// Naming sits under Toggle: it is the same "this line" verb
			// with text, and it bookmarks an unmarked line on the way.
			{label: "Label bookmark…", action: (*App).menuLabelBookmark, enabled: (*App).hasFileTab},
			{label: "Next bookmark", action: (*App).menuNextBookmark, enabled: alwaysTrue},
			{label: "Previous bookmark", action: (*App).menuPrevBookmark, enabled: alwaysTrue},
			{action: (*App).menuBookmarks, enabled: alwaysTrue, labelFor: (*App).bookmarksLabel},
			// Matching bracket and terminal locations are jumps that need no
			// language server, so they live here rather than among the
			// server-backed rows in Code.
			// Brace matching (bracket.go). It is gated only on there being a
			// text buffer, deliberately: the honest predicate is the
			// scan itself, menuLayout runs predicates every frame the
			// menu is open, and "put the cursor on a bracket first" is
			// a better answer than a dimmed row that can't say it —
			// the same trade the terminal-locations row makes below.
			{splitAbove: true, label: "Go to matching bracket", shortcut: "esc %", action: (*App).menuGoToMatchingBracket, enabled: (*App).hasGoToLine},
			// Clickable terminal output (termdiag.go). A jump rather than
			// one of the terminal's View toggles: it answers "take me to
			// the problem", with `go build` and `grep -n` as the providers
			// instead of a language server.
			{label: "Go to terminal output location…", shortcut: "esc ~", action: (*App).menuTermLocations, enabled: (*App).hasTermOutput},
		}},
		// Code intelligence (LSP-backed; rows dim when no server)
		{title: "Code", collapsible: true, items: []menuItemDef{
			// The completion popup (completion.go). It heads the group
			// because it is the row a GoLand user looks for first, and
			// because it is the only one here that also fires ITSELF —
			// the server's trigger characters open it as you type, and
			// this row is the deliberate invocation for everywhere else.
			{label: "Completions", shortcut: "esc spc", action: (*App).menuCompletion, enabled: (*App).hasLSPActions},
			{label: "Go to definition", shortcut: "esc d", action: (*App).menuGoToDefinition, enabled: (*App).hasLSPActions},
			// The inverse question, one row down from the one it inverts:
			// 'd' asks where a symbol comes FROM, this asks who uses it.
			// Results land in the Find-all panel's project mode, so the
			// three cross-file lists read as one instrument
			// (lspreferences.go).
			{label: "Find references…", shortcut: "esc R", action: (*App).menuFindReferences, enabled: (*App).hasLSPActions},
			// Definition's two siblings (lspgoto.go). One answer jumps,
			// several land in the same list references uses. No leader
			// keys: the flat table is out of mnemonic letters.
			// The server's exact answer to the question the ambient word
			// highlight guesses at: the same BINDING, writes underlined
			// (lsphighlight.go). A verb because it costs a round trip.
			{label: "Highlight symbol uses", action: (*App).menuHighlightSymbol, enabled: (*App).hasLSPActions},
			// References minus everything that isn't a CALL — the
			// declaration, a callback passed by value (lspgoto.go).
			{label: "Find incoming calls…", action: (*App).menuIncomingCalls, enabled: (*App).hasLSPActions},
			{label: "Go to implementation", action: (*App).menuGoToImplementation, enabled: (*App).hasLSPActions},
			{label: "Go to type definition", action: (*App).menuGoToTypeDefinition, enabled: (*App).hasLSPActions},
			// ── Ask about it: hover, signature, outline ──
			{splitAbove: true, label: "Hover info", shortcut: "esc i", action: (*App).menuHoverInfo, enabled: (*App).hasLSPActions},
			// The same tooltip asked a different question: 'i' says what
			// the symbol under the cursor IS, 'I' says where you are in
			// the call you're typing (lspsignature.go). Manual, not
			// automatic — a modal owns the keyboard here.
			{label: "Signature help", shortcut: "esc I", action: (*App).menuSignatureHelp, enabled: (*App).hasLSPActions},
			// The file's outline as a fuzzy picker (lspsymbols.go). Sits
			// under its lowercase twin because it answers the same
			// question at a wider scope: 'd' jumps to the definition of
			// what's under the cursor, 'D' lists every definition in the
			// file — the f/F and p/P convention again.
			{label: "Go to symbol in file…", shortcut: "esc D", action: (*App).menuGoToSymbol, enabled: (*App).hasLSPActions},
			// The same question at project scope (lspworkspacesymbols.go).
			// Gated on ANY server being up, not on the active tab: a
			// project-wide lookup has to work from a README.
			{label: "Go to symbol in project…", action: (*App).menuGoToWorkspaceSymbol, enabled: (*App).hasWorkspaceSymbols},
			// The two rows that WRITE, placed directly above the row that
			// undoes them: rename is the verb the workspace-edit primitive
			// was built for, code actions are the verb that proved it, and
			// the cross-file undo is what a user reaches for next when
			// either went somewhere they didn't expect.
			//
			// Code actions comes first because it is the broader question —
			// "what can you do here?" — and its label says which span it
			// will ask about, since a selection changes the answer
			// completely (lspcodeaction.go).
			// ── Change it ──
			{splitAbove: true, labelFor: (*App).codeActionMenuLabel, shortcut: "esc c", action: (*App).menuCodeActions, enabled: (*App).hasCodeActions},
			{label: "Rename symbol…", shortcut: "esc E", action: (*App).menuRenameSymbol, enabled: (*App).hasLSPActions},
			// Undo a server-authored multi-file edit as one gesture
			// (workspaceedit.go). Plain undo already claims the press when
			// the cursor is in one of the touched files; this row is the
			// path for the two cases it can't serve — the active tab isn't
			// a participant, or every touched file went straight to disk
			// and there is no participant tab to stand in. The label names
			// the verb and the file count because this rewrites files that
			// may not be on screen. No leader key: the flat table is out of
			// mnemonic letters and plain undo covers the common case.
			// Directly under the two rows that write, as their comment says
			// it should be — the Problems rows had come in between.
			{labelFor: (*App).wsEditUndoLabel, action: (*App).menuUndoWorkspaceEdit, enabled: (*App).wsUndoAvailable},
			// ── The whole project: problems, and the server itself ──
			// The Problems panel (problems.go) and its keyboard twins.
			// They sit at the foot of the group because they are about
			// the whole project rather than the caret, and the toggle
			// stays enabled with no server so the panel can say WHY it
			// is empty — a dimmed row never could.
			{splitAbove: true, shortcut: "esc !", action: (*App).menuToggleProblems, enabled: alwaysTrue, labelFor: (*App).problemsToggleLabel},
			{label: "Next problem", action: (*App).menuNextProblem, enabled: (*App).hasAnyDiagnostics},
			{label: "Previous problem", action: (*App).menuPrevProblem, enabled: (*App).hasAnyDiagnostics},
			// The struct-tag spell check's picker (spellfix.go), with the
			// problem rows because a misspelled tag is the same question —
			// "what is wrong here?" — asked of a different checker. Always
			// enabled: every reason it can't run is flashed (spellfix.go).
			{label: "Fix spelling at caret…", action: (*App).menuFixSpellingAtCaret, enabled: alwaysTrue},
			// The LSP's deliberate retry gesture (lsprestart.go), the twin
			// of re-picking the chat agent. Never dimmed: the file it is
			// most wanted on is one whose server is dead or missing, and
			// the flash names the binary a dimmed row could not. Last in
			// the group — maintenance, not a code verb. No leader key.
			{labelFor: (*App).lspRestartLabel, action: (*App).menuRestartLSP, enabled: alwaysTrue},
		}},
		{title: "Git", collapsible: true, items: []menuItemDef{
			{label: "Next change", shortcut: "esc h", action: (*App).menuNextHunk, enabled: (*App).hasDiffHunks},
			{label: "Previous change", shortcut: "esc H", action: (*App).menuPrevHunk, enabled: (*App).hasDiffHunks},
			// The change on the caret's line, its original, and Revert
			// (hunkview.go) — the keyboard door to what clicking the
			// change popup opens. Gated like its two neighbours; a caret
			// off every change gets the flash, not a dimmed row.
			{label: "Show change at caret…", action: (*App).menuShowHunkAtCaret, enabled: (*App).hasDiffHunks},
			// Blame sits with the other two rows that are about the file
			// in front of you rather than about the repository
			// (gitblame.go). The toggle shows the column; the row under
			// it is the keyboard twin of clicking an annotation, and is
			// what makes the verb reachable in a terminal that eats
			// clicks.
			{splitAbove: true, shortcut: "esc A", action: (*App).menuToggleBlame, enabled: (*App).hasGitRepo, labelFor: (*App).blameToggleLabel},
			{label: "Blame this line…", action: (*App).menuBlameCommit, enabled: (*App).hasGitRepo},
			// One file's story, the ≡ doors of the tab menu's rows
			// (tabcontext.go): its diff in the changes panel, and the git
			// log filtered to it (`p:`, renames followed). Beside blame,
			// the other per-file history verb.
			{label: "Show file's uncommitted changes", action: (*App).menuGitShowFileChanges, enabled: (*App).hasGitFileTab},
			{label: "Show file's git history", action: (*App).menuGitFileHistory, enabled: (*App).hasGitFileTab},
			// The column's look (gitblame.go): dated bands, the IDE
			// style, or the compact once-per-run stamp. Beside the
			// toggle it restyles; persisted as "blamestyle".
			{action: (*App).menuToggleBlameStyle, enabled: (*App).hasGitRepo, labelFor: (*App).blameStyleToggleLabel},
			// git's own report (gitstatusreport.go). It opens the
			// repo-level block because it is the read those verbs act on
			// — and it is the only surface that carries what the tree
			// colors, the changes panel and the status bar all drop: what
			// the sequencer is in the middle of, and what a bare commit
			// would record.
			{splitAbove: true, label: "Git status…", action: (*App).menuGitStatus, enabled: (*App).hasGitStatusReport},
			{label: "Stage file", action: (*App).menuGitStageFile, enabled: (*App).hasStageableFile},
			{label: "Unstage file", action: (*App).menuGitUnstageFile, enabled: (*App).hasUnstageableFile},
			// The tree's "Git restore…" and the tab menu's Restore row,
			// for the active tab (gitrestore.go). With Stage / Unstage
			// because it is the third thing done to one file's changes.
			// Gated like the "Show file's…" rows, not on the dirty
			// snapshot — the verb's flash answers "nothing to restore".
			{label: "Restore file (discard changes)…", action: (*App).menuGitRestoreFile, enabled: (*App).hasGitFileTab},
			{splitAbove: true, label: "Commit staged", action: (*App).menuGitCommit, enabled: (*App).hasGitStaged},
			// Everything in the project in one gesture (gitcommitall.go):
			// saves unsaved tabs, then the same prompt as the row above
			// with an `add -A` behind it. Enabled on any repo rather than
			// gated on the snapshot's dirty set — the snapshot lags the
			// files by up to a tick and knows nothing of unsaved tabs, so
			// the verb looks for itself and flashes "Nothing to commit".
			{label: "Commit all changes…", shortcut: "esc G", action: (*App).menuGitCommitAll, enabled: (*App).hasGitRepo},
			// Keyboard twin of the panel's Suggest row — the chat agent
			// drafts the message for the panel's selection, or for the
			// index when nothing is ticked.
			{label: "Suggest commit message", action: (*App).menuGitSuggestCommit, enabled: (*App).hasSuggestableCommit},
			// The attribution default for those drafts
			// (gitcommitmsg.go). It sits beside the row that PRODUCES
			// them rather than in Copilot's group because its subject is
			// the commit, and because this is the only place the
			// preference is visible with no draft on screen — the ✦
			// prompt's chip overrides it for one commit, this sets what
			// the chip starts from.
			{action: (*App).menuToggleCommitTrailer, enabled: alwaysTrue, labelFor: (*App).commitTrailerToggleLabel},
			// Push sits right after the commit rows because that is the
			// sequence it belongs to — stage, commit, push — and it is the
			// keyboard twin of the three click targets (both panels' headers
			// and the status bar's arrow) that open the same dialog.
			{label: "Push…", action: (*App).menuGitPush, enabled: (*App).hasGitPushTarget},
			// The push receipt again (gitpushreceipt.go): the receipt is
			// dismissed by any key, and the PR link a first push prints
			// is still wanted after that. Beside Push because it is that
			// verb's answer; dim until a push has succeeded this session.
			{label: "Show last push output", action: (*App).menuGitLastPush, enabled: (*App).hasLastPush},
			{splitAbove: true, label: "Stash changes", action: (*App).menuGitStash, enabled: (*App).hasGitChanges},
			{label: "Pop stash", action: (*App).menuGitStashPop, enabled: (*App).hasGitStash},
			{splitAbove: true, label: "Switch branch", action: (*App).menuGitSwitchBranch, enabled: (*App).hasGitRepo},
			{label: "Recent branches", action: (*App).menuGitRecentBranches, enabled: (*App).hasGitRepo},
			// Creates at HEAD and switches to it (gitcmd.go). Enabled on
			// any repo — an unborn branch included, where git simply
			// renames the branch-to-be.
			{label: "New branch…", action: (*App).menuGitNewBranch, enabled: (*App).hasGitRepo},
			{splitAbove: true, shortcut: "esc g", action: (*App).menuToggleGitPanel, enabled: (*App).hasGitRepo, labelFor: (*App).gitPanelToggleLabel},
			// The pre-commit survey (gitpanelwalk.go). It opens the panel
			// on the way in — walking the changes and showing the panel
			// are one thought, the same argument that lets "Search
			// history…" open the log it filters.
			{label: "Review all changes ▶", action: (*App).menuGitPanelReview, enabled: (*App).hasGitPanelReview},
			// The keyboard twin of the panel's "Actions ▾" header button:
			// the panel is mouse-driven by design, but macOS Terminal can
			// swallow clicks, so its verbs must be menu-reachable too.
			{label: "Git panel actions", action: (*App).menuGitPanelActions, enabled: (*App).hasGitPanelOpen},
			{splitAbove: true, shortcut: "esc L", action: (*App).menuToggleGitLog, enabled: (*App).hasGitRepo, labelFor: (*App).gitLogToggleLabel},
			// Search history opens the log panel itself when it's shut —
			// it is one thought, not two — so it is enabled on any repo
			// rather than only while the panel is up.
			{label: "Search history…", shortcut: "esc S", action: (*App).menuGitLogSearch, enabled: (*App).hasGitRepo},
			// Same keyboard-twin rule for the log panel's Actions ▾ button.
			{label: "Git log actions", action: (*App).menuGitLogActions, enabled: (*App).hasGitLogOpen},
			// Keyboard twin of the log's "⑂ main ▾" scope button
			// (gitlogscope.go). Like Search history… it opens the log
			// when it's shut, so it is enabled on any repo.
			{label: "Git log branch…", action: (*App).menuGitLogScope, enabled: (*App).hasGitRepo},
			// The way back into a conflict picker that was dismissed —
			// and the only way into one for a conflict ced never started
			// (a `stash pop`, or a rebase run in the terminal beside it).
			// Dim on a clean repo, which is the overwhelming case, so the
			// row doubles as a signal that something is parked.
			{splitAbove: true, label: "Resolve conflicts…", action: (*App).menuGitResolveConflicts, enabled: (*App).hasGitConflict},
			// The in-editor resolver's keyboard doors (conflictview.go):
			// the lens's verbs for the block under the caret, and a walk
			// over every conflict block in every unmerged file.
			{label: "Resolve conflict at caret…", action: (*App).menuResolveConflictAtCaret, enabled: (*App).hasConflictAtCaret},
			// The block's two sides diffed in the compare panel
			// (conflictcompare.go) — the keyboard twin of the lens's
			// "Compare" button, which is the first one a narrow pane sheds.
			{label: "Compare conflict sides…", action: (*App).menuCompareConflictAtCaret, enabled: (*App).hasConflictAtCaret},
			{label: "Next conflict", action: (*App).menuNextConflict, enabled: (*App).hasConflictsToWalk},
			{label: "Previous conflict", action: (*App).menuPrevConflict, enabled: (*App).hasConflictsToWalk},
			// The Conflicts tool window (conflictpanel.go). Enabled on any
			// repo, not only a parked one: the panel says "nothing to
			// resolve" rather than the row going dim, and it is where a
			// stash-pop conflict found later would show up.
			{action: (*App).menuToggleConflictPanel, enabled: (*App).hasGitRepo, labelFor: (*App).conflictPanelToggleLabel},
			// Multi-commit cherry-pick from another branch (cherrypick.go)
			// — the log panel's one-commit verb, at the size the job
			// usually is. Last, beside the conflict rows its stops lead to.
			{label: "Cherry-pick from branch…", action: (*App).menuCherryPickFromBranch, enabled: (*App).hasGitRepo},
		}},
		// The AI block: a parent with no rows of its own, so its three
		// systems stay one fold apart. Everything under it talks to
		// (or is handed to) a model — the chat agent, the MCP servers
		// declared to it, and the skills attached to its prompts.
		{title: "AI", collapsible: true},
		// GitHub Copilot (copilot-language-server sidecar). Rows stay
		// clickable even when the sidecar is unavailable — the action
		// flashes WHY instead of dimming into a dead end, because Sign
		// in is the first thing a new user reaches for. See copilot.go.
		{title: "Copilot", collapsible: true, parent: "AI", items: []menuItemDef{
			{action: (*App).menuCopilotAuth, enabled: alwaysTrue, labelFor: (*App).copilotAuthLabel},
			// The chat toggle moved here from the View group (owner
			// preference): every Copilot surface — auth, chat, model,
			// ghost text, the kill switch — reads as one block.
			{shortcut: "esc a c", action: (*App).menuToggleChat, enabled: alwaysTrue, labelFor: (*App).chatToggleLabel},
			// The backend picker (chatagent.go): the chat panel is a
			// generic ACP client, and this row switches which agent
			// binary answers it. Re-picking the current agent is the
			// crash-retry path for non-Copilot backends.
			{shortcut: "esc a b", action: (*App).menuChatAgent, enabled: alwaysTrue, labelFor: (*App).chatAgentLabel},
			{shortcut: "esc a m", action: (*App).menuChatModel, enabled: alwaysTrue, labelFor: (*App).chatModelLabel},
			// Context attachments. The panel's chips carry ✕ buttons, but
			// ATTACHING has no mouse surface of its own — these rows are
			// it (copilot_chat_context.go).
			{action: (*App).menuToggleChatContext, enabled: alwaysTrue, labelFor: (*App).chatContextToggleLabel},
			// The write half of the same trust question the context
			// toggle asks about reads (copilot_chat_perm.go): off is
			// read-only chat, enforced whatever a permission prompt says.
			{action: (*App).menuToggleChatWrite, enabled: alwaysTrue, labelFor: (*App).chatWriteToggleLabel},
			{splitAbove: true, shortcut: "esc a a", action: (*App).menuChatAttachCurrent, enabled: (*App).hasFileTab, labelFor: (*App).chatAttachActionLabel},
			{label: "Attach file to chat…", shortcut: "esc a f", action: (*App).menuChatAttachFile, enabled: (*App).hasFinder},
			{action: (*App).menuChatClearAttachments, enabled: (*App).hasChatAttachments, labelFor: (*App).chatClearAttachLabel},
			// The one READING verb in a group otherwise made of
			// toggles and pickers (summarize.go). It sits under the
			// attach rows because it is what those attachments are
			// for: "put this in front of the model" then "and tell me
			// what it says". Agent-agnostic like the chat toggle above
			// it — the group is the editor's AI block, not a Copilot
			// feature list — and the label names what it will cover,
			// since a selection changes the question completely.
			{shortcut: "esc a z", action: (*App).menuSummarize, enabled: (*App).canSummarize, labelFor: (*App).summarizeLabel},
			// Keyboard twin of the transcript's trailing ⧉ button, for
			// the same reason the git panel has one: the panel is
			// mouse-driven, but macOS Terminal can swallow clicks.
			{splitAbove: true, label: "Copy chat transcript", action: (*App).menuChatCopyAll, enabled: (*App).hasChatTranscript},
			// Conversation lifecycle (chatarchive.go). The two rows sit
			// directly under Copy because all three are about the
			// transcript as a THING rather than about the agent
			// answering into it: take a copy of it, put it down, pick an
			// old one back up. "New chat" dims on an empty panel — there
			// is nothing to clear and nothing to save — while "Recent
			// chats" stays clickable with an empty archive, the MCP and
			// Skills rule: the empty case is worth a sentence, and a
			// dimmed row cannot say one.
			{action: (*App).menuChatNew, shortcut: "esc a x", enabled: (*App).hasChatTranscript, labelFor: (*App).chatClearLabel},
			{action: (*App).menuChatRecent, shortcut: "esc a r", enabled: alwaysTrue, labelFor: (*App).chatRecentLabel},
			{splitAbove: true, action: (*App).menuToggleSuggestions, enabled: alwaysTrue, labelFor: (*App).suggestionsToggleLabel},
			{action: (*App).menuToggleCopilot, enabled: alwaysTrue, labelFor: (*App).copilotToggleLabel},
		}},
		// Model Context Protocol servers (mcp.go). Its own group, not a
		// row in Copilot's: the inventory is declared to whichever chat
		// agent is active, and ced connects to it independently of any
		// of them. Rows stay clickable with nothing configured — the
		// empty case opens the setup help, which is the answer to the
		// question a user with no servers is actually asking.
		{title: "MCP", collapsible: true, parent: "AI", items: []menuItemDef{
			{shortcut: "esc a t", action: (*App).menuMCPServers, enabled: alwaysTrue, labelFor: (*App).mcpServersLabel},
			{label: "Reload MCP config", action: (*App).menuMCPReload, enabled: alwaysTrue},
			{action: (*App).menuMCPCopyResult, enabled: (*App).hasMCPResult, labelFor: (*App).mcpCopyResultLabel},
		}},
		// Agent skills (skills.go) — the folders of markdown instructions
		// kept in ~/.claude/skills and <project>/.claude/skills. Its own
		// group next to MCP for the same reason MCP has one: both are
		// inventories handed to whichever chat agent is running, not
		// features of any one backend. The first row stays clickable with
		// nothing installed — the empty case opens the setup help, which
		// is the answer to the question a user with no skills is asking.
		{title: "Skills", collapsible: true, parent: "AI", items: []menuItemDef{
			{shortcut: "esc a s", action: (*App).menuUseSkill, enabled: alwaysTrue, labelFor: (*App).skillsMenuLabel},
			{label: "Open skill…", action: (*App).menuOpenSkill, enabled: (*App).hasSkills},
			{label: "Reload skills", action: (*App).menuReloadSkills, enabled: alwaysTrue},
		}},
		// Tools — the external systems and user-installed extensions ced
		// talks to. visibleMenuGroups splices Cats, Plugin commands and
		// Custom in as further sub-sections here, which is why this must
		// stay the last group before Quit.
		{title: "Tools", collapsible: true},
		// GoNotes capture (gonotes.go) — the selected text, or the whole
		// file, saved as a new note in the user's running GoNotes
		// server. A Tools sub-section: it is a separate system ced talks
		// to, not a feature of any subsystem here. The row stays clickable
		// whatever state that server is in — availability is discovered
		// by trying, and a row that dimmed whenever GoNotes was
		// restarted would be wrong exactly when the user asked.
		{title: "Notes", collapsible: true, parent: "Tools", items: []menuItemDef{
			{shortcut: "esc a n", action: (*App).menuSendToNotes, enabled: (*App).canSendToNotes, labelFor: (*App).sendToNotesLabel},
		}},
		// Declarative plugins (plugins.go) — the user's own shell
		// commands bound to menu rows, leader keys, editor events and a
		// decoration overlay. A Tools sub-section: it's an inventory the
		// user installs, not a feature of any other subsystem. The rows
		// here are MANAGEMENT (what's loaded, reload, kill switch); the
		// plugins' actual commands are spliced in as a sibling section by
		// visibleMenuGroups, so they reach the palette too. The first
		// row stays clickable with nothing installed — the empty case
		// opens the setup help, which is the answer to the question a
		// user with no plugins is actually asking.
		{title: "Plugins", collapsible: true, parent: "Tools", items: []menuItemDef{
			{action: (*App).menuPluginsInfo, enabled: alwaysTrue, labelFor: (*App).pluginsMenuLabel},
			{label: "Reload plugins", action: (*App).menuReloadPlugins, enabled: alwaysTrue},
			{action: (*App).menuTogglePlugins, enabled: alwaysTrue, labelFor: (*App).pluginsToggleLabel},
		}},
		// Help (helpmenu.go, N-134 / N-135): the doors to what ced
		// already knew — its key bindings, the messages it flashed, its
		// config file — for a user who doesn't know `Esc ?` or where
		// ~/.config/ced lives. A Tools sub-section, after the built-in
		// ones: it is about the editor, not a subsystem.
		{title: "Help", collapsible: true, parent: "Tools", items: []menuItemDef{
			{label: "Keyboard reference", shortcut: "esc ?", action: (*App).menuKeyboardReference, enabled: alwaysTrue},
			{label: "Messages…", action: (*App).menuMessages, enabled: alwaysTrue},
			{action: (*App).menuOpenConfig, enabled: alwaysTrue, labelFor: (*App).openConfigLabel},
		}},
		{title: "Quit", collapsible: false, items: []menuItemDef{
			{label: "Quit editor", shortcut: "esc q", action: (*App).menuQuit, enabled: alwaysTrue},
		}},
	}
}

// alwaysTrue is the default predicate for actions that are always applicable
// (currently just Quit — which has no preconditions).
func alwaysTrue(*App) bool { return true }

// visibleMenuGroups returns the built-in groups with the user's own
// actions spliced in as sub-sections of Tools, right before Quit,
// so they sit at the bottom of the menu where the user reaches for
// "what do I do with this file" actions. Two sources feed it: plugin
// commands (plugins.go) and actions.json custom actions. Recomputed on
// every call — cheap, and it's what lets the layout react when either
// inventory is reloaded mid-session.
//
// Splicing them here rather than into builtinMenuGroups is what gets
// them into the command palette for free: paletteActionItems flattens
// this function, not the static table.
func (a *App) visibleMenuGroups() []menuGroup {
	groups := builtinMenuGroups()
	// builtinMenuGroups guarantees Quit is last; the tests pinning
	// placement catch anyone who reorders that.
	quit := groups[len(groups)-1]
	groups = groups[: len(groups)-1 : len(groups)-1]

	// The host-multiplexer group, present only INSIDE cats (cats_glue.go).
	// Spliced rather than built in, and conditional rather than dimmed,
	// because every row in it addresses a program that isn't there in a
	// plain terminal — the whole group would be permanently grey for the
	// overwhelming majority of ced users, which is noise, not vocabulary.
	if cg := a.catsMenuItems(); len(cg) > 0 {
		groups = append(groups, menuGroup{title: "Cats", collapsible: true, parent: "Tools", items: cg})
	}
	if pc := a.pluginMenuItems(); len(pc) > 0 {
		groups = append(groups, menuGroup{
			title: "Plugin commands", collapsible: true, parent: "Tools", items: pc,
		})
	}
	if len(a.customActions) == 0 {
		return append(groups, quit)
	}
	ca := make([]menuItemDef, 0, len(a.customActions))
	for i := range a.customActions {
		i := i // capture
		// Custom actions are user-defined shell — we don't try to guess
		// from the command string whether it needs $FILE. "Upgrade ced"
		// obviously doesn't; "Open on computer" obviously does. Both
		// should be runnable from the menu; if a $FILE-dependent command
		// is invoked with no tab open it'll fail with a real error and
		// our info modal surfaces it. Better that than getting the
		// heuristic wrong half the time.
		ca = append(ca, menuItemDef{
			label:   a.customActions[i].Label,
			action:  func(app *App) { app.runCustomAction(i) },
			enabled: alwaysTrue,
		})
	}
	custom := menuGroup{title: "Custom", collapsible: true, parent: "Tools", items: ca}
	return append(groups, custom, quit)
}

// menuSplit is one in-section rule (splitAbove): the layout row it takes
// and the depth of the rows it divides, so a sub-section's rule starts
// at its own, indented, label column.
type menuSplit struct {
	relY  int
	depth int
}

// menuGeom is the whole ≡ layout: the item rows, the full-width
// dividers (title, top zone, the headerless Quit), the inset in-section
// splits, and the modal's total cell height. Splits are kept apart from
// dividers because they are drawn differently — a divider is the frame's
// structure, a split is a pause inside one section's list.
type menuGeom struct {
	items    []menuItemDef
	dividers []int
	splits   []menuSplit
	height   int
}

// menuLayout is menuGeometry for the callers that need rows, dividers
// and height only — everything but the draw, which also wants the splits.
func (a *App) menuLayout() (items []menuItemDef, dividers []int, modalHeight int) {
	g := a.menuGeometry()
	return g.items, g.dividers, g.height
}

// menuGeometry flattens the visible menu groups into a single ordered
// slice of rows with relY positions assigned, plus the divider and split
// rows and the modal's total cell height. Each collapsible group
// contributes a header row (whose action toggles the section) followed by
// its items — unless the section is collapsed, in which case only the
// header shows. A non-collapsible group (Quit) gets a leading divider
// instead of a header. A row marked splitAbove gets a split row in front
// of it (not on a group's first row: the header already divides there).
// Recomputed on every call so folding a section reflows the whole modal.
//
//	relY 0  ┌──────────────────────────────────────────────┐
//	     1  │ Menu                                     esc │
//	     2  ├──────────────────────────────────────────────┤ ┐
//	     3  │ Type to search commands…            esc k │ │ pinned
//	     4  │   Collapse all sections                      │ │ (menuPinnedRows)
//	     5  ├──────────────────────────────────────────────┤ ┘
//	     6  │ ▾ File                                       │ ┐
//	     7  │   Open file…                                 │ │ scrolls
//	     …  │     ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄  │ │ (a split)
//	        │   New file                             esc n │ ┘
func (a *App) menuGeometry() menuGeom {
	var items []menuItemDef
	var splits []menuSplit
	// Title at relY 1, divider under it at relY 2, first row at relY 3.
	dividers := []int{2}
	y := 3

	// Pinned top zone: the command palette's search box (the menu's
	// headline — a fuzzy gateway to every action, drawn as an input so
	// "just type" needs no explaining) followed by the expand/collapse-all
	// toggle. Both sit OUTSIDE the collapsible groups so they stay
	// reachable even when every section is folded, which is the startup
	// default, and above menuPinnedRows so they never scroll away: a
	// search box that leaves the screen when you wheel down is a box you
	// have to scroll back to before believing typing still works. A
	// divider sets the zone off from the section list below it.
	items = append(items, menuItemDef{
		label:    paletteMenuLabel,
		shortcut: "esc k",
		relY:     y,
		action:   (*App).menuCommandPalette,
		enabled:  alwaysTrue,
		input:    true,
	})
	y++
	items = append(items, menuItemDef{
		relY:     y,
		action:   (*App).menuToggleAllSections,
		enabled:  alwaysTrue,
		labelFor: (*App).expandAllToggleLabel,
	})
	y++
	dividers = append(dividers, y)
	y++

	for _, g := range a.visibleMenuGroups() {
		// A sub-section lives entirely inside its parent: a folded
		// parent hides the child's header as well as its rows, so the
		// collapsed default shows only the top-level bar.
		depth := 0
		if g.parent != "" {
			if a.sectionCollapsed(g.parent) {
				continue
			}
			depth = 1
		}
		if g.collapsible {
			title := g.title // capture for the toggle closure
			items = append(items, menuItemDef{
				label:   title,
				header:  true,
				relY:    y,
				depth:   depth,
				enabled: alwaysTrue,
				action:  func(app *App) { app.toggleMenuSection(title) },
			})
			y++
			if a.sectionCollapsed(title) {
				continue // items hidden; only the header occupies a row
			}
		} else {
			// Headerless group: a divider stands in for the missing
			// title so it doesn't blend into the section above.
			dividers = append(dividers, y)
			y++
		}
		for i, it := range g.items {
			// The split takes a row of its own BEFORE the item, so every
			// relY below it moves down one — which is what keeps the
			// row↔screen mapping a plain relY lookup (menuItemIndexAt).
			if it.splitAbove && i > 0 {
				splits = append(splits, menuSplit{relY: y, depth: depth})
				y++
			}
			it.relY = y
			it.depth = depth
			items = append(items, it)
			y++
		}
	}
	// y now points at the bottom border row; height is one beyond.
	return menuGeom{items: items, dividers: dividers, splits: splits, height: y + 1}
}

// sectionCollapsed reports whether the named menu section is folded. A
// section with no entry of its own takes menuFoldDefault, so one that
// appears after the last bulk fold matches its siblings. Reads a nil map
// safely.
func (a *App) sectionCollapsed(title string) bool {
	if v, ok := a.menuCollapsed[title]; ok {
		return v
	}
	return a.menuFoldDefault
}

// toggleMenuSection folds or unfolds the named section in place — the
// header row's click / Enter action. The menu stays open (unlike an
// action row) so the user can fold several sections in one visit.
func (a *App) toggleMenuSection(title string) {
	if a.menuCollapsed == nil {
		a.menuCollapsed = map[string]bool{}
	}
	// Toggle from the EFFECTIVE state: reading the map alone would take
	// an unseen section's missing entry as "expanded" and fold it again
	// on its first click, when it is already drawn folded.
	a.menuCollapsed[title] = !a.sectionCollapsed(title)
}

// menuSectionParent returns the parent section a section folds inside,
// or "" for a top-level section (or an unknown title).
func (a *App) menuSectionParent(title string) string {
	for _, g := range a.visibleMenuGroups() {
		if g.title == title {
			return g.parent
		}
	}
	return ""
}

// menuSectionTitles returns the titles of every collapsible menu section
// in display order — the set the collapse-all startup default and the
// expand/collapse-all toggle operate over. The non-collapsible Quit group
// is excluded (it has no fold state); the synthetic Custom group is
// included when present so "Collapse all" folds it too.
func (a *App) menuSectionTitles() []string {
	var titles []string
	for _, g := range a.visibleMenuGroups() {
		if g.collapsible {
			titles = append(titles, g.title)
		}
	}
	return titles
}

// anyMenuSectionExpanded reports whether at least one collapsible section
// is currently unfolded. It drives the expand/collapse-all toggle: if
// anything is open the button collapses everything, otherwise it expands
// everything.
func (a *App) anyMenuSectionExpanded() bool {
	for _, title := range a.menuSectionTitles() {
		if !a.sectionCollapsed(title) {
			return true
		}
	}
	return false
}

// setAllMenuSections folds (collapsed=true) or unfolds every collapsible
// section at once. It is the shared mechanism behind both the collapse-all
// startup default and the expand/collapse-all menu toggle, so the two can
// never drift on which sections count as foldable.
func (a *App) setAllMenuSections(collapsed bool) {
	if a.menuCollapsed == nil {
		a.menuCollapsed = map[string]bool{}
	}
	for _, title := range a.menuSectionTitles() {
		a.menuCollapsed[title] = collapsed
	}
	// Sections that show up later follow the same bulk choice.
	a.menuFoldDefault = collapsed
}

// menuToggleAllSections is the "Expand all / Collapse all" button. Like a
// section header it deliberately leaves the menu open so the reflow is
// visible in place. If anything is expanded it collapses everything;
// only when every section is already folded does it expand them all — so
// after the collapse-all default the button's first press opens the menu
// up in one click.
func (a *App) menuToggleAllSections() {
	a.setAllMenuSections(a.anyMenuSectionExpanded())
}

// expandAllToggleLabel returns the dynamic label for the expand/collapse-
// all row, mirroring what the button will do on the next press.
func (a *App) expandAllToggleLabel() string {
	if a.anyMenuSectionExpanded() {
		return "Collapse all sections"
	}
	return "Expand all sections"
}

// seedMenuFoldDefault contracts every menu section on first run so the
// action menu opens as a compact index of section headers rather than a
// long scroll of rows: the command palette (pinned at the top) is the
// primary entry point, and the folded headers are a quick map into the
// rest. Skipped when fold state already exists so it never overrides a
// choice the user has made — honoring "start collapsed UNLESS a menu
// expand state already exists".
func (a *App) seedMenuFoldDefault() {
	if a.menuCollapsed != nil {
		return
	}
	a.setAllMenuSections(true)
}

// App is the editor's top-level state holder and event-loop owner.
type App struct {
	screen tcell.Screen
	theme  theme.Theme

	// themeName is the registry id of the palette in force, and
	// themeSpecs is the registry it was resolved from (built-ins plus
	// ~/.config/ced/themes/*.json). Both are re-read on demand rather
	// than cached forever — see theme.go — so a theme file added or
	// edited mid-session shows up without a restart.
	themeName  string
	themeSpecs []theme.Spec

	// themePinned records that the user has CHOSEN a theme — config.json
	// named one at startup, or they picked one from the ≡ picker since.
	// Its only consumer is the cats host-theme auto-select (catstheme.go),
	// which must never overrule a choice somebody actually made.
	themePinned bool

	rootDir string
	tree    *filetree.Tree
	tabs    []*editor.Tab
	// split is the second editor pane, if there is one (panes.go).
	split     editorSplit
	activeTab int

	// activeFolder is the directory the editor is currently "working
	// in" — the default target for New File from the main menu. It
	// updates whenever the user clicks a folder in the tree, opens a
	// file inside the project (parent dir wins; a file outside the root
	// leaves it alone — adoptFileFolder), or right-clicks a folder. See
	// setActiveFolder for the single write path so the file tree's
	// matching highlight stays in sync.
	activeFolder string

	width, height int

	// sidebarShown controls whether the file explorer panel is visible.
	// When false the editor and tab bar fill the whole window.
	sidebarShown bool

	// wordHLEnabled mirrors the persisted matching-word-highlight
	// preference (≡ View toggle, default on). The authoritative copy —
	// every open tab carries its own flag for the decoration source to
	// read, kept in step by applyWordHighlight. See wordhl.go.
	wordHLEnabled bool

	// inlayEnabled mirrors the persisted "inlayhints" preference;
	// setInlayHints is its single write path. See lspinlay.go.
	inlayEnabled bool

	// diagNoteOff mirrors the persisted "diagnote" preference INVERTED,
	// so the zero value is the default (note on): tests build App
	// directly and keep the note without seeding a flag. setDiagNote is
	// its single write path. See diagnote.go.
	diagNoteOff bool

	// spell is the struct-tag spell check: the "spellcheck" switch, the
	// lazily loaded word list and its load bookkeeping. Off in a directly
	// built App. See spellcheck.go.
	spell spellState

	// underlineColor is whether an underline may have a colour (SGR 58)
	// and a shape: tab-group members in the group's colour, a wave under
	// a diagnostic. Resolved once from "underlinecolor" and the terminal
	// sniff in loadUserConfig. False — plain underlines — in a directly
	// built App. See undercolor.go.
	underlineColor bool

	// pics is what the terminal knows of the images ced shows (pictures.go).
	pics pictureState

	// cursorStyle is the terminal cursor's shape, from "cursor" in
	// loadUserConfig. The zero value leaves it to the terminal, as a
	// directly built App does. See cursorstyle.go.
	cursorStyle tcell.CursorStyle

	// toolLayoutState is the TOOL WINDOW layout: which edge each panel
	// is docked to and how big it is there. It is the thing remembered
	// per project (state.json — see toollayout.go), and it is what
	// replaced the per-panel exclusivity rules that used to be spelled
	// out in six files. nil until first use; every reader goes through
	// a.tools(), which materialises the default. See toolwindow.go.
	toolLayoutState *toolLayout

	// toolLayoutLoading is true only while a remembered layout is being
	// installed (applyToolLayout). Restoring SHOWS each tool through the
	// ordinary verb, and those verbs persist — so without this latch,
	// reading a layout would write it back one tool at a time. See
	// toollayout.go.
	toolLayoutLoading bool

	// findAllDockRight selects the Find-all list's edge: false (default)
	// is the wide strip under the tab bar, true a tall column down the
	// editor's right side. It lives on App rather than on the modal
	// because the popup is transient and the preference isn't — it's
	// persisted via userconfig ("findalldock"), set from the popup's own
	// ◨ button, its `d` key, and the ≡ View toggle. See findall.go.
	findAllDockRight bool

	// findAllRows is how many RESULT rows the top-docked Find-all strip
	// was dragged to, or 0 for "auto" (findAllVisibleRows). It lives on
	// App beside the dock for the dock's reason — the popup is transient
	// and the size the user chose isn't — and it is stated in rows
	// rather than in cells so the stored number keeps meaning the same
	// thing if the chrome ever gains or loses a row. Zero means auto,
	// the tool layer's convention: a strip nobody has dragged re-derives
	// instead of restoring a number chosen for another window.
	//
	// Unlike the dock, it is NOT persisted. The dock says which SHAPE of
	// answer the user wants and is worth carrying between sessions; a
	// height is a moment-to-moment trade against the code underneath,
	// re-made every time the strip is opened over a different file. See
	// findall.go's resize section.
	findAllRows int

	// findAllCols is the right-docked Find-all column's width as dragged
	// on its seam (findall.go), seam included, or 0 for "auto"
	// (findAllRightCols). The column twin of findAllRows, and session-only
	// for the same reason: a width is a trade against the code beside it,
	// re-made per file, where the dock itself is the lasting preference.
	findAllCols int

	// sidebarWidth is the live width of the file-explorer block (file tree
	// + 1-cell splitter on its right edge), in screen cells. The user can
	// drag the splitter to change it within [minSidebarWidth, width-minEditorAfterDrag].
	// While treeAutoFit is on it is DERIVED from the tree's own content
	// instead (autoFitSidebar, called from draw) — the drag is what turns
	// that off, since the two can't both own the number.
	sidebarWidth int

	// treeAutoFit lets the sidebar size itself to the file tree's longest
	// row whenever the editor can spare the columns. Persisted as
	// "treeautofit" (default on); dragging the splitter writes it off.
	// See treeautofit.go.
	treeAutoFit bool

	// overflowTip is the popup behind the ▴/▾ overflow markers: how many
	// lines (or rows) lie beyond that edge, and what is in them. Passive
	// chrome on a dwell timer, armed on every host rather than only
	// inside cats — the answer is a count the draw already had, so
	// unlike the LSP dwell tooltip it costs no round trip. See
	// overflow.go.
	overflowTip overflowTipState

	// buttonTip is the hover label on the chrome's buttons (✕, ≡, a
	// tab's ×, the status bar's ⧉, panel ⟳/✕ …): what a click does and
	// its keyboard twin. Passive, on a dwell timer, every host. See
	// buttontip.go.
	buttonTip buttonTipState

	// diagTip is the tooltip that shows a diagnostic's message when the
	// pointer rests on its gutter dot or its underline. Passive, armed on
	// every host (it reads the diagnostics cache, no round trip). See
	// diagtip.go.
	diagTip diagTipState

	// hunkTip is the popup that shows a change's diff when the pointer
	// rests on (or clicks) its bar in the git gutter; the wheel scrolls
	// it. Passive, armed on every host — it reads the gutter's own
	// cached diff, no fork. See hunktip.go.
	hunkTip hunkTipState

	// overflowClick is the last press that landed on a ▴/▾ marker: one
	// click pages that way, a second at the same cell runs to the end.
	// It is kept beside lastClick rather than folded into it because the
	// first click can take the marker off the screen, and the second one
	// still has to be read as part of the same gesture. See overflow.go.
	overflowClick overflowClickRecord

	clipBuf string
	// fileClipPaths are the absolute paths armed by a Copy file/folder
	// action; paste duplicates each under a collision-free name. Empty
	// means nothing has been copied this session. See copypaste.go.
	//
	// A SLICE rather than one path because the file tree's
	// multi-selection can copy a whole set (treemarks.go) — and because
	// a second, set-shaped clipboard beside a single-path one would give
	// Cmd+V two things to mean. The one-file case is just a slice of
	// one, so every existing surface reads unchanged.
	fileClipPaths []string
	// sharedClip carries those copies to Finder and other ceds, and back
	// (fileclip.go).
	sharedClip sharedClipState
	// clipKind records which clipboard (text selection vs file) was
	// written most recently so Cmd+V pastes the right one —
	// last-write-wins, like a system clipboard.
	clipKind clipboardKind

	// pasting is true between a bracketed-paste start and end marker
	// while an editable tab is the target; pasteBuf accumulates the
	// content verbatim so it can be spliced in as one InsertString. See
	// textpaste.go. Both are zero when no paste is in flight.
	pasting  bool
	pasteBuf []rune
	// pasteCR records that the previous accumulated event was a CR, so a
	// CRLF pair folds into ONE newline. Both halves arrive as separate
	// key events (KeyEnter then KeyCtrlJ), and each is a line break on
	// its own, so without this a Windows-flavored paste would double
	// every line. Reset with the buffer at each start marker.
	pasteCR bool

	statusMsg string
	// flashLog keeps the recent flashes for ≡ Tools ▸ Help ▸ Messages…
	// (helpmenu.go); configLoadErr holds config.json's load problem for
	// the Open config.json row's label.
	flashLog      []flashEntry
	configLoadErr string
	// recovered caches this project's rescue listing for the ≡ row's
	// label (recovered.go).
	recovered   recoveredCache
	statusUntil time.Time
	dragMode    string // "editor" while a drag-select is active.
	// dragSplitOffset is how far the press that started a seam drag
	// landed from the seam's own column. The grab zone is three columns
	// wide (splitter.go), so a drag that glued the divider to the cursor
	// would shift it by up to one column the instant the mouse twitched
	// — which for the sidebar also trips lockTreeAutoFit, the very guard
	// that exists to stop a press with jitter stating a width. Carrying
	// the offset makes the seam track the pointer from where it was
	// actually seized, so an unmoved grab really is a no-op.
	dragSplitOffset int
	lastClick       clickRecord
	// mdSel is the markdown preview's drag selection (mdselect.go).
	mdSel mdSelState
	// mdLink is the click in progress on a preview link (mdlinks.go).
	mdLink       mdLinkState
	lastTabRects []tabRect
	// tabGroups are the tab strip's groups in creation order
	// (tabgroups.go). Empty for anyone who never made one, which keeps
	// every grouping pass a no-op.
	tabGroups []*tabGroup
	// bookmarks are the PARKED bookmarks: those of files with no open
	// tab, by absolute path. An open tab owns its own (editor/bookmark.go)
	// and is never also listed here — see bookmarks.go.
	bookmarks map[string][]editor.Bookmark
	// lineNumClick stamps the first press of a line-number double-click
	// (lineNumberPress, lineselect.go) with whether that line was the
	// selection; kept apart from lastClick, which the same press also
	// stamps for editorPress's word-select.
	lineNumClick lineNumClickRecord

	// statusSegs is the status bar's clickable spans, re-stamped by
	// every drawStatusBar the same way lastTabRects tracks the tab
	// strip: the draw is the one source of geometry, the click handler
	// only reads it. See statusbar.go.
	statusSegs []statusSegment

	// whichKey is the leader cheat-sheet overlay (whichkey.go): shown
	// after a ~350ms hesitation on an armed leader, dismissed by any
	// non-leader key. Not a modal — it documents the leader without
	// claiming its keys.
	whichKey whichKeyState

	// treeFocus hands the keyboard to the file tree (treenav.go) —
	// same single-owner model as term.focused and chat.focused, kept
	// mutually exclusive by the focus and click handlers.
	treeFocus bool

	// treeDrag is the press or drag in progress on a tree row
	// (treedrag.go), meaningful only while dragMode says so.
	treeDrag treeDragState
	// lastMove is the last finished file move, for taking it back
	// (moveundo.go). nil when there is none.
	lastMove *moveUndo

	// fileJobs is the file work running in the background, asked about before
	// a quit (filejobs.go).
	fileJobs []*fileJob

	// findAllPin is the PINNED find-all list (findall.go): the same
	// modal object moved out of the modal slot so it survives editor
	// clicks and edits like the git panels do. nil when no list is
	// pinned; at most one of this and a modal-slot findAllModal exists.
	findAllPin *findAllModal
	// focus holds the arrangement focus mode put away (focusmode.go).
	focus focusState

	// projFindTints records the find tint a PROJECT-mode list installed
	// on each file it jumped into (projectsearch.go), keyed by path. The
	// in-file list borrows exactly one tab's find state and hands it back
	// on close; a cross-file list scatters its query over every file a
	// row opened, and without this ledger nothing ever took it back — the
	// highlights outlived the list and even Esc. nil in the common case.
	projFindTints map[string]projFindTint

	// problems is the diagnostics worklist (problems.go): a bottom-strip
	// panel listing every problem the language server has published, and
	// what the status bar's `✗ 2 ⚠ 5` segment opens. Its rows/selection
	// live here even while it is closed, because the next/previous-problem
	// verbs walk the same list without needing it on screen.
	problems problemsState

	// conflictPanel is the Conflicts tool window's state (conflictpanel.go):
	// the parked operation, its unmerged files, and the cats "unseen stop"
	// mark. Named for the panel because `conflicts` is the disk-reconcile
	// map's.
	conflictPanel conflictPanelState

	// book is the folder being read as a book, if any (book.go).
	book bookState

	// projectSearchSeq generation-stamps "Find all in project" runs so a
	// result launched before the user changed their mind can't open a
	// list over whatever they're doing now. See projectsearch.go.
	projectSearchSeq int

	// projectSearchActive counts scans currently off on a goroutine. A
	// COUNT rather than a bool because a superseded run still finishes and
	// still posts its event: every start is balanced by exactly one
	// arrival, so the count returns to zero even when the user re-searches
	// mid-scan. Read by anything that needs to know the editor is busy
	// with something long (see cats_glue.go's state reporter).
	projectSearchActive int

	// tabLabels is what each tab is DRAWN as — the basename, or a
	// directory-prefixed form when another open tab shares it — and
	// tabLabelPaths is the list of open paths those labels were computed
	// from, which is the cache's whole invalidation story. See
	// tablabel.go.
	tabLabels     []string
	tabLabelPaths []string

	// tabScroll is the index of the leftmost tab DRAWN in the tab strip.
	// Derived state, never a preference: layoutTabs re-derives it from
	// the active tab and the available width on every frame. See
	// tabbar.go.
	tabScroll int

	// lastShiftAt is the wall-clock time we last saw any mouse event
	// carrying the Shift modifier. Some terminals (notably Zellij over
	// macOS Terminal) report modifier state in a separate ButtonNone
	// event right before the wheel event, instead of folding the
	// modifier into the wheel event itself. We treat a wheel event as
	// shifted when one of those modifier-state events arrived within
	// modifierStickyWindow. See handleMouse.
	lastShiftAt time.Time

	// mouseHeld is true while a mouse button is physically down, as of
	// the last mouse event seen. Close reads it to size the input drain
	// that keeps a stray release report out of the shell — see
	// ttydrain.go — and it is deliberately a plain latch rather than
	// part of dragMode, which only tracks gestures a surface claimed.
	mouseHeld bool

	menuOpen       bool
	hoveredMenuRow int       // index into menuItems of the row under the mouse, or -1.
	lastEscape     time.Time // timestamp of the previous Esc press, for double-tap detection.
	// leaderChained is true when lastEscape was re-armed by a repeatable
	// leader action rather than a real Esc press. In chain mode only
	// repeatable bindings fire ("Esc z z z" undoes three times); any
	// other key drops back to normal typing. See leaderBinding.repeat.
	leaderChained bool

	// leaderChord holds a prefix binding's sub-table while a chord is
	// half-typed (Esc-a waiting for its second rune), with leaderChordAt
	// stamping when it armed so handleChordKey can expire it. nil means
	// no chord pending — the overwhelmingly common state. See leader.go.
	leaderChord   []leaderBinding
	leaderChordAt time.Time
	// leaderChordName labels the pending namespace ("AI", "Plugin") so a
	// missed second rune can say which one it missed. Stamped at arm
	// time rather than looked up later: a dynamic namespace's table is
	// resolved once, and re-deriving the name from the table would mean
	// matching bindings by identity.
	leaderChordName string
	// menuScroll is how many content rows the action menu is scrolled
	// when its layout is taller than the window (the menu outgrew short
	// terminals at ~40 rows). 0 whenever everything fits; reset on every
	// open. Always read through menuScrollOffset(), which re-clamps
	// against the live geometry so a mid-menu terminal resize can't
	// strand the offset past the end.
	menuScroll int

	// menuCollapsed records which ≡-menu sections the user has folded,
	// keyed by group title. Session-only (like menuScroll and the panel
	// sizes) and survives menu close/reopen so a fold sticks for the
	// session. nil until the first fold — sectionCollapsed reads it
	// nil-safely, so every section starts expanded.
	menuCollapsed map[string]bool
	// menuFoldDefault is the fold state of a section menuCollapsed has
	// no entry for — one that did not exist when the last bulk fold
	// (the startup default, Expand/Collapse all) ran. Sections are not
	// all known at startup: the Cats group is spliced in only after the
	// async cats probe lands, and plugin commands after a reload. With
	// no default those came up EXPANDED under a menu that had just been
	// folded, which also flipped the toggle to "Collapse all" on a menu
	// that looked fully collapsed. false (every section expanded) is the
	// zero value, so App literals in tests are unchanged.
	menuFoldDefault bool

	// lastFrameAt is when Run last painted (draw + Show). deferFrame
	// reads it to cap how long a wheel/motion burst may leave the screen
	// unpainted (inputburst.go). Zero until Run's first frame.
	lastFrameAt time.Time

	// modal is the active secondary overlay (prompt, confirm,
	// dirty-close, form, tree context menu, file finder) or nil when
	// none is up. Exactly one can be open at a time — openModal
	// enforces it — so the key/mouse routers dispatch to this single
	// slot instead of walking a per-modal precedence chain. See
	// modal.go for the interface and the individual modal files for
	// each implementation.
	modal modal

	// Find bar — opened with Esc-f (or Esc-e for the replace row, or the
	// matching ≡ rows). The bar is a 1-row strip pinned above the status
	// bar, 2 rows once replace is showing; while it's open it owns the
	// keyboard. The active tab carries the query, options and match list
	// (see editor.Tab.SetFindQuery), so each tab remembers its own search
	// across closes / reopens.
	//
	// Both inputs are the shared textField — the house rule for every
	// single-line input. findFocus names which one the keyboard is in.
	findOpen        bool
	findReplaceOpen bool
	findFocus       int
	findField       textField
	replField       textField
	// findHist is the bar's history dropdown (searchhistory.go), open
	// over whichever row its kind names: the Find row for find history,
	// the Repl row for replacements. Closed with the bar.
	findHist histDrop
	// findFrom is where the caret and view were when the bar opened —
	// what its Esc puts back (find.go, viewMark). Forgotten (zeroed) by
	// a press in the editor while the bar is up: the user placed the
	// caret themselves, and Esc then leaves it there.
	findFrom viewMark

	// Search modifiers. The App holds the authoritative copy (the tabs
	// get a pushed copy via applyFindOptions) because they describe how
	// the USER searches, not a property of one file — flipping "match
	// case" then switching tabs must not silently switch it back.
	// Session-only, deliberately not persisted: see applyFindOptions.
	findCase  bool
	findWord  bool
	findRegex bool

	// Auto-scroll while drag-selecting past the editor's top/bottom edge.
	// lastDragX/Y is the most recent mouse position so the auto-scroll
	// tick can extend the selection at the user's column even though the
	// mouse hasn't moved.
	autoScrollStop chan struct{}
	autoScrollDir  int // -1 up, 0 idle, +1 down
	lastDragX      int
	lastDragY      int

	// treeRefreshStop signals the background tree-refresh goroutine to exit.
	treeRefreshStop chan struct{}
	// treeRefreshEvery is the running tick's period (treeRefreshInterval,
	// or the slower unfocused pace); zero while no tick runs. unfocused
	// records that the terminal last reported focus OUT, which is what
	// makes the next focus-in (or keystroke) refresh at once. Both are
	// tickpace.go's; the zero value is "focused", so a terminal that
	// never reports focus keeps the 10s tick.
	treeRefreshEvery time.Duration
	unfocused        bool

	// Secondary-caret blink. caretBlinkStop signals the ticker goroutine
	// to exit (nil = not running, which is the state whenever there are
	// no extra carets); caretBlinkOff is the current phase, pushed onto
	// every tab's CaretsHidden. See multicaret.go.
	caretBlinkStop chan struct{}
	caretBlinkOff  bool

	// Auto-save state. autoSaveEnabled mirrors the persisted user
	// preference (≡ menu toggle, default on). autoSaveTimer is the
	// pending idle countdown — armed/reset only from the main loop.
	// autoSaveSig is the last-seen sum of every tab's EditRev, the
	// cheap "did any buffer mutate since we last looked?" signature
	// autoSaveAfterEvent compares against. See autosave.go.
	// autoSaveDelay is the resolved "autosavedelay" preference. Zero
	// means "nothing resolved onto this App yet" (a hand-built App, or a
	// config that never loaded) and reads as the shipped default — see
	// autoSaveInterval, which is the only thing that may read this field.
	autoSaveEnabled bool
	autoSaveTimer   *time.Timer
	autoSaveSig     int
	autoSaveDelay   time.Duration
	// autoSaveDirtySince is when the current run of unsaved edits began
	// — the first edit after the last auto-save attempt — or zero while
	// nothing is pending. It caps the debounce: steady typing that never
	// pauses still gets a save every autoSaveMaxWait (autoSaveWait).
	autoSaveDirtySince time.Time

	// formatRuns counts formatter runs in flight per file path, so the
	// reconcile tick can tell ced's own pending write from an external
	// one. See format.go's formatRunBegin.
	formatRuns map[string]int

	// formatActive is the ONE formatter run allowed per path at a time,
	// with any request that arrived mid-run folded into its rerun flag;
	// formatSeq numbers the runs so a done-event is matched to the run
	// that posted it. See format.go's formatClaim for the race this
	// closes (N-116).
	formatActive map[string]*formatRun
	formatSeq    int

	// commitTrailer mirrors the persisted "commitmsgtrailer" preference
	// (≡ Git toggle, default on): whether a commit message the chat
	// agent DRAFTED carries a Co-Authored-By trailer naming it. Read at
	// the moment a prompt or a suggestion opens; the prompt then owns a
	// copy the chip can flip for that one commit without touching this.
	// See gitcommitmsg.go.
	commitTrailer bool

	// terminalPref is config.json's "terminal": which terminal "Open in
	// terminal" opens — "auto", "ced", "cats", "tmux", or a command line
	// (openterminal.go). "" (a hand-built App) reads as auto.
	terminalPref string

	// conflicts is the open set of "the file changed under you" records,
	// keyed by the tab holding the stale buffer. A tab present here has
	// an unresolved disk conflict: it wears the ⚠ marker in the strip,
	// auto-save is suspended for it, and every save path refuses to
	// write until the user answers the prompt. Keyed by pointer rather
	// than path because the tab IS the thing at risk — a rename would
	// otherwise orphan the record. Owned by reconcile.go; closeTab drops
	// the entry.
	conflicts map[*editor.Tab]*diskConflict

	// syntaxTimer is the pending re-highlight countdown: a typing burst
	// defers the O(file) Chroma pass, and this is what wakes the loop up
	// once the burst ends so the colors land without further input.
	// Armed only while a tab is waiting on it. See syntax.go.
	syntaxTimer *time.Timer

	// gitBranch is the current branch name for the project root (or a
	// short commit SHA when HEAD is detached). Empty when the root isn't
	// a git repo. Updated on the same 10-second tick as refreshGitStatus.
	gitBranch string

	// gitIsRepo / gitHasStaged / gitHasStash / gitStagedFiles mirror the
	// last git-status snapshot: whether the project root sits inside a
	// work tree at all, whether anything is staged for commit, whether a
	// stash entry exists to pop, and which files carry staged changes.
	// They exist so the menu predicates for the git command rows (Stage /
	// Unstage file, Commit staged, Stash, Switch branch) are pure field
	// reads — running `git` inside an enabled() check would fork on every
	// menu draw. gitStagedFiles also feeds the git panel's checkboxes.
	gitIsRepo      bool
	gitHasStaged   bool
	gitHasStash    bool
	gitStagedFiles map[string]bool

	// gitSnap is the bookkeeping that keeps the snapshot those fields
	// mirror off the main loop: one async scan in flight, a rerun flag,
	// a launch sequence (gitsnapshot.go). Its zero value runs snapshots
	// inline, which is what a directly built App (every test) gets.
	gitSnap gitSnapState

	// gitConflicted mirrors the same snapshot's unmerged paths — the
	// repo is parked mid-cherry-pick / revert / merge / rebase with
	// files still to resolve. A field for the same reason as the flags
	// above: it gates the "Resolve conflicts…" menu row, whose enabled()
	// runs on every menu draw. See gitconflict.go.
	gitConflicted map[string]bool
	// gitConflictMarkerSizes is the same snapshot's non-default
	// `conflict-marker-size` per unmerged file (absolute path → length).
	// Pushed onto open tabs by applyConflictMarkerSizes and read by the
	// disk scans (conflictMarkerSizeFor); see N-050 in conflictview.go.
	gitConflictMarkerSizes map[string]int

	// gitOp / gitDir mirror the snapshot's in-progress operation
	// ("cherry-pick", "merge", …, "" for none) and absolute git dir. Read
	// by the status bar's ⚠ segment on every draw and by the Conflicts
	// panel's header, so both must be field reads (conflictpanel.go).
	gitOp  string
	gitDir string

	// gitUpstream / gitAhead / gitBehind / gitHasRemote mirror the
	// tracking half of the same snapshot: HEAD's upstream in short form
	// ("origin/main"), the commit distance either way, and whether the
	// repo has any remote at all. Fields for the same fork-free reason
	// as the flags above — the status bar's push indicator is rebuilt on
	// every draw and the Push row's enabled() runs on every menu draw.
	// See gitpush.go.
	gitUpstream  string
	gitAhead     int
	gitBehind    int
	gitHasRemote bool

	// fileDiffs holds the latest parsed `git diff -U0` hunks per open
	// file path, feeding the gutter marks and hunk navigation. Written
	// only from the main loop (handleGitDiff); nil until the first
	// diff lands, and nil-map reads are safe, so no eager init needed.
	fileDiffs map[string][]diffHunk
	// fileDiffsRev records, per path, the buffer EditRev for which
	// fileDiffs[path] was made exact by ced's own hunk revert
	// (hunkview.go dropRevertedHunk) rather than by a disk diff. Lets a
	// second revert trust the shifted hunks on a buffer the first one
	// dirtied; handleGitDiff clears it, since a fresh diff is disk again.
	fileDiffsRev map[string]int
	// fileDiffStamps records, per path, the file's and the index's disk
	// version that fileDiffs[path] was computed against, so the 10s tick
	// can skip a `git diff` whose answer cannot have changed
	// (gitdiff.go's diffStamp). Absent = unknown, diff again.
	fileDiffStamps map[string]diffStamp

	// The blame layer (gitblame.go). blameOn is the toggle; fileBlames
	// holds the finished annotations per path; blameSeq is the
	// per-path request generation that drops an answer overtaken by a
	// newer one; blameTimer is the settle debounce that re-blames a
	// buffer after the typing stops, and blameAsks what each file on
	// screen was last looked at for. All written from the main loop only.
	blameOn bool
	// blameBands picks the column's look: true = dated bands (the
	// default via userconfig), false = compact. See gitblame.go.
	blameBands bool
	fileBlames map[string]*fileBlame
	blameSeq   map[string]int
	// blameLanded is, per path, the seq whose FULL pass has been handled
	// — what lets a two-pass request's window answer, arriving late, see
	// that it was overtaken by its own full answer (handleGitBlame).
	blameLanded map[string]int
	// blameWins is, per path, the window side of a first blame still
	// waiting on its full pass (N-143, gitblame.go decision 5): the
	// snapshot windows blame, the ranges asked, the delay timer.
	blameWins  map[string]*blameWindowJob
	blameTimer *time.Timer
	blameAsks  map[string]blameAsk
	// blamePending is a "Blame this line…" asked before any blame for
	// that file existed — answered when the load lands.
	blamePending *blamePendingReveal

	// gitPanel is the collapsible bottom review panel (changed files +
	// selected file's diff vs HEAD). Mutated only on the main loop;
	// diff fetches post gitPanelDiffEvents. See gitpanel.go.
	gitPanel gitPanelState

	// compare is the diff viewer — the active buffer against another
	// file, its own saved copy, or pasted text — and the fourth
	// occupant of the single-occupancy bottom strip. See compare.go.
	compare compareState

	// gitLog is the commit-history browser sharing the same bottom
	// strip (the two swap, never stack). Mutated only on the main loop;
	// detail fetches post gitLogShowEvents. See gitlog.go.
	gitLog gitLogState

	// diffSplit / diffIgnoreWS are the diff panes' two shared switches
	// (diffview.go): side by side (persisted as "diffview") and
	// whitespace-blind (session only). lastDiffSurf is the pane the user
	// last touched — the one the ≡ Next/Previous change rows step.
	diffSplit    bool
	diffIgnoreWS bool
	lastDiffSurf diffSurface

	// diffEdit is in-place editing of a diff pane — the compare panel or
	// the git panel's diff, IntelliJ's editable diff: the live session
	// (one at a time, there being one keyboard) and the git panel's
	// pending start. See diffedit.go and diffeditgit.go.
	diffEdit diffEditState

	// term is the embedded grsh terminal panel. It shares the bottom
	// strip with the git panel (exactly one may be open) and is the
	// only surface besides modals that takes the keyboard — via its
	// focused flag, not the modal slot. Mutated only on the main loop;
	// Evals run on goroutines and post term*Events. See terminal.go.
	term termPanelState

	// lsp holds the language-server integration state: the connection,
	// per-document sync bookkeeping, and diagnostics. Mutated only on
	// the main loop; background work posts lsp*Events. See lsp.go.
	lsp lspState

	// completion is the LSP completion popup (completion.go). It rides
	// the same connection lspState owns but keeps its own state because
	// it is the one code-intelligence surface that PERSISTS across
	// keystrokes — a list the user types into rather than a fact shown
	// once. Deliberately not a modal; see that file's header.
	completion completionState

	// hoverDwell is the mouse-dwell hover tooltip (hoverdwell.go): the
	// pointer's half of the hover verb, ambient where the keyboard's
	// half is modal. Armed at Tier 1 only; see that file's header.
	hoverDwell hoverDwellState

	// commitReceipt is the transient panel naming the hash and message
	// of the commit that just landed (gitcommitreceipt.go). Passive
	// chrome like the dwell tooltip — it never takes the modal slot,
	// and any keystroke dismisses it without being consumed.
	commitReceipt commitReceiptState

	// lastPush is the most recent successful push's output, kept so
	// ≡ Git "Show last push output" can reopen its receipt — and the PR
	// link in it — after the passive panel has gone (gitpushreceipt.go).
	lastPush lastPushState

	// copilot holds the GitHub Copilot sidecar state: the
	// copilot-language-server connection and the sign-in machinery.
	// Mutated only on the main loop; background work posts
	// copilot*Events. See copilot.go.
	copilot copilotState

	// chat is the Copilot chat panel (ACP agent + transcript + left
	// strip). Rides the copilot enable toggle but runs its own process
	// in --acp mode. Mutated only on the main loop; the agent posts
	// chat*Events. See copilot_chat.go.
	chat chatState

	// mcp is the Model Context Protocol integration: the inventory read
	// from mcp.json, ced's own connections to those servers, and the
	// declaration handed to the chat agent. Mutated only on the main
	// loop; connects and tool calls post mcp*Events. See mcp.go.
	mcp mcpState

	// skills is the agent-skill inventory scanned from the three standard
	// skills directories. Read-only data: picking a skill attaches its
	// SKILL.md to the next chat turn, and nothing in it is ever executed.
	// See skills.go.
	skills skillsState

	// nav is the app-wide file-navigation history (Go back / Go
	// forward). Recorded centrally in openFile and tabBarClick so every
	// navigation surface — tree, tabs, finder, go-to-definition — feeds
	// the same trail. See nav.go.
	nav navState

	// wsGroup is the single "undo the last multi-file edit" slot — the one
	// thing in this editor that sits ABOVE the per-tab undo stacks. A
	// server-authored workspace edit (rename, a code action) rewrites
	// several files at once, so plain undo in any of them claims the whole
	// group rather than leaving the refactor half applied. nil means no
	// such edit is pending. See workspaceedit.go.
	wsGroup *wsEditGroup

	// plugins is the declarative plugin inventory read from
	// ~/.config/ced/plugins, plus the decorations its providers have
	// painted. Nothing in it runs until a file opens, a file saves, or
	// the user picks a row — see plugins.go for the house rules,
	// plugincmd.go and plugindeco.go for the two execution paths.
	plugins pluginState

	// validate holds ced's own syntax findings for the data formats it
	// parses in-process (JSON today). Unlike every other diagnostic
	// producer in this editor it needs no server, no binary and no
	// project config, so it is the one that works on a bare machine —
	// see validate.go for the house rules.
	validate validateState

	// customActions is the list of user-configured shell-out actions
	// loaded from ~/.config/ced/actions.json at startup. When
	// non-empty they prepend a new group to the action menu — see
	// menuLayout. nil / empty when the user hasn't configured any.
	customActions []customactions.Action

	// finder owns the project-wide file-search index and its
	// background-build goroutine ("Esc p" or ≡ → Find file). The
	// transient UI state of an open finder lives in finderModal.
	finder *finder.Finder
	// finderBuiltAt is when the finder index was last (re)built, and
	// finderStatusSig the git file-set fingerprint it reflects — the
	// refresh tick's two reasons to rebuild (finder.go, N-140).
	finderBuiltAt   time.Time
	finderStatusSig string

	// sessionStore is the workspace state read from state.json: the
	// recent-folders queue and, per folder, the tabs it had open. Held
	// as a live value so the recent list can be pruned and re-saved
	// without a re-read; written at startup, on a prune, and on Close.
	// See folder.go.
	sessionStore *session.Store

	// history is this repository's navigation history — the folders used
	// in it and the recent-file ring — kept in <root>/.ced/history.bytdb.
	// Loaded on first use, written on Close; read it through
	// repoHistory(). See recentlocations.go.
	history *history.History
	// historyProbed / historyNoSave hold the answer to "will this
	// session's history reach disk?" (history.WriteProblem), asked once
	// on first need and HELD for the ≡ Nav labels — the only write is on
	// Close, too late to say anything. See historyWriteProblem.
	historyProbed bool
	historyNoSave error

	// sessionEnabled is the "session" config preference: whether opening
	// a folder reopens its tabs. Folders are recorded either way — the
	// recent list is a separate feature reading the same file.
	sessionEnabled bool

	// recentFiles is the live MRU ring for THIS folder, most recent
	// first: every file made active since the editor opened, seeded from
	// the store at startup and written back into it on Close. Held on the
	// App rather than read out of sessionStore on demand because it is
	// touched on every tab switch and pruned in place, and the store
	// hands its entries out by value. See recentfiles.go.
	recentFiles []string

	// remote is the `ced --remote` / `ced --wait` listener: the socket
	// another ced hands a file to, plus the clients blocked waiting for
	// a tab to close. See remote.go.
	remote remoteState

	// cats is the host-multiplexer integration: the capability probe, the
	// control-socket client (nil below Tier 1), the event stream, and the
	// hook reporter that lets the editor page the user through cats'
	// notification story. The zero value is Tier 0 — an editor in any
	// other terminal — so nothing here needs an "enabled" flag. See
	// cats_glue.go and internal/cats.
	cats catsState

	// hostIdentWrite emits an escape sequence on the tty, identifying
	// this editor to the hosting terminal/mux (OSC 7 cwd + OSC 2 title
	// — see hostident.go). nil disables the feature entirely: New()
	// installs the real /dev/tty writer, tests leave it nil or install
	// a capture. The three lastIdent* fields plus identSent are the
	// change key that keeps the after-event check allocation-free.
	hostIdentWrite  func(string) error
	lastIdentPath   string
	lastIdentDirty  bool
	lastIdentHasTab bool
	identSent       bool

	// nextRoot is the folder the user asked to switch to. Setting it
	// alongside quit asks the process to tear this App down and build a
	// fresh one rooted there; main reads it via NextRoot after Run
	// returns. A root switch is a restart because everything derived
	// from rootDir would otherwise have to be re-derived by hand — see
	// the header comment in folder.go.
	nextRoot string

	// sessionTabs is the tab list as last written to state.json, so the
	// after-event check can record the session the moment a tab opens or
	// closes rather than only at Close. See folder.go's sessionAfterEvent.
	sessionTabs sessionTabsState

	// crash is the crash-safety bookkeeping: the goroutine-panic handler,
	// the SIGHUP/SIGTERM watcher, the once-only rescue, and the note
	// printed after Fini. See crashsafety.go.
	crash crashState

	quit bool
}

// New initialises the screen and mouse, builds the file tree at rootDir,
// and returns an App ready to Run.
func New(rootDir string) (*App, error) {
	// Anchor the workspace to an absolute path up front. Everything
	// derived from rootDir inherits it — tree node paths, tab paths,
	// git invocations — and two subsystems break outright on relative
	// paths: the LSP layer (a rootUri/didOpen built from "." is a
	// malformed file:// URI, and gopls then publishes diagnostics
	// keyed by absolute paths that never match the relative tab
	// paths), and anything that outlives a cwd change (the embedded
	// grsh terminal's `cd` chdirs the whole process by design).
	if abs, err := filepath.Abs(rootDir); err == nil {
		rootDir = abs
	}
	term, err := newTerminal()
	if err != nil {
		return nil, err
	}
	// Drawing goes through a back buffer, so that a frame sends the cells
	// that changed and not the whole screen. See framescreen.go.
	scr := newFrameScreen(term)
	if err := scr.Init(); err != nil {
		return nil, err
	}
	scr.EnableMouse(tcell.MouseButtonEvents | tcell.MouseDragEvents | tcell.MouseMotionEvents)
	// Bracketed paste: the terminal wraps a paste in start/end markers so
	// the editor can insert the content verbatim instead of replaying it
	// as keystrokes (which would rewrite pasted tabs to IndentUnit and run
	// each rune through the leader table). See textpaste.go. Terminals
	// that don't support it simply ignore the enable sequence — the paste
	// then arrives as raw keys, the same as before, so it degrades safely.
	scr.EnablePaste()
	// Focus reporting: the terminal tells us when the user leaves the
	// window, which is when a pending auto-save should be flushed rather
	// than left sitting on a countdown (autosave.go). Best-effort by
	// construction — tcell only emits CSI ?1004h on a mouse-capable /
	// XTerm-like terminal, macOS Terminal.app never reports focus at all,
	// and tmux needs `focus-events on`. A terminal that doesn't answer
	// simply never sends the event and the idle timer stays the only
	// path, which is exactly why the flush must never BE the only path.
	// No DisableFocus in Close: Fini restores the terminal's modes, the
	// same reason EnablePaste has no counterpart there.
	scr.EnableFocus()

	th := theme.Default()
	scr.SetStyle(tcell.StyleDefault.Background(th.BG).Foreground(th.Text))
	scr.Clear()

	tree, err := filetree.New(rootDir)
	if err != nil {
		scr.Fini()
		return nil, err
	}

	a := &App{
		screen:         scr,
		theme:          th,
		rootDir:        rootDir,
		tree:           tree,
		hoveredMenuRow: -1,
		sidebarShown:   true,
		sidebarWidth:   defaultSidebarWidth,
		// The real editor takes git snapshots off the main loop
		// (gitsnapshot.go); a directly built App keeps them inline.
		// Set here, before the startup refresh below, so even the
		// first snapshot doesn't hold up the first frame.
		gitSnap: gitSnapState{async: true},
		// Copy and Paste of files reach outside this process.
		sharedClip: sharedClipState{on: true},
	}
	// Crash safety first, before anything below can start a goroutine
	// (git status, the finder index, the tree tick): a goroutine's panic
	// needs a handler to hand it to, and a SIGTERM during a slow startup
	// must still restore the terminal. The deferred recover covers New
	// itself — a panic while restoring the session would otherwise leave
	// the terminal in raw mode on the alternate screen. See
	// crashsafety.go.
	a.installCrashSafety()
	defer a.recoverRun()
	a.initPictures(scr)
	a.setActiveFolder(tree.Root.Path)
	a.loadUserConfig()
	// Record the visit before anything else can fail: this is what makes
	// `ced --last` and the recent-folders list correct even for a run
	// that ends in a crash. The tab list is written at Close; being HERE
	// at all is written now. See folder.go.
	a.loadSessionStore()
	// The MCP inventory is read at startup but nothing is SPAWNED here:
	// the chat agent needs the declaration at its own start, and ced's
	// own connections wait for a deliberate ≡ action. See mcp.go.
	a.loadMCPConfig()
	// Skills are three directory scans of small markdown files — cheap
	// enough to do eagerly so the ≡ row can carry a count, and (like the
	// MCP inventory) nothing is spawned, connected, or run by reading it.
	a.loadSkills()
	a.refreshGitStatus()
	a.loadCustomActions()
	// Plugin manifests are read at startup, but — like the MCP
	// inventory — nothing in them is RUN here. The first command fires
	// when a file opens, a file saves, or the user picks a row. See
	// plugins.go.
	a.loadPlugins()
	// Seed the fold default AFTER custom actions load so the synthetic
	// "Custom" section is folded too. Every section starts contracted; the
	// pinned command palette and the expand-all button keep everything one
	// click away.
	a.seedMenuFoldDefault()
	a.welcomeIfQuiet()
	a.startTreeRefresh()
	// Bind the remote-open socket before any file is opened, so a
	// `ced --wait` racing this startup finds a listener rather than
	// falling back to a second editor. Nothing is spawned and nothing
	// connects out — see remote.go for the silent-degradation contract.
	a.startRemote()
	// Start the Copilot sidecar eagerly (async, no-op when disabled or
	// not installed) rather than on first file open: its only phase-1
	// job is auth state, and knowing it at startup makes the ≡ labels
	// and Sign in flow honest from the first click.
	a.copilotEnsureStarted()
	// Reopen the tabs this folder had last time (folder.go). After the
	// integrations are up so restored tabs get the same didOpen / hook
	// treatment a clicked one would, and BEFORE main opens any file
	// named on the command line — an explicit `ced foo.go` must end up
	// on foo.go, not on whatever tab was active a week ago.
	// Park the project's bookmarks first, so every tab restoreSession
	// (or main's command-line open) creates is handed its own by wireTab.
	a.loadBookmarks()
	a.restoreSession()
	// From here on the tab list is written whenever a tab opens or closes
	// (folder.go). Armed only now, so the restore above doesn't rewrite
	// state.json once per tab — or, if it panicked half-way, with half.
	a.armSessionTabs()
	// Identify ourselves to the hosting terminal (OSC 7 cwd + OSC 2
	// title — see hostident.go). After restoreSession so the first
	// title names the restored active file rather than flashing the
	// bare folder name for one frame.
	a.hostIdentInit()
	// And identify ourselves to the cats host, if we are in one: the env
	// sniff is free, the socket probe rides a goroutine, and everything
	// about this degrades to the Tier-0 editor you get in any other
	// terminal. Beside hostIdentInit because they are the same act at two
	// depths — the escape sequences say what file this is, the hook says
	// what the editor is doing about it. See cats_glue.go.
	a.catsInit()
	// Kick off the project file index in the background so that by
	// the time the user hits Esc-p (or ≡ → Find file) the modal can
	// open with results already in hand. On a 50k-file repo this
	// takes ~150ms; the user pays it once at startup instead of
	// when they're trying to navigate.
	a.finder = finder.New(rootDir)
	scr2 := a.screen
	a.finder.Rebuild(func() {
		postResult(scr2, &finderRebuiltEvent{when: time.Now()})
	})
	return a, nil
}

// loadCustomActions reads the user's actions.json (if any) and stores
// the parsed list on the App. Failures are surfaced as a status flash
// so a typo in the config file isn't silently swallowed, but they
// don't block startup — the editor still opens with no custom actions
// in the menu.
func (a *App) loadCustomActions() {
	path := customactions.DefaultPath()
	actions, err := customactions.Load(path)
	if err != nil {
		a.flash("custom actions: " + err.Error())
		return
	}
	a.customActions = actions
}

// loadUserConfig reads ~/.config/ced/config.json (if any),
// resolves the Nerd Fonts auto/on/off mode to a concrete bool via
// icons.Resolve, and stamps the result onto the file tree so the
// next render starts drawing glyphs (or doesn't). A malformed
// config flashes a status message but never blocks startup — the
// editor falls back to Defaults() and keeps going.
func (a *App) loadUserConfig() {
	cfg, err := userconfig.Load(userconfig.DefaultPath())
	if err != nil {
		a.flash("config: " + err.Error())
		// Held for the ≡ Open config.json row's label too (helpmenu.go,
		// N-135): a startup flash is easily missed under everything else
		// starting.
		a.configLoadErr = err.Error()
	} else {
		a.configLoadErr = ""
	}
	if a.tree != nil {
		a.tree.IconsEnabled = icons.Resolve(cfg.Icons)
		a.tree.ExecMarks = cfg.ExecMarks
	}
	a.treeAutoFit = cfg.TreeAutoFit
	a.autoSaveEnabled = cfg.AutoSave
	a.autoSaveDelay = cfg.AutoSaveDelay
	a.wordHLEnabled = cfg.WordHL
	a.inlayEnabled = cfg.InlayHints
	a.diagNoteOff = !cfg.DiagNote
	a.spell.on = cfg.SpellCheck
	a.applyWordHighlight() // no-op at startup; matters when the config is re-read
	a.findAllDockRight = cfg.FindAllDock == userconfig.FindAllDockRight
	a.blameBands = cfg.BlameStyle != userconfig.BlameStyleCompact
	a.diffSplit = cfg.DiffView == userconfig.DiffViewSplit
	a.copilot.enabled = cfg.Copilot
	a.copilot.suggest = cfg.Suggestions
	a.chat.modelPref = cfg.ChatModel
	// Resolve the persisted backend id through the registry — an
	// unknown id (newer/older ced) falls back to the default silently,
	// the same stale-preference rule as chatmodel.
	a.chat.agent = chatAgentByID(cfg.ChatAgent)
	a.chat.autoContext = cfg.ChatContext
	a.chat.writeEnabled = cfg.ChatWrite
	a.commitTrailer = cfg.CommitMsgTrailer
	a.plugins.enabled = cfg.Plugins
	a.sessionEnabled = cfg.Session
	a.remote.enabled = cfg.Remote
	a.terminalPref = cfg.Terminal
	a.underlineColor = resolveUnderlineColor(cfg.UnderlineColor, hostEnv)
	a.pics.how = pictureSupport(cfg.Images, hostEnv)
	a.cursorStyle = resolveCursorStyle(cfg.Cursor)
	// Themes last: loadThemes and applyThemeName both flash on failure,
	// and a color problem is the least urgent thing in this function —
	// letting it land last keeps a more important message visible.
	// persist=false: we're reading the preference, not restating it.
	a.loadThemes()
	// A named theme in the config is a CHOICE; an empty one is the absence
	// of a choice, which is what lets the cats host theme step in
	// (catstheme.go). Recorded before applying, since applyThemeName's own
	// persist path sets the same flag for the picker.
	a.themePinned = strings.TrimSpace(cfg.Theme) != ""
	a.applyThemeName(cfg.Theme, false)
}

// startTreeRefresh launches a goroutine that posts a treeRefreshEvent every
// treeRefreshInterval. The main event loop reacts by calling tree.Refresh,
// which keeps the sidebar in sync with on-disk changes from outside the
// editor (git, mv, another tmux pane, etc.).
func (a *App) startTreeRefresh() {
	a.startTreeRefreshEvery(treeRefreshInterval)
}

// startTreeRefreshEvery is startTreeRefresh at a chosen pace. The pace
// changes with focus — slower while the pane is unfocused (tickpace.go) —
// by stopping the goroutine and starting a new one, which also restarts
// the period from now. treeRefreshEvery records the running pace so a
// repeated focus report doesn't restart a tick that is already right.
func (a *App) startTreeRefreshEvery(every time.Duration) {
	a.treeRefreshStop = make(chan struct{})
	a.treeRefreshEvery = every
	stop := a.treeRefreshStop
	scr := a.screen
	go func() {
		defer crash.Recover()
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case t := <-ticker.C:
				_ = scr.PostEvent(&treeRefreshEvent{when: t})
			}
		}
	}()
}

// stopTreeRefresh signals the background tree-refresh goroutine to exit.
// Safe to call multiple times.
func (a *App) stopTreeRefresh() {
	if a.treeRefreshStop != nil {
		close(a.treeRefreshStop)
		a.treeRefreshStop = nil
	}
	a.treeRefreshEvery = 0
}

// Close releases the terminal back to the user. Always call this before exit.
func (a *App) Close() {
	// Capture the workspace before anything is torn down — Close runs on
	// both exits (a plain quit and a folder switch), so recording here
	// means neither path has to remember to. See folder.go.
	a.recordSession()
	// A find bar still open at exit holds a search the user ran; it joins
	// the history before the write below.
	a.rememberFindBar()
	// The repository's history is written on the same exit, for the same
	// reason (recentlocations.go). Its own file, so recordSession's early
	// return without a session store must not skip it.
	a.writeHistory()
	// Release any `ced --wait` client first: each one is a shell prompt
	// in another pane that will not come back until we say so, and a
	// folder switch runs this path too.
	a.stopRemote()
	a.stopTreeRefresh()
	a.stopAutoScroll()
	a.stopAutoSave()
	a.stopSyntaxSettle()
	a.stopCaretBlink()
	// A folder switch rebuilds the App, so a validate tick armed under
	// the old one must not be honoured by the new: stop the timer and
	// bump the seq the handler checks (validate.go).
	a.stopValidateTimer()
	a.validate.seq++
	a.lspShutdown()
	a.copilotShutdown()
	a.chatShutdown()
	a.mcpShutdown()
	// End every git READ still running (status, log, blame, ls-remote):
	// their answers have nowhere to land now, and in their own sessions a
	// hangup no longer ends them. Writes are left to finish — see
	// gitexec.go.
	endReadChildren()
	// The terminal panel's foreground job gets what closing a real
	// terminal gives it: a signal to stop (N-126c). Without it a
	// `go test ./...` or a dev server ran on, orphaned, writing into a
	// pipe nobody reads. SIGINT, the ⏹ button's first rung, not a kill:
	// Close can't wait to escalate, and a job that traps it to clean up
	// should get to.
	a.termInterruptAtClose()
	// Stop the cats event stream and hand the pane back before the tty
	// work below: the release is a socket write that must not race a
	// screen being finalized, and a pane still badged "ced" after ced
	// exited is a lie the host has no way to correct.
	a.catsClose()
	// Give the terminal its previous title back (the pop matching
	// hostIdentInit's push) while the tty is still ours.
	a.hostIdentClose()
	// Stop the reporting modes and swallow what the terminal already
	// said, BEFORE Fini: tcell writes the mouse-off sequences last and
	// returns, so a release or motion report still in flight would land
	// in the shell that gets the pane back. See ttydrain.go.
	// Pictures go first, so that an answer about one is swallowed as well.
	a.closePictures()
	a.drainPendingInput()
	if a.screen != nil {
		a.screen.Fini()
	}
	// After Fini, so it lands on the normal screen: where an unattended
	// exit (a signal, a dead terminal) put the edits it rescued.
	if a.crash.exitNote != "" {
		fmt.Fprintln(exitNoteOut, a.crash.exitNote)
	}
	// LAST — see teardownCrashSafety for why the signal handler outlives
	// the terminal restore.
	a.teardownCrashSafety()
}

// Run is the editor's main event loop. It blocks on PollEvent, dispatches
// each event, redraws, and exits when a.quit is set.
func (a *App) Run() error {
	// A panic anywhere in the loop — or one a goroutine handed over as a
	// crashEvent — rescues the dirty buffers and restores the terminal
	// before the process dies. See crashsafety.go.
	defer a.recoverRun()
	a.width, a.height = a.screen.Size()
	// A big file restored from the session is lexed off the loop; start
	// that now rather than on the first event, which may be a while.
	a.syntaxAfterEvent()
	a.draw()
	a.screen.Show()
	a.lastFrameAt = time.Now()

	for !a.quit {
		ev := a.screen.PollEvent()
		if ev == nil {
			break
		}
		a.handleEvent(ev)
		// A wheel/motion flood is painted once per burst, not once per
		// event — see inputburst.go for why and for what keeps it safe.
		if a.deferFrame(ev, time.Now()) {
			continue
		}
		a.draw()
		a.screen.Show()
		a.lastFrameAt = time.Now()
		// Render is where a keyboard scroll lands (EnsureVisible consumes
		// cursorMoved), so a PageDown's new viewport exists only now — the
		// after-event pass saw the old one. A slow first blame asks its
		// next window for what this frame shows (gitblame.go decision 5);
		// a map read when no blame is out.
		if a.blameOn {
			a.blameWindowFollow()
		}
	}
	return nil
}

// handleEvent routes a tcell event to its specific handler.
func (a *App) handleEvent(ev tcell.Event) {
	switch e := ev.(type) {
	case *tcell.EventResize:
		a.width, a.height = a.screen.Size()
		a.screen.Sync()
		// A dwell tooltip describes the cell under the pointer, and a
		// resize moved what is in that cell — so it is now a claim about
		// the wrong symbol. Dismiss rather than reposition.
		a.closeHoverDwell()
		a.closeDiagTip()
		a.closeHunkTip()
		a.closeButtonTip()
	case *tcell.EventKey:
		// An Esc that came with a mouse report behind it (esctty.go).
		if e = settleEscMark(e); e == nil {
			return
		}
		// Any key means the user is at the keyboard and has seen the
		// stop that put the Conflicts panel up (conflictpanel.go).
		a.conflictPanel.unseen = ""
		// …and that it has focus, whatever the last focus report said
		// (tickpace.go). Before handleKey, so a refresh it triggers lands
		// before the key edits a buffer.
		a.noteUserPresent()
		a.handleKey(e)
	case *tcell.EventPaste:
		a.handlePaste(e)
	case *tcell.EventMouse:
		if e.Buttons()&(tcell.Button1|tcell.Button2|tcell.Button3) != 0 {
			a.conflictPanel.unseen = "" // a click, not a pointer drifting by
			a.noteUserPresent()
		}
		a.handleMouse(e)
	case *tcell.EventFocus:
		// Read only Focused. tcell's NewEventFocus leaves the embedded
		// *EventTime nil (unlike the key and mouse constructors), so
		// calling When() on one of these panics.
		a.autoSaveOnFocusChange(e.Focused)
		// The refresh tick follows focus too (tickpace.go): a slower
		// pace while the pane is unfocused, an immediate refresh and
		// the normal pace on return.
		a.treeRefreshOnFocusChange(e.Focused)
		a.repaintOnFocusIn(e.Focused)
	case *autoScrollEvent:
		a.handleAutoScroll()
	case *autoSaveEvent:
		a.handleAutoSave()
	case *crashEvent:
		a.handleCrashEvent(e)
	case *signalQuitEvent:
		a.handleSignalQuit(e)
	case *tcell.EventError:
		a.handleTTYError(e)
	case *syntaxSettleEvent:
		a.handleSyntaxSettle()
	case *syntaxLexedEvent:
		a.handleSyntaxLexed(e)
	case *gitLogLoadedEvent:
		a.handleGitLogLoaded(e)
	case *conflictLoadedEvent:
		a.handleConflictLoaded(e)
	case *projectSearchEvent:
		a.handleProjectSearch(e)
	case *recipeScanEvent:
		a.handleRecipeScan(e)
	case *bookSearchEvent:
		a.handleBookSearch(e)
	case *treeRefreshEvent:
		a.refreshTreeNow()
	case *gitStatusEvent:
		a.handleGitStatus(e)
	case *remoteOpenEvent:
		a.handleRemoteOpen(e)
	case *caretBlinkEvent:
		a.handleCaretBlink()
	case *whichKeyEvent:
		a.handleWhichKeyTick(e)
	case *hoverDwellEvent:
		a.handleHoverDwellTick(e)
	case *overflowTipEvent:
		a.handleOverflowTipTick(e)
	case *buttonTipEvent:
		a.handleButtonTipTick(e)
	case *diagTipEvent:
		a.handleDiagTipTick(e)
	case *hunkTipEvent:
		a.handleHunkTipTick(e)
	case *hunkTipLeaveEvent:
		a.handleHunkTipLeaveTick(e)
	case *gitDiffEvent:
		a.handleGitDiff(e)
	case *gitBlameEvent:
		a.handleGitBlame(e)
	case *blameTickEvent:
		a.handleBlameTick()
	case *blameWindowDueEvent:
		// Nothing to do here: the wake-up exists so the after-event
		// pass runs blameWindowFollow, which starts the window.
	case *customActionDoneEvent:
		a.handleCustomActionDone(e)
	case *pluginCmdDoneEvent:
		a.handlePluginCmdDone(e)
	case *pluginHookDoneEvent:
		a.handlePluginHookDone(e)
	case *pluginDecoEvent:
		a.handlePluginDeco(e)
	case *pluginEditEvent:
		a.handlePluginEditTick(e)
	case *validateEvent:
		a.handleValidateTick(e)
	case *pictureSentEvent:
		a.handlePictureSent(e)
	case *pictureReplyEvent:
		a.handlePictureReply(e)
	case *spellDictEvent:
		a.handleSpellDict(e)
	case *zipDoneEvent:
		a.handleZipDone(e)
	case *gonotesDoneEvent:
		a.handleGonotesDone(e)
	case *fileClipWrittenEvent:
		a.handleFileClipWritten(e)
	case *fileClipReadEvent:
		a.handleFileClipRead(e)
	case *pasteDoneEvent:
		a.handlePasteDone(e)
	case *moveCopiedEvent:
		a.handleMoveCopied(e)
	case *moveDoneEvent:
		a.handleMoveDone(e)
	case *extractDoneEvent:
		a.handleExtractDone(e)
	case *trashDoneEvent:
		a.handleTrashDone(e)
	case *gitCmdDoneEvent:
		a.handleGitCmdDone(e)
	case *gitStatusReportEvent:
		a.handleGitStatusReport(e)
	case *gitPanelDiffEvent:
		a.landGitPanelDiff(e)
	case *diffEditHeadEvent:
		a.handleDiffEditHead(e)
	case *gitLogShowEvent:
		a.landGitLogDetail(e)
	case *gitLogFilterTickEvent:
		a.handleGitLogFilterTick(e)
	case *gitLogFilterEvent:
		a.handleGitLogFilterResult(e)
	case *gitCommitDiffEvent:
		a.handleGitCommitDiff(e)
	case *gitCommitReceiptEvent:
		a.handleGitCommitReceipt(e)
	case *commitReceiptExpireEvent:
		a.handleCommitReceiptExpire(e)
	case *focusNoteExpireEvent:
		// Nothing to do: the frame drawn after it is what it was for.
	case *paletteCopiedExpireEvent:
		a.handlePaletteCopiedExpire(e)
	case *gitPushRefsEvent:
		a.handleGitPushRefs(e)
	case *cherryPickLoadEvent:
		a.handleCherryPickLoad(e)
	case *cherryPickDiffEvent:
		a.handleCherryPickDiff(e)
	case *termOutputEvent:
		a.handleTermOutput()
	case *termDoneEvent:
		a.handleTermDone(e)
	case *formatDoneEvent:
		a.handleFormatDone(e)
	case *finderRebuiltEvent:
		// The background indexer just finished. Re-run the visible
		// query so "Indexing…" gives way to real results without
		// the user having to type or wait for the next keystroke.
		// The command palette no longer lists files, so it has nothing
		// to re-collect here.
		if m, ok := a.modal.(*finderModal); ok {
			m.refresh(a)
		}
		// A rebuilt index is how a file CREATED on disk first becomes
		// visible; tell the language servers that watch it (lspwatch.go).
		a.lspWatchScan()
	case *lspWatchScannedEvent:
		a.handleLSPWatchScanned(e)
	case *lspReadyEvent:
		a.handleLSPReady(e)
	case *lspExitEvent:
		a.handleLSPExit(e)
	case *lspDiagsEvent:
		a.handleLSPDiags(e)
	case *lspSyncEvent:
		a.handleLSPSync(e)
	case *lspDefinitionEvent:
		a.handleLSPDefinition(e)
	case *lspHoverEvent:
		a.handleLSPHover(e)
	case *lspSymbolsEvent:
		a.handleLSPSymbols(e)
	case *lspWorkspaceSymbolsEvent:
		a.handleLSPWorkspaceSymbols(e)
	case *lspInlayEvent:
		a.handleLSPInlay(e)
	case *lspHighlightEvent:
		a.handleLSPHighlight(e)
	case *lspServerNoteEvent:
		a.handleLSPServerNote(e)
	case *lspLocationsEvent:
		a.handleLSPLocations(e)
	case *lspReferencesEvent:
		a.handleLSPReferences(e)
	case *lspRenameEvent:
		a.handleLSPRename(e)
	case *lspCodeActionsEvent:
		a.handleLSPCodeActions(e)
	case *lspApplyEditEvent:
		a.handleLSPApplyEdit(e)
	case *lspCommandEvent:
		a.handleLSPCommand(e)
	case *lspSignatureEvent:
		a.handleLSPSignature(e)
	case *completionTickEvent:
		a.handleCompletionTick(e)
	case *lspCompletionEvent:
		a.handleLSPCompletion(e)
	case *lspCompletionResolveEvent:
		a.handleLSPCompletionResolve(e)
	case *copilotReadyEvent:
		a.handleCopilotReady(e)
	case *copilotExitEvent:
		a.handleCopilotExit()
	case *copilotStatusEvent:
		a.handleCopilotStatus(e)
	case *copilotSignInEvent:
		a.handleCopilotSignIn(e)
	case *copilotSignInDoneEvent:
		a.handleCopilotSignInDone(e)
	case *copilotSignOutDoneEvent:
		a.handleCopilotSignOutDone(e)
	case *copilotCompletionTickEvent:
		a.handleCopilotCompletionTick(e)
	case *copilotCompletionEvent:
		a.handleCopilotCompletion(e)
	case *chatReadyEvent:
		a.handleChatReady(e)
	case *chatExitEvent:
		a.handleChatExit(e)
	case *chatUpdateEvent:
		a.handleChatUpdate(e)
	case *chatTurnDoneEvent:
		a.handleChatTurnDone(e)
	case *chatPermRequestEvent:
		a.handleChatPermRequest(e)
	case *chatFSRequestEvent:
		a.handleChatFSRequest(e)
	case *chatModelSetEvent:
		a.handleChatModelSet(e)
	case *mcpReadyEvent:
		a.handleMCPReady(e)
	case *mcpFailedEvent:
		a.handleMCPFailed(e)
	case *mcpExitEvent:
		a.handleMCPExit(e)
	case *mcpToolResultEvent:
		a.handleMCPToolResult(e)
	case *catsEvent:
		a.handleCatsEvent(e)
	}
	// First after every dispatch: end an in-place diff edit the event
	// made impossible (its pane closed, its tab switched away, the
	// keyboard taken by another surface). First, because ending it may
	// flush the buffer to disk — which the hooks below then see as the
	// save it is. See diffedit.go.
	a.diffEditAfterEvent()
	// After every dispatch, let the LSP layer notice buffer edits and
	// (re-)arm its didChange debounce. Runs unconditionally because
	// edits arrive through many paths (keys, paste, modals, reloads on
	// the refresh tick) and this is a few integer compares when idle.
	// Before the hooks that save or record: a book's page has its width and
	// the reader's place is known (book.go).
	a.bookAfterEvent()
	a.lspAfterEvent()
	a.inlayAfterEvent()
	// And the completion popup: keep an open list honest against the
	// buffer that just moved (re-filter, or close if the caret left the
	// token), then decide whether the edit that just happened typed a
	// trigger character. See completion.go.
	a.completionAfterEvent()
	// The Copilot twin: drop a ghost the event invalidated and re-arm
	// the inline-completion debounce on fresh edits. See copilot_ghost.go.
	a.copilotAfterEvent()
	// Same trick for auto-save: any event that mutated a buffer
	// re-arms the idle countdown. See autosave.go.
	a.autoSaveAfterEvent()
	// And the session's tab list: an open or a close is written now, not
	// at Close, so an exit that never reaches Close still reopens the
	// right tabs. A slice compare when nothing changed. See folder.go.
	a.sessionAfterEvent()
	// And for syntax highlighting: an intra-line edit defers the re-lex,
	// so something has to wake the loop when the typing stops or the new
	// text would keep the old colors until the next unrelated event.
	// See syntax.go.
	a.syntaxAfterEvent()
	// And the undo cap: the first time a tab's history drops its oldest
	// step, say so once (undoTrimAfterEvent, N-136).
	a.undoTrimAfterEvent()
	// And for chat permissions: a queued session/request_permission
	// resurfaces as soon as the modal slot frees up. See
	// copilot_chat_perm.go.
	a.chatPermAfterEvent()
	// And plugins: an edit re-arms the debounce that re-runs whatever
	// linters and scanners the user hung on the "edit" event. Returns
	// immediately unless a plugin actually listens for it, so an editor
	// with no edit-triggered plugins never wakes on a timer. See
	// plugindeco.go.
	a.pluginsAfterEvent()
	// And ced's own syntax check: an edit re-arms the debounce that
	// re-parses the active file. Returns immediately unless that file is
	// a kind ced validates, so an editor full of Go never wakes on it.
	// See validate.go.
	a.validateAfterEvent()
	// And the struct-tag spell check's word list: loaded the first time a
	// Go tab is active with the check on, never before — most sessions
	// never open a struct, and the load gunzips ninety thousand words.
	// See spellcheck.go.
	a.spellAfterEvent()
	// And the secondary carets' blink: armed while they exist, disarmed
	// the moment they don't, so an idle single-caret editor never wakes
	// on a timer. See multicaret.go.
	a.caretBlinkAfterEvent()
	// And the host-identity title: the active tab can change through
	// many paths (clicks, leaders, remote opens, closes), so the title
	// is reconciled here instead of at each of them. See hostident.go.
	a.hostIdentAfterEvent()
	// And a deferred disk-conflict prompt: detection happens on a
	// background tick (or inside a blocked save) for whichever tab it
	// happens to, and the question is raised here — once that tab is
	// frontmost and the modal slot is free. See reconcile.go.
	a.conflictAfterEvent()
	// And the blame column: an edit moves the lines out from under the
	// annotations, so the settle timer re-blames the buffer once the
	// typing stops. Cheap to skip — one map read — while the layer is
	// off, which is most of the time. See gitblame.go.
	a.blameAfterEvent()
	// LAST: the cats host's picture of what this editor is doing — idle,
	// working, or blocked on a question the user didn't ask for. Last
	// because the two hooks above it can RAISE that question (a deferred
	// conflict, a queued agent permission), and a report taken before them
	// would describe the editor as idle in the same pass that blocked it.
	// Reported only on a transition, so the notification channel carries
	// events a human would describe rather than one per keystroke. See
	// cats_glue.go.
	a.catsAfterEvent()
}

// workspaceChanged re-syncs every subsystem that mirrors on-disk
// project state — the file tree (preserving expansion state), git
// status, and the finder index — after any mutation: create / rename /
// delete, a formatter-config install, or an external change. Call this
// instead of the individual refreshes; when each call site spelled out
// the trio by hand, forgetting one was an easy stale-UI bug (the
// formatter-install path really did miss the finder for a while).
//
// The git half is the ASYNC snapshot (gitsnapshot.go): the tree's dirty
// colours catch up a moment later, when the answer lands, instead of the
// loop waiting on git here.
func (a *App) workspaceChanged() {
	a.workspaceChangedGit(false)
}

// workspaceChangedGit is workspaceChanged with the choice of how the git
// snapshot is taken: gitInline=true takes it on the loop and applies it
// before returning (refreshGitStatusNow), for the one caller family that
// reads it straight after — a finished git command (refreshTreeAfterGit).
func (a *App) workspaceChangedGit(gitInline bool) {
	a.tree.Refresh()
	if gitInline {
		a.refreshGitStatusNow()
	} else {
		a.refreshGitStatus()
	}
	a.invalidateFinder()
}

// refreshTreeNow re-runs the same refresh pipeline the 10s timer
// fires: everything workspaceChanged covers, plus reconciling open
// tabs with disk (silent reload / dirty warning / DiskGone). Called
// from the periodic event and from runCustomAction's success path so
// a Copy-from-remote action's output is visible immediately instead
// of after the next tick. The git snapshot is async, as in
// workspaceChanged.
func (a *App) refreshTreeNow() {
	a.refreshTreePipeline(false)
}

// refreshTreeAfterGit is refreshTreeNow for the end of a git command
// ced ran (handleGitCmdDone, the conflict stop hook): the git snapshot
// is taken INLINE, because what runs next — the command's onOK hook,
// showConflictStop — reads gitOp, the conflict set and the upstream to
// decide what to say ("Cherry-pick finished", raise the Conflicts panel,
// offer a push). An async snapshot would hand those hooks the state from
// BEFORE the command. The cost is two git forks after a command the
// user already waited for (gitsnapshot.go's header has the trade).
func (a *App) refreshTreeAfterGit() {
	a.refreshTreePipeline(true)
}

// refreshTreePipeline is the body of refreshTreeNow / refreshTreeAfterGit.
//
// The two differ in the finder too: after a git command ced ran, the
// index is rebuilt outright (a checkout moves files); on the tick and
// its relatives it is rebuilt only when something may have changed
// (finderTickRebuild, N-140).
func (a *App) refreshTreePipeline(gitInline bool) {
	if gitInline {
		a.workspaceChangedGit(true)
	} else {
		changed := a.tree.Refresh()
		a.refreshGitStatus()
		a.finderTickRebuild(changed)
	}
	a.bookRefresh()
	a.picturesRefresh()
	a.reconcileOpenTabsWithDisk()
	a.requestOpenTabDiffs()
	// Files rewritten or deleted behind a language server's back (a
	// checkout in another pane) are reported on the same beat; created
	// ones follow the finder rebuild (lspwatch.go).
	a.lspWatchScan()
}

// handleCustomActionDone surfaces the result of an async custom-action
// run. Success flashes a brief confirmation and forces a sidebar
// refresh so a freshly-pulled file appears in the file tree without
// waiting for the 10-second auto-refresh tick. Failure opens an info
// modal with the captured stderr — the prior 1-line flash truncated
// scp's actual diagnostics, which is exactly the case where the user
// most needs to read them.
func (a *App) handleCustomActionDone(e *customActionDoneEvent) {
	if e.err != nil {
		title := "Action failed: " + e.label
		body := splitErrorOutput(e.err, e.output)
		a.openInfo(title, body)
		return
	}
	a.flash(e.label + " — done")
	a.refreshTreeNow()
}

// splitErrorOutput formats the action's captured output for the info
// modal: an opening line summarising the exit error, then up to a
// handful of lines of trimmed stderr, with the actions.log path as
// the closing line so the user knows where to find the full record.
// Pulled out so handleCustomActionDone reads as the routing decision
// it really is.
func splitErrorOutput(runErr error, out []byte) []string {
	body := errorBodyLines(runErr, out, "… (truncated; see actions.log)")
	if logPath := customactions.LogPath(); logPath != "" {
		body = append(body, "", "Full output: "+logPath)
	}
	return body
}

// errorBodyLines is the shared core of failed-subprocess reporting: an
// opening line summarising the exit error, then up to a handful of
// lines of trimmed combined output, with truncNote appended when the
// output overflows the cap. Split from splitErrorOutput so the git
// command handler can reuse the shape without inheriting the
// custom-actions log-path footer (git runs aren't logged there).
func errorBodyLines(runErr error, out []byte, truncNote string) []string {
	const maxLines = 8
	const maxLineWidth = 78

	body := []string{strings.TrimSpace(runErr.Error())}
	captured := strings.TrimRight(string(out), "\n")
	if captured != "" {
		body = append(body, "")
		count := 0
		for _, ln := range strings.Split(captured, "\n") {
			ln = strings.TrimRight(ln, "\r")
			body = append(body, cells.Clip(ln, maxLineWidth))
			count++
			if count >= maxLines {
				body = append(body, truncNote)
				break
			}
		}
	}
	return body
}

// reconcileOpenTabsWithDisk moved to reconcile.go, where the disk /
// buffer conflict matrix, the save guard that shares its measurement,
// and the prompt that resolves both now live together.

// -----------------------------------------------------------------------------
// Layout helpers
// -----------------------------------------------------------------------------

// sidebarW is the effective width of the sidebar block (file tree +
// splitter): zero when hidden, a.sidebarWidth otherwise. Every layout
// helper and click router goes through this so toggling/resizing the
// panel reshapes the entire UI in one place.
func (a *App) sidebarW() int {
	if !a.sidebarShown {
		return 0
	}
	return a.sidebarWidth
}

// treeOnRight reports whether the file tree currently lives on the
// RIGHT edge. It used to be a LAYOUT RULE — the tree was flipped across
// the window whenever the chat or a left-docked terminal wanted the left
// edge, because there was no other way to have two vertical panels. Now
// it is just a question about where the user put the Project tool, and
// the answer is read only by surfaces that genuinely care which side of
// the editor the tree sits on.
func (a *App) treeOnRight() bool {
	return a.toolDock(toolProject) == dockRight
}

// leftBlockW is how many columns the window's left edge consumes in
// total: the tool stripe (when that edge has tools and stripes are on)
// plus whichever tool is showing there, splitter included. The tab bar,
// editor, find bar, and bottom dock all start to the right of this.
func (a *App) leftBlockW() int {
	return a.dockCols(dockLeft)
}

// rightBlockW mirrors leftBlockW for the right edge.
func (a *App) rightBlockW() int {
	return a.dockCols(dockRight)
}

// sidebarRect returns the file tree's render rectangle, or a zero rect
// when the tree is hidden. It is now a thin read of the tool layout, so
// the tree lands wherever the user docked it — including the BOTTOM
// edge, which the column-based helpers this replaced could not express.
//
// It is the BODY rect, not the whole dock: a bottom-docked tree wears
// the generic header rule (toolheader.go), and everything that reads
// this — the render, hit-testing, the marks, the overflow markers —
// wants the rows the tree actually draws into.
func (a *App) sidebarRect() (x, y, w, h int) {
	return a.toolBodyRect(toolProject)
}

// splitterX returns the x coordinate of the resize seam beside the file
// tree, or -1 when the tree is hidden or docked somewhere that has no
// vertical seam (the bottom edge, whose panels resize by their header
// rule instead).
func (a *App) splitterX() int {
	side := a.toolDock(toolProject)
	if !dockIsVertical(side) || !a.sidebarShown {
		return -1
	}
	return a.toolSplitterX(side)
}

// inSidebarBlock reports whether column x falls inside the file tree's
// block (tree + splitter) while it is docked to a vertical edge. It is
// kept as a COLUMN test because that is what its callers ask — "did this
// press land on the side of the window the tree owns" — and it answers
// false outright for a bottom-docked tree, whose callers want
// sidebarContains instead.
func (a *App) inSidebarBlock(x int) bool {
	dx := a.splitterX()
	if dx < 0 {
		return false
	}
	if a.treeOnRight() {
		return x >= dx
	}
	return x <= dx
}

// sidebarContains is inSidebarBlock's rect-shaped twin: whether (x, y)
// lands on the drawn tree, on whichever edge it is docked. Click routing
// goes through this so a bottom-docked tree is reachable at all; the
// column test above survives for the handful of callers that really are
// asking about a vertical band (the seam's grab zone, drag auto-scroll).
func (a *App) sidebarContains(x, y int) bool {
	sx, sy, sw, sh := a.sidebarRect()
	return sw > 0 && x >= sx && x < sx+sw && y >= sy && y < sy+sh
}

// resizeSidebar applies the user's desired sidebar width while clamping it
// to a sensible range — the file tree stays wide enough to read names and
// the editor keeps at least minEditorAfterDrag columns (after whatever a
// left-docked terminal strip already claimed). Tiny windows that can't
// satisfy both fall back to the minimum and let the editor shrink.
func (a *App) resizeSidebar(target int) {
	// The clamp is the tool layer's — one band, stated once, for every
	// tool on every edge (see clampToolWidth): the tree's own floor,
	// what the OTHER vertical edge already spends, and the editor's
	// reserve beside it. Both numbers are then written, because
	// sidebarWidth is the tree's live width (auto-fit re-derives it every
	// frame) and the layout's copy is what gets remembered per project.
	w := a.clampToolWidth(toolProject, target)
	a.sidebarWidth = w
	a.setToolWidth(toolProject, w)
}

// tabBarRect returns the tab bar's screen rectangle (one row tall),
// spanning the editor column band between the docked blocks. No rows tall
// in focus mode, when there is none (focusmode.go).
func (a *App) tabBarRect() (x, y, w, h int) {
	lw := a.leftBlockW()
	return lw, 0, a.width - lw - a.rightBlockW(), a.tabBarRows()
}

// editorBandRows is how many rows the editor body gets from the window
// once the pinned strips below it have taken theirs. When the find bar
// is open, one row comes out of the bottom — the bar is pinned directly
// above the status bar. The git panel takes its rows out of the bottom
// too, stacking above the find bar; a bottom-docked terminal does the
// same, while a left-docked one costs columns instead (via leftBlockW).
//
// Split out from editorRect for one reason: the resizable panels clamp
// their own heights against "what would the editor have left?", and so
// does the Find-all popup — none of them can ask editorRect, which
// already subtracts them.
func (a *App) editorBandRows() int {
	// One subtraction per pinned strip, in the order they stack up from
	// the status bar: the tool stripe, the find bar, and whichever tool
	// the bottom edge is showing. The five per-panel branches this
	// replaced were the same sum written five times, and each one had to
	// remember that a left-docked terminal costs columns instead.
	return a.bodyBottom() - a.tabBarRows() - a.findBarRows() - a.dockRows()
}

// editorBandCols is the editor body's column band before the Find-all
// list (the only surface that can take columns from inside it) claims
// any — the horizontal twin of editorBandRows, and it exists for the
// same reason: the claimant can't ask editorRect, which already
// subtracts it.
func (a *App) editorBandCols() int {
	return a.width - a.leftBlockW() - a.rightBlockW()
}

// editorRect returns the screen rectangle of the editor body the user is
// working in: all of editorArea, or with two panes the one that has the
// keyboard (panes.go).
//
// Everything that positions itself inside the editor reads the x/y
// returned here, so neither the strips around it nor a pane beside it
// cost those call sites anything. What lies along the editor's EDGE (the
// Find-all list) asks editorArea.
func (a *App) editorRect() (x, y, w, h int) {
	x, y, w, h = a.paneRect(a.split.right)
	// A book's page has a footer under it (book.go).
	h -= a.bookFooterRows(h)
	return x, y, w, h
}

// statusRect returns the status bar's screen rectangle (full-width bottom
// row), no rows tall in focus mode.
func (a *App) statusRect() (x, y, w, h int) {
	y = a.bodyBottom()
	return 0, y, a.width, a.height - y
}

// editorSize returns just the (width, height) of the editor body. Used by
// keyboard handlers that need to compute page-up / page-down deltas.
func (a *App) editorSize() (int, int) {
	_, _, w, h := a.editorRect()
	return w, h
}

// menuButtonRect returns the on-screen rectangle of the ≡ icon in the tab
// bar, just right of the ✕ quit button (quitbutton.go). Click hit-tests in
// tabBarClick consult this directly. When the left block is absent both
// buttons shift left to fill the corner.
func (a *App) menuButtonRect() (x, y, w, h int) {
	return a.leftBlockW() + quitButtonWidth, 0, menuButtonWidth, a.tabBarRows()
}

// menuPinnedRows is the fixed header of the action modal — top border,
// title, the divider under it, the top zone (search box + expand/
// collapse-all) and ITS divider — that never scrolls. Scrolling content
// starts at this relY; the band on screen runs from my+menuPinnedRows to
// my+mh-2 (the row above the bottom border). The top zone joined the
// header when its first row became a search box (menuGeometry says why).
const menuPinnedRows = 6

// menuRowY maps a layout row (relY) to its screen row for a modal at my,
// mh tall, scrolled by scroll: rows in the pinned header sit at a fixed
// offset, the rest move with the scroll and are clipped to the band above
// the bottom border. ok is false for a row that isn't on screen. Pure, so
// drawMenu and menuItemIndexAt (through menuRelYAt) read ONE mapping
// without recomputing the layout per row.
func menuRowY(relY, my, mh, scroll int) (cy int, ok bool) {
	cy = my + relY
	if relY >= menuPinnedRows {
		cy -= scroll
		if cy < my+menuPinnedRows {
			return cy, false
		}
	}
	return cy, cy <= my+mh-2
}

// menuRelYAt is menuRowY's inverse: the layout row drawn on screen row y,
// or ok=false for the bottom border and anything outside the modal.
func menuRelYAt(y, my, mh, scroll int) (relY int, ok bool) {
	if y < my || y > my+mh-2 {
		return 0, false
	}
	if y < my+menuPinnedRows {
		return y - my, true
	}
	return y - my + scroll, true
}

// menuModalRect returns the on-screen rectangle of the action modal,
// centered in the window. Height is derived from the current layout
// so adding custom actions grows the modal automatically — but clamped
// to the window, with the overflow reachable by scrolling (see
// menuScrollOffset): the menu outgrew small terminals, and drawing rows
// off-screen made the bottom groups unreachable.
func (a *App) menuModalRect() (x, y, w, h int) {
	w = modalWidth
	_, _, h = a.menuLayout()
	if h > a.height {
		h = a.height
	}
	x = (a.width - w) / 2
	y = (a.height - h) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return
}

// menuMaxScroll is the largest useful menu scroll offset: the number of
// layout rows that don't fit the clamped modal. 0 when everything fits.
func (a *App) menuMaxScroll() int {
	_, _, layoutH := a.menuLayout()
	_, _, _, mh := a.menuModalRect()
	if max := layoutH - mh; max > 0 {
		return max
	}
	return 0
}

// menuScrollOffset is the effective scroll — the stored offset re-
// clamped against the current geometry. Draw, hit-testing, and the
// scroll mutators all read this single source so a stale menuScroll
// (window grew mid-menu) can never make them disagree.
func (a *App) menuScrollOffset() int {
	s := a.menuScroll
	if max := a.menuMaxScroll(); s > max {
		s = max
	}
	if s < 0 {
		s = 0
	}
	return s
}

// scrollMenu moves the menu's scroll offset by delta rows, clamped to
// the valid band. Wheel-driven; a no-op when the whole menu fits.
func (a *App) scrollMenu(delta int) {
	a.menuScroll = a.menuScrollOffset() + delta
	if a.menuScroll < 0 {
		a.menuScroll = 0
	}
	if max := a.menuMaxScroll(); a.menuScroll > max {
		a.menuScroll = max
	}
}

// menuItemIndexAt maps a screen position to the index of the menu item
// drawn there, honoring the scroll offset, or -1 for anything that
// isn't an item row (borders, title, dividers, outside the modal).
// The one geometry source for both hover tracking and click dispatch —
// if they computed the mapping separately, a scroll bug would make the
// highlight and the click disagree about which row is which.
func (a *App) menuItemIndexAt(x, y int) int {
	mx, my, mw, mh := a.menuModalRect()
	if x < mx || x >= mx+mw {
		return -1
	}
	relY, ok := menuRelYAt(y, my, mh, a.menuScrollOffset())
	if !ok {
		return -1
	}
	items, _, _ := a.menuLayout()
	for i, item := range items {
		if item.relY == relY {
			return i
		}
	}
	return -1
}

// menuEnsureHoveredVisible scrolls the menu just enough to bring the
// keyboard-selected row into the visible band. Called only when the
// selection itself moves (Down/Up), never from draw — the same
// selection-change-only rule as the editor's cursorMoved flag and the
// git panel's list, so wheel-scrolling away from the highlight doesn't
// snap back.
func (a *App) menuEnsureHoveredVisible() {
	items, _, _ := a.menuLayout()
	if a.hoveredMenuRow < 0 || a.hoveredMenuRow >= len(items) {
		return
	}
	relY := items[a.hoveredMenuRow].relY
	if relY < menuPinnedRows {
		// The top zone never scrolls, so it is on screen already; leave
		// the band where the user put it.
		return
	}
	_, _, _, mh := a.menuModalRect()
	scroll := a.menuScrollOffset()
	if relY-scroll < menuPinnedRows {
		scroll = relY - menuPinnedRows
	}
	if relY-scroll > mh-2 {
		scroll = relY - (mh - 2)
	}
	a.menuScroll = scroll
}

// -----------------------------------------------------------------------------
// Keyboard
// -----------------------------------------------------------------------------

// handleKey responds to keyboard events. There are intentionally no Ctrl-
// based shortcuts: every action lives behind the ≡ menu so the editor never
// fights the terminal (Ctrl-S/Q flow control) or a tmux/zellij prefix. The
// only "command" key is Esc, which closes the menu and acts as the leader
// for the hotkey table in leader.go (Esc s = Save, Esc u = Undo, etc.).
func (a *App) handleKey(ev *tcell.EventKey) {
	// While a bracketed paste is in flight the content arrives as key
	// events between the start/end markers. Divert them into the paste
	// buffer verbatim instead of interpreting them as shortcuts, leaders,
	// or IndentUnit-expanded tabs. See textpaste.go.
	if a.pasting {
		a.accumulatePaste(ev)
		return
	}
	// Typing dismisses the dwell tooltip and cancels any request behind
	// it: attention has moved to the keyboard, and a tooltip that popped
	// up mid-keystroke because the mouse happened to be resting on an
	// identifier is the exact behaviour that makes people turn hover off.
	// Non-consuming — the key then does what it always did.
	a.closeHoverDwell()
	a.closeDiagTip()
	a.closeHunkTip()
	a.closeButtonTip()
	// The commit receipt goes the same way and for the same reason: it
	// is chrome nobody asked for, so the first thing the user does next
	// takes it down — and, like the ghost text, it must never cost them
	// the keystroke that did it.
	a.closeCommitReceipt()
	// The active modal owns the keyboard while it's up. Each handler
	// understands Esc (cancel), Enter (submit / activate), and the keys
	// relevant to its layout (text editing for the prompt, arrow keys for
	// the context menu, etc.). The find bar isn't a modal — it's a
	// pinned strip — but it owns the keyboard the same way.
	//
	// The legacy spelling of Alt+Enter (ESC CR → Alt+Ctrl+'m') is
	// consumed UNREAD by the modal and by the two pinned-panel fields
	// below. They are dispatched ahead of the fold further down, so the
	// raw event used to reach their textField and type an "m" (N-152).
	// Not folded either: inside tmux a fast "Esc, Enter" is the same
	// bytes, and Enter would SUBMIT the dialog's default (the ✕ quit
	// confirm defaults to Yes). foldAltEnter, altchords.go, weighs the
	// options. The CSI-u spelling (KeyEnter+ModAlt) is unambiguous and
	// still goes through. The find bar is the one pre-fold surface that
	// folds instead, inside handleFindKey.
	if a.modal != nil {
		if !isLegacyAltEnter(ev) {
			a.modal.handleKey(a, ev)
		}
		return
	}
	if a.findOpen {
		a.handleFindKey(ev)
		return
	}
	// A focused field on the PINNED find-all panel owns the keys the
	// same way the find bar does — the panel itself is furniture (the
	// editor keeps the keyboard), but a box the user clicked into is a
	// box they're typing into. Esc inside drops back to the list focus.
	if a.findAllPin != nil && a.findAllPin.focus != findAllFocusList {
		// Legacy Alt+Enter dropped unread, as for the modal above:
		// folded, it would run the replace box's Enter (ask to replace
		// every hit) on what may have been "Esc, Enter".
		if !isLegacyAltEnter(ev) {
			a.findAllPin.handleFieldKey(a, ev)
		}
		return
	}
	// Same rule for the git log's search bar: the panel itself has no
	// keyboard (it is furniture), but a field the user clicked into — or
	// opened with Esc-S — is a field they are typing into. Esc gives the
	// keyboard back, as does a click anywhere outside the panel.
	if a.gitLog.open && a.gitLog.filter.focused {
		// Legacy Alt+Enter dropped unread, as for the modal above.
		if !isLegacyAltEnter(ev) {
			a.handleGitLogFilterKey(ev)
		}
		return
	}

	// A half-typed chord (Esc-a waiting for its second rune) claims the
	// next keystroke before anything else can. Checked ahead of the Esc
	// branch so Esc still means "drop that": handleChordKey disarms on a
	// non-rune and reports false, letting the normal Esc handling run.
	if a.handleChordKey(ev) {
		return
	}

	// The completion popup takes navigation, accept and dismiss off the
	// top of the router and lets everything else through — it is not a
	// modal, and the letters the user keeps typing are what narrow it.
	// Checked BEFORE the Esc branch so dismissing the list doesn't also
	// arm the leader, and after the chord check so a half-typed chord
	// still owns its second rune. See completion.go.
	if a.completionKey(ev) {
		return
	}
	if ev.Key() == tcell.KeyEsc {
		// Esc always dismisses a ghost suggestion — the one editing
		// gesture that clears it without moving the cursor. Purely a
		// side effect: the menu/leader behavior below runs regardless.
		a.copilotClearGhost()
		// Same deal for a chat transcript highlight: Esc is the
		// universal "drop that" gesture, and a stale highlight sitting
		// in the panel has no other way out.
		a.chatClearSelection()
		// …and for the git log detail's highlight, same reasoning —
		// and every other diff pane's (diffSelSurfaces).
		a.gitLog.pane.clearSel()
		a.diffSelClearAll()
		a.mdSelClear()
		a.mdLinkUnpick() // …and the preview link Tab picked (mdlinks.go)
		// …and for an armed compare panel: Esc is the universal "drop
		// that", and a mode still claiming the next paste is exactly the
		// thing a user reaches for Esc to get out of.
		a.compareCancelPaste()
		// …and for a column of extra carets. Also a side effect: the
		// menu / leader behavior below still runs, so Esc-Esc opens the
		// menu and Esc-s saves whether or not carets were dropped.
		a.clearCarets()
		// …and for a running pre-commit survey. It belongs with these
		// rather than inside the walk's own key handler because the
		// handler sits BELOW this block and so never sees an Esc — and
		// because a mode that has claimed n / p / space is exactly the
		// thing a user reaches for Esc to get out of. The reviewed
		// marks survive: they record what was read, not the mode that
		// recorded it, and the header button resumes from there.
		a.stopGitPanelWalk()
		// …and for a semantic symbol highlight (lsphighlight.go), which
		// otherwise lasts until the next edit.
		a.clearSymbolUses()
		// …and for a row being dragged in the file tree (treedrag.go).
		a.treeDragCancel()
		// …and for the file tree's type-to-find pattern (treefilter.go),
		// which has no timeout: Esc is how a user says "done looking".
		a.clearTreeFilter()
		// …and for the tint a project-wide list left in the files it
		// opened (projectsearch.go): accepting a row keeps the hit lit
		// so it is visible on arrival, and Esc is how it goes away.
		a.clearProjectFindTints()
		// A real Esc always re-opens the full leader table — chain mode
		// (repeatable-only) is an artifact of the previous action. Note
		// whether the window was chain-armed before clearing: a chained
		// lastEscape must not read as the first tap of a double-Esc, or
		// "Esc z, Esc r" (undo then redo) would open the menu instead.
		wasChained := a.leaderChained
		a.leaderChained = false
		// Esc is the editor's only command key. Behavior:
		//   • menu open  → close it
		//   • menu shut  → open it on the SECOND Esc within doubleEscMs;
		//     a SINGLE Esc arms the leader table (see below).
		// A lone Esc that isn't followed by a leader binding within the
		// window is intentionally a no-op so the key still feels harmless
		// to mash.
		//
		// Alt+Esc IS a double-Esc. tmux holds a lone ESC for its
		// escape-time (500ms by default) waiting to disambiguate, so a
		// fast double-tap reaches us as one buffered "\x1b\x1b" write —
		// which esctty.go hands to tcell as a single KeyEsc event carrying
		// ModAlt. Without this branch the menu is unreachable by
		// keyboard inside tmux, the editor's primary habitat.
		if ev.Modifiers()&tcell.ModAlt != 0 {
			if a.menuOpen {
				a.closeMenu()
			} else {
				a.openMenu()
			}
			a.lastEscape = time.Time{}
			return
		}
		if a.menuOpen {
			a.closeMenu()
			a.lastEscape = time.Time{}
			return
		}
		now := time.Now()
		if !wasChained && !a.lastEscape.IsZero() && now.Sub(a.lastEscape) < doubleEscMs {
			a.openMenu()
			a.lastEscape = time.Time{}
			return
		}
		// A visible which-key overlay makes Esc mean "drop that": close
		// it and disarm. Checked AFTER the double-Esc branch so Esc-Esc
		// keeps opening the menu even when the overlay got there first.
		if a.whichKey.open {
			a.closeWhichKey()
			a.clearChord()
			a.lastEscape = time.Time{}
			return
		}
		// No which-key hesitation timer here any more: a lone Esc is the
		// editor's "drop that" gesture far more often than it is a
		// leader someone is stuck on, and the band it summoned competed
		// with ordinary editing. The top-level table is Esc ? now
		// (whichkey.go explains the split).
		a.lastEscape = now
		return
	}
	// Alt+Enter never reaches tcell as itself on a legacy terminal (tmux
	// included): the emulator writes ESC CR, and tcell's fold for
	// ESC + control-char reports it as the RUNE 'm' carrying
	// ModAlt|ModCtrl ('j' for the rare emulator that sends LF). Rewrite
	// that spelling into the KeyEnter+ModAlt event a CSI-u terminal
	// would have delivered, BEFORE the leader branches below — 'm' is a
	// bound leader rune, so without this the chord fired multicaret on
	// the buffer behind whatever surface the user was actually typing
	// into. Downstream, every consumer (the chat composer's newline
	// chord first among them) then sees one spelling of the gesture.
	// (foldAltEnter, altchords.go, also says why the fold sits here and
	// not above the modal dispatch, which drops the spelling instead.)
	ev = foldAltEnter(ev)
	// Esc-leader hotkey: if Esc was pressed within leaderWindow and this
	// key is bound in the leader table, fire the action and consume the
	// keystroke. Unbound keys fall through to normal handling so a stray
	// Esc doesn't swallow the next character the user types. A repeatable
	// action re-arms the window in chain mode ("Esc z z z" undoes three
	// times — without this, the extra z's would type into the buffer);
	// chain mode admits only repeatable bindings so quick typing after a
	// leader can't misfire an unrelated action.
	// A visible which-key overlay holds the window open past it: once
	// the editor has shown the table, "I'm reading" must not time out
	// mid-read.
	//
	// A CHAINED window stays at doubleEscMs. Chain mode is re-armed by
	// the repeatable action itself, not by an Esc the user pressed, so
	// it is a rapid-succession gesture by definition — and stretching it
	// would turn "Esc z" followed a second later by a word starting with
	// z into three undos.
	window := leaderWindow
	if a.leaderChained {
		window = doubleEscMs
	}
	if (!a.lastEscape.IsZero() && time.Since(a.lastEscape) < window) || a.whichKey.open {
		if ev.Key() == tcell.KeyRune {
			if b := leaderBindingFor(ev.Rune()); b != nil && (!a.leaderChained || b.repeat) {
				a.fireLeader(b)
				return
			}
		}
	}
	// Alt+<leader rune> is an Esc-leader too, for the same tmux reason
	// as Alt+Esc above: "Esc, s" typed inside the escape-time window
	// reaches us as one "\x1bs" write, which tcell reports as Alt+s
	// with no separate Esc event to arm lastEscape. Unbound Alt runes
	// still fall through so Option-as-Meta typists lose nothing they
	// had before (a bound rune firing an action beats it inserting a
	// literal character mid-code).
	if ev.Key() == tcell.KeyRune && ev.Modifiers()&tcell.ModAlt != 0 {
		if b := leaderBindingFor(ev.Rune()); b != nil {
			a.fireLeader(b)
			return
		}
	}
	// Any other key cancels a pending Esc so a stale half-tap doesn't
	// surprise the user later. The which-key overlay goes with it —
	// typing through the cheat sheet is the expert saying "not needed".
	a.lastEscape = time.Time{}
	a.leaderChained = false
	a.closeWhichKey()

	// Cmd+C / Cmd+V. Terminals speaking the kitty keyboard protocol
	// (kitty, Ghostty, WezTerm, iTerm2 with CSI-u) deliver the Cmd/Super
	// key as ModMeta; classic terminals swallow Cmd entirely, so these
	// are a convenience layer — the ≡ menu and tree context menu remain
	// the guaranteed paths, per the house rule. This is not a Ctrl
	// shortcut: Cmd never collides with tmux prefixes or terminal flow
	// control, which is what the no-Ctrl rule actually protects.
	if ev.Key() == tcell.KeyRune && ev.Modifiers()&tcell.ModMeta != 0 {
		// The ⌘ accelerator table (metakeys.go) gets first refusal, for
		// the same reason the leader table above does: it is a global
		// vocabulary, so ⌘S must save whether the keyboard currently
		// belongs to the editor, the chat composer or the terminal
		// panel — all of which return early below. It can never shadow
		// the three chords handled here: c/v/z are on its reserved list
		// and a test pins that they stay off it.
		if a.metaAccelFire(ev) {
			return
		}
		// An armed compare panel claims Cmd+V — the internal clipboard is
		// the only one ced can READ (OSC 52 is write-only), so this is
		// how a copy made inside the editor becomes the old side.
		if a.comparePasteTarget() && ev.Rune() == 'v' {
			a.comparePasteClip()
			return
		}
		// While the chat composer owns the keyboard, Cmd+V pastes the
		// text clipboard into it — same convenience-layer contract as
		// the terminal branch below.
		if a.chat.open && a.chat.focused {
			switch ev.Rune() {
			case 'v':
				a.chatPasteClip()
			case 'c':
				// Cmd+C lifts the transcript selection — the panel
				// captures the mouse, so this is the only copy gesture
				// the terminal can't do for us.
				a.chatCopySelection()
			}
			return
		}
		// While the terminal owns the keyboard, Cmd+V pastes the text
		// clipboard into the command line instead of the editor buffer
		// (Cmd+C is inert — the panel has no selection to copy).
		if a.term.open && a.term.focused {
			if ev.Rune() == 'v' {
				a.termPasteClip()
			}
			return
		}
		// The git panel has no use for text, and the buffer behind it is
		// not where the user is. A copied FILE still pastes: that goes to
		// a folder.
		if ev.Rune() == 'v' && a.clipKind != clipFile && a.gitPanelPasteTarget() {
			a.flash(gitPanelPasteNote)
			return
		}
		// A live git log detail selection owns Cmd+C: the release already
		// copied it, and falling through to cmdCopy would replace that
		// text with the active file's path — the reflexive ⌘C after a
		// drag must not undo the drag.
		if ev.Rune() == 'c' && a.gitLogHasSelection() {
			a.gitLogCopySelection(true)
			return
		}
		// Same for a compare / git panel diff selection.
		if s, ok := a.diffSelLive(); ok && ev.Rune() == 'c' {
			a.diffSelCopy(s, true)
			return
		}
		// …and a markdown preview selection (mdselect.go).
		if ev.Rune() == 'c' && a.mdSelLive() {
			a.mdSelCopy(true)
			return
		}
		switch ev.Rune() {
		case 'c':
			a.cmdCopy()
			return
		case 'v':
			a.cmdPaste()
			return
		// Cmd+Z / Cmd+Shift+Z — the native undo gesture, for hosts
		// that forward Cmd chords (the cats mac app, kitty-protocol
		// terminals). The shifted rune may arrive as 'Z' or as 'z'
		// with ModShift depending on the emitter, so accept both.
		case 'z':
			if ev.Modifiers()&tcell.ModShift != 0 {
				a.menuRedo()
			} else {
				a.menuUndo()
			}
			return
		case 'Z':
			a.menuRedo()
			return
		}
		// A Command chord is never TEXT. Anything still unclaimed here —
		// a chord this build doesn't bind (⌘T, ⌘N), or one the
		// accelerator gate deliberately refused because the host can't
		// be trusted to distinguish Command from Meta — is swallowed
		// rather than allowed to fall through to the editing switch
		// below, where KeyRune inserts the rune. Without this, pressing
		// ⌘S in a terminal ced doesn't recognize types an "s" into the
		// user's code, which is the one outcome nobody wants from a
		// shortcut that "didn't work". ModAlt is deliberately NOT
		// treated this way: Option-as-Meta typists insert real
		// characters with it (see the Alt-leader note above).
		return
	}

	// While the menu is open: Down/Up move the highlight, Enter
	// activates, and TYPING goes to the search box pinned at the top —
	// the command palette, opened in the menu's own frame over its whole
	// inventory (palette.go) — so the row you can't find in the folds is
	// one keystroke away, and the keystroke that asked is the seed.
	// Editing keys stay blocked as before.
	if a.menuOpen {
		switch ev.Key() {
		case tcell.KeyDown:
			a.menuMoveSelection(1)
		case tcell.KeyUp:
			a.menuMoveSelection(-1)
		case tcell.KeyEnter:
			a.menuActivate()
		case tcell.KeyRune:
			if ev.Modifiers()&(tcell.ModAlt|tcell.ModMeta|tcell.ModCtrl) == 0 {
				a.menuSearchFrom(ev.Rune())
			}
		}
		return
	}

	// Alt+Left / Alt+Right walk the file-navigation history — the arrow
	// twins of Esc-o / Esc-O. Handled up here rather than in the editing
	// switch below so history stays reachable from image tabs, from the
	// focused terminal, and with no tab open at all. tmux delivers
	// Esc-prefixed arrows folded into ModAlt, same as Alt+Up/Down.
	if ev.Modifiers()&tcell.ModAlt != 0 {
		switch ev.Key() {
		case tcell.KeyLeft:
			a.navBack()
			return
		case tcell.KeyRight:
			a.navForward()
			return
		}
	}

	// The focused chat composer owns everything below this point —
	// same placement rationale as the terminal branch under it: the
	// global command gestures (Esc leaders, double-Esc menu) keep
	// working from inside the panel, only plain editing keys are
	// claimed. Chat is checked first; the two focus flags are kept
	// mutually exclusive by the click handlers, this order is just the
	// deterministic tiebreak.
	if a.chat.open && a.chat.focused {
		a.handleChatKey(ev)
		return
	}

	// The focused terminal panel owns everything below this point. The
	// branch sits AFTER the Esc / leader / menu blocks on purpose: the
	// global command gestures keep working from inside the terminal
	// (Esc-` back out, Esc-Esc for the menu), only plain editing keys
	// are claimed.
	if a.term.open && a.term.focused {
		a.handleTermKey(ev)
		return
	}

	// The focused file tree claims the rest — arrows, Enter, type-to-find
	// and the mark keys (treenav.go). Same placement contract as the two
	// panels above: global gestures already had their chance, and a
	// keystroke aimed at the tree must never leak into the buffer.
	if a.treeFocus && a.sidebarShown {
		a.handleTreeNavKey(ev)
		return
	}

	// The git panel's list of changed files likewise: arrows move among
	// them and Enter opens one (gitpanelkeys.go).
	if a.gitPanel.open && a.gitPanel.focused {
		a.handleGitPanelKey(ev)
		return
	}

	// A running pre-commit survey owns the keyboard on the same terms: a
	// walk is a pager driven with n / p / space. The placement
	// is the point — every global gesture above still works from inside
	// the survey, and a single Esc ends it (see the Esc block), so the
	// mode can never trap the keyboard. See gitpanelwalk.go.
	if a.gitPanel.open && a.gitPanel.walk {
		a.handleGitPanelWalkKey(ev)
		return
	}

	tab := a.activeTabPtr()
	if tab == nil {
		return
	}
	// Image-preview tabs are read-only — no cursor, no editing, no
	// caret movement. Drop every key here so the user can mash arrow
	// keys without anything mysterious happening behind the splash.
	if tab.IsImage() {
		return
	}
	// A markdown preview is read-only for the same reason, with
	// navigation carved out: it is a document to scroll, not a caret to
	// drive. Anything handleMarkdownKey does not claim is dropped rather
	// than passed through — there is no visible caret to type at. The
	// leader table ran well above this, so Esc-v still gets the source
	// back and the ≡ menu is still reachable. See markdown.go.
	if tab.IsMarkdownView() {
		a.handleMarkdownKey(tab, ev)
		return
	}
	extend := ev.Modifiers()&tcell.ModShift != 0

	switch ev.Key() {
	case tcell.KeyUp:
		// ⌘↑ is the macOS "top of the document": line 0, column 0 —
		// not merely the first line at the current column, which is
		// what every Mac text view does and so what the hand expects.
		// It goes through MoveCursorTo because it is a JUMP, not a
		// motion: secondary carets are dropped (the user pointed at one
		// place), and ⌘⇧↑ keeps the anchor so it selects to the top.
		// Checked BEFORE Alt so a host reporting both bits reads as the
		// Command chord; the gate (metaLineMotion) is what keeps an
		// Option-as-Meta terminal's Alt+Up on MoveLines.
		if a.metaLineMotion(ev) {
			tab.MoveCursorTo(editor.Position{}, extend)
			return
		}
		// Alt+Up drags the current line (or selected block) up a row.
		// tmux may deliver the gesture as ESC-prefixed arrows, which
		// tcell folds into ModAlt the same way as the leader keys.
		if ev.Modifiers()&tcell.ModAlt != 0 {
			tab.MoveLines(-1)
			return
		}
		tab.MoveCursor(-1, 0, extend)
	case tcell.KeyDown:
		// ⌘↓ is ⌘↑'s pair: the end of the last line.
		if a.metaLineMotion(ev) {
			tab.MoveCursorTo(tab.Buffer.EndPos(), extend)
			return
		}
		if ev.Modifiers()&tcell.ModAlt != 0 {
			tab.MoveLines(1)
			return
		}
		tab.MoveCursor(1, 0, extend)
	case tcell.KeyCtrlD:
		// The one deliberate exception to the no-Ctrl rule: Ctrl-D
		// (duplicate line) doesn't collide with terminal flow control
		// (Ctrl-S/Q), the default tmux prefix (Ctrl-B), or zellij's
		// binds, and shell EOF semantics don't apply in raw mode.
		tab.DuplicateLines()
	case tcell.KeyLeft:
		// ⌘← is Home's twin — the macOS spelling of "start of line",
		// and the one every other editor on the platform answers to.
		// Cmd is safe where Ctrl is not: it collides with no tmux
		// prefix and no terminal flow control, which is what the
		// no-Ctrl rule actually protects. Shift rides along for free
		// (extend is already ModShift), so ⌘⇧← selects to the start.
		// See metaLineMotion for why the arming gate is consulted and
		// why this isn't a row in the ⌘ accelerator table.
		if a.metaLineMotion(ev) {
			tab.MoveLineHome(extend)
			return
		}
		tab.MoveCursor(0, -1, extend)
	case tcell.KeyRight:
		if a.metaLineMotion(ev) {
			tab.MoveLineEnd(extend)
			return
		}
		tab.MoveCursor(0, 1, extend)
	case tcell.KeyHome:
		tab.MoveLineHome(extend)
	case tcell.KeyEnd:
		tab.MoveLineEnd(extend)
	case tcell.KeyPgUp:
		_, h := a.editorSize()
		tab.MoveCursor(-h, 0, extend)
	case tcell.KeyPgDn:
		_, h := a.editorSize()
		tab.MoveCursor(h, 0, extend)
	case tcell.KeyEnter:
		tab.InsertString("\n")
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		tab.Backspace()
	case tcell.KeyDelete:
		tab.Delete()
	case tcell.KeyTab:
		// A visible ghost suggestion claims Tab first; with none
		// showing, Tab is plain indentation as ever. The accept only
		// triggers while the ghost is actually painted, so muscle-
		// memory indents can't be hijacked by a stale item.
		if a.copilotAcceptGhost() {
			return
		}
		tab.InsertString(tab.IndentUnit)
	case tcell.KeyRune:
		tab.InsertRune(ev.Rune())
	}
}

// -----------------------------------------------------------------------------
// Mouse
// -----------------------------------------------------------------------------

// handleMouse routes a mouse event to whichever panel the cursor is over,
// tracking drag state so a click-drag inside the editor extends the
// selection. When the action menu is open it absorbs all mouse events:
// clicks inside trigger an action, clicks outside dismiss the menu.
func (a *App) handleMouse(ev *tcell.EventMouse) {
	x, y := ev.Position()
	btn := ev.Buttons()

	// Remember whether a button is physically down, before any of the
	// routing below can return early. Close reads it to decide how long
	// to wait for the matching release: a menu row fires on the PRESS,
	// so the click that quits the editor leaves its release to be
	// written after ced has stopped reading. See ttydrain.go.
	a.mouseHeld = mouseButtonHeld(btn)

	// Remember when we last saw Shift held down on ANY mouse event.
	// Zellij + macOS Terminal split shift+wheel into two events: a
	// ButtonNone+Shift "modifier state" event, then a WheelDown/Up
	// with no modifier. We bridge them via modifierStickyWindow below.
	if ev.Modifiers()&tcell.ModShift != 0 {
		a.lastShiftAt = time.Now()
	}

	// Button labels hear the pointer before the modal dispatch: the
	// unpinned Find-all list is a modal, and its title buttons are the
	// ones most in need of a label. The hook never claims an event, and
	// for any other modal it finds no buttons and arms nothing. See
	// buttontip.go.
	a.noteButtonTipPointer(x, y, btn)

	// The active modal absorbs all mouse input — same single-slot
	// dispatch the keyboard router uses, so behavior stays predictable.
	if a.modal != nil {
		a.modal.handleMouse(a, x, y, btn)
		return
	}

	if a.menuOpen {
		// Wheel scrolls the menu itself when it's taller than the window;
		// the hover then re-derives from the rows' new positions so the
		// highlight tracks what's actually under the pointer.
		if btn&(tcell.WheelUp|tcell.WheelDown) != 0 {
			delta := wheelLines
			if btn&tcell.WheelUp != 0 {
				delta = -wheelLines
			}
			a.scrollMenu(delta)
			a.updateMenuHover(x, y)
			return
		}
		a.updateMenuHover(x, y)
		a.handleMenuMouse(x, y, btn)
		return
	}

	// The commit receipt's expiry is held while the pointer rests on
	// it. Bookkeeping only — it claims nothing, so it runs ahead of every
	// layer that might return early and still sees each pointer report.
	// See gitcommitreceipt.go.
	a.noteCommitReceiptPointer(x, y, btn)

	// The find bar's history dropdown is drawn over the editor and any
	// panel beside it, so it hears the pointer before any of them. It
	// claims only what lands on it; a press outside closes it and falls
	// through. See searchhistory.go.
	if a.dragMode == "" && a.findHistMouse(x, y, btn) {
		return
	}
	// The pinned find-all panel's replacement dropdown, for the same
	// reason: it hangs over the editor below the panel.
	if a.dragMode == "" && a.findAllPinHistMouse(x, y, btn) {
		return
	}

	// The change popup goes FIRST among the pointer layers: it is the
	// one the pointer may travel into (to scroll it), so motion and wheel
	// inside its box are claimed before the dwell layers below could
	// wake up on the code it covers. Outside the box it only arms or
	// dismisses and lets the event through. See hunktip.go.
	if a.noteHunkTipPointer(x, y, btn) {
		return
	}

	// Dwell bookkeeping runs before any routing below, because it is
	// about the POINTER rather than about what the pointer is over: a
	// motion re-arms the clock, and anything with a button down cancels
	// it. It only claims an event when a press landed inside the drawn
	// tooltip, which must not fall through to the code it covers.
	// See hoverdwell.go.
	if a.notePointer(x, y, btn) {
		return
	}

	// The overflow popup keeps its own pointer bookkeeping beside the
	// dwell layer's, and claims an event on the same single condition: a
	// press inside the drawn box, which covers content the user cannot
	// see. See overflow.go for why it is not folded into hoverdwell.
	if a.noteOverflowPointer(x, y, btn) {
		return
	}

	// The diagnostic tooltip likewise: pure motion arms it over a
	// diagnosed gutter cell or underline, any press dismisses it, and a
	// press inside its box is swallowed. See diagtip.go.
	if a.noteDiagPointer(x, y, btn) {
		return
	}

	// The commit receipt takes a press the same way: it closes on any
	// button, and a press that landed INSIDE the panel is swallowed
	// rather than moving the caret in code the user could not see. Pure
	// motion and the wheel pass through, so reading a receipt is not
	// interrupted by a nudge of the mouse (they only hold its expiry,
	// above). A left press on its push button opens the push dialog —
	// the panel is closed first, since the dialog takes the modal slot
	// and the receipt paints below it. A push receipt's link buttons
	// open or copy its link, and a press on the link's own text opens
	// it; the link is read BEFORE the close that empties it.
	if btn&(tcell.Button1|tcell.Button2|tcell.Button3) != 0 && a.commitReceiptOpen() {
		hit := a.commitReceiptContains(x, y)
		push := btn&tcell.Button1 != 0 && a.commitReceiptPushHit(x, y)
		linkAct, link := "", a.commitReceipt.link
		if btn&tcell.Button1 != 0 {
			linkAct = a.commitReceiptLinkHit(x, y)
		}
		a.closeCommitReceipt()
		switch {
		case push:
			a.openGitPush()
		case linkAct == "open":
			a.openReceiptLink(link)
		case linkAct == "copy":
			a.copyPathToSystemClipboard(link, "link")
		}
		if hit {
			return
		}
	}

	// The which-key overlay's rows are clickable. A left press on a row
	// fires it; inside the band, it's swallowed; anywhere else the
	// overlay dismisses and the press falls through to normal routing
	// (whichKeyClick reports which happened).
	if a.whichKey.open && btn&tcell.Button1 != 0 && a.dragMode == "" {
		if a.whichKeyClick(x, y) {
			return
		}
	}

	// The completion popup's rows are clickable too, on the same
	// contract: a row accepts, the box swallows, outside dismisses and
	// falls through to whatever the click was actually aimed at. It sits
	// after which-key because the two never coexist (an edit closes the
	// overlay) and before everything else because the popup is drawn on
	// top of it. See completion.go.
	if a.completion.open && a.dragMode == "" {
		if a.completionMouse(x, y, btn) {
			return
		}
	}

	// A press ON a marker is the marker's own gesture — page that way,
	// or run to the end of the document on a double — so it is claimed
	// here rather than falling through to the code, the tree row or the
	// list row the glyph shares its cell with. It sits after the popup
	// (which the marker can be underneath) and after the completion and
	// which-key overlays, both of which are drawn over the editor and so
	// outrank an annotation on the text below them.
	//
	// It sits before the panes too: a marker only scrolls, so in the pane
	// beside it turns that pane and leaves the keyboard, as the wheel does.
	if a.overflowMarkerClick(x, y, btn) {
		return
	}

	// With two panes a press goes to the one under it, before anything
	// below asks what is there. After the boxes above, which can hang over
	// into the pane beside and have taken what landed on them (panes.go).
	if btn&(tcell.Button1|tcell.Button2|tcell.Button3) != 0 && a.dragMode == "" {
		a.focusPaneAt(x, y)
	}

	// Right-click handling. Over a file-tree row it opens a small context
	// menu with file-management actions for that node; over the editor
	// body it opens the editor's own context menu (contextmenu.go);
	// everywhere else it falls through to the main action menu so users
	// have a redundant mouse-only path to it. Note: macOS Terminal + tmux
	// often swallow the right button, which is why every action here also
	// lives in the main ≡ menu.
	//
	// ButtonSecondary (Button2), NOT Button3. tcell v1 numbered the
	// buttons the X11 way (3 = right); tcell v2 deliberately reversed
	// them — Button2 is the right/secondary button and Button3 is the
	// MIDDLE one (see tcell's mouse.go). This branch checked Button3 for a
	// long time, so right-click never reached it in any terminal and a
	// middle-click opened the menu instead; the "Terminal eats Button3"
	// lore was masking it. Traced live under cats, whose PTY carried the
	// SGR right press (`\x1b[<2;x;yM`) exactly as it should.
	if btn&tcell.ButtonSecondary != 0 {
		if a.tryTreeContextClick(x, y) {
			return
		}
		// The problems panel's rows carry their own verbs (quick fix,
		// go to, copy), so it claims the gesture before the editor menu
		// — which would otherwise answer for a click that never landed
		// in the editor at all. The git log's commit rows claim it on
		// exactly the same grounds.
		if a.tryProblemsContextClick(x, y) {
			return
		}
		if a.tryConflictPanelContextClick(x, y) {
			return
		}
		if a.tryGitLogContextClick(x, y) {
			return
		}
		// A tab's own menu (tabcontext.go). Only drawn tabs claim it; the
		// ≡ and +N buttons on the same row still fall through to ≡.
		if a.tryTabContextClick(x, y) {
			return
		}
		if a.tryEditorContextClick(x, y) {
			return
		}
		a.openMenu()
		return
	}

	// Wheel events take priority — they fire even with no button held.
	// Shift+wheel rotates the vertical wheel into horizontal scrolling
	// (the VS Code convention). Most terminals never emit native
	// WheelLeft/WheelRight, so this is the path that actually fires in
	// practice; the dedicated horizontal-wheel branch below is a bonus
	// for terminals that do.
	//
	// We accept "shift was just seen" within modifierStickyWindow as
	// equivalent to shift-on-this-event, because Zellij and friends
	// strip the modifier from the actual wheel event.
	shift := ev.Modifiers()&tcell.ModShift != 0 ||
		(!a.lastShiftAt.IsZero() && time.Since(a.lastShiftAt) < modifierStickyWindow)
	if btn&tcell.WheelUp != 0 {
		if shift {
			a.scrollAtH(x, y, -wheelCols)
		} else {
			a.scrollAt(x, y, -wheelLines)
		}
		return
	}
	if btn&tcell.WheelDown != 0 {
		if shift {
			a.scrollAtH(x, y, wheelCols)
		} else {
			a.scrollAt(x, y, wheelLines)
		}
		return
	}
	if btn&tcell.WheelLeft != 0 {
		a.scrollAtH(x, y, -wheelCols)
		return
	}
	if btn&tcell.WheelRight != 0 {
		a.scrollAtH(x, y, wheelCols)
		return
	}

	leftDown := btn&tcell.Button1 != 0

	// Drag continuation: while we're mid-drag in the editor, every event
	// with the button held extends the selection — even if the cursor has
	// wandered out of the editor pane.
	if leftDown && a.dragMode == "editor" {
		a.editorDrag(x, y)
		return
	}

	// Dock resize drag: keep the seam glued to the mouse so the panel
	// reshapes live. ONE branch per EDGE rather than one per panel — the
	// seam resizes whichever tool that edge is showing, so a tool moved
	// across the window inherits the gesture instead of needing its own.
	//
	// THE POINTER COORDINATE FOLLOWS THE AXIS: a vertical edge's seam
	// tracks the COLUMN, the bottom edge's header rule tracks the ROW.
	// Passing x for all three was silently wrong for the bottom one,
	// which only started using this branch when the generic dock header
	// arrived (toolheader.go) — before that every bottom panel dragged
	// through its own mode.
	//
	// The file tree is the one tool with a second owner of its width:
	// auto-fit re-derives it every frame, so a drag that actually MOVES
	// the seam takes the number back. Gated on the movement because a
	// press with a pixel of jitter is not a statement about anything, and
	// the lock writes a preference to disk.
	if leftDown && a.dragMode != "" {
		if side, ok := dockForDragMode(a.dragMode); ok {
			pos := y
			if dockIsVertical(side) {
				pos = x - a.dragSplitOffset
				if id, showing := a.visibleTool(side); showing && id == toolProject {
					if pos != a.toolSplitterX(side) {
						a.lockTreeAutoFit()
					}
				}
			}
			a.dragDockTo(side, pos)
			return
		}
	}

	// The rule between two editor panes, the same gesture (panes.go).
	if leftDown && a.dragMode == paneSeamDragMode {
		a.dragPaneSeamTo(x)
		return
	}

	// Chat transcript drag-select: the panel captures the mouse, so the
	// terminal's own selection never reaches it — this is the editor's
	// replacement, same shape as the editor pane's drag.
	if leftDown && a.dragMode == "chatsel" {
		a.chatPanelDrag(x, y)
		return
	}

	// Git panel resize drag: the header rule follows the mouse row.
	if leftDown && a.dragMode == "gitpanel" {
		a.dragGitPanelTo(y)
		return
	}

	// Git panel list/diff divider drag: the internal seam follows the
	// mouse x, reshaping the file-list column against the diff pane.
	if leftDown && a.dragMode == "gitlistdiv" {
		a.dragGitListDivTo(x)
		return
	}

	// Git log resize / divider drags — same two gestures, other panel.
	if leftDown && a.dragMode == "gitlog" {
		a.dragGitLogTo(y)
		return
	}
	if leftDown && a.dragMode == "gitlogdiv" {
		a.dragGitLogDivTo(x)
		return
	}
	// Git log detail drag-select — the chat transcript's gesture, for the
	// same reason: the panel captures the mouse (diffselect.go).
	if leftDown && a.dragMode == "gitlogsel" {
		a.gitLogSelDrag(x, y)
		return
	}
	// …and the compare panel's / git panel diff's (diffSelSurfaces).
	if leftDown && a.diffSelDrag(x, y) {
		return
	}
	// A drag on a diff pane being edited extends the TAB's selection, the
	// editor's drag in the pane's geometry (diffedit.go).
	if leftDown && a.dragMode == diffEditDragMode {
		a.diffEditDrag(x, y)
		return
	}

	// Compare panel resize drag — same gesture, other bottom panel.
	if leftDown && a.dragMode == "comparepanel" {
		a.dragComparePanelTo(y)
		return
	}

	// Problems panel resize drag — same gesture, same strip.
	if leftDown && a.dragMode == "problems" {
		a.dragProblemsPanelTo(y)
		return
	}

	// Find-all strip resize drag: the bottom rule follows the mouse row.
	// This branch serves the PINNED panel only — unpinned, the list owns
	// the modal slot and the absorb above has already answered, which is
	// why findAllModal.handleMouse carries the same two lines.
	if leftDown && a.dragMode == findAllDragMode {
		a.dragFindAllTo(y)
		return
	}
	// The right-docked column's seam, same split: this branch is the
	// pinned panel's, findAllModal.handleMouse continues it unpinned.
	if leftDown && a.dragMode == findAllColsDragMode {
		a.dragFindAllColsTo(x)
		return
	}

	// Terminal panel resize drag — same gesture, other bottom panel.
	if leftDown && a.dragMode == "termpanel" {
		a.dragTermPanelTo(y)
		return
	}

	// A press in the file tree: a row being dragged, rows being ticked, or
	// nothing left to do but wait for the release (treedrag.go).
	if leftDown && (a.dragMode == treeDragMode || a.dragMode == treeMarkMode || a.dragMode == treeHoldMode) {
		a.treeDragTo(x, y)
		return
	}

	// A line-number double-click holds the button (lineselect.go): held
	// motion is swallowed, not re-read as a press that would move the
	// caret and drop the line it just selected. Release ends it below.
	if leftDown && a.dragMode == lineSelectDragMode {
		return
	}

	// Initial press dispatch.
	if leftDown && a.dragMode == "" {
		// Any press outside the terminal panel hands the keyboard back
		// to the editor — the mouse-first focus model: you click where
		// you want to type. The chat composer follows the same rule.
		if a.term.open && a.term.focused && !a.termPanelContains(x, y) {
			a.term.focused = false
		}
		if a.chat.open && a.chat.focused && !a.chatPanelContains(x, y) {
			a.chat.focused = false
		}
		if a.findAllPin != nil && !a.findAllPinContains(x, y) {
			a.findAllPin.focus = findAllFocusList
		}
		// The git log's search field follows the same rule. It matters
		// more here than for the panels above: the field sits over a
		// docked panel, so leaving it focused after a click into the
		// editor would silently type the user's code into a search box.
		if a.gitLog.filter.focused && !a.gitLogContains(x, y) {
			a.gitLog.filter.focused = false
		}
		// …and its detail highlight goes with a press elsewhere, so ⌘C
		// after selecting in the editor copies the EDITOR's text, not a
		// stale log selection the user has moved on from.
		if !a.gitLogContains(x, y) {
			a.gitLog.pane.clearSel()
		}
		a.diffSelClearOutside(x, y)
		a.mdSelClearOutside(x, y)
		// An edited diff pane follows the same rule: a press anywhere
		// else is the user going to type somewhere else, so the pane goes
		// back to its hunks (diffedit.go). Three places are exempt, being
		// chrome rather than somewhere to type: a dock seam (resizing the
		// pane being edited), the ≡ button (the menu is how a keyboard
		// user reaches Undo or "stop editing") and the status bar.
		if a.diffEdit.s != nil && !a.diffEditContains(x, y) && y < a.bodyBottom() &&
			!a.menuButtonRectContains(x, y) {
			if _, seam := a.dockSplitterAt(x, y); !seam {
				a.diffEditEnd(true)
			}
		}
		// The tree follows the same click-where-you-want-to-type rule:
		// a press outside the sidebar hands the keyboard back; a press
		// on a tree row (sidebarClick) takes it, and moves the cursor.
		if a.treeFocus && !a.sidebarContains(x, y) {
			a.treeFocus = false
		}
		// So does a running survey — and it matters most here, because
		// the whole reason to click out of the panel is to go fix the
		// thing you just spotted, and a walk still holding n / p would
		// type its verbs into that fix. The reviewed marks stay, so the
		// header button says "Resume 3/7 ▶" when you come back.
		if !a.gitPanelContains(x, y) {
			a.stopGitPanelWalk()
			a.gitPanel.focused = false // …and the file list's focus
		}
		// The generic dock header is claimed before the panel it belongs
		// to: it carries the ✕ — the only mouse path to putting the panel
		// away — and on the bottom edge the height-drag handle, neither
		// of which the panel's own hit-test knows about. It sits ahead of
		// the seam check too: on a vertical edge the header's last cells
		// are inside the seam's two-column grab zone, and a ✕ that
		// started a resize would be a button that does not work.
		// See toolheader.go.
		if id, ok := a.toolHeaderAt(x, y); ok {
			a.dragMode = a.toolHeaderPress(id, x, y)
			return
		}
		// The tree's ⭑ is ahead of the seam for the same reason: a project
		// name that fills the panel leaves the star in the last column,
		// where the press began a resize and the picker never came (N-189).
		// One cell of one row; the rest of the column still resizes.
		if r, ok := a.recentStarRect(); ok && r.contains(x, y) {
			a.menuRecentFolders()
			return
		}
		if side, ok := a.dockSplitterAt(x, y); ok {
			// Each seam's grab zone is two columns, not one — see
			// splitter.go for what the extra one costs and why. This
			// stays ahead of every panel hit-test, so the wider zone
			// really does outrank the neighbour cell it borrows.
			a.dragMode, a.dragSplitOffset = dragModeForDock(side), x-a.toolSplitterX(side)
			return
		}
		// The pinned right-docked Find-all column's seam sits OUTSIDE the
		// panel's rect (findAllPinContains never sees it) and inside no
		// other surface, so it is claimed here, beside the window seams it
		// mimics, before any panel or editor case can read the press.
		if a.findAllPin != nil && a.findAllSeamHit(x, y) {
			a.dragMode, a.dragSplitOffset = findAllColsDragMode, x-a.findAllSeamX()
			return
		}
		// So is the rule between two editor panes: it is part of neither.
		if a.paneSeamHit(x, y) {
			a.dragMode, a.dragSplitOffset = paneSeamDragMode, x-a.paneSeamX()
			return
		}
		switch {
		case a.sidebarContains(x, y):
			a.dragMode = a.sidebarPress(x, y, ev.Modifiers()&tcell.ModShift != 0)
		// The contents panel stands where the tree does, so it is tested
		// where the tree is: before the tab-bar row.
		case a.bookPanelContains(x, y):
			a.bookPanelPress(x, y)
		// The chat strip spans y==0 like a left-docked terminal, so its
		// hit-test also runs before the tab-bar row case.
		case a.chatPanelContains(x, y):
			a.dragMode = a.chatPanelPress(x, y)
		// A left-docked terminal strip spans y==0, so its hit-test must
		// run before the tab-bar row case; a bottom-docked strip never
		// includes y==0, so the early check is harmless in that layout.
		case a.term.open && a.termPanelContains(x, y):
			if a.termPanelPress(x, y) {
				a.dragMode = "termpanel"
			}
		case y < a.tabBarRows():
			a.tabBarClick(x, y)
		// The git panel sits inside the editor's former y-range, so its
		// hit-test must run before the catch-all editor case. A press on
		// the header rule or the list/diff divider starts a resize drag
		// instead of a click (gitPanelPress names which mode).
		case a.gitPanel.open && a.gitPanelContains(x, y):
			a.dragMode = a.gitPanelPress(x, y)
		case a.gitLog.open && a.gitLogContains(x, y):
			a.dragMode = a.gitLogPress(x, y)
		case a.compare.open && a.comparePanelContains(x, y):
			a.dragMode = a.comparePanelPress(x, y)
		// The problems panel shares that strip, so its hit-test sits with
		// its neighbours — before the catch-all editor case, for the same
		// reason theirs do.
		case a.problemsContains(x, y):
			a.dragMode = a.problemsPress(x, y)
		// The Conflicts panel shares the strip; its header is the generic
		// one, routed above by toolHeaderAt, so this is the body only.
		case a.conflictPanelContains(x, y):
			a.conflictPanelPress(x, y)
		// The pinned find-all panel took its rows/columns out of the
		// editor band, so its hit-test runs before the catch-all — the
		// same reason the git panel's does. Clicks elsewhere first drop
		// any focused field it holds (click-where-you-want-to-type).
		case a.findAllPinContains(x, y):
			a.findAllPin.handleMouse(a, x, y, btn)
		// The find bar sits inside the editor's former y-range too, so
		// its hit-test runs before the catch-all — otherwise a click on
		// the Aa toggle would land in the file behind it and move the
		// cursor there.
		case a.findBarPress(x, y):
		// A book page's footer, between the editor and the find bar.
		case a.bookFooterPress(x, y):
		// The status bar owns the bottom row; its segments carry their
		// own click targets (statusbar.go). Placed after every panel
		// case — none of them reaches the bottom row — and before the
		// editor catch-all, which already excluded it.
		case y >= a.bodyBottom():
			a.statusBarClick(x, y)
		// The "No file open" placeholder's links (emptyeditor.go). Ahead
		// of the editor catch-all, which would otherwise start a drag on
		// a screen with no document; answers nothing while a tab is open.
		case a.emptyEditorPress(x, y):
		case y >= a.tabBarRows() && y < a.bodyBottom():
			// A press in the code while the find bar is up is the user
			// placing the caret themselves, so the bar's Esc no longer
			// owes them the place it opened on (find.go, findFrom).
			// Every press here counts — a ⌘+click jump or a gutter verb
			// moves them just as surely as a plain click.
			if a.findOpen {
				a.findFrom = viewMark{}
			}
			// ⌘+click goes to the definition of the symbol under the
			// pointer — or to its usages, when the pointer is already ON
			// the definition. A mouse report has no ⌘ bit, so cats spells
			// it CTRL+ALT (its inputenc.mouseMods), the one combination
			// that is representable and that nobody presses on purpose;
			// ModMeta is accepted too for a host that ever encodes it.
			// Plain Ctrl+click and plain Alt+click are NOT this gesture:
			// Alt is the caret above, Ctrl is left free. Starts no drag,
			// for the caret's reason (lsp.go). Checked BEFORE the Alt branch:
			// the ⌘ spelling carries Alt, and multicaret would claim it.
			if isMetaClick(ev.Modifiers()) && a.editorGoToPress(x, y) {
				return
			}
			// Alt+click drops (or lifts) an extra caret instead of
			// moving the one you have — the multi-line editing gesture.
			// It deliberately starts no drag: the press placed a caret,
			// and a stray mouse wiggle afterwards must not turn that
			// into a selection that wipes the whole caret set.
			if ev.Modifiers()&tcell.ModAlt != 0 && a.editorAltPress(x, y) {
				return
			}
			// A press on a blame annotation reveals its commit instead of
			// moving the caret, and starts no drag — for the same reason
			// Alt+click doesn't: the gesture was aimed at the margin, and
			// a stray wiggle afterwards must not turn it into a selection
			// of the code it was pointing past (gitblame.go).
			if a.blameColumnPress(x, y) {
				return
			}
			// A double-click on a line number toggles the selection of
			// that line (lineselect.go). Ahead of the diagnostic press:
			// the number cells are inside its gutter band, and on a
			// marked line it would claim the second press too. Claimed
			// presses hold lineSelectDragMode so a wiggle with the
			// button still down cannot land as a new press.
			if a.lineNumberPress(x, y) {
				a.dragMode = lineSelectDragMode
				return
			}
			// A press on a diagnosed line's gutter opens its message at
			// once — the mouse door for terminals that report no motion,
			// where the dwell tooltip can never fire (diagtip.go). After
			// the blame press: that column is inside the gutter band and
			// its verb is the more specific one.
			if a.diagGutterPress(x, y) {
				return
			}
			// A press on a change bar opens that hunk's diff at once —
			// the same no-motion door for the change popup
			// (hunktip.go). After the diagnostic press: on a line with a
			// dot, the dot is what the mark cell shows.
			if a.hunkGutterPress(x, y) {
				return
			}
			// A press on a conflict lens button settles that block
			// (conflictview.go). The lens sits past the line's end, where
			// a press would otherwise park the caret at end-of-line, and
			// starts no drag for the blame press's reason.
			if a.conflictLensPress(x, y) {
				return
			}
			a.editorPress(x, y)
			a.dragMode = "editor"
		}
		return
	}

	// Button released — exit any drag mode we were in. A dock drag
	// states a size the user will expect to find again, so it is
	// persisted HERE rather than on every pixel of the drag: one write
	// per gesture, at the moment the gesture is finished.
	if _, wasDock := dockForDragMode(a.dragMode); wasDock {
		a.saveToolLayout()
	}
	// A git log detail drag copies on release (gitLogSelFinish says why).
	if a.dragMode == "gitlogsel" {
		a.gitLogSelFinish()
	}
	// So does a compare / git panel diff drag (diffSelSurfaces)…
	a.diffSelRelease()
	// …and a drag across a markdown preview (mdselect.go), which runs
	// under the editor's own drag mode.
	mdRelease := a.dragMode == "editor" && a.markdownTab() != nil
	if mdRelease {
		a.mdSelCopy(false)
	}
	treeRelease := a.dragMode == treeDragMode
	a.dragMode, a.dragSplitOffset = "", 0
	a.stopAutoScroll()
	// Last, with the gesture fully closed: following a link may switch
	// tabs (mdlinks.go), and a row in the tree opens a file or, dropped on a
	// folder, a question (treedrag.go).
	if mdRelease {
		a.mdLinkRelease(x, y)
	}
	if treeRelease {
		a.treeDragRelease(x, y)
	}
}

// handleMenuMouse processes mouse events while the action menu is open.
// Left-click outside the modal closes it; left-click on a row runs that
// row's action (if it is currently enabled).
func (a *App) handleMenuMouse(x, y int, btn tcell.ButtonMask) {
	if btn&tcell.Button1 == 0 {
		return
	}
	mx, my, mw, mh := a.menuModalRect()
	if x < mx || x >= mx+mw || y < my || y >= my+mh {
		a.closeMenu()
		return
	}
	idx := a.menuItemIndexAt(x, y)
	if idx < 0 {
		return
	}
	items, _, _ := a.menuLayout()
	if items[idx].enabled(a) {
		items[idx].action(a)
	}
}

// wheelOutsideModal routes a wheel event a modal chose not to keep to the
// same targets handleMouse's own wheel branch uses, for a modal whose
// panel shares the screen with live content (the Find-all strip). The
// modal's handler is not handed the event's modifiers, so Shift is read
// from lastShiftAt — which handleMouse stamps before modal dispatch, so
// it covers this event as well as Zellij's split modifier report.
func (a *App) wheelOutsideModal(x, y int, btn tcell.ButtonMask) {
	shift := !a.lastShiftAt.IsZero() && time.Since(a.lastShiftAt) < modifierStickyWindow
	switch {
	case btn&tcell.WheelUp != 0 && shift, btn&tcell.WheelLeft != 0:
		a.scrollAtH(x, y, -wheelCols)
	case btn&tcell.WheelDown != 0 && shift, btn&tcell.WheelRight != 0:
		a.scrollAtH(x, y, wheelCols)
	case btn&tcell.WheelUp != 0:
		a.scrollAt(x, y, -wheelLines)
	case btn&tcell.WheelDown != 0:
		a.scrollAt(x, y, wheelLines)
	}
}

// scrollAt scrolls whichever panel the (x, y) cursor is over.
func (a *App) scrollAt(x, y, delta int) {
	// The wheel turns what is under the pointer and gives nobody the
	// keyboard, so the pane beside answers for the length of the call.
	if a.otherPaneContains(x, y) {
		a.withOtherPane(func() { a.scrollAt(x, y, delta) })
		return
	}
	// A rect test, not a column one: the file tree is a tool window now
	// and can be docked at the BOTTOM, where a column test would claim
	// the whole width of the editor above it.
	if a.sidebarContains(x, y) {
		a.tree.Scroll(delta)
		return
	}
	if a.gitPanel.open && a.gitPanelContains(x, y) {
		a.gitPanelScroll(x, y, delta)
		return
	}
	if a.gitLog.open && a.gitLogContains(x, y) {
		a.gitLogScroll(x, y, delta)
		return
	}
	if a.compare.open && a.comparePanelContains(x, y) {
		a.comparePanelScroll(delta)
		return
	}
	if a.bookPanelContains(x, y) {
		a.bookPanelScroll(delta)
		return
	}
	if a.problemsContains(x, y) {
		a.problemsScroll(delta)
		return
	}
	if a.conflictPanelContains(x, y) {
		a.conflictPanelScroll(delta)
		return
	}
	if a.chatPanelContains(x, y) {
		a.chatPanelScroll(delta)
		return
	}
	if a.term.open && a.termPanelContains(x, y) {
		a.termPanelScroll(delta)
		return
	}
	if a.findAllPinContains(x, y) {
		a.findAllPin.scrollList(a, delta)
		return
	}
	// The fall-through is the EDITOR RECT, not a bare "below the tab bar,
	// above the status bar" row test. The chain of panel tests above
	// happens to cover every tool window today, so the row test was
	// correct only by their exhaustiveness — and each one is a line a new
	// panel has to remember to add, with "the wheel scrolls the file
	// behind me" as the failure. The rect knows which rows AND columns
	// the docks took, so it is right by construction: it is what
	// `editorRect` is for, and what every other call site inside the
	// editor band already asks. See scrollAtH, which had the bug this
	// avoids.
	ex, ey, ew, eh := a.editorRect()
	if ew <= 0 || eh <= 0 || x < ex || x >= ex+ew || y < ey || y >= ey+eh {
		return
	}
	if t := a.activeTabPtr(); t != nil {
		// A preview scrolls by DISPLAY ROWS, which are not buffer
		// lines — hence its own counter and its own clamp.
		if t.IsMarkdownView() {
			a.markdownScroll(t, delta)
			return
		}
		t.Scroll(delta)
	}
}

// scrollAtH scrolls the panel under (x, y) horizontally by delta cells.
// Only the editor has a horizontal axis worth moving — a tree row is a
// single label, a transcript and a terminal strip are wrapped, and both
// git panels ellipsise rather than run off the edge — so this is the one
// surface that answers, and everywhere else the wheel is simply ignored.
//
// It is the EDITOR RECT that decides, not a bare "between the tab bar and
// the status bar" row test: every tool window sits inside that span, and
// the rect is the only thing that knows which columns and rows they took.
// Answering by row alone scrolled the FILE BEHIND whichever panel the
// pointer was over — a chat transcript, a git diff — which reads as the
// wheel doing nothing at all while the document quietly slid sideways
// underneath it. That is the "no call site may assume the editor starts
// at row 1 or runs to the right edge of its band" rule; this one did.
func (a *App) scrollAtH(x, y, delta int) {
	if a.otherPaneContains(x, y) { // see scrollAt
		a.withOtherPane(func() { a.scrollAtH(x, y, delta) })
		return
	}
	// An edited diff pane scrolls its text sideways (diffedit.go); every
	// other pane has nothing to its sides.
	if a.diffEditScrollH(x, y, delta) {
		return
	}
	ex, ey, ew, eh := a.editorRect()
	if ew <= 0 || eh <= 0 || x < ex || x >= ex+ew || y < ey || y >= ey+eh {
		return
	}
	t := a.activeTabPtr()
	if t == nil {
		return
	}
	// A markdown preview is a wrapped document: its rows are built to the
	// pane's width, so there is never anything off to either side. Same
	// refusal soft wrap makes one floor down, made here because MDScroll
	// is the app's counter and ScrollH knows nothing about it.
	if t.IsMarkdownView() {
		return
	}
	t.ScrollH(delta)
}

// tryTreeContextClick opens the right-click context menu when (x, y) lands
// on a tree row. Returns true if it consumed the event so the caller knows
// not to fall back to the main action menu. Right-clicking a node also
// counts as "I'm working here" — the active folder updates so the main
// menu's New File defaults to a sensible target even after the context
// menu closes.
func (a *App) tryTreeContextClick(x, y int) bool {
	sx, sy, sw, sh := a.sidebarRect()
	if sw <= 0 || x < sx || x >= sx+sw || y < sy || y >= sy+sh {
		return false
	}
	n, ok := a.tree.HitTest(x-sx, y-sy)
	if !ok {
		return false
	}
	if n.IsDir {
		a.setActiveFolder(n.Path)
	} else {
		a.setActiveFolder(filepath.Dir(n.Path))
	}
	a.openTreeContext(n, x, y)
	return true
}

// sidebarClick toggles a directory or opens a file when the user clicks a
// row in the file tree. Either action also updates the editor's "active
// folder" so the next New File from the main menu defaults to wherever
// the user is currently focused. Clicking the project-root row only
// resets the active folder — it never toggles the root's expansion
// since the root is always shown and there's no useful "collapsed
// root" state.
//
// The router comes here through sidebarPress and treeDragRelease
// (treedrag.go), which hold the click back until the button is up.
func (a *App) sidebarClick(x, y int) {
	sx, sy, _, _ := a.sidebarRect()
	// The ★ after the project name is the tree's door to the recent
	// folders picker (same verb as ≡ → File → Recent folders…, which
	// stays the keyboard path). Checked before HitTest, which answers
	// "root" for the whole project row and would reset the active folder
	// instead. No focus change: the picker takes the keyboard anyway.
	if a.tree.RecentStarAt(x-sx, y-sy) {
		a.menuRecentFolders()
		return
	}
	if n, ok := a.tree.HitTest(x-sx, y-sy); ok {
		a.sidebarClickNode(n)
	}
}

// sidebarClickNode is a click on the row for n.
func (a *App) sidebarClickNode(n *filetree.Node) {
	// A click is also a focus gesture (the panels' shared rule) and
	// moves the keyboard cursor, so a mouse-then-arrows mix just works.
	a.treeFocus = true
	if n != a.tree.Root {
		a.tree.Selected = n
	}
	if n == a.tree.Root {
		a.setActiveFolder(a.rootDir)
		return
	}
	if n.IsDir {
		a.setActiveFolder(n.Path)
		a.tree.Toggle(n)
		return
	}
	a.setActiveFolder(filepath.Dir(n.Path))
	a.openFile(n.Path)
	a.treeFocus = true // opening gave it to the editor; the click was in here
}

// setActiveFolder records path as the editor's current working folder and
// mirrors it onto the file tree so the matching row renders with the
// "active" highlight. All writes to a.activeFolder go through here.
func (a *App) setActiveFolder(path string) {
	a.activeFolder = path
	if a.tree != nil {
		a.tree.ActiveFolder = path
	}
}

// adoptFileFolder makes the folder holding path the active folder, so
// the next New file lands beside the file just opened — but ONLY when
// that folder belongs to the project. A file outside the root (an LSP
// jump into GOROOT or the module cache, Open file… on ~/.zshrc, a
// session that last ended on such a tab) leaves the active folder where
// it was: its folder is one the tree cannot show, and adopting it would
// arm every ≡ folder verb on it — "Delete folder (fmt)", "Rename folder",
// "Copy folder" — and send New file there.
//
// This is the one gate for "a file's folder becomes active"; openFile
// and restoreSession both go through it rather than each re-deciding.
func (a *App) adoptFileFolder(path string) {
	dir, ok := a.projectFolderFor(filepath.Dir(path))
	if !ok {
		return
	}
	a.setActiveFolder(dir)
}

// projectFolderFor reports whether dir lies inside the project root and,
// when it does, returns it SPELLED THE TREE'S WAY (under copyToRoot).
//
// Two tests, cheapest first:
//
//	dir ── lexically under root? ──yes──▶ dir as given (no syscalls;
//	 │                                    every tree click lands here)
//	 no
//	 ▼
//	EvalSymlinks(dir) under EvalSymlinks(root)? ──no──▶ outside
//	 │ yes
//	 ▼
//	root + Rel(resolved root, resolved dir)
//
// The lexical test runs first so nothing the tree can already name
// changes behaviour — including a symlinked folder INSIDE the project
// whose target lives elsewhere: the tree shows it under the root, so it
// is a project folder whatever it resolves to.
//
// The resolved test is the house confinement rule (symlinks resolved on
// BOTH sides): a language server often answers with the resolved form of
// a path — /private/var/… for a root opened as /var/…, the real
// directory behind a symlinked checkout — and those files are still the
// project's own. Rebuilding the answer under the root's spelling matters
// as much as the yes/no: the tree's active-row highlight and
// hasActiveSubfolder compare paths as strings, so a resolved spelling of
// the root itself would otherwise read as a "subfolder" and arm Delete
// folder on the project.
func (a *App) projectFolderFor(dir string) (string, bool) {
	root := a.copyToRoot()
	if pathInside(dir, root) {
		return dir, true
	}
	rdir, rroot := evalSymlinksOr(dir), evalSymlinksOr(root)
	if !pathInside(rdir, rroot) {
		return "", false
	}
	rel, err := filepath.Rel(rroot, rdir)
	if err != nil {
		return "", false
	}
	return filepath.Join(root, rel), true
}

// evalSymlinksOr resolves p's symlinks, falling back to p itself when it
// can't (a path that vanished between the open and the check). The
// fallback errs toward "outside", which only ever leaves the active
// folder alone — the harmless direction.
func evalSymlinksOr(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// editorPress handles the initial mouse press inside the editor — placing
// the caret, optionally selecting a word on double-click. Image tabs
// have no caret, so the press is dropped.
func (a *App) editorPress(x, y int) {
	tab := a.activeTabPtr()
	if tab == nil || tab.IsImage() {
		return
	}
	// A preview has no caret to place; a double-click there means "edit
	// this line" instead. See markdownPress.
	if tab.IsMarkdownView() {
		a.markdownPress(tab, x, y)
		return
	}
	ex, ey, ew, eh := a.editorRect()
	pos, ok := tab.HitTest(x-ex, y-ey, ew, eh)
	if !ok {
		return
	}

	now := time.Now()
	if a.lastClick.x == x && a.lastClick.y == y && now.Sub(a.lastClick.when) < doubleClickMs {
		a.selectWordAt(tab, pos)
		a.lastClick = clickRecord{} // prevent triple-click from selecting nothing.
		return
	}
	a.lastClick = clickRecord{x: x, y: y, when: now}
	tab.MoveCursorTo(pos, false)
}

// editorDrag extends the selection during a click-drag inside the editor.
// (x, y) is clamped to the editor rect so dragging into another pane still
// extends the selection sensibly. When the mouse passes above or below the
// editor we engage auto-scroll so the user can select content that's not
// yet on screen — same feel as VS Code or any GUI text editor. Image tabs
// drop the drag entirely.
func (a *App) editorDrag(x, y int) {
	tab := a.activeTabPtr()
	if tab == nil || tab.IsImage() {
		return
	}
	// A preview drag selects rendered text (mdselect.go).
	if tab.IsMarkdownView() {
		a.markdownDrag(tab, x, y)
		return
	}
	ex, ey, ew, eh := a.editorRect()

	// Remember where the mouse is so the auto-scroll tick can extend the
	// selection at this column even while the mouse stops moving.
	a.lastDragX = x
	a.lastDragY = y

	// Edge detection: outside the editor's vertical bounds turns on
	// auto-scroll; back inside turns it off.
	switch {
	case y < ey:
		a.startAutoScroll(-1)
	case y >= ey+eh:
		a.startAutoScroll(1)
	default:
		a.stopAutoScroll()
	}

	// Clamp the mouse into the editor and extend the selection there.
	localX := x - ex
	localY := y - ey
	if localX < 0 {
		localX = 0
	}
	if localY < 0 {
		localY = 0
	}
	if localX >= ew {
		localX = ew - 1
	}
	if localY >= eh {
		localY = eh - 1
	}
	pos, ok := tab.HitTest(localX, localY, ew, eh)
	if !ok {
		return
	}
	tab.MoveCursorTo(pos, true)
}

// startAutoScroll begins a timer goroutine that posts autoScrollEvents at
// autoScrollTick intervals so the editor keeps scrolling while the user
// holds the mouse past an edge. dir is -1 (up) or +1 (down). Calling with
// the same direction is a no-op so we don't restart the timer on every
// drag motion event.
func (a *App) startAutoScroll(dir int) {
	if a.autoScrollDir == dir {
		return
	}
	a.stopAutoScroll()
	a.autoScrollDir = dir
	a.autoScrollStop = make(chan struct{})
	stop := a.autoScrollStop
	scr := a.screen
	go func() {
		defer crash.Recover()
		ticker := time.NewTicker(autoScrollTick)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case t := <-ticker.C:
				_ = scr.PostEvent(&autoScrollEvent{when: t})
			}
		}
	}()
}

// stopAutoScroll signals the auto-scroll goroutine to exit (idempotent).
func (a *App) stopAutoScroll() {
	if a.autoScrollStop != nil {
		close(a.autoScrollStop)
		a.autoScrollStop = nil
	}
	a.autoScrollDir = 0
}

// handleAutoScroll runs once per autoScrollEvent: nudge the viewport in the
// armed direction and extend the selection to the edge row at the user's
// last known mouse column. Bails out (and stops the timer) if anything
// suggests the user is no longer drag-selecting (button released, menu
// opened, no active tab).
func (a *App) handleAutoScroll() {
	if a.treeDragging() && a.autoScrollDir != 0 && !a.anyModalOpen() {
		a.treeDragAutoScroll()
		return
	}
	if a.autoScrollDir == 0 || a.dragMode != "editor" || a.anyModalOpen() {
		a.stopAutoScroll()
		return
	}
	tab := a.activeTabPtr()
	if tab == nil {
		a.stopAutoScroll()
		return
	}
	if tab.IsMarkdownView() {
		a.markdownAutoScroll(tab)
		return
	}
	tab.Scroll(a.autoScrollDir)

	ex, _, ew, eh := a.editorRect()
	localX := a.lastDragX - ex
	if localX < 0 {
		localX = 0
	}
	if localX >= ew {
		localX = ew - 1
	}
	localY := eh - 1
	if a.autoScrollDir < 0 {
		localY = 0
	}
	pos, ok := tab.HitTest(localX, localY, ew, eh)
	if !ok {
		return
	}
	tab.MoveCursorTo(pos, true)
}

// selectWordAt selects the word under the buffer position p (or does
// nothing if p sits in whitespace / punctuation).
func (a *App) selectWordAt(tab *editor.Tab, p editor.Position) {
	line := tab.Buffer.LineRunes(p.Line)
	if len(line) == 0 {
		return
	}
	start := p.Col
	if start > len(line) {
		start = len(line)
	}
	for start > 0 && isWordChar(line[start-1]) {
		start--
	}
	end := p.Col
	for end < len(line) && isWordChar(line[end]) {
		end++
	}
	if start == end {
		return
	}
	tab.Anchor = editor.Position{Line: p.Line, Col: start}
	tab.Cursor = editor.Position{Line: p.Line, Col: end}
}

// isWordChar reports whether r is part of a "word" for double-click select.
// Intentionally simple ASCII-ish definition; covers the common cases.
func isWordChar(r rune) bool {
	return r == '_' ||
		(r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9')
}

// -----------------------------------------------------------------------------
// Tab + clipboard actions
// -----------------------------------------------------------------------------

// activeTabPtr returns the currently active *editor.Tab, or nil when there
// are no tabs open.
func (a *App) activeTabPtr() *editor.Tab {
	if a.activeTab < 0 || a.activeTab >= len(a.tabs) {
		return nil
	}
	return a.tabs[a.activeTab]
}

// flash sets a transient status message that displays for statusFlashFor
// before the status bar reverts to the active file's info.
func (a *App) flash(msg string) {
	now := time.Now()
	a.statusMsg = msg
	a.statusUntil = now.Add(statusFlashFor)
	// Every flash is also kept for ≡ Tools ▸ Help ▸ Messages…
	// (helpmenu.go, N-134): the slot above is overwritten by the next.
	a.logFlash(msg, now)
}

// welcomeIfQuiet greets a new workspace, but only when startup has
// nothing more important to say.
//
// The guard is the point. userconfig deliberately REPORTS a typo'd key
// rather than ignoring it — a silently dropped value is one the user
// believes is in effect — and loadUserConfig flashes that report. An
// unconditional greeting here overwrote it, which made the whole
// contract a no-op: the reader never saw the message, and the setting
// they misspelled stayed quietly inactive.
func (a *App) welcomeIfQuiet() {
	if a.statusMsg != "" {
		return
	}
	a.flash("Welcome — click a file to open · click  ≡  for the menu")
}

// OpenFile opens the file at path in a new tab — or switches to it if
// it is already open. Exported so main.go can seed the editor with the
// file the user named on the command line ("ced foo.go"). Thin
// wrapper around openFile so internal callers keep using the lowercase
// name and the public surface stays small.
//
// It runs between New and Run, outside both of their recovers, so it
// carries its own: a panic opening the command-line file must still hand
// the terminal back.
//
// The file's row is also selected in the tree, its folders opened and
// scrolled to (N-133). A file argument roots the editor at its
// REPOSITORY now, not its folder, and `ced internal/app/x.go` used to
// open with x.go's siblings filling the tree; without the reveal the
// same command would show the repo's top level and leave the user to
// dig back down. Quieter than RevealPath on purpose — no sidebar forced
// open over a restored layout, no focus taken from the buffer, no flash
// over "Restored N tabs" — and a file that doesn't exist yet (the
// new-file intent) simply has no row to select.
func (a *App) OpenFile(path string) {
	defer a.recoverRun()
	a.openFile(path)
	if abs, err := filepath.Abs(path); err == nil {
		if _, ok := a.tree.Reveal(abs); ok {
			a.ensureTreeSelectionVisible()
		}
	}
}

// openFile opens the file at path in a new tab — or switches to it if it is
// already open in another tab. Errors are surfaced as a flash message.
// The file's parent becomes the active folder so the next New File from
// the main menu lands next to it — when that parent is inside the
// project. A file outside the root keeps the active folder where it was
// (adoptFileFolder), whichever door opened it.
func (a *App) openFile(path string) {
	// Tabs are keyed by absolute path everywhere downstream — the
	// LSP diagnostics map, the diff cache, the open-tab dedupe — so
	// normalize a relative path (a CLI arg like "ced foo.go") here,
	// at the single entry point, rather than teaching every consumer
	// to cope. New() already anchored rootDir, so tree-driven opens
	// arrive absolute and this is a no-op for them.
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	// Snapshot the departure point for the navigation history up front,
	// but record it only on the success paths below — a failed open
	// moves nothing, and a recorded entry would then make Go back a
	// no-op press. Same-path opens (re-clicking the active file in the
	// tree) aren't navigation, so they don't record.
	from, hasFrom := a.currentNavLoc()
	hasFrom = hasFrom && from.path != path
	// The guard lives HERE, at the single entry point, rather than in
	// the callers that can reach outside the root: go-to-definition,
	// implementation, references, workspace symbols, Recent files,
	// remote opens and Open file… all funnel through openFile, and a
	// per-door wrapper is a door someone forgets.
	a.adoptFileFolder(path)
	for i, t := range a.tabs {
		if t.Path == path {
			if hasFrom {
				a.recordNav(from)
			}
			a.activeTab = i
			a.settleSplit()
			a.listsYieldKeys() // see treenav.go's focus rules
			a.touchRecentFile(path)
			return
		}
	}
	t, err := editor.NewTab(path)
	if err != nil {
		a.flash(fmt.Sprintf("Error: %v", err))
		return
	}
	if hasFrom {
		a.recordNav(from)
	}
	a.wireTab(t)
	a.tabs = append(a.tabs, t)
	a.activeTab = len(a.tabs) - 1
	a.settleSplit()
	a.listsYieldKeys() // see treenav.go's focus rules
	// After the tab exists, so the ring only ever names files the editor
	// actually got open — a NewTab that failed above returned already.
	a.touchRecentFile(path)
	// A NEW tab is a use of its folder (recentlocations.go). Only here,
	// not on the switch-to-an-open-tab path above: flipping between two
	// tabs is not working in two more places, and counting it would let
	// tab churn outvote where files actually get opened.
	a.noteFolderUse(filepath.Dir(path))
	a.announceTab(t)
	a.flash(fmt.Sprintf("Opened %s", filepath.Base(path)))
}

// wireTab attaches the app-owned decoration sources and per-tab
// preferences to a freshly-created Tab and kicks off its first diff.
// Everything a tab needs BEFORE it joins a.tabs.
//
// It exists because openFile is no longer the only way a tab is born —
// session restore (folder.go) creates them too — and a second copy of
// this wiring would drift: a tab opened one way would quietly lack the
// git gutter, or the word highlight, or a plugin's marks. One writer,
// two callers.
func (a *App) wireTab(t *editor.Tab) {
	// Wire the diff gutter in and kick off the first diff so marks
	// appear as soon as the async result lands, not at the next tick.
	a.wireView(t)
	// The conflict scan's marker length rides along too: a file whose
	// gitattributes set conflict-marker-size, opened mid-conflict, must
	// scan at that length from its first frame (conflictview.go).
	t.SetConflictMarkerSize(a.conflictMarkerSizeFor(t.Path))
	// Parse it once now so a file that is already broken opens with its
	// mark showing. The debounce only ever fires after an EDIT, so
	// without this a user could open a malformed config, read it, and
	// never be told — the one case the feature exists for.
	a.validateTab(t)
	// Hand back the bookmarks parked for this file when it was last
	// closed (or loaded from the session), re-anchored against it as it
	// reads now (bookmarks.go).
	a.adoptBookmarks(t)
	a.requestFileDiff(t.Path)
	// Blame the newly opened file too, but only while the layer is on —
	// this is a fork per file, unlike the diff, and nobody has asked to
	// see authorship until they switch it on.
	if a.blameOn {
		a.requestFileBlame(t)
	}
}

// wireView is the part of wireTab that belongs to a view and not to its
// file: a second view of an open file needs it as well (panes.go).
func (a *App) wireView(t *editor.Tab) {
	doc := t.Doc // not t: two views of a file trade places (SwapViews)
	t.MDPictureFor = func(dest string, maxCols int) (string, int, int, bool) {
		return a.pagePicture(doc.Path, dest, maxCols)
	}
	// The diagnostics source registers after git so on a line that is
	// both changed and broken, the diagnostic dot wins the mark cell.
	// Precedence in the single gutter cell runs git < plugin < LSP: a
	// plugin's mark outranks the ambient git change bar because the
	// user installed it deliberately, and loses to gopls because a
	// compile error is the more urgent thing to say. See plugindeco.go.
	// ced's own syntax check slots between git and plugin: a file that
	// does not parse is a fact about the code rather than an ambient
	// note about which lines you touched, but both of the sources above
	// it are more specific. See validate.go.
	// The blame source rides with them: it paints no spans and claims no
	// mark cell, so its position in the precedence order is irrelevant —
	// what it owns is the annotation column, which nothing else asks for.
	// The struct-tag spell check sits just above git and below every
	// diagnostic producer: it paints no gutter mark, and where a real
	// diagnostic underlines the same cells, the diagnostic's colour should
	// win. See spellcheck.go.
	t.DecoSources = append(t.DecoSources,
		gitDiffSource{app: a}, gitBlameSource{app: a},
		spellSource{app: a},
		validateSource{app: a},
		pluginDecoSource{app: a}, lspDiagSource{app: a},
		// Merge-conflict washes and lenses (conflictview.go). Last of
		// the app's sources: its row washes and verb buttons belong to
		// nobody else, and its marker-row span should sit over the
		// diagnostics a compiler raises about the marker itself.
		conflictSource{app: a})
	// The matching-word highlight is a built-in source gated by a per-tab
	// flag, so the preference has to ride along at open time (wordhl.go).
	t.WordHighlight = a.wordHLEnabled
}

// announceTab tells the integrations a document is now open. The other
// half of wireTab, split off because these three all want a tab that is
// already IN a.tabs — a provider's marks arrive asynchronously and must
// land on a tab the render walk can find.
func (a *App) announceTab(t *editor.Tab) {
	a.lspOpenDoc(t)
	a.copilotOpenDoc(t)
	// Fire the plugin "open" event last, once the tab is fully wired:
	// a provider's marks arrive asynchronously and land on a tab that
	// already has its decoration source attached.
	a.pluginsOnEvent(plugins.EventOpen, t)
}

// saveActiveTab writes the active tab's buffer to disk.
func (a *App) saveActiveTab() {
	a.saveTabAt(a.activeTab)
}

// saveTabAt saves the tab at idx. Returns true on success, false on
// any kind of failure (no tab, untitled, IO error). Failures flash a
// status message so the caller doesn't have to. Pulled out from
// saveActiveTab so the dirty-close modal can save a specific tab and
// branch on success — saving and then closing must not eat the user's
// work when the save itself failed.
func (a *App) saveTabAt(idx int) bool {
	if idx < 0 || idx >= len(a.tabs) {
		return false
	}
	tab := a.tabs[idx]
	return a.saveTab(tab, func(app *App) { app.saveTabAt(app.tabIndexOf(tab)) })
}

// saveTab is saveTabAt for a gesture that is more than the save: again is that
// gesture. It runs when the save was stopped by a question (the file changed on
// disk, the text doesn't fit the file's encoding) and the user's answer is to
// write it.
//
// The answer can come much later: "Compare" leaves the question open behind the ⚠
// on the tab. So again finds its tab by pointer. An index would by then name
// whatever file has moved into that slot, and write that one.
func (a *App) saveTab(tab *editor.Tab, again func(*App)) bool {
	if tab.Path == "" {
		a.flash("Saving untitled tabs is not supported yet")
		return false
	}
	// Interception point B (reconcile.go): if the file grew newer than
	// the copy this tab loaded, the write is aborted and the clobber
	// prompt is raised instead, with this very save armed to re-run if
	// the user answers "Keep mine". Reporting failure is correct — the
	// caller (dirty-close, save-all-and-quit) must not proceed as though
	// the bytes landed.
	if !a.saveGuard(tab, again) {
		return false
	}
	if err := tab.Save(); err != nil {
		// A Windows-1252 file holding a character it can't write is a
		// question, not a failure (encoding.go).
		if a.offerUTF8Save(tab, err, again) {
			return false
		}
		a.flash(fmt.Sprintf("Save failed: %v", err))
		return false
	}
	a.refreshGitStatus()
	a.requestFileDiff(tab.Path)
	// A save is the one moment blame can change without the buffer
	// moving — `git blame --contents` compares against history, and a
	// commit made in the pane next door lands here as new authorship for
	// lines the settle timer would never re-ask about.
	if a.blameOn {
		a.requestFileBlame(tab)
	}
	a.lspDidSave(tab)
	// Saving a file under ~/.config/ced/themes re-reads the registry and
	// repaints — the save-to-preview loop that stands in for a settings
	// modal (theme.go). A no-op for every other path.
	a.themeAfterSave(tab.Path)
	// Saving one of the spell check's word lists re-reads them, so a word
	// added by hand stops being flagged at once (spellcheck.go).
	a.spellAfterSave(tab.Path)
	a.flash(fmt.Sprintf("Saved %s", filepath.Base(tab.Path)))
	// Format-on-save runs after the disk write succeeds, so a broken
	// formatter never blocks the user's save from landing. The
	// formatter (when configured + trusted, or the builtin Go pass)
	// reloads the buffer asynchronously via formatDoneEvent — see
	// format.go. Explicit saves are loud: prompts and flashes allowed.
	a.runFormatOnSave(a.tabIndexOf(tab), false)
	// Plugin save hooks run after the write lands, same reasoning as
	// format-on-save: a broken hook must never stop the user's save
	// from reaching disk.
	a.pluginsOnEvent(plugins.EventSave, tab)
	return true
}

// saveAllDirty walks every open tab and saves each dirty one. Returns
// true when every dirty tab saved successfully — used by the quit flow
// to decide whether it's safe to actually exit. The first failure
// short-circuits because there's no point cascading more failed saves
// past one we've already flashed about, and the user needs to react to
// the first error before deciding what to do with the rest.
func (a *App) saveAllDirty() bool {
	for i, tab := range a.tabs {
		if !tab.Dirty {
			continue
		}
		if !a.saveTabAt(i) {
			return false
		}
	}
	return true
}

// dirtyTabCount returns the number of tabs with unsaved changes.
// Used by the quit flow to decide whether to skip the modal entirely.
func (a *App) dirtyTabCount() int {
	n := 0
	for _, tab := range a.tabs {
		if tab.Dirty {
			n++
		}
	}
	return n
}

// requestCloseTab closes the tab at idx. A clean tab closes immediately;
// a dirty tab opens the unsaved-changes modal so the user can pick
// Save / Discard / Cancel. The Save path saves the buffer first and only
// closes the tab on success — a save error would otherwise silently lose
// the user's work.
func (a *App) requestCloseTab(idx int) {
	if idx < 0 || idx >= len(a.tabs) {
		return
	}
	tab := a.tabs[idx]
	if !tab.Dirty {
		a.closeTab(idx)
		return
	}
	name := filepath.Base(tab.Path)
	if name == "" || name == "." {
		name = "untitled"
	}
	// The callbacks resolve the TAB, not the index they were opened with
	// (N-121f): something can close a tab to this one's left while the
	// dialog is up — the cats Move-to-split answer does — and a captured
	// index would then make Discard close a DIFFERENT tab. A tab that is
	// gone by then has nothing left to save or close.
	a.openDirtyClose(
		"Unsaved changes",
		name+" has unsaved changes.",
		func(app *App) { app.saveThenClose(tab) },
		func(app *App) {
			if i := app.tabIndexOf(tab); i >= 0 {
				app.closeTab(i)
			}
		},
	)
}

// saveThenClose saves tab and closes it: ≡ File "Save & close tab", and the Save of
// requestCloseTab's dialog. It is a save like any other, so Go is formatted, and a
// theme or a word list is read again.
//
// A save that failed has said so, and the tab stays for the user to react. One that
// was stopped by a question runs the whole gesture again once the answer is to write
// it: a file saved and still open is not what was asked for. The tab needn't be the
// active one by then. Another ced can hand over a file to open while the question is
// up (remote.go).
func (a *App) saveThenClose(tab *editor.Tab) {
	if a.tabIndexOf(tab) < 0 {
		return
	}
	if a.saveTab(tab, func(app *App) { app.saveThenClose(tab) }) {
		a.closeTab(a.tabIndexOf(tab))
	}
}

// undoTrimAfterEvent flashes, once per tab, when its undo history has
// begun dropping its oldest steps (editor.Tab.TakeUndoTrimNotice). Asked
// of every tab, not just the active one: a workspace edit can fill a
// background tab's history, and the notice should come when it happens.
func (a *App) undoTrimAfterEvent() {
	for _, t := range a.tabs {
		if t.TakeUndoTrimNotice() {
			entries, bytes := editor.UndoCaps()
			name := filepath.Base(t.Path)
			if t.Path == "" {
				name = "untitled"
			}
			a.flash(fmt.Sprintf("%s: undo history is full — its oldest steps are now dropped (keeps %d steps, %dMB)",
				name, entries, bytes>>20))
			return
		}
	}
}

// closeTab removes the tab at idx without any dirty-check.
func (a *App) closeTab(idx int) {
	if idx < 0 || idx >= len(a.tabs) {
		return
	}
	// Drop the closed file's cached diff — openFile dedupes by path,
	// so no other tab can still be showing it. Same for the LSP
	// bookkeeping, which also tells the server the document is gone.
	delete(a.fileDiffs, a.tabs[idx].Path)
	// Same for ced's own syntax findings: keyed by path, they would
	// otherwise be painted straight back onto a reopened file from a
	// cache whose revision happens to line up again (validate.go).
	a.validateForget(a.tabs[idx].Path)
	a.lspCloseDoc(a.tabs[idx].Path)
	a.copilotCloseDoc(a.tabs[idx].Path)
	// Closing the tab is the gesture that means "I'm done with this
	// file", so it is what releases a `ced --wait` client blocked on it
	// (remote.go). A save deliberately doesn't: $EDITOR callers expect
	// the editor to be finished, not merely to have written once.
	a.releaseRemote(a.tabs[idx].Path)
	// A closed tab takes its undo stack with it, so a multi-file edit that
	// touched this file can no longer be unwound as one gesture. Dropping
	// the journal is the honest answer — a group that silently skipped a
	// participant is exactly the half-applied refactor it exists to prevent
	// (workspaceedit.go).
	a.wsForgetTab(a.tabs[idx])
	// Likewise the disk-conflict record: keyed by tab pointer, it would
	// otherwise outlive the buffer it describes (reconcile.go).
	a.reconcileForgetTab(a.tabs[idx])
	// And its tab-group membership, also keyed by pointer; an ad-hoc
	// group losing its last tab goes with it (tabgroups.go).
	a.tabGroupsForgetTab(a.tabs[idx])
	// Its bookmarks go back to the parked map, by path, to be handed to
	// the file again when it reopens (bookmarks.go).
	a.parkBookmarks(a.tabs[idx])
	// A pinned Find-all list of this file goes with it: its rows would have
	// nothing left to point at. Before the tab leaves the strip, while the
	// tint it borrowed can still be handed back.
	if p := a.findAllPin; p != nil && p.file == a.tabs[idx] {
		a.dropFindAllPin()
	}
	// And a completion popup anchored into the buffer that is about to
	// disappear. completionSync would close it on the next event anyway,
	// but the list would draw once against a tab that no longer exists
	// in between (completion.go).
	if a.completion.open && a.completion.path == a.tabs[idx].Path {
		a.completionClose()
	}
	// A pane beside this one that shows the file loses it too, and with it
	// its reason to be there (panes.go).
	a.splitForgetTab(a.tabs[idx])
	a.tabs = append(a.tabs[:idx], a.tabs[idx+1:]...)
	// A tab closed to the LEFT of the active one shifts it down a slot;
	// without following it, the view jumped to the active tab's right
	// neighbour (closing a background tab by its × switched files).
	// Closing the active tab itself keeps the index, so its right
	// neighbour takes over — the usual tab-strip behaviour.
	if idx < a.activeTab {
		a.activeTab--
	}
	if a.activeTab >= len(a.tabs) {
		a.activeTab = len(a.tabs) - 1
	}
	if a.activeTab < 0 {
		a.activeTab = 0
	}
	a.splitAfterClose()
}

// copySelection puts the active tab's selection on the system clipboard
// (via OSC 52) and into the editor's internal clipboard.
func (a *App) copySelection() {
	tab := a.activeTabPtr()
	if tab == nil || !tab.HasSelection() {
		return
	}
	txt := tab.SelectionText()
	a.clipBuf = txt
	a.clipKind = clipText
	if err := clipboard.CopyToSystem(txt); err != nil {
		a.flash("Copied (system clipboard unavailable)")
		return
	}
	a.flash("Copied")
}

// cutSelection copies the selection then deletes it.
func (a *App) cutSelection() {
	tab := a.activeTabPtr()
	if tab == nil || !tab.HasSelection() {
		return
	}
	a.copySelection()
	tab.DeleteSelection()
}

// pasteClipboard inserts the editor's internal clipboard at the cursor.
// We can't read the system clipboard from a TUI, so external pastes have
// to come in through the user's terminal paste (Cmd-V / right-click paste).
func (a *App) pasteClipboard() {
	tab := a.activeTabPtr()
	if tab == nil {
		return
	}
	if a.clipBuf == "" {
		a.flash("Internal clipboard empty — paste from your terminal (Cmd-V)")
		return
	}
	tab.InsertString(a.clipBuf)
}

// -----------------------------------------------------------------------------
// Action menu
// -----------------------------------------------------------------------------

// openMenu shows the action modal. While it is up, the editor doesn't
// receive typed keys, and clicks outside the modal dismiss it. We pre-
// select the first enabled action row so Down/Up/Enter keyboard
// navigation has somewhere sensible to start — deliberately NOT a
// section header, so a reflex Enter runs an action rather than folding
// the first section.
func (a *App) openMenu() {
	a.closeAllModals()
	a.menuOpen = true
	a.menuScroll = 0
	a.hoveredMenuRow = -1
	items, _, _ := a.menuLayout()
	for i, it := range items {
		if !it.header && it.enabled(a) {
			a.hoveredMenuRow = i
			a.menuEnsureHoveredVisible()
			return
		}
	}
}

// menuMoveSelection advances hoveredMenuRow to the next (dir=+1) or
// previous (dir=-1) enabled menu item, wrapping around at the ends so the
// list feels continuous. Disabled items and dividers are skipped. If no
// item is currently enabled hoveredMenuRow stays -1.
func (a *App) menuMoveSelection(dir int) {
	items, _, _ := a.menuLayout()
	n := len(items)
	if n == 0 {
		return
	}
	start := a.hoveredMenuRow
	if start < 0 {
		// No current selection — start one step before the first row (for
		// Down) or one past the last (for Up) so the loop lands on the
		// first/last enabled item.
		if dir > 0 {
			start = -1
		} else {
			start = n
		}
	}
	for i := 1; i <= n; i++ {
		idx := ((start+dir*i)%n + n) % n
		if items[idx].enabled(a) {
			a.hoveredMenuRow = idx
			// Keyboard navigation must be able to reach rows the clamped
			// modal has scrolled out of view (wrap-around included).
			a.menuEnsureHoveredVisible()
			return
		}
	}
	a.hoveredMenuRow = -1
}

// menuActivate runs the currently-highlighted menu item, if any. It's the
// keyboard-Enter equivalent of clicking a row.
func (a *App) menuActivate() {
	items, _, _ := a.menuLayout()
	if a.hoveredMenuRow < 0 || a.hoveredMenuRow >= len(items) {
		return
	}
	item := items[a.hoveredMenuRow]
	if !item.enabled(a) {
		return
	}
	item.action(a)
}

// closeMenu hides the action modal without running any action.
func (a *App) closeMenu() {
	a.menuOpen = false
	a.hoveredMenuRow = -1
	a.menuScroll = 0
}

// updateMenuHover sets hoveredMenuRow to the index of the enabled menu row
// at (x, y), or to -1 when the mouse is over a disabled row, a divider, the
// title, or anywhere outside the modal.
func (a *App) updateMenuHover(x, y int) {
	a.hoveredMenuRow = -1
	idx := a.menuItemIndexAt(x, y)
	if idx < 0 {
		return
	}
	items, _, _ := a.menuLayout()
	if items[idx].enabled(a) {
		a.hoveredMenuRow = idx
	}
}

// hasTab reports whether there is an active tab to act on.
func (a *App) hasTab() bool { return a.activeTabPtr() != nil }

// hasSavableTab reports whether the active tab is one we can persist —
// it must exist, have a path on disk, and not be a read-only image
// preview. Used by Save and Save & Close.
func (a *App) hasSavableTab() bool {
	t := a.activeTabPtr()
	return t != nil && t.Path != "" && !t.IsImage()
}

// hasFileTab reports whether the active tab is backed by a real file
// (text or image). Used by Rename / Delete which act on the file
// regardless of how the tab is rendered.
func (a *App) hasFileTab() bool {
	t := a.activeTabPtr()
	return t != nil && t.Path != ""
}

// hasSelection reports whether the active tab has a non-empty selection.
func (a *App) hasSelection() bool {
	t := a.activeTabPtr()
	return t != nil && t.HasSelection()
}

// hasCommentableTab reports whether the active tab is editable text with a
// known single-line comment marker.
func (a *App) hasCommentableTab() bool {
	t := a.activeTabPtr()
	if t == nil || t.IsImage() {
		return false
	}
	_, ok := editor.LineCommentPrefix(t.Path)
	return ok
}

// hasClipboard reports whether the editor's internal clipboard has content
// to paste.
func (a *App) hasClipboard() bool { return a.clipBuf != "" }

// hasEditableTab reports whether the active tab is editable text — the
// gate for line-editing actions (duplicate / move line).
func (a *App) hasEditableTab() bool {
	t := a.activeTabPtr()
	return t != nil && !t.IsImage()
}

// menuDuplicateLines duplicates the cursor's line (or the selected line
// block) below itself — the menu twin of Ctrl-D.
func (a *App) menuDuplicateLines() {
	a.closeMenu()
	if t := a.activeTabPtr(); t != nil {
		t.DuplicateLines()
	}
}

// menuMoveLinesUp shifts the current line block up one row — the menu
// twin of Alt-Up.
func (a *App) menuMoveLinesUp() {
	a.closeMenu()
	if t := a.activeTabPtr(); t != nil {
		t.MoveLines(-1)
	}
}

// menuMoveLinesDown shifts the current line block down one row — the
// menu twin of Alt-Down.
func (a *App) menuMoveLinesDown() {
	a.closeMenu()
	if t := a.activeTabPtr(); t != nil {
		t.MoveLines(1)
	}
}

// hasUndo reports whether menuUndo has anything to undo: the last file move
// while that is what it means (moveundo.go), else the active tab's text. Used
// to enable / disable the Undo row in the action menu.
func (a *App) hasUndo() bool {
	t := a.activeTabPtr()
	return a.moveClaimsUndo() || (t != nil && t.CanUndo())
}

// hasRedo reports whether the active tab has anything to redo.
func (a *App) hasRedo() bool {
	t := a.activeTabPtr()
	return t != nil && t.CanRedo()
}

// hasRevert reports whether the active tab differs from its on-open
// (or last-reload) baseline — i.e. there is something to revert.
func (a *App) hasRevert() bool {
	t := a.activeTabPtr()
	return t != nil && t.CanRevert()
}

// menuUndo rolls the active tab back one undo step, or, while the tree has
// the keyboard and a move is the last thing that happened, takes the move back
// (moveundo.go).
func (a *App) menuUndo() {
	a.closeMenu()
	if a.moveClaimsUndo() {
		a.undoMove()
		return
	}
	t := a.activeTabPtr()
	if t == nil {
		return
	}
	// A multi-file edit claims the press when the cursor is in one of the
	// files it touched. Undoing just this tab would roll back one file of a
	// rename and leave the rest — a half-applied refactor with nothing on
	// screen to say so. When the group no longer holds together it degrades
	// LOUDLY and falls through, because an undo that does nothing reads as
	// broken. See workspaceedit.go.
	if a.wsGroupClaimsUndo(t) {
		ok, moved := a.wsGroupValid()
		if ok {
			a.undoWorkspaceGroup()
			return
		}
		a.wsDegradeToTabUndo(moved)
	}
	if !t.Undo() {
		a.flash("Nothing to undo")
	}
}

// menuRedo re-applies the most recently undone step.
func (a *App) menuRedo() {
	a.closeMenu()
	t := a.activeTabPtr()
	if t == nil {
		return
	}
	// The mirror of menuUndo's claim, so a redo can't re-apply a rename in
	// one file while the other eleven stay unwound.
	if a.wsGroupClaimsRedo(t) {
		ok, moved := a.wsGroupValid()
		if ok {
			a.redoWorkspaceGroup()
			return
		}
		a.wsDegradeToTabUndo(moved)
	}
	if !t.Redo() {
		a.flash("Nothing to redo")
	}
}

// menuRevert rewinds the active tab all the way back to the buffer
// state we captured the moment the file was opened (or last reloaded).
// The pre-revert state goes onto the undo stack so an accidental click
// is recoverable with one Undo.
func (a *App) menuRevert() {
	a.closeMenu()
	t := a.activeTabPtr()
	if t == nil {
		return
	}
	if !t.RevertFile() {
		a.flash("File matches its on-open state — nothing to revert")
		return
	}
	a.flash("Reverted to on-open state — Undo to recover")
}

// runCustomAction executes the custom action at idx. When the action
// declares prompts, the form modal opens first and the shell command
// runs only after the user submits — values are exported as KEY=VALUE
// env vars named after each prompt's Key. When prompts is empty the
// command runs immediately (the historical behaviour) and the action
// requires an open tab so $FILE / $FILENAME aren't blank.
//
// Either path runs in a goroutine so a slow scp / ssh can't freeze
// the UI; completion fires a customActionDoneEvent the main loop
// turns into a flash on success or an info modal on failure.
func (a *App) runCustomAction(idx int) {
	a.closeMenu()
	if idx < 0 || idx >= len(a.customActions) {
		return
	}
	act := a.customActions[idx]

	// No "is a file open?" guard: custom actions are user-defined
	// shell, and we don't second-guess what their command line
	// needs. A $FILE-dependent command run without a tab open will
	// fail with a real error and route through the info modal,
	// which is more honest than disabling actions like
	// "brew upgrade ..." that don't touch FILE at all.
	if len(act.Prompts) == 0 {
		a.execCustomAction(act, nil)
		return
	}

	a.openForm(act.Label, act.Prompts, func(app *App, values map[string]string) {
		app.execCustomAction(act, values)
	})
}

// customActionTimeout bounds one custom action's shell. See
// execCustomAction for why it is so long.
const customActionTimeout = time.Hour

// execCustomAction is the actual shell-out. Pulled out of
// runCustomAction so both the prompt-less and prompted paths share
// the env-var, logging, and event-posting wiring without diverging.
func (a *App) execCustomAction(act customactions.Action, promptValues map[string]string) {
	vars := a.captureActionVars()
	env := append(os.Environ(), vars.envSlice()...)
	env = append(env, promptValuesEnv(act.Prompts, promptValues)...)

	a.flash(act.Label + "…")
	scr := a.screen
	go func() {
		defer crash.Recover()
		started := time.Now()
		// Detached (N-122): an action that runs `ssh` / `scp` can no
		// longer prompt on ced's terminal — it fails and the prompt
		// text lands in the info modal. The cap is an hour because an
		// action is the user's own shell ("brew upgrade" is slow); it
		// is there for one that will never finish. Not ended by Close:
		// like a git write, it may be changing things.
		ctx, cancel := context.WithTimeout(context.Background(), customActionTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "sh", "-c", act.Command)
		child.Detach(cmd)
		cmd.Env = env
		out, runErr := cmd.CombinedOutput()
		duration := time.Since(started)

		// Always log — success or failure — so the user can scroll
		// back through actions.log when something goes sideways.
		// Best-effort: a log-write failure must not eat the action's
		// real error.
		_ = customactions.AppendLog(customactions.LogPath(), customactions.RunRecord{
			Time:     started,
			Duration: duration,
			Label:    act.Label,
			Command:  act.Command,
			File:     vars.File,
			Filename: vars.Filename,
			ExitErr:  runErr,
			Output:   out,
		})

		postResult(scr, &customActionDoneEvent{
			when:   time.Now(),
			label:  act.Label,
			err:    runErr,
			output: out,
		})
	}()
}

// menuSave runs the Save action and dismisses the menu.
func (a *App) menuSave() {
	a.closeMenu()
	a.saveActiveTab()
}

// menuSaveAndClose saves the active tab and then closes it. If the save
// fails the close is aborted so we don't lose the user's edits.
func (a *App) menuSaveAndClose() {
	a.closeMenu()
	if tab := a.activeTabPtr(); tab != nil && tab.Path != "" {
		a.saveThenClose(tab)
	}
}

// menuClose closes the active tab via the same dirty-tab confirmation flow
// used by clicking the × on the tab.
func (a *App) menuClose() {
	a.closeMenu()
	a.requestCloseTab(a.activeTab)
}

// menuCopy copies the current selection.
func (a *App) menuCopy() {
	a.closeMenu()
	a.copySelection()
}

// menuSelectAll selects the whole active file — the ≡ / palette door onto
// selectAllInFile.
func (a *App) menuSelectAll() {
	a.closeMenu()
	a.selectAllInFile()
}

// selectAllInFile selects the entire buffer of the active tab. It is the
// one implementation behind the ≡ Edit and File rows, the palette entry
// and the editor's right-click row, so they can never disagree about what
// "all" covers. Tab.SelectAll drops secondary carets itself.
//
// Refuses the same tabs hasSelectableTab dims: an image has no buffer, and
// a markdown preview has no visible caret or selection — a selection made
// there would silently become the argument of the next Cut the moment the
// user flipped back to source.
func (a *App) selectAllInFile() {
	if !a.hasSelectableTab() {
		return
	}
	a.activeTabPtr().SelectAll()
}

// hasSelectableTab reports whether the active tab is a text buffer
// currently shown as source, i.e. one where a selection is both possible
// and visible. See selectAllInFile for why a preview doesn't qualify.
func (a *App) hasSelectableTab() bool {
	t := a.activeTabPtr()
	return t != nil && !t.IsImage() && t.Buffer != nil && !t.IsMarkdownView()
}

// menuCut cuts the current selection.
func (a *App) menuCut() {
	a.closeMenu()
	a.cutSelection()
}

// menuPaste pastes the editor's internal clipboard at the cursor.
func (a *App) menuPaste() {
	a.closeMenu()
	a.pasteClipboard()
}

// menuToggleLineComment comments or uncomments the active line selection.
func (a *App) menuToggleLineComment() {
	a.closeMenu()
	tab := a.activeTabPtr()
	if tab == nil || tab.IsImage() {
		return
	}
	changed, ok := tab.ToggleLineComment()
	if !ok {
		a.flash("No line comment syntax for this file")
		return
	}
	if !changed {
		a.flash("No non-blank lines to comment")
		return
	}
	a.flash("Toggled line comment")
}

// menuRefreshTree is the ≡ View "Refresh file tree" row — the menu twin
// of the tree popup's Refresh row (ctxRefreshTree), so a terminal that
// swallows right-click still has a door.
func (a *App) menuRefreshTree() {
	a.closeMenu()
	a.refreshTreeVerb()
}

// ctxRefreshTree is the tree popup's Refresh row. The clicked node is
// ignored: a refresh is about the whole tree, and a partial one would
// leave git marks and the finder index disagreeing with the rows above.
func ctxRefreshTree(a *App, _ *filetree.Node) {
	a.refreshTreeVerb()
}

// refreshTreeVerb forces, on demand, the pipeline the 10s background tick
// runs (refreshTreeNow): tree rows (expansion kept), git status, finder
// index, and open tabs reconciled with disk. The tick covers the common
// case; this is for the moment something outside ced (a git checkout, a
// generator, an scp) just wrote files and waiting up to ten seconds reads
// as "ced didn't notice". The whole pipeline rather than tree.Refresh
// alone, because a tree that shows a new file while its tab, git mark and
// finder entry stay stale is a worse kind of out-of-date.
func (a *App) refreshTreeVerb() {
	a.refreshTreeNow()
	a.flash("File tree refreshed")
}

// menuToggleSidebar shows or hides the file explorer panel. The editor and
// tab bar reflow to fill the freed cells when the panel is hidden, and
// snap back when it returns.
func (a *App) menuToggleSidebar() {
	a.closeMenu()
	// Through the tool layer, so showing the tree claims its edge from
	// whatever else was there and the change is remembered for this
	// project. See toolwindow.go.
	a.toggleTool(toolProject)
}

// sidebarToggleLabel returns the label the toggle row should display given
// the current sidebar state. Drawn dynamically by drawMenu.
func (a *App) sidebarToggleLabel() string {
	if a.sidebarShown {
		return "Hide file explorer"
	}
	return "Show file explorer"
}

// menuQuit exits the editor. When any tab has unsaved changes, opens the
// dirty-close modal so the user can pick Save (save all then quit),
// Discard (quit anyway), or Cancel. With no dirty tabs we exit straight
// away.
func (a *App) menuQuit() {
	a.closeMenu()
	a.afterFileJobs((*App).quitAskingToSave)
}

// quitAskingToSave quits, by way of the unsaved-changes dialog when a tab needs
// it.
func (a *App) quitAskingToSave() {
	dirty := a.dirtyTabCount()
	if dirty == 0 {
		a.quit = true
		return
	}
	var message string
	if dirty == 1 {
		// Find the one dirty tab so we can name it in the modal.
		for _, tab := range a.tabs {
			if tab.Dirty {
				name := filepath.Base(tab.Path)
				if name == "" || name == "." {
					name = "untitled"
				}
				message = name + " has unsaved changes. Save before quitting?"
				break
			}
		}
	} else {
		message = fmt.Sprintf("%d files have unsaved changes. Save all before quitting?", dirty)
	}
	a.openDirtyClose(
		"Unsaved changes",
		message,
		func(app *App) {
			// Only quit if every save succeeded — a half-saved exit
			// would silently lose work on whichever tab failed.
			if app.saveAllDirty() {
				app.quit = true
			}
		},
		func(app *App) { app.quit = true },
	)
}

// -----------------------------------------------------------------------------
// Drawing
// -----------------------------------------------------------------------------

// draw paints the entire screen. Called once per event in the main loop.
// The action modal — if open — is drawn last so it sits on top of everything.
func (a *App) draw() {
	defer a.mendWideRunes() // after everything, whichever way this returns
	defer a.picturesAfterFrame()
	a.picturesFrame()
	a.screen.Clear()
	a.applyCursorStyle()

	if a.width < minWidth || a.height < minHeight {
		a.drawTooSmall()
		return
	}

	a.listsYieldToJump()
	if a.sidebarShown {
		// Auto-fit first: it may change sidebarWidth, and every rect
		// helper below (tab bar, editor, panels, splitter) reads that. A
		// width derived after the fact would be one frame late — the row
		// the user just expanded would sit truncated until the next event.
		a.autoFitSidebar()
		// Re-sync the active-file highlight from the current tab every
		// draw so the bold row stays correct no matter which path
		// switched tabs (open, tab-bar click, close, nav back/forward).
		if tab := a.activeTabPtr(); tab != nil {
			a.tree.ActiveFile = tab.Path
		} else {
			a.tree.ActiveFile = ""
		}
		// Same re-sync for the keyboard-focus flag: the render is the
		// only consumer, and pushing it here beats chasing every place
		// treeFocus flips.
		a.tree.Focused = a.treeFocus
		// The type-to-find pattern belongs to a FOCUSED tree: once the
		// keyboard is elsewhere (a file opened, a click outside) nothing
		// can extend or clear it, so a lingering highlight would be a
		// state with no way out. Cleared here for the same reason
		// Focused is synced here — one place, not every focus flip.
		if !a.treeFocus && a.tree.Filter != "" {
			a.tree.ClearFilter()
		}
		// The tree drops its own EXPLORER row when the dock is drawing a
		// header above it — stacking "EXPLORER" under "Project" would
		// spend a third row of a ten-row panel saying it twice. Pushed
		// here, beside the other per-draw re-syncs, so nothing has to
		// chase every path that re-docks the tree.
		a.tree.HideLabel = a.toolNeedsHeader(toolProject)
		sx, sy, sw, sh := a.sidebarRect()
		a.tree.Render(a.screen, a.theme, sx, sy, sw, sh)
		// Where a dragged row would land is a question about the rows just
		// drawn: asked before them, a wheel or edge scroll would light the
		// folder that was under the pointer a frame ago (treedrag.go).
		if dir := a.treeDropWash(); dir != a.tree.DropDir {
			a.tree.DropDir = dir
			a.tree.Render(a.screen, a.theme, sx, sy, sw, sh)
		}
	}

	// Everything that changes the active tab settles the panes itself; this
	// is for a way of doing it that doesn't yet.
	a.settleSplit()
	a.drawTabBar()

	if tab := a.activeTabPtr(); tab != nil {
		a.drawOtherPane()
		ex, ey, ew, eh := a.editorRect()
		// Per frame, like the decoration merge: the caret and the
		// diagnostic cache both move without telling anyone. diagnote.go.
		a.stampDiagCaretNote(tab)
		tab.Render(a.screen, a.theme, ex, ey, ew, eh)
		a.paintPictures()
		a.paintMarkdownSelection()
	} else {
		a.drawEmptyEditor()
	}

	// An edited diff pane re-diffs here, once per frame however many
	// keys the frame covers, and scrolls to the caret if it moved
	// (diffedit.go). Before the panels, whose rows it installs.
	a.diffEditPrepare()
	if a.gitPanel.open {
		a.drawGitPanel()
	}
	if a.compare.open {
		a.drawComparePanel()
	}
	if a.gitLog.open {
		a.drawGitLog()
	}
	if a.problems.open {
		a.drawProblems()
	}
	if a.conflictPanel.open {
		a.drawConflictPanel()
	}
	if a.book.open {
		a.drawBookPanel()
	}
	a.drawBookFooter()
	if a.term.open {
		a.drawTermPanel()
	}
	if a.chat.open {
		a.drawChatPanel()
	}
	// The caret of an edited diff pane is the terminal's cursor, moved off
	// the editor (whose Render placed it) onto the pane. After every
	// panel; the find bar and the overlays below still take it back when
	// they own the keyboard.
	a.drawDiffEditCursor()
	// While the git panel has the keyboard its rows show where it is, and a
	// cursor left in the editor would say the keys go there.
	if a.gitPanelHasKeys() {
		a.screen.HideCursor()
	}
	// The generic dock header, for the tools that do not paint their
	// own. After the panels, so a rule is never covered by the content
	// it labels. See toolheader.go.
	for _, id := range a.headerlessTools() {
		a.drawToolHeader(id)
	}
	// One seam per vertical edge, painted after every panel so it is
	// never covered by the one it resizes. See splitter.go.
	a.drawSplitter()
	if a.findOpen {
		a.drawFindBar()
	}
	// The pinned find-all panel draws with the other panels — it took
	// its rows out of the editor band exactly as the modal form does,
	// so the editor above/beside it has already been shortened.
	if a.findAllPin != nil {
		a.findAllPin.draw(a)
	}

	// The overflow markers go on last of the body layer: each one shares
	// the final column of a row somebody else has already drawn (code, a
	// filename, a diff line), and it keeps that cell's background — so it
	// has to run after the surface it annotates. See overflow.go.
	a.drawOverflowMarkers()

	a.drawStatusBar()

	// The which-key overlay sits above the panels but below the menu
	// and modals — it never coexists with either (opening them closes
	// it), so the order here is belt and braces.
	if a.whichKey.open {
		a.drawWhichKey()
	}

	// The completion popup sits one layer higher again: it is anchored
	// INTO the editor body, so anything drawn after it would cover the
	// list the user is choosing from. Still below the menu and modals,
	// which close it (completionAvailable refuses while either is up).
	if a.completion.open {
		a.drawCompletion()
	}

	// The dwell tooltip shares that layer for the same reason — it is
	// anchored into the editor body — and never coexists with the
	// completion popup (hoverDwellEligible refuses while one is up).
	// It is always given the chance to draw, because that call is also
	// what clears the stamped rect when it is NOT visible.
	a.drawHoverDwell()

	// The overflow popup shares that passive layer for the same reasons:
	// nobody asked for it, so it may not own the keyboard or the modal
	// slot, and it is anchored into a body somebody is reading. Always
	// given the chance to draw, because that call is also what clears the
	// stamped rect when it is NOT visible.
	a.drawOverflowTip()

	// The diagnostic tooltip is the same kind of passive chrome, anchored
	// into the editor body. Always called so a hidden tip clears its rect.
	a.drawDiagTip()

	// The change popup, last of the editor's passive boxes: when it is
	// up it closed the others, and it is the one the pointer is inside.
	a.drawHunkTip()

	// The commit receipt shares that passive layer: above the panels
	// (it is a report about what just happened, so nothing may cover
	// it) and below the menu and modals, which suppress it outright —
	// handleGitCommitReceipt declines to open under either, since a
	// receipt nobody can see would expire unread.
	a.drawCommitReceipt()

	// The find bar's history dropdown. Here rather than beside the bar
	// because it reaches up over the editor and the panels drawn after
	// the bar; still below the menu and modals, whose opening closes the
	// bar and the list with it.
	a.drawFindHist()
	a.drawFindAllPinHist()

	// Overlay layer. The menu and the active modal are mutually
	// exclusive (closeAllModals enforces it), so at most one of these
	// draws — last, above everything else.
	if a.menuOpen {
		a.drawMenu()
	}
	if a.modal != nil {
		a.modal.draw(a)
	}

	// Button labels go last of all, above the overlay layer: the one
	// modal they speak over is the Find-all list (buttontip.go), and a
	// label is anchored beside the button the pointer is on, so it can
	// only ever cover what the pointer is not. Always called, because the
	// call also clears the stamped box when nothing is shown.
	a.drawButtonTip()
}

// iconsOn reports whether Nerd Font glyphs should render in places
// outside the file tree (e.g. the tab bar). The single source of
// truth is the file tree — App.loadUserConfig stamped the resolved
// auto/on/off decision onto t.IconsEnabled there, so consulting the
// tree keeps tabs and tree perfectly in sync (turning icons off via
// config.json hides them everywhere at once).
func (a *App) iconsOn() bool {
	return a.tree != nil && a.tree.IconsEnabled
}

// drawSplitter paints the seam beside whichever vertical dock has
// something showing. Idle each sits in Subtle grey; while the user is
// dragging one it brightens to Accent so the active grab handle is
// unmistakable. One call for both edges — see drawDockSplitters.
func (a *App) drawSplitter() {
	a.drawDockSplitters()
}

// drawMenuButton paints the ≡ icon in the leftmost cells of the tab bar.
// It's deliberately big and accent-coloured so it reads as a button.
func (a *App) drawMenuButton() {
	mx, my, mw, _ := a.menuButtonRect()
	bg := a.theme.TabBarBG
	fg := a.theme.Accent
	if a.menuOpen {
		// Visually press the button while the menu is up.
		bg = a.theme.Accent
		fg = a.theme.BG
	}
	style := tcell.StyleDefault.Background(bg).Foreground(fg).Bold(true)
	for cx := mx; cx < mx+mw; cx++ {
		a.screen.SetContent(cx, my, ' ', nil, style)
	}
	// Center the ≡ glyph in the button's mw cells.
	a.screen.SetContent(mx+mw/2, my, '≡', nil, style)
}

// drawEmptyEditor paints the placeholder shown when no tabs are open.
func (a *App) drawEmptyEditor() {
	ex, ey, ew, eh := a.editorRect()
	bg := a.theme.BG
	muted := tcell.StyleDefault.Background(bg).Foreground(a.theme.Muted)
	bold := tcell.StyleDefault.Background(bg).Foreground(a.theme.Text).Bold(true)
	for cy := ey; cy < ey+eh; cy++ {
		for cx := ex; cx < ex+ew; cx++ {
			a.screen.SetContent(cx, cy, ' ', nil, muted)
		}
	}
	cy := ey + eh/2
	// Both lines are CENTRED AND CLIPPED to the editor band. The clip is
	// not belt and braces: a tool window docked to a vertical edge takes
	// columns off this band, so a placeholder that ran past its own
	// width would paint over the seam and into the panel beside it — the
	// one thing a "nothing here" screen must not do.
	a.drawCentered("No file open", ex, cy-1, ew, bold)
	a.drawCentered("Click a file in the tree, or  ≡  for the menu", ex, cy+1, ew, muted)
	// Recent files · Recent locations — clickable, laid out by the same
	// emptyEditorLinks the click routing asks (emptyeditor.go).
	a.drawEmptyEditorLinks()
	a.screen.HideCursor()
}

// drawCentered paints s centred in the w-column band starting at x,
// clipped to it on both sides. Centring alone is what the placeholder
// used to do, and it was correct only while the editor band was the
// whole window minus a sidebar.
func (a *App) drawCentered(s string, x, y, w int, style tcell.Style) {
	if w <= 0 {
		return
	}
	start := max(x+(w-runeLen(s))/2, x)
	cells.Draw(a.screen, start, y, x+w-start, s, style)
}

// drawTooSmall paints a centred error message when the terminal window is
// smaller than the editor's minimum supported size.
func (a *App) drawTooSmall() {
	style := tcell.StyleDefault.Background(a.theme.BG).Foreground(a.theme.Error).Bold(true)
	for cy := 0; cy < a.height; cy++ {
		for cx := 0; cx < a.width; cx++ {
			a.screen.SetContent(cx, cy, ' ', nil,
				tcell.StyleDefault.Background(a.theme.BG))
		}
	}
	msg := "Window too small — please resize"
	cy := a.height / 2
	cx := (a.width - len([]rune(msg))) / 2
	if cx < 0 {
		cx = 0
	}
	for i, r := range msg {
		if cx+i >= a.width {
			break
		}
		a.screen.SetContent(cx+i, cy, r, nil, style)
	}
	a.screen.HideCursor()
}

// drawMenu renders the action modal centered in the window. The
// item / divider / split / height layout comes from menuGeometry so
// adding custom actions or new built-in groups doesn't require touching
// this function.
func (a *App) drawMenu() {
	mx, my, mw, mh := a.menuModalRect()
	geom := a.menuGeometry()
	items, dividers := geom.items, geom.dividers

	bg := a.theme.LineHL
	bgStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.Text)
	borderStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.Subtle)
	titleStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.Accent).Bold(true)
	mutedStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.Muted)
	chevronStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.AccentSoft)

	// Fill the entire modal rect with the modal bg.
	for cy := my; cy < my+mh; cy++ {
		for cx := mx; cx < mx+mw; cx++ {
			a.screen.SetContent(cx, cy, ' ', nil, bgStyle)
		}
	}

	// Outer border.
	a.screen.SetContent(mx, my, '┌', nil, borderStyle)
	a.screen.SetContent(mx+mw-1, my, '┐', nil, borderStyle)
	a.screen.SetContent(mx, my+mh-1, '└', nil, borderStyle)
	a.screen.SetContent(mx+mw-1, my+mh-1, '┘', nil, borderStyle)
	for cx := mx + 1; cx < mx+mw-1; cx++ {
		a.screen.SetContent(cx, my, '─', nil, borderStyle)
		a.screen.SetContent(cx, my+mh-1, '─', nil, borderStyle)
	}
	for cy := my + 1; cy < my+mh-1; cy++ {
		a.screen.SetContent(mx, cy, '│', nil, borderStyle)
		a.screen.SetContent(mx+mw-1, cy, '│', nil, borderStyle)
	}

	// Horizontal dividers between action groups. The dy list comes from
	// menuGeometry — including the always-on rows under the title and
	// the top zone — so it stays in sync with whatever rows are actually
	// being drawn. Those two belong to the pinned header; the rest scroll
	// with the content and are skipped when they land outside the band.
	scroll := a.menuScrollOffset()
	for _, dy := range dividers {
		cy, ok := menuRowY(dy, my, mh, scroll)
		if !ok {
			continue
		}
		a.screen.SetContent(mx, cy, '├', nil, borderStyle)
		a.screen.SetContent(mx+mw-1, cy, '┤', nil, borderStyle)
		for cx := mx + 1; cx < mx+mw-1; cx++ {
			a.screen.SetContent(cx, cy, '─', nil, borderStyle)
		}
	}

	// In-section splits: a dotted rule from the label column to two cells
	// short of the frame — the palette's spacer look (drawSpacer), the
	// editor's one spelling of "a pause inside a list". Inset and dotted
	// so it never reads as the solid ├──┤ that ends a section, and started
	// at the rows' own label column (indented with a sub-section) so it
	// visibly belongs to the run it divides.
	splitStyle := tcell.StyleDefault.Background(bg).Foreground(menuSplitColor(a.theme.Subtle, bg))
	for _, sp := range geom.splits {
		cy, ok := menuRowY(sp.relY, my, mh, scroll)
		if !ok {
			continue
		}
		for cx := mx + 4 + 2*sp.depth; cx < mx+mw-3; cx++ {
			a.screen.SetContent(cx, cy, '┄', nil, splitStyle)
		}
	}

	// Title row: " Menu" on the left, "esc " on the right.
	drawAt(a.screen, mx+1, my+1, " Menu", titleStyle)
	hint := "esc "
	drawAt(a.screen, mx+mw-1-len([]rune(hint)), my+1, hint, mutedStyle)

	// Version stamp baked into the bottom border, right-aligned. A small
	// pad of dashes is left between the version text and the corner so it
	// reads as part of the frame rather than a label awkwardly butted up
	// against the border.
	verLabel := " v" + version.Version + " "
	verLen := len([]rune(verLabel))
	verX := mx + mw - 2 - verLen
	if verX > mx+1 {
		drawAt(a.screen, verX, my+mh-1, verLabel, mutedStyle)
	}

	// Action rows. Hovered (enabled) rows get a tinted full-width
	// background so they read like a hovered button in a GUI menu.
	// Section headers carry a fold chevron (▾ open / ▸ folded) in the
	// mx+2 gutter and a bold accent title; item rows leave that gutter
	// empty so they read as nested under the header above them.
	hoverBg := a.theme.Selection
	hoverStyle := tcell.StyleDefault.Background(hoverBg).Foreground(a.theme.Text).Bold(true)
	hoverChevStyle := tcell.StyleDefault.Background(hoverBg).Foreground(a.theme.AccentSoft).Bold(true)
	headerStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.Accent).Bold(true)
	// caretX/caretY place the terminal caret in the search box when it is
	// on screen; -1 = no box drawn, hide it.
	caretX, caretY := -1, -1
	for i, item := range items {
		cy, ok := menuRowY(item.relY, my, mh, scroll)
		if !ok {
			continue // scrolled out of the clamped modal
		}
		enabled := item.enabled(a)
		hovered := enabled && i == a.hoveredMenuRow

		if item.input {
			caretX, caretY = a.drawMenuSearchBox(mx, cy, mw, item.shortcut)
			continue
		}

		var labelStyle, chevStyle tcell.Style
		switch {
		case hovered:
			// Paint the row's interior with the hover background first.
			for cx := mx + 1; cx < mx+mw-1; cx++ {
				a.screen.SetContent(cx, cy, ' ', nil, hoverStyle)
			}
			labelStyle = hoverStyle
			chevStyle = hoverChevStyle
		case item.header:
			labelStyle = headerStyle
			chevStyle = chevronStyle
		case enabled:
			labelStyle = bgStyle
			chevStyle = chevronStyle
		default:
			labelStyle = mutedStyle
			chevStyle = mutedStyle
		}
		// Dynamic label (e.g. the file-explorer toggle row) takes precedence
		// over the static one when present.
		label := item.label
		if item.labelFor != nil {
			label = item.labelFor(a)
		}
		// A header owns the fold chevron and never shows a shortcut; an
		// item's gutter stays blank so the hierarchy reads at a glance.
		// A sub-section shifts its chevron and rows right by two cells,
		// so its header lines up with the parent's rows and its own rows
		// sit one step deeper — the tree the fold state describes.
		indent := 2 * item.depth
		// The modal is a fixed width and drawAt does not clip, so a label
		// is cut to the cells left before the right border, with the cut
		// marked. The indent is what makes this necessary: a nested row
		// has two cells fewer than it had as a top-level one, and dynamic
		// labels (an agent's name, a plugin's command) have no fixed
		// length to budget against.
		label = elide(label, mx+mw-2-(mx+4+indent))
		if item.header {
			chev := "▾"
			if a.sectionCollapsed(item.label) {
				chev = "▸"
			}
			drawAt(a.screen, mx+2+indent, cy, chev, chevStyle)
			drawAt(a.screen, mx+4+indent, cy, label, labelStyle)
			continue
		}
		drawAt(a.screen, mx+4+indent, cy, label, labelStyle)
		// Shortcut hint, right-aligned like a GUI menu's accelerator
		// column. Always muted — the label carries the row's state
		// (enabled / hovered); the hint is a whisper either way — but
		// on the hover background so it doesn't punch a hole in the
		// highlight bar. Skipped when a long label would collide.
		if item.shortcut != "" {
			scX := mx + mw - 2 - runeLen(item.shortcut)
			if scX > mx+4+indent+runeLen(label)+1 {
				scStyle := mutedStyle
				if hovered {
					scStyle = tcell.StyleDefault.Background(hoverBg).Foreground(a.theme.Muted)
				}
				drawAt(a.screen, scX, cy, item.shortcut, scStyle)
			}
		}
	}

	// Scroll indicators: ▲ on the pinned header's last divider (the one
	// right above the scrolling band) when rows are hidden above, ▼ on the
	// bottom border when rows are hidden below — without them a clipped
	// menu reads as the whole menu.
	if scroll > 0 {
		if cy, ok := menuRowY(menuPinnedRows-1, my, mh, scroll); ok {
			drawAt(a.screen, mx+(mw-3)/2, cy, " ▲ ", chevronStyle)
		}
	}
	if scroll < a.menuMaxScroll() {
		drawAt(a.screen, mx+(mw-3)/2, my+mh-1, " ▼ ", chevronStyle)
	}

	// The real caret sits in the search box: typing is what the box is
	// for, and a blinking caret is how every terminal already says "keys
	// go here" — while the arrows still walk the highlight below it.
	if caretX >= 0 {
		a.screen.ShowCursor(caretX, caretY)
	} else {
		a.screen.HideCursor()
	}
}

// menuSplitContrast is the least a split rule must stand off the menu's
// background. The border tone alone (Subtle) measures 1.13–1.49:1 on the
// builtins — enough for a solid frame line, too faint for a sparse dotted
// one. (cool-blue's stated `line` IS its modal background; ToTheme now
// floors Subtle at 1.12:1 there — theme.subtleInk — which a frame line
// survives but a dotted rule still doesn't.)
// 1.8 keeps the rule below the Muted shortcut hints on most themes, so
// it still reads as structure rather than as text.
const menuSplitContrast = 1.8

// menuSplitColor is the split rule's ink: the border tone, lifted along
// its own hue just far enough to reach menuSplitContrast on bg.
func menuSplitColor(subtle, bg tcell.Color) tcell.Color {
	return theme.LiftToContrast(subtle, bg, menuSplitContrast)
}

// menuSearchPlaceholder is the search box's text while nothing is typed.
// It names the outcome ("commands", what the palette lists) and the
// gesture ("type"), because the gesture is the whole point: no click is
// needed to start.
const menuSearchPlaceholder = "Type to search commands…"

// drawMenuSearchBox paints the top zone's search box on row cy and returns
// the caret cell. It is the command palette's own input, drawn early: the
// field spans the same cells the palette's does (paletteInputSpan), and a
// palette opened from the menu takes over the menu's frame (paletteModal's
// fromMenu), so the first typed rune appears exactly where the caret was.
//
//	│ Type to search commands…            esc k │
//	 ^start-1 (field inset)       ^end      ^hint, right-aligned
//
// The box never wears the row highlight, even while it is the selected
// row (openMenu selects it, so Enter opens the full list): the caret is
// its focus mark, and a highlight bar could only paint the cells AROUND
// the field — a stray chip behind "esc k", tried and dropped. The arrows
// move the highlight onto the rows below, which is where it reads.
func (a *App) drawMenuSearchBox(mx, cy, mw int, hint string) (caretX, caretY int) {
	rowSt := tcell.StyleDefault.Background(a.theme.LineHL).Foreground(a.theme.Muted)
	for cx := mx + 1; cx < mx+mw-1; cx++ {
		a.screen.SetContent(cx, cy, ' ', nil, rowSt)
	}
	start, end := paletteInputSpan(mx, mw)
	fieldSt := tcell.StyleDefault.Background(a.theme.BG).Foreground(a.theme.Muted)
	for cx := start - 1; cx <= end; cx++ {
		a.screen.SetContent(cx, cy, ' ', nil, fieldSt)
	}
	// The placeholder starts AT the caret cell, under it, the way a GUI
	// search field shows its hint behind the cursor.
	drawAt(a.screen, start, cy, clipRunes(menuSearchPlaceholder, end-start), fieldSt)
	if hint != "" {
		drawAt(a.screen, mx+mw-2-runeLen(hint), cy, hint, rowSt)
	}
	return start, cy
}

// drawStatusText writes s left-aligned into the status bar at (x, y) with a
// max width of maxW cells. Truncates rather than wraps.
func drawStatusText(scr tcell.Screen, x, y, maxW int, s string, st tcell.Style) {
	cells.Draw(scr, x, y, maxW, s, st)
}

// drawAt writes s starting at (x, y) without bounds checking. Callers are
// expected to keep the string within the rectangle they're drawing into.
func drawAt(scr tcell.Screen, x, y int, s string, st tcell.Style) {
	cells.Draw(scr, x, y, math.MaxInt, s, st)
}

// detectLangLabel returns a short label for the active file's language —
// just the file extension, or "text" when there is no path or extension.
func detectLangLabel(path string) string {
	if path == "" {
		return "text"
	}
	ext := strings.TrimPrefix(filepath.Ext(path), ".")
	if ext == "" {
		return "text"
	}
	return ext
}
