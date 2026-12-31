package conosta

import (
	"sync"

	"github.com/antgroup/hugescm/modules/conosta/inputbuf"
	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

// inputRecordSize is the Win64 INPUT_RECORD ABI size (EventType + 20-byte KEY_EVENT_RECORD).
const inputRecordSize = 20

// inputQueue is conhost's InputBuffer plus InputAvailableEvent wiring; the mutex keeps SetEvent/ResetEvent atomic across pump and driver.
type inputQueue struct {
	mu       sync.Mutex       // guards buf + raw bytes + the transition check + the event op
	buf      *inputbuf.Buffer // the FIFO (InputBuffer::_storage)
	parser   *vtinput.Parser  // vt input stream → typed events (pump-owned)
	signalFn func()           // SetEvents the manual-reset InputAvailableEvent; nil = no-op
	resetFn  func()           // ResetEvents the InputAvailableEvent on drain-to-empty; nil = no-op

	// sizeEvent is a pending WINDOW_BUFFER_SIZE_EVENT, latest-wins until a read drains it; not a key, so countKeys excludes it.
	sizeEvent *COORD
}

// newInputQueue builds the FIFO + parser + signal wiring; Windows callers pass the InputAvailableEvent funcs, tests pass nil.
func newInputQueue(signalFn, resetFn func()) *inputQueue {
	return &inputQueue{
		buf:      inputbuf.New(),
		parser:   vtinput.New(),
		signalFn: signalFn,
		resetFn:  resetFn,
	}
}

// count is GetNumberOfReadyEvents: the KeyEvent FIFO plus a pending size event.
func (q *inputQueue) count() int {
	q.mu.Lock()
	c := q.buf.Count()
	if q.sizeEvent != nil {
		c++
	}
	q.mu.Unlock()
	return c
}

// countKeys is the ready count cooked/raw-keytext readers use (key entries only; a pending size event must not wake the line editor).
func (q *inputQueue) countKeys() int {
	q.mu.Lock()
	c := q.buf.CountKeys()
	q.mu.Unlock()
	return c
}

// peekAll returns a copy of every queued event (no pending size event).
//
//nolint:unused // called from Windows-only code (driver.go)
func (q *inputQueue) peekAll() []vtinput.Event {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.buf.Peek(q.buf.Count())
}

// read drains up to n events; maybeReset drops the event iff the queue is left fully empty.
//
//nolint:unused // called from Windows-only code (driver.go, readconsole.go)
func (q *inputQueue) read(n int) []vtinput.Event {
	q.mu.Lock()
	defer q.mu.Unlock()
	events := q.buf.Read(n)
	q.maybeReset()
	return events
}

// readRecords packs up to n 20-byte INPUT_RECORDs; a pending size event is emitted first, then keys.
func (q *inputQueue) readRecords(n int) []byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]byte, 0, n*inputRecordSize)
	if q.sizeEvent != nil && n > 0 {
		rec := vtinput.WindowBufferSizeRecord(q.sizeEvent.X, q.sizeEvent.Y)
		out = append(out, rec[:]...)
		q.sizeEvent = nil
		n--
	}
	if n > 0 {
		out = append(out, q.buf.ReadRecords(n)...)
	}
	q.maybeReset()
	return out
}

// peekRecords packs up to n events without removing them (CONSOLE_READ_NOREMOVE); a pending size event is visible but not consumed.
func (q *inputQueue) peekRecords(n int) []byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]byte, 0, n*inputRecordSize)
	if q.sizeEvent != nil && n > 0 {
		rec := vtinput.WindowBufferSizeRecord(q.sizeEvent.X, q.sizeEvent.Y)
		out = append(out, rec[:]...)
		n--
	}
	if n > 0 {
		out = append(out, q.buf.PeekRecords(n)...)
	}
	return out
}

// flush drops all sources and clears the InputAvailableEvent (InputBuffer::Flush + ResetEvent).
func (q *inputQueue) flush() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.buf.Flush()
	q.sizeEvent = nil
	q.reset()
}

// flushAllButKeys drops focus/mouse/size records while keeping key events (SetActiveScreenBuffer).
//
//nolint:unused // referenced by build-tagged or assembly code
func (q *inputQueue) flushAllButKeys() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.buf.FlushAllButKeys()
	q.sizeEvent = nil
	q.maybeReset()
}

// controlZEOF reports a zero-byte EOF when a raw reply starts with 0x1a under ENABLE_PROCESSED_INPUT (IoSorter forces ProcessControlZ on RAW_READ).
func controlZEOF(buf []byte, processedInput bool) bool {
	return processedInput && len(buf) > 0 && buf[0] == 0x1a
}

// push appends typed events and SetEvents the InputAvailableEvent exactly on empty→nonempty, atomically under the mutex (InputBuffer::Write → _wakeupReadersImpl).
func (q *inputQueue) push(events []vtinput.Event) {
	if len(events) == 0 {
		return
	}
	q.mu.Lock()
	wasEmpty := q.buf.Count() == 0
	q.buf.Push(events...)
	if wasEmpty && q.buf.Count() > 0 {
		q.signal()
	}
	q.mu.Unlock()
}

// prepend inserts client-authored events at the head, order preserved (WriteConsoleInput without Append).
//
//nolint:unused // referenced by build-tagged or assembly code
func (q *inputQueue) prepend(events []vtinput.Event) {
	if len(events) == 0 {
		return
	}
	q.mu.Lock()
	wasEmpty := q.buf.Count() == 0
	q.buf.Prepend(events...)
	if wasEmpty && q.buf.Count() > 0 {
		q.signal()
	}
	q.mu.Unlock()
}

// pushWindowSize stores a latest-wins WINDOW_BUFFER_SIZE_EVENT and signals on empty→nonempty so a parked GetConsoleInput wakes.
func (q *inputQueue) pushWindowSize(c COORD) {
	q.mu.Lock()
	wasReady := q.buf.Count() > 0 || q.sizeEvent != nil
	q.sizeEvent = &COORD{X: c.X, Y: c.Y}
	if !wasReady {
		q.signal()
	}
	q.mu.Unlock()
}

// signal SetEvents the InputAvailableEvent; nil signalFn is a no-op. Caller holds q.mu.
func (q *inputQueue) signal() {
	if q.signalFn != nil {
		q.signalFn()
	}
}

// maybeReset ResetEvents only when all sources (events, size event) are empty so one drain cannot clobber another's wake. Caller holds q.mu.
func (q *inputQueue) maybeReset() {
	if q.buf.Count() == 0 && q.sizeEvent == nil {
		q.reset()
	}
}

// reset ResetEvents so the next empty read parks; nil resetFn is a no-op. Caller holds q.mu.
func (q *inputQueue) reset() {
	if q.resetFn != nil {
		q.resetFn()
	}
}
