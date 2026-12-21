package console

import "testing"

// TestStripOSC9001 pins the Windows Terminal command-not-found notification removal: the
// sequence (BEL or ST terminated) disappears, surrounding text stays, ordinary bytes pass through.
func TestStripOSC9001(t *testing.T) {
	bel := "\x1b]9001;CmdNotFound;www\x07"
	st := "\x1b]9001;CmdNotFound;www\x1b\\"
	for _, tc := range []struct {
		in, want string
	}{
		{"a" + bel + "b", "ab"},
		{"a" + st + "b", "ab"},
		{st, ""},
		{"plain text", "plain text"},
		{"\x1b]8;;https://example.com\x1b\\x", "\x1b]8;;https://example.com\x1b\\x"},
	} {
		if got := string(StripOSC9001([]byte(tc.in))); got != tc.want {
			t.Fatalf("StripOSC9001(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
