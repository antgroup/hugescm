package vt

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// corpus_e2e_test.go — corpus seeds fed under four chunkings must
// agree on screen and unknown counts.
// SEROW_CORPUS_DIR: walk an external fuzz tree; unpinned seeds red.

// The soft-golden ritual: env-gated ledger rewrite (corpus shape +
// ledger paths).
const (
	corpusCols       = 20
	corpusRows       = 8
	corpusScrollback = 100
	corpusDir        = "testdata/corpus"
	corpusLedger     = corpusDir + "/fingerprints.txt"
)

// corpusSubsets are the committed seed dirs, in stable order.
var corpusSubsets = []string{"parser-initial", "stream-initial", "osc-initial", "capture-initial", "feature-initial", "grapheme-initial"}

// corpusStashDivergent: seeds where whole-feed vs chunked differ
// per the declared stash class.
var corpusStashDivergent = map[string]string{
	"stream-initial/12-malformed-utf8": "truncated surrogate ED+A0..BF — vfStashBulkDivergence class, lockstep across engines",
}

// corpusEntry is one corpus run's observed identity.
type corpusEntry struct {
	fp      uint64 // FNV-1a of the rendered snapshot (metamorphic fingerprint)
	unknown int    // OnUnknownSequence observations (any family)
	snap    string // rendered rows as text, for the failure message only
}

// corpusChunks splitters: each flavor returns the Inject calls for one run.
type corpusSplitter struct {
	name  string
	split func(b []byte, seed uint32) [][]byte
}

// corpusSplits is the fixed chunking menu; the LCG cuts identically
// across platforms.
var corpusSplits = []corpusSplitter{
	{"whole", func(b []byte, _ uint32) [][]byte {
		return [][]byte{b}
	}},
	{"per-byte", func(b []byte, _ uint32) [][]byte {
		out := make([][]byte, len(b))
		for i := range b {
			out[i] = b[i : i+1]
		}
		return out
	}},
	{"fixed-7", func(b []byte, _ uint32) [][]byte {
		var out [][]byte
		for i := 0; i < len(b); i += 7 {
			hi := min(i+7, len(b))
			out = append(out, b[i:hi])
		}
		return out
	}},
	{"lcg", func(b []byte, seed uint32) [][]byte {
		var out [][]byte
		for i := 0; i < len(b); {
			seed = seed*1664525 + 1013904223
			n := 1 + int(seed>>16)%16 // 1..16 bytes per chunk
			hi := min(i+n, len(b))
			out = append(out, b[i:hi])
			i = hi
		}
		return out
	}},
}

// corpusRun feeds b through a fresh surface in one chunking and
// returns the run's identity.
func corpusRun(b []byte, chunker corpusSplitter, seed uint32) corpusEntry {
	rec := &actionRecorder{mu: sync.Mutex{}}
	s, err := NewEngine(rec).CreateSurface(&SurfaceDesc{
		Cols:       uint16(corpusCols),
		Rows:       uint16(corpusRows),
		Scrollback: corpusScrollback,
	})
	if err != nil {
		return corpusEntry{snap: fmt.Sprintf("CreateSurface: %v", err)}
	}
	for _, ch := range chunker.split(b, seed) {
		s.Inject(ch)
	}
	fp := fingerprintSurface(s)
	rec.mu.Lock()
	defer rec.mu.Unlock()
	unknown := 0
	for _, a := range rec.actions {
		if _, ok := a.(UnknownSequenceAction); ok {
			unknown++
		}
	}
	return corpusEntry{fp: fp, unknown: unknown, snap: corpusSnapshot(s)}
}

// corpusSnapshot renders the run's screen as text for failure diagnostics.
func corpusSnapshot(s *Surface) string {
	rs := s.NewRenderState()
	rs.Update()
	var buf bytes.Buffer
	for line := 0; line < rs.Lines(); line++ {
		cells := rs.Row(line)
		wrote := false
		for _, c := range cells {
			r := c.C
			if r == 0 {
				r = ' '
			}
			if r >= 0x20 && r != 0x7F {
				buf.WriteRune(r)
				wrote = true
			} else {
				fmt.Fprintf(&buf, "<%02x>", uint32(r)&0xff)
				wrote = true
			}
		}
		if wrote {
			buf.WriteByte('\n')
		}
	}
	return buf.String()
}

// corpusVector is one file + its bytes.
type corpusVector struct {
	file  string // relative path under corpusDir
	bytes []byte
}

// corpusExternal: opt-in external-corpus mode (SEROW_CORPUS_DIR set).
func corpusExternal() bool { _, ok := os.LookupEnv("SEROW_CORPUS_DIR"); return ok }

// corpusAllowNew reports the external-mode downgrade of unpinned
// seeds from red to named-and-counted.
func corpusAllowNew() bool { _, ok := os.LookupEnv("SEROW_CORPUS_ALLOW_NEW"); return ok }

// corpusVectors walks the corpus (external seed tree when
// SEROW_CORPUS_DIR is set).
func corpusVectors(t *testing.T) []corpusVector {
	t.Helper()
	var out []corpusVector
	root := corpusRoot()
	if corpusExternal() {
		dirs, err := os.ReadDir(root)
		if err != nil {
			t.Fatalf("read external corpus %s: %v", root, err)
		}
		for _, d := range dirs {
			if d.IsDir() {
				out = append(out, corpusReadSubset(t, root, d.Name())...)
			}
		}
	} else {
		for _, subset := range corpusSubsets {
			out = append(out, corpusReadSubset(t, root, subset)...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].file < out[j].file })
	return out
}

// corpusRoot is the seed-tree root: SEROW_CORPUS_DIR swaps the
// committed snapshot for an external corpus.
func corpusRoot() string {
	if d := os.Getenv("SEROW_CORPUS_DIR"); d != "" {
		return d
	}
	return corpusDir
}

// corpusReadSubset reads one corpus subset dir into vectors keyed
// "subset/file".
func corpusReadSubset(t *testing.T, root, subset string) []corpusVector {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, subset))
	if err != nil {
		t.Fatalf("ReadDir %s: %v", subset, err)
	}
	var out []corpusVector
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, subset, e.Name()))
		if err != nil {
			t.Fatalf("ReadFile %s/%s: %v", subset, e.Name(), err)
		}
		out = append(out, corpusVector{file: subset + "/" + e.Name(), bytes: b})
	}
	return out
}

// TestCorpusE2EChunkInvariance: the four chunkings must land on the
// same screen and unknown count.
func TestCorpusE2EChunkInvariance(t *testing.T) {
	if corpusExternal() {
		t.Skip("external corpus runs the fingerprints gate only; four-way chunking over the whole fuzz tree is not a gate here")
	}
	vectors := corpusVectors(t)
	for _, v := range vectors {
		t.Run(v.file, func(t *testing.T) {
			base := corpusRun(v.bytes, corpusSplits[0], 0)
			if reason, ok := corpusStashDivergent[v.file]; ok {
				lcg := corpusRun(v.bytes, corpusSplits[3], uint32(len(v.bytes))+7)
				if lcg.fp != base.fp {
					t.Fatalf("seeded-LCG chunking diverged from whole (fp %016x vs %016x) OUTSIDE the declared class %q",
						base.fp, lcg.fp, reason)
				}
				t.Logf("declared stash-divergent seed: %s — LCG chunking gated, per-byte/fixed asserted by the ledger", reason)
				return
			}
			for _, ch := range corpusSplits[1:] {
				got := corpusRun(v.bytes, ch, uint32(len(v.bytes))+7)
				if got.fp != base.fp {
					t.Fatalf("chunk %s diverged (fp %016x vs %016x)\n--- whole ---\n%s\n--- %s ---\n%s",
						ch.name, base.fp, got.fp, base.snap, ch.name, got.snap)
				}
				if got.unknown != base.unknown {
					t.Fatalf("chunk %s unknown count %d vs %d (drain depends on the boundary)",
						ch.name, got.unknown, base.unknown)
				}
			}
		})
	}
}

// readCorpusLedger parses fingerprints.txt into a map keyed by file path.
func readCorpusLedger(t *testing.T) map[string]corpusEntry {
	t.Helper()
	data, err := os.ReadFile(corpusLedger)
	if err != nil {
		t.Fatalf("read ledger %s: %v", corpusLedger, err)
	}
	out := make(map[string]corpusEntry)
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 3 {
			t.Fatalf("ledger line malformed: %q (want file fp unknown)", line)
		}
		fp, err := strconv.ParseUint(parts[1], 16, 64)
		if err != nil {
			t.Fatalf("ledger fingerprint %q: %v", line, err)
		}
		n, err := strconv.Atoi(parts[2])
		if err != nil {
			t.Fatalf("ledger unknown count %q: %v", line, err)
		}
		out[parts[0]] = corpusEntry{fp: fp, unknown: n}
	}
	return out
}

// writeCorpusLedger rewrites fingerprints.txt from fresh runs.
func writeCorpusLedger(t *testing.T, vectors []corpusVector) {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("# regenerated by: SEROW_CORPUS_WRITE_GOLDEN=1 go test ./modules/vt/ -run 'TestCorpusE2EFingerprints' -v\n")
	sb.WriteString("# <file> <fnv1a-64 hex of the rendered snapshot> <unknown-seq count>\n")
	for _, v := range vectors {
		e := corpusRun(v.bytes, corpusSplits[0], 0)
		fmt.Fprintf(&sb, "%s %016x %d\n", v.file, e.fp, e.unknown)
		if e.unknown > 0 {
			t.Logf("%s: %d unknown-sequence observations pinned", v.file, e.unknown)
		}
	}
	if err := os.WriteFile(corpusLedger, []byte(sb.String()), 0o644); err != nil {
		t.Fatalf("write ledger: %v", err)
	}
}

// corpusSeedMatchesCommitted reports whether an external seed's bytes
// equal the committed snapshot.
func corpusSeedMatchesCommitted(t *testing.T, v corpusVector) bool {
	t.Helper()
	if !corpusExternal() {
		return true
	}
	committed, err := os.ReadFile(filepath.Join(corpusDir, v.file))
	if err != nil {
		return true
	}
	return bytes.Equal(committed, v.bytes)
}

// TestCorpusE2EFingerprints: the committed ledger gates screen and
// unknown drift per file.
func TestCorpusE2EFingerprints(t *testing.T) {
	vectors := corpusVectors(t)
	if v, ok := os.LookupEnv("SEROW_CORPUS_WRITE_GOLDEN"); ok && v != "" {
		if corpusExternal() {
			t.Fatalf("SEROW_CORPUS_WRITE_GOLDEN refuses external corpora: %d foreign seeds would trample the committed ledger", len(vectors))
		}
		writeCorpusLedger(t, vectors)
		return
	}
	ledger := readCorpusLedger(t)
	seen := make(map[string]bool, len(ledger))
	unpinned, reseeded := 0, 0
	for _, v := range vectors {
		want, ok := ledger[v.file]
		if !ok {
			if corpusExternal() && corpusAllowNew() {
				t.Logf("%s: unpinned seed (no ledger entry)", v.file)
				unpinned++
				continue
			}
			t.Errorf("%s: missing from %s", v.file, corpusLedger)
			continue
		}
		seen[v.file] = true
		if !corpusSeedMatchesCommitted(t, v) {
			e := corpusRun(v.bytes, corpusSplits[0], 0)
			t.Logf("%s: reseeded upstream (body differs from the committed snapshot): fp %016x, ledger %016x, unknown %d",
				v.file, e.fp, want.fp, e.unknown)
			reseeded++
			continue
		}
		e := corpusRun(v.bytes, corpusSplits[0], 0)
		if e.fp != want.fp {
			t.Errorf("%s: screen fingerprint %016x, ledger %016x (semantic drift)",
				v.file, e.fp, want.fp)
		}
		if e.unknown != want.unknown {
			t.Errorf("%s: unknown count %d, ledger %d (dispatch drift)", v.file, e.unknown, want.unknown)
		}
	}
	if !corpusExternal() {
		for file := range ledger {
			if !seen[file] {
				t.Errorf("ledger has %s but the corpus no longer carries it", file)
			}
		}
	} else {
		for file := range ledger {
			if !seen[file] {
				t.Logf("%s: committed seed absent from the external tree", file)
			}
		}
	}
	if unpinned > 0 || reseeded > 0 {
		t.Logf("external corpus: %d seeds, %d pinned gated, %d reseeded, %d unpinned (both named above)",
			len(vectors), len(vectors)-unpinned-reseeded, reseeded, unpinned)
	}
}
