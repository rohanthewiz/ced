// =============================================================================
// File: internal/app/modals.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-04-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// Portions copyright 2026 Cloudmanic, LLC. Original author: Spicer Matthews.
// =============================================================================

// modals.go houses the editor's small secondary modals: a single-line text
// prompt (used for Rename and New File), a Yes/No confirmation (used for
// Delete, and in "info" flavour for reporting command output), the
// Save/Discard/Cancel unsaved-changes dialog, and the right-click context
// menu over the file tree. Each implements the modal interface from
// modal.go and owns its own state; App.modal holds whichever one is up.

package app

import (
	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/book"
	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/filetree"
	"github.com/rohanthewiz/ced/internal/unpack"
)

// Layout constants for the secondary modals. Width is wide enough to hold a
// reasonably long filename or sentence; heights are fixed by the row layout
// in the draw functions below.
const (
	promptModalWidth   = 54
	promptModalHeight  = 9
	confirmModalWidth  = 54
	confirmModalHeight = 9
	// confirmMaxMessageRows bounds how far a wrapped confirm message may
	// grow the dialog. Past it the last row is elided: a runaway message
	// (a pathological filename) must not push the Yes/No row off a short
	// window, and ten rows is far more than any sentence ced writes.
	confirmMaxMessageRows = 10

	// contextMenuWidth is fixed so the popup geometry stays predictable —
	// the labels are short enough to fit comfortably.
	contextMenuWidth = 19
)

// closeAllModals dismisses every overlay in one shot — the active modal,
// the main action menu, and the find bar — and parks any in-flight drag /
// auto-scroll state. openModal calls it first so overlays stay mutually
// exclusive and a stale drag from before the modal opened can't keep
// extending a selection underneath it.
func (a *App) closeAllModals() {
	// A modal that borrowed editor state hears that it is being displaced
	// (replacedModal, modal.go) — cleared FIRST, so the hook runs once and
	// sees an empty slot.
	if r, ok := a.modal.(replacedModal); ok {
		a.modal = nil
		r.replaced(a)
	}
	a.menuOpen = false
	a.modal = nil
	// The find bar goes too, so its query is remembered on the way out —
	// the same record closeFind makes (see rememberFindBar).
	a.rememberFindBar()
	a.findHist = histDrop{}
	// A modal replacing the bar is not the bar's Esc: the caret stays
	// where the search left it, as it always has for these closes.
	a.findFrom = viewMark{}
	// The pinned find-all panel stays (it is furniture), but its
	// replacement dropdown is a popup like the bar's and goes with them.
	if a.findAllPin != nil {
		a.findAllPin.replHist = histDrop{}
	}
	a.findOpen = false
	a.findReplaceOpen = false
	a.findFocus = findFocusQuery
	a.findField = textField{}
	a.replField = textField{}
	a.hoveredMenuRow = -1
	a.dragMode, a.dragSplitOffset = "", 0
	a.stopAutoScroll()
	// The which-key overlay rides along: it never coexists with a modal
	// or the menu, and every surface that opens one comes through here.
	a.closeWhichKey()
	// So does the dwell tooltip, on the same grounds — and this call is
	// also what cancels a hover request already in flight, so an overlay
	// opened during the round trip can't be painted over by an answer
	// that arrives after it.
	a.closeHoverDwell()
	a.closeDiagTip()
	a.closeHunkTip()
	a.closeButtonTip()
}

// anyModalOpen reports whether any overlay surface is on screen. Used by
// the main event router to short-circuit normal editor input. The find
// bar is included so a key/mouse handler can use this to know "is the
// user mid-task in some overlay surface".
func (a *App) anyModalOpen() bool {
	return a.menuOpen || a.modal != nil || a.findOpen
}

// modalChrome bundles the style set every modal draws with, so each
// draw method derives them once from the theme instead of re-deriving
// five styles inline.
type modalChrome struct {
	bg     tcell.Color
	bgSt   tcell.Style
	border tcell.Style
	title  tcell.Style
	muted  tcell.Style
	body   tcell.Style
}

// chrome builds the shared modal style set from the active theme.
func (a *App) chrome() modalChrome {
	bg := a.theme.LineHL
	return modalChrome{
		bg:     bg,
		bgSt:   tcell.StyleDefault.Background(bg).Foreground(a.theme.Text),
		border: tcell.StyleDefault.Background(bg).Foreground(a.theme.Subtle),
		title:  tcell.StyleDefault.Background(bg).Foreground(a.theme.Accent).Bold(true),
		muted:  tcell.StyleDefault.Background(bg).Foreground(a.theme.Muted),
		body:   tcell.StyleDefault.Background(bg).Foreground(a.theme.Text),
	}
}

// drawFrame paints the standard modal shell: filled background, border,
// title row with the trailing "esc" hint, and the divider under the
// title. Every titled modal opens its draw method with this.
func (c modalChrome) drawFrame(scr tcell.Screen, mx, my, mw, mh int, title string) {
	fillRect(scr, mx, my, mw, mh, c.bgSt)
	drawBorder(scr, mx, my, mw, mh, c.border)
	drawHDivider(scr, mx, my+2, mw, c.border)
	drawAt(scr, mx+1, my+1, " "+title, c.title)
	hint := "esc "
	drawAt(scr, mx+mw-1-runeLen(hint), my+1, hint, c.muted)
}

// centeredRect centers a w×h rectangle in the window, clamped to (0,0)
// so a modal taller/wider than a tiny terminal still starts on screen.
func (a *App) centeredRect(w, h int) (x, y, ww, hh int) {
	x = (a.width - w) / 2
	y = (a.height - h) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return x, y, w, h
}

// -----------------------------------------------------------------------------
// Prompt modal (text input + OK / Cancel)
// -----------------------------------------------------------------------------

// promptExtra is one optional button on the prompt's button row, right
// of OK — for a prompt whose value can be PRODUCED as well as typed, or
// whose result has a knob attached to it.
//
// label is a function, not a string, because an extra may be a toggle
// whose label IS its state (the commit prompt's [trailer: on] chip): the
// row is redrawn every frame, so the label can never lag the value it
// reports. width is the cells reserved for it and must cover the widest
// label it can ever show — a click target that resizes as you toggle it
// slides out from under the pointer, the same rule that right-anchors
// the push dialog's Force button.
//
// key is the extra's KEYBOARD twin, fired as Alt+<key> while the prompt
// has the keyboard. Every mouse affordance in this editor owes one
// (macOS Terminal + tmux swallows clicks), and a prompt cannot borrow
// the ≡ menu for it — the modal owns the keyboard, so the menu is
// unreachable from here. Alt is safe for exactly the find bar's reason:
// this surface consumes the keystroke, so handleKey's Alt+rune leader
// branch never sees it, including in tmux where "Esc a" arrives folded
// as Alt+a. Zero means no chord.
type promptExtra struct {
	label func(*App) string
	width int
	key   rune
	run   func(*App)
}

// promptModal is a single-line text input with OK / Cancel. callback
// runs with the trimmed value when the user confirms with Enter or
// clicks OK; an empty submit is ignored.
type promptModal struct {
	title    string
	hint     string
	field    textField
	callback func(*App, string)

	// extras are OPTIONAL buttons on the button row, laid out RIGHT to
	// left in slice order — so extras[0] keeps the right edge whatever
	// else joins it, and the primary action never moves under the
	// pointer as its neighbours come and go.
	//
	// Two callers today, both on the commit prompt (gitcommitmsg.go):
	// the ✦ AI button, which is the terminal state of the pre-commit
	// survey — the walk ends on the message field, and drafting the
	// message has to be reachable from there rather than from a picker
	// two gestures back (gitpanelwalk.go) — and the [trailer: on] chip
	// beside it. Empty slice = no buttons, and the modal is exactly what
	// it always was.
	extras []promptExtra

	// histKind names the search history this prompt offers under its
	// field (searchhistory.go); empty means none, and the prompt is
	// exactly what it always was. hist is that dropdown's state.
	histKind string
	hist     histDrop

	// The LIVE hooks — all nil on every prompt but Find all in file
	// (findalllive.go), which is then exactly what it always was.
	//
	// onEdit hears the value after every change to it: a keystroke, a
	// history pick, and also an extra firing, because an extra can change
	// what the same text MEANS (the find prompts' case / word / regex
	// chips) without touching a rune of it. It is what lets a prompt
	// answer while the question is still being typed.
	//
	// onCancel runs when the prompt goes away WITHOUT submitting — Esc,
	// Cancel, a click outside, and being REPLACED in the slot (replaced,
	// below) — so a live prompt can put back what its onEdit moved.
	// Submit doesn't run it: the callback owns that exit.
	//
	// onClickAway hears a left press OUTSIDE the box before it cancels.
	// Returning true means the hook dismissed the prompt itself and
	// answered the press (the live prompt goes to the line of code that
	// was clicked, findAllLive.clickAway); false falls through to the
	// ordinary cancel, onCancel and all.
	//
	// status is drawn muted on the blank row under the field (row 5), the
	// live prompt's running answer ("3 of 12 · enter lists them").
	//
	// bottom anchors the box on the editor's last rows instead of the
	// middle of the window. A live prompt previews hits in the code
	// behind it, and the middle is exactly where a centered hit lands.
	// Bottom rather than top — where the find bar sits — because
	// centering can't scroll above line 0 (a hit near the top of a file
	// would stay under a top box), while the bottom has the overscroll
	// allowance to lift a late hit clear.
	onEdit      func(*App, string)
	onCancel    func(*App)
	onClickAway func(a *App, x, y int) bool
	status      func(*App) string
	bottom      bool

	// clearable puts a × at the field's right end (left of the history
	// ▾) that empties the field, with Alt+x as its keyboard twin — the
	// modal owns the keyboard, so the ≡ menu can't be the second door.
	// Set by the find prompts (openFindPrompt), whose pre-fill is a
	// guess the user may want gone in one gesture rather than a held
	// Backspace. The × is drawn only while there is text; with an empty
	// field its two cells are blank field and its rect is zero, so a
	// click there lands on the field as usual. Clearing is an EDIT
	// (onEdit hears it), so a live prompt puts the view back on its own.
	clearable bool

	// complete is the prompt's Tab key: handed the field's value, it
	// returns the value to put back and a note for the blank row under
	// the field (row 5) — the candidates when there are several, "no
	// match" when there are none. nil on every prompt but Open file
	// (openfile.go), where Tab then does what it always did: nothing.
	// It completes the WHOLE value whatever the caret's position — a
	// path completes at its end, and that is the only completer.
	//
	// completeNote is what row 5 shows for it: the last Tab's note, or
	// a reason the prompt was re-opened with. Any edit drops it (edited),
	// since candidates listed for a value that has moved on are wrong.
	// A live prompt's status owns row 5 outright; the two never meet.
	complete     func(a *App, value string) (next, note string)
	completeNote string
}

// promptClearKey is the Alt chord twin of a clearable prompt's ×. x for
// "clear" (the glyph it mirrors); no find-prompt extra uses it (c / w / r).
const promptClearKey = 'x'

// openSearchPrompt is openPrompt for a prompt that asks for a SEARCH:
// the field gets a ▾ and Up opens kind's recent entries under it. The
// callback is unchanged — the search records itself where it runs, so
// the prompt only has to offer the list.
func (a *App) openSearchPrompt(title, hint, initial, kind string, callback func(*App, string)) {
	a.openModal(&promptModal{
		title:    title,
		hint:     hint,
		field:    newTextField(initial),
		callback: callback,
		histKind: kind,
	})
}

// openPrompt shows a single-line text input modal. title is the heading,
// hint is a small subtitle (e.g. "in /path/to/folder"), initial pre-fills
// the input field.
func (a *App) openPrompt(title, hint, initial string, callback func(*App, string)) {
	a.openModal(&promptModal{
		title:    title,
		hint:     hint,
		field:    newTextField(initial),
		callback: callback,
	})
}

// openPasswordPrompt is openPrompt for a password: the field shows a * per
// character, and the callback gets what was typed, spaces at its ends included.
func (a *App) openPasswordPrompt(title, hint string, callback func(*App, string)) {
	a.openModal(&promptModal{
		title:    title,
		hint:     hint,
		field:    textField{secret: true},
		callback: callback,
	})
}

// openPromptExtras is openPrompt with extra buttons on the button row.
// An extra's run function fires INSTEAD of submitting — these are ways
// to fill the field or to qualify what OK will do, not second ways to
// confirm — so one closes the modal itself if that is what it needs
// (the AI draft reopens the prompt when the answer lands).
func (a *App) openPromptExtras(title, hint, initial string, extras []promptExtra, callback func(*App, string)) {
	a.openModal(&promptModal{
		title:    title,
		hint:     hint,
		field:    newTextField(initial),
		callback: callback,
		extras:   extras,
	})
}

// submit runs the prompt's callback with the current value (trimmed of
// surrounding whitespace, unless it is a password) and closes the modal. An empty value is rejected
// silently — the user can still cancel with Esc.
func (m *promptModal) submit(a *App) {
	value := m.field.String()
	if !m.field.secret {
		value = trimSpace(value)
	}
	if value == "" {
		return
	}
	a.closeModal()
	if m.callback != nil {
		m.callback(a, value)
	}
}

// cancel dismisses the prompt without submitting — the one exit Esc,
// Cancel and a click outside share, so a live prompt's onCancel can't be
// skipped by whichever of them a future edit forgets.
func (m *promptModal) cancel(a *App) {
	a.closeModal()
	if m.onCancel != nil {
		m.onCancel(a)
	}
}

// replaced is the replacedModal hook: a prompt displaced by another modal
// was not answered, so it is a cancel — onCancel runs, and a live prompt
// puts the view and the tab's find state back exactly as Esc would
// (N-093). The slot is already clear, so this is onCancel alone, not
// cancel's closeModal + onCancel.
func (m *promptModal) replaced(a *App) {
	if m.onCancel != nil {
		m.onCancel(a)
	}
}

// edited tells a live prompt its value may have changed. Skipped once
// the prompt is no longer the modal: an extra may close it (the commit
// prompt's AI draft does), and an answer painted for a prompt that is
// gone would outlive the question.
func (m *promptModal) edited(a *App) {
	m.completeNote = ""
	if m.onEdit != nil && a.modal == m {
		m.onEdit(a, m.field.String())
	}
}

// handleKey processes keyboard input while the prompt modal is open:
// Enter submits; Esc cancels; Alt+<key> fires the matching extra;
// everything else is standard single-line editing handled by the shared
// textField.
func (m *promptModal) handleKey(a *App, ev *tcell.EventKey) {
	// The history dropdown hears keys first while it is open; a key it
	// hands back (it has closed) carries on as if it never opened.
	if m.hist.open {
		consumed, v, picked := a.histDropKey(&m.hist, m.histGeom(a), ev)
		if picked {
			m.field = newTextField(v)
			m.edited(a)
		}
		if consumed {
			return
		}
	}
	if ev.Key() == tcell.KeyUp && m.histKind != "" {
		m.openHist(a)
		return
	}
	// The extras' chords, then the clear chord (altChords orders them).
	// Clear is consumed even on an empty field so the chord never falls
	// through to the textField as a typed rune; an Alt rune the table
	// doesn't bind still does, as it always has.
	if r, ok := altChordRune(ev); ok && fireAltChord(a, m.altChords(a), r) {
		return
	}
	if ev.Key() == tcell.KeyTab && m.complete != nil {
		m.tabComplete(a)
		return
	}
	switch ev.Key() {
	case tcell.KeyEsc:
		m.cancel(a)
	case tcell.KeyEnter:
		m.submit(a)
	default:
		// Only real edits re-ask: caret motion leaves the question as it
		// was, and re-running it would re-preview for nothing.
		if _, ed := m.field.handleKey(ev); ed {
			m.edited(a)
		}
	}
}

// tabComplete runs the prompt's completer on the field. The field is
// replaced only when the answer differs (caret to the end, as after
// typing it), and that counts as an edit; the note is set AFTER edited,
// which clears it, so the candidates survive the Tab that listed them.
func (m *promptModal) tabComplete(a *App) {
	cur := m.field.String()
	next, note := m.complete(a, cur)
	if next != cur {
		m.field = newTextField(next)
		m.edited(a)
	}
	m.completeNote = note
}

// clear empties the field (the × and Alt+x). An already-empty field is
// left alone so a live prompt isn't re-asked for nothing.
func (m *promptModal) clear(a *App) {
	if len(m.field.value) == 0 {
		return
	}
	m.field = newTextField("")
	m.edited(a)
}

// altChords is the prompt's Alt table (altchords.go): every extra that
// carries a key, in extras order, then the clear chord on a clearable
// prompt. Extras come first so a prompt that ever binds x to an extra
// keeps it (fireAltChord's first match wins).
//
// An extra's chord is followed by edited, as it always was: an extra
// can change what the same text MEANS (the find prompts' case / word /
// regex chips) without touching a rune of it, so a live prompt must
// re-ask. The clear chord goes through clear, which calls edited itself
// and skips an already-empty field.
//
// Deliberately NOT gated on extraRects: a chord cannot mislead the way a
// truncated button would, so an extra the terminal is too narrow to DRAW
// is still reachable from the keyboard — which is the one place the
// narrow-terminal degradation costs nothing.
func (m *promptModal) altChords(*App) []altChord {
	var cs []altChord
	for _, e := range m.extras {
		if e.key == 0 {
			continue
		}
		run := e.run
		cs = append(cs, altChord{key: e.key, run: func(app *App) {
			if run != nil {
				run(app)
			}
			m.edited(app)
		}})
	}
	if m.clearable {
		cs = append(cs, altChord{key: promptClearKey, run: m.clear})
	}
	return cs
}

// buttons returns the Cancel / OK button rects — the one geometry source
// both draw and handleMouse consume.
func (m *promptModal) buttons(a *App) (cancel, ok btnRect) {
	mx, my, _, _ := m.rect(a)
	return btnRect{x: mx + 14, y: my + 6, w: 10}, btnRect{x: mx + 30, y: my + 6, w: 8}
}

// extraRects returns one rect per extra that FITS, in extras order
// (rightmost first). The modal normally widens to carry them all
// (rect), so the short return is the narrow-terminal case: an extra
// that would collide with OK is dropped, and everything further left
// with it — a truncated button is a click target that lies about what
// it runs. Callers index m.extras by the returned slice's index, which
// stays valid because only a TAIL is ever cut.
func (m *promptModal) extraRects(a *App) []btnRect {
	if len(m.extras) == 0 {
		return nil
	}
	mx, my, mw, _ := m.rect(a)
	_, ok := m.buttons(a)
	rects := make([]btnRect, 0, len(m.extras))
	x := mx + mw - 2 // two cells of right margin, border included
	for _, e := range m.extras {
		x -= e.width
		if x < ok.x+ok.w+1 {
			break
		}
		rects = append(rects, btnRect{x: x, y: my + 6, w: e.width})
		x-- // one blank cell between neighbours
	}
	return rects
}

// histBtnRect is the ▾ that opens the history dropdown: the cell just
// right of the field, plus the margin cell beside it so the target is
// two cells wide. Zero when the prompt has no history.
func (m *promptModal) histBtnRect(a *App) btnRect {
	if m.histKind == "" {
		return btnRect{}
	}
	fy, _, end := m.fieldSpan(a)
	return btnRect{x: end, y: fy, w: 2}
}

// clearBtnRect is the × that empties the field: the last two cells
// INSIDE the field's span (the glyph plus a blank, so it doesn't butt
// against the ▾), which the text gives up via textSpan. Zero unless the
// prompt is clearable and the field holds text: an empty field has
// nothing to clear, and a drawn-but-dead button would lie.
func (m *promptModal) clearBtnRect(a *App) btnRect {
	if !m.clearable || len(m.field.value) == 0 {
		return btnRect{}
	}
	fy, _, end := m.fieldSpan(a)
	return btnRect{x: end - promptClearWidth, y: fy, w: promptClearWidth}
}

// promptClearWidth is the cells the × reserves at the field's end.
const promptClearWidth = 2

// textSpan is the part of the field row the TEXT may use: fieldSpan,
// less the × cells on a clearable prompt. Reserved whether or not the ×
// is showing, so the text doesn't reflow (and the caret jump) when the
// first rune makes it appear.
func (m *promptModal) textSpan(a *App) (y, start, end int) {
	y, start, end = m.fieldSpan(a)
	if m.clearable {
		end -= promptClearWidth
	}
	return y, start, end
}

// histGeom lays the dropdown out under the field — the one geometry
// draw, keys and the mouse share. It prefers DOWN: a centered prompt
// has the lower half of the screen free, and the list then reads in the
// order it is stored, newest on top.
func (m *promptModal) histGeom(a *App) histGeom {
	fy, start, end := m.fieldSpan(a)
	return a.histDropGeom(&m.hist, btnRect{x: start, y: fy, w: end - start + 1})
}

// openHist opens the dropdown on this prompt's history, highlighting the
// field's current text when it is already an entry.
func (m *promptModal) openHist(a *App) {
	a.openHistDrop(&m.hist, m.histKind, m.field.String(), false)
}

// fieldSpan returns the input row and its [start, end) columns.
func (m *promptModal) fieldSpan(a *App) (y, start, end int) {
	mx, my, mw, _ := m.rect(a)
	return my + 4, mx + 3, mx + mw - 3
}

// handleMouse processes mouse input while the prompt modal is open.
// Clicks on OK / Cancel run the corresponding action; clicks outside the
// modal cancel; clicks on the input field reposition the cursor.
func (m *promptModal) handleMouse(a *App, x, y int, btn tcell.ButtonMask) {
	// The history dropdown can hang past the prompt's box, so it is asked
	// before the outside-click-cancels rule below would dismiss the whole
	// prompt for a click on one of its rows. A click it hands back has
	// closed it and is then routed as if it had never been open.
	if m.hist.open {
		consumed, v, picked := a.histDropMouse(&m.hist, m.histGeom(a), m.histBtnRect(a), x, y, btn)
		if picked {
			m.field = newTextField(v)
			m.edited(a)
		}
		if consumed {
			return
		}
	}
	if btn&tcell.Button1 == 0 {
		return
	}
	mx, my, mw, mh := m.rect(a)
	if x < mx || x >= mx+mw || y < my || y >= my+mh {
		if m.onClickAway != nil && m.onClickAway(a, x, y) {
			return
		}
		m.cancel(a)
		return
	}
	if m.histBtnRect(a).contains(x, y) {
		m.openHist(a)
		return
	}
	if m.clearBtnRect(a).contains(x, y) {
		m.clear(a)
		return
	}
	cancel, ok := m.buttons(a)
	switch {
	case cancel.contains(x, y):
		m.cancel(a)
		return
	case ok.contains(x, y):
		m.submit(a)
		return
	}
	for i, r := range m.extraRects(a) {
		if r.contains(x, y) {
			if run := m.extras[i].run; run != nil {
				run(a)
			}
			m.edited(a)
			return
		}
	}
	fy, start, end := m.textSpan(a)
	if y == fy {
		m.field.clickAt(start, end, x)
	}
}

// rect returns the on-screen rectangle of the prompt modal, centered in
// the window — or, for a bottom-anchored (live) prompt, still centered
// across but resting on the editor's last row (see bottom).
func (m *promptModal) rect(a *App) (x, y, w, h int) {
	x, y, w, h = a.centeredRect(m.width(a), promptModalHeight)
	if m.bottom {
		_, ey, _, eh := a.editorRect()
		// Never higher than the centered spot: on a window too short for
		// the editor to end below the middle, the centered box is the
		// one that still fits.
		y = max(y, ey+eh-h)
	}
	return x, y, w, h
}

// width is promptModalWidth, GROWN when extras need room past OK — the
// same "the modal sizes to its content" rule confirmModal already
// follows for its extra body lines, applied to the other axis. A prompt
// with no extras is exactly its old self.
//
// The growth is refused on a terminal too narrow to hold it: a box
// wider than the window would paint its right half off screen, taking
// the buttons with it, which is worse than dropping the extras
// (extraRects) and keeping a working prompt.
func (m *promptModal) width(a *App) int {
	if len(m.extras) == 0 {
		return promptModalWidth
	}
	// 43 = the two-cell right margin extraRects reserves, plus the
	// leftmost column an extra should start in: OK's last cell is mx+37
	// and three blanks separate the confirm pair from the extras, the
	// same visible gap that already separates Cancel from OK. (The
	// hit-test in extraRects tolerates one blank — that is the
	// narrow-terminal floor, not the layout.) Each extra then costs its
	// width, and each pair of neighbours one blank between them.
	need := 43
	for _, e := range m.extras {
		need += e.width + 1
	}
	need-- // no gap to the right of the rightmost extra
	if need > promptModalWidth && need <= a.width {
		return need
	}
	return promptModalWidth
}

// draw renders the prompt modal: a centered box with a title row, a
// single-line text input, and a Cancel / OK button row.
//
// Rows (relY):
//
//	0   top border
//	1   title — "<title>   esc"
//	2   divider
//	3   hint (greyed)
//	4   input field    [ value          × ▾]  (× clearable, ▾ history)
//	5   blank — or the live status (status), when set, or the Tab
//	    completer's note (completeNote)
//	6   buttons        [ Cancel ]   [  OK  ]
//	7   blank
//	8   bottom border
func (m *promptModal) draw(a *App) {
	mx, my, mw, mh := m.rect(a)
	c := a.chrome()
	c.drawFrame(a.screen, mx, my, mw, mh, m.title)

	if m.hint != "" {
		// Clipped at the border: a hint built from a path (a deep folder
		// in "Find all in folder") or one naming several chords can be
		// wider than the box, and drawAt would paint it across the frame
		// and onto whatever is beside the modal.
		drawAt(a.screen, mx+2, my+3, clipRunes(m.hint, mw-4), c.muted)
	}

	fy, start, end := m.textSpan(a)
	inputStyle := tcell.StyleDefault.Background(a.theme.BG).Foreground(a.theme.Text)
	m.field.draw(a.screen, fy, start, end, inputStyle, true)
	if m.clearable {
		// The reserved cells always get the field's background (the
		// textField paints only through its own end), so the box reads
		// as one field with or without the ×.
		_, _, fend := m.fieldSpan(a)
		for cx := end; cx < fend; cx++ {
			a.screen.SetContent(cx, fy, ' ', nil, inputStyle)
		}
		if b := m.clearBtnRect(a); b.w > 0 {
			drawAt(a.screen, b.x, b.y, "×", inputStyle.Foreground(a.theme.Muted))
		}
	}
	if m.histKind != "" {
		// The ▾ sits on the field's own background so the pair reads as
		// one combo box, and the hint row names its key — right-aligned,
		// and only when the caller's hint leaves room for it.
		b := m.histBtnRect(a)
		drawAt(a.screen, b.x, b.y, "▾", tcell.StyleDefault.Background(a.theme.BG).Foreground(a.theme.Muted))
		if tip := "↑ recent"; runeLen(m.hint)+runeLen(tip)+3 <= mw-4 {
			drawAt(a.screen, mx+mw-2-runeLen(tip), my+3, tip, c.muted)
		}
	}
	if m.status != nil {
		if s := m.status(a); s != "" {
			drawAt(a.screen, start, fy+1, clipRunes(s, end-start), c.muted)
		}
	} else if m.completeNote != "" {
		drawAt(a.screen, start, fy+1, clipRunes(m.completeNote, end-start), c.muted)
	}

	cancel, ok := m.buttons(a)
	drawButton(a.screen, cancel.x, cancel.y, "[ Cancel ]", c.bg, a.theme.Text, false)
	drawButton(a.screen, ok.x, ok.y, "[  OK  ]", c.bg, a.theme.Accent, true)
	for i, r := range m.extraRects(a) {
		// Padded to the reserved width so a toggle whose two labels
		// differ in length ("[trailer: on]" / "[trailer: off]") leaves
		// no stale cell behind when it shortens.
		drawButton(a.screen, r.x, r.y, padTo(m.extras[i].label(a), r.w), c.bg, a.theme.AccentSoft, false)
	}
	// Last, so the list covers the buttons it hangs over.
	if m.hist.open {
		a.drawHistDrop(&m.hist, m.histGeom(a))
	}
}

// padTo right-pads s with spaces to w cells, leaving a longer string
// alone (the caller reserved the width, so an over-long label is a bug
// at the call site, not something to truncate here).
func padTo(s string, w int) string {
	for n := runeLen(s); n < w; n++ {
		s += " "
	}
	return s
}

// -----------------------------------------------------------------------------
// Confirm modal (Yes / No, or single-OK "info" flavour)
// -----------------------------------------------------------------------------

// confirmModal is a Yes/No confirmation. callback runs only when the
// user picks Yes. cancelHook, when set, runs when the modal is dismissed
// any other way — No, Esc, or a click outside — so flows like the
// format-trust prompt can react to a negative answer. The info flag
// flips it into a single-button "OK" report (multi-line body in lines)
// for passive output like a failed custom action's stderr.
//
// The body is either message (one string, WRAPPED to the dialog's width)
// or lines (the caller's own breaks, still centered) — see
// openConfirmLines for when a caller wants the second. The modal grows a
// row per extra line and the button row rides down with it, so both
// spellings share one layout.
type confirmModal struct {
	title      string
	message    string
	hover      int // 0 = No (the safe default), 1 = Yes
	callback   func(*App)
	cancelHook func(*App)
	info       bool
	lines      []string
}

// openConfirm shows a Yes/No confirmation modal. message is the body text
// shown to the user, wrapped over as many rows as it needs (confirmBody);
// callback runs only when the user picks Yes. The default
// focus lands on No so an accidental Enter is harmless — important for
// destructive actions like Delete. The returned modal lets callers arm
// cancelHook (format-trust deny, format-install decline) without a
// side-channel field on App.
func (a *App) openConfirm(title, message string, callback func(*App)) *confirmModal {
	m := &confirmModal{title: title, message: message, callback: callback}
	a.openModal(m)
	return m
}

// openConfirmLines is openConfirm with a multi-line body — same Yes/No
// contract, same default focus on No.
//
// It exists for the confirms that state several FACTS: "Cherry-pick
// abc1234 «subject» onto main" names three, and where the breaks fall is
// the caller's call (it knows which fact is the one worth its own line).
// openConfirm's message is one sentence run and wraps itself; these lines
// are taken as given, and the drawer elides one that is too wide.
func (a *App) openConfirmLines(title string, lines []string, callback func(*App)) *confirmModal {
	m := &confirmModal{title: title, lines: lines, callback: callback}
	a.openModal(m)
	return m
}

// confirmBody is the Yes/No flavour's body text: the lines when a caller
// supplied them, else the single message wrapped to the dialog's text
// width. One accessor so the drawer and the geometry can never disagree
// about how tall the body is.
//
// The message WRAPS because it used to be elided at ~50 cells, and what
// fell off the end was the part that mattered: "4 occurrences in 2 files.
// 1 file not open in a tab will be written to disk now." asked for a Yes
// while hiding what Yes would do. Fixed here rather than at that call, so
// no confirm can hide its own ending. wrapTooltipLine, not a Fields-based
// wrapper: a filename with a double space in it must read as it is.
func (m *confirmModal) confirmBody() []string {
	if len(m.lines) > 0 {
		return m.lines
	}
	const textW = confirmModalWidth - 4
	runes := []rune(m.message)
	var rows []string
	for _, sg := range wrapTooltipLine(runes, textW) {
		rows = append(rows, string(runes[sg.start:sg.end]))
	}
	if len(rows) > confirmMaxMessageRows {
		rows = rows[:confirmMaxMessageRows]
		last := len(rows) - 1
		rows[last] = elide(rows[last]+"…", textW)
	}
	return rows
}

// confirmBodyRows is how many body rows the modal reserves — at least
// one, so an empty body still leaves the layout the drawer expects. The
// single source rect() and buttons() both derive from, which is what
// keeps the button row glued under the body however long it is.
func (m *confirmModal) confirmBodyRows() int {
	return max(len(m.confirmBody()), 1)
}

// openInfo opens the confirm modal in single-button "OK" flavour for
// passive reporting — most importantly, the full stderr from a failed
// custom action where the status-bar flash isn't enough room. lines is
// drawn one row per entry inside the modal body. Empty input falls
// back to a single "(no output captured)" line so the dialog never
// looks broken.
func (a *App) openInfo(title string, lines []string) {
	if len(lines) == 0 {
		lines = []string{"(no output captured)"}
	}
	a.openModal(&confirmModal{title: title, info: true, lines: lines})
}

// yes runs the confirm callback and closes the modal.
func (m *confirmModal) yes(a *App) {
	a.closeModal()
	if m.callback != nil {
		m.callback(a)
	}
}

// cancel dismisses the confirm modal without running the callback,
// firing cancelHook (if armed) after the close so the hook can open a
// follow-up modal without this one stomping it.
func (m *confirmModal) cancel(a *App) {
	a.closeModal()
	if m.cancelHook != nil {
		m.cancelHook(a)
	}
}

// handleKey processes keyboard input while the confirm modal is open.
// Left / Right toggle focus between [No] and [Yes]; Enter activates the
// focused button; Esc cancels.
func (m *confirmModal) handleKey(a *App, ev *tcell.EventKey) {
	if m.info {
		// Info modal has only one button. Any "I'm done" key dismisses;
		// cycling between buttons doesn't apply because there's only one.
		switch ev.Key() {
		case tcell.KeyEsc, tcell.KeyEnter, tcell.KeyTab:
			a.closeModal()
		}
		return
	}
	switch ev.Key() {
	case tcell.KeyEsc:
		m.cancel(a)
	case tcell.KeyEnter:
		if m.hover == 1 {
			m.yes(a)
		} else {
			m.cancel(a)
		}
	case tcell.KeyLeft, tcell.KeyTab:
		// Tab cycles between buttons; Left moves to No.
		if ev.Key() == tcell.KeyTab {
			m.hover = 1 - m.hover
		} else {
			m.hover = 0
		}
	case tcell.KeyRight:
		m.hover = 1
	}
}

// buttons returns the No / Yes button rects. The hit widths are a shade
// wider than the drawn labels on purpose — they preserve the historical
// click zones so a near-miss on a short label still lands.
//
// The row sits directly under the body rather than at a fixed offset, so
// a multi-line body pushes the buttons down instead of having text drawn
// over them. A one-line body reproduces the historical my+5 exactly.
func (m *confirmModal) buttons(a *App) (no, yes btnRect) {
	mx, my, _, _ := m.rect(a)
	by := my + 4 + m.confirmBodyRows()
	return btnRect{x: mx + 14, y: by, w: 8}, btnRect{x: mx + 28, y: by, w: 10}
}

// okButton returns the single centered OK button rect used in info mode.
func (m *confirmModal) okButton(a *App) btnRect {
	mx, my, mw, mh := m.rect(a)
	return btnRect{x: mx + (mw-10)/2, y: my + mh - 3, w: 10}
}

// handleMouse processes mouse input for the confirm modal. Hovering
// a button highlights it; clicking it activates. Clicks outside the modal
// cancel.
func (m *confirmModal) handleMouse(a *App, x, y int, btn tcell.ButtonMask) {
	mx, my, mw, mh := m.rect(a)
	if m.info {
		// Single OK button. Outside the modal dismisses too — same
		// convention as the rest of the modals.
		if btn&tcell.Button1 == 0 {
			return
		}
		if x < mx || x >= mx+mw || y < my || y >= my+mh {
			a.closeModal()
			return
		}
		if m.okButton(a).contains(x, y) {
			a.closeModal()
		}
		return
	}
	no, yes := m.buttons(a)
	// Hover tracking — works for any move, with a button bit set or not.
	switch {
	case no.contains(x, y):
		m.hover = 0
	case yes.contains(x, y):
		m.hover = 1
	}
	if btn&tcell.Button1 == 0 {
		return
	}
	if x < mx || x >= mx+mw || y < my || y >= my+mh {
		m.cancel(a)
		return
	}
	switch {
	case no.contains(x, y):
		m.cancel(a)
	case yes.contains(x, y):
		m.yes(a)
	}
}

// rect returns the on-screen rectangle of the confirm modal, centered in
// the window. In info mode the modal grows wider so a command's stderr
// lines fit without aggressive truncation, and taller to fit the line
// list — the chrome (border, title, divider, button row) takes 7 rows
// on top of the body.
func (m *confirmModal) rect(a *App) (x, y, w, h int) {
	w = confirmModalWidth
	// confirmModalHeight is the one-body-row case; each extra line of a
	// multi-line Yes/No body costs exactly one more row.
	h = confirmModalHeight + m.confirmBodyRows() - 1
	if m.info {
		w = 84
		bodyRows := len(m.lines)
		if bodyRows < 1 {
			bodyRows = 1
		}
		h = bodyRows + 7
	}
	return a.centeredRect(w, h)
}

// draw renders the Yes/No modal (or the info flavour).
//
// Rows (relY), for the one-line body; each extra body line pushes
// everything from the button row down by one:
//
//	0   top border
//	1   title — "<title>   esc"
//	2   divider
//	3   blank
//	4   message (centered)
//	5   buttons          [  No  ]    [  Yes  ]
//	6   blank
//	7   blank
//	8   bottom border
func (m *confirmModal) draw(a *App) {
	mx, my, mw, mh := m.rect(a)
	c := a.chrome()
	c.drawFrame(a.screen, mx, my, mw, mh, m.title)

	if m.info {
		// Info mode: left-aligned multi-line body + a single centered
		// OK button. The body is left-aligned because scp/ssh stderr
		// usually starts with file paths that read poorly when centered.
		for i, line := range m.lines {
			drawAt(a.screen, mx+2, my+3+i, cells.Cut(line, mw-4), c.body)
		}
		ok := m.okButton(a)
		drawButton(a.screen, ok.x, ok.y, "[  OK  ]", c.bg, a.theme.Accent, true)
		a.screen.HideCursor()
		return
	}

	// Body — centered; a caller's own line is elided if too long (a
	// message was wrapped to fit already). elide rather than a byte
	// slice: commit subjects reach this modal, and cutting one mid-rune
	// would print mojibake where the safety gate's whole job is to be
	// read. The ellipsis also SAYS that something was cut, which a bare
	// truncation never did.
	for i, line := range m.confirmBody() {
		line = elide(line, mw-4)
		drawAt(a.screen, mx+(mw-runeLen(line))/2, my+4+i, line, c.body)
	}

	// Buttons. Default focus is No so an accidental Enter is non-destructive.
	no, yes := m.buttons(a)
	drawButton(a.screen, no.x, no.y, "[  No  ]", c.bg, a.theme.Text, m.hover == 0)
	drawButton(a.screen, yes.x, yes.y, "[ Yes ]", c.bg, a.theme.Error, m.hover == 1)

	a.screen.HideCursor()
}

// -----------------------------------------------------------------------------
// Save / Discard / Cancel modal (unsaved-changes prompt)
// -----------------------------------------------------------------------------

// dirtyModalWidth and dirtyModalHeight pin the unsaved-changes modal's
// geometry. Wider than the Yes/No confirm so the three buttons sit
// comfortably on one row with breathing space between them.
const (
	dirtyModalWidth  = 60
	dirtyModalHeight = 9
)

// dirtyModal is the unsaved-changes dialog. saveCB runs when the user
// picks Save (typically: save the tab(s), then proceed); discardCB runs
// when the user picks Discard (skip saving, proceed anyway). Cancel just
// dismisses without running anything. hover indexes the button row:
// 0 = Cancel, 1 = Discard, 2 = Save (the default — see openDirtyClose).
type dirtyModal struct {
	title     string
	message   string
	hover     int
	saveCB    func(*App)
	discardCB func(*App)
}

// openDirtyClose shows the unsaved-changes modal with focus on Save.
// Save is the productive answer and loses nothing, so Enter can just
// finish the job: the edits land on disk and the close / quit / folder
// switch proceeds. Discard, the one button that throws work away, sits
// two steps from the default and never takes focus on its own. A failed
// save keeps everything open (every saveCB checks the save before going
// on), so even a mistaken Enter can't turn into lost edits.
func (a *App) openDirtyClose(title, message string, saveCB, discardCB func(*App)) {
	a.openModal(&dirtyModal{title: title, message: message, hover: 2, saveCB: saveCB, discardCB: discardCB})
}

// discard runs the discard callback and dismisses the modal.
func (m *dirtyModal) discard(a *App) {
	a.closeModal()
	if m.discardCB != nil {
		m.discardCB(a)
	}
}

// save runs the save callback and dismisses the modal.
func (m *dirtyModal) save(a *App) {
	a.closeModal()
	if m.saveCB != nil {
		m.saveCB(a)
	}
}

// activate runs the focused button's action — used by Enter and by
// keyboard-driven activations.
func (m *dirtyModal) activate(a *App) {
	switch m.hover {
	case 0:
		a.closeModal()
	case 1:
		m.discard(a)
	case 2:
		m.save(a)
	}
}

// handleKey processes keyboard input while the dirty-close modal is
// open. Left/Right and Tab cycle focus across the three buttons; Enter
// activates the focused button; Esc cancels.
func (m *dirtyModal) handleKey(a *App, ev *tcell.EventKey) {
	switch ev.Key() {
	case tcell.KeyEsc:
		a.closeModal()
	case tcell.KeyEnter:
		m.activate(a)
	case tcell.KeyLeft:
		if m.hover > 0 {
			m.hover--
		}
	case tcell.KeyRight:
		if m.hover < 2 {
			m.hover++
		}
	case tcell.KeyTab:
		m.hover = (m.hover + 1) % 3
	}
}

// buttons returns the (Cancel, Discard, Save) button rects — the single
// geometry source for draw and hit-testing. The trio is spaced to
// center inside the 60-cell modal.
func (m *dirtyModal) buttons(a *App) [3]btnRect {
	mx, my, _, _ := m.rect(a)
	return [3]btnRect{
		{x: mx + 5, y: my + 5, w: 10},  // [ Cancel ]
		{x: mx + 22, y: my + 5, w: 11}, // [ Discard ]
		{x: mx + 42, y: my + 5, w: 8},  // [ Save ]
	}
}

// buttonAt maps a screen cell to a button index (0=Cancel, 1=Discard,
// 2=Save) or -1 when the cell misses every button.
func (m *dirtyModal) buttonAt(a *App, x, y int) int {
	for i, b := range m.buttons(a) {
		if b.contains(x, y) {
			return i
		}
	}
	return -1
}

// handleMouse processes mouse input for the dirty-close modal.
// Hovering a button highlights it; clicking activates. A click outside
// the modal cancels — same as the confirm modal.
func (m *dirtyModal) handleMouse(a *App, x, y int, btn tcell.ButtonMask) {
	// Hover tracking — works for any move with a button bit set or not.
	if idx := m.buttonAt(a, x, y); idx >= 0 {
		m.hover = idx
	}
	if btn&tcell.Button1 == 0 {
		return
	}
	mx, my, mw, mh := m.rect(a)
	if x < mx || x >= mx+mw || y < my || y >= my+mh {
		a.closeModal()
		return
	}
	switch m.buttonAt(a, x, y) {
	case 0:
		a.closeModal()
	case 1:
		m.discard(a)
	case 2:
		m.save(a)
	}
}

// rect returns the on-screen rectangle of the dirty-close modal,
// centered in the window.
func (m *dirtyModal) rect(a *App) (x, y, w, h int) {
	return a.centeredRect(dirtyModalWidth, dirtyModalHeight)
}

// draw renders the Save / Discard / Cancel modal.
//
// Rows (relY):
//
//	0   top border
//	1   title — "<title>   esc"
//	2   divider
//	3   blank
//	4   message (centered)
//	5   buttons    [ Cancel ]    [ Discard ]    [ Save ]
//	6   blank
//	7   blank
//	8   bottom border
func (m *dirtyModal) draw(a *App) {
	mx, my, mw, mh := m.rect(a)
	c := a.chrome()
	c.drawFrame(a.screen, mx, my, mw, mh, m.title)

	// Message — centered, truncated if too long.
	msg := cells.Cut(m.message, mw-4)
	drawAt(a.screen, mx+(mw-runeLen(msg))/2, my+4, msg, c.body)

	// Buttons. Cancel is neutral, Discard is red (destructive),
	// Save is the editor's accent so it reads as the productive default.
	b := m.buttons(a)
	drawButton(a.screen, b[0].x, b[0].y, "[ Cancel ]", c.bg, a.theme.Text, m.hover == 0)
	drawButton(a.screen, b[1].x, b[1].y, "[ Discard ]", c.bg, a.theme.Error, m.hover == 1)
	drawButton(a.screen, b[2].x, b[2].y, "[ Save ]", c.bg, a.theme.Accent, m.hover == 2)

	a.screen.HideCursor()
}

// -----------------------------------------------------------------------------
// Tree right-click context menu
// -----------------------------------------------------------------------------

// contextItem is one row in the tree's right-click context menu. action runs
// against the node the menu was opened for; enabled gates whether the row is
// clickable.
//
// split marks a separator row between two runs of related rows — the
// editor chassis's row kind (editorContextItem, contextmenu.go), with the
// same contract: never hovered, skipped by the arrows, inert on a click.
type contextItem struct {
	label   string
	action  func(*App, *filetree.Node)
	enabled func(*App, *filetree.Node) bool
	split   bool
}

// treeCtxSplit is a separator row for the tree's context menu.
func treeCtxSplit() contextItem { return contextItem{split: true} }

// contextModal is the small right-click popup over the file tree,
// anchored at (x, y) and acting on node.
type contextModal struct {
	x, y int
	// w is the popup's width, sized to its widest label at open
	// (contextMenuWidthFor). 0 — a hand-built modal in a test — reads as
	// contextMenuWidth.
	w     int
	node  *filetree.Node
	items []contextItem
	hover int
	// scroll is the clipped-popup window, shared with the editor's menu
	// (ctxScroll, contextmenu.go) — a file's row list runs past 20, so a
	// short window would otherwise hide the "take it outside" family.
	scroll ctxScroll
}

// openTreeContext opens the context menu near (x, y) for node n. The items
// shown depend on whether n is a file or a folder. Renaming or deleting the
// project root is intentionally not allowed.
//
// The rows fall into runs, divided by split rows (N-108): make or find
// things in this place · change the entry · copy it somewhere · copy its
// name · how it is drawn · collect it (marks, favorites, a tab group) ·
// take it outside ced. A split goes at every boundary; trimCtxSplits drops
// the ones a node kind leaves empty (the root has no Rename run, a file no
// New File run).
func (a *App) openTreeContext(n *filetree.Node, x, y int) {
	items := []contextItem{}
	if n.IsDir {
		items = append(items, contextItem{label: "New File", action: ctxNewFile})
		// New Folder sits directly under it: same noun (a child of this
		// directory), same prompt shape, and the pair reads as one
		// vocabulary rather than two half-features.
		items = append(items, contextItem{label: "New Folder", action: ctxNewFolder})
		// Find all in folder (projectsearch.go): Find all in project scoped
		// to this directory. Directories only, with the other rows that
		// treat the folder as a PLACE; on the root it is the whole
		// project and is labelled as such. ≡ twin: Find → "Find all in
		// folder (sub/)" on the active folder.
		items = append(items, contextItem{label: a.findInFolderContextLabel(n), action: ctxFindInFolder})
		// Find files in folder (finder.go): the file finder scoped to
		// this directory, matching names or folder-relative paths. Under
		// its text-search sibling — the pair answers "which file" and
		// "which line" for the same place. ≡ twin: Find → "Find files in
		// folder (sub/)".
		items = append(items, contextItem{label: a.findFilesInFolderContextLabel(n), action: ctxFindFilesInFolder})
	}
	items = append(items, treeCtxSplit())
	if n != a.tree.Root {
		items = append(items, contextItem{label: "Rename", action: ctxRename})
		// The recoverable delete first (trash.go), then the permanent one.
		items = append(items, contextItem{label: "Move to Trash", action: ctxTrash})
		items = append(items, contextItem{label: "Delete", action: ctxDelete})
		// Git restore (gitrestore.go) sits under Delete — the other row
		// that throws a file's content away — and only on a file in a
		// repository, Paste's conditional-row rule: outside git the verb
		// cannot mean anything. Not gated on the dirty snapshot: it can
		// lag a save by 10s, and the verb's flash already answers "no
		// changes".
		if !n.IsDir && a.gitIsRepo {
			items = append(items, contextItem{label: "Git restore…", action: ctxGitRestore})
		}
		items = append(items, treeCtxSplit())
		// The root is gated out with Rename/Delete: in this window every
		// place to paste it is inside it. Copy to… below takes it.
		items = append(items, contextItem{label: a.ctxCopyLabel(n), action: ctxCopy})
	}
	// Copy to… (copyto.go) copies into a typed folder anywhere on disk,
	// so — unlike Copy — the root is a legal source: its copy just has to
	// land outside it, which the verb checks.
	items = append(items, contextItem{label: "Copy to…", action: ctxCopyTo})
	// Move to… (moveto.go) never takes the root: ced is running in it.
	if n != a.tree.Root {
		items = append(items, contextItem{label: "Move to…", action: ctxMoveTo})
	}
	// Paste is always offered: the files may have been copied in Finder or
	// another ced, which is only looked up on the click (fileclip.go), and
	// with none it says so. The root is allowed: pasting into the project
	// root is the common case.
	items = append(items, contextItem{label: "Paste", action: ctxPaste})
	// The same clipboard, without leaving the original behind.
	items = append(items, contextItem{label: "Move here", action: ctxMoveHere})
	// Zip works on files, folders, and the root alike — the archive
	// is read-only on the source, so no root guard is needed.
	items = append(items, contextItem{label: "Zip", action: ctxZip})
	// Extract (extract.go) is its inverse, on archives only.
	if !n.IsDir && unpack.IsArchive(n.Path) {
		items = append(items, contextItem{label: "Extract", action: ctxExtract})
	}
	// Name / rel path / abs path: the three clipboard rows, shortest
	// string first. The name row is on every node, root included — a
	// folder's or project's name is as pasteable as a file's.
	items = append(items, treeCtxSplit())
	items = append(items, contextItem{label: "Copy name", action: ctxCopyName})
	items = append(items, contextItem{label: "Copy rel path", action: ctxCopyRelativePath})
	items = append(items, contextItem{label: "Copy abs path", action: ctxCopyAbsolutePath})
	items = append(items, treeCtxSplit())
	// Preview / Stop Preview (markdown.go) — a conditional row like Paste
	// and Run rather than part of the fixed vocabulary, because it means
	// nothing on the overwhelming majority of nodes. On a .md file it is
	// what the right-click is usually reaching for: the tree's ordinary
	// click opens SOURCE, and without this the only way to read a
	// document as a document was to open it and then press Esc-v.
	//
	// ONE row, labelled by the clicked file's own tab, not two rows one
	// of which would always be a no-op. The label names the state the
	// click produces (the ≡ toggle convention) and the action reads the
	// same tab it does, so the popup can never offer "Preview" on a file
	// it is already previewing.
	// Read as a book (book.go) is Preview for a folder of documents, and
	// conditional for Preview's reason: most folders have no markdown in
	// them. ≡ twin: View ▸ Book.
	if n.IsDir && book.HasPages(n.Path) {
		items = append(items, contextItem{label: "Read as a book", action: ctxReadAsBook})
	}
	if !n.IsDir && editor.IsMarkdownPath(n.Path) {
		if a.previewingPath(n.Path) {
			items = append(items, contextItem{label: a.ctxPreviewSourceLabel(n), action: ctxStopMarkdownPreview})
		} else {
			items = append(items, contextItem{label: a.ctxPreviewSourceLabel(n), action: ctxPreviewMarkdown})
		}
	}
	// Soft Wrap / Stop Soft Wrap (softwrap.go) sits directly under Preview:
	// both change how a file is DRAWN, and side by side on a .md file they
	// read as the two ways to make a document legible. Offered on every
	// text file rather than conditionally — a long line can live in any of
	// them — so it varies by node KIND the way New File does, never by
	// state. One row, labelled by the clicked file's own tab, the Preview
	// pair's rule.
	if ctxSoftWrapOffered(n) {
		items = append(items, contextItem{
			label:  softWrapContextLabel(a.wrappingPath(n.Path)),
			action: ctxToggleSoftWrap,
		})
	}
	// The multi-selection (treemarks.go). Two rows, and both earn their
	// place in a popup this small:
	//
	//   • Mark / Unmark is the DISCOVERY surface for the whole feature.
	//     The tick lives in one borrowed cell at the row's left edge,
	//     which is close to invisible as an affordance, so without a
	//     right-click row a mouse user would have no way to learn the
	//     gutter is clickable at all.
	//   • "Selected items…" appears only once something is ticked — it
	//     opens the same picker the ≡ File row does, at the point where
	//     the user is already pointing at the set they built.
	//
	// The root is gated out of marking with Rename / Delete and for the
	// same reason: every verb a mark feeds either refuses the project
	// root or means nothing applied to it.
	// Marks, favorites and tab groups share one run: each COLLECTS the
	// entry into something the user comes back to.
	items = append(items, treeCtxSplit())
	if n != a.tree.Root {
		markLabel := "Select"
		if a.tree.IsMarked(n) {
			markLabel = "Unselect"
		}
		items = append(items, contextItem{label: markLabel, action: ctxToggleMark})
	}
	if a.tree.MarkCount() > 0 {
		items = append(items, contextItem{
			label:  "Selected (" + itoa(a.tree.MarkCount()) + ")…",
			action: ctxMarkActions,
		})
	}
	// Favorites (favmanage.go). Directories only: a favorite names a
	// PLACE a project keeps things, and the whole feature — reveal the
	// folder, expand it, put the cursor in it — is about arriving
	// somewhere rather than at something. The root is included; "the
	// project itself" is a name worth having when several checkouts of
	// one repo are open in different panes.
	if n.IsDir {
		items = append(items, contextItem{label: "Add to favorites…", action: ctxAddFavorite})
	}
	// Tab groups (tabgroups.go): a FOLDER group is a rule about a
	// directory, so the directory's own row is its natural door — before
	// this a folder group could only be started from a tab already open
	// in it. Not on the root: a group of every open file groups nothing.
	// ≡ twin: File → "Tab groups…" offers the active folder.
	if n.IsDir && n != a.tree.Root {
		label, run := a.tabGroupFolderItem(n.Path)
		items = append(items, contextItem{label: label, action: func(app *App, _ *filetree.Node) { run(app) }})
	}
	// Open in $EDITOR (openineditor.go) is ALWAYS offered —
	// menuCopilotAuth's rule rather than Paste's. Paste hides because its
	// precondition is something the user just did and can plainly see;
	// this one would hide over a variable they may never have exported,
	// so on a machine with no $EDITOR the row would simply never appear,
	// indistinguishable from the feature not existing. Clicking it with
	// nothing set says so, and says what to set. Offered on files AND
	// directories, because `vim .` / `code .` mean something and the root
	// is the most useful of them.
	//
	// Being unconditional, it joins the FIXED vocabulary and therefore
	// sits above the one row that is still conditional on the node —
	// which is what keeps Run in terminal… last, where its own rule puts
	// it.
	items = append(items, treeCtxSplit())
	items = append(items, contextItem{label: a.openInEditorLabel(), action: ctxOpenInEditor})
	// The rest of the "take it outside ced" family, under its first
	// member and on the same unconditional footing: every node, root
	// included, because a folder (or a file's folder) is what each acts
	// on. A refusal (no desktop over SSH, a missing path) is a flash, not
	// a missing row. hostopen.go, openterminal.go, entrycmd.go.
	items = append(items, contextItem{label: fileManagerLabel(), action: ctxRevealInFileManager})
	items = append(items, contextItem{label: "Open in terminal", action: ctxOpenTerminal})
	items = append(items, contextItem{label: "Shell command…", action: ctxEntryCommand})
	// Refresh (app.go, refreshTreeVerb) re-reads the whole tree, not the
	// clicked node, so it is offered on every row: whatever row the
	// pointer happens to be on, right-click → Refresh is the gesture.
	// Unconditional, so it joins the fixed vocabulary at its end — after
	// the "outside ced" family it would otherwise split, and above Run,
	// which stays last as the one conditional row.
	items = append(items, contextItem{label: "Refresh", action: ctxRefreshTree})

	// Run sits LAST, and only on a file the tree has already marked
	// executable (runexec.go). Appended rather than placed at the top for
	// the same reason Paste is appended: it is a conditional row, not part
	// of the fixed vocabulary the user learns positions in. The ellipsis is
	// the house signal that the row asks something first — here, which
	// directory to run in — and the answer is STAGED on the terminal's
	// input line rather than submitted, so a mis-click costs a keystroke
	// rather than a process.
	if !n.IsDir && n.IsExec {
		items = append(items, contextItem{label: "Run in terminal…", action: ctxRunExecutable})
	}

	items = trimCtxSplits(items, func(it contextItem) bool { return it.split })
	w := a.contextMenuWidthFor(items)
	cx, cy := a.placeContextSized(x, y, len(items), w)
	a.openModal(&contextModal{x: cx, y: cy, w: w, node: n, items: items})
}

// contextMenuWidthFor sizes the tree popup to its widest label, the
// editor menu's rule (contextmenu.go). The fixed contextMenuWidth leaves
// 14 cells after the chevron, and rows like "Add to favorites…" or a
// long "Open in <editor>" used to run over the right border and onto
// the code behind it. contextMenuWidth stays the floor so the common
// popup keeps the shape users know; the screen width is the ceiling.
func (a *App) contextMenuWidthFor(items []contextItem) int {
	widest := 0
	for _, it := range items {
		widest = max(widest, runeLen(it.label))
	}
	return a.contextMenuWidthForLabel(widest)
}

// contextMenuWidthForLabel is the ONE sizing rule for every anchored
// popup (tree, editor, tab, tab group, problems, git log, conflicts),
// given the rune width of its widest label. Each chassis has its own row
// type, so each keeps a tiny adapter that finds the widest label and
// hands it here; the arithmetic lives once so the menus cannot drift
// apart again (they were seven hand copies, some clamping to a zero
// a.width and some not).
//
//	│ ▸ label │   border(1) + pad(1) + chevron(1) + pad(1) + label + pad(1) + border(1)
//
// 0 width (a hand-built App in a test, before any resize) is "unknown",
// not "zero columns": the clamp only applies once the screen is measured.
func (a *App) contextMenuWidthForLabel(widest int) int {
	w := max(contextMenuWidth, widest+6)
	if a.width > 0 {
		w = min(w, a.width)
	}
	return w
}

// placeContext picks an on-screen origin for the context menu. Anchors on
// the click point, but flips left or up when that would put part of the
// popup off-screen.
func (a *App) placeContext(x, y, count int) (int, int) {
	w := contextMenuWidth
	h := count + 2
	cx := x
	cy := y
	if cx+w > a.width {
		cx = x - w + 1
	}
	if cy+h > a.height {
		cy = y - h + 1
	}
	if cx < 0 {
		cx = 0
	}
	if cy < 0 {
		cy = 0
	}
	return cx, cy
}

// rect returns the on-screen rectangle of the context menu, clipped to
// the window (ctxMenuRows).
func (m *contextModal) rect(a *App) (x, y, w, h int) {
	w = m.w
	if w == 0 {
		w = contextMenuWidth
	}
	return m.x, m.y, w, a.ctxMenuRows(m.y, len(m.items)) + 2
}

// handleKey processes keyboard input for the context menu. The arrows
// scroll a clipped popup just enough to keep the hovered row in view.
func (m *contextModal) handleKey(a *App, ev *tcell.EventKey) {
	_, _, _, mh := m.rect(a)
	switch ev.Key() {
	case tcell.KeyEsc:
		a.closeModal()
	case tcell.KeyDown:
		m.step(1)
		m.scroll.reveal(m.hover, len(m.items), mh-2)
	case tcell.KeyUp:
		m.step(-1)
		m.scroll.reveal(m.hover, len(m.items), mh-2)
	case tcell.KeyEnter:
		m.activate(a)
	}
}

// step moves the hover one REAL row in dir, passing over split rows and
// stopping at the ends (no wrap). Every tree row is enabled, so a split
// is the only thing to skip; a builder never ends on one (trimCtxSplits),
// so there is always a row to land on.
func (m *contextModal) step(dir int) {
	for i := m.hover + dir; i >= 0 && i < len(m.items); i += dir {
		if !m.items[i].split {
			m.hover = i
			return
		}
	}
}

// handleMouse processes mouse input for the context menu. Hovering
// a row highlights it; clicking activates. Any click outside the popup
// dismisses it. Row mapping, the wheel and border paging are
// ctxScroll.pointer's, shared with the editor's menu.
func (m *contextModal) handleMouse(a *App, x, y int, btn tcell.ButtonMask) {
	mx, my, mw, mh := m.rect(a)
	row, act, dismiss := m.scroll.pointer(x, y, btn, mx, my, mw, mh, len(m.items))
	if dismiss {
		a.closeModal()
		return
	}
	if row >= 0 {
		m.hover = row
	}
	if act {
		m.activate(a)
	}
}

// activate runs the currently highlighted context item against the
// node the menu was opened for.
func (m *contextModal) activate(a *App) {
	if m.hover < 0 || m.hover >= len(m.items) {
		return
	}
	item := m.items[m.hover]
	// A split row is inert: the popup stays, so a click that fell between
	// two rows costs nothing.
	if item.split {
		return
	}
	a.closeModal()
	if item.action != nil && m.node != nil {
		item.action(a, m.node)
	}
}

// draw renders the right-click context menu at its anchor.
func (m *contextModal) draw(a *App) {
	mx, my, mw, mh := m.rect(a)

	bg := a.theme.LineHL
	bgStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.Text)
	borderStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.Subtle)
	hoverBg := a.theme.Selection
	hoverStyle := tcell.StyleDefault.Background(hoverBg).Foreground(a.theme.Text).Bold(true)
	hoverChevStyle := tcell.StyleDefault.Background(hoverBg).Foreground(a.theme.AccentSoft).Bold(true)
	chevStyle := tcell.StyleDefault.Background(bg).Foreground(a.theme.AccentSoft)

	fillRect(a.screen, mx, my, mw, mh, bgStyle)
	drawBorder(a.screen, mx, my, mw, mh, borderStyle)

	// Only the scrolled window is painted; the border markers announce
	// whatever it leaves out.
	rows := mh - 2
	top := m.scroll.offset(len(m.items), rows)
	for i := top; i < top+rows && i < len(m.items); i++ {
		item := m.items[i]
		cy := my + 1 + (i - top)
		if item.split {
			a.drawCtxSplit(mx, mw, cy, bg)
			continue
		}
		hovered := i == m.hover
		if hovered {
			for cx := mx + 1; cx < mx+mw-1; cx++ {
				a.screen.SetContent(cx, cy, ' ', nil, hoverStyle)
			}
			drawAt(a.screen, mx+2, cy, "▸", hoverChevStyle)
			drawAt(a.screen, mx+4, cy, item.label, hoverStyle)
		} else {
			drawAt(a.screen, mx+2, cy, "▸", chevStyle)
			drawAt(a.screen, mx+4, cy, item.label, bgStyle)
		}
	}
	a.drawCtxScrollMarks(mx, my, mw, mh, top, len(m.items), chevStyle)

	a.screen.HideCursor()
}

// -----------------------------------------------------------------------------
// Drawing helpers shared across modals.
// -----------------------------------------------------------------------------

// fillRect paints a rectangle of (w x h) cells starting at (x, y) with the
// given style.
func fillRect(scr tcell.Screen, x, y, w, h int, st tcell.Style) {
	for cy := y; cy < y+h; cy++ {
		for cx := x; cx < x+w; cx++ {
			scr.SetContent(cx, cy, ' ', nil, st)
		}
	}
}

// drawBorder draws a single-line box border around the rectangle.
func drawBorder(scr tcell.Screen, x, y, w, h int, st tcell.Style) {
	scr.SetContent(x, y, '┌', nil, st)
	scr.SetContent(x+w-1, y, '┐', nil, st)
	scr.SetContent(x, y+h-1, '└', nil, st)
	scr.SetContent(x+w-1, y+h-1, '┘', nil, st)
	for cx := x + 1; cx < x+w-1; cx++ {
		scr.SetContent(cx, y, '─', nil, st)
		scr.SetContent(cx, y+h-1, '─', nil, st)
	}
	for cy := y + 1; cy < y+h-1; cy++ {
		scr.SetContent(x, cy, '│', nil, st)
		scr.SetContent(x+w-1, cy, '│', nil, st)
	}
}

// drawHDivider draws a horizontal divider with ├ ┤ end caps inside an
// existing border.
func drawHDivider(scr tcell.Screen, x, y, w int, st tcell.Style) {
	scr.SetContent(x, y, '├', nil, st)
	scr.SetContent(x+w-1, y, '┤', nil, st)
	for cx := x + 1; cx < x+w-1; cx++ {
		scr.SetContent(cx, y, '─', nil, st)
	}
}

// drawButton renders a "button" — really just bracketed label — at (x, y).
// Active buttons get a tinted background so they read as the focused option.
func drawButton(scr tcell.Screen, x, y int, label string, modalBG tcell.Color, fg tcell.Color, focused bool) {
	bg := modalBG
	st := tcell.StyleDefault.Background(bg).Foreground(fg).Bold(true)
	if focused {
		// Focused button: invert — the label sits on a tinted block.
		st = tcell.StyleDefault.Background(fg).Foreground(modalBG).Bold(true)
	}
	drawAt(scr, x, y, label, st)
}

// runeLen is the number of cells s takes on screen: one per rune, two for
// the CJK characters and emoji that are drawn that wide (widecells.go). For
// an index into s, use utf8.RuneCountInString.
func runeLen(s string) int { return cells.Width(s) }

// trimSpace strips ASCII whitespace from both ends of s. Tiny dependency-free
// substitute for strings.TrimSpace so this file doesn't grow imports.
func trimSpace(s string) string {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}
