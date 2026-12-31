// =============================================================================
// File: internal/app/mdlinks.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-22
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// mdlinks.go makes the links in a markdown PREVIEW (markdown.go) work, by
// click or from the keyboard (Tab / Shift-Tab pick one, Enter follows it).
// The editor package reports which cells carry a link and the destination
// written for it, on the spot or in a definition elsewhere on the page
// (editor/markdownlinks.go, markdownrefs.go); this file decides what
// following it means:
//
//	http(s): / mailto:  the desktop browser; copied instead when this
//	                    machine has no desktop to open one on
//	#section            scroll this preview to the heading, or to the
//	                    HTML anchor (<a name="section">) of that name;
//	                    a footnote and its mention are two of these
//	other.md#section    open it AS A PREVIEW, scrolled to the heading
//	pkg/file.go#L42     open it as source, caret on the line
//	some/folder         reveal it in the file tree
//
// House rules the shape follows:
//
//   - THE RELEASE FOLLOWS, NOT THE PRESS. The press also starts a
//     drag-select (mdselect.go), so until the button comes up nobody
//     knows which of the two it was. A drag that began on a link selects
//     its text and goes nowhere.
//
//   - A SECOND CLICK STRAIGHT AFTER A FOLLOW IS DROPPED. Double-clicking
//     links is a habit, and the second press would otherwise open the
//     browser twice, or land on whatever the NEW page has in that cell.
//     So "double-click to edit this line" works beside a link, not on it.
//
//   - READING STAYS READING. A linked markdown file opens as a preview,
//     so a book can be read chapter to chapter; Go back (Esc o, Alt+←)
//     returns to the row the reader left (navLoc.mdScroll).
//
//   - ONLY WEB AND MAIL SCHEMES LEAVE CED. `open` will launch whatever
//     app claims a scheme, and a document is not the user: one click on
//     innocent-looking text must not be able to start an arbitrary
//     program, file: URLs included.
//
//   - THE KEYBOARD PICKS, THEN FOLLOWS. Tab walks the links from what is
//     on screen; Enter follows only a pick the reader can SEE and
//     otherwise keeps its own meaning, leaving the preview. The status bar
//     says where the pick goes, since a keyboard has no hover.
//
//   - A LINK NEVER CREATES A FILE. openFile treats a missing path as a
//     new file, so a dead link has to be refused here, by name.

package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rohanthewiz/ced/internal/editor"
)

// mdLinkState is the click in progress: the destination under the press
// ("" for none), and where and when the last link was followed.
type mdLinkState struct {
	pressed  string
	followed clickRecord
}

// mdLinkSchemeRe matches a leading URL scheme. Two characters at least,
// so a Windows-style "C:\notes.md" is not taken for one.
var mdLinkSchemeRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]+):`)

// mdLineFragRe matches GitHub's line fragments: L42, L42-L50, L42C7.
var mdLineFragRe = regexp.MustCompile(`^L(\d+)`)

// mdLinkAt returns the destination of the preview link under a screen
// cell, or "". The cell must be ON the link: mdSelPosAt's clamping, right
// for a drag, would make the blank run after a link clickable.
func (a *App) mdLinkAt(x, y int) string {
	t := a.markdownTab()
	ex, ey, ew, eh := a.editorRect()
	if t == nil || x < ex || x >= ex+ew || y < ey || y >= ey+eh {
		return ""
	}
	rows := a.markdownRows(t)
	row := t.MDScroll + y - ey
	if row < 0 || row >= len(rows) {
		return ""
	}
	// Column 0 is the cell after the preview's margin.
	left, _ := t.MDLayout(ew)
	col := x - ex - left
	if rows[row].PictureCovers(col) {
		return rows[row].Picture.Dest // an image is as good as its label
	}
	l, _ := rows[row].LinkAt(col)
	return l.Dest
}

// mdLinkPress is the preview press's link half: it notes the link under
// the pointer for the release to follow. It claims the press only when it
// is the second click of a double-click whose first one followed a link.
func (a *App) mdLinkPress(x, y int, now time.Time) bool {
	f := a.mdLink.followed
	a.mdLink = mdLinkState{}
	if f.x == x && f.y == y && now.Sub(f.when) < doubleClickMs {
		a.mdSelClear()
		return true
	}
	a.mdLink.pressed = a.mdLinkAt(x, y)
	return false
}

// mdLinkRelease follows the pressed link when the button comes up still
// on it with nothing selected — a click, not a drag.
func (a *App) mdLinkRelease(x, y int) {
	dest := a.mdLink.pressed
	a.mdLink.pressed = ""
	if dest == "" || a.mdSelLive() || a.mdLinkAt(x, y) != dest {
		return
	}
	a.mdLink.followed = clickRecord{x: x, y: y, when: time.Now()}
	a.lastClick = clickRecord{}
	a.mdSelClear()
	a.followMarkdownLink(a.markdownTab(), dest)
}

// mdLinkStep is Tab / Shift-Tab: pick the next or previous link of t's
// preview. A drag selection goes, so the page never shows two highlights,
// and so does a flash, which would cover the pick's status-bar line.
func (a *App) mdLinkStep(t *editor.Tab, dir int) {
	_, _, _, eh := a.editorRect()
	if !t.MDPickLink(a.markdownRows(t), eh, dir) {
		a.flash("No links in this preview")
		return
	}
	a.mdSelClear()
	a.statusMsg = ""
}

// mdLinkPicked is the link picked on the preview in front of the user, if
// any of it is on screen.
func (a *App) mdLinkPicked() (editor.MDLinkStop, bool) {
	_, _, _, eh := a.editorRect()
	return a.markdownTab().MDPickedLink(eh)
}

// mdLinkFollowPicked is Enter's first refusal: follow the picked link,
// reporting false when there is none. The pick stays, so Go back returns
// to it and Tab carries on down the page from there.
func (a *App) mdLinkFollowPicked() bool {
	l, ok := a.mdLinkPicked()
	if ok {
		a.followMarkdownLink(a.markdownTab(), l.Dest)
	}
	return ok
}

// mdLinkUnpick is Esc's side effect. Only a pick on screen goes: "Esc o"
// begins with the same key, and after a jump down the page it must find
// the pick it is going back to.
func (a *App) mdLinkUnpick() {
	if _, ok := a.mdLinkPicked(); ok {
		a.markdownTab().MDUnpickLink()
	}
}

// mdLinkStatus is the status bar's line about the picked link, "" without
// one. It is derived each frame rather than flashed: a flash runs on for
// its three seconds after the pick is gone, promising an Enter that by
// then leaves the preview.
func (a *App) mdLinkStatus() string {
	l, ok := a.mdLinkPicked()
	if !ok {
		return ""
	}
	return fmt.Sprintf("Link %d/%d  ·  enter: %s  ·  esc clears", l.N, l.Total, mdLinkTipText(l.Dest))
}

// followMarkdownLink acts on a link found in t's preview. See the file
// header for the table of outcomes.
func (a *App) followMarkdownLink(t *editor.Tab, dest string) {
	if t == nil || dest == "" {
		return
	}
	// The summary of a collapsible block opens or closes it, in place.
	if t.ToggleMDFold(dest) {
		return
	}
	if m := mdLinkSchemeRe.FindStringSubmatch(dest); m != nil {
		a.openMarkdownURL(strings.ToLower(m[1]), dest)
		return
	}
	path, frag := splitMarkdownLink(dest)
	target := t.Path
	if path != "" {
		target = a.resolveMarkdownPath(t.Path, path)
	}
	if target == t.Path {
		a.jumpInMarkdown(t, frag)
		return
	}
	a.openMarkdownTarget(target, frag)
}

// openMarkdownURL hands a web or mail link to the desktop. Over SSH to a
// machine with no desktop the link is copied instead: OSC 52 reaches the
// user's own clipboard, and their own browser is where they want it.
func (a *App) openMarkdownURL(scheme, dest string) {
	switch scheme {
	case "http", "https", "mailto":
	default:
		a.flash("ced doesn't open " + scheme + ": links — " + dest)
		return
	}
	if _, reason := browserArgv(dest); reason != "" {
		a.chatCopy(dest, "No desktop session here — link")
		return
	}
	a.openReceiptLink(dest)
}

// splitMarkdownLink separates a relative destination into its file path
// and its fragment, both percent-decoded. A ?query means nothing to a
// file on disk ("logo.png?raw=true") and is dropped. A bad escape leaves
// the text as written, since a literal % in a file name is legal.
func splitMarkdownLink(dest string) (path, frag string) {
	path, frag, _ = strings.Cut(dest, "#")
	path, _, _ = strings.Cut(path, "?")
	if p, err := url.PathUnescape(path); err == nil {
		path = p
	}
	if f, err := url.PathUnescape(frag); err == nil {
		frag = f
	}
	return path, frag
}

// resolveMarkdownPath turns a link's path into an absolute one. Relative
// paths are relative to the DOCUMENT, not the project. A leading / means
// the top of the document's repository, GitHub's reading, and only when
// nothing is there the filesystem's own root.
func (a *App) resolveMarkdownPath(docPath, link string) string {
	dir := filepath.Dir(docPath)
	if !strings.HasPrefix(link, "/") {
		return filepath.Join(dir, link)
	}
	inRepo := filepath.Join(a.markdownRepoRoot(dir), link)
	if _, err := os.Stat(inRepo); err != nil {
		if _, err := os.Stat(link); err == nil {
			return filepath.Clean(link)
		}
	}
	return inRepo
}

// markdownRepoRoot walks up from dir to the nearest folder holding a .git
// (a file in a worktree), falling back to the project root. The walk is
// needed because the document may belong to another repository than the
// one ced has open.
func (a *App) markdownRepoRoot(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if d == filepath.Dir(d) {
			return a.copyToRoot()
		}
	}
}

// jumpInMarkdown scrolls the preview already on screen to a fragment and
// files the departure in the navigation history. openFile can't do that
// here: it records changes of FILE, and this moves within one.
func (a *App) jumpInMarkdown(t *editor.Tab, frag string) {
	from, ok := a.currentNavLoc()
	if a.scrollMarkdownTo(t, frag) && ok {
		a.recordNav(from)
	}
}

// scrollMarkdownTo puts what a fragment names at the top of the pane and
// reports whether it exists, saying so when it doesn't. An empty fragment
// and "#top" mean the start of the document, as in a browser — unless
// something on the page really is called Top.
func (a *App) scrollMarkdownTo(t *editor.Tab, frag string) bool {
	row, ok := editor.MDRowForAnchor(a.markdownRows(t), frag)
	if label, back := strings.CutPrefix("#"+frag, editor.MDNoteBackPrefix); back && !ok {
		a.flash("Nothing on this page mentions note " + label)
		return false
	}
	if !ok && frag != "" && !strings.EqualFold(frag, "top") {
		a.flash("No heading or anchor #" + frag + " in " + t.DisplayName())
		return false
	}
	t.MDScrollTo(row)
	return true
}

// openMarkdownTarget opens a linked file or folder.
func (a *App) openMarkdownTarget(path, frag string) {
	if a.bookFollowLink(path, frag) {
		return
	}
	// An open tab needs no file behind it: its buffer is there even when
	// the file has been deleted (gotoNavLoc's rule).
	if !a.hasTabForPath(path) {
		info, err := os.Stat(path)
		switch {
		case err != nil:
			a.flash("Link target not found: " + a.relativePathFor(path))
			return
		case info.IsDir():
			a.RevealPath(path)
			return
		case !info.Mode().IsRegular():
			// Reading a fifo with no writer would block the main loop
			// for good (resolveOpenPath's rule).
			a.flash(a.relativePathFor(path) + " is not a regular file")
			return
		}
	}
	a.openFile(path)
	t := a.activeTabPtr()
	if t == nil || t.Path != path {
		return // refused (binary, too big), and openFile said why
	}
	if t.MarkdownCapable() {
		t.SetMarkdownView(true)
		if frag != "" {
			a.scrollMarkdownTo(t, frag)
		}
		return
	}
	if m := mdLineFragRe.FindStringSubmatch(frag); m != nil && !t.IsImage() {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			t.MoveCursorTo(editor.Position{Line: n - 1}, false) // clamps
			t.MarkJump()
		}
	}
}

// mdLinkTips labels the links on screen for the hover layer
// (buttontip.go), one entry per visible run.
func (a *App) mdLinkTips() []buttonTip {
	t := a.markdownTab()
	if t == nil {
		return nil
	}
	rows := a.markdownRows(t)
	ex, ey, ew, eh := a.editorRect()
	left, _ := t.MDLayout(ew)
	var tips []buttonTip
	for i := 0; i < eh && t.MDScroll+i < len(rows); i++ {
		tip := func(start, end int, dest, keys string) {
			x := ex + left + start
			if w := min(end-start, ex+ew-x); w > 0 {
				tips = append(tips, buttonTip{rect: btnRect{x: x, y: ey + i, w: w},
					text: []string{mdLinkTipText(dest)}, keys: keys})
			}
		}
		row := rows[t.MDScroll+i]
		for _, l := range row.Links {
			tip(l.Start, l.End, l.Dest, "Tab, then Enter")
		}
		if p := row.Picture; p != nil { // Tab stops at its label
			tip(row.PictureCol, row.PictureCol+p.Cols, p.Dest, "")
		}
	}
	return tips
}

// mdLinkTipText says what following a link will do.
func mdLinkTipText(dest string) string {
	if label, ok := strings.CutPrefix(dest, editor.MDNotePrefix); ok {
		return "Go to note " + mdNoteLabel(label)
	}
	if label, ok := strings.CutPrefix(dest, editor.MDNoteBackPrefix); ok {
		return "Back to where note " + mdNoteLabel(label) + " is mentioned"
	}
	if strings.HasPrefix(dest, "#") {
		return "Jump to " + dest
	}
	if strings.HasPrefix(dest, editor.MDFoldPrefix) {
		return "Show or hide this block"
	}
	return "Open " + dest
}

// mdNoteLabel is a footnote's label as a destination spells it, decoded.
func mdNoteLabel(escaped string) string {
	if s, err := url.PathUnescape(escaped); err == nil {
		return s
	}
	return escaped
}
