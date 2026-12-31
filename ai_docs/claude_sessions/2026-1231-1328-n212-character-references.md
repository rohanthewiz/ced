# Character references on a markdown page

Session: `2ab852bc-21db-4291-a968-7312f9bf355b`. Previous:
`2026-1231-1303-n208-html-tags-with-a-markdown-twin`

## Ask

"do N-212": `&nbsp;`, `&lt;` and the like were shown as written on a markdown page.

## What changed

| | Before | Now |
|---|---|---|
| Text, headings, tables, image labels | `&lt;b&gt;` | `<b>`, and never read as markup |
| A link's address | `?a=1&amp;b=2` was opened like that | `?a=1&b=2`, however the link is written |
| A bare URL | ran on through `&nbsp;` and `&gt;` | ends there |
| A book's titles, the hover box | as written | as on the page |
| In backticks and code blocks | as written | the same; a `<code>` pair decodes |

- `internal/entity` is new and the one reader: `At` and `Decode`. The page, link
  addresses, book titles and mermaid's labels, which had a copy of the rule, use it.
- `wrapCells` knows the no-break space: it holds a word together, and a word that has to
  be broken gives there first (`splitWord`). Behind it there are only plain spaces, so a
  copy from the page is plain text.
- A title in a book keeps what is in a code span: `__init__` was called `init`.
- `MarkdownLinkOnly` returns the address without the title behind it.

## Decisions

- **A whole reference or none**, CommonMark's rule. `html.UnescapeString` reads
  `&copy=2` in a URL as ©, so it is left for a tag's attributes, where HTML's rules hold.
- **A control character's reference stays as written.** The terminal would act on it.
- **Invisible characters are dropped.** ced would give each a blank cell (N-176).
- **`&emsp;` and the like are no-break spaces**, two for those an em wide. They are
  written to indent, and a plain space at a line's start is dropped.
- **`&nbsp;` alone between two blocks draws nothing**, as a `<br>` there. The blocks are
  apart already.
- **At a line's end it is dropped too.** Table headers are stretched with them for GitHub.

## Verification

- All README files in the Go module cache, 3,454 with the nested ones, drawn before and
  after at two widths: 47 changed. The references still showing are all in code.
- All 3,284 app tests and 37 other packages pass with `-race`. Since that run only tests
  and docs changed, and the packages they are in were run again.
- 5,000 random pages with `&nbsp;` in them, 3,000 random diagrams, and 40 s each of
  `FuzzMDTexts`, `FuzzRenderMarkdown` and `FuzzDraw`, all clean on the finished version.
- Seen in the real binary, as text.

## Useful later

- `FuzzDraw` failed on `main` as well. Its check took the second cell of a wide character
  for a wrong one; the drawing was right. The check wants the first cell in front of it
  now, and there are wide characters among the seeds.
- The app's tests go three ways side by side: `go test -race -c`, then the names from
  `-test.list` split over three runs in `internal/app`, beside the other packages.

## Next

Closed: N-212. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
