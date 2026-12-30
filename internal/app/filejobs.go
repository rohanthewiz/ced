// =============================================================================
// File: internal/app/filejobs.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// filejobs.go keeps the list of file work running in the background: a paste, a
// copy to a folder, a move to another disk, a zip, an extract. It exists for one
// question (N-198). Quitting ends the process and with it the goroutine at work,
// so on a stick or a share there stayed a folder that looked like the whole
// thing and wasn't, and nobody had said a word.
//
//	runCopyPlan, moveItems, …  ─▶ fileJobBegin ──▶ goroutine ──▶ …DoneEvent
//	                                    │                            │
//	                                a.fileJobs ◀──── fileJobEnd ◀────┘
//	                                    │
//	      quit, ✕, open a folder ─▶ afterFileJobs: ask first, or go right on
//
// Asked rather than waited for: the job may take minutes, and the reason to quit
// may be the job. Nothing is cleaned up on Yes either. Deleting a half-copied
// folder over the slow link it was going to takes as long again, and the user has
// just been told that it is there.
//
// Opening another folder ends the workspace the same way (folder.go), and a move
// would never get to its second half, the deleting.
//
// A signal can't ask. It leaves what a killed cp would.

package app

import (
	"fmt"
	"slices"
)

// fileJob is one piece of background file work.
type fileJob struct {
	what string // "copying docs/ to /mnt/stick", to follow "Still …"
}

// fileJobBegin lists a job. The event that ends it carries the job back. Main
// loop only, like all of this.
func (a *App) fileJobBegin(what string) *fileJob {
	j := &fileJob{what: what}
	a.fileJobs = append(a.fileJobs, j)
	return j
}

// fileJobEnd takes a job off the list; nil, or one already gone, is fine.
func (a *App) fileJobEnd(j *fileJob) {
	a.fileJobs = slices.DeleteFunc(a.fileJobs, func(o *fileJob) bool { return o == j })
}

// afterFileJobs runs then, asking first while a job is running.
func (a *App) afterFileJobs(then func(*App)) {
	if len(a.fileJobs) == 0 {
		then(a)
		return
	}
	a.openConfirm("Not finished yet", fileJobsQuestion(a.fileJobs), then)
}

// fileJobsQuestion words the question, naming the job that has run longest.
func fileJobsQuestion(jobs []*fileJob) string {
	q := "Still " + jobs[0].what
	switch more := len(jobs) - 1; more {
	case 0:
		return q + ". Leave it half done?"
	case 1:
		q += ", and one more job is running"
	default:
		q += fmt.Sprintf(", and %d more jobs are running", more)
	}
	return q + ". Leave them half done?"
}
