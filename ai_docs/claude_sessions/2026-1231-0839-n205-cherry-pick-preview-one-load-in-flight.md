# One load at a time in the cherry-pick preview (N-205)

Session: `e60f3cf3-c611-4f92-921d-df137be60993`, continued after
`2026-1231-0832-n204-git-log-one-read-in-flight`

## Ask

Fix the held arrow in the cherry-pick dialog's diff preview as well, after the git panel
(N-203) and the git log (N-204).

## What was found

Down held for 120 repeats at 30 a second with the preview showing. The `git show` processes
were counted by sampling every 5ms, so the totals are close and not exact.

| | Before | Cancel at once | Cancel after 100ms |
|---|---|---|---|
| Slowed git (150ms a command): most at once | 6 | 1 | 1 |
| Slowed git: loads started | 120 | 120 | 42 |
| Slowed git: last diff after release | 144ms | 147ms | 218ms |
| Commits of 1,500 files: loads started | 120 | 120 | 102 |
| Commits of 1,500 files: in the cache at the end | 56 | 1 | 38 |
| Commits of 1,500 files: last diff after release | 8ms | 8ms | 24ms |

ced's own history and the big commits never had more than one load at once. The cache is
dropped whole at 64 diffs, so 56 and 38 are what came after the drop.

## What changed

- `ensureDiff` (`cherrypickdiff.go`) goes through the slot in `paneread.go`, which replaces
  the `pending` set. The pane's draw asks for what is missing, so a landing starts nothing.
- `paneRead.grace`: how long a read may run, from its start, once it has been left. Zero in
  the other two panes, which cancel at once as before.
- The event says whether git was cut short (`cut`), and only such an answer is dropped.
- CLAUDE.md: the rule for detail panes covers all three.

## Decisions

- **A grace of 100ms instead of cancelling at once**, which was built first and measured.
  Big commits load in about the time of a key repeat, and all but the last were cut off
  just short of the cache.
- **The price is taken**: with a slow git the last diff comes up to about 100ms later, and
  a commit passed on the way is loaded again on the way back.
- **A commit that is cached cancels nothing.** Nobody waits for the load under way then.

## Verification

- 5 new tests, 4 in `cherrypickdiff_test.go` and 1 in `paneread_test.go`. All packages pass
  with `-race`, in five shards beside the other packages, 61 seconds in all.
- In the real binary, on a branch of 130 big commits: 50 Downs in the dialog end on the
  right commit, with its own diff in the preview.
- The Linux CI run for N-204 passed.

## Next

Closed: N-205. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
