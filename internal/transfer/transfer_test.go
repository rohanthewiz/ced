// =============================================================================
// File: internal/transfer/transfer_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package transfer

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fixture builds a folder with a nested file, an executable, an empty folder
// and a symlink, all dated in the past, and returns it with a free
// destination path.
func fixture(t *testing.T) (src, dst string) {
	t.Helper()
	src = filepath.Join(t.TempDir(), "proj")
	for _, d := range []string{"sub", "empty"} {
		if err := os.MkdirAll(filepath.Join(src, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, mode := range map[string]os.FileMode{"a.txt": 0o644, "sub/run.sh": 0o755} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(name), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("a.txt", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, p := range []string{"a.txt", "sub/run.sh", "sub", "empty"} {
		if err := os.Chtimes(filepath.Join(src, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	return src, filepath.Join(t.TempDir(), "proj")
}

// exists reports whether path names anything.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// TestMove_CarriesContentModeDateAndLinks is the happy path: the copy has
// everything the original had, dates included, and the original is gone.
func TestMove_CarriesContentModeDateAndLinks(t *testing.T) {
	src, dst := fixture(t)
	c, err := Copy(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(src, "a.txt")) {
		t.Fatal("Copy touched the original")
	}
	for _, p := range []string{"a.txt", "sub/run.sh", "sub", "empty"} {
		was, _ := os.Stat(filepath.Join(src, p))
		now, err := os.Stat(filepath.Join(dst, p))
		if err != nil {
			t.Fatal(err)
		}
		if now.Mode() != was.Mode() || !now.ModTime().Equal(was.ModTime()) {
			t.Errorf("%s: %v %v, want %v %v", p, now.Mode(), now.ModTime(), was.Mode(), was.ModTime())
		}
	}
	if got, _ := os.Readlink(filepath.Join(dst, "link")); got != "a.txt" {
		t.Errorf("link → %q", got)
	}
	if kept, err := c.RemoveSource(); err != nil || len(kept) != 0 || exists(src) {
		t.Errorf("RemoveSource: kept %v, err %v, source exists %v", kept, err, exists(src))
	}
}

// TestCopy_CarriesExtendedAttributes: Finder tags live in these.
func TestCopy_CarriesExtendedAttributes(t *testing.T) {
	src := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(src, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := unix.Setxattr(src, "user.ced.test", []byte("tag"), 0); err != nil {
		t.Skipf("no user xattrs on this filesystem: %v", err)
	}
	// A read-only file is the one that used to lose them: neither system lets
	// an attribute be set on a file without write permission.
	for _, mode := range []os.FileMode{0o644, 0o444} {
		if err := os.Chmod(src, mode); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(t.TempDir(), "f")
		if _, err := Copy(src, dst); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 16)
		if n, err := unix.Getxattr(dst, "user.ced.test", buf); err != nil || string(buf[:n]) != "tag" {
			t.Errorf("%v: xattr = %q, %v", mode, buf[:max(n, 0)], err)
		}
		if now, err := os.Stat(dst); err != nil || now.Mode() != mode {
			t.Errorf("mode = %v (%v), want %v", now.Mode(), err, mode)
		}
	}
}

// TestRemoveSource_KeepsWhatChanged is the data-loss guard: a file written
// after it was copied, and one that appeared since, both survive the move.
func TestRemoveSource_KeepsWhatChanged(t *testing.T) {
	src, dst := fixture(t)
	c, err := Copy(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	edited, added := filepath.Join(src, "a.txt"), filepath.Join(src, "sub", "new.txt")
	for _, p := range []string{edited, added} {
		if err := os.WriteFile(p, []byte("newer"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if c.Unchanged(edited) || c.Unchanged(added) || !c.Unchanged(filepath.Join(src, "sub/run.sh")) {
		t.Error("Unchanged misjudged a file")
	}
	kept, err := c.RemoveSource()
	if err != nil || len(kept) == 0 {
		t.Fatalf("kept %v, err %v", kept, err)
	}
	if !exists(edited) || !exists(added) {
		t.Error("a file newer than its copy was deleted")
	}
	if exists(filepath.Join(src, "sub/run.sh")) {
		t.Error("an unchanged file was left behind")
	}
}

// TestRemoveSource_SeesASameSizeSameTimeSave: an atomic save swaps the inode,
// which is caught even when size and date happen to match.
func TestRemoveSource_SeesASameSizeSameTimeSave(t *testing.T) {
	src, dst := fixture(t)
	c, err := Copy(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(src, "a.txt")
	was, _ := os.Stat(p)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte("A.TXT"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(tmp, was.ModTime(), was.ModTime())
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RemoveSource(); err != nil || !exists(p) {
		t.Errorf("the rewritten file was deleted (err %v)", err)
	}
}

// TestCopy_RefusesASocket: nothing is written when something in the folder
// has no copy, since the original would then be deleted.
func TestCopy_RefusesASocket(t *testing.T) {
	// A short path: a unix socket's is capped near 100 bytes.
	dir, err := os.MkdirTemp("", "ced")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Skipf("no unix sockets here: %v", err)
	}
	defer l.Close()
	dst := filepath.Join(t.TempDir(), "out")
	if _, err := Copy(dir, dst); err == nil || exists(dst) {
		t.Errorf("err = %v, destination exists = %v", err, exists(dst))
	}
}

// TestCopy_FailureCleansUpOnlyItsOwn: a half-made copy is removed, but a
// destination that was already there is somebody else's and stays.
func TestCopy_FailureCleansUpOnlyItsOwn(t *testing.T) {
	src, dst := fixture(t)
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	secret := filepath.Join(src, "sub", "run.sh")
	if err := os.Chmod(secret, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(src, dst); err == nil || exists(dst) {
		t.Errorf("err = %v, partial copy left = %v", err, exists(dst))
	}
	taken := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(taken, []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(filepath.Join(src, "a.txt"), taken); err == nil {
		t.Error("copied over an existing file")
	}
	if b, _ := os.ReadFile(taken); string(b) != "theirs" {
		t.Errorf("the existing file now reads %q", b)
	}
}
