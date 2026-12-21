package lsp

// diagnostics.go adds the push side of the protocol: persistent open
// documents, incremental didChange, and the publishDiagnostics
// notification. gopls only publishes while a document is open, so these
// documents outlive the ephemeral requests used by navigation.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// Diagnostic is one server problem, with protocol (UTF-16) positions.
type Diagnostic struct {
	StartLine, StartCharacter int
	EndLine, EndCharacter     int
	Severity                  int // 1 error, 2 warning, 3 information, 4 hint
	Message                   string
	Source                    string
}

// PublishDiagnostics is one textDocument/publishDiagnostics payload.
type PublishDiagnostics struct {
	URI         string
	Version     int // -1 when the server omitted the version
	Diagnostics []Diagnostic
}

// OpenDocument opens the shared manager's persistent document.
func OpenDocument(ctx context.Context, root, path, text string) (int, error) {
	return defaultManager.OpenDocument(ctx, root, path, text)
}

// ChangeDocument replaces the shared manager's document text.
func ChangeDocument(ctx context.Context, root, path, text string) (int, error) {
	return defaultManager.ChangeDocument(ctx, root, path, text)
}

// CloseDocument closes the shared manager's document.
func CloseDocument(ctx context.Context, root, path string) error {
	return defaultManager.CloseDocument(ctx, root, path)
}

// OpenDocument opens a persistent, versioned document for diagnostics.
// The version returned is the protocol document version.
func (m *Manager) OpenDocument(ctx context.Context, root, path, text string) (int, error) {
	var version int
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		version, err = c.openDocument(fileURI(path), text, spec.LanguageID)
		return err
	})
	return version, err
}

// ChangeDocument replaces a persistent document's text and returns its
// new protocol version.
func (m *Manager) ChangeDocument(ctx context.Context, root, path, text string) (int, error) {
	var version int
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		version, err = c.changeDocument(fileURI(path), text)
		return err
	})
	return version, err
}

// CloseDocument closes a persistent document.
func (m *Manager) CloseDocument(ctx context.Context, root, path string) error {
	c := m.clientForDocument(root, path)
	if c == nil {
		return nil
	}
	return c.closeDocument(fileURI(path))
}

// SetDiagnosticsHandler installs the publishDiagnostics callback. The
// callback runs on the client's reader goroutine, so it must only enqueue
// data for the UI thread.
func (m *Manager) SetDiagnosticsHandler(fn func(PublishDiagnostics)) {
	m.mu.Lock()
	m.onDiagnostics = fn
	clients := make([]*client, 0, len(m.servers))
	for _, ent := range m.servers {
		if ent.client != nil {
			clients = append(clients, ent.client)
		}
	}
	m.mu.Unlock()
	for _, c := range clients {
		c.setDiagnosticsHandler(fn)
	}
}

// SetDiagnosticsHandler installs the shared manager's callback.
func SetDiagnosticsHandler(fn func(PublishDiagnostics)) {
	defaultManager.SetDiagnosticsHandler(fn)
}

// FileURI exposes the protocol URI for a path.
func FileURI(path string) string { return fileURI(path) }

func (c *client) openDocument(u, text, languageID string) (int, error) {
	c.docMu.Lock()
	defer c.docMu.Unlock()
	if d, ok := c.docs[u]; ok {
		c.pinned[u] = true
		if d.text != text {
			return c.changeLocked(u, text)
		}
		return d.version, nil
	}
	v, err := c.openLocked(u, text, languageID)
	if err == nil {
		c.pinned[u] = true
	}
	return v, err
}

func (c *client) changeDocument(u, text string) (int, error) {
	c.docMu.Lock()
	defer c.docMu.Unlock()
	return c.changeLocked(u, text)
}

func (c *client) closeDocument(u string) error {
	c.docMu.Lock()
	defer c.docMu.Unlock()
	delete(c.pinned, u)
	return c.closeLocked(u)
}

func (c *client) openLocked(u, text, languageID string) (int, error) {
	if c.docs == nil {
		c.docs = map[string]docState{}
	}
	if c.pinned == nil {
		c.pinned = map[string]bool{}
	}
	if err := c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri":        u,
			"languageId": languageID,
			"version":    1,
			"text":       text,
		},
	}); err != nil {
		return 0, err
	}
	c.docs[u] = docState{version: 1, text: text}
	return 1, nil
}

func (c *client) changeLocked(u, text string) (int, error) {
	d, ok := c.docs[u]
	if !ok {
		return 0, errors.New("document is not open")
	}
	if d.text == text {
		return d.version, nil
	}
	version := d.version + 1
	if err := c.notify("textDocument/didChange", map[string]any{
		"textDocument": map[string]any{"uri": u, "version": version},
		"contentChanges": []any{map[string]any{
			"range": wholeDocumentRange(d.text),
			"text":  text,
		}},
	}); err != nil {
		return 0, err
	}
	c.docs[u] = docState{version: version, text: text}
	return version, nil
}

func (c *client) closeLocked(u string) error {
	if _, ok := c.docs[u]; !ok {
		return nil
	}
	delete(c.docs, u)
	return c.notify("textDocument/didClose", map[string]any{
		"textDocument": map[string]any{"uri": u},
	})
}

func (c *client) hasPinned() bool {
	c.docMu.Lock()
	defer c.docMu.Unlock()
	return len(c.pinned) > 0
}

func (c *client) setDiagnosticsHandler(fn func(PublishDiagnostics)) {
	c.mu.Lock()
	c.onDiagnostics = fn
	c.mu.Unlock()
}

func (c *client) handleNotification(method string, params json.RawMessage) {
	switch method {
	case "textDocument/publishDiagnostics":
		p, ok := parsePublishDiagnostics(params)
		if !ok {
			return
		}
		c.mu.Lock()
		fn := c.onDiagnostics
		c.mu.Unlock()
		if fn != nil {
			fn(p)
		}
	case "window/showMessage", "window/logMessage":
		var note struct {
			Type    int    `json:"type"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(params, &note); err != nil {
			return
		}
		// MessageType: 1 = Error, 2 = Warning, 3 = Info, 4 = Log. A
		// workspace the server could not load often arrives as a warning.
		if note.Type == 1 || note.Type == 2 {
			if strings.TrimSpace(note.Message) != "" {
				c.noteError(note.Message)
			}
		}
	}
}

func parsePublishDiagnostics(raw json.RawMessage) (PublishDiagnostics, bool) {
	var p struct {
		URI     string `json:"uri"`
		Version *int   `json:"version"`
		Items   []struct {
			Range struct {
				Start position `json:"start"`
				End   position `json:"end"`
			} `json:"range"`
			Severity int    `json:"severity"`
			Message  string `json:"message"`
			Source   string `json:"source"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return PublishDiagnostics{}, false
	}
	out := PublishDiagnostics{URI: p.URI, Version: -1}
	if p.Version != nil {
		out.Version = *p.Version
	}
	for _, d := range p.Items {
		out.Diagnostics = append(out.Diagnostics, Diagnostic{
			StartLine: d.Range.Start.Line, StartCharacter: d.Range.Start.Character,
			EndLine: d.Range.End.Line, EndCharacter: d.Range.End.Character,
			Severity: d.Severity, Message: d.Message, Source: d.Source,
		})
	}
	return out, true
}

// wholeDocumentRange is the incremental change that replaces all text.
func wholeDocumentRange(text string) map[string]any {
	lines := strings.Split(text, "\n")
	last := len(lines) - 1
	return map[string]any{
		"start": map[string]any{"line": 0, "character": 0},
		"end": map[string]any{
			"line":      last,
			"character": ByteColumnToUTF16(lines[last], len(lines[last])),
		},
	}
}
