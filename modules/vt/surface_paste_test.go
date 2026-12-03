package vt

import (
	"strings"
	"testing"
)

// surface_paste_test.go pins PasteNormal byte-identical to the
// three-stage strings oracle.

// oraclePasteNormal is the pre-walk three-stage form:
// two ReplaceAll, then the strip Map.
func oraclePasteNormal(text string) string {
	normalized := strings.ReplaceAll(text, "\r\n", "\r")
	normalized = strings.ReplaceAll(normalized, "\n", "\r")
	if strings.ContainsAny(normalized, pasteStrip) {
		normalized = strings.Map(func(r rune) rune {
			if strings.ContainsRune(pasteStrip, r) {
				return ' '
			}
			return r
		}, normalized)
	}
	return normalized
}

func TestPasteNormalMatchesOracle(t *testing.T) {
	inputs := []string{
		"",
		"plain text",
		"a\r\nb",
		"a\rb",
		"a\nb",
		"\n\r\n",
		"trailing\r\n",
		"\r\r\n\r\n",
		"ctrl:\x00\x1b[201~stuck",
		"mixed \x15\r\n\x17 crlf",
		"desc 中文 wide é\r\n,b0\rf(0x)",
		"invalid utf8 \xff\xe5 tail",
	}
	for _, in := range inputs {
		if got, want := PasteNormal(in), oraclePasteNormal(in); got != want {
			t.Fatalf("PasteNormal(%q)=%q want %q", in, got, want)
		}
	}
	// Deterministic pseudo-random differential over CRLF/strip-heavy
	// byte soup; invalid UTF-8 included.
	seed := uint32(0x2f6e2b1)
	for nCase := range 64 {
		n := 1 + int(seed%97)
		buf := make([]byte, n)
		for j := range buf {
			seed = seed*1664525 + 1013904223
			switch r := byte(seed >> 16); r {
			case 10:
				buf[j] = 10
			case 11:
				buf[j] = 13
			case 12:
				buf[j] = 0xFF
			default:
				buf[j] = r
			}
		}
		if got, want := PasteNormal(string(buf)), oraclePasteNormal(string(buf)); got != want {
			t.Fatalf("random case %d: PasteNormal(%q)=%q want %q", nCase, buf, got, want)
		}
	}
}
