package parser

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func refRunes(src []byte) []rune {
	out := make([]rune, 0, len(src))
	for _, r := range string(src) {
		out = append(out, r)
	}
	return out
}

func checkScalar(t *testing.T, src []byte) {
	t.Helper()
	dst, ok := appendValidRunesScalar(nil, src)
	want := utf8.Valid(src)
	if ok != want {
		t.Fatalf("ok mismatch % x: got %v want %v", src, ok, want)
	}
	if !ok {
		return
	}
	if !runesEqual(dst, refRunes(src)) {
		t.Fatalf("runes mismatch % x: got % x", src, dst)
	}
}

func TestAppendValidRunesScalarExhaustive(t *testing.T) {
	b := make([]byte, 4)
	for x := range 1 << 8 {
		b[0] = byte(x)
		checkScalar(t, b[:1])
	}
	for x := range 1 << 16 {
		b[0], b[1] = byte(x), byte(x>>8)
		checkScalar(t, b[:2])
	}
	if !testing.Short() {
		for x := range 1 << 24 {
			b[0], b[1], b[2] = byte(x), byte(x>>8), byte(x>>16)
			checkScalar(t, b[:3])
		}
	}
}

func TestAppendValidRunesScalarAllCodepoints(t *testing.T) {
	var b2, b3, b4 []byte
	for r := rune(0); r <= 0x7f; r++ {
		b2 = utf8.AppendRune(b2, r)
	}
	for r := rune(0x80); r <= 0x7ff; r++ {
		b2 = utf8.AppendRune(b2, r)
	}
	for r := rune(0x800); r <= 0xffff; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		b3 = utf8.AppendRune(b3, r)
	}
	for r := rune(0x10000); r <= 0x10ffff; r++ {
		b4 = utf8.AppendRune(b4, r)
	}
	for _, src := range [][]byte{b2, b3, b4} {
		dst, ok := appendValidRunesScalar(nil, src)
		if !ok || !runesEqual(dst, refRunes(src)) {
			t.Fatalf("all-codepoints len=%d failed", len(src))
		}
	}
}

func TestAppendValidRunesScalarInvalidClasses(t *testing.T) {
	cases := [][]byte{
		{0x80}, {0xbf}, {0xc0, 0x80}, {0xc1, 0xbf},
		{0xe0, 0x80, 0x80}, {0xe0, 0x9f, 0xbf},
		{0xed, 0xa0, 0x80}, {0xed, 0xbf, 0xbf},
		{0xf0, 0x80, 0x80, 0x80}, {0xf0, 0x8f, 0xbf, 0xbf},
		{0xf4, 0x90, 0x80, 0x80}, {0xf5, 0x80, 0x80, 0x80},
		{0xf8, 0x80, 0x80, 0x80}, {0xfc, 0x80, 0x80, 0x80, 0x80},
		{0xfe}, {0xff}, {0xc2}, {0xe4, 0xb8}, {0xf0, 0x9f, 0x98},
		[]byte("ok\xc3"), []byte("ok\xe4\xb8"), []byte("ok\xf0\x9f\x98"),
		[]byte("ok\x80"), []byte("ok\xc0\xaf"), []byte("ok\xed\xa0\x80"),
	}
	for _, src := range cases {
		if dst, ok := appendValidRunesScalar(nil, src); ok {
			t.Fatalf("% x accepted as % x", src, dst)
		}
	}
}

func TestAppendValidRunesScalarLengths(t *testing.T) {
	units := []string{
		"a", "ä", "中", "😀",
		"Build 完成: 耗时 12.3s ✅ — see /tmp/crane-日志.txt\n",
	}
	for _, u := range units {
		for n := 0; n <= 200; n++ {
			src := []byte(strings.Repeat(u, n))
			checkScalar(t, src)
			if len(src) > 0 {
				checkScalar(t, src[:len(src)-1])
			}
		}
	}
}

func TestDecodeCodepointsMatchesSlow(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for range 50000 {
		n := rng.Intn(96)
		b := make([]byte, 0, n+4)
		if n > 0 && rng.Intn(2) == 0 {
			for len(b) < n {
				r := rune(rng.Intn(0x110000))
				if r >= 0xd800 && r <= 0xdfff {
					r = 0x20
				}
				b = utf8.AppendRune(b, r)
			}
			b = b[:min(n, len(b))]
		} else {
			b = b[:n]
			rng.Read(b)
		}
		prFast := New()
		prFast.decodeCodepoints(b)
		prSlow := New()
		prSlow.decodeCodepointsSlow(b)
		if !runesEqual(prFast.decodeBuf, prSlow.decodeBuf) {
			t.Fatalf("decode mismatch % x: fast % x slow % x", b, prFast.decodeBuf, prSlow.decodeBuf)
		}
	}
}

func TestDecodeCodepointsLongFuzz(t *testing.T) {
	rng := rand.New(rand.NewSource(12))
	for range 300 {
		n := 1000 + rng.Intn(20000)
		b := make([]byte, 0, n+4)
		for len(b) < n {
			r := rune(rng.Intn(0x110000))
			if r >= 0xd800 && r <= 0xdfff {
				r = 0x20
			}
			b = utf8.AppendRune(b, r)
		}
		for range 4 {
			b[rng.Intn(len(b))] = byte(rng.Intn(256))
		}
		prFast := New()
		prFast.decodeCodepoints(b)
		prSlow := New()
		prSlow.decodeCodepointsSlow(b)
		if !runesEqual(prFast.decodeBuf, prSlow.decodeBuf) {
			t.Fatalf("long fuzz mismatch len=%d", len(b))
		}
	}
}
