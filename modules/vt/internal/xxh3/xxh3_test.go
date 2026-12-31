package xxh3

import (
	"encoding/hex"
	"testing"
)

// TestKittyVectors pins the two hashes OSC 5113 rsync uses, matching Tern's rust xxhash vectors.
func TestKittyVectors(t *testing.T) {
	if got := Hash([]byte("abcd")); got != 7_248_448_420_886_124_688 {
		t.Fatalf("xxh3_64(abcd)=%d", got)
	}
	sum := Hash128([]byte("abcd")).Bytes()
	if got := hex.EncodeToString(sum[:]); got != "8d6b60383dfa90c21be79eecd1b1353d" {
		t.Fatalf("xxh3_128(abcd)=%s", got)
	}
}

func TestStreamingMatchesOneShot(t *testing.T) {
	data := make([]byte, 4096)
	for i := range data {
		data[i] = byte(i*31 + 7)
	}
	h := New()
	_, _ = h.Write(data[:100])
	_, _ = h.Write(data[100:])
	if got, want := h.Sum64(), Hash(data); got != want {
		t.Fatalf("Sum64=%d want %d", got, want)
	}
	h128 := New128()
	_, _ = h128.Write(data[:1000])
	_, _ = h128.Write(data[1000:])
	if got, want := h128.Sum128(), Hash128(data); got != want {
		t.Fatalf("Sum128=%v want %v", got, want)
	}
}

// TestHashStreamingMatchesOneShotAllLengths drives every length across the
// short/long branches (0..600 covers the 1-3/4-8/9-16/17-128/129-240/241+
// switches plus several stripes) under several seeds and chunk splits.
func TestHashStreamingMatchesOneShotAllLengths(t *testing.T) {
	data := make([]byte, 600)
	for i := range data {
		data[i] = byte(i*97 + 41)
	}
	seeds := []uint64{0, 1, 0x9E3779B185EBCA87}
	splits := []int{1, 3, 7, 16, 64, 241, 1024}
	for _, seed := range seeds {
		for n := 0; n <= len(data); n++ {
			want64 := HashSeed(data[:n], seed)
			want128 := Hash128Seed(data[:n], seed)
			if seed == 0 {
				if got := Hash(data[:n]); got != want64 {
					t.Fatalf("Hash(n=%d)=%d != HashSeed(0)=%d", n, got, want64)
				}
				if got := Hash128(data[:n]); got != want128 {
					t.Fatalf("Hash128(n=%d) != Hash128Seed(0)", n)
				}
			}
			if got := HashStringSeed(string(data[:n]), seed); got != want64 {
				t.Fatalf("HashStringSeed(n=%d, seed=%d)=%d want %d", n, seed, got, want64)
			}
			if got := HashString128Seed(string(data[:n]), seed); got != want128 {
				t.Fatalf("HashString128Seed(n=%d, seed=%d) mismatch", n, seed)
			}
			for _, size := range splits {
				h, hStr := NewSeed(seed), NewSeed(seed)
				h128, h128Str := NewSeed128(seed), NewSeed128(seed)
				for off := 0; off < n; off += size {
					end := min(off+size, n)
					if _, err := h.Write(data[off:end]); err != nil {
						t.Fatalf("Write: %v", err)
					}
					if _, err := hStr.WriteString(string(data[off:end])); err != nil {
						t.Fatalf("WriteString: %v", err)
					}
					if _, err := h128.Write(data[off:end]); err != nil {
						t.Fatalf("Write128: %v", err)
					}
					if _, err := h128Str.WriteString(string(data[off:end])); err != nil {
						t.Fatalf("WriteString128: %v", err)
					}
				}
				if got := h.Sum64(); got != want64 {
					t.Fatalf("stream64(n=%d,seed=%d,chunk=%d)=%d want %d", n, seed, size, got, want64)
				}
				if got := hStr.Sum64(); got != want64 {
					t.Fatalf("stream64-string(n=%d,seed=%d,chunk=%d)=%d want %d", n, seed, size, got, want64)
				}
				if got := h128.Sum128(); got != want128 {
					t.Fatalf("stream128(n=%d,seed=%d,chunk=%d) mismatch", n, seed, size)
				}
				if got := h128Str.Sum128(); got != want128 {
					t.Fatalf("stream128-string(n=%d,seed=%d,chunk=%d) mismatch", n, seed, size)
				}
			}
		}
	}
}

// TestHasherResetAndSum pins Reset/ResetSeed and Sum's append semantics.
func TestHasherResetAndSum(t *testing.T) {
	data := []byte("the quick brown fox jumps over the lazy dog")
	h := New()
	h.Write(data)
	first := h.Sum64()
	if got := h.Sum64(); got != first {
		t.Fatalf("Sum64 not idempotent: %d vs %d", got, first)
	}
	if out := h.Sum([]byte{1, 2}); len(out) != 10 || out[0] != 1 || out[1] != 2 {
		t.Fatalf("Sum append prefix = %x", out)
	}
	h.Reset()
	h.Write(data)
	if got := h.Sum64(); got != first {
		t.Fatalf("Reset Sum64=%d want %d", got, first)
	}
	h.ResetSeed(7)
	h.Write(data)
	if got, want := h.Sum64(), HashSeed(data, 7); got != want {
		t.Fatalf("ResetSeed Sum64=%d want %d", got, want)
	}
	h128 := New128()
	h128.Write(data)
	first128 := h128.Sum128()
	if out := h128.Sum([]byte{3}); len(out) != 17 || out[0] != 3 {
		t.Fatalf("Sum128 append prefix = %x", out)
	}
	h128.Reset()
	h128.WriteString(string(data))
	if got := h128.Sum128(); got != first128 {
		t.Fatalf("Reset128 mismatch")
	}
	if h.BlockSize() <= 0 || h.Size() != 8 || h128.BlockSize() <= 0 || h128.Size() != 16 {
		t.Fatalf("hasher sizes: %d %d %d %d", h.BlockSize(), h.Size(), h128.BlockSize(), h128.Size())
	}
}
