// =============================================================================
// File: internal/app/modals_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-04-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// Portions copyright 2026 Cloudmanic, LLC. Original author: Spicer Matthews.
// =============================================================================

// Tests for the secondary-modal logic in modals.go: prompt, confirm, and
// the right-click context menu. We don't render anything; we drive the
// modals directly and assert on the App fields they touch. Mutual
// exclusivity (closeAllModals) is the linchpin so most tests double-check
// no other modal flag is left on.

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/filetree"
)

// TestCloseAllModals_ClearsEverything proves the helper dismisses every
// overlay (menu, modal slot, find bar) and clears the side-state (drag,
// auto-scroll dir, menu hover). Per-modal state needs no clearing any
// more — it lives on the struct and dies with the slot.
func TestCloseAllModals_ClearsEverything(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.menuOpen = true
	a.modal = &contextModal{node: a.tree.Root, items: []contextItem{{label: "x"}}}
	a.hoveredMenuRow = 3
	a.findOpen = true
	a.findField = newTextField("q")
	a.dragMode = "editor"
	a.autoScrollDir = 1

	a.closeAllModals()

	if a.menuOpen || a.modal != nil {
		t.Fatal("expected menu and modal slot cleared")
	}
	if a.findOpen || a.findField.String() != "" {
		t.Fatal("find bar state not cleared")
	}
	if a.hoveredMenuRow != -1 {
		t.Fatalf("hoveredMenuRow not cleared: %d", a.hoveredMenuRow)
	}
	if a.dragMode != "" {
		t.Fatalf("dragMode not cleared: %q", a.dragMode)
	}
	if a.autoScrollDir != 0 {
		t.Fatalf("autoScrollDir not reset: %d", a.autoScrollDir)
	}
}

// TestAnyModalOpen returns true for any one flag and false for none.
func TestAnyModalOpen(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if a.anyModalOpen() {
		t.Fatal("none open")
	}
	a.menuOpen = true
	if !a.anyModalOpen() {
		t.Fatal("expected true with menu open")
	}
	a.menuOpen = false
	a.modal = &promptModal{}
	if !a.anyModalOpen() {
		t.Fatal("expected true with prompt open")
	}
	a.modal = nil
	a.modal = &confirmModal{}
	if !a.anyModalOpen() {
		t.Fatal("expected true with confirm open")
	}
	a.modal = nil
	a.modal = &contextModal{}
	if !a.anyModalOpen() {
		t.Fatal("expected true with context open")
	}
}

// TestOpenPrompt_Submit runs the callback with a trimmed value and closes
// the modal.
func TestOpenPrompt_Submit(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	got := ""
	a.openPrompt("Title", "Hint", "  hello  ", func(_ *App, v string) { got = v })
	if promptOf(a) == nil {
		t.Fatal("openPrompt should set promptOpen")
	}
	if promptOf(a).field.cursor != len([]rune("  hello  ")) {
		t.Fatalf("cursor at end of initial: got %d", promptOf(a).field.cursor)
	}
	promptOf(a).submit(a)
	if got != "hello" {
		t.Fatalf("callback got %q, want trimmed 'hello'", got)
	}
	if promptOf(a) != nil {
		t.Fatal("promptSubmit should close the modal")
	}
}

// TestPromptSubmit_EmptyIsNoop keeps the modal open and skips the callback.
func TestPromptSubmit_EmptyIsNoop(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := false
	a.openPrompt("T", "H", "   ", func(*App, string) { called = true })
	promptOf(a).submit(a)
	if called {
		t.Fatal("empty submit should not run callback")
	}
	if promptOf(a) == nil {
		t.Fatal("empty submit should keep modal open")
	}
}

// TestPromptCancel skips the callback.
func TestPromptCancel(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := false
	a.openPrompt("T", "H", "x", func(*App, string) { called = true })
	a.closeModal()
	if called {
		t.Fatal("cancel should not run callback")
	}
	if promptOf(a) != nil {
		t.Fatal("cancel should close")
	}
}

// TestKeysAfterCloseDontReachModal guards against double-submits from
// stale events: once the modal is closed, further keystrokes route to
// the editor, never to the departed modal — the structural replacement
// for the old "noop when closed" guards inside each handler.
func TestKeysAfterCloseDontReachModal(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := 0
	a.openPrompt("T", "H", "x", func(*App, string) { called++ })
	promptOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if called != 1 {
		t.Fatalf("submit should fire once, got %d", called)
	}
	// The modal is gone; another Enter must not re-fire the callback.
	a.handleKey(keyEv(tcell.KeyEnter, 0))
	if called != 1 {
		t.Fatalf("stale Enter re-fired the callback: %d", called)
	}
}

// keyEv builds a synthetic tcell key event for tests.
func keyEv(k tcell.Key, r rune) *tcell.EventKey {
	return tcell.NewEventKey(k, r, tcell.ModNone)
}

// TestHandlePromptKey_Editing exercises every editing branch of the prompt
// keyboard handler.
func TestHandlePromptKey_Editing(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openPrompt("T", "H", "", nil)

	// Insert "abc".
	for _, r := range "abc" {
		promptOf(a).handleKey(a, keyEv(tcell.KeyRune, r))
	}
	if string(promptOf(a).field.value) != "abc" || promptOf(a).field.cursor != 3 {
		t.Fatalf("after insert: %q cur=%d", string(promptOf(a).field.value), promptOf(a).field.cursor)
	}

	// Control-rune is ignored.
	promptOf(a).handleKey(a, keyEv(tcell.KeyRune, 0x01))
	if string(promptOf(a).field.value) != "abc" {
		t.Fatalf("control rune should be ignored: %q", string(promptOf(a).field.value))
	}

	// Home / End.
	promptOf(a).handleKey(a, keyEv(tcell.KeyHome, 0))
	if promptOf(a).field.cursor != 0 {
		t.Fatalf("Home: got %d", promptOf(a).field.cursor)
	}
	promptOf(a).handleKey(a, keyEv(tcell.KeyEnd, 0))
	if promptOf(a).field.cursor != 3 {
		t.Fatalf("End: got %d", promptOf(a).field.cursor)
	}

	// Left / Right.
	promptOf(a).handleKey(a, keyEv(tcell.KeyLeft, 0))
	if promptOf(a).field.cursor != 2 {
		t.Fatalf("Left: got %d", promptOf(a).field.cursor)
	}
	promptOf(a).handleKey(a, keyEv(tcell.KeyRight, 0))
	if promptOf(a).field.cursor != 3 {
		t.Fatalf("Right: got %d", promptOf(a).field.cursor)
	}
	// Right past end is clamped.
	promptOf(a).handleKey(a, keyEv(tcell.KeyRight, 0))
	if promptOf(a).field.cursor != 3 {
		t.Fatalf("Right past end: got %d", promptOf(a).field.cursor)
	}
	// Left past start is clamped.
	promptOf(a).field.cursor = 0
	promptOf(a).handleKey(a, keyEv(tcell.KeyLeft, 0))
	if promptOf(a).field.cursor != 0 {
		t.Fatalf("Left past start: got %d", promptOf(a).field.cursor)
	}

	// Backspace: cursor between 'a' and 'b' → removes 'a'.
	promptOf(a).field.cursor = 1
	promptOf(a).handleKey(a, keyEv(tcell.KeyBackspace, 0))
	if string(promptOf(a).field.value) != "bc" || promptOf(a).field.cursor != 0 {
		t.Fatalf("Backspace: %q cur=%d", string(promptOf(a).field.value), promptOf(a).field.cursor)
	}
	// Backspace at column 0 is a no-op.
	promptOf(a).handleKey(a, keyEv(tcell.KeyBackspace2, 0))
	if string(promptOf(a).field.value) != "bc" {
		t.Fatalf("Backspace at 0 should be no-op: %q", string(promptOf(a).field.value))
	}

	// Delete forward: removes 'b' at cursor=0.
	promptOf(a).handleKey(a, keyEv(tcell.KeyDelete, 0))
	if string(promptOf(a).field.value) != "c" {
		t.Fatalf("Delete: %q", string(promptOf(a).field.value))
	}
	// Delete at end is no-op.
	promptOf(a).field.cursor = 1
	promptOf(a).handleKey(a, keyEv(tcell.KeyDelete, 0))
	if string(promptOf(a).field.value) != "c" {
		t.Fatalf("Delete at end should be no-op: %q", string(promptOf(a).field.value))
	}
}

// TestHandlePromptKey_Esc cancels the modal.
func TestHandlePromptKey_Esc(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := false
	a.openPrompt("T", "H", "x", func(*App, string) { called = true })
	promptOf(a).handleKey(a, keyEv(tcell.KeyEsc, 0))
	if promptOf(a) != nil {
		t.Fatal("Esc should close")
	}
	if called {
		t.Fatal("Esc should not run callback")
	}
}

// TestHandlePromptKey_Enter submits.
func TestHandlePromptKey_Enter(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	got := ""
	a.openPrompt("T", "H", "ok", func(_ *App, v string) { got = v })
	promptOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if got != "ok" {
		t.Fatalf("Enter callback: got %q", got)
	}
}

// TestOpenConfirm_DefaultsToNo lands on the safe button so accidental
// Enter never does anything destructive.
func TestOpenConfirm_DefaultsToNo(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openConfirm("Delete", "Sure?", func(*App) {})
	if confirmOf(a) == nil {
		t.Fatal("confirm should open")
	}
	if confirmOf(a).hover != 0 {
		t.Fatalf("default focus should be No (0); got %d", confirmOf(a).hover)
	}
}

// TestConfirmYes runs the callback.
func TestConfirmYes(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := false
	a.openConfirm("T", "M", func(*App) { called = true })
	confirmOf(a).yes(a)
	if !called {
		t.Fatal("confirmYes should run callback")
	}
	if confirmOf(a) != nil {
		t.Fatal("confirmYes should close")
	}
}

// TestConfirmCancel skips the callback.
func TestConfirmCancel(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := false
	a.openConfirm("T", "M", func(*App) { called = true })
	confirmOf(a).cancel(a)
	if called {
		t.Fatal("cancel should skip callback")
	}
}

// TestHandleConfirmKey_AllBranches walks Tab, Left, Right, Enter, Esc.
func TestHandleConfirmKey_AllBranches(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := false
	a.openConfirm("T", "M", func(*App) { called = true })

	// Tab cycles 0 ↔ 1.
	confirmOf(a).handleKey(a, keyEv(tcell.KeyTab, 0))
	if confirmOf(a).hover != 1 {
		t.Fatalf("Tab: got %d, want 1", confirmOf(a).hover)
	}
	confirmOf(a).handleKey(a, keyEv(tcell.KeyTab, 0))
	if confirmOf(a).hover != 0 {
		t.Fatalf("Tab back: got %d", confirmOf(a).hover)
	}

	// Left snaps to No (0).
	confirmOf(a).hover = 1
	confirmOf(a).handleKey(a, keyEv(tcell.KeyLeft, 0))
	if confirmOf(a).hover != 0 {
		t.Fatalf("Left: got %d", confirmOf(a).hover)
	}

	// Right snaps to Yes (1).
	confirmOf(a).handleKey(a, keyEv(tcell.KeyRight, 0))
	if confirmOf(a).hover != 1 {
		t.Fatalf("Right: got %d", confirmOf(a).hover)
	}

	// Enter on Yes runs the callback.
	confirmOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if !called {
		t.Fatal("Enter on Yes should fire callback")
	}

	// Re-open and verify Enter on No cancels.
	called = false
	a.openConfirm("T", "M", func(*App) { called = true })
	confirmOf(a).hover = 0
	confirmOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if called {
		t.Fatal("Enter on No should cancel without firing callback")
	}

	// Esc cancels.
	a.openConfirm("T", "M", func(*App) {})
	confirmOf(a).handleKey(a, keyEv(tcell.KeyEsc, 0))
	if confirmOf(a) != nil {
		t.Fatal("Esc should close confirm")
	}
}

// TestOpenTreeContext_Folder offers New File + Rename + Delete plus the
// two clipboard rows.
func TestOpenTreeContext_Folder(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "child")
	if err := mkdir(sub); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	// Find the child node in the tree.
	var node *filetree.Node
	for _, c := range a.tree.Root.Children {
		if c.Name == "child" {
			node = c
			break
		}
	}
	if node == nil {
		t.Fatal("child node not in tree")
	}
	a.openTreeContext(node, 5, 5)
	if contextOf(a) == nil {
		t.Fatal("context should open")
	}
	// "" is a split row between two runs (N-108).
	wantLabels := []string{"New File", "New Folder", "Find all in folder…", "Find files in folder…", "", "Rename", "Move to Trash", "Delete", "", "Copy", "Copy to…", "Move to…", "Paste", "Move here", "Zip", "",
		"Copy name", "Copy rel path", "Copy abs path", "", "Select", "Add to favorites…", "New tab group…", "", "Open in $EDITOR",
		fileManagerLabel(), "Open in terminal", "Shell command…", "Refresh"}
	if len(contextOf(a).items) != len(wantLabels) {
		t.Fatalf("folder context should have %d items, got %d", len(wantLabels), len(contextOf(a).items))
	}
	for i, w := range wantLabels {
		if contextOf(a).items[i].label != w {
			t.Fatalf("item %d label: got %q, want %q", i, contextOf(a).items[i].label, w)
		}
	}
}

// TestOpenTreeContext_File offers Rename + Delete plus the two clipboard
// rows. New File / New Folder are folder-only.
func TestOpenTreeContext_File(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := writeFile(target, "x"); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	var node *filetree.Node
	for _, c := range a.tree.Root.Children {
		if c.Name == "f.txt" {
			node = c
			break
		}
	}
	if node == nil {
		t.Fatal("file node not in tree")
	}
	a.openTreeContext(node, 5, 5)
	// "" is a split row between two runs (N-108).
	wantLabels := []string{"Rename", "Move to Trash", "Delete", "", "Copy", "Copy to…", "Move to…", "Paste", "Move here", "Zip", "", "Copy name", "Copy rel path", "Copy abs path", "",
		"Soft Wrap", "", "Select", "", "Open in $EDITOR", fileManagerLabel(), "Open in terminal", "Shell command…", "Refresh"}
	if len(contextOf(a).items) != len(wantLabels) {
		t.Fatalf("file context should have %d items, got %d", len(wantLabels), len(contextOf(a).items))
	}
	for i, w := range wantLabels {
		if contextOf(a).items[i].label != w {
			t.Fatalf("item %d label: got %q, want %q", i, contextOf(a).items[i].label, w)
		}
	}
}

// TestOpenTreeContext_Root offers the two create rows, Copy to… (a root
// copy can land outside the project, unlike a clipboard Copy) and the
// clipboard rows — Rename / Delete on the project root would be a footgun.
func TestOpenTreeContext_Root(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openTreeContext(a.tree.Root, 5, 5)
	// "" is a split row between two runs (N-108); the root has no
	// change-the-entry run, so its split is trimmed with it.
	wantLabels := []string{"New File", "New Folder", "Find all in project…", "Find file in project…", "", "Copy to…", "Paste", "Move here", "Zip", "", "Copy name", "Copy rel path", "Copy abs path", "",
		"Add to favorites…", "", "Open in $EDITOR", fileManagerLabel(), "Open in terminal", "Shell command…", "Refresh"}
	if len(contextOf(a).items) != len(wantLabels) {
		t.Fatalf("root context should have %d items, got %d", len(wantLabels), len(contextOf(a).items))
	}
	for i, w := range wantLabels {
		if contextOf(a).items[i].label != w {
			t.Fatalf("item %d label: got %q, want %q", i, contextOf(a).items[i].label, w)
		}
	}
}

// TestTreeContext_SplitRowsAreInert is N-108 on the tree's own chassis:
// Down walks over a split row, a click on one keeps the popup up, and the
// first real row is never a split (so the initial hover is a row).
func TestTreeContext_SplitRowsAreInert(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(filepath.Join(dir, "f.txt"), "x"); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	var node *filetree.Node
	for _, c := range a.tree.Root.Children {
		if c.Name == "f.txt" {
			node = c
		}
	}
	a.openTreeContext(node, 5, 5)
	m := contextOf(a)
	if m.items[0].split {
		t.Fatal("the popup opens with a split under the initial hover")
	}
	split := -1
	for i, it := range m.items {
		if it.split {
			split = i
			break
		}
	}
	if split < 1 {
		t.Fatalf("no split row in %d items", len(m.items))
	}
	m.hover = split - 1
	m.handleKey(a, keyEvent(tcell.KeyDown, 0))
	if m.hover != split+1 {
		t.Errorf("Down from %d landed on %d, want %d (past the split)", split-1, m.hover, split+1)
	}
	m.hover = split
	m.activate(a)
	if contextOf(a) != m {
		t.Error("activating a split row closed the menu")
	}
}

// TestPlaceContext_FlipsLeftAndUp tests that the popup flips when it would
// otherwise overflow the window edges, and clamps at 0.
func TestPlaceContext_FlipsLeftAndUp(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.width, a.height = 30, 20

	// Click far to the right → expect cx to flip left so the popup ends
	// near the click x.
	cx, cy := a.placeContext(28, 5, 3)
	if cx >= 28 {
		t.Fatalf("expected flip left when near right edge: cx=%d", cx)
	}
	if cy != 5 {
		t.Fatalf("y unchanged at top half: cy=%d", cy)
	}

	// Click near the bottom → expect cy to flip up.
	cx, cy = a.placeContext(5, 19, 5)
	if cy >= 19 {
		t.Fatalf("expected flip up when near bottom: cy=%d", cy)
	}
	_ = cx

	// Click out at -10,-10 → expect clamp to (0,0).
	cx, cy = a.placeContext(-10, -10, 3)
	if cx != 0 || cy != 0 {
		t.Fatalf("expected clamp (0,0); got (%d,%d)", cx, cy)
	}
}

// TestContextActivate runs the highlighted item's action against the node
// the menu was opened for, and closes all modals first.
func TestContextActivate(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := 0
	var seenNode *filetree.Node
	a.modal = &contextModal{}
	contextOf(a).node = a.tree.Root
	contextOf(a).items = []contextItem{
		{label: "x", action: func(_ *App, n *filetree.Node) {
			called++
			seenNode = n
		}},
	}
	contextOf(a).hover = 0
	contextOf(a).activate(a)
	if called != 1 {
		t.Fatalf("expected action to fire once, got %d", called)
	}
	if seenNode != a.tree.Root {
		t.Fatal("action did not receive the contextNode")
	}
	if contextOf(a) != nil {
		t.Fatal("contextActivate should close modals")
	}
}

// TestContextActivate_OutOfRangeIsNoop guards against stale hover
// indexes: activating with hover outside the item list must not fire
// any action or panic.
func TestContextActivate_OutOfRangeIsNoop(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := 0
	m := &contextModal{
		node:  a.tree.Root,
		items: []contextItem{{label: "x", action: func(*App, *filetree.Node) { called++ }}},
	}
	a.modal = m
	m.hover = 5
	m.activate(a) // no panic, no state change
	m.hover = -1
	m.activate(a)
	if called != 0 {
		t.Fatalf("out-of-range activate fired the action %d times", called)
	}
}

// TestRuneLen counts the cells a text takes on screen.
func TestRuneLen(t *testing.T) {
	cases := map[string]int{
		"":      0,
		"abc":   3,
		"héllo": 5, // five runes of one cell each, six bytes
		"日本":    4, // two runes, drawn two cells wide
	}
	for s, want := range cases {
		if got := runeLen(s); got != want {
			t.Errorf("runeLen(%q) = %d, want %d", s, got, want)
		}
	}
}

// TestTrimSpace strips ASCII whitespace from both ends.
func TestTrimSpace(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"   ":         "",
		"abc":         "abc",
		"  abc  ":     "abc",
		"\t\nabc\r\n": "abc",
		"a b c":       "a b c", // interior whitespace untouched
	}
	for in, want := range cases {
		if got := trimSpace(in); got != want {
			t.Errorf("trimSpace(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestPromptModalRect centers the prompt and clamps a tiny window.
func TestPromptModalRect(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	m := &promptModal{}
	x, y, w, h := m.rect(a)
	if w != promptModalWidth || h != promptModalHeight {
		t.Fatalf("size: (%d,%d)", w, h)
	}
	if x != (a.width-w)/2 || y != (a.height-h)/2 {
		t.Fatalf("origin: (%d,%d)", x, y)
	}
	a.width, a.height = 4, 4
	x, y, _, _ = m.rect(a)
	if x != 0 || y != 0 {
		t.Fatalf("clamp: (%d,%d)", x, y)
	}
}

// TestPromptDraw_ClipsALongHint: a hint wider than the box (a deep
// folder path, several chords) stops at the border with an ellipsis
// instead of painting across the frame.
func TestPromptDraw_ClipsALongHint(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openPrompt("T", strings.Repeat("h", 200), "", nil)
	m := promptOf(a)
	m.draw(a)
	mx, my, mw, _ := m.rect(a)
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	cells, w, _ := scr.GetContents()
	if r := cells[(my+3)*w+mx+mw-1].Runes; len(r) == 0 || r[0] == 'h' {
		t.Fatalf("hint overwrote the right border: %q", r)
	}
	if r := cells[(my+3)*w+mx+mw-3].Runes; len(r) == 0 || r[0] != '…' {
		t.Fatalf("last hint cell = %q, want the ellipsis", r)
	}
	if r := cells[(my+3)*w+mx+mw+1].Runes; len(r) != 0 && r[0] == 'h' {
		t.Fatal("hint painted outside the modal")
	}
}

// TestPromptTab_CompletesAndAnEditClearsTheNote pins the generic Tab
// hook: the completer's value replaces the field (caret to the end), its
// note is kept through that replacement, and the next real edit drops
// the note — candidates for a value that moved on would be wrong.
func TestPromptTab_CompletesAndAnEditClearsTheNote(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	asked := ""
	a.openModal(&promptModal{
		title: "T",
		field: newTextField("ab"),
		complete: func(_ *App, v string) (string, string) {
			asked = v
			return v + "cd", "2 matches: abcd  abce"
		},
	})
	m := promptOf(a)

	m.handleKey(a, keyEv(tcell.KeyTab, 0))
	if asked != "ab" || m.field.String() != "abcd" || m.field.cursor != 4 {
		t.Fatalf("after Tab: asked %q, field %q cur=%d", asked, m.field.String(), m.field.cursor)
	}
	if m.completeNote != "2 matches: abcd  abce" {
		t.Fatalf("note = %q, want the completer's note to survive its own Tab", m.completeNote)
	}

	m.handleKey(a, keyEv(tcell.KeyRune, 'e'))
	if m.completeNote != "" {
		t.Fatalf("an edit should drop the note, got %q", m.completeNote)
	}
	// Caret motion is not an edit: a fresh note survives it.
	m.completeNote = "kept"
	m.handleKey(a, keyEv(tcell.KeyLeft, 0))
	if m.completeNote != "kept" {
		t.Fatal("caret motion dropped the note")
	}
}

// TestPromptTab_InertWithoutACompleter: every other prompt is exactly
// what it was — Tab neither edits the field nor closes the prompt.
func TestPromptTab_InertWithoutACompleter(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openPrompt("T", "H", "ab", nil)
	promptOf(a).handleKey(a, keyEv(tcell.KeyTab, 0))
	if m := promptOf(a); m == nil || m.field.String() != "ab" {
		t.Fatalf("Tab on a plain prompt changed it: %v", m)
	}
}

// TestPromptDraw_ShowsTheCompleteNote: the note is painted on the blank
// row under the field (row 5), clipped to the field's width.
func TestPromptDraw_ShowsTheCompleteNote(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openModal(&promptModal{title: "T", field: newTextField(""), completeNote: "no match"})
	m := promptOf(a)
	m.draw(a)
	fy, start, end := m.textSpan(a)
	if got := screenRow(t, a, fy+1, start, end-start); !strings.HasPrefix(got, "no match") {
		t.Fatalf("row under the field = %q, want the note", got)
	}
}

// TestConfirmModalRect centers the confirm modal and clamps a tiny window.
func TestConfirmModalRect(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	m := &confirmModal{}
	x, y, w, h := m.rect(a)
	if w != confirmModalWidth || h != confirmModalHeight {
		t.Fatalf("size: (%d,%d)", w, h)
	}
	_ = x
	_ = y
	a.width, a.height = 4, 4
	x, y, _, _ = m.rect(a)
	if x != 0 || y != 0 {
		t.Fatalf("clamp: (%d,%d)", x, y)
	}
}

// TestContextRect returns origin + width + count-derived height.
func TestContextRect(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	m := &contextModal{x: 10, y: 5, items: []contextItem{{label: "a"}, {label: "b"}}}
	x, y, w, h := m.rect(a)
	if x != 10 || y != 5 || w != contextMenuWidth || h != 4 {
		t.Fatalf("contextRect: (%d,%d,%d,%d)", x, y, w, h)
	}
}

// TestHandlePromptMouse_OutsideCancels closes the prompt when clicked
// outside its rect.
func TestHandlePromptMouse_OutsideCancels(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openPrompt("T", "H", "x", nil)
	promptOf(a).handleMouse(a, 0, 0, tcell.Button1)
	if promptOf(a) != nil {
		t.Fatal("outside click should cancel")
	}
}

// TestHandlePromptMouse_OK clicks the OK button area and submits.
func TestHandlePromptMouse_OK(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	got := ""
	a.openPrompt("T", "H", "ok", func(_ *App, v string) { got = v })
	mx, my, _, _ := promptOf(a).rect(a)
	promptOf(a).handleMouse(a, mx+32, my+6, tcell.Button1)
	if got != "ok" {
		t.Fatalf("OK button: callback got %q", got)
	}
}

// TestHandlePromptMouse_Cancel clicks the Cancel button area.
func TestHandlePromptMouse_Cancel(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := false
	a.openPrompt("T", "H", "ok", func(*App, string) { called = true })
	mx, my, _, _ := promptOf(a).rect(a)
	promptOf(a).handleMouse(a, mx+18, my+6, tcell.Button1)
	if called {
		t.Fatal("cancel button should skip callback")
	}
}

// TestHandlePromptMouse_FieldClickMovesCursor places the cursor at the
// clicked rune.
func TestHandlePromptMouse_FieldClickMovesCursor(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openPrompt("T", "H", "abcdef", nil)
	mx, my, _, _ := promptOf(a).rect(a)
	// Click 2 cells into the field.
	promptOf(a).handleMouse(a, mx+3+2, my+4, tcell.Button1)
	if promptOf(a).field.cursor != 2 {
		t.Fatalf("field click: got %d, want 2", promptOf(a).field.cursor)
	}
}

// TestHandlePromptMouse_NoButton is a no-op for motion events.
func TestHandlePromptMouse_NoButton(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openPrompt("T", "H", "x", nil)
	promptOf(a).handleMouse(a, 0, 0, 0)
	if promptOf(a) == nil {
		t.Fatal("motion event should not close prompt")
	}
}

// TestHandleConfirmMouse_OutsideCancels closes when clicked outside.
func TestHandleConfirmMouse_OutsideCancels(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openConfirm("T", "M", nil)
	confirmOf(a).handleMouse(a, 0, 0, tcell.Button1)
	if confirmOf(a) != nil {
		t.Fatal("outside click should cancel")
	}
}

// TestHandleConfirmMouse_HoverAndClick covers hover (no button) and click
// branches over both buttons.
func TestHandleConfirmMouse_HoverAndClick(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := false
	a.openConfirm("T", "M", func(*App) { called = true })
	mx, my, _, _ := confirmOf(a).rect(a)

	// Hover over Yes (28..38) — sets confirmHover to 1.
	confirmOf(a).handleMouse(a, mx+30, my+5, 0)
	if confirmOf(a).hover != 1 {
		t.Fatalf("hover Yes: got %d", confirmOf(a).hover)
	}
	// Hover back over No (14..22).
	confirmOf(a).handleMouse(a, mx+16, my+5, 0)
	if confirmOf(a).hover != 0 {
		t.Fatalf("hover No: got %d", confirmOf(a).hover)
	}

	// Click Yes — fires callback.
	confirmOf(a).handleMouse(a, mx+30, my+5, tcell.Button1)
	if !called {
		t.Fatal("click Yes should fire callback")
	}

	// Re-open and click No.
	called = false
	a.openConfirm("T", "M", func(*App) { called = true })
	confirmOf(a).handleMouse(a, mx+16, my+5, tcell.Button1)
	if called {
		t.Fatal("click No should not fire callback")
	}
}

// TestHandleContextKey covers Up/Down clamps, Esc cancels, Enter activates.
func TestHandleContextKey(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := 0
	a.modal = &contextModal{}
	contextOf(a).node = a.tree.Root
	contextOf(a).items = []contextItem{
		{label: "one", action: func(*App, *filetree.Node) { called++ }},
		{label: "two", action: func(*App, *filetree.Node) { called += 10 }},
	}
	contextOf(a).hover = 0

	// Up at top — clamp.
	contextOf(a).handleKey(a, keyEv(tcell.KeyUp, 0))
	if contextOf(a).hover != 0 {
		t.Fatalf("Up clamp: got %d", contextOf(a).hover)
	}
	// Down advances.
	contextOf(a).handleKey(a, keyEv(tcell.KeyDown, 0))
	if contextOf(a).hover != 1 {
		t.Fatalf("Down: got %d", contextOf(a).hover)
	}
	// Down at bottom — clamp.
	contextOf(a).handleKey(a, keyEv(tcell.KeyDown, 0))
	if contextOf(a).hover != 1 {
		t.Fatalf("Down clamp: got %d", contextOf(a).hover)
	}
	// Enter activates the second item.
	contextOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if called != 10 {
		t.Fatalf("Enter: called=%d", called)
	}
	// Re-open and Esc.
	a.modal = &contextModal{}
	contextOf(a).handleKey(a, keyEv(tcell.KeyEsc, 0))
	if contextOf(a) != nil {
		t.Fatal("Esc should close")
	}
}

// TestHandleContextMouse_HoverAndClick verifies hover updates and click
// activates; outside click dismisses.
func TestHandleContextMouse_HoverAndClick(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	called := 0
	a.modal = &contextModal{}
	contextOf(a).x, contextOf(a).y = 5, 5
	contextOf(a).node = a.tree.Root
	contextOf(a).items = []contextItem{
		{label: "one", action: func(*App, *filetree.Node) { called++ }},
		{label: "two", action: func(*App, *filetree.Node) { called += 10 }},
	}
	contextOf(a).hover = 0

	// Hover row index 1 (relY=2 inside box at y=5 → screen y=7).
	contextOf(a).handleMouse(a, 7, 7, 0)
	if contextOf(a).hover != 1 {
		t.Fatalf("hover: got %d", contextOf(a).hover)
	}
	// Click row 0. A fresh modal instance needs its own node — state
	// no longer lingers on the App between opens.
	a.modal = &contextModal{x: 5, y: 5, node: a.tree.Root, items: []contextItem{
		{label: "one", action: func(*App, *filetree.Node) { called++ }},
	}}
	contextOf(a).handleMouse(a, 7, 6, tcell.Button1)
	if called == 0 {
		t.Fatal("click on row should activate")
	}

	// Outside click closes. Anchor away from (0,0) so the click point
	// really is outside the popup's rect.
	a.modal = &contextModal{x: 5, y: 5, items: []contextItem{{label: "x"}}}
	contextOf(a).handleMouse(a, 0, 0, tcell.Button1)
	if contextOf(a) != nil {
		t.Fatal("outside click should close")
	}
}

// -- small filesystem helpers used by the context-menu tests above ----------

// mkdir is a thin wrapper around os.Mkdir so the test bodies stay readable.
func mkdir(path string) error { return os.Mkdir(path, 0755) }

// writeFile writes payload to path. Wraps os.WriteFile to keep call sites
// terse.
func writeFile(path, payload string) error {
	return os.WriteFile(path, []byte(payload), 0644)
}

// -----------------------------------------------------------------------------
// Save / Discard / Cancel modal (unsaved-changes prompt)
// -----------------------------------------------------------------------------

// seedDirtyApp opens a tab and immediately marks it dirty so each test
// can drive the close / quit flow without re-typing the same fixture.
func seedDirtyApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "doc.txt")
	if err := os.WriteFile(target, []byte("seed"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.activeTabPtr().InsertString(" edit") // dirty
	return a
}

// TestOpenDirtyClose_DefaultsToSave pins the default: focus lands on
// Save (idx 2) when the modal opens, so Enter saves and never discards.
func TestOpenDirtyClose_DefaultsToSave(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openDirtyClose("T", "M", func(*App) {}, func(*App) {})
	if dirtyOf(a) == nil {
		t.Fatal("modal should open")
	}
	if dirtyOf(a).hover != 2 {
		t.Fatalf("default focus should be Save (2), got %d", dirtyOf(a).hover)
	}
}

// TestRequestCloseTab_EnterSavesAndCloses walks the default end to end:
// a dirty tab's close dialog plus a bare Enter writes the file and closes
// the tab — and Discard never ran.
func TestRequestCloseTab_EnterSavesAndCloses(t *testing.T) {
	a := seedDirtyApp(t)
	target := a.tabs[0].Path

	a.requestCloseTab(0)
	if dirtyOf(a) == nil {
		t.Fatal("dirty close should open the modal")
	}
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))

	if len(a.tabs) != 0 {
		t.Fatalf("tab should be closed after Enter-to-save, have %d tabs", len(a.tabs))
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != " editseed" {
		t.Fatalf("Enter should have saved the buffer; disk has %q", got)
	}
}

// TestRequestCloseTab_DirtySaveClosesTab walks the Save path: opening
// the modal, picking Save should both write the file (dirty flag clears)
// and close the tab.
func TestRequestCloseTab_DirtySaveClosesTab(t *testing.T) {
	a := seedDirtyApp(t)
	target := a.tabs[0].Path

	a.requestCloseTab(0)
	if dirtyOf(a) == nil {
		t.Fatal("dirty close should open the modal")
	}
	dirtyOf(a).hover = 2 // Save
	dirtyOf(a).activate(a)

	if len(a.tabs) != 0 {
		t.Fatalf("Save should also close the tab; %d tabs left", len(a.tabs))
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read after save: %v", err)
	}
	if string(got) != " editseed" {
		t.Fatalf("unexpected file contents after save: %q", got)
	}
}

// TestRequestCloseTab_DirtyDiscardClosesWithoutSaving is the
// counterpart: Discard should drop the tab without touching disk.
func TestRequestCloseTab_DirtyDiscardClosesWithoutSaving(t *testing.T) {
	a := seedDirtyApp(t)
	target := a.tabs[0].Path

	a.requestCloseTab(0)
	dirtyOf(a).hover = 1 // Discard
	dirtyOf(a).activate(a)

	if len(a.tabs) != 0 {
		t.Fatal("Discard should close the tab")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "seed" {
		t.Fatalf("Discard should not touch disk; got %q", got)
	}
}

// TestRequestCloseTab_DirtyCancelKeepsTab proves Cancel leaves
// everything alone — the tab stays open, the buffer stays dirty.
func TestRequestCloseTab_DirtyCancelKeepsTab(t *testing.T) {
	a := seedDirtyApp(t)

	a.requestCloseTab(0)
	dirtyOf(a).hover = 0 // Cancel
	dirtyOf(a).activate(a)

	if len(a.tabs) != 1 {
		t.Fatalf("Cancel should keep the tab; got %d", len(a.tabs))
	}
	if !a.activeTabPtr().Dirty {
		t.Fatal("Cancel should not flip the dirty flag")
	}
	if dirtyOf(a) != nil {
		t.Fatal("Cancel should dismiss the modal")
	}
}

// TestMenuQuit_NoDirtyTabsExitsImmediately keeps the fast path: when
// nothing is dirty, the modal must NOT open and a.quit flips on the
// spot.
func TestMenuQuit_NoDirtyTabsExitsImmediately(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "clean.txt")
	if err := os.WriteFile(target, []byte("seed"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.menuQuit()
	if dirtyOf(a) != nil {
		t.Fatal("clean state should skip the modal")
	}
	if !a.quit {
		t.Fatal("clean menuQuit should set quit")
	}
}

// TestMenuQuit_DirtyOpensModal proves a dirty tab blocks the immediate
// exit and routes through the Save / Discard / Cancel modal.
func TestMenuQuit_DirtyOpensModal(t *testing.T) {
	a := seedDirtyApp(t)
	a.menuQuit()
	if a.quit {
		t.Fatal("dirty quit should not exit until the user picks an action")
	}
	if dirtyOf(a) == nil {
		t.Fatal("dirty quit should open the modal")
	}
}

// TestMenuQuit_DirtySaveSavesAllAndQuits drives the Save path on quit:
// every dirty tab is written and a.quit flips. This is the test that
// would catch a regression where Save quits without writing — losing
// the user's edits.
func TestMenuQuit_DirtySaveSavesAllAndQuits(t *testing.T) {
	a := seedDirtyApp(t)
	target := a.tabs[0].Path

	a.menuQuit()
	dirtyOf(a).hover = 2 // Save
	dirtyOf(a).activate(a)

	if !a.quit {
		t.Fatal("Save in quit modal should set quit")
	}
	got, _ := os.ReadFile(target)
	if string(got) != " editseed" {
		t.Fatalf("Save in quit modal should have written; got %q", got)
	}
}

// TestMenuQuit_DirtyDiscardQuitsWithoutSaving proves Discard skips the
// save and exits anyway.
func TestMenuQuit_DirtyDiscardQuitsWithoutSaving(t *testing.T) {
	a := seedDirtyApp(t)
	target := a.tabs[0].Path

	a.menuQuit()
	dirtyOf(a).hover = 1 // Discard
	dirtyOf(a).activate(a)

	if !a.quit {
		t.Fatal("Discard should still quit")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "seed" {
		t.Fatalf("Discard must not touch disk; got %q", got)
	}
}

// TestHandleDirtyKey_AllBranches walks Left / Right / Tab / Enter / Esc.
// Each branch is small; pinning all of them keeps the navigation
// behaviour stable across refactors.
func TestHandleDirtyKey_AllBranches(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	saveCalled, discardCalled := false, false
	a.openDirtyClose("T", "M",
		func(*App) { saveCalled = true },
		func(*App) { discardCalled = true })

	// Right walks Cancel -> Discard -> Save and stops at Save. Start on
	// Cancel explicitly — the modal opens on Save.
	dirtyOf(a).hover = 0
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyRight, 0))
	if dirtyOf(a).hover != 1 {
		t.Fatalf("Right(0->1) got %d", dirtyOf(a).hover)
	}
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyRight, 0))
	if dirtyOf(a).hover != 2 {
		t.Fatalf("Right(1->2) got %d", dirtyOf(a).hover)
	}
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyRight, 0))
	if dirtyOf(a).hover != 2 {
		t.Fatalf("Right(2->2) should clamp, got %d", dirtyOf(a).hover)
	}

	// Left walks back, also clamps at 0.
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyLeft, 0))
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyLeft, 0))
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyLeft, 0))
	if dirtyOf(a).hover != 0 {
		t.Fatalf("Left should clamp at 0, got %d", dirtyOf(a).hover)
	}

	// Tab cycles all the way around.
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyTab, 0))
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyTab, 0))
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyTab, 0))
	if dirtyOf(a).hover != 0 {
		t.Fatalf("Tab cycle should land back on 0, got %d", dirtyOf(a).hover)
	}

	// Enter on Cancel — runs neither callback.
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if saveCalled || discardCalled {
		t.Fatalf("Enter on Cancel should run neither cb (save=%v discard=%v)",
			saveCalled, discardCalled)
	}

	// Re-open and Enter on Discard.
	a.openDirtyClose("T", "M",
		func(*App) { saveCalled = true },
		func(*App) { discardCalled = true })
	dirtyOf(a).hover = 1
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if !discardCalled {
		t.Fatal("Enter on Discard should fire discard callback")
	}

	// Re-open and Enter on Save.
	saveCalled = false
	a.openDirtyClose("T", "M",
		func(*App) { saveCalled = true },
		func(*App) {})
	dirtyOf(a).hover = 2
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if !saveCalled {
		t.Fatal("Enter on Save should fire save callback")
	}

	// Esc dismisses without firing anything.
	a.openDirtyClose("T", "M", func(*App) { t.Fatal("save fired on Esc") },
		func(*App) { t.Fatal("discard fired on Esc") })
	dirtyOf(a).handleKey(a, keyEv(tcell.KeyEsc, 0))
	if dirtyOf(a) != nil {
		t.Fatal("Esc should close the modal")
	}
}

// TestSaveAllDirty_SavesEveryTab covers the multi-tab quit path: every
// dirty tab is written; a clean tab is left alone.
func TestSaveAllDirty_SavesEveryTab(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte("seed"), 0644); err != nil {
			t.Fatal(err)
		}
		a.openFile(full)
	}
	// Dirty tabs 0 and 2; leave 1 clean.
	a.tabs[0].Buffer.InsertString(a.tabs[0].Cursor, "x")
	a.tabs[0].Dirty = true
	a.tabs[2].Buffer.InsertString(a.tabs[2].Cursor, "y")
	a.tabs[2].Dirty = true

	if !a.saveAllDirty() {
		t.Fatal("expected saveAllDirty to succeed")
	}
	if a.tabs[0].Dirty || a.tabs[2].Dirty {
		t.Fatal("dirty flags should clear after save")
	}
}

// TestDirtyTabCount counts only tabs whose Dirty flag is set.
func TestDirtyTabCount(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	for _, name := range []string{"a.txt", "b.txt"} {
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte("seed"), 0644); err != nil {
			t.Fatal(err)
		}
		a.openFile(full)
	}
	if got := a.dirtyTabCount(); got != 0 {
		t.Fatalf("expected 0 dirty, got %d", got)
	}
	a.tabs[0].Dirty = true
	if got := a.dirtyTabCount(); got != 1 {
		t.Fatalf("expected 1 dirty, got %d", got)
	}
}

// TestDirtyButtonAt_HitsAndMisses pins the geometry helper so the
// click rect math stays in sync with the draw layout: a hit one cell
// into each button resolves to its index, and cells between / past the
// buttons miss.
func TestDirtyButtonAt_HitsAndMisses(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openDirtyClose("Unsaved", "save?", nil, nil)
	m := dirtyOf(a)
	b := m.buttons(a)
	cases := []struct {
		x, y int
		want int
	}{
		{b[0].x + 1, b[0].y, 0},
		{b[1].x + 1, b[1].y, 1},
		{b[2].x + 1, b[2].y, 2},
		{b[0].x - 1, b[0].y, -1},          // left of Cancel
		{b[2].x + b[2].w + 5, b[2].y, -1}, // past Save
		{b[1].x + 1, b[1].y + 1, -1},      // right column, wrong row
	}
	for _, c := range cases {
		if got := m.buttonAt(a, c.x, c.y); got != c.want {
			t.Errorf("(%d,%d): got %d, want %d", c.x, c.y, got, c.want)
		}
	}
}

// TestConfirmModal_MultiLineBody pins the extension that lets a Yes/No
// dialog say more than fits on one line: the modal grows a row per extra
// line, the button row rides down with it instead of being drawn over,
// and the one-line spelling is byte-for-byte the layout it always had.
func TestConfirmModal_MultiLineBody(t *testing.T) {
	a := newTestApp(t, t.TempDir())

	one := &confirmModal{message: "just the one line"}
	_, oneY, _, oneH := one.rect(a)
	if oneH != confirmModalHeight {
		t.Errorf("one-line height = %d, want the historical %d", oneH, confirmModalHeight)
	}
	noOne, yesOne := one.buttons(a)
	if noOne.y != oneY+5 || yesOne.y != oneY+5 {
		t.Errorf("one-line buttons at y=%d/%d, want the historical %d", noOne.y, yesOne.y, oneY+5)
	}

	three := &confirmModal{lines: []string{"a", "b", "c"}}
	_, threeY, _, threeH := three.rect(a)
	if threeH != confirmModalHeight+2 {
		t.Errorf("three-line height = %d, want %d", threeH, confirmModalHeight+2)
	}
	noThree, _ := three.buttons(a)
	if noThree.y != threeY+7 {
		t.Errorf("three-line buttons at y=%d, want %d (clear of the body)", noThree.y, threeY+7)
	}
	// The body rows are 4, 5, 6 relative to the frame; the buttons must
	// start after them or the last line is painted over.
	if noThree.y <= threeY+4+2 {
		t.Errorf("buttons at y=%d overlap the body ending at %d", noThree.y, threeY+6)
	}
}

// TestConfirmModal_BodyAccessor pins which body the drawer reads: lines
// when a caller supplied them, the single message otherwise. One
// accessor is what keeps rect() and draw() from disagreeing about how
// tall the body is.
func TestConfirmModal_BodyAccessor(t *testing.T) {
	msg := &confirmModal{message: "solo"}
	if got := msg.confirmBody(); len(got) != 1 || got[0] != "solo" {
		t.Errorf("message body = %v, want [solo]", got)
	}
	if got := msg.confirmBodyRows(); got != 1 {
		t.Errorf("message body rows = %d, want 1", got)
	}
	multi := &confirmModal{lines: []string{"one", "two"}}
	if got := multi.confirmBody(); len(got) != 2 {
		t.Errorf("lines body = %v, want two rows", got)
	}
	if got := multi.confirmBodyRows(); got != 2 {
		t.Errorf("lines body rows = %d, want 2", got)
	}
	// An empty modal still reserves the row the drawer expects.
	if got := (&confirmModal{}).confirmBodyRows(); got != 1 {
		t.Errorf("empty body rows = %d, want 1", got)
	}
}

// TestContextMenuWidthForLabel_UnmeasuredScreenKeepsTheFloor checks the
// shared rule treats a zero a.width as "not measured yet" rather than
// clamping the popup to zero columns.
func TestContextMenuWidthForLabel_UnmeasuredScreenKeepsTheFloor(t *testing.T) {
	a := &App{}
	if got := a.contextMenuWidthForLabel(3); got != contextMenuWidth {
		t.Fatalf("unmeasured, short: width %d, want %d", got, contextMenuWidth)
	}
	if got := a.contextMenuWidthForLabel(30); got != 36 {
		t.Fatalf("unmeasured, long: width %d, want 36", got)
	}
}

// TestPromptLive_OnEditHearsEditsNotCaretMotion pins the onEdit hook's
// contract: a keystroke that changes the value reports it, one that only
// moves the caret does not, and an Alt chord that fires an extra re-asks
// (the extra can change what the same text means).
func TestPromptLive_OnEditHearsEditsNotCaretMotion(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	var got []string
	a.openPromptExtras("T", "H", "ab", []promptExtra{{
		label: func(*App) string { return "[x]" }, width: 3, key: 'x', run: func(*App) {},
	}}, nil)
	m := promptOf(a)
	m.onEdit = func(_ *App, v string) { got = append(got, v) }

	m.handleKey(a, keyEv(tcell.KeyLeft, 0))
	if len(got) != 0 {
		t.Fatalf("caret motion reported an edit: %q", got)
	}
	m.handleKey(a, keyEv(tcell.KeyRune, 'c'))
	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModAlt))
	if want := []string{"acb", "acb"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("onEdit heard %q, want %q", got, want)
	}
}

// TestPromptLive_OnCancelRunsOnEveryNonSubmitExit: Esc, the Cancel
// button and a click outside all run onCancel; a submit does not (its
// callback owns that exit).
func TestPromptLive_OnCancelRunsOnEveryNonSubmitExit(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	exits := map[string]func(m *promptModal){
		"esc":     func(m *promptModal) { m.handleKey(a, keyEv(tcell.KeyEsc, 0)) },
		"outside": func(m *promptModal) { m.handleMouse(a, 0, 0, tcell.Button1) },
		"cancel": func(m *promptModal) {
			c, _ := m.buttons(a)
			m.handleMouse(a, c.x, c.y, tcell.Button1)
		},
	}
	for name, exit := range exits {
		cancelled := false
		a.openPrompt("T", "H", "x", nil)
		m := promptOf(a)
		m.onCancel = func(*App) { cancelled = true }
		exit(m)
		if !cancelled || promptOf(a) != nil {
			t.Errorf("%s: cancelled=%v open=%v, want the hook run and the prompt closed", name, cancelled, promptOf(a) != nil)
		}
	}
	cancelled := false
	a.openPrompt("T", "H", "x", func(*App, string) {})
	promptOf(a).onCancel = func(*App) { cancelled = true }
	promptOf(a).handleKey(a, keyEv(tcell.KeyEnter, 0))
	if cancelled {
		t.Error("submit ran onCancel")
	}
}

// TestPromptLive_BottomAnchorsOnTheEditor: a bottom prompt keeps its
// centered column but rests on the editor's last row, and its status
// line is drawn under the field.
func TestPromptLive_BottomAnchorsOnTheEditor(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openPrompt("T", "H", "", nil)
	m := promptOf(a)
	cx, _, _, _ := m.rect(a)
	m.bottom = true
	m.status = func(*App) string { return "7 of 9" }
	x, y, _, h := m.rect(a)
	if _, ey, _, eh := a.editorRect(); x != cx || y+h != ey+eh {
		t.Fatalf("bottom prompt at (%d,%d) h %d, want x %d and its last row on %d", x, y, h, cx, ey+eh-1)
	}
	m.draw(a)
	a.screen.Show()
	if !strings.Contains(screenText(a), "7 of 9") {
		t.Fatal("status line not drawn")
	}
}

// TestPromptClear_ButtonAndChordEmptyTheField: a find prompt's × (click)
// and Alt+x both empty the field and report it as an edit; the × is
// drawn only while there is text, and a plain prompt has none.
func TestPromptClear_ButtonAndChordEmptyTheField(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	m := a.openFindPrompt("Find", "H", "abc", nil)
	var heard []string
	m.onEdit = func(_ *App, v string) { heard = append(heard, v) }

	b := m.clearBtnRect(a)
	if b.w == 0 {
		t.Fatal("no × on a find prompt holding text")
	}
	m.draw(a)
	a.screen.Show()
	if got := screenRow(t, a, b.y, b.x, 1); got != "×" {
		t.Errorf("cell under the × rect = %q, want ×", got)
	}
	if _, _, end := m.textSpan(a); end > b.x {
		t.Errorf("text span ends at %d, past the × at %d", end, b.x)
	}

	m.handleMouse(a, b.x, b.y, tcell.Button1)
	if m.field.String() != "" || a.modal != m {
		t.Fatalf("after × click: field %q, prompt open %v; want empty and still open", m.field.String(), a.modal == m)
	}
	if m.clearBtnRect(a).w != 0 {
		t.Error("× still offered on an empty field")
	}

	m.handleKey(a, keyEv(tcell.KeyRune, 'q'))
	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, promptClearKey, tcell.ModAlt))
	if m.field.String() != "" {
		t.Fatalf("after alt+x: field %q, want empty", m.field.String())
	}
	// An empty field is left alone: no second re-ask for nothing.
	m.handleKey(a, tcell.NewEventKey(tcell.KeyRune, promptClearKey, tcell.ModAlt))
	if want := "," + "q" + ","; strings.Join(heard, ",") != want {
		t.Errorf("onEdit heard %q, want [\"\" \"q\" \"\"]", heard)
	}

	a.closeModal()
	a.openPrompt("T", "H", "abc", nil)
	if promptOf(a).clearBtnRect(a).w != 0 {
		t.Error("a plain prompt grew a ×")
	}
}

// TestPromptClickAway_HookAnswersBeforeTheCancel: an outside press asks
// onClickAway first; true means it dismissed the prompt itself (no
// onCancel), false falls through to the ordinary cancel.
func TestPromptClickAway_HookAnswersBeforeTheCancel(t *testing.T) {
	for _, claim := range []bool{true, false} {
		a := newTestApp(t, t.TempDir())
		m := a.openFindPrompt("Find", "H", "abc", nil)
		cancelled, asked := false, false
		m.onCancel = func(*App) { cancelled = true }
		m.onClickAway = func(app *App, x, y int) bool {
			asked = true
			if claim {
				app.closeModal()
			}
			return claim
		}
		m.handleMouse(a, 0, 0, tcell.Button1)
		if !asked || a.modal != nil || cancelled == claim {
			t.Errorf("claim=%v: asked %v, modal %T, cancelled %v", claim, asked, a.modal, cancelled)
		}
	}
}

// treeMenuLabels is every row openTreeContext builds across nodes chosen
// to reach them all — the project root, a ticked folder, a Markdown file
// and an executable — in a repository. Two rows are ticked, for the Copy
// that takes a set.
func treeMenuLabels(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(dir, "notes.md"), "# n\n"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Extract is offered by name, so an empty file will do.
	if err := writeFile(filepath.Join(dir, "old.zip"), ""); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	a.gitIsRepo = true
	byName := map[string]*filetree.Node{}
	for _, c := range a.tree.Root.Children {
		byName[c.Name] = c
	}
	for _, n := range []string{"sub", "notes.md", "run.sh", "old.zip"} {
		if byName[n] == nil {
			t.Fatalf("fixture: %s not in the tree", n)
		}
	}
	if !byName["run.sh"].IsExec {
		t.Fatal("fixture: run.sh is not seen as executable")
	}
	a.tree.SetMark(byName["sub"], true)
	a.tree.SetMark(byName["old.zip"], true)
	var out []string
	for _, n := range []*filetree.Node{a.tree.Root, byName["sub"], byName["notes.md"], byName["run.sh"], byName["old.zip"]} {
		a.openTreeContext(n, 5, 5)
		for _, it := range contextOf(a).items {
			out = append(out, it.label)
		}
		a.closeModal()
	}
	return out
}

// TestREADME_TreeMenuTableListsEveryRow pins README.md's file-tree
// right-click table to openTreeContext, both ways (N-110).
func TestREADME_TreeMenuTableListsEveryRow(t *testing.T) {
	pinRightClickREADME(t, "File tree", treeMenuLabels(t))
}

// TestConfirmModal_LongMessageWraps: a confirmation never hides its own
// ending. The Replace dialog used to read "4 occurrences in 2…" and drop
// the sentence saying files would be written to disk; the whole message
// must be on screen, with the buttons below it.
func TestConfirmModal_LongMessageWraps(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	msg := `"get_(\\w+)" becomes "Got$1" — 4 occurrences in 2 files. 1 file not open in a tab will be written to disk now.`
	m := a.openConfirm("Replace in results", msg, nil)
	body := m.confirmBody()
	if got := strings.Join(body, " "); got != msg {
		t.Fatalf("body reads %q", got)
	}
	m.draw(a)
	_, my, _, mh := m.rect(a)
	for i, ln := range body {
		if runeLen(ln) > confirmModalWidth-4 {
			t.Errorf("row %d is %d cells wide", i, runeLen(ln))
		}
		if row := screenRow(t, a, my+4+i, 0, a.width); !strings.Contains(row, ln) {
			t.Errorf("row %d not painted: %q", i, row)
		}
	}
	if no, _ := m.buttons(a); no.y != my+4+len(body) || no.y >= my+mh-1 {
		t.Errorf("buttons at y=%d with %d body rows in a %d-row dialog at %d", no.y, len(body), mh, my)
	}
}

// TestConfirmModal_RunawayMessageIsCapped: past confirmMaxMessageRows the
// cut is marked, and the button row stays in reach.
func TestConfirmModal_RunawayMessageIsCapped(t *testing.T) {
	m := &confirmModal{message: strings.Repeat("word ", 400)}
	body := m.confirmBody()
	if len(body) != confirmMaxMessageRows || !strings.HasSuffix(body[len(body)-1], "…") {
		t.Fatalf("%d rows, last %q", len(body), body[len(body)-1])
	}
	if n := runeLen(body[len(body)-1]); n > confirmModalWidth-4 {
		t.Errorf("last row is %d cells wide", n)
	}
}
