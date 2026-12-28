# Mermaid diagrams in the markdown preview (N-167)

Session: `e829ae6f-4bc7-4a0c-a355-a97c2f24aa3f`

## Ask

N-167: should the preview draw mermaid blocks? The item recommended leaving
it. The owner decided: "Yes add the diagrams".

## What changed

1. **`internal/mermaid`** (new, ~4,600 lines without tests, no dependency):
   parsers for flowcharts, state diagrams and sequence diagrams, a layered
   layout, and a canvas of box-drawing characters. `Parse`, `Labels`, `Draw`.
2. **The preview** (`editor/markdownmermaid.go`): a `mermaid` fence becomes a
   picture that fits the pane. Too narrow a pane shows the source under
   "needs a wider window to be drawn".
3. **Double-click on a box** opens the source at that box's line
   (`Tab.MDLineAt`), since boxes beside each other share a row.
4. **The book checker** names each diagram that will show as its source, and
   why, and no longer calls the lines of a drawn one too long.
5. README, CLAUDE.md and the ced-book skill follow.

## Decisions

- **All or nothing.** A statement the parser doesn't know refuses the whole
  diagram. Leaving it out would show a picture with an arrow missing and no
  sign of it. Statements that only style are ignored.
- **The canvas is the last check.** Two lines that would run into each other
  throw the layout away and the next one is tried; with none left, the source
  is shown. Lines of different arrows may only cross, drawn as a bridge.
- **Too wide sideways turns to run down the page**: a terminal has height to
  spare and no width.
- **Find sees the words in the boxes at any width**, drawn or not, so its
  count doesn't change when the window does. When a diagram that could be
  drawn shows as source, keywords like `flowchart` are not found.
- **Lines and arrows get 4.5:1 contrast**, frames 3:1. An arrow is
  information, not decoration.

## Not drawn

Other kinds (`pie`, `gantt`, `classDiagram`, `erDiagram`, ...), and
`A@{ shape: ... }`, `box`, `create` and `--` regions.

## Verification

- Full suite with `-race` on macOS: 3,051 app tests and every other package,
  0 failures. The double-click test was added after that; it and the other
  preview tests pass with `-race`, and it fails on the old row-only lookup.
- The picture is read back: a test follows every line from box to box and
  compares it with the source. On the final code: 12,120 random flowcharts,
  41,039 pictures, no false arrow (~600 flowcharts in the normal run).
  Three deliberate breakages of the engine were each caught. Sequence
  diagrams have expected-picture tests and fuzzing, not a read-back.
- All 77 diagrams in the cats docs draw at 84 columns; at 60, 5 don't.
  Slowest about 4 ms.
- `FuzzDraw`: 15s on the final code (2.9M runs) after 40s earlier, no finds.
- Real binary (`run-ced`): Darcula and Solarized Light, a chapter of the cats
  docs, find on a diagram too wide to draw, double-click then typing.
- Not checked: Linux and CI; a real terminal's font (the pictures were seen
  through the capture tool).

## Useful later

- The read-back's `seeds` at 3000 takes well under two minutes. Run it after
  touching layout, order, place, route or paint, then put 150 back.
- Go's fuzzer showed 0 execs/s for long stretches: that was minimizing, not a
  slow input. `-fuzzminimizetime=1x` keeps the rate steady.
- The app suite under `-race` took 199s as four shards beside the other
  packages this time (52s last session): the shards were competing with a
  loaded machine.

## Next

Closed: N-167. Declined: None. Raised: N-174.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
