# Rust and Zig servers run for the first time, and Rust gets its hints

Session: `ced6423b-44c4-42cf-80ee-f6dae3d9463b` (third and last part; before it
`2026-1229-1725-n186-n079-n179-double-esc-tmux-checks`)

## Ask

`/work-next-list`, continued: N-013, the two language servers in ced's table
that had never been run.

## What changed

**N-188, no inlay hints in Rust** (`lspinlay.go`, `lsp/client.go`). Two faults,
each enough on its own:

- The request asked for "the whole document" as a range ending at the start of
  the line after the last one. gopls, clangd, basedpyright and TypeScript take
  that; rust-analyzer answers "Invalid offset". `wholeDocumentRange` ends at
  the last character.
- Any error meant "this server has no hints", until a restart. rust-analyzer
  also answers "content modified" (-32801) while it loads. Now only "method not
  found" is final: calls return `*lsp.ServerError` with the code, and
  `lsp.IsMethodNotFound` asks the one question that matters.

**N-013** is closed: every server in the table has run through the real binary.

## Verification

- Both new app tests fail with the old lines put back, and pass without them.
- In the real binary, rust-analyzer 1.101.0 and zls 0.17.1 (Zig 0.17.1):
  diagnostics, inlay hints, hover, go to definition into another file,
  completion.
- Whole suite with `-race` before the commit. Its first run caught a data race
  in one of the new tests (the fake server's answer changed while it was being
  read); fixed, and those tests then passed 40 times over.

## Useful later

- How it was run: a container from `rust:1-slim` with `rustup component add
  rust-analyzer rust-src`, plus the Zig and zls tarballs (sums checked against
  the two sites' own indexes). A Linux ced and run-ced's `capture` were mounted
  in, with a two-file project holding one mistake. Nothing was installed on
  the Mac.
- rust-analyzer needs about 4 s on a tiny crate before it answers hints, and
  reports the end of several pieces of work on the way. Each one makes ced ask
  again, which is what gets the hints on screen.
- To see what a server says, a 40-line script speaking JSON-RPC to it beats
  guessing from the screen: the "Invalid offset" was its first line of output.

## Next

Closed: N-013, N-188. Declined: None. Raised: N-188.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
