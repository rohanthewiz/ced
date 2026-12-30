// =============================================================================
// File: internal/editor/document.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"image"
	"time"
)

// Doc is one open file: its path, its text and everything that is true of the
// text no matter who is looking at it. That is the undo history, the version
// on disk, the syntax grid, the bookmarks, and whatever a server said about it.
//
// A Tab embeds one. Two Tabs that embed the SAME one are two views of the file
// (N-182): an edit made in either is there in both, and so are its undo, its
// dirty dot and its save. views.go keeps the views in step. The methods stay on
// Tab, because nearly every one of them reads or moves the caret of the view it
// was called through.
type Doc struct {
	Path   string // Empty for an unsaved/scratch tab.
	Buffer *Buffer
	Dirty  bool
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
	//
	// undoOpenBy is the view it was started through. Its caret is the one
	// Redo puts back, whichever view the step is settled from, and typing
	// in another view starts a step of its own.
	undoOpen       bool
	undoOpenCursor Position
	undoOpenAnchor Position
	undoOpenBy     *Tab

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

	// IndentUnit is the string the editor inserts when the user presses
	// Tab. Detected on file open (DetectIndent) so the editor matches
	// whatever the file already does — a tab-indented Go file gets a
	// real tab; a 2-space-indented file gets two spaces. Mixed-style
	// files take the dominant signal.
	IndentUnit string

	// EditRev counts content mutations — every path that changes what
	// the buffer says (typing, deletes, undo, comment toggle, reload)
	// bumps it, by calling textChanged (views.go). Consumers that need
	// "did the text change since I last looked?" (the LSP didChange
	// debounce) compare against a remembered value instead of diffing
	// the buffer. Deliberately NOT bumped by
	// cursor/selection movement or scrolling — those don't change the
	// document a language server sees.
	EditRev int

	// symbolUses is a server-resolved highlight set and symbolUsesRev the
	// EditRev it was measured against; it is live only while the two
	// still agree. See symbolhl.go.
	symbolUses    []SymbolUse
	symbolUsesRev int

	// lineNotes are end-of-line remarks keyed by line (inlay hints), and
	// lineNotesRev the EditRev they describe. See linenote.go.
	lineNotes    map[int]string
	lineNotesRev int

	// conflictScan memoizes the conflict-marker scan against EditRev.
	// See conflict.go.
	conflictScan conflictCache
	// conflictMarkerSize is the `conflict-marker-size` gitattribute for
	// this file (0 = git's default of 7), set by the app from `git
	// check-attr` — see SetConflictMarkerSize.
	conflictMarkerSize int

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

	// views are the Tabs that show this file, nil while there is only one.
	// viewLines is the text their positions are right for: a private copy,
	// patched as they follow an edit. viewsWait puts the following off to
	// the next change of the text (deleteToReplace). See views.go.
	views     []*Tab
	viewLines []string
	viewsWait bool
}
