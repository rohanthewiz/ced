// =============================================================================
// File: internal/unpack/locked_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package unpack

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The archives in testdata were made by other programs, so that nothing here is
// only ever checked against itself: zipcrypto.zip by Info-ZIP's `zip -P secret`,
// aes128.zip and aes256.zip by bsdtar. All hold the same folder "in":
//
//	a.txt "hello"  deep/ü.txt "deep"  long.txt (deflated)  link -> a.txt
//
// in.7z and in.tar.xz are the same folder, for tools_test.go.

// fixture is a file of testdata.
func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// extractLocked is extract with a password.
func extractLocked(t testing.TB, name string, data []byte, password string) (dir string, res Result, err error) {
	t.Helper()
	dir = t.TempDir()
	src := filepath.Join(dir, name)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = ExtractLocked(src, password, func(base string, _ bool) string { return filepath.Join(dir, base) })
	if list, _ := os.ReadDir(dir); err != nil && len(list) != 1 {
		t.Errorf("%s failed and left %v", name, list)
	}
	return dir, res, err
}

// wantIn fails unless dir holds the folder every fixture holds.
func wantIn(t *testing.T, dir string, res Result) {
	t.Helper()
	want(t, filepath.Join(dir, "in", "a.txt"), "hello\n")
	want(t, filepath.Join(dir, "in", "deep", "ü.txt"), "deep\n")
	want(t, filepath.Join(dir, "in", "long.txt"), strings.Repeat("the same line again\n", 200))
	if to, err := os.Readlink(filepath.Join(dir, "in", "link")); err != nil || to != "a.txt" {
		t.Errorf("the link goes to %q, %v", to, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "in", "a.txt")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("a.txt: %v, %v", info, err)
	}
	if res.Files != 3 || len(res.Skipped) != 0 {
		t.Errorf("result = %+v, want 3 files and nothing skipped", res)
	}
}

// TestExtractLocked: each kind of encryption opens with its password, says so
// when there is none, and tells a wrong one.
func TestExtractLocked(t *testing.T) {
	for _, name := range []string{"zipcrypto.zip", "aes128.zip", "aes256.zip"} {
		data := fixture(t, name)
		dir, res, err := extractLocked(t, name, data, "secret")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		wantIn(t, dir, res)

		if _, _, err := extractLocked(t, name, data, ""); !errors.Is(err, ErrEncrypted) {
			t.Errorf("%s without a password: %v", name, err)
		}
		if _, _, err := extractLocked(t, name, data, "Secret"); !errors.Is(err, ErrPassword) {
			t.Errorf("%s with a wrong one: %v", name, err)
		}
	}
}

// TestExtractLocked_WrongPasswordNeverGetsThrough: the check in front of
// ZipCrypto data lets one wrong password in 256 by. Of a thousand, several do,
// and the content's own sum has to stop them.
func TestExtractLocked_WrongPasswordNeverGetsThrough(t *testing.T) {
	data := fixture(t, "zipcrypto.zip")
	late := 0
	for i := 0; i < 1000; i++ {
		_, _, err := extractLocked(t, "x.zip", data, "wrong"+strings.Repeat("x", i%7)+string(rune('0'+i)))
		if !errors.Is(err, ErrPassword) {
			t.Fatalf("password %d: %v", i, err)
		}
		if err == errNonsense {
			late++
		}
	}
	if late == 0 {
		t.Error("no password got past the first check, so the second was never tried")
	}
}

// TestExtractLocked_DamageIsNoticed: one byte changed in the encrypted data
// fails the extraction, whatever the kind.
func TestExtractLocked_DamageIsNoticed(t *testing.T) {
	for _, name := range []string{"zipcrypto.zip", "aes256.zip"} {
		data := fixture(t, name)
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range zr.File {
			if f.Name == "in/long.txt" {
				at, err := f.DataOffset()
				if err != nil {
					t.Fatal(err)
				}
				data[at+30] ^= 1 // past the salt and the check, short of the HMAC
			}
		}
		if _, _, err := extractLocked(t, name, data, "secret"); !errors.Is(err, ErrPassword) || !strings.Contains(err.Error(), "damaged") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestAESExtra: a field that is cut short, missing or names a key length nobody
// has is refused.
func TestAESExtra(t *testing.T) {
	good := []byte{0x01, 0x99, 7, 0, 2, 0, 'A', 'E', 3, 8, 0}
	other := []byte{0x55, 0x54, 1, 0, 9}
	if n, method, sum, err := aesExtra(append(other, good...)); n != 32 || method != 8 || sum || err != nil {
		t.Errorf("= %d, %d, %v, %v", n, method, sum, err)
	}
	bad := append([]byte(nil), good...)
	bad[8] = 4
	for _, extra := range [][]byte{nil, other, good[:9], bad} {
		if _, _, _, err := aesExtra(extra); err == nil {
			t.Errorf("% x: accepted", extra)
		}
	}
}
