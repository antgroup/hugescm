package crosswords

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"testing"
)

// kittyCapPixels builds a deterministic RGBA payload plus its base64 form.
func kittyCapPixels(w, h, seed int) ([]byte, string) {
	px := make([]byte, w*h*4)
	for i := range px {
		px[i] = byte(i*37 + seed)
	}
	return px, base64.StdEncoding.EncodeToString(px)
}

func kittyCapFrame(w, h int, payloadB64 string) []byte {
	return fmt.Appendf(nil, "\x1b_Ga=T,f=32,s=%d,v=%d;%s\x07", w, h, payloadB64)
}

func kittyCapCmd(w, h int) *kittyCommand {
	cmd := defaultKittyCommand()
	parseKittyControlData(&cmd, fmt.Appendf(nil, "a=T,f=32,s=%d,v=%d", w, h))
	return &cmd
}

// TestKittyPredecodeEncodedCap pins the encoded-memo size gate: small frames
// keep the skip-decode copy, large frames fall back to the decoded-payload
// memo (same behavior as an encoded miss).
func TestKittyPredecodeEncodedCap(t *testing.T) {
	restore := kittyPredecodeEncodedMax
	defer func() { kittyPredecodeEncodedMax = restore }()
	kittyPredecodeEncodedMax = 64 // 2x1 RGBA (12 base64 chars) fits; 16x16 (1368) does not

	smallPx, smallB64 := kittyCapPixels(2, 1, 7)
	bigPx, bigB64 := kittyCapPixels(16, 16, 11)

	// Under the cap: the encoded memo is kept and the skip-decode arm matches.
	c := New(24, 80, 0, CursorShapeBlock)
	c.PrematchKittyTransmit(kittyCapFrame(2, 1, smallB64))
	if len(c.kittyPredec.payloadB64) == 0 {
		t.Fatal("under-cap frame must keep the encoded memo")
	}
	if got, ok := c.predecodeEncoded(kittyCapCmd(2, 1), []byte(smallB64)); !ok || !bytes.Equal(got, smallPx) {
		t.Fatalf("under-cap encoded hit: ok=%v equal=%v", ok, bytes.Equal(got, smallPx))
	}
	c.Advance(kittyCapFrame(2, 1, smallB64))
	if g := c.ReadGraphics(); len(g) != 1 || !bytes.Equal(g[0].Data.Pixels, smallPx) {
		t.Fatalf("under-cap live parse lost the image (graphics=%d)", len(g))
	}

	// Over the cap: no encoded copy, but the decoded memo still fills and serves.
	c = New(24, 80, 0, CursorShapeBlock)
	c.PrematchKittyTransmit(kittyCapFrame(16, 16, bigB64))
	if c.kittyPredec.gd == nil {
		t.Fatal("over-cap frame must still fill the decoded memo")
	}
	if c.kittyPredec.payloadB64 != nil {
		t.Fatal("over-cap frame must not retain the encoded input")
	}
	if _, ok := c.predecodeEncoded(kittyCapCmd(16, 16), []byte(bigB64)); ok {
		t.Fatal("over-cap frame must not take the skip-decode arm")
	}
	decodedCmd := kittyCapCmd(16, 16)
	decodedCmd.payload = bigPx
	if c.predecodeLookup(decodedCmd) == nil {
		t.Fatal("over-cap frame must still hit the decoded-payload memo")
	}
	c.Advance(kittyCapFrame(16, 16, bigB64))
	if g := c.ReadGraphics(); len(g) != 1 || !bytes.Equal(g[0].Data.Pixels, bigPx) {
		t.Fatalf("over-cap live parse lost the image (graphics=%d)", len(g))
	}
}

// TestKittyPredecodeEncodedRejectsDifferentPayload keeps the memo keyed on the
// full encoded payload: a same-shape, different-image frame must not reuse it.
func TestKittyPredecodeEncodedRejectsDifferentPayload(t *testing.T) {
	pxA, b64A := kittyCapPixels(4, 2, 3)
	pxB, b64B := kittyCapPixels(4, 2, 200)

	c := New(24, 80, 0, CursorShapeBlock)
	c.PrematchKittyTransmit(kittyCapFrame(4, 2, b64A))
	if _, ok := c.predecodeEncoded(kittyCapCmd(4, 2), []byte(b64B)); ok {
		t.Fatal("different payload must not hit the encoded memo")
	}
	c.Advance(kittyCapFrame(4, 2, b64B))
	if g := c.ReadGraphics(); len(g) != 1 || !bytes.Equal(g[0].Data.Pixels, pxB) {
		t.Fatalf("live parse reused the wrong image (graphics=%d, equalA=%v)", len(g), func() bool {
			return len(g) > 0 && bytes.Equal(g[0].Data.Pixels, pxA)
		}())
	}
}

// TestKittyPredecodeEncodedCapClearsOnReplace pins the single-slot memo: an
// over-cap frame replaces the decoded fields, so it must also drop the previous
// frame's encoded copy instead of leaving it paired with the new pixels.
func TestKittyPredecodeEncodedCapClearsOnReplace(t *testing.T) {
	restore := kittyPredecodeEncodedMax
	defer func() { kittyPredecodeEncodedMax = restore }()
	kittyPredecodeEncodedMax = 64

	smallPx, smallB64 := kittyCapPixels(2, 1, 5)
	_, bigB64 := kittyCapPixels(16, 16, 9)
	c := New(24, 80, 0, CursorShapeBlock)

	c.PrematchKittyTransmit(kittyCapFrame(2, 1, smallB64))
	if len(c.kittyPredec.payloadB64) == 0 {
		t.Fatal("under-cap frame must keep the encoded memo")
	}
	c.PrematchKittyTransmit(kittyCapFrame(16, 16, bigB64))
	if c.kittyPredec.payloadB64 != nil {
		t.Fatal("over-cap replace must clear the previous encoded copy")
	}
	if _, ok := c.predecodeEncoded(kittyCapCmd(2, 1), []byte(smallB64)); ok {
		t.Fatal("a stale encoded copy must not hit after an over-cap replace")
	}

	// Re-prematch the small frame: the memo must serve its pixels again.
	c.PrematchKittyTransmit(kittyCapFrame(2, 1, smallB64))
	if got, ok := c.predecodeEncoded(kittyCapCmd(2, 1), []byte(smallB64)); !ok || !bytes.Equal(got, smallPx) {
		t.Fatalf("re-prematch encoded hit: ok=%v equal=%v", ok, bytes.Equal(got, smallPx))
	}
}
