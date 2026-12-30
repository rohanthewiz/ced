// =============================================================================
// File: internal/unpack/unpack_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package unpack

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// item is one entry of a test archive. A target makes it a symlink; a name
// ending in "/" a folder.
type item struct {
	name, body, target string
	mode               os.FileMode
	flags              uint16
}

// when dates every test entry; even seconds, the zip format's resolution.
var when = time.Date(2021, 3, 4, 5, 6, 8, 0, time.UTC)

// zipBytes builds a zip of items.
func zipBytes(t testing.TB, items ...item) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, it := range items {
		h := &zip.FileHeader{Name: it.name, Modified: when, Flags: it.flags}
		body := it.body
		switch {
		case it.target != "":
			h.SetMode(os.ModeSymlink | 0o777)
			body = it.target
		case it.mode != 0:
			h.SetMode(it.mode)
		case !strings.HasSuffix(it.name, "/"):
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// tarBytes builds a tar from raw headers; a header's Size is set from body.
func tarBytes(t testing.TB, hs ...tarItem) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, it := range hs {
		h := it.h
		h.Size = int64(len(it.body))
		if h.Mode == 0 && h.Typeflag != tar.TypeXGlobalHeader {
			h.Mode = 0o644
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(it.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// tarItem is one tar entry.
type tarItem struct {
	h    tar.Header
	body string
}

// gz compresses b.
func gz(t testing.TB, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write(b)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// extract writes data as name in a fresh folder and extracts it there,
// placing results at their plain names.
func extract(t testing.TB, name string, data []byte) (dir string, res Result, err error) {
	t.Helper()
	dir = t.TempDir()
	src := filepath.Join(dir, name)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Extract(src, func(base string, _ bool) string { return filepath.Join(dir, base) })
	// Whatever happened, the staging folder is gone.
	if left, _ := filepath.Glob(filepath.Join(dir, ".ced-extract-*")); len(left) != 0 {
		t.Errorf("staging left behind: %v", left)
	}
	return dir, res, err
}

// want fails unless the file at path holds body.
func want(t *testing.T, path, body string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != body {
		t.Errorf("%s = %q, want %q", path, b, body)
	}
}

// TestFormatOf pins which names get an Extract row, and the ones that look
// like archives but aren't offered.
func TestFormatOf(t *testing.T) {
	for name, f := range map[string]Format{
		"a.zip": Zip, "A.ZIP": Zip, "a.tar": Tar, "a.tar.gz": TarGz, "a.tgz": TarGz,
		"a.tar.bz2": TarBz2, "a.tbz2": TarBz2, "log.gz": Gz, "log.bz2": Bz2,
		"/x.zip/readme": None, ".zip": None, "a.docx": None, "a.go": None, "": None,
	} {
		if got := FormatOf(name); got != f {
			t.Errorf("FormatOf(%q) = %v, want %v", name, got, f)
		}
	}
}

// TestExtract_ZipSeveralEntriesGetAFolder: loose files land in a folder named
// after the archive, with their dates and execute bits.
func TestExtract_ZipSeveralEntriesGetAFolder(t *testing.T) {
	dir, res, err := extract(t, "stuff.zip", zipBytes(t,
		item{name: "a.txt", body: "alpha"}, item{name: "bin/run", body: "#!", mode: 0o755}, item{name: "empty/"}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != filepath.Join(dir, "stuff") || res.Files != 2 {
		t.Errorf("result = %+v", res)
	}
	want(t, filepath.Join(res.Path, "a.txt"), "alpha")
	if info, err := os.Stat(filepath.Join(res.Path, "a.txt")); err != nil || !info.ModTime().Equal(when) {
		t.Errorf("date = %v, want %v (%v)", info.ModTime(), when, err)
	}
	if info, err := os.Stat(filepath.Join(res.Path, "bin/run")); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("run lost its execute bit: %v %v", info, err)
	}
	if info, err := os.Stat(filepath.Join(res.Path, "empty")); err != nil || !info.IsDir() {
		t.Errorf("the empty folder is missing: %v", err)
	}
}

// TestExtract_SingleFolderIsNotWrapped: an archive of one folder yields that
// folder, not one inside another. __MACOSX doesn't count as a second entry.
func TestExtract_SingleFolderIsNotWrapped(t *testing.T) {
	dir, res, err := extract(t, "proj-main.zip", zipBytes(t,
		item{name: "proj/"}, item{name: "proj/a.txt", body: "x"}, item{name: "__MACOSX/proj/._a.txt", body: "junk"}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != filepath.Join(dir, "proj") || res.Files != 1 {
		t.Errorf("result = %+v", res)
	}
}

// TestExtract_TarGz covers the tar side: the global header `git archive`
// writes is not an entry, a hard link works, and a repeated name is an
// update whose later version wins.
func TestExtract_TarGz(t *testing.T) {
	data := gz(t, tarBytes(t,
		tarItem{h: tar.Header{Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": "abc"}}},
		tarItem{h: tar.Header{Name: "./p/a.txt", Typeflag: tar.TypeReg}, body: "old"},
		tarItem{h: tar.Header{Name: "p/b.txt", Typeflag: tar.TypeLink, Linkname: "p/a.txt"}},
		tarItem{h: tar.Header{Name: "p/a.txt", Typeflag: tar.TypeReg}, body: "new"},
		tarItem{h: tar.Header{Name: "p/pipe", Typeflag: tar.TypeFifo}}))
	_, res, err := extract(t, "p.tar.gz", data)
	if err != nil {
		t.Fatal(err)
	}
	want(t, filepath.Join(res.Path, "a.txt"), "new")
	want(t, filepath.Join(res.Path, "b.txt"), "old")
	if filepath.Base(res.Path) != "p" || res.Files != 2 || len(res.Skipped) != 1 {
		t.Errorf("result = %+v, want p/ with 2 files and the pipe skipped", res)
	}
}

// TestExtract_SingleGz: a lone .gz becomes the file without the ending.
func TestExtract_SingleGz(t *testing.T) {
	dir, _, err := extract(t, "app.log.gz", gz(t, []byte("line\n")))
	if err != nil {
		t.Fatal(err)
	}
	want(t, filepath.Join(dir, "app.log"), "line\n")
}

// TestExtract_RefusesEscapes is the zip-slip guard, for both containers: the
// archive is refused and nothing is written, inside or out.
func TestExtract_RefusesEscapes(t *testing.T) {
	for name, data := range map[string][]byte{
		"a.zip": zipBytes(t, item{name: "ok.txt", body: "x"}, item{name: "../evil.txt", body: "x"}),
		"b.zip": zipBytes(t, item{name: "d/../../evil.txt", body: "x"}),
		"c.tar": tarBytes(t, tarItem{h: tar.Header{Name: "../evil.txt", Typeflag: tar.TypeReg}, body: "x"}),
		"d.tar": tarBytes(t, tarItem{h: tar.Header{Name: "in", Typeflag: tar.TypeLink, Linkname: "../../secret"}}),
	} {
		dir, _, err := extract(t, name, data)
		if err == nil || !strings.Contains(err.Error(), "outside") {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
		if list, _ := os.ReadDir(dir); len(list) != 1 {
			t.Errorf("%s: folder holds %v, want only the archive", name, list)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.txt")); err == nil {
			t.Fatalf("%s: wrote outside the folder", name)
		}
	}
}

// TestExtract_AbsoluteNameStaysInside: "/etc/x" is taken from the top of the
// extracted folder, as tar does.
func TestExtract_AbsoluteNameStaysInside(t *testing.T) {
	_, res, err := extract(t, "a.tar", tarBytes(t, tarItem{h: tar.Header{Name: "/etc/x", Typeflag: tar.TypeReg}, body: "in"}))
	if err != nil {
		t.Fatal(err)
	}
	want(t, filepath.Join(res.Path, "x"), "in")
}

// TestExtract_Links: a link within the folder is made; one leading out is
// skipped and named; and a file listed beneath a link's name is never
// written through it.
func TestExtract_Links(t *testing.T) {
	outside := t.TempDir()
	_, res, err := extract(t, "l.zip", zipBytes(t,
		item{name: "d/a.txt", body: "a"}, item{name: "d/ok", target: "a.txt"},
		item{name: "d/up", target: "../../../etc/passwd"}, item{name: "d/abs", target: "/etc"},
		item{name: "trap", target: outside}, item{name: "trap/x", body: "escaped"}))
	if err != nil {
		t.Fatal(err)
	}
	want(t, filepath.Join(res.Path, "d/ok"), "a")
	if len(res.Skipped) != 3 {
		t.Errorf("skipped = %v, want d/up, d/abs and trap", res.Skipped)
	}
	if list, _ := os.ReadDir(outside); len(list) != 0 {
		t.Errorf("wrote through a link: %v", list)
	}
}

// TestExtract_FailureLeavesNothing: a damaged archive, an empty one, one with
// a password, one with two same-named entries and an unknown ending each
// fail with nothing left on disk.
func TestExtract_FailureLeavesNothing(t *testing.T) {
	whole := gz(t, tarBytes(t, tarItem{h: tar.Header{Name: "a", Typeflag: tar.TypeReg}, body: strings.Repeat("abc", 9000)}))
	for name, data := range map[string][]byte{
		"cut.tgz":   whole[:len(whole)/2],
		"text.zip":  []byte("not a zip"),
		"empty.zip": zipBytes(t),
		"lock.zip":  zipBytes(t, item{name: "a", body: "x", flags: 0x1}),
		"dup.zip":   zipBytes(t, item{name: "a", body: "1"}, item{name: "a", body: "2"}),
		"x.rar":     []byte("Rar!"),
	} {
		dir, _, err := extract(t, name, data)
		if err == nil {
			t.Errorf("%s: extracted", name)
		}
		if name == "lock.zip" && !errors.Is(err, ErrEncrypted) {
			t.Errorf("lock.zip: err = %v, want ErrEncrypted", err)
		}
		if list, _ := os.ReadDir(dir); len(list) != 1 {
			t.Errorf("%s: folder holds %v, want only the archive", name, list)
		}
	}
}

// TestExtract_NeverReplaces: a file that took the name after place chose it
// is left alone.
func TestExtract_NeverReplaces(t *testing.T) {
	dir := t.TempDir()
	src, taken := filepath.Join(dir, "a.gz"), filepath.Join(dir, "mine")
	for p, b := range map[string][]byte{src: gz(t, []byte("new")), taken: []byte("mine")} {
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Extract(src, func(string, bool) string { return taken }); err == nil {
		t.Error("extracted over an existing file")
	}
	want(t, taken, "mine")
}

// TestDecodeCP437: the table covers every high byte exactly once, so two
// legacy names can't turn into one.
func TestDecodeCP437(t *testing.T) {
	seen := map[rune]bool{}
	for _, r := range cp437 {
		seen[r] = true
	}
	if len(cp437) != 128 || len(seen) != 128 {
		t.Fatalf("table has %d runes, %d distinct; want 128", len(cp437), len(seen))
	}
	if got := decodeCP437("r\x82sum\x82.txt"); got != "résumé.txt" {
		t.Errorf("decoded %q", got)
	}
}

// FuzzExtract throws arbitrary bytes at each container. Whatever they are,
// nothing may be written outside the archive's folder, and nothing but a
// finished result may be left in it.
func FuzzExtract(f *testing.F) {
	f.Add(uint8(0), zipBytes(f, item{name: "a/b", body: "x"}, item{name: "l", target: "a"}))
	f.Add(uint8(0), zipBytes(f, item{name: "../x", body: "x"}))
	f.Add(uint8(1), tarBytes(f, tarItem{h: tar.Header{Name: "a", Typeflag: tar.TypeSymlink, Linkname: ".."}}))
	f.Add(uint8(1), tarBytes(f, tarItem{h: tar.Header{Name: "/a/../b", Typeflag: tar.TypeReg}, body: "x"}))
	f.Add(uint8(2), gz(f, []byte("x")))
	f.Add(uint8(0), fixture(f, "zipcrypto.zip"))
	f.Add(uint8(0), fixture(f, "aes128.zip"))
	names := []string{"in.zip", "in.tar", "in.gz"}
	f.Fuzz(func(t *testing.T, kind uint8, data []byte) {
		outer := t.TempDir()
		dir := filepath.Join(outer, "deep", "er")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		src := filepath.Join(dir, names[int(kind)%len(names)])
		if err := os.WriteFile(src, data, 0o644); err != nil {
			t.Fatal(err)
		}
		// With a password, so that locked entries are read and not refused.
		_, err := ExtractLocked(src, "secret", func(string, bool) string { return filepath.Join(dir, "result") })
		list, _ := os.ReadDir(dir)
		if n := len(list); n > 2 || (err != nil && n != 1) {
			t.Fatalf("err %v, folder holds %v", err, list)
		}
		for _, d := range []string{outer, filepath.Join(outer, "deep")} {
			if list, _ := os.ReadDir(d); len(list) != 1 {
				t.Fatalf("%s holds %v: wrote outside the folder", d, list)
			}
		}
	})
}
