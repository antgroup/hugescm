package vtinput

import "testing"

// TestWindowBufferSizeRecord pins the 20-byte INPUT_RECORD layout for a size event (type at 0, little-endian COORD at 4, zero padding).
func TestWindowBufferSizeRecord(t *testing.T) {
	for _, tc := range []struct {
		x, y int16
	}{
		{123, 32},  // realistic
		{0, 0},     // degenerate zero
		{300, 600}, // high bytes set (exercises LE 2-byte encode)
	} {
		b := WindowBufferSizeRecord(tc.x, tc.y)
		if b[0] != 0x04 {
			t.Fatalf("%dx%d: EventType low byte=0x%x want 0x04", tc.x, tc.y, b[0])
		}
		if b[1] != 0 {
			t.Fatalf("%dx%d: EventType high byte=0x%x want 0x00", tc.x, tc.y, b[1])
		}
		if b[2] != 0 || b[3] != 0 {
			t.Fatalf("%dx%d: padding b[2:4]=%x want 0x0000", tc.x, tc.y, b[2:4])
		}
		ux, uy := uint16(tc.x), uint16(tc.y)
		if b[4] != byte(ux) || b[5] != byte(ux>>8) {
			t.Fatalf("%dx%d: dwSize.X bytes=%x want %x", tc.x, tc.y, b[4:6], []byte{byte(ux), byte(ux >> 8)})
		}
		if b[6] != byte(uy) || b[7] != byte(uy>>8) {
			t.Fatalf("%dx%d: dwSize.Y bytes=%x want %x", tc.x, tc.y, b[6:8], []byte{byte(uy), byte(uy >> 8)})
		}
		for i := 8; i < 20; i++ {
			if b[i] != 0 {
				t.Fatalf("%dx%d: union padding byte %d=0x%x want 0x00", tc.x, tc.y, i, b[i])
			}
		}
	}
}
