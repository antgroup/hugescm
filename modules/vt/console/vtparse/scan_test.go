package vtparse

import (
	"math/rand"
	"testing"
)

// TestScanGroundTextParity pins the SWAR scanner to the scalar predicate for singles, random windows, and the boundaries most likely to break the borrows.
func TestScanGroundTextParity(t *testing.T) {
	forceScalarGround = false
	defer func() { forceScalarGround = false }()

	for c := range 256 {
		b := []byte{byte(c)}
		if got, want := scanGroundText(b), scalarGroundText(b); got != want {
			t.Fatalf("byte %#x: scan=%d want %d", c, got, want)
		}
	}

	targeted := [][]byte{
		{0x7e, 0x7f, 0x80, 0xff},
		{0x00, 0x7f, 0x41, 0x42},
		{0x1f, 0x80, 0x7f, 0x20},
		{0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x1b},
		{0x80, 0x81, 0x82, 0x83, 0x84, 0x85, 0x86, 0x87},
		{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x00},
	}
	for _, b := range targeted {
		if got, want := scanGroundText(b), scalarGroundText(b); got != want {
			t.Fatalf("% x: scan=%d want %d", b, got, want)
		}
	}

	rnd := rand.New(rand.NewSource(1))
	for iter := range 200000 {
		n := rnd.Intn(64)
		b := make([]byte, n)
		for i := range b {
			switch rnd.Intn(4) {
			case 0:
				b[i] = byte(rnd.Intn(0x20))
			case 1:
				b[i] = byte(0x20 + rnd.Intn(0x60))
			case 2:
				b[i] = byte(rnd.Intn(256))
			default:
				b[i] = [...]byte{0x7e, 0x7f, 0x80, 0xff}[rnd.Intn(4)]
			}
		}
		if got, want := scanGroundText(b), scalarGroundText(b); got != want {
			t.Fatalf("iter %d % x: scan=%d want %d", iter, b, got, want)
		}
	}
}

// TestFeedGroundFastPathParity pins the whole parser: the SWAR fast path and the scalar per-byte loop must emit identical event streams for random input.
func TestFeedGroundFastPathParity(t *testing.T) {
	rnd := rand.New(rand.NewSource(2))
	events := func(b []byte) string {
		p := New()
		out := p.Feed(b)
		s := ""
		for _, e := range out {
			s += string(rune(e.Kind)) + ":" + string(rune(e.Final)) + ":" + string(e.Text) + ":" + e.Payload + "|"
			for _, v := range e.Params {
				s += string(rune(v))
			}
			s += "/" + string(e.Inter) + ":" + string(e.Private) + ";"
		}
		return s
	}
	for iter := range 20000 {
		n := rnd.Intn(128)
		b := make([]byte, n)
		for i := range b {
			switch rnd.Intn(5) {
			case 0:
				b[i] = byte(rnd.Intn(0x20))
			case 1:
				b[i] = byte(0x20 + rnd.Intn(0x60))
			case 2:
				b[i] = byte(rnd.Intn(256))
			case 3:
				b[i] = 0x1b
			default:
				b[i] = [...]byte{0x7f, 0x80, 0xe4, 0xb8, 0x96}[rnd.Intn(5)]
			}
		}
		forceScalarGround = true
		want := events(b)
		forceScalarGround = false
		got := events(b)
		if got != want {
			t.Fatalf("iter %d % x:\n fast=%q\n scal=%q", iter, b, got, want)
		}
	}
}
