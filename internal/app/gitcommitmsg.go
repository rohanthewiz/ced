// =============================================================================
// File: internal/app/gitcommitmsg.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// gitcommitmsg.go is the git panel's commit surface: committing the
// files you ticked (not just whatever happens to be in the index), and
// asking the CURRENT chat agent to draft the message for exactly those
// files.
//
// The two halves are deliberately separable — the commit prompt works
// with no agent installed, and a suggestion is only ever a pre-filled
// message the user can edit or discard. Nothing commits without an
// explicit Enter on the prompt.
//
// House patterns in play:
//
//   - Async git (gitcmd.go's rule): the diff for the agent is collected
//     off-loop and arrives as a gitCommitDiffEvent; the commit itself
//     goes through runGitCmdSeq so stage-then-commit is one gesture,
//     one flash, one failure modal.
//   - The chat panel is the ONE agent surface (copilot_chat.go's rule):
//     a suggestion is a normal visible turn in the panel, not a hidden
//     side-channel session. The user watches it stream, can stop it,
//     and the request stays in the transcript afterwards as the record
//     of what the message was drafted from.
//   - Answers are claimed by generation + transcript position, the same
//     staleness discipline as every other chat result: a suggestion
//     that outlives its connection (or its turn) is dropped, never
//     applied to whatever text happens to be trailing.

package app

import (
	"os"
	"strings"
	"time"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/userconfig"
)

const (
	// commitDiffMaxBytes caps what the agent is shown. A commit message
	// comes from the SHAPE of a change, which the stat plus the first
	// pages of patch already carry; feeding a 500KB refactor costs
	// premium requests to describe what the truncated head said.
	commitDiffMaxBytes = 32 << 10

	// commitNewFileMaxBytes caps ONE untracked file's contents. New
	// files have no diff at all, so their text is what tells the agent
	// what was added — but a vendored blob shouldn't eat the budget.
	commitNewFileMaxBytes = 4 << 10

	// commitSubjectMaxRunes trims a runaway suggestion. The prompt asks
	// for a subject line; an agent that answers with a paragraph gets
	// its first line clipped rather than overflowing the input field.
	commitSubjectMaxRunes = 120

	// commitTrailerChipWidth reserves the row for the WIDER of the chip's
	// two labels, so toggling it never moves the target under the pointer
	// (promptExtra's rule).
	commitTrailerChipWidth = 14 // len("[trailer: off]")
)

// -----------------------------------------------------------------------------
// Committing the panel's selection
// -----------------------------------------------------------------------------

// gitCommitLabel names what a commit will touch: the target set when
// the panel has one, "staged changes" when the caller means the index.
// One helper so the picker row, the prompt title, and the flash can't
// drift into three different descriptions of the same commit.
func gitCommitLabel(files []gitPanelFile) string {
	if len(files) == 0 {
		return "staged changes"
	}
	return gitPanelTargetLabel(files)
}

// commitScope is what one commit prompt will commit. It exists so the
// prompt, the ✦ draft round trip (gitCommitDiffEvent → commitSuggestReq
// → the reopened prompt) and the final git command all carry ONE answer
// to "commit what?", instead of each re-deriving it:
//
//	files set, all false  the panel's targets — stage them, commit them
//	                      (gitCommitFiles' pathspec form)
//	files nil, all false  the index as it stands ("Commit staged")
//	all true              every change under the project folder
//	                      (gitcommitall.go); files is then the list the
//	                      prompt counted and the agent is shown, NOT the
//	                      commit's pathspec — the folder is
//
// A value type: it is captured by closures and copied onto events, and
// nothing may mutate a scope another surface is still holding.
type commitScope struct {
	files []gitPanelFile
	all   bool
}

// label names the scope in the prompt title, the chat ask and the
// "nothing to describe" flash — one phrasing per scope, the
// gitCommitLabel rule extended to the "all" form.
func (s commitScope) label() string {
	if s.all {
		return "all changes (" + plural(len(s.files), "file", "files") + ")"
	}
	return gitCommitLabel(s.files)
}

// openCommitPrompt asks for the message and commits on Enter — the
// entry point for a message the user is going to TYPE. initial
// pre-fills the field (empty from every caller here; see
// openCommitPromptDraft for the agent's). promptModal rejects an empty
// submit, so there's no empty-message guard here.
func (a *App) openCommitPrompt(files []gitPanelFile, initial string) {
	a.openCommitPromptWith(commitScope{files: files}, initial, false, a.commitTrailer)
}

// openCommitPromptDraft is the same prompt over a message the AGENT
// wrote. Two things follow from that and from nothing else: the commit
// carries the Co-Authored-By trailer, and the chip that switches it off
// is on the row — a machine drafted this sentence, and the prompt is
// where that fact is still true and still visible.
//
// trailer is the decision carried through the round trip
// (commitSuggestReq), not a fresh read of the preference: a user who
// switched the chip off and then asked for a re-draft has already
// answered this question.
func (a *App) openCommitPromptDraft(files []gitPanelFile, draft string, trailer bool) {
	a.openCommitPromptWith(commitScope{files: files}, draft, true, trailer)
}

// openCommitPromptWith is the shared body. scope is what Enter commits
// (commitScope); drafted says whether the message came from the agent;
// trailer is the attribution decision for THIS commit.
//
// The ✦ AI button sits on the button row of every commit prompt in a
// repository. It is the survey's terminal state (gitpanelwalk.go): the
// walk ends on this field, and "have it drafted" has to be one click
// from here — a reviewer who has just read seven diffs should not have
// to close the prompt and go back to a picker to ask for the sentence
// describing them. It does not submit; it swaps the modal for a request
// whose answer reopens this same prompt pre-filled
// (chatCommitSuggestDone).
//
// AGENT AVAILABILITY IS A REASON, NOT A GATE. The button used to appear
// only while canSuggestCommitMsg held, which meant a machine whose
// configured agent binary wasn't installed showed a commit prompt with
// no AI affordance and nothing to explain the absence — the dead end the
// menuCopilotAuth rule exists to forbid. It is now always on the row and
// says why when it can't ask (commitDraftBlockedReason), which is also
// the only honest arrangement for a verdict that is DISCOVERED by
// trying: an agent nobody has started yet is not yet known to be
// missing.
func (a *App) openCommitPromptWith(scope commitScope, initial string, drafted, trailer bool) {
	title := "Commit " + scope.label()
	// Captured by the closures below, so the chip, the ✦ re-draft and
	// the commit all read ONE value — and it is a per-invocation copy:
	// the chip qualifies this commit and never writes the preference
	// back (the ≡ Git toggle is what changes the default).
	trailerOn := trailer
	commit := func(app *App, msg string) {
		if drafted && trailerOn {
			msg = commitMsgWithTrailer(msg, commitTrailerLine(app.chatAgent()))
		}
		app.gitCommitScope(scope, msg)
	}
	if !a.canSuggestCommitMsg() {
		a.openPrompt(title, "message", initial, commit)
		return
	}
	// extras[0] holds the right edge (promptExtra), so the ✦ button
	// sits in the same place whether or not the chip is beside it.
	//
	// ✦ (U+2726), not the ✨ the roadmap sketched: drawAt advances one
	// CELL per rune, and U+2728 is East-Asian-Wide — it would render two
	// cells wide and shift the rest of the button row right by one,
	// through the modal's border. Every glyph ced draws is narrow for
	// this reason.
	extras := []promptExtra{{
		label: func(*App) string { return "[ ✦ AI ]" },
		width: runeLen("[ ✦ AI ]"),
		key:   'a',
		run: func(app *App) {
			// Checked BEFORE the modal closes: a refusal must not cost
			// the user the message they had already started typing.
			if why := app.commitDraftBlockedReason(); why != "" {
				app.flash(why)
				return
			}
			app.closeModal()
			app.suggestCommitFor(scope, trailerOn)
		},
	}}
	// The chip appears only where it tells the truth: on a drafted
	// message, from an agent ced can name in a trailer. On a message the
	// user typed there is nothing to attribute, and a chip reading
	// "trailer: on" over a hand-written commit would be a lie the user
	// couldn't act on.
	if drafted && commitTrailerLine(a.chatAgent()) != "" {
		extras = append(extras, promptExtra{
			label: func(*App) string { return commitTrailerChipLabel(trailerOn) },
			width: commitTrailerChipWidth,
			key:   't',
			run:   func(*App) { trailerOn = !trailerOn },
		})
	}
	a.openPromptExtras(title, commitPromptHint, initial, extras, commit)
}

// commitPromptHint is the prompt's subtitle. It names the ✦ chord
// because the modal owns the keyboard: the ≡ menu — where every other
// keyboard twin in this editor is discovered — is unreachable from
// inside a prompt, so the hint row is the only place the chord can be
// advertised. Kept short enough to fit promptModalWidth unwidened, since
// the hint is drawn before extras decide whether the box grows.
const commitPromptHint = "message   ·   alt+a = ✦ AI draft"

// commitTrailerChipLabel spells the state in words rather than a tick:
// the chip is small, and "on"/"off" needs no glyph decoding and no
// color the theme could flatten.
func commitTrailerChipLabel(on bool) string {
	if on {
		return "[trailer: on]"
	}
	return "[trailer: off]"
}

// commitTrailerLine is the Co-Authored-By line crediting def, or "" for
// an agent with no identity to credit (chatAgentDef.coAuthorEmail).
// Git's trailer block is case-insensitive; this is the spelling GitHub
// documents and the one already in this repository's log.
func commitTrailerLine(def chatAgentDef) string {
	if def.coAuthorEmail == "" || def.name == "" {
		return ""
	}
	return "Co-Authored-By: " + def.name + " <" + def.coAuthorEmail + ">"
}

// commitMsgWithTrailer appends trailer as its own paragraph — git reads
// a trailer block only after a blank line, and the subject is one line
// by construction (commitSubject), so there is never a body to push it
// away from.
//
// Idempotent on purpose: the message survives a round trip through the
// prompt (draft → edit → ✦ re-draft → commit), and an agent that echoes
// a trailer it saw in the diff must not produce two.
func commitMsgWithTrailer(msg, trailer string) string {
	if trailer == "" {
		return msg
	}
	if strings.Contains(msg, trailer) {
		return msg
	}
	return strings.TrimRight(msg, "\n") + "\n\n" + trailer
}

// commitTrailerToggleLabel names the ≡ Git row for its current
// direction, the house toggle-label idiom.
func (a *App) commitTrailerToggleLabel() string {
	if a.commitTrailer {
		return "AI commit trailer: on"
	}
	return "AI commit trailer: off"
}

// menuToggleCommitTrailer flips the drafted-commit attribution default
// from the ≡ menu, and persists it. The chip on the prompt is the
// per-commit override; this is the preference it starts from.
func (a *App) menuToggleCommitTrailer() {
	a.closeMenu()
	a.commitTrailer = !a.commitTrailer
	a.flash(a.commitTrailerToggleLabel())
	if err := userconfig.SaveCommitMsgTrailer(userconfig.DefaultPath(), a.commitTrailer); err != nil {
		a.flash("config: " + err.Error())
	}
}

// gitCommitFiles commits the given targets, or the index when there are
// none. The target form stages first (`add` then `commit -- paths`)
// because the panel's selection is a work-tree statement — "commit
// these files" has to include the edits sitting outside the index, or
// the row would silently commit a stale version. Pathspec-limited
// commit leaves anything else already staged alone, which is what makes
// the row safe to use on a half-staged tree.
//
// Both spellings arm the commit receipt (gitcommitreceipt.go) as their
// success hook, and this function and its "all" sibling (gitCommitAll,
// right below) are the only places that do — every commit in the editor
// comes through gitCommitScope into one of the two, so a new commit
// surface gets the receipt for free rather than having to remember it.
// The hook is a method expression: the git plumbing carries a plain
// func(*App) and knows nothing about what a receipt is.
func (a *App) gitCommitFiles(files []gitPanelFile, msg string) {
	if len(files) == 0 {
		a.runGitCmdOK("Commit", (*App).requestCommitReceipt, "commit", "-m", msg)
		return
	}
	what := gitPanelTargetLabel(files)
	paths := gitPanelPaths(files)
	a.runGitCmdSeqOK("Commit "+what, (*App).requestCommitReceipt, [][]string{
		append([]string{"add", "--"}, paths...),
		append([]string{"commit", "-m", msg, "--"}, paths...),
	})
}

// gitCommitScope is the one door a commit prompt submits through: it
// routes a scope to the git spelling that commits exactly that.
func (a *App) gitCommitScope(scope commitScope, msg string) {
	if scope.all {
		a.gitCommitAll(msg)
		return
	}
	a.gitCommitFiles(scope.files, msg)
}

// gitCommitAll commits every change under the project folder: `add -A`
// then `commit`, both limited to the folder, as ONE sequence (one flash,
// one failure modal, the receipt on success — gitCommitFiles' terms).
//
// The pathspec is the FOLDER, not the list of files the prompt counted,
// and that is the point of a separate spelling:
//
//   - A staged rename is listed under its new path only
//     (gitPanelFilesFrom), so a per-file commit would record the new
//     file and leave the old one's deletion behind in the index. The
//     folder covers both halves.
//   - A file that changed after the prompt opened (an agent in the next
//     pane, a formatter landing) is still "all changes" when Enter is
//     pressed; a list frozen at open would silently skip it.
//   - The folder, not the repository: the panel reviews the project ced
//     has open (loadGitStatusFiles' rule), so in a monorepo opened on a
//     subfolder, "all" never sweeps in a sibling project's work — and
//     `commit -- <folder>` leaves anything staged outside it staged.
//
// `-A` (not `add .`) is what makes deletions part of "all": a removed
// file is a change, and committing around it would leave the tree dirty
// after a commit that promised everything.
func (a *App) gitCommitAll(msg string) {
	root := a.rootDir
	a.runGitCmdSeqOK("Commit all changes", (*App).requestCommitReceipt, [][]string{
		{"add", "-A", "--", root},
		{"commit", "-m", msg, "--", root},
	})
}

// -----------------------------------------------------------------------------
// Asking the agent
// -----------------------------------------------------------------------------

// commitSuggestReq is the in-flight "draft me a commit message" turn.
// It remembers what the message is FOR (so the prompt commits the same
// set the diff came from), which connection generation asked (a torn
// down connection's answer is not ours), and where the transcript stood
// at send time — the answer is whatever agent prose appears after that
// mark, never an older message that happens to be trailing.
type commitSuggestReq struct {
	files []gitPanelFile
	seq   int
	mark  int

	// all is commitScope.all riding the round trip: a draft asked from
	// the commit-all prompt must reopen as a commit-all prompt, not as a
	// commit of the file list the agent happened to be shown.
	all bool

	// trailer is the attribution decision the prompt will reopen with.
	// It travels WITH the request, like files, so a user who switched
	// the chip off and then asked for another draft is not asked again
	// — the round trip through the agent is not a new commit.
	trailer bool
}

// gitCommitDiffEvent carries a collected diff from the goroutine that
// forked git to the main loop, which is the only place App.chat may be
// touched.
type gitCommitDiffEvent struct {
	when    time.Time
	files   []gitPanelFile
	diff    string
	trailer bool // carried through to commitSuggestReq — see there
	all     bool // commitScope.all, carried through likewise
}

// scope reassembles the commitScope the request was made for.
func (e *gitCommitDiffEvent) scope() commitScope {
	return commitScope{files: e.files, all: e.all}
}

// When satisfies the tcell.Event interface.
func (e *gitCommitDiffEvent) When() time.Time { return e.when }

// canSuggestCommitMsg reports whether asking an agent for a message is
// MEANINGFUL here, which is only a question about the repository: there
// is no message to draft for a directory git knows nothing about.
//
// Agent availability is deliberately absent. It belongs to
// commitDraftBlockedReason, which is consulted when the affordance is
// USED, because the two answers are different things to say: "there is
// nothing here to describe" hides a row, while "the agent you configured
// isn't installed" has to be said out loud (the menuCopilotAuth rule).
// Folding the second into this predicate is what left a commit prompt
// with no AI button and no explanation on a machine missing the binary.
func (a *App) canSuggestCommitMsg() bool {
	return a.gitIsRepo
}

// commitDraftBlockedReason explains why the ✦ button cannot ask right
// now, "" when it can. Callers check it BEFORE closing the prompt — a
// refusal must not cost the user the message they had already typed.
//
// It starts the agent as a side effect, which is what makes the answer
// honest: a missing binary is only discovered by trying (chatEnsureStarted
// is idempotent and returns before spawning anything once a verdict
// exists).
func (a *App) commitDraftBlockedReason() string {
	a.chatEnsureStarted()
	if why := a.chatUnavailableReason(); why != "" {
		return why
	}
	if a.chat.turnActive {
		return a.chatAgent().name + " is answering — ⏹ to stop it first"
	}
	// A message already queued behind the start: refusing here, before
	// the prompt closes, keeps both the user's queued message and the
	// text they had typed into this prompt (N-097).
	if why := a.chatQueueBusyReason(); why != "" {
		return why
	}
	return ""
}

// hasSuggestableCommit gates the ≡ row: a repository, plus something to
// describe — the panel's selection, or the index. Without either there is
// no change to draft a message for. Like the prompt's button it does NOT
// consult the agent: the row is the keyboard twin of that button, and a
// row that vanishes when a binary is missing is a dead end rather than an
// answer.
func (a *App) hasSuggestableCommit() bool {
	return a.canSuggestCommitMsg() && (len(a.gitPanelTargets()) > 0 || a.gitHasStaged)
}

// menuGitSuggestCommit is the ≡ / command-palette entry point. It takes
// the same targets the panel's Actions row would, so both surfaces
// describe the same change.
func (a *App) menuGitSuggestCommit() {
	a.closeMenu()
	a.gitPanelSuggestCommit(a.gitPanelTargets(), a.commitTrailer)
}

// gitPanelSuggestCommit opens the chat panel, collects the diff for the
// targets off-loop, and lets handleGitCommitDiff send the turn. The
// panel opens FIRST so the user sees where the answer is coming from —
// a request that streams into a hidden panel looks like a hang.
// trailer is the attribution the prompt will open with — the preference
// from every entry point except the prompt's own ✦ button, which passes
// the chip's current value instead (openCommitPromptWith).
func (a *App) gitPanelSuggestCommit(files []gitPanelFile, trailer bool) {
	a.suggestCommitFor(commitScope{files: files}, trailer)
}

// suggestCommitFor is gitPanelSuggestCommit for any commitScope — the
// commit prompt's ✦ button calls it directly, so a draft asked from the
// commit-all prompt comes back to a commit-all prompt. The diff is
// always collected for scope.files (for "all", the list the prompt
// counted): the agent describes what the user was shown.
func (a *App) suggestCommitFor(scope commitScope, trailer bool) {
	if !a.gitIsRepo {
		return
	}
	if a.chat.turnActive {
		a.flash(a.chatAgent().name + " is answering — ⏹ to stop it first")
		return
	}
	a.chatOpenPanel() // flashes its own reason when unavailable
	if a.chat.dead || !a.chatAgentEnabled() {
		return
	}
	if why := a.chatQueueBusyReason(); why != "" {
		a.flash(why)
		return
	}
	if a.screen == nil || a.rootDir == "" {
		return
	}
	a.flash("Asking " + a.chatAgent().name + " for a commit message…")
	scr := a.screen
	root := a.rootDir
	// Copied before the goroutine: the slice is the caller's, and the
	// event must describe the scope as it was when the user asked.
	targets := append([]gitPanelFile(nil), scope.files...)
	all := scope.all
	go func() {
		defer crash.Recover()
		diff := loadCommitDiff(root, targets)
		postResult(scr, &gitCommitDiffEvent{when: time.Now(), files: targets, diff: diff, trailer: trailer, all: all})
	}()
}

// handleGitCommitDiff turns a collected diff into a chat turn. Runs on
// the main loop only. The transcript gets a short human-readable ask
// (not the whole diff — the panel is a narrow strip), while the wire
// prompt carries the patch; the pending request is what ties the
// eventual answer back to this commit.
func (a *App) handleGitCommitDiff(e *gitCommitDiffEvent) {
	if strings.TrimSpace(e.diff) == "" {
		a.flash("Nothing to describe — no diff for " + e.scope().label())
		return
	}
	// Re-checked here, not only at the ask: the diff comes back from a
	// fork, and the user may have sent a composer message into the
	// queue in between. Before the echo, so a refused ask leaves no
	// "Suggest a commit message" line with nothing behind it.
	if why := a.chatQueueBusyReason(); why != "" {
		a.flash(why)
		return
	}
	a.chatAppendMsg(chatMsg{
		role: chatRoleUser,
		text: "Suggest a commit message for " + e.scope().label(),
	})
	switch {
	case a.chatReady():
		a.chat.commitSuggest = &commitSuggestReq{
			files:   e.files,
			seq:     a.chat.connSeq,
			mark:    len(a.chat.msgs),
			trailer: e.trailer,
			all:     e.all,
		}
		a.chatSendPrompt(commitSuggestPrompt(e.files, e.diff))
	case a.chat.starting:
		// The handshake is still in flight. Queue like the composer
		// does, and claim the answer exactly as the ready branch does.
		//
		// This is the COMMON path, not a corner: the ✦ button starts
		// the agent (commitDraftBlockedReason) and forks `git diff` in
		// the same gesture, and the diff is back in milliseconds while
		// the ACP handshake takes seconds. Queuing without a pending
		// request meant the first draft after launch only ever landed
		// in the transcript and the commit prompt never came back.
		//
		// The generation IS nameable here: connSeq moves only in
		// chatDisconnect, and the in-flight start was launched under
		// the current value (chatEnsureStarted captures it, and
		// handleChatReady drops a mismatch) — so the queued send that
		// handleChatReady flushes runs under this same seq. A start
		// that fails instead goes through chatDisconnect, which drops
		// the request with the connection.
		//
		//   ✦ ──► chatEnsureStarted (starting, seq N)
		//    └──► git diff ──► here: queue + claim{seq N, mark}
		//                ready(seq N) ──► queued send ──► turn done(seq N)
		//                                                └──► prompt reopens
		//
		// The mark is taken AFTER the "starting" note so only the
		// agent's prose is read back as the draft.
		a.chat.queuedPrompt = commitSuggestPrompt(e.files, e.diff)
		a.chatAppendMsg(chatMsg{role: chatRoleInfo, text: "starting " + a.chatAgent().name + " chat — the request will send shortly"})
		a.chat.commitSuggest = &commitSuggestReq{
			files:   e.files,
			seq:     a.chat.connSeq,
			mark:    len(a.chat.msgs),
			trailer: e.trailer,
			all:     e.all,
		}
	default:
		a.chatAppendMsg(chatMsg{role: chatRoleInfo, text: a.chatAgent().name + " chat is not running — " + chatAgentRetryHint + " to restart"})
	}
}

// commitSuggestPrompt is the wire prompt. It over-specifies the output
// shape on purpose: the message lands in a SINGLE-LINE input field, so
// a chatty answer ("Here's a good commit message:") or a fenced block
// would have to be stripped back off by commitSubject anyway. Asking
// for one bare line is cheaper and more reliable than parsing prose.
func commitSuggestPrompt(files []gitPanelFile, diff string) string {
	var b strings.Builder
	b.WriteString("Write a git commit message for the change below.\n")
	b.WriteString("Answer with ONLY the commit subject: one line, imperative mood ")
	b.WriteString("(\"Add\", \"Fix\", \"Move\"), at most 72 characters, no quotes, ")
	b.WriteString("no code fences, no explanation, no trailing period.\n")
	if len(files) > 0 {
		b.WriteString("\nFiles:\n")
		for _, f := range files {
			b.WriteString("- " + f.Rel + " (" + strings.TrimSpace(f.Code) + ")\n")
		}
	}
	b.WriteString("\nDiff:\n```diff\n")
	b.WriteString(diff)
	if !strings.HasSuffix(diff, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("```\n")
	return b.String()
}

// loadCommitDiff assembles what the agent is shown. `diff HEAD` so the
// staged and unstaged halves of a file arrive as ONE change — the panel
// row is one file to the user, and a message drafted from half of it
// would describe half the commit. Untracked targets have no diff at
// all, so their contents are appended under a marker; without that, a
// commit that is entirely new files reads to the agent as an empty
// change. Best-effort throughout (gitstatus.go's rule): git failures
// yield whatever was gathered, and an empty result is reported by the
// caller as "nothing to describe" rather than an error modal.
func loadCommitDiff(rootDir string, files []gitPanelFile) string {
	var parts []string

	tracked := gitPanelFilter(files, gitPanelTracked)
	if len(files) == 0 || len(tracked) > 0 {
		args := []string{"-C", rootDir, "diff", "--no-color", "--stat", "--patch"}
		if len(files) == 0 {
			args = append(args, "--cached")
		} else {
			args = append(args, "HEAD", "--")
			args = append(args, gitPanelPaths(tracked)...)
		}
		out, err := gitReadOutput(args...)
		if err != nil && len(files) > 0 {
			// No HEAD yet (unborn branch): every tracked path is new,
			// so compare against the index instead of a commit that
			// doesn't exist.
			retry := []string{"-C", rootDir, "diff", "--no-color", "--stat", "--patch", "--"}
			retry = append(retry, gitPanelPaths(tracked)...)
			out, _ = gitReadOutput(retry...)
		}
		if s := strings.TrimRight(string(out), "\n"); s != "" {
			parts = append(parts, s)
		}
	}

	for _, f := range gitPanelFilter(files, func(f gitPanelFile) bool {
		return !gitPanelTracked(f) && gitPanelOnDisk(f)
	}) {
		body, err := os.ReadFile(f.Path)
		if err != nil {
			continue
		}
		text := truncateAtLine(string(body), commitNewFileMaxBytes)
		parts = append(parts, "--- new file: "+f.Rel+" ---\n"+strings.TrimRight(text, "\n"))
	}

	return truncateAtLine(strings.Join(parts, "\n\n"), commitDiffMaxBytes)
}

// -----------------------------------------------------------------------------
// Claiming the answer
// -----------------------------------------------------------------------------

// chatCommitSuggestDone is handleChatTurnDone's tail: if this turn was a
// commit-message request, lift the draft out of the transcript and open
// the commit prompt with it. Returns having consumed the request either
// way — a suggestion is for the turn that asked, and re-using it on a
// later answer would put an unrelated sentence in a commit.
func (a *App) chatCommitSuggestDone(e *chatTurnDoneEvent) {
	req := a.chat.commitSuggest
	if req == nil || req.seq != a.chat.connSeq {
		return
	}
	a.chat.commitSuggest = nil
	text, ok := a.chatDraftText(e, req.mark, "commit message")
	if !ok {
		return
	}
	subject := commitSubject(text)
	if subject == "" {
		a.flash("No commit message suggested")
		return
	}
	// Never steal the modal slot from a permission prompt the agent is
	// blocked on — that request has to be answered for anything to
	// proceed. The draft stays readable in the transcript.
	if a.chat.permModal != nil || len(a.chat.permQueue) > 0 {
		a.flash("Commit message suggested — see the chat panel")
		return
	}
	// Reopened through the scope, not openCommitPromptDraft's file form,
	// so a commit-all request comes back as a commit-all prompt.
	a.openCommitPromptWith(commitScope{files: req.files, all: req.all}, subject, true, req.trailer)
}

// chatDraftText is the answer to a turn that asked for a draft, or false when
// the turn didn't give one. what names the draft for the flash that says so.
//
// A failure has to be told from an answer here, because what comes back goes into
// a field one Enter away from being committed, or saved as a note. The protocol
// doesn't always help: Copilot's server ends a turn it could not run (a used-up
// quota, say) like any other, with "Error: You have exceeded your monthly quota"
// as the agent's words.
func (a *App) chatDraftText(e *chatTurnDoneEvent, mark int, what string) (string, bool) {
	if e.err != nil || e.stopReason == "cancelled" {
		return "", false // handleChatTurnDone already wrote the reason
	}
	if e.stopReason == "refusal" {
		a.flash("No " + what + " — " + a.chatAgent().name + " declined, see the chat panel")
		return "", false
	}
	text := a.chatAgentTextSince(mark)
	if why := agentErrorText(text); why != "" {
		a.flash("No " + what + " — " + a.chatAgent().name + ": " + why)
		return "", false
	}
	return text, true
}

// agentErrorText is the reason in an answer that is an error message instead of
// an answer, "" for any other. Only the two spellings agents are known to use at
// the very start of one: a draft is asked for in the imperative ("Fix the
// error"), so it doesn't begin with either.
func agentErrorText(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	why, ok := strings.CutPrefix(line, "Error:")
	if !ok {
		if why, ok = strings.CutPrefix(line, "API Error:"); !ok {
			return ""
		}
	}
	// The request's number is for a support ticket; the transcript has it.
	why, _, _ = strings.Cut(why, " (Request ID")
	if why = strings.TrimSpace(why); why == "" {
		return "an error, see the chat panel"
	}
	return why
}

// chatAgentTextSince returns the agent prose written after transcript
// position mark, newest message last. Position, not "the last message",
// because a turn can end with a tool note; and a trim (chatAppendMsg's
// cap) shifts every index, which the clamp absorbs by returning
// nothing rather than someone else's text.
func (a *App) chatAgentTextSince(mark int) string {
	if mark < 0 || mark > len(a.chat.msgs) {
		return ""
	}
	var parts []string
	for _, m := range a.chat.msgs[mark:] {
		if m.role == chatRoleAgent && strings.TrimSpace(m.text) != "" {
			parts = append(parts, m.text)
		}
	}
	return strings.Join(parts, "\n")
}

// commitSubject reduces an agent's answer to the one line that goes in
// the input field: fences dropped, a leading label ("Commit message:")
// dropped, bullets and surrounding quotes stripped. Agents mostly obey
// the prompt's "one bare line", but the field is single-line and this
// is the difference between Enter committing a message and Enter
// committing a markdown fence.
func commitSubject(text string) string {
	return agentOneLine(text, "commit message:")
}

// agentOneLine is commitSubject's body with the throat-clearing labels
// as a parameter. A second caller needs exactly this reduction against a
// different label — the GoNotes note title (gonotes.go) — and the
// failure it prevents is the same one: a single-line input field is
// about to receive whatever the agent felt like writing, and a fenced
// block or a "Title:" prefix would be committed or saved verbatim.
//
// Labels must be given lowercase; the match is case-insensitive because
// the capitalisation is the agent's whim, not information.
func agentOneLine(text string, labels ...string) string {
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "```") {
			continue
		}
		for _, label := range labels {
			if i := strings.Index(strings.ToLower(ln), label); i >= 0 {
				ln = strings.TrimSpace(ln[i+len(label):])
				break
			}
		}
		if ln == "" {
			continue
		}
		ln = strings.TrimLeft(ln, "-*• \t")
		ln = strings.Trim(ln, "`")
		ln = strings.TrimSpace(ln)
		if len(ln) >= 2 {
			if (ln[0] == '"' && ln[len(ln)-1] == '"') || (ln[0] == '\'' && ln[len(ln)-1] == '\'') {
				ln = strings.TrimSpace(ln[1 : len(ln)-1])
			}
		}
		if ln == "" {
			continue
		}
		if r := []rune(ln); len(r) > commitSubjectMaxRunes {
			ln = string(r[:commitSubjectMaxRunes])
		}
		return ln
	}
	return ""
}
