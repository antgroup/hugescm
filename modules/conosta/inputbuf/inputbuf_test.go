package inputbuf

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

func mustEvents(t *testing.T, p *vtinput.Parser, s string) []vtinput.Event {
	t.Helper()
	return p.FeedEvents([]byte(s))
}

func TestPushAndCount(t *testing.T) {
	b := New()
	b.Push(mustEvents(t, vtinput.New(), "hi")...) // 2 chars × 2 (down+up) = 4 events
	if got := b.Count(); got != 4 {
		t.Fatalf("Count after push = %d, want 4", got)
	}
}

func TestReadFIFO(t *testing.T) {
	b := New()
	// "abc" → 3 chars × down+up = 6 events: a↓ a↑ b↓ b↑ c↓ c↑
	evs := mustEvents(t, vtinput.New(), "abc")
	b.Push(evs...)

	// Read 2 → the first two events (a↓ a↑).
	got := b.Read(2)
	if len(got) != 2 || got[0] != evs[0] || got[1] != evs[1] {
		t.Fatalf("first read = %+v, want %+v %+v", got, evs[0], evs[1])
	}
	// Read 100 (more than remaining 4) → drains the rest, in order.
	got = b.Read(100)
	if len(got) != 4 || got[0] != evs[2] || got[3] != evs[5] {
		t.Fatalf("second read = %d events, want 4 in order", len(got))
	}
	if b.Count() != 0 {
		t.Fatalf("Count after drain = %d, want 0", b.Count())
	}
	// Read on empty → nil, no error/panic.
	if got := b.Read(3); got != nil {
		t.Fatalf("empty read = %+v, want nil", got)
	}
}

func TestReadZeroAndNegative(t *testing.T) {
	b := New()
	b.Push(mustEvents(t, vtinput.New(), "x")...)
	if got := b.Read(0); got != nil {
		t.Fatalf("Read(0) = %+v, want nil", got)
	}
	if got := b.Read(-1); got != nil {
		t.Fatalf("Read(-1) = %+v, want nil", got)
	}
	if b.Count() != 2 {
		t.Fatalf("Read(0/-1) drained the queue: %d left", b.Count())
	}
}

func TestReadRecordsPacking(t *testing.T) {
	b := New()
	// A single keypress (Ctrl+A = 0x01) → one down+up pair, packed as 2×20B.
	evs := mustEvents(t, vtinput.New(), "\x01")
	b.Push(evs...)

	out := b.ReadRecords(10) // request more than available
	if len(out) != 40 {
		t.Fatalf("packed length = %d, want 40 (2×20B)", len(out))
	}
	// Byte-identical to the KeyEvent's own InputRecord() concatenation.
	var want []byte
	for _, ev := range evs {
		rec := ev.InputRecord()
		want = append(want, rec[:]...)
	}
	if !bytes.Equal(out, want) {
		t.Fatalf("packed bytes % x\nwant           % x", out, want)
	}
	// EventType = KEY_EVENT = 0x0001 at the head of each record.
	if out[0] != 0x01 || out[20] != 0x01 {
		t.Fatalf("EventType not at record heads: % x % x", out[0], out[20])
	}
	if b.Count() != 0 {
		t.Fatalf("ReadRecords did not drain: %d left", b.Count())
	}
}

func TestReadRecordsEmpty(t *testing.T) {
	b := New()
	if out := b.ReadRecords(5); out != nil {
		t.Fatalf("empty ReadRecords = % x, want nil", out)
	}
}

func TestFlush(t *testing.T) {
	b := New()
	b.Push(mustEvents(t, vtinput.New(), "abc")...)
	b.Flush()
	if b.Count() != 0 {
		t.Fatalf("Count after Flush = %d, want 0", b.Count())
	}
	if b.Read(1) != nil {
		t.Fatalf("Flush did not clear the queue")
	}
}

func TestCapDropsOldest(t *testing.T) {
	b := NewCapped(3)
	// 3 chars' worth — but each char is a down+up pair (2 events). Push one char to fill to 2, a second overflows to 4 → drops the oldest 1, keeps 3.
	b.Push(mustEvents(t, vtinput.New(), "a")...)
	if b.Count() != 2 {
		t.Fatalf("after 1 char: Count=%d want 2", b.Count())
	}
	b.Push(mustEvents(t, vtinput.New(), "b")...) // queue saturates at 3, drops 1 oldest
	if b.Count() != 3 {
		t.Fatalf("after 2 chars under cap 3: Count=%d want 3", b.Count())
	}
}

func TestFIFOAcrossPushesReads(t *testing.T) {
	b := New()
	first := mustEvents(t, vtinput.New(), "ab")
	b.Push(first...)
	got := b.Read(1)
	if got[0] != first[0] {
		t.Fatalf("first out != first in")
	}
	second := mustEvents(t, vtinput.New(), "c")
	b.Push(second...)
	// Remaining order: first[1..], then second[..]
	want := append(append([]vtinput.Event(nil), first[1:]...), second...)
	got = b.Read(len(want))
	if len(got) != len(want) {
		t.Fatalf("drain len %d want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order mismatch at %d", i)
		}
	}
}

func TestPeekNonDestructive(t *testing.T) {
	b := New()
	evs := mustEvents(t, vtinput.New(), "ab") // 4 events
	b.Push(evs...)
	peek := b.Peek(100)
	if len(peek) != 4 {
		t.Fatalf("Peek(100) len = %d, want 4", len(peek))
	}
	if peek[0] != evs[0] || peek[3] != evs[3] {
		t.Fatalf("Peek returned wrong head/tail")
	}
	if b.Count() != 4 {
		t.Fatalf("Peek drained the queue: Count=%d want 4", b.Count())
	}
	// A copy — mutating it doesn't disturb the queue.
	peek[0] = vtinput.Event{}
	if b.Peek(1)[0] != evs[0] {
		t.Fatal("Peek is not a copy")
	}
	if got := b.Peek(0); got != nil {
		t.Fatalf("Peek(0) = %+v want nil", got)
	}
}

// TestPeekThenReadConsumesPrefix ensures Read(consumed) drops only the applied prefix, leaving later events for the next read.
func TestPeekThenReadConsumesPrefix(t *testing.T) {
	b := New()
	all := mustEvents(t, vtinput.New(), "a\r") // a↓ a↑ CR↓ CR↑ — 4 events
	b.Push(all...)

	// Peek all, "apply" up to and including the Enter-down (all[2]).
	peek := b.Peek(b.Count())
	consumed := 0
	finishAt := -1
	for i, ke := range peek {
		consumed = i + 1
		if ke.VKey == vtinput.VKReturn && ke.Down { // the line-finishing key
			finishAt = i
			break
		}
	}
	if finishAt != 2 {
		t.Fatalf("finishAt=%d, want 2", finishAt)
	}
	// Drain ONLY the consumed prefix 0..finishAt (inclusive) = 3 events.
	b.Read(consumed)
	if b.Count() != 1 { // all[3] (Enter-up) remains
		t.Fatalf("after partial drain: Count=%d, want 1 (the Enter-up)", b.Count())
	}
	got := b.Read(1)[0]
	if got != all[3] {
		t.Fatalf("remainder = %+v, want the Enter-up %+v", got, all[3])
	}
}

// TestPrepend: WriteConsoleInput without Append lands at the head, preserving per-call order, in front of everything already queued; the soft cap drops the tail, never the injected head.
func TestPrepend(t *testing.T) {
	b := New()
	b.Push(k('a'), k('b'))
	b.Prepend(k('x'), k('y'))
	got := b.Read(4)
	if len(got) != 4 || got[0].Char != 'x' || got[1].Char != 'y' || got[2].Char != 'a' || got[3].Char != 'b' {
		t.Errorf("prefix read = %v, want [x y a b]", got)
	}
}

// TestPrependCap: with a cap of 2, a 3-event prepend keeps the head two.
func TestPrependCap(t *testing.T) {
	b := NewCapped(2)
	b.Prepend(k('1'), k('2'), k('3'))
	got := b.Read(2)
	if len(got) != 2 || got[0].Char != '1' || got[1].Char != '2' {
		t.Errorf("capped prepend read = %v, want [1 2]", got)
	}
}

// k wraps a char into a plain key event for queue tests.
func k(c byte) vtinput.Event {
	return vtinput.Event{Kind: vtinput.EventKey, Down: true, Char: uint16(c)}
}

// TestCountKeysIgnoresFocusAndMouse: cooked/raw wake paths count key entries only; focus and mouse records are for ReadConsoleInput.
func TestCountKeysIgnoresFocusAndMouse(t *testing.T) {
	b := New()
	b.Push(vtinput.Event{Kind: vtinput.EventFocus, Focus: true}, k('a'))
	if got := b.Count(); got != 2 {
		t.Fatalf("Count=%d want 2", got)
	}
	if got := b.CountKeys(); got != 1 {
		t.Fatalf("CountKeys=%d want 1", got)
	}
}

// TestReadRecordsMixedKinds pins INPUT_RECORD ordering and per-kind layouts.
func TestReadRecordsMixedKinds(t *testing.T) {
	b := New()
	b.Push(
		vtinput.Event{Kind: vtinput.EventFocus, Focus: true},
		k('a'),
		vtinput.Event{Kind: vtinput.EventMouse, Mouse: vtinput.MouseEvent{X: 3, Y: 4, Buttons: 1}},
	)
	out := b.ReadRecords(3)
	if len(out) != 60 {
		t.Fatalf("packed length=%d want 60", len(out))
	}
	if out[0] != vtinput.FocusEventType || out[4] != 1 {
		t.Fatalf("focus record=% x", out[:20])
	}
	if out[20] != vtinput.EventType || out[34] != 'a' {
		t.Fatalf("key record=% x", out[20:40])
	}
	if out[40] != vtinput.MouseEventType || out[44] != 3 || out[46] != 4 {
		t.Fatalf("mouse record=% x", out[40:60])
	}
	if b.Count() != 0 {
		t.Fatalf("ReadRecords left %d events", b.Count())
	}
}

// TestFlushAllButKeys pins SetActiveScreenBuffer's input flush: keys survive, focus/mouse records drop.
func TestFlushAllButKeys(t *testing.T) {
	b := New()
	keys := mustEvents(t, vtinput.New(), "a")
	b.Push(vtinput.Event{Kind: vtinput.EventFocus, Focus: true})
	b.Push(keys...)
	b.Push(vtinput.Event{Kind: vtinput.EventMouse})
	b.FlushAllButKeys()

	if got := b.Count(); got != len(keys) {
		t.Fatalf("Count after FlushAllButKeys = %d, want %d", got, len(keys))
	}
	for _, e := range b.Peek(100) {
		if e.Kind != vtinput.EventKey {
			t.Fatalf("kept non-key event %+v", e)
		}
	}
}
