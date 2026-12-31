---
name: ced-book
description: Write, restructure or check a folder of markdown so it reads well as a book in ced's book mode (the terminal editor's "Read as a book"). Covers how ced picks the page order and part headings, how to write the contents list, hidden answers, boxed notes, links between chapters, code width, and what the terminal preview can't draw, with a checker that runs ced's own loader. Use whenever asked to write a book, tutorial, guide or multi-page docs to be read in ced, to turn a docs folder into a book, or to work out why pages come up in the wrong order, are missing from the contents, or look wrong in book mode.
---

# Writing a book for ced

ced reads a folder of markdown as a book: a contents panel, ← → to turn the
page, Space to read on, a search over the whole book, and the reader's
place kept. There is no manifest to write.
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
- Write a space in a file name as `%20`, or put the name in angle brackets:
  `[Title](<a b.md>)`.
- Nested items are read, but the panel lists them flat.
- `SUMMARY.md` (mdBook) replaces the cover's list when present. It is not a
  page itself.
- A page left out of the list still appears, after the listed ones, by file
  name. Subfolders come last, each by these same rules with its own cover.
- An `mkdocs.yml`, in the folder or up to four above it in the same
  repository, orders the book by its `nav` (titles and sections too) when
  that names **more** of the folder's pages than the cover's list. So a
  documentation site needs no list on its cover, and a cover that lists
  every page keeps its own order and numbers. Only plain entries are read:
  `- page.md`, `- Title: page.md`, `- Section:` with entries under it.

## Writing a page

- Start with one `#` heading, numbered to match the list. The `##`
  headings are listed under the open page in the panel, so make them short
  and telling. Three to eight is comfortable.
- One idea per chapter, about 1,000 words. Much longer pages want splitting.
- Leave out "previous / next" links; ced draws its own. Keep them only if
  the files are also read on GitHub.
- Link chapters by relative path, with `#a-heading` if useful. The link
  turns the page, and Go back returns.
- Give the chapter the words a reader would look for. "Find in book…" lists
  its hits beside the chapter titles, and it searches the text as shown,
  hidden answers included, not link addresses or comments.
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

**Boxed notes.** MkDocs' form is drawn as a box, coloured by its kind. The
body is any markdown, indented by four spaces:

```markdown
!!! warning "Back up first"

    The file is rewritten in place.

??? note "Why?"

    Closed until the reader opens it; `???+` starts open.
```

- Green: `tip`, `hint`, `success`. Amber: `warning`, `caution`,
  `important`. Red: `danger`, `error`, `bug`. Anything else is plain.
- Some terminals show little colour, so let the title say what matters.
- GitHub shows this form as typed. For a book read in both places, write
  GitHub's own: `> [!NOTE]` on a line by itself, then the text, quoted. ced
  draws the same box. The kinds are `NOTE`, `TIP`, `IMPORTANT`, `WARNING`
  and `CAUTION`, with no title of your own. Use `<details>` for what should
  be hidden.

**Footnotes.** `[^1]` in the text and `[^1]: The note.` below it are links
to each other. The note is drawn where it is written, so put notes at the
end of the page, or of the section they belong to. The label is shown as it
is (`[1]`), not renumbered.

**Diagrams.** A `mermaid` block with a `flowchart` (or `graph`), a
`stateDiagram-v2` or a `sequenceDiagram` is drawn, in text, 84 columns wide
at most. Keep the words in boxes and on arrows short: long ones wrap, and
the diagram gets tall. A flowchart of more than about four boxes side by
side is turned to run down the page. Colours and `classDef` are ignored.
Other kinds of diagram, and newer syntax (`A@{ shape: … }`, `box`, `create`
and `--` regions), show as their source; the checker says which and why.

**Widths.** The text column is 84 at most, and narrower in a small window.

- Code: up to 80 columns. Longer lines wrap mid-word, which spoils output
  and anything meant to be copied.
- Tables: cells wrap, so nothing is lost, but a row of long cells is hard
  to read across. Use tables for short facts, and a list for anything with
  sentences in it.

## What doesn't come across

| Written | In ced | Instead |
| --- | --- | --- |
| `> [!NOTE] Title` | the tag shows in the quote | the tag on a line by itself, or a boxed note |
| front matter | shown, muted, above the page | leave it out |
| a `pie`, `gantt`, `classDiagram`, … in `mermaid` | its source | a flowchart or a table, or say it in words |
| an image, `![…](…)` or `<img>` | its alt text, a link that opens the picture in a tab; a PNG, JPEG or GIF beside the page also shows below it, but only in some terminals; a tag's `width` is ignored | alt text that carries the point |
| `<p align="center">`, `<div align="center">`, `<center>` | the tags are left out, and what they centre is at the left | nothing, it reads fine |
| `<h1>` … `<h6>`, `<br>`, `<hr>`, `<b>`, `<i>`, `<s>`, `<code>`, `<kbd>` | what the same thing in markdown looks like; an `<h1>` is a page's title too | nothing, it reads fine |
| `&nbsp;`, `&lt;`, `&#8212;` | the character, but not in backticks or a code block | nothing, it reads fine |
| `<picture>` | its image, or the source it has for dark or light pages | nothing, it reads fine |
| other HTML: `<sup>`, `<table>`, a bare `<p>` or `<div>` | as written | markdown, or leave it out |

If the folder also feeds a website that needs one of these, don't strip it
without asking. Say what the reader in ced will see, and let the owner
choose.

## Check it

From a checkout of ced, with an absolute path to the book:

```sh
go run ./.claude/skills/ced-book/check /path/to/docs/book
```

It prints the pages and parts as ced will order them, then:

- **Fix**: dead links, pages that no list names, and markup shown as typed
  (a box with no indented body, a `<details>` never closed). Exit status 1
  when there are any.
- **Look at**: code that wraps, diagrams that show as their source, and
  links on a cover that weren't read as entries. Judge these; a long line of
  real output may be right as it is.

Read the outline first. A wrong order or a missing part there is the
mistake a reader meets first. The checker doesn't look for front matter or
images, so search for those yourself.

Some books are **generated**: a comment at the top of the page, or a test
in the repository, says so. Edit the source and regenerate, or the next
build undoes the work.

To see it as the reader will, open it in ced with **≡ → View ▸ Book → Read a
folder as a book…**. The run-ced skill can drive that and capture the
screen.
