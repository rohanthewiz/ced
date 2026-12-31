# Tags that centre a logo, and typing while a photo loads over ssh

Session: `d669c6af-ec3f-43f8-81da-6493b2a76e84`. Previous:
`2026-1231-1207-n206-img-tags`

## Ask

`/work-next-list`, no arguments. Two items could be done without the user: N-207 in Open,
and the ssh check of N-183 in Validate. The check found a defect, N-209, fixed here too.

## What changed

| | Before | Now | Commit |
|---|---|---|---|
| N-207 | `<p align="center">` around a README's logo was shown as written | A pair that only aligns is left out (`markdowncenter.go`) | `2685f4a` |
| N-209 | Over a slow ssh, keys typed while a photo loads showed up to 15 s late | At most 0.45 s (`pictureflow.go`) | `20b46dc` |
| CI | Red after N-207: two time budgets too tight for its machines | Budgets that fit, and two slow spots in `markdowncenter.go` gone | `38fd564` |

## Decisions

- **The tags are cut out of the lines, before the walk.** The two may be on one line or
  have half the document between them, with any markdown in it. A block kind of its own
  would have had to know about all of that. No line comes or goes, so rows still name
  their source lines.
- **Strict about which tags.** A whole pair, at the start and the end of its lines, with
  nothing but `align`, a `text-align` style or an `id`, which stays as an anchor. A bare
  `<div>` or one with a class is shown as before.
- **Left out, not acted on.** What they centre is at the left, like the rest of the page.
- **A picture goes as fast as it arrives.** Behind each piece goes `CSI 5n`, which every
  terminal answers, and how long the answers take sets how much may be under way. A smaller
  picture would only have shortened the wait, and cost sharpness on fast lines too.
- **Not through tmux.** It answers that question itself, at once. The terminal's own answer,
  asked for past tmux, would come back to tmux as keys. So N-210 is open.

## Verification

- N-207: the 66 READMEs in the Go module cache with such tags, drawn before and after. 235
  rows showed one, now none does, and the other 139,684 words are the same in the same
  order. Seen in the real binary. Both markdown fuzz targets ran clean for 40 s.
- N-209, over a real ssh in a container, longest wait for a key:

  | Line, there and back | Before | Now | The photo itself |
  |---|---|---|---|
  | 1 Mbit/s, 200 ms | 15.1 s | 0.45 s | 15 s, now 16 s |
  | 10 Mbit/s, 60 ms | 1.2 s | 0.3 s | 1.5 s, now 1.7 s |
  | 5 Mbit/s, 300 ms | 2.7 s | 0.3 s | 3 s, now 4.6 s |
  | no limit | 0.02 s | 0.03 s | the same |

- Quitting in the middle of an upload leaves nothing for the shell. With the wait at exit
  taken out, the same check finds up to 33 stray answers there.
- All 3,283 app tests and the other packages pass with `-race`.
- Not checked: Ghostty, kitty, the rebuilt Cats.app (N-183 keeps those).

## Useful later

- The slow line: the harness image plus `openssh-server` and `iproute2`, `--cap-add
  NET_ADMIN`, `lo` at MTU 1500. Give each DIRECTION its own `netem` (a `prio` qdisc with
  filters on port 22). With one for both, answers queue behind the data and everything
  that waits for them looks a third slower than it is.
- `timeout cmd` can't read the terminal; `timeout --foreground` can. A check for left-over
  input passed whatever ced did until then.
- `go build -overlay` and `go test -overlay` try a version with one thing taken out, to see
  whether a test notices, without touching the tree.
- `internal/app`'s tests in five processes, each with its own `-test.run` list from one
  `go test -race -c`, take 55 s where the package alone takes 111 s.
- CI's machines need about five times as long as this Mac with `-race`, some days eight.

## Next

Closed: N-207, N-209. Declined: None. Raised: N-208, N-209, N-210.
Deferred: None. Promoted: None. Moved: None.
Updated: N-183. Full list: `ai_docs/todo/next-list.md`.
