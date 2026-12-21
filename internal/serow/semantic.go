package serow

// semantic.go keeps the active code tab's LSP semantic tokens in sync
// with the document the diagnostics connection already opens. The server
// answer lands on the frame like the other LSP landings; the editor
// overlays it on its own syntax colors.

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// semanticRetry spaces retries after a transient semantic-token error.
const semanticRetry = 5 * time.Second

// semanticEmptyRetry bounds how long an empty answer from the server is
// treated as "workspace still loading" before settling on no overlay.
const (
	semanticEmptyRetry    = time.Second
	semanticEmptyRetryMax = 5
	semanticEmptyMaxDelay = 8 * time.Second
)

type semanticLanding struct {
	gen     uint64
	path    string
	st      *editor.State
	version uint64
	tokens  []editor.SemanticToken
	raw     int // server tokens before the editor palette mapping
	err     error
}

type semanticState struct {
	gen     uint64           // guarded by diag.mu
	landing *semanticLanding // guarded by diag.mu

	// UI-thread state.
	path         string
	st           *editor.State
	inFlight     uint64
	applied      uint64
	haveApplied  bool
	busy         bool
	disabled     bool
	retryAt      time.Time
	emptyVersion uint64
	emptyRetries int
	cancel       context.CancelFunc
}

// semanticTick drains the server's answer and requests tokens for the
// active document's current synced version.
func (a *App) semanticTick() {
	a.applySemanticLanding()
	t := a.tab()
	path, st, ok := a.diagnosticTarget(t)
	if !ok || !a.diag.open || a.diag.disabled || a.diag.st != st {
		a.semanticForget()
		return
	}
	if a.diag.sem.path != path || a.diag.sem.st != st {
		a.semanticReset(path, st)
	}
	// The editor keeps token ranges where they were as text changes, so
	// clear them the moment the buffer version moves past the landed set:
	// a stale overlay would color shifted offsets while diagnostics sync
	// or a request is in flight. Do this before the busy returns below.
	if len(st.SemanticTokens) > 0 && (!a.diag.sem.haveApplied || st.Buffer.Version() != a.diag.sem.applied) {
		st.SemanticTokens = nil
	}
	if a.diag.sem.disabled || a.diag.disabled || a.diag.syncing || a.diag.sem.busy {
		return
	}
	version := a.diag.editorVersion
	if a.diag.sem.emptyVersion != version {
		a.diag.sem.emptyVersion = version
		a.diag.sem.emptyRetries = 0
		a.diag.sem.retryAt = time.Time{}
	}
	if a.diag.sem.haveApplied && version == a.diag.sem.applied {
		return
	}
	if st.Buffer.Version() != version {
		return
	}
	if time.Now().Before(a.diag.sem.retryAt) {
		return
	}
	a.launchSemantic(t, path, st, version, a.diag.text)
}

func (a *App) applySemanticLanding() {
	a.diag.mu.Lock()
	land := a.diag.sem.landing
	a.diag.sem.landing = nil
	gen := a.diag.sem.gen
	a.diag.mu.Unlock()
	if land == nil || land.gen != gen {
		return
	}
	a.diag.sem.busy = false
	a.diag.sem.cancel = nil
	if errors.Is(land.err, lsp.ErrSemanticTokensUnsupported) {
		a.diag.sem.disabled = true
		return
	}
	if land.err != nil {
		a.diag.sem.retryAt = time.Now().Add(semanticRetry)
		return
	}
	if land.path != a.diag.sem.path || land.st != a.diag.sem.st || land.st == nil ||
		land.version != land.st.Buffer.Version() || a.diag.editorVersion != land.version {
		return // stale; the next tick asks for the current version
	}
	if len(land.tokens) == 0 && len(a.diag.text) > 0 {
		// gopls answers empty while a fresh workspace is still loading;
		// retry with backoff for a bounded while, then settle on no
		// overlay. A non-empty server answer that maps to no editor kind
		// is settled at once: there is nothing more to wait for.
		if land.raw == 0 && a.diag.sem.emptyRetries < semanticEmptyRetryMax {
			a.diag.sem.emptyRetries++
			delay := min(semanticEmptyRetry*time.Duration(1<<uint(a.diag.sem.emptyRetries-1)), semanticEmptyMaxDelay)
			a.diag.sem.retryAt = time.Now().Add(delay)
			return
		}
	}
	land.st.SemanticTokens = land.tokens
	a.diag.sem.applied, a.diag.sem.haveApplied = land.version, true
	a.diag.sem.emptyRetries = 0
}

func (a *App) launchSemantic(t *workspaceTab, path string, st *editor.State, version uint64, text string) {
	if a.diag.sem.cancel != nil {
		a.diag.sem.cancel()
		a.diag.sem.cancel = nil
	}
	root := ""
	if t != nil {
		root = t.root
	}
	abs := repoAbsPath(root, path)
	ctx, cancel := a.diagContext(t)
	a.diag.sem.cancel = cancel
	a.diag.sem.busy = true
	a.diag.sem.inFlight = version
	a.diag.mu.Lock()
	a.diag.sem.gen++
	gen := a.diag.sem.gen
	a.diag.sem.landing = nil
	a.diag.mu.Unlock()
	go func() {
		defer cancel()
		toks, err := lsp.SemanticTokens(ctx, root, abs, text)
		var etoks []editor.SemanticToken
		if err == nil {
			etoks = semanticEditorTokens(toks)
		}
		a.diag.mu.Lock()
		if a.diag.sem.gen == gen {
			a.diag.sem.landing = &semanticLanding{
				gen: gen, path: path, st: st, version: version, tokens: etoks, raw: len(toks), err: err,
			}
		}
		a.diag.mu.Unlock()
		a.wake()
	}()
}

func (a *App) semanticReset(path string, st *editor.State) {
	if a.diag.sem.cancel != nil {
		a.diag.sem.cancel()
		a.diag.sem.cancel = nil
	}
	if a.diag.sem.st != nil {
		a.diag.sem.st.SemanticTokens = nil
	}
	a.diag.mu.Lock()
	a.diag.sem.gen++
	a.diag.sem.landing = nil
	a.diag.mu.Unlock()
	a.diag.sem.path, a.diag.sem.st = path, st
	a.diag.sem.busy, a.diag.sem.disabled = false, false
	a.diag.sem.applied, a.diag.sem.haveApplied = 0, false
	a.diag.sem.inFlight = 0
	a.diag.sem.retryAt = time.Time{}
	a.diag.sem.emptyVersion, a.diag.sem.emptyRetries = 0, 0
}

func (a *App) semanticForget() {
	if a.diag.sem.path == "" && a.diag.sem.st == nil && !a.diag.sem.busy && !a.diag.sem.disabled &&
		!a.diag.sem.haveApplied && a.diag.sem.cancel == nil {
		return
	}
	if a.diag.sem.cancel != nil {
		a.diag.sem.cancel()
		a.diag.sem.cancel = nil
	}
	if a.diag.sem.st != nil {
		a.diag.sem.st.SemanticTokens = nil
	}
	a.diag.mu.Lock()
	a.diag.sem.gen++
	a.diag.sem.landing = nil
	a.diag.mu.Unlock()
	a.diag.sem.path, a.diag.sem.st = "", nil
	a.diag.sem.busy, a.diag.sem.disabled = false, false
	a.diag.sem.applied, a.diag.sem.haveApplied = 0, false
	a.diag.sem.inFlight = 0
	a.diag.sem.retryAt = time.Time{}
	a.diag.sem.emptyVersion, a.diag.sem.emptyRetries = 0, 0
}

// semanticEditorTokens maps the server's token types onto the editor's
// token palette; unknown kinds keep the lexer's color.
func semanticEditorTokens(toks []lsp.SemanticToken) []editor.SemanticToken {
	if len(toks) == 0 {
		return nil
	}
	out := make([]editor.SemanticToken, 0, len(toks))
	for _, tk := range toks {
		kind, ok := semanticEditorKind(tk.Type)
		if !ok || tk.End <= tk.Start {
			continue
		}
		out = append(out, editor.SemanticToken{Start: tk.Start, End: tk.End, Kind: kind})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func semanticEditorKind(typ string) (editor.TokenKind, bool) {
	switch typ {
	case "namespace", "type", "class", "enum", "interface", "struct", "typeParameter":
		return editor.TokenType, true
	case "parameter", "variable":
		return editor.TokenVariable, true
	case "property", "enumMember", "event":
		return editor.TokenProperty, true
	case "function", "method", "macro", "decorator":
		return editor.TokenFunction, true
	case "keyword", "modifier":
		return editor.TokenKeyword, true
	case "comment":
		return editor.TokenComment, true
	case "string":
		return editor.TokenString, true
	case "number":
		return editor.TokenNumber, true
	case "regexp":
		return editor.TokenRegexp, true
	case "operator":
		return editor.TokenOperator, true
	}
	return 0, false
}
