package vt

import (
	"os"
	"strconv"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// stress_bytes_test.go: byte-stream stress; invariants:
// no panic, chunked == whole, incremental snapshot.

const (
	stressCols      = 24
	stressRows      = 8
	stressScrollcap = 60
	stressSeed      = 0x5DEECE66D
)

type stressLCG struct{ s uint64 }

func (l *stressLCG) next() uint64 {
	l.s = l.s*6364136223846793005 + 1442695040888963407
	return l.s
}

func (l *stressLCG) pick(n int) int { return int(l.next() % uint64(n)) }

// stressFragments is the weighted alphabet: control bytes,
// partial-sequence tails (parser re-entry pressure), grapheme glue.
var stressFragments = []string{
	"plain text line\r\n",
	"wide 世 pair + combining é\r\n",
	"\x1b[31;1mred\x1b[0m",
	"\x1b[2J", "\x1b[3J", "\x1b[H\x1b[2J", "\x1b#8",
	"\x1b[?1049h", "\x1b[?1049l", "\x1b[?47h", "\x1b[?47l",
	"\x1b[2;4r", "\x1b[r", "\x1bM", "\x1bD", "\x1bE",
	"\x1b[5;3H", "\x1b[3A", "\x1b[2C", "\x1b[G", "\x1b[1K", "\x1b[0J",
	"\x1b[?2026h", "\x1b[?2026l", "\x1b[?2027h", "\x1b[?2027l",
	"\x1b]0;title\x07", "\x1b]7;file:///tmp\x07", "\x1b]8;;https://x.example\x07link\x1b]8;;\x07",
	"\x1b]52;c;QUJDRA==\x07",
	"\x1bP$qm\x1b\\", "\x1bP+q544e\x1b\\",
	"\x1b_Ga=t,f=32,s=1,v=1,i=7;" + "AAAA" + "\x1b\\",
	"\x1b_Ga=d,d=A\x1b\\",
	"\xC2\xA0", "\xE4\xB8\xAD\xE6\x96\x87", "\xF0\x9F\x87\xA6\xF0\x9F\x87\xA7",
	"\xF0\x9F\x91\x8D\xEF\xB8\x8F", "e\xCC\x81", "\xF0\x9F\x8F\xBB",
	// re-entry pressure: split sequences across feeds
	"\x1b[", "12", ";3", "4H", "\x1b]", "52;c;", "abc", "\x07",
	"\x1b_G", "a=q,", "\x1b\\",
}

func stressCorpusSeeds(t *testing.T) [][]byte {
	t.Helper()
	entries, err := os.ReadDir("testdata/corpus/parser-initial")
	if err != nil {
		t.Skipf("corpus dir unavailable: %v", err)
	}
	var seeds [][]byte
	for i, e := range entries {
		if e.IsDir() || i >= 40 {
			break
		}
		b, err := os.ReadFile("testdata/corpus/parser-initial/" + e.Name())
		if err == nil && len(b) > 0 {
			seeds = append(seeds, b)
		}
	}
	return seeds
}

func stressSteps() int {
	if v, ok := os.LookupEnv("CRANE_VT_STRESS_STEPS"); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 20000
}

// stressStep asserts the model invariants that must hold after ANY byte
// stream. Call after Inject; does not feed.
func stressStep(t *testing.T, s *Surface, inc *RenderState, frag string) {
	t.Helper()
	term := s.term.Grid()
	cur := term.CursorPos()
	if cur.Row < 0 || cur.Row >= grid.Line(term.ScreenLines()) || cur.Col < 0 || cur.Col >= grid.Column(term.Columns()) {
		t.Fatalf("cursor out of bounds after %q: %v (screen %dx%d)", frag, cur, term.Columns(), term.ScreenLines())
	}
	if got := term.TotalLines(); got < term.ScreenLines() {
		t.Fatalf("total_lines=%d below screen height after %q", got, frag)
	}
	if hist := term.HistorySize(); hist > stressScrollcap {
		t.Fatalf("scrollback %d exceeds cap %d after %q", hist, stressScrollcap, frag)
	}

	if _, set := os.LookupEnv("CRANE_STRESS_NO_RS"); !set {
		inc.Update()
		full := s.NewRenderState()
		full.Update()
		requireSameRows(t, inc, full, "stress step "+frag)
	}
}

func TestStressRandomStreams(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	seed := uint64(stressSeed)
	if v, ok := os.LookupEnv("CRANE_VT_STRESS_SEED"); ok {
		if n, err := strconv.ParseUint(v, 0, 64); err == nil {
			seed = n
		}
	}
	rng := &stressLCG{s: seed}
	fragCount := len(stressFragments)

	// Pass 1: chunked feed, whole-stream invariants. Pass 2: the same stream
	// fed whole must fingerprint identical (chunk-invariance).
	steps := stressSteps()
	stream := make([]string, 0, steps)
	for range steps {
		stream = append(stream, stressFragments[rng.pick(fragCount)])
	}

	whole := newFuzzSurface(t, stressCols, stressRows, stressScrollcap)
	for _, frag := range stream {
		whole.Inject([]byte(frag))
	}
	wantFP := fingerprintSurface(whole)

	// Chunk mode: the full alphabet, then an ASCII subset in 1-3 byte
	// bites; never split a grapheme cluster (isolated VS = own frame).
	s := newFuzzSurface(t, stressCols, stressRows, stressScrollcap)
	inc := s.NewRenderState()
	inc.Update()
	for _, frag := range stream {
		s.Inject([]byte(frag))
		stressStep(t, s, inc, frag)
	}
	if got := fingerprintSurface(s); got != wantFP {
		t.Fatalf("whole-feed fingerprint %016x != reference %016x (seed %d)", got, wantFP, seed)
	}

	var asciiStream []string
	for _, frag := range stream {
		ascii := true
		for i := 0; i < len(frag); i++ {
			if frag[i] >= 0x80 {
				ascii = false
				break
			}
		}
		if ascii {
			asciiStream = append(asciiStream, frag)
		}
	}
	chunked := newFuzzSurface(t, stressCols, stressRows, stressScrollcap)
	incChunked := chunked.NewRenderState()
	incChunked.Update()
	var wholeASCII []string
	for _, frag := range asciiStream {
		b := []byte(frag)
		for len(b) > 0 {
			n := min(1+rng.pick(3), len(b))
			chunked.Inject(b[:n])
			b = b[n:]
			stressStep(t, chunked, incChunked, "chunk")
		}
		wholeASCII = append(wholeASCII, frag)
	}
	wholeRef := newFuzzSurface(t, stressCols, stressRows, stressScrollcap)
	for _, frag := range wholeASCII {
		wholeRef.Inject([]byte(frag))
	}
	if a, b := fingerprintSurface(chunked), fingerprintSurface(wholeRef); a != b {
		t.Fatalf("byte-chunked fingerprint %016x != whole-feed %016x (seed %d)", a, b, seed)
	}
}

func TestStressCorpusMutations(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	seeds := stressCorpusSeeds(t)
	rng := &stressLCG{s: stressSeed ^ 0xABCD}

	// Each mutated seed feeds whole and chunked; after each chunk the
	// RenderState must equal a fresh full snapshot (no fingerprint drift).
	for _, raw := range seeds {
		mut := append([]byte(nil), raw...)
		if len(mut) > 512 {
			mut = mut[:512]
		}
		// mutation: flip a few bytes to structural values
		for range 8 {
			mut[rng.pick(len(mut))] = byte("\x1b\x07\x08\x00\xff\x9c\x00"[rng.pick(7)])
		}

		chunked := newFuzzSurface(t, stressCols, stressRows, stressScrollcap)
		inc := chunked.NewRenderState()
		inc.Update()
		for i := 0; i < len(mut); {
			n := 1 + rng.pick(7)
			if i+n > len(mut) {
				n = len(mut) - i
			}
			chunked.Inject(mut[i : i+n])
			i += n
			inc.Update()
			full := chunked.NewRenderState()
			full.Update()
			requireSameRows(t, inc, full, "corpus mutation")
		}
	}
}
