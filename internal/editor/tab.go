// =============================================================================
// File: internal/editor/tab.go
// Author: Spicer Matthews <spicer@cloudmanic.com>
// Created: 2026-04-29
// Copyright: 2026 Cloudmanic, LLC. All rights reserved.
// =============================================================================

package editor

import (
	"fmt"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// gutterWidth is the cell width reserved for the line-number column inside
// the editor area. Six gives us up to five-digit line numbers plus a one-cell
// pad on the right — comfortable for files of any realistic length.
const gutterWidth = 6

// annMinContent is the code width an annotation column must leave
// behind. A column that squeezed the file into twenty cells would be
// annotating something nobody can read; below this the column is
// dropped whole rather than shrunk, the same "all or nothing" rule the
// git-log filter chips follow.
const annMinContent = 24

// Tab is a single open file. It owns the on-disk path, the in-memory buffer,
// the per-tab view state (scroll position, cursor, selection anchor), the
// cached syntax-highlight styles, and a dirty flag.
type Tab struct {
	Path    string // Empty for an unsaved/scratch tab.
	Buffer  *Buffer
	Cursor  Position // Where new typed text appears.
	Anchor  Position // Selection anchor; equals Cursor when nothing is selected.
	ScrollY int      // Index of the first visible line.
	ScrollX int      // Index of the first visible column (rune-indexed).
	Dirty   bool
	// Classes is the syntax grid: one SynClass per rune, resolved to a
	// colour only at paint time (highlight.go, N-129). Theme-free, so a
	// theme switch repaints it without a re-lex.
	Classes    [][]SynClass
	StyleStale bool
	// classLines is the text each row of Classes describes — the lines
	// the grid was lexed from, kept in step by the row patches — so an
	// edit no patch covers can realign the rows by content instead of
	// leaving them misaligned until the next lex lands (realignClasses,
	// syntax.go, N-149). A private array: never Buffer.Lines' own, which
	// MoveLines rewrites in place. nil = no record (a grid installed by
	// hand), and then nothing is realigned.
	classLines []string
	// lexing is set while an async re-lex is out (BeginAsyncLex →
	// AdoptClasses): at most one per tab.
	lexing bool
	// lexCost and lexLanded are the last off-loop lex's running time and
	// when its answer arrived. They feed the lex throttle (lexHold,
	// N-150): the next lex waits lexBackoff × lexCost after lexLanded.
	lexCost   time.Duration
	lexLanded time.Time
	// undoTrimmed counts history steps trimUndo has dropped;
	// undoTrimNoticed records that TakeUndoTrimNotice already answered
	// true (N-136: one notice per tab).
	undoTrimmed     int
	undoTrimNoticed bool

	// SyntaxOff kills highlighting for this tab outright. Set at open (and
	// re-evaluated on reload) for files over MaxHighlightBytes, where the
	// lex alone takes seconds, so colours would land long after the text
	// and go stale again with every edit. See syntax.go.
	SyntaxOff bool

	// annCols is the width of the annotation column an AnnotationSource
	// asked for, as of the LAST RENDER — zero when no source wants one.
	// It is cached here because the geometry helpers (EnsureVisible,
	// PosScreenCell, HitTest) run outside the draw and have to answer
	// about the frame the user is looking at: a hit-test that used a
	// width the screen doesn't have would map clicks to the wrong
	// column. The cost is that turning a column on or off reaches
	// scrolling one frame later, which nobody can perceive and which
	// beats every alternative that lets the two disagree.
	annCols int

	// styleDefer marks the staleness above as "the grid is still aligned
	// with the buffer, keep painting it" — the intra-line edit case, which
	// waits out syntaxSettle instead of re-lexing per keystroke.
	// lastEditAt is when that window last restarted. Both are owned by
	// syntax.go; nothing else should write them.
	styleDefer bool
	lastEditAt time.Time

	// Mtime is the file's modification time as of the last successful
	// read or write — a READ-ONLY mirror of diskStamp's time, kept for the
	// many readers that only want a timestamp. Change detection is
	// DiskChanged's job, never `mtime.After` (N-117); see diskstamp.go.
	Mtime time.Time

	// diskStamp / diskSum record the version of the file this tab last
	// read or wrote: the stat's (mtime, size, inode) and the sha256 of the
	// raw bytes. diskSumOK is false when no sum is known (image tabs, a
	// forgotten stamp). Written only through diskstamp.go's recordDisk /
	// recordDiskStampOnly / ForgetDiskStamp.
	diskStamp DiskStamp
	diskSum   [32]byte
	diskSumOK bool
	// diskSeenAt is when the content last matched diskStamp — the clock
	// the "racily clean" rule measures the stamp's age against.
	diskSeenAt time.Time

	// LineEnding is the ending the file had when it was read ("\n" or
	// "\r\n"), and the one every save re-emits. The buffer itself always
	// holds bare LF, so nothing above this layer has to think about it.
	// BOM records whether the file began with a UTF-8 byte-order mark,
	// for the same round-trip reason. Both are set by readTextFile; see
	// fileio.go for why a CRLF file that loses its endings on save is
	// worse than it sounds.
	LineEnding string
	BOM        bool

	// Encoding is the byte encoding every save writes: "" for UTF-8, or
	// EncodingCP1252 for a file whose bytes were not valid UTF-8 when it
	// was read. The buffer always holds valid UTF-8 either way. Set by
	// readTextFile; changed only by ConvertToUTF8 and the reloads. See
	// encoding.go for why Windows-1252 is the one fallback.
	Encoding string

	// unencKnown / unencRev / unencEnc / unencErr memoise Unencodable
	// (encoding.go) on the revision and encoding they were measured at.
	unencKnown bool
	unencRev   int
	unencEnc   string
	unencErr   *UnencodableError

	// DiskGone is set when the most recent disk check found the file
	// missing. It exists so we only flash the "deleted on disk" warning
	// once, instead of re-flashing every reconcile tick.
	DiskGone bool
	// DiskGoneClean records that the tab was CLEAN when its file went
	// missing, and DiskGoneRev its EditRev at that moment (N-121c).
	// DiskGone has to mark the buffer dirty — it is then the only copy —
	// but if the file comes back (a branch switched away and back) and
	// the buffer was never touched meanwhile, the tab is still a clean
	// view of that file, not "unsaved edits" in conflict with it. The
	// reconcile tick (app/reconcile.go) reads both.
	DiskGoneClean bool
	DiskGoneRev   int

	// cursorMoved is set by every method that changes Cursor; Render
	// consumes it to decide whether to scroll the viewport so the cursor
	// is visible. Without this flag, mouse-wheel scrolling is fought by
	// every redraw — EnsureVisible would snap us back to the cursor.
	cursorMoved bool

	// jumpReveal marks the pending cursorMoved as a JUMP (MarkJump,
	// FocusCurrentMatch): Render then reveals the caret with JumpMargin
	// rows of context instead of minimally. One-shot, consumed with
	// cursorMoved — see jumpmargin.go.
	jumpReveal bool

	// Undo / redo stacks (deltas, not buffer copies) plus the original
	// on-open snapshot used by RevertFile. See undo.go for the push /
	// settle / coalescing rules and the public Undo / Redo / RevertFile
	// entry points.
	undoStack     []undoStep
	redoStack     []undoStep
	undoOriginal  snapshot
	lastUndoGroup undoGroup
	lastUndoAt    time.Time

	// undoBase is the buffer as of the last history checkpoint — a
	// private header copy that settleUndo diffs the buffer against to
	// measure a step once it's over. Never aliased: rebase and initUndo
	// reuse its array in place.
	undoBase []string

	// undoOpen is set by pushUndo: a step has started and not yet been
	// settled into an entry. undoOpenCursor / undoOpenAnchor are the caret
	// at its start — what Undo of that step restores.
	undoOpen       bool
	undoOpenCursor Position
	undoOpenAnchor Position

	// undoBytes / redoBytes are the running sums of the two stacks'
	// per-entry cost estimates. They share one budget (maxUndoBytes)
	// because entries move between the stacks, and they're maintained
	// incrementally so a push never has to re-measure the history it's
	// appending to. See stepCost / trimUndo in undo.go.
	undoBytes int
	redoBytes int

	// savedLines is the buffer as the file on disk is KNOWN to hold it —
	// set when the tab is read (initUndo), written (Save), or adopts ced's
	// own rewrite (ReloadAsEdit). Undo / Redo / RevertFile derive Dirty by
	// comparing the buffer against it. It is NOT undoOriginal: that is the
	// on-OPEN text Revert rewinds to, and measuring Dirty against it once
	// a save had moved the disk on let an undo read "clean" while the file
	// held other text — and quit without a prompt (N-113).
	//
	// savedKnown false means "the disk holds text this tab has never seen"
	// (the file vanished, ced's formatter rewrote it under a dirty buffer,
	// the user kept their edits over a foreign write). No buffer state can
	// match that, so every recomputation answers dirty until the next save
	// or reload re-establishes a baseline. See undo.go's markSaved.
	savedLines []string
	savedKnown bool

	// Mode is "" for a normal text tab and imageMode (= "image") for a
	// read-only image preview. Image tabs reuse the Tab type so the
	// app's tab list, switcher, and modal-routing all just work — the
	// content-mutating methods short-circuit on imageMode and Render
	// delegates to renderImage. See image.go for the render path.
	Mode     string
	Image    image.Image // populated when Mode == imageMode
	ImageFmt string      // "png" / "jpeg" / "gif" — for the status bar

	// Markdown preview state (markdown.go). mdView is a VIEW flag, not a
	// Mode: the buffer, the undo history and the dirty flag stay live
	// underneath, so toggling it off must leave an ordinary editable tab
	// behind. Nothing in the preview path may write to the buffer.
	//
	// MDScroll is the preview's own viewport, deliberately NOT ScrollY —
	// a display row is not a buffer line, so sharing the field would let
	// scrolling the preview silently rewrite the position the edit view
	// gets restored to.
	//
	// mdRows is the cache, keyed by (mdRev, mdWidth) against EditRev and
	// the content width: a resize re-flows, an edit re-renders, and
	// anything else is a hit. mdPendingSync is the toggle asking the
	// next draw to open on the passage the cursor was in — it can only
	// be resolved once a width is known, which is the draw's to know.
	//
	// mdPick is the link Tab stopped at (markdownlinks.go).
	mdView   bool
	MDScroll int
	mdPick   mdLinkPick

	// Soft wrap (softwrap.go). softWrap is a view flag like mdView: the
	// buffer is untouched, only the drawing changes. wrapW is the row width
	// the LAST RENDER wrapped at (0 = not wrapping), cached for the
	// geometry helpers that are not handed a width — Up/Down, the caret's
	// visibility check, the overflow markers' last line — for the annCols
	// reason: they must answer about the frame on screen.
	softWrap bool
	wrapW    int

	// lastContentW / lastViewH are the content width and viewport height
	// the LAST RENDER drew with, cached for the annCols reason: ScrollH
	// runs outside the draw and has to clamp against the frame the user
	// is looking at. Zero means "never rendered", and every reader must
	// treat that as "no opinion" rather than as a width of zero — a
	// clamp derived from it would pin ScrollX at 0 on a tab that has not
	// been painted yet (which is every tab in a unit test).
	lastContentW int
	lastViewH    int

	mdRows        []MDRow
	mdRev         int
	mdWidth       int
	mdValid       bool
	mdPendingSync bool

	// mdPendingTop is a source line, plus one, for the next draw to put at
	// the top of the preview (MDScrollToLine); 0 is none. MDMeasure caps
	// the preview's text width, 0 for the pane's (MDLayout). mdFolds are
	// the collapsible blocks the reader opened or closed, valid for
	// revision mdFoldsRev (markdownfold.go).
	mdPendingTop int
	MDMeasure    int
	mdFolds      map[int]bool
	mdFoldsRev   int

	// Find on the preview (markdownfind.go). mdText is the page's texts at
	// revision mdTextRev, mdTextGen counts their re-readings, and mdFind is
	// the search over them. mdReveal is what the next draw should scroll to, with
	// mdRevealAbove rows at the pane's end covered by a box. mdJumps counts
	// the times something asked for that, so "has a search moved the page"
	// has an answer.
	mdText        *mdTexts
	mdTextRev     int
	mdTextGen     int
	mdFind        mdFind
	mdReveal      mdReveal
	mdRevealAbove int
	mdJumps       int

	// Find state — populated when the user opens the find bar and
	// types a query. The UI layer (App) owns the bar geometry and
	// keystroke routing; the tab owns the query, the resolved match
	// list, and the index of the "current" match so the query
	// survives switching tabs and re-opening the bar.
	FindQuery   string
	FindMatches []Match
	FindIndex   int // -1 = no current match; otherwise an index into FindMatches.
	// FindOpts are the modifiers the match list above was produced under
	// (match case, whole word). It lives on the Tab beside the query for
	// the same reason the query does: the bar can be closed and re-opened,
	// and a match list that outlived the options that built it would paint
	// hits the toggles say are impossible. Write it through
	// SetFindOptions, never directly.
	FindOpts FindOptions

	// IndentUnit is the string the editor inserts when the user presses
	// Tab. Detected on file open (DetectIndent) so the editor matches
	// whatever the file already does — a tab-indented Go file gets a
	// real tab; a 2-space-indented file gets two spaces. Mixed-style
	// files take the dominant signal.
	IndentUnit string

	// DecoSources are external decoration producers (git diff marks,
	// LSP diagnostics, …) consulted on every render, in order, before
	// the built-in selection/find sources. See decoration.go for the
	// span model and merge precedence.
	DecoSources []DecorationSource

	// EditRev counts content mutations — every path that changes what
	// the buffer says (typing, deletes, undo, comment toggle, reload)
	// bumps it. Consumers that need "did the text change since I last
	// looked?" (the LSP didChange debounce) compare against a remembered
	// value instead of diffing the buffer. Deliberately NOT bumped by
	// cursor/selection movement or scrolling — those don't change the
	// document a language server sees.
	EditRev int

	// Ghost is the inline-suggestion overlay (Copilot ghost text), or
	// nil when none is showing. Owned by the app layer — it sets the
	// display form here and clears it on any invalidating event; the
	// Tab only paints it (see ghost.go for the splice mechanism).
	Ghost *GhostText

	// Carets holds the SECONDARY editing points for multi-line editing;
	// the primary one is Cursor/Anchor above. Empty (the common case)
	// means every edit primitive runs its plain single-caret path. See
	// multicaret.go for the fan-out and for why the primary isn't just
	// another entry in this slice.
	Carets []Caret

	// CaretsHidden is the off-phase of the secondary carets' blink: when
	// set, paintCarets draws nothing and the cells show plain text. The
	// app owns the phase (it's the one with an event loop to drive a
	// timer from) — see app/multicaret.go.
	CaretsHidden bool

	// WordHighlight gates the "tint every other instance of the word
	// under the cursor" decoration (wordhl.go). Set from the user
	// config when the tab is opened, and by the ≡ toggle across every
	// open tab — it lives per-tab because DecorationSources are asked
	// per-tab and have no route back to the App.
	WordHighlight bool

	// symbolUses is a server-resolved highlight set and symbolUsesRev the
	// EditRev it was measured against; it is live only while the two
	// still agree. See symbolhl.go.
	symbolUses    []SymbolUse
	symbolUsesRev int

	// lineNotes are end-of-line remarks keyed by line (inlay hints), and
	// lineNotesRev the EditRev they describe. See linenote.go.
	lineNotes    map[int]string
	lineNotesRev int

	// caretNote is the diagnostic message pinned to the caret's line.
	// See linenote.go.
	caretNote caretNote

	// conflictScan memoizes the conflict-marker scan against EditRev.
	// See conflict.go.
	conflictScan conflictCache
	// conflictMarkerSize is the `conflict-marker-size` gitattribute for
	// this file (0 = git's default of 7), set by the app from `git
	// check-attr` — see SetConflictMarkerSize.
	conflictMarkerSize int

	// lensHits are the clickable end-of-line lens buttons as of the LAST
	// RENDER, in render-relative cells — stamped by the paint pass so the
	// hit-test reads exactly what was drawn. See lens.go.
	lensHits []LensHit

	// bookmarks are the tab's bookmarked lines, sorted and unique;
	// bmLines / bmRev are the snapshot of the buffer they were last
	// placed against, which the next reconcile diffs the buffer with.
	// See bookmark.go.
	bookmarks []Bookmark
	bmLines   []string
	bmRev     int

	// undoSuppress is set while a multi-caret fan-out is in flight so
	// the per-caret primitives don't each file their own undo entry —
	// applyAtCarets pushes one snapshot for the whole burst. Nothing
	// else may set it: an unbalanced true silently disables undo.
	undoSuppress bool
}

// NewTab opens path and returns a Tab. If the file does not exist, the tab
// is created with an empty buffer that will be written on first save —
// matching what most editors do when you "open" a brand-new file path.
// When path looks like an image we recognise (PNG / JPEG / GIF), the tab
// is opened in read-only image-preview mode instead of as text.
func NewTab(path string) (*Tab, error) {
	if path != "" && isImageExt(path) {
		return newImageTab(path)
	}
	r := diskRead{ending: lineEndingLF}
	if path != "" {
		var err error
		// Guarded, decoded, and normalised in one place — see fileio.go
		// for what "guarded" refuses and why the endings come back out.
		// The stamp comes from the stat readTextFile takes BEFORE the
		// read: a write racing the open then reads as a change on the
		// next tick, never as the version we loaded. (The old order —
		// read, then stat — could record the racing write's mtime against
		// the older bytes and never notice.)
		r, err = readTextFile(path)
		if err != nil {
			return nil, err
		}
	}
	t := &Tab{
		Path:       path,
		Buffer:     NewBuffer(r.text),
		StyleStale: true,
		BOM:        r.bom,
		LineEnding: r.ending,
		Encoding:   r.encoding,
		// Highlighting cost scales with file size, so past a point it is
		// cheaper — and much better to use — with no colors at all.
		SyntaxOff: len(r.text) > MaxHighlightBytes,
	}
	// A missing file records nothing (zero stamp) — the reconcile loop
	// and the save guards handle "never read" explicitly.
	if r.exists {
		t.recordDisk(r.stamp, r.sum)
	}
	t.IndentUnit = DetectIndent(t.Buffer.Lines, path)
	// Record the on-open buffer state so RevertFile has somewhere to
	// rewind to even after the user has typed away.
	t.initUndo()
	return t, nil
}

// newImageTab decodes path as an image and returns a Tab in image
// preview mode. The buffer is left empty (image tabs ignore it) but
// allocated so any code that pokes at t.Buffer doesn't have to nil-check.
func newImageTab(path string) (*Tab, error) {
	img, format, err := decodeImageFile(path)
	if err != nil {
		return nil, err
	}
	t := &Tab{
		Path:     path,
		Buffer:   NewBuffer(""),
		Mode:     imageMode,
		Image:    img,
		ImageFmt: format,
	}
	if info, statErr := os.Stat(path); statErr == nil {
		t.recordDiskStampOnly(StampOf(info))
	}
	// Capture the empty original snapshot so CanRevert / RevertFile
	// behave sensibly even though image tabs are read-only — they'll
	// just always report "nothing to revert".
	t.initUndo()
	return t, nil
}

// IsImage reports whether the tab is an image-preview, not a text editor.
// Callers use this to skip text-only behaviour (cursor placement, key
// dispatch, save, etc.) without having to know about Mode strings.
func (t *Tab) IsImage() bool {
	return t.Mode == imageMode
}

// DisplayName returns the basename of Path, or "untitled" for unsaved tabs.
func (t *Tab) DisplayName() string {
	if t.Path == "" {
		return "untitled"
	}
	return filepath.Base(t.Path)
}

// Save writes the buffer to disk and clears Dirty. It is an error to call
// Save on an untitled tab — callers should prompt for a path first. Mtime
// is refreshed so the disk-reconcile loop doesn't immediately think the
// file we just wrote was changed by someone else. Image tabs return an
// error since the editor only knows how to read those, not re-encode them.
func (t *Tab) Save() error {
	// Atomic (temp + rename) rather than a truncating in-place write, and
	// re-encoded into the byte form the file arrived in. See fileio.go.
	// An encode refusal (a rune Windows-1252 can't hold, encoding.go)
	// returns BEFORE anything touches the disk; the *UnencodableError is
	// passed up as-is so the app can offer the conversion.
	data, err := t.saveBytes()
	if err != nil {
		return err
	}
	info, err := writeFileAtomic(t.Path, data)
	if err != nil {
		return err
	}
	t.noteSaved(info, data)
	return nil
}

// saveBytes is what a save of t writes, or why it can't be saved.
func (t *Tab) saveBytes() ([]byte, error) {
	if t.IsImage() {
		return nil, fmt.Errorf("image tabs are read-only")
	}
	if t.Path == "" {
		return nil, fmt.Errorf("no path set for tab")
	}
	return t.encode()
}

// noteSaved records that data is now t's file; info is the stat of the file
// as it was written.
func (t *Tab) noteSaved(info os.FileInfo, data []byte) {
	t.Dirty = false
	t.DiskGone = false
	// The disk now holds exactly this buffer — the baseline Undo / Redo /
	// Revert measure Dirty against from here on.
	t.markSaved()
	// The stamp is the WRITTEN file's own stat (taken on the open handle
	// before the rename), not a fresh os.Stat afterwards: a writer that
	// slips in between our rename and a later stat would otherwise have
	// its version recorded as ours. The sum is of the bytes we wrote.
	t.recordDisk(StampOf(info), sumOf(data))
	// Save is a natural logical-step boundary: the next typing burst is
	// clearly a separate intent, so don't let it merge into whatever was
	// in flight before the save.
	t.breakUndoGroup()
}

// readDiskState performs the guarded read every reload path shares:
// readTextFile's size / binary / BOM / line-ending work, plus the stamp
// and content sum the caller records. One implementation, two consumers —
// Reload installs what it returns as the new baseline and ReloadAsEdit
// adopts it as an edit — because a second copy of the guards would drift
// exactly where a user would notice it: a file that grew past
// MaxOpenBytes, or turned binary, while we held it open.
//
// A file that is gone is an error here (unlike NewTab, where a missing
// path is a new file): there is nothing to reload FROM.
func (t *Tab) readDiskState() (diskRead, error) {
	r, err := readTextFile(t.Path)
	if err != nil {
		return diskRead{}, err
	}
	if !r.exists {
		return diskRead{}, &fs.PathError{Op: "stat", Path: t.Path, Err: fs.ErrNotExist}
	}
	return r, nil
}

// Reload re-reads the file from disk into the buffer. Cursor and anchor
// are clamped to the new content (so the user keeps roughly their place
// instead of getting snapped to line 0); ScrollY is left alone and gets
// clamped on the next render. Dirty is cleared and the syntax cache is
// invalidated. Image tabs decode the file again instead of replacing
// the text buffer.
//
// It re-seeds the baseline, so it is the answer when the DISK is the
// authority: the user asked for the file back, or an external writer
// replaced it (via ReloadUndoable). A rewrite ced itself caused goes
// through ReloadAsEdit instead — see that method for why the difference
// matters.
func (t *Tab) Reload() error {
	if t.Path == "" {
		return fmt.Errorf("no path set for tab")
	}
	if t.IsImage() {
		img, format, err := decodeImageFile(t.Path)
		if err != nil {
			return err
		}
		info, err := os.Stat(t.Path)
		if err != nil {
			return err
		}
		t.Image = img
		t.ImageFmt = format
		t.recordDiskStampOnly(StampOf(info))
		t.DiskGone = false
		return nil
	}
	// Same guards and decoding as the open path: a file can grow past the
	// limit, turn binary, or change its line endings while we hold it
	// open, and a reload is exactly when we'd find out.
	r, err := t.readDiskState()
	if err != nil {
		return err
	}
	text := r.text
	t.Buffer = NewBuffer(text)
	t.BOM = r.bom
	t.LineEnding = r.ending
	// Re-detected, not sticky: the disk is the authority here, and a
	// file someone converted to UTF-8 behind us must stop being written
	// back as Windows-1252 (and the reverse).
	t.Encoding = r.encoding
	t.Cursor = t.Buffer.Clamp(t.Cursor)
	t.Anchor = t.Cursor // drop any selection — line indices may have shifted.
	t.Carets = nil      // …and with them every secondary caret, for the same reason.
	t.Dirty = false
	t.DiskGone = false
	t.recordDisk(r.stamp, r.sum)
	// Re-evaluated, not sticky: a file that grew past the limit while we
	// held it open should stop highlighting, and one that shrank should
	// start again.
	t.SyntaxOff = len(text) > MaxHighlightBytes
	t.InvalidateStyles()
	t.cursorMoved = true
	t.EditRev++
	// Reload re-establishes "what's on disk" as the new baseline. Any
	// prior undo history is meaningless now (the line indices may have
	// shifted, and the user explicitly asked to take the disk version),
	// so reset both stacks and the revert anchor.
	t.initUndo()
	return nil
}

// ReloadUndoable is Reload with an escape hatch: the buffer as it stood
// *before* the reload is re-filed onto the (freshly reset) undo stack,
// so a single Undo brings the user's version back.
//
// It exists for the two moments where the editor replaces the user's
// text with the disk's on the editor's own initiative rather than the
// user's — the reconcile tick silently reloading a clean tab, and the
// clobber prompt's "Take disk" (app/reconcile.go). Both are only
// defensible if they are reversible.
//
// Ordering matters, and it is the opposite of the intuitive one:
//
//	capture "mine"  →  Reload (initUndo makes DISK the revert anchor)
//	                →  push "mine" on top of that anchor
//
// so the stack reads baseline=disk, one-step-back=mine. Undo then
// restores the user's text and, because Dirty is recomputed against the
// new (disk) anchor, correctly marks the tab dirty again — it now
// differs from the file. Redo returns to the disk version.
//
// Image tabs and pathless tabs have nothing to snapshot, so they simply
// forward to Reload.
func (t *Tab) ReloadUndoable() error {
	if t.Path == "" || t.IsImage() || t.Buffer == nil {
		return t.Reload()
	}
	before := t.captureSnapshot()
	if err := t.Reload(); err != nil {
		return err // buffer untouched; nothing to unwind.
	}
	// Reload just reset the history (initUndo: the disk's text is the
	// checkpoint), so the step from "mine" to "disk" is filed directly,
	// already settled: its hunks are exactly what one Undo puts back, and
	// its after-state is the buffer undoBase now holds.
	after := t.bufferLines()
	t.pushUndoEntry(undoStep{
		hunks:        lineHunks(before.Lines, after),
		cursorBefore: before.Cursor, anchorBefore: before.Anchor,
		cursorAfter: t.Cursor, anchorAfter: t.Anchor,
		beforeLen: len(before.Lines), afterLen: len(after),
	})
	return nil
}

// ReloadAsEdit re-reads the file and adopts it as an EDIT rather than as a
// new baseline: ONE structural undo step, and the history underneath it is
// left completely intact.
//
// It is the third member of the Reload family, and the distinction between
// the three is the whole reason this exists:
//
//	Reload          the USER asked for the disk version — history is
//	                meaningless, so initUndo resets both stacks and the
//	                revert anchor.
//	ReloadUndoable  a FOREIGN writer changed the file and the editor took
//	                it on the user's behalf — same reset, but the user's
//	                text is left one Undo away because taking it silently
//	                is only defensible if it's reversible.
//	ReloadAsEdit    CED'S OWN WRITE coming back — format-on-save's
//	                `gofmt -w`, a plugin's in-place rewrite. Nothing about
//	                the file became a new baseline; the editor rewrote the
//	                user's own text while they were still working on it,
//	                so it is an edit like any other and the history it sits
//	                on top of must survive.
//
// That last case is what auto-save turned into a bug: with the formatter
// running on every idle pause, a plain Reload wiped the undo stack every
// couple of seconds and undo appeared to be broken.
//
// Returns whether the buffer actually changed. An unchanged file — the
// common case, since gofmt on already-formatted code rewrites nothing —
// files NO undo entry and bumps no EditRev, which is what keeps the
// repeating background runs from filling the stack with no-op steps.
func (t *Tab) ReloadAsEdit() (changed bool, err error) {
	// Nothing to snapshot: an image tab holds no text history, and a
	// pathless tab has no file to re-read. Same delegation ReloadUndoable
	// makes, so the three entry points can't disagree about the edges.
	if t.Path == "" || t.IsImage() || t.Buffer == nil {
		return false, t.Reload()
	}
	// Same guards and decoding as the open path (see readDiskState): a
	// file can grow past the limit or turn binary while we hold it open,
	// and there is no reason a formatter's output gets a weaker check than
	// a user's. A failure leaves the buffer and the history untouched —
	// ReloadUndoable's "nothing to unwind" contract.
	r, err := t.readDiskState()
	if err != nil {
		return false, err
	}
	text, bom, ending, enc := r.text, r.bom, r.ending, r.encoding
	// The write is ours either way, so the tab adopts its stamp whether or
	// not the bytes moved. Skipping this on the unchanged path would leave
	// the tab looking like "someone else wrote your file" to the reconcile
	// tick and the save guard (app/reconcile.go).
	t.recordDisk(r.stamp, r.sum)
	t.DiskGone = false
	if t.Buffer.String() == text {
		// Encoding can still have been normalised out from under us even
		// when the text matches, so those are adopted too — but nothing
		// user-visible changed, so no undo step and no EditRev bump.
		// The encoding is one of those: a tool that rewrote a
		// Windows-1252 file as UTF-8 with the same text leaves a file the
		// next save must write as UTF-8.
		t.BOM, t.LineEnding, t.Encoding = bom, ending, enc
		// The disk was just read and equals the buffer, so it is a known
		// baseline even though nothing moved.
		t.markSaved()
		return false, nil
	}

	// The view is captured BEFORE the swap and put back after. RestoreView
	// rather than assigning the cursor directly, because the scroll offset
	// is part of what's being preserved — every other cursor write sets
	// cursorMoved, which would have the next Render scroll the viewport to
	// the caret and undo the point of capturing it.
	cursor, anchor := t.Cursor, t.Anchor
	scrollY, scrollX := t.ScrollY, t.ScrollX

	// One structural snapshot, then the Buffer is written directly — the
	// ApplyMultiEdit shape (multiedit.go). That is how this stays exactly
	// one undo step WITHOUT touching undoSuppress, which belongs to the
	// multi-caret fan-out alone. pushUndo also invalidates redo, which is
	// correct: this is a new edit.
	t.pushUndo(undoGroupStructural)
	// Secondary carets were positioned against the text being replaced.
	t.Carets = nil
	t.Buffer = NewBuffer(text)
	t.BOM, t.LineEnding, t.Encoding = bom, ending, enc
	// The buffer matches the file again, so the tab is clean — an
	// auto-save that re-wrote it a moment later would be writing the same
	// bytes back. The formatted text becomes the saved baseline, so an
	// Undo from here recomputes Dirty against it and correctly marks the
	// tab dirty: the user just asked for text the file no longer holds.
	t.Dirty = false
	t.markSaved()
	// Re-evaluated, not sticky — same reasoning as Reload.
	t.SyntaxOff = len(text) > MaxHighlightBytes
	// Structural by definition: a reformat moves lines, so the style grid's
	// rows no longer line up with the buffer's. This is the InvalidateStyles
	// default the syntax layer asks of any mutator that can't prove
	// otherwise.
	t.InvalidateStyles()
	t.EditRev++
	t.RestoreView(cursor, anchor, scrollY, scrollX)
	return true, nil
}

// HasSelection reports whether the tab currently has a non-empty selection.
func (t *Tab) HasSelection() bool {
	return t.Cursor != t.Anchor
}

// SelectionText returns the currently selected text, or "" if nothing is
// selected. The text is always returned in document order. With
// secondary carets active every caret's selection is included, joined by
// newlines — copying a column of matches should yield the column.
func (t *Tab) SelectionText() string {
	if t.HasCarets() {
		return t.CaretText()
	}
	if !t.HasSelection() {
		return ""
	}
	return t.Buffer.Substring(t.Anchor, t.Cursor)
}

// DeleteSelection removes the selected range at every caret and
// collapses each cursor to the start of its selection. A no-op where
// nothing is selected.
func (t *Tab) DeleteSelection() {
	t.applyAtCarets(true, t.deleteSelectionAt)
}

// deleteSelectionAt is the single-caret core of DeleteSelection. The
// other primitives call THIS rather than the exported wrapper — they're
// already running inside a fan-out, and re-entering it would visit every
// caret once per caret.
func (t *Tab) deleteSelectionAt() {
	if t.IsImage() || !t.HasSelection() {
		return
	}
	// Selection deletes are always their own undo step — they can wipe
	// out a lot in one stroke, and merging them into adjacent typing
	// would make the next undo recover content the user thought was
	// just-deleted.
	t.pushUndo(undoGroupStructural)
	// Captured (and ordered) before the mutation: the style patch below
	// needs the range as it was, and DeleteRange returns only the merge
	// point. Clamped for the same reason DeleteRange clamps — an
	// out-of-range column would simply fail the patch and cost a re-lex.
	from, to := PosOrdered(t.Buffer.Clamp(t.Anchor), t.Buffer.Clamp(t.Cursor))
	pos := t.Buffer.DeleteRange(t.Anchor, t.Cursor)
	t.Cursor = pos
	t.Anchor = pos
	t.Dirty = true
	t.stylesAfterDelete(from, to)
	t.cursorMoved = true
	t.EditRev++
}

// InsertString inserts s at every caret (replacing any selection first)
// and advances each cursor past the inserted text. Always recorded as a
// structural undo step — pasted text or "\n" presses shouldn't merge
// with the surrounding typing burst. No-op on image tabs.
func (t *Tab) InsertString(s string) {
	t.applyAtCarets(true, func() { t.insertStringAt(s) })
}

// insertStringAt is the single-caret core of InsertString.
func (t *Tab) insertStringAt(s string) {
	if t.IsImage() {
		return
	}
	if t.HasSelection() {
		// deleteSelectionAt records its own structural step. Don't push a
		// second one here or the user would have to undo twice to get
		// back to the pre-paste-with-selection state.
		t.deleteSelectionAt()
	} else {
		t.pushUndo(undoGroupStructural)
	}
	at := t.Cursor
	t.Cursor = t.Buffer.InsertString(t.Cursor, s)
	t.Anchor = t.Cursor
	t.Dirty = true
	t.stylesAfterInsert(at, s)
	t.cursorMoved = true
	t.EditRev++
}

// InsertRune inserts a single typed character at every caret. Coalesces
// with adjacent runes inside the undo window so a typed word collapses
// into a single undo step rather than one entry per keystroke. No-op
// on image tabs.
func (t *Tab) InsertRune(r rune) {
	t.applyAtCarets(true, func() { t.insertRuneAt(r) })
}

// insertRuneAt is the single-caret core of InsertRune.
func (t *Tab) insertRuneAt(r rune) {
	if t.IsImage() {
		return
	}
	if t.HasSelection() {
		// First-rune-after-selection: let deleteSelectionAt capture the
		// pre-state, then run the insert without a second push.
		t.deleteSelectionAt()
	} else {
		t.pushUndo(undoGroupTyping)
	}
	at := t.Cursor
	t.Cursor = t.Buffer.InsertString(t.Cursor, string(r))
	t.Anchor = t.Cursor
	t.Dirty = true
	t.stylesAfterInsert(at, string(r))
	t.cursorMoved = true
	t.EditRev++
}

// Backspace deletes the character before every caret (or its selection
// if any). Coalesces with adjacent backspaces inside the undo window.
// No-op on image tabs.
func (t *Tab) Backspace() {
	t.applyAtCarets(true, t.backspaceAt)
}

// backspaceAt is the single-caret core of Backspace.
func (t *Tab) backspaceAt() {
	if t.IsImage() {
		return
	}
	if t.HasSelection() {
		t.deleteSelectionAt()
		return
	}
	if t.Cursor.Line == 0 && t.Cursor.Col == 0 {
		return
	}
	t.pushUndo(undoGroupBackspace)
	var prev Position
	if t.Cursor.Col == 0 {
		prev.Line = t.Cursor.Line - 1
		prev.Col = len([]rune(t.Buffer.Lines[prev.Line]))
	} else {
		prev = Position{Line: t.Cursor.Line, Col: t.Cursor.Col - 1}
	}
	end := t.Cursor
	t.Cursor = t.Buffer.DeleteRange(prev, t.Cursor)
	t.Anchor = t.Cursor
	t.Dirty = true
	t.stylesAfterDelete(prev, end)
	t.cursorMoved = true
	t.EditRev++
}

// Delete removes the character after every caret (or its selection if
// any). Coalesces with adjacent forward-deletes inside the undo window.
// No-op on image tabs.
func (t *Tab) Delete() {
	t.applyAtCarets(true, t.deleteAt)
}

// deleteAt is the single-caret core of Delete.
func (t *Tab) deleteAt() {
	if t.IsImage() {
		return
	}
	if t.HasSelection() {
		t.deleteSelectionAt()
		return
	}
	end := t.Buffer.EndPos()
	if t.Cursor == end {
		return
	}
	t.pushUndo(undoGroupDelete)
	var next Position
	line := []rune(t.Buffer.Lines[t.Cursor.Line])
	if t.Cursor.Col >= len(line) {
		next = Position{Line: t.Cursor.Line + 1, Col: 0}
	} else {
		next = Position{Line: t.Cursor.Line, Col: t.Cursor.Col + 1}
	}
	start := t.Cursor
	t.Cursor = t.Buffer.DeleteRange(t.Cursor, next)
	t.Anchor = t.Cursor
	t.Dirty = true
	t.stylesAfterDelete(start, next)
	t.cursorMoved = true
	t.EditRev++
}

// MoveCursor shifts every caret by (dLine, dCol). When extend is true
// the anchors are left in place so the user is extending a selection.
// Arrow keys move the whole caret set on purpose — placing carets and
// then pressing End is how a column of edits gets lined up.
func (t *Tab) MoveCursor(dLine, dCol int, extend bool) {
	t.applyAtCarets(false, func() { t.moveCursorAt(dLine, dCol, extend) })
}

// moveCursorAt is the single-caret core of MoveCursor.
func (t *Tab) moveCursorAt(dLine, dCol int, extend bool) {
	// Wrapped, a vertical step is a display ROW, not a buffer line — see
	// moveVisualRows. Only the pure vertical case: no caller combines the
	// two axes, and a diagonal in row units would have no obvious meaning.
	if t.wrapW > 0 && dLine != 0 && dCol == 0 {
		t.moveVisualRows(dLine, t.wrapW)
		if !extend {
			t.Anchor = t.Cursor
		}
		t.cursorMoved = true
		t.breakUndoGroup()
		return
	}
	cur := t.Cursor
	if dLine != 0 {
		cur.Line += dLine
		if cur.Line < 0 {
			cur.Line = 0
		}
		if cur.Line >= t.Buffer.LineCount() {
			cur.Line = t.Buffer.LineCount() - 1
		}
		runes := []rune(t.Buffer.Lines[cur.Line])
		if cur.Col > len(runes) {
			cur.Col = len(runes)
		}
	}
	if dCol != 0 {
		cur.Col += dCol
		if cur.Col < 0 {
			// Wrap to the end of the previous line.
			if cur.Line > 0 {
				cur.Line--
				cur.Col = len([]rune(t.Buffer.Lines[cur.Line]))
			} else {
				cur.Col = 0
			}
		} else {
			runes := []rune(t.Buffer.Lines[cur.Line])
			if cur.Col > len(runes) {
				if cur.Line < t.Buffer.LineCount()-1 {
					cur.Line++
					cur.Col = 0
				} else {
					cur.Col = len(runes)
				}
			}
		}
	}
	t.Cursor = cur
	if !extend {
		t.Anchor = cur
	}
	t.cursorMoved = true
	// Cursor moved on the user's explicit command — close any open
	// coalescing window so the next typing burst is a fresh undo step.
	t.breakUndoGroup()
}

// MoveCursorTo sets the cursor to a specific buffer position. Position is
// clamped within the buffer; extend=true preserves the selection anchor.
//
// Any explicit jump — a click, a find hit, a definition jump — DROPS the
// secondary carets. The user pointed at one place; leaving carets behind
// somewhere off-screen would make the next keystroke edit text they
// aren't looking at. Alt+click, which adds a caret instead of moving to
// one, goes through AddCaretAt and never reaches here.
func (t *Tab) MoveCursorTo(p Position, extend bool) {
	t.Carets = nil
	p = t.Buffer.Clamp(p)
	t.Cursor = p
	if !extend {
		t.Anchor = p
	}
	t.cursorMoved = true
	t.breakUndoGroup()
}

// MoveLineHome moves every caret to column 0 of its own line.
func (t *Tab) MoveLineHome(extend bool) {
	t.applyAtCarets(false, func() {
		t.Cursor.Col = 0
		if !extend {
			t.Anchor = t.Cursor
		}
		t.cursorMoved = true
		t.breakUndoGroup()
	})
}

// MoveLineEnd moves every caret to the last column of its own line —
// the gesture that turns a column of carets into "append to each of
// these lines".
func (t *Tab) MoveLineEnd(extend bool) {
	t.applyAtCarets(false, func() {
		t.Cursor.Col = len([]rune(t.Buffer.Lines[t.Cursor.Line]))
		if !extend {
			t.Anchor = t.Cursor
		}
		t.cursorMoved = true
		t.breakUndoGroup()
	})
}

// SelectAll selects the entire buffer (anchor at start, cursor at end).
// Secondary carets are dropped — one selection spanning everything is
// what the user asked for, and extra carets inside it would each edit
// the same range.
func (t *Tab) SelectAll() {
	t.Carets = nil
	t.Anchor = Position{Line: 0, Col: 0}
	t.Cursor = t.Buffer.EndPos()
	t.cursorMoved = true
	t.breakUndoGroup()
}

// lineSelection is the range SelectLine puts on a line: the whole line
// INCLUDING its line break, as (anchor, cursor). The selection runs
// BACKWARDS — anchor at the start of the next line, caret at the start
// of this one:
//
//	line 4:  │func helper() int {⏎     ← caret (4,0) … selection …
//	line 5:  │    return 42                anchor (5,0)
//
// Why backwards: every "this line" verb reads the CARET's line (the
// right-click Add bookmark / Copy reference rows, ≡ Nav Toggle bookmark,
// the caret-line highlight), and a right-click inside a selection keeps
// it rather than moving the caret. A forward range (VS Code's) parks the
// caret on the NEXT line, so right-clicking the selected line's number
// would bookmark the line below it. Copy / Cut / typing see the same
// text either way. Line-range verbs (toggle comment, send to agent)
// already drop a selection end sitting at column 0 of a later line.
//
// The last line has no break to take, so it runs to the end of its
// text; an empty last line gives an empty range (nothing to select).
func (t *Tab) lineSelection(line int) (anchor, cursor Position) {
	cursor = Position{Line: line, Col: 0}
	if line+1 < t.Buffer.LineCount() {
		return Position{Line: line + 1, Col: 0}, cursor
	}
	return Position{Line: line, Col: len([]rune(t.Buffer.Lines[line]))}, cursor
}

// SelectLine selects line `line` whole (see lineSelection for the shape
// and why the caret sits at the line's START). Secondary carets drop, as
// for any explicit jump. Reports false — and changes nothing — for a
// line outside the buffer or one with nothing to select (an empty last
// line).
func (t *Tab) SelectLine(line int) bool {
	if t.Buffer == nil || line < 0 || line >= t.Buffer.LineCount() {
		return false
	}
	anchor, cursor := t.lineSelection(line)
	if anchor == cursor {
		return false
	}
	t.Carets = nil
	t.Anchor, t.Cursor = anchor, cursor
	t.cursorMoved = true
	t.breakUndoGroup()
	return true
}

// LineSelected reports whether the selection is EXACTLY line `line`
// whole, as SelectLine leaves it — in either direction, so a selection
// dragged or shift-arrowed over the same span counts too. A selection
// that merely covers the line among others does not: the caller toggles
// on this, and "toggle" means undoing its own SelectLine.
func (t *Tab) LineSelected(line int) bool {
	if t.Buffer == nil || line < 0 || line >= t.Buffer.LineCount() || !t.HasSelection() {
		return false
	}
	anchor, cursor := t.lineSelection(line)
	selStart, selEnd := PosOrdered(t.Anchor, t.Cursor)
	lineStart, lineEnd := PosOrdered(anchor, cursor)
	return selStart == lineStart && selEnd == lineEnd
}

// RestoreView puts the cursor, the selection anchor, and both scroll
// offsets back to a state captured earlier — the "abort a peek"
// primitive, used by the Find-all popup when Esc means "put me back".
//
// It is deliberately NOT MoveCursorTo. Every other cursor write sets
// cursorMoved so the next Render scrolls the cursor into view; a restore
// wants the opposite, because the captured scroll is part of what's
// being restored. A user who had wheeled away from their own cursor
// before peeking must get that view back, not a viewport yanked to the
// cursor. Clearing the flag also swallows any pending move the peek
// itself armed. Positions are clamped: a background reload can shrink
// the buffer while a peek is open.
func (t *Tab) RestoreView(cursor, anchor Position, scrollY, scrollX int) {
	if t.Buffer == nil {
		return
	}
	t.Cursor = t.Buffer.Clamp(cursor)
	t.Anchor = t.Buffer.Clamp(anchor)
	t.ScrollY, t.ScrollX = scrollY, scrollX
	t.cursorMoved = false
	t.jumpReveal = false
	t.mdReveal = mdRevealNone
}

// CursorLineVisible reports whether the cursor's line falls inside a
// viewH-row viewport at the current scroll offset. Callers that want to
// scroll only when they have to (CenterOnCursor's "off-screen only"
// rule) ask this first, rather than each re-deriving the window bounds.
func (t *Tab) CursorLineVisible(viewH int) bool {
	if viewH <= 0 || t.Cursor.Line < t.ScrollY {
		return false
	}
	// Wrapped, the lines above the caret may take several rows each, so
	// "on screen" is a row count rather than a line difference.
	if t.wrapW > 0 {
		return t.wrapRowsBefore(t.ScrollY, t.Cursor.Line, t.wrapW, viewH) < viewH
	}
	return t.Cursor.Line < t.ScrollY+viewH
}

// CenterOnCursor scrolls the viewport so the cursor's LINE sits in the
// middle of a viewH-row view instead of merely being on screen — the
// "peek at this" counterpart to EnsureVisible, used by the Find-all
// popup to land an off-screen hit with context on both sides of it.
// Unconditional by design: whether a line already on screen is worth
// re-centering is the caller's policy, not this primitive's (see
// CursorLineVisible).
//
// Two details it must keep. Horizontal scroll goes through EnsureVisible
// rather than a second copy of the column rule — centering is a vertical
// idea and a long line still has to bring its match into view. And the
// cursorMoved flag is CLEARED afterwards (the RestoreView rationale):
// leaving it set would let the next Render run EnsureVisible over the
// top of the centering, which minimally-scrolls the line straight back
// to an edge.
//
// Near the top of a file the line simply can't be centered, so it sits
// wherever ScrollY 0 puts it; near the bottom, Render's clampScroll has
// the last word — its overscroll allowance (half a view) is exactly
// enough to keep centering honest down to the final line.
func (t *Tab) CenterOnCursor(viewW, viewH int) {
	if viewH <= 0 {
		return
	}
	t.EnsureVisible(viewW, viewH)
	if ww := t.wrapWidthFor(viewW); ww > 0 {
		t.centerOnCursorWrapped(ww, viewH)
	} else {
		t.ScrollY = t.Cursor.Line - viewH/2
	}
	if t.ScrollY < 0 {
		t.ScrollY = 0
	}
	t.cursorMoved = false
	t.jumpReveal = false // centered already carries more context than the margin
}

// gutterCols is the full width to the left of the code: the line
// numbers, plus an annotation column when a source asked for one. Every
// piece of arithmetic that converts between buffer columns and screen
// cells goes through it, so a column that exists on screen is a column
// the caret math, the scrolling and the hit-test all know about.
//
// The line numbers keep their anchor at the editor's left edge — the
// annotation column opens between them and the mark cell, so switching
// it on does not slide the one column a reader navigates by.
//
//	│  1 │ a3f2c1 rohan  3d │▎│ func main() {
//	└ gutterWidth ┘└ annCols ┘└ mark
func (t *Tab) gutterCols() int { return gutterWidth + t.annCols }

// AnnotationCols reports the annotation column as a half-open range of
// cell offsets [start, end) inside the tab's render rect, as of the last
// render. start == end means there is no column right now.
//
// It exists so a click on an annotation can be given its own verb: the
// app owns the mouse router but must not re-derive where the column
// went, which is the same argument that made the hover tooltip ask
// PosScreenCell where a rune landed instead of recomputing the gutter.
func (t *Tab) AnnotationCols() (start, end int) {
	return gutterWidth, gutterWidth + t.annCols
}

// EnsureVisible scrolls the viewport so the cursor is on screen. The
// caller passes the editor area's width and height because the Tab itself
// doesn't know its render rect.
func (t *Tab) EnsureVisible(viewW, viewH int) {
	if ww := t.wrapWidthFor(viewW); ww > 0 {
		t.ensureVisibleWrapped(ww, viewH)
		if t.ScrollY < 0 {
			t.ScrollY = 0
		}
		return
	}
	contentW := viewW - t.gutterCols() - 1
	if contentW < 1 {
		contentW = 1
	}
	if t.Cursor.Line < t.ScrollY {
		t.ScrollY = t.Cursor.Line
	}
	if t.Cursor.Line >= t.ScrollY+viewH {
		t.ScrollY = t.Cursor.Line - viewH + 1
	}
	line := ""
	if t.Cursor.Line >= 0 && t.Cursor.Line < len(t.Buffer.Lines) {
		line = t.Buffer.Lines[t.Cursor.Line]
	}
	t.ScrollX = scrollXToShow(line, t.ScrollX, t.Cursor.Col, contentW)
	if t.ScrollY < 0 {
		t.ScrollY = 0
	}
	if t.ScrollX < 0 {
		t.ScrollX = 0
	}
}

// Render draws the editor's content (line numbers, code with syntax
// highlighting, selection, cursor) into the rectangle (x, y, w, h).
// Image tabs delegate to renderImage instead of drawing text.
func (t *Tab) Render(scr tcell.Screen, th theme.Theme, x, y, w, h int) {
	// The lens hit rects describe ONE frame. Cleared before any early
	// return, so a preview or an image frame can never leave clickable
	// buttons behind from the source view it replaced (lens.go).
	t.lensHits = t.lensHits[:0]
	if t.IsImage() {
		t.renderImage(scr, th, x, y, w, h)
		return
	}
	// The markdown preview is a second way to draw the SAME buffer, so
	// it branches here rather than replacing the tab. A window too narrow
	// to lay a document out falls through to the source instead of
	// painting an empty pane — the view degrades, the file is still
	// readable, and nothing about the tab has changed underneath.
	if t.mdView {
		_, mdWidth := t.MDLayout(w)
		if rows := t.MarkdownRows(th, mdWidth); rows != nil {
			t.renderMarkdown(scr, th, x, y, w, h, rows)
			return
		}
	}
	// Re-lex only when it's actually due — syntax.go's settle policy keeps
	// a typing burst from paying the O(file) Chroma cost per keystroke,
	// and paints from a patched grid until the buffer goes quiet.
	// Only a small buffer is lexed here; a big one is lexed off the loop
	// by the app (BeginAsyncLex), and until it answers this frame paints
	// the grid it has (N-128) — patched rows, or rows an unpatched edit
	// realigned by content (N-149).
	if t.needsRelex() && t.lexInline() {
		t.installClasses(HighlightClasses(t.Path, t.Buffer.String()))
	}
	// The wrap width is measured before anything reads it: EnsureVisible
	// below scrolls in row units when it is set. A wrapped view has no
	// horizontal scroll, whatever a stale restore or a wheel left behind.
	t.wrapW = t.wrapWidthFor(w)
	if t.wrapW > 0 {
		t.ScrollX = 0
	}
	// Only re-center on the cursor if the cursor moved this tick. Doing it
	// every render fights the user when they scroll with the wheel.
	// A jump (find hit, definition, nav retrace) reveals with a context
	// margin so it doesn't land on the very top or bottom row; ordinary
	// motion keeps the minimal scroll (jumpmargin.go).
	if t.cursorMoved {
		if t.jumpReveal {
			t.EnsureVisibleMargin(w, h, JumpMargin)
		} else {
			t.EnsureVisible(w, h)
		}
		t.cursorMoved = false
	}
	t.jumpReveal = false
	t.clampScroll(h)

	bg := th.BG
	bgStyle := tcell.StyleDefault.Background(bg).Foreground(th.Text)
	// The syntax grid holds classes; this frame's theme turns them into
	// styles (twelve of them — built per frame, which is what lets a theme
	// switch skip the re-lex).
	pal := NewSynPalette(th, bgStyle)

	// Paint the entire editor rectangle with the base background first so
	// any cells we don't draw (short lines, blank rows) still get themed.
	for cy := y; cy < y+h; cy++ {
		for cx := x; cx < x+w; cx++ {
			scr.SetContent(cx, cy, ' ', nil, bgStyle)
		}
	}

	// Collect decoration spans and gutter marks for the visible window
	// once per frame; the row loop below merges them over the syntax
	// grid. Selection and find highlighting arrive through here too —
	// they're the built-in sources (see decoration.go).
	spans, marks := t.collectDecorations(th, t.ScrollY, t.ScrollY+h-1)
	markByLine := make(map[int]GutterMark, len(marks))
	for _, mk := range marks {
		// Map overwrite = "latest source wins", the same precedence rule
		// spans use.
		markByLine[mk.Line] = mk
	}

	// The annotation column, if a source wants one and the window can
	// afford it. Measured here — beside the decorations, from the same
	// window — and cached on the tab so the geometry helpers answer
	// about what was actually painted. See annCols.
	annW, annByLine := t.collectAnnotations(th, t.ScrollY, t.ScrollY+h-1)
	if annW > 0 && w-gutterWidth-1-annW < annMinContent {
		annW, annByLine = 0, nil
	}
	t.annCols = annW
	// The annotation column is only settled now, and it moves the content
	// edge — so the wrap width is re-derived against it, or a column that
	// switched on this frame would wrap rows one annotation too wide.
	t.wrapW = t.wrapWidthFor(w)

	contentX := x + t.gutterCols() + 1
	contentW := w - t.gutterCols() - 1
	if contentW < 1 {
		contentW = 1
	}
	// Cached for ScrollH's clamp, which runs off the draw. See the field.
	t.lastContentW, t.lastViewH = contentW, h

	// The walk is by LINE, and each line paints one or more screen rows:
	// exactly one unwrapped, as many as wrapStarts laid out under soft
	// wrap. `row` is the screen row the next painted row lands on, so the
	// loop ends at whichever runs out first — the viewport or the buffer.
	liveNotes := t.LiveLineNotes()
	// Whole-row tints and end-of-line buttons, gathered once per frame
	// from the same window as the spans (decoration.go, lens.go). Both
	// are nil on a tab no source cares about, which is nearly all of them.
	washes := t.collectLineWashes(th, t.ScrollY, t.ScrollY+h-1)
	lenses := t.collectLenses(th, t.ScrollY, t.ScrollY+h-1)
	srcNotes := t.collectNotes(th, t.ScrollY, t.ScrollY+h-1)
	caretLines := t.caretLineSet()
	// Bookmarks are reconciled against the buffer here, once per frame,
	// so an edit that moved them is reflected in the very frame it lands
	// in (bookmark.go).
	marked := t.bookmarkLineSet()
	row := 0
	for lineIdx := t.ScrollY; row < h && lineIdx < t.Buffer.LineCount(); lineIdx++ {
		isCursorLine := lineIdx == t.Cursor.Line

		// Pick the row background — a hair lighter on the cursor's line so
		// the eye can catch where the caret is from across the screen.
		// Every row of a wrapped cursor line takes it: the highlight is
		// about the LINE, and lighting one fragment would read as a
		// selection of that fragment.
		lineBg := bg
		if isCursorLine {
			lineBg = th.LineHL
		}
		// A wash owns the whole row, caret line included — the source
		// picks a caret-line variant itself when it wants one.
		if c, ok := washes[lineIdx]; ok {
			lineBg = c
		}
		lineBgStyle := tcell.StyleDefault.Background(lineBg).Foreground(th.Text)

		// Line content: effective styles first, then the paint walk.
		// We walk from the start of the line so tab stops anchor to col 0
		// — a tab one cell into the line still expands to the next stop,
		// not the next-stop-from-the-scroll-offset. ScrollX skips runes;
		// the visual column we paint at is rune-walked from there.
		var classes []SynClass
		if lineIdx < len(t.Classes) {
			classes = t.Classes[lineIdx]
		}
		// Each rune's final style is resolved up front — syntax + row
		// bg, then span deltas in precedence order — so the paint loop
		// below stays a straight walk (it already has tab-stop
		// bookkeeping to carry). But only for the runes a row SHOWS
		// (N-130): converting and styling the whole line cost 14 ms and
		// 84MB of garbage per frame on a 1MB minified line, every frame.
		//
		//	unwrapped, no ghost ─► no []rune at all: lineWindow walks the
		//	                       string to the viewport, styles cover
		//	                       just [ScrollX, hi)
		//	wrapped ─────────────► []rune for the layout (wrapStarts needs
		//	                       it), styles per painted row
		//	ghost text here ─────► the whole line, as before: the splice
		//	                       needs it, and the caret's line is short
		line := t.Buffer.Lines[lineIdx]
		ghostHere := t.Ghost != nil && t.Ghost.Pos.Line == lineIdx
		fast := t.wrapW == 0 && !ghostHere
		var runes []rune
		var rowStyles []tcell.Style // styles of runes [styleBase, styleBase+len)
		styleBase := 0
		lineLen := 0
		// paintEnd bounds the paint walk in the fast path: the first rune
		// past the viewport. fastOverflow says such a rune exists.
		paintEnd, fastOverflow := 0, false
		if fast {
			lineLen = utf8.RuneCountInString(line)
			_, paintEnd, fastOverflow = lineWindow(line, t.ScrollX, contentW)
			styleBase = min(t.ScrollX, lineLen)
			rowStyles = lineStylesFor(lineIdx, lineLen, styleBase, paintEnd, classes, pal, bgStyle, lineBg, spans)
		} else {
			runes = []rune(line)
			lineLen = len(runes)
			if ghostHere {
				rowStyles = lineStylesFor(lineIdx, lineLen, 0, lineLen, classes, pal, bgStyle, lineBg, spans)
				// Inline-suggestion ghost text: splice the dimmed proposal
				// into the cursor row AFTER spans resolve, so decoration
				// precedence is untouched and the paint walk below (tab
				// stops, ScrollX, overflow arrows) handles the widened row
				// with zero ghost awareness. See ghost.go for why this
				// isn't a DecorationSource.
				ghostStyle := tcell.StyleDefault.Background(lineBg).
					Foreground(th.Muted).Attributes(tcell.AttrItalic)
				runes, rowStyles = t.ghostOverlay(lineIdx, runes, rowStyles, ghostStyle)
				lineLen = len(runes)
			}
		}

		// The rows this line paints. Unwrapped there is one, and it starts
		// wherever ScrollX says; wrapped, wrapStarts decides — laid out
		// over the SPLICED runes, which is the same input wrapLayout hands
		// the geometry helpers, so the paint and a click agree.
		starts := []int{t.ScrollX}
		if t.wrapW > 0 {
			starts = wrapStarts(runes, t.wrapW)
		}

		for seg := 0; seg < len(starts) && row < h; seg++ {
			cy := y + row
			row++
			from := starts[seg]
			to := wrapRowEnd(starts, seg, lineLen)
			lastRow := seg == len(starts)-1
			// A wrapped row (no ghost on its line) styles just its own
			// span; the ghost path styled the whole line above.
			if !fast && !ghostHere {
				rowStyles = lineStylesFor(lineIdx, lineLen, from, to, classes, pal, bgStyle, lineBg, spans)
				styleBase = from
			}

			// Re-paint this row with its (possibly highlighted) bg.
			for cx := x; cx < x+w; cx++ {
				scr.SetContent(cx, cy, ' ', nil, lineBgStyle)
			}

			// An annotation band fills the whole column on EVERY row of
			// its line, continuations included, before any text lands on
			// it. The text below is first-row-only like the rest of the
			// gutter, but the band is the run's identity: a wrapped line
			// with a hole in its band would read as a commit boundary
			// that isn't there.
			if annW > 0 {
				if ann, ok := annByLine[lineIdx]; ok && ann.BG != tcell.ColorDefault {
					bandStyle := tcell.StyleDefault.Background(ann.BG)
					for i := 0; i < annW; i++ {
						scr.SetContent(x+gutterWidth+i, cy, ' ', nil, bandStyle)
					}
				}
			}

			// The gutter — number, annotation, mark — is about the LINE, so
			// only its first row carries it. A blank number on the rows
			// below is what tells a wrapped continuation from a real line,
			// without spending a glyph on it.
			if seg == 0 {
				// Gutter / line number, right-aligned with one trailing space.
				numStr := fmt.Sprintf("%*d", gutterWidth-1, lineIdx+1)
				gutterStyle := tcell.StyleDefault.Background(lineBg).Foreground(th.Muted)
				if _, washed := washes[lineIdx]; washed {
					gutterStyle = gutterStyle.Foreground(washedNumberInk(th, lineBg))
				}
				if caretLines[lineIdx] {
					// A caret's line number takes the BODY text color, bolded.
					// Not AccentSoft (what this used to be): that is a hue,
					// not a brightness, and nothing ties it to Muted — a
					// user theme had the two within a few units of each
					// other, so the lit number was indistinguishable from
					// its neighbours. Muted is by construction a step from
					// Text toward the background, so Text is always the
					// brighter number; it is neutral, so it can't be read
					// as a syntax color; and bold carries it on a panel
					// whose contrast flattens even that. Secondary carets
					// get it too — they carry no line wash, so the number is
					// the only thing at the left edge saying "editing here".
					gutterStyle = gutterStyle.Foreground(th.Text).Bold(true)
				}
				// A bookmarked line (bookmark.go) is told in the line
				// NUMBER rather than the mark cell: that cell already
				// carries git / validate / plugin / LSP by precedence, and
				// a bookmark that lost to a diagnostic dot would vanish
				// exactly on the lines most worth coming back to. Accent,
				// bold, plus the flag in the number's blank leading cell
				// (blank for every line below 10000). Accent outranks the
				// caret's Text colour: the caret line is already told by
				// its wash, the bookmark only by this.
				if marked[lineIdx] {
					gutterStyle = gutterStyle.Foreground(th.Accent).Bold(true)
					if numStr[0] == ' ' {
						numStr = string(BookmarkGlyph) + numStr[1:]
					}
				}
				for i, r := range []rune(numStr) {
					scr.SetContent(x+i, cy, r, nil, gutterStyle)
				}

				// Annotation column — text about the line rather than of it
				// (git blame today). Drawn before the mark cell so the mark
				// keeps its place immediately left of the code, where the eye
				// has always found it. Clipped, never wrapped: the source sized
				// the column, and a row that overran it would push the code.
				if annW > 0 {
					annStyle := tcell.StyleDefault.Background(lineBg).Foreground(th.Muted)
					if ann, ok := annByLine[lineIdx]; ok {
						st := annStyle.Foreground(ann.FG)
						if ann.BG != tcell.ColorDefault {
							// On a band the text sits on the band's color,
							// not the line's — including the caret line,
							// whose wash would otherwise cut a stripe
							// through the middle of a commit's run.
							st = st.Background(ann.BG)
						}
						col := 0
						for _, r := range ann.Text {
							rw := RuneVisualWidth(r, col)
							if col+rw > annW {
								break
							}
							scr.SetContent(x+gutterWidth+col, cy, r, nil, st)
							col += rw
						}
					}
				}

				// Gutter mark column — the single cell between the annotation
				// column (when there is one) and the code. Blank on unmarked
				// lines, so with no sources active the layout is pixel-identical
				// to the pre-decoration renderer.
				if mk, ok := markByLine[lineIdx]; ok {
					markStyle := tcell.StyleDefault.Background(lineBg).Foreground(mk.FG)
					scr.SetContent(x+t.gutterCols(), cy, mk.Glyph, nil, markStyle)
				}
			}

			// The paint walk. It runs from the start of the LINE so tab
			// stops anchor to col 0 — a tab one cell into the line still
			// expands to the next stop, not the next-stop-from-the-row's-
			// start — and paints only runes in [from, to). Unwrapped, from
			// is ScrollX and to is the line's end; wrapped, they are one
			// row's span. scrollVisual is the visual column the row's first
			// cell shows, in both cases.
			//
			// The fast path walks the STRING (no []rune) and stops at
			// paintEnd, the first rune past the viewport; the others walk
			// the rune slice to the row's end, as they always did.
			var scrollVisual int
			if fast {
				scrollVisual, _, _ = lineWindow(line, from, contentW)
			} else {
				scrollVisual = LineVisualCol(runes, from)
			}
			limit := to
			if fast {
				limit = paintEnd
			}
			visualCol := 0 // visual cell offset from the start of the LINE
			runeIdx := -1
			walk := runeWalker(line, runes)
			for r, more := walk(); more; r, more = walk() {
				runeIdx++
				width := RuneVisualWidth(r, visualCol)
				if runeIdx >= limit {
					break
				}
				if runeIdx >= from {
					// Paint each cell of this rune. The rune's first cell
					// shows the actual glyph (or ' ' for tabs); the other
					// cells of a tab or a wide character show a space so
					// they still get the right bg. (tcell never draws the
					// one a wide character covers, but it is what remains
					// when an overlay blanks the character: app/widecells.go.)
					st := rowStyles[runeIdx-styleBase]
					glyph := r
					if r == '\t' {
						glyph = ' '
					} else if IsControlRune(r) {
						// A control rune is never sent to the terminal
						// raw — some are introducers in their 8-bit form
						// (encoding.go's controlStandIn). Same cell, same
						// style, a visible stand-in.
						glyph = controlStandIn(r)
					} else if visualCol-scrollVisual+width > contentW {
						// A wide character with only half its cells left
						// would cover the pane's neighbour.
						glyph = ' '
					}
					for cell := 0; cell < width; cell++ {
						sc := visualCol - scrollVisual + cell
						if sc < 0 {
							continue
						}
						if sc >= contentW {
							break
						}
						ch := glyph
						if cell > 0 {
							ch = ' '
						}
						scr.SetContent(contentX+sc, cy, ch, nil, st)
					}
				}
				visualCol += width
			}

			// Overflow affordance: paint a muted '‹' / '›' over the leftmost /
			// rightmost content cell when the line extends past the viewport
			// in that direction. Without this hint a terminal user has no way
			// to tell that more content exists off-screen — there's no
			// scrollbar to clue them in. Unwrapped, the walk above stopped at
			// the line's end, so visualCol is its total visual width.
			// Wrapped, nothing is ever off to either side, so no arrows.
			//
			// The app paints its VERTICAL overflow marker in this same column
			// on the viewport's first and last row (app/overflow.go), and
			// wins there: "the file runs on" outranks "this line runs on",
			// because the line's own arrow is repeated on every other long
			// row while that marker has exactly one place to be.
			if fast && fastOverflow {
				// The fast walk stopped at the viewport's edge, so its
				// visualCol is short of the line's width. All that the
				// arrow and the note slot below need to know is that the
				// line runs past the pane.
				visualCol = max(visualCol, scrollVisual+contentW+1)
			}
			if t.wrapW == 0 {
				overflowStyle := tcell.StyleDefault.Background(lineBg).Foreground(th.Muted)
				if t.ScrollX > 0 {
					scr.SetContent(contentX, cy, '‹', nil, overflowStyle)
				}
				if visualCol-scrollVisual > contentW {
					scr.SetContent(contentX+contentW-1, cy, '›', nil, overflowStyle)
				}
			}

			// End-of-line note (an inlay hint), in the cells the line left
			// empty on its last row. Skipped when an unwrapped line runs
			// past the pane: there is no empty room, and the `›` above
			// already owns the last cell. See linenote.go.
			// The caret's note, when there is one, takes the slot instead.
			// A lens set outranks every note on its line: an action you can
			// take beats a remark you can read (lens.go). A source's label
			// comes next (linenote.go's NoteSource says why it beats the
			// caret's note).
			if lastRow {
				if used := visualCol - scrollVisual; used >= 0 && used <= contentW {
					if set := lenses[lineIdx]; len(set) > 0 &&
						t.paintLens(scr, th, lineIdx, set, cy, contentX, contentW, used, lineBg, x, y) {
						// The buttons took the note slot.
					} else if runs := srcNotes[lineIdx]; len(runs) > 0 {
						paintSourceNote(scr, runs, cy, contentX, contentW, used, lineBg)
					} else if n, ok := t.liveCaretNote(lineIdx); ok {
						paintCaretNote(scr, n, cy, contentX, contentW, used, lineBg)
					} else if liveNotes != nil {
						paintLineNote(scr, th, liveNotes[lineIdx], cy, contentX, contentW, used, lineBg)
					}
				}
			}

			// Secondary carets sitting on this row. Painted here rather than
			// emitted as decoration spans because a caret is a zero-width
			// POSITION: the one at the end of a line has no cell for a Span
			// to cover, and end-of-line is exactly where a column of carets
			// lands after Home/End. See multicaret.go.
			t.paintCarets(scr, th, lineIdx, cy, contentX, contentW, lineBg, from, to, lastRow)
		}
	}

	// Position the hardware cursor through PosScreenCell — the same math
	// hit-testing and the popups use, so a caret past a tab lands at the
	// tab's end cell and a caret on a wrapped row lands on that row.
	if dx, dy, ok := t.PosScreenCell(t.Cursor, w, h); ok {
		scr.ShowCursor(x+dx, y+dy)
	} else {
		scr.HideCursor()
	}
}

// CursorScreenCell returns the cursor's cell offset within a w×h render
// of this tab — the same math Render uses to place the hardware cursor.
// ok=false when the cursor is currently scrolled out of view. Callers
// (the hover popup) use it to anchor overlays to the caret without
// duplicating the gutter/tab-stop arithmetic.
func (t *Tab) CursorScreenCell(w, h int) (dx, dy int, ok bool) {
	return t.PosScreenCell(t.Cursor, w, h)
}

// PosScreenCell is CursorScreenCell for an ARBITRARY buffer position.
//
// It exists for the completion popup, which anchors to the start of the
// token being completed rather than to the caret: an IDE's list lines up
// with the beginning of the word you are typing, so the labels sit
// directly above what they would replace. Everything else — the gutter
// offset, the tab-stop arithmetic, the "scrolled out of view" answer —
// is identical, which is why the caret flavour is now one line.
func (t *Tab) PosScreenCell(p Position, w, h int) (dx, dy int, ok bool) {
	if ww := t.wrapWidthFor(w); ww > 0 {
		return t.posScreenCellWrapped(p, ww, h)
	}
	contentX := t.gutterCols() + 1
	contentW := w - t.gutterCols() - 1
	if contentW < 1 {
		contentW = 1
	}
	dy = p.Line - t.ScrollY
	// Walked on the string, not LineRunes: this runs every frame for the
	// caret, and on a 1MB line the conversion was 4MB of garbage (N-130).
	var line string
	if p.Line >= 0 && p.Line < len(t.Buffer.Lines) {
		line = t.Buffer.Lines[p.Line]
	}
	dx = contentX + (LineVisualColString(line, p.Col) - LineVisualColString(line, t.ScrollX))
	if dy < 0 || dy >= h || dx < contentX || dx >= contentX+contentW {
		return 0, 0, false
	}
	return dx, dy, true
}

// HitTest converts screen coordinates within this tab's render area to a
// buffer position. ok=false means the click was outside any line.
func (t *Tab) HitTest(localX, localY, w, h int) (Position, bool) {
	if localY < 0 || localY >= h {
		return Position{}, false
	}
	if ww := t.wrapWidthFor(w); ww > 0 {
		return t.hitTestWrapped(localX, localY, ww)
	}
	contentX := t.gutterCols() + 1
	line := t.ScrollY + localY
	if line < 0 || line >= t.Buffer.LineCount() {
		return Position{}, false
	}
	if localX < contentX {
		// Click in the gutter — treat as click at column 0 of that line.
		// The annotation column is part of that span: a caller who wants
		// to give it its own verb hit-tests it BEFORE asking here (see
		// AnnotationCols), and one that doesn't gets the old behaviour.
		return Position{Line: line, Col: 0}, true
	}
	runes := []rune(t.Buffer.Lines[line])
	// Convert the click's screen column back to a rune column. With tabs
	// expanding to multi-cell tab stops we can't just subtract ScrollX
	// from localX — we have to walk the runes counting visual cells.
	scrollVisual := LineVisualCol(runes, t.ScrollX)
	targetVisual := scrollVisual + (localX - contentX)
	col := RuneColAtVisual(runes, targetVisual)
	if col > len(runes) {
		col = len(runes)
	}
	if col < 0 {
		col = 0
	}
	return Position{Line: line, Col: col}, true
}

// Scroll moves the viewport by delta lines (negative = up). Render runs
// clampScroll afterwards so the user never scrolls into pure void; here we
// just adjust the raw value.
func (t *Tab) Scroll(deltaLines int) {
	t.ScrollY += deltaLines
	if t.ScrollY < 0 {
		t.ScrollY = 0
	}
}

// ScrollH moves the viewport horizontally by delta rune-columns (negative
// = left), clamped at both ends: zero on the left, and on the right the
// point at which the longest line on screen has its tail in view. Lives
// next to Scroll so the app's mouse-wheel dispatcher can treat horizontal
// and vertical wheels symmetrically.
//
// The right-hand clamp is what makes the horizontal wheel usable rather
// than merely present. Unclamped, a flick past the end of the longest
// line slid the whole file off to the left and left the pane blank — and
// with nothing out there to scroll BACK towards, the only way home was to
// wheel left exactly as far as you had wheeled right. There is no
// horizontal scrollbar to show how far out you have gone, so the editor
// has to refuse the move rather than let the user get lost in empty
// space.
func (t *Tab) ScrollH(deltaCols int) {
	// Wrapped, every line already fits the pane; a horizontal wheel that
	// shifted it would only slide text off the left edge with nothing to
	// reveal on the right.
	if t.softWrap {
		t.ScrollX = 0
		return
	}
	t.ScrollX += deltaCols
	// The ceiling is only meaningful once a frame has been drawn — see
	// MaxScrollX. Before that the move stands unclamped, which is what
	// the screen still shows.
	if max, known := t.scrollXCeiling(); known && t.ScrollX > max {
		t.ScrollX = max
	}
	if t.ScrollX < 0 {
		t.ScrollX = 0
	}
}

// MaxScrollX reports the largest ScrollX that still shows text: the rune
// column at which the widest line ON SCREEN ends at the pane's right
// edge. Zero when nothing visible overflows — which is the "if there is
// an overflow" half of the horizontal wheel's contract.
//
// WINDOW-SCOPED, the word highlighter's rule: the answer changes with
// every vertical scroll, so there is nothing to cache, and bounding the
// walk by the viewport keeps a wheel event proportional to the screen
// instead of to the file. The stated trade is that scrolling down onto
// shorter lines lowers the ceiling — but only a horizontal wheel ever
// applies it, so a vertical scroll never yanks the view sideways; the
// user simply finds they cannot go further right than the text they can
// see.
//
// It answers 0 before the first render, since the width it measures
// against is the one the last frame drew with. ScrollH tells that apart
// from a genuine "nothing overflows" through scrollXCeiling, because the
// two want opposite things from an unrendered tab: clamp, or stand
// aside.
func (t *Tab) MaxScrollX() int {
	max, _ := t.scrollXCeiling()
	return max
}

// scrollXCeiling is MaxScrollX plus the one bit the clamp needs and a
// reader does not: whether a frame has been drawn yet, so the answer is
// about the screen rather than about a zero value.
func (t *Tab) scrollXCeiling() (max int, known bool) {
	if t.softWrap {
		return 0, true
	}
	if t.lastContentW <= 0 || t.lastViewH <= 0 {
		return 0, false
	}
	// The widest line in the window, measured in VISUAL cells (tabs
	// expand), and kept alongside its runes: ScrollX is a rune index, so
	// the visual ceiling has to be converted back on that same line.
	var widest []rune
	widestVisual := 0
	last := t.ScrollY + t.lastViewH - 1
	for line := t.ScrollY; line <= last && line < t.Buffer.LineCount(); line++ {
		if line < 0 {
			continue
		}
		runes := t.Buffer.LineRunes(line)
		if v := LineVisualCol(runes, len(runes)); v > widestVisual {
			widest, widestVisual = runes, v
		}
	}
	if widestVisual <= t.lastContentW {
		return 0, true
	}
	// RuneColAtVisual snaps back to the rune STARTING at or before the
	// target column, so a tab straddling the edge is scrolled to its own
	// start rather than half past it — the same courtesy hit-testing
	// gives a click inside a tab. Not for a wide character: its line would
	// end one cell past the pane, and the last character stay out of reach.
	max = RuneColAtVisual(widest, widestVisual-t.lastContentW)
	if widest[max] != '\t' && LineVisualCol(widest, max) < widestVisual-t.lastContentW {
		max++
	}
	return max, true
}

// MaxScroll reports the largest ScrollY that clampScroll will allow for a
// viewport of viewH rows: "last line still on screen, plus a small
// overscroll pad" so the user can pull the bottom of the file up to the
// middle of the viewport — which feels much better than abruptly stopping
// when the last line hits the bottom row.
//
// Exported so nothing above this layer re-derives the ceiling the wheel
// can reach: two copies of the arithmetic would drift, and the pad is the
// part an outside caller always forgets. The overflow marker's line
// counts (app/overflow.go) floor at zero for exactly that reason — a
// viewport parked inside the pad has nothing below it, not a negative
// number of lines.
//
// A soft-wrapped tab answers in the same terms but counts DISPLAY rows
// (maxScrollWrapped): a line-count ceiling there let a file of a few long
// lines clamp ScrollY back above a caret that EnsureVisible had just
// scrolled to, leaving the caret and the file's last rows unreachable.
func (t *Tab) MaxScroll(viewH int) int {
	overscroll := viewH / 2
	if overscroll < 3 {
		overscroll = 3
	}
	// wrapW is the width the last Render measured; Render sets it before
	// it clamps, so the ceiling matches the frame being drawn.
	if t.wrapW > 0 {
		return t.maxScrollWrapped(t.wrapW, viewH-overscroll)
	}
	max := t.Buffer.LineCount() - viewH + overscroll
	if max < 0 {
		max = 0
	}
	return max
}

// clampScroll keeps ScrollY inside the range MaxScroll describes for the
// current viewport height.
func (t *Tab) clampScroll(viewH int) {
	if t.ScrollY < 0 {
		t.ScrollY = 0
	}
	if max := t.MaxScroll(viewH); t.ScrollY > max {
		t.ScrollY = max
	}
}

// caretLineSet reports every buffer line holding a caret — the primary
// plus any secondaries — so the gutter can light each of their numbers.
// Read from the caret FIELDS, not CaretsHidden: the blink hides the
// caret glyph, and a line number blinking with it would be noise.
func (t *Tab) caretLineSet() map[int]bool {
	lines := make(map[int]bool, len(t.Carets)+1)
	lines[t.Cursor.Line] = true
	for _, c := range t.Carets {
		lines[c.Cursor.Line] = true
	}
	return lines
}

// lineStylesFor resolves the final style of runes [lo, hi) of line lineIdx
// (n runes long): the syntax class through the frame's palette on the
// row's background, then every decoration span's delta in precedence
// order. Index i of the result is rune lo+i. Only the window a row shows
// is resolved (N-130) — a span is intersected with it, never walked whole.
func lineStylesFor(lineIdx, n, lo, hi int, classes []SynClass, pal SynPalette,
	bgStyle tcell.Style, lineBg tcell.Color, spans []Span) []tcell.Style {
	if hi > n {
		hi = n
	}
	if lo < 0 {
		lo = 0
	}
	if hi <= lo {
		return nil
	}
	out := make([]tcell.Style, hi-lo)
	for i := range out {
		st := bgStyle
		if c := lo + i; c < len(classes) {
			st = pal[classes[c]]
		}
		out[i] = st.Background(lineBg)
	}
	for _, sp := range spans {
		if s, e, ok := sp.colRange(lineIdx, n); ok {
			s, e = max(s, lo), min(e, hi)
			for i := s; i < e; i++ {
				out[i-lo] = sp.Delta.Apply(out[i-lo])
			}
		}
	}
	return out
}

// lineWindow walks line (no []rune) to find what an unwrapped row starting
// at rune from can show in contentW cells: scrollVisual is the visual
// column rune from starts at (tab stops anchored at column 0 — a from
// past the end is the line's full width), hi the first rune that starts
// at or past the right edge, and overflow whether such a rune exists. The
// walk stops at hi, so the cost is the prefix plus one screen width, not
// the line.
func lineWindow(line string, from, contentW int) (scrollVisual, hi int, overflow bool) {
	visualCol, idx := 0, 0
	scrollVisual = -1
	for _, r := range line {
		if idx == from {
			scrollVisual = visualCol
		}
		if idx >= from && visualCol-scrollVisual >= contentW {
			return scrollVisual, idx, true
		}
		visualCol += RuneVisualWidth(r, visualCol)
		idx++
	}
	if scrollVisual < 0 {
		scrollVisual = visualCol
	}
	return scrollVisual, idx, false
}

// runeWalker yields the runes of a line one at a time: from the rune
// slice when the caller has one (wrapped rows, the ghost line), else
// straight from the string, decoding as it goes, so the unwrapped fast
// path never materialises the line as []rune.
func runeWalker(line string, runes []rune) func() (rune, bool) {
	if runes != nil {
		i := 0
		return func() (rune, bool) {
			if i >= len(runes) {
				return 0, false
			}
			i++
			return runes[i-1], true
		}
	}
	off := 0
	return func() (rune, bool) {
		if off >= len(line) {
			return 0, false
		}
		r, size := utf8.DecodeRuneInString(line[off:])
		off += size
		return r, true
	}
}
