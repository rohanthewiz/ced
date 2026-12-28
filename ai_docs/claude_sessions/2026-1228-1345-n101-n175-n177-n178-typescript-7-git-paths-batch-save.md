# TypeScript 7, git's file names, batched saves, and ⟳ on project lists

Session: `928a3c85-3dc8-4dd9-a1f9-4792a6d437fe` (continues
`2026-1228-1316-n170-n174-bulk-delete-wide-characters`)

## Ask

`/work-next-list`: the rest of what can be done without the owner. Most of it
was checks from the Validate section; three of them turned up defects, which
were fixed in the same run.

## What changed

1. **N-101, TypeScript 7** (`d1be417`). With the real server ced showed
   nothing. TypeScript 7 names its own requests with text (`"ts1"`), ced read
   whole-number ids only, and the first such request ended the connection.
   Ids of any kind now go back as they came. Chat agents and MCP servers use
   the same reader; there such a request was skipped and never answered.
2. **N-175, file names in git panels** (`4f2424b`). `資料/日本語.txt` was shown
   as octal codes. All git reads run with `core.quotePath=false`. Also fixed:
   a double-click in the git log on a file with a space in its name opened an
   empty tab under a wrong name.
3. **N-177, large recipes and replaces** (`8a48a28`). Applying to 1,637 files
   froze the window for 20.7s; now 1.6s. New `editor.SaveAll`.
4. **N-178, `⟳` on project lists** (`79fc09d`). It dropped the pin of a pinned
   list and did nothing at all for an unpinned one ("run it again"). The list
   is now refilled in place.
5. **tmux checks** (`e2b812d`). `checks.sh` has 42 checks, was 17. They run
   five at a time, and `ONLY=REGEX` picks some.

## Decisions

- **One drive flush for a batch.** On a Mac the wait was the drive emptying
  its cache, twice per file. It does that for one caller at a time: 32
  goroutines brought 9.8ms a file down to 5.9 only. Staging every file,
  flushing once and then renaming takes about 0.5. Each file keeps its
  power-loss promise, and a refusal now comes before anything is replaced.
- **`core.quotePath` for reads only.** Git passes `-c` settings on to hooks,
  and a user's hook should see the repository's own.
- **`⟳` refills, it doesn't reopen**, so filter, pin, replace box and ↺ stay.

## Verification

- Full suite with `-race` before each product commit (3,074 app tests at the
  end), 0 failures. For N-177 the undo message was reworded after its full
  run; the workspace-edit tests covered that, and the N-178 run includes it.
- Fuzzed the two message readers for 15s each after the id change.
- Real binary: TypeScript 7.1.2, and 6.0.3 with typescript-language-server
  (both installed in a scratch folder); blame on a 32,000-line file; `⟳`
  before and after; book mode and link colours on both light themes.
- All 42 checks passed in real tmux in one run. One pattern was changed after
  that and passed on its own.
- Linux CI passed for N-174. A run for `79fc09d` was started and had not
  finished when this was written. The macOS job got no runner from GitHub,
  twice.
- Not checked: anything in cats itself.

## Useful later

- An expired status message stays until the next event. A check that waits
  for it to go must move the mouse or press a key.
- ced draws only "Window too small" in a pane of 21 rows, so a tmux split
  beside it must be tiny.
- `cp -Rc` makes an instant copy of a large repository to try a recipe on.

## Next

Closed: N-101, N-143, N-175, N-177, N-178. Declined: None.
Raised: N-177, N-178.
Deferred: None. Promoted: None. Moved: None.
Updated: N-137, N-141, N-160, N-165, N-168.
Full list: `ai_docs/todo/next-list.md`.
