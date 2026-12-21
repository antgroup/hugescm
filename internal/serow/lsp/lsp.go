// Package lsp is serow's small Language Server Protocol client. It speaks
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

	"github.com/antgroup/hugescm/internal/serow/i18n"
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
			Settings:    map[string]any{"gopls": map[string]any{"staticcheck": false, "semanticTokens": true}},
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

	mu       sync.Mutex
	err      error
	semTypes []string // semantic token legend from initialize
	// onDiagnostics is read on the reader goroutine; setDiagnosticsHandler
	// guards it with mu.
	onDiagnostics func(PublishDiagnostics)

	docMu  sync.Mutex // one didOpen/didChange/didClose at a time
	docs   map[string]docState
	pinned map[string]bool

	// noteMu guards the last server-reported error (window/showMessage or
	// window/logMessage, MessageType Error). A navigation request that
	// comes back empty while the server complained reports the complaint:
	// "no definition found" would hide a workspace the server never loaded.
	noteMu  sync.Mutex
	noteSeq uint64
	noteMsg string

	done chan struct{}
	once sync.Once
}

// noteError records a server-side error for the next empty navigation
// answer; the sequence lets a request tell a new complaint from an old one.
func (c *client) noteError(msg string) {
	c.noteMu.Lock()
	c.noteSeq++
	c.noteMsg = msg
	c.noteMu.Unlock()
}

// errorMark snapshots the server-error sequence before a request.
func (c *client) errorMark() uint64 {
	c.noteMu.Lock()
	defer c.noteMu.Unlock()
	return c.noteSeq
}

// errorSince returns the server's error when it arrived after mark.
func (c *client) errorSince(mark uint64) string {
	c.noteMu.Lock()
	defer c.noteMu.Unlock()
	if c.noteSeq == mark {
		return ""
	}
	return c.noteMsg
}

// docState is one open document's protocol version and text.
type docState struct {
	version int
	text    string
}

func startClient(ctx context.Context, root string, spec Spec, command string, onDiagnostics func(PublishDiagnostics)) (*client, error) {
	cmd := exec.Command(command, spec.Args...)
	cmd.Dir = root
	cmd.Env = serverEnv()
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
	initRaw, err := c.request(ictx, "initialize", initializeParams(root))
	if err != nil {
		c.Close()
		if tail := strings.TrimSpace(stderr.String()); tail != "" {
			return nil, fmt.Errorf("%s initialize: %w (%s)", spec.Command, err, clip(tail, 400))
		}
		return nil, fmt.Errorf("%s initialize: %w", spec.Command, err)
	}
	c.setInitializeResult(initRaw)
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

// semanticTokenTypes and semanticTokenModifiers are the standard LSP
// legends serow's client capability advertises; the server may answer
// with its own legend, kept from the initialize result.
var semanticTokenTypes = []string{
	"namespace", "type", "class", "enum", "interface", "struct", "typeParameter",
	"parameter", "variable", "property", "enumMember", "event", "function", "method",
	"macro", "keyword", "modifier", "comment", "string", "number", "regexp", "operator", "decorator",
}

var semanticTokenModifiers = []string{
	"declaration", "definition", "readonly", "static", "deprecated",
	"abstract", "async", "modification", "documentation", "defaultLibrary",
}

// setInitializeResult reads the parts of the initialize answer serow
// uses: the semantic-token legend (empty when the server has none).
func (c *client) setInitializeResult(raw json.RawMessage) {
	var res struct {
		Capabilities struct {
			SemanticTokensProvider *struct {
				Legend struct {
					TokenTypes []string `json:"tokenTypes"`
				} `json:"legend"`
			} `json:"semanticTokensProvider"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return
	}
	if res.Capabilities.SemanticTokensProvider == nil {
		return
	}
	types := append([]string(nil), res.Capabilities.SemanticTokensProvider.Legend.TokenTypes...)
	c.mu.Lock()
	c.semTypes = types
	c.mu.Unlock()
}

func initializeParams(root string) map[string]any {
	return map[string]any{
		"processId":  os.Getpid(),
		"clientInfo": map[string]any{"name": "serow"},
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
				"semanticTokens": map[string]any{
					"requests":       map[string]any{"full": true},
					"tokenTypes":     semanticTokenTypes,
					"tokenModifiers": semanticTokenModifiers,
					"formats":        []string{"relative"},
				},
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

// serverEnv gives the language server the app's environment plus PATH
// fallbacks where a desktop launch drops the shell's setup. gopls shells
// out to `go list`; without a Go bin directory it cannot load the
// workspace, and every definition comes back empty.
func serverEnv() []string {
	env := os.Environ()
	path := os.Getenv("PATH")
	var extra []string
	if goroot := os.Getenv("GOROOT"); goroot != "" {
		extra = append(extra, filepath.Join(goroot, "bin"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		extra = append(extra, filepath.Join(home, "go", "bin"))
	}
	for _, p := range filepath.SplitList(os.Getenv("GOPATH")) {
		if p != "" {
			extra = append(extra, filepath.Join(p, "bin"))
		}
	}
	switch runtime.GOOS {
	case "darwin":
		extra = append(extra, "/opt/homebrew/bin", "/usr/local/bin", "/usr/local/go/bin")
	case "windows":
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			extra = append(extra, filepath.Join(pf, "Go", "bin"))
		}
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			extra = append(extra, filepath.Join(lad, "Programs", "Go", "bin"))
		}
	default:
		extra = append(extra, "/usr/local/go/bin", "/usr/local/bin")
	}
	path = augmentPath(path, extra)
	for i, e := range env {
		if len(e) >= 5 && strings.EqualFold(e[:5], "PATH=") {
			env[i] = "PATH=" + path
			return env
		}
	}
	return append(env, "PATH="+path)
}

// augmentPath appends dirs the existing PATH does not already name, so a
// shell-provided toolchain keeps its precedence and a desktop launch
// still finds one.
func augmentPath(path string, dirs []string) string {
	seen := map[string]bool{}
	for _, p := range filepath.SplitList(path) {
		if p != "" {
			seen[p] = true
		}
	}
	out := path
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		if out == "" {
			out = dir
		} else {
			out += string(os.PathListSeparator) + dir
		}
	}
	return out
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
	id := strconv.Quote(fmt.Sprintf("serow-%d", c.seq.Add(1)))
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
