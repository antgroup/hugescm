package crane

// diagnostics.go keeps one gopls document open for the active code tab
// and paints the server's publishDiagnostics into the editor. The LSP
// notification arrives on the reader goroutine; this file only enqueues
// it and applies it on the frame, like the symbol landings.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/lsp"
)

const diagDebounce = 250 * time.Millisecond
const diagSnapshotKeep = 8

type diagSnapshot struct {
	editorVersion uint64
	text          string
}

type diagLanding struct {
	gen           uint64
	path          string
	lspVersion    int
	editorVersion uint64
	text          string
	err           error
}

type diagnosticsState struct {
	// mu guards the reader goroutine's queue, the landing and gen.
	mu      sync.Mutex
	queue   []lsp.PublishDiagnostics
	landing *diagLanding
	gen     uint64
	// opMu serializes open/change/close on the one shared LSP client.
	opMu sync.Mutex
	// handlerSet is UI-thread only.
	handlerSet bool

	// UI-thread state.
	path          string
	abs           string
	uri           string
	st            *editor.State
	open          bool
	disabled      bool
	lspVersion    int
	editorVersion uint64
	text          string
	snapshots     map[int]diagSnapshot
	pending       bool
	due           time.Time
	retryAt       time.Time
	syncing       bool
	cancel        context.CancelFunc
}

// diagnosticsTick starts or updates the active document's diagnostics.
func (a *App) diagnosticsTick() {
	if !a.diag.handlerSet {
		lsp.SetDiagnosticsHandler(a.enqueueDiagnostics)
		a.diag.handlerSet = true
	}
	a.applyDiagLanding()
	a.drainDiagnostics()

	t := a.tab()
	path, st, ok := a.diagnosticTarget(t)
	if !ok {
		if a.diag.path != "" || a.diag.open || a.diag.syncing {
			a.diagForget()
		}
		return
	}
	if a.diag.path != path || a.diag.st != st {
		done := a.diagForget()
		a.diagStart(t, path, st, done)
		return
	}
	if a.diag.disabled {
		return
	}
	if !a.diag.open {
		if a.diag.syncing || time.Now().Before(a.diag.retryAt) {
			return
		}
		a.diagStart(t, path, st, nil)
		return
	}
	version := st.Buffer.Version()
	if version == a.diag.editorVersion {
		return
	}
	if !a.diag.pending {
		a.diag.pending = true
		a.diag.due = time.Now().Add(diagDebounce)
		time.AfterFunc(diagDebounce, a.invalidate)
		return
	}
	if time.Now().Before(a.diag.due) || a.diag.syncing {
		return
	}
	a.diagChange(t, path, st, version)
}

// diagnosticTarget picks the visible code tab's editor, if it has one.
func (a *App) diagnosticTarget(t *workspaceTab) (string, *editor.State, bool) {
	if t == nil || vcsFaceView(t.viewSel) || t.viewSel == viewDoctor {
		return "", nil, false
	}
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.ed == nil || ft.external {
		return "", nil, false
	}
	return ft.path, ft.ed, true
}

// diagStart opens the active document. wait closes a previous document
// first, so open/close never race on the same URI.
func (a *App) diagStart(t *workspaceTab, path string, st *editor.State, wait <-chan struct{}) {
	a.diag.path = path
	a.diag.st = st
	a.diag.abs = repoAbsPath(t.root, path)
	a.diag.uri = lsp.FileURI(a.diag.abs)
	a.diag.open = false
	a.diag.disabled = false
	a.diag.syncing = true
	a.diag.pending = false
	a.diag.retryAt = time.Time{}
	a.diag.snapshots = map[int]diagSnapshot{}
	if _, _, ok := lsp.Ready(path); !ok {
		a.diag.syncing = false
		a.diag.disabled = true
		return
	}
	text := st.Buffer.String()
	if len(text) > lsp.MaxDocumentBytes {
		a.diag.syncing = false
		a.diag.disabled = true
		return
	}
	version := st.Buffer.Version()
	root := t.root
	abs := a.diag.abs
	a.diag.mu.Lock()
	a.diag.gen++
	gen := a.diag.gen
	a.diag.landing = nil
	a.diag.mu.Unlock()
	ctx, cancel := a.diagContext(t)
	a.diag.cancel = cancel
	go func() {
		defer cancel()
		if wait != nil {
			select {
			case <-wait:
			case <-ctx.Done():
				return
			}
		}
		a.diag.opMu.Lock()
		if !a.diagCurrent(gen) {
			a.diag.opMu.Unlock()
			return
		}
		v, err := lsp.OpenDocument(ctx, root, abs, text)
		a.diag.opMu.Unlock()
		a.landDiag(gen, path, v, version, text, err)
	}()
}

// diagChange sends the buffer's current text after the debounce.
func (a *App) diagChange(t *workspaceTab, path string, st *editor.State, version uint64) {
	a.diag.pending = false
	text := st.Buffer.String()
	if len(text) > lsp.MaxDocumentBytes {
		a.diag.syncing = false
		a.diag.disabled = true
		return
	}
	a.diag.syncing = true
	root := t.root
	abs := a.diag.abs
	a.diag.mu.Lock()
	a.diag.gen++
	gen := a.diag.gen
	a.diag.landing = nil
	a.diag.mu.Unlock()
	ctx, cancel := a.diagContext(t)
	a.diag.cancel = cancel
	go func() {
		defer cancel()
		a.diag.opMu.Lock()
		if !a.diagCurrent(gen) {
			a.diag.opMu.Unlock()
			return
		}
		v, err := lsp.ChangeDocument(ctx, root, abs, text)
		a.diag.opMu.Unlock()
		a.landDiag(gen, path, v, version, text, err)
	}()
}

func (a *App) diagContext(t *workspaceTab) (context.Context, context.CancelFunc) {
	base := context.Background()
	if t != nil && t.ctx != nil {
		base = t.ctx
	}
	return context.WithCancel(base)
}

func (a *App) diagCurrent(gen uint64) bool {
	a.diag.mu.Lock()
	defer a.diag.mu.Unlock()
	return a.diag.gen == gen
}

func (a *App) landDiag(gen uint64, path string, lspVersion int, editorVersion uint64, text string, err error) {
	a.diag.mu.Lock()
	if a.diag.gen == gen {
		a.diag.landing = &diagLanding{
			gen: gen, path: path, lspVersion: lspVersion,
			editorVersion: editorVersion, text: text, err: err,
		}
	}
	a.diag.mu.Unlock()
	a.invalidate()
}

func (a *App) applyDiagLanding() {
	a.diag.mu.Lock()
	land := a.diag.landing
	a.diag.landing = nil
	gen := a.diag.gen
	a.diag.mu.Unlock()
	if land == nil || land.gen != gen || land.path != a.diag.path {
		return
	}
	a.diag.syncing = false
	a.diag.cancel = nil
	if land.err != nil {
		a.diag.open = false
		a.diag.retryAt = time.Now().Add(5 * time.Second)
		return
	}
	a.diag.open = true
	a.diag.retryAt = time.Time{}
	a.diag.lspVersion = land.lspVersion
	a.diag.editorVersion = land.editorVersion
	a.diag.text = land.text
	if a.diag.snapshots == nil {
		a.diag.snapshots = map[int]diagSnapshot{}
	}
	a.diag.snapshots[land.lspVersion] = diagSnapshot{
		editorVersion: land.editorVersion, text: land.text,
	}
	for len(a.diag.snapshots) > diagSnapshotKeep {
		oldest := land.lspVersion
		for v := range a.diag.snapshots {
			if v < oldest {
				oldest = v
			}
		}
		delete(a.diag.snapshots, oldest)
	}
}

// diagForget retires the current document and returns a channel that
// closes once the server saw didClose.
func (a *App) diagForget() <-chan struct{} {
	if a.diag.cancel != nil {
		a.diag.cancel()
		a.diag.cancel = nil
	}
	oldPath, oldAbs, oldOpen, oldSt := a.diag.path, a.diag.abs, a.diag.open, a.diag.st
	if oldSt != nil {
		oldSt.SetDiagnostics(oldSt.Buffer.Version(), nil)
	}
	a.diag.mu.Lock()
	a.diag.gen++
	a.diag.landing = nil
	a.diag.mu.Unlock()
	a.diag.path, a.diag.abs, a.diag.uri = "", "", ""
	a.diag.st = nil
	a.diag.open, a.diag.disabled, a.diag.syncing = false, false, false
	a.diag.pending = false
	a.diag.retryAt = time.Time{}
	a.diag.snapshots = nil
	a.diag.lspVersion = 0
	a.diag.editorVersion = 0
	a.diag.text = ""
	if oldPath == "" || !oldOpen {
		return nil
	}
	root := ""
	if t := a.tab(); t != nil {
		root = t.root
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.diag.opMu.Lock()
		defer a.diag.opMu.Unlock()
		_ = lsp.CloseDocument(context.Background(), root, oldAbs)
	}()
	return done
}

// diagReset drops diagnostics state without waiting for the server.
func (a *App) diagReset() {
	if a.diag.cancel != nil {
		a.diag.cancel()
		a.diag.cancel = nil
	}
	if a.diag.st != nil {
		a.diag.st.SetDiagnostics(a.diag.st.Buffer.Version(), nil)
	}
	a.diag.mu.Lock()
	a.diag.queue = nil
	a.diag.landing = nil
	a.diag.gen++
	a.diag.mu.Unlock()
	a.diag.path, a.diag.abs, a.diag.uri = "", "", ""
	a.diag.st = nil
	a.diag.open, a.diag.disabled, a.diag.syncing, a.diag.pending = false, false, false, false
	a.diag.retryAt = time.Time{}
	a.diag.snapshots = nil
	a.diag.lspVersion, a.diag.editorVersion = 0, 0
	a.diag.text = ""
}

// enqueueDiagnostics is the reader goroutine's entry.
func (a *App) enqueueDiagnostics(p lsp.PublishDiagnostics) {
	a.diag.mu.Lock()
	a.diag.queue = append(a.diag.queue, p)
	if len(a.diag.queue) > 64 {
		a.diag.queue = a.diag.queue[len(a.diag.queue)-64:]
	}
	a.diag.mu.Unlock()
	a.invalidate()
}

func (a *App) drainDiagnostics() {
	a.diag.mu.Lock()
	queue := a.diag.queue
	a.diag.queue = nil
	a.diag.mu.Unlock()
	for _, p := range queue {
		a.applyPublished(p)
	}
}

func (a *App) applyPublished(p lsp.PublishDiagnostics) {
	if !a.diag.open || a.diag.st == nil || p.URI != a.diag.uri {
		return
	}
	if p.Version >= 0 && p.Version < a.diag.lspVersion {
		return
	}
	snap, ok := a.diag.snapshots[p.Version]
	if !ok {
		if p.Version >= 0 {
			return // a version this app never sent
		}
		snap = diagSnapshot{editorVersion: a.diag.editorVersion, text: a.diag.text}
	}
	ds := editorDiagnostics(snap.text, p.Diagnostics)
	a.diag.st.SetDiagnostics(snap.editorVersion, ds)
}

// editorDiagnostics converts protocol positions to byte offsets in text.
func editorDiagnostics(text string, ds []lsp.Diagnostic) []editor.Diagnostic {
	if len(ds) == 0 {
		return nil
	}
	lines := strings.Split(text, "\n")
	starts := make([]int, len(lines))
	off := 0
	for i, line := range lines {
		starts[i] = off
		off += len(line) + 1
	}
	at := func(line, char int) int {
		if line < 0 {
			line = 0
		}
		if line >= len(lines) {
			line = len(lines) - 1
		}
		return starts[line] + lsp.UTF16ColumnToByte(lines[line], char)
	}
	out := make([]editor.Diagnostic, 0, len(ds))
	for _, d := range ds {
		start, end := at(d.StartLine, d.StartCharacter), at(d.EndLine, d.EndCharacter)
		if end < start {
			end = start
		}
		sev := editor.SeverityError
		switch d.Severity {
		case 2:
			sev = editor.SeverityWarning
		case 3:
			sev = editor.SeverityInfo
		case 4:
			sev = editor.SeverityHint
		}
		out = append(out, editor.Diagnostic{
			Start: start, End: end, Severity: sev,
			Message: d.Message, Source: d.Source,
		})
	}
	return out
}

// diagnosticsFact is the status bar's error/warning count for one editor.
func (a *App) diagnosticsFact(c *ui.Context, st *editor.State, tk theme, sz metrics) {
	if st == nil {
		return
	}
	errs, warns := 0, 0
	for _, d := range st.Diagnostics() {
		switch d.Severity {
		case editor.SeverityError:
			errs++
		case editor.SeverityWarning:
			warns++
		}
	}
	if errs+warns == 0 {
		return
	}
	var parts []string
	if errs > 0 {
		parts = append(parts, fmt.Sprintf("%d error%s", errs, plural(errs)))
	}
	if warns > 0 {
		parts = append(parts, fmt.Sprintf("%d warning%s", warns, plural(warns)))
	}
	label := strings.Join(parts, " · ")
	color := a.codeTheme(c, tk).SeverityColor(editor.SeverityWarning)
	if errs > 0 {
		color = a.codeTheme(c, tk).SeverityColor(editor.SeverityError)
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(sz.XS).
		Label("Diagnostics: " + label).Children(func() {
		chrome.IconEl(c, "alert-02", sz.Icon, color)
		ui.Text(c, label).FontSize(sz.CapsSize).TextColor(color).
			Shrink(0).MaxLines(1)
	})
}
