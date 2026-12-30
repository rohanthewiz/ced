// =============================================================================
// File: internal/filetree/drop_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package filetree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// TestRender_DropWashesTheFolder: the folder's row and the rows below it are
// washed and nothing else is, not even a sibling whose name begins the same.
// The text stays as it was.
func TestRender_DropWashesTheFolder(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"docs", "docs2"} {
		if err := os.Mkdir(filepath.Join(root, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "読.md"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	tr, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	docs := tr.Root.Children[0]
	tr.Toggle(docs)
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatal(err)
	}
	defer scr.Fini()
	scr.SetSize(30, 10)
	th := theme.Default()

	// rowBG draws and returns each list row's background, checking that a row
	// is all one colour and that its text did not change.
	rowBG := func(drop string) (bgs [4]tcell.Color) {
		t.Helper()
		var plain [4]string
		for pass, dir := range []string{"", drop} {
			tr.DropDir = dir
			tr.Render(scr, th, 0, 0, 30, 10)
			for i := range bgs {
				text := ""
				for x, w := 0, 0; x < 30; x += max(w, 1) { // 読 owns two cells
					r, _, st, cw := scr.GetContent(x, 1+i)
					w = cw
					text += string(r)
					_, bg, _ := st.Decompose()
					if x > 0 && bg != bgs[i] {
						t.Errorf("row %d changes colour at column %d", i, x)
					}
					bgs[i] = bg
				}
				if pass == 0 {
					plain[i] = text
				} else if text != plain[i] {
					t.Errorf("row %d reads %q, was %q", i, text, plain[i])
				}
			}
		}
		return bgs
	}
	side, wash := th.SidebarBG, dropWash(th)
	// Rows: the project, docs/, 読.md, docs2/.
	if got, want := rowBG(docs.Path), [4]tcell.Color{side, wash, wash, side}; got != want {
		t.Errorf("docs: %v, want %v", got, want)
	}
	if got, want := rowBG(root), [4]tcell.Color{wash, wash, wash, wash}; got != want {
		t.Errorf("project: %v, want %v", got, want)
	}
}

// TestDropWash_VisibleOnEveryBuiltin: the wash stands off the sidebar it is
// painted on, in every built-in theme.
func TestDropWash_VisibleOnEveryBuiltin(t *testing.T) {
	for _, s := range theme.Builtins() {
		th, err := s.Resolve()
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		if c := theme.ContrastRatio(dropWash(th), th.SidebarBG); c < dropWashFloor {
			t.Errorf("%s: wash is %.2f:1 off the sidebar", s.Name, c)
		}
	}
}
