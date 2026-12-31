// =============================================================================
// File: internal/app/gitprlink.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// gitprlink.go gives the push receipt (gitpushreceipt.go) a pull-request
// link when the host does not print one, and makes the link's own text in
// the receipt clickable whoever supplied it.
//
// GitHub, GitLab, Bitbucket and Gitea all answer a push with a "remote:"
// line carrying the link, and the receipt only has to find it. Azure
// DevOps says nothing of the kind: its remote lines are progress
// ("Analyzing objects… Storing packfile… done"). The page exists at a
// predictable address, though, so for that host ced composes the link:
//
//	git's output   To https://dev.azure.com/org/proj/_git/repo
//	                    │ azureRepoWebURL
//	                    ▼
//	               https://dev.azure.com/org/proj/_git/repo
//	push dialog    branch feat/x
//	                    │ azurePRLink
//	                    ▼
//	               …/_git/repo/pullrequestcreate?sourceRef=feat%2Fx
//
// Decisions worth knowing:
//
//   - The repository comes from git's "To <url>" line, not from the
//     remote's config. It is where the push WENT: insteadOf and
//     pushInsteadOf rewrites are already applied, git has already removed
//     any credentials from it, and git does not translate the line. The
//     cost is that "Everything up-to-date" prints no such line and so gets
//     no link, which is also what the hosts that print their own do.
//   - No targetRef. Azure DevOps then picks the target itself, by the
//     repository's pull-request target rules and else its default branch.
//     Anything named here would override a rule we cannot see.
//   - No link for a push TO the default branch: there is nothing to merge
//     it into, and a link after every such push would be noise.
//   - The receipt says who is talking. The composed lines carry no
//     "remote:" prefix, because the remote did not say them.

package app

import (
	"net/url"
	"strings"
)

// azurePRLead introduces the composed link in the receipt. Worded like
// GitHub's own line so both hosts read the same, minus the "remote:"
// prefix (see the file header).
const azurePRLead = "Create a pull request on Azure DevOps by visiting:"

// pushPRLink is the link ced supplies for a push that just succeeded, or
// "" when it has none to add. Main loop only, and it forks git — but one
// local ref read, and only after the output has already named an Azure
// DevOps repository, so every other push pays nothing.
func (a *App) pushPRLink(remote, branch string, out []byte) string {
	link := azurePRLink(pushReceiptLines(out), branch)
	if link == "" || isRemoteDefaultBranch(a.rootDir, remote, branch) {
		return ""
	}
	return link
}

// azurePRLink composes the create-a-pull-request page for branch from a
// push's cleaned output, or "" when the push did not go to Azure DevOps.
// Every "To" line is tried, not just the first: a remote with several
// push URLs prints one block per URL, and any of them may be the Azure one.
func azurePRLink(lines []string, branch string) string {
	// The dialog's "other…" field takes any ref name. A full branch ref is
	// the same branch; any other ref (refs/tags/…) cannot be a PR's source.
	branch = strings.TrimPrefix(branch, "refs/heads/")
	if branch == "" || strings.HasPrefix(branch, "refs/") {
		return ""
	}
	for _, ln := range lines {
		dest, ok := strings.CutPrefix(ln, "To ")
		if !ok {
			continue
		}
		if repo := azureRepoWebURL(strings.TrimSpace(dest)); repo != "" {
			return repo + "/pullrequestcreate?sourceRef=" + url.QueryEscape(branch)
		}
	}
	return ""
}

// azureRepoWebURL turns a git remote URL into the repository's web page,
// or "" when it is not an Azure DevOps one. The forms it knows:
//
//	https://dev.azure.com/org/proj/_git/repo          the page itself
//	https://dev.azure.com/org/_git/repo               project named like the repo
//	https://org.visualstudio.com/proj/_git/repo       the older host
//	https://tfs.corp/tfs/Collection/proj/_git/repo    Azure DevOps Server
//	git@ssh.dev.azure.com:v3/org/proj/repo            SSH
//	org@vs-ssh.visualstudio.com:v3/org/proj/repo      SSH, older host
//	ssh://git@ssh.dev.azure.com/v3/org/proj/repo      SSH, URL spelling
//
// Over HTTP the "_git" path segment is the test rather than a list of
// hosts: a self-hosted server can be called anything, and no other forge
// uses that segment. SSH has no such marker, so there the host decides —
// which leaves out a self-hosted server over SSH, whose web address
// cannot be worked out from its SSH one.
func azureRepoWebURL(remote string) string {
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return ""
		}
		switch u.Scheme {
		case "https", "http":
			// The path must END at "_git/<repo>". Azure's rarer
			// "_git/_full/<repo>" clone URLs fail this on purpose: no link
			// beats one to a page that does not exist.
			segs := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
			if n := len(segs); n < 2 || segs[n-2] != "_git" {
				return ""
			}
			// Rebuilt from host and path, never by trimming the original
			// string: that is what keeps a user:token@ from reaching the
			// screen, the clipboard or a browser's history.
			return u.Scheme + "://" + u.Host + "/" + strings.Join(segs, "/")
		case "ssh":
			return azureSSHWebURL(u.Hostname(), u.EscapedPath())
		}
		return ""
	}
	// scp spelling, [user@]host:path. Git has normally dropped the user
	// already; one that is still there is skipped.
	host, path, ok := strings.Cut(remote, ":")
	if !ok {
		return ""
	}
	return azureSSHWebURL(host[strings.LastIndexByte(host, '@')+1:], path)
}

// azureSSHWebURL maps an Azure DevOps SSH host and "v3/org/proj/repo"
// path to the web page. Both SSH hosts map to dev.azure.com, which serves
// organizations created under either name.
func azureSSHWebURL(host, path string) string {
	switch strings.ToLower(host) {
	case "ssh.dev.azure.com", "vs-ssh.visualstudio.com":
	default:
		return ""
	}
	segs := strings.Split(strings.Trim(path, "/"), "/")
	if len(segs) != 4 || segs[0] != "v3" {
		return ""
	}
	for i, s := range segs {
		// Project and repository names may hold spaces. Azure hands out
		// clone URLs with them escaped, a hand-typed remote may not have
		// them so; unescape-then-escape gives one form from both.
		if raw, err := url.PathUnescape(s); err == nil {
			s = raw
		}
		segs[i] = url.PathEscape(s)
	}
	return "https://dev.azure.com/" + segs[1] + "/" + segs[2] + "/_git/" + segs[3]
}

// isRemoteDefaultBranch reports whether branch is the one the remote's
// HEAD names. That is read from refs/remotes/<remote>/HEAD, which a clone
// writes; a repository set up with `git remote add` may not have it, and
// then the two conventional names stand in, since asking the server would
// be a network round trip on the main loop.
func isRemoteDefaultBranch(rootDir, remote, branch string) bool {
	branch = strings.TrimPrefix(branch, "refs/heads/")
	out, err := gitReadOutput("-C", rootDir, "symbolic-ref", "refs/remotes/"+remote+"/HEAD")
	if err != nil {
		return branch == "main" || branch == "master"
	}
	return strings.TrimSpace(string(out)) == "refs/remotes/"+remote+"/"+branch
}

// -----------------------------------------------------------------------------
// The link's own text, as a click target
// -----------------------------------------------------------------------------

// receiptLinkSpan is one row's share of the link's text: the index into
// the receipt's lines, the cell column it starts at, and the text itself.
type receiptLinkSpan struct {
	row, col int
	text     string
}

// receiptLinkSpans finds where link stands in the receipt's wrapped rows,
// or nil when it is not there whole (cut off by the row cap).
//
// One span is the usual answer, because the panel widens to its longest
// line. A window narrower than the link hard-breaks it, and an Azure
// DevOps link is long enough for that to be the everyday case at 80
// columns, so the pieces are followed from row to row:
//
//	https://dev.azure.com/org/proj/_git/repo/pullreq   ← row ends mid-link
//	uestcreate?sourceRef=feat%2Fx                      ← row starts with the rest
func receiptLinkSpans(lines []string, link string) []receiptLinkSpan {
	if link == "" {
		return nil
	}
	for i, ln := range lines {
		if at := strings.Index(ln, link); at >= 0 {
			return []receiptLinkSpan{{row: i, col: runeLen(ln[:at]), text: link}}
		}
		// The wrapper starts a word that needs breaking at column 0 of its
		// own row, so a broken link's first piece is always a WHOLE row.
		// The scheme check keeps a short row ("h") from passing for one.
		if !strings.HasPrefix(ln, "http") || !strings.HasPrefix(link, ln) {
			continue
		}
		spans := []receiptLinkSpan{{row: i, text: ln}}
		rest := link[len(ln):]
		for j := i + 1; j < len(lines) && rest != ""; j++ {
			switch {
			case strings.HasPrefix(lines[j], rest):
				// The last piece; the rest of the row is whatever followed
				// the link in the output.
				spans = append(spans, receiptLinkSpan{row: j, text: rest})
				return spans
			case lines[j] != "" && strings.HasPrefix(rest, lines[j]):
				spans = append(spans, receiptLinkSpan{row: j, text: lines[j]})
				rest = rest[len(lines[j]):]
			default:
				return nil
			}
		}
		return nil
	}
	return nil
}

// receiptLinkCell is one drawn piece of the link's text: where it stands
// on screen, and what it says there.
type receiptLinkCell struct {
	btnRect
	text string
}

// commitReceiptLinkText is the ONE geometry for the link's text in the
// open receipt, read by both the draw and the press handler. Pieces are
// clipped to the panel's inner width: a window made narrower after the
// receipt opened still draws the rows wrapped for the old one.
func (a *App) commitReceiptLinkText() []receiptLinkCell {
	if !a.commitReceiptOpen() || a.commitReceipt.link == "" {
		return nil
	}
	mx, my, mw, _ := a.commitReceiptRect()
	var out []receiptLinkCell
	for _, s := range receiptLinkSpans(a.commitReceipt.lines, a.commitReceipt.link) {
		room := mw - 4 - s.col
		if room < 1 {
			continue
		}
		text := elide(s.text, room)
		out = append(out, receiptLinkCell{
			btnRect: btnRect{x: mx + 2 + s.col, y: my + 5 + s.row, w: runeLen(text)},
			text:    text,
		})
	}
	return out
}
