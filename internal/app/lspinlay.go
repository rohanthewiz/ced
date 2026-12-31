// =============================================================================
// File: internal/app/lspinlay.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-09-21
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// lspinlay.go is inlay hints — inferred types and parameter names — shown
// as end-of-line notes. WHY end-of-line rather than inside the line is
// editor/linenote.go's whole header; this file is the request, the
// refresh policy, and the one piece of real logic: turning a hint that
// was designed to be read IN PLACE into one that still makes sense read
// at the end of the line.
//
//	dispatch tail ──► inlayAfterEvent ── synced? not yet asked at this rev?
//	                                          │
//	                  goroutine ── textDocument/inlayHint (whole document)
//	                                          │
//	   Tab.SetLineNotes ◄── lspInlayEvent ◄───┘   pinned to (path, EditRev)
//
// The decisions worth spelling out:
//
//   - A HINT LOSES ITS ANCHOR WHEN IT MOVES, SO THE NOTE RESTATES IT. In
//     place, `: int` needs no subject — it sits against `x`. At the end of
//     the line it would be a bare `: int` about nothing. So a type hint is
//     prefixed with the word it followed (`x: int`) and a parameter hint
//     is suffixed with the argument it preceded (`level: 3`). inlayNote is
//     that reconstruction, and it is a pure function of the line's text.
//   - IT RIDES THE EXISTING SYNC, WITH NO TIMER OF ITS OWN. A request is
//     only worth making once the server has the text on screen, and
//     lsp.syncedRev already says when that is: the dispatch-tail check
//     fires the first time the active tab is in sync at a revision nobody
//     has asked about. The LSP debounce is therefore this feature's
//     debounce too, and an idle editor arms nothing (the caret-blink
//     constraint).
//   - ONE ASK PER (path, revision), recorded BEFORE the answer arrives and
//     kept whatever the answer was. Without that an empty or failed answer
//     would be re-requested on every event forever. A server that answers
//     "METHOD NOT FOUND" is not asked again at all, since that does not
//     get better. Any other error costs only this revision's hints:
//     rust-analyzer says "content modified" while it loads. A server
//     finishing its load clears the record, because a cold server's empty
//     or failed answer was not its real one.
//   - THE ACTIVE TAB ONLY, the whole document. Whole-document because a
//     window-scoped request would have to re-ask on every scroll, and
//     scrolling must stay free; capped by line count so a generated
//     ten-thousand-liner costs nothing rather than a little.
//   - Hints have to be switched ON in some servers (gopls ships with all
//     of them off), which is what lspServerDef.initOptions is for.

package app

import (
	"sort"
	"strings"
	"time"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/lsp"
	"github.com/rohanthewiz/ced/internal/userconfig"
)

// inlayMaxLines is the document size past which hints are not requested.
const inlayMaxLines = 8000

// inlayArgMaxRunes caps the argument text restated beside a parameter
// name; a long expression is cut rather than doubling the line.
const inlayArgMaxRunes = 18

// lspInlayEvent carries one document's hints to the main loop.
type lspInlayEvent struct {
	when  time.Time
	path  string
	rev   int // Tab.EditRev the request was made at
	hints []lsp.InlayHint
	err   error
}

// When satisfies the tcell.Event interface.
func (e *lspInlayEvent) When() time.Time { return e.when }

// inlayAfterEvent runs in the dispatch tail and asks for the hints of
// each file on the screen the first time it is in sync at an unasked
// revision. A handful of compares in the common case.
func (a *App) inlayAfterEvent() {
	if !a.inlayEnabled || a.screen == nil {
		return
	}
	for _, t := range a.tabsOnScreen() {
		a.inlayAsk(t)
	}
}

// inlayAsk asks for one tab's hints unless this revision was asked for.
func (a *App) inlayAsk(t *editor.Tab) {
	if t.Path == "" || t.IsImage() || t.Buffer == nil {
		return
	}
	def := lspServerFor(t.Path)
	client := a.lspClientFor(t.Path)
	if def == nil || client == nil || a.lsp.server(def.id).noInlay {
		return
	}
	if _, open := a.lsp.versions[t.Path]; !open || a.lsp.syncedRev[t.Path] != t.EditRev {
		return // the server has not seen this text yet; the sync will bring us back
	}
	// Stored as rev+1 so the map's zero value means "never asked".
	if a.lsp.inlayAsked[t.Path] == t.EditRev+1 {
		return
	}
	if a.lsp.inlayAsked == nil {
		a.lsp.inlayAsked = map[string]int{}
	}
	a.lsp.inlayAsked[t.Path] = t.EditRev + 1
	if t.Buffer.LineCount() > inlayMaxLines {
		return
	}
	scr, path, rev := a.screen, t.Path, t.EditRev
	rng := wholeDocumentRange(t)
	go func() {
		defer crash.Recover()
		hints, err := client.InlayHints(path, rng)
		postResult(scr, &lspInlayEvent{when: time.Now(), path: path, rev: rev, hints: hints, err: err})
	}()
}

// wholeDocumentRange covers t's buffer and ends at its last character, not
// at the start of the line after it. That shorter spelling names a line the
// document doesn't have: gopls accepts it, rust-analyzer refuses the whole
// request ("Invalid offset"), and Rust files had no hints at all (N-188).
func wholeDocumentRange(t *editor.Tab) lsp.Range {
	last := t.Buffer.LineCount() - 1
	return lsp.Range{End: lspPosFor(t, editor.Position{Line: last, Col: len(t.Buffer.LineRunes(last))})}
}

// handleLSPInlay turns an answer into end-of-line notes on the tab it
// was asked about. A buffer that moved drops it — the next sync asks
// again.
func (a *App) handleLSPInlay(e *lspInlayEvent) {
	if e.err != nil {
		// Only "method not found" stops the asking for good. After any other
		// error the revision stays marked as asked, so nothing repeats until
		// the text moves or the server reports the end of some work.
		if def := lspServerFor(e.path); def != nil && lsp.IsMethodNotFound(e.err) {
			a.lsp.server(def.id).noInlay = true
		}
		return
	}
	t := a.tabByPath(e.path)
	if t == nil || t.EditRev != e.rev || !a.inlayEnabled {
		return
	}
	byLine := map[int][]lsp.InlayHint{}
	for _, h := range e.hints {
		byLine[h.Pos.Line] = append(byLine[h.Pos.Line], h)
	}
	notes := make(map[int]string, len(byLine))
	for line, hs := range byLine {
		if line < 0 || line >= t.Buffer.LineCount() {
			continue
		}
		if note := inlayNote(t.Buffer.LineRunes(line), hs); note != "" {
			notes[line] = note
		}
	}
	t.SetLineNotes(notes)
}

// inlayNote renders one line's hints as a single end-of-line remark,
// left to right, restating what each hint was anchored to.
func inlayNote(runes []rune, hints []lsp.InlayHint) string {
	sort.SliceStable(hints, func(i, j int) bool { return hints[i].Pos.Character < hints[j].Pos.Character })
	parts := make([]string, 0, len(hints))
	seen := map[string]bool{}
	for _, h := range hints {
		col := lsp.RuneCol(runes, h.Pos.Character)
		var part string
		switch {
		case h.Kind == lsp.InlayParameter:
			part = inlayParamPart(h.Label, inlayArgAt(runes, col))
		case (h.Kind == lsp.InlayType || strings.HasPrefix(h.Label, ":")) && inlayAfterCloseParen(runes, col):
			// A type written after a parameter list is the RETURN
			// type, and the word before it is not its subject — there
			// is no word at all, only `)`.
			part = inlayReturnPart(h.Label)
		case h.Kind == lsp.InlayType || strings.HasPrefix(h.Label, ":"):
			part = inlayTypePart(inlayWordBefore(runes, col), h.Label)
		default:
			part = h.Label
		}
		// Two identical remarks on one line (`a, b := f()` both int64
		// still differ by subject; `f(x, x)` does not) say it once.
		if part != "" && !seen[part] {
			seen[part] = true
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " · ")
}

// inlayParamPart joins a parameter label and the argument it named. The
// label carries its own separator, and the two spellings servers use
// want different spacing: `level:` (gopls, clangd, rust-analyzer,
// typescript-language-server) reads as `level: 3`, while basedpyright's
// `name=` is a keyword argument, which Python writes with no space —
// `name="hi"`, not `name= "hi"`. Joining on the label's last rune keeps
// each server's own idiom instead of normalising one into the other.
func inlayParamPart(label, arg string) string {
	if strings.HasSuffix(strings.TrimSpace(label), "=") {
		return strings.TrimSpace(strings.TrimSpace(label) + arg)
	}
	return strings.TrimSpace(label + " " + arg)
}

// inlayTypePart joins a subject and a type label as `subject: type`.
// Servers disagree about who supplies the colon — rust-analyzer's label
// is ": i32", gopls' is a bare "float64" with a padding flag — so it is
// normalised here rather than trusted. No subject leaves the label alone.
func inlayTypePart(subject, label string) string {
	// The blank identifier's type is a fact nobody asked about — the code
	// just said it is being thrown away.
	if subject == "_" {
		return ""
	}
	typ := strings.TrimSpace(strings.TrimPrefix(label, ":"))
	if subject == "" || typ == "" {
		return label
	}
	return subject + ": " + typ
}

// inlayAfterCloseParen reports whether col sits just past a `)`, spaces
// skipped: where a server anchors a function's return-type hint
// (`function greet(name: string) {` gets typescript-language-server's
// `: string` at the `)`), and where no subject word can be found.
func inlayAfterCloseParen(runes []rune, col int) bool {
	if col > len(runes) {
		return false
	}
	for i := col - 1; i >= 0; i-- {
		switch runes[i] {
		case ' ', '\t':
			continue
		case ')':
			return true
		}
		return false
	}
	return false
}

// inlayReturnPart spells a return-type hint `-> T`. TypeScript's label is
// `: string`, which with no subject read `» : string` — a type of
// nothing. The arrow is the form basedpyright (`-> Any`) and clangd
// (`-> int`) already send, so return types read the same whatever the
// server; a label that carries its own arrow passes through untouched.
// Arrow rather than naming the function (`greet(): string`): an arrow
// function or a method on a long line has no name next to its `(`, and
// the note already sits on the function's own line.
func inlayReturnPart(label string) string {
	typ := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(label), ":"))
	if typ == "" {
		return label
	}
	if strings.HasPrefix(typ, "->") {
		return typ
	}
	return "-> " + typ
}

// inlayWordBefore is the identifier ending at col — the subject a type
// hint was written against. WordRange's after-the-word courtesy is
// exactly this lookup.
func inlayWordBefore(runes []rune, col int) string {
	if col < 0 || col > len(runes) {
		return ""
	}
	start, end, ok := editor.WordRange(runes, col)
	if !ok || end != col {
		return ""
	}
	return string(runes[start:end])
}

// inlayArgAt is the argument expression starting at col: up to the next
// top-level comma or the bracket that closes the call, capped. Nesting is
// counted so `f(g(a, b), c)` restates `g(a, b)` rather than `g(a`.
// Strings are not tracked — a comma inside a literal cuts the restated
// text short, which costs a few characters of a remark, not correctness.
func inlayArgAt(runes []rune, col int) string {
	if col < 0 || col >= len(runes) {
		return ""
	}
	depth := 0
	end := col
scan:
	for end < len(runes) {
		switch runes[end] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				break scan
			}
			depth--
		case ',':
			if depth == 0 {
				break scan
			}
		}
		end++
	}
	arg := []rune(strings.TrimSpace(string(runes[col:end])))
	if len(arg) > inlayArgMaxRunes {
		arg = append(arg[:inlayArgMaxRunes-1:inlayArgMaxRunes-1], '…')
	}
	return string(arg)
}

// inlayReask forgets which revisions were asked about, so the next
// dispatch tail asks again. Called when a server finishes loading (its
// earlier empty answer was not its real one) and when the toggle turns
// on.
func (a *App) inlayReask() { a.lsp.inlayAsked = nil }

// menuToggleInlayHints is the ≡ View row.
func (a *App) menuToggleInlayHints() {
	a.closeMenu()
	a.setInlayHints(!a.inlayEnabled)
}

// setInlayHints is the single write path for the preference: state,
// screen, config. Off takes the notes off every tab NOW rather than at
// their next edit.
func (a *App) setInlayHints(on bool) {
	a.inlayEnabled = on
	a.inlayReask()
	if on {
		a.flash("Inlay hints on")
	} else {
		for _, t := range a.tabs {
			t.SetLineNotes(nil)
		}
		a.flash("Inlay hints off")
	}
	if err := userconfig.SaveInlayHints(userconfig.DefaultPath(), on); err != nil {
		a.flash("config: " + err.Error())
	}
}

// inlayHintsToggleLabel names the row by what clicking it does.
func (a *App) inlayHintsToggleLabel() string {
	if a.inlayEnabled {
		return "Hide inlay hints"
	}
	return "Show inlay hints"
}
