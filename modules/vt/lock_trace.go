// lock_trace.go — the SEROW_IMAGE_LOCK_TRACE observer gauge over pkg/vt's Surface critical sections: every lock hold longer than the threshold logs one line, with a 30-second aggregate from the same sampler. Also the SEROW_VT_LOCK_DEBUG re-entrancy witness: the advance path records its holder goroutine so Surface entry points can log a delegate re-entrant call before it deadlocks at Lock. Gate reads once at init; with a gate off every hook is a branch-never-taken.
package vt

import (
	"bytes"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// lockTraceOver is the hold-time threshold the per-occurrence line fires at.
const lockTraceOver = 5 * time.Millisecond

// imageLockTraceEnabled latches the env once (LookupEnv presence, never re-read per byte).
var imageLockTraceEnabled = sync.OnceValue(func() bool {
	_, ok := lookupEnvCompat("SEROW_IMAGE_LOCK_TRACE", "CRANE_IMAGE_LOCK_TRACE")
	return ok
})

func lookupEnvCompat(name, legacy string) (string, bool) {
	if v, ok := os.LookupEnv(name); ok {
		return v, true
	}
	return os.LookupEnv(legacy)
}

// lockTraceEpoch is the gauge's monotonic zero (process start): every window stamp reads time.Since off it, so NTP steps can't skew the 30-second windows the way a wall-clock stamp would.
var lockTraceEpoch = time.Now()

// lockTrace accumulates hold times between the 30s reports. Atomics only — a test harness may stack Surfaces, so nothing assumes a single writer.
type lockTrace struct {
	count   atomic.Uint64 // holds inside the current window
	totalNs atomic.Uint64 // their sum
	maxNs   atomic.Uint64 // longest hold inside the current window
	over    atomic.Uint64 // holds over the threshold inside the window
	lastNs  atomic.Int64  // monotonic ns since lockTraceEpoch of the last report (0 = none yet)
}

// global sampler — single-voiced 30s reports across Surfaces.
var lockTraceSampler lockTrace

// lockHoldAt marks the caller as inside a hold; call the returned func as `defer lockHoldAt(kind)()` from the locked region so the END stamp lands after the region body (before Release, LIFO) — the end closure accounts the hold and fires the over-threshold line + the 30s aggregate.
func lockHoldAt(kind string) func() {
	if !imageLockTraceEnabled() {
		return func() {}
	}
	t0 := time.Now()
	return func() {
		d := time.Since(t0)
		ns := uint64(d.Nanoseconds())
		s := &lockTraceSampler
		s.count.Add(1)
		s.totalNs.Add(ns)
		for {
			cur := s.maxNs.Load()
			if ns <= cur || s.maxNs.CompareAndSwap(cur, ns) {
				break
			}
		}
		if d > lockTraceOver {
			s.over.Add(1)
			slog.Info("vt: lock hold over threshold",
				"kind", kind,
				"holdMs", float64(d.Microseconds())/1e3,
			)
		}
		s.maybeReport(time.Now(), kind)
	}
}

// maybeReport lands the 30-second aggregate — no ticker goroutine, no lock; stamps are monotonic ns since lockTraceEpoch, never wall clock.
func (s *lockTrace) maybeReport(now time.Time, kind string) {
	stamp := int64(now.Sub(lockTraceEpoch))
	last := s.lastNs.Load()
	if last != 0 && time.Duration(stamp-last) < 30*time.Second {
		return
	}
	if !s.lastNs.CompareAndSwap(last, stamp) {
		return
	}
	span := 30 * time.Second
	if last != 0 {
		span = time.Duration(stamp - last)
	}
	// Max drains FIRST, under the same stamp as the count/total swaps: swapping count first and reading max at log time let a hold that landed mid-swap put its count in the next window while its peak rode this one out (a swallowed max / a max with no matching count).
	maxMs := float64(s.maxNs.Swap(0)) / 1e6
	count, total, over := s.count.Swap(0), s.totalNs.Swap(0), s.over.Swap(0)
	var avgMs float64
	if count > 0 {
		avgMs = float64(total) / float64(count) / 1e6
	}
	slog.Info("vt: lock trace window",
		"kind", kind,
		"holds", count,
		"avgMs", avgMs,
		"maxMs", maxMs,
		"over5ms", over,
		"windowSec", span.Seconds(),
	)
}

// lockDebugEnabled latches SEROW_VT_LOCK_DEBUG once at init; tests flip the var directly.
var lockDebugEnabled = lookupLockDebugEnabled()

func lookupLockDebugEnabled() bool {
	_, ok := lookupEnvCompat("SEROW_VT_LOCK_DEBUG", "CRANE_VT_LOCK_DEBUG")
	return ok
}

// reentWatch witnesses the advance path's lock holder so a delegate re-entrant Surface call is a loud error instead of a permanent hang.
type reentWatch struct {
	holder atomic.Int64  // goroutine id recorded while [Surface.mu] is held on the advance path; 0 = none
	hits   atomic.Uint64 // re-entrant calls detected; diagnostic + test gauge
}

// hold marks the calling goroutine as the lock holder until the released func runs (call as `defer s.reent.hold()()` right after Lock so release lands before Unlock); no-op with the gate off.
func (w *reentWatch) hold() func() {
	if !lockDebugEnabled {
		return func() {}
	}
	w.holder.Store(goroutineID())
	return func() { w.holder.Store(0) }
}

// detect reports a call from the holder goroutine — the exact shape that deadlocks at Lock — as a loud error; true ⇒ the caller must return before Lock.
func (w *reentWatch) detect(method string) bool {
	if !lockDebugEnabled {
		return false
	}
	h := w.holder.Load()
	if h == 0 || h != goroutineID() {
		return false
	}
	w.hits.Add(1)
	slog.Error("vt: re-entrant Surface call from delegate callback will deadlock on this non-reentrant mutex", "method", method)
	return true
}

// goroutineID parses the leading "goroutine N" off a single-goroutine runtime.Stack dump.
func goroutineID() int64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	head := buf[:n]
	if i := bytes.IndexByte(head, '\n'); i >= 0 {
		head = head[:i]
	}
	fields := strings.Fields(string(head))
	if len(fields) < 2 {
		return 0
	}
	id, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0
	}
	return id
}
