// =============================================================================
// File: internal/app/findall.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-02
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// findall.go implements "Find all in file": every occurrence of a query
// listed as one compacted row each — line number, then the line's text
// with the hit lit up — in a scrollable popup pinned above the editor,
// directly under the tab bar.
//
// Why this isn't a palette picker. The house rule is that any
// choose-one-from-a-list UI reuses openPicker, and nearly every list in
// ced does. This one can't, for three reasons that are all the point of
// the feature:
//
//   - The grammar is PEEK, not pick. Moving the highlight moves the
//     editor's cursor live, and Esc puts it back. The palette's contract
//     is the opposite — nothing happens until you commit, and dismissal
//     is a no-op.
//   - A click PREVIEWS instead of dismissing. That's what "non-modal"
//     means here: the list keeps the keyboard (Enter accepts, Esc
//     goes back — or stays, once a row was picked), but clicking a row
//     leaves it open so you can walk the hits one by one. A click on a
//     line of code OUTSIDE the list closes it and puts the caret there.
//   - A row is two columns (line number ┃ code), not a label, and the
//     popup must not cover what it's previewing.
//
// That last one drives the geometry: the popup takes its rows OUT of the
// editor band (editorBandRows / editorRect) rather than floating over
// it, so the shortened editor scrolls the previewed line into what's
// left. It takes them off the TOP — list first, then the code it's
// pointing at — and its own bottom border is the handle that re-states
// how many (the seam section below). Unlike the resizable bottom panels
// it still needs no clamp negotiation with them: it is the only thing on
// its edge, so the trade is with the editor alone. It just displaces,
// the way the find bar does at the other end.
//
// It still lives in App.modal: the single slot is what makes it mutually
// exclusive with every other overlay and gets it keyboard/mouse routing
// and draw ordering for free.
//
// …until it is PINNED. The interactive layer at the bottom of this file
// grew the popup into an optional results PANEL: pin it (◇ / p) and the
// same object moves from the modal slot into App.findAllPin, where it
// survives editor clicks and edits like the git panels do — plus a
// filter box narrowing the view (pre-filled with the search expression,
// so the question carries on from where it was asked), per-row dismissal
// (a worklist you burn down), replace-across-survivors through the
// workspace-edit machinery
// (one undo gesture), a re-run button, and stale-row dimming when the
// buffer moves under the list. Unpinned, the peek contract above is
// untouched.

package app

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/history"
	"github.com/rohanthewiz/ced/internal/userconfig"
)

const (
	// findAllChromeRows is the non-row overhead of the popup: top
	// border, title, the filter/replace fields row, divider, bottom
	// border.
	findAllChromeRows = 5
	// findAllVisibleRows is how many result rows the popup shows when
	// the window can afford them. Ten matches the palette/finder so the
	// three list surfaces feel like one instrument.
	findAllVisibleRows = 10
	// findAllMinEditorRows is what the editor keeps no matter what. The
	// popup is a preview surface — squeezing the code it's previewing
	// down to nothing defeats it.
	findAllMinEditorRows = 3
	// findAllMinHeight is the floor: chrome plus a single result row.
	findAllMinHeight = findAllChromeRows + 1
	// findAllMinLineDigits keeps the number column from twitching
	// between widths on files under 100 lines.
	findAllMinLineDigits = 3

	// findAllRightCols is the width of the right-docked column. Wide
	// enough for a line number plus a readable slice of code; anything
	// wider stops being a column and starts being a second editor.
	findAllRightCols = 62
	// findAllMinEditorCols is what the editor keeps when the list docks
	// right — the column twin of findAllMinEditorRows.
	findAllMinEditorCols = 34
	// findAllMinWidth is the narrowest the column may be squeezed to
	// before it stops being able to say anything.
	findAllMinWidth = 24
	// findAllDockBtnW is the dock button's cell width: glyph plus a
	// pad either side, so it's a comfortable click target.
	findAllDockBtnW = 3
	// findAllMinDrawWidth is the narrowest column draw will paint into
	// at all — below it the frame, the title and the row's own furniture
	// have nowhere to go. Named rather than inlined because the overflow
	// markers ask the same question from another file, and a second copy
	// of the number is how a marker ends up painted into a panel that
	// never drew (overflow.go, the one-enumerator rule).
	findAllMinDrawWidth = 12
	// findAllRevertFullW is the narrowest frame that spells the revert
	// button out in full. At the right dock's default 62 columns the
	// title still keeps ~25 cells; narrower than this it shrinks to ↺.
	findAllRevertFullW = 56
)

// findAllRow is one result: where the hit is in the buffer, plus the
// compacted text to paint for it and where the hit falls inside that
// text. The display fields are derived once at open — the list is
// re-drawn on every event and re-deriving them per frame would scan the
// whole match set for nothing.
type findAllRow struct {
	line  int // 0-based buffer line
	col   int // rune column of the match start in the buffer
	width int // rune width of the match
	text  string
	hit   int // rune index of the match within text
	hitW  int // runes of text the match covers (0 = nothing to light up)

	// path is the file the hit lives in, set only in project mode
	// (projectsearch.go). Empty means "the tab this list was opened
	// against", which is every row of an in-file search. label is the
	// left column's text — the line number alone in file mode, the
	// relative path and line together in project mode.
	path  string
	label string

	// nth is which of its source line's hits a Find in book row is, counted
	// from 0: its col is a column of the page's text, not of the line
	// (booksearch.go).
	nth int

	// before and becomes are a RECIPE row's edit (recipes.go): the whole
	// line as scanned, which must still be there for the row to apply, and
	// the text that replaces [col, col+width) of it. Unset on every other
	// list, whose replacement comes from the replace box.
	before  string
	becomes string

	// dismissed marks a row the user struck off (the ✕ / Delete
	// gesture): it leaves the view but not the slice, so indices held
	// elsewhere stay valid and a re-run resets the worklist cleanly.
	dismissed bool
}

// Field focus for the list's two inputs. The list itself is the default
// owner; a field only holds the keyboard while the user is in it.
const (
	findAllFocusList = iota
	findAllFocusFilter
	findAllFocusReplace
)

// findAllModal is one Find-all session: the resolved result list, where
// the highlight sits, and — the part that makes Esc mean something —
// the exact view state the popup was opened from.
type findAllModal struct {
	query string
	// file is the tab an in-file list is about, nil for the lists that
	// span files. By POINTER, never by its place in the strip: a pinned
	// list outlives tabs closing beside it and groups re-ordering them, and
	// an index would then aim every row, and Replace, at some other file.
	file *editor.Tab
	rows []findAllRow

	// view is the display order: indices into rows that survive the
	// filter and the dismissals, rebuilt by rebuildView. selected and
	// scroll are VIEW positions — everything the user sees, points at,
	// or replaces goes through this indirection, so "the results" and
	// "the results still standing" can never disagree.
	view []int

	selected int
	scroll   int

	// pinned turns the popup into a docked panel (held in
	// App.findAllPin, not the modal slot): the editor gets its keyboard
	// and clicks back, and the list stays put as a worklist. Unpinned
	// keeps the original PEEK contract to the letter.
	pinned bool
	// focus names which input owns keys: the list (default), the
	// filter box, or the replace box.
	focus int
	// filter narrows the DISPLAYED rows (never re-runs the search) —
	// a second, cheaper question asked of results already in hand.
	filter textField
	// seed is what the filter box was PRE-FILLED with at open: the search
	// expression itself, so the list arrives holding the question it just
	// answered and typing on carries straight on narrowing it, rather than
	// starting from an empty box that first has to be re-typed.
	//
	// While the box still holds exactly the seed it narrows NOTHING — see
	// filterNeedle. Producers whose query is not text the rows contain
	// (the workspace-edit receipt, whose query is a LABEL) leave it empty.
	seed string
	// replace holds the replacement text for "Replace in N results".
	replace textField
	// replHist is the replace box's history dropdown (searchhistory.go):
	// the same replacement list the find bar's Repl▾ row offers, since
	// the confirmed replace already records into it. The filter box has
	// none on purpose — it narrows results in hand, it doesn't search.
	replHist histDrop

	// Origin view state, restored verbatim by abort and by the ↺ revert
	// loc button. Cursor and Anchor are written back as plain fields (not
	// MoveCursorTo) precisely so cursorMoved stays clear and Render's
	// EnsureVisible doesn't second-guess the restored scroll — see the
	// note in abort. Captured by captureOrigin for every producer, project
	// mode included: a project list's clicks open OTHER files, so going
	// back means returning to originTab as well as to its view.
	//
	// originTab is held by pointer for file's reason: a pinned list
	// outlives tab switches, closes and tab-group reordering, and
	// revertLocation re-finds the tab with tabIndexOf (nil once closed).
	originTab     *editor.Tab
	origin        editor.Position
	originAnchor  editor.Position
	originScrollY int
	originScrollX int
	originPage    editor.MDPlace // the preview's half; zero off one

	// Find state the tab carried before the popup borrowed it to paint
	// every occurrence. Restored on both exits, so the highlight set
	// lives exactly as long as the list that explains it.
	priorQuery   string
	priorMatches []editor.Match
	priorIndex   int
	priorOpts    editor.FindOptions

	// opts are the find bar's Aa / |W| toggles as they stood when the
	// list opened. SNAPSHOTTED rather than read live: the list is the
	// answer to one question, and ⟳, the stale check and the replace
	// plan must keep asking that question even if a toggle flips while a
	// pinned list is still up. The title names them (findOptionsNote),
	// since the bar that shows them lit is usually not on screen.
	opts editor.FindOptions
	// match is query compiled under opts, built on first use (matcher)
	// and reused by every stale check and replace expansion — rowStale
	// runs per visible row per frame, and recompiling a regex there
	// would be the draw loop's most expensive line. matchKey is the
	// (query, opts) it was built from, so a producer that ever rewrote
	// either gets a fresh one instead of a stale answer.
	match    *editor.Matcher
	matchKey string

	// scopeDir is the folder a project-mode TEXT search was narrowed to
	// ("Find all in folder", projectsearch.go); "" = the whole project.
	// Snapshotted like opts so ⟳ re-asks the same question. scopeName is
	// its display form, captured at open so the title doesn't have to
	// reach back into the App to spell it.
	scopeDir  string
	scopeName string

	// previewed records whether we ever moved the cursor. Nothing to
	// put back if we didn't, and restoring anyway would fight a
	// background reload that clamped the cursor for a good reason.
	previewed bool

	// picked records that the user CHOSE a row themselves — a single
	// click on it, or walking the highlight with the keyboard (↑↓, PgUp/
	// PgDn, Home/End). It flips what Esc means: before any pick the list
	// is a peek and Esc puts the view back; after one, the row moved to
	// was the answer and Esc keeps it (escape). ↺ revert loc is the way
	// back from either state.
	//
	// Keyboard walking counts too (N-092): the two gestures preview the
	// same way, so a list where Esc kept a clicked row but threw away an
	// arrowed-to one would make the same screen mean two things. Only
	// the list's OWN moves don't pick — the open's nearest-hit preview,
	// ⟳'s re-anchor, a dismissal sliding the highlight — which is why
	// the flag is set at the gestures, not in selectRow.
	//
	// This is the ONE exception to "Esc goes back" across the find
	// surfaces (the find bar and the live prompt always go back): a row
	// the user picked in the list is an answer they gave, where a hit
	// the bar or the prompt jumped to is one the search gave them.
	picked bool

	// project switches the list from "occurrences in this buffer" to
	// "occurrences in the project" (projectsearch.go). It changes three
	// things and nothing else: rows carry a path, walking the list does
	// NOT preview, and accept opens the file the row names. See the
	// project-mode note at the top of projectsearch.go for why the peek
	// contract deliberately stops at the file boundary.
	project bool
	// truncated marks a project search that hit the result cap, so the
	// title can say so — a silently short list reads as "that's all of
	// them", the one wrong answer a search can give.
	truncated bool
	// heading renames the list for a project-mode producer that is not a
	// text search — "References to" (lspreferences.go). It is the ONLY
	// thing such a producer is allowed to change: a second cross-file
	// list that behaved differently row-for-row would be a second feature
	// wearing this one's face. Empty means "Find all in project".
	heading string
	// recipe is the plugin recipe this list is a preview of (recipes.go),
	// nil for every other producer. It is the one exception to heading's
	// rule, and a narrow one: the replacement is already decided, so the
	// replace box goes, the button (and the y key) APPLY the listed rows,
	// and ⟳ runs the recipe again. Rows, filter, pin, dock, dismissal and
	// the Esc contract are the project list's own.
	recipe *recipeRun
	// book marks the list Find in book opens (booksearch.go). Its rows are
	// places on PAGES: opening one turns to the page instead of opening a
	// file, and there is no replacing, the text not being the source's.
	book bool
	// originLoc is the origin as a navigation entry, for the list whose
	// origin tab may not be there to go back to. Unset on the others.
	originLoc navLoc

	// rerunSeq is the number (App.projectSearchSeq) of the search this
	// project-mode list's own ⟳ started, 0 when none is out.
	rerunSeq int
}

// filterOnly reports whether the list has a filter box and no replace box.
func (m *findAllModal) filterOnly() bool { return m.recipe != nil || m.book }

// -----------------------------------------------------------------------------
// Entry points
// -----------------------------------------------------------------------------

// menuFindAll is the ≡ / Esc-F entry point: list every occurrence of a
// selected region, or ask what to look for (see openFindAll).
func (a *App) menuFindAll() {
	a.closeMenu()
	a.openFindAll()
}

// openFindAll resolves a query and shows the list. A single-line
// selection runs straight away; everything else goes through the
// prompt, pre-filled with the find bar's query if any (never the caret's
// word, see findAllPromptSeed). The prompt
// path is why this is split from showFindAll: promptModal closes itself
// before running its callback, so the callback lands in an empty modal
// slot.
func (a *App) openFindAll() {
	tab := a.activeTabPtr()
	if tab == nil || tab.IsImage() {
		return
	}
	if q := a.findAllSelectionQuery(); q != "" {
		a.showFindAll(q)
		return
	}
	// Read the seed BEFORE opening the prompt: openModal → closeAllModals
	// wipes the find bar's field, which is one of the things seeding it.
	// (Argument evaluation order already guarantees this; the local makes
	// the dependency visible so a later refactor can't quietly break it.)
	seed := a.findAllPromptSeed()
	// Opened over the find bar, the search started THERE: the bar's
	// origin is where Esc should go back to. Read before openModal's
	// closeAllModals closes the bar.
	var from viewMark
	if a.findOpen {
		from = a.findFrom
	}
	// The prompt is LIVE (findalllive.go): it searches from the start —
	// on the seed now, then on every edit — and every exit hands back
	// what it borrowed. The callback restores BEFORE showFindAll so the
	// list's origin is where the user was, not the prompt's last preview.
	var live *findAllLive
	pm := a.openFindPrompt("Find all in file", "lists every match", seed, func(app *App, v string) {
		live.restore(app)
		app.showFindAll(v)
	})
	live = newFindAllLive(a)
	live.inherit(from)
	pm.bottom = true
	pm.onEdit = live.update
	pm.onCancel = live.restore
	pm.onClickAway = live.clickAway
	pm.status = live.status
	live.update(a, seed)
}

// openFindAllFromBar is the find bar's Down-arrow gesture: turn what's
// typed into the full list. The bar closes on the way (openModal's
// closeAllModals does it), which is why the query is captured first —
// the list is the same search in another shape, not a second one.
//
// Same search, same origin: the list's Esc and ↺ revert loc go back to
// where the user was when the BAR opened, not to the bar's current hit
// (a place the search put them, not one they chose). The list still
// OPENS on that hit — showFindAll starts at the hit at or after the
// caret — so nothing on screen jumps at the hand-over.
func (a *App) openFindAllFromBar() {
	if len(a.findField.value) == 0 {
		return
	}
	from := a.findFrom
	a.showFindAll(a.findField.String())
	if m, ok := a.modal.(*findAllModal); ok && from.tab != nil && from.tab == m.originTab {
		m.origin, m.originAnchor = from.cursor, from.anchor
		m.originScrollY, m.originScrollX = from.scrollY, from.scrollX
		m.originPage = from.page
	}
}

// findAllSelectionQuery is the ONE thing a find verb searches for
// without asking: a single-line selection. A highlighted region is an
// explicit gesture — the user pointed at the exact text — so a prompt
// there could only ever be answered "yes, that", which makes it a
// keystroke charged for nothing.
//
// It is shared by every find verb in the editor — this list, find in
// project, the editor's right-click "Find all", and the find bar, which
// opens seeded with it (find.go). One spelling, so a selection means
// the same thing whichever of them the user reaches for; two would drift
// exactly where a user would notice.
//
// Everything else the context merely IMPLIES (what's left in the find
// bar, the word the cursor happens to be sitting in), and an implication
// is a guess. Guesses belong in the prompt as a pre-fill
// (findAllPromptSeed, projectSearchSeed), where Enter accepts one and
// typing replaces it — though the in-file prompt takes only the bar's
// query, because it searches its pre-fill at once —
// a search that silently answers a question the user didn't ask costs
// more than the key it saved, because the result list is indistinguish-
// able from a correct answer to the wrong query.
//
// A multi-line selection is deliberately NOT one of these: FindAll
// matches within a line, so a blob with newlines in it is not a search
// term. It falls through to the prompt like every other unclear case.
//
// With regex on, the selection comes back QUOTED (findLiteral): it is
// still "exactly that text", spelled as a pattern.
//
// On a markdown preview the selection is the one dragged over the page. The
// source's own is out of sight there, so searching for it would answer a
// question the user can't see being asked.
func (a *App) findAllSelectionQuery() string {
	if a.markdownTab() != nil {
		sel := strings.TrimSpace(a.mdSelText())
		if strings.ContainsRune(sel, '\n') {
			return ""
		}
		return a.findLiteral(sel)
	}
	tab := a.activeTabPtr()
	if tab == nil || tab.Buffer == nil || !tab.HasSelection() {
		return ""
	}
	sel := tab.SelectionText()
	if sel == "" || strings.ContainsRune(sel, '\n') {
		return ""
	}
	return a.findLiteral(sel)
}

// findAllPromptSeed is what pre-fills the Find all in file prompt: what's
// in the find bar (the user typed it), else nothing.
//
// The word under the caret is deliberately NOT a seed here, though Find
// all in project still offers it (projectSearchSeed). This prompt is LIVE
// (findalllive.go): its pre-fill is searched the moment it opens, which
// tints the file and moves the caret to a preview. A word the caret
// merely happens to sit in was never pointed at, so a search on it is
// an answer to a question nobody asked, and the caret moves away before
// the user has typed anything. Only a selection names the text, and a
// single-line one never reaches this prompt (findAllSelectionQuery runs
// it silently).
func (a *App) findAllPromptSeed() string {
	if a.findOpen && len(a.findField.value) > 0 {
		return a.findField.String()
	}
	return ""
}

// caretWordSeed is the word the caret sits in (or just after), quoted
// under regex. Empty when the caret is in whitespace or there is no
// buffer. It is a GUESS, so only an inert prompt (Find all in project) may
// use it as a pre-fill; see findAllPromptSeed for why the live one
// doesn't.
func (a *App) caretWordSeed() string {
	tab := a.activeTabPtr()
	if tab == nil || tab.Buffer == nil || tab.IsMarkdownView() {
		return "" // a preview shows no caret to guess from
	}
	if tab.Cursor.Line < 0 || tab.Cursor.Line >= len(tab.Buffer.Lines) {
		return ""
	}
	runes := []rune(tab.Buffer.Lines[tab.Cursor.Line])
	if start, end, ok := editor.WordRange(runes, tab.Cursor.Col); ok {
		// The word is pointed-at text, so it is quoted under regex like
		// a selection is; the find bar's query is typed, so not.
		return a.findLiteral(string(runes[start:end]))
	}
	return ""
}

// showFindAll runs the search and opens the popup on its results. A miss
// flashes instead of opening an empty list — a popup with nothing in it
// makes the user dismiss a box to learn "no".
func (a *App) showFindAll(query string) {
	tab := a.activeTabPtr()
	if tab == nil || tab.IsImage() || tab.Buffer == nil || query == "" {
		return
	}
	// Remembered before the miss check: a query with no hits in THIS
	// file is often the one wanted in the next file, or across the
	// project a moment later (searchhistory.go).
	a.recordSearch(history.SearchFind, query)
	opts := a.findOptions()
	// A pattern that doesn't compile is explained, not reported as a
	// miss — "no occurrences of `(foo`" would send the user looking for
	// a problem in the file rather than in the pattern.
	if err := editor.FindQueryError(query, opts); err != nil {
		a.flash(fmt.Sprintf("Find all: bad regex %s: %v", quoteTyped(query), err))
		return
	}
	matches := editor.FindAllOpts(tab.Buffer, query, opts)
	if len(matches) == 0 {
		// The options are named in the miss too: "no occurrences" of a
		// word the user can see on screen is baffling unless it says it
		// was looking case-sensitively.
		a.flash(fmt.Sprintf("Find all: no occurrences of %s in this file%s", quoteTyped(query), findOptionsNote(opts)))
		return
	}

	m := &findAllModal{
		query: query,
		file:  tab,
		rows:  findAllRowsFor(tab.Buffer, matches),
		// The filter box opens holding the search expression, caret at the
		// end, so "/" and another keystroke keeps narrowing the same
		// question instead of restating it. Inert until edited — see seed.
		filter: newTextField(findAllFilterSeed(query, opts)),
		seed:   findAllFilterSeed(query, opts),
		opts:   opts,
	}
	// A fresh list replaces any pinned survivor from an earlier search —
	// two lists answering different questions would fight over the band.
	// First of all, since it hands back the tint it borrowed: once this
	// list's own is on, that would wipe it.
	a.dropFindAllPin()
	// Before borrowFind below and before the first preview: the origin
	// is the view the user was looking at, not one the list produced.
	m.captureOrigin(a)
	// Borrow the tab's find state so the editor tints every occurrence
	// while the list is up: the popup and the code behind it then agree
	// about what "all of them" means, and the previewed row paints as
	// the current match for free (findSource reads FindIndex).
	m.borrowFind(tab)
	m.rebuildView()
	// Start on the hit at or after the cursor — the same "nearest, not
	// first" rule the find bar uses, so opening the list from where you
	// are doesn't jump you to the top of the file. Fresh list: view
	// position and match index still coincide.
	if idx := editor.FirstMatchAtOrAfter(matches, a.findStartPos(tab)); idx > 0 {
		m.selected = idx
	}
	a.openModal(m)
	m.preview(a)
}

// findStartPos is where in the source a list of tab's matches starts from:
// the caret. A preview shows no caret, so there it is the line at the top
// of the pane, unless the caret's line is in view, which is where the find
// bar leaves it.
func (a *App) findStartPos(tab *editor.Tab) editor.Position {
	if !tab.IsMarkdownView() {
		return tab.Cursor
	}
	rows := a.markdownRows(tab)
	_, _, _, eh := a.editorRect()
	if row := editor.MDRowForLine(rows, tab.Cursor.Line); row >= tab.MDScroll && row < tab.MDScroll+eh {
		return tab.Cursor
	}
	return editor.Position{Line: max(tab.MDTopLine(rows), 0)}
}

// hasFindAll reports whether the active tab can be searched — the ≡ row's
// enable predicate, shared in spirit with hasFindable.
func (a *App) hasFindAll() bool { return a.hasFindable() }

// -----------------------------------------------------------------------------
// Rows
// -----------------------------------------------------------------------------

// findAllRowsFor compacts each match's line into one display row.
func findAllRowsFor(buf *editor.Buffer, matches []editor.Match) []findAllRow {
	rows := make([]findAllRow, 0, len(matches))
	for _, mt := range matches {
		if mt.Line < 0 || mt.Line >= len(buf.Lines) {
			continue
		}
		text, trimmed := compactLine(buf.Lines[mt.Line])
		n := utf8.RuneCountInString(text) // hit is an index into it
		hit, hitW := mt.Col-trimmed, mt.Width
		if hit < 0 {
			// The hit starts inside the indentation we trimmed off (a
			// whitespace query). Clip it rather than drop the row — the
			// row still answers "which line", which is the job.
			hitW += hit
			hit = 0
		}
		if hit > n {
			hit, hitW = n, 0
		}
		if hit+hitW > n {
			hitW = n - hit
		}
		if hitW < 0 {
			hitW = 0
		}
		rows = append(rows, findAllRow{
			line: mt.Line, col: mt.Col, width: mt.Width,
			text: text, hit: hit, hitW: hitW,
			label: strconv.Itoa(mt.Line + 1),
		})
	}
	return rows
}

// rebuildView recomputes the display order from the filter and the
// dismissals, keeping the highlight on the same underlying row when it
// survives and clamping it when it doesn't. Document order is
// preserved on purpose — the filter narrows the list, it does not
// re-rank it, so row N is always above row N+1 the way the file reads.
func (m *findAllModal) rebuildView() {
	prev := -1
	if m.selected >= 0 && m.selected < len(m.view) {
		prev = m.view[m.selected]
	}
	needle := m.filterNeedle()
	m.view = m.view[:0]
	for i := range m.rows {
		if m.rows[i].dismissed {
			continue
		}
		if needle != "" &&
			!strings.Contains(strings.ToLower(m.rows[i].text), needle) &&
			!strings.Contains(strings.ToLower(m.rows[i].label), needle) {
			continue
		}
		m.view = append(m.view, i)
	}
	m.selected = 0
	for vi, ri := range m.view {
		if ri >= prev && prev >= 0 {
			m.selected = vi
			break
		}
	}
	if m.selected >= len(m.view) {
		m.selected = len(m.view) - 1
	}
	if m.selected < 0 {
		m.selected = 0
	}
}

// filterNeedle is the text the view is currently narrowed by, folded for
// a case-insensitive match, or "" when the box is doing nothing.
//
// The box does nothing in two cases, and the second is the reason this is
// a method rather than an inline TrimSpace. An empty box is the obvious
// one. The other is a box still holding exactly the SEED — the query the
// search was run with — because a display row is compacted (leading
// indentation stripped, interior tabs rendered as one space), so a query
// carrying a tab, or one that matched inside the indentation, is not
// literally present in its own results. Filtering by it would open the
// list empty on the very search that produced every row in it. Editing
// the box by a single rune hands filtering over to the ordinary contains
// rule; in the overwhelmingly common case the two agree anyway, since a
// row's text does contain the query that found it.
func (m *findAllModal) filterNeedle() string {
	s := m.filter.String()
	if s == m.seed { // covers the empty box when nothing was seeded
		return ""
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// findAllFilterSeed is what a text search's filter box opens holding:
// the query, so typing on keeps narrowing the same question (see seed) —
// except under regex. The box is a plain substring filter, and a pattern
// is not a substring: `fo+` with one more rune typed would filter for
// the literal text "fo+x", which no row contains. An empty box can't
// suggest that the box speaks regex.
func findAllFilterSeed(query string, opts editor.FindOptions) string {
	if opts.Regex {
		return ""
	}
	return query
}

// matcher returns the list's query compiled under its snapshotted
// options, cached (see match). A pattern that no longer compiles can't
// happen for a list that opened (it found hits), so an error degrades to
// the nil Matcher, which matches nothing — every row then reads stale
// rather than being replaced on a guess.
func (m *findAllModal) matcher() *editor.Matcher {
	key := fmt.Sprintf("%t%t%t\x00%s", m.opts.CaseSensitive, m.opts.WholeWord, m.opts.Regex, m.query)
	// Keyed on the key alone, not on match == nil: an empty query
	// legitimately compiles to the nil Matcher, and that answer is as
	// cacheable as any other.
	if m.matchKey != key {
		m.match, _ = editor.NewMatcher(m.query, m.opts)
		m.matchKey = key
	}
	return m.match
}

// viewRow returns the row behind view position vi, or nil.
func (m *findAllModal) viewRow(vi int) *findAllRow {
	if vi < 0 || vi >= len(m.view) {
		return nil
	}
	return &m.rows[m.view[vi]]
}

// selectedRow is the row under the highlight, or nil on an empty view.
func (m *findAllModal) selectedRow() *findAllRow { return m.viewRow(m.selected) }

// compactLine strips a line's leading indentation and renders interior
// tabs as a single space, returning the display text and how many runes
// came off the front.
//
// A tab becomes ONE space rather than an IndentUnit-width expansion on
// purpose: it keeps the display text aligned rune-for-rune with the
// buffer's columns, so a match column maps to a display column by
// subtracting the trim. No width table, nothing to drift.
func compactLine(s string) (string, int) {
	runes := []rune(s)
	i := 0
	for i < len(runes) && (runes[i] == ' ' || runes[i] == '\t') {
		i++
	}
	out := make([]rune, 0, len(runes)-i)
	for _, r := range runes[i:] {
		if r == '\t' {
			r = ' '
		}
		out = append(out, r)
	}
	return string(out), i
}

// -----------------------------------------------------------------------------
// Preview / accept / abort
// -----------------------------------------------------------------------------

// tab returns the tab the list was opened against, or nil if it's gone.
// Looked up in the strip each time, so a closed tab can't be resurrected by
// a list still holding its pointer (closeTab drops a pinned one, but this
// keeps that from being load-bearing).
func (m *findAllModal) tab(a *App) *editor.Tab {
	if m.file == nil || a.tabIndexOf(m.file) < 0 {
		return nil
	}
	return m.file
}

// preview moves the editor onto the highlighted row WITHOUT committing to
// it. MoveCursorTo (not FocusCurrentMatch) because it clamps: a
// background reload can shrink the buffer under an open popup, and a
// cursor past the end of a line is not a state the editor should have to
// survive. Dropping secondary carets is the documented cost of any
// explicit jump.
//
// An OFF-SCREEN hit is CENTERED rather than merely scrolled into view:
// EnsureVisible's minimal scroll parks it on the last row, which shows
// the lines before it and nothing after — no use when the question is
// "what is this line doing?". A hit already on screen is left exactly
// where it is, because scrolling the code out from under a line the
// user can already see is motion that buys nothing. So walking a
// cluster of nearby hits holds the view still, and falling out of the
// band re-centers once. The band is read AFTER the popup is installed,
// so it's the shortened one.
func (m *findAllModal) preview(a *App) {
	// Project mode walks rows without touching any buffer — the row
	// itself is the preview. See projectsearch.go for why.
	if m.project {
		m.ensureRowVisible(a)
		return
	}
	tab := m.tab(a)
	r := m.selectedRow()
	if tab == nil || r == nil {
		return
	}
	if ri := m.view[m.selected]; ri < len(tab.FindMatches) {
		tab.FindIndex = ri // paint this hit as the current one
	}
	tab.MoveCursorTo(editor.Position{Line: r.line, Col: r.col}, false)
	// Left alone, the on-screen case still gets Render's reveal off the
	// flags set here: the jump margin nudges a hit sitting on the view's
	// top or bottom row inward (otherwise a vertical no-op), and the
	// column rule keeps a long line's match in view.
	tab.MarkJump()
	if _, _, ew, eh := a.editorRect(); !tab.CursorLineVisible(eh) {
		tab.CenterOnCursor(ew, eh)
	}
	m.previewed = true
	m.ensureRowVisible(a)
}

// accept settles where the preview left the cursor and closes. Enter, a
// double-click on a row, and a click outside that lands on no line of
// code (the tree, the tab bar) all come here — "this is the place I
// wanted". A click ON a line of code goes there instead (settleAt), and
// Esc goes back unless a row was picked (escape). A PINNED list commits the jump but stays put:
// it is a worklist, and accepting one item doesn't finish the list.
func (m *findAllModal) accept(a *App) {
	if m.project {
		m.openSelected(a)
		return
	}
	if m.pinned {
		return // the preview already parked the cursor; the panel stays
	}
	m.restoreFind(a)
	a.closeModal()
}

// replaced is the replacedModal hook: an unprompted modal took the slot
// (a references answer, a confirm, any closeAllModals) while the list was
// up. That is one of the "other dismissals", which ACCEPT — the caret
// stays where the last preview left it, as a click on the tree would
// leave it — and like every accept it hands the borrowed tint back, which
// is what used to be skipped (N-093). Only an unpinned list is ever in
// the slot; a pinned panel lives in findAllPin and is untouched.
func (m *findAllModal) replaced(a *App) {
	m.restoreFind(a)
}

// abort puts the view back exactly as it was and closes.
//
// RestoreView rather than MoveCursorTo: the captured SCROLL is part of
// what's being restored, and MoveCursorTo would arm the next Render's
// EnsureVisible to scroll over the top of it (see the editor-side note).
// Nothing to put back if we never previewed.
func (m *findAllModal) abort(a *App) {
	if tab := m.tab(a); tab != nil && m.previewed {
		tab.RestoreView(m.origin, m.originAnchor, m.originScrollY, m.originScrollX)
		tab.MDReturnTo(m.originPage)
	}
	m.restoreFind(a)
	a.closeModal()
}

// captureOrigin records where the user was when the list opened — the
// active tab and its exact view — so ↺ revert loc (and, in-file, Esc
// before any pick) can put it back. Called by every producer before its
// first preview or jump; a list opened with no tab at all records nil
// and its revert only closes.
func (m *findAllModal) captureOrigin(a *App) {
	tab := a.activeTabPtr()
	m.originTab = tab
	if tab == nil {
		return
	}
	m.origin = tab.Cursor
	m.originAnchor = tab.Anchor
	m.originScrollY = tab.ScrollY
	m.originScrollX = tab.ScrollX
	m.originPage = tab.MDPlace()
}

// escape is the list's Esc, and it depends on whether a row was PICKED
// (clicked, or walked to with the keyboard — see picked):
//
//	nothing picked →  abort: only the open's own preview moved, put it back
//	picked a row   →  accept: that was the choice, stay on it
//
// Project mode always aborts, which already keeps the user where a click
// took them — its abort restores nothing (walking previews nothing, and
// a click's jump is the user's own navigation). Accepting there would be
// WRONG after arrowing: accept opens the HIGHLIGHTED row's file, which is
// not the one on screen.
//
// Staying without a pick has its own gestures: Enter or a double-click
// on a row (accept), or a click on a line of code outside the list,
// which goes to THAT line (settleAt).
func (m *findAllModal) escape(a *App) {
	if m.picked && !m.project {
		m.accept(a)
		return
	}
	m.abort(a)
}

// settleAt is a press OUTSIDE the unpinned list that lands on a line of
// code: close the list (handing back the borrowed tint, like accept) and
// put the caret on the line clicked. Reports false — the caller then
// accepts as before — when the press hit no line (tree, tab bar, status
// bar, below the last line).
//
// The position is resolved BEFORE the list closes, against the layout
// the user aimed at: the list took its rows (or columns) out of the
// editor band, and once it goes the same screen row shows a different
// line. ScrollY is a line index, so the clicked line stays in view in
// the taller band and MoveCursorTo's minimal reveal is a no-op. No drag
// is started for the same reason — motion after the close would be
// measured against the new band, a list's height off from the press.
//
// A press in the pane beside goes to that pane, whatever it lands on
// there: with no line under it (a page, an image, the rows past the end)
// "the place I wanted" is still that pane, and accept would leave the
// user in this one or, in project mode, open the highlighted row's file.
func (m *findAllModal) settleAt(a *App, x, y int) bool {
	beside := a.otherPaneContains(x, y)
	pos, ok := a.editorLineAt(x, y)
	if !ok && !beside {
		return false
	}
	// Before the panes change over: with one file in both, its Tab stands
	// for the view being worked in, and the tint was lent by THIS one.
	m.restoreFind(a)
	a.closeModal()
	a.settleInPane(beside, pos, ok)
	return true
}

// settleInPane is the end of a click past a list or a prompt that has just
// closed: to the other pane if it was clicked in, and to the line clicked
// if there was one.
func (a *App) settleInPane(beside bool, pos editor.Position, onLine bool) {
	if beside {
		a.focusOtherPane()
	}
	if onLine {
		a.activeTabPtr().MoveCursorTo(pos, false)
	}
}

// editorLineAt resolves a press to the buffer position it lands on in the
// view under it (either pane's), measured against the layout on screen
// NOW. ok=false off the editor's text area, past the last line, or on a
// tab with no caret to place (an image, a markdown preview). Shared by
// the Find-all list's and the live prompt's click-away (findalllive.go).
func (a *App) editorLineAt(x, y int) (editor.Position, bool) {
	v, ok := a.viewAt(x, y)
	if !ok || v.tab.Buffer == nil || v.tab.IsImage() || v.tab.IsMarkdownView() {
		return editor.Position{}, false
	}
	return v.tab.HitTest(v.x, v.y, v.w, v.h)
}

// revertLocation is ↺ revert loc (and the list's r key): back to the tab
// and view the list was opened from, whatever has happened since —
// previews, clicks, project-mode jumps into other files.
//
// Unpinned it then closes, being the explicit "cancel" now that Esc may
// keep a picked row. Pinned it leaves the panel up: the panel is
// furniture that only ✕ closes, and a worklist the user wants to keep
// working through shouldn't vanish because they glanced back home.
//
// The modal closes BEFORE the switch and the restore so the band the
// editor is measured against is the full one; RestoreView writes the
// captured scroll verbatim either way. picked is cleared so a pinned
// list that is later unpinned starts again from the peek contract.
func (m *findAllModal) revertLocation(a *App) {
	m.picked = false
	if !m.pinned {
		m.restoreFind(a)
		a.closeModal()
	}
	tab := m.originTab
	if tab == nil {
		return // opened with no tab: there is no location to go back to
	}
	idx := a.tabIndexOf(tab)
	if idx < 0 && m.originLoc.path != "" {
		a.gotoNavLoc(m.originLoc) // flashes if the file is gone too
		return
	}
	if idx < 0 {
		a.flash("Revert location: the tab the list was opened from is closed")
		return
	}
	// switchToTab is the one funnel for tab switches (nav history,
	// auto-save of the departing tab); it is a no-op on the active tab.
	a.switchToTab(idx)
	tab.RestoreView(m.origin, m.originAnchor, m.originScrollY, m.originScrollX)
	tab.MDReturnTo(m.originPage)
}

// menuFindAllRevert is the ≡ Find row "Find all: revert location" — the
// keyboard door to ↺ for a PINNED panel, whose list no longer holds the
// keyboard (the editor does), so its `r` can't be typed. Unpinned the
// list owns the keyboard and r is the door; the ≡ menu can't open over
// it anyway (a click outside settles the list). With no list up the row
// stays clickable and says why, the house rule for unavailable rows.
func (a *App) menuFindAllRevert() {
	a.closeMenu()
	m := a.findAllVisible()
	if m == nil {
		a.flash("Revert location: no Find all list is open")
		return
	}
	m.revertLocation(a)
}

// borrowFind puts the list's search on tab, remembering what was there for
// restoreFind. The options go on first, and they must be the list's: preview
// indexes tab.FindMatches by ROW, so a tint scanned under different options
// (the tab's last pushed copy can lag the App's toggles) would be a
// different-length list and the lit "current" hit would land on some other
// row's match.
func (m *findAllModal) borrowFind(tab *editor.Tab) {
	m.priorQuery, m.priorMatches = tab.FindQuery, tab.FindMatches
	m.priorIndex, m.priorOpts = tab.FindIndex, tab.FindOpts
	tab.SetFindOptions(m.opts)
	tab.SetFindQuery(m.query)
}

// restoreFind hands the tab's find state back. The popup only borrowed it
// to tint the occurrences it was listing, so the tint has to leave with
// the list — same contract as closing the find bar.
func (m *findAllModal) restoreFind(a *App) {
	// Project mode has no single tab behind it; what it borrowed is the
	// tint each row's jump installed in the file it opened, tracked on
	// the App so it can be taken back file by file. Blindly writing the
	// fields below would clobber whatever find state the active tab
	// legitimately holds.
	if m.project {
		a.clearProjectFindTints()
		return
	}
	tab := m.tab(a)
	if tab == nil {
		return
	}
	// Written as plain fields, options included, rather than through
	// SetFindOptions: this is a verbatim restore of a match list that was
	// produced under priorOpts, and the setter would re-scan it.
	tab.FindQuery = m.priorQuery
	tab.FindMatches = m.priorMatches
	tab.FindIndex = m.priorIndex
	tab.FindOpts = m.priorOpts
}

// -----------------------------------------------------------------------------
// Selection & scrolling
// -----------------------------------------------------------------------------

// moveSelection walks the highlight by delta rows (clamped at the ends —
// the list is a document position, not a carousel) and previews it.
func (m *findAllModal) moveSelection(a *App, delta int) {
	m.selectRow(a, m.selected+delta)
}

// selectRow highlights view row idx and previews it. The single write
// path for the selection, so keyboard and mouse can't disagree about
// what "selected" implies.
func (m *findAllModal) selectRow(a *App, idx int) {
	if len(m.view) == 0 {
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(m.view) {
		idx = len(m.view) - 1
	}
	m.selected = idx
	m.preview(a)
}

// ensureRowVisible scrolls the list just enough to bring the highlight
// into view. Called only when the selection moves — never from draw — so
// wheel-scrolling away from the highlight doesn't snap back (the same
// rule as the editor's cursorMoved and the menu's hovered row).
func (m *findAllModal) ensureRowVisible(a *App) {
	vis := m.visibleRows(a)
	if vis <= 0 {
		return
	}
	if m.selected < m.scroll {
		m.scroll = m.selected
	}
	if m.selected >= m.scroll+vis {
		m.scroll = m.selected - vis + 1
	}
	m.clampScroll(a)
}

// overflowClick hands a press on one of the list's ▴/▾ markers to the
// shared gesture, with scrollList as the mover: the panel scrolls its own
// window without disturbing the selection, which is what a report about
// what lies off-screen should cost.
func (m *findAllModal) overflowClick(a *App, x, y int) bool {
	return a.overflowMarkerPress(x, y, func(delta int) { m.scrollList(a, delta) })
}

// scrollList moves the visible window by delta rows without touching the
// selection — the wheel reads the list, it doesn't drive the editor.
func (m *findAllModal) scrollList(a *App, delta int) {
	m.scroll += delta
	m.clampScroll(a)
}

// clampScroll keeps the visible window inside the list.
func (m *findAllModal) clampScroll(a *App) {
	max := len(m.view) - m.visibleRows(a)
	if max < 0 {
		max = 0
	}
	if m.scroll > max {
		m.scroll = max
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
}

// -----------------------------------------------------------------------------
// Geometry
// -----------------------------------------------------------------------------

// findAllPanelHeight is the rows the open Find-all popup takes out of the
// editor band — 0 when it isn't up, and 0 when it's docked right (that
// mode costs columns instead). Lives on App (not the modal) because
// editorRect needs it without knowing what's in the modal slot.
func (a *App) findAllPanelHeight() int {
	m := a.findAllVisible()
	if m == nil || a.findAllDockRight {
		return 0
	}
	return m.height(a)
}

// findAllPanelWidth is the columns the right-docked list takes out of
// the editor band — 0 in the default top dock. The exact mirror of
// findAllPanelHeight, and exactly one of the two is ever non-zero.
func (a *App) findAllPanelWidth() int {
	m := a.findAllVisible()
	if m == nil || !a.findAllDockRight {
		return 0
	}
	return m.width(a)
}

// height is the popup's cell height. Docked right it's the full editor
// band — a tall column is the whole point of that mode, and it costs the
// editor no rows. Docked top it's the desired size capped so the editor
// keeps its minimum working rows.
//
// Both read the band directly (never editorRect, which subtracts these
// very values) — that's the whole reason editorBandRows/Cols exist as
// separate helpers.
func (m *findAllModal) height(a *App) int {
	band := a.editorBandRows()
	if a.findAllDockRight {
		if band < 0 {
			return 0
		}
		return band
	}
	h := m.desiredRows(a) + findAllChromeRows
	if max := band - findAllMinEditorRows; h > max {
		h = max
	}
	if h < findAllMinHeight {
		h = findAllMinHeight
	}
	if h > band {
		h = band // absurdly short window: take what there is
	}
	if h < 0 {
		h = 0
	}
	return h
}

// -----------------------------------------------------------------------------
// The bottom seam (top dock only)
// -----------------------------------------------------------------------------
//
// The strip's own bottom border IS the resize handle, the git panels'
// header-rule arrangement turned upside down — the rule those panels put
// at the TOP because they hang off the bottom of the window, this one
// puts at the BOTTOM because it hangs off the top. Both sit on the edge
// the panel shares with the editor, which is the edge being traded.
//
// It costs NO ROWS, which is the whole reason the border is the handle
// rather than a rule drawn beside it: the strip already paints that row,
// and a seam that added one would take it from the code the list exists
// to point at. Same trade the overflow markers make for their column.
//
// A row is a much easier target than a column, so there is no borrowed
// second line here — splitter.go's two-column grab zone answers a
// problem the horizontal seams don't have, and the row above this one
// carries a result the user clicks to preview.
//
// TOP DOCK ONLY. Docked right the strip is full height by design — a
// tall column is the point of that mode — and its bottom edge is the
// band's own, which nothing may drag. That mode resizes sideways instead,
// on its own seam column (the side seam section below).

// findAllResizeGrip is how many cells of the bottom rule carry the
// heavier glyph, the horizontal twin of splitter.go's grip segment.
const findAllResizeGrip = 3

// findAllDragMode is the App.dragMode string this gesture runs under.
// Named rather than spelled twice, because the two routes that move it
// (the modal's own handler and the router's drag chain) must agree.
const findAllDragMode = "findall"

// findAllGripGlyph is the bottom rule's handle: a heavy horizontal, the
// rotation of splitter.go's ┃. Single-width per the marker rule.
const findAllGripGlyph = '━'

// -----------------------------------------------------------------------------
// The side seam (right dock only)
// -----------------------------------------------------------------------------
//
// Docked right, the list gets a real splitter column between it and the
// editor, drawn and gripped exactly like the window seams (splitter.go:
// light rule, heavy ┃ grip on the middle rows, Accent while dragging).
//
// Unlike the top dock's bottom border it COSTS a column, on purpose: a
// column of code running straight into the frame read as one surface,
// and the editor's last cell carries its own overflow and "›" clip
// markers, which then sat against the list's border. A row is cheap to
// hit and a border row was enough there; a one-column border is the
// coin-flip target splitter.go was written to fix.
//
// The grab zone is the seam PLUS the column on its PANEL side — the
// list's left border, which is chrome, never a control — and never the
// editor's last column (splitter.go's rule, mirrored for a right-hand
// panel like dockSplitterHit's right dock). The drag carries the press's
// offset (dragSplitOffset), so grabbing the border and not moving is a
// no-op. Width is stored on App.findAllCols, session-only.

// findAllSeamW is the seam's cost in columns, counted inside width().
const findAllSeamW = 1

// findAllColsDragMode is the App.dragMode the side seam's drag runs
// under. Continued in the same two places as findAllDragMode: the
// modal's handleMouse unpinned, the router's drag chain pinned.
const findAllColsDragMode = "findallcols"

// findAllSeamX is the screen column of the right-docked list's seam, or
// -1 when there is none (no list, the top dock, or a column too narrow
// for draw to paint the list beside it — a seam beside nothing would be
// a handle on an empty band).
func (a *App) findAllSeamX() int {
	m := a.findAllVisible()
	if m == nil || !a.findAllDockRight {
		return -1
	}
	if _, _, mw, mh := m.rect(a); mw < findAllMinDrawWidth || mh < findAllMinHeight {
		return -1
	}
	ex, _, ew, _ := a.editorArea()
	return ex + ew
}

// findAllSeamHit reports whether a press at (x, y) grabs the side seam:
// the seam column or the list's left border, on the list's own rows.
func (a *App) findAllSeamHit(x, y int) bool {
	sx := a.findAllSeamX()
	if sx < 0 {
		return false
	}
	_, my, _, mh := a.findAllVisible().rect(a)
	if y < my || y >= my+mh {
		return false
	}
	return x >= sx && x <= sx+1
}

// dragFindAllColsTo re-states the column's width from the pointer: the
// seam follows x (less the press offset), and everything from it to the
// band's right edge is the list.
//
// Clamped here as well as in width, for dragFindAllTo's reason: a stored
// number past the editor's reserve would leave dead travel under the
// pointer before the seam moved again. Same precedence as width — the
// list's floor wins over the editor's reserve on a cramped band.
func (a *App) dragFindAllColsTo(x int) {
	m := a.findAllVisible()
	if m == nil || !a.findAllDockRight {
		return
	}
	band := a.editorBandCols()
	w := a.leftBlockW() + band - (x - a.dragSplitOffset)
	if max := band - findAllMinEditorCols; w > max {
		w = max
	}
	if w < findAllMinWidth {
		w = findAllMinWidth
	}
	a.findAllCols = w
}

// drawFindAllSeam paints the side seam beside the list's rows (not the
// tab bar's — the list starts under it), lit while it is being dragged.
func (a *App) drawFindAllSeam() {
	sx := a.findAllSeamX()
	if sx < 0 {
		return
	}
	_, my, _, mh := a.findAllVisible().rect(a)
	a.drawVSplitterSpan(sx, my, mh, a.dragMode == findAllColsDragMode)
}

// desiredRows is how many result rows the strip wants: what the user
// dragged it to, or the shipped default. The clamping against the band
// is height's, not this — a stored number the window is briefly too
// short for must come back when the window grows (the tool layer's
// clamp-on-read rule).
func (m *findAllModal) desiredRows(a *App) int {
	if a.findAllRows > 0 {
		return a.findAllRows
	}
	return findAllVisibleRows
}

// findAllSplitterY is the screen row of the resize handle — the strip's
// bottom border — or -1 when there is nothing to drag (no strip up, or
// it is docked right). The -1 is splitterX's own "no seam" convention,
// so a hidden panel can never claim a press.
func (a *App) findAllSplitterY() int {
	m := a.findAllVisible()
	if m == nil || a.findAllDockRight {
		return -1
	}
	_, my, _, mh := m.rect(a)
	if mh < findAllMinHeight {
		return -1 // too short to draw at all — see draw's early return
	}
	return my + mh - 1
}

// findAllSplitterHit reports whether a press at row y grabs that handle.
func (a *App) findAllSplitterHit(y int) bool {
	sy := a.findAllSplitterY()
	return sy >= 0 && y == sy
}

// dragFindAllTo re-states the strip's height from the pointer's row: the
// handle IS the last row, so the row under the mouse is the height the
// user is asking for, less the chrome.
//
// Both ends are clamped HERE as well as in height, deliberately. height
// clamps what is DRAWN; without clamping what is STORED, a drag that
// swept far below the editor's reserve would bank a number the user then
// has to drag back up through before the strip moves at all — dead space
// under the pointer that reads as the seam having come unstuck.
func (a *App) dragFindAllTo(y int) {
	m := a.findAllVisible()
	if m == nil || a.findAllDockRight {
		return
	}
	_, my, _, _ := m.rect(a)
	rows := (y - my + 1) - findAllChromeRows
	if max := a.editorBandRows() - findAllMinEditorRows - findAllChromeRows; rows > max {
		rows = max
	}
	if rows < 1 {
		rows = 1
	}
	a.findAllRows = rows
	// The selected row may have fallen off the shorter window, and the
	// scroll may now be past a taller one's end.
	m.clampScroll(a)
	m.ensureRowVisible(a)
}

// width is the popup's cell width: the editor's full column band in the
// top dock, or the fixed column width (capped so the editor keeps its
// minimum working columns) when docked right.
func (m *findAllModal) width(a *App) int {
	band := a.editorBandCols()
	if !a.findAllDockRight {
		if band < 0 {
			return 0
		}
		return band
	}
	w := findAllRightCols
	if a.findAllCols > 0 {
		w = a.findAllCols // dragged on the seam (dragFindAllColsTo)
	}
	if max := band - findAllMinEditorCols; w > max {
		w = max
	}
	// The floor is applied AFTER the editor's reserve, so on a band too
	// narrow for both the list keeps its minimum and the editor eats the
	// difference — the same precedence gitPanelHeight uses. A column too
	// narrow to read is worse than a narrow editor, and the real fix on
	// a window that small is hiding the sidebar.
	if w < findAllMinWidth {
		w = findAllMinWidth
	}
	if w > band {
		w = band // narrow window: take what there is
	}
	if w < 0 {
		w = 0
	}
	return w
}

// visibleRows is how many result rows fit in the current height.
func (m *findAllModal) visibleRows(a *App) int {
	h := m.height(a) - findAllChromeRows
	if h < 0 {
		return 0
	}
	return h
}

// rect is the popup's screen rectangle, in whichever dock is in force.
//
// TOP (default): the editor's full column band, directly under the tab
// bar, editor pushed down beneath it. Above rather than below because
// the list is what the user is reading and the code is the reference
// under it — and it's where the eye already is after the tab bar.
//
// RIGHT: a full-height column at the far end of the editor's band,
// editor narrowed to its left. `ex + ew` IS that edge, because
// editorRect has already subtracted the column's width — and that edge
// is the SEAM's column (findAllSeamX), so the frame starts one further
// right and is one narrower. width() counts the seam, the way a tool
// window's width includes its splitter, so editorArea's subtraction
// stays one number.
//
//	editor band ─────────────────────────────────────────────┐
//	│ editor (ex .. ex+ew-1)        ┃┌ Find all "q" ───────┐ │
//	│                               ┃│ rows …              │ │
//	                         ex+ew ─┘└─ rect: x = ex+ew+1,
//	                                    w = width - 1
func (m *findAllModal) rect(a *App) (x, y, w, h int) {
	ex, _, ew, _ := a.editorArea()
	y = a.tabBarRows()
	if a.findAllDockRight {
		return ex + ew + findAllSeamW, y, max(m.width(a)-findAllSeamW, 0), m.height(a)
	}
	return ex, y, ew, m.height(a)
}

// findAllDockRect is the ◨ / ⬒ dock button in the title row, parked left
// of the "esc" hint drawFrame pins to the right edge. One source for
// draw and hit-test (the btnRect house rule), and the count and title
// are positioned off it so the three can't overlap.
func (m *findAllModal) dockRect(a *App) btnRect {
	mx, my, mw, _ := m.rect(a)
	// drawFrame's "esc " occupies the four columns ending at mx+mw-2.
	return btnRect{x: mx + mw - 5 - findAllDockBtnW, y: my + 1, w: findAllDockBtnW}
}

// pinRect is the ◇ / ◆ pin button, immediately left of the dock button.
// Same one-source-of-geometry rule as every button here.
func (m *findAllModal) pinRect(a *App) btnRect {
	d := m.dockRect(a)
	return btnRect{x: d.x - findAllDockBtnW, y: d.y, w: findAllDockBtnW}
}

// rerunRect is the ⟳ re-run button, left of the pin.
func (m *findAllModal) rerunRect(a *App) btnRect {
	p := m.pinRect(a)
	return btnRect{x: p.x - findAllDockBtnW, y: p.y, w: findAllDockBtnW}
}

// revertRect is the ↺ revert loc button, left of the re-run button.
// Spelled out ("revert loc") where the column has room, so it can't be
// mistaken for its ⟳ neighbour; the bare glyph on a narrow column, where
// the hover tip still names it. Width is the label's, so draw and the
// hit-test can't disagree about where it ends.
func (m *findAllModal) revertRect(a *App) btnRect {
	r := m.rerunRect(a)
	w := runeLen(m.revertLabel(a))
	return btnRect{x: r.x - w, y: r.y, w: w}
}

// revertLabel is the ↺ button's text for the current column width. The
// full form costs 14 cells; below findAllRevertFullW the title would be
// clipped to almost nothing to pay for it, so the glyph alone stands in.
func (m *findAllModal) revertLabel(a *App) string {
	if _, _, mw, _ := m.rect(a); mw < findAllRevertFullW {
		return " ↺ "
	}
	return " ↺ revert loc "
}

// closePinRect is the pinned panel's ✕, drawn over the spot the "esc"
// hint occupies unpinned — Esc is not how a panel closes, and the cell
// should say what the truth is.
func (m *findAllModal) closePinRect(a *App) btnRect {
	mx, my, mw, _ := m.rect(a)
	return btnRect{x: mx + mw - 5, y: my + 1, w: 4}
}

// pinGlyph names the state the button switches TO (the ≡ toggle-row
// convention): ◇ pins, ◆ unpins. Single-width per the marker rule — the
// plan's 📌 is double-width and would overrun the row.
func (m *findAllModal) pinGlyph() string {
	if m.pinned {
		return " ◆ "
	}
	return " ◇ "
}

// findAllFields is the computed geometry of the filter/replace row:
// where each box and the replace button sit. Zero-width rects mean the
// row is too narrow for that piece (the right dock at minimum width) —
// the filter survives longest, being the cheaper, more-used question.
type findAllFields struct {
	y       int
	filter  btnRect
	replace btnRect
	button  btnRect
}

// fieldsLayout computes the row. One geometry source for draw AND the
// mouse (the btnRect rule), which matters more than usual here — a
// caret placed by clickAt against a rect the draw didn't use would put
// the cursor in the wrong cell.
func (m *findAllModal) fieldsLayout(a *App) findAllFields {
	mx, my, mw, _ := m.rect(a)
	f := findAllFields{y: my + 2}
	inner := mw - 4 // [mx+2, mx+mw-2)
	if inner < 16 {
		return f
	}
	if m.book {
		// Neither a replace box nor a button: the filter has the row.
		f.filter = btnRect{x: mx + 4, y: f.y, w: inner - 2}
		return f
	}
	btnLabel := m.replaceBtnLabel()
	btnW := runeLen(btnLabel)
	if m.recipe != nil {
		// No replace box: the filter takes its room, and the button stays
		// down to a width the ordinary row gives it up at — it is this
		// list's whole point, not an extra.
		fw := inner - btnW - 4 // the ⌕ label + a gap before the button
		if fw < 8 {
			f.filter = btnRect{x: mx + 4, y: f.y, w: inner - 2}
			return f
		}
		f.filter = btnRect{x: mx + 4, y: f.y, w: fw}
		f.button = btnRect{x: mx + mw - 2 - btnW, y: f.y, w: btnW}
		return f
	}
	// Narrow row: the filter takes everything, replace waits for the
	// top dock (or a wider window).
	if inner < btnW+26 {
		f.filter = btnRect{x: mx + 4, y: f.y, w: inner - 2}
		return f
	}
	avail := inner - btnW - 7 // two 2-cell labels + gaps + button gap
	fw := avail * 2 / 5
	if fw < 8 {
		fw = 8
	}
	rw := avail - fw
	f.filter = btnRect{x: mx + 4, y: f.y, w: fw}
	f.replace = btnRect{x: f.filter.x + fw + 3, y: f.y, w: rw}
	f.button = btnRect{x: mx + mw - 2 - btnW, y: f.y, w: btnW}
	return f
}

// replaceBtnLabel counts what the button would actually touch — the
// surviving rows — so the label is the confirmation's first draft.
func (m *findAllModal) replaceBtnLabel() string {
	if m.recipe != nil {
		return fmt.Sprintf("[ Apply to %d ]", len(m.view))
	}
	return fmt.Sprintf("[ Replace in %d ]", len(m.view))
}

// findAllDockGlyph names the layout the button will switch TO, not the
// one in force — the action-not-state convention the ≡ toggle rows use.
// Half-filled squares because the glyph IS the layout: ◨ is a column on
// the right, ⬒ a strip across the top. Single-width, per the marker rule
// (a double-width emoji would overrun the row).
func (a *App) findAllDockGlyph() string {
	if a.findAllDockRight {
		return " ⬒ "
	}
	return " ◨ "
}

// setFindAllDock installs the dock preference and persists it. Same
// silent-degradation contract as every other ≡ toggle: an unwritable
// config flashes and the session keeps the new layout anyway.
func (a *App) setFindAllDock(right bool) {
	a.findAllDockRight = right
	dock := userconfig.FindAllDockTop
	if right {
		dock = userconfig.FindAllDockRight
	}
	if a.findAllDockRight {
		a.flash("Find all docks right — ⬒ or d for the top strip")
	} else {
		a.flash("Find all docks at the top — ◨ or d for the right column")
	}
	if err := userconfig.SaveFindAllDock(userconfig.DefaultPath(), dock); err != nil {
		a.flash("config: " + err.Error())
	}
}

// toggleFindAllDock flips the dock — the button, the `d` key, and the ≡
// row all land here.
func (a *App) toggleFindAllDock() { a.setFindAllDock(!a.findAllDockRight) }

// menuToggleFindAllDock is the ≡ View row. It exists because the ≡ menu
// can't be opened while the popup owns the keyboard: without it, a user
// whose terminal swallows clicks would have no way to reach the layout
// at all (macOS Terminal + tmux, the reason every action has a menu
// twin). Flipping it with the list open reflows on the next draw.
func (a *App) menuToggleFindAllDock() {
	a.closeMenu()
	a.toggleFindAllDock()
	// A dock change moves the band the preview was centered against.
	if m, ok := a.modal.(*findAllModal); ok {
		m.preview(a)
	}
}

// findAllDockToggleLabel names the layout the row will switch TO.
func (a *App) findAllDockToggleLabel() string {
	if a.findAllDockRight {
		return "Dock find-all results at top"
	}
	return "Dock find-all results right"
}

// rowIndexAt maps a screen cell to the result index drawn there, or -1
// for anything that isn't a row. The one geometry source for both the
// click and the hover, so they can't disagree about which row is which.
func (m *findAllModal) rowIndexAt(a *App, x, y int) int {
	mx, my, mw, mh := m.rect(a)
	if x < mx || x >= mx+mw || y < my+4 || y > my+mh-2 {
		return -1
	}
	idx := m.scroll + (y - (my + 4))
	if idx < 0 || idx >= len(m.view) {
		return -1
	}
	return idx
}

// labelWidth is the width of the left column: enough for the widest row
// label in the list, floored so short files don't get a cramped gutter
// and capped in project mode, where a "path:line" label can otherwise run
// longer than the code it is supposed to be introducing.
//
// The cap is a share of the panel rather than a constant because the two
// docks differ by a factor of three in width — a column that leaves the
// top strip readable would leave the right dock with nothing but paths.
func (m *findAllModal) labelWidth(a *App) int {
	widest := 0
	for _, r := range m.rows {
		widest = max(widest, runeLen(r.label))
	}
	w := max(widest, findAllMinLineDigits)
	if m.project {
		w = min(w, max(m.width(a)*2/5, findAllMinLineDigits))
	}
	return w
}

// rowLabelText renders a row's left column, truncated to width. Project
// labels are cut from the FRONT (with a leading ellipsis) because the
// distinguishing part of a path is its tail — twenty rows all reading
// "internal/app/…" would say nothing at all.
func rowLabelText(label string, width int) string {
	if width < 1 && label != "" {
		return "…"
	}
	return cells.ClipFront(label, width)
}

// -----------------------------------------------------------------------------
// Input
// -----------------------------------------------------------------------------

// handleKey routes a keystroke while the list owns the keyboard —
// the whole time unpinned, and only while a field is focused when
// pinned (the pinned panel's list is mouse-driven; the editor keeps
// its keys). List focus:
//
//	Esc              abort — put the cursor and viewport back; once a row
//	                 was PICKED (clicked or walked to), accept instead
//	Enter            accept — keep the previewed position
//	Up/Down          preview the neighbouring hit
//	PgUp/PgDn        preview a page away
//	Home/End         preview the first / last hit
//	Delete           dismiss the highlighted row (the ✕ twin)
//	d                flip the dock (top strip ⇄ right column)
//	p                pin / unpin
//	r                revert loc — back to where the list opened, close
//	a                ⟳ re-run the search ("again"; r was taken by revert)
//	/                jump to the filter box
//	y                apply the listed rows — a recipe's list only
//
// Field focus hands ordinary editing keys to the field; Enter and Esc
// return to the list (Enter in the replace box runs the replace).
// Everything else is dropped: letting keys fall through to the buffer
// behind a popup that owns the screen would type into code the user
// can't see. The letter keys exist because the ≡ menu — the usual
// keyboard twin of a click — can't be opened while a modal holds the
// keyboard, which would leave the buttons as the ONLY way in on a
// terminal that eats clicks.
func (m *findAllModal) handleKey(a *App, ev *tcell.EventKey) {
	if m.focus != findAllFocusList {
		m.handleFieldKey(a, ev)
		return
	}
	// The dropdown belongs to the replace box; with the list holding the
	// keyboard it has nothing to fill, so it goes (belt and braces — every
	// path that moves focus off the box already closes it).
	m.replHist = histDrop{}
	switch ev.Key() {
	case tcell.KeyRune:
		switch r := ev.Rune(); r {
		case 'd', 'D':
			a.toggleFindAllDock()
			m.preview(a) // the band it was centered against just changed
		case 'p', 'P':
			m.togglePin(a)
		case 'r', 'R':
			m.revertLocation(a)
		case 'a', 'A':
			m.rerun(a)
		case '/':
			m.focus = findAllFocusFilter
		case 'y', 'Y':
			if m.recipe != nil {
				m.confirmReplace(a)
			}
		}
	case tcell.KeyEsc:
		m.escape(a)
	case tcell.KeyEnter:
		m.accept(a)
	case tcell.KeyDelete, tcell.KeyBackspace, tcell.KeyBackspace2:
		m.dismissRow(a, m.selected)
	case tcell.KeyUp:
		m.moveSelection(a, -1)
		m.picked = true
	case tcell.KeyDown:
		m.moveSelection(a, 1)
		m.picked = true
	case tcell.KeyPgUp:
		m.moveSelection(a, -m.visibleRows(a))
		m.picked = true
	case tcell.KeyPgDn:
		m.moveSelection(a, m.visibleRows(a))
		m.picked = true
	case tcell.KeyHome:
		m.selectRow(a, 0)
		m.picked = true
	case tcell.KeyEnd:
		m.selectRow(a, len(m.view)-1)
		m.picked = true
	}
}

// handleFieldKey is the focused filter/replace box's share of the
// keyboard. Esc backs out to the list; Enter backs out too, and in the
// replace box it is the do-it gesture. Every edit to the filter
// re-narrows the view live — that immediacy is the whole point of a
// filter over a re-search.
func (m *findAllModal) handleFieldKey(a *App, ev *tcell.EventKey) {
	// An open replacement dropdown hears the key first; one it hands
	// back (it has closed) carries on through the box as if it never
	// opened — the find bar's contract.
	if m.replHist.open {
		consumed, v, picked := a.histDropKey(&m.replHist, m.replHistGeom(a), ev)
		if picked {
			m.replHistPick(v)
		}
		if consumed {
			return
		}
	}
	switch ev.Key() {
	case tcell.KeyUp:
		// Up in the replace box recalls earlier replacements, as it does
		// on the find bar's Repl▾ row. The filter box has no history, so
		// Up there stays the no-op it always was.
		if m.focus == findAllFocusReplace {
			m.openReplHist(a)
		}
		return
	case tcell.KeyEsc:
		m.focus = findAllFocusList
		return
	case tcell.KeyEnter:
		if m.focus == findAllFocusReplace {
			m.focus = findAllFocusList
			m.confirmReplace(a)
			return
		}
		m.focus = findAllFocusList
		return
	case tcell.KeyTab:
		// Tab hops between the two boxes — they're one row of form. Where
		// there is only the filter, Tab leaves it.
		if m.filterOnly() {
			m.focus = findAllFocusList
		} else if m.focus == findAllFocusFilter {
			m.focus = findAllFocusReplace
		} else {
			m.focus = findAllFocusFilter
		}
		return
	}
	field := &m.filter
	if m.focus == findAllFocusReplace {
		field = &m.replace
	}
	if _, edited := field.handleKey(ev); edited && m.focus == findAllFocusFilter {
		m.rebuildView()
		m.clampScroll(a)
	}
}

// handleMouse implements the popup's non-modal half: a click on a row
// PREVIEWS it and leaves the list open, a second click on the same row
// within the double-click window accepts it, the wheel scrolls the list,
// and a click outside accepts (the click landed where the user wants to
// work, so settling there is the honest reading).
//
// The double-click record is the editor's own lastClick, reused so the
// two gestures share one window — the same trick the git panel plays.
func (m *findAllModal) handleMouse(a *App, x, y int, btn tcell.ButtonMask) {
	// A live resize is continued and released HERE, not in the router's
	// drag chain, because unpinned this panel owns the modal slot: the
	// single-slot dispatch absorbs every mouse event before that chain
	// is reached, so a drag handled only there would freeze the moment
	// it started. Pinned, the router's own branch answers first and this
	// one never sees the event — one gesture, two routes, one mover.
	if a.dragMode == findAllDragMode {
		if btn&tcell.Button1 != 0 {
			a.dragFindAllTo(y)
		} else {
			a.dragMode = ""
		}
		return
	}
	// The side seam's drag, the same two-route arrangement.
	if a.dragMode == findAllColsDragMode {
		if btn&tcell.Button1 != 0 {
			a.dragFindAllColsTo(x)
		} else {
			a.dragMode, a.dragSplitOffset = "", 0
		}
		return
	}
	// The replacement dropdown can hang past the frame, so it is asked
	// before the outside-click-accepts rule below would settle the whole
	// list for a click on one of its rows. Pinned, the router has already
	// asked (findAllPinHistMouse) and this is a no-op.
	if m.replHistMouse(a, x, y, btn) {
		return
	}
	mx, my, mw, mh := m.rect(a)
	// The wheel scrolls whatever is UNDER THE POINTER, not always the
	// list. Unpinned, this panel owns the modal slot and so receives
	// every wheel event in the window; answering all of them with the
	// list meant that once a row was picked — the preview having just
	// moved the code into view under the strip — wheeling over that code
	// to read around the hit scrolled the list instead, and the code
	// never moved. Outside the frame the event goes to the router's own
	// wheel targets, which is exactly what a PINNED list already gets.
	if btn&(tcell.WheelUp|tcell.WheelDown|tcell.WheelLeft|tcell.WheelRight) != 0 {
		if x >= mx && x < mx+mw && y >= my && y < my+mh {
			switch {
			case btn&tcell.WheelUp != 0:
				m.scrollList(a, -wheelLines)
			case btn&tcell.WheelDown != 0:
				m.scrollList(a, wheelLines)
			}
			return
		}
		a.wheelOutsideModal(x, y, btn)
		return
	}
	if btn&tcell.Button1 == 0 {
		return
	}
	// The side seam sits just OUTSIDE the frame (and its grab zone takes
	// the frame's left border), so it is claimed before the outside-click
	// rule below — otherwise seizing it unpinned would accept and close
	// the very list being resized.
	if a.findAllSeamHit(x, y) {
		a.dragMode, a.dragSplitOffset = findAllColsDragMode, x-a.findAllSeamX()
		return
	}
	if x < mx || x >= mx+mw || y < my || y >= my+mh {
		// Pinned, the panel is furniture: an outside click belongs to
		// whatever it landed on (the router only sends the panel its
		// own clicks, but belt and braces). Unpinned, the click landed
		// where the user wants to work: on a line of code that is the
		// line to go to (settleAt), anywhere else it settles where the
		// preview left the caret (accept).
		if m.pinned {
			m.focus = findAllFocusList
			return
		}
		if !m.settleAt(a, x, y) {
			m.accept(a)
		}
		return
	}
	// The bottom rule is the resize handle (see the seam section). It
	// carries only the footer hint, so it is claimed before anything
	// else inside the frame and nothing is carved out of it.
	if a.findAllSplitterHit(y) {
		a.dragMode = findAllDragMode
		return
	}
	// Buttons are checked before the rows and return without touching
	// lastClick — flipping a control is not half a double-click on
	// whatever row lands under the pointer afterwards.
	if m.pinned && m.closePinRect(a).contains(x, y) {
		m.closePin(a)
		return
	}
	if m.rerunRect(a).contains(x, y) {
		m.rerun(a)
		return
	}
	if m.revertRect(a).contains(x, y) {
		m.revertLocation(a)
		return
	}
	if m.pinRect(a).contains(x, y) {
		m.togglePin(a)
		return
	}
	if m.dockRect(a).contains(x, y) {
		a.toggleFindAllDock()
		m.preview(a)
		return
	}
	// The filter/replace row: clicking a box focuses it and places the
	// caret; clicking the button runs the replace.
	if f := m.fieldsLayout(a); y == f.y {
		switch {
		case f.filter.w > 0 && x >= f.filter.x-2 && x < f.filter.x+f.filter.w:
			m.focus = findAllFocusFilter
			m.filter.clickAt(f.filter.x, f.filter.x+f.filter.w, x)
		case m.replHistBtnRect(a).contains(x, y):
			// The ⇄▾ label is the box's history button — the find bar's
			// Repl▾ rule: the label is the one cell run that isn't already
			// something else. A second click (the list's own toggle) is
			// claimed by replHistMouse above and never reaches here.
			m.focus = findAllFocusReplace
			m.openReplHist(a)
		case f.replace.w > 0 && x >= f.replace.x && x < f.replace.x+f.replace.w:
			m.focus = findAllFocusReplace
			m.replace.clickAt(f.replace.x, f.replace.x+f.replace.w, x)
		case f.button.contains(x, y):
			m.focus = findAllFocusList
			m.confirmReplace(a)
		}
		return
	}
	idx := m.rowIndexAt(a, x, y)
	if idx < 0 {
		return
	}
	m.focus = findAllFocusList
	// The ✕ zone at the row's right edge dismisses instead of selecting
	// — the worklist gesture. The one cell carved out of it is a drawn
	// overflow marker, which shares the blank column left of the ✕ on
	// the first and last visible rows: a marker is a report, not a verb,
	// and least of all this verb — striking a row off because the user
	// pointed at "12 results below" is the one way this annotation could
	// cost them something. The ✕ itself is untouched, so those two rows
	// are still dismissable; the press goes to the marker's own gesture
	// just below, which scrolls the list rather than touching a row.
	if _, onMarker := a.overflowMarkerAt(x, y); x >= mx+mw-3 && !onMarker {
		m.dismissRow(a, idx)
		return
	}
	// The marker carved out of that zone is a target of its own: a click
	// pages the list, a double runs it to the end (overflow.go). Unpinned
	// this is the ONLY way in — the panel owns the modal slot, so the
	// router's own marker hook never sees the press — and pinned it
	// simply gets there first, moving the same list by the same rows.
	if m.overflowClick(a, x, y) {
		return
	}
	now := time.Now()
	double := a.lastClick.x == x && a.lastClick.y == y && now.Sub(a.lastClick.when) < doubleClickMs
	if double {
		a.lastClick = clickRecord{} // a triple click isn't a second accept
	} else {
		a.lastClick = clickRecord{x: x, y: y, when: now}
	}
	m.selectRow(a, idx)
	if double {
		m.accept(a)
		return
	}
	// A single click on a row is a CHOICE: from here on Esc keeps the
	// clicked location rather than putting the old view back (escape).
	// Pinned, Esc never reaches the list, so this only matters once it is
	// unpinned again — where the same reading holds.
	m.picked = true
	// In-file, selectRow's preview has already moved the editor onto the
	// row. Project mode previews nothing on a SELECTION (keyboard walking
	// must not open a file per row), but a click is one gesture per
	// file, so it navigates — opening the file at the hit with the list
	// left in place, for the reader who is working through the results
	// one at a time. Every project-mode producer (search, references,
	// the workspace-edit receipt) gets this for free.
	if m.project {
		m.jumpToSelected(a)
	}
}

// -----------------------------------------------------------------------------
// Drawing
// -----------------------------------------------------------------------------

// draw paints the popup.
//
// Layout (relative to the frame's top-left):
//
//	0        top border
//	1        title — Find all "query"   3/57 ↺ revert loc ⟳ ◇ ◨ esc|✕
//	2        fields — ⌕ filter…   ⇄ replace…   [ Replace in N ]
//	3        divider
//	4..N     result rows —  123 │ compacted line text          ✕
//	N+1      bottom border, carrying the key hint
func (m *findAllModal) draw(a *App) {
	mx, my, mw, mh := m.rect(a)
	if mw < findAllMinDrawWidth || mh < findAllMinHeight {
		return
	}
	c := a.chrome()
	// Right dock: the splitter column between the editor and the frame.
	// Painted here, by the list, so pinned (body pass) and unpinned
	// (overlay pass) both get it from the one call.
	a.drawFindAllSeam()

	rerun := m.rerunRect(a)
	revert := m.revertRect(a)
	count := fmt.Sprintf("%d/%d ", m.selected+1, len(m.view))
	if len(m.view) == 0 {
		count = "0/0 "
	}
	countX := revert.x - runeLen(count)
	title := m.titleText()
	// Clip the title against everything to its right — the count, the
	// buttons, and drawFrame's "esc" — so a long query on a narrow
	// column can never overwrite them.
	if room := countX - (mx + 2); room > 0 {
		title = cells.Clip(title, room)
	}
	c.drawFrame(a.screen, mx, my, mw, mh, title)
	if countX > mx+1 {
		drawAt(a.screen, countX, my+1, count, c.muted)
	}
	// The buttons read as controls, not as chrome — accent, like the
	// panels' header buttons. Re-run, pin, dock, right to left toward
	// the corner.
	drawAt(a.screen, revert.x, revert.y, m.revertLabel(a), c.title)
	drawAt(a.screen, rerun.x, rerun.y, " ⟳ ", c.title)
	pin := m.pinRect(a)
	drawAt(a.screen, pin.x, pin.y, m.pinGlyph(), c.title)
	dock := m.dockRect(a)
	drawAt(a.screen, dock.x, dock.y, a.findAllDockGlyph(), c.title)
	if m.pinned {
		// A pinned panel doesn't answer to Esc — replace drawFrame's
		// hint with the ✕ that actually closes it.
		cl := m.closePinRect(a)
		drawAt(a.screen, cl.x, cl.y, " ✕  ", c.title)
	}

	m.drawFields(a, c)
	drawHDivider(a.screen, mx, my+3, mw, c.border)

	vis := m.visibleRows(a)
	digits := m.labelWidth(a)
	for i := 0; i < vis; i++ {
		ry := my + 4 + i
		idx := m.scroll + i
		if idx >= len(m.view) {
			// Clear the tail so a shorter scroll window doesn't leave
			// the previous frame's rows behind.
			for cx := mx + 1; cx < mx+mw-1; cx++ {
				a.screen.SetContent(cx, ry, ' ', nil, c.bgSt)
			}
			continue
		}
		r := m.rows[m.view[idx]]
		m.drawRow(a, mx, ry, mw, digits, r, idx == m.selected, m.rowStale(a, r))
	}
	if len(m.view) == 0 && vis > 0 {
		msg := "no rows match — edit the filter, or ⟳ to re-run"
		if m.filterNeedle() == "" {
			msg = "every row dismissed — ⟳ re-runs the search"
		}
		drawStatusText(a.screen, mx+2, my+4, mw-4, msg, c.muted)
	}

	// Footer hint, widest form that fits — the right-docked column has
	// less than half the room the top strip does, and a hint clipped
	// mid-word reads worse than a shorter one.
	hintW := 0
	for _, hint := range m.footerHints() {
		if mw > runeLen(hint)+6 {
			drawAt(a.screen, mx+2, my+mh-1, hint, c.muted)
			hintW = runeLen(hint)
			break
		}
	}

	// The grip that says the bottom rule can be seized. Drawn after the
	// hint and skipped when the two would collide: the hint is the row's
	// meaning and the grip only its affordance, so on a column too narrow
	// for both the rule stays a plain border rather than eating a word.
	// The whole rule lights Accent while the drag is live — splitter.go's
	// state, where the grip has nothing left to say.
	m.drawResizeGrip(a, c, hintW)

	// The overflow markers, last: they share a cell of the first and
	// last result rows, keeping whatever background those rows painted.
	//
	// Unpinned, this list draws on the overlay layer — AFTER the body
	// pass that annotates every other scrolling surface — so its pair
	// has to be stamped here or the panel would cover it. Pinned, this
	// call finds nothing to do and the body pass has already done it.
	// See overflow.go.
	a.drawOverflowMarkersOverlay()

	// The replacement dropdown, very last so it covers the rows it hangs
	// over. Only unpinned: the modal layer is already the top of the
	// frame. A pinned panel draws with the body, under the editor's
	// passive popups, so its dropdown is painted from the overlay pass
	// instead (drawFindAllPinHist).
	if !m.pinned {
		m.drawReplHist(a)
	}
}

// -----------------------------------------------------------------------------
// Replacement history (the replace box's ▾)
// -----------------------------------------------------------------------------

// replHistGeom lays the replace box's dropdown out under the box — the
// one geometry the draw, the keys and the mouse all read. It prefers
// DOWN: the fields row sits near the top of the strip (top dock) or the
// column (right dock), with the tab bar just above, so down is the side
// with room; histDropGeom flips it if not. A row too narrow to show the
// replace box has no dropdown either.
func (m *findAllModal) replHistGeom(a *App) histGeom {
	f := m.fieldsLayout(a)
	if f.replace.w <= 0 {
		return histGeom{}
	}
	return a.histDropGeom(&m.replHist, btnRect{x: f.replace.x, y: f.y, w: f.replace.w})
}

// replHistBtnRect is the ⇄▾ label left of the replace box: the
// dropdown's button, both cells so the target is more than the ▾. Zero
// when the row is too narrow to show the box.
func (m *findAllModal) replHistBtnRect(a *App) btnRect {
	f := m.fieldsLayout(a)
	if f.replace.w <= 0 {
		return btnRect{}
	}
	return btnRect{x: f.replace.x - 2, y: f.y, w: 2}
}

// openReplHist opens the dropdown on the replacement history, with the
// box's current text highlighted when it is already an entry. A row too
// narrow for the box opens nothing (it has nowhere to put a pick).
func (m *findAllModal) openReplHist(a *App) {
	if m.fieldsLayout(a).replace.w <= 0 {
		return
	}
	a.openHistDrop(&m.replHist, history.SearchReplace, m.replace.String(), false)
}

// replHistPick puts a picked replacement in the box and leaves the box
// focused. It FILLS, never runs the replace — the dropdown's rule: a
// recalled entry is as often the start of the next one as the thing
// itself, and "Replace in N" is too big a verb to fire on a pick.
func (m *findAllModal) replHistPick(v string) {
	m.replace = newTextField(v)
	m.focus = findAllFocusReplace
}

// replHistMouse routes a mouse event to the open dropdown, reporting
// whether it claimed it. A pick fills the box; a press outside closes the
// list and is handed back (false) to whatever it was aimed at.
func (m *findAllModal) replHistMouse(a *App, x, y int, btn tcell.ButtonMask) bool {
	if !m.replHist.open {
		return false
	}
	consumed, v, picked := a.histDropMouse(&m.replHist, m.replHistGeom(a), m.replHistBtnRect(a), x, y, btn)
	if picked {
		m.replHistPick(v)
	}
	return consumed
}

// drawReplHist paints the dropdown when it is open.
func (m *findAllModal) drawReplHist(a *App) {
	if m.replHist.open {
		a.drawHistDrop(&m.replHist, m.replHistGeom(a))
	}
}

// findAllPinHistMouse is the router's hook for the PINNED panel's
// dropdown. The list can hang past the panel over the editor, and the
// router only hands the panel clicks inside its frame, so the dropdown
// has to be asked first — the find bar's findHistMouse, one panel over.
func (a *App) findAllPinHistMouse(x, y int, btn tcell.ButtonMask) bool {
	if a.findAllPin == nil {
		return false
	}
	return a.findAllPin.replHistMouse(a, x, y, btn)
}

// drawFindAllPinHist paints the pinned panel's dropdown from the overlay
// pass, above the editor and panels drawn after the panel itself.
func (a *App) drawFindAllPinHist() {
	if a.findAllPin != nil {
		a.findAllPin.drawReplHist(a)
	}
}

// drawResizeGrip marks the bottom rule as a handle: a heavier glyph a
// step up in color across its middle cells, weight rather than hue
// alone, for splitter.go's reason — a border and a handle have to be
// tellable apart on a terminal whose contrast ced cannot vouch for.
//
// hintW is the footer hint's width (0 when none fitted), so the grip can
// stand down instead of overwriting it. Nothing is drawn in the right
// dock, where the bottom edge is the band's own and drags nothing.
func (m *findAllModal) drawResizeGrip(a *App, c modalChrome, hintW int) {
	sy := a.findAllSplitterY()
	if sy < 0 {
		return
	}
	mx, _, mw, _ := m.rect(a)
	active := a.dragMode == findAllDragMode
	if active {
		// Live, the whole rule is the handle — corners excluded, they
		// belong to the frame either way.
		for cx := mx + 1; cx < mx+mw-1; cx++ {
			a.screen.SetContent(cx, sy, findAllGripGlyph, nil, c.title)
		}
		return
	}
	// Centred in the rule's FREE span rather than in the rule, because
	// the hint owns the left end of it and is the wider of the two on
	// every strip narrower than about 120 columns — a grip centred on
	// the whole rule would be the half that never gets drawn, which is
	// the affordance going missing on the common window rather than on
	// the rare one. On a column too narrow for even that, the rule stays
	// a plain border: the hint is the row's meaning, the grip only its
	// affordance, and the seam is still there to be found by a press.
	start := mx + 2 + hintW + 1
	end := mx + mw - 1
	gx := start + (end-start-findAllResizeGrip)/2
	if gx < start || gx+findAllResizeGrip > end {
		return
	}
	for i := 0; i < findAllResizeGrip; i++ {
		a.screen.SetContent(gx+i, sy, findAllGripGlyph, nil, c.muted)
	}
}

// drawFields paints the filter/replace row over the divider drawFrame
// stamped at my+2 (the divider moves down one row — see draw's layout
// map). The boxes render on the editor BG so they read as inputs
// against the modal chrome; the focused one owns the terminal caret.
func (m *findAllModal) drawFields(a *App, c modalChrome) {
	mx, my, mw, _ := m.rect(a)
	// Reclaim the divider row: interior back to chrome bg, border cells
	// back to plain verticals.
	for cx := mx + 1; cx < mx+mw-1; cx++ {
		a.screen.SetContent(cx, my+2, ' ', nil, c.bgSt)
	}
	a.screen.SetContent(mx, my+2, '│', nil, c.border)
	a.screen.SetContent(mx+mw-1, my+2, '│', nil, c.border)

	f := m.fieldsLayout(a)
	if f.filter.w <= 0 {
		return
	}
	fieldSt := tcell.StyleDefault.Background(a.theme.BG).Foreground(a.theme.Text)
	drawAt(a.screen, f.filter.x-2, f.y, "⌕ ", c.muted)
	m.filter.draw(a.screen, f.y, f.filter.x, f.filter.x+f.filter.w, fieldSt, m.focus == findAllFocusFilter)
	if m.filter.String() == "" && m.focus != findAllFocusFilter {
		drawAt(a.screen, f.filter.x, f.y, "filter…", tcell.StyleDefault.Background(a.theme.BG).Foreground(a.theme.Muted))
	}
	if f.replace.w > 0 {
		// ⇄▾: the ▾ marks the label as the replacement-history button,
		// the same mark the find bar's Repl▾ and the search prompts carry.
		drawAt(a.screen, f.replace.x-2, f.y, "⇄▾", c.muted)
		m.replace.draw(a.screen, f.y, f.replace.x, f.replace.x+f.replace.w, fieldSt, m.focus == findAllFocusReplace)
		if m.replace.String() == "" && m.focus != findAllFocusReplace {
			drawAt(a.screen, f.replace.x, f.y, "replace…", tcell.StyleDefault.Background(a.theme.BG).Foreground(a.theme.Muted))
		}
	}
	if f.button.w > 0 {
		drawAt(a.screen, f.button.x, f.y, m.replaceBtnLabel(), c.title)
	}
}

// drawRow paints one result: right-aligned line number, a rule, then the
// compacted text with the matched runes lit. The selected row flips its
// background to the editor's BG — the same block highlight the palette
// and finder use, so "which one am I on" reads the same everywhere.
func (m *findAllModal) drawRow(a *App, mx, ry, mw, digits int, r findAllRow, selected, stale bool) {
	c := a.chrome()
	rowBG := c.bg
	numFG := a.theme.Muted
	if selected {
		rowBG = a.theme.BG
		numFG = a.theme.AccentSoft
	}
	rowStyle := tcell.StyleDefault.Background(rowBG).Foreground(a.theme.Text)
	numStyle := tcell.StyleDefault.Background(rowBG).Foreground(numFG)
	ruleStyle := tcell.StyleDefault.Background(rowBG).Foreground(a.theme.Subtle)
	hitStyle := tcell.StyleDefault.Background(rowBG).Foreground(a.theme.FindCurrent).Bold(true)
	if stale {
		// The buffer moved under this row: its text and coordinates are
		// history. Dimming says "roughly here, re-run for the truth"
		// without pretending the row can still be trusted.
		rowStyle = tcell.StyleDefault.Background(rowBG).Foreground(a.theme.Muted)
		hitStyle = rowStyle.Bold(true)
	}

	for cx := mx + 1; cx < mx+mw-1; cx++ {
		a.screen.SetContent(cx, ry, ' ', nil, rowStyle)
	}
	// The per-row ✕ — the dismiss target the mouse router honors for
	// the row's last three cells. Muted until the row is selected, so a
	// hundred ✕s don't shout over the code they sit beside.
	xFG := a.theme.Muted
	if selected {
		xFG = a.theme.Accent
	}
	a.screen.SetContent(mx+mw-2, ry, '✕', nil,
		tcell.StyleDefault.Background(rowBG).Foreground(xFG))

	// Right-aligned in file mode (numbers line up on their units digit),
	// LEFT-aligned in project mode: the paths are already truncated to a
	// common width from the front, and right-aligning them would put the
	// ellipses in a ragged column.
	num := rowLabelText(r.label, digits)
	if m.book {
		num = elide(r.label, digits) // a title is told by its start, a path by its end
	}
	numStart := mx + 2
	if !m.project {
		numStart += digits - runeLen(num)
	}
	drawAt(a.screen, numStart, ry, num, numStyle)
	a.screen.SetContent(mx+2+digits+1, ry, '│', nil, ruleStyle)

	textStart := mx + 2 + digits + 3
	// Two cells short of the border: the last interior cell is the ✕.
	maxCols := (mx + mw - 3) - textStart
	if maxCols <= 0 {
		return
	}
	cells.DrawFunc(a.screen, textStart, ry, maxCols, r.text, func(i int) tcell.Style {
		if r.hitW > 0 && i >= r.hit && i < r.hit+r.hitW {
			return hitStyle
		}
		return rowStyle
	})
}

// -----------------------------------------------------------------------------
// Interactive layer: pin, filter, dismiss, re-run, replace
// -----------------------------------------------------------------------------
//
// The list grew from a peek popup into a results PANEL (the plan's
// "fully interactive find-all"): pin it and it survives editor clicks
// and edits like the git panels do; filter it without re-searching;
// strike rows off and burn the remainder down; replace across what
// survives as one undoable gesture; re-run when the buffer has moved
// under it. Unpinned, the original peek contract is untouched.

// findAllVisible returns whichever find-all list is on screen — the
// modal-slot one or the pinned panel — or nil. The geometry helpers
// (findAllPanelHeight/Width) and the draw/mouse/key hooks all go
// through this, so the two homes share every behavior.
func (a *App) findAllVisible() *findAllModal {
	if m, ok := a.modal.(*findAllModal); ok {
		return m
	}
	return a.findAllPin
}

// dropFindAllPin closes a pinned panel outright — a fresh search
// replaces it, and closing the app-side pointer must also hand back the
// borrowed find tint.
func (a *App) dropFindAllPin() {
	if a.findAllPin == nil {
		return
	}
	m := a.findAllPin
	a.findAllPin = nil
	m.restoreFind(a)
}

// togglePin moves the list between the modal slot and the pinned-panel
// slot. Pinning frees the modal slot (the editor gets its keyboard and
// clicks back); unpinning re-enters it, restoring the peek contract.
// The borrowed find tint travels with the list either way — it lives
// exactly as long as the list that explains it.
func (m *findAllModal) togglePin(a *App) {
	if m.pinned {
		m.pinned = false
		a.findAllPin = nil
		a.openModal(m) // closeAllModals inside is a no-op here: the slot is free
		return
	}
	m.pinned = true
	m.focus = findAllFocusList
	a.modal = nil // deliberate: closeModal semantics without the name saying "dismiss"
	a.findAllPin = m
	a.flash("Find all pinned — it stays while you edit · ◆ or p unpins")
}

// closePin dismisses the pinned panel — its ✕ button. No view restore:
// every jump a pinned panel made was a committed one.
func (m *findAllModal) closePin(a *App) {
	a.findAllPin = nil
	m.restoreFind(a)
}

// dismissRow strikes view row vi off the worklist. The row is marked,
// not removed, so a re-run resurrects it cleanly.
func (m *findAllModal) dismissRow(a *App, vi int) {
	r := m.viewRow(vi)
	if r == nil {
		return
	}
	r.dismissed = true
	m.rebuildView()
	m.clampScroll(a)
	if len(m.view) == 0 {
		a.flash("All results dismissed — ⟳ re-runs the search")
	}
}

// rerun executes the same question again. In-file it is synchronous —
// fresh matches against the buffer as it is now, dismissals reset,
// filter kept (it narrows the new answer the way it narrowed the old).
// A project-mode list asks through the async pipeline and is refilled when
// the answer comes (refill); a producer that is not a text search (heading
// != "") has nothing to re-run and says so.
func (m *findAllModal) rerun(a *App) {
	if m.project {
		// The number the search was given is how the answer finds its way
		// back to this list (listAwaiting). None given: nothing started, and
		// whoever refused has said why.
		before := a.projectSearchSeq
		m.askProjectAgain(a)
		if a.projectSearchSeq != before {
			m.rerunSeq = a.projectSearchSeq
		}
		return
	}
	tab := m.tab(a)
	if tab == nil || tab.Buffer == nil {
		return
	}
	// Under the list's own snapshot, not the toggles as they are now —
	// "the same question again" (see opts).
	matches := editor.FindAllOpts(tab.Buffer, m.query, m.opts)
	if len(matches) == 0 {
		a.flash(fmt.Sprintf("Find all: no occurrences of %s anymore%s", quoteTyped(m.query), findOptionsNote(m.opts)))
		if m.pinned {
			m.closePin(a)
		} else {
			m.abort(a)
		}
		return
	}
	m.rows = findAllRowsFor(tab.Buffer, matches)
	tab.SetFindOptions(m.opts)
	tab.SetFindQuery(m.query)
	m.rebuildView()
	m.scroll = 0
	m.selectRow(a, editor.FirstMatchAtOrAfter(matches, tab.Cursor))
}

// askProjectAgain starts the search behind a project-mode list once more.
func (m *findAllModal) askProjectAgain(a *App) {
	switch {
	case m.recipe != nil:
		// Through the command's own door, so the kill switch is asked again.
		a.runPluginCommand(m.recipe.plugin, m.recipe.cmd)
	case m.book:
		a.startBookSearch(m.query, m.opts)
	case m.heading != "":
		a.flash("This list came from the language server — re-run it from the menu")
	default:
		// Under the list's own scope as well as its own options: a
		// folder search re-runs over that folder (scopeDir "" = project).
		a.startFolderSearch(m.query, m.opts, m.scopeDir)
	}
}

// listAwaiting is the list whose own ⟳ asked for the project answer just in
// (already known to be the newest), nil when the answer is to a new question
// or that list has gone since.
func (a *App) listAwaiting() *findAllModal {
	// The pinned one may be away (focusmode.go); its answer still counts.
	for _, p := range []*findAllModal{a.findAllPin, a.focus.pin} {
		if p != nil && p.rerunSeq == a.projectSearchSeq {
			return p
		}
	}
	if m, ok := a.modal.(*findAllModal); ok && m.rerunSeq == a.projectSearchSeq {
		return m
	}
	return nil
}

// refill gives a project-mode list the answer to its ⟳. In place, like an
// in-file re-run: dismissed rows are back, and the pin, the filter, the
// replace box and the way back (↺) stay as they are. No rows is an answer
// too, and closes the list; the caller has said so in words.
//
// It used to arrive as a new list like any other answer. For a pinned list
// that lost the pin; an unpinned one was itself the dialog in the way, so its
// ⟳ only ever said "run it again" (N-178).
func (m *findAllModal) refill(a *App, rows []findAllRow, truncated bool) {
	m.rerunSeq = 0
	if len(rows) == 0 {
		if m.pinned {
			m.closePin(a)
		} else {
			m.abort(a)
		}
		return
	}
	m.rows, m.truncated = rows, truncated
	m.rebuildView()
	m.ensureRowVisible(a)
}

// showProjectList opens a project-mode list as the answer to a new question.
// Same replacement rule as showFindAll: it supersedes a pinned survivor from
// an earlier search. The caller has set the origin.
func (a *App) showProjectList(m *findAllModal) {
	m.rebuildView()
	a.dropFindAllPin()
	a.openModal(m)
	m.ensureRowVisible(a)
}

// rowStale reports whether the buffer has moved under an in-file row:
// the match range no longer holds the text the row was built from. A
// stale row still answers "roughly where", so it dims instead of
// vanishing — and replace skips it, because its coordinates are lies.
// Project rows never report stale; there is no buffer behind them to
// check against, and reading files per frame is not a price a draw
// may pay.
func (m *findAllModal) rowStale(a *App, r findAllRow) bool {
	if m.project {
		return false
	}
	tab := m.tab(a)
	if tab == nil || tab.Buffer == nil {
		return true
	}
	if r.line < 0 || r.line >= tab.Buffer.LineCount() {
		return true
	}
	// "Still a hit under the options the list was built with", not "the
	// same bytes as the query": a case-insensitive list legitimately
	// holds "Count" for "count", and a byte compare dimmed that row as
	// stale and made replace skip it.
	return !m.matcher().At(tab.Buffer.LineRunes(r.line), r.col, r.width)
}

// confirmReplace is the "Replace in N results" gesture: plan the edit
// over every SURVIVING, non-stale row, say exactly what will happen
// (file and match counts, where the bytes land), and only then commit —
// through the workspace-edit machinery, so the whole thing is one undo
// gesture with the same journal, rollback, and report every server
// edit gets.
func (m *findAllModal) confirmReplace(a *App) {
	if m.recipe != nil {
		m.confirmRecipe(a)
		return
	}
	replacement := m.replace.String()
	// Only a LITERAL search can be a no-op this way: under regex the
	// query is a pattern, and replacing what `a.c` found with the text
	// "a.c" rewrites "abc" — a real edit.
	if replacement == m.query && !m.opts.Regex {
		a.flash("Replace: the replacement is the search text")
		return
	}
	plan, skipped, err := m.buildReplacePlan(a, replacement)
	if err != nil {
		a.flash("Replace: " + err.Error())
		return
	}
	if plan == nil || plan.count == 0 {
		a.flash("Replace: no live results to change")
		return
	}
	// The two texts are clipped: they are the only part with no bound, and
	// the reader has just typed them. What the edit REACHES comes after.
	lead := fmt.Sprintf("%s becomes %s — %s in %s.",
		quoteTyped(clipRunes(m.query, replaceQuoteMax)), quoteTyped(clipRunes(replacement, replaceQuoteMax)),
		plural(plan.count, "occurrence", "occurrences"),
		plural(len(plan.files), "file", "files"))
	wasPinned := m.pinned
	m.confirmPlan(a, "Replace in results", lead, plan, skipped, func(app *App) {
		// Only a replacement that landed is worth recalling — the
		// find bar's rule (rememberReplace).
		app.recordSearch(history.SearchReplace, replacement)
		// The rows this list held now describe text that no longer
		// exists. An unpinned list is already gone (the confirm took its
		// slot, and handed its tint back). A pinned one is dealt with by
		// what re-asking its question costs:
		//
		//   - In-file it is a scan of the buffer in hand, so it is
		//     refreshed on the spot (and closes itself on no hits).
		//   - Across the project it CLOSES, like a pinned recipe's. The
		//     commit has just restarted the file index, so a search now is
		//     refused as "still indexing". Left up, it would offer to
		//     replace what it already replaced (N-162). The receipt says
		//     what changed.
		if !wasPinned {
			return
		}
		if m.project {
			if app.findAllPin == m {
				app.dropFindAllPin()
			}
			return
		}
		m.rerun(app)
	})
}

// replaceQuoteMax clips each quoted text in the Replace confirmation.
const replaceQuoteMax = 40

// confirmPlan asks before committing a plan built from this list's rows,
// and runs landed once the edit is in. lead says what changes; this adds
// what it REACHES — which files are written to disk on the user's behalf,
// which stay unsaved buffers, and what is being left out — so the two
// callers (Replace in N, and a recipe's Apply) can't word it differently.
//
// An unpinned list gives its modal slot to the question and comes back when
// nothing was changed: on No, and on a Yes the commit refused (a file moved
// on disk under it). The rows struck off and the text typed into the replace
// box are work, and "No" is often "not yet" (N-164). A pinned panel lives
// outside the slot and never left.
func (m *findAllModal) confirmPlan(a *App, title, lead string, plan *wsEditPlan, skipped int, landed func(*App)) {
	msg := lead
	if plan.toDisk > 0 {
		msg += fmt.Sprintf(" %s not open in a tab will be written to disk now.",
			plural(plan.toDisk, "file", "files"))
	} else {
		msg += " Buffers are edited unsaved."
	}
	if skipped > 0 {
		msg += fmt.Sprintf(" %s skipped (the text changed under them).",
			plural(skipped, "stale row", "stale rows"))
	}
	comeBack := func(*App) {}
	if !m.pinned {
		// Read before openConfirm: taking the slot runs m.replaced, which
		// hands the borrowed tint back and forgets which files wore it.
		tinted := slices.Collect(maps.Keys(a.projFindTints))
		comeBack = func(app *App) { m.reopen(app, tinted) }
	}
	cm := a.openConfirm(title, msg, func(app *App) {
		if ok, _ := app.commitWorkspaceEdit(plan); ok {
			landed(app)
			return
		}
		// The refusal is on the status row. A rollback that could not
		// finish has a dialog of its own up, which outranks the list.
		if app.modal == nil {
			comeBack(app)
		}
	})
	cm.cancelHook = comeBack
}

// reopen puts an unpinned list back in the modal slot as it was left —
// highlight, scroll, dismissals, both fields — and borrows its find tint
// again. The prior find state in m is still the right one to hand back
// later: a question was the only thing on screen in between.
//
// tinted names the files a project list had lit. They are lit again under
// this list's own query; a file closed since simply has no tab.
func (m *findAllModal) reopen(a *App, tinted []string) {
	a.openModal(m)
	if m.project {
		for _, path := range tinted {
			if tab := a.tabByPath(path); tab != nil {
				a.tintForProjectFind(tab, m.query, m.opts)
			}
		}
		m.ensureRowVisible(a)
		return
	}
	if tab := m.tab(a); tab != nil {
		// Options first, as at the open: rows index FindMatches.
		tab.SetFindOptions(m.opts)
		tab.SetFindQuery(m.query)
	}
	m.preview(a)
}

// buildReplacePlan is buildRowPlan for the replace box: every surviving
// row that is still a hit becomes replacement.
func (m *findAllModal) buildReplacePlan(a *App, replacement string) (*wsEditPlan, int, error) {
	mt := m.matcher()
	// Unquoted, like "Rename foo → bar": the label is a phrase that other
	// text wraps ("Undo …", and the receipt's title, which quotes it).
	return m.buildRowPlan(a, "Replace "+showTyped(m.query), func(line []rune, r findAllRow) (string, bool) {
		if !mt.At(line, r.col, r.width) {
			return "", false
		}
		// A regex replacement is a template ($1); expanded here, against
		// the buffer that is about to be edited, before any edit in the
		// plan lands.
		return mt.Expand(line, r.col, r.width, replacement), true
	})
}

// buildRowPlan turns the surviving view rows into a validated
// wsEditPlan: rune-coordinate edits grouped per file, open tabs edited
// in the buffer, everything else loaded through the same guards a real
// open gets (planDocument's contract, minus the LSP coordinate round
// trip — these positions were measured against these buffers directly).
// Returns how many stale rows were skipped alongside the plan.
//
// becomes answers for one row, given the line it points at as it is NOW:
// the text for [col, col+width), or false when the line has moved on and
// the row's coordinates can't be trusted.
func (m *findAllModal) buildRowPlan(a *App, label string, becomes func(line []rune, r findAllRow) (string, bool)) (*wsEditPlan, int, error) {
	type fileEdits struct {
		tab   *editor.Tab
		open  bool
		edits []editor.Edit
	}
	perFile := map[string]*fileEdits{}
	order := []string{}
	skipped := 0

	for _, ri := range m.view {
		r := m.rows[ri]
		var (
			path string
			tab  *editor.Tab
			open bool
		)
		if m.project {
			path = r.path
			if t := a.tabByPath(path); t != nil {
				tab, open = t, true
			}
		} else {
			tab, open = m.tab(a), true
			if tab == nil {
				return nil, 0, fmt.Errorf("the tab this list was opened against is gone")
			}
			if tab.Path == "" {
				return nil, 0, fmt.Errorf("save the buffer first — replace needs a file behind it")
			}
			path = tab.Path
		}
		fe, ok := perFile[path]
		if !ok {
			if tab == nil {
				t, err := editor.NewTab(path)
				if err != nil {
					return nil, 0, fmt.Errorf("%s: %w", filepath.Base(path), err)
				}
				tab = t
			}
			fe = &fileEdits{tab: tab, open: open}
			perFile[path] = fe
			order = append(order, path)
		}
		// Staleness against the buffer that will actually be edited —
		// same check rowStale draws with, generalized to any file.
		line := []rune{}
		if r.line >= 0 && r.line < fe.tab.Buffer.LineCount() {
			line = fe.tab.Buffer.LineRunes(r.line)
		}
		text, live := becomes(line, r)
		if !live {
			skipped++
			continue
		}
		fe.edits = append(fe.edits, editor.Edit{
			Start:   editor.Position{Line: r.line, Col: r.col},
			End:     editor.Position{Line: r.line, Col: r.col + r.width},
			NewText: text,
		})
	}

	plan := &wsEditPlan{label: label}
	for _, path := range order {
		fe := perFile[path]
		if len(fe.edits) == 0 {
			continue
		}
		editor.NormalizeEdits(fe.edits)
		if i := editor.OverlapIndex(fe.edits); i >= 0 {
			return nil, 0, fmt.Errorf("overlapping matches at line %d", fe.edits[i].Start.Line+1)
		}
		plan.files = append(plan.files, wsFilePlan{
			path: path, tab: fe.tab, open: fe.open, edits: fe.edits,
		})
		plan.count += len(fe.edits)
		if !fe.open {
			plan.toDisk++
		}
	}
	return plan, skipped, nil
}

// findAllPinContains reports whether (x, y) falls on the pinned panel —
// the mouse router's gate, mirroring gitPanelContains and friends.
func (a *App) findAllPinContains(x, y int) bool {
	if a.findAllPin == nil {
		return false
	}
	mx, my, mw, mh := a.findAllPin.rect(a)
	return x >= mx && x < mx+mw && y >= my && y < my+mh
}
