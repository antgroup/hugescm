package runeconv

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func TestAppendValidRunesParity(t *testing.T) {
	cases := []string{
		"",
		"a",
		strings.Repeat("a", 79),
		strings.Repeat("a", 80),
		strings.Repeat("a", 81),
		strings.Repeat("你好世界", 40),
		strings.Repeat("😀é", 30),
		strings.Repeat("mixed ascii 中文 😀", 30),
	}
	invalid := []string{
		"\xff",
		"\xc0\x80",
		"\xed\xa0\x80",
		"\xf4\x90\x80\x80",
		strings.Repeat("a", 80) + "\xff",
		strings.Repeat("a", 80) + "\xe4\xb8",
	}
	for _, s := range cases {
		got, ok := AppendValidRunes(nil, []byte(s))
		want, wantOK := AppendValidRunesScalar(nil, []byte(s))
		if ok != wantOK || !slices.Equal(got, want) {
			t.Fatalf("parity for %q: ok=%v/%v runes equal=%v", s, ok, wantOK, slices.Equal(got, want))
		}
	}
	for _, s := range invalid {
		if _, ok := AppendValidRunes(nil, []byte(s)); ok {
			t.Fatalf("simd accepted invalid %q", s)
		}
		if _, ok := AppendValidRunesScalar(nil, []byte(s)); ok {
			t.Fatalf("scalar accepted invalid %q", s)
		}
	}
	rng := rand.New(rand.NewSource(1))
	buf := make([]byte, 256)
	for i := range 2000 {
		n := rng.Intn(len(buf))
		rng.Read(buf[:n])
		got, ok := AppendValidRunes(nil, buf[:n])
		want, wantOK := AppendValidRunesScalar(nil, buf[:n])
		if ok != wantOK {
			t.Fatalf("random parity at case %d (n=%d): ok=%v/%v", i, n, ok, wantOK)
		}
		if ok && !slices.Equal(got, want) {
			t.Fatalf("random rune parity at case %d (n=%d)", i, n)
		}
	}
}

func BenchmarkAppendValidRunes(b *testing.B) {
	data := []byte(strings.Repeat("mixed ascii 中文 😀 é ", 64))
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for b.Loop() {
		if _, ok := AppendValidRunes(nil, data); !ok {
			b.Fatal("decode failed")
		}
	}
}

func BenchmarkAppendValidRunesScalar(b *testing.B) {
	data := []byte(strings.Repeat("mixed ascii 中文 😀 é ", 64))
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for b.Loop() {
		if _, ok := AppendValidRunesScalar(nil, data); !ok {
			b.Fatal("decode failed")
		}
	}
}

// TestAppendValidRunesPreservesPrefix pins the append contract: a non-empty dst keeps its prefix inside and outside the SIMD path.
func TestAppendValidRunesPreservesPrefix(t *testing.T) {
	for _, s := range []string{"abc", strings.Repeat("mixed ascii 中文 😀 ", 16)} {
		prefix := []rune{'P', 'R'}
		dst := append(append([]rune(nil), prefix...), make([]rune, 0, 16)...)
		got, ok := AppendValidRunes(dst, []byte(s))
		if !ok {
			t.Fatalf("AppendValidRunes(%d bytes) rejected", len(s))
		}
		want := append(append([]rune(nil), prefix...), []rune(s)...)
		if !slices.Equal(got, want) {
			t.Fatalf("prefix lost for %d bytes: got %q want %q", len(s), got, want)
		}
	}
}
