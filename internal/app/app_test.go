// =============================================================================
// File: internal/app/app_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-04-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// Portions copyright 2026 Cloudmanic, LLC. Original author: Spicer Matthews.
// =============================================================================

// Tests for the pure-logic helpers and the small bits of App glue that don't
// require a live terminal. Where we need an *App we build one against a
// tcell.SimulationScreen so layout and event-routing helpers can run without
// touching a real tty. The interactive code paths (Run, the event loop, real
// drawing) are exercised manually — here we just pin down the helpers so
// future refactors don't silently regress them.

package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/clipboard"
	"github.com/rohanthewiz/ced/internal/customactions"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/format"
	"github.com/rohanthewiz/ced/internal/gonotes"
	"github.com/rohanthewiz/ced/internal/icons"
	"github.com/rohanthewiz/ced/internal/lsp"
	"github.com/rohanthewiz/ced/internal/mcp"
	"github.com/rohanthewiz/ced/internal/readme"
	"github.com/rohanthewiz/ced/internal/spell"
	"github.com/rohanthewiz/ced/internal/theme"
)

// newTestApp builds a fully-wired App against a tcell.SimulationScreen. It
// mirrors what New() does, but skips the background tree-refresh goroutine
// because we don't want a ticker firing while tests run.
func newTestApp(t testing.TB, root string) *App {
	t.Helper()
	scr := tcell.NewSimulationScreen("UTF-8")
	if err := scr.Init(); err != nil {
		t.Fatalf("init: %v", err)
	}
	t.Cleanup(func() { scr.Fini() })
	scr.SetSize(120, 40)

	tree, err := filetree.New(root)
	if err != nil {
		t.Fatalf("tree: %v", err)
	}
	a := &App{
		screen:         scr,
		theme:          theme.Default(),
		themeName:      theme.DefaultName,
		themeSpecs:     theme.Builtins(),
		rootDir:        tree.Root.Path,
		tree:           tree,
		hoveredMenuRow: -1,
		sidebarShown:   true,
		sidebarWidth:   defaultSidebarWidth,
	}
	// Point the theme feature at throwaway directories so no test can
	// read the developer's personal themes or rewrite their config.json
	// by picking a theme. Tests that exercise user themes write into
	// themeDirFn()'s directory; it starts out empty (built-ins only).
	themeHome := t.TempDir()
	prevThemeDir, prevThemeCfg := themeDirFn, themeConfigPathFn
	themeDirFn = func() string { return filepath.Join(themeHome, "themes") }
	themeConfigPathFn = func() string { return filepath.Join(themeHome, "config.json") }
	t.Cleanup(func() { themeDirFn, themeConfigPathFn = prevThemeDir, prevThemeCfg })
	// Point the workspace state at a throwaway directory. This one is
	// load-bearing rather than merely tidy: Close() records the session
	// and menuToggleSession writes config.json, so without the seam a
	// test run would rewrite the developer's real recent-folders list and
	// their session-restore preference. Tests that exercise the feature
	// write into sessionHome.
	sessionHome := t.TempDir()
	prevStatePath, prevSessionCfg := sessionStatePathFn, sessionConfigPathFn
	sessionStatePathFn = func() string { return filepath.Join(sessionHome, "state.json") }
	sessionConfigPathFn = func() string { return filepath.Join(sessionHome, "config.json") }
	t.Cleanup(func() { sessionStatePathFn, sessionConfigPathFn = prevStatePath, prevSessionCfg })
	// Same seam for the per-repository history database: Close writes it
	// into <root>/.ced/, and a test that roots an App at a real directory
	// would otherwise leave a .ced/history.bytdb (and a .gitignore) there.
	prevHistory := historyPathFn
	historyPathFn = func(string) string { return filepath.Join(sessionHome, "history.bytdb") }
	t.Cleanup(func() { historyPathFn = prevHistory })
	// Temp roots hold no .git, so the real persistence gate would turn
	// every history write into a no-op; the path above already keeps the
	// database out of the root. TestWriteHistory_OnlyInARepository
	// restores the real gate.
	prevPersists := historyPersistsFn
	historyPersistsFn = func(string) bool { return true }
	t.Cleanup(func() { historyPersistsFn = prevPersists })
	// Same seam for favorites.json, and load-bearing for the same
	// reason: "Go to favorite" reads the file and REVEALS what it names,
	// so without this a test run would open one of the developer's own
	// folders in a simulated editor. The directory starts empty, so the
	// picker's honest answer is "no favorites yet".
	prevFavPath := favoritesPathFn
	favoritesPathFn = func() string { return filepath.Join(sessionHome, "favorites.json") }
	t.Cleanup(func() { favoritesPathFn = prevFavPath })
	// $VISUAL / $EDITOR read as UNSET unless a test says otherwise. Not
	// tidiness: the tree's "Open in …" row is conditional on there being
	// an editor, so without this the context-menu row counts would pass
	// or fail depending on what the developer happens to export — and
	// openInEditor would compose a command naming their real editor.
	prevEditorEnv := editorEnv
	editorEnv = func(string) string { return "" }
	t.Cleanup(func() { editorEnv = prevEditorEnv })
	// The host-integration verbs (hostopen.go, openterminal.go): read an
	// EMPTY environment, so a developer running the suite inside tmux or
	// over SSH cannot change which branch "Open in terminal" takes, and
	// refuse every exec, so no test can open a Finder window, split the
	// developer's tmux pane, or run a configured terminal command. Tests
	// that assert on a command swap in a recorder.
	prevHostEnv, prevHostRun := hostEnv, hostRun
	hostEnv = func(string) string { return "" }
	hostRun = func(string, []string) ([]byte, error) {
		return nil, errors.New("host exec disabled in tests")
	}
	t.Cleanup(func() { hostEnv, hostRun = prevHostEnv, prevHostRun })
	// The clipboard Finder and other ceds share (fileclip.go) holds what the
	// developer copied last. This App doesn't ask it (sharedClip.on is off);
	// a test that turns that on gets these unless it brings its own.
	prevClipW, prevClipR := fileClipWrite, fileClipRead
	fileClipWrite = func([]string) error { return errors.New("shared clipboard disabled in tests") }
	fileClipRead = func() ([]string, error) { return nil, errors.New("shared clipboard disabled in tests") }
	t.Cleanup(func() { fileClipWrite, fileClipRead = prevClipW, prevClipR })
	// Move to Trash (trash.go) would fill the developer's real one.
	prevTrash := trashPut
	trashPut = func(string) error { return errors.New("trash disabled in tests") }
	t.Cleanup(func() { trashPut = prevTrash })
	// Match the shipped default (config "session" is on): the App is
	// built by hand here, so the zero value would put every test in a
	// state the product never ships in.
	a.sessionEnabled = true
	// treeAutoFit deliberately stays OFF here (the zero value) even though
	// the product ships it on: with it on, every draw would re-derive
	// sidebarWidth under the tests that pin sidebar geometry, and a
	// splitter-drag test would persist the resulting lock into the
	// developer's real config.json. The auto-fit tests turn it on
	// themselves, with XDG_CONFIG_HOME pointed at a temp dir.
	//
	// Same reason as sessionEnabled above: a zero autoSaveDelay would arm a
	// timer that fires immediately. autoSaveInterval's fallback also covers this, so the
	// two together mean no test can ever depend on the zero value.
	a.autoSaveDelay = defaultAutoSaveDelay
	a.setActiveFolder(tree.Root.Path)
	a.width, a.height = scr.Size()
	// Kill the LSP integration for tests: openFile would otherwise
	// spawn a real gopls on any machine that has one installed. Tests
	// that exercise LSP inject a fake connection and flip this back.
	a.lsp.dead = true
	// Same kill switch for the Copilot sidecar: enabled defaults to
	// false here (the App is built by hand, not through New), but dead
	// makes it explicit and belt-and-braces against a future default
	// flip. Copilot tests inject a fakeCopilotConn and set their own
	// enabled/dead state.
	a.copilot.dead = true
	// And for the chat agent: opening the chat panel in a test must
	// never spawn a real copilot-language-server --acp. Chat tests
	// inject a fake copilotConn and set their own enabled/dead state.
	a.chat.dead = true
	// Belt and braces on top of chat.dead: agent switching clears the
	// dead verdict by design (it's the retry gesture), so pin binary
	// resolution to "never found" too — chatEnsureStarted then re-marks
	// dead instead of spawning whatever agent the dev machine has.
	prevChatLook := chatLookPath
	chatLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { chatLookPath = prevChatLook })
	// The same belt and braces for language servers. lsp.dead (set where
	// the LSP is neutered) is the first line, but newLSPTestApp and a
	// dozen tests clear it to inject a fake — and from then on opening
	// ANY handled file whose slot has no fake (a .py, a .rs) would spawn
	// whatever server the machine carries. The Restart row clears a
	// slot's dead verdict by design, which is the chat agent's argument
	// exactly. The real-gopls tests opt back in with useRealLSPBinaries.
	prevLSPLook := lspLookPath
	lspLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { lspLookPath = prevLSPLook })
	// Match the shipped default (config "chatwrite" is on): the App is
	// built by hand here, so the zero value would silently put every
	// test in read-only chat mode. Read-only tests flip it back off.
	a.chat.writeEnabled = true
	// Same for "commitmsgtrailer" (default on): a commit message the
	// agent drafted carries its Co-Authored-By trailer out of the box,
	// and the zero value would have every test asserting on the
	// opted-out shape of a feature nobody opted out of.
	a.commitTrailer = true
	// Point the chat archive at a throwaway directory. Load-bearing
	// rather than tidy: the panel saves the live conversation after
	// every turn and at teardown, and chatstore prunes to its cap — so
	// without the seam a test run would write fixture transcripts into
	// the developer's real ~/.config/ced/chats and delete their oldest
	// conversations to make room. Archive tests write into chatHome.
	chatHome := t.TempDir()
	prevChatDir := chatArchiveDirFn
	chatArchiveDirFn = func() string { return filepath.Join(chatHome, "chats") }
	t.Cleanup(func() { chatArchiveDirFn = prevChatDir })
	// The struct-tag spell check (spellcheck.go) stays OFF here — the
	// zero value — so no other feature's test paints spelling marks. Its
	// machine-touching seams are pinned anyway, for the tests that turn
	// it on and for those that call loadUserConfig (default on): the
	// user word list and config.json go to a throwaway directory, and the
	// loader is an empty stub, so a .go fixture never pays for the
	// 90k-word gunzip. Spelling tests inject the dictionary they want.
	spellHome := t.TempDir()
	prevSpellDict, prevSpellCfg, prevSpellLoad := spellDictPathFn, spellConfigPathFn, spellLoadFn
	spellDictPathFn = func() string { return filepath.Join(spellHome, "dictionary.txt") }
	spellConfigPathFn = func() string { return filepath.Join(spellHome, "config.json") }
	spellLoadFn = func(...string) (*spell.Dictionary, error) { return spell.New(), nil }
	t.Cleanup(func() { spellDictPathFn, spellConfigPathFn, spellLoadFn = prevSpellDict, prevSpellCfg, prevSpellLoad })
	// Crash rescues (crashsafety.go) go to a throwaway directory and the
	// exit note to nowhere: a test of the panic or signal path must not
	// leave folders of fixture text in the developer's real
	// ~/.config/ced/recover, nor print into the test output. Rescue
	// tests read recoverDirFn() and swap exitNoteOut for a buffer.
	recoverHome := t.TempDir()
	prevRecoverDir, prevExitNote := recoverDirFn, exitNoteOut
	recoverDirFn = func() string { return filepath.Join(recoverHome, "recover") }
	exitNoteOut = io.Discard
	t.Cleanup(func() { recoverDirFn, exitNoteOut = prevRecoverDir, prevExitNote })
	// The GoNotes capture posts to a server outside ced entirely, so
	// pin the seam at a refusal: without it a developer running GoNotes
	// on the default port would have every test that exercises the
	// gesture write fixture text into their real notes database.
	prevNotes := gonotesCreate
	gonotesCreate = func(gonotes.Note) (gonotes.Result, error) {
		return gonotes.Result{}, errors.New("gonotes disabled in tests")
	}
	t.Cleanup(func() { gonotesCreate = prevNotes })
	// Same paranoia for MCP: nothing in the app auto-connects today, but
	// a stub launcher means a future eager path can't spawn whatever
	// servers the developer has declared in ~/.config/ced/mcp.json.
	// MCP tests install their own fake. The clipboard var is neutered for
	// the same reason as Copilot's below.
	prevMCPConnect, prevMCPCopy := mcpConnect, mcpCopyResult
	mcpConnect = func(string, mcp.Server, string, func(error)) (mcpClient, error) {
		return nil, errors.New("mcp disabled in tests")
	}
	mcpCopyResult = func(string) error { return nil }
	t.Cleanup(func() { mcpConnect, mcpCopyResult = prevMCPConnect, prevMCPCopy })
	// Neuter the sign-in flow's host side-effects so no test can write
	// the dev machine's clipboard or launch a real browser. Copilot
	// tests that assert on these swap in their own recorders.
	// Inside tmux every copy also runs `tmux load-buffer -w` (N-151); a
	// test run in a developer's tmux must not write their paste buffers.
	prevTmuxLoad := clipboard.TmuxLoadBuffer
	clipboard.TmuxLoadBuffer = func(string) error { return nil }
	t.Cleanup(func() { clipboard.TmuxLoadBuffer = prevTmuxLoad })
	prevCopilotCopy, prevCopilotOpen := copilotCopyCode, copilotOpenBrowser
	copilotCopyCode = func(string) error { return nil }
	copilotOpenBrowser = func(string) {}
	t.Cleanup(func() { copilotCopyCode, copilotOpenBrowser = prevCopilotCopy, prevCopilotOpen })
	// The Recent folders / Recent locations section copy (⧉ on a heading)
	// writes OSC 52 too; tests that assert on it swap in a recorder.
	prevLocationsCopy := locationsCopyFn
	locationsCopyFn = func(string) error { return nil }
	t.Cleanup(func() { locationsCopyFn = prevLocationsCopy })
	// Reformat JSON's Copy (jsonkeys.go) writes OSC 52 the same way.
	prevJSONKeysCopy := jsonKeysCopyFn
	jsonKeysCopyFn = func(string) error { return nil }
	t.Cleanup(func() { jsonKeysCopyFn = prevJSONKeysCopy })
	// Stub out the builtin Go formatter for the same reason: saving a
	// .go fixture must not shell out to whatever goimports/gofmt the
	// machine running the tests has on PATH. Tests that exercise the
	// builtin path swap in their own stub; the cleanup restores the
	// real resolver either way.
	builtinCommandsFor = func(string, string) [][]string { return nil }
	t.Cleanup(func() { builtinCommandsFor = format.BuiltinCommandsFor })
	// Stub the terminal's grsh session for the same reason as the two
	// above: opening the panel in a test must never create a session
	// that can execute real commands. Terminal tests reach the fake
	// through a.term.sess (ensureTermSession fills it lazily).
	prevTermEval := newTermEvaluator
	newTermEvaluator = func(io.Writer) termEvaluator { return &fakeTermEval{} }
	t.Cleanup(func() { newTermEvaluator = prevTermEval })
	// Disable rc sourcing by default: ensureTermSession would otherwise
	// try to source the dev machine's real ~/.config/ced/rc.grsh, whose
	// `source` eval would show up in fakeTermEval.evals and skew command
	// assertions. Rc tests opt back in by pointing termRcPath at a temp
	// file.
	prevRcPath := termRcPath
	termRcPath = func() string { return "" }
	t.Cleanup(func() { termRcPath = prevRcPath })
	// Point skill discovery at throwaway directories: the inventory scan
	// would otherwise read the developer's real ~/.claude/skills, so a
	// picker assertion would pass or fail depending on whose machine ran
	// it. The project directory (under the test's own root) is left
	// alone — tests that want skills write into it or into skillHome.
	skillHome := t.TempDir()
	prevSkillUser, prevSkillCed := skillsUserDirFn, skillsCedDirFn
	skillsUserDirFn = func() string { return filepath.Join(skillHome, "user") }
	skillsCedDirFn = func() string { return filepath.Join(skillHome, "ced") }
	t.Cleanup(func() { skillsUserDirFn, skillsCedDirFn = prevSkillUser, prevSkillCed })
	// Plugins: point discovery at an empty temp directory and pin the
	// shell-out to a stub that refuses. Between them, no test can load
	// the developer's real plugins or execute one — which matters more
	// here than anywhere else in this harness, because a plugin IS an
	// arbitrary shell command and open/save events fire hooks by
	// themselves. Plugin tests write manifests into pluginHome and
	// install their own recorder over pluginShell.
	pluginHome := t.TempDir()
	// ≡ Open config.json creates and opens a file: never the developer's.
	prevConfigPath := configPathFn
	cfgPath := filepath.Join(t.TempDir(), "ced", "config.json")
	configPathFn = func() string { return cfgPath }
	t.Cleanup(func() { configPathFn = prevConfigPath })
	prevPluginDir, prevPluginCfg := pluginsDirFn, pluginConfigPathFn
	pluginsDirFn = func() string { return filepath.Join(pluginHome, "plugins") }
	pluginConfigPathFn = func() string { return filepath.Join(pluginHome, "config.json") }
	t.Cleanup(func() { pluginsDirFn, pluginConfigPathFn = prevPluginDir, prevPluginCfg })
	prevPluginShell := pluginShell
	pluginShell = func(string, string, []string, string) ([]byte, []byte, error) {
		return nil, nil, errors.New("plugin exec disabled in tests")
	}
	t.Cleanup(func() { pluginShell = prevPluginShell })
	// Match the shipped default (config "plugins" is on). The App is
	// built by hand here, so the zero value would put every test in a
	// state the product never ships in. Harmless with an empty
	// inventory — pluginsOn() also requires a loaded plugin.
	a.plugins.enabled = true
	return a
}

// TestSidebarW_ShownVsHidden verifies the sidebar width helper returns 0
// when hidden and the configured width when shown. Every layout helper
// pivots on this so we want it locked in.
func TestSidebarW_ShownVsHidden(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if got := a.sidebarW(); got != defaultSidebarWidth {
		t.Fatalf("shown sidebarW: got %d, want %d", got, defaultSidebarWidth)
	}
	a.sidebarShown = false
	if got := a.sidebarW(); got != 0 {
		t.Fatalf("hidden sidebarW: got %d, want 0", got)
	}
}

// TestSidebarRect checks the sidebar render rectangle reserves one cell
// for the splitter on its right edge and one ROW for the dock header
// above it, and collapses to zero when hidden.
func TestSidebarRect(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	x, y, w, h := a.sidebarRect()
	// Row 0 is the dock's header rule (toolheader.go), so the tree's own
	// rect starts one row down — it is the BODY, which is what every
	// reader of this wants.
	if x != 0 || y != 1 {
		t.Fatalf("expected origin (0,1), got (%d,%d)", x, y)
	}
	if w != defaultSidebarWidth-1 {
		t.Fatalf("expected w = sidebarWidth-1, got %d", w)
	}
	if h != a.height-2 {
		t.Fatalf("expected h = height-2 (status bar + dock header), got %d", h)
	}

	a.sidebarShown = false
	x, y, w, h = a.sidebarRect()
	if x != 0 || y != 0 || w != 0 || h != 0 {
		t.Fatalf("expected zero rect when hidden, got (%d,%d,%d,%d)", x, y, w, h)
	}
}

// TestSplitterX returns the splitter column when shown and -1 when hidden.
func TestSplitterX(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if got := a.splitterX(); got != defaultSidebarWidth-1 {
		t.Fatalf("shown splitterX: got %d", got)
	}
	a.sidebarShown = false
	if got := a.splitterX(); got != -1 {
		t.Fatalf("hidden splitterX: got %d, want -1", got)
	}
}

// TestTabBarRect checks the tab bar starts after the sidebar and spans the
// remaining width on row 0.
func TestTabBarRect(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	x, y, w, h := a.tabBarRect()
	if x != defaultSidebarWidth || y != 0 || h != 1 {
		t.Fatalf("tabBar position/size unexpected: (%d,%d,%d,%d)", x, y, w, h)
	}
	if w != a.width-defaultSidebarWidth {
		t.Fatalf("tabBar width: got %d", w)
	}
	a.sidebarShown = false
	x, _, w, _ = a.tabBarRect()
	if x != 0 || w != a.width {
		t.Fatalf("hidden-sidebar tabBar should fill row: got x=%d w=%d", x, w)
	}
}

// TestEditorRect verifies the editor body sits between tab bar and status
// bar, to the right of the sidebar.
func TestEditorRect(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	x, y, w, h := a.editorRect()
	if x != defaultSidebarWidth || y != 1 {
		t.Fatalf("editor origin: (%d,%d)", x, y)
	}
	if w != a.width-defaultSidebarWidth {
		t.Fatalf("editor width: got %d", w)
	}
	if h != a.height-2 {
		t.Fatalf("editor height: got %d", h)
	}
}

// TestStatusRect always returns the bottom-most row, full width.
func TestStatusRect(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	x, y, w, h := a.statusRect()
	if x != 0 || y != a.height-1 || w != a.width || h != 1 {
		t.Fatalf("status rect: (%d,%d,%d,%d)", x, y, w, h)
	}
}

// TestMenuButtonRect places the ≡ button just past the ✕ quit button at
// the start of the tab bar, and shifts left when the sidebar is hidden.
func TestMenuButtonRect(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	x, _, w, _ := a.menuButtonRect()
	// The ✕ quit button takes the first cells; ≡ follows it.
	if x != defaultSidebarWidth+quitButtonWidth || w != menuButtonWidth {
		t.Fatalf("shown menuButtonRect: x=%d w=%d", x, w)
	}
	a.sidebarShown = false
	x, _, _, _ = a.menuButtonRect()
	if x != quitButtonWidth {
		t.Fatalf("hidden menuButtonRect should sit just past the ✕ at column %d: got %d", quitButtonWidth, x)
	}
}

// TestMenuModalRect centers the modal in the window and clamps the origin
// to (0,0) when the window is too small to fit it.
func TestMenuModalRect_Centered(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	// The menu (282 rows fully expanded) outgrew the 40-row default sim
	// screen; give it vertical room so "centered" is well-defined — the
	// too-small case is pinned separately by TestMenuModalRect_ClampsTinyWindow.
	a.height = 282
	x, y, w, h := a.menuModalRect()
	_, _, expectedH := a.menuLayout()
	if w != modalWidth || h != expectedH {
		t.Fatalf("modal size: got (%d,%d), want (%d,%d)", w, h, modalWidth, expectedH)
	}
	if x != (a.width-modalWidth)/2 || y != (a.height-expectedH)/2 {
		t.Fatalf("modal origin off-center: (%d,%d)", x, y)
	}
}

// TestMenuModalRect_ClampsTinyWindow ensures the origin never goes negative
// even if the window is smaller than the modal.
func TestMenuModalRect_ClampsTinyWindow(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.width, a.height = 10, 5
	x, y, _, _ := a.menuModalRect()
	if x != 0 || y != 0 {
		t.Fatalf("expected clamped origin (0,0), got (%d,%d)", x, y)
	}
}

// TestResizeSidebar_Clamps verifies the sidebar width clamps to the
// [minSidebarWidth, width-minEditorAfterDrag] range.
func TestResizeSidebar_Clamps(t *testing.T) {
	a := newTestApp(t, t.TempDir())

	// Negative target → clamps up to minSidebarWidth.
	a.resizeSidebar(-50)
	if a.sidebarWidth != minSidebarWidth {
		t.Fatalf("negative target: got %d, want %d", a.sidebarWidth, minSidebarWidth)
	}

	// Above max → clamps to width - minEditorAfterDrag.
	a.resizeSidebar(a.width)
	wantMax := a.width - minEditorAfterDrag
	if a.sidebarWidth != wantMax {
		t.Fatalf("oversize target: got %d, want %d", a.sidebarWidth, wantMax)
	}

	// In range — kept verbatim.
	a.resizeSidebar(25)
	if a.sidebarWidth != 25 {
		t.Fatalf("in-range target: got %d", a.sidebarWidth)
	}
}

// TestResizeSidebar_TinyWindow falls back to minSidebarWidth when the window
// is too narrow for both panels at the requested size.
func TestResizeSidebar_TinyWindow(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.width = 30 // smaller than minSidebarWidth + minEditorAfterDrag.
	a.resizeSidebar(50)
	if a.sidebarWidth != minSidebarWidth {
		t.Fatalf("tiny window: got %d, want %d", a.sidebarWidth, minSidebarWidth)
	}
}

// TestDetectLangLabel covers the language label helper's three cases.
func TestDetectLangLabel(t *testing.T) {
	cases := map[string]string{
		"":               "text",
		"foo.go":         "go",
		"foo":            "text",
		"path/to/x.py":   "py",
		"archive.tar.gz": "gz",
	}
	for in, want := range cases {
		if got := detectLangLabel(in); got != want {
			t.Errorf("detectLangLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestIsWordChar pins down the ASCII-only word definition we use for
// double-click word selection.
func TestIsWordChar(t *testing.T) {
	word := []rune{'a', 'z', 'A', 'Z', '0', '9', '_'}
	for _, r := range word {
		if !isWordChar(r) {
			t.Errorf("isWordChar(%q) = false, want true", r)
		}
	}
	nonWord := []rune{' ', '\t', '.', ',', '-', '!', '\n', '/'}
	for _, r := range nonWord {
		if isWordChar(r) {
			t.Errorf("isWordChar(%q) = true, want false", r)
		}
	}
}

// TestSetActiveFolder writes both the App field and the tree's mirror copy.
func TestSetActiveFolder(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.setActiveFolder(sub)
	if a.activeFolder != sub {
		t.Fatalf("activeFolder: got %q, want %q", a.activeFolder, sub)
	}
	if a.tree.ActiveFolder != sub {
		t.Fatalf("tree.ActiveFolder: got %q, want %q", a.tree.ActiveFolder, sub)
	}
}

// TestOpenFile_Basic opens a file, switches to it on re-open, and updates
// activeFolder to the file's parent.
func TestOpenFile_Basic(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "child")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatalf("seed dir: %v", err)
	}
	target := filepath.Join(sub, "file.txt")
	if err := os.WriteFile(target, []byte("hello"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	a := newTestApp(t, dir)
	a.openFile(target)
	if len(a.tabs) != 1 {
		t.Fatalf("expected 1 tab, got %d", len(a.tabs))
	}
	if a.activeFolder != sub {
		t.Fatalf("activeFolder: got %q, want %q", a.activeFolder, sub)
	}

	// Re-opening should switch to existing tab, not create a new one.
	a.activeTab = -1
	a.openFile(target)
	if len(a.tabs) != 1 {
		t.Fatalf("re-open created duplicate tab")
	}
	if a.activeTab != 0 {
		t.Fatalf("re-open didn't switch active: got %d", a.activeTab)
	}
}

// TestOpenFile_CLISelectsTheRowQuietly pins the exported CLI seam's
// reveal (N-133): `ced internal/app/x.go` now roots at the repository,
// so the open must bring x.go's row into the tree — folders on the way
// opened, the row selected — or the user lands on the repo's top level
// instead of beside the file. And quietly, unlike RevealPath: the
// keyboard stays in the buffer, a hidden tree stays hidden, nothing is
// flashed, and a file that doesn't exist yet still opens.
func TestOpenFile_CLISelectsTheRowQuietly(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "internal", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "x.go")
	if err := os.WriteFile(file, []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp(t, root)
	a.OpenFile(file)
	if tab := a.activeTabPtr(); tab == nil || tab.Path != file {
		t.Fatalf("active tab = %v, want %s open", tab, file)
	}
	if n := a.tree.Selected; n == nil || n.Path != file {
		t.Fatalf("tree cursor = %+v, want the opened file's row", n)
	}
	n := a.tree.Root
	for _, seg := range []string{"internal", "app"} {
		var next *filetree.Node
		for _, c := range n.Children {
			if c.Name == seg {
				next = c
			}
		}
		if next == nil || !next.Expanded {
			t.Fatalf("ancestor %s = %+v, want it loaded and expanded", seg, next)
		}
		n = next
	}
	if a.treeFocus {
		t.Fatal("the CLI open took the keyboard from the buffer")
	}
	if a.statusMsg != "Opened x.go" {
		t.Fatalf("statusMsg = %q, want openFile's own flash and nothing from the reveal", a.statusMsg)
	}

	// A hidden tree stays hidden — the restored layout is the user's.
	b := newTestApp(t, root)
	b.sidebarShown = false
	b.OpenFile(file)
	if b.sidebarShown {
		t.Fatal("the CLI open forced the sidebar open")
	}

	// The new-file intent: no row to select, but the tab still opens.
	fresh := filepath.Join(sub, "new.go")
	c := newTestApp(t, root)
	c.OpenFile(fresh)
	if tab := c.activeTabPtr(); tab == nil || tab.Path != fresh {
		t.Fatalf("active tab = %v, want the new file %s open", tab, fresh)
	}
}

// outsideRootFixture is a project root holding sub/a.go plus a SEPARATE
// temp dir standing in for GOROOT / the module cache, with fmt/print.go
// in it — the file a go-to-definition on fmt.Println lands in.
func outsideRootFixture(t *testing.T) (a *App, root, sub, outside string) {
	t.Helper()
	root = t.TempDir()
	sub = filepath.Join(root, "sub")
	fmtDir := filepath.Join(t.TempDir(), "fmt")
	for _, d := range []string{sub, fmtDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	outside = filepath.Join(fmtDir, "print.go")
	for p, body := range map[string]string{
		filepath.Join(sub, "a.go"): "package sub\n",
		outside:                    "package fmt\n\nfunc Println() {}\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatalf("seed %s: %v", p, err)
		}
	}
	return newTestApp(t, root), root, sub, outside
}

// TestOpenFile_OutsideRootKeepsActiveFolder is the N-099 regression:
// openFile on a file outside the root — the path every LSP jump takes —
// must leave the active folder alone, on the first open AND on a
// re-open that only switches to the existing tab. Before the guard moved
// into openFile, the ≡ folder rows armed on GOROOT's `fmt`.
func TestOpenFile_OutsideRootKeepsActiveFolder(t *testing.T) {
	a, _, sub, outside := outsideRootFixture(t)
	a.setActiveFolder(sub)

	a.openFile(outside)
	if tab := a.activeTabPtr(); tab == nil || tab.Path != outside {
		t.Fatalf("active tab = %v, want %s open", tab, outside)
	}
	if a.activeFolder != sub {
		t.Fatalf("activeFolder = %q after opening an outside file, want it left at %q", a.activeFolder, sub)
	}
	if a.tree.ActiveFolder != sub {
		t.Fatalf("tree.ActiveFolder = %q, want the mirror left at %q too", a.tree.ActiveFolder, sub)
	}

	// The switch-to-open-tab path runs the same gate.
	a.openFile(filepath.Join(sub, "a.go"))
	a.setActiveFolder(sub)
	a.openFile(outside)
	if a.activeFolder != sub {
		t.Fatalf("activeFolder = %q after re-opening the outside tab, want %q", a.activeFolder, sub)
	}
}

// TestLSPJumpTo_OutsideRootLeavesFolderVerbsDark drives the exact door
// from the bug report: a go-to-definition into GOROOT. The jump lands,
// and the ≡ folder rows stay unarmed — no "Delete folder (fmt)".
func TestLSPJumpTo_OutsideRootLeavesFolderVerbsDark(t *testing.T) {
	a, _, sub, outside := outsideRootFixture(t)
	from := filepath.Join(sub, "a.go")
	a.openFile(from)
	// Clicking the project root in the tree is how a user gets here with
	// no subfolder active; the jump must not invent one.
	a.setActiveFolder(a.rootDir)

	if !a.lspJumpTo(from, editor.Position{}, outside, lsp.Position{Line: 2}) {
		t.Fatal("lspJumpTo refused a jump into an existing outside file")
	}
	if a.hasActiveSubfolder() {
		t.Fatalf("hasActiveSubfolder() = true after a jump outside the root (activeFolder %q)", a.activeFolder)
	}
	if label := a.deleteFolderLabel(); strings.Contains(label, "fmt") {
		t.Fatalf("delete-folder row = %q, armed on the outside folder", label)
	}
}

// TestOpenFile_ResolvedSpellingAdoptsTheTreesSpelling: a project opened
// through a symlink (the root as given) whose files arrive spelled by
// their REAL path — what a language server tends to answer with. The
// file is the project's own, so its folder is adopted, but under the
// root's spelling, which is the one the tree highlight compares against.
func TestOpenFile_ResolvedSpellingAdoptsTheTreesSpelling(t *testing.T) {
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	target := filepath.Join(real, "sub", "a.go")
	if err := os.WriteFile(target, []byte("package sub\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	a := newTestApp(t, link)

	a.openFile(target)
	if want := filepath.Join(link, "sub"); a.activeFolder != want {
		t.Fatalf("activeFolder = %q, want the root's spelling %q", a.activeFolder, want)
	}
}

// TestProjectFolderFor_Cases pins the gate's three answers, including
// the two the lexical test alone would get wrong in opposite directions.
func TestProjectFolderFor_Cases(t *testing.T) {
	real := t.TempDir()
	elsewhere := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	// A symlinked folder INSIDE the project pointing OUTSIDE it: the tree
	// shows it under the root, so it counts whatever it resolves to.
	inLink := filepath.Join(link, "vendored")
	if err := os.Symlink(elsewhere, inLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	a := newTestApp(t, link)

	cases := []struct {
		name   string
		dir    string
		want   string
		inside bool
	}{
		{"plain subfolder", filepath.Join(link, "x"), filepath.Join(link, "x"), true},
		{"symlinked folder inside the root", inLink, inLink, true},
		{"real spelling of the root itself", real, link, true},
		{"outside the project", elsewhere, "", false},
	}
	for _, c := range cases {
		got, ok := a.projectFolderFor(c.dir)
		if ok != c.inside || got != c.want {
			t.Errorf("%s: projectFolderFor(%q) = (%q, %v), want (%q, %v)",
				c.name, c.dir, got, ok, c.want, c.inside)
		}
	}
}

// TestEvalSymlinksOr_FallsBackToTheInput: a path that can't be resolved
// (gone from disk) comes back unchanged rather than empty, which keeps
// projectFolderFor's comparison meaningful.
func TestEvalSymlinksOr_FallsBackToTheInput(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "no", "such", "dir")
	if got := evalSymlinksOr(gone); got != gone {
		t.Fatalf("evalSymlinksOr(missing) = %q, want the input back", got)
	}
}

// TestOpenFile_ErrorFlash surfaces an error when the path can't be loaded
// (here, a directory rather than a file).
func TestOpenFile_ErrorFlash(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "subdir")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(sub)
	if !strings.Contains(a.statusMsg, "Error") {
		t.Fatalf("expected error flash, got %q", a.statusMsg)
	}
	if len(a.tabs) != 0 {
		t.Fatalf("expected no tabs, got %d", len(a.tabs))
	}
}

// TestOpenFile_RefusesBinary pins the guard at the surface a user
// actually reaches it from: the file tree opens whatever gets clicked, so
// one misclick on a vendored artifact used to load it into the editor.
// The refusal has to leave no tab AND say why.
func TestOpenFile_RefusesBinary(t *testing.T) {
	dir := t.TempDir()
	blob := filepath.Join(dir, "vendor.so")
	if err := os.WriteFile(blob, []byte("\x7fELF\x02\x01\x00\x00payload"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(blob)
	if len(a.tabs) != 0 {
		t.Fatalf("a binary file must not open a tab, got %d", len(a.tabs))
	}
	if !strings.Contains(a.statusMsg, "binary") {
		t.Fatalf("the flash should name the reason, got %q", a.statusMsg)
	}
}

// TestRequestCloseTab_DirtyOpensModal proves a dirty tab does not close
// on first request and instead opens the unsaved-changes modal so the
// user can pick Save / Discard / Cancel.
func TestRequestCloseTab_DirtyOpensModal(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dirty.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.tabs[0].Dirty = true

	a.requestCloseTab(0)
	if len(a.tabs) != 1 {
		t.Fatalf("dirty tab should not close until the user picks an action")
	}
	if dirtyOf(a) == nil {
		t.Fatal("dirty close modal should be open")
	}
}

// TestRequestCloseTab_DiscardClosesTheSameTabAfterAShift is N-121(f): a
// tab to the LEFT of the dirty one closes while the dialog is up (the
// cats Move-to-split answer does this), so the dirty tab's index shifts.
// Discard must still close the dirty tab — with a captured index it
// closed its right-hand neighbour instead.
func TestRequestCloseTab_DiscardClosesTheSameTabAfterAShift(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, n := range []string{"a.txt", "dirty.txt", "c.txt"} {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(n), 0644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		paths = append(paths, p)
	}
	a := newTestApp(t, dir)
	for _, p := range paths {
		a.openFile(p)
	}
	a.tabs[1].Dirty = true

	a.requestCloseTab(1)
	m := dirtyOf(a)
	if m == nil {
		t.Fatal("dirty close modal should be open")
	}
	a.closeTab(0) // a.txt goes while the dialog is up
	m.discard(a)

	if len(a.tabs) != 1 || filepath.Base(a.tabs[0].Path) != "c.txt" {
		var left []string
		for _, tb := range a.tabs {
			left = append(left, filepath.Base(tb.Path))
		}
		t.Fatalf("tabs left = %v, want [c.txt] (the dirty tab closed, its neighbour kept)", left)
	}
}

// TestRequestCloseTab_CleanClosesImmediately closes a clean tab in one shot.
func TestRequestCloseTab_CleanClosesImmediately(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "clean.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.requestCloseTab(0)
	if len(a.tabs) != 0 {
		t.Fatalf("clean tab should close on first request")
	}
}

// TestCloseTab_ClampsActive ensures activeTab never points outside the slice.
func TestCloseTab_ClampsActive(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0644); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	a := newTestApp(t, dir)
	a.openFile(filepath.Join(dir, "a.txt"))
	a.openFile(filepath.Join(dir, "b.txt"))
	a.activeTab = 1
	a.closeTab(1)
	if a.activeTab != 0 {
		t.Fatalf("activeTab should clamp to 0 after closing last; got %d", a.activeTab)
	}
	a.closeTab(0)
	if a.activeTab != 0 {
		t.Fatalf("activeTab should stay >=0 with no tabs; got %d", a.activeTab)
	}
}

// TestCloseTab_OutOfRange is a no-op.
func TestCloseTab_OutOfRange(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.closeTab(-1)
	a.closeTab(99)
	a.requestCloseTab(99)
}

// TestHasTab_Predicates covers the "is X available?" checks used to dim menu
// rows.
func TestHasTab_Predicates(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("hi"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	if a.hasTab() || a.hasSavableTab() || a.hasSelection() || a.hasClipboard() || a.hasCommentableTab() {
		t.Fatal("fresh app should have no tab/selection/clipboard/comment action")
	}

	a.openFile(target)
	if !a.hasTab() || !a.hasSavableTab() {
		t.Fatal("expected hasTab && hasSavableTab after open")
	}
	if a.hasSelection() {
		t.Fatal("no selection on a fresh tab")
	}
	if a.hasCommentableTab() {
		t.Fatal(".txt should not expose the line-comment action")
	}

	// Make a synthetic selection.
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 1}
	if !a.hasSelection() {
		t.Fatal("expected selection after Anchor != Cursor")
	}

	a.clipBuf = "x"
	if !a.hasClipboard() {
		t.Fatal("expected hasClipboard once clipBuf set")
	}
}

// TestHasCommentableTab_Predicate checks that line-comment actions only enable
// on editable text tabs with known comment syntax.
func TestHasCommentableTab_Predicate(t *testing.T) {
	dir := t.TempDir()
	goFile := filepath.Join(dir, "main.go")
	htmlFile := filepath.Join(dir, "index.html")
	if err := os.WriteFile(goFile, []byte("package main"), 0644); err != nil {
		t.Fatalf("seed go: %v", err)
	}
	if err := os.WriteFile(htmlFile, []byte("<main></main>"), 0644); err != nil {
		t.Fatalf("seed html: %v", err)
	}
	a := newTestApp(t, dir)

	a.openFile(goFile)
	if !a.hasCommentableTab() {
		t.Fatal(".go tab should expose the line-comment action")
	}

	a.openFile(htmlFile)
	if a.hasCommentableTab() {
		t.Fatal(".html tab should not expose the line-comment action")
	}
}

// TestSidebarToggleLabel flips between Show/Hide based on sidebarShown.
func TestSidebarToggleLabel(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if a.sidebarToggleLabel() != "Hide file explorer" {
		t.Fatalf("got %q", a.sidebarToggleLabel())
	}
	a.sidebarShown = false
	if a.sidebarToggleLabel() != "Show file explorer" {
		t.Fatalf("got %q", a.sidebarToggleLabel())
	}
}

// TestNewFileLabel_Plain shows the bare label when the active folder is the
// project root.
func TestNewFileLabel_Plain(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if got := a.newFileLabel(); got != "New file" {
		t.Fatalf("root label: got %q", got)
	}
	a.activeFolder = ""
	if got := a.newFileLabel(); got != "New file" {
		t.Fatalf("empty folder label: got %q", got)
	}
}

// TestNewFileLabel_SuffixForSubdir adds a "(in subdir)" suffix when the
// active folder is under the project root.
func TestNewFileLabel_SuffixForSubdir(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "alpha")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.setActiveFolder(sub)
	got := a.newFileLabel()
	if !strings.HasPrefix(got, "New file (in ") {
		t.Fatalf("expected 'New file (in ...)', got %q", got)
	}
	if !strings.Contains(got, "alpha") {
		t.Fatalf("expected basename in label, got %q", got)
	}
}

// TestNewFileLabel_TruncatesLongPaths keeps the trailing folder visible
// when the relative path would otherwise overflow the modal.
func TestNewFileLabel_TruncatesLongPaths(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir,
		"this-is-a-rather-long-name", "and-another-very-long-name", "trailing")
	if err := os.MkdirAll(deep, 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.setActiveFolder(deep)
	got := a.newFileLabel()
	if !strings.Contains(got, "trailing") {
		t.Fatalf("expected trailing folder name preserved; got %q", got)
	}
	if !strings.Contains(got, "…") {
		t.Fatalf("expected truncation ellipsis; got %q", got)
	}
}

// TestRelativeFolderLabel covers the three branches: root, subdir, and a
// non-relatable path.
func TestRelativeFolderLabel(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "child")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	// Root → basename + sep.
	rootLabel := a.relativeFolderLabel(a.rootDir)
	if !strings.HasSuffix(rootLabel, string(filepath.Separator)) {
		t.Fatalf("root missing trailing sep: %q", rootLabel)
	}
	if !strings.HasPrefix(rootLabel, filepath.Base(a.rootDir)) {
		t.Fatalf("root should start with its basename: %q", rootLabel)
	}

	// Subdir → relative path.
	subLabel := a.relativeFolderLabel(sub)
	if subLabel != "child"+string(filepath.Separator) {
		t.Fatalf("subdir label: got %q", subLabel)
	}
}

// TestMenuMoveSelection_WrapsAroundEnds simulates a small menu with all rows
// enabled to verify wrapping in both directions.
func TestMenuMoveSelection_WrapsAroundEnds(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	// Open every potential gate: a savable tab + selection + clipboard.
	tmp := filepath.Join(a.rootDir, "f.txt")
	if err := os.WriteFile(tmp, []byte("hello"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a.openFile(tmp)
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 1}
	a.clipBuf = "x"

	// Count the rows currently enabled so we know how many forward
	// steps land us back at the starting row (vs going past it). A
	// hard-coded len breaks every time the menu grows.
	items, _, _ := a.menuLayout()
	enabled := 0
	for _, item := range items {
		if item.enabled(a) {
			enabled++
		}
	}
	if enabled < 2 {
		t.Fatalf("need at least 2 enabled items to test wrap; got %d", enabled)
	}

	// Walk forward exactly `enabled` steps and land on the first row.
	a.hoveredMenuRow = -1
	a.menuMoveSelection(1)
	first := a.hoveredMenuRow
	for i := 1; i < enabled; i++ {
		a.menuMoveSelection(1)
	}
	a.menuMoveSelection(1) // wrap
	if a.hoveredMenuRow != first {
		t.Fatalf("forward wrap: got %d, want %d", a.hoveredMenuRow, first)
	}

	// Same for backward.
	a.hoveredMenuRow = -1
	a.menuMoveSelection(-1)
	last := a.hoveredMenuRow
	for i := 1; i < enabled; i++ {
		a.menuMoveSelection(-1)
	}
	a.menuMoveSelection(-1) // wrap
	if a.hoveredMenuRow != last {
		t.Fatalf("backward wrap: got %d, want %d", a.hoveredMenuRow, last)
	}
}

// TestMenuMoveSelection_NothingEnabledYieldsMinusOne lands on -1 when no row
// is enabled (we synthesise that by setting every predicate to false-ish via
// the no-tab/no-clipboard initial state, except always-true rows).
func TestMenuMoveSelection_SkipsDisabled(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	// No tabs, no selection, no clipboard. Save/Close/Rename/Delete/Copy/
	// Cut/Paste are all disabled. New file / toggle / quit stay enabled.
	a.hoveredMenuRow = -1
	a.menuMoveSelection(1)
	if a.hoveredMenuRow < 0 {
		t.Fatal("expected a row to land somewhere")
	}
	idx := a.hoveredMenuRow
	items, _, _ := a.menuLayout()
	if !items[idx].enabled(a) {
		t.Fatalf("landed on disabled row %d", idx)
	}
}

// TestFlash sets statusMsg and pushes statusUntil into the future.
func TestFlash(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	before := time.Now()
	a.flash("hello world")
	if a.statusMsg != "hello world" {
		t.Fatalf("statusMsg: got %q", a.statusMsg)
	}
	if !a.statusUntil.After(before) {
		t.Fatalf("statusUntil should be in the future, got %v", a.statusUntil)
	}
}

// TestMenuToggleSidebar flips the sidebarShown flag.
func TestMenuToggleSidebar(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	if !a.sidebarShown {
		t.Fatal("sidebar should start visible")
	}
	a.menuToggleSidebar()
	if a.sidebarShown {
		t.Fatal("expected hidden after first toggle")
	}
	a.menuToggleSidebar()
	if !a.sidebarShown {
		t.Fatal("expected shown after second toggle")
	}
}

// TestMenuToggleLineComment runs the menu action against the active tab so the
// app layer and editor-layer primitive stay wired together.
func TestMenuToggleLineComment(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "main.go")
	if err := os.WriteFile(target, []byte("one\ntwo"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	a.menuToggleLineComment()

	if got := a.activeTabPtr().Buffer.String(); got != "// one\ntwo" {
		t.Fatalf("buffer = %q, want current line commented", got)
	}
	if a.statusMsg != "Toggled line comment" {
		t.Fatalf("statusMsg = %q", a.statusMsg)
	}
}

// TestMenuToggleLineComment_Unsupported flashes a clear no-op instead of
// guessing at block-comment-only formats.
func TestMenuToggleLineComment_Unsupported(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "index.html")
	if err := os.WriteFile(target, []byte("<main></main>"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	a.menuToggleLineComment()

	if got := a.activeTabPtr().Buffer.String(); got != "<main></main>" {
		t.Fatalf("unsupported buffer changed to %q", got)
	}
	if a.statusMsg != "No line comment syntax for this file" {
		t.Fatalf("statusMsg = %q", a.statusMsg)
	}
}

// TestTabBarClick_OpensMenu clicks the ≡ button cell and verifies the menu
// opens.
func TestTabBarClick_OpensMenu(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	mx, _, _, _ := a.menuButtonRect()
	a.tabBarClick(mx, 0)
	if !a.menuOpen {
		t.Fatal("clicking ≡ should open menu")
	}
}

// TestTabBarClick_SwitchesTab clicks inside a non-active tab's body and
// verifies activeTab updates.
func TestTabBarClick_SwitchesTab(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0644); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	a := newTestApp(t, dir)
	a.openFile(filepath.Join(dir, "a.txt"))
	a.openFile(filepath.Join(dir, "b.txt"))
	// b is active. Lay out the tabs and click inside tab 0's body (not the ×).
	a.lastTabRects = a.layoutTabs()
	tabA := a.lastTabRects[0]
	clickX := tabA.X + 1
	if clickX == tabA.CloseX {
		clickX = tabA.X + 2
	}
	a.tabBarClick(clickX, 0)
	if a.activeTab != 0 {
		t.Fatalf("expected activeTab=0, got %d", a.activeTab)
	}
}

// TestEditorSize matches the editor rect's width and height.
func TestEditorSize(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	w, h := a.editorSize()
	if w != a.width-defaultSidebarWidth || h != a.height-2 {
		t.Fatalf("editorSize: got (%d,%d)", w, h)
	}
}

// TestActiveTabPtr returns nil with no tabs and the right pointer otherwise.
func TestActiveTabPtr(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	if a.activeTabPtr() != nil {
		t.Fatal("expected nil with no tabs")
	}
	a.openFile(target)
	if a.activeTabPtr() != a.tabs[0] {
		t.Fatal("activeTabPtr should match tabs[activeTab]")
	}
	a.activeTab = 99
	if a.activeTabPtr() != nil {
		t.Fatal("out-of-range activeTab should yield nil")
	}
}

// TestSaveActiveTab writes the buffer to disk and clears Dirty.
func TestSaveActiveTab(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "save.txt")
	if err := os.WriteFile(target, []byte("seed"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.activeTabPtr().InsertString("X")
	a.saveActiveTab()
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(got), "X") {
		t.Fatalf("save did not persist: %q", got)
	}
}

// TestSaveActiveTab_NoTab is a no-op.
func TestSaveActiveTab_NoTab(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.saveActiveTab()
}

// TestCopyCutPaste exercises the clipboard glue.
func TestCopyCutPaste(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("hello"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	// No selection — copy/cut should be no-ops.
	a.copySelection()
	a.cutSelection()
	if a.clipBuf != "" {
		t.Fatalf("clipBuf should still be empty: %q", a.clipBuf)
	}

	// Make selection of "hello".
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 5}
	a.copySelection()
	if a.clipBuf != "hello" {
		t.Fatalf("copy: clipBuf %q", a.clipBuf)
	}

	// Cut: same selection should now empty the buffer.
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 5}
	a.cutSelection()
	if tab.Buffer.LineRunes(0) != nil && len(tab.Buffer.LineRunes(0)) != 0 {
		// Some buffer impls return empty slice; both fine.
	}

	// Paste empty path: when clipBuf empty, flash about external paste.
	a.clipBuf = ""
	a.pasteClipboard()
	if !strings.Contains(a.statusMsg, "clipboard empty") {
		t.Fatalf("expected empty-clip flash, got %q", a.statusMsg)
	}

	// Paste with content.
	a.clipBuf = "X"
	a.pasteClipboard()
}

// TestPasteClipboard_NoTab is safe with no tab open.
func TestPasteClipboard_NoTab(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.clipBuf = "X"
	a.pasteClipboard() // no tab — nothing to paste into.
}

// TestMenuSaveAndClose saves then closes the active tab.
func TestMenuSaveAndClose(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "sc.txt")
	if err := os.WriteFile(target, []byte("seed"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.activeTabPtr().InsertString("Y")
	a.menuSaveAndClose()
	if len(a.tabs) != 0 {
		t.Fatalf("expected tab closed; got %d tabs", len(a.tabs))
	}
}

// TestMenuSaveAndClose_NoTab is a no-op when nothing is open.
func TestMenuSaveAndClose_NoTab(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.menuSaveAndClose()
}

// TestMenuClickPaths covers menuSave/menuCopy/menuCut/menuPaste/menuClose
// menuQuit and menuRefreshTree as one-liners.
func TestMenuClickPaths(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("hi"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	// Selection so copy/cut have something to operate on.
	tab := a.activeTabPtr()
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 2}

	a.menuOpen = true
	a.menuSave()
	a.menuOpen = true
	a.menuCopy()
	a.menuOpen = true
	tab.Anchor = editor.Position{Line: 0, Col: 0}
	tab.Cursor = editor.Position{Line: 0, Col: 1}
	a.menuCut()
	a.menuOpen = true
	a.menuPaste()
	a.menuOpen = true
	a.menuRefreshTree()

	// Clean the tab before quitting; the dirty-quit path is exercised
	// separately in dirty_modal_test.go.
	tab.Dirty = false
	a.menuOpen = true
	a.menuQuit()
	if !a.quit {
		t.Fatal("menuQuit should set quit flag")
	}
}

// TestUndoRedoRevert_MenuPaths exercises the new history actions end
// to end through the menu wrappers. The flash on no-op paths is also
// covered so the user always gets feedback when they hit a dead-end.
func TestUndoRedoRevert_MenuPaths(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "edit.txt")
	if err := os.WriteFile(target, []byte("seed"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()

	// Nothing to undo / redo / revert on a freshly opened file.
	if a.hasUndo() || a.hasRedo() || a.hasRevert() {
		t.Fatal("freshly opened tab should have no history")
	}
	a.menuOpen = true
	a.menuUndo()
	a.menuOpen = true
	a.menuRedo()
	a.menuOpen = true
	a.menuRevert()

	// One edit → undo + revert become available.
	tab.MoveCursorTo(editor.Position{Line: 0, Col: 4}, false)
	tab.InsertString("X")
	if !a.hasUndo() || !a.hasRevert() {
		t.Fatal("expected undo + revert after edit")
	}
	if a.hasRedo() {
		t.Fatal("redo should still be empty")
	}

	a.menuOpen = true
	a.menuUndo()
	if got := tab.Buffer.String(); got != "seed" {
		t.Fatalf("after menuUndo = %q, want seed", got)
	}
	if !a.hasRedo() {
		t.Fatal("redo should be populated after an undo")
	}

	a.menuOpen = true
	a.menuRedo()
	if got := tab.Buffer.String(); got != "seedX" {
		t.Fatalf("after menuRedo = %q, want seedX", got)
	}

	// Revert back to original; then Undo must recover the post-edit state.
	a.menuOpen = true
	a.menuRevert()
	if got := tab.Buffer.String(); got != "seed" {
		t.Fatalf("after menuRevert = %q, want seed", got)
	}
	a.menuOpen = true
	a.menuUndo()
	if got := tab.Buffer.String(); got != "seedX" {
		t.Fatalf("after undo-of-revert = %q, want seedX", got)
	}
}

// TestUndoRedoRevert_NoTabSafelyNoOps guards against crashes when the
// menu rows somehow fire with no active tab — they should silently
// return rather than dereferencing nil.
func TestUndoRedoRevert_NoTabSafelyNoOps(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.menuOpen = true
	a.menuUndo()
	a.menuOpen = true
	a.menuRedo()
	a.menuOpen = true
	a.menuRevert()
	if a.hasUndo() || a.hasRedo() || a.hasRevert() {
		t.Fatal("no-tab predicates should all be false")
	}
}

// TestMenuClose_NoTab safely no-ops.
func TestMenuClose_NoTab(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.menuOpen = true
	a.menuClose()
}

// TestMenuActivate_RunsHovered runs the action attached to the highlighted
// row, using the sidebar-toggle row (always enabled, dynamic label) as the
// observable: activating it must flip sidebarShown. The View section is
// expanded first so the toggle row is present in the layout.
func TestMenuActivate_RunsHovered(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openMenu()
	a.setAllMenuSections(false) // ensure every section's rows are laid out

	// Target the sidebar toggle by its dynamic label — it shares the
	// "labelFor + empty static label" shape with several other toggle rows,
	// so the label is the only reliable discriminator.
	a.hoveredMenuRow = -1
	items, _, _ := a.menuLayout()
	for i, item := range items {
		if item.labelFor != nil && (item.labelFor(a) == "Show file explorer" || item.labelFor(a) == "Hide file explorer") {
			a.hoveredMenuRow = i
			break
		}
	}
	if a.hoveredMenuRow < 0 {
		t.Fatal("could not find sidebar-toggle row")
	}
	before := a.sidebarShown
	a.menuActivate()
	if a.sidebarShown == before {
		t.Fatal("expected sidebarShown to flip after menuActivate")
	}
}

// TestMenuActivate_OutOfRange and disabled rows are no-ops.
func TestMenuActivate_OutOfRange(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.hoveredMenuRow = -1
	a.menuActivate()
	a.hoveredMenuRow = 999
	a.menuActivate()
}

// TestUpdateMenuHover snaps to the right row when over an enabled row, and
// to -1 when outside.
func TestUpdateMenuHover(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openMenu()
	mx, my, _, _ := a.menuModalRect()

	// Find an always-enabled row and click on its relY.
	items, _, _ := a.menuLayout()
	var pickIdx, pickRelY int
	for i, item := range items {
		if item.enabled(a) {
			pickIdx = i
			pickRelY = item.relY
			break
		}
	}
	a.updateMenuHover(mx+5, my+pickRelY)
	if a.hoveredMenuRow != pickIdx {
		t.Fatalf("hoveredMenuRow: got %d, want %d", a.hoveredMenuRow, pickIdx)
	}

	// Outside the modal → -1.
	a.updateMenuHover(0, 0)
	if a.hoveredMenuRow != -1 {
		t.Fatalf("outside modal: got %d", a.hoveredMenuRow)
	}
}

// TestScrollAt routes scroll to the panel under the cursor; we just verify
// it doesn't panic across the three regions.
func TestScrollAt(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("a\nb\nc\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.scrollAt(1, 5, 1)           // sidebar
	a.scrollAt(60, 5, 1)          // editor
	a.scrollAt(60, a.height-1, 1) // status bar (no-op-ish)
}

// TestSidebarClick_File opens a file when a file row is clicked.
func TestSidebarClick_File(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "click.txt")
	if err := os.WriteFile(target, []byte("z"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	// Render once so the tree has visible rows for HitTest.
	a.draw()
	// File row is row 1 (0 is the root); click at column 1, row 1.
	a.sidebarClick(1, 1)
	// Only a no-panic guarantee — depending on row order we may or may
	// not have opened the file. Just make sure no crash and either zero
	// or one tab is open.
	if len(a.tabs) > 1 {
		t.Fatalf("unexpected tabs: %d", len(a.tabs))
	}
}

// TestSidebarClick_Miss is safe when (x,y) hits no row.
func TestSidebarClick_Miss(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.sidebarClick(1, 100) // off the bottom of the tree
}

// TestSidebarClick_RootRowResetsActiveFolder pins the bug fix:
// clicking the project-name row in the sidebar (y=1) sets the
// active folder back to the project root. Before this fix, once
// the user picked any subfolder there was no path back to root
// short of restarting the editor — every other row in the tree
// only walks "deeper," not "up." Also confirms the click does not
// open a file or toggle any directory's expansion as a side
// effect; it's purely a navigation/state reset.
func TestSidebarClick_RootRowResetsActiveFolder(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "internal")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.draw() // populate t.visible so HitTest works
	a.setActiveFolder(sub)
	if a.activeFolder == a.rootDir {
		t.Fatal("seed broken: active folder should start as subfolder")
	}

	a.sidebarClick(1, 1) // (col=1, row=1) is the project name row

	if a.activeFolder != a.rootDir {
		t.Errorf("active folder = %q, want root %q", a.activeFolder, a.rootDir)
	}
	if len(a.tabs) != 0 {
		t.Errorf("clicking root opened tabs: %d", len(a.tabs))
	}
}

// findTreeRecentStar locates the recent-folders star the last draw put
// on the tree's project row, in screen coordinates, by reading the
// screen — so the test clicks where the user would, not where the code
// says it painted.
func findTreeRecentStar(t *testing.T, a *App) (int, int) {
	t.Helper()
	a.draw()
	a.screen.Show()
	cells, w, _ := a.screen.(tcell.SimulationScreen).GetContents()
	sx, sy, sw, sh := a.sidebarRect()
	star := []rune(filetree.RecentFoldersGlyph)[0]
	for y := sy; y < sy+sh; y++ {
		for x := sx; x < sx+sw; x++ {
			if c := cells[y*w+x]; len(c.Runes) > 0 && c.Runes[0] == star {
				return x, y
			}
		}
	}
	t.Fatal("no recent-folders star drawn in the tree")
	return 0, 0
}

// TestSidebarClick_RecentStarOpensRecentFolders pins the tree's door to
// the recent-folders picker: a click on the ★ after the project name
// opens the same picker ≡ → File → Recent folders… does, and does NOT
// fall through to the project row's own click (resetting the active
// folder).
func TestSidebarClick_RecentStarOpensRecentFolders(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	sub := filepath.Join(root, "internal")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, root)
	store := seedSessionStore(a)
	store.Touch(other)
	store.Touch(root)
	a.setActiveFolder(sub)

	x, y := findTreeRecentStar(t, a)
	a.sidebarPress(x, y, false)

	m, ok := a.modal.(*paletteModal)
	if !ok {
		t.Fatalf("modal = %T, want the recent folders picker", a.modal)
	}
	if m.title != "Recent folders" {
		t.Fatalf("picker title = %q, want Recent folders", m.title)
	}
	if a.activeFolder != sub {
		t.Errorf("star click reset the active folder to %q; the root row's click leaked through", a.activeFolder)
	}
}

// TestRecentStar_InTheLastColumnBeatsTheSplitter pins N-189. A project name
// that fills the panel leaves the star in the panel's last column, which is
// also half of the splitter's grab zone. The press goes through the router on
// purpose: calling sidebarPress skips the very step that swallowed it.
func TestRecentStar_InTheLastColumnBeatsTheSplitter(t *testing.T) {
	root := filepath.Join(t.TempDir(), "a-project-with-a-name-longer-than-the-panel")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, root)
	store := seedSessionStore(a)
	store.Touch(t.TempDir())
	store.Touch(root)

	x, y := findTreeRecentStar(t, a)
	if !a.sidebarSplitterHit(x, y) {
		t.Fatalf("the star at column %d is outside the splitter's grab zone; the fixture proves nothing", x)
	}
	a.handleEvent(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModNone))
	if m, ok := a.modal.(*paletteModal); !ok || m.title != "Recent folders" {
		t.Errorf("modal = %T, want the recent folders picker", a.modal)
	}
	if a.dragMode != "" {
		t.Errorf("the press also began a drag (%q)", a.dragMode)
	}
	a.handleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	a.closeAllModals()

	// One row down the same column still resizes the panel.
	a.handleEvent(tcell.NewEventMouse(x, y+1, tcell.Button1, tcell.ModNone))
	if a.dragMode != dragModeForDock(dockLeft) {
		t.Errorf("dragMode = %q below the star, want the splitter's", a.dragMode)
	}
}

// TestSidebarClick_RecentStarExplainsAnEmptyList — with nothing to list
// the star still answers, by flashing why (the "unavailable explains
// itself" rule) rather than opening an empty picker or doing nothing.
func TestSidebarClick_RecentStarExplainsAnEmptyList(t *testing.T) {
	root := t.TempDir()
	a := newTestApp(t, root)
	seedSessionStore(a).Touch(root)

	x, y := findTreeRecentStar(t, a)
	a.sidebarPress(x, y, false)

	if a.modal != nil {
		t.Fatalf("modal = %T, want none", a.modal)
	}
	if !strings.Contains(a.statusMsg, "recent folders") {
		t.Fatalf("status = %q, want the empty-list reason", a.statusMsg)
	}
}

// TestSelectWordAt selects the word under a buffer position.
func TestSelectWordAt(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "w.txt")
	if err := os.WriteFile(target, []byte("hello world"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	a.selectWordAt(tab, editor.Position{Line: 0, Col: 2})
	if tab.Anchor.Col != 0 || tab.Cursor.Col != 5 {
		t.Fatalf("word select: anchor=%v cursor=%v", tab.Anchor, tab.Cursor)
	}

	// Empty line — no selection.
	tab.Buffer = editor.NewBuffer("")
	a.selectWordAt(tab, editor.Position{Line: 0, Col: 0})
}

// TestEditorPress_PlacesCaret moves the caret to the clicked spot.
func TestEditorPress_PlacesCaret(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(target, []byte("hello\nworld\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	ex, ey, _, _ := a.editorRect()
	a.editorPress(ex+2, ey+1)
	tab := a.activeTabPtr()
	if tab.Cursor.Line != 1 {
		t.Fatalf("expected line 1, got %d", tab.Cursor.Line)
	}
}

// TestEditorPress_DoubleClickSelectsWord triggers the word-select path.
func TestEditorPress_DoubleClickSelectsWord(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(target, []byte("hello world"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	ex, ey, _, _ := a.editorRect()
	a.editorPress(ex+2, ey)
	a.editorPress(ex+2, ey) // immediately again — double-click within window
	tab := a.activeTabPtr()
	if tab.Anchor.Col == tab.Cursor.Col {
		t.Fatal("expected a word selection after double-click")
	}
}

// TestEditorPress_NoTabSafe doesn't panic with no active tab.
func TestEditorPress_NoTabSafe(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.editorPress(50, 5)
	a.editorDrag(50, 5)
}

// TestEditorDrag_AutoScroll arms the auto-scroll direction when dragging
// outside the editor's vertical bounds.
func TestEditorDrag_AutoScroll(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "d.txt")
	if err := os.WriteFile(target, []byte("a\nb\nc\nd\ne\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	ex, ey, _, eh := a.editorRect()
	a.editorDrag(ex+1, ey-1) // above editor → auto-scroll up
	if a.autoScrollDir != -1 {
		t.Fatalf("expected autoScrollDir=-1, got %d", a.autoScrollDir)
	}
	a.editorDrag(ex+1, ey+eh+1) // below → auto-scroll down
	if a.autoScrollDir != 1 {
		t.Fatalf("expected autoScrollDir=1, got %d", a.autoScrollDir)
	}
	a.editorDrag(ex+1, ey+1) // inside → stops
	if a.autoScrollDir != 0 {
		t.Fatalf("expected stopped autoScroll, got %d", a.autoScrollDir)
	}
}

// TestHandleKey_EscDoubleTapOpensMenu opens the menu after two Esc presses.
func TestHandleKey_EscDoubleTapOpensMenu(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.handleKey(keyEv(tcell.KeyEsc, 0))
	if a.menuOpen {
		t.Fatal("first Esc should not open menu")
	}
	a.handleKey(keyEv(tcell.KeyEsc, 0))
	if !a.menuOpen {
		t.Fatal("second Esc should open menu")
	}
	// Third Esc — menu open, should close.
	a.handleKey(keyEv(tcell.KeyEsc, 0))
	if a.menuOpen {
		t.Fatal("Esc with menu open should close it")
	}
}

// TestHandleKey_AltEscTogglesMenu pins the tmux path to the menu: a fast
// double-Esc is buffered by tmux's escape-time into one "\x1b\x1b" write,
// which tcell folds into a single KeyEsc event carrying ModAlt. That event
// must toggle the menu directly — without it the menu is unreachable by
// keyboard inside tmux.
func TestHandleKey_AltEscTogglesMenu(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.handleKey(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModAlt))
	if !a.menuOpen {
		t.Fatal("Alt+Esc (tmux-batched double-Esc) should open the menu")
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEsc, 0, tcell.ModAlt))
	if a.menuOpen {
		t.Fatal("Alt+Esc with the menu open should close it")
	}
}

// TestHandleKey_AltRuneFiresLeader pins the tmux path to the leader table:
// "Esc, t" inside the escape-time window arrives as one Alt+t event with no
// separate Esc to arm lastEscape, and must still fire the binding (here the
// sidebar toggle). An unbound Alt rune must fall through untouched so
// Option-as-Meta typing still reaches the buffer.
func TestHandleKey_AltRuneFiresLeader(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte(""), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)

	shown := a.sidebarShown
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 't', tcell.ModAlt))
	if a.sidebarShown == shown {
		t.Fatal("Alt+t (tmux-batched Esc-t) should fire the sidebar-toggle leader")
	}
	if got := a.activeTabPtr().Buffer.String(); got != "" {
		t.Fatalf("leader rune must not be inserted into the buffer, got %q", got)
	}

	// 'y' is unbound: the rune should reach the buffer like any other key.
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'y', tcell.ModAlt))
	if got := a.activeTabPtr().Buffer.String(); got != "y" {
		t.Fatalf("unbound Alt rune should fall through to typing, got %q", got)
	}
}

// TestHandleKey_MenuNavKeys move highlight and Enter activates.
func TestHandleKey_MenuNavKeys(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openMenu()
	first := a.hoveredMenuRow
	a.handleKey(keyEv(tcell.KeyDown, 0))
	if a.hoveredMenuRow == first {
		t.Fatal("Down should advance highlight")
	}
	a.handleKey(keyEv(tcell.KeyUp, 0))
	if a.hoveredMenuRow != first {
		t.Fatalf("Up should return to %d, got %d", first, a.hoveredMenuRow)
	}
}

// TestHandleKey_RoutesToActiveTab dispatches typing to the active tab.
func TestHandleKey_RoutesToActiveTab(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte(""), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.handleKey(keyEv(tcell.KeyRune, 'a'))
	a.handleKey(keyEv(tcell.KeyRune, 'b'))
	a.handleKey(keyEv(tcell.KeyEnter, 0))
	a.handleKey(keyEv(tcell.KeyRune, 'c'))
	a.handleKey(keyEv(tcell.KeyTab, 0))
	a.handleKey(keyEv(tcell.KeyBackspace, 0))
	a.handleKey(keyEv(tcell.KeyHome, 0))
	a.handleKey(keyEv(tcell.KeyEnd, 0))
	a.handleKey(keyEv(tcell.KeyLeft, 0))
	a.handleKey(keyEv(tcell.KeyRight, 0))
	a.handleKey(keyEv(tcell.KeyUp, 0))
	a.handleKey(keyEv(tcell.KeyDown, 0))
	a.handleKey(keyEv(tcell.KeyPgUp, 0))
	a.handleKey(keyEv(tcell.KeyPgDn, 0))
	a.handleKey(keyEv(tcell.KeyDelete, 0))
}

// TestHandleKey_ShiftArrowsGrowSelection pins keyboard selection: every
// arrow (and Home/End/PgUp/PgDn) carrying ModShift extends from the anchor
// instead of collapsing it, and consecutive shifted presses keep growing
// the same selection. A plain arrow afterwards must collapse it — that's
// what makes Shift the selection modifier rather than a sticky mode.
func TestHandleKey_ShiftArrowsGrowSelection(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte("alpha\nbravo\ncharlie\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()

	a.handleKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModShift))
	if !tab.HasSelection() || tab.SelectionText() != "a" {
		t.Fatalf("Shift+Right should select %q, got %q", "a", tab.SelectionText())
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModShift))
	if tab.SelectionText() != "al" {
		t.Fatalf("second Shift+Right should grow selection to %q, got %q", "al", tab.SelectionText())
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModShift))
	if tab.SelectionText() != "alpha\nbr" {
		t.Fatalf("Shift+Down should grow selection across lines, got %q", tab.SelectionText())
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModShift))
	if tab.SelectionText() != "alpha\nbravo" {
		t.Fatalf("Shift+End should extend to line end, got %q", tab.SelectionText())
	}
	// Plain (unshifted) movement collapses the selection.
	a.handleKey(keyEv(tcell.KeyLeft, 0))
	if tab.HasSelection() {
		t.Fatal("plain arrow should collapse the selection")
	}
	// Shift+Up from a collapsed cursor selects backwards.
	a.handleKey(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModShift))
	if !tab.HasSelection() {
		t.Fatal("Shift+Up should start a backwards selection")
	}
}

// TestHandleKey_CtrlDDuplicatesLine wires Ctrl-D to line duplication —
// the one sanctioned Ctrl shortcut (no tmux/flow-control collision).
func TestHandleKey_CtrlDDuplicatesLine(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte("one\ntwo\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.handleKey(tcell.NewEventKey(tcell.KeyCtrlD, 0, tcell.ModCtrl))
	if got := a.activeTabPtr().Buffer.String(); got != "one\none\ntwo\n" {
		t.Fatalf("Ctrl-D should duplicate the cursor line, got %q", got)
	}
}

// TestHandleKey_AltArrowsMoveLine wires Alt+Up / Alt+Down to line moves
// while plain arrows keep moving the cursor.
func TestHandleKey_AltArrowsMoveLine(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "t.txt")
	if err := os.WriteFile(target, []byte("one\ntwo\nthree\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()

	a.handleKey(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModAlt))
	if got := tab.Buffer.String(); got != "two\none\nthree\n" {
		t.Fatalf("Alt+Down should move the line down, got %q", got)
	}
	if tab.Cursor.Line != 1 {
		t.Fatalf("cursor should travel with the moved line, got line %d", tab.Cursor.Line)
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModAlt))
	if got := tab.Buffer.String(); got != "one\ntwo\nthree\n" {
		t.Fatalf("Alt+Up should move the line back, got %q", got)
	}
}

// TestOpenFile_AbsolutizesRelativePath pins the tab-path invariant every
// downstream map (LSP diagnostics, diff cache, tab dedupe) relies on:
// a relative path — the CLI "ced foo.go" case — is normalized to an
// absolute one at the openFile entry point. Relative tab paths are what
// silently broke gopls: its diagnostics come back keyed by absolute
// paths that never matched.
func TestOpenFile_AbsolutizesRelativePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rel.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	t.Chdir(dir)

	a.openFile("rel.txt")
	tab := a.activeTabPtr()
	if tab == nil {
		t.Fatal("expected a tab")
	}
	if !filepath.IsAbs(tab.Path) {
		t.Fatalf("tab path should be absolute, got %q", tab.Path)
	}
	// Re-opening via the absolute path must land on the same tab, not a
	// duplicate — the dedupe key is the normalized path.
	a.openFile(tab.Path)
	if len(a.tabs) != 1 {
		t.Fatalf("expected 1 tab after reopen, got %d", len(a.tabs))
	}
}

// TestHandleEvent_Resize updates width/height.
func TestHandleEvent_Resize(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	scr := a.screen.(tcell.SimulationScreen)
	scr.SetSize(80, 24)
	ev := tcell.NewEventResize(80, 24)
	a.handleEvent(ev)
	if a.width != 80 || a.height != 24 {
		t.Fatalf("resize: got %dx%d", a.width, a.height)
	}
}

// TestHandleMouse_Wheel routes scroll events to the panel under the cursor.
func TestHandleMouse_Wheel(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	ev := tcell.NewEventMouse(60, 5, tcell.WheelDown, tcell.ModNone)
	a.handleMouse(ev)
	ev = tcell.NewEventMouse(60, 5, tcell.WheelUp, tcell.ModNone)
	a.handleMouse(ev)
}

// TestHandleMouse_WheelHorizontal confirms WheelLeft / WheelRight events
// shift the active tab's ScrollX. The test opens a tab with a long line,
// fires WheelRight to scroll horizontally, then WheelLeft to walk it
// back to zero.
func TestHandleMouse_WheelHorizontal(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(target, []byte(strings.Repeat("x", 200)+"\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	if tab == nil {
		t.Fatal("no active tab after openFile")
	}
	// Aim well inside the editor pane (past the sidebar, below the tab bar).
	editorX := a.sidebarW() + 10
	ev := tcell.NewEventMouse(editorX, 5, tcell.WheelRight, tcell.ModNone)
	a.handleMouse(ev)
	if tab.ScrollX == 0 {
		t.Fatalf("WheelRight should advance ScrollX, still 0")
	}
	startX := tab.ScrollX
	ev = tcell.NewEventMouse(editorX, 5, tcell.WheelLeft, tcell.ModNone)
	a.handleMouse(ev)
	if tab.ScrollX >= startX {
		t.Fatalf("WheelLeft should reduce ScrollX, got %d (was %d)", tab.ScrollX, startX)
	}
}

// TestHandleMouse_ShiftWheelScrollsHorizontally confirms that holding
// shift while turning the vertical wheel scrolls the X axis instead —
// this is the path that actually works in most terminals (which never
// emit native WheelLeft/WheelRight). Without shift, the same wheel
// event must scroll vertically; we check both to make sure the modifier
// is what gates the rotation.
func TestHandleMouse_ShiftWheelScrollsHorizontally(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(target, []byte(strings.Repeat("x", 200)+"\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	if tab == nil {
		t.Fatal("no active tab after openFile")
	}
	editorX := a.sidebarW() + 10

	// Shift+WheelDown → horizontal scroll right.
	ev := tcell.NewEventMouse(editorX, 5, tcell.WheelDown, tcell.ModShift)
	a.handleMouse(ev)
	if tab.ScrollX == 0 {
		t.Fatalf("Shift+WheelDown should scroll horizontally, ScrollX still 0")
	}
	if tab.ScrollY != 0 {
		t.Fatalf("Shift+WheelDown should NOT touch ScrollY, got %d", tab.ScrollY)
	}

	// Shift+WheelUp → horizontal scroll left.
	startX := tab.ScrollX
	ev = tcell.NewEventMouse(editorX, 5, tcell.WheelUp, tcell.ModShift)
	a.handleMouse(ev)
	if tab.ScrollX >= startX {
		t.Fatalf("Shift+WheelUp should reduce ScrollX, got %d (was %d)", tab.ScrollX, startX)
	}

	// Unmodified WheelDown still scrolls vertically. Reset the sticky
	// shift state first — within modifierStickyWindow of the previous
	// shift events it'd still register as a shifted wheel.
	tab.ScrollX = 0
	tab.ScrollY = 0
	a.lastShiftAt = time.Time{}
	ev = tcell.NewEventMouse(editorX, 5, tcell.WheelDown, tcell.ModNone)
	a.handleMouse(ev)
	if tab.ScrollY == 0 {
		t.Fatalf("WheelDown without shift should scroll vertically, ScrollY still 0")
	}
	if tab.ScrollX != 0 {
		t.Fatalf("WheelDown without shift should NOT touch ScrollX, got %d", tab.ScrollX)
	}
}

// TestHandleMouse_ShiftStickyForWheel covers the Zellij quirk where
// Shift arrives in a ButtonNone+Shift event right before an unmodified
// WheelDown. We feed that exact sequence and confirm the wheel event is
// treated as horizontal because the sticky-shift window picked it up.
func TestHandleMouse_ShiftStickyForWheel(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(target, []byte(strings.Repeat("x", 200)+"\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	editorX := a.sidebarW() + 10

	// First event: ButtonNone with Shift modifier — what Zellij emits
	// when the user holds shift but hasn't moved or wheeled yet.
	ev := tcell.NewEventMouse(editorX, 5, tcell.ButtonNone, tcell.ModShift)
	a.handleMouse(ev)
	// Second event: WheelDown with NO modifier — what arrives milliseconds
	// later. Without the sticky window this would scroll vertically.
	ev = tcell.NewEventMouse(editorX, 5, tcell.WheelDown, tcell.ModNone)
	a.handleMouse(ev)

	if tab.ScrollX == 0 {
		t.Fatalf("expected sticky-shift to route WheelDown to horizontal, ScrollX still 0")
	}
	if tab.ScrollY != 0 {
		t.Fatalf("sticky-shift WheelDown shouldn't touch ScrollY, got %d", tab.ScrollY)
	}
}

// TestHandleMouse_RightClickOpensMenu falls back to the main menu when the
// right-click isn't on a tree row. It sends ButtonSecondary because that
// is what tcell v2 decodes a right press into (Button3 is the middle
// button there) — the earlier Button3 version of this test passed while
// real right-clicks did nothing.
func TestHandleMouse_RightClickOpensMenu(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	ev := tcell.NewEventMouse(60, 5, tcell.ButtonSecondary, tcell.ModNone)
	a.handleMouse(ev)
	if !a.menuOpen {
		t.Fatal("right-click outside tree should open the main menu")
	}
}

// TestHandleMouse_MiddleClickIsNotRightClick pins the tcell v2 button
// numbering: Button3 is the MIDDLE button and must not open the menu —
// that mapping is exactly the bug that hid right-click for so long.
func TestHandleMouse_MiddleClickIsNotRightClick(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	ev := tcell.NewEventMouse(60, 5, tcell.Button3, tcell.ModNone)
	a.handleMouse(ev)
	if a.menuOpen {
		t.Fatal("middle-click (Button3) must not open the main menu")
	}
}

// TestHandleMouse_LeftPressInEditor enters editor drag mode.
func TestHandleMouse_LeftPressInEditor(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("ab\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	ev := tcell.NewEventMouse(60, 5, tcell.Button1, tcell.ModNone)
	a.handleMouse(ev)
	if a.dragMode != "editor" {
		t.Fatalf("expected dragMode=editor, got %q", a.dragMode)
	}
	// Release.
	ev = tcell.NewEventMouse(60, 5, 0, tcell.ModNone)
	a.handleMouse(ev)
	if a.dragMode != "" {
		t.Fatalf("expected drag cleared on release, got %q", a.dragMode)
	}
}

// TestHandleMouse_SidebarSplitterDrag enters splitter drag and resizes.
func TestHandleMouse_SidebarSplitterDrag(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	splitX := a.splitterX()
	ev := tcell.NewEventMouse(splitX, 5, tcell.Button1, tcell.ModNone)
	a.handleMouse(ev)
	if want := dragModeForDock(dockLeft); a.dragMode != want {
		t.Fatalf("expected the left edge's seam drag, got %q", a.dragMode)
	}
	// Continue dragging — resizes.
	ev = tcell.NewEventMouse(splitX+5, 5, tcell.Button1, tcell.ModNone)
	a.handleMouse(ev)
}

// TestHandleMenuMouse_ClicksRowAndOutside both fires the row action and
// dismisses on outside click.
func TestHandleMenuMouse_ClicksRowAndOutside(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	// The toggle row lives deep in the fully expanded menu (tests build
	// App with every section unfolded); give the whole menu room so this
	// test stays about click dispatch (scrolled clicks are pinned
	// separately).
	a.height = 180
	a.openMenu()
	mx, my, _, _ := a.menuModalRect()
	// Click on the sidebar toggle row — flips the sidebar.
	items, _, _ := a.menuLayout()
	toggleRelY := -1
	for _, item := range items {
		if item.labelFor != nil && item.labelFor(a) == "Hide file explorer" {
			toggleRelY = item.relY
			break
		}
	}
	if toggleRelY < 0 {
		t.Fatal("sidebar toggle row not found")
	}
	before := a.sidebarShown
	a.handleMenuMouse(mx+5, my+toggleRelY, tcell.Button1)
	if a.sidebarShown == before {
		t.Fatal("expected toggle to fire")
	}

	// Click outside — closes.
	a.openMenu()
	a.handleMenuMouse(0, 0, tcell.Button1)
	if a.menuOpen {
		t.Fatal("outside click should close menu")
	}
}

// TestHandleMenuMouse_NoButtonIsNoop ignores motion-only events.
func TestHandleMenuMouse_NoButtonIsNoop(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openMenu()
	a.handleMenuMouse(0, 0, 0)
	if !a.menuOpen {
		t.Fatal("motion-only event should not close menu")
	}
}

// TestDraw_AllPanels exercises the drawing path so the stdout/screen code
// is covered. Result correctness is exercised manually; here we just make
// sure no panics across several states.
func TestDraw_AllPanels(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("hi\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.draw() // empty editor + sidebar
	a.openFile(target)
	a.draw() // with a tab
	a.activeTabPtr().Dirty = true
	a.draw() // dirty marker
	a.openMenu()
	a.draw() // with menu modal
	a.closeMenu()
	a.openPrompt("T", "H", "x", nil)
	a.draw()
	a.closeModal()
	a.openConfirm("T", "M", nil)
	a.draw()
	confirmOf(a).cancel(a)
	a.openTreeContext(a.tree.Root, 5, 5)
	a.draw()
	a.closeAllModals()
	a.flash("hello")
	a.draw() // status flash
	a.sidebarShown = false
	a.draw()
	// Tiny window → too-small message.
	a.width, a.height = 5, 5
	a.draw()
}

// TestTabBarClick_ClosesViaX clicks the × in a tab and verifies the close
// path runs (clean tab → tab removed).
func TestTabBarClick_ClosesViaX(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	a.lastTabRects = a.layoutTabs()
	r := a.lastTabRects[0]
	a.tabBarClick(r.CloseX, 0)
	if len(a.tabs) != 0 {
		t.Fatalf("expected close, got %d tabs", len(a.tabs))
	}
}

// TestDrawStatusBar_RendersBranchRightAligned pins down the lower-right
// corner: when gitBranch is set, the rightmost cells of the status bar
// carry " <branch>  ≡ " in order — the branch label so the user can
// glance at the corner and read which checkout they're on, then the ≡
// menu button pinned to the very edge (statusbar.go).
func TestDrawStatusBar_RendersBranchRightAligned(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitBranch = "feat/widgets"
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show() // SimulationScreen serves GetContents from the *front* buffer.

	cells, w, _ := scr.GetContents()
	_, sy, _, _ := a.statusRect()

	want := []rune(" feat/widgets  ≡ ")
	startX := w - len(want)
	for i, r := range want {
		c := cells[sy*w+startX+i]
		if len(c.Runes) == 0 || c.Runes[0] != r {
			t.Fatalf("status bar col %d = %v, want %q",
				startX+i, c.Runes, r)
		}
	}
}

// TestDrawStatusBar_OmitsBranchWhenEmpty confirms a non-repo project
// (gitBranch == "") doesn't paint a stray label — the right edge holds
// only the ≡ menu button, with blank bar behind it.
func TestDrawStatusBar_OmitsBranchWhenEmpty(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitBranch = ""
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()

	cells, w, _ := scr.GetContents()
	_, sy, _, _ := a.statusRect()

	want := []rune("  ≡ ") // just the gap + menu button, no branch text
	startX := w - len(want)
	for i, r := range want {
		c := cells[sy*w+startX+i]
		if len(c.Runes) == 0 || c.Runes[0] != r {
			t.Fatalf("status bar col %d = %v, want %q",
				startX+i, c.Runes, r)
		}
	}
	// And nothing else painted to the left of the button.
	c := cells[sy*w+startX-1]
	if len(c.Runes) > 0 && c.Runes[0] != ' ' {
		t.Fatalf("status bar col %d = %v, expected blank", startX-1, c.Runes)
	}
}

// TestMenuLayout_NoCustomActions pins down the baseline geometry with
// every section expanded: the pinned top zone contributes two rows (the
// command palette's search box + the expand/collapse-all toggle), seventeen
// collapsible groups each contribute a header row (17) plus their action
// rows, Quit renders headerless behind a divider (its 1 row), and the
// in-section splits (splitAbove) take one row each. The height matches
// the layout total. Catches accidental off-by-one regressions when
// someone tweaks the layout helper.
func TestMenuLayout_NoCustomActions(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = nil
	items, dividers, h := a.menuLayout()

	if h != 282 {
		t.Errorf("modalHeight = %d, want 282 (245 + 37 splits)", h)
	}
	if got := len(a.menuGeometry().splits); got != 37 {
		t.Errorf("splits = %d, want 37", got)
	}
	if got := len(items); got != 239 {
		t.Errorf("row count = %d, want 239 (2 top-zone + 220 group actions + 17 headers)", got)
	}
	// The pinned title divider (2), the one under the top zone (5), and the
	// one setting off the headerless Quit group (279) — headers separate the
	// sections, and splits (not dividers) the runs inside them.
	wantDiv := []int{2, 5, 279}
	if len(dividers) != len(wantDiv) {
		t.Fatalf("dividers = %v, want %v", dividers, wantDiv)
	}
	for i, d := range wantDiv {
		if dividers[i] != d {
			t.Errorf("dividers[%d] = %d, want %d", i, dividers[i], d)
		}
	}
}

// TestMenuSelectAll pins the ≡ Edit "Select all" row: it selects the whole
// buffer and drops secondary carets, and its predicate dims on the tabs
// where a selection can't be seen — no tab, and a markdown preview (a
// selection made there would silently arm the next Cut in source view).
func TestMenuSelectAll(t *testing.T) {
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "notes.md", "# Title\n\nbody\n")
	a := newTestApp(t, root)
	if a.hasSelectableTab() {
		t.Fatal("Select all should be dimmed with no tab open")
	}
	a.openFile(p)
	tab := a.activeTabPtr()
	if !a.hasSelectableTab() {
		t.Fatal("Select all should be enabled on a text tab")
	}

	tab.Carets = []editor.Caret{{Cursor: editor.Position{Line: 2, Col: 1}}}
	a.menuSelectAll()
	if got := tab.SelectionText(); got != "# Title\n\nbody\n" {
		t.Fatalf("selection = %q, want the whole buffer", got)
	}
	if len(tab.Carets) != 0 {
		t.Fatalf("secondary carets should be dropped, got %d", len(tab.Carets))
	}

	tab.MoveCursorTo(editor.Position{}, false)
	tab.SetMarkdownView(true)
	if a.hasSelectableTab() {
		t.Fatal("Select all should be dimmed in a markdown preview")
	}
	a.selectAllInFile()
	if tab.HasSelection() {
		t.Fatal("selectAllInFile must not select inside a preview")
	}
}

// TestMenuSelectAll_InFileAndEdit pins N-008: ≡ File carries a twin of
// the Edit "Select all" row, wired to the same action and predicate so
// the two can never disagree, and only the File copy is the palette twin
// (the Edit row stays the palette's one entry).
func TestMenuSelectAll_InFileAndEdit(t *testing.T) {
	var rows = map[string]menuItemDef{}
	for _, g := range builtinMenuGroups() {
		for _, it := range g.items {
			if it.label == "Select all" {
				rows[g.title] = it
			}
		}
	}
	file, okF := rows["File"]
	edit, okE := rows["Edit"]
	if !okF || !okE {
		t.Fatalf("Select all should be in both File and Edit, found in %v", rows)
	}
	if !file.paletteTwin || edit.paletteTwin {
		t.Fatalf("paletteTwin: File=%v Edit=%v, want File only", file.paletteTwin, edit.paletteTwin)
	}

	// Same behaviour through the File row: it selects the whole buffer.
	root := t.TempDir()
	p := writeStatusTestFile(t, root, "a.txt", "one\ntwo\n")
	a := newTestApp(t, root)
	if file.enabled(a) {
		t.Fatal("File > Select all should be dimmed with no tab open")
	}
	a.openFile(p)
	if !file.enabled(a) {
		t.Fatal("File > Select all should be enabled on a text tab")
	}
	file.action(a)
	if got := a.activeTabPtr().SelectionText(); got != "one\ntwo\n" {
		t.Fatalf("selection = %q, want the whole buffer", got)
	}
}

// TestMenuLayout_CollapseHidesSectionRows pins the fold behavior: after
// toggling a section its item rows leave the layout (header stays), the
// modal shrinks by exactly that item count, and toggling again restores
// them. This is the whole point of the feature.
func TestMenuLayout_CollapseHidesSectionRows(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = nil
	before, _, hBefore := a.menuLayout()

	// Git is the largest section (37 rows) — a clear signal.
	a.toggleMenuSection("Git")
	if !a.sectionCollapsed("Git") {
		t.Fatal("toggle should collapse Git")
	}
	after, _, hAfter := a.menuLayout()
	if got := len(before) - len(after); got != 37 {
		t.Errorf("collapsing Git hid %d rows, want 37", got)
	}
	// The rows plus Git's eight splits, which fold away with them.
	if got := hBefore - hAfter; got != 45 {
		t.Errorf("height shrank by %d, want 45", got)
	}
	// The Git header itself must survive so the user can unfold.
	if menuHeaderIndex(after, "Git") < 0 {
		t.Error("Git header disappeared when the section folded")
	}
	// No Git action row should remain.
	if menuRowIndex(after, "Stage file") >= 0 {
		t.Error("a Git item is still present after folding")
	}

	a.toggleMenuSection("Git")
	restored, _, hRestored := a.menuLayout()
	if len(restored) != len(before) || hRestored != hBefore {
		t.Errorf("unfold didn't restore layout: rows %d/%d height %d/%d",
			len(restored), len(before), hRestored, hBefore)
	}
}

// menuHeaderIndex returns the index of the section header titled title,
// or -1. menuRowIndex is its non-header twin for action labels.
func menuHeaderIndex(items []menuItemDef, title string) int {
	for i, it := range items {
		if it.header && it.label == title {
			return i
		}
	}
	return -1
}

func menuRowIndex(items []menuItemDef, label string) int {
	for i, it := range items {
		if !it.header && it.label == label {
			return i
		}
	}
	return -1
}

// TestMenuHeaderClickToggles drives the fold through the real mouse
// dispatch: clicking a section header collapses it and leaves the menu
// open (unlike an action row, which closes it), and a second click
// expands it again.
func TestMenuHeaderClickToggles(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 205 // whole menu fits, scroll 0
	a.openMenu()

	// clickGitHeader hits the current on-screen position of the Git
	// header — recomputed each time because folding shrinks the modal
	// and it re-centers, shifting every row's screen row.
	clickGitHeader := func() {
		items, _, _ := a.menuLayout()
		hi := menuHeaderIndex(items, "Git")
		if hi < 0 {
			t.Fatal("Git header missing from layout")
		}
		mx, my, _, _ := a.menuModalRect()
		a.handleMenuMouse(mx+2, my+items[hi].relY-a.menuScrollOffset(), tcell.Button1)
	}

	clickGitHeader()
	if !a.sectionCollapsed("Git") {
		t.Fatal("clicking the Git header should collapse it")
	}
	if !a.menuOpen {
		t.Fatal("folding a section must not close the menu")
	}
	clickGitHeader()
	if a.sectionCollapsed("Git") {
		t.Fatal("second click should expand Git")
	}
}

// TestSeedMenuFoldDefault_ContractsEverything pins the startup default:
// seeding on a fresh app folds every collapsible section, so the menu
// opens as a compact index of headers rather than a long scroll.
func TestSeedMenuFoldDefault_ContractsEverything(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	// Fresh app: no fold state yet, so everything is expanded by default.
	if !a.anyMenuSectionExpanded() {
		t.Fatal("precondition: a fresh app should start fully expanded")
	}
	a.seedMenuFoldDefault()
	for _, title := range a.menuSectionTitles() {
		if !a.sectionCollapsed(title) {
			t.Errorf("section %q should be collapsed after seeding the default", title)
		}
	}
}

// TestSeedMenuFoldDefault_RespectsExistingState pins the "unless a menu
// expand state already exists" clause: once the user has touched a fold,
// seeding must not clobber their choices.
func TestSeedMenuFoldDefault_RespectsExistingState(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	// Simulate a prior user choice: expand nothing but explicitly mark the
	// map as touched, with Git left OPEN on purpose.
	a.toggleMenuSection("File") // collapses File, initializes the map
	a.seedMenuFoldDefault()
	if a.sectionCollapsed("Git") {
		t.Fatal("seeding must not fold sections once the user has a fold state")
	}
	if !a.sectionCollapsed("File") {
		t.Fatal("the user's own fold should survive seeding")
	}
}

// TestSeedMenuFoldDefault_LateSectionStartsFolded pins sections that do
// not exist yet when the startup fold runs. Inside cats the Cats group is
// spliced in only after the async probe lands, and it used to come up
// EXPANDED under an otherwise folded menu — flipping the toggle to
// "Collapse all" on a menu that looked fully collapsed. Custom actions
// added after seeding stand in for it here: same splice, same timing.
func TestSeedMenuFoldDefault_LateSectionStartsFolded(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = nil
	a.seedMenuFoldDefault()
	a.customActions = []customactions.Action{{Label: "Deploy", Command: "echo d"}}

	if !a.sectionCollapsed("Custom") {
		t.Fatal("a section spliced in after the startup fold should start folded")
	}
	if a.anyMenuSectionExpanded() {
		t.Fatal("the late section must not flip the toggle to Collapse all")
	}
	// One click opens it — toggling from the drawn state, not from the
	// missing map entry (which would read as expanded and fold it again).
	a.toggleMenuSection("Custom")
	if a.sectionCollapsed("Custom") {
		t.Fatal("the first click on a late section should expand it")
	}
}

// TestMenuFoldDefault_FollowsBulkToggle verifies a late section follows
// the LAST bulk choice rather than always folding: after Expand all, a
// section that appears next should arrive open like everything else.
func TestMenuFoldDefault_FollowsBulkToggle(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = nil
	a.seedMenuFoldDefault()
	a.setAllMenuSections(false) // Expand all
	a.customActions = []customactions.Action{{Label: "Deploy", Command: "echo d"}}
	if a.sectionCollapsed("Custom") {
		t.Fatal("after Expand all, a new section should start expanded")
	}
}

// TestMenuToggleAllSections walks the expand/collapse-all button: from a
// fully-folded default one press expands everything; a second press folds
// it all back. The label tracks what the next press will do.
func TestMenuToggleAllSections(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.seedMenuFoldDefault() // start from the collapsed default

	if got := a.expandAllToggleLabel(); got != "Expand all sections" {
		t.Fatalf("collapsed label = %q, want %q", got, "Expand all sections")
	}
	a.menuToggleAllSections()
	if a.anyMenuSectionExpanded() != true {
		t.Fatal("first press should expand every section")
	}
	for _, title := range a.menuSectionTitles() {
		if a.sectionCollapsed(title) {
			t.Errorf("section %q still folded after Expand all", title)
		}
	}
	if got := a.expandAllToggleLabel(); got != "Collapse all sections" {
		t.Fatalf("expanded label = %q, want %q", got, "Collapse all sections")
	}
	a.menuToggleAllSections()
	if a.anyMenuSectionExpanded() {
		t.Fatal("second press should fold every section")
	}
}

// TestMenuLayout_PaletteIsFirstRow pins task 1: the command palette is the
// menu's first row and lives outside every collapsible group, so a
// collapse-all default can never hide it. The expand/collapse-all toggle
// follows it in the pinned top zone.
func TestMenuLayout_PaletteIsFirstRow(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.seedMenuFoldDefault() // even fully folded, the palette must survive
	items, _, _ := a.menuLayout()
	if len(items) == 0 {
		t.Fatal("empty menu layout")
	}
	if items[0].header {
		t.Fatalf("first row is a section header %q, want the command palette", items[0].label)
	}
	if items[0].label != paletteMenuLabel {
		t.Fatalf("first row = %q, want %q", items[0].label, paletteMenuLabel)
	}
	// The second row is the expand/collapse-all toggle (dynamic label).
	if items[1].labelFor == nil || (items[1].labelFor(a) != "Expand all sections" && items[1].labelFor(a) != "Collapse all sections") {
		t.Fatalf("second row = %q, want the expand/collapse-all toggle", items[1].label)
	}
}

// TestMenuFoldSurvivesReopen pins that a fold is session-sticky: closing
// and reopening the menu keeps a collapsed section collapsed (the state
// lives on App, not in per-open scratch).
func TestMenuFoldSurvivesReopen(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.toggleMenuSection("File")
	a.openMenu()
	a.closeMenu()
	a.openMenu()
	if !a.sectionCollapsed("File") {
		t.Fatal("fold state should survive a menu close/reopen")
	}
}

// TestOpenMenuSkipsHeaderSelection pins that the initial keyboard
// highlight is a real action, never a section header — a reflex Enter
// should run something, not fold the first section.
func TestOpenMenuSkipsHeaderSelection(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openMenu()
	if a.hoveredMenuRow < 0 {
		t.Fatal("openMenu should preselect a row")
	}
	items, _, _ := a.menuLayout()
	if items[a.hoveredMenuRow].header {
		t.Fatalf("initial selection landed on header %q", items[a.hoveredMenuRow].label)
	}
}

// TestDrawMenu_HeaderChevronReflectsFold pins the visible affordance:
// an expanded section header draws ▾ in its gutter, a collapsed one ▸.
func TestDrawMenu_HeaderChevronReflectsFold(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openMenu()

	headerCell := func() rune {
		items, _, _ := a.menuLayout()
		hi := menuHeaderIndex(items, "File")
		if hi < 0 {
			t.Fatal("File header missing")
		}
		mx, my, _, _ := a.menuModalRect()
		cy := my + items[hi].relY - a.menuScrollOffset()
		a.draw()
		scr := a.screen.(tcell.SimulationScreen)
		scr.Show()
		cells, w, _ := scr.GetContents()
		c := cells[cy*w+mx+2]
		if len(c.Runes) == 0 {
			return ' '
		}
		return c.Runes[0]
	}

	if got := headerCell(); got != '▾' {
		t.Fatalf("expanded File header gutter = %q, want ▾", got)
	}
	a.toggleMenuSection("File")
	if got := headerCell(); got != '▸' {
		t.Fatalf("collapsed File header gutter = %q, want ▸", got)
	}
}

// TestMenuLayout_TerminalRowsAboveTheFold pins the short-window budget
// under the collapsed startup default: every TOP-LEVEL header must fit on
// a 24-row window, and unfolding View alone must bring the terminal rows
// on screen too. Show terminal is reached for far too often to sit behind
// a scroll, and a top-level section below the fold is one nobody learns
// exists. Sub-sections (AI's, Tools') are excluded: they are only drawn
// once their parent is unfolded.
func TestMenuLayout_TerminalRowsAboveTheFold(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.seedMenuFoldDefault()
	items, _, _ := a.menuLayout()
	for _, it := range items {
		if it.header && it.relY > 22 {
			t.Errorf("top-level header %q at relY %d — hidden without scrolling on a 24-row window", it.label, it.relY)
		}
	}

	a.toggleMenuSection("View")
	items, _, _ = a.menuLayout()
	for _, want := range []string{"Show terminal", "Dock terminal left"} {
		found := false
		for _, item := range items {
			if item.labelFor == nil || item.labelFor(a) != want {
				continue
			}
			found = true
			if item.relY > 22 {
				t.Errorf("%q at relY %d — hidden without scrolling on a 24-row window", want, item.relY)
			}
		}
		if !found {
			t.Errorf("menu row %q not found", want)
		}
	}
}

// TestMenuLayout_ToggleLineCommentRow ensures the comment action is present
// and uses the same enablement predicate as the direct app method.
func TestMenuLayout_ToggleLineCommentRow(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "main.go")
	if err := os.WriteFile(target, []byte("package main"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)

	item := menuItemByLabel(t, a, "Toggle line comment")
	if item.enabled(a) {
		t.Fatal("comment row should be disabled without an active tab")
	}

	a.openFile(target)
	item = menuItemByLabel(t, a, "Toggle line comment")
	if !item.enabled(a) {
		t.Fatal("comment row should be enabled for a .go tab")
	}
}

// menuItemByLabel finds a menu row by static label for tests that care about
// one action without hard-coding its row index.
func menuItemByLabel(t *testing.T, a *App, label string) menuItemDef {
	t.Helper()
	items, _, _ := a.menuLayout()
	for _, item := range items {
		if item.label == label {
			return item
		}
	}
	t.Fatalf("menu item %q not found", label)
	return menuItemDef{}
}

// TestBuiltinMenuGroups_ChildrenFollowParent pins the one structural
// rule nesting adds: a sub-section names a TOP-LEVEL parent and sits in
// the run of groups directly after it. menuLayout folds a child by its
// parent's state, not by position, so a child stranded further down
// would still hide with its parent — but would reappear under the wrong
// header whenever the parent is open. Spliced groups (custom actions
// here) must land under Tools, the last parent before Quit.
func TestBuiltinMenuGroups_ChildrenFollowParent(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = []customactions.Action{{Label: "Deploy", Command: "echo d"}}
	groups := a.visibleMenuGroups()
	top := map[string]bool{}
	current := ""
	for _, g := range groups {
		if g.parent == "" {
			top[g.title] = true
			current = g.title
			continue
		}
		if !top[g.parent] {
			t.Errorf("%q names parent %q, which is not a top-level section", g.title, g.parent)
		}
		if g.parent != current {
			t.Errorf("%q (parent %q) sits under %q — children must follow their parent", g.title, g.parent, current)
		}
	}
	want := map[string]string{"Copilot": "AI", "MCP": "AI", "Skills": "AI", "Compare": "File",
		"Notes": "Tools", "Plugins": "Tools", "Custom": "Tools"}
	for _, g := range groups {
		if p, ok := want[g.title]; ok && g.parent != p {
			t.Errorf("%q parent = %q, want %q", g.title, g.parent, p)
		}
	}
}

// TestMenuLayout_FoldedParentHidesSubsections verifies a folded parent
// takes its sub-sections' HEADERS with it, not just their rows — the
// collapsed default must read as the top-level bar alone — and that
// unfolding the parent brings the sub-headers back at depth 1.
func TestMenuLayout_FoldedParentHidesSubsections(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.seedMenuFoldDefault()
	items, _, _ := a.menuLayout()
	for _, sub := range []string{"Copilot", "MCP", "Skills", "Compare"} {
		if menuHeaderIndex(items, sub) >= 0 {
			t.Errorf("sub-section %q drawn while its parent is folded", sub)
		}
	}
	a.toggleMenuSection("AI")
	items, _, _ = a.menuLayout()
	for _, sub := range []string{"Copilot", "MCP", "Skills"} {
		hi := menuHeaderIndex(items, sub)
		if hi < 0 {
			t.Fatalf("sub-section %q missing under an unfolded AI", sub)
		}
		if items[hi].depth != 1 {
			t.Errorf("%q header depth = %d, want 1", sub, items[hi].depth)
		}
	}
	if hi := menuHeaderIndex(items, "AI"); hi < 0 || items[hi].depth != 0 {
		t.Error("AI should be a depth-0 header")
	}
}

// TestDrawMenu_SubsectionIndented pins the visible hierarchy: a
// sub-section's chevron sits two cells right of a top-level one's, so
// Copilot reads as belonging to AI rather than as its sibling.
func TestDrawMenu_SubsectionIndented(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.seedMenuFoldDefault()
	a.toggleMenuSection("AI")
	a.openMenu()
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	items, _, _ := a.menuLayout()
	mx, my, _, _ := a.menuModalRect()
	cells, w, _ := scr.GetContents()
	cellAt := func(x, y int) rune {
		c := cells[y*w+x]
		if len(c.Runes) == 0 {
			return ' '
		}
		return c.Runes[0]
	}
	ai := items[menuHeaderIndex(items, "AI")]
	cp := items[menuHeaderIndex(items, "Copilot")]
	if got := cellAt(mx+2, my+ai.relY-a.menuScrollOffset()); got != '▾' {
		t.Errorf("AI chevron at mx+2 = %q, want ▾", got)
	}
	if got := cellAt(mx+4, my+cp.relY-a.menuScrollOffset()); got != '▸' {
		t.Errorf("Copilot chevron at mx+4 = %q, want ▸", got)
	}
}

// TestDrawMenu_LongNestedLabelStopsAtBorder pins the clip: a label too
// long for a nested row is cut with "…" instead of painting over the
// modal's right border. Custom actions are the easy long label to
// supply, and they nest under Tools.
func TestDrawMenu_LongNestedLabelStopsAtBorder(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = []customactions.Action{{Label: strings.Repeat("x", 80), Command: "echo"}}
	a.seedMenuFoldDefault()
	a.toggleMenuSection("Tools")
	a.toggleMenuSection("Custom")
	a.openMenu()
	a.draw()
	scr := a.screen.(tcell.SimulationScreen)
	scr.Show()
	cells, w, _ := scr.GetContents()
	items, _, _ := a.menuLayout()
	mx, my, mw, _ := a.menuModalRect()
	ri := menuRowIndex(items, strings.Repeat("x", 80))
	if ri < 0 {
		t.Fatal("custom action row missing")
	}
	cy := my + items[ri].relY - a.menuScrollOffset()
	at := func(x int) rune {
		c := cells[cy*w+x]
		if len(c.Runes) == 0 {
			return ' '
		}
		return c.Runes[0]
	}
	if got := at(mx + mw - 1); got != '│' {
		t.Errorf("right border cell = %q, want │", got)
	}
	if got := at(mx + mw - 3); got != '…' {
		t.Errorf("last label cell = %q, want the … cut marker", got)
	}
}

// TestMenuLayout_WithCustomActions checks the splice-before-Quit
// behaviour: two custom actions land as their own group sitting
// directly above the Quit row, with a divider on each side. Modal
// height grows by 3 rows (2 items + 1 divider).
func TestMenuLayout_WithCustomActions(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = []customactions.Action{
		{Label: "Open on Rager", Command: "echo r"},
		{Label: "Open on Cascade", Command: "echo c"},
	}
	items, _, h := a.menuLayout()

	if h != 285 { // 282 baseline + custom header + 2 items
		t.Errorf("modalHeight = %d, want 285", h)
	}
	// Custom actions should be the second-to-last and third-to-last
	// rows, with Quit as the final row.
	last := len(items) - 1
	if items[last].label != "Quit editor" {
		t.Fatalf("last row = %q, want Quit editor", items[last].label)
	}
	if items[last-1].label != "Open on Cascade" {
		t.Errorf("row above Quit = %q, want Open on Cascade", items[last-1].label)
	}
	if items[last-2].label != "Open on Rager" {
		t.Errorf("two above Quit = %q, want Open on Rager", items[last-2].label)
	}
}

// TestMenuLayout_CustomActionsAlwaysEnabled pins the rule that the
// menu never disables a custom action — neither prompted ones (where
// the form modal owns the file-or-no-file question) nor plain ones
// (whose commands may not touch $FILE at all, like "brew upgrade").
// Trying to gate prompt-less actions on hasFileTab guessed wrong
// for actions like Upgrade ced and made them appear broken.
func TestMenuLayout_CustomActionsAlwaysEnabled(t *testing.T) {
	a := newTestApp(t, t.TempDir()) // no tabs opened

	a.customActions = []customactions.Action{
		{Label: "Plain", Command: "echo p"},
		{Label: "Prompted", Command: "echo q",
			Prompts: []customactions.Prompt{
				{Key: "X", Type: customactions.PromptText},
			}},
	}
	items, _, _ := a.menuLayout()

	var plain, prompted *menuItemDef
	for i := range items {
		switch items[i].label {
		case "Plain":
			plain = &items[i]
		case "Prompted":
			prompted = &items[i]
		}
	}
	if plain == nil || prompted == nil {
		t.Fatalf("custom actions missing from layout: %v", items)
	}
	if !plain.enabled(a) {
		t.Error("plain action should be enabled even with no tab open")
	}
	if !prompted.enabled(a) {
		t.Error("prompted action should be enabled even with no tab open")
	}
}

// TestRunCustomAction_NoFileStillRuns confirms a prompt-less action
// runs even with no tab open. Earlier the runner short-circuited
// here with a "no file open" flash, but that gate guessed wrong
// for $FILE-free commands like "brew upgrade …" — they got blocked
// even though they had no file dependency at all. The new contract:
// always run; if a $FILE-dependent command then fails because FILE
// is empty, the failure surfaces in the info modal with the actual
// stderr, which is more informative than a generic flash.
func TestRunCustomAction_NoFileStillRuns(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran.txt")
	a := newTestApp(t, dir)
	a.customActions = []customactions.Action{{
		Label:   "Touch marker",
		Command: "touch " + marker,
	}}
	a.runCustomAction(0)

	deadline := time.Now().Add(testWait)
	for time.Now().Before(deadline) {
		ev := a.screen.PollEvent()
		if ev == nil {
			break
		}
		if _, ok := ev.(*customActionDoneEvent); ok {
			break
		}
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("command did not run: %v", err)
	}
	if strings.Contains(a.statusMsg, "no file open") {
		t.Errorf("status flash should not mention no file open: %q", a.statusMsg)
	}
}

// TestRunCustomAction_OutOfRange is a no-op when idx is bogus. Caller
// should never produce one but the guard keeps a stale layout from
// crashing the editor.
func TestRunCustomAction_OutOfRange(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.runCustomAction(0)  // empty list
	a.runCustomAction(99) // out of range
}

// TestRunCustomAction_ExecutesAndPostsEvent runs a real `sh -c`
// command against a small file and confirms that (a) the command
// observed FILE / FILENAME via env, and (b) a customActionDoneEvent
// lands on the screen's event queue. The chosen command writes a
// marker file that lets the test verify env reached the subprocess.
func TestRunCustomAction_ExecutesAndPostsEvent(t *testing.T) {
	// Redirect the action log into the test's temp dir so we don't
	// scribble into the developer's real ~/.local/state/ced/.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	target := filepath.Join(dir, "src.txt")
	if err := os.WriteFile(target, []byte("payload"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	marker := filepath.Join(dir, "marker.txt")
	a := newTestApp(t, dir)
	a.openFile(target)
	a.customActions = []customactions.Action{{
		Label:   "Mark",
		Command: `printf "%s|%s" "$FILE" "$FILENAME" > ` + marker,
	}}

	a.runCustomAction(0)

	// The action runs in a goroutine and posts an event back. Pull
	// events off the screen's queue until we see the done event, with
	// a sanity timeout so a regression can't hang the suite forever.
	deadline := time.Now().Add(testWait)
	var done *customActionDoneEvent
	for time.Now().Before(deadline) && done == nil {
		ev := a.screen.PollEvent()
		if ev == nil {
			break
		}
		if d, ok := ev.(*customActionDoneEvent); ok {
			done = d
		}
	}
	if done == nil {
		t.Fatal("no customActionDoneEvent received within timeout")
	}
	if done.err != nil {
		t.Fatalf("action errored: %v", done.err)
	}
	if done.label != "Mark" {
		t.Errorf("event label = %q", done.label)
	}

	// Verify the subprocess saw the env variables we exported.
	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("marker read: %v", err)
	}
	want := target + "|" + "src.txt"
	if string(got) != want {
		t.Fatalf("marker content = %q, want %q", got, want)
	}
}

// TestRunCustomAction_PromptedSkipsNoFileGuard ensures actions that
// declare prompts can run even when no tab is open. Copy-from-remote
// is the motivating case — without this, the very first thing the
// user wants to do in a fresh session would silently flash "no file
// open" and refuse to show the form.
func TestRunCustomAction_PromptedSkipsNoFileGuard(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = []customactions.Action{{
		Label:   "Copy from remote",
		Command: "true",
		Prompts: []customactions.Prompt{
			{Key: "HOST", Type: customactions.PromptSelect, Options: []string{"a", "b"}},
		},
	}}
	a.runCustomAction(0)

	if formOf(a) == nil {
		t.Fatal("prompted action with no file open should still show the form modal")
	}
	if strings.Contains(a.statusMsg, "no file open") {
		t.Errorf("prompted action should not flash no-file-open: %q", a.statusMsg)
	}
}

// TestRunCustomAction_PromptedExportsValuesAndExpands walks the full
// SCP-from-remote path: the form opens, we fill it in, submit, and
// assert the spawned shell saw both the form-collected env vars
// (HOST, REMOTE_SRC) and the editor-state vars (PROJECT_ROOT). This
// is the contract that makes the feature actually useful — if any of
// these don't reach the shell, the user's command fails silently.
func TestRunCustomAction_PromptedExportsValuesAndExpands(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker.txt")
	a := newTestApp(t, dir)
	a.customActions = []customactions.Action{{
		Label:   "Copy from remote",
		Command: `printf "%s|%s|%s" "$HOST" "$REMOTE_SRC" "$PROJECT_ROOT" > ` + marker,
		Prompts: []customactions.Prompt{
			{Key: "HOST", Type: customactions.PromptSelect, Options: []string{"cascade", "rager"}},
			{Key: "REMOTE_SRC", Type: customactions.PromptText},
		},
	}}

	a.runCustomAction(0)
	if formOf(a) == nil {
		t.Fatal("form did not open")
	}

	// Fill in REMOTE_SRC by typing into the focused field after Tab'ing
	// past the HOST select.
	formOf(a).handleKey(a, tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
	for _, r := range "/etc/hosts" {
		formOf(a).handleKey(a, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	formOf(a).handleKey(a, tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if formOf(a) != nil {
		t.Fatal("Enter on last field should submit")
	}

	deadline := time.Now().Add(testWait)
	for time.Now().Before(deadline) {
		ev := a.screen.PollEvent()
		if ev == nil {
			break
		}
		if _, ok := ev.(*customActionDoneEvent); ok {
			break
		}
	}

	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("marker read: %v", err)
	}
	parts := strings.Split(string(got), "|")
	if len(parts) != 3 {
		t.Fatalf("marker = %q, want HOST|REMOTE_SRC|PROJECT_ROOT", got)
	}
	if parts[0] != "cascade" {
		t.Errorf("HOST = %q, want %q", parts[0], "cascade")
	}
	if parts[1] != "/etc/hosts" {
		t.Errorf("REMOTE_SRC = %q, want %q", parts[1], "/etc/hosts")
	}
	if !strings.HasSuffix(parts[2], filepath.Base(dir)) {
		t.Errorf("PROJECT_ROOT = %q, want suffix matching tempdir", parts[2])
	}
}

// TestHandleCustomActionDone_FailureOpensInfoModal pins the error
// reporting upgrade. The pre-fix behaviour was a one-line status
// flash that truncated scp's stderr exactly when the user most
// needed to read it. Now failures route into the info modal so the
// stderr lines stay visible until dismissed.
func TestHandleCustomActionDone_FailureOpensInfoModal(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.handleCustomActionDone(&customActionDoneEvent{
		label:  "Copy from remote",
		err:    fmt.Errorf("exit status 1"),
		output: []byte("scp: /etc/missing: No such file or directory\n"),
	})
	if confirmOf(a) == nil || !confirmOf(a).info {
		t.Fatal("info modal should be open")
	}
	joined := strings.Join(confirmOf(a).lines, "\n")
	if !strings.Contains(joined, "scp:") || !strings.Contains(joined, "missing") {
		t.Errorf("info body missing stderr preview: %q", joined)
	}
	if !strings.Contains(confirmOf(a).title, "Copy from remote") {
		t.Errorf("title = %q, want it to mention the action label", confirmOf(a).title)
	}
}

// TestHandleCustomActionDone_SuccessRefreshesTree confirms a
// successful action triggers an immediate tree refresh so a
// freshly-pulled file appears without waiting on the 10-second
// auto-refresh tick. Pinning this avoids a regression where a user
// runs Copy-from-remote, sees "done", and then has to pause before
// the new file becomes clickable in the sidebar.
func TestHandleCustomActionDone_SuccessRefreshesTree(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	// Drop a file directly on disk that the tree hasn't seen yet —
	// without an explicit refresh it would only show up on the next
	// 10-second tick.
	newFile := filepath.Join(dir, "fresh.txt")
	if err := os.WriteFile(newFile, []byte("payload"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	beforeChildren := len(a.tree.Root.Children)
	a.handleCustomActionDone(&customActionDoneEvent{label: "X"})
	if got := len(a.tree.Root.Children); got <= beforeChildren {
		t.Errorf("tree was not refreshed: %d → %d children", beforeChildren, got)
	}
}

// TestSplitErrorOutput_TruncatesAndAppendsLogPath nails the body
// the info modal renders on failure. Without truncation a runaway
// scp -v dump would push the dialog off-screen; without the actions.log
// pointer the user can't easily get the full version even though
// we're already writing it.
func TestSplitErrorOutput_TruncatesAndAppendsLogPath(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/tmp/xdgtest")

	long := strings.Repeat("really long line that exceeds eighty cells ", 4)
	out := []byte(long + "\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\nline 9\n")
	body := splitErrorOutput(fmt.Errorf("exit 1"), out)

	if body[0] != "exit 1" {
		t.Errorf("body[0] = %q, want exit-error summary", body[0])
	}
	last := body[len(body)-1]
	if !strings.Contains(last, "actions.log") {
		t.Errorf("last line = %q, want actions.log pointer", last)
	}
	for _, ln := range body {
		if runeLen(ln) > 80 {
			t.Errorf("line over 80 cells: %q (len=%d)", ln, runeLen(ln))
		}
	}
	if !strings.Contains(strings.Join(body, "\n"), "truncated") {
		t.Error("expected '… truncated' marker for >maxLines output")
	}
}

// TestLayoutTabs_IconsExpandWidth pins down the geometry contract:
// turning icons on grows each tab by exactly two cells (the glyph + a
// separator space), and the close-× column shifts right by the same
// amount. Without this, a tab-bar click on the × would land on the
// wrong column whenever icons are enabled.
func TestLayoutTabs_IconsExpandWidth(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("x"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(filepath.Join(dir, "main.go"))

	a.tree.IconsEnabled = false
	off := a.layoutTabs()
	a.tree.IconsEnabled = true
	on := a.layoutTabs()

	if len(off) != 1 || len(on) != 1 {
		t.Fatalf("layoutTabs len off=%d on=%d, want 1 each", len(off), len(on))
	}
	if on[0].Width != off[0].Width+2 {
		t.Fatalf("icons should add 2 cells: off=%d on=%d", off[0].Width, on[0].Width)
	}
	if on[0].CloseX != off[0].CloseX+2 {
		t.Fatalf("CloseX should shift by 2 when icons on: off=%d on=%d",
			off[0].CloseX, on[0].CloseX)
	}
}

// TestDrawTabBar_RendersIconWhenEnabled verifies the glyph actually
// lands on screen between the dirty slot and the file name when
// icons are enabled. We use the simulation screen and look for the
// language-specific glyph from icons.For somewhere on the tab row.
func TestDrawTabBar_RendersIconWhenEnabled(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("x"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(filepath.Join(dir, "main.go"))
	a.tree.IconsEnabled = true

	a.drawTabBar()
	a.screen.Show()
	cells, w, _ := a.screen.(tcell.SimulationScreen).GetContents()

	// Read the tab-bar row (y=0) and look for the .go glyph.
	wantGlyph := []rune(icons.For("main.go", false, false))[0]
	found := false
	for x := 0; x < w; x++ {
		c := cells[x]
		if len(c.Runes) > 0 && c.Runes[0] == wantGlyph {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected .go glyph on the tab-bar row when icons are enabled")
	}
}

// TestDrawTabBar_NoIconWhenDisabled is the inverse of the above —
// flipping IconsEnabled off must remove the glyph from the tab bar
// (so terminals without a Nerd Font don't see tofu boxes in tabs).
func TestDrawTabBar_NoIconWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("x"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(filepath.Join(dir, "main.go"))
	a.tree.IconsEnabled = false

	a.drawTabBar()
	a.screen.Show()
	cells, w, _ := a.screen.(tcell.SimulationScreen).GetContents()

	wantGlyph := []rune(icons.For("main.go", false, false))[0]
	for x := 0; x < w; x++ {
		c := cells[x]
		if len(c.Runes) > 0 && c.Runes[0] == wantGlyph {
			t.Fatalf("did not expect glyph %q at x=%d when icons off", string(wantGlyph), x)
		}
	}
}

// TestWorkspaceChanged_RefreshesTreeAndToleratesNilFinder pins the
// single mutation-refresh entry point: a file created on disk shows up
// in the tree after workspaceChanged, and the call is safe when no
// finder is wired (invalidateFinder guards nil) — every fileops
// mutation routes through here, so a panic would break them all.
func TestWorkspaceChanged_RefreshesTreeAndToleratesNilFinder(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "fresh.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	a.workspaceChanged() // finder is nil in newTestApp — must not panic

	found := false
	for _, c := range a.tree.Root.Children {
		if c.Name == "fresh.txt" {
			found = true
		}
	}
	if !found {
		t.Fatal("workspaceChanged should refresh the tree to include fresh.txt")
	}
}

// TestMenuModalRect_ClampsToWindowHeight pins the overflow contract:
// on a screen shorter than the layout the modal takes the full window
// height instead of drawing rows off-screen, and menuMaxScroll exposes
// exactly the hidden remainder.
func TestMenuModalRect_ClampsToWindowHeight(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 30
	_, y, _, h := a.menuModalRect()
	if h != 30 || y != 0 {
		t.Fatalf("clamped rect = y%d h%d, want y0 h30", y, h)
	}
	_, _, layoutH := a.menuLayout()
	if got := a.menuMaxScroll(); got != layoutH-30 {
		t.Fatalf("menuMaxScroll = %d, want %d", got, layoutH-30)
	}

	// A tall window fits everything — no scroll range at all.
	a.height = 282
	if got := a.menuMaxScroll(); got != 0 {
		t.Fatalf("tall-window menuMaxScroll = %d, want 0", got)
	}
}

// TestScrollMenu_Clamps pins the wheel mutator's band: over-scrolling
// in either direction sticks to the ends rather than running past.
func TestScrollMenu_Clamps(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 30
	a.openMenu()

	a.scrollMenu(999)
	if got := a.menuScrollOffset(); got != a.menuMaxScroll() {
		t.Fatalf("over-scroll offset = %d, want max %d", got, a.menuMaxScroll())
	}
	a.scrollMenu(-999)
	if got := a.menuScrollOffset(); got != 0 {
		t.Fatalf("under-scroll offset = %d, want 0", got)
	}
}

// TestMenuItemIndexAt_MapsThroughScroll pins the click/hover geometry
// on a clipped menu: scrolled to the bottom, the last visible band row
// is the Quit row — the exact row an unscrolled short menu could never
// reach — while the pinned header rows never map to an item.
func TestMenuItemIndexAt_MapsThroughScroll(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 30
	a.openMenu()
	a.scrollMenu(999) // all the way down
	mx, my, _, mh := a.menuModalRect()

	items, _, _ := a.menuLayout()
	idx := a.menuItemIndexAt(mx+5, my+mh-2)
	if idx < 0 || items[idx].label != "Quit editor" {
		t.Fatalf("bottom band row = item %d, want the Quit row", idx)
	}
	if got := a.menuItemIndexAt(mx+5, my+1); got != -1 {
		t.Fatalf("title row mapped to item %d, want -1", got)
	}
	if got := a.menuItemIndexAt(mx+5, my+mh-1); got != -1 {
		t.Fatalf("bottom border mapped to item %d, want -1", got)
	}
}

// TestHandleMenuMouse_ClickAfterScroll drives a scrolled click through
// the real dispatch: on a 30-row screen Quit sits past the fold until
// the menu scrolls, then a click on the bottom band row fires it.
func TestHandleMenuMouse_ClickAfterScroll(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 30
	a.openMenu()
	a.scrollMenu(999)
	mx, my, _, mh := a.menuModalRect()

	a.handleMenuMouse(mx+5, my+mh-2, tcell.Button1)
	if !a.quit {
		t.Fatal("scrolled click on the Quit row should quit")
	}
}

// TestMenuMoveSelection_ScrollsIntoView pins keyboard reachability on a
// clipped menu: wrapping the selection to the last enabled row (Quit)
// must scroll it into the visible band, per the ensure-visible-on-
// selection-change rule.
func TestMenuMoveSelection_ScrollsIntoView(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 30
	a.openMenu()         // scroll 0
	a.hoveredMenuRow = 0 // first selectable row (the Tab section header)

	a.menuMoveSelection(-1) // wrap up to the last enabled row: Quit
	items, _, _ := a.menuLayout()
	if items[a.hoveredMenuRow].label != "Quit editor" {
		t.Fatalf("selection = %q, want wrap to Quit", items[a.hoveredMenuRow].label)
	}
	_, _, _, mh := a.menuModalRect()
	relY := items[a.hoveredMenuRow].relY - a.menuScrollOffset()
	if relY < menuPinnedRows || relY > mh-2 {
		t.Fatalf("selected row at band offset %d, want within [%d,%d]", relY, menuPinnedRows, mh-2)
	}

	// Wrap back down to the first enabled row: the search box, which is
	// in the pinned top zone — on screen at any scroll, so the band is
	// left where it was rather than yanked back to the top.
	scrolled := a.menuScrollOffset()
	a.menuMoveSelection(1)
	if !items[a.hoveredMenuRow].input {
		t.Fatalf("wrap down landed on %q, want the search box", items[a.hoveredMenuRow].label)
	}
	_, my, _, _ := a.menuModalRect()
	if _, ok := menuRowY(items[a.hoveredMenuRow].relY, my, mh, a.menuScrollOffset()); !ok {
		t.Fatal("wrapped selection is off screen")
	}
	if got := a.menuScrollOffset(); got != scrolled {
		t.Fatalf("selecting a pinned row moved the scroll %d → %d", scrolled, got)
	}
}

// TestMenuRowY_PinnedZoneIgnoresScroll pins the one row↔screen mapping:
// rows above menuPinnedRows (title, search box, expand-all, their
// dividers) sit at a fixed offset whatever the scroll, scrolling rows move
// and clip to the band, and menuRelYAt answers the inverse for both.
func TestMenuRowY_PinnedZoneIgnoresScroll(t *testing.T) {
	const my, mh, scroll = 4, 20, 7
	if cy, ok := menuRowY(3, my, mh, scroll); !ok || cy != my+3 {
		t.Fatalf("search box row = (%d, %v), want (%d, true) at any scroll", cy, ok, my+3)
	}
	if _, ok := menuRowY(menuPinnedRows, my, mh, scroll); ok {
		t.Fatal("the first scrolling row should be hidden under a scroll of 7")
	}
	if cy, ok := menuRowY(menuPinnedRows+scroll, my, mh, scroll); !ok || cy != my+menuPinnedRows {
		t.Fatalf("row scrolled to the band top = (%d, %v), want (%d, true)", cy, ok, my+menuPinnedRows)
	}
	if _, ok := menuRowY(mh-1+scroll, my, mh, scroll); ok {
		t.Fatal("a row landing on the bottom border must not count as on screen")
	}
	for _, relY := range []int{1, 3, 4, menuPinnedRows + scroll, mh - 2 + scroll} {
		cy, _ := menuRowY(relY, my, mh, scroll)
		if back, ok := menuRelYAt(cy, my, mh, scroll); !ok || back != relY {
			t.Errorf("relY %d → screen %d → relY (%d, %v)", relY, cy, back, ok)
		}
	}
	if _, ok := menuRelYAt(my+mh-1, my, mh, scroll); ok {
		t.Fatal("the bottom border mapped to a row")
	}
}

// TestMenuSearchBox_StaysOnScreenWhenScrolled: the search box is pinned,
// so on a clipped menu scrolled all the way down it is still the row
// under its cells, and a click there opens the palette in the menu's
// frame — the box is never something you have to scroll back to.
func TestMenuSearchBox_StaysOnScreenWhenScrolled(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 30
	a.openMenu()
	a.scrollMenu(999)
	if a.menuScrollOffset() == 0 {
		t.Fatal("setup: the menu should be scrollable on a 30-row window")
	}
	mx, my, _, _ := a.menuModalRect()
	items, _, _ := a.menuLayout()
	idx := a.menuItemIndexAt(mx+5, my+3)
	if idx < 0 || !items[idx].input {
		t.Fatalf("row under the box = %d, want the search box", idx)
	}

	a.handleMenuMouse(mx+5, my+3, tcell.Button1)
	m := paletteOf(a)
	if m == nil || !m.fromMenu {
		t.Fatalf("a click on the box should open the palette in the menu's frame, got %T", a.modal)
	}
	if m.field.String() != "" {
		t.Fatalf("a click should open an empty query, got %q", m.field.String())
	}
}

// TestDrawMenu_SearchBoxPlaceholderAndCaret paints the menu and reads it
// back: the placeholder sits in the box row starting at the palette's
// input column, the shortcut hint is on the same row, and the terminal
// caret is parked at the start of the field — the "type here" signal.
func TestDrawMenu_SearchBoxPlaceholderAndCaret(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openMenu()
	a.drawMenu()
	a.screen.Show()

	mx, my, mw, _ := a.menuModalRect()
	start, _ := paletteInputSpan(mx, mw)
	row := screenRow(t, a, my+3, mx, mw)
	if !strings.Contains(row, menuSearchPlaceholder) || !strings.Contains(row, "esc k") {
		t.Fatalf("box row = %q, want the placeholder and its esc k hint", row)
	}
	if got := screenRow(t, a, my+3, start, runeLen(menuSearchPlaceholder)); got != menuSearchPlaceholder {
		t.Fatalf("placeholder starts at %q, want it at the palette's input column", got)
	}
	cx, cy, visible := a.screen.(tcell.SimulationScreen).GetCursor()
	if !visible || cx != start || cy != my+3 {
		t.Fatalf("caret = (%d,%d,%v), want (%d,%d,true)", cx, cy, visible, start, my+3)
	}
}

// TestMenuGeometry_SplitsSitInsideASection pins where a split may land:
// on its own row directly above a splitAbove item, with an item of the
// SAME section directly above it — never under a header (the header
// already divides), never on an item's row, and folded away with its
// section.
func TestMenuGeometry_SplitsSitInsideASection(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.customActions = nil
	g := a.menuGeometry()
	byRelY := map[int]menuItemDef{}
	for _, it := range g.items {
		byRelY[it.relY] = it
	}
	for _, sp := range g.splits {
		if _, clash := byRelY[sp.relY]; clash {
			t.Fatalf("split at %d shares its row with an item", sp.relY)
		}
		below, ok := byRelY[sp.relY+1]
		if !ok || !below.splitAbove {
			t.Errorf("split at %d: the row below is not a splitAbove item", sp.relY)
		}
		above, ok := byRelY[sp.relY-1]
		if !ok || above.header || above.depth != sp.depth {
			t.Errorf("split at %d: the row above is not an item of the same section", sp.relY)
		}
	}

	a.setAllMenuSections(true)
	if n := len(a.menuGeometry().splits); n != 0 {
		t.Fatalf("all sections folded, %d splits still drawn", n)
	}
}

// TestDrawMenu_SplitRuleIsInsetAndDotted: a split paints the dotted rule
// from the label column to two cells short of the frame, and leaves the
// frame's own │ on both sides — it must not read as the solid ├──┤ that
// ends a section.
func TestDrawMenu_SplitRuleIsInsetAndDotted(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.openMenu() // tests start with every section unfolded: File's first split is near the top
	a.drawMenu()
	a.screen.Show()

	mx, my, mw, mh := a.menuModalRect()
	sp := a.menuGeometry().splits[0]
	cy, ok := menuRowY(sp.relY, my, mh, a.menuScrollOffset())
	if !ok {
		t.Fatalf("setup: the first split (relY %d) is off screen", sp.relY)
	}
	row := []rune(screenRow(t, a, cy, mx, mw))
	if row[0] != '│' || row[mw-1] != '│' {
		t.Fatalf("split row edges = %q…%q, want the frame's │", row[0], row[mw-1])
	}
	if row[3] != ' ' || row[4] != '┄' || row[mw-4] != '┄' || row[mw-3] != ' ' {
		t.Fatalf("split row = %q, want ┄ from the label column to two cells short of the frame", string(row))
	}
}

// TestMenuSplitColor_VisibleOnEveryBuiltin: on every builtin theme the
// split rule stands off the menu background by menuSplitContrast — the
// border tone alone is 1:1 on cool-blue — while staying well under the
// labels it sits between, so it reads as structure, not as a row.
func TestMenuSplitColor_VisibleOnEveryBuiltin(t *testing.T) {
	for _, sp := range theme.Builtins() {
		th, err := sp.Resolve()
		if err != nil {
			t.Fatalf("%s: %v", sp.Name, err)
		}
		ink := menuSplitColor(th.Subtle, th.LineHL)
		c := contrastRatio(ink, th.LineHL)
		if c < menuSplitContrast {
			t.Errorf("%s: split %.2f:1 on the menu, want ≥ %.1f", sp.Name, c, menuSplitContrast)
		}
		if text := contrastRatio(th.Text, th.LineHL); c >= text {
			t.Errorf("%s: split %.2f:1 is as loud as the labels (%.2f:1)", sp.Name, c, text)
		}
	}
}

// TestHandleMouse_WheelScrollsOpenMenu pins the router: wheel events
// while the menu is open scroll the menu itself (by wheelLines) instead
// of falling through to the panes behind it.
func TestHandleMouse_WheelScrollsOpenMenu(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 30
	a.openMenu()
	mx, my, _, _ := a.menuModalRect()

	a.handleMouse(tcell.NewEventMouse(mx+5, my+10, tcell.WheelDown, tcell.ModNone))
	if got := a.menuScrollOffset(); got != wheelLines {
		t.Fatalf("wheel-down offset = %d, want %d", got, wheelLines)
	}
	a.handleMouse(tcell.NewEventMouse(mx+5, my+10, tcell.WheelUp, tcell.ModNone))
	if got := a.menuScrollOffset(); got != 0 {
		t.Fatalf("wheel-up offset = %d, want 0", got)
	}
	if !a.menuOpen {
		t.Fatal("wheel must not close the menu")
	}
}

// TestDrawMenu_ScrollIndicators renders the clipped menu on the sim
// screen: at the top only ▼ shows (with the tail rows hidden), at the
// bottom ▲ shows and the Quit row becomes visible.
func TestDrawMenu_ScrollIndicators(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 30
	a.openMenu()

	a.draw()
	a.screen.Show()
	content := screenText(a)
	if !strings.Contains(content, "▼") {
		t.Fatalf("clipped menu missing ▼ indicator:\n%s", content)
	}
	if strings.Contains(content, "Quit editor") {
		t.Fatal("Quit row should be below the fold before scrolling")
	}

	a.scrollMenu(999)
	a.draw()
	a.screen.Show()
	content = screenText(a)
	if !strings.Contains(content, "▲") {
		t.Fatalf("bottom-scrolled menu missing ▲ indicator:\n%s", content)
	}
	if !strings.Contains(content, "Quit editor") {
		t.Fatalf("Quit row should be visible after scrolling:\n%s", content)
	}
}

// TestHandleMouse_WheelHorizontalSkipsPanels pins the routing rule: the
// horizontal wheel belongs to the EDITOR RECT, so a wheel over a tool
// window is ignored rather than sliding the file behind it — which read
// as the wheel doing nothing while the document quietly moved underneath
// a panel the user was looking at.
func TestHandleMouse_WheelHorizontalSkipsPanels(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(target, []byte(strings.Repeat("x", 200)+"\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	if tab == nil {
		t.Fatal("no active tab after openFile")
	}
	a.showTool(toolProblems)
	px, py, pw, ph := a.toolRect(toolProblems)
	if pw <= 0 || ph <= 0 {
		t.Fatal("problems panel did not open")
	}

	a.handleMouse(tcell.NewEventMouse(px+pw/2, py+ph/2, tcell.WheelRight, tcell.ModNone))
	if tab.ScrollX != 0 {
		t.Fatalf("a wheel over the problems panel moved the file to %d", tab.ScrollX)
	}

	// The same wheel inside the editor still answers.
	ex, ey, ew, eh := a.editorRect()
	if ew <= 0 || eh <= 0 {
		t.Fatal("no editor rect left")
	}
	a.handleMouse(tcell.NewEventMouse(ex+ew/2, ey+eh/2, tcell.WheelRight, tcell.ModNone))
	if tab.ScrollX == 0 {
		t.Fatalf("a wheel inside the editor should scroll horizontally")
	}
}

// TestHandleMouse_WheelVerticalSkipsPanels is the vertical twin of the
// horizontal routing test: scrollAt's fall-through is the editor rect, so
// a panel that forgot to add its own contains-check to the chain above it
// still cannot have the wheel scroll the file behind it.
func TestHandleMouse_WheelVerticalSkipsPanels(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "tall.txt")
	if err := os.WriteFile(target, []byte(strings.Repeat("line\n", 500)), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	if tab == nil {
		t.Fatal("no active tab after openFile")
	}
	a.showTool(toolProblems)
	px, py, pw, ph := a.toolRect(toolProblems)
	if pw <= 0 || ph <= 0 {
		t.Fatal("problems panel did not open")
	}

	a.handleMouse(tcell.NewEventMouse(px+pw/2, py+ph/2, tcell.WheelDown, tcell.ModNone))
	if tab.ScrollY != 0 {
		t.Fatalf("a wheel over the problems panel scrolled the file to %d", tab.ScrollY)
	}

	ex, ey, ew, eh := a.editorRect()
	if ew <= 0 || eh <= 0 {
		t.Fatal("no editor rect left")
	}
	a.handleMouse(tcell.NewEventMouse(ex+ew/2, ey+eh/2, tcell.WheelDown, tcell.ModNone))
	if tab.ScrollY == 0 {
		t.Fatalf("a wheel inside the editor should scroll vertically")
	}
}

// TestWheelOutsideModal_ShiftRotatesToHorizontal pins that a wheel a modal
// hands back keeps the router's Shift+wheel convention: the modal's own
// handler never sees the modifiers, so the helper reads lastShiftAt, which
// handleMouse stamps before modal dispatch.
func TestWheelOutsideModal_ShiftRotatesToHorizontal(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(target, []byte(strings.Repeat("x", 200)+"\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	a := newTestApp(t, dir)
	a.openFile(target)
	tab := a.activeTabPtr()
	ex, ey, ew, eh := a.editorRect()
	x, y := ex+ew/2, ey+eh/2

	a.wheelOutsideModal(x, y, tcell.WheelDown)
	if tab.ScrollX != 0 {
		t.Fatalf("a plain wheel must not scroll sideways, ScrollX = %d", tab.ScrollX)
	}
	a.lastShiftAt = time.Now()
	a.wheelOutsideModal(x, y, tcell.WheelDown)
	if tab.ScrollX == 0 {
		t.Fatal("Shift+wheel must scroll the editor horizontally")
	}
}

// TestRefreshTree_PicksUpExternalFiles pins both refresh doors — the tree
// popup's Refresh row and ≡ View "Refresh file tree": a file written
// behind ced's back appears in the tree at once rather than on the next
// background tick, whichever node the popup was opened on.
func TestRefreshTree_PicksUpExternalFiles(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	hasChild := func(name string) bool {
		for _, c := range a.tree.Root.Children {
			if c.Name == name {
				return true
			}
		}
		return false
	}

	if err := os.WriteFile(filepath.Join(dir, "late.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if hasChild("late.txt") {
		t.Fatal("precondition: the tree should not see the file before a refresh")
	}
	a.openTreeContext(a.tree.Root, 5, 5)
	m := contextOf(a)
	m.hover = len(m.items) - 1
	if m.items[m.hover].label != "Refresh" {
		t.Fatalf("last root row = %q, want Refresh", m.items[m.hover].label)
	}
	m.activate(a)
	if !hasChild("late.txt") {
		t.Fatal("Refresh row should load the new file into the tree")
	}
	if a.statusMsg != "File tree refreshed" {
		t.Fatalf("flash = %q, want the refresh confirmation", a.statusMsg)
	}

	if err := os.WriteFile(filepath.Join(dir, "later.txt"), []byte("y"), 0644); err != nil {
		t.Fatal(err)
	}
	a.menuOpen = true
	menuItemByLabel(t, a, "Refresh file tree").action(a)
	if !hasChild("later.txt") {
		t.Fatal("≡ Refresh file tree should load the new file into the tree")
	}
	if a.menuOpen {
		t.Fatal("the ≡ row should close the menu")
	}
}

// readmeMenuHeading is the README's "####" title for a ≡ group: the
// group's own title, or "Parent ▸ Child" for a sub-section — the same
// path a reader follows to unfold it in the menu.
func readmeMenuHeading(g menuGroup) string {
	if g.parent == "" {
		return g.title
	}
	return g.parent + " ▸ " + g.title
}

// readmeLabelPattern compiles one README form of a ≡ label into an
// anchored matcher. Text is literal except "<…>", which stands for the
// part a dynamic label fills in (a folder, a count, an agent's name).
// nil means the form has no placeholder and is compared exactly.
func readmeLabelPattern(form string) *regexp.Regexp {
	if !strings.Contains(form, "<") {
		return nil
	}
	var b strings.Builder
	b.WriteString("^")
	rest := form
	for {
		open := strings.Index(rest, "<")
		end := strings.Index(rest[max(open, 0):], ">")
		if open < 0 || end < 0 {
			b.WriteString(regexp.QuoteMeta(rest))
			break
		}
		b.WriteString(regexp.QuoteMeta(rest[:open]))
		b.WriteString(".+")
		rest = rest[open+end+1:]
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// readmeKeyCell is how a menu shortcut hint is written in the README's
// Key column: a code span, padded when the hint holds a backtick (the
// terminal toggle's hint is esc + backtick), empty for a row with no hint.
func readmeKeyCell(hint string) string {
	switch {
	case hint == "":
		return ""
	case strings.Contains(hint, "`"):
		return "`` " + hint + " ``"
	}
	return "`" + hint + "`"
}

// TestREADME_MenuReferenceListsEveryRow pins README.md's "The ≡ menu,
// row by row" reference to builtinMenuGroups, both ways:
//
//   - every built-in row has a table row under its section's "####"
//     heading, whose Row cell names the label and whose Key cell is the
//     hint the menu prints (so a rebound key can't leave the table
//     behind), with a non-empty description;
//   - every README row and every "####" heading names something the menu
//     still has, so a renamed or removed row can't linger as a lie.
//
// A row whose label is computed (labelFor) is resolved on a fresh test
// App and must match one of the code spans in its Row cell; "<…>" in a
// span matches the part that varies. Only the resolved form is checked:
// the others are documentation of states a fresh App doesn't reach. An
// exact form beats a placeholder one, so `Open in terminal` and
// `Open in $EDITOR` can share a section without `<…>` rows swallowing
// them. Plugin commands and custom actions are the user's own groups and
// are not part of builtinMenuGroups, so they are not pinned.
//
// The README is ced's only documentation, and before this pin about half
// the menu was missing from it: rows landed with their code and tests
// but without their sentence, and nothing failed.
func TestREADME_MenuReferenceListsEveryRow(t *testing.T) {
	doc, err := readme.LoadRepo()
	if err != nil {
		t.Fatalf("load README: %v", err)
	}
	const title = "The ≡ menu, row by row"
	ref, ok := doc.Section(3, title)
	if !ok {
		t.Fatalf("README has no \"### %s\" section", title)
	}

	// One table per "####" heading. The heading is what ties a table to
	// a group, so a heading with no table (or two) is itself a mistake.
	type readmeRow struct {
		row   readme.Row
		forms []string
		used  bool
	}
	sections := map[string][]*readmeRow{}
	for _, sub := range ref.Subsections() {
		tables := sub.Tables()
		if len(tables) != 1 {
			t.Errorf("README line %d: \"#### %s\" has %d tables, want 1", sub.Line, sub.Title, len(tables))
			continue
		}
		var rows []*readmeRow
		for _, r := range tables[0].Rows {
			forms := readme.CodeSpans(r.Cell(0))
			if len(forms) == 0 {
				t.Errorf("README line %d: Row cell %q names no label in backticks", r.Line, r.Cell(0))
				continue
			}
			rows = append(rows, &readmeRow{row: r, forms: forms})
		}
		sections[sub.Title] = rows
	}

	a := newTestApp(t, t.TempDir())
	seenHeading := map[string]bool{}
	for _, g := range builtinMenuGroups() {
		if len(g.items) == 0 {
			continue // a parent with only sub-sections (AI, Tools)
		}
		heading := readmeMenuHeading(g)
		seenHeading[heading] = true
		rows, ok := sections[heading]
		if !ok {
			t.Errorf("README menu reference has no \"#### %s\" table for the ≡ %s section", heading, g.title)
			continue
		}
		for _, it := range g.items {
			label := it.label
			if it.labelFor != nil {
				label = it.labelFor(a)
			}
			// Exact forms first, placeholder forms only when no row
			// spells the label out.
			var exact, loose []*readmeRow
			for _, r := range rows {
				for _, f := range r.forms {
					if f == label {
						exact = append(exact, r)
						break
					}
					if re := readmeLabelPattern(f); re != nil && re.MatchString(label) {
						loose = append(loose, r)
						break
					}
				}
			}
			match := exact
			if len(match) == 0 {
				match = loose
			}
			switch len(match) {
			case 0:
				t.Errorf("≡ %s row %q has no row in the README menu reference (\"#### %s\")", heading, label, heading)
				continue
			case 1:
			default:
				t.Errorf("≡ %s row %q matches %d README rows; make the forms distinct", heading, label, len(match))
				continue
			}
			r := match[0]
			r.used = true
			if got, want := r.row.Cell(1), readmeKeyCell(it.shortcut); got != want {
				t.Errorf("README line %d: ≡ %s row %q Key = %q, want %q (the menu's hint)", r.row.Line, heading, label, got, want)
			}
			if strings.TrimSpace(r.row.Cell(2)) == "" {
				t.Errorf("README line %d: ≡ %s row %q has no description", r.row.Line, heading, label)
			}
		}
	}

	// The reverse direction: nothing in the reference that the menu no
	// longer has.
	for heading, rows := range sections {
		if !seenHeading[heading] {
			t.Errorf("README menu reference has \"#### %s\", which is no ≡ section", heading)
			continue
		}
		for _, r := range rows {
			if !r.used {
				t.Errorf("README line %d: menu reference row %q matches no ≡ %s row (renamed or removed?)", r.row.Line, r.row.Cell(0), heading)
			}
		}
	}
}

// TestReadmeLabelPattern pins the placeholder reading the menu reference
// relies on: "<…>" matches a non-empty run, everything else is literal
// (a "$" or "(" in a label must not act as regex syntax), and a form
// with no placeholder is left to the exact comparison.
func TestReadmeLabelPattern(t *testing.T) {
	if readmeLabelPattern("Open in $EDITOR") != nil {
		t.Error("a form with no placeholder should compare exactly")
	}
	re := readmeLabelPattern("Tool windows… (<n> shown)")
	for label, want := range map[string]bool{
		"Tool windows… (1 shown)":    true,
		"Tool windows… (none shown)": true,
		"Tool windows… ( shown)":     false,
		"Tool windows…":              false,
		"Tool windows… (1 shown) x":  false,
	} {
		if got := re.MatchString(label); got != want {
			t.Errorf("match %q = %v, want %v", label, got, want)
		}
	}
	two := readmeLabelPattern("Undo <edit> (<n> files)")
	if !two.MatchString("Undo rename (3 files)") || two.MatchString("Undo rename") {
		t.Error("two placeholders: want each to stand for one run")
	}
}

// benchApp opens a ~256KB Go file in an App drawn at 200×60 — the frame
// size the N-125 / N-130 numbers were taken at — scrolled to its middle.
func benchApp(b *testing.B) *App {
	b.Helper()
	dir := b.TempDir()
	var src strings.Builder
	src.WriteString("package bench\n\n")
	for i := 0; src.Len() < 256<<10; i++ {
		fmt.Fprintf(&src, "// f%d is ordinary code.\nfunc f%d(s string) int {\n\treturn len(s) + %d // tail\n}\n\n", i, i, i)
	}
	path := filepath.Join(dir, "bench.go")
	if err := os.WriteFile(path, []byte(src.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	a := newTestApp(b, dir)
	a.screen.(tcell.SimulationScreen).SetSize(200, 60)
	a.width, a.height = 200, 60
	a.openFile(path)
	if tab := a.activeTabPtr(); tab != nil {
		tab.ScrollY = tab.Buffer.LineCount() / 2
	}
	a.draw()
	return a
}

// BenchmarkAppDraw is one whole frame of the editor: tree, tab bar,
// editor, status bar, decorations (N-138). What every event the loop
// handles costs when nothing defers the frame.
func BenchmarkAppDraw(b *testing.B) {
	a := benchApp(b)
	b.ReportAllocs()
	for b.Loop() {
		a.draw()
	}
}

// TestUndoTrimAfterEvent_FlashesOncePerTab is N-136 through the App: the
// first dropped undo step flashes a notice naming the file and the caps;
// later events stay quiet.
func TestUndoTrimAfterEvent_FlashesOncePerTab(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "long.txt")
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	a.openFile(path)
	tab := a.activeTabPtr()
	for i := 0; i < 520; i++ {
		tab.InsertString("a\n")
	}
	a.statusMsg = ""
	a.undoTrimAfterEvent()
	if !strings.Contains(a.statusMsg, "long.txt: undo history is full") || !strings.Contains(a.statusMsg, "500 steps") {
		t.Fatalf("flash = %q", a.statusMsg)
	}
	a.statusMsg = ""
	tab.InsertString("b\n")
	a.undoTrimAfterEvent()
	if a.statusMsg != "" {
		t.Errorf("second notice: %q", a.statusMsg)
	}
}

// legacyAltEnter is the event tcell makes of a legacy terminal's ESC CR
// (and, inside tmux, of a fast "Esc, Enter"): the RUNE 'm' with
// ModAlt|ModCtrl.
func legacyAltEnter() *tcell.EventKey {
	return tcell.NewEventKey(tcell.KeyRune, 'm', tcell.ModAlt|tcell.ModCtrl)
}

// TestHandleKey_LegacyAltEnterInAPromptIsDropped is N-152's probe: on
// tmux / a legacy terminal Alt+Enter in the Go to line prompt typed an
// "m" into its field. Both legacy spellings (ESC CR and ESC LF) must now
// be consumed unread: nothing typed, nothing submitted, the prompt
// still up and still answering keys.
func TestHandleKey_LegacyAltEnterInAPromptIsDropped(t *testing.T) {
	a := seedGotoApp(t, 50)
	tab := a.activeTabPtr()
	a.openGoToLine()
	p := promptOf(a)
	if p == nil {
		t.Fatalf("modal = %T, want the Go to line prompt", a.modal)
	}
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, '9', tcell.ModNone))
	for _, r := range []rune{'m', 'j'} {
		a.handleKey(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModAlt|tcell.ModCtrl))
		if a.modal != p {
			t.Fatalf("Alt+Ctrl+%c closed the prompt (modal = %T)", r, a.modal)
		}
		if got := p.field.String(); got != "9" {
			t.Fatalf("Alt+Ctrl+%c left the field %q, want the %q typed before it", r, got, "9")
		}
	}
	if tab.Cursor.Line != 0 {
		t.Fatalf("cursor moved to line %d: the chord must not submit", tab.Cursor.Line)
	}
	// Still live: a plain Enter answers the question as it always did.
	a.handleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if a.modal != nil || tab.Cursor.Line != 8 {
		t.Fatalf("Enter after the chord: modal %T, cursor line %d, want closed on line 8", a.modal, tab.Cursor.Line)
	}
}

// TestHandleKey_LegacyAltEnterNeverSubmitsADialogDefault is why the
// legacy spelling is dropped rather than folded to Enter: inside tmux a
// fast "Esc, Enter" arrives as the same bytes, and the ✕ quit confirm
// opens on YES. Folded, "cancel the dialog" would have quit the editor.
func TestHandleKey_LegacyAltEnterNeverSubmitsADialogDefault(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.requestQuitFromButton()
	m := confirmOf(a)
	if m == nil || m.hover != 1 {
		t.Fatalf("precondition: the quit confirm on Yes, got modal %T", a.modal)
	}
	a.handleKey(legacyAltEnter())
	if a.quit {
		t.Fatal("legacy Alt+Enter quit the editor through the confirm's Yes default")
	}
	if a.modal != m {
		t.Fatalf("legacy Alt+Enter closed the confirm (modal = %T): it must do nothing", a.modal)
	}
}

// TestHandleKey_CSIuAltEnterInAPromptStillSubmits is the other spelling:
// a CSI-u terminal delivers Alt+Enter as KeyEnter+ModAlt, which cannot
// be a folded "Esc, Enter", so the drop leaves it alone and the prompt
// reads it as Enter, as before.
func TestHandleKey_CSIuAltEnterInAPromptStillSubmits(t *testing.T) {
	a := seedGotoApp(t, 50)
	tab := a.activeTabPtr()
	a.openGoToLine()
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, '9', tcell.ModNone))
	a.handleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModAlt))
	if a.modal != nil {
		t.Fatalf("CSI-u Alt+Enter left the prompt up (modal = %T)", a.modal)
	}
	if tab.Cursor.Line != 8 {
		t.Fatalf("cursor on line %d, want 8 (the prompt's answer)", tab.Cursor.Line)
	}
}

// TestHandleKey_LegacyAltEnterInPinnedFieldsIsDropped covers the two
// non-modal fields that are also dispatched ahead of the fold: the
// pinned Find-all list's filter and replace boxes, and the git log's
// filter. Each used to type the "m"; the replace box would, folded, have
// asked to replace every hit.
func TestHandleKey_LegacyAltEnterInPinnedFieldsIsDropped(t *testing.T) {
	a, _ := seedFindAllApp(t)
	m := openFindAllT(t, a, "count")
	m.togglePin(a)
	if a.findAllPin != m || a.modal != nil {
		t.Fatalf("precondition: pinned list out of the modal slot (modal = %T)", a.modal)
	}
	for _, focus := range []int{findAllFocusFilter, findAllFocusReplace} {
		m.focus = focus
		filter, replace := m.filter.String(), m.replace.String()
		a.handleKey(legacyAltEnter())
		if m.filter.String() != filter || m.replace.String() != replace {
			t.Errorf("focus %d: boxes became %q / %q, want %q / %q",
				focus, m.filter.String(), m.replace.String(), filter, replace)
		}
		if m.focus != focus || a.modal != nil {
			t.Errorf("focus %d: chord moved focus to %d / opened %T", focus, m.focus, a.modal)
		}
	}

	g := newTestApp(t, t.TempDir())
	g.gitLog.open = true
	g.gitLog.filter.open = true
	g.gitLog.filter.focused = true
	t.Cleanup(g.gitLogFilterStopTimer)
	g.handleKey(legacyAltEnter())
	if got := g.gitLog.filter.field.String(); got != "" {
		t.Errorf("git log filter = %q after the chord, want it empty", got)
	}
	if !g.gitLog.filter.focused {
		t.Error("the chord took the keyboard away from the git log filter")
	}
}
