package graphemes

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// propByEncode is the pre-rune-path property lookup, kept as the test oracle.
func propByEncode(r rune) property {
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], r)
	p, _ := lookup(buf[:n])
	return p
}

// TestRunePropertyMatchesEncodePath pins the direct descent to the UTF-8 oracle.
func TestRunePropertyMatchesEncodePath(t *testing.T) {
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if got, want := runeProperty(r), propByEncode(r); got != want {
			t.Fatalf("runeProperty(%U) = %#x, want %#x", r, uint32(got), uint32(want))
		}
	}
	for _, r := range []rune{-1, -129, -1 << 31, utf8.MaxRune + 1, 1<<31 - 1} {
		if got, want := runeProperty(r), propByEncode(r); got != want {
			t.Fatalf("runeProperty(%d) = %#x, want %#x", r, uint32(got), uint32(want))
		}
	}
}

var benchPropertySink property

func BenchmarkRuneProperty(b *testing.B) {
	units := []struct {
		name string
		unit string
	}{
		{"ascii", "Build ok: /tmp/log.txt line 123 "},
		{"latin", "éñöü çà ßø "},
		{"cjk", "终端渲染器必须保持解析器到屏幕模型的链路稳定。"},
		{"emoji", "😀🚀🎉🌍🔥"},
	}
	for _, c := range units {
		runes := []rune(strings.Repeat(c.unit, (64<<10)/len(c.unit)))
		b.Run(c.name+"/direct", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				p := property(0)
				for _, r := range runes {
					p |= runeProperty(r)
				}
				benchPropertySink = p
			}
		})
		b.Run(c.name+"/encode", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				p := property(0)
				for _, r := range runes {
					p |= propByEncode(r)
				}
				benchPropertySink = p
			}
		})
	}
}
