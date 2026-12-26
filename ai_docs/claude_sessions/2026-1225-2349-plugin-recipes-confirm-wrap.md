# Plugin recipes (saved project-wide rewrites), and confirms that wrap

Session: `a067b3e3-b059-4235-847e-e972a221a132`

## Ask

"Add regex replacement, and is there any way to script this in a ced-like
way?" Regex replace already existed (N-082's session) in the find bar, the
Find-all list and project / folder search, installed 0.7.1 included. A
shell plugin (`"input": "file", "output": "replace"`, Perl) already
scripted ONE file. The gap was a saved replace that runs over the project
with a review. Checking the feature in the real binary also showed the
Replace confirmation cut off before "will be written to disk now". The
user said yes to both, then asked for a fuller explanation in the README.

## What it does

**Confirms wrap.** `openConfirm`'s message was elided at ~50 cells, for
every caller; LSP rename and code actions build the same warning. It now
wraps in `confirmBody` (capped at `confirmMaxMessageRows`, 10).
`openConfirmLines` callers still choose their own breaks.

**Recipes.** A plugin command with `rewrite` steps instead of `command`:

```json
{"label": "get_x to fetch_x", "leader": "g", "glob": "*.go",
 "rewrite": [{"find": "\\bget_(\\w+)", "replace": "fetch_$1"},
             {"find": "TODO(me)", "replace": "TODO", "literal": true}]}
```

`Esc x g` / menu / palette → scan off the loop → the Find-all list, one row
per changed line (`func get_name → fetch_name() {}`) → `Delete` skips a
line, `/` filters → `y` or `[ Apply to N ]` → confirm → one undo for every
file.

## Design

- **A command variant, not a new section or file.** Menu row, palette,
  leader key and its collision rule come free; `runPluginCommand` branches.
  No new config file (CLAUDE.md's rule).
- **The line is the unit** (search/rewrite.go). Steps chain on one line's
  text, giving one `Change{Before, After}`. A second step's hits exist only
  in text no file holds, so per-hit edits could not be reviewed or
  verified. A row applies only while its line still equals `before`.
- **Strict by default**: regex and case-sensitive, unlike the bar. A recipe
  runs later over files nobody is watching.
- **Refused at load**: a missing `replace` (a pointer field, so `""` still
  means delete) and a reference to no group. RE2 expands `$1_x` to nothing,
  which would delete text in every file.
- **Shared with Replace in N**: `buildRowPlan` and `confirmPlan`, then the
  workspace-edit commit, rollback, receipt and undo. Shares
  `projectSearchSeq`, since both open the same list.
- Dirty tabs are scanned from their buffers. `changedSpan` grows the edit
  to whole words, so a row reads `get_name → fetch_name`.
- `search.Project`'s worker pool became `scanFiles`, used by both scans.

Limits: a match cannot span lines and a replacement cannot change case
(RE2). The README points at the shell command for those.

## Verification

- `-race`, all packages, `internal/app` in four parallel shards: all passed.
  Later edits touched only example strings, comments and the README; the
  focused tests and README pins were rerun after them.
- Real binary (`run-ced`): the list, the confirm, apply (one file written,
  one tab left unsaved, a `.md` left alone), one undo restoring both files,
  the wrapped Replace dialog, and the README's JSON loaded as written.
- `$1` replace seen in the real binary: bar All, and the list's Replace.

README ("Recipes — find and replace you keep") and CLAUDE.md updated. Not
released: 0.7.1 ignores a command that has only `rewrite`.

## Next

Closed: None. Declined: None. Raised: N-162, N-163, N-164, N-165.
Deferred: None. Promoted: None. Moved: None.
Updated: N-082. Full list: `ai_docs/todo/next-list.md`.
