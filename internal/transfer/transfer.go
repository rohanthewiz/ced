// =============================================================================
// File: internal/transfer/transfer.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package transfer moves a file or folder to ANOTHER FILESYSTEM, where a
// rename can't reach (EXDEV): a USB drive, a network share, a second volume.
// The move becomes a copy followed by deleting the original, and the delete
// is the dangerous half, so the two are separate calls:
//
//	Copy ──▶ *Copied ──▶ (caller points its open tabs at the copy) ──▶ RemoveSource
//	           │                                                          │
//	           └── records each entry's version BEFORE reading it ────────┘
//	                          deletes only what still has that version
//
// A big folder can take minutes to copy, and the user (or an auto-save, or a
// build) can write to it meanwhile. A file that changed is newer than its
// copy, so deleting it would lose the change; it is KEPT and named instead.
//
// Copy ends with the copy on the disk, not in the system's memory (flush.go):
// after RemoveSource there is no other.
//
// Copy refuses anything it can't reproduce (sockets, devices, pipes) before
// writing a byte: skipping one, as a plain copy may, would here mean the
// original is deleted with no copy of it anywhere.
package transfer

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rohanthewiz/ced/internal/editor"
)

// entry is one file, folder or link of the source, as it was before copying.
type entry struct {
	path string // absolute source path
	rel  string // relative to the source ("." for the source itself)
	info fs.FileInfo
}

// Copied is a finished copy whose original is still in place.
type Copied struct {
	Src, Dst string
	entries  []entry // parents before children (WalkDir order)
}

// Copy copies src to dst, which must not exist, and returns once the copy is
// safe on its disk. A failed copy removes whatever it had created and leaves src
// alone.
func Copy(src, dst string) (*Copied, error) {
	c := &Copied{Src: src, Dst: dst}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if m := info.Mode(); !m.IsRegular() && !m.IsDir() && m&fs.ModeSymlink == 0 {
			return fmt.Errorf("%s is a socket, pipe or device, which can't be moved to another disk", filepath.Base(p))
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		c.entries = append(c.entries, entry{path: p, rel: rel, info: info})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i, e := range c.entries {
		if err := copyEntry(e, filepath.Join(dst, e.rel)); err != nil {
			// The first entry is dst itself, always created exclusively: if
			// THAT failed, whatever is at dst belongs to someone else.
			if i > 0 || isPartial(err) {
				_ = os.RemoveAll(dst)
			}
			return nil, err
		}
	}
	// Folder dates and permissions last, children first: filling a folder
	// changes its date, and a read-only folder could not have been filled.
	for i := len(c.entries) - 1; i >= 0; i-- {
		if e := c.entries[i]; e.info.IsDir() {
			to := filepath.Join(dst, e.rel)
			if d, err := os.Open(to); err == nil {
				KeepAttrs(e.path, d)
				_ = flushEntry(d) // the names in it; flushAll has the last word
				d.Close()
			}
			_ = os.Chtimes(to, e.info.ModTime(), e.info.ModTime())
			_ = os.Chmod(to, e.info.Mode().Perm())
		}
	}
	if err := flushAll(dst); err != nil {
		_ = os.RemoveAll(dst)
		return nil, err
	}
	return c, nil
}

// partialError marks a file that was created and then failed to fill, so
// Copy knows the partial result is its own to remove.
type partialError struct{ error }

// Unwrap exposes the cause to errors.Is / errors.As.
func (e partialError) Unwrap() error { return e.error }

// isPartial reports whether a failed entry had been created by this copy.
func isPartial(err error) bool {
	_, ok := err.(partialError)
	return ok
}

// copyEntry reproduces one source entry at to.
func copyEntry(e entry, to string) error {
	switch m := e.info.Mode(); {
	case m.IsDir():
		// Owner bits forced on until the children are in; Copy sets the real
		// permissions afterwards.
		return os.Mkdir(to, m.Perm()|0o700)
	case m&fs.ModeSymlink != 0:
		target, err := os.Readlink(e.path)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	}
	in, err := os.Open(e.path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, e.info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		KeepAttrs(e.path, out)
		err = flushEntry(out)
	}
	// Close is where a network share or a full disk reports a failed write,
	// and the original is about to be deleted on the strength of it.
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return partialError{err}
	}
	_ = os.Chtimes(to, e.info.ModTime(), e.info.ModTime())
	return nil
}

// KeepAttrs carries src's extended attributes (Finder tags, Linux ACLs) over
// to its open copy. Best-effort: the usual destination of a move is a
// FAT-formatted stick that can't hold them, and refusing over a tag would be
// absurd. Exported for the plain copy (app/copypaste.go), which keeps the
// same things.
//
// Both systems ask for WRITE permission on the file itself, open handle or
// not, so a read-only copy is made writable for the moment this takes.
// Without that it lost every attribute, and a move then deleted the original.
func KeepAttrs(src string, to *os.File) {
	if st, err := to.Stat(); err == nil && st.Mode()&0o200 == 0 {
		if mode := st.Mode(); to.Chmod(mode|0o200) == nil {
			defer func() { _ = to.Chmod(mode) }()
		}
	}
	_ = editor.CopyXattrs(src, to)
}

// Unchanged reports whether path, a file under Src, is still the version
// that was copied. A path Copy never saw is changed by definition.
func (c *Copied) Unchanged(path string) bool {
	for _, e := range c.entries {
		if e.path == path {
			return e.unchanged()
		}
	}
	return false
}

// unchanged compares the entry with what is on disk now. SameFile catches an
// atomic save, which swaps the inode and could land within one tick of the
// clock. A folder counts as unchanged while it is there at all: os.Remove
// refuses a folder that gained a child, which is the only change that matters.
func (e entry) unchanged() bool {
	now, err := os.Lstat(e.path)
	if err != nil {
		return false
	}
	if e.info.IsDir() {
		return now.IsDir()
	}
	return os.SameFile(e.info, now) && now.Size() == e.info.Size() && now.ModTime().Equal(e.info.ModTime())
}

// RemoveSource deletes the original, entry by entry and children first.
// kept lists what was left behind because it changed or appeared after it
// was copied. err is the first deletion that failed for another reason; the
// copy is complete either way.
//
// Never os.RemoveAll: that would also take files that turned up since.
func (c *Copied) RemoveSource() (kept []string, err error) {
	for i := len(c.entries) - 1; i >= 0; i-- {
		e := c.entries[i]
		if !e.info.IsDir() && !e.unchanged() {
			if _, serr := os.Lstat(e.path); serr == nil {
				kept = append(kept, e.path)
			}
			continue // gone already, or newer than its copy
		}
		if rerr := os.Remove(e.path); rerr != nil && !os.IsNotExist(rerr) {
			if e.info.IsDir() && !emptyDir(e.path) {
				// Something inside was kept, is new, or would not delete.
				// Name the folder only when none of those has been said.
				if len(kept) == 0 && err == nil {
					kept = append(kept, e.path)
				}
				continue
			}
			if err == nil {
				err = rerr
			}
		}
	}
	return kept, err
}

// emptyDir reports whether dir can be read and holds nothing.
func emptyDir(dir string) bool {
	list, err := os.ReadDir(dir)
	return err == nil && len(list) == 0
}
