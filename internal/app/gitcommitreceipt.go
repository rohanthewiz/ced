// =============================================================================
// File: internal/app/gitcommitreceipt.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-24
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// gitcommitreceipt.go is the panel that appears for a few seconds after
// a commit lands, naming the hash git just minted and the whole message
// that went with it.
//
// Why anything beyond the status flash: a commit is the one write in
// this editor whose RESULT the user wants to read back. The flash says
// "Commit — done", which answers whether the command worked and nothing
// about what it produced — and the two facts people actually reach for
// next (the hash, to cherry-pick or reference it; the message, to check
// that the trailer landed, that the drafted subject reads right, that
// the body survived the single-line prompt) are precisely the two the
// flash has no room for. Both exist only AFTER git exits, which is why
// this hangs off runGitCmdOK rather than off the prompt that composed
// the message.
//
// Four properties, and each is a house rule this feature inherits
// rather than invents:
//
//   - PASSIVE. It never takes the modal slot. Nobody asked a question,
//     so nothing here may own the keyboard — the hoverdwell argument,
//     and the same reason the arriving `git status` report DECLINES an
//     occupied slot instead of replacing whatever is in it. A modal
//     here would eat the user's next keystroke to make them dismiss a
//     receipt for something they already know happened.
//   - TEMPORARY, AND DISMISSED BY ANYTHING. One-shot timer (the
//     events-only rule: the goroutine posts, it never touches App), and
//     any key or any click closes it early. The keystroke is NOT
//     consumed — same contract as clearing the ghost text, because the
//     panel is chrome the user did not ask for and must never cost them
//     a character. The one exception to the timer is the push receipt
//     (receiptContent.sticky): it carries the remote's pull-request
//     link, which is copied in the browser's own time, so it has NO
//     timer and stays until a key or a click — the "dismissed by
//     anything" half of the rule is all that closes it.
//   - REPORTED, NEVER RE-DERIVED. The hash and message come from `git
//     log -1` on the repository, not from the message string ced sent:
//     hooks rewrite messages, `commit.template` and cleanup rules trim
//     them, and the hash cannot be known any other way. What is on
//     screen is what the repository now holds.
//   - SILENT WHEN IT CANNOT SPEAK. A failed or unreadable `git log`
//     costs the receipt, not the commit — which already succeeded and
//     already flashed. Same silent-degradation contract as the LSP and
//     the formatters.
//
// The panel is shared with the push receipt (gitpushreceipt.go), which
// is the same shape of answer — a git write whose result the user wants
// to read back — with a different title and a different accent line.
// Both go through openGitReceipt so there is one panel, one timer and
// one set of dismissal paths; a second receipt replaces the first rather
// than stacking over it.
//
// A commit receipt also carries a "[ Push <branch>… ]" button, because
// pushing is the step that most often follows a commit and the receipt
// is on screen at exactly that moment. It is a door, not a new verb: the
// click runs openGitPush, the same action behind the git panel's Actions
// "Push <branch>…" row and ≡ Git, so the dialog, its refusals and the
// push receipt that follows are all the existing ones. The panel stays
// passive — the button answers a CLICK only. Keys keep dismissing
// without being consumed (no key could be bound here without breaking
// that), and the keyboard door to the same dialog is the ≡ Git row.
//
// A receipt that offers that button stays up longer (commitReceiptPushFor
// rather than commitReceiptFor): reading the hash and subject is a
// glance, but deciding to push and reaching for the button is a second
// step, and a window sized for the glance made that step a race.
//
// The window is HELD while the pointer rests inside the panel, and
// starts over (a full window) when it leaves. A fixed window
// races the reader: a slow reach for the push button could lose the
// panel under the pointer at the exact moment it was being used.
// Holding is pure bookkeeping on motion the panel already sees —
// nothing is claimed, so motion still reaches the dwell layers beneath
// (noteCommitReceiptPointer). On a sticky push receipt the hold is
// harmless bookkeeping: there is no timer to suspend or re-arm.
//
//	┌──────────────────────────────────────┐
//	│ Committed                    any key │
//	├──────────────────────────────────────┤
//	│ 0123456789abcdef…                    │
//	│                                      │
//	│ feat: add a thing                    │
//	│                                      │
//	│                     [ Push main… ]   │  ← only with a push target
//	└──────────────────────────────────────┘

package app

import (
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/crash"
)

// commitReceiptFor is how long the panel stays up unattended. Long
// enough to read a hash and a subject line without hurrying, short
// enough that a user who looked away does not come back to a box
// sitting over their code — and every gesture they might make on
// returning closes it anyway.
const commitReceiptFor = 7 * time.Second

// commitReceiptPushFor is the unattended window for a commit receipt
// that carries the "[ Push <branch>… ]" button. Pushing is the usual
// next step after a commit, and the user has to read the receipt,
// decide, then move the pointer across the screen to the button — or
// finish a thought in the code first. Roughly three times the plain
// window covers that without leaving a box parked over the code for
// long; every key and click still closes it early, so the extra time
// only ever costs anything to a user who has walked away.
const commitReceiptPushFor = 20 * time.Second

// commitReceiptWidth is the panel's preferred width, clamped to the
// window at draw time. Sized for git's own convention: a 40-character
// hash plus padding, and a message body wrapped near the 72 columns
// commit messages are written to.
const commitReceiptWidth = 72

// commitReceiptMaxLines caps the message body. A commit with a long
// body is exactly the one whose subject and hash still fit at the top,
// so cutting the tail costs the least; the cut is MARKED (capLines),
// because a silently short message reads as a message that was silently
// truncated on the way in — the one wrong thing a receipt could say.
const commitReceiptMaxLines = 12

// commitReceiptFormat asks for the two facts the panel exists to show,
// separated by a newline: the full hash, then the raw message. %B rather
// than %s%n%b so the subject and body arrive exactly as the repository
// stores them, blank separator line included.
const commitReceiptFormat = "%H%n%B"

// gitCommitReceiptEvent carries one finished `git log -1` from the
// background goroutine to the main loop. A non-nil err (or output that
// names no hash) means no panel — see the file header on degrading
// silently.
type gitCommitReceiptEvent struct {
	when time.Time
	out  []byte
	err  error
}

// When satisfies the tcell.Event interface.
func (e *gitCommitReceiptEvent) When() time.Time { return e.when }

// commitReceiptExpireEvent is the one-shot dismissal tick. seq pins it
// to the receipt that scheduled it, so a second commit inside the window
// is not closed early by the first one's timer.
type commitReceiptExpireEvent struct {
	when time.Time
	seq  int
}

// When satisfies the tcell.Event interface.
func (e *commitReceiptExpireEvent) When() time.Time { return e.when }

// Compile-time checks that both really are tcell.Events.
var (
	_ tcell.Event = (*gitCommitReceiptEvent)(nil)
	_ tcell.Event = (*commitReceiptExpireEvent)(nil)
)

// receiptContent is what one receipt SAYS — everything openGitReceipt
// replaces whole. Split from commitReceiptState's bookkeeping (seq, held,
// box) so a new receipt is a single assignment: a field added here can
// never be left over from the previous receipt because some opener
// forgot to reset it.
type receiptContent struct {
	// hash is the full 40-character object name of the commit being
	// reported. Empty for a push receipt, which has no single object to
	// name — see head.
	hash string
	// title is the panel's heading ("Committed", "Pushed"). Empty reads
	// as "Committed" so a state built with only a hash still draws right.
	title string
	// head is the accent line for a receipt that has no hash — for a
	// push, "main → origin/main". Either hash or head non-empty means
	// the panel is open; see headline.
	head string
	// lines is the wrapped, capped message body, ready to draw.
	lines []string
	// pushBranch is the branch the "[ Push <branch>… ]" button names.
	// Empty means no button — a push receipt, a repo without a remote,
	// or a detached HEAD. Captured when the receipt OPENS rather than
	// read per frame: the post-commit status refresh lands while the
	// panel is up, and a button appearing or vanishing mid-window would
	// resize the box under a pointer already on its way to it.
	pushBranch string
	// link is the URL a push leaves the user to visit: the one its
	// remote printed (GitHub's "Create a pull request" link, GitLab's
	// merge-request one), or the one ced composed for Azure DevOps, which
	// prints none (gitprlink.go). Non-empty makes its text in lines
	// clickable and puts "[ Open link ]  [ Copy link ]" on the button
	// row — see gitpushreceipt.go. Never set on a commit receipt, so the
	// two button sets never share the row.
	link string
	// width is the panel's preferred width; 0 means commitReceiptWidth.
	// A push widens it to its longest line so a PR URL stays on ONE row
	// — a link hard-wrapped across two rows is one no terminal can
	// detect and no reader can copy by selecting.
	width int
	// sticky means this receipt has no unattended window at all: no
	// expiry is armed, and only a key or a click closes it. The push
	// receipt sets it — its remote link (a PR to open) is the user's
	// next step, taken at their pace, and a timer racing that step was
	// the bug (see gitpushreceipt.go). False keeps the commit receipt's
	// own timed rule (commitReceiptWindow). It lives on the CONTENT, not
	// the state, so a commit receipt replacing a push one cannot inherit
	// the push's stickiness — the same reason pushBranch and link live
	// here.
	sticky bool
}

// commitReceiptState is the whole feature's state. Empty hash and head
// means closed; there is no separate flag to keep in step with it.
type commitReceiptState struct {
	receiptContent
	// seq counts receipts. A scheduled expiry carries the seq current
	// when it was armed and is ignored unless it still matches — the
	// hoverdwell generation trick, and what makes "commit twice quickly"
	// leave the SECOND receipt up for its full window.
	seq int
	// held is true while the pointer rests inside the panel and the
	// expiry is suspended — no timer for this receipt is live, because
	// entering bumped seq past the one that was armed. Leaving re-arms.
	// Tracked as a flag, rather than re-derived from the pointer, so
	// that only the inside→outside TRANSITION re-arms: every motion
	// outside the box re-arming would push the expiry back forever for a
	// user just moving the mouse over their code.
	held bool
	// box is the rectangle the last draw stamped, so a press inside the
	// panel is swallowed rather than landing in code the user cannot
	// see (the dwell tooltip's contract, for the same reason).
	box struct{ x, y, w, h int }
}

// requestCommitReceipt forks `git log -1` and posts what it finds. It is
// the runGitCmdOK hook armed by gitCommitFiles — a method expression, so
// the plumbing carries a plain func(*App) and nothing about the commit
// path has to know what a receipt is.
//
// Fire-and-forget like every other background git job: a dropped event
// (the screen is shutting down) just means the receipt never appears.
func (a *App) requestCommitReceipt() {
	if a.screen == nil || a.rootDir == "" {
		return
	}
	scr := a.screen
	root := a.rootDir
	go func() {
		defer crash.Recover()
		out, err := gitReadOutput("-C", root,
			"log", "-1", "--no-color", "--format="+commitReceiptFormat)
		postResult(scr, &gitCommitReceiptEvent{when: time.Now(), out: out, err: err})
	}()
}

// handleGitCommitReceipt opens the panel for an arrived report. Main
// loop only.
//
// A modal or the open menu suppresses it entirely rather than being
// drawn under: this layer paints BELOW the overlay layer, so a receipt
// opened now would be invisible for the whole of its window and then
// expire unseen. Suppressing costs nothing the user has not already
// been told — the commit's own flash already said it worked.
func (a *App) handleGitCommitReceipt(e *gitCommitReceiptEvent) {
	if e.err != nil || a.modal != nil || a.menuOpen {
		return
	}
	hash, msg := parseCommitReceipt(string(e.out))
	if hash == "" {
		return
	}
	// Offered under the same condition the git panel's Actions picker
	// lists its "Push <branch>…" row, so the two doors never disagree
	// about whether there is somewhere to push.
	push := ""
	if a.hasGitPushTarget() && a.gitBranch != "" {
		push = a.gitBranch
	}
	a.openGitReceipt("Committed", hash, "", push, commitReceiptBody(msg, commitReceiptWidth-4))
}

// openGitReceipt fills the shared panel and starts its window. Every
// field is written, so whatever receipt was showing is replaced whole —
// a push landing over a commit receipt must not inherit its hash.
// Callers have already applied the modal/menu suppression rule.
//
// pushBranch is taken here, rather than set by the caller afterwards,
// because the window length depends on it (commitReceiptWindow) and the
// timer is armed at the end of this function. Writing it unconditionally
// is also what keeps a push receipt replacing a commit receipt from
// inheriting its button.
func (a *App) openGitReceipt(title, hash, head, pushBranch string, lines []string) {
	a.openReceiptContent(receiptContent{title: title, hash: hash, head: head, pushBranch: pushBranch, lines: lines})
}

// openReceiptContent is openGitReceipt for a caller with more to say than
// its parameters carry — the push receipt's link and width. One
// assignment replaces the content whole (see receiptContent); the window
// is armed last because its length reads the new content.
func (a *App) openReceiptContent(c receiptContent) {
	a.commitReceipt.receiptContent = c
	// A replacement starts with a live timer, so it is not held — even
	// if the pointer happens to sit where the old box was. The next
	// motion inside the new box holds it again.
	a.commitReceipt.held = false
	a.armCommitReceiptExpiry()
}

// headline is the accent line under the title: the commit hash when
// there is one, else the receipt's own head. Empty means closed.
func (s *commitReceiptState) headline() string {
	if s.hash != "" {
		return s.hash
	}
	return s.head
}

// parseCommitReceipt splits `git log -1 --format=%H%n%B` output into the
// hash and the raw message. A body's own trailing newlines are trimmed
// (git always emits at least one) so the panel does not end in blank
// rows it would then have to pay for in height.
func parseCommitReceipt(out string) (hash, msg string) {
	out = strings.TrimLeft(out, "\n")
	hash, msg, _ = strings.Cut(out, "\n")
	hash = strings.TrimSpace(hash)
	// Guard against a format that came back as something other than a
	// hash — an alias in the user's config, a future git. Nothing else
	// downstream would notice, and the panel would confidently show it.
	if !isHexHash(hash) {
		return "", ""
	}
	return hash, strings.TrimRight(msg, "\n")
}

// isHexHash reports whether s looks like an object name: non-empty and
// hex all the way through. Deliberately not length-pinned — git's hash
// is 40 hex characters today and 64 under SHA-256, and a receipt has no
// reason to have an opinion about which repository format it is reading.
func isHexHash(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// commitReceiptBody wraps a raw commit message to the panel's usable
// width and caps it.
//
// Wrapping runs PER SOURCE LINE, and blank lines survive as blanks: a
// commit message's line structure is authored (the subject stands
// alone, paragraphs and bullets are separated on purpose), so flowing
// the whole thing as one blob would run the subject into the body and
// report a message the repository does not hold.
func commitReceiptBody(msg string, width int) []string {
	if width < 1 {
		width = 1
	}
	var out []string
	for _, ln := range strings.Split(msg, "\n") {
		if strings.TrimSpace(ln) == "" {
			// Never lead with a blank: a message whose body begins after
			// the subject already supplies the separator, and a leading
			// one would just be a wasted row.
			if len(out) > 0 {
				out = append(out, "")
			}
			continue
		}
		out = append(out, wrapChatText(ln, width)...)
	}
	if len(out) == 0 {
		out = []string{"(no message)"}
	}
	return capLines(out, commitReceiptMaxLines)
}

// commitReceiptWindow is how long a timed receipt stays up unattended:
// the longer commitReceiptPushFor while it offers a button to act on,
// else commitReceiptFor. Read at every arm — the first one in
// openGitReceipt and the re-arm when the pointer leaves the box — so a
// held-then-released receipt gets its full window back. A sticky
// receipt (the push receipt) never asks: armCommitReceiptExpiry stops
// before scheduling anything for it.
func (a *App) commitReceiptWindow() time.Duration {
	if a.commitReceiptHasButtons() {
		return commitReceiptPushFor
	}
	return commitReceiptFor
}

// armCommitReceiptExpiry schedules the automatic dismissal. One-shot
// timer, no goroutine of its own until it fires, and it POSTS rather
// than mutating — the iron rule for anything running off the main loop.
//
// The seq bump happens even for a sticky receipt, which then returns
// without a timer: the bump is what makes any tick still pending for
// the receipt it REPLACED go stale, so a commit receipt's 20s timer can
// never close the push receipt that took its place. Scheduling nothing
// (rather than a very long timer) keeps the house rule that an idle
// editor holds no standing timers.
func (a *App) armCommitReceiptExpiry() {
	if a.screen == nil {
		return
	}
	a.commitReceipt.seq++
	if a.commitReceipt.sticky {
		return
	}
	seq := a.commitReceipt.seq
	scr := a.screen
	time.AfterFunc(a.commitReceiptWindow(), func() {
		_ = scr.PostEvent(&commitReceiptExpireEvent{when: time.Now(), seq: seq})
	})
}

// handleCommitReceiptExpire closes the panel when the tick that fired
// still belongs to the receipt on screen. A sticky receipt is refused
// outright: none of its ticks exist (armCommitReceiptExpiry schedules
// none), so this is the backstop that makes "time never closes a push
// receipt" hold even if a future arm path forgets the flag.
func (a *App) handleCommitReceiptExpire(e *commitReceiptExpireEvent) {
	if e.seq == a.commitReceipt.seq && !a.commitReceipt.sticky {
		a.closeCommitReceipt()
	}
}

// closeCommitReceipt hides the panel and invalidates any pending
// expiry. Cheap and safe when nothing is open, which is what lets the
// keyboard and mouse paths call it unconditionally.
func (a *App) closeCommitReceipt() {
	a.commitReceipt.receiptContent = receiptContent{}
	a.commitReceipt.box = struct{ x, y, w, h int }{}
	a.commitReceipt.held = false
	a.commitReceipt.seq++
}

// noteCommitReceiptPointer holds the receipt's expiry while the pointer
// is inside the drawn panel and re-arms it, for a full window, when the
// pointer leaves. Called for every mouse event before routing; never
// claims one.
//
//	enter (motion inside, not held)  → held, seq++ (pending tick goes stale)
//	move inside / move outside       → nothing
//	leave (motion outside, held)     → not held, armCommitReceiptExpiry
//
// Presses are left to handleMouse's own receipt branch, which closes
// the panel anyway. The wheel counts as a pointer report: its position
// is where the pointer is, and scrolling with the pointer over the
// panel is still "resting on it".
//
// The re-arm needs the terminal to report the leave. Motion tracking
// reports every cell crossed, and the panel is centered with window
// around it, so a pointer leaving the box crosses outside cells first;
// a terminal without motion reports never holds in the first place.
func (a *App) noteCommitReceiptPointer(x, y int, btn tcell.ButtonMask) {
	if !a.commitReceiptOpen() || btn&(tcell.Button1|tcell.Button2|tcell.Button3) != 0 {
		return
	}
	inside := a.commitReceiptContains(x, y)
	switch {
	case inside && !a.commitReceipt.held:
		a.commitReceipt.held = true
		// The seq bump is the cancel: the tick already scheduled will
		// carry the old seq and handleCommitReceiptExpire drops it.
		a.commitReceipt.seq++
	case !inside && a.commitReceipt.held:
		a.commitReceipt.held = false
		a.armCommitReceiptExpiry()
	}
}

// commitReceiptOpen reports whether the panel is up.
func (a *App) commitReceiptOpen() bool { return a.commitReceipt.headline() != "" }

// commitReceiptContains reports whether a screen cell is inside the
// drawn panel, using the rect the last draw stamped.
func (a *App) commitReceiptContains(x, y int) bool {
	b := a.commitReceipt.box
	return b.w > 0 && b.h > 0 && x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h
}

// commitReceiptRect measures and centers the panel. Rows:
//
//	0        top border
//	1        title — "Committed            any key" (or "Pushed")
//	2        divider
//	3        the headline — the hash, or a push's "main → origin/main"
//	4        blank
//	5..5+n-1 the message (or git push's output)
//	5+n      blank
//	6+n      the button row, right-aligned — "[ Push main… ]" on a
//	         commit receipt, "[ Open link ]  [ Copy link ]" on a push
//	         that has a link; absent when there is neither
//	6+n/7+n  bottom border
func (a *App) commitReceiptRect() (x, y, w, h int) {
	w = commitReceiptWidth
	if a.commitReceipt.width > 0 {
		w = a.commitReceipt.width
	}
	if w > a.width {
		w = a.width
	}
	h = len(a.commitReceipt.lines) + 7
	if a.commitReceiptHasButtons() {
		h++
	}
	return a.centeredRect(w, h)
}

// commitReceiptHasButtons reports whether the receipt reserves its
// button row. One predicate for the height, the window length and the
// draw, so the three can never disagree about whether the row exists.
func (a *App) commitReceiptHasButtons() bool {
	return a.commitReceipt.pushBranch != "" || a.commitReceipt.link != ""
}

// commitReceiptPushLabel is the button's text. The branch is named for
// the same reason the Actions row names it: a bare "Push" next to a
// commit hash would leave the reader guessing which ref moves.
func (a *App) commitReceiptPushLabel() string {
	return "[ Push " + a.commitReceipt.pushBranch + "… ]"
}

// commitReceiptPushBtn is the ONE geometry for the push button, read by
// both draw and the press handler (the btnRect house rule). ok is false
// when the receipt offers no push, or the window is too narrow for the
// label to fit inside the border — a clipped button would be a target
// whose text lies about where it ends.
func (a *App) commitReceiptPushBtn() (b btnRect, ok bool) {
	if !a.commitReceiptOpen() || a.commitReceipt.pushBranch == "" {
		return btnRect{}, false
	}
	mx, my, mw, mh := a.commitReceiptRect()
	label := a.commitReceiptPushLabel()
	w := runeLen(label)
	if w > mw-4 {
		return btnRect{}, false
	}
	// Right-aligned, two cells in from the border to match the body's
	// left inset; the row is the one directly above the bottom border.
	return btnRect{x: mx + mw - 2 - w, y: my + mh - 2, w: w}, true
}

// commitReceiptPushHit reports whether a screen cell is on the push
// button. False whenever the button is not offered or not drawn.
func (a *App) commitReceiptPushHit(x, y int) bool {
	b, ok := a.commitReceiptPushBtn()
	return ok && b.contains(x, y)
}

// drawCommitReceipt paints the panel. Called unconditionally from draw,
// because this is also what clears the stamped rect when nothing is
// showing — a box left over from the last frame would swallow presses
// over a region that no longer has a panel in it.
func (a *App) drawCommitReceipt() {
	if !a.commitReceiptOpen() {
		a.commitReceipt.box = struct{ x, y, w, h int }{}
		return
	}
	mx, my, mw, mh := a.commitReceiptRect()
	a.commitReceipt.box = struct{ x, y, w, h int }{mx, my, mw, mh}

	c := a.chrome()
	fillRect(a.screen, mx, my, mw, mh, c.bgSt)
	drawBorder(a.screen, mx, my, mw, mh, c.border)
	drawHDivider(a.screen, mx, my+2, mw, c.border)
	title := a.commitReceipt.title
	if title == "" {
		title = "Committed"
	}
	drawAt(a.screen, mx+1, my+1, " "+title, c.title)
	// The hint says what dismisses this, not "esc" — the frame every
	// MODAL draws promises a keystroke you must spend, and this one
	// costs nothing: whatever you press next both closes the panel and
	// does what it always did.
	hint := "any key "
	drawAt(a.screen, mx+mw-1-runeLen(hint), my+1, hint, c.muted)

	// The hash gets the accent, because it is the fact that exists
	// nowhere else on screen and the one a reader is most likely to be
	// copying by eye.
	drawAt(a.screen, mx+2, my+3, elide(a.commitReceipt.headline(), mw-4), c.title)
	for i, ln := range a.commitReceipt.lines {
		drawAt(a.screen, mx+2, my+5+i, elide(ln, mw-4), c.body)
	}
	// The link's text again, over the plain row: accent and underlined, so
	// what can be clicked looks it.
	linkSt := tcell.StyleDefault.Background(c.bg).Foreground(a.theme.Accent).Underline(true)
	for _, l := range a.commitReceiptLinkText() {
		drawAt(a.screen, l.x, l.y, l.text, linkSt)
	}
	// Accent, unfocused: it is a link the pointer can take, not a
	// default the keyboard would fire — nothing here owns the keyboard.
	if b, ok := a.commitReceiptPushBtn(); ok {
		drawButton(a.screen, b.x, b.y, a.commitReceiptPushLabel(), c.bg, a.theme.Accent, false)
	}
	if open, cp, ok := a.commitReceiptLinkBtns(); ok {
		drawButton(a.screen, open.x, open.y, receiptOpenLinkLabel, c.bg, a.theme.Accent, false)
		drawButton(a.screen, cp.x, cp.y, receiptCopyLinkLabel, c.bg, a.theme.Accent, false)
	}
}
