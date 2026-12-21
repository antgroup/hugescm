package lsp

// manager.go owns the per-(repository, command) server registry: lazy
// servers, idle expiry and the diagnostic-fanout hook.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"
)

// Manager owns at most one server process per (repository, command). It
// starts each server lazily, reuses it across requests, and stops it after
// a quiet stretch so unused windows do not leave gopls resident forever.
// Multiple windows on different repositories keep independent servers.
type Manager struct {
	mu      sync.Mutex
	servers map[string]*serverEntry
	// onDiagnostics receives publishDiagnostics from the reader goroutine.
	onDiagnostics func(PublishDiagnostics)
}

// serverEntry is one root+command server's bookkeeping.
type serverEntry struct {
	client   *client
	root     string
	command  string
	lastUsed time.Time
	inFlight int
	idle     *time.Timer
}

var defaultManager Manager

// Symbols asks the server for path's document symbols. text is the
// editor buffer, so unsaved edits are what the server sees.
func Symbols(ctx context.Context, root, path, text string) ([]Symbol, error) {
	return defaultManager.Symbols(ctx, root, path, text)
}

// Close stops every managed server.
func Close() { defaultManager.Close() }

// Symbols is the manager's request entry.
func (m *Manager) Symbols(ctx context.Context, root, path, text string) ([]Symbol, error) {
	spec, ok := SpecFor(path)
	if !ok {
		return nil, fmt.Errorf("no language server for %s", filepath.Ext(path))
	}
	if len(text) > MaxDocumentBytes {
		return nil, errors.New("file is too large for symbols")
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
	defer m.release(c)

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

func serverKey(root, command string) string { return root + "\x00" + command }

func (m *Manager) acquire(ctx context.Context, root string, spec Spec, command string) (*client, error) {
	key := serverKey(root, command)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.servers == nil {
		m.servers = map[string]*serverEntry{}
	}
	ent := m.servers[key]
	if ent == nil {
		c, err := startClient(ctx, root, spec, command, m.onDiagnostics)
		if err != nil {
			return nil, err
		}
		ent = &serverEntry{client: c, root: root, command: command}
		m.servers[key] = ent
	}
	ent.inFlight++
	ent.lastUsed = time.Now()
	if ent.idle != nil {
		ent.idle.Stop()
		ent.idle = nil
	}
	return ent.client, nil
}

func (m *Manager) entryOfLocked(c *client) (*serverEntry, string) {
	for key, ent := range m.servers {
		if ent.client == c {
			return ent, key
		}
	}
	return nil, ""
}

func (m *Manager) release(c *client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ent, key := m.entryOfLocked(c)
	if ent == nil {
		return
	}
	if ent.inFlight > 0 {
		ent.inFlight--
	}
	ent.lastUsed = time.Now()
	if ent.inFlight == 0 && ent.idle == nil {
		ent.idle = time.AfterFunc(idleTimeout, func() { m.expire(key, c) })
	}
}

func (m *Manager) expire(key string, c *client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ent := m.servers[key]
	if ent == nil || ent.client != c || ent.inFlight > 0 || time.Since(ent.lastUsed) < idleTimeout ||
		ent.client.hasPinned() {
		return
	}
	m.stopEntryLocked(key, ent)
}

func (m *Manager) drop(c *client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ent, key := m.entryOfLocked(c); ent != nil {
		m.stopEntryLocked(key, ent)
	}
}

func (m *Manager) stopEntryLocked(key string, ent *serverEntry) {
	if ent.idle != nil {
		ent.idle.Stop()
		ent.idle = nil
	}
	if ent.client != nil {
		ent.client.Close()
	}
	delete(m.servers, key)
}

// Close stops every managed server.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, ent := range m.servers {
		m.stopEntryLocked(key, ent)
	}
	m.servers = nil
}

// clientForDocument returns the live client that serves path under root,
// matching its language server command before falling back to any server
// on the root.
func (m *Manager) clientForDocument(root, path string) *client {
	if spec, ok := SpecFor(path); ok {
		if command, found := resolve(spec); found {
			m.mu.Lock()
			ent := m.servers[serverKey(root, command)]
			m.mu.Unlock()
			if ent != nil {
				return ent.client
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ent := range m.servers {
		if ent.root == root {
			return ent.client
		}
	}
	return nil
}
