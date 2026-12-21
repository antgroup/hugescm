//go:build windows

package conosta

// reader_windows.go moves the blocking ConDrv READ_IO to its own goroutine; exactly one read is outstanding and none during dispatch.

// readRequest is one read to issue: the piggy-backed completion (nil for none) and the buffer the kernel fills.
type readRequest struct {
	prev *cdIOComplete
	buf  *ioMsg
}

// readOutcome is the reader's report for one completed readRequest.
type readOutcome struct {
	result readResult
	buf    *ioMsg
	err    error
}

// ioReader serializes the blocking readIO calls on its own goroutine.
type ioReader struct {
	comm deviceComm
	reqs chan readRequest // dispatcher → reader (unbuffered: one at a time)
	out  chan readOutcome // reader → dispatcher (buffered: a result can wait)
	stop chan struct{}
	done chan struct{}
}

func newIOReader(comm deviceComm) *ioReader {
	r := &ioReader{
		comm: comm,
		reqs: make(chan readRequest),
		out:  make(chan readOutcome, 1),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	go r.run()
	return r
}

func (r *ioReader) run() {
	defer close(r.done)
	for {
		var req readRequest
		select {
		case req = <-r.reqs:
		case <-r.stop:
			return
		}
		result, err := r.comm.readIO(req.prev, req.buf)
		select {
		case r.out <- readOutcome{result: result, buf: req.buf, err: err}:
		case <-r.stop:
			return
		}
	}
}

// issue hands one read to an idle reader and reports whether it was accepted.
func (r *ioReader) issue(prev *cdIOComplete, buf *ioMsg) bool {
	select {
	case r.reqs <- readRequest{prev: prev, buf: buf}:
		return true
	case <-r.stop:
		return false
	}
}

// close stops the reader and waits; a read blocked in the kernel returns when teardown closes the object.
func (r *ioReader) close() {
	select {
	case <-r.stop:
	default:
		close(r.stop)
	}
	<-r.done
}
