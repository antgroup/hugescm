package crosswords

import (
	"bytes"
	"testing"
)

// keyboard_mode_snapshot_test.go — kitty keyboard state follows the screen on alt swaps and survives both snapshot formats.

func TestAltSwapSyncsKittyModeBits(t *testing.T) {
	term := newTerm(5, 10, 0)
	var pty bytes.Buffer
	term.SetPTYWriter(&pty)
	feed(term, "\x1b[>5u")
	if got := term.currentKeyboardMode(); got != 5 {
		t.Fatalf("primary keyboard mode = %d, want 5", got)
	}
	if !term.Mode().Has(modeFromKeyboardMode(5)) {
		t.Fatalf("primary Mode missing kitty flags: %#x", term.Mode())
	}
	feed(term, "\x1b[?1049h")
	if got := term.currentKeyboardMode(); got != 0 {
		t.Fatalf("alt keyboard mode = %d, want 0", got)
	}
	if term.Mode().Has(kittyKeyboardModeMask) {
		t.Fatalf("alt left primary kitty bits in Mode: %#x", term.Mode())
	}
	feed(term, "\x1b[>3u")
	feed(term, "\x1b[?1049l")
	if got := term.currentKeyboardMode(); got != 5 {
		t.Fatalf("primary keyboard mode after leaving alt = %d, want 5", got)
	}
	if !term.Mode().Has(modeFromKeyboardMode(5)) {
		t.Fatalf("primary Mode after leaving alt = %#x, want kitty flags for 5", term.Mode())
	}
	feed(term, "\x1b[?u")
	if got := pty.String(); !bytes.Contains([]byte(got), []byte("\x1b[?5u")) {
		t.Fatalf("CSI ? u reply = %q, want ?5u", got)
	}
}

func TestFormatStateRestoresKeyboardModes(t *testing.T) {
	src := newTerm(4, 8, 0)
	feed(src, "\x1b[>5u\x1b[?1049h\x1b[>3u\x1b[?1049l\x1b[>4;2m")
	blob := src.FormatState()
	if len(blob) == 0 {
		t.Fatal("empty FormatState blob")
	}
	dst := newTerm(4, 8, 0)
	feed(dst, string(blob))
	if got := dst.currentKeyboardMode(); got != 5 {
		t.Fatalf("restored primary keyboard mode = %d, want 5", got)
	}
	if !dst.Mode().Has(modeFromKeyboardMode(5)) {
		t.Fatalf("restored Mode = %#x, want kitty flags for 5", dst.Mode())
	}
	if dst.modifyOtherKeys != 2 {
		t.Fatalf("restored modifyOtherKeys = %d, want 2", dst.modifyOtherKeys)
	}
	feed(dst, "\x1b[?1049h")
	if got := dst.currentKeyboardMode(); got != 3 {
		t.Fatalf("restored alt keyboard mode = %d, want 3", got)
	}
	feed(dst, "\x1b[?1049l")
	if got := dst.currentKeyboardMode(); got != 5 {
		t.Fatalf("primary after alt round trip = %d, want 5", got)
	}
}

func TestFormatStateRestoresActiveAltKeyboardMode(t *testing.T) {
	src := newTerm(4, 8, 0)
	feed(src, "\x1b[?1049h\x1b[>6u")
	blob := src.FormatState()
	dst := newTerm(4, 8, 0)
	feed(dst, string(blob))
	if !dst.Mode().Has(ModeAltScreen) {
		t.Fatal("restored terminal is not on the alt screen")
	}
	if got := dst.currentKeyboardMode(); got != 6 {
		t.Fatalf("restored alt keyboard mode = %d, want 6", got)
	}
	feed(dst, "\x1b[?1049l")
	if got := dst.currentKeyboardMode(); got != 0 {
		t.Fatalf("primary after leaving restored alt = %d, want 0", got)
	}
}

func TestStateBinaryRoundTripsKeyboardStacks(t *testing.T) {
	src := newTerm(6, 20, 100)
	feed(src, "\x1b[>1u\x1b[>2u\x1b[>3u\x1b[?1049h\x1b[>4u\x1b[?1049l\x1b[>4;2m")
	roundTripStateBinary(t, src)
	// Ring-wrapped stacks and a nonzero inactive screen state must survive too.
	feed(src, "\x1b[>1u\x1b[>2u\x1b[>3u\x1b[>4u\x1b[>5u\x1b[>6u\x1b[>7u\x1b[>8u")
	roundTripStateBinary(t, src)
}

func roundTripStateBinary(t *testing.T, src *Crosswords) {
	t.Helper()
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused a graphics-free terminal")
	}
	dst := newTerm(6, 20, 100)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	assertSameState(t, src, dst)
}
