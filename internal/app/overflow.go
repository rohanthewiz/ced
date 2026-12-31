// =============================================================================
// File: internal/app/overflow.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-27
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// "There is more that way", said once per direction: a single '▴' or
// '▾' in the LAST column of a viewport's first and last row, on every
// surface that scrolls — the editor body, both git panels, the file
// tree, the Find-all list, and the compare, problems, chat and terminal
// panels — plus a popup on hover saying how much more.
//
//	func handleKey(...) {                    ▴   ← 412 lines above
//	    switch {
//	    ...
//	}                                        ▾   ← 1,842 lines below
//
// This is what the editor has INSTEAD of a scrollbar, and the tree's
// marker is where the shape came from. A rail with a thumb answers "how
// far into this file am I?" — but it answers it with a column of chrome
// running the whole height of the window, permanently, in every file,
// and the owner's verdict on that column was that it is not pleasing to
// look at. The question a reader actually asks at the edge of a
// viewport is narrower: is there more, and how much? A marker answers
// the first half in one cell of one row, and the popup answers the
// second half only when asked.
//
// Three rules carry the design:
//
//   - THE MARKER SHARES THE LAST COLUMN; it reserves nothing. That is
//     what lets it come and go with the content: a marker that cost
//     layout would move the editor's right edge — re-flowing everything
//     the user is reading — on an edit that had nothing to do with
//     layout, which is exactly why the old bar had to keep its column
//     even in a file that fit on screen. Sharing costs the last cell of
//     two rows, and only while there is something to say.
//
//   - IT IS DRAWN UNCONDITIONALLY. No preference gates it, for the
//     reason the ≡ menu's clipped-content arrows aren't gated either:
//     content the user cannot see and has not been told about is the one
//     thing a viewport must never do. The old "scrollbar" config key
//     bought exactly one thing — give me that column back — and there is
//     no column to give back any more.
//
//   - IT IS ALSO A TARGET. A click pages that way, a double-click runs
//     to that end of the document. That is the one thing the rail could
//     do that a glyph could not — a scrollbar's trough is clickable —
//     and it is worth more here, because the marker is drawn at the
//     edge the reader is already looking at rather than off in a
//     column of chrome. It is still not a verb in the sense the
//     Find-all list means: the only state a press may change is which
//     part of the surface is on screen.
//
//   - THE MARKER'S COLOR IS WHAT IS OUT THERE. The rail used to plot
//     every off-screen diagnostic and find hit as its own cell, a
//     minimap of positions. With no rail to plot on, that information
//     folds into the marker: it takes the color of the LOUDEST thing in
//     that direction (offscreenKind's precedence), and the popup names
//     the counts. One cell can carry "there is more, and there is an
//     error in it" — which is the part of the minimap that was worth
//     keeping.
package app

import (
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/lsp"
	"github.com/rohanthewiz/ced/internal/plugins"
	"github.com/rohanthewiz/ced/internal/theme"
)

const (
	// overflowUpRune / overflowDownRune are the markers. Both are
	// single-width per the marker rule — the cell is one column, and a
	// double-width glyph would spill into whatever is drawn beside it
	// (the sidebar's splitter, the git panel's frame).
	//
	// '▾' is also the tree's own expand chevron, and position is what
	// tells the two apart: a chevron sits at the HEAD of a row against
	// the indent, this sits at the row's tail. The same distinction
	// holds in the editor, where the only other thing in that column is
	// the horizontal-overflow '›' — and on the one row where both would
	// land, this wins, because "the file runs on" outranks "this line
	// runs on" (the line's own arrow is repeated on every other long
	// row; this marker has exactly one place to be).
	overflowUpRune   = '▴'
	overflowDownRune = '▾'

	// overflowTipDelay is how long the pointer must rest on a marker
	// before the popup opens. Short — this answer is local (a count the
	// draw already computed), so unlike hoverdwell's 400ms there is no
	// round trip to wait out and nothing to cancel. It exists only to
	// keep a pointer SWEEPING along the window's right edge from
	// flashing a box on its way past.
	overflowTipDelay = 250 * time.Millisecond
)

// offscreenKind is what a marker has to report about the direction it
// points in. The values are ordered by PRECEDENCE — a higher one owns
// the marker's color — because one cell stands for the whole rest of
// the document that way, so collisions are the normal case rather than
// the exception and the cell must answer with the loudest thing in
// range.
//
// The caret outranks everything, including an error: it is the one mark
// that is unique (there is exactly one cursor, and if it goes unreported
// the marker has silently failed), while a diagnostic is redundantly
// carried by the status bar's counts, the Problems panel and its own
// gutter dot. Find outranks the diagnostics for the reason the
// decoration merge puts findSource last — an active search is a question
// the user asked, and ambient annotation loses to it.
type offscreenKind uint8

const (
	offNone offscreenKind = iota
	offInfo
	offWarn
	offError
	offFind
	offCaret
)

// offscreen summarises what lies beyond ONE edge of a viewport: how many
// lines (or list rows), and what is in them worth knowing about.
//
// It is the whole payload of a marker — the glyph reads its `lines` to
// decide whether to appear at all, the color reads kind(), and the popup
// reads the rest. Surfaces that have nothing but a line count (the git
// panel's diff pane, the file tree) simply leave the counters at zero.
type offscreen struct {
	lines  int // lines/rows hidden in this direction
	errors int
	warns  int
	infos  int
	hits   int // find matches
	caret  bool

	// bookmarks counts the line bookmarks this way (editor/bookmark.go).
	// POPUP ONLY — it deliberately has no offscreenKind and never colors
	// the marker:
	//
	//   - the one color a bookmark could wear is Accent (its gutter flag
	//     is Accent + bold), and Accent on a marker already means "the
	//     caret is out there" — a bookmark below would read as a lost
	//     cursor;
	//   - ranked anywhere, it would demote a real signal: above the
	//     diagnostics it hides an error behind a note the user made on
	//     purpose and already knows about; below info it would only ever
	//     show in a file with no diagnostics at all, i.e. inconsistently.
	//
	// So the marker keeps saying what is LOUD, and the popup says what is
	// there — "3 bookmarks" beside the counts — which is where a reader
	// hovering to ask "how much more?" is already looking.
	bookmarks int
}

// kind reports the loudest thing off-screen this way, which is what the
// marker is colored by. offNone means "just more text", the common case,
// and is drawn in the same muted tone the tree's marker has always used.
func (o offscreen) kind() offscreenKind {
	switch {
	case o.caret:
		return offCaret
	case o.hits > 0:
		return offFind
	case o.errors > 0:
		return offError
	case o.warns > 0:
		return offWarn
	case o.infos > 0:
		return offInfo
	}
	return offNone
}

// detail renders the counters as one line for the popup, loudest first
// so the reason the marker changed color is the first thing read. Empty
// when there is nothing but text out there — the popup then has one line
// and says only how much.
func (o offscreen) detail() string {
	parts := make([]string, 0, 6)
	if o.caret {
		parts = append(parts, "cursor")
	}
	if o.hits > 0 {
		parts = append(parts, plural(o.hits, "hit", "hits"))
	}
	if o.errors > 0 {
		parts = append(parts, plural(o.errors, "error", "errors"))
	}
	if o.warns > 0 {
		parts = append(parts, plural(o.warns, "warning", "warnings"))
	}
	if o.infos > 0 {
		parts = append(parts, plural(o.infos, "note", "notes"))
	}
	// Last: not part of the color ranking (see the field), so it does
	// not get to come before the thing that explains the color.
	if o.bookmarks > 0 {
		parts = append(parts, plural(o.bookmarks, "bookmark", "bookmarks"))
	}
	return joinMid(parts, " · ")
}

// joinMid is strings.Join with the separator this file uses, kept local
// so a UI file that needs nothing else from strings doesn't import it —
// the same trade itoa makes one package over.
func joinMid(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

// offscreenColor picks the marker's foreground. Diagnostics reuse the
// theme's three Diag* colors — the same ones the gutter dot and the
// underline wear — so a red marker at the bottom of the screen and a red
// dot in the gutter are obviously the same fact seen from two distances.
//
// Find uses FindCurrent, not FindMatch: FindMatch is a background TINT (a
// dark amber wash meant to sit under text) and would be all but invisible
// as a foreground.
//
// offNone is Muted rather than Subtle: the marker has something to say,
// and it is competing with whatever text sits in the cells beside it.
func offscreenColor(th theme.Theme, k offscreenKind) tcell.Color {
	switch k {
	case offCaret:
		return th.Accent
	case offFind:
		return th.FindCurrent
	case offError:
		return th.DiagError
	case offWarn:
		return th.DiagWarning
	case offInfo:
		return th.DiagInfo
	}
	return th.Muted
}

// -----------------------------------------------------------------------------
// What is off-screen, per surface
// -----------------------------------------------------------------------------

// editorOffscreen summarises what lies above and below the tab's
// viewport, [firstLine, lastLine] inclusive.
//
// Everything INSIDE the viewport is skipped, which is the rule that
// keeps the markers quiet on a file that fits and informative on a long
// one: on screen the gutter dot, the underline and the find tint are
// already there against the code, saying it better and in place. Same
// argument for the caret — while the cursor is visible the hardware
// cursor is the answer, and a marker for it would be a second cursor to
// explain.
//
// Sources are read from their CACHES, not through DecorationSource.
// Sources are asked per visible window by contract, and this function's
// whole subject is the rest of the file; asking each one for the entire
// buffer would turn a per-frame read into a whole-file walk for the word
// highlighter and the git differ, neither of which has anything to say
// here.
func (a *App) editorOffscreen(t *editor.Tab, firstLine, lastLine int) (above, below offscreen) {
	if t == nil {
		return above, below
	}
	total := t.Buffer.LineCount()
	above.lines = firstLine
	if above.lines < 0 {
		above.lines = 0
	}
	below.lines = total - (lastLine + 1)
	if below.lines < 0 {
		below.lines = 0 // scrolled into clampScroll's overscroll pad
	}

	// side picks which summary a line belongs to, or nil when the line is
	// on screen (or off the end of a buffer a stale diagnostic still
	// refers to — lspDiagSource's rule: diagnostics lag edits by a
	// debounce plus a type-check, so a range past EOF must cull).
	side := func(line int) *offscreen {
		if line < 0 || line >= total {
			return nil
		}
		if line < firstLine {
			return &above
		}
		if line > lastLine {
			return &below
		}
		return nil
	}

	for _, d := range a.lsp.diags[t.Path] {
		if o := side(d.Range.Start.Line); o != nil {
			o.countDiag(lspOffscreenKind(d.Severity))
		}
	}

	// Plugin diagnostics, gated at the READ the way every other plugin
	// surface is — the kill switch has to be honored at every surface,
	// not only at load.
	if a.plugins.enabled {
		for _, diags := range a.plugins.decos[t.Path] {
			for _, d := range diags {
				if o := side(d.Line); o != nil {
					o.countDiag(pluginOffscreenKind(d.Severity))
				}
			}
		}
	}

	// Find hits. The match list is already whole-buffer (the find bar
	// scans the file, not the window), so this is a walk of data that
	// exists rather than a search.
	for _, m := range t.FindMatches {
		if o := side(m.Line); o != nil {
			o.hits++
		}
	}

	// Bookmarks. Bookmarks() reconciles against the buffer first (and is
	// a length check on a tab with none), so the lines are this frame's.
	for _, b := range t.Bookmarks() {
		if o := side(b.Line); o != nil {
			o.bookmarks++
		}
	}

	if o := side(t.Cursor.Line); o != nil {
		o.caret = true
	}
	return above, below
}

// problemsOffscreen summarises the Problems view rows above and below a
// viewport of `vis` rows starting at `scroll`: the row counts, plus each
// hidden row's severity folded into the same buckets the editor's
// diagnostics use — so a red marker on this list and a red one on the
// editor mean the same thing.
//
// It walks the view rather than subtracting, so a scroll offset left
// past the clamp (a view that shrank before the next clamp ran) floors
// at zero instead of inventing rows.
func (a *App) problemsOffscreen(scroll, vis int) (above, below offscreen) {
	for vi, ri := range a.problems.view {
		var o *offscreen
		switch {
		case vi < scroll:
			o = &above
		case vi >= scroll+vis:
			o = &below
		default:
			continue // on screen: its own glyph already says it
		}
		o.lines++
		if ri >= 0 && ri < len(a.problems.rows) {
			o.countDiag(lspOffscreenKind(a.problems.rows[ri].sev))
		}
	}
	return above, below
}

// countDiag adds one diagnostic to the right counter. A method rather
// than three branches at each call site because both diagnostic sources
// (gopls and the plugins) feed it and must land in the same buckets — a
// `go vet` finding and a gopls one are the same color at the same rank.
func (o *offscreen) countDiag(k offscreenKind) {
	switch k {
	case offError:
		o.errors++
	case offWarn:
		o.warns++
	default:
		o.infos++
	}
}

// lspOffscreenKind maps a language-server severity onto the ranking.
// Hint folds into info the way diagSeverityColor folds it — one cell has
// no room for a distinction the user cannot see.
func lspOffscreenKind(sev int) offscreenKind {
	switch sev {
	case lsp.SeverityWarning:
		return offWarn
	case lsp.SeverityInfo, lsp.SeverityHint:
		return offInfo
	}
	return offError
}

// pluginOffscreenKind maps a plugin severity onto the same ranking.
func pluginOffscreenKind(sev plugins.Severity) offscreenKind {
	switch sev {
	case plugins.SevError:
		return offError
	case plugins.SevWarn:
		return offWarn
	}
	return offInfo
}

// -----------------------------------------------------------------------------
// Where the markers are
// -----------------------------------------------------------------------------

// overflowMarker is one drawn marker: the cell it occupies, which way it
// points, the noun its popup counts in, how tall its viewport is, and
// what is out there.
type overflowMarker struct {
	x, y int
	down bool
	unit string // "line" for a body of text, "row" for a list
	page int    // the viewport's height, which is what one click turns
	off  offscreen

	// overlay marks a marker whose surface is painted ABOVE the body
	// layer, so drawOverflowMarkers must NOT paint it there — the
	// surface would come along afterwards and cover it. Exactly one
	// thing sets it today: the Find-all list while it sits in the modal
	// slot. See drawOverflowMarkersOverlay.
	overlay bool
}

// overflowMarkers enumerates every marker that should be on screen right
// now — the ONE source draw, hit-testing and the popup all read, so a
// marker can never be painted where it cannot be pointed at (the btnRect
// house rule).
//
// Order matters only where two surfaces could claim one cell, which they
// cannot: each marker sits in its own panel's band.
func (a *App) overflowMarkers() []overflowMarker {
	out := make([]overflowMarker, 0, 6)

	add := func(x, y int, down bool, unit string, page int, o offscreen) {
		if o.lines <= 0 || x < 0 || y < 0 || x >= a.width || y >= a.height {
			return
		}
		out = append(out, overflowMarker{
			x: x, y: y, down: down, unit: unit, page: page, off: o})
	}

	// pane adds the pair for one scrolling COLUMN of a panel: `visible`
	// rows starting at screen row `top`, showing `total` items from
	// `scroll`. Every panel below is two of these side by side, scrolling
	// independently, and spelling the arithmetic out four times is how
	// one of them ends up off by a row.
	pane := func(x, top, visible, scroll, total int, unit string) {
		add(x, top, false, unit, visible, offscreen{lines: scroll})
		add(x, top+visible-1, true, unit, visible,
			offscreen{lines: total - (scroll + visible)})
	}

	// The editor body, or both of them (panes.go).
	a.eachPane(func(beside bool) { a.editorMarkers(beside, add) })

	// The git panel's two panes, which scroll independently and so each
	// carry their own pair. Both bands are the same rows (the panel's
	// body under its header rule); only the column differs.
	//
	// The DIFF pane's markers land in its blank right margin —
	// drawGitPanelDiffRow stops one column short of the panel's edge, and
	// so do the hunk chips — so there they cover nothing at all. The FILE
	// LIST has no such margin, so its pair shares the last cell of a
	// filename: the tree's trade, and the reason paths in that column are
	// already truncated with an ellipsis rather than run to the edge.
	if a.gitPanel.open {
		px, py, pw, ph := a.gitPanelRect()
		visible := ph - 1 // the header rule
		if pw > 0 && visible > 0 {
			// Counted in DISPLAY rows — the diff pane's scroll unit, which
			// side by side (diffview.go) is fewer than its lines.
			pane(px+pw-1, py+1, visible, a.gitPanel.diffScroll, len(a.gitPanelDiffRows()), "line")
			// Counted in FILES, not rows: every row of this list is one,
			// and "9 files below" is the answer somebody about to commit
			// is actually asking for.
			if listW := a.gitPanelListW(pw); listW > 0 {
				pane(px+listW-1, py+1, visible, a.gitPanel.listScroll, len(a.gitPanel.files), "file")
			}
		}
	}

	// The git log panel, the changes panel's twin in every way that
	// matters here — same two columns, same blank margin on the right,
	// same independent scrolls — and never open at the same time (the
	// bottom strip is single-occupancy), so the two can't claim one cell.
	//
	// Its own body top and row count come from gitLogBodyTop /
	// gitLogBodyRows rather than the rect, because the search bar takes a
	// row off the list when it is open and those two are the single
	// spelling of that.
	//
	// The commit count is the LOADED list (capped at 400, filtered by any
	// search), which is what the panel is a viewport onto — the title
	// carries the "+" that says the repository holds more.
	if a.gitLog.open {
		px, _, pw, _ := a.gitLogRect()
		top, visible := a.gitLogBodyTop(), a.gitLogBodyRows()
		if pw > 0 && visible > 0 {
			pane(px+pw-1, top, visible, a.gitLog.detailScroll, len(a.gitLogDetailRows()), "line")
			if listW := a.gitLogListW(pw); listW > 0 {
				pane(px+listW-1, top, visible, a.gitLog.listScroll, len(a.gitLog.commits), "commit")
			}
		}
	}

	// The four bodies that were once viewports with no markers: compare,
	// problems, chat and terminal. Every one of them paints its content
	// one column in from each side (text from px+1 or px+2, truncated to
	// stop at px+pw-2), so the last column is the same blank margin the
	// git diff pane has and the marker covers nothing. Each already
	// answers the wheel through scrollAt, which is all the click needs —
	// overflowMarkerClick hands its delta to scrollAt, which routes by
	// rect to the panel's own clamped scroller.
	//
	// They share the bottom edge (compare, problems, terminal) or a side
	// one (chat), and an edge shows one tool at a time (claimDock), so no
	// two of these can claim one cell.

	// Compare: a unified diff under the header rule, counted in lines —
	// the git diff pane's shape exactly, and compareClampScroll's
	// ph-1 is the viewport.
	if a.compare.open {
		px, py, pw, ph := a.comparePanelRect()
		if visible := ph - 1; pw > 0 && visible > 0 {
			pane(px+pw-1, py+1, visible, a.compare.scroll, len(a.compareRows()), "line")
		}
	}

	// Problems: counted in PROBLEMS, over the filtered view (the list
	// the panel is a viewport onto — the Find-all rule). Unlike every
	// other list here it is also COLORED: its rows carry mixed
	// severities, sorted by path rather than by rank, so "there is an
	// error further down" is real news the marker can carry — where a
	// Find-all marker colored offFind would only repeat the title.
	if a.problems.open {
		px, py, pw, _ := a.problemsRect()
		if vis := a.problemsVisibleRows(); pw > 0 && vis > 0 {
			above, below := a.problemsOffscreen(a.problems.scroll, vis)
			add(px+pw-1, py+1, false, "problem", vis, above)
			add(px+pw-1, py+vis, true, "problem", vis, below)
		}
	}

	// Chat: the transcript band only — between the header rule and the
	// attachment chips / composer, which do not scroll. Counted in ROWS
	// because the transcript is wrapped to the panel's width (the
	// markdown preview's rule: a message is several rows, and the row is
	// what the scroll offset counts). The raw band height is recomputed
	// here rather than read from chatVisibleRows, which floors at one so
	// the scroller never divides by nothing; a panel whose composer has
	// eaten the whole band has no viewport to annotate.
	if a.chat.open {
		px, py, pw, ph := a.chatPanelRect()
		band := ph - 1 - a.chatComposerRowsView() - a.chatAttachRows()
		if pw > 0 && band > 0 {
			pane(px+pw-1, py+1, band, a.chat.scroll, a.chatContentRows(), "row")
		}
	}

	// The book's contents, whose last column drawBookPanel leaves free.
	if a.book.open {
		px, py, pw, ph := a.toolBodyRect(toolBook)
		if pw > 0 && ph > 0 {
			pane(px+pw-1, py, ph, a.book.scroll, len(a.bookRows()), "row")
		}
	}

	// Terminal: the scrollback between the header rule and the input
	// row. Counted in LINES — the strip truncates rather than wraps, so a
	// row is a line of output. Deliberately uncolored: stderr rows are
	// the only candidate, and a shell's stderr is progress chatter as
	// often as failure, so an error-red marker would cry wolf on every
	// `go test -v`.
	if a.term.open {
		px, py, pw, ph := a.termPanelRect()
		if visible := ph - 2; pw > 0 && visible > 0 {
			pane(px+pw-1, py+1, visible, a.term.scroll, a.termContentRows(), "line")
		}
	}

	// The Find-all list — results, references, a workspace edit's
	// receipt — which is a viewport like any other and the only one with
	// TWO homes: the modal slot when it is a peek, the pinned-panel slot
	// when it is furniture. findAllVisible is the single spelling of
	// "whichever one is on screen", so both get the markers from one
	// block.
	//
	// The column is mx+mw-3: the blank cell drawRow already leaves
	// between the text and the row's ✕, so here — as in the git panels'
	// right-hand pane — the marker covers nothing at all. It is a plain
	// count, deliberately: every row in this list is a find hit, so
	// coloring the marker offFind would say nothing the title does not
	// already say, in a place that is supposed to mean "something
	// unusual is out there".
	//
	// The total is len(view), the DISPLAYED list — narrowed by the
	// filter, shortened by dismissals — because that is what the panel
	// is a viewport onto (the git log's rule about its capped list).
	if fa := a.findAllVisible(); fa != nil {
		fx, fy, fw, fh := fa.rect(a)
		vis := fa.visibleRows(a)
		if fw >= findAllMinDrawWidth && fh >= findAllMinHeight && vis > 0 {
			first := len(out)
			pane(fx+fw-3, fy+4, vis, fa.scroll, len(fa.view), "result")
			// Unpinned, the list is drawn on the OVERLAY layer with the
			// rest of the modals — after drawOverflowMarkers has run —
			// so its markers have to be painted by its own draw or the
			// panel would cover them. Pinned, it draws with the panels
			// and the body-layer pass gets it right.
			if a.modal == fa {
				for i := first; i < len(out); i++ {
					out[i].overlay = true
				}
			}
		}
	}

	// The file tree. Counted in rows, not lines: a tree is a list of
	// names, and "12 more rows" is the honest unit for it.
	if a.sidebarShown {
		sx, sy, sw, sh := a.sidebarRect()
		off, listH := a.tree.ListRows(sh)
		if sw > 0 && listH > 0 {
			top := a.tree.ScrollY
			add(sx+sw-1, sy+off, false, "row", listH, offscreen{lines: top})
			add(sx+sw-1, sy+off+listH-1, true, "row", listH,
				offscreen{lines: a.tree.RowCount() - (top + listH)})
		}
	}
	return out
}

// editorMarkers adds the pair of the active pane's body; beside says that it is
// only active for the length of the call. The marker shares the last CONTENT
// column, which is the column Tab.Render paints code into — nothing is
// reserved, so the glyph simply covers one cell of two rows.
func (a *App) editorMarkers(beside bool, add func(x, y int, down bool, unit string, page int, o offscreen)) {
	t := a.activeTabPtr()
	ex, ey, ew, eh := a.editorRect()
	if t == nil || ew <= 0 || eh <= 0 {
		return
	}
	if t.IsMarkdownView() {
		// A preview's viewport is measured in DISPLAY ROWS, and the
		// sources editorOffscreen reads have nothing to say about it: a
		// diagnostic's line number does not name a row, and there is no
		// caret. So the count is the answer, the unit says what is being
		// counted (the Find-all list's rule), and the page's own find hits
		// are the one thing that can colour it.
		rows := a.markdownRows(t)
		above := offscreen{lines: t.MDScroll}
		below := offscreen{lines: len(rows) - (t.MDScroll + eh)}
		if t.FindQuery != "" {
			for _, row := range t.MDHitRows(rows) {
				switch {
				case row < 0: // in a closed block, neither way
				case row < t.MDScroll:
					above.hits++
				case row >= t.MDScroll+eh:
					below.hits++
				}
			}
		}
		add(ex+ew-1, ey, false, "row", eh, above)
		add(ex+ew-1, ey+eh-1, true, "row", eh, below)
		return
	}
	// LastVisibleLine rather than ScrollY+eh-1: under soft wrap the lines
	// above the bottom row take several rows each, and a line plainly on
	// screen must not be counted as "below".
	above, below := a.editorOffscreen(t, t.ScrollY, t.LastVisibleLine(eh))
	if beside {
		// The pane beside doesn't say where its caret is (Tab.RenderIdle):
		// a marker in the accent colour means "your cursor is that way", and
		// the cursor is over here.
		above.caret, below.caret = false, false
	}
	add(ex+ew-1, ey, false, "line", eh, above)
	add(ex+ew-1, ey+eh-1, true, "line", eh, below)
}

// drawOverflowMarkers paints them all, keeping each cell's existing
// BACKGROUND. That last part is what lets the marker sit inside the
// editor's current-line highlight, the tree's selection bar or the git
// panel's fill without punching a hole in any of them — the glyph is an
// annotation on a row somebody else drew, so only the foreground is
// this feature's to set.
//
// Called from draw() after every panel has rendered, deliberately: the
// editor's Render is where EnsureVisible and clampScroll settle ScrollY,
// so a marker placed before it would report the previous frame's
// viewport.
func (a *App) drawOverflowMarkers() {
	for _, m := range a.overflowMarkers() {
		if m.overlay {
			continue // painted with its own surface, one layer up
		}
		a.paintOverflowMarker(m)
	}
}

// drawOverflowMarkersOverlay is the other half of that pass, for the
// surfaces the body layer cannot annotate: anything drawn ABOVE it would
// simply cover a marker put down here. It is called from the surface's
// own draw (findAllModal.draw today), which is the only moment at which
// the cells are settled AND nothing is going to be painted over them.
//
// Two call sites, but one enumerator and one painter — so a marker still
// cannot be drawn anywhere overflowMarkerAt would not find it, which is
// what the popup and the hit-tests depend on.
func (a *App) drawOverflowMarkersOverlay() {
	for _, m := range a.overflowMarkers() {
		if !m.overlay {
			continue
		}
		a.paintOverflowMarker(m)
	}
}

// paintOverflowMarker stamps one marker, keeping its cell's background.
func (a *App) paintOverflowMarker(m overflowMarker) {
	r := overflowUpRune
	if m.down {
		r = overflowDownRune
	}
	_, _, st, _ := a.screen.GetContent(m.x, m.y)
	_, bg, _ := st.Decompose()
	a.screen.SetContent(m.x, m.y, r, nil,
		tcell.StyleDefault.Background(bg).
			Foreground(offscreenColor(a.theme, m.off.kind())).Bold(true))
}

// -----------------------------------------------------------------------------
// The marker as a target
// -----------------------------------------------------------------------------

// overflowClickRecord remembers the press that landed on a marker, so a
// second one at the same cell reads as a double even when the page the
// first click turned took the marker off the screen.
//
// That case is the whole reason this is not just App.lastClick: a
// double-click on '▴' with one page left above scrolls to the top on the
// first press, which is exactly when the marker stops being drawn — and
// the second press, finding nothing there, would fall through to the
// surface underneath and move the caret (or open a file in the tree).
// Remembering the DIRECTION as well as the cell is what lets the second
// press be swallowed as the rest of the gesture it plainly is.
type overflowClickRecord struct {
	clickRecord
	down bool
}

// overflowMarkerClick is the router's hook: a left press on a marker
// pages that way, a second press within the double-click window runs to
// that end of the document, and either way the event is consumed so it
// never reaches the code, the row, or the file the glyph is sitting on
// top of.
//
// It reports whether it claimed the press. The dragMode guard is not
// belt-and-braces: this runs BEFORE handleMouse's drag-continuation
// branches (it has to, or a press on a marker would start a selection
// before anyone asked whether it was a marker), so without it a splitter
// drag whose pointer swept through the editor's last column would page
// the file it passed over.
func (a *App) overflowMarkerClick(x, y int, btn tcell.ButtonMask) bool {
	if btn&tcell.Button1 == 0 || a.dragMode != "" {
		return false
	}
	return a.overflowMarkerPress(x, y, func(delta int) { a.scrollAt(x, y, delta) })
}

// overflowMarkerPress is the gesture itself, with the surface's own
// mover passed in. Every caller but one hands it scrollAt, which already
// knows how to move whichever panel a cell belongs to; the exception is
// an UNPINNED Find-all list, which owns the modal slot, so the router
// never reaches the panel dispatch scrollAt is built on and the list's
// own scrollList is the only way in (findall.go).
//
// Both deltas are counted rather than assumed, which is what keeps a
// click honest at the edges:
//
//   - A PAGE is the viewport's height less one row of overlap — the line
//     you stopped reading on stays on screen — and never more than what
//     is actually out there. Unclamped, a page down with three lines
//     left would scroll into clampScroll's overscroll pad and leave the
//     reader looking at half a screen of blank rows, which is a fine
//     thing for a wheel to do on purpose and a poor answer to a click on
//     an arrow that said "3 lines below".
//
//   - THE END is off.lines exactly, so the last line lands on the last
//     row rather than in the middle of the pad. The marker's own count
//     is the distance to the edge in every surface here, which is the
//     one number nobody has to re-derive.
func (a *App) overflowMarkerPress(x, y int, scroll func(delta int)) bool {
	m, ok := a.overflowMarkerAt(x, y)
	prev := a.overflowClick
	double := !prev.when.IsZero() && prev.x == x && prev.y == y &&
		time.Since(prev.when) < doubleClickMs
	if !ok && !double {
		return false
	}
	down := m.down
	if !ok {
		down = prev.down // the marker this gesture started on
	}

	if double {
		// A triple click is not a third jump: there is nowhere further
		// to go, and re-arming would make a fourth press page back.
		a.overflowClick = overflowClickRecord{}
		if ok {
			scroll(overflowDelta(m.off.lines, down))
		}
		// A marker that has GONE means the first press already reached
		// the edge, so there is nothing left to do but swallow this one.
		return true
	}

	a.overflowClick = overflowClickRecord{
		clickRecord: clickRecord{x: x, y: y, when: time.Now()},
		down:        down,
	}
	scroll(overflowDelta(overflowPageRows(m), down))
	return true
}

// overflowPageRows is how far one click travels: the viewport less a row
// of overlap, floored at one (a two-row panel still has to move) and
// capped at the distance to the edge.
func overflowPageRows(m overflowMarker) int {
	page := m.page - 1
	if page < 1 {
		page = 1
	}
	if page > m.off.lines {
		page = m.off.lines
	}
	return page
}

// overflowDelta signs a distance for the direction the marker points in.
func overflowDelta(n int, down bool) int {
	if down {
		return n
	}
	return -n
}

// -----------------------------------------------------------------------------
// The popup
// -----------------------------------------------------------------------------

// overflowTipEvent is the dwell timer's tick. seq pins it to the pointer
// position that scheduled it, so a pointer that has moved on invalidates
// it without any timer having to be cancelled.
type overflowTipEvent struct {
	when time.Time
	seq  int
}

// When satisfies the tcell.Event interface.
func (e *overflowTipEvent) When() time.Time { return e.when }

// Compile-time check that overflowTipEvent really is a tcell.Event.
var _ tcell.Event = (*overflowTipEvent)(nil)

// overflowTipState is the popup's whole state. It is deliberately NOT
// folded into hoverDwellState: that one is armed only inside cats
// (Tier 1) because its answer costs a round trip to a language server
// over a link ced cannot vouch for, while this answer is a count the
// draw pass already had in hand. Free everywhere, so it runs everywhere.
type overflowTipState struct {
	seq    int
	x, y   int // the cell the pointer was last seen on
	open   bool
	lines  []string
	ax, ay int // the anchor: the marker cell this describes
	box    struct{ x, y, w, h int }
}

// noteOverflowPointer is the hook handleMouse calls for every mouse
// event, beside notePointer and for the same reason: it is about the
// POINTER rather than about what the pointer is over.
//
// It reports whether the event was consumed, which is true in exactly
// one case — a button press inside the drawn popup, which covers content
// the user cannot see and so must not fall through to it (the completion
// popup's contract). Anything with a button down dismisses first: a
// press is an action, not a rest.
func (a *App) noteOverflowPointer(x, y int, btn tcell.ButtonMask) bool {
	if btn != tcell.ButtonNone {
		hit := a.overflowTip.open &&
			btn&(tcell.Button1|tcell.Button2|tcell.Button3) != 0 &&
			a.overflowTipContains(x, y)
		a.closeOverflowTip()
		return hit
	}
	if x == a.overflowTip.x && y == a.overflowTip.y {
		return false // same cell: don't restart the clock (some hosts repeat)
	}
	if a.overflowTip.open {
		a.closeOverflowTip()
	}
	a.overflowTip.x, a.overflowTip.y = x, y
	a.armOverflowTip()
	return false
}

// armOverflowTip schedules a tick for the cell the pointer is on now,
// but only when that cell actually carries a marker — unlike the dwell
// tooltip, which has to ask a server before it knows whether there is an
// answer. Here the answer is already in hand, so a pointer crossing
// ordinary code schedules nothing at all.
func (a *App) armOverflowTip() {
	if a.screen == nil {
		return
	}
	if _, ok := a.overflowMarkerAt(a.overflowTip.x, a.overflowTip.y); !ok {
		return
	}
	a.overflowTip.seq++
	seq := a.overflowTip.seq
	scr := a.screen
	time.AfterFunc(overflowTipDelay, func() {
		// Goroutine territory: post, never mutate (the iron rule).
		_ = scr.PostEvent(&overflowTipEvent{when: time.Now(), seq: seq})
	})
}

// closeOverflowTip hides the popup and invalidates anything in flight —
// the seq bump is what makes a pending tick arrive dead. Cheap and safe
// when nothing is open, which is what lets callers fire it blind.
func (a *App) closeOverflowTip() {
	a.overflowTip.open = false
	a.overflowTip.lines = nil
	a.overflowTip.box = struct{ x, y, w, h int }{}
	a.overflowTip.seq++
}

// handleOverflowTipTick opens the popup if the tick is still current and
// the pointer is still resting on a marker. The marker is re-resolved
// rather than remembered: the editor may have scrolled under a stationary
// pointer (a wheel event is a rest, not a move), and the count is the
// whole content of the box.
//
// The modal guard is also where this feature's one gap lives: an
// UNPINNED Find-all list owns the modal slot, so its markers appear but
// never explain themselves. That is not an oversight to route around —
// the popup is passive, so it paints BELOW the overlay layer, and a box
// drawn there would be covered by the very panel it describes. Pin the
// list (◇) and it behaves like every other surface. What the reader is
// owed either way — "there is more that way" — is the marker itself,
// and that is drawn in both homes.
func (a *App) handleOverflowTipTick(e *overflowTipEvent) {
	if e.seq != a.overflowTip.seq || a.modal != nil || a.menuOpen {
		return
	}
	m, ok := a.overflowMarkerAt(a.overflowTip.x, a.overflowTip.y)
	if !ok {
		return
	}
	a.overflowTip.open = true
	a.overflowTip.lines = overflowTipLines(m)
	a.overflowTip.ax, a.overflowTip.ay = m.x, m.y
	// One box at a time: a change popup lingering in its leave grace
	// (hunktip.go) gives way to the box the pointer rested here to get.
	a.closeHunkTip()
}

// overflowMarkerAt reports the marker drawn on a cell, if any — the
// hit-test half of overflowMarkers, so the popup can only ever appear
// for a glyph that is really on screen.
func (a *App) overflowMarkerAt(x, y int) (overflowMarker, bool) {
	for _, m := range a.overflowMarkers() {
		if m.x == x && m.y == y {
			return m, true
		}
	}
	return overflowMarker{}, false
}

// overflowTipLines is the popup's text: the count on the first line,
// what is in it on the second.
//
// The count is the whole reason the popup exists. A marker says "there
// is more", which is the yes/no a viewport owes its reader; the number
// is what a scrollbar's thumb used to say with its HEIGHT, and it is
// worth a hover but not a permanent column.
func overflowTipLines(m overflowMarker) []string {
	dir := " above"
	if m.down {
		dir = " below"
	}
	lines := []string{plural(m.off.lines, m.unit, m.unit+"s") + dir}
	if d := m.off.detail(); d != "" {
		lines = append(lines, d)
	}
	return lines
}

// overflowTipVisible asks the question at DRAW time rather than trusting
// every opener to have dismissed the popup: being passive, it survives
// events it never hears about (a modal opened by a plugin, say).
func (a *App) overflowTipVisible() bool {
	return a.overflowTip.open && a.modal == nil && !a.menuOpen && len(a.overflowTip.lines) > 0
}

// overflowTipContains reports whether a cell is inside the drawn popup,
// using the rect the last draw stamped.
func (a *App) overflowTipContains(x, y int) bool {
	b := a.overflowTip.box
	return b.w > 0 && b.h > 0 && x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h
}

// drawOverflowTip paints the popup through the same measurer and painter
// the two hover surfaces use — one tooltip look in the editor, not
// three.
func (a *App) drawOverflowTip() {
	if !a.overflowTipVisible() {
		// Nothing painted, so nothing may be hit: a stale box would
		// swallow presses over a region that no longer has a popup in it.
		a.overflowTip.box = struct{ x, y, w, h int }{}
		return
	}
	w, h := tooltipSize(a, a.overflowTip.lines)
	mx, my, mw, mh := tooltipPlace(a, w, h, a.overflowTip.ax, a.overflowTip.ay)
	a.overflowTip.box = struct{ x, y, w, h int }{mx, my, mw, mh}
	drawTooltipBox(a, a.overflowTip.lines, nil, mx, my, mw, mh)
}
