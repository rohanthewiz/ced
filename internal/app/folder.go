// =============================================================================
// File: internal/app/folder.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// folder.go is the workspace layer: opening a different project folder,
// the recent-folders list, and restoring a folder's tabs and cursor
// positions when you come back to it.
//
// WHY A ROOT SWITCH IS A RESTART, NOT A FIELD ASSIGNMENT. rootDir itself
// is touched in a handful of places, but everything DERIVED from it is
// the actual cost: the file tree, the finder's index, git status, the
// git panels, gopls's rootUri (fixed at initialize — it needs a server
// restart), the ACP session cwd, MCP's roots/list, plugin working
// directories, and the compare panel's two sides. Reassigning the field
// would leave every one of those pointing at the old project, and
// re-deriving them one by one is the same work as New() with a bug
// budget attached. So a switch parks the new root on App.nextRoot,
// asks the loop to exit, and main tears the App down and calls
// New(newRoot). One code path builds a workspace, and it's the one that
// runs at startup — the path that gets exercised every single launch.
//
// The screen blinks once on the way through. That is the whole price.

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/session"
	"github.com/rohanthewiz/ced/internal/userconfig"
)

// sessionStatePathFn and sessionConfigPathFn resolve the two files this
// feature writes. They're package vars purely so tests can point them at
// a temp directory: the state file is rewritten on every Close and every
// folder switch, so without the seam a test run would scribble over the
// developer's real recent-folders list.
var (
	sessionStatePathFn  = userconfig.StatePath
	sessionConfigPathFn = userconfig.DefaultPath
)

// NextRoot reports the folder the user asked to switch to, or "" when
// the editor exited for good. main reads it after Run returns and, when
// set, builds a fresh App rooted there. Exported because the restart
// lives outside the package — the App cannot rebuild itself, which is
// the entire point of doing it this way.
func (a *App) NextRoot() string { return a.nextRoot }

// -----------------------------------------------------------------------------
// The store
// -----------------------------------------------------------------------------

// loadSessionStore reads state.json and marks the current root as the
// most recently opened folder, persisting that immediately.
//
// Recording the visit at STARTUP rather than only at exit is deliberate:
// it's what makes `ced --last` and the recent list correct even if this
// run ends in a crash or a kill -9. A session that dies unexpectedly
// then costs its tab list — which was never written — but not the fact
// that the folder was opened at all.
//
// A broken state file flashes and is otherwise ignored: it holds
// convenience, never the user's work, so it must never stop a start. A
// CORRUPT one is also set aside as state.json.bad by the first write
// (session.Update), so it is never saved over.
func (a *App) loadSessionStore() {
	path := sessionStatePathFn()
	st, err := session.Load(path)
	if err != nil {
		a.flash("session: " + err.Error())
	}
	a.sessionStore = st
	// Seed the recent-file ring here, before restoreSession reopens
	// anything, so the tabs coming back touch the ring on TOP of what was
	// remembered rather than replacing it (recentfiles.go).
	a.loadRecentFiles()
	root := a.rootDir
	a.updateSessionStore(func(s *session.Store) { s.Touch(root) })
}

// updateSessionStore applies fn to this run's store AND to the state file
// as it is on disk now (session.Update), flashing on failure.
//
// Two copies, deliberately. The in-memory store is this run's view, read
// by the recent pickers and session restore. The file is SHARED with
// every other ced instance, so a write must merge into its current
// contents rather than dump the store loaded at startup — that dump is
// what let the last instance to quit erase every other instance's entry
// (N-119). fn must therefore touch only what this run owns: its own root,
// or a folder it has just found missing.
//
// Errors are worth saying out loud — silently failing to remember a
// folder looks like the feature doesn't work rather than like the config
// directory is read-only.
func (a *App) updateSessionStore(fn func(*session.Store)) {
	setAside, err := a.writeSessionStore(fn)
	switch {
	case err != nil:
		a.flash("session: " + err.Error())
	case setAside != "":
		a.flash("session: state file was not valid JSON — set aside as " + filepath.Base(setAside))
	}
}

// writeSessionStore is updateSessionStore without the flash: both
// copies updated, the outcome returned. The after-event tab record uses
// it directly — a read-only config directory was already reported by the
// startup write, and saying so again on every tab open would be nagging.
func (a *App) writeSessionStore(fn func(*session.Store)) (setAside string, err error) {
	if a.sessionStore == nil {
		return "", nil
	}
	fn(a.sessionStore)
	return session.Update(sessionStatePathFn(), fn)
}

// recordSession captures the open tabs and their cursors into the store
// and writes it out. Called from Close, so it runs on both exits — a
// plain quit and a folder switch — without either path having to
// remember. sessionAfterEvent also writes it whenever a tab opens or
// closes, so the exits that never reach Close (a crash, a kill -9) still
// reopen the right tabs, if not the latest cursors.
//
// Untitled tabs and image previews are skipped by trimTabs / this loop
// respectively: neither has a file to reopen, and an image tab restored
// into a text session would be a surprise, not a convenience.
func (a *App) recordSession() {
	if a.sessionStore == nil {
		return
	}
	e := a.sessionEntry()
	a.updateSessionStore(func(s *session.Store) { s.Record(e) })
}

// sessionEntry builds this folder's entry from live state: the named
// tabs with their cursors and scroll, the second editor pane, the
// tool-window layout and the tab groups. Shared by recordSession and the
// after-event record so the two writes can never disagree about what a
// session is.
func (a *App) sessionEntry() session.Entry {
	e := session.Entry{Root: a.rootDir, Split: a.sessionSplit()}
	active := 0
	for i, t := range a.tabs {
		if t == nil || t.Path == "" {
			continue
		}
		st := tabState(t)
		if i == a.activeTab {
			active = len(e.Tabs)
			if e.Split != nil {
				st = a.paneState()
			}
		}
		e.Tabs = append(e.Tabs, st)
	}
	e.Active = active
	// The recent-file ring is NOT written here any more: it lives in the
	// repository's own history database (recentlocations.go), written by
	// Close beside this. Leaving e.Recent empty is what retires the old
	// copy once loadRecentFiles has migrated it.
	// The tool-window arrangement rides the same entry and the same
	// write, for the recent ring's reason: it is what the editor DID
	// here, and the one gesture that ends a session is the one place
	// nothing can have been missed. Every layout gesture also saves as
	// it happens (saveToolLayout) — this catches the drag that was still
	// in flight, and the case where session restore is off but the user
	// turns it on later.
	e.Layout = a.encodeToolLayout()
	// Tab groups ride the same write; membership is stored by path and
	// re-resolved against whichever tabs come back (tabgroups.go).
	e.Groups = a.encodeTabGroups()
	if a.book.book != nil {
		e.Book = a.book.book.Dir
	}
	return e
}

// tabState is what the session keeps of any tab: the file, and where in its text
// the user was.
func tabState(t *editor.Tab) session.TabState {
	return session.TabState{
		Path:    t.Path,
		Line:    t.Cursor.Line,
		Col:     t.Cursor.Col,
		ScrollY: t.ScrollY,
		ScrollX: t.ScrollX,
		Wrap:    t.IsSoftWrap(),
	}
}

// applyTabState puts a view back to where st says it was.
func applyTabState(t *editor.Tab, st session.TabState) {
	// Wrap goes on BEFORE RestoreView: SetSoftWrap arms a caret reveal
	// and zeroes ScrollX, and the restore is what clears the one and
	// puts back the stored scroll over the other.
	t.SetSoftWrap(st.Wrap)
	// RestoreView, not MoveCursorTo: the stored SCROLL is part of
	// what's being put back, and every other cursor write sets
	// cursorMoved so the next Render scrolls the cursor into view
	// instead. Same argument the Find-all popup's Esc path makes.
	pos := editor.Position{Line: st.Line, Col: st.Col}
	t.RestoreView(pos, pos, st.ScrollY, st.ScrollX)
	if st.Page {
		t.SetMarkdownView(true)
		t.MDScrollToLine(st.PageLine)
	}
}

// sessionTabsState is what sessionAfterEvent compares against: the
// paths of the named tabs, in order, and the second pane, as last
// written — and whether the check is armed at all.
type sessionTabsState struct {
	// armed turns the after-event record on. New arms it once
	// restoreSession is done; a directly built App (tests) stays
	// unarmed, so no test writes state.json behind its own back.
	armed bool
	// seen is the tab list the last write recorded.
	seen []string
	// split is the second pane as the last write recorded it (splitMark).
	split float64
}

// armSessionTabs snapshots the current tab list and turns the
// after-event record on. Called by New after restoreSession: the tabs it
// reopened are already what state.json says, so they are the baseline,
// not a change to write back.
func (a *App) armSessionTabs() {
	a.sessionTabs.armed = true
	a.sessionTabs.seen = sessionTabPaths(a.tabs, a.sessionTabs.seen[:0])
	a.sessionTabs.split = a.splitMark()
}

// sessionAfterEvent records the session when the tab list changed —
// a tab opened, closed, renamed or reordered — since the last write
// (N-118), or when the editor was split, unsplit or divided differently.
// Before this the list was written only at Close, so any exit that skipped
// Close reopened the folder with the tabs of the session BEFORE.
//
// Detected by comparison rather than hooked into each open/close path
// (the autoSaveSig trick): tabs change through openFile, closeTab, close
// others, remote opens, Save as, group arrangement… and one compare here
// can't miss a door the way N hooks can. Cursor moves and tab switches
// don't count — writing state.json on every switch would be churn for a
// detail Close still records. Nor does going from one pane to the other,
// or what the second one shows. A drag of the rule between them counts when
// it ends, like a dock's.
//
// Quiet on failure (writeSessionStore): the startup write already
// flashed whatever is wrong with the state file.
func (a *App) sessionAfterEvent() {
	if !a.sessionTabs.armed || a.sessionStore == nil || a.dragMode == paneSeamDragMode {
		return
	}
	split := a.splitMark()
	if split == a.sessionTabs.split && sessionTabsMatch(a.tabs, a.sessionTabs.seen) {
		return
	}
	a.sessionTabs.split = split
	a.sessionTabs.seen = sessionTabPaths(a.tabs, a.sessionTabs.seen[:0])
	e := a.sessionEntry()
	_, _ = a.writeSessionStore(func(s *session.Store) { s.Record(e) })
}

// sessionTabPaths appends the paths recordSession would store — named
// tabs only, in order — to dst.
func sessionTabPaths(tabs []*editor.Tab, dst []string) []string {
	for _, t := range tabs {
		if t != nil && t.Path != "" {
			dst = append(dst, t.Path)
		}
	}
	return dst
}

// sessionTabsMatch reports whether tabs' named paths are exactly seen,
// without allocating — it runs after every event, mouse motion included.
func sessionTabsMatch(tabs []*editor.Tab, seen []string) bool {
	i := 0
	for _, t := range tabs {
		if t == nil || t.Path == "" {
			continue
		}
		if i >= len(seen) || seen[i] != t.Path {
			return false
		}
		i++
	}
	return i == len(seen)
}

// restoreSession reopens the tabs this folder had when it was last
// closed, with their cursors and scroll offsets. Called from New, before
// any file named on the command line is opened, so an explicit `ced
// foo.go` still lands on foo.go as the active tab.
//
// Everything here degrades quietly. A file that has since been deleted,
// grown past the open guards, or turned binary is skipped without a
// word: the user asked to open a FOLDER, and a wall of "could not
// reopen" messages about files they may not even remember having open is
// noise, not information. What they see instead is the tabs that did
// come back.
func (a *App) restoreSession() {
	if !a.sessionEnabled || a.sessionStore == nil {
		return
	}
	e, ok := a.sessionStore.Find(a.rootDir)
	if !ok {
		return
	}
	// The layout comes back FIRST and unconditionally — before any tab,
	// and even for a folder whose tab list is empty. Before, because
	// wireTab and the panels' own refreshes read the geometry, so a
	// layout installed afterwards would have every restored tab measured
	// against the default one; unconditionally, because "I closed every
	// file but I keep the terminal on the left here" is a real and
	// ordinary state to leave a project in.
	// The book comes before the layout, whose contents panel lists it, and
	// its page after the tabs, being one of them (book.go).
	a.restoreBook(e.Book)
	defer a.restoreBookPage()
	a.applyToolLayout(e.Layout)
	// Groups come back LAST, on every return path below: ad-hoc
	// membership resolves against the tabs that actually reopened, and a
	// folder group is restored even with no tabs at all — it is a rule
	// the next file opened under its folder will join.
	defer a.restoreTabGroups(e.Groups)
	if len(e.Tabs) == 0 {
		return
	}
	active, restored := -1, 0
	for i, ts := range e.Tabs {
		// Existence is checked HERE rather than left to NewTab, which
		// deliberately succeeds on a missing path — that's the `ced
		// foo.go` new-file intent, and it's right for an explicit open.
		// A restore is the opposite gesture: nobody asked to resurrect a
		// file they deleted, and an empty buffer wearing its name is the
		// worst possible way to say it's gone.
		if info, err := os.Stat(ts.Path); err != nil || info.IsDir() {
			continue
		}
		t, err := editor.NewTab(ts.Path)
		if err != nil {
			continue
		}
		a.wireTab(t)
		applyTabState(t, ts)
		a.tabs = append(a.tabs, t)
		restored++
		// The active index is captured AFTER the append, against the tab
		// list rather than the stored one: files that failed to reopen
		// left gaps, so the two lists no longer line up.
		if i == e.Active {
			active = len(a.tabs) - 1
		}
		a.announceTab(t)
	}
	if restored == 0 {
		return
	}
	// The recorded active tab may itself be one of the files that didn't
	// come back; the last one that did is the closest thing to where the
	// user was. The second pane then stays away: what it stood beside is
	// gone, and the file taken instead may be the one it showed.
	split := e.Split
	if active < 0 {
		active, split = len(a.tabs)-1, nil
	}
	a.activeTab = active
	a.restoreSplit(split)
	// Only the tab the restore LANDS on touches the ring. The others were
	// put back in their stored order, which the seeded ring already
	// carries — touching them here would reorder it by tab index, i.e. by
	// the order the files were first opened rather than last visited.
	a.touchRecentFile(a.tabs[active].Path)
	// The active folder drives where "New file" lands, so point it at the
	// file the user was last looking at rather than leaving it on the
	// project root — through the same gate as openFile, because a session
	// can end on a tab OUTSIDE the root (a go-to-definition into GOROOT),
	// and that folder must not come back armed for the ≡ folder verbs.
	a.adoptFileFolder(a.tabs[active].Path)
	// One quiet line, and no advice about turning it off: this fires on
	// every launch, and a flash that explains itself every time is the
	// nagging the rest of the editor deliberately avoids.
	noun := "tabs"
	if restored == 1 {
		noun = "tab"
	}
	a.flash(fmt.Sprintf("Restored %d %s", restored, noun))
}

// -----------------------------------------------------------------------------
// Switching folders
// -----------------------------------------------------------------------------

// requestOpenFolder validates a folder path and asks the process to
// restart rooted there. Dirty buffers gate the switch through the same
// unsaved-changes modal quitting uses — a folder switch discards the
// whole workspace, so it owes the user exactly the warning an exit does. The
// same goes for file work still running (filejobs.go).
func (a *App) requestOpenFolder(path string) {
	root, err := a.resolveFolder(path)
	if err != nil {
		a.flash(err.Error())
		return
	}
	// Compare through the store's normaliser, not raw strings: rootDir
	// is whatever spelling ced was launched with, and /tmp/proj vs
	// /private/tmp/proj is the same folder wearing two names.
	if session.Normalize(root) == session.Normalize(a.rootDir) {
		a.flash("Already in " + displayPath(root))
		return
	}
	a.afterFileJobs(func(app *App) { app.openFolderAskingToSave(root) })
}

// openFolderAskingToSave restarts rooted at root, by way of the unsaved-changes
// dialog when a tab needs it.
func (a *App) openFolderAskingToSave(root string) {
	switchTo := func(app *App) {
		app.nextRoot = root
		app.quit = true
	}
	dirty := a.dirtyTabCount()
	if dirty == 0 {
		switchTo(a)
		return
	}
	msg := fmt.Sprintf("%d files have unsaved changes. Save before opening %s?",
		dirty, filepath.Base(root))
	if dirty == 1 {
		msg = "1 file has unsaved changes. Save before opening " +
			filepath.Base(root) + "?"
	}
	a.openDirtyClose(
		"Unsaved changes",
		msg,
		func(app *App) {
			// Only switch when every save landed — a half-saved switch
			// would throw away work on whichever tab failed, and the
			// workspace it belonged to goes with it.
			if app.saveAllDirty() {
				switchTo(app)
			}
		},
		switchTo,
	)
}

// resolveFolder turns whatever the user typed into an absolute directory
// path, or explains why it isn't one.
//
// Relative paths resolve against rootDir, NOT the process working
// directory. That looks pedantic until you remember the embedded grsh
// terminal's `cd` chdirs the whole editor process by design — so "the
// current directory" is a moving target the user can't see, while the
// project root is on screen in the title bar.
func (a *App) resolveFolder(path string) (string, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return "", fmt.Errorf("no folder given")
	}
	p = expandHome(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.rootDir, p)
	}
	p = filepath.Clean(p)
	info, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("cannot open %s: %v", displayPath(p), err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is a file, not a folder", displayPath(p))
	}
	return p, nil
}

// expandHome rewrites a leading ~ (bare, or ~/…) to the user's home
// directory. Only the leading form — "~user" is a shell feature that
// needs a passwd lookup, and getting it half-right would be worse than
// not offering it.
func expandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	return filepath.Join(home, p[2:])
}

// displayPath is expandHome's inverse for UI text: a path under the home
// directory renders with a leading ~. Picker rows and flashes are read at
// a glance, and "/Users/somebody/projs/go/ced" spends a third of its
// width saying something the user already knows.
func displayPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}

// -----------------------------------------------------------------------------
// Menu surfaces
// -----------------------------------------------------------------------------

// menuOpenFolder prompts for a folder to open. The field is pre-filled
// with the current root so the common case — a sibling project — is an
// edit rather than a retype.
func (a *App) menuOpenFolder() {
	a.closeMenu()
	a.openPrompt(
		"Open folder",
		// Kept under 50 columns: the prompt modal is 54 wide and draws
		// its hint at +2 without wrapping or clipping, so a longer
		// string paints straight through the right border.
		"absolute, ~/path, or relative to the root",
		displayPath(a.rootDir),
		func(app *App, value string) { app.requestOpenFolder(value) },
	)
}

// menuRecentFolders offers the folders this editor has been opened in,
// most recent first, as a fuzzy picker (the house rule for every
// choose-one-from-a-list UI).
//
// The current root is excluded rather than annotated, unlike the theme
// picker: re-picking a theme is how a user reverts a preview, but
// re-picking the folder you're already in would tear the workspace down
// and rebuild it identically. There is nothing to revert to.
//
// Folders that have since been deleted are PRUNED here, not dimmed. A
// list of places you can't go is worse than a shorter list, and the walk
// is the only moment ced is in a position to notice.
//
// Two kinds of folder, in two PANES of one picker, switched by Tab or a
// click on the title row's tabs:
//
//	│ Recent folders   Local 15  Global 31       esc │
//	│ MRU 5 ┄┄┄┄┄┄ ⧉ copy  alt+r      LOCAL — this repository's recent
//	│ internal/app  ›                  locations (recentlocations.go),
//	│ MFU 10 ┄┄┄┄┄ ⧉ copy  alt+f        recent then frequent, each section
//	│ ai_docs                          headed, counted and copyable
//
//	│ Recent folders   Local 15  Global 31       esc │
//	│ ~/projs/go/cats  (3 tabs)      GLOBAL — other projects: ced's own
//	│ ~/notes  · cats                  recents, then the host's frecency list
//
// Panes, not one list with a divider: the global half is routinely 30+
// rows (the host's frecency list alone can be that long), which put the
// local half below the fold where nobody saw it. Each pane's tab carries
// its count — under a query, its MATCH count — so the other list is never
// out of sight. Local comes FIRST and is where the picker opens: the
// folders of the project you're in are the everyday jump, and the global
// list is the occasional one. With no local history it opens on Global
// instead, so the first thing shown is never an empty list.
//
// A global row goes to the project (openRecentFolder: inside cats, to the
// ced or workspace already on it; elsewhere, re-root this editor). A local
// row stays in this workspace and reveals or drills in, exactly as it does
// in ≡ Nav "Recent locations…".
func (a *App) menuRecentFolders() {
	a.closeMenu()
	local := a.recentFolderLocalRows()
	if a.sessionStore == nil && len(a.cats.recents) == 0 && len(local) == 0 {
		a.flash("No recent folders recorded yet")
		return
	}
	var items []paletteItem
	pruned := false
	cur := session.Normalize(a.rootDir)
	// have records every path this half of the list claims, so the host's
	// half (below) can leave out the folders ced already knows about. The
	// current root goes in first: it is skipped as a row, and it must not
	// come back around as a cats one.
	have := map[string]bool{cur: true}
	var gone []string
	for _, root := range a.recentFolderRoots() {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			gone = append(gone, root)
			pruned = true
			continue
		}
		have[root] = true
		if root == cur {
			continue
		}
		root := root // capture per-iteration for the closure
		label := displayPath(root)
		if e, ok := a.sessionStore.Find(root); ok && len(e.Tabs) > 0 {
			label = fmt.Sprintf("%s  (%d tabs)", label, len(e.Tabs))
		}
		items = append(items, paletteItem{
			label: label,
			run:   func(app *App) { app.openRecentFolder(root) },
		})
	}
	if pruned {
		// Only the folders found missing are removed, in memory and in the
		// shared file alike — never a rewrite of the whole list.
		a.updateSessionStore(func(s *session.Store) {
			for _, root := range gone {
				s.Remove(root)
			}
		})
	}
	// Then the host's frecency list, after ced's own and marked as its own
	// kind of row (catsfrecency.go). Places you have BEEN, under places you
	// have EDITED — a wider, noisier list that turns a fresh ced into one
	// that already knows your projects.
	for _, dir := range a.catsRecentFolders(have) {
		dir := dir
		items = append(items, paletteItem{
			label: catsRecentLabel(dir),
			run:   func(app *App) { app.openRecentFolder(dir) },
		})
	}
	// Freshen the cache for the NEXT open. The picker runs on the main
	// loop and path.list is a socket round trip, so this list is always
	// one gesture behind by construction — see catsfrecency.go.
	a.catsPollRecents()
	if len(items) == 0 && len(local) == 0 {
		a.flash("No other recent folders — use ≡ → File → Open folder…")
		return
	}
	// Pane 0 is Local, pane 1 Global (see the order note above).
	start := 0
	if countItems(local) == 0 {
		start = 1
	}
	// Both panes are always offered, even an empty one: a "Local 0" tab
	// says the list exists and is merely empty in this repository, where a
	// missing tab would hide the feature. The height is the taller pane's
	// (each sized like Recent locations: the whole list up to that
	// picker's cap) so switching never resizes the frame.
	rows := max(locationRows(items), locationRows(local))
	a.openPickerPanes("Recent folders", []palettePane{
		{name: "Local", items: local},
		{name: "Global", items: items},
	}, start, rows)
}

// recentFolderRoots is the editor's own recent list, or nothing when the
// session store never loaded. Split out so menuRecentFolders can keep its
// pruning loop while still running with no store at all — which is the
// state a ced inside cats can usefully be in, since the host's list stands
// on its own.
func (a *App) recentFolderRoots() []string {
	if a.sessionStore == nil {
		return nil
	}
	return a.sessionStore.Recent()
}

// menuToggleSession flips whether opening a folder reopens its tabs, and
// persists the choice. The folder is still RECORDED with the preference
// off — the recent-folders list reads the same file, and a user who
// wants a blank editor hasn't asked to forget where they've been.
func (a *App) menuToggleSession() {
	a.closeMenu()
	a.sessionEnabled = !a.sessionEnabled
	if a.sessionEnabled {
		a.flash("Session restore on — reopening a folder restores its tabs")
	} else {
		a.flash("Session restore off — folders open with no tabs")
	}
	if err := userconfig.SaveSession(sessionConfigPathFn(), a.sessionEnabled); err != nil {
		a.flash("config: " + err.Error())
	}
}

// sessionToggleLabel is the dynamic menu label for the restore row —
// the toggle-in-place pattern, so the row always names the action it
// will perform rather than the state it's in.
func (a *App) sessionToggleLabel() string {
	if a.sessionEnabled {
		return "Disable session restore"
	}
	return "Enable session restore"
}

// hasRecentFolders gates the Recent folders row: with nothing but the
// current folder on record there is no list to show.
func (a *App) hasRecentFolders() bool {
	// The host's frecency list stands on its own: inside cats the picker
	// is worth opening on the very first run, before this editor has been
	// anywhere (catsfrecency.go). So does the local half: a repository
	// with history has somewhere to go even on a first-ever folder.
	if len(a.cats.recents) > 0 || a.hasRecentLocations() {
		return true
	}
	if a.sessionStore == nil {
		return false
	}
	cur := session.Normalize(a.rootDir)
	for _, root := range a.sessionStore.Recent() {
		if root != cur {
			return true
		}
	}
	return false
}
