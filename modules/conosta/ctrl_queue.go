package conosta

import (
	"sync"
)

// ctrlQueue serializes console-control delivery off the io-loop; requests are never dropped and one worker preserves cross-process order.
type ctrlQueue struct {
	mu      sync.Mutex
	pending []ctrlRequest
	wake    chan struct{} // capacity 1: at most one outstanding wake
	stop    chan struct{}
	done    chan struct{}
	send    func(pid, event uint32)
}

// ctrlRequest is one delivery.
type ctrlRequest struct {
	pid   uint32
	event uint32
}

func newCtrlQueue(send func(pid, event uint32)) *ctrlQueue {
	q := &ctrlQueue{
		wake: make(chan struct{}, 1),
		stop: make(chan struct{}),
		done: make(chan struct{}),
		send: send,
	}
	go q.run()
	return q
}

// enqueue appends one delivery; it never blocks on the worker.
func (q *ctrlQueue) enqueue(req ctrlRequest) {
	q.mu.Lock()
	q.pending = append(q.pending, req)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// deliverAll fans one event out to every pid without waiting.
func (q *ctrlQueue) deliverAll(pids []uint32, event uint32) {
	for _, pid := range pids {
		if pid != 0 {
			q.enqueue(ctrlRequest{pid: pid, event: event})
		}
	}
}

// shutdown asks the worker to exit once the queue drains without waiting, since a control call can block for seconds.
func (q *ctrlQueue) shutdown() {
	select {
	case <-q.stop:
		return
	default:
	}
	close(q.stop)
}

func (q *ctrlQueue) run() {
	defer close(q.done)
	for {
		q.mu.Lock()
		if len(q.pending) == 0 {
			q.mu.Unlock()
			select {
			case <-q.wake:
				continue
			case <-q.stop:
				return
			}
		}
		req := q.pending[0]
		q.pending = q.pending[1:]
		q.mu.Unlock()
		q.send(req.pid, req.event)
	}
}
