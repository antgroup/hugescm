package conosta

import (
	"testing"
	"time"
)

// TestCtrlQueueDeliversInOrder: one worker keeps the enqueue order across pids.
func TestCtrlQueueDeliversInOrder(t *testing.T) {
	type hit struct{ pid, event uint32 }
	hits := make(chan hit, 3)
	q := newCtrlQueue(func(pid, event uint32) { hits <- hit{pid, event} })
	q.deliverAll([]uint32{3, 1, 2}, ctrlCEvent)
	want := []hit{{3, ctrlCEvent}, {1, ctrlCEvent}, {2, ctrlCEvent}}
	for i := range want {
		select {
		case got := <-hits:
			if got != want[i] {
				t.Fatalf("delivery %d = %v, want %v", i, got, want[i])
			}
		case <-time.After(time.Second):
			t.Fatalf("delivery %d never landed", i)
		}
	}
	q.shutdown()
	<-q.done
}

// TestCtrlQueueEnqueueNeverBlocks: a stuck console-control call must not stall the io-loop.
func TestCtrlQueueEnqueueNeverBlocks(t *testing.T) {
	block := make(chan struct{})
	sent := make(chan uint32, 100)
	q := newCtrlQueue(func(pid, _ uint32) { <-block; sent <- pid })
	done := make(chan struct{})
	go func() {
		for i := range 100 {
			q.enqueue(ctrlRequest{pid: uint32(i), event: ctrlCEvent})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("enqueue blocked on a busy worker")
	}
	close(block)
	for i := range 100 {
		select {
		case got := <-sent:
			if got != uint32(i) {
				t.Fatalf("delivery %d = pid %d, out of order", i, got)
			}
		case <-time.After(time.Second):
			t.Fatalf("only %d of 100 deliveries landed", i)
		}
	}
	q.shutdown()
	<-q.done
}
