package parser

import (
	"bytes"
	"testing"
)

// osc_verbatim_test.go pins the free-text OSC families whose ';' bytes belong to the payload.

func TestOSCVerbatimSemicolons(t *testing.T) {
	text := append([]byte("a"), bytes.Repeat([]byte(";b"), MaxOscParams+1)...)
	cases := []struct {
		name   string
		prefix string
		last   string
		n      int
	}{
		{"osc 0 title", "0;", string(text), 2},
		{"osc 2 title", "2;", string(text), 2},
		{"osc 7 cwd", "7;", "/tmp/" + string(text), 2},
		{"osc 8 uri", "8;id=1;", "https://x.dev/" + string(text), 3},
		{"osc 9 notification", "9;x;", string(text), 3},
		{"osc 9;9 cwd", "9;9;", "/tmp/" + string(text), 3},
		{"osc 777 body", "777;notify;t;", string(text), 4},
	}
	for _, tc := range cases {
		payload := tc.last
		var input []byte
		if tc.name == "osc 7 cwd" || tc.name == "osc 9;9 cwd" || tc.name == "osc 8 uri" {
			input = append([]byte("\x1b]"+tc.prefix), []byte(payload)...)
		} else {
			input = append([]byte("\x1b]"+tc.prefix), text...)
		}
		input = append(input, 0x07)
		d := newDispatcher()
		New().Advance(d, input)
		if len(d.events) != 1 || d.events[0].kind != seqOsc {
			t.Fatalf("%s: events=%s", tc.name, seqsString(d.events))
		}
		params := d.events[0].oscParams
		if len(params) != tc.n {
			t.Fatalf("%s: params=%d want %d (%q)", tc.name, len(params), tc.n, params)
		}
		if string(params[tc.n-1]) != payload {
			t.Fatalf("%s: last param=%q want %q", tc.name, params[tc.n-1], payload)
		}
	}
}

func TestOSC9ProgressStillSplits(t *testing.T) {
	d := newDispatcher()
	New().Advance(d, []byte("\x1b]9;4;1;50\x07"))
	if len(d.events) != 1 || d.events[0].kind != seqOsc {
		t.Fatalf("events=%s", seqsString(d.events))
	}
	if got := len(d.events[0].oscParams); got != 4 {
		t.Fatalf("params=%d want 4 (%q)", got, d.events[0].oscParams)
	}
}

func TestOSCVerbatimContinuationRoundTrip(t *testing.T) {
	for _, input := range []string{
		"\x1b]8;id=1;https://x.dev/a;b",
		"\x1b]7;/tmp/a;b",
		"\x1b]777;notify;T;Body;More",
	} {
		src := New()
		src.Advance(newDispatcher(), []byte(input))
		cont, ok := src.Continuation()
		if !ok {
			t.Fatalf("%q: continuation unavailable", input)
		}
		dst := New()
		d := newDispatcher()
		dst.Advance(d, cont)
		dst.Advance(d, []byte("\x07"))
		if len(d.events) != 1 || d.events[0].kind != seqOsc || string(d.events[0].oscParams[len(d.events[0].oscParams)-1]) == "" {
			t.Fatalf("%q: reconstructed dispatch=%s", input, seqsString(d.events))
		}
	}
}
