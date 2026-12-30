# The reader's place in a preview, an agent's error as a draft, and RAR in parts

Session: `ac73b8a8-9be4-4ce3-af43-ecfaa7ed7453`

## Ask

`/work-next-list`, no arguments: everything in Open and Validate that doesn't
need the user.

## What changed

| | Before | Now | Commit |
|---|---|---|---|
| N-182, the part no question hangs on | A markdown preview jumped and closed its blocks when the file changed on disk, and jumped when resized | The text at the top stays at the top; opened blocks and the find hit stay (`editor/markdownplace.go`) | `9599797` |
| N-096 | An agent's error came back filled in as the commit message, one Enter from being committed | The reason is in the status bar and no prompt opens; the same for the note title | `89d3c5d` |
| N-067 | `pg_format` never run for real | Run for real, its three command lines are right; no code change | `89d3c5d` |
| N-192 | Extract on the first part of a `.rar` set wrote a file of zeroes and said "Extracted" | The set comes out whole from any part, or the missing part is named (`unpack/rar.go`) | `77b6712` |
| N-173 | Restore on a Linux desktop not seen | `gio trash` lists and restores what ced trashed | `77b6712` |

## Decisions

- **The place is a text, not a row.** Every drawn cell already carries a stamp of
  the text it came from, so a new layout is scrolled back to that text; an edit is
  followed through the source line. A block is reopened only when it is recognised
  by what it holds: a neighbour with the same summary may hide another answer.
- **An agent's error is known by how it starts** (`Error:`, `API Error:`), because
  Copilot's server sends it as ordinary text in a turn that ends well.
- **ced reads a `.rar`'s headers itself**, though bsdtar unpacks it. bsdtar's exit
  code can't be trusted here: it also passes an archive cut off between two files.
- **The parts go to bsdtar joined, on its standard input**, with 512 zeroes behind
  them. Without those a RAR 5 set whose last part is shorter than that fails, with
  "(null)" for a reason.
- **A set is one archive** in the ≡ File picker and among ticked rows.

## Verification

- Suite with `-race` before each code commit. The last one: 3,112 app tests pass
  and 2 skip, the other 34 packages pass. After it only the wording of the
  missing-part message changed; the `unpack` tests and the app's Extract, menu and
  README tests were run again.
- CI on `89d3c5d` passes, macOS included.
- N-182: 5,000 random edits; the old binary jumps from s17 to s13 when the file is
  rewritten, the new one stays.
- N-096: Copilot's server 1.526.0. The account's monthly quota was used up, so
  **a real draft was not seen**, only the error and that both prompts come back.
- N-192: 23 `.rar` files from libarchive's test set, on macOS and Linux. 22 come
  out, the encrypted one is refused by name. The RAR 5 sets match the checksums
  in the archives. A set named the old way (`.r00`) was only built by the test.
- In the real binary: the picker's one row, a missing part, a whole set.

## Useful later

- `bsdtar --format pax -cf - @-` reads an archive from standard input, several RAR
  parts one after the other included.
- The first draft of the missing-part message was cut off by the status bar right
  before "is missing". Only the real binary showed it.
- `TestMDPlaces_RandomEdits` with `placeSeeds` at 5000 takes about 22 seconds.

## Next

Closed: N-067, N-096, N-192. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-173 (Restore on Linux passed), N-182 (what steps 1 and 2 left over is
built; step 3 waits for four answers). Full list: `ai_docs/todo/next-list.md`.
