// kitty_chunked_test.go pins the chunked-transmission accumulator: kitten icat splits every payload past one APC, so without this every non-trivial kitty image silently vanished.
package crosswords

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// kittyChunkAPC builds the raw APC body 'G'+control+';'+payload — the post- ST-strip shape parseKittyAPC receives (not the on-the-wire ESC _ … ESC \).
func kittyChunkAPC(control, payload string) []byte {
	return []byte("G" + control + ";" + payload)
}

// TestKittyChunkedTransmitStitchesAndStores: an explicit-id transmission split across three chunks stores ONE stitched 2×1 RGBA image under the FIRST chunk's metadata.
func TestKittyChunkedTransmitStitchesAndStores(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	px := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString
	send := func(rsp kittyResponse, ok bool) {
		if !ok {
			t.Fatal("chunk ok=false, want the silent stash ack")
		}
		if rsp.response != "" || rsp.graphicData != nil || rsp.storeOnly {
			t.Fatalf("chunk rsp=%+v, want the empty pending ack", rsp)
		}
	}
	rsp, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=32,s=2,v=1,i=9,m=1", b64(px[:4])))
	send(rsp, ok)
	rsp, ok = term.parseKittyAPC(kittyChunkAPC("i=9,m=1", b64(px[4:6])))
	send(rsp, ok)

	final, ok := term.parseKittyAPC(kittyChunkAPC("i=9,m=0", b64(px[6:])))
	if !ok {
		t.Fatal("final chunk ok=false, want the stitched dispatch")
	}
	if !final.storeOnly || final.graphicData == nil || final.imageID != 9 {
		t.Fatalf("final rsp=%+v, want a stored 2x1 transmission under id 9", final)
	}
	if final.graphicData.Width != 2 || final.graphicData.Height != 1 {
		t.Fatalf("stitched dims=%dx%d, want 2x1 (the FIRST chunk's metadata)", final.graphicData.Width, final.graphicData.Height)
	}
	if len(final.graphicData.Pixels) != len(px) {
		t.Fatalf("stitched pixels len=%d, want %d", len(final.graphicData.Pixels), len(px))
	}
	for i, b := range px {
		if final.graphicData.Pixels[i] != b {
			t.Fatalf("stitched pixels[%d]=%#x, want %#x (chunk order preserved)", i, final.graphicData.Pixels[i], b)
		}
	}
	if len(term.kittyChunked) != 0 || term.kittyCurrentChunkKey != 0 {
		t.Fatalf("transmission state left: chunked=%d key=%d, want drained", len(term.kittyChunked), term.kittyCurrentChunkKey)
	}
}

// TestKittyChunkedContinuationWithoutID: a transmission with no id at all gets an implicit allocation (response suppressed per the kitty spec) and the bare m=0 final still stitches onto the pinned key.
func TestKittyChunkedContinuationWithoutID(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	px := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString

	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=32,s=2,v=1,m=1", b64(px[:4]))); !ok {
		t.Fatal("first chunk ok=false")
	}
	pinned := term.kittyCurrentChunkKey
	if pinned == 0 {
		t.Fatal("no transmission key pinned by the id-less chunked command")
	}

	final, ok := term.parseKittyAPC(kittyChunkAPC("m=0", b64(px[4:])))
	if !ok {
		t.Fatal("final(ok=false)")
	}
	if final.imageID != pinned {
		t.Fatalf("final imageID=%d, want the pinned key %d", final.imageID, pinned)
	}
	if final.response != "" {
		t.Fatalf("implicit-id response=%q, want empty (spec suppression)", final.response)
	}
	if !final.storeOnly || final.graphicData == nil || len(final.graphicData.Pixels) != len(px) {
		t.Fatalf("final rsp=%+v pixels=%d, want the full stitched store", final, len(final.graphicData.Pixels))
	}
}

// TestKittyChunkedStaleEvicted: an abandoned transmission past the idle timeout stops matching (the next APC drains it instead of stitching).
func TestKittyChunkedStaleEvicted(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	b64 := base64.StdEncoding.EncodeToString
	px := []byte{0xFF, 0x00, 0x00, 0xFF}

	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=32,s=1,v=1,i=5,m=1", b64(px))); !ok {
		t.Fatal("first chunk ok=false")
	}
	for _, tr := range term.kittyChunked {
		tr.lastTouched = time.Now().Add(-kittyChunkStaleTimeout - time.Second)
	}

	// The stale transmission is gone: the final chunk either allocates fresh (id-less) or lands alone — it must NOT answer with a stitched 8-byte raster of a 1x1 (4-byte) image.
	final, ok := term.parseKittyAPC(kittyChunkAPC("i=5,m=0", b64([]byte{0, 0, 0, 0})))
	if !ok {
		t.Fatal("final ok=false")
	}
	if final.storeOnly && final.graphicData != nil && len(final.graphicData.Pixels) > 4 {
		t.Fatalf("stale transmission stitched: pixels len=%d, want the 4-byte lone chunk", len(final.graphicData.Pixels))
	}
	if len(term.kittyChunked) != 0 || term.kittyCurrentChunkKey != 0 {
		t.Fatalf("stale state left: chunked=%d key=%d", len(term.kittyChunked), term.kittyCurrentChunkKey)
	}
}

// TestKittyOrphanFinalChunkDropped — a bare m=0 with no id, no pinned transmission, and no metadata of its own is the tail of a transmission that never arrived: kitty discards the whole image, so this must neither stash a fresh id-less transmission nor dispatch a garbage image into the store.
func TestKittyOrphanFinalChunkDropped(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	rsp, ok := term.parseKittyAPC(kittyChunkAPC("m=0", "AAAA"))
	if !ok {
		t.Fatal("orphan final ok=false, want the silent drop")
	}
	if rsp.response != "" || rsp.graphicData != nil || rsp.storeOnly || rsp.display {
		t.Fatalf("orphan rsp=%+v, want the empty silent ack", rsp)
	}
	if len(term.kittyChunked) != 0 || term.kittyCurrentChunkKey != 0 {
		t.Fatalf("orphan left state: chunked=%d key=%d", len(term.kittyChunked), term.kittyCurrentChunkKey)
	}
	if len(term.kittyImages) != 0 {
		t.Fatal("the orphan final chunk became a new image")
	}
}

// TestKittyChunkedPoolEvictsOldestTransmission — the stash joins the unified 256MB pool: when a new stash tips the pool over, the OLDEST stashed transmission dies (finished or not); its continuation then starts a fresh transmission instead of stitching, without crashing.
func TestKittyChunkedPoolEvictsOldestTransmission(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	b64 := base64.StdEncoding.EncodeToString
	px := []byte{0xFF, 0x00, 0x00, 0xFF}

	// Transmission 8 stashes first (the pool's oldest stash);
	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=32,s=1,v=1,i=8,m=1", b64(px))); !ok {
		t.Fatal("first chunk of 8 ok=false")
	}
	// …then a fake pool filler charged AFTER it: new enough to be younger than transmission 8 on the LRU, big enough that the next stash tips the cap.
	term.gfxLedger.charge(kittyStashKey(0xFFFFFF00), kittyStoreCapBytes-(len(px)+kittyChunkEntryBytes))
	if got := term.gfxLedgerTotal(); got != kittyStoreCapBytes {
		t.Fatalf("setup: pool=%d, want %d", got, kittyStoreCapBytes)
	}

	// Transmission 9 tips the pool: the oldest stash (8) dies whole — the fake filler is younger and stays.
	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=32,s=1,v=1,i=9,m=1", b64(px))); !ok {
		t.Fatal("first chunk of 9 ok=false")
	}
	if _, ok := term.kittyChunked[8]; ok {
		t.Fatal("the oldest stashed transmission survived the pool eviction")
	}
	if _, ok := term.kittyChunked[9]; !ok {
		t.Fatal("the just-stashed transmission was evicted (keep protection lost)")
	}
	if got := term.gfxLedgerTotal(); got > kittyStoreCapBytes {
		t.Fatalf("pool=%d left above the cap after the stash eviction", got)
	}

	// transmission 8's continuation now has no stash: a fresh transmission begins — no crash, no stitch.
	if _, ok := term.parseKittyAPC(kittyChunkAPC("i=8,m=1", b64(px))); !ok {
		t.Fatal("continuation of the evicted transmission crashed the stash path")
	}
	if _, ok := term.kittyChunked[8]; !ok {
		t.Fatal("the orphaned continuation never re-stashed")
	}
}

// A flood of zero-byte chunked transmissions must stay bounded and accounted.
func TestKittyChunkedZeroByteStashesBounded(t *testing.T) {
	term := New(4, 8, 0, CursorShapeBlock)
	for i := 1; i <= kittyChunkedMaxEntries+80; i++ {
		sendKittyAPC(term, "a=t,m=1,i="+u32(uint32(i)))
	}
	if got := len(term.kittyChunked); got > kittyChunkedMaxEntries {
		t.Fatalf("stash entries=%d want <= %d", got, kittyChunkedMaxEntries)
	}
	if got, want := term.gfxLedgerTotal(), len(term.kittyChunked)*kittyChunkEntryBytes; got != want {
		t.Fatalf("ledger=%d want %d (entries=%d)", got, want, len(term.kittyChunked))
	}
}

// TestKittyChunkedDTerminatorStitches mirrors pkg/disktree/kittytx's exact wire shape — keys on the FIRST chunk only, bare `m=1` continuations, and the bare `m=0` terminator (empty payload for an exact chunk multiple) — pinning that the orphan-rule discriminator never kills a live transmission's terminator.
func TestKittyChunkedDTerminatorStitches(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	b64 := base64.StdEncoding.EncodeToString
	px := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}

	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=T,U=1,i=42,p=1,q=1,f=32,s=2,v=1,m=1", b64(px[:4]))); !ok {
		t.Fatal("first chunk ok=false")
	}
	if _, ok := term.parseKittyAPC(kittyChunkAPC("m=1", b64(px[4:]))); !ok {
		t.Fatal("continuation ok=false")
	}
	final, ok := term.parseKittyAPC(kittyChunkAPC("m=0", "")) // exact-multiple terminator: bare, empty payload
	if !ok {
		t.Fatal("terminator ok=false")
	}
	if final.graphicData == nil {
		t.Fatal("terminator produced no graphic")
	}
	if !final.storeOnly || !final.virtualPlace || final.imageID != 42 || len(final.graphicData.Pixels) != len(px) {
		t.Fatalf("terminator rsp=%+v pixels=%d, want the stitched a=T,U=1 store", final, len(final.graphicData.Pixels))
	}
	if len(term.kittyChunked) != 0 || term.kittyCurrentChunkKey != 0 {
		t.Fatalf("terminator left state: chunked=%d key=%d", len(term.kittyChunked), term.kittyCurrentChunkKey)
	}
}

// TestKittyChunkedReplaceSurvivesSuccess: a transmission that streams to its m=0 stitch replaces the stored image normally — only an ABANDON kills the replaced image, so the id's virtual placements ride through a successful retransmission. NB: upstream (and the kitty spec) delete a replaced image's placements on success too — basco's store keeps placements pointing at the fresh pixels (pre-existing divergence, deliberately pinned here; do not "fix" toward upstream without a decision, and a final chunk that later fails decode also keeps the old image — the client sees EINVAL and retries).
func TestKittyChunkedReplaceSurvivesSuccess(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	ctrl, px := makeKittyRGBA(9, 2, 2)
	sendKittyAPC(term, ctrl+";"+px)
	sendKittyAPC(term, "a=p,i=9,p=3,U=1")
	if !kittyStored(term, 9) || len(term.kittyVirtualPlacements) == 0 {
		t.Fatal("setup: image 9 or its virtual placement missing")
	}

	if _, ok := term.parseKittyAPC(kittyChunkAPC(ctrl+",m=1", px[:8])); !ok {
		t.Fatal("first chunk ok=false")
	}
	if _, ok := term.parseKittyAPC(kittyChunkAPC("i=9,m=1", px[8:20])); !ok {
		t.Fatal("continuation ok=false")
	}
	final, ok := term.parseKittyAPC(kittyChunkAPC("i=9,m=0", px[20:]))
	if !ok {
		t.Fatal("final chunk ok=false")
	}
	if !final.storeOnly || final.graphicData == nil || len(final.graphicData.Pixels) != 16 {
		t.Fatalf("final rsp=%+v pixels=%d, want the stitched 16-byte transmit", final, len(final.graphicData.Pixels))
	}
	if !kittyStored(term, 9) {
		t.Fatal("a successful retransmission deleted the replaced image 9")
	}
	if len(term.kittyVirtualPlacements) == 0 {
		t.Fatal("a successful retransmission dropped the id's virtual placements")
	}
}

// TestKittyChunkedDeleteAbortsAndKillsReplaced: a mid-chunk a=d abandons the upload AND deletes the id the transmission would replace — re-sending the id already asked for the old pixels to go away (the a=d itself must NOT be swallowed as the transmission's terminus).
func TestKittyChunkedDeleteAbortsAndKillsReplaced(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	ctrl, px := makeKittyRGBA(9, 2, 2)
	sendKittyAPC(term, ctrl+";"+px)
	if _, ok := term.parseKittyAPC(kittyChunkAPC(ctrl+",m=1", px[:8])); !ok {
		t.Fatal("first chunk ok=false")
	}

	// the a=d drives the real APC path — the delete arm (abandon + policy) lives in ApcEnd, and being swallowed as the terminus would drain the stash instead of the dispatch
	sendKittyAPC(term, "a=d")
	if kittyStored(term, 9) {
		t.Fatal("the a=d abort left the replaced image 9 stored")
	}
	if len(term.kittyChunked) != 0 || term.kittyCurrentChunkKey != 0 {
		t.Fatalf("a=d left chunk state: chunked=%d key=%d", len(term.kittyChunked), term.kittyCurrentChunkKey)
	}
	if term.gfxLedgerTotal() != 0 {
		t.Fatalf("a=d leftover ledger bytes = %d, want 0", term.gfxLedgerTotal())
	}
}

// TestKittyChunkedStaleEvictionKillsReplaced: a transmission idle past the timeout abandons like a=d — the replaced image does not outlive the dead upload.
func TestKittyChunkedStaleEvictionKillsReplaced(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	ctrl, px := makeKittyRGBA(9, 2, 2)
	sendKittyAPC(term, ctrl+";"+px)
	if _, ok := term.parseKittyAPC(kittyChunkAPC(ctrl+",m=1", px[:8])); !ok {
		t.Fatal("first chunk ok=false")
	}
	for _, tr := range term.kittyChunked {
		tr.lastTouched = time.Now().Add(-kittyChunkStaleTimeout - time.Second)
	}

	if _, ok := term.parseKittyAPC(kittyChunkAPC("i=9,m=1", px[8:12])); !ok {
		t.Fatal("post-timeout continuation ok=false")
	}
	if kittyStored(term, 9) {
		t.Fatal("the stale eviction left the replaced image 9 stored")
	}
}

// TestKittyChunkedOversizeAbandonKillsReplaced: the oversize drop is a transmission failure, and a failed transmission still takes the replaced image down with it (450+225 decoded bytes -> 675 > the 512 test cap, past the first-chunk gate).
func TestKittyChunkedOversizeAbandonKillsReplaced(t *testing.T) {
	old := kittyMaxGraphicBytes
	kittyMaxGraphicBytes = 512
	t.Cleanup(func() { kittyMaxGraphicBytes = old })

	term := New(4, 8, 10, CursorShapeBlock)
	ctrl, px := makeKittyRGBA(9, 2, 2)
	sendKittyAPC(term, ctrl+";"+px)
	if _, ok := term.parseKittyAPC(kittyChunkAPC(ctrl+",m=1", strings.Repeat("A", 600))); !ok {
		t.Fatal("first chunk ok=false")
	}
	if _, ok := term.parseKittyAPC(kittyChunkAPC("i=9,m=1", strings.Repeat("B", 300))); !ok {
		t.Fatal("oversize continuation ok=false")
	}
	if kittyStored(term, 9) {
		t.Fatal("the oversize drop left the replaced image 9 stored")
	}
	if len(term.kittyChunked) != 0 {
		t.Fatalf("the oversize stash survived: chunked=%d", len(term.kittyChunked))
	}
}

// TestKittyChunkedFirstChunkOversizeKillsReplaced: a first chunk blown past the cap is a transmission that never started — an explicit i= reuse still deletes the replaced image.
func TestKittyChunkedFirstChunkOversizeKillsReplaced(t *testing.T) {
	old := kittyMaxGraphicBytes
	kittyMaxGraphicBytes = 512
	t.Cleanup(func() { kittyMaxGraphicBytes = old })

	term := New(4, 8, 10, CursorShapeBlock)
	ctrl, px := makeKittyRGBA(9, 2, 2)
	sendKittyAPC(term, ctrl+";"+px)
	if _, ok := term.parseKittyAPC(kittyChunkAPC(ctrl+",m=1", strings.Repeat("A", 1000))); !ok {
		t.Fatal("oversize first chunk ok=false")
	}
	if kittyStored(term, 9) {
		t.Fatal("the first-chunk oversize left the replaced image 9 stored")
	}
	if len(term.kittyChunked) != 0 || term.kittyCurrentChunkKey != 0 {
		t.Fatalf("first-chunk oversize left state: chunked=%d key=%d", len(term.kittyChunked), term.kittyCurrentChunkKey)
	}
}

// TestKittyChunkedFileMediaAbandonsDirectLoad: a t=f command arriving mid-chunk cannot join a direct stash (kitty: file/shm commands abandon the load) — the stash is dropped, the replaced image dies, and the file body lands as its own transmission instead of being stitched into direct pixels.
func TestKittyChunkedFileMediaAbandonsDirectLoad(t *testing.T) {
	dir := t.TempDir()
	filePx := bytes.Repeat([]byte{0x77}, 16)
	path := kittyFileTestPath(t, dir, "rescue.raw", filePx)

	term := New(4, 8, 10, CursorShapeBlock)
	ctrl, px := makeKittyRGBA(9, 2, 2)
	sendKittyAPC(term, ctrl+";"+px)
	if _, ok := term.parseKittyAPC(kittyChunkAPC(ctrl+",m=1", px[:8])); !ok {
		t.Fatal("first chunk ok=false")
	}

	// the store lands in ApcEnd's a=t arm, so the file command drives the real APC path
	sendKittyAPC(term, "a=t,f=32,s=4,v=1,i=9,t=f;"+base64.StdEncoding.EncodeToString([]byte(path)))
	if len(term.kittyChunked) != 0 {
		t.Fatal("the file command left the direct stash alive")
	}
	gd, ok := term.kittyImages[9]
	if !ok {
		t.Fatal("the file media never stored under id 9")
	}
	if len(gd.Pixels) != len(filePx) || !bytes.Equal(gd.Pixels, filePx) {
		t.Fatalf("stored pixels len=%d, want the 16-byte file body (not the stitched direct bytes)", len(gd.Pixels))
	}
}

// Ghostty 1.1: a chunked transmission crossing the graphics storage limit dies as the chunk arrives (mid-flight, first chunk, or the final stitch) with an ENOMEM reply instead of accepting silently — the stash is abandoned and the client sees the failure.
func TestKittyChunkedOverLimitENOMEMReply(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	old := kittyMaxGraphicBytes
	kittyMaxGraphicBytes = 512
	t.Cleanup(func() { kittyMaxGraphicBytes = old })
	big := b64(make([]byte, 480))

	// Mid-flight: the second chunk tips the stored 400B over 512.
	term := New(4, 8, 0, CursorShapeBlock)
	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=24,s=1,v=1,i=1,m=1", big)); !ok {
		t.Fatal("first chunk ok=false")
	}
	resp, ok := term.parseKittyAPC(kittyChunkAPC("m=1,i=1", big))
	if !ok || !strings.Contains(resp.response, "ENOMEM: chunked transmission exceeds the graphics storage limit") {
		t.Fatalf("mid-flight crossing reply=%q ok=%v, want the ENOMEM reply", resp.response, ok)
	}
	if _, ok := term.kittyChunked[1]; ok {
		t.Fatal("the oversize transmission survived the ENOMEM drop")
	}

	// The final stitch crossing drops and replies the same way.
	term = New(4, 8, 0, CursorShapeBlock)
	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=24,s=1,v=1,i=2,m=1", big)); !ok {
		t.Fatal("first chunk ok=false")
	}
	resp, ok = term.parseKittyAPC(kittyChunkAPC("m=0,i=2", big))
	if !ok || !strings.Contains(resp.response, "ENOMEM") {
		t.Fatalf("final-stitch crossing reply=%q, want ENOMEM", resp.response)
	}
	if _, ok := term.kittyChunked[2]; ok {
		t.Fatal("the oversize stitch survived the drop")
	}

	// A first chunk alone past the cap never starts: the same ENOMEM and no stash.
	term = New(4, 8, 0, CursorShapeBlock)
	resp, ok = term.parseKittyAPC(kittyChunkAPC("a=t,f=24,s=1,v=1,i=3,m=1", b64(make([]byte, 600))))
	if !ok || !strings.Contains(resp.response, "ENOMEM") {
		t.Fatalf("first-chunk oversize reply=%q, want ENOMEM", resp.response)
	}
	if _, ok := term.kittyChunked[3]; ok {
		t.Fatal("the oversize first chunk stashed anyway")
	}
	// Under the cap still stitches silently (a=b bytes stay under 512).
	term = New(4, 8, 0, CursorShapeBlock)
	if resp, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=24,s=1,v=1,i=4,m=1", big)); !ok || resp.response != "" {
		t.Fatalf("under-cap chunk answered %q, want silence", resp.response)
	}
}
