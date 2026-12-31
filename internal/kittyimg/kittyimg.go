// =============================================================================
// File: internal/kittyimg/kittyimg.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package kittyimg speaks the part of the kitty graphics protocol that shows
// a picture in a program whose screen is drawn by a library, as ced's is by
// tcell (N-183).
//
// The protocol can also paint a picture at the cursor, over whatever cells are
// there. A library knows nothing of that: it would write over the picture, or
// leave it standing when the text under it scrolls. UNICODE PLACEHOLDERS turn
// it round. The picture is sent once and given a size in cells, and from then
// on it is text:
//
//	ESC _G a=T,U=1,i=ID,c=3,r=2 ; <png> ESC \        sent past tcell, once
//
//	▨₀₀ ▨₀₁ ▨₀₂      each ▨ is U+10EEEE with combining marks for its row and
//	▨₁₀ ▨₁₁ ▨₁₂      column, in the colour ID: ordinary cells, drawn by tcell
//
// So a picture scrolls, is covered by a menu and comes back from under it with
// no code for any of that, and a frame sends only the cells that changed.
//
// This package builds the sequences, the cells and the pixels, and reads the
// answers. Which terminal may be sent them, when, and what is on the page is
// the app's business (internal/app/pictures.go).
package kittyimg

import (
	"encoding/base64"
	"fmt"
	"iter"
	"strconv"
	"strings"
)

const (
	// Placeholder is the character that stands for one cell of a picture.
	Placeholder = '\U0010EEEE'

	// placement is the one placement each picture has. Sending it again under
	// its number resizes the picture without sending the pixels.
	placement = 1

	// chunk is the most base64 one sequence may carry, by the protocol.
	chunk = 4096

	esc = "\x1b_G"
	st  = "\x1b\\"
)

// ID names a picture in the terminal. The numbers are shared with every other
// program there, so the top byte is a session's own (NewID).
type ID uint32

// The low byte is told by a palette colour. The first 16 are left out: tcell
// writes those in another form (SGR 30-37, 90-97), and this way there is only
// the one to rely on.
const (
	firstColor = 16
	idCount    = 256 - firstColor
)

// NewID is the nth picture of a session, n counting from 0. A number comes
// round again after 240 pictures.
//
// The colour could tell 24 bits, but only where tcell sends RGB; without that
// it would pick the nearest palette colour, which names another picture. A
// palette index goes through as it is everywhere, and the third mark of a cell
// carries the byte that keeps sessions apart.
func NewID(session byte, n int) ID {
	return ID(uint32(session)<<24 | uint32(firstColor+n%idCount))
}

// Color is the palette index that a cell of the picture has as its foreground.
func (id ID) Color() int { return int(id & 0xff) }

// Cell is the text of the cell that shows row, col of the picture. Both count
// from 0 and must be below MaxCells.
//
// All three marks are written out. A cell may leave them to its left
// neighbour, which is shorter, but that neighbour may be under a popup.
func (id ID) Cell(row, col int) string {
	return string([]rune{Placeholder, marks[row], marks[col], marks[id>>24]})
}

// Upload is the sequences that send a PNG as picture id and size it to a grid
// of cols × rows cells. The terminal keeps the picture's shape and centres it
// in the grid. Nothing is shown until cells name it. It answers with a Reply
// for id once all of them have arrived, unless quiet.
//
// They have to go out in order with no other graphics command in between; any
// other output may come between two of them.
func (id ID) Upload(cols, rows int, png []byte, quiet bool) iter.Seq[string] {
	return func(yield func(string) bool) {
		q := ""
		if quiet {
			q = ",q=2"
		}
		data := base64.StdEncoding.EncodeToString(png)
		for first := true; first || data != ""; first = false {
			part := data[:min(chunk, len(data))]
			data = data[len(part):]
			more := 0
			if data != "" {
				more = 1
			}
			keys := fmt.Sprintf("m=%d%s", more, q)
			if first {
				keys = fmt.Sprintf("a=T,U=1,f=100,i=%d,p=%d,c=%d,r=%d,%s", id, placement, cols, rows, keys)
			}
			if !yield(esc + keys + ";" + part + st) {
				return
			}
		}
	}
}

// Place gives a picture that was sent before another grid. Only a failure is
// answered: the terminal no longer has the picture (ENOENT).
func (id ID) Place(cols, rows int) string {
	return fmt.Sprintf("%sa=p,U=1,i=%d,p=%d,c=%d,r=%d,q=1%s", esc, id, placement, cols, rows, st)
}

// Delete takes a picture and its pixels out of the terminal. It also ends an
// upload that was broken off.
func (id ID) Delete() string {
	return fmt.Sprintf("%sa=d,d=I,i=%d,q=2%s", esc, id, st)
}

// Query asks whether the terminal takes pictures at all, by offering a pixel
// it won't keep. A terminal that does answers OK; one that doesn't is silent.
func (id ID) Query() string {
	return fmt.Sprintf("%sa=q,i=%d,s=1,v=1,t=d,f=24;AAAA%s", esc, id, st)
}

// QueryPlaceholders asks for placeholders by name, for a terminal that may
// take pictures but not in this form (Reply.Placeholders). Only recent
// terminals answer, so silence says nothing about an older one.
func (id ID) QueryPlaceholders() string {
	return fmt.Sprintf("%sa=q,i=%d,e=T,U=1%s", esc, id, st)
}

// Tmux wraps a sequence for the terminal that tmux runs in. tmux passes it on
// when its allow-passthrough option is on, and drops it otherwise.
func Tmux(seq string) string {
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + st
}

// ReplyStart and ReplyEnd are what an answer stands between in the terminal's
// input.
const (
	ReplyStart = esc
	ReplyEnd   = st
)

// Reply is a terminal's answer to one of the sequences above.
type Reply struct {
	ID ID
	// Err is empty when it went well, else the terminal's words, which start
	// with a code: "ENOENT:image not found".
	Err string
	// Placeholders is a yes to QueryPlaceholders.
	Placeholders bool
}

// ParseReply reads what stood between ReplyStart and ReplyEnd: "i=31,p=1;OK".
// It reports false for anything else, a reply without a number included,
// since there is no telling what it is about.
func ParseReply(s string) (Reply, bool) {
	keys, msg, ok := strings.Cut(s, ";")
	if !ok {
		return Reply{}, false
	}
	var r Reply
	var feature, virtual bool
	for kv := range strings.SplitSeq(keys, ",") {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "i":
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil || n == 0 {
				return Reply{}, false
			}
			r.ID = ID(n)
		case "e":
			feature = v == "T"
		case "U":
			virtual = v == "1"
		}
	}
	if msg != "OK" {
		if r.Err = msg; msg == "" {
			r.Err = "no reason given"
		}
	}
	r.Placeholders = feature && virtual && r.Err == ""
	return r, r.ID != 0
}
