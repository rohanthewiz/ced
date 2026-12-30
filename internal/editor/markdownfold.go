// =============================================================================
// File: internal/editor/markdownfold.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdownfold.go draws GitHub's collapsible block as one:
//
//	<details>                      ▸ Answers          ← closed
//	<summary>Answers</summary>
//	                               ▾ Answers          ← open
//	…any markdown…
//	                               …any markdown…
//	</details>
//
// It is the one piece of HTML with a meaning a reader needs: the author
// put the answers to an exercise in there so they would NOT be seen yet.
// Drawing the tags as text and the answers under them gives that away.
//
// The walk stays flat (markdownblocks.go). An open fold emits its summary
// and lets the walk carry on into the body, whose closing tag then draws
// nothing; a closed one jumps past the closing tag. Nesting needs no case
// of its own.
//
// The summary row is a LINK, to an address only ced understands
// (MDFoldPrefix). That buys the click, the Tab stop, the picked-link
// highlight and the hover label from markdownlinks.go for free, and the
// app has one more destination to act on.
//
// STRICT, as mdLinkDef is: a block that isn't exactly one of the shapes
// above, or is never closed, is drawn as written. Folding away text by
// mistake is worse than showing a tag.

package editor

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// MDFoldPrefix starts the destination of a fold's summary; the source line
// of its <details> tag follows. Shaped like a URL scheme so no relative
// path can be mistaken for one.
const MDFoldPrefix = "ced-fold:"

// mdMaxSummaryLines bounds how far down a <summary> may close.
const mdMaxSummaryLines = 10

var (
	mdDetailsRe = regexp.MustCompile(`(?i)^ {0,3}<details((?:\s[^<>]*)?)>\s*(.*)$`)
	mdSummaryRe = regexp.MustCompile(`(?is)^<summary(?:\s[^<>]*)?>(.*?)</summary>\s*$`)
	mdOpenRe    = regexp.MustCompile(`(?i)(?:^|\s)open(?:\s|=|$)`)
)

// mdFold is a parsed block: body is its first line, end its closing tag's.
type mdFold struct {
	label     string
	open      bool // the author's own <details open>
	body, end int
}

// mdFoldAt parses the fold opening at lines[i].
func mdFoldAt(lines []string, i int) (mdFold, bool) {
	m := mdDetailsRe.FindStringSubmatch(lines[i])
	if m == nil {
		return mdFold{}, false
	}
	f := mdFold{label: "Details", open: mdOpenRe.MatchString(m[1]), body: i + 1}
	// The summary may share the tag's line, follow it, or span several.
	text, j := strings.TrimSpace(m[2]), i
	if text == "" && i+1 < len(lines) {
		if next := strings.TrimSpace(lines[i+1]); strings.HasPrefix(strings.ToLower(next), "<summary") {
			text, j = next, i+1
		}
	}
	if text != "" {
		for k := 0; k < mdMaxSummaryLines && j+1 < len(lines) &&
			!strings.Contains(strings.ToLower(text), "</summary>"); k++ {
			j++
			text += " " + strings.TrimSpace(lines[j])
		}
		s := mdSummaryRe.FindStringSubmatch(text)
		if s == nil {
			return mdFold{}, false
		}
		if t := strings.Join(strings.Fields(s[1]), " "); t != "" {
			f.label = t
		}
		f.body = j + 1
	}
	depth, fence := 1, ""
	for k := f.body; k < len(lines); k++ {
		if fence != "" {
			if mdFenceCloses(lines[k], fence) {
				fence = ""
			}
			continue
		}
		if fc, _, _, ok := mdFenceOpen(lines[k]); ok {
			fence = fc
			continue
		}
		if next, ok := mdCommentAt(lines, k); ok {
			k = next - 1
			continue
		}
		switch {
		// At any indent, as the closing tag is: a block inside an indented
		// body (markdownadmonition.go) would otherwise only count down.
		case mdDetailsRe.MatchString(strings.TrimLeft(lines[k], " \t")):
			depth++
		case mdFoldCloses(lines[k]):
			if depth--; depth == 0 {
				f.end = k
				return f, true
			}
		}
	}
	return mdFold{}, false
}

// mdFoldCloses reports whether a line is a closing tag and nothing else.
func mdFoldCloses(s string) bool {
	return strings.EqualFold(strings.TrimSpace(s), "</details>")
}

// closesFold reports whether a line ends the block the walk is inside of.
// The blocks that take indented lines as their own have to ask: the tag may
// be as indented as they are.
func (r *mdRenderer) closesFold(s string) bool { return r.openFolds > 0 && mdFoldCloses(s) }

// fold renders the block at line i, reporting false when there is none.
// next is where the walk goes on.
func (r *mdRenderer) fold(i int) (next int, ok bool) {
	if r.closesFold(r.lines[i]) {
		r.openFolds--
		r.blank()
		return i + 1, true
	}
	f, ok := mdFoldAt(r.lines, i)
	if !ok {
		return 0, false
	}
	line := i + r.srcBase
	open := f.open != r.toggled[line]
	r.fileFold(i, f.body, f.end+1)
	r.blank()
	r.foldTitle(i, nil, open, r.pal.bullet, r.inline(f.label, r.pal.link))
	r.blank()
	// The collecting walk reads closed bodies too: a link definition in one
	// serves the whole document.
	if open || r.collect {
		r.openFolds++
		return f.body, true
	}
	r.sub(r.lines[f.body:f.end], f.body, r.width).fileOnly(line)
	return f.end + 1, true
}

// foldTitle emits the row a fold is opened by: the mark and the title, one
// link to the fold (MDFoldPrefix), behind bar when the fold is drawn as a
// box (markdownadmonition.go).
func (r *mdRenderer) foldTitle(i int, bar []mdCell, open bool, mark tcell.Style, title []mdSpan) {
	sign := "▸ "
	if open {
		sign = "▾ "
	}
	dest := MDFoldPrefix + strconv.Itoa(i+r.srcBase)
	head := styleCells(sign, mark)
	for k := range head {
		head[k].link = dest
	}
	first := append(append([]mdCell{}, bar...), head...)
	cont := append(append([]mdCell{}, bar...), styleCells("  ", r.pal.base)...)
	r.emitWrapped(i, first, cont, withLink(title, dest))
}

// fileOnly files the texts of a closed block, whose first line is source
// line line, from a sub-renderer over its body. The rows it lays out on the
// way are dropped.
//
// Through walk rather than run: a leading "---" is front matter to run, and
// only a rule to the walk that reads the block when it is open. Both must
// file the same texts.
func (r *mdRenderer) fileOnly(line int) {
	r.closed = closedWith(r.closed, line)
	r.plain = true
	r.walk(0)
}

// fileFold files the block opening at line i, open or not. The collecting walk
// is not asked: it goes over the same blocks a second time.
func (r *mdRenderer) fileFold(i, body, end int) {
	if !r.collect {
		r.texts.folds = append(r.texts.folds, mdFoldSpan{line: i + r.srcBase, body: body + r.srcBase, end: end + r.srcBase})
	}
}

// ToggleMDFold opens or closes the fold a link destination names, and
// reports whether it named one.
//
// The set holds the folds NOT in their author's state, by source line, and
// belongs to one revision of the text: after an edit the lines are other
// lines. mdFoldState takes the set along, dropping every block it isn't sure
// of, since starting over beats opening the wrong one (markdownplace.go).
func (t *Tab) ToggleMDFold(dest string) bool {
	num, ok := strings.CutPrefix(dest, MDFoldPrefix)
	if !ok {
		return false
	}
	line, err := strconv.Atoi(num)
	if t == nil || err != nil {
		return false
	}
	t.toggleMDFold(line)
	return true
}

// toggleMDFold opens or closes the fold whose tag is on a source line.
func (t *Tab) toggleMDFold(line int) {
	if t.mdFoldState() == nil {
		t.mdFolds = map[int]bool{}
	}
	if t.mdFolds[line] = !t.mdFolds[line]; !t.mdFolds[line] {
		delete(t.mdFolds, line) // so equal states are equal maps (MDReturnTo)
	}
	t.InvalidateMarkdown()
}

// mdFoldState is the toggled set for the text as it is now.
func (t *Tab) mdFoldState() map[int]bool {
	if t.mdFoldsRev != t.EditRev {
		t.mdFolds, t.mdFoldsRev = t.mdCarryFolds(), t.EditRev
	}
	return t.mdFolds
}
