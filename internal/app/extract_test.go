// =============================================================================
// File: internal/app/extract_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
