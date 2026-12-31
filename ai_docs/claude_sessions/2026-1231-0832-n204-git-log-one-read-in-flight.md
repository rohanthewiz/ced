# One read at a time in the git log too (N-204)

Session: `e60f3cf3-c611-4f92-921d-df137be60993`, continued after
`2026-1231-0825-n203-git-panel-one-read-in-flight`

## Ask

Fix the held arrow in the git log as well, as N-203 did for the git panel.

## What was found

Down held for 120 repeats at 30 a second in the log's filter box, counting the `git show`
processes alive by sampling every 5ms.

| Most at once | Before | After |
|---|---|---|
| ced's own history | 1 | 1 |
| Commits that each change 1,500 files | 3 | 1 |
| Git slowed by 150ms a command | 6 | 1 |

The last commit appears as soon after the release as it did (8ms and 155ms in the last two
rows). Unlike in the git panel, a git at normal speed was enough for a pile here.

## What changed

- `paneread.go` holds the rules N-203 put in `gitpaneldiff.go`: a pane's one slot
  (`paneReads`) and the read in it (`paneRead`). `gitpaneldiff.go` is the git panel's use
  of it, and behaves as before.
- `requestGitLogDetail` asks through the log's own slot, and the event arrives at
  `landGitLogDetail`. `handleGitLogShow` is unchanged.
- CLAUDE.md: one rule for both panes, and the new file in the map.

## Decisions

- **One type for both panes**, since a second copy of the cancelling and the lost-answer
  rule would have to be kept in step.
- **The same commit asked for again owes nothing.** The tick does that until the pane shows
  it. A commit doesn't change, so the read under way is the answer. A file can change, so
  the git panel still reads once more.
- **The cherry-pick preview was left alone** (N-205). It keeps what it has read, so
  cancelling there has a price.

## Verification

- 8 new tests, 4 in `paneread_test.go` and 4 in `gitlog_test.go`. All packages pass with
  `-race`, in five shards beside the other packages, 54 seconds in all.
- In the real binary, on a repository of 140 big commits: 50 Downs in the log and 40 in the
  git panel each end on the right row, with its own details beside it. That was still open
  for N-203.
- The Linux CI run for N-203 passed.

## Next

Closed: N-204. Declined: None. Raised: N-205.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
