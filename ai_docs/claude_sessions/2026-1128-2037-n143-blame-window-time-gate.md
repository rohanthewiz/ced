# N-143 — blame window gated on time, and following the viewport

Session: `81b559f3-0dc9-48f6-ad4c-96b6543b156d`

## Ask

Pick up next-list item N-143. The two-pass blame (gitblame.go decision 5)
was triggered by LINE COUNT (`blameWindowAbove`, 5000) and asked ONE
window, around the viewport at request time. Gaps: a short file with deep
history still blamed in one slow pass (cost follows history, not length),
and scrolling past the first window while the full pass ran showed `…`
until it landed. The note's options: start the window only when the full
pass is silent for ~300ms, and re-ask a window for a viewport that moved.

## What landed

Both options.

- **Time gate** — `requestFileBlame` always starts the whole-file pass.
  A first blame (no column, or only a partial one) also opens a
  `blameWindowJob` in `App.blameWins[path]`, holding the request's buffer
  SNAPSHOT (every window of that seq must blame the same text the full
  pass does), git's line count, the asked ranges, and a timer.
  - Under `blameWindowAbove` lines the window waits `blameWindowDelay`
    (300ms, a package var). The timer posts `blameWindowDueEvent`, a
    plain PostEvent WAKE-UP: `blameWindowFollow` starts a job by
    `time.Since(job.born)`, so a dropped wake-up only defers the window
    to the next event.
  - Past `blameWindowAbove` lines the window starts at once, as before:
    long files are slow often enough that waiting only costs the wait.
  - No job when the window would cover the whole file
    (`blameWindowRange` returns ok=false): it would be the full pass
    again, plus a timer per tiny file.
- **Follow the viewport** — `blameWindowFollow` runs first in
  `blameAfterEvent` AND after every frame in `Run`, because Render is
  where a keyboard scroll (PageDown → EnsureVisible) actually moves
  `ScrollY`. It asks a new window when the visible lines aren't all in
  `job.asked`. One in flight at a time, asked ranges are never re-asked,
  and a failed (nil) window marks the job `dead`. A superseded seq, a
  landed full pass, or blame switched off drops the job (timer stopped,
  snapshot released).
- **Merge** — `fileBlame.seq` is stamped on install. A window over a
  partial of the SAME seq goes through `mergeBlameWindows`: the union of
  the answered lines, author labels reset to given names and
  re-disambiguated over the union, widths and bands re-measured. A
  newer seq's window REPLACES an older partial, so two snapshots never
  mix.
- `runBlamePass` is a named goroutine function (crash.Recover first),
  shared by the full pass and every window. `blameGitLineCount` holds the
  trailing-"" rule that `blameWindow` used to inline.
- Header decision 5 rewritten with a diagram, `blameWindowAbove`'s doc
  re-framed as the fast path, and the CLAUDE.md Git ▸ Blame bullet
  updated.

## Tests (gitblame_test.go)

- `TestBlameWindow_AroundTheViewport` replaces the old length-gate test:
  no window when it is the whole file, and a 200-line file now gets one.
- `TestRequestFileBlame_ShortFileWindowWaitsForTheDelay`,
  `…_LongFileWindowStartsAtOnce`, `…_NoJobForATinyFile`,
  `…_NoWindowOverAFullAnswer`.
- `TestBlameWindowFollow_ReasksForAMovedViewport`: one in flight, the
  merge plus union disambiguation (`Ada Ng` / `Ada Ngu.`), no re-ask for
  covered lines, dead after a failure, the job dropped on the full answer.
- `TestBlameWindowFollow_DropsASupersededJob`,
  `TestHandleGitBlame_WindowOfANewerSeqReplacesAnOlderPartial`,
  `TestMergeBlameWindows_UnionOfAnswers`.
- `TestRequestFileBlame_ShortFileWindowEndToEnd`: real git, delay
  collapsed to 0, a short file posts a partial window answer.
- `make test` (race) green.

## Not done

- No hand check on a deep-history file (duckdb gram.cpp), so whether
  300ms feels right is unmeasured. N-143 moved to Validate for that.

## Next

Closed: None. Declined: None. Raised: None. Deferred: None.
Promoted: None. Moved: N-143 → Validate. Updated: N-143.
Full list: `ai_docs/todo/next-list.md`.
