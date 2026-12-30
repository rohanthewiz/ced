// =============================================================================
// File: internal/app/fileclip.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// fileclip.go joins ced's file clipboard (copypaste.go) to the one outside the
// process (internal/fileclip), so files copied here paste in Finder and in
// another ced, and the other way round.
//
//	Copy ──────▶ fileClipPaths ──▶ shared clipboard     (goroutine)
//	                                     ▲
//	Finder, another ced ─────────────────┘
//	                                     │
//	Paste / Move here ──▶ read it ───────┘  (goroutine)
//	                         └──▶ fileClipReadEvent ──▶ the verb, with what it held
//
// Two rules:
//
//   - **IT IS READ WHEN THE USER PASTES, NEVER BEFORE** (catsclip.go's rule for
//     the text clipboard). So ced doesn't know what a Paste would bring until it
//     is asked for. That is why the Paste and Move here rows are always offered
//     and don't name a file: a name would be a guess, and the wrong one as soon
//     as something is copied in Finder.
//   - **WHAT WAS COPIED LAST WINS.** The shared clipboard is asked first, since
//     it saw every copy. ced's own list answers when that one holds no files
//     (text was copied since), when it can't be read, and when this ced's own
//     copy hasn't reached it.

package app

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/fileclip"
)

// The shared clipboard behind seams: newTestApp pins both, since a test must
// neither read nor replace what the developer has copied.
var (
	fileClipWrite = fileclip.Write
	fileClipRead  = fileclip.Read
)

// sharedClipState is what the main loop knows of its copies on their way out.
type sharedClipState struct {
	// on is set by New. A directly built App keeps to its own list, and its
	// Paste runs inline (gitSnap.async's arrangement).
	on bool
	// writing is true while a copy is being handed over. next is the one made
	// meanwhile: one hand-over at a time, or the older could land last.
	writing bool
	next    []string
	// local says the last copy never got out. The shared clipboard then holds
	// something older, and asking it would paste the wrong files.
	local bool
}

// fileClipWrittenEvent says a copy has reached the shared clipboard, or why not.
type fileClipWrittenEvent struct {
	when time.Time
	err  error
}

// When satisfies the tcell.Event interface.
func (e *fileClipWrittenEvent) When() time.Time { return e.when }

// fileClipReadEvent brings what the shared clipboard held to the verb that asked.
type fileClipReadEvent struct {
	when  time.Time
	paths []string
	err   error
	use   copiedFilesUse
}

// When satisfies the tcell.Event interface.
func (e *fileClipReadEvent) When() time.Time { return e.when }

// copiedFilesUse is a verb waiting for the copied files.
type copiedFilesUse struct {
	run func(a *App, srcs []string)
	// asks marks a verb that may open a question. It must not do so over a
	// dialog opened while the clipboard was being read.
	asks bool
}

// shareFileClip hands a fresh copy to the shared clipboard.
func (a *App) shareFileClip(paths []string) {
	s := &a.sharedClip
	if !s.on {
		return
	}
	if s.writing {
		s.next = paths
		return
	}
	s.writing, s.local = true, false
	scr, write := a.screen, fileClipWrite // the seam is read here for hostRunAsync's reason
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = absolutePathFor(p) // the reader has another working folder
	}
	go func() {
		defer crash.Recover()
		err := write(out)
		postResult(scr, &fileClipWrittenEvent{when: time.Now(), err: err})
	}()
}

// handleFileClipWritten sends the copy made meanwhile, if there is one, and
// otherwise reports a failure: the user was told the files paste elsewhere.
func (a *App) handleFileClipWritten(e *fileClipWrittenEvent) {
	s := &a.sharedClip
	s.writing = false
	if next := s.next; next != nil {
		s.next = nil
		a.shareFileClip(next)
		return
	}
	if e.err != nil {
		s.local = true
		a.flash("Copied for this ced only: " + e.err.Error())
	}
}

// withCopiedFiles gives use the files that were copied last, wherever that was
// done. srcs is empty when there are none.
func (a *App) withCopiedFiles(use copiedFilesUse) {
	s := a.sharedClip
	if !s.on || (a.hasFileClip() && (s.writing || s.local)) {
		use.run(a, slices.Clone(a.fileClipPaths))
		return
	}
	scr, read := a.screen, fileClipRead
	go func() {
		defer crash.Recover()
		paths, err := read()
		postResult(scr, &fileClipReadEvent{when: time.Now(), paths: paths, err: err, use: use})
	}()
}

// handleFileClipRead runs the verb that was waiting. Each click is its own
// request with its own destination, so no answer makes another one stale.
func (a *App) handleFileClipRead(e *fileClipReadEvent) {
	srcs := e.paths
	if len(srcs) == 0 {
		srcs = slices.Clone(a.fileClipPaths)
	}
	switch {
	case len(srcs) == 0 && e.err != nil:
		a.flash("Can't read the clipboard: " + e.err.Error())
	case e.use.asks && (a.modal != nil || a.menuOpen):
		a.flash("Nothing moved: another dialog was opened first")
	default:
		e.use.run(a, srcs)
	}
}

// forgetFileClip empties ced's own list if it is srcs, whose files are gone
// from there. When srcs came from elsewhere, the list is an older copy and
// still good.
func (a *App) forgetFileClip(srcs []string) {
	if slices.Equal(srcs, a.fileClipPaths) {
		a.disarmFileClip()
	}
}

// fileCopiedFlash tells where a copy can go. Unsaved edits get a word, because
// only this ced can paste them: everyone else reads the file on disk.
func (a *App) fileCopiedFlash(paths []string) string {
	msg := "Copied " + fileClipLabel(paths)
	if a.unsavedIn(paths) {
		return msg + " — its unsaved edits paste in this ced only"
	}
	if hostGOOS == "darwin" {
		return msg + " — Paste here, in another ced, or in Finder"
	}
	return msg + " — Paste here or in another ced"
}

// unsavedIn reports whether a tab with unsaved edits is one of paths, or in one.
func (a *App) unsavedIn(paths []string) bool {
	for _, t := range a.tabs {
		if t == nil || !t.Dirty || t.Path == "" {
			continue
		}
		for _, p := range paths {
			if tabPathRemoved(filepath.Clean(t.Path), filepath.Clean(p)) {
				return true
			}
		}
	}
	return false
}

// nothingCopied is the answer to a Paste or Move here with no files to act on.
// verb is "paste" or "move".
func nothingCopied(verb string) string {
	where := "in ced"
	if hostGOOS == "darwin" {
		where = "in ced or Finder"
	}
	return "Nothing to " + verb + " — Copy a file or folder first, " + where
}

// Compile-time checks that the events really are tcell.Events.
var (
	_ tcell.Event = (*fileClipWrittenEvent)(nil)
	_ tcell.Event = (*fileClipReadEvent)(nil)
)
