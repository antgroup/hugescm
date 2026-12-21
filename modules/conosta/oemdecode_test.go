package conosta

import "testing"

// TestDecodeOEM pins WriteConsoleA's output-codepage decode: GBK bytes become UTF-8, CP 65001 is identity, and an unmapped CP falls back to Latin-1.
func TestDecodeOEM(t *testing.T) {
	cases := []struct {
		name string
		cp   uint32
		in   []byte
		want string
	}{
		{"GBK CJK", 936, []byte{0xd6, 0xd0}, "中"},
		{"UTF-8 identity", 65001, []byte("中"), "中"},
		{"CP 0 identity", 0, []byte("abc"), "abc"},
		{"CP437 glyph", 437, []byte{0x82}, "é"},
		{"unmapped Latin-1", 999, []byte{0xd6}, "Ö"},
		{"empty", 936, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := string(decodeOEM(c.cp, c.in)); got != c.want {
				t.Fatalf("decodeOEM(%d, % x) = %q, want %q", c.cp, c.in, got, c.want)
			}
		})
	}
}

// TestDBCSLeadByte pins the lead-byte ranges that decide A-variant cell pairing.
func TestDBCSLeadByte(t *testing.T) {
	cases := []struct {
		cp   uint32
		b    byte
		want bool
	}{
		{936, 0x81, true}, {936, 0xfe, true}, {936, 0x40, false}, {936, 0xff, false},
		{932, 0x81, true}, {932, 0x9f, true}, {932, 0xa0, false}, {932, 0xe0, true}, {932, 0xfd, false},
		{1252, 0x81, false}, {65001, 0xc3, false},
	}
	for _, c := range cases {
		if got := dbcsLeadByte(c.cp, c.b); got != c.want {
			t.Fatalf("dbcsLeadByte(%d, %#x) = %v, want %v", c.cp, c.b, got, c.want)
		}
	}
}
