// =============================================================================
// File: internal/editor/fileio.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// fileio.go is everything that happens at the two edges of a Tab's life:
// the bytes coming off disk and the bytes going back. Three concerns,
// grouped because they're the same question asked twice — "is this file
// something we can faithfully round-trip, and did we round-trip it?"
//
//  1. WHAT WE AGREE TO OPEN. NewTab used to os.ReadFile anything the
//     user clicked. In a mouse-first file tree that means one misclick on
//     a vendored .so or a 300MB log read the whole thing into a
//     string-per-line buffer, handed it to Chroma, and then kept up to
//     500 undo snapshots of it. Both limits below refuse instead, with a
//     message that says which limit and how big the file was.
//
//  2. LINE ENDINGS. NewBuffer splits on "\n" only, so every line of a
//     CRLF file used to keep a trailing "\r": a stray cell at end of
//     line, End landing one column past the text, and — worst — a save
//     that wrote the old lines back with CRLF and every newly typed line
//     with a bare LF, silently converting the file to mixed endings.
//     The ending (and a UTF-8 BOM, the same problem in miniature) is now
//     detected on load, stripped from the buffer, and restored on write.
//
//  3. HOW WE WRITE. os.WriteFile truncates in place. A full disk, a
//     killed process, or a stalled network mount partway through left a
//     truncated file — and the undo history that could have rebuilt it
//     died with the process. Writes now land on a temp file in the same
//     directory and are renamed over the target, which is atomic on every
//     filesystem ced runs on: readers see either the old file or the new
//     one, never a half-written one.
package editor

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// MaxOpenBytes is the largest file NewTab will read. The ceiling isn't
// the read — it's everything downstream: one Go string per line, a
// per-rune style grid, and the undo history's whole-buffer header copies
// (undoOriginal, the saved baseline, the settle checkpoint — three, no
// longer one per step). 32MB of source is already far past what this editor is for, and
// refusing with a clear message beats wedging on a file nobody meant to
// open.
const MaxOpenBytes = 32 << 20

// binarySniffBytes is how much of the head is searched for a NUL. Every
// format worth refusing puts one well inside its header, and a text file
// legitimately containing one is not something this editor could
// round-trip anyway.
const binarySniffBytes = 8 << 10

// lineEndingCRLF / lineEndingLF are the two endings a tab can carry.
// Classic Mac CR-only files are deliberately not detected: they've been
// gone for two decades, and guessing wrong would join a whole file into
// one line.
const (
	lineEndingLF   = "\n"
	lineEndingCRLF = "\r\n"
)

// utf8BOM is the byte-order mark Windows tools prepend. It is not text —
// left in the buffer it renders as a stray glyph on line 1 and moves
// every column on that line by one.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// diskRead is what one guarded read of a file reports: the decoded text,
// whether it carried a BOM, the dominant line ending, the encoding the
// bytes were read in ("" = UTF-8, encoding.go), and the identity of the
// version read — the stamp from the stat taken BEFORE the read and the
// sum of the raw bytes (diskstamp.go). exists is false for a missing path,
// which NewTab treats as a new, empty file.
type diskRead struct {
	text     string
	bom      bool
	ending   string
	encoding string
	stamp    DiskStamp
	sum      [32]byte
	exists   bool
}

// readTextFile reads path and reports the decoded text, whether it
// carried a BOM, which line ending dominated, and the stamp + sum that
// identify the version read. Errors from the guards are phrased for a
// status-bar flash, since that's where they land.
//
// A missing file is NOT an error: NewTab's contract is that opening a
// path that doesn't exist yet gives you an empty buffer to save into.
//
// The stat comes FIRST, for two reasons: the size guard has to refuse
// before the bytes are in memory, and the stamp it yields must not be
// NEWER than the bytes read — if a write races the read, the recorded
// stamp is then the older one and the next check sees a change.
func readTextFile(path string) (diskRead, error) {
	none := diskRead{ending: lineEndingLF}
	info, statErr := os.Stat(path)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return none, nil
		}
		return none, statErr
	}
	// Checked BEFORE the read, which is the entire point — by the time a
	// 300MB file is in memory the damage is done.
	if info.Size() > MaxOpenBytes {
		return none, fmt.Errorf("%s is %s — too large to open (limit %s)",
			filepath.Base(path), humanBytes(info.Size()), humanBytes(MaxOpenBytes))
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return none, nil
		}
		return none, readErr
	}
	if looksBinary(data) {
		return none, fmt.Errorf("%s looks like a binary file", filepath.Base(path))
	}
	r := diskRead{stamp: StampOf(info), sum: sumOf(data), exists: true}

	if bytes.HasPrefix(data, utf8BOM) {
		data, r.bom = data[len(utf8BOM):], true
	}
	r.ending = detectLineEnding(data)
	if r.ending == lineEndingCRLF {
		// Normalised for the WHOLE buffer, not just the majority of lines:
		// a file's ending is a property of the file, and re-emitting it
		// uniformly on save is what stops a mixed-ending file from getting
		// more mixed every time it's edited.
		data = bytes.ReplaceAll(data, []byte(lineEndingCRLF), []byte(lineEndingLF))
	}
	// Decoded LAST, on the bytes the buffer will hold: the BOM and CRLF
	// steps above are pure ASCII, the same bytes in either encoding. Not
	// valid UTF-8 → Windows-1252, which round-trips any byte string
	// (encoding.go). The sum above stays on the RAW bytes — it identifies
	// the file on disk, not the text we made of it.
	r.text, r.encoding = DecodeBytes(data)
	return r, nil
}

// looksBinary reports whether data's head contains a NUL byte. That
// single test catches executables, archives, images, and UTF-16 (whose
// ASCII range is half NULs) without a content-type table — and UTF-16 is
// a file ced genuinely cannot round-trip, so refusing it is right rather
// than merely convenient.
func looksBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), binarySniffBytes)], 0) >= 0
}

// detectLineEnding returns the ending that dominates data. The comparison
// is against HALF the newlines rather than a strict majority so a file
// that is CRLF apart from a couple of stray LF lines still round-trips as
// CRLF, which is what its author and its VCS expect.
func detectLineEnding(data []byte) string {
	total := bytes.Count(data, []byte(lineEndingLF))
	if total == 0 {
		return lineEndingLF
	}
	if crlf := bytes.Count(data, []byte(lineEndingCRLF)); crlf*2 >= total {
		return lineEndingCRLF
	}
	return lineEndingLF
}

// encode serialises the buffer back into the byte form the file had when
// it was opened: its encoding, BOM if it had one, and its own line
// ending. Without this every save of a CRLF file would rewrite it as LF
// and show the whole file as changed in git.
//
// The encoding step runs FIRST, on the LF text, so an *UnencodableError's
// line and column count the buffer the user sees rather than CRLF bytes;
// the ending and BOM are ASCII and go on after. A refusal returns no
// bytes at all — there is no partial or substituted form to write.
func (t *Tab) encode() ([]byte, error) {
	return encodeText(t.Encoding, t.LineEnding, t.BOM, t.Buffer.String())
}

// encodeText is encode for any LF text: encoding first, then the ending,
// then the BOM. Shared by the tab's own save and EncodeLikeTab /
// EncodeLikeFile, so there is ONE serialiser that knows about CRLF.
func encodeText(enc, ending string, bom bool, text string) ([]byte, error) {
	body, err := EncodeAs(enc, text)
	if err != nil {
		return nil, err
	}
	if ending == lineEndingCRLF {
		body = bytes.ReplaceAll(body, []byte(lineEndingLF), []byte(lineEndingCRLF))
	}
	if !bom {
		return body, nil
	}
	return append(append([]byte(nil), utf8BOM...), body...), nil
}

// EncodeLikeTab serialises text — a whole new content for t's file — the
// way t's save would: t's encoding, line ending and BOM. For a writer that
// holds TEXT, not the tab's buffer: the chat agent's fs write (N-121d),
// whose read was served from the buffer (LF, no BOM, decoded) and whose
// write-back must not quietly convert the file. CRLF in text is folded to
// LF first, so an agent that echoed CRLF does not get CRCRLF. The error
// is an *UnencodableError.
func EncodeLikeTab(t *Tab, text string) ([]byte, error) {
	return encodeText(t.Encoding, t.LineEnding, t.BOM, strings.ReplaceAll(text, lineEndingCRLF, lineEndingLF))
}

// EncodeLikeFile is EncodeLikeTab for a file with no open tab: the
// encoding, ending and BOM are read from the file on disk now. A file
// that does not exist, or that ced would not open (binary, too large),
// gets text verbatim — there is no format of its own to keep.
func EncodeLikeFile(path, text string) ([]byte, error) {
	r, err := readTextFile(path)
	if err != nil || !r.exists {
		return []byte(text), nil
	}
	return encodeText(r.encoding, r.ending, r.bom, strings.ReplaceAll(text, lineEndingCRLF, lineEndingLF))
}

// EncodedBytes is the buffer exactly as a save would write it — encode
// with the file's own encoding, BOM and line ending — WITHOUT writing it.
// The error is the save's own refusal (*UnencodableError): a buffer Save
// would refuse to write is one a copy must not write either.
//
// Exported for the app's file copy (app/copypaste.go): copying a file
// whose tab holds unsaved edits copies what the user is looking at, and
// a second serialiser out there would be the one that forgot CRLF. The
// slice is freshly allocated, so it can be handed to another goroutine
// while the buffer keeps changing.
func (t *Tab) EncodedBytes() ([]byte, error) {
	return t.encode()
}

// WriteFileAtomic writes data to path via a temp file in the same
// directory plus a rename, so a crash or a full disk can never leave a
// half-written file where the user's work used to be.
//
// Exported because Tab.Save is no longer the only writer that owes the
// user these guarantees: the in-process formatter (app/format.go)
// rewrites a file ced has just saved, and a second implementation of
// this would be the one that quietly forgot the symlink resolution or
// the mode copy. One writer, several callers — the wireTab rule.
//
// Three details that are load-bearing:
//
//   - The temp file is created in the TARGET's directory. Rename is only
//     atomic within a filesystem, so /tmp is not an option.
//   - Symlinks are resolved first. Renaming onto a symlink would replace
//     the LINK with a regular file, which quietly breaks the dotfile
//     layout half this editor's users have.
//   - Mode is copied from the existing file. os.WriteFile's perm argument
//     only applies at creation, so the old in-place write preserved mode
//     for free; a fresh temp file does not, and losing the +x on a script
//     you just edited is a nasty surprise to hand someone.
//
// If the directory won't take a temp file BECAUSE OF PERMISSIONS (a
// writable file inside a read-only directory is the usual cause), it
// falls back to an in-place write: degrading to the old behavior beats
// refusing to save. ONLY then — any other CreateTemp failure (a full disk,
// out of inodes, an I/O error) is returned with the original untouched.
// The fallback used to fire on ANY error and truncate first, so a full
// disk turned "can't make a temp file" into an EMPTY target, on every
// dirty tab auto-save touched (N-115). See writeInPlace for how the
// fallback itself avoids the truncate-first trap.
//
// Not preserved: hard links (rename breaks them) and ownership when
// running as root. Both are the standard trade for atomicity, and both
// are what vim does by default.
func WriteFileAtomic(path string, data []byte) error {
	_, err := writeFileAtomic(path, data)
	return err
}

// writeFileAtomic is WriteFileAtomic that also reports the written file's
// stat, taken on the open handle after the data is synced — so it describes
// OUR bytes, and Tab.Save can record it as the version on disk without a
// second os.Stat that another writer could slip in front of. A rename
// keeps mtime, size and inode, so the temp file's stat is the target's.
//
// It is the two halves of a save in a row: stageFile prepares, publish
// replaces. SaveAll (savebatch.go) runs the halves apart, over many files.
func writeFileAtomic(path string, data []byte) (os.FileInfo, error) {
	s, err := stageFile(path, data, fullSync)
	if err != nil {
		return nil, err
	}
	info, err := s.publish()
	if err != nil {
		return nil, err
	}
	if s.tmp != "" {
		syncDir(filepath.Dir(s.path))
	}
	return info, nil
}

// fullSync flushes a file for good. On macOS that is F_FULLFSYNC, which also
// empties the drive's own cache and takes some 4ms however small the file. A
// package var so a test can count the calls (savebatch_test.go). Nothing
// outside tests may reassign it.
var fullSync = (*os.File).Sync

// stagedFile is a save that is ready but not yet to be seen: the target is
// untouched until publish.
type stagedFile struct {
	path string // the target, symlinks resolved
	// tmp is the finished file beside the target, waiting for its name; ""
	// when the target has to be written in place, which publish then does.
	tmp  string
	data []byte
	perm os.FileMode
	info os.FileInfo // tmp's stat
}

// stageFile does everything of a save that can be done before the target
// changes. flush is how the temp file's bytes are sent to the disk.
func stageFile(path string, data []byte, flush func(*os.File) error) (*stagedFile, error) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	// What the save must keep of the file it replaces (savemeta.go,
	// N-121a): refuse a read-only file, keep a hard-linked one's inode,
	// and carry owner / group / full mode / xattrs to the new inode.
	meta, err := readTargetMeta(path)
	if err != nil {
		return nil, err
	}
	s := &stagedFile{path: path, data: data, perm: 0o644}
	if meta.exists {
		s.perm = meta.mode
		if s.perm&0o200 == 0 {
			return nil, &ReadOnlyError{Path: path, Mode: s.perm}
		}
		if meta.nlink > 1 {
			// A rename would leave the file's OTHER names on the old
			// content; the inode is the file here.
			return s, nil
		}
	}

	dir, base := filepath.Dir(path), filepath.Base(path)
	tmp, err := createTemp(dir, "."+base+".ced-*")
	if err != nil {
		if tempRefusedByPermission(err) {
			return s, nil
		}
		return nil, err
	}
	tmpName := tmp.Name()
	// Any failure from here on leaves the ORIGINAL untouched, which is the
	// whole point; the temp file is what gets cleaned up.
	if meta.exists {
		if err := keepIdentity(tmp, path, meta); err != nil {
			// The new inode can't carry the file's owner, group or
			// xattrs; overwriting the original in place keeps them.
			tmp.Close()
			os.Remove(tmpName)
			return s, nil
		}
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return nil, err
	}
	// Flushed before the rename so a power loss can't publish a name that
	// points at unwritten blocks.
	if err := flush(tmp); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return nil, err
	}
	info, err := tmp.Stat()
	if err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return nil, err
	}
	if err := os.Chmod(tmpName, s.perm); err != nil {
		// The full mode (setgid included) can't be put on the new inode
		// — e.g. setgid for a group the user isn't in. The original
		// already has it: overwrite that in place instead.
		os.Remove(tmpName)
		return s, nil
	}
	s.tmp, s.info = tmpName, info
	return s, nil
}

// publish makes a staged save the file, and reports the stat of what it
// wrote. The caller syncs the directory.
func (s *stagedFile) publish() (os.FileInfo, error) {
	if s.tmp == "" {
		return writeInPlace(s.path, s.data, s.perm)
	}
	if err := os.Rename(s.tmp, s.path); err != nil {
		os.Remove(s.tmp)
		return nil, err
	}
	return s.info, nil
}

// discard drops a staged save that will not be published.
func (s *stagedFile) discard() {
	if s.tmp != "" {
		os.Remove(s.tmp)
	}
}

// createTemp is os.CreateTemp behind a package var so a test can make the
// temp file fail the way a full disk does (ENOSPC) without filling a real
// volume. Nothing outside tests may reassign it.
var createTemp = os.CreateTemp

// tempRefusedByPermission reports whether a CreateTemp failure means "this
// DIRECTORY won't let us add a name" — the one case an in-place write can
// still serve, because writing an existing file needs only the FILE's
// permission. EACCES / EPERM arrive as fs.ErrPermission; EROFS is listed
// for completeness (an in-place write fails there too, with the honest
// error). Everything else, ENOSPC first among them, means the disk itself
// is in trouble, and an in-place write is the one thing that can make it
// worse.
func tempRefusedByPermission(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)
}

// writeInPlace is the read-only-directory fallback: it overwrites path
// WITHOUT truncating first, then cuts the file to the new length only
// after every byte landed. O_TRUNC-then-write was the bug — if the write
// fails (the disk filled up in between), the file is already empty. In
// this order a write that fails partway leaves the old content past the
// failure point instead of nothing, and the error reaches the caller, so
// the tab stays dirty with the full text still in the buffer.
//
// Not atomic, and it can't be: atomicity needs a second name in the
// directory, which is exactly what the directory just refused.
func writeInPlace(path string, data []byte, perm os.FileMode) (os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, perm)
	if err != nil {
		return nil, err
	}
	if _, err := f.WriteAt(data, 0); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Truncate(int64(len(data))); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return nil, err
	}
	// Same reason as the atomic path: describe OUR bytes, from the handle.
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return info, f.Close()
}

// humanBytes renders a size the way an error message should read.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}
