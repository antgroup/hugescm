package parser

import "testing"

// TestAtGroundAcrossChunkSplits pins the boundary predicate attach relies on: false while a sequence or
// codepoint straddles the chunk edge, true once it completes.
func TestAtGroundAcrossChunkSplits(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		want   []bool
	}{
		{"plain text", []string{"abc"}, []bool{true}},
		{"complete csi", []string{"\x1b[31m"}, []bool{true}},
		{"split csi", []string{"\x1b[3", "1m"}, []bool{false, true}},
		{"split esc", []string{"\x1b", "[2J"}, []bool{false, true}},
		{"split osc", []string{"\x1b]8;;http", "://x\x1b\\"}, []bool{false, true}},
		{"split utf8", []string{"\xe4", "\xbd\xa0"}, []bool{false, true}},
		{"text then split csi", []string{"ok\x1b[1;2", "Hx"}, []bool{false, true}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			p := New()
			d := newDispatcher()
			for i, chunk := range test.chunks {
				p.Advance(d, []byte(chunk))
				if got := p.AtGround(); got != test.want[i] {
					t.Fatalf("chunk %d %q: AtGround=%v want %v", i, chunk, got, test.want[i])
				}
			}
		})
	}
}
