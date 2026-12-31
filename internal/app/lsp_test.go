// =============================================================================
// File: internal/app/lsp_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-09
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/lsp"
	"github.com/rohanthewiz/ced/internal/theme"
)

// fakeLSPConn records every notification the app sends and returns
// canned answers for the requests, so the whole integration is
// testable without a server process.
type fakeLSPConn struct {
	mu     sync.Mutex
	calls  []string // "didOpen:path:v", "didChange:path:v", "didSave:path", "didClose:path"
	closed bool

	defLocs []lsp.Location
	// locLocs answers Locations (implementation / typeDefinition), and
	// locMethod records which of them reached the wire.
	locLocs   []lsp.Location
	locErr    error
	locMethod string
	// inlay answers InlayHints; inlayCalls counts the requests.
	inlay      []lsp.InlayHint
	inlayErr   error
	inlayCalls int
	inlayRng   lsp.Range // the range of the last request
	// pullDiags answers PullDiagnostics; pullCalls counts the asks.
	pullDiags []lsp.Diagnostic
	pullCalls int
	// hlUses answers DocumentHighlights.
	hlUses []lsp.DocumentHighlight
	hlErr  error
	// callLocs answers IncomingCalls.
	callLocs []lsp.Location
	callErr  error
	defErr   error
	refLocs  []lsp.Location
	refErr   error
	hoverRes *lsp.Hover
	hoverErr error
	// hoverPos records the position the last hover was asked about, and
	// hoverCalls counts the requests. The dwell tooltip (hoverdwell.go)
	// makes its whole claim about WHICH position reaches the wire — the
	// pointer's, not the caret's — so the request has to be inspectable
	// and not merely its answer.
	hoverPos   lsp.Position
	hoverCalls int
	sigRes     *lsp.Signature
	sigErr     error
	symbols    []lsp.Symbol
	// wsSymbols answers workspace/symbol; wsQuery records the query.
	wsSymbols []lsp.WorkspaceSymbol
	wsErr     error
	wsQuery   string
	symErr    error
	// renameEdit is what textDocument/rename answers with. renameName
	// records the last name asked for, so a test can prove the value that
	// reached the wire is the one the prompt collected.
	renameEdit *lsp.WorkspaceEdit
	renameErr  error
	renameName string
	// actions is what textDocument/codeAction answers with; actionDiags
	// and actionRange record what the request carried, so a test can prove
	// the range and the echoed diagnostics that reached the wire are the
	// ones the editor meant to send.
	actions     []lsp.CodeAction
	actionErr   error
	actionRange lsp.Range
	actionDiags []lsp.Diagnostic
	// execCmd / execArgs record the last workspace/executeCommand.
	execCmd  string
	execArgs []json.RawMessage
	execErr  error
	// The completion set (completion.go). compTriggers and compResolves
	// stand in for the two capabilities the real client reads off the
	// initialize response; compCtx/compPos record what the last request
	// carried.
	compItems      []lsp.CompletionItem
	compIncomplete bool
	compErr        error
	compTriggers   []string
	compResolves   bool
	compCtx        lsp.CompletionContext
	compPos        lsp.Position
	resolveItem    *lsp.CompletionItem
	resolveErr     error
	resolveRaw     json.RawMessage
}

func (f *fakeLSPConn) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

// callLog returns a copy of the recorded calls (mutex-guarded because
// Definition/HoverAt run on request goroutines).
func (f *fakeLSPConn) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeLSPConn) DidOpen(path, _ string, version int, _ string) error {
	f.record(fmt.Sprintf("didOpen:%s:%d", filepath.Base(path), version))
	return nil
}

func (f *fakeLSPConn) DidChange(path string, version int, _ string) error {
	f.record(fmt.Sprintf("didChange:%s:%d", filepath.Base(path), version))
	return nil
}

func (f *fakeLSPConn) DidSave(path string) error {
	f.record("didSave:" + filepath.Base(path))
	return nil
}

func (f *fakeLSPConn) DidClose(path string) error {
	f.record("didClose:" + filepath.Base(path))
	return nil
}

// DidChangeWatchedFiles records one "watched:" entry per change, as
// "watched:<kind>:<base name>" with kind 1 created, 2 changed, 3 deleted.
func (f *fakeLSPConn) DidChangeWatchedFiles(changes []lsp.FileEvent) error {
	for _, c := range changes {
		f.record(fmt.Sprintf("watched:%d:%s", c.Type, filepath.Base(c.URI)))
	}
	return nil
}

func (f *fakeLSPConn) Definition(string, lsp.Position) ([]lsp.Location, error) {
	return f.defLocs, f.defErr
}

func (f *fakeLSPConn) Locations(method, path string, _ lsp.Position) ([]lsp.Location, error) {
	f.mu.Lock()
	f.locMethod = method
	f.mu.Unlock()
	f.record("locations:" + method + ":" + filepath.Base(path))
	return f.locLocs, f.locErr
}

func (f *fakeLSPConn) DocumentHighlights(path string, _ lsp.Position) ([]lsp.DocumentHighlight, error) {
	f.record("documentHighlight:" + filepath.Base(path))
	return f.hlUses, f.hlErr
}

func (f *fakeLSPConn) InlayHints(_ string, rng lsp.Range) ([]lsp.InlayHint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inlayCalls++
	f.inlayRng = rng
	return f.inlay, f.inlayErr
}

// setInlayErr changes the answer to later hint requests; an earlier one may
// still be reading it on its goroutine.
func (f *fakeLSPConn) setInlayErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inlayErr = err
}

// lastInlayRange is the range the last hint request asked for.
func (f *fakeLSPConn) lastInlayRange() lsp.Range {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inlayRng
}

// inlayAsked reports how many hint requests reached the fake.
func (f *fakeLSPConn) inlayAsked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inlayCalls
}

func (f *fakeLSPConn) IncomingCalls(path string, _ lsp.Position) ([]lsp.Location, error) {
	f.record("incomingCalls:" + filepath.Base(path))
	return f.callLocs, f.callErr
}

func (f *fakeLSPConn) References(path string, _ lsp.Position, includeDecl bool) ([]lsp.Location, error) {
	f.record(fmt.Sprintf("references:%s:%t", filepath.Base(path), includeDecl))
	return f.refLocs, f.refErr
}

func (f *fakeLSPConn) Rename(path string, _ lsp.Position, newName string) (*lsp.WorkspaceEdit, error) {
	f.mu.Lock()
	f.renameName = newName
	f.mu.Unlock()
	f.record(fmt.Sprintf("rename:%s:%s", filepath.Base(path), newName))
	return f.renameEdit, f.renameErr
}

func (f *fakeLSPConn) CodeActions(path string, rng lsp.Range, diags []lsp.Diagnostic) ([]lsp.CodeAction, error) {
	f.mu.Lock()
	f.actionRange = rng
	f.actionDiags = diags
	f.mu.Unlock()
	f.record(fmt.Sprintf("codeAction:%s:%d:%d-%d:%d", filepath.Base(path),
		rng.Start.Line, rng.Start.Character, rng.End.Line, rng.End.Character))
	return f.actions, f.actionErr
}

func (f *fakeLSPConn) ExecuteCommand(cmd string, args []json.RawMessage) error {
	f.mu.Lock()
	f.execCmd = cmd
	f.execArgs = args
	f.mu.Unlock()
	f.record("executeCommand:" + cmd)
	return f.execErr
}

func (f *fakeLSPConn) HoverAt(_ string, pos lsp.Position) (*lsp.Hover, error) {
	f.mu.Lock()
	f.hoverPos = pos
	f.hoverCalls++
	f.mu.Unlock()
	return f.hoverRes, f.hoverErr
}

// hoverAsked reports the position and count of hover requests so far,
// mutex-guarded because HoverAt runs on a request goroutine.
func (f *fakeLSPConn) hoverAsked() (lsp.Position, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hoverPos, f.hoverCalls
}

func (f *fakeLSPConn) SignatureHelpAt(path string, _ lsp.Position) (*lsp.Signature, error) {
	f.record("signatureHelp:" + filepath.Base(path))
	return f.sigRes, f.sigErr
}

func (f *fakeLSPConn) DocumentSymbols(path string) ([]lsp.Symbol, error) {
	f.record("documentSymbol:" + filepath.Base(path))
	return f.symbols, f.symErr
}

func (f *fakeLSPConn) WorkspaceSymbols(query string) ([]lsp.WorkspaceSymbol, error) {
	f.mu.Lock()
	f.wsQuery = query
	f.mu.Unlock()
	f.record("workspaceSymbol:" + query)
	return f.wsSymbols, f.wsErr
}

// Completion answers textDocument/completion and records the context it
// was asked with. The trigger kind and character are the part of this
// request most easily got wrong — a server answers `.` differently from
// a bare invocation — so a test can prove what reached the wire.
func (f *fakeLSPConn) Completion(path string, pos lsp.Position, ctx lsp.CompletionContext) ([]lsp.CompletionItem, bool, error) {
	f.mu.Lock()
	f.compCtx = ctx
	f.compPos = pos
	f.mu.Unlock()
	f.record(fmt.Sprintf("completion:%s:%d:%s", filepath.Base(path),
		ctx.TriggerKind, ctx.TriggerCharacter))
	return f.compItems, f.compIncomplete, f.compErr
}

func (f *fakeLSPConn) ResolveCompletion(raw json.RawMessage) (*lsp.CompletionItem, error) {
	f.mu.Lock()
	f.resolveRaw = raw
	f.mu.Unlock()
	f.record("resolveCompletion")
	return f.resolveItem, f.resolveErr
}

func (f *fakeLSPConn) CompletionTriggerChars() []string { return f.compTriggers }

func (f *fakeLSPConn) CompletionResolves() bool { return f.compResolves }

func (f *fakeLSPConn) PullDiagnostics(string) ([]lsp.Diagnostic, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pullCalls++
	return f.pullDiags, nil
}

func (f *fakeLSPConn) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
}

// newLSPTestApp builds a test app with a fake, ready LSP connection
// and one seeded Go file on disk (returned as goPath).
func newLSPTestApp(t *testing.T) (*App, *fakeLSPConn, string) {
	t.Helper()
	dir := t.TempDir()
	goPath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(goPath, []byte("package main\n\nfunc main() {\n}\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	fake := &fakeLSPConn{}
	a.lsp.dead = false
	a.lspInstall(lspGoServerID, fake)
	return a, fake, goPath
}

// TestLSPHandles pins the file filter: registered extensions in
// (case-insensitively), everything else out.
func TestLSPHandles(t *testing.T) {
	for path, want := range map[string]bool{
		"/a/b/main.go": true,
		"/a/B/MAIN.GO": true,
		"/a/notes.txt": false,
		"/a/go":        false, // extensionless file named "go"
		"/a/app.tsx":   true,  // the registry, not a Go-only filter
		"/a/lib.rs":    true,
		"":             false,
	} {
		if got := lspHandles(path); got != want {
			t.Errorf("lspHandles(%q) = %v, want %v", path, got, want)
		}
	}
}

// TestLSPOpenDocAnnounces pins the didOpen path: opening a Go file
// through openFile announces version 1, while non-Go files stay
// invisible to the server.
func TestLSPOpenDocAnnounces(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	txtPath := filepath.Join(a.rootDir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("hi"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	a.openFile(goPath)
	a.openFile(txtPath)

	calls := fake.callLog()
	if len(calls) != 1 || calls[0] != "didOpen:main.go:1" {
		t.Errorf("calls = %v, want exactly [didOpen:main.go:1]", calls)
	}
	if a.lsp.versions[goPath] != 1 {
		t.Errorf("version = %d, want 1", a.lsp.versions[goPath])
	}
}

// TestHandleLSPReadyAnnouncesOpenTabs pins the handshake catch-up:
// documents opened while the server was still starting get their
// didOpen when the ready event lands.
func TestHandleLSPReadyAnnouncesOpenTabs(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	// Rewind to "still starting": docs opened now can't be announced.
	a.lspInstall(lspGoServerID, nil)
	a.lsp.server(lspGoServerID).starting = true
	a.openFile(goPath)

	fake := &fakeLSPConn{}
	a.handleLSPReady(&lspReadyEvent{when: time.Now(), server: lspGoServerID, client: fake})

	calls := fake.callLog()
	if len(calls) != 1 || calls[0] != "didOpen:main.go:1" {
		t.Errorf("calls after ready = %v, want the queued didOpen", calls)
	}
	if a.lsp.server(lspGoServerID).starting {
		t.Error("starting flag should clear on ready")
	}
}

// TestHandleLSPReadyAfterDeath pins the race guard: a ready event that
// lands after the integration was marked dead must close the fresh
// connection instead of resurrecting a zombie.
func TestHandleLSPReadyAfterDeath(t *testing.T) {
	a, _, _ := newLSPTestApp(t)
	a.lspInstall(lspGoServerID, nil)
	a.lsp.dead = true

	fake := &fakeLSPConn{}
	a.handleLSPReady(&lspReadyEvent{when: time.Now(), server: lspGoServerID, client: fake})
	if a.lsp.server(lspGoServerID).client != nil {
		t.Error("dead integration must not adopt a late client")
	}
	if !fake.closed {
		t.Error("late client must be closed, not leaked")
	}
}

// TestDebounceSyncFlow drives the edit → debounce → didChange cycle:
// an edit arms the timer, the sync event sends one full-text change at
// version 2, and a second sync with no further edits is a no-op.
func TestDebounceSyncFlow(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	tab := a.activeTabPtr()

	tab.InsertRune('x')
	a.lspAfterEvent()
	if a.lsp.timers[goPath] == nil {
		t.Fatal("edit should arm the debounce timer")
	}

	a.handleLSPSync(&lspSyncEvent{when: time.Now(), path: goPath})
	calls := fake.callLog()
	if len(calls) != 2 || calls[1] != "didChange:main.go:2" {
		t.Fatalf("calls = %v, want didChange at version 2", calls)
	}

	// Quiet document → sync is a no-op.
	a.handleLSPSync(&lspSyncEvent{when: time.Now(), path: goPath})
	if got := fake.callLog(); len(got) != 2 {
		t.Errorf("no-edit sync sent something: %v", got)
	}
}

// TestSaveFlushesBeforeDidSave pins the ordering contract: a save with
// unsynced edits sends didChange first so the server never diagnoses
// stale content against a save marker.
func TestSaveFlushesBeforeDidSave(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	a.activeTabPtr().InsertRune('y')

	a.saveActiveTab()

	calls := fake.callLog()
	want := []string{"didOpen:main.go:1", "didChange:main.go:2", "didSave:main.go"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("calls[%d] = %q, want %q", i, calls[i], want[i])
		}
	}
}

// TestCloseTabClosesDoc pins tab-close cleanup: the server hears
// didClose and every per-document map drops its entry.
func TestCloseTabClosesDoc(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	a.handleLSPDiags(&lspDiagsEvent{when: time.Now(), path: goPath,
		diags: []lsp.Diagnostic{{Message: "x"}}})

	a.closeTab(0)

	calls := fake.callLog()
	if calls[len(calls)-1] != "didClose:main.go" {
		t.Errorf("calls = %v, want trailing didClose", calls)
	}
	if _, ok := a.lsp.versions[goPath]; ok {
		t.Error("versions entry should be gone")
	}
	if _, ok := a.lsp.diags[goPath]; ok {
		t.Error("diags entry should be gone")
	}
}

// TestHandleLSPDiagsStoreAndRetract pins the store semantics: non-empty
// publishes replace, empty publishes retract.
func TestHandleLSPDiagsStoreAndRetract(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	a.handleLSPDiags(&lspDiagsEvent{when: time.Now(), path: goPath,
		diags: []lsp.Diagnostic{{Message: "boom", Severity: lsp.SeverityError}}})
	if len(a.lsp.diags[goPath]) != 1 {
		t.Fatal("diagnostic not stored")
	}
	a.handleLSPDiags(&lspDiagsEvent{when: time.Now(), path: goPath, diags: nil})
	if _, ok := a.lsp.diags[goPath]; ok {
		t.Error("empty publish should retract")
	}
}

// TestHandleLSPExitClearsState pins crash cleanup: dead flag set,
// connection dropped, and every stale diagnostic cleared so squiggles
// from a gone server can't linger.
func TestHandleLSPExitClearsState(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.lsp.diags = map[string][]lsp.Diagnostic{goPath: {{Message: "x"}}}

	a.handleLSPExit(&lspExitEvent{server: lspGoServerID})

	if sv := a.lsp.server(lspGoServerID); !sv.dead || sv.client != nil {
		t.Error("exit should mark dead and drop the client")
	}
	if !fake.closed {
		t.Error("exit should close the connection")
	}
	if len(a.lsp.diags) != 0 {
		t.Error("exit should clear diagnostics")
	}
}

// TestDiagSourceSpansAndMarks pins the decoration adapter: underline
// spans with severity colors, one gutter dot per line with the worst
// severity winning, zero-width ranges stretched to one visible cell.
func TestDiagSourceSpansAndMarks(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	tab := a.activeTabPtr()
	th := theme.Default()

	a.lsp.diags = map[string][]lsp.Diagnostic{goPath: {
		// Warning first, error second, same line — error must win the mark.
		{Severity: lsp.SeverityWarning, Range: lsp.Range{
			Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 7}}},
		{Severity: lsp.SeverityError, Range: lsp.Range{
			Start: lsp.Position{Line: 0, Character: 8}, End: lsp.Position{Line: 0, Character: 12}}},
		// Zero-width diagnostic on line 2.
		{Severity: lsp.SeverityInfo, Range: lsp.Range{
			Start: lsp.Position{Line: 2, Character: 5}, End: lsp.Position{Line: 2, Character: 5}}},
	}}

	src := lspDiagSource{app: a}
	spans, marks := src.Decorations(tab, th, 0, 10)

	if len(spans) != 3 {
		t.Fatalf("spans = %d, want 3", len(spans))
	}
	if !spans[0].Delta.Underline || !spans[0].Delta.SetFG || spans[0].Delta.FG != th.DiagWarning {
		t.Errorf("warning span delta = %+v", spans[0].Delta)
	}
	if spans[2].End.Col != spans[2].Start.Col+1 {
		t.Errorf("zero-width span not stretched: %+v", spans[2])
	}

	sevByLine := map[int]tcell.Color{}
	for _, m := range marks {
		if m.Glyph != '●' {
			t.Errorf("mark glyph = %q, want ●", m.Glyph)
		}
		sevByLine[m.Line] = m.FG
	}
	if len(marks) != 2 {
		t.Fatalf("marks = %d, want one per afflicted line", len(marks))
	}
	if sevByLine[0] != th.DiagError {
		t.Error("line 0 mark should carry the error color (worst severity wins)")
	}
	if sevByLine[2] != th.DiagInfo {
		t.Error("line 2 mark should carry the info color")
	}
}

// TestDiagSourceCulling pins the window/EOF guards: diagnostics
// outside the visible window or past the end of the (edited-shorter)
// buffer produce nothing rather than panicking.
func TestDiagSourceCulling(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	tab := a.activeTabPtr()

	a.lsp.diags = map[string][]lsp.Diagnostic{goPath: {
		{Range: lsp.Range{Start: lsp.Position{Line: 50}, End: lsp.Position{Line: 50}}},   // off-window
		{Range: lsp.Range{Start: lsp.Position{Line: 999}, End: lsp.Position{Line: 999}}}, // past EOF
	}}
	spans, marks := lspDiagSource{app: a}.Decorations(tab, theme.Default(), 0, 10)
	if len(spans) != 0 || len(marks) != 0 {
		t.Errorf("culled window produced spans=%d marks=%d", len(spans), len(marks))
	}
}

// TestDiagStatusSuffix pins the status-bar summary formats, including
// the clean-file empty string that keeps the common case quiet.
func TestDiagStatusSuffix(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	a.openFile(goPath)

	if got := a.diagStatusSuffix(); got != "" {
		t.Errorf("clean file suffix = %q, want empty", got)
	}
	a.lsp.diags = map[string][]lsp.Diagnostic{goPath: {
		{Severity: lsp.SeverityError}, {Severity: lsp.SeverityError},
		{Severity: lsp.SeverityWarning},
		{Severity: lsp.SeverityHint},
	}}
	if got := a.diagStatusSuffix(); got != " · ✗ 2 ⚠ 1 ℹ 1" {
		t.Errorf("suffix = %q", got)
	}
}

// TestDefinitionJumpAndBack drives the full jump cycle: the definition
// event moves to the target with the origin pushed on the nav stack,
// and Jump back retraces exactly.
func TestDefinitionJumpAndBack(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	otherPath := filepath.Join(a.rootDir, "other.go")
	if err := os.WriteFile(otherPath, []byte("package main\n\nfunc helper() {}\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a.openFile(goPath)
	origin := editor.Position{Line: 2, Col: 5}
	a.activeTabPtr().MoveCursorTo(origin, false)

	a.handleLSPDefinition(&lspDefinitionEvent{
		when: time.Now(), fromPath: goPath, fromPos: origin,
		locs: []lsp.Location{{URI: lsp.PathToURI(otherPath),
			Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 5}}}},
	})

	if tab := a.activeTabPtr(); tab.Path != otherPath {
		t.Fatalf("active tab = %s, want %s", tab.Path, otherPath)
	} else if tab.Cursor != (editor.Position{Line: 2, Col: 5}) {
		t.Errorf("cursor = %+v, want line 2 col 5", tab.Cursor)
	}
	if len(a.nav.back) != 1 {
		t.Fatal("origin not pushed on nav stack")
	}

	a.menuNavBack()
	if tab := a.activeTabPtr(); tab.Path != goPath || tab.Cursor != origin {
		t.Errorf("jump back landed at %s %+v, want %s %+v", tab.Path, tab.Cursor, goPath, origin)
	}
	if len(a.nav.back) != 0 {
		t.Error("nav stack should be empty after jump back")
	}
	// Retracing must arm the forward stack — the jump target is now one
	// Go forward away.
	if len(a.nav.fwd) != 1 || a.nav.fwd[0].path != otherPath {
		t.Errorf("fwd stack = %+v, want the definition target", a.nav.fwd)
	}
}

// TestDefinitionJumpLandsWithContext pins the jump margin on the go-to
// landing every definition-style verb shares (lspJumpTo): a target below
// the view used to be parked on the editor's last row, the identifier
// found and nothing after it; now JumpMargin rows of code show below it.
func TestDefinitionJumpLandsWithContext(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	otherPath := filepath.Join(a.rootDir, "other.go")
	var b strings.Builder
	b.WriteString("package main\n")
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&b, "// filler %d\n", i)
	}
	b.WriteString("func helper() {}\n")
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&b, "// after %d\n", i)
	}
	if err := os.WriteFile(otherPath, []byte(b.String()), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a.openFile(goPath)
	origin := editor.Position{Line: 0, Col: 0}
	a.handleLSPDefinition(&lspDefinitionEvent{
		when: time.Now(), fromPath: goPath, fromPos: origin,
		locs: []lsp.Location{{URI: lsp.PathToURI(otherPath),
			Range: lsp.Range{Start: lsp.Position{Line: 301, Character: 5}}}},
	})
	a.draw()

	tab := a.activeTabPtr()
	if tab.Path != otherPath || tab.Cursor.Line != 301 {
		t.Fatalf("landed at %s line %d, want %s line 301", tab.Path, tab.Cursor.Line, otherPath)
	}
	_, _, _, eh := a.editorRect()
	want := editor.JumpMargin
	if q := eh / 4; want > q {
		want = q
	}
	if want == 0 {
		t.Fatalf("editor only %d rows tall; test needs room for a margin", eh)
	}
	row := tab.Cursor.Line - tab.ScrollY
	if below := eh - 1 - row; below != want {
		t.Fatalf("definition sits %d rows above the editor's bottom edge, want %d (ScrollY %d, editor %d rows)",
			below, want, tab.ScrollY, eh)
	}
}

// TestDefinitionNoResult pins the empty-answer UX: a flash, no jump,
// no nav-stack garbage.
func TestDefinitionNoResult(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	a.openFile(goPath)

	a.handleLSPDefinition(&lspDefinitionEvent{when: time.Now(), fromPath: goPath})
	if a.statusMsg != "No definition found" {
		t.Errorf("flash = %q", a.statusMsg)
	}
	if len(a.nav.back) != 0 {
		t.Error("failed lookup must not push the nav stack")
	}
}

// TestDefinitionAtTheDeclarationOpensUsages pins the verb's second half:
// when the server's answer is the very symbol the question was asked on,
// nothing jumps (there is nowhere to go) and the references request goes
// out from that position instead — the JetBrains turn.
func TestDefinitionAtTheDeclarationOpensUsages(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	tab := a.activeTabPtr()
	tab.Buffer = editor.NewBuffer("package main\nvar counter = 1\n")
	tab.EditRev++
	origin := editor.Position{Line: 1, Col: 7} // on "counter"
	tab.MoveCursorTo(origin, false)

	a.handleLSPDefinition(&lspDefinitionEvent{
		when: time.Now(), fromPath: goPath, fromPos: origin,
		locs: []lsp.Location{{URI: lsp.PathToURI(goPath), Range: lsp.Range{
			Start: lsp.Position{Line: 1, Character: 4},
			End:   lsp.Position{Line: 1, Character: 11},
		}}},
	})

	if len(a.nav.back) != 0 {
		t.Error("a definition that is already here must not record a jump")
	}
	deadline := time.Now().Add(testWait)
	for time.Now().Before(deadline) {
		calls := fake.callLog()
		if len(calls) > 0 && calls[len(calls)-1] == "references:main.go:true" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	calls := fake.callLog()
	if len(calls) == 0 || calls[len(calls)-1] != "references:main.go:true" {
		t.Fatalf("calls = %v, want a references request for the symbol", calls)
	}
	if tab.Cursor != origin {
		t.Errorf("cursor = %+v, want it left at the origin %+v", tab.Cursor, origin)
	}

	// The inclusive end: a caret just past the word (where a click on
	// its last letter, or typing it, leaves the caret) still counts.
	ev := &lspDefinitionEvent{fromPath: goPath, fromPos: editor.Position{Line: 1, Col: 11},
		locs: []lsp.Location{{URI: lsp.PathToURI(goPath), Range: lsp.Range{
			Start: lsp.Position{Line: 1, Character: 4}, End: lsp.Position{Line: 1, Character: 11}}}}}
	if !a.definitionIsHere(ev, goPath) {
		t.Error("a caret at the word's end should still be 'here'")
	}
	ev.fromPos = editor.Position{Line: 1, Col: 12}
	if a.definitionIsHere(ev, goPath) {
		t.Error("a caret past the word is not on the definition")
	}
	ev.fromPos, ev.locs[0].URI = origin, lsp.PathToURI(filepath.Join(a.rootDir, "other.go"))
	if a.definitionIsHere(ev, filepath.Join(a.rootDir, "other.go")) {
		t.Error("a definition in another file is never 'here'")
	}
}

// TestMetaClickGoesToDefinition pins the modified click: a ⌘+click —
// which cats delivers as ctrl+alt, the only spelling the mouse wire has
// room for — places the caret under the pointer, fires the definition
// request from there, and starts no drag, so a wiggle afterwards selects
// nothing. A plain Ctrl+click is NOT the gesture: it is an ordinary
// click that leaves Ctrl free for the host.
func TestMetaClickGoesToDefinition(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	tab := a.activeTabPtr()
	fake.defLocs = []lsp.Location{{URI: lsp.PathToURI(goPath),
		Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}}}}

	ex, ey, ew, eh := a.editorRect()
	dx, dy, ok := tab.PosScreenCell(editor.Position{Line: 2, Col: 5}, ew, eh)
	if !ok {
		t.Fatal("target cell off screen")
	}
	// Plain Ctrl+click first: a click, nothing more.
	a.handleMouse(tcell.NewEventMouse(ex+dx, ey+dy, tcell.Button1, tcell.ModCtrl))
	if tab.Cursor != (editor.Position{Line: 2, Col: 5}) {
		t.Fatalf("ctrl+click cursor = %+v, want the clicked cell", tab.Cursor)
	}
	if a.dragMode != "editor" {
		t.Errorf("ctrl+click dragMode = %q, want the ordinary editor drag", a.dragMode)
	}
	a.handleMouse(tcell.NewEventMouse(ex+dx, ey+dy, tcell.ButtonNone, tcell.ModNone)) // release
	a.lastClick = clickRecord{}                                                       // not a double
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 0}, false)

	for _, mods := range []tcell.ModMask{tcell.ModCtrl | tcell.ModAlt, tcell.ModMeta} {
		tab.MoveCursorTo(editor.Position{Line: 3, Col: 0}, false)
		a.lastClick = clickRecord{}
		a.handleMouse(tcell.NewEventMouse(ex+dx, ey+dy, tcell.Button1, mods))
		if tab.Cursor != (editor.Position{Line: 2, Col: 5}) {
			t.Fatalf("mods %v: cursor = %+v, want the clicked cell", mods, tab.Cursor)
		}
		if a.dragMode != "" {
			t.Errorf("mods %v: dragMode = %q, want none after a verb click", mods, a.dragMode)
		}
		a.handleMouse(tcell.NewEventMouse(ex+dx, ey+dy, tcell.ButtonNone, tcell.ModNone))
		if !isMetaClick(mods) {
			t.Fatalf("isMetaClick(%v) = false", mods)
		}
	}
	for _, mods := range []tcell.ModMask{tcell.ModCtrl, tcell.ModAlt, tcell.ModShift, tcell.ModNone} {
		if isMetaClick(mods) {
			t.Errorf("isMetaClick(%v) = true, want false", mods)
		}
	}
	deadline := time.After(testWait)
	for tab.Cursor.Line != 0 {
		ch := make(chan tcell.Event, 1)
		go func() { ch <- a.screen.PollEvent() }()
		select {
		case ev := <-ch:
			a.handleEvent(ev)
		case <-deadline:
			t.Fatal("definition event never arrived")
		}
	}
	if len(a.nav.back) == 0 {
		t.Error("the click's jump should record its origin")
	}
}

// TestMetaClickWithoutLSPStillPlacesTheCaret: on a file no server
// handles the click is still a click — the caret moves and the flash
// says why nothing else happened.
func TestMetaClickWithoutLSPStillPlacesTheCaret(t *testing.T) {
	a, _, _ := newLSPTestApp(t)
	txt := filepath.Join(a.rootDir, "notes.txt")
	if err := os.WriteFile(txt, []byte("one\ntwo words\n"), 0644); err != nil {
		t.Fatal(err)
	}
	a.openFile(txt)
	tab := a.activeTabPtr()
	ex, ey, ew, eh := a.editorRect()
	dx, dy, _ := tab.PosScreenCell(editor.Position{Line: 1, Col: 4}, ew, eh)
	a.handleMouse(tcell.NewEventMouse(ex+dx, ey+dy, tcell.Button1, tcell.ModCtrl|tcell.ModAlt))
	if tab.Cursor != (editor.Position{Line: 1, Col: 4}) {
		t.Fatalf("cursor = %+v, want the clicked cell", tab.Cursor)
	}
	if !strings.Contains(a.statusMsg, "no language server") {
		t.Errorf("flash = %q, want the refusal to name the reason", a.statusMsg)
	}
}

// TestMenuGoToDefinitionAsync is the end-to-end round trip: menu action
// → request goroutine → posted event → handled on the main loop. Pins
// that the plumbing is actually connected, with a deadline so a broken
// post can't hang the suite.
func TestMenuGoToDefinitionAsync(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	fake.defLocs = []lsp.Location{{URI: lsp.PathToURI(goPath),
		Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 0}}}}

	a.menuGoToDefinition()

	deadline := time.After(testWait)
	for a.activeTabPtr().Cursor.Line != 2 {
		ch := make(chan tcell.Event, 1)
		go func() { ch <- a.screen.PollEvent() }()
		select {
		case ev := <-ch:
			a.handleEvent(ev)
		case <-deadline:
			t.Fatal("definition event never arrived")
		}
	}
	if len(a.nav.back) != 1 {
		t.Error("async jump should record its origin")
	}
}

// TestHoverOpensModal pins the hover landing: text opens the
// near-cursor modal, an empty answer flashes, and a response for a tab
// the user already left is dropped.
func TestHoverOpensModal(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	a.openFile(goPath)

	a.handleLSPHover(&lspHoverEvent{when: time.Now(), path: goPath, text: "func main()"})
	if _, ok := a.modal.(*hoverModal); !ok {
		t.Fatalf("modal = %T, want *hoverModal", a.modal)
	}
	a.closeModal()

	a.handleLSPHover(&lspHoverEvent{when: time.Now(), path: goPath, text: ""})
	if a.modal != nil {
		t.Error("empty hover should not open a modal")
	}
	if a.statusMsg != "No hover info" {
		t.Errorf("flash = %q", a.statusMsg)
	}

	a.handleLSPHover(&lspHoverEvent{when: time.Now(), path: "/somewhere/else.go", text: "stale"})
	if a.modal != nil {
		t.Error("hover for a left-behind tab must be dropped")
	}
}

// TestHoverLines pins the text flattening: fences stripped, blank
// edges trimmed, and the row cap with its ellipsis marker.
func TestHoverLines(t *testing.T) {
	got := hoverLines("```go\nfunc F()\n```\n\ndocs here\n", true)
	want := []string{"func F()", "", "docs here"}
	if len(got) != len(want) {
		t.Fatalf("hoverLines = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, got[i], want[i])
		}
	}

	// Blank-separated so each stays its own paragraph: 20 one-row lines
	// plus 19 blanks is well past the row cap.
	long := ""
	for i := 0; i < 20; i++ {
		long += fmt.Sprintf("line %d\n\n", i)
	}
	capped := hoverLines(long, false)
	if len(capped) != 16 || capped[15] != "…" {
		t.Errorf("cap: got %d lines, last %q", len(capped), capped[len(capped)-1])
	}

	if hoverLines("  \n\t\n", true) != nil {
		t.Error("whitespace-only hover should flatten to nothing")
	}
}

// TestHoverLines_ReflowsProseParagraphs pins the fix for ragged hover
// docs: a doc comment's source line breaks are soft, so a paragraph
// arrives as one line for the tooltip to wrap — while fenced code,
// lists, indented code and hard breaks keep their lines.
func TestHoverLines_ReflowsProseParagraphs(t *testing.T) {
	in := "```go\nfunc F(a int,\n\tb int)\n```\n\n" +
		"First line of the doc\ncontinues here.\n\n" +
		"- item one\n- item two\n\n" +
		"    indented code\n    more code\n\n" +
		"hard break  \nafter it\n" +
		"1. ordered\n"
	got := hoverLines(in, true)
	want := []string{
		"func F(a int,", "\tb int)", "",
		"First line of the doc continues here.", "",
		"- item one", "- item two", "",
		"    indented code", "    more code", "",
		"hard break", "after it",
		"1. ordered",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("hoverLines =\n%q\nwant\n%q", got, want)
	}
}

// TestHoverLines_BreaksWrittenAsTags: a <br> starts a line, and a hover of more
// lines than it had to begin with loses none of them.
func TestHoverLines_BreaksWrittenAsTags(t *testing.T) {
	got := hoverLines("a<br>b<br/>c<br><br><br>d\n\ne `<br>`\n\nf", true)
	want := []string{"a", "b", "c", "", "d", "", "e <br>", "", "f"}
	if !slices.Equal(got, want) {
		t.Errorf("hoverLines = %q, want %q", got, want)
	}
}

// TestHoverLines_References: servers write "&lt;" for a type's bracket and "&nbsp;"
// to indent, and the box shows what they mean, except in code.
func TestHoverLines_References(t *testing.T) {
	got := hoverLines("a List&lt;T&gt;\n\n&nbsp;&nbsp;item\n\n&nbsp;\n\n```\nx &lt; y\n```\n\n[docs](https://x.dev/?a=1&amp;b=2)", true)
	want := []string{"a List<T>", "", "  item", "", "x &lt; y", "", "https://x.dev/?a=1&b=2"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// TestHoverLines_PlaintextKeepsTheSignatureApart pins the plaintext
// shape gopls sends when asked for it (and servers that ignore ced's
// markdown preference may send): no fence, no blank line between the
// signature and the doc. The signature and a type's
// declaration body must survive as their own lines while the doc
// paragraph still joins.
func TestHoverLines_PlaintextKeepsTheSignatureApart(t *testing.T) {
	got := hoverLines("func F(a int) (string, error)\nF decides which DAG\ncarries the id.\nhttps://pkg.go.dev/x#F", false)
	want := []string{"func F(a int) (string, error)", "F decides which DAG carries the id.", "https://pkg.go.dev/x#F"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("func hover =\n%q\nwant\n%q", got, want)
	}

	got = hoverLines("type T struct {\n\tA int\n}\nT holds\nan A.", false)
	want = []string{"type T struct {", "\tA int", "}", "T holds an A."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("type hover =\n%q\nwant\n%q", got, want)
	}
}

// TestHoverLines_MarkdownReadsGoplsStructure pins the reason hover asks
// for markdown first (N-030), on the shape gopls v0.21 actually sends for
// a type: the declaration and the method list each in a fence, sections
// split by `---`, the doc paragraph on one line with its doc links
// resolved, and a pkg.go.dev footer link.
//
// The same hover as PLAINTEXT sends the method list as bare unindented
// lines, which the plaintext heuristic can only read as prose and joins
// into one paragraph. In markdown the fence says they are code.
func TestHoverLines_MarkdownReadsGoplsStructure(t *testing.T) {
	in := "```go\ntype Client struct {\n\tmu sync.Mutex\n\n\tcaps caps\n}\n```\n\n---\n\n" +
		"Client talks to one [Server](file:///x/server.go#12,6) \\[see below].\n\n\n" +
		"```go\nfunc (c *Client) Call() error\nfunc (c *Client) Close()\n```\n\n---\n\n" +
		"[`lsp.Client` on pkg.go.dev](https://pkg.go.dev/x/lsp#Client)"
	got := hoverLines(in, true)
	want := []string{
		"type Client struct {", "\tmu sync.Mutex", "", "\tcaps caps", "}",
		"",
		"Client talks to one Server [see below].",
		"",
		"func (c *Client) Call() error", "func (c *Client) Close()",
		"",
		"https://pkg.go.dev/x/lsp#Client",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("hoverLines =\n%q\nwant\n%q", got, want)
	}

	// The same method list as plaintext: the heuristic has nothing to go
	// on and joins it — the failure markdown-first exists to avoid.
	plain := hoverLines("Client talks.\n\nfunc (c *Client) Call() error\nfunc (c *Client) Close()", false)
	if len(plain) != 3 || !strings.Contains(plain[2], "error func (c") {
		t.Errorf("plaintext method list = %q, expected the heuristic to join it", plain)
	}
}

// TestHoverLines_MarkdownDropsThePlaintextGuesses pins that neither
// plaintext heuristic applies to markdown: an unfenced first line joins
// its paragraph (only plaintext treats it as the header), and a doc line
// ending in `;` still joins the next. List items, indented code, a lone
// link and a backslash hard break keep their lines, and indented code is
// shown literally rather than rendered.
func TestHoverLines_MarkdownDropsThePlaintextGuesses(t *testing.T) {
	got := hoverLines("Soft wrapped\nfirst paragraph;\ncontinues.\n\n"+
		"  - \\[]any, for arrays\n\n"+
		"\tcode \\[x](y)\n\n"+
		"## Notes\n"+
		"broken\\\nhere", true)
	want := []string{
		"Soft wrapped first paragraph; continues.", "",
		"  - []any, for arrays", "",
		"\tcode \\[x](y)", "",
		"Notes",
		"broken", "here",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("hoverLines =\n%q\nwant\n%q", got, want)
	}
}

// TestHandleLSPHover_RendersMarkdown pins the plumbing: the kind rides the
// event, so the modal shows rendered text rather than markdown source.
func TestHandleLSPHover_RendersMarkdown(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := openScratch(t, a, "x.go", "package x\n")
	a.handleLSPHover(&lspHoverEvent{
		when: time.Now(), path: tab.Path, markdown: true,
		text: "```go\nfunc F()\n```\n\n---\n\nF returns [G](file:///g.go#1,1).",
	})
	hm, ok := a.modal.(*hoverModal)
	if !ok {
		t.Fatalf("modal = %T, want *hoverModal", a.modal)
	}
	if got := strings.Join(hm.lines, "|"); got != "func F()||F returns G." {
		t.Errorf("hover lines = %q", got)
	}
}

// TestHoverLines_CutsAnOverlongParagraphAtARow pins the cap's other
// half: one paragraph taller than the cap keeps the rows that fit and
// marks the cut, rather than vanishing whole behind a lone "…".
func TestHoverLines_CutsAnOverlongParagraphAtARow(t *testing.T) {
	got := hoverLines(strings.Repeat("word ", 400), false)
	if len(got) != 2 || got[1] != "…" {
		t.Fatalf("hoverLines = %d lines, want the cut paragraph + …", len(got))
	}
	if rows := len(wrapTooltipLine([]rune(got[0]), hoverModalTextWidth)); rows != 15 {
		t.Errorf("kept paragraph wraps to %d rows, want 15 (16-row cap less the marker)", rows)
	}
}

// TestLSPPredicates pins the menu enablement: definition/hover need a
// ready server and a Go tab; Jump back needs history.
func TestLSPPredicates(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	if a.hasLSPActions() {
		t.Error("no tab open — actions should be disabled")
	}
	a.openFile(goPath)
	if !a.hasLSPActions() {
		t.Error("go tab + ready server — actions should be enabled")
	}
	a.lsp.dead = true
	if a.hasLSPActions() {
		t.Error("dead server — actions should be disabled")
	}
	if a.hasNavBack() {
		t.Error("empty stack — Go back should be disabled")
	}
	a.recordNav(navLoc{path: goPath})
	if !a.hasNavBack() {
		t.Error("non-empty stack — Go back should be enabled")
	}
}

// TestLSPLeaderBindings pins the LSP leader keys onto their actions by
// existence (the menu-method equivalence the other leaders are tested
// by). The navigation leaders o/O are pinned in nav_test.go.
func TestLSPLeaderBindings(t *testing.T) {
	for _, key := range []rune{'d', 'i'} {
		if leaderActionFor(key) == nil {
			t.Errorf("leader %q not bound", key)
		}
	}
}

// TestMenuLSPRows pins the ≡ menu's Code group rows so a layout
// reshuffle can't silently drop them.
func TestMenuLSPRows(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	for _, label := range []string{"Go to definition", "Hover info"} {
		menuItemByLabel(t, a, label) // fails the test if missing
	}
}

// TestPosConversionRoundTrip pins the rune ↔ UTF-16 bridge through a
// non-BMP line — the case that misplaces diagnostics when skipped.
func TestPosConversionRoundTrip(t *testing.T) {
	tab := &editor.Tab{Doc: &editor.Doc{Buffer: editor.NewBuffer("x := \"🙂\" // smile\n")}}
	p := editor.Position{Line: 0, Col: 8} // just past the emoji + quote
	lp := lspPosFor(tab, p)
	if lp.Character != 9 { // emoji costs 2 UTF-16 units
		t.Errorf("UTF-16 col = %d, want 9", lp.Character)
	}
	if back := editorPosFor(tab, lp); back != p {
		t.Errorf("round trip = %+v, want %+v", back, p)
	}
}

// useRealLSPBinaries undoes newTestApp's lspLookPath pin for a test that
// deliberately wants a real server. Call it AFTER newTestApp; the
// harness's own cleanup still restores the package var afterwards.
func useRealLSPBinaries(t *testing.T) {
	t.Helper()
	lspLookPath = exec.LookPath
}

// TestLSPEndToEndWithRealGopls drives the app-level flow against a
// real server: openFile triggers the async spawn + handshake, the
// ready event announces the document, and a publishDiagnostics for a
// deliberate type error lands in App.lsp.diags. Skipped when gopls
// isn't installed — same convention as the git end-to-end tests.
func TestLSPEndToEndWithRealGopls(t *testing.T) {
	if _, err := exec.LookPath(lspGoServerID); err != nil {
		t.Skip("gopls not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module e2e\n\ngo 1.21\n"), 0644); err != nil {
		t.Fatalf("seed go.mod: %v", err)
	}
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte("package main\n\nfunc main() {\n\tnotDefined()\n}\n"), 0644); err != nil {
		t.Fatalf("seed main.go: %v", err)
	}

	a := newTestApp(t, dir)
	a.lsp.dead = false // re-enable what newTestApp disabled — this test wants the real thing
	useRealLSPBinaries(t)
	t.Cleanup(a.lspShutdown)

	a.openFile(src)

	// Pump the event loop until diagnostics arrive: ready → didOpen →
	// publishDiagnostics, all via posted events.
	deadline := time.After(60 * time.Second)
	for len(a.lsp.diags[src]) == 0 {
		ch := make(chan tcell.Event, 1)
		go func() { ch <- a.screen.PollEvent() }()
		select {
		case ev := <-ch:
			a.handleEvent(ev)
		case <-deadline:
			t.Fatal("no diagnostics from real gopls within 60s")
		}
	}
	if msg := a.lsp.diags[src][0].Message; !strings.Contains(msg, "notDefined") {
		t.Errorf("diagnostic = %q, want mention of notDefined", msg)
	}
	if !a.hasLSPActions() {
		t.Error("definition/hover should be enabled once the server is up")
	}
}

// TestMenuHoverInfo_AnswersWithDiagnosticsWithoutAServer pins the
// keyboard door to a diagnostic on a file no language server handles.
//
// Esc-i used to return silently whenever hasLSPActions was false, which
// was correct while the LSP was the only producer of diagnostics. It no
// longer is: ced's own validator reports on .json, which no server ced
// ships a mapping for touches — so without this fallback the message
// would be reachable by mouse and from the Problems panel, but by no
// key at all.
func TestMenuHoverInfo_AnswersWithDiagnosticsWithoutAServer(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	tab := openScratch(t, a, "conf.json", "{\n  \"a\": 1,\n}\n")
	if a.hasLSPActions() {
		t.Fatal("test harness unexpectedly has a live language server")
	}
	tab.MoveCursorTo(editor.Position{Line: 1, Col: 0}, false) // the comma's line

	a.menuHoverInfo()

	hm, ok := a.modal.(*hoverModal)
	if !ok {
		t.Fatalf("modal = %T, want *hoverModal carrying the diagnostic", a.modal)
	}
	joined := strings.Join(hm.lines, "\n")
	if !strings.Contains(joined, "trailing comma") {
		t.Errorf("tooltip = %q, want the validator's explanation", joined)
	}
}

// TestMenuHoverInfo_StaysSilentWithNothingToSay pins that the fallback
// did not turn Esc-i into a key that pops something on every file. With
// no server AND no diagnostic at the caret, it does exactly what it did
// before: nothing.
func TestMenuHoverInfo_StaysSilentWithNothingToSay(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	openScratch(t, a, "conf.json", "{\n  \"a\": 1\n}\n")

	a.menuHoverInfo()

	if a.modal != nil {
		t.Errorf("modal = %T on a clean file with no server, want none", a.modal)
	}
}

// TestLSPShutdown_ClosesServersStillHandshaking pins N-126c's leak: a
// client between Start and its handled ready event is closed by
// lspShutdown, and one that registers AFTER the shutdown is refused (its
// goroutine closes it). Before, such a client existed only inside the
// start goroutine and nothing closed it at quit or a folder switch.
func TestLSPShutdown_ClosesServersStillHandshaking(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.lsp.handshakes = &lspHandshakes{}
	mid, done := &fakeLSPConn{}, &fakeLSPConn{}
	if !a.lsp.handshakes.add(mid) || !a.lsp.handshakes.add(done) {
		t.Fatal("registration refused before shutdown")
	}
	a.lsp.handshakes.remove(done) // its ready event was handled
	a.lspShutdown()
	if !mid.closed {
		t.Error("a server still handshaking survived lspShutdown")
	}
	if done.closed {
		t.Error("lspShutdown closed a client the handshake set no longer owned")
	}
	if a.lsp.handshakes.add(&fakeLSPConn{}) {
		t.Error("a client registered after shutdown was accepted")
	}
}

// TestHandleLSPReady_ReleasesTheHandshake: the ready handler takes the
// client out of the handshake set whichever way it goes, so a later
// shutdown closes it through its slot only.
func TestHandleLSPReady_ReleasesTheHandshake(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.lsp.handshakes = &lspHandshakes{}
	c := &fakeLSPConn{}
	a.lsp.handshakes.add(c)
	a.handleLSPReady(&lspReadyEvent{server: lspGoServerID, client: c, gen: a.lsp.server(lspGoServerID).gen})
	a.lsp.handshakes.mu.Lock()
	_, still := a.lsp.handshakes.set[c]
	a.lsp.handshakes.mu.Unlock()
	if still {
		t.Error("the ready event left the client in the handshake set")
	}
}

// TestPullServer_AsksAfterOpenAndEveryChange pins N-101's pull model: a
// server marked pull (tsc --lsp) is asked for diagnostics right after
// didOpen and after each didChange, and the answer lands in the same
// diagnostics map a publish fills.
func TestPullServer_AsksAfterOpenAndEveryChange(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.lsp.server(lspGoServerID).pull = true
	fake.pullDiags = []lsp.Diagnostic{{Message: "type error", Severity: lsp.SeverityError}}

	a.openFile(goPath)
	pumpAppEvents(t, a, func() bool { return len(a.lsp.diags[goPath]) == 1 })

	tab := a.activeTabPtr()
	tab.InsertString("x")
	a.lspFlushChange(tab)
	pumpAppEvents(t, a, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.pullCalls == 2
	})
}

// TestPushServer_IsNeverAsked: the default (push) server gets no pulls —
// the request would only double its work.
func TestPushServer_IsNeverAsked(t *testing.T) {
	a, fake, goPath := newLSPTestApp(t)
	a.openFile(goPath)
	time.Sleep(20 * time.Millisecond)
	if fake.pullCalls != 0 {
		t.Errorf("a push server was pulled %d times", fake.pullCalls)
	}
}

// TestHandleLSPDiags_KeepsOnlyTheNewestPull: an answer to an older ask
// (a slow reply for text since changed) or for a closed document is
// dropped; the newest ask's answer lands.
func TestHandleLSPDiags_KeepsOnlyTheNewestPull(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	path := filepath.Join(a.rootDir, "a.ts")
	a.lsp.versions = map[string]int{path: 3}
	a.lsp.pullSeq = map[string]int{path: 2}
	stale := []lsp.Diagnostic{{Message: "old"}}
	a.handleLSPDiags(&lspDiagsEvent{path: path, diags: stale, pullSeq: 1})
	if len(a.lsp.diags[path]) != 0 {
		t.Fatal("an older pull's answer was kept")
	}
	a.handleLSPDiags(&lspDiagsEvent{path: path, diags: []lsp.Diagnostic{{Message: "new"}}, pullSeq: 2})
	if d := a.lsp.diags[path]; len(d) != 1 || d[0].Message != "new" {
		t.Fatalf("diags = %+v, want the newest pull's", d)
	}
	delete(a.lsp.versions, path) // closed
	a.handleLSPDiags(&lspDiagsEvent{path: path, diags: nil, pullSeq: 2})
	if len(a.lsp.diags[path]) != 1 {
		t.Error("a pull for a closed document changed its diagnostics")
	}
}

// TestHandleLSPReady_RecordsPull: the ready event's pull flag (the
// chosen command's trait) lands on the slot, and a drop clears it.
func TestHandleLSPReady_RecordsPull(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.lsp.dead = false // newTestApp switches the integration off
	sv := a.lsp.server(lspGoServerID)
	a.handleLSPReady(&lspReadyEvent{server: lspGoServerID, client: &fakeLSPConn{}, gen: sv.gen, pull: true})
	if !sv.pull {
		t.Fatal("pull not recorded")
	}
	a.lspDropServer(lspGoServerID)
	if sv.pull {
		t.Error("pull survived the slot being dropped")
	}
}
