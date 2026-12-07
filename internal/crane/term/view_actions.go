package term

// view_actions.go applies the surface's actions (titles, cwd, bell,
// notifications, drops) and exposes the view's read-outs.

import (
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/egoist/mygo/ui"
)

// ApplySpecialColor drains one OSC selection color set or reset.
func (tv *TermView) ApplySpecialColor(a vt.SpecialColorAction) {
	tv.oscSelMu.Lock()
	var rgb ui.Color
	if a.Set {
		rgb = ui.RGB(a.Color.R, a.Color.G, a.Color.B)
	}
	switch a.Kind {
	case crosswords.SpecialHighlightBackground:
		tv.oscSelBG = nil
		if a.Set {
			tv.oscSelBG = &rgb
		}
	case crosswords.SpecialHighlightForeground:
		tv.OscSelFG = nil
		if a.Set {
			tv.OscSelFG = &rgb
		}
	}
	tv.oscSelMu.Unlock()
	if f := tv.invalidate.Load(); f != nil {
		(*f)()
	}
}

// ApplyTitle stores one OSC 0/2 window title.
func (tv *TermView) ApplyTitle(a vt.SetTitleAction) {
	tv.oscMu.Lock()
	tv.title = a.Title
	tv.oscMu.Unlock()
	tv.wakeup()
}

// applyCwd stores one OSC 7 host-local path.
func (tv *TermView) applyCwd(a vt.CwdChangedAction) {
	tv.oscMu.Lock()
	tv.cwd = a.Cwd
	tv.oscMu.Unlock()
	tv.wakeup()
}

// applyCommandExit stores the latest OSC 133;D exit code.
func (tv *TermView) applyCommandExit(a vt.CommandExitAction) {
	tv.oscMu.Lock()
	tv.lastExit = a.Code
	tv.oscMu.Unlock()
	tv.wakeup()
}

// ApplyBell flashes the pane's border for bellFlash.
func (tv *TermView) ApplyBell(vt.RingBellAction) {
	deadline := time.Now().Add(BellFlash)
	tv.oscMu.Lock()
	tv.bellUntil = deadline
	tv.oscMu.Unlock()
	tv.wakeup() // light immediately
	time.AfterFunc(BellFlash, func() {
		tv.oscMu.Lock()
		if tv.bellUntil.Equal(deadline) {
			tv.bellUntil = time.Time{}
		}
		tv.oscMu.Unlock()
		tv.wakeup() // back to the resting color
	})
}

// applyNotification hands one OSC 9 or 777 notification to the toast lane.
func (tv *TermView) applyNotification(a vt.DesktopNotificationAction) {
	tv.oscMu.Lock()
	cb := tv.notify
	tv.oscMu.Unlock()
	if cb != nil && (a.Title != "" || a.Body != "") {
		cb(a.Title, a.Body)
	}
}

// applyOSC99 answers kitty's richer OSC 99 notification.
func (tv *TermView) applyOSC99(a vt.OSC99NotificationAction) {
	n := a.Notification
	if n.Close {
		return
	}
	tv.oscMu.Lock()
	cb := tv.notify99
	tv.oscMu.Unlock()
	if cb == nil || (n.Title == "" && n.Body == "") {
		return
	}
	cb(vt.OSC99NotificationAction{Notification: n})
}

// ReportNotificationClosed tells the shell its notification was dismissed.
func (tv *TermView) ReportNotificationClosed(id string) {
	if tv.Surf != nil {
		tv.Surf.NotificationClosed(id)
	}
}

// applyDnD tracks the shell's kitty OSC 72 drop-target registration.
func (tv *TermView) applyDnD(a vt.KittyDndEventAction) {
	tv.oscMu.Lock()
	tv.dndRegistered = a.Kind == crosswords.DND72EventRegistration && a.Registered
	tv.oscMu.Unlock()
	// Only the registration flag matters here.
}

// handleDrop hands native items to a registered shell, else pastes paths.
func (tv *TermView) handleDrop(paths []string) {
	if len(paths) == 0 {
		return
	}
	tv.oscMu.Lock()
	registered := tv.dndRegistered
	tv.oscMu.Unlock()
	if registered && tv.Surf != nil {
		var uris strings.Builder
		for i, p := range paths {
			if i > 0 {
				uris.WriteString("\n")
			}
			uris.WriteString((&url.URL{Scheme: "file", Path: p}).String())
		}
		items := []crosswords.DND72Item{{Mime: "text/uri-list", Data: uris.String()}}
		tv.Surf.DndDrop(0, 0, 1 /* copy */, items)
		return
	}
	var q strings.Builder
	for i, p := range paths {
		if i > 0 {
			q.WriteString(" ")
		}
		q.WriteString("'" + strings.ReplaceAll(p, "'", `'\''`) + "'")
	}
	tv.SendText(q.String() + " ")
}

// HeaderText composes the panel header from title, cwd, then fallback.
func (tv *TermView) HeaderText(fallback string) string {
	tv.oscMu.Lock()
	defer tv.oscMu.Unlock()
	if tv.title != "" {
		return tv.title
	}
	if tv.cwd != "" {
		return "zsh — " + filepath.Base(tv.cwd)
	}
	return fallback
}

// Cwd is the shell's working directory as its last OSC 7 said; empty
// before the shell reports one.
func (tv *TermView) Cwd() string {
	tv.oscMu.Lock()
	defer tv.oscMu.Unlock()
	return tv.cwd
}

// Title is the shell's last OSC 0/2 window title; "" before one arrives.
func (tv *TermView) Title() string {
	tv.oscMu.Lock()
	defer tv.oscMu.Unlock()
	return tv.title
}

// StartDir is the directory the shell was started in, restore included.
func (tv *TermView) StartDir() string { return tv.startDir }

// ShellName names the shell the pane runs, for the pane's head: the
// shell the PTY started, or the one the restore chose.
func (tv *TermView) ShellName() string {
	if tv == nil {
		return ""
	}
	if tv.shellName != "" {
		return tv.shellName
	}
	if tv.spawn.Shell != "" {
		return filepath.Base(tv.spawn.Shell)
	}
	return "shell"
}

// SetCanvasRadius rounds the canvas's bottom corners; a negative value
// follows the app card's own arc.
func (tv *TermView) SetCanvasRadius(f float32) { tv.canvasRadius = f }

// FocusCanvas hands the keyboard to the terminal canvas on the next
// frame: a new split, or a pane picked with the keyboard.
func (tv *TermView) FocusCanvas() {
	tv.canvasFocusNow = true
}

// DropCanvasFocus retires a pending hand-off, so a newer focus request
// on another pane is not overridden by this one's stale one-shot.
func (tv *TermView) DropCanvasFocus() { tv.canvasFocusNow = false }

// ExitMark is the latest nonzero OSC 133;D exit code, 0 when clean.
func (tv *TermView) ExitMark() int {
	tv.oscMu.Lock()
	defer tv.oscMu.Unlock()
	if tv.lastExit > 0 {
		return tv.lastExit
	}
	return 0
}

// BellActive reports whether the BEL flash is lit.
func (tv *TermView) BellActive() bool {
	tv.oscMu.Lock()
	defer tv.oscMu.Unlock()
	return time.Now().Before(tv.bellUntil)
}

// SetNotify installs the host's toast callback.
func (tv *TermView) SetNotify(cb func(title, body string)) {
	tv.oscMu.Lock()
	tv.notify = cb
	tv.oscMu.Unlock()
}

// SetNotify99 installs the host's kitty-notification callback.
func (tv *TermView) SetNotify99(cb func(a vt.OSC99NotificationAction)) {
	tv.oscMu.Lock()
	tv.notify99 = cb
	tv.oscMu.Unlock()
}
