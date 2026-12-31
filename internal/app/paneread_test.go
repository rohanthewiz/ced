// =============================================================================
// File: internal/app/paneread_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"testing"
	"time"
)

// TestPaneReads_OneAtATime walks the slot through its life: free, taken, the same
// row asked again (noted, not cancelled), another row (cancelled), free again.
func TestPaneReads_OneAtATime(t *testing.T) {
	var s paneReads
	if s.busy("a", false) {
		t.Fatal("an empty slot is busy")
	}
	r, ctx := s.begin("a", false)
	if !s.busy("a", false) || !r.again || r.left || ctx.Err() != nil {
		t.Fatalf("the same row asked again: %+v, ctx %v", r, ctx.Err())
	}
	if !s.busy("b", false) || !r.left || ctx.Err() == nil {
		t.Fatalf("another row asked for: %+v, ctx %v", r, ctx.Err())
	}
	// Back on the row it reads: still cut short, so still left.
	if !s.busy("a", false) || !r.left {
		t.Fatal("coming back to the row revived a cancelled read")
	}
	if !s.land(r) || s.busy("b", false) {
		t.Fatal("the slot isn't free after its read landed")
	}
}

// TestPaneReads_WhitespaceIsAnotherQuestion: the same row with the ignore-ws
// switch flipped leaves the read, like another row does.
func TestPaneReads_WhitespaceIsAnotherQuestion(t *testing.T) {
	var s paneReads
	r, ctx := s.begin("a", false)
	if !s.busy("a", true) || !r.left || ctx.Err() == nil {
		t.Fatalf("the read goes on under the old setting: %+v", r)
	}
}

// TestPaneReads_LostReadGivesUpItsPlace: past paneReadStale the slot counts as
// free, and the lost read coming in after all doesn't free its successor's.
func TestPaneReads_LostReadGivesUpItsPlace(t *testing.T) {
	var s paneReads
	lost, _ := s.begin("a", false)
	lost.startedAt = time.Now().Add(-2 * paneReadStale)
	if s.busy("a", false) {
		t.Fatal("a lost read still holds the slot")
	}
	next, _ := s.begin("a", false)
	defer next.cancel()
	lost.cancel()
	if s.land(lost) || s.cur != next {
		t.Fatal("the lost read freed the slot of the one after it")
	}
}

// TestPaneReads_EndWithTheApp: App.Close ends the read in flight, since its
// context descends from the one Close cancels.
func TestPaneReads_EndWithTheApp(t *testing.T) {
	var s paneReads
	_, ctx := s.begin("a", false)
	endReadChildren()
	if ctx.Err() == nil {
		t.Fatal("the read outlives the App")
	}
}

// TestPaneReads_Grace: a read with a grace goes on for that long after its start
// once it is left, and no longer. One that has already run past it ends at once.
func TestPaneReads_Grace(t *testing.T) {
	var s paneReads
	long, ctx := s.begin("a", false)
	long.grace = time.Hour
	if !s.busy("b", false) || !long.left || ctx.Err() != nil {
		t.Fatalf("left inside its grace: %+v, ctx %v", long, ctx.Err())
	}
	long.cancel()

	short, ctx := s.begin("a", false)
	short.grace = time.Millisecond
	s.busy("b", false)
	select {
	case <-ctx.Done():
	case <-time.After(testWait):
		t.Fatal("the grace never ran out")
	}

	spent, ctx := s.begin("a", false)
	spent.grace, spent.startedAt = time.Second, time.Now().Add(-2*time.Second)
	if s.busy("b", false); ctx.Err() == nil {
		t.Fatal("a read past its grace goes on after it was left")
	}
}
