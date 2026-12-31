# The git panel takes the keyboard (N-202)

Session: `e106427f-66d1-4aef-8a16-268514a797d1`, after
`2026-1230-2250-n201-commit-tests-wait-for-git`

## Ask

In the git panel the up and down arrows should move among the changed files. The panel
seemed not to have focus when it opens.

## What was found

- It never had any. Only the "Review all" survey owned keys (`gitPanel.walk`); outside it
  the panel was mouse-only by design, and every key went to the file behind it.

## What changed

- `gitpanelkeys.go` holds the panel's own focus, `gitPanel.focused`, on the terms the tree
  and the terminal have it.
  - It is taken by opening the panel, by "Show uncommitted changes", by a click in the
    body and by Esc-g / ⌘G on a panel that is open without it (`leaderGitPanel`).
  - It goes to the editor on Enter, on a click elsewhere, and through every door that
    takes the user to a file (`listsYieldKeys`, which the tree shares now).
  - Not taken when a remembered layout opens the panel, nor by an empty list.
- Keys: ↑ ↓ Home End walk the files without wrapping, PgUp / PgDn page the diff, Enter
  opens the file at the change on screen. A deleted file is refused, because opening its
  path would start a new empty file under that name.
- Everything else is swallowed. A paste is dropped with a flash: with no file open it
  would arrive as keystrokes, and its first line break would be Enter.
- What it looks like: `▸` in the highlighted row's first cell, and no cursor in the editor.
- README (Tool windows) and CLAUDE.md (Git) say how it works.

## Decisions

- **Esc doesn't give the keyboard up.** Esc-g could then never tell "close" from "focus".
- **The survey stays a separate owner.** Starting it ends the list's focus, and Esc from
  it goes to the editor, as a test has long pinned.
- **The survey's ↑ ↓ change files too**, asked for after this doc was first saved. They
  scrolled the diff before; PgUp / PgDn, Space and the wheel do that. ↓ stops at the last
  file, so a held arrow never opens the commit prompt, where n and Enter do.
- **Ticking a box while the diff is being edited** leaves the keys with the edit.

## Verification

- 12 new tests in `gitpanelkeys_test.go`. All packages pass with `-race`.
- In the real binary, on a repository with two modified files and a deleted one: opening,
  Down, Enter, and Enter on the deleted file.
- Not tried: inside tmux. The test for the folded spelling (Alt+g) passes.

## Next

Closed: N-202. Declined: None. Raised: N-202 (closed here), N-203.
Deferred: None. Promoted: None. Moved: None.
Updated: N-088. Full list: `ai_docs/todo/next-list.md`.
