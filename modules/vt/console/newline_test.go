package console

import "testing"

// TestTranslateNewlines covers conhost's WriteUTF16TranslateCRLF: bare LF gains a CR, CRLF stays, and a run of LFs gets a single CR.
func TestTranslateNewlines(t *testing.T) {
	cases := []struct {
		name string
		in   string
		prev byte
		want string
	}{
		{"bare LF", "a\nb", 0, "a\r\nb"},
		{"CRLF preserved", "a\r\nb", 0, "a\r\nb"},
		{"LF run gets one CR", "a\n\n\nb", 0, "a\r\n\n\nb"},
		{"CR then LF run untouched", "a\r\n\nb", 0, "a\r\n\nb"},
		{"leading LF at a write boundary", "\nb", 0, "\r\nb"},
		{"leading LF continues a previous CR", "\nb", '\r', "\nb"},
		{"leading LF continues a previous LF", "\nb", '\n', "\nb"},
		{"leading LF after text", "\nb", 'x', "\r\nb"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := string(TranslateNewlines([]byte(c.in), c.prev)); got != c.want {
				t.Fatalf("TranslateNewlines(%q, %q) = %q, want %q", c.in, c.prev, got, c.want)
			}
		})
	}
}

// TestTranslateNewlinesNoLFAliasesInput pins the fast path: without an LF the caller's slice comes back untouched.
func TestTranslateNewlinesNoLFAliasesInput(t *testing.T) {
	in := []byte("plain")
	if got := TranslateNewlines(in, 0); &got[0] != &in[0] {
		t.Fatal("no-LF input was copied; the fast path should alias")
	}
}
