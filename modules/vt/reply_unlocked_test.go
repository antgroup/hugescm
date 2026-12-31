package vt

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// reply_unlocked_test.go pins the out-of-critical-section write-back: the terminal's reply stream must reach the host sink in the SAME byte order an inline answer produced, with its deferred host side (the OSC 52 clipboard load read / store write) resolving AFTER the Surface lock is released, and [Surface.FlushSync] must flush a synchronized-update frame orphaned by EOF.

// replyRecorder captures the Output sink's Write granularity alongside the deferred clipboard ops, so the test can assert both the byte stream and the ask-order of the host interactions.
type replyRecorder struct {
	DefaultSurfaceDelegate
	mu   sync.Mutex
	sunk []string // Output payloads, per Write call, in order
	sts  []string // ClipboardWrite payloads, in order
}

func (r *replyRecorder) Output(_ SurfaceID, p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sunk = append(r.sunk, string(p))
}

func (r *replyRecorder) ClipboardWrite(_ SurfaceID, _ ClipboardKind, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sts = append(r.sts, text)
}

func (r *replyRecorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.sunk))
	copy(out, r.sunk)
	return out
}

func (r *replyRecorder) stores() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.sts))
	copy(out, r.sts)
	return out
}

// clear empties the recording — replyRecorder is cumulative, so a multi-step test drains between steps.
func (r *replyRecorder) clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sunk, r.sts = nil, nil
}

// TestInjectReplyStreamByteOrder feeds one chunk holding an OSC 52 store, an OSC 52 load and a DSR 5, with a loader that would have answered inline, and asserts the sink saw exactly the inline byte sequence (load reply before the DSR reply; the store's clipboard write before the load's reply).
func TestInjectReplyStreamByteOrder(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	s.SetClipboardLoader(func(kind ClipboardKind) string { return "clip" })

	// store text "hello"; load kind 'p' with loader text "clip" → b64 "Y2xpcA=="; DSR 5 → "\x1b[0n". One chunk, so the inline-echo order is fully defined.
	s.Inject([]byte("\x1b]52;c;aGVsbG8=\x07" + "\x1b]52;p;?\x07" + "\x1b[5n"))

	sunk := rec.all()
	// The sink gets one Write per contiguous run (batched by the spool); the contract under test is the concatenated byte stream.
	if got := strings.Join(sunk, ""); got != strings.Join([]string{
		"\x1b]52;p;Y2xpcA==\a", // load reply, spliced at its ask position
		"\x1b[0n",              // DSR reply
	}, "") {
		t.Fatalf("reply stream = %q (per-Write %q), want the inline echo order", got, sunk)
	}
	if stores := rec.stores(); len(stores) != 1 || stores[0] != "hello" {
		t.Fatalf("deferred store = %v, want [hello]", stores)
	}
}

// TestInjectReplyStreamByteOrderMoreQueries widens the splice check: several pure-formatter replies (DA1, OSC 4 default-color query, DECRQM) around a clipboard load — the load's reply must land exactly where it was asked, not at the front or back of the drain.
func TestInjectReplyStreamByteOrderMoreQueries(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	s.SetColorResolver(func(index int) *ColorRGB { return &ColorRGB{R: 8, G: 16, B: 32} })
	s.SetClipboardLoader(func(ClipboardKind) string { return "π" }) // b64 "z4A="

	s.Inject([]byte("\x1b[0c" + // DA1 → \x1b[?62;4;6;22;52c
		"\x1b]4;1;?\x1b\\" + // OSC 4 query → \x1b]4;1;rgb:0808/1010/2020\x1b\\
		"\x1b]52;c;?\x07" + // load → \x1b]52;c;z4A=\a
		"\x1b[?4$p" + // DECRQM → \x1b[?4;0$y (IRM reset → 0)
		"\x1b[c")) // DA1 again

	want := strings.Join([]string{
		"\x1b[?62;4;6;22;52c",
		"\x1b]4;1;rgb:0808/1010/2020\x1b\\",
		"\x1b]52;c;z4A=\a",
		"\x1b[?4;2$y",
		"\x1b[?62;4;6;22;52c",
	}, "")
	if got := strings.Join(rec.all(), ""); got != want {
		t.Fatalf("reply stream = %q, want %q", got, want)
	}
}

// TestClipboardLoadRunsOffLock makes the deferred load's out-of-lock contract observable: the loader re-enters the Surface through a lock-taking method; if a regression moved the load back inside the critical section this blocks forever and the watchdog turns that into a failure with a message.
func TestClipboardLoadRunsOffLock(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	reentered := make(chan struct{})
	s.SetClipboardLoader(func(ClipboardKind) string {
		go func() {
			defer close(reentered)
			// Takes s.mu; a deadlock here is the failure signal.
			s.ModeBits()
		}()
		select {
		case <-reentered:
		case <-time.After(2 * time.Second):
			t.Errorf("clipboardLoader ran INSIDE the Surface critical section (lock re-entry blocked 2s)")
		}
		return "clip"
	})
	s.Inject([]byte("\x1b]52;c;?\x07"))
	sunk := strings.Join(rec.all(), "|")
	if sunk != "\x1b]52;c;Y2xpcA==\a" {
		t.Fatalf("load reply = %q, want %q", sunk, "\x1b]52;c;Y2xpcA==\a")
	}
}

// TestClipboardNoLoadNoReply keeps the no-loader behavior: an empty reply so the asking program never hangs on a query nobody answers.
func TestClipboardNoLoadNoReply(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	s.Inject([]byte("\x1b]52;c;?\x07"))
	if got := strings.Join(rec.all(), "|"); got != "\x1b]52;c;\a" {
		t.Fatalf("no-loader load reply = %q, want %q", got, "\x1b]52;c;\a")
	}
}

// TestFlushSyncRendersSplitSyncFrame is the ioLoop-EOF case: a program's last frame opens with a BSU and the stream ends before any ESU — nothing arrives to trigger Advance's expired branch, so without FlushSync the frame dies in the buffer and the screen shows stale content.
func TestFlushSyncRendersSplitSyncFrame(t *testing.T) {
	s := newTestSurface(t, 12, 2)
	s.Inject([]byte("\x1b[?2026h"))
	s.Inject([]byte("final frame")) // buffered; no ESU ever arrives (EOF).
	s.FlushSync()
	rs := s.NewRenderState()
	rs.Update()
	if got := strings.TrimRight(rs.TextRow(0), " "); got != "final frame" {
		t.Fatalf("post-EOF buffered frame lost: row0 = %q", got)
	}
	// probeSyncArmed is the in-package peek at the Crosswords' sync state.
	probe := func() (pending bool) {
		_, pending = s.term.SyncTimeout()
		return
	}
	if probe() {
		t.Fatal("FlushSync left the synchronized update armed")
	}
	// Idempotent: nothing armed, nothing to flush, no damage.
	s.FlushSync()
	rs2 := s.NewRenderState()
	rs2.Update()
	if got := strings.TrimRight(rs2.TextRow(0), " "); got != "final frame" {
		t.Fatalf("second flush clobbered the screen: %q", got)
	}
}

// TestFlushSyncNoopWhenClosed keeps the well-behaved case exactly: a properly closed BSU→ESU frame is already rendered and a trailing FlushSync must not disturb it (the host calls FlushSync on EVERY ingress EOF).
func TestFlushSyncNoopWhenClosed(t *testing.T) {
	s := newTestSurface(t, 12, 2)
	s.Inject([]byte("\x1b[?2026h" + "AB" + "\x1b[?2026l"))
	s.FlushSync() // EOF right after the ESU: no-op.
	rs := s.NewRenderState()
	rs.Update()
	if got := strings.TrimRight(rs.TextRow(0), " "); got != "AB" {
		t.Fatalf("closed sync frame disturbed by FlushSync: %q", got)
	}
}

// TestKittyClipSpliceOrder pins the OSC 5522 splice: a commit status and a read's OK/DATA/DONE both land at their ask position in the reply stream — the DSR asked after them replays after them, byte-identical to inline answering.
func TestKittyClipSpliceOrder(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	s.SetKittyClipboardWriter(func(KittyClipWriteRequest) KittyClipStatus { return KittyClipStatusDONE })
	s.SetKittyClipboardReader(func(KittyClipReadRequest) KittyClipReadReply {
		return KittyClipReadReply{Contents: []KittyClipContent{{Mime: "text/plain", Data: []byte("hi")}}}
	})

	// commit(deferred) → read(deferred) → DSR, one Inject so the order is under test
	s.Inject([]byte("\x1b]5522;type=write:id=7\x1b\\" +
		"\x1b]5522;type=wdata\x1b\\" +
		"\x1b]5522;type=read:id=8;dGV4dC9wbGFpbg==\x07" +
		"\x1b[5n"))

	want := strings.Join([]string{
		"\x1b]5522;type=write:status=DONE:id=7\x1b\\",
		"\x1b]5522;type=read:status=OK:id=8\x07",
		"\x1b]5522;type=read:status=DATA:id=8:mime=dGV4dC9wbGFpbg==;aGk=\x07",
		"\x1b]5522;type=read:status=DONE:id=8\x07",
		"\x1b[0n",
	}, "")
	if got := strings.Join(rec.all(), ""); got != want {
		t.Fatalf("kitty clip splice order = %q, want %q", got, want)
	}
}

// TestKittyClipNoArmsDenies keeps the no-wiring posture: with neither reader nor writer installed a commit answers EPERM (never silence — the program is waiting on the status) and a read answers EPERM too.
func TestKittyClipNoArmsDenies(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	s.Inject([]byte("\x1b]5522;type=write:id=9\x1b\\" + "\x1b]5522;type=wdata\x1b\\" +
		"\x1b]5522;type=read\x07" + "dGV4dC9wbGFpbg==" + "\x07"))
	got := strings.Join(rec.all(), "")
	if !strings.Contains(got, "type=write:status=EPERM:id=9\x1b\\") {
		t.Fatalf("no-writer commit = %q", got)
	}
	if !strings.Contains(got, "type=read:status=EPERM\x07") {
		t.Fatalf("no-reader read = %q", got)
	}
}

// TestReplyArmPanicReleasesTheLock injects a panicking reply arm into each deferred resolver: the deferred unlock must hold through the panic or the post-recover re-Lock below hangs.
func TestReplyArmPanicReleasesTheLock(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	for name, run := range map[string]func(){
		"clipboardLoad": func() {
			s.resolveClipboardLoad(pendingHostOp{at: 1, load: true, reply: func(string) { panic("boom") }})
		},
		"kittyRead": func() {
			s.resolveKittyClipRead(pendingHostOp{at: 1, kittyOp: kittyOpRead, kittyReply: func(crosswords.KittyClipReadReply) { panic("boom") }})
		},
		"kittyWrite": func() {
			s.resolveKittyClipWrite(pendingHostOp{at: 1, kittyOp: kittyOpWrite, kittyFinish: func(crosswords.KittyClipStatus) { panic("boom") }})
		},
	} {
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("%s: reply arm did not panic — the injection broke", name)
				}
			}()
			run()
		}()
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.SyncPending() // takes s.mu; a leaked lock hangs here
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: lock leaked across the panicking reply arm", name)
		}
	}
}

type applyReplyProbe struct {
	DefaultSurfaceDelegate
	mu           sync.Mutex
	s            *Surface
	output       []string
	stores       []string
	outputLocked bool
}

func (d *applyReplyProbe) Output(_ SurfaceID, p []byte) {
	locked := false
	if d.s != nil {
		if !d.s.mu.TryLock() {
			locked = true
		} else {
			d.s.mu.Unlock()
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.output = append(d.output, string(p))
	d.outputLocked = d.outputLocked || locked
}

func (d *applyReplyProbe) ClipboardWrite(_ SurfaceID, _ ClipboardKind, text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stores = append(d.stores, text)
}

// TestApplyStateBinaryReplaysTailOffLock pins the snapshot-tail contract: restoring a snapshot carrying a
// synchronized-update tail keeps it buffered; flushing replays OSC 52 stores and query replies after Surface.mu is released.
func TestApplyStateBinaryReplaysTailOffLock(t *testing.T) {
	src := newTestSurface(t, 40, 4)
	src.Inject([]byte("\x1b[?2026h"))
	src.Inject([]byte("\x1b]52;c;aGVsbG8=\x07\x1b[6n"))
	blob, ok := src.StateSnapshotBinary()
	if !ok {
		t.Fatal("StateSnapshotBinary refused")
	}

	probe := &applyReplyProbe{}
	dst := newTestSurfaceWith(t, probe, 40, 4, 1000)
	probe.s = dst
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	if _, pending := dst.SyncPending(); !pending {
		t.Fatal("restored snapshot lost the armed synchronized update")
	}
	probe.mu.Lock()
	if len(probe.stores) != 0 || len(probe.output) != 0 {
		probe.mu.Unlock()
		t.Fatal("restored sync tail replayed before flush")
	}
	probe.mu.Unlock()

	dst.FlushSync()
	probe.mu.Lock()
	defer probe.mu.Unlock()
	if probe.outputLocked {
		t.Fatal("delegate.Output ran while Surface.mu was held")
	}
	if len(probe.stores) != 1 || probe.stores[0] != "hello" {
		t.Fatalf("deferred clipboard stores = %v, want [hello]", probe.stores)
	}
	if out := strings.Join(probe.output, ""); !strings.Contains(out, "R") {
		t.Fatalf("DSR tail reply missing from output = %q", out)
	}
}

type clipboardWriteReentrantDelegate struct {
	DefaultSurfaceDelegate
	surface *Surface
	done    chan struct{}
}

func (d *clipboardWriteReentrantDelegate) ClipboardWrite(_ SurfaceID, _ ClipboardKind, _ string) {
	d.surface.HistorySize()
	close(d.done)
}

func TestClipboardWriteRunsOffLock(t *testing.T) {
	d := &clipboardWriteReentrantDelegate{done: make(chan struct{})}
	s := newTestSurfaceWith(t, d, 40, 4, 10)
	d.surface = s
	s.Inject([]byte("\x1b]52;c;aGVsbG8=\x07"))
	select {
	case <-d.done:
	case <-time.After(2 * time.Second):
		t.Fatal("ClipboardWrite ran under Surface.mu and deadlocked re-entering HistorySize")
	}
}

type wakeupReentrantDelegate struct {
	DefaultSurfaceDelegate
	surface *Surface
	woke    chan struct{}
}

func (d *wakeupReentrantDelegate) Wakeup(SurfaceID) {
	d.surface.HistorySize()
	close(d.woke)
}

func TestWakeupRunsOffLock(t *testing.T) {
	d := &wakeupReentrantDelegate{woke: make(chan struct{})}
	s := newTestSurfaceWith(t, d, 40, 4, 10)
	d.surface = s
	s.SelectionAll()
	select {
	case <-d.woke:
	case <-time.After(2 * time.Second):
		t.Fatal("Wakeup ran under Surface.mu and deadlocked re-entering HistorySize")
	}
}

// TestClipboardStoreKeepsReplyOrder pins the deferred-store splice: replies produced before an OSC 52 store reach Output before the host ClipboardWrite callback.
type orderRecorder struct {
	DefaultSurfaceDelegate
	mu  sync.Mutex
	evs []string
}

func (d *orderRecorder) Output(_ SurfaceID, p []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.evs = append(d.evs, "out:"+string(p))
}

func (d *orderRecorder) ClipboardWrite(_ SurfaceID, _ ClipboardKind, text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.evs = append(d.evs, "store:"+text)
}

func (d *orderRecorder) all() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.evs...)
}

func TestClipboardStoreKeepsReplyOrder(t *testing.T) {
	d := &orderRecorder{}
	s := newTestSurfaceWith(t, d, 40, 4, 10)
	s.Inject([]byte("\x1b[5n\x1b]52;c;aGVsbG8=\x07\x1b[6n"))
	want := []string{"out:\x1b[0n", "store:hello", "out:\x1b[1;1R"}
	got := d.all()
	if len(got) != len(want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events = %q, want %q", got, want)
		}
	}
}
