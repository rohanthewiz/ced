// =============================================================================
// File: internal/app/gitcommitmsg_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// TestCommitSubject_StripsAgentDressing pins the parser that turns an
// agent's answer into something a single-line field can hold: fences,
// labels, bullets, and quotes come off, a paragraph yields its first
// real line, and a runaway answer is clipped.
func TestCommitSubject_StripsAgentDressing(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Add commit suggestions", "Add commit suggestions"},
		{"```\nFix panic on empty diff\n```", "Fix panic on empty diff"},
		{"Commit message: Move parser into its own file", "Move parser into its own file"},
		{"- \"Drop the stale index guard\"", "Drop the stale index guard"},
		{"\n\n`Rename tab helper`\n\nBecause it read badly.", "Rename tab helper"},
		{"   \n\t\n", ""},
		{"```diff\n```", ""},
	}
	for _, c := range cases {
		if got := commitSubject(c.in); got != c.want {
			t.Errorf("commitSubject(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	long := strings.Repeat("x", commitSubjectMaxRunes+40)
	if got := commitSubject(long); len([]rune(got)) != commitSubjectMaxRunes {
		t.Errorf("long subject kept %d runes, want %d", len([]rune(got)), commitSubjectMaxRunes)
	}
}

// TestCommitSuggestPrompt_CarriesFilesAndDiff pins the wire prompt: the
// agent is told to answer with one bare line, and both the file list
// and the patch travel with it — the whole point of the feature is that
// the draft describes THESE files.
func TestCommitSuggestPrompt_CarriesFilesAndDiff(t *testing.T) {
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}
	got := commitSuggestPrompt(files, "@@ -1 +1 @@\n-old\n+new")
	for _, want := range []string{"ONLY the commit subject", "a.go (M)", "+new", "```diff"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt missing %q:\n%s", want, got)
		}
	}
}

// TestGitPanelActionItems_CommitAndSuggest pins the two rows: a Commit
// row for the ticked set, and a Suggest row beside it whenever there is a
// change to describe. The Suggest row does NOT wait on a live agent — an
// unavailable one is explained when the row is picked, where the reason
// can name the binary to install; a row that isn't there explains nothing.
func TestGitPanelActionItems_CommitAndSuggest(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	a.gitPanel.files = []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}
	a.gitPanel.selected = 0

	// Chat dead (newTestApp's default): still offered, still named.
	got := actionLabels(a.gitPanelActionItems(a.gitPanelTargets()))
	if !strings.Contains(got, "Commit a.go…") {
		t.Errorf("commit row missing: %s", got)
	}
	if !strings.Contains(got, "Suggest commit message for a.go (Copilot)") {
		t.Errorf("suggest row missing with a dead agent: %s", got)
	}

	wireChat(a)
	got = actionLabels(a.gitPanelActionItems(a.gitPanelTargets()))
	if !strings.Contains(got, "Suggest commit message for a.go (Copilot)") {
		t.Errorf("suggest row missing: %s", got)
	}

	// Nothing to describe: nothing to draft.
	a.gitPanel.files = nil
	a.gitPanel.selected = 0
	a.gitHasStaged = false
	if got := actionLabels(a.gitPanelActionItems(nil)); strings.Contains(got, "Suggest commit message") {
		t.Errorf("suggest row offered with no change: %s", got)
	}
}

// TestGitCommitFiles_CommitsOnlyTheTargets pins the panel's commit
// semantics end to end: the ticked file is staged and committed with
// its work-tree edit, and an unrelated staged file is left in the index
// rather than swept into the commit.
func TestGitCommitFiles_CommitsOnlyTheTargets(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, file := panelRepo(t)
	other := filepath.Join(repo, "other.txt")
	writeFileT(t, other, "staged elsewhere\n")
	gitRun(t, repo, "add", "other.txt")
	writeFileT(t, file, "one\nCHANGED\n")

	a := newTestApp(t, repo)
	a.refreshGitStatus()
	a.gitCommitFiles([]gitPanelFile{{Path: file, Rel: "f.txt", Code: " M"}}, "Change f")
	pumpAppEvents(t, a, func() bool {
		return strings.Contains(gitOut(t, repo, "log", "-1", "--pretty=%s"), "Change f")
	})

	if names := gitOut(t, repo, "show", "--name-only", "--pretty=", "HEAD"); names != "f.txt" {
		t.Errorf("commit touched %q, want just f.txt", names)
	}
	if staged := gitOut(t, repo, "diff", "--cached", "--name-only"); staged != "other.txt" {
		t.Errorf("index after commit = %q, want other.txt still staged", staged)
	}
}

// TestLoadCommitDiff_TrackedAndUntracked pins what the agent is shown:
// a tracked file's edit arrives as a patch even when only half of it is
// staged, and an untracked target contributes its contents (it has no
// diff at all, so without this the change would look empty).
func TestLoadCommitDiff_TrackedAndUntracked(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, file := panelRepo(t)
	writeFileT(t, file, "one\nSTAGED\n")
	gitRun(t, repo, "add", "f.txt")
	writeFileT(t, file, "one\nSTAGED\nUNSTAGED\n")
	fresh := filepath.Join(repo, "new.txt")
	writeFileT(t, fresh, "brand new line\n")

	diff := loadCommitDiff(repo, []gitPanelFile{
		{Path: file, Rel: "f.txt", Code: "MM"},
		{Path: fresh, Rel: "new.txt", Code: "??"},
	})
	for _, want := range []string{"STAGED", "UNSTAGED", "new file: new.txt", "brand new line"} {
		if !strings.Contains(diff, want) {
			t.Errorf("diff missing %q:\n%s", want, diff)
		}
	}
}

// TestHandleGitCommitDiff_SendsTurn pins the send side: a collected
// diff becomes a real session/prompt carrying the patch, the transcript
// shows a short human-readable ask (not the whole diff), and the
// pending request remembers the files so the answer can commit them.
func TestHandleGitCommitDiff_SendsTurn(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	fake := wireChat(a)
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}

	a.handleGitCommitDiff(&gitCommitDiffEvent{when: time.Now(), files: files, diff: "@@ -1 +1 @@\n+new"})

	// The turn call runs on a goroutine (chatSendPrompt's contract).
	waitForCopilot(t, "session/prompt", func() bool {
		return len(fake.paramsFor("session/prompt")) == 1
	})
	raws := fake.paramsFor("session/prompt")
	var p struct {
		Prompt []struct {
			Text string `json:"text"`
		} `json:"prompt"`
	}
	if err := json.Unmarshal(raws[0], &p); err != nil {
		t.Fatalf("unmarshal prompt: %v", err)
	}
	if len(p.Prompt) == 0 || !strings.Contains(p.Prompt[0].Text, "+new") {
		t.Errorf("prompt did not carry the diff: %+v", p.Prompt)
	}
	last := a.chat.msgs[0]
	if last.role != chatRoleUser || strings.Contains(last.text, "@@") {
		t.Errorf("transcript ask = %q (role %v), want a short line", last.text, last.role)
	}
	if a.chat.commitSuggest == nil || len(a.chat.commitSuggest.files) != 1 {
		t.Fatalf("pending request = %+v", a.chat.commitSuggest)
	}
}

// TestCommitScope_Label pins the one phrasing per scope: the "all" form
// counts the files it was shown (singular included), and the other two
// forms are gitCommitLabel's, unchanged.
func TestCommitScope_Label(t *testing.T) {
	one := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}
	two := append(one, gitPanelFile{Path: "/p/b.go", Rel: "b.go", Code: "??"})
	cases := []struct {
		scope commitScope
		want  string
	}{
		{commitScope{files: two, all: true}, "all changes (2 files)"},
		{commitScope{files: one, all: true}, "all changes (1 file)"},
		{commitScope{files: one}, "a.go"},
		{commitScope{files: two}, "2 files"},
		{commitScope{}, "staged changes"},
	}
	for _, c := range cases {
		if got := c.scope.label(); got != c.want {
			t.Errorf("label(%+v) = %q, want %q", c.scope, got, c.want)
		}
	}
}

// TestCommitSuggest_KeepsTheAllScope pins the ✦ round trip from the
// commit-all prompt: the "all" flag rides the diff event into the
// pending request, and the agent's answer reopens a COMMIT-ALL prompt —
// not a commit of the file list the agent was shown, which would leave a
// staged rename's old half (or a file changed since) out of the commit.
func TestCommitSuggest_KeepsTheAllScope(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	wireChat(a)
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}

	a.handleGitCommitDiff(&gitCommitDiffEvent{when: time.Now(), files: files, diff: "@@ -1 +1 @@\n+new", all: true})
	req := a.chat.commitSuggest
	if req == nil || !req.all {
		t.Fatalf("pending request = %+v, want all carried", req)
	}
	if ask := a.chat.msgs[0].text; !strings.Contains(ask, "all changes (1 file)") {
		t.Errorf("transcript ask = %q, want the all scope named", ask)
	}

	a.chatAppendMsg(chatMsg{role: chatRoleAgent, text: "Add the thing"})
	a.handleChatTurnDone(&chatTurnDoneEvent{when: time.Now(), seq: a.chat.connSeq})
	pm, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("modal = %T, want the commit prompt", a.modal)
	}
	if !strings.Contains(pm.title, "Commit all changes") {
		t.Errorf("reopened title = %q, want the commit-all prompt", pm.title)
	}
	if got := pm.field.String(); got != "Add the thing" {
		t.Errorf("prefill = %q", got)
	}
}

// TestHandleGitCommitDiff_QueuedBehindStartReopensPrompt pins the
// first-use path: the ✦ button starts the agent and collects the diff in
// one gesture, so the diff usually arrives while the handshake is still
// in flight. The request must still be claimed — once the agent is
// ready the queued turn sends, and its answer reopens the commit prompt
// pre-filled instead of being stranded in the transcript.
func TestHandleGitCommitDiff_QueuedBehindStartReopensPrompt(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.copilot.enabled = true
	a.chat.dead = false
	a.chat.starting = true
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}

	a.handleGitCommitDiff(&gitCommitDiffEvent{when: time.Now(), files: files, diff: "@@ -1 +1 @@\n+new", trailer: true})
	if a.chat.queuedPrompt == "" {
		t.Fatal("the ask was not queued behind the start")
	}
	if a.chat.commitSuggest == nil {
		t.Fatal("the queued ask has no pending request; its answer would never reach the prompt")
	}

	// The handshake lands under the generation the start was launched
	// with, and flushes the queued ask as a real turn.
	fake := &fakeCopilotConn{}
	a.handleChatReady(&chatReadyEvent{when: time.Now(), seq: a.chat.connSeq, client: fake, sessionID: "sess-1"})
	waitForCopilot(t, "session/prompt", func() bool {
		return len(fake.paramsFor("session/prompt")) == 1
	})

	a.chatAppendMsg(chatMsg{role: chatRoleAgent, text: "Add the queued draft"})
	a.handleChatTurnDone(&chatTurnDoneEvent{when: time.Now(), seq: a.chat.connSeq})

	m, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("modal = %T, want the commit prompt reopened", a.modal)
	}
	if got := m.field.String(); got != "Add the queued draft" {
		t.Errorf("prefill = %q, want only the agent's answer", got)
	}
	if !strings.Contains(m.title, "a.go") {
		t.Errorf("title = %q, want the target named", m.title)
	}
}

// TestHandleGitCommitDiff_QueuedAskDiesWithFailedStart pins the other
// end of the queued path: a start that fails tears the connection down,
// and the claim goes with it, so a later agent's first answer is never
// mistaken for this draft.
func TestHandleGitCommitDiff_QueuedAskDiesWithFailedStart(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.copilot.enabled = true
	a.chat.dead = false
	a.chat.starting = true

	a.handleGitCommitDiff(&gitCommitDiffEvent{when: time.Now(), diff: "@@ -1 +1 @@\n+new"})
	a.handleChatExit(&chatExitEvent{when: time.Now(), seq: a.chat.connSeq})

	if a.chat.commitSuggest != nil || a.chat.queuedPrompt != "" {
		t.Errorf("failed start left request %+v / queued %q", a.chat.commitSuggest, a.chat.queuedPrompt)
	}
}

// TestHandleGitCommitDiff_EmptyDiffExplains pins the degenerate case:
// nothing to describe never spends a request.
func TestHandleGitCommitDiff_EmptyDiffExplains(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	fake := wireChat(a)
	a.handleGitCommitDiff(&gitCommitDiffEvent{when: time.Now(), diff: "   \n"})
	if len(fake.paramsFor("session/prompt")) != 0 {
		t.Error("empty diff still sent a turn")
	}
	if !strings.Contains(a.statusMsg, "Nothing to describe") {
		t.Errorf("flash = %q", a.statusMsg)
	}
}

// TestChatCommitSuggestDone_OpensPrefilledPrompt pins the claim side:
// the agent's answer lands in the commit prompt, pre-filled and
// editable, and the pending request is consumed so a later answer can't
// reuse it.
func TestChatCommitSuggestDone_OpensPrefilledPrompt(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	wireChat(a)
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}
	a.chat.commitSuggest = &commitSuggestReq{files: files, seq: a.chat.connSeq, mark: len(a.chat.msgs)}
	a.chatAppendMsg(chatMsg{role: chatRoleAgent, text: "```\nAdd commit suggestions\n```"})

	a.handleChatTurnDone(&chatTurnDoneEvent{when: time.Now(), seq: a.chat.connSeq})

	m, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("modal = %T, want the commit prompt", a.modal)
	}
	if got := m.field.String(); got != "Add commit suggestions" {
		t.Errorf("prefill = %q", got)
	}
	if !strings.Contains(m.title, "a.go") {
		t.Errorf("title = %q, want the target named", m.title)
	}
	if a.chat.commitSuggest != nil {
		t.Error("request not consumed")
	}
}

// TestChatCommitSuggestDone_DropsStaleAndCancelled pins the staleness
// discipline: an answer from a torn-down connection is ignored, and a
// stopped turn opens nothing — a cancelled draft must never become a
// commit message.
func TestChatCommitSuggestDone_DropsStaleAndCancelled(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	wireChat(a)
	a.chat.commitSuggest = &commitSuggestReq{seq: a.chat.connSeq - 1}
	a.chatAppendMsg(chatMsg{role: chatRoleAgent, text: "Add something"})
	a.handleChatTurnDone(&chatTurnDoneEvent{when: time.Now(), seq: a.chat.connSeq})
	if a.modal != nil {
		t.Fatalf("stale generation opened %T", a.modal)
	}
	if a.chat.commitSuggest == nil {
		t.Error("another connection's request should survive untouched")
	}

	a.chat.commitSuggest = &commitSuggestReq{seq: a.chat.connSeq, mark: len(a.chat.msgs)}
	a.chatAppendMsg(chatMsg{role: chatRoleAgent, text: "Add something"})
	a.handleChatTurnDone(&chatTurnDoneEvent{when: time.Now(), seq: a.chat.connSeq, stopReason: "cancelled"})
	if a.modal != nil {
		t.Fatalf("cancelled turn opened %T", a.modal)
	}
	if a.chat.commitSuggest != nil {
		t.Error("cancelled request not consumed")
	}
}

// TestChatDrafts_AnErrorIsNotADraft pins what must never be put in the commit or
// the note prompt: an agent's failure, which Copilot's server sends as the words
// of a turn that ended well. The reason goes to the status bar instead.
func TestChatDrafts_AnErrorIsNotADraft(t *testing.T) {
	const quota = "Error: You have exceeded your monthly quota (Request ID: 2FC1:35618F)"
	cases := []struct{ name, text, stop, flash string }{
		{"quota", quota, "end_turn", "You have exceeded your monthly quota"},
		{"api error", "API Error: 529 overloaded\nTry again", "end_turn", "529 overloaded"},
		{"bare", "Error:", "end_turn", "see the chat panel"},
		{"refusal", "I can't help with that", "refusal", "declined"},
	}
	for _, c := range cases {
		for _, what := range []string{"commit message", "note title"} {
			t.Run(c.name+", "+what, func(t *testing.T) {
				a := newTestApp(t, t.TempDir())
				mark := len(a.chat.msgs)
				if what == "commit message" {
					a.chat.commitSuggest = &commitSuggestReq{seq: a.chat.connSeq, mark: mark}
				} else {
					a.chat.noteTitle = &noteTitleReq{seq: a.chat.connSeq, mark: mark}
				}
				a.chatAppendMsg(chatMsg{role: chatRoleAgent, text: c.text})
				a.handleChatTurnDone(&chatTurnDoneEvent{when: time.Now(), seq: a.chat.connSeq, stopReason: c.stop})
				if a.modal != nil {
					t.Fatalf("a prompt opened over %q", c.text)
				}
				if !strings.Contains(a.statusMsg, c.flash) || !strings.Contains(a.statusMsg, what) || strings.Contains(a.statusMsg, "Request ID") {
					t.Errorf("flash = %q, want the reason", a.statusMsg)
				}
			})
		}
	}
	for _, draft := range []string{"Fix the Error: prefix", "Errors carry their file", ""} {
		if why := agentErrorText(draft); why != "" {
			t.Errorf("%q was taken for an error (%q)", draft, why)
		}
	}
}

// TestChatDisconnect_ClearsCommitSuggest pins the teardown rule: a
// pending draft dies with its connection, so the next agent's first
// answer is never mistaken for it.
func TestChatDisconnect_ClearsCommitSuggest(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	wireChat(a)
	a.chat.commitSuggest = &commitSuggestReq{seq: a.chat.connSeq}
	a.chatDisconnect()
	if a.chat.commitSuggest != nil {
		t.Error("commitSuggest survived a disconnect")
	}
}

// -----------------------------------------------------------------------------
// The attribution trailer (Phase 4.5)
// -----------------------------------------------------------------------------

// TestCommitTrailerLine_NamesTheActiveAgent pins what the trailer says:
// the agent's DISPLAY name — the same string the header, the ≡ picker
// and the transcript use — beside its non-routing address, and nothing
// at all for a backend with no identity to credit.
func TestCommitTrailerLine_NamesTheActiveAgent(t *testing.T) {
	for _, def := range chatAgents() {
		got := commitTrailerLine(def)
		if !strings.HasPrefix(got, "Co-Authored-By: "+def.name+" <") || !strings.HasSuffix(got, ">") {
			t.Errorf("commitTrailerLine(%s) = %q", def.id, got)
		}
		// A resolving account address would turn the record into a
		// mention of somebody ced never verified was involved.
		if !strings.Contains(got, "noreply@") {
			t.Errorf("commitTrailerLine(%s) = %q, want a non-routing address", def.id, got)
		}
	}
	if got := commitTrailerLine(chatAgentDef{name: "Nameless"}); got != "" {
		t.Errorf("an agent with no address should get no trailer, got %q", got)
	}
}

// TestCommitMsgWithTrailer pins the assembly: the trailer is its own
// paragraph (git reads a trailer block only after a blank line), adding
// it twice is a no-op, and an empty trailer leaves the message alone.
func TestCommitMsgWithTrailer(t *testing.T) {
	line := "Co-Authored-By: Copilot <noreply@github.com>"
	got := commitMsgWithTrailer("Add the thing", line)
	if got != "Add the thing\n\n"+line {
		t.Fatalf("assembled = %q", got)
	}
	if again := commitMsgWithTrailer(got, line); again != got {
		t.Errorf("second application changed the message: %q", again)
	}
	if got := commitMsgWithTrailer("Add the thing", ""); got != "Add the thing" {
		t.Errorf("no trailer should mean no change, got %q", got)
	}
}

// TestCommitPromptTrailerChip_OnlyOnADraft pins where the chip may
// appear: on a message the AGENT wrote, never on one the user is about
// to type — there is nothing to attribute on hand-written work, and a
// chip reading "trailer: on" over it would be a lie.
func TestCommitPromptTrailerChip_OnlyOnADraft(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}

	a.openCommitPrompt(files, "")
	pm := a.modal.(*promptModal)
	if len(pm.extras) != 1 {
		t.Fatalf("a hand-typed prompt should carry the ✦ button alone, got %d extras", len(pm.extras))
	}

	a.closeModal()
	a.openCommitPromptDraft(files, "Add the thing", true)
	pm = a.modal.(*promptModal)
	if len(pm.extras) != 2 {
		t.Fatalf("a drafted prompt should carry ✦ and the chip, got %d extras", len(pm.extras))
	}
	chip := pm.extras[1]
	if got := chip.label(a); got != "[trailer: on]" {
		t.Fatalf("chip label = %q", got)
	}
	chip.run(a)
	if got := chip.label(a); got != "[trailer: off]" {
		t.Fatalf("after the click chip label = %q", got)
	}
	if chip.width < runeLen("[trailer: off]") {
		t.Errorf("chip width %d must cover its widest label", chip.width)
	}
}

// TestCommitPromptTrailerChip_Layout pins the button row with both
// extras on it: the ✦ button keeps the right edge (so it doesn't move
// when the chip joins it), the chip sits left of it, neither overlaps
// OK, and the modal is drawn wide enough to hold the lot.
func TestCommitPromptTrailerChip_Layout(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}

	a.openCommitPrompt(files, "")
	pm := a.modal.(*promptModal)
	aiAlone := pm.extraRects(a)[0]
	plainX, _, plainW, _ := pm.rect(a)
	// Measured from the modal's RIGHT edge: the box is centered, so it
	// is the edge, not the screen column, that the button holds onto.
	plainInset := plainX + plainW - (aiAlone.x + aiAlone.w)

	a.closeModal()
	a.openCommitPromptDraft(files, "Add the thing", true)
	pm = a.modal.(*promptModal)
	rects := pm.extraRects(a)
	if len(rects) != 2 {
		t.Fatalf("both extras should fit a 120-column screen, got %d", len(rects))
	}
	mx, _, mw, _ := pm.rect(a)
	if mw <= plainW {
		t.Errorf("modal width %d did not grow past the plain %d", mw, plainW)
	}
	if got := mx + mw - (rects[0].x + rects[0].w); got != plainInset {
		t.Errorf("✦ sits %d cells in from the right edge, want %d (it holds that edge)", got, plainInset)
	}
	if rects[1].x+rects[1].w >= rects[0].x {
		t.Errorf("chip %v overlaps the ✦ button %v", rects[1], rects[0])
	}
	_, ok := pm.buttons(a)
	if rects[1].x < ok.x+ok.w+1 {
		t.Errorf("chip %v crowds OK %v", rects[1], ok)
	}

	// And it survives a real draw: both labels land on the button row,
	// with OK still legible beside them.
	pm.draw(a)
	a.screen.Show()
	row := strings.Split(screenText(a), "\n")[rects[0].y]
	for _, want := range []string{"[  OK  ]", "[trailer: on]", "[ ✦ AI ]"} {
		if !strings.Contains(row, want) {
			t.Errorf("button row %q missing %q", row, want)
		}
	}
}

// TestCommitPromptTrailerChip_NarrowScreenDropsTheChip pins the
// degradation: on a terminal too narrow to widen into, the modal keeps
// its shipped width and sheds extras from the LEFT — the ✦ button, which
// holds the right edge, survives; the chip drops rather than being
// painted truncated or over OK. The preference still applies and is
// still visible in the ≡ row, so what a 56-column terminal loses is the
// per-commit override, not the setting.
func TestCommitPromptTrailerChip_NarrowScreenDropsTheChip(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	a.width = 56 // wide enough for the prompt, too narrow for the row
	a.openCommitPromptDraft([]gitPanelFile{{Path: "/p/a.go", Rel: "a.go"}}, "Add the thing", true)
	pm := a.modal.(*promptModal)
	if _, _, mw, _ := pm.rect(a); mw != promptModalWidth {
		t.Errorf("modal width = %d, want the shipped %d on a narrow screen", mw, promptModalWidth)
	}
	rects := pm.extraRects(a)
	if len(rects) != 1 {
		t.Fatalf("extras = %v, want just the ✦ button", rects)
	}
	if _, ok := pm.buttons(a); rects[0].x < ok.x+ok.w+1 {
		t.Errorf("surviving button %v crowds OK %v", rects[0], ok)
	}
}

// TestCommitPromptTrailer_CommitsWithAndWithoutIt pins the payload end
// to end against a real repository: a drafted message commits with the
// trailer, and the same message commits without it once the chip is
// clicked. The click goes through handleMouse, so the hit-test is
// exercised too — a chip that can't be clicked is not a control.
func TestCommitPromptTrailer_CommitsWithAndWithoutIt(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	repo, file := panelRepo(t)
	a := newTestApp(t, repo)
	wireChat(a)
	a.refreshGitStatus()

	writeFileT(t, file, "one\nWITH\n")
	target := []gitPanelFile{{Path: file, Rel: "f.txt", Code: " M"}}
	a.openCommitPromptDraft(target, "Add the first thing", true)
	a.modal.(*promptModal).submit(a)
	pumpAppEvents(t, a, func() bool {
		return strings.Contains(gitOut(t, repo, "log", "-1", "--pretty=%s"), "Add the first thing")
	})
	want := commitTrailerLine(a.chatAgent())
	if body := gitOut(t, repo, "log", "-1", "--pretty=%B"); !strings.Contains(body, want) {
		t.Fatalf("commit body = %q, want the trailer %q", body, want)
	}

	writeFileT(t, file, "one\nWITHOUT\n")
	a.openCommitPromptDraft(target, "Add the second thing", true)
	pm := a.modal.(*promptModal)
	chip := pm.extraRects(a)[1]
	pm.handleMouse(a, chip.x+1, chip.y, tcell.Button1)
	if got := pm.extras[1].label(a); got != "[trailer: off]" {
		t.Fatalf("the click missed the chip: label %q", got)
	}
	pm.submit(a)
	pumpAppEvents(t, a, func() bool {
		return strings.Contains(gitOut(t, repo, "log", "-1", "--pretty=%s"), "Add the second thing")
	})
	if body := gitOut(t, repo, "log", "-1", "--pretty=%B"); strings.Contains(body, "Co-Authored-By") {
		t.Fatalf("chip off, but the commit still carries a trailer: %q", body)
	}
}

// TestCommitTrailer_SurvivesTheRedraft pins the round trip: the chip's
// answer travels with the request, so asking the agent for another
// draft does not quietly re-arm the trailer the user just switched off.
func TestCommitTrailer_SurvivesTheRedraft(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}

	// The ✦ button on a prompt whose chip is off must ask with it off.
	a.handleGitCommitDiff(&gitCommitDiffEvent{
		when: time.Now(), files: files, diff: "@@ -1 +1 @@\n+new", trailer: false,
	})
	if req := a.chat.commitSuggest; req == nil || req.trailer {
		t.Fatalf("request = %+v, want the trailer decision carried through", req)
	}
	// And the prompt the answer reopens starts from that decision.
	a.chatAppendMsg(chatMsg{role: chatRoleAgent, text: "Add the thing"})
	a.handleChatTurnDone(&chatTurnDoneEvent{when: time.Now(), seq: a.chat.connSeq})
	pm, ok := a.modal.(*promptModal)
	if !ok {
		t.Fatalf("modal = %T, want the commit prompt", a.modal)
	}
	if got := pm.extras[1].label(a); got != "[trailer: off]" {
		t.Fatalf("reopened chip = %q, want the user's earlier answer", got)
	}
}

// TestMenuToggleCommitTrailer_PersistsAndSeedsThePrompt pins the ≡ row:
// it flips the preference, writes it, and the next drafted prompt opens
// from the new default — the chip is the override, this is the setting.
func TestMenuToggleCommitTrailer_PersistsAndSeedsThePrompt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	if got := a.commitTrailerToggleLabel(); got != "AI commit trailer: on" {
		t.Fatalf("label = %q, want the shipped default", got)
	}

	a.menuToggleCommitTrailer()
	if a.commitTrailer {
		t.Fatal("the ≡ row did not flip the preference")
	}
	if got := a.commitTrailerToggleLabel(); got != "AI commit trailer: off" {
		t.Errorf("label = %q after the toggle", got)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "ced", "config.json"))
	if err != nil || !strings.Contains(string(data), `"commitmsgtrailer": "off"`) {
		t.Fatalf("preference not persisted: %v %s", err, data)
	}

	// And the ≡ "Suggest commit message" row asks with it: the entry
	// points read the preference, the prompt's chip is the only thing
	// that departs from it. Needs a real change to describe, or the
	// request is never sent at all.
	if !gitAvailable() {
		t.Skip("git not on PATH — the entry-point half needs a real diff")
	}
	repo, file := panelRepo(t)
	writeFileT(t, file, "one\nCHANGED\n")
	gitRun(t, repo, "add", "f.txt") // the ≡ row describes the index
	b := newTestApp(t, repo)
	wireChat(b)
	b.refreshGitStatus()
	b.commitTrailer = false // as applyConfig would have loaded it
	b.menuGitSuggestCommit()
	pumpAppEvents(t, b, func() bool { return b.chat.commitSuggest != nil })
	if req := b.chat.commitSuggest; req == nil || req.trailer {
		t.Fatalf("request = %+v, want the persisted off", req)
	}
}

// TestHasSuggestableCommit pins the ≡ row's gate: a repository with
// something to describe — a panel selection or a non-empty index. Agent
// availability is deliberately NOT part of it: an unavailable agent owes
// the user a reason (commitDraftBlockedReason), and a row that disappears
// instead is a dead end.
func TestHasSuggestableCommit(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	if a.hasSuggestableCommit() {
		t.Error("enabled with nothing to describe")
	}
	a.gitHasStaged = true
	if !a.hasSuggestableCommit() {
		t.Error("disabled with a staged change and a live agent")
	}
	a.chat.dead = true
	if !a.hasSuggestableCommit() {
		t.Error("a dead agent should leave the row offering a reason, not hide it")
	}
	a.gitIsRepo = false
	if a.hasSuggestableCommit() {
		t.Error("enabled outside a repository")
	}
}

// TestCommitDraftBlockedReason pins what the ✦ button says when it
// can't ask: the Copilot kill switch, an agent already known missing
// (named, with the binary to install), and a turn still streaming.
// Silence is the one wrong answer — the button stays on the row
// precisely so it can explain itself.
func TestCommitDraftBlockedReason(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	if why := a.commitDraftBlockedReason(); why != "" {
		t.Errorf("a live agent is not blocked, got %q", why)
	}

	a.chat.turnActive = true
	if why := a.commitDraftBlockedReason(); !strings.Contains(why, "⏹") {
		t.Errorf("mid-turn reason = %q, want the stop gesture named", why)
	}
	a.chat.turnActive = false

	a.chat.dead = true
	why := a.commitDraftBlockedReason()
	def := a.chatAgent()
	if !strings.Contains(why, def.name) || !strings.Contains(why, def.binary) {
		t.Errorf("dead reason = %q, want the agent and its binary named", why)
	}

	a.chat.dead = false
	a.copilot.enabled = false
	if why := a.commitDraftBlockedReason(); why == "" {
		t.Error("the Copilot kill switch must be explained, not silent")
	}
}

// TestCommitPromptExtras_AltChords pins the keyboard twins for the two
// buttons on the row. The modal owns the keyboard, so the ≡ menu — where
// every other twin lives — is unreachable from here; without these chords
// the AI draft and the trailer override would be mouse-only, on the one
// terminal (macOS Terminal + tmux) that swallows clicks.
func TestCommitPromptExtras_AltChords(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	files := []gitPanelFile{{Path: "/p/a.go", Rel: "a.go", Code: " M"}}

	a.openCommitPromptDraft(files, "Add the thing", true)
	pm := a.modal.(*promptModal)

	// alt+t is the chip: it flips attribution and never touches the field.
	pm.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 't', tcell.ModAlt))
	if got := pm.extras[1].label(a); got != "[trailer: off]" {
		t.Errorf("after alt+t the chip reads %q", got)
	}
	if got := pm.field.String(); got != "Add the thing" {
		t.Errorf("alt+t typed into the field: %q", got)
	}

	// alt+a is the ✦ button: it asks the agent, which closes the prompt
	// and opens the panel the answer will stream into. (What the request
	// carries is TestCommitTrailer_SurvivesTheRedraft's business; the diff
	// here comes from a path no repository holds.)
	pm.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModAlt))
	if a.modal != nil {
		t.Fatalf("alt+a left %T open; the ask replaces the prompt", a.modal)
	}
	if !a.chat.open {
		t.Error("the ask must open the panel it streams into")
	}
	if !strings.Contains(a.statusMsg, "commit message") {
		t.Errorf("status = %q, want the ask announced", a.statusMsg)
	}

	// A bare rune is still text, chords or no chords.
	a.openCommitPrompt(files, "")
	pm = a.modal.(*promptModal)
	pm.handleKey(a, tcell.NewEventKey(tcell.KeyRune, 'a', tcell.ModNone))
	if got := pm.field.String(); got != "a" {
		t.Errorf("plain 'a' should type, field = %q", got)
	}
}

// TestCommitPromptHint_NamesTheChord pins the prompt's one discovery
// surface: a modal cannot borrow the ≡ menu's hint column, so the chord
// has to be in the subtitle, and it has to fit the unwidened box.
func TestCommitPromptHint_NamesTheChord(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.gitIsRepo = true
	wireChat(a)
	a.openCommitPrompt([]gitPanelFile{{Path: "/p/a.go", Rel: "a.go"}}, "")
	pm := a.modal.(*promptModal)
	if !strings.Contains(pm.hint, "alt+a") {
		t.Errorf("hint = %q, want the chord named", pm.hint)
	}
	if n := runeLen(pm.hint); n > promptModalWidth-4 {
		t.Errorf("hint is %d cells wide, past the %d the box has", n, promptModalWidth-4)
	}
	pm.draw(a)
	a.screen.Show()
	if !strings.Contains(screenText(a), "alt+a") {
		t.Error("the chord is not on screen")
	}
}

// TestHandleGitCommitDiff_RefusesOverAQueuedMessage pins N-097: a
// composer message queued during the handshake must not be replaced by
// the draft ask (an assignment used to drop it). The ask refuses with
// the reason, leaves the queue as it was, claims nothing, and echoes no
// orphan "Suggest a commit message" line.
func TestHandleGitCommitDiff_RefusesOverAQueuedMessage(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.copilot.enabled = true
	a.chat.dead = false
	a.chat.starting = true
	a.chat.queuedPrompt = "hello from the composer"
	before := len(a.chat.msgs)

	a.handleGitCommitDiff(&gitCommitDiffEvent{when: time.Now(), diff: "@@ -1 +1 @@\n+new"})
	if a.chat.queuedPrompt != "hello from the composer" {
		t.Errorf("queuedPrompt = %q, want the user's message untouched", a.chat.queuedPrompt)
	}
	if a.chat.commitSuggest != nil {
		t.Error("a refused ask still claimed the next answer")
	}
	if len(a.chat.msgs) != before {
		t.Errorf("transcript grew by %d on a refused ask", len(a.chat.msgs)-before)
	}
	if !strings.Contains(a.statusMsg, "waiting") {
		t.Errorf("statusMsg = %q, want the queued-message reason", a.statusMsg)
	}
}

// TestCommitDraftBlockedReason_NamesAQueuedMessage covers the ✦ buttons'
// pre-check: both the commit and the note prompt ask it BEFORE closing,
// so a refusal here costs the user neither their queued message nor what
// they had typed into the prompt.
func TestCommitDraftBlockedReason_NamesAQueuedMessage(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.copilot.enabled = true
	a.chat.dead = false
	a.chat.starting = true
	if why := a.commitDraftBlockedReason(); why != "" {
		t.Fatalf("empty queue: blocked with %q", why)
	}
	a.chat.queuedPrompt = "hello"
	if why := a.commitDraftBlockedReason(); !strings.Contains(why, "waiting") {
		t.Errorf("queued message: reason = %q, want it named", why)
	}
}
