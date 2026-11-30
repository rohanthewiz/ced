# N-149 — realign the syntax grid after an unpatched edit

Session: `f78e59cf-5fb8-46b9-8a5f-31d0815c8fa3`

## Ask

Pick up next-list item N-149. Since N-128, a buffer over
`InlineLexBytes` (32KB) is lexed off the loop. Enter, paste and
multi-line deletes patch the grid's rows, but undo, line ops, reload and
multi-edits call `InvalidateStyles`. Until the async lex lands
(~100–200 ms on 256KB), the frame painted the OLD grid, so every line
below an inserted or removed line wore its neighbour's colours. The
item's suggestion: on invalidation, realign the grid by prefix/suffix
comparison against the lines it was lexed from (undo's `lineHunks`),
leaving the changed middle plain.

## Decisions

- **Record the text, not a snapshot at invalidation time.** The
  "before" text is gone by the time `InvalidateStyles` runs, and every
  caller invalidates AFTER mutating (checked: lineops, comment, undo's
  `afterHistoryEdit`, conflict, multiedit, Reload, ReloadAsEdit). So the
  grid now carries `Tab.classLines`, the text each row describes:
  - `installClasses` is the only way a lex's grid goes in (Render's
    inline lex, `AdoptClasses`). It copies `Buffer.Lines` into the tab's
    own array, never `Buffer.Lines`' own array (MoveLines rewrites that
    in place).
  - The patches keep it in step through `trackPatchedRows(lo, hi, n)`,
    called from `stylesAfterInsert/Delete` after a successful patch (the
    patches already run after the buffer mutation). A same-height patch
    is an O(n) copy; a split or join uses `slices.Replace`.
  - If a record doesn't fit, it is dropped (nil). With no record, the
    realign leaves the grid alone, which is the old behaviour.
- **Eager realign inside `InvalidateStyles`**, not lazily at paint time.
  With a lazy realign, a keystroke between an undo and the next frame
  would patch a misaligned grid. A small buffer's realign is wasted (the
  next Render lexes inline), but it costs one O(lines) compare, and one
  path is simpler to reason about.
- **Reuse `lineHunks`**, the undo layer's differ: prefix/suffix trim,
  then index-aligned or patience for the middle. No second differ.
- **Went past "changed middle plain"** for two reasons:
  - Plain alone would REGRESS the commonest undo: undoing a typing run on
    any file over 32KB. Before, the line kept its patched row (tail
    shifted by the typed count). With plain, it would flash uncoloured.
    So a line changed in place carries the classes of the runes it
    shares at its front with the hunk's removed line top-aligned to it,
    and at its back with the one bottom-aligned (`carriedRow`). Undo of
    typing comes back exact. Undo of a mid-line Enter takes the head
    from the first removed line and the tail from the second, which is
    patchRowsDelete in reverse.
  - Line ops are in the item's own list. A MOVED line takes its row from
    a pool of the edit's removed lines keyed by text (`rowPool`, across
    hunks, because patience reports a move as an insertion plus a
    removal). A DUPLICATED run (a pure insertion repeating the
    len(inserted) lines right above it, which is Ctrl-D's shape) copies
    those rows.
  - The rule tying these together: a class only ever stays with the very
    character it was lexed for.
- **Same-shape edits rewrite rows in place.** The first version rebuilt
  the outer slice on every realign: `BenchmarkMoveLines_BigBuffer`
  (256KB, a pair of moves) allocated 590KB. When no hunk changes the
  line count (undo of typing, a move, a comment toggle) every row keeps
  its index. Each hunk's old rows are cloned first, then overwritten.
  Result: ~1KB a pair. That is safe because only per-frame readers
  (Render, bracket.go) touch `Tab.Classes`; the single-row patches
  already write the outer slice in place.

## Found on the way (my own bugs, fixed before commit)

- **Aliased rows.** The duplicate rule first handed the copy the SAME
  row slice as its source. `patchRowDelete` edits a row's array in place
  (`append(row[:col], row[end:]...)`), so a Backspace on the copy would
  have shifted the source line's colours. Now it gets `slices.Clone`.
  The other rules hand each old row to at most one line.
  `TestRealign_DuplicatedRowIsNotShared` fails without the clone.
- **A botched "fails without the fix" check.** The first time I disabled
  the realign to prove the tests fail, the backup went to `$TMPDIR` while
  the restore read the scratchpad path, and `2>/dev/null` hid the failed
  copy. The disabled realign stayed in the file through one benchmark
  run, so that run's "with realign" numbers were really "without". I
  caught it on the next grep, verified the real backup was clean
  (byte-identical apart from the 3-line hack) and restored it. Later
  checks backed up to the scratchpad and confirmed with `cmp` before and
  after.

## What changed

Commit `67b5089`:

- `internal/editor/syntax.go`:
  - The header got an N-149 section and diagram.
  - `InvalidateStyles` now calls `realignClasses`.
  - New: `installClasses`, `realignClasses`, `realignedGrid`,
    `hunkRow`, `carriedRow`, `commonPrefixLen` / `commonSuffixLen`,
    `sameShape`, `rowPool` (`newRowPool`, `take`), `trackPatchedRows`.
  - `AdoptClasses` goes through `installClasses`.
  - The `InlineLexBytes` comment was updated.
  - The stale "theme layer invalidates every tab" note was replaced; a
    theme switch hasn't re-lexed since N-129.
- `internal/editor/tab.go`: the `classLines` field (documented), and
  Render's inline lex uses `installClasses`.
- `internal/app/syntax.go`: the header comment now says "realigned".
- `CLAUDE.md`: the Deferred syntax rule describes the realign, the
  record, the in-place path, "invalidate AFTER mutating" and the
  no-record fallback.
- Tests (`internal/editor/syntax_test.go`):
  - `syntaxTab` and `tab_test.go`'s `benchTab` / Enter budget test now
    install grids through `installClasses`, so they carry the record.
  - New: `TestRealign_UnpatchedEditKeepsTheRowsAroundIt` (11 edits: undo
    of typing / Enter / mid-line Enter / multi-line paste / a deleted
    line, move down, move up ×2, duplicate a line and a block, comment
    toggle, a line-adding multi-edit).
  - `TestRealign_ReloadKeepsUnchangedLinesBetweenChanges` covers the
    patience path through a real `ReloadAsEdit`.
  - `TestRealign_BigBufferFramePaintsWhatALexWould`: the Render seam,
    compared cell by cell against a freshly lexed tab.
  - Also new: `TestRealign_PatchesKeepTheRecordInStep`,
    `TestRealign_NoRecordLeavesTheGrid`,
    `TestRealign_DuplicatedRowIsNotShared`,
    `TestRealignedGrid_ByContent`,
    `TestCarriedRow_KeepsClassesWithTheirCharacters`,
    `TestRowPool_HandsOutRepeatsTopDown`.
  - Benchmark and budget: `BenchmarkMoveLines_BigBuffer` and
    `TestMoveLines_RealignStaysInPlace` (≤32KB a move).

## Verification

- With the realign disabled, every edit case, the reload case and the
  frame comparison fail; with it on, they pass. The aliasing test fails
  without the clone.
- `BenchmarkMoveLines_BigBuffer`: ~69 µs and ~1KB per pair of moves
  (~35 µs a move, nearly all of it `lineHunks`' prefix/suffix compare).
  `BenchmarkEnterThenRender` and `BenchmarkTypeThenRender` didn't move
  meaningfully (≈0.4MB and ≈0.14MB a frame).
- `make test` (race): all packages ok. After the clone fix,
  `go test -race ./internal/editor ./internal/app` ok again.

## Not done

- No check in the real binary: the effect lasts only the 100–200 ms
  before the lex lands, too brief to capture reliably with run-ced.
- No release.

## Next

Closed: N-149. Declined: None. Raised: None. Deferred: None.
Promoted: None. Moved: None. Updated: None.
Full list: `ai_docs/todo/next-list.md`.
