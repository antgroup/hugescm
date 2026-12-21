//go:build windows

package conosta

import "testing"

// fakeComm scripts readIO outcomes for the reader handshake test.
type fakeComm struct {
	results []readResult
	prevs   []*cdIOComplete
	bufs    []*ioMsg
	next    int
}

func (c *fakeComm) readIO(prev *cdIOComplete, msg *ioMsg) (readResult, error) {
	c.prevs = append(c.prevs, prev)
	c.bufs = append(c.bufs, msg)
	res := c.results[c.next]
	c.next++
	return res, nil
}

func (c *fakeComm) completeIO(*cdIOComplete) error             { return nil }
func (c *fakeComm) readInput(*cdIOOperation) error             { return nil }
func (c *fakeComm) writeOutput(*cdIOOperation) error           { return nil }
func (c *fakeComm) setServerInfo(*cdIOServerInformation) error { return nil }

// TestIOReaderHandsOffOneReadAtATime: the reader runs one request at a time and echoes the exact buffer and piggy-backed completion it was given.
func TestIOReaderHandsOffOneReadAtATime(t *testing.T) {
	fc := &fakeComm{results: []readResult{readGotMessage, readRetry}}
	r := newIOReader(fc)
	first, second := new(ioMsg), new(ioMsg)

	if !r.issue(nil, first) {
		t.Fatal("first issue rejected")
	}
	out := <-r.out
	if out.result != readGotMessage || out.buf != first {
		t.Fatalf("first outcome = %v/%p, want gotMessage/%p", out.result, out.buf, first)
	}
	if !r.issue(&first.complete, second) {
		t.Fatal("second issue rejected")
	}
	out = <-r.out
	if out.result != readRetry || out.buf != second {
		t.Fatalf("second outcome = %v/%p, want retry/%p", out.result, out.buf, second)
	}
	if len(fc.prevs) != 2 || fc.prevs[1] != &first.complete {
		t.Fatalf("piggy-backed completions = %v, want the second request's", fc.prevs)
	}
	r.close()
}
