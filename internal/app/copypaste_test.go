// =============================================================================
// File: internal/app/copypaste_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-11
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"golang.org/x/sys/unix"

	"github.com/rohanthewiz/ced/internal/filetree"
)

// waitForPasteEvent drains the simulation screen's queue until the
// async paste goroutine reports back — same shape as waitForZipEvent.
func waitForPasteEvent(t *testing.T, a *App) *pasteDoneEvent {
	t.Helper()
	deadline := time.Now().Add(testWait)
	for time.Now().Before(deadline) {
		ev := a.screen.PollEvent()
		if ev == nil {
			t.Fatal("screen returned nil event")
		}
		if pe, ok := ev.(*pasteDoneEvent); ok {
			return pe
		}
	}
	t.Fatal("timed out waiting for pasteDoneEvent")
	return nil
}

// TestUniquePastePath_Suffixing pins the collision policy: the bare
// name when free, then Finder-style " copy" / " copy N" inserted
// before the extension so repeated pastes never clobber anything.
func TestUniquePastePath_Suffixing(t *testing.T) {
	dir := t.TempDir()

	if got := uniquePastePath(dir, "main.go", false); got != filepath.Join(dir, "main.go") {
		t.Fatalf("free name should be used as-is, got %q", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if got := uniquePastePath(dir, "main.go", false); got != filepath.Join(dir, "main copy.go") {
		t.Fatalf("first collision = %q, want main copy.go", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "main copy.go"), []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if got := uniquePastePath(dir, "main.go", false); got != filepath.Join(dir, "main copy 2.go") {
		t.Fatalf("second collision = %q, want main copy 2.go", got)
	}
}

// TestUniquePastePath_DotfilesAndDirs pins the two cases where the
// suffix is appended whole instead of spliced before the extension:
// dotfiles (".gitignore" is all extension — splitting would leave an
// empty stem) and directories (whose dots aren't extensions at all).
func TestUniquePastePath_DotfilesAndDirs(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if got := uniquePastePath(dir, ".gitignore", false); got != filepath.Join(dir, ".gitignore copy") {
		t.Fatalf("dotfile collision = %q, want .gitignore copy", got)
	}

	if err := os.Mkdir(filepath.Join(dir, "my.dir"), 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if got := uniquePastePath(dir, "my.dir", true); got != filepath.Join(dir, "my.dir copy") {
		t.Fatalf("dir collision = %q, want my.dir copy", got)
	}
}

// TestCopyFileContents_PermsAndNoClobber verifies the copy preserves
// the source's permission bits and that O_EXCL holds the never-clobber
// contract even when the caller races another writer to the name.
func TestCopyFileContents_PermsAndNoClobber(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(src, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}

	dst := filepath.Join(dir, "run copy.sh")
	if err := copyFileContents(src, dst, 0755); err != nil {
		t.Fatalf("copy: %v", err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0755 {
		t.Fatalf("perm = %v, want 0755", info.Mode().Perm())
	}

	if err := copyFileContents(src, dst, 0755); err == nil {
		t.Fatal("copy onto existing dst should refuse")
	}
}

// TestCopyTree_Directory drives the recursive copy over a nested
// folder including a symlink, and checks the link is recreated as a
// link (not followed) — the same rule the zip walker follows.
func TestCopyTree_Directory(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "sub")
	if err := os.MkdirAll(filepath.Join(src, "inner"), 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "inner", "b.txt"), []byte("b"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := os.Symlink("a.txt", filepath.Join(src, "link")); err != nil {
		t.Fatalf("seed symlink: %v", err)
	}

	dst := filepath.Join(dir, "sub copy")
	if err := copyTree(src, dst); err != nil {
		t.Fatalf("copyTree: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dst, "inner", "b.txt"))
	if err != nil || string(got) != "b" {
		t.Fatalf("nested file: %q, %v", got, err)
	}
	target, err := os.Readlink(filepath.Join(dst, "link"))
	if err != nil || target != "a.txt" {
		t.Fatalf("symlink not preserved: %q, %v", target, err)
	}
}

// TestPasteIntoOwnSubtree pins the recursion guard's boundaries,
// including the /proj/foo vs /proj/foobar near-miss that a plain
// prefix match would get wrong.
func TestPasteIntoOwnSubtree(t *testing.T) {
	cases := []struct {
		src, dest string
		want      bool
	}{
		{"/proj/foo", "/proj/foo", true},
		{"/proj/foo", "/proj/foo/inner", true},
		{"/proj/foo", "/proj/foobar", false},
		{"/proj/foo", "/proj", false},
		{"/proj/foo", "/proj/other", false},
	}
	for _, c := range cases {
		if got := pasteIntoOwnSubtree(c.src, c.dest); got != c.want {
			t.Errorf("pasteIntoOwnSubtree(%q, %q) = %v, want %v", c.src, c.dest, got, c.want)
		}
	}
}

// TestCopyToFileClip_ArmsAndValidates verifies Copy arms the path and
// flips clipKind, and that a vanished source refuses to arm — an armed
// clip pointing at nothing would just defer the error to paste time.
func TestCopyToFileClip_ArmsAndValidates(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	a.copyToFileClip(target)
	if fileClipOne(a) != target || a.clipKind != clipFile {
		t.Fatalf("clip not armed: path=%q kind=%v", fileClipOne(a), a.clipKind)
	}
	if !strings.Contains(a.statusMsg, "Copied f.txt") {
		t.Fatalf("flash = %q, want copied confirmation", a.statusMsg)
	}

	a.fileClipPaths, a.clipKind = nil, clipNone
	a.copyToFileClip(filepath.Join(dir, "gone.txt"))
	if fileClipOne(a) != "" {
		t.Fatal("missing source should not arm the clip")
	}
	if !strings.Contains(a.statusMsg, "Copy failed") {
		t.Fatalf("flash = %q, want failure message", a.statusMsg)
	}
}

// TestStartPaste_FileHappyPath drives the app glue end to end: arm the
// clip, paste into a folder, wait for the done event, and check the
// duplicate exists with the source's content.
func TestStartPaste_FileHappyPath(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(src, []byte("hello"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	a.copyToFileClip(src)
	a.startPaste(sub)
	ev := waitForPasteEvent(t, a)
	if ev.err != nil {
		t.Fatalf("paste err: %v", ev.err)
	}
	a.handlePasteDone(ev)

	got, err := os.ReadFile(filepath.Join(sub, "f.txt"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("pasted file: %q, %v", got, err)
	}
	if !strings.Contains(a.statusMsg, "Pasted f.txt") {
		t.Fatalf("flash = %q, want pasted confirmation", a.statusMsg)
	}
}

// TestStartPaste_CollisionGetsCopySuffix pastes a file into its own
// folder — the everyday "duplicate this" gesture — and expects the
// " copy" name rather than an overwrite refusal or clobber.
func TestStartPaste_CollisionGetsCopySuffix(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(src, []byte("hello"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	a.copyToFileClip(src)
	a.startPaste(dir)
	ev := waitForPasteEvent(t, a)
	if ev.err != nil {
		t.Fatalf("paste err: %v", ev.err)
	}
	if filepath.Base(ev.dest) != "f copy.txt" {
		t.Fatalf("dest = %q, want f copy.txt", ev.dest)
	}
	if got, err := os.ReadFile(ev.dest); err != nil || string(got) != "hello" {
		t.Fatalf("duplicate content: %q, %v", got, err)
	}
}

// TestStartPaste_FolderIntoItselfRefused pins the recursion guard at
// the app layer: pasting a folder into itself (or a descendant) is
// refused synchronously with a flash, and no goroutine is spawned.
func TestStartPaste_FolderIntoItselfRefused(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(filepath.Join(sub, "inner"), 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	a.copyToFileClip(sub)
	a.startPaste(filepath.Join(sub, "inner"))
	if !strings.Contains(a.statusMsg, "into itself") {
		t.Fatalf("flash = %q, want self-paste refusal", a.statusMsg)
	}
	if _, err := os.Lstat(filepath.Join(sub, "inner", "sub")); err == nil {
		t.Fatal("refused paste must not create anything")
	}
}

// TestStartPaste_SourceGoneDisarms verifies that pasting after the
// copied source was deleted flashes a specific error and disarms the
// clip so the Paste row stops offering a paste that can never work.
func TestStartPaste_SourceGoneDisarms(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(src, []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	a.copyToFileClip(src)
	if err := os.Remove(src); err != nil {
		t.Fatalf("remove: %v", err)
	}
	a.startPaste(dir)
	if !strings.Contains(a.statusMsg, "no longer exists") {
		t.Fatalf("flash = %q, want source-gone message", a.statusMsg)
	}
	if fileClipOne(a) != "" || a.clipKind != clipNone {
		t.Fatal("stale clip should be disarmed")
	}
}

// TestCmdCopy_SelectionBeatsFile pins Cmd+C's routing: with a text
// selection it does a text copy (clipKind stays clipText), without one
// it arms the file clipboard with the active tab's file.
func TestCmdCopy_SelectionBeatsFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("hello"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	tab := a.activeTabPtr()
	tab.MoveLineEnd(true) // extend selection from BOL to EOL
	a.cmdCopy()
	if a.clipKind != clipText || a.clipBuf != "hello" {
		t.Fatalf("selection copy: kind=%v buf=%q", a.clipKind, a.clipBuf)
	}
	if fileClipOne(a) != "" {
		t.Fatal("selection copy must not arm the file clip")
	}

	tab.MoveLineHome(false) // collapse the selection
	a.cmdCopy()
	if a.clipKind != clipFile || fileClipOne(a) != target {
		t.Fatalf("file copy: kind=%v path=%q", a.clipKind, fileClipOne(a))
	}
}

// TestCmdPaste_RoutesByClipKind pins Cmd+V's last-write-wins routing:
// clipFile pastes the file into the active folder, clipText inserts
// into the buffer.
func TestCmdPaste_RoutesByClipKind(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(src, []byte("hello"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(src)

	// File route: armed clip + Cmd+V duplicates into the active folder.
	a.copyToFileClip(src)
	a.cmdPaste()
	ev := waitForPasteEvent(t, a)
	if ev.err != nil {
		t.Fatalf("paste err: %v", ev.err)
	}
	if filepath.Base(ev.dest) != "f copy.txt" {
		t.Fatalf("dest = %q, want f copy.txt", ev.dest)
	}

	// Text route: a later text copy retakes the key.
	a.clipBuf, a.clipKind = "XYZ", clipText
	before := a.activeTabPtr().Buffer.Lines[0]
	a.cmdPaste()
	after := a.activeTabPtr().Buffer.Lines[0]
	if !strings.Contains(after, "XYZ") || after == before {
		t.Fatalf("text paste: line %q → %q, want XYZ inserted", before, after)
	}
}

// TestHandleKey_CmdCVDispatch verifies the ModMeta (Cmd/Super) rune
// events land on cmdCopy / cmdPaste — the terminal-side contract for
// kitty-protocol terminals that pass Cmd through.
func TestHandleKey_CmdCVDispatch(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("hello"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModMeta))
	if fileClipOne(a) != target {
		t.Fatalf("Cmd+C should arm the file clip, got %q", fileClipOne(a))
	}

	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'v', tcell.ModMeta))
	ev := waitForPasteEvent(t, a)
	if ev.err != nil {
		t.Fatalf("Cmd+V paste err: %v", ev.err)
	}

	// Without ModMeta the same rune must still type normally.
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModNone))
	if !strings.Contains(a.activeTabPtr().Buffer.Lines[0], "c") {
		t.Fatal("plain 'c' should insert into the buffer")
	}
}

// TestOpenTreeContext_PasteOnlyWhenArmed pins the context-menu rule:
// the Paste row appears (root included) only after something has been
// copied, so the tiny popup never carries a permanently dead row.
func TestOpenTreeContext_PasteOnlyWhenArmed(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(src, []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	hasPaste := func() bool {
		for _, it := range contextOf(a).items {
			if it.label == "Paste" {
				return true
			}
		}
		return false
	}

	a.openTreeContext(a.tree.Root, 5, 5)
	if hasPaste() {
		t.Fatal("Paste row should be absent while nothing is copied")
	}
	a.closeAllModals()

	a.copyToFileClip(src)
	a.openTreeContext(a.tree.Root, 5, 5)
	if !hasPaste() {
		t.Fatal("Paste row should appear on the root once armed")
	}
	a.closeAllModals()
}

// TestCtxPaste_FileNodeTargetsParent verifies right-click-pasting on a
// file node lands the duplicate in the file's folder — a file can't
// contain anything, so its parent is the only sensible destination.
func TestCtxPaste_FileNodeTargetsParent(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	inner := filepath.Join(sub, "b.txt")
	if err := os.WriteFile(inner, []byte("b"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	src := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(src, []byte("a"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	// Find sub's node and expand it so the file node exists in the tree.
	var subNode *filetree.Node
	for _, c := range a.tree.Root.Children {
		if c.Name == "sub" {
			subNode = c
			break
		}
	}
	if subNode == nil {
		t.Fatal("sub node not in tree")
	}
	a.tree.Toggle(subNode)
	var fileNode *filetree.Node
	for _, c := range subNode.Children {
		if c.Name == "b.txt" {
			fileNode = c
			break
		}
	}
	if fileNode == nil {
		t.Fatal("file node not in tree")
	}

	a.copyToFileClip(src)
	ctxPaste(a, fileNode)
	ev := waitForPasteEvent(t, a)
	if ev.err != nil {
		t.Fatalf("paste err: %v", ev.err)
	}
	if got := filepath.Dir(ev.dest); got != sub {
		t.Fatalf("dest dir = %q, want %q", got, sub)
	}
}

// fileClipOne is the tests' single-path view of the file clipboard,
// which is a SET (App.fileClipPaths) since the file tree's
// multi-selection can copy several items at once. Every assertion in
// this file is about the one-item case, so collapsing the set here keeps
// those tests reading as the single-file contract they pin down — and
// makes a set arriving where one path was expected fail loudly rather
// than pass on its first element.
func fileClipOne(a *App) string {
	if len(a.fileClipPaths) != 1 {
		return ""
	}
	return a.fileClipPaths[0]
}

// -----------------------------------------------------------------------------
// Set-shaped clipboard (the file tree's multi-selection)
// -----------------------------------------------------------------------------

// TestCopyPathsToFileClip_ArmsTheSet pins the set case of the one write
// path: several live paths are armed together and the flash counts them
// rather than naming one arbitrarily.
func TestCopyPathsToFileClip_ArmsTheSet(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, n := range []string{"a.txt", "b.txt"} {
		p := filepath.Join(dir, n)
		if err := writeFile(p, "x"); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	a := newTestApp(t, dir)
	a.copyPathsToFileClip(paths)

	if len(a.fileClipPaths) != 2 || a.clipKind != clipFile {
		t.Fatalf("clip = %v kind=%v", a.fileClipPaths, a.clipKind)
	}
	if !strings.Contains(a.statusMsg, "2 items") {
		t.Fatalf("flash = %q, want a count", a.statusMsg)
	}
}

// TestCopyPathsToFileClip_DropsMissingKeepsRest pins the partial rule: a
// set the user ticked minutes ago can legitimately have lost a file to a
// git checkout, and copying the survivors beats copying nothing. A
// refusal is reserved for the case where nothing survived — the only one
// the user has to act on.
func TestCopyPathsToFileClip_DropsMissingKeepsRest(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, "live.txt")
	if err := writeFile(live, "x"); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	a.copyPathsToFileClip([]string{live, filepath.Join(dir, "gone.txt")})
	if len(a.fileClipPaths) != 1 || a.fileClipPaths[0] != live {
		t.Fatalf("clip = %v, want just the live path", a.fileClipPaths)
	}

	a.copyPathsToFileClip([]string{filepath.Join(dir, "gone1"), filepath.Join(dir, "gone2")})
	if !strings.Contains(a.statusMsg, "none of the selected") {
		t.Fatalf("flash = %q, want an all-missing refusal", a.statusMsg)
	}
}

// TestStartPaste_SetPastesEveryItem pins the set paste end to end: every
// source lands in the destination, and the flash reports the count.
func TestStartPaste_SetPastesEveryItem(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, n := range []string{"a.txt", "b.txt"} {
		p := filepath.Join(dir, n)
		if err := writeFile(p, n); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	a := newTestApp(t, dir)
	a.copyPathsToFileClip(paths)
	a.startPaste(dest)

	ev := waitForPasteEvent(t, a)
	if ev.err != nil {
		t.Fatalf("paste err: %v", ev.err)
	}
	if ev.count != 2 {
		t.Fatalf("count = %d, want 2", ev.count)
	}
	a.handlePasteDone(ev)
	for _, n := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(dest, n)); err != nil {
			t.Fatalf("%s missing from the destination: %v", n, err)
		}
	}
	if !strings.Contains(a.statusMsg, "2 items") {
		t.Fatalf("flash = %q, want a count", a.statusMsg)
	}
}

// TestStartPaste_SetReservesNamesInOrder pins that the destinations are
// planned as a batch: two sources with the same basename must not both
// claim the same collision-free name, which is exactly what a
// paste-at-a-time loop would do.
func TestStartPaste_SetReservesNamesInOrder(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	for _, sub := range []string{"one", "two", "dest"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var paths []string
	for _, sub := range []string{"one", "two"} {
		p := filepath.Join(dir, sub, "same.txt")
		if err := writeFile(p, sub); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	a := newTestApp(t, dir)
	a.copyPathsToFileClip(paths)
	a.startPaste(dest)

	ev := waitForPasteEvent(t, a)
	if ev.err != nil {
		t.Fatalf("paste err: %v", ev.err)
	}
	if ev.count != 2 {
		t.Fatalf("count = %d, want 2 — both same-named sources should land", ev.count)
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("destination holds %v, want two distinct names", names)
	}
}

// TestWriteNewFile_NeverClobbers pins the overlay writer to
// copyFileContents' contract: a new file gets the bytes and the mode, an
// existing name is refused rather than overwritten.
func TestWriteNewFile_NeverClobbers(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "run.sh")
	if err := writeNewFile(filepath.Join(dir, "source.sh"), dst, []byte("echo hi\n"), 0o755); err != nil {
		t.Fatalf("writeNewFile: %v", err)
	}
	info, err := os.Stat(dst)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v (err %v), want 0755", info.Mode().Perm(), err)
	}
	if err := writeNewFile(filepath.Join(dir, "source.sh"), dst, []byte("clobbered"), 0o644); err == nil {
		t.Fatal("writing over an existing file should fail")
	}
	if got, _ := os.ReadFile(dst); string(got) != "echo hi\n" {
		t.Fatalf("existing file changed: %q", got)
	}
}

// TestCopyTreeWith_OverlayReplacesDiskBytes pins the unsaved-buffer
// overlay: an overlaid file is written from the overlay (and counted),
// the others from disk, and the disk mode survives either way.
func TestCopyTreeWith_OverlayReplacesDiskBytes(t *testing.T) {
	src := filepath.Join(t.TempDir(), "pkg")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(src, "edited.sh")
	plain := filepath.Join(src, "plain.txt")
	if err := os.WriteFile(edited, []byte("on disk\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plain, []byte("plain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "pkg")
	n, err := copyTreeWith(src, dst, map[string][]byte{edited: []byte("in the buffer\n")})
	if err != nil {
		t.Fatalf("copyTreeWith: %v", err)
	}
	if n != 1 {
		t.Fatalf("buffered = %d, want 1", n)
	}
	if got, _ := os.ReadFile(filepath.Join(dst, "edited.sh")); string(got) != "in the buffer\n" {
		t.Fatalf("overlaid file = %q, want the buffer", got)
	}
	if info, _ := os.Stat(filepath.Join(dst, "edited.sh")); info.Mode().Perm() != 0o755 {
		t.Fatalf("overlaid file lost its mode: %v", info.Mode().Perm())
	}
	if got, _ := os.ReadFile(filepath.Join(dst, "plain.txt")); string(got) != "plain\n" {
		t.Fatalf("plain file = %q, want the disk bytes", got)
	}
}

// TestCopyTreeWith_KeepsDatesAndTags is N-169: a copy looks like its source
// to anything that sorts by date or reads Finder tags, folders and read-only
// entries included. The one file written from a buffer is today's.
func TestCopyTreeWith_KeepsDatesAndTags(t *testing.T) {
	src := filepath.Join(t.TempDir(), "pkg")
	paths := []string{".", "sub", "sub/plain.txt", "sub/edited.txt", "locked", "locked/ro.txt"}
	for _, d := range []string{"sub", "locked"} {
		if err := os.MkdirAll(filepath.Join(src, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"sub/plain.txt", "sub/edited.txt", "locked/ro.txt"} {
		if err := os.WriteFile(filepath.Join(src, f), []byte("on disk\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const attr = "user.ced.test"
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, p := range paths {
		if err := unix.Setxattr(filepath.Join(src, p), attr, []byte(p), 0); err != nil {
			t.Skipf("no user xattrs on this filesystem: %v", err)
		}
		if err := os.Chtimes(filepath.Join(src, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	dst := filepath.Join(t.TempDir(), "pkg")
	for p, mode := range map[string]os.FileMode{"locked/ro.txt": 0o444, "locked": 0o555} {
		if err := os.Chmod(filepath.Join(src, p), mode); err != nil {
			t.Fatal(err)
		}
		for _, root := range []string{src, dst} { // or TempDir can't be removed
			t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, p), 0o755) })
		}
	}

	edited := filepath.Join(src, "sub", "edited.txt")
	if _, err := copyTreeWith(src, dst, map[string][]byte{edited: []byte("typed\n")}); err != nil {
		t.Fatalf("copyTreeWith: %v", err)
	}
	for _, p := range paths {
		was, _ := os.Stat(filepath.Join(src, p))
		now, err := os.Stat(filepath.Join(dst, p))
		if err != nil {
			t.Fatal(err)
		}
		if now.Mode() != was.Mode() {
			t.Errorf("%s: mode %v, want %v", p, now.Mode(), was.Mode())
		}
		if p == "sub/edited.txt" {
			if time.Since(now.ModTime()) > time.Hour {
				t.Errorf("%s holds text typed just now but is dated %v", p, now.ModTime())
			}
		} else if !now.ModTime().Equal(old) {
			t.Errorf("%s: dated %v, want %v", p, now.ModTime(), old)
		}
		buf := make([]byte, 32)
		if n, err := unix.Getxattr(filepath.Join(dst, p), attr, buf); err != nil || string(buf[:n]) != p {
			t.Errorf("%s: attribute = %q, %v", p, buf[:max(n, 0)], err)
		}
	}
}

// TestResolveExisting_ResolvesTheExistingPrefix pins the guard's helper
// on a path whose tail does not exist yet: the existing prefix is
// symlink-resolved (t.TempDir lives under a symlink on macOS) and the
// missing remainder kept as typed.
func TestResolveExisting_ResolvesTheExistingPrefix(t *testing.T) {
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := resolveExisting(filepath.Join(dir, "not", "yet")), filepath.Join(real, "not", "yet"); got != want {
		t.Fatalf("resolveExisting = %q, want %q", got, want)
	}
	if got := resolveExisting(dir); got != real {
		t.Fatalf("resolveExisting(existing) = %q, want %q", got, real)
	}
}

// TestCopyIntoOwnSubtree_SeesThroughSymlinks is the reason the guard
// resolves: a destination spelled through a link into the source is
// still the source's own subtree, and copying there would walk forever.
func TestCopyIntoOwnSubtree_SeesThroughSymlinks(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(filepath.Join(src, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(src, "inner"), link); err != nil {
		t.Fatal(err)
	}
	if pasteIntoOwnSubtree(src, link) {
		t.Fatal("precondition: the spelled paths should not look nested")
	}
	if !copyIntoOwnSubtree(src, link) {
		t.Fatal("a link into the source must count as its subtree")
	}
	if !copyIntoOwnSubtree(src, filepath.Join(link, "new")) {
		t.Fatal("a not-yet-created folder under that link must count too")
	}
	if copyIntoOwnSubtree(src, root) {
		t.Fatal("the source's parent is not its subtree")
	}
}

// TestPlanCopyInto_ReservesNamesAndReportsMissing pins the shared
// planner: same-named sources get distinct names, a vanished source is
// reported rather than refusing the set, and a folder into itself
// refuses the whole plan.
func TestPlanCopyInto_ReservesNamesAndReportsMissing(t *testing.T) {
	root := t.TempDir()
	one := filepath.Join(root, "one", "same.txt")
	two := filepath.Join(root, "two", "same.txt")
	for _, p := range []string{one, two} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dest := t.TempDir()
	plan, missing, err := planCopyInto([]string{one, two, filepath.Join(root, "gone.txt")}, dest)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan) != 2 || plan[0].dest == plan[1].dest {
		t.Fatalf("plan = %+v, want two distinct destinations", plan)
	}
	if len(missing) != 1 || missing[0] != "gone.txt" {
		t.Fatalf("missing = %v, want [gone.txt]", missing)
	}
	if _, _, err := planCopyInto([]string{root}, filepath.Join(root, "one")); err != errCopyIntoSelf {
		t.Fatalf("folder into itself: err = %v, want errCopyIntoSelf", err)
	}
}

// TestDirtyBufferOverlay_OnlyDirtyTabsUnderTheSources pins what the
// overlay snapshots: a dirty tab at or under a source, never a clean tab
// and never a dirty one elsewhere.
func TestDirtyBufferOverlay_OnlyDirtyTabsUnderTheSources(t *testing.T) {
	root := t.TempDir()
	in := filepath.Join(root, "pkg", "in.txt")
	clean := filepath.Join(root, "pkg", "clean.txt")
	out := filepath.Join(root, "out.txt")
	for _, p := range []string{in, clean, out} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("disk\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := newTestApp(t, root)
	for _, p := range []string{in, clean, out} {
		a.openFile(p)
	}
	for _, tab := range a.tabs {
		if tab.Path == in || tab.Path == out {
			tab.InsertString("edit ")
		}
	}
	got, err := a.dirtyBufferOverlay([]string{filepath.Join(root, "pkg")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("overlay = %v, want only in.txt", got)
	}
	if string(got[in]) != "edit disk\n" {
		t.Fatalf("overlay[in] = %q, want the buffer", got[in])
	}
	if none, _ := a.dirtyBufferOverlay([]string{filepath.Join(root, "nowhere")}); none != nil {
		t.Fatal("no dirty tab under the sources should give a nil overlay")
	}
}

// TestStartPaste_CopiesTheUnsavedBuffer is the bug the overlay fixes for
// Paste too: a file with unsaved edits used to paste as its stale disk
// copy. Now the copy holds the buffer, the original stays dirty and
// unsaved, and the flash says the copy carries edits the file does not.
func TestStartPaste_CopiesTheUnsavedBuffer(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(src, []byte("saved\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(root, "dest")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	a.openFile(src)
	tab := a.activeTabPtr()
	tab.InsertString("unsaved ")

	a.copyToFileClip(src)
	a.startPaste(dest)
	a.handlePasteDone(waitForPasteEvent(t, a))

	if got, _ := os.ReadFile(filepath.Join(dest, "notes.txt")); string(got) != "unsaved saved\n" {
		t.Fatalf("pasted copy = %q, want the buffer", got)
	}
	if got, _ := os.ReadFile(src); string(got) != "saved\n" {
		t.Fatalf("original on disk changed: %q", got)
	}
	if !tab.Dirty {
		t.Fatal("the original tab must stay dirty — a copy is not a save")
	}
	if !strings.Contains(a.statusMsg, "with unsaved edits") {
		t.Fatalf("flash = %q, want the unsaved-edits note", a.statusMsg)
	}
}

// TestBufferedNote pins the flash suffix: silent at zero, singular and
// counted forms otherwise.
func TestBufferedNote(t *testing.T) {
	cases := map[int]string{0: "", 1: " (with unsaved edits)", 3: " (3 with unsaved edits)"}
	for n, want := range cases {
		if got := bufferedNote(n); got != want {
			t.Errorf("bufferedNote(%d) = %q, want %q", n, got, want)
		}
	}
}

// TestRunCopyPlan_FailureKeepsADestinationItDidNotCreate is N-121(e):
// the destination name was free when the paste was planned, but
// something took it before the copy ran. The O_EXCL create fails, and the
// cleanup must leave the other writer's file alone — it used to
// RemoveAll the destination whatever the failure.
func TestRunCopyPlan_FailureKeepsADestinationItDidNotCreate(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dest := filepath.Join(dir, "taken.txt")
	if err := os.WriteFile(src, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	a.runCopyPlan([]copyPlanItem{{src: src, dest: dest}}, nil, "")
	if ev := waitForPasteEvent(t, a); ev.err == nil {
		t.Fatal("copying onto a taken name succeeded")
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "theirs" {
		t.Errorf("the other writer's file = %q, %v; want it untouched", got, err)
	}
}

// TestRunCopyPlan_FailureRemovesItsOwnPartialFolder is the other side:
// a folder copy that fails PART WAY (an unreadable file inside) leaves no
// half-populated folder under the destination's name.
func TestRunCopyPlan_FailureRemovesItsOwnPartialFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a 0000 file, so the copy cannot be made to fail this way")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "srcdir")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(src, "z.txt")
	if err := os.WriteFile(locked, []byte("z"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o644) })
	dest := filepath.Join(dir, "copy")
	a := newTestApp(t, dir)
	a.runCopyPlan([]copyPlanItem{{src: src, dest: dest}}, nil, "")
	if ev := waitForPasteEvent(t, a); ev.err == nil {
		t.Fatal("a copy with an unreadable file succeeded")
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Errorf("the partial folder survived (%v)", err)
	}
}
