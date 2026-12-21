package serow

// perf_test.go holds the frame and layout benchmarks. They run only
// under go test -bench; the ordinary suite just compiles them.
//
//	go test ./internal/serow/ -run '^$' -bench 'Benchmark(History|Graph)Frame' -benchmem

import (
	"context"
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// perfBackend is a do-nothing backend: the frame reads landed state, so
// only Close is ever called.
type perfBackend struct{ git.RepoBackend }

func (perfBackend) Close() error { return nil }

func (perfBackend) CommitFiles(ctx context.Context, hash, firstParent string) ([]git.CommitFile, error) {
	return nil, nil
}

func perfRows(n int) []git.CommitRow {
	rows := make([]git.CommitRow, n)
	for i := range rows {
		rows[i] = git.CommitRow{
			Hash:    fmt.Sprintf("%040d", n-1-i),
			Message: fmt.Sprintf("commit %d: a subject that is long enough to measure", i),
			Author:  "Tester",
		}
	}
	return rows
}

// perfHistoryBench builds a History (or Graph) tab with n landed rows
// and benchmarks one frame. The virtual list should keep the cost flat
// as n grows; a regression back to building every row shows up here.
func perfHistoryBench(b *testing.B, view viewKind, n int) {
	resetAppState()
	defer resetAppState()
	rows := perfRows(n)
	tab := &workspaceTab{app: app, viewSel: view, backend: perfBackend{}}
	tab.graphData = graphData{g: layoutGraph(rows), c: rows}
	tab.historyLoaded = true
	tab.tip, tab.tipOK = rows[0], true
	app.invalidate()
	app.tabs = []*workspaceTab{tab}
	app.invalidate()
	app.active = 0
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.Frame()
	b.ResetTimer()
	for range b.N {
		tr.Frame()
	}
}

func BenchmarkHistoryFrame(b *testing.B) {
	for _, n := range []int{200, 2000, 10000} {
		b.Run(fmt.Sprintf("rows=%d", n), func(b *testing.B) {
			perfHistoryBench(b, viewHistory, n)
		})
	}
}

func BenchmarkGraphFrame(b *testing.B) {
	for _, n := range []int{200, 2000} {
		b.Run(fmt.Sprintf("rows=%d", n), func(b *testing.B) {
			perfHistoryBench(b, viewGraph, n)
		})
	}
}

func BenchmarkLayoutGraph(b *testing.B) {
	for _, n := range []int{1000, 10000, 50000} {
		rows := perfRows(n)
		b.Run(fmt.Sprintf("rows=%d", n), func(b *testing.B) {
			b.ResetTimer()
			for range b.N {
				_ = layoutGraph(rows)
			}
		})
	}
}
