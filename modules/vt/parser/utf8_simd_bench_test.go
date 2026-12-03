//go:build amd64 || arm64

package parser

import (
	"strings"
	"testing"
	"unicode/utf8"
)

var benchDecodeSink int

func benchCorpora() []struct {
	name string
	b    []byte
} {
	varied := make([]byte, 0, 512<<10)
	for r := rune(0x4E00); len(varied)+4 <= 512<<10; r++ {
		if r > 0x9FFF {
			r = 0x4E00
		}
		varied = utf8.AppendRune(varied, r)
	}
	lines := strings.Join([]string{
		"$ git status --short\r\n",
		"On branch simd-opt, 工作区干净。\r\n",
		"构建完成: 耗时 12.3s, 输出 /tmp/crane-日志.txt\r\n",
		"终端渲染器必须保持 VT parser → screen model → glyph atlas 的链路稳定。\r\n",
		"func main() { fmt.Println(\"你好, 世界\") }\r\n",
		"error: 无法连接 to code.alipay.com: 连接超时 (timeout)\r\n",
	}, "")
	mixed := make([]byte, 0, 512<<10+len(lines))
	for len(mixed) < 512<<10 {
		mixed = append(mixed, lines...)
	}
	return []struct {
		name string
		b    []byte
	}{
		{"ascii", simdCorpus("Build ok: /tmp/crane-log.txt line 123\r\n", 512<<10)},
		{"cjk", simdCorpus("终端渲染器必须保持解析器到屏幕模型的链路稳定。", 512<<10)},
		{"emoji", simdCorpus("😀🚀🎉🌍🔥🧪🛠️📦🎯🧭", 512<<10)},
		{"mixed", simdCorpus("Build 完成: 耗时 12.3s ✅ — see /tmp/crane-日志.txt\n", 512<<10)},
		{"varied-cjk", varied},
		{"mixed-lines", mixed},
	}
}

// BenchmarkAppendValidRunes compares the NEON kernel with the scalar fused decoder.
func BenchmarkAppendValidRunes(b *testing.B) {
	for _, c := range benchCorpora() {
		b.Run(c.name+"/simd", func(b *testing.B) {
			forceScalarUTF8 = false
			dst := make([]rune, len(c.b)+16)
			b.SetBytes(int64(len(c.b)))
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				out, ok := appendValidRunes(dst[:0], c.b)
				if !ok {
					b.Fatal("rejected valid corpus")
				}
				benchDecodeSink = len(out)
			}
		})
		b.Run(c.name+"/scalar", func(b *testing.B) {
			forceScalarUTF8 = true
			dst := make([]rune, len(c.b)+16)
			b.SetBytes(int64(len(c.b)))
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				out, ok := appendValidRunes(dst[:0], c.b)
				if !ok {
					b.Fatal("rejected valid corpus")
				}
				benchDecodeSink = len(out)
			}
		})
	}
	forceScalarUTF8 = false
}

// BenchmarkDecodeUTF8 mirrors the tech-v5 archsimd corpus so the two binaries
// report directly comparable numbers.
func BenchmarkDecodeUTF8(b *testing.B) {
	corpora := []struct {
		name string
		text string
	}{
		{"cjk", "终端渲染器必须保持解析器到屏幕模型的链路稳定，中文文本用于测试多字节解码性能。"},
		{"emoji", "😀🚀🎉🌍🔥🧪🛠️📦🎯🧭"},
		{"emoji-pure", "😀🚀🎉🌍🔥🧪📦🎯🧭"},
		{"mixed", "Build 完成: 耗时 12.3s ✅ — see /tmp/crane-日志.txt for details."},
	}
	for _, c := range corpora {
		corpus := simdCorpus(c.text, 64<<10)
		dst := make([]rune, len(corpus)+16)
		for _, arm := range []struct {
			name   string
			scalar bool
		}{{"scalar", true}, {"simd", false}} {
			b.Run(c.name+"/"+arm.name, func(b *testing.B) {
				forceScalarUTF8 = arm.scalar
				b.SetBytes(int64(len(corpus)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					out, ok := appendValidRunes(dst[:0], corpus)
					if !ok {
						b.Fatal("rejected valid corpus")
					}
					benchDecodeSink = len(out)
				}
			})
		}
	}
	forceScalarUTF8 = false
}

// BenchmarkDecodeCodepoints measures the production entry point end to end.
func BenchmarkDecodeCodepoints(b *testing.B) {
	for _, c := range benchCorpora() {
		for _, arm := range []struct {
			name   string
			scalar bool
		}{{"simd", false}, {"scalar", true}} {
			b.Run(c.name+"/"+arm.name, func(b *testing.B) {
				forceScalarUTF8 = arm.scalar
				pr := New()
				b.SetBytes(int64(len(c.b)))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					pr.decodeCodepoints(c.b)
					benchDecodeSink = len(pr.decodeBuf)
				}
			})
		}
	}
	forceScalarUTF8 = false
}
