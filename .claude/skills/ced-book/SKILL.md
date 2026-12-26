---
name: ced-book
description: Write, restructure or check a folder of markdown so it reads well as a book in ced's book mode (the terminal editor's "Read as a book"). Covers how ced picks the page order and part headings, how to write the contents list, hidden answers, links between chapters, code and table widths, and what the terminal preview can't draw, with a checker that runs ced's own loader. Use whenever asked to write a book, tutorial, guide or multi-page docs to be read in ced, to turn a docs folder into a book, or to work out why pages come up in the wrong order, are missing from the contents, or look wrong in book mode.
---

# Writing a book for ced

ced reads a folder of markdown as a book: a contents panel, ← → to turn the
page, Space to read on, and the reader's place kept. There is no manifest.
**The folder is the book**, and its order comes from a list you would write
anyway, so the same files still read well on GitHub.

## The shape

```
docs/book/
  README.md                  the cover, with the contents list
  01-the-first-idea.md       one chapter per file
  02-the-second-idea.md
  a1-reference.md            an appendix
  examples/                  files the text links to
```

```markdown
# The Name of the Book

What it teaches, and who it is for.

## Contents

**Part One: Beginnings**

1. [The first idea](01-the-first-idea.md)
2. [The second idea](02-the-second-idea.md)

**Appendices**

- [A. Reference](a1-reference.md)
```

- **Cover**: `README.md`, or `index.md` if there is none. Its first heading
  is the book's title.
- **Number the file names** even though the list decides the order. It is
  the order everywhere else, and what ced falls back on.

## The contents list

ced takes an entry only from a link that **opens** a list item, or that has
a line to itself. This is what keeps links in sentences from becoming
chapters, and it is the usual reason for a page in the wrong place.

| Written | Read as an entry? |
| --- | --- |
| `1. [Title](01-a.md)`, `- [Title](a.md): a note` | yes |
| `- **[Title](a.md)**`, `- Chapter 1: [Title](a.md)` | no |
| a link in a table or a sentence | no |

- The nearest heading or all-bold line above the entries is their **part**.
  Parts show only when there are two or more.
- The link's text is the title in the panel. The number of an ordered list
  is kept, so write `1. [Title]` and not `1. [1. Title]`.
- Write a space in a file name as `%20`.
- Nested items are read, but the panel lists them flat.
- `SUMMARY.md` (mdBook) replaces the cover's list when present. It is not a
  page itself.
- A page left out of the list still appears, after the listed ones, by file
  name. Subfolders come last, each by these same rules with its own cover.
- `mkdocs.yml` is not read. Where one holds the order, copy it into the
  cover's list.

## Writing a page

- Start with one `#` heading, numbered to match the list. The `##`
  headings are listed under the open page in the panel, so make them short
  and telling. Three to eight is comfortable.
- One idea per chapter, about 1,000 words. Much longer pages want splitting.
- Leave out "previous / next" links; ced draws its own. Keep them only if
  the files are also read on GitHub.
- Link chapters by relative path, with `#a-heading` if useful. The link
  turns the page, and Go back returns.
- Say in the cover what the conventions are: what a prompt looks like, and
  whether output is shown.

**Exercises with hidden answers.** `<details>` is drawn folded, and opens on
a click or with Tab, Enter. Keep the tags on lines of their own, close every
one, and leave a blank line around the body:

```markdown
<details>
<summary>Answers</summary>

1. The first answer.

</details>
```

**Widths.** The text column is 84 at most, and narrower in a small window.

- Code: up to 80 columns. Longer lines wrap mid-word, which spoils output
  and anything meant to be copied.
- Tables: cells are **cut with `…`, not wrapped**, and the reader can't see
  the rest without opening the source. Use tables for short facts, and a
  list for anything with sentences in it.

## What doesn't come across

| Written | In ced | Instead |
| --- | --- | --- |
| `!!! note`, `??? note` | shown as typed | `> **Note.** …`, or `<details>` |
| `> [!NOTE]` | the tag shows in the quote | `> **Note.** …` |
| `<!-- comment -->` | shown as typed | leave it out |
| front matter | shown as text | leave it out |
| a `mermaid` block | its source | a small `text` drawing, or say it in words |
| an image | its alt text | alt text that carries the point |
| `[^1]` footnotes | shown as typed | put it in the sentence |

If the folder also feeds a website that needs one of these, don't strip it
without asking. Say what the reader in ced will see, and let the owner
choose.

## Check it

From a checkout of ced, with an absolute path to the book:

```sh
go run ./.claude/skills/ced-book/check /path/to/docs/book
```

It prints the pages and parts as ced will order them, then:

- **Fix**: dead links, pages missing from their folder's list, and markup
  shown as typed. Exit status 1 when there are any.
- **Look at**: code that wraps, tables that are cut, and links on a cover
  that weren't read as entries. Judge these; a long line of real output may
  be right as it is.

Read the outline first. A wrong order or a missing part there is the
mistake a reader meets first. The checker doesn't look for front matter,
images, footnotes or mermaid, so search for those yourself.

Some books are **generated**: a comment at the top of the page, or a test
in the repository, says so. Edit the source and regenerate, or the next
build undoes the work.

To see it as the reader will, open it in ced with **≡ → View ▸ Book → Read a
folder as a book…**. The run-ced skill can drive that and capture the
screen.
