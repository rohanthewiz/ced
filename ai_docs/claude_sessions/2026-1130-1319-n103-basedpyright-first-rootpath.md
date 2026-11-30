# N-103 — basedpyright first, and the missing rootPath

Session: `612b1198-0f16-499a-b163-b6a309fb93c3`

## Ask

1. Next list item N-103: "pyright is tried before basedpyright, so a
   machine with both gets no Python hints." basedpyright has inlay hints
   and pyright doesn't, but basedpyright's default `recommended` mode is
   stricter. The item claimed both read `[tool.pyright]` /
   `pyrightconfig.json`, so a configured project would behave the same
   either way. Decide whether to swap the order.
2. `/sw`

## Method

pyright 1.1.414 and basedpyright 1.40.2 were installed with npm into the
session scratchpad, in separate prefixes, because basedpyright's package
also installs a `pyright-langserver` alias. A throwaway Go probe (its own
module, in the scratchpad) drove each server over stdio with ced's
handshake shape: no `workspace.configuration` capability declared. It
could push settings via `workspace/didChangeConfiguration`, then opened
one file and reported the settled diagnostics and an inlay-hint count.
The fixture was a 21-line `demo.py` (untyped params, an `Any`, one real
type error, one bad attribute), copied into projects with and without
config files, plus a package layout (`mypkg/util.py`, `app/main.py`).

## Findings

- **The settings push works.** Pushing
  `{"basedpyright":{"analysis":{"typeCheckingMode":"standard"}}}` through
  didChangeConfiguration drops basedpyright from 11 diagnostics to
  pyright's exact 2 on the unconfigured file, and it still gives 7 hints.
  pyright with no configuration capability keeps the pushed object as the
  client's settings (`getConfiguration` falls back to it). pyright
  ignores the `basedpyright` section, so pushing it to pyright changes
  nothing (2 → 2).
- **The premise was false in ced: no config file was ever read.** Even
  pyright with `pyrightconfig.json` set to `"strict"` reported 2. The
  servers' logMessages showed `Starting service instance "<default>"` and
  `File or directory "/<default workspace root>" does not exist`.
  pyright's workspace factory builds the workspace from
  `params.workspaceFolders` or `params.rootPath` and never reads
  `rootUri`, and ced's `initialize` sent `rootUri` alone. So both servers
  ran rootless in ced. A worse effect: `from mypkg.util import double`
  in `app/main.py` was a false `Import "mypkg.util" could not be
  resolved`.
- **With `rootPath` sent, config files win over the push:**

  | project config                    | pyright | based | based + push |
  | --------------------------------- | ------- | ----- | ------------ |
  | none                              | 2       | 11    | 2            |
  | pyrightconfig.json `strict`       | 9       | 9     | 9            |
  | pyrightconfig.json `basic`        | 2       | 2     | 2            |
  | `[tool.basedpyright]` `all`       | —       | 11    | 11           |
  | `[tool.pyright]`, no mode         | 2       | 11    | 11           |
  | `[tool.basedpyright]`, no mode    | 2       | 10    | 10           |

  Inlay hints: 7 in every basedpyright row.
- **The one cost is a config file that sets no mode.** basedpyright then
  ignores the client's mode and uses its own `recommended`, its
  documented behaviour. A pyright-configured project that leaves the mode
  unset is louder under basedpyright than under pyright. That matches
  the basedpyright CLI on the same project, and one line of project
  config (`typeCheckingMode = "standard"`) quiets it.

## Decision

Swap. A machine with basedpyright installed almost certainly installed
it on purpose, and an npm-only machine was already running it under the
`pyright-langserver` alias. With the push, the unconfigured case (the
one ced users hit when opening stray scripts) reads exactly as pyright
did, plus hints. `rootPath` was the prerequisite: without it the push
would have been the only setting either server ever saw.

`rootPath` was chosen over `workspaceFolders`. The latter pairs with a
client capability that invites `client/registerCapability` for folder
changes, which ced has no use for. Every other server ced runs (gopls,
clangd, typescript-language-server, tsc, rust-analyzer, zls, pylsp)
prefers `rootUri` when both are present.

## What shipped

- **`internal/lsp/client.go`**: `InitializeWithOptions` sends
  `"rootPath": rootDir` beside `rootUri`, with the measurement and the
  reasoning in a comment.
- **`internal/app/lspservers.go`**: the Python commands are now
  `basedpyright-langserver`, `pyright-langserver`, `pylsp`. The
  basedpyright command carries `traits.settings = basedpyrightSettings`
  (`basedpyright.analysis.typeCheckingMode: "standard"`), which the
  existing N-101 machinery pushes after `initialized` and uses to answer
  `workspace/configuration`. The entry's comment holds the table above
  and the no-mode caveat. The file header's alternates example is
  reordered.
- **`internal/app/lsp.go`**: the two comments around the settings push
  name basedpyright beside tsc.
- **Tests**: `TestInitialize_SendsRootPathBesideRootURI` (fails before
  the fix: `rootPath = ""`), `TestLSPPickCandidate_BasedpyrightBeforePyright`
  (both installed → basedpyright with the standard mode; pyright alone
  → pyright, no settings) and `TestLSPConfigAnswer_BasedpyrightSections`.
- **README.md**: the server table's Python order, plus a "Python:
  basedpyright is preferred" paragraph after the TypeScript one. It
  covers the standard mode, the config files that are read, and the
  no-mode caveat.
- **CLAUDE.md** (LSP section): basedpyright before pyright with its
  `settings` trait, and "Initialize sends `rootPath` BESIDE `rootUri`".

Verified: `make test` (race) passes. Real binary via run-ced, with both
servers on PATH (symlinks in a scratch bin dir):
- `demo.py`: `» -> Any`, `» x: LiteralString · name="hi" · times=3`,
  `» items: list[int]`, the two real errors only, status `✗ 2`.
- `app/main.py`: clean, `» n=2`.
- The previous commit's binary on the same project ran pyright: no
  hints, and `✗ Import "mypkg.util" could not be resolved`.

## Next

Closed: N-103. Declined: None. Raised: None.
Deferred: None. Promoted: None. Moved: None.
Updated: N-013. Full list: `ai_docs/todo/next-list.md`.
