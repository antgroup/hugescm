// Surface delegate event fan-out under the terminal lock.

package vt

import "github.com/antgroup/hugescm/modules/vt/crosswords"

// surfaceDelegateListener fires under Surface.mu; hooks are schedule-only except the color queries.
type surfaceDelegateListener struct{ s *Surface }

func (l surfaceDelegateListener) OnTitle(title string) {
	l.s.delegate.Action(l.s.id, SetTitleAction{Title: title})
}

// OnCwd fans OSC 7 as a CwdChangedAction; schedule-only.
func (l surfaceDelegateListener) OnCwd(cwd string) {
	l.s.delegate.Action(l.s.id, CwdChangedAction{Cwd: cwd})
}

// OnCommandExit fans OSC 133 ;D as a CommandExitAction; Code is -1 for the exit-less form.
func (l surfaceDelegateListener) OnCommandExit(code int) {
	l.s.delegate.Action(l.s.id, CommandExitAction{Code: code})
}

// OnShellStatus records the OSC 133 shell status and fans a ShellStatusAction.
func (l surfaceDelegateListener) OnShellStatus(status crosswords.ShellStatus) {
	l.s.shellStatus = status
	l.s.delegate.Action(l.s.id, ShellStatusAction{Status: status})
}

func (l surfaceDelegateListener) OnBell() {
	l.s.delegate.Action(l.s.id, RingBellAction{})
}

// OnDesktopNotification fans OSC 9 / OSC 777;notify as a DesktopNotificationAction.
func (l surfaceDelegateListener) OnDesktopNotification(title, body string) {
	l.s.delegate.Action(l.s.id, DesktopNotificationAction{Title: title, Body: body})
}

// OnOSC99Notification fans the assembled kitty OSC 99 notification as its action.
func (l surfaceDelegateListener) OnOSC99Notification(n crosswords.OSC99Notification) {
	l.s.delegate.Action(l.s.id, OSC99NotificationAction{Notification: n})
}

// OnKittyDnd fans the kitty OSC 72 machine change as its action.
func (l surfaceDelegateListener) OnKittyDnd(e crosswords.DND72Event) {
	l.s.delegate.Action(l.s.id, KittyDndEventAction{Kind: e.Kind, Op: e.Op, Registered: e.Registered})
}

func (l surfaceDelegateListener) OnProgress(report crosswords.ProgressReport) {
	l.s.delegate.Action(l.s.id, ProgressAction{
		State:    uint8(report.State),
		Value:    report.Progress,
		HasValue: report.HasProgress,
	})
}

// OnCommandStarted fans OSC 133 ;C as a CommandStartedAction.
func (l surfaceDelegateListener) OnCommandStarted(cmdline, expanded string) {
	l.s.delegate.Action(l.s.id, CommandStartedAction{Command: cmdline, Expanded: expanded})
}

// OnUserVar fans OSC 1337 SetUserVar as a UserVarAction.
func (l surfaceDelegateListener) OnUserVar(name, value string, set bool) {
	l.s.delegate.Action(l.s.id, UserVarAction{Name: name, Value: value, Set: set})
}

// OnPointerShape fans OSC 22 as a PointerShapeAction.
func (l surfaceDelegateListener) OnPointerShape(shape crosswords.PointerShape) {
	l.s.delegate.Action(l.s.id, PointerShapeAction{Shape: shape})
}

// OnMouseShiftCapture fans XTSHIFTESCAPE; the surface also stores it for pointer paths.
func (l surfaceDelegateListener) OnMouseShiftCapture(on bool) {
	l.s.mouseShiftCapture.Store(on)
	l.s.delegate.Action(l.s.id, MouseShiftCaptureAction{On: on})
}

// OnResizeWindow fans a program resize request as a ResizeWindowAction; the host decides whether to apply it.
func (l surfaceDelegateListener) OnResizeWindow(req crosswords.ResizeRequest) {
	l.s.delegate.Action(l.s.id, ResizeWindowAction{Rows: req.Rows, Columns: req.Columns})
}

// OnWindowVisibility fans XTWINOPS 1t/2t as a WindowVisibilityAction; the host decides whether to apply it.
func (l surfaceDelegateListener) OnWindowVisibility(visible bool) {
	l.s.delegate.Action(l.s.id, WindowVisibilityAction{Visible: visible})
}

// OnTransfer defers OSC 5113 Ask/Done past the lock; Reply bytes are already in the reply spool.
func (l surfaceDelegateListener) OnTransfer(action crosswords.TransferAction) {
	l.s.replyOps = append(l.s.replyOps, pendingHostOp{
		at:         len(l.s.replyAcc),
		transferOp: true,
		transfer:   action,
	})
}

// OnUnknownSequence fans unknown-sequence telemetry; dropping it is a valid host posture.
func (l surfaceDelegateListener) OnUnknownSequence(kind crosswords.UnknownSeqKind, name string) {
	l.s.delegate.Action(l.s.id, UnknownSequenceAction{Kind: uint8(kind), Name: name})
}

// OnProgramStatus fans OSC 7501 as a full-snapshot Action.
func (l surfaceDelegateListener) OnProgramStatus(records []crosswords.ProgramStatusRecord) {
	l.s.delegate.Action(l.s.id, ProgramStatusAction{Records: records})
}

// OnProgramResume fans OSC 7577's judged report as an Action.
func (l surfaceDelegateListener) OnProgramResume(read crosswords.ProgramResumeRead) {
	l.s.delegate.Action(l.s.id, ProgramResumeAction{Event: read})
}

// OnClipboardStore defers the OSC 52 store (a pasteboard IPC round trip) past the lock.
func (l surfaceDelegateListener) OnClipboardStore(kind crosswords.ClipboardKind, text string) {
	l.s.replyOps = append(l.s.replyOps, pendingHostOp{
		at:   len(l.s.replyAcc),
		kind: kind,
		text: text,
	})
}

// OnClipboardLoad records the OSC 52 `?` ask with its byte position; resolved after the lock.
func (l surfaceDelegateListener) OnClipboardLoad(kind crosswords.ClipboardKind, reply func(string)) {
	l.s.replyOps = append(l.s.replyOps, pendingHostOp{
		at:    len(l.s.replyAcc),
		load:  true,
		kind:  kind,
		reply: reply,
	})
}

// OnKittyClipWrite defers the OSC 5522 commit; the finish answers at the ask position.
func (l surfaceDelegateListener) OnKittyClipWrite(req crosswords.KittyClipWriteRequest, finish func(crosswords.KittyClipStatus)) {
	l.s.replyOps = append(l.s.replyOps, pendingHostOp{
		at:          len(l.s.replyAcc),
		kittyOp:     kittyOpWrite,
		kittyWrite:  req,
		kittyFinish: finish,
	})
}

// OnKittyClipRead defers the OSC 5522 read; the reply splices at the ask position.
func (l surfaceDelegateListener) OnKittyClipRead(req crosswords.KittyClipReadRequest, reply func(crosswords.KittyClipReadReply)) {
	l.s.replyOps = append(l.s.replyOps, pendingHostOp{
		at:         len(l.s.replyAcc),
		kittyOp:    kittyOpRead,
		kittyRead:  req,
		kittyReply: reply,
	})
}

// OnColorChange marks the palette snapshot dirty (color set/reset); the next RenderState.Update re-snapshots.
func (l surfaceDelegateListener) OnColorChange(index int, color *crosswords.ColorRGB) {
	l.s.paletteDirty.Store(true)
}

// OnColorQuery answers via the host resolver inside the critical section; nil drops the reply.
func (l surfaceDelegateListener) OnColorQuery(index int) *crosswords.ColorRGB {
	if r := l.s.colorResolver.Load(); r != nil {
		return (*r)(index)
	}
	return nil
}

// OnSpecialColorChange fans OSC 5 / 13..19 set/reset; the host re-publishes its theme from it.
func (l surfaceDelegateListener) OnSpecialColorChange(kind crosswords.SpecialColor, color *crosswords.ColorRGB) {
	a := SpecialColorAction{Kind: kind}
	if color != nil {
		a.Set = true
		a.Color = *color
	}
	l.s.delegate.Action(l.s.id, a)
}

// OnSpecialColorQuery answers via the host resolver; same in-lock contract as OnColorQuery.
func (l surfaceDelegateListener) OnSpecialColorQuery(kind crosswords.SpecialColor) *crosswords.ColorRGB {
	if r := l.s.specialColorResolver.Load(); r != nil {
		return (*r)(kind)
	}
	return nil
}
