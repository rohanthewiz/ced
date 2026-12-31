// =============================================================================
// File: internal/kittyimg/kittyimg_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package kittyimg

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// TestNewID pins what a number has to be: a colour tcell sends as an index,
// a third mark that exists, and no two alike until they run out.
func TestNewID(t *testing.T) {
	seen := map[ID]bool{}
	for n := range idCount {
		id := NewID(0xff, n)
		if c := id.Color(); c < firstColor || c > 255 {
			t.Fatalf("NewID(ff, %d) has colour %d", n, c)
		}
		if id&0x00ffff00 != 0 {
			t.Fatalf("NewID(ff, %d) = %x: a palette colour can't tell the middle bytes", n, id)
		}
		if seen[id] {
			t.Fatalf("NewID(ff, %d) = %x came before", n, id)
		}
		seen[id] = true
	}
	if NewID(3, 0) != NewID(3, idCount) {
		t.Error("the numbers should come round")
	}
}

// TestID_Cell checks a cell's marks, and that it is one character one cell wide
// to tcell. Any wider and the columns to its right would shift.
func TestID_Cell(t *testing.T) {
	id := NewID(2, 26) // 42 + (2 << 24), the example in the protocol's text
	if got, want := id.Cell(0, 1), "\U0010EEEE\u0305\u030D\u030E"; got != want {
		t.Errorf("Cell(0, 1) = %+q, want %+q", got, want)
	}
	var cb tcell.CellBuffer
	cb.Resize(1, 1)
	for n := range MaxCells {
		c := id.Cell(n, MaxCells-1-n)
		rest, w := cb.Put(0, 0, c+"x", tcell.StyleDefault)
		if got, _, _ := cb.Get(0, 0); got != c || rest != "x" || w != 1 {
			t.Fatalf("cell %d: %+q splits into %+q and %+q, width %d", n, c, got, rest, w)
		}
	}
}

// TestID_Upload pins the shape of an upload: the keys on the first sequence
// only, nothing over 4096 bytes, and the picture whole when put together.
func TestID_Upload(t *testing.T) {
	for name, size := range map[string]int{"empty": 0, "one piece": 100, "exactly one": chunk / 4 * 3, "several": 10_000} {
		data := bytes.Repeat([]byte("p\x00ng"), size/4+1)[:size]
		var got strings.Builder
		var seqs []string
		for s := range NewID(1, 0).Upload(30, 12, data, false) {
			seqs = append(seqs, s)
			keys, part, ok := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(s, ReplyStart), ReplyEnd), ";")
			if !ok || len(part) > chunk {
				t.Fatalf("%s: bad sequence %.80q", name, s)
			}
			got.WriteString(part)
			first, last := len(seqs) == 1, len(part) < chunk || got.Len() == base64.StdEncoding.EncodedLen(size)
			if want := "a=T,U=1,f=100,i=16777232,p=1,c=30,r=12,"; strings.HasPrefix(keys, want) != first {
				t.Errorf("%s: sequence %d has keys %q", name, len(seqs), keys)
			}
			if strings.HasSuffix(keys, "m=0") != last {
				t.Errorf("%s: sequence %d ends in %q, last %v", name, len(seqs), keys, last)
			}
		}
		if back, err := base64.StdEncoding.DecodeString(got.String()); err != nil || !bytes.Equal(back, data) {
			t.Errorf("%s: the picture didn't survive (%v)", name, err)
		}
	}
	for s := range NewID(1, 0).Upload(1, 1, nil, true) {
		if !strings.Contains(s, "q=2") {
			t.Errorf("a quiet upload asks for an answer: %q", s)
		}
	}
}

// TestCommands pins the short sequences.
func TestCommands(t *testing.T) {
	id := NewID(0, 26)
	for want, got := range map[string]string{
		"\x1b_Ga=p,U=1,i=42,p=1,c=3,r=2,q=1\x1b\\":             id.Place(3, 2),
		"\x1b_Ga=d,d=I,i=42,q=2\x1b\\":                         id.Delete(),
		"\x1b_Ga=q,i=42,s=1,v=1,t=d,f=24;AAAA\x1b\\":           id.Query(),
		"\x1b_Ga=q,i=42,e=T,U=1\x1b\\":                         id.QueryPlaceholders(),
		"\x1bPtmux;\x1b\x1b_Ga=d,d=I,i=42,q=2\x1b\x1b\\\x1b\\": Tmux(id.Delete()),
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// TestParseReply covers the answers terminals give, and what isn't one.
func TestParseReply(t *testing.T) {
	for in, want := range map[string]Reply{
		"i=31;OK":                     {ID: 31},
		"i=31,p=1;OK":                 {ID: 31},
		"i=4278190096;OK":             {ID: 4278190096},
		"i=31;ENOENT:image not found": {ID: 31, Err: "ENOENT:image not found"},
		"i=31;EBADPNG:a;b":            {ID: 31, Err: "EBADPNG:a;b"},
		"i=31;":                       {ID: 31, Err: "no reason given"},
		"i=32,e=T,C=1,U=1;OK":         {ID: 32, Placeholders: true},
		"i=32,e=T;OK":                 {ID: 32},
		"i=32,e=T,U=1;EINVAL":         {ID: 32, Err: "EINVAL"},
	} {
		if got, ok := ParseReply(in); !ok || got != want {
			t.Errorf("ParseReply(%q) = %+v, %v, want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "OK", ";OK", "i=0;OK", "i=x;OK", "i=-1;OK", "i=4294967296;OK", "p=1;OK"} {
		if got, ok := ParseReply(in); ok {
			t.Errorf("ParseReply(%q) = %+v, want a refusal", in, got)
		}
	}
}

// FuzzParseReply: whatever a terminal sends, a reply that is taken names a
// picture, and never says yes and no at once.
func FuzzParseReply(f *testing.F) {
	for _, s := range []string{"i=31;OK", "i=31,p=1;ENOENT:x", "i=32,e=T,U=1;OK", ";;", "i=,=;"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		r, ok := ParseReply(s)
		if ok && r.ID == 0 || r.Placeholders && r.Err != "" {
			t.Errorf("ParseReply(%q) = %+v, %v", s, r, ok)
		}
	})
}
