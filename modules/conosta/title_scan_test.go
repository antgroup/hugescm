package conosta

import "testing"

// TestTitleScanner pins OSC 0/2 extraction across chunk boundaries and both terminators.
func TestTitleScanner(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		want   string
		ok     bool
	}{
		{"bel", []string{"\x1b]0;hello\x07"}, "hello", true},
		{"st", []string{"\x1b]2;world\x1b\\"}, "world", true},
		{"ignored_title", []string{"\x1b]1;icon\x07"}, "", false},
		{"split", []string{"pre\x1b]0;he", "llo\x07post"}, "hello", true},
		{"split_st", []string{"\x1b]2;he", "llo\x1b", "\\"}, "hello", true},
		{"last_wins", []string{"\x1b]0;one\x07\x1b]2;two\x07"}, "two", true},
		{"controls_stripped", []string{"\x1b]0;a\x01b\x7fc\x07"}, "abc", true},
		{"not_a_title", []string{"\x1b]8;;url\x07"}, "", false},
	}
	for _, c := range cases {
		var scanner titleScanner
		var got string
		var ok bool
		for _, chunk := range c.chunks {
			if title, found := scanner.scan([]byte(chunk)); found {
				got, ok = title, true
			}
		}
		if ok != c.ok || got != c.want {
			t.Fatalf("%s: got (%q,%v), want (%q,%v)", c.name, got, ok, c.want, c.ok)
		}
	}
}
