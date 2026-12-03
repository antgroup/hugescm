package parser_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// benchUTF8Corpus builds a valid UTF-8 corpus padded with ASCII to an exact size.
func benchUTF8Corpus(unit string, kib int) []byte {
	b := []byte(strings.Repeat(unit, (kib<<10)/len(unit)))
	for len(b) < kib<<10 {
		b = append(b, 'a')
	}
	return b
}

// benchmarkAdvance runs the full parse on one corpus with a fresh model per iteration.
func benchmarkAdvance(b *testing.B, corpus []byte) {
	b.SetBytes(int64(len(corpus)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		term := crosswords.New(24, 80, 1024, crosswords.CursorShapeBlock)
		parser.New().Advance(term, corpus)
	}
}

// BenchmarkAdvanceUTF8 measures the decoder on CJK/emoji/mixed output end to end.
func BenchmarkAdvanceUTF8(b *testing.B) {
	units := []struct {
		name string
		text string
	}{
		{"cjk", "终端渲染器必须保持解析器到屏幕模型的链路稳定，中文文本用于测试多字节解码性能。\r\n"},
		{"emoji", "😀🚀🎉🌍🔥🧪🛠️📦🎯🧭 terminal output 日志 emoji 混排\r\n"},
		{"mixed", "Build 完成: 耗时 12.3s ✅ — see /tmp/crane-日志.txt for details.\r\n"},
	}
	for _, u := range units {
		b.Run(u.name, func(b *testing.B) {
			benchmarkAdvance(b, benchUTF8Corpus(u.text, 512))
		})
	}
}

// BenchmarkAdvanceUTF8Real guards against repeated-unit bias: varied CJK and ASCII/CJK mixed lines.
func BenchmarkAdvanceUTF8Real(b *testing.B) {
	varied := make([]byte, 0, 512<<10)
	for r := rune(0x4E00); len(varied)+4 <= 512<<10; r++ {
		if r > 0x9FFF {
			r = 0x4E00
		}
		varied = utf8.AppendRune(varied, r)
	}
	lines := []string{
		"$ git status --short\r\n",
		"On branch tech-v5, 工作区干净。\r\n",
		"构建完成: 耗时 12.3s, 输出 /tmp/crane-日志.txt\r\n",
		"终端渲染器必须保持 VT parser → screen model → glyph atlas 的链路稳定。\r\n",
		"func main() { fmt.Println(\"你好, 世界\") }\r\n",
		"error: 无法连接 to code.alipay.com: 连接超时 (timeout)\r\n",
	}
	unit := strings.Join(lines, "")
	mixed := make([]byte, 0, 512<<10+len(unit))
	for len(mixed) < 512<<10 {
		mixed = append(mixed, unit...)
	}
	b.Run("varied-cjk", func(b *testing.B) { benchmarkAdvance(b, varied) })
	b.Run("mixed-lines", func(b *testing.B) { benchmarkAdvance(b, mixed) })
}
