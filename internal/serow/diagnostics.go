package serow

// diagnostics.go keeps one gopls document open for the active code tab
// and paints the server's publishDiagnostics into the editor. The LSP
// notification arrives on the reader goroutine; this file only enqueues
// it and applies it on the frame, like the symbol landings.

import (
	"context"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/lsp"
	"github.com/antgroup/hugescm/internal/serow/views"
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

// diagCounts is the status bar's tally for the tracked document.
type diagCounts struct{ errs, warns int }

// severityColor maps a diagnostics severity to the code theme's ink.
func (a *App) severityColor(tk theme, errs bool) s.Color {
	if errs {
		return a.codeTheme(tk).SeverityColor(editor.SeverityError)
	}
	return a.codeTheme(tk).SeverityColor(editor.SeverityWarning)
}

type diagnosticsState struct {
	// mu guards the reader goroutine's queue, the landing and gen.
	mu      sync.Mutex
	queue   []lsp.PublishDiagnostics
	landing *diagLanding
	gen     uint64
	// opMu serializes open/change/close on the one shared LSP client.
	opMu sync.Mutex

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
	// count is the status bar's tally: a signal so a landing repaints
	// the fact alone, not the whole page.
	count *ui.Signal[diagCounts]
	// sem is the semantic-token overlay riding the same document.
	sem semanticState
	// gutterSt, gutterVer and gutterDirty cache the last synced gutter
	// marks so the per-frame tick skips unchanged diagnostics.
	gutterSt    *editor.State
	gutterVer   uint64
	gutterDirty bool
}

// syncDiagGutter refreshes the editor's gutter icons from its current
// diagnostics and code theme. The editor reads its options when mounted
// or refreshed, so a retained editor relayouts when the marks move.
func (a *App) syncDiagGutter(st *editor.State) {
	if st == nil || st.Theme == nil {
		return
	}
	ver := ui.Untrack(st.Buffer.Version)
	if !a.diag.gutterDirty && a.diag.gutterSt == st && a.diag.gutterVer == ver {
		return
	}
	if views.SyncDiagnosticGutter(st, st.Theme) {
		st.Refresh()
	}
	a.diag.gutterSt, a.diag.gutterVer, a.diag.gutterDirty = st, ver, false
}

// diagnosticsTick starts or updates the active document's diagnostics,
// then its semantic tokens.
func (a *App) diagnosticsTick() {
	a.diagnosticsSync()
	a.semanticTick()
}

// diagnosticsSync starts or updates the active document's diagnostics.
func (a *App) diagnosticsSync() {
	if a.Host != nil {
		a.ensureDiagnosticsHandler()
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
	a.syncDiagGutter(st)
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
		// Wake the frame at the due time; the tick sends the change. No
		// page rebuild rides this: only the buffer differs.
		time.AfterFunc(diagDebounce, a.wake)
		return
	}
	if time.Now().Before(a.diag.due) || a.diag.syncing {
		return
	}
	a.diagChange(t, path, st, version)
}

// diagnosticTarget picks the visible code tab's editor, if it has one.
func (a *App) diagnosticTarget(t *workspaceTab) (string, *editor.State, bool) {
	if t == nil || vcsFaceView(t.viewSel) || t.viewSel == viewDiagnostics {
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
	// A landing only changes the editor's squiggles and the status tally,
	// both signal-bound: waking the frame is enough, and a menu or click
	// in flight keeps its element.
	a.wake()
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
		a.diag.gutterDirty = true
		a.syncDiagGutter(oldSt)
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
	a.publishDiagCount()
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
		a.diag.gutterDirty = true
		a.syncDiagGutter(a.diag.st)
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
	a.publishDiagCount()
	a.semanticForget()
}

// enqueueDiagnostics is the reader goroutine's entry.
func (a *App) enqueueDiagnostics(p lsp.PublishDiagnostics) {
	a.diag.mu.Lock()
	a.diag.queue = append(a.diag.queue, p)
	if len(a.diag.queue) > 64 {
		a.diag.queue = a.diag.queue[len(a.diag.queue)-64:]
	}
	a.diag.mu.Unlock()
	// The publish repaints the editor and the tally through bindings; the
	// page itself is left standing.
	a.wake()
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
	a.diag.gutterDirty = true
	a.syncDiagGutter(a.diag.st)
	a.publishDiagCount()
}

// countDiagnostics tallies the errors and warnings an editor shows.
func countDiagnostics(st *editor.State) diagCounts {
	var c diagCounts
	if st == nil {
		return c
	}
	for _, d := range st.Diagnostics() {
		switch d.Severity {
		case editor.SeverityError:
			c.errs++
		case editor.SeverityWarning:
			c.warns++
		}
	}
	return c
}

// publishDiagCount carries the tracked document's tally into the status
// bar's signal. UI thread only.
func (a *App) publishDiagCount() {
	if a.diag.count == nil {
		return
	}
	a.diag.count.Set(countDiagnostics(a.diag.st))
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
