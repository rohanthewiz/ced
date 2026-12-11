// =============================================================================
// File: internal/app/mdselect_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-11
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// mdDrag presses at (x0, y0), drags to (x1, y1) and releases there,
// through handleMouse like a real pointer.
func mdDrag(a *App, x0, y0, x1, y1 int) {
	a.handleMouse(tcell.NewEventMouse(x0, y0, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x1, y1, tcell.Button1, tcell.ModNone))
	a.handleMouse(tcell.NewEventMouse(x1, y1, tcell.ButtonNone, tcell.ModNone))
}

// recordCopies swaps the clipboard seam for a recorder for the test.
func recordCopies(t *testing.T) *string {
	t.Helper()
	var got string
	prev := copilotCopyCode
	copilotCopyCode = func(s string) error { got = s; return nil }
	t.Cleanup(func() { copilotCopyCode = prev })
	return &got
}

// TestMarkdownSelect_DragCopiesRenderedText pins the user's report: a
// drag across the preview selects the RENDERED text (no `**` markers)
// and copies it on release.
func TestMarkdownSelect_DragCopiesRenderedText(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	openMD(t, a, "doc.md", "Some **bold** words here\n\nsecond paragraph\n")
	a.toggleMarkdownView()
	got := recordCopies(t)
	a.draw()

	tab := a.activeTabPtr()
	rows := a.markdownRows(tab)
	if len(rows) < 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	ex, ey, _, _ := a.editorRect()
	// From "Some" on the first row through "second" on the third.
	mdDrag(a, ex+1, ey, ex+1+len("second"), ey+2)

	want := "Some bold words here\n\nsecond"
	if *got != want {
		t.Errorf("copied %q, want %q", *got, want)
	}
	if a.markdownTab() == nil {
		t.Error("the drag left the preview")
	}
	if !a.mdSelLive() {
		t.Error("the selection did not stay up after the release")
	}
}

// TestMarkdownSelect_PaintsTheSelection pins that the selected cells
// wear the selection background on screen.
func TestMarkdownSelect_PaintsTheSelection(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	openMD(t, a, "doc.md", "hello world\n")
	a.toggleMarkdownView()
	recordCopies(t)
	a.draw()

	ex, ey, _, _ := a.editorRect()
	mdDrag(a, ex+1, ey, ex+1+5, ey)
	a.draw()

	_, _, st, _ := a.screen.GetContent(ex+1, ey)
	if _, bg, _ := st.Decompose(); bg != a.theme.Selection {
		t.Errorf("selected cell bg = %v, want the selection colour", bg)
	}
	_, _, st, _ = a.screen.GetContent(ex+1+6, ey)
	if _, bg, _ := st.Decompose(); bg == a.theme.Selection {
		t.Error("a cell past the selection was painted selected")
	}
}

// TestMarkdownSelect_ClickSelectsNothingAndDoubleClickStillEdits pins
// that a plain click copies nothing and the double-click door to the
// source survives the new press handling.
func TestMarkdownSelect_ClickSelectsNothingAndDoubleClickStillEdits(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	openMD(t, a, "doc.md", "# Title\n\nbody\n")
	a.toggleMarkdownView()
	got := recordCopies(t)
	a.draw()

	ex, ey, _, _ := a.editorRect()
	mdDrag(a, ex+2, ey, ex+2, ey)
	if *got != "" || a.mdSelLive() {
		t.Errorf("a plain click selected %q", *got)
	}
	mdDrag(a, ex+2, ey, ex+2, ey)
	if a.markdownTab() != nil {
		t.Error("the double-click no longer leaves the preview")
	}
}

// TestMarkdownSelect_EscAndEditsDropIt pins the selection's lifetime:
// Esc clears it, and an edit to the buffer (new rows) invalidates it.
func TestMarkdownSelect_EscAndEditsDropIt(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	openMD(t, a, "doc.md", "hello world\n")
	a.toggleMarkdownView()
	recordCopies(t)
	a.draw()
	ex, ey, _, _ := a.editorRect()

	mdDrag(a, ex+1, ey, ex+6, ey)
	if !a.mdSelLive() {
		t.Fatal("no selection after a drag")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModNone))
	if a.mdSelLive() {
		t.Error("Esc did not clear the preview selection")
	}

	mdDrag(a, ex+1, ey, ex+6, ey)
	a.activeTabPtr().EditRev++
	if a.mdSelLive() {
		t.Error("a selection survived a change to the rows it indexes")
	}
}

// TestMarkdownSelect_MetaCCopiesTheSelection pins ⌘C: with a live
// preview selection it copies that text, not cmdCopy's file path.
func TestMarkdownSelect_MetaCCopiesTheSelection(t *testing.T) {
	t.Setenv("TERM", "xterm-kitty") // arm the ⌘ layer (metaAccelArmed)
	a := newTestApp(t, t.TempDir())
	openMD(t, a, "doc.md", "hello world\n")
	a.toggleMarkdownView()
	got := recordCopies(t)
	a.draw()
	ex, ey, _, _ := a.editorRect()

	mdDrag(a, ex+1, ey, ex+6, ey)
	*got = ""
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'c', tcell.ModMeta))
	if *got != "hello" {
		t.Errorf("⌘C copied %q, want %q", *got, "hello")
	}
}

// TestMdSelText_TrimsPaddingAndClampsColumns pins the text builder on a
// code slab, whose rows are padded to the block's width.
func TestMdSelText_TrimsPaddingAndClampsColumns(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	openMD(t, a, "doc.md", "```\nab\ncd\n```\n")
	a.toggleMarkdownView()
	a.draw()
	tab := a.activeTabPtr()
	rows := a.markdownRows(tab)

	a.mdSelStart(tab, 0, 0)
	a.mdSel.anchor = diffSelPos{row: 0, col: 0}
	a.mdSel.head = diffSelPos{row: len(rows) - 1, col: 1 << 20}
	got := a.mdSelText()
	if strings.Contains(got, "  \n") || strings.HasSuffix(got, " ") {
		t.Errorf("padding was copied: %q", got)
	}
	if !strings.Contains(got, "ab") || !strings.Contains(got, "cd") {
		t.Errorf("code text missing from %q", got)
	}
}
