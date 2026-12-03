package parser

import "testing"

// csiFusionStreams exercise the fused ESC '[' entry across every split point.
var csiFusionStreams = [][]byte{
	[]byte("\x1b[31mred\x1b[0m plain\r\n"),
	[]byte("\x1b[38;2;1;2;3m\x1b[48;2;4;5;6m▀▀"),
	[]byte("\x1b[1m\x1b[31m\x1b[4mX\x1b[0m\x1b[mY"),
	[]byte("\x1b[38;2;12;34;56mX\x1b[48;5;200mY"),
	[]byte("\x1b[m\x1b[1;4;38;5;9mZ"),
	[]byte("\x1b[?25l\x1b[?25h"),
	[]byte("\x1b[ 1m"),
	[]byte("\x1b[1:2:3m"),
	[]byte("\x1b[31;99999999999999999999m"),
	[]byte("\x1b[31\x18m"),
	[]byte("\x1b[31\x1b[32m"),
	[]byte("\x1b[31\x00m"),
	[]byte("\x1b[31\x7fm"),
	[]byte("\x1b[31\xe4m"),
	[]byte("\x1b[31"),
	[]byte("\x1b"),
	[]byte("a\x1b[1mb\x1b[2mc"),
	[]byte("\x1b[\x1b[\x1b[m"),
	[]byte("tail\xe4\xb8\xad\x1b[31m\xe4\xb8"),
}

// splitAt cuts one stream into two chunks at k.
type splitAt struct{ k int }

func (s splitAt) stream(_ *Parser, data []byte) [][]byte {
	if s.k <= 0 || s.k >= len(data) {
		return [][]byte{data}
	}
	return [][]byte{data[:s.k], data[s.k:]}
}

// TestCSIFusionSplitEquivalence pins whole-chunk fusion to every chunk split.
func TestCSIFusionSplitEquivalence(t *testing.T) {
	for _, stream := range csiFusionStreams {
		want, wantState := engineWalk(stream, wholeCut{})
		for k := 1; k < len(stream); k++ {
			got, state := engineWalk(stream, splitAt{k})
			if state != wantState {
				t.Fatalf("split %d of %q: final state %d != %d", k, stream, state, wantState)
			}
			if len(got) != len(want) {
				t.Fatalf("split %d of %q: %d events != %d", k, stream, len(got), len(want))
			}
			for i := range want {
				if !seqEqual(got[i], want[i]) {
					t.Fatalf("split %d of %q: event %d %v != %v", k, stream, i, got[i], want[i])
				}
			}
		}
	}
}
