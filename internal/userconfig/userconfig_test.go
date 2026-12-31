// =============================================================================
// File: internal/userconfig/userconfig_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-04-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// Portions copyright 2026 Cloudmanic, LLC. Original author: Spicer Matthews.
// =============================================================================

package userconfig

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rohanthewiz/ced/internal/readme"
)

// TestDefaults pins the documented default — icons mode "auto" — so a
// future refactor of the Defaults helper can't silently flip user-
// visible behaviour for everyone who has no config file.
func TestDefaults(t *testing.T) {
	got := Defaults()
	if got.Icons != IconsAuto {
		t.Fatalf("Defaults().Icons = %q, want %q", got.Icons, IconsAuto)
	}
}

// TestLoadEmptyPath verifies that calling Load with no path resolves
// to defaults rather than an error — the editor uses this when
// XDG_CONFIG_HOME is unset and the user has no home directory (CI,
// containers without HOME, etc.).
func TestLoadEmptyPath(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load(\"\"): unexpected error: %v", err)
	}
	if cfg.Icons != IconsAuto {
		t.Fatalf("Load(\"\").Icons = %q, want %q", cfg.Icons, IconsAuto)
	}
}

// TestLoadMissingFile verifies a non-existent config file is treated
// as "no preferences set" — the common case for fresh installs.
func TestLoadMissingFile(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "does-not-exist.json"))
	if err != nil {
		t.Fatalf("Load(missing): unexpected error: %v", err)
	}
	if cfg.Icons != IconsAuto {
		t.Fatalf("missing file should yield default IconsAuto, got %q", cfg.Icons)
	}
}

// TestLoadEmptyFile covers the "user touched the file but didn't
// write anything" edge case — should be indistinguishable from no
// file at all.
func TestLoadEmptyFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load(empty): %v", err)
	}
	if cfg.Icons != IconsAuto {
		t.Fatalf("empty file should yield default, got %q", cfg.Icons)
	}
}

// TestLoadHappyValues exercises every recognised icons mode exactly
// once so a typo in the switch arms shows up immediately.
func TestLoadHappyValues(t *testing.T) {
	cases := map[string]IconsMode{
		`{"icons":"auto"}`: IconsAuto,
		`{"icons":"on"}`:   IconsOn,
		`{"icons":"off"}`:  IconsOff,
		`{"icons":"AUTO"}`: IconsAuto, // case-insensitive
		`{"icons":" On "}`: IconsOn,   // whitespace-tolerant
		`{}`:               IconsAuto, // omitted field uses default
	}
	for body, want := range cases {
		t.Run(body, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "config.json")
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatalf("seed: %v", err)
			}
			cfg, err := Load(p)
			if err != nil {
				t.Fatalf("Load(%s): %v", body, err)
			}
			if cfg.Icons != want {
				t.Fatalf("Load(%s).Icons = %q, want %q", body, cfg.Icons, want)
			}
		})
	}
}

// TestLoadUnknownValue verifies a typo in the icons field surfaces as
// a clear error rather than silently reverting to defaults — that's
// the bug we want users to notice and fix in their config file.
func TestLoadUnknownValue(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, []byte(`{"icons":"yes-please"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(p)
	if err == nil {
		t.Fatalf("expected error for unknown value, got nil")
	}
	if cfg.Icons != IconsAuto {
		t.Fatalf("on error should still return safe defaults, got %q", cfg.Icons)
	}
}

// TestLoadMalformedJSON verifies a syntactically broken config doesn't
// crash the editor — the user gets an error and the editor uses
// defaults until they fix the file.
func TestLoadMalformedJSON(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, []byte(`{not json`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatalf("expected error for malformed JSON, got nil")
	}
}

// TestLoadForwardCompat verifies the loader ignores top-level fields
// it doesn't recognise — so a future config.json with new keys keeps
// working on older binaries instead of erroring out.
func TestLoadForwardCompat(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	body := `{"icons":"on","theme":"future-feature","unknown_block":{"a":1}}`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("forward-compat config should not error, got %v", err)
	}
	if cfg.Icons != IconsOn {
		t.Fatalf("recognised field still expected: got %q", cfg.Icons)
	}
}

// TestDefaultPathHonoursXDG verifies XDG_CONFIG_HOME wins over the
// fallback when set — important for nix-style setups that move every
// dotfile out of $HOME.
func TestDefaultPathHonoursXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-test")
	got := DefaultPath()
	want := filepath.Join("/tmp/xdg-test", "ced", "config.json")
	if got != want {
		t.Fatalf("DefaultPath() = %q, want %q", got, want)
	}
}

// TestDefaultPathFallsBackToHome verifies the ~/.config fallback when
// XDG_CONFIG_HOME isn't set — the common path on macOS/Linux without
// XDG configured.
func TestDefaultPathFallsBackToHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/tmp/home-test")
	got := DefaultPath()
	want := filepath.Join("/tmp/home-test", ".config", "ced", "config.json")
	if got != want {
		t.Fatalf("DefaultPath() = %q, want %q", got, want)
	}
}

// TestRcPathHonoursXDG mirrors the DefaultPath XDG test for the grsh rc
// file: the two must resolve to the same directory (rc.grsh sits next to
// config.json), so config and shell customizations never split up.
func TestRcPathHonoursXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-test")
	got := RcPath()
	want := filepath.Join("/tmp/xdg-test", "ced", "rc.grsh")
	if got != want {
		t.Fatalf("RcPath() = %q, want %q", got, want)
	}
	// Same directory as the config file — the shared-helper guarantee.
	if filepath.Dir(got) != filepath.Dir(DefaultPath()) {
		t.Fatalf("RcPath dir %q != DefaultPath dir %q", filepath.Dir(got), filepath.Dir(DefaultPath()))
	}
}

// TestRcPathFallsBackToHome verifies the ~/.config/ced/rc.grsh fallback
// when XDG_CONFIG_HOME isn't set.
func TestRcPathFallsBackToHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/tmp/home-test")
	got := RcPath()
	want := filepath.Join("/tmp/home-test", ".config", "ced", "rc.grsh")
	if got != want {
		t.Fatalf("RcPath() = %q, want %q", got, want)
	}
}

// TestMCPPathSitsBesideConfig pins the MCP inventory's location: same
// directory as config.json under either resolution rule, so the editor's
// three config files never split across directories.
func TestMCPPathSitsBesideConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-test")
	got := MCPPath()
	want := filepath.Join("/tmp/xdg-test", "ced", "mcp.json")
	if got != want {
		t.Fatalf("MCPPath() = %q, want %q", got, want)
	}
	if filepath.Dir(got) != filepath.Dir(DefaultPath()) {
		t.Fatalf("MCPPath dir %q != DefaultPath dir %q", filepath.Dir(got), filepath.Dir(DefaultPath()))
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/tmp/home-test")
	got = MCPPath()
	want = filepath.Join("/tmp/home-test", ".config", "ced", "mcp.json")
	if got != want {
		t.Fatalf("MCPPath() fallback = %q, want %q", got, want)
	}
}

// TestDefaultsAutoSaveOn pins the documented auto-save default: on.
// Flipping this silently would change save semantics for every user
// with no config file, so it gets its own guard.
func TestDefaultsAutoSaveOn(t *testing.T) {
	if !Defaults().AutoSave {
		t.Fatal("Defaults().AutoSave = false, want true")
	}
}

// TestLoadAutoSaveValues exercises the recognised autosave values and
// the absent-field default, mirroring the icons table test.
func TestLoadAutoSaveValues(t *testing.T) {
	cases := map[string]bool{
		`{"autosave":"on"}`:    true,
		`{"autosave":"off"}`:   false,
		`{"autosave":" OFF "}`: false, // case/whitespace tolerant, like icons
		`{}`:                   true,  // omitted field keeps the default
	}
	dir := t.TempDir()
	for body, want := range cases {
		p := filepath.Join(dir, "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.AutoSave != want {
			t.Errorf("Load(%s).AutoSave = %v, want %v", body, cfg.AutoSave, want)
		}
	}
}

// TestLoadAutoSaveInvalid mirrors the icons rule: a typo'd value is
// an error the caller can flash, not a silent fallback that hides the
// user's mistake.
func TestLoadAutoSaveInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"autosave":"maybe"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid autosave value should error")
	}
}

// TestSaveAutoSave_CreatesFile covers the fresh-install path: no
// config file (or even config dir) exists yet, and persisting the
// toggle must create both.
func TestSaveAutoSave_CreatesFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nested", "config.json")
	if err := SaveAutoSave(p, false); err != nil {
		t.Fatalf("SaveAutoSave: %v", err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if cfg.AutoSave {
		t.Fatal("persisted off, loaded on")
	}
}

// TestSaveAutoSave_PreservesUnknownKeys is the forward-compat
// contract: the read-modify-write must round-trip keys this version
// of the binary doesn't know about, so toggling auto-save from an
// old ced can't strip settings written by a newer one.
func TestSaveAutoSave_PreservesUnknownKeys(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	seed := `{"icons":"on","future_setting":{"nested":true}}`
	if err := os.WriteFile(p, []byte(seed), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveAutoSave(p, true); err != nil {
		t.Fatalf("SaveAutoSave: %v", err)
	}
	data, _ := os.ReadFile(p)
	for _, want := range []string{`"icons"`, `"future_setting"`, `"nested"`, `"autosave"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("rewritten config lost %s: %s", want, data)
		}
	}
}

// TestSaveAutoSave_RefusesMalformedConfig pins the do-no-harm rule: a
// config the user hand-broke must be left alone, not replaced with a
// minimal file that eats their (fixable) settings.
func TestSaveAutoSave_RefusesMalformedConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{not json`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveAutoSave(p, true); err == nil {
		t.Fatal("malformed config should refuse the write")
	}
	data, _ := os.ReadFile(p)
	if string(data) != `{not json` {
		t.Fatalf("malformed config was modified: %q", data)
	}
}

// TestDefaultsTermDockBottom pins the default layout: the terminal is
// a bottom strip unless the user opted into the left dock.
func TestDefaultsTermDockBottom(t *testing.T) {
	if Defaults().TermDock != TermDockBottom {
		t.Fatalf("default termdock = %q, want %q", Defaults().TermDock, TermDockBottom)
	}
}

// TestLoadTermDockValues covers both accepted values plus the
// keep-the-default omission case.
func TestLoadTermDockValues(t *testing.T) {
	cases := []struct {
		json string
		want TermDock
	}{
		{`{"termdock": "left"}`, TermDockLeft},
		{`{"termdock": "bottom"}`, TermDockBottom},
		{`{"icons": "off"}`, TermDockBottom}, // omitted → default
	}
	for _, tc := range cases {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(tc.json), 0644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("Load(%s): %v", tc.json, err)
		}
		if cfg.TermDock != tc.want {
			t.Errorf("Load(%s).TermDock = %q, want %q", tc.json, cfg.TermDock, tc.want)
		}
	}
}

// TestLoadTermDockInvalid surfaces a typo as an error rather than
// silently snapping to the default — same contract as icons/autosave.
func TestLoadTermDockInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"termdock": "sideways"}`), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected an error for an unknown termdock value")
	}
}

// TestSaveTermDock_RoundTripsAndPreserves saves the preference into a
// config that already has hand-set keys and verifies both survive —
// the same unknown-key guarantee SaveAutoSave makes.
func TestSaveTermDock_RoundTripsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveTermDock(path, TermDockLeft); err != nil {
		t.Fatalf("SaveTermDock: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.TermDock != TermDockLeft || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: termdock=%q icons=%q", cfg.TermDock, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestDefaultsExecMarksOn pins the documented default: the executable
// '*' marker is shown unless the user opts out. Flipping this silently
// would change the file tree's look for everyone with no config file.
func TestDefaultsExecMarksOn(t *testing.T) {
	if !Defaults().ExecMarks {
		t.Fatal("Defaults().ExecMarks = false, want true")
	}
}

// TestLoadExecMarksValues exercises the recognised execmarks values and
// the absent-field default, mirroring the icons/autosave tables.
func TestLoadExecMarksValues(t *testing.T) {
	cases := map[string]bool{
		`{"execmarks":"on"}`:    true,
		`{"execmarks":"off"}`:   false,
		`{"execmarks":" OFF "}`: false, // case/whitespace tolerant
		`{}`:                    true,  // omitted field keeps the default
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.ExecMarks != want {
			t.Errorf("Load(%s).ExecMarks = %v, want %v", body, cfg.ExecMarks, want)
		}
	}
}

// TestDefaultsWordHLOn pins the documented default: the matching-word
// highlight is on unless the user opts out. Flipping this silently would
// change what the editor body looks like for everyone with no config.
func TestDefaultsWordHLOn(t *testing.T) {
	if !Defaults().WordHL {
		t.Fatal("Defaults().WordHL = false, want true")
	}
}

// TestLoadWordHLValues exercises the recognised wordhl values and the
// absent-field default, mirroring the execmarks table.
func TestLoadWordHLValues(t *testing.T) {
	cases := map[string]bool{
		`{"wordhl":"on"}`:    true,
		`{"wordhl":"off"}`:   false,
		`{"wordhl":" OFF "}`: false, // case/whitespace tolerant
		`{}`:                 true,  // omitted field keeps the default
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.WordHL != want {
			t.Errorf("Load(%s).WordHL = %v, want %v", body, cfg.WordHL, want)
		}
	}
}

// TestSaveWordHL_RoundTripsAndPreserves makes the same unknown-key
// guarantee for the new key that every other Save* helper makes.
func TestSaveWordHL_RoundTripsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveWordHL(path, false); err != nil {
		t.Fatalf("SaveWordHL: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.WordHL || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: wordhl=%v icons=%q", cfg.WordHL, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestPluginsDefaultsOn pins the shipped default. Having written a
// manifest is itself the opt-in — nothing exists to run until the user
// creates one — so this key is a kill switch, not a feature gate.
func TestPluginsDefaultsOn(t *testing.T) {
	if !Defaults().Plugins {
		t.Fatal("Defaults().Plugins = false, want true")
	}
}

// TestLoadPluginsValues exercises the recognised plugins values and the
// absent-field default, mirroring the wordhl table.
func TestLoadPluginsValues(t *testing.T) {
	cases := map[string]bool{
		`{"plugins":"on"}`:    true,
		`{"plugins":"off"}`:   false,
		`{"plugins":" OFF "}`: false, // case/whitespace tolerant
		`{}`:                  true,  // omitted field keeps the default
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.Plugins != want {
			t.Errorf("Load(%s).Plugins = %v, want %v", body, cfg.Plugins, want)
		}
	}
}

// TestSavePlugins_RoundTripsAndPreserves makes the same unknown-key
// guarantee for the new key that every other Save* helper makes.
func TestSavePlugins_RoundTripsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SavePlugins(path, false); err != nil {
		t.Fatalf("SavePlugins: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.Plugins || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: plugins=%v icons=%q", cfg.Plugins, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestLoadPluginsInvalid mirrors the wordhl rule: a typo'd value is an
// error the caller can flash, not a silent fallback.
func TestLoadPluginsInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"plugins":"maybe"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid plugins value should error")
	}
}

// TestChatsDir_SharesTheConfigDirectory pins that the chat archive
// resolves beside every other ced config file — the whole point of
// routing it through configFilePath.
func TestChatsDir_SharesTheConfigDirectory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := ChatsDir(), filepath.Join("/xdg", "ced", "chats"); got != want {
		t.Errorf("ChatsDir() = %q, want %q", got, want)
	}
	if filepath.Dir(ChatsDir()) != filepath.Dir(DefaultPath()) {
		t.Error("chats dir drifted out of the config directory")
	}
}

// TestPluginsDir_SharesTheConfigDirectory pins that the plugins
// directory resolves beside every other ced config file — the whole
// point of routing it through configFilePath.
func TestPluginsDir_SharesTheConfigDirectory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := PluginsDir(), filepath.Join("/xdg", "ced", "plugins"); got != want {
		t.Errorf("PluginsDir() = %q, want %q", got, want)
	}
	if filepath.Dir(PluginsDir()) != filepath.Dir(DefaultPath()) {
		t.Error("plugins dir drifted out of the config directory")
	}
}

// TestRecoverDir_SharesTheConfigDirectory pins that crash rescues land
// beside every other ced config file — the one home the exit note and
// the README point at.
func TestRecoverDir_SharesTheConfigDirectory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := RecoverDir(), filepath.Join("/xdg", "ced", "recover"); got != want {
		t.Errorf("RecoverDir() = %q, want %q", got, want)
	}
	if filepath.Dir(RecoverDir()) != filepath.Dir(DefaultPath()) {
		t.Error("recover dir drifted out of the config directory")
	}
}

// TestFavoritesPath_SharesTheConfigDirectory is the same smoke test the
// other config locations get: favorites.json must resolve beside every
// other ced config file, which is the whole point of routing it through
// configFilePath rather than letting internal/favorites build a path of
// its own.
func TestFavoritesPath_SharesTheConfigDirectory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := FavoritesPath(), filepath.Join("/xdg", "ced", "favorites.json"); got != want {
		t.Errorf("FavoritesPath() = %q, want %q", got, want)
	}
	if filepath.Dir(FavoritesPath()) != filepath.Dir(DefaultPath()) {
		t.Error("favorites.json drifted out of the config directory")
	}
}

// TestDictionaryPath_SharesTheConfigDirectory: the spell check's user
// word list resolves beside every other ced config file.
func TestDictionaryPath_SharesTheConfigDirectory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := DictionaryPath(), filepath.Join("/xdg", "ced", "dictionary.txt"); got != want {
		t.Errorf("DictionaryPath() = %q, want %q", got, want)
	}
	if filepath.Dir(DictionaryPath()) != filepath.Dir(DefaultPath()) {
		t.Error("dictionary.txt drifted out of the config directory")
	}
}

// TestLoadWordHLInvalid mirrors the execmarks rule: a typo'd value is an
// error the caller can flash, not a silent fallback.
func TestLoadWordHLInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"wordhl":"maybe"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid wordhl value should error")
	}
}

// TestLoadExecMarksInvalid mirrors the icons/autosave rule: a typo'd
// value is an error the caller can flash, not a silent fallback.
func TestLoadExecMarksInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"execmarks":"sometimes"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid execmarks value should error")
	}
}

// TestSaveExecMarks_RoundTripsAndPreserves saves the preference into a
// config that already has hand-set keys and verifies both survive — the
// same unknown-key guarantee SaveAutoSave makes.
func TestSaveExecMarks_RoundTripsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveExecMarks(path, false); err != nil {
		t.Fatalf("SaveExecMarks: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.ExecMarks || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: execmarks=%v icons=%q", cfg.ExecMarks, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestDefaultsCopilotOn pins the Copilot default: on, because the
// sidecar only ever spawns when the user installed its binary — PATH
// presence is the real opt-in, this key is just the opt-out.
func TestDefaultsCopilotOn(t *testing.T) {
	if !Defaults().Copilot {
		t.Fatal("Defaults().Copilot = false, want true")
	}
}

// TestLoadCopilotValues exercises the recognised copilot values and the
// absent-field default, mirroring the icons/autosave/execmarks tables.
func TestLoadCopilotValues(t *testing.T) {
	cases := map[string]bool{
		`{"copilot":"on"}`:    true,
		`{"copilot":"off"}`:   false,
		`{"copilot":" OFF "}`: false, // case/whitespace tolerant
		`{}`:                  true,  // omitted field keeps the default
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.Copilot != want {
			t.Errorf("Load(%s).Copilot = %v, want %v", body, cfg.Copilot, want)
		}
	}
}

// TestLoadCopilotInvalid mirrors the house rule for every key: a typo'd
// value is an error the caller can flash, not a silent fallback.
func TestLoadCopilotInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"copilot":"maybe"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid copilot value should error")
	}
}

// TestSaveCopilot_RoundTripsAndPreserves saves the preference into a
// config that already has hand-set keys and verifies both survive — the
// same unknown-key guarantee every SaveX makes.
func TestSaveCopilot_RoundTripsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveCopilot(path, false); err != nil {
		t.Fatalf("SaveCopilot: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.Copilot || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: copilot=%v icons=%q", cfg.Copilot, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestDefaultsSuggestionsOn pins the ghost-text default: on. The key
// exists so a user can keep the sidecar for sign-in/chat while opting
// out of just the inline completions.
func TestDefaultsSuggestionsOn(t *testing.T) {
	if !Defaults().Suggestions {
		t.Fatal("Defaults().Suggestions = false, want true")
	}
}

// TestLoadSuggestionsValues exercises the recognised suggestions values
// and the absent-field default, mirroring the copilot table.
func TestLoadSuggestionsValues(t *testing.T) {
	cases := map[string]bool{
		`{"suggestions":"on"}`:    true,
		`{"suggestions":"off"}`:   false,
		`{"suggestions":" OFF "}`: false, // case/whitespace tolerant
		`{}`:                      true,  // omitted field keeps the default
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.Suggestions != want {
			t.Errorf("Load(%s).Suggestions = %v, want %v", body, cfg.Suggestions, want)
		}
	}
}

// TestLoadSuggestionsInvalid mirrors the house rule for every key: a
// typo'd value is an error the caller can flash, not a silent fallback.
func TestLoadSuggestionsInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"suggestions":"sometimes"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid suggestions value should error")
	}
}

// TestSaveSuggestions_RoundTripsAndPreserves saves the preference into
// a config that already has hand-set keys and verifies both survive —
// the same unknown-key guarantee every SaveX makes.
func TestSaveSuggestions_RoundTripsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveSuggestions(path, false); err != nil {
		t.Fatalf("SaveSuggestions: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.Suggestions || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: suggestions=%v icons=%q", cfg.Suggestions, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestChatContext_Defaults pins the auto-attach default: on. A chat
// panel inside an editor exists to answer questions about the file
// you're looking at, so it has to see it without being asked.
func TestChatContext_Defaults(t *testing.T) {
	if !Defaults().ChatContext {
		t.Fatal("Defaults().ChatContext = false, want true")
	}
}

// TestLoadChatContextValues exercises the recognised chatcontext values
// and the absent-field default, mirroring the suggestions table.
func TestLoadChatContextValues(t *testing.T) {
	cases := map[string]bool{
		`{"chatcontext":"on"}`:    true,
		`{"chatcontext":"off"}`:   false,
		`{"chatcontext":" OFF "}`: false, // case/whitespace tolerant
		`{}`:                      true,  // omitted field keeps the default
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.ChatContext != want {
			t.Errorf("Load(%s).ChatContext = %v, want %v", body, cfg.ChatContext, want)
		}
	}
}

// TestLoadChatContextInvalid mirrors the house rule for every key: a
// typo'd value is an error the caller can flash, not a silent fallback.
func TestLoadChatContextInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"chatcontext":"maybe"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid chatcontext value should error")
	}
}

// TestSaveChatContext_RoundTripsAndPreserves saves the preference into
// a config that already has hand-set keys and verifies both survive —
// the same unknown-key guarantee every SaveX makes.
func TestSaveChatContext_RoundTripsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveChatContext(path, false); err != nil {
		t.Fatalf("SaveChatContext: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.ChatContext || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: chatcontext=%v icons=%q", cfg.ChatContext, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestChatModel_LoadAndSave pins the chatmodel key: absent means ""
// (agent default), any non-blank id loads trimmed and un-validated
// (the roster is server-defined), and SaveChatModel round-trips
// alongside hand-set keys like every other SaveX.
func TestChatModel_LoadAndSave(t *testing.T) {
	if got := Defaults().ChatModel; got != "" {
		t.Fatalf("default ChatModel = %q, want empty", got)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"chatmodel\": \"  claude-sonnet-4.6  \",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ChatModel != "claude-sonnet-4.6" {
		t.Fatalf("ChatModel = %q, want trimmed id", cfg.ChatModel)
	}
	if err := SaveChatModel(path, "gpt-5.5"); err != nil {
		t.Fatalf("SaveChatModel: %v", err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.ChatModel != "gpt-5.5" {
		t.Fatalf("round trip: ChatModel = %q", cfg.ChatModel)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestChatAgent_LoadAndSave pins the chatagent key: absent means ""
// (default backend), any non-blank id loads trimmed and lowercased but
// un-validated (the registry is app-layer knowledge, and an id from a
// newer or older ced must not break config loading), and SaveChatAgent
// round-trips alongside hand-set keys like every other SaveX.
func TestChatAgent_LoadAndSave(t *testing.T) {
	if got := Defaults().ChatAgent; got != "" {
		t.Fatalf("default ChatAgent = %q, want empty", got)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"chatagent\": \"  Claude  \",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ChatAgent != "claude" {
		t.Fatalf("ChatAgent = %q, want trimmed lowercased id", cfg.ChatAgent)
	}
	if err := SaveChatAgent(path, "copilot"); err != nil {
		t.Fatalf("SaveChatAgent: %v", err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.ChatAgent != "copilot" {
		t.Fatalf("round trip: ChatAgent = %q", cfg.ChatAgent)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestChatWrite_LoadAndSave pins the chatwrite key end to end: it
// defaults ON (the shipped posture — every change still asks permission
// first), the recognised values load case-insensitively, an omitted
// field keeps the default, a typo errors rather than silently choosing a
// trust level for the user, and SaveChatWrite round-trips beside
// hand-set keys.
func TestChatWrite_LoadAndSave(t *testing.T) {
	if !Defaults().ChatWrite {
		t.Fatal("Defaults().ChatWrite = false, want true")
	}
	cases := map[string]bool{
		`{"chatwrite":"on"}`:    true,
		`{"chatwrite":"off"}`:   false,
		`{"chatwrite":" OFF "}`: false,
		`{}`:                    true,
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.ChatWrite != want {
			t.Errorf("Load(%s).ChatWrite = %v, want %v", body, cfg.ChatWrite, want)
		}
	}

	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"chatwrite":"sometimes"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid chatwrite value should error")
	}

	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveChatWrite(path, false); err != nil {
		t.Fatalf("SaveChatWrite: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.ChatWrite || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: chatwrite=%v icons=%q", cfg.ChatWrite, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestCommitMsgTrailer_LoadAndSave pins the commitmsgtrailer key end to
// end: it defaults ON (a machine drafted the sentence, and the trailer
// is the record of that), the recognised values load case-insensitively,
// an omitted field keeps the default, a typo errors rather than quietly
// deciding attribution for the user, and SaveCommitMsgTrailer
// round-trips beside hand-set keys.
//
// The camelCase spelling matters enough to pin: the roadmap wrote the
// key as "commitMsgTrailer" while every key here is lowercase, and
// encoding/json's case-insensitive tag matching is what makes both
// spellings land on the same field. A user copying either one out of a
// document gets the setting they meant.
func TestCommitMsgTrailer_LoadAndSave(t *testing.T) {
	if !Defaults().CommitMsgTrailer {
		t.Fatal("Defaults().CommitMsgTrailer = false, want true")
	}
	cases := map[string]bool{
		`{"commitmsgtrailer":"on"}`:    true,
		`{"commitmsgtrailer":"off"}`:   false,
		`{"commitmsgtrailer":" OFF "}`: false,
		`{"commitMsgTrailer":"off"}`:   false, // the roadmap's spelling
		`{}`:                           true,
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.CommitMsgTrailer != want {
			t.Errorf("Load(%s).CommitMsgTrailer = %v, want %v", body, cfg.CommitMsgTrailer, want)
		}
	}

	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"commitmsgtrailer":"sometimes"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid commitmsgtrailer value should error")
	}

	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveCommitMsgTrailer(path, false); err != nil {
		t.Fatalf("SaveCommitMsgTrailer: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.CommitMsgTrailer || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: commitmsgtrailer=%v icons=%q", cfg.CommitMsgTrailer, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestTheme_LoadAndSave pins the theme key: absent means "" (the
// editor's shipped default), any non-blank name loads trimmed and
// lowercased but un-validated — the theme registry includes files the
// user adds and removes between runs, so an unresolvable name has to be
// a silent fallback at resolve time rather than a config-load failure
// that stops the editor starting. SaveTheme round-trips alongside
// hand-set keys like every other SaveX.
func TestTheme_LoadAndSave(t *testing.T) {
	if got := Defaults().Theme; got != "" {
		t.Fatalf("default Theme = %q, want empty", got)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"theme\": \"  Solarized-Light  \",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Theme != "solarized-light" {
		t.Fatalf("Theme = %q, want the trimmed, lowercased name", cfg.Theme)
	}
	// A name no build of ced has ever shipped still loads cleanly —
	// that's the whole point of not validating here.
	if err := SaveTheme(path, "my-own-theme"); err != nil {
		t.Fatalf("SaveTheme: %v", err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.Theme != "my-own-theme" {
		t.Fatalf("round trip: Theme = %q", cfg.Theme)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestThemesDirSitsBesideConfig pins the themes directory's location
// against config.json's, so the two config locations can never drift
// into different directories — the same invariant TestMCPPathSitsBesideConfig
// pins for mcp.json.
func TestThemesDirSitsBesideConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := ThemesDir(), filepath.Join("/xdg", "ced", "themes"); got != want {
		t.Fatalf("ThemesDir() = %q, want %q", got, want)
	}
	if got, want := filepath.Dir(ThemesDir()), filepath.Dir(DefaultPath()); got != want {
		t.Fatalf("themes dir lives in %q but config.json lives in %q", got, want)
	}
}

// TestSkillsDirSitsBesideConfig pins ced's own skills directory the same
// way, including the home fallback: it is one of three directories the
// skill inventory scans, and a drift here would send the editor looking
// somewhere the user never wrote to.
func TestSkillsDirSitsBesideConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := SkillsDir(), filepath.Join("/xdg", "ced", "skills"); got != want {
		t.Fatalf("SkillsDir() = %q, want %q", got, want)
	}
	if got, want := filepath.Dir(SkillsDir()), filepath.Dir(DefaultPath()); got != want {
		t.Fatalf("skills dir lives in %q but config.json lives in %q", got, want)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/tmp/home-test")
	if got, want := SkillsDir(), filepath.Join("/tmp/home-test", ".config", "ced", "skills"); got != want {
		t.Fatalf("SkillsDir() fallback = %q, want %q", got, want)
	}
}

// TestLoad_FindAllDock covers the Find-all dock key: absent keeps the
// top-strip default, "right" selects the column, and an unknown value is
// an error rather than a silent fallback (the same contract termdock has
// — a typo'd layout key should be reported, not ignored).
func TestLoad_FindAllDock(t *testing.T) {
	cases := []struct {
		name    string
		json    string
		want    FindAllDock
		wantErr bool
	}{
		{"absent", `{}`, FindAllDockTop, false},
		{"top", `{"findalldock": "top"}`, FindAllDockTop, false},
		{"right", `{"findalldock": "right"}`, FindAllDockRight, false},
		{"cased", `{"findalldock": "RIGHT"}`, FindAllDockRight, false},
		{"bogus", `{"findalldock": "sideways"}`, FindAllDockTop, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(c.json), 0644); err != nil {
				t.Fatalf("seed: %v", err)
			}
			cfg, err := Load(path)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if cfg.FindAllDock != c.want {
				t.Errorf("FindAllDock = %q, want %q", cfg.FindAllDock, c.want)
			}
		})
	}
}

// TestLoad_AutoSaveDelay covers the idle-window key. It is the one key
// here with two different failure answers, deliberately: a typo is LOUD
// (a silently ignored value is one the user believes is in effect), but
// a value merely out of range is CLAMPED in silence, because "50ms" is
// still a coherent expression of "save aggressively" and refusing the
// whole config over it would help nobody.
func TestLoad_AutoSaveDelay(t *testing.T) {
	cases := []struct {
		name    string
		json    string
		want    time.Duration
		wantErr bool
	}{
		{"absent", `{}`, DefaultAutoSaveDelay, false},
		{"empty", `{"autosavedelay": ""}`, DefaultAutoSaveDelay, false},
		{"duration", `{"autosavedelay": "12s"}`, 12 * time.Second, false},
		{"millis", `{"autosavedelay": "2500ms"}`, 2500 * time.Millisecond, false},
		{"minutes", `{"autosavedelay": "1m"}`, time.Minute, false},
		{"bare seconds", `{"autosavedelay": "30"}`, 30 * time.Second, false},
		{"padded", `{"autosavedelay": "  8s  "}`, 8 * time.Second, false},
		{"below floor", `{"autosavedelay": "10ms"}`, MinAutoSaveDelay, false},
		{"above ceiling", `{"autosavedelay": "1h"}`, MaxAutoSaveDelay, false},
		{"garbage", `{"autosavedelay": "soon"}`, DefaultAutoSaveDelay, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(c.json), 0644); err != nil {
				t.Fatalf("seed: %v", err)
			}
			cfg, err := Load(path)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if cfg.AutoSaveDelay != c.want {
				t.Errorf("AutoSaveDelay = %v, want %v", cfg.AutoSaveDelay, c.want)
			}
		})
	}
}

// TestSaveAutoSave_RoundTripsDelayKey pins the interaction that made the
// value a string rather than a JSON number: saveKey rewrites the whole
// file through a map[string]any, so flipping the ≡ auto-save toggle must
// leave a hand-written autosavedelay exactly as the user typed it.
func TestSaveAutoSave_RoundTripsDelayKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := `{"icons": "off", "autosavedelay": "12s", "somethingnew": "keep me"}`
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveAutoSave(path, false); err != nil {
		t.Fatalf("save: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if cfg.AutoSave {
		t.Fatal("the toggle did not persist")
	}
	if cfg.AutoSaveDelay != 12*time.Second {
		t.Fatalf("AutoSaveDelay = %v, want the hand-written 12s", cfg.AutoSaveDelay)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "keep me") {
		t.Fatalf("unknown key dropped: %s", raw)
	}
}

// TestSaveFindAllDock_RoundTripsUnknownKeys pins the save path's promise:
// writing the dock preference must not drop keys this build doesn't know
// about (a config written by a newer ced, or a hand-added comment key).
func TestSaveFindAllDock_RoundTripsUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"icons": "off", "somethingnew": "keep me"}`), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveFindAllDock(path, FindAllDockRight); err != nil {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, want := range []string{`"findalldock": "right"`, `"somethingnew": "keep me"`, `"icons": "off"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config = %s, want it to contain %s", data, want)
		}
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if cfg.FindAllDock != FindAllDockRight {
		t.Errorf("reloaded FindAllDock = %q, want right", cfg.FindAllDock)
	}
}

// TestLoad_BlameStyle covers the blame-look key: absent keeps the
// banded default, either spelling selects its style, and an unknown
// value is an error rather than a silent fallback, like every other
// enumerated key here.
func TestLoad_BlameStyle(t *testing.T) {
	cases := []struct {
		name    string
		json    string
		want    BlameStyle
		wantErr bool
	}{
		{"absent", `{}`, BlameStyleBands, false},
		{"bands", `{"blamestyle": "bands"}`, BlameStyleBands, false},
		{"compact", `{"blamestyle": "compact"}`, BlameStyleCompact, false},
		{"cased", `{"blamestyle": " Compact "}`, BlameStyleCompact, false},
		{"bogus", `{"blamestyle": "rainbow"}`, BlameStyleBands, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(c.json), 0644); err != nil {
				t.Fatalf("seed: %v", err)
			}
			cfg, err := Load(path)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if cfg.BlameStyle != c.want {
				t.Errorf("BlameStyle = %q, want %q", cfg.BlameStyle, c.want)
			}
		})
	}
}

// TestSaveBlameStyle_RoundTripsUnknownKeys pins the saveKey contract for
// the new key: hand-set keys survive, and the value reloads.
func TestSaveBlameStyle_RoundTripsUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"icons": "off", "somethingnew": "keep me"}`), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveBlameStyle(path, BlameStyleCompact); err != nil {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, want := range []string{`"blamestyle": "compact"`, `"somethingnew": "keep me"`, `"icons": "off"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config = %s, want it to contain %s", data, want)
		}
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if cfg.BlameStyle != BlameStyleCompact {
		t.Errorf("reloaded BlameStyle = %q, want compact", cfg.BlameStyle)
	}
}

// TestSession_LoadAndSave pins the session key: default on (an editor
// pointed at a project should give the project back), "off" honoured,
// an unknown value reported rather than silently ignored, and SaveSession
// round-tripping alongside hand-set keys like every other SaveX.
func TestSession_LoadAndSave(t *testing.T) {
	if !Defaults().Session {
		t.Fatal("Defaults().Session = false, want true")
	}
	cases := map[string]bool{
		`{"session":"on"}`:    true,
		`{"session":"off"}`:   false,
		`{"session":" OFF "}`: false,
		`{}`:                  true,
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.Session != want {
			t.Errorf("Load(%s).Session = %v, want %v", body, cfg.Session, want)
		}
	}

	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"session":"maybe"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid session value should error")
	}

	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveSession(path, false); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.Session || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: session=%v icons=%q", cfg.Session, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestStatePathSitsBesideConfig pins state.json into the same directory
// as config.json, under XDG and the home fallback both. The two files are
// deliberately separate — machine churn vs. hand-edited preferences — but
// they must never end up in different DIRECTORIES, or a user who moves
// their config would leave half the editor's state behind.
func TestStatePathSitsBesideConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got, want := StatePath(), filepath.Join("/xdg", "ced", "state.json"); got != want {
		t.Fatalf("StatePath() = %q, want %q", got, want)
	}
	if got, want := filepath.Dir(StatePath()), filepath.Dir(DefaultPath()); got != want {
		t.Fatalf("state.json lives in %q but config.json lives in %q", got, want)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/tmp/home-test")
	if got, want := StatePath(), filepath.Join("/tmp/home-test", ".config", "ced", "state.json"); got != want {
		t.Fatalf("StatePath() fallback = %q, want %q", got, want)
	}
}

// TestRemote_LoadAndSave pins the remote key: default on (one instance
// per project inside tmux is the whole premise, and without the socket
// $EDITOR nests a second editor inside the first), "off" honoured, an
// unknown value reported rather than silently ignored, and SaveRemote
// round-tripping alongside hand-set keys like every other SaveX.
func TestRemote_LoadAndSave(t *testing.T) {
	if !Defaults().Remote {
		t.Fatal("Defaults().Remote = false, want true")
	}
	cases := map[string]bool{
		`{"remote":"on"}`:    true,
		`{"remote":"off"}`:   false,
		`{"remote":" OFF "}`: false,
		`{}`:                 true,
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.Remote != want {
			t.Errorf("Load(%s).Remote = %v, want %v", body, cfg.Remote, want)
		}
	}

	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"remote":"sometimes"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid remote value should error")
	}

	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveRemote(path, false); err != nil {
		t.Fatalf("SaveRemote: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.Remote || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: remote=%v icons=%q", cfg.Remote, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestLoadRetiredScrollbarKey pins that a config.json left over from the
// scrollbar era still loads. The bar was replaced by the ▴/▾ overflow
// markers, which cost no layout and so have nothing to toggle; the key is
// no longer read, and the one thing that must not happen is a stale
// "scrollbar" entry turning into a startup error over a preference that
// has no meaning any more.
func TestLoadRetiredScrollbarKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"scrollbar":"off","icons":"on"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load with a retired key: %v", err)
	}
	if cfg.Icons != IconsOn {
		t.Errorf("Icons = %q, want %q — the rest of the file must still parse", cfg.Icons, IconsOn)
	}
}

// TestDefaultsTreeAutoFitOn pins the documented default: the sidebar
// sizes itself to the file tree unless the user opts out (or drags the
// splitter, which writes the opt-out for them).
func TestDefaultsTreeAutoFitOn(t *testing.T) {
	if !Defaults().TreeAutoFit {
		t.Fatal("Defaults().TreeAutoFit = false, want true")
	}
}

// TestLoadTreeAutoFitValues exercises the recognised treeautofit values
// and the absent-field default, mirroring the execmarks table.
func TestLoadTreeAutoFitValues(t *testing.T) {
	cases := map[string]bool{
		`{"treeautofit":"on"}`:    true,
		`{"treeautofit":"off"}`:   false,
		`{"treeautofit":" OFF "}`: false, // case/whitespace tolerant
		`{}`:                      true,  // omitted field keeps the default
	}
	for body, want := range cases {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.TreeAutoFit != want {
			t.Errorf("Load(%s).TreeAutoFit = %v, want %v", body, cfg.TreeAutoFit, want)
		}
	}
}

// TestLoadTreeAutoFitInvalid mirrors the execmarks rule: a typo'd value is
// an error the caller can flash, not a silent fallback — a preference the
// user believes is off has to be off.
func TestLoadTreeAutoFitInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"treeautofit":"sometimes"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("invalid treeautofit value should error")
	}
}

// TestSaveTreeAutoFit_RoundTripsAndPreserves makes the same unknown-key
// guarantee for the new key that every other Save* helper makes — it
// matters here because a splitter drag writes this one behind the user's
// back and must not eat the rest of their config.
func TestSaveTreeAutoFit_RoundTripsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := "{\n  \"icons\": \"on\",\n  \"future-key\": 42\n}\n"
	if err := os.WriteFile(path, []byte(seed), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveTreeAutoFit(path, false); err != nil {
		t.Fatalf("SaveTreeAutoFit: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if cfg.TreeAutoFit || cfg.Icons != IconsOn {
		t.Fatalf("round trip lost values: treeautofit=%v icons=%q", cfg.TreeAutoFit, cfg.Icons)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "future-key") {
		t.Fatal("unknown key was dropped by the save round-trip")
	}
}

// TestLoadUnknownKeysAreIgnored pins the tolerance every retired key
// leans on: a config.json carrying a preference this version no longer
// models still loads, and the rest of the file still parses. Tool
// windows retired "toolstripes" (the button rails are gone — the ≡ Tool
// windows group is how you reach a collapsed tool) after it had existed
// for one commit, so nothing models it any more.
func TestLoadUnknownKeysAreIgnored(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"toolstripes":"off","icons":"on"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load with an unknown key: %v", err)
	}
	if cfg.Icons != IconsOn {
		t.Errorf("Icons = %q, want %q — the rest of the file must still parse", cfg.Icons, IconsOn)
	}
}

// TestLoadRetiredTermDockKey pins that a config.json from before tool
// windows still loads. "termdock" answered "which edge does the terminal
// go on" globally; every panel's edge is now a per-project fact in
// state.json, so the key has no meaning left — but a key ced wrote
// itself must never become a startup error. Same treatment "scrollbar"
// got.
func TestLoadRetiredTermDockKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"termdock":"left","icons":"on"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("Load with a retired key: %v", err)
	}
	if cfg.Icons != IconsOn {
		t.Errorf("Icons = %q, want %q — the rest of the file must still parse", cfg.Icons, IconsOn)
	}
}

// TestInlayHintsKey pins the inlayhints key end to end: on by default,
// both values recognised, a typo REPORTED rather than ignored, and a
// save that round-trips without dropping keys it does not model.
func TestInlayHintsKey(t *testing.T) {
	if !Defaults().InlayHints {
		t.Fatal("Defaults().InlayHints = false, want true")
	}
	for body, want := range map[string]bool{
		`{"inlayhints":"on"}`:  true,
		`{"inlayhints":"off"}`: false,
		`{}`:                   true,
	} {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil || cfg.InlayHints != want {
			t.Errorf("Load(%s) = %v, %v; want %v", body, cfg.InlayHints, err, want)
		}
	}
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"inlayhints":"maybe"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Error("a bad value should be reported")
	}

	if err := os.WriteFile(p, []byte("{\n  \"future-key\": 42\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveInlayHints(p, false); err != nil {
		t.Fatalf("SaveInlayHints: %v", err)
	}
	cfg, err := Load(p)
	data, _ := os.ReadFile(p)
	if err != nil || cfg.InlayHints || !strings.Contains(string(data), "future-key") {
		t.Errorf("round trip: cfg=%v err=%v file=%s", cfg.InlayHints, err, data)
	}
}

// TestDiagNoteKey pins the diagnote key end to end: on by default, both
// values recognised, a typo REPORTED rather than ignored, and a save that
// round-trips without dropping keys it does not model.
func TestDiagNoteKey(t *testing.T) {
	if !Defaults().DiagNote {
		t.Fatal("Defaults().DiagNote = false, want true")
	}
	for body, want := range map[string]bool{
		`{"diagnote":"on"}`:  true,
		`{"diagnote":"off"}`: false,
		`{}`:                 true,
	} {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil || cfg.DiagNote != want {
			t.Errorf("Load(%s) = %v, %v; want %v", body, cfg.DiagNote, err, want)
		}
	}
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"diagnote":"maybe"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Error("a bad value should be reported")
	}

	if err := os.WriteFile(p, []byte("{\n  \"future-key\": 42\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveDiagNote(p, false); err != nil {
		t.Fatalf("SaveDiagNote: %v", err)
	}
	cfg, err := Load(p)
	data, _ := os.ReadFile(p)
	if err != nil || cfg.DiagNote || !strings.Contains(string(data), "future-key") {
		t.Errorf("round trip: cfg=%v err=%v file=%s", cfg.DiagNote, err, data)
	}
}

// TestSpellCheckKey pins the spellcheck key end to end: on by default,
// both values recognised, a typo REPORTED rather than ignored, and a save
// that round-trips without dropping keys it does not model.
func TestSpellCheckKey(t *testing.T) {
	if !Defaults().SpellCheck {
		t.Fatal("Defaults().SpellCheck = false, want true")
	}
	for body, want := range map[string]bool{
		`{"spellcheck":"on"}`:  true,
		`{"spellcheck":"off"}`: false,
		`{"spellcheck":false}`: false, // JSON booleans mean on/off
		`{}`:                   true,
	} {
		p := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil || cfg.SpellCheck != want {
			t.Errorf("Load(%s) = %v, %v; want %v", body, cfg.SpellCheck, err, want)
		}
	}
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"spellcheck":"maybe"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Error("a bad value should be reported")
	}

	if err := os.WriteFile(p, []byte("{\n  \"future-key\": 42\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveSpellCheck(p, false); err != nil {
		t.Fatalf("SaveSpellCheck: %v", err)
	}
	cfg, err := Load(p)
	data, _ := os.ReadFile(p)
	if err != nil || cfg.SpellCheck || !strings.Contains(string(data), "future-key") {
		t.Errorf("round trip: cfg=%v err=%v file=%s", cfg.SpellCheck, err, data)
	}
}

// TestLoadTerminal pins the "terminal" key's two halves: keywords fold
// to their canonical spelling (blank and absent mean auto), and any
// other value is a command line kept verbatim — case and inner spacing
// included, since `open -a Ghostty` is not `open -a ghostty`.
func TestLoadTerminal(t *testing.T) {
	cases := map[string]string{
		`{}`:                    TerminalAuto,
		`{"terminal":""}`:       TerminalAuto,
		`{"terminal":"Auto"}`:   TerminalAuto,
		`{"terminal":" TMUX "}`: TerminalTmux,
		`{"terminal":"ced"}`:    TerminalCed,
		`{"terminal":"cats"}`:   TerminalCats,
		`{"terminal":"  open -a Ghostty {{DIR}} "}`: "open -a Ghostty {{DIR}}",
	}
	for body, want := range cases {
		t.Run(body, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatalf("seed: %v", err)
			}
			cfg, err := Load(p)
			if err != nil {
				t.Fatalf("Load(%s): %v", body, err)
			}
			if cfg.Terminal != want {
				t.Fatalf("Load(%s).Terminal = %q, want %q", body, cfg.Terminal, want)
			}
		})
	}
}

// TestDefaults_TerminalIsAuto pins the no-config answer, so a machine
// with no config.json still gets the cats → tmux → panel ladder.
func TestDefaults_TerminalIsAuto(t *testing.T) {
	if got := Defaults().Terminal; got != TerminalAuto {
		t.Fatalf("Defaults().Terminal = %q, want %q", got, TerminalAuto)
	}
}

// TestLoadUnderlineColorValues pins the tri-state: each keyword folds
// case and whitespace like icons, an omitted key keeps auto, and a typo
// is an error rather than a silent auto.
func TestLoadUnderlineColorValues(t *testing.T) {
	cases := map[string]UnderlineColorMode{
		`{"underlinecolor":"on"}`:    UnderlineColorOn,
		`{"underlinecolor":" OFF "}`: UnderlineColorOff,
		`{"underlinecolor":"auto"}`:  UnderlineColorAuto,
		`{}`:                         UnderlineColorAuto,
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	for body, want := range cases {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("seed: %v", err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("Load(%s): %v", body, err)
		}
		if cfg.UnderlineColor != want {
			t.Errorf("Load(%s).UnderlineColor = %q, want %q", body, cfg.UnderlineColor, want)
		}
	}
	if err := os.WriteFile(p, []byte(`{"underlinecolor":"yes"}`), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Load(p); err == nil {
		t.Error("invalid underlinecolor value should error")
	}
}

// TestLoad_Images covers the three words, the default, and a word that isn't
// one of them: reported, and the default kept.
func TestLoad_Images(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	for body, want := range map[string]ImagesMode{
		`{}`:                  ImagesAuto,
		`{"images":"auto"}`:   ImagesAuto,
		`{"images":" ON "}`:   ImagesOn,
		`{"images":"off"}`:    ImagesOff,
		`{"images":"sixels"}`: ImagesAuto,
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(p)
		if cfg.Images != want || (err != nil) != strings.Contains(body, "sixels") {
			t.Errorf("Load(%s) = %q, %v, want %q", body, cfg.Images, err, want)
		}
	}
}

// TestLoad_Cursor covers the cursor shape: a bar unless told otherwise, and
// a value ced doesn't know is an error that leaves the default.
func TestLoad_Cursor(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	for body, want := range map[string]CursorMode{
		`{}`:                      CursorBar,
		`{"cursor":"bar"}`:        CursorBar,
		`{"cursor":" Terminal "}`: CursorTerminal,
		`{"cursor":"beam"}`:       CursorBar,
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(p)
		if cfg.Cursor != want || (err != nil) != strings.Contains(body, "beam") {
			t.Errorf("Load(%s) = %q, %v; want %q", body, cfg.Cursor, err, want)
		}
	}
}

// TestLoad_DiffView covers the diff-layout key: absent keeps unified,
// either spelling selects its layout (case and padding forgiven), and an
// unknown value is an error like every other enumerated key.
func TestLoad_DiffView(t *testing.T) {
	cases := []struct {
		name    string
		json    string
		want    DiffView
		wantErr bool
	}{
		{"absent", `{}`, DiffViewUnified, false},
		{"unified", `{"diffview": "unified"}`, DiffViewUnified, false},
		{"split", `{"diffview": "split"}`, DiffViewSplit, false},
		{"cased", `{"diffview": " Split "}`, DiffViewSplit, false},
		{"bogus", `{"diffview": "sideways"}`, DiffViewUnified, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(c.json), 0644); err != nil {
				t.Fatalf("seed: %v", err)
			}
			cfg, err := Load(path)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if cfg.DiffView != c.want {
				t.Errorf("DiffView = %q, want %q", cfg.DiffView, c.want)
			}
		})
	}
}

// TestSaveDiffView_RoundTripsUnknownKeys pins the saveKey contract for
// the diff-layout key: hand-set keys survive, and the value reloads.
func TestSaveDiffView_RoundTripsUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"icons": "off", "somethingnew": "keep me"}`), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := SaveDiffView(path, DiffViewSplit); err != nil {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, want := range []string{`"diffview": "split"`, `"somethingnew": "keep me"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config = %s, want it to contain %s", data, want)
		}
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if cfg.DiffView != DiffViewSplit {
		t.Errorf("DiffView = %q after reload, want split", cfg.DiffView)
	}
}

// TestREADME_ConfigTableListsEveryKey pins README.md's config.json table
// to fileFormat, the on-disk shape, both ways: every key the loader reads
// has a row (first cell `"key"`) with a description, and every row names
// a key the loader still reads. fileFormat is the source of truth rather
// than Config because it carries the JSON spelling — and because a key
// that only PARSES (the retired "termdock") still belongs in the table,
// marked retired, since a user may find it in their file and wonder.
// Before this pin a third of the keys were documented nowhere.
func TestREADME_ConfigTableListsEveryKey(t *testing.T) {
	doc, err := readme.LoadRepo()
	if err != nil {
		t.Fatalf("load README: %v", err)
	}
	const title = "Configuration (`config.json`)"
	sec, ok := doc.Section(2, title)
	if !ok {
		t.Fatalf("README has no \"## %s\" section", title)
	}
	var rows []readme.Row
	for _, tb := range sec.Tables() {
		if len(tb.Header) > 0 && tb.Header[0] == "Key" {
			rows = tb.Rows
		}
	}
	if rows == nil {
		t.Fatal("README config section has no table headed \"Key\"")
	}
	documented := map[string]readme.Row{}
	for _, r := range rows {
		spans := readme.CodeSpans(r.Cell(0))
		if len(spans) != 1 || !strings.HasPrefix(spans[0], `"`) || !strings.HasSuffix(spans[0], `"`) {
			t.Errorf("README line %d: Key cell %q should be one quoted key in backticks", r.Line, r.Cell(0))
			continue
		}
		documented[strings.Trim(spans[0], `"`)] = r
	}

	ft := reflect.TypeOf(fileFormat{})
	for i := 0; i < ft.NumField(); i++ {
		key, _, _ := strings.Cut(ft.Field(i).Tag.Get("json"), ",")
		if key == "" || key == "-" {
			continue
		}
		r, ok := documented[key]
		if !ok {
			t.Errorf("README config table has no row for %q (fileFormat.%s)", key, ft.Field(i).Name)
			continue
		}
		delete(documented, key)
		if strings.TrimSpace(r.Cell(2)) == "" {
			t.Errorf("README line %d: %q has no description", r.Line, key)
		}
	}
	for key, r := range documented {
		t.Errorf("README line %d: config table row %q is no key the loader reads", r.Line, key)
	}
}

// loadBody writes body to a temp config.json and loads it.
func loadBody(t *testing.T, body string) (Config, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

// TestLoad_OneBadValueKeepsTheRest is the N-120 regression: a single typo
// used to return Defaults() for EVERYTHING, so auto-save, plugins and
// agent file writes the user had turned off silently came back on. Now
// the good keys hold, the bad one keeps its default, and the error names
// it.
func TestLoad_OneBadValueKeepsTheRest(t *testing.T) {
	cfg, err := loadBody(t, `{"autosave": "off", "plugins": "off", "chatwrite": "of"}`)
	if err == nil || !strings.Contains(err.Error(), "chatwrite") {
		t.Fatalf("err = %v, want the bad key named", err)
	}
	if cfg.AutoSave {
		t.Fatal("autosave off was reset by an unrelated typo")
	}
	if cfg.Plugins {
		t.Fatal("plugins off was reset by an unrelated typo")
	}
	if cfg.ChatWrite != Defaults().ChatWrite {
		t.Fatal("the bad key should keep its default")
	}
}

// TestLoad_AcceptsJSONBooleans (N-120): `false` is the obvious way to
// write an on/off key, and rejecting it reset the whole file. true → on,
// false → off, everywhere "on"/"off" is read.
func TestLoad_AcceptsJSONBooleans(t *testing.T) {
	cfg, err := loadBody(t, `{"autosave": false, "chatwrite": false, "wordhl": true, "icons": false}`)
	if err != nil {
		t.Fatalf("booleans rejected: %v", err)
	}
	if cfg.AutoSave || cfg.ChatWrite || !cfg.WordHL || cfg.Icons != IconsOff {
		t.Fatalf("booleans misread: %+v", cfg)
	}
}

// TestLoad_NumberForAutoSaveDelay: a bare JSON number of seconds works.
func TestLoad_NumberForAutoSaveDelay(t *testing.T) {
	cfg, err := loadBody(t, `{"autosavedelay": 2}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AutoSaveDelay != 2*time.Second {
		t.Fatalf("delay = %v, want 2s", cfg.AutoSaveDelay)
	}
}

// TestLoad_WrongShapeIsAPerKeyError: an object or array where a string
// belongs costs that key only.
func TestLoad_WrongShapeIsAPerKeyError(t *testing.T) {
	cfg, err := loadBody(t, `{"theme": {"name": "x"}, "autosave": "off", "diffview": "sideways"}`)
	if err == nil || !strings.Contains(err.Error(), "theme") || !strings.Contains(err.Error(), "diffview") {
		t.Fatalf("err = %v, want both bad keys named", err)
	}
	if !strings.Contains(err.Error(), "2 bad values") {
		t.Fatalf("err = %v, want the count", err)
	}
	if cfg.AutoSave {
		t.Fatal("autosave off was reset")
	}
}

// TestLoad_KeysMatchCaseInsensitively keeps encoding/json's tag matching,
// which the per-key decoder replaced: "commitMsgTrailer" still loads.
func TestLoad_KeysMatchCaseInsensitively(t *testing.T) {
	cfg, err := loadBody(t, `{"commitMsgTrailer": "off", "AUTOSAVE": "off"}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CommitMsgTrailer || cfg.AutoSave {
		t.Fatalf("case-folded keys ignored: %+v", cfg)
	}
}

// TestLoad_NotJSONStillResetsAndSays: a file that is not JSON at all has
// nothing trustworthy in it, so defaults plus the error, as before.
func TestLoad_NotJSONStillResetsAndSays(t *testing.T) {
	cfg, err := loadBody(t, `{"autosave": "off",`)
	if err == nil {
		t.Fatal("expected the parse error")
	}
	if cfg != Defaults() {
		t.Fatal("an unparseable file should load as defaults")
	}
}

// TestConfigValueString covers each accepted JSON shape and the refusal.
func TestConfigValueString(t *testing.T) {
	cases := map[string]string{`"x"`: "x", `true`: "on", `false`: "off", `1.5`: "1.5", `null`: ""}
	for in, want := range cases {
		got, err := configValueString([]byte(in))
		if err != nil || got != want {
			t.Errorf("%s → (%q, %v), want %q", in, got, err, want)
		}
	}
	if _, err := configValueString([]byte(`[1]`)); err == nil {
		t.Error("an array should be refused")
	}
}

// TestJoinConfigErrors: nil for none, the error itself for one, a counted
// one-line join for several.
func TestJoinConfigErrors(t *testing.T) {
	if joinConfigErrors(nil) != nil {
		t.Fatal("no errors should join to nil")
	}
	one := os.ErrInvalid
	if joinConfigErrors([]error{one}) != one {
		t.Fatal("a single error should pass through")
	}
	got := joinConfigErrors([]error{one, os.ErrExist}).Error()
	if strings.Contains(got, "\n") || !strings.HasPrefix(got, "2 bad values") {
		t.Fatalf("joined = %q", got)
	}
}
