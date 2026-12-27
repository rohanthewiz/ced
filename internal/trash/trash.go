// =============================================================================
// File: internal/trash/trash.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package trash moves files to the desktop's Trash: the delete that can be
// taken back.
//
//	macOS 15+   /usr/bin/trash     the system's own mover, so Finder's
//	                               "Put Back" works and each disk uses its
//	                               own Trash
//	older macOS rename into ~/.Trash              (home disk only)
//	Linux       the freedesktop.org Trash spec    (home disk only)
//
// "Home disk only" is a REFUSAL, not a fallback: the alternatives are a slow
// copy across disks or a permanent delete, and a verb whose whole promise is
// "you can get it back" must never quietly do the second.
package trash

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/rohanthewiz/ced/internal/child"
)

// putTimeout bounds the system tool. A move to the Trash is a rename; one
// that takes this long is stuck on a dead network mount.
const putTimeout = time.Minute

// ErrOtherDisk is a file on a disk whose Trash ced can't use.
var ErrOtherDisk = errors.New("this disk has no Trash ced can use")

// macTool is the mover macOS ships since 15.0. A var so tests can point it
// elsewhere.
var macTool = "/usr/bin/trash"

// Put moves path (absolute) to the user's Trash.
func Put(path string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat(macTool); err == nil {
			return putWithTool(path)
		}
		return putInFolder(path, filepath.Join(home, ".Trash"))
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) { // the spec says to ignore a relative one
		data = filepath.Join(home, ".local", "share")
	}
	return putFreedesktop(path, filepath.Join(data, "Trash"), time.Now())
}

// putWithTool runs macOS's trash command. -s makes it exit non-zero when the
// move fails; without it a failure is only a line of output.
func putWithTool(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), putTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, macTool, "-s", path)
	child.Detach(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n"); line != "" {
			return errors.New(line)
		}
		return err
	}
	// Believe the disk, not the exit code: the caller closes tabs on this.
	if _, err := os.Lstat(path); err == nil {
		return errors.New("the system left it where it was")
	}
	return nil
}

// putInFolder renames path into an existing Trash folder under a free name,
// with the time added on a clash, as Finder does.
func putInFolder(path, dir string) error {
	name := filepath.Base(path)
	dest := filepath.Join(dir, name)
	for n := 0; ; n++ {
		if _, err := os.Lstat(dest); os.IsNotExist(err) {
			break
		} else if err != nil {
			return err
		}
		ext := filepath.Ext(name)
		stamp := time.Now().Format(" 15.04.05")
		if n > 0 {
			stamp = fmt.Sprintf("%s %d", stamp, n)
		}
		dest = filepath.Join(dir, strings.TrimSuffix(name, ext)+stamp+ext)
	}
	return rename(path, dest)
}

// putFreedesktop files path under the freedesktop.org Trash at dir:
//
//	files/<name>            the file itself
//	info/<name>.trashinfo   where it came from and when, for "Restore"
//
// The info file is created FIRST and exclusively. That is the spec's lock:
// whoever creates it owns the name, so two programs trashing "a.txt" at once
// can't overwrite each other.
func putFreedesktop(path, dir string, now time.Time) error {
	for _, sub := range []string{"files", "info"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return err
		}
	}
	body := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
		(&url.URL{Path: path}).EscapedPath(), now.Format("2006-01-02T15:04:05"))
	base := filepath.Base(path)
	name := base
	for n := 2; ; n++ {
		info := filepath.Join(dir, "info", name+".trashinfo")
		f, err := os.OpenFile(info, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, err = f.WriteString(body)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			dest := filepath.Join(dir, "files", name)
			if err == nil {
				// An orphan in files/ with no info beside it still holds
				// somebody's data, and rename would replace it.
				if _, serr := os.Lstat(dest); serr == nil {
					err = os.ErrExist
				} else {
					err = rename(path, dest)
				}
			}
			if err == nil {
				return nil
			}
			_ = os.Remove(info)
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		ext := filepath.Ext(base)
		name = fmt.Sprintf("%s.%d%s", strings.TrimSuffix(base, ext), n, ext)
	}
}

// rename is os.Rename with "that's another disk" put in words.
func rename(from, to string) error {
	err := os.Rename(from, to)
	if errors.Is(err, syscall.EXDEV) {
		return ErrOtherDisk
	}
	return err
}
