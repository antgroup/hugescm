package crosswords

// grapheme_parity_corpus_test.go — the mass parity gate: ALL 853 official UAX #29 corpus shapes driven through BOTH print lanes. Routing follows the parser's REAL dispatch (dispatchCodepoints): C0/C1/DEL codepoints Execute on both terms, the printable stretches ride the cluster lanes — so even the CR/LF and Control cases are in-contract, not bypassed. The oracle is the segmenter's full pass (legacyPrintSlice — the pre-RFC PrintSlice body): the load-bearing invariant is "lookahead output == one-pass output, byte for byte, on every official shape".

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// loadOfficialCorpus reads the 853 UAX #29 shapes stored one Go-quoted literal per line.
func loadOfficialCorpus(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/grapheme_corpus.txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	corpus := make([]string, len(lines))
	for i, line := range lines {
		s, err := strconv.Unquote(strings.TrimSpace(line))
		if err != nil {
			t.Fatalf("corpus line %d: %v", i+1, err)
		}
		corpus[i] = s
	}
	return corpus
}

// isExecRune mirrors dispatchCodepoints's Execute arm (parser/ground.go): the codepoints that never reach a print lane in production.
func isExecRune(r rune) bool {
	return r < 0x20 || r == 0x7F || (r >= 0x80 && r <= 0x9F)
}

// runDispatchParity routes one official corpus case through the parser-shaped dispatch on two fresh terms — legacy lane vs lookahead lane — and compares the byte-level end state.
func runDispatchParity(t *testing.T, idx int, s string) {
	t.Helper()
	legacy, next := newTerm(4, 20, 2), newTerm(4, 20, 2)
	var run []rune
	beat := func() {
		if len(run) == 0 {
			return
		}
		legacyPrintSlice(legacy, run)
		next.PrintSlice(run)
		run = run[:0]
	}
	for _, r := range s {
		if isExecRune(r) {
			beat()
			legacy.Execute(byte(r))
			next.Execute(byte(r))
			continue
		}
		run = append(run, r)
	}
	beat()
	if a, b := termCellDump(legacy), termCellDump(next); a != b {
		t.Fatalf("case %d %q: cells diverged\n legacy: %s\n new:    %s", idx, s, a, b)
	}
	if a, b := altPlain(legacy), altPlain(next); a != b {
		t.Fatalf("case %d %q: text diverged\n legacy: %q\n new:    %q", idx, s, a, b)
	}
}

// TestGraphemeParityOfficialCorpus — every official shape, one case each. No subtests: 853 t.Run frames cost more than the comparisons themselves — the failure message carries the case index and its escaped input.
func TestGraphemeParityOfficialCorpus(t *testing.T) {
	corpus := loadOfficialCorpus(t)
	if len(corpus) != 853 {
		t.Fatalf("official corpus drifted: %d cases, want 853 (regenerate from modules/uax29/graphemes' unicode_test table)", len(corpus))
	}
	for i, s := range corpus {
		runDispatchParity(t, i, s)
	}
}
