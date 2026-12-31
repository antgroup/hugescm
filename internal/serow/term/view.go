package term

// view.go is the terminal view's base: the PTY, the vt surface, the
// delegate, lifecycle and the render loop. Shaping, drawing, input and
// side effects live in view_*.go.

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Delegate fans a Surface's events to the host without re-entering it.
type Delegate struct {
	vt.DefaultSurfaceDelegate
	TV *View
}

// BellFlash is the BEL pane flash's duration; a var for tests.
var BellFlash = 800 * time.Millisecond

func (d *Delegate) Wakeup(vt.SurfaceID) {
	if f := d.TV.invalidate.Load(); f != nil {
		(*f)()
	}
}

func (d *Delegate) Output(_ vt.SurfaceID, p []byte) {
	debugLog("term pty -> vt: %d bytes", len(p))
	d.TV.ptyWrite(p)
}

func (d *Delegate) CloseSurface(_ vt.SurfaceID) {
	go d.TV.onShellExit()
}

// ClipboardWrite forwards an OSC 52 store: the user confirms before the
// child's text reaches the system clipboard.
func (d *Delegate) ClipboardWrite(_ vt.SurfaceID, _ vt.ClipboardKind, text string) {
	if d.TV == nil {
		return
	}
	tv := d.TV
	if !tv.osc52Write.Load() {
		return
	}
	tv.AskClipboard(true, "terminal", func(allow bool) {
		if allow && tv.SetClipboard != nil {
			tv.SetClipboard(text)
		}
	})
}

// Action drains the terminal-to-host events zeta consumes.
func (d *Delegate) Action(_ vt.SurfaceID, a vt.Action) {
	switch a := a.(type) {
	case vt.SpecialColorAction:
		d.TV.ApplySpecialColor(a)
	case vt.SetTitleAction:
		d.TV.ApplyTitle(a)
	case vt.CwdChangedAction:
		d.TV.applyCWD(a)
	case vt.CommandExitAction:
		d.TV.applyCommandExit(a)
	case vt.RingBellAction:
		d.TV.ApplyBell(a)
	case vt.DesktopNotificationAction:
		d.TV.applyNotification(a)
	case vt.OSC99NotificationAction:
		d.TV.applyOSC99(a)
	case vt.KittyDndEventAction:
		d.TV.applyDnD(a)
	case vt.ProgramResumeAction:
		if d.TV != nil && d.TV.OnProgramResume != nil {
			d.TV.OnProgramResume(a.Event)
		}
	case vt.UnknownSequenceAction:
		debugLog("term unknown seq: kind=%d name=%q", a.Kind, a.Name)
	}
}

// Look is the terminal's live appearance.
type Look struct {
	Shape          vt.CursorShape
	Blink          bool
	Theme          string
	FontPt         float32
	Family         string // empty means the platform mono stack
	LineHeight     float64
	Ligatures      bool
	BoldColor      string // "" = Auto, "bright", or #rgb/#rrggbb
	LightOpt       bool
	ClipboardOSC52 string        // off | read | write | rw
	CodepointMap   []FontMapRule // range -> fallback family
}

// Spawn is the PTY's construction spec.
type Spawn struct {
	Shell   string
	Args    []string
	Dir     string
	Env     []string
	Profile string // the named profile this shell came from; "" = unnamed
	Version string // the app version reported to the shell's programs
	// Pipeless runs Windows' in-process console engine instead of the
	// sidecar conhost; ignored where conosta is not the backend.
	Pipeless bool
	// Restore replays a saved display before the shell starts; nil is a
	// fresh terminal.
	Restore *History
	// ResumeToken arms OSC 7577 for this surface (empty = off).
	ResumeToken string
	// ShellNonce verifies OSC 633 command lines emitted by an opted-in
	// shell integration script; empty marks all command lines untrusted.
	ShellNonce string
}

// Chrome is the slice of the app's theme the terminal canvas borrows:
// accent edges, the card corner and the hairline width. The app pushes it
// through SetChrome each frame it has fresh tokens.
type Chrome struct {
	Accent, AccentBorder, HairlineStrong s.Color
	BlockRadius, HairlineW               float32
	// OpenURL is the host's link policy: an OSC 8 click hands its target
	// here instead of reaching the platform directly.
	OpenURL func(string)
}

// View owns one terminal: a VT surface and a PTY to the shell.
type View struct {
	eng     *vt.Engine
	Surf    *vt.Surface
	Theme   terminalTheme // this shell's theme, fixed at open
	Restart func()        // the host's restart callback, set by ensureTermView (the exited menu's item)
	// KeepOutput keeps a finished task's surface painted after exit instead
	// of collapsing to the empty shell face.
	KeepOutput bool
	// RestartLabel names the exited menu's restart verb; empty means the
	// shell's default.
	RestartLabel string
	// OnWake asks the app to rebuild its page when this shell changes
	// something the page mounts (the find bar), set by the host.
	OnWake func()
	// OnOutput taps each PTY output chunk before it enters the emulator
	// (task problem matching); it runs on the reader goroutine.
	OnOutput func([]byte)
	// OnExit runs once when the shell exits with its reaped exit code
	// (-1 when unknown); it runs off the UI thread.
	OnExit func(int)
	// OnFocusChanged hears the canvas take or lose the keyboard, so the
	// host can sync its focused-pane pointer and repaint the head.
	OnFocusChanged func(bool)
	focusLogged    bool
	Self           ui.Element // the canvas's own element for focus checks
	// Retained-UI state: the search field's text and the bell flash are
	// signals the canvas and the search bar follow.
	searchEdit *ui.Signal[string]
	bell       *ui.Signal[bool]
	uiCtx      *ui.Context
	// Terminal search state lives per shell and dies with Close.
	searchOpen     bool           // the bar is up
	SearchEdit     string         // the last text the search field showed
	SearchMatches  []vt.GridMatch // SearchGridStamped over the whole grid
	SearchEpoch    uint64         // the epoch the table was stamped at
	searchHealAt   time.Time      // the last heal's stamp
	SearchIdx      int            // the active match, -1 before navigation
	searchTimer    *time.Timer    // the 150ms debounce for live typing
	LastSeenEdit   string         // the binding text the debounce last saw
	searchFocusNow bool           // one-shot: the search input wants the keyboard
	canvasFocusNow bool           // one-shot: closing the bar returns the keyboard here
	// canvasRadius rounds the canvas's bottom corners; a negative value
	// follows the app card's own arc. A split squares the internal panes
	// and lets the card's clip round the outer ones.
	canvasRadius float32
	// The cursor cell and the canvas origin the last draw painted, fed to
	// TextCaret next frame.
	curCol, curLine int
	curW, curH      float32 // the cursor cell's dip size (cellDipW/H at write time)
	curX, curY      float32 // the canvas origin in window DIPs
	curSeen         bool
	RS              *vt.RenderState

	// Passive shell-integration capabilities: observed from raw PTY output
	// without modifying it, guarded by shellMu.
	shellMu   sync.Mutex
	shell     shellTracker
	shellScan oscScanner

	// OSC-derived state (title, cwd, exit, bell, notifications), guarded by
	// oscMu because actions fire under the Surface lock.
	oscMu         sync.Mutex
	title         string
	cwd           string
	lastExit      int
	bellUntil     time.Time
	notify        func(title, body string)           // OSC 9/777's toast callback
	notify99      func(a vt.OSC99NotificationAction) // kitty OSC 99's callback
	dndRegistered bool                               // the shell announced itself a drop target
	dndHovered    bool                               // a native file drag hovers the canvas

	// OSC 17/19/21 special-color overrides, guarded by oscSelMu.
	oscSelMu      sync.Mutex
	oscSelBG      *s.Color
	OscSelFG      *s.Color
	oscCursorText *s.Color
	oscVisualBell *s.Color

	Pty     PTY
	writeCh chan []byte // single writer goroutine drains it, in order
	done    chan struct{}
	// Close drops done exactly once; the queue itself never closes.
	writeOnce sync.Once

	// invalidate holds the frame request callback captured at view build.
	invalidate atomic.Pointer[func()]

	// Clipboard supplies paste contents and takes copied text.
	Clipboard    func() string
	SetClipboard func(string)

	Exited atomic.Bool
	// ExitCode is the reaped exit status: -2 until the shell exits, -1
	// when the platform cannot report one.
	ExitCode atomic.Int32
	exitOnce sync.Once
	ready    bool
	// HistRev counts the display's output bursts, so the host saves the
	// history only when it moved.
	HistRev atomic.Uint64

	// The cursor shape is fixed at surface construction; blink is live.
	// cursorBlink and CursorShape are the configured look. The shape is
	// applied live on a settings change, but a program's own DECSCUSR/OSC 50
	// still wins until the next change.
	cursorBlink bool
	CursorShape vt.CursorShape
	FontPt      float32 // the shell font's point size
	FontFamily  string  // "" = the platform mono stack
	LineHeight  float64 // the line-height multiplier
	Ligatures   bool    // the programming-ligature feature string
	BoldColor   string  // empty means auto; "bright" or a fixed hex
	BoldHex     s.Color // the parsed fixed ink
	BoldHexOK   bool
	// ClipboardPolicy gates OSC 52 / 5522 reads and writes; "" = default.
	ClipboardPolicy string
	osc52Read       atomic.Bool
	osc52Write      atomic.Bool
	// FontMap overrides the fallback family for codepoint ranges.
	FontMap []FontMapRule
	// OnProgramResume receives OSC 7577 reports judged by the surface.
	OnProgramResume func(crosswords.ProgramResumeRead)
	// ResumeID keys this shell's program-resume records.
	ResumeID  string
	spawn     Spawn
	shellName string // basename of the shell the PTY actually runs
	startDir  string // the directory the shell started in (restore applied)
	// blinkOn/blinkSet remember the last painted blink phase.
	blinkOn  bool
	blinkSet bool

	// Cell metrics in device pixels and their DIP sizes.
	CellW, CellH, Ascent float32
	CellDipW, CellDipH   float32
	// FitDipW is the widest printable-ASCII advance in DIPs: the box a
	// glyph shrinks to when it overflows its cells (emoji, fallback
	// faces), as mygo's terminal plugin fits them.
	FitDipW   float32
	FontPx    ui.Font
	LastScale float32

	focused bool // captured at build: the cursor tints brighter in focus

	// selection drag state
	dragging   bool
	lastClick  time.Time
	clickCount int
	lastLine   int
	lastCol    int

	// The plain-text hover face: the pointed span, -1 when idle.
	HoverLine, HoverC0, HoverC1 int

	// Row paint runs, rebuilt when the row's snapshot or dirty bit changes.
	RunsMu sync.Mutex
	runs   map[int]rowRuns

	// Kitty clipboard asks, the OSC 8 open queue and the menu anchor cell.
	ClipAskOpen       bool
	ClipAskWrite      bool
	ClipAskName       string
	ClipAskDecide     func(bool)
	PendingLink       string
	menuLine, menuCol int
	Dark              bool   // the last frame's dark flag (the accent tokens)
	chrome            Chrome // the app theme bits this canvas borrows

	// The scrollback scrollbar's rect and drag state.
	LastRect   ui.Rect
	sbDragging bool
	sbGrabY    float32
	sbOff      int

	// The inline-image bitmap cache.
}

// Clipboard is the host clipboard pair the shell's OSC 52 asks ride on.
type Clipboard struct {
	Read  func() string
	Write func(string)
}

// FontMapRule is one codepoint-range fallback override (inclusive).
type FontMapRule struct {
	Lo, Hi rune
	Family string
}

// Options is one shell's construction spec.
type Options struct {
	Spawn      Spawn
	Look       Look
	Scrollback int
	Clipboard  Clipboard
	OnWake     func() // host rebuild hook, wired before the PTY starts
	OnOutput   func([]byte)
	OnExit     func(int)
}

// New spawns the user's shell and drives it through a VT surface.
func New(opts Options) *View {
	spawn, look := opts.Spawn, opts.Look
	clipboard, setClipboard := opts.Clipboard.Read, opts.Clipboard.Write
	// The theme is an instance copy; shells never share color state.
	tv := &View{runs: map[int]rowRuns{},
		canvasRadius: -1,
		Clipboard:    clipboard, SetClipboard: setClipboard,
		cursorBlink: look.Blink, CursorShape: look.Shape,
		FontPt: look.FontPt, FontFamily: look.Family, LineHeight: look.LineHeight,
		Ligatures: look.Ligatures, BoldColor: look.BoldColor, spawn: spawn,
		ClipboardPolicy: look.ClipboardOSC52, FontMap: look.CodepointMap,
		OnWake: opts.OnWake, OnOutput: opts.OnOutput, OnExit: opts.OnExit}
	tv.ExitCode.Store(-2)
	tv.shell.nonce = spawn.ShellNonce
	tv.osc52Read.Store(osc52ReadAllowed(look.ClipboardOSC52))
	tv.osc52Write.Store(osc52WriteAllowed(look.ClipboardOSC52))
	tv.BoldHex, tv.BoldHexOK = ParseBoldHex(look.BoldColor)
	tv.Theme = ThemeByName(look.Theme)
	tv.Theme.ApplyLightOpt(look.LightOpt)
	tv.writeCh = make(chan []byte, 256)
	tv.done = make(chan struct{})
	desc := vt.DefaultSurfaceDesc
	desc.Scrollback = opts.Scrollback
	desc.CursorShape = look.Shape
	tv.eng = vt.NewEngine(&Delegate{TV: tv})
	surf, err := tv.eng.CreateSurface(&desc)
	if err != nil {
		log.Printf("terminal: create surface: %v", err)
		tv.ExitCode.Store(-1)
		tv.Exited.Store(true)
		return tv
	}
	tv.Surf = surf
	tv.RS = surf.NewRenderState()
	if spawn.ResumeToken != "" {
		tv.Surf.SetProgramResumeToken(spawn.ResumeToken)
	}
	// OSC 52 load queries answer from the system clipboard only when the
	// configured policy allows reads; a denied read is the empty payload.
	tv.Surf.SetClipboardLoader(func(vt.ClipboardKind) string {
		if !tv.osc52Read.Load() {
			return ""
		}
		if tv.Clipboard != nil {
			return tv.Clipboard()
		}
		return ""
	})
	// The OSC color query readback answers from this shell's own theme.
	tv.Surf.SetColorResolver(tv.ColorSlotResolver)
	tv.Surf.SetSpecialColorResolver(tv.specialColorResolver)
	// The birth-time cell-size feed lives in ensureTermView.
	// The kitty clipboard asks never remember an answer; deny by default.
	tv.Surf.SetKittyClipboardReader(func(req vt.KittyClipReadRequest) vt.KittyClipReadReply {
		debugLog("clip reader: mimes=%v name=%q", req.Mimes, req.Name)
		if !tv.osc52Read.Load() {
			return vt.KittyClipReadReply{Status: vt.KittyClipStatusEPERM}
		}
		decided := make(chan bool, 1)
		tv.AskClipboard(false, req.Name, func(allow bool) { decided <- allow })
		var res vt.KittyClipReadReply
		if !<-decided {
			res.Status = vt.KittyClipStatusEPERM
			return res
		}
		if tv.Clipboard == nil {
			return res
		}
		// The reply's mime echoes the request's own.
		text := tv.Clipboard()
		debugLog("clip reader: text=%q", text)
		mime := "text/plain"
		if len(req.Mimes) > 0 {
			mime = req.Mimes[0]
		}
		if text != "" {
			res.Contents = []vt.KittyClipContent{{Mime: mime, Data: []byte(text)}}
		}
		return res
	})
	tv.Surf.SetKittyClipboardWriter(func(req vt.KittyClipWriteRequest) vt.KittyClipStatus {
		if !tv.osc52Write.Load() {
			return vt.KittyClipStatusEPERM
		}
		decided := make(chan bool, 1)
		tv.AskClipboard(true, req.Name, func(allow bool) { decided <- allow })
		if !<-decided {
			return vt.KittyClipStatusEPERM
		}
		if tv.SetClipboard == nil {
			return vt.KittyClipStatusEPERM
		}
		for _, c := range req.Contents {
			if c.Mime == "text/plain" || strings.HasPrefix(c.Mime, "text/plain;") {
				tv.SetClipboard(string(c.Data))
				return vt.KittyClipStatusDONE
			}
		}
		return vt.KittyClipStatusEINVAL
	})
	// The saved display lands before the shell does, so its prompt follows
	// the old scrollback instead of starting a fresh screen.
	tv.restoreHistory(spawn.Restore)
	if err := tv.openPTY(); err != nil {
		log.Printf("terminal: open pty: %v", err)
		tv.ExitCode.Store(-1)
		tv.Exited.Store(true)
	}
	return tv
}

// Close shuts the shell down exactly once.
func (tv *View) Close() {
	tv.RunsMu.Lock()
	if tv.searchTimer != nil {
		tv.searchTimer.Stop()
		tv.searchTimer = nil
	}
	tv.RunsMu.Unlock()
	tv.writeOnce.Do(func() {
		close(tv.done)
		tv.Pty.Close()
	})
}

// Done closes when this view's shell is shut down.
func (tv *View) Done() <-chan struct{} { return tv.done }

// ProcessEvents exposes the platform's process-tree hints; nil = poll only.
func (tv *View) ProcessEvents() <-chan struct{} {
	if tv == nil {
		return nil
	}
	return tv.Pty.ProcessEvents()
}

// HookAskClipboard is the tests' synchronous ask seam.
var HookAskClipboard func(write bool, name string) bool

// AskClipboard posts the kitty clipboard ask as one dialog per request.
func (tv *View) AskClipboard(write bool, name string, decide func(bool)) {
	if HookAskClipboard != nil {
		decide(HookAskClipboard(write, name))
		return
	}
	tv.RunsMu.Lock()
	tv.ClipAskOpen, tv.ClipAskWrite, tv.ClipAskName, tv.ClipAskDecide = true, write, name, decide
	tv.RunsMu.Unlock()
	tv.wakeup()
}

// HookPtyWrite is the tests' seam on OSC reply bytes.
var HookPtyWrite func([]byte)

// ptyWrite queues bytes to the shell through a writer goroutine. The
// caller's slice is encoder scratch, so the queue keeps its own copy.
func (tv *View) ptyWrite(p []byte) {
	if HookPtyWrite != nil {
		HookPtyWrite(p)
	}
	select {
	case <-tv.done:
		return
	default:
	}
	buf := append([]byte(nil), p...)
	select {
	case <-tv.done:
	case tv.writeCh <- buf:
	default: // the shell stopped draining: drop this chunk
	}
}

// writerLoop drains the write queue to the shell, preserving order.
func (tv *View) writerLoop() {
	for {
		select {
		case <-tv.done:
			return
		case b := <-tv.writeCh:
			tv.Pty.Write(b)
		}
	}
}

// openPTY starts the shell and a reader goroutine feeding the emulator.
func (tv *View) openPTY() error {
	shell := tv.spawn.Shell
	if h := tv.spawn.Restore; h != nil {
		shell = restoreShell(shell, h.Shell)
	}
	if shell == "" {
		shell = os.Getenv("SHELL")
	}
	args := append([]string(nil), tv.spawn.Args...)
	if runtime.GOOS == "windows" {
		if shell == "" {
			shell = os.Getenv("COMSPEC")
		}
		if shell == "" {
			shell = "cmd.exe"
		}
		if len(args) == 0 {
			args = nil // cmd.exe/PowerShell take no -i
		}
	} else {
		if shell == "" {
			shell = "/bin/bash"
		}
		if len(args) == 0 {
			args = []string{"-i"}
		}
	}
	dir := tv.spawn.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	if h := tv.spawn.Restore; h != nil {
		dir = restoreDir(dir, h.CWD)
	}
	env := Env(os.Environ(), tv.spawn.Version, tv.spawn.Env)
	tv.shellName = filepath.Base(shell)
	tv.startDir = dir
	cmd := exec.Command(shell, args...)
	cmd.Dir, cmd.Env = dir, env
	tv.Pty.SetPipeless(tv.spawn.Pipeless)
	if err := tv.Pty.Start(cmd); err != nil {
		return err
	}
	tv.ready = true
	go tv.writerLoop()
	go tv.ioLoop()
	return nil
}

// Env is the shell's environment: the caller's without the terminal
// variables a parent terminal left behind, then ours, then the profile's,
// which win. Duplicates matter: a child's getenv answers with the first
// entry, so the parent's TERM_PROGRAM would otherwise outrank ours.
func Env(base []string, version string, profile []string) []string {
	ours := []string{
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=serow",
		"TERM_PROGRAM_VERSION=" + version,
		"ZETA_DESKTOP=1",
	}
	return mergeEnv(base, append(ours, profile...))
}

// mergeEnv returns base without the keys kv sets, then kv with only the
// last value of each key, which wins.
func mergeEnv(base, kv []string) []string {
	last := make(map[string]int, len(kv))
	for i, e := range kv {
		if k, _, ok := strings.Cut(e, "="); ok {
			last[k] = i
		}
	}
	out := make([]string, 0, len(base)+len(kv))
	for _, e := range base {
		k, _, _ := strings.Cut(e, "=")
		if _, dup := last[k]; dup {
			continue
		}
		out = append(out, e)
	}
	for i, e := range kv {
		if k, _, ok := strings.Cut(e, "="); ok && last[k] != i {
			continue
		}
		out = append(out, e)
	}
	return out
}

// ioLoop reads the PTY and injects bytes until the child exits.
func (tv *View) ioLoop() {
	buf := make([]byte, 64*1024)
	for {
		n, err := tv.Pty.Read(buf)
		if n > 0 {
			if tv.OnOutput != nil {
				tv.OnOutput(buf[:n])
			}
			tv.observeOutput(buf[:n])
			tv.Surf.Inject(buf[:n])
			tv.HistRev.Add(1)
		}
		if err != nil {
			tv.Surf.FlushSync()
			tv.onShellExit()
			return
		}
	}
}

// resizeWithPixels keeps the emulator and PTY at the current cell counts.
func (tv *View) resizeWithPixels(cols, rows, pw, ph int) {
	cols, rows = max(cols, 2), max(rows, 2)
	tv.Surf.Resize(uint16(cols), uint16(rows), uint16(max(pw, 8)), uint16(max(ph, 16)))
	tv.Pty.Resize(uint16(cols), uint16(rows))
}

// sendKey encodes a key press through the VT.
func (tv *View) sendKey(ev vt.KeyEvent) {
	tv.Surf.Key(&ev)
}

// SendText feeds committed text (typing, IME) through unchanged.
func (tv *View) SendText(text string) {
	debugLog("term pty write: %d bytes", len(text))
	if text == "" {
		return
	}
	tv.Surf.Write([]byte(text))
}

// PasteText writes clipboard contents through the paste sanitizer.
func (tv *View) PasteText(text string) {
	if text == "" || tv.Surf == nil || tv.writeClosed() {
		return
	}
	go tv.Surf.Paste(text)
}

// writeClosed reports whether Close has dropped the done channel.
func (tv *View) writeClosed() bool {
	select {
	case <-tv.done:
		return true
	default:
		return false
	}
}

// shapeCache keeps text runs' glyphs across frames.
var (
	shapeCache    sync.Map     // shapeKey → []ui.Glyph
	shapeCacheLen atomic.Int64 // the cache bound's counter (no O(n) walks)
)

// SetChrome pushes the app theme bits the canvas borrows. Call it before
// View whenever the window's tokens change (a repaint phase is enough).
func (tv *View) SetChrome(ch Chrome) { tv.chrome = ch }

// ParseBoldHex parses a fixed bold ink; false for auto or invalid.
func ParseBoldHex(word string) (s.Color, bool) {
	w := strings.ToLower(strings.TrimSpace(word))
	if !config.IsHexColor(w) {
		return s.Color{}, false
	}
	if len(w) == 4 {
		w = string([]byte{'#', w[1], w[1], w[2], w[2], w[3], w[3]})
	}
	n, err := strconv.ParseUint(w[1:], 16, 32)
	if err != nil {
		return s.Color{}, false
	}
	return s.RGB(uint8(n>>16), uint8(n>>8), uint8(n)), true
}

// scheduleRepaint asks for the following frame from the UI thread.
func (tv *View) scheduleRepaint() {
	if f := tv.invalidate.Load(); f != nil {
		(*f)()
	}
}

// resetRuns drops the per-row paint cache.
func (tv *View) resetRuns() {
	tv.RunsMu.Lock()
	tv.runs = map[int]rowRuns{}
	tv.RunsMu.Unlock()
}

// LiveApply carries settings changes to a running shell; cursor shape is
// excluded because the program owns it after birth.
func (tv *View) LiveApply(look Look) {
	tv.cursorBlink = look.Blink
	// Only a shape CHANGE reaches the surface: a theme or font change must
	// not wipe a running program's DECSCUSR choice.
	if tv.CursorShape != look.Shape {
		tv.CursorShape = look.Shape
		if tv.Surf != nil {
			tv.Surf.SetCursorShape(look.Shape)
		}
	}
	tv.Theme = ThemeByName(look.Theme)
	tv.Theme.ApplyLightOpt(look.LightOpt)
	tv.BoldColor = look.BoldColor
	tv.BoldHex, tv.BoldHexOK = ParseBoldHex(look.BoldColor)
	tv.ClipboardPolicy = look.ClipboardOSC52
	tv.osc52Read.Store(osc52ReadAllowed(look.ClipboardOSC52))
	tv.osc52Write.Store(osc52WriteAllowed(look.ClipboardOSC52))
	if !sameFontMap(tv.FontMap, look.CodepointMap) {
		tv.FontMap = append([]FontMapRule(nil), look.CodepointMap...)
		tv.resetRuns()
	}
	if tv.FontPt != look.FontPt || tv.FontFamily != look.Family ||
		tv.LineHeight != look.LineHeight || tv.Ligatures != look.Ligatures {
		tv.FontPt = look.FontPt
		tv.FontFamily = look.Family
		tv.LineHeight = look.LineHeight
		tv.Ligatures = look.Ligatures
		tv.CellDipH = 0 // the draw's measureOnce gate: force the remeasure
	}
	tv.resetRuns()
	tv.scheduleRepaint()
}

// SelPaint returns the drag's wash; a program-set OSC 17 takes precedence.
func (tv *View) SelPaint() s.Color {
	tv.oscSelMu.Lock()
	defer tv.oscSelMu.Unlock()
	if tv.oscSelBG != nil {
		return *tv.oscSelBG
	}
	return tv.Theme.Sel
}

// SearchOpenNow is the panel's read of the bar state.
func (tv *View) SearchOpenNow() bool {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	return tv.searchOpen
}

// SearchEditSignal returns the signal the search field binds.
func (tv *View) SearchEditSignal() *ui.Signal[string] {
	if tv.searchEdit == nil {
		tv.searchEdit = ui.NewSignal(tv.SearchEdit)
	}
	return tv.searchEdit
}

// SearchFocusPending consumes the one-shot focus request.
func (tv *View) SearchFocusPending() bool {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	f := tv.searchFocusNow
	tv.searchFocusNow = false
	return f
}

// takeCanvasFocus consumes the one-shot hand-back after the bar closes.
func (tv *View) takeCanvasFocus() bool {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	f := tv.canvasFocusNow
	tv.canvasFocusNow = false
	return f
}

// osc52ReadAllowed/osc52WriteAllowed resolve one policy word.
func osc52ReadAllowed(word string) bool  { r, _ := config.OSC52AccessFor(word); return r }
func osc52WriteAllowed(word string) bool { _, w := config.OSC52AccessFor(word); return w }
