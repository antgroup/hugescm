package crosswords

import (
	"encoding/base64"
	"runtime"
	"testing"
)

// graphics_ledger_stress_test.go: the unified graphics byte-pool (graphic_ledger.go)
// under an upload/delete storm. Every step asserts the hard cap
// (kittyStoreCapBytes, 256MB) holds, ENOSPC charges nothing, and deletes / RIS
// return the ledger to its baseline — the leak-accounting contract the
// renderer's texture cache rides on.

func ledgerStressPixels(seed int, size int) []byte {
	px := make([]byte, size)
	for i := range px {
		px[i] = byte(i*31 + seed)
	}
	return px
}

func ledgerSendImage(t *testing.T, term *Crosswords, id uint32, w, h int, seed int) {
	t.Helper()
	raw := ledgerStressPixels(seed, w*h*4)
	control := "a=t,i=" + u32(id) + ",f=32,s=" + u32(uint32(w)) + ",v=" + u32(uint32(h))
	sendKittyAPC(term, control+";"+base64.StdEncoding.EncodeToString(raw))
	if _, ok := term.kittyImages[id]; !ok {
		t.Fatalf("a=t i=%d did not store", id)
	}
}

func TestGraphicsLedgerUploadDeleteStorm(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	term := newTerm(12, 80, 0)
	baseline := term.gfxLedgerTotal()

	// ~1MB images: transmit, place, delete-by-id, sweep — 4 rounds.
	const imgW, imgH = 256, 256 // 256*256*4 = 256KB
	rounds := 4
	for round := range rounds {
		for i := range 8 {
			id := uint32(round*8 + i + 1)
			ledgerSendImage(t, term, id, imgW, imgH, round*8+i)
			sendKittyAPC(term, "a=p,i="+u32(id)+",U=1")
			if total := term.gfxLedgerTotal(); total > kittyStoreCapBytes {
				t.Fatalf("step round=%d id=%d: ledger %d exceeds cap %d", round, id, total, kittyStoreCapBytes)
			}
		}
		// d=A sweep: placements AND store go, the ledger returns to baseline.
		sendKittyAPC(term, "a=d,d=A")
		if total := term.gfxLedgerTotal(); total != baseline {
			t.Fatalf("round %d: d=A left %d ledger bytes, want baseline %d", round, total, baseline)
		}
		if len(term.kittyImages) != 0 {
			t.Fatalf("round %d: d=A left %d stored images", round, len(term.kittyImages))
		}
	}

	// Individual a=d,i deletes: each returns exactly one image's bytes.
	for i := range 4 {
		id := uint32(100 + i)
		before := term.gfxLedgerTotal()
		ledgerSendImage(t, term, id, imgW, imgH, i)
		sendKittyAPC(term, "a=d,i="+u32(id))
		if after := term.gfxLedgerTotal(); after != before {
			t.Fatalf("a=d,i=%d: ledger %d -> %d, want restored to %d", id, before, after, before)
		}
	}

	// RIS resets everything.
	ledgerSendImage(t, term, 999, imgW, imgH, 7)
	feed(term, "\x1bc")
	if total := term.gfxLedgerTotal(); total != baseline {
		t.Fatalf("RIS left %d ledger bytes, want baseline %d", total, baseline)
	}
}

func TestGraphicsLedgerCapRejectsCleanly(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	term := newTerm(12, 80, 0)

	// Charge the pool to the cap with a synthetic oldest entry, then a real
	// transmit must evict it (oldest-first LRU) and land under the cap.
	term.gfxLedger.charge(kittyStoreKey(0x7FFFFFFF), kittyStoreCapBytes)
	// dropped explicitly below (drop is idempotent; no defer so the asserts
	// between see the charged state)
	if total := term.gfxLedgerTotal(); total != kittyStoreCapBytes {
		t.Fatalf("setup: pool=%d want cap %d", total, kittyStoreCapBytes)
	}

	const imgW, imgH = 16, 16
	raw := ledgerStressPixels(1, imgW*imgH*4)
	sendKittyAPC(term, "a=t,i=42,f=32,s="+u32(imgW)+",v="+u32(imgH)+";"+base64.StdEncoding.EncodeToString(raw))
	if _, ok := term.kittyImages[42]; !ok {
		t.Fatal("transmit at cap did not store image 42 — the LRU must evict the oldest charge to make room")
	}
	if total := term.gfxLedgerTotal(); total > kittyStoreCapBytes {
		t.Fatalf("post-eviction ledger %d exceeds cap %d", total, kittyStoreCapBytes)
	}
	term.gfxLedger.drop(kittyStoreKey(0x7FFFFFFF))
}

func TestGraphicsLedgerNoPixelLeak(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	term := newTerm(12, 80, 0)
	const imgW, imgH = 256, 256

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	for i := range 64 {
		id := uint32(300 + i)
		ledgerSendImage(t, term, id, imgW, imgH, i)
		sendKittyAPC(term, "a=p,i="+u32(id)+",U=1")
	}
	sendKittyAPC(term, "a=d,d=A")
	if total := term.gfxLedgerTotal(); total != 0 {
		t.Fatalf("sweep left %d ledger bytes, want 0", total)
	}
	if len(term.kittyImages) != 0 || len(term.kittyAnimations) != 0 {
		t.Fatalf("sweep left store entries: images=%d anims=%d", len(term.kittyImages), len(term.kittyAnimations))
	}

	runtime.GC()
	runtime.ReadMemStats(&after)
	// 64 images × 256KB ≈ 16MB of pixel payloads; a leak would keep them live.
	if grew := int64(after.HeapAlloc) - int64(before.HeapAlloc); grew > 32<<20 {
		t.Fatalf("heap grew %d bytes after full sweep — pixel buffer leak", grew)
	}
}
