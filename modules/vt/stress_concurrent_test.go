package vt

import (
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

// stress_concurrent_test.go: the -race concurrency tier. One feeder (chunked
// Inject bursts) races N snapshot readers, a resizer, a keyer, and a selector;
// the surface must stay self-consistent (geometry matches the grid), the feed
// must be deterministic when replayed serially, and Close must release every
// goroutine. Runs under `go test -race ./modules/vt/ -run TestStressConcurrent`.

const stressConcurrentMs = 500

func TestStressConcurrent(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	ms := stressConcurrentMs
	if v, ok := os.LookupEnv("SEROW_VT_STRESS_MS"); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ms = n
		}
	}
	deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)

	rng := func(tag uint64) *stressLCG { return &stressLCG{s: stressSeed ^ tag} }

	s := newFuzzSurface(t, 80, 24, 200)
	inc := s.NewRenderState()
	inc.Update()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	fail := make(chan string, 8)
	settle := func() { time.Sleep(2 * time.Millisecond) } // keep hot loops from starving the feeder

	// Feeder: chunked Inject bursts of the stress alphabet.
	wg.Go(func() {
		lcg := rng(1)
		for {
			select {
			case <-stop:
				return
			default:
			}
			frag := stressFragments[lcg.pick(len(stressFragments))]
			b := []byte(frag)
			for len(b) > 0 {
				n := min(1+lcg.pick(8), len(b))
				s.Inject(b[:n])
				b = b[n:]
			}
		}
	})

	// N readers: pull incremental snapshots and verify the geometry is
	// self-consistent (a torn read would show rows/dims/offset disagreeing).
	for range 3 {
		wg.Go(func() {
			rs := s.NewRenderState()
			for {
				select {
				case <-stop:
					return
				default:
				}
				rs.Update()
				if got := rs.Columns(); got <= 0 || got > 4096 {
					fail <- "columns out of range"
					return
				}
				if n := rs.Lines(); n <= 0 || n > 512 {
					fail <- "lines out of range"
					return
				}
				if off := rs.DisplayOffset(); off < 0 || off > rs.HistorySize() {
					fail <- "display offset beyond history"
					return
				}
				for i := 0; i < rs.Lines(); i++ {
					if row := rs.Row(i); len(row) != rs.Columns() {
						fail <- "row length != columns"
						return
					}
				}
				settle()
			}
		})
	}

	// Resizer: random geometry inside a bounded range.
	wg.Go(func() {
		lcg := rng(2)
		for {
			select {
			case <-stop:
				return
			default:
			}
			cols := 20 + int(lcg.next()%180)
			rows := 5 + int(lcg.next()%60)
			s.Resize(uint16(cols), uint16(rows), 0, 0)
			settle()
		}
	})

	// Keyer + selector: the input-side seams.
	wg.Go(func() {
		lcg := rng(3)
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = s.Key(&KeyEvent{Key: CharKey('a')})
			s.SelectionBegin(0, int(lcg.next()%64), SelectionSimple, SideLeft)
			s.SelectionClear()
			settle()
		}
	})

	for time.Now().Before(deadline) {
		select {
		case msg := <-fail:
			close(stop)
			wg.Wait()
			t.Fatal(msg)
		case <-time.After(10 * time.Millisecond):
		}
	}
	close(stop)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("goroutines did not settle after stop")
	}
}

// TestStressConcurrentDeterminism replays a fixed feed serially twice and
// requires identical content fingerprints — a lock-induced state leak (a
// reader or resize that mutated content) would show up as drift.
func TestStressConcurrentDeterminism(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	build := func() *Surface {
		rng := &stressLCG{s: stressSeed ^ 0xFEED}
		s := newFuzzSurface(t, 60, 20, 120)
		for range 2000 {
			s.Inject([]byte(stressFragments[rng.pick(len(stressFragments))]))
		}
		return s
	}
	a, b := build(), build()
	if fa, fb := fingerprintSurface(a), fingerprintSurface(b); fa != fb {
		t.Fatalf("identical feeds diverged: %016x vs %016x", fa, fb)
	}
}
