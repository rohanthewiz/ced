// =============================================================================
// File: internal/app/lspservers_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-09-21
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rohanthewiz/ced/internal/lsp"
)

// TestLSPServers_ExtensionsAreDisjoint pins the registry's one structural
// promise: a path names exactly one server. Every per-document map on
// lspState is keyed by path alone on the strength of it.
func TestLSPServers_ExtensionsAreDisjoint(t *testing.T) {
	seen := map[string]string{}
	ids := map[string]bool{}
	for _, def := range lspServers {
		if def.id == "" || len(def.commands) == 0 || len(def.exts) == 0 {
			t.Errorf("incomplete definition: %+v", def)
		}
		if ids[def.id] {
			t.Errorf("duplicate server id %q", def.id)
		}
		ids[def.id] = true
		for _, ext := range def.exts {
			if prev, dup := seen[ext]; dup {
				t.Errorf("%s claimed by both %s and %s", ext, prev, def.id)
			}
			seen[ext] = def.id
		}
	}
	if lspServerByID(lspGoServerID) == nil {
		t.Errorf("no %q entry — the test harness installs its fake there", lspGoServerID)
	}
}

// TestLSPServerFor pins the lookup and the languageId that goes with it —
// "typescriptreact" vs "typescript" is what decides whether JSX parses.
func TestLSPServerFor(t *testing.T) {
	for path, want := range map[string][2]string{
		"/p/main.go":  {"gopls", "go"},
		"/p/App.TSX":  {"typescript-language-server", "typescriptreact"},
		"/p/index.js": {"typescript-language-server", "javascript"},
		"/p/lib.rs":   {"rust-analyzer", "rust"},
		"/p/tool.py":  {"python", "python"},
		"/p/x.cpp":    {"clangd", "cpp"},
	} {
		def := lspServerFor(path)
		if def == nil || def.id != want[0] {
			t.Errorf("lspServerFor(%q) = %v, want %s", path, def, want[0])
			continue
		}
		if got := languageIDFor(path); got != want[1] {
			t.Errorf("languageIDFor(%q) = %q, want %q", path, got, want[1])
		}
	}
	if def := lspServerFor("/p/notes.txt"); def != nil {
		t.Errorf("notes.txt claimed by %s", def.id)
	}
}

// TestResolveCommand_FirstInstalledWins pins the alternates rule: the
// first command whose binary is on PATH runs, with its own arguments, and
// a machine with none of them resolves to nothing.
func TestResolveCommand_FirstInstalledWins(t *testing.T) {
	prev := lspLookPath
	t.Cleanup(func() { lspLookPath = prev })

	lspLookPath = func(bin string) (string, error) {
		if bin == "pylsp" {
			return "/usr/bin/pylsp", nil
		}
		return "", errors.New("not found")
	}
	bin, args, ok := lspServerByID("python").resolveCommand()
	if !ok || bin != "pylsp" || len(args) != 0 {
		t.Errorf("resolve = %q %v %v, want pylsp with no args", bin, args, ok)
	}

	lspLookPath = func(string) (string, error) { return "", errors.New("not found") }
	if _, _, ok := lspServerByID("python").resolveCommand(); ok {
		t.Error("nothing installed must resolve to nothing")
	}
}

// TestLSPEnsureStarted_MissingBinaryKillsOnlyThatServer pins per-server
// degradation: a language whose server isn't installed goes quiet without
// touching a server that is up.
func TestLSPEnsureStarted_MissingBinaryKillsOnlyThatServer(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	prev := lspLookPath
	lspLookPath = func(string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { lspLookPath = prev })

	rsPath := filepath.Join(a.rootDir, "lib.rs")
	if err := os.WriteFile(rsPath, []byte("fn main() {}\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a.openFile(rsPath)

	if !a.lsp.server("rust-analyzer").dead {
		t.Error("a server with no binary should be marked dead")
	}
	if a.lspReadyFor(rsPath) {
		t.Error("a dead server must not read as ready")
	}
	if !a.lspReadyFor(goPath) {
		t.Error("gopls must be unaffected by rust-analyzer being missing")
	}
}

// TestHandleLSPExit_LeavesOtherServersAlone pins the crash cleanup's
// scope: one server's exit clears ITS diagnostics and bookkeeping, and
// another server's squiggles survive.
func TestHandleLSPExit_LeavesOtherServersAlone(t *testing.T) {
	a, _, goPath := newLSPTestApp(t)
	rs := &fakeLSPConn{}
	a.lspInstall("rust-analyzer", rs)
	rsPath := filepath.Join(a.rootDir, "lib.rs")
	a.lsp.diags = map[string][]lsp.Diagnostic{
		goPath: {{Message: "go problem"}},
		rsPath: {{Message: "rust problem"}},
	}

	a.handleLSPExit(&lspExitEvent{server: "rust-analyzer"})

	if _, ok := a.lsp.diags[rsPath]; ok {
		t.Error("the crashed server's diagnostics should be cleared")
	}
	if _, ok := a.lsp.diags[goPath]; !ok {
		t.Error("another server's diagnostics must survive")
	}
	if !rs.closed || !a.lspReadyFor(goPath) {
		t.Error("exit should close that connection and leave gopls ready")
	}
}

// TestLSPClientFor_RoutesByPath pins the routing every verb depends on:
// each file talks to its own server's connection.
func TestLSPClientFor_RoutesByPath(t *testing.T) {
	a, goFake, goPath := newLSPTestApp(t)
	ts := &fakeLSPConn{}
	a.lspInstall("typescript-language-server", ts)

	if got := a.lspClientFor(goPath); got != lspConn(goFake) {
		t.Error("a Go file should route to gopls")
	}
	if got := a.lspClientFor("/p/app.ts"); got != lspConn(ts) {
		t.Error("a TypeScript file should route to its own server")
	}
	if a.lspClientFor("/p/notes.txt") != nil {
		t.Error("an unhandled file has no client")
	}
	a.lsp.dead = true
	if a.lspClientFor(goPath) != nil {
		t.Error("the integration-wide switch outranks every server")
	}
}

// TestTSCVersionHasLSP pins the probe's reading of `tsc --version`:
// TypeScript 7 and later have --lsp, 5 and 6 don't, and anything
// unreadable falls through to typescript-language-server.
func TestTSCVersionHasLSP(t *testing.T) {
	for out, want := range map[string]bool{
		"Version 7.0.2\n": true,
		"Version 8.1.0":   true,
		"Version 6.0.3\n": false,
		"Version 5.9.3":   false,
		"":                false,
		"tsc: not found":  false,
	} {
		if got := tscVersionHasLSP(out); got != want {
			t.Errorf("%q → %v, want %v", out, got, want)
		}
	}
}

// TestLSPPickCandidate_TSCOnlyWhenItIsTypeScript7 pins the TypeScript
// entry's order (N-101): tsc --lsp first, with its pull + settings
// traits, but only when the probe says TypeScript 7; a TypeScript 5/6
// tsc falls through to typescript-language-server, and with nothing
// else installed the error names what was refused.
func TestLSPPickCandidate_TSCOnlyWhenItIsTypeScript7(t *testing.T) {
	prevLook, prevProbe := lspLookPath, lspTSCProbe
	t.Cleanup(func() { lspLookPath, lspTSCProbe = prevLook, prevProbe })
	lspLookPath = func(bin string) (string, error) { return "/bin/" + bin, nil }
	def := lspServerByID("typescript-language-server")

	lspTSCProbe = func(string) bool { return true }
	c, err := lspPickCandidate(def.installedCommands())
	if err != nil || c.bin != "tsc" || !c.traits.pullDiagnostics || c.traits.settings == nil {
		t.Fatalf("TS7: got %+v, %v; want tsc with pull + settings", c, err)
	}
	if strings.Join(c.args, " ") != "--lsp --stdio" {
		t.Errorf("tsc args = %v", c.args)
	}

	lspTSCProbe = func(string) bool { return false }
	c, err = lspPickCandidate(def.installedCommands())
	if err != nil || c.bin != "typescript-language-server" || c.traits.pullDiagnostics {
		t.Fatalf("TS5: got %+v, %v; want typescript-language-server, push", c, err)
	}

	lspLookPath = func(bin string) (string, error) {
		if bin == "tsc" {
			return "/bin/tsc", nil
		}
		return "", errors.New("not found")
	}
	if _, err := lspPickCandidate(def.installedCommands()); err == nil || !strings.Contains(err.Error(), "tsc") {
		t.Errorf("only a TS5 tsc: err = %v, want one naming tsc", err)
	}
}

// TestLSPPickCandidate_BasedpyrightBeforePyright pins N-103: a machine
// with both Python servers runs basedpyright (the one with inlay hints),
// and it alone carries the push that softens its default mode to
// pyright's "standard". pyright alone still runs, with no settings.
func TestLSPPickCandidate_BasedpyrightBeforePyright(t *testing.T) {
	prev := lspLookPath
	t.Cleanup(func() { lspLookPath = prev })
	def := lspServerByID("python")

	lspLookPath = func(bin string) (string, error) { return "/bin/" + bin, nil }
	c, err := lspPickCandidate(def.installedCommands())
	if err != nil || c.bin != "basedpyright-langserver" {
		t.Fatalf("both installed: got %+v, %v; want basedpyright-langserver", c, err)
	}
	if strings.Join(c.args, " ") != "--stdio" {
		t.Errorf("basedpyright args = %v", c.args)
	}
	if got := lspSettingsSection(c.traits.settings, "basedpyright.analysis.typeCheckingMode"); got != "standard" {
		t.Errorf("basedpyright typeCheckingMode = %v, want standard", got)
	}

	lspLookPath = func(bin string) (string, error) {
		if bin == "pyright-langserver" {
			return "/bin/" + bin, nil
		}
		return "", errors.New("not found")
	}
	c, err = lspPickCandidate(def.installedCommands())
	if err != nil || c.bin != "pyright-langserver" || c.traits.settings != nil {
		t.Fatalf("pyright only: got %+v, %v; want pyright-langserver, no settings", c, err)
	}
}

// TestLSPConfigAnswer_BasedpyrightSections pins what basedpyright would
// be told should it ask (it asks for "python" and "basedpyright" once a
// client declares workspace.configuration): its mode under its own
// section, and {} for pyright's shared "python" section.
func TestLSPConfigAnswer_BasedpyrightSections(t *testing.T) {
	params := []byte(`{"items":[{"section":"python"},{"section":"basedpyright.analysis"}]}`)
	got := lspConfigAnswer(basedpyrightSettings, params)
	if len(got) != 2 {
		t.Fatalf("got %d answers, want 2", len(got))
	}
	if len(got[0].(map[string]any)) != 0 {
		t.Errorf("python section = %v, want {}", got[0])
	}
	if v := got[1].(map[string]any)["typeCheckingMode"]; v != "standard" {
		t.Errorf("basedpyright.analysis = %v, want typeCheckingMode standard", got[1])
	}
}

// TestLSPConfigAnswer_AnswersBySection pins the workspace/configuration
// answer for a server with settings: whole sections, dotted paths into
// them, a slashed section found as written, and {} for anything else.
func TestLSPConfigAnswer_AnswersBySection(t *testing.T) {
	params := []byte(`{"items":[{"section":"typescript"},{"section":"typescript.inlayHints.variableTypes"},{"section":"js/ts"},{"section":"editor"}]}`)
	got := lspConfigAnswer(tsLSPSettings, params)
	if len(got) != 4 {
		t.Fatalf("got %d answers, want 4", len(got))
	}
	if got[0].(map[string]any)["inlayHints"] == nil {
		t.Errorf("typescript section = %v", got[0])
	}
	if v := got[1].(map[string]any)["enabled"]; v != true {
		t.Errorf("dotted section = %v", got[1])
	}
	if got[2].(map[string]any)["inlayHints"] == nil {
		t.Errorf("js/ts section = %v", got[2])
	}
	if len(got[3].(map[string]any)) != 0 {
		t.Errorf("unknown section = %v, want {}", got[3])
	}
}
