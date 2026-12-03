package crosswords

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/parser"
)

// crlfFusionStreams exercise the fused CR LF under plain text, scrolling, regions, and margins.
var crlfFusionStreams = []string{
	"a\r\nb\r\nc",
	"line one\r\nline two\r\nline three",
	strings.Repeat("scroll\r\n", 12),
	strings.Repeat("a", 12) + "b\r\n",
	"\x1b[2;3r" + "a\r\nb\r\nc\r\nd\r\n",
	"\x1b[2;4r" + strings.Repeat("x\r\n", 8),
	"\x1b[?69h\x1b[2;5s" + "ab\r\ncd\r\nef\r\n",
	"\x1b[?69h\x1b[2;5s\x1b[1G" + strings.Repeat("x\r\n", 10),
	"\x1b[?69h\x1b[2;5s\x1b[6;1H" + "a\r\nb",
	"\x1b[?6h" + "a\r\nb\r\nc\r\n",
	"abc\r\n\r\ndef",
	"abc\rx\r\ny",
}

// TestCRLFFusionSplitEquivalence pins fused in-chunk CR LF to a chunk split at every byte.
func TestCRLFFusionSplitEquivalence(t *testing.T) {
	const rows, cols = 6, 12
	for _, s := range crlfFusionStreams {
		want := newTerm(rows, cols, 20)
		parser.New().Advance(want, []byte(s))
		for k := 0; k <= len(s); k++ {
			got := newTerm(rows, cols, 20)
			p := parser.New()
			if k > 0 {
				p.Advance(got, []byte(s[:k]))
			}
			if k < len(s) {
				p.Advance(got, []byte(s[k:]))
			}
			if !sameScreenDamage(got, want, rows, cols) {
				t.Fatalf("split %d of %q:\ngot\n%swant\n%s", k, s, fmtTerm(got, rows, cols), fmtTerm(want, rows, cols))
			}
		}
	}
}
