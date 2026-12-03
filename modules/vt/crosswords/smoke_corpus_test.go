package crosswords

// The real-machine smoke corpus (docs/perf/crane-cluster-smoke.txt) is pinned here: every shape line's `^^ want=N` must equal what the actual print path advances — the ON block is the cluster lane (DECSET 2027 default), the OFF block the per-rune legacy posture.

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

const smokePath = "../../../docs/perf/crane-cluster-smoke.txt"

// smokeLabelWidth is the corpus's fixed label column: the generator ljust(21)s the label and adds the separator space, so shapes start at byte 22.
const smokeLabelWidth = 22

type smokeCase struct {
	label string
	shape string
	want  int
	on    bool // true = the DECSET 2027 ON block
}

func parseSmokeCorpus(t *testing.T) []smokeCase {
	t.Helper()
	raw, err := os.ReadFile(smokePath)
	if err != nil {
		t.Fatalf("read smoke corpus: %v", err)
	}
	var cases []smokeCase
	on := true
	for line := range strings.SplitSeq(string(raw), "\n") {
		if strings.Contains(line, "2027 ON") {
			on = true
			continue
		}
		if strings.Contains(line, "2027 OFF") {
			on = false
			continue
		}
		idx := strings.Index(line, "^^ want=")
		if idx < 0 {
			continue
		}
		w, err := strconv.Atoi(strings.TrimSpace(line[idx+len("^^ want="):]))
		if err != nil {
			t.Fatalf("smoke want parse: %q: %v", line, err)
		}
		shape := strings.TrimRight(line[smokeLabelWidth:idx], "·")
		cases = append(cases, smokeCase{
			label: strings.TrimSpace(line[:smokeLabelWidth]),
			shape: shape,
			want:  w,
			on:    on,
		})
	}
	if len(cases) == 0 {
		t.Fatal("smoke corpus parsed zero shape lines (format drift)")
	}
	return cases
}

func TestClusterSmokeCorpusWants(t *testing.T) {
	for _, c := range parseSmokeCorpus(t) {
		tc := c
		t.Run(fmt.Sprintf("%s/2027on=%v", tc.label, tc.on), func(t *testing.T) {
			term := newTerm(2, 40, 0)
			if !tc.on {
				feed(term, "\x1b[?2027l")
			}
			term.PrintCodepoints([]rune(tc.shape))
			if got := int(term.grid.CursorPos().Col); got != tc.want {
				t.Fatalf("%q advanced %d cols, want %d — the smoke file's want or the cluster lane moved", tc.shape, got, tc.want)
			}
		})
	}
}
