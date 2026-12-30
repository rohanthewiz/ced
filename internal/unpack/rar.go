// =============================================================================
// File: internal/unpack/rar.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// rar.go looks at a .rar before bsdtar does (N-192), because bsdtar can't be
// taken at its word about one. Given the first part of an archive in several, it
// writes out the files it knows of, fills what the other parts hold with zeroes,
// and reports success. One that was cut off between two files is a shorter
// archive to it. Both would leave a folder that looks extracted and isn't.
//
// The format says enough to know better. A .rar is a chain of blocks, each naming
// its own length, so walking the chain reads the headers and none of the content:
//
//	x.part1.rar   signature │ main: "a volume" │ file … │ file … │ end: "more"
//	x.part2.rar   signature │ main: "a volume" │ …file │ end: "that's all"
//	                                   ▲                         ▲
//	                  one of several ──┘        the next is needed ┘
//
// The parts are then handed to bsdtar joined, on its standard input, which is a
// form it does read.
//
// Two formats share the name. RAR 5 (2013) has variable-length numbers and always
// an end block; RAR 4 has fixed fields, and old ones may just stop.

package unpack

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// maxRarBlocks bounds the walk. An archive with more is taken as it comes.
const maxRarBlocks = 1 << 20

// errRarLocked is not ErrEncrypted: no password would help, so none is asked for.
var errRarLocked = errors.New("it is password-protected, and ced can open only a .zip that is")

// rarFile is what one .rar file says about itself. The zero value is a file that
// isn't in either format, which is left for bsdtar to complain about.
type rarFile struct {
	volume bool // part of an archive in several files
	more   bool // and not the last part
	cut    bool // it stops before its end
	locked bool // some of it is encrypted
}

// readRar walks the blocks of the .rar at path.
func readRar(path string) (rarFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return rarFile{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return rarFile{}, err
	}
	sig := make([]byte, 8)
	if _, err := io.ReadFull(f, sig); err != nil {
		return rarFile{}, nil
	}
	switch {
	case bytes.Equal(sig, []byte("Rar!\x1a\x07\x01\x00")):
		return walkRar5(f, info.Size()), nil
	case bytes.HasPrefix(sig, []byte("Rar!\x1a\x07\x00")):
		return walkRar4(f, info.Size()), nil
	}
	return rarFile{}, nil
}

// walkRar5 reads a RAR 5 file's blocks:
//
//	CRC-32 │ size │ type │ flags │ [extra size] │ [data size] │ … │ extra │ data
//	              └──────────────── size bytes ──────────────────┘
//
// All but the CRC are vints. The CRC covers what follows it up to the data.
func walkRar5(r io.ReaderAt, size int64) (out rarFile) {
	const (
		main, file, encryption, end = 1, 2, 4, 5
		hasExtra, hasData           = 1, 2
	)
	pos := int64(8)
	for range maxRarBlocks {
		var lead [7]byte // the CRC and a size, which takes three bytes at most
		n, _ := r.ReadAt(lead[:], pos)
		if n < 5 {
			out.cut = true
			return out
		}
		headLen, w := vint(lead[4:n])
		start := pos + 4 + int64(w)
		if w == 0 || headLen == 0 || headLen > uint64(size) || start+int64(headLen) > size {
			out.cut = true
			return out
		}
		head := make([]byte, headLen)
		if _, err := r.ReadAt(head, start); err != nil && err != io.EOF {
			out.cut = true
			return out
		}
		if sum := crc32.Update(crc32.ChecksumIEEE(lead[4:4+w]), crc32.IEEETable, head); sum != binary.LittleEndian.Uint32(lead[:4]) {
			out.cut = true
			return out
		}
		// A field that isn't there reads as 0, which is what each means then.
		rest := head
		next := func() uint64 {
			v, w := vint(rest)
			rest = rest[w:]
			return v
		}
		kind, flags := next(), next()
		var extraLen, dataLen uint64
		if flags&hasExtra != 0 {
			extraLen = next()
		}
		if flags&hasData != 0 {
			dataLen = next()
		}
		switch kind {
		case main:
			out.volume = next()&1 != 0
		case file:
			if extraLen <= uint64(len(head)) && rar5Encrypted(head[uint64(len(head))-extraLen:]) {
				out.locked = true
			}
		case encryption: // the rest of the headers can't be read
			out.locked = true
			return out
		case end:
			out.more = next()&1 != 0
			return out
		}
		pos = start + int64(headLen)
		if dataLen > uint64(size-pos) {
			out.cut = true
			return out
		}
		pos += int64(dataLen)
	}
	return out
}

// rar5Encrypted reports whether a file block's extra area, a run of records each
// led by its size and type, holds the one that says how the file is encrypted.
func rar5Encrypted(extra []byte) bool {
	for len(extra) > 0 {
		n, w := vint(extra)
		if w == 0 || n == 0 || n > uint64(len(extra)-w) {
			return false
		}
		if kind, _ := vint(extra[w : w+int(n)]); kind == 1 {
			return true
		}
		extra = extra[w+int(n):]
	}
	return false
}

// vint reads one of RAR 5's numbers: seven bits a byte, the lowest first, the top
// bit saying that another follows. The width is 0 when there isn't one.
func vint(b []byte) (v uint64, width int) {
	for i := 0; i < len(b) && i < 10; i++ {
		v |= uint64(b[i]&0x7f) << (7 * i)
		if b[i]&0x80 == 0 {
			return v, i + 1
		}
	}
	return 0, 0
}

// walkRar4 reads a RAR 4 file's blocks:
//
//	CRC (2) │ type (1) │ flags (2) │ size (2) │ [data size (4)] │ … │ data
//
// size counts from the CRC. Archives from before RAR 3 have no end block, so
// running out exactly at a block's end is an end too. A file's own "goes on in the
// next part" then does the end block's work.
func walkRar4(r io.ReaderAt, size int64) (out rarFile) {
	const (
		main, file, service, end    = 0x73, 0x74, 0x7a, 0x7b
		mainVolume, mainLocked      = 0x0001, 0x0080
		fileGoesOn, fileLocked      = 0x0002, 0x0004
		fileLarge, hasData, endMore = 0x0100, 0x8000, 0x0001
	)
	le := binary.LittleEndian
	pos := int64(7)
	for range maxRarBlocks {
		if pos == size {
			return out
		}
		var head [36]byte // up to the high half of a large file's size
		n, _ := r.ReadAt(head[:], pos)
		if n < 7 {
			out.cut = true
			return out
		}
		kind, flags, headLen := head[2], le.Uint16(head[3:]), int64(le.Uint16(head[5:]))
		if kind < 0x72 || kind > end || headLen < 7 {
			return out // padding behind the last block, or not a block at all
		}
		var dataLen int64
		if flags&hasData != 0 || kind == file || kind == service {
			dataLen = int64(le.Uint32(head[7:]))
			if (kind == file || kind == service) && flags&fileLarge != 0 {
				dataLen |= int64(le.Uint32(head[32:])&0x7fffffff) << 32
			}
		}
		switch kind {
		case main:
			out.volume = flags&mainVolume != 0
			if flags&mainLocked != 0 { // the rest of the headers can't be read
				out.locked = true
				return out
			}
		case file:
			out.locked = out.locked || flags&fileLocked != 0
			out.more = out.volume && flags&fileGoesOn != 0
		case end:
			out.more = flags&endMore != 0
			return out
		}
		if headLen > size-pos || dataLen > size-pos-headLen {
			out.cut = true
			return out
		}
		pos += headLen + dataLen
	}
	return out
}

// ---------------------------------------------------------------------
// An archive in several parts
// ---------------------------------------------------------------------

// rarParts lists the files the archive at src is in, in order. Any of the parts
// will do for src when they are numbered the present way. What bsdtar would pass
// over in silence is an error here: a part that is missing, a file that is cut
// off.
func rarParts(src string) ([]string, error) {
	info, err := readRar(src)
	switch {
	case err != nil:
		return nil, err
	case info.locked:
		return nil, errRarLocked
	case !info.volume && info.cut:
		return nil, errors.New("it is damaged or cut off")
	case !info.volume:
		return []string{src}, nil
	}
	name := rarPartNames(src)
	stem, ok := rarStem(filepath.Base(src))
	if !ok {
		stem = strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	}
	var parts []string
	for i := 0; ; i++ {
		p := name(i)
		// Only what tells the part from the others: the message goes behind the
		// archive's own name, on one line of the status bar.
		which := fmt.Sprintf("part %d (%s)", i+1, strings.TrimPrefix(filepath.Base(p), stem))
		info, err := readRar(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("%s is missing", which)
		case err != nil:
			return nil, err
		case info.locked:
			return nil, errRarLocked
		case info.cut || !info.volume:
			return nil, fmt.Errorf("%s is damaged or cut off", which)
		}
		// Each round needs one more file to be there, so this ends.
		if parts = append(parts, p); !info.more {
			return parts, nil
		}
	}
}

// rarPartRe is the present way to number parts: x.part1.rar, or x.part01.rar.
var rarPartRe = regexp.MustCompile(`(?i)^(.+)(\.part)(\d+)(\.rar)$`)

// rarPartNames names part i, counted from 0, of the archive src is a part of.
// The old way is x.rar, x.r00, x.r01 … x.r99, x.s00.
func rarPartNames(src string) func(i int) string {
	dir, base := filepath.Split(src)
	if m := rarPartRe.FindStringSubmatch(base); m != nil {
		numbered := func(width int) func(int) string {
			return func(i int) string {
				return filepath.Join(dir, fmt.Sprintf("%s%s%0*d%s", m[1], m[2], width, i+1, m[4]))
			}
		}
		// "part10" can be the tenth of either numbering.
		padded := numbered(len(m[3]))
		if _, err := os.Lstat(padded(0)); err != nil {
			if plain := numbered(1); len(m[3]) > 1 {
				if _, err := os.Lstat(plain(0)); err == nil {
					return plain
				}
			}
		}
		return padded
	}
	ext := filepath.Ext(base)
	stem, first := strings.TrimSuffix(base, ext), 'r'
	if ext == strings.ToUpper(ext) {
		first = 'R'
	}
	return func(i int) string {
		if i == 0 {
			return src
		}
		i--
		return filepath.Join(dir, fmt.Sprintf("%s.%c%02d", stem, first+rune(i/100), i%100))
	}
}

// rarStem is the name of the whole for the name of one of its parts, without the
// ending, false for a name that isn't a part's.
func rarStem(base string) (string, bool) {
	if m := rarPartRe.FindStringSubmatch(base); m != nil {
		return m[1], true
	}
	return "", false
}

// OnePerSet drops every part of a .rar but the first of those listed, since each
// of them extracts the whole. It goes by name, for a list to pick from.
func OnePerSet(paths []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		dir, base := filepath.Split(p)
		if m := rarPartRe.FindStringSubmatch(base); m != nil {
			if _, err := strconv.Atoi(m[3]); err == nil {
				key := strings.ToLower(filepath.Join(dir, m[1]))
				if seen[key] {
					continue
				}
				seen[key] = true
			}
		}
		out = append(out, p)
	}
	return out
}

// rarPadding goes behind the last part. bsdtar looks for the start of the next
// RAR 5 part in 512 bytes at a time and gives up, without a word, when that many
// aren't there, so a set with a shorter last part would fail. What follows an
// archive's end block isn't read as anything.
const rarPadding = 512

// joinParts is the parts of an archive as the one stream bsdtar takes them in.
func joinParts(parts []string) io.Reader {
	return io.MultiReader(&joined{paths: parts}, bytes.NewReader(make([]byte, rarPadding)))
}

// joined reads files one after the other. Each is opened when its turn comes:
// an archive can have more parts than a process may have files open.
//
// Nothing closes the one being read when the reader is given up halfway. The
// runtime does, when it collects the file; closing it here could get in the way of
// the goroutine that exec reads it from.
type joined struct {
	paths []string
	f     *os.File
}

// Read satisfies io.Reader.
func (j *joined) Read(p []byte) (int, error) {
	for {
		if j.f == nil {
			if len(j.paths) == 0 {
				return 0, io.EOF
			}
			f, err := os.Open(j.paths[0])
			if err != nil {
				return 0, err
			}
			j.f, j.paths = f, j.paths[1:]
		}
		n, err := j.f.Read(p)
		if err == io.EOF {
			j.f.Close()
			if j.f = nil; n == 0 {
				continue
			}
			err = nil
		}
		return n, err
	}
}
