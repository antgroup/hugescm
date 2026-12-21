package console

import "testing"

// TestLegacyTextProcessed pins conhost's VT-off processed semantics: controls keep their cursor
// meaning, LF becomes CRLF unless suppressed, and other C0/DEL become DOS glyphs.
func TestLegacyTextProcessed(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		autoRet bool
		prev    byte
		want    string
	}{
		{"lf", "a\nb", true, 0, "a\r\nb"},
		{"lf_after_cr", "a\r\nb", true, 'a', "a\r\nb"},
		{"lf_after_cr_span", "\nb", true, '\r', "\nb"},
		{"lf_no_autoreturn", "a\nb", false, 0, "a\nb"},
		{"controls", "a\ab\bc\td\re", true, 0, "a\ab\bc\td\re"},
		{"nul", "a\x00b", true, 0, "a b"},
		{"esc", "a\x1bb", true, 0, "a←b"},
		{"del", "a\x7fb", true, 0, "a⌂b"},
		{"bel", "\a", true, 0, "\a"},
	}
	for _, c := range cases {
		if got := string(LegacyText([]byte(c.in), LegacyOptions{Processed: true, AutoReturn: c.autoRet}, c.prev)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TestLegacyTextUnprocessed pins the strip path: every control prints as its glyph so cell width survives.
func TestLegacyTextUnprocessed(t *testing.T) {
	cases := []struct{ in, want string }{
		{"a\nb", "a◙b"},
		{"a\x1bb", "a←b"},
		{"\t", "○"},
		{"\r", "♪"},
		{"\x7f", "⌂"},
		{"\u009b", "?"},
	}
	for _, c := range cases {
		if got := string(LegacyText([]byte(c.in), LegacyOptions{AutoReturn: true}, 0)); got != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
}

// TestLegacyTextKeepsUTF8 pins that printable non-ASCII text is untouched.
func TestLegacyTextKeepsUTF8(t *testing.T) {
	const in = "中文 é 🦀"
	if got := string(LegacyText([]byte(in), LegacyOptions{Processed: true, AutoReturn: true}, 0)); got != in {
		t.Fatalf("got %q, want %q", got, in)
	}
	if got := string(LegacyText([]byte(in), LegacyOptions{AutoReturn: true}, 0)); got != in {
		t.Fatalf("strip path got %q, want %q", got, in)
	}
}
