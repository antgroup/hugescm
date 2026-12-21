package condrv

import (
	"testing"
	"unsafe"
)

// TestEncodeClearPacket pins the PTY_SIGNAL_CLEAR_WINDOW wire shape: unsigned short[2] = {opcode, keepCursorRow?1:0}.
func TestEncodeClearPacket(t *testing.T) {
	if got, want := EncodeClearPacket(false), [2]uint16{2, 0}; got != want {
		t.Fatalf("clear packet (keep=false) = %v, want %v", got, want)
	}
	if got, want := EncodeClearPacket(true), [2]uint16{2, 1}; got != want {
		t.Fatalf("clear packet (keep=true) = %v, want %v", got, want)
	}
	if got, want := unsafe.Sizeof(EncodeClearPacket(false)), uintptr(4); got != want {
		t.Fatalf("clear packet size = %d, want %d", got, want)
	}
}

// TestEncodeResizePacket pins the PTY_SIGNAL_RESIZE_WINDOW wire shape and SHORT clamping.
func TestEncodeResizePacket(t *testing.T) {
	if got, want := EncodeResizePacket(80, 25), [3]uint16{8, 80, 25}; got != want {
		t.Fatalf("resize packet = %v, want %v", got, want)
	}
	if got, want := EncodeResizePacket(40000, 50000), [3]uint16{8, 32767, 32767}; got != want {
		t.Fatalf("clamped resize packet = %v, want %v", got, want)
	}
	if got, want := unsafe.Sizeof(EncodeResizePacket(1, 1)), uintptr(6); got != want {
		t.Fatalf("resize packet size = %d, want %d", got, want)
	}
}

// TestPtySignalIDs pins the opcodes against winconpty.h:46-49.
func TestPtySignalIDs(t *testing.T) {
	if ptySignalClearWindow != 2 {
		t.Errorf("PTY_SIGNAL_CLEAR_WINDOW = %d, want 2", ptySignalClearWindow)
	}
	if ptySignalResizeWindow != 8 {
		t.Errorf("PTY_SIGNAL_RESIZE_WINDOW = %d, want 8", ptySignalResizeWindow)
	}
}
