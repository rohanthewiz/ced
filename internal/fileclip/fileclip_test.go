// =============================================================================
// File: internal/fileclip/fileclip_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package fileclip

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// useClipFile points the package at the shared-file clipboard in a throwaway
// folder, whatever system the test runs on.
func useClipFile(t *testing.T) (dir string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "run", "ced")
	prevOS, prevDir := goos, dirFn
	goos, dirFn = "linux", func() string { return dir }
	t.Cleanup(func() { goos, dirFn = prevOS, prevDir })
	return dir
}

// usePasteboard points it at a private pasteboard of the real macOS service,
// so the scripts are tested without touching what the developer has copied.
func usePasteboard(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("the pasteboard is macOS's")
	}
	prev := pasteboard
	pasteboard = fmt.Sprintf("ced.test.%d.%s", os.Getpid(), t.Name())
	t.Cleanup(func() {
		_, _ = runScript(board+`function run(argv) { board(argv).releaseGlobally; }`, nil, writeTimeout)
		pasteboard = prev
	})
	// A machine with nobody logged in has no pasteboard service to test.
	if _, err := Read(); err != nil {
		t.Skipf("no pasteboard here: %v", err)
	}
}

// makeEntries creates two folders and a file whose names need care: spaces,
// quotes, a line break, letters outside ASCII.
func makeEntries(t *testing.T) []string {
	t.Helper()
	// Resolved, because the pasteboard answers with real paths and macOS's
	// temp folder is behind a link.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{filepath.Join(dir, "a dir"), filepath.Join(dir, `it's "b"`), filepath.Join(dir, "資料\n2.txt")}
	for _, p := range paths[:2] {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(paths[2], []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return paths
}

// checkClip asserts what the clipboard holds.
func checkClip(t *testing.T, want []string) {
	t.Helper()
	got, err := Read()
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
		t.Errorf("clipboard = %q, want %q", got, want)
	}
}

// roundTrip is the contract both clipboards share: empty at first, a set comes
// back whole and in order, and the next copy replaces it.
func roundTrip(t *testing.T) {
	t.Helper()
	paths := makeEntries(t)
	checkClip(t, nil)
	for _, set := range [][]string{paths, paths[1:2]} {
		if err := Write(set); err != nil {
			t.Fatalf("Write: %v", err)
		}
		checkClip(t, set)
	}
	if err := Write(nil); err == nil {
		t.Error("an empty copy should be refused, not empty the clipboard")
	}
	checkClip(t, paths[1:2])
}

// TestPasteboard_RoundTrip runs the real scripts against the real service.
func TestPasteboard_RoundTrip(t *testing.T) {
	usePasteboard(t)
	roundTrip(t)
}

// TestPasteboard_TextIsNoFiles: text copied since, a path or a web address
// among it, is not an offer to paste a file.
func TestPasteboard_TextIsNoFiles(t *testing.T) {
	usePasteboard(t)
	if err := Write(makeEntries(t)); err != nil {
		t.Fatal(err)
	}
	const putText = board + `
function run(argv) {
  const pb = board(argv);
  pb.clearContents;
  pb.writeObjects($([$.NSURL.URLWithString('https://example.com/a'), $('/etc/hosts')]));
}`
	if _, err := runScript(putText, nil, writeTimeout); err != nil {
		t.Fatal(err)
	}
	checkClip(t, nil)
}

// TestClipFile_RoundTrip is the same contract for the shared file.
func TestClipFile_RoundTrip(t *testing.T) {
	useClipFile(t)
	roundTrip(t)
}

// TestClipFile_KeepsAnyName: a Linux name is bytes, not text.
func TestClipFile_KeepsAnyName(t *testing.T) {
	useClipFile(t)
	paths := []string{"/tmp/caf\xe9.txt", "/tmp/b"}
	if err := Write(paths); err != nil {
		t.Fatal(err)
	}
	checkClip(t, paths)
}

// TestClipFile_IsPrivate: the names of someone's files are their own business.
func TestClipFile_IsPrivate(t *testing.T) {
	dir := useClipFile(t)
	if err := Write([]string{"/tmp/a"}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, clipFileName): 0o600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", path, got, want)
		}
	}
}

// TestCheckMine_RefusesAnotherUsers: "/" is root's, on any machine whose tests
// don't run as root.
func TestCheckMine_RefusesAnotherUsers(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root: everything is ours")
	}
	if err := checkMine("/"); err == nil {
		t.Error("a folder of another user was accepted")
	}
	if err := checkMine(t.TempDir()); err != nil {
		t.Errorf("our own folder was refused: %v", err)
	}
}

// TestRunScript_ReportsTheReason: a failure says what osascript said, since
// "exit status 1" tells the user nothing.
func TestRunScript_ReportsTheReason(t *testing.T) {
	prev := osascript
	t.Cleanup(func() { osascript = prev })
	osascript = filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(osascript, []byte("#!/bin/sh\necho no pasteboard >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runScript("", nil, writeTimeout); err == nil || !strings.Contains(err.Error(), "no pasteboard") {
		t.Errorf("err = %v, want the tool's message", err)
	}
}
