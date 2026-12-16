// =============================================================================
// File: internal/app/lspwatch_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-16
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/finder"
	"github.com/rohanthewiz/ced/internal/lsp"
)

// goWatch is gopls' watch list, read from the registry so the tests
// follow it.
func goWatch(t *testing.T) []string {
	t.Helper()
	for _, d := range lspServers {
		if d.id == lspGoServerID {
			return d.watch
		}
	}
	t.Fatal("no gopls definition")
	return nil
}

// writeWatched writes body to root/rel, creating folders.
func writeWatched(t *testing.T, root, rel, body string) string {
	t.Helper()
	abs := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return abs
}

// eventsOf renders a change list as "<kind>:<base>" for comparison.
func eventsOf(changes []lsp.FileEvent) []string {
	var out []string
	for _, c := range changes {
		out = append(out, string(rune('0'+c.Type))+":"+filepath.Base(c.URI))
	}
	return out
}

// TestLSPServers_GoplsWatchesModuleFiles pins gopls' watch list: Go
// sources plus the module files that decide what a package is — the
// server that never watches the disk itself.
func TestLSPServers_GoplsWatchesModuleFiles(t *testing.T) {
	w := goWatch(t)
	for _, want := range []string{".go", "go.mod", "go.sum", "go.work"} {
		if !slices.Contains(w, want) {
			t.Errorf("gopls watch list %v lacks %q", w, want)
		}
	}
}

// TestLSPWatches_ExtensionsAndNames checks the matcher: ".ext" entries
// match the extension (any case), other entries the exact base name only.
func TestLSPWatches_ExtensionsAndNames(t *testing.T) {
	w := []string{".go", "go.mod"}
	for rel, want := range map[string]bool{
		"main.go":         true,
		"pkg/Util.GO":     true,
		"go.mod":          true,
		"sub/go.mod":      true,
		"go.mod.bak":      false,
		"notgo.mod":       false,
		"README.md":       false,
		"pkg/go.sum":      false,
		"pkg/main.go.txt": false,
	} {
		if got := lspWatches(w, rel); got != want {
			t.Errorf("lspWatches(%q) = %v, want %v", rel, got, want)
		}
	}
}

// TestScanWatchedFiles_BaselineRecordsOnly: with no baseline the scan
// stamps every watched file and reports nothing.
func TestScanWatchedFiles_BaselineRecordsOnly(t *testing.T) {
	root := t.TempDir()
	a := writeWatched(t, root, "a.go", "package a\n")
	writeWatched(t, root, "notes.txt", "x")
	res := scanWatchedFiles(root, []string{"a.go", "notes.txt"},
		[]lspWatchJob{{id: "gopls", watch: goWatch(t)}}, os.Stat)
	if len(res) != 1 {
		t.Fatalf("results = %d, want 1", len(res))
	}
	if len(res[0].changes) != 0 {
		t.Errorf("baseline reported %v", eventsOf(res[0].changes))
	}
	if _, ok := res[0].stamps[a]; !ok || len(res[0].stamps) != 1 {
		t.Errorf("stamps = %v, want only %s", res[0].stamps, a)
	}
}

// TestScanWatchedFiles_ReportsCreatedChangedDeleted is the checkout
// case: one file new, one rewritten, one gone — each reported once with
// its kind, sorted by URI; an untouched file is not reported.
func TestScanWatchedFiles_ReportsCreatedChangedDeleted(t *testing.T) {
	root := t.TempDir()
	keep := writeWatched(t, root, "keep.go", "package p\n")
	edit := writeWatched(t, root, "edit.go", "package p\n")
	gone := writeWatched(t, root, "gone.go", "package p\n")
	watch := goWatch(t)
	base := scanWatchedFiles(root, []string{"edit.go", "gone.go", "keep.go"},
		[]lspWatchJob{{id: "gopls", watch: watch}}, os.Stat)[0].stamps

	writeWatched(t, root, "edit.go", "package p\n\nfunc F() {}\n")
	writeWatched(t, root, "made.go", "package p\n")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	// The index is STALE on purpose: it still lists gone.go — the
	// baseline union and stat find the deletion without a rebuild.
	res := scanWatchedFiles(root, []string{"edit.go", "gone.go", "keep.go", "made.go"},
		[]lspWatchJob{{id: "gopls", watch: watch, old: base}}, os.Stat)[0]
	want := []string{"2:edit.go", "3:gone.go", "1:made.go"}
	if got := eventsOf(res.changes); !slices.Equal(got, want) {
		t.Errorf("changes = %v, want %v", got, want)
	}
	if _, ok := res.stamps[gone]; ok {
		t.Error("deleted file kept in the new baseline")
	}
	if !res.stamps[keep].Same(base[keep]) || res.stamps[edit].Same(base[edit]) {
		t.Error("stamps not carried / refreshed as expected")
	}
}

// TestScanWatchedFiles_DeIndexedFileIsNotDeleted: a file that dropped out
// of the index but still exists (newly gitignored, past the cap) stays in
// the baseline and is never reported as deleted.
func TestScanWatchedFiles_DeIndexedFileIsNotDeleted(t *testing.T) {
	root := t.TempDir()
	f := writeWatched(t, root, "gen.go", "package p\n")
	watch := goWatch(t)
	base := scanWatchedFiles(root, []string{"gen.go"},
		[]lspWatchJob{{id: "gopls", watch: watch}}, os.Stat)[0].stamps
	res := scanWatchedFiles(root, []string{},
		[]lspWatchJob{{id: "gopls", watch: watch, old: base}}, os.Stat)[0]
	if len(res.changes) != 0 {
		t.Errorf("changes = %v, want none", eventsOf(res.changes))
	}
	if _, ok := res.stamps[f]; !ok {
		t.Error("de-indexed file dropped from the baseline")
	}
}

// TestScanWatchedFiles_StatErrorKeepsTheOldStamp: an error other than
// not-exist (permissions, a flaky mount) is no deletion — the old stamp
// is kept and nothing is reported.
func TestScanWatchedFiles_StatErrorKeepsTheOldStamp(t *testing.T) {
	root := t.TempDir()
	abs := filepath.Join(root, "a.go")
	old := map[string]editor.DiskStamp{abs: {ModTime: time.Unix(100, 0), Size: 3}}
	denied := func(string) (fs.FileInfo, error) { return nil, fs.ErrPermission }
	res := scanWatchedFiles(root, []string{"a.go"},
		[]lspWatchJob{{id: "gopls", watch: goWatch(t), old: old}}, denied)[0]
	if len(res.changes) != 0 {
		t.Errorf("changes = %v, want none", eventsOf(res.changes))
	}
	if !res.stamps[abs].Same(old[abs]) {
		t.Errorf("stamp = %+v, want the old one kept", res.stamps[abs])
	}
}

// withWatchFinder gives an LSP test app a ready file index.
func withWatchFinder(t *testing.T, a *App) {
	t.Helper()
	a.finder = finder.New(a.rootDir)
	a.finder.Rebuild(nil)
	waitForFinderReady(t, a)
}

// watchedCalls filters the fake's log down to the watched-files entries.
func watchedCalls(f *fakeLSPConn) []string {
	var out []string
	for _, c := range f.callLog() {
		if len(c) > 8 && c[:8] == "watched:" {
			out = append(out, c[8:])
		}
	}
	return out
}

// TestLSPWatch_CheckoutCreatedFileReachesTheServer is the reported bug
// end to end: gopls is up, then a file declaring a function appears on
// disk (a checkout in another pane) and an existing one is rewritten.
// The rebuilt index makes ced report both, so gopls adds the file to
// its package instead of calling the function "undefined" forever.
func TestLSPWatch_CheckoutCreatedFileReachesTheServer(t *testing.T) {
	a, fake, _ := newLSPTestApp(t)
	withWatchFinder(t, a)

	a.lspWatchScan() // what handleLSPReady does: the baseline
	sv := a.lsp.servers[lspGoServerID]
	pumpAppEvents(t, a, func() bool { return sv.watch != nil })
	if got := watchedCalls(fake); len(got) != 0 {
		t.Fatalf("baseline sent %v", got)
	}

	writeWatched(t, a.rootDir, "url.go", "package main\n\nfunc buildURL() string { return \"\" }\n")
	writeWatched(t, a.rootDir, "main.go", "package main\n\nfunc main() { _ = buildURL() }\n")
	a.invalidateFinder() // the git snapshot's FilesSig moved
	pumpAppEvents(t, a, func() bool { return len(watchedCalls(fake)) >= 2 })
	want := []string{"2:main.go", "1:url.go"}
	if got := watchedCalls(fake); !slices.Equal(got, want) {
		t.Errorf("watched = %v, want %v", got, want)
	}
}

// TestLSPWatch_OpenTabsAreNotReported: the server already has an open
// file's text, so ced's own saves (and any disk change under the tab)
// are not announced — but the stamp is recorded.
func TestLSPWatch_OpenTabsAreNotReported(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	withWatchFinder(t, a)
	a.openFile(goPath)
	a.lspWatchScan()
	sv := a.lsp.servers[lspGoServerID]
	pumpAppEvents(t, a, func() bool { return sv.watch != nil })

	writeWatched(t, a.rootDir, "main.go", "package main\n\nfunc main() { println() }\n")
	writeWatched(t, a.rootDir, "other.go", "package main\n")
	a.invalidateFinder()
	pumpAppEvents(t, a, func() bool { return len(watchedCalls(fake)) >= 1 })
	if got := watchedCalls(fake); !slices.Equal(got, []string{"1:other.go"}) {
		t.Errorf("watched = %v, want only other.go", got)
	}
	st, _ := os.Stat(goPath)
	if !sv.watch[goPath].Same(editor.StampOf(st)) {
		t.Error("open file's new stamp not recorded")
	}
}

// TestLSPWatch_RestartedServerDropsTheAnswer: a scan taken under an older
// slot generation neither installs its baseline nor notifies the new
// client — the restarted server reads the disk afresh.
func TestLSPWatch_RestartedServerDropsTheAnswer(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	sv := a.lsp.servers[lspGoServerID]
	a.lsp.watch = lspWatchState{busy: true, seq: 4}
	sv.gen = 2
	a.handleLSPWatchScanned(&lspWatchScannedEvent{seq: 4, results: []lspWatchResult{{
		id: lspGoServerID, gen: 1,
		stamps:  map[string]editor.DiskStamp{goPath: {Size: 1}},
		changes: []lsp.FileEvent{{URI: lsp.PathToURI(goPath), Type: lsp.FileChanged}},
	}}})
	if sv.watch != nil || len(watchedCalls(fake)) != 0 {
		t.Errorf("stale generation applied: watch=%v calls=%v", sv.watch, watchedCalls(fake))
	}
	if a.lsp.watch.busy {
		t.Error("busy not cleared by the scan's own answer")
	}
}

// TestLSPWatch_BusyCoalescesIntoOneRerun: requests during a scan fold
// into one rerun; a late answer from a superseded scan is ignored.
func TestLSPWatch_BusyCoalescesIntoOneRerun(t *testing.T) {
	a, _, _ := newLSPTestApp(t)
	withWatchFinder(t, a)
	a.lsp.watch = lspWatchState{busy: true, started: time.Now(), seq: 7}
	a.lspWatchScan()
	a.lspWatchScan()
	if !a.lsp.watch.rerun || a.lsp.watch.seq != 7 {
		t.Fatalf("state = %+v, want a rerun and no new scan", a.lsp.watch)
	}
	a.handleLSPWatchScanned(&lspWatchScannedEvent{seq: 6})
	if !a.lsp.watch.busy {
		t.Fatal("a superseded answer cleared busy")
	}
	a.handleLSPWatchScanned(&lspWatchScannedEvent{seq: 7})
	if a.lsp.watch.seq != 8 || !a.lsp.watch.busy || a.lsp.watch.rerun {
		t.Errorf("state = %+v, want the rerun started as seq 8", a.lsp.watch)
	}
	sv := a.lsp.servers[lspGoServerID]
	pumpAppEvents(t, a, func() bool { return sv.watch != nil })
}

// TestLSPWatch_LostScanIsRelaunched: a scan out longer than lspWatchLost
// is presumed lost and the next request starts a fresh one.
func TestLSPWatch_LostScanIsRelaunched(t *testing.T) {
	a, _, _ := newLSPTestApp(t)
	withWatchFinder(t, a)
	a.lsp.watch = lspWatchState{busy: true, started: time.Now().Add(-2 * lspWatchLost), seq: 3}
	a.lspWatchScan()
	if a.lsp.watch.seq != 4 || a.lsp.watch.rerun {
		t.Fatalf("state = %+v, want a fresh scan as seq 4", a.lsp.watch)
	}
	sv := a.lsp.servers[lspGoServerID]
	pumpAppEvents(t, a, func() bool { return sv.watch != nil })
}

// TestLSPWatch_NothingToScan: no scan starts with the integration off,
// with no running watching server, or with no index yet.
func TestLSPWatch_NothingToScan(t *testing.T) {
	a := newTestApp(t, t.TempDir()) // lsp.dead
	withWatchFinder(t, a)
	a.lspWatchScan()
	if a.lsp.watch.seq != 0 {
		t.Error("scanned with the integration off")
	}

	a.lsp.dead = false // no server installed
	a.lspWatchScan()
	if a.lsp.watch.seq != 0 {
		t.Error("scanned with no running server")
	}

	b, _, _ := newLSPTestApp(t) // a server, but no index
	b.lspWatchScan()
	if b.lsp.watch.seq != 0 {
		t.Error("scanned with no file index")
	}
	b.finder = finder.New(b.rootDir) // index exists but has never built
	b.lspWatchScan()
	if b.lsp.watch.seq != 0 {
		t.Error("scanned an index that is still building")
	}
}

// TestLSPDropServer_ForgetsTheBaseline: a dropped slot's next client
// starts from a fresh baseline, never the old process's.
func TestLSPDropServer_ForgetsTheBaseline(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	sv := a.lsp.servers[lspGoServerID]
	sv.watch = map[string]editor.DiskStamp{goPath: {Size: 1}}
	a.lspDropServer(lspGoServerID)
	if sv.watch != nil {
		t.Error("baseline survived the drop")
	}
}

// TestLSPWatch_EndToEndWithRealGopls proves the protocol claim the
// feature rests on: gopls calls a function "undefined" when the file
// declaring it appears after gopls loaded the package, and takes it back
// once ced reports the file. Skipped when gopls isn't installed.
func TestLSPWatch_EndToEndWithRealGopls(t *testing.T) {
	if _, err := exec.LookPath(lspGoServerID); err != nil {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	writeWatched(t, dir, "go.mod", "module e2e\n\ngo 1.21\n")
	src := writeWatched(t, dir, "main.go", "package main\n\nfunc main() { _ = helper() }\n")

	a := newTestApp(t, dir)
	a.lsp.dead = false
	useRealLSPBinaries(t)
	t.Cleanup(a.lspShutdown)
	withWatchFinder(t, a)
	a.openFile(src)

	// pump runs the loop until cond holds, or fails after 60s (a cold
	// gopls loads the standard library first).
	pump := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("%s within 60s; diags = %+v", what, a.lsp.diags[src])
			}
			if !a.screen.HasPendingEvent() {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			a.handleEvent(a.screen.PollEvent())
		}
	}
	undefined := func() bool {
		for _, d := range a.lsp.diags[src] {
			if strings.Contains(d.Message, "undefined: helper") {
				return true
			}
		}
		return false
	}
	sv := a.lsp.server(lspGoServerID)
	pump("no 'undefined: helper' diagnostic", undefined)
	pump("no watch baseline", func() bool { return sv.watch != nil })

	// The "checkout": the declaring file appears on disk.
	writeWatched(t, dir, "helper.go", "package main\n\nfunc helper() int { return 1 }\n")
	a.invalidateFinder()
	pump("diagnostic not retracted after the file was reported", func() bool { return !undefined() })
}
