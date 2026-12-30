// =============================================================================
// File: internal/unpack/rar_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package unpack

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The archives here are built by hand, content stored as it is: nothing free
// writes the format. Real ones, compressed and in parts, were tried from
// libarchive's own test set (N-192).

// putVint is vint's other half.
func putVint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

// rar5Block builds one block of a RAR 5 file.
func rar5Block(kind, flags uint64, fields, extra, data []byte) []byte {
	head := putVint(putVint(nil, kind), flags)
	if extra != nil {
		head = putVint(head, uint64(len(extra)))
	}
	if data != nil {
		head = putVint(head, uint64(len(data)))
	}
	head = append(append(head, fields...), extra...)
	head = append(putVint(nil, uint64(len(head))), head...)
	return append(append(binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(head)), head...), data...)
}

// rar5Files builds a RAR 5 archive of one file whose content is cut into the
// given pieces, one a part. extra goes on the file block.
func rar5Files(name string, pieces []string, extra []byte) [][]byte {
	whole := strings.Join(pieces, "")
	var out [][]byte
	for i, piece := range pieces {
		last := i == len(pieces)-1
		b := []byte("Rar!\x1a\x07\x01\x00")
		var main []byte
		switch {
		case len(pieces) == 1:
			main = putVint(nil, 0)
		case i == 0:
			main = putVint(nil, 1) // a volume
		default:
			main = putVint(putVint(nil, 1|2), uint64(i)) // and its number
		}
		b = append(b, rar5Block(1, 0, main, nil, nil)...)
		flags, sum := uint64(2), crc32.ChecksumIEEE([]byte(piece)) // it has data
		if i > 0 {
			flags |= 8 // goes on from the part before
		}
		if !last {
			flags |= 16 // goes on in the next
		} else {
			sum = crc32.ChecksumIEEE([]byte(whole))
		}
		if extra != nil {
			flags |= 1
		}
		fields := putVint(nil, 4) // a checksum follows
		fields = putVint(fields, uint64(len(whole)))
		fields = putVint(fields, 0o100644)
		fields = binary.LittleEndian.AppendUint32(fields, sum)
		fields = putVint(fields, 0) // stored
		fields = putVint(fields, 1) // made on Unix
		fields = append(putVint(fields, uint64(len(name))), name...)
		b = append(b, rar5Block(2, flags, fields, extra, []byte(piece))...)
		more := uint64(1)
		if last {
			more = 0
		}
		out = append(out, append(b, rar5Block(5, 4, putVint(nil, more), nil, nil)...))
	}
	return out
}

// rar4Files is rar5Files for RAR 4. Without ends, no part has an end block, as
// before RAR 3.
func rar4Files(name string, pieces []string, ends bool) [][]byte {
	le := binary.LittleEndian
	block := func(kind byte, flags uint16, rest []byte) []byte {
		h := le.AppendUint16([]byte{kind}, flags)
		h = append(le.AppendUint16(h, uint16(7+len(rest))), rest...)
		return append(le.AppendUint16(nil, uint16(crc32.ChecksumIEEE(h))), h...)
	}
	whole := strings.Join(pieces, "")
	var out [][]byte
	for i, piece := range pieces {
		last := i == len(pieces)-1
		b, volume := []byte("Rar!\x1a\x07\x00"), uint16(0)
		if len(pieces) > 1 {
			volume = 1
		}
		b = append(b, block(0x73, volume, make([]byte, 6))...)
		flags, sum := uint16(0x8000), crc32.ChecksumIEEE([]byte(piece))
		if i > 0 {
			flags |= 1
		}
		if last {
			sum = crc32.ChecksumIEEE([]byte(whole))
		} else {
			flags |= 2
		}
		file := le.AppendUint32(le.AppendUint32(nil, uint32(len(piece))), uint32(len(whole)))
		file = append(file, 3)
		file = le.AppendUint32(le.AppendUint32(file, sum), 0x5264_2904)
		file = append(file, 20, 0x30)
		file = le.AppendUint32(le.AppendUint16(file, uint16(len(name))), 0o100644)
		b = append(append(b, block(0x74, flags, append(file, name...))...), piece...)
		if ends {
			more := uint16(0x4001)
			if last {
				more = 0x4000
			}
			b = append(b, block(0x7b, more, nil)...)
		}
		out = append(out, b)
	}
	return out
}

// writeParts puts an archive's parts into a new folder under the given names.
func writeParts(t testing.TB, names []string, parts [][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for i, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), parts[i], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// extractIn runs Extract on a file of dir, which writes into another folder.
func extractIn(t testing.TB, dir, name string) (string, Result, error) {
	t.Helper()
	out := t.TempDir()
	res, err := Extract(filepath.Join(dir, name), func(base string, _ bool) string { return filepath.Join(out, base) })
	if left, _ := filepath.Glob(filepath.Join(dir, ".ced-extract-*")); len(left) != 0 {
		t.Errorf("staging left behind: %v", left)
	}
	return out, res, err
}

// TestExtract_RarInParts: an archive in several files comes out whole, whichever
// of them was asked for, in both formats and by both ways to name the parts. The
// last part is far shorter than what bsdtar wants to see at once (rarPadding).
func TestExtract_RarInParts(t *testing.T) {
	needTool(t, "bsdtar")
	pieces := []string{strings.Repeat("first ", 50), strings.Repeat("second ", 50), "and last"}
	for _, c := range []struct {
		name  string
		parts [][]byte
		names []string
		ask   []string
	}{
		{"RAR 5", rar5Files("a.txt", pieces, nil), []string{"x.part1.rar", "x.part2.rar", "x.part3.rar"}, []string{"x.part1.rar", "x.part3.rar"}},
		{"RAR 4", rar4Files("a.txt", pieces, true), []string{"x.part01.rar", "x.part02.rar", "x.part03.rar"}, []string{"x.part01.rar", "x.part02.rar"}},
		{"RAR 4 the old way", rar4Files("a.txt", pieces, true), []string{"x.rar", "x.r00", "x.r01"}, []string{"x.rar"}},
	} {
		for _, ask := range c.ask {
			t.Run(c.name+", "+ask, func(t *testing.T) {
				out, res, err := extractIn(t, writeParts(t, c.names, c.parts), ask)
				if err != nil || res.Files != 1 {
					t.Fatalf("%+v, %v", res, err)
				}
				want(t, filepath.Join(out, "a.txt"), strings.Join(pieces, ""))
			})
		}
	}
}

// TestExtract_RarNotAllThere: what bsdtar would pass over is refused, and named.
// The tool here would succeed at anything.
func TestExtract_RarNotAllThere(t *testing.T) {
	fakeTool(t, nil, `exit 0`)
	pieces := []string{"one", "two", "three"}
	five, four := rar5Files("a", pieces, nil), rar4Files("a", pieces, true)
	single := rar5Files("a", []string{"alone"}, nil)[0]
	locked := rar5Files("a", []string{"alone"}, []byte{2, 1, 0})[0] // one record: type 1
	cut := func(b []byte) []byte { return b[:len(b)-9] }
	p := []string{"x.part1.rar", "x.part2.rar", "x.part3.rar"}
	for _, c := range []struct {
		name  string
		names []string
		parts [][]byte
		want  string
	}{
		{"the last is missing", p[:2], five[:2], "part 3 (.part3.rar) is missing"},
		{"one between is missing", []string{p[0], p[2]}, [][]byte{five[0], five[2]}, "part 2 (.part2.rar) is missing"},
		{"the first is missing", []string{p[1], p[2]}, five[1:], "part 1 (.part1.rar) is missing"},
		{"missing, RAR 4", p[:1], four[:1], "part 2 (.part2.rar) is missing"},
		{"missing, named the old way", []string{"x.rar"}, four[:1], "part 2 (.r00) is missing"},
		{"missing, without end blocks", p[:1], rar4Files("a", pieces, false)[:1], "part 2 (.part2.rar) is missing"},
		{"a part is cut off", p, [][]byte{five[0], cut(five[1]), five[2]}, "part 2 (.part2.rar) is damaged or cut off"},
		{"another archive in a part's place", p, [][]byte{five[0], single, five[2]}, "part 2 (.part2.rar) is damaged or cut off"},
		{"cut off", []string{"x.rar"}, [][]byte{cut(single)}, "it is damaged or cut off"},
		{"a password", []string{"x.rar"}, [][]byte{locked}, "it is password-protected, and"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := writeParts(t, c.names, c.parts)
			_, _, err := extractIn(t, dir, c.names[len(c.names)-1])
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to say %q", err, c.want)
			}
		})
	}
}

// TestReadRar pins what is read off a file, and that a RAR 5 cut off at any byte
// is noticed: one cut between two blocks looks like a shorter archive.
func TestReadRar(t *testing.T) {
	read := func(b []byte) rarFile {
		dir := writeParts(t, []string{"x.rar"}, [][]byte{b})
		out, err := readRar(filepath.Join(dir, "x.rar"))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	five, four := rar5Files("a", []string{"one", "two"}, nil), rar4Files("a", []string{"one", "two"}, true)
	old := rar4Files("a", []string{"alone"}, false)[0]
	for _, c := range []struct {
		name string
		b    []byte
		want rarFile
	}{
		{"RAR 5, first of two", five[0], rarFile{volume: true, more: true}},
		{"RAR 5, last of two", five[1], rarFile{volume: true}},
		{"RAR 4, first of two", four[0], rarFile{volume: true, more: true}},
		{"RAR 4, last of two", four[1], rarFile{volume: true}},
		{"RAR 4 without an end", old, rarFile{}},
		{"RAR 4 cut in a file", old[:len(old)-1], rarFile{cut: true}},
		{"padding behind the end", append(slices.Clone(five[1]), make([]byte, 9)...), rarFile{volume: true}},
		{"headers encrypted", append([]byte("Rar!\x1a\x07\x01\x00"), rar5Block(4, 0, []byte{0, 0, 15}, nil, nil)...), rarFile{locked: true}},
		{"not a rar", []byte("just some text, long enough"), rarFile{}},
		{"nothing", nil, rarFile{}},
	} {
		if got := read(c.b); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	whole := rar5Files("a.txt", []string{"some content"}, nil)[0]
	for n := 8; n < len(whole); n++ {
		if !read(whole[:n]).cut {
			t.Errorf("cut to %d of %d bytes, it passes for whole", n, len(whole))
		}
	}
}

// TestRarPartNames pins the ways to number parts, part10 being in both of two.
func TestRarPartNames(t *testing.T) {
	for _, c := range []struct {
		there, src string
		i          int
		want       string
	}{
		{"", "a.part3.rar", 0, "a.part1.rar"},
		{"", "a.part3.rar", 9, "a.part10.rar"},
		{"", "a.part03.rar", 0, "a.part01.rar"},
		{"a.part1.rar", "a.part10.rar", 1, "a.part2.rar"},
		{"a.part01.rar", "a.part10.rar", 1, "a.part02.rar"},
		{"", "A.Part1.RAR", 1, "A.Part2.RAR"},
		{"", "a.rar", 0, "a.rar"},
		{"", "a.rar", 1, "a.r00"},
		{"", "a.rar", 100, "a.r99"},
		{"", "a.rar", 101, "a.s00"},
		{"", "A.RAR", 1, "A.R00"},
	} {
		dir := t.TempDir()
		if c.there != "" {
			if err := os.WriteFile(filepath.Join(dir, c.there), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := filepath.Base(rarPartNames(filepath.Join(dir, c.src))(c.i)); got != c.want {
			t.Errorf("part %d of %s (%q there) = %s, want %s", c.i, c.src, c.there, got, c.want)
		}
	}
}

// TestOnePerSet pins what a list of archives leaves out: the other parts of one
// it has, in the same folder.
func TestOnePerSet(t *testing.T) {
	got := OnePerSet([]string{"/d/a.part1.rar", "/d/a.part2.rar", "/d/b.zip", "/e/a.part2.rar", "/d/a.rar", "/d/A.part3.rar"})
	if want := []string{"/d/a.part1.rar", "/d/b.zip", "/e/a.part2.rar", "/d/a.rar"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestJoined pins the reader the parts go through, an empty one among them, and
// that one that has gone is an error and not an early end.
func TestJoined(t *testing.T) {
	dir := writeParts(t, []string{"a", "b", "c"}, [][]byte{[]byte("one "), nil, []byte("two")})
	paths := []string{filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "c")}
	var b strings.Builder
	if _, err := fmt.Fprint(&b, readAll(&joined{paths: paths})); err != nil || b.String() != "one two" {
		t.Errorf("read %q", b.String())
	}
	if got := readAll(&joined{paths: append(paths, filepath.Join(dir, "gone"))}); !strings.Contains(got, "no such file") {
		t.Errorf("read %q, want an error", got)
	}
}

// readAll is everything a reader gives, or its error.
func readAll(r *joined) string {
	var out []byte
	buf := make([]byte, 3)
	for {
		n, err := r.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			if err.Error() == "EOF" {
				return string(out)
			}
			return err.Error()
		}
	}
}

// FuzzReadRar feeds the walk what nobody wrote: it must end, whatever the sizes
// in there claim.
func FuzzReadRar(f *testing.F) {
	for _, b := range append(rar5Files("a", []string{"one", "two"}, []byte{2, 1, 0}), rar4Files("a", []string{"one", "two"}, true)...) {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "x.rar")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := readRar(path); err != nil {
			t.Fatal(err)
		}
	})
}
