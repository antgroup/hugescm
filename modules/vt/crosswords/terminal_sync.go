package crosswords

import (
	"bytes"
	"time"
)

// Synchronized-update (DECSET ?2026 BSU/ESU) wrapper: bytes between BSU and ESU buffer here and flush through parser.Advance only at the ESU, the 150ms deadline, or the 2MiB cap, so mux-served redraws don't tear mid-frame; arming comes only from CsiDispatch (a BSU parsed while not armed), an in-buffer ESU is found by advanceSyncCsi's reverse scan, and a stray ESU with nothing armed just disarms. The legacy DCS form (`DCS = 1 s ST` / `DCS = 2 s ST`) gates the same window; a marker split across chunks never matches incomplete (each form ends in an ST), so content bytes are never swallowed mid-match.

// syncUpdateTimeout is the max wall-clock a synchronized update may stay buffered before it's flushed anyway (150 ms); a var so tests can shrink it.
var syncUpdateTimeout = 150 * time.Millisecond

// syncBufferSize is the max bytes buffered for one synchronized update (2 MiB); a var so tests can shrink it.
var syncBufferSize = 0x200000 // 2 MiB

// syncRetainCap bounds the buffer backing kept between frames.
const syncRetainCap = 64 << 10

// syncEscapeLen is the byte length of the BSU/ESU CSI escapes ("\x1b[?2026h").
const syncEscapeLen = 8

// syncEscapeMinLen is the byte length of the shortest BSU/ESU escape — the legacy DCS form, which carries its trailing ST.
const syncEscapeMinLen = 7

var (
	bsuCsi = []byte("\x1b[?2026h") // Begin/Set synchronized update (?2026).
	esuCsi = []byte("\x1b[?2026l") // End synchronized update (?2026).
	// The legacy DCS form pair `DCS = 1 s ST` / `DCS = 2 s ST`, 7 bytes including the ST terminator — an unterminated tail never matches.
	bsuDcs = []byte("\x1bP=1s\x1b\\")
	esuDcs = []byte("\x1bP=2s\x1b\\")
)

// syncState is the armed deadline (zero = not armed) plus the buffered bytes between a BSU and its ESU; deadline.IsZero() IS the "not armed" predicate.
type syncState struct {
	deadline time.Time
	buffer   []byte
}

// Advance is the host byte-ingress entry: feed PTY bytes here, NOT [parser.New.Advance] — Advance honors an armed synchronized update by buffering, the bypass parser does not (tests that never BSU may use the parser).
func (t *Crosswords) Advance(b []byte) {
	if !t.syncArmed() {
		t.parser.Advance(t, b)
		return
	}
	if !t.syncExpired() {
		t.advanceSync(b)
		return
	}
	// The deadline passed before its ESU: flush the buffered frame, then parse this chunk normally.
	t.StopSync()
	t.parser.Advance(t, b)
}

// syncArmed reports whether a synchronized update is currently buffered.
func (t *Crosswords) syncArmed() bool { return !t.sync.deadline.IsZero() }

// syncExpired reports whether an armed update has outlived its deadline.
func (t *Crosswords) syncExpired() bool {
	return t.syncArmed() && !time.Now().Before(t.sync.deadline)
}

// SyncTimeout returns the armed synchronized-update deadline and whether one is pending; hosts driving a real event loop poll this and call [StopSync] at the deadline (the [Advance] expired branch is the fallback).
func (t *Crosswords) SyncTimeout() (deadline time.Time, pending bool) {
	return t.sync.deadline, t.syncArmed()
}

// SyncTail returns the bytes buffered after a BSU while a synchronized update is armed.
func (t *Crosswords) SyncTail() []byte {
	if !t.syncArmed() {
		return nil
	}
	return t.sync.buffer
}

// StopSync ends a synchronized update: parse the buffered frame and clear the state; exported so a host event loop can flush at the deadline.
func (t *Crosswords) StopSync() { t.stopSyncInternal(0, false) }

// stopSyncInternal flushes the buffered frame through parser.Advance; with an inline BSU (hasBsu) the bytes after it are re-buffered and the deadline re-armed — that BSU starts a NEW frame the ESU didn't close.
func (t *Crosswords) stopSyncInternal(bsuOffset int, hasBsu bool) {
	// Take the buffer; parser.Advance re-enters the parser, which is idle here (advance_sync runs at chunk boundaries, never mid-parse).
	buffer := t.sync.buffer
	t.sync.buffer = nil
	offset := len(buffer)
	if hasBsu {
		offset = bsuOffset
	}
	t.parser.Advance(t, buffer[:offset])
	t.sync.buffer = buffer // restore for the copy_within path
	if hasBsu {
		// Slide the post-BSU tail to the front and keep the deadline armed.
		newLen := len(t.sync.buffer) - bsuOffset
		copy(t.sync.buffer, t.sync.buffer[bsuOffset:])
		t.sync.buffer = t.sync.buffer[:newLen]
		t.armSync() // the BSU is still pending
	} else {
		t.clearSync()
	}
}

// advanceSync appends a chunk to the buffer while armed, scanning the tail for a BSU (extend) or ESU (flush); buffer overflow ends the update and parses the chunk normally.
func (t *Crosswords) advanceSync(b []byte) {
	if len(t.sync.buffer)+len(b) >= syncBufferSize-1 {
		// Would exceed the cap: end the update, parse the chunk normally.
		t.stopSyncInternal(0, false)
		t.parser.Advance(t, b)
		return
	}
	t.sync.buffer = append(t.sync.buffer, b...)
	t.advanceSyncCsi(len(b))
}

// advanceSyncCsi scans the buffer tail for a BSU/ESU escape in either form (CSI or legacy DCS, 7-vs-8 byte length guards so an incomplete tail never matches nor consumes content in-progress); reverse order ⇒ rightmost wins. A BSU re-arms and records its offset, an ESU flushes via stopSyncInternal with the last-seen BSU offset (per-call local, reset each scan — the forms interoperate).
func (t *Crosswords) advanceSyncCsi(newBytes int) {
	buf := t.sync.buffer
	bufLen := len(buf)
	start := max((bufLen-newBytes)-(syncEscapeLen-1), 0)
	lastPossible := bufLen - syncEscapeMinLen
	bsuOffset := 0
	hasBsu := false
	for i := lastPossible; i >= start; i-- {
		if buf[i] != 0x1b {
			continue
		}
		switch {
		case i+syncEscapeLen <= bufLen && bytes.Equal(buf[i:i+syncEscapeLen], bsuCsi):
			t.armSync()
			bsuOffset = i
			hasBsu = true
		case i+syncEscapeLen <= bufLen && bytes.Equal(buf[i:i+syncEscapeLen], esuCsi):
			t.stopSyncInternal(bsuOffset, hasBsu)
			return
		case i+syncEscapeMinLen <= bufLen && bytes.Equal(buf[i:i+syncEscapeMinLen], bsuDcs):
			t.armSync()
			bsuOffset = i
			hasBsu = true
		case i+syncEscapeMinLen <= bufLen && bytes.Equal(buf[i:i+syncEscapeMinLen], esuDcs):
			t.stopSyncInternal(bsuOffset, hasBsu)
			return
		}
	}
}

// armSync is the BSU: set/re-arm the deadline, keep the buffer; called from CsiDispatch's ?h SyncUpdate param (first BSU, parsed while not armed) or from advanceSyncCsi (an in-buffer BSU extending the frame).
func (t *Crosswords) armSync() {
	t.sync.deadline = time.Now().Add(syncUpdateTimeout)
}

// disarmSync is the ESU-on-the-bypass path: clear the deadline only (the buffer is already empty — a stray ESU with no armed sync).
func (t *Crosswords) disarmSync() { t.sync.deadline = time.Time{} }

// clearSync drops the deadline and the buffered frame after a successful flush.
func (t *Crosswords) clearSync() {
	t.sync.deadline = time.Time{}
	if cap(t.sync.buffer) > syncRetainCap {
		t.sync.buffer = nil
		return
	}
	t.sync.buffer = t.sync.buffer[:0]
}
