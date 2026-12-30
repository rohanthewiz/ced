// =============================================================================
// File: internal/transfer/flush_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package transfer

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// TestCopy_IsOnTheDiskWhenItReturns pins the order N-197 is about: every file
// has been sent and the disk settled, with everything in place, before Copy
// returns and its caller may delete the original.
func TestCopy_IsOnTheDiskWhenItReturns(t *testing.T) {
	src, dst := fixture(t)
	sent, settled := map[string]bool{}, 0
	defer func(e func(*os.File) error, a func(string) error) { flushEntry, flushAll = e, a }(flushEntry, flushAll)
	flushEntry = func(f *os.File) error {
		sent[f.Name()] = true
		return sendToDisk(f)
	}
	flushAll = func(at string) error {
		settled++
		if at != dst {
			t.Errorf("settled %s, want %s", at, dst)
		}
		err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			rel, _ := filepath.Rel(src, p)
			to := filepath.Join(dst, rel)
			if _, serr := os.Lstat(to); serr != nil {
				t.Errorf("%s was not there yet when the disk was settled", rel)
			}
			if d.Type()&os.ModeSymlink == 0 && !sent[to] {
				t.Errorf("%s was never sent to the disk", rel)
			}
			return err
		})
		if err != nil {
			t.Error(err)
		}
		return settleDisk(at)
	}
	if _, err := Copy(src, dst); err != nil {
		t.Fatal(err)
	}
	if settled != 1 {
		t.Errorf("the disk was settled %d times, want once for the whole copy", settled)
	}
}

// TestCopy_AFailedFlushIsAFailedCopy checks both places a write can turn out to
// have failed: nothing is left of the copy, and no Copied comes back that could
// delete the original.
func TestCopy_AFailedFlushIsAFailedCopy(t *testing.T) {
	for _, where := range []string{"a file", "the disk"} {
		t.Run(where, func(t *testing.T) {
			src, dst := fixture(t)
			defer func(e func(*os.File) error, a func(string) error) { flushEntry, flushAll = e, a }(flushEntry, flushAll)
			if where == "a file" {
				flushEntry = func(*os.File) error { return unix.EIO }
			} else {
				flushAll = func(string) error { return unix.EIO }
			}
			c, err := Copy(src, dst)
			if err == nil || c != nil {
				t.Fatalf("Copy = %v, %v; want no copy and the error", c, err)
			}
			if exists(dst) {
				t.Error("the unsafe copy was left there")
			}
			if !exists(src) {
				t.Error("the original is gone")
			}
		})
	}
}

// TestFlushFailed pins which answers are no failure: a file system without the
// call must not make every move to it impossible.
func TestFlushFailed(t *testing.T) {
	for _, err := range []error{nil, unix.EINVAL, unix.ENOTSUP, unix.ENOSYS, &os.PathError{Op: "sync", Err: unix.ENOTTY}} {
		if got := flushFailed(err); got != nil {
			t.Errorf("flushFailed(%v) = %v, want nil", err, got)
		}
	}
	for _, err := range []error{unix.EIO, unix.ENOSPC, fmt.Errorf("x: %w", unix.EDQUOT)} {
		if flushFailed(err) == nil {
			t.Errorf("flushFailed(%v) = nil, want the error", err)
		}
	}
}
