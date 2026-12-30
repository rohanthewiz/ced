// =============================================================================
// File: internal/app/extract_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/unpack"
)

// zippedFixture is copyToFixture with pkg/ zipped by ced's own Zip.
func zippedFixture(t *testing.T) (a *App, root, archive string) {
	t.Helper()
	a, root, _ = copyToFixture(t)
	archive = filepath.Join(root, "pkg.zip")
	if err := createZip(filepath.Join(root, "pkg"), archive); err != nil {
		t.Fatal(err)
	}
	a.workspaceChanged()
	return a, root, archive
}

// TestExtract_RoundTripsZip: what Zip packs, Extract restores, and beside the
// original rather than over it.
func TestExtract_RoundTripsZip(t *testing.T) {
	a, root, archive := zippedFixture(t)
	n, ok := a.tree.Reveal(archive)
	if !ok {
		t.Fatal("pkg.zip not in the tree")
	}
	ctxExtract(a, n)
	a.handleExtractDone(waitForEvent[*extractDoneEvent](t, a))
	if got := readString(t, filepath.Join(root, "pkg copy/deep/x.md")); got != "# x\n" {
		t.Errorf("extracted %q", got)
	}
	readString(t, filepath.Join(root, "pkg/one.go"))
	if a.statusMsg != "Extracted pkg.zip to pkg copy/ (2 files)" {
		t.Errorf("flash = %q", a.statusMsg)
	}
	if _, ok := a.tree.Reveal(filepath.Join(root, "pkg copy")); !ok {
		t.Error("the new folder isn't in the tree")
	}
}

// TestMenuExtract_FindsTheArchive walks the ≡ row's three answers: act on the
// tree's archive, offer the active folder's, or say there are none.
func TestMenuExtract_FindsTheArchive(t *testing.T) {
	a, root, archive := zippedFixture(t)
	a.tree.Selected = nil
	if got := a.extractLabel(); got != "Extract archive…" {
		t.Errorf("label = %q", got)
	}
	a.menuExtract()
	p, ok := a.modal.(*paletteModal)
	if !ok || !strings.HasPrefix(p.title, "Extract an archive in ") {
		t.Fatalf("modal = %T, want the archive picker", a.modal)
	}
	a.closeModal()

	a.setActiveFolder(filepath.Join(root, "pkg"))
	a.menuExtract()
	if a.modal != nil || !strings.Contains(a.statusMsg, "No archives in pkg/") || !strings.Contains(a.statusMsg, ".tar.gz") {
		t.Errorf("flash = %q, modal = %T", a.statusMsg, a.modal)
	}

	if _, ok := a.tree.Reveal(archive); !ok {
		t.Fatal("pkg.zip not in the tree")
	}
	if got := a.extractLabel(); got != "Extract pkg.zip" {
		t.Errorf("label = %q", got)
	}
	a.menuExtract()
	a.handleExtractDone(waitForEvent[*extractDoneEvent](t, a))
	if !strings.HasPrefix(a.statusMsg, "Extracted pkg.zip") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestExtract_BadArchiveSaysWhy: the reason reaches the user, and nothing is
// left beside the archive.
func TestExtract_BadArchiveSaysWhy(t *testing.T) {
	a, root, _ := copyToFixture(t)
	bad := filepath.Join(root, "bad.zip")
	if err := os.WriteFile(bad, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadDir(root)
	a.startExtract([]string{bad})
	a.handleExtractDone(waitForEvent[*extractDoneEvent](t, a))
	if !strings.HasPrefix(a.statusMsg, "Extract failed: bad.zip: ") {
		t.Errorf("flash = %q", a.statusMsg)
	}
	if after, _ := os.ReadDir(root); len(after) != len(before) {
		t.Errorf("folder went from %d to %d entries", len(before), len(after))
	}
}

// TestExtract_RarInPartsIsOne: of an archive in several files the picker lists the
// first, and ticking all of them extracts it once. One that isn't there is named.
func TestExtract_RarInPartsIsOne(t *testing.T) {
	a, root, _ := copyToFixture(t)
	dir := filepath.Join(root, "parts")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// The start of a RAR 4 that says it is one of several, and stops: part 2 is
	// needed, which the last block says.
	part := "Rar!\x1a\x07\x00" + "\x00\x00\x73\x01\x00\x0d\x00\x00\x00\x00\x00\x00\x00" + "\x00\x00\x7b\x01\x00\x07\x00"
	var paths []string
	for _, name := range []string{"x.part1.rar", "x.part3.rar"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(part), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if got := archivesIn(paths); len(got) != 1 || got[0] != paths[0] {
		t.Errorf("archives = %v, want the first part", got)
	}
	a.setActiveFolder(dir)
	a.tree.Selected = nil
	a.menuExtract()
	p, ok := a.modal.(*paletteModal)
	if !ok || len(p.items) != 1 || p.items[0].label != "x.part1.rar" {
		t.Fatalf("modal = %T %+v, want a picker with the first part", a.modal, p)
	}
	a.closeModal()
	a.startExtract(paths[:1])
	a.handleExtractDone(waitForEvent[*extractDoneEvent](t, a))
	if want := "Extract failed: x.part1.rar: part 2 (.part2.rar) is missing"; a.statusMsg != want {
		t.Errorf("flash = %q, want %q", a.statusMsg, want)
	}
}

// lockedZips puts n archives into root that open with "secret" and hold a folder
// "in" each.
func lockedZips(t *testing.T, root string, n int) (paths []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "unpack", "testdata", "zipcrypto.zip"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		p := filepath.Join(root, fmt.Sprintf("locked%d.zip", i+1))
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

// TestExtract_AsksForThePassword: a locked archive brings up a prompt that
// doesn't show what is typed, comes back after a wrong one, and extracts with
// the right one. A second archive has its turn after that.
func TestExtract_AsksForThePassword(t *testing.T) {
	a, root, _ := copyToFixture(t)
	a.startExtract(lockedZips(t, root, 2))
	a.handleExtractDone(waitForEvent[*extractDoneEvent](t, a))

	answer := func(title, hint, password string) {
		t.Helper()
		p, ok := a.modal.(*promptModal)
		if !ok || p.title != title || p.hint != hint {
			t.Fatalf("modal = %T %+v, want %q / %q", a.modal, a.modal, title, hint)
		}
		for _, r := range password {
			pressRune(a, r)
		}
		a.draw()
		a.screen.Show()
		if text := screenText(a); strings.Contains(text, password) || !strings.Contains(text, strings.Repeat("*", len(password))) {
			t.Errorf("the password shows, or no stars do:\n%s", text)
		}
		pressKey(a, tcell.KeyEnter)
		a.handleExtractDone(waitForEvent[*extractDoneEvent](t, a))
	}
	if a.statusMsg != "locked1.zip wasn't extracted" {
		t.Errorf("flash behind the first prompt = %q", a.statusMsg)
	}
	// A space at the end is part of a password, so this is a wrong one.
	answer("Password for locked1.zip", "it is password-protected", "secret ")
	answer("Password for locked1.zip", "wrong password", "secret")
	if a.statusMsg != "Extracted locked1.zip to in/ (3 files)" {
		t.Errorf("flash = %q", a.statusMsg)
	}
	readString(t, filepath.Join(root, "in", "a.txt"))
	answer("Password for locked2.zip", "it is password-protected", "secret")
	if a.modal != nil || !strings.HasPrefix(a.statusMsg, "Extracted locked2.zip to in copy/") {
		t.Errorf("flash = %q, modal %T", a.statusMsg, a.modal)
	}
}

// TestExtract_PasswordPromptStaysAway: with a dialog open the prompt doesn't
// come up over it; the receipt says what each archive needs.
func TestExtract_PasswordPromptStaysAway(t *testing.T) {
	a, root, _ := copyToFixture(t)
	paths := lockedZips(t, root, 2)
	a.startExtract(paths[:1])
	e := waitForEvent[*extractDoneEvent](t, a)
	e.waiting = []extracted{{src: paths[1], err: unpack.ErrEncrypted}}
	a.openPrompt("Mine", "", "typed", nil)
	mine := a.modal
	a.handleExtractDone(e)
	if a.modal != mine {
		t.Errorf("the dialog was replaced by %T", a.modal)
	}
	want := "Extract failed: locked1.zip: it is password-protected; locked2.zip: it is password-protected"
	if a.statusMsg != want {
		t.Errorf("flash = %q, want %q", a.statusMsg, want)
	}
}

// TestExtractReceipt pins the wording of a mixed run.
func TestExtractReceipt(t *testing.T) {
	got := extractReceipt([]extracted{
		{src: "/x/a.zip", res: unpack.Result{Path: "/x/a", Skipped: []string{"l"}}},
		{src: "/x/b.gz", res: unpack.Result{Path: "/x/b"}},
		{src: "/x/c.zip", err: errors.New("bad")},
	})
	want := "Extracted 2 archives; left out l (links leading outside, or devices); Extract failed: c.zip: bad"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
