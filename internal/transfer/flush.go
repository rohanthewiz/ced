// =============================================================================
// File: internal/transfer/flush.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// flush.go puts a copy on its disk before the original is deleted (N-197).
//
// A finished write is in the system's memory, not yet on the disk. That is
// harmless for a copy. In a move the original goes next, and until the system
// gets round to writing, the files exist nowhere but in memory. An external drive
// is what a move to another disk is usually for, and unplugging it is what comes
// after: right after "Moved", an APFS disk held none of the 1,500 files.
//
// What it takes differs by system, hence flush_linux.go and flush_other.go:
//
//	Linux   syncfs, once, when everything is copied: the whole file system,
//	        so that a thousand small files are not a thousand waits
//	macOS   has no such call. A plain fsync sends each file to the drive as it
//	        is copied, and one full sync at the end empties the drive's cache.
//	        A full sync per file would take 4ms each (editor/savebatch.go).
//
// A failure to write shows up here at the latest, and then it is a failed copy:
// what was made of it is removed and the original stays.

package transfer

import (
	"errors"

	"golang.org/x/sys/unix"
)

// Package vars so that a test can make them fail; nothing else reassigns them.
var (
	flushEntry = sendToDisk // one file or folder, right after it was written
	flushAll   = settleDisk // everything below dst, once it is all there
)

// flushFailed drops the errors that say "this file system has no such thing",
// which some network shares and FUSE mounts answer. Those hand a file over when
// it is closed, and Copy looks at what Close says.
func flushFailed(err error) error {
	for _, none := range []error{unix.EINVAL, unix.ENOTSUP, unix.EOPNOTSUPP, unix.ENOSYS, unix.ENOTTY} {
		if errors.Is(err, none) {
			return nil
		}
	}
	return err
}
