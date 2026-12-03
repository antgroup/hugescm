// kitty_delete_test.go pins the a=d delete policies (the official spec's "Deleting images" table — crosswords' former gap: `d=A` (kitten icat --clear) and `I=N`-keyed deletes were silent no-ops) + the transmit-store byte budget's oldest-first eviction. Driven through the real APC path (ApcEnd → deleteKittyImagesPolicy) so the parsed d=/i=/I=/p= fields ride the actual dispatcher.
package crosswords

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
)

// storeAndPlace runs the snacks.image transmit+virtual-place handshake: a=t stores the pixels, a=p;U=1 registers the (image, placement) entry.
func storeAndPlace(t *testing.T, term *Crosswords, id, placement uint32) {
	t.Helper()
	ctrl, b64 := makeKittyRGBA(id, 2, 2)
	sendKittyAPC(term, ctrl+";"+b64)
	sendKittyAPC(term, "a=p,i="+u32(id)+",p="+u32(placement)+",U=1")
}

func kittyStored(term *Crosswords, id uint32) bool {
	_, ok := term.kittyImages[id]
	return ok
}

// A bare a=d (and d=a) drops every kitty PLACEMENT but keeps the pixel store: kitty's lowercase contract — the app can re-place without retransmitting.
func TestKittyDeleteBareKeepsStore(t *testing.T) {
	term := newTerm(4, 40, 0)
	storeAndPlace(t, term, 7, 11)
	if !kittyStored(term, 7) {
		t.Fatal("setup: a=t did not store image 7")
	}
	if len(term.kittyVirtualPlacements) == 0 {
		t.Fatal("setup: a=p;U=1 did not register a virtual placement")
	}
	sendKittyAPC(term, "a=d")
	if len(term.kittyVirtualPlacements) != 0 {
		t.Fatal("bare a=d must drop every virtual placement")
	}
	if !kittyStored(term, 7) {
		t.Fatal("bare a=d must KEEP the pixel store (kitty lowercase contract)")
	}
}

// d=A (`kitten icat --clear`) takes the store down with the placements — the former silent no-op that left icat's images live until RIS.
func TestKittyDeleteAClearsAll(t *testing.T) {
	term := newTerm(4, 40, 0)
	storeAndPlace(t, term, 7, 11)
	sendKittyAPC(term, "a=d,d=A")
	if len(term.kittyVirtualPlacements) != 0 {
		t.Fatal("d=A must drop every virtual placement")
	}
	if kittyStored(term, 7) {
		t.Fatal("d=A must free the pixel store")
	}
	if term.gfxLedgerTotal() != 0 {
		t.Fatalf("d=A leftover ledger bytes = %d, want 0", term.gfxLedgerTotal())
	}
}

// d=i deletes the whole image (place + store + upload records); narrowing with p= takes exactly that one virtual placement and nothing else.
func TestKittyDeleteByIDAndPlacement(t *testing.T) {
	term := newTerm(4, 40, 0)
	storeAndPlace(t, term, 7, 11)
	storeAndPlace(t, term, 7, 12)
	sendKittyAPC(term, "a=d,d=i,i=7,p=11")
	if len(term.kittyVirtualPlacements) != 1 {
		t.Fatalf("placement-scoped delete left %d placements, want 1 (only p=11 goes)", len(term.kittyVirtualPlacements))
	}
	if !kittyStored(term, 7) {
		t.Fatal("placement-scoped delete must keep the image data")
	}
	sendKittyAPC(term, "a=d,d=i,i=7")
	if kittyStored(term, 7) {
		t.Fatal("d=i must free the image")
	}
	if len(term.kittyVirtualPlacements) != 0 {
		t.Fatal("d=i must sweep every placement of the image")
	}
}

// d=n deletes the NEWEST image stored under the number (newest-wins bucket, like kitty's own number map).
func TestKittyDeleteByNumber(t *testing.T) {
	term := newTerm(4, 40, 0)
	// Numbered transmits use I= with an implicit id (i= and I= are mutually exclusive per spec, so no i= rides along — the parser assigns one).
	transmitNumbered := func(number byte) {
		pix := make([]byte, 2*2*4)
		for i := 0; i < len(pix); i += 4 {
			pix[i+3] = 0xFF
		}
		sendKittyAPC(term, "a=t,I="+u32(uint32(number))+",f=32,s=2,v=2;"+
			base64.StdEncoding.EncodeToString(pix))
	}
	transmitNumbered(3)
	transmitNumbered(3) // a newer mate re-using the same number
	if id, ok := term.kittyImageNumberNewest(3); !ok || id == 0 {
		t.Fatalf("setup: number bucket = (%d,%v), want newest mate stored", id, ok)
	}
	newest, _ := term.kittyImageNumberNewest(3)
	sendKittyAPC(term, "a=d,d=n,I=3")
	if kittyStored(term, newest) {
		t.Fatal("d=n must free the newest number-mate")
	}
	// The freed mate's mapping must not forward future deletes at a dead id.
	if _, ok := term.kittyImageNumberNewest(3); ok {
		t.Fatal("d=n must retire the number bucket it consumed")
	}
}

// The transmit pool evicts OLDEST-charged entries while over budget; the entry that just landed is exempt so a fresh store is never evicted in favor of elders.
func TestKittyStoreCapEvictsOldest(t *testing.T) {
	term := newTerm(4, 40, 0)
	term.ensureKittyStores()
	base := time.Unix(0, 0)
	for _, id := range []uint32{1, 2, 3} {
		term.kittyImages[id] = graphics.GraphicData{
			ID:    graphics.NewGraphicID(graphics.KittyImageKey(id)),
			Width: 1, Height: 1,
			ColorType:    graphics.ColorTypeRGBA,
			Pixels:       []byte{byte(id), 0, 0, 255},
			TransmitTime: base.Add(time.Duration(id) * time.Minute), // id 1 oldest
		}
		term.gfxLedger.charge(kittyStoreKey(id), 4)
	}
	term.gfxLedger.charge(kittyStoreKey(3), kittyStoreCapBytes) // over by the two 4-byte bystanders
	term.evictKittyStoreTo(3, kittyStoreCapBytes)
	if kittyStored(term, 1) {
		t.Fatal("the oldest store entry must be evicted first")
	}
	if kittyStored(term, 2) {
		t.Fatal("the second-oldest store entry must be evicted too while over cap")
	}
	if !kittyStored(term, 3) {
		t.Fatal("the just-landed keepID must survive eviction")
	}
}
