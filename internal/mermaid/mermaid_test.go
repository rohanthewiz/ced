// =============================================================================
// File: internal/mermaid/mermaid_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rohanthewiz/ced/internal/cells"
)

// drawn parses and draws a diagram that is known to fit.
func drawn(t testing.TB, src string, width int) string {
	t.Helper()
	rows, ok := mustParse(t, src).Draw(width)
	if !ok {
		t.Fatalf("not drawn in %d columns:\n%s", width, src)
	}
	return picture(rows)
}

// checkDrawing compares a drawing with a picture, given with a line break in
// front so that it lines up in the source.
func checkDrawing(t *testing.T, src string, width int, want string) {
	t.Helper()
	if got := "\n" + drawn(t, src, width); got != want {
		t.Errorf("%s\ndraws\n%s\nwant\n%s", src, got, want)
	}
}

// TestParse_Kinds: the header says what a diagram is, whatever is ignored in
// front of it, and what ced has no drawing for is refused.
func TestParse_Kinds(t *testing.T) {
	for _, src := range []string{
		"graph LR\nA-->B", "flowchart\nA", "\n%% a comment\n%%{init: {}}%%\n  flowchart TD;\nA",
		"stateDiagram-v2\na --> b", "sequenceDiagram\nA->>B: x",
	} {
		if _, err := Parse(strings.Split(src, "\n")); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
	for _, src := range []string{
		"", "%% nothing", "pie\n\"a\": 1", "classDiagram\nA <|-- B", "gantt", "flowchart XY\nA", "flowchart TD",
		"flowcharts TD\nA", "sequenceDiagram", strings.Repeat("\n", maxLines) + "graph TD\nA",
	} {
		if _, err := Parse(strings.Split(src, "\n")); err == nil {
			t.Errorf("%.40q is read", src)
		}
	}
}

// TestParse_NamesTheStatement: a refusal says what it is about, in each
// kind of diagram.
func TestParse_NamesTheStatement(t *testing.T) {
	for _, src := range []string{"graph TD\nA --> B\n  C@{ shape: x }", "stateDiagram-v2\nA\n  C@{ shape: x }", "sequenceDiagram\nA->>B: x\n  C@{ shape: x }"} {
		if _, err := Parse(strings.Split(src, "\n")); !errors.Is(err, errSyntax) || !strings.HasSuffix(err.Error(), ": C@{ shape: x }") {
			t.Errorf("%q: %v", src, err)
		}
	}
}

// TestLabels_InSourceOrder: the texts come in the order they were written,
// not the one they are drawn in, each with its line.
func TestLabels_InSourceOrder(t *testing.T) {
	d := mustParse(t, "flowchart TD\n  A --> B\n  subgraph g[\"G\"]\n    B[\"bee\"] -->|\"to\"| C\n  end\n  A[\"ay\"]")
	var got []string
	for _, l := range d.Labels() {
		got = append(got, string(rune('0'+l.Line))+" "+string(l.Runes))
	}
	if want := []string{"2 G", "3 bee", "3 to", "3 C", "5 ay"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	// One text on two arrows is still one.
	if d = mustParse(t, "flowchart TD\nA -->|yes| B & C"); len(d.Labels()) != 4 {
		t.Errorf("%d texts, want 4", len(d.Labels()))
	}
}

// checkCells holds a drawing to what its callers rely on: no row wider than
// asked for, every cell of a text showing the rune it says it does, and no
// text, or part of one, left out.
func checkCells(t *testing.T, d *Diagram, rows [][]Cell, width int) {
	t.Helper()
	shown := map[[2]int]bool{}
	for y, row := range rows {
		if len(row) > width {
			t.Errorf("row %d is %d wide, not %d", y, len(row), width)
		}
		for x, c := range row {
			if c.R == 0 || c.R == '\n' {
				t.Errorf("%d,%d holds %q", x, y, c.R)
			}
			if c.Label == 0 {
				continue
			}
			want := d.Labels()[c.Label-1].Runes[c.Off]
			if c.R == cells.Filler {
				// More of a wide character, whose first cell must be just before.
				first := c
				first.R = want
				if !slices.Contains(row[max(0, x-cells.RuneWidth(want)+1):x], first) {
					t.Errorf("%d,%d is the rest of %q, which isn't there", x, y, want)
				}
				continue
			}
			if want != c.R {
				t.Errorf("%d,%d shows %q for %q", x, y, c.R, want)
			}
			shown[[2]int{c.Label, c.Off}] = true
		}
	}
	for i, l := range d.Labels() {
		for off, r := range l.Runes {
			if r != ' ' && r != '\n' && !shown[[2]int{i + 1, off}] {
				t.Errorf("%q isn't drawn whole: no %q at %d", string(l.Runes), r, off)
				break
			}
		}
	}
}

// FuzzDraw: whatever is in a mermaid block, reading it ends, and what is
// drawn of it is whole and as wide as it may be.
func FuzzDraw(f *testing.F) {
	for _, src := range []string{
		"flowchart TD\nA[\"a<br/>b\"] -->|\"x\"| B{c} & C((d))\nB -. e .-> A\nA --> A",
		"graph RL\nsubgraph s [\"t\"]\ndirection TB\na ==> b\nend\nc --- s\nc <--> a\nsubgraph e\nf\ng\nend",
		"stateDiagram-v2\n[*] --> A\nstate B {\n[*] --> C : x\nC --> [*]\n}\nA --> B\nnote left of A : hm\nstate D <<fork>>\nB --> D",
		"sequenceDiagram\nautonumber\nparticipant A as x y\nA->>+B: hi\nloop z\nB-->>-A: ho\nend\nNote over A,B: n\nB->>B: self",
		"sequenceDiagram\nalt a\nA-xB: 1\nelse b\nB-)A: 2\nrect red\nNote left of A: 3\nend\nend\nactivate A\nA->>C: 4",
		"sequenceDiagram\nparticipant A as 日本語\nA->>轆: 長い 文 &lt;b&#x3e;\nNote over A: 語",
		"graph LR\nA[日本語&nbsp;x] -->|語| B[a#quot;b&#8203;]",
	} {
		f.Add(src, 60)
	}
	f.Fuzz(func(t *testing.T, src string, width int) {
		if width < 1 || width > 200 || len(src) > 2000 {
			return
		}
		d, err := Parse(strings.Split(src, "\n"))
		if err != nil {
			return
		}
		if rows, ok := d.Draw(width); ok {
			checkCells(t, d, rows, width)
		}
	})
}

// TestDraw_ReadsOnly: drawing changes nothing about a diagram, so the same
// one can be drawn at any number of widths.
func TestDraw_ReadsOnly(t *testing.T) {
	for _, src := range []string{benchFlow, benchSeq} {
		d := mustParse(t, src)
		first, ok := d.Draw(84)
		if !ok {
			t.Fatalf("not drawn:\n%s", src)
		}
		checkCells(t, d, first, 84)
		d.Draw(50)
		d.Draw(8)
		if again, _ := d.Draw(84); picture(again) != picture(first) {
			t.Errorf("drawn differently the second time:\n%s\n%s", picture(first), picture(again))
		}
	}
}

// Diagrams of the size documentation has.
const (
	benchFlow = `flowchart TD
  U["a user at a browser"] -->|"https"| P{"behind a proxy?"}
  P -->|"yes"| N["the proxy<br/>ends TLS"]
  P -->|"no"| S
  N --> S
  subgraph srv["the server"]
    S["router"] --> H["handlers"]
    H --> M["model"]
    H --> V["views"]
    M <--> C["cache"]
  end
  M -->|"queries"| D[("database")]
  C -.->|"misses"| D
  V --> U
  subgraph ops["operations"]
    L["logs"]
    X["metrics"]
  end
  srv --> ops`
	benchSeq = `sequenceDiagram
  participant B as browser
  participant P as proxy
  participant S as server
  participant D as database
  B->>P: GET /things?page=2
  P->>+S: the same, with a header saying who asks
  S->>S: is the session still good?
  alt it is
    S->>D: select the page
    D-->>S: rows
    S-->>B: 200 and a table
  else it isn't
    S-->>-B: 303 to the login page
  end
  Note over P,S: one connection, kept open
  loop every minute
    P->>S: are you there?
  end`
)

// BenchmarkDraw reads and draws a diagram of each kind at a book's width.
func BenchmarkDraw(b *testing.B) {
	for name, src := range map[string]string{"flow": benchFlow, "sequence": benchSeq} {
		b.Run(name, func(b *testing.B) {
			lines := strings.Split(src, "\n")
			for b.Loop() {
				d, _ := Parse(lines)
				d.Draw(84)
			}
		})
	}
}

// TestDraw_Budget: a page is laid out while its reader waits, so even the
// largest graphs that are read must not take long, drawn or given up on.
func TestDraw_Budget(t *testing.T) {
	var b strings.Builder
	b.WriteString("flowchart TD\n")
	for i := range maxNodes {
		b.WriteString("n" + strings.Repeat("i", i%7+1) + string(rune('a'+i%26)) + string(rune('a'+i/26)) + " --> x" + string(rune('a'+i*7%26)) + "\n")
	}
	d, err := Parse(strings.Split(b.String(), "\n"))
	for n := maxNodes; err != nil && n > 0; n-- {
		d, err = Parse(strings.Split(b.String(), "\n")[:n])
	}
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	d.Draw(84)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("%d nodes took %v", d.graph.count, took)
	}
}
