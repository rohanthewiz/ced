# N-146 — one spell dictionary for ced and cats-todo

Session: `fdff8cc0-8124-46ea-9ebe-602b7f5f90c4`

## Ask

Pick up next-list item N-146. ced's `internal/spell` copied cats-todo's
dictionary code and data (cats-todo's package is `internal/`, so ced
could not import it), so a fix to the ranking or the word lists would
have to land twice. The item suggested a shared module
`github.com/rohanthewiz/spell`, with each editor keeping its own
tokenizer.

## Premise check, then the user's call

- The item says "raise if the two drift on a real bug", and that hadn't
  happened. `en_US.txt.gz`, `extra.txt` and `LICENSE-SCOWL.txt` were
  byte-identical in both repos, and `suggest.go` had the same logic in
  both (ced had only split the scan out as `candidates`). Neither repo
  had a spell commit since the copy on 2026-11-16.
- The real differences were deliberate. ced added a trusted tier and
  `ident.txt`, its `Load` degrades when a user file can't be read (it
  returns the dictionary and the error), and its `Add` trusts the word.
  cats-todo's `Load` refuses instead.
- I recommended leaving it parked and asked, because the move meant a
  new PUBLIC GitHub repo. The user chose **create the repo and migrate
  both editors**.

## Decisions

- **Module = dictionary only, no tokenizer.** It holds `Dictionary`,
  `Load` / `LoadWith(lists []List, userFiles...)`, `New`, `Known`,
  `Has`, `Trusted`, `Suggest`, `Candidates` (exported, `Word`/`Cost`
  exported, `prefix` private), `SuggestMax`, `Add`, and
  `AppendWord(path, header, word)`, plus the SCOWL list, `extra.txt` and
  the SCOWL licence. stdlib only, `go 1.24` (benchmarks use `b.Loop`).
- **The trusted tier lives in the module.** It costs cats-todo nothing,
  since cats-todo never calls `Trusted`. ced passes `ident.txt` as
  `List{Name: "ident.txt", Data: ident, Trusted: true}`. User files and
  `Add` are trusted for everyone.
- **One loader, two policies.** `LoadWith` returns the dictionary AND
  the joined per-file errors when a user file can't be read, and nil
  only when an embedded or caller list fails to parse. ced's wrapper
  keeps both. cats-todo's wrapper returns `nil, err`, which keeps its
  refusal exactly as it was; its caller still turns the check off with
  the same note.
- **`fileErr`**: an `*fs.PathError` passes through unchanged (it already
  names the file), and a scanner error gets `path:` in front. Wrapping
  both would have printed the path twice in cats-todo's form note.
- **Each editor's `internal/spell` embeds `*wordlist.Dictionary`**
  (import alias `wordlist`, because both packages are named `spell` and
  ced's tests have a package-level `dict`). Every shared method is
  promoted, so no app call site changed in either editor.
- **The header is the caller's**: `AppendWord(path, header, word)`.
  Each editor keeps its `dictHeader` and a two-argument `AppendWord`
  wrapper.
- No code LICENSE in the new repo, matching cats-todo (which has none);
  `LICENSE-SCOWL.txt` covers the data. Your call if you want one.

## Found on the way (fixed once, in the module)

- **The bounded edit walk gave up a row too early.** `editBuf.cost`
  stopped as soon as the current row was over the limit, but the
  transposition rule reads TWO rows back. So a row can be all over the
  limit while the row above still holds a cell a swap brings back under
  it. Example: `"abacd"` → `"'aabdc"` costs exactly 20, row 4 is all 22
  or more, and the old walk answered 21 at limit 20, so the candidate
  was dropped. My first hand example (`"ba'cd"`/`"abdc"`) was wrong.
  A brute-force search over `{a,b,c,d,'}`, up to 6 runes, found 1,956
  such pairs. The fix: stop only when
  `min(rowMin, prevMin + costTranspose) > limit` (derivation in `cost`'s
  comment); the same search then found 0. The speed is unchanged
  (~6 ms per `Suggest` before and after), and a sample of 1,355 real
  words with double-transposition typos showed no changed suggestion.
  `TestEditCost_EarlyExitSeesTwoRowsBack` pins the fix, and
  `FuzzEditCost` checks bounded against unbounded walks, symmetry and
  identity (3.5M execs clean).
- **`Has`'s comment was backwards** in both copies. It claimed the
  title-case fold keeps "aARON" from matching "Aaron", but building the
  fold from the lowercase form is exactly what makes it match. I kept
  the behaviour (no tokenizer ever hands over a mixed-case word) and
  corrected the comment and the test.
- I also drew the OSA matrix for "teh"/"the" in `cost`'s comment, after
  checking its last row (`30 20 10 8`) by hand.

## What changed

- **New repo** `~/projs/go/spell` → github.com/rohanthewiz/spell
  (public), commit `e8b7e9b`, tag `v0.1.0`: spell.go, suggest.go,
  userdict.go, the merged tests from both editors plus `Has`, `LoadWith`
  and `fileErr` tests, `BenchmarkSuggest` / `BenchmarkKnown`, a loose
  budget test, `FuzzEditCost`, `FuzzSuggest`, and a README. `extra.txt`'s
  header comment now reads as shared vocabulary.
- **ced** `31772d3`: removed `suggest.go`, `suggest_test.go` and the
  three data files. `spell.go` is now the wrapper: package doc, the
  `ident.txt` embed, `Dictionary{*wordlist.Dictionary}`, the degrading
  `Load`, and `New`. `userdict.go` is now `dictHeader` plus the
  `AppendWord` wrapper. `ident.go` uses `Trusted` / `Has` / `Candidates`
  / `wordlist.SuggestMax` / `wordlist.Candidate`. The tests were trimmed
  to ced's share (ident.txt trusted through the degrade path, ced's
  header, `Add` making a compound pass). go.mod requires
  `github.com/rohanthewiz/spell v0.1.0`. CLAUDE.md now has the
  architecture-map line and a struct-tag spelling rule: a word-list or
  ranking fix lands in the module, gets tagged, then `go get` in both
  editors.
- **cats-todo** `347857d` (pushed): removed `suggest.go`,
  `suggest_test.go` and the data files. `spell.go` keeps `Check`, its
  tokenizer and `Span`, and gains the embed wrapper plus the refusing
  `Load`. `userdict.go` is now the header plus the wrapper, with a new
  `userdict_test.go`. `TestLoadUserFiles` now pins the refusal
  (`d == nil`). A spellpanel.go comment and the dev skill's file table
  were updated. The go.mod require sits in the main block with a bump
  note, like the cats pin.

## Verification

- Module: `go vet`, `go test -race` pass. Fuzzers ran clean:
  `FuzzEditCost` 45 s / 3.5M execs, `FuzzSuggest` 30 s / 6.7M execs.
- Before publishing, both editors' spell packages were tested against
  the local module through a scratchpad `go.work` (`GOWORK=`). After the
  tag, both fetched `v0.1.0` through the normal proxy with no workspace,
  which is the path the cats plugin's from-source build takes.
- ced `make test` (race): all 29 packages ok. cats-todo
  `go test -race ./...`: ok (173 s).

## Not done

- No ced release; nothing user-visible changed.
- No hand check in the running editors. Behaviour is pinned by both
  suites, and app code didn't change.

## Next

Closed: N-146. Declined: None. Raised: None. Deferred: None.
Promoted: None. Moved: None. Updated: None.
Full list: `ai_docs/todo/next-list.md`.
