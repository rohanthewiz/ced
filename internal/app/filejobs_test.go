// =============================================================================
// File: internal/app/filejobs_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// answerConfirm presses Yes or No in the confirm that is open.
func answerConfirm(t *testing.T, a *App, yes bool) {
	t.Helper()
	m, ok := a.modal.(*confirmModal)
	if !ok {
		t.Fatalf("no confirm is open, but %T", a.modal)
	}
	if yes {
		m.hover = 1
	}
	a.handleEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
}

// TestQuit_AsksWhileAFileJobRuns walks every door that ends the workspace: each
// asks one question, on No, and Yes goes through with it.
func TestQuit_AsksWhileAFileJobRuns(t *testing.T) {
	other := t.TempDir()
	for name, leave := range map[string]func(*App){
		"Esc q":               (*App).menuQuit,
		"✕":                   (*App).requestQuitFromButton,
		"open another folder": func(a *App) { a.requestOpenFolder(other) },
	} {
		t.Run(name, func(t *testing.T) {
			a := newTestApp(t, t.TempDir())
			job := a.fileJobBegin("copying big/ to /mnt/stick")
			leave(a)
			if a.quit {
				t.Fatal("left without asking")
			}
			answerConfirm(t, a, false) // the default
			if a.quit || a.modal != nil {
				t.Fatalf("after No: quit %v, dialog %T; want to stay with none", a.quit, a.modal)
			}
			leave(a)
			answerConfirm(t, a, true)
			if !a.quit || a.modal != nil {
				t.Fatalf("after Yes: quit %v, dialog %T; want out, with no second question", a.quit, a.modal)
			}
			if gone := a.nextRoot != ""; gone != (name == "open another folder") {
				t.Errorf("next folder %q", a.nextRoot)
			}
			a.quit, a.nextRoot = false, ""
			a.fileJobEnd(job)
			a.menuQuit()
			if !a.quit {
				t.Error("the job is over and quitting still asks")
			}
		})
	}
}

// TestQuit_FileJobThenUnsavedTab checks that the question doesn't stand in for
// the one about unsaved text, which comes after it.
func TestQuit_FileJobThenUnsavedTab(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, root)
	a.openFile(filepath.Join(root, "a.txt"))
	a.activeTabPtr().InsertString("x")
	a.fileJobBegin("zipping docs")
	a.menuQuit()
	answerConfirm(t, a, true)
	if a.quit || a.modal == nil {
		t.Fatalf("quit %v, dialog %T; want the unsaved-changes dialog", a.quit, a.modal)
	}
}

// TestFileJobsQuestion pins the wording, for one job and for several.
func TestFileJobsQuestion(t *testing.T) {
	one := []*fileJob{{"copying big/ to /mnt/stick"}}
	for n, want := range []string{
		"Still copying big/ to /mnt/stick. Leave it half done?",
		"Still copying big/ to /mnt/stick, and one more job is running. Leave them half done?",
		"Still copying big/ to /mnt/stick, and 2 more jobs are running. Leave them half done?",
	} {
		if got := fileJobsQuestion(append(one, make([]*fileJob, n)...)); got != want {
			t.Errorf("%d more: %q, want %q", n, got, want)
		}
	}
}

// TestFileJobs_EveryEngineIsListed runs each kind of background file work: it is
// on the list from its start until its answer has been handled.
func TestFileJobs_EveryEngineIsListed(t *testing.T) {
	for name, tc := range map[string]struct {
		start func(a *App, src, dir string)
		land  func(t *testing.T, a *App)
		says  string
	}{
		"paste": {
			func(a *App, src, dir string) {
				a.runCopyPlan([]copyPlanItem{{src: src, dest: filepath.Join(dir, "a.txt")}}, nil, "")
			},
			func(t *testing.T, a *App) { a.handleEvent(waitForPasteEvent(t, a)) }, "copying a.txt",
		},
		"copy to": {
			func(a *App, src, dir string) {
				a.runCopyPlan([]copyPlanItem{{src: src, dest: filepath.Join(dir, "a.txt")}}, nil, dir)
			},
			func(t *testing.T, a *App) { a.handleEvent(waitForPasteEvent(t, a)) }, "copying a.txt to ",
		},
		"zip": {
			func(a *App, src, _ string) { a.startZip(src) },
			func(t *testing.T, a *App) { a.handleEvent(waitForZipEvent(t, a)) }, "zipping a.txt",
		},
		"zip a set": {
			func(a *App, src, dir string) { a.startZipSet([]string{src, dir}) },
			func(t *testing.T, a *App) { a.handleEvent(waitForZipEvent(t, a)) }, "zipping 2 items",
		},
		"extract": {
			func(a *App, src, _ string) { a.startExtract([]string{src}) }, // not an archive; it fails, and ends
			func(t *testing.T, a *App) { a.handleEvent(waitForEvent[*extractDoneEvent](t, a)) }, "extracting a.txt",
		},
		"move to another disk": {
			func(a *App, src, dir string) {
				a.moveItems(&moveRun{into: dir}, []copyPlanItem{{src: src, dest: filepath.Join(dir, "a.txt")}})
			},
			func(t *testing.T, a *App) {
				a.handleEvent(waitForEvent[*moveCopiedEvent](t, a))
				if len(a.fileJobs) != 1 {
					t.Error("off the list between the copy and the delete")
				}
				a.handleEvent(waitForEvent[*moveDoneEvent](t, a))
			}, "moving a.txt to another disk",
		},
	} {
		t.Run(name, func(t *testing.T) {
			otherDisk(t)
			root := t.TempDir()
			src, dir := filepath.Join(root, "a.txt"), filepath.Join(root, "dir")
			if err := os.WriteFile(src, []byte("a\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			a := newTestApp(t, root)
			tc.start(a, src, dir)
			if len(a.fileJobs) != 1 || !strings.HasPrefix(a.fileJobs[0].what, tc.says) {
				t.Fatalf("%d jobs listed; want one, %q", len(a.fileJobs), tc.says)
			}
			tc.land(t, a)
			if len(a.fileJobs) != 0 {
				t.Errorf("still listed when it was over: %q", a.fileJobs[0].what)
			}
		})
	}
}
