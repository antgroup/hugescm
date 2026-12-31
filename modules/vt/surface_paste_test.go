package vt

import (
	"strings"
	"testing"
)

// surface_paste_test.go pins the xterm paste encoding rules from rio 0.6.0.

func TestEncodePasteControlBytesAndNewlines(t *testing.T) {
	cases := []struct {
		in        string
		bracketed bool
		want      string
	}{
		{"hello", true, "hello"},
		{"hello", false, "hello"},
		{"a\r\nb", true, "a\r\nb"},  // bracketed keeps line endings
		{"a\r\nb", false, "a\r\rb"}, // unbracketed: LF becomes CR, CR stays
		{"a\nb", true, "a\nb"},
		{"a\nb", false, "a\rb"},
		{"a\tb", true, "a\tb"},
		{"a\tb", false, "a\tb"},
		{"café ©°", true, "café ©°"},
		{"a\u009bb", true, "a\u009bb"}, // U+009B is text, not a control byte
		{"echo a\x1b[201~\nls\n", true, "echo a [201~\nls\n"},
	}
	for _, tc := range cases {
		if got := EncodePaste(tc.in, tc.bracketed); got != tc.want {
			t.Fatalf("EncodePaste(%q,%v)=%q want %q", tc.in, tc.bracketed, got, tc.want)
		}
	}
}

func TestEncodePasteReplacesEveryHazardByte(t *testing.T) {
	for i := range 256 {
		if i >= 128 {
			continue
		}
		in := "a" + string(rune(i)) + "b"
		got := EncodePaste(in, true)
		replaced := strings.Contains(pasteStrip, string([]byte{byte(i)}))
		if replaced {
			if got != "a b" {
				t.Fatalf("byte %#02x: got %q want %q", i, got, "a b")
			}
		} else if got != in {
			t.Fatalf("byte %#02x: got %q want unchanged %q", i, got, in)
		}
	}
}

func TestEncodePastePreservesNonASCII(t *testing.T) {
	in := "desc 中文 wide é\r\n,b0\rf(0x)"
	if got, want := EncodePaste(in, true), in; got != want {
		t.Fatalf("bracketed changed text: got %q want %q", got, want)
	}
	if got, want := EncodePaste(in, false), strings.ReplaceAll(in, "\n", "\r"); got != want {
		t.Fatalf("unbracketed: got %q want %q", got, want)
	}
}
