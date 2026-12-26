# Preview footnotes, HTML links and alerts; two gaps in a book's order

Session: `5da94d42-0b65-42d9-83ce-8b3eaea9009d`

## Ask

`/work-next-list`, third and last batch: N-161, N-167, N-166.

## What changed

1. **N-161** (`071a7b3`): in the markdown preview, footnotes are a pair of
   links, `fast[1]` to the note and the note's `[1]` back
   (`editor/markdownfootnote.go`). `<a href="x.md">text</a>` is a link.
2. **N-167** (`a4766be`): `> [!NOTE]`, `TIP`, `IMPORTANT`, `WARNING` and
   `CAUTION` are drawn as the box `!!! note` draws (`mdAlert`). The item was
   out of date on front matter, which was drawn already.
3. **N-166** (`accbe8d`): a contents entry may be `[Title](<a b.md>)`, and an
   `mkdocs.yml` created or deleted while a book is open reorders it.

## Decisions

- **A note is drawn where it is written**, not collected at the end as
  GitHub does. Rows name their source lines in order, and scrolling and
  "edit this passage" rest on that.
- **A mark shows the author's label**, `[bench]`, not a running number.
- **Footnotes add no new machinery.** Both marks are `#fragment` links, and
  definitions share the reference links' table under `^label`, which no link
  label can be. Clicking, Tab, hover labels and Go back came free.
- **Strict, like the other blocks.** A mark with no note, an `<a href>` with
  no end or no text, and `> [!NOTE] Title` all stay as written.
- **`CAUTION` is red**, GitHub's scale. MkDocs' `caution` stays amber.
- **The book package says what to watch** (`Book.OrderFiles`), from the same
  `navFiles` the loader walks, so the watcher can't drift from the loader. A
  `SUMMARY.md` edited in place is noticed as well. Subfolders are not
  watched, as before.
- **Mermaid was not started.** It is a project, and the owner's call. The
  question and a recommendation (leave it) are in N-167.

## Verification

- Full suite with `-race` on the final code: 3026 passed, 0 failed, 5 skipped
  in internal/app, the other 30 packages ok.
- Fuzzing: `FuzzFootnote` 450,000 runs, `FuzzMDTexts` 125,000 after the
  alerts, no finds.
- The contents-entry and first-nav tests fail on the old code.
- Real binary (`run-ced`): Tab and Enter follow a footnote and Go back
  returns; an alert from a real README draws as a box; an open book takes the
  order and titles of an `mkdocs.yml` written above it.
- Not run on Linux: CI's last run was on `46395de`, before N-167 and N-166.
  Starting another would have cancelled the macOS job still in the queue.

## Next

Closed: N-161, N-166. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-167 (alerts done; whether to draw mermaid is the owner's call).
Full list: `ai_docs/todo/next-list.md`.
