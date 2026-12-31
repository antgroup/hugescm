package crosswords

// ResizeRequest is a program's request to resize the window (CSI 8 ; rows ; cols t or DECCOLM); 0 keeps that dimension.
type ResizeRequest struct {
	Rows    int
	Columns int
}

// Delegate: nil-safe OSC fan-out; callbacks in Surface lock, schedule-only.
type Delegate interface {
	// OnTitle: OSC 0/2 set the window title. Empty string = cleared.
	OnTitle(title string)
	// OnCwd: OSC 7 / OSC 9;9 set the working directory; "" payload = absent.
	OnCwd(path string)
	// OnBell: BEL.
	OnBell()
	// OnDesktopNotification: OSC 9 (body-only) / OSC 777 ;notify (title+body).
	OnDesktopNotification(title, body string)
	// OnOSC99Notification: kitty OSC 99 assembled notification (Close=true carries a close arm; d=0 parts join one event); schedule-only like every delegate seam.
	OnOSC99Notification(n OSC99Notification)
	// OnKittyDnd: kitty OSC 72 embedder-facing machine change; the host reacts iff it has a drop surface, otherwise events may be ignored.
	OnKittyDnd(e DND72Event)
	// OnProgress: OSC 9;4; HasProgress = a percent was sent.
	OnProgress(report ProgressReport)
	// OnPointerShape: OSC 22 changed the active screen's effective pointer shape.
	OnPointerShape(shape PointerShape)
	// OnMouseShiftCapture: XTSHIFTESCAPE (CSI > s); host owns semantics.
	OnMouseShiftCapture(on bool)
	// OnResizeWindow: CSI 8 ; rows ; cols t or DECCOLM asked the host to resize the window; hosts may ignore.
	OnResizeWindow(req ResizeRequest)
	// OnWindowVisibility: XTWINOPS CSI 1 t asks to show/de-iconify the window, CSI 2 t to hide/iconify it.
	OnWindowVisibility(visible bool)
	// OnClipboardStore: OSC 52 store; base64 payload decoded to UTF-8 text.
	OnClipboardStore(kind ClipboardKind, text string)
	// OnClipboardLoad: OSC 52 load (?); reply writes the OSC 52 reply to PTY.
	OnClipboardLoad(kind ClipboardKind, reply func(text string))
	// OnKittyClipWrite: OSC 5522 write; host stores contents; finish once.
	OnKittyClipWrite(req KittyClipWriteRequest, finish func(status KittyClipStatus))
	// OnKittyClipRead: OSC 5522 read; reply once; unanswered = EPERM.
	OnKittyClipRead(req KittyClipReadRequest, reply func(res KittyClipReadReply))
	// OnColorChange: palette set (non-nil) / reset (nil); NamedColor, 0..255.
	OnColorChange(index int, color *ColorRGB)
	// OnColorQuery: no-override answer; nil drops, else rgb:RRRR/GGGG/BBBB.
	OnColorQuery(index int) *ColorRGB
	// OnCommandExit: OSC 133 ;D command-finished mark; -1 = exit-less form.
	OnCommandExit(code int)
	// OnCommandStarted: OSC 133 ;C reported a command line and optional expanded form.
	OnCommandStarted(cmdline, expanded string)
	// OnUserVar: OSC 1337 SetUserVar set or removed one variable.
	OnUserVar(name, value string, set bool)
	// OnProgramStatus: OSC 7501 snapshot per mutation; nil/empty = no records.
	OnProgramStatus(records []ProgramStatusRecord)
	// OnProgramResume: OSC 7577's judged report — the verdict already carries
	// the mac/time gates; records, liveness, persistence, and restore are host
	// policy (see program_resume.go).
	OnProgramResume(read ProgramResumeRead)
	// OnSpecialColorChange: OSC 5 / 13..19 / 4 aliases / 21 special set (non-nil) or reset (nil).
	OnSpecialColorChange(kind SpecialColor, color *ColorRGB)
	// OnSpecialColorQuery: no-override answer; nil keeps spec silence.
	OnSpecialColorQuery(kind SpecialColor) *ColorRGB
	// OnTransfer: OSC 5113 Ask/Done action (Reply bytes are written to the PTY by the core); schedule-only.
	OnTransfer(action TransferAction)
	// OnUnknownSequence: unhandled escape; observational, core ignores.
	OnUnknownSequence(kind UnknownSeqKind, name string)
}

// KittyClipReadRequest is the OSC 5522 read request the host answers.
type KittyClipReadRequest struct {
	Loc     KittyClipLocation
	Mimes   []string // the requested data representations, request order
	List    bool     // the targets ('.') listing was requested
	Name    string   // the caller-declared human name; empty = none
	Granted bool     // a session pw grant validated (would skip a prompt)
}

// KittyClipReadReply: non-empty Status = status packet, else success.
type KittyClipReadReply struct {
	Status    KittyClipStatus
	Contents  []KittyClipContent
	Available []string
	Remember  bool
}

// KittyClipWriteRequest is the OSC 5522 commit the host writes.
type KittyClipWriteRequest struct {
	Loc      KittyClipLocation
	Contents []KittyClipContent
	Name     string
	Granted  bool
}

// KittyClipWriteStatus is what finish answers: DONE or an errno status.
type KittyClipWriteStatus = KittyClipStatus

// noOpDelegate drops every event; installed by New, OSC branches nil-safe.
type noOpDelegate struct{}

func (noOpDelegate) OnTitle(string)                              {}
func (noOpDelegate) OnCwd(string)                                {}
func (noOpDelegate) OnBell()                                     {}
func (noOpDelegate) OnDesktopNotification(string, string)        {}
func (noOpDelegate) OnOSC99Notification(OSC99Notification)       {}
func (noOpDelegate) OnKittyDnd(DND72Event)                       {}
func (noOpDelegate) OnProgress(ProgressReport)                   {}
func (noOpDelegate) OnPointerShape(PointerShape)                 {}
func (noOpDelegate) OnMouseShiftCapture(bool)                    {}
func (noOpDelegate) OnResizeWindow(ResizeRequest)                {}
func (noOpDelegate) OnWindowVisibility(bool)                     {}
func (noOpDelegate) OnClipboardStore(ClipboardKind, string)      {}
func (noOpDelegate) OnClipboardLoad(ClipboardKind, func(string)) {}
func (noOpDelegate) OnKittyClipWrite(req KittyClipWriteRequest, finish func(KittyClipStatus)) {
	finish(KittyClipStatusENOSYS)
}
func (noOpDelegate) OnKittyClipRead(req KittyClipReadRequest, reply func(KittyClipReadReply)) {
	reply(KittyClipReadReply{Status: KittyClipStatusEPERM})
}
func (noOpDelegate) OnColorChange(int, *ColorRGB)                 {}
func (noOpDelegate) OnColorQuery(int) *ColorRGB                   { return nil }
func (noOpDelegate) OnCommandExit(int)                            {}
func (noOpDelegate) OnCommandStarted(string, string)              {}
func (noOpDelegate) OnUserVar(string, string, bool)               {}
func (noOpDelegate) OnProgramStatus([]ProgramStatusRecord)        {}
func (noOpDelegate) OnProgramResume(ProgramResumeRead)            {}
func (noOpDelegate) OnSpecialColorChange(SpecialColor, *ColorRGB) {}
func (noOpDelegate) OnSpecialColorQuery(SpecialColor) *ColorRGB   { return nil }
func (noOpDelegate) OnTransfer(TransferAction)                    {}
func (noOpDelegate) OnUnknownSequence(UnknownSeqKind, string)     {}

// SetDelegate installs the host fan-out; nil reverts to the no-op default.
func (t *Crosswords) SetDelegate(d Delegate) {
	if d == nil {
		d = noOpDelegate{}
	}
	t.delegate = d
}

// clipboardKindFor maps the OSC 52 selector byte; unknown returns false.
func clipboardKindFor(kind byte) (ClipboardKind, bool) {
	switch kind {
	case 'c':
		return ClipboardClipboard, true
	case 'p', 's':
		return ClipboardSelection, true
	}
	return 0, false
}
