package parser

// fsm_matrix_test.go — the exhaustive (state × byte) checker: 16 states × 256 bytes = 4096 nodes, each driven through the engine under three chunk modes and compared against the golden reference walk (a transcription; the engine is never consulted when building the expectation). Ground nodes additionally assert the partial-stash length directly (in-package); the injectivity test machine-checks that each probe distinguishes all 16 source states (matters for the cross-tier oracle).

import (
	"fmt"
	"strings"
	"testing"
)

// fsmPreambles maps each state to the byte prefix that reaches it (CsiParam/DcsParam carry a payload param so golden traces distinguish them from Entry).
var fsmPreambles = [fsmStateCount][]byte{
	fsmGround:             {},
	fsmEscape:             {0x1B},
	fsmEscapeIntermediate: {0x1B, 0x20},
	fsmCsiEntry:           {0x1B, 0x5B},
	fsmCsiParam:           {0x1B, 0x5B, 0x31},
	fsmCsiIntermediate:    {0x1B, 0x5B, 0x20},
	fsmCsiIgnore:          {0x1B, 0x5B, 0x20, 0x30},
	fsmDcsEntry:           {0x1B, 0x50},
	fsmDcsParam:           {0x1B, 0x50, 0x31},
	fsmDcsIntermediate:    {0x1B, 0x50, 0x20},
	fsmDcsIgnore:          {0x1B, 0x50, 0x20, 0x30},
	fsmDcsPassthrough:     {0x1B, 0x50, 0x71},
	fsmOscString:          {0x1B, 0x5D},
	fsmSosString:          {0x1B, 0x58},
	fsmPmString:           {0x1B, 0x5E},
	fsmApcString:          {0x1B, 0x5F},
}

// fsmProbes maps a post-byte state to the suffix whose action trace identifies it (the cross tier uses it; the in-package matrix reads state directly and cross-checks inference against these).
func fsmProbe(s fsmState) []byte {
	switch s {
	case fsmGround:
		// Q+BEL: a Print (ground-only among the stash-free states) + Execute. The matrix itself drives ground nodes PROBELESS (stream = [b]) so the stash rule isn't entangled; this probe is for the cross-tier's key composition and the soundness table.
		return []byte{0x71, 0x07}
	case fsmDcsEntry, fsmDcsParam, fsmDcsIntermediate, fsmDcsPassthrough:
		return []byte{0x71, 0x07} // Hook variants + DcsPut / passthrough put
	case fsmCsiIgnore, fsmDcsIgnore:
		return []byte{0x6D, 0x07} // CsiIgnore exits silently / DcsIgnore swallows
	case fsmOscString, fsmSosString, fsmPmString, fsmApcString:
		return []byte{0x61, 0x62, 0x07}
	case fsmCsiEntry, fsmCsiParam, fsmCsiIntermediate:
		// The collect-then-final probe: the intermediate count separates Entry (collect once → [' ']) / Param (param rides + [' ']) / Intermediate ([' ',' ']) — a bare 'm' collides Entry/Intermediate.
		return []byte{0x20, 0x6D, 0x07}
	default: // Escape, EscapeIntermediate: the collect-twice probe separates them
		return []byte{0x20, 0x71, 0x07}
	}
}

// refWalk walks the reference over bytes and returns the full event trace plus the final state.
func refWalk(start fsmState, bytes ...byte) ([]sequence, fsmState) {
	rp := &refParser{state: start}
	for _, b := range bytes {
		rp.step(b)
	}
	return rp.events, rp.state
}

// engineWalk drives a fresh parser over the stream cut into chunks, returns the recorded trace and the final engine state.
func engineWalk(stream []byte, chunk boundary) ([]sequence, int) {
	p := New()
	d := newDispatcher()
	for _, c := range chunk.stream(p, stream) {
		p.Advance(d, c)
	}
	return d.events, int(p.state)
}

// cutMode enumerates the chunkings every node is replayed under: whole (the run fast paths see the full stream), per-byte (only per-byte handlers), and a deterministic LCG split.
type cutMode int

const (
	cutWhole cutMode = iota
	cutPerByte
	cutRandom
)

type boundary interface {
	stream(p *Parser, data []byte) [][]byte
}

type wholeCut struct{}

func (wholeCut) stream(_ *Parser, data []byte) [][]byte { return [][]byte{data} }

type perByteCut struct{}

func (perByteCut) stream(_ *Parser, data []byte) [][]byte {
	out := make([][]byte, len(data))
	for i := range data {
		out[i] = data[i : i+1]
	}
	return out
}

type lcgCut struct {
	seed uint32
}

func (l lcgCut) stream(_ *Parser, data []byte) [][]byte {
	if len(data) <= 1 {
		return [][]byte{data}
	}
	var out [][]byte
	seed := l.seed
	for i := 0; i < len(data); {
		seed = seed*1664525 + 1013904223
		n := 1 + int(seed>>28)%(len(data)-i)
		out = append(out, data[i:i+n])
		i += n
	}
	return out
}

// fsmMatrix runs every node once under the given cut mode.
func fsmMatrix(t *testing.T, mode cutMode) {
	t.Helper()
	var bd boundary
	switch mode {
	case cutWhole:
		bd = wholeCut{}
	case cutPerByte:
		bd = perByteCut{}
	case cutRandom:
		bd = lcgCut{seed: 0x2545F491}
	}
	prefix := ""
	switch mode {
	case cutWhole:
		prefix = "[whole] "
	case cutPerByte:
		prefix = "[perbyte] "
	case cutRandom:
		prefix = "[split] "
	}
	for s := range fsmStateCount {
		for b := range 256 {
			// Ground stash nodes (C2..F4) end the stream AT the stash byte and assert the partial-UTF8 state directly — the stash×probe MSP interplay is a declared bound (the curated tests + oracle corpus own that domain).
			stashNode := s == fsmGround && b >= 0xC2 && b <= 0xF4
			stream := append([]byte(nil), fsmPreambles[s]...)
			stream = append(stream, byte(b))
			probe := fsmProbe(s)
			full := append(append([]byte(nil), stream...), probe...)
			if stashNode {
				full = stream
			}

			// Golden: reference walk over preamble+byte+probe (the engine is never consulted).
			wantEvents, wantState := refWalk(fsmState(0), full...)
			gotEvents, gotState := engineWalk(full, bd)
			if !seqsEqual(gotEvents, wantEvents) || gotState != int(wantState) {
				t.Fatalf("%snode %s/%#02x:\n stream %q\n  got %s (state %d)\n want %s (state %d)",
					prefix, fsmStateNames[s], b, hexify(full),
					seqsString(gotEvents), gotState, seqsString(wantEvents), wantState)
			}
			// Ground-with-stash direct assertion (in-package): nodes ending in a stashed lead carry exactly one partial byte.
			if stashNode {
				p := New()
				p.Advance(newDispatcher(), []byte{byte(b)})
				if p.partialUTF8Len != 1 {
					t.Fatalf("ground stash for %#02x: partialUTF8Len=%d want 1", b, p.partialUTF8Len)
				}
			}
		}
	}
}

// TestFSMMatrixWhole is the exhaustive matrix under the run fast paths.
func TestFSMMatrixWhole(t *testing.T) { fsmMatrix(t, cutWhole) }

// TestFSMMatrixPerByte replays every node byte-at-a-time.
func TestFSMMatrixPerByte(t *testing.T) { fsmMatrix(t, cutPerByte) }

// TestFSMMatrixRandomSplit replays every node under deterministic splits.
func TestFSMMatrixRandomSplit(t *testing.T) { fsmMatrix(t, cutRandom) }

// TestFSMGoldenCoversAllBytes machine-checks totality and disjointness: every byte of every state matches exactly one arm.
func TestFSMGoldenCoversAllBytes(t *testing.T) {
	for s := range fsmStateCount {
		for b := range 256 {
			hits := 0
			for _, a := range fsmArms(s) {
				if a.covers(byte(b)) {
					hits++
				}
			}
			if hits != 1 {
				t.Fatalf("%s byte %#02x matched %d arms (want 1)", fsmStateNames[s], b, hits)
			}
		}
	}
}

// TestFSMMatrixProbeSoundness proves the probe table discriminates: walking [sourcePreamble ++ probe] from every source state yields sixteen DISTINCT trace keys — the probe's trace identifies the source state (a stronger universal probe — one distinguishing all 16 — is impossible: ESC-bearing probes erase param/inter state, collapsing Ground and CsiEntry).
func TestFSMMatrixProbeSoundness(t *testing.T) {
	// key(S) = trace(pre(S) ++ P(S)) must differ from trace(pre(S') ++ P(S)) for all S' != S — exactly what the cross-tier oracle needs: each node's post-byte state is recovered from the probe trace alone.
	for s := range fsmStateCount {
		probe := fsmProbe(s)
		// key(S) walks the REAL path: ground prelude + the state's preamble bytes + probe (a preamble-carrying walk — the state difference lives in the accumulated inter/params the preamble built).
		keyEvents, _ := refWalk(fsmGround, append(append([]byte(nil), fsmPreambles[s]...), probe...)...)
		key := seqsString(keyEvents)
		for s2 := range fsmStateCount {
			if s2 == s {
				continue
			}
			other, _ := refWalk(fsmGround, append(append([]byte(nil), fsmPreambles[s2]...), probe...)...)
			if seqsString(other) == key {
				t.Fatalf("probe of %s (%q) is not discriminative: source %s yields the same key %s",
					fsmStateNames[s], hexify(probe), fsmStateNames[s2], key)
			}
		}
	}
}

// TestFSMGoldenArmsMatchEngineOnSpot checks a handful of high-risk nodes (param-heavy CSI forms, the OSC param split) against the engine under the whole cut — already covered by the matrix; the human-readable diff for debugging.
func TestFSMGoldenArmsMatchEngineOnSpot(t *testing.T) {
	spots := []struct {
		preamble []byte
		b        byte
	}{
		{[]byte{0x1B, 0x5B, 0x31, 0x3B}, 0x32},       // CSI 1;2 →
		{[]byte{0x1B, 0x5B, 0x31, 0x3A, 0x32}, 0x6D}, // CSI 1:2 m
		{[]byte{0x1B, 0x5D, 0x30, 0x3B, 0x74}, 0x69}, // OSC 0;ti
		{[]byte{0x1B, 0x50, 0x31}, 0x40},             // res: 0x40 → Hook... (beyond 0x3F: warn? no: entry private → r-l)
	}
	for i, sp := range spots {
		stream := append(append([]byte(nil), sp.preamble...), sp.b)
		got, gotState := engineWalk(stream, wholeCut{})
		want, wantState := refWalk(fsmGround, stream...)
		if !seqsEqual(got, want) || gotState != int(wantState) {
			t.Fatalf("spot %d: stream %q\n got %s (state %d)\n want %s (state %d)",
				i, hexify(stream), seqsString(got), gotState, seqsString(want), wantState)
		}
	}
}

func hexify(b []byte) string {
	var sb strings.Builder
	for _, x := range b {
		fmt.Fprintf(&sb, "%02x ", x)
	}
	return strings.TrimRight(sb.String(), " ")
}
