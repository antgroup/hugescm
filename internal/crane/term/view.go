package term

// view.go implements the terminal view: a PTY backed by the vt
// Surface, painted straight onto the window painter per frame.
// Repaints ride only Surface wakeups; idle frames cost nothing.

import (
	"fmt"
	"log"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/keys"
	"github.com/antgroup/hugescm/internal/sprite"
	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
	"github.com/egoist/mygo/ui"
)

// View is the terminal shell widget. TermView stays its historical name
// for the package's own methods; callers outside use View.
type View = TermView

// Delegate fans a Surface's events to the host without re-entering it.
type Delegate struct {
	vt.DefaultSurfaceDelegate
	TV *TermView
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
		d.TV.applyCwd(a)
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
	case vt.UnknownSequenceAction:
		debugLog("term unknown seq: kind=%d name=%q", a.Kind, a.Name)
	}
}

// Look is the terminal's live appearance.
type Look struct {
	Shape      vt.CursorShape
	Blink      bool
	Theme      string
	FontPt     float32
	Family     string // empty means the platform mono stack
	LineHeight float64
	Ligatures  bool
	BoldColor  string // "" = Auto, "bright", or #rgb/#rrggbb
	LightOpt   bool
}

// Spawn is the PTY's construction spec.
type Spawn struct {
	Shell   string
	Args    []string
	Dir     string
	Env     []string
	Version string // the app version reported to the shell's programs
	// Restore replays a saved display before the shell starts; nil is a
	// fresh terminal.
	Restore *History
}

// Chrome is the slice of the app's theme the terminal canvas borrows:
// accent edges, the card corner and the hairline width. The app pushes it
// through SetChrome each frame it has fresh tokens.
type Chrome struct {
	Accent, AccentBorder, HairlineStrong ui.Color
	BlockRadius, HairlineW               float32
}

// TermView owns one terminal: a VT surface and a PTY to the shell.
type TermView struct {
	eng         *vt.Engine
	Surf        *vt.Surface
	Theme       terminalTheme // this shell's theme, fixed at open
	Restart     func()        // the host's restart callback, set by ensureTermView (the exited menu's item)
	focusLogged bool
	Self        ui.Handle // the canvas's own handle for focus checks
	// Terminal search state lives per shell and dies with Close.
	searchOpen     bool           // the bar is up
	SearchEdit     string         // the TextInput binding
	SearchMatches  []vt.GridMatch // SearchGridStamped over the whole grid
	SearchEpoch    uint64         // the epoch the table was stamped at
	searchHealAt   time.Time      // the last heal's stamp
	SearchIdx      int            // the active match, -1 before navigation
	searchTimer    *time.Timer    // the 150ms debounce for live typing
	LastSeenEdit   string         // the binding text the debounce last saw
	searchFocusNow bool           // one-shot: the search input wants the keyboard
	canvasFocusNow bool           // one-shot: closing the bar returns the keyboard here
	// The cursor cell the last draw painted, fed to TextCaret next frame.
	curCol, curLine int
	curW, curH      float32 // the cursor cell's dip size (cellDipW/H at write time)
	curSeen         bool
	RS              *vt.RenderState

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

	// OSC 17/19 selection overrides, guarded by oscSelMu.
	oscSelMu sync.Mutex
	oscSelBG *ui.Color
	OscSelFG *ui.Color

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
	ready  bool
	// HistRev counts the display's output bursts, so the host saves the
	// history only when it moved.
	HistRev atomic.Uint64

	// The cursor shape is fixed at surface construction; blink is live.
	// cursorBlink and CursorShape are the configured look. The shape is
	// applied live on a settings change, but a program's own DECSCUSR/OSC 50
	// still wins until the next change.
	cursorBlink bool
	CursorShape vt.CursorShape
	FontPt      float32  // the shell font's point size
	FontFamily  string   // "" = the platform mono stack
	LineHeight  float64  // the line-height multiplier
	Ligatures   bool     // the programming-ligature feature string
	BoldColor   string   // empty means auto; "bright" or a fixed hex
	BoldHex     ui.Color // the parsed fixed ink
	BoldHexOK   bool
	spawn       Spawn
	// blinkOn/blinkSet remember the last painted blink phase.
	blinkOn  bool
	blinkSet bool

	// Cell metrics in device pixels and their DIP sizes.
	CellW, CellH, Ascent float32
	CellDipW, CellDipH   float32
	FontPx               ui.Font
	LastScale            float32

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

// NewTermView spawns the user's shell and drives it through a VT surface.
func NewTermView(spawn Spawn, look Look, scrollback int, clipboard func() string, setClipboard func(string)) *TermView {
	// The theme is an instance copy; shells never share color state.
	tv := &TermView{runs: map[int]rowRuns{},
		Clipboard: clipboard, SetClipboard: setClipboard,
		cursorBlink: look.Blink, CursorShape: look.Shape,
		FontPt: look.FontPt, FontFamily: look.Family, LineHeight: look.LineHeight,
		Ligatures: look.Ligatures, BoldColor: look.BoldColor, spawn: spawn}
	tv.BoldHex, tv.BoldHexOK = ParseBoldHex(look.BoldColor)
	tv.Theme = ThemeByName(look.Theme)
	tv.Theme.ApplyLightOpt(look.LightOpt)
	tv.writeCh = make(chan []byte, 256)
	tv.done = make(chan struct{})
	desc := vt.DefaultSurfaceDesc
	desc.WorkingDir = spawn.Dir
	desc.Scrollback = scrollback
	desc.CursorShape = look.Shape
	tv.eng = vt.NewEngine(&Delegate{TV: tv})
	surf, err := tv.eng.CreateSurface(&desc)
	if err != nil {
		log.Printf("terminal: create surface: %v", err)
		tv.Exited.Store(true)
		return tv
	}
	tv.Surf = surf
	tv.RS = surf.NewRenderState()
	// OSC 52 load queries answer from the system clipboard, so a program
	// asking for it at startup gets the real text (never an empty answer).
	tv.Surf.SetClipboardLoader(func(vt.ClipboardKind) string {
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
		tv.Exited.Store(true)
	}
	return tv
}

// Close shuts the shell down exactly once.
func (tv *TermView) Close() {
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

// hyperlinkAt resolves the OSC 8 URI under a viewport cell.
func (tv *TermView) hyperlinkAt(line, col int) string {
	if tv.Surf == nil || line < 0 || col < 0 {
		return ""
	}
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	if line >= tv.RS.Lines() || col >= tv.RS.Columns() {
		return ""
	}
	cell := tv.RS.Row(line)[col]
	if cell.Extra == nil || cell.Extra.Hyperlink == nil {
		return ""
	}
	return cell.Extra.Hyperlink.URI()
}

// HookAskClipboard is the tests' synchronous ask seam.
var HookAskClipboard func(write bool, name string) bool

// AskClipboard posts the kitty clipboard ask as one dialog per request.
func (tv *TermView) AskClipboard(write bool, name string, decide func(bool)) {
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

// ptyWrite queues bytes to the shell through a writer goroutine.
func (tv *TermView) ptyWrite(p []byte) {
	if HookPtyWrite != nil {
		HookPtyWrite(p)
	}
	select {
	case <-tv.done:
		return
	default:
	}
	select {
	case <-tv.done:
	case tv.writeCh <- p:
	default: // the shell stopped draining: drop this chunk
	}
}

// writerLoop drains the write queue to the shell, preserving order.
func (tv *TermView) writerLoop() {
	for {
		select {
		case <-tv.done:
			return
		case b := <-tv.writeCh:
			tv.Pty.Write(b)
		}
	}
}

// onShellExit notices the child process going away.
func (tv *TermView) onShellExit() {
	tv.RunsMu.Lock()
	if tv.searchTimer != nil {
		tv.searchTimer.Stop()
		tv.searchTimer = nil
	}
	tv.RunsMu.Unlock()
	tv.Exited.Store(true)
	tv.wakeup()
}

func (tv *TermView) wakeup() {
	if f := tv.invalidate.Load(); f != nil {
		(*f)()
	}
}

// openPTY starts the shell and a reader goroutine feeding the emulator.
func (tv *TermView) openPTY() error {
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
		dir = restoreDir(dir, h.Cwd)
	}
	env := Env(os.Environ(), tv.spawn.Version, tv.spawn.Env)
	cmd := exec.Command(shell, args...)
	cmd.Dir, cmd.Env = dir, env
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
		"TERM_PROGRAM=crane",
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
func (tv *TermView) ioLoop() {
	buf := make([]byte, 64*1024)
	for {
		n, err := tv.Pty.Read(buf)
		if n > 0 {
			tv.Surf.Inject(buf[:n])
			tv.HistRev.Add(1)
		}
		if err != nil {
			tv.onShellExit()
			return
		}
	}
}

// resizeWithPixels keeps the emulator and PTY at the current cell counts.
func (tv *TermView) resizeWithPixels(cols, rows, pw, ph int) {
	cols, rows = max(cols, 2), max(rows, 2)
	tv.Surf.Resize(uint16(cols), uint16(rows), uint16(max(pw, 8)), uint16(max(ph, 16)))
	tv.Pty.Resize(uint16(cols), uint16(rows))
}

// sendKey encodes a key press through the VT.
func (tv *TermView) sendKey(ev vt.KeyEvent) {
	tv.Surf.Key(&ev)
}

// SendText feeds committed text (typing, IME) through unchanged.
func (tv *TermView) SendText(text string) {
	debugLog("term pty write: %d bytes", len(text))
	if text == "" {
		return
	}
	tv.Surf.Write([]byte(text))
}

// PasteText writes clipboard contents through the paste sanitizer.
func (tv *TermView) PasteText(text string) {
	if text == "" || tv.Surf == nil || tv.writeClosed() {
		return
	}
	go tv.Surf.Paste(text)
}

// writeClosed reports whether Close has dropped the done channel.
func (tv *TermView) writeClosed() bool {
	select {
	case <-tv.done:
		return true
	default:
		return false
	}
}

// ---- view ----

// rowRuns is one snapshot row's paint bundle; the row slice is its
// identity.
type rowRuns struct {
	row  []grid.RenderCell
	runs []Run
	// decor: some cell claims a decoration, enabling the decor pass.
	decor bool
	// sprite: some cell is a proc sprite, enabling the sprite pass.
	sprite bool
}

// Run is one styled span of a row, in cells [c0, c1).
type Run struct {
	C0, C1 int
	FG, BG ui.Color
	Text   string
	HL     bool // the span carries an OSC 8 hyperlink
	Bold   bool // the span's cells carry SGR bold
	Italic bool // the span's cells carry SGR italic
	// Cols maps rune index to column offset; glyphs is the snapped copy.
	Cols   []int16
	Glyphs []ui.Glyph
	NRune  int
}

// shapeCache keeps text runs' glyphs across frames.
var (
	shapeCache    sync.Map     // shapeKey → []ui.Glyph
	shapeCacheLen atomic.Int64 // the cache bound's counter (no O(n) walks)
)

type shapeKey struct {
	text     string
	size     float32
	family   string
	features string
	weight   int
	italic   bool
}

func ShapeText(s string, f ui.Font) []ui.Glyph {
	if s == "" {
		return nil
	}
	k := shapeKey{text: s, size: f.Size, family: f.Family, features: f.Features, weight: f.Weight, italic: f.Italic}
	if g, ok := shapeCache.Load(k); ok {
		return g.([]ui.Glyph)
	}
	g := ui.Shape(s, f)
	if shapeCacheLen.Load() > 16384 {
		shapeCache = sync.Map{} // cheap bound; a frame rebuilds what it shows
		shapeCacheLen.Store(0)
	}
	shapeCache.Store(k, g)
	shapeCacheLen.Add(1)
	return g
}

// asciiOnly reports whether every byte is one ASCII rune.
func asciiOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// SnapGlyphs pins a run's shaped glyphs onto the grid's columns; a
// multi-cell cluster centers over its span.
func SnapGlyphs(text string, shaped []ui.Glyph, cols []int16, c0, c1 int, cellDipW float32) []ui.Glyph {
	if len(shaped) == 0 || asciiOnly(text) {
		return shaped
	}
	out := append([]ui.Glyph(nil), shaped...)
	nrunes := utf8.RuneCountInString(text)
	delta := float32(0)
	for i := 0; i < len(out); {
		c := out[i].Cluster
		j := i + 1
		for j < len(out) && out[j].Cluster == c {
			j++ // the cluster's tail glyphs
		}
		if c >= 0 {
			col := c0 + runeCol(cols, c)
			var span int
			if c+1 < nrunes {
				span = (c0 + runeCol(cols, c+1)) - col
			} else {
				span = (c1 - c0) - runeCol(cols, c) // the run-final cluster
			}
			base := float32(col-c0) * cellDipW
			if span >= 2 {
				// A wide cluster centers over its span; overflow paints neighbors.
				base += (float32(span)*cellDipW - out[i].Advance) / 2
			}
			delta = base - out[i].X
		}
		// A cluster < 0 (the engine hides the mark's own glyph) rides
		// the base it belongs to: the same delta.
		if delta != 0 {
			for k := i; k < j; k++ {
				out[k].X += delta
			}
		}
		i = j
	}
	return out
}

// runeCol is the column offset of rune index r.
func runeCol(cols []int16, r int) int {
	if cols == nil {
		return r
	}
	return int(cols[r])
}

// paintScrollbar draws the scrollback scrollbar on the pane's right edge.
func (tv *TermView) paintScrollbar(p *ui.Painter, r ui.Rect) {
	hist := tv.RS.HistorySize()
	if hist <= 0 || tv.CellDipH <= 0 {
		return
	}
	off, screen := tv.Surf.ViewportStripe()
	total := hist + screen
	w := max(4*tv.LastScale, 3)
	track := ui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}
	p.Fill(track, ui.RGBA(0xff, 0xff, 0xff, 0.05), 0)
	thumbH := max(float32(screen)/float32(total)*track.H, 2*tv.LastScale)
	scrollMax := float32(hist)
	thumbY := track.Y + (scrollMax-float32(off))/scrollMax*(track.H-thumbH)
	thumb := ui.Rect{X: track.X, Y: thumbY, W: track.W, H: thumbH}
	p.Fill(thumb, ui.RGBA(0xff, 0xff, 0xff, 0.16), 0)
}

// ScrollbarHit reports whether a pointer rides the scrollbar band.
func (tv *TermView) ScrollbarHit(x, y float32) bool {
	if tv.RS == nil || tv.RS.HistorySize() <= 0 {
		return false
	}
	r := tv.LastRect
	w := max(4*tv.LastScale, 3)
	// Pointer events arrive in element coordinates; the band uses r's own
	// size.
	return x >= r.W-w && x <= r.W && y >= 0 && y <= r.H
}

// scrollbarDrag maps a pointer y to a display offset.
func (tv *TermView) scrollbarDrag(y float32) {
	hist := tv.RS.HistorySize()
	if hist <= 0 {
		return
	}
	_, screen := tv.Surf.ViewportStripe()
	total := hist + screen
	r := tv.LastRect
	thumbH := max(float32(screen)/float32(total)*r.H, 2*tv.LastScale)
	travel := max(r.H-thumbH, 1)
	scrollMax := float32(hist)
	frac := (y - thumbH/2) / travel
	want := min(max(int(scrollMax-frac*scrollMax), 0), hist)
	if want != tv.sbOff {
		tv.Surf.Scroll(want - tv.sbOff)
		tv.sbOff = want
	}
}

// sameRow is the row-slice identity check.
func sameRow(a, b []grid.RenderCell) bool {
	return len(a) == len(b) && (&a[0] == &b[0])
}

// View fills with the terminal and takes its input.
// SetChrome pushes the app theme bits the canvas borrows. Call it before
// View whenever the window's tokens change (a repaint phase is enough).
func (tv *TermView) SetChrome(ch Chrome) { tv.chrome = ch }

func (tv *TermView) View(c *ui.Context) ui.Element {
	fn := func() { c.Invalidate() }
	tv.invalidate.Store(&fn)
	tv.Dark = c.Theme().Dark
	if tv.Surf == nil || tv.Exited.Load() {
		return ui.Box(c)
	}
	// The macOS keyboard contract: only committed text reaches the pty.
	// The OSC 8 open queued by the click is handed over on this frame.
	tv.RunsMu.Lock()
	pending := tv.PendingLink
	tv.PendingLink = ""
	tv.RunsMu.Unlock()
	if pending != "" {
		c.OpenURL(pending)
	}
	// The canvas fills the card to its edges; bottom corners follow the
	// card's arc while the top stays square against the head hairline.
	canvasR := tv.chrome.BlockRadius - tv.chrome.HairlineW
	e := ui.Box(c).Direction(ui.LeftToRight).Focusable().FocusRing(false).Clip().
		Radius(0, 0, canvasR, canvasR).
		Label("Terminal").
		Background(tv.Theme.BG).
		HandleInput(tv.Input).
		Bind(&tv.Self).
		TextCaret(tv.caretRect()).InputMethod(true).
		PopoverMenu(tv.contextMenu).
		Draw(tv.draw)
	// The clipboard chords are element shortcuts, not only key handlers:
	// the Edit menu learns from them whether its items act, and a menu
	// command that arrives while the window's focus is uncertain runs
	// through the shortcut instead of falling on the floor.
	copyMods := ui.Ctrl | ui.Shift
	if runtime.GOOS == "darwin" {
		copyMods = ui.Cmd
	}
	e.OnShortcut(copyMods, ui.KeyC, func() { tv.copy() })
	e.OnShortcut(copyMods, ui.KeyV, func() { tv.paste() })
	e.OnShortcut(copyMods, ui.KeyA, func() {
		if tv.Surf != nil {
			tv.Surf.SelectionAll()
		}
	})
	if runtime.GOOS != "darwin" {
		e.OnShortcut(ui.Ctrl, ui.KeyInsert, func() { tv.copy() })
		e.OnShortcut(ui.Shift, ui.KeyInsert, func() { tv.paste() })
	}
	if runtime.GOOS == "windows" {
		// Windows Terminal pastes on plain Ctrl+V. Ctrl+C stays the
		// shell's interrupt unless a selection turns it into copy; that
		// condition cannot be a shortcut, so keyDown holds it.
		e.OnShortcut(ui.Ctrl, ui.KeyV, func() { tv.paste() })
	}
	// Closing the search bar unmounts its input, so the canvas must claim
	// the keyboard back explicitly or every keystroke would be dropped.
	if tv.takeCanvasFocus() {
		e.Focus()
	}
	// A focus change arms the DEC 1004 report and rides ptyWrite.
	if f := e.Focused(); f != tv.focused {
		tv.focused = f
		if tv.Surf != nil {
			if seq := tv.Surf.FocusReport(f); len(seq) > 0 {
				tv.ptyWrite(seq)
			}
		}
	}
	// The drop lane: a hover ring in the draw pass, drops via handleDrop.
	over := e.FileDragOver()
	if over != tv.dndHovered {
		tv.dndHovered = over
		if !over {
			tv.oscMu.Lock()
			registered := tv.dndRegistered
			tv.oscMu.Unlock()
			if registered {
				tv.Surf.DndLeave()
			}
		} else {
			tv.Surf.DndDragMove(0, 0, 1 /* copy */, []string{"text/uri-list", "text/plain"})
			tv.scheduleRepaint()
		}
	}
	if files := e.DroppedFiles(); len(files) > 0 {
		tv.handleDrop(files)
	}
	// The BEL flash and focus share one border slot.
	if tv.BellActive() {
		e.BorderWidth(tv.chrome.HairlineW).BorderColor(tv.chrome.AccentBorder)
	} else if tv.focused {
		e.BorderWidth(tv.chrome.HairlineW).BorderColor(tv.chrome.HairlineStrong)
	}
	if f := e.Focused(); f != tv.focusLogged {
		tv.focusLogged = f
		debugLog("term canvas focus -> %v", f)
	}
	if tv.SearchOpenNow() && tv.SearchEdit != tv.LastSeenEdit {
		tv.LastSeenEdit = tv.SearchEdit
		tv.searchSchedule()
	}
	return e
}

// measureOnce derives the monospace cell size at the window's scale.
// caretRect anchors platform text input to the cursor cell.
func (tv *TermView) caretRect() ui.Rect {
	if !tv.curSeen {
		return ui.Rect{}
	}
	return ui.Rect{X: float32(tv.curCol) * tv.curW,
		Y: float32(tv.curLine) * tv.curH,
		W: tv.curW, H: tv.curH}
}

func (tv *TermView) MeasureOnce(scale float32) {
	if tv.CellDipH != 0 && tv.LastScale == scale {
		return
	}
	tv.LastScale = scale
	tv.FontPx = ui.Font{Family: tv.fontFace(), Size: tv.FontPt, Features: tv.fontFeatures()}
	m := tv.FontPx.Metrics()
	natural := m.Ascent + m.Descent + max(m.LineGap, 2)
	// The line-height multiplier grows the cell below the baseline.
	if tv.LineHeight > 1 {
		natural += natural * float32(tv.LineHeight-1)
	}
	dipH := natural
	dipW := float32(8)
	if g := ui.Shape("M", tv.FontPx); len(g) > 0 {
		dipW = max(g[0].Advance, 1)
	}
	tv.CellW = float32(max(int(math.Round(float64(dipW*scale))), 1))
	tv.CellH = float32(max(int(math.Round(float64(dipH*scale))), 1))
	tv.Ascent = m.Ascent + max(m.LineGap, 2)/2
	tv.CellDipW = tv.CellW / scale
	tv.CellDipH = tv.CellH / scale
	tv.resetRuns() // the cell geometry changed: every row re-folds
}

// ParseBoldHex parses a fixed bold ink; false for auto or invalid.
func ParseBoldHex(word string) (ui.Color, bool) {
	w := strings.ToLower(strings.TrimSpace(word))
	if !config.IsHexColor(w) {
		return ui.Color{}, false
	}
	if len(w) == 4 {
		w = string([]byte{'#', w[1], w[1], w[2], w[2], w[3], w[3]})
	}
	n, err := strconv.ParseUint(w[1:], 16, 32)
	if err != nil {
		return ui.Color{}, false
	}
	return ui.RGB(uint8(n>>16), uint8(n>>8), uint8(n)), true
}

// fontFace answers the configured family, or the mono stack.
func (tv *TermView) fontFace() string {
	if tv.FontFamily != "" {
		return tv.FontFamily
	}
	return "monospace"
}

// fontFeatures answers the ligature feature string.
func (tv *TermView) fontFeatures() string {
	if tv.Ligatures {
		return "liga,calt"
	}
	return ""
}

// FontFor is the run's shaped face with bold and italic applied.
func (tv *TermView) FontFor(run Run) ui.Font {
	f := tv.FontPx
	if run.Bold {
		f.Weight = 700
	}
	if run.Italic {
		f.Italic = true
	}
	return f
}

// draw paints the snapshot straight onto the window painter in DIPs.
func (tv *TermView) draw(p *ui.Painter, r ui.Rect) {
	rs := tv.RS
	rs.Update()
	tv.LastRect = r

	scale := p.Scale()
	tv.MeasureOnce(scale)

	// The grid fills the box: whole cells that fit, per axis.
	cols := max(int(r.W/tv.CellDipW), 2)
	rows := max(int(r.H/tv.CellDipH), 2)
	if cols != rs.Columns() || rows != rs.Lines() {
		debugLog("term resize: %dx%d -> %dx%d hist=%d off=%d",
			rs.Columns(), rs.Lines(), cols, rows, tv.Surf.HistorySize(), rs.DisplayOffset())
		tv.resizeWithPixels(cols, rows, cols*int(tv.CellW), rows*int(tv.CellH))
		tv.resetRuns()
		rs.ResetDirty()
		tv.scheduleRepaint()
	}
	// The graphics ledger needs cell and viewport geometry in logical px.
	tv.Surf.SetCellSize(float64(tv.CellDipW), float64(tv.CellDipH),
		float64(cols)*float64(tv.CellDipW), float64(rows)*float64(tv.CellDipH),
		float64(scale))
	p.Fill(r, tv.Theme.BG, 0)

	lines := min(rs.Lines(), rows)
	// Inline images ride the overlay tiers; anchor rows are raw composite
	// rows and overlayRects applies the viewport offset itself.
	off, _ := tv.Surf.ViewportStripe()
	overlays := OverlayRects(rs.Overlays(), off, lines, r, tv.CellDipW, tv.CellDipH)
	// Kitty U=1 virtual placements resolve per frame into image slices.
	if vPlaces, vImages := rs.VirtualPlacements(), rs.VirtualImages(); len(vPlaces) > 0 && len(vImages) > 0 {
		overlays = append(overlays, KittyVirtualDraws(vPlaces, vImages, rs.Cell, lines, cols, r, tv.CellDipW, tv.CellDipH)...)
		SortOverlays(overlays)
	}
	if debugLogWanted() && len(rs.Overlays()) > 0 {
		debugLog("draw overlay feed: n=%d off=%v lines=%d r=%v cell=%v/%v rows=%d", len(rs.Overlays()), off, lines, r, tv.CellDipW, tv.CellDipH, rows)
	}
	if len(overlays) > 0 {
		DrawOverlayTier(p, overlays, graphics.ImageLayerBelowBackground, -1, r, tv.CellDipH)
	}
	for line := range lines {
		row := rs.Row(line)
		bundle := tv.runs[line]
		if bundle.row == nil || !sameRow(bundle.row, row) || rs.RowDirty(line) {
			bundle.row = row
			bundle.runs, bundle.decor, bundle.sprite = BuildRuns(tv, row, rs)
			tv.runs[line] = bundle
		}
		runs := bundle.runs
		y := r.Y + float32(line)*tv.CellDipH
		for _, run := range runs {
			if run.C1 > cols {
				run.C1 = cols
			}
			if run.C1 <= run.C0 {
				continue
			}
			if run.BG != tv.Theme.BG {
				p.Fill(ui.Rect{X: r.X + float32(run.C0)*tv.CellDipW, Y: y,
					W: float32(run.C1-run.C0) * tv.CellDipW, H: tv.CellDipH}, run.BG, 0)
			}
		}
		DrawOverlayTier(p, overlays, graphics.ImageLayerBelowText, line, r, tv.CellDipH)
		// SGR decorations paint between the below-text images and the glyph ink.
		if bundle.decor {
			tv.drawDecorations(p, row, y, r, cols, rs)
		}
		// Proc sprites paint in the glyph band, after decorations.
		if bundle.sprite {
			tv.drawProcSprites(p, row, y, r, cols, rs)
		}
		// OSC 66 text blocks paint over the row backgrounds, under the washes.
		tv.drawTextBlocks(p, row, y, r, rs)
		for i, run := range runs {
			if run.C1 > cols {
				run.C1 = cols
			}
			if run.C1 <= run.C0 {
				continue
			}
			if run.Text == "" {
				continue
			}
			// Glyphs are snapped once per dirty row; the cache holds the copy.
			gs := run.Glyphs
			if gs == nil {
				gs = SnapGlyphs(run.Text, ShapeText(run.Text, tv.FontFor(run)),
					run.Cols, run.C0, run.C1, tv.CellDipW)
				runs[i].Glyphs = gs
			}
			p.Glyphs(gs, r.X+float32(run.C0)*tv.CellDipW, y+tv.Ascent, run.FG)
		}
		// The OSC 8 underline: one accent hairline per hyperlink run.
		for _, run := range runs {
			if !run.HL || run.C1 <= run.C0 {
				continue
			}
			p.Fill(ui.Rect{X: r.X + float32(run.C0)*tv.CellDipW,
				Y: y + tv.CellDipH - linkHairline(tv),
				W: float32(min(run.C1, cols)-run.C0) * tv.CellDipW,
				H: linkHairline(tv)}, tv.chrome.Accent, 0)
		}
		// The plain-text hover face: a solid strip in the cells' own ink.
		if tv.HoverLine == line && tv.HoverC1 > tv.HoverC0 {
			c0, c1 := max(tv.HoverC0, 0), min(tv.HoverC1, cols)
			fg := tv.Theme.FG
			if c0 < len(row) {
				fg = tv.ResolveCellFg(row[c0], rs)
			}
			p.Fill(ui.Rect{X: r.X + float32(c0)*tv.CellDipW,
				Y: y + tv.CellDipH - linkHairline(tv),
				W: float32(c1-c0) * tv.CellDipW,
				H: linkHairline(tv)}, fg, 0)
		}
	}
	rs.ResetDirty()

	// Selection, matches and the cursor wash paint over the grid.
	tv.paintCursor(p, rs, lines, r)
	tv.paintSelection(p, rs, lines, r)
	tv.paintSearchMatches(p, rs, lines, r)

	// The above-text overlay tier is one whole-viewport pass after the cursor.
	DrawOverlayTier(p, overlays, graphics.ImageLayerAboveText, -1, r, tv.CellDipH)
	tv.paintScrollbar(p, r)
	// The drag-over ring uses geometry-free fills so the canvas never
	// resizes.
	if tv.dndHovered {
		edge := float32(2)
		a := tv.chrome.AccentBorder
		box := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
		p.Fill(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: edge}, a, 0)
		p.Fill(ui.Rect{X: box.X, Y: box.Y + box.H - edge, W: box.W, H: edge}, a, 0)
		p.Fill(ui.Rect{X: box.X, Y: box.Y, W: edge, H: box.H}, a, 0)
		p.Fill(ui.Rect{X: box.X + box.W - edge, Y: box.Y, W: edge, H: box.H}, a, 0)
	}
}

// paintSearchMatches overlays the search hits, the active one edged.
func (tv *TermView) paintSearchMatches(p *ui.Painter, rs *vt.RenderState, lines int, r ui.Rect) {
	tv.healSearch()
	tv.RunsMu.Lock()
	open := tv.searchOpen
	matches := append([]vt.GridMatch(nil), tv.SearchMatches...)
	idx := tv.SearchIdx
	tv.RunsMu.Unlock()
	if !open || len(matches) == 0 {
		return
	}
	// The stripe is grid-authoritative; the RenderState mirrors it 1:1.
	off, _ := tv.Surf.ViewportStripe()
	cw, chh := tv.CellDipW, tv.CellDipH
	for i, m := range matches {
		v := int(m.Line) + off
		if v < 0 || v >= lines {
			continue
		}
		active := i == idx
		wash := termSearchFill
		if active {
			wash = termSearchActiveFill
		}
		p.Fill(ui.Rect{
			X: r.X + float32(m.StartCol)*cw,
			Y: r.Y + float32(v)*chh,
			W: float32(m.EndCol-m.StartCol+1) * cw,
			H: chh,
		}, wash, 0)
		if active {
			edge := termSearchActiveEdge
			h1 := max(2*tv.LastScale, 1)
			p.Fill(ui.Rect{X: r.X + float32(m.StartCol)*cw,
				Y: r.Y + float32(v)*chh, W: float32(m.EndCol-m.StartCol+1) * cw,
				H: h1}, edge, 0) // top + the three hairlines: bottom, left, right
			p.Fill(ui.Rect{X: r.X + float32(m.StartCol)*cw,
				Y: r.Y + float32(v+1)*chh - h1,
				W: float32(m.EndCol-m.StartCol+1) * cw, H: h1}, edge, 0)
			p.Fill(ui.Rect{X: r.X + float32(m.StartCol)*cw, Y: r.Y + float32(v)*chh,
				W: h1, H: chh}, edge, 0)
			p.Fill(ui.Rect{X: r.X + (float32(m.EndCol)+1)*cw - h1, Y: r.Y + float32(v)*chh,
				W: h1, H: chh}, edge, 0)
		}
	}
}

// scheduleRepaint asks for the following frame from the UI thread.
func (tv *TermView) scheduleRepaint() {
	if f := tv.invalidate.Load(); f != nil {
		(*f)()
	}
}

// resetRuns drops the per-row paint cache.
func (tv *TermView) resetRuns() {
	tv.RunsMu.Lock()
	tv.runs = map[int]rowRuns{}
	tv.RunsMu.Unlock()
}

// LiveApply carries settings changes to a running shell; cursor shape is
// excluded because the program owns it after birth.
func (tv *TermView) LiveApply(look Look) {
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

// SelPaint returns the drag's wash; a program-set OSC 17 takes precedence.
func (tv *TermView) SelPaint() ui.Color {
	tv.oscSelMu.Lock()
	defer tv.oscSelMu.Unlock()
	if tv.oscSelBG != nil {
		return *tv.oscSelBG
	}
	return tv.Theme.Sel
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

// SelSpanFor computes one row's selection span, snapped to glyph edges.
func SelSpanFor(rs *vt.RenderState, line, cols int, sel *vt.ViewportSelection) (lo, hi int) {
	if sel == nil || line < int(sel.StartLine) || line > int(sel.EndLine) {
		return -1, -1
	}
	lo, hi = 0, cols-1
	if line == int(sel.StartLine) {
		lo = int(sel.StartCol)
	}
	if line == int(sel.EndLine) {
		hi = int(sel.EndCol)
	}
	if sel.IsBlock {
		lo, hi = int(sel.StartCol), int(sel.EndCol)
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	if lo < 0 {
		lo = 0
	}
	if hi >= cols {
		hi = cols - 1
	}
	if lo < 0 || hi < lo {
		return -1, -1
	}
	if rs != nil {
		if rs.Cell(line, lo).IsSpacer() && lo > 0 {
			lo-- // include the glyph's left half
		}
		if rs.Cell(line, hi).IsWide() && hi < cols-1 {
			hi++ // include the glyph's right half
		}
	}
	return lo, hi
}

// SelRowRadii rounds only the silhouette's genuinely exposed corners.
func SelRowRadii(aboveLo, aboveHi, curLo, curHi, belowLo, belowHi int, rr float32) [4]float32 {
	var tl, tr, br, bl float32
	if aboveLo < 0 || aboveLo > curLo {
		tl = rr
	}
	if aboveLo < 0 || aboveHi < curHi {
		tr = rr
	}
	if belowLo < 0 || belowHi < curHi {
		br = rr
	}
	if belowLo < 0 || belowLo > curLo {
		bl = rr
	}
	return [4]float32{tl, tr, br, bl}
}

// paintSelection paints the drag highlight with rounded corners.
func (tv *TermView) paintSelection(p *ui.Painter, rs *vt.RenderState, lines int, r ui.Rect) {
	sel := rs.Selection()
	wash := tv.SelPaint()
	if sel == nil || wash.A == 0 {
		return
	}
	cw, ch := tv.CellDipW, tv.CellDipH
	scale := p.Scale()
	// The radius formula in device px, converted once.
	rad := ch * scale * 0.2
	if rad < 3 {
		rad = 3
	}
	if rad > 12 {
		rad = 12
	}
	if half := min(cw, ch) * scale * 0.5; rad > half {
		rad = half
	}
	rr := rad / scale
	cols := rs.Columns()
	for line := int(sel.StartLine); line <= int(sel.EndLine); line++ {
		if line < 0 || line >= lines {
			continue
		}
		curLo, curHi := SelSpanFor(rs, line, cols, sel)
		if curLo < 0 || curHi < curLo {
			continue
		}
		// The neighbors the corner rule sees.
		aboveLo, aboveHi := SelSpanFor(rs, line-1, cols, sel)
		belowLo, belowHi := SelSpanFor(rs, line+1, cols, sel)
		if sel.StartClipped && line == int(sel.StartLine) {
			aboveLo, aboveHi = 0, cols-1
		}
		if sel.EndClipped && line == int(sel.EndLine) {
			belowLo, belowHi = 0, cols-1
		}
		p.FillRadii(ui.Rect{X: r.X + float32(curLo)*cw, Y: r.Y + float32(line)*ch,
			W: float32(curHi-curLo+1) * cw, H: ch}, SelRowRadii(aboveLo, aboveHi, curLo, curHi, belowLo, belowHi, rr), wash)
	}
}

// paintCursor paints the cursor in the terminal's current shape and phase.
func (tv *TermView) paintCursor(p *ui.Painter, rs *vt.RenderState, lines int, r ui.Rect) {
	if !rs.CursorVisible() {
		return
	}
	// The RenderState's cursor shape is the live truth.
	shape := rs.CursorShape()
	on := true
	if tv.cursorBlink {
		now := p.Now()
		on = now.UnixMilli()%1060 < 530
		// Only flip frames request a repaint, scheduled at the flip's own time.
		if on != tv.blinkOn || !tv.blinkSet {
			tv.blinkOn, tv.blinkSet = on, true
			ms := now.UnixMilli() % 1060
			if on {
				p.After(time.Duration(1060-ms) * time.Millisecond) // the off flip
			} else {
				p.After(time.Duration(530-ms) * time.Millisecond) // the on flip
			}
		}
	}
	if !on {
		return
	}
	cl, cc := rs.Cursor()
	if cl < 0 || cc < 0 || cl >= lines || cc >= rs.Columns() {
		return
	}
	cw, ch := tv.CellDipW, tv.CellDipH
	// The caret cell, read next frame by TextCaret.
	tv.curCol, tv.curLine, tv.curW, tv.curH = cc, cl, cw, ch
	tv.curSeen = true
	x := r.X + float32(cc)*cw
	y := r.Y + float32(cl)*ch
	// OSC 12 precedes the theme's cursor, matching resolveColor's precedence.
	cur := PaletteSpecial(rs, tv.Theme.Cursor, grid.NamedCursor)
	if !tv.focused {
		cur = cur.Alpha(0.5) // dimmed: the keyboard is elsewhere
	}
	rw, rh := CursorRect(shape, cw, ch, tv.LastScale)
	switch shape {
	case vt.CursorShapeBeam:
		p.Fill(ui.Rect{X: x, Y: y, W: rw, H: rh}, cur, 0)
	case vt.CursorShapeUnderline:
		p.Fill(ui.Rect{X: x, Y: y + ch - rh, W: rw, H: rh}, cur, 0)
	default:
		p.Fill(ui.Rect{X: x, Y: y, W: rw, H: rh}, cur, 0)
	}
}

// CursorRect computes the cursor's DIP rect for a cell.
func CursorRect(shape vt.CursorShape, cw, ch, scale float32) (w, h float32) {
	bar := max(float32(1), cw*0.12)
	line := max(float32(1), ch*0.12)
	switch shape {
	case vt.CursorShapeBeam:
		return bar, ch
	case vt.CursorShapeUnderline:
		return cw, line
	}
	return cw, ch
}

// BuildRuns folds a row into styled spans and flags decorations and
// sprites.
func BuildRuns(tv *TermView, row []grid.RenderCell, rs *vt.RenderState) ([]Run, bool, bool) {
	var runs []Run
	var cur *Run
	decor := false
	proc := false
	for col, cell := range row {
		if cell.Flags&(grid.AllUnderlinesMask()|grid.FlagStrikeout) != 0 {
			decor = true
		}
		if cell.IsSpacer() {
			// A wide char's spacer folds into the run's span.
			if cur != nil && cur.C1 == col {
				cur.C1 = col + 1
			}
			continue
		}
		ch := cell.C
		if ch == kittyPlaceholder {
			// A kitty U=1 marker cell carries no ink; only its bg span counts.
			if cur != nil && cur.C1 == col {
				cur.C1 = col + 1
			}
			continue
		}
		if _, _, ok := sprite.Family(ch); ok {
			// A proc sprite paints in the sprite pass, so its rune is never shaped.
			proc = true
			bg := tv.ResolveColor(cell.BG, false, rs)
			hl := cell.HasHyperlink()
			if cur != nil && cur.C1 == col && cur.BG == bg && cur.HL == hl {
				cur.C1 = col + 1
			} else {
				// The blank carrier keeps nrune and columns aligned for later folds.
				runs = append(runs, Run{C0: col, C1: col + 1,
					FG: tv.ResolveCellFg(cell, rs), BG: bg,
					Text: " ", HL: hl, NRune: 1})
				cur = &runs[len(runs)-1]
			}
			continue
		}
		if cell.Block.Role == grid.BlockLead && cell.Extra != nil &&
			cell.Extra.TextBlock.Scale != 0 {
			// An OSC 66 lead paints in the block pass, never shaped here.
			bg := tv.ResolveColor(cell.BG, false, rs)
			hl := cell.HasHyperlink()
			if cur != nil && cur.C1 == col && cur.BG == bg && cur.HL == hl {
				cur.C1 = col + 1
			} else {
				runs = append(runs, Run{C0: col, C1: col + 1,
					FG: tv.ResolveCellFg(cell, rs), BG: bg,
					Text: " ", HL: hl, NRune: 1})
				cur = &runs[len(runs)-1]
			}
			continue
		}
		if ch == 0 {
			ch = ' '
		}
		fg := tv.ResolveCellFg(cell, rs)
		bg := tv.ResolveColor(cell.BG, false, rs)
		hl := cell.HasHyperlink()
		bold := cell.Flags&grid.FlagBold != 0
		italic := cell.Flags&grid.FlagItalic != 0
		if cur != nil && cur.FG == fg && cur.BG == bg && cur.HL == hl &&
			cur.Bold == bold && cur.Italic == italic && cur.C1 == col {
			// A folded wide cell switches the run to real column offsets.
			if cur.Cols == nil && col-cur.C0 != cur.NRune {
				cur.Cols = make([]int16, cur.NRune)
				for i := range cur.Cols {
					cur.Cols[i] = int16(i)
				}
			}
			if cur.Cols != nil {
				cur.Cols = append(cur.Cols, int16(col-cur.C0))
			}
			cur.Text += string(ch)
			cur.C1 = col + 1
			cur.NRune++
			continue
		}
		runs = append(runs, Run{C0: col, C1: col + 1, FG: fg, BG: bg, Text: string(ch), HL: hl,
			Bold: bold, Italic: italic, NRune: 1})
		cur = &runs[len(runs)-1]
	}
	return runs, decor, proc
}

// textBlockFrac reads the n/d fractional size share of an OSC 66 block.
func textBlockFrac(tb grid.TextBlock) float32 {
	if tb.Numerator == 0 || tb.Denominator <= tb.Numerator {
		return 0
	}
	return float32(tb.Numerator) / float32(tb.Denominator)
}

// textBlockCells is a block's footprint in cells.
func textBlockCells(tv *TermView, tb grid.TextBlock, leadCol int) (w, h int) {
	s := max(int(tb.Scale), 1)
	if int(tb.Width) > 0 {
		w = int(tb.Width) * s
	} else {
		w = displaywidth.String(tb.Text) * s
	}
	if w < 1 {
		w = s
	}
	h = s
	// Fail closed past the pane: the block clips at the drawing's field.
	if leadCol+w > int(tv.LastRect.W/tv.CellDipW)+1 {
		w = int(tv.LastRect.W/tv.CellDipW) - leadCol
	}
	return w, h
}

// drawTextBlocks paints one row's OSC 66 blocks at their scaled faces.
func (tv *TermView) drawTextBlocks(p *ui.Painter, row []grid.RenderCell, y float32, r ui.Rect, rs *vt.RenderState) {
	for col, cell := range row {
		if cell.Block.Role != grid.BlockLead || cell.Extra == nil ||
			cell.Extra.TextBlock.Scale == 0 {
			continue
		}
		tb := cell.Extra.TextBlock
		w, h := textBlockCells(tv, tb, col)
		if w <= 0 || h <= 0 {
			continue
		}
		frac := textBlockFrac(tb)
		font := tv.FontPx
		font.Size = tv.FontPt * (float32(tb.Scale) + frac)
		gs := ShapeText(tb.Text, font)
		if len(gs) == 0 {
			continue
		}
		fm := font.Metrics()
		ascent := fm.Ascent + max(fm.LineGap, 2)/2
		textW := float32(0)
		for _, g := range gs {
			textW += g.Advance
		}
		bandW := float32(w) * tv.CellDipW
		bandH := float32(h) * tv.CellDipH
		x := r.X + float32(col)*tv.CellDipW
		switch tb.HAlign {
		case 1: // right
			x += bandW - textW
		case 2: // center
			x += (bandW - textW) / 2
		}
		bandTop := y
		baseline := bandTop + ascent
		if frac > 0 {
			textH := fm.Ascent + fm.Descent
			switch tb.VAlign {
			case 1: // bottom
				bandTop = y + bandH - textH
			case 2: // center
				bandTop = y + (bandH-textH)/2
			}
			baseline = bandTop + ascent
		}
		p.Glyphs(gs, x, baseline, tv.ResolveCellFg(cell, rs))
	}
}

// ResolveCellFg resolves a cell's foreground exactly as buildRuns does.
func (tv *TermView) ResolveCellFg(cell grid.RenderCell, rs *vt.RenderState) ui.Color {
	c := cell.FG
	if cell.Flags&grid.FlagBold != 0 {
		switch {
		case tv.BoldColor == "bright" && c.Kind == grid.ColorNamed && c.Named < 8:
			// Legacy bold-is-bright steps a named 0-7 slot to its 8-15 sibling.
			c.Named += 8
		case tv.BoldHexOK && c.IsDefault():
			// A fixed bold ink wins as picked, with no contrast pass.
			return tv.BoldHex
		}
	}
	fg := tv.ResolveColor(c, true, rs)
	if tv.Theme.TrueOptActive() && c.Kind == grid.ColorSpec {
		bg := tv.ResolveColor(cell.BG, false, rs)
		if nudged, ok := tv.Theme.AdaptTruecolorFg(fg, bg, cell.BG.Kind != grid.ColorDefault); ok {
			fg = nudged
		}
	}
	return fg
}

// GridText flattens this view's viewport rows, one per line.
func (tv *TermView) GridText() string {
	if tv.RS == nil {
		return ""
	}
	tv.RS.Update()
	var sb strings.Builder
	for l := 0; l < tv.RS.Lines(); l++ {
		for _, cell := range tv.RS.Row(l) {
			if cell.IsSpacer() {
				continue
			}
			if cell.C == 0 {
				sb.WriteByte(' ')
			} else {
				sb.WriteRune(cell.C)
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// ---- input ----

// Input takes the keyboard as it comes, the way a terminal must.
func (tv *TermView) Input(ev ui.InputEvent) bool {
	if tv.Surf == nil || tv.Exited.Load() {
		return false
	}
	switch ev.Kind {
	case ui.InputKeyDown:
		debugLog("term key Down: key=%v code=%v mods=%v", ev.Key, ev.Code, ev.Mods)
		return tv.keyDown(ev)
	case ui.InputCompose:
		// The uncommitted IM buffer stays in the input method's window.
		return true
	case ui.InputText:
		debugLog("term input text: %q (runes %d)", ev.Text, len([]rune(ev.Text)))
		tv.SendText(ev.Text)
		return true
	case ui.InputPointerDown, ui.InputPointerUp:
		// The scrollbar rides first: a hit there is scroll, not selection.
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 && tv.ScrollbarHit(ev.X, ev.Y) {
			x, y := 0.0, ev.Y
			_ = x
			tv.sbDragging, tv.sbGrabY = true, ev.Y
			tv.sbOff, _ = tv.Surf.ViewportStripe()
			tv.scrollbarDrag(y + (tv.sbGrabY - tv.sbGrabY))
			tv.sbDragging = true
			return true
		}
		if ev.Kind == ui.InputPointerUp && tv.sbDragging {
			tv.sbDragging = false
			return true
		}
		// Mouse-report mode owns the pointer; Shift+primary keeps local
		// selection.
		if tv.Surf.MouseReporting() && (ev.Button != 0 || ev.Mods&ui.Shift == 0) {
			vtBtn := uint8(0)
			switch ev.Button {
			case 1:
				vtBtn = 2
			case 2:
				vtBtn = 1
			}
			line, col := tv.cellAt(ev)
			mods := vt.ModEmpty
			if ev.Mods&ui.Shift != 0 {
				mods |= vt.ModShift
			}
			if ev.Mods&ui.Ctrl != 0 {
				mods |= vt.ModCtrl
			}
			if ev.Mods&ui.Alt != 0 {
				mods |= vt.ModAlt
			}
			tv.Surf.MouseButton(uint16(col), uint16(line), vtBtn, ev.Kind == ui.InputPointerDown, mods)
			return true
		}
		if ev.Button == 1 && ev.Kind == ui.InputPointerDown {
			line, col0 := tv.cellAt(ev)
			tv.RunsMu.Lock()
			tv.menuLine, tv.menuCol = line, col0
			tv.RunsMu.Unlock()
		}
		if ev.Button == 0 && ev.Kind == ui.InputPointerDown {
			return tv.pointerDown(ev)
		}
		if ev.Button == 0 && ev.Kind == ui.InputPointerUp {
			return tv.pointerUp(ev)
		}
		return false
	case ui.InputPointerMove:
		if tv.sbDragging {
			tv.scrollbarDrag(ev.Y)
			return true
		}
		dragged := tv.pointerMove(ev)
		tv.TrackHover(ev)
		return dragged
	case ui.InputCommand:
		switch ev.Text {
		case "paste", "pasteAndMatchStyle":
			tv.paste()
			return true
		case "copy", "cut":
			// A terminal has no cut: the text stays in the scrollback,
			// and the selection goes to the clipboard like Copy.
			return tv.copy()
		case "selectAll":
			if tv.Surf != nil {
				tv.Surf.SelectionAll()
				return true
			}
			return false
		}
		return false
	case ui.InputScroll:
		return tv.ScrollEvent(ev)
	}
	return false
}

// paste writes the clipboard into the shell.
func (tv *TermView) paste() {
	if tv.Clipboard != nil {
		tv.PasteText(tv.Clipboard())
	}
}

// hasSelection reports whether the terminal holds a text selection.
func (tv *TermView) hasSelection() bool {
	return tv.Surf != nil && tv.Surf.SelectionText() != ""
}

// copy takes the selection out to the clipboard, clearing it.
func (tv *TermView) copy() bool {
	if tv.Surf == nil {
		return false
	}
	text := tv.Surf.SelectionText()
	if text == "" {
		return false
	}
	if tv.SetClipboard != nil {
		tv.SetClipboard(text)
	}
	tv.Surf.SelectionClear()
	return true
}

// cellAt maps pointer DIPs to viewport cells, clamped into the grid.
func (tv *TermView) cellAt(ev ui.InputEvent) (line, col int) {
	line = int(ev.Y / max(tv.CellDipH, 1))
	col = int(ev.X / max(tv.CellDipW, 1))
	if tv.RS != nil {
		if line > tv.RS.Lines()-1 {
			line = tv.RS.Lines() - 1
		}
		if col > tv.RS.Columns()-1 {
			col = tv.RS.Columns() - 1
		}
	}
	if line < 0 {
		line = 0
	}
	if col < 0 {
		col = 0
	}
	return line, col
}

// pointerDown starts a selection on the primary button.
func (tv *TermView) pointerDown(ev ui.InputEvent) bool {
	if tv.Surf == nil || ev.Button != 0 {
		return false
	}
	// Ctrl or Cmd over a link opens it; a matched path copies instead.
	if ev.Mods&(ui.Ctrl|ui.Super) != 0 {
		if line, col := tv.cellAt(ev); line >= 0 && col >= 0 {
			if uri, ok := HyperlinkAt(tv.RS, line, col); ok {
				if LinkOpenable(uri) {
					tv.RunsMu.Lock()
					tv.PendingLink = uri
					tv.RunsMu.Unlock()
					tv.wakeup()
					return true
				}
				if tx := tv.SetClipboard; tx != nil {
					tx(uri)
					tv.Surf.SelectionClear()
					return true
				}
			}
		}
	}
	line, col := tv.cellAt(ev)
	same := time.Since(tv.lastClick) < 300*time.Millisecond && line == tv.lastLine && col == tv.lastCol
	count := 1
	if same {
		count = tv.clickCount + 1
		if count > 3 {
			count = 1
		}
	}
	tv.lastClick, tv.clickCount, tv.lastLine, tv.lastCol = time.Now(), count, line, col
	kind := vt.SelectionSimple
	switch count {
	case 2:
		kind = vt.SelectionWord
	case 3:
		kind = vt.SelectionLine
	}
	side := vt.SideLeft
	if math.Mod(float64(ev.X), float64(max(tv.CellDipW, 1))) > float64(tv.CellDipW)/2 {
		side = vt.SideRight
	}
	tv.dragging = true
	tv.Surf.SelectionBegin(line, col, kind, side)
	return true
}

// pointerMove extends the drag.
func (tv *TermView) pointerMove(ev ui.InputEvent) bool {
	// The held primary button rides the move event; extend the drag.
	if !tv.dragging || tv.Surf == nil || ev.Button != 0 {
		return false
	}
	line, col := tv.cellAt(ev)
	side := vt.SideLeft
	if math.Mod(float64(ev.X), float64(max(tv.CellDipW, 1))) > float64(tv.CellDipW)/2 {
		side = vt.SideRight
	}
	tv.Surf.SelectionUpdate(line, col, side)
	return true
}

// pointerUp ends the drag, keeping the selection for a copy.
func (tv *TermView) pointerUp(ev ui.InputEvent) bool {
	if !tv.dragging {
		return false
	}
	tv.dragging = false
	return true
}

// linkHairline is the link underline thickness: one DIP.
func linkHairline(tv *TermView) float32 {
	return 1
}

// TrackHover handles the plain-text hover face under Ctrl or Cmd.
func (tv *TermView) TrackHover(ev ui.InputEvent) bool {
	idle := func() bool {
		if tv.HoverLine >= 0 || tv.HoverC1 > tv.HoverC0 {
			tv.HoverLine, tv.HoverC0, tv.HoverC1 = -1, -1, -1
			tv.scheduleRepaint()
		}
		return false
	}
	if tv.dragging || tv.Surf == nil || tv.Surf.MouseReporting() || ev.Mods&(ui.Ctrl|ui.Super) == 0 {
		return idle()
	}
	line, col := tv.cellAt(ev)
	if line < 0 || line >= tv.RS.Lines() || col < 0 || col >= tv.RS.Columns() {
		return idle()
	}
	if cell := tv.RS.Cell(line, col); cell.HasHyperlink() {
		return idle() // the accent hairline already paints the link
	}
	_, c0, c1, ok := PlainLinkSpanAt(tv.RS, line, col)
	if !ok {
		return idle()
	}
	if tv.HoverLine != line || tv.HoverC0 != c0 || tv.HoverC1 != c1 {
		tv.HoverLine, tv.HoverC0, tv.HoverC1 = line, c0, c1
		tv.scheduleRepaint()
	}
	return true
}

// keyDown maps a key press to a VT event.
func (tv *TermView) keyDown(ev ui.InputEvent) bool {
	// The clipboard chords are element shortcuts (see view). Windows'
	// plain Ctrl+C is the exception: it copies a selection and without
	// one falls through to the shell's interrupt.
	if runtime.GOOS == "windows" && ev.Mods == ui.Ctrl && ev.Key == ui.KeyC && tv.hasSelection() {
		tv.copy()
		return true
	}
	if ev.Key == ui.KeyUnknown {
		return false // a modifier on its own
	}
	if runtime.GOOS == "darwin" && (ev.Mods&ui.Super != 0) && ev.Key != ui.KeyC && ev.Key != ui.KeyV && ev.Key != ui.KeyA {
		return false // the app's shortcuts
	}
	mods := keys.Mods(ev.Mods)
	if k, ok := keys.SpecialKey(ev.Key); ok {
		tv.sendKey(vt.KeyEvent{Action: actionOf(ev.Repeat), Key: k, Mods: mods})
		return true
	}
	if ev.Key >= ui.KeyF1 && ev.Key <= ui.KeyF12 {
		tv.sendKey(vt.KeyEvent{Action: actionOf(ev.Repeat), Key: vt.FuncKey(uint8(ev.Key-ui.KeyF1) + 1), Mods: mods})
		return true
	}
	if ev.Mods&ui.Ctrl != 0 {
		if ch, ok := keys.CharKey(ev.Key); ok {
			// Ctrl+P passes through for the Command Center; other control keys stay.
			if ch == 'p' && ev.Mods == ui.Ctrl {
				return false
			}
			tv.sendKey(vt.KeyEvent{Action: actionOf(ev.Repeat), Key: vt.CharKey(ch), Mods: mods &^ vt.ModAlt})
			return true
		}
	}
	return false
}

func actionOf(repeat bool) vt.KeyAction {
	if repeat {
		return vt.KeyRepeat
	}
	return vt.KeyPress
}

// ScrollEvent surfaces the wheel to the emulator: a mouse-reporting
// program gets the wheel as button reports, an alt-screen pager its
// arrow fan, and only an unclaimed wheel scrolls the local scrollback.
func (tv *TermView) ScrollEvent(ev ui.InputEvent) bool {
	if ev.DY == 0 {
		return false
	}
	line, col := tv.cellAt(ev)
	tv.Surf.ScrollWheel(int32(-ev.DY*3), uint16(col), uint16(line), keys.Mods(ev.Mods))
	return true
}

// contextMenu builds the canvas's secondary menu for the current state.
func (tv *TermView) contextMenu(m *ui.Menu) {
	alive := tv.Surf != nil && !tv.Exited.Load()
	if !alive {
		if tv.Restart != nil {
			if m.Item("Restart shell").Chosen() {
				tv.Restart()
			}
		}
		return
	}
	// Link items appear only when the pressed cell carries a link. Opening
	// obeys the same admission gate as the ctrl-click lane; copying does
	// not need one.
	if uri := tv.hyperlinkAt(tv.menuLine, tv.menuCol); uri != "" {
		if LinkOpenable(uri) {
			if it := m.Item("Open link"); it != nil {
				it.Chosen()
				if it.Chosen() {
					tv.RunsMu.Lock()
					tv.PendingLink = uri
					tv.RunsMu.Unlock()
					tv.wakeup()
				}
			}
		}
		if it := m.Item("Copy link address"); it != nil {
			it.Chosen()
			if it.Chosen() {
				if tv.SetClipboard != nil {
					tv.SetClipboard(uri)
				}
			}
		}
	}
	// The title's escape route: copy the full cwd when known.
	tv.oscMu.Lock()
	cwd := tv.cwd
	tv.oscMu.Unlock()
	if cwd != "" {
		if it := m.Item("Copy path"); it != nil {
			if it.Chosen() {
				if tv.SetClipboard != nil {
					tv.SetClipboard(cwd)
				}
			}
		}
	}
	sel := tv.Surf.SelectionText()
	if it := m.Item("Copy"); it != nil {
		it.Disabled(sel == "").Chosen()
		if sel != "" && it.Chosen() {
			tv.copy()
		}
	}
	pasteReady := tv.Clipboard != nil && tv.Clipboard() != ""
	if it := m.Item("Paste"); it != nil {
		it.Disabled(!pasteReady).Chosen()
		if pasteReady && it.Chosen() {
			tv.paste()
		}
	}
	if it := m.Item("Select all"); it != nil {
		it.Chosen()
		if it.Chosen() {
			tv.Surf.SelectionAll()
		}
	}
	// Clear rides the shell's own clear: Ctrl+L, which readline and zle
	// bind to ED 2 plus home and then redraw the prompt. The bytes go
	// down the input lane as a keystroke — the child decides, so a
	// running program redraws itself instead of losing its screen — and
	// the scrollback ring stays untouched.
	if it := m.Item("Clear"); it != nil {
		it.Chosen()
		if it.Chosen() {
			tv.sendKey(vt.KeyEvent{Action: vt.KeyPress, Key: vt.CharKey('l'), Mods: vt.ModCtrl})
		}
	}
}

// ---- Terminal search: state lives on this view and dies with Close ----

// OpenSearch raises the bar and focuses its input.
func (tv *TermView) OpenSearch() {
	tv.RunsMu.Lock()
	tv.searchOpen = true
	tv.RunsMu.Unlock()
	tv.wakeup()
	tv.searchFocusNow = true
}

// CloseSearch takes the bar down and drops the matches.
func (tv *TermView) CloseSearch() {
	tv.RunsMu.Lock()
	tv.searchOpen, tv.SearchIdx = false, -1
	tv.SearchMatches, tv.SearchEdit = nil, ""
	// The input leaves the tree with the bar, so its focus goes nowhere;
	// the canvas must take the keyboard back on the next build.
	tv.canvasFocusNow = true
	if tv.searchTimer != nil {
		tv.searchTimer.Stop()
		tv.searchTimer = nil
	}
	tv.RunsMu.Unlock()
	tv.wakeup()
}

// SearchRecalculate scans the whole grid for the current query.
func (tv *TermView) SearchRecalculate() {
	tv.RunsMu.Lock()
	q := tv.SearchEdit
	tv.RunsMu.Unlock()
	if tv.Surf == nil || q == "" {
		tv.RunsMu.Lock()
		tv.SearchMatches, tv.SearchIdx, tv.SearchEpoch = nil, -1, 0
		tv.RunsMu.Unlock()
		tv.wakeup()
		return
	}
	matches, epoch := tv.Surf.SearchGridStamped(q, vt.SearchOptions{})
	tv.RunsMu.Lock()
	tv.SearchMatches, tv.SearchEpoch = matches, epoch
	if len(matches) > 0 {
		if tv.SearchIdx < 0 || tv.SearchIdx >= len(matches) {
			tv.SearchIdx = 0
		}
	} else {
		tv.SearchIdx = -1
	}
	tv.RunsMu.Unlock()
	tv.wakeup()
}

// healSearch rescans when the grid's epoch moved, throttled to 100ms.
func (tv *TermView) healSearch() {
	if tv.Surf == nil {
		return
	}
	tv.RunsMu.Lock()
	open, q, stamped, at := tv.searchOpen, tv.SearchEdit, tv.SearchEpoch, tv.searchHealAt
	tv.RunsMu.Unlock()
	if !open || q == "" {
		return
	}
	if stamped != 0 && stamped == tv.Surf.SearchEpoch() {
		return
	}
	if !at.IsZero() && time.Since(at) < 100*time.Millisecond {
		return
	}
	tv.RunsMu.Lock()
	tv.searchHealAt = time.Now()
	tv.RunsMu.Unlock()
	tv.SearchRecalculate()
}

// searchSchedule debounces live typing to one 150ms rescan.
func (tv *TermView) searchSchedule() {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	if tv.searchTimer != nil {
		tv.searchTimer.Stop()
	}
	tv.searchTimer = time.AfterFunc(150*time.Millisecond, func() {
		tv.SearchRecalculate()
	})
}

// SearchNavigate walks the matches and scrolls the hit into view.
func (tv *TermView) SearchNavigate(dir int) {
	tv.RunsMu.Lock()
	n := len(tv.SearchMatches)
	tv.RunsMu.Unlock()
	if n == 0 || tv.Surf == nil {
		return
	}
	tv.RunsMu.Lock()
	next := (tv.SearchIdx + dir + n) % n
	tv.SearchIdx = next
	m := tv.SearchMatches[next]
	tv.SearchEpoch = 0 // resealed below if the epoch still matches
	tv.RunsMu.Unlock()
	tv.Surf.ScrollToLine(m.Line)
	tv.wakeup()
}

// SearchCountText renders the panel's counter.
func (tv *TermView) SearchCountText() string {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	q := strings.TrimSpace(tv.SearchEdit)
	if q == "" {
		return ""
	}
	if len(tv.SearchMatches) == 0 {
		return "no matches"
	}
	idx := tv.SearchIdx + 1
	if idx <= 0 {
		idx = 1
	}
	return fmt.Sprintf("%d/%d", idx, len(tv.SearchMatches))
}

// SearchOpenNow is the panel's read of the bar state.
func (tv *TermView) SearchOpenNow() bool {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	return tv.searchOpen
}

// SearchEditPointer returns the stable field pointer TextInput binds.
func (tv *TermView) SearchEditPointer() *string {
	return &tv.SearchEdit
}

// SearchFocusPending consumes the one-shot focus request.
func (tv *TermView) SearchFocusPending() bool {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	f := tv.searchFocusNow
	tv.searchFocusNow = false
	return f
}

// takeCanvasFocus consumes the one-shot hand-back after the bar closes.
func (tv *TermView) takeCanvasFocus() bool {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	f := tv.canvasFocusNow
	tv.canvasFocusNow = false
	return f
}
