// =============================================================================
// File: internal/app/copypaste.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-11
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Copy / paste for files and folders. Copy arms a "file clipboard"
// (just the source paths — nothing is read until paste); Paste
// duplicates the sources into a destination folder under collision-free
// names ("name copy.ext", "name copy 2.ext", …), so the operation is
// never destructive. The clipboard is shared with Finder and with other
// ceds (fileclip.go).
//
// Surfaces, per the house rule that every file action must be
// reachable from the ≡ menu first:
//
//   • ≡ → "Copy file" / "Copy folder (sub/)"  — active tab / active folder
//   • ≡ → "Paste file/folder"                 — into the active folder
//   • tree right-click → "Copy" / "Paste"     — redundant shortcut
//   • Cmd+C / Cmd+V                           — where the terminal delivers
//     them (kitty keyboard protocol → tcell ModMeta); terminals that
//     swallow Cmd still have the menu paths above.
//
// Cmd+C/Cmd+V share the key with text copy/paste, so App.clipKind
// tracks which clipboard (text selection vs file) was armed most
// recently and Cmd+V pastes that one — the same last-write-wins
// behavior a system clipboard has.
//
// Big folders can take seconds to copy, so the paste itself runs in a
// goroutine and posts a pasteDoneEvent back to the main loop — the
// same pattern as zips, formatters, and custom actions.
//
// Paste can only land in a folder the tree shows. Copy to… (copyto.go)
// is the door to anywhere else on disk; it skips the clipboard but runs
// the SAME plan and goroutine (planCopyInto → runCopyPlan), so the two
// verbs share their naming, refusals and failure cleanup:
//
//	Copy ─▶ fileClipPaths ─▶ Paste ──┐
//	                                 ├─▶ planCopyInto ─▶ runCopyPlan ─▶ pasteDoneEvent
//	Copy to… ─▶ prompt (folder) ─────┘     (main loop)     (goroutine)    (main loop)
//
// Both read an open tab's unsaved BUFFER rather than its stale file
// (dirtyBufferOverlay), so a copy holds what the user is looking at.
//
// A copy keeps what Finder keeps (N-169): the modification date and the
// extended attributes (Finder tags, Linux ACLs), of files and folders. Only
// a file written from an unsaved buffer gets today's date, since that text
// is from today.

package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/transfer"
)

// clipboardKind identifies which internal clipboard was armed most
// recently, so a Cmd+V can route to the right paste action.
type clipboardKind int

const (
	clipNone clipboardKind = iota
	clipText               // copySelection / cutSelection wrote clipBuf
	clipFile               // copyToFileClip armed fileClipPaths
)

// pasteDoneEvent is posted by the paste goroutine when the copy is
// finished (or failed). Carries the destination so the success flash
// can name the file or folder that appeared, plus how many items the
// paste covered — a set's flash says "Pasted 4 items", and the first
// destination alone would under-report it.
//
// Copy to… (copyto.go) runs through the same goroutine and posts the
// same event; into is what tells the two apart on the main loop.
type pasteDoneEvent struct {
	when  time.Time
	dest  string
	count int
	err   error

	// into is the destination FOLDER when the run came from Copy to…,
	// empty for a paste. A paste lands in a folder the tree is showing,
	// so its flash only has to name the new item; a Copy to… usually
	// lands somewhere off screen, so its flash is the only receipt and
	// has to say where.
	into string
	// src is the source behind dest, so a one-item Copy to… can say when
	// the copy had to take another name ("as main copy.go").
	src string
	// buffered counts files written from an open tab's unsaved buffer
	// rather than from disk (copyTreeWith), so the flash can say so.
	buffered int
	job      *fileJob
}

// When satisfies the tcell.Event interface.
func (e *pasteDoneEvent) When() time.Time { return e.when }

// -----------------------------------------------------------------------------
// Backend: pure functions, no App state.
// -----------------------------------------------------------------------------

// copyFileContents copies the regular file src to a new file dst with
// the given permissions. dst is opened O_EXCL — the caller picks a
// collision-free name via uniquePastePath, and this keeps the same
// never-clobber contract as createEmptyFile / renameFile even if
// something races us to the name. The extended attributes come along;
// the date is copyTreeWith's to set, once the file is closed.
func copyFileContents(src, dst string, perm os.FileMode) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return notCreatedError{err}
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return notCreatedError{err}
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	if _, err = io.Copy(out, in); err == nil {
		transfer.KeepAttrs(src, out)
	}
	return err
}

// writeNewFile writes data to a new file dst with the given
// permissions — copyFileContents for bytes already in hand (an open
// tab's unsaved buffer). Same O_EXCL never-clobber contract. src is the
// file the tab has open, which still has the attributes to copy.
func writeNewFile(src, dst string, data []byte, perm os.FileMode) (err error) {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return notCreatedError{err}
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	if _, err = out.Write(data); err == nil {
		transfer.KeepAttrs(src, out)
	}
	return err
}

// notCreatedError marks a copy that failed BEFORE it created anything at
// its destination — the O_EXCL create found the name taken, or the
// source could not be opened. Nothing at dst is the copy's, so the
// failed-paste cleanup must not remove it (N-121e: it used to RemoveAll
// the destination whatever the failure, which deletes someone else's
// file when the name was taken between planning and copying).
type notCreatedError struct{ error }

// Unwrap exposes the underlying error to errors.Is / errors.As.
func (e notCreatedError) Unwrap() error { return e.error }

// copyCreatedDest reports whether a failed copyTreeWith had created its
// destination (so a partial copy is there to remove).
func copyCreatedDest(err error) bool {
	var nc notCreatedError
	return !errors.As(err, &nc)
}

// ownedErr strips the notCreated mark from a CHILD's error: the child's
// parent directory was created by this copy, so from the parent's caller
// the destination IS ours and the partial tree must go.
func ownedErr(err error) error {
	var nc notCreatedError
	if errors.As(err, &nc) {
		return nc.error
	}
	return err
}

// copyTree recursively copies the file or directory at src to dst,
// which must not exist yet. Symlinks are recreated as links (not
// followed) — following could loop, or silently pull in content from
// outside the tree being copied — and sockets/devices are skipped,
// mirroring writeZipEntry's rules for the same reasons. On failure the
// caller is expected to remove the partial dst (startPaste does).
func copyTree(src, dst string) error {
	_, err := copyTreeWith(src, dst, nil)
	return err
}

// copyTreeWith is copyTree with an OVERLAY: regular files whose clean
// path is a key of overlay are written from those bytes instead of from
// disk. The overlay is the unsaved content of open tabs
// (dirtyBufferOverlay), so a copy holds what the user is looking at —
// the house rule that any text sent somewhere reads the open tab's
// buffer before the disk. Only files the walk FINDS on disk are
// overlaid: a tab whose file was deleted is not resurrected into the
// copy. buffered counts the overlaid files, for the flash.
//
// The file's mode still comes from disk — the buffer has none, and a
// script copied without its +x would be a quiet loss.
func copyTreeWith(src, dst string, overlay map[string][]byte) (buffered int, err error) {
	var dirs []copiedDir
	buffered, err = copyTreeEntries(src, dst, overlay, &dirs)
	if err != nil {
		return buffered, err
	}
	// Folders are finished last, children first: filling one changes its
	// date, a read-only one can't be filled, and the caller could not remove
	// a partial copy with a read-only folder in it.
	for i := len(dirs) - 1; i >= 0; i-- {
		dirs[i].finish()
	}
	return buffered, nil
}

// copiedDir is a folder the copy has made and not yet finished: it is still
// writable and still has today's date.
type copiedDir struct {
	src, dst string
	info     os.FileInfo // the source's
}

// finish gives a filled folder its source's attributes, date and permissions.
// Best-effort, like everything here that isn't content.
func (d copiedDir) finish() {
	f, err := os.Open(d.dst)
	if err != nil {
		return
	}
	defer f.Close()
	transfer.KeepAttrs(d.src, f)
	_ = os.Chtimes(d.dst, d.info.ModTime(), d.info.ModTime())
	// Take back only the owner bits copyTreeEntries added. What the umask
	// left out of the new folder's mode stays out, as it does for files.
	if added := 0o700 &^ d.info.Mode().Perm(); added != 0 {
		if now, err := f.Stat(); err == nil {
			_ = f.Chmod(now.Mode() &^ added)
		}
	}
}

// copyTreeEntries is copyTreeWith's walk. It lists the folders it made in
// dirs, parents before children, for the caller to finish.
func copyTreeEntries(src, dst string, overlay map[string][]byte, dirs *[]copiedDir) (buffered int, err error) {
	info, err := os.Lstat(src)
	if err != nil {
		return 0, notCreatedError{err}
	}
	switch {
	case info.IsDir():
		if err := os.Mkdir(dst, info.Mode().Perm()|0o700); err != nil {
			return 0, notCreatedError{err}
		}
		*dirs = append(*dirs, copiedDir{src: src, dst: dst, info: info})
		entries, err := os.ReadDir(src)
		if err != nil {
			return 0, err
		}
		for _, e := range entries {
			n, err := copyTreeEntries(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), overlay, dirs)
			buffered += n
			if err != nil {
				return buffered, ownedErr(err)
			}
		}
		return buffered, nil
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return 0, notCreatedError{err}
		}
		if err := os.Symlink(target, dst); err != nil {
			return 0, notCreatedError{err}
		}
		return 0, nil
	case info.Mode().IsRegular():
		if data, ok := overlay[filepath.Clean(src)]; ok {
			return 1, writeNewFile(src, dst, data, info.Mode().Perm())
		}
		if err := copyFileContents(src, dst, info.Mode().Perm()); err != nil {
			return 0, err
		}
		_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
		return 0, nil
	default:
		return 0, nil
	}
}

// uniquePastePath picks a collision-free destination for pasting base
// into dir. The base name itself is used when free; otherwise a
// Finder-style " copy" / " copy N" is inserted before the extension
// ("main.go" → "main copy.go"). Directories and dotfiles get the
// suffix appended whole — splitting ".gitignore" on its "extension"
// would leave an empty stem, and "my.dir copy" reads better than
// "my copy.dir" for a folder.
func uniquePastePath(dir, base string, isDir bool) string {
	return uniquePastePathExcept(dir, base, isDir, nil)
}

// uniquePastePathExcept is uniquePastePath with a set of names already
// RESERVED by this same paste — the multi-source case.
//
// It exists because "is this name free?" is answered against the
// filesystem, and a set is planned before any of it is written: two
// selected files both called same.txt would each find dest/same.txt
// unoccupied and both claim it, and the second copy would then fail on
// O_EXCL after the first had already landed. Planning is the only place
// that can see the collision, so the reservation has to live here rather
// than in the copy.
func uniquePastePathExcept(dir, base string, isDir bool, taken map[string]bool) string {
	cand := filepath.Join(dir, base)
	if _, err := os.Lstat(cand); err != nil && !taken[cand] {
		return cand
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if isDir || stem == "" {
		stem, ext = base, ""
	}
	for n := 1; ; n++ {
		name := stem + " copy" + ext
		if n > 1 {
			name = fmt.Sprintf("%s copy %d%s", stem, n, ext)
		}
		cand = filepath.Join(dir, name)
		if _, err := os.Lstat(cand); err != nil && !taken[cand] {
			return cand
		}
	}
}

// pasteIntoOwnSubtree reports whether destDir is src itself or lives
// inside it. Pasting a folder into its own subtree would make the copy
// walk chase the destination it is writing — the classic infinite
// duplication bug — so startPaste refuses it. The trailing separator
// keeps /proj/foo from matching /proj/foobar, same as tabPathRemoved.
func pasteIntoOwnSubtree(src, destDir string) bool {
	src = filepath.Clean(src)
	destDir = filepath.Clean(destDir)
	if destDir == src {
		return true
	}
	return strings.HasPrefix(destDir, src+string(filepath.Separator))
}

// copyIntoOwnSubtree is pasteIntoOwnSubtree asked twice: of the paths as
// spelled, and again after resolving symlinks on BOTH sides (the house
// confinement rule). A paste only ever targets a tree folder, but Copy
// to… takes a typed path, and "~/link" pointing into the folder being
// copied is the same infinite walk wearing a different name — as is
// macOS's /tmp vs /private/tmp. resolveExisting copes with a destination
// that Copy to… has not created yet.
func copyIntoOwnSubtree(src, destDir string) bool {
	if pasteIntoOwnSubtree(src, destDir) {
		return true
	}
	return pasteIntoOwnSubtree(resolveExisting(src), resolveExisting(destDir))
}

// resolveExisting is filepath.EvalSymlinks for a path whose tail may not
// exist yet: the deepest ancestor that DOES exist is resolved and the
// missing remainder appended as typed. EvalSymlinks alone fails on the
// whole path the moment one component is missing, which would let a
// to-be-created destination under a symlink slip past the guard.
func resolveExisting(p string) string {
	p = filepath.Clean(p)
	var rest []string
	for cur := p; ; {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(append([]string{r}, rest...)...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			// Nothing on the way up resolved (a relative path in a
			// vanished cwd): the spelling as given is all there is.
			return p
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
		cur = parent
	}
}

// errCopyIntoSelf is planCopyInto's one refusal: a folder copied into
// its own subtree. The callers word it ("paste" / "copy").
var errCopyIntoSelf = errors.New("a folder can't be copied into itself")

// copyPlanItem is one source and the collision-free path its copy will
// take.
type copyPlanItem struct{ src, dest string }

// planCopyInto plans copying every source in srcs into destDir, BEFORE
// anything is written — the way a workspace edit validates before it
// writes, so every refusal is a main-loop answer the user gets
// immediately, and a set is never half-copied because its third item was
// a folder copied into itself. Names are reserved in order
// (uniquePastePathExcept), so two items with the same basename can't
// both claim "name copy.ext".
//
// Sources that no longer exist are returned in missing (by basename)
// rather than refusing the set; the caller decides how to report them.
// destDir need not exist yet: every name in a missing folder is free.
func planCopyInto(srcs []string, destDir string) (plan []copyPlanItem, missing []string, err error) {
	taken := map[string]bool{}
	for _, src := range srcs {
		info, lerr := os.Lstat(src)
		if lerr != nil {
			missing = append(missing, filepath.Base(src))
			continue
		}
		if info.IsDir() && copyIntoOwnSubtree(src, destDir) {
			return nil, nil, errCopyIntoSelf
		}
		dest := uniquePastePathExcept(destDir, filepath.Base(src), info.IsDir(), taken)
		taken[dest] = true
		plan = append(plan, copyPlanItem{src: src, dest: dest})
	}
	return plan, missing, nil
}

// bufferedNote is the flash suffix that owns up to a copy made from
// unsaved buffers: the copy holds edits the original file on disk does
// not, and a user comparing the two deserves to know why.
func bufferedNote(n int) string {
	switch {
	case n <= 0:
		return ""
	case n == 1:
		return " (with unsaved edits)"
	default:
		return fmt.Sprintf(" (%d with unsaved edits)", n)
	}
}

// -----------------------------------------------------------------------------
// App glue: clipboard state, async paste, main-loop completion.
// -----------------------------------------------------------------------------

// copyToFileClip arms the file clipboard with path. Nothing is copied
// yet — paste reads the source at paste time, so edits made between
// Copy and Paste are included, matching how Finder's Cmd+C behaves.
func (a *App) copyToFileClip(path string) {
	a.copyPathsToFileClip([]string{path})
}

// copyPathsToFileClip is the single write path for the file clipboard,
// arming it with a whole set (the tree's multi-selection) or with one
// path via copyToFileClip above.
//
// Sources that no longer exist are dropped rather than refusing the
// whole gesture: a set the user ticked minutes ago can legitimately have
// lost a file to a git checkout or a shell command, and copying the four
// that are still there beats copying nothing. A refusal is reserved for
// the case where NOTHING survived, which is the only one the user has to
// act on. Existence is re-checked at paste time regardless — this pass
// is about what the flash can honestly claim.
func (a *App) copyPathsToFileClip(paths []string) {
	live := make([]string, 0, len(paths))
	for _, p := range paths {
		if _, err := os.Lstat(p); err == nil {
			live = append(live, p)
		}
	}
	if len(live) == 0 {
		switch len(paths) {
		case 0:
			a.flash("Nothing to copy")
		case 1:
			a.flash(fmt.Sprintf("Copy failed: %s no longer exists", filepath.Base(paths[0])))
		default:
			a.flash("Copy failed: none of the selected items still exist")
		}
		return
	}
	a.fileClipPaths = live
	a.clipKind = clipFile
	a.shareFileClip(live)
	a.flash(a.fileCopiedFlash(live))
}

// fileClipLabel names a clipboard set for a flash or a menu row: the
// basename for one item, a count otherwise. One helper so "Copied
// main.go" and "Copied 4 items" cannot drift into two phrasings (the
// git panel's gitPanelTargetLabel rule).
func fileClipLabel(paths []string) string {
	if len(paths) == 1 {
		return filepath.Base(paths[0])
	}
	return itoa(len(paths)) + " items"
}

// disarmFileClip empties the file clipboard, for when what it names is gone
// from where it was: every source vanished, or a move took them.
func (a *App) disarmFileClip() {
	a.fileClipPaths = nil
	if a.clipKind == clipFile {
		a.clipKind = clipNone
	}
}

// hasFileClip reports whether a file or folder has been copied in THIS
// ced. Not a gate for the Paste rows: what was copied elsewhere is only
// known once a Paste asks (fileclip.go). Staleness (source deleted after
// Copy) is caught at paste time with a specific flash.
func (a *App) hasFileClip() bool { return len(a.fileClipPaths) > 0 }

// pasteTargetDir resolves where a menu / Cmd+V paste should land: the
// active folder when it still exists, else the project root. Resolved
// through the tree root (always absolute) rather than a.rootDir, which
// keeps the user's verbatim argument ("." in the common case) — the
// self-subtree guard compares clean absolute paths.
func (a *App) pasteTargetDir() string {
	root := a.rootDir
	if a.tree != nil && a.tree.Root != nil {
		root = a.tree.Root.Path
	}
	folder := a.activeFolder
	if folder == "" {
		return root
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return root
	}
	return folder
}

// startPaste pastes the files that were copied last, here or elsewhere,
// into destDir.
func (a *App) startPaste(destDir string) {
	a.withCopiedFiles(copiedFilesUse{run: func(app *App, srcs []string) { app.pastePaths(srcs, destDir) }})
}

// pastePaths validates a paste of srcs into destDir and kicks off the
// copy goroutine. All refusals happen here on the main loop so the user
// gets an immediate, specific flash instead of an async failure.
func (a *App) pastePaths(srcs []string, destDir string) {
	if len(srcs) == 0 {
		a.flash(nothingCopied("paste"))
		return
	}
	if dinfo, derr := os.Stat(destDir); derr != nil || !dinfo.IsDir() {
		a.flash("Paste failed: destination folder no longer exists")
		return
	}

	// Plan the whole set BEFORE copying anything, the way a workspace
	// edit validates before it writes: every refusal below is a main-loop
	// answer the user gets immediately, and a set that is half-pasted
	// because the third item was a folder pasted into itself is the
	// failure nobody notices. planCopyInto is shared with Copy to…
	// (copyto.go), so the two verbs can never disagree about names.
	plan, missing, perr := planCopyInto(srcs, destDir)
	if perr != nil {
		a.flash("Can't paste a folder into itself")
		return
	}
	if len(plan) == 0 {
		// Every copied source vanished; disarm so the next Paste doesn't
		// try again what can never succeed.
		a.forgetFileClip(srcs)
		a.flash(fmt.Sprintf("Paste failed: %s no longer exists", strings.Join(missing, ", ")))
		return
	}
	// Snapshotted before the "Pasting…" flash so a refusal is the only
	// thing the user reads, not a start followed by a stop.
	overlay, oerr := a.dirtyBufferOverlay(srcs)
	if oerr != nil {
		a.flash("Paste failed: " + oerr.Error())
		return
	}
	if len(missing) > 0 {
		// Partial sets are reported rather than silently narrowed — the
		// count in the success flash would otherwise be the only clue.
		a.flash(fmt.Sprintf("Pasting %d items (%d no longer exist)…", len(plan), len(missing)))
	} else {
		a.flash("Pasting " + fileClipLabel(srcs) + "…")
	}
	a.runCopyPlan(plan, overlay, "")
}

// dirtyBufferOverlay snapshots, ON THE MAIN LOOP, the unsaved content of
// every open tab whose file is one of srcs or lives under one of them —
// the overlay copyTreeWith writes in place of the disk bytes. Nil when no
// such tab is dirty, which is the common case and costs nothing.
//
// Snapshotted rather than saved: a save would run format-on-save and the
// plugin hooks, and leave the original tab clean — side effects nobody
// asked a copy for. The original stays exactly as dirty as it was.
//
// The error is a buffer its own save would refuse: a Windows-1252 file
// holding a character the code page can't write (editor/encoding.go).
// The copy is refused too, naming the file — writing the disk bytes
// instead would copy something other than what the user is looking at,
// and writing UTF-8 would hand them a file in a different encoding
// without saying so.
func (a *App) dirtyBufferOverlay(srcs []string) (map[string][]byte, error) {
	var out map[string][]byte
	for _, t := range a.tabs {
		if t == nil || !t.Dirty || t.Path == "" {
			continue
		}
		for _, s := range srcs {
			// tabPathRemoved is "is this tab at or under that path" —
			// the delete verbs' question, and exactly this one too.
			if tabPathRemoved(filepath.Clean(t.Path), filepath.Clean(s)) {
				if out == nil {
					out = map[string][]byte{}
				}
				data, err := t.EncodedBytes()
				if err != nil {
					return nil, fmt.Errorf("%s: %w", filepath.Base(t.Path), err)
				}
				out[filepath.Clean(t.Path)] = data
				break
			}
		}
	}
	return out, nil
}

// runCopyPlan copies plan off the main loop and posts ONE pasteDoneEvent
// when it ends — the copy engine shared by Paste and Copy to…. into is
// empty for a paste and the destination folder for Copy to…, carried
// through so handlePasteDone knows which receipt to flash.
//
// overlay is read by the goroutine only; the caller built it on the main
// loop and never touches it again, so no lock is needed.
func (a *App) runCopyPlan(plan []copyPlanItem, overlay map[string][]byte, into string) {
	what := "copying " + copyToWhat(planSources(plan))
	if into != "" {
		what += " to " + displayPath(into)
	}
	scr, job := a.screen, a.fileJobBegin(what)
	go func() {
		defer crash.Recover()
		var err error
		done, buffered := 0, 0
		last, lastSrc := "", ""
		for _, p := range plan {
			n, cerr := copyTreeWith(p.src, p.dest, overlay)
			if cerr != nil {
				// Remove the partial copy so a failed paste can't leave
				// a half-populated folder wearing the destination's
				// name — but ONLY what this copy created: uniquePastePath
				// found the name free at planning time, and something
				// may have taken it since (copyCreatedDest, N-121e).
				// Earlier items STAY — they are complete copies, and
				// unwinding them would destroy files the user can see
				// appearing in the tree.
				if copyCreatedDest(cerr) {
					_ = os.RemoveAll(p.dest)
				}
				err = cerr
				break
			}
			done++
			buffered += n
			last, lastSrc = p.dest, p.src
		}
		postResult(scr, &pasteDoneEvent{
			when: time.Now(), dest: last, count: done, err: err,
			into: into, src: lastSrc, buffered: buffered, job: job,
		})
	}()
}

// handlePasteDone lands the goroutine's result on the main loop: flash
// the outcome and re-sync the workspace so the new file or folder
// appears in the tree and finder without waiting for the 10-second tick.
func (a *App) handlePasteDone(e *pasteDoneEvent) {
	if e == nil {
		return
	}
	a.fileJobEnd(e.job)
	if e.into != "" {
		// A Copy to… run: its receipt names the destination (copyto.go).
		a.handleCopyToDone(e)
		return
	}
	if e.err != nil {
		// A set that failed part-way still put files on disk, so the
		// workspace is re-synced either way — the tree must not show a
		// state the filesystem left behind.
		if e.count > 0 {
			a.workspaceChanged()
		}
		a.flash("Paste failed: " + e.err.Error())
		return
	}
	a.workspaceChanged()
	if e.count > 1 {
		a.flash(fmt.Sprintf("Pasted %d items", e.count) + bufferedNote(e.buffered))
		return
	}
	a.flash("Pasted " + filepath.Base(e.dest) + bufferedNote(e.buffered))
}

// -----------------------------------------------------------------------------
// Main menu actions.
// -----------------------------------------------------------------------------

// menuCopyFile arms the file clipboard with the active tab's file.
func (a *App) menuCopyFile() {
	a.closeMenu()
	tab := a.activeTabPtr()
	if tab == nil || tab.Path == "" {
		return
	}
	a.copyToFileClip(tab.Path)
}

// menuCopyFolder arms the file clipboard with the editor's active
// folder — the same target the Rename / Delete / Zip folder rows act
// on. The project root is gated out by hasActiveSubfolder: a root copy
// could never be pasted anywhere (every destination is inside it).
func (a *App) menuCopyFolder() {
	a.closeMenu()
	if !a.hasActiveSubfolder() {
		return
	}
	a.copyToFileClip(a.activeFolder)
}

// copyFolderLabel is the dynamic label hook for the Copy Folder menu
// row. Same shape as zipFolderLabel: bare label when no subfolder is
// active, "(subdir/)" suffix otherwise so the user sees the target
// before clicking.
func (a *App) copyFolderLabel() string {
	folder := a.activeFolder
	if folder == "" || folder == a.rootDir {
		return "Copy folder"
	}
	rel := a.relativeFolderLabel(folder)
	return "Copy folder" + labelSuffix(" (", rel, ")")
}

// menuPasteItem pastes the file clipboard into the active folder (or
// the project root when none is active). Its row names no file: which
// one it would be isn't known until the paste asks (fileclip.go).
func (a *App) menuPasteItem() {
	a.closeMenu()
	a.startPaste(a.pasteTargetDir())
}

// -----------------------------------------------------------------------------
// Tree context-menu actions.
// -----------------------------------------------------------------------------

// ctxCopy arms the file clipboard with the row the user right-clicked,
// or with every ticked one when it is among them.
func ctxCopy(a *App, n *filetree.Node) {
	a.copyPathsToFileClip(a.ctxCopyPaths(n))
}

// ctxCopyPaths is what Copy on tree row n takes: a ticked row brings the
// other ticked ones along, as when it is dragged (treedrag.go) and as in
// Finder.
func (a *App) ctxCopyPaths(n *filetree.Node) []string {
	if a.tree.IsMarked(n) {
		return treeMarkPaths(a.tree.MarkedNodes())
	}
	return []string{n.Path}
}

// ctxCopyLabel says so on the row when it is more than the one clicked.
func (a *App) ctxCopyLabel(n *filetree.Node) string {
	if paths := a.ctxCopyPaths(n); len(paths) > 1 {
		return "Copy " + fileClipLabel(paths)
	}
	return "Copy"
}

// ctxPaste pastes the file clipboard relative to the node the user
// right-clicked: into the node itself for folders (auto-expanding so
// the result is visible, same as ctxNewFile), or into the parent
// folder for files.
func ctxPaste(a *App, n *filetree.Node) {
	a.startPaste(a.treeDropDir(n))
}

// treeDropDir is the folder a drop on tree row n means: the row itself for a
// folder (expanded, so the result is visible), its parent for a file. Shared
// by Paste and Move here (moveto.go), which must never disagree about where.
func (a *App) treeDropDir(n *filetree.Node) string {
	if !n.IsDir {
		return filepath.Dir(n.Path)
	}
	if !n.Expanded {
		a.tree.Toggle(n)
	}
	return n.Path
}

// -----------------------------------------------------------------------------
// Cmd+C / Cmd+V dispatch.
// -----------------------------------------------------------------------------

// cmdCopy is what Cmd+C means when the terminal delivers it: copy the
// text selection when there is one (the standard reading), otherwise
// arm the file clipboard with the active tab's file, falling back to
// the active folder for tab-less sessions. Copying is harmless either
// way — nothing happens until a paste — so the fallback chain can be
// generous without risking surprise mutations.
func (a *App) cmdCopy() {
	if a.hasSelection() {
		a.copySelection()
		return
	}
	if tab := a.activeTabPtr(); tab != nil && tab.Path != "" {
		a.copyToFileClip(tab.Path)
		return
	}
	if a.hasActiveSubfolder() {
		a.copyToFileClip(a.activeFolder)
		return
	}
	a.flash("Nothing to copy — select text or open a file")
}

// cmdPaste routes Cmd+V by whichever clipboard was armed most
// recently: a copied file/folder pastes into the active folder, text
// pastes at the cursor. pasteClipboard already handles the
// empty-clipboard case with its own hint flash.
func (a *App) cmdPaste() {
	if a.clipKind == clipFile {
		a.startPaste(a.pasteTargetDir())
		return
	}
	a.pasteClipboard()
}

// Compile-time check that pasteDoneEvent really is a tcell.Event.
var _ tcell.Event = (*pasteDoneEvent)(nil)
