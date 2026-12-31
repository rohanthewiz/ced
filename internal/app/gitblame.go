// =============================================================================
// File: internal/app/gitblame.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-13
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// gitblame.go is the blame layer: who last touched each line, in a
// column beside the code, and a click that takes you to the commit
// that did it.
//
// It is built on the annotation primitive added to the decoration layer
// for it (editor/decoration.go's AnnotationSource), because blame is
// the first overlay whose content is TEXT the file does not contain —
// a Span can only restyle the user's own characters and a GutterMark is
// one cell wide. The layer supplies the column; this file supplies what
// goes in it and what a click on it means.
//
// Five decisions carry the design:
//
//  1. **It blames the BUFFER, not the file on disk.** `git blame
//     --contents -` takes the text on stdin, so the annotations line up
//     with what is on screen even with unsaved edits, and lines the
//     user just typed come back as "Uncommitted" instead of silently
//     wearing the blame of whatever used to be at that line number.
//     Blaming the saved file would misattribute every line below an
//     unsaved insertion — annotations that are confidently wrong, which
//     is worse than none.
//
//  2. **The column width is a property of the FILE, not the window.**
//     It is measured once per result, from every line, and stays put
//     while you scroll. A width that tracked the visible rows would
//     slide the code sideways as it scrolled, which is unreadable in a
//     way no amount of correctness makes up for.
//
//  3. **A run of lines from one commit is annotated once.** Blame's
//     value is in its boundaries — where the authorship CHANGES — and
//     repeating "a3f2c1 rohan 3d" down forty lines buries them. The
//     whole run still answers a click: the column belongs to the line,
//     not to the text drawn on it.
//
//  4. **Staleness is a debounce, like everything else that watches
//     typing.** EditRev (autosave's signature) says the buffer moved;
//     a settle timer re-blames when it stops. The previous answer stays
//     on screen meanwhile — blanking the column between keystrokes
//     would be a flicker the user cannot switch off.
//
//  5. **A slow blame is blamed what-you-see first.** A first blame (no
//     column yet, or only a half-loaded one) always starts the
//     whole-file pass; if that has not answered within blameWindowDelay
//     — or at once, past blameWindowAbove lines — a second pass runs
//     `-L` over the screens around the viewport. The window lands in a
//     fraction of the time and the rest of the file fills in when the
//     full pass does (seconds, on a file with deep history). While the
//     full pass runs, scrolling to lines no window has asked for asks
//     ANOTHER window there (one in flight at a time), merged into the
//     column. Lines still waiting show "…" rather than nothing, so the
//     half-loaded column never reads as lines without an author.
//
//     request (seq n) ─► full pass ──────────────────────────► full wins
//     │
//     └─ 300ms, full still out ─► window @ viewport ─► partial
//     ▲                  │
//     viewport on un-asked lines ───┘◄── lands ────────┘
//     (merged, same seq)
//
// Two looks (userconfig "blamestyle", ≡ Git "Blame style" row), and
// decision 3 only binds the compact one:
//
//	compact                     bands (default)
//	│ 1 │ a3f2c1 rohan  3d │    │ 1 │▒10/21/25 Rohan ▒│   ← orange band
//	│ 2 │                  │    │ 2 │▒ 8/9/26  Ada   ▒│   ← blue band
//	│ 3 │                  │    │ 3 │▒ 8/9/26  Ada   ▒│
//	│ 4 │ 9c01d2 ada   8mo │    │ 4 │▒ 9/23/26 Rohan ▒│   ← magenta band
//
// Bands draw the boundary in COLOR instead of in blank space, which
// frees every row to say who and when — the IDE blame look. Each commit
// gets a hue from a fixed wheel (hash-keyed, so it survives re-blames),
// and two adjacent runs are never allowed the same hue, because the
// boundary is the thing the color is FOR. The hues are blended over the
// theme's own background so they sit in any theme, dark or light.
//
// The click is the other half of the feature and it goes through the
// git log panel: reveal the commit there and its `git show` — metadata,
// stat and patch — is already the panel's detail pane. A blamed commit
// is routinely older than the 400 the panel loads, which is what the
// log filter's `#` mode exists for (gitlogfilter.go).
package app

import (
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rohanthewiz/ced/internal/child"
	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/theme"
	"github.com/rohanthewiz/ced/internal/userconfig"
)

// blameSettle is the pause after typing that re-blames the buffer.
// Deliberately much longer than the syntax settle (150ms) and the
// completion debounce: this is a fork of git that reads the whole
// history of one file, and the annotations it produces are ambient
// context nobody is waiting on.
const blameSettle = 900 * time.Millisecond

// blameWindowAbove is the buffer length (lines) past which a FRESH blame
// — nothing for the file on screen yet — asks its window pass at ONCE,
// beside the whole-file pass, instead of waiting blameWindowDelay to see
// whether the full pass is quick. The window answers in a fraction of the
// time, so the column appears at once and fills in for the pages the user
// cannot see yet when the full pass lands.
//
// Length is only the fast path; the delay is the real gate. Measured
// 2026-11-13: ced's 6,274-line app.go blames whole in 0.17s (a 45-line
// window: 0.12s); duckdb's 32,182-line gram.cpp takes 3.4s whole and
// 0.14s for a mid-file window (1.85s for lines 1–45, whose history is
// longest). History depth drives the cost more than length does, so a
// short file with deep history is caught by the delay — but a file this
// long is slow often enough that waiting first only costs the wait.
const blameWindowAbove = 5000

// blameWindowDelay is how long a fresh blame's full pass gets to answer
// alone before a window pass is asked beside it (N-143). Cost follows
// history, which nothing knows before forking; the full pass's own
// silence is the measurement. Short enough that the column still feels
// prompt on a slow file, long enough that the common quick blame (0.1–
// 0.2s) never pays a second fork. A var so tests can collapse it.
var blameWindowDelay = 300 * time.Millisecond

// blamePendingText marks a line a two-pass blame has not answered yet:
// shown on the first row of each unanswered run, so a half-loaded column
// reads as "coming" rather than as lines with no authorship.
const blamePendingText = "…"

// uncommittedHash is what git blame reports for a line that is not in
// any commit yet — the all-zero object id.
const uncommittedHash = "0000000000000000000000000000000000000000"

// blameAuthorMax caps the author slot. Long enough for the given names
// a team recognizes, short enough that the column stays a margin note
// rather than a second document. The full name is in the flash a click
// produces, so nothing is unreachable — only unrepeated.
const blameAuthorMax = 10

// blameLine is one line's authorship. Hash is the full object id (every
// git verb wants it); Short is what the column shows.
type blameLine struct {
	Hash    string
	Short   string
	Author  string // given name (+ surname initial when shared), for the column
	Full    string // the author name as git spells it, for the flash
	Age     string // "3d", "8mo", "now"
	Date    string // "9/23/26" — the bands style's absolute date
	Summary string // the commit subject
}

// committed reports whether this line belongs to a commit yet. An
// uncommitted line has no diff to reveal, which is the one refusal the
// click path has to make.
func (b blameLine) committed() bool { return b.Hash != "" && b.Hash != uncommittedHash }

// fileBlame is one file's finished blame: a line per buffer line, the
// column width they need, and the buffer revision they describe.
type fileBlame struct {
	lines []blameLine
	width int
	rev   int // the tab's EditRev when the blame was asked for.

	// The bands style's own geometry, measured alongside the compact one
	// so a style switch is a repaint and never a fork of git. bands is a
	// hue index per line (-1 = no band), computed over the whole file for
	// the same reason width is: a hue that depended on the window would
	// recolor a commit as it scrolled past the top.
	bandWidth int
	bandDateW int
	bands     []int

	// partial marks the WINDOW pass of a two-pass blame (decision 5):
	// only the lines around the viewport(s) asked so far are answered,
	// the rest are zero-value entries that at() reports as unknown. Every
	// width above is measured over the answered lines alone, so the
	// column may widen as later windows merge in and once more when the
	// full pass replaces this — the one exception to "the width is a
	// property of the file", traded for a column that appears in a tenth
	// of a second instead of several.
	partial bool

	// seq is the request generation this answer was born under, stamped
	// by handleGitBlame on install. Only windows of the SAME seq merge:
	// each describes one exact snapshot of the buffer, and splicing lines
	// from two snapshots would put one revision's authors on another's
	// line numbers.
	seq int
}

// newFileBlame wraps parsed lines with everything both styles measure
// over the whole file — the one constructor, so no caller can build a
// blame that knows one style's width but not the other's.
func newFileBlame(lines []blameLine) *fileBlame {
	return &fileBlame{
		lines:     lines,
		width:     blameColumnWidth(lines),
		bandWidth: blameBandColumnWidth(lines),
		bandDateW: blameBandDateWidth(lines),
		bands:     assignBlameBands(lines),
	}
}

// at returns the blame for a 0-based buffer line, ok=false for a line
// git said nothing about: past the end of its answer (the buffer has
// grown since), or outside the range a windowed pass asked for. The
// parser leaves those as zero-value entries (empty Hash) — an uncommitted
// line still has the all-zero hash — so "no hash" means "no answer", and
// no caller can mistake a line not yet blamed for one not yet committed.
func (fb *fileBlame) at(line int) (blameLine, bool) {
	if fb == nil || line < 0 || line >= len(fb.lines) || fb.lines[line].Hash == "" {
		return blameLine{}, false
	}
	return fb.lines[line], true
}

// pendingAt reports whether line is one a partial blame has not answered
// yet but the full pass will: inside the buffer (n lines), outside the
// window. Always false for a full blame — there, an unanswered line is
// one git will never answer (the buffer grew past it).
func (fb *fileBlame) pendingAt(line, n int) bool {
	if fb == nil || !fb.partial || line < 0 || line >= n {
		return false
	}
	_, ok := fb.at(line)
	return !ok
}

// -----------------------------------------------------------------------------
// Parsing
// -----------------------------------------------------------------------------

// parseBlamePorcelain decodes `git blame --porcelain` into one entry per
// final-file line.
//
// The format is a header line ("<hash> <origLine> <finalLine> [<count>]")
// followed by key/value lines and then the source line prefixed with a
// TAB. The commit's details appear only the FIRST time that commit is
// seen, so the parser carries a hash→details map and fills later groups
// from it — which is also why this is `--porcelain` and not
// `--line-porcelain`: on a file whose history is a handful of commits,
// the repeating form is several times the output for the same answer.
//
// now is passed in rather than read from the clock so the relative ages
// are testable; every caller passes time.Now().
func parseBlamePorcelain(out []byte, now time.Time) []blameLine {
	type commit struct {
		author  string
		when    time.Time
		summary string
	}
	commits := map[string]*commit{}
	var lines []blameLine
	var cur *commit
	curHash := ""
	curLine := 0

	set := func(line int, b blameLine) {
		if line < 1 {
			return
		}
		for len(lines) < line {
			lines = append(lines, blameLine{})
		}
		lines[line-1] = b
	}

	for _, raw := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(raw, "\t") {
			// The source line itself: the current group's details apply
			// to it, and the next one is the line after.
			if cur != nil {
				b := blameLine{
					Hash:    curHash,
					Short:   shortHash(curHash),
					Author:  blameGivenName(cur.author),
					Full:    cur.author,
					Age:     relativeAge(cur.when, now),
					Date:    blameDate(cur.when),
					Summary: cur.summary,
				}
				// Who a not-yet-committed line belongs to is decided by
				// the HASH, never by the name git puts on it: the name
				// depends on how it was asked. Plain `git blame` says
				// "Not Committed Yet"; with `--contents` it says
				// "External file (--contents)", which is the mechanism
				// leaking into the margin — the user did not hand git a
				// file, they typed a line.
				if !b.committed() {
					// The date goes too: with --contents git stamps the
					// line with the moment it was ASKED, which reads as
					// a commit date for a commit that doesn't exist.
					b.Author, b.Full, b.Summary, b.Date = "you", "you", "not committed yet", ""
				}
				set(curLine, b)
			}
			curLine++
			continue
		}
		if isBlameHeader(raw) {
			fields := strings.Fields(raw)
			curHash = fields[0]
			curLine, _ = strconv.Atoi(fields[2])
			if commits[curHash] == nil {
				commits[curHash] = &commit{}
			}
			cur = commits[curHash]
			continue
		}
		if cur == nil {
			continue
		}
		// Detail lines. Only the three the column and the flash use are
		// read; the rest (author-mail, committer-*, previous, filename,
		// boundary) are skipped rather than stored.
		switch {
		case strings.HasPrefix(raw, "author "):
			cur.author = strings.TrimPrefix(raw, "author ")
		case strings.HasPrefix(raw, "author-time "):
			if secs, err := strconv.ParseInt(strings.TrimPrefix(raw, "author-time "), 10, 64); err == nil {
				cur.when = time.Unix(secs, 0)
			}
		case strings.HasPrefix(raw, "summary "):
			cur.summary = strings.TrimPrefix(raw, "summary ")
		}
	}
	disambiguateBlameAuthors(lines)
	return lines
}

// isBlameHeader recognizes the group header — 40 hex digits followed by
// at least two numbers. Checked by shape rather than by "not a known
// key", because a commit summary is arbitrary text and the parser must
// never mistake one for a new group.
func isBlameHeader(line string) bool {
	fields := strings.Fields(line)
	if len(fields) < 3 || len(fields[0]) != 40 {
		return false
	}
	for _, r := range fields[0] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	_, err1 := strconv.Atoi(fields[1])
	_, err2 := strconv.Atoi(fields[2])
	return err1 == nil && err2 == nil
}

// shortHash abbreviates to git's customary seven, and answers "" for
// the uncommitted id — the column shows a dash there instead of seven
// zeros pretending to be a commit anyone could look up.
func shortHash(hash string) string {
	if hash == "" || hash == uncommittedHash {
		return ""
	}
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// blameGivenName trims an author to what the column can hold: the first
// word of the name, elided if even that is too long. "Rohan Allison" is
// "Rohan". It is the label for an author whose given name is theirs
// alone in the file; disambiguateBlameAuthors re-labels the ones that
// share it.
func blameGivenName(author string) string {
	author = strings.TrimSpace(author)
	if author == "" {
		return ""
	}
	if i := strings.IndexByte(author, ' '); i > 0 {
		author = author[:i]
	}
	return elide(author, blameAuthorMax)
}

// disambiguateBlameAuthors re-labels the authors whose column label
// (their given name) collides with a DIFFERENT author's in the same
// file, adding as much of the surname as tells them apart: "Rohan
// Allison" and "Rohan Baker" become "Rohan A." and "Rohan B.".
//
// Why this rather than a surname-first column or a setting: a given
// name is what a team calls itself, and it is unambiguous in most files
// — so it stays the label, and the extra letters appear exactly where
// the plain given name would have been a lie by omission. No knob, and
// nothing to configure on the day a second Rohan joins.
//
// The scope is the WHOLE FILE, for decision 2's reason: labels that
// depended on which lines were visible would re-letter an author as they
// scrolled, and the column width (measured after this runs) would drift
// with them. Uncommitted lines ("you") are never part of a collision.
//
// Two authors git spells identically are one name as far as this can
// tell — there is nothing in the text to split them by — and stay alike.
func disambiguateBlameAuthors(lines []blameLine) {
	// label → the distinct full names wearing it, in first-seen order so
	// the result never depends on map iteration.
	byLabel := map[string][]string{}
	var order []string
	seen := map[string]bool{}
	for _, b := range lines {
		if !b.committed() || seen[b.Full] {
			continue
		}
		seen[b.Full] = true
		if byLabel[b.Author] == nil {
			order = append(order, b.Author)
		}
		byLabel[b.Author] = append(byLabel[b.Author], b.Full)
	}
	relabel := map[string]string{} // full name → its new label
	for _, label := range order {
		fulls := byLabel[label]
		if len(fulls) < 2 {
			continue
		}
		for full, l := range blameSurnamedLabels(fulls) {
			relabel[full] = l
		}
	}
	if len(relabel) == 0 {
		return
	}
	for i := range lines {
		if !lines[i].committed() {
			continue
		}
		if l, ok := relabel[lines[i].Full]; ok {
			lines[i].Author = l
		}
	}
}

// blameSurnamedLabels labels a group of authors who share a given name,
// growing the surname prefix one letter at a time until every label in
// the group is distinct (or no longer prefix could help):
//
//	Rohan Allison, Rohan Baker   → "Rohan A.",  "Rohan B."
//	Rohan Allison, Rohan Adams   → "Rohan Al.", "Rohan Ad."
//	Rohan, Rohan Allison         → "Rohan",     "Rohan A."
//	Ada Ng, Ada Nguyen           → "Ada Ng",    "Ada Ngu."
//
// A surname shown whole drops the dot — the dot says "abbreviated".
// Every label fits blameAuthorMax: the given name is what gets elided to
// make room, because the surname letters are the part doing the work.
// The prefix stops growing once the given name would be squeezed below
// two cells ("R…"), so a pathological pair ends up alike rather than
// unreadable.
func blameSurnamedLabels(fulls []string) map[string]string {
	longest := 0
	for _, full := range fulls {
		if n := len([]rune(blameSurname(full))); n > longest {
			longest = n
		}
	}
	var out map[string]string
	for k := 1; ; k++ {
		out = make(map[string]string, len(fulls))
		count := map[string]int{}
		for _, full := range fulls {
			l := blameSurnamedLabel(full, k)
			out[full] = l
			// Compared without the abbreviation dot: "Ada Ng" and "Ada
			// Ng." are different strings but read as the same person.
			count[strings.TrimSuffix(l, ".")]++
		}
		unique := true
		for _, n := range count {
			if n > 1 {
				unique = false
				break
			}
		}
		// The next round's suffix is at most k+3 cells (space, k+1
		// letters, dot); stop before that would squeeze the given name
		// under two.
		if unique || k >= longest || blameAuthorMax-(k+3) < 2 {
			return out
		}
	}
}

// blameSurnamedLabel is one author's label with the first k letters of
// their surname: the given name, a space, the letters, and a dot unless
// the whole surname fit. A one-word name has no surname and keeps its
// plain label.
func blameSurnamedLabel(full string, k int) string {
	sn := []rune(blameSurname(full))
	if len(sn) == 0 {
		return blameGivenName(full)
	}
	take := k
	if take > len(sn) {
		take = len(sn)
	}
	suffix := " " + string(sn[:take])
	if take < len(sn) {
		suffix += "."
	}
	budget := blameAuthorMax - runeLen(suffix)
	if budget < 2 {
		budget = 2
	}
	given := strings.Fields(full)[0]
	return elide(given, budget) + suffix
}

// blameSurname is the LAST word of a multi-word name ("Rohan Allison" →
// "Allison"), or "" for a one-word one. Last rather than second so a
// middle name never stands in for the family name.
func blameSurname(full string) string {
	f := strings.Fields(full)
	if len(f) < 2 {
		return ""
	}
	return f[len(f)-1]
}

// relativeAge is a compact "how long ago": the column has room for a
// number and a unit, not for "3 days ago". Deliberately coarse — the
// question blame answers is "is this line ancient or did it land this
// week", and a reader who needs the date clicks through to the commit.
func relativeAge(when, now time.Time) string {
	if when.IsZero() {
		return ""
	}
	d := now.Sub(when)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	case d < 31*24*time.Hour:
		return strconv.Itoa(int(d.Hours()/24)) + "d"
	case d < 365*24*time.Hour:
		return strconv.Itoa(int(d.Hours()/24/30)) + "mo"
	default:
		return strconv.Itoa(int(d.Hours()/24/365)) + "y"
	}
}

// blameDate is the bands style's absolute date, month/day/two-digit
// year without zero padding ("9/23/26") — the IDE format, and the
// narrowest spelling that still pins a line to a release. Local time,
// because "what day was this" is asked in the reader's calendar.
func blameDate(when time.Time) string {
	if when.IsZero() {
		return ""
	}
	return when.Local().Format("1/2/06")
}

// blameColumnWidth measures the column one file's annotations need:
// the widest of each part, assembled the way blameText assembles them.
// Measured over EVERY line rather than the visible ones so the column
// never changes width under a scroll.
func blameColumnWidth(lines []blameLine) int {
	if len(lines) == 0 {
		return 0
	}
	hashW, authorW, ageW := 0, 0, 0
	for _, b := range lines {
		if b.Hash == "" {
			continue
		}
		hashW = max(hashW, runeLen(blameHashSlot(b)))
		authorW = max(authorW, runeLen(b.Author))
		ageW = max(ageW, runeLen(b.Age))
	}
	if hashW == 0 && authorW == 0 {
		return 0
	}
	// hash + " " + author + " " + age + one trailing pad, so the column
	// never touches the mark cell beside it.
	return hashW + 1 + authorW + 1 + ageW + 1
}

// blameHashSlot is the hash as the column shows it — a dash for a line
// that has never been committed, which reads as "nothing to look up"
// rather than as an object id.
func blameHashSlot(b blameLine) string {
	if !b.committed() {
		return "—"
	}
	return b.Short
}

// blameText renders one annotation into a width-cell column:
//
//	a3f2c1 rohan   3d
//
// The age is right-aligned against the column's end so the units line
// up down the page and the eye can read the ages as a single sorted
// list, which is how a blame column is actually scanned.
func blameText(b blameLine, width int) string {
	if width <= 0 || b.Hash == "" {
		return ""
	}
	head := blameHashSlot(b) + " " + b.Author
	// -1 for the trailing pad column blameColumnWidth reserved.
	body := width - 1
	if runeLen(head)+1+runeLen(b.Age) > body {
		return elide(head, body)
	}
	pad := body - runeLen(head) - runeLen(b.Age)
	return head + strings.Repeat(" ", pad) + b.Age
}

// blameBandDateSlot is the date as the bands column shows it — a dash
// for a line with no commit, the same "nothing to look up" signal the
// compact column's hash slot gives.
func blameBandDateSlot(b blameLine) string {
	if !b.committed() || b.Date == "" {
		return "—"
	}
	return b.Date
}

// blameBandColumnWidth measures the bands column over the whole file:
// a leading pad, the widest date, a gap, the widest author, and a
// trailing pad. The pads are band, not text — they are what makes the
// color read as a strip rather than as highlighted words.
func blameBandColumnWidth(lines []blameLine) int {
	dateW, authorW := 0, 0
	for _, b := range lines {
		if b.Hash == "" {
			continue
		}
		dateW = max(dateW, runeLen(blameBandDateSlot(b)))
		authorW = max(authorW, runeLen(b.Author))
	}
	if dateW == 0 && authorW == 0 {
		return 0
	}
	return 1 + dateW + 1 + authorW + 1
}

// blameBandText renders one bands-style row. The date is left-aligned
// in a slot dateW wide (the file's widest date), so the authors form one
// straight column down the page:
//
//	10/21/25 Rohan
//	8/9/26   Ada
//
// The result is the TEXT only; the band behind it (and the trailing
// pad) is the renderer's fill, so the string may be shorter than width.
func blameBandText(b blameLine, dateW, width int) string {
	if width <= 0 || b.Hash == "" {
		return ""
	}
	date := blameBandDateSlot(b)
	if pad := dateW - runeLen(date); pad > 0 {
		date += strings.Repeat(" ", pad)
	}
	// -1 keeps the trailing pad cell as band, never as ink.
	return elide(" "+date+" "+b.Author, width-1)
}

// blameBandDateWidth is the widest date slot in the file — the one
// number blameBandText needs that a single line can't know.
func blameBandDateWidth(lines []blameLine) int {
	w := 0
	for _, b := range lines {
		if b.Hash != "" {
			w = max(w, runeLen(blameBandDateSlot(b)))
		}
	}
	return w
}

// blameBandHues is the band color wheel. Fixed hues rather than theme
// keys: the bands only need to be DIFFERENT from one another and from
// the background, and six named-by-hue colors guarantee that where a
// theme's syntax colors (two of which are often near-identical) would
// not. Ordered so neighbours on the wheel are far apart in hue, since a
// collision bump moves a run to the next entry.
var blameBandHues = []tcell.Color{
	tcell.NewRGBColor(0xe0, 0x91, 0x3a), // orange
	tcell.NewRGBColor(0x4d, 0x8f, 0xe0), // blue
	tcell.NewRGBColor(0xc0, 0x50, 0x9f), // magenta
	tcell.NewRGBColor(0x4f, 0xb0, 0x6a), // green
	tcell.NewRGBColor(0x8a, 0x6e, 0xe0), // violet
	tcell.NewRGBColor(0x3a, 0xa9, 0xb0), // teal
}

// assignBlameBands gives each line a hue index, -1 for lines with no
// band (uncommitted, or beyond git's answer).
//
// The index is keyed by the commit HASH so a re-blame after typing
// keeps every commit's color — assigning by order of appearance would
// recolor half the file whenever a new run appeared above it. A hash
// alone can put two adjacent runs on one hue, which would erase the
// boundary the color exists to draw, so a run that lands on its
// predecessor's hue steps to the next one. Only the PREVIOUS run is
// checked: the next run checks against this one when it is reached.
func assignBlameBands(lines []blameLine) []int {
	bands := make([]int, len(lines))
	prevHash, prevBand := "", -1
	for i, b := range lines {
		if !b.committed() {
			bands[i] = -1
			prevHash, prevBand = "", -1
			continue
		}
		if b.Hash == prevHash {
			bands[i] = prevBand // same run, same band.
			continue
		}
		h := fnv.New32a()
		_, _ = h.Write([]byte(b.Hash))
		band := int(h.Sum32() % uint32(len(blameBandHues)))
		if band == prevBand {
			band = (band + 1) % len(blameBandHues)
		}
		bands[i] = band
		prevHash, prevBand = b.Hash, band
	}
	return bands
}

// blameBandColor is hue number idx blended over the theme background:
// about a quarter of the hue on a dark theme, a little more on a light
// one, where the same fraction over near-white washes out. Enough that
// adjacent bands are unmistakably different, little enough that the
// theme's Text color stays readable on every one of them.
func blameBandColor(th theme.Theme, idx int) tcell.Color {
	if idx < 0 || idx >= len(blameBandHues) {
		return tcell.ColorDefault
	}
	br, bg, bb := th.BG.RGB()
	if br < 0 {
		br, bg, bb = 0, 0, 0 // a non-RGB background: blend over black.
	}
	alpha := 0.24
	if (0.2126*float64(br)+0.7152*float64(bg)+0.0722*float64(bb))/255 >= 0.5 {
		alpha = 0.32
	}
	hr, hg, hb := blameBandHues[idx].RGB()
	mix := func(bgc, hue int32) int32 {
		return int32(float64(bgc)*(1-alpha) + float64(hue)*alpha + 0.5)
	}
	return tcell.NewRGBColor(mix(br, hr), mix(bg, hg), mix(bb, hb))
}

// blameBandFG is the text color for one band: the theme's Text when it
// reads well there, otherwise Text pushed toward white (dark theme) or
// black (light theme) just far enough to reach a readable 4.5:1. Most
// themes never take the second branch; Solarized does, because its own
// Text sits barely above 4.5:1 on its background and any tint drops it
// under. A band nobody can read is the one way this feature can fail
// quietly, so the fix is computed rather than tuned per theme.
func blameBandFG(th theme.Theme, band tcell.Color) tcell.Color {
	return liftToContrast(th.Text, band)
}

// liftToContrast returns fg when it reads at 4.5:1 on bg, otherwise fg
// pushed toward white (dark bg) or black (light bg) in tenth steps just
// far enough to get there. The hue survives the push — a green stays a
// paler (or deeper) green — so a colour that MEANS something (the
// conflict labels' side colours) keeps its meaning while becoming
// legible. A colour with no RGB form comes back unchanged.
//
// The arithmetic lives in theme (contrast.go) so the editor package's
// markdown preview can use the same lift; this keeps app's short name
// and its fixed 4.5:1 target.
func liftToContrast(fg, bg tcell.Color) tcell.Color {
	return theme.LiftToContrast(fg, bg, theme.MinTextContrast)
}

// relLuminance is the WCAG relative luminance of an RGB color, 0..1.
// Non-RGB colors (palette indexes) count as black: blame only ever asks
// about colors it blended itself or a theme's hex-defined ones.
func relLuminance(c tcell.Color) float64 {
	return theme.RelLuminance(c)
}

// contrastRatio is the WCAG contrast ratio between two colors, 1..21.
func contrastRatio(a, b tcell.Color) float64 {
	return theme.ContrastRatio(a, b)
}

// -----------------------------------------------------------------------------
// Loading — goroutine side
// -----------------------------------------------------------------------------

// loadFileBlame runs git blame over contents and decodes it. Nil means
// "no answer" — not a repo, no git, a file with no history, a path git
// has never heard of — and the column simply doesn't appear, the
// best-effort rule every git read here follows.
//
// `--contents -` is what makes the annotations describe the BUFFER: git
// diffs the supplied text against the file's history, so unsaved lines
// come back under the all-zero hash instead of shifting everything
// below them onto the wrong commits.
func loadFileBlame(rootDir, path, contents string, now time.Time) *fileBlame {
	return loadFileBlameRange(rootDir, path, contents, now, 0, 0)
}

// loadFileBlameRange is loadFileBlame limited to lines lo..hi (1-based,
// inclusive — git's `-L` spelling) when lo > 0: the window pass of a
// two-pass blame. git stops walking history once every line in the range
// is attributed, which is where the time goes on a long file. The result
// is marked partial; the porcelain carries FINAL line numbers, so the
// parser already puts each answer at its own line and leaves the rest
// empty.
func loadFileBlameRange(rootDir, path, contents string, now time.Time, lo, hi int) *fileBlame {
	if rootDir == "" || path == "" {
		return nil
	}
	args := []string{"-C", rootDir, "blame", "--porcelain", "--contents", "-"}
	if lo > 0 {
		args = append(args, "-L", strconv.Itoa(lo)+","+strconv.Itoa(hi))
	}
	ctx, cancel := gitReadCtx()
	defer cancel()
	cmd := child.Git(ctx, nil, true, append(args, "--", path)...)
	cmd.Stdin = strings.NewReader(contents)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	lines := parseBlamePorcelain(out, now)
	if len(lines) == 0 {
		return nil
	}
	fb := newFileBlame(lines)
	fb.partial = lo > 0
	return fb
}

// gitBlameEvent carries one finished blame back to the main loop,
// stamped with the request sequence it was born under. partial marks the
// window pass of a two-pass request; both passes share one seq.
type gitBlameEvent struct {
	when    time.Time
	path    string
	seq     int
	blame   *fileBlame
	partial bool
}

// When satisfies the tcell.Event interface.
func (e *gitBlameEvent) When() time.Time { return e.when }

// requestFileBlame blames tab's buffer on a goroutine and posts the
// result. The buffer text is snapshotted HERE, on the main loop —
// reading it from the goroutine would be a data race against the next
// keystroke, and the iron rule is that background work never touches
// tab state.
// Callers gate on blameOn where the request is AMBIENT (a tab opening,
// a save); the one deliberate caller — "Blame this line…" on a file
// nobody has blamed — does not, which is why the check is not in here.
//
// A request with no full answer on screen (nothing yet, or a half-loaded
// window) also opens a WINDOW job under the same seq (decision 5): the
// whole-file pass runs at once, and windows around the viewport join it
// when it turns out to be slow — after blameWindowDelay, or immediately
// for a file past blameWindowAbove lines. Each window runs on its own
// goroutine so the full pass is never queued behind one.
//
//	request ──seq n──┬─► git blame (whole)  ──► full ────┐
//	                 └─► job ─(delay)─► git blame -L ──► partial ─┤
//	                                                     ▼
//	                                   handleGitBlame: full always wins;
//	                                   windows of seq n merge; a window
//	                                   after its full is dropped
//
// A re-blame over a FULL answer (typing settled, a save) asks the whole
// file only: the previous answer stays on screen meanwhile, so there is
// no empty column for a window to fill.
func (a *App) requestFileBlame(t *editor.Tab) {
	if t == nil || t.Path == "" || t.IsImage() || a.screen == nil {
		return
	}
	if a.blameSeq == nil {
		a.blameSeq = map[string]int{}
	}
	a.blameSeq[t.Path]++
	seq := a.blameSeq[t.Path]
	// Noted here, so that whoever asks first (a tab opening, the toggle) is
	// not followed by blameAfterEvent asking the same again in the same pass.
	if a.blameAsks == nil {
		a.blameAsks = map[string]blameAsk{}
	}
	a.blameAsks[t.Path] = blameAsk{rev: t.EditRev}
	contents := blameContents(t)
	path := t.Path
	// Whatever window job the previous seq had is over: its snapshot is
	// not this one, so nothing it asks could merge with what this seq
	// answers.
	a.dropBlameWindow(path)
	// A file the window would cover whole gets no job: its window is the
	// full pass again, and a timer per tiny file would be a wake-up for
	// nothing.
	_, _, windowable := a.blameWindow(t)
	if fb := a.fileBlames[path]; windowable && (fb == nil || fb.partial) {
		job := &blameWindowJob{
			path: path, seq: seq, rev: t.EditRev, contents: contents,
			lines: blameGitLineCount(t), born: time.Now(),
		}
		if a.blameWins == nil {
			a.blameWins = map[string]*blameWindowJob{}
		}
		a.blameWins[path] = job
		if t.Buffer.LineCount() > blameWindowAbove {
			// Long enough that the full pass is slow more often than
			// not: skip the wait and ask the window beside it now.
			job.started = true
			a.launchBlameWindow(t, job)
		} else {
			a.armBlameWindowTimer(job)
		}
	}
	go runBlamePass(a.screen, a.rootDir, path, contents, t.EditRev, seq, 0, 0)
}

// runBlamePass is one `git blame` of a snapshot — the whole file (lo 0)
// or lines lo..hi — posted back as a gitBlameEvent under seq. Always run
// as a goroutine, so it carries the guard itself; a named function (not a
// closure) because both the full pass and every window launch it.
func runBlamePass(scr tcell.Screen, root, path, contents string, rev, seq, lo, hi int) {
	defer crash.Recover()
	fb := loadFileBlameRange(root, path, contents, time.Now(), lo, hi)
	if fb != nil {
		fb.rev = rev
	}
	postResult(scr, &gitBlameEvent{when: time.Now(), path: path, seq: seq, blame: fb, partial: lo > 0})
}

// blameWindowJob is the window side of one request (decision 5): the
// snapshot every window of that seq must blame — a window cut from the
// LIVE buffer after a keystroke would number its lines differently from
// the full pass it is merged beside — and which line ranges have been
// asked, so a viewport is asked about once.
//
// Lives in App.blameWins from the request until its full pass lands, a
// newer request for the path supersedes it, or blame is switched off.
// Main loop only.
type blameWindowJob struct {
	path     string
	seq      int
	rev      int
	contents string
	lines    int       // git's line count of contents (blameGitLineCount)
	born     time.Time // when the full pass started — the delay runs from here
	started  bool      // the delay has passed (or was skipped): windows may run
	inFlight bool      // one window at a time, so a fast scroll is not a fork per event
	dead     bool      // a window failed: git will not answer this seq's windows
	asked    [][2]int  // 1-based inclusive ranges already asked
	timer    *time.Timer
}

// covers reports whether every line in lo..hi (1-based inclusive) is
// inside a range already asked. The list stays a handful of entries —
// one per window a scroll needed — so a scan per line is cheaper than
// keeping it merged.
func (j *blameWindowJob) covers(lo, hi int) bool {
	for line := lo; line <= hi; line++ {
		in := false
		for _, r := range j.asked {
			if line >= r[0] && line <= r[1] {
				in = true
				break
			}
		}
		if !in {
			return false
		}
	}
	return true
}

// blameWindowDueEvent is the delay elapsing for a job: "the full pass is
// slow, ask a window". A WAKE-UP, not an answer — blameWindowFollow also
// starts a job whose delay has passed on any later event, so a dropped
// one only postpones the window to the next keystroke or scroll, which
// is why it keeps plain PostEvent.
type blameWindowDueEvent struct {
	when time.Time
}

// When satisfies the tcell.Event interface.
func (e *blameWindowDueEvent) When() time.Time { return e.when }

// armBlameWindowTimer schedules job's wake-up after blameWindowDelay.
func (a *App) armBlameWindowTimer(job *blameWindowJob) {
	scr := a.screen
	if scr == nil {
		return
	}
	job.timer = time.AfterFunc(blameWindowDelay, func() {
		// Goroutine territory: post, never mutate.
		_ = scr.PostEvent(&blameWindowDueEvent{when: time.Now()})
	})
}

// dropBlameWindow ends path's window job, if any: its timer stopped and
// its snapshot released (a whole copy of the buffer).
func (a *App) dropBlameWindow(path string) {
	if job := a.blameWins[path]; job != nil {
		if job.timer != nil {
			job.timer.Stop()
		}
		delete(a.blameWins, path)
	}
}

// dropAllBlameWindows ends every window job — blame switched off.
func (a *App) dropAllBlameWindows() {
	for path := range a.blameWins {
		a.dropBlameWindow(path)
	}
}

// launchBlameWindow asks one window around t's viewport for job, unless
// one is already out, the job is dead, or every line on screen has been
// asked already. The range is clamped to the job's SNAPSHOT, not the
// live buffer: `-L` past the snapshot's end is refused by git.
func (a *App) launchBlameWindow(t *editor.Tab, job *blameWindowJob) {
	if job.inFlight || job.dead || !job.started {
		return
	}
	_, _, _, viewH := a.editorRect()
	viewH = max(viewH, 1)
	// The lines actually on screen, 1-based. Overscroll past the end
	// leaves nothing to ask about.
	vlo, vhi := t.ScrollY+1, min(t.ScrollY+viewH, job.lines)
	if vlo > vhi || job.covers(vlo, vhi) {
		return
	}
	lo, hi, ok := blameWindowRange(t.ScrollY, viewH, job.lines)
	if !ok {
		return // the window would be the whole file: the full pass IS it.
	}
	job.asked = append(job.asked, [2]int{lo, hi})
	job.inFlight = true
	go runBlamePass(a.screen, a.rootDir, job.path, job.contents, job.rev, job.seq, lo, hi)
}

// blameWindowFollow runs in blameAfterEvent: it is what turns a job's
// delay into a first window, and a scroll onto un-asked lines into the
// next one, for every viewport on the screen. Two of them can be on one
// file (panes.go) and then share its job, which has one window out at a
// time: the pane being worked in asks first.
func (a *App) blameWindowFollow() {
	a.eachPane(func(bool) { a.blameWindowFollowTab(a.activeTabPtr()) })
}

// blameWindowFollowTab is blameWindowFollow for one viewport. A job whose
// seq was superseded or whose full pass has landed is dropped here too, so
// a finished request never wakes this again.
func (a *App) blameWindowFollowTab(t *editor.Tab) {
	if t == nil || t.Path == "" {
		return
	}
	job := a.blameWins[t.Path]
	if job == nil {
		return
	}
	if job.seq != a.blameSeq[t.Path] || a.blameLanded[t.Path] == job.seq {
		a.dropBlameWindow(t.Path)
		return
	}
	if !job.started {
		// Time-based rather than "the timer fired", so a dropped wake-up
		// costs nothing worse than waiting for the next event.
		if time.Since(job.born) < blameWindowDelay {
			return
		}
		job.started = true
	}
	a.launchBlameWindow(t, job)
}

// blameWindow is the range a window pass asks for, 1-based inclusive,
// around t's viewport over its live buffer — ok=false when that range
// would be the whole file (see blameWindowRange).
func (a *App) blameWindow(t *editor.Tab) (lo, hi int, ok bool) {
	_, _, _, viewH := a.editorRect()
	return blameWindowRange(t.ScrollY, max(viewH, 1), blameGitLineCount(t))
}

// blameWindowRange is one screen above the viewport, the viewport, one
// screen below — so a page or two of scrolling stays annotated while the
// full pass runs — clamped to git's n lines. ok=false when that is the
// whole file: such a window is the full pass again, a second fork for no
// earlier answer.
//
// scrollY is a LINE index even under soft wrap, and a wrapped screen
// shows fewer lines than it has rows, so scrollY + viewH over-covers the
// viewport rather than missing any of it.
func blameWindowRange(scrollY, viewH, n int) (lo, hi int, ok bool) {
	lo = max(scrollY-viewH, 0) + 1
	hi = min(scrollY+2*viewH, n)
	if lo > hi || (lo == 1 && hi == n) {
		return 0, 0, false
	}
	return lo, hi, true
}

// blameGitLineCount is t's buffer length as git counts it: by line
// terminators, so a buffer ending in "\n" — which splits into a trailing
// "" — has one line fewer than the buffer, and a range reaching that ""
// is refused ("file has only N lines").
func blameGitLineCount(t *editor.Tab) int {
	n := t.Buffer.LineCount()
	if n > 0 && t.Buffer.Lines[n-1] == "" {
		n--
	}
	return n
}

// blameContents is the buffer as `git blame --contents -` must see it:
// in the FILE's encoding. git compares these lines to history byte for
// byte, and a Windows-1252 file's é is E9 there, not C3 A9 — sent as
// UTF-8, every non-ASCII line would read "not committed". Lossy is right
// for git's eyes only: a line holding a character the encoding can't
// write is new text anyway (editor.EncodeLossy).
func blameContents(t *editor.Tab) string {
	return string(editor.EncodeLossy(t.Encoding, t.Buffer.String()))
}

// handleGitBlame installs a finished blame. Results are dropped when a
// newer request for the same path is already out: with `--contents`
// every answer describes one exact revision of the buffer, so a slow
// early one landing last would annotate today's lines with yesterday's
// authorship — the one failure mode this feature must not have.
//
// The two passes of a windowed request share a seq, so seq alone cannot
// order them: the FULL pass always wins, and blameLanded records that it
// has, so a window pass arriving after its own full answer is dropped
// rather than shrinking the column back to a few screens. A window that
// failed (nil) is ignored — the full pass decides whether there is blame
// — and ends the job's windows (git would refuse the next one too).
//
// A window landing over an earlier window of the SAME seq is merged into
// it (mergeBlameWindows): the user scrolled, a second window was asked,
// and the first one's lines are still right. A window over an older
// seq's partial replaces it instead — two snapshots never mix.
func (a *App) handleGitBlame(e *gitBlameEvent) {
	if a.blameSeq[e.path] != e.seq {
		return
	}
	if e.partial {
		if job := a.blameWins[e.path]; job != nil && job.seq == e.seq {
			job.inFlight = false
			job.dead = job.dead || e.blame == nil
		}
	}
	if e.partial && (e.blame == nil || a.blameLanded[e.path] == e.seq) {
		return
	}
	if a.fileBlames == nil {
		a.fileBlames = map[string]*fileBlame{}
	}
	if !e.partial {
		if a.blameLanded == nil {
			a.blameLanded = map[string]int{}
		}
		a.blameLanded[e.path] = e.seq
		// The full answer is what every window was standing in for.
		a.dropBlameWindow(e.path)
	}
	if e.blame == nil {
		delete(a.fileBlames, e.path)
		a.blamePending = nil
		return
	}
	if cur := a.fileBlames[e.path]; e.partial && cur != nil && cur.partial && cur.seq == e.seq {
		e.blame = mergeBlameWindows(cur, e.blame)
	}
	e.blame.seq = e.seq
	a.fileBlames[e.path] = e.blame
	// A question asked before there was an answer: "Blame this line…" on
	// a file nobody had blamed yet parked the line here rather than
	// making the user press the row twice, once to load and once to ask.
	// A window pass answers it only if the line is inside the window;
	// otherwise the question waits for the full pass, which always
	// settles it (an answer, or nothing to say).
	if p := a.blamePending; p != nil && p.path == e.path {
		b, ok := e.blame.at(p.line)
		if ok || !e.partial {
			a.blamePending = nil
		}
		if ok {
			a.revealBlameCommit(b)
		}
	}
}

// mergeBlameWindows splices two windows of one snapshot into one partial
// blame: every line either answered, the newer answer on overlap (the
// same snapshot, so the two agree anyway). Both the column geometry and
// the author labels are re-derived over the union — a label lettered
// against one window alone ("Ada" where the file also has an "Ada Ng")
// would re-letter as the second window arrived, and a width measured on
// half the answers would cut the other half's names.
func mergeBlameWindows(old, win *fileBlame) *fileBlame {
	lines := make([]blameLine, max(len(old.lines), len(win.lines)))
	copy(lines, old.lines)
	for i, b := range win.lines {
		if b.Hash != "" {
			lines[i] = b
		}
	}
	// Back to given names first: disambiguation only ever grows a label,
	// so it must start from the bare names to see the union's collisions.
	for i := range lines {
		if lines[i].committed() {
			lines[i].Author = blameGivenName(lines[i].Full)
		}
	}
	disambiguateBlameAuthors(lines)
	fb := newFileBlame(lines)
	fb.partial = true
	fb.rev = win.rev
	return fb
}

// blamePendingReveal is a "tell me about this line once you know" — the
// deliberate blame request's parked question. One at a time: the user
// asked about a line, and an older ask is answered by the newer one.
type blamePendingReveal struct {
	path string
	line int
}

// -----------------------------------------------------------------------------
// Staleness — the settle timer
// -----------------------------------------------------------------------------

// blameTickEvent is the settle timer firing: "the buffer has been still
// for blameSettle, re-blame it". An event rather than a direct call
// because the timer runs off the main loop.
type blameTickEvent struct {
	when time.Time
}

// When satisfies the tcell.Event interface.
func (e *blameTickEvent) When() time.Time { return e.when }

// blameAsk is what blameAfterEvent remembers about a file on the screen:
// the revision it last looked at, and whether the settle timer is out on
// that file's account.
type blameAsk struct {
	rev int
	due bool
}

// blameAfterEvent runs in the after-event slot beside autoSaveAfterEvent
// and re-arms the settle timer whenever the buffer of a file on the
// screen has moved away from the revision its annotations describe.
// EditRev is the same signature auto-save uses, for the same reason:
// every mutation path already bumps it, so this hooks none of them.
//
// On the SCREEN, not active: the column is drawn in both panes, and the
// file beside can change under the reader too (an agent writes it, a
// rename reaches it).
func (a *App) blameAfterEvent() {
	if !a.blameOn {
		a.stopBlameTimer()
		a.dropAllBlameWindows()
		a.blameAsks = nil
		return
	}
	// The window passes of a slow first blame (decision 5) — first,
	// whatever is decided per file below. A request this same pass makes
	// there waits its delay from now, so it can't start
	// a window here before its full pass has had the chance.
	a.blameWindowFollow()
	shown := a.tabsOnScreen()
	arm := false
	// Rebuilt from what is shown, so a file that left the screen is asked
	// about afresh when it is back.
	asks := make(map[string]blameAsk, len(shown))
	for _, t := range shown {
		if t.Path == "" {
			continue
		}
		fb := a.fileBlames[t.Path]
		ask, looked := a.blameAsks[t.Path]
		switch {
		case fb != nil && fb.rev == t.EditRev:
			continue // the column describes what is on screen
		case looked && ask.rev == t.EditRev:
			// Asked, or waiting for the timer. This is what keeps an event
			// from re-forking git while an answer is in flight.
		case fb == nil:
			// Nothing on screen for this file — a tab just opened or the
			// layer just came on. Ask NOW: a debounce here would mean an
			// empty column for a second every time the user changes tabs,
			// which reads as the feature being broken rather than busy.
			a.requestFileBlame(t)
			ask = blameAsk{rev: t.EditRev}
		default:
			ask = blameAsk{rev: t.EditRev, due: true}
			arm = true
		}
		asks[t.Path] = ask
	}
	a.blameAsks = asks
	if arm {
		a.armBlameTimer()
	}
}

// armBlameTimer (re)starts the settle debounce. Re-armed, never
// stacked, so a typing burst costs one blame.
func (a *App) armBlameTimer() {
	a.stopBlameTimer()
	scr := a.screen
	if scr == nil {
		return
	}
	a.blameTimer = time.AfterFunc(blameSettle, func() {
		// Goroutine territory: post, never mutate.
		_ = scr.PostEvent(&blameTickEvent{when: time.Now()})
	})
}

// stopBlameTimer cancels a pending settle, if any.
func (a *App) stopBlameTimer() {
	if a.blameTimer != nil {
		a.blameTimer.Stop()
		a.blameTimer = nil
	}
}

// handleBlameTick is the settle landing on the main loop: blame each file
// the timer was armed for, as it stands now. One that left the screen
// during the wait is off the list by then (blameAfterEvent) and is looked
// at again when it is back.
func (a *App) handleBlameTick() {
	a.blameTimer = nil
	if !a.blameOn {
		return
	}
	for _, t := range a.tabsOnScreen() {
		if a.blameAsks[t.Path].due {
			a.requestFileBlame(t) // which notes it as asked
		}
	}
}

// -----------------------------------------------------------------------------
// The toggle
// -----------------------------------------------------------------------------

// menuToggleBlame is the ≡ Git row / Esc-A entry point. Turning it on
// blames the file in front of you immediately — the annotations are the
// answer to the gesture, so waiting for a tick would make the toggle
// feel broken.
func (a *App) menuToggleBlame() {
	a.closeMenu()
	if !a.blameOn && !a.gitIsRepo {
		return
	}
	a.blameOn = !a.blameOn
	if !a.blameOn {
		a.stopBlameTimer()
		a.dropAllBlameWindows()
		// The results are dropped with the toggle rather than kept warm:
		// they are a revision of a buffer that will have moved on by the
		// time anyone asks again, and a stale column is worse than a
		// fork.
		a.fileBlames = nil
		return
	}
	a.requestFileBlame(a.activeTabPtr())
}

// blameToggleLabel reads as the action the row will perform, the
// convention every other toggle row in the menu follows.
func (a *App) blameToggleLabel() string {
	if a.blameOn {
		return "Hide blame"
	}
	return "Show blame"
}

// -----------------------------------------------------------------------------
// The decoration source
// -----------------------------------------------------------------------------

// gitBlameSource adapts App.fileBlames into the editor's annotation
// column. It holds the App pointer for the same reason gitDiffSource
// does: blame is app state keyed by path, and the decoration layer only
// knows tabs.
type gitBlameSource struct {
	app *App
}

// Decorations satisfies DecorationSource. Blame paints no spans and no
// gutter marks — it recolors nothing and claims no cell of the mark
// column, whose single slot is spoken for by git, plugins and the LSP.
func (gitBlameSource) Decorations(*editor.Tab, theme.Theme, int, int) ([]editor.Span, []editor.GutterMark) {
	return nil, nil
}

// Annotations is the column itself.
//
// Runs of lines from one commit are annotated only where the run
// STARTS ON SCREEN: at the boundary where authorship changes, or at the
// top row when the run began further up. Repeating the same seventeen
// characters down a function would bury the boundaries that are the
// whole point — but suppressing them against the FILE rather than the
// viewport is worse, and was the first thing this code did: scroll into
// the middle of a file written in one commit and the column is a
// eighteen-cell margin of nothing, on a screen where the answer is
// "all of this is that one commit". The top row is a heading, the rows
// below it are boundaries, and neither is ever blank for want of
// context that scrolled away.
func (s gitBlameSource) Annotations(t *editor.Tab, th theme.Theme, firstLine, lastLine int) (int, map[int]editor.LineAnnotation) {
	// blameOn is checked HERE and not only at load time, because a
	// deliberate "blame this line" loads the same data without asking
	// for the column — and a column that appeared in answer to a
	// question about one line would be the feature switching itself on.
	if !s.app.blameOn {
		return 0, nil
	}
	fb := s.app.fileBlames[t.Path]
	n := t.Buffer.LineCount()
	if s.app.blameBands {
		return blameBandAnnotations(fb, th, firstLine, lastLine, n)
	}
	if fb == nil || fb.width == 0 {
		return 0, nil
	}
	out := make(map[int]editor.LineAnnotation, lastLine-firstLine+1)
	for line := max(firstLine, 0); line <= lastLine; line++ {
		b, ok := fb.at(line)
		if !ok {
			blamePendingMark(out, fb, th, line, firstLine, n)
			continue
		}
		if line > firstLine {
			if prev, ok := fb.at(line - 1); ok && prev.Hash == b.Hash {
				continue // same commit as the line above — not a boundary.
			}
		}
		fg := th.Muted
		if !b.committed() {
			// Your own unsaved work, in the color the diff gutter already
			// uses for lines that exist nowhere else.
			fg = th.GitAdded
		}
		out[line] = editor.LineAnnotation{Text: blameText(b, fb.width), FG: fg}
	}
	return fb.width, out
}

// blameBandAnnotations is the bands style's column: EVERY line labelled
// with its date and author, on its commit's band. There is no run
// suppression here — the band color is what marks the boundary, so the
// blank rows compact needs to make boundaries visible would only hide
// who wrote the line the reader is looking at.
//
// n is the buffer's line count, for the pending marks of a partial blame.
func blameBandAnnotations(fb *fileBlame, th theme.Theme, firstLine, lastLine, n int) (int, map[int]editor.LineAnnotation) {
	if fb == nil || fb.bandWidth == 0 {
		return 0, nil
	}
	out := make(map[int]editor.LineAnnotation, lastLine-firstLine+1)
	for line := max(firstLine, 0); line <= lastLine; line++ {
		b, ok := fb.at(line)
		if !ok {
			blamePendingMark(out, fb, th, line, firstLine, n)
			continue
		}
		ann := editor.LineAnnotation{Text: blameBandText(b, fb.bandDateW, fb.bandWidth), FG: th.Text}
		if !b.committed() {
			// No band for work that is in no commit — the absence of
			// color is itself the answer — and the added green, the
			// same signal the compact style gives it.
			ann.FG = th.GitAdded
		} else if line < len(fb.bands) {
			ann.BG = blameBandColor(th, fb.bands[line])
			ann.FG = blameBandFG(th, ann.BG)
		}
		out[line] = ann
	}
	return fb.bandWidth, out
}

// blamePendingMark writes the "not answered yet" mark for line into out
// when a partial blame (the window pass) has not reached it: on the FIRST
// row of each unanswered run in view only, like compact's run labels — a
// column of ellipses down every off-window row would be louder than the
// answers. Muted and bandless in both styles: a mark of absence, not an
// annotation. Shared by both painters so the two looks agree on it.
func blamePendingMark(out map[int]editor.LineAnnotation, fb *fileBlame, th theme.Theme, line, firstLine, n int) {
	if !fb.pendingAt(line, n) {
		return
	}
	if line > max(firstLine, 0) && fb.pendingAt(line-1, n) {
		return // inside a run already marked above.
	}
	out[line] = editor.LineAnnotation{Text: " " + blamePendingText, FG: th.Muted}
}

// -----------------------------------------------------------------------------
// The style switch
// -----------------------------------------------------------------------------

// setBlameStyle installs the blame look and persists it. Both styles'
// geometry is already measured on every fileBlame, so this is a repaint
// — no git. Same silent-degradation contract as every other ≡ toggle:
// an unwritable config flashes and the session keeps the new look.
func (a *App) setBlameStyle(bands bool) {
	a.blameBands = bands
	style := userconfig.BlameStyleCompact
	msg := "Blame style: compact — hash, name and age once per commit"
	if bands {
		style = userconfig.BlameStyleBands
		msg = "Blame style: dated bands — date and author on a band per commit"
	}
	// The style is a preference, not the layer: switching it with the
	// column hidden does not show it (that would be the row answering a
	// question it wasn't asked), so the flash says where the column is.
	if !a.blameOn {
		msg += " (esc A shows it)"
	}
	a.flash(msg)
	if err := userconfig.SaveBlameStyle(userconfig.DefaultPath(), style); err != nil {
		a.flash("config: " + err.Error())
	}
}

// menuToggleBlameStyle is the ≡ Git row. No leader: the flat table is
// out of letters, and a look chosen once and kept does not need one.
func (a *App) menuToggleBlameStyle() {
	a.closeMenu()
	a.setBlameStyle(!a.blameBands)
}

// blameStyleToggleLabel names the style the row will switch TO, the
// convention every toggle row follows.
func (a *App) blameStyleToggleLabel() string {
	if a.blameBands {
		return "Blame style: compact"
	}
	return "Blame style: dated bands"
}

// -----------------------------------------------------------------------------
// The click
// -----------------------------------------------------------------------------

// blameColumnPress handles a press inside the annotation column,
// reporting whether it consumed the event. Consuming is the point: the
// column sits where a click used to mean "caret to column 0 of this
// line", and a gesture that both revealed a commit and moved the caret
// would be two answers to one question.
//
// A click anywhere in the column belongs to that LINE, including the
// rows of a run whose annotation is drawn further up. The column is
// about the line it sits beside; only the ink is shared.
func (a *App) blameColumnPress(x, y int) bool {
	if !a.blameOn {
		return false
	}
	t := a.activeTabPtr()
	// A markdown preview draws no blame column, though the tab still
	// reports one: without this check the press would be claimed over
	// rendered text, links included.
	if t == nil || t.IsImage() || t.IsMarkdownView() {
		return false
	}
	ex, ey, ew, eh := a.editorRect()
	start, end := t.AnnotationCols()
	if start == end {
		return false
	}
	lx, ly := x-ex, y-ey
	if lx < start || lx >= end || ly < 0 || ly >= eh {
		return false
	}
	// The screen row → line mapping goes through HitTest rather than
	// ScrollY+ly: under soft wrap a line can span several rows, and the
	// blank rows beside a wrapped continuation still belong to its line.
	pos, hit := t.HitTest(lx, ly, ew, eh)
	if !hit {
		return true // inside the column, below the buffer — still ours.
	}
	line := pos.Line
	b, ok := a.fileBlames[t.Path].at(line)
	if !ok || b.Hash == "" {
		return true // inside the column, nothing to reveal — still ours.
	}
	a.revealBlameCommit(b)
	return true
}

// revealBlameCommit opens the git log on the commit that wrote this
// line. The panel's detail pane is already `git show` — metadata, stat
// and patch — so "which commit did this, and what else did it change"
// is one click and no new surface.
func (a *App) revealBlameCommit(b blameLine) {
	if !b.committed() {
		a.flash("That line isn't committed yet")
		return
	}
	a.flash(b.Short + " " + b.Full + " — " + b.Summary)
	a.revealGitLogCommit(b.Hash)
}

// -----------------------------------------------------------------------------
// Menu / keyboard twins for the click
// -----------------------------------------------------------------------------

// hasBlameForCursor is the predicate for the row below: enabled only
// when the caret's line has a commit to show.
func (a *App) hasBlameForCursor() bool {
	b, ok := a.blameForCursor()
	return ok && b.committed()
}

// blameForCursor returns the blame of the caret's line.
func (a *App) blameForCursor() (blameLine, bool) {
	t := a.activeTabPtr()
	if t == nil {
		return blameLine{}, false
	}
	return a.fileBlames[t.Path].at(t.Cursor.Line)
}

// menuBlameCommit is the keyboard twin of clicking an annotation — the
// house rule that every mouse verb has one, and the only route to this
// commit in a terminal that eats clicks. It works with the column
// hidden: the question is about the caret's line either way, so
// switching blame on first would be the menu asking the user to do half
// the work.
func (a *App) menuBlameCommit() {
	a.closeMenu()
	t := a.activeTabPtr()
	if t == nil || t.Path == "" {
		return
	}
	b, ok := a.blameForCursor()
	if ok {
		a.revealBlameCommit(b)
		return
	}
	// A window pass is on screen and the caret's line is outside it: the
	// full pass is already running (a partial is only ever installed
	// while its full pass is out — the full answer replaces or deletes
	// it), so park the question for it. Asking again would bump the seq
	// and throw that pass away, restarting the slowest part of the wait.
	if fb := a.fileBlames[t.Path]; fb != nil && fb.partial {
		a.blamePending = &blamePendingReveal{path: t.Path, line: t.Cursor.Line}
		a.flash("Blaming " + t.DisplayName() + "…")
		return
	}
	// Nothing known about this file yet. Ask git, and park the question
	// so the answer arrives as the commit rather than as a column the
	// user never asked to see: this row is about ONE line, and turning
	// the whole layer on as a side effect would be the menu answering a
	// question of its own.
	if !a.gitIsRepo {
		return
	}
	a.blamePending = &blamePendingReveal{path: t.Path, line: t.Cursor.Line}
	a.requestFileBlame(t)
	a.flash("Blaming " + t.DisplayName() + "…")
}

// Compile-time check that the source really satisfies both halves of
// the decoration contract — the plain one and the annotation column.
var _ editor.AnnotationSource = gitBlameSource{}
