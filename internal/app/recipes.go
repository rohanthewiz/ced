// =============================================================================
// File: internal/app/recipes.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// recipes.go runs a plugin RECIPE — a command whose manifest entry holds
// "rewrite" steps instead of a shell line — over the whole project, and
// shows what it would do before it does it.
//
//	≡ row / palette / Esc x <key>
//	      │  runPluginCommand (kill switch) ─► startRecipe
//	      ▼
//	search.Rewrite, off the loop          one Change per line it would alter
//	      │  recipeScanEvent (seq-checked)
//	      ▼
//	the Find-all list, recipe set         func get_name → GetName() {}
//	      │  Delete / ✕ strikes a line off, / filters, y or [ Apply to N ]
//	      ▼
//	confirmRecipe ─► buildRowPlan ─► commitWorkspaceEdit
//	                                      one undo for every file
//
// The engine (steps, their order, what is refused) is search/rewrite.go.
// This file owns only what a person sees, and it owns little of that: the
// list is Find all in project's, and the plan, the confirmation, the rollback,
// the receipt and the one-gesture undo are "Replace in N"'s. A saved
// replace that behaved differently from a typed one would be two features
// to learn for one idea.
//
// Two things are its own:
//
//   - A row is a LINE, not a hit, and shows the edit inline — the old text,
//     an arrow, the new. The list is the review, so it must say what the
//     line becomes; with several steps no single match could.
//   - A row is live while its line still reads exactly as it was scanned
//     (recipeStale). Anything looser would write text computed from a line
//     that is no longer there.
package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/plugins"
	"github.com/rohanthewiz/ced/internal/search"
)

// recipeRun names the command a list came from — enough to run it again.
type recipeRun struct {
	plugin plugins.Plugin
	cmd    plugins.Command
}

// recipeScanEvent carries a finished scan back to the main loop.
type recipeScanEvent struct {
	when      time.Time
	seq       int
	run       recipeRun
	scanned   int // files looked at, for the "nothing to change" answer
	changes   []search.Change
	truncated bool
}

// When satisfies the tcell.Event interface.
func (e *recipeScanEvent) When() time.Time { return e.when }

// startRecipe scans the project off the main loop. It shares the project
// search's generation counter, not one of its own: both end by opening the
// same list, so whichever the user asked for LAST is the one that may.
func (a *App) startRecipe(p plugins.Plugin, c plugins.Command) {
	if a.screen == nil {
		return
	}
	rw, err := search.NewRewriter(c.Rewrite)
	if err != nil {
		// The loader compiled these same steps, so only a hand-built
		// command gets here. Said, not swallowed, all the same.
		a.flash(c.Label + ": " + err.Error())
		return
	}
	all, ok := a.indexedPaths(c.Label)
	if !ok {
		return
	}
	var paths []string
	for _, rel := range all {
		if c.MatchesFile(filepath.Base(rel)) {
			paths = append(paths, rel)
		}
	}
	if len(paths) == 0 {
		a.flash(fmt.Sprintf("%s: no project files match %s", c.Label, c.Glob))
		return
	}

	// The unsaved text of open tabs, taken here because the goroutine may
	// not touch a buffer. Dirty tabs only: a clean one reads the same from
	// disk.
	buffers := map[string]string{}
	for _, t := range a.tabs {
		if t != nil && t.Dirty && t.Path != "" && !t.IsImage() {
			buffers[t.Path] = t.Buffer.String()
		}
	}

	a.projectSearchSeq++
	a.projectSearchActive++
	ev := &recipeScanEvent{seq: a.projectSearchSeq, run: recipeRun{plugin: p, cmd: c}, scanned: len(paths)}
	scr, root := a.screen, a.rootDir
	a.flash(fmt.Sprintf("%s: scanning %s…", c.Label, plural(len(paths), "file", "files")))
	go func() {
		defer crash.Recover()
		ev.changes, ev.truncated = search.Rewrite(root, paths, rw, search.RewriteOptions{Buffers: buffers})
		ev.when = time.Now()
		postResult(scr, ev)
	}()
}

// handleRecipeScan opens the list on the main loop, under the project
// search's rules: a superseded scan is dropped, and one that lands while
// the user is in a dialog says so rather than taking the slot.
func (a *App) handleRecipeScan(e *recipeScanEvent) {
	if a.projectSearchActive > 0 {
		a.projectSearchActive--
	}
	if e.seq != a.projectSearchSeq {
		return
	}
	label := e.run.cmd.Label
	if len(e.changes) == 0 {
		a.flash(fmt.Sprintf("%s: nothing to change in %s", label, plural(e.scanned, "file", "files")))
	}
	if old := a.listAwaiting(); old != nil {
		// The command as it is now: its manifest may have been edited since.
		old.recipe = &e.run
		old.refill(a, a.recipeRows(e.changes), e.truncated)
		return
	}
	if len(e.changes) == 0 {
		return
	}
	if a.modal != nil || a.menuOpen {
		a.flash(fmt.Sprintf("%s: %s to change — run it again", label, plural(len(e.changes), "line", "lines")))
		return
	}
	run := e.run
	m := &findAllModal{
		query:     label,
		tabIdx:    -1, // no single tab behind this list
		project:   true,
		heading:   "Rewrite",
		truncated: e.truncated,
		recipe:    &run,
		rows:      a.recipeRows(e.changes),
		// No filter seed: the query is a label, not text the rows hold.
	}
	m.captureOrigin(a)
	a.showProjectList(m)
}

// recipeArrow separates a row's old text from its new.
const recipeArrow = " → "

// rowLeadMax is how much of the text before a change a row keeps. Unlike a
// search row, which is found by its hit, this row IS the review: a change
// at column 200 must not be drawn past the list's right edge. Find in book
// (booksearch.go) needs it too, its rows being whole paragraphs.
const rowLeadMax = 40

// rowLead compacts what a row shows before its hit by the lists' own rules,
// leading indentation off and tabs as one space, then cuts it to rowLeadMax.
func rowLead(s string) string {
	s = strings.ReplaceAll(strings.TrimLeft(s, " \t"), "\t", " ")
	return cells.ClipFront(s, rowLeadMax)
}

// recipeRows builds one row per changed line. The row's col / width are
// the changed span in the BUFFER, so opening it lands on the change and
// applying it edits nothing else; hit / hitW light "old → new" in the
// display text.
func (a *App) recipeRows(changes []search.Change) []findAllRow {
	rows := make([]findAllRow, 0, len(changes))
	for _, ch := range changes {
		col, width, becomes := changedSpan(ch.Before, ch.After)
		before := []rune(ch.Before)
		lead := rowLead(string(before[:col]))
		edit := recipeText(string(before[col:col+width])) + recipeArrow + recipeText(becomes)
		tail := strings.ReplaceAll(string(before[col+width:]), "\t", " ")
		rows = append(rows, findAllRow{
			line: ch.Line, col: col, width: width,
			text: lead + edit + tail,
			hit:  utf8.RuneCountInString(lead), hitW: utf8.RuneCountInString(edit),
			path:   ch.Path,
			label:  fmt.Sprintf("%s:%d", a.projectSearchLabel(ch.Path), ch.Line+1),
			before: ch.Before, becomes: becomes,
		})
	}
	return rows
}

// recipeText spells one side of an edit on a one-line row: a line break it
// adds is a mark, and an empty side says so — "foo → " would read as a
// row that got cut off.
func recipeText(s string) string {
	if s == "" {
		return "(nothing)"
	}
	return strings.NewReplacer("\t", " ", "\n", "⏎").Replace(s)
}

// changedSpan is the part of before that differs from after: before's
// [col, col+width) becomes the returned text and the rest stands. The
// smallest such span would split words ("get_n → GetN"), so it grows
// outward to whole ones ("get_name → GetName").
//
//	before  func get_name() {}
//	after   func GetName() {}
//	             ├──────┤          common ends trimmed, then grown to words
func changedSpan(before, after string) (col, width int, becomes string) {
	b, n := []rune(before), []rune(after)
	pre := 0
	for pre < len(b) && pre < len(n) && b[pre] == n[pre] {
		pre++
	}
	suf := 0
	for suf < len(b)-pre && suf < len(n)-pre && b[len(b)-1-suf] == n[len(n)-1-suf] {
		suf++
	}
	// Both ends hold the same runes on both sides, so moving a boundary
	// into them keeps the span a true description of the edit. A boundary
	// moves only while it cuts a word: word rune outside, word rune inside
	// (on either side of the edit).
	word := func(r []rune, i, end int) bool { return i < end && editor.IsWordRune(r[i]) }
	for pre > 0 && editor.IsWordRune(b[pre-1]) &&
		(word(b, pre, len(b)-suf) || word(n, pre, len(n)-suf)) {
		pre--
	}
	last := func(r []rune) bool {
		i := len(r) - suf - 1
		return i >= pre && editor.IsWordRune(r[i])
	}
	for suf > 0 && editor.IsWordRune(b[len(b)-suf]) && (last(b) || last(n)) {
		suf--
	}
	return pre, len(b) - suf - pre, string(n[pre : len(n)-suf])
}

// recipeStale reports whether the row's line in tab no longer reads as it
// was scanned.
func (r findAllRow) recipeStale(tab *editor.Tab) bool {
	return tab == nil || tab.Buffer == nil || r.line >= len(tab.Buffer.Lines) ||
		tab.Buffer.Lines[r.line] != r.before
}

// confirmRecipe is the list's "Apply to N": the rows still listed, as one
// undoable edit, after a question that says which files it writes.
func (m *findAllModal) confirmRecipe(a *App) {
	label := m.recipe.cmd.Label
	plan, skipped, err := m.buildRowPlan(a, label, func(line []rune, r findAllRow) (string, bool) {
		return r.becomes, string(line) == r.before
	})
	if err != nil {
		a.flash(label + ": " + err.Error())
		return
	}
	if plan.count == 0 {
		a.flash(label + ": none of these lines still read as listed — a re-runs it")
		return
	}
	lead := fmt.Sprintf("%s rewrites %s in %s.", clipRunes(label, replaceQuoteMax),
		plural(plan.count, "line", "lines"), plural(len(plan.files), "file", "files"))
	wasPinned := m.pinned
	m.confirmPlan(a, "Apply recipe", lead, plan, skipped, func(app *App) {
		// The receipt now lists what changed. A pinned list would sit
		// under it showing edits already made, so its work is done.
		if wasPinned && app.findAllPin == m {
			app.dropFindAllPin()
		}
	})
}
