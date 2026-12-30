// =============================================================================
// File: internal/transfer/flush_linux.go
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

// sendToDisk does nothing here: settleDisk takes care of every file at once.
func sendToDisk(*os.File) error { return nil }

// settleDisk writes out the file system dst was copied to, the names in the
// folder around it included. Since Linux 5.8 the answer covers writes that
// failed in the background before the call, too.
func settleDisk(dst string) error {
	d, err := os.Open(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer d.Close()
	for {
		if err := unix.Syncfs(int(d.Fd())); err != unix.EINTR {
			return flushFailed(err)
		}
	}
}
