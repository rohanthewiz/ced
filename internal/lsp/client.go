// =============================================================================
// File: internal/lsp/client.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-09
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// client.go is the JSON-RPC 2.0 transport under the LSP client: framing
// (Content-Length headers over stdio), request/response correlation,
// notification dispatch, and the handful of server→client requests a
// minimal client must answer for gopls not to stall.
//
//	main loop ──Call/Notify──► Client ──stdin──► gopls
//	    ▲                        │
//	    │   onNotify (goroutine) │◄──stdout── readLoop goroutine
//	    └── caller posts a tcell event; only the main loop touches App
//
// Thread model: Call and Notify are safe from any goroutine and never
// block on the pipe: they queue the framed message for the connection's
// writer goroutine (writer.go, N-123). The read loop runs on its own goroutine and calls
// onNotify / resolves pending Calls from there — so onNotify must never
// touch editor state directly; the app layer posts custom tcell events
// instead, the same goroutine→main-loop bridge every background job in
// this codebase uses.

package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rohanthewiz/ced/internal/crash"
)

// callTimeout bounds how long a Call waits for the server's response.
// Definition and hover on a warm gopls answer in tens of milliseconds;
// five seconds covers a cold server still type-checking a big package
// without letting a wedged server leak goroutines forever.
const callTimeout = 5 * time.Second

// message is the JSON-RPC envelope, used for both directions. Which
// fields are set determines the shape: ID+Method = request,
// ID+Result/Error = response, Method alone = notification.
//
// An id is a number OR a string, chosen by whoever asks. ced numbers its own
// requests, so ID stays an integer: it is the key of Client.pending. A server
// may name its requests as it likes, and TypeScript 7 sends "ts1"; that used
// to fail the whole message, and with it the connection, a moment after the
// handshake. Such an id is kept as it was written in peerID, and an answer
// carries it back unread (answerTo). At most one of the two is set.
type message struct {
	JSONRPC string
	ID      *int64
	peerID  json.RawMessage
	Method  string
	Params  json.RawMessage
	Result  json.RawMessage
	Error   *respError
}

// wireMessage is message as it is spelled on the wire, its id still raw.
type wireMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *respError      `json:"error,omitempty"`
}

// UnmarshalJSON reads a message, sorting its id into ID or peerID. A null id
// (an error about a request the peer could not read) counts as none.
func (m *message) UnmarshalJSON(data []byte) error {
	var w wireMessage
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*m = message{JSONRPC: w.JSONRPC, Method: w.Method, Params: w.Params, Result: w.Result, Error: w.Error}
	if len(w.ID) == 0 || string(w.ID) == "null" {
		return nil
	}
	var n int64
	if json.Unmarshal(w.ID, &n) == nil {
		m.ID = &n
	} else {
		m.peerID = w.ID
	}
	return nil
}

// MarshalJSON writes a message with whichever id it holds.
func (m message) MarshalJSON() ([]byte, error) {
	id := m.peerID
	if m.ID != nil {
		id = strconv.AppendInt(nil, *m.ID, 10)
	}
	return json.Marshal(wireMessage{JSONRPC: m.JSONRPC, ID: id, Method: m.Method,
		Params: m.Params, Result: m.Result, Error: m.Error})
}

// isRequest reports whether m asks for an answer: a method and an id of
// either kind.
func (m *message) isRequest() bool {
	return m.Method != "" && (m.ID != nil || m.peerID != nil)
}

// answerTo starts the response to a request, under the id it came with.
func answerTo(m *message) *message {
	return &message{JSONRPC: "2.0", ID: m.ID, peerID: m.peerID}
}

// respError is the JSON-RPC error object of a failed response.
type respError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// codeMethodNotFound is JSON-RPC's code for "I don't have this method".
const codeMethodNotFound = -32601

// ServerError is what a call returns when the server ANSWERED, with an
// error, as opposed to a dead connection or a timeout. The code is kept
// because the answers mean different things: "no such method" is final,
// while "content modified" (-32801, a server still loading) is not.
type ServerError struct {
	Method  string
	Code    int
	Message string
}

// Error names the method, the server's own words and the code.
func (e *ServerError) Error() string {
	return fmt.Sprintf("lsp: %s: %s (code %d)", e.Method, e.Message, e.Code)
}

// IsMethodNotFound reports whether err is a server saying it doesn't speak
// the method, the one refusal that asking again can never change.
func IsMethodNotFound(err error) bool {
	var se *ServerError
	return errors.As(err, &se) && se.Code == codeMethodNotFound
}

// Client is a JSON-RPC connection to one language server process.
type Client struct {
	w  io.Writer
	r  *bufio.Reader
	rc io.Closer // the reader's closer when it has one; see closeReader

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan *message
	closed  bool

	// The writer (writer.go). outbox carries framed messages to
	// writeLoop; queued counts their bytes (under mu). wclosed (under mu)
	// refuses new sends once Close has queued `exit`; stopW tells the
	// writer to drain and hang up; wdone closes when it has. dead closes
	// once (deadOnce) when the connection fails or ends, failErr (under
	// mu) saying why.
	outbox     chan []byte
	queued     int
	wclosed    bool
	stopW      chan struct{}
	wdone      chan struct{}
	dead       chan struct{}
	deadOnce   sync.Once
	failErr    error
	wcloseOnce sync.Once

	// stall / grace are writeStall / closeGrace as they were when the
	// client was built; reaped closes when Close's reaper has finished
	// (the process waited for). See writer.go.
	stall, grace time.Duration
	reaped       chan struct{}

	// closeOnce makes Close idempotent on its own, NOT on `closed`: the
	// read loop sets `closed` when the server exits by itself, and the
	// old early return on it skipped reaping the process (N-126c).
	closeOnce sync.Once

	// ndjson selects newline-delimited JSON framing instead of the LSP
	// Content-Length headers. The Agent Client Protocol (ACP) speaks
	// the same JSON-RPC 2.0 envelope but frames each message as one
	// line — the only wire difference, which is why ACP rides this
	// client rather than getting a transport of its own. Set only by
	// the ACP constructors; zero value keeps LSP framing.
	ndjson bool

	// onNotify receives server→client notifications (method + raw
	// params). Called on the read-loop goroutine — implementations must
	// hand off to their own event loop, not mutate shared state.
	onNotify func(method string, params json.RawMessage)

	// onRequest, when set, answers server→client REQUESTS (id +
	// method): its return value is marshalled into the response, or its
	// error into a JSON-RPC error object. Each invocation runs on its
	// OWN goroutine (never the read loop), so a handler may block while
	// it waits for an answer — a permission prompt waits on the user —
	// without stalling notification delivery. It still must not mutate
	// app state directly; post events and wait on a reply channel. Nil
	// keeps the built-in LSP auto-responder (empty
	// workspace/configuration, null for the rest); ACP sets it because
	// its server requests (permission prompts, fs access) carry real
	// semantics a null can't answer.
	//
	// A hook may DECLINE one method and keep the auto-responder for the
	// rest by returning ErrRequestUnhandled — see that sentinel. ACP
	// hooks never do; the LSP hook does, because it exists to answer
	// exactly one request (workspace/applyEdit) and the auto-responder's
	// workspace/configuration answer is load-bearing for any server that
	// asks (autoRespond says which ones do).
	onRequest func(method string, params json.RawMessage) (any, error)

	// onExit fires once when the read loop ends (server exited, pipe
	// closed, or protocol error). Also called from the read-loop
	// goroutine.
	onExit func(err error)

	// cmd is the spawned server process when the client came from
	// Start; nil for clients built over arbitrary pipes (tests).
	cmd *exec.Cmd

	// caps is the server's declared capability set, captured from the
	// initialize response. Only one member is read today — completion's
	// trigger characters — and it is read because completion is the
	// first verb whose TRIGGER is the server's business rather than the
	// editor's: which characters open the popup is a language fact
	// (`.` in Go, `->` and `::` in C++), and hard-coding it here would
	// be the editor guessing at the server's job.
	//
	// Guarded by mu with the rest of the mutable state: Initialize runs
	// on the start goroutine and the accessors are called from the main
	// loop.
	caps serverCapabilities
}

// serverCapabilities is the slice of the initialize response this client
// keeps. Everything else the server declares is either implied by the
// requests ced sends (it finds out by asking) or unused.
type serverCapabilities struct {
	Completion struct {
		TriggerChars   []string `json:"triggerCharacters"`
		ResolveProvide bool     `json:"resolveProvider"`
	} `json:"completionProvider"`
}

// initializeResult is the response envelope Initialize decodes.
type initializeResult struct {
	Capabilities serverCapabilities `json:"capabilities"`
}

// CompletionTriggerChars returns the characters the server asked to be
// re-consulted on. Empty (including "the server declared no completion
// provider at all") means the caller falls back to its own minimal set —
// see the app layer's completionTriggerChars.
func (c *Client) CompletionTriggerChars() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.caps.Completion.TriggerChars...)
}

// CompletionResolves reports whether the server answers
// completionItem/resolve. A false here is not a degradation: resolve
// only ever enriches the detail pane (see ResolveCompletion).
func (c *Client) CompletionResolves() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.caps.Completion.ResolveProvide
}

// NewClient wraps an existing reader/writer pair (the server's stdout /
// stdin) and starts the read loop. Split from Start so tests can drive
// the protocol over in-memory pipes without spawning a process.
func NewClient(r io.Reader, w io.Writer, onNotify func(string, json.RawMessage), onExit func(error)) *Client {
	c := &Client{
		w:        w,
		r:        bufio.NewReader(r),
		pending:  map[int64]chan *message{},
		onNotify: onNotify,
		onExit:   onExit,
	}
	c.rc, _ = r.(io.Closer)
	c.startLoops()
	return c
}

// Start launches the server binary with args in dir and returns a
// Client wired to its stdio. The caller should have verified the
// binary exists (exec.LookPath) — a missing binary errors here too,
// but checking first keeps "gopls not installed" a silent no-op
// instead of a surfaced failure.
func Start(dir, bin string, args []string, onNotify func(string, json.RawMessage), onExit func(error)) (*Client, error) {
	return StartWithRequests(dir, bin, args, onNotify, nil, onExit)
}

// StartWithRequests is Start for a client that must answer server→client
// REQUESTS as well as notifications — ced's gopls connection does, because
// workspace/applyEdit is how a command-only code action delivers its edit.
//
// It is a separate constructor rather than a parameter on Start for the
// reason NewClientACP is: the hook has to be in place BEFORE the read loop
// starts, so it cannot be assigned afterwards without racing the very
// goroutine that reads it. A hook that declines a method with
// ErrRequestUnhandled leaves the built-in auto-responder in charge of it.
func StartWithRequests(dir, bin string, args []string,
	onNotify func(string, json.RawMessage),
	onRequest func(string, json.RawMessage) (any, error),
	onExit func(error),
) (*Client, error) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	// The server's stderr goes to our stderr, which tcell has taken
	// over — effectively /dev/null. Deliberate: gopls logs are noise
	// for an editor user, and capturing them would need another drain
	// goroutine for no user-visible benefit.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Client{
		w:         stdin,
		r:         bufio.NewReader(stdout),
		rc:        stdout,
		pending:   map[int64]chan *message{},
		onNotify:  onNotify,
		onRequest: onRequest,
		onExit:    onExit,
		cmd:       cmd,
	}
	c.startLoops()
	return c, nil
}

// Call sends a request and blocks until the response arrives, then
// unmarshals its result into result (skipped when result is nil).
// Times out after callTimeout so a wedged server can't hang the
// calling goroutine forever. Safe from any goroutine.
func (c *Client) Call(method string, params, result any) error {
	return c.CallWithTimeout(method, params, result, callTimeout)
}

// CallWithTimeout is Call with an explicit response deadline. It exists
// for requests that legitimately outlive the 5s LSP budget — the
// Copilot device-flow confirmation blocks server-side until the user
// finishes authenticating in a browser, which takes minutes. Callers
// that can't say why they need longer should use Call.
func (c *Client) CallWithTimeout(method string, params, result any, timeout time.Duration) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fmt.Errorf("lsp: connection closed")
	}
	c.nextID++
	id := c.nextID
	ch := make(chan *message, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	if err := c.send(&message{JSONRPC: "2.0", ID: &id, Method: method, Params: marshalParams(params)}); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}

	select {
	case resp := <-ch:
		if resp == nil {
			return fmt.Errorf("lsp: connection closed")
		}
		if resp.Error != nil {
			return &ServerError{Method: method, Code: resp.Error.Code, Message: resp.Error.Message}
		}
		if result != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, result)
		}
		return nil
	case <-time.After(timeout):
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("lsp: %s timed out", method)
	}
}

// Notify sends a fire-and-forget notification. Safe from any goroutine.
func (c *Client) Notify(method string, params any) error {
	return c.send(&message{JSONRPC: "2.0", Method: method, Params: marshalParams(params)})
}

// Close tears the connection down WITHOUT writing or waiting: it queues
// the polite `exit`, tells the writer to drain and close stdin, and
// leaves the rest to a reaper goroutine that kills the process if it has
// not exited within closeGrace (writer.go). A deaf server therefore
// can't block quit or "Restart language server" any more (N-123), and
// the process is always waited for, even one that exited on its own
// (N-126c). Idempotent.
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		// Fire-and-forget only — a full shutdown Call would hold Close
		// for callTimeout on a wedged server, and the editor is exiting
		// or restarting either way. Queued, never written here.
		_ = c.Notify("exit", nil)
		c.mu.Lock()
		c.wclosed = true
		c.mu.Unlock()
		close(c.stopW)
		go c.reap()
	})
}

// send frames one message and queues it for the writer (writer.go). It
// never blocks on the pipe. Framing follows the connection's dialect:
// Content-Length headers for LSP, one JSON object per line for ACP. A
// frame is ONE byte slice, so the single writer can't interleave two
// messages' bytes.
func (c *Client) send(m *message) error {
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var frame []byte
	if c.ndjson {
		// json.Marshal never emits a raw newline inside an object, so
		// body+"\n" is exactly one well-formed ndjson record.
		frame = append(body, '\n')
	} else {
		frame = append([]byte(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))), body...)
	}
	return c.enqueue(frame)
}

// marshalParams pre-encodes params so the envelope marshal can't fail
// halfway. nil params stay nil (the field is omitempty).
func marshalParams(params any) json.RawMessage {
	if params == nil {
		return nil
	}
	b, err := json.Marshal(params)
	if err != nil {
		// Params are always our own structs; a marshal failure is a
		// programming error. Sending null keeps the wire valid.
		return json.RawMessage("null")
	}
	return b
}

// readLoop drains server messages until the pipe closes, routing each
// to the pending Call it answers, the notification callback, or the
// server-request auto-responder.
func (c *Client) readLoop() {
	defer crash.Recover() // the goroutine every constructor launches
	var loopErr error
	for {
		m, err := c.read()
		if err != nil {
			if err != io.EOF {
				loopErr = err
			}
			break
		}
		switch {
		case m.isRequest():
			// Server→client request. A minimal client still has to
			// answer these or gopls blocks waiting (it really does —
			// workspace/configuration gates type-checking).
			c.respondToServer(m)
		case m.ID != nil:
			c.mu.Lock()
			ch := c.pending[*m.ID]
			delete(c.pending, *m.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case m.Method != "":
			if c.onNotify != nil {
				c.onNotify(m.Method, m.Params)
			}
		}
	}

	// Connection over — fail every in-flight Call so nothing blocks
	// until its timeout, stop the writer, and let the owner know. A
	// connection the writer FAILED (the server stopped reading) reports
	// that reason rather than the bare EOF its kill produced.
	c.markDead(errConnClosed)
	if fe := c.failure(); fe != nil && fe != errConnClosed {
		loopErr = fe
	}
	c.mu.Lock()
	for id, ch := range c.pending {
		delete(c.pending, id)
		ch <- nil
	}
	c.mu.Unlock()
	if c.onExit != nil {
		c.onExit(loopErr)
	}
}

// read parses one incoming message in the connection's framing
// dialect — Content-Length headers for LSP, one line per message for
// ACP.
func (c *Client) read() (*message, error) {
	if c.ndjson {
		return readLineMessage(c.r)
	}
	return readMessage(c.r)
}

// ErrRequestUnhandled is what an onRequest hook returns to say "not my
// method" — the request then falls through to the built-in auto-responder
// as though no hook were installed.
//
// It exists because the LSP hook is NARROW. A client that installs a hook
// to answer workspace/applyEdit would otherwise also inherit
// workspace/configuration, which gopls BLOCKS on while type-checking:
// answering it with a null (the honest default for a method a handler
// doesn't know) wedges the server on the first file opened — whenever it
// asks, which under today's handshake it does not (autoRespond). Declining is
// the difference between adding one capability and taking over the whole
// server-request surface.
var ErrRequestUnhandled = errors.New("lsp: request not handled")

// respondToServer answers a server→client request. An installed onRequest
// hook gets first refusal — result on success, a JSON-RPC error object on
// failure, or ErrRequestUnhandled to fall through. The built-in LSP
// auto-responder then applies: the emptiest legal payload.
// workspace/configuration must echo one element per requested item
// (gopls waits on it); everything else — registration, progress-token
// creation, message requests — accepts a null result.
func (c *Client) respondToServer(m *message) {
	if c.onRequest != nil {
		// Each hook invocation gets its own goroutine: ACP request
		// handlers legitimately block for a long time (a permission
		// prompt waits on the user's answer), and the read loop must
		// keep draining streamed notifications and Call responses
		// meanwhile. JSON-RPC correlates responses by id, so replying
		// out of order is legal — and send is writeMu-serialised, so
		// concurrent replies can't interleave bytes.
		go func() {
			defer crash.Recover()
			res, err := c.onRequest(m.Method, m.Params)
			switch {
			case errors.Is(err, ErrRequestUnhandled):
				c.autoRespond(m)
			case err != nil:
				// -32601 (method not found) is the honest default for a
				// request this client declines to handle; the message
				// says why.
				resp := answerTo(m)
				resp.Error = &respError{Code: codeMethodNotFound, Message: err.Error()}
				_ = c.send(resp)
			default:
				raw, _ := json.Marshal(res)
				resp := answerTo(m)
				resp.Result = raw
				_ = c.send(resp)
			}
		}()
		return
	}
	c.autoRespond(m)
}

// autoRespond is the built-in answer for a server request nothing else
// handles: the emptiest payload the spec allows.
//
// The workspace/configuration branch is DEFENSIVE today. initialize does
// not declare workspace.configuration, and the servers that read settings
// this way only ask once a client does: probed on 2026-10-28, gopls,
// pyright, basedpyright, pylsp and typescript-language-server sent no
// such request under ced's handshake. All but pylsp asked for their
// sections as soon as the capability was declared, and `{}` then left
// every default in place (gopls kept the hints initializationOptions had
// switched on). It stays because a server that asks regardless would block
// on an unanswered request, and `{}` per item is the one answer that
// cannot switch anything off.
func (c *Client) autoRespond(m *message) {
	var result any
	if m.Method == "workspace/configuration" {
		var p struct {
			Items []json.RawMessage `json:"items"`
		}
		_ = json.Unmarshal(m.Params, &p)
		empties := make([]any, len(p.Items))
		for i := range empties {
			empties[i] = map[string]any{}
		}
		result = empties
	}
	raw, _ := json.Marshal(result)
	resp := answerTo(m)
	resp.Result = raw
	_ = c.send(resp)
}

// maxMessageBytes caps one inbound message (N-126d). An uncapped
// Content-Length went straight into make([]byte, n): a garbage header
// panicked the read goroutine (`makeslice: len out of range`) and a huge
// one allocated whatever it named. The largest real answers — workspace
// symbols, a big file's semantic data — are a few megabytes.
const maxMessageBytes = 64 << 20

// readMessage parses one Content-Length-framed JSON-RPC message.
// Unknown headers (Content-Type) are skipped; a missing, malformed or
// oversized Content-Length is a hard protocol error — there is no way to
// resynchronise a byte stream once framing is lost.
func readMessage(r *bufio.Reader) (*message, error) {
	contentLen := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break // blank line ends the header block
		}
		if v, ok := strings.CutPrefix(line, "Content-Length:"); ok {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 0 {
				return nil, fmt.Errorf("lsp: bad Content-Length %q", v)
			}
			if n > maxMessageBytes {
				return nil, fmt.Errorf("lsp: message of %d bytes is over the %d-byte cap", n, maxMessageBytes)
			}
			contentLen = n
		}
	}
	if contentLen < 0 {
		return nil, fmt.Errorf("lsp: missing Content-Length header")
	}
	body := make([]byte, contentLen)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	var m message
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("lsp: bad message body: %w", err)
	}
	return &m, nil
}

// -----------------------------------------------------------------------------
// LSP-level convenience wrappers
// -----------------------------------------------------------------------------

// Initialize runs the initialize → initialized handshake for the
// workspace rooted at rootDir. The capability set is the minimal
// honest one: full-text sync, markdown-preferred hover, and the
// publishDiagnostics / definition defaults.
func (c *Client) Initialize(rootDir string) error {
	return c.InitializeWithOptions(rootDir, nil)
}

// InitializeWithOptions is Initialize plus the server-private
// `initializationOptions` blob. It exists for settings a server only
// reads at startup and ships switched OFF — gopls' inlay hints are the
// case in point. nil sends no options at all.
func (c *Client) InitializeWithOptions(rootDir string, options any) error {
	params := map[string]any{
		"processId": os.Getpid(),
		"rootUri":   PathToURI(rootDir),
		// rootPath is deprecated in the spec, but pyright and basedpyright
		// build their workspace from it (or from workspaceFolders) and
		// never read rootUri. With rootUri alone they ran a rootless
		// "<default>" workspace (N-103, measured 2026-11-30 against
		// pyright 1.1.414 / basedpyright 1.40.2): pyrightconfig.json and
		// [tool.pyright] were never loaded, and `from mypkg.util import x`
		// in a subfolder was a false "Import could not be resolved".
		// Every other server ced runs prefers rootUri when both are
		// present, so this only adds the root for the ones that ignored it.
		// workspaceFolders would also work, but it pairs with a client
		// capability that invites folder-change registrations ced has
		// no use for.
		"rootPath": rootDir,
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"synchronization":    map[string]any{"didSave": true},
				"publishDiagnostics": map[string]any{},
				"definition":         map[string]any{},
				// Bare, like definition: linkSupport is deliberately absent,
				// so both answer with plain Locations rather than the
				// LocationLink shape Locations() does not decode.
				"implementation":    map[string]any{},
				"callHierarchy":     map[string]any{},
				"documentHighlight": map[string]any{},
				"inlayHint":         map[string]any{},
				"typeDefinition":    map[string]any{},
				"references":        map[string]any{},
				// Rename is declared bare, without prepareSupport. That
				// option asks the server to validate a position and hand
				// back a placeholder BEFORE the user types a new name, and
				// it buys a round trip ced doesn't need: the word under the
				// cursor already seeds the prompt (cursorWord), and gopls
				// refuses an illegal rename with a better message than a
				// prepare step's silence. Declaring it would also mean
				// handling the request's three response shapes for a check
				// the rename itself repeats.
				"rename": map[string]any{},
				// codeActionLiteralSupport is what makes a server send
				// CodeAction objects (title + kind + a ready-made edit)
				// instead of the 3.8 bare-Command shape, which could only
				// ever be executed blind. The valueSet is the families ced
				// asks about; it is a HINT, not a filter — a server may
				// still answer with kinds outside it, and ParseCodeActions
				// takes whatever arrives.
				//
				// resolveSupport and dataSupport are deliberately absent,
				// the same trade rename makes with prepareSupport. Declaring
				// them tells the server to send actions with NO edit and
				// wait for a codeAction/resolve round trip; not declaring
				// them makes it compute the edits up front, so a picked row
				// applies immediately instead of asking again. The cost is
				// that the server does more work for actions nobody picks —
				// which is its own cheapest work, and it buys away a whole
				// second request shape plus the "the row did nothing"
				// failure it would introduce.
				"codeAction": map[string]any{
					"codeActionLiteralSupport": map[string]any{
						"codeActionKind": map[string]any{
							"valueSet": []string{"quickfix", "refactor", "source"},
						},
					},
				},
				// Hierarchical symbols are the shape worth asking for:
				// gopls nests a type's methods under it, which is what
				// makes the "go to symbol" picker read like an outline
				// rather than an alphabet soup. Servers that can't
				// oblige answer with the flat form anyway, and
				// ParseDocumentSymbols takes either.
				"documentSymbol": map[string]any{
					"hierarchicalDocumentSymbolSupport": true,
				},
				// Plaintext first, unlike hover below: the tooltip that
				// renders this is the hover modal, a dumb text box, and a
				// parameter's documentation is a sentence or two with no
				// sections for markdown to mark out — hover's reasons for
				// preferring markdown don't arise here.
				"signatureHelp": map[string]any{
					"signatureInformation": map[string]any{
						"documentationFormat": []string{"plaintext", "markdown"},
					},
				},
				"hover": map[string]any{
					// MARKDOWN first — the one place ced prefers it, and
					// gopls honours the order. The hover tooltip is still
					// a plain text box, but gopls' markdown hover carries
					// its structure where its plaintext hover does not:
					// the signature in a fence, sections split by `---`,
					// each doc paragraph already on one line, and doc
					// links resolved. Its plaintext form runs signature
					// and doc together with a bare newline, sends a
					// type's method list as unindented lines that read as
					// prose, and trails every doc link's
					// "[Name]: file:///…" definition. What markdown costs
					// — escapes, code spans, link syntax — is rendered
					// down to plain text by hoverLines, which reuses the
					// markdown preview's inline scanner to do it.
					"contentFormat": []string{"markdown", "plaintext"},
				},
				// Completion. Three declarations, each of which changes
				// what the server sends, and each chosen so that what
				// arrives is something ced can actually honour:
				//
				//   - snippetSupport:false. A snippet's `${1:name}` tab
				//     stops need an expansion engine with its own modal
				//     keyboard mode; ced has none, so declaring support
				//     would mean writing placeholder syntax into the
				//     user's buffer. Declining gets literal text
				//     instead, which is exactly what the popup inserts.
				//   - documentationFormat plaintext-first, for the same
				//     reason signature help asks for it: the detail pane
				//     is a dumb text box. (Hover asks for markdown, for
				//     reasons its own entry gives.)
				//   - resolveSupport is ABSENT, the same trade codeAction
				//     makes above. Declaring it tells the server it may
				//     defer additionalTextEdits to a resolve round trip —
				//     and additionalTextEdits is the auto-import, the
				//     single most valuable thing an accepted completion
				//     does. Not declaring it makes the server compute
				//     those edits up front, so an accept applies
				//     immediately and can never half-land while a second
				//     request is in flight. completionItem/resolve is
				//     still WIRED (see ResolveCompletion), but only ever
				//     to enrich documentation for the row being looked
				//     at — never for correctness.
				//
				// contextSupport is what lets the request say WHY it
				// fired (typed a '.', invoked deliberately, re-asking an
				// incomplete list); gopls answers differently for each.
				"completion": map[string]any{
					"contextSupport": true,
					"completionItem": map[string]any{
						"snippetSupport":      false,
						"deprecatedSupport":   true,
						"preselectSupport":    true,
						"documentationFormat": []string{"plaintext", "markdown"},
					},
				},
			},
			// The workspace-edit declaration is what stops a server from
			// asking for something this client would have to refuse after
			// the fact. documentChanges asks for the modern array shape —
			// it is the only one carrying document versions, which is what
			// a staleness check compares against — while the deliberately
			// EMPTY resourceOperations list says, honestly, that ced cannot
			// create, rename or delete files on a server's behalf. A
			// conforming server then declines a package rename ITSELF, with
			// its own reason, before anything has been applied. That is a
			// far better message than one ced could synthesise afterwards.
			// workDoneProgress tells the server it may report what it is busy
			// with ($/progress). The token-creation request that precedes a
			// report is answered by the auto-responder (a null result is the
			// spec's "yes"); the reports themselves are notifications the
			// app layer reads.
			"window": map[string]any{"workDoneProgress": true},
			"workspace": map[string]any{
				"workspaceEdit": map[string]any{
					"documentChanges":    true,
					"resourceOperations": []string{},
				},
				// applyEdit says this client will answer a
				// workspace/applyEdit REQUEST, which is the only way a
				// command-only code action can change anything: the command
				// runs server-side and the edit comes back unprompted.
				// Without it a conforming server has no route to apply what
				// it just computed, and those actions become rows that
				// quietly do nothing.
				// workspace/symbol, declared bare: no resolveSupport, so every
				// hit arrives with its range (see ParseWorkspaceSymbols).
				"symbol":    map[string]any{},
				"applyEdit": true,
				// executeCommand needs no options; declaring it is how the
				// server learns those commands are runnable at all.
				"executeCommand": map[string]any{},
				// didChangeWatchedFiles says this client SENDS on-disk
				// changes (app/lspwatch.go polls for them). gopls has no
				// watcher of its own: without these notifications a file a
				// `git checkout` created never joins its package, and every
				// use of a function declared there reads "undefined".
				// dynamicRegistration is false on purpose: ced decides what
				// it watches (lspServerDef.watch) instead of honouring a
				// server's glob registrations, and servers that do watch
				// for themselves (pyright, rust-analyzer, tsserver) keep
				// doing so exactly as when the capability was absent —
				// they only hand watching to a client that accepts
				// registrations.
				"didChangeWatchedFiles": map[string]any{"dynamicRegistration": false},
			},
		},
	}
	// The response IS read now, where it used to be discarded: completion
	// is the first verb whose trigger set belongs to the server (see
	// serverCapabilities). A response that fails to decode is not fatal —
	// the handshake succeeded, and an empty capability set degrades to
	// the caller's fallback trigger characters.
	if options != nil {
		params["initializationOptions"] = options
	}
	var res initializeResult
	if err := c.Call("initialize", params, &res); err != nil {
		return err
	}
	c.mu.Lock()
	c.caps = res.Capabilities
	c.mu.Unlock()
	return c.Notify("initialized", map[string]any{})
}

// DidOpen announces a newly-opened document with its full text.
func (c *Client) DidOpen(path, languageID string, version int, text string) error {
	return c.Notify("textDocument/didOpen", DidOpenParams{
		TextDocument: TextDocumentItem{
			URI:        PathToURI(path),
			LanguageID: languageID,
			Version:    version,
			Text:       text,
		},
	})
}

// DidChange sends the document's full new text (see DidChangeParams
// for why full sync).
func (c *Client) DidChange(path string, version int, text string) error {
	return c.Notify("textDocument/didChange", DidChangeParams{
		TextDocument:   VersionedTextDocumentIdentifier{URI: PathToURI(path), Version: version},
		ContentChanges: []ContentChange{{Text: text}},
	})
}

// DidSave announces a document was written to disk.
func (c *Client) DidSave(path string) error {
	return c.Notify("textDocument/didSave", DidSaveParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
	})
}

// DidClose announces a document is no longer open in the editor.
func (c *Client) DidClose(path string) error {
	return c.Notify("textDocument/didClose", DidCloseParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
	})
}

// DidChangeWatchedFiles reports files that changed on DISK behind the
// server's back: created, rewritten or deleted by something other than
// the editor's own document sync (a git checkout, another editor, an
// agent). An empty list sends nothing — the protocol has no use for an
// empty notification.
func (c *Client) DidChangeWatchedFiles(changes []FileEvent) error {
	if len(changes) == 0 {
		return nil
	}
	return c.Notify("workspace/didChangeWatchedFiles", DidChangeWatchedFilesParams{Changes: changes})
}

// Definition asks where the symbol at pos is defined. Servers may
// answer with a single Location, an array, or null; all normalise to a
// (possibly empty) slice here so callers only handle one shape.
func (c *Client) Definition(path string, pos Position) ([]Location, error) {
	return c.Locations("textDocument/definition", path, pos)
}

// The two "go to" requests that share definition's exact wire shape —
// same params, same Location | Location[] | null answer. They are named
// constants rather than methods of their own because the only thing that
// differs between the three is the method string, and the app layer's
// connection interface should not grow a member per synonym.
const (
	MethodImplementation = "textDocument/implementation"
	MethodTypeDefinition = "textDocument/typeDefinition"
)

// Locations runs any position → locations request (definition,
// implementation, typeDefinition) and normalises the three legal answer
// shapes to one slice.
//
// The budget is references' 30s rather than the 5s default: definition
// answers from the file's own package, but "who implements this
// interface" is a project-wide question with the same cold-server cost
// as "who uses this symbol".
func (c *Client) Locations(method, path string, pos Position) ([]Location, error) {
	params := TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
		Position:     pos,
	}
	var raw json.RawMessage
	if err := c.CallWithTimeout(method, params, &raw, referencesTimeout); err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var many []Location
	if err := json.Unmarshal(raw, &many); err == nil {
		return many, nil
	}
	var one Location
	if err := json.Unmarshal(raw, &one); err == nil {
		return []Location{one}, nil
	}
	return nil, nil
}

// referencesTimeout is the response deadline for textDocument/references.
// Longer than the 5s general budget because this is the one verb whose
// cost scales with the PROJECT rather than the file: gopls has to type-
// check every package that could import the symbol, and on a cold server
// in a large module that legitimately runs past five seconds. Definition
// and hover answer from the file's own package and keep the default.
const referencesTimeout = 30 * time.Second

// References asks for every use of the symbol at pos. includeDecl adds
// the declaration itself to the list.
//
// Unlike Definition, there is no shape normalisation to do: the spec
// allows only an array or null here, so a single object would be a
// server bug rather than a variant worth tolerating.
func (c *Client) References(path string, pos Position, includeDecl bool) ([]Location, error) {
	params := ReferenceParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
		Position:     pos,
		Context:      ReferenceContext{IncludeDeclaration: includeDecl},
	}
	var raw json.RawMessage
	if err := c.CallWithTimeout("textDocument/references", params, &raw, referencesTimeout); err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var locs []Location
	if err := json.Unmarshal(raw, &locs); err != nil {
		return nil, err
	}
	return locs, nil
}

// renameTimeout is the response deadline for textDocument/rename.
//
// It borrows references' 30s budget for references' reason and then some:
// a rename IS a project-wide reference search — gopls has to type-check
// every package that could import the symbol — plus the work of building
// an edit for every file that search turned up. If any verb in this client
// deserves more than the 5s default, it is this one, and a timeout here is
// especially expensive to the user, who has already typed the new name.
const renameTimeout = 30 * time.Second

// Rename asks the server to rewrite every binding of the symbol at pos to
// newName, and returns the workspace edit it wants applied. Applying it is
// the caller's business (see app/workspaceedit.go); this only asks.
//
// A nil edit with a nil error is a REAL ANSWER, not a failure — it is what
// a server sends when the rename is legal but changes nothing. The two
// ways a server refuses are an RPC error, whose message carries the reason
// ("renaming this package is not supported"), and an edit that also names
// resource operations, which the app layer refuses by name because ced
// declared at initialize that it cannot perform them.
func (c *Client) Rename(path string, pos Position, newName string) (*WorkspaceEdit, error) {
	params := RenameParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
		Position:     pos,
		NewName:      newName,
	}
	var raw json.RawMessage
	if err := c.CallWithTimeout("textDocument/rename", params, &raw, renameTimeout); err != nil {
		return nil, err
	}
	return ParseWorkspaceEdit(raw), nil
}

// executeCommandTimeout is the response deadline for
// workspace/executeCommand, and it is the longest in this client by a wide
// margin for a reason no other call has: THE USER IS INSIDE IT.
//
// A command-only code action runs server-side and then sends
// workspace/applyEdit back — a request ced answers by planning the edit and,
// when it reaches files the user never opened, asking them to confirm. The
// server is still blocked in executeCommand while that confirmation sits on
// screen, so the budget has to cover a human reading a dialog, not a
// type-check. Commands that shell out (a dependency upgrade, a code
// generator) spend real time too. The app layer's own wait on the applyEdit
// answer is deliberately shorter, so a user who walks away releases the
// server rather than the other way round.
const executeCommandTimeout = 2 * time.Minute

// CodeActions asks what the server can do to the given range: quick fixes
// for the diagnostics on it, refactorings, source-level transformations.
//
// diags are the client's copy of the server's diagnostics for that range,
// echoed back verbatim — that is how a quick fix is matched to the problem
// it fixes. The 5s default budget applies: unlike references and rename,
// this question is scoped to one file's own package.
func (c *Client) CodeActions(path string, rng Range, diags []Diagnostic) ([]CodeAction, error) {
	params := CodeActionParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
		Range:        rng,
		Context:      CodeActionContext{Diagnostics: diags},
	}
	// The spec makes context.diagnostics required, and "none" is an empty
	// array rather than null — a server is entitled to refuse the latter.
	if params.Context.Diagnostics == nil {
		params.Context.Diagnostics = []Diagnostic{}
	}
	var raw json.RawMessage
	if err := c.Call("textDocument/codeAction", params, &raw); err != nil {
		return nil, err
	}
	return ParseCodeActions(raw), nil
}

// ExecuteCommand runs one of the server's own commands — the second half of
// a code action that carried no edit of its own.
//
// The result is discarded deliberately: a command's return value is
// server-private, and the part that concerns the editor arrives separately
// as a workspace/applyEdit request DURING this call. What this reports is
// only whether the command itself failed.
func (c *Client) ExecuteCommand(cmd string, args []json.RawMessage) error {
	return c.CallWithTimeout("workspace/executeCommand",
		ExecuteCommandParams{Command: cmd, Arguments: args}, nil, executeCommandTimeout)
}

// SignatureHelpAt asks which callable the position sits inside and which
// of its parameters is being typed, normalised to the flat editor-facing
// form (see ParseSignatureHelp). A nil result with a nil error means the
// position is not inside a call — a real answer, not a failure.
func (c *Client) SignatureHelpAt(path string, pos Position) (*Signature, error) {
	params := TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
		Position:     pos,
	}
	var raw json.RawMessage
	if err := c.Call("textDocument/signatureHelp", params, &raw); err != nil {
		return nil, err
	}
	return ParseSignatureHelp(raw), nil
}

// DocumentSymbols asks for every symbol declared in path, normalised to
// the flat editor-facing form (see ParseDocumentSymbols for why both
// response shapes collapse here rather than at the call site). A nil
// slice with a nil error means "this document declares nothing" — which
// is a real answer for an empty file, not a failure.
func (c *Client) DocumentSymbols(path string) ([]Symbol, error) {
	params := DocumentSymbolParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
	}
	var raw json.RawMessage
	if err := c.Call("textDocument/documentSymbol", params, &raw); err != nil {
		return nil, err
	}
	return ParseDocumentSymbols(raw), nil
}

// HoverAt asks for hover documentation at pos. A nil result with nil
// error means "the server has nothing to say here".
func (c *Client) HoverAt(path string, pos Position) (*Hover, error) {
	params := TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: PathToURI(path)},
		Position:     pos,
	}
	var raw json.RawMessage
	if err := c.Call("textDocument/hover", params, &raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var h Hover
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil, err
	}
	return &h, nil
}
