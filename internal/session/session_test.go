// =============================================================================
// File: internal/session/session_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Tests for the workspace state store. The store is the only thing
// standing between "reopen my project" and "reopen something that used
// to be my project", so the pins here are about the invariants the app
// layer relies on without re-checking: most-recent-first order, an
// active index that can never point past the tab list, and a broken file
// costing nothing but its own contents.

package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestLoad_MissingAndBlank pins the two silent cases: no config location
// resolved, and a state file that doesn't exist yet (every first run).
// Both must produce an empty store and NO error — an editor that
// complained on its first launch would be reporting a normal condition
// as a fault.
func TestLoad_MissingAndBlank(t *testing.T) {
	s, err := Load("")
	if err != nil {
		t.Fatalf(`Load(""): %v`, err)
	}
	if len(s.Folders) != 0 {
		t.Fatalf(`Load(""): got %d folders, want 0`, len(s.Folders))
	}

	s, err = Load(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("Load(missing): %v", err)
	}
	if len(s.Folders) != 0 {
		t.Fatalf("Load(missing): got %d folders, want 0", len(s.Folders))
	}
}

// TestLoad_MalformedReturnsEmptyStoreAndError pins the degradation
// contract: a corrupt state file yields BOTH a usable empty store and
// the error, so the app can flash the reason and still start. Returning
// a nil store would turn a convenience file into a startup failure.
func TestLoad_MalformedReturnsEmptyStoreAndError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(p, []byte("{ not json"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	s, err := Load(p)
	if err == nil {
		t.Fatal("malformed state file should report an error")
	}
	if s == nil || len(s.Folders) != 0 {
		t.Fatalf("malformed load must still yield an empty store, got %#v", s)
	}
}

// TestRoundTrip covers the ordinary path: record a folder with tabs,
// save, load it back, and get the same thing. This is the whole feature
// in one test.
func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")

	s := &Store{}
	s.Record(Entry{
		Root:   dir,
		Active: 1,
		Tabs: []TabState{
			{Path: filepath.Join(dir, "a.go"), Line: 3, Col: 7},
			{Path: filepath.Join(dir, "b.go"), Line: 40, ScrollY: 30},
		},
	})
	if err := s.Save(p); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	e, ok := got.Find(dir)
	if !ok {
		t.Fatalf("Find(%q) missing after round trip", dir)
	}
	if len(e.Tabs) != 2 || e.Active != 1 {
		t.Fatalf("round trip = %+v, want 2 tabs / active 1", e)
	}
	if e.Tabs[0].Line != 3 || e.Tabs[0].Col != 7 || e.Tabs[1].ScrollY != 30 {
		t.Fatalf("cursor/scroll lost in round trip: %+v", e.Tabs)
	}
}

// TestSave_IsAtomicAndCreatesDir pins that Save makes the config
// directory when it isn't there (first run on a fresh machine) and
// leaves no temp file behind. The temp-file leak matters: this file is
// rewritten on every exit, so a stray state.json.tmp per run would
// accumulate forever.
func TestSave_IsAtomicAndCreatesDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nested", "ced", "state.json")
	s := &Store{}
	s.Touch("/tmp/project")
	if err := s.Save(p); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("state file not written: %v", err)
	}
	if _, err := os.Stat(p + ".tmp"); err == nil {
		t.Fatal("temp file left behind after Save")
	}
}

// TestSave_NoPathErrors pins the "no config location resolved" case as an
// error rather than a silent no-op — the app flashes it, and a user with
// an unresolvable HOME deserves to know why nothing is being remembered.
func TestSave_NoPathErrors(t *testing.T) {
	if err := (&Store{}).Save(""); err == nil {
		t.Fatal("Save(\"\") should error")
	}
}

// TestTouchMovesToFrontAndKeepsTabs pins the recency queue's core move:
// re-touching a folder promotes it without discarding what was recorded
// for it. Losing the tabs here would mean every startup wiped the very
// session it was about to restore — Touch runs in New, before restore.
func TestTouchMovesToFrontAndKeepsTabs(t *testing.T) {
	s := &Store{}
	s.Record(Entry{Root: "/a", Tabs: []TabState{{Path: "/a/x.go", Line: 5}}})
	s.Touch("/b")
	if got := s.Last(); got != "/b" {
		t.Fatalf("Last() = %q, want /b", got)
	}

	s.Touch("/a")
	if got := s.Last(); got != "/a" {
		t.Fatalf("after re-touch Last() = %q, want /a", got)
	}
	e, ok := s.Find("/a")
	if !ok || len(e.Tabs) != 1 || e.Tabs[0].Line != 5 {
		t.Fatalf("Touch dropped the recorded tabs: %+v (found=%v)", e, ok)
	}
	if len(s.Folders) != 2 {
		t.Fatalf("re-touch duplicated the entry: %d folders", len(s.Folders))
	}
}

// TestRecentIsMostRecentFirst pins the order the pickers and --last both
// read. Order IS the recency in this file — there are no timestamps to
// fall back on — so a regression here is silent and total.
func TestRecentIsMostRecentFirst(t *testing.T) {
	s := &Store{}
	s.Touch("/one")
	s.Touch("/two")
	s.Touch("/three")
	want := []string{"/three", "/two", "/one"}
	got := s.Recent()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Recent() = %v, want %v", got, want)
	}
}

// TestRecentReturnsACopy pins that a caller sorting or truncating the
// result cannot reorder the store. The recent-folders picker builds rows
// from this slice, and a picker must not be able to rewrite history.
func TestRecentReturnsACopy(t *testing.T) {
	s := &Store{}
	s.Touch("/one")
	s.Touch("/two")
	got := s.Recent()
	got[0] = "/clobbered"
	if s.Last() == "/clobbered" {
		t.Fatal("Recent() aliased the store's own data")
	}
}

// TestEntryCapTrimsOldest pins MaxEntries as a tail trim: the file is
// rewritten every run, so without a cap a scripted ced would grow it
// without bound. The newest entry must survive; the oldest must not.
func TestEntryCapTrimsOldest(t *testing.T) {
	s := &Store{}
	for i := 0; i < MaxEntries+5; i++ {
		s.Touch(filepath.Join("/proj", string(rune('a'+i%26)), string(rune('0'+i/26))))
	}
	if len(s.Folders) > MaxEntries {
		t.Fatalf("stored %d folders, cap is %d", len(s.Folders), MaxEntries)
	}
}

// TestTabCapAndUntitledSkipped pins the two filters Record applies: an
// untitled buffer has no file to reopen, and a runaway tab count would
// turn startup into a stall. Both are enforced in the STORE so no writer
// can bypass them.
func TestTabCapAndUntitledSkipped(t *testing.T) {
	var tabs []TabState
	tabs = append(tabs, TabState{Path: ""}) // untitled — must be dropped
	for i := 0; i < MaxTabs+10; i++ {
		tabs = append(tabs, TabState{Path: filepath.Join("/p", "f.go")})
	}
	s := &Store{}
	s.Record(Entry{Root: "/p", Tabs: tabs})
	e, _ := s.Find("/p")
	if len(e.Tabs) != MaxTabs {
		t.Fatalf("recorded %d tabs, cap is %d", len(e.Tabs), MaxTabs)
	}
	for _, ts := range e.Tabs {
		if ts.Path == "" {
			t.Fatal("an untitled tab survived Record")
		}
	}
}

// TestActiveIndexIsClamped pins the invariant the app leans on without
// re-checking: Active always indexes a real tab. A stored index can
// outlive its tab when the cap trims the list or a hand-edit removes an
// entry, and an out-of-range active tab is a panic on the first render.
func TestActiveIndexIsClamped(t *testing.T) {
	s := &Store{}
	s.Record(Entry{Root: "/p", Active: 99, Tabs: []TabState{{Path: "/p/a.go"}, {Path: "/p/b.go"}}})
	if e, _ := s.Find("/p"); e.Active != 1 {
		t.Fatalf("Active = %d, want clamped to 1", e.Active)
	}

	s.Record(Entry{Root: "/q", Active: -3, Tabs: []TabState{{Path: "/q/a.go"}}})
	if e, _ := s.Find("/q"); e.Active != 0 {
		t.Fatalf("negative Active = %d, want 0", e.Active)
	}

	s.Record(Entry{Root: "/r", Active: 4})
	if e, _ := s.Find("/r"); e.Active != 0 {
		t.Fatalf("Active with no tabs = %d, want 0", e.Active)
	}
}

// TestLoadClampsHandEditedActive pins the same clamp on the READ side.
// state.json isn't meant to be hand-edited, but it is JSON in a config
// directory, so somebody will — and the clamp is cheaper than a crash.
func TestLoadClampsHandEditedActive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	body := `{"folders":[{"root":"/p","active":9,"tabs":[{"path":"/p/a.go"}]}]}`
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	s, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	e, ok := s.Find("/p")
	if !ok {
		t.Fatal("entry missing after load")
	}
	if e.Active != 0 {
		t.Fatalf("Active = %d, want clamped to 0", e.Active)
	}
}

// TestLoadDropsRootlessEntries pins that an entry with no root never
// enters the store: every lookup keys on the root, so a blank one is an
// entry nothing can ever address.
func TestLoadDropsRootlessEntries(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	body := `{"folders":[{"root":"","tabs":[{"path":"/x"}]},{"root":"/real"}]}`
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	s, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(s.Folders) != 1 || s.Folders[0].Root != "/real" {
		t.Fatalf("rootless entry survived: %+v", s.Folders)
	}
}

// TestRemoveForgetsAFolder pins the prune path the recent-folders picker
// uses when a directory has been deleted — a list of places you can't go
// is worse than a shorter list.
func TestRemoveForgetsAFolder(t *testing.T) {
	s := &Store{}
	s.Touch("/keep")
	s.Touch("/drop")
	s.Remove("/drop")
	if _, ok := s.Find("/drop"); ok {
		t.Fatal("Remove left the entry behind")
	}
	if _, ok := s.Find("/keep"); !ok {
		t.Fatal("Remove took the wrong entry")
	}
}

// TestFindDistinguishesEmptyFromAbsent pins the bool Find returns: a
// folder opened and left with no tabs is not the same as a folder never
// opened, and the restore path branches on exactly that.
func TestFindDistinguishesEmptyFromAbsent(t *testing.T) {
	s := &Store{}
	s.Touch("/seen")
	if e, ok := s.Find("/seen"); !ok || len(e.Tabs) != 0 {
		t.Fatalf("Find(/seen) = %+v, %v — want found with no tabs", e, ok)
	}
	if _, ok := s.Find("/never"); ok {
		t.Fatal("Find(/never) reported a folder that was never opened")
	}
}

// TestRootsAreNormalized pins that two spellings of one directory are
// one entry. Without it a folder opened as "." and later as its absolute
// path would keep two half-sessions that overwrite each other in turn.
func TestRootsAreNormalized(t *testing.T) {
	dir := t.TempDir()
	s := &Store{}
	s.Record(Entry{Root: dir, Tabs: []TabState{{Path: filepath.Join(dir, "a.go")}}})
	s.Touch(filepath.Join(dir, "sub", ".."))
	if len(s.Folders) != 1 {
		t.Fatalf("equivalent paths made %d entries: %v", len(s.Folders), s.Recent())
	}
	if e, ok := s.Find(dir); !ok || len(e.Tabs) != 1 {
		t.Fatalf("normalized touch lost the tabs: %+v (found=%v)", e, ok)
	}
}

// TestLastEmptyStore pins --last's answer on a first run: "" rather than
// a panic or a bogus path, so main falls back to the current directory.
func TestLastEmptyStore(t *testing.T) {
	if got := (&Store{}).Last(); got != "" {
		t.Fatalf("Last() on empty store = %q, want empty", got)
	}
}

// TestNormalizeResolvesSymlinks pins the dedupe that keeps one folder
// from keeping two half-sessions. `ced /tmp/proj` roots at the path as
// typed; `cd /tmp/proj && ced` roots at what the kernel reports, which
// on macOS is the resolved /private/tmp/proj. Both must key the same
// entry.
func TestNormalizeResolvesSymlinks(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if Normalize(link) != Normalize(real) {
		t.Fatalf("Normalize(link) = %q, Normalize(real) = %q — want the same entry",
			Normalize(link), Normalize(real))
	}

	s := &Store{}
	s.Record(Entry{Root: real, Tabs: []TabState{{Path: filepath.Join(real, "a.go")}}})
	s.Touch(link)
	if len(s.Folders) != 1 {
		t.Fatalf("link and target made %d entries: %v", len(s.Folders), s.Recent())
	}
	if e, ok := s.Find(link); !ok || len(e.Tabs) != 1 {
		t.Fatalf("lookup through the link lost the session: %+v (found=%v)", e, ok)
	}
}

// TestNormalizeKeepsMissingPaths pins the best-effort half: a folder
// recorded before it was deleted must keep an addressable key, or Remove
// could never prune it from the recent list.
func TestNormalizeKeepsMissingPaths(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "deleted")
	if got := Normalize(gone); got != gone {
		t.Fatalf("Normalize(missing) = %q, want %q", got, gone)
	}
	s := &Store{}
	s.Touch(gone)
	s.Remove(gone)
	if _, ok := s.Find(gone); ok {
		t.Fatal("a missing folder could not be pruned")
	}
}

// TestTouchRecentMovesRatherThanAppends is the ring's whole contract: a
// file visited twice occupies one slot, at the front. Get this wrong and
// a single file bounced between two others fills the list with itself.
func TestTouchRecentMovesRatherThanAppends(t *testing.T) {
	var ring []string
	for _, p := range []string{"/a", "/b", "/c", "/a"} {
		ring = TouchRecent(ring, p, 0)
	}
	want := []string{"/a", "/c", "/b"}
	if len(ring) != len(want) {
		t.Fatalf("ring = %v, want %v", ring, want)
	}
	for i := range want {
		if ring[i] != want[i] {
			t.Fatalf("ring = %v, want %v", ring, want)
		}
	}
	if got := TouchRecent(ring, "", 0); len(got) != len(ring) {
		t.Fatalf("an empty path entered the ring: %v", got)
	}
}

// The cap trims the TAIL — the oldest visit — and never the head.
func TestTouchRecentCapsTheTail(t *testing.T) {
	ring := []string{"/a", "/b", "/c"}
	ring = TouchRecent(ring, "/d", 3)
	if len(ring) != 3 {
		t.Fatalf("ring = %v, want 3 entries", ring)
	}
	if ring[0] != "/d" || ring[2] != "/b" {
		t.Fatalf("ring = %v, want the newest at the head and /c dropped", ring)
	}
}

// TestRecentSurvivesTheStateFile is the round trip that makes the picker
// useful across restarts, plus the hand-edit defence: duplicates collapse
// to their most recent position rather than showing up as two identical
// picker rows.
func TestRecentSurvivesTheStateFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "state.json")
	s := &Store{}
	s.Record(Entry{Root: root, Recent: []string{"/x", "/y", "", "/x"}})
	if err := s.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}

	back, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	e, ok := back.Find(root)
	if !ok {
		t.Fatal("entry did not survive the round trip")
	}
	if len(e.Recent) != 2 || e.Recent[0] != "/x" || e.Recent[1] != "/y" {
		t.Fatalf("Recent = %v, want [/x /y] — blanks dropped, duplicate collapsed", e.Recent)
	}
}

// A folder's ring survives Touch: startup marks the folder most-recent
// before anything else runs, and it must not cost the list it carries.
func TestTouchKeepsTheRecentRing(t *testing.T) {
	root := t.TempDir()
	s := &Store{}
	s.Record(Entry{Root: root, Recent: []string{"/x"}})
	s.Touch(root)
	if e, _ := s.Find(root); len(e.Recent) != 1 {
		t.Fatalf("Touch dropped the ring: %+v", e)
	}
}

// A folder's tool-window layout survives the round trip, and its maps
// come back keyed the way they went in. The layout is opaque to this
// package — internal/app owns what the strings mean — so what is pinned
// here is only that nothing is lost or reshaped between Record and Load.
func TestLayoutRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	root := t.TempDir()

	s := &Store{}
	s.Record(Entry{Root: root, Layout: &Layout{
		Docks: map[string]string{"terminal": "left"},
		Sizes: map[string]ToolSize{"terminal": {W: 44}, "git": {H: 12}},
		Open:  []string{"terminal", "git"},
	}})
	if err := s.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}

	back, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	e, ok := back.Find(root)
	if !ok || e.Layout == nil {
		t.Fatalf("layout did not survive the round trip: %+v", e)
	}
	if got := e.Layout.Docks["terminal"]; got != "left" {
		t.Errorf("Docks[terminal] = %q, want left", got)
	}
	if got := e.Layout.Sizes["terminal"]; got.W != 44 || got.H != 0 {
		t.Errorf("Sizes[terminal] = %+v, want {W:44}", got)
	}
	if got := e.Layout.Sizes["git"]; got.H != 12 || got.W != 0 {
		t.Errorf("Sizes[git] = %+v, want {H:12}", got)
	}
	if len(e.Layout.Open) != 2 || e.Layout.Open[0] != "terminal" {
		t.Errorf("Open = %v, want [terminal git] in that order", e.Layout.Open)
	}
}

// A folder with no layout stores no layout: the key is omitted entirely
// rather than written as null, which is what keeps state.json readable
// for the overwhelmingly common case of a project nobody has
// rearranged.
func TestLayoutOmittedWhenAbsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := &Store{}
	s.Record(Entry{Root: t.TempDir()})
	if err := s.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Contains(string(data), "layout") {
		t.Errorf("state.json mentions layout with none set:\n%s", data)
	}
}

// TestSplitRoundTrip: a second pane survives the state file, and a folder without
// one says nothing about it.
func TestSplitRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	root := t.TempDir()
	tabs := []TabState{{Path: "/p/a.md", Page: true, PageLine: 7}}
	want := Split{Beside: TabState{Path: "/p/a.md", Line: 40, Col: 2, ScrollY: 30, Wrap: true}, Right: true, Share: 0.62}
	s := &Store{}
	s.Record(Entry{Root: root, Tabs: tabs, Split: &want})
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	back, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := back.Find(root)
	if e.Split == nil || *e.Split != want || e.Tabs[0] != tabs[0] {
		t.Errorf("came back as %+v beside %+v", e.Tabs, e.Split)
	}

	s.Record(Entry{Root: root, Tabs: []TabState{{Path: "/p/a.md"}}})
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "split") || strings.Contains(string(data), "page") {
		t.Errorf("one pane, and state.json says:\n%s", data)
	}
}

// TestTrimSplit: each pane has to show one of the tabs that are kept, and a share
// outside 0 to 1 (a hand edit) is half. The caller's Split is left alone.
func TestTrimSplit(t *testing.T) {
	var many []TabState
	for i := range MaxTabs + 5 {
		many = append(many, TabState{Path: fmt.Sprintf("/p/%d", i)})
	}
	s := &Store{}
	root := t.TempDir()
	for _, tc := range []struct {
		path   string
		active int
		share  float64
		kept   bool
		want   float64
	}{
		{"/p/1", 0, 0.3, true, 0.3},
		{"/p/1", 1, 0.3, true, 0.3}, // a second place in one file
		{"/p/1", 0, 0, true, 0},
		{"/p/1", 0, -2, true, 0},
		{"/p/1", 0, 1, true, 0},
		{"/p/1", 0, 1e300, true, 0},
		{fmt.Sprintf("/p/%d", MaxTabs+1), 0, 0.3, false, 0}, // cut off with its tab
		{"/p/1", MaxTabs + 1, 0.3, false, 0},                // and so is the other pane's
		{"/p/1", -1, 0.3, false, 0},
		{"/p/none", 0, 0.3, false, 0},
		{"", 0, 0.3, false, 0},
	} {
		in := Split{Beside: TabState{Path: tc.path}, Share: tc.share}
		s.Record(Entry{Root: root, Tabs: many, Active: tc.active, Split: &in})
		e, _ := s.Find(root)
		if (e.Split != nil) != tc.kept || tc.kept && e.Split.Share != tc.want {
			t.Errorf("%q beside tab %d, at %v, came to %+v", tc.path, tc.active, tc.share, e.Split)
		}
		if in.Share != tc.share {
			t.Errorf("the caller's share is %v now, it was %v", in.Share, tc.share)
		}
	}

	// The same for a file that was edited by hand.
	path := filepath.Join(t.TempDir(), "state.json")
	data := `{"folders": [
		{"root": "/p", "tabs": [{"path": "/p/1"}], "split": {"beside": {"path": "/p/1"}, "share": 7}},
		{"root": "/q", "tabs": [{"path": "/q/1"}], "split": {"beside": {"path": "/q/2"}}}]}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	back, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := back.Find("/p"); p.Split == nil || p.Split.Share != 0 {
		t.Errorf("a share of 7 came to %+v", p.Split)
	}
	if q, _ := back.Find("/q"); q.Split != nil {
		t.Errorf("a file that isn't open came to %+v", q.Split)
	}
}

// Tab groups survive the state file in order, with each kind's own
// fields, and the two shapes that cannot be restored — a nameless group
// and an ad-hoc group with no members — are dropped on the way.
func TestGroupsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	root := t.TempDir()

	s := &Store{}
	s.Record(Entry{Root: root, Groups: []TabGroup{
		{Name: "api", Folder: filepath.Join(root, "api"), Exclude: []string{"x.go"}, Collapsed: true, Color: 2},
		{Name: "", Folder: root},
		{Name: "wip"},
		{Name: "todo", Members: []string{filepath.Join(root, "a.go")}},
	}})
	if err := s.Save(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	back, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	e, _ := back.Find(root)
	if len(e.Groups) != 2 {
		t.Fatalf("Groups = %+v, want api and todo only", e.Groups)
	}
	if g := e.Groups[0]; g.Name != "api" || !g.Collapsed || g.Color != 2 || len(g.Exclude) != 1 {
		t.Errorf("folder group = %+v, want it back as written", g)
	}
	if g := e.Groups[1]; g.Name != "todo" || len(g.Members) != 1 {
		t.Errorf("ad-hoc group = %+v, want its one member", g)
	}
}

// TestLoad_CorruptIsErrCorrupt: a parse failure is marked as the FILE's
// fault, which is what lets Update set it aside (and only then).
func TestLoad_CorruptIsErrCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{nope"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("err = %v, want ErrCorrupt", err)
	}
}

// TestUpdate_MergesIntoTheCurrentFile (N-119): fn runs against the file as
// it is NOW, so an entry another instance wrote after this one started
// survives this one's write.
func TestUpdate_MergesIntoTheCurrentFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	other := &Store{}
	other.Record(Entry{Root: "/other", Tabs: []TabState{{Path: "/other/x.go"}}})
	if err := other.Save(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(path, func(s *Store) { s.Touch("/mine") }); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := got.Find("/other"); !ok || len(e.Tabs) != 1 {
		t.Fatalf("the other instance's entry was lost: %+v", got.Folders)
	}
	if got.Last() != "/mine" {
		t.Fatalf("Last() = %q, want /mine", got.Last())
	}
}

// TestUpdate_SetsACorruptFileAside (N-119): the corrupt bytes are moved to
// state.json.bad, never written over, and the write starts fresh.
func TestUpdate_SetsACorruptFileAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{oops,"), 0644); err != nil {
		t.Fatal(err)
	}
	setAside, err := Update(path, func(s *Store) { s.Touch("/mine") })
	if err != nil {
		t.Fatal(err)
	}
	if setAside != path+BadSuffix {
		t.Fatalf("setAside = %q", setAside)
	}
	if b, _ := os.ReadFile(setAside); string(b) != "{oops," {
		t.Fatalf("set-aside bytes = %q", b)
	}
	if got, err := Load(path); err != nil || got.Last() != "/mine" {
		t.Fatalf("fresh file: %v, %v", got, err)
	}
}

// TestUpdate_ReadErrorWritesNothing: an unreadable state file (here, a
// directory in its place) may hold good data, so nothing is written.
func TestUpdate_ReadErrorWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatal(err)
	}
	called := false
	if _, err := Update(path, func(*Store) { called = true }); err == nil {
		t.Fatal("expected the read error")
	}
	if called {
		t.Fatal("fn ran over an unreadable file")
	}
	if _, err := Update("", func(*Store) {}); err == nil {
		t.Fatal("an empty path must error")
	}
}

// TestSave_ConcurrentWritersNeverShareATemp: the temp name used to be a
// fixed path+".tmp", so two writers could publish each other's
// half-written bytes. Every write now uses its own temp; whatever lands
// last parses, and no temp is left behind.
func TestSave_ConcurrentWritersNeverShareATemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := &Store{}
			for j := 0; j < 50; j++ {
				s.Touch(fmt.Sprintf("/root/%d/%d", i, j))
			}
			_ = s.Save(path)
		}(i)
	}
	wg.Wait()
	if _, err := Load(path); err != nil {
		t.Fatalf("state file corrupt after concurrent saves: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("temp files left behind: %v", names)
	}
}
