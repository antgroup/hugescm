package vt

import (
	"bytes"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	utf8enc "unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// surface.go: every terminal access takes [Surface.mu]; callbacks are schedule-only.

// Surface is one terminal: a locked Crosswords, the host delegate, and the child output sink.
// consolePage is one page's console buffer extent and the scroll count when it was sized.
type consolePage struct {
	lines, cols, base int
}

type Surface struct {
	id        SurfaceID
	delegate  SurfaceDelegate
	mu        sync.Mutex
	reent     reentWatch // SEROW_VT_LOCK_DEBUG holder witness; observational, never changes locking
	term      *crosswords.Crosswords
	out       io.Writer
	altIsMeta atomic.Bool
	// trustWin32 lets the child's ?9001 enable win32 input records; hosts set it.
	trustWin32 atomic.Bool
	// XTSHIFTESCAPE state: the program owns shift+click; host checks [MouseShiftCapture] first.
	mouseShiftCapture atomic.Bool
	// Dedups the mode 2048 report across the Resize + SetCellSize emission sites.
	last2048 []byte
	// Mouse motion dedupe: the last reported cell under the current event/format bits.
	mouseSig       crosswords.Mode
	mouseCellValid bool
	mouseCol       uint16
	mouseRow       uint16
	// Set by OnColorChange; cleared by the next [RenderState.Update]. Not an [Action].
	paletteDirty atomic.Bool

	// Answers OSC 4/10..12 queries for slots with no program override; nil drops the reply.
	colorResolver atomic.Pointer[func(int) *crosswords.ColorRGB]
	// Same contract as colorResolver for OSC 5 / 13..19; sets fan out via [Action].
	specialColorResolver atomic.Pointer[func(crosswords.SpecialColor) *crosswords.ColorRGB]
	// Answers OSC 52 load (`?`) with host clipboard text; nil replies empty.
	clipboardLoader atomic.Pointer[func(crosswords.ClipboardKind) string]
	// kittyClipReader/Writer answer OSC 5522 read/commit out of [Surface.mu]; nil → EPERM.
	kittyClipReader atomic.Pointer[func(crosswords.KittyClipReadRequest) crosswords.KittyClipReadReply]
	kittyClipWriter atomic.Pointer[func(crosswords.KittyClipWriteRequest) crosswords.KittyClipStatus]

	// Memoizes the last regex compile (one live query, no map); touched under [Surface.mu].
	searchReKey  string // "" = no memo; the fold-spelling prefix is part of the key
	searchReMemo *regexp.Regexp

	// console holds per-page console buffer metadata; absent = viewport-sized.
	console map[grid.Page]consolePage

	// replyAcc is one Advance's reply stream; replyOps its deferred host ops in ask order.
	replyAcc []byte
	replyOps []pendingHostOp
}

// pendingHostOp is one host interaction deferred out of the lock by [lockedAdvanceReplies].
type pendingHostOp struct {
	at   int
	load bool
	kind crosswords.ClipboardKind
	// text carries a store's payload; reply carries a load's reply closure.
	text  string
	reply func(text string)
	// kittyOp picks the OSC 5522 arm; kittyReply/kittyFinish are its reply/finish closures.
	kittyOp     uint8
	kittyRead   crosswords.KittyClipReadRequest
	kittyWrite  crosswords.KittyClipWriteRequest
	kittyReply  func(crosswords.KittyClipReadReply)
	kittyFinish func(crosswords.KittyClipStatus)
}

// The kittyOp family tags (kittyClipboardRead/Write pendingHostOp).
const (
	kittyOpNone  uint8 = 0
	kittyOpRead  uint8 = 1
	kittyOpWrite uint8 = 2
)

// replySink spools write-back into replyAcc: no pty write inside the critical section.
type replySink struct{ s *Surface }

func (w replySink) Write(p []byte) (int, error) {
	w.s.replyAcc = append(w.s.replyAcc, p...)
	return len(p), nil
}

// scratchSink collects a deferred load's formatted reply for replay after the lock.
type scratchSink struct{ dst *[]byte }

func (w scratchSink) Write(p []byte) (int, error) {
	*w.dst = append(*w.dst, p...)
	return len(p), nil
}

// Runs advance under the lock; spooled reply bytes and host ops replay after unlock.
func (s *Surface) lockedAdvanceReplies(advance func()) {
	acc, ops := func() (acc []byte, ops []pendingHostOp) {
		s.mu.Lock()
		// Deferred last ⇒ runs first: restore the writer and hand the scratch slices off while the lock is still held.
		defer s.mu.Unlock()
		// Registered after Unlock ⇒ release clears the holder witness before the mutex actually frees.
		defer s.reent.hold()()
		defer s.term.SetPTYWriter(s.out)
		// Registered last ⇒ runs first; the hold stamp ends at the true release edge.
		defer lockHoldAt("surface.advance")()
		s.replyAcc = s.replyAcc[:0]
		s.replyOps = s.replyOps[:0]
		s.term.SetPTYWriter(replySink{s})
		advance()
		acc, s.replyAcc = s.replyAcc, nil
		ops, s.replyOps = s.replyOps, nil
		return acc, ops
	}()
	pos := 0
	for _, op := range ops {
		if op.kittyOp != kittyOpNone {
			if op.at > pos {
				_, _ = s.out.Write(acc[pos:op.at])
			}
			if op.kittyOp == kittyOpRead {
				s.resolveKittyClipRead(op)
			} else {
				s.resolveKittyClipWrite(op)
			}
			pos = op.at
			continue
		}
		if !op.load {
			s.delegate.ClipboardWrite(s.id, op.kind, op.text)
			continue
		}
		if op.at > pos {
			_, _ = s.out.Write(acc[pos:op.at])
		}
		s.resolveClipboardLoad(op)
		pos = op.at
	}
	if len(acc) > pos {
		_, _ = s.out.Write(acc[pos:])
	}
}

// runReplyLocked arms the scratch PTY writer, runs op under the lock and restores the real writer (both defers survive a panic); the replied bytes come back for the caller to flush off-lock.
func (s *Surface) runReplyLocked(op func()) []byte {
	var out []byte
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.term.SetPTYWriter(s.out)
	s.term.SetPTYWriter(scratchSink{dst: &out})
	op()
	return out
}

// Answers a deferred OSC 52 load; the reply replays at its ask position after the lock.
func (s *Surface) resolveClipboardLoad(op pendingHostOp) {
	var text string
	if f := s.clipboardLoader.Load(); f != nil {
		text = (*f)(op.kind)
	}
	out := s.runReplyLocked(func() { op.reply(text) })
	_, _ = s.out.Write(out)
}

// Answers a deferred OSC 5522 read; nil reader → EPERM. Reply splices at the ask position.
func (s *Surface) resolveKittyClipRead(op pendingHostOp) {
	res := crosswords.KittyClipReadReply{Status: crosswords.KittyClipStatusEPERM}
	if f := s.kittyClipReader.Load(); f != nil {
		res = (*f)(op.kittyRead)
	}
	out := s.runReplyLocked(func() { op.kittyReply(res) })
	_, _ = s.out.Write(out)
}

// Answers a deferred OSC 5522 commit; nil writer → EPERM; finish runs exactly once.
func (s *Surface) resolveKittyClipWrite(op pendingHostOp) {
	status := crosswords.KittyClipStatusEPERM
	if f := s.kittyClipWriter.Load(); f != nil {
		status = (*f)(op.kittyWrite)
	}
	out := s.runReplyLocked(func() { op.kittyFinish(status) })
	_, _ = s.out.Write(out)
}

// ptyReplyLocked runs a host arm that makes the machine write the PTY: the writer swaps to the scratch sink under the lock, bytes replay via s.out after unlock.
func (s *Surface) ptyReplyLocked(arm func()) {
	_, _ = s.out.Write(s.runReplyLocked(arm))
}

// NotificationClosed reports a host-dismissed kitty notification; the close report (kitty notifications.py:1128) replays after the lock.
func (s *Surface) NotificationClosed(id string) {
	s.ptyReplyLocked(func() { s.term.NotificationClosed(id) })
}

// ---- kitty OSC 72 drag & drop: the host arm (native drag → machine).
// Local additions, the protocol's own reporting contract (ghostty's
// dnd_drop.zig embedder calls): the machine writes its t=r/t=A replies
// through the reply seam, so every arm runs under ptyReplyLocked.

// DndDragMove reports a native drag moving over the terminal; mimes are
// the native offer's own formats.
func (s *Surface) DndDragMove(pixX, pixY int32, ops uint32, mimes []string) {
	s.ptyReplyLocked(func() {
		s.term.DragMove(crosswords.DND72MoveEvent{PixelX: pixX, PixelY: pixY, Operations: ops}, mimes)
	})
}

// DndDrop reports a native drop; the items are held and served to the
// client's t=r reads.
func (s *Surface) DndDrop(pixX, pixY int32, ops uint32, items []crosswords.DND72Item) {
	s.ptyReplyLocked(func() {
		s.term.DragDrop(crosswords.DND72MoveEvent{PixelX: pixX, PixelY: pixY, Operations: ops}, items)
	})
}

// DndLeave reports the drag leaving.
func (s *Surface) DndLeave() {
	s.ptyReplyLocked(s.term.DragLeave)
}

// FlushSync flushes a still-buffered ?2026 frame at EOF/error, or the last frame never parses.
func (s *Surface) FlushSync() {
	s.lockedAdvanceReplies(func() {
		if _, pending := s.term.SyncTimeout(); pending {
			s.term.StopSync()
		}
	})
}

// SyncPending reports a buffered ?2026 frame and its deadline for the host flush timer.
func (s *Surface) SyncPending() (deadline time.Time, pending bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.SyncTimeout()
}

// Advances each kitty animation one frame; true = pixels changed; `now` is the caller's clock.
func (s *Surface) AdvanceAnimations(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.KittyAnimationAdvance(now)
}

// NextAnimationDue reports the next animation deadline and whether any is live; the ticker's gate.
func (s *Surface) NextAnimationDue() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.KittyAnimationDue(time.Now())
}

// ID returns the Surface's stable identifier (the engine-assigned SurfaceID).
func (s *Surface) ID() SurfaceID { return s.id }

// newSurface builds the Crosswords rows-first and wires the delegate and reply sink.
func newSurface(e *Engine, id SurfaceID, desc *SurfaceDesc) (*Surface, error) {
	cols := int(desc.Cols)
	rows := int(desc.Rows)
	cols, rows = max(cols, 1), max(rows, 1)
	scrollback := max(desc.Scrollback, 0)
	s := &Surface{
		id:       id,
		delegate: e.Delegate(),
		term:     crosswords.New(rows, cols, scrollback, desc.CursorShape),
	}
	// Terminals default alt to meta (prefix with ESC); the host may override.
	s.altIsMeta.Store(true)
	// Carries user input and spooled reply replay; the pty write never runs inside Surface.mu.
	s.out = outputWriter{s: s}
	s.term.SetPTYWriter(s.out)
	s.term.SetDelegate(surfaceDelegateListener{s: s})
	return s, nil
}

// outputWriter is the default host→child sink; Write runs without [Surface.mu].
type outputWriter struct{ s *Surface }

func (w outputWriter) Write(p []byte) (int, error) {
	w.s.delegate.Output(w.s.id, p)
	return len(p), nil
}

// Write sends bytes to the child; it first snaps to the live screen and drops any selection.
func (s *Surface) Write(bytes []byte) {
	s.SnapToLiveScreen()
	if len(bytes) > 0 {
		_, _ = s.out.Write(bytes)
	}
}

// SnapToLiveScreen returns to the live screen and drops a live selection; flags full damage.
func (s *Surface) SnapToLiveScreen() {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	if g.DisplayOffset() != 0 {
		g.ScrollDisplayBottom()
		s.term.MarkFullyDamaged()
	}
	if s.term.Selection() != nil {
		s.term.ClearSelection()
		s.term.MarkFullyDamaged()
	}
}

// MouseShiftCapture reports XTSHIFTESCAPE: true = the program owns the shift gesture.
func (s *Surface) MouseShiftCapture() bool { return s.mouseShiftCapture.Load() }

// MouseReporting reports whether the child grabbed the pointer (DECSET 1000/1002/1003 family).
func (s *Surface) MouseReporting() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Mode()&crosswords.ModeMouse != 0
}

// SelectionAll selects the whole buffer; with no history it keeps the viewport-only form.
func (s *Surface) SelectionAll() {
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		g := s.term.Grid()
		start := grid.NewPos(g.TopmostLine(), grid.Column(0))
		end := grid.NewPos(grid.Line(int32(g.ScreenLines()-1)), grid.Column(g.Columns()-1))
		if g.HistorySize() == 0 {
			start = grid.NewPos(grid.Line(0), grid.Column(0)) // no history: keep the viewport-only form
		}
		sel := crosswords.NewSelection(crosswords.SelectionSimple, start, crosswords.SideLeft)
		sel.Update(end, crosswords.SideRight)
		sel.IncludeAll()
		s.term.SetSelection(sel)
		s.term.MarkFullyDamaged()
	}()
	s.delegate.Wakeup(s.id) // schedule-only, outside the lock
}

// writeThrough sends program-consumed bytes without the local-input side effects.
func (s *Surface) writeThrough(bytes []byte) {
	if len(bytes) == 0 {
		return
	}
	_, _ = s.out.Write(bytes)
}

// Text is Write([]byte(text)).
func (s *Surface) Text(text string) { s.Write([]byte(text)) }

// Paste CR-normalizes, replaces hazard bytes, and brackets when ModeBracketedPaste is set.
func (s *Surface) Paste(text string) {
	normalized := PasteNormal(text)
	bracketed := false
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		bracketed = s.term.Mode().Has(crosswords.ModeBracketedPaste)
	}()
	if bracketed {
		// Strip embedded ESC[201~ BEFORE wrapping: it would smuggle the rest through as raw input.
		safe := strings.ReplaceAll(normalized, "\x1b[201~", "")
		safe = strings.ReplaceAll(safe, "\u009b201~", "")
		wrapped := make([]byte, 0, len(safe)+len("\x1b[200~")+len("\x1b[201~"))
		wrapped = append(wrapped, "\x1b[200~"...)
		wrapped = append(wrapped, safe...)
		wrapped = append(wrapped, "\x1b[201~"...)
		s.Write(wrapped)
		return
	}
	s.Write([]byte(normalized))
}

// pasteStrip: hazard control bytes replaced with a space in both paste modes.
const pasteStrip = "\x00\x08\x05\x04\x1b\x7f\x03\x1c\x15\x1a\x11\x13\x17\x16\x12\x0f"

// PasteNormal replaces strip bytes and CR-normalizes newlines; invalid UTF-8 maps to U+FFFD.
func PasteNormal(text string) string {
	dst := make([]byte, 0, len(text))
	for i := 0; i < len(text); {
		c := text[i]
		switch c {
		case '\r':
			dst = append(dst, '\r')
			if i+1 < len(text) && text[i+1] == '\n' {
				i++ // the CR/LF pair folds to one CR
			}
		case '\n':
			dst = append(dst, '\r')
		default:
			dst = append(dst, c)
		}
		i++
	}
	normalized := string(dst)
	if strings.ContainsAny(normalized, pasteStrip) {
		normalized = strings.Map(func(r rune) rune {
			if strings.ContainsRune(pasteStrip, r) {
				return ' '
			}
			return r
		}, normalized)
	}
	return normalized
}

// injectChunkCap bounds one locked Advance so a huge paste parses in ≤64KiB slices.
const injectChunkCap = 64 << 10

// Inject feeds child bytes chunked; kitty predecode runs off-lock. Wakeup fires after unlock.
func (s *Surface) Inject(b []byte) {
	if len(b) == 0 {
		return
	}
	if s.reent.detect("Inject") {
		return
	}
	// Off-lock kitty predecode; a frame straddling a chunk boundary decodes under the lock.
	s.term.PrematchKittyTransmit(b)
	for len(b) > 0 {
		n := min(len(b), injectChunkCap)
		chunk := b[:n]
		s.lockedAdvanceReplies(func() {
			s.term.Advance(chunk)
		})
		b = b[n:]
	}
	s.delegate.Wakeup(s.id)
}

// Resize is a host resize; the mode 2048 report writes after unlock (Output re-enters the lock).
func (s *Surface) Resize(cols, rows, pixelWidth, pixelHeight uint16) {
	report := func() []byte {
		s.mu.Lock()
		defer s.mu.Unlock()
		// A console buffer wider than the window keeps its parked columns; reflowing the primary
		// screen would fold them away instead of surfacing them at the same buffer coordinates.
		main := s.term.PageGrid(grid.PageMain)
		if p, ok := s.console[grid.PageMain]; (ok && p.cols > int(cols)) || main.HasRightOverflow() {
			s.term.SetSizeMainReflow(int(rows), int(cols), false)
		} else {
			s.term.SetSize(int(rows), int(cols))
		}
		return s.cellReportLocked()
	}()
	if len(report) > 0 {
		_, _ = s.out.Write(report)
	}
	s.delegate.Wakeup(s.id)
}

// SetCursorShape applies a cursor glyph live, and makes it the default
// DECSCUSR 0 resets to. A running program may override it afterwards.
func (s *Surface) SetCursorShape(shape CursorShape) {
	s.mu.Lock()
	s.term.SetCursorShape(shape)
	s.mu.Unlock()
}

// SetCellSize re-feeds cell geometry; zero cell dims disable the image cursor advance.
func (s *Surface) SetCellSize(cellW, cellH, viewW, viewH, scale float64) {
	var report []byte
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.term.SetCellSize(cellW, cellH, viewW, viewH, scale)
		report = s.cellReportLocked()
	}()
	if len(report) > 0 {
		_, _ = s.out.Write(report)
	}
}

// cellReportLocked builds the armed mode 2048 report; an unchanged report returns nil. Lock held.
func (s *Surface) cellReportLocked() []byte {
	report := s.term.SizeReport2048()
	if report == nil {
		return nil
	}
	if bytes.Equal(report, s.last2048) {
		return nil
	}
	s.last2048 = report
	return report
}

// ScrollDisplayPage jumps one page toward history (up) or live screen (down); flags full damage.
func (s *Surface) ScrollDisplayPage(up bool) {
	s.scrollDisplay(func() {
		if up {
			s.term.Grid().ScrollDisplayPageUp()
		} else {
			s.term.Grid().ScrollDisplayPageDown()
		}
	})
}

// ScrollDisplayEdge pins the viewport at the top of history or the live bottom.
func (s *Surface) ScrollDisplayEdge(top bool) {
	s.scrollDisplay(func() {
		if top {
			s.term.Grid().ScrollDisplayTop()
		} else {
			s.term.Grid().ScrollDisplayBottom()
		}
	})
}

func (s *Surface) Scroll(delta int) {
	s.scrollDisplay(func() { s.term.Grid().ScrollDisplayDelta(delta) })
}

// scrollDisplay runs one viewport scroll under the lock, flags full damage, and wakes the host outside it.
func (s *Surface) scrollDisplay(scroll func()) {
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		scroll()
		s.term.MarkFullyDamaged()
	}()
	s.delegate.Wakeup(s.id)
}

// ScrollWheel: mouse report if grabbed, arrows on alt-scroll, else scrollback; true = consumed.
func (s *Surface) ScrollWheel(lines int32, col, row uint16, mods Modifiers) bool {
	if lines == 0 {
		return false
	}
	mouseMode, altScreen, altScroll, appCursor, sgr, utf8, urxvt := func() (bool, bool, bool, bool, bool, bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m := s.term.Mode()
		return m&crosswords.ModeMouse != 0, // any mouse-reporting bit
			m.Has(crosswords.ModeAltScreen),
			m.Has(crosswords.ModeAlternateScroll),
			m.Has(crosswords.ModeAppCursor),
			m.Has(crosswords.ModeSgrMouse),
			m.Has(crosswords.ModeUtf8Mouse),
			m.Has(crosswords.ModeUrxvtMouse)
	}()
	if mouseMode {
		button := uint8(64) // wheel up
		if lines < 0 {
			button = 65 // wheel down
		}
		button = xtermModifierBits(button, mods)
		count := lines
		if count < 0 {
			count = -count
		}
		var rb [24]byte
		out := make([]byte, 0, int(count)*21)
		for range count {
			out = append(out, mouseReport(rb[:0], button, col, row, true, sgr, utf8, urxvt)...)
		}
		// Program-consumed report: write-through, no scroll-to-bottom.
		s.writeThrough(out)
		return true
	}

	if altScreen && altScroll {
		up := lines > 0
		var seq []byte
		switch {
		case appCursor && up:
			seq = []byte("\x1bOA")
		case appCursor && !up:
			seq = []byte("\x1bOB")
		case !appCursor && up:
			seq = []byte("\x1b[A")
		default:
			seq = []byte("\x1b[B")
		}
		count := lines
		if count < 0 {
			count = -count
		}
		out := make([]byte, 0, len(seq)*int(count))
		for range count {
			out = append(out, seq...)
		}
		// Same write-through lane: the pager/TUI consumed the wheel.
		s.writeThrough(out)
		return true
	}

	// No shift bypass: the wheel path is modifier-blind; the report carries shift as the +4 bit.
	s.Scroll(int(lines))
	return false
}

// ScrollWheelH dispatches a horizontal wheel tick to a mouse-grabbing program only; true = consumed.
func (s *Surface) ScrollWheelH(cells int32, col, row uint16, mods Modifiers) bool {
	if cells == 0 {
		return false
	}
	mouseMode, sgr, utf8, urxvt := func() (bool, bool, bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.mouseSigLocked()
		m := s.term.Mode()
		return m&crosswords.ModeMouse != 0,
			m.Has(crosswords.ModeSgrMouse),
			m.Has(crosswords.ModeUtf8Mouse),
			m.Has(crosswords.ModeUrxvtMouse)
	}()
	if !mouseMode {
		return false
	}
	button := uint8(66) // wheel left
	if cells < 0 {
		button = 67 // wheel right
	}
	button = xtermModifierBits(button, mods)
	count := cells
	if count < 0 {
		count = -count
	}
	var rb [24]byte
	out := make([]byte, 0, int(count)*21)
	for range count {
		out = append(out, mouseReport(rb[:0], button, col, row, true, sgr, utf8, urxvt)...)
	}
	// Write-through: a consumed report must not yank the scrolled-back viewport.
	s.writeThrough(out)
	s.mu.Lock()
	s.setMouseCellLocked(col, row)
	s.mu.Unlock()
	return true
}

// xtermModifierBits adds the xterm Cb modifier encoding (+4 shift, +8 alt, +16 ctrl).
func xtermModifierBits(button uint8, mods Modifiers) uint8 {
	if mods.Has(ModShift) {
		button += 4
	}
	if mods.Has(ModAlt) {
		button += 8
	}
	if mods.Has(ModCtrl) {
		button += 16
	}
	return button
}

// MouseButton reports a button press/release to a mouse-grabbing program; true = report written.
func (s *Surface) MouseButton(col, row uint16, button uint8, pressed bool, mods Modifiers) bool {
	mouseMode, x10, sgr, utf8, urxvt := func() (bool, bool, bool, bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.mouseSigLocked()
		m := s.term.Mode()
		return m&crosswords.ModeMouse != 0,
			m.Has(crosswords.ModeMouseReportX10),
			m.Has(crosswords.ModeSgrMouse),
			m.Has(crosswords.ModeUtf8Mouse),
			m.Has(crosswords.ModeUrxvtMouse)
	}()
	if !mouseMode {
		return false
	}
	// X10 (mode 9): presses of the three main buttons only, no modifiers, no release.
	if x10 && (!pressed || button > 2) {
		return false
	}
	encoded := button
	if !x10 {
		encoded = xtermModifierBits(encoded, mods)
	}
	// The program owns the click: write-through, and clear a live selection on press.
	var rb [24]byte
	s.writeThrough(mouseReport(rb[:0], encoded, col, row, pressed, sgr, utf8, urxvt))
	s.mu.Lock()
	s.setMouseCellLocked(col, row)
	s.mu.Unlock()
	if pressed {
		func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.term.Selection() != nil {
				s.term.ClearSelection()
				s.term.MarkFullyDamaged()
			}
		}()
	}
	return true
}

// MouseMotion reports pointer motion for modes 1002 (held) and 1003 (any); true = report written.
func (s *Surface) MouseMotion(col, row uint16, button uint8, mods Modifiers) bool {
	drag, motion, sgr, utf8, urxvt := func() (bool, bool, bool, bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.mouseSigLocked()
		m := s.term.Mode()
		return m.Has(crosswords.ModeMouseDrag),
			m.Has(crosswords.ModeMouseMotion),
			m.Has(crosswords.ModeSgrMouse),
			m.Has(crosswords.ModeUtf8Mouse),
			m.Has(crosswords.ModeUrxvtMouse)
	}()
	if mods.Has(ModShift) {
		return false
	}
	// 1002 reports motion only while a button is down; 1003 reports all.
	wanted := motion
	if button < 3 {
		wanted = drag || motion
	}
	if !wanted {
		return false
	}
	// The motion bit (32) rides on top of the button; modifiers after.
	enc := int(button) + 32
	if mods.Has(ModAlt) {
		enc += 8
	}
	if mods.Has(ModCtrl) {
		enc += 16
	}
	if enc > 255 {
		enc = 255 // saturating u8 arithmetic
	}
	s.mu.Lock()
	dup := s.mouseCellRepeatLocked(col, row)
	s.mu.Unlock()
	if dup {
		return false
	}
	var rb [24]byte
	s.Write(mouseReport(rb[:0], uint8(enc), col, row, true, sgr, utf8, urxvt))
	s.mu.Lock()
	s.setMouseCellLocked(col, row)
	s.mu.Unlock()
	return true
}

// mouseSigLocked snapshots the mouse event/format bits; a change forgets the last cell.
func (s *Surface) mouseSigLocked() {
	m := s.term.Mode() & (crosswords.ModeMouse | crosswords.ModeSgrMouse | crosswords.ModeUtf8Mouse | crosswords.ModeUrxvtMouse)
	if m != s.mouseSig {
		s.mouseSig = m
		s.mouseCellValid = false
	}
}

// mouseCellRepeatLocked reports whether col,row is the last cell already written.
func (s *Surface) mouseCellRepeatLocked(col, row uint16) bool {
	s.mouseSigLocked()
	return s.mouseCellValid && s.mouseCol == col && s.mouseRow == row
}

// setMouseCellLocked records the cell of the report just written.
func (s *Surface) setMouseCellLocked(col, row uint16) {
	s.mouseCol, s.mouseRow = col, row
	s.mouseCellValid = true
}

// mouseReport encodes one report into buf[:0] (caller scratch); SGR form when asked, else X10.
func mouseReport(buf []byte, button uint8, col, row uint16, pressed, sgr, utf8, urxvt bool) []byte {
	// x,y are 1-based, saturating at maxuint16.
	x, y := col, row
	if x < 65535 {
		x++
	}
	if y < 65535 {
		y++
	}
	if sgr {
		end := byte('M')
		if !pressed {
			end = 'm'
		}
		buf = append(buf, 0x1b, '[', '<')
		buf = strconv.AppendUint(buf, uint64(button), 10)
		buf = append(buf, ';')
		buf = strconv.AppendUint(buf, uint64(x), 10)
		buf = append(buf, ';')
		buf = strconv.AppendUint(buf, uint64(y), 10)
		buf = append(buf, end)
		return buf
	}
	if urxvt {
		// urxvt 1015: decimal 1-based coords, no `<` prefix; release ORs 3 into the button (no `m` variant).
		encoded := button
		if !pressed {
			encoded = button | 3
		}
		buf = append(buf, 0x1b, '[')
		buf = strconv.AppendUint(buf, uint64(encoded), 10)
		buf = append(buf, ';')
		buf = strconv.AppendUint(buf, uint64(x), 10)
		buf = append(buf, ';')
		buf = strconv.AppendUint(buf, uint64(y), 10)
		buf = append(buf, 'M')
		return buf
	}
	// X10/normal: no release code — the button field collapses to 3; modifier bits stay.
	encoded := button
	if !pressed {
		encoded = button | 3
	}
	out := append(buf, 0x1b, '[', 'M', uint8(min(int(' ')+int(encoded), 255)))
	for _, value := range [2]uint16{x, y} {
		switch {
		case utf8 && value >= 95:
			// UTF-8 encoding for the extended range (deprecated mode 1005); encode the scalar faithfully.
			cp := uint32(' ') + uint32(value)
			var tmp [4]byte
			n := utf8enc.EncodeRune(tmp[:], rune(cp))
			out = append(out, tmp[:n]...)
		default:
			v := min(value, 223)
			out = append(out, uint8(min(int(' ')+int(v), 255)))
		}
	}
	return out
}

// SelectionBegin starts a drag selection at viewport (col, viewportLine).
func (s *Surface) SelectionBegin(viewportLine, col int, kind SelectionKind, side Side) {
	s.mu.Lock()
	defer s.mu.Unlock()
	offset := s.term.Grid().DisplayOffset()
	gl := grid.Line(int32(viewportLine - offset))
	gc := grid.Column(col)
	pos := grid.NewPos(gl, gc)
	s.term.SetSelection(crosswords.NewSelection(kind.toSelectionType(), pos, side))
	s.term.MarkFullyDamaged()
}

// SelectionUpdate moves the drag's end to (viewportLine, col) on `side`; no-op when no selection is active.
func (s *Surface) SelectionUpdate(viewportLine, col int, side Side) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sel := s.term.Selection()
	if sel == nil {
		return
	}
	offset := s.term.Grid().DisplayOffset()
	gl := grid.Line(int32(viewportLine - offset))
	gc := grid.Column(col)
	pos := grid.NewPos(gl, gc)
	sel.Update(pos, side)
	// IncludeAll makes every simple selection cover both endpoint cells (no cell-half aiming).
	if sel.Ty == crosswords.SelectionSimple {
		sel.IncludeAll()
	}
	s.term.MarkFullyDamaged()
}

// Wide-glyph selection atomicity (spacer snapping, end clamping) lives in crosswords.Selection.toRange.

// SelectionClear drops the current selection; no-op (and no damage) when none is active.
func (s *Surface) SelectionClear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.term.Selection() == nil {
		return
	}
	s.term.ClearSelection()
	s.term.MarkFullyDamaged()
}

// ModeBits summarizes embedder-relevant modes: 1 mouse, 2 app cursor, 4 alt screen, 8 bracketed paste.
func (s *Surface) ModeBits() uint32 {
	if s.reent.detect("ModeBits") {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.term.Mode()
	var bits uint32
	if m&crosswords.ModeMouse != 0 {
		bits |= 1
	}
	if m.Has(crosswords.ModeAppCursor) {
		bits |= 1 << 1
	}
	if m.Has(crosswords.ModeAltScreen) {
		bits |= 1 << 2
	}
	if m.Has(crosswords.ModeBracketedPaste) {
		bits |= 1 << 3
	}
	return bits
}

// FocusReport returns the focus-in/out sequence when DEC ?1004 is armed; nil when not.
func (s *Surface) FocusReport(focused bool) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.term.Mode().Has(crosswords.ModeFocusInOut) {
		return nil
	}
	if focused {
		return []byte("\x1b[I")
	}
	return []byte("\x1b[O")
}

// SetAltIsMeta configures whether Alt prefixes ESC (meta); defaults true.
func (s *Surface) SetAltIsMeta(enabled bool) { s.altIsMeta.Store(enabled) }

// AltIsMeta reports whether Alt acts as meta.
func (s *Surface) AltIsMeta() bool { return s.altIsMeta.Load() }

// SetWin32InputTrust declares whether the child may enable win32 input via ?9001.
func (s *Surface) SetWin32InputTrust(trusted bool) { s.trustWin32.Store(trusted) }

// Win32Input reports whether win32-input-mode is trusted and enabled; takes Surface.mu.
func (s *Surface) Win32Input() bool {
	if !s.trustWin32.Load() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Mode().Has(crosswords.ModeWin32Input)
}

// SetColorResolver installs the OSC 4/10..12 fallback resolver; pure read, fires under the lock.
func (s *Surface) SetColorResolver(r func(int) *crosswords.ColorRGB) {
	if r == nil {
		s.colorResolver.Store(nil)
		return
	}
	s.colorResolver.Store(&r)
}

// SetSpecialColorResolver installs the OSC 5/13..19 fallback resolver; same pure-read contract.
func (s *Surface) SetSpecialColorResolver(r func(crosswords.SpecialColor) *crosswords.ColorRGB) {
	if r == nil {
		s.specialColorResolver.Store(nil)
		return
	}
	s.specialColorResolver.Store(&r)
}

// SetClipboardLoader installs the OSC 52 load callback; runs unlocked, must not re-enter the Surface.
func (s *Surface) SetClipboardLoader(f func(crosswords.ClipboardKind) string) {
	if f == nil {
		s.clipboardLoader.Store(nil)
		return
	}
	s.clipboardLoader.Store(&f)
}

// SetKittyClipboardReader installs the OSC 5522 read callback; nil → EPERM.
func (s *Surface) SetKittyClipboardReader(f func(crosswords.KittyClipReadRequest) crosswords.KittyClipReadReply) {
	if f == nil {
		s.kittyClipReader.Store(nil)
		return
	}
	s.kittyClipReader.Store(&f)
}

// SetKittyClipboardWriter installs the OSC 5522 commit callback; nil → EPERM.
func (s *Surface) SetKittyClipboardWriter(f func(crosswords.KittyClipWriteRequest) crosswords.KittyClipStatus) {
	if f == nil {
		s.kittyClipWriter.Store(nil)
		return
	}
	s.kittyClipWriter.Store(&f)
}

// SetColorScheme feeds dark/light (kitty 2031); only an armed and changed scheme reports.
func (s *Surface) SetColorScheme(dark bool) {
	s.lockedAdvanceReplies(func() {
		s.term.SetColorScheme(dark)
	})
}

// SetTerminfoName installs the TERM value XTGETTCAP's "TN" reports; call once at surface birth.
func (s *Surface) SetTerminfoName(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetTerminfoName(name)
}

// SetProgramResumeToken arms OSC 7577 for this surface: the per-PTY resume
// token ("" = feature off). Call once at birth, alongside SetTerminfoName.
func (s *Surface) SetProgramResumeToken(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetProgramResume(token, nil)
}

// SetGlyphSystemProbe installs the Glyph Protocol q coverage probe; pure cmap read, fires under the lock.
func (s *Surface) SetGlyphSystemProbe(f func(rune) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetGlyphSystemProbe(f)
}

// HistorySize returns the lines currently held in scrollback; search coordinates are ring-relative.
func (s *Surface) HistorySize() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Grid().HistorySize()
}

// SearchEpoch changes whenever scroll or reflow renumbers grid lines, invalidating match tables.
func (s *Surface) SearchEpoch() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.searchEpochLocked()
}

// searchEpochLocked is the epoch mix, called with mu held.
func (s *Surface) searchEpochLocked() uint64 {
	g := s.term.Grid()
	h := uint64(14695981039346656037)
	mix := func(v uint64) { h ^= v; h *= 1099511628211 }
	mix(g.LinesEvicted())
	mix(uint64(g.HistorySize()))
	mix(uint64(g.Columns()))
	mix(g.RowMoveGen())
	if h == 0 {
		h = 1
	}
	return h
}

// Dims returns the applied (cols, rows) in one locked read; the RenderState mirror lags a frame behind.
func (s *Surface) Dims() (cols, rows int) {
	if s.reent.detect("Dims") {
		return 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	return g.Columns(), g.ScreenLines()
}

// GridMatch is one Ctrl+F hit on a logical line (negative Line is scrollback); EndLine equals Line unless soft-wrapped.
type GridMatch struct {
	Line     int32
	StartCol uint16
	EndLine  int32
	EndCol   uint16
	// endSet marks EndLine as authoritative; false leaves a legacy zero value meaning "same line".
	endSet bool
}

// LastLine is EndLine, clamped up to Line so zero-value single-row matches stay valid.
func (m GridMatch) LastLine() int32 {
	if m.endSet || m.EndLine != 0 {
		if m.EndLine < m.Line {
			return m.Line
		}
		return m.EndLine
	}
	return m.Line
}

// SegmentAt returns the match's inclusive column span on line, clipped to columns; ok is false off the match.
func (m GridMatch) SegmentAt(line int32, columns int) (start, end uint16, ok bool) {
	if columns <= 0 || line < m.Line || line > m.LastLine() {
		return 0, 0, false
	}
	if line == m.Line {
		start = m.StartCol
	}
	end = uint16(columns - 1)
	if line == m.LastLine() {
		end = m.EndCol
	}
	if int(start) >= columns {
		return 0, 0, false
	}
	if int(end) >= columns {
		end = uint16(columns - 1)
	}
	if end < start {
		end = start
	}
	return start, end, true
}

// SearchOptions tunes [Surface.SearchGrid]; Regex falls back to literal on compile failure.
type SearchOptions struct {
	Regex         bool
	CaseSensitive bool
}

// CommandMark is one command-start row from OSC 133/633 prompt markers,
// in grid Line coordinates (negative values are scrollback).
type CommandMark struct {
	Line        int32
	CommandLine string
	ExitCode    int
}

// CommandMarks scans the buffer for prompt-start rows in line order
// (oldest first); continuation rows are skipped.
func (s *Surface) CommandMarks() []CommandMark {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	var out []CommandMark
	for l := g.TopmostLine(); l <= g.BottommostLine(); l++ {
		row := g.Row(l)
		if row.SemanticPrompt != grid.SemanticPromptPrompt {
			continue
		}
		out = append(out, CommandMark{Line: int32(l), CommandLine: row.CommandLine, ExitCode: row.CommandExitCode})
	}
	return out
}

// SearchGrid scans the full grid for `query` (spacers skipped); runs under [Surface.mu].
func (s *Surface) SearchGrid(query string, opts SearchOptions) []GridMatch {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanGrid(query, opts)
}

// SearchGridStamped takes the scan + epoch in ONE locked read, avoiding the scan/stamp TOCTOU.
func (s *Surface) SearchGridStamped(query string, opts SearchOptions) ([]GridMatch, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanGrid(query, opts), s.searchEpochLocked()
}

// SearchLineRange returns the live line span in one locked read; spent grid reports bot < top.
func (s *Surface) SearchLineRange() (top, bot int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	return int32(g.TopmostLine()), int32(g.BottommostLine())
}

// SearchGridSlice scans at most rows physical lines from from, never splitting a wrapped logical line, and returns the epoch under the same lock.
func (s *Surface) SearchGridSlice(query string, opts SearchOptions, from int32, rows int) (matches []GridMatch, next int32, done bool, epoch uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	epoch = s.searchEpochLocked()
	if rows < 1 {
		rows = 1 // a degenerate budget still advances one line (the crawl's progress guarantee)
	}
	g := s.term.Grid()
	top, bot := int32(g.TopmostLine()), int32(g.BottommostLine())
	from = max(from, top)
	if from > bot {
		return nil, bot + 1, true, epoch
	}
	start := from
	if from > top && lineContinuesFromPrev(g, grid.Line(from)) {
		start = int32(logicalLineEnd(g, grid.Line(from), grid.Line(bot))) + 1
	}
	to := min(from+int32(rows)-1, bot)
	if start > to {
		next = min(int32(logicalLineEnd(g, grid.Line(to), grid.Line(bot)))+1, bot+1)
		return nil, next, next > bot, epoch
	}
	end := int32(logicalLineEnd(g, grid.Line(to), grid.Line(bot)))
	next = min(end+1, bot+1)
	return s.scanGridRange(query, opts, start, end), next, next > bot, epoch
}

// scanGrid is SearchGrid's core, called with mu held (searchReFor's memo also expects the lock).
func (s *Surface) scanGrid(query string, opts SearchOptions) []GridMatch {
	g := s.term.Grid()
	return s.scanGridRange(query, opts, int32(g.TopmostLine()), int32(g.BottommostLine()))
}

// searchPos is one kept rune's physical position inside a logical line.
type searchPos struct {
	line int32
	col  int
}

// scanGridRange is the scan core over [from, to] under mu; each soft-wrapped group is one logical line spanning physical rows.
func (s *Surface) scanGridRange(query string, opts SearchOptions, from, to int32) []GridMatch {
	if query == "" {
		return nil
	}
	g := s.term.Grid()
	bot := int32(g.BottommostLine())
	from = max(from, int32(g.TopmostLine()))
	to = min(to, bot)
	if from > to {
		return nil
	}
	re := s.searchReFor(query, opts)
	caseFold := !opts.CaseSensitive && re == nil
	literalNeedle := query
	if caseFold {
		literalNeedle = strings.ToLower(query)
	}
	needle := []byte(literalNeedle)
	n := len(needle)

	var hits []GridMatch
	var buf []byte      // logical-line search text (UTF-8; case-folded for the literal path), reused
	var pos []searchPos // reused per line; buf rune i ↔ pos[i]
	var byteOffs []int  // per-rune start byte in buf (rune-aligned), reused
	var spans [][2]int  // per-match byte spans, reused
	for line := from; line <= to; {
		endLine := int32(logicalLineEnd(g, grid.Line(line), grid.Line(bot)))
		buf = buf[:0]
		pos = pos[:0]
		byteOffs = byteOffs[:0]
		for l := line; l <= endLine; l++ {
			row := g.Row(grid.Line(l))
			if row == nil {
				continue
			}
			hi := len(row.Inner) - 1
			if l < endLine {
				// Padding before a wrap is not text; trimming it keeps the join contiguous.
				for hi >= 0 && row.At(grid.Column(hi)).Char() == 0 {
					hi--
				}
			}
			for c := 0; c <= hi; c++ {
				cell := row.At(grid.Column(c))
				if cell.IsSpacer() || cell.IsLeadingSpacer() {
					continue
				}
				byteOffs = append(byteOffs, len(buf))
				if caseFold {
					buf = utf8enc.AppendRune(buf, foldLower(cell.Char()))
				} else {
					// utf8enc.AppendRune encodes an out-of-range rune as U+FFFD, like the string(runes) form.
					buf = utf8enc.AppendRune(buf, cell.Char())
				}
				pos = append(pos, searchPos{line: l, col: c})
			}
		}

		// spans: per-match [startByte, endByte) into buf.
		spans = spans[:0]
		switch {
		case re != nil:
			// FindAllIndex is FindAllStringIndex's []byte form — same spans, no string materialization of buf.
			for _, m := range re.FindAllIndex(buf, -1) {
				spans = append(spans, [2]int{m[0], m[1]})
			}
		case n > 0:
			off := 0
			for off <= len(buf)-n {
				idx := bytes.Index(buf[off:], needle)
				if idx < 0 {
					break
				}
				idx += off
				spans = append(spans, [2]int{idx, idx + n})
				off = idx + n
			}
		}

		for _, sp := range spans {
			startR := runeIndexAtByte(byteOffs, sp[0])
			lastR := runeIndexAtByte(byteOffs, sp[1]-1) // inclusive last matched byte
			if startR < 0 || lastR < 0 {
				continue
			}
			if startR >= len(pos) || lastR >= len(pos) {
				continue
			}
			first, last := pos[startR], pos[lastR]
			end := last.col
			// A match ending on a wide lead reports through its spacer; consumers count full cells.
			if row := g.Row(grid.Line(last.line)); row != nil && end+1 < row.Len() && row.At(grid.Column(end)).IsWide() {
				end++
			}
			hits = append(hits, GridMatch{
				Line:     first.line,
				StartCol: uint16(first.col),
				EndLine:  last.line,
				EndCol:   uint16(end),
				endSet:   true,
			})
		}
		line = endLine + 1
	}
	return hits
}

// lineWraps reports whether line's last cell carries the soft-wrap continuation marker.
func lineWraps(g *grid.Grid, line grid.Line) bool {
	row := g.Row(line)
	if row == nil || row.Len() == 0 {
		return false
	}
	col := row.Len() - 1
	if last := int(g.LastColumn()); col > last {
		col = last
	}
	return row.At(grid.Column(col)).WrapLine()
}

// lineContinuesFromPrev reports whether line starts inside the logical line above it.
func lineContinuesFromPrev(g *grid.Grid, line grid.Line) bool {
	return line > g.TopmostLine() && lineWraps(g, line-1)
}

// logicalLineEnd walks the soft-wrap chain from line, stopping at ceil.
func logicalLineEnd(g *grid.Grid, line, ceil grid.Line) grid.Line {
	for line < ceil && lineWraps(g, line) {
		line++
	}
	return line
}

// searchReFor compiles `query` per SearchOptions, memoizing the last pattern and failures.
func (s *Surface) searchReFor(query string, opts SearchOptions) *regexp.Regexp {
	if !opts.Regex {
		return nil
	}
	pat := query
	if !opts.CaseSensitive {
		pat = "(?i)" + pat
	}
	if s.searchReKey == pat {
		return s.searchReMemo
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		re = nil // memoize the failure too (fall back to the literal path)
	}
	s.searchReKey, s.searchReMemo = pat, re
	return re
}

// foldLower is the literal path's per-rune fold, byte-identical to strings.ToLower of the row.
func foldLower(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + ('a' - 'A')
	}
	return unicode.ToLower(r)
}

// runeIndexAtByte returns the rune index covering byte b in offs; maps match bytes to cell columns.
func runeIndexAtByte(offs []int, b int) int {
	if len(offs) == 0 || b < 0 {
		return -1
	}
	// sort.SearchInts returns the smallest i with offs[i] >= b.
	i := sort.SearchInts(offs, b)
	if i < len(offs) && offs[i] == b {
		return i
	}
	if i > 0 {
		return i - 1
	}
	return 0
}

// ViewportStripe snapshots (displayOffset, screenLines) in one lock for search-tint mapping.
func (s *Surface) ViewportStripe() (off, screenLines int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	return g.DisplayOffset(), g.ScreenLines()
}

// ViewportRowFor maps a grid Line to its viewport row; off-screen returns visible=false.
func (s *Surface) ViewportRowFor(line int32) (row int, visible bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	v := int(line) + g.DisplayOffset()
	if v < 0 || v >= g.ScreenLines() {
		return 0, false
	}
	return v, true
}

// ScrollToLine scrolls the viewport so `line` lands centered; clamped, no-op when already there.
func (s *Surface) ScrollToLine(line int32) {
	var delta int
	s.mu.Lock()
	g := s.term.Grid()
	screen := g.ScreenLines()
	anchor := screen / 2
	if screen > 0 {
		anchor = (screen - 1) / 2
	}
	want := min(max(anchor-int(line), 0), g.HistorySize())
	delta = want - g.DisplayOffset()
	s.mu.Unlock()
	if delta != 0 {
		s.Scroll(delta)
	}
}

// ScrollToOffset scrolls to an absolute scrollback offset (0 = live bottom); clamped.
func (s *Surface) ScrollToOffset(offset int) {
	var delta int
	s.mu.Lock()
	g := s.term.Grid()
	want := min(max(offset, 0), g.HistorySize())
	delta = want - g.DisplayOffset()
	s.mu.Unlock()
	if delta != 0 {
		s.Scroll(delta)
	}
}

// NewRenderState builds a [RenderState] tied to this surface.
func (s *Surface) NewRenderState() *RenderState {
	// Takes no lock to bail from; the hang lands in RenderState.Update, so this is log-only.
	s.reent.detect("NewRenderState")
	return NewRenderState(s)
}

// StateSnapshot serializes the full buffer and terminal modes as a VT replay blob.
func (s *Surface) StateSnapshot() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.FormatState()
}

// ParserAtGround reports whether the terminal parser is between sequences, so a byte stream can resume from here.
func (s *Surface) ParserAtGround() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.ParserAtGround()
}

// StateSnapshotAtGround returns the state dump and grid size only on a clean parser boundary; a buffered synchronized-update tail is appended so the receiver resumes from the same bytes.
func (s *Surface) StateSnapshotAtGround() (blob []byte, cols, rows int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.term.ParserAtGround() {
		return nil, 0, 0, false
	}
	blob = s.term.FormatState()
	blob = append(blob, s.term.SyncTail()...)
	g := s.term.Grid()
	return blob, g.Columns(), g.ScreenLines(), true
}

// StateSnapshotBinary returns the revisioned binary state at any parser boundary; false means the
// state carries a transient accumulation (mid-sixel, chunked kitty) or a pending sequence the
// encoder cannot reproduce. Completed graphics are included.
func (s *Surface) StateSnapshotBinary() ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.EncodeStateBinary()
}

// StateSnapshotBinarySplit also returns the prefix length that ends after the active screen rows.
func (s *Surface) StateSnapshotBinarySplit() ([]byte, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.EncodeStateBinarySplit()
}

// ApplyStateBinary installs a binary state snapshot into a fresh emulator.
func (s *Surface) ApplyStateBinary(blob []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.ApplyStateBinary(blob)
}

// ApplyStateBinaryScreen installs only the visible screen and parser state from a binary snapshot;
// the receiver can paint before the scrollback restore completes.
func (s *Surface) ApplyStateBinaryScreen(blob []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.ApplyStateBinaryScreen(blob)
}

// ApplyStateBinaryScreenPrefix installs the active screen from a split snapshot prefix.
func (s *Surface) ApplyStateBinaryScreenPrefix(blob []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.ApplyStateBinaryScreenPrefix(blob)
}

// Key encodes a key event against terminal state and sends via [Write]; true = consumed.
func (s *Surface) Key(ev *KeyEvent) bool {
	if ev == nil {
		return false
	}
	ctx := s.encodeContext()
	bytes := Encode(ev, &ctx)
	if len(bytes) == 0 {
		return false
	}
	s.Write(bytes)
	return true
}

// encodeContext snapshots the key-encoder state from the live Crosswords under the lock.
func (s *Surface) encodeContext() EncodeContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.term.Mode()
	level, hasOtherKeys := s.term.ModifyOtherKeys()
	return EncodeContext{
		AppCursor:       m.Has(crosswords.ModeAppCursor),
		Kitty:           kittyFlagsFromMode(m),
		ModifyOtherKeys: level,
		HasOtherKeys:    hasOtherKeys,
		AltIsMeta:       s.altIsMeta.Load(),
		Win32Input:      s.trustWin32.Load() && m.Has(crosswords.ModeWin32Input),
	}
}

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

// OnMouseShiftCapture fans XTSHIFTESCAPE; the surface also stores it for pointer paths.
func (l surfaceDelegateListener) OnMouseShiftCapture(on bool) {
	l.s.mouseShiftCapture.Store(on)
	l.s.delegate.Action(l.s.id, MouseShiftCaptureAction{On: on})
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
	l.s.replyOps = append(l.s.replyOps, pendingHostOp{kind: kind, text: text})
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
