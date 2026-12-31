package parser

import (
	"reflect"
	"testing"
)

// utf8_partial_chunk_test.go — invalid/truncated UTF-8 split across Advance calls must dispatch exactly the whole-stream event stream (maximal-subpart semantics, restricted lead ranges included).

// canonicalEvents folds printable callbacks into one rune stream so chunk/batch shape differences don't count as semantic drift.
func canonicalEvents(evs []refEv) []refEv {
	out := make([]refEv, 0, len(evs))
	for _, ev := range evs {
		var cps []rune
		switch ev.kind {
		case "print":
			cps = []rune{ev.r}
		case "printstr":
			cps = []rune(ev.s)
		case "printcps":
			cps = ev.cps
		default:
			out = append(out, ev)
			continue
		}
		if len(cps) == 0 {
			continue
		}
		if n := len(out); n > 0 && out[n-1].kind == "printcps" {
			out[n-1].cps = append(out[n-1].cps, cps...)
			continue
		}
		out = append(out, refEv{kind: "printcps", cps: append([]rune(nil), cps...)})
	}
	return out
}

func feedEvents(chunks ...[]byte) ([]refEv, string) {
	pr := New()
	rec := &refRecorder{}
	for _, c := range chunks {
		pr.Advance(rec, c)
	}
	return canonicalEvents(rec.evs), groundStateSnapshot(pr)
}

func assertChunkInvariant(t *testing.T, seq []byte) {
	t.Helper()
	wantEvs, wantState := feedEvents(seq)
	// Every two-way split.
	for cut := 1; cut < len(seq); cut++ {
		gotEvs, gotState := feedEvents(seq[:cut], seq[cut:])
		if !reflect.DeepEqual(gotEvs, wantEvs) || gotState != wantState {
			t.Fatalf("split %d of % x: events=%v state=%s, want events=%v state=%s", cut, seq, gotEvs, gotState, wantEvs, wantState)
		}
	}
	// Byte-at-a-time.
	chunks := make([][]byte, 0, len(seq))
	for i := range seq {
		chunks = append(chunks, seq[i:i+1])
	}
	gotEvs, gotState := feedEvents(chunks...)
	if !reflect.DeepEqual(gotEvs, wantEvs) || gotState != wantState {
		t.Fatalf("per-byte % x: events=%v state=%s, want events=%v state=%s", seq, gotEvs, gotState, wantEvs, wantState)
	}
}

func TestPartialUTF8RestrictedLeadSplitParity(t *testing.T) {
	leads := []byte{0xC0, 0xC1, 0xE0, 0xED, 0xF0, 0xF4, 0xF5, 0xFF}
	conts := []byte{0x80, 0x9F, 0xA0, 0xBF, 'A'}
	for _, lead := range leads {
		for _, c1 := range conts {
			for _, c2 := range conts {
				for _, c3 := range conts {
					seq := []byte{lead, c1, c2, c3, 'Z'}
					assertChunkInvariant(t, seq)
				}
			}
		}
	}
}

func TestPartialUTF8OverlongSplitKeepsTrailingBytes(t *testing.T) {
	pr := New()
	rec := &refRecorder{}
	pr.Advance(rec, []byte{0xE0})
	pr.Advance(rec, []byte{0x80, 0x80})
	want := []refEv{
		{kind: "printcps", cps: []rune{replacementRune}},
		{kind: "exec", b: 0x80},
		{kind: "exec", b: 0x80},
	}
	if !reflect.DeepEqual(rec.evs, want) {
		t.Fatalf("split overlong events = %v, want %v", rec.evs, want)
	}
}
