package serow

// signature.go draws the signature-help panel: a small overlay anchored
// under the caret, outside the page's rebuild, closed by the editor's
// input handler and by signatureTick when the caret leaves the call.

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/lsp"
)

// signaturePanelW is the panel's width: enough for a call's label, kept
// off the window's edges.
const signaturePanelW float32 = 420

// signatureBodyData is the panel's answer as the span builder reads it:
// the active signature's label, its parameters, and the ones that fit.
type signatureBodyData struct {
	Label    string
	Params   []lsp.SignatureParameter
	Active   int
	ActiveAt int
	Count    int
}

// signatureOverlay mounts the panel above the page while it is open.
// The window mounts this once; the open signal shows it, and the body
// reads its answer from a signal, so a comma repaints in place.
func (a *App) signatureOverlay() {
	a.ensureSignatureSignals()
	ui.Show(a.signatureOpen.Get, func() {
		ui.Overlay(func() { a.mountSignature() })
	})
}

// ensureSignatureSignals makes the panel's signals once per window.
func (a *App) ensureSignatureSignals() {
	if a.signatureOpen == nil {
		a.signatureOpen = ui.NewSignal(false)
		// Slices are not comparable: every answer wakens the spans.
		a.signatureHelp = ui.NewSignalFunc(signatureBodyData{}, nil)
	}
}

// setSignatureOpen shows or takes the panel, through its signal.
func (a *App) setSignatureOpen(open bool) {
	a.ensureSignatureSignals()
	a.signature.open = open
	if a.signatureOpen.Peek() != open {
		a.signatureOpen.Set(open)
	}
}

// showSignature publishes an answer and opens the panel.
func (a *App) showSignature(help lsp.SignatureHelp) {
	if help.Active < 0 || help.Active >= len(help.Signatures) {
		return
	}
	sig := help.Signatures[help.Active]
	a.ensureSignatureSignals()
	a.signatureHelp.Set(signatureBodyData{
		Label: sig.Label, Params: sig.Parameters,
		Active: help.ActiveParameter, ActiveAt: help.Active, Count: len(help.Signatures),
	})
	a.setSignatureOpen(true)
}

// mountSignature places the panel by the caret's last-frame rect: below
// its line, above it when the window has no room below, and inside the
// window's edges.
func (a *App) mountSignature() {
	sig := a.signature
	if sig.st == nil || sig.tab == nil || !sig.open {
		return
	}
	c := ui.Current()
	tk, sz := tokens(bodyDark(c)), sizes()
	r, ok := sig.st.Rect(sig.off)
	if !ok {
		return
	}
	size := c.Size().Peek()
	winW, winH := size.Width, size.Height
	box := sig.tab.editorBox
	x := min(max(box.X+r.X, 8), max(winW-signaturePanelW-8, 8))
	y := box.Y + r.Y + r.H + 4
	estH := sz.Mid*2 + sz.MonoLine + sz.HairlineW*2
	if y+estH > winH-8 {
		y = box.Y + r.Y - estH - 4
	}
	y = max(y, 8)
	chrome.FloatShell(tk, sz, "Signature help").
		Style(s.Width(signaturePanelW), s.Position(s.Absolute), s.Left(x), s.Top(y)).
		Children(func() { a.signatureBody(tk, sz) })
}

// signatureBody paints the active signature with the parameter being
// written in the accent voice, and the overload count when several fit.
func (a *App) signatureBody(tk theme, sz metrics) {
	base := s.Of(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Ink))
	active := s.Of(s.TextColor(tk.AccentText), s.FontWeight(600))
	faint := s.Of(s.TextColor(tk.Faint))
	ui.Spans(func() []ui.Span {
		d := a.signatureHelp.Get()
		if d.Label == "" {
			return nil
		}
		spans := make([]ui.Span, 0, 4)
		if d.Active >= 0 && d.Active < len(d.Params) {
			p := d.Params[d.Active]
			if p.Start >= 0 && p.End <= len(d.Label) {
				spans = append(spans,
					ui.Span{Text: d.Label[:p.Start]},
					ui.Span{Text: d.Label[p.Start:p.End], Style: active},
					ui.Span{Text: d.Label[p.End:]})
			}
		}
		if len(spans) == 0 {
			spans = append(spans, ui.Span{Text: d.Label})
		}
		if d.Count > 1 {
			spans = append(spans, ui.Span{Text: fmt.Sprintf("  %d/%d", d.ActiveAt+1, d.Count), Style: faint})
		}
		return spans
	}).Style(base, s.MaxLines(2), s.MinWidth(0))
}
