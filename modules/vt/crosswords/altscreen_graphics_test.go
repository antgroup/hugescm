package crosswords

// altscreen_graphics_test.go pins the per-screen graphics split: each screen owns its inline placements + kitty store/virtual registry/animations; entering ?1049 purges the incoming screen's stale ATLAS placements (sixel/iTerm2 die with the alt contents) while kitty state persists per screen; ?47 swaps WITHOUT a purge; RIS clears both screens; and the storeKittyImage convergence takes the parked screen's stamp into account (the texture-cache identity argument in storeKittyImage's doc).

import (
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
)

// seedAtlas seeds one fake atlas-range (sixel/iTerm2) placement directly into the ACTIVE store — the parser paths are exercised elsewhere; the matrix only needs an entry of the right ID class.
func seedAtlas(t *Crosswords) graphics.PlacedImage {
	p := graphics.PlacedImage{ID: graphics.NewGraphicID(graphics.AtlasImageKey(7)), AnchorRow: 1, AnchorCol: 2}
	t.graphics = append(t.graphics, p)
	return p
}

func atlasCount(placed []graphics.PlacedImage) int {
	n := 0
	for _, p := range placed {
		if isAtlasPlacement(p) {
			n++
		}
	}
	return n
}

// TestAltScreenGraphicsEnterPurgeMatrix toggles ?1049 with both classes of placement on both screens: the alt entry purges the incoming screen's stale atlas placements and NOTHING else (kitty placements + store + virtual registry persist per screen), and the main set returns untouched.
func TestAltScreenGraphicsEnterPurgeMatrix(t *testing.T) {
	term := newTerm(4, 20, 10)

	// Main screen: an atlas placement + a kitty a=t store + a virtual placement.
	mainAtlas := seedAtlas(term)
	seedKittyStoreAndPlacement(t, term, 11)

	// Alt session: place a kitty direct + virtual + atlas INSIDE alt.
	feed(term, "\x1b[?1049h")
	if len(term.graphics) != 0 {
		t.Fatalf("alt starts with %d placements, want 0 (each screen owns its set)", len(term.graphics))
	}
	altAtlas := seedAtlas(term)
	seedKittyStoreAndPlacement(t, term, 22)
	feed(term, "\x1b[2J\x1b[H") // ED 2 now clears the ACTIVE screen's set
	if n := len(term.graphics); n != 0 {
		t.Fatalf("ED 2 on alt left %d placements, want 0 (clear must actually clear, per screen)", n)
	}
	seedAtlas(term) // the stray that survives to re-entry (re-seeded after the wipe)

	// Swap back: the main set returns whole (atlas AND kitty).
	feed(term, "\x1b[?1049l")
	if n := atlasCount(term.graphics); n != 1 || term.graphics[0].ID != mainAtlas.ID {
		t.Fatalf("main atlas after swap-back = %v, want the parked placement", term.graphics)
	}
	if _, ok := term.kittyImages[11]; !ok {
		t.Fatal("main kitty store did not survive the alt session (per-screen kitty state)")
	}
	if _, ok := term.kittyVirtualPlacements[kittyVPKey{11, 1}]; !ok {
		t.Fatal("main virtual placement did not survive the alt session")
	}

	// Re-enter: the incoming alt set starts blank graphics-wise — the ATLAS stray from the previous session dies, the kitty state persists.
	feed(term, "\x1b[?1049h")
	if n := atlasCount(term.graphics); n != 0 {
		t.Fatalf("re-entry kept %d atlas placements, want 0 (alt starts blank; kitty persists separately)", n)
	}
	if _, ok := term.kittyImages[22]; !ok {
		t.Fatal("alt kitty store did not survive its own re-entry (kitty state persists per screen)")
	}
	if _, ok := term.kittyVirtualPlacements[kittyVPKey{22, 1}]; !ok {
		t.Fatal("alt virtual placement did not survive re-entry")
	}
	_ = altAtlas // named for narrative clarity
}

// seedKittyStoreAndPlacement stores image id under the ACTIVE screen's kitty store + registers p=1 virtual placement (a=t + a=p;U=1 shape, via the real dispatcher).
func seedKittyStoreAndPlacement(t *testing.T, term *Crosswords, id uint32) {
	t.Helper()
	ctrl, b64 := makeKittyRGBA(id, 2, 2)
	sendKittyAPC(term, ctrl+";"+b64)
	sendKittyAPC(term, "a=p,i="+u32(id)+",p=1,U=1")
	if _, ok := term.kittyImages[id]; !ok {
		t.Fatalf("seed: image %d not stored", id)
	}
	if _, ok := term.kittyVirtualPlacements[kittyVPKey{id, 1}]; !ok {
		t.Fatalf("seed: placement (%d,1) not registered", id)
	}
}

// TestAltScreenMode47KeepsAltGraphics pins the ?47 arm: swapAltCopyCursor swaps the sets WITHOUT the ?1049 purge (mode 47's whole contract is "the alt screen retains its contents" — only 1049 blanks on entry).
func TestAltScreenMode47KeepsAltGraphics(t *testing.T) {
	term := newTerm(4, 20, 10)

	feed(term, "\x1b[?47h")
	seedAtlas(term)
	altPlacements := len(term.graphics)

	// Cycle 47 out and back in: no purge on either leg.
	feed(term, "\x1b[?47l")
	if len(term.graphics) != 0 {
		t.Fatalf("main saw %d placements after 47-exit, want 0 (sets follow the screens)", len(term.graphics))
	}
	feed(term, "\x1b[?47h")
	if len(term.graphics) != altPlacements {
		t.Fatalf("re-entry via 47 dropped the set: %d placements, want %d (no purge on 47)", len(term.graphics), altPlacements)
	}
}

// TestAltScreenMode1047ClearsAltGraphicsOnExit pins the ?1047 exit wipe: the disable arm is a full-screen erase (ghostty eraseDisplay complete), so the outgoing set's placements die — kitty direct included (the ED 2 "clear must actually clear" rule, dropGraphicsRows) — and re-entry starts empty.
func TestAltScreenMode1047ClearsAltGraphicsOnExit(t *testing.T) {
	term := newTerm(4, 20, 10)

	feed(term, "\x1b[?1047h")
	seedAtlas(term)
	seedKittyStoreAndPlacement(t, term, 21)

	// Exit: the alt screen is erased on the way out while its set is still active — placements go with the erased text; the parked main set is empty.
	feed(term, "\x1b[?1047l")
	if len(term.graphics) != 0 {
		t.Fatalf("main saw %d placements after 1047-exit, want 0 (the exit erase is a full-screen wipe)", len(term.graphics))
	}

	// Re-entry: the wiped set is what the swap restores — it stays empty.
	feed(term, "\x1b[?1047h")
	if len(term.graphics) != 0 {
		t.Fatalf("re-entry via 1047 carried %d placements, want 0 (the prior session was wiped on exit)", len(term.graphics))
	}
}

// TestStoreKittyImageConvergesWithParkedScreen pins the inactive-store arm of the TransmitTime convergence: a store on one screen must advance strictly past the PARKED screen's stamp for the same id — or the (ID, Transmit) texture-cache key would collide across screens serving DIFFERENT pixels (the max over active + inactive + texture record).
func TestStoreKittyImageConvergesWithParkedScreen(t *testing.T) {
	term := newTerm(4, 20, 10)

	// Park a future-stamped store for id 5 on the main screen (the future stamp makes the max deterministic — clock skew cannot fake it).
	future := time.Now().Add(time.Hour)
	term.kittyImages = map[uint32]graphics.GraphicData{
		5: {Width: 1, Height: 1, TransmitTime: future},
	}

	// On alt (main parked), re-store id 5: the active store's stamp MUST come out strictly after the parked stamp — with the arm, and not equal to a naive time.Now().
	feed(term, "\x1b[?1049h")
	ctrl, b64 := makeKittyRGBA(5, 1, 1)
	sendKittyAPC(term, ctrl+";"+b64)
	stored, ok := term.kittyImages[5]
	if !ok {
		t.Fatal("store on alt did not land")
	}
	if !stored.TransmitTime.After(future) {
		t.Fatalf("stored TransmitTime=%v, want strictly after the parked screen's %v (inactive-screen convergence arm)", stored.TransmitTime, future)
	}
}

// TestRISClearsBothScreens pins ClearGraphicsStore's both-screens wipe: RIS is a hard reset — the parked screen's placements and kitty state die with the active one.
func TestRISClearsBothScreens(t *testing.T) {
	term := newTerm(4, 20, 10)
	seedAtlas(term)
	seedKittyStoreAndPlacement(t, term, 3)

	feed(term, "\x1b[?1049h")
	seedAtlas(term)
	seedKittyStoreAndPlacement(t, term, 4)

	feed(term, "\x1bc") // RIS
	if n := len(term.graphics); n != 0 {
		t.Fatalf("RIS left %d active-screen placements, want 0", n)
	}
	if term.kittyImages != nil || term.kittyVirtualPlacements != nil {
		t.Fatalf("RIS left active kitty state: %d images / %d placements", len(term.kittyImages), len(term.kittyVirtualPlacements))
	}
	if t2 := term.inactiveGraphicsScreen; len(t2.graphics) != 0 || t2.kittyImages != nil || t2.kittyVirtualPlacements != nil {
		t.Fatalf("RIS left the parked screen's graphics: %d placements / %d images / %d placements",
			len(t2.graphics), len(t2.kittyImages), len(t2.kittyVirtualPlacements))
	}
}
