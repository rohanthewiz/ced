// =============================================================================
// File: internal/app/catsfill.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// catsfill.go is focus mode's other half inside cats (N-185): ced puts its own
// panels and bars away (focusmode.go), and asks the host to do the same with
// its sidebar, tab bar and pane header.
//
//	focus mode        ced asks cats          the window
//	───────────────   ────────────────────   ─────────────────────────────
//	entered           pane.fill on           this pane, edge to edge
//	left, or reset    pane.fill off          as it was
//	ced exits         pane.fill off, waited  as it was, for the shell
//	focus moves away  nothing                cats gives it back by itself
//
// Design choices:
//
//   - Nothing hangs on the answer. A cats without the verb, a refusal, a dead
//     socket: focus mode is then what it is in any other terminal, and the
//     user, who asked for less on the screen, isn't told about a sidebar.
//   - The two halves come apart, and that is left alone. cats ends a fill when
//     the user goes to another pane or presses its own chord, and sends no
//     event for it. ced stays in focus mode, and doesn't ask again when the
//     focus returns: it can't tell "I looked at the agent for a second" from
//     "I wanted my sidebar back", and cats' chord brings the window back.
//   - Only what was asked for is given back (catsState.filled). A pane the
//     user filled by hand isn't emptied by a ced that quits without ever
//     having been in focus mode.
//   - The requests go out one behind the other. Each is its own connection on
//     its own goroutine, so a quick there-and-back could otherwise arrive as
//     off, on, and leave the window filled by an editor that has every panel
//     up again.

package app

import (
	"time"

	"github.com/rohanthewiz/ced/internal/cats"
	"github.com/rohanthewiz/ced/internal/crash"
)

// catsFillCloseWait bounds how long an exit waits for the window to be given
// back. A healthy host answers at once; the bound is for one that is
// wedged, which must not hold up a quit. A package var so tests can set it.
var catsFillCloseWait = cats.ProbeTimeout

// catsFillWindow asks the host to give this pane the whole window. The pane is
// always named: without one the host would fill the window used last with
// whatever is in it, so a ced that doesn't know its own id doesn't ask.
func (a *App) catsFillWindow() {
	if !a.catsTier1() || !a.cats.selfOK {
		return
	}
	a.cats.filled = true
	a.catsSendFill(true)
}

// catsUnfillWindow gives the window back, if this ced asked for it. Not gated
// on catsTier1: the link may be down for a moment just now, and a request to
// a host that is gone fails without harm.
func (a *App) catsUnfillWindow() {
	if !a.cats.filled {
		return
	}
	a.cats.filled = false
	a.catsSendFill(false)
}

// catsSendFill sends one request, after the one before it has been answered.
//
//	on ──▶ answered ──▶ done₁
//	                      └─▶ off ──▶ answered ──▶ done₂ ◀── an exit waits here
func (a *App) catsSendFill(on bool) {
	client, self := a.cats.client, a.cats.self
	prev, done := a.cats.fillDone, make(chan struct{})
	a.cats.fillDone = done
	go func() {
		defer crash.Recover()
		defer close(done)
		if prev != nil {
			<-prev // ends: every call before this one has a timeout
		}
		_ = client.PaneFill(self, on)
	}()
}

// catsFillClose gives the window back on the way out, and waits for it: the
// process is about to end, and a goroutine still dialing would end with it. The
// pane usually lives on as a shell, which would be left without cats' sidebar
// and tabs. Also waits for a request already on its way, from a user who left
// focus mode and quit in the same breath.
func (a *App) catsFillClose() {
	a.catsUnfillWindow()
	if a.cats.fillDone == nil {
		return
	}
	select {
	case <-a.cats.fillDone:
	case <-time.After(catsFillCloseWait):
	}
}
