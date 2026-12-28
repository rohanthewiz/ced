// =============================================================================
// File: internal/editor/savebatch_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// batchTabs writes n files over three folders and returns a tab on each,
// edited but not saved.
func batchTabs(t testing.TB, n int) (string, []*Tab) {
	t.Helper()
	root := t.TempDir()
	var tabs []*Tab
	for i := 0; i < n; i++ {
		p := filepath.Join(root, fmt.Sprintf("d%d", i%3), fmt.Sprintf("f%03d.txt", i))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tab, err := NewTab(p)
		if err != nil {
			t.Fatal(err)
		}
		tab.InsertString("new ")
		tabs = append(tabs, tab)
	}
	return root, tabs
}

// batchState reads the files back as one letter each (n for new, o for old),
// and fails the test when a temp file was left behind.
func batchState(t *testing.T, root string, tabs []*Tab) string {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(root, "*", ".*.ced-*")); len(left) > 0 {
		t.Errorf("temp files left behind: %v", left)
	}
	var b strings.Builder
	for _, tab := range tabs {
		data, err := os.ReadFile(tab.Path)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteByte(data[0])
	}
	return b.String()
}

// changedOnDisk asks tab about the file as it is now.
func changedOnDisk(t *testing.T, tab *Tab) bool {
	t.Helper()
	fi, err := os.Stat(tab.Path)
	if err != nil {
		t.Fatal(err)
	}
	return tab.DiskChanged(fi)
}

// TestSaveAll_WritesEveryFile: all files hold the new text, keep their mode,
// and their tabs are as clean as after a Save, the disk version included.
func TestSaveAll_WritesEveryFile(t *testing.T) {
	root, tabs := batchTabs(t, 5)
	if err := os.Chmod(tabs[1].Path, 0o755); err != nil {
		t.Fatal(err)
	}
	n, err := SaveAll(tabs, func(*Tab) error { return nil })
	if n != 5 || err != nil {
		t.Fatalf("SaveAll = %d, %v", n, err)
	}
	if got := batchState(t, root, tabs); got != "nnnnn" {
		t.Errorf("files = %s", got)
	}
	if fi, _ := os.Stat(tabs[1].Path); fi.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want the file's own", fi.Mode())
	}
	for _, tab := range tabs {
		if tab.Dirty {
			t.Errorf("%s is still dirty", tab.Path)
		}
		if changedOnDisk(t, tab) {
			t.Errorf("%s: its own write reads as somebody else's", tab.Path)
		}
	}
	if n, err := SaveAll(nil, nil); n != 0 || err != nil {
		t.Errorf("SaveAll of nothing = %d, %v", n, err)
	}
}

// TestSaveAll_FlushesTheDriveOncePerStep is the budget (N-177): what a save
// waits for is the drive emptying its cache, so the number of times it is
// asked to must not grow with the number of files.
func TestSaveAll_FlushesTheDriveOncePerStep(t *testing.T) {
	orig, calls := fullSync, 0
	fullSync = func(f *os.File) error { calls++; return orig(f) }
	t.Cleanup(func() { fullSync = orig })

	_, tabs := batchTabs(t, 40)
	if _, err := SaveAll(tabs, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("40 files took %d full flushes, want 2 (the texts, the names)", calls)
	}
}

// TestSaveAll_RefusalWritesNothing: whatever stops a file while staging, or
// the guard, leaves every file as it was, the ones before it too.
func TestSaveAll_RefusalWritesNothing(t *testing.T) {
	t.Run("read-only file", func(t *testing.T) {
		root, tabs := batchTabs(t, 4)
		if err := os.Chmod(tabs[2].Path, 0o444); err != nil {
			t.Fatal(err)
		}
		n, err := SaveAll(tabs, nil)
		if n != 0 || !IsReadOnlyError(err) || !strings.Contains(err.Error(), "f002.txt") {
			t.Errorf("SaveAll = %d, %v", n, err)
		}
		if got := batchState(t, root, tabs); got != "oooo" {
			t.Errorf("files = %s", got)
		}
	})
	t.Run("full disk", func(t *testing.T) {
		root, tabs := batchTabs(t, 4)
		orig, calls := createTemp, 0
		createTemp = func(dir, pattern string) (*os.File, error) {
			if calls++; calls == 3 {
				return nil, &os.PathError{Op: "open", Path: dir, Err: syscall.ENOSPC}
			}
			return orig(dir, pattern)
		}
		t.Cleanup(func() { createTemp = orig })
		if n, err := SaveAll(tabs, nil); n != 0 || !errors.Is(err, syscall.ENOSPC) {
			t.Errorf("SaveAll = %d, %v", n, err)
		}
		if got := batchState(t, root, tabs); got != "oooo" || !tabs[0].Dirty {
			t.Errorf("files = %s, first tab dirty = %v", got, tabs[0].Dirty)
		}
	})
	t.Run("guard", func(t *testing.T) {
		root, tabs := batchTabs(t, 4)
		no := errors.New("no")
		n, err := SaveAll(tabs, func(tab *Tab) error {
			if tab == tabs[3] {
				return no
			}
			return nil
		})
		if n != 0 || err != no {
			t.Errorf("SaveAll = %d, %v", n, err)
		}
		if got := batchState(t, root, tabs); got != "oooo" {
			t.Errorf("files = %s", got)
		}
	})
}

// TestSaveAll_OneFileUnderTwoNames: the first name's save changes the file
// the second was read from, which the guard sees when it is asked again. The
// count says what the caller has to take back.
func TestSaveAll_OneFileUnderTwoNames(t *testing.T) {
	root, tabs := batchTabs(t, 3)
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(tabs[1].Path, link); err != nil {
		t.Fatal(err)
	}
	twin, err := NewTab(link)
	if err != nil {
		t.Fatal(err)
	}
	twin.InsertString("other ")
	batch := []*Tab{tabs[0], tabs[1], twin, tabs[2]}
	n, err := SaveAll(batch, func(tab *Tab) error {
		if changedOnDisk(t, tab) {
			return fmt.Errorf("%s changed", filepath.Base(tab.Path))
		}
		return nil
	})
	if n != 2 || err == nil || err.Error() != "link.txt changed" {
		t.Errorf("SaveAll = %d, %v; want 2 and link.txt refused", n, err)
	}
	if got := batchState(t, root, tabs); got != "nno" {
		t.Errorf("files = %s, want the first two written", got)
	}
}

// TestSaveAll_KeepsHardLinks: a file with a second name is written in place,
// as Save does it, so both names show the new text.
func TestSaveAll_KeepsHardLinks(t *testing.T) {
	root, tabs := batchTabs(t, 2)
	other := filepath.Join(root, "other.txt")
	if err := os.Link(tabs[0].Path, other); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	if n, err := SaveAll(tabs, nil); n != 2 || err != nil {
		t.Fatalf("SaveAll = %d, %v", n, err)
	}
	if data, _ := os.ReadFile(other); string(data) != "new old\n" {
		t.Errorf("the other name reads %q", data)
	}
}

// BenchmarkSaveAll saves 200 small files as one batch.
func BenchmarkSaveAll(b *testing.B) {
	_, tabs := batchTabs(b, 200)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := SaveAll(tabs, nil); err != nil {
			b.Fatal(err)
		}
	}
}
