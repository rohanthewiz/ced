// =============================================================================
// File: internal/app/gitpanel.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-09
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// gitpanel.go implements the collapsible git panel — an IntelliJ-style
// review surface pinned to the lower portion of the editor area:
// changed files on the left, the selected file's diff against HEAD on
// the right. Its job is "let me eyeball the diffs before I commit",
// so it shows staged + unstaged changes combined (`git diff HEAD`) —
// the sum of what a commit could include — not just the index.
//
// It is NOT a modal: click a file to see its diff, tick its checkbox to
// add it to the multi-selection, hit "Actions ▾" in the header to run
// something over that selection, double-click a diff line to jump the
// editor there, drag the header rule to resize, wheel to scroll, ✕ or
// Esc-g to collapse. It follows the find bar's "strip that owns part
// of the layout" precedent rather than the single-slot overlay
// system. Opening it gives it the keyboard, and the arrows walk the
// file list (gitpanelkeys.go). Esc-= / Esc-- resize from the keyboard.
//
// House patterns in play:
//   - Best-effort git: list/diff failures render an empty panel, never
//     an error. The panel refreshes with git status on the 10s tick.
//   - Custom tcell events: diffs are fetched on a goroutine and posted
//     back as gitPanelDiffEvent; only the main loop mutates state. When a
//     diff is asked for is gitpaneldiff.go's business.

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/theme"
)

const (
	// gitPanelMinHeight is the floor below which the panel stops being
	// useful (header + a handful of diff rows). gitPanelMaxHeight caps
	// the land-grab on tall terminals — the editor stays the main
	// surface; the panel is a review strip, not a second editor.
	gitPanelMinHeight = 6
	gitPanelMaxHeight = 18

	// File-list column bounds. 24 fits "[x] M internal/app/x.go" shapes
	// (checkbox + code + a useful chunk of path) without wasting diff
	// columns. The ceiling is NOT a second constant: a fixed cap made
	// the list unable to show a deep path however wide the terminal was,
	// which is exactly the case a drag is reached for. What the list may
	// not do is starve the pane it exists to explain, so the reserve is
	// stated on the DIFF side instead — the list grows until the diff
	// text is down to gitPanelMinDiffW columns.
	gitPanelMinListW = 24
	gitPanelMinDiffW = 40

	// gitPanelCheckboxW is the width of the select-checkbox gutter at the
	// left of each file row — " [x] " — and therefore also the click
	// target: presses at x < px+gitPanelCheckboxW tick the box, presses
	// beyond it highlight the row. One constant so draw and hit-test agree.
	gitPanelCheckboxW = 5

	// gitPanelMinEditorRows is how much editor a user-driven resize
	// must leave standing — the panel is a review strip, and dragging
	// the editor down to nothing helps nobody. Same idea as
	// minEditorAfterDrag for the sidebar splitter.
	gitPanelMinEditorRows = 5

	// gitPanelResizeStep is how many rows the Esc-= / Esc-- leaders
	// grow / shrink the panel per press. Two rows per press means a
	// noticeable change without needing to mash the key.
	gitPanelResizeStep = 2
)

// gitPanelUntrackedHeader labels the synthesized all-added view for
// untracked files. diffTargetLine keys off it too, so the two sides of
// the synthetic format can't drift apart.
const gitPanelUntrackedHeader = "new file (untracked)"

// gitPanelFile is one changed entry in the panel's file list: the
// absolute path (diff commands and selection identity), the
// project-relative label the list renders, and the two-char porcelain
// XY code that picks the row's color, its staged emphasis, which action
// rows apply, and the untracked diff fallback.
type gitPanelFile struct {
	Path string
	Rel  string
	Code string
}

// gitStageState classifies a porcelain XY code: nothing staged,
// everything staged, or a mix (index and work tree both carry changes —
// e.g. "MM" after editing a staged file). It drives the list row's
// staged emphasis and gates the Stage / Unstage action rows.
type gitStageState int

const (
	stageNone gitStageState = iota
	stagePartial
	stageFull
)

// gitPanelStageState reads a porcelain XY code into a gitStageState.
// The X column says whether the index has changes (anything but ' ',
// '?', '!'); the Y column says whether the work tree still differs from
// the index. Staged X + dirty Y = partial.
func gitPanelStageState(code string) gitStageState {
	if len(code) < 2 {
		return stageNone
	}
	switch code[0] {
	case ' ', '?', '!':
		return stageNone
	}
	if code[1] != ' ' {
		return stagePartial
	}
	return stageFull
}

// gitPanelCheckbox is the three-cell glyph drawn at the left of each
// file row. It marks SELECTION, not stage state: what's ticked is what
// the header's Actions button operates on. Staging moved out of the box
// and into those actions because one gesture can't carry a dozen verbs
// — the porcelain XY code beside the box still shows what's staged,
// exactly as `git status -s` prints it.
func gitPanelCheckbox(checked bool) string {
	if checked {
		return "[x]"
	}
	return "[ ]"
}

// gitPanelState is the panel's whole state, mutated only on the main
// loop. Selection and scroll survive a collapse — reopening the panel
// puts the user back where they were, same as the sidebar toggle.
type gitPanelState struct {
	open bool
	// The panel's SIZE no longer lives here: a tool window's extent is
	// stored per tool and per axis in the layout (toolwindow.go), which
	// is what lets the same panel be dragged wide on the bottom edge and
	// narrow on the left without the two numbers fighting — and what
	// gets remembered per project. Read it through gitPanelHeight /
	// gitPanelHeight, or a.toolWidth(toolGit) on a vertical edge.
	// listWidth is the user-chosen file-list column count from a
	// list/diff divider drag; 0 means "auto" (a third of the panel).
	// The horizontal twin of height, same session-only lifetime.
	listWidth int
	files     []gitPanelFile
	// selected is the highlighted row — what the diff pane shows, and
	// the fallback target when nothing is ticked. checked is the
	// multi-selection the Actions button acts on, keyed by absolute path
	// so it survives the list being rebuilt (a refresh reorders and
	// re-slices files; paths are stable). Entries whose file dropped out
	// of the change list are pruned on refresh — a stale tick would
	// silently widen the next action's blast radius.
	selected   int
	checked    map[string]bool
	listScroll int
	// reviewed is the pre-commit survey's record of what has actually
	// been READ (gitpanelwalk.go) — a different question from checked,
	// which is what the Actions button operates on. Keyed by absolute
	// path and pruned on refresh for the same reason checked is, only
	// more urgently: the survey's terminal commit targets this set.
	// walk is true while the survey owns the keyboard.
	reviewed map[string]bool
	walk     bool
	// focused is true while the file list has the keyboard, never together
	// with walk (gitpanelkeys.go).
	focused bool
	// diffPath is the path diffLines belong to. It lags selection while
	// a fetch is in flight and is what makes stale async results
	// detectable (see handleGitPanelDiff). diffSide names which of
	// git's two diffs the lines came from, which is what decides
	// whether a hunk can be staged, unstaged, or reverted — see
	// gitpanelhunks.go.
	diffPath  string
	diffLines []string
	diffSide  diffSide
	// diffScroll counts DISPLAY rows (diffview.go) — the same as lines
	// in the unified layout, fewer when side by side pairs them.
	diffScroll int
	// diffWS records that diffLines came from `git diff -w`. Such a
	// diff's hunks do not apply (git checks the whitespace the diff
	// left out), so the hunk verbs stand down while it is on screen —
	// keyed on what was LOADED, not on the switch, so the interval
	// between flipping it and the new diff arriving can't stage a hunk
	// of the wrong kind.
	diffWS bool
	// read is the diff read in flight, nil when there is none
	// (gitpaneldiff.go).
	read *gitPanelRead
	// pane is diffview.go's layout cache and change cursor.
	pane diffPane
	// revealLine, when non-zero, is 1 + the buffer line the next diff to
	// arrive should be scrolled to: set when in-place editing ends
	// (diffeditgit.go), so the review comes back on the hunk the caret
	// was in rather than at the top. Consumed by handleGitPanelDiff.
	revealLine int
}

// gitPanelDiffEvent carries one file's freshly-fetched diff text from
// the background goroutine to the main loop. side travels WITH the
// lines rather than being re-derived from them on arrival: for an
// unmixed file the display carries no marker to derive it from, and a
// guess would be the difference between staging a hunk and being told
// "patch does not apply".
type gitPanelDiffEvent struct {
	when  time.Time
	path  string
	lines []string
	side  diffSide
	// ws says the diff was asked for whitespace-blind (git diff -w).
	ws bool
	// read is the read this answers (gitpaneldiff.go).
	read *gitPanelRead
}

// When satisfies the tcell.Event interface.
func (e *gitPanelDiffEvent) When() time.Time { return e.when }

// -----------------------------------------------------------------------------
// Toggle + refresh
// -----------------------------------------------------------------------------

// menuToggleGitPanel is the ≡ menu / Esc-g entry point. Opening
// refreshes immediately so the list reflects this instant, not the
// last 10s tick; collapsing keeps the state for a cheap reopen.
func (a *App) menuToggleGitPanel() {
	a.closeMenu()
	// Outside a repo there's nothing to review — the menu row is
	// already dimmed via hasGitRepo; this guard gives the Esc-g leader
	// the same silent no-op the other leaders promise. Collapsing an
	// already-open panel is always allowed.
	if !a.gitPanel.open && !a.gitIsRepo {
		return
	}
	// Single occupancy on whichever edge the panel is docked to is
	// claimDock's job now, and the panel's own open/close machinery is
	// openGitPanelTool / closeGitPanelTool. See toolwindow.go.
	a.toggleTool(toolGit)
}

// gitPanelToggleLabel is the dynamic menu label — reads as the action
// it will perform, mirroring the sidebar toggle's convention.
func (a *App) gitPanelToggleLabel() string {
	if a.gitPanel.open {
		return "Hide git panel"
	}
	return "Show git panel"
}

// refreshGitPanelFiles reloads the changed-file list, preserving the
// selection by path (the identity-preserving-refresh idea from the
// file tree, minus the tree). No-op while the panel is collapsed so a
// hidden surface pays no git forks.
//
// This is the panel's OWN read, for the moments it must be current right
// now (opening the panel, its own verbs). The status snapshot does not
// come through here: it already holds the same list and hands it to
// setGitPanelFiles (gitsnapshot.go), so the tick no longer forks a second
// `git status` on the main loop whenever the panel is up.
func (a *App) refreshGitPanelFiles() {
	if !a.gitPanel.open {
		return
	}
	a.setGitPanelFiles(loadGitStatusFiles(a.rootDir))
}

// setGitPanelFiles installs files as the panel's list and re-derives
// everything that hangs off it: the selection (kept by path), the tick
// set and reviewed marks (pruned to what is still listed), the scrolls,
// and the diff pane. No-op while the panel is collapsed. The shared tail
// of refreshGitPanelFiles and the snapshot's apply.
func (a *App) setGitPanelFiles(files []gitPanelFile) {
	if !a.gitPanel.open {
		return
	}
	prevPath := ""
	if f, ok := a.gitPanelSelectedFile(); ok {
		prevPath = f.Path
	}
	a.gitPanel.files = files
	a.gitPanel.selected = 0
	for i, f := range a.gitPanel.files {
		if f.Path == prevPath {
			a.gitPanel.selected = i
			break
		}
	}
	a.gitPanelPruneChecked()
	a.gitPanelPruneReviewed()
	a.gitPanelClampScrolls()
	a.gitPanelEnsureSelectedVisible()
	if f, ok := a.gitPanelSelectedFile(); ok {
		a.requestGitPanelDiff(f)
	} else {
		// Nothing changed anymore (e.g. the user just committed) —
		// clear the stale diff instead of showing text for a file
		// that's no longer listed. The survey ends with it: there is
		// nothing left to walk, and a walk flag outliving its list
		// would leave the keyboard captured by an empty panel.
		//
		// A pane being EDITED keeps its text: the list empties the moment
		// the edit reverts the file to HEAD and auto-save lands it, and
		// throwing the user out mid-keystroke for that would punish the
		// very edit that produced it. Editing ends by its own rules
		// (diffedit.go), and git's diff is asked for then.
		if !a.diffEditOn(diffSurfGit) {
			a.gitPanel.diffPath = ""
			a.gitPanel.diffLines = nil
			a.gitPanel.diffSide = sideNone
			a.gitPanel.diffScroll = 0
		}
		a.stopGitPanelWalk()
		a.gitPanel.focused = false // nothing left to move among either
	}
}

// gitPanelSelectedFile returns the currently selected entry, ok=false
// when the list is empty.
func (a *App) gitPanelSelectedFile() (gitPanelFile, bool) {
	s := a.gitPanel.selected
	if s < 0 || s >= len(a.gitPanel.files) {
		return gitPanelFile{}, false
	}
	return a.gitPanel.files[s], true
}

// -----------------------------------------------------------------------------
// Multi-selection — the tick set the Actions button operates on
// -----------------------------------------------------------------------------

// gitPanelIsChecked reports whether path carries a tick. Reading a nil
// map is legal in Go, so the zero-value panel needs no initialisation.
func (a *App) gitPanelIsChecked(path string) bool {
	return a.gitPanel.checked[path]
}

// gitPanelToggleChecked flips one file's tick, lazily creating the set.
// Unticking deletes the key rather than storing false so len() is the
// selection count and pruning stays a straight membership test.
func (a *App) gitPanelToggleChecked(path string) {
	if a.gitPanel.checked[path] {
		delete(a.gitPanel.checked, path)
		return
	}
	if a.gitPanel.checked == nil {
		a.gitPanel.checked = make(map[string]bool)
	}
	a.gitPanel.checked[path] = true
}

// gitPanelCheckedCount is the tick count shown in the header and used to
// decide whether actions target the selection or the highlighted row.
func (a *App) gitPanelCheckedCount() int {
	return len(a.gitPanel.checked)
}

// gitPanelSelectAll ticks every listed file; gitPanelClearChecked drops
// the whole set. Both are Actions rows — bulk work starts with "all of
// them" far more often than with twenty individual clicks.
func (a *App) gitPanelSelectAll() {
	if len(a.gitPanel.files) == 0 {
		return
	}
	a.gitPanel.checked = make(map[string]bool, len(a.gitPanel.files))
	for _, f := range a.gitPanel.files {
		a.gitPanel.checked[f.Path] = true
	}
}

// gitPanelClearChecked empties the selection; see gitPanelSelectAll.
func (a *App) gitPanelClearChecked() {
	a.gitPanel.checked = nil
}

// gitPanelPruneChecked drops ticks for files that no longer appear in
// the change list — committed, discarded, or reverted since the tick
// went on. Without it a path could sit invisibly in the set and get
// swept into a later bulk action the user never saw it in.
func (a *App) gitPanelPruneChecked() {
	if len(a.gitPanel.checked) == 0 {
		return
	}
	live := make(map[string]bool, len(a.gitPanel.files))
	for _, f := range a.gitPanel.files {
		live[f.Path] = true
	}
	for p := range a.gitPanel.checked {
		if !live[p] {
			delete(a.gitPanel.checked, p)
		}
	}
}

// loadGitStatusFiles returns the changed entries under rootDir in
// porcelain order, with their XY codes. Same best-effort contract as
// loadGitStatus; entries outside rootDir are filtered because the
// panel reviews the project the editor has open, not the whole repo.
//
// It reads the same porcelain v2 stream the snapshot does, through the
// same parser (gitstatus.go's parsePorcelainV2), so the list the panel
// loads itself and the list the snapshot hands it can never be spelled
// two ways.
func loadGitStatusFiles(rootDir string) []gitPanelFile {
	if rootDir == "" {
		return nil
	}
	toplevel := gitToplevel(rootDir)
	out, err := gitReadOutput("-C", rootDir, "status", "--porcelain=v2", "-z")
	if err != nil || toplevel == "" {
		return nil
	}
	return gitPanelFilesFrom(parsePorcelainV2(out).Entries, toplevel, rootDir)
}

// gitPanelFilesFrom builds the panel's rows from parsed status entries:
// absolute path, label relative to rootDir, and the v1-spelled XY code
// the panel draws verbatim. A rename is listed under its NEW path — what
// exists on disk and what a diff can be shown for. Entries outside
// rootDir are dropped (rootDir is often a subfolder of the repo). nil
// when nothing is left, matching an empty status.
func gitPanelFilesFrom(entries []porcelainEntry, toplevel, rootDir string) []gitPanelFile {
	var files []gitPanelFile
	for _, e := range entries {
		if e.Path == "" {
			continue
		}
		abs := filepath.Join(toplevel, e.Path)
		if !pathInside(abs, rootDir) {
			continue
		}
		label, err := filepath.Rel(rootDir, abs)
		if err != nil {
			label = e.Path
		}
		files = append(files, gitPanelFile{Path: abs, Rel: label, Code: e.XY})
	}
	return files
}

// -----------------------------------------------------------------------------
// Diff fetching — goroutine side
// -----------------------------------------------------------------------------

// loadGitPanelDiff produces the text lines shown in the diff pane, and
// says which of git's diffs they came from. Runs on a goroutine
// (gitpaneldiff.go decides when), so it touches no App state. Once ctx is
// cancelled nobody wants the answer, and what it returns means nothing.
//
// Untracked files (and anything HEAD can't diff, like a staged add on an
// unborn branch) fall back to the file's own content rendered as pure
// additions — IntelliJ does the same so a brand-new file is still
// reviewable.
//
// It asks git's two questions separately — `git diff` (work tree vs
// index) and `git diff --cached` (index vs HEAD) — rather than the one
// union question `git diff HEAD`. The panel still shows the same sum of
// "what a commit could include", and for the overwhelmingly common
// one-sided file the bytes are IDENTICAL to the union's, because a file
// whose index matches HEAD has no staged half and vice versa.
//
// The split earns its second fork on the half-staged ("MM") file, which
// is exactly the file the survey creates the moment someone stages one
// hunk of it:
//
//   - The union's hunks belong to NEITHER the index nor the work tree,
//     so no `git apply` can address them (gitpanelhunks.go).
//   - The union silently merges two different states of the same lines
//     into one listing, which is a diff of something that exists
//     nowhere.
//
// Labelled sections say which half is which; the labels only appear
// when both halves exist, so nothing changes for the common case.
//
// The union survives as a FALLBACK for the shapes neither question
// claimed — and the untracked synthesis behind that, unchanged. Both
// report sideNone: their hunks are real to read and unsafe to apply.
//
// ws asks every one of git's questions with -w (diffview.go's ignore
// whitespace switch). The untracked synthesis has no whitespace to
// ignore and is unchanged.
func loadGitPanelDiff(ctx context.Context, rootDir string, f gitPanelFile, ws bool) ([]string, diffSide) {
	gitDiff := func(args ...string) []string {
		full := []string{"-C", rootDir, "diff", "--no-color"}
		if ws {
			full = append(full, "-w")
		}
		full = append(full, args...)
		full = append(full, "--", f.Path)
		out, err := gitReadOutputCtx(ctx, full...)
		if err != nil {
			return nil
		}
		return splitDiffLines(out)
	}
	staged := gitDiff("--cached")
	unstaged := gitDiff()

	switch {
	case len(staged) > 0 && len(unstaged) > 0:
		// Staged first: it reads in commit order — what the index
		// already holds, then what it doesn't.
		lines := make([]string, 0, len(staged)+len(unstaged)+2)
		lines = append(lines, gitPanelStagedMarker)
		lines = append(lines, staged...)
		lines = append(lines, gitPanelUnstagedMarker)
		lines = append(lines, unstaged...)
		return lines, sideMixed
	case len(staged) > 0:
		return staged, sideStaged
	case len(unstaged) > 0:
		return unstaged, sideUnstaged
	}

	// Neither question had an answer. `diff HEAD` is the fallback for
	// anything the pair missed (a shape git reports only against the
	// commit, not against the index).
	head := []string{"-C", rootDir, "diff", "HEAD", "--no-color"}
	if ws {
		head = append(head, "-w")
	}
	if out, err := gitReadOutputCtx(ctx, append(head, "--", f.Path)...); err == nil {
		if lines := splitDiffLines(out); len(lines) > 0 {
			return lines, sideNone
		}
	}
	// Cancelled: don't read a file, perhaps a big one, for nobody.
	if ctx.Err() != nil {
		return nil, sideNone
	}
	// Empty diff + untracked file: synthesize an all-added view from
	// disk, capped implicitly by the panel's scroll (no need to limit
	// here; even large files are just a []string).
	if strings.HasPrefix(f.Code, "?") {
		content, err := os.ReadFile(f.Path)
		if err != nil {
			return nil, sideNone
		}
		lines := []string{gitPanelUntrackedHeader}
		for _, ln := range strings.Split(strings.TrimRight(string(content), "\n"), "\n") {
			lines = append(lines, "+"+ln)
		}
		return lines, sideNone
	}
	return nil, sideNone
}

// splitDiffLines converts raw git output into display lines, dropping
// the trailing newline's empty tail so the pane doesn't end on a
// phantom blank row.
func splitDiffLines(out []byte) []string {
	trimmed := strings.TrimRight(string(out), "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

// handleGitPanelDiff stores a completed diff fetch. Runs on the main
// loop only. Results for a file the user has already clicked away
// from are dropped — same staleness rule as LSP hover. Reached through
// landGitPanelDiff (gitpaneldiff.go), which keeps count of the reads.
func (a *App) handleGitPanelDiff(e *gitPanelDiffEvent) {
	if !a.gitPanel.open {
		return
	}
	f, ok := a.gitPanelSelectedFile()
	if !ok || f.Path != e.path {
		return
	}
	// A diff asked for under the other whitespace setting is as stale as
	// one for another file: the switch flipped while it was in flight,
	// and the newer request is on its way.
	if e.ws != a.diffIgnoreWS {
		return
	}
	// While the pane is being edited it shows ced's own live diff of the
	// BUFFER; git's answer describes the disk and would end the session.
	// Leaving asks git again (gitPanelLeaveEdit).
	if a.diffEditOn(diffSurfGit) {
		return
	}
	if a.gitPanel.diffPath != e.path {
		a.gitPanel.diffScroll = 0
	}
	a.gitPanel.diffPath = e.path
	a.gitPanel.diffLines = e.lines
	a.gitPanel.diffSide = e.side
	a.gitPanel.diffWS = e.ws
	// Back from editing: land on the hunk the caret was in.
	if a.gitPanel.revealLine > 0 {
		k := a.gitPanel.revealLine - 1
		a.gitPanel.revealLine = 0
		a.gitPanelDiffRows()
		if r := diffRowNearNewLine(&a.gitPanel.pane, e.lines, k); r >= 0 {
			_, _, _, ph := a.gitPanelRect()
			a.gitPanel.diffScroll = r - (ph-1)/2
		}
	}
	a.gitPanelClampScrolls()
}

// -----------------------------------------------------------------------------
// Geometry — one source for draw AND mouse routing
// -----------------------------------------------------------------------------

// gitPanelHeight returns the panel's row count when it is docked to the
// bottom edge. A thin read of the tool layer, which owns the stored number
// and the one clamp every tool on every edge goes through — a user-set
// extent wins, auto derives from the window, and both are re-clamped
// live so a terminal resize can never leave a remembered size that
// squeezes the editor out. See toolwindow.go.
func (a *App) gitPanelHeight() int { return a.toolHeight(toolGit) }

// resizeGitPanel records a user-chosen height and re-clamps the scroll
// offsets against the new viewport.
func (a *App) resizeGitPanel(target int) {
	a.setToolHeight(toolGit, target)
	a.gitPanelClampScrolls()
}

// dragGitPanelTo resizes the panel so its header rule tracks the mouse
// row during a drag — same "glued to the cursor" feel as the sidebar
// splitter. Only the bottom edge has a header-rule handle; a vertical
// dock resizes by its seam instead (see splitter.go).
func (a *App) dragGitPanelTo(y int) {
	a.dragDockTo(dockBottom, y)
}

// growGitPanel / shrinkGitPanel are the Esc-= / Esc-- leader targets.
// Silent no-ops while the panel is collapsed, per the leader contract.
// There are deliberately no menu rows for these: resize has a primary
// mouse path (dragging the header or the seam), the same reasoning that
// leaves the splitters without menu entries.
func (a *App) growGitPanel() {
	if !a.gitPanel.open {
		return
	}
	a.growDock(a.toolDock(toolGit), gitPanelResizeStep)
}

// shrinkGitPanel steps the panel smaller; see growGitPanel.
func (a *App) shrinkGitPanel() {
	if !a.gitPanel.open {
		return
	}
	a.shrinkDock(a.toolDock(toolGit), gitPanelResizeStep)
}

// gitPanelRect returns the panel's on-screen rectangle, wherever it is
// docked — see toolRect. On the bottom edge that is the editor-wide band
// above the find bar and the stripe; on a vertical one, a full-height
// strip one column narrower than the block.
func (a *App) gitPanelRect() (x, y, w, h int) { return a.toolRect(toolGit) }

// gitPanelListWidth clamps a desired file-list column width for a panel
// of total width w into the legal band. A desired <= 0 means "auto" — a
// third of the panel.
//
// Precedence is the Find-all dock's: the diff pane's reserve caps the
// column, but the list's own floor is applied LAST and wins on a panel
// too narrow for both — a file list too narrow to read is worse than a
// cramped diff, since the list is what you steer the diff with. The
// reserve counts the three columns the seam itself spends (divider plus
// the blank gutter each side), so gitPanelMinDiffW really is diff TEXT.
func gitPanelListWidth(w, desired int) int {
	lw := desired
	if lw <= 0 {
		lw = w / 3
	}
	if max := w - gitPanelMinDiffW - 3; lw > max {
		lw = max
	}
	if lw < gitPanelMinListW {
		lw = gitPanelMinListW
	}
	return lw
}

// gitPanelListW returns the effective file-list column width for a panel
// of total width pw: the user's chosen width from a divider drag, or the
// auto third when listWidth is 0 — clamped either way. The single source
// every draw / hit-test / resize path consults so they can't drift.
func (a *App) gitPanelListW(pw int) int {
	return gitPanelListWidth(pw, a.gitPanel.listWidth)
}

// gitPanelDividerX returns the screen column of the file-list/diff
// divider — the draggable resize handle between the two panes — or -1
// when the panel is closed. Mirrors splitterX's contract for the sidebar.
func (a *App) gitPanelDividerX() int {
	if !a.gitPanel.open {
		return -1
	}
	px, _, pw, _ := a.gitPanelRect()
	return px + a.gitPanelListW(pw)
}

// The grip glyph and the middle-rows test both live in splitter.go now
// — the seam inside a git panel and the seams between the editor and
// its docked strips are the same affordance, so they share one
// implementation rather than mirroring each other's.

// gitPanelDividerHit reports whether a body-row press at column x lands
// on the list/diff seam. The zone is the divider column PLUS one cell
// each side: a one-column target is a coin flip with a mouse, and both
// neighbours are free — the list truncates its text a column short of
// the divider (drawGitPanelListRow), and the diff pane already leaves a
// blank gutter before its first character. Three columns is the whole
// fix; anything wider starts eating clicks that mean something.
func (a *App) gitPanelDividerHit(x int) bool {
	dx := a.gitPanelDividerX()
	return dx >= 0 && x >= dx-1 && x <= dx+1
}

// dragGitListDivTo resizes the file-list column so the divider tracks the
// mouse x during a drag — the internal-seam twin of dragGitPanelTo, glued
// to the cursor the same way the sidebar splitter is.
func (a *App) dragGitListDivTo(x int) {
	px, _, _, _ := a.gitPanelRect()
	a.resizeGitPanelListWidth(x - a.dragSplitOffset - px)
}

// resizeGitPanelListWidth records a user-chosen file-list column width,
// clamped to the legal band for the current panel width. Width doesn't
// change the visible row count, so unlike resizeGitPanel it leaves the
// scroll offsets alone.
func (a *App) resizeGitPanelListWidth(target int) {
	_, _, pw, _ := a.gitPanelRect()
	a.gitPanel.listWidth = gitPanelListWidth(pw, target)
}

// gitPanelCloseRect returns the ✕ collapse button's rectangle in the
// header row — computed here once so draw and click hit-testing can't
// drift apart (the btnRect house rule).
func (a *App) gitPanelCloseRect() btnRect {
	px, py, pw, _ := a.gitPanelRect()
	return btnRect{x: px + pw - 4, y: py, w: 3}
}

// gitPanelActionsLabel is the header button's text. Its rune width is
// the click target's width too, so draw and hit-test share one source.
// The ▾ says "this opens a list" — the actions themselves live in the
// fuzzy picker, per the house rule that every choose-one-from-a-list UI
// reuses the palette rather than growing a bespoke dropdown.
const gitPanelActionsLabel = " Actions ▾ "

// gitPanelActionsRect returns the Actions button's rectangle, pinned to
// the left of the header row where the title used to start — the header
// is also the height-drag handle, so gitPanelPress has to carve this
// span out before it starts a drag.
func (a *App) gitPanelActionsRect() btnRect {
	px, py, _, _ := a.gitPanelRect()
	return btnRect{x: px + 1, y: py, w: runeLen(gitPanelActionsLabel)}
}

// gitPanelContains reports whether (x, y) falls inside the open panel.
// Callers check gitPanel.open first; kept separate so the mouse router
// reads as a plain geometry question.
func (a *App) gitPanelContains(x, y int) bool {
	px, py, pw, ph := a.gitPanelRect()
	return x >= px && x < px+pw && y >= py && y < py+ph
}

// gitPanelClampScrolls pins both scroll offsets into range after any
// list/diff mutation. Unlike the editor's overscroll, the panel clamps
// hard — it's a viewer, and half a screen of void below a diff reads
// as "the diff is longer" when it isn't.
func (a *App) gitPanelClampScrolls() {
	_, _, _, ph := a.gitPanelRect()
	visible := ph - 1 // header row
	clamp := func(scroll, total int) int {
		max := total - visible
		if max < 0 {
			max = 0
		}
		if scroll > max {
			scroll = max
		}
		if scroll < 0 {
			scroll = 0
		}
		return scroll
	}
	a.gitPanel.listScroll = clamp(a.gitPanel.listScroll, len(a.gitPanel.files))
	a.gitPanel.diffScroll = clamp(a.gitPanel.diffScroll, len(a.gitPanelDiffRows()))
}

// gitPanelDiffRows is the diff pane's display rows in the current
// layout (diffview.go).
func (a *App) gitPanelDiffRows() []diffRow {
	return a.gitPanel.pane.layout(a.gitPanel.diffLines, a.diffSplit)
}

// gitPanelToolbar lays out the shared diff toolbar (▲ ▼ split ws) in
// the header, right-aligned against the ✕. It never starts left of the
// header's own left-hand buttons; the title and the tick count yield
// to it, being labels rather than controls.
func (a *App) gitPanelToolbar() []diffToolBtn {
	actions := a.gitPanelActionsRect()
	minX := actions.x + actions.w + 1
	if review := a.gitPanelReviewRect(); review.w > 0 {
		minX = review.x + review.w + 1
	}
	return diffToolbarEdit(minX, a.gitPanelCloseRect().x-1, actions.y, a.diffEditOn(diffSurfGit))
}

// gitPanelEnsureSelectedVisible snaps the list scroll so the selected
// row is on-screen. Called only when the selection itself moves (click,
// refresh reshuffling indexes) — NOT from generic clamping, or wheel
// scrolling the list away from the selection would snap right back
// (the same bug the editor's cursorMoved flag guards against).
func (a *App) gitPanelEnsureSelectedVisible() {
	_, _, _, ph := a.gitPanelRect()
	visible := ph - 1
	if a.gitPanel.selected < a.gitPanel.listScroll {
		a.gitPanel.listScroll = a.gitPanel.selected
	}
	if visible > 0 && a.gitPanel.selected >= a.gitPanel.listScroll+visible {
		a.gitPanel.listScroll = a.gitPanel.selected - visible + 1
	}
}

// -----------------------------------------------------------------------------
// Mouse
// -----------------------------------------------------------------------------

// gitPanelPress routes an initial left press inside the panel and
// reports the drag it started, if any, as a dragMode string the caller
// hands straight to a.dragMode ("" for none). The header rule outside
// the two buttons is the height handle ("gitpanel"); the list/diff
// divider column on any body row is the width handle ("gitlistdiv");
// Actions ▾ opens the action picker, the ✕ collapses; everything else
// is a plain click.
func (a *App) gitPanelPress(x, y int) (dragMode string) {
	_, py, _, _ := a.gitPanelRect()
	a.noteDiffSurface(diffSurfGit)
	if y == py {
		if a.gitPanelActionsRect().contains(x, y) {
			a.openGitPanelActions()
			return ""
		}
		if a.diffToolbarPress(diffSurfGit, a.gitPanelToolbar(), x, y) {
			return ""
		}
		// The survey button is the mouse's `n`: it starts the walk, or
		// steps it. Carved out of the header's drag span for the same
		// reason Actions ▾ is.
		if a.gitPanelReviewRect().contains(x, y) {
			if a.gitPanel.walk {
				a.gitPanelWalkNext()
			} else {
				a.startGitPanelWalk()
			}
			return ""
		}
		if !a.gitPanelCloseRect().contains(x, y) {
			return "gitpanel"
		}
	}
	if y > py && a.gitPanelDividerHit(x) {
		// Carry how far off the seam the grab landed, so a three-column
		// zone doesn't shift the divider the instant the mouse twitches
		// (see App.dragSplitOffset).
		a.dragSplitOffset = x - a.gitPanelDividerX()
		return "gitlistdiv"
	}
	// The diff pane being edited belongs to the edit session: caret,
	// selection drag, per-change chips (diffedit.go). The file list
	// beside it keeps its own clicks.
	if a.diffEditOn(diffSurfGit) && y > py && x > a.gitPanelDividerX() {
		return a.diffEditPress(x, y)
	}
	// Any other press in the body takes the keyboard. Before the click is
	// run, because that may hand it on: a double-click opens the file.
	// Ticking a box beside a diff being edited leaves the keys with the
	// edit, unless the click picked another file and so ended it.
	editing := a.diffEditOn(diffSurfGit)
	if y > py && !editing {
		a.focusGitPanel()
	}
	// A hunk chip's press is the chip's alone: asked BEFORE the click
	// runs it (a verb may replace the diff), and it starts no selection.
	onChip := a.gitPanelHunkChipHit(x, y)
	// A press on the new side's text starts editing the file right there
	// (diffeditgit.go) — after the chips, which sit on "@@" rows and so
	// never on text this would claim. The click is recorded so a quick
	// second one selects the word once the session is up.
	if !onChip && y > py && x > a.gitPanelDividerX() && a.gitEditable() {
		if at, ok := a.gitEditTargetAt(x, y); ok {
			a.gitEditStart(at, y-py-1)
			a.lastClick = clickRecord{x: x, y: y, when: time.Now()}
			if a.diffEditOn(diffSurfGit) {
				return diffEditDragMode
			}
			return ""
		}
	}
	a.gitPanelClick(x, y)
	if editing && !a.diffEditOn(diffSurfGit) {
		a.focusGitPanel()
	}
	// A press on the diff text also arms a drag-select (N-087), after
	// the click so the double-click jump keeps working — the git log's
	// order (gitLogPress).
	if !onChip && a.diffSelArm("gitpanelsel", x, y) {
		return "gitpanelsel"
	}
	return ""
}

// gitPanelClick routes a left press inside the panel: the header's ✕
// collapses, a file-list row selects that file and fetches its diff,
// and a double-click on a diff line jumps the editor to that line —
// the panel's whole reason to exist is "spot something, go fix it".
func (a *App) gitPanelClick(x, y int) {
	if a.gitPanelCloseRect().contains(x, y) {
		a.closeGitPanelTool()
		return
	}
	px, py, pw, _ := a.gitPanelRect()
	if y == py {
		return // header row outside the ✕ (drag is handled in gitPanelPress)
	}
	if x >= px+a.gitPanelListW(pw) {
		// The hunk chips get first refusal — a verb click must never
		// double as the first half of a jump-to-line double-click.
		if a.gitPanelHunkClick(x, y) {
			return
		}
		// Diff pane: single clicks are inert, a double-click jumps.
		// Reuses the editor's lastClick record + window so the two
		// double-click gestures feel identical.
		now := time.Now()
		if a.lastClick.x == x && a.lastClick.y == y && now.Sub(a.lastClick.when) < doubleClickMs {
			a.lastClick = clickRecord{}
			// The row is a DISPLAY row; the jump wants the unified
			// line behind it (the new side's, when side by side).
			a.gitPanelDiffRows()
			if line := a.gitPanel.pane.lineAt(a.gitPanel.diffScroll + (y - py - 1)); line >= 0 {
				a.gitPanelJumpToDiffRow(line)
			}
			return
		}
		a.lastClick = clickRecord{x: x, y: y, when: now}
		return
	}
	idx := a.gitPanel.listScroll + (y - py - 1)
	if idx < 0 || idx >= len(a.gitPanel.files) {
		return
	}
	if x == px+gitPanelReviewColumn {
		// The review column: say "I've read this" (or take it back) by
		// hand, for the file you reviewed in the editor rather than in
		// the strip. Like the checkbox, it doesn't move the highlight.
		a.gitPanelToggleReviewed(a.gitPanel.files[idx].Path)
		return
	}
	if x < px+gitPanelCheckboxW {
		// Checkbox gutter: tick the file without moving the highlight —
		// ticking boxes down the list shouldn't churn the diff pane.
		a.gitPanelToggleChecked(a.gitPanel.files[idx].Path)
		return
	}
	if idx == a.gitPanel.selected {
		return // re-click on the same row: nothing to refetch
	}
	// Clicking a row during a survey is a step like any other, so the
	// file being left still counts as read — the walk is "what you have
	// been shown", however you moved.
	if a.gitPanel.walk {
		if f, ok := a.gitPanelSelectedFile(); ok {
			a.gitPanelMarkReviewed(f.Path)
		}
	}
	a.gitPanelSelect(idx)
}

// gitPanelJumpToDiffRow opens the selected file and moves the cursor
// to the buffer line behind diff row idx. Best-effort like everything
// else here: rows with no line mapping (file headers, an empty pane)
// do nothing, and a stale line past EOF clamps to the last line.
func (a *App) gitPanelJumpToDiffRow(idx int) {
	f, ok := a.gitPanelSelectedFile()
	if !ok {
		return
	}
	line, ok := diffTargetLine(a.gitPanel.diffLines, idx)
	if !ok {
		return
	}
	a.openFile(f.Path)
	t := a.activeTabPtr()
	if t == nil || t.Path != f.Path {
		return // open failed (e.g. a deleted file) — openFile flashed why
	}
	if lc := t.Buffer.LineCount(); line >= lc {
		line = lc - 1
	}
	t.MoveCursorTo(editor.Position{Line: line, Col: 0}, false)
}

// diffTargetLine maps a display row of the diff pane to a 0-based line
// in the file as it exists NOW (the "+" side). It walks the unified
// diff, tracking the new-side line counter that hunk headers reset:
//
//	@@ -a,b +c,d @@   → jump target = c (the hunk's first line)
//	'+' and context   → the tracked line; counter advances
//	'-' (old side)    → the boundary line the deletion sits at;
//	                    counter stays (the text no longer exists)
//	file headers      → no target (before any @@, nothing to map)
//
// The synthesized untracked view maps 1:1 — row N is file line N-1.
func diffTargetLine(lines []string, idx int) (int, bool) {
	if idx < 0 || idx >= len(lines) {
		return 0, false
	}
	if lines[0] == gitPanelUntrackedHeader {
		if idx == 0 {
			return 0, false
		}
		return idx - 1, true
	}
	newLine := 0 // 1-based new-side counter; 0 = still in the file header
	for i := 0; i <= idx; i++ {
		ln := lines[i]
		// A section marker starts a fresh diff (loadGitPanelDiff's
		// mixed form): the counter goes back to "no target yet", or a
		// jump from the staged section would land using the unstaged
		// section's line numbers.
		if isGitPanelMarker(ln) {
			newLine = 0
			if i == idx {
				return 0, false
			}
			continue
		}
		if strings.HasPrefix(ln, "@@") {
			if _, _, c, _, ok := parseHunkHeader(ln); ok {
				newLine = c
				if newLine < 1 {
					newLine = 1 // "+0,0": deletion at the very top
				}
			}
			if i == idx {
				return newLine - 1, newLine > 0
			}
			continue
		}
		if newLine == 0 {
			if i == idx {
				return 0, false // diff --git / index / --- / +++ region
			}
			continue
		}
		if i == idx {
			return newLine - 1, true
		}
		// Deleted lines live on the old side only — every other row
		// occupies a real line in the current file, so advance.
		if !strings.HasPrefix(ln, "-") {
			newLine++
		}
	}
	return 0, false
}

// gitPanelScroll wheels whichever half of the panel the cursor is
// over: file list on the left, diff text on the right.
func (a *App) gitPanelScroll(x, _, delta int) {
	px, _, pw, _ := a.gitPanelRect()
	if x < px+a.gitPanelListW(pw) {
		a.gitPanel.listScroll += delta
		a.gitPanelClampScrolls()
		return
	}
	a.noteDiffSurface(diffSurfGit)
	// During a survey the wheel reads the whole change set as one
	// document: at the end of a file's diff, one more notch moves to the
	// next file. The detent is free — the notch that REACHES the edge
	// clamps and does nothing else, so changing file always costs a
	// deliberate extra push. It never ENDS the survey, though: walking
	// off the last file would put a commit modal on screen in answer to
	// a scroll, which nobody aims that precisely.
	if a.gitPanel.walk {
		switch {
		case delta > 0 && a.gitPanelWalkAtEnd():
			a.gitPanelWalkStep(1)
			return
		case delta < 0 && a.gitPanelWalkAtTop():
			a.gitPanelWalkStep(-1)
			return
		}
	}
	a.gitPanel.diffScroll += delta
	a.gitPanelClampScrolls()
}

// -----------------------------------------------------------------------------
// Drawing
// -----------------------------------------------------------------------------

// drawGitPanel paints the whole panel: header rule with title, count
// and ✕; the file list column; a vertical divider; the diff text with
// unified-diff coloring.
func (a *App) drawGitPanel() {
	px, py, pw, ph := a.gitPanelRect()
	listW := a.gitPanelListW(pw)
	th := a.theme

	headerSt := tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Subtle)
	titleSt := tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Accent).Bold(true)
	listBG := tcell.StyleDefault.Background(th.SidebarBG)
	diffBG := tcell.StyleDefault.Background(th.BG)

	// The two resize handles idle in Subtle and brighten to Accent while
	// grabbed — the same grab-handle language as the sidebar splitter, so
	// the header rule (height) and the list/diff divider (width) both read
	// as "you can drag me" the moment they're seized.
	ruleSt := headerSt
	if a.dragMode == "gitpanel" {
		ruleSt = tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Accent)
	}
	divSt := headerSt
	if a.dragMode == "gitlistdiv" {
		divSt = tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Accent)
	}
	gripSt := tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Muted)

	// Header: a horizontal rule carrying the Actions button, the title,
	// the tick count, and the ✕ — it doubles as the visual border against
	// the editor. Only the two buttons are mandatory; on a narrow panel
	// the title and the count drop out rather than overlapping, since a
	// control you can't click is worse than a label you can't read.
	for cx := px; cx < px+pw; cx++ {
		a.screen.SetContent(cx, py, '─', nil, ruleSt)
	}
	closeBtn := a.gitPanelCloseRect()
	drawAt(a.screen, closeBtn.x, closeBtn.y, " ✕ ", titleSt)
	actions := a.gitPanelActionsRect()
	drawAt(a.screen, actions.x, actions.y, gitPanelActionsLabel,
		tcell.StyleDefault.Background(th.Selection).Foreground(th.Accent).Bold(true))

	// The survey button, lit while the walk owns the keyboard — the
	// same "this surface is live" language the find bar's toggles and
	// the log's ⌕ use. Zero width means the panel is too narrow for it
	// (gitPanelReviewRect), and the drawer drops out with the hit-test.
	if review := a.gitPanelReviewRect(); review.w > 0 {
		st := tcell.StyleDefault.Background(th.SidebarBG).Foreground(offInk(th, th.SidebarBG))
		if a.gitPanel.walk {
			st = tcell.StyleDefault.Background(th.Accent).Foreground(th.BG).Bold(true)
		}
		drawAt(a.screen, review.x, review.y, a.gitPanelReviewLabel(), st)
	}

	// The diff toolbar rides the right end, against the ✕ — above the
	// pane it drives. Labels to its left stop where it starts.
	toolbar := a.gitPanelToolbar()
	a.drawDiffToolbar(toolbar)

	// The tick count sits immediately left of the toolbar so it reads as
	// the set the Actions button will operate on.
	rightEdge := diffToolbarLeft(toolbar, closeBtn.x)
	if n := a.gitPanelCheckedCount(); n > 0 {
		count := " " + itoa(n) + " selected "
		if cx := rightEdge - runeLen(count); cx > actions.x+actions.w {
			drawAt(a.screen, cx, py, count,
				tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Accent))
			rightEdge = cx
		}
	}
	title := " Git changes · " + itoa(len(a.gitPanel.files)) + " "
	if len(a.gitPanel.files) == 1 {
		title += "file "
	} else {
		title += "files "
	}
	// The title starts after the LAST header button on the left, not
	// after Actions ▾ — it used to be drawn straight over the survey
	// button, which is the failure mode a header that grows controls
	// has: the label is optional and the control is not, so the label
	// yields. Both drop out entirely on a narrow panel rather than
	// overlapping (see rightEdge above).
	tx := actions.x + actions.w
	if review := a.gitPanelReviewRect(); review.w > 0 {
		tx = review.x + review.w
	}
	// The unsaved-edits notice (N-153, diffeditgit.go) shares the title's
	// run of the header; gitPanelHeaderLabels decides who yields.
	var notes []string
	if a.gitPanelReviewMissesEdits() {
		notes = gitPanelUnsavedNotes
	}
	showTitle, note := gitPanelHeaderLabels(title, notes, rightEdge-tx)
	if showTitle {
		drawAt(a.screen, tx, py, title, titleSt)
		tx += runeLen(title)
	}
	if note != "" {
		// Warning ink, the colour the editor gives "this needs you" —
		// gold on the sidebar ground, which the tree's recent-folders
		// star already shows reads well.
		drawAt(a.screen, tx, py, note,
			tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.DiagWarning).Bold(true))
	}

	// Body rows.
	for row := 0; row < ph-1; row++ {
		ry := py + 1 + row
		// File list cell fill, then entry text.
		for cx := px; cx < px+listW; cx++ {
			a.screen.SetContent(cx, ry, ' ', nil, listBG)
		}
		a.drawGitPanelListRow(row, px, ry, listW)
		// Divider — the width resize handle, brightened while dragged.
		// Idle, a plain rule reads as a border and nothing else, so the
		// middle rows carry a heavier grip segment in a color a step up
		// from the rule's: the shape says "seize me here" without the
		// divider having to shout on every row.
		glyph, st := '│', divSt
		if a.dragMode != "gitlistdiv" && splitterIsGrip(row, ph-1) {
			glyph, st = splitterGrip, gripSt
		}
		a.screen.SetContent(px+listW, ry, glyph, nil, st)
		// Diff cell fill; the text goes on after the loop, all rows at
		// once, through the shared painter.
		for cx := px + listW + 1; cx < px+pw; cx++ {
			a.screen.SetContent(cx, ry, ' ', nil, diffBG)
		}
	}
	a.drawGitPanelDiff()
}

// gitPanelHeaderLabels decides which of the header's two labels are drawn
// in the room cells between its left-hand buttons and its right-hand
// ones: the title, and the first spelling of notes that fits (none when
// notes is empty). Both side by side when they fit; otherwise the NOTICE
// wins over the title — it says the diff below is incomplete, which a
// file count does not — and only then does the notice shorten. Nothing
// is ever drawn over a control: a label that doesn't fit drops out.
func gitPanelHeaderLabels(title string, notes []string, room int) (showTitle bool, note string) {
	tw := runeLen(title)
	for _, n := range notes {
		nw := runeLen(n)
		if tw+nw <= room {
			return true, n
		}
		if nw <= room {
			return false, n
		}
	}
	return tw <= room, ""
}

// drawGitPanelDiff paints the diff pane's visible rows — unified or side
// by side (diffview.go) — then the hunk chips over the right end of
// each visible hunk header.
func (a *App) drawGitPanelDiff() {
	d := a.gitPanelDiffPaint()
	if d.w <= 0 {
		return
	}
	a.drawDiffRows(a.gitPanel.diffLines, &a.gitPanel.pane, a.gitPanelDiffRows(), d)
	for row := 0; row < d.n; row++ {
		a.drawGitPanelHunkChips(a.gitPanel.diffScroll + row)
	}
	// Editing adds the tab's selection and the per-change chips.
	a.drawDiffEditOverlay(diffSurfGit)
}

// gitPanelDiffPaint is the diff pane's paint geometry — the ONE source
// for the painter and the drag-select hit-test (diffSelSurfaces): right
// of the list and its divider, two columns in (the ▸ change marker's
// gap), one short of the panel's edge, every body row.
func (a *App) gitPanelDiffPaint() diffPaint {
	px, py, pw, ph := a.gitPanelRect()
	listW := a.gitPanelListW(pw)
	th := a.theme
	return a.diffEditNarrow(diffSurfGit, diffPaint{
		x: px + listW + 2, y: py + 1, w: pw - listW - 3, n: ph - 1, scroll: a.gitPanel.diffScroll,
		style: func(line string) tcell.Style { return gitPanelDiffStyle(line, th) },
		bg:    th.BG,
	})
}

// drawGitPanelListRow paints one file-list row: status code + relative
// path in the status color, with the selected row on the selection
// background. An empty list shows a single muted "(clean)" row.
func (a *App) drawGitPanelListRow(row, px, ry, listW int) {
	th := a.theme
	idx := a.gitPanel.listScroll + row
	if len(a.gitPanel.files) == 0 {
		if row == 0 {
			drawAt(a.screen, px+1, ry, "(clean)",
				tcell.StyleDefault.Background(th.SidebarBG).Foreground(th.Muted))
		}
		return
	}
	if idx < 0 || idx >= len(a.gitPanel.files) {
		return
	}
	f := a.gitPanel.files[idx]
	bg := th.SidebarBG
	if idx == a.gitPanel.selected {
		bg = th.Selection
	}
	st := tcell.StyleDefault.Background(bg).Foreground(gitPanelStatusColor(f.Code, th))
	if idx == a.gitPanel.selected {
		// Repaint the row fill so the selection reads as a block.
		for cx := px; cx < px+listW; cx++ {
			a.screen.SetContent(cx, ry, ' ', nil, st)
		}
	}
	// The porcelain XY code is drawn VERBATIM — spaces and all, exactly
	// as `git status -s` prints it ("M " staged, " M" unstaged, "MM"
	// both). Trimming it would collapse the staged and unstaged cases
	// into the same glyph, and since the tick now means selection this
	// column is the only place stage state is legible.
	code := f.Code
	if len(code) > 2 {
		code = code[:2]
	}
	for len(code) < 2 {
		code += " "
	}
	// Row shape: "✓[x] M  path" — the review mark in the leftmost cell,
	// then the checkbox gutter (gitPanelCheckboxW cells in total, so
	// every box lines up in a tickable column), then the code, then the
	// path. The two marks sit side by side because they answer
	// different questions: ✓ is "I have read this", [x] is "act on
	// this". The cell was blank padding before, so the review column
	// costs the path nothing.
	text := " " + gitPanelCheckbox(a.gitPanelIsChecked(f.Path)) + " " + code
	for len(text) < gitPanelCheckboxW+3 {
		text += " "
	}
	text += f.Rel
	drawAt(a.screen, px, ry, cells.Clip(text, listW-1), st)
	// Give the index (X) column weight when it carries a staged change —
	// " M" vs "M " is a one-column difference that's easy to miss, and
	// it's now the panel's whole staged indicator. The code always
	// starts at exactly gitPanelCheckboxW, right after the gutter.
	if gitPanelStageState(f.Code) != stageNone && gitPanelCheckboxW < listW {
		drawAt(a.screen, px+gitPanelCheckboxW, ry, code[:1], st.Bold(true))
	}
	// The review column, drawn last so it wins the cell: a caret for
	// the file the survey is on, a check for one already read. Both
	// keep the row's own background, so the selection block stays whole.
	if glyph, fg := a.gitPanelReviewMark(idx, f); glyph != gitPanelReviewBlank {
		a.screen.SetContent(px+gitPanelReviewColumn, ry, glyph, nil,
			st.Foreground(fg).Bold(true))
	}
}

// gitPanelReviewMark is the glyph and color for one row's review
// column. Current-file wins over reviewed: while the survey is standing
// on a file, where you ARE is the more urgent fact, and the check
// returns the moment the walk steps off it.
//
// The caret also marks the highlighted row while the list has the keyboard;
// the highlight alone is there without it too, saying whose diff is shown. A
// check wins over it there, or clicking the column on that row would show
// nothing, and takes the caret's color instead.
func (a *App) gitPanelReviewMark(idx int, f gitPanelFile) (rune, tcell.Color) {
	switch {
	case a.gitPanel.walk && idx == a.gitPanel.selected:
		return gitPanelWalkAtGlyph, a.theme.Accent
	case idx == a.gitPanel.selected && a.gitPanelHasKeys():
		if a.gitPanelIsReviewed(f.Path) {
			return gitPanelReviewGlyph, a.theme.Accent
		}
		return gitPanelWalkAtGlyph, a.theme.Accent
	case a.gitPanelIsReviewed(f.Path):
		return gitPanelReviewGlyph, a.theme.GitAdded
	}
	return gitPanelReviewBlank, a.theme.Muted
}

// drawGitPanelHunkChips paints the hunk verbs riding at the right edge
// of the hunk header on display row row, over whatever the header text
// ran into. gitPanelHunkChipsAt is the same call the click router makes,
// so a chip can never be drawn where it can't be clicked, and it
// withholds the strip entirely on a pane too narrow to carry it.
func (a *App) drawGitPanelHunkChips(row int) {
	for _, chip := range a.gitPanelHunkChipsAt(row) {
		drawAt(a.screen, chip.rect.x, chip.rect.y, gitHunkChipLabel(chip.verb),
			tcell.StyleDefault.Background(a.theme.Selection).
				Foreground(gitHunkChipColor(chip.verb, a.theme)).Bold(true))
	}
}

// gitHunkChipColor colors a verb chip by what it does, borrowing the
// diff's own vocabulary so the strip needs no legend: staging adds to
// the index (green), unstaging takes it back out (blue — a move, not a
// loss), reverting destroys (red).
func gitHunkChipColor(v gitHunkVerb, th theme.Theme) tcell.Color {
	switch v {
	case hunkStage:
		return th.GitAdded
	case hunkUnstage:
		return th.GitModified
	}
	return th.GitDeleted
}

// gitPanelStatusColor maps a porcelain XY code to the row color, using
// the same green/blue/red convention as the diff gutter. Deletions
// win over everything (a deleted file can't be anything else), adds
// and untracked read as green, the rest as modified blue.
func gitPanelStatusColor(code string, th theme.Theme) tcell.Color {
	switch {
	case strings.Contains(code, "D"):
		return th.GitDeleted
	case strings.Contains(code, "A") || strings.HasPrefix(code, "?"):
		return th.GitAdded
	default:
		return th.GitModified
	}
}

// diffDisplayLine readies one unified-diff line for a row painter:
// tabs expanded to stops every hunkTipTabWidth cells (the hunk popup's
// width, so every diff surface indents alike) and stray carriage
// returns dropped. drawAt draws a tab as ONE cell, so without this a
// tab-indented file (every Go file) loses its depth — `\t\treturn nil`
// would read as ` return nil`. Must run BEFORE clipping, since the
// clip counts cells. Wide characters come back padded (cells.Pad): the
// panes' selection, emphasis and horizontal scroll all index by column.
//
// The `+`/`-`/space column is kept verbatim and the stops are counted
// from the cell AFTER it, so code lines up with the source's own tab
// stops (a mid-line tab before a trailing comment lands where it does
// in the editor) and the prefix never eats into the first stop:
//
//	"+\t\tx"  →  "+" + "    " + "    " + "x"
//	"@@ …\t…" →  no prefix column; stops counted from cell 0
func diffDisplayLine(line string) string {
	return diffDisplayLineCols(line, 1)
}

// diffDisplayLineCols is diffDisplayLine for a diff with cols prefix
// columns. A COMBINED diff (`diff --cc` — an unmerged file in the git
// panel, a merge commit in the git log) carries one column per parent,
// so its code starts a cell later than a unified diff's; counting stops
// from after only the first column drew a tab-indented line one cell
// short (N-062). cols comes from diffPrefixColsAt. Each prefix cell must
// be one of `+`, `-`, space — a header line keeps none.
func diffDisplayLineCols(line string, cols int) string {
	line = strings.TrimRight(line, "\r")
	if !strings.ContainsRune(line, '\t') {
		return cells.Pad(line) // the common case: nothing to rewrite, no allocation
	}
	n := 0
	for n < cols && n < len(line) {
		if c := line[n]; c != '+' && c != '-' && c != ' ' {
			break
		}
		n++
	}
	prefix := line[:n]
	line = line[n:]
	var b strings.Builder
	b.Grow(len(prefix) + len(line) + 4*hunkTipTabWidth)
	b.WriteString(prefix)
	col := 0 // cells written since the prefix column
	for _, r := range line {
		if r == '\t' {
			// Pad to the next stop; a tab already at a stop is a full one.
			pad := hunkTipTabWidth - col%hunkTipTabWidth
			b.WriteString(strings.Repeat(" ", pad))
			col += pad
			continue
		}
		b.WriteRune(r)
		col += cells.RuneWidth(r)
	}
	return cells.Pad(b.String())
}

// diffPrefixColsAt is how many prefix columns lines[idx] carries: read
// off the nearest hunk header above it, whose `@` run is one longer than
// the column count (`@@` → 1, a combined diff's `@@@` → 2, an octopus
// merge's more). The walk stops at a `diff ` file header or the top, and
// answers 1 there — the unified case. Callers only ask for rows holding a
// tab, so the scan stays off the common path.
func diffPrefixColsAt(lines []string, idx int) int {
	for i := min(idx, len(lines)-1); i >= 0; i-- {
		l := lines[i]
		if strings.HasPrefix(l, "@@") {
			n := 0
			for n < len(l) && l[n] == '@' {
				n++
			}
			return max(n-1, 1)
		}
		if strings.HasPrefix(l, "diff ") {
			return 1
		}
	}
	return 1
}

// gitPanelDiffStyle colors one unified-diff line: additions green,
// deletions red, hunk headers accented, file headers muted, context
// lines in normal text.
func gitPanelDiffStyle(line string, th theme.Theme) tcell.Style {
	base := tcell.StyleDefault.Background(th.BG)
	switch {
	case isGitPanelMarker(line):
		// The section labels are the panel's own words, not git's, and
		// they're the fact that makes the hunk verbs legible — bold
		// accent so they read as headings rather than as diff text.
		return base.Foreground(th.Accent).Bold(true)
	case strings.HasPrefix(line, "@@"):
		return base.Foreground(th.AccentSoft)
	case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"),
		strings.HasPrefix(line, "diff --git"), strings.HasPrefix(line, "index "),
		strings.HasPrefix(line, "new file"), strings.HasPrefix(line, "deleted file"):
		return base.Foreground(th.Muted)
	case strings.HasPrefix(line, "+"):
		return base.Foreground(th.GitAdded)
	case strings.HasPrefix(line, "-"):
		return base.Foreground(th.GitDeleted)
	default:
		return base.Foreground(th.Text)
	}
}

// -----------------------------------------------------------------------------
// One file's changes — the tab menu's "Show uncommitted changes"
// -----------------------------------------------------------------------------

// gitPanelRevealFile opens the changes panel with path selected, so its
// diff fills the panel's diff pane. The tab menu's row (tabcontext.go)
// and its ≡ Git twin both land here.
//
// The panel is the answer rather than a new diff surface: it already
// splits staged from unstaged, synthesises an untracked file's
// all-added view, and offers the hunk and stage verbs a user looking at
// a file's changes reaches for next.
//
// The list is refreshed SYNCHRONOUSLY before the lookup (opening does it
// anyway), because the 10s status snapshot can lag a save made a moment
// ago. A file with nothing to show says so, and a panel opened only to
// look for it is put away again — the flash is the whole answer, and a
// panel full of OTHER files would read as "here are its changes".
func (a *App) gitPanelRevealFile(path string) {
	if !a.gitIsRepo {
		a.flash("Not a git repository")
		return
	}
	if path == "" {
		a.flash("This buffer has never been saved")
		return
	}
	wasOpen := a.gitPanel.open
	if wasOpen {
		a.refreshGitPanelFiles()
	} else if !a.showTool(toolGit) {
		return
	}
	for i, f := range a.gitPanel.files {
		if samePath(f.Path, path) {
			a.gitPanelSelect(i)
			a.focusGitPanel()
			return
		}
	}
	if !wasOpen {
		a.hideTool(toolGit)
	}
	msg := "No uncommitted changes in " + filepath.Base(path)
	// The one case the answer would otherwise mislead: edits that exist
	// only in the buffer are not on disk, so git cannot see them.
	if t := a.tabForPath(path); t != nil && t.Dirty {
		msg += " — unsaved edits aren't on disk yet"
	}
	a.flash(msg)
}

// menuGitShowFileChanges is the ≡ Git twin of the tab menu's row, for the
// active tab.
func (a *App) menuGitShowFileChanges() {
	a.closeMenu()
	t := a.activeTabPtr()
	if t == nil {
		a.flash("No file open")
		return
	}
	a.gitPanelRevealFile(t.Path)
}

// hasGitFileTab gates the per-file git rows: a repository, and an active
// tab with a file behind it. Deliberately NOT "has changes" — that reads
// the 10s snapshot, and a row dimmed by a stale snapshot just after a
// save is a row that lies; the verb's own flash answers "no changes".
func (a *App) hasGitFileTab() bool {
	return a.gitIsRepo && a.hasFileTab()
}

// samePath reports whether two absolute paths name the same file,
// looking through symlinks when the spellings differ. git reports paths
// under `rev-parse --show-toplevel`, which is symlink-resolved (macOS's
// /var → /private/var), while tab paths keep the spelling they were
// opened with.
func samePath(p, q string) bool {
	if p == q {
		return true
	}
	rp, err1 := filepath.EvalSymlinks(p)
	rq, err2 := filepath.EvalSymlinks(q)
	return err1 == nil && err2 == nil && rp == rq
}
