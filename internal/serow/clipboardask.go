package serow

// clipboardask.go hosts the kitty clipboard ask. A shell's pty delegate
// asks off the frame; the frame adopts one ask at a time into the app's
// signals, and the dialog mounts once outside the page, so showing or
// answering it never remakes the window.

import (
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/term"

	"github.com/egoist/mygo/ui"
)

// clipboardAskState is the ask dialog's UI-thread state: the signals
// that show it, and the shell waiting on the answer.
type clipboardAskState struct {
	open  *ui.Signal[bool]
	title *ui.Signal[string]
	msg   *ui.Signal[string]
	owner *term.View
}

// clipboardAskTick carries a shell's pending ask into the dialog. One ask
// shows at a time; a dialog the user dismissed without answering (Escape)
// denies it, so the blocked reader finishes too.
func (a *App) clipboardAskTick() {
	if a.clip.open == nil {
		return
	}
	if a.clip.owner != nil {
		if !a.clip.open.Peek() {
			a.answerClipAsk(false)
		}
		return
	}
	for _, tv := range a.termTabs {
		if tv == nil {
			continue
		}
		tv.RunsMu.Lock()
		open, write, name := tv.ClipAskOpen, tv.ClipAskWrite, tv.ClipAskName
		tv.RunsMu.Unlock()
		if !open {
			continue
		}
		a.clip.owner = tv
		if write {
			a.clip.title.Set(i18n.T("Clipboard write request"))
			a.clip.msg.Set(i18n.Sprintf("The program %v wants to put its text on the clipboard. Allow?", name))
		} else {
			a.clip.title.Set(i18n.T("Clipboard read request"))
			a.clip.msg.Set(i18n.Sprintf("The program %v wants to read the clipboard contents. Allow?", name))
		}
		a.clip.open.Set(true)
		return
	}
}

// clipboardAskDialog mounts the ask once, after the page: the open signal
// shows it, and the title and message follow each ask.
func (a *App) clipboardAskDialog() {
	if a.clip.open == nil {
		return
	}
	ui.AlertDialog(a.clip.open, a.clip.title, a.clip.msg,
		ui.AlertButton{Label: i18n.T("Allow"), OnClick: func() { a.answerClipAsk(true) }},
		ui.AlertButton{Label: i18n.T("Deny"), Destructive: true, OnClick: func() { a.answerClipAsk(false) }})
}

// answerClipAsk records the answer and lowers the ask: the shell's reader
// takes the decision, and a queued ask shows on the next frame.
func (a *App) answerClipAsk(allow bool) {
	tv := a.clip.owner
	if tv == nil {
		return
	}
	a.clip.owner = nil
	tv.RunsMu.Lock()
	tv.ClipAskOpen = false
	decide := tv.ClipAskDecide
	tv.ClipAskDecide = nil
	tv.RunsMu.Unlock()
	a.clip.open.Set(false)
	if decide != nil {
		decide(allow)
	}
}
