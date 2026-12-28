// =============================================================================
// File: internal/mermaid/place_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-28
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package mermaid

import (
	"math"
	"math/rand"
	"slices"
	"testing"
)

// TestSettle_Known works out small cases by hand.
func TestSettle_Known(t *testing.T) {
	one := []float64{1, 1, 1}
	for _, c := range []struct {
		name      string
		want      []float64
		size, gap []int
		room      int
		at        []float64
	}{
		{"nothing in the way", []float64{0, 10, 20}, []int{3, 3, 3}, []int{0, 1, 1}, 100, []float64{0, 10, 20}},
		{"two in one place", []float64{10, 10, 30}, []int{4, 4, 4}, []int{0, 2, 2}, 100, []float64{7, 13, 30}},
		{"past the left edge", []float64{-5, 10, 20}, []int{3, 3, 3}, []int{0, 1, 1}, 100, []float64{0, 10, 20}},
		{"past the right edge", []float64{0, 10, 50}, []int{3, 3, 3}, []int{0, 1, 1}, 20, []float64{0, 10, 17}},
		{"no room at all", []float64{0, 10, 50}, []int{3, 3, 3}, []int{0, 1, 1}, 5, []float64{0, 4, 8}},
	} {
		if got := settle(c.want, one, c.size, c.gap, c.room); !slices.Equal(got, c.at) {
			t.Errorf("%s: %v, want %v", c.name, got, c.at)
		}
	}
}

// TestSettle_IsTheBest compares it, on random problems, with every small
// move away from its answer: none may be legal and cost less.
func TestSettle_IsTheBest(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for range 300 {
		n := 1 + r.Intn(6)
		want, weight := make([]float64, n), make([]float64, n)
		size, gap := make([]int, n), make([]int, n)
		total := 0
		for i := range n {
			want[i], weight[i], size[i] = float64(r.Intn(40)-5), float64(1+r.Intn(5)), 1+r.Intn(6)
			if i > 0 {
				gap[i] = r.Intn(3)
			}
			total += size[i] + gap[i]
		}
		room := total + r.Intn(20)
		at := settle(want, weight, size, gap, room)
		legal := func(at []float64) bool {
			for i := range at {
				if at[i] < -1e-9 || at[i]+float64(size[i]) > float64(room)+1e-9 || i > 0 && at[i] < at[i-1]+float64(size[i-1]+gap[i])-1e-9 {
					return false
				}
			}
			return true
		}
		cost := func(at []float64) float64 {
			c := 0.0
			for i := range at {
				c += weight[i] * (at[i] - want[i]) * (at[i] - want[i])
			}
			return c
		}
		if !legal(at) {
			t.Fatalf("%v overlaps or is outside: sizes %v, gaps %v, room %d", at, size, gap, room)
		}
		// The cost is convex, so moving any stretch of them a little is
		// enough to find out.
		for i := range n {
			for j := i; j < n; j++ {
				for _, d := range []float64{-0.01, 0.01} {
					moved := slices.Clone(at)
					for k := i; k <= j; k++ {
						moved[k] += d
					}
					if legal(moved) && cost(moved) < cost(at)-1e-9 {
						t.Fatalf("%v is better than %v for %v", moved, at, want)
					}
				}
			}
		}
	}
}

// TestRound: places that are whole numbers apart stay so.
func TestRound(t *testing.T) {
	for _, x := range []float64{0, 0.49, 0.5, 7.5, 8.51} {
		if round(x+3)-round(x) != 3 {
			t.Errorf("%v and %v round to %d and %d", x, x+3, round(x), round(x+3))
		}
	}
	if round(2.5) != 3 || round(2.4) != 2 || math.Abs(float64(round(-0.2))) != 0 {
		t.Error("not the nearest")
	}
}

// TestPlace_StraightArrows: boxes of different widths still have their arrows
// right below each other, and the one past another rank runs beside it.
func TestPlace_StraightArrows(t *testing.T) {
	checkDrawing(t, "flowchart TD\nA[start] --> B[\"a much longer one\"] --> C[end]\nA --> C", 48, `
            ┌───────┐
            │ start │
            └┬──────┘
             ├────────┐
             ▼        │
┌───────────────────┐ │
│ a much longer one │ │
└───────────────┬───┘ │
                ├─────┘
                ▼
             ┌─────┐
             │ end │
             └─────┘
`)
}

// TestPlace_LinesMeetTheirLabels: however short a label is, the line above it
// and the one below end at it, not beside it.
func TestPlace_LinesMeetTheirLabels(t *testing.T) {
	src := "flowchart TD\nA[\"a wide box at the top\"] --> B[\"another\"]\nB -->|no| A\nB -->|x| C\nB -->|perhaps| D"
	d := mustParse(t, src)
	for w := 24; w < 60; w++ {
		if c := d.graph.try(w, false, false); c != nil {
			checkPicture(t, src, d, c.cells(), false)
		}
	}
}
