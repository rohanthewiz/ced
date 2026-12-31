# CLAUDE.md — ced

Project-specific guidance for Claude Code. This file holds the RULES;
the reasoning behind each one lives in the header comment of the file
named in its section heading — read that before changing the feature.
(The long-form version of this file is in git history:
`git show 57bed9f:CLAUDE.md`.)

## What this project is

ced ("Cats Editor") is an opinionated, **mouse-first** terminal code
editor for SSH-into-tmux workflows: file tree left, tabs on top,
syntax-highlighted editor, status bar. One static Go binary, no CGO.

- The action menu opens via the `≡` icon, right-click, or double-`Esc`.
  **Almost no `Ctrl+` shortcuts** — they fight tmux/terminals. Don't add
  more. Sanctioned exception: `Ctrl-D` (duplicate line). `Alt+Up/Down`
  (move line) is fine.
- **`Cmd+` is a BONUS LAYER** (metakeys.go): every ⌘ chord is a second
  door onto a verb the Esc table or ≡ menu already reaches
  (`TestMetaAccelsAreNeverTheOnlyPath`). Arrives only via the kitty
  protocol as `ModMeta`, gated by `metaAccelArmed`. `⌘←/⌘→` and `⌘↑/⌘↓`
  (line start/end, file top/end) are dispatched from the editing switch,
  not the rune table.
- **tmux folds Esc sequences into Alt events**: a fast double-Esc arrives
  as `KeyEsc+ModAlt`, "Esc s" as `Alt+s`. handleKey treats Alt+Esc as the
  menu toggle and Alt+<bound rune> as that leader. Keep those branches.
  tcell itself swallows ESC ESC in one write, so esctty.go sits between it and
  the terminal and passes the pair on as `CSI 27;3u` (N-186). It also marks an
  Esc that has a mouse or focus report behind it, which tcell would lose
  (`settleEscMark`, N-195).
- **Every file action also lives in the main ≡ menu** — macOS Terminal +
  tmux often swallow right-click, so right-click is never the only path.
- **Right-click is `tcell.ButtonSecondary` (Button2), NOT `Button3`**
  (Button3 is middle in tcell v2). Tests must send `ButtonSecondary`.
- **Keyboard-owning surfaces (modals, prompts, the find bar) can't reach
  the ≡ menu**, so any button on them needs an in-surface key/Alt chord
  (Alt is safe inside them — the modal eats it before the leader branch).
  Alt chords live in the surface's `altChords` table (altchords.go),
  which its handleKey dispatches THROUGH (`fireAltChord`) — never a
  private switch, or the README pin can't see it.

## Module / repo

- Module `github.com/rohanthewiz/ced`; binary `ced` (the Makefile and
  cats-plugin.toml `bin` assume it).
- Official install: the cats plugin (`cats-plugin.toml` → `~/.cats/bin/ced`).
  Otherwise, build from source. There is **no Homebrew formula/tap**, no
  install script and no GitHub Release binaries; the goreleaser pipeline
  was retired on 2026-10-13. Don't bring it back.

## Architecture map

```
main.go                       urfave/cli surface + `ced fav`
internal/version/version.go   const Version — single line
internal/editor/
  buffer.go                   Position/Buffer ([]string)
  document.go tab.go          Doc: the file (text, history, disk version, grid, bookmarks); Tab: a view of it (caret, scroll, wrap, find), Doc embedded
  views.go                    Several views of one Doc: NewView / CloseView / SwapViews, how a view follows another's edit
  undo.go                     Snapshot stack: coalescing, byte budget
  fileio.go                   Open guards, line-ending/BOM round-trip, atomic save
  savebatch.go                SaveAll: many tabs written as one batch, one drive flush
  diskstamp.go                Disk version: (mtime,size,inode) stamp + content sum
  encoding.go                 Non-UTF-8 files held as Windows-1252; control-rune stand-ins
  highlight.go syntax.go      Chroma → CLASS grid (1 byte/rune) + palette; re-lex settle policy + grid patch
  markdown*.go                Markdown preview: flag, row cache, blocks, inline spans, folds, boxes, comments, centring tags, HTML tags with a twin, find, diagrams,
                              the reader's place across an edit or a new layout (markdownplace.go)
  softwrap.go                 Soft-wrap layout, row-unit scroll/hit-test/Up-Down
  find.go replace.go          The one match scanner; replace current/all
  multiedit.go multicaret.go  Multi-range edit (one undo step); secondary carets
  decoration.go               Span/GutterMark overlay merged in Tab.Render
  wordhl.go symbolhl.go       Word highlight; server-resolved symbol uses
  linenote.go bracket.go      End-of-line notes (inlay hints); brace matcher
  bookmark.go                 Line bookmarks: content-diff re-anchoring, gutter flag
  jumpmargin.go               Context margin a jump lands with (MarkJump)
  ghost.go                    Ghost-text display form + render-row splice
  widecells.go                Preview cells and scroll for characters two cells wide
  conflict.go lens.go         Conflict-marker blocks + resolvers; clickable end-of-line lens
  markdownpicture.go          Room on a preview's page for its images (blank rows the app paints)
internal/kittyimg/            kitty graphics protocol by Unicode placeholders: sequences, replies, cells,
                              scaling + PNG within a byte budget
internal/mermaid/             Mermaid as text: parsers (flowchart, state, sequence), layered layout, canvas
internal/book/                Folder of markdown → pages in reading order (contents list, mkdocs nav, names)
internal/diff/diff.go         Patience line differ + unified rendering
internal/search/              Project-wide text search over the finder index; rewrite.go
                              (plugin recipes: compiled steps, changed-line scan)
internal/lsp/                 JSON-RPC client (LSP + ACP/ndjson), workspaceedit,
                              codeaction, callhierarchy, progress, types
internal/mcp/                 mcp.json inventory + MCP client
internal/skills/              SKILL.md inventory + frontmatter
internal/plugins/             plugin.json manifests; diag.go compiler-output parser
internal/chatstore/           One JSON file per saved conversation
internal/gonotes/             GoNotes REST client
internal/session/session.go   state.json: recent folders, per-folder tabs, layout
internal/history/             <repo>/.ced/history.bytdb: folder index (trie), file ring, bookmarks, book places
internal/remote/remote.go     `ced --remote/--wait`: sockets, root-based discovery
internal/cats/                cats detection, control socket, event stream, hooks
internal/favorites/           favorites.json: two scopes, walk-up resolver
internal/filetree/            Lazy tree, identity-preserving refresh, marks; filter.go
internal/format/              format.json, trust store, builtin ladder, kinds.go,
                              inprocess.go (JSON), validate.go, jsonexplain.go,
                              jsonkeys.go (JSON records: shapes, key union, projection)
internal/theme/               Theme struct, palette derivation, builtins, loader;
                              contrast.go (WCAG ratio + hue-keeping lift)
internal/readme/              README.md as sections/tables/code spans (test-only consumer)
internal/spell/               Struct-tag spell check over github.com/rohanthewiz/spell
                              (SCOWL + extra.txt, Suggest, user files — shared with
                              cats-todo, N-146): ident.txt, ident.go (name splitter,
                              compounds), structtag.go, userdict.go (ced's header)
internal/userconfig/          ~/.config/ced/config.json + other config paths
internal/transfer/            Cross-disk move: copy with a version manifest, then delete only what is unchanged
internal/trash/               Move to Trash: /usr/bin/trash (macOS 15+), ~/.Trash, freedesktop spec
internal/unpack/              Archive extraction (zip, tar, gz, bz2): staged, confined by os.Root;
                              tools.go (7z, rar, xz through bsdtar / xz), rar.go (a .rar's parts, and
                              whether it is all there), locked.go (encrypted zips)
internal/crash/               Goroutine panic guard (Recover/SetHandler); rescue folders
internal/entity/              HTML's character references (`&nbsp;`, `&#8212;`) as text for a terminal
internal/cells/               Text in terminal cells: width, cut, clip, wrap, draw; the filler form
internal/child/               Detached children: Setsid, group kill on ctx, WaitDelay; GitEnv
internal/clipboard/           OSC 52; inside tmux also `tmux load-buffer -w` (TmuxLoadBuffer seam, N-151)
internal/fileclip/            Clipboard for FILES outside the process: macOS pasteboard (osascript), else a runtime file
internal/icons/               Nerd Font detection + glyphs
internal/app/
  app.go                      Event loop, layout, rendering
  crashsafety.go              Panic / SIGHUP / SIGTERM / tty-loss exits: rescue, Fini, re-panic
  recovered.go                ≡ File "Recovered edits…": this project's rescues (crash.List), open / compare
  inputburst.go               One frame per wheel/motion burst
  esctty.go                   A double Esc written at once, respelled for tcell's parser; takes the
                              terminal's answers about pictures out of the input
  framescreen.go              Back buffer between draw and tcell: a frame sends only the cells that changed
  tickpace.go                 Refresh tick paced by focus (10s / 30s, focus-in refresh)
  modal.go leader.go whichkey.go  Modal slot; leader table + namespaces; which-key band
  altchords.go                In-surface Alt chord tables (prompts, find bar, dialogs)
  metakeys.go nav.go          ⌘ layer; back/forward history
  quitbutton.go               ✕ quit button left of ≡ (confirm, then menuQuit)
  helpmenu.go                 ≡ Tools ▸ Help: Keyboard reference, Messages… (flash log), Open config.json
  buttontip.go                Hover labels on chrome buttons (one enumerator)
  tabbar.go tablabel.go tabcontext.go tabgroups.go statusbar.go
  widecells.go                Panels' cell helpers; mends a wide character something was drawn over
  undercolor.go               May an underline have a colour / shape (SGR 58, 4:n): env allowlist;
                              markDelta, the look of marked code
  cursorstyle.go              The terminal cursor's shape (a bar; a block beside painted carets)
  focusmode.go                Focus mode: panels and bars away, the same layout back; messages over the text
  toolwindow.go tooladapt.go toolheader.go toollayout.go toolmenu.go  Tool windows
  panes.go                    One or two editor panes on one tab list: geometry, what each shows, focus, seam, the split verbs
  splitter.go treeautofit.go treefilter.go treemarks.go overflow.go
  find.go findall.go findalllive.go projectsearch.go goto.go bracket.go
  markdown.go softwrap.go wordhl.go multicaret.go
  book.go bookpanel.go        Book mode: page turning, footer, place; the Contents tool window
  booksearch.go               ≡ View ▸ Book "Find in book…": every page's text as drawn, listed by chapter
  mdselect.go                 Markdown preview drag-select: display-row space, copy on release
  pictures.go                 Sharp images (image tab, preview pages): ask the terminal, upload, paint
  pictureflow.go              An upload sent as fast as the terminal gets it, so typing isn't held up
  mdlinks.go                  Markdown preview links: click, or Tab + Enter, follows (file / anchor / folder / browser)
  lsp*.go hovermodal.go diagtip.go diagnote.go diagmerge.go
  lspwatch.go                 workspace/didChangeWatchedFiles: stat-polls watched files, tells gopls
  workspaceedit.go
  copilot*.go chatcomposer.go chatagent.go chatarchive.go summarize.go gonotes.go
  mcp.go skills.go plugins.go plugincmd.go plugindeco.go
  recipes.go                  Plugin recipes: project-wide saved rewrites, reviewed in the Find-all list
  git*.go compare.go           Git panel/log/commit/receipt/status; compare panel
  gitcommitall.go             Commit all changes (Esc G): save tabs, add -A, commit the folder
  gitsnapshot.go              Async git status snapshot (coalesced, seq-checked)
  gitpaneltick.go             Tick-time git log / Conflicts reloads off the loop
  paneread.go                 A detail pane's git reads: one in flight, one left behind is cancelled
  gitpaneldiff.go             The git panel's diff reads, by those rules
  gitexec.go                  Git child deadlines + lifetimes (reads end at Close, writes finish)
  postresult.go               Reliable delivery for completion events (retry while the queue is full)
  diffview.go comparerevert.go  Shared diff layer (split/ws/steppers); compare hunk revert
  diffedit.go diffeditgit.go  Editing in a diff pane (compare / git panel): live whole-file listing over the tab
  gitrestore.go               Restore one file to HEAD (tree/tab/≡ Git rows)
  gitconflict.go gitopstate.go  Conflict picker + stop hook; parked-op / unmerged reads
  conflictview.go conflictpanel.go  In-editor conflict washes/lens/verbs; Conflicts tool window
  conflictsides.go            Names the two sides per operation (yours/theirs/picked/upstream)
  cherrypick.go               Multi-commit cherry-pick dialog
  hunktip.go                  Change-bar popup: a hunk's diff, scrollable
  hunkview.go                 Change view: one hunk's diff + original, Revert
  terminal.go termdiag.go runexec.go openineditor.go
  hostopen.go openterminal.go entrycmd.go  Open in Finder / terminal; {{DIR_ENTRY}} shell command
  autosave.go format.go validate.go syntax.go zipops.go
  jsonkeys.go                 ≡ File "Reformat JSON (pick keys)…": key tick list + live preview, Apply / Copy
  encoding.go                 Convert-to-UTF-8 question (save/≡/status), diff-line decode
  copypaste.go copyto.go      File clipboard Copy/Paste; Copy to… a typed folder (one engine)
  fileclip.go                 The file clipboard shared with Finder and other ceds: hand over on Copy, ask on Paste
  moveto.go                   Move here (the file clipboard) / Move to… (typed); tabs follow
  filejobs.go                 Background file work on a list; quitting or switching folders asks while there is any
  treedrag.go moveundo.go     Drag a tree row onto a folder (asks, then moves); the last move taken back
  extract.go trash.go         Extract an archive beside itself; Move to Trash
  spellcheck.go spellfix.go   Struct-tag spelling: underline source + lazy load; picker
  copyref.go                  Copy reference: `<abs path>:<line>` (editor/tab right-click, ≡ File)
  folder.go favorites.go favmanage.go recentlocations.go remote.go
  openfile.go                 Open file… / ⌘O: typed path anywhere on disk, Tab completes
  bookmarks.go                Project-wide bookmarks: park/adopt, verbs, persistence
  lineselect.go               Line-number double-click toggles that line's selection
  cats_glue.go hostident.go theme.go
```

## Conventions

### File headers
Every new source file gets the header block (file name, author, created
date, copyright year — see existing files). Copyright year = current
year (2026). This is a fork of Cloudmanic's SpiceEdit: files still
saying `Author: Spicer Matthews` stay as they are until substantially
reworked (~half the lines or 200+ changed), then flip `Author:` to the
maintainer and add `Portions copyright 2026 Cloudmanic, LLC. Original
author: Spicer Matthews.` New files get a plain maintainer header.
**Never touch `LICENSE`.**

### Comments
- A short doc comment above every function, public and private.
- Favor "why" notes over "what" inside functions.

### Tests — required
- **Every source file gets a `_test.go` in the same package** (not
  `_test`), one test file per source file.
- Exported funcs: happy path + obvious failure. Non-trivial helpers:
  same. Bug fixes: a test that fails before the fix. Pure data: a smoke
  test.
- Each `Test*` gets a short doc comment (style: `internal/app/fileops_test.go`).
- `t.TempDir()` for filesystem state; never write into the repo or /tmp.
- UI code: `tcell.NewSimulationScreen("UTF-8")` + `scr.GetContents()`.
- `t.Skip` only for unsatisfiable environment needs, never for flakiness.
- **Benchmarks + fuzz targets** (N-138) live in the source file's own
  `_test.go`, on SYNTHETIC input (`benchGoSource`, `benchApp`) — never a
  repo file. Parsers of what ced didn't write get a `Fuzz*` (LSP frames,
  ndjson, compiler output, conflict markers, SQL lexer, JSON check, the
  read→EncodedBytes round trip, the markdown renderer and its text
  stamps, mermaid diagrams, answers about pictures); a fuzz find is fixed with a unit test
  and its `testdata/fuzz` entry committed. A perf fix adds a loose
  budget test beside its benchmark. `newTestApp` takes `testing.TB`.
- `make test` (race detector) / `make coverage`. Run tests locally before a
  push: CI (test.yml) runs on every push to `main` since 2026-12-29, on
  LINUX ONLY, and is the only Linux run there is, so look at it after
  anything a Linux could answer differently (`gh run list`; another branch:
  `gh workflow run test.yml --ref …`). **macOS CI runs only for an official
  release** (a pushed `v*` tag), the user's decision of 2026-12-30: macOS is
  tested locally, as much as wanted. Don't add it back to pushes. The next
  push cancels a run that is still going. CI uses the NEWEST Go, not go.mod's; to match it here,
  `GOTOOLCHAIN=go1.x.y go test ./...`. Tests must not count on macOS (`sh`
  is dash there, MIME types come from the system), and nothing may match a
  standard library error by one release's wording (jsonexplain.go).
- **The README is pinned, both ways** (missing row / row naming something
  gone): hotkey tables (`TestREADME_LeaderTableListsEveryBinding`), ≡
  menu reference `### The ≡ menu, row by row`
  (`TestREADME_MenuReferenceListsEveryRow`: one `####` table per section,
  Row cell = label in backticks, `<…>` for the varying part of a labelFor
  row, Key = the menu's hint verbatim), the `Tool window` table
  (`TestREADME_ToolWindowTableListsEveryTool`), the config.json table
  (`TestREADME_ConfigTableListsEveryKey`, keys from `fileFormat`), the
  `#### Command-key accelerators` table (`TestREADME_CommandKeyTableListsEveryChord`:
  Action = the metaAccels label; non-table chords in
  `metaChordsOutsideTable`) and `### Right-click menus` — one `####`
  table each for File tree / Tab / Editor (`pinRightClickREADME`; the
  menus are built from state, so each test's FIXTURE must reach every
  row — extend it, never drop a README row), and the `#### Alt chords
  inside dialogs` table (`TestREADME_AltChordTableListsEveryChord`:
  Where = the surface's name in the `altChordSurfaces` fixture, one row
  per chord or chord pair; a new Alt-chord surface gets a fixture
  entry). All parse through
  `internal/readme` — don't hand-roll another parser.
- **newTestApp stubs every host side effect** (LSP/Copilot/chat dead,
  `lspLookPath`/`chatLookPath` never-found, builtin formatters nil,
  `clipboard.TmuxLoadBuffer` a no-op, `configPathFn` in a temp dir,
  plugin/skill/theme/chat-archive/history/session/favorites/rescue paths at
  temp dirs, `trashPut` / `fileClipWrite` / `fileClipRead` refusing, exit note discarded, `pluginShell` refusing, `editorEnv` empty, `gonotesCreate`
  refusing, rc.grsh disabled, tree auto-fit off). New integrations that
  touch the machine need a package-var seam pinned there. Tests build
  `App` directly, so menu sections start expanded and inlay hints off.

### Commits
- `Co-Authored-By: Claude …` trailers are fine. No "Generated with
  Claude Code" footer.
- Don't ask for commit-message approval — commit directly when asked.

## Cross-cutting rules

- **Events only.** Goroutines never mutate UI state; they post custom
  tcell events handled on the main loop. Blocking server→client requests
  post an event with a buffered reply channel and wait. A COMPLETION /
  answer (…Done/Ready/Exit/Result, a timer's one-shot, a server note)
  goes through `postResult` (postresult.go, N-124: retries while
  tcell's queue is full, gives up after 1m) — a dropped one is permanent
  stuck state. Only ticks / dwell / expiry keep plain `PostEvent`
  (`TestCompletionEventsArePostedReliably`). Never call `postResult` on
  the main loop.
- **Every child process is DETACHED** (internal/child, N-122): its own
  session (no prompt can reach ced's tty), a context whose cancel
  SIGTERMs the whole GROUP, `WaitDelay`. git goes through `child.Git` /
  `gitReadOutput` / `gitReadRun` (`GIT_TERMINAL_PROMPT=0`, no `GPG_TTY`,
  `GIT_OPTIONAL_LOCKS=0` and `-c core.quotePath=false` on reads: paths as
  they are, N-175; a `+++` line's path via `diffNewPath`) — never `exec.Command("git", …)`
  (`TestGitChildrenUseTheConstructor`). Reads: 2m deadline, ended by
  Close. Writes (git writes, formatters 45s, plugins 30s, custom actions
  1h): NOT ended by Close — a kill mid-write leaves index.lock / a
  half-written file. Plugin runs are gated per (command, file)
  (`pluginRunBegin`): a mid-run event parks one relaunch.
- **Every goroutine starts with `defer crash.Recover()`**
  (`TestEveryGoroutineRecovers`: first statement of the func literal, or of
  the named func/closure a `go` calls — unique name in its package). It
  hands the panic to the main loop (`crashEvent`), never swallows it.
  Unattended exits (crashsafety.go — panic, SIGHUP/SIGTERM, tcell
  `EventError`) write dirty buffers to `~/.config/ced/recover/`
  (`crash.Rescue`), NEVER over the user's file; a signal first flushes
  auto-save under the focus-out rule (no modal/menu, `autoSavable` +
  `autoSaveGuard`, plain `Save`) and exits through Close. The signal
  watcher is torn down LAST in Close.
- **Generation-check async results** (seq/gen counters) for anything
  that opens a panel or writes files; drop stale answers. Anything that
  merely moves a cursor checks path/EditRev.
- **Silent degradation** for every integration (LSP, formatters,
  Copilot, MCP, plugins, cats, themes): missing binary / crash → the
  editor works, no nagging, no auto-restart; a ≡ row is the retry.
  Startup errors are HELD for a ≡ label, not flashed.
- **Nothing spawns or runs at startup** that the user didn't trigger.
- **A menu row that is unavailable explains itself** (flash the reason)
  rather than dimming or hiding, when the fix is something the user can
  do (install a binary, export $EDITOR, create favorites.json).
- **Choose-one-from-a-list UIs reuse `openPicker`** (palette). Only
  exceptions: the Find-all list (a live-preview peek) and the search
  history dropdown (it fills a field the modal slot would tear down).
- **A confirm's message WRAPS** (`confirmBody`, capped at
  `confirmMaxMessageRows`): pass `openConfirm` the whole sentence, never
  one trimmed to a row. `openConfirmLines` is for a caller choosing its
  own breaks; those lines still elide.
- **Single modal slot** (`App.modal`, `openModal`). Implement the
  `modal` interface; button geometry in ONE method returning `btnRect`s
  used by both draw and hit-test; single-line input = `textField`. Don't
  add per-modal fields to App. `openModal` replaces rather than refuses,
  so unprompted arrivals must DECLINE an occupied slot. A modal that
  BORROWED editor state implements `replacedModal` (modal.go):
  closeAllModals clears the slot, then calls `replaced` — the live
  prompt cancels (`onCancel`), the Find-all list accepts and hands its
  tint back. Hooks never open a modal and must be idempotent.
- **Anchored context menus scroll** (`editorContextModal` and the tree's
  `contextModal` share `ctxScroll`, contextmenu.go): placed by the
  CLIPPED height, ▲/▼ on the borders, wheel, arrows reveal, a press on
  a marked border pages. Row↔screen mapping only via `ctxScroll.pointer`.
  Splits here are a ROW KIND (`split: true`, `editorCtxSplit` /
  `treeCtxSplit`), not the ≡ menu's `splitAbove` flag — keeps rows 1:1
  with items. Never hovered, skipped by arrows, inert on click; builders
  place one at every run boundary and end with `trimCtxSplits`. Tree,
  tab and editor menus carry them (`""` in label pins).
- After any workspace mutation call `a.workspaceChanged()`.
- **Read the open tab's BUFFER before disk** whenever text is sent
  somewhere (chat, notes, compare, reference context, workspace edits).
- **Tab mutations must bump `EditRev`** and should go through
  `InvalidateStyles` (see syntax below).
- **Standing timers only while something needs them** (caret blink,
  syntax settle, validate, plugin edit debounce) — the loop is
  event-driven; never wake an idle editor forever.
- **Esc side effects never consume the key** (ghost text, carets, tree
  filter, compare-paste arm, project-find tints) so `Esc s` still saves.
- **Leader keys**: the flat table is out of mnemonic letters — new verbs
  get a ≡ row (palette comes free), no leader (`Esc G` commit-all was
  the user's explicit ask). Still free: `y J K Q U V W X Y` (`l` is
  left free on purpose — leader.go's 'j' note). `Esc [`, `Esc ]`, `P`,
  `N`, `\`, `^`, `_`, `#` CANNOT be bound (terminal escape introducers).
  Menu `shortcut` hints are display-only — rebinding a key means updating
  both leader table and hint.
- **Caps are announced** (in the title / last row): a silently short list
  reads as "that's all".
- **Paths**: absolute everywhere (grsh's `cd` moves the process cwd);
  confinement checks run after `EvalSymlinks` on both sides
  (`resolveInRoot`, `pathInside`).

## Design rules by feature

### Editor core
- **`Tab` is a VIEW, `Doc` is the file (document.go, N-182)**: `*Doc` is
  embedded, so `tab.Buffer` / `tab.Dirty` / `t.EditRev++` mean the shared
  thing. A new field goes by one question: would two views of one file
  disagree about it? Yes → Tab, no → Doc; never the same name on both
  (`TestDoc_NoFieldIsOnBothSides`). A Tab always has a Doc: a literal is
  `&Tab{Doc: &Doc{…}}`.
- **Two views of a file (views.go)**: a
  mutator ends in `t.textChanged()`, called once the buffer holds the new
  text, never a bare `EditRev++` (`TestTextChanged_IsTheOnlyBump`). That is
  where the other views follow, by CONTENT (`lineHunks`), so they are never
  behind. A view field that is a line or a column must move in `follow` (the
  preview's own: markdownplace.go). An
  edit made in two halves holds the first back (`viewsWait`). After touching
  the mapping run `TestViews_RandomEdits` with `viewSeeds` at 100000.
- **Two editor panes (app/panes.go, N-182)**: `activeTabPtr` and `editorRect` answer for the
  pane that has the keyboard; ask `editorArea` only for what lies along the
  editor's edge (the Find-all list). `a.tabs` holds ONE `*Tab` per file, whose
  pointer never changes: focusing the other view of a file exchanges what the
  two Tabs hold. Whatever sets `activeTab` calls `settleSplit` at once. The pane
  beside is drawn and wheeled through `withOtherPane`, never by a second code
  path. A stamp on a VIEW loops over `tabViews()`, work for what is SHOWN over
  `tabsOnScreen()`; the rest stays on `a.tabs`. A second view of a markdown
  page is its SOURCE, at the page's place; the page keeps its pane
  (`settleSplit`). Whatever goes to a pane goes through `leavePane` /
  `enterPane`, which take the keyboard from every other surface: a new one that
  can hold it is added there. After touching it run `TestPanes_RandomSessions`
  with `paneSeeds` at 1000.
  What the POINTER is over may be in the pane beside: a tooltip, a popup or a
  click past an open list asks `viewAt(x, y)`, never `activeTabPtr` +
  `editorRect`; what stands in every pane (markers, link labels) is listed
  through `eachPane`. Resting moves no keyboard. A press goes to its pane first
  (`focusPaneAt`), so one click works in either; the overflow markers are asked
  before that and only scroll. The pane beside shows nothing that promises a key
  (caret colour on a marker, a picked link, a label's key line).
  Closing goes through `closeTab`, which settles both panes; a new door ends there.
  A door about a file that STAYS (Close other tabs, a save's question) goes to it
  with `goToTab`, never `switchToTab`: that shows the file beside twice.
  Verbs: ≡ View "Split editor right" / "Focus other view" / "Close split" (no
  leader), always live, a refusal says why. Right-click has the first row with
  one view, the other two with two; on a TAB they are about the file clicked
  ("Show in other view"). Close split keeps the view being worked in.
  Session (`session.Split`, `sessionSplit` / `restoreSplit`): the view beside is
  one of the recorded tabs, else there is one pane. Restored before the window has a
  size, so nothing there may ask for a rect. A page is remembered as a page only in
  a split; `restoreBookPage` leaves both views of one alone. `splitMark` is what is
  written as it happens (open / closed / share).
- **`cursorMoved` (tab.go)**: every cursor mutator sets it; Render
  consumes it. Never call `EnsureVisible` unconditionally. Restores
  (`RestoreView`, `CenterOnCursor`) must CLEAR it.
- **Deferred syntax (editor/syntax.go, app/syntax.go)**: intra-line edits
  (typing, backspace, delete, same-line replace) AND line splits / joins
  (Enter, multi-line paste, multi-line delete: `patchRowsInsert/Delete`,
  N-128) DEFER and patch the grid (`stylesAfterInsert/Delete`); edits no
  patch covers (undo, line ops, reload, multi-edit) call
  `InvalidateStyles`. The grid is classes, not styles (highlight.go,
  N-129): never store a resolved color in it. Render lexes ONLY buffers
  ≤ `InlineLexBytes` (32KB); bigger ones are lexed off the loop
  (`BeginAsyncLex` → goroutine → `syntaxLexedEvent` → `AdoptClasses`,
  stale `EditRev` dropped, one in flight per tab) and the frame paints
  the grid it has meanwhile. That grid is REALIGNED by `InvalidateStyles`
  (N-149, `realignClasses`): `Tab.classLines` records the text each row
  describes (set by `installClasses` — the only way a lex's grid goes in
  — and kept in step by the patches via `trackPatchedRows`), and
  `lineHunks` (undo's, never a second differ) maps rows by content;
  moved / duplicated lines take their rows, a changed line keeps the
  classes of its shared front and back (`carriedRow`), the rest is plain.
  A class only ever stays with the character it was lexed for. Same-shape
  edits rewrite rows in place. Invalidate AFTER mutating; no record → the
  grid is left alone.
  `InvalidateStyles` is the DEFAULT for any new mutation path. Over
  `MaxHighlightBytes` (2MB, N-150) → `SyntaxOff`. Off-loop lexes are
  THROTTLED per tab (`lexHold`): after a lex that took d (timed in the
  goroutine, handed to `AdoptClasses`, stale answers included) the next
  may not start until `lexBackoff`×d (3) after it landed, at most ~¼ of
  a core however big the file. `SyntaxSettleWait` reports the later of
  settle and hold, so the timer comes back for it; inline-size buffers
  are never held. Raise the cap only with the throttle in place.
  `SyntaxSettle` is a package var for tests only.
- **Undo (undo.go)**: entries are DELTAS (`undoStep`: line hunks +
  caret at both ends), never buffer copies — O(change) in memory and
  budget (N-131). `pushUndo` OPENS a step (caret only); the next push /
  Undo / Redo SETTLES it by diffing `undoBase` (ONE private header copy,
  the buffer at the last checkpoint) against the buffer (`lineHunks`:
  prefix/suffix trim, index-aligned runs, `internal/diff` for a large
  shifted middle — never a second differ). Mutators stay "pushUndo, then
  edit any way you like"; never add per-primitive change hooks. A change
  no pushUndo announced is filed as its own step and drops redo. Steps
  are verified (`hunksFit`) before applying; a misfit drops the history,
  never writes. Capped at 500 entries (open step counted in `UndoDepth`)
  and 32MB (`stepCost`: headers + REMOVED text on undo, INSERTED on redo,
  re-stamped on every move between stacks). Trimming keeps the last
  settled step. `pushUndoEntry` is the single undo-stack write path; keep
  the running sums exact. Only the multi-caret fan-out may set
  `undoSuppress`. One-step multi-range edits use
  `pushUndo(undoGroupStructural)` + direct Buffer edits (ReplaceAll,
  ApplyMultiEdit, workspace edits, `ReloadAsEdit`).
  Undo/Redo/Revert set Dirty against the LAST-SAVED text (`savedLines`,
  `markSaved` in Save / ReloadAsEdit, initUndo on read), never the on-open
  snapshot. When the disk holds text the tab never saw (deleted, formatter
  under a dirty buffer, Keep mine) call `ForgetSavedText` so no undo
  state reads clean.
- **Three Reload methods, don't collapse them**: `Reload` resets history
  (external writer, via `ReloadUndoable`); `ReloadAsEdit` adopts ced's
  own rewrite (formatter, plugin) as one undo step.
- **File IO (fileio.go)**: guards (size on stat, NUL in first 8KB)
  BEFORE reading. Buffer is always bare LF; LineEnding/BOM re-emitted on
  write. Saves: temp file in TARGET dir + rename (+ directory fsync),
  symlinks resolved, and the file's IDENTITY kept (savemeta.go, N-121a):
  full mode incl. setgid, owner/group, xattrs carried to the temp; a
  target without owner write is REFUSED (`*ReadOnlyError`, auto-save
  skips it silently); nlink > 1, an owner/group/xattr/mode the new inode
  can't take, or a permission refusal of the temp → IN PLACE (no
  O_TRUNC — truncate after a good write); ENOSPC & co. return the error
  with the original intact. `WriteFileAtomic` is exported for other
  writers — don't copy it; text for a file with no buffer goes through
  `EncodeLikeTab` / `EncodeLikeFile` (N-121d).
- **A save that is part of a larger gesture** calls `saveTab(tab, again)` with
  the WHOLE gesture as `again`: it runs when the user lets a stopped save go
  through ("Keep mine", "Save as UTF-8?"), perhaps much later, so it holds the
  tab, never an index or "the active one" (`saveThenClose`).
- **Encoding (editor/encoding.go, app/encoding.go)**: bytes that aren't
  valid UTF-8 are decoded as WINDOWS-1252 (`Tab.Encoding = "cp1252"`)
  and re-encoded on save — a one-to-one table, so ANY byte string
  round-trips; the buffer is always valid UTF-8. No other encodings are
  guessed. A rune the code page can't hold makes `encode` / Save /
  `EncodedBytes` refuse with `*editor.UnencodableError` (nothing written,
  never a substitute): explicit saves turn it into the "Save as UTF-8?"
  confirm (`offerUTF8Save`, resumes the caller's gesture), auto-save
  skips SILENTLY, copies refuse. Every door to `ConvertToUTF8` confirms
  (≡ File row, status ` · cp1252` segment — red `cp1252 ✗` alert while
  `Tab.Unencodable()`); it is not an undo step and forgets the saved
  baseline. Bytes from disk/git that are compared with or written INTO
  a buffer are decoded the tab's way: `editor.DecodeBytes` (compare disk
  side, agent reads, references, project search), `decodeDiffLine`
  (gutter hunks — a revert writes "-" lines), and blame sends
  `blameContents` (`EncodeLossy`). The in-process formatter refuses
  non-UTF-8. Render paints C0/DEL/C1 controls as one-cell stand-ins
  (`␛`, `▯`), never raw.
- **Disk versions (diskstamp.go)**: "did the file change?" is
  `Tab.DiskChanged` — (mtime, size, inode) stamp, ANY difference, then a
  sha256 content check so a touch is not a change; a stamp younger than
  `racyGranule` is content-checked anyway (same-granule rewrites). Never
  `mtime.After`. Stamps are recorded only via recordDisk / AdoptDisk /
  ForgetDiskStamp; `Tab.Mtime` is a read-only mirror.
- **Render styles only what a row shows** (N-130): the unwrapped path
  never converts a line to `[]rune` (`lineWindow` walks the string,
  `lineStylesFor` resolves `[ScrollX, hi)` only); wrapped rows style
  their own span; the ghost line keeps the whole-line path. Per-frame
  caret helpers walk the string (`LineVisualColString`,
  `runesAroundCol`) — no `LineRunes` of a whole line every frame.
- **Cells are not runes** (internal/cells, N-174): CJK and most emoji take
  two cells, and tcell skips the cell after one. Whatever is measured, cut
  or placed on screen counts cells (`cells.Width/Clip/Take/Draw`; `runeLen`,
  `clipRunes`, `elide`, `drawAt` in the app); never `x+i` per rune, never
  `[]rune(s)[:w]`. An index INTO a text (a hit, an emphasis, a caret) stays
  in runes: `utf8.RuneCountInString`, and `cells.DrawFunc` asks its style by
  rune index. Surfaces the user drags over (preview, diffs, chat) hold their
  text PADDED (`cells.Pad`: a zero-width filler after each wide rune), so a
  column IS a rune index there; every copy leaves through `cells.Strip`.
  `mendWideRunes` runs last in `draw`: overlays need no care of their own.
- **Scroll clamp** allows overscroll (`max(viewH/2, 3)`) — intentional.
- **Line-number double-click (lineselect.go)** toggles the selection of
  that line (`Tab.SelectLine`: line + its break, caret at the line's
  START, anchor at the next line's start — so caret-line verbs and a
  right-click inside the selection aim at the selected line). Press 1 is
  stamped (`lineNumClick`, apart from `lastClick`) WITH whether the line
  was already the selection — editorPress collapses it before press 2.
  Press 2 is claimed ahead of `diagGutterPress`, zeroes `lastClick`, and
  holds `lineSelectDragMode` (held motion swallowed until release).
  The line's other verbs (bookmark, label, copy reference) are
  right-click rows, never another gutter gesture.
- **Jump margin (jumpmargin.go)**: a JUMP (find hit via
  `FocusCurrentMatch`, `lspJumpTo`, nav retrace, goto, the peek/list
  landings) calls `MarkJump`, and Render reveals with `JumpMargin` (5,
  capped at viewH/4) rows of context instead of the minimal scroll.
  Plain motion and clicks stay minimal. One-shot, cleared with
  `cursorMoved`; never pads past EOF into overscroll.
- **One frame per input burst (inputburst.go)**: wheel/motion bursts
  defer frames only while more input is queued, capped at ~30fps. Don't
  restore the unconditional per-event draw.
- **A frame sends only what changed (framescreen.go, N-179)**: `a.screen` is
  a back buffer over tcell, because tcell alone re-sends every non-blank
  cell after a `Clear`. Draw through `a.screen` only, never tcell's own
  screen; a new way of drawing needs its method overridden there
  (`TestFrameScreen_EveryDrawingMethod`). Cells that must go out although
  they are unchanged: `repaintAll` (focus-in, a new default style), never
  `Sync`, which blanks the terminal first.
- **Decoration layer**: anything painted over code is a
  `DecorationSource` (Spans + GutterMarks), never a new branch in
  Render's paint loop. Precedence: syntax < external < word-hl <
  bracket < selection < find. Gutter precedence: git < validate < plugin
  < LSP (glyphs: validate `◇`, plugin `◆`, LSP `●`). Exceptions that are
  PAINTED not decorated: ghost text, secondary carets, end-of-line notes,
  the bookmark line-number flag. A source that underlines code asks
  `markDelta` for the look (N-180: a wave for a problem, dots for a
  misspelling, plain where undercolor.go doesn't vouch for the terminal);
  the word keeps its ink, since a multiplexer may parse the wave and not
  draw it. Three optional source interfaces extend a
  DecorationSource (the third, `NoteSource`, is an end-of-line label of
  coloured runs — see Conflicts below): `LineWashSource` (whole-row bg, gutter and past-EOL
  included; replaces the caret-line highlight, later source wins) and
  `LensSource` (clickable end-of-line buttons: full → short labels → shed
  from the right, never cut; outranks both notes on its line; Render
  STAMPS `lensHits`, `Tab.LensAt` reads them — reset at Render's top).
- **Identity-preserving tree refresh**: `reload` keeps survivor `*Node`s
  and their `Expanded` state.
- **External-change reconcile** (each tree tick): clean + changed →
  silent reload; dirty + changed → warn; deleted → `DiskGone`.
  A formatter run in flight suppresses it (`formatRunBegin/End`, per-path
  count).
- **Tick pace follows focus (tickpace.go)**: 10s focused, 30s
  (`treeRefreshUnfocusedInterval`) after CSI O — SLOWER, never stopped
  (a cats/tmux pane beside an agent is unfocused but watched). Focus-in
  (or a key / button press while "out") runs `refreshTreeNow` at once and
  restores 10s. `paceTreeRefresh` only RESTARTS a running tick, never
  starts one. No focus reports → today's 10s.
- **Git status snapshot is OFF the loop (gitsnapshot.go)**:
  `refreshGitStatus` launches one coalesced goroutine (`flightSeq`,
  `rerun`, a 30s lost-answer relaunch) and applies on `gitStatusEvent`
  — the default for every caller. `refreshGitStatusNow` /
  `refreshTreeAfterGit` (inline) ONLY where the next line reads the
  snapshot: `handleGitCmdDone` (its onOK hooks) and the conflict stop
  hook. Every launch takes a seq; only the latest applies. A directly
  built App (`gitSnap.async` off; `New` sets it) runs inline — tests
  that need async set it and pump. The snapshot is two forks
  (gitstatus.go: rev-parse with the stash `--glob`, `status
  --porcelain=v2 --branch -z`); the git panel takes its rows from it
  (`setGitPanelFiles`), and its own read (`loadGitStatusFiles`) shares
  `parsePorcelainV2`. XY codes stay in v1's spelling. Its apply
  (`applyGitStatus`) reloads the git log / Conflicts panels OFF the loop
  in an async App (gitpaneltick.go: `gitLogLoadedEvent` /
  `conflictLoadedEvent`, newest `loadSeq` wins; open / ⟳ / post-command
  hooks stay inline), and rebuilds the finder only when `FilesSig` (HEAD
  oid + entries) moved. The tick rebuilds it only when `Tree.Refresh`
  reports a listing change or the index is older than `finderMaxAge`
  (60s); explicit file ops and git commands always rebuild.
- **Gutter diffs on the tick are stamp-gated (gitdiff.go)**: a path is
  re-diffed only when its file or the index stamp moved
  (`diffStamp`, taken BEFORE git runs, recorded on arrival); stamps
  younger than `editor.RacyGranule` are never recorded. Open / save /
  git-command diffs always run.
- **state.json writes merge** (`session.Update`: re-read, apply, save):
  never dump the store loaded at startup — other instances share the
  file. A corrupt file is set aside as `state.json.bad`, never saved over.
  The tab LIST is also written when it changes (`sessionAfterEvent`,
  quiet; armed by New after `restoreSession`, unarmed in tests) — not on
  switches or cursor moves.
- **config.json is read per key**: a bad value costs only that key
  (default kept, named in the error); JSON booleans mean on/off.

### Tabs, labels, status bar
- **Tab bar lead (quitbutton.go)**: `✕` (DiagError desaturated
  half-way to its own grey, `desaturateColor`, lifted to 4.5:1; `quitButtonRect`)
  then `≡` (`menuButtonRect`); the strip starts after `tabBarLeadW` —
  never measure tabs from `menuButtonWidth` alone. Every cell on the tab
  row (✕, ≡, inactive tabs, `+N`, the empty run) wears `TabBarBG`
  (`tabbar-bg` = sidebar-bg + 8% err, a faint red cast), never
  SidebarBG; the active tab is BG. ✕ ALWAYS asks: dirty
  tabs → menuQuit's Save/Discard/Cancel directly (one question, not two;
  every unsaved-changes dialog opens on SAVE, `openDirtyClose`),
  clean → Yes/No with YES the default (nothing unsaved at stake — the only
  confirm that flips `openConfirm`'s No default) whose Yes re-enters `menuQuit`.
- `tabScroll` is DERIVED each frame (`ensureActiveTabVisible`, including
  pull-back). A tab that doesn't fit gets no rect (only the active tab on
  a too-narrow strip). `switchToTab` is the single place a switch records
  nav history and flushes auto-save. `+N` button opens the switcher.
- Tab switching leaders: `Esc ,` / `Esc .` / `Esc b`.
- Tab right-click menu (tabcontext.go): `editorContextModal` chassis,
  acts on the CLICKED tab (rows capture `*editor.Tab`, resolved via
  `tabIndexOf`). Rows that answer with a VIEW or a buffer write
  (compare with clipboard, Preview, Format, Validate) go through
  `onTab` (switchToTab first); the rest act in place. Order: Reveal,
  uncommitted changes (`gitPanelRevealFile`), git history
  (`gitLogShowFile`, `p:` filter, field NOT focused), compare, Preview
  (markdown only), Format, Validate (`validateFile`), Restore (`restoreFile`),
  Split editor right (two views: Show in other view, Close split),
  Move/Copy to split → (only when `InCats`, like the ≡ Cats group), Add to group…,
  Remove from group <name> (grouped tabs only), Zip, Copy to…, copy name + paths,
  Copy reference (`abs:line`, copyref.go — editor right-click and ≡ File twins), Close tab, Close other tabs (KEEPS dirty tabs). Rows call the same
  verbs as their ≡ twins: Nav "Reveal file in tree", File "Validate
  file" / "Close other tabs" / "Copy file to…", Git "Show file's uncommitted changes" /
  "Show file's git history" / "Restore file (discard changes)…", Cats "Move to split →" ("Open in split →"
  is Copy). Splits (`catsSplitTab`) SAVE a dirty tab first; Move closes
  the tab only on the host's answer (`catsKindSplitMoved`) and keeps it
  if edited meanwhile. `closeTab` decrements `activeTab` for a tab
  closed to its left (`TestCloseTab_LeftOfActiveKeepsActive`).
- **Tab groups (tabgroups.go)**: name ≤4 letters/digits, unique
  case-insensitively. FOLDER group = a rule (every open file under it,
  `exclude` for hand removals); AD-HOC = `members`. Membership keyed by
  `*editor.Tab`, resolved by `tabGroupOf` (ad-hoc first, then deepest
  folder), never stored on the tab; `tabGroupsForgetTab` in closeTab
  (an empty ad-hoc group goes with its last tab, folder groups stay).
  Contiguity = `arrangeTabGroups` REORDERS `a.tabs` (cluster at first
  member, stable, no-op with no groups) at the top of `layoutTabs`.
  The chip lives inside its tab's slot (`tabSlotWidth(i, first)`), so
  `tabScroll` stays a tab index; the first DRAWN member carries it.
  Collapse never hides the active tab; folded tabs get zero-width rects
  so `+N` counts only scrolled-off tabs. Members' underline takes the
  group colour (colon-form SGR 58) ONLY when `a.underlineColor`
  (undercolor.go: env ALLOWLIST, innermost multiplexer decides, tmux
  only with TERM_PROGRAM=tmux; `"underlinecolor"` auto/on/off
  overrides) — else PLAIN. Never send SGR 58 elsewhere without that
  gate. Chip colours come from the syntax palette (read at paint time),
  stored as an INDEX (`tabGroupColorIndex` folds it); "Change colour…"
  (`pickTabGroupColor`, rows carry `paletteItem.swatch`) may share a hue. Chip left
  click folds, right click = group menu (`tabGroupContextItems`, shared
  with the ≡ File "Tab groups…" picker); ≡ File "Add tab to group…" is
  the tab row's twin. A folder group can start with NO tab: the tree's
  folder row (not the root) "New tab group…" / "Tab group <name>…"
  (`tabGroupFolderItem`), ≡ twin = the active subfolder's row at the
  end of "Tab groups…". Persisted in `session.Entry.Groups` by path;
  `restoreTabGroups` is DEFERRED in `restoreSession` so it runs after
  the tabs, and still runs on the no-tabs return.
- Labels are the basename until another OPEN tab collides, then grow by
  directory segments per colliding group; cache keyed by the list of
  open paths. `tabWidth` measures the label; icon keys off the real name.
- Status bar path: project-relative (absolute outside root), truncated
  from the FRONT, budgeted so Ln/Col survive; `⧉` copies the absolute
  path and is drawn even for root-level files.

### Multi-caret (editor/multicaret.go, app/multicaret.go)
- Primary is `Tab.Cursor/Anchor`; secondaries in `Tab.Carets`. Don't
  merge into one slice.
- Fan-out (`applyAtCarets`) swaps each caret in and runs the unexported
  single-caret core; a core must never call an exported sibling.
  Bottom-up order always. One structural undo snapshot + `undoSuppress`.
  Undo/redo drop carets.
- Explicit jumps drop carets; arrows/Home/End move all. Alt+click adds a
  caret, no drag. New carets are promoted to primary; `caretGoalCol`
  prevents column drift.
- Secondary carets are painted (`paintCarets`) and blink on ced's own
  ticker, armed only while carets exist; `stopCaretBlink` restores
  the on-phase. Not SGR blink.
- Whole-line ops collapse the set (`dropCaretsForLineOp`).
- Leaders: Esc-m / Esc-M / Esc-* / Esc-&.

### Ambient highlights
- **Word highlight (wordhl.go)**: DecorationSource running first;
  `word-highlight` is a NEUTRAL box (26% fg over bg) + bold — the blue
  fill belongs to selection only. Window-scoped scan by design.
  Case-sensitive whole-word; `caretQuery` decides whole-word from the
  range. Quiet for lone matches, punctuation, one-rune selections,
  multi-caret. `applyWordHighlight` is the single write path.
- **Symbol uses (symbolhl.go, lsphighlight.go)**: a VERB (≡ Code +
  editor right-click), never on caret move; replaces the word highlight while live; dies with
  `EditRev`; writes underlined; Esc clears.
- **Brace matching (bracket.go)**: always on, no toggle. Skips brackets
  whose grid CLASS is `SynString`/`SynComment` — theme-independent
  (degrades to "code" with no grid or an uncovered row). Scan is budgeted
  (`bracketScanLines`); running out is `Conclusive=false` and paints
  nothing — distinct from unmatched. `bracket-match` 42% neutral + bold;
  unmatched = `err` FOREGROUND. Only `()[]{}`. Caret ON or just after;
  ON wins. Quiet in multi-caret. Leader `Esc %` (≡ Nav).
  `TestStyleForToken_LiteralFamilySplitsStringsFromNumbers` pins the
  Literal SubCategory fix it depends on.
- **Inlay hints (linenote.go, lspinlay.go)**: END OF LINE ONLY, never
  mid-line (`TestLineNote_CostsNoGeometry`). Note restates its anchor
  (`inlayNote`); dropped not squeezed; one cell short of the pane; dies
  with the revision. No own timer: `inlayAfterEvent` asks once per
  (path, rev), recorded BEFORE the answer. Only "method not found" →
  `noInlay` (`lsp.IsMethodNotFound`; a loading server's errors pass);
  progress end clears the record. A range sent to a server ends INSIDE the
  document (`wholeDocumentRange`, N-188): rust-analyzer refuses one that
  doesn't. gopls needs `initOptions`
  (`TestInlay_EndToEndWithRealGopls`). ≡ View toggle `"inlayhints"`.
- **Struct-tag spelling (internal/spell, spellcheck.go, spellfix.go)**:
  reads ONLY the names in Go struct tags (`.go` files): every key, the
  value up to its first comma, and only when identifier-shaped (ASCII
  letters/digits/`_-.`) — gorm/validate mini-languages and prose are
  never read. Line scanner (`spell.TagNames`), a span counts only if it
  ALL parses as `key:"value"` pairs (the misaligned-backtick guard) —
  don't swap in go/scanner (whole-file per frame). Names split per
  convention (camel, acronym + plural `IDs`, `_ - .`); skipped: ≤2
  letters, acronyms, pieces touching a digit/non-ASCII; SCREAMING names
  check pieces ≥5. Run-together names pass as compounds of TWO tiers:
  list words ≥4 letters, or TRUSTED words (ident.txt + user
  dictionaries) at any length — never lower the 4 (`pasword` = pas+word;
  `TestCheckIdent_FlagsTheMisspelledPiece`). The DICTIONARY (word lists,
  `Known`/`Has`/`Trusted`, Suggest's ranking, `AppendWord`) is the shared
  module `github.com/rohanthewiz/spell`, embedded in `spell.Dictionary`:
  a word-list or ranking fix lands THERE, tagged, then `go get` in ced
  AND cats-todo — never a local copy again. ced's layer keeps ident.txt
  (a trusted `wordlist.List`), its degrade-on-error `Load` (cats-todo's
  refuses) and its file header. Corrections: `SuggestPiece`
  = Suggest's uncapped `Candidates`, re-ranked by `identRank` (cost, then
  dropped-letter supersequence), proper nouns/acronyms/<3 letters out,
  re-cased to the piece, every candidate must itself pass. A
  DecorationSource (underline + DiagWarning ink, NO gutter mark),
  registered git < spell < validate; NOT a diagnostic (stays out of
  `diagsFor`). Per frame, visible lines, nothing cached. The piece with
  the primary caret at its END is not painted (typing); right-click and
  the ≡ row ignore that. Dictionary loads LAZILY off-loop
  (`spellAfterEvent`: check on + active Go tab), seq-checked, 30s
  lost-answer relaunch, nil dict latches `dead` (≡ row clears it).
  Words: `~/.config/ced/dictionary.txt` + `<root>/.ced/dictionary.txt`
  (committed), plain text, lowercased on add, saving either reloads
  (`spellAfterSave` beside `themeAfterSave` AND in `autoSaveTab` — auto-save
  is how a hand edit usually lands). Picker = `openPicker`;
  a pick re-reads the captured columns before `ApplyMultiEdit`. Doors:
  right-click row (first, on a flagged word), ≡ Code "Fix spelling at
  caret…", ≡ View toggle `"spellcheck"` (default on, off in a direct App;
  newTestApp stubs `spellLoadFn` empty and pins the paths).

### Markdown preview (editor/markdown*.go, app/markdown.go)
- A VIEW flag (`Tab.mdView`), not a Mode: buffer, undo, dirty, LSP etc.
  keep running (`TestSetMarkdownView_LeavesTheBufferAlone`).
- `MDScroll` is its own counter. Rows derived + memoized on
  (EditRev, width); theme switch must `InvalidateMarkdown` (via
  `restyleTabs`). `MarkdownRows` is shared by draw and hit-test; every
  row names its source line (-1 = nearest above).
- The reader's place (editor/markdownplace.go) is a TEXT stamp, not a row: a
  new layout (edit, reload, resize, block opened) puts the text at the top
  back there, so `MarkdownRows` may move `MDScroll`; ask for the rows first.
  Row 0 stays row 0. Caught up when the page is next laid out, not in
  `follow`. After touching it run `TestMDPlaces_RandomEdits` with
  `placeSeeds` at 5000.
- Drag-select (mdselect.go): App.mdSel in DISPLAY-ROW space, stamped
  (tab, EditRev, width) — any mismatch drops it; runs under the editor's
  `dragMode` "editor" + its auto-scroll; copies the RENDERED text on
  release (diffselect's rule), ⌘C re-copies, Esc / outside press clear.
  First press of the double-click only arms an empty anchor.
- Links (editor/markdownlinks.go, app/mdlinks.go): the destination rides
  on `mdSpan` / `mdCell` and lands in `MDRow.Links` at emit — any new
  layout step must move whole cells. Heading slugs (`MDRow.Anchor`,
  GitHub's spelling) are stamped by the renderer, never a second scan;
  HTML anchors (`MDRow.Names`: `id` on any tag, `name` on `<a>`) ride
  `mdSpan.anchor` → `mdRenderer.pending` → the next row emitted, and an
  `<a>` without href is not drawn.
  Followed on RELEASE with nothing selected (a drag selects); a second
  click right after a follow is swallowed. `.md` opens as a preview;
  `navLoc.mdView/mdScroll` is how Go back returns to the row. Only
  http / https / mailto reach the desktop (`browserArgv` / `hostRunAsync`),
  no desktop → copied. Stat before `openFile`: a dead link never creates
  a file. Hover label = `mdLinkTips` in `buttonTips`.
- Reference links (editor/markdownrefs.go, N-157): definitions are found
  by the BLOCK WALK itself, run a first time with `collect` set (no text,
  no Chroma; skipped when no line holds `]:`) — never by a search of the
  source. A definition draws nothing, so `mdLinkDef` is strict: whatever
  isn't exactly one stays prose. An undefined reference stays as written.
  Block text goes through `r.inline`, which carries the table and collects
  anchors; only `mdVisibleLen` calls `parseInline` directly (it measures).
- `<a href>` with its `</a>` and something in it to click is a link
  (`parseHTMLTag`); any other stays as written. `<img>` with a `src` is
  `![alt](src)` (`mdImageSpans` makes both), its width and height ignored.
- Footnotes (editor/markdownfootnote.go, N-161): two links to each other,
  `MDNotePrefix` / `MDNoteBackPrefix` fragments found by `MDRow.Names`.
  Definitions share `mdRefs` under `^label` (`mdLinkDef` refuses those).
  Drawn WHERE WRITTEN, never collected at the end: rows must name their
  source lines in order. The mark shows the label, not a number.
- Keyboard (N-156): Tab / Shift-Tab pick (`Tab.MDPickLink`), Enter
  follows. The unit is `MDLinkStop` (a whole link); only `wrapCells`
  marks a wrapped link's later rows (`MDLink.Cont`) — never infer it from
  columns. The pick is on the TAB (`mdPick`, stamped rev + width), kept
  after a follow so Go back finds it. It counts only while ON SCREEN
  (`MDPickedLink`): else Enter keeps its old meaning (leave the preview)
  and Esc leaves the pick alone (`Esc o` starts with Esc). Painted
  reversed; the status line is DERIVED (`mdLinkStatus`), never a flash.
- Keys swallowed except navigation. Prose word-wraps, code hard-wraps
  with tabs expanded; fences highlighted via one `HighlightLang` pass.
  `md-code-bg` is a derived key (`TestDerive_MDCodeBGIsVisiblyOffTheBackground`).
- Every TEXT role in `mdPaletteFor` goes through `theme.LiftToContrast`
  against the surface it sits on: body to `mdBodyContrast` (9), the rest
  to `inkFloor` (`mdInkContrast` 7, or what the body achieves when LOWER;
  `TestMDPalette_TextRolesReadOnEveryBuiltin`). Pure decoration (hr,
  table rules, quote bar) is never lifted. Prose takes NO syntax hue
  (`TestMDPalette_ProseWearsNoSyntaxHue`): inline code = the slab's
  neutral ink, h1–h3 / rules / bullets / quote bar = the one accent —
  accent-soft and syn-constant are purple in most palettes. Fenced syntax
  tokens get `slabInk`: back only what the slab took (target = their
  page contrast, capped at the floor), so comments stay quieter.
- Tables (`mdRenderer.table`): a cell WRAPS, never cut. Widths =
  `fitColumns` (longest words first, the rest where it saves most lines).
  Rules between body rows only when a blank first cell can't say "same row"
  (`mdTallRow`). Two columns can each hold half a link on one row, so runs
  are joined by their text's number (`mdCell.at.text`), not by order.
- HTML comments draw nothing (editor/markdowncomment.go): a block that has
  its lines to itself is jumped over, one in a line is dropped by the inline
  scanner. Never closed → shown. `book.proseLines` keeps the same rules for
  titles and contents lists.
- Tags that centre (editor/markdowncenter.go, N-207): a pair of `<p align>` /
  `<div align>` / `<center>` is cut out of the LINES before the walk
  (`uncenter`), so what is between them is any markdown and no line comes or
  goes. Whoever starts on fresh lines calls it (document, quote, box, note); a
  fold's body has been through it. STRICT: a whole pair, at its line's start
  and end, saying nothing but how to align (an `id` stays as an anchor).
- HTML tags with a TWIN in markdown (editor/markdownhtml.go, N-208) are drawn as
  the twin, cell for cell (`TestHTML_DrawnAsTheTwin`): h1–h6 and `<hr>` as blocks,
  b / i / s / code / kbd and theirs inline, `<picture>` as its image (or its
  source for this page's darkness). A tag with no twin (`<sup>`) stays: dropping it
  changes what is said. STRICT: a whole pair with something in it. An `<hN>` where
  no block can be is bold on its own line, and one inside an open `<a>` doesn't end
  the paragraph (`mdLinkStaysOpen`), or the link would be cut in two.
- A LINE BREAK is a `\n` in a block's text, from `<br>` or from `mdJoinLines` (a
  source line ending in two spaces or a backslash); only `wrapCells` acts on it.
  Whatever takes text out of there for something else (an attribute, a URL, a code
  span, find's texts) makes a space of it. Join source lines through `mdJoinLines`.
- Character references (internal/entity, N-212): `entity.At` is the ONE reader, for
  the page, link destinations, a book's titles and mermaid labels; never
  `html.UnescapeString` on text (it takes `&copy=2` in a URL for a ©), which is for
  a tag's ATTRIBUTES. Read by `parseInline`, so what one names is never markup, and
  not at all in a code span or block. A control character's stays as written, an
  invisible one's is nothing. A no-break space is one until `wrapCells`, which keeps
  words together by it and hands on a plain space (so do find's texts): nothing
  after it sees U+00A0.
- Collapsible blocks (editor/markdownfold.go): `<details>`/`<summary>`
  draws as `▸`/`▾` + summary, closed unless `open`. The walk stays flat
  (open = carry on into the body, closed = jump past it); the summary is
  a LINK to `MDFoldPrefix` + source line, so click / Tab / Enter / label
  come from the link code. STRICT like `mdLinkDef`: unclosed or odd shapes
  are drawn as written. Toggles are per EditRev on the tab; `mdFoldState`
  carries them over an edit, and only for a block recognised by what it
  HOLDS (every tag and summary looks alike; opening the wrong one shows an
  answer).
- Boxes (editor/markdownadmonition.go): `!!! kind "title"` + a body indented
  4 = the quote's bar around a sub-renderer; `???` / `???+` = the same fold
  link and toggled set as `<details>` (`foldTitle`, `fileOnly`). STRICT: a
  body or a quoted title, else prose; only a known kind or a quoted title
  ends a paragraph. Ink = STATUS colours (`noteStyles`), never syntax ones.
  GitHub's `> [!NOTE]` is the same box (`mdAlert`): its five kinds, the tag
  alone on the quote's first line, a body; anything else stays a quote.
- Images (editor/markdownpicture.go, app/pictures.go, N-183): `▣ alt` stays, as
  the link and the caption, so find, Tab and the reader's place know nothing of
  images. Below the text go ROWS OF BLANKS that say which strip of which image
  they are (`MDRow.Picture`), only where the terminal shows pictures: never
  half-blocks, too coarse to read at that size. The size comes from the app
  (`Tab.MDPictureFor`); when its answers change, `picturesChanged`. Local files
  only, nothing is fetched. Paragraphs, list items and headings (below the rule),
  not tables.
- Mermaid (internal/mermaid, editor/markdownmermaid.go, N-167): flowchart /
  graph, stateDiagram and sequenceDiagram, a layout engine of ced's own.
  ALL OR NOTHING: a statement the parser doesn't know refuses the diagram,
  and two lines that would run into each other throw the layout away
  (`canvas.clash`); the page then shows the source. Never draw what is left
  after skipping something. New syntax is parsed or refused, not ignored,
  unless it only styles.
  - Lines of different nets may only cross, drawn as a bridge (`│`), never
    `┼`. `attach` decides what may share a port: a way may split or join
    between two ranks, not both.
  - `TestLayout_PicturesSayWhatTheSourceDoes` reads random pictures back and
    compares them with the edges. Run it with `seeds` at 3000 after touching
    layout, order, place, route or paint, then put 150 back.
  - Every size question is asked on the main / cross axes; only paint.go
    knows x from y.
  - LABELS are the page's texts, filed in source order whether or not there
    is room to draw (find's numbers can't depend on the width). Too narrow →
    the source, its cells stamped with the labels. Not parsed → plain code.
  - Rows name rising source lines; what a cell is from is `Tab.MDLineAt`.
  - Lines and borders are lifted to `mdDiagramLine` (4.5), frames to
    `mdDiagramFrame` (3): an arrow is information, not decoration.
- Find (editor/markdownfind.go) searches the page's TEXTS, not the source
  and not the rows: a text is one paragraph / item / cell / code line with
  its markup gone (`mdText`), and every drawn cell is stamped with its text
  and offset (`mdAt`), so a hit survives wrapping and any width. A new
  block kind files its text through `textCells` / `codeCells`, or find
  can't see it. Texts are numbered the SAME whether a block is open or
  closed (`closed` lists the folds a text is inside; stepping to a hit
  opens them). `FindNext/Prev`, `FocusCurrentMatch` and `MarkJump` branch
  on the preview themselves: callers don't. Read the counter from
  `Tab.FindCount`, never `FindMatches` (the source's). Going back =
  `MDPlace` (scroll + folds). Lists start at `findStartPos`; seeds come
  from the page's drag selection only. Replace is refused on a preview
  (`replaceRefusedOnPreview`).
- WHERE the text column is = `Tab.MDLayout(paneW)`, asked by every draw and
  hit-test; never write the margin as `+ 1`. `Tab.MDMeasure` (books only)
  caps and centres it.
- No config key. Leader Esc-v; ≡ View row below the terminal rows.
  Each context menu carries only ONE of Preview/Stop Preview (tree:
  keyed by the clicked file via `previewingPath`; previewed editor pane
  gets `openPreviewContext`).

### Sharp images (internal/kittyimg, app/pictures.go)
- The pixels go to the terminal once, past tcell; what is DRAWN are ordinary
  cells of U+10EEEE (row, column, id in marks and colour), through `a.screen`.
  So scrolling, overlays and clipping need no code. Whatever restyles a cell
  must keep its FOREGROUND, which is the picture's id.
- The terminal is ASKED, at the first picture, never at startup, and only one the
  environment names (`pictureSupport`, on undercolor.go's sniff): Apple's
  Terminal prints the question. An OK isn't enough for WezTerm, which has no
  placeholders. `"images": "on"` = don't ask, don't wait for answers (tmux).
- No cell is painted before the terminal's OK (`written` + `answered`); until
  then, and after any refusal, half-blocks stay / the page has no gap.
- Every picture command goes through `pictureOut`: an upload holds its lock and
  runs off the loop, the main loop only ever `try`s. Never write one another
  way: nothing may come between the pieces of an upload but tcell's frames.
- An upload goes no faster than it arrives (pictureflow.go, N-209): written at
  once it all queues in ssh, and a key's echo waits behind it (15 s at 1 Mbit/s).
  Behind each piece goes `CSI 5n`; the `CSI 0n`s are taken out in esctty.go and
  set the window. The exit waits for the open ones, or the shell gets them. Not
  asked through tmux, which answers for itself.
- One upload at a time, for what the last frame wanted (`want`). A new size of
  a picture that is there is a `Place`, no pixels, unless `sharpIn` says no.
- `frameScreen.Fini` clears the terminal (`beforeFini`), so a crash does too.
- Tests: an App built directly shows none; `pictureApp` + `fakeTerminal`.

### Book mode (internal/book, app/book.go, bookpanel.go)
- gkdocs is NOT the engine (HTML over HTTP, needs mkdocs.yml, all
  `internal/`): pages are ced's own markdown preview.
- Order (`book.Load`): cover README/index → its contents list (a link that
  opens a list item or IS the line; never a prose link; `SUMMARY.md`'s
  list instead when there is one) → other files in natural order →
  subfolders by the same rules. An mkdocs.yml `nav` (mkdocs.go: the folder
  or up to 4 above, ending at `.git`; hand parser, NO YAML dep) replaces the
  cover's list when it names MORE of the pages; a tie or a SUMMARY.md keeps
  the folder's own. What the tick
  watches is `Book.OrderFiles` (every place a nav may stand, not just the
  one in use), from the same `navFiles` the loader walks. Links outside the folder aren't pages.
  Bounded (500 pages, 400 dirs), the cut announced.
- "Reading" has one test: `bookPage()` — the ACTIVE tab is a page of the
  open book in preview. Keys, footer and measure hang on it; elsewhere the
  book just waits.
- ONE reading tab (`book.tab`): a turn closes the page the BOOK opened, in
  its strip slot, only while `bookMayClose` (clean, preview, no undo). The
  user's own tabs are never closed. Every door goes through
  `bookOpenPage` — chapter links (`bookFollowLink`) and Go back
  (`bookReopen`) too.
- Keys: ← → turn; Space / PgDn at the end read on, PgUp at the top goes
  back to the previous page's end. No leader; ≡ View ▸ Book has the twins,
  tree right-click "Read as a book" only on folders holding markdown.
- The footer is a row OUT of `editorRect` (`bookFooterRows`), geometry only
  via `bookFooterLayout`.
- Contents = tool window `toolBook`, on the tree's edge by default. The
  tree comes back on a deliberate close (`hideTool` → `bookGiveBackTree`),
  never from the hide hook (`claimDock` runs that for another tool). Rows
  derived (`bookRows`); the list follows the reader only when the place
  CHANGES, so the wheel is not undone.
- "Find in book…" (booksearch.go) reads the pages' texts off the loop
  (`editor.SearchMarkdown`; open tabs from their buffers) and opens the
  project list with `findAllModal.book`. A hit is (page, source line, nth
  hit of that line), never a row. Shares `projectSearchSeq`. A pick goes
  through `bookOpenPage`; ↺ uses `originLoc`, the origin's tab being closed
  by then.
- Place (page + SOURCE line) per book: `books` table in history.bytdb,
  recency-stamped inside the write. That a book was open:
  `session.Entry.Book`, restored BEFORE the layout, its page after the tabs.
- The AUTHOR's side is the skill `.claude/skills/ced-book`: what to write
  so a folder reads well, plus `check/`, which runs the real loader and
  renderer. A change to the order rules, or to what the preview draws,
  updates its tables. The checker asks the loader (`Page.Listed`) rather
  than repeating its rules. The dot folder is outside `./...`:
  `go test ./.claude/skills/ced-book/check`.

### Soft wrap (editor/softwrap.go, app/softwrap.go)
- Per-tab view flag, rides the session (`TabState.Wrap`); restore calls
  `SetSoftWrap` BEFORE `RestoreView`.
- `ScrollY` stays a LINE index. ONE layout (`wrapLayout`) feeds Render,
  HitTest, PosScreenCell, EnsureVisible, Up/Down, etc. **Any screen-row →
  line mapping must ask `HitTest`**, never `ScrollY + row`.
- `wrapW` cached from last render. Rows wrap one cell short of the pane.
  Up/Down step by screen row when wrapped. No leader.
- The scroll CEILING counts rows when wrapped (`MaxScroll` →
  `maxScrollWrapped`, same overscroll as unwrapped); a line-count
  ceiling clamps ScrollY back above the caret on files of few long lines
  (`TestSoftWrap_CaretBelowLineCeilingStaysOnScreen`).

### Find, replace, go to line (editor/find.go, replace.go, app/find.go, goto.go)
- ONE scanner (`matchCols`); case folding per rune (`foldRunes`).
- Options live on App (`findCase`/`findWord`/`findRegex`), pushed via
  `applyFindOptions`, not persisted.
- **Regex** (`FindOptions.Regex`): every scan/stale check/replace goes
  through `editor.Matcher` (`NewMatcher` once per search — project
  search shares one across workers; Find-all caches it, `matcher()`).
  RE2, per LINE; `(?i)` for case; whole word = the same `wordBounded`
  post-filter, never `\b` (ASCII-only); zero-width hits DROPPED. Hits
  vary in width, so a stale check needs the width (`MatchesAt` /
  `Matcher.At` take it). Replacement is a template (`Matcher.Expand`,
  `$1`) under regex only, expanded before any edit lands. Bad pattern =
  no hits; `FindQueryError` explains (bar counter, list/project flash
  BEFORE the walk). Pointed-at seeds (selection, caret word) go through
  `findLiteral` (QuoteMeta under regex); typed queries never do. Doors:
  bar `.*` (Alt+r, rightmost), ≡ Find "Regex: …", and the
  `openFindPrompt` chip on the three text-find prompts. Regex lists'
  filter box opens EMPTY (`findAllFilterSeed`: it's a substring box).
- Find prompts carry all three options as chips (case · word · regex,
  alt+c/w/r like the bar; regex is `extras[0]`, rightmost, last dropped
  when narrow). Chip widths are exact so all three fit 80 columns
  (`TestFindPrompt_AllChipsFitEightyColumns`) — don't add padding.
  They are `clearable`: a `×` inside the field's right end (left of
  the ▾, only while there is text, `clearBtnRect`; the text keeps out
  of it via `textSpan`) + Alt+x empty the field as an EDIT, so the live
  prompt puts the view back.
- Bar height: always ask `findBarRows()`. Inputs are `textField`. In-bar
  Alt chords + clickable `Aa` / `|W|` + ≡ rows.
- Replace = one undo step; ReplaceAll re-scans and goes bottom-up via
  `ApplyMultiEdit`; ReplaceCurrent advances past what it wrote.
- Go to line clamps and parses `file:line:col`. Leaders: Esc-j goto,
  Esc-e replace.

### Search history (history/searches.go, app/searchhistory.go)
- Lists per KIND (`find` shared by find bar / Find all / Find all in
  project; `replace`; `symbol`; plus `copyto` — Copy to…'s folders — and
  `entrycmd` — Shell command…'s templates, the two kinds that are not
  searches), MRU, exact dedupe, `MaxSearches` 25,
  in `.ced/history.bytdb` (`search_history`, same add-don't-overwrite
  write as recent files). Recorded where a search RUNS (`showFindAll`,
  `startProjectSearch`, `startWorkspaceSymbols`, find bar Enter/close,
  successful replaces), never in the prompt.
- ONE dropdown (`histDrop`, geometry only via `histDropGeom`): Up or
  the ▾ opens; arrows move visually; Enter/Tab/click FILLS, never
  submits; Delete/× forgets; any other key closes and is typed. Find bar
  = `Find▾`/`Repl▾` labels, list above the whole bar; prompts =
  `openSearchPrompt`; Find-all replace box = `⇄▾` (`replHist`, list
  below, pinned route via `findAllPinHistMouse` / overlay draw). FILTER
  boxes get no history. A pick must be told its field — the drop has
  already zeroed itself. A press on the owner's button is the toggle
  (`histDropMouse`'s `toggle`, consumed) — handed on, it would reopen.

### Find-all list + project search (app/findall.go, projectsearch.go, internal/search)
- A PEEK, not a picker: moving the highlight moves the cursor live, Esc
  restores via `RestoreView`, other dismissals accept. A PICK — a row click or
  a keyboard walk (`findAllModal.picked`, set at the gestures, NOT in
  `selectRow`; in-file only) — flips Esc to accept (`escape`); the open's
  own preview, ⟳ and dismissals don't pick. That pick is the ONE exception
  to **Esc goes back** on the find surfaces: the live prompt and the find
  bar (`escapeFind` → `findFrom`, a `viewMark`) always go back. The bar's
  keyboard way to STAY is Alt+Enter (`stayFind`, either row, read before
  the replace row's Enter); the bar is dispatched ahead of handleKey's
  ESC-CR fold, so it calls `foldAltEnter` itself. The other pre-fold
  surfaces (modals, pinned Find-all boxes, git log filter) DROP the
  legacy spelling unread (`isLegacyAltEnter`, N-152): folded, a tmux
  "Esc, Enter" would SUBMIT them (the ✕ confirm defaults to Yes); read
  as Esc, a deliberate Alt+Enter would cancel. CSI-u Alt+Enter passes.
  A **click on a line of code** outside the
  unpinned list or live prompt closes it and lands the caret there
  (`settleAt` / `findAllLive.clickAway` via `promptModal.onClickAway`,
  resolved by `editorLineAt` BEFORE the close — the list's band changes;
  no drag; the prompt keeps the clicked view, only find state restored).
  Other outside clicks keep the old rules (list accepts, prompt cancels).
  Find bar: an editor press while it is up ZEROES `findFrom` (Esc then
  stays); restore only on the same, still-active tab and only if the
  caret moved. Bar → prompt / ↓ list INHERIT the bar's origin.
  `↺ revert loc` (`revertRect`, key `r`) restores the
  CAPTURED origin (`captureOrigin`, every producer, tab by pointer) in
  every mode — closes unpinned, leaves a pinned panel up.
- Takes rows/columns OUT of the editor (`editorBandRows` → `editorRect`),
  never floats. TOP dock (default) or RIGHT dock (`"findalldock"`,
  switched by title button, `d`, or ≡ View). **No call site may assume
  the editor starts at row 1 or runs to its band's right edge.**
- Bottom border is its resize handle; `findAllRows` not persisted;
  drag continued in two places (`findAllDragMode`). RIGHT dock: a real
  seam COLUMN left of the frame (`findAllSeamX`, counted in `width()`,
  `rect` starts past it), painted by `drawVSplitterSpan`; grab zone =
  seam + the frame's left border, never the editor's column; claimed
  before the outside-click accept (unpinned) / beside `dockSplitterAt`
  (pinned); `findAllCols` session-only (`findAllColsDragMode`).
- Preview CENTERS an off-screen hit, leaves an on-screen one alone.
  Borrowed find state returned on exit. Rows compacted at open
  (indent trimmed, tabs → one space).
- Filter box seeded with the query; the seed is INERT until edited.
- Opening: only a single-line selection searches silently; otherwise
  prompt pre-filled (`findAllPromptSeed`: the find bar's query ONLY —
  never the caret word, since the live prompt searches its seed; Find all in
  project's inert prompt still adds it, `caretWordSeed`), seed read
  BEFORE `openPrompt`.
- The in-file prompt is LIVE (findalllive.go): `promptModal.onEdit` /
  `onCancel` / `status` / `bottom` hooks (nil = inert, every other
  prompt). Searches on the seed at open and every edit (chips too),
  tints + previews `FirstMatchAtOrAfter` the ORIGIN (never the last
  preview), counts on the status row; a non-answer puts the view back.
  Every exit restores view + find state first — Enter BEFORE
  `showFindAll`, so the list's origin is the true one (a click on code
  restores find state only). Box rests on the
  editor's BOTTOM (a top box hides early hits no scroll can lift); a hit
  under it counts as off-screen. Project/folder prompts stay inert.
- Both lists match under the bar's `Aa`/`|W|` (`a.findOptions()`),
  SNAPSHOTTED on `findAllModal.opts` at open (⟳, stale check, replace
  plan, tints reuse it); non-default options named in the title
  (`findOptionsNote`). Staleness = `editor.MatchesAt`, never a byte compare.
- Project search: pure Go over the finder index, capped with the cap in
  the title, matcher = `editor.FindAllOpts` (`search.Options` embeds
  `editor.FindOptions`). Project mode does NOT preview on
  keyboard walk; a single click jumps and keeps the list; tints recorded
  in `projFindTints` and removed by `clearProjectFindTints`. Always
  prompts (seeded). Labels truncate from the front. Leader Esc-P.
- Non-search producers (references, locations, workspace-edit receipt)
  may change ONLY `findAllModal.heading`. The one exception is a plugin
  RECIPE (`findAllModal.recipe`): no replace box, the button / `y` APPLY,
  ⟳ re-runs the recipe; everything else stays the project list's. Find in
  book (`findAllModal.book`) is the other list with no replace
  (`filterOnly`): its text isn't the source's.
- "Replace in N" and a recipe's Apply share `buildRowPlan` (per-row
  liveness + new text) and `confirmPlan` (what the edit reaches) — never
  word that question twice.
- An unpinned list lends the confirm its slot and comes back when nothing
  was changed — No, or a commit that refused (`findAllModal.reopen`, tint
  borrowed again).
- An in-file list holds its TAB (`findAllModal.file`), never an index: a
  pinned one outlives tabs closing and re-ordering. `closeTab` drops the
  pinned list of the file it closes (N-184).
- A PINNED project list closes once its own Replace / Apply lands (the
  receipt stands in, and a re-run would meet a restarting index); a pinned
  in-file list re-runs in place. ⟳ on a project list REFILLS that list
  (`refill`, found by `rerunSeq` / `listAwaiting`, N-178): pin, filter, boxes
  and origin stay; every producer's handler asks `listAwaiting` before it
  looks at the modal slot.
- Text the user typed is shown with `quoteTyped` / `showTyped` (find.go),
  never `%q`: that doubles a pattern's backslashes. An edit's `label` is
  unquoted (`Replace foo`); what wraps it adds the quotes.

### LSP (internal/lsp, app/lsp*.go)
- Hand-rolled JSON-RPC; no LSP framework dependency.
- **Sends never block** (lsp/writer.go, N-123): Call/Notify queue a
  framed message for ONE writer goroutine per client. A full queue
  (4096 frames / 64MB) or a write blocked past `writeStall` (15s) FAILS
  the connection (kill + close pipes → onExit with the reason → the
  server is dead, ≡ Restart is the retry). Close never writes: it
  queues `exit`, the writer drains and closes stdin, a reaper kills
  after `closeGrace` and ALWAYS Waits. Inbound: Content-Length capped
  at 64MB; ndjson skips non-JSON-RPC lines and over-long ones. Servers
  mid-handshake sit in `a.lsp.handshakes` so `lspShutdown` closes them.
- A peer names its requests as it likes (TypeScript 7: `"ts1"`): an id that
  is no integer is kept raw (`message.peerID`) and answered through
  `answerTo`, never parsed (N-101; it used to end the connection).
- Several servers, ONE PER FILE by extension (lspservers.go; extensions
  disjoint). Installing the binary is the opt-in.
  Alternates may carry `lspCommandTraits` (keyed by argv[0], N-101):
  `probe` (forks, so run on the START GOROUTINE via `lspPickCandidate`;
  PATH lookups stay sync so "nothing installed" is still a silent sync
  death), `pullDiagnostics` (ask `textDocument/diagnostic` after every
  sync, newest `pullSeq` wins, the server's own publishes ignored),
  `settings` (pushed by didChangeConfiguration after initialized; also
  answers workspace/configuration). TypeScript: `tsc --lsp --stdio` only
  when `tsc --version` ≥ 7, else typescript-language-server. Python:
  basedpyright BEFORE pyright (hints), its `settings` trait pushing
  `typeCheckingMode: "standard"` — a project config naming a mode wins
  (N-103). The client
  never DECLARES `textDocument.diagnostic` (a dual-model server could
  stop pushing). Every verb gets its
  connection from `a.lspClientFor(path)`. Degradation is per server;
  `lspState.dead` is the global switch.
- ≡ Code "Restart language server" is the retry; `lspServer.gen` drops
  stale ready/exit events; `lspDropServer` is the shared teardown. Only
  that row arms `explainStart`: its failed handshake (the exit event
  carrying `err`) flashes AND shows the server's reason in an info modal
  (declines a busy screen); a start from opening a file stays silent.
- Sync via `EditRev` vs `syncedRev`, 300ms debounce; saves flush before
  didSave. Absolute paths only (root and tab paths).
- **On-disk changes (lspwatch.go)**: gopls never watches the disk, so a
  file a checkout created stayed "undefined" until a restart. ced declares
  `didChangeWatchedFiles` with `dynamicRegistration: false` (self-watching
  servers keep their own watchers) and POLLS: `lspWatchScan` stats the
  finder index ∪ the last baseline, filtered by `lspServerDef.watch`
  (opt-in; only gopls has one), off the loop, one in flight + rerun,
  seq + slot `gen` checked. Triggers: the refresh pipeline (tick, focus-in,
  git commands), `finderRebuiltEvent` (how a CREATED file first shows) and
  `handleLSPReady` (baseline: records, sends nothing). No index → no scan
  (never "everything deleted"); only ENOENT is a deletion; open tabs are
  not reported (overlays). `lspDropServer` forgets the baseline.
- Initialize sends `rootPath` BESIDE `rootUri` (N-103): pyright and
  basedpyright read only rootPath / workspaceFolders — without it they
  run rootless (no pyrightconfig.json, false unresolved imports).
- Handshake declares workspaceEdit with `documentChanges: true` and EMPTY
  `resourceOperations`, `workDoneProgress`, `codeActionLiteralSupport`;
  deliberately NOT `resolveSupport`, `prepareSupport`, `linkSupport`.
  Hover `contentFormat` is MARKDOWN first; signature help and completion
  docs stay plaintext first (`TestInitialize_PrefersMarkdownHover`).
- `onRequest` hook is narrow: return `lsp.ErrRequestUnhandled` for
  methods it doesn't own (the auto-responder answers `workspace/configuration`,
  which gopls blocks on whenever it asks; ced declares no
  `workspace.configuration`, so today no registered server does).
  `StartWithRequests` installs the hook before the read loop.
- Go to definition at the declaration flips to references
  (`definitionIsHere`). ⌘+click = definition (`isMetaClick`: cats sends
  ⌘ on mouse as CTRL+ALT); plain Ctrl+click left unbound.
- Protocol shape unions collapse in `internal/lsp`, discriminated by a
  FIELD/JSON type, never by a failed unmarshal.
- Leaders: Esc-d definition, Esc-i hover, Esc-I signature, Esc-D
  symbols, Esc-R references, Esc-c code actions, Esc-E rename.
  Implementation / type definition / incoming calls / workspace symbols
  have NO leader (≡ Code rows; implementation, type definition and
  symbol uses are also editor right-click rows, N-081).
- Tests: `a.lsp.dead = true` + `lspLookPath` pinned; inject
  `fakeLSPConn` via `a.lspInstall(lspGoServerID, fake)`;
  `useRealLSPBinaries` for the real-gopls tests.
- Verb specifics:
  - Symbols (Esc-D): a picker, not a palette source; kind word LAST in
    the label; jump to `selectionRange`.
  - Workspace symbols: prompts first; asks every READY server, never
    spawns; gated on `lspAnyReady`.
  - Implementation/type def/incoming calls share `Locations(method)`;
    one result jumps (`lspJumpTo`), several list
    (`openLocationsPanel`); incoming calls always list.
  - References: generation-checked (`refSeq`); context read off-loop,
    reconciled on-loop preferring open buffers; sorted before capped;
    `includeDeclaration` true; 30s timeout.
  - Hover / every tooltip box: lines WRAP (`tooltipLayout`, shared by
    measure and paint), the box grows DOWN, never wider than
    `hoverModalMaxWidth`; too tall for either side of the anchor →
    `tooltipPlace` shortens it and the painter ends in `…`.
    `hoverReflow` re-joins prose soft breaks. The kind rides the event
    (`lsp.Hover.Markup`): markdown gets `---` → blank, blank runs
    collapsed, non-code lines through `editor.MarkdownInlineText` (the
    preview's scanner, not a second one), a lone http(s) link shown as
    its URL; plaintext keeps the guesses (first line is the header,
    `{`/`}`/`;` ends never join). `hoverLines` caps in wrapped ROWS (16).
  - Signature help: MANUAL only (a modal would eat keystrokes); label
    hard-wrapped for exact offsets; active param's doc first.
  - Progress: status-bar segment, token SET, `lspLoadingNote` on empty
    answers; only error/warning `showMessage` flashes.
  - Rename: `startRename` captures position at prompt open, re-checks
    EditRev at submit, `captureWSRequest` AFTER the flush; old name never
    sent; only refuses unchanged name / whitespace.
  - Code actions: range = selection or cursor; diagnostics echoed
    VERBATIM (raw JSON round-trip); disabled actions dropped; edit before
    command, refused edit skips command. Server `workspace/applyEdit`
    refuses while a dialog owns the screen; handler blocks
    (`wsApplyTimeout` 90s < `executeCommandTimeout` 2m).

### Workspace edits (lsp/workspaceedit.go, editor/multiedit.go, app/workspaceedit.go)
- Opens NO tabs: non-open files go through a detached `editor.Tab` +
  `Tab.Save`; open files are edited in their buffer and NOT saved.
  Receipt = Find-all project mode (`reportWorkspaceEdit`).
- Validate everything (`planWorkspaceEdit`, on the main loop), then
  apply: buffers first, then disk in path order, rollback on failure. Closed
  files are written by ONE `editor.SaveAll` (savebatch.go, N-177: stage all →
  one full flush → rename all), never a `Tab.Save` loop: a full flush is 4ms
  on a Mac, and 1,600 files froze the window for 20s.
- Undo journal: one slot above per-tab stacks, validated by `EditRev`
  AND `UndoDepth` (+ mtime for detached). Plain undo claims the group,
  or degrades loudly and clears the slot; `closeTab` drops it.
- `documentChanges` wins over `changes`; `changes` sorted by path.
  Resource ops refused by name. `ClampEnd` for exclusive ends;
  overlapping edits refuse.
- `applyServerEdit` = acceptance; `applyServerEditWith` = outcome,
  `done` fires exactly once on every path.

### Diagnostics (app/diagmerge.go, diagtip.go)
- `a.diagsFor(path)` merges LSP → plugins (sorted keys) → ced's own, as
  `lsp.Diagnostic`; synthetic columns re-encoded to UTF-16 (`lspPosFor`).
  Plugin kill switch honoured here. `diagsForRange` stays LSP-only
  (`TestDiagsForRange_StaysOnLSPOnly`). Esc-i answers with diagnostics
  alone when there is no server.
- Tooltip: passive, reads the cache, arms only on a real diagnostic;
  gutter answers by line, code by rune (PosScreenCell round-trip).
  Gutter click toggles it (`diagGutterPress`, after `blameColumnPress`).
  Messages wrapped, capped.
- Caret-line note (diagnote.go): the WORST diagnostic at the caret
  (`diagsAtCaret`, shared with Esc-i) painted end-of-line in severity
  colour, `(+N more)`; caret line ONLY; replaces that line's inlay note;
  stamped every frame before Render (`Tab.SetCaretNote`, rev + caret
  guarded). The no-motion-terminal door: clicking the underline shows it.
  Off switch: ≡ View row + `"diagnote"` (default on), held INVERTED as
  `diagNoteOff` so a directly built App keeps the note; off still stamps
  an empty note. While ON, a press stamps the diag-tip pointer cell so
  its release (a same-cell motion report) arms no redundant tooltip;
  while OFF the release arms it as before (the click's only answer).

### Change-bar popup (app/hunktip.go, gitdiff.go)
- Text = the gutter's own `-U0` diff: `diffHunk.Body` keeps each hunk's
  `-`/`+`/`\` lines (collected only after an accepted header), so no
  fork on hover. `diffHunk` is no longer comparable — tests compare
  `hunkPos`.
- Target = the MARK cell on a line's FIRST screen row; refused where the
  cell shows a diagnostic dot (`diagsAtCell` non-empty). Dwell
  (`diagTipDelay`) + click door (`hunkGutterPress`, after
  `diagGutterPress`; second click closes via `pressClosed`).
- The one ENTERABLE passive popup: `noteHunkTipPointer` runs FIRST among
  the pointer hooks and claims motion/wheel inside its box (keeps the
  dwell layers off the code under it). Leaving bar + box does NOT close
  it at once — a pointer rarely goes straight down into the box: a GRACE
  (`hunkTipLeaveGrace` 400ms, from the FIRST step off, never restarted;
  tick + a late motion as backstop), cancelled by the box or the bar.
  Grace motion is NOT claimed; another tooltip opening closes the popup
  (diag / hover / overflow openers call `closeHunkTip`); entering the
  box cancels their pending dwell. Wheel inside scrolls the box only,
  even when it fits; wheel elsewhere closes and falls through.
  Keys, presses, resize, `openModal` close it; draw hides it for another
  tab (`hunkTip.path`).
- Code clipped (`clipRunes`), never wrapped; tabs → 4 cells; body capped
  at `hunkTipMaxRows` then scrolls, announced by ▴/▾ on its own border
  and "a–b of n" in the bottom border. NOT an overflow-marker surface.
- A LEFT press inside the popup opens the change view (hunkview.go):
  the hunk's diff, then the ORIGINAL in place (buffer context, shown
  only when the hunk's place verifies), `[ Revert change ]` alt+r /
  `[ Close ]` (default). Doors: that click, ≡ Git "Show change at
  caret…" (gated `hasDiffHunks`, flashes off a change), editor
  right-click "Git…" picker's "Show change…" (changed lines only, its
  first row).
  "Original" = the gutter's baseline, the INDEX. Revert edits the
  BUFFER as one undo step (`ApplyMultiEdit`), never saves, no confirm.
  The hunk is VERIFIED before writing: "+" lines must sit at Start..End;
  a removal (nothing to verify) needs `hunksMatchBuffer` — clean with no
  stamp, or `fileDiffsRev[path] == EditRev` (stamped by a revert on
  exact hunks, -1 otherwise, cleared by `handleGitDiff`). Mismatch →
  refuse with the reason, never guess. EOF "\ No newline" states are
  restored exactly (`TestRevertHunk_RoundTripsRealDiffs`).
  `dropRevertedHunk` removes the bar and shifts later hunks by the delta.

### Data formats (internal/format/kinds.go, inprocess.go, validate.go, app/validate.go)
- `format.kindFor` is the ONE table for formatter + in-process pass +
  validator (`TestKindFor_AgreesWithTheThreeVerbs`). JSONC carved out by
  name (tsconfig, jsconfig, .eslintrc.json, `.vscode/`).
- Builtin ladder: repo-local tool → global tool → in-process pass.
  External commands must rewrite IN PLACE (no jq). JSON tools don't chain.
- In-process JSON: `json.Indent` on trimmed bytes, never Marshal.
  Unparseable → not rewritten; unchanged → not rewritten; empty file is
  not an error. Adopted via `formatDoneEvent` → `ReloadAsEdit`.
- Validation reads the BUFFER; formatting reads DISK. Findings die with
  the revision (`liveProblems`). 400ms debounce armed only for validated
  kinds; parse once at open. One problem reported; columns in runes,
  offset-1. Go deliberately not validated (gopls does it).
- JSON messages are EXPLAINED (format/jsonexplain.go): keyed on the
  parser's error class + rejected byte + previous non-blank byte, the
  mark MOVES to the mistake (trailing comma → the comma; missing comma
  → end of the previous value; EOF → the unclosed opener). Unrecognised
  shapes keep the parser's wording and position.
- PostgreSQL (`kindSQL`: .sql/.pgsql/.psql) is FORMATTED; only
  .pgsql/.psql are also VALIDATED live (`sqlDialectKnown` — other
  dialects share .sql, whose answer stays the formatter's positioned
  refusal). ONE kind, the dialect asked only by the validator. The
  check (sqlvalidate.go) is formatSQL's front half — `lexSQL` +
  `matchSQLParens`, nothing more — so the underline and Format's refusal
  agree (`TestValidateSQL_AgreesWithTheFormatter`). Builtin: repo-local sql-formatter →
  pg_format → global sql-formatter; root `.pg_format` /
  `.sql-formatter.json` handed over with `-c` (tools search their CWD),
  else the file's style as flags (`sampleSQLStyle`). In-process
  (format/sqllex.go, sqlfmt.go) is TOKEN-PRESERVING: only whitespace and
  keyword case change, ENFORCED by re-lexing the output
  (`sameSQLTokens`) — never weaken that check. Clause layout only for
  DML/`AS SELECT`/EXPLAIN; other statements keep their line breaks.
  LONG LINES WRAP to a fixed 80 cells (sqlwrap.go, N-142; no knob: a
  width read from the file does not survive its own output) by a
  measure-then-break loop of whole layout runs: the writer streams, so
  each run records per-token geometry (`sqlGeo`, `mark`) and
  `sqlWrap.plan` adds decisions that only accumulate (2–3 runs,
  `TestRunSQLLayout_RunsStayFew`). Per line, left to right from the first
  overflow: break before the latest candidate that SETTLES it (keyword
  after an operand, or the item after a comma, at the line's outer
  depth; keyword beats comma; never `sqlWrapWeak` words), else explode
  the outermost inline group holding it (`frameWrap`: one item per line;
  needs a top-level comma or half-width content), else any break moving
  left. Decisions look only LEFT of the overflow (+ its group): in DDL a
  wrap break is the next Format's author break, kept at `fr.base+1`.
  A statement's lines are decided in order (`opens` + the statement
  wait in `plan`). `FuzzFormatSQL` checks the fixed point at widths
  8–107 — run it after touching the layout. Commas inside `[…]` never
  break a list (`sqlFrame.brackets`). Verbatim: strings, comments, COPY data, psql `\` lines, and $$ strings
  that are not a routine body. ROUTINE BODIES (sqlbody.go:
  `routineBodyLang` — CREATE FUNCTION/PROCEDURE `AS $$` or DO, LANGUAGE
  sql/plpgsql found anywhere in the statement outside parens, DO defaults
  to plpgsql) are laid out at the statement's depth; PL/pgSQL adds a block
  stack keyed on the word a statement STARTS with. `sameSQLTokens`
  RECURSES into a body (body-ness decided from the source stream alone);
  a body that won't lex/pair up is kept VERBATIM, never refuses the file.
  Labels keep their spelling (`plIsLabel`); body keywords join the case vote.
  Adjacent string literals keep a newline (grammar). Keyword case and
  indent by vote (no keywords → upper; no indent → 4 spaces). Only
  re-case `sqlKeywords` (reserved + rare-as-column); column-ish words go
  in `sqlContextKeywords`. Backticks / braces refuse.
- CSV (format/csvvalidate.go) is VALIDATED, never formatted (`kindCSV`;
  `BuiltinHandles` lists the formatting kinds, not `!= kindNone`).
  Strict `encoding/csv` decides; field count set by the first row. Mark
  moves to the mistake: extra field → its start; too few → the row's
  last char; unclosed / line-eating quote → the OPENER
  (`quotedFieldAt` re-walks the failed record). `.tsv` excluded (no
  quoting convention).
- **Reformat JSON (pick keys)** (format/jsonkeys.go, app/jsonkeys.go):
  records = one object / array elements / JSON lines (other lines kept
  byte for byte) / a stream; detection order single doc → pure lines →
  stream → lines with passengers. Output is key bytes + `json.Compact`ed
  value bytes — never Marshal (`TestProject_AllKeysIsCompact`: all keys
  kept == Compact). Top-level keys only. A dialog with a live preview,
  NOT a view mode; ticks = keep; bulk buttons act on the filtered view.
  Apply = one `ApplyMultiEdit` step over the selection or buffer,
  EditRev-checked; Copy via `jsonKeysCopyFn` (pinned in newTestApp).
- **Only Go formats on save** (`format.FormatsOnSave`). Everything else
  (JSON, non-Go `format.json` entries) runs only via ≡ File → "Format
  file" (`formatActiveFile`: saves a dirty tab first; a Go save already
  formatted, so it stops there). Both doors share `runFormatter`.
- Formatter order: project `format.json` (trust-gated) → builtin
  external (`BuiltinCommandsFor(root, path)`) → in-process → install
  offer. Go: goimports, else `gopls imports -w` + `gofmt -w`, else gofmt.
  `quiet=true` (auto-save) never prompts or flashes.
- ONE formatter run per path (`formatClaim`): a request mid-run is folded
  into a rerun; the done-event carries `seq` + the claim-time `EditRev`,
  and a moved EditRev is never adopted (the clean case re-saves the
  buffer and reruns). Launch only through `formatClaim`.
- Documents keep their indentation (`format.DetectIndent`, indent.go):
  narrowest space run or tabs by vote; no evidence → tool default. JSON
  tools get it as flags unless the repo configures the tool (prettier
  `--config-precedence prefer-file`; biome/deno skip on root config).

### Auto-save (app/autosave.go)
- Debounce on the sum of EditRevs; default ON; silent; quiet format;
  defers while a modal/menu is open; skips tabs changed on disk.
- CAPPED (N-118): a run of edits is saved at most `autoSaveMaxWait` (30s,
  never below the delay) after it began (`autoSaveDirtySince`, ended by
  every save pass and by nothing being dirty). The modal deferral
  re-arms with the PLAIN interval — a capped zero would spin.
- `"autosavedelay"` (default 5s, clamped [500ms, 5m]), no ≡ row; read
  via `autoSaveInterval()`.
- Focus-out and tab switch flush through `autoSaveTabIfEligible`. Focus
  is best-effort; the timer is the backstop. Never call `When()` on
  `*tcell.EventFocus`.
- `userconfig.Save*` round-trips unknown keys — never replace with a
  struct marshal.

### AI: Copilot, chat, context (app/copilot*.go, chat*.go, lsp/acp.go)
- Copilot sidecar = `copilot-language-server` over the same `internal/lsp`
  client; `"copilot"` opt-out; device-flow sign-in via
  `CallWithTimeout`; `editorInfo`/`editorPluginInfo` required. Host side
  effects via `copilotCopyCode`/`copilotOpenBrowser`. Menu rows stay
  clickable and flash why.
- Ghost text: NOT a DecorationSource — spliced into the cursor row after
  decoration merge; first line inline, `⋯+N` for the rest. Lazy doc
  sync; only EditRev movement arms the 300ms debounce; responses
  validated on (path, EditRev, cursor, reqSeq). Accept = select +
  InsertString of full InsertText. `"suggestions"` separate opt-out.
- Chat = ACP over `internal/lsp` (ndjson); no ACP SDK. Agent registry
  (chatagent.go: Copilot, Claude Code, Gemini), ONE panel, switchable;
  re-picking the agent is the retry. `"chatagent"`, `"chatmodel"`
  persisted, stale ids skipped silently. `connSeq` on every teardown.
- Chat is a TOOL WINDOW, docked RIGHT by default. Turns via
  `session/prompt` with `CallWithTimeout`; queued first prompt.
- Transcript is the model, rows derived (`chatRows`). Composer is the
  multi-line `chatComposer` (chat only; everything else uses
  `textField`): Enter sends, Alt/Shift+Enter breaks; the legacy
  ESC-CR fold ('m' + ModAlt|ModCtrl) is rewritten to Alt+Enter in
  handleKey BEFORE leaders. Composer hard-wraps.
- Focused chat owns paste (`chatPasteTarget` vs `editorPasteTarget`,
  mutually exclusive). Selection/copy in derived-row space; copy buttons
  are derived rows (`chatActionRect`).
- Permissions: hooks run per-request goroutines and block; every request
  answered exactly once (pick / reject / cancelled via
  `chatFlushPermissions`); queued, never steals the modal slot.
  `"chatwrite"` read-only mode enforced at handshake, fs handler, and
  auto-rejecting mutating kinds. fs is root-confined, reads buffers
  first, writes then `refreshTreeNow()`.
- Context attachments: PUSHED as embedded resources (no
  `resource_link`), per-turn not sticky, auto-context toggle
  `"chatcontext"` (selection beats file), buffer content, capped with the
  cut announced, fenced fallback when `embeddedContext` is false.
  Single-width markers.
- Archive (chatstore, chatarchive.go): New chat archives, empties AND
  restarts the session (`chatRestartSession`, never clears `dead`). No
  confirmations; both refuse mid-turn. Saved after every turn; one file
  per conversation (`archiveID`, nanosecond ids). Restored chats say the
  agent memory is gone. `chatRevealPanel` for reading. Leaders Esc-a-x /
  Esc-a-r.
- Summarize (Esc-a-z): `selectionOrFileTarget` (shared), `chatAttachOnce`,
  visible chat turn, prose prompt.
- Tests: `fakeCopilotConn`; `a.copilot.dead` / `a.chat.dead` true.

### MCP, skills, plugins, GoNotes
- **MCP** (internal/mcp, app/mcp.go): `~/.config/ced/mcp.json` in the
  Claude-Desktop shape. Declared to the agent in `session/new`; ced's own
  client (stdio only, over `lsp.StartNDJSON`) connects only on a ≡
  action. Generation-checked; stale ready events close their client.
  All pickers. `Describe()` shows env KEYS only.
- **Skills** (internal/skills, app/skills.go): read `~/.claude/skills`,
  `<project>/.claude/skills`, `~/.config/ced/skills`; precedence ced <
  user < project, shadowing in place. Pushed only on purpose as a
  `chatAttach` + `chatSkillDirective`. Never executed. Hand-parsed
  frontmatter — no YAML dep. Leader Esc-a-s.
- **Plugins** (internal/plugins, app/plugin*.go): JSON manifests of SHELL
  COMMANDS — ced never hosts code. Nothing runs at startup; `"plugins"`
  kill switch honoured at every surface. stdout = answer, stderr kept
  separate (decorations read both, ignore exit status). Output discarded
  if (path, EditRev) moved. Decorations keyed by (file, provider); empty
  result replaces. Compiler/grep output format. Esc-x = dynamic
  namespace (arms nothing when empty). Edit debounce 800ms. User-scoped
  only — project plugins would need format.json's trust store.
- **Recipes** (search/rewrite.go, app/recipes.go): a plugin COMMAND with
  `"rewrite"` steps instead of `"command"` (exclusive, with `input` /
  `output` / `prompts`), so ≡ row, palette, `Esc x` key and collision rule
  come free; `runPluginCommand` branches. The LINE is the unit: steps
  chain on one line's text → one `Change{Before, After}` → one row
  (`old → new`, `changedSpan` grown to whole words); a row applies only
  while its line still equals `before`. Steps are regex and
  CASE-SENSITIVE by default (unlike the bar). `NewRewriter` refuses at
  LOAD what would silently delete: a missing `replace` (pointer field), a
  `$1_x`-style reference to no group. Shares `projectSearchSeq` with Find
  all in project (same list, last ask wins). Dirty tabs are scanned from
  their buffers. No shell, so no trust question; user-scoped like every
  plugin.
- **GoNotes** (internal/gonotes, app/gonotes.go, Esc-a-n): body is the
  selection VERBATIM; provenance in the description; tagged `ced`. HTTP
  only (bytdb is single-writer). Config via GoNotes' own env vars and
  shared token cache. One login retry. Failures open the info modal.
  Privacy chip on every note prompt (`alt+p`); ✦ draft (`alt+a`).
  `agentOneLine` shared with `commitSubject`.

### Git
- **Panel checkbox is a multi-selection tick, NOT staging.** Stage state
  is the XY porcelain code drawn verbatim. Verbs behind `Actions ▾`
  (openPicker); targets fall back to the highlighted row; ticks pruned on
  refresh; no-op rows omitted. Writes via `runGitCmd`; Discard/Delete
  confirm.
- **Panel keyboard (gitpanelkeys.go)**: opening the panel, a click in its body
  and `leaderGitPanel` (Esc g / ⌘G: focus, else toggle) set `gitPanel.focused`;
  arrows walk the files, Enter opens one. Not on a restored layout, never on an
  empty list. It yields where the tree does (`listsYieldKeys`). The survey
  (`walk`) is a separate owner: starting it clears `focused`, ending it gives
  the EDITOR the keyboard. "Does the panel have the keys?" = `gitPanelHasKeys`.
  A paste aimed at it is dropped with a flash, never replayed as keys.
- **Detail pane reads (paneread.go, N-203 to N-205)**: the git panel's diff,
  the git log's commit and the cherry-pick preview's are asked for only
  through `requestGitPanelDiff` / `requestGitLogDetail` / `ensureDiff`. ONE
  read in flight per pane (`paneReads`); moving off its row (or the ignore-ws
  switch) CANCELS it and drops its answer (`left`), the same row asked again
  lets it finish, and the next read is for the highlight as it is when the
  last one lands. A file asked again is owed one more read, a commit isn't: it
  doesn't change. The preview caches, so a load left behind has
  `cherryPickDiffGrace` to finish, and only an answer CUT short is dropped
  (`cut`), never a whole one that came late. A read that can stop being wanted
  goes through `gitReadOutputCtx`, its context descending from `gitReadLife`.
- **Restore (gitrestore.go)**: one verb `restoreFile` behind three
  doors — tree "Git restore…" (repo files only), tab menu, ≡ Git
  "Restore file (discard changes)…". `checkout HEAD --` (same as the
  panel's Discard: work tree AND index). Probes synchronously, confirms
  with the loss sized (numstat, staged, unsaved edits); untracked/new
  and clean files flash instead. An open tab adopts via
  `ReloadUndoable` (one Undo back); reconcile is held off the path with
  `formatRunBegin/End`, released on both outcomes.
- **Conflicts (editor/conflict.go, app/conflictview.go, conflictpanel.go,
  gitopstate.go)**: strict markers (exactly N chars + space/EOL; N `=`
  alone), unclosed openers are text; scan memoized per (EditRev, size).
  N = the `conflict-marker-size` gitattribute (default 7), asked of git
  only for UNMERGED files (`loadConflictMarkerSizes`, one `check-attr
  --stdin` fork in the snapshot) and pushed onto tabs
  (`applyConflictMarkerSizes`, wireTab); never a looser match. The MODEL
  is positional (current above, incoming below; --ours/--theirs and XY
  letters follow position in every op), but every LABEL goes through
  `conflictsides.go`: role + name per op — merge yours/theirs,
  cherry-pick yours/picked, revert yours/revert, rebase upstream/YOURS
  (your commit is BELOW). Never hard-code "current"/"incoming" in a
  label; no op known → exactly the positional words. Names from the op
  record (`a.conflictPanel.info`, kept fresh by `refreshGitStatus` even
  with the panel shut, summary reused via `reloadGitOpInfo`), gaps from
  marker labels, never "HEAD"; a record for another op lends no names.
  The `=======` (and diff3 `|||||||`) line carries a ▲/▼ label
  (`editor.NoteSource`, a third optional source interface: lens > source
  note > caret note > inlay), runs lifted to 4.5:1 (`liftToContrast`).
  Resolve = one structural undo step, bottom-up for all-blocks; never
  stages. The view (washes + lens, `conflictSource` in wireTab) is GATED on
  `a.gitConflicted[path]` — marker fixtures stay quiet. Lens IDs carry
  `conflictLensTag`; the block is re-checked by its opener line at click.
  Panel = tool window `toolConflicts` (generic header), furniture: op line
  (Continue/Skip/Abort/⟳, right-aligned via `layoutButtonsRight`), sides
  line, file rows with state buttons. Op + files RE-DERIVED each refresh;
  only the "marked resolved since this stop" list is remembered (keyed by
  op + stopped commit). Open files' counts are read LIVE from the buffer
  (`conflictFileCount`) — a reload/undo/keystroke must never leave a
  stale row. Presence conflicts (DU/UD/AU/UA/DD) get Keep/Delete and never
  count as "ready". Staging saves via `saveForStaging` — NO format-on-save
  or plugin hooks (they'd race add→continue). The stop hook
  (`gitConflictFailHook`) raises the panel + opens the first block, and
  claims the event only when files are unmerged (else git's message
  modal). Continue/skip use the hook too (a continue can stop on the next
  commit); `gitConflictAfterStep` closes the panel when the op ends.
  `conflictPanel.unseen` is the cats "blocked" mark for a stop (the panel
  isn't a modal), cleared by the next key/click in handleEvent.
  Compare sides (conflictcompare.go): the compare panel, not a merge
  editor; applied side is NEW (current → incoming; base is old on both
  diff3 pairs, which a picker chooses between). Lens button LAST (shed
  first; nibble `conflictCompareLens` 0xf, never a ConflictChoice),
  right-click row, ≡ Git "Compare conflict sides…". ⟳ re-finds the block
  by OPENER LINE; gone → flash, old diff kept. Status bar
  ⚠ segment + tree error colour read the snapshot (`gitOp` rides the
  existing rev-parse via `--absolute-git-dir`). The picker stays as the
  keyboard door.
- **Cherry-pick dialog (cherrypick.go)**: `HEAD...src --right-only
  --cherry-mark --diff-merges=first-parent`, capped (announced); `=` rows shown dimmed and
  unpickable. MERGES are listed (`⑂`) and picked with `-m 1` — always
  parent 1, no picker; `-m` added only when a merge is ticked, and rides
  in the SAME command as non-merges (git ≥ 2.21). A merge whose non-first
  parents are all on HEAD is `synced` → `[=]`, unpickable (one `rev-list
  … --not HEAD`). Log failure → legacy `--no-merges` rerun, summary says
  "merges hidden". Diff preview (cherrypickdiff.go, alt+d / detail-row
  toggle): a pane INSIDE the dialog (it grows to the window, list ≤ a
  third), follows the highlight, load asked from the pane's draw, cached
  by hash, event addresses its dialog; Alt/Shift+arrows and the wheel
  over it scroll it. Type-to-filter is a VIEW (`m.vis()`, cursor indexes
  commits, scroll the view), Esc clears it first, Select all = visible
  rows, hidden ticks still picked and counted in the summary; ⚠ = touches a file HEAD changed since the merge base. Loaded
  off-loop, seq-checked. Applied OLDEST FIRST in one `git cherry-pick`;
  `-x` dropped with `--no-commit`. Refused (panel shown) while an op is
  parked. Alt chords a/x/s/b are the button twins.
- Commit of a selection stages first (`gitCommitFiles`, `runGitCmdSeq`);
  every commit prompt submits through `gitCommitScope` → `gitCommitFiles`
  or `gitCommitAll` (the only two that arm the receipt). `commitScope`
  (files / index / `all`) rides the ✦ round trip (`gitCommitDiffEvent.all`,
  `commitSuggestReq.all`) so a draft reopens the prompt it came from.
- **Commit all (gitcommitall.go, `Esc G`, ≡ Git "Commit all changes…")**:
  refused outside a repo / while an op is parked (Conflicts panel shown);
  saves dirty tabs INSIDE the root first, at prompt OPEN (`saveTabAt`,
  guard resume = the whole gesture), then a FRESH `loadGitStatusFiles`
  for the count / ✦ diff; Enter = `add -A -- <root>` + `commit -- <root>`
  — pathspec is the FOLDER, never the counted list (staged renames,
  late changes), so nothing outside the project is committed or
  unstaged. The prompt is the confirmation; no ⌘ chord (⌘K is cats').
- Agent-drafted messages: a visible chat turn claimed by generation +
  transcript mark (`commitSuggestReq`); draft only pre-fills. An agent's
  FAILURE can come as the words of a turn that ended well (Copilot:
  `Error: You have exceeded…`), so both drafts read their answer through
  `chatDraftText`, which flashes the reason and opens no prompt. The
  start-up queue holds ONE prompt: a draft ask (✦ commit / ✦ note title /
  Summarize) REFUSES over a queued message (`chatQueueBusyReason`), and
  the composer refuses to append to a queued claimed draft
  (`chatQueueHoldsDraft`) — never overwrite, never mix. Diff is
  `diff HEAD`, capped, includes untracked contents.
  `"commitmsgtrailer"` adds `Co-Authored-By` ONLY to drafted messages
  (`openCommitPromptDraft` vs `openCommitPrompt`). `promptModal.extras`
  = button row with Alt chords. Agent unavailability is a reason
  (`commitDraftBlockedReason`), not a hidden button.
- Commit receipt: passive layer, never takes the modal slot; dismissed by
  anything without consuming the key; reads `git log -1` via
  `gitCmdDoneEvent.onOK`. A successful push shows git's own output in
  the SAME panel ("Pushed", gitpushreceipt.go) via `onOKOutput` /
  `runGitCmdOKOutput`; both open through `openGitReceipt` /
  `openReceiptContent` (content replaced WHOLE via `receiptContent`), one
  replaces the other. The push receipt shows ALL the output: capped only
  by the window (`pushReceiptMaxLines`), widened to its longest line
  (`pushReceiptWidth`) so a PR URL is never hard-wrapped. The first URL
  on a `remote:` line (never the `To <url>` line) is the link →
  `[ Open link ]` (`browserArgv` via `hostRunAsync`) / `[ Copy link ]`
  (OSC 52), click only. The push receipt has NO window, link or not
  (`receiptContent.sticky`: `armCommitReceiptExpiry` bumps seq and
  schedules nothing, `handleCommitReceiptExpire` refuses it) — it stays
  until a key or click, so copying the PR link is never a race; content,
  so a commit receipt replacing it never inherits it. Output is remembered
  (`App.lastPush`) even when the panel declines; ≡ Git "Show last push
  output" reopens it. A COMMIT receipt carries `[ Push <branch>… ]` (click only,
  keys still pass through) under the Actions row's condition
  (`hasGitPushTarget` + branch), captured at open; it runs `openGitPush`.
  Offering the button lengthens the window (`commitReceiptPushFor` 20s
  vs `commitReceiptFor` 7s, picked by `commitReceiptWindow` at every arm).
  The expiry is HELD while the pointer is inside the box and re-armed
  (full window) on leave (`noteCommitReceiptPointer`, never claims).
- Blame (gitblame.go, Esc-A): blames the BUFFER (`--contents -`). Two
  styles, `"blamestyle"` + ≡ Git row, both measured on every
  `fileBlame` (`newFileBlame`) so a switch never forks git: `bands`
  (default) = date + author on EVERY line over a per-commit
  `LineAnnotation.BG` band, hue keyed by hash, adjacent runs never share
  a hue, text lifted to 4.5:1 by `blameBandFG`; `compact` = hash · name ·
  age once per run. Switching style never turns the layer on. Author
  label = given name; surname letters only where two authors in the
  FILE share it (`disambiguateBlameAuthors`, in the parser) — no knob.
  WINDOW passes for a FIRST blame (no column, or only a partial one;
  N-143): the whole-file pass starts at once, and a window job
  (`blameWins`, the request's buffer SNAPSHOT) asks `-L` around the
  viewport (`blameWindow`, a screen either side; none when that is the
  whole file) once the full pass is silent for `blameWindowDelay`
  (300ms — cost follows history, not length) or AT ONCE past
  `blameWindowAbove` (5000) lines. While the full pass runs, a viewport
  on un-asked lines asks another window (`blameWindowFollow`: after
  every event AND after each frame — Render is where PageDown scrolls;
  one in flight, asked ranges never re-asked, a failed window ends the
  job). Windows of ONE seq merge (`mergeBlameWindows`, labels and widths
  re-derived over the union); a newer seq's window replaces, never
  mixes. The FULL pass always wins and drops the job (`blameLanded`: a
  window after its full answer is dropped; a nil window deletes
  nothing). A window is `fileBlame.partial`; `at` reports
  unanswered (empty-Hash) lines as unknown, never as uncommitted;
  unanswered runs paint a muted `…` on their first row. A partial means
  a full pass is out — `menuBlameCommit` parks, never re-asks. Re-blames
  (settle, save) are whole-file only. Doors: Esc-A, ≡ Git, editor
  right-click Git… "Blame this file" / "Hide blame".
- Git log (Esc-L): tool window; capped 400; SCOPE (gitlogscope.go)
  defaults to the CURRENT branch (no rev = HEAD, follows a switch),
  else `--all` (`gitLogScopeAll`) or a FULL refname, session-only,
  spliced in by `gitLogFilterArgs` (the plain list is its empty query;
  `c:` ignores scope); header `⑂ <name> ▾` + ≡ Git "Git log branch…"
  open one picker (Check out row for a viewed local branch; a viewed
  REMOTE one gets `gitLogScopeRemoteCheckout`: its tracker by upstream,
  else create `--track` under the stripped name, else a name prompt
  when an unrelated local owns it — then scope back to HEAD); scope is
  session-only BY DECISION (N-111), not persisted; a vanished
  ref falls back to current with a flash. Actions picker
  (only `reset --hard` confirms); selection kept by hash; refresh rides
  `refreshGitStatus`. Ticks (gitlogticks.go): the leading blank cell,
  keyed by hash holding the row, NEVER pruned against the (possibly
  filtered) list; set rows lead the Actions picker only while ticked;
  order = streamed `rev-list --topo-order` (a plain walk lets a ticked
  parent win a same-second tie), never dates; one `cherry-pick`, refused while an op is parked; cleared
  on success only. MERGES (`gitLogCommit.Merge`, from `%P`) are
  cherry-picked AND reverted with `-m 1` — single rows and tick sets,
  added only when a merge is in the command, named in the confirm
  (`gitLogMergeNote`).
- Git status report (≡ Git + panel Actions): long format with
  `color.status=false`, `advice.statusHints=false`; capped to the window
  with the cut named; declines an occupied modal slot.

### Compare panel (internal/diff, app/compare.go)
- Active buffer is the NEW side for every file/paste source. Two-slice
  sources (selection vs paste, conflict sides) go through `compareTexts`,
  the general form, which RESETS the source fields — callers set
  `oldPath`/`newPath`/`newLineBase`/`conflict` after it. Pure-Go patience diff; LCS only
  within `lcsCellBudget`. `SplitLines` adds no phantom line. Buffers over
  disk, except a file vs. itself (saved copy). Pasted text is a source
  (armed paste target). ⟳ re-reads via `compare.oldPath`. Tool window;
  its ≡ show row opens a picker. No leader.

### Diff views (app/diffview.go, comparerevert.go)
- ONE layer for every diff pane: compare, git panel diff, git log
  detail, cherry-pick preview. The UNIFIED lines stay the model (hunk
  spans, patches, `diffTargetLine`, `gitLogDetailTarget` untouched);
  side by side is a LAYOUT (`diffLayout` → `[]diffRow`), unified being
  one full row per line. Scrolls count DISPLAY rows; any row → line
  mapping goes through `diffRow.line()` / `diffPane.lineAt`, never
  `scroll + y`. Headers/@@/markers/metadata stay full rows (chips ride
  on them in both layouts); combined diffs never split. Pairing is
  positional per -/+ run.
- Intra-line emphasis (split only): a paired row goes through
  `diff.Words` (internal/diff/words.go) — the SAME patience differ over
  word tokens, never a second algorithm. Compared RAW (after the
  prefix), spans mapped to display runes (`diffSpansToDisplay`); lazy
  per row, cached on the pane (`emphasisAt`, keyed by `diffIgnoreWS`;
  `diffRow` stays comparable — no slices on it). Pairs sharing < half
  the longer line's non-blank runes get NOTHING. Fill = the side's
  colour at `diffEmphasisMix` over bg, text `liftToContrast`ed
  (`TestDiffEmphasisStyle_VisibleOnEveryBuiltin`); no RGB → reverse.
- `diffPane` caches by slice IDENTITY + mode — surfaces REPLACE their
  lines slice, never edit it in place; new text resets the change cursor.
  `setDiffSplit` remaps every pane's scroll + cursor (`switchMode`).
- `"diffview"` unified/split is persisted; ignore-ws (`diffIgnoreWS`) is
  SESSION only. Compare re-diffs held sides (`sideOld/sideNew`,
  `diff.DiffWith`: equal lines carry the NEW side's text); git panes
  re-run with `-w`, the event carries `ws` and a mismatch is stale. A
  `-w` git panel diff (`diffWS`) has NO hunk verbs (they don't apply).
- Steppers walk CHANGES (runs), not hunks; relative to the current
  change while on screen, else to the viewport; stop at the ends.
  Doors: header toolbar ▲ ▼ split ws (`diffToolbar`, right-aligned,
  sheds ws → split → the pair; tips in buttonTips), ≡ View rows (act on
  `lastDiffSurf`), git walk `]`/`[`, cherry-pick alt+n/p/v, change view
  alt+p/n/s (its own nav row; not -w — the gutter's -U0 hunk).
- Drag-select (diffselect.go): `diffPane.sel` in DISPLAY-row space,
  cleared by the layout rebuild; ONE side per drag in split (holes
  skipped, full rows whole); text = display form, clipped rows whole
  (… = to EOL); geometry only via `diffSelTextRect`; painted as an
  overlay at the end of `drawDiffRows`. Armed by EVERY diff pane: the
  git log detail (`"gitlogsel"`, its own wiring), the compare panel and
  the git panel's diff through `diffSelSurfaces` (`"comparesel"` /
  `"gitpanelsel"`; each pane's paint method — `comparePaint`,
  `gitPanelDiffPaint` — feeds draw AND hit-test), and the cherry-pick
  preview inside its modal (`selecting`, `diffPaint`). COPY ON RELEASE
  (⌘C rarely crosses tmux), Esc / an outside press clear, ⌘C with a
  live selection copies it, not cmdCopy. Arming runs AFTER the pane's
  chips (`[↺]`, hunk chips — `gitPanelHunkChipHit` asked first) and its
  double-click record.
- Compare revert: `[↺]` per hunk only when the new side is a whole OPEN
  buffer (not selection/conflict — `compareRevertBlocked` says why);
  buffer edit, one undo step, unsaved, no confirm; "+" side VERIFIED
  against the buffer, then the comparison re-runs (scroll kept).
  ≡ Compare "Revert a change in the compare view…" is the picker twin.

### Diff editing (app/diffedit.go, diffeditgit.go)
- The compare panel and the git panel's diff are EDITABLE in place
  (IntelliJ's diff). The TAB is the editor: a session binds a pane to an
  open `*editor.Tab`, makes it active, and keys go through handleKey's
  normal editing switch — never a second key path, caret or undo. The
  pane only maps caret ↔ rows, paints the selection + terminal cursor
  (`drawDiffEditCursor`, after every panel) and turns presses into
  `MoveCursorTo`. ONE session (`App.diffEdit.s`).
- While editing the pane shows a WHOLE-FILE listing (`diffEditListing`:
  one `@@ … ✎ label` header, every line), written INTO the surface's own
  lines field so layout / steppers / split / ws / markers work
  untouched. `lineRow` / `bufLine` map both ways; never `scroll + y`.
  The old side gains `""` only when the buffer ends in one
  (`diffEditSides`, full-slice expression — never write a held slice).
- Re-diff is LAZY, once per frame (`diffEditPrepare` at draw and in the
  pane's press handlers) on EditRev / ws; the view keeps its top buffer
  line on its row (`diffEditTopAnchor`); the caret is revealed only when
  it MOVED (`seenCur`/`seenRev`), so the wheel never snaps back.
  Horizontal scroll (`diffPaint.hscroll`) exists only while editing,
  body rows only.
- Ending is decided in `diffEditAfterEvent` (FIRST after-event hook —
  ending may save), never in draw: pane closed, tab not active / gone /
  previewed / image, tree/terminal/chat focus, git walk, or the
  surface's lines no longer the session's slice (a new comparison —
  then NO restore). A press outside ends it EXCEPT dock seams, ≡ and the
  status bar. Esc does NOT end it (`Esc s` must save). Doors: a press on
  new-side text (context / `+`, the right half split) — old side and
  headers keep drag-copy; header ` edit ` (`diffToolbarEdit`: shed after
  the toggles, before the steppers); ≡ View "Diff view: edit the file".
- Revert = per-CHANGE `[↺]` in a reserved `diffEditLane` right of the
  text (`diffEditRevertEdit`: VERIFIED against the buffer, one
  `ApplyMultiEdit`, unsaved); the old whole-hunk compare chip stands
  down while editing; the ≡ Compare revert picker lists the changes.
- Compare: editable only when `compareEditBlocked` is "" (same as revert
  + a comparison that ran); old side = `sideOld`; ⟳ re-reads only the
  old side; leaving re-installs hunks of the buffer NOW
  (`compareLeaveEdit`).
- Git panel: old side = `git show HEAD:./rel` (`diffEditReadHead` seam),
  OFF the loop, seq + pending-path checked; decoded via
  `editor.DecodeBytes`; not-in-HEAD codes (`?`, `A`, `R`, `C`) → empty
  side. While editing: git's diff answers are DROPPED, hunk chips off
  (`gitPanelHunkChipsAt`), an emptied file list keeps the pane. Leaving
  flushes via `autoSaveDepartingTab`, then `requestGitPanelDiff`,
  scrolled by `gitPanel.revealLine`. Selecting another file ends it.

### Tool windows + layout (app/toolwindow.go, tool*.go, splitter.go)
- Every panel (tree, git panels, conflicts, problems, compare, terminal, chat,
  book contents) is a
  tool window on one of three edges; ONE visible per edge
  (`claimDock`). The bottom edge spans the whole width; side docks stop
  above it (`dockSplitterHit` is row-aware).
- No button rail. Find bar hugs the editor, above the bottom dock.
- Tools lacking their own header get the generic one (`toolDef.ownHeader`);
  the tree hides its EXPLORER row (`HideLabel` moves the ROW MAP too).
  `toolRect` = whole dock, `toolBodyRect` = content. Header checked
  before the seam.
- Sizes per tool per axis, 0 = auto; width includes the splitter. Tree
  width reads through to `App.sidebarWidth`. `rawDockCols` avoids clamp
  recursion (`TestOppositeDocksDoNotRecurse`). Hidden tool → zero rect.
  `showTool` can refuse; callers read the answer.
- Nothing about layouts confirms. ≡ Tool windows = three rows + pickers.
  Find-all list and find bar are NOT tool windows.
- Layout persisted per project in `session.Entry.Layout`, sparse;
  restored through `showTool` silently; `clampToolSizes` refuses on a
  zero-size window (`TestApplyToolLayout_SurvivesAnUnsizedWindow`);
  `toolLayoutLoading` latch stops write-back during restore.
- **Focus mode (focusmode.go, N-181)**: ≡ View row (no leader), plus a
  right-click row only while it is on. Panels are really CLOSED through
  their hide hooks and HELD by id (the pinned Find-all list too); leaving
  sets their open FLAGS, never `showTool` (that takes the keyboard, picks
  rows, asks). `encodeToolLayout` asks `toolHeld`, so the layout on disk
  stays the held one; the mode itself is not saved. `hideTool` on a tool
  that is away means "don't bring it back" (`focusForget`): call it blind
  when a panel's subject ends. Row geometry comes from `tabBarRows()` /
  `bodyBottom()`; never write row 1 or `a.height - 1` for an edge of the
  editor or the status bar. Messages (`statusMessage`) are laid over the
  bottom row, or the top one when the cursor is there: no row of their own.
  Inside cats it also asks for the window (catsfill.go, N-185: `pane.fill`,
  own pane always named). Requests go through `catsSendFill`, one behind the
  other; whatever ends focus mode calls `catsUnfillWindow`, and every exit
  `catsFillClose`, which waits. Failure is silent, and ced never asks again
  because the focus came back.
- `termDockLeft`, the tree flip, `"termdock"`, `"toolstripes"` are
  retired (still parse, ignored).
- Seams: grab zone = divider + column on its PANEL side (mirrors for
  right docks); drags carry `dragSplitOffset`; grip glyph on middle rows.
  Ceilings are the neighbour's reserve. `minSidebarWidth = 18`,
  `minEditorAfterDrag = 40`. A drag that moves the seam calls
  `lockTreeAutoFit`.

### File tree
- **Recent-folders star (filetree.go)**: `⭑` (U+2B51, NEUTRAL width) BOLD
  in `DiagWarning` gold, ONE cell (`recentStarWidth`) — the two-cell emoji
  `⭐` was too big, `★` (U+2605, ambiguous width) a little too small; size
  within one cell = pick the glyph the fallback font draws bigger. The router asks it
  BEFORE the splitter (`recentStarRect`, N-189): in the last column it is in
  the grab zone. One space after the project name on the root row;
  click = `menuRecentFolders` (≡ File "Recent folders…" is the twin):
  TWO PANES (`openPickerPanes`, palette.go: tabs on the title row via
  `paneTabs` for draw + hit-test, Tab/Shift-Tab, query kept across a
  switch, counts = match counts, title gives way when narrow, height fixed
  to the taller pane) — Local FIRST = Recent locations' top level
  verbatim (`recentFolderLocalRows`); Global = ced recents, then
  `· cats`. Opens on Local, on Global when Local is empty; both tabs
  always shown. Local's sections (shared with Recent locations via
  `locationSections`) sit under HEADINGS "MRU n" / "MFU n"
  (`paletteHeading`: a spacer row with a name and a ⧉ copy, geometry only
  via `headingCopyRect`, Alt+r / Alt+f twins, picker stays open); the
  copy spells folders ROOT-relative, never the drill-in's short labels. One
  list with a divider buried Local below the fold — don't merge them
  back. Global rows go through `openRecentFolder`
  (catsworkspace.go): Tier 1 = running ced on the folder (agent.focus) →
  new ced tab in the folder's awake, unlocked workspace → new tab in the
  current one; Tier 0 = re-root. A workspace is matched by its
  `workspace.list` `cwd` (stored identity folder, exact) first; for a cats
  without that field, by evidence (name == folder label + a pane under
  it, else a pane AT it), never the name alone. A
  narrow panel cuts the NAME, never the star (pinned to the last column;
  none under 4 cols). Render stamps the
  column, `RecentStarAt` reads it and is checked BEFORE `HitTest` (which
  answers root for the whole row); `ContentWidth` measures it.
- **Auto-fit (treeautofit.go)**: `autoFitSidebar` runs at the top of
  `draw` before any rect is read; grows only, floor
  `defaultSidebarWidth`, cap `autoFitMinEditor` (80) and a share of the
  band. Measurement shares `nodeRowSegments` with the renderer; measures
  all expanded rows. `"treeautofit"` default on (off in newTestApp).
- **Find files in folder (app/finder.go)**: the file finder with a
  SCOPE on the modal (`finderModal.scope`, root-relative), never on the
  shared index; `Finder.SearchUnder` matches and returns paths RELATIVE
  to the folder. Tree folder row under "Find all in folder…"; root =
  "Find file in project…" (plain finder via `searchScopeDir`); ≡ Find
  twin on the active folder flashes the how-to when none is active.
- **Type-to-find (filter.go, treefilter.go)**: substring match per rune
  fold; no timeout; clears on Backspace-to-empty, Esc (side effect),
  focus loss. **No bare letter is a command in the focused tree** —
  only Space and `*` on an empty pattern. Tab/Shift-Tab cycle. Scope =
  expanded active folder else project, captured on first rune. Visible
  rows only. Paint = `FindMatch` + bold after the row.
- **Keyboard focus (treenav.go, N-196)**: whatever takes the user to a file or
  to a place in the open one gives the keyboard to the editor (`openFile`,
  `switchToTab`, `listsYieldToJump` for anything that ends in `MarkJump`). Only
  a click on a file's row keeps it in the tree.
- **Marks (treemarks.go)**: the tick borrows the row's leading blank cell
  (`TestMarks_TickCostsNoWidth`); keyed by PATH; `MarkedNodes` walks the
  loaded tree in order. Bulk marking only over visible rows;
  `MarkRange` only adds. Verbs reuse single-file paths
  (`doDeletePaths`, `createZipMulti`, file clipboard); archive entries
  relative to the common parent (`commonParentDir` by segment); paste
  plans reserve names (`uniquePastePathExcept`). Partial sets reported.
  No Discard row. Delete clears the set.
- **Copy to… (copyto.go)**: copy into a TYPED folder anywhere on disk
  (Paste only reaches folders the tree shows). Doors: tree right-click
  (root included), tab right-click (acts in place), ≡ File "Copy file to…" / "Copy folder (…) to…"
  (project when no subfolder), marks picker "Copy N items to…". Shares
  Paste's engine: `planCopyInto` (plan before writing, names reserved,
  folder-into-itself refused after `resolveExisting` on both sides) →
  `runCopyPlan` → `pasteDoneEvent` (`into` set = Copy to… receipt naming
  the destination and any " as <new name>"). The destination is a
  FOLDER, never "copy as": an existing file is refused; a missing folder
  is created only after a confirm, and refusals run BEFORE that confirm.
  Never overwrites. Both verbs copy an open dirty tab's BUFFER
  (`dirtyBufferOverlay` → `Tab.EncodedBytes`), never saving it. A copy
  keeps date and xattrs (`transfer.KeepAttrs`, shared with Move: a
  read-only copy is made writable while they are set); a buffer's copy is
  dated today. Folders are finished last (`copiedDir`). Field
  seeded with the last destination (`history.CopyDestinations`, recorded
  when a copy runs, display form).

- **Shared file clipboard (fileclip.go, internal/fileclip)**: Copy also puts
  the paths on the macOS pasteboard as file URLs (Finder and every ced read
  them), elsewhere in `<runtime dir>/files.clip`. READ ONLY ON A PASTE / MOVE
  HERE CLICK, never ahead (catsclip.go's rule): so those rows are always
  offered and name no file, since a name would be a guess. The shared
  clipboard outranks `fileClipPaths` (it saw every copy), except while ced's
  own copy is on its way out or failed to get there (`sharedClip.writing` /
  `.local`); ced's list is never overwritten from outside. Every door goes
  through `withCopiedFiles`. A directly built App has it off and runs inline
  (`sharedClip.on`; `New` sets it). Tests of the scripts use a NAMED
  pasteboard, never the general one. Tree Copy on a ticked row takes the
  whole set (`ctxCopyPaths`), as a drag does.
- **Move (moveto.go)**: Move here = the COPY clipboard moved instead of
  pasted (Finder's ⌘C, ⌥⌘V) — no Cut state; Move to… = Copy to…'s prompt
  and destination history. Never overwrites: a taken name is a CONFIRM
  ("keep both?"), never Paste's silent rename. `outermostPaths` drops
  sources inside other sources. Same disk = rename on the main loop;
  EXDEV = `transfer.Copy` → `moveCopiedEvent` (tabs switch HERE, before
  the delete) → `RemoveSource` → `moveDoneEvent`. RemoveSource deletes
  only entries still at the version recorded before the copy — never
  `os.RemoveAll`. Tests reach that path through the `moveRename` seam.
- **A copy is on the disk before its original goes (transfer/flush.go,
  N-197)**: `transfer.Copy` ends in one `syncfs` (Linux) or an fsync per file
  and one full sync (macOS). Without it an APFS disk held nothing of the copy
  when the receipt said "Moved".
- **File work in the background is on a list (filejobs.go, N-198)**:
  `fileJobBegin` at the start, `fileJobEnd` in the handler of its done event.
  Quitting, ✕ and opening a folder go through `afterFileJobs`, which asks.
- **Undo move (moveundo.go)**: ONE slot (`App.lastMove`), filed by
  `finishMove`; the way back is `moveItems` with the pairs turned round.
  Asks nothing, never overwrites, never "keeps both"; what couldn't go back
  stays in the slot. Plain undo means the move only while `moveClaimsUndo`
  (tree focused AND no EditRev moved since), else the text: someone undoing
  their typing must not reverse an old move. `moveUndoFollow` (from
  `pathMoved`) keeps both ends true through later renames. Emptied while a
  cross-disk move runs.
- **Drag in the tree (treedrag.go)**: a press on a row only ARMS; the click
  (`sidebarClickNode`) happens on the RELEASE, a drag starts when the pointer
  reaches another row. `sidebarPress` returns the dragMode, and EVERY press in
  the tree owns the button until the release (`treeHoldMode`): without one the
  router reads each held motion as a new press. EVERY DROP ASKS, default No
  (a taken name's own question replaces it): over SSH the row last seen lit
  need not be the one under the release. `Tree.DropDir` is set AFTER the tree
  is drawn, then drawn again if it changed; the status line is derived
  (`treeDragStatus`), never a flash.
- **`pathMoved` (fileops.go)** is the ONE place a path change is applied
  (rename file, rename folder, move): tabs, active folder, parked
  bookmarks, and the LSP / Copilot documents closed and re-opened — a
  bare `Tab.Path` rewrite leaves the server on the old file.
- **Extract (extract.go, internal/unpack)**: offered by NAME, lands beside
  the archive via `uniquePastePath`, one top-level entry isn't wrapped.
  Everything is written to a `.ced-extract-*` staging folder and renamed,
  so a failure leaves nothing. `..` refuses the archive; symlinks are made
  LAST and outward ones skipped + reported. `FuzzExtract` after any change
  (`-fuzzminimizetime 1x`, or it spends its time on that).
  - 7z / rar / xz: a TOOL TRANSLATES, it never extracts (tools.go): its
    stdout is a tar stream our own reader unpacks, so every guarantee above
    holds. Its failure outranks what the reader made of the broken stream.
  - A `.rar` is checked first (rar.go, N-192): bsdtar reports SUCCESS for one
    whose other parts it wasn't given (their content as zeroes) or that was cut
    off between two files. The walk reads headers only; the parts go to bsdtar
    joined, on stdin, with `rarPadding` behind them. `FuzzReadRar`.
  - Encrypted zips are decrypted in Go (locked.go), stdlib only, reading
    only; the password never leaves ced. The app asks (`openPasswordPrompt`,
    `textField.secret`) when a run comes back with ErrEncrypted / ErrPassword.
- **Trash (trash.go, internal/trash)**: beside Delete, not instead of it.
  Never confirms because it never loses: unsaved tabs are saved first, and
  a failure is reported, NEVER turned into a permanent delete.

### Overflow markers (app/overflow.go)
- `▴`/`▾` in the LAST column of a viewport's first/last row on every
  scrolling surface; reserves no column; always drawn, no toggle
  (`"scrollbar"` retired, `TestLoadRetiredScrollbarKey`).
- Color = loudest thing off-screen: caret > find > error > warn > info;
  only OFF-screen items count; read from caches, not DecorationSources.
  Bookmarks are popup-only counts with no rank.
- `overflowMarkers()` is the ONE enumerator for draw, hit-test, popup.
  Keeps the cell's background. Drawn after all surfaces render; the
  unpinned Find-all list paints via `drawOverflowMarkersOverlay`.
- Click pages that way, double-click runs to the end
  (`overflowMarkerPress`; distances counted from `off.lines`;
  `App.overflowClick` claims the second press); gated on
  `dragMode == ""`. Counts floor at zero.
- Popup is passive (`overflowTipState`, not folded into
  `hoverDwellState`), 250ms delay, reuses the tooltip helpers. Units
  follow the surface. Auto-fit does not compensate for it.

### Button labels (app/buttontip.go)
- `buttonTips()` is the ONE enumerator (draw, arm, tick all ask it);
  rects come from the click routers' own btnRect methods / stamped
  rects, never a copy. A NEW CLICKABLE BUTTON gets a row there;
  clickable status segments carry `statusSegment.tip`.
- Text = what a click does; key twin via `keyFn` resolved lazily by
  `leaderKeysFor` (code-pointer match on the leader table, one namespace
  deep) — never a literal "Esc x"; `keys` only for non-leader doors.
- Passive: never claims an event, closes on key/press/resize/
  closeAllModals; anchored to the BUTTON (motion within it keeps it).
  Re-resolved at draw (stale → not drawn). 500ms, every host.
- Silent under the ≡ menu and every modal EXCEPT the unpinned Find-all
  list and a picker's section headings (Recent folders / Recent
  locations "MRU n" / "MFU n" + ⧉: `paletteItem.tip`/`copyTip`, rects
  from `headingNameRect`/`headingCopyRect`) — so the hook runs BEFORE
  handleMouse's modal dispatch and `drawButtonTip` is the last call in draw.

### Terminal (app/terminal.go, termdiag.go, runexec.go)
- Embedded grsh REPL strip — NOT a PTY, no VT emulator. POSIX-only;
  don't add `windows` to cats-plugin.toml's `platforms` (build-tag it out
  instead).
- Tool window, bottom by default; ≡ "Dock terminal left" is a preset
  that also opens it. Keep terminal rows near the top of ≡ View
  (`TestMenuLayout_TerminalRowsAboveTheFold`).
- Focus flag, not a modal; Esc stays global. Coalescing writer (one
  `termOutputEvent` in flight). ⏹ = SIGINT then Kill; aborts the paste
  queue.
- Paste: line break = Enter; lines submitted one at a time through
  `submitTermCommand` via `term.pasteQueue`. No per-rune replay, no `; `
  joining.
- `~/.config/ced/rc.grsh` sourced synchronously (`termRcPath`).
  Tests: `fakeTermEval`; only `TestTermRealGrshIntegration` runs `echo`.
- Clickable output: parsed by `plugins.ParseDiagnostic`; must name an
  existing regular file inside rootDir; relative to the SHELL's cwd;
  cached by cwd+path; `termLocSpan` measures the raw text; list newest
  command first. Esc-~ / ≡ Nav picker twin.
- Run executable: STAGES, never submits; `cd … &&` leads the line (grsh
  has no subshell), omitted when already there; directory picker reuses
  frecency sources; execute bit re-checked live.

### Bookmarks (editor/bookmark.go, app/bookmarks.go)
- Lines are re-derived from CONTENT, never shifted by edit hooks:
  the tab snapshots `Buffer.Lines` (a COPY — MoveLines rewrites in
  place) and on EditRev movement diffs prefix/suffix; inside the region
  the bookmark's text is searched, a net deletion takes an adjacent twin
  (`TestBookmarks_DeletingOneOfTwinLinesKeepsTheSurvivor`), an in-place
  edit never hops (`TestBookmarks_TypingOnABlankLineDoesNotHop`). Don't
  add per-primitive shift hooks.
- Two homes, never both: open tab owns them; `closeTab` parks by path
  (`a.bookmarks`), `wireTab` adopts (`SetBookmarks` re-anchors by text;
  blank lines never searched).
- Painted in the line NUMBER (Accent + bold, `⚑` in the blank leading
  cell), not the mark cell — a diagnostic would hide it.
- Doors: ≡ Nav rows (Toggle / Next / Previous / Bookmarks…), editor
  right-click row (a right-click on a line NUMBER aims it at that line).
  No leader. The line-number double-click is NOT a bookmark door any
  more — it toggles the line's SELECTION (lineselect.go). Untitled tabs
  refuse. Next/Prev skip missing files; the picker labels and removes
  them. Clear all confirms.
- Labels: `Bookmark.Label` is payload, never a key (text re-anchors);
  every path that rebuilds a bookmark must carry it (remap, SetBookmarks,
  the normalize merge keeps a name). ≡ Nav "Label bookmark…" adds the
  bookmark if missing; clearing is the prompt's `[Clear name]` alt+c
  (prompts drop empty submits). Stored omitempty, 60 runes.
- Off-screen bookmarks are counted in the overflow POPUP only — never a
  marker colour (Accent means the caret).
- Persisted in `.ced/history.bytdb` (history/bookmarks.go), NOT
  state.json: table `bookmarks(path PK, marks JSON)`, ONE ROW PER FILE
  (a line is no stable key). STATE not deltas: `writeHistory` hands the
  whole set over (`SetBookmarks`) and only files whose set differs from
  the loaded/written one are upserted/deleted — unchanged files never
  written, so sibling instances keep each other's. Never-set history
  deletes nothing. Written through (`saveBookmarks` → `writeHistory`)
  and at Close; loaded regardless of the `"session"` toggle; gated by
  `history.Persists` like the rest. ≡ row carries "(not saved)". Cap
  `history.MaxBookmarks` (500) refused with a flash; text over
  `MaxBookmarkText` stored without it.

### Workspace, sessions, navigation
- **Nav history (nav.go)**: recorded centrally by openFile / switchToTab;
  `nav.suppress` during retrace; fresh navigation clears forward. LSP
  jumps record explicitly. Esc-o/O, Alt+←/→.
- **Open folder = restart** (folder.go): `nextRoot` + quit, main loops
  `New(newRoot)`; Close called explicitly. state.json (separate from
  config.json), order = recency, visit recorded at startup, tabs at
  Close, `session.Normalize` resolves symlinks. Restore checks file
  existence itself, degrades silently, uses `RestoreView`. Tabs wired by
  `wireTab`/`announceTab`. Bare `ced` opens cwd; `--last` for the last
  folder. Folder switch owes the unsaved-changes modal. Recent picker
  excludes the current root and prunes gone folders. `"session"` toggle.
- **Open file… (openfile.go)**: a TYPED path anywhere on disk, the one
  door to an outside-root file that doesn't re-root. ≡ File row (above
  Open folder) + `⌘O`; no leader. Spelling = Open folder's (absolute,
  `~/`, root-relative). Seeded with the active file's folder + `/`.
  Tab = the prompt's generic `complete` hook (`promptModal.complete`,
  note on row 5 via `completeNote`, any edit drops it): last segment
  only (the user's `~`/relative spelling survives), dotfiles only after
  a `.`, exact case wins over folded, never deletes letters. Opens via
  plain `openFile`. **No door adopts an OUTSIDE-root folder**: `openFile`
  and session restore go through `adoptFileFolder` (lexical inside, else
  EvalSymlinks both sides, answer re-spelled under the root), so an LSP
  jump into GOROOT never arms the ≡ folder verbs. Non-regular files refused (a fifo
  read blocks the loop). A refusal re-opens the prompt with the value
  and the reason; a folder gets its `/`. cats forwards ⌘O since
  `3f77564` (`CMD_TO_PANE`); whether Chrome hands it over is a hand check.
- **Recent locations (internal/history, recentlocations.go)**:
  `<repo>/.ced/history.bytdb` (gitignored on first write, loading creates
  nothing), relative paths. Written only when `history.Persists(root)`:
  inside a git work tree (walks up; .git dir or file) or `.ced/` already
  there — else memory-only (`ced ~` leaves no `~/.ced/`). Gate asked at
  write time via `historyPersistsFn` (pinned true in newTestApp). Trie with max-of-subtree bounds, best-first
  top-k (`TestIndex_SearchMatchesBruteForce`). Eviction with hysteresis.
  DB opened briefly (load on first use, write on Close), retries on lock;
  writes ADD via deltas and re-issued sequences
  (`TestWrite_TwoInstancesAdd`). A write past `compactAbove` (256KB)
  ends with a VACUUM — btypedb's own auto-compact never fires on a
  briefly-opened small file. Spacers only in the unfiltered view.
  Unwritable history (read-only checkout, chmodded `.ced/`): probed by
  `history.WriteProblem` (self-undoing, never at startup — first menu /
  palette ask), HELD, shown as "(not saved)" on ≡ Nav Recent files /
  Recent locations; those rows then stay clickable and flash the reason.
  No fallback location (it would be a new dotfile). Not a repository is
  memory-only by design and never labelled.
- **Favorites (internal/favorites, favorites.go, favmanage.go)**:
  `ced fav <name>` REVEALS in the tree, never re-roots. Relative names;
  CLI walks up (each dir asked in full), the ≡ row resolves strictly in
  the open root (`ResolveIn`). Project scope shadows globals per name.
  `Clean` at write and read; `Resolve` re-checks after symlinks.
  Unbound vs bound-but-missing are different errors. Subcommand words
  refused as names. `Tree.Reveal` expands ancestors only; `RevealPath`
  opens the target and focuses the tree. Manage favorites: project list
  with a global drill-in, each list ends with its scoped Add row; scope
  chip is a closure (`alt+s`); rename is add-first; malformed file
  refuses writes.
- **Remote open (internal/remote, remote.go)**: discovery by project root
  (longest containing root wins); `ErrNoInstance` falls back to a local
  editor, a handler refusal is an error. Sockets per process under
  `$XDG_RUNTIME_DIR/ced` (never ~/.config), short paths. Waiters released
  exactly once (`releaseRemote`: tab close, Close, toggle off). Root
  re-checked on arrival. `"remote"` on/off/unavailable.
- **Open in $EDITOR (openineditor.go)**: $VISUAL beats $EDITOR, passed to
  a shell. Tier 1 runs it in a side-by-side cats pane (relative path);
  Tier 0 stages it in the terminal (absolute path). Row names the editor;
  always shown, refusal teaches. Sits above "Run in terminal…"
  (`TestTreeContextRunRowOnlyForExecutables`).
- **Open in Finder / terminal / Shell command… (hostopen.go,
  openterminal.go, entrycmd.go)**: tree rows under "Open in $EDITOR" on
  every node (root included) + ≡ File twins on `openInEditorTarget`.
  All host exec goes through ONE seam, `hostRun` (Setsid; refused in
  newTestApp), via `hostRunAsync` — read on the main loop, only a
  PROMPT failure (`hostFailWindow`) is posted back. Env/OS via
  `hostEnv`/`hostGOOS`. Finder: file → `open -R`, folder → `open`;
  Linux `xdg-open` on the folder; no $DISPLAY/$WAYLAND_DISPLAY = a
  flashed reason. Terminal: `"terminal"` config key (hand-edited, no ≡
  row) — auto = cats → tmux (`split-window -v -c`) → ced panel;
  "cats"/"tmux" fall back to the panel WITH a flash; other values are a
  `sh -c` command line run from the folder with `{{DIR}}` expanded. A
  file means its parent folder. In the panel the cd is SUBMITTED
  (`runInTermPanel`), staged only while the panel is busy. Shell
  command: `{{DIR_ENTRY}}` (entry) / `{{DIR}}` (folder), absolute +
  `shellArg`-quoted, quoted placeholders replaced whole, none → path
  appended; runs (not stages) in ced's panel at every tier; history kind
  `entrycmd` stores the TEMPLATE. The tree popup is sized to its widest
  label (`contextMenuWidthFor`).
- **CLI (main.go)**: ONE parser — `parseArgs` runs the real `cli.App`
  into a `cliResult`. `actionDone` default. `helpText` is the help
  template (no backticks). Explicit `--version/-v/-V`; `OnUsageError`
  returns the message alone; no-op `ExitErrHandler`. A FILE argument
  roots at its repository (`fileRoot` → `repoRootFor`: nearest `.git`
  dir or file), else its parent dir spelled as typed; a file INSIDE a
  git dir (COMMIT_EDITMSG, git-rebase-todo via `ced --wait`) keeps its
  parent (N-133). A directory argument is never second-guessed;
  `--root` overrides both. The CLI open (`App.OpenFile`) selects the
  file's tree row quietly — no forced sidebar, focus or flash
  (RevealPath is the loud one).

### cats host integration (internal/cats, app/cats_glue.go)
- Tier 0 is ced in any other terminal, not a degraded mode. **No feature
  may exist only at Tier 1** (`if a.catsTier1() { … } else { … }`).
- Tier 1 = `CATS_ENV=1` + `CATS_PANE_ID` + a socket that answers ping.
  Env sniff inline, probe on a goroutine.
- Never import the cats module — hand-copied wire structs.
- Stream reconnects forever with capped backoff; ONE json.Decoder for
  ack and events; Close interrupts a blocked read.
- "Blocked" = a question the user didn't ask for (`catsAsking(phrase)`
  after opening the modal). Report on CHANGE only; `catsAfterEvent` runs
  last. Hook seq seeded from the clock. Source is `"ced"`, never
  `"cats:ced"`.

### Themes (internal/theme, app/theme.go)
- Eight core keys; the rest derived via the ordered table in palette.go
  (new keys get a derivation). Palettes are `map[string]string`; specs
  keep the sparse palette.
- `Theme.Subtle` (frame / divider ink) is FLOORED against LineHL in
  ToTheme (`subtleInk`, `minSubtleContrast` 1.12 — just under the
  faintest built-in, so only a collapsed `line` == `line-hl` moves; it
  was cool-blue's 1.00:1 invisible modal frames). Fix such things there,
  never per surface (`TestToTheme_SubtleStandsOffLineHLOnEveryBuiltin`).
- Host theme (app/catstheme.go): cats' `panel` becomes `sidebar-bg`
  only when it is DARKER than bg (else derived); folders = `fg`, never
  the accent (`catsHostTreeColors`, same fix as Darcula's palette).
- `theme.Default()` is a hardcoded literal
  (`TestBuiltin_TokyoNightMatchesDefault`).
- Switch = live restyle; the syntax grid is `Tab.Classes` (a `SynClass`
  per rune, N-129) resolved through `NewSynPalette` at PAINT time, so a
  switch never re-lexes. Markdown rows are the only color cache left —
  anything new that caches colors must join `restyleTabs`.
- User themes shadow built-ins in place; "Customize theme…" writes a
  fully expanded `-custom` file and opens it — no color-picker modal.
  Picker keeps the current theme. ≡ View rows.
- `Theme.Subtle` never inks WORDS (N-187): a control that is off takes `offInk`,
  quiet text `liftToContrast(th.Muted, bg)`.
- Text on a WASHED row is measured against the wash, not the page
  (`washedNumberInk`, N-190): a wash gives back the contrast it takes.
- When adding a color, check it against the background AND its
  neighbours — "ambient, keep it quiet" ships invisible colors.
  `conflict-incoming` is CHOSEN, not aliased (`conflictIncomingHue`): the
  first of accent-soft/warn/err/accent whose wash clears both the current
  wash and the separator grey (`TestDerive_ConflictWashesAreVisibleAndDistinct`).

### Menu (≡) and leaders
- Groups in `builtinMenuGroups`; `menuGeometry` recomputes geometry every
  call (`menuLayout` = it minus the splits); row↔screen only via
  `menuRowY` / `menuRelYAt` (pinned rows ignore the scroll),
  `menuItemIndexAt`, `menuScrollOffset`.
- Top level: File · Edit · View · Find · Nav · Code · Git · AI · Tools,
  then headerless Quit. Sub-sections nest ONE level via
  `menuGroup.parent` (children follow the parent,
  `TestBuiltinMenuGroups_ChildrenFollowParent`); Tools stays the last
  parent before Quit. `openMenuAtSection` unfolds the parent first.
- Pinned top zone (`menuPinnedRows` = 6, never scrolls): the command
  palette's SEARCH BOX (`menuItemDef.input`, `drawMenuSearchBox`: the
  palette's own field span `paletteInputSpan`, caret parked in it, never
  the hover bar) + expand/collapse-all. Typing in the menu or a click /
  Enter on the box → `openPaletteFromMenu`: the real palette drawn in the
  MENU's frame (`paletteModal.fromMenu`, height = the menu's, ≥ the usual
  10 rows), so the query lands in the box's cells. Sections
  collapse by default via `seedMenuFoldDefault` (not in tests); new
  sections follow `menuFoldDefault`. Fold state is session-only.
  Headers are selectable but not the initial highlight.
- **Splits** (`menuItemDef.splitAbove`): a flag on the first REAL row of
  a run of related rows, never a separator item (palette/tests keep
  walking actions only); `menuGeometry` gives it its own row (ignored on
  a section's first row). Drawn as an inset dotted `┄` from the label
  column, ink = Subtle lifted to `menuSplitContrast` 1.8:1
  (`menuSplitColor`; Subtle alone is a frame's ink, too faint dotted). No split for a 1-row
  run — reorder instead; ~3-row sections carry none. A split above the
  terminal rows spends the above-the-fold budget.
- **Adding a menu row means updating the pins** — a README menu-reference
  row first, then the layout counts:
  `TestMenuLayout_NoCustomActions` expects 2 top-zone rows + 220 group
  actions + 17 headers (239), 37 splits, height 282, dividers
  `[2, 5, 279]`; also the Git fold height (37 rows + 8 splits = 45) in
  `TestMenuLayout_CollapseHidesSectionRows`,
  `TestMenuLayout_WithCustomActions`, the two tall-window heights in
  `TestMenuModalRect_*`, and `TestMenuLayout_TerminalRowsAboveTheFold`.
  Adding a split moves the same pins.
- Leader namespaces (leader.go): `Esc a` (AI) and `Esc x` (plugins,
  dynamic via `subFor`/`hintFor`). One level only; sub-bindings may
  collide with top-level ones; a miss inside a live chord is swallowed
  with a flash; chord window `leaderChordFor` (2s); both entry paths go
  through `fireLeader` (`TestLeaderChord_TmuxAltPath`); the flashed hint
  must list every sub-binding. Palette is `Esc k`. Don't add a namespace
  without a real need.
- Which-key band opens on `Esc ?`; the hesitation timer only applies to
  namespace chords. Don't bring back the lone-Esc timer.

## Build / run

```sh
make run / build / build-linux / install / tidy / clean
make test          # go test ./... -race
```
No dev server — it's a TUI; use the `run-ced` skill to drive the real
binary. Behaviour that is TMUX's (Esc→Alt folding, mouse forwarding,
OSC 52 passthrough) is checked inside tmux in docker:
`.claude/skills/run-ced/tmux/checks.sh <scratch>` (N-139).

## Releases (don't break this)

A release is a hand bump and a tag on `main`:

1. Bump `internal/version/version.go` AND `cats-plugin.toml`'s top-level
   `version =` to the same `x.y.z` (`TestVersion_MatchesCatsManifest`).
2. `make test`, commit `Release ced x.y.z` on `main`.
3. `git tag -a vx.y.z -m "ced x.y.z"` and `git push origin main vx.y.z`.
   The tag starts the one CI run that includes macOS: look at it.

Pick a number past the LATEST TAG, not just `version.go`. Nothing else
ships: no publishing workflow, no GitHub Release, no binaries. The cats plugin builds
from source. The `release` branch and the GitHub Releases page (stuck at
0.2.0) are leftovers of the retired pipeline.

There is no website; README.md is the documentation. Don't restore the
old SpiceEdit `website/`.

## What NOT to add

- `Ctrl+` editor shortcuts.
- A config file / dotfile beyond the existing `~/.config/ced/` files
  (config.json, mcp.json, state.json, favorites.json, dictionary.txt,
  themes/, skills/, plugins/, chats/, recover/, rc.grsh) and `<repo>/.ced/`
  (format.json, dictionary.txt, history.bytdb). Each exists because it
  holds something ced cannot know for you.
- A HOST plugin system (Go .so plugins, embedded interpreter, stable
  editor API). Plugins stay "a command line plus where its stdout goes".
- CGO dependencies. Tree-sitter (Chroma is intentional).
- A Homebrew formula or tap.
- A PTY / VT emulator in the terminal panel.
