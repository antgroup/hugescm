package vt

import (
	"bytes"
	"io"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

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
	reent     reentWatch // SEROW_VT_LOCK_DEBUG holder witness; guarded entries bail before locking
	mu        surfaceMutex
	term      *crosswords.Crosswords
	out       io.Writer
	altIsMeta atomic.Bool
	// trustWin32 lets the child's ?9001 enable win32 input records; hosts set it.
	trustWin32 atomic.Bool
	// copyVisibleOnly omits SGR 8 concealed cells from SelectionText.
	copyVisibleOnly atomic.Bool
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
	// epoch anchors lastInputAge on the monotonic clock so wall-clock steps cannot skew the idle gate.
	epoch time.Time
	// lastInputAge is the monotonic nanoseconds since epoch of the last Inject (0 = never).
	lastInputAge atomic.Int64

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

	// shellStatus is the OSC 133 shell activity/result snapshot (shell_status.go); under mu.
	shellStatus ShellStatus

	// replyAcc is one Advance's reply stream; replyOps its deferred host ops in ask order.
	replyAcc []byte
	replyOps []pendingHostOp
	// keyEncodeMu guards keyEncodeBuf, the transient key-encoding scratch Key hands to the output delegate.
	keyEncodeMu  sync.Mutex
	keyEncodeBuf []byte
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
	// transferOp carries OSC 5113 Ask/Done actions deferred past the lock.
	transferOp bool
	transfer   crosswords.TransferAction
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

// Runs advance under the lock; spooled reply bytes and host ops replay after unlock, transfer batches repeat until drained.
func (s *Surface) lockedAdvanceReplies(advance func()) {
	first := true
	for {
		acc, ops, more := func() (acc []byte, ops []pendingHostOp, more bool) {
			s.mu.Lock()
			// Deferred last ⇒ runs first: restore the writer and hand the scratch slices off while the lock is still held.
			defer s.mu.Unlock()
			defer s.term.SetPTYWriter(s.out)
			// Registered last ⇒ runs first; the hold stamp ends at the true release edge.
			defer lockHoldAt("surface.advance")()
			s.replyAcc = s.replyAcc[:0]
			s.replyOps = s.replyOps[:0]
			s.term.SetPTYWriter(replySink{s})
			if first {
				advance()
			} else {
				s.term.PollTransfers()
			}
			more = s.term.TransfersPending()
			acc, s.replyAcc = s.replyAcc, nil
			ops, s.replyOps = s.replyOps, nil
			return acc, ops, more
		}()
		s.flushAdvanceReplies(acc, ops)
		if !more {
			return
		}
		first = false
	}
}

func (s *Surface) flushAdvanceReplies(acc []byte, ops []pendingHostOp) {
	pos := 0
	for _, op := range ops {
		if op.transferOp {
			if op.at > pos {
				_, _ = s.out.Write(acc[pos:op.at])
			}
			s.dispatchTransferAction(op.transfer)
			pos = op.at
			continue
		}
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
			if op.at > pos {
				_, _ = s.out.Write(acc[pos:op.at])
				pos = op.at
			}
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

func (s *Surface) dispatchTransferAction(action crosswords.TransferAction) {
	switch a := action.(type) {
	case crosswords.TransferAsk:
		s.delegate.Action(s.id, TransferAskAction{Request: a.Request})
	case crosswords.TransferDone:
		s.delegate.Action(s.id, TransferDoneAction{ID: a.ID, OK: a.OK})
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
	if s.reent.detect("NotificationClosed") {
		return
	}
	s.ptyReplyLocked(func() { s.term.NotificationClosed(id) })
}

// NotificationClosedUntracked reports a dismissed notification with the untracked marker.
func (s *Surface) NotificationClosedUntracked(id string) {
	if s.reent.detect("NotificationClosedUntracked") {
		return
	}
	s.ptyReplyLocked(func() { s.term.NotificationClosedUntracked(id) })
}

// ActivateNotification reports a notification activation; button 0 means the notification itself.
func (s *Surface) ActivateNotification(id string, button int) bool {
	if s.reent.detect("ActivateNotification") {
		return false
	}
	ok := false
	out := s.runReplyLocked(func() { ok = s.term.ActivateNotification(id, button) })
	_, _ = s.out.Write(out)
	return ok
}

// SetNotifySupport installs the platform notification capabilities for OSC 99 p=? replies.
func (s *Surface) SetNotifySupport(support NotifySupport) {
	if s.reent.detect("SetNotifySupport") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetNotifySupport(support)
}

// EnableTransfers toggles OSC 5113 file transfer handling (default off); disabling cancels live sessions and cleans temp files.
func (s *Surface) EnableTransfers(enable bool) {
	if s.reent.detect("EnableTransfers") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetFileTransfersEnabled(enable)
}

// SetTransferHome sets the directory relative transfer paths resolve against.
func (s *Surface) SetTransferHome(home string) {
	if s.reent.detect("SetTransferHome") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetFileTransferHome(home)
}

// SetTransferBypassPassword sets the sha256 bypass password; empty disables bypass.
func (s *Surface) SetTransferBypassPassword(password string) {
	if s.reent.detect("SetTransferBypassPassword") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetFileTransferBypassPassword(password)
}

// AnswerTransfer applies a host permission answer; the returned bytes are the replies to write to the program.
func (s *Surface) AnswerTransfer(id string, allow bool) []byte {
	if s.reent.detect("AnswerTransfer") {
		return nil
	}
	var out []byte
	var others []crosswords.TransferAction
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, action := range s.term.AnswerTransfer(id, allow) {
			if reply, ok := action.(crosswords.TransferReply); ok {
				out = append(out, reply.Bytes...)
			} else {
				others = append(others, action)
			}
		}
	}()
	for _, action := range others {
		s.dispatchTransferAction(action)
	}
	return out
}

// FlushSync flushes a still-buffered ?2026 frame at EOF/error, or the last frame never parses.
func (s *Surface) FlushSync() {
	if s.reent.detect("FlushSync") {
		return
	}
	s.lockedAdvanceReplies(func() {
		if _, pending := s.term.SyncTimeout(); pending {
			s.term.StopSync()
		}
	})
}

// SyncPending reports a buffered ?2026 frame and its deadline for the host flush timer.
func (s *Surface) SyncPending() (deadline time.Time, pending bool) {
	if s.reent.detect("SyncPending") {
		return time.Time{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.SyncTimeout()
}

// Advances each kitty animation one frame; true = pixels changed; `now` is the caller's clock.
func (s *Surface) AdvanceAnimations(now time.Time) bool {
	if s.reent.detect("AdvanceAnimations") {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.KittyAnimationAdvance(now)
}

// NextAnimationDue reports the next animation deadline and whether any is live; the ticker's gate.
func (s *Surface) NextAnimationDue() (time.Time, bool) {
	if s.reent.detect("NextAnimationDue") {
		return time.Time{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.KittyAnimationDue(time.Now())
}

// ID returns the Surface's stable identifier (the engine-assigned SurfaceID).
func (s *Surface) ID() SurfaceID { return s.id }

// ResetGen counts RIS resets on this surface.
func (s *Surface) ResetGen() uint64 {
	if s.reent.detect("ResetGen") {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.ResetGen()
}

// ShellStatus returns the last OSC 133 shell activity/result snapshot.
func (s *Surface) ShellStatus() ShellStatus {
	if s.reent.detect("ShellStatus") {
		return zeroOf[ShellStatus]()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shellStatus
}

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
		epoch:    time.Now(),
	}
	s.mu.watch = &s.reent
	// Terminals default alt to meta (prefix with ESC); the host may override.
	s.altIsMeta.Store(true)
	s.copyVisibleOnly.Store(desc.CopyVisibleOnly)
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

// Write sends bytes to the child; it first snaps to the live screen and drops
// any selection. In LNM (mode 20) a lone CR goes out as CR LF, as xterm's
// Return key and rio's writer do.
func (s *Surface) Write(bytes []byte) {
	if s.reent.detect("Write") {
		return
	}
	if len(bytes) == 0 {
		return
	}
	s.SnapToLiveScreen()
	s.mu.Lock()
	lnm := s.term.Mode().Has(crosswords.ModeLineFeedNewLine)
	s.mu.Unlock()
	if lnm {
		bytes = expandLoneCR(bytes)
	}
	_, _ = s.out.Write(bytes)
}

// expandLoneCR inserts LF after CR bytes not already followed by LF.
func expandLoneCR(in []byte) []byte {
	hasCR := slices.Contains(in, '\r')
	if !hasCR {
		return in
	}
	out := make([]byte, 0, len(in)+8)
	for i, b := range in {
		out = append(out, b)
		if b == '\r' && (i+1 >= len(in) || in[i+1] != '\n') {
			out = append(out, '\n')
		}
	}
	return out
}

// SnapToLiveScreen returns to the live screen and drops a live selection; flags full damage.
func (s *Surface) SnapToLiveScreen() {
	if s.reent.detect("SnapToLiveScreen") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	if g.DisplayOffset() != 0 {
		g.ScrollDisplayBottom()
		s.term.MarkFullyDamaged()
	}
	if s.term.Selection() != nil {
		s.term.ClearSelection()
	}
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

// Paste encodes text like xterm and sends it as a mode-5522 paste event,
// bracketed paste, or plain bytes: control bytes become spaces in either
// paste mode, and an unbracketed LF becomes CR.
func (s *Surface) Paste(text string) {
	if s.reent.detect("Paste") {
		return
	}
	pasteEvents, bracketed := false, false
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		pasteEvents = s.term.Mode().Has(crosswords.ModePasteEvents)
		bracketed = s.term.Mode().Has(crosswords.ModeBracketedPaste)
	}()
	if pasteEvents {
		ok, err := s.SendPasteEvent(crosswords.KittyClipStandard, []crosswords.KittyClipContent{
			{Mime: "text/plain", Data: []byte(EncodePaste(text, false))},
		})
		if err == nil && ok {
			return
		}
	}
	if bracketed {
		safe := EncodePaste(text, true)
		wrapped := make([]byte, 0, len(safe)+len("\x1b[200~")+len("\x1b[201~"))
		wrapped = append(wrapped, "\x1b[200~"...)
		wrapped = append(wrapped, safe...)
		wrapped = append(wrapped, "\x1b[201~"...)
		s.Write(wrapped)
		return
	}
	s.Write([]byte(EncodePaste(text, false)))
}

// pasteStrip: hazard control bytes replaced with a space in both paste modes.
const pasteStrip = "\x00\x08\x05\x04\x1b\x7f\x03\x1c\x15\x1a\x11\x13\x17\x16\x12\x0f"

var pasteStripTable = func() [256]bool {
	var t [256]bool
	for i := range len(pasteStrip) {
		t[pasteStrip[i]] = true
	}
	return t
}()

// EncodePaste returns the bytes an xterm paste sends for text: dangerous
// control bytes become spaces; bracketed keeps line endings, otherwise LF
// becomes CR (so CRLF is two CRs). UTF-8 bytes above ASCII are untouched.
func EncodePaste(text string, bracketed bool) string {
	needsChange := false
	for i := 0; i < len(text); i++ {
		b := text[i]
		if pasteStripTable[b] || (!bracketed && b == '\n') {
			needsChange = true
			break
		}
	}
	if !needsChange {
		return text
	}
	buf := []byte(text)
	if bracketed {
		for i := range buf {
			if pasteStripTable[buf[i]] {
				buf[i] = ' '
			}
		}
	} else {
		for i := range buf {
			switch {
			case pasteStripTable[buf[i]]:
				buf[i] = ' '
			case buf[i] == '\n':
				buf[i] = '\r'
			}
		}
	}
	return string(buf)
}

// PasteNormal is the unbracketed xterm paste encoding.
func PasteNormal(text string) string { return EncodePaste(text, false) }

// injectChunkCap bounds one locked Advance so a huge paste parses in ≤64KiB slices.
const injectChunkCap = 64 << 10

// Inject feeds child bytes chunked; kitty predecode runs off-lock. Wakeup fires after unlock.
func (s *Surface) Inject(b []byte) {
	if len(b) == 0 {
		return
	}
	s.stampInput()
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
	s.stampInput()
	s.delegate.Wakeup(s.id)
}

// SetReplica marks the surface as a host-replayed copy whose resizes skip shell prompt-redraw blanking.
func (s *Surface) SetReplica(on bool) {
	if s.reent.detect("SetReplica") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetReplica(on)
}

// resizeLocked applies a host resize with [Surface.mu] held and returns the mode 2048 report to write after unlock.
func (s *Surface) resizeLocked(cols, rows, pixelWidth, pixelHeight uint16) []byte {
	colsN, rowsN := max(int(cols), 1), max(int(rows), 1)
	if uint64(colsN)*uint64(rowsN) > maxSurfaceCells {
		return nil
	}
	if allowed := int(maxSurfaceCells/uint64(colsN)) - rowsN; s.term.MaxHistorySize() > allowed {
		s.term.TrimHistoryTo(allowed)
	}
	// A console buffer wider than the window keeps its parked columns; reflowing the primary
	// screen would fold them away instead of surfacing them at the same buffer coordinates.
	main := s.term.PageGrid(grid.PageMain)
	if p, ok := s.console[grid.PageMain]; (ok && p.cols > int(cols)) || main.HasRightOverflow() {
		s.term.SetSizeMainReflow(int(rows), int(cols), false)
	} else {
		s.term.SetSize(int(rows), int(cols))
	}
	s.term.SetViewPixels(float64(pixelWidth), float64(pixelHeight))
	return s.cellReportLocked()
}

// Resize is a host resize; non-zero pixel sizes update the logical viewport geometry, and the mode 2048 report writes after unlock (Output re-enters the lock).
func (s *Surface) Resize(cols, rows, pixelWidth, pixelHeight uint16) {
	if s.reent.detect("Resize") {
		return
	}
	var report []byte
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		report = s.resizeLocked(cols, rows, pixelWidth, pixelHeight)
	}()
	if len(report) > 0 {
		_, _ = s.out.Write(report)
	}
	s.delegate.Wakeup(s.id)
}

// SetCellSize re-feeds cell geometry; zero cell dims disable the image cursor advance.
func (s *Surface) SetCellSize(cellW, cellH, viewW, viewH, scale float64) {
	if s.reent.detect("SetCellSize") {
		return
	}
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

// SetCursorShape applies a cursor glyph live, and makes it the default
// DECSCUSR 0 resets to. A running program may override it afterwards.
func (s *Surface) SetCursorShape(shape CursorShape) {
	if s.reent.detect("SetCursorShape") {
		return
	}
	s.mu.Lock()
	s.term.SetCursorShape(shape)
	s.mu.Unlock()
}

// cellReportLocked builds the armed mode 2048 report; an unchanged report returns nil. Lock held.
func (s *Surface) cellReportLocked() []byte {
	report := s.term.SizeReport2048()
	if report == nil {
		s.last2048 = nil
		return nil
	}
	if bytes.Equal(report, s.last2048) {
		return nil
	}
	s.last2048 = report
	return report
}

// CompressScrollback packs idle scrollback pages to cut resident memory; returns page count and byte totals.
func (s *Surface) CompressScrollback() (packed, rawBytes, storedBytes int) {
	if s.reent.detect("CompressScrollback") {
		return 0, 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.CompressScrollback()
}

// stampInput records the monotonic clock of the latest input.
func (s *Surface) stampInput() {
	s.lastInputAge.Store(int64(time.Since(s.epoch)))
}

// CompressScrollbackIfIdle runs CompressScrollback once input has been quiet for minIdle.
func (s *Surface) CompressScrollbackIfIdle(minIdle time.Duration) (packed, rawBytes, storedBytes int) {
	if minIdle > 0 {
		if last := s.lastInputAge.Load(); last != 0 && time.Since(s.epoch)-time.Duration(last) < minIdle {
			return 0, 0, 0
		}
	}
	return s.CompressScrollback()
}

// ClearScrollback purges scrollback history while preserving the live screen and cursor.
func (s *Surface) ClearScrollback() {
	if s.reent.detect("ClearScrollback") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.ClearScrollback()
}

// ClearScreenHome clears the live screen and moves the cursor home.
func (s *Surface) ClearScreenHome() {
	if s.reent.detect("ClearScreenHome") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.ClearScreenHome()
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
	if s.reent.detect("FocusReport") {
		return nil
	}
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

// SetCopyVisibleOnly skips SGR 8 concealed cells when copying a selection.
func (s *Surface) SetCopyVisibleOnly(enabled bool) { s.copyVisibleOnly.Store(enabled) }

// AltIsMeta reports whether Alt acts as meta.
func (s *Surface) AltIsMeta() bool { return s.altIsMeta.Load() }

// SetWin32InputTrust declares whether the child may enable win32 input via ?9001.
func (s *Surface) SetWin32InputTrust(trusted bool) { s.trustWin32.Store(trusted) }

// Win32Input reports whether win32-input-mode is trusted and enabled; takes Surface.mu.
func (s *Surface) Win32Input() bool {
	if s.reent.detect("Win32Input") {
		return false
	}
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
	if s.reent.detect("SetColorScheme") {
		return
	}
	s.lockedAdvanceReplies(func() {
		s.term.SetColorScheme(dark)
	})
}

// ProgramExited drops OSC 7501 records except done and error when the program exits.
func (s *Surface) ProgramExited() {
	if s.reent.detect("ProgramExited") {
		return
	}
	s.mu.Lock()
	s.term.ProgramExited()
	s.mu.Unlock()
}

// CommandLine returns the active command line reported by OSC 133 ;C, or "".
func (s *Surface) CommandLine() string {
	if s.reent.detect("CommandLine") {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.CommandLine()
}

// CommandLineExpanded returns the alias-expanded command line reported by OSC 133 ;C.
func (s *Surface) CommandLineExpanded() string {
	if s.reent.detect("CommandLineExpanded") {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.CommandLineExpanded()
}

// SemanticPromptSeen reports whether OSC 133 shell integration has been seen.
func (s *Surface) SemanticPromptSeen() bool {
	if s.reent.detect("SemanticPromptSeen") {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.SemanticPromptSeen()
}

// LastCommandOutput returns the current or most recent command's output span.
func (s *Surface) LastCommandOutput() (crosswords.CommandOutput, bool) {
	if s.reent.detect("LastCommandOutput") {
		return zeroOf[crosswords.CommandOutput](), false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.LastCommandOutput()
}

// CommandOutputAt returns the command-output span for the command covering line.
func (s *Surface) CommandOutputAt(line grid.Line) (crosswords.CommandOutput, bool) {
	if s.reent.detect("CommandOutputAt") {
		return zeroOf[crosswords.CommandOutput](), false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.CommandOutputAt(line)
}

// CommandOutputText extracts the text of a CommandOutput span.
func (s *Surface) CommandOutputText(out crosswords.CommandOutput) (string, bool) {
	if s.reent.detect("CommandOutputText") {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.CommandOutputText(out)
}

// UserVars returns copies of the OSC 1337 user variables, oldest first.
func (s *Surface) UserVars() []UserVar {
	if s.reent.detect("UserVars") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.UserVars()
}

// PointerShape returns the active screen's current OSC 22 pointer shape or the configured default.
func (s *Surface) PointerShape() PointerShape {
	if s.reent.detect("PointerShape") {
		return zeroOf[PointerShape]()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.PointerShape()
}

// SetPointerDefaults sets the shapes OSC 22 queries report for __default__ and __grabbed__.
func (s *Surface) SetPointerDefaults(defaultShape, grabbedShape PointerShape) {
	if s.reent.detect("SetPointerDefaults") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetPointerDefaults(defaultShape, grabbedShape)
}

// SetTerminfoName installs the TERM value XTGETTCAP's "TN" reports; call once at surface birth.
func (s *Surface) SetTerminfoName(name string) {
	if s.reent.detect("SetTerminfoName") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetTerminfoName(name)
}

// SetProgramResumeToken arms OSC 7577 for this surface: the per-PTY resume
// token ("" = feature off). Call once at birth, alongside SetTerminfoName.
func (s *Surface) SetProgramResumeToken(token string) {
	if s.reent.detect("SetProgramResumeToken") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetProgramResume(token, nil)
}

// SetGlyphSystemProbe installs the Glyph Protocol q coverage probe; pure cmap read, fires under the lock.
func (s *Surface) SetGlyphSystemProbe(f func(rune) bool) {
	if s.reent.detect("SetGlyphSystemProbe") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetGlyphSystemProbe(f)
}

// SetGlyphFormats overrides the advertised/accepted glyph protocol formats for this surface; nil restores the registered formats.
func (s *Surface) SetGlyphFormats(formats []uint8) {
	if s.reent.detect("SetGlyphFormats") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetGlyphFormats(formats)
}

// SetGlyphGraphemeProbe installs the q;grapheme= system probe; nil drops cap=grapheme.
func (s *Surface) SetGlyphGraphemeProbe(f func([]rune) bool) {
	if s.reent.detect("SetGlyphGraphemeProbe") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetGlyphGraphemeProbe(f)
}

// SetUnclaimedAPC installs the hook for unclaimed APC bodies (0 = off); fires under the lock.
func (s *Surface) SetUnclaimedAPC(maxBytes int, hook func(data []byte, truncated bool)) {
	if s.reent.detect("SetUnclaimedAPC") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.SetUnclaimedAPC(maxBytes, hook)
}

// HistorySize returns the lines currently held in scrollback; search coordinates are ring-relative.
func (s *Surface) HistorySize() int {
	if s.reent.detect("HistorySize") {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Grid().HistorySize()
}

// MaxHistorySize returns the largest scrollback history depth across live pages.
func (s *Surface) MaxHistorySize() int {
	if s.reent.detect("MaxHistorySize") {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.MaxHistorySize()
}

// TrimHistoryTo drops oldest scrollback lines beyond limit on every page,
// preserving each page's configured cap.
func (s *Surface) TrimHistoryTo(limit int) {
	if s.reent.detect("TrimHistoryTo") {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.TrimHistoryTo(limit)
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

// Key encodes a key event against terminal state and sends via [Write]; true = consumed.
func (s *Surface) Key(ev *KeyEvent) bool {
	if s.reent.detect("Key") {
		return false
	}
	if ev == nil {
		return false
	}
	ctx := s.encodeContext()
	if s.keyEncodeMu.TryLock() {
		encoded := AppendEncode(s.keyEncodeBuf[:0], ev, &ctx)
		if len(encoded) == 0 {
			s.keyEncodeMu.Unlock()
			return false
		}
		s.keyEncodeBuf = encoded
		s.Write(encoded)
		s.keyEncodeMu.Unlock()
		return true
	}
	encoded := AppendEncode(nil, ev, &ctx)
	if len(encoded) == 0 {
		return false
	}
	s.Write(encoded)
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
