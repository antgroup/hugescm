package displaywidth

import (
	"strings"
	"testing"
)

var benchRuneSink int

func benchRuneCorpora() []struct {
	name string
	unit string
} {
	return []struct {
		name string
		unit string
	}{
		{"ascii", "Build ok: /tmp/log.txt line 123 "},
		{"latin", "éñöü çà ßø "},
		{"cjk", "终端渲染器必须保持解析器到屏幕模型的链路稳定。"},
		{"emoji", "😀🚀🎉🌍🔥"},
	}
}

// BenchmarkRune compares the direct rune lookup with the UTF-8 encode oracle.
func BenchmarkRune(b *testing.B) {
	for _, c := range benchRuneCorpora() {
		runes := []rune(strings.Repeat(c.unit, (64<<10)/len(c.unit)))
		b.Run(c.name+"/direct", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				w := 0
				for _, r := range runes {
					w += DefaultOptions.Rune(r)
				}
				benchRuneSink = w
			}
		})
		b.Run(c.name+"/encode", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				w := 0
				for _, r := range runes {
					w += runeWidthByEncode(r, DefaultOptions)
				}
				benchRuneSink = w
			}
		})
	}
}
