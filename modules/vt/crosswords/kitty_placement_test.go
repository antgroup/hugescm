package crosswords

// kitty_placement_test.go pins virtual placements, upload gate, deletes.

import (
	"encoding/base64"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

// A placement flood stays bounded and every registered placement is ledgered.
func TestKittyVirtualPlacementsBoundedAndLedgered(t *testing.T) {
	term := New(4, 40, 0, CursorShapeBlock)
	for i := 1; i <= kittyVirtualPlacementMaxEntries+80; i++ {
		sendKittyAPC(term, "a=p,U=1,i=1,p="+u32(uint32(i)))
	}
	if got := len(term.kittyVirtualPlacements); got > kittyVirtualPlacementMaxEntries {
		t.Fatalf("virtual placements=%d want <= %d", got, kittyVirtualPlacementMaxEntries)
	}
	if got, want := term.gfxLedgerTotal(), len(term.kittyVirtualPlacements)*kittyVirtualPlacementBytes; got != want {
		t.Fatalf("ledger=%d want %d (placements=%d)", got, want, len(term.kittyVirtualPlacements))
	}
}

// sendKittyAPC drives one APC sequence via Apc* calls, prepends 'G'.
func sendKittyAPC(t *Crosswords, rest string) {
	t.ApcStart()
	t.ApcPutSlice([]byte("G" + rest))
	t.ApcEnd()
}

// makeKittyRGBA builds control prefix + base64 payload for a=t RGBA.
func makeKittyRGBA(id uint32, w, h int) (control, b64 string) {
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i] = byte(id)
		pix[i+1] = 0
		pix[i+2] = 0
		pix[i+3] = 0xFF
	}
	control = "a=t,i=" + u32(id) + ",f=32,s=" + u32(uint32(w)) + ",v=" + u32(uint32(h))
	return control, base64.StdEncoding.EncodeToString(pix)
}

// u32 stringifies a uint32 in decimal (no strconv, import-light).
func u32(v uint32) string {
	if v == 0 {
		return "0"
	}
	var buf [10]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// TestResolveVirtualPlacementPureLogic pins exact + id-0 lowest-id.
func TestResolveVirtualPlacementPureLogic(t *testing.T) {
	mk := func(imageID, placementID uint32) kittyVirtualPlacement {
		return kittyVirtualPlacement{imageID: imageID, placementID: placementID}
	}
	// snacks.image: p=11 registered; Neovim cells decode to id 0.
	m := map[kittyVPKey]kittyVirtualPlacement{
		{7, 11}: mk(7, 11),
		{8, 3}:  mk(8, 3),
	}
	got, ok := resolveVirtualPlacement(m, 7, 0)
	if !ok || got.placementID != 11 {
		t.Errorf("resolve(7,0)={placementID:%d, ok:%v}, want placement_id=11", got.placementID, ok)
	}
	if _, ok := resolveVirtualPlacement(m, 9, 0); ok {
		t.Error("resolve(9,0) should miss (image has no placements)")
	}

	// id 0 prefers the lowest id; an explicit p=0 wins over higher.
	m = map[kittyVPKey]kittyVirtualPlacement{
		{7, 11}: mk(7, 11),
		{7, 0}:  mk(7, 0),
		{7, 5}:  mk(7, 5),
	}
	if got, _ := resolveVirtualPlacement(m, 7, 0); got.placementID != 0 {
		t.Errorf("resolve(7,0) with explicit p=0 = %d, want 0 (explicit p=0 wins)", got.placementID)
	}
	delete(m, kittyVPKey{7, 0})
	if got, _ := resolveVirtualPlacement(m, 7, 0); got.placementID != 5 {
		t.Errorf("resolve(7,0) lowest-id fallback = %d, want 5", got.placementID)
	}

	// non-zero must match exactly.
	m = map[kittyVPKey]kittyVirtualPlacement{
		{7, 11}: mk(7, 11),
		{7, 0}:  mk(7, 0),
	}
	if got, _ := resolveVirtualPlacement(m, 7, 11); got.placementID != 11 {
		t.Errorf("resolve(7,11) = %d, want 11 (exact match)", got.placementID)
	}
	if _, ok := resolveVirtualPlacement(m, 7, 12); ok {
		t.Error("resolve(7,12) should miss (non-zero resolves exact only)")
	}
}

// TestKittyATransmitThenAPVirtualQueuesPixelsAndResolvesPlaceholder pins
// a=t store + a=p;U=1 virtual gating.
func TestKittyATransmitThenAPVirtualQueuesPixelsAndResolvesPlaceholder(t *testing.T) {
	term := newTerm(4, 40, 0)

	// 1) a=t,i=7,s=2,v=2: store pixels WITHOUT placing + WITHOUT upload.
	ctrl, b64 := makeKittyRGBA(7, 2, 2)
	sendKittyAPC(term, ctrl+";"+b64)
	if _, ok := term.kittyImages[7]; !ok {
		t.Fatal("a=t did not store the image (storeKittyImage not called)")
	}
	if term.IsKittyUploaded(7) {
		t.Fatal("a=t alone must NOT upload — the GPU upload is deferred to the placement")
	}
	if pending := term.KittyPendingImages(); len(pending) != 0 {
		t.Fatalf("after a=t, pending uploads = %d, want 0 (no placement exists)", len(pending))
	}
	// The a=t path must NOT inline-place at the cursor either.
	for _, p := range term.graphics {
		if p.ID == graphics.NewGraphicID(graphics.KittyImageKey(7)) {
			t.Fatal("a=t must NOT inline-place at the cursor (store-only)")
		}
	}

	// 2) a=p,i=7,p=11,U=1: register (7,11), queue stored pixels first.
	sendKittyAPC(term, "a=p,i=7,p=11,U=1")
	if !term.IsKittyUploaded(7) {
		t.Error("after a=p;U=1 the image should be marked uploaded (Bug B fix)")
	}
	pending := term.KittyPendingImages()
	if len(pending) != 1 {
		t.Fatalf("pending=%d, want 1 (first virtual placement uploads — Bug B)", len(pending))
	}
	if pending[0].imageID != 7 {
		t.Errorf("pending[0].imageID = %d, want 7", pending[0].imageID)
	}
	// Bug A fix: the explicit id matches exactly.
	if vp, ok := term.ResolveKittyVirtualPlacement(7, 11); !ok || vp.placementID != 11 {
		t.Errorf("ResolveKittyVirtualPlacement(7,11) = {placementID:%d, ok:%v}, want 11", vp.placementID, ok)
	}
	// Bug A fix: snacks.image case - id 0 falls back to the only p=11.
	got, ok := term.ResolveKittyVirtualPlacement(7, 0)
	if !ok || got.placementID != 11 {
		t.Errorf("ResolveKittyVirtualPlacement(7,0) = {placementID:%d, ok:%v}, want 11 (Bug A: id-0 fallback)", got.placementID, ok)
	}
	// Non-zero miss (exact-match required).
	if _, ok := term.ResolveKittyVirtualPlacement(7, 99); ok {
		t.Error("ResolveKittyVirtualPlacement(7,99) should miss (non-zero must match exactly)")
	}
	// Cross-image miss.
	if _, ok := term.ResolveKittyVirtualPlacement(1234, 0); ok {
		t.Error("ResolveKittyVirtualPlacement(1234,0) should miss (image has no placements)")
	}

	// 3) Re-place (relayout): texture current; must not resend.
	sendKittyAPC(term, "a=p,i=7,p=11,U=1")
	if pending := term.KittyPendingImages(); len(pending) != 1 {
		t.Fatalf("after re-place, pending=%d, want 1 (re-placing does not resend — Bug B)", len(pending))
	}

	// 4) A second virtual placement (p=5) does not resend either.
	sendKittyAPC(term, "a=p,i=7,p=5,U=1")
	if pending := term.KittyPendingImages(); len(pending) != 1 {
		t.Fatalf("after a second placement, pending=%d, want 1 (texture still current)", len(pending))
	}
	// Bug A: with two placements (11 and 5), id-0 prefers the LOWEST id.
	got, _ = term.ResolveKittyVirtualPlacement(7, 0)
	if got.placementID != 5 {
		t.Errorf("id-0 lowest-id fallback with {11,5} = %d, want 5", got.placementID)
	}

	// 5) Retransmit (same id, new pixels): texture stale, next re-queues.
	ctrl2, b642 := makeKittyRGBA(7, 3, 3)
	sendKittyAPC(term, ctrl2+";"+b642)
	if term.IsKittyUploaded(7) {
		t.Fatal("after retransmit the texture should be stale (transmit-time advanced past the record)")
	}
	sendKittyAPC(term, "a=p,i=7,p=11,U=1")
	pending = term.KittyPendingImages()
	if len(pending) != 1 {
		t.Fatalf("after retransmit+re-place, pending=%d, want 1 (retransmit re-queues — Bug B — and the superseded entry is dropped, not pinned)", len(pending))
	}
	if pending[0].data.Width != 3 || pending[0].data.Height != 3 {
		t.Errorf("retransmit pending dims = %dx%d, want 3x3", pending[0].data.Width, pending[0].data.Height)
	}
}

// TestKittyTransmitDisplayVirtualPlaceUploadsOnce pins a=T,U=1 once.
func TestKittyTransmitDisplayVirtualPlaceUploadsOnce(t *testing.T) {
	term := newTerm(4, 40, 0)
	pix := make([]byte, 4) // 1×1 RGBA, opaque
	pix[3] = 0xFF
	b64 := base64.StdEncoding.EncodeToString(pix)
	sendKittyAPC(term, "a=T,i=5,s=1,v=1,U=1,p=3;"+b64)
	if !term.IsKittyUploaded(5) {
		t.Error("a=T;U=1 should upload (queue_for_virtual_placement semantics)")
	}
	if pending := term.KittyPendingImages(); len(pending) != 1 {
		t.Fatalf("pending=%d, want 1 (one upload for the combined command)", len(pending))
	}
	if vp, ok := term.ResolveKittyVirtualPlacement(5, 3); !ok || vp.placementID != 3 {
		t.Errorf("a=T;U=1 should register the virtual placement (5,3), got {placementID:%d ok:%v}", vp.placementID, ok)
	}
	// NOT inline-placed at the cursor.
	for _, p := range term.graphics {
		if p.ID == graphics.NewGraphicID(graphics.KittyImageKey(5)) {
			t.Error("a=T;U=1 must NOT inline-place at the cursor (kitten U=1 contract)")
		}
	}
	// Re-place: idempotent (no re-upload, no duplicate pending entry).
	sendKittyAPC(term, "a=p,i=5,p=3,U=1")
	if pending := term.KittyPendingImages(); len(pending) != 1 {
		t.Fatalf("re-place pending=%d, want 1 (re-placing is idempotent)", len(pending))
	}
}

// TestKittyDeleteSweepsVirtualPlacementsAndCancelsPendingUpload pins
// delete sweep + pending-upload cancel.
func TestKittyDeleteSweepsVirtualPlacementsAndCancelsPendingUpload(t *testing.T) {
	term := newTerm(4, 40, 0)
	// a=t,i=7,s=2,v=2 + a=p;U=1: stored, (7,11) placed, upload queued.
	ctrl, b64 := makeKittyRGBA(7, 2, 2)
	sendKittyAPC(term, ctrl+";"+b64)
	sendKittyAPC(term, "a=p,i=7,p=11,U=1")
	if _, ok := term.ResolveKittyVirtualPlacement(7, 11); !ok {
		t.Fatal("precondition: placement (7,11) registered")
	}

	// Stale image 2: virtual place, drop without upload; delete still lands.
	ctrl2, b642 := makeKittyRGBA(2, 1, 1)
	sendKittyAPC(term, ctrl2+";"+b642)
	sendKittyAPC(term, "a=p,i=2,p=1,U=1")
	if len(term.KittyPendingImages()) != 2 {
		t.Fatalf("precondition: pending=%d, want 2", len(term.KittyPendingImages()))
	}

	// a=d,i=7: delete image 7 + its virtual placements + cancel its upload.
	sendKittyAPC(term, "a=d,i=7")
	if _, ok := term.kittyImages[7]; ok {
		t.Error("a=d,i=7 must drop image 7 from the store")
	}
	if _, ok := term.ResolveKittyVirtualPlacement(7, 11); ok {
		t.Error("a=d,i=7 must sweep placement (7,11)")
	}
	if term.IsKittyUploaded(7) {
		t.Error("a=d,i=7 must clear the upload record for 7 (is_kitty_uploaded returns false)")
	}
	// The queued upload of 7 is cancelled; image 2's entry survives.
	for _, p := range term.KittyPendingImages() {
		if p.imageID == 7 {
			t.Error("a=d,i=7 must cancel the queued upload of 7")
		}
	}
	found2 := false
	for _, p := range term.KittyPendingImages() {
		if p.imageID == 2 {
			found2 = true
		}
	}
	if !found2 {
		t.Error("a=d,i=7 must NOT cancel upload of image 2")
	}
}

// TestKittyAPVirtualCarriesOffsetAndZ pins the X=/Y=/z= consumption seam.
func TestKittyAPVirtualCarriesOffsetAndZ(t *testing.T) {
	term := newTerm(4, 40, 0)
	ctrl, b64 := makeKittyRGBA(7, 2, 2)
	sendKittyAPC(term, ctrl+";"+b64)
	sendKittyAPC(term, "a=p,i=7,p=11,U=1,X=3,Y=2,z=-5")

	places := term.ReadKittyVirtualPlacements()
	if len(places) != 1 {
		t.Fatalf("placements=%d, want 1", len(places))
	}
	p := places[0]
	if p.ImageID != 7 || p.PlacementID != 11 {
		t.Errorf("placement = (i=%d,p=%d), want (7,11)", p.ImageID, p.PlacementID)
	}
	if p.CellXOffset != 3 || p.CellYOffset != 2 {
		t.Errorf("X=/Y= dropped at the seam: CellXOffset=%d CellYOffset=%d, want 3/2", p.CellXOffset, p.CellYOffset)
	}
	if p.ZIndex != -5 {
		t.Errorf("z= dropped at the seam: ZIndex=%d, want -5", p.ZIndex)
	}

	// Re-place with new geometry overwrites the same (image,placement) key.
	sendKittyAPC(term, "a=p,i=7,p=11,U=1,X=9,Y=8,z=4")
	p = term.ReadKittyVirtualPlacements()[0]
	if p.CellXOffset != 9 || p.CellYOffset != 8 || p.ZIndex != 4 {
		t.Errorf("re-place did not replace: X=%d Y=%d z=%d, want 9/8/4", p.CellXOffset, p.CellYOffset, p.ZIndex)
	}
}

// TestKittyDirectPlacementLayers pins the z= draw-tier table, direct.
func TestKittyDirectPlacementLayers(t *testing.T) {
	term := newTerm(4, 8, 10)
	control, b64 := makeKittyRGBA(5, 1, 1)
	direct := replaceAction(control, "a=t", "a=T")

	sendKittyAPC(term, direct+",z=3;"+b64)
	if len(term.graphics) != 1 || term.graphics[0].Layer != graphics.ImageLayerAboveText || term.graphics[0].ZIndex != 3 {
		t.Fatalf("a=T,z=3 placement = %+v, want AboveText/z3", term.graphics)
	}

	term2 := newTerm(4, 8, 10)
	sendKittyAPC(term2, direct+",z=-1;"+b64)
	if len(term2.graphics) != 1 || term2.graphics[0].Layer != graphics.ImageLayerBelowText {
		t.Fatalf("a=T,z=-1 placement = %+v, want BelowText", term2.graphics)
	}

	term3 := newTerm(4, 8, 10)
	sendKittyAPC(term3, direct+",z=-1073741825;"+b64)
	if len(term3.graphics) != 1 || term3.graphics[0].Layer != graphics.ImageLayerBelowBackground {
		t.Fatalf("a=T deep-negative placement = %+v, want BelowBackground", term3.graphics)
	}

	// a=p direct re-place of the stored image rides the same table.
	term4 := newTerm(4, 8, 10)
	sendKittyAPC(term4, control+";"+b64)
	sendKittyAPC(term4, "a=p,i=5,z=2,C=1;")
	if len(term4.graphics) != 1 || term4.graphics[0].Layer != graphics.ImageLayerAboveText || term4.graphics[0].ZIndex != 2 {
		t.Fatalf("a=p,z=2 direct placement = %+v, want AboveText/z2", term4.graphics)
	}

	// DEC lane (sixel/iTerm2 via placeInlineImageAt) ignores z: below text.
	term5 := newTerm(4, 8, 10)
	gd := graphics.GraphicData{ID: graphics.NewGraphicID(graphics.AtlasImageKey(9)), Width: 1, Height: 1, Pixels: []byte{0, 0, 0, 0xFF}}
	term5.placeInlineImageAt(gd, cursorRightOfImage, 0, 0)
	if len(term5.graphics) != 1 || term5.graphics[0].Layer != graphics.ImageLayerBelowText || term5.graphics[0].ZIndex != 0 {
		t.Fatalf("DEC placement = %+v, want BelowText/z0", term5.graphics)
	}
}

// TestKittyVirtualPlacementSnapshotAscending pins the snapshot order: ReadKittyVirtualPlacements ascends by (imageID, placementID).
func TestKittyVirtualPlacementSnapshotAscending(t *testing.T) {
	term := newTerm(4, 40, 0)
	for _, id := range []uint32{9, 3, 7} {
		ctrl, b64 := makeKittyRGBA(id, 1, 1)
		sendKittyAPC(term, ctrl+";"+b64)
		for _, p := range []uint32{2, 1} {
			sendKittyAPC(term, "a=p,i="+u32(id)+",p="+u32(p)+",U=1")
		}
	}
	places := term.ReadKittyVirtualPlacements()
	want := []kittyVPKey{{3, 1}, {3, 2}, {7, 1}, {7, 2}, {9, 1}, {9, 2}}
	if len(places) != len(want) {
		t.Fatalf("placements=%d, want %d", len(places), len(want))
	}
	for i, k := range want {
		if places[i].ImageID != k.imageID || places[i].PlacementID != k.placementID {
			t.Fatalf("placements[%d]=(%d,%d), want (%d,%d)", i, places[i].ImageID, places[i].PlacementID, k.imageID, k.placementID)
		}
	}
}

// TestKittyDirectPlacementCarriesXYOffsets pins the direct paths' X=/Y= sub-cell offsets (a=T and a=p).
func TestKittyDirectPlacementCarriesXYOffsets(t *testing.T) {
	term := newTerm(4, 20, 10)
	ctrl, b64 := makeKittyRGBA(5, 2, 1)
	sendKittyAPC(term, replaceAction(ctrl, "a=t", "a=T")+",X=3,Y=2;"+b64)
	placed := func(id uint32) *graphics.PlacedImage {
		for i := range term.graphics {
			if term.graphics[i].ID == graphics.NewGraphicID(graphics.KittyImageKey(id)) {
				return &term.graphics[i]
			}
		}
		return nil
	}
	p := placed(5)
	if p == nil {
		t.Fatal("a=T did not place image 5")
	}
	if p.CellXOffset != 3 || p.CellYOffset != 2 {
		t.Fatalf("a=T offsets = (%d,%d), want (3,2)", p.CellXOffset, p.CellYOffset)
	}

	// a=p with fresh pixels and explicit offsets.
	ctrl7, b647 := makeKittyRGBA(7, 1, 1)
	sendKittyAPC(term, replaceAction(ctrl7, "a=t", "a=p")+",X=4,Y=1;"+b647)
	p = placed(7)
	if p == nil {
		t.Fatal("a=p did not place image 7")
	}
	if p.CellXOffset != 4 || p.CellYOffset != 1 {
		t.Fatalf("a=p offsets = (%d,%d), want (4,1)", p.CellXOffset, p.CellYOffset)
	}
}

// replaceAction swaps the a= action in a control string.
func replaceAction(s, from, to string) string {
	for i := 0; i+len(from) <= len(s); i++ {
		if s[i:i+len(from)] == from && (i == 0 || s[i-1] == ',') {
			return s[:i] + to + s[i+len(from):]
		}
	}
	return s
}

// TestImpliedKittyFractionalCellHeightBooksTrueRows: a 17.5px cell must not be truncated to 17 when the kitty advance is booked, or the extra rows scroll the image clear of its own prompt.
func TestImpliedKittyFractionalCellHeightBooksTrueRows(t *testing.T) {
	payload := stateNGraphicPNG(t, 1500, 1400)
	term := New(40, 160, 1000, CursorShapeBlock)
	term.SetCellSize(8, 17.5, 1280, 700, 1)
	feed(term, "\r\n$ ")
	feed(term, "\x1b_Ga=T,f=100,i=7301;"+base64.StdEncoding.EncodeToString(payload)+"\x1b\\")
	if len(term.graphics) != 1 {
		t.Fatalf("placements=%d want 1", len(term.graphics))
	}
	p := term.graphics[0]
	// 700px / 17.5px = 40 rows; a truncated 17px cell books 42 and scrolls the anchor to -2.
	if got := term.placedFootprintRows(p); got != 40 {
		t.Fatalf("footprint rows=%d want 40", got)
	}
	if p.AnchorRow != 0 || term.grid.CursorPos().Row != 39 {
		t.Fatalf("anchor=%d cursor=%v want anchor 0 / cursor row 39", p.AnchorRow, term.grid.CursorPos())
	}
}
