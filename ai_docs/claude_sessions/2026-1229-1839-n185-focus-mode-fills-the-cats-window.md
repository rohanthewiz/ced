# Focus mode fills the cats window

Session: `d017656e-5532-411f-b85d-11264e1355d1`

## Ask

"Do N-185": focus mode asks cats for the whole window. The item said cats N-108
wasn't built; it had landed minutes before, as `pane.fill` (cats `600d1f9`).

## What changed

Inside cats, focus mode now also puts away cats' sidebar, tab bar and pane
header. `internal/app/catsfill.go` holds ced's side, `Client.PaneFill`
(`internal/cats/client.go`) the call.

| | ced asks cats | the window |
|---|---|---|
| focus mode entered | `pane.fill` on | this pane, edge to edge |
| left, or layout reset | `pane.fill` off | as it was |
| ced exits (quit, SIGTERM, panic) | `pane.fill` off, waited for | as it was, for the shell |
| focus goes to another pane | nothing | cats gives it back by itself |

README (Focus mode) and CLAUDE.md say so too.

## Decisions

- **Nothing hangs on the answer.** An older cats, a refusal or a dead socket
  leaves focus mode as it is in any other terminal, and nothing is said.
- **ced doesn't ask again when the focus returns.** cats sends no event when a
  fill ends, and ced can't tell "I looked at the agent" from "I wanted my
  sidebar". ced stays in focus mode; cats' ⌘⇧⏎ fills the window again.
- **Only what was asked for is given back** (`catsState.filled`), so quitting a
  ced that was never in focus mode leaves a pane filled by hand alone. One that
  was filled by hand *before* focus mode is un-filled on leaving: the answer
  doesn't say it was filled already.
- **Requests go out one behind the other** (`fillDone`). Each is a connection
  on its own goroutine, and a quick there-and-back could arrive as off, on.
- **An exit waits**, up to `catsFillCloseWait` (500ms), since a goroutine still
  dialing would end with the process.
- **The pane is always named.** Without one cats fills the window used last with
  whatever is in it, so a ced that doesn't know its own pane doesn't ask.
- **`on` has no `omitempty`**: a request without it is a toggle.

## Verification

- `catsfill_test.go`: five mutations, each caught (order, wait, crash path,
  layout reset, unknown pane).
- Whole suite with `-race`: 3,105 app tests pass, 2 skip, the other packages
  pass, 1 fails: `TestRequestOpenTabDiffs_SkipsWhenFileAndIndexUnchanged`, which
  gives git 500ms, at a load of about 80. It passes 15 of 15 alone (N-191).
- A scratch cats with headless Chrome, 22 checks: in and out, quit, SIGTERM, a
  split, coming back, cats' chord, six quick round trips. Five more against a
  catway from before `pane.fill`.
- CI on `810b67f`: the Linux job passes. The macOS job was still waiting for a
  runner when this was written.
- Not checked: Cats.app and desktop Chrome, which need a rebuilt catway (cats
  N-108 has that check). The panic path has a unit test only.

## Useful later

- `scratch-cats.sh up <dir> <port> --hook-socket <dir>/k.sock` (cats'
  `.claude/skills/cats/scripts`) is the whole setup. Unset `CATS_ENV`,
  `CATS_PANE_ID`, `CATS_SOCKET_PATH` and `CATS_CONTROL_SOCKET` first when the
  session itself runs in a cats pane.
- With several browser windows at once, name the pane in every `catctl` call:
  `split` without one splits the pane of the window used last.
- `catctl -params '{"pane":N,"scope":0}' capture` reads the screen alone.
- A driver that throws leaves its headless Chromes running, and they hold the
  profile folders the next run wants.
- `go test -overlay x.json` runs a mutation without touching the working tree.

## Next

Closed: N-185. Declined: None. Raised: N-191 (in Validate).
Deferred: None. Promoted: None. Moved: None. Updated: None.
Full list: `ai_docs/todo/next-list.md`.
