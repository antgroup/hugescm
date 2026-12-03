package vt

import (
	"fmt"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// verify_metamorphic_test.go — Layer 4: metamorphic screen properties over the FULL 2-byte input space (256 singles + 65,536 pairs = 65,792 streams) through the REAL ingress (Surface.Inject). The fingerprint is FNV-1a 64 over the RENDERED snapshot rows + the cheap cursor/mode words — a rehydrated-screen identity, not a parser trace, so the copyRow/snapshot layer the trace oracle cannot see is covered. Properties: P1 devour (every stream through a FRESH 10×8 surface without panic/hang); P2 chunk invariance (whole == per-byte fingerprint); P3 damage agreement (sampled ~4k: an INCREMENTAL RenderState pulled from before the write fingerprint-equals a from-scratch full snapshot), fanned across a bounded worker pool so the -race multiplier stays bounded.

const (
	vfCols       = 10
	vfRows       = 8
	vfScrollback = 8
	// vfStreams = 256 singles + 65,536 pairs: n < 256 encodes the single byte n; n-256 encodes the pair (hi = (n-256)>>8, lo = (n-256)&0xff).
	vfStreams = 256 + 65536
)

// fnv1a is an allocation-free FNV-1a 64 accumulator over the snapshot rows.
type fnv1a struct{ h uint64 }

const (
	fnvOffset = 14695981039346656037
	fnvPrime  = 1099511628211
)

func (f *fnv1a) b(x byte)     { f.h ^= uint64(x); f.h *= fnvPrime }
func (f *fnv1a) u16(x uint16) { f.b(byte(x)); f.b(byte(x >> 8)) }
func (f *fnv1a) u32(x uint32) {
	f.b(byte(x))
	f.b(byte(x >> 8))
	f.b(byte(x >> 16))
	f.b(byte(x >> 24))
}
func (f *fnv1a) rune(r rune) { f.u32(uint32(r)) }
func (f *fnv1a) flag(ok bool) {
	if ok {
		f.b(1)
	} else {
		f.b(0)
	}
}

func (f *fnv1a) color(c grid.Color) {
	f.b(uint8(c.Kind))
	f.b(c.Index)
	f.b(c.R)
	f.b(c.G)
	f.b(c.B)
	f.u16(uint16(c.Named))
}

// str folds a string with an explicit 0 terminator (URI payloads).
func (f *fnv1a) str(s string) {
	for i := 0; i < len(s); i++ {
		f.b(s[i])
	}
	f.b(0)
}

func (f *fnv1a) cell(c grid.RenderCell) {
	f.rune(c.C)
	f.b(uint8(c.Wide))
	f.u16(uint16(c.Flags))
	f.color(c.FG)
	f.color(c.BG)
	f.color(c.UnderlineColor)
	if c.Extra == nil {
		f.b(0)
		return
	}
	f.b(1)
	f.u16(uint16(len(c.Extra.Zerowidth)))
	for _, z := range c.Extra.Zerowidth {
		f.rune(z)
	}
	f.flag(c.Extra.Hyperlink != nil)
	if c.Extra.Hyperlink != nil {
		f.str(c.Extra.Hyperlink.URI())
	}
}

// fingerprintRows folds a rendered snapshot: dims, every visible row's every cell, then the cheap cursor/mode words. Zero allocations (read-only RenderState accessors + value fields).
func fingerprintRows(rs *RenderState) uint64 {
	f := fnv1a{fnvOffset}
	lines := rs.Lines()
	f.u32(uint32(lines))
	f.u32(uint32(rs.Columns()))
	for i := range lines {
		row := rs.Row(i)
		f.u32(uint32(len(row)))
		for _, c := range row {
			f.cell(c)
		}
	}
	curLine, curCol := rs.Cursor()
	f.u32(uint32(curLine))
	f.u32(uint32(curCol))
	f.flag(rs.CursorVisible())
	f.b(uint8(rs.CursorShape()))
	f.flag(rs.AltScreen())
	f.u32(uint32(rs.DisplayOffset()))
	f.u32(uint32(rs.HistorySize()))
	return f.h
}

// fingerprintSurface pulls a fresh full snapshot and folds it.
// fingerprintMixed folds the screen hash with the model digest: modes, region,
// margins, tab stops, charsets, saved cursor, title — state the screen hash
// cannot see (RFC 0052 §3.1). P2 and P3 both compare through this one shape.
func fingerprintMixed(screen uint64, s *Surface) uint64 {
	f := fnv1a{fnvOffset}
	f.u32(uint32(screen >> 32))
	f.u32(uint32(screen))
	model := s.term.ModelFingerprint()
	f.u32(uint32(model >> 32))
	f.u32(uint32(model))
	return f.h
}

func fingerprintSurface(s *Surface) uint64 {
	rs := s.NewRenderState()
	rs.Update()
	return fingerprintMixed(fingerprintRows(rs), s)
}

// vfHashKey sorts the pair space deterministically for the short tier: the raw stream bytes under a byte-string compare.
func vfHashKey(n int) string { return string(vfStream(n)) }

// vfShortPicks returns the short tier's deterministic subset: all 256 singles plus the hash-ordered first 4096 pairs.
func vfShortPicks() []int {
	idx := make([]int, 0, 65536)
	for n := 256; n < vfStreams; n++ {
		idx = append(idx, n)
	}
	keys := make(map[int]string, len(idx))
	for _, n := range idx {
		keys[n] = vfHashKey(n)
	}
	sort.Slice(idx, func(i, j int) bool { return keys[idx[i]] < keys[idx[j]] })
	out := make([]int, 0, 256+4096)
	for n := range 256 {
		out = append(out, n)
	}
	return append(out, idx[:4096]...)
}

// vfStream decodes matrix index n into its byte stream.
func vfStream(n int) []byte {
	if n < 256 {
		return []byte{byte(n)}
	}
	p := n - 256
	return []byte{byte(p >> 8), byte(p)}
}

// vfSampled reports whether matrix index n joins the P3 damage sample: content-addressed (fold of the stream bytes; the same stream picks the same sample in the short and full tiers) and deterministic, with the four-bit mask holding the sample at ~1/16 of the space ≈ 4k streams.
func vfSampled(n int) bool {
	const sampleBits = 0b1111 // all four clear ⇒ sampled ⇒ ~1/16
	k := uint32(2166136261)
	for _, x := range vfStream(n) {
		k ^= uint32(x)
		k *= 16777619
	}
	return k&sampleBits == 0
}

// vfStashBulkDivergence reports whether the 2-byte stream sits in the DECLARED stash×bulk UTF-8 divergence class — the exact 128 (of 65,792) streams where the ground RUN path and the per-byte PARTIAL stash path produce different screens: whole-feed prints one U+FFFD and reprocesses the 2nd byte as bare C1, per-byte resolves the stash invalid and emits NOTHING. The engines diverge identically whole-vs-per-byte — pairwise lockstep, so a one-sided fix would break the oracle byte-parity red-line; any divergence OUTSIDE this predicate is a fresh regression. Classes: lead 0xE0 + 2nd 0x80..0x9F (32), 0xED + 0xA0..0xBF (32), 0xF0 + 0x80..0x8F (16), 0xF4 + 0x90..0xBF (48).
func vfStashBulkDivergence(n int) bool {
	stream := vfStream(n)
	if len(stream) != 2 {
		return false
	}
	lo, hi := stream[0], stream[1]
	switch lo {
	case 0xE0:
		return hi >= 0x80 && hi <= 0x9F
	case 0xED:
		return hi >= 0xA0 && hi <= 0xBF
	case 0xF0:
		return hi >= 0x80 && hi <= 0x8F
	case 0xF4:
		return hi >= 0x90 && hi <= 0xBF
	}
	return false
}

// vfStats is one worker's tallies; each goroutine owns a slot so there is no shared counter to lock (the parent reads all slots after Wait).
type vfStats struct {
	p2, p3, allowed int
	failure         string // first property violation in this worker's range
}

// vfSurface is newFuzzSurface without the t.Fatalf: a worker goroutine may not call FailNow, so construction errors come back as values.
func vfSurface() (*Surface, error) {
	return NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: vfCols, Rows: vfRows, Scrollback: vfScrollback})
}

// vfRunRange is one worker's slice of the matrix: fresh surfaces per stream (mode/charset/alt state must never leak between streams — part of P1's contract), three properties per stream.
func vfRunRange(ns []int, st *vfStats) {
	for _, n := range ns {
		if st.failure != "" {
			return // stop the range on the first property violation
		}
		stream := vfStream(n)
		sampled := vfSampled(n)

		// --- P1 (devour) + the whole-feed fingerprint ---------------------
		var fpWhole uint64
		if sampled {
			// P3 setup on the same surface: carry the (empty) incremental rows ACROSS the write so the post-write Update exercises the re-copy-only-dirty-rows path.
			s, err := vfSurface()
			if err != nil {
				st.failure = fmt.Sprintf("P1 surface create: %v", err)
				return
			}
			inc := s.NewRenderState()
			inc.Update()
			s.Inject(stream)
			inc.Update()
			fpWhole = fingerprintMixed(fingerprintRows(inc), s)
			full := s.NewRenderState()
			full.Update()
			if fpFull := fingerprintMixed(fingerprintRows(full), s); fpFull != fpWhole {
				st.failure = fmt.Sprintf("P3 incremental != full: stream n=%d %q\n fp(inc)=%#016x fp(full)=%#016x",
					n, hexStream(stream), fpWhole, fpFull)
				return
			}
			st.p3++
		} else {
			s, err := vfSurface()
			if err != nil {
				st.failure = fmt.Sprintf("P1 surface create: %v", err)
				return
			}
			s.Inject(stream)
			fpWhole = fingerprintSurface(s)
		}

		// --- P2 (chunk invariance): same stream, chunked feed -------------
		sc, err := vfSurface()
		if err != nil {
			st.failure = fmt.Sprintf("P2 surface create: %v", err)
			return
		}
		for _, part := range stream {
			sc.Inject([]byte{part})
		}
		if fpChunk := fingerprintSurface(sc); fpChunk != fpWhole {
			if vfStashBulkDivergence(n) {
				// Declared class (see vfStashBulkDivergence); counted so the ledger/allowlist stays honest, never silently widened.
				st.allowed++
			} else {
				st.failure = fmt.Sprintf("P2 chunk invariance: stream n=%d %q\n fp(whole)=%#016x fp(chunked)=%#016x (not in the declared stash×bulk class)",
					n, hexStream(stream), fpWhole, fpChunk)
				return
			}
		}
		st.p2++
	}
}

// vfNodeRun runs the three properties over the given subset of the ≤2-byte matrix, fanned across a bounded worker pool (independent surfaces per worker).
func vfNodeRun(t *testing.T, ns []int) {
	t.Helper()
	workers := max(min(runtime.GOMAXPROCS(0), 16), 1)
	if len(ns) < workers*64 {
		workers = 1
	}

	t0 := time.Now()
	stats := make([]vfStats, workers)
	if workers == 1 {
		vfRunRange(ns, &stats[0])
	} else {
		step := (len(ns) + workers - 1) / workers
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			lo := w * step
			if lo >= len(ns) {
				break
			}
			wg.Add(1)
			go func(part []int, st *vfStats) {
				defer wg.Done()
				vfRunRange(part, st)
			}(ns[lo:min(lo+step, len(ns))], &stats[w])
		}
		wg.Wait()
	}

	p2, p3, allowed := 0, 0, 0
	for _, st := range stats {
		p2 += st.p2
		p3 += st.p3
		allowed += st.allowed
	}
	for _, st := range stats {
		if st.failure != "" {
			t.Fatal(st.failure)
		}
	}
	elapsed := time.Since(t0)
	// The shrink hint is meaningful only over the FULL space (the short tier's hash-ordered prefix deliberately catches none of the class).
	if len(ns) == vfStreams && allowed == 0 {
		t.Logf("P2 declared-divergence count is 0: the stash×bulk class now agrees — shrink/remove vfStashBulkDivergence")
	}
	t.Logf("metamorphic run: streams=%d p2(chunked)=%d p3(damage)=%d declared-divergent=%d in %s (%.0f streams/s)",
		len(ns), p2, p3, allowed, elapsed.Round(time.Millisecond),
		float64(len(ns))/elapsed.Seconds())
}

func hexStream(b []byte) string {
	out := ""
	for i, x := range b {
		if i > 0 {
			out += " "
		}
		out += fmt.Sprintf("%02x", x)
	}
	return out
}

// TestVerifyMetamorphic is the full ≤2-byte space (65,792 streams); included by `make vt-verify` and the default `go test ./pkg/vt/...` tier.
func TestVerifyMetamorphic(t *testing.T) {
	if testing.Short() {
		t.Skip("full 2-byte metamorphic space is the vt-verify tier; -short runs TestVerifyMetamorphicShort")
	}
	ns := make([]int, 0, vfStreams)
	for n := range vfStreams {
		ns = append(ns, n)
	}
	vfNodeRun(t, ns)
}

// TestVerifyMetamorphicShort is the -short tier: all 256 singles plus the hash-ordered first 4096 pairs, deterministic across runs.
func TestVerifyMetamorphicShort(t *testing.T) {
	if !testing.Short() {
		t.Skip("short tier is a -short-only tier (the full space runs without -short)")
	}
	vfNodeRun(t, vfShortPicks())
}
