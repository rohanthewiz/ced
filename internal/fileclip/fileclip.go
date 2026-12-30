// =============================================================================
// File: internal/fileclip/fileclip.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package fileclip is the clipboard for FILES that ced shares with programs
// outside its own process: which files were copied last, by whom doesn't
// matter. Only the paths travel. Whoever pastes reads the files then, as with
// Finder's own copy.
//
//	macOS       the system pasteboard, as file URLs: what Finder's Copy
//	            writes and its Paste reads, so Finder and every ced on the
//	            Mac share one clipboard
//	elsewhere   a file in ced's runtime folder, which every ced of this user
//	            reads. File managers there have no common clipboard format,
//	            and a machine reached over SSH usually has none running.
//
// The pasteboard has no command line tool that knows files (pbcopy and pbpaste
// do text), and ced builds without CGO, so the two calls go through osascript,
// which can reach AppKit from JavaScript. That is a fork of about 100 ms: run
// it off the main loop, and only when the user copies or pastes.
//
// Both functions block, up to their timeouts.
package fileclip

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/rohanthewiz/ced/internal/child"
	"github.com/rohanthewiz/ced/internal/remote"
)

// writeTimeout and readTimeout bound osascript. Reading gets longer because
// macOS can be set to ask the user before a program reads the pasteboard, and
// the script waits for that answer.
const (
	writeTimeout = 10 * time.Second
	readTimeout  = 45 * time.Second
)

// Seams for the tests, which must never touch the developer's own clipboard:
// a private pasteboard has a name, the one everybody shares is "".
var (
	goos       = runtime.GOOS
	osascript  = "/usr/bin/osascript"
	pasteboard = ""
	dirFn      = remote.RuntimeDir
)

// clipFileName is the shared file's name in the runtime folder. Not ".sock":
// remote's discovery probes those and removes the ones that don't answer.
const clipFileName = "files.clip"

// Write makes paths (absolute) the files on the shared clipboard, replacing
// whatever it held.
func Write(paths []string) error {
	if len(paths) == 0 {
		return errors.New("no files to copy")
	}
	if goos != "darwin" {
		return writeClipFile(paths)
	}
	// On stdin, not as arguments: a big selection would pass the length limit
	// on a command line.
	in, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	_, err = runScript(writeScript, in, writeTimeout)
	return err
}

// Read lists the files on the shared clipboard, in the order they were
// copied. None is not an error: it is empty, or holds something else (text,
// a picture).
func Read() ([]string, error) {
	if goos != "darwin" {
		return readClipFile()
	}
	out, err := runScript(readScript, nil, readTimeout)
	if err != nil {
		return nil, err
	}
	var paths []string
	if err := json.Unmarshal(out, &paths); err != nil {
		return nil, fmt.Errorf("unexpected answer from the clipboard: %w", err)
	}
	return paths, nil
}

// -----------------------------------------------------------------------------
// macOS: the pasteboard
// -----------------------------------------------------------------------------

// board is the pasteboard a script works on: the named one it is given, or
// the one every program shares.
const board = `
ObjC.import('AppKit');
function board(argv) {
  return argv[0] ? $.NSPasteboard.pasteboardWithName(argv[0]) : $.NSPasteboard.generalPasteboard;
}
`

// writeScript puts one file URL per path on the pasteboard, as Finder does.
const writeScript = board + `
function run(argv) {
  const raw = $.NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile;
  const paths = JSON.parse($.NSString.alloc.initWithDataEncoding(raw, $.NSUTF8StringEncoding).js);
  const urls = $(paths.map(p => $.NSURL.fileURLWithPath(p)));
  const pb = board(argv);
  pb.clearContents;
  if (!pb.writeObjects(urls)) throw new Error('the pasteboard refused the files');
}
`

// readScript prints the paths as a JSON array. Finder can hand out URLs that
// name a file by its id (file:///.file/id=…), so each is turned into a path
// URL first; one whose file is gone has none, and is left out.
const readScript = board + `
function run(argv) {
  const urls = board(argv).readObjectsForClassesOptions(
    $([$.NSURL.class]), $({NSPasteboardURLReadingFileURLsOnlyKey: true}));
  const paths = [];
  const n = urls.isNil() ? 0 : urls.count;
  for (let i = 0; i < n; i++) {
    const u = urls.objectAtIndex(i).filePathURL;
    if (!u.isNil()) paths.push(u.path.js);
  }
  return JSON.stringify(paths);
}
`

// runScript runs one of the scripts above with in on its stdin and returns
// what it printed. A failure carries the script's own message.
func runScript(script string, in []byte, limit time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, osascript, "-l", "JavaScript", "-e", script, pasteboard)
	child.Detach(cmd)
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	switch {
	case err == nil:
		return out, nil
	case ctx.Err() != nil:
		return nil, errors.New("the system clipboard didn't answer")
	}
	if line, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n"); line != "" {
		return nil, errors.New(line)
	}
	return nil, err
}

// -----------------------------------------------------------------------------
// Elsewhere: a file every ced of this user reads
// -----------------------------------------------------------------------------

// writeClipFile stores paths separated by NUL, the one byte a path can't
// hold. A Linux file name need not be valid UTF-8, so JSON would damage some.
func writeClipFile(paths []string) error {
	dir := dirFn()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := checkMine(dir); err != nil {
		return err
	}
	// A rename, so another ced never reads half a list. Not the editor's
	// WriteFileAtomic, which is made for documents: it would write through a
	// link somebody left here, and flush the drive for a list nobody needs
	// after a restart. CreateTemp's mode is 0600.
	tmp, err := os.CreateTemp(dir, clipFileName+".*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(strings.Join(paths, "\x00"))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, clipFileName))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// readClipFile is the other half. No file yet means nothing was copied.
func readClipFile() ([]string, error) {
	file := filepath.Join(dirFn(), clipFileName)
	err := checkMine(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil || len(data) == 0 {
		return nil, err
	}
	return strings.Split(string(data), "\x00"), nil
}

// checkMine refuses a path that belongs to someone else. Without
// $XDG_RUNTIME_DIR the folder is a predictable name under /tmp, where another
// user could have put one first, and so choose what a Paste copies.
func checkMine(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s belongs to another user", path)
	}
	return nil
}
