// =============================================================================
// File: internal/filetree/filetree.go
// Author: Spicer Matthews <spicer@cloudmanic.com>
// Created: 2026-04-29
// Copyright: 2026 Cloudmanic, LLC. All rights reserved.
// =============================================================================

// Package filetree implements the left-hand sidebar's file explorer. It is a
// lazy directory tree: children are only read from disk when their parent is
// expanded, so opening the editor on a huge repo is still instant. The tree
// also keeps a flat list of "currently visible" rows so that hit-testing a
// click against rendered rows is O(1).
package filetree

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/icons"
	"github.com/rohanthewiz/ced/internal/theme"
)

// markGlyph is the tick a marked row wears, and the unit the header's
// count is written in. Single-width per the project's marker rule — a
// double-width emoji would overrun the one cell this feature is allowed
// to borrow.
const markGlyph = "\u2713"

// RecentFoldersGlyph is the star drawn one space after the project name.
// It is a button, not decoration: clicking it opens the recent-folders
// picker (the app wires that up via RecentStarAt).
//
// Why a one-cell ⭑ (U+2B51) bold in gold: a terminal cannot scale a
// glyph, so the only sizes on offer are one cell and two, and "bigger"
// within one cell means a glyph the fallback font draws bigger. The
// colour emoji ⭐ (U+2B50, two cells) loomed over the project name; the
// text star ★ (U+2605) was a little too small. Despite its name, "black
// small star" ⭑ comes out about a quarter larger than ★ in SF Mono's
// fallback (what cats' WebKit terminal and macOS terminals draw with),
// sitting between the two. Bold in the warning gold keeps it reading as
// a button beside the bold name.
//
// ⭑ is also East Asian NEUTRAL width, so every terminal and tmux agree
// it is one cell — ★ was AMBIGUOUS, which a CJK locale may draw two
// wide. The width is still a named constant (recentStarWidth) that
// measure, paint and hit-test all read, so trading for a wide glyph is
// a two-line change.
const RecentFoldersGlyph = "\u2b51"

// recentStarWidth is how many cells the star occupies on screen.
const recentStarWidth = 1

// recentStarGap is what the star adds to the project row: one space of
// separation plus the glyph's cells.
const recentStarGap = 1 + recentStarWidth

// Node is a single entry in the file tree. Directories also carry their
// children (loaded lazily on first expansion); files carry only their path.
type Node struct {
	Path     string
	Name     string
	IsDir    bool
	Expanded bool
	Loaded   bool
	Children []*Node

	// IsExec marks a regular file that carries an execute bit
	// (mode&0111). The renderer appends an `ls -F` style '*' to its
	// name — a marker, not a colour, so it never competes with the
	// single-slot fg cascade that git-dirty highlighting owns. Always
	// false for directories (their traversal bit isn't "executable"
	// in the sense a user reads here) and for non-regular files.
	IsExec bool
}

// IsExecFile reports whether a stat result describes a file the user could
// run: a REGULAR file carrying any execute bit. It is exported because two
// callers need the same answer and a second spelling would drift — the tree's
// reload stamps Node.IsExec with it (driving the ls -F '*' marker), and the
// app's "Run in terminal" verb re-checks it against the live file before it
// hands anything to a shell. Directories and symlinks are excluded for the
// reason the marker excludes them: a directory's traversal bit is not what a
// user reads as "executable", and a symlink reports its own non-regular mode.
func IsExecFile(info os.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

// Tree owns the root node and the most recently rendered flat list of
// visible rows. Click hit-testing maps a screen row index back to the Node
// drawn at that row.
type Tree struct {
	Root    *Node
	visible []*Node // index = screen row in the list area; nil for blank rows.

	// recentStarCol is the column (relative to the render rect's x) of
	// the FIRST cell of the recent-folders star the last Render drew on
	// the project row,
	// or 0 when it drew none. Stamped by Render and read by RecentStarAt,
	// the same draw-then-hit-test handshake t.visible uses, so the click
	// target can never sit a cell away from the picture. 0 is safe as
	// "absent" because column 0 is the row's leading gutter — the star
	// never lands there.
	recentStarCol int

	ScrollY int

	// ActiveFolder is the absolute path of the folder the user is
	// currently "working in" — the default target for actions like New
	// File. The Render() method bolds the matching row so the choice is
	// always visible. The app updates this whenever the user clicks a
	// tree node or opens a file.
	ActiveFolder string

	// ActiveFile is the absolute path of the file open in the editor's
	// active tab. Render() draws the matching file row bold so the user
	// can see at a glance which tree entry they're editing. The app
	// re-syncs it from the active tab on every draw, so it stays correct
	// no matter which path switched tabs. Empty when no file is open.
	ActiveFile string

	// DirtyFiles and DirtyFolders carry the project's git status — both
	// indexed by absolute path. Files in DirtyFiles render in the theme's
	// Modified color; folders in DirtyFolders do the same so a collapsed
	// branch still signals there's a change inside. Both maps are nil
	// when the project isn't a git repo or when git status hasn't been
	// loaded yet, and the renderer treats nil as "everything clean".
	DirtyFiles   map[string]bool
	DirtyFolders map[string]bool

	// ConflictFiles / ConflictFolders are the UNMERGED subset, by the same
	// absolute-path keys: files a stopped cherry-pick / merge / rebase left
	// conflicted, and the folders holding them. They render in the error
	// colour, over the dirty one, so a parked repository is visible in the
	// tree as well as in the status bar — and a collapsed folder still
	// says "something in here is in conflict". nil means none.
	ConflictFiles   map[string]bool
	ConflictFolders map[string]bool

	// IconsEnabled toggles the Nerd Font glyph that prefixes each row.
	// Set by App.loadUserConfig at startup based on the user's
	// config.json + auto-detection. Off means the row is rendered with
	// only the existing chevron (the legacy look) — important for
	// terminals or fonts that can't render the private-use glyphs.
	IconsEnabled bool

	// ExecMarks toggles the ls -F style '*' the renderer appends to
	// executable files. Defaults to on (set by New; overridden by
	// App.loadUserConfig from config.json's "execmarks" key and the ≡
	// view toggle). The IsExec bit is still computed on every reload
	// regardless, so flipping this re-renders instantly without a tree
	// reload.
	ExecMarks bool

	// HideLabel drops the all-caps EXPLORER row, shifting the project
	// name and the whole list up by one. It is set when the CALLER is
	// drawing the title itself — a bottom-docked tree wears the same
	// header rule, name and ✕ button every other bottom panel does
	// (app/toolheader.go), and stacking "EXPLORER" under "Explorer"
	// would spend a third row of a ten-row panel saying it twice.
	//
	// It changes the row MAP, not just the paint: headerRows is what
	// Render, ListRows, HitTest and ContentWidth all read, so the click
	// map can never drift one row off the picture.
	HideLabel bool

	// Selected is the keyboard-navigation cursor: the row arrow keys
	// move and Enter acts on. Distinct from ActiveFolder/ActiveFile —
	// those describe the EDITOR's state, this one is a position in the
	// tree that may wander freely before committing to anything. nil
	// until keyboard navigation first touches the tree.
	Selected *Node
	// Focused marks the tree as owning the keyboard, which is the only
	// time the Selected row renders with its highlight — a cursor you
	// can't move shouldn't look like one.
	Focused bool

	// Marked is the multi-selection: absolute paths of rows the user
	// has ticked so one verb can act on all of them (app/treemarks.go).
	// Deliberately keyed by PATH rather than by *Node, because the
	// identity-preserving refresh is only identity-preserving for
	// survivors — a folder rewritten on disk hands its rows fresh Node
	// pointers, and a set keyed on the old ones would empty itself
	// silently. nil means "nothing marked", the common case, so every
	// reader must tolerate a nil map.
	//
	// Distinct from Selected in the way the git panel's checkbox is
	// distinct from its highlighted row: Selected is a CURSOR that
	// wanders as the arrow keys move, Marked is a STATEMENT about which
	// rows the next action covers.
	Marked map[string]bool

	// Filter is the type-to-find pattern (filter.go): rows inside
	// FilterScope whose names CONTAIN it are drawn with the matching
	// letters lit. Empty means no filter, the common case.
	// FilterScope is the absolute path of the folder being searched,
	// held as a path for the reason Marked is.
	Filter      string
	FilterScope string

	// DropDir is the absolute path of the folder a row being dragged would
	// move into (drop.go), "" when none is. Set by the app, which draws the
	// tree again when it changes.
	DropDir string

	// markAnchor is the last row a mark gesture landed on — the fixed
	// end of a range extension (shift-click, MarkRange). Held as a
	// *Node rather than a path because a range is a span of VISIBLE
	// rows, which is a fact about the current flattening; an anchor
	// whose row folded away has no span to define and is treated as
	// absent.
	markAnchor *Node
}

// New creates a tree rooted at root and pre-loads its top-level children so
// the user sees something immediately. Hidden entries (dotfiles) are kept
// because they're often what people actually want to inspect over SSH.
func New(root string) (*Tree, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, os.ErrInvalid
	}
	n := &Node{Path: abs, Name: filepath.Base(abs), IsDir: true, Expanded: true}
	if err := loadChildren(n); err != nil {
		return nil, err
	}
	// ExecMarks defaults on so the '*' shows out of the box; the app
	// stamps the user's config.json preference over this at startup.
	return &Tree{Root: n, ExecMarks: true}, nil
}

// loadChildren is the lazy-load entry point used the first time a directory
// is expanded. It defers to reload, which knows how to merge fresh disk
// state with whatever (if anything) we already had cached.
func loadChildren(n *Node) error {
	if !n.IsDir || n.Loaded {
		return nil
	}
	return n.reload()
}

// reload re-reads the directory's children from disk and replaces n.Children
// with the new list. Existing child Nodes whose names still appear on disk
// are kept by-pointer so their Expanded state, loaded grandchildren, etc.
// survive a refresh. New names get fresh Nodes; vanished names are dropped.
func (n *Node) reload() error {
	_, err := n.reloadChanged()
	return err
}

// reloadChanged is reload that also reports whether the directory's
// entries CHANGED — a name added or removed, or a file turned folder
// (N-140: the refresh tick rebuilds the finder index only when something
// did). An executable bit flipping is not a change of the listing.
func (n *Node) reloadChanged() (changed bool, err error) {
	if !n.IsDir {
		return false, nil
	}
	entries, err := os.ReadDir(n.Path)
	if err != nil {
		return false, err
	}
	survivors := 0

	existing := make(map[string]*Node, len(n.Children))
	for _, c := range n.Children {
		existing[c.Name] = c
	}

	children := make([]*Node, 0, len(entries))
	for _, e := range entries {
		if shouldHide(e.Name()) {
			continue
		}
		// Executable bit drives the ls -F '*' marker. Only regular
		// files qualify — a symlink reports its own (non-regular)
		// mode, and directories are excluded outright. Recomputed on
		// every reload so a `chmod +x` surfaces on the next refresh,
		// including for survivor nodes whose pointer we reuse below.
		isExec := false
		if !e.IsDir() {
			if info, err := e.Info(); err == nil {
				isExec = IsExecFile(info)
			}
		}
		if old, ok := existing[e.Name()]; ok && old.IsDir == e.IsDir() {
			old.IsExec = isExec
			children = append(children, old)
			survivors++
			continue
		}
		changed = true // a name this directory didn't have (or a new kind)
		children = append(children, &Node{
			Path:   filepath.Join(n.Path, e.Name()),
			Name:   e.Name(),
			IsDir:  e.IsDir(),
			IsExec: isExec,
		})
	}
	sort.SliceStable(children, func(i, j int) bool {
		if children[i].IsDir != children[j].IsDir {
			return children[i].IsDir
		}
		return strings.ToLower(children[i].Name) < strings.ToLower(children[j].Name)
	})
	if survivors != len(n.Children) {
		changed = true // something vanished
	}
	n.Children = children
	n.Loaded = true
	return changed, nil
}

// Refresh re-reads every directory in the tree that has been loaded at
// least once (i.e. anywhere the user has previously expanded). Surviving
// entries keep their Node pointers so deeper Expanded state is preserved;
// new files appear, deleted files vanish.
//
// Pruning the multi-selection is done HERE rather than at the app's call
// sites, because this is the single funnel every tree reload comes
// through and a forgotten prune is invisible: the mark for a file that
// left the tree would silently widen the next bulk action (the git
// panel's tick-pruning rule, and the same failure mode).
//
// It reports whether any loaded directory's listing changed (a name came
// or went), so a caller can skip work that only matters when files did
// (N-140). Only LOADED directories are read, so a change inside a folder
// the tree never expanded is not seen here.
func (t *Tree) Refresh() bool {
	changed := refreshNode(t.Root)
	t.PruneMarks()
	return changed
}

// refreshNode is Tree.Refresh's recursive worker. It reloads only Loaded
// directories — there's no value in reading directories the user has
// never seen — and reports whether any of them changed.
func refreshNode(n *Node) bool {
	if !n.IsDir || !n.Loaded {
		return false
	}
	changed, _ := n.reloadChanged()
	for _, c := range n.Children {
		if refreshNode(c) {
			changed = true
		}
	}
	return changed
}

// shouldHide is the project's small, opinionated list of names the file
// tree refuses to show. These are universally noise: VCS metadata, OS
// junk, language-specific build caches.
func shouldHide(name string) bool {
	switch name {
	case ".git", ".svn", ".hg",
		".DS_Store",
		"node_modules",
		".idea", ".vscode":
		return true
	}
	return false
}

// flatNode pairs a Node with its render depth so the renderer can indent
// without re-walking the tree.
type flatNode struct {
	Node  *Node
	Depth int
}

// flattenInto appends node into out. If node is an expanded directory, it
// recursively appends its children at depth+1.
func flattenInto(n *Node, depth int, out *[]flatNode) {
	if n == nil {
		return
	}
	*out = append(*out, flatNode{Node: n, Depth: depth})
	if n.IsDir && n.Expanded {
		for _, c := range n.Children {
			flattenInto(c, depth+1, out)
		}
	}
}

// treeHeaderRows is how many rows Render spends above the file list when
// the tree draws its own label: the all-caps EXPLORER row and the
// project name.
const treeHeaderRows = 2

// headerRows is how many rows THIS tree spends above the list — one
// fewer when HideLabel is set, because whoever set it is drawing the
// title themselves.
//
// Every row-mapping in this file goes through it (Render, ListRows,
// HitTest, ContentWidth), which is what stops the two arrangements
// disagreeing about which screen row is which node. A tree whose click
// map is one row off its paint is the worst bug this file could have,
// and it would only show up as "clicking a folder opens its neighbour".
func (t *Tree) headerRows() int {
	if t.HideLabel {
		return treeHeaderRows - 1
	}
	return treeHeaderRows
}

// Render draws the tree into the rectangle (x, y, w, h). Each visible row
// is also remembered (in t.visible) so HitTest can map a click back to a
// node without re-walking the tree.
func (t *Tree) Render(scr tcell.Screen, th theme.Theme, x, y, w, h int) {
	bg := th.SidebarBG
	bgStyle := tcell.StyleDefault.Background(bg).Foreground(th.Text)
	for cy := y; cy < y+h; cy++ {
		for cx := x; cx < x+w; cx++ {
			scr.SetContent(cx, cy, ' ', nil, bgStyle)
		}
	}

	// Header — small all-caps label above the project name. The
	// project name itself is also a click target: it's the only way
	// to reset the active folder back to the root once a subfolder
	// has been selected. Render bold/Accent when it *is* the active
	// folder, plain text otherwise — same visual rule the children
	// rows follow, so the highlight is honest.
	if !t.HideLabel {
		headerStyle := tcell.StyleDefault.Background(bg).Foreground(th.Muted).Bold(true)
		drawString(scr, x, y, w, " EXPLORER", headerStyle)
		// The mark count rides the EXPLORER row, right-aligned. It is the
		// multi-selection's only ALWAYS-visible surface: marks survive
		// scrolling and folding, so without a count here a user could run a
		// delete over rows that are nowhere on screen. Nothing is drawn when
		// the set is empty, and auto-fit makes no allowance for it (the
		// overflow markers' rule — an allowance would be blank air on every
		// other row of the tree).
		//
		// With the label suppressed the count is NOT moved down onto the
		// project-name row: it would land on a click target, and the
		// caller drawing the title is drawing the count with it.
		if n := t.MarkCount(); n > 0 {
			label := strconv.Itoa(n) + " " + markGlyph
			if col := w - runeLen(label) - 1; col > runeLen(" EXPLORER") {
				drawString(scr, x+col, y, w-col,
					label, tcell.StyleDefault.Background(bg).Foreground(th.Accent).Bold(true))
			}
		}
	}
	rootActive := t.ActiveFolder == "" || t.ActiveFolder == t.Root.Path
	rootStyle := tcell.StyleDefault.Background(bg).Foreground(th.Text).Bold(true)
	if rootActive {
		rootStyle = tcell.StyleDefault.Background(bg).Foreground(th.Accent).Bold(true)
	}
	rootY := y + t.headerRows() - 1
	t.recentStarCol = rootStarCol(t.Root.Name, w)
	if t.recentStarCol == 0 {
		drawString(scr, x, rootY, w, " "+t.Root.Name, rootStyle)
	} else {
		// The name gets every column up to the gap before the star, so a
		// long name is cut short rather than pushing the star off the
		// panel — the button stays reachable at any sidebar width.
		//
		// Warning gold rather than Accent: the root name is Accent most of
		// the time, and a star in the same colour would read as part of the
		// name. Bold thickens the strokes so the one-cell glyph holds its
		// own beside the bold name. SetContent (not drawString) so a
		// future wide glyph still has tcell claim its second cell.
		drawString(scr, x, rootY, t.recentStarCol-1, " "+t.Root.Name, rootStyle)
		star, _ := utf8.DecodeRuneInString(RecentFoldersGlyph)
		scr.SetContent(x+t.recentStarCol, rootY, star, nil,
			tcell.StyleDefault.Background(bg).Foreground(th.DiagWarning).Bold(true))
	}
	if t.inDrop(t.Root) {
		t.paintDrop(scr, th, x, rootY, w, t.Root)
	}

	// Build the flat list of visible rows from the root's children.
	flat := make([]flatNode, 0, 128)
	for _, c := range t.Root.Children {
		flattenInto(c, 0, &flat)
	}

	// Through ListRows so the header's row count has exactly one
	// spelling — the overflow marker below reads the same split.
	off, listH := t.ListRows(h)
	listTop := y + off
	t.clampScroll(len(flat), listH)

	visible := make([]*Node, 0, listH)
	for row := 0; row < listH; row++ {
		idx := t.ScrollY + row
		if idx < 0 || idx >= len(flat) {
			visible = append(visible, nil)
			continue
		}
		item := flat[idx]
		active := item.Node.IsDir && item.Node.Path == t.ActiveFolder
		activeFile := !item.Node.IsDir && t.ActiveFile != "" && item.Node.Path == t.ActiveFile
		dirty := t.isDirty(item.Node)
		conflicted := t.isConflicted(item.Node)
		selected := t.Focused && t.Selected != nil && item.Node == t.Selected
		drawNodeRow(scr, th, x, listTop+row, w, item, active, activeFile, dirty, conflicted, t.IconsEnabled, t.ExecMarks, selected, t.IsMarked(item.Node))
		if start, k := t.filterSpan(item.Node); k > 0 {
			// From runes of the name to columns of the row.
			from, to := cells.Col(item.Node.Name, start), cells.Col(item.Node.Name, start+k)
			paintFilterMatch(scr, th, x, listTop+row, w, nameColumn(item, t.IconsEnabled, t.ExecMarks)+from, to-from)
		}
		// The cursor's own highlight stays: it is on the row being dragged.
		if t.inDrop(item.Node) && !selected {
			t.paintDrop(scr, th, x, listTop+row, w, item.Node)
		}
		visible = append(visible, item.Node)
	}
	t.visible = visible

	// The "there is more" markers used to be painted here. They now live
	// in app/overflow.go, which draws the same pair of glyphs on the
	// editor and the git panel's diff pane as well — one mechanism, so a
	// marker means the same thing wherever it appears, and one place for
	// the hover popup to read its counts from. Everything it needs is
	// already exported: RowCount, ScrollY and ListRows.
}

// isDirty reports whether a node should render in the Modified color —
// either because the file itself has uncommitted changes or because a
// folder somewhere below it does. Returns false for any node when git
// status hasn't been loaded.
func (t *Tree) isDirty(n *Node) bool {
	if n == nil {
		return false
	}
	if n.IsDir {
		return t.DirtyFolders[n.Path]
	}
	return t.DirtyFiles[n.Path]
}

// isConflicted reports whether a node is (or, for a folder, contains) an
// unmerged file. False for every node when no conflict set is loaded.
func (t *Tree) isConflicted(n *Node) bool {
	if n == nil {
		return false
	}
	if n.IsDir {
		return t.ConflictFolders[n.Path]
	}
	return t.ConflictFiles[n.Path]
}

// drawNodeRow renders one tree row with proper indent, chevron, and color.
// active=true marks this folder as the editor's current working folder
// (the New File default), and is drawn bold + accent-tinted so the user
// can see at a glance where the next "New file" will land. activeFile=true
// marks the file open in the editor's active tab; it's drawn bold (but
// keeps its own file/dirty color) so the currently-edited entry stands
// out without stealing the folder's accent tint. active and activeFile
// are mutually exclusive (one is folder-only, the other file-only).
// dirty=true
// marks the node as having uncommitted git changes (or, for folders,
// containing some) — it overrides the normal foreground with the
// theme's Modified color so changed files stand out at a glance.
// withIcons=true prefixes the name with a Nerd Font glyph + space; off
// renders the legacy chevron-only look for terminals that can't show
// the private-use glyphs. When execMarks=true an executable regular
// file additionally gets a trailing '*' (ls -F style, mirroring a
// directory's '/'), drawn in the row's own colour so it never competes
// with the git-dirty highlight. conflicted=true marks an unmerged file (or
// a folder holding one) and outranks dirty with the theme's error colour.
//
// When icons are enabled the row is rendered in three segments
// (prefix → glyph → name) so the glyph can take its own per-language
// colour while the name keeps the row's normal fg/dirty/active
// styling. That's the visual cue you find in nvim-tree and friends:
// a quick eye-scan picks out Go from Ruby from Markdown without
// reading any text.
func drawNodeRow(scr tcell.Screen, th theme.Theme, x, y, w int, item flatNode, active, activeFile, dirty, conflicted, withIcons, execMarks, selected, marked bool) {
	bg := th.SidebarBG
	// The keyboard cursor paints the whole row on the Selection color —
	// the same highlight every list in the editor uses — so the fg
	// cascade below stays untouched and dirty/active reads keep working
	// on the selected row.
	if selected {
		bg = th.Selection
		for cx := x; cx < x+w; cx++ {
			scr.SetContent(cx, y, ' ', nil, tcell.StyleDefault.Background(bg))
		}
	}
	// Compute the row-level foreground via this priority cascade
	// (highest wins last):
	//
	//   1. base = FolderColor / FileColor for the node type
	//   2. dotfile/dotdir → Muted, so .gitignore / .github read as
	//      "metadata, not source" without disappearing
	//   3. active folder → Accent, so the current target is loud
	//   4. dirty → Modified, so uncommitted work always stands out
	//   5. conflicted → Error, because an unmerged file blocks every commit
	//      until it is settled — louder than "changed"
	//
	// Active/dirty deliberately override the dotfile dimming — a
	// modified .env or the active .github/ folder is still the most
	// important thing on the row.
	var fg tcell.Color
	if item.Node.IsDir {
		fg = th.FolderColor
	} else {
		fg = th.FileColor
	}
	if strings.HasPrefix(item.Node.Name, ".") {
		fg = th.Muted
	}
	if active {
		fg = th.Accent
	}
	if dirty {
		fg = th.Modified
	}
	if conflicted {
		fg = th.Error
	}
	rowStyle := tcell.StyleDefault.Background(bg).Foreground(fg)
	if active || activeFile {
		rowStyle = rowStyle.Bold(true)
	}

	prefix, glyph, tail := nodeRowSegments(item, withIcons, execMarks)

	// The multi-selection's tick (paintMark, below) is a `✓` — the git
	// panel's review mark rather than its `[x]` checkbox, because one
	// cell is all there is here and the tree has no competing "I have
	// read this" notion for the glyph to collide with.
	if glyph == "" {
		drawString(scr, x, y, w, prefix+tail, rowStyle)
		paintMark(scr, th, x, y, bg, marked)
		return
	}

	glyphFg := icons.ColorFor(item.Node.Name, item.Node.IsDir, fg)
	// Dirty files keep their per-language glyph colour — the language
	// hue is the at-a-glance cue, and the name turning Modified is
	// already enough to flag "this is dirty".
	glyphStyle := tcell.StyleDefault.Background(bg).Foreground(glyphFg)
	if active || activeFile {
		glyphStyle = glyphStyle.Bold(true)
	}

	drawString(scr, x, y, w, prefix, rowStyle)
	px := runeLen(prefix)
	drawString(scr, x+px, y, w-px, glyph, glyphStyle)
	gx := runeLen(glyph)
	drawString(scr, x+px+gx, y, w-px-gx, tail, rowStyle)
	paintMark(scr, th, x, y, bg, marked)
}

// paintMark stamps the multi-selection tick into the row's first cell,
// keeping whatever background the row was painted on (the plain sidebar
// fill, or the cursor's Selection wash) so the tick never punches a hole
// in the highlight — the overflow markers' rule.
//
// It runs AFTER the row's own text for the reason the tick is not part of
// nodeRowSegments at all: that function is also ContentWidth's measurer,
// so a wider prefix would tie the sidebar's auto-fit width to the
// multi-selection and shift the editor's columns every time a file was
// ticked. Every row already opens with a blank cell, so the tick borrows
// one it does not have to reserve.
func paintMark(scr tcell.Screen, th theme.Theme, x, y int, bg tcell.Color, marked bool) {
	if !marked {
		return
	}
	scr.SetContent(x, y, []rune(markGlyph)[0], nil,
		tcell.StyleDefault.Background(bg).Foreground(th.Accent).Bold(true))
}

// nodeRowSegments builds the three text chunks a row is painted from: the
// indent + chevron prefix, the optional Nerd Font glyph (its own segment
// because it takes its own per-language colour), and the tail carrying
// the name. An empty glyph means "icons off" — then prefix+tail is the
// whole row.
//
// This is the ONE construction of a row's text, shared by drawNodeRow and
// ContentWidth. A second copy in the measurer would drift, and the
// auto-fit width would then be wrong by a column or two in exactly the
// cases that matter most (deep nesting, icons on, an executable's '*').
func nodeRowSegments(item flatNode, withIcons, execMarks bool) (prefix, glyph, tail string) {
	indent := strings.Repeat("  ", item.Depth)
	if item.Node.IsDir {
		chev := "▸"
		if item.Node.Expanded {
			chev = "▾"
		}
		prefix = " " + indent + chev + " "
		tail = item.Node.Name + "/"
	} else {
		prefix = " " + indent + "  "
		tail = item.Node.Name
		// ls -F style marker: an executable file gets a trailing '*',
		// mirroring the directory's '/'. It rides the row's own style
		// so it inherits the dirty/muted/normal fg — deliberately NOT
		// a new colour, which would collide with the git palette.
		// Gated on execMarks so the ≡ view toggle can hide it.
		if execMarks && item.Node.IsExec {
			tail += "*"
		}
	}
	if !withIcons {
		return prefix, "", tail
	}
	// The two spaces belong to the tail so the glyph segment is exactly
	// the glyph — drawNodeRow offsets the tail by the glyph's own width.
	return prefix, icons.For(item.Node.Name, item.Node.IsDir, item.Node.Expanded), "  " + tail
}

// ContentWidth reports how many columns the tree would need to draw all
// of its currently visible rows untruncated, header block included. The
// app's auto-fit (app/treeautofit.go) sizes the sidebar from it.
//
// Two scoping decisions worth keeping:
//
//   - It measures EVERY expanded row, not just the scroll window. A
//     window-scoped measure (the word-highlighter's rule) would make the
//     panel breathe in and out as the user wheels past a long filename,
//     shifting the editor's columns under a gesture that changed nothing
//     about the tree. Expanding and collapsing a folder is deliberate;
//     scrolling is not. The walk is bounded in practice because the tree
//     is lazy — rows only exist for folders the user opened by hand.
//   - It counts CELLS (internal/cells), as drawString does when it
//     paints: a name in CJK characters needs two columns for each. One
//     measure for both, so they can't disagree about whether a row fits.
func (t *Tree) ContentWidth() int {
	if t == nil || t.Root == nil {
		return 0
	}
	// The header block Render draws above the list: the all-caps label
	// (when it is drawn at all) and the project name, both with the same
	// one-column gutter.
	w := 0
	if !t.HideLabel {
		w = runeLen(" EXPLORER")
	}
	// The project row carries the recent-folders star after the name, so
	// it is measured with it — otherwise auto-fit would size a panel
	// that pushes the star onto the name's last letters.
	if n := runeLen(" "+t.Root.Name) + recentStarGap; n > w {
		w = n
	}
	flat := make([]flatNode, 0, 128)
	for _, c := range t.Root.Children {
		flattenInto(c, 0, &flat)
	}
	for _, item := range flat {
		prefix, glyph, tail := nodeRowSegments(item, t.IconsEnabled, t.ExecMarks)
		if n := runeLen(prefix) + runeLen(glyph) + runeLen(tail); n > w {
			w = n
		}
	}
	return w
}

// runeLen is the column count drawString will consume for s: one per rune,
// two for a wide one.
func runeLen(s string) int { return cells.Width(s) }

// drawString writes s left-aligned within [x, x+w). Excess content is
// truncated; short content is implicitly padded by the row's pre-painted bg.
func drawString(scr tcell.Screen, x, y, w int, s string, st tcell.Style) {
	cells.Draw(scr, x, y, w, s, st)
}

// clampScroll keeps ScrollY within bounds for the current visible-row count.
func (t *Tree) clampScroll(total, viewH int) {
	if t.ScrollY > maxTreeScroll(total, viewH) {
		t.ScrollY = maxTreeScroll(total, viewH)
	}
	if t.ScrollY < 0 {
		t.ScrollY = 0
	}
}

// maxTreeScroll is the largest ScrollY that keeps the last row on
// screen. Unlike the editor's viewport there is no overscroll pad: a
// file tree has no "read the bottom comfortably" problem, and letting
// the list scroll into blank space would just lose rows.
func maxTreeScroll(total, viewH int) int {
	if total <= viewH {
		return 0
	}
	return total - viewH
}

// MaxScroll reports the largest ScrollY the tree will hold for a list
// band of viewH rows — the same number clampScroll enforces.
//
// Exported so nothing above this layer re-derives the ceiling the wheel
// can reach — two copies of the arithmetic would drift. Unlike the
// editor's there is no overscroll pad: a tree has no "read the bottom
// comfortably" problem, and scrolling into blank space would just lose
// rows.
func (t *Tree) MaxScroll(viewH int) int {
	return maxTreeScroll(t.RowCount(), viewH)
}

// RowCount is how many rows the list has in total, at the current
// expansion — what the overflow markers count the hidden rows against
// (app/overflow.go), together with ScrollY and ListRows. It walks
// the tree, like ContentWidth does, which is bounded in practice because
// the tree is lazy: rows exist only under folders somebody opened.
func (t *Tree) RowCount() int {
	if t == nil || t.Root == nil {
		return 0
	}
	flat := make([]flatNode, 0, 128)
	for _, c := range t.Root.Children {
		flattenInto(c, 0, &flat)
	}
	return len(flat)
}

// ListRows splits a render rect of h rows the way Render does: the
// offset of the first list row from the top of the rect, and how many
// rows the list gets under the header (the EXPLORER label, unless
// HideLabel, and the project name).
//
// It exists so nothing outside this package has to hard-code the header
// size. The overflow markers span the LIST, not the header — those rows
// scroll with nothing, and the project name is itself a click target.
func (t *Tree) ListRows(h int) (offset, rows int) {
	off := t.headerRows()
	rows = h - off
	if rows < 0 {
		rows = 0
	}
	return off, rows
}

// HitTest maps a click within the tree's render rectangle to a Node.
// The "EXPLORER" header, when drawn, is row 0 and is not clickable. The
// LAST header row is the project root name — clicking it returns t.Root
// so the caller can set the active folder back to the project root,
// which is otherwise unreachable once the user has selected any
// subfolder. The rows below map into the rendered children list.
//
// ok=false means the click landed on the EXPLORER header or empty
// space below the last entry.
func (t *Tree) HitTest(localX, localY int) (*Node, bool) {
	_ = localX
	root := t.headerRows() - 1
	if localY < root {
		return nil, false
	}
	if localY == root {
		return t.Root, true
	}
	row := localY - root - 1
	if row < 0 || row >= len(t.visible) {
		return nil, false
	}
	n := t.visible[row]
	if n == nil {
		return nil, false
	}
	return n, true
}

// rootStarCol is where the recent-folders star goes on a project row w
// columns wide, or 0 when it doesn't go at all.
//
// The answer is the star's FIRST cell; it occupies recentStarWidth.
// Normally that is one space past the end of " <name>". When the panel
// is too narrow for the whole row, the star pins to the LAST column(s)
// and the name is truncated in front of it — the star is a button, and a
// button that disappears whenever the sidebar is narrow is not one you
// can rely on. Below 2+recentStarGap columns there is no room for the
// gutter, a letter of the name, the gap and the star, so nothing is
// drawn.
//
//	" proj ★"       fits: star after the name
//	" a-very-l ★"   narrow: name cut, star on the last column
func rootStarCol(name string, w int) int {
	if w < 2+recentStarGap {
		return 0
	}
	col := runeLen(" "+name) + 1
	if last := w - recentStarWidth; col > last {
		col = last
	}
	return col
}

// RecentStarAt reports whether a click at (localX, localY) — relative to
// the tree's render rect, like HitTest — lands on the recent-folders star
// the last Render drew — any of its recentStarWidth cells, since a click
// on the right half of a wide glyph would report that half's column. Callers check it
// BEFORE HitTest, which would otherwise answer t.Root for the whole
// project row.
func (t *Tree) RecentStarAt(localX, localY int) bool {
	if t == nil || t.recentStarCol == 0 {
		return false
	}
	return localY == t.headerRows()-1 &&
		localX >= t.recentStarCol && localX < t.recentStarCol+recentStarWidth
}

// Toggle expands or collapses a directory node, lazily loading its children
// the first time it is expanded.
func (t *Tree) Toggle(n *Node) {
	if !n.IsDir {
		return
	}
	if !n.Expanded {
		_ = loadChildren(n)
	}
	n.Expanded = !n.Expanded
}

// Scroll moves the file tree's viewport by delta rows (negative = up).
func (t *Tree) Scroll(delta int) {
	t.ScrollY += delta
	if t.ScrollY < 0 {
		t.ScrollY = 0
	}
}

// -----------------------------------------------------------------------------
// Keyboard navigation
// -----------------------------------------------------------------------------
//
// The tree was mouse-only from birth; these helpers are the mechanics
// behind the app's keyboard layer (internal/app/treenav.go). Policy —
// which key does what — stays in the app; the tree only knows how to
// enumerate its visible rows and move a cursor through them.

// VisibleNodes returns every currently visible row in display order:
// the same flattening Render draws, independent of scroll. The root is
// not a row (it renders as the header), matching the click contract.
func (t *Tree) VisibleNodes() []*Node {
	flat := make([]flatNode, 0, 128)
	for _, c := range t.Root.Children {
		flattenInto(c, 0, &flat)
	}
	out := make([]*Node, len(flat))
	for i, f := range flat {
		out[i] = f.Node
	}
	return out
}

// selectedIndex finds Selected in rows, or -1. A selection collapsed
// out of view (its ancestor folded) is "gone" on purpose — the cursor
// only ever points at something the user can see.
func (t *Tree) selectedIndex(rows []*Node) int {
	for i, n := range rows {
		if n == t.Selected {
			return i
		}
	}
	return -1
}

// SelectDelta moves the keyboard cursor by delta visible rows, clamping
// at both ends. With no (visible) selection, any movement lands on the
// first row — the predictable entry point.
func (t *Tree) SelectDelta(delta int) {
	rows := t.VisibleNodes()
	if len(rows) == 0 {
		t.Selected = nil
		return
	}
	idx := t.selectedIndex(rows)
	if idx < 0 {
		t.Selected = rows[0]
		return
	}
	idx += delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(rows) {
		idx = len(rows) - 1
	}
	t.Selected = rows[idx]
}

// ParentOf returns the directory containing n, or nil when n is a
// top-level entry (its parent is the root header, which is not a row).
func (t *Tree) ParentOf(n *Node) *Node {
	var walk func(dir *Node) *Node
	walk = func(dir *Node) *Node {
		for _, c := range dir.Children {
			if c == n {
				if dir == t.Root {
					return nil
				}
				return dir
			}
			if c.IsDir {
				if p := walk(c); p != nil {
					return p
				}
			}
		}
		return nil
	}
	return walk(t.Root)
}

// EnsureSelectedVisible scrolls the list so the cursor sits inside a
// viewport of viewH rows. No-op when nothing is selected.
func (t *Tree) EnsureSelectedVisible(viewH int) {
	if t.Selected == nil || viewH <= 0 {
		return
	}
	rows := t.VisibleNodes()
	idx := t.selectedIndex(rows)
	if idx < 0 {
		return
	}
	if idx < t.ScrollY {
		t.ScrollY = idx
	}
	if idx >= t.ScrollY+viewH {
		t.ScrollY = idx - viewH + 1
	}
}

// SelectedIndex returns the cursor's position within rows (as returned
// by VisibleNodes), or -1 when nothing visible is selected — the
// exported face of selectedIndex for the app's keyboard layer.
func (t *Tree) SelectedIndex(rows []*Node) int {
	return t.selectedIndex(rows)
}

// Reveal expands the tree down to abs and puts the cursor on it,
// returning the node it landed on. It is what `ced fav plans` and the
// ≡ "Reveal in tree" verb are built from: the tree is LAZY, so a folder
// three levels down has no Node at all until something walks the path
// and loads each directory on the way — which is precisely what a
// "reveal" is.
//
// Two properties matter to callers:
//
//   - IT LOADS AS IT DESCENDS, so it reaches a path no one has clicked
//     towards. loadChildren is a no-op on an already-loaded directory,
//     so revealing a path the user has open costs nothing but the walk.
//
//   - IT EXPANDS ANCESTORS, NOT THE TARGET. A revealed FOLDER is left
//     as the user last had it: opening it would dump its contents on
//     someone who asked to be shown where it is, and a folder they had
//     deliberately collapsed would spring open every time the tree
//     scrolled to it. The caller expands it if that is what the gesture
//     means.
//
// Scrolling is deliberately NOT done here: the viewport height belongs
// to the app's layout, so the caller pairs this with
// EnsureSelectedVisible. Returns (nil, false) for a path outside the
// root, a path that doesn't exist in the tree, or one that dies on a
// hidden segment (shouldHide drops .git and friends from reload's
// output, so nothing under them is reachable — an honest false rather
// than a node the renderer would never draw).
func (t *Tree) Reveal(abs string) (*Node, bool) {
	if t == nil || t.Root == nil || abs == "" {
		return nil, false
	}
	target, err := filepath.Abs(abs)
	if err != nil {
		return nil, false
	}
	rel, err := filepath.Rel(t.Root.Path, target)
	if err != nil {
		return nil, false
	}
	if rel == "." {
		// The root itself is always visible and has no parent row to
		// scroll to; selecting it is the honest answer.
		t.Selected = t.Root
		return t.Root, true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, false
	}

	n := t.Root
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if seg == "" {
			continue
		}
		if !n.IsDir {
			return nil, false
		}
		// Load before looking: a directory nobody has expanded has an
		// empty Children slice, which is indistinguishable from an
		// empty directory without this.
		if err := loadChildren(n); err != nil {
			return nil, false
		}
		var next *Node
		for _, c := range n.Children {
			if c.Name == seg {
				next = c
				break
			}
		}
		if next == nil {
			return nil, false
		}
		// n is an ANCESTOR of the target now, so it must be open for
		// the target's row to exist in the flattening at all.
		n.Expanded = true
		n = next
	}
	t.Selected = n
	return n, true
}

// -----------------------------------------------------------------------------
// Multi-selection (marks)
// -----------------------------------------------------------------------------
//
// The tree could always act on ONE thing: the row you clicked, or the
// row the cursor sat on. Marks are the set version of that — tick
// several rows, then run one verb over all of them (app/treemarks.go
// owns the verbs). The mechanics live here, the policy lives in the app:
// this file only knows how to hold a set of paths, keep it honest across
// a refresh, and paint the tick.
//
// Two properties are load-bearing:
//
//   - A mark costs the layout NOTHING. The tick is painted into the
//     blank leading cell every row already has (see drawNodeRow), so
//     marking a file cannot re-flow the sidebar's width or shift the
//     editor's columns — the overflow markers' shared-column argument.
//   - The set is a set of PATHS, so it survives the identity-preserving
//     refresh whether or not a given Node pointer does.

// IsMarked reports whether n is in the multi-selection.
func (t *Tree) IsMarked(n *Node) bool {
	if t == nil || n == nil || t.Marked == nil {
		return false
	}
	return t.Marked[n.Path]
}

// MarkCount is how many rows are currently marked — what the header
// annotation and every "N files" label are built from.
func (t *Tree) MarkCount() int {
	if t == nil {
		return 0
	}
	return len(t.Marked)
}

// SetMark adds or removes n from the multi-selection and records it as
// the anchor for a later range extension. The root is never markable:
// every verb a mark feeds (delete, copy, zip a set) either refuses the
// project root outright or means nothing applied to it, and a tick that
// silently does nothing is worse than no tick.
func (t *Tree) SetMark(n *Node, on bool) {
	if t == nil || n == nil || n == t.Root {
		return
	}
	if on {
		if t.Marked == nil {
			t.Marked = make(map[string]bool)
		}
		t.Marked[n.Path] = true
	} else {
		delete(t.Marked, n.Path)
	}
	t.markAnchor = n
}

// ToggleMark flips n's membership — the gesture behind a gutter click
// and the Space key.
func (t *Tree) ToggleMark(n *Node) {
	t.SetMark(n, !t.IsMarked(n))
}

// MarkRange marks every visible row between the anchor and to,
// inclusive. It only ever ADDS: a range gesture means "these as well",
// and an extension that unmarked part of what it swept over would make
// a second shift-click destroy the set the first one built.
//
// With no usable anchor (nothing marked yet, or the anchor's row folded
// away since) it degrades to marking `to` alone — the same thing a
// plain tick would have done, which is the right answer for a gesture
// that has no span to describe.
func (t *Tree) MarkRange(to *Node) {
	if t == nil || to == nil {
		return
	}
	rows := t.VisibleNodes()
	from := t.markAnchor
	ai, bi := -1, -1
	for i, n := range rows {
		if n == from {
			ai = i
		}
		if n == to {
			bi = i
		}
	}
	if bi < 0 {
		return
	}
	if ai < 0 {
		t.SetMark(to, true)
		return
	}
	if ai > bi {
		ai, bi = bi, ai
	}
	for i := ai; i <= bi; i++ {
		t.SetMark(rows[i], true)
	}
	// The anchor stays where the range STARTED, so a third click keeps
	// extending from the same fixed end rather than walking it forward.
	t.markAnchor = from
}

// MarkVisible marks (on) or unmarks (off) every currently visible row.
// Scoped to what is VISIBLE, not to the whole tree: the tree is lazy and
// mostly unexpanded, so "everything" would be a set the user cannot see
// and therefore cannot check before running a delete over it.
func (t *Tree) MarkVisible(on bool) {
	if t == nil {
		return
	}
	for _, n := range t.VisibleNodes() {
		t.SetMark(n, on)
	}
}

// MarkChildren marks or unmarks dir's immediate children — the "tick
// this folder's contents" gesture. Shallow on purpose: a recursive
// version would tick rows inside collapsed branches, which is the same
// invisible-set problem MarkVisible avoids.
func (t *Tree) MarkChildren(dir *Node, on bool) {
	if t == nil || dir == nil || !dir.IsDir {
		return
	}
	for _, c := range dir.Children {
		t.SetMark(c, on)
	}
}

// ClearMarks empties the multi-selection and drops the anchor with it —
// an anchor outliving its set would make the next range extend from
// somewhere the user can no longer see.
func (t *Tree) ClearMarks() {
	if t == nil {
		return
	}
	t.Marked = nil
	t.markAnchor = nil
}

// MarkedNodes returns the marked rows in tree order — the order Render
// would draw them in if every branch were expanded — so a confirmation
// body, a flash and an archive's entries all read top-down.
//
// It walks the LOADED tree rather than the visible rows: collapsing a
// folder hides its rows but keeps its children, and a mark the user
// placed before folding is still a target they meant to name.
func (t *Tree) MarkedNodes() []*Node {
	if t == nil || t.Root == nil || len(t.Marked) == 0 {
		return nil
	}
	var out []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if t.Marked[c.Path] {
				out = append(out, c)
			}
			if c.IsDir {
				walk(c)
			}
		}
	}
	walk(t.Root)
	return out
}

// PruneMarks drops marks whose paths are no longer anywhere in the
// loaded tree — a file deleted on disk, or one whose folder was renamed
// out from under it. Called by Refresh; see there for why it isn't left
// to the caller.
//
// A mark under a directory the user has never expanded cannot exist
// (marks are only placed on rows), so walking the loaded tree is a
// complete existence test rather than an approximation.
func (t *Tree) PruneMarks() {
	if t == nil || len(t.Marked) == 0 {
		return
	}
	alive := make(map[string]bool, len(t.Marked))
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if t.Marked[c.Path] {
				alive[c.Path] = true
			}
			if c.IsDir {
				walk(c)
			}
		}
	}
	walk(t.Root)
	if len(alive) == len(t.Marked) {
		return
	}
	if len(alive) == 0 {
		t.ClearMarks()
		return
	}
	t.Marked = alive
}
