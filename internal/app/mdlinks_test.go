// =============================================================================
// File: internal/app/mdlinks_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-22
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// mdLinkCell finds the first cell of the visible preview link to dest.
func mdLinkCell(t *testing.T, a *App, dest string) (x, y int) {
	t.Helper()
	a.draw()
	tab := a.markdownTab()
	if tab == nil {
		t.Fatal("no preview is up")
	}
	ex, ey, _, eh := a.editorRect()
	rows := a.markdownRows(tab)
	for i := 0; i < eh && tab.MDScroll+i < len(rows); i++ {
		for _, l := range rows[tab.MDScroll+i].Links {
			if l.Dest == dest {
				return ex + 1 + l.Start, ey + i
			}
		}
	}
	t.Fatalf("no link to %q on screen", dest)
	return 0, 0
}

// clickMDLink clicks the preview link to dest through handleMouse.
func clickMDLink(t *testing.T, a *App, dest string) {
	t.Helper()
	x, y := mdLinkCell(t, a, dest)
	mdDrag(a, x, y, x, y)
}

// writeFileAt writes a file under dir, making its folders.
func writeFileAt(t *testing.T, dir, rel, body string) string {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// previewDoc opens src as doc.md and turns its preview on.
func previewDoc(t *testing.T, src string) *App {
	t.Helper()
	a := newTestApp(t, t.TempDir())
	openMD(t, a, "doc.md", src)
	a.toggleMarkdownView()
	return a
}

// longDoc is a table of contents over enough prose to need scrolling.
func longDoc() string {
	return "- [Far](#far-section)\n\n" + strings.Repeat("filler\n\n", 80) +
		"## Far section\n\n" + strings.Repeat("after\n\n", 80)
}

// TestMDLink_ClickOpensMarkdownAsPreviewAndBackReturns pins the request:
// a chapter link in a book's README opens that chapter rendered, and Go
// back returns to the page that linked it.
func TestMDLink_ClickOpensMarkdownAsPreviewAndBackReturns(t *testing.T) {
	a := previewDoc(t, "1. [The script](book/01.md)\n")
	doc := a.activeTabPtr().Path
	target := writeFileAt(t, a.rootDir, "book/01.md", "# One\n")

	clickMDLink(t, a, "book/01.md")
	if tab := a.markdownTab(); tab == nil || tab.Path != target {
		t.Fatalf("active = %q, want a preview of %q", a.activeTabPtr().Path, target)
	}
	a.navBack()
	if tab := a.markdownTab(); tab == nil || tab.Path != doc {
		t.Errorf("Go back landed on %q, want the preview of %q", a.activeTabPtr().Path, doc)
	}
}

// TestMDLink_ImageOpensItsTab pins the way from "▣ alt" to the picture: a
// click opens the image tab, and Go back returns to the page.
func TestMDLink_ImageOpensItsTab(t *testing.T) {
	a := previewDoc(t, "The plan: ![floor plan](img/plan.png)\n")
	doc := a.activeTabPtr().Path
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	target := writeFileAt(t, a.rootDir, "img/plan.png", img.String())

	clickMDLink(t, a, "img/plan.png")
	if tab := a.activeTabPtr(); tab.Path != target || !tab.IsImage() {
		t.Fatalf("active = %q, image %v, want the picture", tab.Path, tab.IsImage())
	}
	a.navBack()
	if tab := a.markdownTab(); tab == nil || tab.Path != doc {
		t.Errorf("Go back landed on %q, want the preview", a.activeTabPtr().Path)
	}
}

// TestMDLink_RelativeToTheDocument pins that ../ resolves against the
// file holding the link, not the project root.
func TestMDLink_RelativeToTheDocument(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	target := writeFileAt(t, a.rootDir, "docs/LANGUAGE.md", "# L\n")
	writeFileAt(t, a.rootDir, "docs/book/README.md", "")
	openMD(t, a, "docs/book/README.md", "[ref](../LANGUAGE.md)\n")
	a.toggleMarkdownView()

	clickMDLink(t, a, "../LANGUAGE.md")
	if got := a.activeTabPtr().Path; got != target {
		t.Errorf("opened %q, want %q", got, target)
	}
}

// TestMDLink_AnchorScrollsAndBackRestoresTheRow pins in-page links: the
// heading goes to the top of the pane, and Go back restores the scroll.
func TestMDLink_AnchorScrollsAndBackRestoresTheRow(t *testing.T) {
	a := previewDoc(t, longDoc())
	clickMDLink(t, a, "#far-section")
	a.draw()

	tab := a.markdownTab()
	if got := string(a.markdownRows(tab)[tab.MDScroll].Runes); got != "Far section" {
		t.Fatalf("top row = %q, want the heading", got)
	}
	a.navBack()
	a.draw()
	if tab.MDScroll != 0 {
		t.Errorf("Go back left the scroll at %d", tab.MDScroll)
	}
}

// TestMDLink_ReferenceToAnHTMLAnchor pins both halves of N-157 together:
// a link defined at the foot of the page, by click and by Tab + Enter, to
// a place only an <a name> marks.
func TestMDLink_ReferenceToAnHTMLAnchor(t *testing.T) {
	src := "See [the notes][n].\n\n" + strings.Repeat("filler\n\n", 80) +
		"<a name=\"Far_Notes\"></a>\n\nFar text\n\n" + strings.Repeat("after\n\n", 80) +
		"[n]: #far_notes\n"
	for name, follow := range map[string]func(*App){
		"click": func(a *App) { clickMDLink(t, a, "#far_notes") },
		"keys":  func(a *App) { pressKey(a, tcell.KeyTab); pressKey(a, tcell.KeyEnter) },
	} {
		a := previewDoc(t, src)
		a.draw()
		follow(a)
		a.draw()
		tab := a.markdownTab()
		if tab == nil {
			t.Fatalf("%s left the preview", name)
		}
		if got := string(a.markdownRows(tab)[tab.MDScroll].Runes); got != "Far text" {
			t.Errorf("%s: top row is %q, want the anchored text (status %q)", name, got, a.statusMsg)
		}
	}
}

// TestMDLink_FootnoteThereAndBack drives a footnote with the mouse: down to
// the note, back up by the note's own mark, and a note nothing mentions says
// so instead of jumping.
func TestMDLink_FootnoteThereAndBack(t *testing.T) {
	filler := strings.Repeat("filler\n\n", 60)
	a := previewDoc(t, "top\n\nfast[^1].\n\n"+filler+"[^1]: On an M1.\n\n[^2]: Orphan.\n\n"+filler)
	tab := a.markdownTab()
	clickMDLink(t, a, "#fn:1")
	if got := strings.TrimSpace(string(a.markdownRows(tab)[tab.MDScroll].Runes)); got != "[1] On an M1." {
		t.Fatalf("the mark went to %q", got)
	}
	a.mdLink = mdLinkState{} // not the second half of a double-click
	clickMDLink(t, a, "#fnref:1")
	if got := strings.TrimSpace(string(a.markdownRows(tab)[tab.MDScroll].Runes)); got != "fast[1]." {
		t.Errorf("the note's mark went back to %q", got)
	}
	at := tab.MDScroll
	a.followMarkdownLink(tab, "#fnref:2")
	if tab.MDScroll != at || !strings.Contains(a.statusMsg, "mentions note 2") {
		t.Errorf("an orphan's mark: scroll %d → %d, flash %q", at, tab.MDScroll, a.statusMsg)
	}
	for dest, want := range map[string]string{
		"#fn:b%25": "Go to note b%", "#fnref:1": "Back to where note 1 is mentioned", "#x": "Jump to #x",
	} {
		if got := mdLinkTipText(dest); got != want {
			t.Errorf("label for %s = %q, want %q", dest, got, want)
		}
	}
}

// TestMDLink_FileWithAnchor pins the combined form, on a file that was
// not open yet: the fragment beats the preview's own opening scroll.
func TestMDLink_FileWithAnchor(t *testing.T) {
	a := previewDoc(t, "[x](other.md#far-section)\n")
	writeFileAt(t, a.rootDir, "other.md", longDoc())
	clickMDLink(t, a, "other.md#far-section")
	a.draw()
	tab := a.markdownTab()
	if tab == nil || string(a.markdownRows(tab)[tab.MDScroll].Runes) != "Far section" {
		t.Error("the preview did not open on the linked section")
	}
}

// TestMDLink_SourceFileLandsOnTheLine pins GitHub's #L fragment.
func TestMDLink_SourceFileLandsOnTheLine(t *testing.T) {
	a := previewDoc(t, "[code](main.go#L3-L4)\n")
	target := writeFileAt(t, a.rootDir, "main.go", "package main\n\nfunc main() {\n}\n")
	clickMDLink(t, a, "main.go#L3-L4")
	tab := a.activeTabPtr()
	if tab.Path != target || tab.Cursor.Line != 2 {
		t.Errorf("landed on %q line %d, want %q line 2", tab.Path, tab.Cursor.Line, target)
	}
}

// TestMDLink_WebLinkOpensTheBrowserOnce pins the web branch, and that a
// double-click neither opens it twice nor leaves the preview.
func TestMDLink_WebLinkOpensTheBrowserOnce(t *testing.T) {
	// The seams go in AFTER the app: newTestApp pins its own.
	a := previewDoc(t, "[site](https://a.dev)\n")
	withHost(t, "darwin", nil)
	calls := recordHostRun(t, "", nil)

	clickMDLink(t, a, "https://a.dev")
	clickMDLink(t, a, "https://a.dev")
	if got := strings.Join(nextHostCall(t, calls).argv, " "); got != "open https://a.dev" {
		t.Errorf("argv = %q", got)
	}
	if a.markdownTab() == nil {
		t.Error("the double-click left the preview")
	}
	if a.mdLink.pressed != "" {
		t.Error("the second click armed another follow")
	}
	select {
	case c := <-calls:
		t.Errorf("a second command ran: %v", c.argv)
	default:
	}
}

// TestMDLink_NoDesktopCopiesTheLink pins the SSH fallback.
func TestMDLink_NoDesktopCopiesTheLink(t *testing.T) {
	a := previewDoc(t, "[site](https://a.dev)\n")
	withHost(t, "linux", nil)
	got := recordCopies(t)
	clickMDLink(t, a, "https://a.dev")
	if *got != "https://a.dev" || !strings.Contains(a.statusMsg, "copied") {
		t.Errorf("copied %q, flashed %q", *got, a.statusMsg)
	}
}

// TestMDLink_RefusalsSayWhyAndChangeNothing pins the dead ends: a missing
// file is never created, and only web and mail schemes reach the desktop.
func TestMDLink_RefusalsSayWhyAndChangeNothing(t *testing.T) {
	for dest, want := range map[string]string{
		"gone.md":             "not found: gone.md",
		"#nowhere":            "No heading or anchor #nowhere",
		"file:///bin/ls":      "doesn't open file: links",
		"vscode://x/y":        "doesn't open vscode: links",
		"javascript:alert(1)": "doesn't open javascript: links",
	} {
		a := previewDoc(t, "[x]("+dest+")\n")
		withHost(t, "darwin", nil)
		calls := recordHostRun(t, "", nil)
		clickMDLink(t, a, dest)
		select {
		case c := <-calls:
			t.Errorf("%s ran %v", dest, c.argv)
		default:
		}
		if !strings.Contains(a.statusMsg, want) {
			t.Errorf("%s flashed %q, want %q", dest, a.statusMsg, want)
		}
		if len(a.tabs) != 1 || a.hasNavBack() {
			t.Errorf("%s: tabs=%d back=%v, want nothing changed", dest, len(a.tabs), a.hasNavBack())
		}
	}
}

// TestMDLink_DragSelectsInsteadOfFollowing pins that link text can still
// be copied: a drag that starts on a link is a selection.
func TestMDLink_DragSelectsInsteadOfFollowing(t *testing.T) {
	a := previewDoc(t, "[label](other.md)\n")
	writeFileAt(t, a.rootDir, "other.md", "# O\n")
	got := recordCopies(t)
	x, y := mdLinkCell(t, a, "other.md")
	mdDrag(a, x, y, x+3, y)
	if *got != "lab" || len(a.tabs) != 1 {
		t.Errorf("copied %q with %d tabs, want a selection and no jump", *got, len(a.tabs))
	}
}

// TestMDLink_FolderIsRevealed pins the folder branch.
func TestMDLink_FolderIsRevealed(t *testing.T) {
	root := t.TempDir()
	writeFileAt(t, root, "docs/a.txt", "a")
	a := newTestApp(t, root)
	openMD(t, a, "doc.md", "[docs](docs/)\n")
	a.toggleMarkdownView()
	clickMDLink(t, a, "docs/")
	if !a.treeFocus || len(a.tabs) != 1 {
		t.Errorf("treeFocus=%v tabs=%d, want the folder shown in the tree", a.treeFocus, len(a.tabs))
	}
}

// TestMDLink_BlameDoesNotClaimTheClick pins that the blame column, which a
// preview doesn't draw, no longer swallows presses over rendered text.
func TestMDLink_BlameDoesNotClaimTheClick(t *testing.T) {
	a := previewDoc(t, "text\n")
	a.blameOn = true
	ex, ey, _, _ := a.editorRect()
	for x := ex; x < ex+40; x++ {
		if a.blameColumnPress(x, ey) {
			t.Fatalf("blame claimed a preview press at column %d", x-ex)
		}
	}
}

// TestSplitMarkdownLink pins decoding and the dropped query.
func TestSplitMarkdownLink(t *testing.T) {
	cases := map[string][2]string{
		"a.md":               {"a.md", ""},
		"a.md#b-c":           {"a.md", "b-c"},
		"#b":                 {"", "b"},
		"my%20notes.md":      {"my notes.md", ""},
		"i.png?raw=true":     {"i.png", ""},
		"100%.md":            {"100%.md", ""},
		"a.md#%C3%BCber-uns": {"a.md", "über-uns"},
	}
	for dest, want := range cases {
		if p, f := splitMarkdownLink(dest); p != want[0] || f != want[1] {
			t.Errorf("splitMarkdownLink(%q) = %q, %q, want %v", dest, p, f, want)
		}
	}
}

// TestResolveMarkdownPath_LeadingSlashIsTheRepository pins GitHub's
// reading of "/docs/x.md", in a repository ced does not have open.
func TestResolveMarkdownPath_LeadingSlashIsTheRepository(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := writeFileAt(t, repo, "docs/x.md", "")
	doc := filepath.Join(repo, "docs", "book", "README.md")
	if got := a.resolveMarkdownPath(doc, "/docs/x.md"); got != want {
		t.Errorf("resolved %q, want %q", got, want)
	}
	// Nothing there in the repository: the filesystem's own root.
	if got := a.resolveMarkdownPath(doc, want); got != want {
		t.Errorf("absolute path resolved to %q, want %q", got, want)
	}
}

// TestMDLinkTips_ShowTheDestination pins the hover label over a link.
func TestMDLinkTips_ShowTheDestination(t *testing.T) {
	a := previewDoc(t, "[site](https://a.dev) and [here](#top)\n")
	for dest, want := range map[string]string{"https://a.dev": "Open https://a.dev", "#top": "Jump to #top"} {
		x, y := mdLinkCell(t, a, dest)
		tip, ok := a.buttonTipAt(x, y)
		if !ok || tip.text[0] != want {
			t.Errorf("tip over %s = %v %v, want %q", dest, tip.text, ok, want)
		}
	}
	a.toggleMarkdownView()
	if tips := a.mdLinkTips(); tips != nil {
		t.Errorf("source view still labels links: %v", tips)
	}
}

// TestNavBack_ReopensAClosedPreviewAsPreview pins the other half of
// navLoc's preview fields: a tab closed since comes back rendered.
func TestNavBack_ReopensAClosedPreviewAsPreview(t *testing.T) {
	a := previewDoc(t, "[x](other.md)\n")
	doc := a.activeTabPtr().Path
	writeFileAt(t, a.rootDir, "other.md", "# O\n")
	clickMDLink(t, a, "other.md")
	a.closeTab(0)
	a.navBack()
	if tab := a.markdownTab(); tab == nil || tab.Path != doc {
		t.Error("the closed preview did not come back as a preview")
	}
	// Esc-o is the reader's door back, so it must work from a preview.
	a.navForward()
	a.handleKey(tcell.NewEventKey(tcell.KeyLeft, 0, tcell.ModAlt))
	if tab := a.markdownTab(); tab == nil || tab.Path != doc {
		t.Error("Alt+← did not go back from inside a preview")
	}
}

// pressKey sends a plain key through handleKey and redraws.
func pressKey(a *App, k tcell.Key) {
	a.handleKey(tcell.NewEventKey(k, 0, tcell.ModNone))
	a.draw()
}

// pickedDest is the picked link's destination, "" for none.
func pickedDest(a *App) string {
	l, _ := a.mdLinkPicked()
	return l.Dest
}

// TestMDLinkKeys_TabPicksEnterFollows pins the keyboard way in: Tab and
// Shift-Tab walk the links, Enter opens the picked one, and Go back finds
// it still picked, so the next Tab carries on down the page.
func TestMDLinkKeys_TabPicksEnterFollows(t *testing.T) {
	a := previewDoc(t, "1. [One](one.md)\n2. [Two](two.md)\n3. [Three](three.md)\n")
	doc := a.activeTabPtr().Path
	target := writeFileAt(t, a.rootDir, "two.md", "# Two\n\n[up](doc.md)\n")
	a.draw()

	for i, step := range []struct {
		key  tcell.Key
		want string
	}{{tcell.KeyTab, "one.md"}, {tcell.KeyBacktab, "three.md"}, {tcell.KeyTab, "one.md"}, {tcell.KeyTab, "two.md"}} {
		if pressKey(a, step.key); pickedDest(a) != step.want {
			t.Fatalf("step %d picked %q, want %q", i, pickedDest(a), step.want)
		}
	}
	pressKey(a, tcell.KeyEnter)
	if tab := a.markdownTab(); tab == nil || tab.Path != target {
		t.Fatalf("Enter landed on %q, want a preview of %q", a.activeTabPtr().Path, target)
	}
	if got := pickedDest(a); got != "" {
		t.Errorf("the new page opened with %q picked", got)
	}
	// Esc o, the way back a keyboard user takes: its Esc must not cost
	// the pick on the page being returned to.
	pressKey(a, tcell.KeyEsc)
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'o', tcell.ModNone))
	a.draw()
	if tab := a.markdownTab(); tab == nil || tab.Path != doc || pickedDest(a) != "two.md" {
		t.Fatalf("Go back: on %q with %q picked, want %q with two.md", a.activeTabPtr().Path, pickedDest(a), doc)
	}
	if pressKey(a, tcell.KeyTab); pickedDest(a) != "three.md" {
		t.Errorf("Tab after going back picked %q, want three.md", pickedDest(a))
	}
}

// TestMDLinkKeys_InPageJumpKeepsThePick pins the same on one page: the
// jump scrolls the pick away, and Esc o brings both back.
func TestMDLinkKeys_InPageJumpKeepsThePick(t *testing.T) {
	a := previewDoc(t, longDoc())
	a.draw()
	pressKey(a, tcell.KeyTab)
	pressKey(a, tcell.KeyEnter)
	tab := a.markdownTab()
	if tab == nil || string(a.markdownRows(tab)[tab.MDScroll].Runes) != "Far section" {
		t.Fatal("Enter did not jump to the section")
	}
	pressKey(a, tcell.KeyEsc)
	a.handleKey(tcell.NewEventKey(tcell.KeyRune, 'o', tcell.ModNone))
	a.draw()
	if tab.MDScroll != 0 || pickedDest(a) != "#far-section" {
		t.Errorf("back at scroll %d with %q picked", tab.MDScroll, pickedDest(a))
	}
}

// TestMDLinkKeys_EnterYieldsOnlyToAVisiblePick pins Enter's own meaning:
// with nothing picked, or the pick dropped or scrolled away, it leaves the
// preview exactly as it always did.
func TestMDLinkKeys_EnterYieldsOnlyToAVisiblePick(t *testing.T) {
	for name, before := range map[string]func(*App){
		"nothing picked": func(a *App) {},
		"esc":            func(a *App) { pressKey(a, tcell.KeyTab); pressKey(a, tcell.KeyEsc) },
		"scrolled away":  func(a *App) { pressKey(a, tcell.KeyTab); pressKey(a, tcell.KeyEnd) },
		"clicked beside": func(a *App) {
			pressKey(a, tcell.KeyTab)
			ex, ey, _, _ := a.editorRect()
			mdDrag(a, ex+20, ey+4, ex+20, ey+4)
		},
	} {
		a := previewDoc(t, longDoc())
		a.draw()
		before(a)
		if got := pickedDest(a); got != "" {
			t.Errorf("%s: %q is still picked", name, got)
		}
		pressKey(a, tcell.KeyEnter)
		if a.markdownTab() != nil {
			t.Errorf("%s: Enter did not leave the preview", name)
		}
	}
}

// TestMDLinkKeys_ThePickShows pins what the reader sees: the link's own
// cells reversed and no others, and a status line that names the
// destination for as long as the pick lasts, over any flash.
func TestMDLinkKeys_ThePickShows(t *testing.T) {
	a := previewDoc(t, "see [site](https://a.dev) now\n")
	x, y := mdLinkCell(t, a, "https://a.dev")
	reversed := func(x int) bool {
		_, _, st, _ := a.screen.GetContent(x, y)
		_, _, attrs := st.Decompose()
		return attrs&tcell.AttrReverse != 0
	}
	a.flash("something else")
	pressKey(a, tcell.KeyTab)
	if !reversed(x) || !reversed(x+3) || reversed(x-1) || reversed(x+4) {
		t.Error("the pick is not drawn on exactly the link's cells")
	}
	if got := a.statusLeftSegments()[0].text; got != " Link 1/1  ·  enter: Open https://a.dev  ·  esc clears" {
		t.Errorf("status = %q", got)
	}
	pressKey(a, tcell.KeyEsc)
	if reversed(x) || strings.Contains(a.statusLeftSegments()[0].text, "Link") {
		t.Error("Esc left the pick on screen")
	}
	if a.markdownTab() == nil {
		t.Error("Esc left the preview")
	}
}

// TestMDLinkKeys_NoLinksSaysSo pins the empty case.
func TestMDLinkKeys_NoLinksSaysSo(t *testing.T) {
	a := previewDoc(t, "plain\n")
	a.draw()
	pressKey(a, tcell.KeyTab)
	if a.statusMsg != "No links in this preview" || a.activeTabPtr().Buffer.Lines[0] != "plain" {
		t.Errorf("flashed %q over %q", a.statusMsg, a.activeTabPtr().Buffer.Lines[0])
	}
}
