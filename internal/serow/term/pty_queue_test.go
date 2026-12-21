package term

// pty_queue_test.go pins the write queue's ownership of the bytes it
// hands the writer goroutine: the vt key encoders assemble replies in
// caller-frame scratch, so the queue must copy before retaining.

import "testing"

func TestPtyWriteQueuesOwnCopy(t *testing.T) {
	tv := &View{writeCh: make(chan []byte, 1), done: make(chan struct{})}
	scratch := []byte("hello")
	tv.ptyWrite(scratch)
	copy(scratch, "XXXXX") // the encoder reuses its frame after the call
	select {
	case got := <-tv.writeCh:
		if string(got) != "hello" {
			t.Fatalf("ptyWrite queued caller scratch: got %q, want %q", got, "hello")
		}
	default:
		t.Fatal("ptyWrite queued nothing")
	}
}
