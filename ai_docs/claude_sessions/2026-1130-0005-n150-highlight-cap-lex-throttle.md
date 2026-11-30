# N-150 — highlight cap raised to 2MB, with a lex throttle

Session: `26d8426c-0c4d-438c-920f-c7fe2b9913e7`

## Ask

Pick up next-list item N-150. `MaxHighlightBytes` (512KB) predated the
two fixes that made it necessary: the off-loop lex (N-128) and the
one-byte-a-rune grid (N-129). It had been measured on 2026-11-18 at
~0.85 ms and ~350KB of garbage per KB of file, paid on every re-lex. The
item left the decision to the user: keep 512KB, or raise it together
with a slower re-lex for big files so the churn stays bounded.

## Decisions

- **Asked the user, since the item reserved the call.** The options
  were 2MB + throttle (recommended), 4MB + throttle, or keep 512KB. The
  user picked **2MB + throttle**.
- **Throttle, not a size-scaled settle window.** A longer debounce only
  covers deferred (patched) edits. An undo burst on a big file
  invalidates, so each re-lex is due at once, and with one lex in flight
  they would run back to back at 100% of a core. The throttle holds the
  next lex START back until `lexBackoff` × (last lex's cost) after the
  last one LANDED. That caps the lexing goroutine at 1/(1+3), a quarter
  of one core, from either source.
- **Self-scaling from the measured cost.** There is no size table: a
  slow or loaded machine waits longer, a fast one shorter. Files that
  lex in ~50 ms (64KB) are held ~150 ms, about the settle window they
  already waited. Files of 32KB and under are lexed inline in Render and
  never held.
- **Timed in the goroutine, around `HighlightClasses` alone**, and
  handed to `AdoptClasses(rev, grid, took)`. Timing from Begin to Adopt
  would include event-queue latency and hold lexes back for a busy loop
  rather than a big file. Taking it as a parameter also makes the editor
  tests deterministic (they pass the cost in).
- **Stale answers start a hold too.** The throttle limits CPU spent, and
  a discarded lex spent it.
- **No new timer.** `SyntaxSettleWait` returns the later of the settle
  window and the hold, so the settle timer the app already arms comes
  back for it. Re-arming at the remaining hold on each event doesn't
  push it back: that clock runs from the last landing.
- **Peak memory checked before committing to 2MB:** ~10MB live heap
  during a 512KB lex, ~29MB at 2MB (a throwaway test, deleted). The
  ~715MB a 2MB lex allocates is churn, not footprint.

## What changed

- `internal/editor/syntax.go`:
  - `MaxHighlightBytes` = 2MB, its comment rewritten with the measured
    table.
  - New `lexBackoff` (3) and `lexHold`.
  - `BeginAsyncLex` refuses while held.
  - `AdoptClasses` takes `took` and records `lexCost` / `lexLanded`.
  - `SyntaxSettleWait` returns `max(settle, hold)`, the hold ignored
    for inline-size buffers.
  - The header got an N-150 paragraph.
- `internal/editor/tab.go`: `lexCost` / `lexLanded` fields; the
  `SyntaxOff` comment updated.
- `internal/app/syntax.go`: the goroutine times the lex, and
  `syntaxLexedEvent.took` carries it to `AdoptClasses`. Header and
  comments updated.
- `CLAUDE.md`: the Deferred syntax rule now gives the 2MB cap and the
  throttle contract ("raise the cap only with the throttle in place").
- Tests:
  - Editor: `TestLexThrottle_HoldsTheNextOffLoopLexBack` (hold, report,
    expiry, stale answer), `TestLexThrottle_SettleAndHoldTheLaterWins`,
    `TestLexThrottle_InlineBufferIsNeverHeld` and
    `TestSyntaxOff_MegabyteFileHighlights`. The existing async test
    passes a zero cost.
  - App: `TestSyntaxLexAsync_ThrottleHoldIsWokenFor`. A hold starts no
    lex and arms the timer, and the colours land when it fires.

## Verification

- `make test` (race): all packages ok. `gofmt -l internal/` is clean.
- Real binary (run-ced, scratch project):
  - 1MB Go file, 150ms after opening: plain text (3 inks on a code
    line). The lex hasn't landed yet.
  - The same file after 3 s: syntax hues (7 inks).
  - 3MB file: stays plain.
  - The status-bar suffix wasn't readable in the capture: the open flash
    and a host status occupied the bar.
  - A 120×20 window got "Window too small"; the default 150×44 works.

## Not done

- No timing of the throttle in real use on a 2MB file (is ~7 s between
  re-lexes acceptable while editing?). It is a hand check if it ever
  bothers anyone. Not raised as an item.
- No release.

## Next

Closed: N-150. Declined: None. Raised: None. Deferred: None.
Promoted: None. Moved: None. Updated: None.
Full list: `ai_docs/todo/next-list.md`.
