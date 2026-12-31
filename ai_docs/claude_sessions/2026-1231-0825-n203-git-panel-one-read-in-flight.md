# One diff read at a time in the git panel (N-203)

Session: `e60f3cf3-c611-4f92-921d-df137be60993`, after
`2026-1231-0001-git-panel-keyboard-focus`

## Ask

N-203 from the next list: an arrow held down in the git panel starts a `git diff` pair for
every file it passes.

## What was found

Down held for 120 repeats at 30 a second, over 400 changed files in a repository of
60,000. The git processes were counted by sampling every 5ms, so the totals are close and
not exact. "Slow" is a git that sleeps 150ms before each command, standing in for a bigger
repository.

| | Before | After |
|---|---|---|
| Normal git: most at once | 1 | 1 |
| Slow git: most at once | 10 | 1 |
| Slow git: commands seen | 240 | 121 |
| Slow git: last diff after release | 315ms | 309ms |

So the size of the repository alone didn't cause a pile; a slow git does.

## What changed

- `gitpaneldiff.go` decides when the panel asks git; `loadGitPanelDiff` still decides
  what. One read is in flight (`gitPanel.read`). Whatever is asked meanwhile sets `again`,
  and the next read is for the highlight as it is when the first one lands.
- `gitReadOutputCtx` (`gitexec.go`) is a read that can be ended early. Its context descends
  from the one `App.Close` cancels.
- `landGitPanelDiff` is where the event arrives now; `handleGitPanelDiff` is unchanged.
- CLAUDE.md has the rule (Git) and the file (architecture map).

## Decisions

- **A read left behind is cancelled**, which the item didn't ask for. Waiting for it would
  put a small file's diff behind the slow one just left, and that wasn't so before.
- **The next read waits for the cancelled one to land.** Starting at once would leave only
  the kills to bound how many run.
- **A refresh of the same file cancels nothing.** Otherwise a diff slower than the 10s tick
  would never be shown.
- **A cancelled read's answer is dropped even when the highlight is back on its file.** A
  git cut short reads as "no changes".
- **A read out for 30s is taken for lost**, the rule `gitsnapshot.go` has.

## Verification

- 8 new tests, 7 in `gitpaneldiff_test.go` and 1 in `gitexec_test.go`. All packages pass
  with `-race`; the app package ran as five shards of one test binary beside the others,
  57 seconds in all.
- The measurement drove the app's event loop with real git, in a test that was not kept.
- Not tried: the real binary by hand.

## Next

Closed: N-203. Declined: None. Raised: N-204.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
