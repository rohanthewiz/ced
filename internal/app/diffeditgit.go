// =============================================================================
// File: internal/app/diffeditgit.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-07
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// diffeditgit.go is the git panel's door into in-place diff editing
// (diffedit.go): click a line of the selected file's diff — or press the
// header's " edit " — and the pane becomes that file, editable, compared
// against HEAD, live.
//
//	click ──▶ open the file's tab ──▶ read HEAD:./<file> off the loop
//	                                         │ (seq-checked event)
//	                                         ▼
//	                       diffEditBegin(git pane, tab, HEAD lines)
//	                                         │ … typing, live re-diff …
//	                                         ▼
//	leave ──▶ flush the buffer to disk ──▶ ask git for its diff again
//
// Design choices:
//
//   - HEAD, NOT THE INDEX, is the old side. The panel's review listing
//     is "what a commit could include", the sum of the staged and the
//     unstaged halves (loadGitPanelDiff). HEAD against the working copy
//     is that same sum — identical to the review for the common one-
//     sided file, and the union for a half-staged one — and it is what
//     IntelliJ's commit diff compares. The staged/unstaged split does not
//     survive editing; it comes back with git's diff when editing ends.
//   - THE BUFFER, NOT THE DISK, is the new side — what is being typed is
//     what is diffed. git's own diff reads the disk, so while editing the
//     panel shows ced's in-process diff instead and drops git's answers
//     (handleGitPanelDiff), and the per-hunk stage chips stand down: no
//     `git apply` can address hunks of text that was never saved.
//     Leaving FLUSHES the buffer (the departing-tab auto-save rule) and
//     asks git again, so the review that comes back includes the edit.
//   - A FLUSH THAT DOESN'T HAPPEN IS SAID, NOT PAPERED OVER (N-153).
//     The flush is auto-save's, so it is gated on the toggle and skips
//     what auto-save skips (a read-only file, a character the file's
//     code page can't hold, a file deleted or rewritten on disk, a
//     dialog on screen). Then git's review describes the disk WITHOUT
//     the edit just made, while the tab is still dirty. The review stays
//     git's — it is what git and a commit see — but the moment is
//     flashed, and the panel's header carries a notice for as long as
//     the shown file has edits nothing is about to write
//     (gitPanelReviewMissesEdits). Keeping ced's buffer-vs-HEAD listing
//     up instead was the other road: it would make a dirty file read
//     one way after an edit and another when merely selected, need a
//     live re-diff outside any session, and drop the staged / unstaged
//     split exactly when the user went back to review.
//   - THE HEAD READ IS OFF THE LOOP (a git fork; the rule for every git
//     read) and generation-checked: a later start, or a different file
//     selected meanwhile, makes the answer stale. A directly built App
//     (tests) runs it inline, the git snapshot's convention.
//   - A FILE NOT IN HEAD (untracked, newly added, renamed — git's status
//     says which) compares against nothing: every line an addition, the
//     review pane's own synthesis for an untracked file.

package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/diff"
	"github.com/rohanthewiz/ced/internal/editor"
)

// diffEditPending is a git-panel start waiting for its HEAD read: the
// file, where the caret goes, the screen row to keep it on, and the
// file's status code (which says whether HEAD should have it at all).
type diffEditPending struct {
	path string
	at   editor.Position
	row  int
	code string
}

// diffEditHeadEvent carries one HEAD read back to the main loop.
type diffEditHeadEvent struct {
	when time.Time
	seq  int
	path string
	data []byte
	err  error
}

// When satisfies the tcell.Event interface.
func (e *diffEditHeadEvent) When() time.Time { return e.when }

// diffEditReadHead reads a file's committed text: `git show HEAD:./<rel>`,
// rel relative to root (the "./" makes git resolve it from root, wherever
// root sits in the repository). A package var so tests can answer it
// without a repository.
var diffEditReadHead = func(root, rel string) ([]byte, error) {
	return gitReadOutput("-C", root, "show", "HEAD:./"+filepath.ToSlash(rel))
}

// gitEditStart starts editing the git panel's selected file in its diff
// pane: at the clicked place when at is set, else at the tab's own caret.
// The file is opened (or switched to) first, so the caret has a tab to
// live in; the session itself begins when HEAD's copy arrives.
func (a *App) gitEditStart(at diffEditAt, screenRow int) {
	f, ok := a.gitPanelSelectedFile()
	if !ok {
		a.flash("Nothing to edit — the git panel lists no changed files")
		return
	}
	name := a.relativePathFor(f.Path)
	if st, err := os.Stat(f.Path); err != nil || !st.Mode().IsRegular() {
		a.flash(name + " isn't in the working tree — nothing to edit")
		return
	}
	a.openFile(f.Path)
	t := a.activeTabPtr()
	if t == nil || t.Path != f.Path {
		return // openFile flashed why
	}
	switch {
	case t.IsImage():
		a.flash(name + " is an image — nothing to edit as text")
		return
	case t.IsMarkdownView():
		a.flash("Leave the markdown preview first (Esc v) — a preview has no caret")
		return
	}
	a.diffEdit.seq++
	seq := a.diffEdit.seq
	a.diffEdit.pending = &diffEditPending{path: f.Path, at: at.pos(t), row: screenRow, code: f.Code}

	root, path := a.rootDir, f.Path
	rel, err := filepath.Rel(root, path)
	if err != nil {
		rel = path
	}
	read := func() *diffEditHeadEvent {
		data, err := diffEditReadHead(root, rel)
		return &diffEditHeadEvent{when: time.Now(), seq: seq, path: path, data: data, err: err}
	}
	if !a.gitSnap.async || a.screen == nil {
		a.handleDiffEditHead(read())
		return
	}
	scr := a.screen
	go func() {
		defer crash.Recover()
		postResult(scr, read())
	}()
}

// handleDiffEditHead completes a git-panel start with HEAD's copy. Stale
// answers are dropped: a newer start, the panel closed, another file
// selected, or the file's tab no longer the active one — any of which
// means the user has moved on from the click that asked.
func (a *App) handleDiffEditHead(e *diffEditHeadEvent) {
	p := a.diffEdit.pending
	if e.seq != a.diffEdit.seq || p == nil || p.path != e.path {
		return
	}
	a.diffEdit.pending = nil
	if !a.gitPanel.open {
		return
	}
	if f, ok := a.gitPanelSelectedFile(); !ok || f.Path != e.path {
		return
	}
	t := a.activeTabPtr()
	if t == nil || t.Path != e.path {
		return
	}
	name := a.relativePathFor(t.Path)
	old, why := gitEditOldSide(e.data, e.err, p.code, name)
	if why != "" {
		a.flash(why)
		return
	}
	a.diffEditBegin(diffSurfGit, t, old, "HEAD ↔ "+name, p.at, p.row)
}

// gitEditOldSide turns a HEAD read into the old side's lines, or says
// why it can't be one. A failed read of a file git reports as new to the
// index (or untracked, or renamed into this name) is the EXPECTED
// answer — HEAD has no such path — and gives an empty old side; any
// other failure is reported. The read is held to the compare panel's
// guards: the size cap, and the NUL sniff the editor opens files with.
// Bytes are decoded the editor's way (Windows-1252 when not UTF-8), so a
// cp1252 file shows only its real edits.
func gitEditOldSide(data []byte, err error, code, name string) ([]string, string) {
	if err != nil {
		if gitCodeNotInHEAD(code) {
			return nil, ""
		}
		return nil, "Couldn't read HEAD's copy of " + name + " — " + err.Error()
	}
	if len(data) > compareMaxBytes {
		return nil, name + " is too large in HEAD to compare"
	}
	if bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0 {
		return nil, name + " is a binary file in HEAD"
	}
	text, _ := editor.DecodeBytes(data)
	return diff.SplitLines(text), ""
}

// gitCodeNotInHEAD reports whether a porcelain XY code says the path has
// no committed copy under this name: untracked ("??"), added to the index
// ("A"), or the target of a rename / copy ("R" / "C").
func gitCodeNotInHEAD(code string) bool {
	return strings.HasPrefix(code, "?") || strings.HasPrefix(code, "A") ||
		strings.HasPrefix(code, "R") || strings.HasPrefix(code, "C")
}

// gitEditable reports whether the selected file can be edited in the
// pane at all — a regular file in the working tree. A press on the text
// of one that can't (deleted, a directory entry) keeps the review
// gestures instead of starting an edit that would only refuse.
func (a *App) gitEditable() bool {
	f, ok := a.gitPanelSelectedFile()
	if !ok {
		return false
	}
	st, err := os.Stat(f.Path)
	return err == nil && st.Mode().IsRegular()
}

// gitEditTargetAt maps a press at (x, y) on the git panel's REVIEW diff to
// an edit target (diffEditTargetAt), ok=false off the new side's text.
func (a *App) gitEditTargetAt(x, y int) (diffEditAt, bool) {
	d := a.gitPanelDiffPaint()
	if y < d.y || y >= d.y+d.n {
		return diffEditAt{}, false
	}
	rows := a.gitPanelDiffRows()
	return diffEditTargetAt(a.gitPanel.diffLines, &a.gitPanel.pane, rows, d, a.gitPanel.diffScroll+(y-d.y), x)
}

// gitPanelLeaveEdit puts the diff pane back to git's own diff when editing
// ends: the buffer is flushed first (auto-save's departing-tab rule —
// gated on the toggle, as ever), so git reads what was typed, and the
// review that arrives is scrolled to the hunk the caret was in
// (gitPanel.revealLine, consumed by handleGitPanelDiff).
//
// When the flush did not land (auto-save off, or a tab it skips) and the
// review is coming back for this same file, the leave is flashed: git's
// diff is about to show the file WITHOUT the edit that was on screen a
// moment ago, which would otherwise read as the edit being lost. The
// header notice (gitPanelReviewMissesEdits) carries it from there.
func (a *App) gitPanelLeaveEdit(t *editor.Tab) {
	open := false
	if i := a.diffEditTabIndex(t); i >= 0 {
		open = true
		a.autoSaveDepartingTab(i)
	}
	if !a.gitPanel.open {
		// Nothing to show it in; a re-open loads afresh.
		a.gitPanel.diffLines, a.gitPanel.diffPath = nil, ""
		return
	}
	a.gitPanel.diffScroll = 0
	f, ok := a.gitPanelSelectedFile()
	if !ok {
		a.gitPanel.diffLines, a.gitPanel.diffPath = nil, ""
		return
	}
	// The landing line and the flash belong to the EDITED file. Leaving
	// because another file was selected (gitPanelSelect moves the
	// highlight first) shows that file's review from its top: the caret's
	// line number means nothing in it.
	a.gitPanel.revealLine = 0
	if f.Path == t.Path {
		a.gitPanel.revealLine = t.Cursor.Line + 1
		// A tab closed meanwhile was saved or discarded on its way out;
		// either way the disk is the truth and there is nothing to say.
		if open && t.Dirty {
			name := a.relativePathFor(t.Path)
			why := ""
			if !a.autoSaveEnabled {
				why = " (auto-save is off)"
			}
			a.flash(name + " isn't saved" + why + " — the review shows the copy on disk until it is")
		}
	}
	a.requestGitPanelDiff(f)
}

// gitPanelUnsavedNotes are the git panel header's spellings of "the
// review below is missing edits", longest first; the header draws the
// first that fits (gitPanelHeaderLabels).
var gitPanelUnsavedNotes = []string{" ● unsaved edits aren't in this diff ", " ● unsaved "}

// gitPanelReviewMissesEdits reports whether the git panel's review pane
// shows git's diff of a file whose open tab holds edits that nothing is
// about to write — so the hunks on screen are the disk's, not what the
// editor shows (N-153). Not while the pane is being edited: it shows the
// buffer then.
//
// "Nothing is about to write" is auto-save switched off, or a tab it
// skips that can be told without touching the disk (deleted on disk,
// a character the file's code page can't hold — Unencodable is
// memoised, so a per-frame ask is two compares). With auto-save on, a
// dirty tab is only seconds from being saved and the review refreshes
// itself then (the save refreshes git's status, which re-asks the
// selected file's diff); a notice blinking on at every typing pause
// would be noise. A read-only file is the one skip this misses — telling
// needs a stat, which draw never does; the leave flash still says it.
func (a *App) gitPanelReviewMissesEdits() bool {
	if !a.gitPanel.open || a.gitPanel.diffPath == "" || a.diffEditOn(diffSurfGit) {
		return false
	}
	t := a.tabForPath(a.gitPanel.diffPath)
	if t == nil || !t.Dirty {
		return false
	}
	return !a.autoSaveEnabled || !autoSavable(t) || t.Unencodable() != nil
}
