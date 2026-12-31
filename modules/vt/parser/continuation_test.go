package parser

import (
	"bytes"
	"testing"
)

// TestContinuationRoundTrip feeds a prefix, reconstructs the pending sequence, and checks a fresh
// parser reaches the same state and produces the same events once the suffix arrives.
func TestContinuationRoundTrip(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
		suffix string
	}{
		{"ground", "hello", ""},
		{"escape", "hello\x1b", "7"},
		{"escape intermediate", "a\x1b(", "B"},
		{"csi entry", "x\x1b[", "1m"},
		{"csi param", "x\x1b[12;34", "m"},
		{"csi private", "x\x1b[?25", "h"},
		{"csi subparams", "x\x1b[1;2:3", "m"},
		{"csi pending empty", "x\x1b[1;", "5m"},
		{"csi intermediate", "x\x1b[1$", "p"},
		{"csi private intermediate", "x\x1b[?1$", "p"},
		{"osc", "x\x1b]0;tit", "\x07"},
		{"osc multi", "x\x1b]8;;http://example.test", "\x07"},
		{"partial utf8", "x\xe5\xa5", "\xbd"},
		{"dcs entry", "x\x1bP", "1;2qdata\x1b\\"},
		{"dcs param", "x\x1bP1;2", "qdata\x1b\\"},
		{"dcs intermediate", "x\x1bP$", "qdata\x1b\\"},
		{"dcs passthrough", "x\x1bPq#0;2;0;0;0#1~~@@", "\x1b\\"},
		{"dcs sixel-ish", "x\x1bP0;1q\"1;1;2;2#0;2;0;0;0#1~~", "\x1b\\"},
		{"sos", "x\x1bXsos-body", "\x1b\\"},
		{"pm", "x\x1b^pm-body", "\x1b\\"},
		{"apc", "x\x1b_Ga=T,f=24;AAAA", "\x1b\\"},
		{"apc bel", "x\x1b_Ga=T,f=24;AAAA", "\x07"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := New()
			want := newDispatcher()
			src.Advance(want, []byte(tc.prefix))
			srcBefore := len(want.events)

			cont, ok := src.Continuation()
			if !ok {
				t.Fatalf("continuation unsupported for %q", tc.prefix)
			}
			dst := New()
			got := newDispatcher()
			dst.Advance(got, cont)
			dstBefore := len(got.events)
			if src.AtGround() != dst.AtGround() {
				t.Fatalf("ground src=%v dst=%v (cont=%q)", src.AtGround(), dst.AtGround(), cont)
			}
			if again, ok := dst.Continuation(); !ok || !bytes.Equal(again, cont) {
				t.Fatalf("continuation not idempotent: %q then %q ok=%v", cont, again, ok)
			}

			src.Advance(want, []byte(tc.suffix))
			dst.Advance(got, []byte(tc.suffix))
			tail := want.events[srcBefore:]
			dstTail := got.events[dstBefore:]
			if len(tail) != len(dstTail) {
				t.Fatalf("events after suffix: src=%+v dst=%+v", tail, dstTail)
			}
			for i := range tail {
				if !seqEqual(tail[i], dstTail[i]) {
					t.Fatalf("event %d differs: src=%+v dst=%+v cont=%q", i, tail[i], dstTail[i], cont)
				}
			}
		})
	}
}

func TestContinuationStringStatesSupported(t *testing.T) {
	for _, prefix := range []string{"\x1bP", "\x1bP1;2", "\x1bP$", "\x1bPq", "\x1b_", "\x1b_G", "\x1bX", "\x1b^"} {
		p := New()
		p.Advance(newDispatcher(), []byte(prefix))
		cont, ok := p.Continuation()
		if !ok || len(cont) != len(prefix) {
			t.Fatalf("continuation for %q = %q ok=%v", prefix, cont, ok)
		}
	}
}

func TestContinuationCapsStrings(t *testing.T) {
	for _, prefix := range []string{"\x1bPq", "\x1b_", "\x1bX", "\x1b^"} {
		p := New()
		discard := &PerformDefaults{}
		discard.Self = discard
		p.Advance(discard, append([]byte(prefix), bytes.Repeat([]byte("x"), maxStringContinuationBytes)...))
		if _, ok := p.Continuation(); ok {
			t.Fatalf("oversized string continuation accepted for %q", prefix)
		}
	}
}

func TestContinuationSnapshotsLargeString(t *testing.T) {
	for _, prefix := range []string{"\x1bPq", "\x1b_", "\x1bX", "\x1b^"} {
		p := New()
		p.Advance(newDispatcher(), append([]byte(prefix), bytes.Repeat([]byte("x"), maxContinuationBytes)...))
		cont, ok := p.Continuation()
		if !ok || len(cont) != len(prefix)+maxContinuationBytes {
			t.Fatalf("string continuation for %q = %d bytes ok=%v", prefix, len(cont), ok)
		}
	}
}

func TestContinuationCapsOsc(t *testing.T) {
	p := New()
	p.Advance(newDispatcher(), append([]byte("\x1b]0;"), bytes.Repeat([]byte("x"), maxContinuationBytes)...))
	if _, ok := p.Continuation(); ok {
		t.Fatal("oversized OSC continuation must be rejected")
	}
}

func FuzzContinuation(f *testing.F) {
	for _, seed := range []string{
		"hello\x1b[3", "\x1b[?25", "\x1b[1;2:3", "\x1b[1;", "\x1b[1$",
		"\x1b]8;;http://example.test", "\x1b]0;title", "\x1b(", "hi\xe5\xa5",
		"\x1bP1;2qdata", "\x1bPq#0;2;0#1~~", "\x1b_ G", "\x1bXsos", "\x1b^pm",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		src := New()
		want := newDispatcher()
		src.Advance(want, data)
		cont, ok := src.Continuation()
		if !ok {
			return
		}
		dst := New()
		got := newDispatcher()
		dst.Advance(got, cont)
		dstBefore := len(got.events)
		if src.AtGround() != dst.AtGround() {
			t.Fatalf("ground src=%v dst=%v cont=%q", src.AtGround(), dst.AtGround(), cont)
		}
		if again, ok := dst.Continuation(); !ok || !bytes.Equal(again, cont) {
			t.Fatalf("continuation not idempotent: %q then %q ok=%v", cont, again, ok)
		}

		suffix := []byte("X\x1b[1mQ\x07")
		before := len(want.events)
		src.Advance(want, suffix)
		dst.Advance(got, suffix)
		tail := want.events[before:]
		dstTail := got.events[dstBefore:]
		if len(tail) != len(dstTail) {
			t.Fatalf("events after suffix: src=%+v dst=%+v (cont=%q)", tail, dstTail, cont)
		}
		for i := range tail {
			if !seqEqual(tail[i], dstTail[i]) {
				t.Fatalf("event %d differs: src=%+v dst=%+v (cont=%q)", i, tail[i], dstTail[i], cont)
			}
		}
	})
}
