// =============================================================================
// File: internal/app/lspwatch.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-16
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

// lspwatch.go tells language servers about files that changed ON DISK
// behind their back — workspace/didChangeWatchedFiles.
//
// The bug it fixes: after `git checkout other-branch` in another pane,
// gopls kept calling functions "undefined" that plainly exist in the same
// package. The checkout CREATED the file declaring them, and gopls never
// watches the disk itself: the LSP gives that job to the client, and ced
// never did it. gopls went on type-checking the package with the file
// list it loaded at startup (and the old text of every file the checkout
// rewrote) until it was restarted.
//
// Design:
//
//   - POLLING, not fsnotify. ced already polls: the refresh tick (10s
//     focused / 30s unfocused, tickpace.go), focus-in, and every finished
//     git command / file op re-run the refresh pipeline, and the finder
//     index (the whole project's file list) is rebuilt whenever the file
//     set may have moved. A scan is one stat per watched file — about
//     0.1s for 400 .go files in a 14k-file repo — run OFF the loop. A
//     kernel watcher would mean a new dependency, a watch per directory
//     (macOS's kqueue: a descriptor per FILE) and its own failure modes,
//     for a latency the tick already bounds.
//   - OPT-IN PER SERVER (lspServerDef.watch). Only gopls has a list.
//     pyright, rust-analyzer and tsserver run their own watchers whenever
//     the client doesn't accept dynamic registrations (ced declares
//     didChangeWatchedFiles with dynamicRegistration false), so scanning
//     for them would be duplicate work; clangd only cares about
//     compile_commands.json through registrations ced doesn't honour.
//   - PER-SERVER BASELINE. Each server's slot keeps the stamps of its last
//     scan (lspServer.watch). The first scan after a (re)start only
//     RECORDS: the server has just read the disk, so everything is news
//     to nobody. A restart drops the baseline (lspDropServer).
//   - WHAT IS SCANNED = the finder's file list ∪ the previous baseline,
//     filtered by the server's watch list. The union matters twice: a
//     file deleted by a checkout is still in a stale index (stat says
//     ENOENT → Deleted), and a file that merely dropped out of the index
//     (newly gitignored, past the index cap) but still exists is kept,
//     never reported as deleted. A file CREATED appears once the index is
//     rebuilt — the rebuild's finderRebuiltEvent asks for another scan.
//     No index yet (Paths() nil) → no scan: an empty list would read as
//     "everything was deleted".
//   - OPEN TABS ARE NOT REPORTED. The server already has their text as an
//     overlay through didOpen/didChange, and ced's own saves would
//     otherwise announce every auto-save. Their stamps are still recorded,
//     so closing a tab doesn't report a stale change later.
//   - ONE SCAN IN FLIGHT, coalesced (the git snapshot's shape): a request
//     while one runs sets rerun, and the answer starts the next. A scan
//     whose answer never arrives (postResult gave up) is presumed lost
//     after lspWatchLost and relaunched; seq drops its late answer.
//     Results are applied per server only while the slot still holds the
//     generation the scan was taken under.
//
//	tick / focus-in / git cmd ─┐
//	finderRebuiltEvent ────────┼─► lspWatchScan ──go──► scanWatchedFiles (stat)
//	handleLSPReady (baseline) ─┘        ▲                       │
//	                                    │ rerun                 ▼ postResult
//	                                    └──── handleLSPWatchScanned ──► DidChangeWatchedFiles

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/lsp"
)

// lspWatchLost is how long a scan may stay unanswered before the next
// request presumes it lost and starts another. Far above any real scan
// (a stat per watched file), and the same order as the git snapshot's
// lost-answer relaunch.
const lspWatchLost = 30 * time.Second

// lspWatchState is the scan's coalescing state on lspState.
type lspWatchState struct {
	busy    bool      // a scan goroutine is out
	started time.Time // when it started, for the lost-answer relaunch
	rerun   bool      // a request arrived while busy
	seq     int       // numbers the scans; only the latest's answer applies
}

// lspWatchJob is one server's share of a scan: what it watches and the
// baseline to compare against. old is read by the goroutine and never
// written — the main loop replaces lspServer.watch rather than editing it.
type lspWatchJob struct {
	id    string
	gen   int
	watch []string
	old   map[string]editor.DiskStamp // nil = no baseline: record only
}

// lspWatchResult is one server's scan answer.
type lspWatchResult struct {
	id      string
	gen     int
	stamps  map[string]editor.DiskStamp
	changes []lsp.FileEvent // nil when the job had no baseline
}

// lspWatchScannedEvent carries a finished scan back to the main loop.
type lspWatchScannedEvent struct {
	when    time.Time
	seq     int
	results []lspWatchResult
}

// When satisfies the tcell.Event interface.
func (e *lspWatchScannedEvent) When() time.Time { return e.when }

// lspWatches reports whether rel (a root-relative or absolute path) is
// one of the files a watch list names: ".ext" entries match the
// extension case-insensitively, other entries the exact base name.
func lspWatches(watch []string, rel string) bool {
	base := filepath.Base(rel)
	ext := strings.ToLower(filepath.Ext(base))
	for _, w := range watch {
		if strings.HasPrefix(w, ".") {
			if ext == w {
				return true
			}
		} else if base == w {
			return true
		}
	}
	return false
}

// lspWatchScan starts an on-disk scan for every running server that has
// a watch list, or marks a rerun when one is already out. Cheap to call
// often: with no such server, or no file index yet, it does nothing.
func (a *App) lspWatchScan() {
	if a.lsp.dead || a.finder == nil {
		return
	}
	var jobs []lspWatchJob
	for i := range lspServers {
		def := &lspServers[i]
		if len(def.watch) == 0 {
			continue
		}
		sv := a.lsp.servers[def.id]
		if sv == nil || sv.dead || sv.client == nil {
			continue
		}
		jobs = append(jobs, lspWatchJob{id: def.id, gen: sv.gen, watch: def.watch, old: sv.watch})
	}
	if len(jobs) == 0 {
		return
	}
	// The index's list is shared and replaced wholesale on rebuild, so
	// handing the slice to the goroutine needs no copy (Finder.Paths).
	paths := a.finder.Paths()
	if paths == nil {
		// Still building: its finderRebuiltEvent asks again.
		return
	}
	w := &a.lsp.watch
	if w.busy && time.Since(w.started) < lspWatchLost {
		w.rerun = true
		return
	}
	w.busy, w.rerun = true, false
	w.seq++
	w.started = time.Now()
	seq, root, scr := w.seq, a.rootDir, a.screen
	go func() {
		defer crash.Recover()
		res := scanWatchedFiles(root, paths, jobs, os.Stat)
		postResult(scr, &lspWatchScannedEvent{when: time.Now(), seq: seq, results: res})
	}()
}

// scanWatchedFiles is the scan proper, pure but for stat (a parameter so
// tests can count and fake it). Per job: stat every watched file in the
// index plus every file of the old baseline, build the new stamp map,
// and — when there is a baseline — the change list, sorted by URI so a
// notification is deterministic.
func scanWatchedFiles(root string, paths []string, jobs []lspWatchJob, stat func(string) (fs.FileInfo, error)) []lspWatchResult {
	out := make([]lspWatchResult, 0, len(jobs))
	for _, j := range jobs {
		// Candidates: the index's matching files, then the baseline's
		// (deduplicated) so a deleted or de-indexed file is looked at.
		cand := make(map[string]struct{}, len(j.old))
		for _, rel := range paths {
			if lspWatches(j.watch, rel) {
				cand[filepath.Join(root, filepath.FromSlash(rel))] = struct{}{}
			}
		}
		for abs := range j.old {
			cand[abs] = struct{}{}
		}
		stamps := make(map[string]editor.DiskStamp, len(cand))
		var changes []lsp.FileEvent
		for abs := range cand {
			info, err := stat(abs)
			if err != nil || !info.Mode().IsRegular() {
				// Gone (or no longer a file). Only a NOT-EXIST answer is
				// a deletion; any other error (permissions, a flaky
				// mount) keeps the old stamp so a hiccup is not reported
				// as a delete-then-create.
				if prev, had := j.old[abs]; had {
					if err != nil && !errors.Is(err, fs.ErrNotExist) {
						stamps[abs] = prev
					} else {
						changes = append(changes, lsp.FileEvent{URI: lsp.PathToURI(abs), Type: lsp.FileDeleted})
					}
				}
				continue
			}
			st := editor.StampOf(info)
			stamps[abs] = st
			if j.old == nil {
				continue // baseline scan: record only
			}
			prev, had := j.old[abs]
			switch {
			case !had:
				changes = append(changes, lsp.FileEvent{URI: lsp.PathToURI(abs), Type: lsp.FileCreated})
			case !prev.Same(st):
				// Any stamp difference (mtime either way, size, inode —
				// a checkout replaces the file) is a change. No content
				// check as the tabs do: a touch costs the server one
				// re-read, a missed change costs a wrong diagnostic.
				changes = append(changes, lsp.FileEvent{URI: lsp.PathToURI(abs), Type: lsp.FileChanged})
			}
		}
		sort.Slice(changes, func(a, b int) bool { return changes[a].URI < changes[b].URI })
		out = append(out, lspWatchResult{id: j.id, gen: j.gen, stamps: stamps, changes: changes})
	}
	return out
}

// handleLSPWatchScanned applies a finished scan: each server whose slot
// still holds the scanned generation takes the new baseline and is told
// what changed (open tabs left out — the server has their text already).
// Then a request that arrived meanwhile runs.
func (a *App) handleLSPWatchScanned(e *lspWatchScannedEvent) {
	w := &a.lsp.watch
	if e.seq != w.seq {
		// A scan presumed lost, answering after its replacement started.
		return
	}
	w.busy = false
	if a.lsp.dead {
		return
	}
	open := make(map[string]bool, len(a.tabs))
	for _, t := range a.tabs {
		if t.Path != "" {
			open[lsp.PathToURI(t.Path)] = true
		}
	}
	for _, r := range e.results {
		sv := a.lsp.servers[r.id]
		if sv == nil || sv.dead || sv.client == nil || sv.gen != r.gen {
			// Restarted or gone since the scan began: the new client
			// takes its own baseline.
			continue
		}
		sv.watch = r.stamps
		var send []lsp.FileEvent
		for _, c := range r.changes {
			if !open[c.URI] {
				send = append(send, c)
			}
		}
		if len(send) > 0 {
			// A failed send means the connection is failing; its exit
			// event does the cleanup (lsp/writer.go), nothing to add.
			_ = sv.client.DidChangeWatchedFiles(send)
		}
	}
	if w.rerun {
		a.lspWatchScan()
	}
}
