package crosswords

import "testing"

func TestPNGDecodedLenRejectsOverflow(t *testing.T) {
	hdr := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"), 0, 0, 0, 1, 0, 0, 0, 1)
	if n, ok := pngDecodedLen(hdr); !ok || n != 4 {
		t.Fatalf("1x1 RGBA len = %d, %v", n, ok)
	}
	big := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"),
		0x80, 0, 0, 0, 0x80, 0, 0, 0)
	if n, ok := pngDecodedLen(big); !ok || n <= uint64(kittyStorageLimit) {
		t.Fatalf("overflowing PNG dimensions len = %d, %v", n, ok)
	}
}
