//go:build windows

package conosta

// chanTransport replaces the three ConPTY pipes (output/input/signal) with Go channels; stop is the teardown doorbell that keeps a close from panicking senders.
type chanTransport struct {
	output  chan []byte      // driver → Read
	input   chan []byte      // Write → pump
	signals chan signalEvent // Resize/Clear → io-loop
	stop    chan struct{}    // closed first at teardown (unblocks senders)
}

func newChanTransport() *chanTransport {
	// Caps: output absorbs bursts (128), input is keystrokes/paste (64), signals are rare (8).
	return &chanTransport{
		output:  make(chan []byte, 128),
		input:   make(chan []byte, 64),
		signals: make(chan signalEvent, 8),
		stop:    make(chan struct{}),
	}
}

// signalKind mirrors the PtySignal wire ids (conpty.h:46-49).
type signalKind uint8

const (
	signalShowHide signalKind = 1
	signalClear    signalKind = 2
	signalReparent signalKind = 3
	signalResize   signalKind = 8
)

// signalEvent replaces the signal pipe's [id:2][payload:N] packet; one struct keeps it allocation-free.
type signalEvent struct {
	kind       signalKind
	cols, rows uint16 // signalResize
	keepCursor bool   // signalClear
}

// sendSignal delivers a signalEvent, no-op once teardown has rung stop.
func (t *chanTransport) sendSignal(ev signalEvent) {
	select {
	case t.signals <- ev:
	case <-t.stop:
	}
}
