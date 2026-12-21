package conosta

import (
	"bytes"
	"testing"
)

// TestEncodeOEM pins the pure-Go OEM converter against well-known codepage bytes, so the kernel32→x/text swap is verified on Linux with real encoders (not a mock).
func TestEncodeOEM(t *testing.T) {
	zhong := []uint16{0x4E2D} // 中
	cases := []struct {
		name string
		cp   uint32
		in   []uint16
		want []byte
	}{
		{"GBK 中 → D6 D0", 936, zhong, []byte{0xD6, 0xD0}},
		{"GB18030 中 (BMP CJK maps same as GBK)", 54936, zhong, []byte{0xD6, 0xD0}},
		{"Big5 中 → A4 A4", 950, zhong, []byte{0xA4, 0xA4}},
		{"Shift-JIS あ (U+3042) → 82 A0", 932, []uint16{0x3042}, []byte{0x82, 0xA0}},
		{"UTF-8 中 → E4 B8 AD", 65001, zhong, []byte{0xE4, 0xB8, 0xAD}},
		{"UTF-8 unset (cp=0) = identity", 0, zhong, []byte{0xE4, 0xB8, 0xAD}},
		{"Windows-1251 А (U+0410) → C0", 1251, []uint16{0x0410}, []byte{0xC0}},
		{"CP866 А (U+0410) → 80", 866, []uint16{0x0410}, []byte{0x80}},
		{"ASCII is cp-agnostic (936)", 936, []uint16{'A', 'B'}, []byte{0x41, 0x42}},
		{"ASCII (1252)", 1252, []uint16{'A', 'B'}, []byte{0x41, 0x42}},
		{"unsupported CP → Latin-1 low-byte", 99999, []uint16{0x41, 0xFF, 0x100}, []byte{0x41, 0xFF, 0x00}},
		{"empty → nil", 936, nil, nil},
	}
	for _, c := range cases {
		got := encodeOEM(c.cp, c.in)
		if !bytes.Equal(got, c.want) {
			t.Errorf("%s: encodeOEM(%d, %x) = % x, want % x", c.name, c.cp, c.in, got, c.want)
		}
	}
}

// TestRawKeytextUnicode pins the UTF-16LE path: 2 bytes/code unit, whole code units only (the budget-defer never drops a trailing odd byte / half code unit).
func TestRawKeytextUnicode(t *testing.T) {
	out, consumed := rawKeytext([]uint16{0x41, 0x42}, true, 0, 100)
	if !bytes.Equal(out, []byte{0x41, 0x00, 0x42, 0x00}) || consumed != 2 {
		t.Fatalf("basic: out=% x consumed=%d want [41 00 42 00]/2", out, consumed)
	}
	// Budget 3 → limit/2=1 whole code unit (no odd byte, no half code unit).
	out, consumed = rawKeytext([]uint16{0x41, 0x42, 0x43}, true, 0, 3)
	if !bytes.Equal(out, []byte{0x41, 0x00}) || consumed != 1 {
		t.Fatalf("budget-defer: out=% x consumed=%d want [41 00]/1 (no odd drop)", out, consumed)
	}
}

// TestRawKeytextOEM checks the longest OEM prefix whose encoding fits the byte budget without splitting a character.
func TestRawKeytextOEM(t *testing.T) {
	// GBK 中 = D6 D0 (2 bytes). 2×中 = 4 bytes ≤ limit 10 → all consumed.
	out, consumed := rawKeytext([]uint16{0x4E2D, 0x4E2D}, false, 936, 10)
	if !bytes.Equal(out, []byte{0xD6, 0xD0, 0xD6, 0xD0}) || consumed != 2 {
		t.Fatalf("full-fits: out=% x consumed=%d want [D6 D0 D6 D0]/2", out, consumed)
	}
	// 3×中 = 6 bytes > limit 3 → best=1 (2 bytes ≤3); no multibyte split.
	out, consumed = rawKeytext([]uint16{0x4E2D, 0x4E2D, 0x4E2D}, false, 936, 3)
	if !bytes.Equal(out, []byte{0xD6, 0xD0}) || consumed != 1 {
		t.Fatalf("binary-search prefix: out=% x consumed=%d want [D6 D0]/1 (no split)", out, consumed)
	}
	// 1×中 = 2 bytes > limit 1 → best=0 (can't fit even one char) → nil, 0.
	out, consumed = rawKeytext([]uint16{0x4E2D}, false, 936, 1)
	if out != nil || consumed != 0 {
		t.Fatalf("best=0: out=% x consumed=%d want nil/0", out, consumed)
	}
	// Empty downs / non-positive limit.
	out, _ = rawKeytext(nil, false, 936, 10)
	if out != nil {
		t.Fatalf("empty: out=% x want nil", out)
	}
	out, _ = rawKeytext([]uint16{0x4E2D}, false, 936, 0)
	if out != nil {
		t.Fatalf("zero limit: out=% x want nil", out)
	}
}

// TestEncodeReadConsoleLine pins the cooked-line encoding: Unicode = UTF-16LE + UTF-16LE CRLF; ANSI = OEM bytes + ASCII CRLF; both clamped to cap.
func TestEncodeReadConsoleLine(t *testing.T) {
	// Unicode "A" → UTF-16LE A + UTF-16LE CRLF.
	out := encodeReadConsoleLine([]byte("A"), true, 0, 100)
	if !bytes.Equal(out, []byte{0x41, 0x00, 0x0d, 0x00, 0x0a, 0x00}) {
		t.Fatalf("unicode: out=% x", out)
	}
	// ANSI/GBK "中" → GBK bytes (D6 D0) + ASCII CRLF.
	out = encodeReadConsoleLine([]byte("中"), false, 936, 100)
	if !bytes.Equal(out, []byte{0xD6, 0xD0, 0x0d, 0x0a}) {
		t.Fatalf("ansi gbk: out=% x want [D6 D0 0d 0a]", out)
	}
	// Cap clamp: 4-byte reply clamped to 3.
	out = encodeReadConsoleLine([]byte("中"), false, 936, 3)
	if len(out) != 3 {
		t.Fatalf("cap clamp: len=%d want 3", len(out))
	}
}
