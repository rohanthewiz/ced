// =============================================================================
// File: internal/app/gitprlink_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Tests for the pull-request link ced composes for Azure DevOps, and for
// the link's text in the push receipt as something to click. Nothing here
// reaches the network: the one real push has its ssh replaced by a script
// that serves a bare repository from a temp dir.

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// sampleAzurePushOutput is what Azure DevOps answers to the first push of
// a branch: progress, git's own report, and no link anywhere.
const sampleAzurePushOutput = "remote: Analyzing objects... (3/3) (5 ms)        \n" +
	"remote: Storing packfile... done (48 ms)        \n" +
	"remote: Storing index... done (43 ms)        \n" +
	"To https://dev.azure.com/fabrikam/Fiber/_git/web\n" +
	" * [new branch]      feat/login -> feat/login\n"

// sampleAzureLink is the page the output above should lead to.
const sampleAzureLink = "https://dev.azure.com/fabrikam/Fiber/_git/web/pullrequestcreate?sourceRef=feat%2Flogin"

// TestAzureRepoWebURL pins every remote form that is Azure DevOps, that
// credentials never survive into the page's address, and that no other
// host's remote is taken for one.
func TestAzureRepoWebURL(t *testing.T) {
	const page = "https://dev.azure.com/org/proj/_git/repo"
	cases := []struct{ in, want string }{
		{"https://dev.azure.com/org/proj/_git/repo", page},
		{"https://dev.azure.com/org/proj/_git/repo/", page},
		{"https://user:s3cret@dev.azure.com/org/proj/_git/repo", page},
		{"https://dev.azure.com/org/_git/repo", "https://dev.azure.com/org/_git/repo"},
		{"https://dev.azure.com/org/My%20Proj/_git/repo", "https://dev.azure.com/org/My%20Proj/_git/repo"},
		{"https://org.visualstudio.com/DefaultCollection/proj/_git/repo", "https://org.visualstudio.com/DefaultCollection/proj/_git/repo"},
		{"http://tfs.corp:8080/tfs/Coll/proj/_git/repo", "http://tfs.corp:8080/tfs/Coll/proj/_git/repo"},
		{"ssh.dev.azure.com:v3/org/proj/repo", page},
		{"git@ssh.dev.azure.com:v3/org/proj/repo", page},
		{"org@vs-ssh.visualstudio.com:v3/org/proj/repo", page},
		{"ssh://git@ssh.dev.azure.com:22/v3/org/proj/repo", page},
		{"ssh.dev.azure.com:v3/org/My%20Proj/repo", "https://dev.azure.com/org/My%20Proj/_git/repo"},
		{"ssh.dev.azure.com:v3/org/My Proj/repo", "https://dev.azure.com/org/My%20Proj/_git/repo"},

		{"https://dev.azure.com/org/proj/_git/_full/repo", ""},
		{"ssh.dev.azure.com:v3/org/repo", ""},
		{"https://github.com/o/r.git", ""},
		{"github.com:o/r.git", ""},
		{"/srv/git/_git/repo", ""},
		{"../remote.git", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := azureRepoWebURL(c.in); got != c.want {
			t.Errorf("azureRepoWebURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestAzurePRLink pins the composed link: the branch is escaped, a full
// branch ref is the same branch, other refs get none, a push that names no
// destination gets none, and an Azure URL is found past another one.
func TestAzurePRLink(t *testing.T) {
	const page = "https://dev.azure.com/fabrikam/Fiber/_git/web/pullrequestcreate?sourceRef="
	cases := []struct{ name, out, branch, want string }{
		{"new branch", sampleAzurePushOutput, "feat/login", sampleAzureLink},
		{"characters a query would eat", sampleAzurePushOutput, "fix#12&more", page + "fix%2312%26more"},
		{"full ref", sampleAzurePushOutput, "refs/heads/feat/login", sampleAzureLink},
		{"tag", sampleAzurePushOutput, "refs/tags/v1", ""},
		{"no branch", sampleAzurePushOutput, "", ""},
		{"up to date", "Everything up-to-date\n", "feat/login", ""},
		{"github", samplePRPushOutput, "feat/login", ""},
		{"second push URL", samplePushOutput + sampleAzurePushOutput, "feat/login", sampleAzureLink},
	}
	for _, c := range cases {
		if got := azurePRLink(pushReceiptLines([]byte(c.out)), c.branch); got != c.want {
			t.Errorf("%s: link = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestIsRemoteDefaultBranch pins both answers: what the remote's recorded
// HEAD says when there is one, and the two usual names when there is not.
func TestIsRemoteDefaultBranch(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	dir := initRepoWithRemote(t)
	check := func(when, branch string, want bool) {
		t.Helper()
		if got := isRemoteDefaultBranch(dir, "origin", branch); got != want {
			t.Errorf("%s: isRemoteDefaultBranch(%q) = %v, want %v", when, branch, got, want)
		}
	}
	// Newer gits record the remote's HEAD on their own; start without it.
	_ = gitReadRun("-C", dir, "symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
	check("no recorded HEAD", "main", true)
	check("no recorded HEAD", "master", true)
	check("no recorded HEAD", "develop", false)

	gitRun(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
	check("HEAD is develop", "develop", true)
	check("HEAD is develop", "refs/heads/develop", true)
	check("HEAD is develop", "main", false)
}

// TestReceiptLinkSpans pins where the link's text is found: inside a row,
// across rows it was broken over, and nowhere when part of it was cut.
func TestReceiptLinkSpans(t *testing.T) {
	const link = "https://x.dev/abcdefghij"
	cases := []struct {
		name string
		rows []string
		want []receiptLinkSpan
	}{
		{"one row", []string{"Visit:", "  " + link + " now"}, []receiptLinkSpan{{1, 2, link}}},
		{"three rows", []string{"Visit:", "https://x.", "dev/abcdef", "ghij and more"},
			[]receiptLinkSpan{{1, 0, "https://x."}, {2, 0, "dev/abcdef"}, {3, 0, "ghij"}}},
		{"cut by the row cap", []string{"https://x.", "…"}, nil},
		{"cut at the end", []string{"https://x."}, nil},
		{"absent", []string{"h", "", "To https://x.dev/r.git"}, nil},
	}
	for _, c := range cases {
		got := receiptLinkSpans(c.rows, link)
		if len(got) != len(c.want) {
			t.Errorf("%s: spans = %v, want %v", c.name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: span %d = %v, want %v", c.name, i, got[i], c.want[i])
			}
		}
	}
	if got := receiptLinkSpans([]string{"anything"}, ""); got != nil {
		t.Errorf("no link: spans = %v, want none", got)
	}
}

// TestPushReceipt_AzureLinkIsShownAndClickable pins the feature on screen,
// in a window with room for the link and in an 80-column one that breaks
// it: every piece of the link is drawn underlined, and a click on ANY
// piece opens the WHOLE link. "Show last push output" brings it back.
func TestPushReceipt_AzureLinkIsShownAndClickable(t *testing.T) {
	for _, winW := range []int{120, 80} {
		a := newTestApp(t, t.TempDir())
		a.screen.(tcell.SimulationScreen).SetSize(winW, 40)
		a.width, a.height = winW, 40
		calls := recordHostRun(t, "", nil)
		withHost(t, "darwin", nil)
		pushReceiptHook("feat/login → origin/feat/login", "origin", "feat/login")(a, []byte(sampleAzurePushOutput))
		if a.commitReceipt.link != sampleAzureLink {
			t.Fatalf("%d columns: link = %q, want %q", winW, a.commitReceipt.link, sampleAzureLink)
		}

		pieces := a.commitReceiptLinkText()
		if want := map[int]int{120: 1, 80: 2}[winW]; len(pieces) != want {
			t.Fatalf("%d columns: link in %d pieces, want %d: %q", winW, len(pieces), want, a.commitReceipt.lines)
		}
		whole := ""
		for i := range pieces {
			// Each click closes the receipt, so each piece gets it afresh.
			a.menuGitLastPush()
			a.draw()
			a.screen.Show()
			txt := screenText(a)
			for _, want := range []string{azurePRLead, pieces[i].text, receiptOpenLinkLabel, receiptCopyLinkLabel, "Storing index"} {
				if !strings.Contains(txt, want) {
					t.Errorf("%d columns: receipt missing %q\n%s", winW, want, txt)
				}
			}
			p := pieces[i]
			for _, x := range []int{p.x, p.x + p.w - 1} {
				_, _, st, _ := a.screen.GetContent(x, p.y)
				if _, _, attr := st.Decompose(); attr&tcell.AttrUnderline == 0 {
					t.Errorf("%d columns: link cell (%d,%d) is not underlined", winW, x, p.y)
				}
			}
			whole += p.text

			last := p.x + p.w - 1
			a.handleMouse(tcell.NewEventMouse(last, p.y, tcell.Button1, tcell.ModNone))
			a.handleMouse(tcell.NewEventMouse(last, p.y, tcell.ButtonNone, tcell.ModNone))
			if c := nextHostCall(t, calls); strings.Join(c.argv, " ") != "open "+sampleAzureLink {
				t.Errorf("%d columns: argv = %q, want open <link>", winW, c.argv)
			}
			if a.commitReceiptOpen() {
				t.Errorf("%d columns: the receipt should close when the link is clicked", winW)
			}
		}
		if whole != sampleAzureLink {
			t.Errorf("%d columns: pieces spell %q, want the link", winW, whole)
		}
	}
}

// TestPushReceipt_PrintedLinkTextIsClickable pins the same click on a link
// the remote printed itself, and that a press beside it opens nothing.
func TestPushReceipt_PrintedLinkTextIsClickable(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.showPushReceipt("x → origin/x", []byte(samplePRPushOutput), "")
	pieces := a.commitReceiptLinkText()
	if len(pieces) != 1 || pieces[0].text != samplePRLink {
		t.Fatalf("link text = %v, want the PR link in one piece", pieces)
	}
	p := pieces[0]
	if got := a.commitReceiptLinkHit(p.x, p.y); got != "open" {
		t.Errorf("hit on the link's text = %q, want open", got)
	}
	for _, at := range [][2]int{{p.x - 1, p.y}, {p.x + p.w, p.y}, {p.x, p.y - 1}} {
		if got := a.commitReceiptLinkHit(at[0], at[1]); got != "" {
			t.Errorf("hit beside the link at %v = %q, want none", at, got)
		}
	}
}

// TestPushReceipt_AzureLinkSurvivesAShortWindow pins the link's place
// above git's output: the row cap cuts from the bottom.
func TestPushReceipt_AzureLinkSurvivesAShortWindow(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.height = 12
	a.showPushReceipt("x → origin/x", []byte(strings.Repeat("remote: line\n", 30)+sampleAzurePushOutput), sampleAzureLink)
	if last := a.commitReceipt.lines[len(a.commitReceipt.lines)-1]; last != "…" {
		t.Fatalf("fixture: output should have been cut, ends %q", last)
	}
	if len(a.commitReceiptLinkText()) == 0 {
		t.Errorf("the link was cut with the output: %q", a.commitReceipt.lines)
	}
}

// TestPushReceipt_AzureLinkBeatsAPrintedOne pins which link the buttons
// carry when the server's own messages hold an unrelated URL.
func TestPushReceipt_AzureLinkBeatsAPrintedOne(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	out := "remote: Your Git is old, see https://aka.ms/upgrade-git\n" + sampleAzurePushOutput
	pushReceiptHook("feat/login → origin/feat/login", "origin", "feat/login")(a, []byte(out))
	if a.commitReceipt.link != sampleAzureLink {
		t.Errorf("link = %q, want the pull-request page", a.commitReceipt.link)
	}
}

// TestGitPush_AzureEndToEnd drives the push dialog's own submit against an
// Azure DevOps SSH address with real git, whose ssh is a script serving a
// local bare repository. It pins what fixtures cannot: that git's real
// "To" line for such a remote is one the link can be composed from. A
// branch gets a link; the default branch gets none.
func TestGitPush_AzureEndToEnd(t *testing.T) {
	if !gitAvailable() {
		t.Skip("git not on PATH")
	}
	dir := initRepoWithRemote(t)
	out, err := gitReadOutput("-C", dir, "remote", "get-url", "origin")
	if err != nil {
		t.Fatalf("read the bare repository's path: %v", err)
	}
	bare := strings.TrimSpace(string(out))
	ssh := filepath.Join(t.TempDir(), "ssh.sh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\nexec git receive-pack '"+bare+"'\n"), 0755); err != nil {
		t.Fatalf("write ssh stand-in: %v", err)
	}
	// The environment outranks core.sshCommand, so a developer's own
	// GIT_SSH_COMMAND would send this push to the real host.
	t.Setenv("GIT_SSH_COMMAND", "'"+ssh+"'")
	t.Setenv("GIT_SSH_VARIANT", "simple")
	gitRun(t, dir, "remote", "set-url", "origin", "git@ssh.dev.azure.com:v3/fabrikam/Fiber/web")

	push := func(branch string) *App {
		t.Helper()
		writeFileT(t, filepath.Join(dir, "f.txt"), "on "+branch+"\n")
		gitRun(t, dir, "commit", "-q", "-am", "on "+branch)
		a := newTestApp(t, dir)
		m := &gitPushModal{local: branch, remotes: []string{"origin"}, branches: []string{branch}}
		m.submit(a)
		pumpAppEvents(t, a, func() bool { return a.commitReceiptOpen() || a.modal != nil })
		if !a.commitReceiptOpen() {
			t.Fatalf("push of %s did not end in a receipt:\n%s", branch, screenText(a))
		}
		return a
	}

	if a := push("main"); a.commitReceipt.link != "" {
		t.Errorf("default branch: link = %q, want none", a.commitReceipt.link)
	}
	gitRun(t, dir, "checkout", "-q", "-b", "feat/login")
	if a := push("feat/login"); a.commitReceipt.link != sampleAzureLink {
		t.Errorf("branch: link = %q, want %q\n%s", a.commitReceipt.link, sampleAzureLink, strings.Join(a.commitReceipt.lines, "\n"))
	}
}
