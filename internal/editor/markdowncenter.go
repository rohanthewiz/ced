// =============================================================================
// File: internal/editor/markdowncenter.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// markdowncenter.go leaves out the pair of tags that centres something. Markdown
// has no way to say it, so nearly every README with a logo has one:
//
//	<p align="center">
//	  <img src="logo.png" alt="Logo">          ▣ Logo
//	</p>
//
// Raw HTML is otherwise shown as written (markdowninline.go), because hiding it
// could lose something the author meant to be read. These tags say WHERE a thing
// goes and nothing about it, and a page as narrow as the pane has no other place
// to put it. What is between them is drawn as ever, at the left.
//
// It is done to the LINES, before the walk (mdRenderer.uncenter), not by a block
// kind of its own: the two tags may be on one line, or have half the document
// between them, any markdown included. With the tags cut out of the lines, every
// block in there is met by the walk as if they had never been written, and since
// no line comes or goes, rows still name the right source line.
//
// Two things a tag did for the lines around it have to be kept up without it:
//
//   - IT ENDED THE PARAGRAPH. Two centred lines, one under the other, are two
//     paragraphs. The lines that begin a new one are noted (mdRenderer.breaks).
//
//   - IT MADE THEM HTML, in which an indent means nothing. "    <img …>" below a
//     line that is now blank would be a block of code, so the indent goes too.
//
// STRICT, as a fold is (markdownfold.go): only a whole pair goes, only when the
// opening tag begins its line and the closing one ends its own, and only when it
// says nothing but how to align. A <div class="grid"> stays, and so does every tag
// in code. Of a pair with an id the anchor is kept.

package editor

import (
	"html"
	"regexp"
	"slices"
	"strings"
)

var (
	// mdAlignTagRe finds the start of a tag that can centre, open or closed.
	mdAlignTagRe = regexp.MustCompile(`(?i)<(/?)(p|div|center)(?:[\s/>]|$)`)

	// mdAlignStyleRe is a style attribute that only aligns.
	mdAlignStyleRe = regexp.MustCompile(`(?i)^\s*text-align\s*:\s*[a-z]+\s*;?\s*$`)
)

// mdAlignTag is one tag found on a line, at [at, end) of it. may says it can be
// cut if its other half can: put is what is left in its place, an anchor for the
// id it had.
type mdAlignTag struct {
	name          string
	line, at, end int
	closes, may   bool
	put           string
}

// uncenter cuts the pairs of centring tags out of r.lines, from line from on. The
// caller's slice, which may be the buffer's own, is left alone.
//
// It is for whoever starts on lines nobody has looked at yet: a document, the
// inside of a quote, the body of a box or a note, whose lines first have to lose
// their marks. A fold's body is part of lines that have been through here.
func (r *mdRenderer) uncenter(from int) {
	if !slices.ContainsFunc(r.lines, func(ln string) bool { return strings.Contains(ln, "</") }) {
		return // no closing tag, no pair: nearly every document
	}
	lines := slices.Clone(r.lines)
	var open []mdAlignTag
	names := map[string]int{} // how many of each name are in open
	cuts := map[int][]mdAlignTag{}
	fence := ""
	inHTML := false // below one of these tags, with no blank line since
	for i := from; i < len(lines); i++ {
		ln := lines[i]
		if fence != "" {
			if mdFenceCloses(ln, fence) {
				fence = ""
			}
			continue
		}
		if fc, _, _, ok := mdFenceOpen(ln); ok {
			fence, inHTML = fc, false
			continue
		}
		if next, ok := mdCommentAt(lines, i); ok {
			i = next - 1
			continue
		}
		// A quote's lines are looked at when it is drawn. A list has a use for
		// its indents, and so has whatever comes under it.
		if _, _, _, item := mdListItem(ln); item || mdQuoteDepth(ln) > 0 || strings.TrimSpace(ln) == "" {
			inHTML = false
			if !item {
				continue
			}
		}
		if mdIndentedCode(ln) {
			if !inHTML {
				continue // code, or the body of a box or a note
			}
			ln = strings.TrimLeft(ln, " \t")
			lines[i] = ln
		}
		for _, tag := range mdAlignTags(ln) {
			tag.line = i
			inHTML = inHTML || tag.may
			if !tag.closes {
				open = append(open, tag)
				names[tag.name]++
				continue
			}
			// The nearest one of its name. Those opened since then were never
			// closed, as a <p> needn't be. Asking first whether there is one
			// makes this linear: whatever is stepped over is gone.
			for found := names[tag.name] == 0; !found; {
				o := open[len(open)-1]
				open = open[:len(open)-1]
				names[o.name]--
				if found = o.name == tag.name; found && o.may && tag.may {
					cuts[o.line] = append(cuts[o.line], o)
					cuts[i] = append(cuts[i], tag)
				}
			}
		}
	}
	if len(cuts) == 0 {
		return
	}
	for i, tags := range cuts {
		slices.SortFunc(tags, func(a, b mdAlignTag) int { return a.at - b.at })
		var kept strings.Builder
		from := 0
		for _, tag := range tags {
			kept.WriteString(lines[i][from:tag.at] + tag.put)
			from = tag.end
		}
		ln := kept.String() + lines[i][from:]
		lines[i] = ln
		if strings.TrimSpace(ln) == "" {
			continue // a blank line parts paragraphs by itself
		}
		for _, tag := range tags {
			if tag.closes {
				r.breaks[i+1+r.srcBase] = true
			} else {
				r.breaks[i+r.srcBase] = true
			}
		}
	}
	r.lines = lines
}

// mdAlignTags lists the tags of a line that can centre, the ones in code spans
// left out.
func mdAlignTags(ln string) []mdAlignTag {
	if !strings.Contains(ln, "<") {
		return nil
	}
	var out []mdAlignTag
	start := 0          // all before it is tags that may go
	done := 0           // the end of the last tag: two of them never share text
	ticks, seen := 0, 0 // the backticks in ln[:seen], counted once: a line can be long
	for _, m := range mdAlignTagRe.FindAllStringSubmatchIndex(ln, -1) {
		if m[0] < done {
			continue // in a value of the tag before
		}
		tag := mdAlignTag{name: strings.ToLower(ln[m[4]:m[5]]), at: m[0], closes: m[3] > m[2]}
		ticks, seen = ticks+strings.Count(ln[seen:tag.at], "`"), tag.at
		if ticks%2 == 1 {
			continue
		}
		if tag.closes {
			// Its own '>', not the next one on the line, which may be the end
			// of another tag: "</p  b</center>".
			n := strings.IndexByte(ln[m[5]:], '>')
			if n < 0 || strings.TrimSpace(ln[m[5]:m[5]+n]) != "" {
				continue
			}
			tag.end = m[5] + n + 1
			done = tag.end
			out = append(out, tag)
			continue
		}
		// An opening tag nobody can read, one over two lines, still has a
		// closing one somewhere, which mustn't be taken for another's.
		if t := mdHTMLTagRe.FindStringSubmatch(ln[tag.at:min(tag.at+mdMaxTagLen, len(ln))]); t != nil {
			if strings.HasSuffix(t[0], "/>") {
				continue // <p/>, meant as a break
			}
			tag.end = tag.at + len(t[0])
			done = tag.end
			var id string
			if id, tag.may = mdOnlyAligns(tag.name, t[2]); id != "" {
				tag.put = `<a name="` + html.EscapeString(id) + `"></a>`
			}
			tag.may = tag.may && strings.TrimSpace(ln[start:tag.at]) == ""
			if tag.may {
				start = tag.end
			}
		}
		out = append(out, tag)
	}
	// Closing tags from the right, for as long as there is only space between.
	for k, tail := len(out)-1, len(ln); k >= 0 && out[k].closes && strings.TrimSpace(ln[out[k].end:tail]) == ""; k-- {
		out[k].may, tail = true, out[k].at
	}
	return out
}

// mdOnlyAligns reports whether a tag, by its name and the text of its attributes,
// does nothing but align what is in it, and the id it has besides. A bare <p> or
// <div> doesn't even do that. It stays, as other HTML does.
func mdOnlyAligns(name, attrs string) (id string, ok bool) {
	ok = name == "center"
	for _, attr := range mdHTMLAttrRe.FindAllStringSubmatch(attrs, -1) {
		val := html.UnescapeString(attr[2] + attr[3] + attr[4])
		switch strings.ToLower(attr[1]) {
		case "align":
			ok = true
		case "style":
			if !mdAlignStyleRe.MatchString(val) {
				return "", false
			}
			ok = true
		case "id":
			id = val
		default:
			return "", false
		}
	}
	// What is left is attributes without a value, and they say something.
	return id, ok && strings.TrimSpace(mdHTMLAttrRe.ReplaceAllString(attrs, "")) == ""
}

// startsBlock reports whether line j can't carry on the paragraph above it,
// centring tags that were cut out of it included.
func (r *mdRenderer) startsBlock(j int) bool {
	return r.breaks[j+r.srcBase] || mdStartsBlock(r.lines[j])
}
