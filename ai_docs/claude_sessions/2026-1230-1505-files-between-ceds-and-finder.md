# Copy files between ced windows and Finder

Session: `cecd01bb-5759-45be-8c7b-8f6f1d147036`

## Ask

Right-click ▸ Copy, right-click ▸ Paste, for files and several folders at once,
between ced instances and Finder.

## What changed

1. **A clipboard for files outside the process** (`internal/fileclip`). On macOS
   it is the system pasteboard, as file URLs, which Finder and every ced read and
   write. Elsewhere it is `files.clip` in ced's runtime folder, so ceds on one
   Linux machine share it.
2. **Copy hands over, Paste and Move here ask** (`app/fileclip.go`). Every door
   goes through `withCopiedFiles`; the paste and move engines are unchanged.
3. **Copy on a ticked row takes all the ticked ones**, and the row says so
   ("Copy 3 items"). Before, right-click ▸ Copy took one row whatever was ticked.
4. **Paste and Move here are always in the tree's menu**, and the ≡ rows read
   "Paste file/folder" and "Move file/folder here" without a file's name.
5. The flash after a Copy says where it can go, or that unsaved edits paste in
   this ced only.

## Decisions

- **`osascript`, not CGO or a helper.** `pbcopy` / `pbpaste` do text only. A call
  takes about 100 ms, so it runs off the main loop.
- **The clipboard is read only on a click**, `catsclip.go`'s rule for text. That
  is why the rows can't name a file: the name would be wrong as soon as something
  was copied in Finder, and "Move X here" would then move something else.
- **The last copy wins.** The shared clipboard is asked first. ced's own list
  answers when the shared one holds no files, can't be read, or hasn't got (or
  couldn't get) this ced's latest copy.
- **ced's own list is never overwritten from outside**, so an older copy is still
  good after pasting something from Finder.
- **Unsaved edits are mentioned, not saved.** A save would run the formatter and
  the plugin hooks, which nobody asked a Copy for.
- Not built: Linux file managers (no common clipboard format), Copy on the
  project's own row (Copy to… takes it), and `⌘V` for files copied elsewhere
  while this ced's last copy was text or nothing.

## Verification

- Full suite with `-race` on the final code: 3,144 app tests listed, no failures,
  and every other package. `go vet` with `GOOS=linux`.
- The scripts are tested against the real pasteboard service, on a private NAMED
  pasteboard: folders, quotes, a line break and Japanese in a name, and text
  copied since.
- Real binary, same private pasteboard: two ticked folders copied in one ced by
  mouse and pasted in another; then two folders and a file put there by a
  separate script as file-id URLs, a form Finder can use, and pasted in ced.
- Not checked: Finder itself, in either direction (N-194). The Linux file was
  tested on macOS only, until CI runs.

## Useful later

- `go build -ldflags "-X …/internal/fileclip.pasteboard=NAME"` gives a real ced on
  a private pasteboard, so it can be driven without touching what the user copied.
- macOS 26 reports `accessBehavior` 2 (always allow) for `osascript`, so reading
  raises no paste prompt here. Reading waits up to 45 s in case one is shown.
- `editor.WriteFileAtomic` is wrong for scratch files: it follows links, creates
  0644 and flushes the drive.
- While this session ran, another one committed `f0a4ca8` (N-193) to the same
  checkout. It is pushed together with this work.

## Next

Closed: None. Declined: None. Raised: N-194.
Deferred: None. Promoted: None. Moved: None.
Updated: None. Full list: `ai_docs/todo/next-list.md`.
