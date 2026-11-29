// =============================================================================
// File: internal/spell/userdict_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-16
// Copyright: 2026 Rohan Allison. All rights reserved.
// Copied from cats-todo's internal/spell tests (same author). The generic
// AppendWord / Add rules are tested in github.com/rohanthewiz/spell since
// 2026-11-29 (N-146); what is left here is ced's part of them.
// =============================================================================

package spell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAdd_MakesARunTogetherNamePass: an added word is trusted, so it can
// build run-together names at once — "zorbulate" accepted from the picker
// makes "zorbulateid" stop being underlined without a reload.
func TestAdd_MakesARunTogetherNamePass(t *testing.T) {
	d, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if d.CheckIdent("zorbulateid") == nil {
		t.Fatal("the test name is somehow already accepted")
	}
	d.Add("zorbulate")
	if !d.Known("zorbulate") {
		t.Error("Add did not teach the dictionary the word")
	}
	if !d.Trusted("zorbulate") || d.CheckIdent("zorbulateid") != nil {
		t.Error("an added word is not trusted as a compound part")
	}
}

// TestAppendWord_WritesCedsHeader: a dictionary ced creates opens with ced's
// own header (it is meant to be opened by hand, and should say whose it is),
// and Load reads the word back as a trusted one.
func TestAppendWord_WritesCedsHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".ced", "dictionary.txt")
	if err := AppendWord(path, "zorbulate"); err != nil {
		t.Fatalf("AppendWord: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), dictHeader+"zorbulate\n"; got != want {
		t.Errorf("created file =\n%q\nwant\n%q", got, want)
	}
	if !strings.Contains(dictHeader, "ced") {
		t.Error("the header does not say it is ced's dictionary")
	}
	d, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Known("zorbulate") || !d.Trusted("zorbulate") {
		t.Error("the word written to the file is not known and trusted after a reload")
	}
}

// TestAppendWord_RefusalsPassThrough: the shared writer's refusals reach
// ced's caller unchanged — a word with a space would be an entry that never
// matches, and no file is created for it.
func TestAppendWord_RefusalsPassThrough(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dictionary.txt")
	if err := AppendWord(path, "two words"); err == nil {
		t.Error("AppendWord(two words) succeeded, want an error")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a refused word still created the file")
	}
}
