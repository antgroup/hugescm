package parser

import (
	"bytes"
	"testing"
)

// TestBoundaryScannersMatchStateMachine is a non-circular exhaustive check of the batched-run boundary scanners against the per-byte state machine: for every byte value, a byte is put-class exactly when feeding it to the real handler grows the payload, and the scanner must classify it as non-boundary exactly then — both the SWAR lane (16-byte input) and the scalar tail (1-byte input).
func TestBoundaryScannersMatchStateMachine(t *testing.T) {
	for b := 0; b <= 255; b++ {
		single := []byte{byte(b)}
		wide := bytes.Repeat(single, 16)

		// OSC: put iff oscRaw grows.
		{
			d := newDispatcher()
			p := New()
			p.Advance(d, []byte{0x1b, ']'})
			before := p.oscRaw.len()
			p.advanceOscString(d, byte(b))
			put := p.oscRaw.len() > before && p.state == stateOscString
			if got := findOscBoundary(single) == 1; got != put {
				t.Errorf("osc byte %#04x: scalar boundary==1=%v want %v", b, got, put)
			}
			if got := findOscBoundary(wide) == 16; got != put {
				t.Errorf("osc swar byte %#04x: ==16=%v want %v", b, got, put)
			}
		}

		// APC / SOS / PM: put iff exactly one OpaquePut event is recorded.
		for _, kc := range []struct {
			name  string
			intro []byte
			kind  opaqueKind
		}{
			{"apc", []byte{0x1b, '_'}, opaqueApc},
			{"sos", []byte{0x1b, 'X'}, opaqueSos},
			{"pm", []byte{0x1b, '^'}, opaquePm},
		} {
			d := newDispatcher()
			p := New()
			p.Advance(d, kc.intro)
			before := len(d.events)
			switch kc.kind {
			case opaqueApc:
				p.advanceApcString(d, byte(b))
			case opaqueSos:
				p.advanceSosString(d, byte(b))
			case opaquePm:
				p.advancePmString(d, byte(b))
			}
			events := d.events[before:]
			put := len(events) == 1 && events[0].kind == seqOpaquePut &&
				p.state != stateGround && p.state != stateEscape
			if got := findStringC0(single) == 1; got != put {
				t.Errorf("%s byte %#04x: scalar ==1=%v want %v", kc.name, b, got, put)
			}
			if got := findStringC0(wide) == 16; got != put {
				t.Errorf("%s swar byte %#04x: ==16=%v want %v", kc.name, b, got, put)
			}
		}

		// DCS passthrough: put iff a DcsPut event is recorded.
		{
			d := newDispatcher()
			p := New()
			p.Advance(d, []byte("\x1bPq"))
			before := len(d.events)
			p.advanceDcsPassthrough(d, byte(b))
			events := d.events[before:]
			put := len(events) == 1 && events[0].kind == seqDcsPut &&
				p.state == stateDcsPassthrough
			if got := findDcsBoundary(single) == 1; got != put {
				t.Errorf("dcs byte %#04x: scalar ==1=%v want %v", b, got, put)
			}
			if got := findDcsBoundary(wide) == 16; got != put {
				t.Errorf("dcs swar byte %#04x: ==16=%v want %v", b, got, put)
			}
		}
	}
}

// TestStringStateRunsMatchPerByte asserts the batched string-state runs are observationally identical to the per-byte state machine for every chunking of the input: whole, byte-at-a-time, and random splits must dispatch the same events (ghostty's "simd matches scalar" discipline).
func TestStringStateRunsMatchPerByte(t *testing.T) {
	big := bytes.Repeat([]byte("QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVo="), 300)

	streams := [][]byte{
		// OSC 52 clipboard, BEL and ST terminated.
		[]byte("\x1b]52;c;" + string(big) + "\x07next"),
		[]byte("\x1b]52;c;" + string(big) + "\x1b\\next"),
		// OSC with many params and an abort.
		[]byte("\x1b]4;1;rgb:aa/bb/cc;2;rgb:dd/ee/ff\x07"),
		[]byte("\x1b]0;title\x18after-can"),
		// Kitty APC: ST, BEL, and CAN termination (CAN puts itself).
		[]byte("\x1b_Gf=100,a=T;" + string(big) + "\x1b\\tail"),
		[]byte("\x1b_G" + string(big) + "\x07"),
		[]byte("\x1b_Gpayload\x18rest"),
		// DCS sixel: C0s inside payload are put, DEL ignored, ST via ESC-backslash; 0x80-0xFF (0x9C included) is payload per the OSC camp (RFC 0052 §2.5).
		[]byte("\x1bP0;1q#0;2;0;0;0#1~~@@\x09data\x7fmore\x1b\\after"),
		[]byte("\x1bPq~~\xc3\xa9~~\x9cafter"),
		[]byte("\x1bPqdata\x1arest"),
		// SOS and PM payloads.
		[]byte("\x1bXsos payload 123\x1b\\g"),
		[]byte("\x1b^pm payload 456\x07g"),
		// Interleaved with ground text and CSI.
		[]byte("plain\x1b[31m\x1b]52;c;" + string(big) + "\x07\x1b[0mtext"),
	}
	// One stream that exercises every boundary byte adjacent to payload bytes in every string state (the "soup").
	var soup []byte
	for _, c := range streams {
		soup = append(soup, c...)
	}
	streams = append(streams, soup)

	// Deterministic LCG (the reference seed + constants) so failures reproduce.
	lcg := uint64(0x5EED_CAFE)
	rng := func(n int) int {
		lcg = lcg*6364136223846793005 + 1
		return int((lcg >> 33) % uint64(n))
	}

	for _, stream := range streams {
		whole := func() []sequence {
			d := newDispatcher()
			p := New()
			p.Advance(d, stream)
			return d.events
		}()
		bytewise := func() []sequence {
			d := newDispatcher()
			p := New()
			for _, b := range stream {
				p.Advance(d, []byte{b})
			}
			return d.events
		}()
		if !seqsEqual(whole, bytewise) {
			t.Fatalf("whole vs per-byte:\n whole %s\n byte  %s", seqsString(whole), seqsString(bytewise))
		}

		for round := range 8 {
			d := newDispatcher()
			p := New()
			i := 0
			for i < len(stream) {
				n := 1 + rng(len(stream)-i)
				p.Advance(d, stream[i:i+n])
				i += n
			}
			if !seqsEqual(d.events, whole) {
				t.Fatalf("random split vs whole (round %d):\n rand %s\nwhole %s", round, seqsString(d.events), seqsString(whole))
			}
		}
	}
}
