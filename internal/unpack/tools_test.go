// =============================================================================
// File: internal/unpack/tools_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package unpack

import (
	"archive/tar"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// needTool skips a test on a machine without any of the programs.
func needTool(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := exec.LookPath(name); err == nil {
			return
		}
	}
	t.Skipf("none of %v is installed", names)
}

// fakeTool puts a shell script in the place of every tool. $OUT is a file
// holding data, for the script to write out.
func fakeTool(t *testing.T, data []byte, script string) {
	t.Helper()
	dir := t.TempDir()
	out, bin := filepath.Join(dir, "out"), filepath.Join(dir, "bsdtar")
	if err := os.WriteFile(out, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nOUT='"+out+"'\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := lookPath
	t.Cleanup(func() { lookPath = old })
	lookPath = func(string) (string, error) { return bin, nil }
}

// TestExtract_ByTool: a real .7z and .tar.xz come out as they went in, a name
// with an accent, a link and the permissions included, in a session whose own
// locale has no accents.
func TestExtract_ByTool(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	for name, tools := range map[string][]string{"in.7z": {"bsdtar"}, "in.tar.xz": {"xz", "bsdtar"}} {
		t.Run(name, func(t *testing.T) {
			needTool(t, tools...)
			dir, res, err := extract(t, name, fixture(t, name))
			if err != nil {
				t.Fatal(err)
			}
			wantIn(t, dir, res)
		})
	}
}

// TestExtract_TarXzWithoutXz: a Mac has no xz, only bsdtar.
func TestExtract_TarXzWithoutXz(t *testing.T) {
	needTool(t, "bsdtar")
	old := lookPath
	defer func() { lookPath = old }()
	lookPath = func(name string) (string, error) {
		if name == "xz" {
			return "", exec.ErrNotFound
		}
		return old(name)
	}
	dir, res, err := extract(t, "in.txz", fixture(t, "in.tar.xz"))
	if err != nil {
		t.Fatal(err)
	}
	wantIn(t, dir, res)
}

// rarBytes builds a RAR 4 archive holding one stored file. There is no free
// program that writes one.
func rarBytes(name, body string) []byte {
	block := func(kind byte, flags uint16, rest []byte) []byte {
		h := []byte{kind}
		h = binary.LittleEndian.AppendUint16(h, flags)
		h = binary.LittleEndian.AppendUint16(h, uint16(7+len(rest)))
		h = append(h, rest...)
		return append(binary.LittleEndian.AppendUint16(nil, uint16(crc32.ChecksumIEEE(h))), h...)
	}
	le := binary.LittleEndian
	file := le.AppendUint32(nil, uint32(len(body))) // packed size
	file = le.AppendUint32(file, uint32(len(body)))
	file = append(file, 3) // made on Unix
	file = le.AppendUint32(file, crc32.ChecksumIEEE([]byte(body)))
	file = le.AppendUint32(file, 0x5264_2904) // a DOS date in 2021
	file = append(file, 20, 0x30)             // needs RAR 2.0; stored
	file = le.AppendUint16(file, uint16(len(name)))
	file = le.AppendUint32(file, 0o100644)
	file = append(file, name...)

	out := []byte("Rar!\x1a\x07\x00")
	out = append(out, block(0x73, 0, make([]byte, 6))...)
	out = append(out, block(0x74, 0x8000, file)...)
	out = append(out, body...)
	return append(out, block(0x7b, 0x4000, nil)...)
}

// TestExtract_Rar: a .rar is read by the same road.
func TestExtract_Rar(t *testing.T) {
	needTool(t, "bsdtar")
	dir, _, err := extract(t, "x.rar", rarBytes("a.txt", "from a rar\n"))
	if err != nil {
		t.Fatal(err)
	}
	want(t, filepath.Join(dir, "a.txt"), "from a rar\n")
}

// TestExtract_SingleXz: the one file of an .xz is named after the archive.
func TestExtract_SingleXz(t *testing.T) {
	fakeTool(t, []byte("text"), `[ "$1 $2" = "-dc --" ] && cat "$OUT"`)
	dir, res, err := extract(t, "notes.txt.xz", []byte("whatever"))
	if err != nil || res.Files != 1 {
		t.Fatalf("%+v, %v", res, err)
	}
	want(t, filepath.Join(dir, "notes.txt"), "text")
}

// TestExtract_ToolFailure: a tool that breaks off or fails at the very end has
// failed, in its own words, and leaves nothing. A name that climbs out is
// refused in ours.
func TestExtract_ToolFailure(t *testing.T) {
	good := tarBytes(t, tarItem{h: tar.Header{Name: "a", Typeflag: tar.TypeReg}, body: strings.Repeat("abc", 9000)})
	bad := tarBytes(t, tarItem{h: tar.Header{Name: "../a", Typeflag: tar.TypeReg}, body: "x"})
	for _, c := range []struct {
		name, script, want string
		out                []byte
	}{
		{"breaks off", `head -c 2000 "$OUT"; echo "bsdtar: Damaged 7-Zip archive" >&2; exit 1`, "bsdtar: Damaged 7-Zip archive", good},
		{"fails at the end", `cat "$OUT"; echo "bsdtar: x.7z: bad checksum" >&2; exit 1`, "bsdtar: x.7z: bad checksum", good},
		{"fails silently", `exit 3`, "exit status 3", nil},
		{"climbs out", `cat "$OUT"`, "points outside", bad},
		{"climbs out and goes on", `cat "$OUT"; while :; do cat "$OUT"; done`, "points outside", bad},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeTool(t, c.out, c.script)
			start := time.Now()
			dir, _, err := extract(t, "x.7z", nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to say %q", err, c.want)
			}
			if list, _ := os.ReadDir(dir); len(list) != 1 {
				t.Errorf("left behind: %v", list)
			}
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("took %v: the tool wasn't stopped", took)
			}
		})
	}
}

// TestHeadBuffer_Reason pins what is left of a tool's complaint, in bsdtar's own
// words from real damaged archives.
func TestHeadBuffer_Reason(t *testing.T) {
	for _, c := range []struct{ said, src, want string }{
		{"bsdtar: Error reading archive /d/x.rar: Header CRC error\nbsdtar: more\n", "/d/x.rar", "Error reading archive: Header CRC error"},
		{"bsdtar: Error reading archive -: Truncated input file\n", "-", "Error reading archive: Truncated input file"},
		{"xz: /d/x.xz: File format not recognized\n", "/d/x.xz", "File format not recognized"},
		{"bsdtar: Damaged 7-Zip archive\n", "/d/x.7z", "Damaged 7-Zip archive"},
		{"bsdtar: (null)\n", "/d/x.rar", "the archive is damaged, or of a kind it can't read"},
		{"", "/d/x.rar", "exit status 1"},
	} {
		h := &headBuffer{max: 4096}
		h.Write([]byte(c.said))
		if got := h.reason(c.src, errors.New("exit status 1")); got != c.want {
			t.Errorf("%q: %q, want %q", c.said, got, c.want)
		}
	}
}

// TestExtract_ToolRealFailure: what bsdtar itself says about a damaged file is
// told without the path that the caller names anyway.
func TestExtract_ToolRealFailure(t *testing.T) {
	needTool(t, "bsdtar")
	data := fixture(t, "in.7z")
	dir, _, err := extract(t, "x.7z", data[:len(data)/2])
	if err == nil || !strings.HasPrefix(err.Error(), "bsdtar: ") || strings.Contains(err.Error(), dir) {
		t.Errorf("err = %v", err)
	}
}

// TestExtract_MissingTool: without the program the error names it.
func TestExtract_MissingTool(t *testing.T) {
	old := lookPath
	defer func() { lookPath = old }()
	lookPath = func(string) (string, error) { return "", errors.New("no") }
	for name, want := range map[string]string{"x.rar": "takes bsdtar", "x.tar.xz": "takes xz or bsdtar", "x.xz": "takes xz, which"} {
		if _, _, err := extract(t, name, nil); err == nil || !strings.Contains(strings.ReplaceAll(err.Error(), " (the package libarchive-tools or bsdtar)", ""), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
