package serow

// editorformat.go wires gopls's textDocument/formatting to the code tab:
// the server's edits are spliced into the buffer text and the whole face
// is replaced in one undoable edit, with the caret carried across.

import (
	"context"
	"errors"
	"runtime"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/lsp"
)

type formatLanding struct {
	gen     uint64
	tab     *workspaceTab
	st      *editor.State
	version uint64
	text    string
	caret   int
	pos     editor.Pos
	scroll  float64
	edits   []lsp.TextEdit
	err     error
}

// formatShortcutKey catches the format chord above the editor on macOS:
// the UI leaves Option+letter chords to a focused text field before
// window shortcuts, so the documented Shift+Option+F never reaches one.
func (a *App) formatShortcutKey(ev ui.KeyEvent) bool {
	if runtime.GOOS != "darwin" || a.overlayTakesKeyboard() {
		return false
	}
	ch, ok := a.keyOf("format_document")
	if !ok || ch.HasSecond() || ev.Key != ch.Key || ev.Mods != ch.Mods {
		return false
	}
	t := a.tab()
	if t == nil {
		return false
	}
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.ed == nil || ft.ed.ReadOnly || !ft.ed.Focused() {
		return false
	}
	a.formatActiveCode()
	return true
}

// formatActiveCode formats the active Go code tab through gopls. It runs
// only while the editor owns the keyboard, so the chord never steals a
// shell's input.
func (a *App) formatActiveCode() {
	t := a.tab()
	if t == nil {
		return
	}
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.external || ft.simple || ft.ed == nil ||
		ft.ed.ReadOnly || !ft.ed.Focused() {
		return
	}
	path := ft.path
	src := a.symbolSource()
	if note, hint, ok := src.Ready(path); !ok {
		a.toastDesc("info", note, hint)
		return
	}
	snap := ft.ed.Buffer.Snapshot()
	text := snap.String()
	if len(text) > lsp.MaxDocumentBytes {
		a.toast("info", "This file is too large to format")
		return
	}
	caret := ui.Untrack(ft.ed.Cursor)
	pos := ui.Untrack(ft.ed.CursorPos)
	scroll := ui.Untrack(ft.ed.ScrollY)
	st := ft.ed
	if a.lsp.format.cancel != nil {
		a.lsp.format.cancel()
		a.lsp.format.cancel = nil
	}
	a.mu.Lock()
	a.lsp.format.gen++
	gen := a.lsp.format.gen
	a.lsp.format.landing = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.lsp.format.cancel = cancel
	abs := repoAbsPath(t.root, path)
	go func() {
		defer cancel()
		edits, err := src.Format(ctx, t.root, abs, text)
		if ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		if a.lsp.format.gen == gen {
			a.lsp.format.landing = &formatLanding{
				gen: gen, tab: t, st: st, version: snap.Version(), text: text,
				caret: caret, pos: pos, scroll: scroll, edits: edits, err: err,
			}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// formatTick lands a formatting answer on the frame, dropping it when
// the buffer moved while the request was out.
func (a *App) formatTick() {
	a.mu.Lock()
	land := a.lsp.format.landing
	a.lsp.format.landing = nil
	gen := a.lsp.format.gen
	a.mu.Unlock()
	if land == nil || land.gen != gen {
		return
	}
	if land.tab == nil || land.tab.closed.Load() || a.tab() != land.tab {
		return
	}
	if land.st == nil || land.st.Buffer.Version() != land.version {
		return // the text moved under the answer
	}
	if land.err != nil {
		if errors.Is(land.err, context.Canceled) {
			return
		}
		a.toast("error", i18n.Sprintf("Format: %s", land.err.Error()))
		return
	}
	formatted, mapped, offsetOK, ok := applyTextEdits(land.text, land.edits, land.caret)
	if !ok {
		a.toast("error", "Format: the server's edits overlap")
		return
	}
	if formatted == land.text {
		a.toast("info", "Already formatted")
		return
	}
	// Replace through the editor so the change is one undo step and the
	// save baseline notices the dirty buffer.
	st := land.st
	st.Select(0, st.Buffer.Len())
	st.Insert(formatted)
	if offsetOK {
		st.GoTo(st.Buffer.Pos(mapped))
	} else {
		st.GoTo(land.pos)
	}
	st.SetScrollY(land.scroll)
	a.toast("info", "Formatted")
	a.invalidate()
}

// applyTextEdits splices protocol edits into text and maps the caret.
// offsetOK is false when the caret sat inside a replaced range, where the
// caller falls back to its line/column save.
func applyTextEdits(text string, edits []lsp.TextEdit, caret int) (out string, mapped int, offsetOK, ok bool) {
	if len(edits) == 0 {
		return text, caret, true, true
	}
	lines := strings.Split(text, "\n")
	starts := make([]int, len(lines))
	off := 0
	for i, l := range lines {
		starts[i] = off
		off += len(l) + 1
	}
	posToByte := func(line, char int) (int, bool) {
		if line < 0 || line > len(lines) {
			return 0, false
		}
		if line == len(lines) { // a position just past the last newline
			return len(text), true
		}
		return starts[line] + lsp.UTF16ColumnToByte(lines[line], char), true
	}
	type span struct {
		start, end int
		text       string
	}
	spans := make([]span, 0, len(edits))
	for _, e := range edits {
		s, okS := posToByte(e.StartLine, e.StartChar)
		t, okE := posToByte(e.EndLine, e.EndChar)
		if !okS || !okE || s < 0 || t > len(text) || s > t {
			return text, caret, true, false
		}
		spans = append(spans, span{start: s, end: t, text: e.NewText})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	prevEnd := 0
	for _, s := range spans {
		if s.start < prevEnd {
			return text, caret, true, false // overlapping edits
		}
		prevEnd = s.end
	}
	// Map the caret in ascending order, then splice from the end.
	mapped, inside := caret, false
	for _, s := range spans {
		delta := len(s.text) - (s.end - s.start)
		switch {
		case caret >= s.end:
			mapped += delta
		case caret > s.start:
			mapped, inside = s.start+len(s.text), true
		}
	}
	var b strings.Builder
	last := 0
	for _, s := range spans {
		b.WriteString(text[last:s.start])
		b.WriteString(s.text)
		last = s.end
	}
	b.WriteString(text[last:])
	if mapped < 0 || mapped > b.Len() {
		mapped = min(max(mapped, 0), b.Len())
	}
	return b.String(), mapped, !inside, true
}
