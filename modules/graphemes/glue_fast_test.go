package graphemes

import "testing"

func TestGlueAfterFastMatchesSlow(t *testing.T) {
	as := []rune{-1, 0, 0x20, 'a', 0x300, 0x200D, 0x070F, 0x0915, 0x1100, 0x1161, 0x11A8, 0xAC00, 0x1F1E8, 0x4E00, 0xFFFF, 0x10000, 0x1F3FB, 0xE006C, 0xE0001}
	for b := range rune(0x10000) {
		for _, a := range as {
			if got, want := GlueAfter(a, b), glueAfterSlow(a, b); got != want {
				t.Fatalf("GlueAfter(%U,%U) fast=%v slow=%v", a, b, got, want)
			}
		}
	}
	for _, b := range []rune{-5, 0x10000, 0x1F3FB, 0x1F1E8, 0xE006C, 0xE0001, 0x10FFFF, 0xD800, 0x110000} {
		for _, a := range as {
			if got, want := GlueAfter(a, b), glueAfterSlow(a, b); got != want {
				t.Fatalf("GlueAfter(%U,%U) fast=%v slow=%v", a, b, got, want)
			}
		}
	}
}
