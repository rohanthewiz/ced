// =============================================================================
// File: internal/editor/markdownblocks.go
// Author: Rohan Allison
// Created: 2026-09-09
// Copyright: 2026 Cloudmanic, LLC. All rights reserved.
// =============================================================================

// markdownblocks.go is the block half of the markdown viewer: buffer
// lines in, display rows out. Inline styling within a block is
// markdowninline.go's job.
//
// The pass is a single forward walk with lookahead — no document tree.
// A tree would buy nesting this renderer does not need: the only
// construct that genuinely nests is the block quote, which recurses into
// a fresh renderer over its own stripped lines and prefixes the rows
// that come back. Everything else is flat, and a flat walk is what makes
// EVERY ROW ABLE TO NAME ITS SOURCE LINE — the property that turns the
// preview from a picture into a place you can click.
//
// Two rules hold throughout:
//
//   - Prose WORD-wraps, code HARD-wraps. The chat transcript's split,
//     for its reason: a code line's columns are meaningful, so
//     re-flowing one misrepresents it, while a paragraph's are not.
//   - A row is padded out to the block's width ONLY when the block has
//     its own background (code, table header). Padding everything would
//     make a selection-less viewer look like it had a selection.

package editor

import (
	"slices"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/cells"
	"github.com/rohanthewiz/ced/internal/entity"
	"github.com/rohanthewiz/ced/internal/theme"
)

// mdBulletRunes are the unordered-list markers, indexed by nesting
// depth. Single-width glyphs per the marker rule — a double-width
// bullet would shift every wrapped continuation line off its hanging
// indent, since the wrapper counts runes as columns.
var mdBulletRunes = []string{"•", "◦", "▪", "‣"}

// RenderMarkdown lays a document out for a given content width. It is
// pure: same lines, width and theme in, same rows out, nothing cached
// and nothing on the Tab touched — which is what lets the tests drive it
// directly and the cache above it stay a plain memo.
func RenderMarkdown(lines []string, width int, th theme.Theme) []MDRow {
	return renderMarkdownFolds(lines, width, th, nil)
}

// renderMarkdownFolds is RenderMarkdown with some collapsible blocks not in
// the state their author gave them, by source line (markdownfold.go).
func renderMarkdownFolds(lines []string, width int, th theme.Theme, toggled map[int]bool) []MDRow {
	return newMDRenderer(lines, width, th, toggled).render()
}

// newMDRenderer prepares the walk of a whole document.
func newMDRenderer(lines []string, width int, th theme.Theme, toggled map[int]bool) *mdRenderer {
	return &mdRenderer{
		lines:   lines,
		width:   width,
		pal:     mdPaletteFor(th),
		th:      th,
		refs:    mdRefs{},
		toggled: toggled,
		breaks:  map[int]bool{},
		texts:   &mdTexts{},
	}
}

// render walks the document and returns its rows; r.texts then holds its
// texts.
func (r *mdRenderer) render() []MDRow {
	if mdMayHaveRefs(r.lines) {
		// The first walk fills refs, a map both copies share; the rows it
		// lays out are empty husks and go with it (markdownrefs.go).
		first := *r
		first.collect = true
		first.run()
	}
	// Not nil even when nothing is drawn (a file of definitions only): nil
	// is MarkdownRows' word for "too narrow, show the source".
	r.out = []MDRow{}
	r.run()
	if n := len(r.out); n > 0 {
		// An anchor below the last block, the usual <a name="bottom">.
		r.out[n-1].Names = append(r.out[n-1].Names, r.pending...)
	}
	uniqueAnchors(r.out)
	return r.out
}

// mdRenderer carries the walk's state. srcBase offsets Src for a nested
// render (a block quote's inner lines are a sub-slice, so their indices
// have to be shifted back into the real buffer's numbering).
type mdRenderer struct {
	lines   []string
	width   int
	pal     mdPalette
	th      theme.Theme
	out     []MDRow
	srcBase int
	depth   int // quote nesting, bounded by mdMaxQuoteDepth

	refs    mdRefs // the document's link definitions, shared with sub-renderers
	collect bool   // the first walk: find definitions, draw nothing

	// pending are HTML anchors read but not yet on a row. The next row
	// emitted takes them, which puts an anchor inside a block on that
	// block's first row, and one on a line of its own on whatever follows.
	pending []string

	// toggled are the collapsible blocks not in their author's state, and
	// openFolds how many the walk is inside of (markdownfold.go).
	toggled   map[int]bool
	openFolds int

	// breaks are the source lines that begin a paragraph though nothing on
	// them says so any more (markdowncenter.go).
	breaks map[int]bool

	// texts files the logical texts laid out so far: a paragraph, a list
	// item, one table cell (markdownfind.go). Shared with sub-renderers, so
	// a number names one text in the whole document. closed are the closed
	// blocks this renderer is reading the inside of.
	texts  *mdTexts
	closed []int

	// plain leaves out the syntax colouring, for a caller after the texts.
	plain bool

	// picture finds room for an image; nil where none can be shown
	// (markdownpicture.go).
	picture MDPictureFunc
}

// sub is a renderer for some of r's lines, the first of them line from,
// drawing width columns. What it shares with r is what belongs to the
// document rather than to the place in it.
func (r *mdRenderer) sub(lines []string, from, width int) *mdRenderer {
	return &mdRenderer{
		lines:   lines,
		width:   max(width, 8),
		pal:     r.pal,
		th:      r.th,
		srcBase: r.srcBase + from,
		depth:   r.depth,
		refs:    r.refs,
		collect: r.collect,
		toggled: r.toggled,
		breaks:  r.breaks,
		texts:   r.texts,
		closed:  r.closed,
		plain:   r.plain,
		picture: r.picture,
	}
}

// textCells is spansToCells for one logical text starting on line src. It
// files the text and stamps its number, and each rune's place in it, on the
// cells: the pieces wrapping makes of it can then be told from their
// neighbours', and a search can find its way back to them.
func (r *mdRenderer) textCells(src int, spans []mdSpan) []mdCell {
	cells := spansToCells(spans)
	if r.collect || len(cells) == 0 {
		return cells
	}
	// A line break is a space to a search, as the end of any other row is, and so
	// is a no-break space: nobody can see which one it is. Rune for rune, as the
	// cells count by that.
	n := r.texts.add(mdText{src: src + r.srcBase, s: mdToSpaces.Replace(mdSpansText(spans)), closed: r.closed})
	for i := range cells {
		cells[i].at.text = int32(n)
	}
	return cells
}

// mdToSpaces makes ordinary spaces of the characters that only wrapCells tells
// from one.
var mdToSpaces = strings.NewReplacer("\n", " ", string(entity.NoBreakSpace), " ")

// inline parses a block's text and notes the HTML anchors in it for the
// row the block is about to emit. The collecting walk gets no text: where
// blocks begin and end doesn't depend on it.
func (r *mdRenderer) inline(s string, base tcell.Style) []mdSpan {
	if r.collect {
		return nil
	}
	spans := parseInline(s, base, r.pal, r.refs, 0)
	for _, sp := range spans {
		if sp.anchor != "" {
			r.pending = append(r.pending, sp.anchor)
		}
	}
	return spans
}

// run is the block walk.
func (r *mdRenderer) run() {
	i := 0
	// YAML front matter, and only at the very top — a "---" anywhere
	// else is a thematic break, and treating one as metadata would
	// silently swallow the rest of the document.
	if len(r.lines) > 0 && strings.TrimSpace(r.lines[0]) == "---" {
		i = r.frontMatter()
	}
	r.uncenter(i)
	r.walk(i)
	r.trimTrailingBlanks()
}

// walk renders the blocks from line i on.
func (r *mdRenderer) walk(i int) {
	for i < len(r.lines) {
		i = r.block(i)
	}
}

// block dispatches one block starting at line i and returns the index of
// the first line after it. Order is the grammar: code fences swallow
// their contents whole (so a "# " inside one stays code), tables need
// two lines to be recognised at all, and the paragraph consumer is last
// because it is what everything falls through to.
func (r *mdRenderer) block(i int) int {
	ln := r.lines[i]
	if strings.TrimSpace(ln) == "" {
		r.blank()
		return i + 1
	}
	if fence, indent, lang, ok := mdFenceOpen(ln); ok {
		return r.fencedCode(i, fence, indent, lang)
	}
	if lvl, text, ok := mdATXHeading(ln); ok {
		r.heading(i, lvl, text)
		return i + 1
	}
	if mdThematicBreak(ln) {
		r.thematicBreak(i)
		return i + 1
	}
	if mdQuoteDepth(ln) > 0 {
		return r.blockQuote(i)
	}
	if next, ok := mdCommentAt(r.lines, i); ok {
		return next
	}
	if next, ok := r.fold(i); ok {
		return next
	}
	if next, ok := r.htmlHeading(i); ok {
		return next
	}
	if next, ok := r.admonition(i); ok {
		return next
	}
	if next, ok := r.footnote(i); ok {
		return next
	}
	// Only here, at the start of a block: a definition can't interrupt a
	// paragraph, so "see\n[x]: y" is all prose.
	if label, dest, n := mdLinkDef(r.lines, i); n > 0 {
		r.refs.define(label, dest)
		return i + n
	}
	if cols, aligns, ok := r.tableAt(i); ok {
		return r.table(i, cols, aligns)
	}
	if _, _, _, ok := mdListItem(ln); ok {
		return r.listItem(i)
	}
	if mdIndentedCode(ln) {
		return r.indentedCode(i)
	}
	return r.paragraph(i)
}

// ---------------------------------------------------------------------
// Emitters
// ---------------------------------------------------------------------

// emit appends one row built from cells, recording its source line.
func (r *mdRenderer) emit(src int, cells []mdCell) {
	if src >= 0 {
		src += r.srcBase
	}
	runes := make([]rune, len(cells))
	styles := make([]tcell.Style, len(cells))
	at := make([]mdAt, len(cells))
	for i, c := range cells {
		runes[i] = c.r
		styles[i] = c.st
		at[i] = c.at
	}
	r.out = append(r.out, MDRow{Runes: runes, Styles: styles, Src: src, Links: linkRuns(cells), Names: r.pending, at: at})
	r.pending = nil
}

// blank emits one empty row, collapsing a run of them. Markdown treats
// any number of blank lines as one paragraph break, and a document
// written with generous spacing would otherwise render as mostly air. At
// the top there is nothing to stand apart from, so none is drawn there.
func (r *mdRenderer) blank() {
	if n := len(r.out); n == 0 || len(r.out[n-1].Runes) == 0 {
		return
	}
	r.out = append(r.out, MDRow{Src: -1})
}

// trimTrailingBlanks drops the blank rows a document's trailing newlines
// produce, so the overflow marker's "N rows below" is not counting air.
func (r *mdRenderer) trimTrailingBlanks() {
	for len(r.out) > 0 && len(r.out[len(r.out)-1].Runes) == 0 {
		r.out = r.out[:len(r.out)-1]
	}
}

// emitWrapped word-wraps spans into rows, prefixing the first row with
// first and every continuation with cont. The two prefixes are what give
// a list item its hanging indent and a block quote its bar on every row.
func (r *mdRenderer) emitWrapped(src int, first, cont []mdCell, spans []mdSpan) {
	body := r.textCells(src, spans)
	avail := r.width - len(first)
	if avail < 4 {
		avail = 4
	}
	chunks := wrapCells(body, avail)
	if len(chunks) == 0 {
		r.emit(src, first)
		return
	}
	for n, chunk := range chunks {
		prefix := cont
		if n == 0 {
			prefix = first
		}
		row := make([]mdCell, 0, len(prefix)+len(chunk))
		row = append(row, prefix...)
		row = append(row, chunk...)
		// Only the first row of a wrapped block carries the source line:
		// a continuation is the same line's text, so claiming it again
		// would make MDRowForLine land on the middle of a paragraph.
		s := src
		if n > 0 {
			s = -1
		}
		r.emit(s, row)
	}
}

// ---------------------------------------------------------------------
// Blocks
// ---------------------------------------------------------------------

// frontMatter renders a leading YAML block as muted metadata, fenced
// above and below by rules. It is shown rather than hidden because it is
// content the author wrote and often the only place a document's title
// lives; it is muted because it is not prose.
func (r *mdRenderer) frontMatter() int {
	end := len(r.lines)
	for j := 1; j < len(r.lines); j++ {
		t := strings.TrimSpace(r.lines[j])
		if t == "---" || t == "..." {
			end = j
			break
		}
	}
	if end == len(r.lines) {
		// No closing marker: it was a thematic break after all, so hand
		// the line back to the ordinary walk rather than eating the file.
		return 0
	}
	for j := 1; j < end; j++ {
		r.emit(j, r.textCells(j, []mdSpan{{text: strings.TrimRight(r.lines[j], " \t"), style: r.pal.meta}}))
	}
	r.blank()
	return end + 1
}

// heading renders an ATX or setext heading, with a rule beneath the top
// two levels. The rule is what carries the hierarchy on a terminal that
// renders neither bold nor color faithfully — the one cue that survives
// every profile.
func (r *mdRenderer) heading(src, lvl int, text string) {
	// A blank above, so a heading is never glued to the paragraph it
	// interrupts. Skipped at the very top of a document.
	if len(r.out) > 0 {
		r.blank()
	}
	st := r.pal.hN
	switch lvl {
	case 1:
		st = r.pal.h1
	case 2:
		st = r.pal.h2
	case 3:
		st = r.pal.h3
	}
	spans := r.inline(text, st)
	first := len(r.out)
	r.emitWrapped(src, nil, nil, spans)
	// The slug comes from the RENDERED text, so "## The `ls` command" is
	// "the-ls-command" with no backticks to strip.
	r.out[first].Anchor = mdSlug(mdSpansText(spans))
	r.out[first].Level = lvl
	switch lvl {
	case 1:
		r.emit(-1, repeatCells('━', r.width, r.pal.rule1))
	case 2:
		r.emit(-1, repeatCells('─', r.width, r.pal.rule2))
	}
	// Below the rule: the rule is part of the heading, the image is not. A logo
	// is in one more often than anywhere else.
	r.pictures(spans, 0)
}

// thematicBreak renders "---" / "***" / "___" as a full-width rule.
func (r *mdRenderer) thematicBreak(src int) {
	r.blank()
	r.emit(src, repeatCells('─', r.width, r.pal.hr))
	r.blank()
}

// fencedCode renders a ``` / ~~~ block. The body is handed to Chroma
// when the fence names a language, which is why this viewer bothers to
// live in package editor at all — the highlighter is right here, and a
// code block rendered as flat text is the single biggest thing a
// markdown reader for PROGRAMMERS could get wrong.
//
// The block paints its own background across the full width, so a fence
// reads as a slab rather than as differently-colored prose. Rows hard-
// wrap: a code line's columns mean something.
//
// A mermaid block is drawn as the diagram it is instead, if it is one ced
// can read (markdownmermaid.go).
func (r *mdRenderer) fencedCode(i int, fence string, indent int, lang string) int {
	body := make([]string, 0, 8)
	srcs := make([]int, 0, 8)
	j := i + 1
	for ; j < len(r.lines); j++ {
		if mdFenceCloses(r.lines[j], fence) {
			break
		}
		body = append(body, mdStripIndent(r.lines[j], indent))
		srcs = append(srcs, j)
	}
	if j < len(r.lines) && lang == mermaidLang && len(body) > 0 && r.mermaidBlock(body, srcs) {
		return j + 1
	}
	r.codeRows(body, srcs, lang)
	if j < len(r.lines) {
		return j + 1 // consume the closing fence
	}
	return j // unterminated fence: the rest of the file was the block
}

// indentedCode renders a four-space-indented block, which has no
// language to name and so is never highlighted.
func (r *mdRenderer) indentedCode(i int) int {
	body := make([]string, 0, 8)
	srcs := make([]int, 0, 8)
	j := i
	for ; j < len(r.lines); j++ {
		if strings.TrimSpace(r.lines[j]) == "" {
			// A blank inside an indented block only continues it if more
			// indented code follows; otherwise the block has ended.
			if k := j + 1; k < len(r.lines) && mdIndentedCode(r.lines[k]) {
				body = append(body, "")
				srcs = append(srcs, j)
				continue
			}
			break
		}
		if !mdIndentedCode(r.lines[j]) || r.closesFold(r.lines[j]) {
			break
		}
		body = append(body, mdStripIndent(r.lines[j], 4))
		srcs = append(srcs, j)
	}
	r.codeRows(body, srcs, "")
	return j
}

// codeRows paints a code block: an optional language chip, then the
// highlighted body on the block background, hard-wrapped.
//
// Each line is filed as a text of its own (markdownfind.go).
func (r *mdRenderer) codeRows(body []string, srcs []int, lang string) {
	if r.collect {
		return // Chroma is the one expensive step the first walk would repeat
	}
	r.codeBlock(body, srcs, lang, lang, func(n int, cells []mdCell) {
		text := r.texts.add(mdText{src: srcs[n] + r.srcBase, s: body[n], closed: r.closed})
		for i := range cells {
			cells[i].at.text = int32(text)
		}
	})
}

// codeBlock is the drawing half of codeRows. chip is what the row above the
// code says, "" for no such row. stamp is handed the cells of each line, n
// counting from 0, with their places in the line but no text to go with
// them, and says which text they are from.
func (r *mdRenderer) codeBlock(body []string, srcs []int, lang, chip string, stamp func(n int, cells []mdCell)) {
	if len(body) == 0 {
		return
	}
	r.blank()
	if chip != "" {
		// The language is worth a row: it is what the highlighting is
		// keyed on, so showing it makes a wrongly-tagged fence
		// diagnosable instead of merely odd-looking.
		r.emit(-1, styleCells(chip, r.pal.meta))
	}
	// One Chroma pass for the whole block, not one per line — the lexer
	// is stateful (a string literal spans lines), and per-line calls
	// would restart it on every row and mis-color every multi-line
	// construct in the file.
	var grid [][]tcell.Style
	if !r.plain {
		grid = HighlightLang(lang, strings.Join(body, "\n"), r.th, r.pal.code)
	}
	// The grid's colours were tuned for the page background, not the
	// slab; slabInk restores what the slab took (see its doc comment).
	// Untokenised cells already carry pal.code, which is lifted.
	floor := inkFloor(r.th)
	inks := map[tcell.Color]tcell.Color{}
	for n, line := range body {
		var styles []tcell.Style
		if n < len(grid) {
			styles = grid[n]
			for k := range styles {
				styles[k] = slabInk(r.th, floor, styles[k], inks)
			}
		}
		cells := codeCells(line, styles, r.pal.code, 0)
		stamp(n, cells)
		for k, chunk := range hardWrap(cells, r.width-1) {
			src := srcs[n]
			if k > 0 {
				src = -1
			}
			row := append([]mdCell{{r: ' ', st: r.pal.code}}, chunk...)
			r.emit(src, padCells(row, r.width, r.pal.code))
		}
	}
	r.blank()
}

// blockQuote strips one level of "> " off a run of quoted lines, renders
// what is left with a FRESH renderer, and prefixes every row that comes
// back with a bar. Recursing is what gets nested quotes, and lists and
// code inside quotes, for free rather than as special cases. A quote that
// is one of GitHub's alerts is drawn as a box (markdownadmonition.go).
func (r *mdRenderer) blockQuote(i int) int {
	inner := make([]string, 0, 8)
	j := i
	for ; j < len(r.lines); j++ {
		ln := r.lines[j]
		if mdQuoteDepth(ln) == 0 {
			// A lazy continuation — an unmarked line directly under a
			// quoted one — belongs to the quote, per the spec and per
			// how people actually wrap quoted paragraphs. A blank ends
			// the quote, and so does a line that opens a block of its
			// own: it is no continuation of anything.
			if strings.TrimSpace(ln) == "" || len(inner) == 0 || r.startsBlock(j) {
				break
			}
			inner = append(inner, ln)
			continue
		}
		inner = append(inner, mdStripQuote(ln))
	}
	bar := []mdCell{{r: '▎', st: r.pal.bar}, {r: ' ', st: r.pal.base}}
	if r.depth >= mdMaxQuoteDepth {
		// Out of bars: render the remaining depth flat rather than
		// recursing forever on a pathological document.
		for k, ln := range inner {
			r.emitWrapped(i+k, bar, bar, r.inline(ln, r.pal.quote))
		}
		return j
	}
	if a, ok := mdAlert(inner); ok {
		r.alert(i, a, inner)
		return j
	}
	sub := r.sub(inner, i, r.width-len(bar))
	sub.depth++
	sub.run()
	r.emitSub(sub, bar, bar)
	return j
}

// emitSub takes over the rows of a sub-renderer, putting first in front of
// the first one and cont in front of the others: twice the same bar for a
// quote, a mark and its hanging indent for a footnote.
func (r *mdRenderer) emitSub(sub *mdRenderer, first, cont []mdCell) {
	for n, row := range sub.out {
		prefix := cont
		if n == 0 {
			prefix = first
		}
		cells := append([]mdCell{}, prefix...)
		for k, ru := range row.Runes {
			st := r.pal.base
			if k < len(row.Styles) {
				st = row.Styles[k]
			}
			link, _ := row.LinkAt(k)
			c := mdCell{r: ru, st: st, link: link.Dest, cont: link.Cont && k == link.Start}
			if k < len(row.at) {
				c.at = row.at[k]
			}
			cells = append(cells, c)
		}
		// The sub-renderer already offset Src into buffer numbering, so
		// this row is emitted with srcBase temporarily neutralised.
		src := row.Src
		saved := r.srcBase
		r.srcBase = 0
		r.emit(src, cells)
		r.srcBase = saved
		out := &r.out[len(r.out)-1]
		out.Anchor, out.Level = row.Anchor, row.Level
		out.Names = append(out.Names, row.Names...)
		out.Picture, out.PictureRow, out.PictureCol = row.Picture, row.PictureRow, row.PictureCol+len(prefix)
	}
	r.pending = append(r.pending, sub.pending...)
}

// listItem renders one item and every line that continues it. Nesting
// comes from the source indent rather than from a recursive parse: the
// marker's column IS the level, which is how the format is written and
// how a reader reads it.
func (r *mdRenderer) listItem(i int) int {
	indent, marker, rest, _ := mdListItem(r.lines[i])
	level := indent / 2
	if level > 6 {
		level = 6
	}
	// Continuation lines: anything non-blank that is more indented than
	// the marker and is not itself a new item.
	j := i + 1
	text := []string{rest}
	for ; j < len(r.lines); j++ {
		ln := r.lines[j]
		if strings.TrimSpace(ln) == "" {
			break
		}
		if _, _, _, ok := mdListItem(ln); ok {
			break
		}
		if mdIndentOf(ln) <= indent || r.closesFold(ln) {
			break
		}
		text = append(text, ln)
	}

	pad := strings.Repeat("  ", level)
	var head []mdCell
	head = append(head, styleCells(pad, r.pal.base)...)
	if marker == "" {
		head = append(head, styleCells(mdBulletRunes[level%len(mdBulletRunes)]+" ", r.pal.bullet)...)
	} else {
		head = append(head, styleCells(marker+" ", r.pal.bullet)...)
	}
	body := mdJoinLines(text)

	// A task box replaces the "[ ]" the source spells out. Three cells
	// either way, so a mixed list stays aligned.
	if box, remainder, ok := mdTaskBox(body); ok {
		st := r.pal.base
		mark := " "
		if box {
			st = r.pal.check
			mark = "✓"
		}
		head = append(head, mdCell{r: '[', st: r.pal.meta}, mdCell{r: []rune(mark)[0], st: st},
			mdCell{r: ']', st: r.pal.meta}, mdCell{r: ' ', st: r.pal.base})
		body = remainder
	}
	cont := repeatCells(' ', len(head), r.pal.base)
	spans := r.inline(body, r.pal.base)
	r.emitWrapped(i, head, cont, spans)
	r.pictures(spans, len(head))
	return j
}

// mdJoinLines makes one text of the source lines of a paragraph or a list item,
// the way markdown does: where a line ends means nothing, unless it ends in two
// spaces or a backslash, and then the author wants the break. That one is a "\n"
// in the text, as a <br> is.
func mdJoinLines(lines []string) string {
	var b strings.Builder
	for i, ln := range lines {
		text := strings.TrimSpace(ln)
		if i == len(lines)-1 {
			b.WriteString(text) // nothing below to break from
			break
		}
		sep := byte(' ')
		if strings.HasSuffix(ln, "  ") {
			sep = '\n'
		} else if slashes := len(ln) - len(strings.TrimRight(ln, `\`)); slashes%2 == 1 {
			text, sep = text[:len(text)-1], '\n' // two are an escaped one
		}
		b.WriteString(text)
		b.WriteByte(sep)
	}
	return b.String()
}

// paragraph consumes a run of prose, joining its lines (mdJoinLines) and
// word-wrapping the result.
//
// It also owns SETEXT headings, because they can only be recognised from
// inside a paragraph: "Title" followed by "===" is a heading, and the
// same "===" after a blank line is nothing at all.
func (r *mdRenderer) paragraph(i int) int {
	var parts []string
	inLink := false
	j := i
	for ; j < len(r.lines); j++ {
		ln := r.lines[j]
		if strings.TrimSpace(ln) == "" {
			break
		}
		if j > i && r.breaks[j+r.srcBase] {
			break // before the next question: a rule here is under no title
		}
		if lvl, ok := mdSetextRule(ln); ok && len(parts) > 0 {
			r.heading(i, lvl, mdJoinLines(parts))
			return j + 1
		}
		// A block that can interrupt a paragraph ends it. A line that
		// could be a setext rule never gets here as a thematic break —
		// the branch above already claimed that case.
		if j > i && mdStartsBlock(ln) {
			if _, _, _, heading := mdHeadingTag(ln); !heading || !inLink {
				break
			}
		}
		parts = append(parts, ln)
		inLink = mdLinkStaysOpen(ln, inLink)
	}
	if len(parts) == 0 {
		return j + 1
	}
	text := mdJoinLines(parts)
	spans := r.inline(text, r.pal.base)
	if s := mdSpansText(spans); strings.TrimSpace(s) == "" &&
		(len(r.pending) > 0 || strings.Contains(text, mdCommentOpen) || strings.ContainsAny(s, "\n"+string(entity.NoBreakSpace))) {
		// Anchors, which mark what comes next, comments, or a <br> or &nbsp;
		// between two blocks, which are apart already: nothing to draw.
		return j
	}
	r.emitWrapped(i, nil, nil, spans)
	r.pictures(spans, 0)
	return j
}

// ---------------------------------------------------------------------
// Tables
// ---------------------------------------------------------------------

// tableAt reports whether a GFM pipe table starts at line i. It needs
// TWO lines to say yes — a header and a delimiter row — because a single
// line with a pipe in it is overwhelmingly likely to be prose or a
// shell command.
func (r *mdRenderer) tableAt(i int) (cols int, aligns []int, ok bool) {
	if i+1 >= len(r.lines) || !strings.Contains(r.lines[i], "|") {
		return 0, nil, false
	}
	aligns, ok = mdDelimiterRow(r.lines[i+1])
	if !ok {
		return 0, nil, false
	}
	head := mdSplitRow(r.lines[i])
	if len(head) == 0 || len(aligns) != len(head) {
		return 0, nil, false
	}
	return len(head), aligns, true
}

// table renders the whole block: header, a rule, then the body rows,
// laid out in columns sized to their content and narrowed when the window
// cannot hold them (fitColumns).
//
// A cell too long for its column WRAPS, and the row grows to its tallest
// cell. It used to be cut with an ellipsis, which in a document means
// words the reader has no way of getting at:
//
//	│ Key   │ What it does        │
//	├───────┼─────────────────────┤
//	│ space │ a page down, and at │
//	│       │ the end the next    │
//	│       │ chapter             │
//	├───────┼─────────────────────┤   ← a rule between body rows
//	│ b     │ the contents        │
//
// The rules between body rows appear only where they are needed to see
// which lines belong together. A blank first cell says "still the same
// row" just as well, so a table whose first column is always filled and
// never wraps does without them until some row is mdTallRow lines high.
func (r *mdRenderer) table(i, cols int, aligns []int) int {
	type row struct {
		cells []string
		src   int
	}
	rows := []row{{cells: mdSplitRow(r.lines[i]), src: i}}
	j := i + 2
	for ; j < len(r.lines); j++ {
		if !strings.Contains(r.lines[j], "|") || strings.TrimSpace(r.lines[j]) == "" {
			break
		}
		rows = append(rows, row{cells: mdSplitRow(r.lines[j]), src: j})
	}

	if r.collect {
		return j // a table defines nothing, and measuring it is not free
	}

	// Width per column is the widest RENDERED cell — markup stripped,
	// since "**yes**" occupies three columns, not seven.
	widths := make([]int, cols)
	words := make([]int, cols)
	lens := make([][]int, cols)
	for _, rw := range rows {
		for c := 0; c < cols && c < len(rw.cells); c++ {
			// The lines of a cell with breaks in it wrap each on its own, so
			// they count as if they were cells one below the other.
			lines, word := mdVisibleLen(rw.cells[c], r.pal, r.refs)
			widths[c] = max(widths[c], slices.Max(lines))
			words[c] = max(words[c], word)
			lens[c] = append(lens[c], lines...)
		}
	}
	// " x │ " per column: one pad each side plus a separator between.
	frame := 3*cols + 1
	total := frame
	for _, w := range widths {
		total += w
	}
	if total > r.width {
		fitColumns(widths, words, lens, r.width-frame)
	}

	// Every row is wrapped before any is drawn: whether the body rows need
	// rules between them depends on all of them.
	tallest, clear := 1, true
	wrapped := make([][][][]mdCell, len(rows)) // row, column, line
	heights := make([]int, len(rows))
	names := make([][]string, len(rows)) // each row's HTML anchors
	outer := r.pending                   // read before the table, so they go on its first row
	for n, rw := range rows {
		st := r.pal.base
		if n == 0 {
			st = r.pal.tblHead
		}
		r.pending = nil
		wrapped[n] = make([][][]mdCell, cols)
		heights[n] = 1
		for c := 0; c < cols && c < len(rw.cells); c++ {
			lines := wrapCells(r.textCells(rw.src, r.inline(rw.cells[c], st)), widths[c])
			wrapped[n][c] = lines
			heights[n] = max(heights[n], len(lines))
		}
		names[n] = r.pending
		if n > 0 {
			tallest = max(tallest, heights[n])
			clear = clear && len(wrapped[n][0]) == 1 && !mdBlankCells(wrapped[n][0][0])
		}
	}
	r.pending = outer
	ruled := tallest >= mdTallRow || tallest > 1 && !clear

	// rule draws a line across the table, src the source line it stands for.
	rule := func(src int) {
		var cells []mdCell
		for c := 0; c < cols; c++ {
			// The corner glyph names the junction it actually is —
			// a rule that used ┼ at both ends would draw a table
			// with four stubs poking out of its sides.
			j := '┼'
			if c == 0 {
				j = '├'
			}
			cells = append(cells, mdCell{r: j, st: r.pal.tblRule})
			cells = append(cells, repeatCells('─', widths[c]+2, r.pal.tblRule)...)
		}
		r.emit(src, append(cells, mdCell{r: '┤', st: r.pal.tblRule}))
	}

	r.blank()
	for n, rw := range rows {
		r.pending = append(r.pending, names[n]...)
		for k := 0; k < heights[n]; k++ {
			var cells []mdCell
			for c := 0; c < cols; c++ {
				var line []mdCell
				if k < len(wrapped[n][c]) {
					line = wrapped[n][c][k]
				}
				cells = append(cells, mdCell{r: '│', st: r.pal.tblRule}, mdCell{r: ' ', st: r.pal.base})
				cells = append(cells, alignCells(line, widths[c], aligns[c], r.pal.base)...)
				cells = append(cells, mdCell{r: ' ', st: r.pal.base})
			}
			// As for a wrapped paragraph, only the first line of a row
			// claims the source line.
			src := rw.src
			if k > 0 {
				src = -1
			}
			r.emit(src, append(cells, mdCell{r: '│', st: r.pal.tblRule}))
		}
		switch {
		case n == 0:
			// The rule after the header uses the DELIMITER line as its
			// source, so clicking it lands on the row that defines the
			// table's alignment — the line a user editing the table
			// actually wants.
			rule(i + 1)
		case ruled && n < len(rows)-1:
			rule(-1)
		}
	}
	r.blank()
	return j
}

// mdTallRow is how many lines a table row may have before the rows get
// rules between them whatever their first column looks like.
const mdTallRow = 3

// fitColumns narrows widths, each column's natural width, until the set
// takes no more than avail. lens holds the length of every line there is in
// a column before any wrapping, words its longest word.
//
// Every column starts at its longest word, so a path or an identifier
// stays in one piece: half a path is worth less than a taller row. What is
// left over goes out one cell of width at a time, to the column where it
// saves the most lines. A text of n characters takes about n/w lines at
// width w, so one more cell saves n/w - n/(w+1), summed over the cells that
// still have to wrap. The result gives a column of long prose most of the
// room without starving the one beside it, which neither equal shares nor
// "whatever the short columns leave" manages.
//
// When not even the longest words fit side by side some of them have to
// break, and the widest column is the one to give way.
func fitColumns(widths, words []int, lens [][]int, avail int) {
	natural := slices.Clone(widths) // the most a column can use
	total := 0
	for c := range widths {
		widths[c] = max(words[c], 1)
		total += widths[c]
	}
	for total > max(avail, len(widths)) {
		widest := 0
		for c, w := range widths {
			if w > widths[widest] {
				widest = c
			}
		}
		widths[widest]--
		total--
	}
	for ; total < avail; total++ {
		best, most := -1, 0.0
		for c, w := range widths {
			if w >= natural[c] {
				continue // everything in it is on one line already
			}
			n := 0
			for _, l := range lens[c] {
				if l > w {
					n += l
				}
			}
			if saved := float64(n) / float64(w*(w+1)); saved > most {
				best, most = c, saved
			}
		}
		if best < 0 {
			return
		}
		widths[best]++
	}
}

// ---------------------------------------------------------------------
// Cell helpers
// ---------------------------------------------------------------------

// spansToCells flattens styled spans into per-rune cells, the form the
// wrapper works in — a single word can carry several styles, so wrapping
// at span granularity would lose them at every break. Each cell knows which
// rune of the text it is; textCells adds which text.
func spansToCells(spans []mdSpan) []mdCell {
	var out []mdCell
	off := int32(0)
	for _, s := range spans {
		for _, r := range s.text {
			out = appendWide(out, mdCell{r: r, st: s.style, link: s.link, at: mdAt{off: off}})
			off++
		}
	}
	return out
}

// styleCells renders a plain string in one style.
func styleCells(s string, st tcell.Style) []mdCell {
	out := make([]mdCell, 0, len(s))
	for _, r := range s {
		out = appendWide(out, mdCell{r: r, st: st})
	}
	return out
}

// repeatCells builds n copies of r in one style.
func repeatCells(r rune, n int, st tcell.Style) []mdCell {
	if n < 0 {
		n = 0
	}
	out := make([]mdCell, n)
	for i := range out {
		out[i] = mdCell{r: r, st: st}
	}
	return out
}

// padCells extends cells to width with spaces in st. Used only by blocks
// that paint their own background.
func padCells(cells []mdCell, width int, st tcell.Style) []mdCell {
	for len(cells) < width {
		cells = append(cells, mdCell{r: ' ', st: st})
	}
	return cells
}

// codeCells pairs a code line's runes with the styles Chroma produced
// for it, falling back to the block's base where the grid is short (a
// trailing token the lexer never emitted a style for).
//
// Tabs are EXPANDED here rather than passed through. The source view
// draws a tab by advancing to the next stop and painting spaces
// (Tab.Render, via RuneVisualWidth); this row has no such pass — every
// cell it emits is drawn literally — so an unexpanded tab would paint
// as one blank cell and collapse a Go file's indentation to nothing.
// Same TabStop, so a fence and the file it was copied from line up.
//
// text is the line's number among the page's texts. The cells a tab becomes
// all stand for that one rune of it.
func codeCells(line string, styles []tcell.Style, base tcell.Style, text int) []mdCell {
	rs := []rune(line)
	out := make([]mdCell, 0, len(rs))
	for i, r := range rs {
		st := base
		if i < len(styles) {
			st = styles[i]
		}
		n := 1
		if r == '\t' {
			r, n = ' ', RuneVisualWidth(r, len(out))
		}
		for ; n > 0; n-- {
			out = appendWide(out, mdCell{r: r, st: st, at: mdAt{int32(text), int32(i)}})
		}
	}
	return out
}

// alignCells pads cells to width per a GFM alignment code (0 left,
// 1 center, 2 right). It truncates with an ellipsis what is still too long,
// which a table no longer hands it (its cells are wrapped to fit first).
func alignCells(cells []mdCell, width, align int, pad tcell.Style) []mdCell {
	if len(cells) > width {
		if width <= 1 {
			return repeatCells('…', width, pad)
		}
		cut, _ := splitCells(cells, width-1)
		return padCells(append(cut, mdCell{r: '…', st: pad}), width, pad)
	}
	gap := width - len(cells)
	switch align {
	case 1:
		left := gap / 2
		out := repeatCells(' ', left, pad)
		out = append(out, cells...)
		return append(out, repeatCells(' ', gap-left, pad)...)
	case 2:
		return append(repeatCells(' ', gap, pad), cells...)
	default:
		return append(append([]mdCell{}, cells...), repeatCells(' ', gap, pad)...)
	}
}

// mdEndSpaces are the spaces a line doesn't end in.
const mdEndSpaces = " \t" + string(entity.NoBreakSpace)

// wrapCells word-wraps cells to width, breaking on spaces and hard-
// breaking any single word longer than the line (a URL, a long
// identifier) rather than letting it run off the pane.
//
// A no-break space is part of the word it is in, which is what it is for. But a
// word that has to be broken is broken at one rather than anywhere else: a line of
// links with &nbsp; between them is one long "word". From here on it is a space
// like any other, so that what is copied from the page is plain text.
//
// A '\n' ends the line wherever it is, and is on no row itself. Two of them
// leave an empty one, and so do more, as any number of blank lines is one blank
// between blocks. At either end of the text there is nothing to part.
//
// It is the only code that breaks a link in two, so it is also what marks
// the second half (mdCell.cont): whatever is then done with the lines, the
// mark is on the cell that needs it.
func wrapCells(cells []mdCell, width int) [][]mdCell {
	if width < 1 {
		width = 1
	}
	var out [][]mdCell
	var line []mdCell
	var word []mdCell
	fresh := true // nothing since the start or the last break

	flushWord := func() {
		if len(word) == 0 {
			return
		}
		// The word does not fit after what is already on the line: break
		// the line first. A word longer than a whole line is hard-broken
		// below instead.
		if len(line)+len(word) > width && len(line) > 0 {
			out = append(out, line)
			line = nil
		}
		for len(word) > width {
			// The line is empty here: anything on it was flushed above.
			var row []mdCell
			if row, word = splitWord(word, width); len(row) > 0 {
				out = append(out, row)
			}
		}
		line = append(line, word...)
		word = nil
	}

	for _, c := range cells {
		if c.r == '\n' {
			flushWord()
			switch n := len(out); {
			case len(line) > 0:
				out, line = append(out, line), nil
			case fresh && n > 0 && len(out[n-1]) > 0:
				out = append(out, nil)
			}
			fresh = true
			continue
		}
		if c.r == ' ' || c.r == '\t' {
			flushWord()
			// A space at a wrap boundary is dropped rather than carried
			// to the next row, where it would look like a stray indent.
			if len(line) > 0 && len(line) < width {
				line = append(line, mdCell{r: ' ', st: c.st, link: c.link, at: c.at})
			}
			continue
		}
		word = append(word, c)
		fresh = false
	}
	flushWord()
	if len(line) > 0 {
		out = append(out, line)
	}
	if n := len(out); n > 0 && len(out[n-1]) == 0 {
		out = out[:n-1] // breaks at the end
	}
	// Trailing spaces are an artifact of the loop above, never content. No-break
	// ones are the author's, and can't be seen there either.
	for i := range out {
		for len(out[i]) > 0 && strings.ContainsRune(mdEndSpaces, out[i][len(out[i])-1].r) {
			out[i] = out[i][:len(out[i])-1]
		}
		for k := range out[i] {
			if out[i][k].r == entity.NoBreakSpace {
				out[i][k].r = ' '
			}
		}
		if i > 0 && linkContinues(out[i-1], out[i]) {
			out[i][0].cont = true
		}
	}
	return out
}

// splitWord cuts a line of at most width cells off a word longer than that: at the
// last no-break space in reach, else where the line ends. As at any other break,
// the spaces there are dropped.
//
// Spaces the word begins with indent it, and are no place to break it. They are
// given up first, row being empty then: the name in a narrow column would else come
// below as many blank lines as its author stretched the column with.
func splitWord(word []mdCell, width int) (row, rest []mdCell) {
	lead := 0
	for lead < len(word) && word[lead].r == entity.NoBreakSpace {
		lead++
	}
	for k := width; k > lead; k-- {
		if word[k].r != entity.NoBreakSpace {
			continue
		}
		row, rest = word[:k:k], word[k:]
		for row[len(row)-1].r == entity.NoBreakSpace {
			row = row[:len(row)-1]
		}
		for len(rest) > 0 && rest[0].r == entity.NoBreakSpace {
			rest = rest[1:]
		}
		return row, rest
	}
	if lead > 0 {
		return nil, word[lead:]
	}
	return splitCells(word, width)
}

// mdBlankCells reports whether there is nothing to see in a line.
func mdBlankCells(line []mdCell) bool {
	return !slices.ContainsFunc(line, func(c mdCell) bool { return c.r != ' ' })
}

// hardWrap splits cells into fixed-width chunks without looking for word
// boundaries — the code path, where a column means something.
func hardWrap(cells []mdCell, width int) [][]mdCell {
	if width < 1 {
		width = 1
	}
	if len(cells) == 0 {
		return [][]mdCell{nil}
	}
	var out [][]mdCell
	for len(cells) > width {
		var row []mdCell
		row, cells = splitCells(cells, width)
		out = append(out, row)
	}
	if len(cells) == 0 {
		return out // a one-cell row's last wide character took its filler along
	}
	return append(out, cells)
}

// mdVisibleLen is how many columns each line of a cell's text will occupy
// once its markup is gone, one line unless there are breaks in it, and how many
// its longest word does — what the table layout has to measure. A word is what
// wrapCells won't break unless it must. It breaks one at a no-break space first,
// so those end a word here too (Fields): a column is never kept wider than the
// window has room for by words the author only wanted side by side.
func mdVisibleLen(s string, p mdPalette, refs mdRefs) (lines []int, word int) {
	text := mdSpansText(parseInline(s, p.base, p, refs, 0))
	for _, w := range strings.Fields(text) {
		word = max(word, cells.Width(w))
	}
	for ln := range strings.SplitSeq(text, "\n") {
		// Without what wrapCells drops. A header stretched with &nbsp; for GitHub
		// has most of them at its end.
		lines = append(lines, cells.Width(strings.TrimRight(strings.TrimLeft(ln, " \t"), mdEndSpaces)))
	}
	return lines, word
}

// mdSpansText is the plain text of a run of spans: what will be read,
// markup gone.
func mdSpansText(spans []mdSpan) string {
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.text)
	}
	return b.String()
}

// ---------------------------------------------------------------------
// Line classifiers
// ---------------------------------------------------------------------

// mdIndentOf counts a line's leading indent in columns, a tab being four.
func mdIndentOf(s string) int {
	n := 0
	for _, r := range s {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// mdStripIndent removes up to n columns of leading whitespace.
func mdStripIndent(s string, n int) string {
	for n > 0 && s != "" {
		switch s[0] {
		case ' ':
			s = s[1:]
			n--
		case '\t':
			s = s[1:]
			n -= 4
		default:
			return s
		}
	}
	return s
}

// mdIndentedCode reports whether a line is a four-space code line.
func mdIndentedCode(s string) bool {
	return mdIndentOf(s) >= 4 && strings.TrimSpace(s) != ""
}

// mdFenceOpen recognises an opening code fence and its info string. Only
// the first word of the info string is the language ("```go run" is Go);
// the rest is a directive for some other tool.
func mdFenceOpen(s string) (fence string, indent int, lang string, ok bool) {
	indent = mdIndentOf(s)
	if indent > 3 {
		return "", 0, "", false
	}
	t := strings.TrimLeft(s, " \t")
	for _, ch := range []string{"```", "~~~"} {
		if !strings.HasPrefix(t, ch) {
			continue
		}
		n := 0
		for n < len(t) && t[n] == ch[0] {
			n++
		}
		info := strings.TrimSpace(t[n:])
		// A backtick inside a backtick fence's info string is illegal —
		// that line is inline code in a paragraph, not a fence.
		if ch == "```" && strings.Contains(info, "`") {
			return "", 0, "", false
		}
		if f := strings.Fields(info); len(f) > 0 {
			lang = strings.ToLower(strings.TrimPrefix(f[0], "."))
		}
		return t[:n], indent, lang, true
	}
	return "", 0, "", false
}

// mdFenceCloses reports whether a line closes the given fence: the same
// character, at least as long, and nothing else on the line.
func mdFenceCloses(s, fence string) bool {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, fence) {
		return false
	}
	return strings.Trim(t, string(fence[0])) == ""
}

// mdATXHeading recognises "### Title", returning the level and the text
// with any closing run of hashes removed.
func mdATXHeading(s string) (level int, text string, ok bool) {
	if mdIndentOf(s) > 3 {
		return 0, "", false
	}
	t := strings.TrimLeft(s, " \t")
	n := 0
	for n < len(t) && t[n] == '#' {
		n++
	}
	if n == 0 || n > 6 {
		return 0, "", false
	}
	rest := t[n:]
	// "#hashtag" is not a heading — the spec requires a space, and
	// without that rule every tag in a document becomes an H1.
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return 0, "", false
	}
	rest = strings.TrimSpace(rest)
	rest = strings.TrimRight(rest, "#")
	return n, strings.TrimSpace(rest), true
}

// mdSetextRule recognises the "===" / "---" underline that turns the
// paragraph above it into a heading.
func mdSetextRule(s string) (level int, ok bool) {
	t := strings.TrimSpace(s)
	if t == "" || mdIndentOf(s) > 3 {
		return 0, false
	}
	if strings.Trim(t, "=") == "" {
		return 1, true
	}
	if strings.Trim(t, "-") == "" {
		return 2, true
	}
	return 0, false
}

// mdStartsBlock reports whether a line opens a block that can interrupt a
// paragraph, so prose above it ends without needing a blank line.
func mdStartsBlock(s string) bool {
	if _, _, _, ok := mdFenceOpen(s); ok {
		return true
	}
	if _, _, ok := mdATXHeading(s); ok {
		return true
	}
	if _, _, _, ok := mdListItem(s); ok {
		return true
	}
	if _, _, _, ok := mdHeadingTag(s); ok {
		return true
	}
	return mdQuoteDepth(s) > 0 || mdThematicBreak(s) || mdFoldCloses(s) || mdDetailsRe.MatchString(s) ||
		mdCommentOpens(s) || mdAdmonitionStarts(s) || mdNoteStarts(s)
}

// mdThematicBreak recognises "---" / "***" / "___" with optional spaces, and
// <hr>.
func mdThematicBreak(s string) bool {
	if mdIndentOf(s) > 3 {
		return false
	}
	t := strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if len(t) < 3 {
		return false
	}
	for _, ch := range "-*_" {
		if strings.Trim(t, string(ch)) == "" {
			return true
		}
	}
	return t[0] == '<' && mdRuleTagRe.MatchString(strings.TrimSpace(s))
}

// mdQuoteDepth counts the leading ">" markers on a line.
func mdQuoteDepth(s string) int {
	n := 0
	i := 0
	for i < len(s) {
		switch s[i] {
		case ' ', '\t':
			i++
		case '>':
			n++
			i++
			if i < len(s) && s[i] == ' ' {
				i++
			}
		default:
			return n
		}
	}
	return n
}

// mdStripQuote removes one leading ">" marker and the space after it.
func mdStripQuote(s string) string {
	t := strings.TrimLeft(s, " \t")
	if !strings.HasPrefix(t, ">") {
		return s
	}
	t = t[1:]
	return strings.TrimPrefix(t, " ")
}

// mdListItem recognises a list marker, returning the indent, the ordered
// marker ("" for a bullet), and the text after it, with the spaces at its end,
// which may ask for a line break (mdJoinLines).
func mdListItem(s string) (indent int, marker, rest string, ok bool) {
	indent = mdIndentOf(s)
	t := strings.TrimLeft(s, " \t")
	if t == "" {
		return 0, "", "", false
	}
	if c := t[0]; c == '-' || c == '*' || c == '+' {
		if len(t) > 1 && (t[1] == ' ' || t[1] == '\t') {
			return indent, "", strings.TrimLeft(t[1:], " \t"), true
		}
		return 0, "", "", false
	}
	n := 0
	for n < len(t) && t[n] >= '0' && t[n] <= '9' {
		n++
	}
	// Nine digits is already an absurd list; the bound is there so a
	// line of digits can never be mistaken for a marker.
	if n == 0 || n > 9 || n >= len(t) {
		return 0, "", "", false
	}
	if t[n] != '.' && t[n] != ')' {
		return 0, "", "", false
	}
	if n+1 >= len(t) || (t[n+1] != ' ' && t[n+1] != '\t') {
		return 0, "", "", false
	}
	num, err := strconv.Atoi(t[:n])
	if err != nil {
		return 0, "", "", false
	}
	return indent, strconv.Itoa(num) + string(t[n]), strings.TrimLeft(t[n+1:], " \t"), true
}

// mdTaskBox recognises a "[ ]" / "[x]" prefix on a list item's text. The
// box has to stand alone: "[x](u.md)" and "[x][ref]" are links whose text
// happens to be an x.
func mdTaskBox(s string) (checked bool, rest string, ok bool) {
	if len(s) < 3 || s[0] != '[' || s[2] != ']' {
		return false, s, false
	}
	if len(s) > 3 && s[3] != ' ' && s[3] != '\t' {
		return false, s, false
	}
	switch s[1] {
	case ' ':
		return false, strings.TrimSpace(s[3:]), true
	case 'x', 'X':
		return true, strings.TrimSpace(s[3:]), true
	}
	return false, s, false
}

// mdSplitRow splits a pipe-table row into cells, honouring backslash-
// escaped pipes and tolerating the optional leading/trailing pipes.
func mdSplitRow(s string) []string {
	t := strings.TrimSpace(s)
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")
	var cells []string
	var cur strings.Builder
	rs := []rune(t)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\\' && i+1 < len(rs) && rs[i+1] == '|' {
			cur.WriteRune('|')
			i++
			continue
		}
		if rs[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteRune(rs[i])
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

// mdDelimiterRow recognises a table's "| --- | :-: |" line and returns
// one alignment code per column (0 left, 1 center, 2 right).
func mdDelimiterRow(s string) ([]int, bool) {
	if !strings.Contains(s, "-") || !strings.Contains(s, "|") {
		return nil, false
	}
	cells := mdSplitRow(s)
	aligns := make([]int, 0, len(cells))
	for _, c := range cells {
		c = strings.TrimSpace(c)
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		body := strings.Trim(c, ":")
		if body == "" || strings.Trim(body, "-") != "" {
			return nil, false
		}
		switch {
		case left && right:
			aligns = append(aligns, 1)
		case right:
			aligns = append(aligns, 2)
		default:
			aligns = append(aligns, 0)
		}
	}
	return aligns, true
}
