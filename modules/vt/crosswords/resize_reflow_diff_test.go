package crosswords

// resize_reflow_diff_test.go is the mid-stream resize differential: a randomized line stream resized repeatedly must leave the same visible screen and scrollback as the same bytes fed to a fresh terminal at the final size. History is sized so the shrink never hits the row cap (cap eviction is not a reflow difference).

import (
	"math/rand"
	"testing"
)

// resizeDiffAlphabets spans ASCII, CJK, mixed, and combining clusters; widths stay >= 2 because a one-column terminal cannot hold a wide char.
var resizeDiffAlphabets = []string{
	"abcdefghij",
	"你好世界终端",
	"a你b好c世",
	"éẍab",
}

// TestResizeReflowDifferential — live resize reflow equals the fresh-feed layout at the target size, visible screen and scrollback alike.
func TestResizeReflowDifferential(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for trial := range 1000 {
		alpha := []rune(resizeDiffAlphabets[rng.Intn(len(resizeDiffAlphabets))])
		var buf []byte
		for range 25 {
			n := rng.Intn(45)
			line := make([]rune, n)
			for j := range line {
				line[j] = alpha[rng.Intn(len(alpha))]
			}
			buf = append(buf, string(line)...)
			buf = append(buf, '\r', '\n')
		}
		startRows, startCols := 3+rng.Intn(8), 2+rng.Intn(29)

		live := newTerm(startRows, startCols, 2000)
		feed(live, string(buf))
		for range 5 {
			live.SetSize(3+rng.Intn(8), 2+rng.Intn(29))
		}
		finalRows, finalCols := 3+rng.Intn(8), 2+rng.Intn(29)
		live.SetSize(finalRows, finalCols)

		fresh := newTerm(finalRows, finalCols, 2000)
		feed(fresh, string(buf))

		if got, want := string(live.ContentsFormatted()), string(fresh.ContentsFormatted()); got != want {
			t.Fatalf("trial %d: visible screen diverged from the fresh feed (start %dx%d, final %dx%d)\n got=%q\nwant=%q",
				trial, startCols, startRows, finalCols, finalRows, got, want)
		}
		if got, want := live.grid.HistorySize(), fresh.grid.HistorySize(); got != want {
			t.Fatalf("trial %d: history size %d, fresh feed %d (start %dx%d, final %dx%d)",
				trial, got, want, startCols, startRows, finalCols, finalRows)
		}
		for k := 1; k <= fresh.grid.HistorySize(); k++ {
			if got, want := live.rowTextTrimmed(-k, finalCols), fresh.rowTextTrimmed(-k, finalCols); got != want {
				t.Fatalf("trial %d: history row -%d diverged (start %dx%d, final %dx%d)\n got=%q\nwant=%q",
					trial, k, startCols, startRows, finalCols, finalRows, got, want)
			}
		}
	}
}

// TestResizeReflowDifferentialKeepsScrollback pins the long-output shape directly: 400 logical lines at width 30 overflow the 24-row screen, then a narrow/widen round trip keeps the same text in screen + scrollback as a fresh feed at the final width.
func TestResizeReflowDifferentialKeepsScrollback(t *testing.T) {
	const cols, rows = 30, 24
	var buf []byte
	for range 400 {
		buf = append(buf, []byte("long output line that wraps across the terminal width 0123456789\r\n")...)
	}
	live := newTerm(rows, cols, 20000)
	feed(live, string(buf))
	live.SetSize(rows, 11)
	live.SetSize(rows, 47)
	live.SetSize(rows, cols)

	fresh := newTerm(rows, cols, 20000)
	feed(fresh, string(buf))

	if got, want := string(live.ContentsFormatted()), string(fresh.ContentsFormatted()); got != want {
		t.Fatalf("visible screen diverged after the round trip\n got=%q\nwant=%q", got, want)
	}
	if got, want := live.grid.HistorySize(), fresh.grid.HistorySize(); got != want {
		t.Fatalf("history size %d after the round trip, fresh feed %d", got, want)
	}
}
