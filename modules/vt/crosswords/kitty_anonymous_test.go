package crosswords

// kitty_anonymous_test.go pins ghostty's anonymous-image lifecycle: an image sent without
// i=/I= is never stored unplaced and dies with its last placement; ED 2/ED 3 free unplaced images.

import (
	"encoding/base64"
	"testing"
)

func kittyOneB64() string {
	return base64.StdEncoding.EncodeToString([]byte{9, 8, 7, 255})
}

func kittyStoredIDs(term *Crosswords) []uint32 {
	ids := make([]uint32, 0, len(term.kittyImages))
	for id := range term.kittyImages {
		ids = append(ids, id)
	}
	return ids
}

func TestKittyAnonymousNeverPlacedNotStored(t *testing.T) {
	term := newTerm(4, 8, 0)
	// a=t with neither i= nor I=: anonymous and unplaced, so nothing can ever show it.
	sendKittyAPC(term, "a=t,f=32,s=1,v=1;"+kittyOneB64())
	if len(term.kittyImages) != 0 || len(term.graphics) != 0 {
		t.Fatalf("anonymous a=t stored %d images / %d placements, want none", len(term.kittyImages), len(term.graphics))
	}
	// I= counts as an addressing key, so numbered store-only images stay.
	sendKittyAPC(term, "a=t,I=5,f=32,s=1,v=1;"+kittyOneB64())
	if len(term.kittyImages) != 1 {
		t.Fatalf("numbered a=t stored %d images, want 1", len(term.kittyImages))
	}
}

func TestKittyAnonymousFreedWithLastPlacement(t *testing.T) {
	// Direct a=p with payload and no id: stored anonymous + placed at the cursor.
	term := newTerm(4, 8, 0)
	sendKittyAPC(term, "a=p,f=32,s=1,v=1;"+kittyOneB64())
	if len(term.kittyImages) != 1 || len(term.graphics) != 1 {
		t.Fatalf("setup: images=%d placements=%d, want 1/1", len(term.kittyImages), len(term.graphics))
	}
	sendKittyAPC(term, "a=d")
	if len(term.kittyImages) != 0 || len(term.graphics) != 0 || term.gfxLedgerTotal() != 0 {
		t.Fatalf("bare a=d left images=%d placements=%d ledger=%d, want 0/0/0",
			len(term.kittyImages), len(term.graphics), term.gfxLedgerTotal())
	}

	// Virtual U=1 with no id: the virtual placement is the only holder.
	term = newTerm(4, 8, 0)
	sendKittyAPC(term, "a=T,f=32,s=1,v=1,U=1,p=2;"+kittyOneB64())
	if len(term.kittyImages) != 1 || len(term.kittyVirtualPlacements) != 1 {
		t.Fatalf("setup: images=%d virtual=%d, want 1/1", len(term.kittyImages), len(term.kittyVirtualPlacements))
	}
	id := kittyStoredIDs(term)[0]
	sendKittyAPC(term, "a=d,d=i,i="+u32(id)+",p=2")
	if len(term.kittyImages) != 0 || len(term.kittyVirtualPlacements) != 0 {
		t.Fatalf("placement-scoped delete left images=%d virtual=%d, want 0/0",
			len(term.kittyImages), len(term.kittyVirtualPlacements))
	}
}

func TestKittyExplicitImageKeptWithoutPlacement(t *testing.T) {
	term := newTerm(4, 8, 0)
	ctrl, b64 := makeKittyRGBA(7, 1, 1)
	sendKittyAPC(term, ctrl+";"+b64)
	sendKittyAPC(term, "a=p,i=7,C=1;")
	if len(term.kittyImages) != 1 || len(term.graphics) != 1 {
		t.Fatalf("setup: images=%d placements=%d, want 1/1", len(term.kittyImages), len(term.graphics))
	}
	sendKittyAPC(term, "a=d")
	if len(term.graphics) != 0 {
		t.Fatal("a=d left the explicit placement")
	}
	if len(term.kittyImages) != 1 {
		t.Fatal("a=d freed an explicit-id image; it stays placeable")
	}
}

func TestKittyTerminalClearsFreeUnplacedImages(t *testing.T) {
	for _, clearSeq := range []string{"\x1b[2J", "\x1b[3J"} {
		term := newTerm(4, 8, 4)
		ctrl, b64 := makeKittyRGBA(9, 1, 1)
		sendKittyAPC(term, ctrl+";"+b64) // store-only, no placement
		if len(term.kittyImages) != 1 {
			t.Fatal("setup: a=t did not store image 9")
		}
		feed(term, clearSeq)
		if len(term.kittyImages) != 0 {
			t.Fatalf("%q left %d unplaced images, want 0", clearSeq, len(term.kittyImages))
		}

		// A virtual placement keeps its image alive across the same clear.
		term = newTerm(4, 8, 4)
		sendKittyAPC(term, ctrl+";"+b64)
		sendKittyAPC(term, "a=p,i=9,p=1,U=1")
		feed(term, clearSeq)
		if len(term.kittyImages) != 1 {
			t.Fatalf("%q freed a virtually placed image", clearSeq)
		}
	}
}

func TestStateBinaryPreservesAnonymousKitty(t *testing.T) {
	term := newTerm(4, 8, 0)
	sendKittyAPC(term, "a=p,f=32,s=1,v=1;"+kittyOneB64())
	ctrl, b64 := makeKittyRGBA(9, 1, 1)
	sendKittyAPC(term, ctrl+";"+b64)
	if len(term.kittyImages) != 2 || len(term.kittyImplicit) != 1 {
		t.Fatalf("setup: images=%d implicit=%d, want 2/1", len(term.kittyImages), len(term.kittyImplicit))
	}
	anon := kittyStoredIDs(term)[0]
	for _, id := range kittyStoredIDs(term) {
		if _, ok := term.kittyImplicit[id]; ok {
			anon = id
		}
	}

	blob, ok := term.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused anonymous graphics")
	}
	if len(blob) < 5 || blob[4] != BinaryStateVersion {
		t.Fatalf("snapshot header version = %d, want %d", blob[4], BinaryStateVersion)
	}
	dst := newTerm(4, 8, 0)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	if len(dst.kittyImages) != 2 || len(dst.kittyImplicit) != 1 {
		t.Fatalf("restored images=%d implicit=%d, want 2/1", len(dst.kittyImages), len(dst.kittyImplicit))
	}
	if _, ok := dst.kittyImplicit[anon]; !ok {
		t.Fatalf("restored implicit set missing anonymous id %d", anon)
	}
	// Reaping after restore frees only the anonymous image.
	sendKittyAPC(dst, "a=d")
	if _, ok := dst.kittyImages[anon]; ok {
		t.Fatal("restored anonymous image survived its last placement removal")
	}
	if !kittyStored(dst, 9) {
		t.Fatal("restored explicit image was freed")
	}

}
