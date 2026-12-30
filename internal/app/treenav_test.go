// =============================================================================
// File: internal/app/treenav_test.go
// Author: Rohan Allison
// =============================================================================

// Tests for the file tree's keyboard layer: focus handoff, arrow
// navigation, expand/collapse, Enter, and that letters are never
// commands. Typing to find a name has its own file (treefilter_test.go).

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// newTreeNavApp builds an App over a small fixed tree:
//
//	adir/inner.txt
//	bdir/           (empty)
//	afile.txt
//	notes.txt
func newTreeNavApp(t *testing.T) *App {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"adir", "bdir"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	for _, f := range []string{"adir/inner.txt", "afile.txt", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("x\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}
	return newTestApp(t, root)
}

// pressTreeKey sends a special key through the full router.
func pressTreeKey(a *App, k tcell.Key) {
	a.handleKey(tcell.NewEventKey(k, 0, tcell.ModNone))
}

func TestTreeFocusToggle(t *testing.T) {
	a := newTreeNavApp(t)
	a.sidebarShown = false

	a.menuFocusTree()
	if !a.treeFocus || !a.sidebarShown {
		t.Fatal("focusing should focus the tree and show the sidebar")
	}
	if a.tree.Selected == nil {
		t.Fatal("focusing should place the cursor somewhere")
	}
	a.menuFocusTree()
	if a.treeFocus {
		t.Fatal("second toggle should hand focus back")
	}
}

func TestTreeFocusSelectsActiveFile(t *testing.T) {
	a := newTreeNavApp(t)
	p := filepath.Join(a.rootDir, "notes.txt")
	a.openFile(p)
	a.menuFocusTree()
	if a.tree.Selected == nil || a.tree.Selected.Path != p {
		t.Fatalf("cursor should start on the edited file, got %+v", a.tree.Selected)
	}
}

func TestTreeArrowNavigation(t *testing.T) {
	a := newTreeNavApp(t)
	a.menuFocusTree()
	rows := a.tree.VisibleNodes()
	// Fixture order: adir, bdir, afile.txt, notes.txt.
	a.tree.Selected = rows[0]

	pressTreeKey(a, tcell.KeyDown)
	if a.tree.Selected != rows[1] {
		t.Fatalf("Down should move to bdir, got %s", a.tree.Selected.Name)
	}
	pressTreeKey(a, tcell.KeyUp)
	pressTreeKey(a, tcell.KeyUp) // clamped at the top
	if a.tree.Selected != rows[0] {
		t.Fatal("Up should clamp at the first row")
	}
}

func TestTreeExpandCollapse(t *testing.T) {
	a := newTreeNavApp(t)
	a.menuFocusTree()
	rows := a.tree.VisibleNodes()
	adir := rows[0]
	a.tree.Selected = adir

	pressTreeKey(a, tcell.KeyRight)
	if !adir.Expanded {
		t.Fatal("Right should expand a collapsed folder")
	}
	pressTreeKey(a, tcell.KeyRight)
	if a.tree.Selected == adir || a.tree.Selected.Name != "inner.txt" {
		t.Fatalf("second Right should step into the folder, got %s", a.tree.Selected.Name)
	}
	pressTreeKey(a, tcell.KeyLeft)
	if a.tree.Selected != adir {
		t.Fatal("Left on a child should jump to its parent")
	}
	pressTreeKey(a, tcell.KeyLeft)
	if adir.Expanded {
		t.Fatal("Left on an expanded folder should collapse it")
	}
}

func TestTreeEnterOpensFile(t *testing.T) {
	a := newTreeNavApp(t)
	a.menuFocusTree()
	var notes = func() (n int) {
		for i, r := range a.tree.VisibleNodes() {
			if r.Name == "notes.txt" {
				return i
			}
		}
		return -1
	}()
	a.tree.Selected = a.tree.VisibleNodes()[notes]

	pressTreeKey(a, tcell.KeyEnter)
	tab := a.activeTabPtr()
	if tab == nil || filepath.Base(tab.Path) != "notes.txt" {
		t.Fatal("Enter should open the selected file")
	}
	if a.treeFocus {
		t.Fatal("opening a file should hand focus to the editor")
	}
}

// TestTreeLettersAreNeverCommands pins that no letter fires a verb in the
// focused tree: n/N/d/r/A used to open New file / New folder / Delete /
// Rename / the marks picker, which made "readme" open a Rename prompt at
// its first keystroke. Each must start a search and open nothing.
func TestTreeLettersAreNeverCommands(t *testing.T) {
	for _, r := range "nNdrA" {
		a := newTreeNavApp(t)
		a.menuFocusTree()
		pressRune(a, r)
		if a.modal != nil {
			t.Fatalf("%q opened a modal", r)
		}
		if a.tree.Filter != string(r) {
			t.Fatalf("%q should start a search, filter = %q", r, a.tree.Filter)
		}
	}
}

func TestTreeFocusedKeysDontEditBuffer(t *testing.T) {
	a := newTreeNavApp(t)
	p := filepath.Join(a.rootDir, "notes.txt")
	a.openFile(p)
	tab := a.activeTabPtr()
	before := tab.Buffer.String()

	a.menuFocusTree()
	for _, r := range "zqy" { // unbound runes: type-to-find misses, never edits
		a.handleKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	pressTreeKey(a, tcell.KeyDown)
	if tab.Buffer.String() != before {
		t.Fatal("tree-focused keys must never reach the buffer")
	}
}

func TestTreeLeaderStillWorksWhileFocused(t *testing.T) {
	a := newTreeNavApp(t)
	a.openFile(filepath.Join(a.rootDir, "notes.txt"))
	a.menuFocusTree()

	pressEsc(a)
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone))
	if a.modal == nil {
		t.Fatal("Esc-j should still open Go to line while the tree is focused")
	}
}

func TestTreeClickFocusesAndSelects(t *testing.T) {
	a := newTreeNavApp(t)
	a.draw() // HitTest maps clicks through the rows the last render stamped
	sx, sy, _, _ := a.sidebarRect()
	// Row 0 of the BODY is the project name; the first child is row 1.
	// (The dock header draws the panel's title above the body now, so
	// the tree's own EXPLORER row is suppressed — see toolheader.go.)
	a.sidebarClick(sx+2, sy+1)
	if !a.treeFocus {
		t.Fatal("clicking a tree row should focus the tree")
	}
	if a.tree.Selected == nil || a.tree.Selected.Name != "adir" {
		t.Fatalf("clicking should move the cursor to the clicked row, got %+v", a.tree.Selected)
	}
}

// TestTreeYieldsToTheFileTheUserWentTo is N-196: with the keyboard in the tree,
// going to a file, or to a place in the open one, by any other door leaves it in
// the editor, so that what is typed next lands in the text.
func TestTreeYieldsToTheFileTheUserWentTo(t *testing.T) {
	root := t.TempDir()
	one, two := filepath.Join(root, "one.txt"), filepath.Join(root, "two.txt")
	for _, p := range []string{one, two} {
		if err := os.WriteFile(p, []byte("first\nsecond\nthird\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, goThere := range map[string]func(a *App){
		"open a file":           func(a *App) { a.openFile(filepath.Join(root, "two.txt")) },
		"open one that is open": func(a *App) { a.openFile(two) },
		"switch tabs":           func(a *App) { a.menuNextTab() },
		"go to line": func(a *App) {
			a.menuGoToLine()
			for _, k := range []*tcell.EventKey{
				tcell.NewEventKey(tcell.KeyRune, '3', tcell.ModNone), tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone),
			} {
				a.handleEvent(k)
			}
		},
		"find": func(a *App) {
			a.openFind()
			for _, r := range "third" {
				a.handleEvent(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
			}
			a.handleEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newTestApp(t, root)
			a.openFile(one)
			if name != "open a file" {
				a.openFile(two)
				a.switchToTab(0)
			}
			a.draw()
			a.focusTree()
			a.draw()
			if !a.treeFocus {
				t.Fatal("setup: the tree lost the keyboard by itself")
			}
			goThere(a)
			a.draw()
			if a.treeFocus {
				t.Error("the tree still has the keyboard")
			}
		})
	}
}

// TestTreeClickOnAFileKeepsTheKeyboard is the exception to it: the click was in
// the tree, so arrows go on from the row, for a file already open too.
func TestTreeClickOnAFileKeepsTheKeyboard(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "one.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	a.draw()
	for range 2 {
		a.sidebarClickNode(a.tree.VisibleNodes()[0])
		a.draw()
		if len(a.tabs) != 1 || !a.treeFocus {
			t.Fatalf("%d tabs, tree focus %v; want the file open and the keyboard in the tree", len(a.tabs), a.treeFocus)
		}
	}
}
