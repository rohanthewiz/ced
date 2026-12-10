// =============================================================================
// File: internal/app/catsopenfile_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-10
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rohanthewiz/ced/internal/cats"
)

// openFileFrame delivers one pane_open_file event the way the stream does:
// through handleCatsEvent, so the name dispatch in catsFrame is exercised
// too, not just the handler.
func openFileFrame(t *testing.T, a *App, ev cats.PaneOpenFileEvent) {
	t.Helper()
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	a.handleCatsEvent(&catsEvent{
		kind:  catsKindFrame,
		frame: cats.Event{Name: cats.EventPaneOpenFile, Data: raw},
	})
}

// seedOpenFileDir writes a file of numbered lines under a fresh root and
// returns the root and the file's absolute path.
func seedOpenFileDir(t *testing.T, rel string, lines int) (root, abs string) {
	t.Helper()
	root = t.TempDir()
	abs = filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := make([]string, lines)
	for i := range body {
		body[i] = "line" + itoa(i+1)
	}
	if err := os.WriteFile(abs, []byte(strings.Join(body, "\n")), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return root, abs
}

// The whole point: a request addressed at OUR pane opens the file and puts
// the cursor on the 1-based line and column cats sent.
func TestCatsOpenFileOpensAtTheLine(t *testing.T) {
	root, abs := seedOpenFileDir(t, "pkg/x.go", 300)
	a := newTestApp(t, root)
	a.cats.self, a.cats.selfOK = 5, true

	openFileFrame(t, a, cats.PaneOpenFileEvent{Pane: 5, Path: abs, Line: 120, Column: 4})

	tab := a.activeTabPtr()
	if tab == nil || !sameRemotePath(tab.Path, abs) {
		t.Fatalf("active tab = %v, want %s", tab, abs)
	}
	if tab.Cursor.Line != 119 || tab.Cursor.Col != 3 {
		t.Fatalf("cursor = %d:%d (0-based), want 119:3", tab.Cursor.Line, tab.Cursor.Col)
	}
	if !strings.Contains(a.statusMsg, "x.go:120") {
		t.Errorf("status = %q; the flash should say what opened and where", a.statusMsg)
	}
}

// A request for another pane's editor is somebody else's. Every ced in the
// session sees every pane_open_file, so this check is what keeps a click
// from opening the file in all of them.
func TestCatsOpenFileIgnoresAnotherPane(t *testing.T) {
	root, abs := seedOpenFileDir(t, "x.go", 10)
	a := newTestApp(t, root)
	a.cats.self, a.cats.selfOK = 5, true

	openFileFrame(t, a, cats.PaneOpenFileEvent{Pane: 9, Path: abs, Line: 3})

	if tab := a.activeTabPtr(); tab != nil {
		t.Fatalf("opened %s for a request addressed at pane 9", tab.Path)
	}
}

// Without a resolved self id there is no way to tell whether a request is
// ours, so nothing acts — the safe reading of "I don't know who I am".
func TestCatsOpenFileNeedsASelf(t *testing.T) {
	root, abs := seedOpenFileDir(t, "x.go", 10)
	a := newTestApp(t, root)

	openFileFrame(t, a, cats.PaneOpenFileEvent{Pane: 0, Path: abs})

	if tab := a.activeTabPtr(); tab != nil {
		t.Fatalf("opened %s with no self id", tab.Path)
	}
}

// A relative path is relative to the editor's root — the one directory
// cats' contract says it means — and a request with no line opens the file
// without moving off wherever it opens.
func TestCatsOpenFileRelativeToRoot(t *testing.T) {
	root, abs := seedOpenFileDir(t, "a/b.go", 10)
	a := newTestApp(t, root)
	a.cats.self, a.cats.selfOK = 2, true

	openFileFrame(t, a, cats.PaneOpenFileEvent{Pane: 2, Path: "a/b.go"})

	tab := a.activeTabPtr()
	if tab == nil || !sameRemotePath(tab.Path, abs) {
		t.Fatalf("active tab = %v, want %s", tab, abs)
	}
	if tab.Cursor.Line != 0 {
		t.Fatalf("cursor on line %d; no line was asked for", tab.Cursor.Line)
	}
}

// A file that cannot be opened leaves the current tab where it was: the
// line belongs to the file that failed, and moving the cursor in the tab
// that happens to be active would be a jump nobody asked for.
func TestCatsOpenFileFailureDoesNotMoveTheCurrentTab(t *testing.T) {
	root, abs := seedOpenFileDir(t, "x.go", 50)
	a := newTestApp(t, root)
	a.cats.self, a.cats.selfOK = 1, true
	a.openFile(abs)

	// A directory is not a file openFile will take.
	openFileFrame(t, a, cats.PaneOpenFileEvent{Pane: 1, Path: root, Line: 40})

	tab := a.activeTabPtr()
	if tab == nil || !sameRemotePath(tab.Path, abs) {
		t.Fatalf("active tab changed to %v", tab)
	}
	if tab.Cursor.Line != 0 {
		t.Fatalf("cursor moved to %d in a tab the request was not for", tab.Cursor.Line)
	}
}

func TestCatsResolveOpenPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	cases := []struct{ in, root, want string }{
		{"/abs/x.go", "/r", "/abs/x.go"},
		{"rel/x.go", "/r", "/r/rel/x.go"},
		{"./x.go", "/r", "/r/x.go"},
		{"~/x.go", "/r", filepath.Join(home, "x.go")},
		{"  /abs/y.go ", "/r", "/abs/y.go"},
		{"", "/r", ""},
	}
	for _, c := range cases {
		if got := catsResolveOpenPath(c.in, c.root); got != c.want {
			t.Errorf("catsResolveOpenPath(%q, %q) = %q, want %q", c.in, c.root, got, c.want)
		}
	}
}
