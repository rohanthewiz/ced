# Book mode, and what a markdown preview needed to be read as one

Session: `5cf51444-55d2-4951-8dfc-49154ee64ecb`

## Ask

1. A book mode for a folder of markdown like `~/projs/go/grsh/docs/book`,
   with gkdocs as the engine "if it makes sense".
2. A skill for it, "but only after looking at the possibilities of useful
   features", and what to add to the current protocol.
3. "yes, build all five and update the skill", after merging the work back
   and then working on `main`.

## What it does

**Book mode** (`ea83b12`). Read a folder as a book: contents panel, ← →,
Space reads on, footer, the place kept per book, one reading tab.

**The five additions**, picked by surveying five folders of real docs:

1. **Table cells wrap** (`9d0403b`) instead of being cut with `…`.
2. **HTML comments are hidden** (`4f24e06`). Line 1 of all 30 bytdb pages.
3. **Find** (`e6e9a13`). `Esc f` searches the page as drawn and scrolls to
   the hit, opening a closed block it is in. ≡ View ▸ Book "Find in book…"
   lists every page's hits by chapter; a pick turns to the page.
4. **`mkdocs.yml` order** (`227d268`), titles and sections included. The
   cats docs used to come out alphabetically.
5. **Boxed notes** (`0a5fd5a`): `!!! kind "title"`, `???` closed, `???+`
   open, coloured by kind.

**The skill** `ced-book` (`6477006`, `5c073ea`): what to write so a folder
reads well, plus `check/`, which runs the real loader and renderer.

## Design

- **gkdocs is not the engine**: it serves HTML over HTTP and needs an
  `mkdocs.yml`. ced's own preview draws the pages.
- **Find searches texts, not rows or source** (markdownfind.go). Every
  paragraph, item, cell and code line is filed once and its drawn cells
  stamped with their place in it, so a hit survives wrapping and any width.
  Texts in closed blocks are filed too.
- **A book hit is (page, source line, nth on that line)**, which holds for a
  page not laid out yet. The list is Find in project's, with a `book` mark:
  no replace, and `originLoc` for ↺, since the page it started from is
  closed by the time it is wanted.
- **Replace is refused on a preview**: it would edit source nobody sees.
- **The nav wins only when it names MORE of the pages** than the cover's
  list. A book inside a site keeps its own list on a tie; a `SUMMARY.md`
  always wins. Hand parser for two keys, no YAML dependency.
- **Boxes are made of parts that exist**: a quote's bar around a
  sub-renderer, a fold's link on a `???` title. Strict, so `!!! look` in
  prose stays prose. Status colours, never syntax ones.
- **The checker asks the loader** (`Page.Listed`). Its own copy of the order
  rules had wrongly flagged a cats page and hidden a gap (N-166).

Fixed on the way: a quote swallowed a heading, list or `</details>` right
under it; a page starting with a block had an empty row on top; a
`<details>` inside an indented body ended the block around it.

## Verification

- `-race`, all packages, `internal/app` in five shards (3,023 tests): all
  passed. gofmt and vet clean. The checker's own tests are outside `./...`
  and were run by name.
- Fuzzed: the renderer, its text stamps, the nav reader. No finds in the
  final code.
- Real binary (`run-ced`): page find and Find in book on the bytdb book (hit
  counts match the source), the cats docs in their site's order, boxes, and
  a closed one opened with Tab, Enter.
- The checker has nothing to fix in the cats, bytdb and grsh books.

README and CLAUDE.md updated. Not released.

## Left out, as agreed

Mermaid drawings, front matter, GitHub's `> [!NOTE]`, footnotes, images.

## Next

Closed: None. Declined: None. Raised: N-166, N-167, N-168.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
