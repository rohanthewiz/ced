# gopls kept saying "undefined" after a checkout: ced now sends didChangeWatchedFiles

Session: `f8779259-fe0b-45cb-86a3-db5acdef679b`

## Ask

"Error says the function does not exist though it does exist in the same
package." Two screenshots: `collibraUtil.go` calling `validateCollibraID` /
`buildCollibraURL` underlined as undefined (and `attrURL: invalid type`
inlays), while `collibraURL.go` in the same folder plainly declares them.

## Diagnosis

- The project (`~/gws/.../plugins/collibramigration`): every file except
  `errorCodes.go` was born at 15:29:48. The reflog showed `checkout: moving
  from dev to roh/fix-ssrfs` at that second, so the checkout CREATED
  `collibraURL.go`.
- The gopls process had been running since Monday.
- ced never declared or sent `workspace/didChangeWatchedFiles`. gopls has no
  file watcher of its own and relies on the client for this. So its package
  metadata (which files make up the package) and its cached text of
  non-open files stayed as they were at load. A restart was the only cure.

## Fix

- **internal/lsp**: `FileEvent`, `FileChangeType` (created 1 / changed 2 /
  deleted 3), `DidChangeWatchedFilesParams`, `Client.DidChangeWatchedFiles`
  (an empty list sends nothing). The handshake now declares
  `workspace.didChangeWatchedFiles {dynamicRegistration: false}`. False on
  purpose: ced picks what it watches, and pyright, rust-analyzer and tsserver
  keep their own watchers, exactly as when the capability was absent.
- **internal/app/lspwatch.go** (new): it POLLS with `stat`; no fsnotify.
  - **Opt-in per server**: a new `lspServerDef.watch` list. Only gopls has
    one: `.go go.mod go.sum go.work go.work.sum`.
  - **Baseline per server**: `lspServer.watch` (path → `editor.DiskStamp`).
    The first scan after ready only records. `lspDropServer` forgets the
    baseline.
  - **What gets scanned**: the finder index ∪ the old baseline. The union
    means a stale index still catches deletions (ENOENT), and a file that
    left the index but still exists is not reported as deleted. A CREATED
    file appears once the index rebuilds; `finderRebuiltEvent` triggers a
    scan. No index → no scan. Only ENOENT counts as a deletion; other stat
    errors keep the old stamp.
  - **Off the loop**: one scan in flight, with a rerun flag, a 30s
    lost-answer relaunch, seq checks, and the slot `gen` checked on apply.
  - **Open tabs are not reported** (gopls has their overlay), but their
    stamps are still recorded.
  - **Triggers**: end of `refreshTreePipeline` (tick, focus-in, git
    commands), `finderRebuiltEvent`, and `handleLSPReady` (the baseline).
- Cost measured on the user's repo: 14.5k files indexed, 414 watched, about
  0.1s to stat them all.

## Tests

- `internal/lsp/client_test.go`: capability declared with an explicit false;
  wire shape; an empty list sends nothing.
- `internal/app/lspwatch_test.go`: 13 tests. Matcher, baseline-only,
  created/changed/deleted with a stale index, a de-indexed file is not
  deleted, a stat error keeps the stamp, end to end with the fake (checkout
  scenario), open tabs not reported, a restarted generation dropped, busy
  coalescing / superseded answer, lost-scan relaunch, nothing to scan, drop
  forgets the baseline.
- **Real gopls** (`TestLSPWatch_EndToEndWithRealGopls`): `main.go` calls
  `helper()` → `undefined: helper`. Then `helper.go` appears on disk and the
  finder is invalidated → the diagnostic is retracted (2.6s). With the send
  disabled, the same test FAILED after 60s with `undefined: helper` still
  showing, which is the user's bug reproduced.
- `make test` green (started mid-session); `internal/app`, `internal/lsp`
  and `internal/readme` rerun green after the last edits.

## Docs

- README, language-server section: "Files changed outside ced reach gopls."
- CLAUDE.md: an architecture-map line for `lspwatch.go`, an LSP rule "On-disk
  changes (lspwatch.go)", and "the real-gopls tests" (now three).

## Notes

- Workaround for an already-running ced: ≡ Code ▸ Restart language server.

## Next

Closed: None. Declined: None. Raised: N-155.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
