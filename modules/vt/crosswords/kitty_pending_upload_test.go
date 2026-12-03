// kitty_pending_upload_test.go pins the upload queue's lifecycle: a queued entry is the image id's CURRENT store pixels — a re-store drops the superseded entry, a delete cancels it, RIS clears the queue, so no entry ever pins pixels the byte ledger no longer accounts.
package crosswords

import "testing"

// pendingFor counts the queued upload entries carrying imageID.
func pendingFor(term *Crosswords, imageID uint32) int {
	n := 0
	for _, p := range term.KittyPendingImages() {
		if p.imageID == imageID {
			n++
		}
	}
	return n
}

// TestKittyPendingQueueRecyclesReplacedPixels — the store-only a=t retransmit path: the old queued payload must die with the replace even before any re-place touches the queue.
func TestKittyPendingQueueRecyclesReplacedPixels(t *testing.T) {
	term := newTerm(4, 40, 0)
	ctrl, b64 := makeKittyRGBA(7, 2, 2)
	sendKittyAPC(term, ctrl+";"+b64)
	sendKittyAPC(term, "a=p,i=7,p=11,U=1")
	if n := pendingFor(term, 7); n != 1 {
		t.Fatalf("setup: pending entries for 7 = %d, want 1", n)
	}

	// Store-only retransmit (no placement): the queued entry still references the REPLACED 2x2 pixels.
	ctrl2, b642 := makeKittyRGBA(7, 3, 3)
	sendKittyAPC(term, ctrl2+";"+b642)
	if n := pendingFor(term, 7); n != 0 {
		t.Fatalf("after re-store, entries for 7 = %d, want 0 (the superseded payload must not be pinned)", n)
	}

	// The next placement re-queues exactly the NEW generation.
	sendKittyAPC(term, "a=p,i=7,p=11,U=1")
	pending := term.KittyPendingImages()
	if len(pending) != 1 || pending[0].data.Width != 3 || pending[0].data.Height != 3 {
		t.Fatalf("after re-place, queued pixels = %v, want only the 3x3 retransmit", pending)
	}
	if !pending[0].data.TransmitTime.Equal(term.kittyImages[7].TransmitTime) {
		t.Fatal("queued pixels are not the current store generation")
	}
}

// TestKittyPendingQueueClearedByDeleteAndRIS — a=d cancels the queued upload of the deleted id (other ids survive) and RIS empties the queue outright.
func TestKittyPendingQueueClearedByDeleteAndRIS(t *testing.T) {
	term := newTerm(4, 40, 0)
	storeAndPlace(t, term, 7, 11)
	storeAndPlace(t, term, 9, 12)
	if len(term.KittyPendingImages()) != 2 {
		t.Fatalf("setup: pending=%d, want 2", len(term.KittyPendingImages()))
	}

	sendKittyAPC(term, "a=d,i=7")
	if n := pendingFor(term, 7); n != 0 {
		t.Errorf("a=d,i=7 must cancel the queued upload of 7, got %d entries", n)
	}
	if n := pendingFor(term, 9); n != 1 {
		t.Errorf("a=d,i=7 must keep image 9's queued upload, got %d entries", n)
	}

	// RIS: the hard reset takes the queue with the store.
	term.resetState()
	if n := len(term.KittyPendingImages()); n != 0 {
		t.Errorf("RIS left %d queued uploads, want 0", n)
	}
	if len(term.kittyImages) != 0 {
		t.Errorf("setup: RIS left %d stored images", len(term.kittyImages))
	}
}

// TestKittyPendingQueueFollowsEvictionEntries — over-cap eviction routes through deleteKittyImages, so the evicted id's queued upload must go with its pixels.
func TestKittyPendingQueueFollowsEviction(t *testing.T) {
	term := newTerm(4, 40, 0)
	// Two 1K images are far under the cap; park a fake charge at the cap so the second store evicts the first.
	term.SetCellSize(10, 20, 800, 480, 1)
	storeAndPlace(t, term, 1, 1)
	term.gfxLedger.charge(kittyStoreKey(0xFFFFFFFF), kittyStoreCapBytes)
	storeAndPlace(t, term, 2, 2)
	if kittyStored(term, 1) {
		t.Fatal("setup: image 1 should have been evicted oldest-first")
	}
	if pendingFor(term, 1) != 0 {
		t.Fatal("evicted image 1 must lose its queued upload with its pixels")
	}
	if pendingFor(term, 2) != 1 {
		t.Fatal("image 2's queued upload must survive the eviction of image 1")
	}
}
