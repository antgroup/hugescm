//go:build amd64 || arm64

package parser

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

func simdCorpus(unit string, n int) []byte {
	b := []byte(strings.Repeat(unit, n/len(unit)))
	for len(b) < n {
		b = append(b, 'a')
	}
	return b
}

func simdAppend(src []byte, scalar bool) ([]rune, bool) {
	old := forceScalarUTF8
	forceScalarUTF8 = scalar
	dst, ok := appendValidRunes(nil, src)
	forceScalarUTF8 = old
	return dst, ok
}

func checkSIMD(t *testing.T, src []byte) {
	t.Helper()
	got, ok := simdAppend(src, false)
	want, ok2 := simdAppend(src, true)
	if ok != ok2 {
		t.Fatalf("ok mismatch len=%d: asm %v scalar %v", len(src), ok, ok2)
	}
	if !ok {
		return
	}
	if !runesEqual(got, want) {
		t.Fatalf("runes mismatch len=%d: asm % x scalar % x", len(src), got, want)
	}
	if want2 := refRunes(src); !runesEqual(got, want2) {
		t.Fatalf("stdlib mismatch len=%d", len(src))
	}
}

func TestSIMDUTF8Convert(t *testing.T) {
	var b2, b3, b4 []byte
	for r := rune(0); r <= 0x7ff; r++ {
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
		for start := 0; start+80 <= len(src); start += 4096 {
			end := min(start+200000, len(src))
			checkSIMD(t, src[start:end])
		}
	}
}

func TestSIMDUTF8Corpora(t *testing.T) {
	for _, u := range []string{
		"abcdefghij",
		"终端渲染器必须保持解析器到屏幕模型的链路稳定。",
		"😀🚀🎉🌍🔥🧪🛠️📦🎯🧭",
		"Build 完成: 耗时 12.3s ✅ — see /tmp/crane-日志.txt\n",
	} {
		for n := 80; n <= 4096; n++ {
			checkSIMD(t, simdCorpus(u, n))
		}
	}
}

func TestSIMDUTF8BoundaryLengths(t *testing.T) {
	unit := []byte("终端Build 😀 a。x")
	for n := 0; n <= 400; n++ {
		b := make([]byte, n)
		for i := range b {
			b[i] = unit[i%len(unit)]
		}
		checkSIMD(t, b)
		// Truncating mid-sequence must agree with scalar.
		if n > 0 {
			checkSIMD(t, b[:n-1])
		}
	}
}

func TestSIMDUTF8Mutations(t *testing.T) {
	for _, unit := range []string{"ä", "中", "😀", "a", "终端Build 😀 a。"} {
		base := []byte(strings.Repeat(unit, 400/len(unit)))
		for pos := 0; pos < 260 && pos < len(base); pos++ {
			for v := range 256 {
				b := append([]byte(nil), base...)
				b[pos] = byte(v)
				checkSIMD(t, b)
			}
		}
	}
}

func TestSIMDUTF8WindowStraddle(t *testing.T) {
	seqs := [][]byte{
		[]byte("ä"), []byte("中"), []byte("😀"),
		[]byte("\xc3a"), []byte("\xe4\xb8a"), []byte("\xf0\x9fa"), []byte("\xe0\x80\xaf"),
	}
	for _, s := range seqs {
		for start := 0; start <= 96; start++ {
			src := append([]byte(strings.Repeat("a", start)), s...)
			src = append(src, []byte(strings.Repeat("b", 200))...)
			checkSIMD(t, src)
		}
	}
	for start := range 48 {
		src := []byte(strings.Repeat("a", start) + strings.Repeat("中", 120))
		checkSIMD(t, src)
	}
}

func TestSIMDUTF8Random(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for range 20000 {
		n := 80 + rng.Intn(2000)
		b := make([]byte, 0, n+4)
		for len(b) < n {
			r := rune(rng.Intn(0x110000))
			if r >= 0xd800 && r <= 0xdfff {
				r = 0x20
			}
			b = utf8.AppendRune(b, r)
		}
		checkSIMD(t, b)
		checkSIMD(t, b[:n])
		b[rng.Intn(n)] = byte(rng.Intn(256))
		checkSIMD(t, b)
	}
}

func TestSIMDUTF8InvalidClasses(t *testing.T) {
	cases := [][]byte{
		{0x80}, {0xbf}, {0xc0, 0x80}, {0xc1, 0xbf},
		{0xe0, 0x80, 0x80}, {0xed, 0xa0, 0x80},
		{0xf0, 0x80, 0x80, 0x80}, {0xf4, 0x90, 0x80, 0x80},
		{0xf5, 0x80, 0x80, 0x80}, {0xf8, 0x80, 0x80, 0x80},
		{0xfe}, {0xff}, {0xc2}, {0xe4, 0xb8}, {0xf0, 0x9f, 0x98},
	}
	pad := []byte(strings.Repeat("a", 100))
	for _, c := range cases {
		for off := 0; off < 100; off += 7 {
			src := append(append(append([]byte(nil), pad[:off]...), c...), pad[off:]...)
			checkSIMD(t, src)
		}
	}
}
