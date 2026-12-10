// =============================================================================
// File: internal/app/catsopenfile.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-10
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// catsopenfile.go is ced's half of cats' pane.open_file: "⌘-click a path
// anywhere in cats and it opens in the editor, at the line".
//
// cats does not run an editor CLI for that. It works out WHICH editor pane
// should hear the request (the nearest one, on the file's machine) and emits
// a pane_open_file event at that pane on the control stream. ced is already
// subscribed to that stream for pane_notify and the theme, so acting on the
// request is one more name in the filter and the handler below:
//
//	browser ⌘-click ──▶ catway pane.open_file ──▶ pane_open_file {pane: N}
//	                                                   │ (event stream)
//	                      every subscribed ced ◀───────┘
//	                      └─ only the one whose own pane is N acts
//
// A ced that is NOT running gets the request another way: cats starts one
// in a split with the path (and line) in its argv — main.go's `file:line`
// suffix — because an editor that has not started cannot be subscribed to
// anything.
//
// Three decisions shape the handler:
//
//   - **Our own pane or nothing.** ced subscribes by event name, never by
//     pane (catsSubscribe explains why: theme_changed is session-scoped), so
//     every ced in the session sees every request. The pane check is what
//     makes "the nearest editor" cats chose the only one that moves. Without
//     a resolved self id there is no way to tell, so nothing acts.
//   - **No project-root guard.** handleRemoteOpen refuses a file outside the
//     root because the remote CLI picks among several instances by root and
//     a stray request is a routing error. Here cats has already done the
//     routing, the request came from a human clicking that exact path, and
//     ced opens out-of-root files from every other door too.
//   - **The line is applied only to the file that opened.** openFile flashes
//     its own failure and leaves the previous tab active; a goToLine after a
//     failed open would move the cursor in an unrelated file.

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rohanthewiz/ced/internal/cats"
)

// catsOpenFileFrame handles one pane_open_file event from the stream.
func (a *App) catsOpenFileFrame(ev cats.Event) {
	var p cats.PaneOpenFileEvent
	if err := json.Unmarshal(ev.Data, &p); err != nil {
		return
	}
	if !a.cats.selfOK || p.Pane != a.cats.self {
		return // addressed at another editor (or we cannot tell who we are)
	}
	path := catsResolveOpenPath(p.Path, a.rootDir)
	if path == "" {
		return
	}
	a.openFile(path)
	tab := a.activeTabPtr()
	if tab == nil || !sameRemotePath(tab.Path, path) {
		return // openFile already said why
	}
	// Reveal in the tree the way OpenFile does for a CLI argument, so the
	// file's place in the project is visible as well as its contents.
	if _, ok := a.tree.Reveal(path); ok {
		a.ensureTreeSelectionVisible()
	}
	where := filepath.Base(path)
	if p.Line > 0 {
		col := p.Column - 1
		if col < 0 {
			col = 0
		}
		a.goToLine(p.Line-1, col)
		where += ":" + strconv.Itoa(p.Line)
	}
	// The flash says where the request came from. Without it, a file
	// appearing in an editor the user was not typing in reads like the
	// editor acting on its own.
	a.flash("Opened " + where + " (from cats)")
}

// catsResolveOpenPath turns the event's path into the absolute path openFile
// keys tabs by. cats sends it VERBATIM (it names a file on this machine,
// which only this side can resolve), so the two shorthands a human or a tool
// writes are expanded here: "~" is this user's home, and a relative path is
// relative to the editor's own root, which is the one directory cats'
// contract promises it means. An absolute path, which is what the browser's
// ⌘-click sends after resolving against the clicked pane's cwd, passes
// through cleaned. "" means there is nothing to open.
func catsResolveOpenPath(path, root string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	return filepath.Clean(path)
}
