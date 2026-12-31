package conosta

import (
	"fmt"
	"log/slog"
	"os"
)

// traceOutputBytes gates the per-write wcp.out trace; -verbose alone must not flood on per-char console writes (WINCONPTY_TRACE_OUT=1 enables it).
var traceOutputBytes = func() bool {
	v := os.Getenv("WINCONPTY_TRACE_OUT")
	return v != "" && v != "0"
}()

// applier is the write surface of the shared console model; *Surface and its adapter satisfy it.
type applier interface{ ApplyVT([]byte) }

// sinkHost is the driver facts the output sink needs; pipelessDriver implements it.
type sinkHost interface {
	applyVT([]byte)
	atGround() bool
	altActive() bool
	altExit() bool
	renderActive() []byte
}

// outputSink forwards shell output to the front-end verbatim and feeds the same bytes to the one
// console model; the model is the only parse of the stream.
type outputSink struct {
	out  chan<- []byte   // driver → front-end Read (one raw run per send)
	stop <-chan struct{} // teardown doorbell (closed before `out`); unblocks a stalled send
	// host receives every emitted byte synchronously; nil before the session is wired.
	host sinkHost
	// title scans raw shell bytes for OSC 0/2; onTitle feeds the console title state.
	title   *titleScanner
	onTitle func(string)
	// pendingRender defers a model repaint until the parser is back at ground.
	pendingRender func() []byte
	// modes tracks application private modes and reasserts host transport modes after resets.
	modes *outputModeScanner

	verbose        bool         // Options.Verbose → wcp.out byte trace
	buf            []byte       // VT output accumulator (≤ flushThreshold)
	flushThreshold int          // = vtFlushThreshold; proactive flush cap.
	pool           *batchPool   // recycles sent batches once Read has copied them out
	stats          *outputStats // byte accounting; polled by tools/conosta
}

// vtFlushThreshold is the 64 KiB batched VT output buffer cap (corehost output_buffer.hpp::flush_threshold).
const vtFlushThreshold = 64 * 1024

// vtBatchSlack is headroom for one driver write or repaint beyond the flush threshold.
const vtBatchSlack = 16 * 1024

// vtBatchPoolDepth bounds recycled batches; extra in-flight slots fall back to the allocator.
const vtBatchPoolDepth = 4

func newOutputSink(out chan<- []byte, stop <-chan struct{}, verbose bool) *outputSink {
	pool := newBatchPool(vtFlushThreshold+vtBatchSlack, vtBatchPoolDepth)
	return &outputSink{out: out, stop: stop, verbose: verbose, flushThreshold: vtFlushThreshold, pool: pool, buf: pool.borrow(), stats: &outputStats{}, title: &titleScanner{}}
}

// batchPool recycles VT output batches between the io-loop producer and the front-end Read consumer; release is safe only after Read copied the bytes out.
type batchPool struct {
	size int
	free chan []byte
}

func newBatchPool(size, depth int) *batchPool {
	return &batchPool{size: size, free: make(chan []byte, depth)}
}

// borrow returns an empty batch with the pool's capacity, allocating only when no slot is free.
func (p *batchPool) borrow() []byte {
	select {
	case b := <-p.free:
		return b[:0]
	default:
		return make([]byte, 0, p.size)
	}
}

// release returns a batch to the pool; slices shrunk below the slot size are dropped to the GC.
func (p *batchPool) release(b []byte) {
	if cap(b) < p.size {
		return
	}
	select {
	case p.free <- b[:0]:
	default: // pool saturated — let this batch go
	}
}

// releaseBatch returns a drained frame from Read; the bytes must already be copied out.
func (s *outputSink) releaseBatch(b []byte) { s.pool.release(b) }

// preview16 returns a %q-escaped preview of up to the first 16 bytes for the wcp.out trace.
func preview16(b []byte) string {
	if len(b) > 16 {
		b = b[:16]
	}
	return fmt.Sprintf("%q", string(b))
}

// writeOut forwards b verbatim and feeds the model; a hidden page written through the API is
// repainted from the model when the shell leaves the alternate screen.
func (s *outputSink) writeOut(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	s.stats.shellBytes.Add(uint64(len(b)))
	if s.verbose && traceOutputBytes {
		slog.Info("wcp.out", "src", "writeOut", "n", len(b), "preview", preview16(b))
	}
	if t, ok := s.title.scan(b); ok && s.onTitle != nil {
		s.onTitle(t)
	}
	if s.host == nil {
		s.stats.preSpawn.Add(uint64(len(b)))
		s.buf = append(s.buf, b...)
		s.maybeFlush()
		return nil
	}
	wasAlt := s.host.altActive()
	wire := b
	if s.modes != nil {
		wire = s.modes.transform(b)
	}
	s.buf = append(s.buf, wire...)
	s.applyModel(wire)
	if wasAlt && !s.host.altActive() && s.host.altExit() {
		s.requestRender(s.host.renderActive)
	}
	s.flushRender()
	s.maybeFlush()
	return nil
}

// applyModel advances the console model with bytes that just reached the terminal.
func (s *outputSink) applyModel(b []byte) {
	if s.host != nil && len(b) > 0 {
		s.host.applyVT(b)
	}
}

// requestRender asks for a model repaint at the next ground parser boundary.
func (s *outputSink) requestRender(render func() []byte) {
	if render == nil {
		return
	}
	s.pendingRender = render
	s.flushRender()
}

// flushRender emits the deferred repaint once no escape sequence is carried across writes.
func (s *outputSink) flushRender() {
	if s.pendingRender == nil || (s.host != nil && !s.host.atGround()) {
		return
	}
	render := s.pendingRender
	s.pendingRender = nil
	seq := render()
	if len(seq) == 0 {
		return
	}
	s.buf = append(s.buf, seq...)
	s.applyModel(seq)
	if s.verbose && traceOutputBytes {
		slog.Info("wcp.out", "src", "render", "n", len(seq), "preview", preview16(seq))
	}
	s.maybeFlush()
}

// emitVT forwards a console-API→VT bridge sequence to the front-end, best-effort and teardown-safe.
//
//nolint:unused // referenced by build-tagged or assembly code
func (s *outputSink) emitVT(seq []byte) {
	if len(seq) == 0 {
		return
	}
	if s.verbose {
		slog.Info("wcp.out", "src", "emitVT", "n", len(seq), "preview", preview16(seq))
	}
	s.buf = append(s.buf, seq...)
	s.applyModel(seq)
	s.maybeFlush()
}

// emitConsumer queues bytes for the wire without feeding the model (presentation already applied).
//
//nolint:unused // referenced by build-tagged or assembly code
func (s *outputSink) emitConsumer(seq []byte) {
	if len(seq) == 0 {
		return
	}
	if s.verbose {
		slog.Info("wcp.out", "src", "emitConsumer", "n", len(seq), "preview", preview16(seq))
	}
	s.buf = append(s.buf, seq...)
	s.maybeFlush()
}

// maybeFlush sends the batch once it reaches the coalescing threshold.
func (s *outputSink) maybeFlush() {
	if len(s.buf) >= s.flushThreshold {
		s.flush()
	}
}

// flush sends the batched buf to the front-end; select-on-stop avoids deadlocking teardown, and after the send the chan owns the slice header.
func (s *outputSink) flush() {
	if len(s.buf) == 0 {
		return
	}
	select {
	case s.out <- s.buf:
		s.stats.emitted.Add(uint64(len(s.buf)))
		s.buf = s.pool.borrow()
	case <-s.stop:
		// teardown — abandon the batch; driver reaches readIO→DISCONNECT
		s.pool.release(s.buf)
		s.buf = nil
	}
}
