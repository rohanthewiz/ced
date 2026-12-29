# ced — next list

The living list of open follow-ups. Sessions edit this file IN PLACE
(`/sess-save`, `/next-list`); nothing is copied forward from one session
doc to the next. A session doc's `## Next` records only what that session
changed here, as `Closed: … Raised: …`.

Seeded 2026-09-21 by `/next-list seed` from the last 15 session docs
(`2026-0828-1713-chat-archive` … `2026-0921-0801-lsp-diagnostic-messages`)
plus the LSP work done in the seeding session itself
(`2026-0921-0906-lsp-experience`).

## Conventions

- **IDs are permanent and never reused.** `N-001`… Refer to items by ID.
- **`raised`** is the stem of the session doc the item FIRST appeared in,
  even when that is older than any window a rebuild looked through.
- **Age is computed, never stored**: the number of session docs since
  `raised`.
- **Value** is the payoff of doing it, not the effort:
  - `high` — something is being worked around today, or a second
    independent consumer has arrived
  - `medium` — it blocks one named thing, or it is a visible defect nobody
    has to route around yet
  - `low` — a gap nobody has bumped into, or contingent on something that
    does not exist
- **Open** is what we intend to pick up next. **Roadmap** is wanted but not
  soon — parked, not declined. **Non-goals** is what we are likely never to
  do, kept so it stays visibly declined.
- **Validate** sits directly below Open: items whose remaining work is purely
  testing (a hand check in a real terminal or app, a run on real data or
  hardware, or a test to write or repair), with no product change planned. A
  check that finds a defect raises it as a new Open item; an Open item whose
  fix has landed but is unchecked moves to Validate.
- **Nothing leaves Open, Validate or Roadmap without a line in another
  section.** Done → Closed. Declined → Non-goals. Merged → Closed as
  `merged into N-xxx`. Moving among Open, Validate and Roadmap is fine.
- Open, Validate and Roadmap stay in **ID order**. Never renumber, never delete.

**Next ID: N-188**

## Open

- **N-171** · raised `2026-1226-1839-finder-file-ops-move-extract-trash` · value low
  **A move can't be undone or dragged.** Finder has ⌘Z for a move, and
  dragging a row onto a folder. Undo would be one slot holding the last
  run's source and destination pairs. A drag needs a guard against
  accidental drops over a slow SSH link. Do either when it is missed.

- **N-172** · raised `2026-1226-1839-finder-file-ops-move-extract-trash` · value low
  **Extract doesn't read `.7z`, `.rar`, `.xz` or password-protected zips.**
  The standard library has none of them, and a dependency per format is a
  poor trade. macOS's `bsdtar` reads several; shelling out to it would lose
  the staging and `os.Root` guarantees unless its output is staged as well.

- **N-176** · raised `2026-1228-1316-n170-n174-bulk-delete-wide-characters` · value low
  **Combining marks and joined emoji still take a cell per rune.** A mark
  typed as its own code point, or 👨‍👩‍👧, is drawn as its parts with blanks
  between them, because ced draws one rune per cell (`cells.RuneWidth` never
  answers 0 for text). Also, Chinese and Japanese prose in the preview wraps
  at spaces or hard at the edge, not between any two characters as those
  scripts allow. Do it when someone writes such text in ced.

- **N-182** · raised `2026-1229-1556-ced-ui-beyond-fullscreen` · value medium
  **Two editor views in one ced.** "Open in split" starts a second ced in a
  cats pane, so the two have separate undo and don't see each other's unsaved
  text, and outside cats there is no split at all. Wanted: two views on the
  tab list, including two places in one buffer. **Planned** 2026-12-29 in
  `ai_docs/editor-views-plan.md`: the text moves to a `Doc` embedded in
  `Tab`, which then is a view, so the 250 uses of `activeTabPtr` go on
  meaning "the focused one"; the other view's caret is re-derived from
  content like a bookmark. Seven steps, the first with nothing to see.
  **For the user,** before step 3: one tab strip over both panes, or one
  each (plan: one)? Side by side only (plan: yes)? The name beside cats'
  "Open in split →" (plan: "Split editor right")? Step 4 of the UI plan.

- **N-183** · raised `2026-1229-1556-ced-ui-beyond-fullscreen` · value low
  **Sharp images, by the kitty graphics protocol.** Half of what was raised
  is there: an image file has always opened in a tab, drawn in half-blocks
  (`editor/image.go`), and since 2026-12-29 `▣ alt` in a preview is a link to
  that tab. Half-blocks give one pixel a column, so a photo can be told from
  a chart and a screenshot can't be read, which is also why the preview
  doesn't draw images in the page. The protocol would fix both; unicode
  placeholders tie an image to cells, so tcell goes on owning the screen, and
  half-blocks stay the fallback. kitty, Ghostty and WezTerm have it; cats
  would need cats N-109, not built. **For the user:** is it worth building
  before cats can show it, that is, do you run ced in one of those three?
  Step 5 of the UI plan.

- **N-185** · raised `2026-1229-1640-n169-n180-n181-copy-dates-underlines-focus-mode` · value low
  **Focus mode asks cats for the whole window.** ced's own half is done
  (N-181); inside cats the sidebar, cats' tab bar and the pane header stay.
  Needs a host command that hides them for a pane that asks, which is cats
  N-108 and isn't built. Then: ask on entering, give it back on leaving, on
  quitting, and when the pane loses its place (`enterFocusMode` /
  `leaveFocusMode`, `catsTier1()`).

## Validate

Items whose remaining work is purely testing: hand checks in a real terminal
or app, runs on real data or hardware, and tests to write or repair. No
product change is planned unless a check finds a defect, which is then raised
as a new Open item. Split out of Open on 2026-10-07; each item kept its ID
and `raised`.

- **N-010** · raised `2026-0921-0801-lsp-diagnostic-messages` · value low
  Try the diagnostic pointer tooltip in a REAL terminal (plain tmux, cats,
  macOS Terminal.app): do motion events reach it, does 250ms feel right.
  `run-ced` CAN send motion (SGR button 35, `{esc}[<35{semi}X{semi}YM`)
  and the tooltip opens on the underline in the real binary
  (2026-09-30); what stays is a person's hand check. Value lowered from
  medium: the caret-line note (`diagnote.go`) now answers in a terminal
  with no motion at all, so the tooltip is no longer the only mouse door.

- **N-013** · raised `2026-0921-0906-lsp-experience` · value medium
  **Most non-Go language servers have never been run.** clangd WAS, on
  2026-09-21 through the real binary (`run-ced`, a three-file C project):
  diagnostics, go to definition (into the header), hover, completion and
  inlay notes (`» n: 3 · by: 4`, on by default) all work. Still
  registered from documentation only: typescript-language-server,
  rust-analyzer, pyright/basedpyright/pylsp and zls — none RUNS on the
  dev machine. (2026-10-08: `~/.cargo/bin/rust-analyzer` exists but is
  rustup's proxy with the component missing — it exits "Unknown binary
  'rust-analyzer' in official toolchain". `rustup component add
  rust-analyzer` would make it the cheapest server to check next. Until
  then ced's look-up finds it and the server dies on start, which should
  degrade silently; worth confirming on the way.) 2026-10-11
  (`2026-1011-2210-validate-n059-n056-n060-n061-n013-real-binary`): the proxy is GONE from the dev machine (no
  `~/.cargo/bin/rust-analyzer`; `rust-analyzer` not on PATH), so the
  dying-server case was run with a stand-in on PATH that prints rustup's
  "Unknown binary" error and exits 1: opening a .rs file in the real
  binary shows no modal, no flash, nothing in the status bar; ≡ Code
  offers "Restart language server (rust-analyzer)" as the retry; `Esc d`
  does nothing at all (menuGoToDefinition returns early on
  `!hasLSPActions()` — the same as with no server, by the
  silent-degradation rule). 2026-10-28 (`2026-1028-1614-n016-python-inlay-hints-premise`):
  pyright 1.1.414, basedpyright 1.40.2, pylsp 1.15.0 and
  typescript-language-server 5.3.0 (npm/uv installs in a scratch dir)
  RAN, through a protocol probe and in the real binary. basedpyright in
  ced: inlay notes (`» x: LiteralString · name="hi" · times=3`) and
  diagnostics. pyright and pylsp have no inlay hints at all. TypeScript
  over TS 5.9 in ced: diagnostics (`✗ Type 'string' is not assignable…`)
  and inlay notes. The `initOptions.preferences` doubt is settled: they
  ARE the route (5 hints with, 0 without; no didChangeConfiguration
  needed). Over TypeScript 7 it is dead (N-101). The rustup stub is BACK
  at `~/.cargo/bin/rust-analyzer`, still without the component, so
  rust-analyzer and zls remain unrun. 2026-11-30
  (`2026-1130-1319-n103-basedpyright-first-rootpath`): pyright and
  basedpyright had been running ROOTLESS in ced all along. They read
  only `rootPath` / `workspaceFolders`, ced sent only `rootUri`, so no
  `pyrightconfig.json` was read and a root-package import was a false
  "could not be resolved". Fixed under N-103.

- **N-026** · raised `2026-0921-0932-next-list-run` · value low
  cats-side: `"KeyA"` is now in `CMD_TO_PANE` (cats `bd18905`,
  `cmd/catway/web/js/20-keys.js`; the cost to a shell was checked first
  and is nil: a legacy pane fails the kitty gate). What's left is a HAND
  CHECK that ⌘A actually reaches a ced pane in Chrome and in the cats mac
  app, the lesson ⌘E taught (`ed4962c`; Chrome resolved its ⌘E as a menu
  item and never dispatched it). Both are expected to deliver it; close
  on confirmation.

- **N-038** · raised `2026-0930-2002-tab-menu-file-verbs` · value low
  Tab menu "Move to split →" / "Copy to split →" have only run against
  the test's fake control socket (`withCtlSpy`). The real binary drew the
  rows inside cats, but no hand check has clicked one and watched the
  pane appear and the tab close. Also open: whether a `↓` pair is
  wanted. It was left out to keep the menu at 15 rows (≡ Cats still has
  "Open in split ↓").

- **N-040** · raised `2026-0930-2025-tab-groups` · value low
  Tab groups have never been checked by hand in a real terminal. The
  run-ced emulator draws no underlines, so the member underline (plain,
  `tabbar.go`) has only been seen in tests. Look at it in tmux, cats and
  macOS Terminal.app, and check that the chip reads well on a light
  theme (`tabGroupChipFG` picks BG or Text by contrast).

- **N-047** · raised `2026-1003-2042-cherry-pick-and-conflicts-ui` · value low
  The conflict UI has only been driven through `run-ced`'s emulator. Hand
  check in tmux, cats and macOS Terminal.app: the side washes' contrast
  (light themes especially), a real mouse click on the `<<<<<<<` lens,
  and the cats "blocked" badge firing on a stop (`conflictPanel.unseen`).
  Since `2026-1017-2208-conflict-side-names` also: the side names
  (conflictsides.go) on a real `git rebase` stop — "yours" on the lower
  side, the `=======` label's ▲/▼ colours readable on the grey wash
  (pinned at 4.5:1 in tests; drawn correctly by the run-ced PTY capture
  on a real rebase stop, but never seen in tmux, cats or Terminal.app),
  and a conflicted `stash pop` keeping the plain current / incoming words.

- **N-057** · raised `2026-1008-1724-tree-open-finder-terminal-shell-cmd` · value low
  The new tree rows' host branches have only run behind the `hostRun`
  seam. Hand check: "Open in Finder" really reveals a file (`open -R`)
  and opens a folder; "Open in terminal" with `"terminal": "tmux"` (or
  auto) inside real tmux splits a pane in the folder (no tmux on the dev
  machine); a custom command (`open -a Ghostty {{DIR}}`) opens there.
  The cats branch and ced's panel branch DID run in the real binary.

- **N-065** · raised `2026-1014-1518-host-theme-tree-colors` · value low
  The host theme's tree corrections (`catsHostTreeColors`: a panel lighter
  than bg is dropped for the derived darker sidebar, folders = fg) have
  only run in tests. run-ced has no cats host, so the synthesized theme
  never appears there. Hand check inside cats on cats-green and one theme
  that keeps its panel (Tokyo Night): does the darker tree/tab strip sit
  well against cats' own sidebar, and do the folder/file tiers read.
  Since `2026-1028-1801-tab-bar-red-tint` the tab strip is no longer the
  tree's surface: it wears `tabbar-bg` (sidebar-bg + 8% err), derived
  from the host's panel and err too. Check that red cast as well.

- **N-066** · raised `2026-1015-1640-tree-recent-folders-star` · value low
  The tree's recent-folders star has only been seen through run-ced's
  emulator, which doesn't measure glyph width. It went `★` (muted, too
  faint) → emoji `⭐` (two cells, too big) → `★` bold gold (a little
  small) → `⭑` (U+2B51, NEUTRAL width) bold gold, one cell. Size seen
  and approved in cats on 2026-10-16. In SF Mono's fallback ⭑ is a few
  pixels wider than its cell. Still to hand check in macOS Terminal.app,
  tmux and cats: the overhang doesn't clip or smear into the splitter
  when a narrow panel pins it to the last column, and a real click on it
  opens Recent folders.

- **N-067** · raised `2026-1016-1651-postgres-sql-formatting` · value low
  PostgreSQL formatting's external rung has only run with stubbed
  binaries. 2026-11-04 (`2026-1104-1610-n067-sql-formatter-real-run`):
  **sql-formatter 15.9.0 and the in-process rung are checked.**
  sql-formatter (npm, scratchpad) takes ced's argv as built: `--fix -c
  '<inline JSON>'` rewrites in place and keeps lower case with tabs
  (`useTabs`) or 4 spaces (`tabWidth`); a root `.sql-formatter.json`
  handed over with `-c <path>` wins (upper case, 3 spaces, on a
  lower-case file). Through the real binary (run-ced, sql-formatter on
  PATH, ≡ File "Format file" via the palette) a lower-case 4-space file
  came back clause-per-line, lower case, 4 spaces, on disk and in the
  tab. With nothing on PATH the in-process rung formatted the same way,
  and ONE `Esc u` put the original line back. **Still unchecked:
  pg_format** — fetching pgFormatter's release tarball was refused by
  the session's auto-mode check, so it needs installing by hand
  (`brew install pgformatter`), then: ≡ File → Format file on a tab- and
  a four-space-indented lower-case .sql file (argv `pg_format -i --tabs
  | --spaces N --keyword-case 1|2`), and a root `.pg_format` (`-c`)
  winning.

- **N-070** · raised `2026-1016-1849-tree-star-find-files-quit-button` · value low
  The ✕ quit button left of ≡ (quitbutton.go) has only run in tests and
  run-ced's emulator. Hand check in cats and tmux: a real click on any
  of its three cells opens "Close the editor?" (dirty tabs → Save /
  Discard / Cancel), the red ✕ reads as distinct from the tree header's
  muted ✕ a few cells left, and the ≡ beside it still opens the menu.
  Since `2026-1018-2005-quit-button-tweaks-0.6.1` (ced 0.6.1) the ✕ is a
  DESATURATED red and the clean-tabs confirm opens on Yes: also check the
  dusty red still reads as "close the editor" (not as muted chrome) in a
  couple of themes, and that click + Enter quits.
  2026-11-17 (`2026-1117-2326-n139-n151-tmux-harness-clipboard`, N-139 harness, tmux 3.5a): a scripted click on
  ✕ through tmux's mouse forwarding opens "Close the editor?", and a click
  on ≡ opens the menu — PASS. Still by hand: the dusty red by eye, cats,
  click + Enter quitting.

- **N-071** · raised `2026-1016-2111-recent-folders-local-and-workspace-routing` · value medium
  Recent folders' Tier-1 routing (catsworkspace.go) has only run against
  the control-socket spy. Hand check in a real cats, rebuilt with the
  `workspace.list` `cwd` field (cats 2026-10-16): clicking a project in
  the tree's ⭑ (1) with a ced open on it in another workspace brings
  that workspace, tab and pane into view; (2) with only shells in its
  workspace opens a new ced tab THERE and follows it; (3) with its
  workspace asleep, or none, opens the tab in the current workspace.
  Also with an OLDER cats (no `cwd`): the pane-evidence fallback still
  finds the workspace. And the `./` local half at the bottom reveals,
  never re-roots.

- **N-073** · raised `2026-1017-2044-button-hover-labels` · value medium
  Button hover labels have run in unit tests and in the run-ced PTY
  driver (✕ label drawn over a bare PTY), never through a multiplexer.
  Hand check in plain tmux (`mouse on`), cats, and macOS Terminal + tmux:
  resting on ✕ / ≡ / a tab's × / status ⧉ / a panel ⟳ shows the label
  after ~½s, moving across a multi-cell button (`Actions ▾`) doesn't
  flicker, a click or key dismisses it without being eaten, and the
  unpinned Find-all list's ⟳ ◇ ◨ labels draw ABOVE the list. Where no
  motion is reported, nothing appears and nothing breaks.
  2026-11-17 (`2026-1117-2326-n139-n151-tmux-harness-clipboard`, N-139 harness, plain tmux 3.5a `mouse on`): a
  motion report resting on ≡ shows "Action menu" after the dwell — PASS.
  Still by hand: the other buttons, flicker across `Actions ▾`, the
  Find-all list's labels, cats and macOS Terminal + tmux.

- **N-078** · raised `2026-1020-1857-push-receipt-pr-link` · value medium
  The push receipt rework (ced 0.6.5) has run only in unit tests on a
  simulated screen. Hand check a REAL first push of a new branch to
  GitHub from the Push dialog, in tmux and in cats: the whole output is
  shown, the `pull/new/<branch>` URL sits on one row (terminal
  Cmd/Shift-click opens it), `[ Copy link ]` lands it on the Mac
  clipboard over SSH (OSC 52 through tmux), `[ Open link ]` opens the
  browser locally, the box stays until a key or click (no timer since
  2026-12-17), and ≡ Git "Show last push output" brings it back. Also
  try ≡ Git "New branch…" (bad name → git's refusal modal; dirty tree →
  the "changes come along" hint).
  2026-11-17 (`2026-1117-2326-n139-n151-tmux-harness-clipboard`, N-139 harness): OSC 52 through tmux reaches the
  outer terminal ONLY with `allow-passthrough on`; an untouched tmux 3.5a
  drops it — raised as N-151 ([ Copy link ] uses the same path).
  2026-11-17: N-151 fixed that — an untouched tmux now passes too
  (`tmux load-buffer -w`); `checks.sh` 9/9.

- **N-079** · raised `2026-1021-2049-editor-context-rows-change-view` · value low
  The change view (hunkview.go) ran in the real binary through run-ced
  (≡ Git "Show change at caret…" drew the diff + original; `{esc}r` as
  alt+r reverted the buffer, the bar went, disk untouched). Hand check in
  tmux and cats: a real click INSIDE the change-bar popup opens it (the
  popup's "click: revert…" hint reads), alt+r arrives through tmux's Esc
  folding, the editor right-click rows added the same session (Show
  change…, Blame this line…, Git status…, New branch…, Toggle line
  comment, Summarize selection…, Send selection to GoNotes…) appear
  where expected, and a removal revert after a save lands in place.

- **N-082** · raised `2026-1021-2124-regex-find` · value low
  Regex find ran only under the simulation screen. Hand check in tmux
  and cats: the bar's `.*` button draws right of `|W|` and toggles on a
  click, alt+r in the bar arrives through tmux's Esc folding (and does
  not fire the `Esc r` leader), a half-typed `(foo` shows "regex:
  missing closing )" in red, `$1` replace (bar Replace / All and the
  list's "Replace in N") expands, and the `[regex: off]` chip on the
  find prompts flips with a click and alt+r.
  2026-11-17 (`2026-1117-2326-n139-n151-tmux-harness-clipboard`, N-139 harness, tmux 3.5a): "Esc r" sent as one
  write reaches the find bar as Alt+r through tmux's Esc folding and
  toggles regex (not Redo): `(fmt` then shows "regex: missing closing )"
  — PASS. 2026-12-25 (`2026-1225-2349-plugin-recipes-confirm-wrap`, run-ced's PTY, no tmux): `$1` replace
  expands from the bar's All and from the list's "Replace in N" — PASS.
  Still by hand: the `.*` click and the prompt chip's click.

- **N-084** · raised `2026-1022-1932-diff-views-split-ws-steppers` · value low
  The diff views (diffview.go) ran in the real binary through run-ced
  only via the command palette (git panel side by side, ws hiding a
  re-indent, "Change 1 of 2", the compare panel's `[↺]`). Hand check in
  tmux and cats: CLICKS on the header toolbar (▲ ▼ split ws) in the
  compare panel, git panel and git log, their hover labels, the toolbar
  shedding on a narrow header, a compare `[↺]` click reverting the
  buffer, the git walk's `]`/`[`, the cherry-pick preview's
  alt+n/p/v and the change view's alt+p/n/s through tmux's Esc folding,
  and the change view's ◂ Prev / Next ▸ / Side by side buttons.

- **N-086** · raised `2026-1023-1213-gitlog-detail-select-copy` · value medium
  Git log detail drag-select (diffselect.go) ran in the real binary only
  through run-ced's PTY (scripted SGR press/motion/release → "4 lines
  copied", highlight painted). Hand check in tmux and cats: the drag
  highlights live, the release lands on the SYSTEM clipboard via OSC 52
  through tmux passthrough (paste it outside ced), split mode stays on
  the pressed side, dragging onto a clipped row's … takes the line's
  tail, and Esc / a click elsewhere drops the highlight. Since
  `2026-1104-1610-n067-sql-formatter-real-run` (N-087) the compare panel,
  the git panel's diff and the cherry-pick preview select the same way
  (run-ced PTY: a scripted drag across the git panel diff flashed "3
  lines copied"): check those three too, and that the git panel's hunk
  chips and the compare `[↺]` still answer a real click.
  2026-11-17 (`2026-1117-2326-n139-n151-tmux-harness-clipboard`, N-139 harness, tmux 3.5a): a copy's OSC 52 (Copy
  reference, `/work/main.go:1`) reaches the terminal OUTSIDE tmux with the
  recommended config (allow-passthrough on) — PASS — and NOTHING reaches
  it under an untouched tmux, whose default drops the passthrough DCS
  ced sends: FAIL, raised as N-151. Drag-select itself not scripted.
  2026-11-17: N-151 fixed that — an untouched tmux now passes too
  (`tmux load-buffer -w`); `checks.sh` 9/9.

- **N-088** · raised `2026-1025-2017-cmd-up-down-l-g-chords` · value medium
  ⌘↑ / ⌘↓ (top / end of file, ⌘⇧ selecting; the markdown preview's top /
  bottom), ⌘L (Go to line, moved from ⌘G) and ⌘G (git panel toggle) ran
  only under the simulation screen. cats `9409f6c` added ArrowUp,
  ArrowDown and KeyL to `CMD_TO_PANE`; the user first saw ⌘↑ do nothing
  in cats before that change. Hand check after `make macapp` and a
  relaunch, in the cats MAC APP and in CHROME: all four chords reach a
  ced pane, ⌘⇧↑ selects, and a shell pane still gets the browser's ⌘L.
  ⌘L in Chrome is the doubtful one: Open Location is a menu item, and
  Chrome may resolve it natively the way it does ⌘E (`ed4962c`). If it
  does, note it in metakeys.go / 20-keys.js like ⌘E; Esc j stays the way
  in.

- **N-090** · raised `2026-1025-2232-find-all-esc-revert-and-seam` · value medium
  Find-all: Esc after a row CLICK keeps the row, `↺ revert loc` (title,
  key `r`) returns to the origin tab and view, and the right dock's new
  ┃ seam resizes the column. Verified by simulation tests and run-ced's
  PTY (a scripted SGR press/motion/release on the seam widened the list
  by 20 and it stayed open). Hand check in tmux and in cats with a real
  mouse: click a row then Esc stays there and the hint reads "esc stay";
  arrows then Esc still restores; ↺ from Find in project after a click
  goes back to the starting tab; the seam's grip is visible against the
  theme, the drag tracks from where it was seized, and a pinned panel's
  seam drags too.
  2026-11-17 (`2026-1117-2326-n139-n151-tmux-harness-clipboard`, N-139 harness, tmux 3.5a): press / drag / release
  through tmux's mouse forwarding moves a seam (the tree's, 30 → ≥40) —
  PASS for drag forwarding; the Find-all seam and the click-then-Esc
  behaviour are still by hand.

- **N-094** · raised `2026-1026-1159-find-all-live-prompt` · value medium
  Live Find-all prompt (findalllive.go): seen in run-ced's PTY (the hit
  centered above the bottom-anchored box, "1 of 1 · enter lists them").
  Hand check in tmux and cats: typing feels immediate on a large file
  (it re-scans per keystroke like the find bar), a paste into the prompt
  lands sensibly, Alt+c/w/r re-ask, Esc puts the view and the find bar's
  old tint back, and the box sits right on a short window. Since
  `2026-1026-1447-find-all-no-caret-seed-clear-button` the prompt opens
  BLANK on an unselected caret word (find bar's text only) and the find
  prompts carry a `×` / Alt+x clear (seen in run-ced's PTY: × drawn left
  of ▾, Alt+x empties it). Also check: a real click on the ×, and Alt+x
  arriving through tmux's Esc folding without firing the `Esc x`
  plugins leader. Since `2026-1026-1545-find-click-to-line-esc-back`: a click on a line of code
  outside the unpinned list or the live prompt closes it and lands the
  caret there (seen in run-ced's PTY: list → Ln 39, prompt → Ln 14 with
  the view kept), and the find bar's Esc goes back to where it opened
  (an editor click while it is up makes Esc stay). Hand check in tmux
  and cats: the click lands on the line under the pointer in both docks,
  and the bar's Esc / click-then-Esc feel right in daily use.
  2026-11-17 (`2026-1117-2326-n139-n151-tmux-harness-clipboard`, N-139 harness, tmux 3.5a): Alt+x through tmux's
  Esc folding empties the Find-all prompt's field and does not arm the
  Esc-x plugin leader — PASS. Still by hand: a real click on the ×,
  feel on a large file, cats.

- **N-096** · raised `2026-1027-1312-ai-draft-queued-claim` · value medium
  **First-use ✦ drafts with a real agent.** Fixed in `2026-1027-1312-ai-draft-queued-claim`: the commit
  prompt's ✦ AI and the GoNotes ✦ title asks now claim their answer when
  they queue behind the agent's start, so the FIRST press after launch
  reopens the prompt pre-filled instead of leaving the answer only in the
  chat transcript. Pinned by
  `TestHandleGitCommitDiff_QueuedBehindStartReopensPrompt` and
  `TestNoteSuggestTitle_QueuedBehindStartReopensPrompt` (fake connection).
  Unseen in the real binary: this machine's configured agent
  (`"chatagent": "claude"`) has no `claude-code-acp` on PATH, so ✦ only
  flashes the install hint here. Check with an installed agent: launch
  ced, press ✦ in the commit prompt before the chat has ever started,
  and confirm the prompt comes back with the draft; same for GoNotes.

- **N-100** · raised `2026-1028-1242-open-file-anywhere-cmd-o` · value low
  **⌘O / Open file… by hand.** The ≡ row, the prompt and Tab completion
  were seen in run-ced's PTY (Tab listed the root, descended
  `internal/` → `editor/`, listed `buffer.go  buffer_test.go`; `~/.zsh`
  Tab + Enter opened `.zshrc`). The ⌘O chord itself ran only under the
  simulation screen (`TestMetaAccelOpensFileByPath`). Check in a real
  kitty / Ghostty / WezTerm that ⌘O opens the prompt and that Tab works
  through tmux. N-098 landed (cats `3f77564`, KeyO in `CMD_TO_PANE`,
  ⌘O in the help row): check the cats mac app (after `make macapp` and a
  relaunch) and Chrome too. Chrome's own File > Open is the doubtful
  one; if Chrome keeps the chord, give ⌘O the help row's `†` and note it
  in metakeys.go / 20-keys.js as ⌘E is.

- **N-104** · raised `2026-1028-1801-tab-bar-red-tint` · value low
  **The red-tinted tab strip by eye.** `tabbar-bg` (sidebar-bg + 8% err)
  was seen only through run-ced's PTY capture on Darcula (`#352929`), and
  on the other themes only as numbers in tests. Look at it in a real
  terminal on a dark theme and on both light themes, where it comes out
  pinkish beige (`#edd9c8` solarized-light, `#efe5e7` corporate): does it
  read as a tint rather than a stain, and does the active tab still lift
  out of the strip? If it is wrong, the knob is `tabBarTint` in
  theme/palette.go.

- **N-105** · raised `2026-1030-1649-markdown-preview-contrast` · value low
  **The lifted markdown preview colours by eye.** Body text is now lifted
  to 9:1 and the other text roles to 7:1 (`mdBodyContrast`, `mdInkContrast`
  → `inkFloor`), and prose takes no syntax hue: inline code is the slab's
  neutral ink, headings / rules / bullets the one accent
  (`2026-1108-2028-markdown-preview-contrast`). Fenced syntax colours get
  back what the code slab took (`slabInk`). Seen only through run-ced's
  PTY capture on Darcula (inline code `#cbd4dd`, 7.24:1) and a seeded
  Cats green palette, and as numbers for the other built-ins. Look at a
  real document in a real terminal on Darcula, Cats green, a Solarized
  and a light theme: does inline code still read as code with only the
  slab marking it, do h2 and h3 stay distinct with one accent, is
  Solarized's lifted body text acceptable, and do fenced comments stay
  quieter than the code? The two constants, then lift step granularity
  (tenths, up to one step of overshoot), are the knobs if a colour lands
  too pale.

- **N-106** · raised `2026-1031-0200-menu-search-box-splitters` · value low
  **The ≡ menu's search box and splits by eye.** Seen only through
  run-ced's PTY capture (Tokyo Night and the cats host theme). In a real
  terminal, inside tmux and in cats, check three things. First, the
  terminal caret really shows in the box while the menu is up (`drawMenu`
  ends with `ShowCursor` now, not `HideCursor`). Second, the field reads
  as a box: its fill (BG) stands off the menu (LineHL) by only 1.06:1 on
  Tokyo Night, the same as the palette's input always has. Third, typing
  turns the menu into the palette without a visible jump. Also look at
  the dotted splits on both light themes. If the box is too faint, the
  fill is in `drawMenuSearchBox`; if the splits are too loud or too
  faint, the knob is `menuSplitContrast`.

- **N-137** · raised `2026-1110-1630-reliability-performance-usability-audit` · value low
  **CI's macOS job never gets a runner.** Pushes to `main` start CI since
  2026-12-29 (the owner enabled workflows for the fork), and Linux passes,
  last in run 52633700066. The macos-latest job has never run in five tries:
  after 15 minutes GitHub gives up ("not acquired by Runner of type hosted").
  It isn't the image: a throwaway branch asked for macos-15 and
  macos-15-intel and got the same, and macos-14 is no longer offered. Nothing
  in the repo causes it, and the dev Mac runs the same suite. Until it works,
  every push ends in a red mark after 15 minutes. **For the user:** take
  macOS out of the matrix in `test.yml` (recommended: the mark then means
  something), or keep waiting for GitHub?

- **N-141** · raised `2026-1110-1909-n127-git-status-off-loop` · value low
  **Focus pacing in a real cats.** The tick slows to 30s after CSI O and
  refreshes on CSI I (tickpace.go). 2026-12-28: checked in real tmux by the
  harness (`tmux/checks.sh`, `focus.sh`): with the next pane focused a new
  file shows after 11–32s, on coming back at once, and without
  `focus-events` within the 10s tick. Left: the same in cats, which forwards
  focus per pane, with ced beside a working agent.

- **N-145** · raised `2026-1116-1247-struct-tag-spellcheck` · value low
  **Struct-tag spelling marks in a real terminal.** run-ced's emulator
  records colour but not the underline attribute, so only the gold ink
  was seen. Check in tmux and cats: the underline draws under a
  misspelled tag word; it reads on gruvbox-dark and super-warm, where
  DiagWarning sits close to the string colour (#fabd2f vs #b8bb26,
  #ffcf6b vs #b6c25e, ~1.2–1.3:1 — the underline carries it); and the
  right-click row arrives through tmux (Button2) — the ≡ Code row is the
  twin if not.
  2026-11-30 (`2026-1130-1246-n145-tmux-underline-spelling`, N-139 harness, tmux 3.5a): run-ced's emulator now records
  underline (SGR 4 / `4:n` / 24, 58 / 59, `:` sub-parameters) and lists
  it with `-underlines`. A misspelled tag word reaches tmux's OUTER
  terminal underlined in DiagWarning ink, with the recommended AND an
  untouched tmux.conf; a right-click (Button2) on it arrives and the
  editor menu leads with `Fix spelling of "Nmae"…` — PASS, `checks.sh`
  17/17. This tmux has no RGB feature, so it sends 256 colours: gold vs
  string goes from 1.22 → 1.27:1 (gruvbox-dark) and 1.32 → 1.66:1
  (super-warm). The underline still carries the mark either way. cats,
  from its source (`catway/web/js/18-render.js`): SGR 4 paints a 1px line
  under each glyph in the glyph's own ink. Still by hand: cats, and the
  gold-in-green by eye in both themes.

- **N-154** · raised `2026-1207-1742-diff-editing` · value low
  **Editing in a diff pane, by hand in tmux and cats.** Seen only through
  run-ced's PTY (compare: click a `+` line, type, `[↺]`, ` edit ` lit;
  git panel: whole file vs HEAD, leave → flushed, hunks back near the
  caret). Check in a real tmux and in cats: the terminal caret shows in
  the pane (not left in the editor) and blinks there; a drag selects in
  the pane; Shift+wheel / a sideways swipe scrolls it; `Esc s` saves and
  `Esc u` undoes while editing; ⌘ chords reach the tab. Also by eye: the
  `[↺]` lane and the `✎` header on a light theme.

- **N-159** · raised `2026-1222-1503-markdown-preview-links` · value low
  Hand check of preview links in a real terminal: an `https://` link
  really opening the browser (only the argv is tested), the copy fallback
  over SSH to a Linux box with no desktop, and whether losing
  double-click-to-edit ON a link annoys. File links, Go back and the hover
  label were seen in the real binary.

- **N-160** · raised `2026-1223-1436-markdown-link-keys` · value low
  Hand check of the preview's link keys in cats: `Tab`, `Shift-Tab` and
  `Enter` reach ced and pick / follow, and `Esc o` comes back with the link
  still picked. 2026-12-28: all four pass in real tmux (`tmux/checks.sh`),
  and the reversed link reads well on both light themes.

- **N-165** · raised `2026-1225-2349-plugin-recipes-confirm-wrap` · value low
  Hand check of plugin recipes in cats: `Esc x <key>`, `y`, a real click on
  `[ Apply to N ]` and on a row's `✕`, the list docked right and pinned, `⟳`.
  2026-12-28: all of these pass in real tmux (`tmux/checks.sh`). Over a copy
  of duckdb (3,512 files, 7,432 matching lines) the scan takes 0.3s and the
  question 0.1s; applying took 21s, now 1.6s (N-177). `⟳` keeps the pin
  since N-178.

- **N-168** · raised `2026-1226-0107-book-mode-find-nav-boxes` · value low
  Hand check of book mode in cats: `← →`, Space and PgUp at a page's ends,
  clicks on the contents panel, the footer, a box's title and a Find in book
  row, `Esc f` then `Esc`, ↺ and a pinned list, the place kept after a
  restart. 2026-12-28: all of these pass in real tmux (`tmux/checks.sh`),
  and the box colours read well on both light themes.

- **N-173** · raised `2026-1226-1839-finder-file-ops-move-extract-trash` · value low
  Hand check of Move, Extract and Trash. Seen in the real binary on macOS:
  a cross-disk move, a trashed file landing in its own disk's Trash, and the
  Extract row and picker. Not seen: **Put Back** in Finder on something ced
  trashed (the README promises it), Restore from a Linux desktop's file
  manager, the `~/.Trash` fallback on a macOS older than 15 (tested only
  against a temp folder; the OS may refuse a terminal without Full Disk
  Access), **Move here** and the taken-name question by mouse, and a large
  folder moved to a slow USB stick or network share.

- **N-179** · raised `2026-1229-1556-ced-ui-beyond-fullscreen` · value medium
  A frame sends only the cells that changed (`framescreen.go`): drawing goes to
  a back buffer, because tcell sent every non-blank cell again after each
  `Clear`. On a 200×60 screen a frame that changes nothing went from 10.5 KB to
  28 bytes, and a frame takes no longer to make. Tested against drawing
  directly, with wide characters and resizes, on simulated terminals. Look at
  it in real ones:
  - an hour's ordinary use in cats, and in macOS Terminal or iTerm2: nothing
    left behind after closing a popup or menu, switching themes, or resizing;
  - over ssh, with and without tmux: typing in a full window feels no worse;
  - text another program writes over the screen (`(sleep 5; echo junk) & ced`)
    goes when the pane gets focus back. It used to go at the next key.

- **N-180** · raised `2026-1229-1556-ced-ui-beyond-fullscreen` · value low
  **The wave, the dots and the bar cursor by eye.** Built in
  `2026-1229-1640-n169-n180-n181-copy-dates-underlines-focus-mode`: a problem in
  the code gets a wavy underline and a misspelled struct tag a dotted one, each
  in its own colour, where `undercolor.go` vouches for the terminal
  (`markDelta`); the cursor is a blinking bar (`cursorstyle.go`, `"cursor"`).
  The word keeps its coloured ink too, since cats and a tmux without `usstyle`
  parse the wave and don't draw it. In real tmux the harness reads all three
  from what tmux sends out (`checks.sh`), and a plain line under an untouched
  tmux. Left: look at them in Ghostty or iTerm2. Do the dots read as a mark, or
  should a misspelling be a wave in another colour? With a wave there, would you
  rather the word kept its syntax colour, as most editors do? In cats, look
  once cats N-107 is in.

## Roadmap

Wanted, but not next. Parked, not declined.

- **N-005** · raised `2026-0913-1919-cats-plugin` · value low
  cats-side decision: should two ced launch paths share ONE sidebar group
  (map the shell-launched fallback id to the configured plugin id)? Rare in
  practice; left as-is.

- **N-017** · raised `2026-0909-1845-tree-multi-select` · value low
  Tree marks: a cross-folder "select all matching" (tick every
  `*_test.go`). The finder answers the question differently today.

- **N-019** · raised `2026-0828-1713-chat-archive` · value low
  Real chat RESUME via ACP `session/load`. Contingent on an agent
  advertising `loadSession` and on solving the replay-doubles-the-transcript
  problem; the archive deliberately does not store the agent session id.

- **N-043** · raised `2026-0930-2056-bookmarks` · value medium
  Bookmarks have no keyboard door: the leader table is out of letters,
  so Toggle / Next / Previous are ≡ Nav rows reached by the palette
  (`Esc k` + typing). A function key (F2 / F11-style, nothing in ced
  binds F-keys yet) or a ⌘ chord (must be pressed in a real browser
  first, per the ⌘ allowlist rule) would make stepping through them
  practical. Decide which, then add it as a second door.

- **N-074** · raised `2026-1017-2044-button-hover-labels` · value low
  Button hover labels (buttontip.go) skip three spots: buttons inside
  ordinary modals (Yes/No etc. — they already carry words, and the layer
  is silent under every modal but the unpinned Find-all list), the
  commit receipt's `[ Push <branch>… ]`, and the status bar's
  ` · preview` / ` · wrap` pieces, which get no key line because their
  onClick (`toggleMarkdownView`/`toggleSoftWrap`) is not the verb the
  leader binds. Add only if someone misses them.

- **N-075** · raised `2026-1017-2208-conflict-side-names` · value low
  The conflict lens's full labels now carry names ("Accept yours (main) ·
  Accept picked (2a0370b) · Accept both · Compare sides") and no longer
  fit at ~120 columns, so a typical window shows the short roles
  (`Yours · Picked · Both · Compare`); the full names live on the
  `=======` label. If the short form reads as too terse in practice,
  try a middle tier (role + name without "Accept") in `layoutLens`.

- **N-077** · raised `2026-1020-1857-push-receipt-pr-link` · value low
  The push receipt's `[ Open link ]` / `[ Copy link ]` are click-only
  (the receipt lets keys pass through). The keyboard path today is ≡ Git
  "Show last push output" + selecting the URL, which is now on one row.
  If that proves clumsy, add a ≡ Git "Copy last push link" row (dim
  until a push printed a link).

## Non-goals

- **N-006** · declined 2026-11-03 · raised `2026-0913-1919-cats-plugin`
  — Editor should not count as an agent
- **N-020** · declined `2026-0910-2016-tool-windows` — polishing a bottom-docked
  Explorer / narrow-docked git panels. Usable but cramped on purpose; the
  internal seams are tuned for a wide strip and nobody has asked.
- **N-021** · declined `2026-0910-2016-tool-windows` — making the Find-all list a tool
  window. Live preview, an Esc that restores the view, and a TOP dock no
  tool window has. (Related, from `2026-0910-1826-clickable-overflow-markers`:
  the UNPINNED list's markers have no popup; pinning restores it.)
- **N-022** · declined `2026-0913-2142-select-all` — a leader key for Select all. The
  flat Esc table is out of mnemonic letters.
- **N-023** · declined `2026-0909-1845-tree-multi-select` — persisted tree marks, and
  Rename as a set verb (a bulk rename needs a pattern language).
- **N-024** · declined `2026-0828-1713-chat-archive` — a delete row in the Recent
  chats picker. The retention cap and `rm` cover it; `chatstore.Remove`
  exists if it is ever wanted.
- **N-025** · declined `2026-0921-0906-lsp-experience` — semantic tokens (would fight
  the Chroma grid brace matching reads), LSP formatting (format.go covers
  it), code lens (needs virtual rows), folding (no fold model), and
  IN-LINE inlay hints (linenote.go's header has the bill). Since
  `2026-1003-2042-cherry-pick-and-conflicts-ui`, editor/lens.go offers a
  clickable END-OF-LINE lens (`LensSource`), so an LSP code lens would no
  longer need virtual rows — still declined, but that reason is gone.

- **N-001** · declined `2026-1013-1525-retire-release-pipeline` — reviving the GitHub Release pipeline
  (`release` branch, auto-bump, goreleaser). The owner retired it on
  2026-10-13 (cats N-019) instead of reviving it: `release.yml`,
  `.goreleaser.yml` and `install.sh` are deleted. ced ships as the cats
  plugin, or builds from source. The Releases page stops at v0.2.0, and
  later versions exist only as tags.

## Closed

Newest first. Closures before 2026-09-21 live in the session docs.

- closed 2026-12-29, `2026-1229-1725-n186-n079-n179-double-esc-tmux-checks` —
  **N-187** (raised and closed here) Words were written in the ink of frames,
  about 1.3:1 off the background: a commit's author and dates in the git log,
  the chat's copy buttons and attachment `×`, the Problems chips that are off,
  *Review all ▶*, and Cherry-pick's button with nothing ticked. Who and when
  are lifted to a text's contrast now, the controls to a control's
  (`offInk`, theme.go). Seen in a screenshot of ced in cats. Checked by
  `TestQuietInks_ReadOnEveryBuiltin`, which fails on the old code.

- closed 2026-12-29, `2026-1229-1725-n186-n079-n179-double-esc-tmux-checks` —
  **N-186** (raised and closed here) A double Esc written at once did nothing,
  and made the next key a leader: Esc, Esc, `q` could quit. tmux writes a
  quick double tap that way while it waits out its `escape-time`, and tcell's
  parser (2.13.9 and 2.13.10) starts no timer for it. `esctty.go` sits
  between the terminal and tcell and passes the pair on as Alt+Esc. The old
  test sent ced the finished event, so it could not see this. Found by the
  N-179 tmux check. Checked by `esctty_test.go` through tcell's own parser,
  in the real binary, and by two checks in `checks.sh`.

- closed 2026-12-29, `2026-1229-1640-n169-n180-n181-copy-dates-underlines-focus-mode` —
  **N-181** Focus mode: ≡ View → *Focus mode* leaves only the text. Every
  tool window, a pinned Find-all list, the tab bar and the status bar go, and
  the same row (also on right-click while it is on) puts back exactly what was
  there. The layout on disk stays the one from before, so a quit from focus
  mode loses nothing; messages show over the bottom row, never on the caret's.
  No leader, the flat table being out of letters. The cats half is N-185.
  Checked by `focusmode_test.go` and in the real binary (110×26, tree and
  terminal open: 26 rows of text, both panels back). Also fixed: a new
  Find-all list over a pinned one lost its tint and left the old one's behind.

- closed 2026-12-29, `2026-1229-1640-n169-n180-n181-copy-dates-underlines-focus-mode` —
  **N-184** A pinned in-file Find-all list stays with its file. It kept its
  tab's place in the strip, so closing a tab to the left (or a tab group
  re-ordering them) aimed every row, and Replace, at another file. It holds
  the tab now, and closes when that tab does. Found while building N-181;
  `TestPinnedList_StaysWithItsFile` failed on the old code.

- closed 2026-12-29, `2026-1229-1640-n169-n180-n181-copy-dates-underlines-focus-mode` —
  **N-169** A copy keeps the original's date and extended attributes (Finder
  tags, Linux ACLs), for files and folders, by Paste and by Copy to…; only a
  file written from an unsaved buffer is dated today. Two defects came with
  it. Neither system lets an attribute be set on a file without write
  permission, so a read-only file lost its tags, in a Move to another disk as
  well, where the original is then deleted (`transfer.KeepAttrs` makes it
  writable for the moment that takes). And a read-only folder could not be
  copied at all, because it was made read-only before it was filled. Tests:
  `TestCopyTreeWith_KeepsDatesAndTags`, `TestCopy_CarriesExtendedAttributes`.

- closed 2026-12-28, `2026-1228-1345-n101-n175-n177-n178-typescript-7-git-paths-batch-save` —
  **N-178** `⟳` on a project list (Find in project, a recipe, Find in book)
  refills that list. It was worse than raised: only a pinned list ever got its
  answer (as a new, unpinned list); an unpinned one was itself the dialog in
  the way, so its `⟳` said "run it again" and changed nothing (seen in the
  real binary). Now pin, filter, replace box and ↺ stay, struck rows are
  back, and no hits closes the list, as an in-file list always did.

- closed 2026-12-28, `2026-1228-1345-n101-n175-n177-n178-typescript-7-git-paths-batch-save` —
  **N-177** A recipe or replace over many files no longer freezes the window.
  1,637 files of a duckdb copy: 1.6s to apply and to undo, 20.7s before. The
  time went into making the drive empty its cache twice per file, which more
  goroutines don't speed up (measured). `editor.SaveAll` writes all the new
  texts beside their files, flushes once, then renames, so what each file is
  promised on a power loss stays the same, and a full disk or a read-only
  file now stops the edit before anything is replaced. An undo that can't
  write a file says which; that message used to be overwritten at once.

- closed 2026-12-28, `2026-1228-1345-n101-n175-n177-n178-typescript-7-git-paths-batch-save` —
  **N-175** Git's diffs and logs show a non-ASCII path as it is. Every git
  READ now runs with `-c core.quotePath=false` (`child.Git`), so the panels,
  the ✦ commit draft and the cherry-pick overlap get real names; writes don't,
  as git hands the setting on to the user's hooks. With it a bug that spaces
  had too: git ends such a name with a tab in the diff's `+++` line, and a
  double-click in the git log then opened an empty tab under a wrong name.
  `diffNewPath` reads all of git's spellings. Tested with a real git on
  `資料/日本語.txt`, `my file.txt` and `q"uote.txt`.

- closed 2026-12-28, `2026-1228-1345-n101-n175-n177-n178-typescript-7-git-paths-batch-save` —
  **N-143** (blame of a file with long history). Checked in the real binary
  on duckdb's `src_backend_parser_gram.cpp` (32,182 lines): the first screen
  fills after about 2.0s, the whole file after 3.5s, and lines paged to
  meanwhile show `…` until their answer comes. The 300ms wait suits shorter
  files: nine busy duckdb files of 400–7,800 lines finish whole in 0.2–0.3s,
  so nearly all of them never start the second git process.

- closed 2026-12-28, `2026-1228-1345-n101-n175-n177-n178-typescript-7-git-paths-batch-save` —
  **N-101** (TypeScript 7 with the real server). The check found a defect:
  ced showed nothing at all. TypeScript 7 names its own requests with text
  (`"ts1"`), ced only read whole-number ids, and the first such request, just
  after the handshake, ended the connection. Ids of any kind are now sent
  back as they came (`lsp/client.go`, `peerID`); this also covers chat agents
  and MCP servers, whose text-id requests were skipped unanswered. Seen in
  the real binary with TypeScript 7.1.2 installed in a scratch folder: the ✗
  mark and the `»` notes appear, and the mark goes when the error is fixed.
  With TypeScript 6.0.3 and typescript-language-server on PATH, the latter
  runs, as intended. The stub used in November had no text ids.

- closed 2026-12-28, `2026-1228-1316-n170-n174-bulk-delete-wide-characters` —
  **N-174** A double-width character no longer hides the one after it. New
  package `internal/cells` measures, cuts, wraps and draws text by terminal
  cells (checked against tcell for every code point up to U+3FFFF), and the
  editor, the preview, mermaid boxes, the tree, the tabs, every panel and
  every dialog use it. Preview, diff panes and chat hold padded text, so
  selection and find still index by column, and copies are stripped. A last
  pass over the frame mends characters that a popup's border cuts in half.
  Checked by tests on each surface and in the real binary (source, preview,
  find, git panel in both layouts, git log, tree, tabs, dialogs).

- closed 2026-12-28, `2026-1228-1316-n170-n174-bulk-delete-wide-characters` —
  **N-170** Deleting a ticked folder and a file inside it is one delete and
  says so ("Deleted pkg"). `doDeletePaths` runs the set through
  `outermostPaths`, as Move and Trash do. Test:
  `TestDoDeletePaths_FolderAndAFileInsideIt`, which fails without the fix.

- closed 2026-12-28, `2026-1228-1234-n167-mermaid-diagrams` —
  **N-167** The preview draws mermaid (owner's call: "add the diagrams").
  Flowcharts, state diagrams and sequence diagrams, by a layout engine of
  ced's own (internal/mermaid; editor/markdownmermaid.go puts them on the
  page). A statement it doesn't know, or two lines it can't keep apart, and
  the source is shown instead: no picture that says something else than its
  source. All 77 diagrams in the cats docs draw at a book's 84 columns; at
  60, 5 of them show their source and say a wider window is needed. Not
  drawn: other kinds (pie, gantt, class, ER, …), `A@{ shape: … }`, `box`,
  `create`, `--` regions. The book checker names each one that isn't drawn.
  Tests: `TestLayout_PicturesSayWhatTheSourceDoes` follows the lines of ~600
  random flowcharts from box to box and compares them with the source (12,120
  once), `FuzzDraw`, markdownmermaid_test.go,
  `TestMarkdownView_DoubleClickOnADiagramGoesToThatBox`; seen in the real
  binary. The rest of the item was settled in
  `2026-1226-0905-n161-n167-n166-footnotes-alerts-book-order`.

- closed 2026-12-26, `2026-1226-0905-n161-n167-n166-footnotes-alerts-book-order` —
  **N-166** Both gaps closed. A contents entry may be
  written `[Title](<a b.md>)` (`entryRe`), and the tick watches every place
  an `mkdocs.yml` may stand instead of the one found at load, so one created
  or deleted while the book is open reorders it. `Book.OrderFiles` names what
  is watched, from the same `navFiles` the loader walks; a `SUMMARY.md`
  edited in place is noticed too. Tests: `TestLoad_ContentsListOrdersTheBook`,
  `TestBook_OrderFiles`, `TestBookRefresh_NoticesTheFirstNav`; seen in the
  real binary.

- closed 2026-12-26, `2026-1226-0905-n161-n167-n166-footnotes-alerts-book-order` —
  **N-161** Footnotes and HTML links are links in the preview.
  `fast[^1]` reads `fast[1]` and goes to the note; the `[1]` in front of the
  note goes back (editor/markdownfootnote.go). The note is drawn where it is
  written, not collected at the end, and shows its label, not a number. A
  mark with no note stays as written. `<a href="x.md">text</a>` is drawn as
  a link; one with no `</a>` or no text stays as written. Tests:
  markdownfootnote_test.go (with `FuzzFootnote`),
  `TestRenderMarkdown_HTMLLinks`, `TestMDLink_FootnoteThereAndBack`; seen in
  the real binary.

- closed 2026-12-26, `2026-1226-0840-n155-n158-n137-gopls-check-first-ci` —
  **N-158** Load it was: both tests pass `-race -count=10` on a quiet
  machine (load ~2). Every "wait until it happens" in `internal/app`'s tests
  now shares one 20s ceiling (`testWait`, gitcmd_test.go) in place of 2s, 3s
  and 5s ones; no passing test waits it out. Full suite passes with `-race`.

- closed 2026-12-26, `2026-1226-0840-n155-n158-n137-gopls-check-first-ci` —
  **N-155** gopls hears about on-disk changes in the real binary
  (run-ced, gopls 0.25.0). `git checkout` of a branch that ADDS the file
  defining `helper()` clears `✗ undefined: helper` on the next tick, and at
  once on focus-in (CSI O, checkout, CSI I). A branch that REWRITES
  `helper(n int)` to `helper()` clears "not enough arguments" the same way.
  Big repos: on 20,000 .go files a scan is 40ms OFF the loop, and applying
  it with every file changed is 1.5ms on it, so no stall on the tick.

- closed 2026-12-26, `2026-1226-0834-n162-n163-n164-replace-list` —
  **N-164** "No" on the Replace / Apply question brings the
  unpinned list back as it was left: highlight, struck-off rows, both text
  boxes, and the find tint lit again (`findAllModal.reopen`, armed by
  `confirmPlan` as the confirm's `cancelHook`). So does a Yes the commit
  refuses because a file changed on disk. Tests:
  `TestProjectReplace_NoBringsTheListBack`, `_RefusedCommitBringsTheListBack`,
  `TestFindAll_ReplaceNoBringsTheListBack`; seen in the real binary.

- closed 2026-12-26, `2026-1226-0834-n162-n163-n164-replace-list` —
  **N-162** A pinned project list CLOSES once its own Replace has
  landed, as a pinned recipe's does; the receipt stands in for it. Re-running
  was the other option and was not taken: the commit restarts the index, the
  answer would meet the receipt, and a project answer always arrives as a new
  unpinned list, so the pin was lost either way. A pinned IN-FILE list still
  re-runs in place. Test: `TestProjectReplace_ClosesThePinnedList`; seen in
  the real binary.

- closed 2026-12-26, `2026-1226-0834-n162-n163-n164-replace-list` —
  **N-163** A typed pattern is shown as typed (`quoteTyped`,
  find.go) in the list titles, the Replace question, the receipt, the ≡
  undo row and the search flashes: `Changed by "Replace get_(\w+)"`. Only
  characters a terminal can't draw are escaped. Tests:
  `TestQuoteTyped_SpellsTextAsTyped`,
  `TestProjectReplace_PatternIsQuotedAsTyped`; seen in the real binary.

- closed 2026-12-23, `2026-1223-1507-markdown-reference-links` —
  **N-157** Reference-style links resolve (editor/markdownrefs.go): the
  block walk runs once first to collect `[ref]: url` definitions, which are
  no longer drawn; an undefined reference stays as written. `<a name="x">`
  and any tag's `id` are `#x` targets (`MDRow.Names`). Also fixed:
  `- [x](url)` was drawn as a ticked task box. Tests:
  markdownrefs_test.go, `TestMDRowForAnchor_FindsHTMLAnchors`,
  `TestMDLink_ReferenceToAnHTMLAnchor`; seen in the real binary.

- closed 2026-12-23, `2026-1223-1436-markdown-link-keys` —
  **N-156** `Tab` / `Shift-Tab` pick a link in the markdown preview and
  `Enter` follows it (`Tab.MDPickLink`, `mdLinkFollowPicked`). `Enter`
  yields only to a pick that is on screen; the pick survives a follow, so
  Go back returns to it. The ≡ Nav picker was not built. Tests:
  `TestMDLinkStops_*`, `TestMDPickLink_*`, `TestMDLinkKeys_*`; seen in the
  real binary, tmux / cats left as N-160.

- closed 2026-12-09, `2026-1209-1404-n153-unsaved-git-edit-notice` —
  **N-153** said, not papered over: leaving a git-panel edit whose tab is
  still dirty after the departing flush (auto-save off, or a tab it skips)
  flashes `<file> isn't saved (auto-save is off) — the review shows the
  copy on disk until it is`, and the git panel header carries `● unsaved
  edits aren't in this diff` while the shown file has edits nothing is
  about to write (`gitPanelReviewMissesEdits`, derived per frame: auto-save
  off, DiskGone, or unencodable; read-only needs a stat, so only the flash
  covers it). The review stays git's; the buffer-vs-HEAD option was
  declined (a dirty file would read differently after an edit than when
  selected, and lose the staged/unstaged split). Also fixed: leaving for
  ANOTHER file no longer lands that file's review on the edited file's
  caret line. README updated. Tests: `TestGitPanelLeaveEdit_UnsavedEditIsSaid`,
  `_AnotherFileLandsAtItsTop`, `TestGitPanelReviewMissesEdits`,
  `TestDrawGitPanelHeader_ShowsUnsavedNotice` (all fail before);
  checked in the real binary.

- closed 2026-11-30, `2026-1130-1319-n103-basedpyright-first-rootpath` —
  **N-103** swapped: Python runs **basedpyright before pyright**
  (`lspservers.go`), so a machine with both gets inlay hints. Its
  stricter default mode is answered by a `settings` trait on the
  basedpyright command, `basedpyright.analysis.typeCheckingMode:
  "standard"`, pushed by didChangeConfiguration. On an unconfigured
  21-line file that gives pyright's exact 2 diagnostics (11 without the
  push), and 7 hints either way. The probe also found that the item's
  premise "both read `[tool.pyright]` / `pyrightconfig.json`" was false
  in ced: they take the workspace from `rootPath` / `workspaceFolders`
  only, and ced's initialize sent `rootUri` alone. Both ran a rootless
  `<default>` workspace: no config file read, and `from mypkg.util
  import x` in a subfolder was a false "Import could not be resolved"
  (seen in the real binary too). `InitializeWithOptions` now sends
  `rootPath` beside `rootUri`; servers that prefer rootUri are
  unaffected. With the root fixed, a config that names a mode wins over
  the push (strict 9, basic 2, `[tool.basedpyright]` "all" 11). The
  remaining cost is a config that names NO mode: basedpyright then
  ignores the client's mode and uses `recommended` (11 vs pyright's 2),
  matching its CLI; README says so. Tests:
  `TestInitialize_SendsRootPathBesideRootURI` (fails before),
  `TestLSPPickCandidate_BasedpyrightBeforePyright`,
  `TestLSPConfigAnswer_BasedpyrightSections`. Real binary with both on
  PATH: `» x: LiteralString · name="hi" · times=3`, `✗ 2`, and
  `app/main.py` clean with `» n=2` (the old build: pyright, no hints,
  `✗ Import "mypkg.util" could not be resolved`).

- closed 2026-11-30, `2026-1130-1050-n152-legacy-alt-enter-in-dialogs` —
  **N-152** the legacy Alt+Enter (ESC CR → tcell's Alt+Ctrl+'m', or 'j'
  for ESC LF) is now DROPPED unread, not folded and not read as Esc, by
  every keyboard-owning surface dispatched ahead of handleKey's fold: the
  modal slot, the pinned Find-all list's filter / replace boxes and the
  git log filter (the last two had the same "m" bug). Folding guesses
  submit (the ✕ quit confirm opens on Yes, so a tmux "Esc, Enter" would
  quit); Esc guesses cancel (a deliberate Alt+Enter would lose a typed
  commit message, and send the live find prompt back). Doing nothing
  loses nothing. One predicate, `isLegacyAltEnter` (altchords.go), feeds
  both the fold and the drop. CSI-u Alt+Enter (KeyEnter+ModAlt) is
  unambiguous and still submits. Tests:
  `TestHandleKey_LegacyAltEnterInAPromptIsDropped` (both spellings),
  `TestHandleKey_CSIuAltEnterInAPromptStillSubmits`,
  `TestHandleKey_LegacyAltEnterNeverSubmitsADialogDefault` (fails if the
  fold is hoisted), `TestHandleKey_LegacyAltEnterInPinnedFieldsIsDropped`,
  `TestIsLegacyAltEnter_OnlyEscCRAndEscLF`. Real tmux (checks.sh, three
  new N-152 checks, 13/13 pass): Go to line holds "5", the ✕ confirm
  stays up. README "Alt chords inside dialogs" says why Alt+Enter does
  nothing there.

- closed 2026-11-30, `2026-1130-0005-n150-highlight-cap-lex-throttle` —
  **N-150** `MaxHighlightBytes` raised 512KB → **2MB** (the user's pick,
  over keeping 512KB or going to 4MB), together with a per-tab LEX
  THROTTLE so a big file's re-lex churn is bounded: after an off-loop lex
  that took d, the next may not start until `lexBackoff`×d (3) after it
  landed (`lexHold`, editor/syntax.go), at most ~¼ of one core whether
  the lexes come from typing pauses or an undo burst. The cost is timed
  in the goroutine around `HighlightClasses` alone and handed to
  `AdoptClasses(rev, grid, took)`; stale answers start a hold too (their
  CPU was spent). `SyntaxSettleWait` returns the later of the settle
  window and the hold, so the existing settle timer wakes for it — no new
  timer. Inline-size buffers (≤ `InlineLexBytes`) are never held. Peak
  live heap during a lex measured ~10MB at 512KB, ~29MB at 2MB: the
  ~715MB per lex is churn, not footprint. 2MB → re-lex at most every
  ~7 s. Tests: `TestLexThrottle_HoldsTheNextOffLoopLexBack`,
  `TestLexThrottle_SettleAndHoldTheLaterWins`,
  `TestLexThrottle_InlineBufferIsNeverHeld`,
  `TestSyntaxOff_MegabyteFileHighlights`, and at the App
  `TestSyntaxLexAsync_ThrottleHoldIsWokenFor`. Real binary (run-ced): a
  1MB Go file is plain right after open, coloured ~3 s later; a 3MB file
  stays plain.

- closed 2026-11-29, `2026-1129-2115-n149-syntax-grid-realign` —
  **N-149** an edit no row patch covers (undo, line ops, reload,
  multi-edit) no longer leaves a big buffer painting its OLD grid until
  the off-loop lex lands. `InvalidateStyles` now realigns the grid by
  content (`realignClasses`, editor/syntax.go): `Tab.classLines` records
  the text each row describes (`installClasses` for every lex's grid,
  `trackPatchedRows` keeps it in step with the patches) and undo's own
  `lineHunks` maps rows old → new. Untouched lines keep their rows; a
  MOVED line takes its row from the edit's removed lines (a pool by text,
  across hunks, since patience reports a move as insert + delete); a
  DUPLICATED run copies the rows right above it; a line changed in place
  CARRIES the classes of the runes it shares at its front / back with the
  removed line top- / bottom-aligned to it (`carriedRow`), so undo of
  typing and of a mid-line Enter come back exact. Only text no lex has
  seen is plain. Went past the item's "changed middle plain": plain alone
  would have turned the commonest undo (typing, any file over 32KB) into
  a plain flash where it used to keep its colours. Same-shape edits
  rewrite rows in place: `BenchmarkMoveLines_BigBuffer` (256KB, a move
  pair) 590KB → ~1KB allocated, ~35 µs a move; budget test
  `TestMoveLines_RealignStaysInPlace` (≤32KB a move). Tests:
  `TestRealign_UnpatchedEditKeepsTheRowsAroundIt` (11 edits, each fails
  with the realign off), `TestRealign_ReloadKeepsUnchangedLinesBetweenChanges`
  (patience path), `TestRealign_BigBufferFramePaintsWhatALexWould`
  (Render seam), `TestRealign_PatchesKeepTheRecordInStep`,
  `TestRealign_NoRecordLeavesTheGrid`, `TestRealign_DuplicatedRowIsNotShared`
  (a copy's row is its own array: `patchRowDelete` edits in place),
  `TestRealignedGrid_ByContent`,
  `TestCarriedRow_KeepsClassesWithTheirCharacters`,
  `TestRowPool_HandsOutRepeatsTopDown`. Not checked in the real binary:
  the window is the ~100–200 ms before the lex lands.

- closed 2026-11-29, `2026-1129-0818-n146-shared-spell-module` —
  **N-146** the dictionary half of both spell checkers moved to a new
  public module, `github.com/rohanthewiz/spell` v0.1.0: SCOWL + extra.txt,
  `Load`/`LoadWith` (caller `List`s, user files; an unreadable file comes
  back as dictionary AND error, so ced degrades and cats-todo refuses in
  their own `Load`), `Known`/`Has`/`Trusted`, `Suggest`/`Candidates`/
  `SuggestMax`, `Add`, `AppendWord(path, header, word)`. Each editor's
  `internal/spell` embeds `*wordlist.Dictionary` and keeps its tokenizer
  (cats-todo `Check`; ced ident.txt as a trusted list, ident.go,
  structtag.go) and its file header. Done at the user's call although the
  "raise if they drift on a real bug" trigger had not fired. The move
  found one anyway: the bounded edit walk gave up a row early when a
  transposition reached back two rows (`"abacd"` → `"'aabdc"` answered
  21 at limit 20), and fixing it once in the module fixed both editors.
  Also corrected `Has`'s comment ("aARON" DOES match "Aaron").

- closed 2026-11-29, `2026-1129-0106-n142-sql-line-wrap` —
  **N-142** the in-process SQL formatter wraps lines over a FIXED 80
  cells (sqlwrap.go). A file-derived width was rejected: it does not
  survive the formatter's own output. Measure-then-break is a loop of
  whole layout runs around the streaming writer: per-token geometry in,
  accumulated decisions out, 2–3 runs. Per line from the first overflow:
  break before the latest keyword phrase / comma item that settles it
  (long DDL fills in one run), else explode the outermost inline group
  holding it one item per line, else any break moving left. Decisions
  look only left of the overflow, and a statement's lines are decided in
  order, so a second Format is a fixed point. `FuzzFormatSQL` checks it
  at widths 8–107; it found three ordering bugs, all fixed with tests.
  Also fixed: an author-wrapped IN list was joined into one long line,
  and commas inside `[…]` broke a SELECT list (`ARRAY[1,` / `2]`).
  Known limit: input whose indent unit the output drops can re-wrap on a
  second Format (unit detector), documented and skipped by the fuzzer.
- closed 2026-11-25, `2026-1125-2120-n133-cli-file-roots-at-repo` —
  **N-133** `ced path/to/file` roots at the file's REPOSITORY (nearest
  `.git` dir or file, `repoRootFor`), so a file deep in a repo no longer
  narrows the tree / finder / search / git / LSP rootUri to its folder,
  adds that folder to Recent folders, or writes `<folder>/.ced/` into the
  work tree. No repository → the parent dir as before (same spelling).
  Decided on the way: a file INSIDE a git dir (COMMIT_EDITMSG,
  git-rebase-todo, `.git/worktrees/<n>/…` — the README's
  `core.editor "ced --wait"` flow when no instance takes the handoff)
  keeps its parent, or the commit message would get the project's tabs
  restored around it and be saved into the project's session at quit. A
  directory argument is unchanged. `App.OpenFile` (the CLI seam) now
  selects the file's tree row with its folders opened — QUIETLY, unlike
  RevealPath: no forced sidebar, focus or flash; a not-yet-existing file
  just opens. helpText, README Usage and CLAUDE.md updated.
  `TestResolveArgs_FileInARepoRootsTheRepo`,
  `…_FileInARepoFindsGitFilesAndTheNearestRepo`,
  `…_RelativeFileInARepoRootsTheRepo`, `TestOpenFile_CLISelectsTheRowQuietly`
  (all fail before the fix), `…_FileInsideTheGitDirKeepsItsParent`.
  Known consequence: a file under a home directory that is itself a git
  repo (dotfiles) roots at `~` — `--root` or `ced <dir>` is the way out.
- closed 2026-11-25, `2026-1125-1219-n095-find-bar-alt-enter-stay` —
  **N-095** the find bar has a keyboard way to stay on a hit: Alt+Enter
  (`stayFind`) closes it with the caret on the current hit, from either row (checked before the replace row's Enter,
  so it never rewrites). Found on the way: inside tmux / a legacy
  terminal Alt+Enter is ESC CR, which tcell reports as Alt+Ctrl+'m', and
  the bar is dispatched AHEAD of handleKey's fold, so it typed an "m"
  into the query. The fold is now `foldAltEnter` (altchords.go), called
  by handleKey and by the bar; NOT hoisted above the modals, where a
  tmux-folded "Esc, Enter" would become a submit. Hint word
  `alt+Enter: stay` added to both rows; the hint now sheds segments from
  its end (`fitHint`) instead of vanishing whole, so the longer hint
  still shows where the old one fit. README (Find in file, replace
  diagram, the Alt-chords note) and CLAUDE.md updated.
  `TestFindBar_AltEnterStaysOnTheHit`,
  `TestFindBar_LegacyAltEnterStaysAndTypesNothing` (fails without the
  bar's fold: query "needlem"), `TestFindBar_AltEnterOnReplaceRowDoesNotReplace`,
  `TestFoldAltEnter_RewritesOnlyTheLegacySpelling`,
  `TestFitHint_ShedsSegmentsFromTheEnd`,
  `TestDrawFindBar_HintNamesTheStayChord`. Seen in the real binary
  inside tmux 3.5a (run-ced docker harness): Alt+Enter left the caret in
  `fmt.Println`, Esc went back to line 1; now a scripted check in
  `tmux/checks.sh`.

- closed 2026-11-18, `2026-1118-0003-n136-n140-n144-undo-trim-git-panels-recovered` —
  **N-144** rescued edits have an in-editor door: ≡ File "Recovered
  edits…" (recovered.go), after the session-restore toggle. `crash.List`
  reads this project's rescue folders back from their INDEX.txt (when,
  why, every file), newest first. The row's label carries the file count
  when there are any — the notice, since nothing may flash at startup —
  cached 5s because labels redraw every frame. A pick offers: open the
  rescued copy; "Compare with <file>" (when the original exists: the
  original opens as a tab and is compared against the rescued copy, so
  the compare panel's [↺] chips restore rescued hunks one undo step at a
  time); read the INDEX.txt. Nothing writes the user's file. With none,
  the row flashes where rescues would be. README and menu pins updated.
  `TestList_ReadsThisProjectsRescuesNewestFirst` (crash),
  `TestRecoveredEditsLabel_CountsThisProjectsRescues`,
  `TestMenuRecoveredEdits_ListsAndCompares`.

- closed 2026-11-17, `2026-1118-0003-n136-n140-n144-undo-trim-git-panels-recovered` —
  **N-140** nothing forks on the loop when the snapshot lands, and the
  finder isn't rebuilt every period. In an async App, `applyGitStatus`
  hands the git log and Conflicts reloads to goroutines
  (gitpaneltick.go; the gathers split out as `loadGitLogCommits` +
  `gitLogRefGone` and `loadConflictPanelData`, applied by the same code
  the inline refresh uses, newest `loadSeq` only; a vanished log scope
  falls back on the loop). Open / ⟳ / post-command refreshes stay inline.
  Finder: the tick rebuilds only when `Tree.Refresh` (now reporting a
  listing change) says so or the index is older than `finderMaxAge`
  (60s — the backstop for collapsed folders in a non-git project); each
  status snapshot rebuilds it when its new `FilesSig` (HEAD oid + every
  entry's XY and path) moved. File ops and finished git commands rebuild
  as before. `TestGitLogReloadAsync_LoadsOffTheLoopAndApplies`,
  `TestHandleGitLogLoaded_DropsStaleAndMisdirected`,
  `TestHandleConflictLoaded_NewestOnlyAndInfoWhenShut`,
  `TestFinderTickRebuild_OnlyWhenSomethingMayHaveChanged`,
  `TestFinderAfterGitStatus_RebuildsOnAChangedFingerprint`,
  `TestFilesSig_TracksHeadAndEntries`,
  `TestRefresh_ReportsWhetherTheListingChanged` (filetree).

- closed 2026-11-17, `2026-1118-0003-n136-n140-n144-undo-trim-git-panels-recovered` —
  **N-136** (the undo-trim half; the cp1252 half closed with N-114) the
  first time a tab's undo history drops its oldest step, ced flashes once
  for that tab: "<file>: undo history is full — its oldest steps are now
  dropped (keeps 500 steps, 32MB)". `trimUndo` counts dropped steps;
  `Tab.TakeUndoTrimNotice` answers true once; `undoTrimAfterEvent` asks
  every tab (a workspace edit can fill a background one). No status-bar
  segment: since N-131 a trim needs 500 steps or 32MB of genuinely large
  steps, so a permanent segment would be noise for a rare event, and the
  flash is kept in ≡ Tools ▸ Help ▸ Messages… (N-134).
  `TestTakeUndoTrimNotice_OnceAfterTheFirstDrop`,
  `TestUndoTrimAfterEvent_FlashesOncePerTab`.

- closed 2026-11-17, `2026-1117-2352-n132-n148-n134-n135-find-fastpath-help-menu` —
  **N-134** + **N-135** a ≡ Tools ▸ Help section (helpmenu.go):
  "Keyboard reference" (the `Esc ?` which-key band, closing the menu
  first), "Messages…" (every flash is logged — the last 50, a back-to-back
  repeat folded into one row with ×N; the picker lists them newest first
  with times and the cap in its title; a pick copies the text) and "Open
  config.json" (created as `{}` when missing, opened as a plain tab; a
  config that failed to load names its problem IN the row's label and
  flashes it on open — held, not only flashed at startup). Placed under
  Tools rather than View (N-134 suggested View): the three are about the
  editor itself, and View is about how things are drawn. README menu
  reference gained the table; layout pins moved (+3 rows, +1 header). Not
  done: holding error-class flashes longer (N-134's "consider" — flashes
  carry no class today, and the log now keeps every one).
  `TestLogFlash_KeepsTheLastAndFoldsRepeats`,
  `TestMenuMessages_ListsNewestFirst`, `TestMenuOpenConfig_CreatesAndOpens`,
  `TestOpenConfigLabel_HoldsTheLoadProblem`,
  `TestMenuKeyboardReference_OpensTheBand`.

- closed 2026-11-17, `2026-1117-2352-n132-n148-n134-n135-find-fastpath-help-menu` —
  **N-148** `waitForFinderReady`'s deadline is now 10s
  (`finderReadyTimeout`), documented as a hang guard rather than a
  budget: the loop returns as soon as the index is ready, so only a
  starved machine (two -race suites at once, the build forking
  `git ls-files`) ever waits longer than 2s. No t.Skip. The finder tests
  pass under -race.

- closed 2026-11-17, `2026-1117-2352-n132-n148-n134-n135-find-fastpath-help-menu` —
  **N-132** find has an ASCII fast path: `Matcher.Line` scans an ASCII
  line for an ASCII needle on BYTES (offsets are rune columns; A–Z folded
  per byte; same non-overlap and word-boundary rules as `matchCols`), so
  a line without a hit allocates nothing. A non-ASCII line is ruled out
  with `strings.Contains` when the search is case-sensitive; a
  case-insensitive one keeps the rune path, because U+212A KELVIN SIGN
  folds onto ASCII 'k'. `BenchmarkSetFindQuery` (100k lines, a miss):
  13.6 ms / 29MB → 3.4 ms / 136 B. Budget test
  `TestSetFindQuery_MissAllocatesNothingPerLine` (fails before: 28.8MB);
  `TestMatcherLine_FastPathAgreesWithTheRunePath` (3000 random lines ×
  option combos against the rune path),
  `TestMatcherLine_NonASCIIFoldingOntoASCIIStillMatches`.

- closed 2026-11-17, `2026-1117-2344-n121-n130-data-safety-render-window` —
  **N-130** Render styles only the runes a row shows. Unwrapped (no ghost
  on the line): no `[]rune` — `lineWindow` walks the string to the
  viewport and `lineStylesFor` resolves `[ScrollX, hi)` only, spans
  intersected with it; wrapped rows style their own span; the ghost line
  keeps the whole-line path. The two per-frame caret helpers stopped
  converting the caret's line too (`PosScreenCell` →
  `LineVisualColString`, `bracketAtCaret` → `runesAroundCol`).
  `BenchmarkTabRender_OneLongLine` (1MB line): 22 ms / 85MB → 0.74 ms /
  64KB per frame; a clean ordinary frame unchanged (~0.95 ms). Budget
  test `TestRender_LongLineFrameStaysSmall` (≤ 1MB a frame);
  `TestRender_HorizontallyScrolledLineMatchesTheRuneWalk`,
  `TestLineWindow_FindsTheVisibleRunes`,
  `TestLineVisualColString_AgreesWithTheRuneSlice`. Real binary: a 1MB
  one-line bundle.js scrolled to its end draws with the ‹ arrow.

- closed 2026-11-17, `2026-1117-2344-n121-n130-data-safety-render-window` —
  **N-121** the eight data-safety parts. (a) saves keep the file's
  identity (editor/savemeta.go): full mode incl. setgid, owner/group and
  xattrs carried to the temp; a target without owner write is refused
  (`*ReadOnlyError`, auto-save skips it quietly); hard links, or an
  identity the new inode can't take, write in place; the directory is
  fsynced after the rename — `TestSave_RefusesAReadOnlyFile`,
  `…_KeepsHardLinks`, `…_KeepsSetgidAndAtomicity`,
  `…_KeepsExtendedAttributes` (all four fail before; pass on macOS and
  Linux, the latter in docker). (b) auto-save skips the quiet formatter
  while the tab can redo. (c) a clean tab whose file vanishes and returns
  untouched reloads instead of conflicting. (d) the chat agent's write
  keeps the file's encoding / ending / BOM (`EncodeLikeTab` /
  `EncodeLikeFile`), refusing text a Windows-1252 file can't hold. (e) a
  failed paste removes only what it created. (f) the dirty-close
  dialog resolves its tab by pointer. (g) delete confirms name the
  unsaved tabs they will close. (h) KEPT as is, by decision: a minority
  CR stays a character in the buffer because that is what preserves the
  file's bytes exactly (`FuzzReadEncodeRoundTrip`'s property), and since
  N-114 it is visible as `␍`; normalising it would rewrite lines the user
  never touched. macOS ACLs (outside the xattr API) are not carried —
  noted in savemeta.go. Each part's regression test fails before its fix.

- closed 2026-11-17, `2026-1117-2326-n139-n151-tmux-harness-clipboard` —
  **N-151** copy works inside an untouched tmux: with `$TMUX` set,
  `clipboard.CopyToSystem` also runs `tmux load-buffer -w -` (text on
  stdin, detached, 5s cap, on a goroutine; `clipboard.TmuxLoadBuffer` is
  the seam, a no-op in newTestApp) beside the passthrough sequence.
  `TestCopyToSystem_InsideTmuxAlsoAsksTmux`. Through the N-139 harness:
  untouched tmux 3.5a now hands `/work/main.go:1` to its terminal (as
  `52;;`, tmux's own copy-mode form); the recommended config gets both
  forms; `checks.sh` 9/9 PASS (the untouched-tmux row failed before the
  fix with no OSC 52 at all). README's clipboard lines updated.

- closed 2026-11-17, `2026-1117-2326-n139-n151-tmux-harness-clipboard` —
  **N-139** the hand checks that are about tmux itself are scripted:
  `.claude/skills/run-ced/tmux/` runs the run-ced driver INSIDE tmux 3.5a
  in a Linux container (image `ced-tmux-harness`, golang:1.26.1 + apt
  tmux; ced and the driver cross-compiled and mounted). The driver gained
  a Linux PTY (`pty_linux.go`), `-raw` (every byte the terminal got) and
  `-snapcmd` (`tmux capture-pane -p` at SNAP). `checks.sh` runs nine
  checks: 8 PASS — find bar Alt+r and prompt Alt+x through Esc folding
  (N-082, N-094), clicks on ✕ and ≡ (N-070), the ≡ hover label (N-073),
  a seam drag (N-090), OSC 52 out of tmux with allow-passthrough on
  (N-086 / N-078); 1 FAIL — an untouched tmux drops ced's copy, raised as
  N-151. Results recorded on each item; colours, glyph width, cats and
  Terminal.app stay by hand. Documented in the run-ced SKILL.md.

- closed 2026-11-17, `2026-1117-2313-n129-n128-syntax-classes-async-lex` —
  **N-128** structural edits no longer re-lex on the main loop. (a)
  Enter, a multi-line paste and a multi-line delete SPLIT / JOIN the
  class grid's rows (`patchRowsInsert` / `patchRowsDelete`) and defer like
  typing. (b) Render lexes only buffers ≤ `InlineLexBytes` (32KB); a
  bigger one is lexed on a goroutine (`BeginAsyncLex`, one in flight per
  tab → `syntaxLexedEvent` → `AdoptClasses`, dropped on a moved
  `EditRev` and asked again), also started before the first frame for a
  restored session. `BenchmarkEnterThenRender` (256KB): 113 ms / 58MB →
  0.96 ms / 0.47MB. Budget test `TestEnterThenRender_StaysOffChromaOnTheLoop`
  (bytes allocated, not time; also asserts a settled frame doesn't lex a
  big file inline). `TestSyntaxPatch_LineSplitsAndJoinsDefer`,
  `TestAsyncLex_BigBufferIsLexedOffTheLoop`,
  `TestSyntaxLexAsync_BigFileLexedOffTheLoopAndAdopted` (-race ×5). Real
  binary: Enters on a copy of the 261KB app.go, the code region captured
  with 12 distinct syntax inks. Follow-ups raised: N-149, N-150.

- closed 2026-11-17, `2026-1117-2313-n129-n128-syntax-classes-async-lex` —
  **N-129** the syntax grid holds a one-byte CLASS per rune
  (`Tab.Classes [][]SynClass`, editor/highlight.go), resolved through a
  12-entry `SynPalette` built per frame from the theme. Resident grid for
  a 256KB file: ~0.54MB (one byte a rune + a header a line) where the
  `tcell.Style` grid was ~19MB; `TestHighlightClasses_GridCostsOneBytePerRune`
  is the budget test (3× the text). A theme switch no longer re-lexes:
  `restyleTabs` drops only the markdown rows
  (`TestApplyThemeName_RepaintsCodeWithoutARelex`: same grid, keyword
  cell in the NEW ink). Brace matching asks the class, not the colour, so
  a theme whose syn-string equals its text colour no longer turns the
  string check off (`TestInStringOrComment_IsThemeIndependent`).
  `Highlight` / `HighlightLang` still return styles (markdown fences,
  tests) via `ResolveClasses`. Enter+Render garbage 58MB → 48MB (Chroma's
  own allocation is the rest — N-128). Header flipped to the maintainer.

- closed 2026-11-17, `2026-1117-2301-n124-n101-n138-post-result-tsc-lsp-fuzz` —
  **N-138** benchmarks and fuzz targets now exist. (a) Benchmarks, all on
  synthetic input (256KB Go, 200×60): `BenchmarkHighlight`,
  `BenchmarkTabRender_CleanFrame`, `BenchmarkTabRender_OneLongLine`,
  `BenchmarkEnterThenRender` / `BenchmarkTypeThenRender`,
  `BenchmarkSetFindQuery`, `BenchmarkUndoPush_LargeBuffer` (editor),
  `BenchmarkAppDraw` and `BenchmarkPasteThroughTheLoop` (Run's loop body,
  app). The loose budget tests are owed WITH the fixes they guard and
  are noted on N-128 / N-129 / N-130 / N-132. (b) Fuzz targets:
  `FuzzReadMessage`, `FuzzReadLineMessage` (lsp), `FuzzParseDiagnostic`
  (plugins), `FuzzParseConflicts`, `FuzzReadEncodeRoundTrip` (editor),
  `FuzzLexSQL`, `FuzzValidateJSON` (format); each fuzzed 15–30s clean.
  Two finds: `FuzzValidateJSON` caught a real bug — a mark on the last
  byte of a multi-byte character (an unterminated string ending in one)
  was counted as several columns, past the line's end; `offsetToLineCol`
  now snaps to the rune's start (`TestValidateJSON_MarkNeverSplitsARune`,
  fails before; the corpus entry is committed as a seed). And the round
  trip confirmed that a file MIXING CRLF and LF is normalised to its
  majority ending on save — policy (N-121h), so the property skips
  mixed files. `newTestApp` takes `testing.TB` so benchmarks can build
  an App.

- closed 2026-11-17, `2026-1117-2301-n124-n101-n138-post-result-tsc-lsp-fuzz` —
  **N-124** completion events are delivered reliably: `postResult`
  (postresult.go) posts, and while tcell's queue is full retries with a
  1ms→20ms backoff until taken or 1 minute passes (a closed / switched-away
  App's queue is never drained; the deadline ends the goroutine). 94
  sites converted — every Done / Ready / Exit / answer event, the
  one-shot timers (auto-save, validate, plugin edit, syntax settle), the
  LSP read loop's diagnostics / progress / notes, chat stream updates and
  permission / fs requests, cats answers and stream frames. The 15 ticks
  (caret blink, dwell, tooltips, expiries, tree tick, auto-scroll) keep
  plain PostEvent. Each converted site was checked to sit lexically
  inside a goroutine / AfterFunc / client callback, or in one of the five
  helpers only goroutines call. Tracking `tcell`'s `EventQ` / `StopQ`
  directly was not possible (they are not on the Screen interface) and
  `PostEventWait` is deprecated. Tests:
  `TestPostResult_WaitsForRoomInsteadOfDropping` (a full sim-screen queue:
  PostEvent drops, postResult delivers after one PollEvent),
  `TestPostResult_GivesUpOnAQueueNobodyDrains`,
  `TestCompletionEventsArePostedReliably` (no `_ = x.PostEvent(&…Done|
  Ready|Exit|Result|FailedEvent` left).

- closed 2026-11-17, `2026-1117-2243-n147-n122-n123-n126-detached-children-lsp-writer` —
  **N-123** a wedged language server no longer freezes the editor
  (internal/lsp/writer.go): every send queues a framed message for ONE
  writer goroutine per client, so Call / Notify never block on the pipe.
  A full queue (4096 frames / 64MB) or one write blocked past 15s
  (`writeStall`) fails the connection — process killed, pipes closed,
  onExit carrying the reason, the server dead as after a crash. Close
  writes nothing: it queues `exit`, the writer drains and closes stdin,
  and a reaper kills after `closeGrace` (2s). Checked in the real binary
  (run-ced, a stub `gopls` on PATH that answers initialize and then never
  reads, a 300KB main.go): the old binary froze on didOpen — typed text
  never appeared, the ≡ menu never opened — and the new one typed and
  opened the menu. Tests: `TestNotify_NeverBlocksOnADeafServer`,
  `TestClose_NeverBlocksOnADeafServer`, `TestWriteStall_FailsTheConnection`,
  `TestEnqueue_OverflowFailsTheConnection`,
  `TestClose_DrainsQueuedFramesThenExit` (all -race, ×5).

- closed 2026-11-17, `2026-1117-2243-n147-n122-n123-n126-detached-children-lsp-writer` —
  **N-126** all six bounds. (a) formatters 45s per command, detached;
  (b) plugins detached (group SIGTERM + WaitDelay) and gated per
  (command, file), a mid-run event parking one relaunch (both landed
  with N-122). (c) Close ends git READS (`endReadChildren`), closes
  servers still handshaking (`lspHandshakes`), always Waits the process
  (`closeOnce`, not `closed`: `TestClose_ReapsAServerThatExitedOnItsOwn`),
  and SIGINTs the terminal panel's foreground job; git writes,
  formatters, plugins and custom actions are deliberately left to finish
  in their own sessions (a kill mid-write leaves index.lock or a
  half-written file). (d) Content-Length over 64MB or negative is a
  protocol error (was `makeslice` panic). (e) ndjson skips non-JSON-RPC
  lines and over-long ones (`readCappedLine`). (f) was already done by
  N-118 (`EventError` → the signal path).

- closed 2026-11-17, `2026-1117-2243-n147-n122-n123-n126-detached-children-lsp-writer` —
  **N-122** every git child goes through ONE constructor:
  `internal/child` (`Detach`: Setsid, a ctx cancel that SIGTERMs the
  whole process GROUP, `WaitDelay`; `GitEnv`: `GIT_TERMINAL_PROMPT=0`,
  `GPG_TTY` dropped, `GIT_OPTIONAL_LOCKS=0` on reads; `Git`). App side
  (gitexec.go): reads via `gitReadOutput` / `gitReadRun` /
  `gitReadCombined` with a 2m deadline, ended by Close
  (`endReadChildren`); writes (`runGitCmdFull`, `runGitCmdSeqHook` — one
  deadline per set — `runGitApplyPatch`) 15m, not ended by Close. All
  ~45 git forks converted, `ls-remote` and the finder's `ls-files`
  included; custom actions detached with a 1h cap.
  `TestGitChildrenUseTheConstructor` pins it. Checked: under a real pty
  (python `pty.fork`) a plain child opens /dev/tty and a detached one
  can't; `TestRunGitCmd_CredentialPromptFailsIntoTheModal` (an httptest
  401 server, helpers cleared) fails fast with "terminal prompts
  disabled" in the done-event, run inside the pty too;
  `TestDetach_DeadlineEndsTheWholeGroup` (`sleep 30 & sleep 30` returns
  at the deadline). N-126 (a) and (b) landed alongside.

- closed 2026-11-17, `2026-1117-2243-n147-n122-n123-n126-detached-children-lsp-writer` —
  **N-147** `gofmt -w` on the eight drifted test files (trailing blank
  lines, two alignment runs). One doc comment was reworded first:
  gofmt's doc-comment pass turns `E''` into a typographic `E”`, so
  sqlvalidate_test.go now says `E'\n' escapes`. `gofmt -l .` is empty;
  the touched tests pass.

- closed 2026-11-13, `2026-1113-1801-n118-crash-safety` —
  **N-118** crash safety, all four parts (crashsafety.go, internal/crash).
  (a) `Run`, `New`, `OpenFile` and `RevealPath` defer `recoverRun`:
  rescue dirty buffers, record session (only once armed) + history,
  `Fini`, exit note, re-panic. Every goroutine starts with
  `defer crash.Recover()` (88 sites; pinned repo-wide by
  `TestEveryGoroutineRecovers`), which hands the panic to the main loop
  as a `crashEvent` and rescues itself after 3s if the loop is wedged.
  (b) SIGHUP/SIGTERM → `signalQuitEvent` → auto-save flush under the
  focus-out rule, rescue the rest, normal Close; tcell's `EventError`
  (tty read failed — previously ignored, leaving an editor with no input)
  takes the same path. (c) auto-save capped at 30s from a run's first
  edit (never below the user's delay). (d) the tab list is written on
  every open/close (`sessionAfterEvent`). Rescues land in
  `~/.config/ced/recover/<stamp>-<project>/` (user's call; `recover/`
  added to CLAUDE.md's allowed config entries) with an INDEX.txt, never
  over the user's file, pruned after 14 days. Checked in the real binary:
  SIGTERM, PTY hangup with auto-save on, kill -9, and a goroutine panic
  (scratch build). In-editor door for rescues raised as N-144.

- closed 2026-11-13, `2026-1113-1713-n081-editor-ctx-lsp-rows-blame-file` —
  **N-081** the editor right-click menu gained
  "Highlight symbol uses", "Go to implementation" and "Go to type
  definition" (in ≡ Code's relative order, before Rename / Hover / Code
  actions), and its git rows folded into ONE "Git…" row that opens a
  picker (`editorGitPicker`, contextmenu.go) titled with the clicked line:
  Show change… (changed lines only, first), Blame this file / Hide blame
  (saved files; the Esc A toggle — replaced "Blame this line…" at the
  user's ask), Git status…, New branch…. Alongside, a fresh blame of a
  file over 5,000 lines runs `-L` around the viewport beside the
  whole-file pass (gitblame.go decision 5; duckdb's 32k-line gram.cpp:
  3.4s whole vs 0.14s for a mid-file window). In a repo the popup is the
  length it was on a changed line, one row longer elsewhere. "Find
  incoming calls…" stays ≡-only. Checked in the real binary with gopls up.

- closed 2026-11-13, `2026-1113-1614-n069-sql-routine-bodies` —
  **N-069** (routine-body half; wrapping split out as N-142) the
  in-process SQL formatter lays out `$$` routine bodies (sqlbody.go):
  CREATE FUNCTION / PROCEDURE `AS $$` and DO blocks whose LANGUAGE
  (anywhere in the statement, outside parens; DO defaults to plpgsql) is
  `sql` or `plpgsql`. SQL bodies use the file layout at the statement's
  depth; PL/pgSQL adds a block stack keyed on a statement's FIRST word
  (DECLARE / BEGIN / EXCEPTION / IF / ELSIF / ELSE / CASE / WHEN / LOOP /
  FOR / WHILE / END, `<<label>>`), with THEN / LOOP ending headers, and
  embedded queries (RETURN QUERY, FOR … IN, cursor FOR) one level in.
  `SELECT … INTO` / `RETURNING … INTO` became a clause; `%TYPE` glued.
  `sameSQLTokens` recurses into bodies (body-ness read from the source
  stream only); a body that won't lex, holds a `\` line, or whose blocks
  don't pair up is kept verbatim rather than refusing the file. Labels
  keep their spelling; body keywords join the case vote.

- closed 2026-11-10, `2026-1110-1946-n131-delta-undo` —
  **N-131** undo entries are DELTAS, not buffer copies (undo.go, header
  flipped): an `undoStep` holds line hunks (start line, removed lines,
  inserted lines, all private copies) plus the caret at both ends, so
  memory and the budget's accounting are O(change). The mutators are
  untouched — `pushUndo` still comes first and the edit follows any way
  it likes: pushUndo OPENS a step (caret only), and the next push / Undo /
  Redo SETTLES it by diffing `undoBase` (one private header copy, the
  buffer at the last checkpoint) against the buffer. `lineHunks`: prefix /
  suffix trim (pointer compares on untouched lines), index-aligned runs
  when the counts match, one span when a side is small, and
  `internal/diff`'s patience differ for a large shifted middle (multi-caret
  Enter, a formatter run, resolve-all) — the compare panel's own differ,
  not a second one. A change no pushUndo announced is filed as its own
  step and drops redo; every step is verified (`hunksFit`) before it is
  applied, and a misfit drops the history instead of writing. Cost
  (`stepCost`) = hunk headers + the REMOVED text on the undo stack /
  INSERTED text on redo (each string charged to the one entry that alone
  holds it), re-stamped when a step changes stacks. `UndoDepth` counts the
  open step, so settling never moves it (the workspace-edit journal reads
  it). Same-shape hunks patch the buffer in place; others rebuild once.
  Checked: `TestUndoDepth_BigFileKeepsTheWholeHistory` (300 line inserts
  in a 20k-line file) FAILS on the old code — 24 steps survive at the top,
  103 at the end — and keeps all 300 in both places now, unwinding to the
  exact file; `TestStepCost_IndependentOfFileSizeAndPosition` (one
  inserted line costs the same in 10 and 100k lines, top or end);
  `TestApplyHunks_RoundTripsRandomEdits` (2000 random edit sets, forward
  and backward, in-place and rebuild paths);
  `TestLineHunks_ShiftedMiddleUsesTheDiffer`,
  `TestUndo_ScatteredMultiEditIsOneCheapStep`,
  `TestSettle_UnannouncedChangeIsItsOwnStep`,
  `TestUndo_RefusesAStepThatDoesNotFit`, `TestUndoHunks_DoNotAliasTheBuffer`.
  Probe before the change (400 structural edits): 6k lines 71 top / 335
  end, 50k 8 / 41, 200k 2 / 10. One app fixture
  (`TestCompareRevertHunk_RestoresTheSavedCopy`) wrote `Buffer.Lines`
  directly — an unannounced change, now its own step — and edits through
  `ApplyMultiEdit` instead. Real binary (run-ced, a 20k-line file): 60
  Enters near the top, then 60 `Esc u` → back to the original line count,
  clean, disk untouched (the old code kept ~24 of those steps).

- closed 2026-11-10, `2026-1110-1909-n127-git-status-off-loop` —
  **N-127** the git status snapshot is off the main loop and two forks
  instead of six. (a) `refreshGitStatus` launches ONE coalesced
  goroutine (gitsnapshot.go: `flightSeq`, `rerun`, a launch `seq` so only
  the latest answer applies, a 30s `gitSnapshotStale` relaunch so a
  dropped event can't wedge it) and applies on `gitStatusEvent`; the
  inline `refreshGitStatusNow` / `refreshTreeAfterGit` stays only where
  the next line reads the snapshot (`handleGitCmdDone`'s onOK hooks, the
  conflict stop hook). A directly built App keeps snapshots inline
  (`gitSnap.async` off; `New` sets it). (b) `rev-parse --show-toplevel
  --absolute-git-dir --glob=refs/stas[h]` + `status --porcelain=v2
  --branch -z` (`parsePorcelainV2`); the stash rides rev-parse because
  v2's `# stash` header needs git 2.35 (Ubuntu 22.04 has 2.34); a gone
  upstream (no `# branch.ab`) still reads as none; detached HEAD pays
  one `rev-parse --short`. The git panel takes its rows from the
  snapshot (`setGitPanelFiles`) and its own read shares the parser; v1
  helpers retired (`loadGitTracking`, `loadGitHasStash`,
  `parsePorcelain`, `unquotePath` …). (c) user's choice: SLOWER while
  unfocused, not stopped — cats and tmux report per-pane focus, so an
  unfocused pane beside an agent is still watched: 30s after CSI O,
  focus-in (or a key / button press) refreshes at once and restores 10s
  (tickpace.go). (d) the tick re-diffs an open file only when the file or
  `.git/index` stamp moved (`diffStamp`, `editor.RacyGranule`). Measured
  on ced's repo: `loadGitStatus` 190 → 69 ms, the tick's main-loop time
  192 ms → 0.29 ms. Checked: `TestGitCmdDone_HooksSeeTheCommandsResultWhileAsync`
  and `TestRequestOpenTabDiffs_SkipsWhenFileAndIndexUnchanged` seen
  failing with their fix removed; `TestLoadGitStatus_PanelCodesMatchPorcelainV1`
  (parity with v1 on a real repo); real binary (run-ced): `main ↑1` and
  the panel rows at startup, a file made while unfocused shown on CSI I
  (control without it: not shown), gutter mark on open. Raised N-140,
  N-141.

- closed 2026-11-10, `2026-1110-1813-n114-non-utf8-cp1252` —
  **N-114** a file whose bytes aren't valid UTF-8 is held as
  WINDOWS-1252 (decided: Vim's model, over a read-only stopgap and over
  byte escapes) and written back the same way. New
  `internal/editor/encoding.go`: `readTextFile` asks `utf8.Valid` once
  and sets `Tab.Encoding = "cp1252"`; the WHATWG table maps all 256
  bytes to distinct runes (the five undefined ones → their C1 runes), so
  any byte string round-trips — Shift-JIS and stray bytes show as
  mojibake but cannot be damaged. `encode` re-encodes; a rune the code
  page lacks makes Save / `EncodedBytes` return `*UnencodableError`
  (line, rune), writing nothing. App (`internal/app/encoding.go`): an
  explicit save (saveTabAt, Save & close) turns it into "Save as UTF-8?"
  (user's choice over Vim's plain refusal) whose Yes converts and
  re-runs the gesture; auto-save skips silently; copy / Copy to… refuse
  naming the file. ≡ File "Convert file to UTF-8…" and a status segment
  ` · cp1252` (red `cp1252 ✗` badge while unencodable, N-136's half)
  open the same confirm; `ConvertToUTF8` is no undo step and calls
  `ForgetSavedText`. The other readers read the tab's way: gutter-diff
  hunk lines (`decodeDiffLine`: a revert of a removed Latin-1 line wrote
  git's raw byte), blame's `--contents` (`blameContents`), the compare
  panel's disk side, the agent's reads, reference context, and project
  search (accent queries match, replace columns line up). The in-process
  formatter refuses non-UTF-8. Render paints C0 / DEL / C1 controls as
  one-cell stand-ins (`␛`, `▯`) — U+0090 / U+009D are DCS / OSC in 8-bit
  form. README: Features bullet, `### Files that aren't UTF-8`, the ≡
  row; menu pins +1 row (210 / 252 / `[2, 5, 249]`). Checked: the
  reproduction `TestSave_EditedLatin1LineKeepsItsBytes` FAILS on the old
  code ("caf\uFFFD oneX") and passes; `TestCP1252_EveryByteRoundTrips`,
  `TestSave_AnyBytesRoundTripAroundAnEdit`, `TestRevertHunk_CP1252…`,
  `TestBlameContents_…` (real git), `TestStatusAlertStyle_ReadsOnEveryBuiltin`
  (caught liftToContrast pushing BG toward white on a mid-tone red:
  3.4:1 on gruvbox-dark; the badge now takes the better of the theme's
  two inks, else black / white). Real binary (run-ced): ` · cp1252`, then
  `cp1252 ✗` after typing `→`; `Esc s` asked (the first wording was
  elided by the 54-cell confirm, now pinned by
  `TestUTF8Questions_FitTheConfirm`); No left `e9`; Yes wrote `c3 a9` /
  `e2 86 92`; a plain edit + save kept `e9`. Not seen in a real
  terminal: the badge colours and the `␛` / `▯` glyphs.

- closed 2026-11-10, `2026-1110-1723-audit-wave1-data-safety` —
  **N-120** config.json is read per key (`decodeFileFormat`,
  userconfig.go): a bad value keeps that key's default and is named in
  the error ("2 bad values: …"), every good key still applies; JSON
  `true`/`false` mean on/off and a JSON number works for autosavedelay.
  Only a file that is not JSON at all loads as defaults. README notes
  both. The error is still FLASHED at startup — holding it for a ≡ label
  waits on N-135's "Open config.json" row. Checked:
  `TestLoad_OneBadValueKeepsTheRest`, `…_AcceptsJSONBooleans`,
  `…_WrongShapeIsAPerKeyError`, `…_KeysMatchCaseInsensitively`.
- closed 2026-11-10, `2026-1110-1723-audit-wave1-data-safety` —
  **N-119** every state.json write is a read-modify-write
  (`session.Update`), so an instance changes only its own root and the
  last one to quit no longer erases the others. A corrupt file is moved
  to `state.json.bad` (one slot) before anything is written, and the
  startup flash says so; a READ error writes nothing. `Save` uses a
  unique `CreateTemp` name. App: `updateSessionStore` applies the same
  fn to the in-memory store and the file (Touch, Record, the recent-list
  prune); `saveToolLayout` goes through Update too. Unlocked by design:
  two writes in the same millisecond can still lose one. Checked:
  `TestRecordSession_TwoInstancesKeepEachOthersEntries`,
  `TestLoadSessionStore_CorruptFileIsSetAsideNotOverwritten`,
  `TestUpdate_*`, `TestSave_ConcurrentWritersNeverShareATemp`.
- closed 2026-11-10, `2026-1110-1723-audit-wave1-data-safety` —
  **N-117** change detection is `Tab.DiskChanged` (editor/diskstamp.go):
  an (mtime, size, inode) stamp where ANY difference counts, then a
  sha256 of the raw bytes so a touch is not a change (the new stamp is
  adopted). A stamp younger than `racyGranule` (2s) is content-checked
  even when it matches — git's "racily clean" rule — which catches a
  same-size, same-granule rewrite; the reads stop once the stamp ages
  (cost: one confirming read + hash per save, on the next tick).
  `readTextFile` stats BEFORE the read and returns stamp + sum; Save
  records the written file's own stat from the handle
  (`writeFileAtomic`). Watcher, both save guards (`diskChangedUnderTab`),
  the conflict record's "new news" and the workspace-edit guard all use
  it; Keep mine / formatter-under-dirty adopt via `AdoptDisk`; a rename
  keeps the stamp. `Tab.Mtime` stays as a read-only mirror. Inode read
  by reflection, so internal/editor still builds without
  `syscall.Stat_t`. Not changed: the workspace-edit undo journal's own
  mtime check (workspaceedit.go `wsUndoValid`). Checked:
  `TestDiskChanged_*`, `TestReconcile_BackdatedWriteReloadsCleanTab`,
  `TestSaveGuard_BlocksOverABackdatedWrite`,
  `TestHandleAutoSave_TouchIsNotAConflict`.
- closed 2026-11-10, `2026-1110-1723-audit-wave1-data-safety` —
  **N-116** one formatter run per path (`formatClaim`, format.go): a
  request mid-run folds into the run's rerun flag (loud if any folded
  request was explicit). The done-event carries `seq` + the claim-time
  `EditRev`; the handler drops a non-matching seq, and a clean tab whose
  EditRev moved is NOT adopted — the buffer (the newer save) goes back
  on disk and the queued rerun formats it. A run older than
  `formatRunStale` (2m) is presumed lost and superseded, so one dropped
  event (N-124) can't block a file's formatting for the session.
  Checked: `TestHandleFormatDone_StaleRunDoesNotSwapANewerSave` (the
  reproduction, real in-process JSON rerun), `TestFormatClaim_*`,
  `TestFormatRerun_QueuedRequestStartsAfterSettle`.
- closed 2026-11-10, `2026-1110-1723-audit-wave1-data-safety` —
  **N-115** `WriteFileAtomic` falls back to an in-place write ONLY when
  the temp file is refused for permission (EACCES / EPERM / EROFS,
  `tempRefusedByPermission`); ENOSPC and the rest return the error with
  the original untouched. The fallback (`writeInPlace`) no longer
  truncates first: WriteAt, then Truncate to length, then Sync.
  `createTemp` is a test seam. Checked:
  `TestWriteFileAtomic_FullDiskLeavesTheOriginal`,
  `TestSave_FullDiskKeepsTheTabDirty`, `TestWriteInPlace_ShrinksAndGrows`.
- closed 2026-11-10, `2026-1110-1723-audit-wave1-data-safety` —
  **N-113** Undo / Redo / Revert set Dirty against the LAST-SAVED text
  (`savedLines`, undo.go), set by initUndo (read), Save and ReloadAsEdit
  (`markSaved`, a header copy). The disk holding text the tab never saw
  — deleted file, formatter under a dirty buffer, Keep mine — calls
  `ForgetSavedText`, after which no undo state reads clean until the
  next save. Checked: `TestUndo_AfterSaveBackToOpenedTextIsDirty` (the
  reproduction), `TestRedo_BackToSavedTextIsClean`,
  `TestRevertFile_AfterSaveIsDirty`, the three app twins in
  reconcile_test.go.
- closed 2026-11-10, `2026-1110-1723-audit-wave1-data-safety` —
  **N-125** a key handled while `pasting` never paints (`deferFrame`,
  inputburst.go); the start and end markers (EventPaste) and any
  non-key event mid-paste still do. Checked:
  `TestDeferFrame_PasteContentNeverPaints` (400 runes: 402 frames
  before, 2 after), `TestDeferFrame_NonKeyEventsMidPastePaint`.
- closed 2026-11-06, `2026-1106-1153-n111-git-log-remote-checkout` —
  **N-111** the git log's scope picker now checks out a viewed
  remote-tracking branch (`gitLogScopeRemoteCheckout`, gitlogscope.go).
  `loadGitLogRefs` adds `%(upstream)`, so the picker's single fork tells
  it which local branch already tracks the ref. Rows: "Check out <local>
  (tracks origin/x)" when one does (preferring the same name; no row
  when you're on it), "Check out as local x" (`switch --create=x --track
  refs/remotes/origin/x`) when the name is free, and "Check out as local
  branch…" (a prompt seeded `origin-x`) when an unrelated local `x`
  exists. Every variant puts the scope back on HEAD, because the remote
  ref never gets your next commits. Decided: the scope stays
  session-only, not in `session.Entry`, because it is a view rather than
  a setting (reason in the file header). Checked:
  `TestGitLogScopeRemoteCheckout_Cases`,
  `…_CreatesTrackingBranch`, `…_CollisionPrompts` (real git),
  `TestParseGitLogRefs_ReadsUpstream`, `TestGitLogTrackArgs`,
  `TestGitLogRemoteLocalName`.
- closed 2026-11-06, `2026-1106-1114-n110-n101-alt-chords-tsc-lsp` —
  **N-112** a failed restart now explains itself. ≡ Code "Restart
  language server" arms `lspServer.explainStart` (lsprestart.go) before
  `lspEnsureStarted`. The two start-failure posts in `lspEnsureStarted`
  put the error on `lspExitEvent.err`. `handleLSPExit` answers the
  err-carrying report (the read loop's bare report, which can land
  first, neither flashes nor uses up the flag) through
  `explainLSPStartFailure`: a flash plus an info modal with the whole
  reason, wrapped to the modal; it declines an open modal or ≡ menu.
  `lspStartReason` peels `lsp: initialize: … (code N)` and
  vscode-languageserver's "Request initialize failed with message: ",
  and spells paths under the root relative. A start from opening a file
  stays silent. Decided: the modal on top of the flash, because tsls's
  sentence is ~170 cells with the key words at the end (cut at 160
  columns in the real binary), the failed-git-command rule. Checked:
  `TestMenuRestartLSP_FailedHandshakeExplainsItself`,
  `TestLSPStartFailure_SilentWithoutTheRow`, `TestLSPStartReason`,
  `TestExplainLSPStartFailure_DeclinesABusyScreen`; full suite with
  -race; in the real binary (run-ced, tsls 6.0.3 over a TypeScript 7
  workspace) opening a.ts showed nothing, and the row brought up
  "typescript-language-server failed to start" with "…provides no
  tsserver.js. No other valid TypeScript installation was found.
  Exiting." in full.

- closed 2026-11-06, `2026-1106-1114-n110-n101-alt-chords-tsc-lsp` —
  **N-110** the in-surface Alt chords are pinned. Every keyboard-owning
  surface that answers Alt+<letter> now has ONE table, `altChords`
  (altchords.go: `altChord{key, run}`, `altChordRune`, `fireAltChord`,
  first match wins), and its handleKey dispatches THROUGH it, so the list
  a test reads is the list a key reaches: the prompt (extras, then the
  `×` clear chord; `fireExtraKey` folded in), the find bar
  (`findBarAltChords`), the cherry-pick dialog, the change view and a
  picker's ⧉ headings (`runHeadingCopy` folded in). No behaviour changed:
  unbound Alt runes are swallowed or typed exactly where they were.
  README gained `#### Alt chords inside dialogs` under Hotkeys, pinned
  both ways by `TestREADME_AltChordTableListsEveryChord` over the
  `altChordSurfaces` fixture (find bar, find prompts, commit message,
  GoNotes title, label bookmark, add to favorites, cherry-pick, change
  view, Recent folders / locations), plus
  `TestAltChords_NoSurfaceBindsAKeyTwice`. Checked: a dropped row and a
  bogus row both fail the pin; full suite with -race green; in the real
  binary (run-ced) Alt+c took the bar from "1 of 4" to "1 of 2" and
  Alt+x emptied the Find all prompt.

- closed 2026-11-04, `2026-1104-1610-n067-sql-formatter-real-run` —
  **N-087** drag-select now works in every diff pane. The compare panel
  and the git panel's diff join through a small registry,
  `diffSelSurfaces` (diffselect.go: drag mode, pane, lines, rows, paint),
  so app.go's drag / release / Esc / outside press / ⌘C are one loop
  each (`diffSelDrag`, `diffSelRelease`, `diffSelClearAll`,
  `diffSelClearOutside`, `diffSelLive`); the git log keeps its older
  wiring. Each pane's paint geometry is ONE method its draw uses too
  (`comparePaint`, `gitPanelDiffPaint`). The cherry-pick preview runs the
  drag inside its modal (`selecting`, `diffPaint`, ⌘C in its handleKey),
  since a modal owns its mouse. Chips keep winning: the compare `[↺]` is
  checked before arming, and the git panel asks `gitPanelHunkChipHit`
  before its click. Real binary: a scripted SGR drag across the git
  panel diff flashed "3 lines copied". Tests:
  `TestCompareSel_DragCopiesOnRelease`,
  `TestGitPanelSel_DragCopiesAndChipsStillWin`,
  `TestDiffSel_PressElsewhereAndCmdC`,
  `TestCherryPickDiffSel_DragCopiesInsideTheDialog`. The real-mouse /
  OSC 52 hand check joined N-086.

- closed 2026-11-04, `2026-1104-1530-n108-n110-ctx-splits-readme-pins` —
  **N-108** the tree, tab and editor right-click menus carry dotted
  splits between their runs. A ROW KIND (`split: true` on
  `editorContextItem` / `contextItem`), not the ≡ menu's `splitAbove`
  flag: it keeps `ctxScroll`'s one-screen-row-per-item mapping, so
  pointer, reveal, offset and every opener's height are untouched. Split
  rows are never hovered, the arrows skip them (the tree's arrows gained
  `step`), a click on one leaves the popup up; `drawCtxSplit` paints the
  ≡ menu's `┄` in `menuSplitColor`. Builders put a split at every run
  boundary and finish with `trimCtxSplits` (no leading / trailing /
  doubled split). Runs: tree — make/find here · change the entry · copy
  · copy its name · how it's drawn · collect it (marks, favorites, tab
  group) · take it outside; tab — look · change · place · copy · close;
  editor — conflict · symbol · text · splits · hand the selection off ·
  drawing · places · repo. Seen in the real binary (run-ced, a right-click
  on a tree folder). Tests: `TestTrimCtxSplits`,
  `TestEditorContext_SplitRowsAreInert`, `TestTreeContext_SplitRowsAreInert`;
  the exact-list pins gained `""` split cells.

- closed 2026-11-04, `2026-1104-1442-n102-n093-return-hints-modal-replaced` —
  **N-093** a modal-level "being replaced" hook: `replacedModal`
  (modal.go), called by `closeAllModals` with the slot ALREADY cleared,
  so it runs once and never for a modal's own exits (each clears the
  slot first). The live Find-all prompt treats it as a cancel
  (`promptModal.replaced` → `onCancel` → view + find state back, as Esc);
  the unpinned Find-all list treats it as an accept (caret stays on the
  preview, tint handed back via `restoreFind`). Pinned by
  `TestFindAllLive_ReplacedRestoresViewAndFindState`,
  `TestFindAll_ReplacedHandsBackTheTint` and the contract test
  `TestCloseAllModals_TellsADisplacedModal` — all three seen failing
  without the hook. CLAUDE.md's single-modal rule records it.

- closed 2026-11-04, `2026-1104-1442-n102-n093-return-hints-modal-replaced` —
  **N-102** a type hint anchored just past `)` (spaces skipped,
  `inlayAfterCloseParen`) is a RETURN type and reads `-> T`
  (`inlayReturnPart`, lspinlay.go); labels carrying their own arrow
  (basedpyright, clangd) pass through. Arrow over naming the function:
  arrow functions have no name beside their `(`, and it is the form two
  servers already send. Real binary with typescript-language-server
  5.3.0 + TS 5.9 (scratchpad install): `function greet(name: string,
  times: number) {  » -> string`, and the arrow function's line ends
  `· -> string` (was `» : string`). Pinned by
  `TestInlayNote_ReturnTypeAfterParenReadsAsAnArrow` and
  `TestInlayAfterCloseParen`.

- closed 2026-11-04, `2026-1104-1349-n107-n109-n097-subtle-floor-pathinside-draft-queue` —
  **N-097** a draft ask no longer overwrites a queued composer message:
  ✦ commit message, ✦ note title and Summarize (whose queued branch
  assigned too) REFUSE with "a chat message is waiting for <agent> to
  start — try again once it has sent" (`chatQueueBusyReason`,
  copilot_chat.go). Checked at every door: the ✦ buttons' pre-check
  (`commitDraftBlockedReason`, before the prompt closes, so its text
  survives), `gitPanelSuggestCommit`, `handleGitCommitDiff` again (the
  diff returns from a fork), `noteSuggestTitle`, `menuSummarize` (before
  the attach). The converse is closed too: Enter refuses to APPEND to a
  queued CLAIMED draft (`chatQueueHoldsDraft`) and keeps the composer
  text, since the mixed answer would be pre-filled as the draft. Five
  tests, each seen failing on the old code.

- closed 2026-11-04, `2026-1104-1349-n107-n109-n097-subtle-floor-pathinside-draft-queue` —
  **N-109** `relEscapes(rel)` (gitstatus.go, beside `pathInside`) is
  now the one "does this Rel answer leave its base?" test: exactly `..`
  or a `..` + separator prefix, so a child named `..x` is inside.
  `pathInside` and the nine other sites asking the same question of a
  Rel answer (runexec, zipops, gitopstate, tabgroups, projectsearch ×2,
  recentlocations, tabbar, finder) go through it. Cases added to
  `TestPathInside` (`/foo/..x` inside, `/..foo` not) plus a
  `TestRelEscapes` table.

- closed 2026-11-04, `2026-1104-1349-n107-n109-n097-subtle-floor-pathinside-draft-queue` —
  **N-107** fixed in the theme, not per surface: `ToTheme` floors
  `Theme.Subtle` against LineHL (`subtleInk`, palette.go) at
  `minSubtleContrast` 1.12 — just under the faintest built-in frame that
  reads (dark-city, 1.13), so only a collapsed `line` == `line-hl`
  moves; user themes get the same guard. cool-blue's frames go from
  `#3b4252` on `#3b4252` (1.00:1) to `#4f5563` (seen in run-ced's HTML
  capture of the palette on cool-blue). Pinned by
  `TestToTheme_SubtleStandsOffLineHLOnEveryBuiltin` (fails without the
  floor), `…FloorLeavesReadableThemesAlone` (the other nine keep their
  stated `line` exactly) and `TestSubtleInk_LiftsACollapsedLineOnLightAndDark`.

- closed 2026-11-04, `2026-1104-1308-n080-n098-n089-label-plural-cmd-o` —
  **N-098** cats `3f77564`: `"KeyO"` is in `CMD_TO_PANE`, so ⌘O (Open
  file…) reaches a kitty-protocol pane in browser-cats and the mac app; a
  shell pane fails the gate and keeps the browser's chord. The cost was
  weighed in 20-keys.js on ⌘L's precedent: File ▸ Open File, only while a
  kitty pane has focus; the mac app loses nothing (catapp's menus claim
  no ⌘O). The help row names ⌘O (cmdhelp.test.mjs, N-089, enforces it);
  cmdarrows.test.mjs pins both halves of the gate, the encoder test the
  bytes (CSI 111;9u). metakeys.go and CLAUDE.md no longer call ⌘O dark
  in cats. Whether Chrome hands the keydown over is N-100's hand check.

- closed 2026-11-04, `2026-1104-1308-n080-n098-n089-label-plural-cmd-o` —
  **N-089** cats `abacc56`: the help overlay's "sent to an editor pane,
  not the browser" row (`32-help.js`) now lists ⌘A and ⌘X, and
  `cmdhelp.test.mjs` pins it to `CMD_TO_PANE` BOTH ways (every forwarded
  chord named; every named chord forwarded, ⌘C / ⌘Z excepted as the
  fall-through pair). The set is lifted with its value, so a new entry
  fails `make jstest` until the row lists it — the drift can't recur.
  Seen failing on the old row (⌘A, ⌘X missing), passing on the new.

- closed 2026-11-04, `2026-1104-1308-n080-n098-n089-label-plural-cmd-o` —
  **N-080** `summarizeLabel` counts through `plural`, so a one-line
  selection reads "Summarize selection (1 line)…" on the ≡ AI row and
  the editor right-click row alike (one label function). Pinned by a
  one-line case in `TestSummarizeLabel_NamesWhatItCovers`.

- closed 2026-11-03, `2026-1103-1952-n068-pgsql-live-validation` —
  **N-068** `.pgsql` / `.psql` files are now validated live (◇ + caret
  note); `.sql` stays formatted-only. Still ONE kind (`kindSQL`): the
  dialect is asked only by the validator, via `sqlDialectKnown`
  (kinds.go). The check (format/sqlvalidate.go) is formatSQL's front half
  — `lexSQL` + `matchSQLParens` — so the underline and Format's refusal
  give the same message at the same place
  (`TestValidateSQL_AgreesWithTheFormatter`); a lex error hides the paren
  check (one problem). ≡ "Validate file" on a .sql file now flashes the
  dialect reason and names .pgsql (`format.NotValidatedReason`) instead
  of "ced checks JSON and CSV". Checked in the real binary with run-ced:
  the same text is marked in fn.pgsql, quiet in dump.sql.

- closed 2026-11-03, `2026-1103-1906-n003-readme-pins` —
  **N-003** the README is now pinned to the code, both ways (a row
  missing, or a row naming something gone), through one parser,
  `internal/readme` (sections, pipe tables, code spans; fences opaque).
  New README surfaces, each with its test: `### The ≡ menu, row by row`
  (`TestREADME_MenuReferenceListsEveryRow`, app_test.go — every
  builtinMenuGroups row in its section's `####` table, dynamic labels
  resolved on a test App and matched against `<…>` forms, Key = the
  menu's hint); the `Tool window` table in `### Tool windows`
  (`TestREADME_ToolWindowTableListsEveryTool` — title + default edge);
  `## Configuration (config.json)` (`TestREADME_ConfigTableListsEveryKey`,
  userconfig_test.go — every `fileFormat` tag). 94 of ~190 ≡ rows and 9
  of 25 config keys had been documented nowhere. Fixed on the way: the
  Themes section named the palette `Esc-a` (it is `Esc k`). Context
  menus and ⌘ chords raised as **N-110**.

- closed 2026-10-31, `2026-1031-1737-n099-outside-root-active-folder` —
  **N-099** the guard moved INTO `openFile`: `adoptFileFolder` (app.go)
  is the one gate for "a file's folder becomes active", and session
  restore goes through it too (a session ending on a GOROOT tab armed
  the folder verbs the same way). Inside = lexically under the root
  first (an in-tree symlinked folder still counts), else EvalSymlinks on
  both sides with the answer RE-SPELLED under the root
  (`projectFolderFor`), so a resolved spelling of the root never reads
  as a subfolder. `openFileAnywhere` deleted; Open file… calls plain
  `openFile`. Pinned by `TestOpenFile_OutsideRootKeepsActiveFolder`,
  `TestLSPJumpTo_OutsideRootLeavesFolderVerbsDark`,
  `TestOpenFile_ResolvedSpellingAdoptsTheTreesSpelling`,
  `TestProjectFolderFor_Cases`,
  `TestRestoreSession_OutsideActiveTabKeepsTheRootFolder`.

- closed 2026-10-28, `2026-1028-1614-n016-python-inlay-hints-premise` —
  **N-016** premise false, nothing to switch on. Run against the real
  servers: pyright 1.1.414 has no `textDocument/inlayHint` at all
  (Pylance-only), pylsp 1.15.0 neither, and basedpyright 1.40.2 ships
  hints ON and answers them through ced's handshake unchanged. The `{}`
  auto-responder never even comes into play: ced declares no
  `workspace.configuration`, so none of gopls, pyright, basedpyright,
  pylsp or typescript-language-server sends that request. The comments
  claiming "gopls blocks on it" now say the branch is defensive. The run
  surfaced one defect, fixed: basedpyright's keyword-argument labels
  rendered as `name= "hi"`, now `name="hi"` (`inlayParamPart`,
  `TestInlayNote_KeywordArgumentLabelsTakeNoSpace`).

- closed 2026-10-25, `2026-1025-2252-n092-n091-find-all-picks-and-doors` —
  **N-092** keyboard walking now counts as choosing a row, the same as a
  click: ↑↓ / PgUp / PgDn / Home / End set `findAllModal.picked` (renamed
  from `clicked`) at the gestures, not in `selectRow`, so the open's
  nearest-hit preview, ⟳ and dismissals don't. Esc after a pick stays;
  `↺ revert loc` / `r` is the way back. Pinned by
  `TestFindAll_ArrowWalkPicksTheRow`, `TestFindAll_EscWithoutAPickRestores`,
  `TestFindAll_RerunAndDismissDoNotPick`.
- closed 2026-10-25, `2026-1025-2252-n092-n091-find-all-picks-and-doors` —
  **N-091** ⟳ got the in-list key `a` ("again"; `r` is revert), named in
  the widest footer hint and its button tip. The pinned panel's ↺ got a
  ≡ Find row, "Find all: revert location" (`menuFindAllRevert`: restores,
  leaves the panel up; with no list it flashes why), which the pinned
  ↺'s tip names. Menu pins moved to 206 rows / height 212 / dividers
  `[2, 5, 209]`. Pinned ⟳ ◆ ✕ stay mouse-only by design (the pinned
  panel is mouse-driven).

- closed 2026-10-22, `2026-1022-1954-n085-word-diff-emphasis` —
  **N-085** side-by-side diffs now emphasise the changed words of each
  paired row on both sides. `diff.Words` (internal/diff/words.go) runs
  the package's own patience differ over word tokens — no second
  algorithm; pairs sharing less than half the longer line are left
  plain, spans separated only by whitespace merge, and under ignore
  whitespace a spacing-only token is never lit. Lazy per row, cached on
  the `diffPane`; fill = the side's colour at 35% over the background,
  text lifted to 4.5:1, checked on every builtin. The change view
  (hunkview.go) has its own painter and is not covered.

- closed 2026-10-22, `2026-1022-1207-n083-find-prompt-chips` —
  **N-083** the three text-find prompts now carry `[case: …]` (alt+c)
  and `[word: …]` (alt+w) beside `[regex: …]` (alt+r) — the bar's own
  chords, flipping the App's toggles. Regex stays rightmost and is the
  last chip dropped on a narrow terminal; chip widths are exact so all
  three fit 80 columns (the prompt grows to 79,
  `TestFindPrompt_AllChipsFitEightyColumns`). The hint names all three
  keys; the prompt's hint row is now clipped at the border
  (`TestPromptDraw_ClipsALongHint`), which also fixes a deep folder path
  in "Find all in folder" painting across the frame.

- closed 2026-10-20, `2026-1020-1913-n076-new-branch-row` —
  **N-076** the Switch branch picker (≡ Git row and the status bar's
  branch label) now leads with "+ New branch…" (`newBranchRowLabel`,
  runs `menuGitNewBranch`). The picker always opens, so a one-branch
  repo gets that row instead of the "No other branches" flash
  (`TestMenuGitSwitchBranch_OneBranchOffersNewBranch`). The row is the
  initial highlight, so Enter on an unfiltered list now creates rather
  than switches.

- closed 2026-10-18, `2026-1018-2021-n072-palette-hides-scattered` —
  **N-072** palette yes, completion no. Measured over the ≡ menu's 178
  labels: under a real word the scattered tail was unrelated rows ("ref"
  → 1 hit + 20 others, "git" 7 + 16, "line" 7 + 16), so the palette
  (every `openPicker` list) now drops scattered rows when a contiguous
  one exists (`dropScatteredMatches`), and `paneCount` counts the same
  way. New `finder.IsContiguous` is the shared tier check. Completion
  keeps them: servers return camel-hump matches on purpose ("nt" →
  NewTab) that a stray contiguous hit would hide.

- closed 2026-10-14, `2026-1014-1447-n042-tab-group-colours` —
  **N-042** both extras. Group menu (and the ≡
  *Tab groups…* picker, which shows the same rows) gains *Change colour…*
  (`pickTabGroupColor`): the six syntax hues, each row with a swatch
  (new `paletteItem.swatch`), "current" and "used by <group>" marked,
  stored as the index so it follows theme switches and the session.
  Members' underline takes the group colour (SGR 58) only when
  `undercolor.go` vouches for the terminal: an env ALLOWLIST where the
  innermost multiplexer decides (screen → no; tmux only with
  TERM_PROGRAM=tmux; Zellij; cats by CATS_ENV), then TERM_PROGRAM /
  TERM / terminal-specific vars, VTE ≥ 0.52. List from a Sept 2026
  review of terminals' SGR parsers (vim PR #21412). `"underlinecolor"`
  auto/on/off overrides (ssh hides most evidence). Also fixed: the
  member underline broke under the file icon. Real binary checked via
  a raw byte dump of the capture tool: on/auto-in-cats emit
  `58:2::r:g:b` matching the chip, off/auto-without-evidence emit none;
  not checked by eye in other terminals.

- closed 2026-10-13, `2026-1013-1525-retire-release-pipeline` — **N-009** moot. The
  download-summary note about Homebrew installs is true for every GitHub
  Release that exists (all are v0.2.0 or older), and no more will ship
  now that the pipeline is retired (N-001 → Non-goals).

- closed 2026-10-13, `2026-1013-1326-n064-git-log-merge-picks` —
  **N-064** the log rows now carry `Merge` (parent count from `%P` in
  `gitLogFormat`), and both single-commit verbs plus the tick set add
  `-m 1` only when a merge is in the command (cherry-pick through
  `cherryPickArgs`' `mainline`, revert through `gitLogRevertArgs`). The
  confirm gains a line naming the choice (`gitLogMergeNote`: "replays" /
  "undoes what it merged in (-m 1)"). Pinned against real git by
  `TestGitLogActions_MergeEndToEnd` (pick onto main, revert on topic) and
  `TestGitLogTicks_SetWithAMergeEndToEnd`; not driven in the real binary.

- closed 2026-10-13, `2026-1013-1242-n051-cherry-pick-merges-diff-preview` —
  **N-051** both remaining extras. MERGES are
  listed (`⑂`) and picked against their first parent: `-m 1` is always
  the answer (the merge's own contribution to the source branch; `-m 2`
  replays the branch against what it merged and is left to the terminal),
  and it rides in the SAME `git cherry-pick` as non-merge picks — git
  ≥ 2.21 picks a non-merge under `-m 1` unchanged (checked against git
  2.54 by hand and by `TestCherryPick_MergeEndToEnd`). A merge that only
  brings in what HEAD has ("merge main into feature") is shown `[=]` and
  refused — git would stop the sequence on it as an empty pick. Git <
  2.31 falls back to the merge-free listing with "merges hidden" in the
  summary. DIFF PREVIEW: `alt+d` / the detail row's `▸ diff` toggle opens
  a pane inside the dialog (cherrypickdiff.go) that follows the
  highlight — message, stat, patch (first-parent for a merge), cached by
  hash, Alt/Shift+arrows and the wheel scroll it. Checked in the real
  binary (`run-ced`). Raised N-064 (the git log panel's merge picks).

- closed 2026-10-11, `2026-1011-2210-validate-n059-n056-n060-n061-n013-real-binary` —
  **N-061** checked in the real binary (`run-ced`, SGR motion reports):
  with no pointer the receipt is gone by 8.5s; with the pointer resting
  inside it is still up at 9.5s; after leaving at 3s it is still up 5s
  later and gone 8.5s later (a full 7s re-arm on leave).

- closed 2026-10-11, `2026-1011-2210-validate-n059-n056-n060-n061-n013-real-binary` —
  **N-060** checked in the real binary (`run-ced`, a repo with a bare
  remote and upstream): a commit from the git panel's Actions ▾ shows
  the receipt with `[ Push main… ]` under the message; a click on it
  opens the Push dialog for `main → origin/main`; with the receipt up,
  `Esc p` dismisses it AND opens the finder (the key is not eaten).

- closed 2026-10-11, `2026-1011-2210-validate-n059-n056-n060-n061-n013-real-binary` —
  **N-063** (raised and fixed in the same session, found by N-056's
  check) the search-history dropdown clipped Copy to… destinations at
  the END, so two folders under one long parent drew as identical rows.
  `histDropLabel` (searchhistory.go) clips destinations from the front
  (`chatFitPath`), searches and command templates still at the end.
  Pinned by `TestHistDropLabel_DestinationsKeepTheirTail`; re-checked in
  the real binary (`…/v56dest/two`, `…/v56dest/one`).

- closed 2026-10-11, `2026-1011-2210-validate-n059-n056-n060-n061-n013-real-binary` —
  **N-056** checked in the real binary in a git repo (`run-ced`, four
  restarts): a copy records its destination in `.ced/history.bytdb`
  (the database ignored by the `.ced/.gitignore` it writes; only that
  file shows as untracked, by design); the next process seeds the field
  with it; Up opens the dropdown listing both destinations, newest
  first; Delete forgets the highlighted one and the forgetting survives
  a restart (field then seeded with the survivor). The check found
  N-063, fixed alongside.

- closed 2026-10-11, `2026-1011-2210-validate-n059-n056-n060-n061-n013-real-binary` —
  **N-062** (raised and fixed in the same session, found by N-059's
  check) a COMBINED diff — the git panel's view of an unmerged file
  (`diff --cc`), and `git show` of a merge commit in the git log —
  expanded tabs one cell short: its two prefix columns were counted as
  one and code. `diffDisplayLineCols` + `diffPrefixColsAt` (gitpanel.go)
  read the column count off the hunk header's `@` run; both painters use
  them for rows holding a tab. Pinned by
  `TestDiffDisplayLineCols_CombinedDiff`; re-checked in the real binary.

- closed 2026-10-11, `2026-1011-2210-validate-n059-n056-n060-n061-n013-real-binary` —
  **N-059** hand check run in the real binary (`run-ced`, a scratch repo
  with tab-indented Go and a parked cherry-pick): the git panel diff of
  a modified Go file, a git log commit detail, and a Go conflict's
  Compare sides all draw one tab as 4 cells and two as 8. The check found
  N-062 (combined diffs one cell short), fixed alongside.

- closed 2026-10-11, `2026-1011-2152-n050-n053-n048-marker-size-scan-cache-log-ticks` —
  **N-048** the git log panel ticks several commits (leading-cell click,
  or Actions ▾ "Tick …") and cherry-picks them together: "Cherry-pick N
  ticked commits onto <branch>…" leads the Actions picker, confirms with
  the list, runs one `git cherry-pick` oldest first (order from a
  streamed `rev-list --topo-order` — fixed in `ea34914` after the
  end-to-end test caught a plain walk applying a same-second parent
  late). New gitlogticks.go; pinned by `TestGitLogTicks_CherryPickEndToEnd`
  (real repo, ticked newest first, lands oldest first), the parked-op
  refusal, the draw (✓ + "N ticked" title) and the row order tests.

- closed 2026-10-11, `2026-1011-2152-n050-n053-n048-marker-size-scan-cache-log-ticks` —
  **N-053** the Conflicts panel's refresh reuses a file's last disk scan
  while its size, nanosecond mtime and marker length are unchanged
  (`conflictCountCached`, `conflictPanelState.diskScans`, rebuilt from
  the unmerged set each refresh). The verbs that gate `git add` (Mark
  resolved, Stage all & continue) still read fresh via
  `conflictCountFor`. Pinned by `TestConflictPanel_DiskScanCachedByStat`
  (same-stat rewrite stays cached, the gate reads fresh, an mtime move
  rescans).

- closed 2026-10-11, `2026-1011-2152-n050-n053-n048-marker-size-scan-cache-log-ticks` —
  **N-050** the conflict grammar takes a marker length
  (`editor.ParseConflictsSized`, `Tab.SetConflictMarkerSize`; memo keyed
  on revision AND size). The git snapshot asks `git check-attr --stdin -z
  conflict-marker-size` for UNMERGED files only (no fork when nothing is
  conflicted), pushes the sizes onto open tabs and wireTab; the disk
  count and the picker's stage-row probe use the same size (the probe
  asks git live). Pinned by `TestConflictMarkerSize_RealRepo` (a real
  repo with `conflict-marker-size=10`), `TestParseConflictMarkerSizes`,
  and editor tests for sized parsing and the memo.

- closed 2026-10-11, `2026-1011-2142-n054-n036-n052-theme-counts-readme-leaders-conflicted-tabs` —
  **N-052** a conflicted (unmerged) file's TAB label is drawn in
  `theme.Error`, the tree's rule for the same file, active or not
  (`tabGitConflicted`, tabbar.go, reading `a.gitConflicted`). The colour
  sits on the label, not the marker slot, which keeps the disk state
  (⊘ / ⚠ / ●). Pinned by `TestDrawTabBar_ConflictedTabLabelIsError`.

- closed 2026-10-11, `2026-1011-2142-n054-n036-n052-theme-counts-readme-leaders-conflicted-tabs` —
  **N-036** the README hotkey table now lists all 20 missing top-level
  leaders (`Esc z/Z T , . b o O ~ v h H A g L S`, backtick, plus rows for the
  `Esc a` / `Esc x` / `Esc C` prefixes). `TestREADME_LeaderTableListsEveryBinding`
  (leader_test.go) fails when a binding in `leaderBindings()` or the
  static AI table has no row — it reported exactly those 20 before the
  README change.

- closed 2026-10-11, `2026-1011-2142-n054-n036-n052-theme-counts-readme-leaders-conflicted-tabs` —
  **N-054** the theme package's comments no longer state key counts
  ("the other twenty-nine", "thirty-five" — really 33 derived, 41 in
  all, counted from `derivations()`). Reworded count-free ("every other
  key", "the full palette", "forty-odd") in theme.go, palette.go,
  builtin.go, palette_test.go and load_test.go so the next derived key
  can't make them drift again. Theme tests pass.

- closed 2026-10-08, `2026-1008-1837-conflict-compare-sides` —
  **N-049** a conflict block's sides diff in the
  compare panel ("Compare sides": a lens button, a right-click row, ≡ Git
  "Compare conflict sides…"). The panel takes two arbitrary texts now
  (`compareTexts`); a diff3 block offers current ↔ incoming, base ↔
  current and base ↔ incoming. Not a 3-way merge editor — a unified diff
  of one pair at a time, with ⟳ re-reading the block and double-click
  landing on the buffer line.

- closed 2026-10-08, `2026-1008-1825-run-ced-palette-leader` —
  **N-041** the run-ced recipes open the palette with `{esc}k`, in
  SKILL.md and in the capture tool's `-help-script` text. "Leaders worth
  knowing" now says `k` palette, adds `?`, and warns that `a` is the AI
  namespace. Found while checking with the real binary: the theme-picker
  recipe's filter `theme` ranks "Reload themes" first, so its `{enter}`
  reloaded themes — now `theme:`. The `-help-script` ≡ menu example sent
  `{esc}{esc}` in one write (folds into Alt+Esc, opens nothing); it now
  splits the two Escs like SKILL.md's recipe. All three recipes re-run
  against `bin/ced`.

- closed 2026-10-08, `2026-1008-1815-context-menus-scroll` —
  **N-039** anchored context menus scroll when taller than the window.
  `editorContextModal` (editor, tab, tab-group, problems, git log,
  conflicts) and the tree's `contextModal` share `ctxScroll`
  (contextmenu.go): `placeContextSized` places by the CLIPPED height,
  ▲/▼ on the borders, wheel scrolls, arrows reveal, a press on a marked
  border pages. Premise corrected: ced draws nothing below `minHeight`
  (24), so the tab/tree menus fit today; the editor menu (conflict + cats
  + bookmark + search rows) is what actually overflowed.

- closed 2026-10-08, `2026-1008-1803-diag-note-off-switch` —
  **N-037** the caret-line diagnostic note has an off switch: ≡ View
  "Hide / Show diagnostic note" beside the inlay-hints row, persisted as
  `"diagnote"` (default on; `userconfig.SaveDiagNote`). Held inverted as
  `App.diagNoteOff` so tests that build App directly keep the note. The
  nit is fixed too: while the note is on, a press stamps the diag-tip
  pointer cell, so the click's release (a same-cell motion report) no
  longer arms a tooltip saying the same thing; while off, it still arms
  (the click's only answer). Menu pins re-pinned (174 actions, 197).
  Pinned by `TestDiagNote_OffSwitch`,
  `TestDiagNote_ClickReleaseArmsNoTooltipWhileOn`, `TestDiagNoteKey`.

- closed 2026-10-08, `2026-1008-1750-tab-menu-copy-to` —
  **N-055** the tab right-click menu has a "Copy to…" row, after Zip
  file (copy-it-out group). It acts IN PLACE on the clicked tab
  (`promptCopyTo` with that tab's path), so a background tab is copied
  without coming forward; an unsaved buffer is copied as shown, never
  saved. ≡ File "Copy file to…" is its twin. Order pin updated
  (`TestTabContext_RightClickOpensTheTabMenu`, CLAUDE.md); pinned by
  `TestTabContext_CopyToCopiesTheClickedTabInPlace`.

- closed 2026-10-08, `2026-1008-1737-popup-width-rule` —
  **N-058** checked: nothing overflowed. problems.go, gitlogactions.go,
  conflictpanel.go (and tabcontext.go, tabgroups.go, the editor menu)
  already grew to their widest label — `contextMenuWidth` was only the
  loop's floor; the one truly fixed popup, the preview's "Stop Preview"
  (contextmenu.go), fits it (12 + 6 ≤ 19). The seven hand copies of the
  sizing loop now share `contextMenuWidthForLabel` (modals.go) via
  `contextMenuWidthFor` / `editorContextMenuWidth`, the preview menu
  included, so they can't drift.

- closed 2026-10-03, `2026-1003-1533-change-bar-popup` —
  **N-046** CLAUDE.md's Commits rule now allows `Co-Authored-By: Claude`
  trailers (user's call); the "Generated with Claude Code" footer stays
  banned.

- closed 2026-10-03, `2026-1003-1222-wrapped-scroll-ceiling` —
  **N-045** wrapped scroll ceiling in rows: `MaxScroll` hands a wrapped
  tab to `maxScrollWrapped`, which walks up from EOF until
  `viewH - overscroll` display rows are counted (one row per line gives
  the old formula). Pinned by
  `TestSoftWrap_CaretBelowLineCeilingStaysOnScreen`.

- closed 2026-10-01, `2026-1001-0055-bookmark-labels` —
  **N-044** the four bookmark extras:
  - labels: `editor.Bookmark.Label` rides remap / restore / merge; ≡ Nav
    "Label bookmark…" (+ editor right-click twin on a bookmarked line),
    `[Clear name]` alt+c because a prompt drops an empty submit; shown in
    brackets in the picker and in Next/Prev's flash; stored as an
    omitempty `label` key (`history.MaxBookmarkLabel` 60 runes).
  - overflow: `offscreen.bookmarks`, POPUP ONLY — no colour (Accent
    already means the caret; any rank demotes a diagnostic).
  - "tree cut/paste MOVE": premise lapsed — ced has no move verb; the
    file clipboard only COPIES (`startPaste` → `copyTree`), and a copy
    rightly gets no bookmarks. Renames are the only in-editor move and
    were already re-keyed. A move made outside ced (shell `mv`,
    `git mv`) still leaves "(missing)" rows — unchanged by design.
  - `⚑` width: U+2691 is East-Asian-Width Neutral, not
    Emoji_Presentation; macOS libc `wcwidth` = 1, uniseg = 1 (2 only
    with VS16, which ced never emits). The real binary in a PTY (run-ced
    capture) lines `⚑   7` up with `    8`. Not checked: a GUI terminal
    whose font fallback draws the glyph wider than its cell — tmux and
    tcell lay out by wcwidth, so that would be a font overdraw, not a
    column shift.

- closed 2026-09-30, `2026-0930-1910-diagnostic-caret-note` —
  **N-012** the caret line's diagnostic is echoed as the caret moves,
  but END-OF-LINE (the inlay-note slot, in severity colour) rather than
  in the width-budgeted status bar: `diagnote.go`, `Tab.SetCaretNote`.
  Worst diagnostic + `(+N more)`, caret line only, shares
  `diagsAtCaret` with Esc-i.

- closed 2026-09-29, `2026-0929-1929-readme-recent-files-and-locations` —
  **N-029** README gains `### Recent files and recent locations`: both
  ≡ Nav pickers (the 5 + 10 lists, the `›` drill-in, reveal not re-root,
  what counts as a use), the "No file open" links, and where the history
  lives (`.ced/history.bytdb`, gitignored, repositories only, "(not
  saved)"). Plus a Features bullet and the `Esc B` hotkey row.
- closed 2026-09-29, no session doc (commit "Hover asks for markdown first (N-030)") —
  **N-030** hover now asks for MARKDOWN first. Checked against real
  gopls v0.21 on ced's own sources before deciding: the plaintext form
  was worse than the heuristic's known costs. A type's method list
  arrives as unindented `func (c *Client) …` lines, which `hoverReflow`
  could only read as prose and joined into one paragraph. Every doc link
  also trails a `[Name]: file:///…` definition line, visible in any
  short tooltip. Markdown fences the signature and the method list, splits sections
  with `---`, sends each paragraph on one line, and resolves doc links.
  `lsp.Hover.Markup` keeps the kind (bare MarkedString = markdown,
  `{language, value}` fenced, array elements blank-separated); it rides
  `lspHoverEvent.markdown` for both the Esc-i modal and the dwell
  tooltip. In markdown, non-code lines go through the preview's own
  inline scanner (`editor.MarkdownInlineText`, plus `MarkdownLinkOnly`
  for the pkg.go.dev footer, shown as its URL). The plaintext guesses
  stay for servers that ignore the preference. Signature help and
  completion docs stay plaintext first. Known wart, gopls-side: its
  markdown linkifies the `[string]` in `map[string]any`, so that one
  reads "mapstringany". Pinned by
  `TestHoverLines_MarkdownReadsGoplsStructure`,
  `TestHoverLines_MarkdownDropsThePlaintextGuesses`,
  `TestHandleLSPHover_RendersMarkdown`, `TestHoverMarkup`,
  `TestInitialize_PrefersMarkdownHover`,
  `TestMarkdownInlineText_ReadsLikeThePreview`, `TestMarkdownLinkOnly`.
- closed 2026-09-29, no session doc (commit "gofmt drift (N-034)") —
  **N-034** `gofmt -w` on `internal/app/hovermodal.go` (the
  `tooltipPlace` diagram's leading indent), `internal/editor/tab.go`
  (`mdView`/`MDScroll` alignment) and `internal/lsp/inlayhint_test.go`
  (a long one-line goroutine split). Formatting only; `gofmt -l` is now
  empty.
- closed 2026-09-29, `2026-0929-1855-find-options-reach-the-lists` — **N-035** the bar's `Aa` / `|W|` now reach both
  lists. `App.findOptions()` is the one conversion; `showFindAll`
  snapshots it onto `findAllModal.opts` (⟳, the stale check and the
  replace plan keep asking that question if a toggle flips under a pinned
  list), and borrows/returns the tab's `FindOpts` with its query.
  `search.Options` embeds `editor.FindOptions`; the event carries them;
  `startProjectSearch(query, opts)`; project tints install the list's
  options and restore the tab's. Titles and "no occurrences" flashes name
  non-default options ("(match case, whole word)", `findOptionsNote`).
  Found on the way: `rowStale` / `buildReplacePlan` compared the row to
  the query byte-for-byte, so a case-insensitive list dimmed its
  "Count" hit for "count" as stale and Replace skipped it — now
  `editor.MatchesAt`, which shares `matchCols`' fold and boundary rule.
  Pinned by `TestFindAll_HonoursTheBarsOptions`,
  `TestFindAll_CaseVariantRowsAreNotStale`,
  `TestProjectSearch_CarriesTheOptionsThrough`,
  `TestProject_HonoursMatchCaseAndWholeWord`,
  `TestMatchesAt_AgreesWithTheScanner`.
- closed 2026-09-29, `2026-0929-1808-find-docs-blame-names-replace-history` — **N-031** the Find-all list's replace
  box has its own dropdown on the replacement list it already recorded
  into: `Up` in the box or a click on its `⇄▾` label, opens below, fills
  and never runs "Replace in N". Unpinned it rides the modal slot;
  pinned, `findAllPinHistMouse` asks it before the router's panel
  dispatch (rows hang over the editor) and `drawFindAllPinHist` paints it
  from the overlay pass; `closeAllModals` shuts it. The filter boxes
  (Find-all, git log, references) stay history-less — filters, not
  searches. Found on the way: a dropdown's own button could never close
  it (the outside-press rule closed it and handed the press to the button,
  which reopened it) — the find bar's promised second-click close and the
  prompt `▾` both; `histDropMouse` now takes the owner's `toggle` rect and
  consumes a press on it. Pinned by `TestFindAll_Replace*`,
  `TestFindAll_FilterBoxHasNoHistory`,
  `TestFindAll_PinnedReplaceHistHangsOverTheEditor`,
  `TestCloseAllModals_ClosesThePinnedReplaceHist`,
  `TestFindBar_SecondLabelClickClosesTheList`,
  `TestSearchPrompt_SecondButtonClickClosesTheList`.
- closed 2026-09-29, `2026-0929-1808-find-docs-blame-names-replace-history` — **N-033** neither switch nor choice:
  blame keeps the given name and adds surname letters only where two
  different authors in the same file share it —
  `disambiguateBlameAuthors`, run at the end of `parseBlamePorcelain`
  over the whole file so labels (and the column width) never depend on
  what is scrolled into view. "Rohan A." / "Rohan B.", the prefix grows
  on a shared initial ("Rohan Al." / "Rohan Ad."), a whole surname drops
  the dot, the given name is what gets elided to fit `blameAuthorMax`.
  No config key, no ≡ row. Pinned by `TestDisambiguateBlameAuthors_*`
  and `TestParseBlamePorcelain_DisambiguatesSharedGivenNames`.
- closed 2026-09-29, `2026-0929-1808-find-docs-blame-names-replace-history` — **N-032** README `### Find in file`
  rewritten against the code: `Aa` / `|W|` (click, `Alt+c` / `Alt+w`, the
  ≡ Find rows), selection seeding, the replace row (`Esc e`, Tab, `Enter`
  / `Alt+a`, one undo step), the Find-all list (`Esc F` / ↓: preview,
  Esc restores, `d` dock, `p` pin with filter / dismiss / ⟳ / replace),
  Find in project (`Esc P`, click keeps the list, 10,000 cap) and Go to
  line. The hotkey table gains `Esc F` / `Esc e` / `Esc P` / `Esc j`.
  Raised N-035 for the toggles not reaching the lists.
- closed 2026-09-29, `2026-0929-1722-history-not-saved-notice` — **N-028** neither option as written: no
  fallback location (a new dotfile, which CLAUDE.md rules out) and no
  startup flash (startup errors are HELD for a ≡ label). Instead
  `history.WriteProblem` probes by doing — temp dir beside a missing
  `.ced/`, temp file in an existing one, write-open of the database, each
  undone — on the first menu/palette ask, and the answer is held: ≡ Nav
  "Recent files…" / "Recent locations…" read "(not saved)", stay
  clickable, and flash "History won't be saved this session: can't create
  .ced (permission denied)". A non-repository root is memory-only by
  design and never labelled. Pinned by `TestWriteProblem_*` and
  `TestHistoryNoSave_*`.
- closed 2026-09-29, `2026-0929-1710-select-all-file-row` — **N-008** ≡ **File** now carries a "Select all"
  row too (under the Copy-path rows), same action and predicate as the
  Edit row. It is flagged `paletteTwin` so the command palette still
  lists the verb once — an explicit flag, not dedupe by label + func
  pointer, because plugin/custom-action rows are closures from one func
  literal and would merge. Pinned by `TestMenuSelectAll_InFileAndEdit`
  and `TestPalette_TwinRowListedOnce`; menu pins now 150 actions / 167
  rows / height 173.
- closed 2026-09-29, `2026-0929-1617-history-only-in-repos` — **N-027** `.ced/history.bytdb` is written only when
  `history.Persists(root)`: the root is inside a git work tree (walks up,
  so a repo subfolder counts; a `.git` FILE counts, for worktrees and
  submodules) or already holds a `.ced/` (earlier history, format.json).
  Anywhere else the history is memory-only for the session — `ced ~` no
  longer leaves `~/.ced/`. Checked at write time, so a mid-session
  `git init` persists. Filesystem walk, not `git rev-parse`, so Close
  never waits on a process. Pinned by `TestPersists_*` and
  `TestWriteHistory_OnlyInARepository`.
- closed 2026-09-29, `2026-0929-1552-overflow-markers-panels` — **N-018** overflow markers on the compare panel
  (lines), Problems (problems, over the filtered view), chat (wrapped
  transcript rows, band stops above chips/composer) and terminal
  (scrollback lines). All sit in each panel's blank right margin. Problems
  is the only list COLORED by what's hidden (severity, since rows sort by
  path); the terminal stays plain over stderr on purpose. The click routes
  through `scrollAt` unchanged. Seen in the real binary (terminal ▴/▾).
- closed 2026-09-21, `2026-0921-0932-next-list-run` — **N-004** `release.yml`'s auto-bump now rewrites
  `cats-plugin.toml`'s version in the same commit, and
  `TestVersion_MatchesCatsManifest` catches a manual bump that forgot it.
  The workflow edit is UNRUN — first exercised by N-001's release.
- closed 2026-09-21, `2026-0921-0932-next-list-run` — **N-002** `toolLayoutSummary()` has a reader: the
  ≡ "Reset tool window layout" flash now carries it, since most of what
  a reset changes is off screen. Kept rather than deleted.
- closed 2026-09-21, `2026-0921-0932-next-list-run` — **N-007** ⌘A selects all (`metaAccels`, pinned by
  `TestMetaAccelSelectsAll`; the never-the-only-path test passes via the
  ≡ Edit row). Not live in browser-cats until N-026.
- closed 2026-09-21, `2026-0921-0932-next-list-run` — **N-015** `lspLookPath` pinned at "never found" in
  `newTestApp`; the two real-gopls tests opt back in with
  `useRealLSPBinaries` (confirmed they still RUN, not skip).
- closed 2026-09-21, `2026-0921-0932-next-list-run` — **N-011** gutter click opens the diagnostic tooltip
  (`diagGutterPress`, diagtip.go). Diagnosed lines only; a second click
  closes it; no caret move, no drag. Like N-010, only exercised on the
  simulation screen — `run-ced` cannot send mouse events.
- closed 2026-09-21, `2026-0921-0932-next-list-run` — **N-014** "Restart language server" ≡ Code row.
  `internal/app/lsprestart.go`; acts on the active file's server, never
  dimmed, names the missing binaries. Needed a slot generation
  (`lspServer.gen`) so the replaced process's late exit event cannot kill
  its successor. The spawn path itself is untested (it would start a real
  server); try it once by hand: `kill` gopls, then use the row.
- closed 2026-09-21 — **"a `bin` entry in ced's manifest" (was a Non-goal
  in `2026-0913-1919-cats-plugin`) — OVERTURNED, not done.** The reason
  was that it would shadow the Homebrew `ced`; the Homebrew removal
  (`2026-0914-1114-homebrew-removed`) reversed that, and
  `cats-plugin.toml` now has `bin = ["./bin/ced"]` as the official install.
- closed 2026-09-21 — commit and push the cats changes (`catway.go`,
  `wire/down.go`, `pluginpane_test.go`). `~/projs/go/cats` is clean and
  `50e06e3 agents: an editor is a tool row, not an agent row` holds them.
- closed 2026-09-21 — rebuild and restart catway for the editor
  reclassification. Not verifiable from here (a running process); closed on
  the grounds that any catway built since `50e06e3` includes it. Reopen if
  ced still shows among the coding agents.
- closed 2026-09-21 — `catctl plugin install rohanthewiz/ced` from GitHub.
  Its only blocker was the manifest reaching `main`; `cats-plugin.toml` is
  on `origin/main`.
