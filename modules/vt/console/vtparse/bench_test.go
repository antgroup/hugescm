package vtparse

import (
	"bytes"
	"testing"
)

// feedBench runs one Feed per iteration over a fixed corpus; the corpus has a control boundary per line so textBuf stays bounded.
func feedBench(b *testing.B, input []byte, scalar bool) {
	b.Helper()
	forceScalarGround = scalar
	defer func() { forceScalarGround = false }()
	p := New()
	b.SetBytes(int64(len(input)))
	b.ResetTimer()
	for range b.N {
		p.Feed(input)
	}
}

var benchASCII = bytes.Repeat([]byte("The quick brown fox jumps over the lazy dog 0123456789\r\n"), 8192)
var benchCJK = bytes.Repeat([]byte("你好世界，终端镜像解析器。\r\n"), 8192)
var benchLong = bytes.Repeat([]byte("The quick brown fox jumps over the lazy dog 0123456789"), 2048)

func BenchmarkFeedGroundASCII(b *testing.B) {
	b.Run("scalar", func(b *testing.B) { feedBench(b, benchASCII, true) })
	b.Run("swar", func(b *testing.B) { feedBench(b, benchASCII, false) })
}

func BenchmarkFeedGroundCJK(b *testing.B) {
	b.Run("scalar", func(b *testing.B) { feedBench(b, benchCJK, true) })
	b.Run("swar", func(b *testing.B) { feedBench(b, benchCJK, false) })
}

// BenchmarkFeedGroundLong measures one long control-free text run, where the vector scanner engages.
func BenchmarkFeedGroundLong(b *testing.B) {
	b.Run("scalar", func(b *testing.B) { feedBench(b, benchLong, true) })
	b.Run("swar", func(b *testing.B) { feedBench(b, benchLong, false) })
}
