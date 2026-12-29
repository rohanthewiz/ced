# A double Esc in one write, and the checks nobody had run by hand

Session: `ced6423b-44c4-42cf-80ee-f6dae3d9463b` (second part; the first is
`2026-1229-1640-n169-n180-n181-copy-dates-underlines-focus-mode`)

## Ask

`/work-next-list`, continued: the Validate items whose check can be run here,
in real tmux and in a real cats.

## What changed

**N-186, Esc Esc in one write** (`4959998`, `esctty.go`). Found by the first
N-179 check, which opens the ≡ menu through tmux and saw nothing happen. tmux
writes a quick double tap as `ESC ESC` at once while it waits out its
`escape-time`. tcell's parser takes the second byte as "Alt, key to come" and
starts no timer, so both presses were lost and the next key became a leader:
Esc, Esc, `q` could quit. A layer between the terminal and tcell passes the
pair on as `CSI 27;3u`, Alt+Esc, which `handleKey` already took as the double
tap. tcell 2.13.10 has the same parser.

**N-187, words in the ink of frames** (`c2efb82`). A commit's author and dates,
the chat's copy buttons and attachment `×`, Problems chips that are off,
*Review all ▶* and Cherry-pick's idle button wore `Theme.Subtle`, about 1.3:1
off the background. Seen in a screenshot taken for something else. `offInk`
(theme.go) is what a control that is off wears now.

**CI** (`c3dd605`, N-137). Pushes to `main` start it since the owner enabled
workflows for the fork. The macOS job got a runner for the first time and
passed, in 4m49s.

**Checks** (`4959998`, `2f6b809`). `checks.sh` has 50 more, `redraw.sh` is new,
and the next check starts as soon as one is done (8 at a time).

## Verification

- Whole suite with `-race` before each code commit. Last: 3,097 app tests pass,
  2 skip, 35 other packages pass.
- tmux harness: every check passed on its last run, in several `ONLY=` runs and
  not in one go.
- cats: a scratch instance (never the live one) with headless Chrome. Real
  mouse and keys, by cell; the text read back with `catctl capture`.
- By screenshot in cats: tab groups, the wave, the dots and the bar cursor on
  two dark and two light themes; the host theme on cats-green and Tokyo Night.
- N-071's way round an older cats, and how the diff toolbar sheds on a narrow
  header, are checked by unit tests only.

## Useful later

- A test that hands `handleKey` a finished event says nothing about whether
  the terminal's bytes ever become that event. `esctty_test.go` goes through
  `tcell.NewInputProcessor`.
- Driving ced in the scratch cats: start it with `--hook-socket <dir>/k.sock`,
  or panes get no `CATS_PANE_ID` and ced thinks it is in a plain terminal. cats
  keeps 6 px free around a pane, so a cell's position is not width ÷ columns.
  Chords go by key code (`KeyS`). Focus reports follow the browser's own focus:
  click a pane, don't use `catctl focus`. Stand in for `window.catsClipWrite`,
  so that no copy leaves the page.
- `catctl send` pastes. For keys use `catctl type` or `keys`.
- A "lacks" check passes when its script did nothing. Prefer text that must
  appear.
- In the compare and git panels a press on the new side edits. Only the old
  side is dragged over to copy.

## Next

Closed: N-038, N-065, N-071, N-079, N-082, N-084, N-086, N-090, N-094, N-137,
N-141, N-145, N-154, N-160, N-165, N-168, N-186, N-187. Declined: None.
Raised: N-186, N-187. Deferred: None. Promoted: None. Moved: None.
Updated: N-040, N-073, N-179, N-180. Full list: `ai_docs/todo/next-list.md`.
