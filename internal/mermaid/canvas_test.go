// =============================================================================
// File: internal/mermaid/canvas_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import "testing"

// TestCanvas_LinesJoin: strokes of one net add up to corners and tees.
func TestCanvas_LinesJoin(t *testing.T) {
	c := &canvas{w: 5}
	net := c.newNet()
	c.line(0, 0, vertical, solid, net, Line)
	c.line(0, 0, right, solid, net, Line)
	c.line(1, 0, horizontal, solid, net, Line)
	c.line(2, 0, left|down, solid, net, Line)
	c.line(2, 1, vertical, dotted, net, Line)
	c.line(3, 1, horizontal, dotted, net, Line)
	c.line(4, 1, left|up, heavy, net, Line)
	if got := picture(c.cells()); c.clash || got != "├─┐\n  ┆┄┛\n" {
		t.Errorf("clash %v, drew\n%s", c.clash, got)
	}
}

// TestCanvas_CrossingIsABridge: two nets may cross at a right angle, and
// that doesn't look like a junction. Either may come first.
func TestCanvas_CrossingIsABridge(t *testing.T) {
	for _, order := range [][2]arms{{vertical, horizontal}, {horizontal, vertical}} {
		c := &canvas{w: 1}
		for _, a := range order {
			c.line(0, 0, a, solid, c.newNet(), Line)
		}
		if got := picture(c.cells()); c.clash || got != "│\n" {
			t.Errorf("clash %v, drew %q", c.clash, got)
		}
	}
}

// TestCanvas_Clashes: everything that would show a connection that isn't
// there throws the drawing away.
func TestCanvas_Clashes(t *testing.T) {
	for name, draw := range map[string]func(c *canvas){
		"along each other": func(c *canvas) { c.line(1, 1, vertical, solid, 1, Line); c.line(1, 1, vertical, solid, 2, Line) },
		"on a corner":      func(c *canvas) { c.line(1, 1, up|right, solid, 1, Line); c.line(1, 1, horizontal, solid, 2, Line) },
		"a third one": func(c *canvas) {
			c.line(1, 1, vertical, solid, 1, Line)
			c.line(1, 1, horizontal, solid, 2, Line)
			c.line(1, 1, horizontal, solid, 3, Line)
		},
		"through a border": func(c *canvas) { c.box(0, 0, 3, 3, square, solid, Border); c.line(1, 0, vertical, solid, 1, Line) },
		"through a text":   func(c *canvas) { c.put(1, 1, Cell{R: 'x'}); c.line(1, 1, vertical, solid, 1, Line) },
		"a text on a line": func(c *canvas) { c.line(1, 1, vertical, solid, 1, Line); c.put(1, 1, Cell{R: 'x'}) },
		"joining a corner": func(c *canvas) { c.box(0, 0, 3, 3, square, solid, Border); c.join(0, 0, up) },
		"joining nothing":  func(c *canvas) { c.join(1, 1, up) },
		"piercing a node":  func(c *canvas) { c.box(0, 0, 3, 3, square, solid, Border); c.pierce(1, 0, vertical, solid, 1) },
		"past the edge":    func(c *canvas) { c.put(3, 0, Cell{R: 'x'}) },
	} {
		c := &canvas{w: 3}
		if draw(c); !c.clash {
			t.Errorf("%s: no clash, drew\n%s", name, picture(c.cells()))
		}
	}
}

// TestCanvas_BoxAndCaption: a line leaves a box through a tee, goes through a
// frame as a bridge, and a caption goes where neither is.
func TestCanvas_BoxAndCaption(t *testing.T) {
	c := &canvas{w: 14}
	c.box(0, 0, 14, 3, square, solid, Frame)
	c.join(9, 2, down)
	c.pierce(4, 0, vertical, solid, c.newNet())
	name := []rune("abc")
	l := textLine{{name[0], 1, 0}, {name[1], 1, 1}, {name[2], 1, 2}}
	if !c.caption(2, 13, 0, l) || c.clash {
		t.Error("no room for the caption")
	}
	if got, want := picture(c.cells()), "┌───│ abc ───┐\n│            │\n└────────┬───┘\n"; got != want {
		t.Errorf("drew\n%s\nwant\n%s", got, want)
	}
	if c.caption(2, 13, 0, append(append(l, l...), l...)) {
		t.Error("a caption went over a line")
	}
}

// TestCanvas_LateDrawingWaits: what is put off sees every line.
func TestCanvas_LateDrawingWaits(t *testing.T) {
	c, seen := &canvas{w: 1}, false
	c.late = append(c.late, func() { seen = c.at(0, 0).arms != 0 })
	c.line(0, 0, vertical, solid, 1, Line)
	if c.finish(); !seen || c.late != nil {
		t.Errorf("seen %v, still waiting %d", seen, len(c.late))
	}
}
