// =============================================================================
// File: internal/kittyimg/marks_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package kittyimg

import (
	"slices"
	"testing"
	"unicode"
)

// TestMarks is the smoke test of the table: its length, its ends, in order with
// nothing twice, and nothing in it that isn't a mark.
func TestMarks(t *testing.T) {
	if MaxCells != 297 || marks[0] != 0x0305 || marks[1] != 0x030D || marks[MaxCells-1] != 0x1D244 {
		t.Errorf("%d marks from %U to %U", MaxCells, marks[0], marks[MaxCells-1])
	}
	if !slices.IsSorted(marks[:]) || len(slices.Compact(slices.Clone(marks[:]))) != MaxCells {
		t.Error("the marks are out of order, or one is there twice")
	}
	for n, m := range marks {
		if !unicode.Is(unicode.Mn, m) {
			t.Errorf("mark %d, %U, isn't a combining mark", n, m)
		}
	}
}
