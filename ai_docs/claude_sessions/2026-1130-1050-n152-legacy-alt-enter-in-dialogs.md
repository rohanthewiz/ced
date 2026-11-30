# N-152 — legacy Alt+Enter dropped in dialogs

Session: `b3057309-88c4-49f4-a891-848c670c48c2`

## Ask

Pick up next-list item N-152. On tmux and legacy terminals, Alt+Enter
arrives as ESC CR, which tcell reports as the rune 'm' with
ModAlt|ModCtrl. handleKey's `foldAltEnter` runs only AFTER the modal
dispatch, so a prompt's `textField` typed an "m" (probed earlier: the Go
to line prompt held "m"). The find bar has folded for itself since N-095.
The fold can't simply be hoisted: inside tmux a quick "Esc, Enter" is
the same bytes, and Enter would submit the dialog's default. The item
left the choice open: swallow it, or read it as Esc. Then one test per
spelling.

## Decisions

- **Swallow: consume the key, do nothing.** The bytes mean one of two
  things that point opposite ways:
  - A deliberate Alt+Enter. A CSI-u terminal reads that as Enter, which
    submits.
  - A fast "Esc, Enter". tmux holds a lone ESC for its escape-time and
    forwards the pair as M-Enter, so this one means cancel.

  Folding to Enter guesses submit. The ✕ quit confirm opens on Yes, so
  a tmux "Esc, Enter" would quit the editor; confirmed by temporarily
  switching the drop to a fold, after which the test quit. Reading the
  key as Esc guesses cancel. A deliberate Alt+Enter would then lose a
  half-typed commit message, and send the live find prompt BACK where a
  user trained by the find bar's Alt+Enter ("stay") meant the opposite.
  Doing nothing loses nothing, and the next key settles it. No flash
  either: the dialog is visibly still up, and the flash would mostly fire
  for the accidental case.
- **The drop also covers the two other pre-fold surfaces**: the pinned
  Find-all list's filter and replace boxes, and the git log filter. Both
  sit ahead of the fold in handleKey and had the same "m" bug, checked by
  running the new test without the fix. Folded, the pinned replace box's
  Enter would have opened the replace-all confirm.
- **The drop sits in handleKey's dispatch branches, not inside
  `textField`.** A field-level fix would stop the typing but not a modal
  that reads 'm' some other way, such as a picker's query or a letter
  hotkey. Dropping at dispatch covers everything the modal slot can hold.
- **CSI-u Alt+Enter (KeyEnter+ModAlt) still goes through.** It can't be
  a folded "Esc, Enter", so prompts keep reading it as Enter (submit),
  as before. That test pins the asymmetry.
- **One predicate.** `isLegacyAltEnter` is what `foldAltEnter` now
  calls, so "which bytes are Alt+Enter" can't drift between the fold and
  the drop.

## What changed

- `internal/app/altchords.go`:
  - New `isLegacyAltEnter`.
  - `foldAltEnter` uses it, and its doc comment now weighs fold vs Esc
    vs drop.
  - The header notes the drop.
- `internal/app/app.go`: in handleKey, the modal, pinned-Find-all-field
  and git-log-filter branches skip their handler for the legacy
  spelling. The fold comment points at the drop.
- `internal/app/app_test.go`:
  - `TestHandleKey_LegacyAltEnterInAPromptIsDropped`: Go to line, both
    'm' and 'j'. Nothing typed, nothing submitted, and a plain Enter
    still answers.
  - `TestHandleKey_LegacyAltEnterNeverSubmitsADialogDefault`: the ✕
    confirm on Yes doesn't quit. It passes on the old code too, but
    guards the decision: it fails if the fold is hoisted.
  - `TestHandleKey_CSIuAltEnterInAPromptStillSubmits`.
  - `TestHandleKey_LegacyAltEnterInPinnedFieldsIsDropped`: the pinned
    filter and replace boxes, and the git log filter.
- `internal/app/altchords_test.go`:
  `TestIsLegacyAltEnter_OnlyEscCRAndEscLF`.
- `.claude/skills/run-ced/tmux/checks.sh`: three N-152 checks. The Go to
  line prompt (Esc j, "5", then `{esc}{enter}` in one write) lacks "5m"
  and is still up, and the ✕ confirm is still asking after the same
  chord.
- `README.md`, "Alt chords inside dialogs": a paragraph saying
  Alt+Enter does nothing in a dialog inside tmux (or another terminal
  without the kitty protocol), and why. The find bar is the exception.
- `CLAUDE.md`: the find-surfaces rule now says the other pre-fold
  surfaces DROP the legacy spelling, and why.

## Verification

- Without the `app.go` change, the prompt test failed (`"9m"`) and so
  did the pinned-fields test (`"countm"`, `"m"` in the replace box, `"m"`
  in the git log filter).
- `make test` (race): all packages pass.
- `checks.sh` in tmux-in-docker: 13/13 pass. The captured screens show
  the Go to line prompt holding " 5" and "Close the editor?
  [ No ] [ Yes ]" still up.

## Not done

- No flash on the dropped key (see Decisions). Revisit only if someone
  is confused by a dead Alt+Enter.
- Not checked: tmux with `extended-keys` on. If tmux ever sent M-Enter
  as CSI-u, a fast "Esc, Enter" would arrive as the unambiguous
  KeyEnter+ModAlt and submit. tmux's legacy encoding of M-Enter is
  `\x1b\r`, and the default config used by checks.sh behaves as
  expected. Not raised as an item.
- No release.

## Next

Closed: N-152. Declined: None. Raised: None. Deferred: None.
Promoted: None. Moved: None. Updated: None.
Full list: `ai_docs/todo/next-list.md`.
