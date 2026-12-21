package conosta

import (
	"testing"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

// TestInputQueueWindowSize verifies a size event reaches GetConsoleInput readers, never countKeys readers, survives a peek, and is dropped by flush.
func TestInputQueueWindowSize(t *testing.T) {
	q := newInputQueue(nil, nil)

	if got := q.count(); got != 0 {
		t.Fatalf("empty count=%d want 0", got)
	}
	if got := q.countKeys(); got != 0 {
		t.Fatalf("empty countKeys=%d want 0", got)
	}

	// A resize enqueues one size record; latest-wins (a 2nd resize overwrites).
	q.pushWindowSize(COORD{X: 123, Y: 32})
	if got := q.count(); got != 1 {
		t.Fatalf("after resize count=%d want 1", got)
	}
	if got := q.countKeys(); got != 0 {
		t.Fatalf("after resize countKeys=%d want 0 (cooked must not see the size event)", got)
	}
	q.pushWindowSize(COORD{X: 80, Y: 24})
	if got := q.count(); got != 1 {
		t.Fatalf("after 2nd resize count=%d want 1 (latest-wins, not 2)", got)
	}

	// readRecords drains the size record: a 20-byte INPUT_RECORD carrying the latest (80x24) dims. The shell's ReadConsoleInput gets exactly one record.
	rec := q.readRecords(1)
	if len(rec) != 20 {
		t.Fatalf("readRecords len=%d want 20", len(rec))
	}
	if rec[0] != 0x04 {
		t.Fatalf("EventType=0x%x want 0x04 (WINDOW_BUFFER_SIZE_EVENT)", rec[0])
	}
	if rec[4] != 80 || rec[5] != 0 || rec[6] != 24 || rec[7] != 0 {
		t.Fatalf("dwSize bytes=%x want 80,0,24,0 (latest 80x24)", rec[4:8])
	}
	if got := q.count(); got != 0 {
		t.Fatalf("after readRecords count=%d want 0 (size drained)", got)
	}

	// A pending size is visible to PeekConsoleInput WITHOUT being consumed.
	q.pushWindowSize(COORD{X: 50, Y: 10})
	peek := q.peekRecords(1)
	if len(peek) != 20 || peek[0] != 0x04 || peek[4] != 50 || peek[6] != 10 {
		t.Fatalf("peekRecords=% x want 20B size record {50,10}", peek)
	}
	if got := q.count(); got != 1 {
		t.Fatalf("after peek count=%d want 1 (peek must not consume)", got)
	}

	// FlushConsoleInputBuffer drops the pending size too.
	q.flush()
	if got := q.count(); got != 0 {
		t.Fatalf("after flush count=%d want 0", got)
	}
}

// TestInputQueueWindowSizeWithKeys checks that a size event emits before same-read keys and counts as one record.
func TestInputQueueWindowSizeWithKeys(t *testing.T) {
	q := newInputQueue(nil, nil)
	q.push([]vtinput.Event{{Kind: vtinput.EventKey, Down: true, Char: 'a'}}) // a down
	q.pushWindowSize(COORD{X: 9, Y: 9})

	if got := q.count(); got != 2 {
		t.Fatalf("size+key count=%d want 2", got)
	}
	if got := q.countKeys(); got != 1 {
		t.Fatalf("size+key countKeys=%d want 1 (keys only)", got)
	}

	mixed := q.readRecords(2)
	if len(mixed) != 40 {
		t.Fatalf("readRecords len=%d want 40", len(mixed))
	}
	// size record first, then the KEY_EVENT (EventType low byte = 0x01).
	if mixed[0] != 0x04 {
		t.Fatalf("first record EventType=0x%x want 0x04 (size first)", mixed[0])
	}
	if mixed[20] != 0x01 {
		t.Fatalf("second record EventType=0x%x want 0x01 (key second)", mixed[20])
	}
	if got := q.count(); got != 0 {
		t.Fatalf("after drain count=%d want 0", got)
	}
}

// TestInputQueueSizeDoesNotWakeCooked ensures a pending size event leaves countKeys at 0 so the cooked read stays parked.
func TestInputQueueSizeDoesNotWakeCooked(t *testing.T) {
	q := newInputQueue(nil, nil)
	q.pushWindowSize(COORD{X: 7, Y: 7})
	if got := q.countKeys(); got != 0 {
		t.Fatalf("size-only countKeys=%d want 0 (cooked must not see a pending size)", got)
	}
	if got := q.count(); got != 1 {
		t.Fatalf("size-only count=%d want 1 (GetConsoleInput path sees it)", got)
	}
}

// TestControlZEOF pins the ^Z→EOF rule: only a FIRST byte of 0x1a under ENABLE_PROCESSED_INPUT collapses the read (ApiDispatchers.cpp:325).
func TestControlZEOF(t *testing.T) {
	cases := []struct {
		name string
		buf  []byte
		proc bool
		want bool
	}{
		{"ctrl-z processed", []byte{0x1a, 'x'}, true, true},
		{"ctrl-z raw", []byte{0x1a}, false, false},
		{"mid-buffer ctrl-z", []byte{'a', 0x1a}, true, false},
		{"empty", nil, true, false},
		{"plain", []byte("hi"), true, false},
	}
	for _, c := range cases {
		if got := controlZEOF(c.buf, c.proc); got != c.want {
			t.Errorf("%s: controlZEOF(%v, %v)=%v, want %v", c.name, c.buf, c.proc, got, c.want)
		}
	}
}
