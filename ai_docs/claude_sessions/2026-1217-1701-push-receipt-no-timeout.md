# Push receipt no longer times out: it stays until a key or click

Session: `73645a0e-b489-4bd2-aac9-0c844b0f9960`

## Ask

"After a commit popup comes the push popup then the confirmation of the
push. Don't timeout the push confirmation automatically, rather allow me
to copy the link to create a PR."

The flow: commit receipt → `[ Push main… ]` → push dialog → the "Pushed"
receipt (git's output, plus `[ Open link ]` / `[ Copy link ]` when the
remote printed a PR link). That last panel closed itself after
`pushReceiptFor` (45s), which raced the user's reach for the link.

## Fix

- **`receiptContent.window` → `receiptContent.sticky`**
  (gitcommitreceipt.go). Sticky means no unattended window at all. It
  lives on the CONTENT, so a commit receipt replacing a push receipt can't
  inherit it (same reason `pushBranch` and `link` live there).
- **`armCommitReceiptExpiry`** still bumps `seq` for a sticky receipt, so
  any tick pending for the receipt it replaced goes stale. It then returns
  without scheduling a timer, which keeps the "no standing timers while
  idle" rule.
- **`handleCommitReceiptExpire`** refuses a sticky receipt as a backstop,
  so time never closes a push receipt even if a future arm path forgets
  the flag.
- **`commitReceiptWindow`** lost its `window > 0` branch. It is now only
  the commit rule: 7s, or 20s when the receipt offers the push button.
- **gitpushreceipt.go**: `openPushReceipt` sets `sticky: true`, for every
  push receipt (link or not, and the ≡ Git "Show last push output"
  reopen). `pushReceiptFor` and the now-unused `time` import are removed.
  The file header explains why the timer went.
- Unchanged: any key or click still closes the panel. The key is not
  consumed (the passive-panel rule). A click on `[ Copy link ]` copies,
  then closes. The pointer-hold bookkeeping still runs on a sticky
  receipt and is harmless (its re-arm schedules nothing).

## Tests

- `TestPushReceipt_OwnFortyFiveSecondWindow` became
  `TestPushReceipt_NeverExpires`. It fires an expiry for EVERY seq up to
  the current one and checks the panel survives: with and without a link,
  after hovering in and out, and on the ≡ reopen. A commit receipt shown
  after a push is checked to be not sticky, to get the 7s/20s window, and
  to close on its own tick.
- New `TestPushReceipt_KeyStillDismisses`: a key closes the sticky receipt
  and is still typed into the buffer.
- `TestPushReceipt_LinkButtons` and
  `TestCommitReceipt_PushOfferGetsTheLongerWindow` now assert `sticky`
  instead of the 45s window.
- `TestCommitReceipt_ReplacementIsNotHeld` replaces the held receipt with a
  second COMMIT receipt. A push receipt has no window, so it couldn't show
  that the replacement starts with a live timer.
- `go test ./... -race` passes in full.

## Docs

- CLAUDE.md, the Git commit-receipt paragraph: the push receipt has NO
  window (`receiptContent.sticky`).
- README ≡ Git `Push…` row: the output stays until your next key or click,
  with the link buttons when the remote printed a link.
- next-list N-078 (the hand check of a real first push): "stays ~20s /
  while hovered" → "stays until a key or click".

## Not done

- No hand check against a real GitHub push. That is N-078.
- `[ Copy link ]` is still click-only. N-077 (≡ Git "Copy last push link")
  is the keyboard door if that ever proves clumsy. I mentioned it to the
  user; they didn't ask for it.

## Next

Closed: None. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-078. Full list: `ai_docs/todo/next-list.md`.
