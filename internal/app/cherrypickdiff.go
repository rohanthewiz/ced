// =============================================================================
// File: internal/app/cherrypickdiff.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-10-13
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// cherrypickdiff.go is the cherry-pick dialog's DIFF PREVIEW (N-051): a
// pane under the list showing the highlighted commit's message, stat and
// patch, so "is this the fix I want?" is answered without leaving the
// dialog.
//
//	┌ Cherry-pick onto main ───────────────────────────────────────── esc ┐
//	│ From  ‹ feature/parser ›                               alt+b change │
//	│ 5 commits not on main · 1 already applied · applied oldest first    │
//	│ [x] 7c8f3a7    Handle empty input              rohan   2 days ago   │
//	│ [ ] bff5bbb ⚠  Rework the lexer                rohan   2 days ago   │
//	│ touches lexer.go, parse.go · ⚠ parse.go also…          ▾ diff alt+d │
//	├─ bff5bbb ──────────────────────────────── 1–14 of 52 · alt+↑↓ ──────┤
//	│ Rework the lexer                                                    │
//	│ ---                                                                 │
//	│  lexer.go | 40 +++++-----                                           │
//	│ @@ -12,7 +12,9 @@ func lex(s string) []tok {                        │
//	│ …                                                                   │
//	│ [ ] -x  note the origin in each message   [ ] stage only, don't c…  │
//	│ [ Select all ]                          [ Cancel ]  [ Cherry-pick ] │
//	└─────────────────────────────────────────────────────────────────────┘
//
// Decisions:
//
//   - INSIDE THE DIALOG, NOT A SECOND SURFACE. The modal slot is single,
//     and the point of a preview is walking the list with the arrows and
//     watching the diff follow; a viewer you open and close per commit
//     would make that a round trip. So the dialog grows to the window
//     (rect) and splits: the list keeps a third of the room, at least
//     three rows, and the pane takes the rest.
//   - THE DIFF IS WHAT THE PICK WOULD APPLY. `git show --diff-merges=
//     first-parent`: for a merge that is its diff against the first
//     parent, exactly what `-m 1` replays (cherrypick.go). git older than
//     2.31 rejects the flag; the show is retried without it and a merge
//     then shows git's combined diff — still a preview, just not the
//     precise one.
//   - LOADED OFF THE LOOP, CACHED BY HASH. A hash names an immutable
//     commit, so a cached diff never goes stale — not across a change of
//     source branch, not ever — and walking back up the list is instant.
//     The cache is bounded (cherryPickDiffCacheMax entries, dropped whole
//     when full: simpler than an LRU, and a refill is one fork per row).
//     The answer event carries the dialog it belongs to, so a diff that
//     lands while the branch picker has the slot still fills the dialog
//     that picker returns to.
//   - THE LOAD IS ASKED FOR BY THE DRAW. Every way the highlight moves
//     (keys, clicks, a filter, a load landing) ends in a frame, so the
//     pane's draw is the one place that sees each new highlight; asking
//     there instead of at every mover means no mover can forget.
//   - ONE LOAD AT A TIME (paneread.go, N-205). An arrow held down over a
//     git taking 150ms a command had six running. When another commit's
//     diff is wanted, the load of the one left behind gets until
//     cherryPickDiffGrace from its start and is then cancelled, so the
//     commit stopped on never waits long behind a big one passed on the
//     way. Cancelling at once, as the git panel does, was tried: commits of
//     1,500 files load in about the time of a key repeat, and all but the
//     last were cut off just short of the cache. Resting on a commit that is
//     cached wants nothing and cancels nothing. A whole answer is kept
//     however far the highlight has gone, because it can't go stale.
//   - SCROLLED WITH ALT/SHIFT + ARROWS AND THE WHEEL. The bare arrows keep
//     walking the list — that is what makes the preview follow — so the
//     pane takes the modified ones (Alt is safe inside a modal, and Shift
//     covers terminals where tmux eats Alt+arrow), and the wheel over the
//     pane scrolls it instead of the list. The scroll resets when the
//     highlight moves to another commit.
//   - CAPPED AND SAID SO. A diff longer than cherryPickDiffMaxLines ends
//     with a line naming the cut: a silently short diff reads as the
//     whole change.
//   - SIDE BY SIDE AND CHANGE STEPPING come from the shared diff layer
//     (diffview.go): the pane honours the global side-by-side switch,
//     and since the dialog owns the keyboard (the ≡ menu can't reach
//     in) the doors are chords — alt+v flips the layout for every pane,
//     alt+n / alt+p step to the next / previous change. Ignore
//     whitespace is NOT offered here: the cache is keyed by hash, and a
//     preview of what a pick applies should show everything it applies.

package app

import (
	"context"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/crash"
)

const (
	// cherryPickDiffMaxW widens the dialog while the preview is open —
	// patches carry long lines — still short of a whole ultra-wide window,
	// where a centred box keeps the list near the middle of the eye line.
	cherryPickDiffMaxW = 160

	// cherryPickDiffMaxLines caps one commit's preview; the cut is
	// announced on the last line.
	cherryPickDiffMaxLines = 4000

	// cherryPickDiffCacheMax bounds the per-dialog cache of diffs.
	cherryPickDiffCacheMax = 64
)

// cherryPickDiffGrace is how long a load may run once the highlight has left
// it. Long enough for nearly any commit to make it into the cache, short enough
// that waiting it out isn't felt. A var only so a test can stretch it.
var cherryPickDiffGrace = 100 * time.Millisecond

// cherryPickDiffState is the preview pane's part of the dialog.
type cherryPickDiffState struct {
	open bool

	// cache holds each loaded diff by full hash; reads holds the load in
	// flight, so a redraw does not fork a second one.
	cache map[string][]string
	reads paneReads

	// hash is the commit scroll belongs to: when the highlight moves to
	// another commit the scroll starts again from the top. scroll counts
	// DISPLAY rows (diffview.go).
	hash   string
	scroll int

	// pane is diffview.go's layout cache and change cursor.
	pane diffPane
}

// cherryPickDiffEvent carries one loaded diff to the main loop, addressed
// to the dialog that asked for it.
type cherryPickDiffEvent struct {
	when  time.Time
	m     *cherryPickModal
	hash  string
	lines []string
	// read is the load this answers (paneread.go). cut says it was cancelled
	// before git was done, so lines is not the commit's diff.
	read *paneRead
	cut  bool
}

// When satisfies tcell.Event.
func (e *cherryPickDiffEvent) When() time.Time { return e.when }

// handleCherryPickDiff lands a loaded diff in its dialog's cache. Runs on
// the main loop, which owns the dialog's state whether or not it is the
// one on screen; a dialog since closed simply holds it until collected.
//
// A load that was cut short only frees its place: the frame drawn after this
// event asks for the commit the highlight is on by now. read.left is not what
// is asked here, since git may have finished just before the highlight moved.
func (a *App) handleCherryPickDiff(e *cherryPickDiffEvent) {
	d := &e.m.diff
	d.reads.land(e.read)
	if e.cut {
		return
	}
	if d.cache == nil {
		d.cache = map[string][]string{}
	}
	d.cache[e.hash] = e.lines
}

// toggleDiff opens or closes the pane — the alt+d chord and the detail
// row's toggle. The list's height changes with it, so the highlight is
// brought back into view.
func (m *cherryPickModal) toggleDiff(a *App) {
	m.diff.open = !m.diff.open
	m.ensureCursorVisible(a)
}

// cherryPickSplitRows divides avail rows between the list and the pane
// while the preview is open: the list gets what its n commits need, but no
// more than a third of the room (and never less than three rows while
// that fits); the pane keeps at least its header and one body row.
func cherryPickSplitRows(avail, n int) int {
	list := min(max(n, 1), max(avail/3, 3))
	return max(min(list, avail-2), 1)
}

// diffPaneRows locates the pane: its header rule, the first body row and
// how many body rows there are (zero when the window is too short).
func (m *cherryPickModal) diffPaneRows(a *App) (header, top, n int) {
	_, _, _, detail, options, _, _ := m.rowY(a)
	header, top = detail+1, detail+2
	return header, top, max(options-top, 0)
}

// diffPaneContains reports whether (x, y) is on the pane's body — where
// the wheel scrolls the diff rather than the list.
func (m *cherryPickModal) diffPaneContains(a *App, x, y int) bool {
	if !m.diff.open {
		return false
	}
	mx, _, mw, _ := m.rect(a)
	_, top, n := m.diffPaneRows(a)
	return x >= mx && x < mx+mw && y >= top && y < top+n
}

// diffToggleLabel names the toggle by its state, with its chord.
func (m *cherryPickModal) diffToggleLabel() string {
	if m.diff.open {
		return "▾ diff alt+d"
	}
	return "▸ diff alt+d"
}

// diffToggleRect is the toggle's clickable span, at the detail row's
// right end. One rect for draw and hit-test.
func (m *cherryPickModal) diffToggleRect(a *App) btnRect {
	mx, _, mw, _ := m.rect(a)
	_, _, _, dy, _, _, _ := m.rowY(a)
	w := runeLen(m.diffToggleLabel())
	return btnRect{x: mx + mw - 2 - w, y: dy, w: w}
}

// highlighted returns the highlighted commit, if any.
func (m *cherryPickModal) highlighted() (cherryPickCommit, bool) {
	if m.cursor < 0 || m.cursor >= len(m.commits) {
		return cherryPickCommit{}, false
	}
	return m.commits[m.cursor], true
}

// ensureDiff starts loading the highlighted commit's diff unless it is
// cached or a load is in flight, which then makes way if it is another
// commit's. Called from the pane's draw (see the file comment), so whatever is
// still wanted when that load lands is asked for by the next frame.
func (m *cherryPickModal) ensureDiff(a *App) {
	c, ok := m.highlighted()
	if !ok || a.screen == nil {
		return
	}
	d := &m.diff
	if _, ok := d.cache[c.hash]; ok || d.reads.busy(c.hash, false) {
		return
	}
	if len(d.cache) >= cherryPickDiffCacheMax {
		d.cache = nil
	}
	r, ctx := d.reads.begin(c.hash, false)
	r.grace = cherryPickDiffGrace
	scr, root, hash, load, cancel := a.screen, a.rootDir, c.hash, cherryPickDiffLoad, r.cancel
	go func() {
		defer crash.Recover()
		defer cancel()
		lines := load(ctx, root, hash)
		// Asked before the deferred cancel: from there on it would always be so.
		cut := ctx.Err() != nil
		postResult(scr, &cherryPickDiffEvent{when: time.Now(), m: m, hash: hash, lines: lines, read: r, cut: cut})
	}()
}

// cherryPickDiffLoad is loadCherryPickDiff behind a seam, so a test can hold a
// load open. Read on the main loop only, at launch.
var cherryPickDiffLoad = loadCherryPickDiff

// loadCherryPickDiff returns one commit's preview: message, stat, patch.
// Runs off the main loop. See the file comment for the merge flag and its
// fallback; a show that fails both ways is reported in the pane. Once ctx is
// cancelled, what it returns means nothing.
func loadCherryPickDiff(ctx context.Context, rootDir, hash string) []string {
	args := []string{"-C", rootDir, "show", "--no-color", "--format=%B", "--stat", "--patch"}
	out, err := gitReadOutputCtx(ctx, append(args, "--diff-merges=first-parent", hash, "--")...)
	if err != nil {
		out, err = gitReadOutputCtx(ctx, append(args, hash, "--")...)
	}
	if err != nil {
		return []string{"(can't show " + hash + ": " + firstLine(err.Error()) + ")"}
	}
	lines := splitDiffLines(out)
	if len(lines) == 0 {
		return []string{"(no changes)"}
	}
	return capCherryPickDiff(lines, cherryPickDiffMaxLines)
}

// capCherryPickDiff keeps the first max lines and replaces the rest with
// a line that counts them.
func capCherryPickDiff(lines []string, max int) []string {
	if len(lines) <= max {
		return lines
	}
	cut := len(lines) - max
	return append(lines[:max:max], "… "+plural(cut, "more line", "more lines")+
		" not shown (preview capped at "+itoa(max)+")")
}

// diffLines is the highlighted commit's loaded diff, if it has arrived.
func (m *cherryPickModal) diffLines() ([]string, bool) {
	c, ok := m.highlighted()
	if !ok {
		return nil, false
	}
	lines, ok := m.diff.cache[c.hash]
	return lines, ok
}

// syncDiffScroll resets the scroll when the highlight has moved to
// another commit, then clamps it to the loaded diff.
func (m *cherryPickModal) syncDiffScroll(a *App) {
	c, _ := m.highlighted()
	if c.hash != m.diff.hash {
		m.diff.hash, m.diff.scroll = c.hash, 0
	}
	_, _, n := m.diffPaneRows(a)
	m.diff.scroll = clampDiffScroll(m.diff.scroll, len(m.diffRows(a)), n)
}

// diffRows is the highlighted commit's diff laid out in the current mode
// (diffview.go); nil until it has loaded.
func (m *cherryPickModal) diffRows(a *App) []diffRow {
	lines, ok := m.diffLines()
	if !ok {
		return nil
	}
	return m.diff.pane.layout(lines, a.diffSplit)
}

// stepDiff moves the pane to the next (dir > 0) or previous change —
// the alt+n / alt+p chords. The diffStep twin for a pane that isn't a
// tool window: same landing margin, same "k of n" and end-of-list words.
func (m *cherryPickModal) stepDiff(a *App, dir int) {
	if !m.diff.open {
		a.flash("Open the diff first — alt+d")
		return
	}
	m.syncDiffScroll(a)
	rows := m.diffRows(a)
	p := &m.diff.pane
	_, _, n := m.diffPaneRows(a)
	if len(p.starts) == 0 {
		a.flash("No changes here")
		return
	}
	k := p.nextChange(dir, m.diff.scroll, n)
	if k < 0 {
		if dir > 0 {
			a.flash("No next change")
		} else {
			a.flash("No previous change")
		}
		return
	}
	p.cur = k
	m.diff.scroll = clampDiffScroll(p.starts[k]-min(diffNavMargin, n/4), len(rows), n)
	a.flash("Change " + itoa(k+1) + " of " + itoa(len(p.starts)))
}

// scrollDiffBy moves the pane's scroll by delta lines, clamped.
func (m *cherryPickModal) scrollDiffBy(a *App, delta int) {
	m.syncDiffScroll(a)
	m.diff.scroll += delta
	m.syncDiffScroll(a)
}

// scrollDiffKey scrolls the pane for a modified navigation key and reports
// whether the key was one of them (Up/Down a line, PgUp/PgDn a page,
// Home/End the ends).
func (m *cherryPickModal) scrollDiffKey(a *App, k tcell.Key) bool {
	_, _, n := m.diffPaneRows(a)
	switch k {
	case tcell.KeyUp:
		m.scrollDiffBy(a, -1)
	case tcell.KeyDown:
		m.scrollDiffBy(a, 1)
	case tcell.KeyPgUp:
		m.scrollDiffBy(a, -max(n-1, 1))
	case tcell.KeyPgDn:
		m.scrollDiffBy(a, max(n-1, 1))
	case tcell.KeyHome:
		m.scrollDiffBy(a, -cherryPickDiffMaxLines-1)
	case tcell.KeyEnd:
		m.scrollDiffBy(a, cherryPickDiffMaxLines+1)
	default:
		return false
	}
	return true
}

// scrollDiffWheel scrolls the pane for a wheel notch over it.
func (m *cherryPickModal) scrollDiffWheel(a *App, btn tcell.ButtonMask) {
	if btn&tcell.WheelUp != 0 {
		m.scrollDiffBy(a, -wheelLines)
	} else {
		m.scrollDiffBy(a, wheelLines)
	}
}

// drawDiffPane paints the header rule and the body. The body sits on the
// EDITOR background, a well inside the dialog's chrome, which is also the
// background the shared diff palette (gitPanelDiffStyle) is tuned for.
func (m *cherryPickModal) drawDiffPane(a *App) {
	m.ensureDiff(a)
	m.syncDiffScroll(a)
	mx, _, mw, _ := m.rect(a)
	c := a.chrome()
	th := a.theme
	hy, top, n := m.diffPaneRows(a)
	drawHDivider(a.screen, mx, hy, mw, c.border)

	lines, loaded := m.diffLines()
	commit, ok := m.highlighted()
	if ok {
		left := " " + commit.short + " "
		if commit.merge {
			left = " " + commit.short + " vs its first parent "
		}
		drawAt(a.screen, mx+2, hy, left, c.title)
		if loaded && len(lines) > 0 {
			// Counted in display rows — what the pane scrolls by, side by
			// side or not. The chord hints go as far as the width allows,
			// most useful first.
			total := len(m.diffRows(a))
			right := " " + itoa(m.diff.scroll+1) + "–" + itoa(min(m.diff.scroll+n, total)) +
				" of " + itoa(total)
			if total > n {
				right += " · alt+↑↓"
			}
			for _, hint := range []string{" · alt+n/p change", " · alt+v split"} {
				if runeLen(left)+runeLen(right+hint)+6 < mw {
					right += hint
				}
			}
			right += " "
			if rx := mx + mw - 3 - runeLen(right); rx > mx+2+runeLen(left) {
				drawAt(a.screen, rx, hy, right, c.muted)
			}
		}
	}

	well := tcell.StyleDefault.Background(th.BG)
	fillRect(a.screen, mx+1, top, mw-2, n, well)
	switch {
	case !ok:
		drawAt(a.screen, mx+2, top, "No commit highlighted", well.Foreground(th.Muted))
		return
	case !loaded:
		drawAt(a.screen, mx+2, top, "Loading diff…", well.Foreground(th.Muted))
		return
	}
	// One painter for every diff pane (diffview.go): tabs expanded at
	// the hunk's own prefix width (a combined diff from old git has one
	// prefix column per parent), side by side when that's on.
	a.drawDiffRows(lines, &m.diff.pane, m.diffRows(a), m.diffPaint(a))
}

// diffPaint is the preview body's paint geometry — the ONE source for
// the painter and the drag-select hit-test, so a drag lands on the cell
// it was drawn in: two columns inside the dialog's frame, the body rows
// diffPaneRows names.
func (m *cherryPickModal) diffPaint(a *App) diffPaint {
	mx, _, mw, _ := m.rect(a)
	_, top, n := m.diffPaneRows(a)
	th := a.theme
	return diffPaint{
		x: mx + 2, y: top, w: mw - 4, n: n, scroll: m.diff.scroll,
		style: func(line string) tcell.Style { return gitPanelDiffStyle(line, th) },
		bg:    th.BG,
	}
}

// startDiffSelection arms a drag-select when (x, y) is on the preview's
// text (N-087), reporting whether it did. Only with the pane open and the
// highlighted commit's diff loaded — "Loading diff…" is not text.
func (m *cherryPickModal) startDiffSelection(a *App, x, y int) bool {
	if !m.diffPaneContains(a, x, y) {
		return false
	}
	lines, ok := m.diffLines()
	if !ok || len(lines) == 0 {
		return false
	}
	if !m.diff.pane.diffSelStart(lines, m.diffRows(a), m.diffPaint(a), x, y) {
		return false
	}
	m.selecting = true
	return true
}

// extendDiffSelection moves the selection's head to the pointer.
func (m *cherryPickModal) extendDiffSelection(a *App, x, y int) {
	if lines, ok := m.diffLines(); ok {
		m.diff.pane.diffSelExtend(lines, m.diffRows(a), m.diffPaint(a), x, y)
	}
}

// copyDiffSelection puts the preview's selection on both clipboards
// (chatCopy, the shared path), flashing the line count. hint makes an
// empty selection say how to make one — the ⌘C door's courtesy.
func (m *cherryPickModal) copyDiffSelection(a *App, hint bool) {
	lines, ok := m.diffLines()
	text := ""
	if ok {
		text = m.diff.pane.diffSelText(lines, m.diffRows(a))
	}
	if text == "" {
		if hint {
			a.flash("Drag across the diff preview to select text — it copies on release")
		}
		return
	}
	a.chatCopy(text, plural(strings.Count(text, "\n")+1, "line", "lines"))
}
