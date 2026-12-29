# What limits ced's UI, and frames that send only what changed

Session: `55972a48-9202-4287-a515-df4c5063c118` (run from the cats repository;
its doc of the same name has the whole analysis and cats' half)

## Ask

Can ced take fullscreen control of its pane, as Claude Code's `/tui fullscreen`
does, to push its UI further? Then: turn the plan into Next-list items and
start on the first.

## The answer

ced already runs that way: `/tui fullscreen` is the alternate screen with mouse
capture, which tcell has given ced from the start. The plan is about the limits
that are real, in five steps:

1. Rendering: N-179 here (built), cats N-106 (built).
2. Coloured curly underlines and a bar cursor: N-180, after cats N-107.
3. Focus mode, with the whole window in cats: N-181, cats N-108.
4. Two editor views in one ced: N-182. The largest; plan it first.
5. Images: N-183, cats N-109.

## What changed

**N-179, a frame sends only what changed** (`3aad3e0`). `draw()` starts with a
`Clear`, and tcell then takes every non-blank cell for a changed one, because
it compares a cell's text with what its buffer held a moment ago. Measured in a
PTY at 200×60: 40 typed characters sent 748 KB. `framescreen.go` puts a back
buffer between `draw` and tcell, and `Show` passes on the cells that differ.

## Decisions

- **A wrapper around tcell's screen**, so `draw()` keeps starting from a blank
  frame. Without the `Clear`, every surface would have to paint every cell it
  owns in every state.
- **Repaint when focus comes back.** Sending everything also cleaned up text
  another program wrote over the screen, at the next key. That now happens on
  focus-in and on a resize. It marks cells instead of calling `Sync`, which
  blanks the terminal first.
- **tcell's buffer is filled with blanks after a resize.** tcell reports a cell
  nobody has drawn as a space, so a blank compared equal, was never drawn, and
  no repaint could reach it. The comparison test caught it.

## Verification

- `BenchmarkFrame`, a frame that changes nothing: 10,508 bytes and 1.80 ms
  before, 28 bytes and 1.60 ms after. The prototype sent 18% less while
  scrolling.
- 400 random frames, with wide characters, resizes and style changes, show the
  same cells as drawing directly.
- Full suite with `-race`: 3,077 app tests pass, 2 skip, the other packages
  pass.
- Real binary: scrolled in a test cathost, ending on the same line as before.
- Not checked: a real terminal by eye, ssh, tmux. That is what N-179 now asks.

## Useful later

- `internal/app` holds most of the suite, and `-race` over it is one slow
  process. Build it once with `go test -race -c`, then run the names from
  `-test.list` in four parts at the same time, from the package's folder.
- `countingTty` (framescreen_test.go) is a terminal that records what is sent
  to it. tcell's `SimulationScreen` shows which cells are right, never how many
  were sent.
- `undercolor.go` counts cats as able to colour an underline. Its parser is;
  cats then drops the colour (cats N-107), so tab-group lines there are plain.

## Next

Closed: None. Declined: None.
Raised: N-179, N-180, N-181, N-182, N-183.
Deferred: None. Promoted: None. Moved: N-179 → Validate.
Updated: None.
Full list: `ai_docs/todo/next-list.md`.
