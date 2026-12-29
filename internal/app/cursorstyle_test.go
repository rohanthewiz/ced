// =============================================================================
// File: internal/app/cursorstyle_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/userconfig"
)

// TestResolveCursorStyle pins the two settings, and that a config nobody
// resolved leaves the terminal alone.
func TestResolveCursorStyle(t *testing.T) {
	for mode, want := range map[userconfig.CursorMode]tcell.CursorStyle{
		userconfig.CursorBar:      tcell.CursorStyleBlinkingBar,
		userconfig.CursorTerminal: tcell.CursorStyleDefault,
		"":                        tcell.CursorStyleDefault,
	} {
		if got := resolveCursorStyle(mode); got != want {
			t.Errorf("resolveCursorStyle(%q) = %v, want %v", mode, got, want)
		}
	}
}

// TestApplyCursorStyle_OnTheWire reads what a frame really sends: a bar, a
// block while there are painted carets beside it, and the terminal's own
// shape when the setting says so.
func TestApplyCursorStyle_OnTheWire(t *testing.T) {
	const own, block, bar = "\x1b[0 q", "\x1b[1 q", "\x1b[5 q"
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := writeFile(path, "one\ntwo\n"); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	scr, tty := newCountingScreen(t, 100, 30)
	a.screen = newFrameScreen(scr)
	a.width, a.height = 100, 30
	a.openFile(path)
	frame := func() string {
		tty.take()
		a.draw()
		a.screen.Show()
		return tty.take()
	}

	if out := frame(); !strings.Contains(out, own) || strings.Contains(out, bar) {
		t.Error("with nothing set, the terminal's own cursor should stay")
	}
	a.cursorStyle = resolveCursorStyle(userconfig.CursorBar)
	if out := frame(); !strings.Contains(out, bar) {
		t.Error("the cursor is not a bar")
	}
	tab := a.activeTabPtr()
	if !tab.AddCaretAt(editor.Position{Line: 1}) {
		t.Fatal("no second caret")
	}
	if out := frame(); !strings.Contains(out, block) || strings.Contains(out, bar) {
		t.Error("beside painted carets the cursor should be a block")
	}
}
