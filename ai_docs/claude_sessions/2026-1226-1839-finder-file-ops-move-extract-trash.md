# Finder's file operations in ced: move, extract, Trash

Session: `21db4098-1520-490f-af94-f633bf79a190`

## Ask

Use ced in place of Finder for copying, moving, compressing, decompressing,
and creating and deleting files and folders.

## What was missing

Create, delete, copy, paste and zip were there. Three things were not: a
**move** of any kind (Rename refuses a path), **extracting** an archive, and
a delete that can be **taken back**.

## What changed

1. **Move** (`app/moveto.go`): *Move to…* asks for a folder anywhere on disk;
   *Move here* moves what **Copy** picked up instead of pasting it. Open tabs
   follow, unsaved edits included.
2. **Moving to another disk** (`internal/transfer`): copy, switch the tabs,
   then delete only what still has the version that was copied.
3. **Extract** (`app/extract.go`, `internal/unpack`): `.zip`, `.tar`,
   `.tar.gz`, `.tar.bz2`, `.gz`, `.bz2`, beside the archive, standard library
   only.
4. **Move to Trash** (`app/trash.go`, `internal/trash`): `/usr/bin/trash` on
   macOS 15+, a rename into `~/.Trash` on older ones, the freedesktop.org
   Trash on Linux.
5. **Bug fixed: a renamed open file lost its language server.** Rename
   rewrote `Tab.Path` and nothing else, so the server kept the old document
   open and never got edits for the new one. `pathMoved` (`fileops.go`) is
   now the one place a path change is applied, for rename and move.

Doors: the tree's right-click menu, ≡ File (6 new rows), the ticked-items
picker, and *Move to…* on tabs. README tables, CLAUDE.md and the layout pins
follow.

## Decisions

- **No Cut.** Move here is Finder's own ⌘C then ⌥⌘V: nothing sits half
  removed between the two steps.
- **A taken name is a question on a move**, not Paste's silent " copy". A
  copy is expected to be called something else; a moved file that changed its
  name looks like it went missing.
- **Tabs switch between the copy and the delete.** Switching after the delete
  would let a save in between re-create the old file.
- **The delete half never uses `os.RemoveAll`.** A file that changed or
  appeared during the copy is kept and named in the receipt. A source holding
  a socket or device is refused before anything is written, since the
  original would be deleted with no copy of it.
- **Trash sits beside Delete and doesn't replace it.** Over SSH there may be
  no Trash anyone will open. It never asks because it never loses: unsaved
  tabs are saved first, and a failure is never turned into a real delete.
- **An archive is hostile input.** `..` refuses it, `os.Root` confines every
  create, symlinks are made last so nothing is written through one, and links
  leading outside are skipped and reported. It is unpacked into a staging
  folder and renamed, so a failure leaves nothing.
- **Extract is offered by name**, so a `.docx` or `.jar` gets no row.

## Verification

- Full suite with `-race` on macOS: 3051 app tests and every other package,
  0 failures, in 52s as four shards. The README changed after that; its pins
  were re-run and pass.
- Linux, in a `golang:1.26.1` container: the whole app suite (3051) and the
  three new packages pass, without `-race`. CI was not run.
- `FuzzExtract`: 14,500 runs, no finds.
- The rename test fails with the fix taken out.
- Real binary (`run-ced`) with a scratch disk image as the second disk: an
  unsaved file moved across and then saved in its new place, keeping its
  extended attribute; a trashed file landed in that disk's own Trash with its
  unsaved edit; a zip made by `ditto` (Finder's format) unpacked with its
  symlink and execute bit, and no `__MACOSX`.
- Not checked: Put Back in Finder, and a macOS older than 15 (N-173).

## Useful later

- The app suite is 50s in one process, and package-level seams rule out
  `t.Parallel`. Building it once with `go test -c` and running four
  processes over disjoint `-test.run` lists brought a full `-race` run of
  everything to 52s.
- `go test -overlay` runs a test against a file with the fix removed, without
  touching the work tree.
- `hdiutil create` + `attach -mountpoint` gives a real second filesystem for
  EXDEV and for Trash, away from the user's own.

## Next

Closed: None. Declined: None. Raised: N-169, N-170, N-171, N-172, N-173.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
