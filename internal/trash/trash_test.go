// =============================================================================
// File: internal/trash/trash_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package trash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// write creates a file with body, failing the test on error.
func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// read returns a file the test expects to exist.
func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestPutFreedesktop_FilesAndInfo pins the layout a Linux desktop restores
// from: the file, and an info file with its escaped old path and the time.
func TestPutFreedesktop_FilesAndInfo(t *testing.T) {
	src, dir := filepath.Join(t.TempDir(), "my notes.txt"), filepath.Join(t.TempDir(), "Trash")
	write(t, src, "one")
	when := time.Date(2026, 12, 26, 9, 5, 0, 0, time.Local)
	if err := putFreedesktop(src, dir, when); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Errorf("the original is still there: %v", err)
	}
	if got := read(t, filepath.Join(dir, "files", "my notes.txt")); got != "one" {
		t.Errorf("trashed content = %q", got)
	}
	info := read(t, filepath.Join(dir, "info", "my notes.txt.trashinfo"))
	for _, want := range []string{"[Trash Info]\n", "my%20notes.txt\n", "DeletionDate=2026-12-26T09:05:00\n"} {
		if !strings.Contains(info, want) {
			t.Errorf("info lacks %q:\n%s", want, info)
		}
	}
}

// TestPutFreedesktop_SameNameTwice: a second file of the same name takes
// another name; the first one trashed is still restorable.
func TestPutFreedesktop_SameNameTwice(t *testing.T) {
	src, dir := filepath.Join(t.TempDir(), "a.txt"), t.TempDir()
	for _, body := range []string{"first", "second"} {
		write(t, src, body)
		if err := putFreedesktop(src, dir, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(t, filepath.Join(dir, "files", "a.txt")); got != "first" {
		t.Errorf("a.txt = %q, want the first one kept", got)
	}
	if got := read(t, filepath.Join(dir, "files", "a.2.txt")); got != "second" {
		t.Errorf("a.2.txt = %q", got)
	}
}

// TestPutFreedesktop_FailureLeavesNoInfo: a file that couldn't be moved must
// not leave a restore record pointing at nothing.
func TestPutFreedesktop_FailureLeavesNoInfo(t *testing.T) {
	dir := t.TempDir()
	if err := putFreedesktop(filepath.Join(t.TempDir(), "gone"), dir, time.Now()); err == nil {
		t.Fatal("trashing a missing file succeeded")
	}
	if list, _ := os.ReadDir(filepath.Join(dir, "info")); len(list) != 0 {
		t.Errorf("info/ holds %d leftover record(s)", len(list))
	}
}

// TestPutInFolder_KeepsBoth is the older-macOS path: a clash gets the time
// added, and never replaces what is already in the Trash.
func TestPutInFolder_KeepsBoth(t *testing.T) {
	src, dir := filepath.Join(t.TempDir(), "a.txt"), t.TempDir()
	for _, body := range []string{"1", "2", "3"} {
		write(t, src, body)
		if err := putInFolder(src, dir); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := os.ReadDir(dir)
	if len(list) != 3 || read(t, filepath.Join(dir, "a.txt")) != "1" {
		t.Errorf("trash holds %v, want three files with a.txt the first", list)
	}
}

// TestPutWithTool_ReportsFailure: the tool's own words come back, and a tool
// that claims success without moving the file isn't believed.
func TestPutWithTool_ReportsFailure(t *testing.T) {
	prev := macTool
	t.Cleanup(func() { macTool = prev })
	src := filepath.Join(t.TempDir(), "a.txt")
	write(t, src, "x")
	macTool = filepath.Join(t.TempDir(), "tool")

	script := func(body string) {
		if err := os.WriteFile(macTool, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script("echo no permission >&2; exit 1")
	if err := putWithTool(src); err == nil || err.Error() != "no permission" {
		t.Errorf("err = %v, want the tool's message", err)
	}
	script("exit 0")
	if err := putWithTool(src); err == nil {
		t.Error("a file still in place was reported as trashed")
	}
	script(`rm "$2"`)
	if err := putWithTool(src); err != nil {
		t.Errorf("a real move failed: %v", err)
	}
}
