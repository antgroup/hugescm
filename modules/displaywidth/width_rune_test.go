package displaywidth

import (
	"testing"
	"unicode/utf8"
)

// runeWidthByEncode is the pre-rune-path implementation, kept as the test oracle.
func runeWidthByEncode(r rune, options Options) int {
	var buf [4]byte
	n := utf8.EncodeRune(buf[:], r)
	return graphemeWidth(buf[:n], options)
}

// TestRuneMatchesEncodePath pins the direct rune lookup to the UTF-8 oracle.
func TestRuneMatchesEncodePath(t *testing.T) {
	options := []Options{{}, {EastAsianWidth: true}, {ControlSequences8Bit: true}}
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			for _, o := range options {
				if got := o.Rune(r); got != 0 {
					t.Fatalf("Rune(%U) options=%+v = %d, want 0 (surrogate)", r, o, got)
				}
			}
			continue
		}
		if r < utf8.RuneSelf {
			if got, want := options[0].Rune(r), asciiWidth(byte(r)); got != want {
				t.Fatalf("Rune(%U) = %d, want %d", r, got, want)
			}
			continue
		}
		for _, o := range options {
			if got, want := o.Rune(r), runeWidthByEncode(r, o); got != want {
				t.Fatalf("Rune(%U) options=%+v = %d, want %d", r, o, got, want)
			}
		}
	}
}

// TestRuneInvalidInputs pins the negative and out-of-range arms to the old paths.
func TestRuneInvalidInputs(t *testing.T) {
	for _, r := range []rune{-1, -129, -256, -1 << 31} {
		if got, want := DefaultOptions.Rune(r), asciiWidth(byte(r)); got != want {
			t.Fatalf("Rune(%d) = %d, want %d", r, got, want)
		}
	}
	for _, r := range []rune{utf8.MaxRune + 1, utf8.MaxRune + 2, 1<<31 - 1} {
		if got, want := DefaultOptions.Rune(r), runeWidthByEncode(r, DefaultOptions); got != want {
			t.Fatalf("Rune(%U) = %d, want %d", r, got, want)
		}
	}
}
