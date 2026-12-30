// =============================================================================
// File: internal/cats/client_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-08-12
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package cats

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// -----------------------------------------------------------------------------
// Scaffolding shared by every test in this package
// -----------------------------------------------------------------------------

// sockPath returns a socket path short enough to bind. Unix socket paths
// are capped at ~104 bytes by the kernel and macOS's t.TempDir() burns most
// of that on $TMPDIR plus the test name, so this is a hard requirement of
// the transport rather than tidiness (internal/remote's tests carry the same
// note for the same reason).
func sockPath(t *testing.T) string {
	t.Helper()
	base := os.TempDir()
	if fi, err := os.Stat("/tmp"); err == nil && fi.IsDir() {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "cats")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "s")
}

// fakeServer is a stand-in control socket. Each accepted connection is
// handed to handle, which reads one request and decides what to write back —
// the same one-shot shape the real server has.
type fakeServer struct {
	t      *testing.T
	ln     net.Listener
	path   string
	reqs   chan request // every request the server saw, for assertions
	handle func(req request, conn net.Conn)
}

// rawRequest mirrors request with Params kept raw, so a test can assert on
// the exact JSON a wrapper produced rather than on a round-tripped struct.
type rawRequest struct {
	ID     string          `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// startFake binds a fake control server and serves until the test ends.
func startFake(t *testing.T, handle func(req request, conn net.Conn)) *fakeServer {
	t.Helper()
	path := sockPath(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &fakeServer{t: t, ln: ln, path: path, reqs: make(chan request, 16), handle: handle}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

// serve reads one request from a connection and lets the test's handler
// answer it.
func (s *fakeServer) serve(conn net.Conn) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}
	var raw rawRequest
	if err := json.Unmarshal(line, &raw); err != nil {
		return
	}
	req := request{ID: raw.ID, Method: raw.Method, Params: raw.Params}
	select {
	case s.reqs <- req:
	default:
	}
	if s.handle != nil {
		s.handle(req, conn)
	}
}

// reply writes a success response carrying data (nil for none).
func reply(t *testing.T, conn net.Conn, data any) {
	t.Helper()
	var raw json.RawMessage
	if data != nil {
		b, err := json.Marshal(data)
		if err != nil {
			t.Fatalf("marshal reply: %v", err)
		}
		raw = b
	}
	b, _ := json.Marshal(response{ID: "ced", OK: true, Data: raw})
	_, _ = conn.Write(append(b, '\n'))
}

// nextReq returns the request the server saw, failing if none arrives.
func (s *fakeServer) nextReq() request {
	s.t.Helper()
	select {
	case r := <-s.reqs:
		return r
	case <-time.After(2 * time.Second):
		s.t.Fatal("no request reached the server")
		return request{}
	}
}

// params re-marshals a captured request's params for string assertions.
func params(t *testing.T, req request) string {
	t.Helper()
	b, err := json.Marshal(req.Params)
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	return string(b)
}

// -----------------------------------------------------------------------------
// Tests
// -----------------------------------------------------------------------------

// A call round-trips: the method reaches the server and the reply's data
// lands in the caller's struct.
func TestCallRoundTrip(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		reply(t, conn, Pong{Protocol: 1, Service: "catway"})
	})
	pong, err := NewClient(s.path).Ping()
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	if pong.Service != "catway" || pong.Protocol != 1 {
		t.Fatalf("got %+v", pong)
	}
	if got := s.nextReq().Method; got != MethodPing {
		t.Fatalf("method = %q", got)
	}
}

// A server that answers ok:false surfaces its message, not a generic
// failure — the message is the only thing a caller can put in a flash.
func TestCallServerError(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		b, _ := json.Marshal(response{ID: "ced", OK: false, Error: "pane 9 not found"})
		_, _ = conn.Write(append(b, '\n'))
	})
	err := NewClient(s.path).PaneFocus(9)
	if err == nil || !strings.Contains(err.Error(), "pane 9 not found") {
		t.Fatalf("err = %v", err)
	}
}

// A missing socket fails rather than hanging or panicking: this is the
// everyday Tier-0 path, reached whenever cats has gone away.
func TestCallDeadSocket(t *testing.T) {
	if err := NewClient(sockPath(t)).PaneFocus(1); err == nil {
		t.Fatal("expected an error dialing a socket that does not exist")
	}
	if err := NewClient("").PaneFocus(1); err == nil {
		t.Fatal("expected an error with no socket configured")
	}
}

// A reply bigger than a bufio line buffer decodes intact. Guards the
// decoder choice in Call: reading a "line" would truncate a large capture
// or config payload.
func TestCallLargeReply(t *testing.T) {
	big := strings.Repeat("x", 64*1024)
	s := startFake(t, func(req request, conn net.Conn) {
		reply(t, conn, struct {
			Text string `json:"text"`
		}{big})
	})
	got, err := NewClient(s.path).Read(1, [2]uint32{0, 0}, [2]uint32{9, 9}, false)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got) != len(big) {
		t.Fatalf("got %d bytes, want %d", len(got), len(big))
	}
}

// ResolvePane decodes the "p_<n>" handle with no round trip, and resolves
// the public "w1:p3" form against pane.list. The translation is what every
// self-addressing command depends on.
func TestResolvePane(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		reply(t, conn, PaneListResult{Panes: []PaneInfo{
			{Pane: 4, Handle: "w1:p2"},
			{Pane: 7, Handle: "w1:p3", Agent: "claude", AgentState: "working"},
		}})
	})
	c := NewClient(s.path)

	id, err := c.ResolvePane("p_12")
	if err != nil || id != 12 {
		t.Fatalf("p_12 → %d, %v", id, err)
	}
	select {
	case r := <-s.reqs:
		t.Fatalf("p_ form should need no round trip, saw %q", r.Method)
	default:
	}

	if id, err = c.ResolvePane("w1:p3"); err != nil || id != 7 {
		t.Fatalf("w1:p3 → %d, %v", id, err)
	}
	if _, err = c.ResolvePane("w9:p9"); err == nil {
		t.Fatal("expected an error for a handle no pane claims")
	}
}

// The wrappers put the fields on the wire under the names cats reads them
// by. A silent rename here is the failure mode this whole file exists to
// catch, since the server answers a malformed params block with a plain
// error a caller can only report.
func TestWrapperWireShapes(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		switch req.Method {
		case MethodTabCreate:
			reply(t, conn, TabCreateResult{Num: 3, Pane: 11})
		case MethodPathList:
			reply(t, conn, PathListResult{Dir: "/w", Exists: true, Recents: []string{"/a"}})
		case MethodConfigGet:
			reply(t, conn, ConfigGetResult{Theme: ConfigTheme{Name: "dark"}})
		default:
			reply(t, conn, nil)
		}
	})
	c := NewClient(s.path)
	pane := uint32(7)

	if _, err := c.PaneSplit(SplitParams{Pane: &pane, Direction: SplitVertical}); err != nil {
		t.Fatalf("split: %v", err)
	}
	if got := params(t, s.nextReq()); got != `{"pane":7,"direction":"v"}` {
		t.Fatalf("split params = %s", got)
	}

	// The spawn trio is omitempty across the board: a bare split must go on
	// the wire exactly as it did before those fields existed, or an older cats
	// would see an empty command and try to exec nothing.
	if _, err := c.PaneSplit(SplitParams{Direction: SplitHorizontal,
		Cwd: "/w", Command: []string{"ced", "a.go"}}); err != nil {
		t.Fatalf("split with argv: %v", err)
	}
	if got := params(t, s.nextReq()); got != `{"direction":"h","cwd":"/w","command":["ced","a.go"]}` {
		t.Fatalf("split-with-argv params = %s", got)
	}

	// submit=false is the staged form and must be omitted, not sent as
	// true by accident: the difference is whether the agent runs it.
	if err := c.PaneSendInput(7, "hello", false); err != nil {
		t.Fatalf("send_input: %v", err)
	}
	if got := params(t, s.nextReq()); got != `{"pane":7,"text":"hello"}` {
		t.Fatalf("send_input params = %s", got)
	}

	// Off has to be on the wire as false: without the field the host toggles.
	for on, want := range map[bool]string{true: `{"pane":7,"on":true}`, false: `{"pane":7,"on":false}`} {
		if err := c.PaneFill(7, on); err != nil {
			t.Fatalf("pane.fill: %v", err)
		}
		if got := params(t, s.nextReq()); got != want {
			t.Fatalf("pane.fill params = %s, want %s", got, want)
		}
	}

	if err := c.ChatSend("what is this"); err != nil {
		t.Fatalf("chat.send: %v", err)
	}
	if got := params(t, s.nextReq()); got != `{"text":"what is this"}` {
		t.Fatalf("chat.send params = %s", got)
	}

	res, err := c.TabCreate(TabCreateParams{Title: "ced", Cwd: "/w", Command: []string{"ced", "/w/x.go"}})
	if err != nil || res.Pane != 11 || res.Num != 3 {
		t.Fatalf("tab.create → %+v, %v", res, err)
	}
	if got := params(t, s.nextReq()); got != `{"title":"ced","cwd":"/w","command":["ced","/w/x.go"]}` {
		t.Fatalf("tab.create params = %s", got)
	}

	pl, err := c.PathList("", nil, true)
	if err != nil || len(pl.Recents) != 1 {
		t.Fatalf("path.list → %+v, %v", pl, err)
	}
	if got := params(t, s.nextReq()); got != `{"recents":true}` {
		t.Fatalf("path.list params = %s", got)
	}

	cfg, err := c.ConfigGet()
	if err != nil || cfg.Theme.Name != "dark" {
		t.Fatalf("config.get → %+v, %v", cfg, err)
	}
}

// pane.list carries the agent metadata a sibling-agent surface reads, so
// the mirror keeps those fields rather than only the identity ones.
func TestPaneListAgentFields(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		reply(t, conn, PaneListResult{Panes: []PaneInfo{
			{Pane: 7, Handle: "w1:p3", Agent: "claude", AgentState: "blocked", Cwd: "/w", Focused: true},
		}})
	})
	panes, err := NewClient(s.path).PaneList()
	if err != nil || len(panes) != 1 {
		t.Fatalf("pane.list → %v, %v", panes, err)
	}
	p := panes[0]
	if p.Agent != "claude" || p.AgentState != "blocked" || p.Cwd != "/w" || !p.Focused {
		t.Fatalf("got %+v", p)
	}
}

// workspace.list decodes the fields the recent-folder ladder reads, and
// agent.focus addresses its pane the way cats' PaneParams spells it.
func TestWorkspaceListAndAgentFocus(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		switch req.Method {
		case MethodWorkspaceList:
			reply(t, conn, WorkspaceListResult{Workspaces: []WorkspaceEntry{
				{ID: "w1", Name: "ced", Active: true},
				{ID: "w2", Name: "cats", Asleep: true, Locked: true, Host: "devbox", Cwd: "/w/cats"},
			}})
		default:
			reply(t, conn, nil)
		}
	})
	c := NewClient(s.path)

	wss, err := c.WorkspaceList()
	if err != nil || len(wss) != 2 {
		t.Fatalf("workspace.list → %v, %v", wss, err)
	}
	if w := wss[1]; w.ID != "w2" || !w.Asleep || !w.Locked || w.Host != "devbox" || w.Cwd != "/w/cats" || wss[0].Name != "ced" {
		t.Fatalf("got %+v", wss)
	}
	_ = s.nextReq()

	if err := c.AgentFocus(21); err != nil {
		t.Fatalf("agent.focus: %v", err)
	}
	req := s.nextReq()
	if req.Method != MethodAgentFocus || params(t, req) != `{"pane":21}` {
		t.Fatalf("agent.focus request = %s %s", req.Method, params(t, req))
	}

	// tab.create's workspace rides the wire only when set.
	if _, err := c.TabCreate(TabCreateParams{Cwd: "/w", Workspace: "w2"}); err != nil {
		t.Fatalf("tab.create: %v", err)
	}
	if got := params(t, s.nextReq()); got != `{"cwd":"/w","workspace":"w2"}` {
		t.Fatalf("tab.create params = %s", got)
	}
}

// -----------------------------------------------------------------------------
// capture and pane.wait_for_output
// -----------------------------------------------------------------------------

// capture asks for whole rows of a pane's buffer, unwrapped and without VT
// styling — the shape every consumer here needs, because the text ends up in
// a ced buffer being diffed.
func TestCaptureWireShape(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		reply(t, conn, map[string]string{"text": "line one\nline two\n"})
	})
	text, err := NewClient(s.path).Capture(7, CaptureRecent, 2000, true)
	if err != nil || text != "line one\nline two\n" {
		t.Fatalf("capture → %q, %v", text, err)
	}
	req := s.nextReq()
	if req.Method != MethodCapture {
		t.Fatalf("method = %s", req.Method)
	}
	// ansi is absent because it is never sent: escapes in a diff are noise.
	if got := params(t, req); got != `{"pane":7,"scope":1,"lines":2000,"unwrap":true}` {
		t.Fatalf("capture params = %s", got)
	}
}

// The wait's timeout crosses the wire in milliseconds and is clamped to the
// server's own cap — asking for more only makes this side's arithmetic
// disagree with the server's.
func TestWaitForOutputWireShapeAndClamp(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		reply(t, conn, map[string]any{"matched": true, "text": "[ced run 1.2] exit:0"})
	})
	c := NewClient(s.path)

	matched, text, err := c.WaitForOutput(7, "exit:[0-9]+", true, 2*time.Second)
	if err != nil || !matched || text != "[ced run 1.2] exit:0" {
		t.Fatalf("wait → %v, %q, %v", matched, text, err)
	}
	req := s.nextReq()
	if req.Method != MethodWaitOutput {
		t.Fatalf("method = %s", req.Method)
	}
	if got := params(t, req); got != `{"pane":7,"pattern":"exit:[0-9]+","regex":true,"timeout_ms":2000}` {
		t.Fatalf("wait params = %s", got)
	}

	// Zero and over-cap both become the cap.
	for _, d := range []time.Duration{0, time.Hour} {
		if _, _, err := c.WaitForOutput(7, "x", false, d); err != nil {
			t.Fatalf("wait(%v): %v", d, err)
		}
		want := `{"pane":7,"pattern":"x","timeout_ms":` +
			strconv.Itoa(int(MaxWaitTimeout/time.Millisecond)) + `}`
		if got := params(t, s.nextReq()); got != want {
			t.Fatalf("wait(%v) params = %s, want %s", d, got, want)
		}
	}
}

// matched=false is an ANSWER, not an error: the marker never appeared. A
// caller reports that differently from a socket that refused, so the two must
// not arrive looking the same.
func TestWaitForOutputTimeoutIsNotAnError(t *testing.T) {
	s := startFake(t, func(req request, conn net.Conn) {
		reply(t, conn, map[string]any{"matched": false})
	})
	matched, _, err := NewClient(s.path).WaitForOutput(7, "x", false, time.Second)
	if err != nil {
		t.Fatalf("a clean timeout must not be an error: %v", err)
	}
	if matched {
		t.Fatal("matched should be false")
	}
}

// The wait dials through a COPY of the client, so the nil check every other
// verb gets inside Call has to be made explicitly — a nil client here would
// otherwise panic instead of degrading.
func TestWaitForOutputOnANilClient(t *testing.T) {
	var c *Client
	if _, _, err := c.WaitForOutput(1, "x", false, time.Second); err == nil {
		t.Fatal("a nil client must report, not panic")
	}
	// And the shared client is never widened by a wait: a Client is shared
	// across goroutines, so a minutes-long timeout leaking into it would make
	// every unrelated call hang on a dead socket.
	live := NewClient("/nonexistent/socket")
	_, _, _ = live.WaitForOutput(1, "x", false, time.Minute)
	if live.Timeout != 0 {
		t.Fatalf("the shared client's timeout was mutated to %v", live.Timeout)
	}
}

// pane.split's answer is the capability signal for two things at once, so
// both readings are pinned. A current host names the pane; an older one
// answers `ok` with no data at all, which must decode to zero rather than to
// an error — a caller that treated it as a failure would report a split that
// visibly happened as one that did not.
func TestPaneSplitResult(t *testing.T) {
	var withData bool
	s := startFake(t, func(req request, conn net.Conn) {
		if withData {
			reply(t, conn, SplitResult{Pane: 42})
			return
		}
		reply(t, conn, nil)
	})
	c := NewClient(s.path)

	withData = true
	res, err := c.PaneSplit(SplitParams{Direction: SplitVertical})
	if err != nil || res.Pane != 42 {
		t.Fatalf("modern host: res=%+v err=%v", res, err)
	}

	withData = false
	res, err = c.PaneSplit(SplitParams{Direction: SplitVertical})
	if err != nil {
		t.Fatalf("an older host's dataless ok is not an error: %v", err)
	}
	if res.Pane != 0 {
		t.Fatalf("res = %+v, want a zero pane", res)
	}
}

// clipboard.read carries no params and answers a text/truncated pair. An
// empty clipboard is a successful answer with an empty string, which has to
// stay distinguishable from a failure — "nothing copied yet" is a normal
// state, and an editor that reported it as an error would show one every
// time a fresh session tried the verb.
func TestClipboardRead(t *testing.T) {
	var payload ClipboardData
	s := startFake(t, func(req request, conn net.Conn) {
		reply(t, conn, payload)
	})
	c := NewClient(s.path)

	payload = ClipboardData{Text: "hello", Truncated: true}
	d, err := c.ClipboardRead()
	if err != nil || d.Text != "hello" || !d.Truncated {
		t.Fatalf("read = %+v, err = %v", d, err)
	}
	req := s.nextReq()
	if req.Method != MethodClipboardRead || params(t, req) != "null" {
		t.Fatalf("request = %s %s, want a bare clipboard.read", req.Method, params(t, req))
	}

	payload = ClipboardData{}
	d, err = c.ClipboardRead()
	if err != nil {
		t.Fatalf("an empty clipboard is not an error: %v", err)
	}
	if d.Text != "" || d.Truncated {
		t.Fatalf("read = %+v, want the zero value", d)
	}
}
