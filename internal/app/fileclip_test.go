// =============================================================================
// File: internal/app/fileclip_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// clipBoard stands in for the clipboard Finder and every ced share.
type clipBoard struct {
	mu       sync.Mutex
	paths    []string
	writeErr error
	readErr  error
	reads    int
	hold     chan struct{} // when set, a write waits for it to close
}

// put is a copy made by some other program.
func (c *clipBoard) put(paths ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paths = paths
}

// held is what the clipboard has now, and how often it was asked.
func (c *clipBoard) held() ([]string, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paths, c.reads
}

// shareClip gives a a shared clipboard. Several Apps given the same board are
// several ceds on one machine.
func shareClip(t *testing.T, board *clipBoard, apps ...*App) {
	t.Helper()
	prevW, prevR := fileClipWrite, fileClipRead
	fileClipWrite = func(paths []string) error {
		if board.hold != nil {
			<-board.hold
		}
		board.mu.Lock()
		defer board.mu.Unlock()
		if board.writeErr != nil {
			return board.writeErr
		}
		board.paths = slices.Clone(paths)
		return nil
	}
	fileClipRead = func() ([]string, error) {
		board.mu.Lock()
		defer board.mu.Unlock()
		board.reads++
		return slices.Clone(board.paths), board.readErr
	}
	t.Cleanup(func() { fileClipWrite, fileClipRead = prevW, prevR })
	for _, a := range apps {
		a.sharedClip.on = true
	}
}

// pumpClip runs a's events until done says so.
func pumpClip(t *testing.T, a *App, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(testWait)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s (status %q)", what, a.statusMsg)
		}
		if a.screen.HasPendingEvent() {
			a.handleEvent(a.screen.PollEvent())
		} else {
			time.Sleep(time.Millisecond)
		}
	}
}

// waitWritten lets a copy reach the shared clipboard.
func waitWritten(t *testing.T, a *App) {
	t.Helper()
	pumpClip(t, a, "the copy to be shared", func() bool { return !a.sharedClip.writing })
}

// finderFolder is somewhere outside every project, with two folders (one of
// them holding a file) and a file to copy.
func finderFolder(t *testing.T) (dir string, paths []string) {
	t.Helper()
	dir = t.TempDir()
	for _, d := range []string{"photos/may", "drafts"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"photos/may/1.txt", "readme.txt"} {
		if err := writeFile(filepath.Join(dir, f), f); err != nil {
			t.Fatal(err)
		}
	}
	return dir, []string{filepath.Join(dir, "photos"), filepath.Join(dir, "drafts"), filepath.Join(dir, "readme.txt")}
}

// TestFileClip_FromFinder: folders and a file copied elsewhere paste into the
// right-clicked folder, in a ced where nothing was ever copied.
func TestFileClip_FromFinder(t *testing.T) {
	_, paths := finderFolder(t)
	a := newTestApp(t, t.TempDir())
	board := &clipBoard{}
	shareClip(t, board, a)
	board.put(paths...)

	ctxPaste(a, a.tree.Root)
	pumpClip(t, a, "the paste", func() bool { return strings.HasPrefix(a.statusMsg, "Pasted") })
	if a.statusMsg != "Pasted 3 items" {
		t.Errorf("flash = %q", a.statusMsg)
	}
	readString(t, filepath.Join(a.rootDir, "photos/may/1.txt"))
	readString(t, filepath.Join(a.rootDir, "readme.txt"))
	if _, err := os.Stat(filepath.Join(a.rootDir, "drafts")); err != nil {
		t.Error(err)
	}
	readString(t, paths[2]) // the original stays
}

// TestFileClip_BetweenTwoCeds: ticked folders copied in one ced paste in
// another.
func TestFileClip_BetweenTwoCeds(t *testing.T) {
	dir, _ := finderFolder(t)
	a, b := newTestApp(t, dir), newTestApp(t, t.TempDir())
	board := &clipBoard{}
	shareClip(t, board, a, b)

	var clicked = a.tree.Root.Children[0]
	for _, n := range a.tree.Root.Children {
		if n.IsDir {
			a.tree.SetMark(n, true)
			clicked = n
		}
	}
	if got := a.ctxCopyLabel(clicked); got != "Copy 2 items" {
		t.Errorf("label on a ticked row = %q", got)
	}
	ctxCopy(a, clicked)
	waitWritten(t, a)
	ctxPaste(b, b.tree.Root)
	pumpClip(t, b, "the paste", func() bool { return b.statusMsg == "Pasted 2 items" })
	readString(t, filepath.Join(b.rootDir, "photos/may/1.txt"))
}

// TestCtxCopy_UntickedRowIsAlone: a right-click beside the ticked rows means
// the row under the pointer.
func TestCtxCopy_UntickedRowIsAlone(t *testing.T) {
	a, idx := markApp(t)
	a.tree.SetMark(idx["a.txt"], true)
	a.tree.SetMark(idx["b.txt"], true)
	if got := a.ctxCopyLabel(idx["sub"]); got != "Copy" {
		t.Errorf("label = %q", got)
	}
	ctxCopy(a, idx["sub"])
	if fileClipOne(a) != idx["sub"].Path {
		t.Errorf("copied %v, want sub alone", a.fileClipPaths)
	}
}

// TestFileClip_LastCopyWins: what Finder copied after ced did is what Paste
// brings; once something else is on the clipboard, ced's own copy is back.
func TestFileClip_LastCopyWins(t *testing.T) {
	dir, paths := finderFolder(t)
	a := newTestApp(t, t.TempDir())
	own := filepath.Join(a.rootDir, "own.txt")
	if err := writeFile(own, "own"); err != nil {
		t.Fatal(err)
	}
	board := &clipBoard{}
	shareClip(t, board, a)
	a.copyToFileClip(own)
	waitWritten(t, a)
	if got, _ := board.held(); !slices.Equal(got, []string{own}) {
		t.Fatalf("shared = %v", got)
	}

	board.put(paths[2])
	a.startPaste(a.rootDir)
	pumpClip(t, a, "Finder's file", func() bool { return a.statusMsg == "Pasted readme.txt" })

	board.put() // text was copied since
	a.startPaste(dir)
	pumpClip(t, a, "ced's own file", func() bool { return a.statusMsg == "Pasted own.txt" })
}

// TestFileClip_PasteBeforeTheCopyIsOut: until ced's copy has landed, the shared
// clipboard holds an older one and must not be asked.
func TestFileClip_PasteBeforeTheCopyIsOut(t *testing.T) {
	_, paths := finderFolder(t)
	a := newTestApp(t, t.TempDir())
	board := &clipBoard{hold: make(chan struct{})}
	board.put(paths[2])
	shareClip(t, board, a)
	a.copyToFileClip(paths[0])
	a.copyToFileClip(paths[1]) // copied while the first is on its way
	a.startPaste(a.rootDir)
	pumpClip(t, a, "the paste", func() bool { return a.statusMsg == "Pasted drafts" })
	if _, n := board.held(); n != 0 {
		t.Error("the shared clipboard was asked while it was out of date")
	}
	close(board.hold)
	waitWritten(t, a)
	if got, _ := board.held(); !slices.Equal(got, paths[1:2]) {
		t.Errorf("shared = %v, want the last copy", got)
	}
}

// TestFileClip_CannotShare: ced's own copy and paste go on working, and the
// user hears that Finder won't see it.
func TestFileClip_CannotShare(t *testing.T) {
	_, paths := finderFolder(t)
	a := newTestApp(t, t.TempDir())
	board := &clipBoard{writeErr: errors.New("no pasteboard")}
	board.put(paths[2]) // older, and not what was copied last
	shareClip(t, board, a)
	a.copyToFileClip(paths[1])
	waitWritten(t, a)
	if a.statusMsg != "Copied for this ced only: no pasteboard" {
		t.Errorf("flash = %q", a.statusMsg)
	}
	a.startPaste(a.rootDir)
	pumpClip(t, a, "the paste", func() bool { return a.statusMsg == "Pasted drafts" })
}

// TestFileClip_CannotRead: the reason is shown only when there is nothing else
// to paste.
func TestFileClip_CannotRead(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	board := &clipBoard{readErr: errors.New("no pasteboard")}
	shareClip(t, board, a)
	a.startPaste(a.rootDir)
	pumpClip(t, a, "the reason", func() bool { return a.statusMsg == "Can't read the clipboard: no pasteboard" })

	_, paths := finderFolder(t)
	a.copyToFileClip(paths[2])
	waitWritten(t, a)
	a.startPaste(a.rootDir)
	pumpClip(t, a, "the paste", func() bool { return a.statusMsg == "Pasted readme.txt" })
}

// TestFileClip_MoveHereFromFinder: Copy there, Move here. ced's own older copy
// is still good afterwards.
func TestFileClip_MoveHereFromFinder(t *testing.T) {
	_, paths := finderFolder(t)
	a := newTestApp(t, t.TempDir())
	board := &clipBoard{}
	shareClip(t, board, a)
	a.copyToFileClip(paths[2])
	waitWritten(t, a)
	board.put(paths[0], paths[1])
	ctxMoveHere(a, a.tree.Root)
	pumpClip(t, a, "the move", func() bool { return strings.HasPrefix(a.statusMsg, "Moved 2 items") })
	gone(t, paths[0])
	gone(t, paths[1])
	readString(t, filepath.Join(a.rootDir, "photos/may/1.txt"))
	if fileClipOne(a) != paths[2] {
		t.Errorf("own list = %v, want it left alone", a.fileClipPaths)
	}
}

// TestFileClip_MoveDoesNotAskOverADialog: Move here may have to ask about a
// taken name, and the answer comes late enough for a dialog to be open.
func TestFileClip_MoveDoesNotAskOverADialog(t *testing.T) {
	_, paths := finderFolder(t)
	a := newTestApp(t, t.TempDir())
	board := &clipBoard{}
	shareClip(t, board, a)
	board.put(paths[2])
	a.moveClipInto(a.rootDir)
	m := a.openConfirm("Something else", "Really?", nil)
	pumpClip(t, a, "the refusal", func() bool { return strings.HasPrefix(a.statusMsg, "Nothing moved") })
	if a.modal != modal(m) {
		t.Error("the open dialog was replaced")
	}
	readString(t, paths[2])
}

// TestFileClip_UnsavedEditsAreMentioned: only this ced can paste them.
func TestFileClip_UnsavedEditsAreMentioned(t *testing.T) {
	a, root, _ := copyToFixture(t)
	a.openFile(filepath.Join(root, "a.txt"))
	if got := a.fileCopiedFlash([]string{root}); strings.Contains(got, "unsaved") {
		t.Errorf("flash = %q with nothing unsaved", got)
	}
	typeInto(a, "new ")
	if got := a.fileCopiedFlash([]string{root}); !strings.Contains(got, "unsaved edits paste in this ced only") {
		t.Errorf("flash = %q", got)
	}
}
