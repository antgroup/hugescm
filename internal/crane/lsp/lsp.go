// Package lsp is crane's small Language Server Protocol client. It speaks
// JSON-RPC over stdio to one server per repository and asks for document
// symbols, definitions, hovers, completions and workspace symbols. No
// third-party LSP or tree-sitter dependency: the protocol surface is the
// few messages these features need.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/antgroup/hugescm/internal/crane/i18n"
)

// MaxDocumentBytes bounds the text a request may carry. Editors still show
// larger files; only symbol extraction gives up honestly.
const MaxDocumentBytes = 512 << 10

const (
	initTimeout    = 30 * time.Second
	requestTimeout = 30 * time.Second
	idleTimeout    = 3 * time.Minute
	maxMessageSize = 16 << 20
	maxStderr      = 8 << 10
)

// Spec names the server for a file type.
type Spec struct {
	Command     string
	Args        []string
	LanguageID  string
	InstallHint string
	Settings    map[string]any
}

// SpecFor maps a file to its language server.
func SpecFor(path string) (Spec, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return Spec{
			Command:     "gopls",
			LanguageID:  "go",
			InstallHint: "go install golang.org/x/tools/gopls@latest",
			Settings:    map[string]any{"gopls": map[string]any{"staticcheck": false}},
		}, true
	}
	return Spec{}, false
}

// Ready reports whether the file type has a server and that server can
// be found. A false answer is a human sentence plus an optional install
// hint.
func Ready(path string) (note, hint string, ok bool) {
	spec, ok := SpecFor(path)
	if !ok {
		return i18n.T("No symbol provider for this file type"), "", false
	}
	if _, found := resolve(spec); !found {
		return i18n.Sprintf("%s is not installed", spec.Command), i18n.Sprintf("Install it with: %s", spec.InstallHint), false
	}
	return "", "", true
}

// resolve finds the server binary. A GUI app often lacks the shell's
// PATH, so gopls also gets the standard `go install` locations.
func resolve(spec Spec) (string, bool) {
	if p, err := exec.LookPath(spec.Command); err == nil {
		return p, true
	}
	if spec.Command != "gopls" {
		return "", false
	}
	var dirs []string
	if bin := os.Getenv("GOBIN"); bin != "" {
		dirs = append(dirs, bin)
	}
	for _, gp := range filepath.SplitList(os.Getenv("GOPATH")) {
		if gp != "" {
			dirs = append(dirs, filepath.Join(gp, "bin"))
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "go", "bin"))
	}
	name := "gopls"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, dir := range dirs {
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return p, true
		}
	}
	return "", false
}

// Symbol is one document symbol, already in editor coordinates: a
// zero-based line and a byte column inside that line.
type Symbol struct {
	Name   string
	Detail string
	Kind   int
	Line   int
	Col    int
	Depth  int
	// Path is the file the symbol lives in (document symbols carry the
	// request's path; workspace symbols carry the target's).
	Path string
	// UTF16 marks Col as the protocol's UTF-16 column, for results whose
	// target text the caller has not read yet.
	UTF16 bool
}

// Manager owns at most one server process per repository. It starts the
// server lazily, reuses it across requests, and stops it after a quiet
// stretch so an unused picker does not leave gopls resident forever.
type Manager struct {
	mu       sync.Mutex
	client   *client
	root     string
	command  string
	lastUsed time.Time
	inFlight int
	idle     *time.Timer
	// onDiagnostics receives publishDiagnostics from the reader goroutine.
	onDiagnostics func(PublishDiagnostics)
}

var defaultManager Manager

// Symbols asks the server for path's document symbols. text is the
// editor buffer, so unsaved edits are what the server sees.
func Symbols(ctx context.Context, root, path, text string) ([]Symbol, error) {
	return defaultManager.Symbols(ctx, root, path, text)
}

// Close stops the manager's server, if any.
func Close() { defaultManager.Close() }

// Symbols is the manager's request entry.
func (m *Manager) Symbols(ctx context.Context, root, path, text string) ([]Symbol, error) {
	spec, ok := SpecFor(path)
	if !ok {
		return nil, fmt.Errorf("no language server for %s", filepath.Ext(path))
	}
	if len(text) > MaxDocumentBytes {
		return nil, fmt.Errorf("file is too large for symbols")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	command, found := resolve(spec)
	if !found {
		return nil, fmt.Errorf("%s is not installed", spec.Command)
	}
	c, err := m.acquire(ctx, root, spec, command)
	if err != nil {
		return nil, err
	}
	defer m.release()

	syms, err := c.documentSymbols(ctx, path, text, spec.LanguageID)
	if err != nil {
		// A protocol or pipe failure deserves a fresh process next time. A
		// cancelled/timed-out request leaves a healthy server behind.
		if ctx.Err() == nil {
			m.drop(c)
		}
		return nil, err
	}
	return syms, nil
}

func (m *Manager) acquire(ctx context.Context, root string, spec Spec, command string) (*client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client != nil && (m.root != root || m.command != command) {
		m.stopLocked()
	}
	if m.client == nil {
		c, err := startClient(ctx, root, spec, command, m.onDiagnostics)
		if err != nil {
			return nil, err
		}
		m.client, m.root, m.command = c, root, command
	}
	m.inFlight++
	m.lastUsed = time.Now()
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	return m.client, nil
}

func (m *Manager) release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inFlight > 0 {
		m.inFlight--
	}
	m.lastUsed = time.Now()
	if m.inFlight == 0 && m.client != nil && m.idle == nil {
		m.idle = time.AfterFunc(idleTimeout, m.expire)
	}
}

func (m *Manager) expire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inFlight == 0 && m.client != nil && time.Since(m.lastUsed) >= idleTimeout &&
		!m.client.hasPinned() {
		m.stopLocked()
	}
}

func (m *Manager) drop(c *client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client == c {
		m.stopLocked()
	}
}

func (m *Manager) stopLocked() {
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	if m.client != nil {
		m.client.Close()
	}
	m.client, m.root, m.command = nil, "", ""
}

// Close stops the manager and its server.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

// ---- the process and its JSON-RPC transport ----

type response struct {
	result json.RawMessage
	err    error
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (e *rpcError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("language server error %d", e.Code)
	}
	return e.Message
}

type client struct {
	cmd    *exec.Cmd
	w      io.WriteCloser
	r      *bufio.Reader
	writeM sync.Mutex
	seq    atomic.Int64

	settings map[string]any

	pendingM sync.Mutex
	pending  map[string]chan response

	mu  sync.Mutex
	err error
	// onDiagnostics is read on the reader goroutine; setDiagnosticsHandler
	// guards it with mu.
	onDiagnostics func(PublishDiagnostics)

	docMu  sync.Mutex // one didOpen/didChange/didClose at a time
	docs   map[string]docState
	pinned map[string]bool

	done chan struct{}
	once sync.Once
}

// docState is one open document's protocol version and text.
type docState struct {
	version int
	text    string
}

func startClient(ctx context.Context, root string, spec Spec, command string, onDiagnostics func(PublishDiagnostics)) (*client, error) {
	cmd := exec.Command(command, spec.Args...)
	cmd.Dir = root
	stderr := &tailBuffer{limit: maxStderr}
	cmd.Stderr = stderr
	w, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	r, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s: %w", spec.Command, err)
	}
	c := &client{
		cmd:           cmd,
		w:             w,
		r:             bufio.NewReader(r),
		settings:      spec.Settings,
		pending:       map[string]chan response{},
		docs:          map[string]docState{},
		pinned:        map[string]bool{},
		onDiagnostics: onDiagnostics,
		done:          make(chan struct{}),
	}
	go c.readLoop()

	ictx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()
	if _, err := c.request(ictx, "initialize", initializeParams(root)); err != nil {
		c.Close()
		if tail := strings.TrimSpace(stderr.String()); tail != "" {
			return nil, fmt.Errorf("%s initialize: %w (%s)", spec.Command, err, clip(tail, 400))
		}
		return nil, fmt.Errorf("%s initialize: %w", spec.Command, err)
	}
	if err := c.notify("initialized", map[string]any{}); err != nil {
		c.Close()
		return nil, err
	}
	if spec.Settings != nil {
		_ = c.notify("workspace/didChangeConfiguration",
			map[string]any{"settings": spec.Settings})
	}
	return c, nil
}

func initializeParams(root string) map[string]any {
	return map[string]any{
		"processId":  os.Getpid(),
		"clientInfo": map[string]any{"name": "crane"},
		"rootUri":    fileURI(root),
		"rootPath":   root,
		"workspaceFolders": []any{
			map[string]any{"name": filepath.Base(root), "uri": fileURI(root)},
		},
		"capabilities": map[string]any{
			"workspace": map[string]any{
				"configuration":    true,
				"workspaceFolders": true,
			},
			"textDocument": map[string]any{
				"documentSymbol": map[string]any{
					"hierarchicalDocumentSymbolSupport": true,
				},
				"completion": map[string]any{
					"completionItem": map[string]any{
						"snippetSupport":      true,
						"documentationFormat": []string{"markdown", "plaintext"},
						"labelDetailsSupport": true,
					},
				},
			},
			"general": map[string]any{"positionEncodings": []string{"utf-16"}},
			"window":  map[string]any{"workDoneProgress": false},
		},
	}
}

func fileURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func (c *client) send(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeM.Lock()
	defer c.writeM.Unlock()
	if _, err := fmt.Fprintf(c.w, "Content-Length: %d\r\n\r\n", len(data)); err != nil {
		return err
	}
	_, err = c.w.Write(data)
	return err
}

func (c *client) notify(method string, params any) error {
	return c.send(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *client) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := strconv.Quote(fmt.Sprintf("crane-%d", c.seq.Add(1)))
	ch := make(chan response, 1)
	c.pendingM.Lock()
	c.pending[id] = ch
	c.pendingM.Unlock()
	defer func() {
		c.pendingM.Lock()
		delete(c.pending, id)
		c.pendingM.Unlock()
	}()
	if err := c.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(id),
		"method":  method,
		"params":  params,
	}); err != nil {
		return nil, err
	}
	select {
	case resp := <-ch:
		return resp.result, resp.err
	case <-ctx.Done():
		_ = c.notify("$/cancelRequest", map[string]any{"id": json.RawMessage(id)})
		return nil, ctx.Err()
	case <-c.done:
		return nil, c.readError()
	}
}

func (c *client) readLoop() {
	defer close(c.done)
	for {
		body, err := readFrame(c.r)
		if err != nil {
			c.setError(err)
			return
		}
		var msg rpcMessage
		if err := json.Unmarshal(body, &msg); err != nil {
			continue
		}
		if msg.Method != "" {
			if len(msg.ID) > 0 && string(msg.ID) != "null" {
				if err := c.answerServer(msg); err != nil {
					c.setError(err)
					return
				}
			} else {
				c.handleNotification(msg.Method, msg.Params)
			}
			continue
		}
		if len(msg.ID) == 0 {
			continue
		}
		key := string(msg.ID)
		c.pendingM.Lock()
		ch := c.pending[key]
		delete(c.pending, key)
		c.pendingM.Unlock()
		if ch != nil {
			var rerr error
			if msg.Error != nil {
				rerr = msg.Error
			}
			ch <- response{result: msg.Result, err: rerr}
		}
	}
}

// answerServer replies to the handful of client requests a server may
// make. Everything else gets a null result; gopls only needs the
// configuration answer to finish initialize.
func (c *client) answerServer(msg rpcMessage) error {
	var result any
	if msg.Method == "workspace/configuration" {
		var p struct {
			Items []struct {
				Section string `json:"section"`
			} `json:"items"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		out := make([]any, len(p.Items))
		for i, item := range p.Items {
			if c.settings != nil {
				out[i] = c.settings[item.Section]
			}
		}
		result = out
	}
	return c.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      msg.ID,
		"result":  result,
	})
}

func (c *client) setError(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.mu.Unlock()
}

func (c *client) readError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	return io.ErrClosedPipe
}

func (c *client) Close() {
	c.once.Do(func() {
		if c.w != nil {
			_ = c.w.Close()
		}
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
			_ = c.cmd.Wait()
		}
		// The window close path calls this on the UI thread. Do not wait
		// on the read loop: a grandchild that inherited the server's pipe
		// can hold it long after the server died, and the reader will
		// exit on its own when the pipe finally closes. A short grace
		// keeps a healthy server's goroutine from leaking into tests.
		select {
		case <-c.done:
		case <-time.After(100 * time.Millisecond):
		}
	})
}

// readFrame reads one Content-Length framed JSON-RPC message.
func readFrame(r *bufio.Reader) ([]byte, error) {
	n := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(key), "Content-Length") {
			n, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return nil, fmt.Errorf("bad Content-Length: %w", err)
			}
		}
	}
	if n < 0 || n > maxMessageSize {
		return nil, fmt.Errorf("bad Content-Length %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

// tailBuffer keeps the server's last stderr bytes for an error message.
type tailBuffer struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.limit {
		t.buf = t.buf[len(t.buf)-t.limit:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
