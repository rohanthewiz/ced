# Hand checks turned into tmux checks, and Extract reads the rest

Session: `420ba589-76f7-401e-b169-f79e7ae1a34e`

## Ask

`/work-next-list`, second half: the Validate items that can be checked here
(N-057, N-078, N-159, N-173, N-179), and N-172.

## What changed

**Twenty new checks in `checks.sh`**, all in real tmux in the Linux box:

| | Now checked | Left for a person |
|---|---|---|
| N-078 | new branch, first push, the PR link on one row, both buttons, the box stays, "Show last push output" | GitHub itself, over SSH from the Mac, in cats |
| N-057 | a tmux split in the folder clicked, a terminal command of one's own, file manager | Finder, `open -a Ghostty` |
| N-159 | a web link opened on a desktop, copied where there is none | a real browser; does losing double-click on a link annoy? |
| N-173 | Move here, the taken-name question, an open tab going along | Put Back, Linux desktop Trash, slow disks |
| N-179 | a theme switch leaves nothing behind | an hour's use, ssh |

**N-172.** Extract reads `.7z`, `.rar`, `.tar.xz`, `.xz` and password-protected
zips.

## Decisions

- **A tool translates, ced unpacks.** `bsdtar -cf - @x.7z` writes a tar stream
  that ced's own reader takes, so the staging folder, the refusal of `..` and
  `os.Root` hold without trusting the tool with any of it.
- **Encrypted zips are decrypted in Go** (`unpack/locked.go`, about 200 lines,
  standard library). bsdtar mangles encrypted symlinks, takes 8 seconds to refuse
  an AES password, and would have to be given the password.
- **The password prompt stays away from an open dialog** or the menu; the receipt
  then says what the archive needs. Spaces at a password's ends count.
- **Not read:** a `.7z` or `.rar` with a password (libarchive can't), `.zst`
  (nobody asked).

## Verification

- `checks.sh`: 117 of 117.
- Suite with `-race`: 3,109 app tests pass and 2 skip, 664 editor tests pass, the
  other 33 packages pass.
- Archives made by Info-ZIP and bsdtar; a RAR built by the test. A thousand wrong
  passwords, some of which get past ZipCrypto's check byte and fail on the sum.
  22,000 fuzzer inputs. The package's tests on Linux with bsdtar installed.
- In the real binary: a wrong password, the right one, a `.7z`, an `.xz`.
- CI on `b304623`: the Linux job passes. The macOS job was still waiting for a
  runner when this was written.
- Not checked: a `.rar` from the wild (N-192).

## Useful later

- `DESKTOP=1` gives the tmux box an `xdg-open` that writes down what it is asked.
- The harness's project has a remote in `.git/hub.git` that answers a push in
  GitHub's words.
- `go test -fuzz` at 0 execs/sec is minimising an input:
  `-fuzzminimizetime 1x`.
- `checks.sh` took 2 minutes 20 with `SLOTS=14`.

## Next

Closed: N-172. Declined: None. Raised: N-192 (in Validate).
Deferred: None. Promoted: None. Moved: None.
Updated: N-057, N-078, N-159, N-173, N-179 (what passed in tmux, what is left).
Full list: `ai_docs/todo/next-list.md`.
