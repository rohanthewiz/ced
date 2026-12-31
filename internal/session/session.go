// =============================================================================
// File: internal/session/session.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-03
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package session persists the editor's per-folder workspace state: which
// folders have been opened (most recent first) and, for each, the tabs
// that were open and where their cursors were.
//
// WHY A SEPARATE FILE from config.json. config.json holds flat
// preferences a user may hand-edit and the ≡ toggles write back one key
// at a time; state.json is machine-written churn — every folder switch
// and every exit rewrites it. Keeping them apart means session churn
// can never scramble a hand-edited preference file, and a corrupt state
// file costs the user their tab list, not their settings. Same line
// mcp.json and actions.json are on, drawn for the opposite reason: those
// are hand-authored inventories ced only reads, this is machine state
// nobody is expected to edit.
//
// WHY ORDER IS THE RECENCY. The entry list is stored most-recent-first
// rather than carrying timestamps that would have to be sorted on load.
// Nothing in the UI shows "opened 2 hours ago", so a timestamp would be
// a field with no reader and one more thing to get wrong across
// timezones and clock skew. Moving an entry to the front IS the record.
//
// The store is a plain value with no IO of its own beyond Load/Save, so
// the app layer can hold one, mutate it, and decide when it hits disk.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

const (
	// MaxEntries caps how many folders the store remembers. The list is
	// a recency queue, so the cap is a trim from the tail — a user who
	// works in three projects never notices it exists, and one who
	// scripts ced over a thousand directories doesn't grow an unbounded
	// file in their config directory.
	MaxEntries = 20

	// MaxTabs caps how many tabs one folder's session records. Restoring
	// is not free — each tab is a file read, a syntax pass, an LSP
	// didOpen and a diff request — so a session with sixty tabs would
	// turn startup into a visible stall. Thirty is past any working set
	// somebody navigates by clicking tabs.
	MaxTabs = 30

	// MaxRecentFiles caps a folder's recent-file ring. It can afford to
	// be larger than MaxTabs because nothing here is opened at startup —
	// the list costs one string each and is read only when the picker
	// opens — and it wants to be larger because the whole point of the
	// ring is the files that are NOT open: a working set of thirty tabs
	// would otherwise leave no room for the ones you closed.
	MaxRecentFiles = 50
)

// TabState is one restored tab: the file and where the user was in it.
// Anchor is deliberately absent — a selection is a transient gesture,
// not part of "where I was", and restoring one would put the editor in
// a state where the next keystroke replaces text the user doesn't
// remember highlighting.
type TabState struct {
	Path    string `json:"path"`
	Line    int    `json:"line,omitempty"`
	Col     int    `json:"col,omitempty"`
	ScrollY int    `json:"scrolly,omitempty"`
	ScrollX int    `json:"scrollx,omitempty"`
	// Wrap is the tab's soft-wrap view flag. It rides the session because
	// it is how the user chose to keep reading that file, not a glance —
	// see app/softwrap.go. omitempty keeps an unwrapped tab's entry the
	// shape it always had.
	Wrap bool `json:"wrap,omitempty"`
	// Page says the view showed a markdown file as a page, with source line
	// PageLine at the top. Written for the two views of a Split only: there it
	// is half of what the user set up, a page beside its source, say. On its
	// own a preview is a glance, and the file comes back as text.
	Page     bool `json:"page,omitempty"`
	PageLine int  `json:"pageline,omitempty"`
}

// Entry is one folder's remembered workspace. Root is always an
// absolute, cleaned path — it's the map key everything else looks up by,
// and two spellings of one directory would silently split a session in
// half.
//
// Recent is the folder's recent-FILE ring, most recent first — every file
// the editor made active while it was rooted here, including ones that
// have since been closed. It is deliberately separate from Tabs even
// though the two overlap: Tabs is "what was on screen" and is restored,
// Recent is "where I have been" and is only ever offered. A file that is
// in both appears once in each, because they answer different questions.
type Entry struct {
	Root   string     `json:"root"`
	Tabs   []TabState `json:"tabs,omitempty"`
	Active int        `json:"active,omitempty"`
	Recent []string   `json:"recent,omitempty"`

	// Layout is the project's TOOL WINDOW arrangement — which edge each
	// panel is docked to, how big it is there, and which ones were open.
	// It belongs here rather than in config.json for the reason the tab
	// list does: a layout is something you arrange for a PROJECT (a Go
	// service wants the terminal and the problems list; a docs repo
	// wants neither), and it is machine-written churn rather than a
	// preference anybody hand-edits.
	//
	// The type is deliberately opaque to this package: session persists
	// state, it does not model the editor's panels. internal/app owns the
	// shape and encodes it — see toollayout.go — which is what keeps a
	// tool added there from needing a field added here.
	Layout *Layout `json:"layout,omitempty"`

	// Groups are the project's TAB GROUPS (app/tabgroups.go), in strip
	// order. Per project for the layout's reason: a group names a part
	// of THIS tree ("api", "docs"), and is meaningless in any other.
	Groups []TabGroup `json:"groups,omitempty"`

	// Split is the second editor pane, nil when there was one
	// (app/panes.go). Tabs[Active] is what the pane being worked in shows.
	Split *Split `json:"split,omitempty"`

	// Book is the folder being read as a book (app/book.go), "" for none.
	// Only THAT it was open: the place in it is a fact about the checkout
	// and lives in the repository's history.
	Book string `json:"book,omitempty"`
}

// Split is two editor panes side by side as they go to disk.
type Split struct {
	// Beside is the view in the pane that was NOT being worked in. Its path is
	// one of the entry's Tabs. When that is the active one, this is a second
	// place in the same file, which has no entry of its own anywhere else.
	Beside TabState `json:"beside"`
	// Right says the pane being worked in was the right one.
	Right bool `json:"right,omitempty"`
	// Share is the left pane's part of the width; 0 is half. A share and not a
	// column, since the window may be another one next time.
	Share float64 `json:"share,omitempty"`
}

// TabGroup is one tab group as it goes to disk. Membership is stored by
// PATH because that is all that survives a restart; the app resolves the
// paths back to the tabs it reopened and drops the ones that did not
// come back.
//
// A group is one of two kinds, told apart by Folder:
//
//   - Folder != "": a FOLDER group. It is a rule — every open file under
//     Folder belongs — so Members is unused; Exclude lists the files the
//     user took out by hand.
//   - Folder == "": an AD-HOC group. Members is the whole membership.
type TabGroup struct {
	Name      string   `json:"name"`
	Folder    string   `json:"folder,omitempty"`
	Members   []string `json:"members,omitempty"`
	Exclude   []string `json:"exclude,omitempty"`
	Collapsed bool     `json:"collapsed,omitempty"`
	Color     int      `json:"color,omitempty"`
}

// Layout is one project's tool-window arrangement as it goes to disk.
//
// WHY IT IS MOSTLY MAPS. `Docks` is SPARSE — an entry exists only for a
// tool the user has actually moved — so a project nobody has rearranged
// stores nothing at all, and a tool that gains a different default in a
// later version reaches the users who never touched it. The alternative,
// writing every tool's edge on every save, would freeze today's defaults
// into every state file ced has ever written.
//
// `Open` is a LIST rather than a per-tool flag for the same reason and
// one more: the editor's rule is that an edge shows at most one tool, so
// what needs remembering is the short list of tools that were up, not a
// bit for each of the ones that were not.
type Layout struct {
	Docks map[string]string   `json:"docks,omitempty"`
	Sizes map[string]ToolSize `json:"sizes,omitempty"`
	Open  []string            `json:"open,omitempty"`
}

// ToolSize is one tool's remembered extent on each axis, in cells. Zero
// on an axis means "never resized" and is omitted, so the tool derives
// that dimension from the window instead of restoring a number chosen on
// a differently shaped screen.
type ToolSize struct {
	W int `json:"w,omitempty"`
	H int `json:"h,omitempty"`
}

// Store is the whole state file: folders in most-recently-opened order.
// A JSON array rather than an object keyed by path, because the order is
// the data — a map would round-trip in whatever order Go felt like.
type Store struct {
	Folders []Entry `json:"folders"`
}

// Load reads the state file at path. Contract mirrors userconfig.Load:
//
//   - path == ""          → empty store, no error ("no config location")
//   - file doesn't exist  → empty store, no error (first run)
//   - unreadable / bad JSON → empty store AND the error, so the caller
//     can flash it. A malformed state file must never stop the editor
//     starting — it holds convenience, not the user's work.
//
// Entries with a blank root are dropped on the way in: they can only
// come from a hand-edit or a truncated write, and every lookup below
// keys on the root.
func Load(path string) (*Store, error) {
	s := &Store{}
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return s, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) == 0 {
		return s, nil
	}
	var raw Store
	if err := json.Unmarshal(data, &raw); err != nil {
		return s, fmt.Errorf("parse %s: %w: %w", path, ErrCorrupt, err)
	}
	for _, e := range raw.Folders {
		e.Root = normalize(e.Root)
		if e.Root == "" {
			continue
		}
		e.Tabs = trimTabs(e.Tabs)
		e.Split = trimSplit(e.Split, e.Tabs, e.Active)
		e.Active = clampActive(e.Active, len(e.Tabs))
		e.Recent = trimRecent(e.Recent)
		e.Groups = trimGroups(e.Groups)
		s.Folders = append(s.Folders, e)
		if len(s.Folders) >= MaxEntries {
			break
		}
	}
	return s, nil
}

// ErrCorrupt marks a Load failure that is the FILE's fault (it is not
// JSON, or not this shape) rather than the disk's. Update sets such a
// file aside instead of writing over it; a read error is never treated
// that way, since the bytes may be fine and merely unreachable.
var ErrCorrupt = errors.New("state file is not valid JSON")

// BadSuffix names where Update moves a corrupt state file: state.json →
// state.json.bad, beside it, for the user to repair or delete. One slot,
// overwritten by the next corruption, so a recurring problem can never
// pile files up in the config directory.
const BadSuffix = ".bad"

// Save writes the store to path atomically (temp + rename), creating the
// config directory if it doesn't exist. Atomic because this file is
// rewritten on every exit: a crash mid-write would otherwise leave a
// half-JSON file that Load then reports as a parse error on the next
// three startups.
//
// The temp name is UNIQUE per write (CreateTemp), not a fixed
// path+".tmp": two instances quitting together used to share that one
// name, so one could rename the other's half-written temp into place.
//
// Save writes exactly this store. Callers holding a store loaded some
// time ago should use Update instead, which merges into what is on disk
// NOW — see Update for why that matters.
func (s *Store) Save(path string) error {
	if path == "" {
		return errors.New("no config directory resolved — cannot persist session state")
	}
	out, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	// CreateTemp makes 0600; the state file has always been 0644.
	if err := os.Chmod(tmpName, 0644); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// Update is the read-modify-write every writer goes through: it loads the
// file as it is NOW, applies fn, and saves the result. setAside is the
// path a corrupt file was moved to ("" when none was).
//
// Two failures it exists for (N-119):
//
//   - Two ced instances. Each used to dump the store it loaded at
//     STARTUP, so whichever quit last erased the other's entry — its tabs
//     and layout gone, its folder dropped from the recent list. Merging
//     into the current file means each instance changes only what it
//     touches (its own root), and the other's entries survive. (The read
//     and the write are not locked, so two writes in the same
//     millisecond can still lose one; that window is far smaller than
//     "the whole run" and needs no lock file.)
//   - One stray comma. A parse error used to flash and then be SAVED
//     OVER with the near-empty in-memory store, wiping every recent
//     folder and layout. Now the corrupt file is renamed to
//     state.json.bad first, so what the user had is still there to
//     repair, and the write starts from an empty store.
//
// A read error (permissions, I/O) is returned WITHOUT writing: the bytes
// might be perfectly good, and writing would replace them with whatever
// little this instance knows.
func Update(path string, fn func(*Store)) (setAside string, err error) {
	if path == "" {
		return "", errors.New("no config directory resolved — cannot persist session state")
	}
	s, err := Load(path)
	if err != nil {
		if !errors.Is(err, ErrCorrupt) {
			return "", err
		}
		setAside = path + BadSuffix
		if rerr := os.Rename(path, setAside); rerr != nil {
			return "", fmt.Errorf("%w (and could not set it aside: %v)", err, rerr)
		}
		s = &Store{}
	}
	fn(s)
	return setAside, s.Save(path)
}

// Find returns the remembered entry for root, if any. The bool is what
// distinguishes "never opened" from "opened with no tabs" — the caller
// wants the difference: one is a fresh folder, the other is a folder the
// user deliberately left empty.
func (s *Store) Find(root string) (Entry, bool) {
	root = normalize(root)
	for _, e := range s.Folders {
		if e.Root == root {
			return e, true
		}
	}
	return Entry{}, false
}

// Touch marks root as the most recently opened folder, preserving any
// tabs already recorded for it. Called at startup so a folder is in the
// recent list — and reachable by `ced --last` — from the moment it
// opens, rather than only after a clean exit. A crash then costs the
// tab list, not the fact that you were there at all.
func (s *Store) Touch(root string) {
	root = normalize(root)
	if root == "" {
		return
	}
	e, ok := s.Find(root)
	if !ok {
		e = Entry{Root: root}
	}
	s.put(e)
}

// Record stores e as the most recent entry, replacing whatever was there
// for the same root. Tabs are capped here rather than at the call site so
// no writer can grow the file past MaxTabs by accident.
func (s *Store) Record(e Entry) {
	e.Root = normalize(e.Root)
	if e.Root == "" {
		return
	}
	e.Tabs = trimTabs(e.Tabs)
	e.Split = trimSplit(e.Split, e.Tabs, e.Active)
	e.Active = clampActive(e.Active, len(e.Tabs))
	e.Recent = trimRecent(e.Recent)
	e.Groups = trimGroups(e.Groups)
	s.put(e)
}

// put upserts e at the head of the list and trims the tail to MaxEntries.
// The single mutation path for both Touch and Record, so "most recent
// first" can't drift between them.
func (s *Store) put(e Entry) {
	out := make([]Entry, 0, len(s.Folders)+1)
	out = append(out, e)
	for _, old := range s.Folders {
		if old.Root == e.Root {
			continue
		}
		out = append(out, old)
		if len(out) >= MaxEntries {
			break
		}
	}
	s.Folders = out
}

// Remove forgets a folder entirely. The way a user drops a project they
// no longer want offered — and the way the app prunes a root that has
// since been deleted from disk.
func (s *Store) Remove(root string) {
	root = normalize(root)
	out := s.Folders[:0]
	for _, e := range s.Folders {
		if e.Root == root {
			continue
		}
		out = append(out, e)
	}
	s.Folders = out
}

// Recent returns the remembered roots, most recent first. A copy, not a
// view onto the store's slice — callers build pickers from this and must
// not be able to reorder the store by sorting what they got back.
func (s *Store) Recent() []string {
	out := make([]string, 0, len(s.Folders))
	for _, e := range s.Folders {
		out = append(out, e.Root)
	}
	return out
}

// Last returns the most recently opened folder, or "" when nothing has
// been recorded. This is what `ced --last` resolves.
func (s *Store) Last() string {
	if len(s.Folders) == 0 {
		return ""
	}
	return s.Folders[0].Root
}

// Normalize makes a root path comparable: absolute, cleaned, and with
// symlinks resolved. Exported because the app layer has to ask the same
// question ("is this entry the folder I'm in?") and two normalisers
// would answer it differently.
//
// The symlink resolution is not cosmetic. `ced /tmp/proj` roots at the
// path as typed, while `cd /tmp/proj && ced` roots at what the kernel
// reports for the working directory — which on macOS is the RESOLVED
// /private/tmp/proj. Without this, the same directory entered two ways
// keeps two half-sessions that overwrite each other in turn. Resolution
// is best-effort: a path that doesn't exist (a folder recorded before it
// was deleted) keeps its absolute form rather than being dropped, since
// a wrong-but-stable key still round-trips and Remove can still find it.
func Normalize(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// normalize is the unexported alias the store's own methods use, kept so
// the call sites below read as internal detail rather than as a public
// API call into their own package.
func normalize(p string) string { return Normalize(p) }

// trimTabs drops nameless tabs (an untitled buffer has nothing to
// reopen) and caps the list at MaxTabs.
func trimTabs(tabs []TabState) []TabState {
	out := make([]TabState, 0, len(tabs))
	for _, t := range tabs {
		if t.Path == "" {
			continue
		}
		out = append(out, t)
		if len(out) >= MaxTabs {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// trimGroups drops nameless groups (a hand edit, or a writer bug: the
// app refuses an empty name, and a chip with no name has nothing to
// draw) and ad-hoc groups with no members (nothing to restore them onto).
// A folder group with no files open is kept — it is a rule, and the
// next file opened under its folder joins it.
func trimGroups(groups []TabGroup) []TabGroup {
	out := make([]TabGroup, 0, len(groups))
	for _, g := range groups {
		if g.Name == "" || (g.Folder == "" && len(g.Members) == 0) {
			continue
		}
		out = append(out, g)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// trimSplit drops a split when the file of either pane is not among tabs, the list
// as trimmed: a pane has to show an open file. active is the index as it came, not
// clamped yet. A share that isn't one becomes half.
func trimSplit(sp *Split, tabs []TabState, active int) *Split {
	if sp == nil || active < 0 || active >= len(tabs) ||
		!slices.ContainsFunc(tabs, func(t TabState) bool { return t.Path == sp.Beside.Path }) {
		return nil
	}
	out := *sp
	if out.Share <= 0 || out.Share >= 1 {
		out.Share = 0
	}
	return &out
}

// TouchRecent returns list with path moved to the front — the whole of
// the MRU ring's semantics, as a pure function so the app layer can hold
// the live list and this package can apply the same rule when a stored
// one comes back off disk.
//
// A move, not an append: a file visited for the tenth time must not
// occupy ten of the max slots, and the ring is a queue of PLACES, so the
// second visit erases the first rather than sitting beside it.
//
// Paths are compared as given. Callers pass what openFile passes — an
// absolute path from filepath.Abs — which is the same key the tab list
// and the diagnostics map are already keyed by; running Normalize here
// instead would resolve symlinks per file and hand back a path that no
// open tab matches.
//
// max <= 0 means unbounded, which is what makes this testable without
// building a 50-entry fixture.
func TouchRecent(list []string, path string, max int) []string {
	if path == "" {
		return list
	}
	out := make([]string, 0, len(list)+1)
	out = append(out, path)
	for _, p := range list {
		if p == path || p == "" {
			continue
		}
		out = append(out, p)
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out
}

// trimRecent cleans a ring that arrived from disk (or from a caller that
// built one by hand): blanks dropped, duplicates collapsed to their
// first — i.e. most recent — position, and the tail cut to
// MaxRecentFiles. A hand-edited state file is the only way any of those
// can happen, but a duplicate would then show up as two identical picker
// rows, which reads as a bug in the picker.
func trimRecent(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(list), MaxRecentFiles))
	seen := make(map[string]bool, len(list))
	for _, p := range list {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
		if len(out) >= MaxRecentFiles {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// clampActive keeps the active index inside the tab list. A stored index
// can outlive its tab when the cap trims the list or a hand-edit removes
// an entry, and an out-of-range active tab is a panic waiting for the
// first render.
func clampActive(active, n int) int {
	if n == 0 || active < 0 {
		return 0
	}
	if active >= n {
		return n - 1
	}
	return active
}
