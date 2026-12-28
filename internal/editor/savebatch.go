// =============================================================================
// File: internal/editor/savebatch.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// savebatch.go saves many tabs as one step (N-177). A recipe over a large
// project writes well over a thousand files, and one Save after another took
// 12ms each on a Mac, 20 seconds in all. Nearly all of it was waiting for the
// drive to empty its cache, twice per file: for the text, then for the name.
// More goroutines hardly help, as the drive empties it for one caller at a
// time. Emptying it once for everybody does:
//
//	stage    every file's new text goes to a temp file beside it, and to the
//	         drive (a plain fsync)
//	flush    the drive empties its cache once; all the texts are now safe
//	publish  every temp file is renamed over its target
//	names    the directories go to the drive, which empties its cache again
//
// The promise of a single save still holds for each file, that a power loss
// leaves the old text or the new one, because no name changes before the
// flush. And the batch as a whole gets a better one: what usually stops a
// save (a full disk, a read-only file, a character the encoding can't hold)
// shows while staging, when nothing has been replaced yet.
//
// On Linux a plain fsync already empties the drive's cache, so there the
// gain is only that a refusal comes before the first write.

package editor

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// SaveAll saves tabs like Save does each, in the steps above. It returns how
// many of them, from the front, are on disk: all of them, or with an error
// none unless the trouble began while publishing. Those are the caller's to
// take back.
//
// guard, when not nil, may veto: its error ends the batch and is returned as
// it is. It is asked about every tab once all are staged, when a refusal
// costs nothing, and again right before each one is replaced. The second time
// is for a file listed under two names, whose first save the second must not
// overwrite.
func SaveAll(tabs []*Tab, guard func(*Tab) error) (written int, err error) {
	staged := make([]*stagedFile, 0, len(tabs))
	defer func() {
		for _, s := range staged[written:] {
			s.discard() // the one that failed to publish is gone already; no harm
		}
	}()

	datas := make([][]byte, len(tabs))
	var temps []string
	for i, t := range tabs {
		data, err := t.saveBytes()
		if err != nil {
			return 0, saveAllError(t, err)
		}
		s, err := stageFile(t.Path, data, quickSync)
		if err != nil {
			return 0, saveAllError(t, err)
		}
		datas[i] = data
		staged = append(staged, s)
		if s.tmp != "" {
			temps = append(temps, s.tmp)
		}
	}
	if err := flushDrives(temps); err != nil {
		return 0, err
	}
	if guard != nil {
		for _, t := range tabs {
			if err := guard(t); err != nil {
				return 0, err
			}
		}
	}

	// Whatever happens from here on, the names already changed are flushed.
	var dirs []string
	defer func() { syncDirs(dirs) }()
	seen := map[string]bool{}
	for i, t := range tabs {
		if guard != nil {
			if err := guard(t); err != nil {
				return written, err
			}
		}
		info, err := staged[i].publish()
		if err != nil {
			return written, saveAllError(t, err)
		}
		t.noteSaved(info, datas[i])
		written++
		if dir := filepath.Dir(staged[i].path); staged[i].tmp != "" && !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	return written, nil
}

// saveAllError says which file of the batch err is about.
func saveAllError(t *Tab, err error) error {
	return fmt.Errorf("%s: %w", filepath.Base(t.Path), err)
}

// quickSync sends a file's bytes to the drive without waiting for the drive
// to empty its cache, where the system tells the two apart (macOS).
func quickSync(f *os.File) error {
	for {
		if err := unix.Fsync(int(f.Fd())); err != unix.EINTR {
			return err
		}
	}
}

// flushDrives empties the cache of every drive that paths lie on, by a full
// sync of one path on each. What was sent there before is then safe.
func flushDrives(paths []string) error {
	done := map[uint64]bool{}
	for _, p := range paths {
		var st unix.Stat_t
		if err := unix.Stat(p, &st); err != nil {
			return &os.PathError{Op: "stat", Path: p, Err: err}
		}
		if done[uint64(st.Dev)] {
			continue
		}
		done[uint64(st.Dev)] = true
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		err = fullSync(f)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// syncDirs is syncDir for a batch, and best effort like it.
func syncDirs(dirs []string) {
	for _, dir := range dirs {
		if d, err := os.Open(dir); err == nil {
			_ = quickSync(d)
			d.Close()
		}
	}
	_ = flushDrives(dirs)
}
