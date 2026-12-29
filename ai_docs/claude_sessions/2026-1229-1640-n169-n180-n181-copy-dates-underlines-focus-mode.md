# Copies keep their dates, underlines with a shape, and focus mode

Session: `ced6423b-44c4-42cf-80ee-f6dae3d9463b` (first half; the run goes on
in a second doc)

## Ask

`/work-next-list`: do every Open item that doesn't need the user, and the
Validate items whose check can be run here.

## What changed

**N-169, a copy keeps its date and its tags** (`533d597`). Paste and Copy to…
carry the modification date and the extended attributes, for files and
folders. Two defects came with it. An attribute can't be set on a file without
write permission, so read-only files lost their tags, in a Move to another
disk too. And a read-only folder could not be copied at all, because it was
made read-only before it was filled; folders are finished last now.

**N-180, underlines** (`e1fa0e7`). A problem gets a wave in its own colour, a
misspelled tag word dots, and a plain line where `undercolor.go` doesn't vouch
for the terminal. `markDelta` is the one place that decides. The terminal
cursor is a blinking bar, a block beside painted carets (`cursorstyle.go`,
`"cursor"` in config.json).

**N-181, focus mode** (`d0bddf4`, `focusmode.go`). ≡ View → Focus mode leaves
only the text; the same row, or a right-click, puts back exactly what was
there.

**N-184, a pinned Find-all list stays with its file** (`1f8339f`). Found on the
way. It kept its tab's index, so closing a tab to the left aimed its rows, and
Replace, at another file.

**N-183, half of it** (`ebc6612`). `▣ alt` in a preview is a link to the image
tab. The item claimed ced couldn't open an image file; it always could, in
half-blocks. The rest needs the kitty protocol and waits for an answer.

**N-182, the plan** (`d60db43`): `ai_docs/editor-views-plan.md`.

Also: the JSON projection test's budget went from 5s to 20s (`9558738`), after
a slow GitHub runner missed it by 0.2s.

## Decisions

- **Focus mode closes the panels and holds their names**, instead of a flag
  that stops them drawing. Every rect, hit-test and focus check already knows
  what a closed panel is. Coming back sets their open flags and doesn't call
  the show verbs, which take the keyboard and pick rows.
- **The layout on disk stays the held one**, and the mode isn't saved: an
  editor that starts with no tabs, tree or status bar looks broken.
- **Messages lie over the bottom row**, at the right, and on the top row when
  the cursor is in the bottom one. No row of their own, so nothing moves.
- **`hideTool` on a hidden panel means "don't bring it back"** (`focusForget`):
  a finished merge, a closed book.
- **A word with a wave keeps its coloured ink**, because a multiplexer may
  accept the wave and not draw it.
- **Images are still not drawn in the page.** One pixel per column can't be
  read at that size.

## Verification

- Whole suite with `-race` before each commit. Last: 3,094 app tests pass, 2
  skip, 35 other packages pass; in a Linux container 3,090 pass, 5 skip.
- New tests were run against the old code where there was a defect to show
  (N-169's read-only file, N-184, the lost tint of a list over a pinned one).
- Focus mode in the real binary at 110×26: 26 rows of text, the message gone
  after 3s, tree and terminal back in place.
- tmux harness for N-180: 7 of 7.

## Useful later

- `frameScreen.GetCursor` says where the frame has put the cursor, which
  tcell doesn't.
- `Tab` positions in the strip are not identities. Hold the `*editor.Tab` and
  ask `tabIndexOf`.
- A test that waits for a timer must not assume the frame before it was quick:
  under `-race` on a loaded machine a draw outlasts 20 ms.
- cats draws underline styles, their colours and the cursor's shape since its
  `95d0eb4`, so what N-180 asks can be looked at there.

## Next

Closed: N-169, N-181, N-184. Declined: None. Raised: N-184, N-185.
Deferred: None. Promoted: None. Moved: N-180 → Validate.
Updated: N-182 (planned, with questions), N-183 (premise corrected, with a
question). Full list: `ai_docs/todo/next-list.md`.
