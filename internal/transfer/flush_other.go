//go:build !linux

// =============================================================================
// File: internal/transfer/flush_other.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package transfer

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// sendToDisk hands one file's or folder's writes to the drive, which may still
// hold them in its cache.
func sendToDisk(f *os.File) error {
	for {
		if err := unix.Fsync(int(f.Fd())); err != unix.EINTR {
			return flushFailed(err)
		}
	}
}

// settleDisk has the drive empty its cache, once for all that sendToDisk gave
// it. The folder around dst goes first: dst's name is in there.
func settleDisk(dst string) error {
	d, err := os.Open(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer d.Close()
	return flushFailed(d.Sync()) // on macOS Sync is the full one
}
