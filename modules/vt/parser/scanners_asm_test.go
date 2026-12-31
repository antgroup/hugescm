package parser

import (
	"bytes"
	"math/rand"
	"testing"
)

// TestFindNonPrintableMatchesSWAR pins the vector scanner against the always-compiled SWAR reference.
func TestFindNonPrintableMatchesSWAR(t *testing.T) {
	stops := []byte{0x00, 0x01, 0x1f, 0x7f, 0x80, 0x81, 0xfe, 0xff}
	for off := range 16 {
		for prefix := 0; prefix <= 64; prefix++ {
			for _, stop := range stops {
				buf := bytes.Repeat([]byte{'a'}, off+prefix+17)
				buf[off+prefix] = stop
				for _, tail := range []int{0, 1, 7, 15, 16} {
					got := findNonPrintable(buf[off : off+prefix+1+tail])
					want := swarFindNonPrintable(buf[off : off+prefix+1+tail])
					if got != want {
						t.Fatalf("off %d prefix %d stop %#x tail %d: got %d want %d", off, prefix, stop, tail, got, want)
					}
					if got != prefix {
						t.Fatalf("off %d prefix %d stop %#x tail %d: got %d want stop %d", off, prefix, stop, tail, got, prefix)
					}
				}
			}
		}
	}

	for n := 0; n <= 256; n++ {
		buf := bytes.Repeat([]byte{'~'}, n)
		if got, want := findNonPrintable(buf), n; got != want {
			t.Fatalf("all printable n %d: got %d want %d", n, got, want)
		}
	}

	rng := rand.New(rand.NewSource(20261214))
	for range 20000 {
		n := rng.Intn(400)
		buf := make([]byte, n)
		for i := range buf {
			buf[i] = byte(rng.Intn(256))
		}
		if got, want := findNonPrintable(buf), swarFindNonPrintable(buf); got != want {
			t.Fatalf("random n %d: got %d want %d buf %x", n, got, want, buf)
		}
		if got, want := findNonPrintableAfterWord(buf), swarFindNonPrintable(buf); got != want {
			t.Fatalf("afterword n %d: got %d want %d buf %x", n, got, want, buf)
		}
	}
}

func BenchmarkFindNonPrintable(b *testing.B) {
	buf := bytes.Repeat([]byte("the quick brown fox jumps over the lazy dog 0123456789 lorem ipsum dolor sit amet\r\n"), 4096)
	b.SetBytes(int64(len(buf)))
	b.ReportAllocs()
	for b.Loop() {
		_ = findNonPrintable(buf)
	}
}
