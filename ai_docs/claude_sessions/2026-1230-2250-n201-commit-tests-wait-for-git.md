# Commit tests wait for git to finish (N-201)

Session: `d70a9354-5bbf-4283-9b98-fc4e3d6d96b8`, after
`2026-1230-2230-n182-step-7-every-door-that-closes-tabs`

## Ask

Look at CI after the push of N-182's step 7. It was red (run 52901803168).

## What was found

- One test failed, `TestCommitPromptTrailer_CommitsWithAndWithoutIt`. What it checks was
  right; deleting its temporary repository failed with "directory not empty" on `.git`.
- It waited until `git log` showed the commit. Git moves HEAD first and then goes on
  writing in `.git`, so on a slow machine the repository was deleted under a git still at
  work.
- Step 7 has nothing to do with it. With git made to stay busy after a commit, the code
  from before step 7 fails the same way.

## What changed

- `pumpCommitted` (`gitcmd_test.go`) waits until ced's receipt names the commit, which is
  when the command has ended. All four places that waited on the log use it. Only
  test files changed.

## Verification

- With the slow git: the commit tests pass three times over, two of them fail in their
  old form, and the other git tests (cherry-pick, conflicts, log, panel, restore)
  pass as they are.
- The whole app package with `-race`: 3,207 pass, 2 skip.
- CI itself: the push of this doc is the first run with the fix.

## Useful later

- A slow git on demand: a folder with `hooks/post-commit` that writes files into the git
  dir for a third of a second, given to the tests as `GIT_TEMPLATE_DIR`. Every
  repository a test makes then has the hook.
- `go test -c -race` once, then the binary several times beside each other with a
  quarter of the names each (`-test.list`), runs the app package in under two minutes.
  It has to run from `internal/app`.

## Next

Closed: N-201. Declined: None. Raised: N-201 (closed here).
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
