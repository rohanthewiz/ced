# N-193: the data race in a cats run test

Session: `22ae4fc7-52a0-4fde-b4ad-fd44de40b06f`

## Ask

N-193 from the next list: a rare data race in a cats run test turns CI red.

## What changed

1. **`catsRun` reads `catsRunScrollGuard` before it starts its goroutine**
   (`internal/app/catsrun.go`) and sleeps on that copy. The goroutine outlives the
   call, and in the tests often the test too, so its read of the variable raced
   with `noRunGuard`'s cleanup writing it back. ced itself never changes the
   variable: nothing was wrong for users.
2. **`TestCatsRunTakesItsGuardAtLaunch`** (`catsrun_test.go`). It holds the control
   spy's mutex while it launches the run and changes the variable, so the goroutine
   is parked at `pane.split`, before its sleep. A run that reads the variable late
   sleeps for an hour and never types.

## Decisions

- **The test pins what rules the race out, not the race.** At 1 run in 800, many
  clean runs prove little; a late read now fails every time, with or without the
  race detector.
- **No wait for the goroutine at the end of each test.** The copy is enough, and it
  is one line.

## Verification

- Before the fix the new test failed 3 times out of 3, one of them with the race
  itself reported.
- After it: all `TestCatsRun*` 100 times, and the test that turned CI red 1,500
  times, clean with `-race`. `make test` passes. All on macOS; the Linux run is the
  one this push starts.

## Useful later

- `ctlSpy.serve` answers under `s.mu`, so a test that holds the mutex stops an app
  goroutine at its next control call. That makes an order of events certain where a
  sleep would only make it likely.

## Next

Closed: N-193. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
