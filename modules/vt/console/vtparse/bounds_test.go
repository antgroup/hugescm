package vtparse

import (
	"bytes"
	"testing"
)

// TestParserAccumulatorCaps pins the defensive caps: hostile OSC payloads, CSI params, intermediates, and pending raw sequences stay bounded.
func TestParserAccumulatorCaps(t *testing.T) {
	p := New()
	big := append(append([]byte("\x1b]0;"), bytes.Repeat([]byte("x"), maxStringBytes+1024)...), 0x07)
	events := p.Feed(big)
	if len(events) != 1 || events[0].Kind != KindOSC {
		t.Fatalf("events = %+v, want one OSC", events)
	}
	if len(events[0].Payload) > maxStringBytes {
		t.Fatalf("OSC payload = %d bytes, want <= %d", len(events[0].Payload), maxStringBytes)
	}

	csi := append(append([]byte("\x1b["), bytes.Repeat([]byte(";"), 1000)...), 'm')
	events = p.Feed(csi)
	if len(events) != 1 || events[0].Kind != KindCSI || len(events[0].Params) > maxParams {
		t.Fatalf("CSI params = %d", len(events[0].Params))
	}

	inter := append(append([]byte("\x1b"), bytes.Repeat([]byte("#"), 100)...), '8')
	events = p.Feed(inter)
	if len(events) != 1 || len(events[0].Inter) > maxIntermediates {
		t.Fatalf("ESC intermediates = %d", len(events[0].Inter))
	}

	pending := append([]byte("\x1b]"), bytes.Repeat([]byte("y"), maxStringBytes+512)...)
	p.Feed(pending)
	if got := len(p.PendingBytes()); got > maxStringBytes {
		t.Fatalf("pending bytes = %d, want <= %d", got, maxStringBytes)
	}
}
