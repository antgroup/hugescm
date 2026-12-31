package parser

import (
	"bytes"
	"testing"
)

// fuzz_chunk_test.go — arbitrary split points must match one whole Advance event stream and continuation.

func FuzzChunkInvariance(f *testing.F) {
	f.Add([]byte("hello world"), uint8(40), uint8(120))
	f.Add([]byte("\x1b[31mred\x1b[0m"), uint8(1), uint8(255))
	f.Add([]byte("\x1b]8;;https://example.test\x07"), uint8(100), uint8(200))
	f.Add([]byte("\x1bP1;2qdata\x1b\\"), uint8(64), uint8(128))
	f.Add([]byte("a\xe5\xa5\xbd\xf0\x9f\x87\xa6\xf0\x9f\x87\xa7"), uint8(33), uint8(99))
	f.Add([]byte("\x1b[?1049h\x1b[2J\x1b[H"), uint8(7), uint8(14))
	f.Fuzz(func(t *testing.T, data []byte, cutA, cutB uint8) {
		a := len(data) * int(cutA) / 255
		b := len(data) * int(cutB) / 255
		if a > b {
			a, b = b, a
		}
		whole := New()
		want := newDispatcher()
		whole.Advance(want, data)

		split := New()
		got := newDispatcher()
		split.Advance(got, data[:a])
		split.Advance(got, data[a:b])
		split.Advance(got, data[b:])

		if len(want.events) != len(got.events) {
			t.Fatalf("event count whole=%d split=%d data=%q cuts=(%d,%d)", len(want.events), len(got.events), data, a, b)
		}
		for i := range want.events {
			if !seqEqual(want.events[i], got.events[i]) {
				t.Fatalf("event %d differs: whole=%+v split=%+v data=%q cuts=(%d,%d)", i, want.events[i], got.events[i], data, a, b)
			}
		}
		if whole.AtGround() != split.AtGround() {
			t.Fatalf("ground whole=%v split=%v data=%q cuts=(%d,%d)", whole.AtGround(), split.AtGround(), data, a, b)
		}
		wCont, wOK := whole.Continuation()
		sCont, sOK := split.Continuation()
		if wOK != sOK || !bytes.Equal(wCont, sCont) {
			t.Fatalf("continuation whole=%q ok=%v split=%q ok=%v data=%q", wCont, wOK, sCont, sOK, data)
		}
	})
}
