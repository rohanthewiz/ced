// =============================================================================
// File: internal/format/sqlwrap.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// sqlwrap.go wraps the long lines of ced's in-process SQL formatter
// (sqlfmt.go). The layout writer streams — it decides each token's place
// as it goes and never looks back — so wrapping is a MEASURE-THEN-BREAK
// loop around it rather than a feature inside it:
//
//	┌────────────┐  text + per-token geometry  ┌──────────────┐
//	│ layout run │ ──────────────────────────▶ │ plan (below) │
//	└────────────┘                             └──────┬───────┘
//	      ▲        breaks before tokens /             │ nothing new
//	      └─────── groups to explode (accumulated) ◀──┘ → done
//
// Each run records where every token landed (line, start and end column
// in terminal cells, frame depth). The planner reads that geometry,
// decides the over-long lines (each gets a run of breaks or one exploded
// group), and the layout runs again with the decisions applied. Decisions
// only accumulate, so the loop ends when a run leaves nothing new to
// decide (or after sqlWrapPasses). A file with no long line takes one
// run, the common case; real SQL with long lines settles in two or three.
//
// # The width: a fixed 80
//
// The budget is 80 terminal cells, with no knob. Deriving it from the
// file (its longest line) was rejected because it does not survive the
// formatter's own output. The layout changes the longest line, so the
// second run would wrap to a different width than the first, and Format
// would keep moving lines it had just placed. A fixed budget is a fixed
// point. Tabs count to the editor's tab stop (sqlTabStop); wide runes
// count as two.
//
// # What one long line gets
//
// A line is decided left to right from its first overflow, the first
// token whose end crosses the budget. Each step settles one overflow and
// looks no further right than the overflow and the group holding it (see
// "Why every decision looks left"):
//
//  1. Break before the latest candidate (below) at or before the overflow
//     that SETTLES it: afterwards the overflow fits, and so does the
//     outermost group on the line holding it (rescuing a group's first
//     item only for the group to be exploded next run reads worse:
//     `sum(x)` / `OVER (…` against `sum(x) OVER (` / items / `)`). A
//     keyword phrase is preferred to a later comma. The fill then goes on
//     from the break, so a long DDL line is filled in one run.
//  2. Otherwise, at the line's first overflow, explode the outermost paren
//     group holding it: one item per line at its top-level commas, the `)`
//     back at the opener's line depth. A group qualifies only if it has a
//     top-level comma or its content is at least half the budget, so
//     `(id)` never stands on lines of its own. When the group is on a
//     continuation the fill made, the line is left there: the next run
//     sees the continuation as a line of its own and explodes it from
//     where it really starts.
//  3. Otherwise any break that moves something left (the latest candidate
//     before the overflow, else the first one after it) and on with the
//     fill. A line no break can settle is still broken in one run, not
//     one break per run.
//
// Rule 1 on a constraint, rule 2 on an IN list:
//
//	ALTER TABLE ONLY public.orders ADD CONSTRAINT orders_customer_id_fkey
//	    FOREIGN KEY (customer_id) REFERENCES public.customers (id)
//	    ON DELETE CASCADE;
//
//	WHERE
//	    status IN (
//	        'pending',
//	        'processing',
//	        …
//	    )
//
// A line that offers nothing (one long string, one long name) is left
// long. Nothing here ever breaks inside a token.
//
// # Candidates
//
// A candidate is a token a line may start with. It must sit at the line's
// outermost depth (never inside a group the line also opens), be placed
// by the ordinary SQL layout (PL/pgSQL block words, which sqlbody.go
// places itself, never are), and follow either a comma at that depth or
// an operand. Keywords only count after an operand, so `FOREIGN KEY`
// breaks before FOREIGN, never between FOREIGN and KEY. Words that bind to
// the operand before them (sqlWrapWeak: ASC, IS, IN, LIKE, BETWEEN's AND,
// `WITH TIME ZONE` …) are never candidates. A break there would read like
// a new clause.
//
// The continuation indent is one level below the line it came from, and
// a continuation's own continuation stays at that depth (a hanging
// indent, never a staircase). In a statement that keeps its author's line
// breaks (DDL, PL/pgSQL statements), it is the statement's own
// continuation depth instead, exactly where the next Format will put the
// same break as an author break.
//
// # Why every decision looks left
//
// Idempotence: Format's second run must leave the first run's output as
// it is (FuzzFormatSQL checks it at every width from 8 up). In a DDL
// statement the breaks wrapping inserted are, to the second run, the
// AUTHOR's breaks, which that layout keeps, so the second run sees the
// line already cut where the first run cut it. A decision that looked
// past such a cut ("the rest of the line still won't fit, so explode this
// group instead") could see a different line and decide differently. A
// decision that looks only at the line up to the overflow it settles,
// plus the group holding that overflow, sees the same thing in both runs.
// An inline group's content is never cut by an author break. In query
// layout author breaks are ignored anyway, so every run re-plans from
// the same flat line.
//
// Lines are also decided in order within a statement (see plan). A line
// inside a multi-line frame waits until the line that opens the frame is
// final, since a later break there would move the frame's lines out from
// under a decision already made.
//
// # The contract still holds
//
// Wrapping moves only whitespace between tokens: a break replaces the
// single space before a token. Candidates are keywords or the item after
// a comma, so a break never falls between two string literals, where a
// newline would JOIN them. The re-lex check in formatSQL (sameSQLTokens)
// runs on the wrapped output like any other.

package format

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// sqlWrapWidth is the line budget, in terminal cells. See the file
// comment for why it is fixed.
const sqlWrapWidth = 80

// sqlWrapPasses caps the layout runs. A run decides every long line it
// can, so real SQL needs a run per level of exploded-group nesting (and
// per line waiting on the one above it, see plan), plus one to see that
// nothing is left: two or three (TestRunSQLLayout_RunsStayFew). The cap
// only bounds pathological input.
const sqlWrapPasses = 16

// sqlTabStop is the tab width columns are counted in: the editor's own
// (editor.TabStop), so "fits in 80" means fits in ced's 80 columns.
const sqlTabStop = 4

// sqlWrap is the wrap state shared by a layout's runs: what the planner
// has decided so far, and caches that hold across runs.
type sqlWrap struct {
	width     int
	unitCells int // terminal cells per indent level

	// brk maps a token index to the indent level of the line a break
	// before it starts. Planned on one run, applied by code() on the next.
	brk map[int]int
	// explode marks `(` tokens whose inline group is laid out one item
	// per line (frameWrap).
	explode map[int]bool
	// bodies caches laid-out routine bodies by token index. A body is laid
	// out at its statement's depth, which wrapping never changes, so
	// reformatting it on every run would only repeat work.
	bodies map[int]string
	// runs counts the layout runs so far (a test budgets it).
	runs int
}

// newSQLWrap starts the wrap state for a layout indenting by unit and
// wrapping to width cells.
func newSQLWrap(unit string, width int) *sqlWrap {
	return &sqlWrap{
		width:     width,
		unitCells: sqlCells(unit, 0),
		brk:       map[int]int{},
		explode:   map[int]bool{},
		bodies:    map[int]string{},
	}
}

// sqlGeo is where one token landed in a layout run.
type sqlGeo struct {
	set bool
	// line, col is where the token starts (0-based output line, column in
	// cells). endLine, endCol is just past its last character, so a token
	// with a newline inside (a dollar body, a multi-line string or
	// comment) ends on a later line.
	line, col       int
	endLine, endCol int
	// firstEnd is where the token's first line ends: endCol for a
	// one-line token. A multi-line token's first line is what it adds to
	// the line it starts on (a body's `AS $$`).
	firstEnd int
	// lineIndent is the indent level of the line the token starts on.
	lineIndent int
	// depth is the layout's frame-stack height when the token was
	// written. A `)` is written after its frame is popped and a `(` before
	// its frame is pushed, so both sit at the depth around the group.
	depth int
	// breakable: placed by the ordinary SQL layout (code), so a planned
	// break before it is applied. PL/pgSQL block words are not.
	breakable bool
	// wrapIndent is the indent level a break before the token would start
	// its line at (see "Candidates" in the file comment).
	wrapIndent int
	// inline: a `(` that opened an inline (never-broken) group, which the
	// planner may explode.
	inline bool
	// opens: a `(` or CASE that opened a frame laid out over lines of its
	// own (a subquery, a column list, an exploded group, a broken CASE).
	// That frame's lines indent from the line it opened on.
	opens bool
	// stmt numbers the statement the token belongs to.
	stmt int
}

// runSQLLayout lays out toks to a fixed point of the wrap planner and
// returns the last run (for the caller's PL/pgSQL sanity checks) with its
// text. layoutSQL and formatRoutineBody both go through it, so a routine
// body wraps by the same rules as the file around it.
func runSQLLayout(toks []sqlToken, match []int, unit string, upper bool, base int, pl bool, width int) (*sqlLayout, string) {
	wr := newSQLWrap(unit, width)
	for pass := 1; ; pass++ {
		l := newSQLLayout(toks, match, unit, upper, base, pl)
		l.wrap = wr
		out := l.run()
		wr.runs = pass
		// A PL/pgSQL body the block layout could not follow is kept
		// verbatim by the caller, so wrapping it further is wasted work.
		if pass >= sqlWrapPasses || l.plBad || !wr.plan(l) {
			return l, out
		}
	}
}

// plan reads one run's geometry and records new decisions for the next,
// reporting whether there were any.
//
// A statement's lines are decided in order, and a line is decided only
// once the lines above it are final. A frame laid out over lines of its
// own (a broken CASE, a subquery, a column list) indents from the line it
// opened on. A break before its opener moves every line of the frame, and
// so may a later decision on the rest of that line: the tail left on an
// exploded group's closing line is decided on the next run. A line inside
// the frame decided before that would be planned on columns that no
// longer exist, a level off, and Format's next run (which sees the line
// above already final) would decide it differently. So once a line takes
// a new decision at or before such an opener, the rest of its statement
// waits for the next run. Lines with nothing to move (most of them: the
// columns of one CREATE TABLE, the items of one list) are still decided
// together. Statements never share frames.
func (wr *sqlWrap) plan(l *sqlLayout) bool {
	changed := false
	waiting := -1 // the statement whose later lines wait for the next run
	for from := 0; from < len(l.toks); {
		if !l.geo[from].set {
			from++
			continue
		}
		// The tokens STARTING on this output line. A multi-line token
		// can only be the last of them; whatever follows it starts on
		// the line it ends on.
		to := from + 1
		for to < len(l.toks) && (!l.geo[to].set || l.geo[to].line == l.geo[from].line) {
			to++
		}
		if l.geo[from].stmt != waiting {
			if at := wr.planLine(l, from, to); at >= 0 {
				changed = true
				for j := at; j < to; j++ {
					if l.geo[j].opens {
						waiting = l.geo[to-1].stmt
						break
					}
				}
			}
		}
		from = to
	}
	return changed
}

// planLine decides the first overflow of the output line holding tokens
// [from, to), following the rules in the file comment. It returns the
// first token a new decision moves (a break's token, an exploded group's
// `(`), or -1 when it recorded nothing new.
func (wr *sqlWrap) planLine(l *sqlLayout, from, to int) int {
	toks, geo := l.toks, l.geo
	// Code is measured to the end of its first line (a multi-line token
	// adds only that to this line, and it moves with a break before it).
	// Comments are never moved for their own length, and a psql meta
	// command or COPY data cannot be.
	measured := func(k int) bool {
		return geo[k].set && sqlWrapMeasured(toks[k].kind)
	}

	over, depth := false, -1
	for k := from; k < to; k++ {
		if !geo[k].set || !sqlWrapMeasured(toks[k].kind) {
			continue
		}
		if depth < 0 || geo[k].depth < depth {
			depth = geo[k].depth
		}
		if geo[k].firstEnd > wr.width {
			over = true
		}
	}
	if !over {
		return -1
	}
	cands := wr.candidates(l, from, to, depth)
	// at is the first token a new decision moves. Decisions on a line go
	// left to right, so it is the first one recorded.
	at := -1
	note := func(k int, isNew bool) {
		if isNew && at < 0 {
			at = k
		}
	}

	// shift is how far the tokens from start on have moved left (negative)
	// by the breaks planned so far on this line. A break replaces the one
	// space before a token with a newline and an indent, so every token
	// after it moves by the same amount: nothing else about their spacing
	// depends on the column.
	shift, start, first := 0, from, true
	for {
		ov := -1
		for k := start; k < to; k++ {
			if measured(k) && geo[k].firstEnd+shift > wr.width {
				ov = k
				break
			}
		}
		if ov < 0 {
			return at
		}
		// The latest candidate at or before the overflow: the break that
		// moves it furthest left while keeping the most on the line above.
		// For rule 1 a keyword phrase beats a later comma (`… public` /
		// `TO a, b` reads better than `… TO a,` / `b`), so the latest
		// settling keyword is looked for first.
		c, ckw := -1, -1
		for _, k := range cands {
			if k > start && k <= ov {
				c = k
				if sqlWrapKeywordCand(toks, k) && wr.settles(l, start, to, ov, wr.shiftAt(geo[k])) {
					ckw = k
				}
			}
		}
		// next continues the fill with a break before k: every token from
		// k on moves by k's shift.
		next := func(k int) {
			note(k, wr.addBreak(k, geo[k].wrapIndent))
			shift, start, first = wr.shiftAt(geo[k]), k, false
		}
		// Rule 1. Tokens end left to right, so every token from the break
		// to ov fits too, and the next overflow (if any) is further along.
		if ckw >= 0 {
			next(ckw)
			continue
		}
		if c >= 0 && wr.settles(l, start, to, ov, wr.shiftAt(geo[c])) {
			next(c)
			continue
		}
		// Rule 2.
		if g := wr.groupAt(l, start, to, ov, shift); g >= 0 {
			if first {
				note(g, wr.addExplode(g))
				return at
			}
			// A continuation whose overflow is a group's to explode: the
			// next run sees the continuation as a line of its own and
			// explodes it there, from where the line really starts.
			return at
		}
		// Rule 3: any break that moves something left, and on with the
		// fill. A whole line is broken in one run even when no piece
		// fits, so a hopeless line costs one run, not one per break.
		if c >= 0 && wr.shiftAt(geo[c]) < shift {
			next(c)
			continue
		}
		k := -1
		for _, j := range cands {
			if j > ov && wr.shiftAt(geo[j]) < shift {
				k = j
				break
			}
		}
		if k < 0 {
			return at
		}
		next(k)
	}
}

// settles reports whether moving the overflow token ov by ns cells (a
// rule-1 break before it) settles it: ov fits, and so does the outermost
// group on the line holding it. Without the second half a break would
// rescue the first item of a long group only for the group to need
// exploding on the next run anyway. `sum(x)` / `OVER (…` is worse than
// `sum(x) OVER (` / items / `)`. The group's extent is part of the line
// up to its first overflow in the sense that matters: it is inline, so no
// author break inside it is ever kept.
func (wr *sqlWrap) settles(l *sqlLayout, from, to, ov, ns int) bool {
	if l.geo[ov].firstEnd+ns > wr.width {
		return false
	}
	for o := from; o < ov; o++ {
		t := l.toks[o]
		if t.kind != sqlPunct || t.text != "(" {
			continue
		}
		if c := l.match[o]; c >= ov && c < to {
			// The first opener holding ov is the outermost one.
			return l.geo[c].endCol+ns <= wr.width
		}
	}
	return true
}

// shiftAt is how far a break before the token at g moves it and what
// follows it: its new column (the break's indent) minus its current one.
func (wr *sqlWrap) shiftAt(g sqlGeo) int {
	return g.wrapIndent*wr.unitCells - g.col
}

// addBreak records a break before token k at indent level d, reporting
// whether it is new. Only new decisions keep the loop running.
func (wr *sqlWrap) addBreak(k, d int) bool {
	if _, ok := wr.brk[k]; ok {
		return false
	}
	wr.brk[k] = d
	return true
}

// addExplode records that the group opened at k is laid out one item per
// line, reporting whether that is new.
func (wr *sqlWrap) addExplode(k int) bool {
	if wr.explode[k] {
		return false
	}
	wr.explode[k] = true
	return true
}

// candidates lists, in order, the tokens on the line [from, to) that a
// wrapped line may start with (see "Candidates" in the file comment).
// depth is the line's outermost frame depth.
func (wr *sqlWrap) candidates(l *sqlLayout, from, to, depth int) []int {
	toks, geo := l.toks, l.geo
	var out []int
	between := false // a BETWEEN at this depth still waits for its AND
	for k := from + 1; k < to; k++ {
		t, g := toks[k], geo[k]
		if !g.set || !sqlWrapMeasured(t.kind) || g.depth != depth {
			continue
		}
		up := ""
		if t.kind == sqlWord {
			up = strings.ToUpper(t.text)
		}
		kw := t.kind == sqlWord && l.isKeyword(k)

		// A comment right before the token would end up alone on its own
		// line, and the next run would read it as an own-line comment.
		ok := g.breakable && !sqlIsComment(toks[k-1].kind)
		if ok {
			p := sqlPrevSig(toks, k)
			switch {
			case p < from:
				// The line's first code token (after a leading comment).
				ok = false
			case toks[p].kind == sqlPunct && toks[p].text == ",":
				ok = geo[p].depth == depth
			case kw:
				ok = sqlEndsOperand(l, p) && !sqlWrapWeak(toks, k, up, between)
			default:
				ok = false
			}
		}
		if ok {
			out = append(out, k)
		}
		if kw {
			switch up {
			case "BETWEEN":
				between = true
			case "AND":
				between = false
			}
		}
	}
	return out
}

// groupAt returns the `(` of the outermost group on the line [from, to)
// worth exploding that holds the overflow token ov, or -1. Holding
// includes ov being the group's own `)`. The group must be an inline one
// that opens AND closes on this line (one with a multi-line token or a
// forced break inside is not flat, so its width is not known), and its
// `(` must itself fit (at the line's current shift), or exploding it
// leaves the line still too long.
func (wr *sqlWrap) groupAt(l *sqlLayout, from, to, ov, shift int) int {
	for o := from; o < ov; o++ {
		t := l.toks[o]
		if t.kind != sqlPunct || t.text != "(" || !l.geo[o].inline {
			continue
		}
		c := l.match[o]
		if c < ov || c >= to || l.geo[o].endCol+shift > wr.width {
			continue
		}
		if wr.worthExploding(l, o, c) {
			return o
		}
	}
	return -1
}

// worthExploding reports whether the group (o … c) earns lines of its
// own: it holds a list (a comma at its top level, before any ORDER BY /
// PARTITION BY, whose commas belong to that clause), or its content is
// at least half the budget. A short single item (`(id)`, `numeric(10)`)
// would only be spread over three lines.
func (wr *sqlWrap) worthExploding(l *sqlLayout, o, c int) bool {
	toks := l.toks
	brackets := 0
	for k := o + 1; k < c; k++ {
		t := toks[k]
		switch {
		case t.kind == sqlPunct && t.text == "(" && l.match[k] > k:
			k = l.match[k]
		case t.kind == sqlPunct && t.text == "[":
			brackets++
		case t.kind == sqlPunct && t.text == "]":
			brackets--
		case t.kind == sqlPunct && t.text == "," && brackets == 0:
			return true
		case sqlOpensByList(toks, k):
			k = c
		}
	}
	return l.geo[c].col-l.geo[o].endCol >= wr.width/2
}

// sqlWrapKeywordCand reports whether candidate k is a keyword phrase's
// start rather than the item after a comma (candidates are one or the
// other; see candidates).
func sqlWrapKeywordCand(toks []sqlToken, k int) bool {
	p := sqlPrevSig(toks, k)
	return !(p >= 0 && toks[p].kind == sqlPunct && toks[p].text == ",")
}

// sqlOpensByList reports whether toks[k] begins an ORDER BY / PARTITION
// BY inside a group (`string_agg(a, ', ' ORDER BY b, c)`, `OVER
// (PARTITION BY a, b …)`). The commas after it separate that clause's
// items, not the group's.
func sqlOpensByList(toks []sqlToken, k int) bool {
	t := toks[k]
	if t.kind != sqlWord || !(strings.EqualFold(t.text, "ORDER") || strings.EqualFold(t.text, "PARTITION")) {
		return false
	}
	n := sqlNextSig(toks, k)
	return n >= 0 && toks[n].kind == sqlWord && strings.EqualFold(toks[n].text, "BY")
}

// sqlWrapWeakWords bind to the operand before them: a line starting with
// one reads as a new clause when it is the middle of a predicate or a
// modifier (`created_at` / `DESC`, `status` / `IN (…)`). END is here
// because an inline CASE's END closes what is on the line before it.
var sqlWrapWeakWords = setOf("ASC", "DESC", "NULLS", "IS", "ISNULL", "NOTNULL", "IN",
	"LIKE", "ILIKE", "SIMILAR", "BETWEEN", "OVERLAPS", "COLLATE", "ESCAPE", "END",
	"PRECEDING", "FOLLOWING", "ROW")

// sqlWrapWeak reports whether keyword k (upper-cased up) must not start a
// wrapped line: a weak word, BETWEEN's AND, NOT before a predicate word
// (`NOT IN`, `NOT LIKE` — NOT before NULL or a constraint is a fine
// break), or the WITH of `timestamp WITH TIME ZONE`.
func sqlWrapWeak(toks []sqlToken, k int, up string, between bool) bool {
	if sqlWrapWeakWords[up] || (up == "AND" && between) {
		return true
	}
	n := sqlNextSig(toks, k)
	if n < 0 || toks[n].kind != sqlWord {
		return false
	}
	next := strings.ToUpper(toks[n].text)
	switch up {
	case "NOT":
		return next == "IN" || next == "LIKE" || next == "ILIKE" || next == "SIMILAR" || next == "BETWEEN"
	case "WITH":
		return next == "TIME" || next == "LOCAL"
	}
	return false
}

// sqlEndsOperand reports whether toks[p] ends an operand, so a keyword
// after it starts a new phrase: a name, a literal, a closing bracket, or
// a keyword that is itself a value (NULL, TRUE, CURRENT_DATE, END …).
// After any other keyword the next one continues a phrase (`FOREIGN KEY`,
// `ON DELETE`), and after an operator or `(` nothing breaks at all.
func sqlEndsOperand(l *sqlLayout, p int) bool {
	t := l.toks[p]
	switch t.kind {
	case sqlQuotedIdent, sqlString, sqlDollar, sqlNumber, sqlParam, sqlPsqlVar:
		return true
	case sqlPunct:
		return t.text == ")" || t.text == "]"
	case sqlWord:
		return !l.isKeyword(p) || sqlValueWords[strings.ToUpper(t.text)]
	}
	return false
}

// sqlWrapMeasured reports whether a token of kind k is code the wrap
// planner measures and may move: not a comment, a psql meta command or
// COPY data.
func sqlWrapMeasured(k sqlTokKind) bool {
	return !sqlIsComment(k) && k != sqlMeta && k != sqlCopyData
}

// sqlIsComment reports whether k is a comment kind.
func sqlIsComment(k sqlTokKind) bool {
	return k == sqlLineComment || k == sqlBlockComment
}

// sqlCells returns the column after writing s from column col: tabs
// advance to the next sqlTabStop, wide runes take two cells, combining
// marks none, and a control character one (ced paints C0, DEL and C1
// controls as one-cell stand-ins). ASCII, nearly all of SQL, takes the
// fast path.
func sqlCells(s string, col int) int {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 0x80:
			return sqlCellsWide(s[i:], col)
		case c == '\t':
			col += sqlTabStop - col%sqlTabStop
		default:
			col++
		}
	}
	return col
}

// sqlCellsWide is sqlCells past the first non-ASCII byte, measuring by
// grapheme cluster so an emoji sequence or an accented letter counts as
// the terminal draws it.
func sqlCellsWide(s string, col int) int {
	state := -1
	for len(s) > 0 {
		var cluster string
		var width int
		cluster, s, width, state = uniseg.FirstGraphemeClusterInString(s, state)
		switch r, _ := utf8.DecodeRuneInString(cluster); {
		case cluster == "\t":
			col += sqlTabStop - col%sqlTabStop
		case width == 0 && unicode.IsControl(r):
			// uniseg gives controls no width; the editor gives them one.
			col++
		default:
			col += width
		}
	}
	return col
}
