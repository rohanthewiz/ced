// =============================================================================
// File: internal/app/paneread.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// paneread.go keeps a detail pane to ONE READ AT A TIME. The pane shows what git
// says about the highlighted row: a file's diff in the git panel
// (gitpaneldiff.go), a commit in the git log (gitlog.go), or a commit in the
// cherry-pick dialog's preview (cherrypickdiff.go).
//
// Every move of the highlight wants a read: an arrow, the wheel, a click. Each
// used to start its own, and an answer for a row already left was dropped only
// when it arrived. An arrow held down moves thirty rows a second. Where git
// answers between two key repeats nothing piles up, but with a git taking 150ms a
// command the panel had ten running at once (N-203), and in the log commits of
// 1,500 files were enough for three (N-204).
//
// So what the highlight passes while a read is out is never asked about:
//
//	↓ row 1 ─▶ read 1 ────────✗ cancelled ─▶ lands: dropped, read 4 ─▶ shown
//	↓ row 2 ────────────▶ left row 1: cancel it, ask again when it lands
//	↓ row 3 ────────────▶ (already asked)
//	↓ row 4 ────────────▶ (already asked)
//
// Design choices:
//
//   - A READ THAT WAS LEFT IS CANCELLED, not waited for. Waiting would put a
//     small answer behind the slow one the user just stepped off, which separate
//     reads never did. It is a read, so ending it leaves nothing half done
//     (gitexec.go).
//   - ITS ANSWER IS DROPPED EVEN IF THE HIGHLIGHT IS BACK on the row: a git ended
//     half way reads as "no changes", or as a commit that can't be loaded.
//   - THE NEXT READ WAITS FOR THE CANCELLED ONE TO LAND, a few milliseconds.
//     Starting it at once would be simpler, but then only the kills would bound
//     how many run, and a held key would again start one for every row.
//   - THE SAME ROW ASKED FOR AGAIN CANCELS NOTHING. The tick does that every ten
//     seconds; if it ended the read under way, one slower than the tick would
//     never be shown.
//   - THE NEXT READ IS FOR THE HIGHLIGHT AS IT IS THEN, not for the row that
//     asked. Rows between the two are what this file exists to skip.
//   - A LOST ANSWER can't wedge it: past paneReadStale the read is taken for lost
//     and the next request starts another (gitsnapshot.go's rule).
//
// The two halves of a pane's use of it:
//
//	request:  if slot.busy(key, ws) { return }; r, ctx := slot.begin(key, ws); go …
//	landing:  current := slot.land(r); show unless r.left; read again if owed
//
// The cherry-pick preview differs in the second half: it keeps every whole answer,
// and its draw asks for what is missing, so there is nothing to read again. That is
// also why its reads have a grace.

package app

import (
	"context"
	"time"
)

// paneReadStale is how long a read may be out before a new request stops waiting
// for it. A cancelled read is back at once, so this is for an answer that was
// dropped on the way, or a git no signal can end (a dead network mount). A read
// that is only slow is not harmed: its answer still counts when it comes.
const paneReadStale = 30 * time.Second

// paneRead is one read, from its launch to its answer. The event that answers it
// brings the pointer back, so "is this the read in flight?" is a compare. Main
// loop only; the goroutine is given copies, and calls nothing here but cancel.
type paneRead struct {
	key       string // the row read: a file's path, a commit's hash
	ws        bool   // asked with -w
	startedAt time.Time
	cancel    context.CancelFunc
	// again is set when anything was asked for while this read was out, the same
	// row included.
	again bool
	// left is set when the highlight (or the whitespace switch) moved on and the
	// read was cancelled. It implies again.
	left bool
	// grace is how long a read may run, counted from its start, before leaving it
	// ends it. Zero, at once, is right where the answer would be dropped anyway. A
	// pane that keeps its answers sets it, so that a read nearly done isn't
	// thrown away.
	grace time.Duration
}

// paneReads is a pane's one slot. The zero value is ready.
type paneReads struct {
	cur *paneRead // the read in flight, nil when there is none
}

// busy reports whether a read is in flight, in which case the request for key is
// noted on it and there is nothing more to do now.
func (s *paneReads) busy(key string, ws bool) bool {
	r := s.cur
	if r == nil || time.Since(r.startedAt) >= paneReadStale {
		return false
	}
	r.again = true
	if !r.left && (r.key != key || r.ws != ws) {
		r.left = true
		if rest := r.grace - time.Since(r.startedAt); rest > 0 {
			time.AfterFunc(rest, r.cancel) // a read done by then doesn't mind
		} else {
			r.cancel()
		}
	}
	return true
}

// begin takes the slot for a new read of key. The context descends from the one
// App.Close cancels, so leaving the row and leaving the editor end the read the
// same way. The goroutine calls r.cancel when it is done.
func (s *paneReads) begin(key string, ws bool) (*paneRead, context.Context) {
	ctx, cancel := context.WithCancel(gitReadLife())
	s.cur = &paneRead{key: key, ws: ws, startedAt: time.Now(), cancel: cancel}
	return s.cur, ctx
}

// land frees the slot if r holds it and reports whether it did. A read that was
// taken for lost and comes in after all doesn't: another has its place, and that
// one's landing decides what is read next.
func (s *paneReads) land(r *paneRead) bool {
	if s.cur != r {
		return false
	}
	s.cur = nil
	return true
}
