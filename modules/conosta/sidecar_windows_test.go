//go:build windows

package conosta

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/antgroup/hugescm/modules/conosta/condrv"
)

// TestSidecarRundownZeroesClosedHandles pins that the second handle sweep in Close cannot close the signal/reference twice.
func TestSidecarRundownZeroesClosedHandles(t *testing.T) {
	signal, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	reference, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &sidecarSession{
		console:     &condrv.PseudoConsole{Signal: signal, Reference: reference},
		conhostDone: make(chan struct{}),
		shellDone:   make(chan struct{}),
		rundownDone: make(chan struct{}),
	}
	close(s.conhostDone)
	s.startRundown(0)
	select {
	case <-s.rundownDone:
	case <-time.After(2 * time.Second):
		t.Fatal("rundown did not finish")
	}
	if s.console.Signal != 0 || s.console.Reference != 0 {
		t.Fatalf("closed handles kept: signal=%#x reference=%#x", s.console.Signal, s.console.Reference)
	}
	s.closeHandles() // must skip the already-closed handles
}
