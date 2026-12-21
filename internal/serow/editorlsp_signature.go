package serow

// editorlsp_signature.go is signature help's editor half: the typing
// triggers, the request against the server, and the answer that lands on
// the frame. The panel itself is drawn in signature.go.

import (
	"context"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// signatureLanding is one signature-help answer on its way to the frame.
type signatureLanding struct {
	gen    uint64
	tab    *workspaceTab
	st     *editor.State
	offset int
	help   lsp.SignatureHelp
	err    error
}

// signatureView is the signature-help panel as the frame shows it: the
// answer for one caret position, open while the caret stays on its line.
type signatureView struct {
	open bool
	tab  *workspaceTab
	st   *editor.State
	off  int  // the byte offset the answer is for
	line int  // the caret line the panel opened on
	dark bool // the appearance the panel was made for
}

// signaturePending is a typed trigger waiting for the editor to take the
// character: the observer runs before the insertion, so the request goes
// out on the next frame, against the text that has it.
type signaturePending struct {
	tab  *workspaceTab
	path string
	st   *editor.State
	off  int
}

// codeEditorInput watches a code tab's typing before the editor takes it:
// "(" and "," queue a signature-help request, and the keys that move the
// caret or leave the call close the panel. The observer runs before the
// insertion, so the request waits for the next frame and asks about the
// text that has the typed character.
func (a *App) codeEditorInput(t *workspaceTab, path string, ev ui.InputEvent) {
	if t == nil || a.tab() != t {
		return
	}
	switch ev.Kind {
	case ui.InputText:
		t.noteEditorInput(nil, ev)
		if ev.Text == ")" {
			a.closeSignature()
			return
		}
		if ev.Text != "(" && ev.Text != "," {
			return
		}
		st := t.codeEditor(path)
		if st == nil || ui.Untrack(st.Composing) {
			return
		}
		a.signaturePending = &signaturePending{tab: t, path: path, st: st, off: ui.Untrack(st.Cursor) + len(ev.Text)}
		a.wake()
	case ui.InputKeyDown:
		t.noteEditorInput(nil, ev)
		switch ev.Key {
		case ui.KeyEscape, ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown,
			ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown,
			ui.KeyBackspace, ui.KeyDelete, ui.KeyEnter:
			a.closeSignature()
		}
	case ui.InputPointerDown:
		a.closeSignature()
		t.noteEditorInput(t.codeEditor(path), ev)
	}
}

// requestSignature asks the server for the call at off.
func (a *App) requestSignature(t *workspaceTab, path string, st *editor.State, off int) {
	if t == nil || st == nil {
		return
	}
	if ui.Untrack(st.Composing) {
		return
	}
	src := a.symbolSource()
	if _, _, ok := src.Ready(path); !ok {
		return
	}
	snap := st.Buffer.Snapshot()
	text := snap.String()
	if len(text) > lsp.MaxDocumentBytes {
		return
	}
	pos := st.Buffer.Pos(off)
	if a.lsp.signature.cancel != nil {
		a.lsp.signature.cancel()
		a.lsp.signature.cancel = nil
	}
	a.mu.Lock()
	a.lsp.signature.gen++
	gen := a.lsp.signature.gen
	a.lsp.signature.landing = nil
	a.mu.Unlock()

	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.lsp.signature.cancel = cancel
	abs := repoAbsPath(t.root, path)
	go func() {
		defer cancel()
		help, err := src.SignatureHelp(ctx, t.root, abs, text, pos.Line, pos.Col)
		if ctx.Err() != nil {
			return
		}
		a.mu.Lock()
		if a.lsp.signature.gen == gen {
			a.lsp.signature.landing = &signatureLanding{
				gen: gen, tab: t, st: st, offset: off, help: help, err: err,
			}
		}
		a.mu.Unlock()
		a.wake()
	}()
}

// signatureTick drains the pending trigger and the landed answer on the
// frame, and closes a panel whose caret left its line.
func (a *App) signatureTick() {
	// The pending trigger goes first: it bumps the generation, so an
	// older answer landing in the same frame is dropped below.
	if p := a.signaturePending; p != nil {
		a.signaturePending = nil
		if t := a.tab(); t == p.tab && !t.closed.Load() {
			a.requestSignature(t, p.path, p.st, p.off)
		}
	}

	a.mu.Lock()
	land := a.lsp.signature.landing
	a.lsp.signature.landing = nil
	gen := a.lsp.signature.gen
	a.mu.Unlock()

	if sig := a.signature; sig.open {
		t := a.tab()
		if t == nil || t != sig.tab || t.closed.Load() {
			a.closeSignature()
		} else if cur := sig.st.Buffer.Pos(ui.Untrack(sig.st.Cursor)); cur.Line != sig.line {
			a.closeSignature()
		} else if sig.dark != a.dark {
			// The panel is mounted outside the page's theme rebuild;
			// a flip takes it down rather than leaving the old plate.
			a.closeSignature()
		} else if a.overlayTakesKeyboard() {
			// A dialog or menu owns the keyboard; its scrim is above
			// the tooltip anyway.
			a.closeSignature()
		}
	}

	if land == nil || land.gen != gen {
		return
	}
	if land.tab == nil || land.tab.closed.Load() || a.tab() != land.tab {
		return
	}
	if land.err != nil || len(land.help.Signatures) == 0 || a.overlayTakesKeyboard() {
		a.closeSignature()
		return
	}
	pos := land.st.Buffer.Pos(land.offset)
	if cur := land.st.Buffer.Pos(ui.Untrack(land.st.Cursor)); cur.Line != pos.Line {
		return // the caret left the call while the answer was out
	}
	a.signature = signatureView{
		tab: land.tab, st: land.st, off: land.offset, line: pos.Line, dark: a.dark,
	}
	a.showSignature(land.help)
}

// closeSignature takes the panel and any request for it down.
func (a *App) closeSignature() {
	a.signaturePending = nil
	if a.lsp.signature.cancel != nil {
		a.lsp.signature.cancel()
		a.lsp.signature.cancel = nil
	}
	a.mu.Lock()
	a.lsp.signature.gen++
	a.lsp.signature.landing = nil
	a.mu.Unlock()
	if a.signature.open {
		a.setSignatureOpen(false)
	}
}
