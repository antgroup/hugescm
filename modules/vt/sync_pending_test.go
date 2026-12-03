package vt

import (
	"testing"
	"time"
)

// sync_pending_test.go — the host scheduler's polling seam ([Surface.SyncPending] + [Surface.FlushSync]): what the App's ?2026 watcher reads and calls. The deadline arithmetic itself lives in crosswords.

func TestSyncPending_ReflectsArmedWindow(t *testing.T) {
	s, _ := newReadbackSurface(t) // 80x24, no PTY needed

	if _, pending := s.SyncPending(); pending {
		t.Fatal("SyncPending armed without a BSU")
	}

	s.Inject([]byte("\x1b[?2026h")) // BSU then silence.
	deadline, pending := s.SyncPending()
	if !pending {
		t.Fatal("BSU did not arm SyncPending")
	}
	if deadline.Before(time.Now()) {
		t.Fatalf("armed deadline %v already in the past", deadline)
	}

	// The ingest EOF path is unchanged: FlushSync clears an armed window.
	s.FlushSync()
	if _, pending := s.SyncPending(); pending {
		t.Fatal("FlushSync left the window armed")
	}
}

func TestSyncPending_ExpiryStillLands(t *testing.T) {
	// The host seam aside, the VT layer keeps its own lazy expiry: bytes after the deadline flush the buffered frame (the fallback for hosts without a scheduler).
	s, _ := newReadbackSurface(t)
	s.Inject([]byte("\x1b[?2026h"))
	deadline, pending := s.SyncPending()
	// The 150 ms default: don't sit and wait here (the app-side watcher test covers end-to-end timing); just assert the deadline is in the future.
	if !pending || !deadline.After(time.Now().Add(50*time.Millisecond)) {
		t.Fatalf("armed deadline = %v (pending=%v), want ~150ms out", deadline, pending)
	}
}
