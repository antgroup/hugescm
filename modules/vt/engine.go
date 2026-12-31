package vt

import (
	"errors"
	"sync/atomic"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// engine.go is the top of the pull-model embedder API: Engine, Surface, SurfaceDelegate.

// maxSurfaceCells bounds one live grid's cell count against absurd host dimensions; var so tests can shrink it.
var maxSurfaceCells uint64 = 32 << 20

var errSurfaceTooLarge = errors.New("vt: surface dimensions exceed cell budget")

// SurfaceID is the stable identifier an Engine assigns per Surface; the host receives it back on callbacks.
type SurfaceID uint64

// Action is the sealed terminal→host event sum-type; clipboard flows via [SurfaceDelegate.ClipboardWrite].
type Action interface {
	isAction()
}

// SetTitleAction is OSC 0/2; Subtitle is nil/"" unless OSC 0 also carried one.
type SetTitleAction struct {
	Title    string
	Subtitle string
}

func (SetTitleAction) isAction() {}

// RingBellAction is BEL.
type RingBellAction struct{}

func (RingBellAction) isAction() {}

// CursorBlinkingChangeAction is the blinking-cursor toggle (OSC 50 / DECSCUSR).
type CursorBlinkingChangeAction struct{}

func (CursorBlinkingChangeAction) isAction() {}

// ProgressAction is OSC 9;4: State is ConEmu numbering, Value 0-100 when HasValue.
type ProgressAction struct {
	State    uint8
	Value    uint8
	HasValue bool
}

func (ProgressAction) isAction() {}

// PointerShapeAction is OSC 22: the active screen's effective pointer shape changed.
type PointerShapeAction struct {
	Shape crosswords.PointerShape
}

func (PointerShapeAction) isAction() {}

// MouseShiftCaptureAction is XTSHIFTESCAPE (`CSI > s`); the host decides what shift-escape means.
type MouseShiftCaptureAction struct {
	On bool
}

// ResizeWindowAction is a program resize request (CSI 8 ; rows ; cols t or DECCOLM); 0 keeps that dimension and hosts may ignore it.
type ResizeWindowAction struct {
	Rows    int
	Columns int
}

func (ResizeWindowAction) isAction() {}

// WindowVisibilityAction is XTWINOPS CSI 1 t (show/de-iconify) or CSI 2 t (hide/iconify); hosts may ignore it.
type WindowVisibilityAction struct {
	Visible bool
}

func (WindowVisibilityAction) isAction() {}

func (MouseShiftCaptureAction) isAction() {}

// CwdChangedAction is OSC 7, the working-directory hint; an explicit OSC 0/2 SetTitle still wins.
type CwdChangedAction struct {
	Cwd string
}

func (CwdChangedAction) isAction() {}

// CommandExitAction is OSC 133 ;D; Code is -1 without a numeric code, 0 clean, 1..255 nonzero.
type CommandExitAction struct {
	Code int
}

func (CommandExitAction) isAction() {}

// CommandStartedAction is OSC 133 ;C with the reported command line and optional expanded form.
type CommandStartedAction struct {
	Command  string
	Expanded string
}

func (CommandStartedAction) isAction() {}

// UserVarAction is OSC 1337 SetUserVar; Set false means removed.
type UserVarAction struct {
	Name  string
	Value string
	Set   bool
}

func (UserVarAction) isAction() {}

// ShellStatusAction carries the full OSC 133 shell state after every marker change.
type ShellStatusAction struct {
	Status ShellStatus
}

func (ShellStatusAction) isAction() {}

// DesktopNotificationAction is OSC 9 / OSC 777;notify; hosts without a toast surface log it.
type DesktopNotificationAction struct {
	Title string
	Body  string
}

func (DesktopNotificationAction) isAction() {}

// OSC99NotificationAction is an assembled kitty OSC 99 notification (title/body joined across d=0 frames, or a Close arm).
type OSC99NotificationAction struct {
	Notification crosswords.OSC99Notification
}

func (OSC99NotificationAction) isAction() {}

// KittyDndEventAction is the kitty OSC 72 state-machine change the embedder may act on, or drop on the floor.
type KittyDndEventAction struct {
	Kind crosswords.DND72EventKind
	Op   uint32
	// Registered voices the Registration kind: the new drop-target state (true after t=a, false after t=A).
	Registered bool
}

func (KittyDndEventAction) isAction() {}

// UnknownSequenceAction is silent-drain telemetry for a sequence with no handler; dropping it is fine.
type UnknownSequenceAction struct {
	Kind uint8
	Name string
}

func (UnknownSequenceAction) isAction() {}

// ProgramStatusAction is OSC 7501 as a full snapshot; presentation is host-side only.
type ProgramStatusAction struct {
	Records []crosswords.ProgramStatusRecord
}

func (ProgramStatusAction) isAction() {}

// ProgramResumeAction is OSC 7577's judged report (verdict post mac/time gates);
// records and restore policy are host-side only.
type ProgramResumeAction struct {
	Event crosswords.ProgramResumeRead
}

func (ProgramResumeAction) isAction() {}

// TransferAskAction is OSC 5113 asking the host to allow or deny a transfer session; answer with [Surface.AnswerTransfer].
type TransferAskAction struct {
	Request TransferRequest
}

func (TransferAskAction) isAction() {}

// TransferDoneAction reports that an OSC 5113 transfer session ended; OK says whether it completed.
type TransferDoneAction struct {
	ID string
	OK bool
}

func (TransferDoneAction) isAction() {}

// SpecialColorAction is an OSC 5 / 13..19 / 4 alias / 21 special set or reset feeding host-side theme config.
type SpecialColorAction struct {
	Kind  crosswords.SpecialColor
	Set   bool
	Color crosswords.ColorRGB // valid when Set
}

func (SpecialColorAction) isAction() {}

// SurfaceDelegate is the host callback surface; schedule-only contract — never re-enter a *Surface under the lock.
type SurfaceDelegate interface {
	// Wakeup reports terminal state changed; may fire on any goroutine. Pollers may leave the no-op.
	Wakeup(surface SurfaceID)
	// Action fans a terminal→host event (title/bell/progress/cursor-blink).
	Action(surface SurfaceID, action Action)
	// ClipboardWrite forwards an OSC 52 store: the child hands `text` to the host.
	ClipboardWrite(surface SurfaceID, kind ClipboardKind, text string)
	// CloseSurface reports the child process exited or asked the terminal to close.
	CloseSurface(surface SurfaceID)
	// Output delivers host→child bytes when the Surface owns no PTY; payload is transient, copy if queueing.
	Output(surface SurfaceID, bytes []byte)
}

// DefaultSurfaceDelegate is a no-op [SurfaceDelegate] an embedder embeds to override selectively.
type DefaultSurfaceDelegate struct{}

func (DefaultSurfaceDelegate) Wakeup(SurfaceID)                                {}
func (DefaultSurfaceDelegate) Action(SurfaceID, Action)                        {}
func (DefaultSurfaceDelegate) ClipboardWrite(SurfaceID, ClipboardKind, string) {}
func (DefaultSurfaceDelegate) CloseSurface(SurfaceID)                          {}
func (DefaultSurfaceDelegate) Output(SurfaceID, []byte)                        {}

// SurfaceDesc is the construction spec an Engine turns into a Surface.
type SurfaceDesc struct {
	Cols       uint16 // cell columns (cols-first here; Surface stores & swaps to rows-first)
	Rows       uint16 // cell rows
	Scrollback int    // history-line cap (0 = no scrollback)
	// CursorShape is the initial cursor glyph; zero value is CursorShapeBlock. Blink is renderer-side.
	CursorShape CursorShape
	// CopyVisibleOnly omits SGR 8 concealed cells from copied selections.
	CopyVisibleOnly bool
}

// DefaultSurfaceDesc is the default construction spec: 80×24 cells, 10 000-line scrollback.
var DefaultSurfaceDesc = SurfaceDesc{
	Cols:       80,
	Rows:       24,
	Scrollback: 10000,
}

// Engine shares one [SurfaceDelegate] across its Surfaces; closing one is a host decision.
type Engine struct {
	delegate SurfaceDelegate
	// nextSurfaceID starts at 1 (0 = "no surface" in host bookkeeping); atomic for CreateSurface.
	nextSurfaceID atomic.Uint64
}

// NewEngine fans events through the delegate; nil installs [DefaultSurfaceDelegate] (all no-ops).
func NewEngine(delegate SurfaceDelegate) *Engine {
	if delegate == nil {
		delegate = DefaultSurfaceDelegate{}
	}
	return &Engine{delegate: delegate}
}

// Delegate returns the [SurfaceDelegate] this Engine fans events through.
func (e *Engine) Delegate() SurfaceDelegate { return e.delegate }

// CreateSurface constructs a [Surface] from the descriptor; an error only on zero cells.
func (e *Engine) CreateSurface(desc *SurfaceDesc) (*Surface, error) {
	if desc == nil {
		desc = &DefaultSurfaceDesc
	}
	if desc.Cols == 0 || desc.Rows == 0 {
		return nil, errors.New("vt: surface descriptor must have non-zero columns and rows")
	}
	if uint64(desc.Cols)*uint64(desc.Rows) > maxSurfaceCells {
		return nil, errSurfaceTooLarge
	}
	id := SurfaceID(e.nextSurfaceID.Add(1))
	return newSurface(e, id, desc)
}
