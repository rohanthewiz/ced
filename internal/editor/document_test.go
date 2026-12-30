// =============================================================================
// File: internal/editor/document_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package editor

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestDoc_NoFieldIsOnBothSides: a field of Tab with the name of one of Doc's
// would hide it. Everything would go on compiling, and half the code would
// read one and half the other.
func TestDoc_NoFieldIsOnBothSides(t *testing.T) {
	doc, tab := reflect.TypeOf(Doc{}), reflect.TypeOf(Tab{})
	for i := 0; i < tab.NumField(); i++ {
		if _, both := doc.FieldByName(tab.Field(i).Name); both {
			t.Errorf("%s is a field of both Tab and Doc", tab.Field(i).Name)
		}
	}
	if f, ok := tab.FieldByName("Doc"); !ok || !f.Anonymous || f.Type.Kind() != reflect.Pointer {
		t.Error("Tab does not embed *Doc: two views could not share one")
	}
}

// TestNewTab_EachOpenHasItsOwnDoc: opening a path always makes a new document,
// for text, for a file that isn't there yet and for an untitled tab. Sharing
// one is only ever asked for.
func TestNewTab_EachOpenHasItsOwnDoc(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, filepath.Join(dir, "new.txt"), ""} {
		a, err := NewTab(path)
		if err != nil {
			t.Fatalf("%q: %v", path, err)
		}
		b, err := NewTab(path)
		if err != nil {
			t.Fatalf("%q: %v", path, err)
		}
		if a.Doc == nil || a.Doc == b.Doc {
			t.Fatalf("%q: documents %p and %p", path, a.Doc, b.Doc)
		}
		a.InsertString("x")
		if !a.Dirty || b.Dirty || a.Buffer.String() == b.Buffer.String() {
			t.Errorf("%q: an edit in one tab reached the other", path)
		}
	}
}
