// =============================================================================
// File: internal/app/lspinlay_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-09-21
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/lsp"
)

// hintAt builds one hint on line 0.
func hintAt(char int, label string, kind int) lsp.InlayHint {
	return lsp.InlayHint{Pos: lsp.Position{Line: 0, Character: char}, Label: label, Kind: kind}
}

// TestInlayNote_RestatesTheAnchor pins the one piece of real logic: a
// hint moved to the end of the line is given back the thing it was
// written against — the variable for a type, the argument for a
// parameter name — in source order.
func TestInlayNote_RestatesTheAnchor(t *testing.T) {
	line := []rune("total := compute(cfg, 3, g(a, b))")
	got := inlayNote(line, []lsp.InlayHint{
		hintAt(25, "inner:", lsp.InlayParameter), // before g(a, b)
		hintAt(5, ": int", lsp.InlayType),        // after `total`
		hintAt(22, "level:", lsp.InlayParameter), // before 3
	})
	want := "total: int · level: 3 · inner: g(a, b)"
	if got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
}

// TestInlayNote_EdgeCases pins the fallbacks: an unknown kind keeps its
// label as written, a long argument is cut, and a repeated remark is
// said once.
func TestInlayNote_EdgeCases(t *testing.T) {
	if got := inlayNote([]rune("}"), []lsp.InlayHint{hintAt(1, "fn main", 0)}); got != "fn main" {
		t.Errorf("unknown kind = %q", got)
	}
	long := []rune("f(aVeryLongArgumentExpressionIndeed)")
	got := inlayNote(long, []lsp.InlayHint{hintAt(2, "x:", lsp.InlayParameter)})
	if r := []rune(got); len(r) != len("x: ")+inlayArgMaxRunes || r[len(r)-1] != '…' {
		t.Errorf("long argument = %q, want it cut at %d runes", got, inlayArgMaxRunes)
	}
	// gopls sends the type bare, rust-analyzer with its own colon; both
	// must read the same.
	if got := inlayNote([]rune("x := f()"), []lsp.InlayHint{hintAt(1, "float64", lsp.InlayType)}); got != "x: float64" {
		t.Errorf("bare type label = %q", got)
	}
	// `for _, v := range` — the discarded half says nothing worth a note.
	blank := inlayNote([]rune("for _, v := range xs {"), []lsp.InlayHint{
		hintAt(5, "int", lsp.InlayType), hintAt(8, "string", lsp.InlayType)})
	if blank != "v: string" {
		t.Errorf("blank identifier = %q, want it skipped", blank)
	}
	dup := inlayNote([]rune("f(1, 1)"), []lsp.InlayHint{
		hintAt(2, "n:", lsp.InlayParameter), hintAt(5, "n:", lsp.InlayParameter)})
	if dup != "n: 1" {
		t.Errorf("duplicate remarks = %q, want one", dup)
	}
}

// TestInlayNote_KeywordArgumentLabelsTakeNoSpace pins basedpyright's
// spelling: its parameter labels end in `=` (a keyword argument), and
// Python writes those against the value. The labels are the ones the
// real server sent for this line (2026-10-28, basedpyright 1.40.2); the
// `name:` form beside them keeps its space.
func TestInlayNote_KeywordArgumentLabelsTakeNoSpace(t *testing.T) {
	line := []rune(`x = greet("hi", 3)`)
	got := inlayNote(line, []lsp.InlayHint{
		hintAt(1, ": LiteralString", lsp.InlayType),
		hintAt(10, "name=", lsp.InlayParameter),
		hintAt(16, "times=", lsp.InlayParameter),
	})
	if want := `x: LiteralString · name="hi" · times=3`; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	if got := inlayParamPart("level:", "3"); got != "level: 3" {
		t.Errorf("colon label = %q, want %q", got, "level: 3")
	}
	// No argument to restate (the hint sat at the end of the line) leaves
	// the label alone either way.
	if got := inlayParamPart("name=", ""); got != "name=" {
		t.Errorf("bare keyword label = %q, want %q", got, "name=")
	}
}

// newInlayTestApp opens the Go fixture with hints enabled and the
// document in sync, which is the state the dispatch tail waits for.
func newInlayTestApp(t *testing.T) (*App, *fakeLSPConn, string) {
	t.Helper()
	a, fake, goPath := newLSPTestApp(t)
	a.inlayEnabled = true
	a.openFile(goPath)
	return a, fake, goPath
}

// TestInlay_AsksOncePerRevision pins the refresh policy: one request when
// the tab is in sync, none on the events that follow, and none at all
// while an edit is still waiting on the sync debounce.
func TestInlay_AsksOncePerRevision(t *testing.T) {
	a, fake, _ := newInlayTestApp(t)
	fake.inlay = []lsp.InlayHint{{Pos: lsp.Position{Line: 2, Character: 9}, Label: "fn main", Kind: 0}}

	a.inlayAfterEvent()
	a.inlayAfterEvent()
	tab := a.activeTabPtr()
	pumpAppEvents(t, a, func() bool { return tab.LiveLineNotes() != nil })
	if fake.inlayAsked() != 1 {
		t.Errorf("requests = %d, want 1 per revision", fake.inlayAsked())
	}
	if got := fake.lastInlayRange(); got != wholeDocumentRange(tab) {
		t.Errorf("asked for %+v, want the whole document and no more", got)
	}
	if tab.LiveLineNotes()[2] != "fn main" {
		t.Errorf("notes = %v", tab.LiveLineNotes())
	}

	tab.InsertRune('x') // unsynced: the server has not seen this text
	a.inlayAfterEvent()
	if fake.inlayAsked() != 1 {
		t.Error("an unsynced buffer must not be asked about")
	}
	a.lspFlushChange(tab)
	a.inlayAfterEvent()
	pumpAppEvents(t, a, func() bool { return fake.inlayAsked() == 2 })
}

// TestInlay_OffMeansNoRequestsAndNoNotes pins the toggle at both ends.
func TestInlay_OffMeansNoRequestsAndNoNotes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, fake, _ := newInlayTestApp(t)
	tab := a.activeTabPtr()
	tab.SetLineNotes(map[int]string{0: "x: int"})

	a.setInlayHints(false)
	if tab.LiveLineNotes() != nil {
		t.Error("turning hints off should clear them now")
	}
	a.inlayAfterEvent()
	if fake.inlayAsked() != 0 {
		t.Error("no requests while off")
	}
	if a.inlayHintsToggleLabel() != "Show inlay hints" {
		t.Errorf("label = %q", a.inlayHintsToggleLabel())
	}
}

// TestHandleLSPInlay_Guards pins the two drops: an answer for a buffer
// that moved installs nothing, and a server that answers with an error
// is not asked again.
func TestHandleLSPInlay_Guards(t *testing.T) {
	a, fake, goPath := newInlayTestApp(t)
	tab := a.activeTabPtr()

	a.handleLSPInlay(&lspInlayEvent{path: goPath, rev: tab.EditRev - 1,
		hints: []lsp.InlayHint{hintAt(0, "x", 0)}})
	if tab.LiveLineNotes() != nil {
		t.Error("a stale answer must not install")
	}

	a.handleLSPInlay(&lspInlayEvent{path: goPath, rev: tab.EditRev, err: &lsp.ServerError{Code: -32601, Message: "method not found"}})
	a.inlayAfterEvent()
	if fake.inlayAsked() != 0 {
		t.Error("a server that refused the method must not be asked again")
	}
}

// TestInlay_ATemporaryErrorIsNotTheEnd pins N-188's second half: a server
// that answers "content modified" while it loads is not asked again on every
// event, but is once it reports that the work is done.
func TestInlay_ATemporaryErrorIsNotTheEnd(t *testing.T) {
	a, fake, goPath := newInlayTestApp(t)
	tab := a.activeTabPtr()
	loading := &lsp.ServerError{Code: -32801, Message: "content modified"}
	fake.setInlayErr(loading)
	a.inlayAfterEvent()
	pumpAppEvents(t, a, func() bool { return fake.inlayAsked() == 1 })
	a.handleLSPInlay(&lspInlayEvent{path: goPath, rev: tab.EditRev, err: loading})
	a.inlayAfterEvent()
	if n := fake.inlayAsked(); n != 1 {
		t.Fatalf("requests = %d after a temporary error, want still 1", n)
	}

	fake.setInlayErr(nil)
	a.handleLSPServerNote(progressNote("1", lsp.ProgressBegin, "Indexing", "", -1))
	a.handleLSPServerNote(progressNote("1", lsp.ProgressEnd, "", "", -1))
	a.inlayAfterEvent()
	pumpAppEvents(t, a, func() bool { return fake.inlayAsked() == 2 })
}

// TestWholeDocumentRange_EndsInsideTheDocument pins N-188's first half:
// rust-analyzer refuses a request whose range names a line past the last,
// and counts the end in UTF-16 units like every other position.
func TestWholeDocumentRange_EndsInsideTheDocument(t *testing.T) {
	for _, c := range []struct {
		text string
		want lsp.Position
	}{
		{"a\nb\n", lsp.Position{Line: 2}},
		{"a\nb = 😀", lsp.Position{Line: 1, Character: 6}},
		{"", lsp.Position{}},
	} {
		path := filepath.Join(t.TempDir(), "x.rs")
		if err := os.WriteFile(path, []byte(c.text), 0o644); err != nil {
			t.Fatal(err)
		}
		tab, err := editor.NewTab(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := wholeDocumentRange(tab); got.Start != (lsp.Position{}) || got.End != c.want {
			t.Errorf("%q: range = %+v, want an end of %+v", c.text, got, c.want)
		}
	}
}

// TestInlay_ReasksWhenTheServerFinishesLoading pins the cold-start fix: a
// loading server's empty answer is not its real one.
func TestInlay_ReasksWhenTheServerFinishesLoading(t *testing.T) {
	a, fake, _ := newInlayTestApp(t)
	a.inlayAfterEvent()
	pumpAppEvents(t, a, func() bool { return fake.inlayAsked() == 1 })

	a.handleLSPServerNote(progressNote("1", lsp.ProgressBegin, "Loading", "", -1))
	a.handleLSPServerNote(progressNote("1", lsp.ProgressEnd, "", "", -1))
	a.inlayAfterEvent()
	pumpAppEvents(t, a, func() bool { return fake.inlayAsked() == 2 })
}

// TestInlay_EndToEndWithRealGopls is the one test here that trusts
// nothing: gopls ships with every hint OFF, so a note only appears if the
// initializationOptions in the registry name settings gopls really has.
// A typo there fails silently everywhere except in this test.
func TestInlay_EndToEndWithRealGopls(t *testing.T) {
	if _, err := exec.LookPath(lspGoServerID); err != nil {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module e2e\n\ngo 1.21\n"), 0644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "main.go")
	code := "package main\n\nfunc scale(n int, by float64) float64 { return float64(n) * by }\n\nfunc main() {\n\ttotal := scale(3, 1.5)\n\t_ = total\n}\n"
	if err := os.WriteFile(src, []byte(code), 0644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp(t, dir)
	a.lsp.dead = false
	useRealLSPBinaries(t)
	a.inlayEnabled = true
	t.Cleanup(a.lspShutdown)
	a.openFile(src)
	tab := a.activeTabPtr()

	deadline := time.Now().Add(60 * time.Second)
	for tab.LiveLineNotes()[5] == "" {
		if time.Now().After(deadline) {
			t.Fatalf("no inlay note on line 6 within 60s; notes = %v", tab.LiveLineNotes())
		}
		if !a.screen.HasPendingEvent() {
			time.Sleep(5 * time.Millisecond)
			// The dispatch tail is what asks; with no events arriving it
			// has to be run by hand, as the real loop's next event would.
			a.inlayAfterEvent()
			continue
		}
		a.handleEvent(a.screen.PollEvent())
	}
	note := tab.LiveLineNotes()[5]
	for _, want := range []string{"total: float64", "n: 3", "by: 1.5"} {
		if !strings.Contains(note, want) {
			t.Errorf("note = %q, want it to contain %q", note, want)
		}
	}
}

// TestInlayNote_ReturnTypeAfterParenReadsAsAnArrow pins N-102: a type
// hint anchored just past `)` is a return type with no subject word, so
// TypeScript's `: string` must read `-> string`, not `: string`. The line
// is the one typescript-language-server 5.3.0 was seen hinting on
// (2026-10-28), anchored at its `)`; labels that already carry an arrow
// (basedpyright, clangd) pass through, and an ordinary `x: T` hint is
// untouched. (rust-analyzer's chaining hints also sit after a `)`, at the
// end of a call; `-> T` reads as "this evaluates to T" there, which is
// at least as true as the subjectless `: T` they showed before.)
func TestInlayNote_ReturnTypeAfterParenReadsAsAnArrow(t *testing.T) {
	line := []rune("function greet(name: string, times: number) {")
	if got := inlayNote(line, []lsp.InlayHint{hintAt(43, ": string", lsp.InlayType)}); got != "-> string" {
		t.Errorf("ts return hint = %q, want %q", got, "-> string")
	}
	// A space between `)` and the anchor still counts.
	if got := inlayNote([]rune("const f = (a) => a"), []lsp.InlayHint{hintAt(14, ": number", lsp.InlayType)}); got != "-> number" {
		t.Errorf("spaced return hint = %q", got)
	}
	py := []rune("def f(x):")
	if got := inlayNote(py, []lsp.InlayHint{hintAt(8, "-> Any", lsp.InlayType)}); got != "-> Any" {
		t.Errorf("arrow label = %q, want it passed through", got)
	}
	if got := inlayNote([]rune("x := f()"), []lsp.InlayHint{hintAt(1, ": int", lsp.InlayType)}); got != "x: int" {
		t.Errorf("subject hint = %q, want it untouched", got)
	}
}

// TestInlayAfterCloseParen covers the anchor test on its own, including
// the edges a stale hint can name (past the end, column 0).
func TestInlayAfterCloseParen(t *testing.T) {
	r := []rune("f(a)  {")
	cases := []struct {
		col  int
		want bool
	}{{4, true}, {6, true}, {3, false}, {0, false}, {7, false}, {99, false}}
	for _, tc := range cases {
		if got := inlayAfterCloseParen(r, tc.col); got != tc.want {
			t.Errorf("col %d = %v, want %v", tc.col, got, tc.want)
		}
	}
}

// TestInlay_BothPanes: the file beside has its hints asked for as well, once per
// revision, and a server that says it is ready again is asked for both.
func TestInlay_BothPanes(t *testing.T) {
	a, fake, _ := newInlayTestApp(t)
	paneResize(a, 140)
	other := filepath.Join(a.rootDir, "b.go")
	writeFileT(t, other, "package main\n")
	a.splitEditor()
	a.openFile(other)
	want := func(n int, when string) {
		t.Helper()
		a.inlayAfterEvent()
		a.inlayAfterEvent()
		deadline := time.Now().Add(testWait)
		for fake.inlayAsked() < n && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if got := fake.inlayAsked(); got != n {
			t.Fatalf("%s: %d requests, want %d", when, got, n)
		}
	}
	want(2, "two files shown")
	a.inlayReask()
	want(4, "asked afresh")
	a.closeSplit()
	a.inlayReask()
	want(5, "one file shown")
}
