package vt

import (
	"sync/atomic"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// engine.go is the top of the pull-model embedder API: Engine, Surface, SurfaceDelegate.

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

// MouseShiftCaptureAction is XTSHIFTESCAPE (`CSI > s`); the host decides what shift-escape means.
type MouseShiftCaptureAction struct {
	On bool
}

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

// SpecialColorAction is an OSC 5 / 13..19 set or reset feeding host-side theme config.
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
	Shell       string   // "" = the host/user default shell (Phase-3 resolves)
	Args        []string // extra args to the shell
	WorkingDir  string   // "" = the host process's cwd
	Cols        uint16   // cell columns (cols-first here; Surface stores & swaps to rows-first)
	Rows        uint16   // cell rows
	PixelWidth  uint16   // grid pixel width (kitty image math in Phase-4; unused by pkg/vt otherwise)
	PixelHeight uint16   // grid pixel height
	Scrollback  int      // history-line cap (0 = no scrollback)
	// CursorShape is the initial cursor glyph; zero value is CursorShapeBlock. Blink is renderer-side.
	CursorShape CursorShape
}

// DefaultSurfaceDesc is the default construction spec: 80×24 cells, 720×432 px, 10 000-line scrollback.
var DefaultSurfaceDesc = SurfaceDesc{
	Cols:        80,
	Rows:        24,
	PixelWidth:  720,
	PixelHeight: 432,
	Scrollback:  10000,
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
	id := SurfaceID(e.nextSurfaceID.Add(1))
	return newSurface(e, id, desc)
}
