<!--
  File: README.md
  Author: Rohan Allison <rohanthewiz@gmail.com>
  Created: 2026-04-29
  Copyright: 2026 Rohan Allison. All rights reserved.
  Portions copyright 2026 Cloudmanic, LLC. Original author: Spicer Matthews.
-->

# ced — Cats Editor

> An opinionated, **mouse-first** terminal code editor for SSH workflows.

ced (short for **Cats Editor**) is a single-binary code editor that runs
inside your terminal but behaves like a tiny VS Code: a file tree on the
left, tabs across the top, syntax highlighting in the middle, a status bar
at the bottom — and it's all driven by the **mouse**, not arcane keystrokes.

It's built for the workflow most "modern" terminal editors ignore: SSHing
into a remote box from inside `tmux` / `zellij`, opening a project, clicking
around files like a normal human, copying and pasting through your local
clipboard, and getting back to work.

<img width="2510" height="1712" alt="CleanShot 2026-04-29 at 23 30 21@2x" src="https://github.com/user-attachments/assets/a42ff082-406c-48cf-b5ca-9ca978ada217" />

## Why does this exist?

Vim and friends are wonderful if you've spent years memorizing them. Most
terminal editors assume you have. ced doesn't.

The goals, in order:

1. **Mouse-first.** Click a file to open it. Click a tab to switch.
   Click-and-drag to select text. Scroll wheel actually scrolls.
   Drag the splitter to resize a panel, or its `✕` to put it away.
   Right-click (or click the `≡` icon, or double-tap `Esc`) for the
   action menu.
2. **No hot-key archaeology.** Save, save & close, quit — they all live
   in a centered modal you open with one gesture. No `Ctrl+` shortcuts
   that fight `tmux`, your shell, or your terminal emulator.
3. **SSH-friendly.** Copy uses OSC 52 escape sequences — inside tmux,
   handed to tmux itself as well — so highlighting text on a remote box
   still ends up in your local Mac clipboard.
4. **One static binary.** No runtime, no plugin manager, no config
   directory full of YAML. Drop it on a server and run it.
5. **Looks reasonable.** Tokyo Night-inspired palette out of the box,
   syntax highlighting via [chroma](https://github.com/alecthomas/chroma)
   (no CGO, no tree-sitter setup).

## Features

- **VS Code-shaped layout** — file tree on the left, tab bar across the
  top, editor in the middle, status bar at the bottom.
- **Book mode** — read a folder of markdown files as one book: chapters in
  their own order, a contents panel, `←` / `→` to turn the page, `Space`
  to read straight through, and your place kept for next time. See
  [Reading a folder as a book](#reading-a-folder-as-a-book).
- **Tool windows** — the file tree, git panel, git log, conflicts panel,
  problems list, compare view, terminal, chat and a book's contents each
  dock **left, right or bottom**,
  and the arrangement is remembered per project. See
  [Tool windows](#tool-windows).
- **Two views side by side** — two files, two places in one file, or a
  markdown page beside its source, on one tab bar. See
  [Two views side by side](#two-views-side-by-side).
- **Focus mode** — one verb that leaves only the text, and puts every
  panel and bar back as it was. See [Focus mode](#focus-mode).
- **Mouse-driven everything** — click to place cursor, drag to select,
  scroll wheel scrolls, double-click selects a word, double-click a line
  number to select that whole line (again to deselect it), drag past the
  edge to auto-scroll a selection. The line's other verbs — bookmark,
  copy reference — are on its right-click menu.
- **Change bars** — lines that differ from the last commit get a bar in
  the gutter (green added, blue changed, red `▁` where lines were
  removed). Rest the pointer on a bar — or click it — and a popup shows
  that change's diff; the scroll wheel scrolls it when it's long.
  Click inside the popup (or right-click the line → *Git…* →
  *Show change…*, or ≡ Git → *Show change at caret…*) for the change
  view: the diff, the original lines in place, and **Revert change**
  (`alt+r`), which puts the original back as one `Undo`-able edit
  without saving.
  **◂ Prev** / **Next ▸** (`alt+p` / `alt+n`) walk the file's changes
  without leaving the view, and **Side by side** (`alt+s`) puts git's
  lines beside the file's. `Esc h` / `Esc H` jump between changes.
- **Diff views: side by side, ignore whitespace, next/previous change** —
  the compare panel, the git panel, the git log and the cherry-pick
  preview all switch between unified and side-by-side, and step change by
  change. See [Diff views](#diff-views).
- **Edit inside the diff** — click the new side of the compare panel or
  the git panel's diff and type there, as in IntelliJ's diff viewer: the
  pane shows the whole file, re-diffs as you type, and offers a `[↺]` to
  revert each change. See [Editing in a diff](#editing-in-a-diff).
- **Cherry-picking and merge conflicts** — pick several commits from
  another branch in one dialog (already-applied ones marked, likely
  conflicts flagged `⚠`). When a cherry-pick, merge, revert or rebase
  stops, the conflicts open tinted by side with clickable **Accept
  yours · Accept picked · Accept both** buttons — every side named by
  whose it is, even in a rebase — and a Conflicts panel shows the
  operation, its progress, and Continue / Skip / Abort.
  See [Cherry-picking and merge conflicts](#cherry-picking-and-merge-conflicts).
- **Syntax highlighting** for dozens of languages via Chroma. Files over
  32KB are coloured in the background, so typing never waits on the
  lexer, and edits keep their colours while it catches up. Files up to
  2MB are highlighted; a bigger one opens as plain text, and the status
  bar says `no syntax (large file)` so you know the plain text is on
  purpose.
- **Code intelligence from the language servers you already have** —
  diagnostics, go to definition, references, rename, code actions,
  completions, inlay hints and more, for Go, TypeScript/JavaScript, Rust,
  Python, C/C++ and Zig. Installing the server's binary is the whole
  opt-in. See [Code intelligence](#code-intelligence-language-servers).
- **Soft wrap, per file** — right-click a file in the tree (or in the
  editor) and pick **Soft Wrap** to read long lines folded at the pane's
  edge. See [Soft wrap](#soft-wrap).
- **Action menu** opened with the `≡` icon, right-click, or double-tap
  `Esc`. Keyboard navigation works too — arrow keys + `Enter`. The
  search box at its top is the command palette: just start typing and
  the menu filters itself into the matching commands.
- **Live file tree** — auto-refreshes every 10 seconds so files added
  or removed from disk show up without you doing anything. When your
  terminal reports focus (tmux with `focus-events on`, cats, most GUI
  terminals), it refreshes every 30 seconds while you're in another pane
  and catches up the moment you come back. Git status runs in the
  background, so the refresh never pauses your typing.
- **External change detection** — if a file on disk changes underneath
  an open clean buffer, the editor reloads it; if your buffer is dirty,
  you get a heads-up; if the file is deleted, the tab is flagged once.
  If a deleted file comes back (you switch to another branch and back)
  and you haven't typed in its tab, the tab reloads without asking.
- **Toggleable, draggable sidebar** — show/hide the file tree from the
  menu or its own `✕`, drag the splitter to resize it, or move it to
  another edge entirely.
- **Multi-select in the file tree** — click the left edge of a row (or
  press `Space` with the tree focused) to tick it, then act on the whole
  set at once: open, copy the paths, copy for paste, copy to another
  folder, move, zip into one archive, extract, trash, delete, or stage/unstage
  in git. The verb list is
  ≡ **File ▸ Selected items…** or the tree's
  right-click menu; `*` ticks or clears every visible row, and
  shift-click extends a run where your terminal reports it.
- **Copy files and folders anywhere** — right-click a file or folder
  in the tree (or a tab) and pick **Copy to…**, type a destination folder
  (absolute, `~/path`, or relative to the project), and the file or
  the whole folder is copied there — into another project, a backup
  folder, anywhere on disk. Nothing is ever overwritten: a name that is
  already taken gets ` copy` added, as Paste does. A folder that
  doesn't exist yet is created after you confirm. The prompt starts on
  the last place you copied to, and `↑` or the `▾` lists the recent
  ones. A copy keeps the original's date and Finder tags, as Finder's own
  copy does. A file with unsaved edits is copied as you see it, dated
  today, and the file itself is not saved. The same verb is ≡ **File ▸ Copy file to…** /
  **Copy folder (…) to…** (the whole project when no folder is active),
  and **Copy N items to…** for a tree selection.
- **Copy between ced and Finder** — **Copy** files and folders in ced's
  tree and paste them in Finder, or copy them in Finder and right-click ▸
  **Paste** on a folder in ced. Two ceds on one machine share the same
  clipboard, on Linux too, so a copy in one pastes in the other. To take
  several at once, tick them first and right-click any of them: the row
  then reads **Copy 3 items**. The last copy wins, wherever it was made,
  and **Move here** takes the originals along instead of duplicating them.
  It is the clipboard of the machine ced runs on: over SSH, that machine's
  Finder, not your laptop's. Finder and other ceds read a file from disk,
  so edits you haven't saved paste only in the ced that has them.
- **Move, extract, and trash** — the rest of what you would open Finder
  for, on the same menus:
  - **Move** a file or folder with **Move to…** (a typed folder, like Copy
    to…), or with **Copy** and then **Move here** on the destination in the
    tree. Open tabs follow, unsaved edits included. Nothing is overwritten:
    if the name is taken, ced asks whether to keep both under a new name.
    Moving to another disk copies first, waits until the copy is really on
    that disk, and deletes the original after; a file that changed meanwhile
    is kept, and you are told. While files are still being copied, moved,
    zipped or extracted, quitting asks first.
  - **Drag** a row of the tree onto a folder to move it there. A ticked row
    takes all the ticked ones along. The folder it would go into lights up,
    dropping on a file means the folder that file is in, and resting on the
    first or last row scrolls the list. ced asks before it moves anything,
    since over a slow connection the pointer can be ahead of the screen.
    `Esc`, or letting go anywhere else, leaves everything where it was.
  - **Undo move** takes the last move back, however you made it: ≡ **File ▸
    Undo move of …**, or `Esc u` (`⌘Z`) while the tree has the keyboard and
    you haven't edited any text since. It never overwrites; if something has
    taken the old name, ced says so and you can try again once it's free.
  - **Extract** unpacks a `.zip`, `.tar`, `.tar.gz` / `.tgz`, `.tar.bz2`,
    `.gz` or `.bz2` beside itself, into a folder of its own unless the
    archive already holds just one. A damaged archive leaves nothing
    behind, and one that tries to write outside its folder is refused.
    A password-protected zip asks for its password. `.7z`, `.rar` and
    `.tar.xz` are read with `bsdtar`, which macOS has (on Debian and Ubuntu:
    `apt install libarchive-tools`), and a single `.xz` with `xz`; ced can't
    open a password-protected `.7z` or `.rar`. A `.rar` in several parts
    comes out whole from any of them (from the `.rar` itself when the others
    are named `.r00`, `.r01`, …), and a missing part is named.
  - **Move to Trash** is the delete you can take back (Finder's **Put
    Back** works on macOS 15 and later; Linux uses the desktop's Trash). Unsaved edits are
    saved first, so they go with the file. **Delete** is still permanent,
    and still asks.
- **Type to find in the file tree** — with the tree focused, type any
  part of a name: every row in the current folder (and the folders
  expanded below it) containing it lights up, and the cursor jumps to the
  first one, scrolling if needed. `Tab` / `Shift-Tab` cycle the matches,
  `Backspace` trims, `Esc` clears.
- **Recent files and recent locations** — get back to the file you
  closed an hour ago, or to the folders you work in most, from
  `≡` → Nav or the links on the "No file open" screen. Each repository
  keeps its own history, in a gitignored `.ced/history.bytdb`. See
  [Recent files and recent locations](#recent-files-and-recent-locations).
- **Bookmarks** — right-click a line (or its line number) → *Add
  bookmark* to flag the line (`⚑`), then walk every flagged line in the
  project with ≡ Nav → Next / Previous bookmark, or pick one from
  **Bookmarks…**. See [Bookmarks](#bookmarks).
- **Clipboard over SSH** — OSC 52. Inside `tmux` ced also hands the text
  to tmux (`tmux load-buffer -w`, tmux 3.2+), so copy works in an
  untouched tmux, where `allow-passthrough` is off and a passthrough
  sequence alone is dropped; the copy also lands in tmux's paste buffers.
- **Formatting** — Go files are formatted on every save (goimports /
  gofmt); JSON, PostgreSQL and anything a project lists in
  `.ced/format.json` are formatted on request with **≡ File → Format
  file**, keeping the file's own indentation (tabs stay tabs). A first-run trust prompt means
  cloning a repo never silently executes its commands. See
  [Formatting](#formatting).
- **Reformat JSON by picking keys** — tick which top-level keys a
  JSON-lines log, an array of objects, or a single object keeps, with a
  live preview; apply to the file or selection (one undo step) or copy.
  See [Reformat JSON by picking keys](#reformat-json-by-picking-keys).
- **Auto-save** — dirty buffers are written after you pause for five
  seconds, and immediately when you leave: switch tabs, or click away
  from the terminal window entirely. Typing that never pauses is still
  saved every 30 seconds (or every pause, if you set a longer one).
  Undo history survives all of it.
  Toggle it in `≡`; change the pause with `"autosavedelay": "10s"` in
  `~/.config/ced/config.json`.
- **Saving leaves the file as it was, apart from your edits** — line
  endings (CRLF stays CRLF), a BOM, permissions including setgid, owner
  and group, and extended attributes (Linux ACLs too) all carry over.
  The new text is written to a temporary file in the same folder and
  renamed over the old one, so a full disk or a crash during the write
  leaves the original intact. Two cases are written in place instead,
  because a rename would break them: hard-linked files, and files whose
  owner, group or attributes a new file can't take. A file without
  write permission for its owner is never saved over. ced reports it
  as read-only, and auto-save skips it without a message.
- **Crashes and killed panes don't lose your edits** — if ced crashes,
  gets `SIGTERM`, or loses its terminal (a killed tmux pane, a dropped
  SSH session), it hands the terminal back in a usable state and writes
  unsaved buffers to a rescue folder under `~/.config/ced/recover/`, with
  an `INDEX.txt` naming each buffer's file. A crash never writes over
  your own files. When the pane is killed or ced gets `SIGTERM` with
  auto-save on, it first saves what auto-save would, and only the rest
  is rescued. The tab list is saved as tabs open and close, so the right
  tabs come back even after `kill -9`. Rescue folders older than two
  weeks are deleted the next time ced writes one.
- **Files that aren't UTF-8 stay intact** — a Latin-1 or Windows-1252
  file opens readable and saves back byte for byte, and no file is ever
  rewritten with replacement characters. See
  [Files that aren't UTF-8](#files-that-arent-utf-8).
- **AI, optional** — inline ghost-text completions from GitHub Copilot,
  plus a chat panel that talks to Copilot, Claude Code, or Gemini over
  ACP: your code as context, and file edits you approve one at a time.
  Installing an agent's binary is the whole opt-in; without one the
  editor never mentions AI. See
  [AI features](#ai-features-chat-agents--copilot-completions).
- **Summarize what you're reading** — highlight a region (or nothing, for
  the whole file) and `Esc a z` asks your chat agent what it says. The
  answer streams into the panel beside the code, so you can scroll it,
  copy it, and ask the obvious follow-up. See
  [Summarize](#10-summarize-what-youre-reading).
- **Send to [GoNotes](https://github.com/rohanthewiz/gonotes)** — the
  selection (or the whole file) saved as a new note in your running
  GoNotes server, with a title you type or one the agent drafts. Reuses
  the credentials GoNotes' own tools already use; nothing to configure if
  you've signed in once. See [Send to GoNotes](#send-to-gonotes).
- **MCP servers** — declare Model Context Protocol servers once in
  `~/.config/ced/mcp.json` (the same format Claude Desktop uses) and
  they're handed to whichever chat agent you run, plus browsable and
  runnable from the menu. See [MCP servers](#8-mcp-servers-more-tools-for-your-agent).
- **Plugins** — one JSON file per plugin in `~/.config/ced/plugins`,
  describing shell commands ced runs for you: filters that pipe your
  selection through `sort` or `prettier` and put the result back, hooks
  that fire on open/save/pause, and linters whose output is painted into
  the gutter. A plugin can also hold [recipes](#recipes--find-and-replace-you-keep):
  saved regex replacements run across the project, listed before they
  apply. Nothing is compiled, loaded, or interpreted. See
  [Plugins](#plugins).
- **Skills** — the `SKILL.md` folders you already keep in
  `~/.claude/skills` (and `.claude/skills` in a repo) show up in the
  menu; pick one and its instructions ride along with your next chat
  message. Read as-is, never executed. See
  [Skills](#9-skills-reusable-instructions-for-your-agent).
- **At home in [cats](https://github.com/rohanthewiz/cats)** — inside
  the cats multiplexer, ced names its own pane (the file you're editing,
  its directory) and tells the host what it's doing: idle, working, or
  waiting on a question you never asked for — a file that changed
  underneath you, an agent asking permission, a formatter asking for
  trust. cats turns that last one into a badge, a toast, or a push to
  your phone, so you hear about it without watching the editor. It works
  in reverse too: an agent in a neighbouring pane that needs you says so
  in ced's status bar. Detected at startup and silently absent
  everywhere else — in any other terminal ced is the editor it has
  always been.
- **Single binary, no CGO** — builds for macOS and Linux on amd64 and
  arm64 (`make build-linux` cross-compiles a static Linux binary). POSIX only: the embedded terminal panel needs
  job-control syscalls Windows doesn't provide.

<img width="2504" height="1726" alt="CleanShot 2026-04-29 at 23 32 22@2x" src="https://github.com/user-attachments/assets/d0dca3da-5ba7-474d-852e-832acde90ca4" />

## Install

### Inside cats (as a plugin) — the official install

ced is installed through [cats](https://github.com/rohanthewiz/cats): it
ships a `cats-plugin.toml`, so the cats plugin host builds, launches and
updates it like any other cats tool:

```sh
catctl plugin install rohanthewiz/ced   # or `catctl plugin link .` from a checkout
catctl plugin run rohanthewiz.ced       # opens ced on the current directory
catctl plugin update rohanthewiz.ced    # fetch and rebuild
```

The plugin puts its build on your `$PATH` as `~/.cats/bin/ced` (every
cats pane has that directory first; add `eval "$(catctl shellinit zsh)"`
to your rc file for terminals outside cats). That makes it the `ced`
everywhere — a shell, an agent, and the editor cats opens clicked paths
in — and it shadows any other `ced` further down `$PATH`.

A ced pane is listed in the cats sidebar's AGENTS section as a tool
row beside cats-todo, not as a coding agent.

ced has no pre-built binaries: there are no GitHub Release downloads and
no install script. Without cats, build it from source.

### From source

```sh
git clone https://github.com/rohanthewiz/ced.git
cd ced
make install        # builds ./bin/ced, then installs it to /usr/local/bin (may need sudo)
```

`make build` alone leaves the binary at `./bin/ced` if you'd rather put it
on your `$PATH` yourself.

## Usage

```sh
ced              # opens the current directory
ced ~/code/app   # opens a specific project root
ced app/main.go  # opens a file; the project root is its git repository
                 #   (its parent dir outside one; --root <dir> to choose)
ced new-file.go  # creates the file on first save (vim-style)
ced app/main.go:314:22   # opens it at line 314, column 22 (the compiler spelling);
                         #   inside cats, ⌘-clicking a path like this opens it here
ced --last       # reopen the most recently edited folder
ced --remote app/main.go  # open it in the ced already running on its project, then exit
                          #   (starts a normal editor when none is running)
ced --wait app/main.go    # the same, but block until that editor is done with the file;
                          #   use it as $EDITOR: git config --global core.editor "ced --wait"
ced fav plans    # open the project and reveal a named location (see below)
ced --version    # print version and exit
ced --help       # print short usage
```

### Tool windows

Every panel that isn't the editor is a **tool window**: the file tree,
the git changes panel, the git log, the conflicts panel, the problems
list, the compare view, the terminal, the chat, and the contents of the
book you are reading. Each one lives on an edge of the window — **left, right, or bottom** — and you can move it to another.

A fresh project starts with the file tree on the left and the editor
taking everything else. Nothing else is open.

| Tool window | Default edge | Opens with |
| --- | --- | --- |
| `Explorer` | left | `Esc t` · ≡ View → *Show file explorer* |
| `Git` | bottom | `Esc g` · ≡ Git → *Show git panel* |
| `Git log` | bottom | `Esc L` · ≡ Git → *Show git log* |
| `Conflicts` | bottom | ≡ Git → *Show conflicts panel* (and on its own when a merge, rebase or cherry-pick ced runs stops on a conflict) |
| `Problems` | bottom | `Esc !` · ≡ Code → *Show problems* |
| `Compare` | bottom | any ≡ File ▸ Compare row |
| `Terminal` | bottom | `` Esc ` `` · ≡ View → *Show terminal* |
| `Chat` | right | `Esc a c` · ≡ AI ▸ Copilot → *Show … chat* |
| `Contents` | left | ≡ View ▸ Book → *Show book contents* (and on its own when you open a book, in the file tree's place) |

**To move one**, two picks:

```
Esc k  →  "move tool"  →  Enter  →  pick a tool  →  pick an edge
```

or the same rows in the menu: **≡ → View**

| Row | What it does |
| --- | --- |
| `Tool windows… (2 shown)` | every tool with its state and edge; picking one shows or hides it |
| `Move tool window…` | pick a tool, then pick an edge |
| `Reset tool layout` | everything back to file tree left, editor rest |
| `Dock terminal left` / `…at bottom` | the one-pick preset for the terminal |

Picking an edge **moves the tool and shows it** — a "put it there"
gesture shouldn't move something invisible.

**Three things worth knowing:**

- **An edge shows one tool at a time.** Move the terminal onto the left
  edge and the file tree tucks away; it hasn't gone anywhere, it just
  isn't on screen. Bring it back from `Tool windows…`, or put it on a
  different edge first.
- **The bottom edge wins the corners.** It spans the whole window, and
  the left and right docks stop above it — so a git panel gets the full
  width for its file list and diff while the tree keeps its columns
  above.
- **Every tool window has a `✕`** in its header, on every edge, plus its
  own name and whatever count it has to report.

The file tree on the left, the git panel across the bottom:

```
─ Explorer ────────────── ✕ ─│  ≡    toolmenu.go ×
 my-project                  │    1  // =======================
 ▸ internal/                 │    2  // File: internal/app/tool
 ▸ ai_docs/                  ┃    3  // Created: 2026-09-10
   README.md                 ┃    4
─ Actions ▾ ─ Review all ▶  Git changes · 4 files ────── ✕ ─
 [ ]  M README.md         │ diff --git a/README.md b/README.md
 [ ]  M internal/app/a…   ┃ index baf0290..62b00c7 100644
```

**The git panel opens with the keyboard.** `↑` / `↓` move through the
changed files (`Home` / `End` for the first and last), and the diff beside
them follows. `PgUp` / `PgDn` page the diff, and `Enter` opens the file at
the change you're looking at. A `▸` in front of the file says the panel has
the keyboard. Click in the editor to type there with the panel still up;
`Esc g` or a click in the panel goes back to it, and `Esc g` once more
closes it. During **Review all** the arrows change files too, and each file
you leave is marked as read.

**Resizing**: drag the splitter beside a left- or right-docked panel, or
the header rule of a bottom-docked one. `Esc =` and `Esc -` step whatever
you're working in.

**Your layout is remembered per project**, alongside that folder's open
tabs — so a Go service can keep the terminal and the problems list where
you put them while a docs repo stays a plain wide editor. It's stored in
`~/.config/ced/state.json`; delete that file and every project starts
fresh.

### Two views side by side

**≡ View → Split editor right** (or `Esc k`, "split") divides the editor in
two. The new view is at the right, on the same file and at the same place, and
you are in it. From there:

- **Another file**: open one, or click its tab. There is one tab bar for both
  views, and a file always goes to the view you are in. Or right-click a tab →
  *Split editor right*, and that file opens beside the one you are reading.
- **Two places in one file**: just scroll. Each view has its own caret and
  scroll position; the text, its unsaved edits and its undo are shared, so what
  you type in one is in the other at once.
- **A markdown page and its source**: split while you read the preview. The page
  stays, and its source opens beside it at the passage you are reading.

Click in a view to work there, or pick *Focus other view*. The one you are in
has the cursor, and its tab is in bold. The scroll wheel turns whichever view it
is over. Drag the line between them to divide the room differently.

*Close split* goes back to one view, the one you are in; both files stay open.
Closing a file closes it in both views, and asks about its unsaved text once. The
view you were in goes on with the next tab, never with the file beside it. When
the file beside is the one that closes, you are back to one view.

Each view needs 24 columns. When the window gets too narrow for two, only the
one you are in is shown, and the other is back when there is room again.

You can point at things in the other view without going there: a problem, a
change bar, a link or a `▾` answers the same in both. A click goes to the view it
is in and does its work at once, on a merge conflict's button as much as on a
link. A click on `▴` or `▾` only scrolls, and leaves the cursor where it is.

The split comes back with the folder's tabs: both views where you left them, the
line between them, and the one you were in. A markdown page comes back as a page
here. When the file of either view is gone, the other has the editor to itself.

### Focus mode

**≡ View → Focus mode** (or `Esc k`, "focus") leaves only the text. Every
tool window, a pinned Find-all list, the tab bar and the status bar go
away, and the file has the whole window.

The same row, now *Leave focus mode*, puts everything back exactly as it
was. With the `≡` button gone too, you reach it with `Esc Esc`, from the
palette, or with a right-click in the text.

Everything else goes on working:

- `Esc ,` and `Esc .` still change tabs, `Esc b` still lists them.
- A message such as "Saved" appears over the bottom row for a moment, at
  the right, and never on the line you are typing in.
- A panel you open meanwhile (`` Esc ` `` for one command, say) opens as
  usual, and is gone again when you leave.

Focus mode isn't remembered. Quit from it, and the project comes back with
the panels you had before.

Inside [cats](https://github.com/rohanthewiz/cats), focus mode takes the whole
window: cats' sidebar, its tab bar and the pane's header go as well, and come
back when you leave focus mode or quit. They also come back when you go to
another pane, or press cats' own `⌘⇧⏎` (`Ctrl+Alt+⏎`). ced then stays in focus
mode, and the same chord fills the window again. It needs a cats that has that
chord; with an older one, only ced's own panels and bars go.

### Favorite locations

Most projects keep things in the same places, and the paths are longer
than the ideas. Bind a name once and jump to it from anywhere in the
project:

```sh
ced fav add plans  ai_docs/plans
ced fav add clsess ai_docs/claude_sessions
ced fav add cosess ai_docs/copilot_sessions

ced fav plans      # opens the project, reveals ai_docs/plans in the tree
```

`ced fav plans` **does not re-root the editor** at `ai_docs/plans` —
`ced ai_docs/plans` already does that, and it costs you the project (git
status, gopls, the finder index and every plugin's working directory are
all derived from the root). What this does instead is keep the project
and move the **view**: the file tree expands down to the folder, opens
it, and puts the cursor on it. A favorite naming a file opens it in a tab.

The name is resolved by walking **up** from where you are, so it works
from three directories inside the project, not just from the root:

```sh
cd ~/code/app/internal/server
ced fav plans      # still opens ~/code/app, revealing ai_docs/plans
```

The map lives in `~/.config/ced/favorites.json` and is yours to
hand-edit. It has two scopes — a global default set, plus per-project
overrides for the repo that spells the same idea differently:

```json
{
  "favorites": {
    "plans":  "ai_docs/plans",
    "clsess": "ai_docs/claude_sessions",
    "cosess": "ai_docs/copilot_sessions"
  },
  "projects": {
    "/Users/me/code/other": { "plans": "docs/plans" }
  }
}
```

```sh
ced fav                          # list what's visible from here
ced fav add --project plans docs/plans   # override for this project only
ced fav rm plans                 # unbind (the override first, then the default)
ced fav path plans               # print the resolved path:
cd "$(ced fav path plans)"       #   … for shell use
```

Paths are project-relative and confined to it: an absolute path, or one
that climbs out with `..`, is refused when you add it. A favorite whose
folder isn't in *this* project is listed as `missing here` rather than
hidden — a default you don't follow everywhere is still worth seeing.

Mid-session, `≡` → Navigation → **Go to favorite…** opens the same
locations as a fuzzy picker (it's in the command palette too). It sits
beside Go back / Go forward because it answers that group's question from
the other end — those walk the trail you made, this jumps to the places
you named in advance. Unlike `ced fav list`, the picker offers only what
actually exists in the open project: every row there is something you can
press Enter on.

**Right-click a folder in the tree → "Add to favorites…"** binds it
without leaving the editor. The prompt defaults the name to the folder's
own and carries a `[scope: global]` chip — `alt+s` flips it to this
project only.

`≡` → File → **Manage favorites…** is the maintenance surface: this
project's overrides, under a drill-in row for the global set. Pick any
entry to go to it, rename it, re-point it, override it here, or remove
it. Unlike the Go-to picker this one lists entries whose folders are
missing — those are the ones you came to fix.

### Open in $EDITOR

Right-click any file **or folder** in the tree (the project root
included) and hand it to your own editor — `≡` → File has the same row.
`$VISUAL` wins over `$EDITOR`, as the convention intends, and the row
names what it will run rather than the variable:

```
┌──────────────────────┐
│ Rename               │
│ Delete               │
│ …                    │
│ Add to favorites…    │   ← folders
│ Open in nvim         │   ← always, files and folders alike
│ Open in Finder       │   ← "Open file manager" off macOS
│ Open in terminal     │
│ Shell command…       │
│ Refresh              │   ← re-reads the whole tree now
│ Run in terminal…     │   ← executables
└──────────────────────┘
```

Inside [cats](https://github.com/rohanthewiz/cats) it opens a sibling
pane beside you — a real pty, so `vim`, `emacs` and `helix` all work.
Anywhere else the command is **staged** on ced's own terminal line for
you to press Enter on: that panel is a REPL strip rather than a pty, so a
full-screen editor needs a real terminal, but `code`, `subl` and
`ced --remote` run there fine.

With neither variable set the row still appears, reading
`Open in $EDITOR`, and tells you what to set rather than quietly going
missing.

### Open in Finder, Open in terminal, Shell command…

Three more rows under it, on every file and folder (root included), each
with a `≡` → File twin that acts on the active file or, with none open,
the project:

- **Open in Finder** reveals a file (selected in its folder) or opens a
  folder. Off macOS it reads **Open file manager** and uses `xdg-open`;
  on a box with no desktop (`$DISPLAY` unset — the usual SSH case) it
  says so instead.
- **Open in terminal** opens a shell in the entry's folder (a file means
  its parent). Which terminal is the `"terminal"` key in
  `~/.config/ced/config.json`:

  ```json
  { "terminal": "auto" }                     // default: a cats pane inside cats,
                                             // a tmux split inside tmux,
                                             // else ced's own terminal panel
  { "terminal": "ced" }                      // always ced's terminal panel
  { "terminal": "tmux" }                     // tmux split-window (or "cats")
  { "terminal": "open -a Ghostty {{DIR}}" }  // anything else: your own command
  ```

  A custom command runs under `sh` from inside the folder, with `{{DIR}}`
  replaced by the folder's path (quoted) — `open -a iTerm {{DIR}}`,
  `kitty --directory {{DIR}}`, `wezterm start --cwd {{DIR}}`,
  `tmux new-window -c {{DIR}}`. `"tmux"` / `"cats"` outside tmux / cats
  fall back to ced's panel and say why.
- **Shell command…** asks for a command and runs it in ced's terminal
  panel with **`{{DIR_ENTRY}}`** replaced by the entry's path — e.g.
  `ls -la {{DIR_ENTRY}}`, `du -sh {{DIR_ENTRY}}`. `{{DIR}}` is the
  entry's folder (`cd {{DIR}} && make`); with neither placeholder the path
  is appended (`wc -l` → `wc -l <file>`). Paths go in absolute and
  shell-quoted, so don't add quotes of your own (a quoted
  `"{{DIR_ENTRY}}"` is handled anyway). The prompt remembers your
  commands *as templates* — Up or `▾` recalls one for the next entry.

Bare `ced` always opens the current directory — `cd myproj && ced` means
what it says. What comes back with you is the **tabs**: each folder
remembers which files were open and where the cursors were, and reopening
it restores them. `≡` → File → **Open folder…** / **Recent folders…**
switches projects without leaving the editor — or click the gold **⭑** after
the project name at the top of the file tree for the same recent list.
The picker has two panes, switched with `Tab` or by clicking the tabs on
its title row (each shows its count, or its match count while you type).
It opens on **Local**: this project's own recent folders (the same rows as
**Recent locations…**), which reveal in the tree instead of switching.
**Global** lists other projects (it opens there when this project has no
folder history yet). Inside cats, picking another
project doesn't re-root this editor: it switches to a ced already open on
that folder, or else opens a new ced tab in the folder's workspace — or in
the current workspace when the folder has no workspace or it's asleep.
**Disable session restore**
in the same group turns the tab restore off (folders are still
remembered, so the recent list keeps working).

To open one file from **anywhere on disk** without switching projects —
`~/.zshrc`, a config under `/etc`, a README in a sibling repo — use `≡` →
File → **Open file…** (`⌘O` where `Cmd` arrives). Type a path: absolute,
`~/…`, or relative to the project root. The field starts on the folder of
the file you're looking at, and `Tab` completes one segment at a time like
a shell (several matches are listed under the field; dotfiles appear once
you type the `.`). A typo or a folder puts the prompt back with your text
intact and the reason underneath. The file joins **Recent files**, so `⌘E`
/ `Esc B` brings it back later.

Then:

- Click a file in the tree to open it. Drag a file or folder onto another
  folder to move it (ced asks first).
- Click a tab to switch, click the `×` to close it. **Right-click a
  tab** for that file's menu:
  - *Reveal in file tree* — expands the folders and selects the file.
  - *Show uncommitted changes* — the git panel, opened on this file's
    diff (or a flash saying it has none).
  - *Show git history* — the git log filtered to this file (`p:` query,
    renames followed).
  - *Compare with clipboard*, *Preview* (markdown files), *Format file*.
  - *Validate file* — ced's own JSON / CSV / PostgreSQL (`.pgsql`,
    `.psql`) check plus whatever the language server last reported; the
    caret lands on the first error.
  - *Restore (discard changes)…* — puts the file back the way the last
    commit has it (staged changes too), after a confirm that says how
    many lines go. An open tab reloads, and one Undo brings your text
    back. Also on the file tree's right-click (*Git restore…*).
  - *Split editor right* — the file in a second view beside the one you are
    in. With two views it reads *Show in other view*, and *Close split* goes
    back to one. See [Two views side by side](#two-views-side-by-side).
  - *Move to split →* / *Copy to split →* (inside cats) — open the file
    in a pane beside this one; Move then closes the tab here. An
    unsaved tab is saved first, since the second editor reads the disk.
  - *Add to group…* / *Remove from group* — see tab groups below.
  - *Zip file*, *Copy to…* / *Move to…* (into any folder on disk — see above),
    *Copy relative / absolute path*, *Copy reference (path:line)*
    (`/abs/path/file.go:42`, the caret's line), *Close tab*, *Close other tabs*
    (unsaved tabs are kept).

  Rows that show you something about the file (compare, preview,
  format, validate) bring the tab to the front first; the rest act on
  it in place. Every row is also a ≡ row for terminals that swallow the
  right button: Nav → *Reveal file in tree*, File → *Validate file* /
  *Close other tabs*, Git → *Show file's uncommitted changes* / *Show
  file's git history* / *Restore file (discard changes)…*, View → *Split editor right* /
  *Focus other view* (then the tab) / *Close split*, Cats → *Move to split →* / *Open in split →*.
- **Tab groups.** *Add to group…* on a tab starts or joins a group
  named with up to 4 letters or digits. There are two kinds:
  - **Folder** — every open file under that folder belongs, including
    ones you open later. Start one from a tab (*Add to group…*), or
    right-click the folder in the tree → *New tab group…* (≡ File →
    *Tab groups…* offers the tree's active folder too).
  - **Ad-hoc** — tabs you pick by hand.

  A group's tabs sit together behind a coloured chip (` api `) and are
  underlined. Click the chip to collapse the group to `api +3`; the
  active tab always stays visible. Right-click the chip to Collapse /
  Expand, Switch to a tab in the group, Rename, Change colour (each
  group gets a different one automatically; the picker shows the
  theme's six syntax hues), Make ad-hoc (freeze a folder group's
  members), Close the group's tabs (unsaved ones are kept) or Ungroup.
  ≡ File → *Add tab to group…* and *Tab groups…* are the keyboard
  doors. Groups are remembered per project with the session.

  The underline takes the group's colour in terminals known to handle
  coloured underlines: inside cats or a current tmux (one that sets
  `TERM_PROGRAM`), and in kitty, Ghostty, WezTerm, iTerm2, foot,
  Alacritty, Konsole, VTE-based terminals, VS Code, Windows Terminal
  and Zellij. Elsewhere it's a plain underline,
  because a terminal that doesn't know the sequence can read it as
  *blink*. If ssh hides a capable terminal from ced, override the
  check in `~/.config/ced/config.json`:

  The same check decides whether a problem in the code gets a wavy
  underline and a misspelled struct tag a dotted one, each in its own
  colour, or a plain line. Inside tmux these also need
  `set -as terminal-features ',*:usstyle'` in `~/.tmux.conf`.

  ```jsonc
  { "underlinecolor": "auto" }   // default: decide from the environment
  { "underlinecolor": "on" }     // always colour it
  { "underlinecolor": "off" }    // always plain
  ```
- Click `≡` (top-left), right-click anywhere, or double-tap `Esc`
  for the action menu — including New file, Rename, Delete.
- The red `✕` just left of `≡` closes the editor. It always asks first:
  "Close the editor?" (Yes is the default), or Save / Discard / Cancel
  (Save is the default) when files have unsaved changes. `Esc q` and `≡` → Quit do the same.
- If your terminal forwards Button3, right-click on a file or folder
  in the tree opens a per-item context menu (New File on folders,
  Rename, Move to Trash, Delete, Copy / Paste, Copy to…, Move to…). macOS Terminal + tmux often
  swallows right-click, so all of those actions also live in the main
  `≡` menu.
- With two views open, click in one to work there, and drag the line
  between them to divide the room.
- Drag the splitter between a side panel and the editor to resize it,
  or a bottom panel's header rule to change its height. Click a panel's
  `✕` to put it away — see [Tool windows](#tool-windows).
- Click and drag in the editor to select; drag past the top or bottom
  edge to auto-scroll the selection.
- **Alt+click** in the editor drops an extra caret instead of moving the
  one you have — see [Multi-line editing](#multi-line-editing).

### Hotkeys

ced deliberately avoids `Ctrl+`-style shortcuts (they fight `tmux`,
`zellij`, and the terminal itself — `Ctrl+S` is XOFF flow control on a
real terminal). Instead, **`Esc` is the leader key**: tap `Esc`, then
within half a second tap one of the letters below.

| Combo       | Action               |
| ----------- | -------------------- |
| `Esc Esc`   | Open ≡ menu          |
| `Esc ?`     | Show every leader key |
| `Esc s`     | Save                 |
| `Esc u`     | Undo                 |
| `Esc r`     | Redo                 |
| `Esc z`     | Undo (same as `Esc u`) |
| `Esc Z`     | Redo (same as `Esc r`) |
| `Esc w`     | Close tab            |
| `Esc q`     | Quit                 |
| `Esc n`     | New file             |
| `Esc t`     | Toggle file tree     |
| `Esc T`     | Focus file tree      |
| `Esc ,`     | Previous tab         |
| `Esc .`     | Next tab             |
| `Esc b`     | Switch tab…          |
| `Esc o`     | Back (where you were before the last jump) |
| `Esc O`     | Forward              |
| `Esc =`     | Grow panel           |
| `Esc -`     | Shrink panel         |
| `` Esc ` `` | Terminal             |
| `Esc ~`     | Terminal locations (clickable `file:line` in its output) |
| `Esc /`     | Toggle line comment  |
| `Esc f`     | Find in file         |
| `Esc F`     | Find all in file (list every match) |
| `Esc e`     | Replace in file      |
| `Esc P`     | Find all in project  |
| `Esc j`     | Go to line           |
| `Esc p`     | Find file in project |
| `Esc B`     | Recent files         |
| `Esc k`     | Command palette      |
| `Esc m`     | Add caret below      |
| `Esc M`     | Add caret above      |
| `Esc *`     | Add next occurrence  |
| `Esc &`     | Select all occurrences |
| `Esc d`     | Go to definition (or its usages) |
| `Esc D`     | Go to symbol in file |
| `Esc R`     | Find references      |
| `Esc E`     | Rename symbol        |
| `Esc c`     | Code actions         |
| `Esc i`     | Hover info + diagnostics at the caret |
| `Esc I`     | Signature help       |
| `Esc Space` | Completions          |
| `Esc !`     | Problems panel       |
| `Esc %`     | Go to matching bracket |
| `Esc v`     | Markdown preview     |
| `Esc h`     | Next change (git)    |
| `Esc H`     | Previous change (git) |
| `Esc A`     | Blame                |
| `Esc g`     | Git panel            |
| `Esc G`     | Commit all changes…  |
| `Esc L`     | Git log              |
| `Esc S`     | Search git history   |
| `Esc a`     | AI prefix (table below) |
| `Esc x`     | Plugin prefix (below) |
| `Esc C`     | Cats prefix (inside cats) |

A lone `Esc` is harmless — if you don't follow it with a bound key
within the window, your next keystroke goes to the editor as normal,
so accidental `Esc` taps never swallow a real character.

Forgot a key? **`Esc ?`** pulls up a band at the bottom listing every
leader binding. Type the key, or click the row, and the band goes away.
Pause after a prefix (`Esc a`, `Esc x`, `Esc C`) and the band shows that
prefix's keys on its own.

**`Esc a` is the AI prefix** — everything the chat agent touches lives one
key deeper. Tap `Esc a` and the status bar lists your options; you have two
seconds to pick one.

| Combo       | Action                          |
| ----------- | ------------------------------- |
| `Esc a c`   | Chat panel (focus, or toggle)   |
| `Esc a x`   | New chat (saves the current one)|
| `Esc a r`   | Recent chats…                   |
| `Esc a z`   | Summarize selection / file      |
| `Esc a n`   | Send to GoNotes as a note       |
| `Esc a s`   | Use skill in chat               |
| `Esc a a`   | Attach current file / selection |
| `Esc a f`   | Attach file…                    |
| `Esc a m`   | Chat model                      |
| `Esc a b`   | Chat backend (agent)            |
| `Esc a t`   | Tools — MCP servers             |

**`Esc x` is the plugin prefix** — whatever keys your own plugins asked
for. Tap `Esc x` and the status bar lists them; with no plugins
installed it says so and stays out of your way. See
[Plugins](#plugins).

Unlike a lone `Esc`, a chord that misses **is** swallowed: `Esc a` is two
deliberate keys, so a mistyped second key tells you what's bound instead of
dropping a stray character into your code. `Esc` gets you out of a
half-typed chord.

Everything reachable by hotkey is also reachable from the `≡` menu —
the hotkeys are just a faster path for the actions you reach for most.
The reverse is not true: some verbs have no `Esc` key at all — **Select all**
is ≡ **Edit ▸ Select all** (also under ≡ **File**, and `⌘A`, where `Cmd` arrives), for instance — and the command palette
(`Esc k`) finds any of them by name.

#### Command-key accelerators

If your terminal forwards the `Cmd` key — kitty, Ghostty, WezTerm, or a
cats pane — ced also answers the chords your hands already know from
every other editor. Every one of them is a second door onto something
the `Esc` table or the `≡` menu already does, so nothing is lost in a
terminal that keeps `Cmd` for itself — and in that case the chord simply
does nothing rather than something surprising. The host decides which
chords arrive: cats hands an editor pane the ones its help overlay
lists, and most terminals keep `⌘W` for closing their own window.

| Chord | Action | Same as |
| --- | --- | --- |
| `⌘S` | Save | `Esc s` |
| `⌘P` | Find file | `Esc p` |
| `⌘⇧P` | Command palette | `Esc k` |
| `⌘O` | Open file | ≡ **File ▸ Open file…** — a typed path, anywhere on disk |
| `⌘F` | Find all in file | `Esc F` |
| `⌘⇧F` | Find all in project | `Esc P` |
| `⌘W` | Close tab | `Esc w` |
| `⌘D` | Duplicate line | ≡ **Edit ▸ Duplicate line** (`Ctrl-D`) |
| `⌘/` | Toggle comment | `Esc /` |
| `⌘L` | Go to line | `Esc j` |
| `⌘G` | Git panel | `Esc g` |
| `⌘E` | Recent files | `Esc B` |
| `⌘A` | Select all | ≡ **Edit ▸ Select all** |
| `⌘[` | Go back | `Esc o` |
| `⌘]` | Go forward | `Esc O` |
| `⌘←` / `⌘→` | Start / end of the line (`⇧` selects) | `Home` / `End` |
| `⌘↑` / `⌘↓` | Top / end of the file (`⇧` selects) | `Esc j`, or `PgUp` / `PgDn` |
| `⌘C` / `⌘V` / `⌘Z` | Copy / paste / undo | ≡ **Edit**; each panel takes its own paste |

#### Alt chords inside dialogs

While a dialog, a prompt or the find bar is up, it owns the keyboard:
`Esc` leaders and the `≡` menu can't reach its buttons. So every button
there has an `Alt` twin, which works whether or not a narrow terminal had
room to draw the button. The surface takes the chord before the leader
table sees it, so these never fire an `Esc` key, even inside tmux.

Inside tmux (or another terminal without the kitty keyboard protocol),
`Alt+Enter` does nothing in a dialog: the terminal sends it as the same
bytes as a quick `Esc`, `Enter`, so ced can't tell "submit" from
"cancel" and does neither. Press `Enter` or `Esc`. The find bar is the
exception: there `Alt+Enter` closes the bar and stays on the match,
which is also a safe answer to a quick `Esc`, `Enter`.

| Where | Chord | Does |
| --- | --- | --- |
| Find bar | `alt+c` | Match case on / off (`Aa`) |
| Find bar | `alt+w` | Whole word on / off (`\|W\|`) |
| Find bar | `alt+r` | Regex on / off (`.*`) |
| Find bar | `alt+a` | Replace all (**All**, with the replace row open) |
| Find prompts | `alt+c` | `[case: …]` — match case on / off |
| Find prompts | `alt+w` | `[word: …]` — whole word on / off |
| Find prompts | `alt+r` | `[regex: …]` — regex on / off |
| Find prompts | `alt+x` | Clear the field (the `×` at its end) |
| Commit message | `alt+a` | `[ ✦ AI ]` — have your chat agent draft the message |
| Commit message | `alt+t` | `[trailer: …]` — the agent's `Co-Authored-By` line on / off (drafted messages only) |
| GoNotes title | `alt+a` | `[ ✦ AI ]` — have your chat agent draft the title |
| GoNotes title | `alt+p` | `[private: …]` — send the note to GoNotes' private database |
| Label bookmark | `alt+c` | `[Clear name]` — remove the bookmark's name (named bookmarks only) |
| Add to favorites | `alt+s` | `[scope: …]` — this project or global |
| Cherry-pick | `alt+a` | Select all (the visible rows) |
| Cherry-pick | `alt+x` | Add git's "(cherry picked from …)" line on / off |
| Cherry-pick | `alt+s` | Stage only, no commit (`--no-commit`) on / off |
| Cherry-pick | `alt+b` | Change the branch to pick from |
| Cherry-pick | `alt+d` | Open / close the diff preview |
| Cherry-pick | `alt+v` | Preview side by side / unified |
| Cherry-pick | `alt+n` / `alt+p` | Next / previous change in the preview |
| Reformat JSON | `alt+a` | **Select all** / **Select none** (the visible keys) |
| Reformat JSON | `alt+i` | **Invert** the visible keys' ticks |
| Reformat JSON | `alt+p` | `[ ] pretty-print` on / off |
| Reformat JSON | `alt+e` | `[ ] hide records left empty` on / off |
| Reformat JSON | `alt+c` | **Copy** the result to the clipboard |
| Change view | `alt+r` | **Revert change** |
| Change view | `alt+n` / `alt+p` | **Next ▸** / **◂ Prev** change in the file |
| Change view | `alt+s` | **Side by side** |
| Recent folders / locations | `alt+r` | `⧉` on the **MRU** heading — copy those folders |
| Recent folders / locations | `alt+f` | `⧉` on the **MFU** heading — copy those folders |

"Find prompts" are the prompts of **Find all in file**, **Find all in
project** and **Find all in folder**. Three `Alt` keys aren't button
twins and so aren't listed: `alt+↑` / `alt+↓` scroll the cherry-pick and
Reformat JSON previews, `alt+Enter` in the find bar closes it and stays
on the match (where `Esc` goes back), and `alt+Enter` breaks a line in
the chat composer.

### The ≡ menu, row by row

Every row of the `≡` menu, section by section, in the order the menu
draws them. **Key** is the hint the menu prints beside the row (empty
when the verb has no key — the command palette, `Esc k`, still finds it
by name). A row whose label changes with state lists each form it takes;
`<…>` stands for the part that varies. The menu's pinned top — the
palette's search box and **Expand / Collapse all sections** — sits above
these, and two groups are yours rather than ced's: **Plugin commands**
(your [plugins](#plugins)) and your
[custom actions](#custom-actions-open-remote-files-on-your-laptop).

A row that can't act right now is either dimmed (nothing to act on —
no selection, no second tab) or, when the fix is something you can do,
still clickable and says why (install a binary, export `$EDITOR`).

#### File

| Row | Key | What it does |
| --- | --- | --- |
| `Open file…` | | Open any file on disk by typed path; `Tab` completes the last segment. Doesn't re-root. Also `⌘O`. |
| `Open folder…` | | Re-root the editor on another folder (offers to save unsaved tabs first). |
| `Recent folders…` | | Two-pane picker: this repository's recent locations, and every folder ced has opened. |
| `Manage favorites…` | | Add, rename, and remove [favorite locations](#favorite-locations), project and global. |
| `Disable session restore` / `Enable session restore` | | Whether opening a folder reopens its tabs (`"session"`). |
| `Recovered edits…` / `Recovered edits (<n>)…` | | Edits ced saved aside when it couldn't ask (a crash, a killed pane), newest first: open the rescued copy, compare it with the file, or read why it was written. The count says there are some. |
| `Remote open: on` / `Remote open: off` / `Remote open: unavailable` | | Whether `ced --remote` / `--wait` in another pane can hand this editor a file (`"remote"`). |
| `New file` / `New file (in <folder>)` | `esc n` | Create a file in the active folder. |
| `New folder` / `New folder (in <folder>)` | | Create a folder in the active folder. |
| `Save` | `esc s` | Save the active tab (Go files are formatted as they save). |
| `Format file` | | Run the file's formatter now — the only way non-Go files are formatted. See [Formatting](#formatting). |
| `Validate file` | | Check the file now: ced's own JSON / CSV / PostgreSQL (`.pgsql`, `.psql`) parse plus what the language server and plugins last reported. |
| `Reformat JSON (pick keys)…` | | Tick which top-level keys JSON records keep — a JSON-lines log, an array of objects, or one object — with a live preview; apply to the file or selection (one undo step) or copy. See [Reformat JSON by picking keys](#reformat-json-by-picking-keys). |
| `Convert file to UTF-8…` | | After asking, write a file that was read as Windows-1252 as UTF-8 from its next save. See [Files that aren't UTF-8](#files-that-arent-utf-8). |
| `Revert file` | | Put the buffer back to how it was when you opened it (Undo recovers it). |
| `Disable auto-save` / `Enable auto-save` | | Save dirty tabs after an idle pause (`"autosave"`, `"autosavedelay"`). |
| `Save & close tab` | | Save, then close. The save is the usual one, so a Go file is formatted. |
| `Close tab` | `esc w` | Close the active tab (asks about unsaved edits). |
| `Close other tabs` | | Close every other tab; tabs with unsaved edits are kept. |
| `Add tab to group…` | | Put the active tab into a tab group (new or existing). |
| `Tab groups…` | | Every tab group, each with its own menu — plus a new folder group for the active folder. |
| `Rename file` | | Rename the active file. |
| `Trash file` | | Move the active file to the Trash, saving unsaved edits into it first. |
| `Delete file` | | Delete the active file for good (asks first). |
| `Rename folder` / `Rename folder (<folder>)` | | Rename the active folder. |
| `Trash folder` / `Trash folder (<folder>)` | | Move the active folder to the Trash. |
| `Delete folder` / `Delete folder (<folder>)` | | Delete the active folder for good (asks first). |
| `Copy file` | | Put the active file on the file clipboard, for a later **Paste** here, in another ced, or in Finder. |
| `Copy file to…` | | Copy the active file into a typed folder anywhere on disk. |
| `Move file to…` | | Move the active file into a typed folder; its tab follows. |
| `Copy folder` / `Copy folder (<folder>)` | | Put the active folder on the file clipboard. |
| `Copy project folder to…` / `Copy folder (<folder>) to…` | | Copy the active folder (or the whole project) into a typed folder. |
| `Move folder to…` / `Move folder (<folder>) to…` | | Move the active folder into a typed folder; open tabs inside it follow. |
| `Paste file/folder` | | Paste the files copied last, in ced or in Finder, into the active folder; never overwrites. |
| `Move file/folder here` | | Move them into the active folder instead of pasting a copy. |
| `Undo move` / `Undo move of <name>` | | Take the last move back, open tabs and all. Never overwrites. |
| `Zip file` | | Zip the active file. |
| `Zip folder` / `Zip folder (<folder>)` | | Zip the active folder (or the project). |
| `Extract archive…` / `Extract <name>` | | Unpack the archive selected in the tree beside itself, or pick one from the active folder. |
| `Copy file name` | | Copy the active file's name to the clipboard. |
| `Copy relative path` | | Copy its project-relative path. |
| `Copy absolute path` | | Copy its absolute path. |
| `Copy reference (path:line)` | | Copy `<absolute path>:<line>` for the caret's line. |
| `Select all` | | Select the whole buffer (the same row as under Edit). |
| `Open in $EDITOR` | | Open the active file in your own `$VISUAL` / `$EDITOR`; the row names it. See [Open in $EDITOR](#open-in-editor). |
| `Open in Finder` / `Open file manager` | | Show the active file (or the project) in the host's file manager. |
| `Open in terminal` | | A terminal in the active file's folder: a cats pane, a tmux split, or ced's panel (`"terminal"`). |
| `Shell command on file…` / `Shell command on project…` | | Run a shell command template on the active file or the project (`{{DIR_ENTRY}}`, `{{DIR}}`). |
| `File tree actions…` / `Selected items (<n>)…` | | The tree's verbs as a picker — on the ticked items when you have marked some. |
| `Run file in terminal…` / `Run <file> in terminal…` | | Stage the active executable file on the terminal's command line. |

#### File ▸ Compare

| Row | Key | What it does |
| --- | --- | --- |
| `Compare with file…` | | Diff the active buffer against a file you pick. |
| `Compare with saved copy` | | Diff the buffer against what's on disk — your unsaved edits. |
| `Compare with clipboard` | | Diff against the clipboard: at once inside cats, else the panel waits for `⌘V`. |
| `Compare with pasted text` | | Open the compare panel waiting for text you paste. |
| `Show compare panel` / `Hide compare panel` | | Bring the last comparison back, or put it away. |
| `Revert a change in the compare view…` | | Pick one change from the comparison and undo it in the buffer (while editing in the pane: one of its changes). |

#### Edit

| Row | Key | What it does |
| --- | --- | --- |
| `Undo` | `esc u` | Undo. (Right after a file move, with the tree focused, it takes the move back.) Each tab keeps its last 500 steps (up to 32MB); the first time a tab starts dropping its oldest ones, the status bar says so. |
| `Redo` | `esc r` | Redo. |
| `Copy selection` | `cmd+c` | Copy the selection (OSC 52, so it reaches your laptop's clipboard over ssh). |
| `Cut selection` | | Copy the selection, then delete it. |
| `Paste` | `cmd+v` | Paste ced's last copy. |
| `Select all` | | Select the whole buffer. Also `⌘A`. |
| `Toggle line comment` | `esc /` | Comment or uncomment the selected lines. |
| `Duplicate line` | `ctrl+d` | Duplicate the line (or the selected lines) below. |
| `Move line up` | `alt+↑` | Move the line (or selected lines) up. |
| `Move line down` | `alt+↓` | Move them down. |
| `Add caret below` | `esc m` | Add a caret on the next line. See [Multi-line editing](#multi-line-editing). |
| `Add caret above` | `esc M` | Add a caret on the line above. |
| `Add next occurrence` | `esc *` | Add a caret at the next occurrence of the selection or word. |
| `Select all occurrences` | `esc &` | A caret at every occurrence in the file. |
| `Clear extra carets` | `esc` | Back to one caret. |

#### View

| Row | Key | What it does |
| --- | --- | --- |
| `Hide file explorer` / `Show file explorer` | `esc t` | Show or hide the file tree. |
| `Focus file tree` | `esc T` | Move the keyboard into the file tree. |
| `Refresh file tree` | | Re-read the tree from disk now. |
| `Lock file tree width` / `Auto-fit file tree width` | | Whether the tree widens itself to fit its rows (`"treeautofit"`). |
| `Hide executable marks` / `Show executable marks` | | The `*` after executable files in the tree (`"execmarks"`). |
| `Show terminal` / `Hide terminal` | `` esc ` `` | The embedded terminal panel. |
| `Dock terminal left` / `Dock terminal at bottom` | | One-pick preset for the terminal's edge. |
| `Tool windows… (<n> shown)` | | Every tool window with its state and edge; pick one to show or hide it. See [Tool windows](#tool-windows). |
| `Move tool window…` | | Pick a tool, then an edge. |
| `Reset tool layout` | | Everything back to tree left, editor the rest. |
| `Dock find-all results right` / `Dock find-all results at top` | | Where the Find-all list sits (`"findalldock"`). |
| `Focus mode` / `Leave focus mode` | | Only the text: every panel, the tab bar and the status bar go, and come back as they were. See [Focus mode](#focus-mode). |
| `Split editor right` | | A second view beside this one, on the same file. See [Two views side by side](#two-views-side-by-side). |
| `Focus other view` | | Go to the other of two views. |
| `Close split` | | Back to one view, the one you are in. |
| `Preview markdown` / `Show markdown source` | `esc v` | Rendered preview of the active markdown file. Click a link to follow it, or pick one with `Tab` and press `Enter` (see [Links in the markdown preview](#links-in-the-markdown-preview)). Drag across it to select text (copied on release, `⌘C` copies again); double-click a line to edit it. |
| `Soft wrap` / `Stop soft wrap` | | Wrap long lines of the active tab at the window edge. See [Soft wrap](#soft-wrap). |
| `Hide matching word highlight` / `Show matching word highlight` | | The box around other visible uses of the word at the caret (`"wordhl"`). |
| `Hide inlay hints` / `Show inlay hints` | | Language-server inlay hints at the ends of lines (`"inlayhints"`). |
| `Hide diagnostic note` / `Show diagnostic note` | | The caret line's worst problem painted after its end (`"diagnote"`). |
| `Stop spell-checking struct tags` / `Spell-check struct tags` | | Underline misspelled words in Go struct-tag names (`"spellcheck"`). See [Spelling in struct tags](#spelling-in-struct-tags). |
| `Diff view: side by side` / `Diff view: unified` | | Layout of every diff pane (`"diffview"`). See [Diff views](#diff-views). |
| `Diff view: ignore whitespace` / `Diff view: show whitespace changes` | | Hide whitespace-only changes in diff panes (this session only). |
| `Diff view: next change` | | Step the last-used diff pane to its next change. |
| `Diff view: previous change` | | Step it back. |
| `Diff view: edit the file` / `Diff view: stop editing` | | Edit the file in the last-used diff pane (compare panel or git panel), or go back to its hunks. See [Editing in a diff](#editing-in-a-diff). |
| `Theme: <name>…` | | Pick a colour theme; the row names the current one. See [Themes](#themes). |
| `Customize theme…` | | Write the current theme out as an editable `-custom` file and open it. |
| `Reload themes` | | Re-read `~/.config/ced/themes/`. |

#### View ▸ Book

See [Reading a folder as a book](#reading-a-folder-as-a-book).

| Row | Key | What it does |
| --- | --- | --- |
| `Read a folder as a book…` | | Asks for a folder of markdown files, anywhere on disk, and opens it where you left it. |
| `Go to chapter…` | | Every page of the book in a list you can filter. |
| `Find in book…` | | Search every page and list the hits by chapter. See [Finding in a preview](#finding-in-a-preview). |
| `Next chapter` | `→` | Turn the page. The key works while you are reading. |
| `Previous chapter` | `←` | Turn back. |
| `Show book contents` / `Hide book contents` | | The contents panel. With no book open it picks up the last one you read here. |
| `Close book` | | Put the book away and keep your place in it. Its page closes too, unless the other of two views shows it or its source. |

#### Find

| Row | Key | What it does |
| --- | --- | --- |
| `Find in file` | `esc f` | The find bar. See [Find in file](#find-in-file). |
| `Find all in file` | `esc F` | Every match in a live list that previews as you move. |
| `Find all: revert location` | | Put the caret back where the Find-all list started (for a pinned list). |
| `Replace in file` | `esc e` | The find bar with its replace field. |
| `Match case: off` / `Match case: on` | | Case-sensitive matching for every find surface. |
| `Whole word: off` / `Whole word: on` | | Whole-word matching. |
| `Regex: off` / `Regex: on` | | Treat queries as RE2 regular expressions. |
| `Find file in project` | `esc p` | Fuzzy file finder. See [Find file in project](#find-file-in-project). |
| `Find all in project` | `esc P` | Search every file's text. |
| `Find all in folder` / `Find all in folder (<folder>)` | | The same search, inside the active folder. |
| `Find files in folder` / `Find files in folder (<folder>)` | | The file finder, inside the active folder. |

#### Nav

| Row | Key | What it does |
| --- | --- | --- |
| `Go back` | `esc o / alt+←` | Back to where you were before the last jump. |
| `Go forward` | `esc O / alt+→` | Forward again. |
| `Next tab` | `esc .` | Next tab. |
| `Previous tab` | `esc ,` | Previous tab. |
| `Switch tab…` | `esc b` | Pick a tab by name. |
| `Reveal file in tree` | | Expand the tree to the active file and select it. |
| `Recent files…` / `Recent files… (not saved)` | `esc B` | Files you opened in this repository, most recent first. See [Recent files](#recent-files-and-recent-locations). |
| `Recent locations…` / `Recent locations… (not saved)` | | The folders you worked in, by recency and by frequency. |
| `Go to line…` | `esc j` | Jump to a line (`file:line:col` accepted). |
| `Go to favorite…` | | Jump to a named [favorite location](#favorite-locations). |
| `Toggle bookmark` | | Bookmark the caret's line, or remove its bookmark. See [Bookmarks](#bookmarks). |
| `Label bookmark…` | | Name the bookmark on the caret's line (adds one if missing). |
| `Next bookmark` | | Next bookmark in the project. |
| `Previous bookmark` | | Previous bookmark. |
| `Bookmarks…` / `Bookmarks… (not saved)` | | Every bookmark in a picker. |
| `Go to matching bracket` | `esc %` | Jump to the bracket matching the one at the caret. |
| `Go to terminal output location…` | `esc ~` | Pick a `file:line` the terminal printed and open it. |

#### Code

Needs a language server for the file — see
[Code intelligence](#code-intelligence-language-servers) — except
`Fix spelling at caret…`, which is ced's own.

| Row | Key | What it does |
| --- | --- | --- |
| `Completions` | `esc spc` | Completion list at the caret. |
| `Go to definition` | `esc d` | Jump to the definition (at the declaration, lists its uses). |
| `Find references…` | `esc R` | Every reference, in a list. |
| `Highlight symbol uses` | | Underline every use of the symbol in this file. |
| `Find incoming calls…` | | Every caller of the function at the caret. |
| `Go to implementation` | | Jump to (or list) implementations. |
| `Go to type definition` | | Jump to the type's definition. |
| `Hover info` | `esc i` | Docs and diagnostics for the caret. |
| `Signature help` | `esc I` | The call's signature with the current parameter marked. |
| `Go to symbol in file…` | `esc D` | Pick a symbol in this file. |
| `Go to symbol in project…` | | Search symbols across the project. |
| `Code actions…` / `Code actions for selection…` | `esc c` | The server's fixes and refactors for the caret or selection. |
| `Rename symbol…` | `esc E` | Rename across the project. |
| `Undo multi-file edit` / `Undo <edit> (<n> files)` | | Undo the last rename or code action that changed several files, as one step. |
| `Show problems` / `Hide problems` | `esc !` | The problems list. |
| `Next problem` | | Jump to the next diagnostic. |
| `Previous problem` | | Jump to the previous one. |
| `Fix spelling at caret…` | | Corrections for the misspelled struct-tag word at (or nearest) the caret, or add it to a dictionary. See [Spelling in struct tags](#spelling-in-struct-tags). |
| `Restart language server` / `Restart language server (<server>)` | | Restart (or retry) the file's language server. |

#### Git

| Row | Key | What it does |
| --- | --- | --- |
| `Next change` | `esc h` | Jump to the next changed block in this file. |
| `Previous change` | `esc H` | Jump to the previous one. |
| `Show change at caret…` | | The change view: the block's diff, the original, and **Revert change**. |
| `Show blame` / `Hide blame` | `esc A` | The blame column. When git takes a while (a long file, or a short one with deep history), the lines on screen are answered first and the rest fills in. Lines still waiting show `…`, and scrolling to them asks for them next. |
| `Blame this line…` | | The commit that last touched the caret's line. |
| `Show file's uncommitted changes` | | The git panel, on this file's diff. |
| `Show file's git history` | | The git log, filtered to this file. |
| `Blame style: dated bands` / `Blame style: compact` | | Switch the blame column's look (`"blamestyle"`). |
| `Git status…` | | `git status`, as a report. |
| `Stage file` | | `git add` the active file. |
| `Unstage file` | | Take it back out of the index. |
| `Restore file (discard changes)…` | | Throw away the file's changes back to HEAD (asks first, sized). |
| `Commit staged` | | Commit what's staged; prompts for the message. |
| `Commit all changes…` | `esc G` | Save unsaved tabs, then commit every change in the project — new and deleted files too; prompts for the message (✦ AI draft works here as well). |
| `Suggest commit message` | | Have the chat agent draft a message from the diff; it pre-fills the commit prompt. |
| `AI commit trailer: on` / `AI commit trailer: off` | | Whether an agent-drafted message gets a `Co-Authored-By` trailer (`"commitmsgtrailer"`). |
| `Push…` | | Push the current branch; git's output is shown afterwards and stays up until your next key or click — with `[ Open link ]` / `[ Copy link ]` when the remote printed a link (GitHub's "Create a pull request" URL). The link itself is clickable too. Azure DevOps prints none, so ced adds the link to its create-a-pull-request page for any branch but the default one. |
| `Show last push output` | | Reopen that output. |
| `Stash changes` | | `git stash`. |
| `Pop stash` | | `git stash pop`. |
| `Switch branch` | | Pick a branch to check out (or start a new one). |
| `Recent branches` | | Branches in the order you last used them. |
| `New branch…` | | Create and switch to a branch. |
| `Show git panel` / `Hide git panel` | `esc g` | Changed files with their diffs. |
| `Review all changes ▶` | | Walk every changed file's diff in the git panel, one after another. |
| `Git panel actions` | | The git panel's **Actions ▾** picker. |
| `Show git log` / `Hide git log` | `esc L` | The commit log — the current branch's, until you pick another. |
| `Search history…` | `esc S` | Open the git log with its filter box ready. |
| `Git log actions` | | The git log's **Actions ▾** picker. |
| `Git log branch…` | | Which history the git log shows: the current branch, all branches, or any other one (opens the log). |
| `Resolve conflicts…` | | Pick a conflicted file. See [merge conflicts](#cherry-picking-and-merge-conflicts). |
| `Resolve conflict at caret…` | | Choose a side for the conflict block under the caret. |
| `Compare conflict sides…` | | Diff the two sides of that block in the compare panel. |
| `Next conflict` | | Jump to the next conflict block. |
| `Previous conflict` | | Jump to the previous one. |
| `Show conflicts panel` / `Hide conflicts panel` | | The conflicts tool window: the operation, its files, Continue / Skip / Abort. |
| `Cherry-pick from branch…` | | Pick commits from another branch to apply here. |

#### AI ▸ Copilot

See [AI features](#ai-features-chat-agents--copilot-completions).

| Row | Key | What it does |
| --- | --- | --- |
| `Sign in to GitHub` / `Sign out` / `Sign out (<user>)` | | Copilot's device-flow sign-in, or sign out. |
| `Show <agent> chat` / `Hide <agent> chat` | `esc a c` | The chat panel. |
| `Chat agent: <agent>` | `esc a b` | Pick the chat backend (Copilot, Claude Code, Gemini). |
| `Chat model…` / `Chat model: <model>` | `esc a m` | Pick the agent's model. |
| `Disable auto-attach current file` / `Enable auto-attach current file` | | Whether each prompt carries the active file or selection (`"chatcontext"`). |
| `Block agent file changes (read-only chat)` / `Allow agent file changes` | | Whether the agent may write files at all (`"chatwrite"`). |
| `Attach current file to chat` / `Attach selection to chat` | `esc a a` | Attach it to the next prompt. |
| `Attach file to chat…` | `esc a f` | Pick a file to attach. |
| `Clear chat attachments` / `Clear chat attachments (<n>)` | | Drop what's attached. |
| `Summarize with AI…` / `Summarize selection (<n> lines)…` / `Summarize <file>…` | `esc a z` | Ask the agent to summarize the selection or file. |
| `Copy chat transcript` | | The whole conversation to the clipboard. |
| `New chat` / `New chat (saves this one)` | `esc a x` | Archive this conversation and start fresh. |
| `Recent chats…` | `esc a r` | Reopen an archived conversation to read. |
| `Disable inline suggestions` / `Enable inline suggestions` | | Copilot's ghost-text completions (`"suggestions"`). |
| `Disable Copilot` / `Enable Copilot` | | Whether ced runs the Copilot sidecar at all (`"copilot"`). |

#### AI ▸ MCP

| Row | Key | What it does |
| --- | --- | --- |
| `MCP servers… (<status>)` | `esc a t` | The servers in `mcp.json`, each with its actions (setup help when there are none). |
| `Reload MCP config` | | Re-read `~/.config/ced/mcp.json`. |
| `Copy last result` / `Copy last result (<tool>)` | | The last tool call's full result to the clipboard. |

#### AI ▸ Skills

| Row | Key | What it does |
| --- | --- | --- |
| `Use skill in chat… (<n>)` | `esc a s` | Send a skill's instructions to the agent. |
| `Open skill…` | | Open a skill's `SKILL.md` in a tab. |
| `Reload skills` | | Re-read the skill folders. |

#### Tools ▸ Notes

| Row | Key | What it does |
| --- | --- | --- |
| `Send to GoNotes…` / `Send selection to GoNotes…` / `Send <file> to GoNotes…` | `esc a n` | Save the selection or file as a note. See [Send to GoNotes](#send-to-gonotes). |

#### Tools ▸ Plugins

| Row | Key | What it does |
| --- | --- | --- |
| `Plugins… (<status>)` | | What loaded, what each plugin adds, and what failed. See [Plugins](#plugins). |
| `Reload plugins` | | Re-read `~/.config/ced/plugins/`. |
| `Disable plugins` / `Enable plugins` | | The kill switch for every plugin (`"plugins"`). |

#### Tools ▸ Help

| Row | Key | What it does |
| --- | --- | --- |
| `Keyboard reference` | `esc ?` | The key-bindings band: every `Esc` leader and what it does. |
| `Messages…` | | The last 50 status-bar messages with their times, newest first — the explanation you missed. Pick one to copy it. |
| `Open config.json` / `Open config.json (problem: <…>)` | | Open `~/.config/ced/config.json` as a tab (created as `{}` when missing). A config that failed to load names its problem in the row. |

#### Quit

| Row | Key | What it does |
| --- | --- | --- |
| `Quit editor` | `esc q` | Quit (asks about unsaved tabs). Same as the red `✕`. |

### Right-click menus

Three surfaces answer a right-click with a menu of their own: a row of
the file tree, a tab, and the code itself. Each menu is in runs of
related rows divided by a dotted rule, and lists only the rows that mean
something where you clicked — **Shown** says when a row appears. In the
tab and editor menus, a row that can't act right now (no selection, no
saved path) is dimmed rather than hidden. Every verb here also has a
`≡` row, because macOS Terminal and tmux often swallow the right-click.
`<…>` stands for the part of a label that varies.

#### File tree

| Row | Shown | What it does |
| --- | --- | --- |
| `New File` | folders, the project | Create a file in this folder (asks for the name). |
| `New Folder` | folders, the project | Create a folder in this folder. |
| `Find all in folder…` / `Find all in project…` | folders, the project | Search the text of every file under this folder (the project, on its root row). |
| `Find files in folder…` / `Find file in project…` | folders, the project | The file finder, limited to this folder. |
| `Rename` | not the project | Rename the file or folder. |
| `Move to Trash` | not the project | Move it to the Trash. Unsaved edits are saved into it first. |
| `Delete` | not the project | Delete it for good (asks first, naming any open tab with unsaved edits that the delete would close). |
| `Git restore…` | a file in a git repository | Throw away its uncommitted changes, back to `HEAD` (asks first, and says how much is lost). |
| `Copy` / `Copy <N> items` | not the project | Put it on the file clipboard, for **Paste** here, in another ced, or in Finder. On a ticked row, all the ticked ones. |
| `Copy to…` | everywhere | Copy it into a folder you type, anywhere on disk. |
| `Move to…` | not the project | Move it into a folder you type. Open tabs follow. |
| `Paste` | everywhere | Paste the files copied last, in ced or in Finder, into this folder (or this file's folder). |
| `Move here` | everywhere | Move them into this folder instead, leaving no original. |
| `Zip` | everywhere | Make a `.zip` of it, next to it. |
| `Extract` | archives | Unpack it, next to it (`.zip`, `.tar`, `.tar.gz`, `.tar.bz2`, `.tar.xz`, `.gz`, `.bz2`, `.xz`, `.7z`, `.rar`). |
| `Copy name` | everywhere | Put its name on the system clipboard. |
| `Copy rel path` | everywhere | Put its project-relative path on the system clipboard. |
| `Copy abs path` | everywhere | Put its absolute path on the system clipboard. |
| `Read as a book` | folders with Markdown files in them | Read the folder as one book. See [Reading a folder as a book](#reading-a-folder-as-a-book). |
| `Preview` / `Stop Preview` | Markdown files | Open the file rendered, or go back to its source. |
| `Soft Wrap` / `Stop Soft Wrap` | text files | Wrap the file's long lines at the pane edge, or stop. |
| `Select` / `Unselect` | not the project | Tick it into the tree's multi-selection. |
| `Selected (<n>)…` | something is ticked | Act on everything ticked: copy, move, zip, trash, delete… |
| `Add to favorites…` | folders, the project | Name this place, so `ced fav <name>` comes back to it. |
| `New tab group…` / `Tab group <name>…` | folders | Start a folder tab group here, or manage the one it has. |
| `Open in $EDITOR` / `Open in <editor>` | everywhere | Open it in your own `$VISUAL` / `$EDITOR`. |
| `Open in Finder` / `Open file manager` | everywhere | Show it in Finder (macOS), or open its folder (Linux). |
| `Open in terminal` | everywhere | A shell in its folder: a cats split, a tmux split, or ced's terminal. |
| `Shell command…` | everywhere | Run a command line with `{{DIR_ENTRY}}` / `{{DIR}}` filled in. |
| `Refresh` | everywhere | Re-read the whole tree from disk. |
| `Run in terminal…` | an executable file | Put `./name` on ced's terminal input line, ready for Enter. |

#### Tab

| Row | Shown | What it does |
| --- | --- | --- |
| `Reveal in file tree` | always | Expand the tree down to the file and select it. |
| `Show uncommitted changes` | always | The git panel on this file's diff. |
| `Show git history` | always | The git log, filtered to this file. |
| `Compare with clipboard` | always | Compare the tab with the text on the clipboard. |
| `Preview` / `Stop preview` | Markdown files | Show the tab rendered, or go back to its source. |
| `Format file` | always | Run the file's formatter (saves first). |
| `Validate file` | always | Check the file's syntax now (JSON, CSV, PostgreSQL). |
| `Restore (discard changes)…` | always | Back to `HEAD`, after asking. One **Undo** brings it back. |
| `Split editor right` | one view | This file in a second view beside the one you are in. See [Two views side by side](#two-views-side-by-side). |
| `Show in other view` | two views | This file in the view you are not in, and go there. |
| `Close split` | two views | Back to one view, the one you are in. |
| `Move to split →` | inside cats | Open the file in a new pane to the right, and close it here. |
| `Copy to split →` | inside cats | Open the file in a new pane to the right, too. |
| `Add to group…` | always | Add the tab to a tab group, or start one. |
| `Remove from group <name>` | a grouped tab | Take the tab out of its group. |
| `Zip file` | always | Make a `.zip` of the file, next to it. |
| `Copy to…` | always | Copy the file into a folder you type; unsaved edits are copied as shown. |
| `Move to…` | always | Move the file into a folder you type; the tab follows, unsaved edits and all. |
| `Copy file name` | always | Put the file's name on the system clipboard. |
| `Copy relative path` | always | Put its project-relative path on the system clipboard. |
| `Copy absolute path` | always | Put its absolute path on the system clipboard. |
| `Copy reference (path:line)` | always | Put `<absolute path>:<line>` for the tab's caret line on the system clipboard. |
| `Close tab` | always | Close this tab (asks about unsaved edits). |
| `Close other tabs` | always | Close every other tab, keeping any with unsaved edits. |

The menu acts on the tab you clicked, without bringing it to the front,
except for the rows whose answer is a view of the file or an edit to it
(Compare, Preview, Format, Validate, and the two that open it in the other
view).

#### Editor

| Row | Shown | What it does |
| --- | --- | --- |
| `Fix spelling of "<word>"…` | a misspelled struct-tag word | Corrections for the word, or add it to your or the project's dictionary. See [Spelling in struct tags](#spelling-in-struct-tags). |
| `Accept <side>` | inside a merge conflict | Keep one side of the conflict; `<side>` names it (`current`, `yours (main)`, …). |
| `Accept both` | inside a merge conflict | Keep both sides, in file order. |
| `Accept both, <side> first` | inside a merge conflict | Keep both, the lower side first. |
| `Accept base` | inside a diff3 conflict | Keep the common ancestor's text. |
| `Accept neither` | inside a merge conflict | Drop the whole block. |
| `Compare sides` / `Compare sides…` | inside a merge conflict | The two sides in the compare panel (a diff3 block first asks which pair). |
| `Completions` | always | Completions at the caret (language server). |
| `Go to definition` | always | Jump to where the symbol under the caret is defined. |
| `Find references` | always | List every use of the symbol. |
| `Highlight symbol uses` | always | Underline every use of the symbol in this file, writes marked. |
| `Go to implementation` | always | Jump to (or list) the symbol's implementations. |
| `Go to type definition` | always | Jump to the definition of the symbol's type. |
| `Rename symbol…` | always | Rename it across the project. |
| `Hover info` | always | The symbol's type and docs, and any diagnostics on the line. |
| `Code actions…` | always | The language server's fixes and refactors for this spot. |
| `Copy` | always | Copy the selection. |
| `Cut` | always | Cut the selection. |
| `Paste` | always | Paste at the caret. |
| `Select all` | always | Select the whole file. |
| `Compare selection with paste…` | always | Compare the selection with text you paste next. |
| `Toggle line comment` | languages with a line comment | Comment or uncomment the line, or every selected line. |
| `Split editor right` | one view | A second view beside this one, on the same file. See [Two views side by side](#two-views-side-by-side). |
| `Focus other view` | two views | Go to the view you didn't click in. |
| `Close split` | two views | Back to one view, the one you clicked in. |
| `Open in split →` | inside cats | This file in a new pane to the right. |
| `Open in split ↓` | inside cats | This file in a new pane below. |
| `Send selection to agent…` | inside cats, with a selection and an agent pane | Hand the selection to an agent running in another pane. |
| `Ask cats chat about selection` | inside cats, with a selection | Ask cats' own chat about the selected code. |
| `Summarize selection (<n>)…` | a selection | Ask ced's chat agent to summarize the selected lines. |
| `Send selection to GoNotes…` | a selection | Save the selection as a GoNotes note. |
| `Preview` | Markdown files | Show the file rendered. |
| `Soft Wrap` / `Stop Soft Wrap` | always | Wrap the file's long lines at the pane edge, or stop. |
| `Format file` | always | Run the file's formatter, as ≡ File → Format file (saves first; an untitled buffer or a file with no formatter says why). |
| `Add bookmark` / `Remove bookmark` | a saved file | Bookmark the clicked line, or remove its bookmark. |
| `Label bookmark…` | a bookmarked line | Give the bookmark a name. |
| `Copy reference (path:line)` | a saved file | Put `<absolute path>:<line>` for the clicked line on the system clipboard. |
| `Search project for "<word>"` | a word under the caret | Find all in project for that word (or a one-line selection). |
| `Git…` | in a repository | A picker: *Show change…* (on a changed line — the change bar's diff, with **Revert**), *Blame this file* / *Hide blame* (a saved file — the blame column, as `Esc A`), *Git status…*, *New branch…*. |
| `Leave focus mode` | in focus mode | Bring the panels and bars back. See [Focus mode](#focus-mode). |

The right-click puts the caret where you clicked first, so every
language-server row aims at the symbol you clicked — unless you clicked
inside your selection, which is kept for Copy, Cut and the selection
rows. A right-click on a line number opens the same menu aimed at that
line — the place for the line's own rows (bookmark, label, copy
reference), since a double-click on the number selects the line. A
line selected that way keeps its caret at the line's start, so the
bookmark and reference rows still aim at it.

### Multi-line editing

Several carets, one keystroke. Build a column with `Esc m` (add a caret
below) and `Esc M` (above), or **Alt+click** anywhere in the editor to
drop one exactly where you want it — Alt+click a caret again to take it
back. Then type, backspace, or press `End`: every caret does the same
thing at once.

| Gesture               | What it does                                  |
| --------------------- | --------------------------------------------- |
| `Esc m` / `Esc M`     | Add a caret below / above the column           |
| `Alt+click`           | Add or remove a caret at the pointer           |
| `Esc *`               | Select this word, then claim the next match    |
| `Esc &`               | A caret on every match in the file             |
| `Esc`                 | Back to one caret                              |

`Esc *` is the rename-a-local gesture: the first press selects the word
under the cursor, each press after that adds the next occurrence, and
then you type the new name once. Matching is whole-word and
case-sensitive, so claiming `count` never lands inside `counter`.

Because the leader repeats, `Esc m m m` builds a four-line column in one
gesture. The whole burst is **one undo step** — one `Esc u` puts every
line back. A plain click, a find hit, a jump to a definition, or `Esc`
collapses back to a single caret, so you can never be left typing into
lines you aren't looking at. The status bar says how many carets are
live whenever there's more than one.

### Overflow markers

Anything that scrolls — the editor, the file tree, the find-all list,
both panes of the changes panel and of the git log, the compare and
problems panels, the chat transcript and the terminal — puts a small **▴**
or **▾** in the last column of its first and last row when there is more
content that way. That is the whole
indicator: no rail, no thumb, no column permanently spent on chrome.

**Hover one** and a popup says how much:

```
  }                                                    ▾
                                    ┌───────────────────┐
                                    │ 1842 lines below  │
                                    │ 5 hits · 2 errors │
                                    └───────────────────┘
```

It counts in the unit the surface is made of: lines in the editor, a
diff and the terminal, rows in the tree and the (wrapped) chat
transcript, **files** in the changes panel's list, **commits** in the
log's, **results** in the find-all list, **problems** in the problems
panel — whose marker also turns red or amber when an error or warning
is among the rows out of view.

The second line appears when there is something out there worth naming,
and the marker takes that thing's **color**: red for an error below,
amber for find hits, the accent color for a cursor you have scrolled
away from. Precedence runs cursor → find hits → errors → warnings →
notes, so one cell always reports the loudest thing in the direction it
points. Only what is OFF SCREEN counts — on screen the gutter dot and
the find tint are already saying it, against the code itself.

Nothing gates the markers: they cost no layout, and a viewport that
silently runs on past its last row is the one thing an editor must never
do.

### Diff views

Every panel that shows a diff — the **compare panel**, the **git panel**'s
diff pane, the **git log**'s commit detail — carries the same four buttons
at the right of its header (the compare and git panels lead with a fifth,
**edit** — see [Editing in a diff](#editing-in-a-diff)):

```
─ Compare · other.go ↔ main.go ────────────── +3 −2 ─ ▲ ─ ▼ ─ split ─ ws ─ ⟳ ─ ✕ ─
  @@ -9,4 +9,5 @@ func run()                                             [↺]
   9 x := 1                       │ 9 x := 10
  10 y := 2                       │10 y := 2
                                  │11 z := 3
```

- **▲ / ▼** — previous / next change. A change is a run of changed lines,
  so a hunk with two separate edits is two stops. The change you're on is
  marked `▸`, the status bar says *Change 3 of 7*, and the ends stop
  rather than wrap.
- **split** — side by side: the old text on the left, the new on the
  right, each with its own line numbers. Removed and added lines are
  paired up in order; the longer run sits against a blank. Within a
  pair, the words that changed get a tinted background on both sides, so
  a one-word edit in a long line is found at a glance (two lines that
  share too little are left plain rather than lit end to end). File and
  hunk headers stay full width. Lit while on. One setting for every diff
  panel, remembered across sessions (`"diffview": "split"` in
  config.json).
- **ws** — ignore whitespace (git's `-w`): re-indents and re-spaced
  lines stop being differences. Lit while on; for this session only.
  The git panel's per-hunk **stage/revert** chips stand down while it's
  on — a whitespace-blind hunk doesn't apply cleanly — and the hunk
  picker says so.

**Reverting hunks.** The git panel's hunks keep their `[+]` stage /
`[↺]` revert chips in both layouts. The compare panel now has a `[↺]` on
every hunk too, whenever the new side is an open file (compare with a
file, the saved copy, the clipboard or pasted text): it puts that hunk's
old lines back into the **buffer** — one `Undo` step, not saved, no
confirm — and re-runs the comparison. A buffer you've typed in since the
diff is refused (⟳ re-diffs it) rather than patched in the wrong place.
≡ File → Compare → *Revert a change in the compare view…* is the
keyboard route.

**Keyboard.** ≡ View has *Diff view: side by side*, *Diff view: ignore
whitespace*, *Diff view: next change* and *Diff view: previous change*;
the steppers act on the diff panel you last clicked or scrolled. During
the git panel's review survey, `]` / `[` step changes. In the
cherry-pick dialog's preview: `alt+n` / `alt+p` step, `alt+v` flips side
by side. The change view (click a change bar's popup) has its own
**◂ Prev / Next ▸ / Side by side** row (`alt+p` / `alt+n` / `alt+s`).

**Copying from the git log.** ced owns the mouse, so the terminal's own
drag-select can't reach the panels. In the git log's commit detail,
**drag across the text** to select it; releasing **copies** it (to ced's
clipboard and, via OSC 52, the system's) and the status bar says how
many lines went. Rows clipped at the pane's edge copy whole; drag onto
the `…` to take the rest of a long line. In side-by-side mode the
selection stays on the side you started on and leaves out the `+`/`-`
prefixes and line numbers — the clean way to lift code. `Esc` or a
click elsewhere drops the highlight; `⌘C` re-copies it.

Not everywhere: the change-bar hover popup is too small for any of it
(click it for the change view, which has them), the cherry-pick preview
doesn't ignore whitespace (it shows exactly what a pick would apply), and
the git log offers no hunk revert (reverting history is the commit's
*Revert* action).

### Editing in a diff

The compare panel and the git panel's diff pane are editable, the way
IntelliJ's diff viewer is: **click the new side's text** (a context or `+`
line in unified view, the right half side by side) and the caret lands
there. Type, and the diff follows as you go.

```
─ Compare · main.go (saved) ↔ main.go ─────── +2 −1 ─ edit ─ ▲ ─ ▼ ─ split ─ ws ─ ⟳ ─ ✕ ─
  @@ -1,40 +1,41 @@ ✎ main.go (saved) ↔ main.go
   package main
   …
  -	timeout := 5                                                           [↺]
  +	timeout := 30█
  +	retries := 3
```

- **The whole file.** While editing, the pane shows every line of the
  file, not just the hunks, so the caret can go anywhere; changes stay
  coloured and **▲ / ▼** still jump between them. Long lines scroll
  sideways with the caret (or `Shift`+wheel over the pane).
- **It is the open file you're editing.** Keys go to the file's tab — the
  same buffer the editor shows, which follows the caret — so `Undo`,
  paste, `⌘` chords, `Esc s` and auto-save all work as usual. Nothing is
  saved that wouldn't be saved from the editor.
- **`[↺]` reverts one change** — the lines of that change go back to the
  old side, as one `Undo` step, unsaved. The chips sit in a lane of their
  own right of the text. ≡ File → Compare → *Revert a change in the
  compare view…* lists them for the keyboard.
- **Getting out.** Click anywhere outside the pane (the editor, the tree,
  another panel), press **edit** again, close the pane, or switch tabs.
  The pane goes back to its hunks, diffed against the file as it is
  now and scrolled to where you were. `Esc` does **not** end it — `Esc s`
  still saves and `Esc u` still undoes while you edit.

**Compare panel.** Any comparison whose new side is an open file
(compare with a file, the saved copy, the clipboard or pasted text) can
be edited, against the old side it was compared with; **⟳** re-reads that
old side. A selection snapshot and conflict sides can't — the pane says
why.

**Git panel.** Clicking the selected file's diff opens the file (if it
isn't already) and compares it with **HEAD** — the same "what a commit
would include" the panel shows, staged and unstaged together. A file
that isn't in HEAD yet (untracked, newly added) shows every line as
added. While you edit, the panel shows ced's own diff of the *buffer*,
so the per-hunk **stage / revert** chips stand down (git can't apply
hunks of text that isn't saved); when you leave, the buffer is
auto-saved (if auto-save is on) and git's diff comes back with your
edit in it. With auto-save off — or for a file auto-save can't write —
the review that comes back is git's diff of the file *on disk*, without
the edit: leaving says so, and the panel's header reads **● unsaved
edits aren't in this diff** for as long as the file you're looking at
has edits nothing is about to save. Save it and the review catches up.

**Keyboard.** ≡ View → *Diff view: edit the file* starts editing the
diff pane you last used, at the file's caret; the same row reads *Diff
view: stop editing* while you are.

### Button labels

Rest the pointer on a button for half a second and a small label says
what a click does, plus its keyboard shortcut when it has one:

```
 ✕  ≡ │ main.go × │ app.go × │
┌───────────────────────┐
│ Quit ced — asks first │
│ Esc q                 │
└───────────────────────┘
```

Labels cover the red **✕** (quit) and **≡** (menu) at the start of the
tab bar, each tab's **×**, status marker and group chip (and the tab
itself, which shows its full project-relative path), every clickable
status-bar segment (the file name, **⧉**, `Ln, Col`, the branch, …),
the find bar's `Aa` / `|W|` / `Find▾` / `Replace` / `All`, the find-all
list's **⟳ ◇ ◨** buttons, the tree's **⭑**, the **MRU** / **MFU**
headings and their **⧉ copy** in the Recent folders and Recent locations
pickers (what the initials stand for), and the header buttons of
the panels (**✕ ⟳ ⏹**, `Actions ▾`, the problems chips, the git log's
search modes, the Conflicts panel's Continue / Skip / Abort). A label
disappears when you move off the button, click, or press a key. It
needs a terminal that reports mouse motion; where none is reported,
every button still works and no label ever appears. Links in a markdown
preview get the same label, showing where they go.

### Reformat JSON by picking keys

**≡ File → Reformat JSON (pick keys)…** lists every top-level key in the
active file (or the selection) and rewrites the JSON keeping only the keys
you tick. A preview beside the list updates as you tick, so it also works
as a quick way to read a log through a filter.

```
┌ Reformat JSON · app.log ─────────────────────────────────────── esc ┐
│ JSON lines · 2431 records · 3 of 9 keys kept     lines 1–38 of 2431 │
│ [ ] app          2431 │{"level":"info","msg":"flushed 500 rows","ti… │
│ [ ] file         2431 │  me":"2026-01-02T03:04:05Z"}                 │
│ [x] level        2431 │{"level":"warn","msg":"retrying","time":"2…   │
│ [x] msg          2431 │                                              │
│ [x] time         2431 │                                              │
│ [ ] pretty-print  [ ] hide records left empty                       │
│ [ Select all ] [ Invert ]     [ Cancel ]  [ Copy ]  [ Apply to file ] │
└─────────────────────────────────────────────────────────────────────┘
```

- **What it reads:** a JSON-lines file (one object per line, which is what
  most structured loggers write), an array of objects, a single object, or
  pretty-printed objects one after another. In a log, lines that aren't a
  JSON object (a stack trace, a banner) are kept exactly as they are.
- **The list:** each key with how many records have it, in the order they
  first appear. All keys start ticked. To **drop** a few, untick them. To
  **keep** only a few, press **Select none** and tick those. `Space` ticks
  the highlighted key, and typing filters the list. **Select all / none**
  and **Invert** only change the keys the filter is showing.
- **The output:** each record keeps its own key order, and values are
  copied exactly as written (numbers, escapes and nested objects
  included). Only whitespace changes. **pretty-print** indents each record
  (using the file's own indent when it has one). **hide records left
  empty** drops records that had none of the ticked keys.
- **Apply to file / Apply to selection** (`Enter`) replaces the text as
  **one undo step** and doesn't save. **Copy** (`alt+c`) puts the result
  on the clipboard and leaves the file alone. If the file is reloaded
  while the dialog is open, Apply refuses rather than overwrite text you
  haven't seen.

The preview scrolls with the mouse wheel or `alt+↑` / `alt+↓`, `alt+PgUp`
/ `alt+PgDn`. Only top-level keys are listed. Text that isn't JSON says
why in the status bar (a broken document says where).

### Files that aren't UTF-8

ced reads a file as UTF-8 when its bytes are valid UTF-8, which is
nearly always. When they aren't — an old source file with Latin-1
comments, a Java `.properties` file, a spreadsheet export — it reads
the file as **Windows-1252** instead and writes it back the same way.
The status bar shows ` · cp1252` while such a file is active.

Nothing is lost by this, whatever the file really is. Windows-1252 has a
character for every byte value, so every byte you don't edit is written
back exactly. A Latin-1 or Windows-1252 file reads correctly. A file in
another encoding (Shift-JIS, say) shows garbled text where its non-ASCII
characters are, but it is still saved byte for byte.

The one thing Windows-1252 can't hold is a character outside it — `→`,
`✓`, Chinese text, emoji. If you type one:

- **Save** asks *Convert the file to UTF-8 and save it?*, naming the
  character and its line. Say no to keep the file as it is (delete the
  character, then save).
- **Auto-save** skips the file, and the status bar shows a red
  `cp1252 ✗` until you decide.

To convert on purpose, use `≡` → **File** → *Convert file to UTF-8…* or
click ` · cp1252` in the status bar. Either one asks first. The file
stays as it is on disk until its next save, and **Undo** does not reverse
the conversion. To back out before that save, close the tab without
saving.

ced never guesses at other encodings. Control characters (`ESC`, a
stray carriage return) show as a visible stand-in such as `␛` or `␍`
rather than being sent to your terminal.

### Soft wrap

Right-click a file in the tree and choose **Soft Wrap**: the file opens
with long lines folded across as many rows as they need, breaking between
words where it can. The same row is in the editor's own right-click menu
and in `≡` → **View**; on a wrapped file it reads **Stop Soft Wrap**.

Wrap is per file, and nothing about the file changes — it is only drawn
differently. While it's on, `↑`/`↓` move one screen row at a time (so a
long paragraph doesn't jump by the whole paragraph), `Home`/`End` still
go to the ends of the real line, and the status bar shows ` · wrap`
(click it to unwrap). A wrapped file stays wrapped when its tabs come
back in your next session.

### What the markdown preview draws

`Esc v` draws a markdown file as a document. Beyond headings, lists, code
and quotes:

- **Tables** never cut a cell. Text too long for its column runs on below,
  and when that makes it hard to see where a row ends, the rows get rules
  between them.
- **Boxed notes** as MkDocs has them: `!!! warning "Title"` with the text
  indented by four spaces under it. The colour says what kind it is: green
  for a tip, amber for a warning, red for a danger, plain for the rest.
  `??? note "Title"` is closed until you click its title or pick it with
  `Tab` and press `Enter`, and `???+` starts open. GitHub's alerts
  (`> [!NOTE]`, and the same for `TIP`, `IMPORTANT`, `WARNING` and
  `CAUTION`) are drawn as boxes too.
- **Mermaid diagrams**: flowcharts, state diagrams and sequence diagrams are
  drawn with boxes and arrows, to fit the pane. One laid out sideways is
  turned to run down the page when it is too wide. Find looks through the
  words in them, and a double-click on a box goes to its line in the source.
  Other kinds (`pie`, `gantt`, `classDiagram`, …), and a diagram with a
  statement ced doesn't know, show as their source, as does one the pane is
  too narrow for, which says so.
- **Images** on your disk are shown under the text that names them, in a
  terminal that can (see [Images](#images)). Click one for the whole pane.
  Elsewhere, and for a small icon or an image from the web, there is only its
  name, `▣ floor plan`, which is a link. An `<img src="…" alt="…">` tag is an
  image too; its `width` and `height` are ignored.
- **Tags that centre** what is between them (`<p align="center">`,
  `<div align="center">`, `<center>`) are left out, and what they centre is
  at the left like everything else.
- **Line breaks**: a line ending in two spaces or a backslash ends there, and
  so does one with a `<br>`, in a table cell as well.
- **Character references** are the character they name, in a link's address
  too: `&lt;` is `<`, `&copy;` is `©`, and `&nbsp;` is a space the line isn't
  broken at. In code they are shown as written.
- **HTML tags that say what markdown can** are drawn as the markdown would be:
  `<h1>` to `<h6>`, `<b>`, `<i>`, `<s>`, `<code>`, `<kbd>`, `<hr>` and the
  like. A `<picture>` is its image, or the one it has for dark or for light
  pages, whichever your theme makes this one.
- **HTML comments** (`<!-- … -->`) are not shown. Other HTML is, as written
  (`<sup>`, `<table>`), except images,
  [links](#links-in-the-markdown-preview) and a `<details>` block, which
  opens and closes the same way.

### Images

A PNG, JPEG or GIF opens in a tab, as large as the pane allows. In a
terminal with the kitty graphics protocol and its Unicode placeholders the
picture is sharp, and images show on markdown pages as well. Those are cats
(a version from 2026-12-29 or later), kitty, Ghostty and Rio. Everywhere
else a tab draws it in coloured half-blocks, enough to tell a photo from a
chart.

ced asks the terminal the first time there is an image to show. It can't
tell inside tmux, or when ssh hides which terminal you use. If yours can
show images, say so in `~/.config/ced/config.json`:

```jsonc
{ "images": "auto" }   // default: ask, where the terminal is known to answer
{ "images": "on" }     // it can, don't ask
{ "images": "off" }    // always half-blocks
```

In tmux, `"on"` also needs `set -g allow-passthrough on` in `~/.tmux.conf`.
Over ssh a photo is sent with fewer pixels, and no faster than the line takes
it, so on a slow line you can go on typing while it loads. Through tmux ced
can't tell how fast that is, and there a photo on a slow line holds up what you
type until it has arrived.

### Finding in a preview

`Esc f` on a preview searches the text as you see it, not the source under
it. `the ls command` finds "the `ls` command", a phrase is found across the
end of a line, and words in link addresses and comments don't count. Every
hit is lit, `Enter` and `Shift+Enter` scroll to the next and the previous
one, and a hit inside a closed block opens the block. `Esc` goes back to
where you were reading, `Alt+Enter` stays; after that `Esc v` shows the
source at that place. With text selected on the page, the search starts on
the selection.

Replacing works on the source only, so switch to it first.

In a [book](#reading-a-folder-as-a-book), **≡ → View ▸ Book → Find in
book…** searches all the pages and lists what it finds in reading order,
each hit beside the title of its chapter. Click one to turn to that page.
It is the list [Find all in project](#find-in-file) uses: `/` narrows it, `p`
keeps it open while you read, `r` goes back to the page you started from.

### Links in the markdown preview

In a markdown preview (`Esc v`), click a link to follow it:

| Link | What a click does |
|------|-------------------|
| `chapter.md`, `../guide.md#setup` | Opens the file as a preview too, at that heading |
| `#section` | Scrolls to the heading, named the way GitHub names them, or to an HTML anchor (`<a name="section">`, or any tag with that `id`) |
| `[1]`, a footnote's mark | Goes to the note; the same mark in front of the note goes back up to the text |
| `main.go`, `main.go#L42` | Opens the file, on that line |
| `▣ floor plan`, an image | Opens the picture in a tab of its own (PNG, JPEG, GIF; see [Images](#images)); any other kind opens as a file |
| `docs/` | Shows the folder in the file tree |
| `https://…`, `mailto:…` | Opens your browser or mail app. With no desktop (Linux over SSH) the link is copied instead |

**Go back** (`Esc o` or `Alt+←`) returns to where you were reading, also
after a jump inside the same page. Rest the pointer on a link to see where
it goes. Relative links start from the document's own folder, and a
leading `/` means the top of its repository. A link to a missing file
says so and creates nothing, and other schemes (`file:`, app links) are
not opened.

From the keyboard, `Tab` picks the next link and `Shift-Tab` the previous
one, starting from what is on screen and scrolling when the next one
isn't. The picked link is drawn reversed, and the status bar says where it
goes. `Enter` follows it and `Esc` drops it. **Go back** finds it still
picked, so `Tab` carries on down a table of contents from there. With no
link picked on screen, `Enter` leaves the preview, as before.

Dragging across a link selects its text. To edit a line, double-click
beside its links rather than on one.

Reference-style links (`[text][ref]`, `[ref][]`, `[ref]`) work the same
way. Their definitions (`[ref]: guide.md`) can be anywhere in the file and
aren't shown in the preview, and neither are `<a name="…">` tags. A
reference with no definition stays as written, brackets and all.
`<a href="guide.md">text</a>` is a link too.

Footnotes (`fast[^1]`, and `[^1]: On an M1.` somewhere in the file) show
the label you gave them, `[1]`. The note is drawn where it is written, and
can run on over more lines indented by four spaces.

A collapsible block (`<details>` with a `<summary>`) is drawn closed, as
`▸` and its summary. Click it, or pick it with `Tab` and press `Enter`, to
open or close it.

You can read a document while something else is still writing it, an agent
for example. When the file changes, the page keeps the text at its top
where it was, and the blocks you opened stay open. Resizing the pane
doesn't move the page either.

### Reading a folder as a book

A folder of markdown files, a chapter in each, can be read as one book.
Right-click the folder in the tree and choose **Read as a book**, or use
**≡ → View ▸ Book → Read a folder as a book…**, which takes a path anywhere
on disk.

Nothing needs to be set up. ced works out the order of the pages itself:

1. The cover is the folder's `README.md` (or `index.md`).
2. Then come the pages its contents list links to, in that order and under
   the same part headings. A link counts when it starts a list item or has
   the line to itself; links inside sentences don't. If there is a
   `SUMMARY.md`, as in mdBook, its list is used instead.
   The folder of a documentation site has its order in an `mkdocs.yml`,
   there or in a folder above. That `nav` is used when it names more of the
   pages than the cover's list does.
3. Any other markdown file follows, by name, with `2-` before `10-`, and
   then subfolders by the same rules.

A book holds up to 500 pages, and says so when the folder has more.

**The contents panel** takes the file tree's place while you read. It lists
the parts and pages, and under the page you are on, that page's sections.
Click any of them to go there. Closing the panel brings the tree back.

| Key | While reading |
| --- | --- |
| `→` / `←` | Next / previous page |
| `Space` or `PgDn` | Scroll; at the end of a page, go on to the next |
| `PgUp` | Scroll; at the top of a page, back to the end of the one before |
| `Tab`, `Enter` | Pick a link, follow it. A link to another page turns to it |
| `Esc o` | Go back, page turns included |

`Esc f` searches the page you are on, and **≡ → View ▸ Book → Find in
book…** all of them ([Finding in a preview](#finding-in-a-preview)).

The row under the text names the pages on either side; click one to go
there, or the page count to pick from a list. On a wide window the text is
kept to a readable width, in the middle.

A page is an ordinary preview, so everything in
[Links in the markdown preview](#links-in-the-markdown-preview) works, and
a double-click opens the source on that line. The whole book uses one tab:
turning the page replaces it. A page you edit, or had open already, keeps
its own tab.

ced remembers your place in every book, with the project's other history
in `.ced/` (in a project that isn't a git repository, only until you quit).
A book left open is open again the next time you start ced there.

### Matching word highlight

Rest the cursor in an identifier and every other instance of it on
screen picks up a neutral box and bold weight — the "where else is this
used?" question, answered without typing a search. Selecting two or more
characters highlights matches of the selection instead.

The marking is deliberately *not* tinted with the accent: that blue fill
belongs to the selection, and a highlight that borrowed it would look
like something you'd selected.

Matching is case-sensitive (`Cursor` and `cursor` are different
identifiers) and whole-word for the cursor case. A word that appears only
once on screen isn't tinted — that's just where you already are. Turn the
whole thing off from `≡` → **Hide matching word highlight**; it persists
as `"wordhl": "off"` in `~/.config/ced/config.json`.

### Spelling in struct tags

A typo in a Go struct tag compiles cleanly and quietly breaks a wire
format: `json:"usrNmae"` is a key no client will ever send. ced
underlines misspelled words in the **names** of struct tags — every key,
not just `json` (`yaml`, `xml`, `toml`, `db`, `bson`, `form`,
`mapstructure`, `env`, …) — in the warning colour, with no gutter mark:

```go
type User struct {
	Name    string `json:"usrNmae,omitempty" db:"user_name"`
	Address string `json:"adress"`
}
```

Here `Nmae` and `adress` are underlined; `usr` is too, until you add it
to a dictionary. Names are split the way identifiers are written —
`userName`, `user_name`, `user-name`, `UserName`, `server.port` — and
each word is looked up on its own. It is built to be quiet on code.
These are skipped, not checked:

- words of one or two letters (`id`, `db`), acronyms (`ID`, `HTTP`,
  `URLs`), and letters touching a digit (`utf8`, `sha256`, `oauth2`);
- values that aren't names: `-`, `,omitempty`, gorm's
  `column:x;type:varchar(100)`, `validate:"gte=0"`, prose in a
  `description:"…"`;
- run-together names made of real words (`firstname`, `createdat`,
  `apikey`) — but not ones that only split into fragments, so
  `pasword` and `existant` are still flagged;
- in an all-caps name (`env:"DATABSE_URL"`), words shorter than five
  letters, which are usually acronyms.

The word you are typing isn't marked until you move on from it.

**Right-click a marked word** and take **Fix spelling of "…"…** (or put
the caret on its line and use `≡` → Code → **Fix spelling at caret…**)
for a picker with:

- **the corrections**, each shown as the whole corrected tag name
  (`userName`) and written back in the word's own case — pick one and
  it replaces the word as one undo step;
- **Add "…" to my dictionary** — `~/.config/ced/dictionary.txt`, for
  words that are yours everywhere;
- **Add "…" to project dictionary** — `.ced/dictionary.txt` in the
  project root, beside `format.json`, so it is committed and your
  teammates get the same words;
- **Stop spell-checking struct tags**.

Both dictionaries are plain text, one word per line, `#` for comments;
edit them in ced and saving reloads them. The word list itself (SCOWL
English plus programming vocabulary) is built into ced, so the check
works the same everywhere with nothing installed. Turn it off or on from
`≡` → View → **Stop spell-checking struct tags**; it persists as
`"spellcheck": "off"` in `~/.config/ced/config.json`.

### Find in file

`Esc f` (or **Find in file** from the `≡` menu) opens a search
bar directly under the editor, above the status bar:

```
 Find▾ foo█   Enter: next · ⇧Enter: prev · ↑: recent · ↓: list all · Esc: back · alt+Enter: stay   3 of 12   Aa  |W|  .*
```

- Type to search — results highlight live as you type. Matching is a
  **case-insensitive substring** until you say otherwise.
- `Aa` turns on **match case**, `|W|` **whole word** (the bars are the
  word boundaries). Click them, press `Alt+c` / `Alt+w` in the bar, or
  use the **Match case** / **Whole word** rows under `≡` → **Find**. A
  lit button is on. The options last for the session.
- `.*` turns on **regex** (Go's RE2 syntax): click it, press `Alt+r`,
  or use `≡` → **Find** → **Regex**. Patterns match within one line, a
  half-typed pattern shows why it isn't valid yet in place of the
  counter (`regex: missing closing )`), and matches that would be empty
  (`^`, `x*`) are skipped. A selection used as the seed is escaped, so
  it still finds exactly itself. `Aa` and `|W|` still apply.
- `Enter` jumps to the next match (wraps at the end), `Shift+Enter` to
  the previous one. The active match is painted brighter than the rest,
  and the counter turns red when nothing matches.
- A single-line selection seeds the bar: `Esc f` with a word selected
  searches for it straight away.
- `Esc` closes the bar, clears the highlights and puts the cursor back
  where it was when the bar opened — each `Esc f` is a fresh search. To
  stay on a match, press `Alt+Enter` instead (from either row), or click
  its line (then `Esc` leaves the cursor there). On a narrow window the
  key hint drops its last words first.
- `↑` (or a click on the `Find▾` label) drops down your recent searches
  in this project; `Enter` or a click puts one in the box, `Delete` or
  its `×` forgets it. The replace row's `Repl▾` does the same for recent
  replacements (so does the list's replace box, under its `⇄▾`), and the
  **Find all in file**, **Find all in project** and **Go to symbol in
  project** prompts offer theirs under a `▾`. The
  lists live in the project's `.ced/history.bytdb` — written only for a
  git repository (or a folder that already has a `.ced/`); anywhere
  else, e.g. `ced ~`, they last for the session and leave nothing
  behind.
- `↓` turns the query into the **list of every match** (below).

**Replace.** `Esc e` (or `≡` → **Replace in file**, or `Tab` from the
query) opens a second row under the first:

```
 Find▾ foo    Enter: replace · alt+a: all · ↑: recent · tab: field · Esc: back · alt+Enter: stay   3 of 12   Aa  |W|  .*
 Repl▾ bar█                                                                                                Replace   All
```

`Tab` moves between the two boxes. `Enter` in the replace box (or
**Replace**) swaps the highlighted match and moves to the next one;
`Alt+a` (or **All**) swaps every match. Either way it is one undo step.
With regex on, the replacement can use the match's groups — `$1`,
`${name}`, and `$$` for a literal `$` — e.g. find `get_(\w+)`, replace
with `Get${1}`. With regex off, `$1` is just text.

**Every match at once.** `Esc F` (or `⌘F`, or `≡` → **Find all in file**, or `↓`
in the bar) lists each hit as a row — line number, then the line with the
match lit — in a strip that pushes the editor down rather than covering
it. Moving the highlight previews that line in the editor; `Enter` (or a
double-click) keeps the position, and clicking a line of code outside the
list closes it and puts the cursor on that line. `Esc` puts the cursor
back where it was when you started searching (from `↓` in the bar, that
is where the bar opened) — unless you picked a row (clicked one, or moved
with the arrow keys), in which case it closes the list and stays on that
row. `↺ revert loc` in the title (or `r`; on a pinned list, `≡` → **Find
all: revert location**) always goes back to where you were when the list
opened, from either list.
`d` (or the title button) moves the list to a column on the right, and
dragging its bottom border resizes it — docked right, drag the splitter
between it and the editor. `p` (or `◇`) **pins** it into a panel that
stays open while you edit: a filter box (`/`) narrows the rows, `Delete`
or a row's `✕` strikes one off, `⟳` (or `a`) re-runs the search in the
same list (what you struck off is back; pin and filter stay), and a
replace box rewrites the rows that are left as one undo step. Opening it
with a single-line selection searches for that; otherwise it asks,
pre-filled with the find bar's text if it's open (never the word the
cursor happens to be in — select it to search for it) — and the question
is live from the start: while you type (and on the pre-fill before you
do), the editor lights every match, the cursor
previews the one the list would open on, and the prompt counts them
(`3 of 12`). `Enter` opens the list; `Esc` puts everything back; a click
on a line of code closes the prompt and puts the cursor on that line.

**Across the project.** `Esc P` (or `≡` → **Find all in project**, or `⌘⇧F`)
searches the contents of every file the project finder indexes — so
`.gitignore` applies — and lists the hits in the same panel, one row per
match with its path. Walking the rows with the arrow keys doesn't open
anything (it would leave a tab behind for every row). A click opens the
file at the match and keeps the list up so you can click the next one;
`Enter` opens it and closes the list. Results stop at 10,000, and the
title then reads "first 10000". Once a replace from the list has gone
through, the list closes, pinned or not, and a list of the changed lines
takes its place.

**In one folder.** Right-click a folder in the tree → **Find all in
folder…** runs the same search over just that folder's files; the list's
title names the folder (`Find in internal/app/ "needle"`) and `⟳` re-runs
it over the same folder. `≡` → **Find all in folder (sub/)** is the same
search on the folder you last clicked in the tree. On the project root
the row reads **Find all in project…**.

The list and project search match the way the bar's `Aa`, `|W|` and `.*`
are set when they run — the title says "(match case)" / "(whole word)" /
"(regex)" when any is on, and `⟳` re-runs under the same options. Their
prompts carry the same three as chips — `[case: off]` (`Alt+c`),
`[word: off]` (`Alt+w`) and `[regex: off]` (`Alt+r`), the bar's own
keys — so you can change how the search matches without leaving the
prompt, and a `×` at the end of the field (or `Alt+x`) clears a
pre-fill you don't want; a regex list's filter box opens
empty (it filters by plain text), and its replace box takes `$1` too.
A replacement you run again and again can be saved as a
[recipe](#recipes--find-and-replace-you-keep).
`Esc j` (or
`≡` → **Go to line…**, or `⌘L`) jumps to a line, and accepts
`line:col` — or a whole `app.go:314:22` pasted from a compiler message
(the filename is ignored; it stays in the current file).

### Find file in project

`Esc p` (or **Find file in project** from the `≡` menu) opens a
fuzzy file finder over every non-ignored file in the project:

```
┌ Find file                                                    esc ┐
│  app.go                                              50/12345    │
│  internal/app/app.go                                             │
│  internal/app/app_test.go                                        │
│  internal/finder/score.go                                        │
│  ...                                                             │
└──────────────────────────────────────────────────────────────────┘
```

- Type to fuzzy-match. The matcher prefers basename hits, consecutive
  matches, and word boundaries — typing `tab` finds `tab.go` before
  `tabs/foo.go` before `notable.go`.
- `↑` / `↓` to move, `Enter` to open, `Esc` to dismiss. Mouse hover
  highlights, click opens.
- Honours `.gitignore` automatically. The fast path uses
  `git ls-files --cached --others --exclude-standard` (so a 50k-file
  repo indexes in ~150ms); non-git projects fall back to a Go
  walker that still respects the project root's `.gitignore`.
- Indexed in the background at startup so the modal opens with
  results already in hand. Refreshes on the same 10-second cadence
  as the file tree, plus immediately after any create/rename/delete
  inside the editor.
- Only files are listed — no directories, no symlinked duplicates.

**In one folder.** Right-click a folder in the tree → **Find files in
folder…** opens the same finder over just that folder's files. Paths are
shown and matched *relative to the folder*, so you can type a bare file
name (`tab`) or a path inside it (`app/tab`). The title names the folder
(`Find file in internal/`) and the count is the folder's. `≡` → Find →
**Find files in folder (sub/)** does the same for the folder you last
clicked in the tree. On the project root the row reads **Find file in
project…**.

### Bookmarks

A bookmark flags a line you want to come back to. The line number turns
the accent colour and a `⚑` sits in front of it:

```
    8
⚑   9  func helper() int {
   10      return 42
```

- **Add or remove one:** right-click the line — or its line number —
  → *Add bookmark* / *Remove bookmark*, or ≡ Nav → **Toggle bookmark**
  (the caret's line). (Double-clicking a line number selects the line;
  right-clicking that selected number still bookmarks the same line.)
- **Name one:** ≡ Nav → **Label bookmark…** (or right-click a bookmarked
  line → *Label bookmark…*) gives the caret line's bookmark a name,
  bookmarking the line first if it isn't yet. The prompt starts with the
  current name; **Clear name** (`Alt+c`) removes it. Names show in the
  list and in the Next / Previous message, and the list's filter matches
  them.
- **Walk them:** ≡ Nav → **Next bookmark** / **Previous bookmark** go
  through every bookmark in the project, file by file, top to bottom,
  wrapping at the ends and opening files as needed. Each jump is a step
  for Go back.
- **List them:** ≡ Nav → **Bookmarks…** shows each one with its name in
  brackets (if it has one) and its line's text; pick to jump. The list ends with *Clear bookmarks in <file>* and
  *Clear all bookmarks* (which asks first).
- A bookmark stays with its line as you edit: typing, Enter, pasting,
  moving lines, undo and redo, and the file being reloaded after a change
  on disk. If the bookmarked line is deleted, it moves to the line that
  takes its place.
- Bookmarks are saved as you make them, in the repository's own
  `.ced/history.bytdb` beside recent files (see
  [Where they're kept](#recent-files-and-recent-locations)), and come back
  even with session restore turned off. Like the rest of that history
  they're saved only inside a git repository; anywhere else they last for
  the session. Two ced windows on one repository keep each other's
  bookmarks. If a file changed while it was closed, each bookmark is found
  again by the text of its line. A bookmark in a file that has since been deleted shows as
  *(missing)* in the list; pick it to remove it.
- Bookmarks above or below the screen are counted in the popup you get
  by resting the pointer on the `▴` / `▾` marker at the edge of the
  editor ("3 bookmarks"). They don't change the marker's colour; that
  stays for the cursor, find hits and diagnostics.
- Unsaved, untitled buffers can't be bookmarked: bookmarks are kept by
  file path.

There are no keyboard shortcuts for these; the command palette (`Esc k`)
reaches all four rows.

### Recent files and recent locations

Two lists under `≡` → **Nav** take you back to where you were working.

**Recent files…** (`Esc B`, or `⌘E` where `Cmd` arrives) lists the files
you've had open in this project, most recent first, including ones you've
since closed. The file on screen isn't listed, so the first row is the
one you were in before it: press the key, then `Enter`, and you're back.
Files that have since been deleted or moved drop off the list.

**Recent locations…** lists this project's folders, not its files. The
five you've used most recently come first, then a thin `┄┄┄` line, then
the ten you've used most often (leaving out any already named above it):

```
┌ Recent locations ───────────────┐    ┌ Folders in internal ────────────┐
│  internal  ›                    │    │  Reveal internal in tree        │
│  ai_docs/plans                  │    │  app                            │
│  …                              │ →  │  …                              │
│  ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄  │    │  ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄  │
│  …                              │    │  …                              │
└─────────────────────────────────┘    └─────────────────────────────────┘
```

- A row marked `›` has folders you've used inside it. Picking it opens
  the same list one level down, and that list's first row reveals the
  folder itself, in case it was what you wanted after all.
- Any other row **reveals** the folder in the file tree, expanding its
  parents. It never re-roots the editor, so git, the language server and
  the file finder keep working on the whole project. To switch projects,
  use `≡` → File → **Recent folders…**.
- A folder counts as "used" when you open a file from it in a new tab
  (switching to a tab that's already open doesn't count), or when you
  pick it here.

With no file open, the editor's placeholder offers both lists as links:

```
            No file open

Click a file in the tree, or  ≡  for the menu

      Recent files   ·   Recent locations
```

**Where they're kept.** Both lists, along with your search history and
your [bookmarks](#bookmarks), live in the project itself, in `.ced/history.bytdb`. ced creates that file on
the first save, next to a `.ced/.gitignore` that keeps it out of your
commits. Each repository has its own history, and two ced windows on the
same repository add to it rather than overwrite each other. It's written
only for a git repository (or a folder that already has a `.ced/`).
Anywhere else, e.g. `ced ~`, the lists last for the session and leave
nothing behind. If the history can't be written, say in a read-only
checkout, both `≡` rows read **(not saved)** and clicking one says why.

### Cherry-picking and merge conflicts

**Cherry-pick from branch…** (`≡` → Git, or `Esc k` → "cherry-pick")
asks which branch to pick from, most recently committed first, then lists
what that branch has that yours doesn't:

```
┌ Cherry-pick onto main ──────────────────────────────────────────── esc ┐
│ From  ‹ feature/parser ›                                  alt+b change │
│ 4 commits not on main · merges as -m 1 · applied oldest first          │
│ [x] 70ec301 ⚠  Split on whitespace                   Dev  2 hours ago  │
│ [ ] 41c09de  ⑂ Merge branch 'fix/eof' into feature   Dev  2 hours ago  │
│ [ ] 7c37b7b    Add lexer stub                        Dev  2 hours ago  │
│ [x] 683e1dc ⚠  Reject empty input                    Dev  2 hours ago  │
│ touches parse.go · ⚠ parse.go also changed on…            ▸ diff alt+d │
│ [ ] -x  note the origin in each message   [ ] stage only, don't commit │
│ [ Select all ]                           [ Cancel ]  [ Cherry-pick 2 ] │
└────────────────────────────────────────────────────────────────────────┘
```

- **`Space`** ticks a commit (or click its box); **`Enter`** picks the
  ticked ones — or, with nothing ticked, the highlighted one.
- Ticked commits are always applied **oldest first**, whatever order you
  ticked them in, as one `git cherry-pick`.
- **`[=]`** marks a commit whose change is already on your branch under
  another hash (an earlier cherry-pick); it can't be ticked.
- **`⚠`** marks a commit that touches a file your branch has also
  changed since the two split — not a promise of a conflict, a hint.
- **`⑂`** marks a merge. A merge is picked against its **first parent**
  (`git cherry-pick -m 1`): you get what that merge brought into the
  branch, as one ordinary commit, in the same command as the rest. A
  merge that only brings in what your branch already has (say "Merge
  main into feature") shows `[=]` — picking it would change nothing.
  (With git older than 2.31 merges are left out, and the summary says so.)
- **`alt+d`** (or click **▸ diff** on the detail row) opens a **diff
  preview** under the list: the highlighted commit's message, stat and
  patch — for a merge, its diff against the first parent, which is what
  the pick applies. It follows the highlight as you walk the list;
  `alt+↑/↓` (or `shift+↑/↓`, `alt+PgUp/PgDn`) or the wheel over it
  scrolls it.
- `alt+x` adds git's "(cherry picked from …)" line, `alt+s` stages the
  changes without committing (for squashing several into one), `alt+a`
  ticks everything, `alt+b` switches branch.
- **Type to filter** a long list: letters narrow it by subject, hash or
  author (`Space` still ticks), `Backspace` edits, `Esc` clears the
  filter before it closes the dialog. Ticks survive the filter — the
  summary says how many it is hiding — and `alt+a` ticks only what's
  showing.

**Which branch the git log shows.** It opens on the **current
branch**, and follows it when you switch. The **⑂ main ▾** button in
its header (or ≡ Git → *Git log branch…*) picks another: **All
branches**, or any local or remote-tracking branch by name. While it is
showing a local branch you aren't on, the same list leads with **Check
out** that branch. On a remote-tracking branch (`origin/feat`) it leads
with **Check out feat (tracks origin/feat)** when a local branch already
follows it, otherwise **Check out as local feat**, which creates `feat`
tracking `origin/feat` and switches to it. If an unrelated local `feat`
is in the way, it asks for a name instead (suggesting `origin-feat`).
After a remote checkout the log goes back to the current branch, so your
next commits show up. A history search runs over whichever branch is shown —
except a `c:` commit search, which finds the commit wherever it is.

The git log can pick a set too, from any branch it shows: click a
commit's leftmost cell (or **Actions ▾ → Tick …**) to tick it — a `✓`
appears and the header counts the set — then **Actions ▾ → Cherry-pick
N ticked commits onto …**. The confirm lists them, and they go in
oldest first, in one `git cherry-pick`. Ticks survive a history search
and clear when the pick succeeds; **Clear ticks** drops them by hand.

**When something ced runs stops on a conflict** — a cherry-pick or
revert, or a `--continue` that hits the next commit's conflict — ced
puts up the **Conflicts** panel and opens the first conflicted file at
its first conflict. A merge, rebase or `stash pop` run in a terminal
shows up as a `⚠` in the status bar instead; click it for the same
panel.

```
  10 <<<<<<< HEAD  Accept yours (main) · Accept picked (683e1dc) · Accept both
  11         return []string{}, nil              ← your side (green)
  12 =======  ▲ yours (main)  ▼ picked (683e1dc)
  13         return nil, errEmpty                ← the picked commit (tinted)
  14 >>>>>>> 683e1dc (Reject empty input)
─ Conflicts · 1 left ───────────────────────────────────────────────── ✕ ─
 ⚠ Cherry-pick 1 of 3 · 683e1dc “Reject empty input”   [ Continue ] [ Skip ] [ Abort ] ⟳
   ▲ yours (main) · ▼ picked (683e1dc)
 ● parse.go  1 conflict · both modified                   [ All yours ] [ All picked ]
```

- **In the file**, each side of a conflict is tinted, and the
  `<<<<<<<` line carries the verbs. Click one and that conflict becomes
  that side — one `Undo` puts the markers back. Right-click inside a
  conflict for two more: *both, picked first* and *neither*. With
  `merge.conflictStyle=diff3` there's an *Accept base* too.
- **Compare sides** (the last button on the `<<<<<<<` line, also on
  the right-click menu) diffs the conflict's two sides in the compare
  panel, so a one-line difference inside a long block stands out. With
  `diff3` it asks which pair: the two sides, or *base ↔ yours* /
  *base ↔ picked* — what each side changed. Double-click a `+` line
  to jump to it in the file; ⟳ re-reads the conflict after you edit it.
- **Every side is named by whose it is**, in every button, menu, label
  and panel line, and the `=======` line says which is above (▲) and
  which below (▼):

  | operation   | above `=======`      | below `=======`   |
  |-------------|----------------------|-------------------|
  | merge       | yours (your branch)  | theirs (the branch merged in) |
  | cherry-pick | yours (your branch)  | picked (the commit) |
  | revert      | yours (your branch)  | revert (the commit) |
  | rebase      | upstream (the commit you're rebasing onto) | yours (your commit) |

  A rebase is the one that surprises people: it replays *your* commits
  onto the upstream, so your work is the side coming in **below**. The
  panel's line adds that the upper side also holds your commits replayed
  so far. A conflict with no operation behind it (a `stash pop`) keeps
  the neutral *current* (above) / *incoming* (below).
- **Each file row** offers what that file needs: *All yours / All
  picked* (or whatever the sides are called) while it has conflicts,
  **Mark resolved** once it has none (it saves the file first, exactly
  as you see it, then `git add`s it), or **Keep / Delete** when one side
  deleted the file. Right-click a row for *Use your side / the picked
  side for the whole file* — which, unlike *All yours*, also throws away
  the other side's non-conflicting changes to that file.
- **Continue** is dimmed — and says what's in the way when clicked —
  until every file is settled. When the only thing left is marking
  marker-free files resolved, it becomes **Resolve all & continue**.
  **Skip** drops the stopped commit (it asks first); **Abort** puts
  everything back the way it was before the operation started.
- When the operation finishes, the panel closes itself.

While a repository is stopped mid-operation, the status bar says so
(`⚠ cherry-pick: 1 conflict`, click it for the panel) and conflicted
files show red in the file tree.

Keyboard doors, all under `≡` → Git (and so in the `Esc k` palette):
**Resolve conflicts…** (every verb above as a picker), **Resolve
conflict at caret…**, **Compare conflict sides…**, **Next conflict** / **Previous conflict** (which
walk on into the next conflicted file), and **Show conflicts panel**.

## Code intelligence (language servers)

ced speaks the Language Server Protocol to whichever of these servers is
on your `PATH`. **Installing the binary is the whole opt-in** — there is
no config key — and nothing is started until you open a file that server
handles. A server that is missing, or that crashes, costs you that
language's features and nothing else; the editor never nags about it.

| Language | Server (first one found wins) | Files |
| -------- | ----------------------------- | ----- |
| Go | `gopls` | `.go` |
| TypeScript / JavaScript | `tsc --lsp` (TypeScript 7+), `typescript-language-server` | `.ts` `.tsx` `.js` `.jsx` `.mjs` `.cjs` `.mts` `.cts` |
| Rust | `rust-analyzer` | `.rs` |
| Python | `basedpyright-langserver`, `pyright-langserver`, `pylsp` | `.py` `.pyi` |
| C / C++ | `clangd` | `.c` `.h` `.cc` `.cpp` `.cxx` `.hpp` `.hh` `.hxx` |
| Zig | `zls` | `.zig` |

**Files changed outside ced reach gopls.** A `git checkout` in another
pane, an agent's edit or another editor's save changes files gopls
never re-reads by itself. ced notices on its refresh tick (every 10s
while focused, and right after you switch back to it) and tells gopls
which `.go` / `go.mod` / `go.sum` / `go.work` files were created,
changed or deleted. Functions in a file that a checkout just added stop
showing as `undefined` without a restart. The other servers watch the
disk themselves.

**TypeScript: either TypeScript 7 on its own, or the classic server
with TypeScript 6.**

```sh
npm install -g typescript                                  # 7: tsc --lsp
npm install -g typescript-language-server typescript@6     # or this
```

TypeScript 7 (what a plain `npm install typescript` gives you now) is a
native rewrite that brings its own language server, `tsc --lsp`. ced
tries it first: when the `tsc` on your `PATH` reports version 7 or
later, that is the server, with diagnostics and inlay hints. A `tsc`
from TypeScript 5 or 6 has no `--lsp`, so ced skips it and uses
`typescript-language-server`, which drives the `tsserver.js` that only
TypeScript 6 and earlier ship. A TypeScript 6 installed beside that
server is enough: if a project's own `node_modules` holds TypeScript 7,
the server falls back to that copy. If neither starts, ≡ **Code ▸
Restart language server** shows the reason.

**Python: basedpyright is preferred** when it is installed, because it
is pyright plus inlay hints. ced runs it in pyright's `standard`
type-checking mode rather than basedpyright's stricter `recommended`, so
a file with no project config shows the same problems pyright would.
Your project's `pyrightconfig.json` or `[tool.pyright]` /
`[tool.basedpyright]` in `pyproject.toml` is read either way, and a
`typeCheckingMode` set there wins. A config that sets no mode gets
basedpyright's own default (`recommended`), as on its command line.

Everything below lives in the ≡ **Code** group, and so in the command
palette:

- **Diagnostics** — a dot in the gutter and a wavy underline on the span
  (a plain one where the terminal can't draw it, see `"underlinecolor"`),
  with counts in the status bar. **Put the caret on the marked line** —
  click the underline, or arrow onto it — and the message appears after
  the line in the problem's colour (*Hide diagnostic note* under
  ≡ **View**, or `"diagnote": "off"` in config.json, turns that off).
  For the full list on a line, **click
  the gutter** mark, rest the pointer on the dot or the underline, or
  press `Esc i`. `Esc !` opens the
  **Problems** panel for the whole project; *Next / Previous problem*
  step through it and say what they landed on.
- **Go to definition** (`Esc d`, or `⌘`+click inside cats). Already
  standing on the definition? It lists the usages instead. *Go to
  implementation* and *Go to type definition* sit beside it: one answer
  jumps, several are listed.
- **Find references** (`Esc R`) and **Find incoming calls** — every use,
  or only the call sites, listed under the editor with the line each one
  is on. Click a row to go there.
- **Go to symbol in file** (`Esc D`) is the file's outline as a fuzzy
  picker; **Go to symbol in project** asks for a name and searches every
  running server.
- **Rename symbol** (`Esc E`) and **Code actions** (`Esc c`) — quick
  fixes, organize imports, extract. Over a selection, code actions cover
  the selection. Edits can span files you never opened; nothing is
  opened on your behalf, the result is listed so you can see what
  changed, and one undo takes the whole thing back.
- **Hover info** (`Esc i`) and **Signature help** (`Esc I`) — the second
  shows the call you are inside with the current parameter lit.
- **Completions** (`Esc Space`).
- **Highlight symbol uses** — the server's exact answer to "where else is
  *this* variable", with writes underlined. `Esc` clears it.
- **Inlay hints** — inferred types and parameter names, shown as a muted
  note at the **end** of the line (`» total: float64 · by: 1.5`) rather
  than spliced into it, so your columns never move. Toggle under
  ≡ **View**, or set `"inlayhints": "off"` in `~/.config/ced/config.json`.
  For Python they come from **basedpyright** (`» name="hi"`); pyright and
  pylsp don't provide inlay hints at all.
- **Restart language server** — for a server that crashed, or one you
  installed after ced started. If it still can't be found, the message
  names the binaries it looked for. If it is found but refuses to start,
  the server's own reason comes up in a box. Opening a file never does
  that; a server that fails there just stays quiet.

While a server is still loading a project the status bar says so
(`gopls: Loading packages…`), and a lookup that comes back empty in the
meantime tells you that is why.

## Custom actions (open remote files on your laptop)

[![Watch the walkthrough](https://img.youtube.com/vi/vDWZWEmIiZ8/maxresdefault.jpg)](https://www.youtube.com/watch?v=vDWZWEmIiZ8)

> 📺 [Custom actions walkthrough on YouTube](https://www.youtube.com/watch?v=vDWZWEmIiZ8)

ced can read user-defined shell-out actions from
`~/.config/ced/actions.json` and prepend them to the action menu.
Each action runs against the **currently open file** when you click it.

The use case this was built for: you SSH from your laptop into a remote
box, edit a file there, and want to *open it on your laptop* — but
neither Sixel nor the Kitty graphics protocol survive the trip through
zellij/tmux. The trick is to bypass the terminal entirely and pipe the
file back over a second SSH connection.

### File location

`~/.config/ced/actions.json` (or `$XDG_CONFIG_HOME/ced/actions.json`
when set). The file is optional — without it, the menu just shows the
built-in actions.

### Schema

```json
{
  "actions": [
    {
      "label": "Open on Rager",
      "command": "scp \"$FILE\" rager:~/Downloads/ && ssh rager open \"~/Downloads/$FILENAME\""
    },
    {
      "label": "Open on Cascade",
      "command": "scp \"$FILE\" cascade:~/Downloads/ && ssh cascade open \"~/Downloads/$FILENAME\""
    }
  ]
}
```

Each entry needs:

- **`label`** — the menu text (kept under ~30 chars; long labels clip
  inside the modal).
- **`command`** — handed to `sh -c` with two env variables exported:
  - `FILE` — absolute path of the active tab's file
  - `FILENAME` — basename of the same file

> **`$HOME` and `~` gotcha for two-hop SSH:** the command runs in a
> shell on the *ced host* (the remote box you SSH'd into). So
> `$HOME` and `~` outside of `ssh "..."` quotes expand to *that* box's
> home directory, not your laptop's. To run something on your laptop,
> wrap the remote command in quotes: `ssh rager "open ~/Downloads/$FILENAME"` —
> `$FILENAME` is expanded locally (you want that — it's a filename),
> but `~` is sent literally and rager's shell expands it on arrival.

The action only enables when there's a file open. Commands run in a
background goroutine, so a slow `scp` or hanging `ssh` won't freeze
the editor; success or failure flashes in the status bar when it
finishes.

### Debugging — every run is logged

Every custom-action invocation appends a record to
`~/.local/state/ced/actions.log` (or
`$XDG_STATE_HOME/ced/actions.log` when set). One entry per run,
human-readable, with the exact command, the env vars that were
exported, the duration, and the combined stdout / stderr:

```
[2026-04-30T13:26:32-07:00] Open on Rager (1.234s) → ok
  command: scp "$FILE" rager:~/Downloads/ && ssh rager open "$HOME/Downloads/$FILENAME"
  FILE:     /Users/spicer/dev/foo/bar.txt
  FILENAME: bar.txt
  --- output ---
  --- end ---

[2026-04-30T13:27:01-07:00] Open on Cascade (0.521s) → exit status 1
  command: scp "$FILE" cascade:~/Downloads/ && ssh cascade open "$HOME/Downloads/$FILENAME"
  FILE:     /Users/spicer/dev/foo/bar.txt
  FILENAME: bar.txt
  --- output ---
  ssh: connect to host cascade port 22: Connection refused
  lost connection
  --- end ---
```

`tail -f ~/.local/state/ced/actions.log` while you click around
to watch entries roll in. There's no rotation — the file is one-line
per run plus a few lines of output, so it grows slowly. Delete it
whenever you want to start fresh.

### The "open on my laptop" workflow

Both example actions assume `rager` and `cascade` are SSH host aliases
in the **remote** machine's `~/.ssh/config` that resolve back to your
laptop. The simplest way to set that up:

1. **On your laptop**, generate (or pick) an SSH key pair you'll
   dedicate to inbound connections from your remote work box.
2. **On your laptop**, make sure Remote Login is enabled (System
   Settings → General → Sharing → Remote Login on macOS) and add the
   public key to `~/.ssh/authorized_keys`.
3. **On the remote box**, drop the matching private key into
   `~/.ssh/id_<name>` and add a host alias:

   ```sshconfig
   Host rager
     HostName your-laptop.example.com   # or a Tailscale / mesh hostname
     User your-mac-username
     IdentityFile ~/.ssh/id_rager
   ```

4. Test it by hand from the remote: `ssh rager echo hi`. Once that
   works, ced can drive it the same way.

If your laptop sits behind NAT, point `HostName` at a Tailscale /
WireGuard / Cloudflare-tunnel address — anywhere the remote can reach
the laptop directly. The action itself is just `scp` + `ssh`; it
doesn't care how the network gets there.

### Anything else `sh` can do

The schema is deliberately small. If you can write it on one shell
line, you can put it in `actions.json`:

```json
{ "label": "Send to ChatGPT", "command": "cat \"$FILE\" | pbcopy && open https://chat.openai.com/" }
{ "label": "Lint with eslint", "command": "cd $(dirname \"$FILE\") && eslint \"$FILENAME\"" }
{ "label": "Run formatter",    "command": "gofmt -w \"$FILE\"" }
```

## Plugins

Custom actions give you a menu row that shells out. Plugins are the same
idea one octave up: they can put a command's output **back into your
file**, run **without being clicked**, and **paint over your code**.

A plugin is one JSON file. Nothing is compiled, loaded, or interpreted —
ced just decides *when* to run a shell command you wrote and *where* its
output goes.

### File location

```
~/.config/ced/plugins/<name>/plugin.json
```

(or `$XDG_CONFIG_HOME/ced/plugins/...`). One directory per plugin, so a
plugin can ship scripts beside its manifest — `$PLUGIN_DIR` points at
that directory.

After editing a manifest: **≡ → Plugins → Reload plugins**. Nothing
watches the directory, and nothing from a manifest runs until you open a
file, save one, or pick a row.

### A worked example

```json
{
  "name": "todo-scan",
  "description": "Mark TODO/FIXME lines, and sort a selection",
  "commands": [
    {
      "label": "Sort selection",
      "leader": "s",
      "input": "selection",
      "output": "replace",
      "command": "sort"
    },
    {
      "label": "Count TODOs in file",
      "leader": "c",
      "output": "flash",
      "command": "grep -c TODO \"$FILE\" || echo 0"
    }
  ],
  "hooks": [
    { "on": ["save"], "glob": "*.go", "command": "gofmt -w \"$FILE\"", "output": "reload" }
  ],
  "decorations": [
    { "id": "todo", "on": ["open", "save", "edit"], "command": "grep -n -E 'TODO|FIXME' \"$FILE\" || true" }
  ]
}
```

That's the whole feature. Three sections, all optional. A copy of this
one lives in [`samples/plugins/todo-scan`](samples/plugins/todo-scan).

### `commands` — things you run

They appear in the **≡ → Plugin commands** group, in the command palette,
and — if they claim a `leader` — under **`Esc x`**. Press `Esc x` on its
own and the status bar lists every plugin key you've bound.

| field | meaning |
|---|---|
| `label` | what you read in the menu (shown as `<plugin>: <label>`) |
| `command` | the shell line, run through `sh -c` |
| `leader` | one character, reachable as `Esc x <char>` |
| `input` | `none` (default) · `selection` · `file` — what goes to **stdin** |
| `output` | `none` (default) · `replace` · `insert` · `info` · `flash` |
| `prompts` | same form fields as `actions.json`, asked before running |

`replace` overwrites whatever `input` named — the selection, or the
whole buffer — and lands as **one undo step**. `input: "file"` sends the
buffer you're looking at, including unsaved edits, not the copy on disk.

So a formatter for any language is three lines:

```json
{"label": "Prettier", "input": "file", "output": "replace", "command": "prettier --parser typescript"}
```

### Recipes — find and replace you keep

A **recipe** is a find-and-replace saved under a name, so you can run it
again across the whole project without retyping it. Think of a rename or
a cleanup you do repeatedly: instead of opening Find all in project, turning
on regex and typing both sides each time, you write it down once and
press a key.

It is a plugin command with `rewrite` steps instead of a `command`:

```json
{
  "label": "get_x to fetch_x",
  "leader": "g",
  "glob": "*.go",
  "rewrite": [
    { "find": "\\bget_(\\w+)", "replace": "fetch_$1" },
    { "find": "TODO(me)", "replace": "TODO", "literal": true }
  ]
}
```

- **A name and an optional key.** `label` is what the menu shows;
  `leader` makes it `Esc x g`.
- **Which files.** `glob` limits it by file name. Without one, every file
  the project finder indexes is scanned.
- **The steps.** Find/replace pairs, run in order on each line, each on
  the result of the one before.

(The doubled backslashes are JSON's; the pattern is `\bget_(\w+)`. The
group captures the rest of the name and `$1` puts it back.)

Steps build on each other. With `get_(\w+)` → `fetch_$1` and then
`fetch_name` → `fetch_title`, one line goes:

```
start         x := get_name()
after step 1  x := fetch_name()
after step 2  x := fetch_title()
```

and is listed as one row, `x := get_name → fetch_title()`.

How it compares with the other ways to replace text:

| | works on | review before it applies | saved |
|---|---|---|---|
| Find bar (`Esc e`) | the open file | no, but one undo | no |
| Find all in project, then replace | the whole project | yes | no |
| Shell command (`"output": "replace"`) | the open file or selection | no, but one undo | yes |
| **Recipe** | the whole project | yes | yes |

A recipe is not a program: no conditions, no loops, and no shell — it is
ced's own regex engine, the one behind the find bar. It never runs by
itself either; you start it, read the list, and confirm before anything
is written.

**Running one.** Use the menu, the palette, or `Esc x g`. ced scans
the files the project finder indexes — unsaved edits included — and
lists every line it **would** change, old text → new, in the same list
[Find all in project](#find-in-file) uses. Nothing is written yet:

- `Enter` or a click opens a line; `Delete` or its `✕` leaves that line
  out; `/` filters by path or text, and only the listed lines apply.
- `y` or **Apply to N** asks once, saying how many files it will write.
  Open files are changed in their tabs and left unsaved; the rest are
  written to disk. **One undo** takes the whole thing back, in every file.
- A line that changed since the scan is skipped, and the question says so.

| step field | meaning |
|---|---|
| `find` | a regular expression (RE2), matched within one line, **case-sensitive** |
| `replace` | the new text; `$1`, `${name}` and `$$` as in the find bar. Required — `""` deletes the match |
| `ignoreCase` | `true` to match any case |
| `word` | `true` to match whole words only |
| `literal` | `true` to take `find` and `replace` as plain text |

`input`, `output` and `prompts` belong to shell commands and are refused
here. So is a `$1` that names no group — write `${1}_x`, since
`$1_x` means a group called `1_x` — because it would delete text rather
than fail.

For matches that span lines or change case, use a shell command on one
file instead: `"input": "file", "output": "replace", "command": "perl -0777 -pe '…'"`.

### `hooks` — things that run themselves

| field | meaning |
|---|---|
| `on` | any of `open`, `save`, `edit` (an idle pause after typing) |
| `glob` | matched against the file name, e.g. `*.go`; omit for all files |
| `command` | the shell line |
| `output` | `none` (default) · `flash` · `info` · `reload` |

`reload` re-reads the file after a command rewrote it in place — that's
how `eslint --fix "$FILE"` gets back onto your screen. A hook will never
overwrite a buffer with unsaved changes.

### `decorations` — things you see

A decoration provider is a command whose output is read as diagnostics
and painted as gutter marks (`◆`) plus underlines, colored by severity.
The format is the one your tools already print:

```
path:line:col: severity: message
path:line: message
line:col: message
line: message
```

which means these all work as-is:

```json
{"id": "vet",   "on": ["save"], "glob": "*.go", "command": "go vet \"$FILE\" 2>&1"}
{"id": "shell", "on": ["save"], "glob": "*.sh", "command": "shellcheck -f gcc \"$FILE\" || true"}
{"id": "todo",  "on": ["edit"], "command": "grep -n TODO \"$FILE\" || true"}
```

Lines that don't parse are ignored, so a linter's summary output is
harmless. Exit status is ignored too — linters exit non-zero exactly
when they have something to say.

### Environment

Every plugin command runs through `sh -c` from your project root with:

```
FILE  FILENAME  PROJECT_ROOT  ACTIVE_FOLDER  ACTIVE_FOLDER_REL
CURRENT_FILE  CURRENT_FILE_REL  PLUGIN_DIR  PLUGIN_NAME
```

plus one variable per `prompts` entry.

### Safety

Plugins are **yours** — read only from your own config directory, never
from a repo you cloned. A checked-out project cannot ship a plugin that
runs when you open it. A command failing opens a modal with its stderr;
one broken manifest costs you that plugin and nothing else.

**≡ → Plugins → Disable plugins** is the kill switch: no commands, no
hooks, no marks, until you turn it back on. It persists as
`"plugins": "off"` in `config.json`.

## Formatting

**Only Go files are formatted on save.** ced runs `goimports` (or
`gopls imports` + `gofmt`, or plain `gofmt` — whichever is installed)
after every save of a `.go` file. Go has one canonical layout, so
formatting it can never overrule a choice you made.

**Everything else is formatted when you ask**, with **≡ File → Format
file** (a dirty buffer is saved first). That covers:

- **JSON**, built in — a repo-local or global `prettier`, `biome` or
  `deno` if one is installed, otherwise ced's own formatter. The file's
  **existing indentation is kept**: a tab-indented file stays tabs, a
  four-space file stays four spaces; only a minified file gets the
  two-space default. When the repo configures the tool itself
  (`.prettierrc`, `biome.json`, `deno.json`, …) that config wins.
  JSON-with-comments files (`tsconfig.json`, `.vscode/*`) are left alone.
  A JSON file that doesn't parse is marked **as you type** (◇ in the
  gutter), on the character to fix and in plain words — a trailing
  comma is marked on the comma ("trailing comma: JSON allows no ','
  before ']'"), not on the bracket the parser tripped over.
- **PostgreSQL** (`.sql`, `.pgsql`, `.psql`), built in — a repo-local
  `sql-formatter` (in `node_modules/.bin`), else `pg_format`, else a
  global `sql-formatter`, otherwise ced's own formatter. ced's own puts
  each clause keyword (`SELECT`, `FROM`, `WHERE`, …) on its own line with
  its body indented one item per line, breaks `AND`/`OR` in `WHERE` and
  join conditions, indents subqueries and `CREATE TABLE` columns, and
  leaves other DDL with your own line breaks. Lines longer than 80
  columns are wrapped: before a keyword phrase where that makes the line
  fit (`… ON orders` / `USING btree (…)`), otherwise the parenthesised
  list that overflows goes one item per line (a long `IN (…)` list, a
  call's arguments); a single long string or name stays as it is.
  Function, procedure and
  `DO` bodies (`$$ … $$`) written in `sql` or `plpgsql` are formatted
  too: an SQL body like any query, a PL/pgSQL body with its `DECLARE` /
  `BEGIN` / `IF` / `LOOP` / `CASE` / `EXCEPTION` blocks indented and the
  SQL inside them laid out. A body in any other language, a `$q$` string
  handed to `EXECUTE`, and a body whose blocks don't pair up are left as
  you wrote them. Strings, comments and `COPY … FROM stdin` data are
  never touched. The
  file's **indentation and keyword case are kept** (a lower-case file
  stays lower-case; no keywords at all → upper case), and the external
  tools are told the same unless the repo configures them
  (`.pg_format`, `.sql-formatter.json`, or your own `~/.pg_format`).
  SQL that doesn't lex — an unterminated string, an unbalanced
  parenthesis, a MySQL backtick, a `{{ template }}` — is left alone and
  the flash says where (`sql formatter failed: line 12, col 8:
  unterminated string`). In a `.pgsql` or `.psql` file the same check
  also runs **as you type** (◇ in the gutter, on the opening quote,
  comment or parenthesis that never closes); a plain `.sql` file is only
  checked when you format it, because `.sql` is shared with MySQL and
  others, whose `\'` escapes and `#` comments are not PostgreSQL. A
  project on another database can point `"sql"` at its own tool in
  `.ced/format.json`.
- **Any extension your project lists** in `.ced/format.json` —
  `php-cs-fixer`, `ruff`, `prettier`, anything you like. This is **off by
  default** and only kicks in for projects that opt in by checking in a
  config file, so quick edits to a stranger's repo never rewrite their
  files. A `"go"` entry replaces the built-in Go formatter and runs on
  save like it.

### Setup

Create `.ced/format.json` in your project root:

```json
{
  "commands": {
    "go":  ["gofmt", "-w", "$FILE"],
    "php": ["php-cs-fixer", "fix", "$FILE", "--quiet"],
    "py":  ["ruff", "format", "$FILE"],
    "js":  ["prettier", "--write", "$FILE"],
    "ts":  ["prettier", "--write", "$FILE"]
  }
}
```

- Keys are file extensions, **without** the leading dot.
- Values are argv arrays — passed straight to `execve`, no shell, so
  there's no injection surface. (Use `["sh", "-c", "..."]` if you
  genuinely need a shell.)
- `$FILE` in any argument is replaced with the absolute path of the
  file being saved.

### First save: trust prompt

The first time ced would run a formatter from a new (or edited)
`.ced/format.json`, you get a Yes / No prompt:

> **Trust this project's formatter?**
> Allow .ced/format.json to run its formatters?

Pick **Yes** once and ced will run the configured formatters
silently from then on. Pick **No** and it will never run them in this
project — until the config file changes, at which point you'll be
prompted again. The remembered answer (and the SHA-256 hash of the
config it applies to) lives in
`~/.config/ced/format-trust.json`.

The hash is the security trick: a teammate can't push a "v2" of the
config that runs `rm -rf` — your editor will re-prompt the next time
you save, because the file has changed since you trusted it.

### What happens when a formatter runs

1. The file is written to disk first. A broken formatter never
   blocks the save.
2. ced looks up the file's extension in `format.json`. No
   match → done.
3. The configured command runs in a goroutine. Slow formatters don't
   freeze the UI; you can keep typing.
4. When the formatter finishes, ced reloads the buffer — but
   only if you haven't typed anything since saving. If you did, your
   in-flight edits win and a status flash tells you the on-disk file
   was reformatted.
5. If the configured binary isn't installed, it's a silent no-op.
   You don't have to install everyone's formatter to clone the repo.

**Undo still works across it.** The reformat lands as one undo step on
top of your history, so `Esc u` takes the formatting back and pressing it
again keeps walking back through your own edits. A run that changed
nothing adds no step at all. This matters most with auto-save on, where
the formatter runs every time you pause.

### Sharing vs. ignoring

Two reasonable patterns:

- **Commit `.ced/format.json`** so everyone on the team gets
  the same formatters automatically.
- **Add `.ced/` to `.gitignore`** if developers prefer their
  own setups — each person's local copy can configure whatever
  formatters they like.

Both work. ced doesn't care which you pick.

### Personal defaults — the install prompt

You can list your favorite formatters once globally in
`~/.config/ced/format-defaults.json` (same shape as the
project file):

```json
{
  "commands": {
    "go":  ["gofmt", "-w", "$FILE"],
    "php": ["php-cs-fixer", "fix", "$FILE", "--quiet"],
    "py":  ["ruff", "format", "$FILE"]
  }
}
```

These never run on their own. Instead, when you format a file in a
project where:

1. The project's `.ced/format.json` is missing or has no
   entry for that file's extension, **and**
2. Your global defaults *do* have an entry for that extension,

…ced asks once: **"Add `gofmt` for `.go` to `.ced/format.json`?"**

- **Yes** — merges the entry into the project's config (creating
  `.ced/format.json` if it didn't exist), auto-trusts the
  resulting file, and runs the formatter on the file you just asked about.
- **No / Esc** — remembered per-extension in the trust file. You
  won't be re-asked about that file type in this project until you
  manually edit the project config.

This keeps your personal preferences out of repos that don't want
them while still making it one click to opt a project in.

## AI features (chat agents + Copilot completions)

ced has three independent AI surfaces:

| Surface | What it is | Provided by |
| --- | --- | --- |
| **Inline suggestions** | Dimmed ghost text at your caret, `Tab` to accept | GitHub Copilot only |
| **Chat panel** | Full-height strip on the left: streaming answers, your code as context, and — with your approval — edits to your files | Any agent that speaks [ACP](https://agentclientprotocol.com) — Copilot, Claude Code, or Gemini |
| **MCP servers** | Extra tools — issue trackers, databases, docs, your own scripts — handed to whichever chat agent is running, and browsable from the menu | Any [MCP](https://modelcontextprotocol.io) server you declare |

Both follow the same philosophy as everything else here:

- **Installing the agent's binary is the opt-in.** ced never bundles
  one, downloads one, or nags you about it. Nothing on `$PATH` → the
  editor works exactly as before.
- **Silent degradation.** A missing binary, a crash, or a failed
  handshake never blocks the editor. The chat panel is the one
  exception to the silence: once it's open on screen, failures are
  written into the transcript, because a panel that answers nothing
  and explains nothing is worse than no panel.

### 1. Install an agent binary

| Agent | Binary on `$PATH` | Typical install |
| --- | --- | --- |
| **Copilot** (default) | `copilot-language-server` | `npm install -g @github/copilot-language-server` |
| **Claude Code** | `claude-code-acp` | `npm install -g @zed-industries/claude-code-acp` |
| **Gemini** | `gemini` | `npm install -g @google/gemini-cli` |

Copilot also ships a native binary if you'd rather not have Node —
grab it from the
[copilot-language-server releases](https://github.com/github/copilot-language-server-release/releases),
`chmod +x` it, and drop it in `~/.local/bin` (or anywhere on `$PATH`).
Using Copilot requires a Copilot subscription on the GitHub account
you sign in with (the free tier works).

Verify with `copilot-language-server --version` (or `claude-code-acp
--version`, `gemini --version`). If you installed the binary while ced
was already running, see the restart gestures in step 2 — ced
deliberately doesn't re-probe on its own.

### 2. Pick your chat backend

**The default chat backend is Copilot.** With no `"chatagent"` key in
your config (or one naming an agent this build doesn't know), the chat
panel talks to `copilot-language-server`.

To change the default, either:

- **From the menu:** **≡ → Copilot → Chat agent: …** opens the list.
  Your pick is saved immediately and becomes the default for every
  future session.
- **By hand:** set `"chatagent"` in `~/.config/ced/config.json`
  (`$XDG_CONFIG_HOME/ced/config.json` if you set that) to one of
  `"copilot"`, `"claude"` or `"gemini"`, then restart ced:

  ```json
  { "chatagent": "copilot" }
  ```

  Delete the key to go back to the default (Copilot).

> The ≡ menu opens with every section folded, so this is a click on the
> **Copilot** header first, then the row. Every AI setting lives in that
> one group.

Re-picking the agent you're already on — it's listed as
*"(current — restart)"* — is the deliberate **retry gesture**: it tears
the connection down, clears the "this agent is unavailable" verdict, and
starts fresh. That's how you recover from a crashed agent, and how you
pick up a binary you installed mid-session. For Copilot specifically,
toggling **≡ → Copilot → Disable/Enable Copilot** does the same thing.

Switching backends keeps your transcript and any pending attachments —
an info line marks where one agent's answers end and the next one's
begin.

### 3. Authenticate

Each agent authenticates its own way, entirely outside ced:

- **Copilot** — **≡ → Copilot → Sign in to GitHub** runs GitHub's
  device flow:
  1. A dialog shows a short device code and the URL
     `github.com/login/device`.
  2. Pick **Yes** — the code is copied to your clipboard and your
     browser opens the URL. (Over SSH the browser can't open on the
     remote box, of course — just visit the URL on your laptop; the
     code stays visible in the status bar the whole time.)
  3. Paste the code in the browser and approve. When GitHub finishes,
     the status bar shows `Copilot ✓` and the menu row flips to
     **Sign out**.

  Credentials are stored by `copilot-language-server` itself and shared
  with Copilot in other editors, so this is once per machine — not per
  project, not per session. The chat panel reads the same credentials.
- **Claude Code** — run `claude` in a terminal and sign in, or export
  `ANTHROPIC_API_KEY`.
- **Gemini** — run `gemini` in a terminal and sign in.

If a handshake fails, the panel writes the protocol error into the
transcript followed by that agent's auth hint — auth is the
overwhelmingly likely cause.

### 4. Inline suggestions (ghost text) — Copilot only

Ghost text comes from Copilot's completions sidecar, which is a
separate process from the chat panel. It's on by default once you're
signed in, regardless of which chat backend you picked. Type, pause for
a beat, and a dimmed suggestion appears at your cursor:

- **`Tab` accepts** the suggestion (with nothing showing, `Tab` is
  plain indentation as always).
- **`Esc` dismisses** it — as does moving the cursor or just typing
  through it.
- Multi-line suggestions show their first line inline plus a `⋯+N`
  marker for the rest; accepting inserts the whole thing (one undo
  step).
- Suggestions work in any text file, not just Go.

Don't want ghost text but still want sign-in and chat? **≡ → Copilot →
Disable inline suggestions** turns off just this feature, persisted
across restarts.

### 5. Chat panel

Open it with **≡ → Copilot → Show … chat** (the row names your current
agent). The panel docks as a full-height strip on the **right** edge by
default; it is a [tool window](#tool-windows) like any other, so you can
move it to the left or the bottom and the choice sticks for that project.

- Type in the composer at the bottom; **`Enter` sends**. Answers stream
  in live. `↑` / `↓` recall previous prompts.
- **Paste into the prompt** with your terminal's normal paste (`Cmd+V`,
  right-click, middle-click) or with `Cmd+V` for text you copied inside
  ced. Either way the text lands at the caret; since the composer is one
  line, a multi-line snippet is flattened — line breaks and tabs become
  single spaces — so the whole paste survives instead of just its first
  line.
- **⏹ stops** an answer mid-turn; **✕** (or the menu toggle) hides the
  panel — the conversation survives hide/show.
- **Model picker**: **≡ → Copilot → Chat model: …** lists the models
  the agent offers, with premium multipliers where it reports them.
  Your pick persists as `"chatmodel"` and is re-applied on every
  reconnect.
- **Start a fresh conversation**: **≡ → Copilot → New chat** (`Esc a x`)
  clears the panel *and* the agent's memory of it — a clear that only
  wiped the screen would leave the model still answering against
  everything above, and still charging for it. Nothing is lost: the
  conversation is saved on its way out, so the row asks for no
  confirmation.
- **Go back to an old one**: **≡ → Copilot → Recent chats…** (`Esc a r`)
  lists what you have been asking, newest first, with the project named
  when it isn't this one. ced saves the live conversation after every
  turn — so a crash costs you at most the question you were typing — and
  keeps the last 30 under `~/.config/ced/chats/`, one JSON file each.

  A reopened chat is the **transcript**, not a resumed session: the text
  is back, but the agent's memory of it died with its process, and the
  panel says so at the top. Quote what matters or re-attach the files
  before asking a follow-up.
- **Copy anything**: click **⧉ copy** under a response to lift that
  answer, **⧉ copy conversation** at the end for the whole transcript
  (also at **≡ → Copilot → Copy chat transcript**), or drag across the
  text and hit `Cmd+C`. `Esc` drops a selection.
- Drag the panel's right-edge splitter to resize; scroll wheel and
  `PgUp` / `PgDn` move through the transcript.
- An edge shows one tool at a time, so if you move the chat onto an edge
  something else is using, that panel tucks away until you bring it back
  (see [Tool windows](#tool-windows)).

### 6. Sending your code as context

Attachments are **pushed with your prompt**, not fetched — the agent
gets the bytes in the same turn, with no round trip and no permission
prompt interrupting your question.

- **Auto-attach is on by default.** Whatever tab is active rides along
  with your prompt; if you have text selected, the **selection wins**
  (a highlighted region is a narrower question). Toggle it at
  **≡ → Copilot → Enable/Disable auto-attach current file**, persisted
  as `"chatcontext"`.
- **Attach more**: **Attach current file / selection to chat**, or
  **Attach file to chat…** for the fuzzy file picker. Attaching opens
  the panel — context you can't see is context you can't trust.
- Attachments show as **`▤` chips** above the composer. Each chip's ✕
  removes it; the ✕ on an auto-attached chip flips the toggle off.
  **Clear attachments** drops them all.
- Content comes from the **open buffer**, so unsaved edits are what the
  agent sees. Payloads cap at 64 KB, cut on a line boundary, and the cut
  is announced.
- Attachments are **per-turn**: they're listed in a `▤` note in the
  transcript and then cleared. ACP sessions keep history server-side, so
  a sticky attachment would re-send the whole file on every prompt for
  the rest of the session.

### 7. Letting the agent read and write your files

The chat panel is a full ACP client: agents can ask to read and edit
your files, and **you approve each request**.

- A request opens a picker with **the agent's own options** (allow once,
  allow always, reject, …). Your decision is echoed into the transcript
  as `✓ allowed` / `⊘ rejected`, so later answers that reference it make
  sense.
- Dismissing the picker (`Esc` or a click outside) counts as a
  rejection. Requests that are still pending when you press ⏹, switch
  agents, or close the panel are answered as cancelled.
- Requests **queue politely** — a prompt never steals the modal slot
  from a dialog or the open menu; it resurfaces when the slot frees.
- **Reads serve your open buffer** (unsaved edits included) before
  falling back to disk.
- **Writes land on disk**, then the tree refreshes: a clean tab reloads
  itself, a dirty tab warns you. Each write leaves a `✎ wrote <path>`
  receipt in the transcript.
- **A write keeps the file's format.** It is saved the way ced saves
  the file itself, with the same line endings, BOM and
  [encoding](#files-that-arent-utf-8). If the agent's text has a
  character a Windows-1252 file can't hold, the write is refused and
  the agent is told why. The file is never converted to UTF-8 behind
  your back.
- **Everything is confined to the project root.** A path outside it gets
  an error the agent can read, not silence.

**Read-only chat.** If you'd rather ask questions with no possibility of
an edit landing, **≡ → Copilot → Block agent file changes (read-only
chat)** switches the whole capability off (persisted as `"chatwrite"`).
With it off ced tells the agent at connect time that it cannot write,
refuses its own write path outright, and auto-rejects any tool call the
agent labels as an edit, delete, move, or shell command — no prompt to
mis-click, with a `⊘ rejected (read-only chat)` line in the transcript so
you can see it happen. Reads and searches still ask normally. The
per-request prompt is the primary guard; this is the belt-and-braces
posture for reviewing an unfamiliar repo, or for letting an agent explain
code you don't want it touching.

Blocking takes effect immediately, including for a request already
queued. Re-allowing writes mid-session only updates what the agent was
*told* it can do after you restart it (**Chat agent → current —
restart**) — the transcript says so when it matters.

### 8. MCP servers (more tools for your agent)

[Model Context Protocol](https://modelcontextprotocol.io) servers give an
agent tools beyond your code: an issue tracker, a database, a docs index,
your own scripts. Declare them once and **whichever chat backend you're
running gets them** — this isn't a Copilot feature.

Create `~/.config/ced/mcp.json`. It's the same shape Claude Desktop and
friends use, so you can paste a block you already have:

```json
{
  "mcpServers": {
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"],
      "env": {"GITHUB_PERSONAL_ACCESS_TOKEN": "ghp_…"}
    },
    "filesystem": {"command": "mcp-server-filesystem", "args": ["/srv/data"]},
    "parked":     {"command": "old-server", "disabled": true}
  }
}
```

VS Code's `"servers"` spelling of the top-level key works too. Remote
servers take `{"type": "http", "url": "…", "headers": {…}}` instead of a
command.

**What happens with them:**

- **Your chat agent gets them at connect time.** ced hands the enabled
  servers to the agent when the chat session opens; the agent runs its
  own copy of each and calls their tools during a turn. The transcript
  says which servers went out — and names any the agent can't reach
  (some agents don't support remote MCP transports), because a tool
  that's silently missing is the one you can't debug.
- **You can drive them yourself** from **≡ → MCP → MCP servers…**:

  | Row | What it does |
  | --- | --- |
  | `● github (12 tools)` | Status per server — `●` connected, `◌` connecting, `✕` failed with the reason, `○` idle, `·` disabled |
  | **Tools…** | Connects if needed, then lists the server's tools |
  | **Connect / Reconnect / Disconnect** | Manual lifecycle — a crashed server never restarts itself |
  | **Server info** | What was declared, what the server reports about itself, and why the last attempt failed |

  Picking a tool opens a JSON-arguments prompt pre-filled from the tool's
  own schema (a tool that needs no arguments just runs). The result opens
  in a dialog; **Copy last result** puts the untruncated text on your
  clipboard.

Notes:

- **Nothing is spawned until you ask.** Declaring a server doesn't launch
  it — ced starts one only when you connect from the menu, and the chat
  agent starts its own separately.
- ced's own connections are **stdio-only**. Remote (`http`/`sse`) servers
  are still declared to your agent; ced just doesn't dial them itself.
- One server failing is that server's problem: it gets a `✕` row with the
  reason and everything else carries on.
- Edited the file while ced was running? **≡ → MCP → Reload MCP config**.
- `env` values are secrets — ced shows only the **keys** in menu rows, so
  a screenshot of the picker never leaks a token.

### 9. Skills (reusable instructions for your agent)

A **skill** is a folder with a `SKILL.md` in it — a named, reusable set
of instructions ("how to run this project's app", "how we use this
library"). Claude Code and friends already keep them in `~/.claude/skills`
and in `.claude/skills` inside a repo, and **ced reads those folders as
they are**. Nothing to duplicate, nothing to convert.

```
~/.claude/skills/my-skill/SKILL.md      # personal — all your projects
<project>/.claude/skills/my-skill/      # project — checked in beside the code
~/.config/ced/skills/my-skill/          # ced's own, if you want a third place
```

A skill file is markdown with a small frontmatter block:

```markdown
---
name: run-ced
description: Launch the real binary and capture the screen. Use when
  asked to run ced or confirm a UI change works in the real app.
---

# Running ced
…the instructions…
```

**Using one:** **≡ → Skills → Use skill in chat…** lists everything found,
with its scope and description:

```
btypedb-embedded-kv-store (user) — btypedb is an embedded, typed, ordered…
run-ced (project) — Launch and drive the real ced binary to see what it…
```

Pick one and it attaches to your **next** chat message — the chat panel
opens with a `▤ skill: run-ced` chip above the composer, so you can see
what's about to go out (and drop it with `✕`). Type your question, press
Enter, and the skill's instructions go with it, along with the path to
the skill's own folder so an agent with file access can read the scripts
and references sitting beside the markdown.

Two more rows: **Open skill…** opens a `SKILL.md` in a tab (reading it is
how you learn what it will actually tell the agent to do — and editing it
is how you change that), and **Reload skills** rescans and reports what
it found, which is where a file that failed to load says why.

Notes:

- **ced never runs a skill.** It's markdown handed to your chat agent —
  the same as attaching a file, with a line saying "follow this".
- **Per message, not sticky.** A skill applies to the turn you attach it
  to. Attaching it to every message afterwards would re-send the whole
  file each time, and you'd pay for it each time.
- **Agent-agnostic.** Copilot, Claude Code, Gemini — whichever backend
  the panel is running gets it.
- **A project skill shadows a personal one of the same name**, so a repo
  can override a habit of yours for the people working in it.
- The pickers rescan every time you open them, so a skill you just wrote
  is already in the list.

### 10. Summarize what you're reading

**≡ → Copilot → Summarize…**, or `Esc a z`.

The one *reading* verb in the AI menu: it asks whichever agent you're
running what the code in front of you actually says.

**Selection beats file.** Highlight a region and it summarizes those
lines; highlight nothing and it takes the whole file. The menu row tells
you which before you click it:

```
Summarize main.go…                 # nothing selected
Summarize selection (24 lines)…    # a region highlighted
```

The answer arrives as a **normal chat turn** in the panel — not a popup.
That's deliberate: a summary is prose of unknown length that you'll want
to read beside the code, scroll back through, copy out, and ask the
obvious follow-up about ("what calls that?"). All of which the panel
already does, and a dialog doesn't.

What goes out is what you're looking at, **including unsaved edits** —
the same rule chat attachments follow, so a summary is never of the
stale copy on disk. The prompt asks for a description, not a review; if
you want the review, ask for it as a follow-up in the panel that's now
open in front of you.

If the agent is still starting up, the request is queued and sent the
moment it's ready — you don't have to press the key twice.

### Turning it off

Every switch lives in the `≡ → Copilot` menu and persists to
`~/.config/ced/config.json`:

```json
{
  "copilot": "off",          // never spawn GitHub's binary at all
  "suggestions": "off",      // keep Copilot sign-in and chat, but no ghost text
  "chatcontext": "off",      // don't auto-attach the current file to prompts
  "chatwrite": "off",        // read-only chat: the agent may not change files
  "chatagent": "copilot",    // chat backend: "copilot" (default), "claude", "gemini"
  "chatmodel": "<model-id>"  // preferred model for the chat session
}
```

One of them lives in `≡ → Git` instead, because its subject is the
commit rather than the agent: **AI commit trailer** (`"commitmsgtrailer"`,
default on) decides whether a commit message the agent *drafted* carries
a `Co-Authored-By:` line naming it. A message you typed never gets one.
The commit prompt's `[trailer: on]` chip, beside the ✦ button, overrides
the setting for a single commit without changing it.

If the agent answers a draft request with an error, such as a used-up
quota, the status bar shows the reason and no prompt opens.

MCP servers live in their own file (`~/.config/ced/mcp.json`) — delete an
entry, or give it `"disabled": true`, to take it out of play.

Skills have no switch: an empty skills folder means an empty list, and
nothing about them runs until you pick one.

The four toggles default to `"on"` — which costs nothing until you
actually install a binary and sign in. Note that `"copilot": "off"` is a
kill switch for **GitHub's binary only**: it stops the completions
sidecar and the Copilot chat backend, but Claude Code and Gemini are
gated purely by their binary being on `$PATH`.

## Send to GoNotes

[GoNotes](https://github.com/rohanthewiz/gonotes) is a self-hosted
note-taking app — markdown notes with categories, tags and full-text
search, in a browser or a terminal UI. ced can drop the text you're
looking at straight into it.

**≡ → Notes → Send … to GoNotes…**, or `Esc a n`.

**The selection is the note.** Highlight a region and that text becomes
the note's body, verbatim — nothing prepended, nothing wrapped around
it. Highlight nothing and you get the whole file. Where it came from
(project, path, line range) goes in the note's *description* instead, so
the body stays clean enough to edit later, and every capture is tagged
`ced` so the set is findable.

A prompt asks for the title, pre-filled with something usable already:

```
┌─ New GoNotes note ───────────────────────────────────────────┐
│ title   ·   alt+a = ✦ AI   ·   alt+p = private               │
│ internal/app/find.go:120-148                                 │
│                          [private: off]  [ ✦ AI ]  OK Cancel │
└──────────────────────────────────────────────────────────────┘
```

- **`[ ✦ AI ]`** (or `alt+a`) hands the text to your chat agent and asks
  it to name the note. The answer only ever *pre-fills* this field —
  nothing is saved until you press Enter — and the request is a normal
  visible turn in the chat panel, so you can watch it and stop it.
- **`[private: off]`** (or `alt+p`) routes the note into GoNotes'
  private database, which is encrypted at rest when you've set
  `GONOTES_ENCRYPTION_KEY`. It's a per-note decision, not a setting.

Like the summarize verb, the body comes from your **buffer**, unsaved
edits included.

### Setup

ced talks to a **running GoNotes server** over its REST API — not to the
database files, which are single-writer and belong to whatever process
has them open. So: start GoNotes (or the macOS app), and ced will find
it on `http://localhost:8444`.

Credentials are the **same environment variables GoNotes' own tools
read**, so there's nothing ced-specific to configure:

| Variable | Meaning |
| -------- | ------- |
| `GONOTES_URL` | Server address. Default `http://localhost:8444`. |
| `GONOTES_USER` | Username (`GONOTES_SYNC_USERNAME` also accepted). |
| `GONOTES_PASSWORD` | Password (`GONOTES_SYNC_PASSWORD_B64` also accepted). |
| `GONOTES_TOKEN_FILE` | JWT cache. Default `~/.gonotes/.api_token`. |

**If you've signed in once with the GoNotes TUI, you're already signed
in here** — the token cache is shared. Otherwise export the username and
password and ced will log in on the first capture and cache the token
for the rest.

There is no ced config key for any of this, deliberately: a second place
to say the same thing is a second place for it to be wrong, and your
password has no business in a file ced writes.

### When it doesn't work

ced never pings GoNotes in the background and the menu row never dims —
the server is a separate process you start and stop, so a row that
vanished whenever you restarted it would be wrong exactly when you asked
for it. Instead, a failed send opens a dialog with the reason and the
address that was tried:

```
Could not save the note.

GoNotes at http://localhost:8444: connection refused

Server: http://localhost:8444  (override with GONOTES_URL)
```

Nothing is lost when that happens — the text is still in your buffer.
The usual causes are the server not running, or no credentials, which
says so by name and tells you which variables to set.

## Themes

ced ships **ten** color themes. Switch with **≡ → Theme** (or type
"theme" into the command palette, `Esc k`) — the change is instant, no
restart, and it's remembered in `~/.config/ced/config.json`.

| Theme | | Theme | |
|---|---|---|---|
| `tokyo-night` | Tokyo Night — the default | `dark-game` | Neon / synthwave |
| `darcula` | JetBrains Darcula, on a darker background | `dark-city` | Desaturated noir |
| `gruvbox-dark` | Gruvbox Dark | `solarized-light` | Solarized Light ☀ |
| `solarized-dark` | Solarized Dark | `corporate` | Clean light blue/grey ☀ |
| `cool-blue` | Nord | | |
| `super-warm` | Warm amber / rust | | |

Or set it by hand:

```json
{ "theme": "gruvbox-dark" }
```

An unknown name falls back to the default with a one-line explanation —
a color preference can never stop the editor from opening.

### Rolling your own

Theme files live in `~/.config/ced/themes/*.json` (or
`$XDG_CONFIG_HOME/ced/themes/`). **Only eight colors are required** —
everything else is derived:

```json
{
  "colors": {
    "bg":     "#101018",   "fg":   "#e0e0f0",
    "muted":  "#707088",   "line": "#303040",
    "accent": "#78a8f0",
    "ok":     "#88cc70",   "warn": "#e0b060",   "err": "#f07080"
  }
}
```

That's a complete, working theme. The file is named `midnight.json`, so
the theme is called `midnight`. ced fills in the other twenty-seven
colors from those eight: the selection is a wash of `accent` over `bg`,
strings take `ok`, deleted-line marks take `err`, and so on. Any derived
color can be stated explicitly to override it (`"syn-keyword": "#ff5cf5"`,
`"selection": "#372b6b"`, …), and later derivations follow your value.

Optional top-level keys: `"name"` (defaults to the filename),
`"label"` (what the picker shows), and `"dark"` (inferred from the
background's brightness when absent).

### The editing loop

**≡ → Customize theme…** does the tedious part: it copies the theme
you're on — every derived color spelled out, so you can see the whole
board — into `themes/<name>-custom.json`, switches to it, and opens the
file in a tab. Change a hex, hit Save, and the editor repaints
immediately. That save-to-preview loop is deliberately the whole
customization UI; ced has no settings dialog and isn't getting one.

Naming your file after a built-in (`tokyo-night.json`) **replaces** it
in the picker, in place — which is how you tweak a shipped theme without
adding a near-duplicate row next to it. Editing themes from outside ced?
**≡ → Reload themes**. A broken theme file costs you that theme and
nothing else: you get one warning, and the rest of the registry loads.

## Configuration (`config.json`)

Preferences live in `~/.config/ced/config.json` (`$XDG_CONFIG_HOME/ced/`
when that is set). Every key is optional — a missing key, or a missing
file, means the default — and most are written for you by the ≡ row that
flips them, so you rarely open the file. On/off keys take the strings
`"on"` and `"off"`, or JSON `true` / `false`. A value ced can't read
costs only its own key: that key keeps its default, the rest of the file
still applies, and the status bar names what was wrong at startup. A key
ced doesn't know is kept untouched when a ≡ row rewrites the file.

```json
{ "autosavedelay": "10s", "theme": "darcula", "terminal": "tmux" }
```

| Key | Values (default first) | What it sets |
| --- | --- | --- |
| `"icons"` | `auto` / `on` / `off` | Nerd Font icons in the file tree; `auto` uses them when a Nerd Font is detected. Hand-edited. |
| `"autosave"` | `on` / `off` | Save dirty tabs after an idle pause. ≡ File → *Disable auto-save*. |
| `"autosavedelay"` | `"5s"`, or any duration / bare seconds | How long that pause is, clamped to 500ms – 5m. Steady typing is still saved every 30s, or every pause if it's longer. Hand-edited. |
| `"termdock"` | — | Retired: still parses, ignored. Where each panel docks is per project now (see [Tool windows](#tool-windows)). |
| `"findalldock"` | `top` / `right` | Where the Find-all list docks. ≡ View, or the list's own dock button. |
| `"blamestyle"` | `bands` / `compact` | The blame column's look. ≡ Git → *Blame style: …*. |
| `"diffview"` | `unified` / `split` | Every diff pane's layout. ≡ View → *Diff view: side by side*. |
| `"execmarks"` | `on` / `off` | The `*` after executable files in the tree. |
| `"treeautofit"` | `on` / `off` | The tree widens itself to fit its rows; dragging its splitter writes `off`. |
| `"wordhl"` | `on` / `off` | The box around other visible uses of the word at the caret. |
| `"inlayhints"` | `on` / `off` | Language-server inlay hints at the ends of lines. |
| `"diagnote"` | `on` / `off` | The caret line's worst problem, painted after its end. |
| `"spellcheck"` | `on` / `off` | Underline misspelled words in Go struct-tag names (see *Spelling in struct tags*). |
| `"copilot"` | `on` / `off` | Whether ced runs `copilot-language-server` at all (only when installed). |
| `"suggestions"` | `on` / `off` | Copilot ghost-text completions while you type. |
| `"chatagent"` | `copilot` / `claude` / `gemini` | The chat backend. ≡ AI → *Chat agent: …*. |
| `"chatmodel"` | the agent's default / a model id | The chat model. ≡ AI → *Chat model…*. |
| `"chatcontext"` | `on` / `off` | Each chat prompt carries the active file (or selection). |
| `"chatwrite"` | `on` / `off` | Whether the chat agent may change files (each change still asks). |
| `"plugins"` | `on` / `off` | The kill switch for every [plugin](#plugins). |
| `"remote"` | `on` / `off` | Listen for `ced --remote` / `--wait` from other panes. |
| `"session"` | `on` / `off` | Reopen a folder's tabs, two views side by side included, and where you were in them, when you open it again. |
| `"theme"` | `tokyo-night` / any theme name | The colour theme. ≡ View → *Theme: …*. See [Themes](#themes). |
| `"terminal"` | `auto` / `ced` / `cats` / `tmux` / a command line | What *Open in terminal* opens; a command line runs from the folder with `{{DIR}}` replaced. Hand-edited. |
| `"underlinecolor"` | `auto` / `on` / `off` | Whether underlines may have a colour and a shape: tab groups, and the wave under a problem (needs a terminal that parses it). Hand-edited. |
| `"images"` | `auto` / `on` / `off` | Whether images are drawn sharp, in a terminal that can (see [Images](#images)). Hand-edited. |
| `"cursor"` | `bar` / `terminal` | The text cursor: a thin blinking bar, or whatever your terminal is set to. Hand-edited. |
| `"commitmsgtrailer"` | `on` / `off` | `Co-Authored-By` on commit messages the chat agent drafted. ≡ Git → *AI commit trailer: …*. |

Other files beside it each hold one thing ced can't know for you:
`mcp.json` ([MCP servers](#8-mcp-servers-more-tools-for-your-agent)),
`favorites.json` ([favorites](#favorite-locations)), `state.json`
(recent folders, per-project tabs and layout), `dictionary.txt` (your
words for [struct-tag spelling](#spelling-in-struct-tags)), `themes/`, `skills/`,
`plugins/`, `chats/`, `recover/` (unsaved edits rescued when ced crashed
or was killed, one folder per rescue),
`actions.json` ([custom actions](#custom-actions-open-remote-files-on-your-laptop))
and `rc.grsh` (sourced by the terminal panel).

## Project layout

```
.
├── main.go                   # Command line (urfave/cli): folder / file / --last / --remote / ced fav
├── internal/
│   ├── app/                  # Event loop, layout, menus, modals, panels, every user-facing verb
│   ├── editor/               # Buffer, tab, undo, file IO + safe saves, syntax, find/replace, soft wrap
│   ├── diff/                 # Patience line differ + word-level diff for side-by-side views
│   ├── search/               # Find all in project over the file index; plugin recipe scan
│   ├── finder/               # Project file index + fuzzy matcher
│   ├── filetree/             # Lazy directory tree with identity-preserving refresh + type-to-find
│   ├── format/               # Formatters, trust store, JSON/SQL/CSV checks, in-process JSON + SQL formatters
│   ├── spell/                # Struct-tag spell check (dictionary from github.com/rohanthewiz/spell)
│   ├── lsp/                  # JSON-RPC client (language servers, Copilot sidecar, ACP chat, MCP)
│   ├── mcp/                  # MCP inventory (mcp.json) + stdio client
│   ├── skills/               # SKILL.md inventory (~/.claude/skills et al)
│   ├── plugins/              # Plugin manifests + compiler-output parser
│   ├── chatstore/            # Saved chat conversations, one JSON file each
│   ├── gonotes/              # GoNotes REST client (send a selection as a note)
│   ├── customactions/        # Loader for ~/.config/ced/actions.json
│   ├── session/              # state.json: recent folders, per-project tabs and layout
│   ├── history/              # .ced/history.bytdb: recent files and locations, bookmarks, search history, places in books
│   ├── favorites/            # favorites.json: named locations for `ced fav`
│   ├── remote/               # `ced --remote` / `--wait`: hand a file to a running ced
│   ├── userconfig/           # config.json, read key by key
│   ├── theme/                # Named themes: palette derivation, contrast, registry
│   ├── book/                 # A folder of markdown files in reading order, for book mode
│   ├── cats/                 # cats host detection, control socket, event stream, hooks
│   ├── transfer/             # Moving to another disk: copy, then delete what hasn't changed since
│   ├── trash/                # Move to Trash on macOS and Linux
│   ├── unpack/               # Archive extraction (zip, tar, gz, bz2; 7z, rar, xz by a tool)
│   ├── crash/                # Panic guard for goroutines + rescue of unsaved buffers
│   ├── child/                # Detached child processes (git, formatters, plugins)
│   ├── clipboard/            # OSC 52, plus `tmux load-buffer` inside tmux
│   ├── fileclip/             # The clipboard for files, shared with Finder and other ceds
│   ├── icons/                # Nerd Font detection + glyphs
│   ├── readme/               # Reads this README's tables so tests can pin it to the code
│   └── version/              # Single-line version constant
├── cats-plugin.toml          # How the cats plugin host builds and runs ced
├── .github/workflows/        # Test workflow (test.yml; every push to main, and release tags)
└── Makefile
```

## Development

```sh
make run          # build and run against the current directory
make build        # build to ./bin/ced
make alt          # build, then install to ~/bin as `ce` (beside the cats plugin's ced)
make build-linux  # cross-compile a static linux/amd64 binary
make test         # full suite with -race
make test-short   # quick iteration loop (-short, no race)
make coverage     # writes coverage.out + a browsable coverage.html
make tidy         # go mod tidy
make clean        # rm -rf bin + coverage artifacts
```

Run the tests locally before you push. There is a GitHub Actions
workflow ([`.github/workflows/test.yml`](.github/workflows/test.yml),
`go test -race ./...` on Linux, with the newest Go) that runs on
every push to `main`; `gh workflow run test.yml` starts it for another
branch. It is the only Linux run there is. macOS is tested locally, and in
CI only when a release tag is pushed. New code needs a corresponding
`_test.go` — see CLAUDE.md for the bar. Behaviour that belongs to tmux
(Esc arriving as Alt, mouse forwarding, clipboard passthrough) is
checked inside tmux in a Linux container by
`.claude/skills/run-ced/tmux/checks.sh`.

This README is pinned to the code by tests, so a feature can't land
without its row: the [hotkey tables](#hotkeys) (`leader_test.go`), the
[Command-key accelerators](#command-key-accelerators) (`metakeys_test.go`),
the [Alt chords inside dialogs](#alt-chords-inside-dialogs)
(`altchords_test.go`), the [≡ menu reference](#the--menu-row-by-row)
(`app_test.go`), the [right-click menus](#right-click-menus)
(`modals_test.go`, `tabcontext_test.go`, `contextmenu_test.go`), the
[tool-window table](#tool-windows) (`toolwindow_test.go`) and the
[config.json table](#configuration-configjson) (`userconfig_test.go`).
Each fails both ways — a row missing, or a row naming something gone.

## Releases

A release is a version bump and an annotated tag on `main`, made by hand.
No workflow publishes anything, and there are no binary downloads. The cats
plugin host builds ced from source at the tag or commit it fetches.

1. Set the same `x.y.z` in `internal/version/version.go` and in
   `cats-plugin.toml`'s top-level `version =`.
   `TestVersion_MatchesCatsManifest` fails while they differ.
2. Run `make test`, then commit `Release ced x.y.z` on `main`.
3. Run `git tag -a vx.y.z -m "ced x.y.z"` and
   `git push origin main vx.y.z`. The tag also runs the tests in CI on
   Linux and macOS.

Pick a number past the latest tag, not just past `version.go`.

The GitHub Releases page stops at v0.2.0, from the retired
release-branch pipeline. Later versions exist only as tags.

## License

MIT — see [LICENSE](LICENSE).

Copyright © 2026 Cloudmanic, LLC.
