// =============================================================================
// File: internal/unpack/tools.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// tools.go reads the formats the standard library has no reader for, with a
// program that is already on the machine (N-172).
//
//	x.7z ─▶ bsdtar -cf - @x.7z ─▶ a tar stream ─▶ writer.tar ─▶ staging folder
//
// THE TOOL ONLY TRANSLATES. It writes a plain tar to its standard output and
// never touches the disk, so the names it reads out of the archive go through
// cleanName and os.Root like any other, the links are held back, and nothing
// appears until all of it is there. Letting it extract by itself would have
// meant trusting it with every one of those.
//
// A program rather than a Go package: each of these formats would be a
// dependency of its own in every ced, for the few archives that need it. macOS
// ships bsdtar. A Linux box may have to install it, and the error says what.

package unpack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rohanthewiz/ced/internal/child"
)

// tool is a program that writes src's content to its standard output, as a tar
// stream or, for a single compressed file, as that file.
type tool struct {
	name string
	args func(src string) []string
}

var (
	// bsdtar -c with an @archive operand copies that archive's entries into
	// the new one, whatever format it is in; @- is standard input. pax, since the older tar formats
	// have no room for a long name or one that isn't ASCII.
	bsdtar = tool{"bsdtar", func(src string) []string {
		return []string{"--format", "pax", "-cf", "-", "@" + src}
	}}
	// xz -dc undoes the compression alone: of a .tar.xz, that leaves the tar.
	xz = tool{"xz", func(src string) []string { return []string{"-dc", "--", src} }}
)

// tools lists what can read a format, the first one installed being used.
var tools = map[Format][]tool{
	SevenZip: {bsdtar},
	Rar:      {bsdtar},
	TarXz:    {xz, bsdtar},
	Xz:       {xz}, // bsdtar wants an archive, which one compressed file isn't
}

// lookPath finds a tool. A variable so that a test can put its own in place.
var lookPath = exec.LookPath

// throughTool runs read over what a tool makes of src. The tool has the last
// word: if it fails, its message is the error, and not whatever read made of a
// stream that broke off. An archive in several parts is given as all of them, src
// being the one that was asked for.
func throughTool(src string, parts []string, format Format, read func(io.Reader) error) error {
	var cmd *exec.Cmd
	named := src // what the tool calls the archive
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // read gave up: the tool has nobody to write for
	for _, t := range tools[format] {
		if bin, err := lookPath(t.name); err == nil {
			if len(parts) > 1 {
				named = "-"
				cmd = exec.CommandContext(ctx, bin, t.args(named)...)
				cmd.Stdin = joinParts(parts)
			} else {
				cmd = exec.CommandContext(ctx, bin, t.args(src)...)
			}
			break
		}
	}
	if cmd == nil {
		return missingTool(format)
	}
	child.Detach(cmd)
	// bsdtar converts names to the locale's encoding, and refuses those that
	// don't fit it. Without a UTF-8 one that is every name with an accent.
	cmd.Env = append(os.Environ(), "LC_ALL="+utf8Locale())
	stderr := &headBuffer{max: 4096}
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	readErr := read(out)
	if readErr != nil {
		cancel()
	} else {
		// A tar ends before its stream does. The rest is padding, but a tool
		// that can't write it would call that a failure.
		_, readErr = io.Copy(io.Discard, out)
	}
	waitErr := cmd.Wait()
	// Exited says it failed by itself, and wasn't stopped by the cancel above.
	var failed *exec.ExitError
	if errors.As(waitErr, &failed) && failed.Exited() {
		return fmt.Errorf("%s: %s", filepath.Base(cmd.Path), stderr.reason(named, waitErr))
	}
	if readErr != nil {
		return readErr
	}
	return waitErr
}

// missingTool says what to install to read format.
func missingTool(format Format) error {
	names := make([]string, len(tools[format]))
	for i, t := range tools[format] {
		names[i] = t.name
	}
	hint := ""
	if names[len(names)-1] == bsdtar.name && runtime.GOOS == "linux" {
		hint = " (the package libarchive-tools or bsdtar)"
	}
	return fmt.Errorf("reading it takes %s%s, which isn't installed", strings.Join(names, " or "), hint)
}

// utf8Locale names a UTF-8 locale every machine of this kind has.
func utf8Locale() string {
	if runtime.GOOS == "darwin" {
		return "en_US.UTF-8"
	}
	return "C.UTF-8"
}

// headBuffer keeps the first max bytes written to it. The start of a tool's
// complaints is where the reason is, and a damaged archive can draw one per
// entry.
type headBuffer struct {
	b   bytes.Buffer
	max int
}

// Write satisfies io.Writer; it never fails, so the tool is never held up.
func (h *headBuffer) Write(p []byte) (int, error) {
	if room := h.max - h.b.Len(); room > 0 {
		h.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// reason is the first line of what the tool said, without its own name and the
// archive's, which the message it goes into has already. src is the archive's name
// as the tool knows it.
func (h *headBuffer) reason(src string, exit error) string {
	line, _, _ := strings.Cut(strings.TrimSpace(h.b.String()), "\n")
	line = strings.TrimSpace(line)
	if _, after, ok := strings.Cut(line, ": "); ok {
		line = after
	}
	line = strings.ReplaceAll(line, " "+src+": ", ": ") // "Error reading archive x: why"
	line = strings.TrimSpace(strings.TrimPrefix(line, src+":"))
	line = strings.TrimSpace(strings.TrimSuffix(line, src))
	switch line {
	case "":
		return exit.Error()
	case "(null)": // bsdtar's words for "no message"
		return "the archive is damaged, or of a kind it can't read"
	}
	return line
}
