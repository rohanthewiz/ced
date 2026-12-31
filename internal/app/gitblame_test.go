// =============================================================================
// File: internal/app/gitblame_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-13
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Tests for the blame layer: the porcelain parser, the column's shape,
// the source that suppresses repeats, the click that reveals a commit,
// and the staleness rule that keeps a slow answer from annotating a
// buffer it never saw. The end-to-end case runs against a real
// repository, because the parser's whole job is to agree with git.

package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/theme"
)

// blamePorcelain is one `git blame --porcelain` transcript: two commits
// over four lines, with the FIRST commit's details given once and
// referenced again later — the shape the parser exists to handle.
const blamePorcelain = "" +
	"1111111111111111111111111111111111111111 1 1 2\n" +
	"author Rohan Allison\n" +
	"author-mail <rohan@example.com>\n" +
	"author-time 1000000000\n" +
	"author-tz +0000\n" +
	"summary the first commit\n" +
	"filename main.go\n" +
	"\tpackage main\n" +
	"1111111111111111111111111111111111111111 2 2\n" +
	"\t\n" +
	"2222222222222222222222222222222222222222 3 3 1\n" +
	"author Ada Lovelace\n" +
	"author-mail <ada@example.com>\n" +
	"author-time 1000086400\n" +
	"author-tz +0000\n" +
	"summary add the func\n" +
	"filename main.go\n" +
	"\tfunc main() {}\n" +
	// The repeat: no author/summary lines at all, only the hash.
	"1111111111111111111111111111111111111111 4 4 1\n" +
	"\t// trailing\n"

// blameNow is a fixed clock for the transcript above: one day after the
// second commit, so the ages are deterministic.
var blameNow = time.Unix(1000172800, 0)

// TestParseBlamePorcelain_RepeatedCommitsCarryTheirDetails is the
// parser's load-bearing property. `--porcelain` spells a commit's
// author and summary out ONCE and refers to it by hash forever after,
// so a parser that only reads the details it is handed would leave
// every later line of the file's oldest commit blank — which is most of
// a real file.
func TestParseBlamePorcelain_RepeatedCommitsCarryTheirDetails(t *testing.T) {
	lines := parseBlamePorcelain([]byte(blamePorcelain), blameNow)

	if len(lines) != 4 {
		t.Fatalf("parsed %d lines, want 4", len(lines))
	}
	if lines[0].Short != "1111111" || lines[0].Author != "Rohan" {
		t.Fatalf("line 1 = %+v", lines[0])
	}
	if lines[2].Author != "Ada" || lines[2].Summary != "add the func" {
		t.Fatalf("line 3 = %+v", lines[2])
	}
	// The line the test exists for: same commit as line 1, details never
	// repeated on the wire.
	if lines[3].Author != "Rohan" || lines[3].Summary != "the first commit" {
		t.Fatalf("repeated commit lost its details: %+v", lines[3])
	}
	if lines[3].Full != "Rohan Allison" {
		t.Fatalf("the full name is what a click reports, got %q", lines[3].Full)
	}
}

// TestParseBlamePorcelain_UncommittedLinesAreNotACommit pins the answer
// for text that exists only in the buffer. git reports the all-zero id;
// showing seven zeros as if they were a commit would invite a click
// that can only fail.
// The two names git gives an uncommitted line, depending only on HOW it
// was asked: plain blame calls it "Not Committed Yet", and blame with
// --contents (which is how this feature always asks) calls it "External
// file (--contents)". Neither belongs in the margin — the second is the
// mechanism leaking into the UI — so the hash decides, not the name.
func TestParseBlamePorcelain_UncommittedLinesAreNotACommit(t *testing.T) {
	for _, author := range []string{"Not Committed Yet", "External file (--contents)"} {
		wire := "" +
			uncommittedHash + " 1 1 1\n" +
			"author " + author + "\n" +
			"author-time 1000172700\n" +
			"summary Version of main.go from main.go\n" +
			"\tjust typed this\n"

		lines := parseBlamePorcelain([]byte(wire), blameNow)

		if len(lines) != 1 {
			t.Fatalf("%s: parsed %d lines, want 1", author, len(lines))
		}
		if lines[0].committed() {
			t.Fatalf("%s: the all-zero hash is not a commit", author)
		}
		if got := blameHashSlot(lines[0]); got != "—" {
			t.Fatalf("%s: hash slot = %q, want a dash", author, got)
		}
		if lines[0].Author != "you" || lines[0].Full != "you" {
			t.Fatalf("%s: author = %q/%q, want \"you\"", author, lines[0].Author, lines[0].Full)
		}
	}
}

// TestParseBlamePorcelain_SummaryIsNotMistakenForAHeader guards the one
// ambiguity in the format: a summary is arbitrary text, and a commit
// whose message happens to look like a group header must not start a
// new group. Recognizing headers by SHAPE (40 hex digits, then numbers)
// is what makes that safe.
func TestParseBlamePorcelain_SummaryIsNotMistakenForAHeader(t *testing.T) {
	wire := "" +
		"1111111111111111111111111111111111111111 1 1 1\n" +
		"author Rohan Allison\n" +
		"author-time 1000000000\n" +
		"summary 2222222222222222222222222222222222222222 9 9 9\n" +
		"\tpackage main\n"

	lines := parseBlamePorcelain([]byte(wire), blameNow)

	if len(lines) != 1 {
		t.Fatalf("a summary started a new group: %d lines", len(lines))
	}
	if lines[0].Short != "1111111" {
		t.Fatalf("line 1 hash = %q", lines[0].Short)
	}
}

// TestRelativeAge_Buckets pins the compact ages. The column has room
// for a number and a unit, and the question it answers is "ancient or
// this week" — so the buckets are coarse on purpose.
func TestRelativeAge_Buckets(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		ago  time.Duration
		want string
	}{
		{10 * time.Second, "now"},
		{5 * time.Minute, "5m"},
		{3 * time.Hour, "3h"},
		{50 * time.Hour, "2d"},
		{60 * 24 * time.Hour, "2mo"},
		{800 * 24 * time.Hour, "2y"},
	}
	for _, c := range cases {
		if got := relativeAge(now.Add(-c.ago), now); got != c.want {
			t.Errorf("age %v = %q, want %q", c.ago, got, c.want)
		}
	}
	if got := relativeAge(time.Time{}, now); got != "" {
		t.Errorf("an unknown time has no age, got %q", got)
	}
}

// TestBlameText_AgeIsRightAlignedInTheColumn pins the layout: hash and
// author read from the left, the age hangs on the right so the units
// line up down the page and the column can be scanned as one sorted
// list.
func TestBlameText_AgeIsRightAligned(t *testing.T) {
	lines := parseBlamePorcelain([]byte(blamePorcelain), blameNow)
	w := blameColumnWidth(lines)

	first := blameText(lines[0], w)
	third := blameText(lines[2], w)
	if runeLen(first) != w-1 || runeLen(third) != w-1 {
		t.Fatalf("rows should fill the column minus its pad: %q / %q in %d", first, third, w)
	}
	if !strings.HasSuffix(first, lines[0].Age) || !strings.HasSuffix(third, lines[2].Age) {
		t.Fatalf("ages should end the row: %q / %q", first, third)
	}
	if !strings.HasPrefix(first, "1111111 Rohan") {
		t.Fatalf("row = %q, want hash then author", first)
	}
}

// TestBlameColumnWidth_MeasuresTheWholeFile is the anti-jitter rule.
// A width taken from the visible rows would change as the user
// scrolled, sliding the code sideways under their eyes — which is why
// the measurement is over every line of the answer, once.
func TestBlameColumnWidth_MeasuresTheWholeFile(t *testing.T) {
	lines := []blameLine{
		{Hash: "1111111111111111111111111111111111111111", Short: "1111111", Author: "Ada", Age: "3d"},
		{Hash: "2222222222222222222222222222222222222222", Short: "2222222", Author: "Bartholomew", Age: "10mo"},
	}
	full := blameColumnWidth(lines)
	firstRowOnly := blameColumnWidth(lines[:1])
	if full <= firstRowOnly {
		t.Fatalf("the long row must set the width: %d vs %d", full, firstRowOnly)
	}
	// And every row renders into that one width.
	for _, b := range lines {
		if got := runeLen(blameText(b, full)); got != full-1 {
			t.Errorf("%q rendered %d cells, want %d", b.Author, got, full-1)
		}
	}
}

// blameFixture is an app with one open file and a hand-built blame for
// it — everything the source and the click need, with no git.
func blameFixture(t *testing.T) (*App, *editor.Tab) {
	t.Helper()
	root := t.TempDir()
	a := newTestApp(t, root)
	a.gitIsRepo = true
	path := filepath.Join(root, "main.go")
	writeFileT(t, path, "package main\n\nfunc main() {}\n// trailing\n")
	tab := openTabAtPath(t, a, path)

	lines := parseBlamePorcelain([]byte(blamePorcelain), blameNow)
	a.blameOn = true
	a.fileBlames = map[string]*fileBlame{path: newFileBlame(lines)}
	// The source is what wireTab installs on a real open; the test
	// helper builds tabs directly, so it registers the one source these
	// cases are about rather than the whole set.
	tab.DecoSources = append(tab.DecoSources, gitBlameSource{app: a})
	return a, tab
}

// TestBlameAnnotations_OneHeadingPerRun pins the readability rule:
// blame is read for its BOUNDARIES, and repeating one commit's stamp
// down a run of lines buries them. Lines 1-2 share a commit here, so
// only the first is annotated.
func TestBlameAnnotations_OneHeadingPerRun(t *testing.T) {
	a, tab := blameFixture(t)
	src := gitBlameSource{app: a}

	w, anns := src.Annotations(tab, a.theme, 0, 3)

	if w == 0 {
		t.Fatal("the source should have asked for a column")
	}
	if _, ok := anns[0]; !ok {
		t.Fatal("the first line of a run is annotated")
	}
	if _, ok := anns[1]; ok {
		t.Fatal("the second line of the same commit must not repeat it")
	}
	if _, ok := anns[2]; !ok {
		t.Fatal("a new commit starts a new heading")
	}
	if _, ok := anns[3]; !ok {
		t.Fatal("returning to an earlier commit is also a boundary")
	}
}

// TestBlameAnnotations_TheTopRowAlwaysSaysWhoseCodeThisIs is the other
// half of that rule, and it was found by looking at the thing rather
// than by reasoning about it: suppressing a run against the FILE leaves
// a reader scrolled into the middle of a file written in one commit
// staring at an empty eighteen-cell margin. The run's heading is
// re-drawn on the first VISIBLE row, so the column always answers the
// question it exists for.
func TestBlameAnnotations_TheTopRowAlwaysSaysWhoseCodeThisIs(t *testing.T) {
	a, tab := blameFixture(t)
	src := gitBlameSource{app: a}

	// Line 2 (0-based 1) is a continuation of line 1's commit — but it
	// is the top of this window.
	_, anns := src.Annotations(tab, a.theme, 1, 3)

	if _, ok := anns[1]; !ok {
		t.Fatal("the first visible row must carry its run's heading")
	}
	if got := anns[1].Text; !strings.HasPrefix(got, "1111111") {
		t.Fatalf("top row = %q, want the run's own commit", got)
	}
	// And a window that contains the boundary still suppresses it there.
	if _, anns := src.Annotations(tab, a.theme, 0, 3); len(anns) != 3 {
		t.Fatalf("windowed from the top: %d headings, want 3 (lines 1, 3, 4)", len(anns))
	}
}

// TestBlameAnnotations_UncommittedLinesWearTheAddedColor checks the one
// color decision: your own not-yet-committed lines are marked in the
// same green the diff gutter uses for lines that exist nowhere else.
func TestBlameAnnotations_UncommittedLinesWearTheAddedColor(t *testing.T) {
	a, tab := blameFixture(t)
	fb := a.fileBlames[tab.Path]
	fb.lines[0] = blameLine{Hash: uncommittedHash, Author: "you", Age: "now"}
	src := gitBlameSource{app: a}

	_, anns := src.Annotations(tab, a.theme, 0, 3)

	if got := anns[0].FG; got != a.theme.GitAdded {
		t.Fatalf("uncommitted annotation color = %v, want the added color %v", got, a.theme.GitAdded)
	}
	if anns[1].FG != a.theme.Muted {
		t.Fatal("committed annotations stay muted")
	}
}

// TestBlameColumn_ShiftsTheCodeAndTheHitTestTogether is the integration
// point with the editor's new annotation primitive, and the reason that
// primitive had to live in the renderer rather than being painted over
// the code: the column takes ROOM, so every conversion between buffer
// columns and screen cells has to know about it. A hit-test that
// didn't would put the caret several characters from the click.
func TestBlameColumn_ShiftsTheCodeAndTheHitTestTogether(t *testing.T) {
	a, tab := blameFixture(t)
	_, _, ew, eh := a.editorRect()

	a.draw()
	start, end := tab.AnnotationCols()
	if end-start != a.fileBlames[tab.Path].width {
		t.Fatalf("annotation column = %d cells, want %d", end-start, a.fileBlames[tab.Path].width)
	}

	// The first code cell of line 1 sits just past the column and the
	// mark cell, and clicking it lands on column 0 — not on the column
	// the pre-blame layout would have put there.
	dx, dy, ok := tab.PosScreenCell(editor.Position{Line: 0, Col: 0}, ew, eh)
	if !ok {
		t.Fatal("line 1 column 0 should be on screen")
	}
	if dx != end+1 {
		t.Fatalf("code starts at %d, want %d (column ends at %d, then the mark cell)", dx, end+1, end)
	}
	pos, ok := tab.HitTest(dx, dy, ew, eh)
	if !ok || pos.Line != 0 || pos.Col != 0 {
		t.Fatalf("clicking the first code cell = %+v (ok=%v), want 0:0", pos, ok)
	}
	// And a click one cell further right is the second rune, not the
	// first — the off-by-one this whole arrangement risks.
	pos, _ = tab.HitTest(dx+1, dy, ew, eh)
	if pos.Col != 1 {
		t.Fatalf("the cell after the first rune = col %d, want 1", pos.Col)
	}
}

// TestBlameColumnPress_RevealsTheCommitWithoutMovingTheCaret is the
// feature's other half. The gesture aims at the margin, so it must not
// also do what a click on the code does — a caret that jumped would
// mean the user paid for the answer with their place in the file.
func TestBlameColumnPress_RevealsTheCommitWithoutMovingTheCaret(t *testing.T) {
	a, tab := blameFixture(t)
	tab.MoveCursorTo(editor.Position{Line: 3, Col: 2}, false)
	// The panel is already up with the commit in its list, so the reveal
	// is a selection change: opening it would re-read the history of a
	// directory that is not a repo and drop the seeded rows.
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{
		{Hash: "2222222222222222222222222222222222222222", Short: "2222222", Subject: "add the func"},
		{Hash: "1111111111111111111111111111111111111111", Short: "1111111", Subject: "the first commit"},
	}
	a.draw() // stamp the annotation column
	ex, ey, _, _ := a.editorRect()
	start, _ := tab.AnnotationCols()

	// Line 3 (0-based 2) is Ada's commit.
	if !a.blameColumnPress(ex+start+1, ey+2) {
		t.Fatal("a press inside the column must be consumed")
	}

	if !a.gitLog.open {
		t.Fatal("revealing a commit opens the log panel")
	}
	c, ok := a.gitLogSelectedCommit()
	if !ok || c.Short != "2222222" {
		t.Fatalf("selected commit = %+v (ok=%v), want 2222222", c, ok)
	}
	if tab.Cursor.Line != 3 || tab.Cursor.Col != 2 {
		t.Fatalf("the caret moved to %+v", tab.Cursor)
	}
}

// TestBlameColumnPress_BelongsToTheLineNotTheInk covers the run
// suppression's consequence for the mouse: line 2 shows no annotation
// because line 1 said it, but the column still belongs to line 2 and
// clicking it answers about line 2's commit.
func TestBlameColumnPress_BelongsToTheLineNotTheInk(t *testing.T) {
	a, tab := blameFixture(t)
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{
		{Hash: "1111111111111111111111111111111111111111", Short: "1111111"},
	}
	a.draw()
	ex, ey, _, _ := a.editorRect()
	start, _ := tab.AnnotationCols()

	if !a.blameColumnPress(ex+start, ey+1) { // the blank continuation row
		t.Fatal("the column is a click target on every row it spans")
	}
	c, _ := a.gitLogSelectedCommit()
	if c.Short != "1111111" {
		t.Fatalf("selected %+v, want the run's commit", c)
	}
}

// TestBlameColumnPress_UncommittedLineIsRefused: there is no diff to
// show for a line that has never been committed, and the click says so
// instead of opening a panel about someone else's commit.
func TestBlameColumnPress_UncommittedLineIsRefused(t *testing.T) {
	a, tab := blameFixture(t)
	a.fileBlames[tab.Path].lines[0] = blameLine{Hash: uncommittedHash, Author: "you"}
	a.draw()
	ex, ey, _, _ := a.editorRect()
	start, _ := tab.AnnotationCols()

	if !a.blameColumnPress(ex+start, ey) {
		t.Fatal("the press is still the column's")
	}
	if a.gitLog.open {
		t.Fatal("an uncommitted line has no commit to reveal")
	}
	if !strings.Contains(a.statusMsg, "isn't committed") {
		t.Fatalf("status = %q, want the refusal", a.statusMsg)
	}
}

// TestBlameColumnPress_IgnoredWhileOff makes sure the layer costs the
// mouse router nothing when it is off: with no column on screen, a
// press near the gutter is an ordinary editor click.
func TestBlameColumnPress_IgnoredWhileOff(t *testing.T) {
	a, tab := blameFixture(t)
	a.blameOn = false
	a.fileBlames = nil
	a.draw()
	ex, ey, _, _ := a.editorRect()
	start, end := tab.AnnotationCols()

	if start != end {
		t.Fatalf("no column should be stamped with blame off, got [%d,%d)", start, end)
	}
	if a.blameColumnPress(ex+start, ey) {
		t.Fatal("blame must not eat clicks while it is off")
	}
}

// TestHandleGitBlame_DropsAnOvertakenAnswer is the staleness rule, and
// with `--contents` it is a correctness rule rather than a tidiness
// one: every answer describes one exact revision of the buffer, so an
// early slow one landing last would annotate today's lines with
// yesterday's authorship.
func TestHandleGitBlame_DropsAnOvertakenAnswer(t *testing.T) {
	a, tab := blameFixture(t)
	a.fileBlames = nil
	a.blameSeq = map[string]int{tab.Path: 2}
	fresh := &fileBlame{lines: []blameLine{{Hash: "abc", Short: "abc"}}, width: 8}

	a.handleGitBlame(&gitBlameEvent{path: tab.Path, seq: 1, blame: fresh})
	if a.fileBlames[tab.Path] != nil {
		t.Fatal("an answer from before the latest request must be dropped")
	}

	a.handleGitBlame(&gitBlameEvent{path: tab.Path, seq: 2, blame: fresh})
	if a.fileBlames[tab.Path] != fresh {
		t.Fatal("the answer to the latest request installs")
	}
}

// TestBlameAfterEvent_ArmsOnlyWhenTheBufferHasMovedOn pins the settle
// pump: a column that describes the buffer on screen costs nothing, and
// an edit arms exactly one timer no matter how many events it took.
func TestBlameAfterEvent_ArmsOnlyWhenTheBufferHasMovedOn(t *testing.T) {
	a, tab := blameFixture(t)
	a.fileBlames[tab.Path].rev = tab.EditRev
	defer a.stopBlameTimer()

	a.blameAfterEvent()
	if a.blameTimer != nil {
		t.Fatal("annotations that match the buffer need no re-blame")
	}

	tab.InsertString("// mine\n")
	a.blameAfterEvent()
	if a.blameTimer == nil {
		t.Fatal("an edit should arm the settle timer")
	}
	first := a.blameTimer
	a.blameAfterEvent()
	if a.blameTimer != first {
		t.Fatal("a second look at the same revision must not re-arm")
	}
}

// TestMenuToggleBlame_DropsWhatItCannotKeepCurrent: the annotations
// belong to a revision of a buffer that will have moved on by the time
// anyone switches the layer back on, and showing yesterday's column for
// a second is worse than paying for a fork.
func TestMenuToggleBlame_DropsWhatItCannotKeepCurrent(t *testing.T) {
	a, tab := blameFixture(t)
	if a.blameToggleLabel() != "Hide blame" {
		t.Fatalf("label while on = %q", a.blameToggleLabel())
	}

	a.menuToggleBlame()

	if a.blameOn {
		t.Fatal("the toggle should have switched it off")
	}
	if a.fileBlames != nil {
		t.Fatal("stale annotations must not survive the toggle")
	}
	if a.blameToggleLabel() != "Show blame" {
		t.Fatalf("label while off = %q", a.blameToggleLabel())
	}
	// And with it off, the source asks for no column at all.
	if w, _ := (gitBlameSource{app: a}).Annotations(tab, a.theme, 0, 3); w != 0 {
		t.Fatalf("width with no data = %d, want 0", w)
	}
}

// TestMenuBlameCommit_AnswersAboutOneLineWithoutTurningTheLayerOn is
// the keyboard twin's contract. The row asks about the caret's line;
// showing the whole column would be the menu answering a question of
// its own, and on a file nobody has blamed the answer simply arrives
// when git does rather than making the user press the row twice.
func TestMenuBlameCommit_AnswersAboutOneLineWithoutTurningTheLayerOn(t *testing.T) {
	a, tab := blameFixture(t)
	loaded := a.fileBlames[tab.Path]
	a.blameOn = false
	a.fileBlames = nil
	a.gitLog.open = true
	a.gitLog.commits = []gitLogCommit{
		{Hash: "2222222222222222222222222222222222222222", Short: "2222222"},
	}
	tab.MoveCursorTo(editor.Position{Line: 2, Col: 0}, false)

	a.menuBlameCommit()

	if a.blameOn {
		t.Fatal("asking about one line must not switch the column on")
	}
	if a.blamePending == nil || a.blamePending.line != 2 {
		t.Fatalf("the question should be parked for the answer, got %+v", a.blamePending)
	}

	// git answers; the parked question is what turns it into a reveal.
	a.handleGitBlame(&gitBlameEvent{path: tab.Path, seq: a.blameSeq[tab.Path], blame: loaded})

	if a.blamePending != nil {
		t.Fatal("a parked question is spent once answered")
	}
	c, ok := a.gitLogSelectedCommit()
	if !ok || c.Short != "2222222" {
		t.Fatalf("selected %+v, want the caret line's commit", c)
	}
	// And the data it loaded still paints nothing, because the layer is
	// off.
	if w, _ := (gitBlameSource{app: a}).Annotations(tab, a.theme, 0, 3); w != 0 {
		t.Fatalf("column width with the layer off = %d, want 0", w)
	}
}

// TestLoadFileBlame_EndToEnd runs the real thing against a real
// repository: two commits by two authors, plus an unsaved line that
// exists only in the "buffer" handed to git on stdin. The last part is
// the point — blaming the file on DISK would have attributed the lines
// after an unsaved insertion to whatever used to be at those numbers.
func TestLoadFileBlame_EndToEnd(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	path := filepath.Join(repo, "main.go")

	writeFileT(t, path, "package main\n")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "first")

	writeFileT(t, path, "package main\n\nfunc main() {}\n")
	gitRun(t, repo, "-c", "user.name=Ada Lovelace", "-c", "user.email=ada@example.com",
		"commit", "-q", "-a", "-m", "add the func")

	// The buffer: the committed file plus a line the user has typed and
	// not saved, inserted ABOVE the second commit's work.
	buffer := "package main\n\n// just typed\nfunc main() {}\n"
	fb := loadFileBlame(repo, path, buffer, time.Now())
	if fb == nil {
		t.Fatal("blame returned nothing for a tracked file")
	}
	if len(fb.lines) != 4 {
		t.Fatalf("blamed %d lines, want 4", len(fb.lines))
	}
	if fb.lines[0].Author != "Test" {
		t.Fatalf("line 1 author = %q, want the first committer", fb.lines[0].Author)
	}
	if fb.lines[2].committed() {
		t.Fatalf("the unsaved line should have no commit: %+v", fb.lines[2])
	}
	// The line that moved DOWN because of the insertion still carries
	// its own commit — the whole reason blame reads the buffer.
	if fb.lines[3].Author != "Ada" || fb.lines[3].Summary != "add the func" {
		t.Fatalf("line 4 = %+v, want Ada's commit", fb.lines[3])
	}
	if fb.width == 0 {
		t.Fatal("a blamed file needs a column width")
	}
	if fb.lines[0].Hash == fb.lines[3].Hash {
		t.Fatal("two commits should not share a hash")
	}
}

// TestLoadFileBlame_BestEffort: everything that isn't a tracked file in
// a repo yields no column, silently, the same contract the diff gutter
// and every other git read here follow.
func TestLoadFileBlame_BestEffort(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	plain := t.TempDir()
	writeFileT(t, filepath.Join(plain, "a.txt"), "hi\n")
	if fb := loadFileBlame(plain, filepath.Join(plain, "a.txt"), "hi\n", time.Now()); fb != nil {
		t.Fatal("a directory that is not a repo has no blame")
	}

	repo := initRepo(t)
	writeFileT(t, filepath.Join(repo, "new.txt"), "hi\n")
	if fb := loadFileBlame(repo, filepath.Join(repo, "new.txt"), "hi\n", time.Now()); fb != nil {
		t.Fatal("an untracked file has no blame")
	}
	if fb := loadFileBlame("", "", "", time.Now()); fb != nil {
		t.Fatal("no root, no blame")
	}
}

// -----------------------------------------------------------------------------
// The bands style
// -----------------------------------------------------------------------------

// hashFor builds a 40-hex-digit object id from a small number, so a
// test can make as many distinct commits as it needs.
func hashFor(n int) string { return fmt.Sprintf("%040x", n) }

// TestParseBlamePorcelain_CarriesTheDate pins the bands style's input:
// every committed line gets its commit's absolute date, repeated groups
// included, and an uncommitted line gets none — with --contents git
// stamps it with the moment it was asked, which would read as a commit
// date for a commit that does not exist.
func TestParseBlamePorcelain_CarriesTheDate(t *testing.T) {
	lines := parseBlamePorcelain([]byte(blamePorcelain), blameNow)
	want := blameDate(time.Unix(1000000000, 0))
	if lines[0].Date != want || lines[3].Date != want {
		t.Fatalf("dates = %q / %q, want %q on both lines of the first commit", lines[0].Date, lines[3].Date, want)
	}
	wire := uncommittedHash + " 1 1 1\nauthor External file (--contents)\nauthor-time 1000172700\n\tx\n"
	if got := parseBlamePorcelain([]byte(wire), blameNow)[0].Date; got != "" {
		t.Fatalf("uncommitted date = %q, want none", got)
	}
}

// TestBlameDate_IsTheShortUnpaddedForm checks the format against the
// look being matched: month/day/two-digit year, no leading zeros.
func TestBlameDate_IsTheShortUnpaddedForm(t *testing.T) {
	when := time.Date(2026, 8, 9, 12, 0, 0, 0, time.Local)
	if got := blameDate(when); got != "8/9/26" {
		t.Fatalf("blameDate = %q, want 8/9/26", got)
	}
	if got := blameDate(time.Time{}); got != "" {
		t.Fatalf("zero time = %q, want empty", got)
	}
}

// TestBlameBandText_AuthorsLineUp: the date slot is padded to the
// file's widest date, so authors form one straight column, and the text
// never reaches the trailing pad cell (that cell is band, not ink).
func TestBlameBandText_AuthorsLineUp(t *testing.T) {
	lines := []blameLine{
		{Hash: hashFor(1), Author: "Rohan", Date: "10/21/25"},
		{Hash: hashFor(2), Author: "Ada", Date: "8/9/26"},
	}
	fb := newFileBlame(lines)
	a := blameBandText(lines[0], fb.bandDateW, fb.bandWidth)
	b := blameBandText(lines[1], fb.bandDateW, fb.bandWidth)
	if strings.Index(a, "Rohan") != strings.Index(b, "Ada") {
		t.Fatalf("authors misaligned: %q vs %q", a, b)
	}
	if runeLen(a) > fb.bandWidth-1 {
		t.Fatalf("%q overran into the trailing pad (width %d)", a, fb.bandWidth)
	}
	if !strings.HasPrefix(a, " 10/21/25 ") {
		t.Fatalf("row = %q, want a leading pad then the date", a)
	}
	// An uncommitted line shows the dash in the date slot.
	u := blameBandText(blameLine{Hash: uncommittedHash, Author: "you"}, fb.bandDateW, fb.bandWidth)
	if !strings.HasPrefix(u, " —") {
		t.Fatalf("uncommitted row = %q, want the dash", u)
	}
}

// TestAssignBlameBands_AdjacentRunsNeverShareAHue is the rule the color
// exists for: a band boundary IS the authorship boundary, so two
// adjacent runs on one hue would erase it. The hashes are chosen to
// collide on the wheel, forcing the bump.
func TestAssignBlameBands_AdjacentRunsNeverShareAHue(t *testing.T) {
	first := hashFor(1)
	target := assignBlameBands([]blameLine{{Hash: first}})[0]
	collider := ""
	for n := 2; n < 1000 && collider == ""; n++ {
		if assignBlameBands([]blameLine{{Hash: hashFor(n)}})[0] == target {
			collider = hashFor(n)
		}
	}
	if collider == "" {
		t.Fatal("no colliding hash found in 1000 tries")
	}
	bands := assignBlameBands([]blameLine{{Hash: first}, {Hash: first}, {Hash: collider}})
	if bands[0] != bands[1] {
		t.Fatalf("one run, two hues: %v", bands)
	}
	if bands[1] == bands[2] {
		t.Fatalf("adjacent runs share hue %d: %v", bands[2], bands)
	}
}

// TestAssignBlameBands_HuesSurviveAReblame: the hue is keyed by the
// hash, so an edit that inserts a new commit's run near the top does
// not recolor the untouched runs further down — assigning by order of
// appearance would repaint half the file on every re-blame.
func TestAssignBlameBands_HuesSurviveAReblame(t *testing.T) {
	a, b := hashFor(10), hashFor(20)
	before := assignBlameBands([]blameLine{{Hash: a}, {Hash: b}})
	// A new first line, from a commit that does not collide with a.
	var fresh string
	for n := 30; n < 1000; n++ {
		h := hashFor(n)
		if bb := assignBlameBands([]blameLine{{Hash: h}}); bb[0] != before[0] {
			fresh = h
			break
		}
	}
	after := assignBlameBands([]blameLine{{Hash: fresh}, {Hash: a}, {Hash: b}})
	if after[1] != before[0] || after[2] != before[1] {
		t.Fatalf("re-blame recolored existing runs: before %v, after %v", before, after)
	}
	// And an uncommitted line has no band.
	if got := assignBlameBands([]blameLine{{Hash: uncommittedHash}})[0]; got != -1 {
		t.Fatalf("uncommitted band = %d, want -1", got)
	}
}

// TestBlameBandAnnotations_EveryLineOnItsCommitsBand: unlike compact,
// the bands style labels every line (the color marks the boundary, so
// blank rows would only hide who wrote the line), lines of one run
// share a band, and a new commit starts a different one.
func TestBlameBandAnnotations_EveryLineOnItsCommitsBand(t *testing.T) {
	a, tab := blameFixture(t)
	a.blameBands = true
	src := gitBlameSource{app: a}

	w, anns := src.Annotations(tab, a.theme, 0, 3)

	if w != a.fileBlames[tab.Path].bandWidth {
		t.Fatalf("width = %d, want the bands width %d", w, a.fileBlames[tab.Path].bandWidth)
	}
	if len(anns) != 4 {
		t.Fatalf("%d annotations, want one per line (4)", len(anns))
	}
	if anns[1].Text == "" || !strings.Contains(anns[1].Text, "Rohan") {
		t.Fatalf("the second line of a run is labelled too, got %q", anns[1].Text)
	}
	if anns[0].BG != anns[1].BG {
		t.Fatal("two lines of one commit must share a band")
	}
	if anns[1].BG == anns[2].BG {
		t.Fatal("a new commit must start a different band")
	}
	if anns[0].BG == tcell.ColorDefault {
		t.Fatal("a committed line should be on a band")
	}
	if anns[0].FG != blameBandFG(a.theme, anns[0].BG) {
		t.Fatalf("band text fg = %v, want the band's readable text color", anns[0].FG)
	}
}

// TestBlameBandAnnotations_UncommittedHasNoBand: your own unsaved work
// is in no commit, so it gets no band — and the added green, the same
// signal the compact style gives it.
func TestBlameBandAnnotations_UncommittedHasNoBand(t *testing.T) {
	a, tab := blameFixture(t)
	a.blameBands = true
	fb := a.fileBlames[tab.Path]
	fb.lines[0] = blameLine{Hash: uncommittedHash, Author: "you"}
	fb.bands = assignBlameBands(fb.lines)

	_, anns := gitBlameSource{app: a}.Annotations(tab, a.theme, 0, 3)

	if anns[0].BG != tcell.ColorDefault {
		t.Fatalf("uncommitted line has band %v, want none", anns[0].BG)
	}
	if anns[0].FG != a.theme.GitAdded {
		t.Fatalf("uncommitted fg = %v, want the added color", anns[0].FG)
	}
}

// rgbDist is the plain Euclidean distance between two colors — a crude
// "can the eye tell these apart" that is enough to catch a band that
// melted into the background.
func rgbDist(a, b tcell.Color) float64 {
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	dr, dg, db := float64(ar-br), float64(ag-bg), float64(ab-bb)
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

// TestBlameBandColor_VisibleInEveryBuiltinTheme is the "check a new
// color against the background AND its neighbours" rule, run over every
// built-in theme: each band must stand off the background, each pair
// of wheel neighbours (the bump's target) must differ from each other,
// and the band text must stay readable on every band — which on
// Solarized, whose own Text barely clears 4.5:1, is blameBandFG's
// correction at work.
func TestBlameBandColor_VisibleInEveryBuiltinTheme(t *testing.T) {
	for _, spec := range theme.Builtins() {
		th, err := spec.Resolve()
		if err != nil {
			t.Fatalf("%s: %v", spec.Name, err)
		}
		n := len(blameBandHues)
		for i := 0; i < n; i++ {
			band := blameBandColor(th, i)
			if d := rgbDist(band, th.BG); d < 20 {
				t.Errorf("%s: band %d is %.1f from the background — invisible", spec.Name, i, d)
			}
			if d := rgbDist(band, blameBandColor(th, (i+1)%n)); d < 12 {
				t.Errorf("%s: bands %d and %d are only %.1f apart", spec.Name, i, (i+1)%n, d)
			}
			if c := contrastRatio(blameBandFG(th, band), band); c < 4.5 {
				t.Errorf("%s: text on band %d has contrast %.2f, want ≥ 4.5", spec.Name, i, c)
			}
		}
	}
	if got := blameBandColor(theme.Default(), -1); got != tcell.ColorDefault {
		t.Fatalf("no-band index = %v, want ColorDefault", got)
	}
}

// TestSetBlameStyle_PersistsAndRestylesWithoutGit: the ≡ row flips the
// look, writes "blamestyle", and the very next paint uses the other
// style's width — both are measured on every fileBlame, so there is no
// git fork and no empty frame in between.
func TestSetBlameStyle_PersistsAndRestylesWithoutGit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, tab := blameFixture(t)
	a.blameBands = true
	src := gitBlameSource{app: a}
	bandW, _ := src.Annotations(tab, a.theme, 0, 3)

	a.menuToggleBlameStyle()

	if a.blameBands {
		t.Fatal("the row should have switched to compact")
	}
	compactW, anns := src.Annotations(tab, a.theme, 0, 3)
	if compactW != a.fileBlames[tab.Path].width || compactW == bandW {
		t.Fatalf("compact width = %d (bands %d), want the compact measure %d", compactW, bandW, a.fileBlames[tab.Path].width)
	}
	if _, ok := anns[1]; ok {
		t.Fatal("compact suppresses the second line of a run")
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "ced", "config.json"))
	if err != nil {
		t.Fatalf("config not written: %v", err)
	}
	if !strings.Contains(string(data), `"blamestyle": "compact"`) {
		t.Fatalf("config = %s, want blamestyle compact", data)
	}
	if got := a.blameStyleToggleLabel(); got != "Blame style: dated bands" {
		t.Fatalf("label = %q, want the style the row switches TO", got)
	}
	// Switching with the column hidden does not show it.
	a.blameOn = false
	a.menuToggleBlameStyle()
	if a.blameOn {
		t.Fatal("changing the style must not switch the layer on")
	}
}

// TestBlameBandFG_KeepsTheThemesTextWhenItReads: the correction is a
// fallback, not a restyle — on a theme whose Text already reads on the
// band, the band text IS the theme's Text, and no band means no change.
func TestBlameBandFG_KeepsTheThemesTextWhenItReads(t *testing.T) {
	th := theme.Default()
	for i := range blameBandHues {
		if got := blameBandFG(th, blameBandColor(th, i)); got != th.Text {
			t.Errorf("band %d: fg = %v, want the theme's own Text %v", i, got, th.Text)
		}
	}
	if got := blameBandFG(th, tcell.ColorDefault); got != th.Text {
		t.Fatalf("no band: fg = %v, want Text", got)
	}
}

// blameAuthorsLines builds one committed line per full name, labelled
// the way the parser labels them before disambiguation runs.
func blameAuthorsLines(fulls ...string) []blameLine {
	lines := make([]blameLine, len(fulls))
	for i, full := range fulls {
		lines[i] = blameLine{Hash: hashFor(i + 1), Author: blameGivenName(full), Full: full}
	}
	return lines
}

// blameLabels reads the column labels back out, in line order.
func blameLabels(lines []blameLine) []string {
	out := make([]string, len(lines))
	for i, b := range lines {
		out[i] = b.Author
	}
	return out
}

// TestDisambiguateBlameAuthors_SharedGivenNameGetsTheSurnameInitial is
// N-033: two Rohans in one file were both "Rohan", which reads as one
// person. Each now carries its surname initial, and an author whose
// given name is theirs alone keeps the bare given name.
func TestDisambiguateBlameAuthors_SharedGivenNameGetsTheSurnameInitial(t *testing.T) {
	lines := blameAuthorsLines("Rohan Allison", "Ada Lovelace", "Rohan Baker", "Rohan Allison")
	disambiguateBlameAuthors(lines)
	want := []string{"Rohan A.", "Ada", "Rohan B.", "Rohan A."}
	if got := blameLabels(lines); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("labels = %q, want %q", got, want)
	}
}

// TestDisambiguateBlameAuthors_GrowsThePrefixUntilDistinct: a shared
// initial is not a disambiguation, so the prefix grows; a surname shown
// whole drops the dot, and "Ng" vs "Ng." is not allowed to count as
// telling two people apart.
func TestDisambiguateBlameAuthors_GrowsThePrefixUntilDistinct(t *testing.T) {
	cases := []struct {
		fulls []string
		want  []string
	}{
		{[]string{"Rohan Allison", "Rohan Adams"}, []string{"Rohan Al.", "Rohan Ad."}},
		{[]string{"Ada Ng", "Ada Nguyen"}, []string{"Ada Ng", "Ada Ngu."}},
		// A one-word name has no surname to show; the other one moves.
		{[]string{"Rohan", "Rohan Allison"}, []string{"Rohan", "Rohan A."}},
		// Middle names are skipped: the LAST word is the family name.
		{[]string{"Rohan J Allison", "Rohan Baker"}, []string{"Rohan A.", "Rohan B."}},
	}
	for _, c := range cases {
		lines := blameAuthorsLines(c.fulls...)
		disambiguateBlameAuthors(lines)
		if got := blameLabels(lines); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%q → %q, want %q", c.fulls, got, c.want)
		}
	}
}

// TestDisambiguateBlameAuthors_LabelsFitTheColumn: the given name is
// what gets elided to make room, so a long shared given name still
// yields distinct labels no wider than the author slot.
func TestDisambiguateBlameAuthors_LabelsFitTheColumn(t *testing.T) {
	lines := blameAuthorsLines("Bartholomew Smith", "Bartholomew Jones")
	disambiguateBlameAuthors(lines)
	a, b := lines[0].Author, lines[1].Author
	if a == b {
		t.Fatalf("both labelled %q", a)
	}
	for _, l := range []string{a, b} {
		if runeLen(l) > blameAuthorMax {
			t.Errorf("%q is %d cells, over blameAuthorMax %d", l, runeLen(l), blameAuthorMax)
		}
	}
	if !strings.HasSuffix(a, " S.") || !strings.HasSuffix(b, " J.") {
		t.Errorf("labels %q / %q should end in the surname initials", a, b)
	}
}

// TestDisambiguateBlameAuthors_LeavesUncommittedAndLoneNamesAlone: the
// pass only touches real collisions — "you" (uncommitted) is never part
// of one, and a file with no shared given name is returned unchanged.
func TestDisambiguateBlameAuthors_LeavesUncommittedAndLoneNamesAlone(t *testing.T) {
	lines := blameAuthorsLines("Rohan Allison", "Ada Lovelace")
	lines = append(lines, blameLine{Hash: uncommittedHash, Author: "you", Full: "you"})
	disambiguateBlameAuthors(lines)
	want := []string{"Rohan", "Ada", "you"}
	if got := blameLabels(lines); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("labels = %q, want %q", got, want)
	}
}

// TestParseBlamePorcelain_DisambiguatesSharedGivenNames: the parser runs
// the pass itself, so every caller (and newFileBlame's width, measured
// afterwards) sees the final labels.
func TestParseBlamePorcelain_DisambiguatesSharedGivenNames(t *testing.T) {
	out := strings.Replace(blamePorcelain, "author Ada Lovelace", "author Rohan Baker", 1)
	lines := parseBlamePorcelain([]byte(out), blameNow)
	if lines[0].Author != "Rohan A." || lines[2].Author != "Rohan B." || lines[3].Author != "Rohan A." {
		t.Fatalf("labels = %q", blameLabels(lines))
	}
	if lines[2].Full != "Rohan Baker" {
		t.Fatalf("the full name must survive for the click flash, got %q", lines[2].Full)
	}
}

// -----------------------------------------------------------------------------
// Two-pass blame for long files
// -----------------------------------------------------------------------------

// windowOf is the fixture transcript as a WINDOW pass that answered only
// lines lo..hi (0-based, inclusive): everything else zero-value, the
// shape `git blame -L` leaves after the parser places lines by number.
func windowOf(lo, hi int) *fileBlame {
	lines := parseBlamePorcelain([]byte(blamePorcelain), blameNow)
	for i := range lines {
		if i < lo || i > hi {
			lines[i] = blameLine{}
		}
	}
	fb := newFileBlame(lines)
	fb.partial = true
	return fb
}

// TestFileBlameAt_UnansweredLineIsUnknown pins the rule the window pass
// leans on: a line git said nothing about is UNKNOWN (ok=false), never
// a blank answer a caller could take for "not committed" — while a line
// that really is uncommitted (the all-zero hash) still answers. pendingAt
// is true only for a partial blame's unanswered lines inside the buffer.
func TestFileBlameAt_UnansweredLineIsUnknown(t *testing.T) {
	fb := windowOf(1, 2)
	fb.lines[2].Hash = uncommittedHash
	if _, ok := fb.at(0); ok {
		t.Error("line 0 is outside the window, want unknown")
	}
	if b, ok := fb.at(1); !ok || b.Author != "Rohan" {
		t.Errorf("line 1 = %+v ok=%v, want Rohan's answer", b, ok)
	}
	if b, ok := fb.at(2); !ok || b.committed() {
		t.Errorf("an uncommitted line must still answer, got %+v ok=%v", b, ok)
	}
	for _, tc := range []struct {
		line int
		want bool
	}{{0, true}, {1, false}, {3, true}, {4, true}, {5, false}, {-1, false}} {
		if got := fb.pendingAt(tc.line, 5); got != tc.want {
			t.Errorf("pendingAt(%d) = %v, want %v", tc.line, got, tc.want)
		}
	}
	fb.partial = false
	if fb.pendingAt(0, 5) {
		t.Error("a FULL blame has nothing pending: an unanswered line there is one git will never answer")
	}
}

// TestBlameWindow_AroundTheViewport pins the window pass's range: a
// screen above the viewport through a screen below, 1-based for `-L`,
// clamped at the top and at git's last line — which is not the buffer's
// trailing "" when the file ends in a newline — and NO window when that
// range is the whole file (it would be the full pass again). Length is
// no longer a gate (N-143): a short file gets a window too.
func TestBlameWindow_AroundTheViewport(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	_, _, _, viewH := a.editorRect()
	tab, _ := editor.NewTab("")

	tab.Buffer = editor.NewBuffer(strings.Repeat("x\n", 2*viewH)) // fits the window whole
	if lo, hi, ok := a.blameWindow(tab); ok {
		t.Fatalf("a %d-line file got window %d..%d, want none: it is the whole file", 2*viewH, lo, hi)
	}

	tab.Buffer = editor.NewBuffer(strings.Repeat("x\n", 6000)) // 6000 lines + the trailing ""
	if lo, hi, ok := a.blameWindow(tab); !ok || lo != 1 || hi != 2*viewH {
		t.Errorf("top of file: %d..%d ok=%v, want 1..%d", lo, hi, ok, 2*viewH)
	}
	tab.ScrollY = 3000
	if lo, hi, _ := a.blameWindow(tab); lo != 3000-viewH+1 || hi != 3000+2*viewH {
		t.Errorf("mid file: %d..%d, want %d..%d", lo, hi, 3000-viewH+1, 3000+2*viewH)
	}
	tab.ScrollY = 5990
	if _, hi, _ := a.blameWindow(tab); hi != 6000 {
		t.Errorf("end of file: hi = %d, want git's last line 6000 (not the trailing \"\")", hi)
	}

	tab.Buffer = editor.NewBuffer(strings.Repeat("x\n", 200)) // short, but longer than a window
	tab.ScrollY = 0
	if _, _, ok := a.blameWindow(tab); !ok {
		t.Error("a 200-line file should get a window: a short file can have deep history")
	}
}

// windowFixture is a fresh-blame setup for the window job tests: a
// 400-line tab (past one window, under blameWindowAbove) in a directory
// that is NOT a repository, so the passes a test launches fail fast and
// harmlessly; the tests drive handleGitBlame by hand.
func windowFixture(t *testing.T) (*App, *editor.Tab) {
	t.Helper()
	root := t.TempDir()
	a := newTestApp(t, root)
	a.gitIsRepo = true
	path := filepath.Join(root, "deep.txt")
	writeFileT(t, path, strings.Repeat("line\n", 400))
	tab := openTabAtPath(t, a, path)
	a.blameOn = true
	a.fileBlames = nil
	return a, tab
}

// TestRequestFileBlame_ShortFileWindowWaitsForTheDelay pins the time
// gate (N-143): a fresh blame of a file under blameWindowAbove opens a
// window job but asks NO window until blameWindowDelay has passed with
// the full pass still out — a quick blame never pays a second fork —
// and then asks the viewport's window.
func TestRequestFileBlame_ShortFileWindowWaitsForTheDelay(t *testing.T) {
	a, tab := windowFixture(t)
	a.requestFileBlame(tab)
	job := a.blameWins[tab.Path]
	if job == nil || job.seq != a.blameSeq[tab.Path] {
		t.Fatalf("job = %+v, want one for seq %d", job, a.blameSeq[tab.Path])
	}
	if job.started || job.inFlight || len(job.asked) != 0 {
		t.Fatalf("job started at once (%+v): a short file waits to see whether the full pass is quick", job)
	}
	a.blameWindowFollow()
	if job.inFlight {
		t.Fatal("a window was asked before the delay passed")
	}

	job.born = time.Now().Add(-blameWindowDelay) // the full pass has been slow
	a.blameWindowFollow()
	_, _, _, viewH := a.editorRect()
	if !job.started || !job.inFlight || len(job.asked) != 1 || job.asked[0] != [2]int{1, 2 * viewH} {
		t.Fatalf("after the delay: %+v, want one window 1..%d in flight", job, 2*viewH)
	}
}

// TestRequestFileBlame_LongFileWindowStartsAtOnce: past blameWindowAbove
// lines the delay is skipped — the window goes out beside the full pass.
func TestRequestFileBlame_LongFileWindowStartsAtOnce(t *testing.T) {
	a, tab := windowFixture(t)
	tab.Buffer = editor.NewBuffer(strings.Repeat("x\n", blameWindowAbove+10))
	a.requestFileBlame(tab)
	if job := a.blameWins[tab.Path]; job == nil || !job.started || !job.inFlight {
		t.Fatalf("job = %+v, want a window in flight at once", job)
	}
}

// TestRequestFileBlame_NoJobForATinyFile: a file one window covers whole
// gets no job and no timer — its window would be the full pass again.
func TestRequestFileBlame_NoJobForATinyFile(t *testing.T) {
	a, tab := windowFixture(t)
	tab.Buffer = editor.NewBuffer("a\nb\nc\n")
	a.requestFileBlame(tab)
	if job := a.blameWins[tab.Path]; job != nil {
		t.Fatalf("job = %+v for a 3-line file, want none", job)
	}
}

// TestRequestFileBlame_NoWindowOverAFullAnswer: a re-blame of a file
// whose column is complete opens no job — the old answer stays on
// screen, there is nothing for a window to fill.
func TestRequestFileBlame_NoWindowOverAFullAnswer(t *testing.T) {
	a, tab := windowFixture(t)
	a.fileBlames = map[string]*fileBlame{tab.Path: newFileBlame(make([]blameLine, 400))}
	a.requestFileBlame(tab)
	if job := a.blameWins[tab.Path]; job != nil {
		t.Fatalf("job = %+v over a full answer, want none", job)
	}
}

// TestBlameWindowFollow_ReasksForAMovedViewport pins the second half of
// N-143: while the full pass runs, a viewport moved onto lines no window
// asked about gets a window of its own — one in flight at a time, never
// twice for the same lines, never past a failure — and the windows of
// one seq MERGE in the column.
func TestBlameWindowFollow_ReasksForAMovedViewport(t *testing.T) {
	a, tab := windowFixture(t)
	path := tab.Path
	a.requestFileBlame(tab)
	job := a.blameWins[path]
	job.born = time.Now().Add(-blameWindowDelay)
	a.blameWindowFollow() // window 1 out, around the top

	tab.ScrollY = 300
	a.blameWindowFollow()
	if len(job.asked) != 1 {
		t.Fatalf("asked %v while a window was in flight, want still one", job.asked)
	}

	// Window 1 lands: lines 0..1 answered.
	w1 := newFileBlame([]blameLine{{Hash: "aa", Full: "Ada Ng", Author: "Ada"}, {Hash: "aa", Full: "Ada Ng", Author: "Ada"}})
	w1.partial = true
	a.handleGitBlame(&gitBlameEvent{path: path, seq: job.seq, blame: w1, partial: true})
	if job.inFlight {
		t.Fatal("the landed window should free the slot")
	}
	a.blameWindowFollow()
	if len(job.asked) != 2 || job.asked[1][0] > 301 || job.asked[1][1] < 301 {
		t.Fatalf("asked %v, want a second window covering line 301", job.asked)
	}

	// Window 2 lands: line 300 answered, merged with window 1.
	w2lines := make([]blameLine, 301)
	w2lines[300] = blameLine{Hash: "bb", Full: "Ada Nguyen", Author: "Ada"}
	w2 := newFileBlame(w2lines)
	w2.partial = true
	a.handleGitBlame(&gitBlameEvent{path: path, seq: job.seq, blame: w2, partial: true})
	fb := a.fileBlames[path]
	if _, ok := fb.at(0); !ok || !fb.partial {
		t.Fatal("window 2 must merge with window 1, not replace it")
	}
	if b, _ := fb.at(300); b.Author != "Ada Ngu." {
		t.Errorf("merged label = %q, want the union's disambiguation \"Ada Ngu.\"", b.Author)
	}

	// Back over an asked range: nothing new.
	tab.ScrollY = 0
	a.blameWindowFollow()
	if len(job.asked) != 2 || job.inFlight {
		t.Fatalf("asked %v, want no re-ask for lines already asked", job.asked)
	}

	// A failed window ends the job's windows.
	tab.ScrollY = 150
	a.blameWindowFollow()
	a.handleGitBlame(&gitBlameEvent{path: path, seq: job.seq, blame: nil, partial: true})
	tab.ScrollY = 240 // lines 241+ are in no asked range
	a.blameWindowFollow()
	if !job.dead || len(job.asked) != 3 {
		t.Fatalf("job = dead %v asked %v, want dead after a failure and no fourth ask", job.dead, job.asked)
	}

	// The full answer drops the job.
	a.handleGitBlame(&gitBlameEvent{path: path, seq: job.seq, blame: newFileBlame(make([]blameLine, 400))})
	if a.blameWins[path] != nil {
		t.Fatal("the full answer should end the window job")
	}
}

// TestBlameWindowFollow_DropsASupersededJob: a newer request for the
// path replaces the job (its snapshot is not the new one's), and
// switching blame off ends every job and its timer.
func TestBlameWindowFollow_DropsASupersededJob(t *testing.T) {
	a, tab := windowFixture(t)
	a.requestFileBlame(tab)
	first := a.blameWins[tab.Path]
	a.requestFileBlame(tab)
	if got := a.blameWins[tab.Path]; got == first || got.seq != a.blameSeq[tab.Path] {
		t.Fatalf("job after a second request = %+v, want a fresh one for seq %d", got, a.blameSeq[tab.Path])
	}
	a.blameOn = false
	a.blameAfterEvent()
	if len(a.blameWins) != 0 {
		t.Fatalf("blameWins = %v after switching off, want empty", a.blameWins)
	}
}

// TestHandleGitBlame_WindowOfANewerSeqReplacesAnOlderPartial: windows
// merge only within one seq — a window of a newer snapshot replaces a
// half-loaded column of an older one rather than mixing two revisions'
// line numbers.
func TestHandleGitBlame_WindowOfANewerSeqReplacesAnOlderPartial(t *testing.T) {
	a, tab := blameFixture(t)
	old := windowOf(0, 0)
	old.seq = 1
	a.fileBlames[tab.Path] = old
	a.blameSeq = map[string]int{tab.Path: 2}
	win := windowOf(2, 3)
	a.handleGitBlame(&gitBlameEvent{path: tab.Path, seq: 2, blame: win, partial: true})
	if a.fileBlames[tab.Path] != win {
		t.Fatal("a newer seq's window must replace the older partial, not merge with it")
	}
}

// TestMergeBlameWindows_UnionOfAnswers pins the splice: every line either
// window answered, the newer on overlap, the result partial and as long
// as the longer window.
func TestMergeBlameWindows_UnionOfAnswers(t *testing.T) {
	merged := mergeBlameWindows(windowOf(0, 1), windowOf(3, 3))
	for _, line := range []int{0, 1, 3} {
		if _, ok := merged.at(line); !ok {
			t.Errorf("line %d unanswered after the merge", line)
		}
	}
	if _, ok := merged.at(2); ok {
		t.Error("line 2 was in neither window, want still unanswered")
	}
	if !merged.partial || len(merged.lines) != 4 {
		t.Errorf("partial=%v len=%d, want a partial over 4 lines", merged.partial, len(merged.lines))
	}
}

// TestRequestFileBlame_ShortFileWindowEndToEnd runs the time-gated window
// against a real repository with the delay collapsed: a short file (no
// length gate) still posts a WINDOW answer beside the full one once the
// follow check runs.
func TestRequestFileBlame_ShortFileWindowEndToEnd(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	saved := blameWindowDelay
	blameWindowDelay = 0
	t.Cleanup(func() { blameWindowDelay = saved })

	repo := initRepo(t)
	path := filepath.Join(repo, "short.txt")
	writeFileT(t, path, strings.Repeat("line\n", 400))
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "short")

	a := newTestApp(t, repo)
	a.gitIsRepo = true
	tab := openTabAtPath(t, a, path)
	a.blameOn = true
	a.requestFileBlame(tab)
	a.blameWindowFollow()

	var win *gitBlameEvent
	deadline := time.Now().Add(10 * time.Second)
	for win == nil {
		if time.Now().After(deadline) {
			t.Fatal("no window answer within 10s")
		}
		if !a.screen.HasPendingEvent() {
			time.Sleep(time.Millisecond)
			continue
		}
		if e, ok := a.screen.PollEvent().(*gitBlameEvent); ok && e.partial {
			win = e
		}
	}
	if win.blame == nil || !win.blame.partial {
		t.Fatalf("window answer = %+v, want a partial blame", win.blame)
	}
	if b, ok := win.blame.at(0); !ok || b.Summary != "short" {
		t.Errorf("window line 0 = %+v ok=%v, want the commit", b, ok)
	}
}

// TestHandleGitBlame_FullPassWinsOverTheWindow pins the ordering of a
// two-pass request's answers, which share a seq: a window lands when
// nothing better is there, the full answer replaces it, a window that
// arrives AFTER its full answer is dropped (also when the full answer
// was "no blame"), and a failed window deletes nothing.
func TestHandleGitBlame_FullPassWinsOverTheWindow(t *testing.T) {
	a, tab := blameFixture(t)
	path := tab.Path
	full := newFileBlame(parseBlamePorcelain([]byte(blamePorcelain), blameNow))

	// The usual order: window, then full.
	a.fileBlames = nil
	a.blameSeq = map[string]int{path: 1}
	win := windowOf(2, 3)
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 1, blame: win, partial: true})
	if a.fileBlames[path] != win {
		t.Fatal("the window answer should show while the full pass runs")
	}
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 1, blame: full})
	if a.fileBlames[path] != full {
		t.Fatal("the full answer replaces the window")
	}

	// Full first: the late window must not shrink the column back.
	a.fileBlames = nil
	a.blameSeq[path] = 2
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 2, blame: full})
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 2, blame: windowOf(2, 3), partial: true})
	if a.fileBlames[path] != full {
		t.Fatal("a window arriving after its full answer must be dropped")
	}

	// A failed window deletes nothing; the full pass decides.
	a.blameSeq[path] = 3
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 3, blame: nil, partial: true})
	if a.fileBlames[path] != full {
		t.Fatal("a failed window pass must not delete the column")
	}

	// Full says "no blame", then the window lands: still no blame.
	a.blameSeq[path] = 4
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 4, blame: nil})
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 4, blame: windowOf(2, 3), partial: true})
	if a.fileBlames[path] != nil {
		t.Fatal("a window after a failed full pass must not resurrect the column")
	}
}

// TestHandleGitBlame_ParkedLineWaitsForItsPass pins the parked "Blame
// this line…" question across two passes: a window that covers the line
// answers it; one that doesn't leaves it parked for the full pass.
func TestHandleGitBlame_ParkedLineWaitsForItsPass(t *testing.T) {
	a, tab := blameFixture(t)
	path := tab.Path
	a.gitLog.open = true // reveal into an open panel; no git fork
	a.fileBlames = nil
	a.blameSeq = map[string]int{path: 1}

	a.blamePending = &blamePendingReveal{path: path, line: 0}
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 1, blame: windowOf(2, 3), partial: true})
	if a.blamePending == nil {
		t.Fatal("a window that does not cover the line must leave the question parked")
	}
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 1, blame: newFileBlame(parseBlamePorcelain([]byte(blamePorcelain), blameNow))})
	if a.blamePending != nil || !strings.HasPrefix(a.statusMsg, "1111111 ") {
		t.Fatalf("the full pass should answer it: pending=%+v flash=%q", a.blamePending, a.statusMsg)
	}

	a.blameSeq[path] = 2
	a.fileBlames = nil
	a.blamePending = &blamePendingReveal{path: path, line: 2}
	a.handleGitBlame(&gitBlameEvent{path: path, seq: 2, blame: windowOf(2, 3), partial: true})
	if a.blamePending != nil || !strings.HasPrefix(a.statusMsg, "2222222 ") {
		t.Fatalf("a window that covers the line answers at once: pending=%+v flash=%q", a.blamePending, a.statusMsg)
	}
}

// TestMenuBlameCommit_WaitsForTheRunningFullPass: with a window on
// screen and the caret outside it, the ≡ row parks the question rather
// than asking again — a new request would bump the seq and throw away
// the full pass already running, restarting the slowest part.
func TestMenuBlameCommit_WaitsForTheRunningFullPass(t *testing.T) {
	a, tab := blameFixture(t)
	a.fileBlames[tab.Path] = windowOf(2, 3)
	a.blameSeq = map[string]int{tab.Path: 7}
	tab.MoveCursorTo(editor.Position{Line: 0}, false)

	a.menuBlameCommit()
	if a.blameSeq[tab.Path] != 7 {
		t.Fatalf("seq moved to %d: the running full pass was thrown away", a.blameSeq[tab.Path])
	}
	if p := a.blamePending; p == nil || p.line != 0 {
		t.Fatalf("pending = %+v, want the caret line parked", p)
	}
	if !strings.HasPrefix(a.statusMsg, "Blaming ") {
		t.Errorf("flash = %q, want the Blaming… note", a.statusMsg)
	}
}

// TestBlameAnnotations_MarkUnansweredRuns pins the half-loaded column in
// both styles: the first row of each run the window pass has not
// answered carries a muted "…", the rest of the run stays blank, and the
// answered lines paint as usual — so the gap reads as "coming", not as
// lines with no author.
func TestBlameAnnotations_MarkUnansweredRuns(t *testing.T) {
	for _, bands := range []bool{false, true} {
		a, tab := blameFixture(t)
		a.blameBands = bands
		a.fileBlames[tab.Path] = windowOf(2, 2) // lines 0-1 and 3 unanswered
		_, out := (gitBlameSource{app: a}).Annotations(tab, a.theme, 0, 3)

		for _, line := range []int{0, 3} {
			got, ok := out[line]
			if !ok || strings.TrimSpace(got.Text) != blamePendingText || got.FG != a.theme.Muted {
				t.Errorf("bands=%v line %d = %+v (ok=%v), want a muted %q", bands, line, got, ok, blamePendingText)
			}
		}
		if got, ok := out[1]; ok {
			t.Errorf("bands=%v line 1 = %+v, want blank inside the marked run", bands, got)
		}
		if got := out[2]; !strings.Contains(got.Text, "Ada") {
			t.Errorf("bands=%v line 2 = %q, want Ada's answer", bands, got.Text)
		}
	}
}

// TestRequestFileBlame_LongFileTwoPassesEndToEnd runs the two passes
// against a real repository: a file past blameWindowAbove, blamed fresh,
// posts a WINDOW answer (the top screens, partial) and a FULL one under
// one seq, and whichever order they land in, the full answer is what
// stays.
func TestRequestFileBlame_LongFileTwoPassesEndToEnd(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo := initRepo(t)
	path := filepath.Join(repo, "long.txt")
	var sb strings.Builder
	for i := range blameWindowAbove + 200 {
		fmt.Fprintf(&sb, "line %d\n", i)
	}
	writeFileT(t, path, sb.String())
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "long")

	a := newTestApp(t, repo)
	a.gitIsRepo = true
	tab := openTabAtPath(t, a, path)
	a.blameOn = true
	a.requestFileBlame(tab)

	var got []*gitBlameEvent
	deadline := time.Now().Add(10 * time.Second)
	for len(got) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("got %d blame answers within 10s, want 2", len(got))
		}
		if !a.screen.HasPendingEvent() {
			time.Sleep(time.Millisecond)
			continue
		}
		if e, ok := a.screen.PollEvent().(*gitBlameEvent); ok {
			got = append(got, e)
		}
	}
	var win, full *gitBlameEvent
	for _, e := range got {
		if e.seq != a.blameSeq[path] {
			t.Fatalf("answer seq %d, want both under the request's %d", e.seq, a.blameSeq[path])
		}
		if e.partial {
			win = e
		} else {
			full = e
		}
	}
	if win == nil || full == nil {
		t.Fatalf("want one window and one full answer, got partial flags %v, %v", got[0].partial, got[1].partial)
	}
	if !win.blame.partial {
		t.Error("the window answer must be marked partial")
	}
	if _, ok := win.blame.at(0); !ok {
		t.Error("the window should cover the top of the file (the viewport)")
	}
	if _, ok := win.blame.at(blameWindowAbove); ok {
		t.Error("the window should not reach the far end of the file")
	}
	if b, ok := full.blame.at(blameWindowAbove + 199); !ok || full.blame.partial || b.Summary != "long" {
		t.Errorf("the full answer should cover the last line: %+v ok=%v", b, ok)
	}
	for _, e := range got {
		a.handleGitBlame(e)
	}
	if a.fileBlames[path] != full.blame {
		t.Fatal("the full answer must be what stays, whatever order they landed in")
	}
}

// blameSeqs counts the requests made so far, per file name.
func blameSeqs(a *App) map[string]int {
	out := map[string]int{}
	for path, n := range a.blameSeq {
		out[filepath.Base(path)] = n
	}
	return out
}

// TestBlame_BothPanes: with two files on the screen each is asked about once, when
// the layer comes on and when it is opened, and a change to the one beside is
// followed by its own re-blame and no one else's.
func TestBlame_BothPanes(t *testing.T) {
	a, files := besideApp(t, false)
	a.gitIsRepo = true
	t.Cleanup(a.stopBlameTimer)
	a.menuToggleBlame()
	for range 3 {
		a.blameAfterEvent()
	}
	if got := blameSeqs(a); got["f0.txt"] != 1 || got["f1.txt"] != 1 {
		t.Fatalf("switched on: %v requests, want one for each", got)
	}
	answer := func(path string) {
		a.handleGitBlame(&gitBlameEvent{path: path, seq: a.blameSeq[path],
			blame: &fileBlame{rev: a.tabByPath(path).EditRev, lines: []blameLine{{Hash: "abc", Short: "abc"}}}})
		a.blameAfterEvent()
	}
	answer(files[0])
	answer(files[1])
	if a.blameTimer != nil {
		t.Fatal("nothing changed, and a re-blame is waiting")
	}

	a.tabByPath(files[0]).InsertString("more ") // as a rename reaches a file beside
	a.blameAfterEvent()
	if a.blameTimer == nil {
		t.Fatal("the file beside changed and nobody will ask again")
	}
	a.blameAfterEvent()
	a.handleBlameTick()
	a.blameAfterEvent()
	if got := blameSeqs(a); got["f0.txt"] != 2 || got["f1.txt"] != 1 {
		t.Errorf("after a change beside: %v requests", got)
	}
	if a.blameTimer != nil {
		t.Error("asked, and the timer was armed again")
	}

	// An answer to the edited text that beats the timer (a save asks at once)
	// leaves the timer nothing to do.
	answer(files[0])
	a.tabByPath(files[0]).InsertString("more ")
	a.blameAfterEvent()
	a.requestFileBlame(a.tabByPath(files[0]))
	answer(files[0])
	a.handleBlameTick()
	if got := blameSeqs(a); got["f0.txt"] != 3 {
		t.Errorf("after a save: %v requests, want the save's and no more", got)
	}

	// A file nobody sees waits until it is shown again.
	third := filepath.Join(filepath.Dir(files[0]), "f2.txt")
	writeFileT(t, third, "text\n")
	a.openFile(third) // over f1
	a.blameAfterEvent()
	a.tabByPath(files[1]).InsertString("more ")
	a.blameAfterEvent()
	if a.blameTimer != nil {
		t.Error("a file that isn't shown is waiting to be blamed")
	}
	a.switchToTab(a.tabIndexOf(a.tabByPath(files[1])))
	a.blameAfterEvent()
	if a.blameTimer == nil {
		t.Error("back on the screen, the edited file isn't asked about")
	}

	// Nor is one forgotten that leaves the screen while its timer runs.
	a.switchToTab(a.tabIndexOf(a.tabByPath(third)))
	a.blameAfterEvent()
	a.handleBlameTick()
	a.switchToTab(a.tabIndexOf(a.tabByPath(files[1])))
	a.blameAfterEvent()
	if a.blameTimer == nil {
		t.Error("the timer ran out while the file was away, and nobody asks again")
	}
}

// TestBlameWindowFollow_TwoViewports: two places of one long file share its first
// blame, and the lines at both are asked for, one window at a time.
func TestBlameWindowFollow_TwoViewports(t *testing.T) {
	a, tab := windowFixture(t)
	paneResize(a, 140)
	a.splitEditor()
	a.split.view.ScrollY = 300
	a.requestFileBlame(tab)
	job := a.blameWins[tab.Path]
	job.born = job.born.Add(-time.Hour) // the delay is over
	a.blameWindowFollow()
	if len(job.asked) != 1 || job.asked[0][0] != 1 {
		t.Fatalf("asked %v, want the top first: that pane is worked in", job.asked)
	}
	a.handleGitBlame(&gitBlameEvent{path: tab.Path, seq: job.seq, blame: windowOf(0, 60), partial: true})
	a.blameWindowFollow()
	if len(job.asked) != 2 || job.asked[1][0] > 301 || job.asked[1][1] < 301 {
		t.Errorf("asked %v, want the lines from 301 on, which the pane beside shows", job.asked)
	}
}

// TestBeside_BlameClick: one click on an annotation of the pane beside is taken for
// that, there.
func TestBeside_BlameClick(t *testing.T) {
	a, tab := blameFixture(t)
	paneResize(a, 160)
	other := filepath.Join(a.rootDir, "b.txt")
	writeFileT(t, other, "text\n")
	a.splitEditor()
	a.openFile(other)
	a.draw()
	start, end := a.split.view.AnnotationCols()
	if start == end {
		t.Fatal("setup: no blame column in the pane beside")
	}
	caret := tab.Cursor
	x, y, _, _ := a.paneRect(false)
	pressAt(a, x+start, y)
	if a.split.right || a.activeTabPtr() != tab || tab.Cursor != caret || a.dragMode != "" {
		t.Errorf("right pane %v, caret %v, drag %q", a.split.right, tab.Cursor, a.dragMode)
	}
}
