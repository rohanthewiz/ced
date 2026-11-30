# N-145 — struct-tag spelling marks through tmux

Session: `a0786e60-0e20-40ff-ab1a-457ba0bbb502`

## Ask

Pick up next-list item N-145 (Validate). run-ced's emulator recorded
colour but not the underline attribute, so the struct-tag spelling mark
had only been seen as gold ink. The item asked for three checks in tmux
and cats:

- The underline draws under a misspelled tag word.
- It reads on gruvbox-dark and super-warm, where DiagWarning is close to
  the string colour (~1.2–1.3:1), so the underline has to carry the mark.
- A right-click (Button2) on the word arrives through tmux. If it
  doesn't, the ≡ Code row is the twin.

## Decisions

- **Teach the emulator underlines, rather than grep tmux's
  `capture-pane -e`.** `capture-pane` reports what tmux holds for the
  pane. The question is whether the attribute reaches the terminal
  OUTSIDE tmux. The replayed byte stream (`-raw`, `-out`) is exactly
  what tmux sent outward, so the emulator now reads underlines from it.
- **A greppable `-underlines <path>` output.** `-text` can't show an
  attribute, and `-out` needs an eye. Each line is one underlined run,
  for example `row 6 col 61-67 "usrNmae" ul=1 fg=#fabd2f ulc=-`, with
  1-based row and column (the way SGR mouse reports count). It is always
  built from the replayed stream, never from `-snapcmd`.
- **Both tmux configs for every N-145 check.** An underline should need
  nothing in tmux.conf, and an untouched tmux forwards a right-click only
  because ced has mouse reporting on. Otherwise tmux would open its own
  pane menu.
- **A second file in the checks project (`user.go`), not an edit to
  `main.go`.** The existing checks depend on main.go's lines (the
  `fmt.ZPrintln` landing, Go to line 5, the row-12 seam drag).
- **cats stays a hand check.** checks.sh already says cats and
  Terminal.app are hand checks, and driving the user's Chrome was out of
  scope. cats' source was read instead.

## What changed

- `.claude/skills/run-ced/capture/main.go`:
  - `style` gained `ul` (SGR 4's style number: 1 single, 2 double,
    3 curly, 4 dotted, 5 dashed) and `ulc` (the SGR 58 colour).
  - `csi` keeps each `;` field's `:` sub-parameters. `sgr` takes
    `[][]int` and handles 4 / `4:n` / 21 / 24 and 58 / 59.
  - New `extColor` reads all five spellings of an extended colour for
    38 / 48 / 58: `;2;r;g;b`, `;5;n`, `:2::r:g:b`, `:2:r:g:b`, `:5:n`.
  - **Bug fixed:** a field like `4:3` or `58:2::…` used to Atoi to 0,
    which is a full SGR reset in the middle of a styled run.
  - `-out` draws underlines as CSS `text-decoration` (`ulCSS`).
  - New `-underlines` flag (`screen.underlines`).
- `.claude/skills/run-ced/capture/main_test.go` (new): six tests cover
  underline on/off, the colon "not a reset" regression, every
  extended-colour spelling, 58/59, the `-underlines` report, and the
  HTML decoration.
- `.claude/skills/run-ced/tmux/checks.sh`:
  - The project gains `user.go` (`json:"usrNmae,omitempty"`).
  - New `OPEN_USER` step, with an extra wait for the dictionary's lazy
    load.
  - Every check now passes `-underlines /out/underlines.txt`, and there
    is a new `ul` grep mode.
  - Four N-145 checks: the underline reaches the outer terminal, and the
    right-click leads with `Fix spelling of "Nmae"`. Each runs with
    tmux.conf and with tmux-default.conf.
- `.claude/skills/run-ced/SKILL.md`:
  - Documents `-underlines`.
  - `-out` and `-underlines` under tmux replay tmux's OUTWARD bytes;
    pass their paths as `/out/…`.
  - Under tmux, `-out` is limited to 256 colours.
  - The emulator caveat now lists the `:` spelling and the underline
    support.
- `ai_docs/todo/next-list.md`: N-145 gets a dated result note and stays
  in Validate.

## Findings

- **tmux 3.5a:** the underline survives with both configs. The
  right-click (SGR button 2 → tcell ButtonSecondary) arrives with both
  configs, and the editor menu's first row is `Fix spelling of "Nmae"…`.
- **The harness's tmux sends 256 colours, not truecolor.**
  `list-clients` shows the features
  `bpaste,ccolour,clipboard,cstyle,focus,title`: no RGB, and no
  `usstyle`. This is despite `COLORTERM=truecolor` in tmux's global
  environment, so tmux 3.5a does not take RGB from COLORTERM. Gold vs
  string contrast:

  | Theme | Truecolor | Through this tmux (256 colours) |
  |---|---|---|
  | gruvbox-dark | 1.22:1 (`#fabd2f` vs `#b8bb26`) | 1.27:1 (`#ffaf00` vs `#afaf00`) |
  | super-warm | 1.32:1 (`#ffcf6b` vs `#b6c25e`) | 1.66:1 (`#ffd75f` vs `#afaf5f`) |

  Super-warm's background `#2a1f1a` arrives as grey `#262626`. Users
  whose tmux lacks `terminal-features …:RGB` see that whole palette
  quantized; that is not specific to spelling.
- **cats, from source only (not run):**
  - `internal/terminal/ghostty.go` copies libghostty's `Underline` onto
    the cell.
  - `cmd/catway/web/js/18-render.js:215` paints `M_UNDERLINED` as a 1px
    `fillRect` at `cellH - 2`, in the glyph's own fill colour.
  - Spaces are skipped.
  - SGR 58 is ignored. Spelling doesn't use it.
- `"usr"` is flagged too, so the whole `usrNmae` is one underlined run.
  The right-click at column 65 lands on the `Nmae` piece.

## Verification

- `go test ./...` in `capture/`: ok.
- `go vet` and `gofmt -l` in `capture/`: clean.
- `checks.sh`: **17 passed, 0 failed** (the 13 existing checks plus the
  4 new N-145 checks).
- A direct capture (no tmux) on default, gruvbox-dark and super-warm:
  `usrNmae` is underlined in each theme's DiagWarning ink.
- Not run: `make test`. No ced source changed, only the skill's
  separate module and its scripts.

## Not done

- cats by hand: the 1px gold underline under the word, read against the
  green string on gruvbox-dark and super-warm.
- Real tmux by eye. The harness proves the bytes, not how the outer
  terminal draws them.

## Next

Closed: None. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-145 (tmux checks PASS, `checks.sh` 17/17; cats + by-eye still
by hand). Full list: `ai_docs/todo/next-list.md`.
