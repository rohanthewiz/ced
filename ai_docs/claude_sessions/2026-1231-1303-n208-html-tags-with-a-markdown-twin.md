# HTML tags with a twin in markdown, and a crash in the preview

Session: `e60f3cf3-c611-4f92-921d-df137be60993`. Previous:
`2026-1231-1238-n207-n183-centring-tags-photo-over-ssh`

## Ask

`/work-next-list N-208`: the other HTML found beside a README's logo. Fuzzing it turned
up a crash that was already on `main`, N-211, fixed first and on its own.

## What changed

| | Before | Now | Commit |
|---|---|---|---|
| N-211 | `</p  b</center>`, or a centring tag in another tag's attribute, crashed the preview (since N-207) | Drawn (`markdowncenter.go`) | `175354c` |
| N-208 | `<h1>` … `<h6>`, `<br>`, `<hr>`, `<b>`, `<i>`, `<s>`, `<code>`, `<kbd>` and `<picture>` were shown as written | Drawn as their markdown twins (`markdownhtml.go`) | `3674b9d` |

With N-208 came:

- Markdown's own line break, two spaces or a backslash at a line's end. The preview had
  always ignored it, so `<br>` had no twin to be drawn as.
- Images under headings, `# ![Logo](a.png)` as well as `<h1>`.
- `<h1>` as a page's title in a book, and `<br>` as a new line in an LSP hover.

## Decisions

- **A line break is a `\n` in a block's text**, whoever asked for it, and only `wrapCells`
  acts on it. Find's texts have a space there, so a phrase is found across it.
- **Headings show their image now.** A test said they don't. A logo in an `<h1>` was shown
  until today, as part of a paragraph, and would have gone.
- **An `<hN>` where no block can be is bold on its own line.** Turso's README has one inside
  a link; as a block it cut the link in two.
- **`<picture>` goes by the theme.** The item asked for the `<img>` in it only. The source
  for dark pages is there because a black logo on one can't be seen.
- **Tags without a twin stay.** `x<sup>2</sup>` without its tags is another number.

## Verification

- 1,479 READMEs of the Go module cache, drawn before and after: 64 changed, none of these
  tags shows outside code, and all 914,249 other words are still there.
- `TestHTML_DrawnAsTheTwin` compares rows cell for cell: styles, links and texts.
- All 3,282 app tests and 37 other packages pass with `-race`. Both markdown fuzz targets
  ran clean for 50 s on the finished version. N-211's tests crash the version before.
- Seen in the real binary, as text.
- Not checked: a logo under a heading in a terminal that shows pictures. The rows it gets
  are pinned by a test and are the ones a paragraph's image has.

## Useful later

- Fuzz with `-fuzzminimizetime 1x`. Without it `FuzzMDTexts` stood at 0 execs/sec for 54
  of 60 seconds, reported PASS, and missed the crash that the next run found in 27 s.
- A dump test put in with `go test -overlay`, and in a `git worktree` of `HEAD`, gives the
  before and after of any set of pages. Comparing the words as a set, not as a sequence,
  leaves out what only moved to another row.

## Next

Closed: N-208, N-211. Declined: None. Raised: N-211, N-212.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
