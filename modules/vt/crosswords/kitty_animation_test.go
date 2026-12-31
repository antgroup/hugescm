// kitty_animation_test.go pins animation semantics vs ghostty vectors.
package crosswords

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

// kittyAnimRGBA builds a raw RGBA payload byte-for-byte from fill func.
func kittyAnimRGBA(w, h int, fill func(x, y int) [4]byte) []byte {
	raw := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			px := fill(x, y)
			copy(raw[(y*w+x)*4:], px[:])
		}
	}
	return raw
}

// kittyAnimStore: real a=t path; fill nil = identity ramp.
func kittyAnimStore(t *testing.T, term *Crosswords, id uint32, w, h int, fill func(x, y int) [4]byte) []byte {
	t.Helper()
	if fill == nil {
		fill = func(x, y int) [4]byte { return [4]byte{byte(x), byte(y), 0, 255} }
	}
	raw := kittyAnimRGBA(w, h, fill)
	sendKittyAPC(term, fmt.Sprintf("a=t,i=%d,f=32,s=%d,v=%d;", id, w, h)+base64.StdEncoding.EncodeToString(raw))
	gd, ok := term.kittyImages[id]
	if !ok {
		t.Fatalf("a=t did not store image %d", id)
	}
	if !bytes.Equal(gd.Pixels, raw) {
		t.Fatalf("stored pixels drifted: %X, want %X", gd.Pixels, raw)
	}
	return raw
}

// kittyAnimFrame sends one a=f and returns the response (ok must hold).
func kittySendFrame(t *testing.T, term *Crosswords, control string, raw []byte) string {
	t.Helper()
	rsp, ok := term.parseKittyAPC([]byte("Ga=f," + control + ";" + base64.StdEncoding.EncodeToString(raw)))
	if !ok {
		t.Fatalf("a=f %q parsed as false (silent drop arm)", control)
	}
	return rsp.response
}

// kittyAnimFrameRaw sends one a=f with raw (already-built) payload bytes.
func kittyAnimFrameRaw(term *Crosswords, control string, raw []byte) (string, bool) {
	rsp, ok := term.parseKittyAPC([]byte("Ga=f," + control + ";" + base64.StdEncoding.EncodeToString(raw)))
	return rsp.response, ok
}

// sendKittyAPCWithReply returns the reply bytes written back to the PTY.
func sendKittyAPCWithReply(t *testing.T, term *Crosswords, control string) string {
	t.Helper()
	var buf bytes.Buffer
	term.SetPTYWriter(&buf)
	sendKittyAPC(term, control)
	return buf.String()
}

func kittyAnimStoredPixels(t *testing.T, term *Crosswords, id uint32) []byte {
	t.Helper()
	gd, ok := term.kittyImages[id]
	if !ok {
		t.Fatalf("image %d vanished from the store", id)
	}
	return gd.Pixels
}

// kittyRootPattern is a 2x2 root with four distinct corners.
func kittyRootPattern(x, y int) [4]byte {
	switch {
	case x == 0 && y == 0:
		return [4]byte{0, 0, 255, 255} // opaque blue
	case x == 1 && y == 0:
		return [4]byte{0, 255, 0, 0} // transparent green
	case x == 0 && y == 1:
		return [4]byte{10, 20, 30, 40} // mid-alpha gray
	default:
		return [4]byte{255, 0, 0, 255} // opaque red
	}
}

// kittyBlendVector spells out the arithmetic kittySrcOver implements.
func kittyBlendVector(dst, src [4]byte) [4]byte {
	out := [4]byte{}
	sa := uint32(src[3])
	da := uint32(dst[3])
	outA := sa + da*(255-sa)/255
	for i := range 3 {
		c := uint32(src[i])*sa + uint32(dst[i])*da*(255-sa)/255
		out[i] = uint8((c + outA/2) / outA)
	}
	out[3] = uint8(outA)
	return out
}

// TestKittyFrameAppendCompose pins a=f append/compose; never display.
func TestKittyFrameAppendCompose(t *testing.T) {
	term := newTerm(4, 8, 10)
	root := kittyAnimStore(t, term, 5, 2, 2, kittyRootPattern)
	if term.gfxLedgerTotal() != len(root) {
		t.Fatalf("ledger %d, want the bare store %d", term.gfxLedgerTotal(), len(root))
	}

	rsp := kittySendFrame(t, term, "i=5,f=32,s=1,v=1,x=1,y=1", kittyAnimRGBA(1, 1, func(int, int) [4]byte {
		return [4]byte{255, 255, 255, 255} // opaque white
	}))
	if got, want := rsp, "\x1b_Gi=5,r=2;OK\x1b\\"; got != want {
		t.Fatalf("a=f response=%q, want %q", got, want)
	}

	anim, ok := term.kittyAnimations[5]
	if !ok {
		t.Fatal("a=f did not create the animation")
	}
	if anim.frameCount() != 2 || len(anim.frames) != 1 {
		t.Fatalf("frameCount=%d frames=%d, want 2/1", anim.frameCount(), len(anim.frames))
	}
	if anim.frames[0].gapMS != 40 {
		t.Fatalf("new frame gap=%d, want the 40ms default", anim.frames[0].gapMS)
	}
	// c= omitted = no base frame; canvas is the Y= fill, not the root.
	want := make([]byte, len(root))
	copy(want[(1*2+1)*4:], []byte{255, 255, 255, 255})
	if !bytes.Equal(anim.frames[0].data, want) {
		t.Fatalf("composed frame=%X, want %X (c omitted = background-fill canvas)", anim.frames[0].data, want)
	}
	// Display buffer untouched; new frames never change displayed pixels.
	if !bytes.Equal(anim.rootPixels, kittyAnimStoredPixels(t, term, 5)) {
		t.Fatal("root copy drifted from the stored image")
	}
	// The frame bytes entered the shared ledger: image + root copy + frame.
	if term.gfxLedgerTotal() != len(root)*2+len(anim.frames[0].data) {
		t.Fatalf("ledger=%d, want image+root+frame=%d", term.gfxLedgerTotal(), len(root)*2+len(anim.frames[0].data))
	}
}

// TestKittyFrameCanvasFillAndBlend pins Y= fill + X= compose per pixel.
func TestKittyFrameCanvasFillAndBlend(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimStore(t, term, 6, 2, 1, func(x, y int) [4]byte {
		_ = y
		if x == 0 {
			return [4]byte{0, 0, 255, 255} // opaque blue (must NOT be read below)
		}
		return [4]byte{0, 0, 0, 0} // transparent black
	})

	// Canvas starts as packed Y= fill; translucent delta blends at (0,0).
	rsp := kittySendFrame(t, term, "i=6,f=32,s=1,v=1,x=0,y=0,Y=4278190335",
		kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{0, 0, 0, 128} }))
	if got, want := rsp, "\x1b_Gi=6,r=2;OK\x1b\\"; got != want {
		t.Fatalf("fill+blend response=%q, want %q", got, want)
	}
	canvas := term.kittyAnimations[6].frames[0].data
	if want := []byte{127, 0, 0, 255, 255, 0, 0, 255}; !bytes.Equal(canvas, want) {
		t.Fatalf("filled canvas=%X, want %X (Y fill blended at (0,0), pure fill at (1,0))", canvas, want)
	}

	// c=1: canvas = root; blend (X omitted) vs overwrite (X=1) differ.
	rootPx := [4]byte{10, 20, 30, 40}
	blend := kittyBlendVector(rootPx, [4]byte{255, 255, 255, 128})

	term2 := newTerm(4, 8, 10)
	kittyAnimStore(t, term2, 7, 1, 1, func(int, int) [4]byte { return rootPx })
	kittySendFrame(t, term2, "i=7,f=32,s=1,v=1,x=0,y=0,c=1", kittyAnimRGBA(1, 1, func(int, int) [4]byte {
		return [4]byte{255, 255, 255, 128}
	}))
	if got2 := term2.kittyAnimations[7].frames[0].data; !bytes.Equal(got2, blend[:]) {
		t.Fatalf("blend-over-base pixel=%X, want %X", got2, blend[:])
	}

	term3 := newTerm(4, 8, 10)
	kittyAnimStore(t, term3, 7, 1, 1, func(int, int) [4]byte { return rootPx })
	kittySendFrame(t, term3, "i=7,f=32,s=1,v=1,x=0,y=0,c=1,X=1", kittyAnimRGBA(1, 1, func(int, int) [4]byte {
		return [4]byte{255, 255, 255, 128}
	}))
	if got3 := term3.kittyAnimations[7].frames[0].data; !bytes.Equal(got3, []byte{255, 255, 255, 128}) {
		t.Fatalf("overwrite pixel=%X, want the exact source", got3)
	}

	// x/y clip what runs off the canvas; a=f does not validate the offsets.
	term4 := newTerm(4, 8, 10)
	kittyAnimStore(t, term4, 8, 2, 2, kittyRootPattern)
	kittySendFrame(t, term4, "i=8,f=32,s=2,v=2,x=1,y=1,X=1", kittyAnimRGBA(2, 2, func(x, y int) [4]byte {
		return [4]byte{9, 9, 77, 255}
	}))
	// Only the (1,1) corner fits; rest keeps the transparent background.
	if got := term4.kittyAnimations[8].frames[0].data[12:16]; !bytes.Equal(got, []byte{9, 9, 77, 255}) {
		t.Fatalf("clipped corner pixel=%X, want 09094dff", got)
	}
	if !bytes.Equal(term4.kittyAnimations[8].frames[0].data[:12], make([]byte, 12)) {
		t.Fatal("clipped compose disturbed pixels outside the canvas")
	}
}

// TestKittySrcOverVectors pins blends on ghostty rgbaSrcOver vectors.
func TestKittySrcOverVectors(t *testing.T) {
	cases := []struct{ dst, src, want [4]byte }{
		{[4]byte{0, 0, 0, 255}, [4]byte{255, 255, 255, 128}, [4]byte{128, 128, 128, 255}},
		{[4]byte{10, 20, 30, 40}, [4]byte{100, 110, 120, 255}, [4]byte{100, 110, 120, 255}},
		{[4]byte{10, 20, 30, 40}, [4]byte{100, 110, 120, 0}, [4]byte{10, 20, 30, 40}},
		{[4]byte{0, 0, 0, 0}, [4]byte{200, 100, 50, 128}, [4]byte{200, 100, 50, 128}},
	}
	for i, c := range cases {
		dst := append([]byte(nil), c.dst[:]...)
		kittySrcOver(dst, c.src[:])
		if want := c.want[:]; !bytes.Equal(dst, want) {
			t.Fatalf("case %d: got %X, want %X", i, dst, want)
		}
	}
	// A half-alpha pair matches the modeled arithmetic.
	dst := [4]byte{0, 255, 0, 128}
	got := append([]byte(nil), dst[:]...)
	kittySrcOver(got, []byte{255, 0, 0, 128})
	if want := kittyBlendVector(dst, [4]byte{255, 0, 0, 128}); !bytes.Equal(got, want[:]) {
		t.Fatalf("half-alpha pair: got %X, want %X", got, want[:])
	}
}

// TestKittyFrameGapAndEditSemantics pins z= gap + r= append-vs-edit.
func TestKittyFrameGapAndEditSemantics(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimStore(t, term, 9, 1, 1, nil)
	one := func(v byte) []byte {
		return kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{v, v, v, 255} })
	}

	// Appends: z omitted or explicit z=0 = 40ms default; z=-1 = gapless.
	kittySendFrame(t, term, "i=9,f=32,s=1,v=1,x=0,y=0", one(10))
	kittySendFrame(t, term, "i=9,f=32,s=1,v=1,x=0,y=0,z=250", one(20))
	kittySendFrame(t, term, "i=9,f=32,s=1,v=1,x=0,y=0,z=0", one(25))
	rsp := kittySendFrame(t, term, "i=9,f=32,s=1,v=1,x=0,y=0,z=-1", one(30))
	if got, want := rsp, "\x1b_Gi=9,r=5;OK\x1b\\"; got != want {
		t.Fatalf("fourth append response=%q, want %q", got, want)
	}
	if got := term.kittyAnimations[9].frames[2].gapMS; got != 40 {
		t.Fatalf("explicit z=0 create gap=%d, want the 40ms default", got)
	}
	anim := term.kittyAnimations[9] // anim.frames[i] is protocol frame i+2
	if anim.frames[0].gapMS != 40 || anim.frames[1].gapMS != 250 || anim.frames[3].gapMS != 0 {
		t.Fatalf("gaps=%v, want 40/250/*0 (default, named, …, gapless)", []uint32{
			anim.frames[0].gapMS, anim.frames[1].gapMS, anim.frames[3].gapMS})
	}

	// Edits: r=2 z=100 rewrites; r=2 without z keeps; out-of-range appends.
	kittySendFrame(t, term, "i=9,f=32,s=1,v=1,x=0,y=0,r=2,z=100", one(41))
	if anim.frames[0].gapMS != 100 {
		t.Fatalf("edited gap=%d, want 100", anim.frames[0].gapMS)
	}
	kittySendFrame(t, term, "i=9,f=32,s=1,v=1,x=0,y=0,r=2", one(42))
	if anim.frames[0].gapMS != 100 {
		t.Fatalf("z-less edit reset the gap to %d, want it kept at 100", anim.frames[0].gapMS)
	}
	rsp = kittySendFrame(t, term, "i=9,f=32,s=1,v=1,x=0,y=0,r=99", one(50))
	if got, want := rsp, "\x1b_Gi=9,r=6;OK\x1b\\"; got != want {
		t.Fatalf("out-of-range r response=%q, want %q", got, want)
	}
	if anim.frameCount() != 6 || len(anim.frames) != 5 {
		t.Fatalf("frameCount=%d frames=%d, want 6/5", anim.frameCount(), len(anim.frames))
	}
}

// TestKittyFrameErrors pins the error replies and their r= echo rules.
func TestKittyFrameErrors(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimStore(t, term, 1, 2, 2, nil)
	one := kittyAnimRGBA(3, 2, func(int, int) [4]byte { return [4]byte{1, 2, 3, 4} })

	cases := []struct {
		name    string
		control string
		want    string
	}{
		{"unknown image", "i=99,f=32,s=1,v=1,x=0,y=0", "\x1b_Gi=99;ENOENT: image not found\x1b\\"},
		{"unknown image echoes r", "i=99,f=32,s=1,v=1,x=0,y=0,r=7", "\x1b_Gi=99,r=7;ENOENT: image not found\x1b\\"},
		{"no identifiers", "f=32,s=1,v=1,x=0,y=0", ""}, // nothing to echo
		{"frame exceeds image", "i=1,f=32,s=3,v=2,x=0,y=0,r=7", "\x1b_Gi=1,r=7;EINVAL: frame dimensions exceed image\x1b\\"},
		{"base frame missing", "i=1,f=32,s=1,v=1,x=0,y=0,c=9", "\x1b_Gi=1;EINVAL: base frame not found\x1b\\"},
		{"dimensions required", "i=1,f=32,x=0,y=0", "\x1b_Gi=1;EINVAL: dimensions required\x1b\\"},
		{"i/I mutual exclusion", "i=1,I=1,f=32,s=1,v=1", "\x1b_Gi=1,I=1;EINVAL: image ID and number are mutually exclusive\x1b\\"},
	}
	for _, c := range cases {
		rsp, ok := kittyAnimFrameRaw(term, c.control, one)
		if !ok {
			t.Errorf("%s: ok=false (silently dropped)", c.name)
			continue
		}
		if rsp != c.want {
			t.Errorf("%s: response=%q, want %q", c.name, rsp, c.want)
		}
	}
	if anim := term.kittyAnimations[1]; anim != nil {
		t.Fatalf("a failed a=f left animation state behind (P3-1): %+v", anim)
	}
	if term.gfxLedgerTotal() != 16 {
		t.Fatalf("ledger after failures=%d, want the bare store 16", term.gfxLedgerTotal())
	}

	// Malformed base64 is answered before the action switch; no r= echo.
	if rsp, ok := term.parseKittyAPC([]byte("Ga=f,i=1,f=32,s=1,v=1,x=0,y=0;????")); !ok || rsp.response != "\x1b_Gi=1;EINVAL: base64 decode failed\x1b\\" {
		t.Fatalf("bad-base64 reply=%q ok=%t", rsp.response, ok)
	}

	// I= resolves the image; the reply echoes id + the client number.
	term2 := newTerm(4, 8, 10)
	sendKittyAPC(term2, "a=t,I=300,f=32,s=1,v=1;"+base64.StdEncoding.EncodeToString(one))
	var numID uint32
	for id := range term2.kittyImages {
		numID = id
	}
	rsp := kittySendFrame(t, term2, "I=300,f=32,s=1,v=1,x=0,y=0", one)
	if got, want := rsp, fmt.Sprintf("\x1b_Gi=%d,I=300,r=2;OK\x1b\\", numID); got != want {
		t.Fatalf("I=-addressed reply=%q, want %q", got, want)
	}
}

// TestKittyFrameChunked pins chunked a=f: stash, append, stitch, o=z.
func TestKittyFrameChunked(t *testing.T) {
	term := newTerm(4, 8, 10)
	root := kittyAnimStore(t, term, 11, 2, 1, func(x, y int) [4]byte {
		if x == 0 {
			return [4]byte{0, 0, 255, 255}
		}
		return [4]byte{0, 0, 0, 0}
	})

	// The delta body: zlib of 2 opaque white pixels, chunked in three.
	delta := kittyAnimRGBA(2, 1, func(int, int) [4]byte { return [4]byte{255, 255, 255, 255} })
	b64 := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, delta))
	split1 := (len(b64) / 3) &^ 3
	split2 := (2 * len(b64) / 3) &^ 3

	first := "Ga=f,i=11,f=32,s=2,v=1,x=0,y=0,o=z,m=1;" + b64[:split1]
	cont := "Gi=11,m=1;" + b64[split1:split2]
	final := "Gi=11,m=0;" + b64[split2:]

	for _, chk := range []string{first, cont} {
		rsp, ok := term.parseKittyAPC([]byte(chk))
		if !ok {
			t.Fatalf("chunk %q parsed false", chk)
		}
		if rsp.response != "" || rsp.graphicData != nil {
			t.Fatalf("chunk ack not silent: %+v", rsp)
		}
	}
	rsp, ok := term.parseKittyAPC([]byte(final))
	if !ok {
		t.Fatal("final chunk parsed false")
	}
	if got, want := rsp.response, "\x1b_Gi=11,r=2;OK\x1b\\"; got != want {
		t.Fatalf("stitched a=f reply=%q, want %q (action + x/y keys must survive the stitch)", got, want)
	}
	anim, ok := term.kittyAnimations[11]
	if !ok || anim.frameCount() != 2 {
		t.Fatalf("stitched frame did not land: anim=%+v", term.kittyAnimations[11])
	}
	want := append([]byte(nil), root...)
	copy(want, delta)
	if !bytes.Equal(anim.frames[0].data, want) {
		t.Fatalf("composed chunked frame=%X, want %X (both pixels overlaid)", anim.frames[0].data, want)
	}
	if len(term.kittyChunked) != 0 || term.kittyCurrentChunkKey != 0 {
		t.Fatalf("chunk state left: %d key=%d", len(term.kittyChunked), term.kittyCurrentChunkKey)
	}
}

// TestKittyComposeRects pins a=c rects, blend vs overwrite, errors.
func TestKittyComposeRects(t *testing.T) {
	term := newTerm(4, 8, 10)
	rootPx := func(x int) [4]byte { return [4]byte{byte(200 - 50*x), 0, byte(50 * x), 255} }
	root := kittyAnimStore(t, term, 21, 3, 1, func(x, y int) [4]byte { return rootPx(x) })
	// Frame 2: full-size; (0,0) translucent white, the rest transparent.
	kittySendFrame(t, term, "i=21,f=32,s=3,v=1,x=0,y=0", kittyAnimRGBA(3, 1, func(x, y int) [4]byte {
		if x == 0 {
			return [4]byte{255, 255, 255, 128}
		}
		return [4]byte{}
	}))
	anim, ok := term.kittyAnimations[21]
	if !ok || len(anim.frames) != 1 {
		t.Fatal("setup: frame 2 did not land")
	}
	frame2 := append([]byte(nil), anim.frames[0].data...)

	// Compose frame 2 pixel onto root (blend); dest = displayed frame.
	txBefore := term.kittyImages[21].TransmitTime
	sr := sendKittyAPCWithReply(t, term, "a=c,i=21,c=1,r=2,x=1,y=0,w=1,h=1,X=0,Y=0")
	if want := "\x1b_Gi=21;OK\x1b\\"; sr != want {
		t.Fatalf("a=c reply=%q, want %q", sr, want)
	}
	wantPx := kittyBlendVector(rootPx(1), [4]byte{255, 255, 255, 128})
	gotRoot := anim.frameData(1)
	if gotPx := gotRoot[4:8]; !bytes.Equal(gotPx, wantPx[:]) {
		t.Fatalf("composed root pixel=%X, want %X", gotPx, wantPx[:])
	}
	landed := kittyAnimStoredPixels(t, term, 21)
	if !bytes.Equal(landed, gotRoot) {
		t.Fatalf("display pixels after a=c dest=1: %X, want the composed root %X", landed, gotRoot)
	}
	if bytes.Equal(landed, root) {
		t.Fatal("display did not change after composing into the displayed root")
	}
	if &landed[0] == &gotRoot[0] {
		t.Fatal("landed display pixels alias the animation-owned root buffer")
	}
	if !term.kittyImages[21].TransmitTime.After(txBefore) {
		t.Fatal("a=c display landing did not strictly advance TransmitTime")
	}

	// Compose onto a non-displayed frame: frame changes, store does not.
	before := append([]byte(nil), kittyAnimStoredPixels(t, term, 21)...)
	beforeTx := term.kittyImages[21].TransmitTime
	sendKittyAPC(term, "a=c,i=21,c=2,r=1,x=0,y=0,w=2,h=1,X=0,Y=0")
	if bytes.Equal(anim.frames[0].data[:8], frame2[:8]) {
		t.Fatal("a=c dest=2 did not mutate its target frame")
	}
	if !bytes.Equal(kittyAnimStoredPixels(t, term, 21), before) {
		t.Fatal("a=c onto a non-displayed frame leaked into the display buffer")
	}
	if !term.kittyImages[21].TransmitTime.Equal(beforeTx) {
		t.Fatal("a=c onto a non-displayed frame bumped TransmitTime (a spurious re-upload)")
	}

	// CURRENT (0,0): the dest=2 blend already made it opaque {200,0,0,255}.
	sendKittyAPC(term, "a=c,i=21,c=1,r=2,x=2,y=0,w=1,h=1,X=0,Y=0,C=1")
	if got := anim.frameData(1)[8:12]; !bytes.Equal(got, []byte{200, 0, 0, 255}) {
		t.Fatalf("overwrite compose=%X, want the (already-blended) source pixel", got)
	}

	errCases := []struct {
		name    string
		control string
		want    string
	}{
		{"source frame missing", "a=c,i=21,c=1,r=9", "\x1b_Gi=21;ENOENT: source frame not found\x1b\\"},
		{"dest frame missing", "a=c,i=21,c=9,r=1", "\x1b_Gi=21;ENOENT: destination frame not found\x1b\\"},
		{"dest rect out of bounds", "a=c,i=21,c=1,r=1,x=2,y=0,w=2,h=1,X=0,Y=0", "\x1b_Gi=21;EINVAL: destination rectangle out of bounds\x1b\\"},
		{"src rect out of bounds", "a=c,i=21,c=1,r=1,x=0,y=0,w=2,h=1,X=2,Y=0", "\x1b_Gi=21;EINVAL: source rectangle out of bounds\x1b\\"},
		{"same-frame overlap", "a=c,i=21,c=1,r=1,x=0,y=0,w=2,h=1,X=1,Y=0", "\x1b_Gi=21;EINVAL: source and destination rectangles overlap\x1b\\"},
		{"unknown image", "a=c,i=99,c=1,r=1", "\x1b_Gi=99;ENOENT: image not found\x1b\\"},
		{"no identifiers", "a=c,c=1,r=1", ""},
	}
	for _, c := range errCases {
		if sr := sendKittyAPCWithReply(t, term, c.control); sr != c.want {
			t.Errorf("%s: response=%q, want %q", c.name, sr, c.want)
		}
	}

	// a=c with w/h omitted = the full image rectangle.
	sendKittyAPC(term, "a=c,i=21,c=2,r=1")
	anim2 := term.kittyAnimations[21]
	if !bytes.Equal(anim2.frameData(2), anim2.frameData(1)) {
		t.Fatalf("whole-default rect compose mismatch: dest=%X src=%X",
			anim2.frameData(2), anim2.frameData(1))
	}

	// Same-frame disjoint shift: one pixel moved from (2,0) to (0,0).
	term2 := newTerm(4, 8, 10)
	kittyAnimStore(t, term2, 22, 3, 1, func(x, y int) [4]byte {
		return [4]byte{byte(10 + 10*x), 0, 0, 255}
	})
	sendKittyAPC(term2, "a=c,i=22,c=1,r=1,x=0,y=0,w=1,h=1,X=2,Y=0")
	// Animation-less a=c composes and lands without creating animation state.
	if anim := term2.kittyAnimations[22]; anim != nil {
		t.Fatalf("animation-less a=c invented state: %+v", anim)
	}
	if got := kittyAnimStoredPixels(t, term2, 22)[0:4]; !bytes.Equal(got, []byte{30, 0, 0, 255}) {
		t.Fatalf("shift copy=%X, want 1e0000ff", got)
	}
	if term2.gfxLedgerTotal() != 12 {
		t.Fatalf("animation-less a=c ledger=%d, want the unchanged store 12", term2.gfxLedgerTotal())
	}
}

// TestKittyAnimateControl pins a=a playback, gaps, landing, loops.
func TestKittyAnimateControl(t *testing.T) {
	term := newTerm(4, 8, 10)
	root := kittyAnimStore(t, term, 31, 2, 1, func(x, y int) [4]byte {
		return [4]byte{byte(50 * (x + 1)), 0, 0, 255}
	})
	// Frame 2: opaque black canvas (Y=255) fully overwritten by a zero delta.
	kittySendFrame(t, term, "i=31,f=32,s=2,v=1,x=0,y=0,X=1,Y=255", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{}
	}))
	anim := term.kittyAnimations[31]
	if anim.state != kittyAnimStopped {
		t.Fatal("a fresh animation must start stopped")
	}

	if sr := sendKittyAPCWithReply(t, term, "a=a,i=31,s=3"); sr != "" {
		t.Fatalf("a=a success replied %q — control never responds", sr)
	}
	if anim.state != kittyAnimRun {
		t.Fatalf("state=%d, want run (s=3)", anim.state)
	}
	sendKittyAPC(term, "a=a,i=31,s=9") // unknown: state untouched (kitty posture)
	if anim.state != kittyAnimRun {
		t.Fatalf("unknown s=9 changed the state to %d", anim.state)
	}
	anim.currentLoop = 7 // any state change resets the loop counter
	sendKittyAPC(term, "a=a,i=31,s=2")
	if anim.state != kittyAnimRunWait || anim.currentLoop != 0 {
		t.Fatalf("s=2: state=%d loop=%d, want run_wait/0", anim.state, anim.currentLoop)
	}
	sendKittyAPC(term, "a=a,i=31,s=1")
	if anim.state != kittyAnimStopped || anim.currentLoop != 0 {
		t.Fatalf("s=1: state=%d loop=%d, want stopped/0", anim.state, anim.currentLoop)
	}

	sendKittyAPC(term, "a=a,i=31,r=1,z=100")
	if got := anim.rootGapMS; got != 100 {
		t.Fatalf("root gap=%d, want 100 (a=a r=1 z=100)", got)
	}
	sendKittyAPC(term, "a=a,i=31,r=2,z=-1")
	if got := anim.frames[0].gapMS; got != 0 {
		t.Fatalf("negative z gap=%d, want 0 (gapless)", got)
	}
	sendKittyAPC(term, "a=a,i=31,r=2,z=0")
	if got := anim.frames[0].gapMS; got != 0 {
		t.Fatalf("z=0 reset a gap to %d — zero means ignored", got)
	}
	sendKittyAPC(term, "a=a,i=31,r=9,z=200")
	if got := anim.frames[0].gapMS; got != 0 {
		t.Fatalf("out-of-range r= applied a gap (%d)", got)
	}
	anim.rootGapMS = 0 // reset for the restore check below

	// c= display landing: root, frame 2, root; check pixels + damage.
	term.ConsumeFullDamage() // clear whatever earlier setup set
	txRoot := term.kittyImages[31].TransmitTime
	sendKittyAPC(term, "a=a,i=31,c=2")
	if anim.currentIdx != 1 {
		t.Fatalf("currentIdx=%d, want 1", anim.currentIdx)
	}
	landed := kittyAnimStoredPixels(t, term, 31)
	if want := anim.frameData(2); !bytes.Equal(landed, want) {
		t.Fatalf("landed pixels=%X, want frame 2 %X", landed, want)
	}
	if &landed[0] == &anim.frames[0].data[0] {
		t.Fatal("display aliases the animation frame buffer (in-place mutation risk)")
	}
	if !term.kittyImages[31].TransmitTime.After(txRoot) {
		t.Fatal("c= landing did not strictly advance TransmitTime")
	}
	if !term.ConsumeFullDamage() {
		t.Fatal("c= landing did not mark full damage")
	}

	sendKittyAPC(term, "a=a,i=31,c=1")
	if anim.currentIdx != 0 {
		t.Fatalf("currentIdx after c=1 = %d, want 0", anim.currentIdx)
	}
	if got := kittyAnimStoredPixels(t, term, 31); !bytes.Equal(got, root) {
		t.Fatalf("restore-to-root pixels=%X, want the untouched root %X", got, root)
	}

	sendKittyAPC(term, "a=a,i=31,v=1")
	if anim.maxLoops != 0 {
		t.Fatalf("v=1 maxLoops=%d, want 0 (forever)", anim.maxLoops)
	}
	sendKittyAPC(term, "a=a,i=31,v=5")
	if anim.maxLoops != 4 {
		t.Fatalf("v=5 maxLoops=%d, want 4 (n-1 loops)", anim.maxLoops)
	}
	sendKittyAPC(term, "a=a,i=31,v=0")
	if anim.maxLoops != 4 {
		t.Fatalf("v=0 reset maxLoops to %d — zero is ignored", anim.maxLoops)
	}

	term.ConsumeFullDamage()
	txNow := term.kittyImages[31].TransmitTime
	sendKittyAPC(term, "a=a,i=31,c=9,r=9")
	if anim.currentIdx != 0 || !term.kittyImages[31].TransmitTime.Equal(txNow) {
		t.Fatalf("out-of-range c=9/r=9 mutated state: idx=%d", anim.currentIdx)
	}
	if term.ConsumeFullDamage() {
		t.Fatal("out-of-range c=9/r=9 marked damage")
	}

	if sr := sendKittyAPCWithReply(t, term, "a=a,i=99,s=3"); sr != "\x1b_Gi=99;ENOENT: image not found\x1b\\" {
		t.Fatalf("unknown-image a=a reply=%q", sr)
	}
	if sr := sendKittyAPCWithReply(t, term, "a=a,s=3"); sr != "" {
		t.Fatalf("no-id a=a reply=%q, want silent (nothing to address)", sr)
	}
	if sr := sendKittyAPCWithReply(t, term, "a=a,i=31,I=31,s=3"); !strings.Contains(sr, "mutually exclusive") {
		t.Fatalf("a=a i/I reply=%q, want the mutual-exclusion EINVAL", sr)
	}
}

// TestKittyAnimationLedger pins the ledger: frames join image charge.
func TestKittyAnimationLedger(t *testing.T) {
	term := newTerm(4, 8, 10)
	root := kittyAnimStore(t, term, 41, 2, 2, nil)
	if got := term.gfxLedgerTotal(); got != len(root) {
		t.Fatalf("ledger after store=%d, want %d", got, len(root))
	}
	kittySendFrame(t, term, "i=41,f=32,s=1,v=1,x=0,y=0", kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{9, 9, 9, 255} }))
	anim := term.kittyAnimations[41]
	wantLedger := len(root) + anim.ledgerBytes()
	if got := term.gfxLedgerTotal(); got != wantLedger {
		t.Fatalf("ledger after a=f=%d, want store+anim=%d", got, wantLedger)
	}
	if anim.ledgerBytes() != 2*len(root) {
		t.Fatalf("anim ledger=%d, want root+frame=2×%d", anim.ledgerBytes(), len(root))
	}

	sendKittyAPC(term, "a=d,d=i,i=41")
	if _, ok := term.kittyAnimations[41]; ok {
		t.Fatal("a=d,i=41 left the animation registered")
	}
	if term.gfxLedgerTotal() != 0 {
		t.Fatalf("ledger after delete=%d, want 0", term.gfxLedgerTotal())
	}
	if len(term.kittyImages) != 0 {
		t.Fatal("a=d,i=41 left the image stored")
	}
}

// TestKittyAnimationEviction pins the frame-flood cap + ENOSPC rollback.
func TestKittyAnimationEviction(t *testing.T) {
	term := newTerm(4, 8, 10)
	const frame16MB = 2000 * 2000 * 4 // 16MB per frame of image 1

	// Image 1: 2000×2000 (16MB) — its frames drive the ledger.
	term.storeKittyImage(1, 0, graphics.GraphicData{Width: 2000, Height: 2000, Pixels: make([]byte, frame16MB)}, false)
	// Image 2: a 100MB bystander the flood must shed to keep appending.
	term.storeKittyImage(2, 0, graphics.GraphicData{Width: 1, Height: 1, Pixels: make([]byte, 100<<20)}, false)

	delta := kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{7, 7, 7, 255} })
	evicted, enospc, frames := false, false, 0
	for i := 0; i < 25 && !enospc; i++ {
		rsp := kittySendFrame(t, term, "i=1,f=32,s=1,v=1,x=0,y=0", delta)
		if strings.Contains(rsp, "ENOSPC") {
			enospc = true
			continue
		}
		if want := fmt.Sprintf("\x1b_Gi=1,r=%d;OK\x1b\\", i+2); rsp != want {
			t.Fatalf("append %d reply=%q, want %q", i, rsp, want)
		}
		frames++
		if _, ok := term.kittyImages[2]; !ok {
			evicted = true
		}
	}
	if !enospc {
		t.Fatalf("frame flood (ledger=%d) never hit the hard cap", term.gfxLedgerTotal())
	}
	if !evicted {
		t.Fatal("the bystander was never shed for frame bytes")
	}
	if _, ok := term.kittyAnimations[2]; ok {
		t.Fatal("the shed image's animation survived")
	}
	// The failed attempt charged nothing; stored frames are intact.
	anim, ok := term.kittyAnimations[1]
	if !ok || anim.frameCount() != uint32(frames)+1 {
		t.Fatalf("frames after ENOSPC=%d, want the %d that landed intact", anim.frameCount(), frames)
	}
	if got := anim.frames[0].data; !bytes.Equal(got[:4], []byte{7, 7, 7, 255}) {
		t.Fatalf("stored frame 2's pixels damaged by the failed append: %X", got[:4])
	}
	if term.gfxLedgerTotal() != (frames+2)*frame16MB {
		t.Fatalf("ledger=%d, want exactly image+root+%d frames=%d (nothing leaked from the failed attempt)",
			term.gfxLedgerTotal(), frames, (frames+2)*frame16MB)
	}
	if term.gfxLedgerTotal() > kittyStoreCapBytes {
		t.Fatalf("ledger %d left above the cap after ENOSPC", term.gfxLedgerTotal())
	}
}

// TestKittyAnimationEnsureENOSPC pins ENOSPC on root copy + rollback.
func TestKittyAnimationEnsureENOSPC(t *testing.T) {
	term := newTerm(4, 8, 10)
	// 200MB store: store+root exceeds the 256MB cap; anim never attaches.
	term.storeKittyImage(1, 0, graphics.GraphicData{Width: 100, Height: 100, Pixels: make([]byte, 200<<20)}, false)
	before := term.gfxLedgerTotal()

	sr := sendKittyAPCWithReply(t, term, "a=a,i=1,s=3")
	if want := "\x1b_Gi=1;ENOSPC: animation frame storage full\x1b\\"; sr != want {
		t.Fatalf("ensure-ENOSPC a=a reply=%q, want %q", sr, want)
	}
	fb := kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{1, 1, 1, 255} })
	if rsp, ok := kittyAnimFrameRaw(term, "i=1,f=32,s=1,v=1,x=0,y=0", fb); !ok || rsp != "\x1b_Gi=1;ENOSPC: animation frame storage full\x1b\\" {
		t.Fatalf("ensure-ENOSPC a=f reply=%q ok=%t", rsp, ok)
	}
	if _, ok := term.kittyAnimations[1]; ok {
		t.Fatal("ENOSPC left the fresh animation registered (residue)")
	}
	if term.gfxLedgerTotal() != before {
		t.Fatalf("ledger=%d, want the pre-attempt %d (root copy rolled back)", term.gfxLedgerTotal(), before)
	}
	// A pre-existing animation survives a failed append (no rollback).
	term2 := newTerm(4, 8, 10)
	term2.storeKittyImage(2, 0, graphics.GraphicData{Width: 2000, Height: 2000, Pixels: make([]byte, 120<<20)}, false)
	delta2 := kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{5, 5, 5, 255} })
	if rsp := kittySendFrame(t, term2, "i=2,f=32,s=1,v=1,x=0,y=0", delta2); !strings.Contains(rsp, ";OK") {
		t.Fatalf("first append on the 120MB image failed: %q", rsp)
	}
	ledger2 := term2.gfxLedgerTotal()
	if rsp, ok := kittyAnimFrameRaw(term2, "i=2,f=32,s=1,v=1,x=0,y=0", delta2); !ok || !strings.Contains(rsp, "ENOSPC") {
		t.Fatalf("second append reply=%q, want ENOSPC", rsp)
	}
	anim2, ok := term2.kittyAnimations[2]
	if !ok || anim2.frameCount() != 2 {
		t.Fatalf("pre-existing animation lost/damaged by a failed append: %+v", anim2)
	}
	if term2.gfxLedgerTotal() != ledger2 {
		t.Fatalf("failed append charged %d bytes", term2.gfxLedgerTotal()-ledger2)
	}
}

// TestKittyAnimationSweeps pins the RIS / d=A sweeps of the store.
func TestKittyAnimationSweeps(t *testing.T) {
	setup := func(t *testing.T) *Crosswords {
		t.Helper()
		term := newTerm(4, 8, 10)
		kittyAnimStore(t, term, 51, 1, 1, nil)
		kittySendFrame(t, term, "i=51,f=32,s=1,v=1,x=0,y=0", kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{3, 3, 3, 255} }))
		if _, ok := term.kittyAnimations[51]; !ok {
			t.Fatal("setup: animation not created")
		}
		return term
	}

	// RIS hard reset.
	term := setup(t)
	term.ClearGraphicsStore()
	if term.kittyAnimations != nil || term.gfxLedgerTotal() != 0 {
		t.Fatalf("RIS left animations: map=%v ledger=%d", term.kittyAnimations, term.gfxLedgerTotal())
	}

	// d=A wipes the store (animations with it); d=i covered elsewhere.
	term = setup(t)
	sendKittyAPC(term, "a=d,d=A")
	if term.kittyAnimations != nil {
		t.Fatal("d=A left animations registered")
	}

	// d=A with nothing stored stays harmless.
	term2 := newTerm(4, 8, 10)
	sendKittyAPC(term2, "a=d,d=A")
	if term2.kittyAnimations != nil {
		t.Fatal("d=A on an empty store invented an animation map")
	}
}

// TestKittyRetransmitResetsAnimation pins retransmit resetting the anim.
func TestKittyRetransmitResetsAnimation(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimStore(t, term, 61, 2, 1, func(int, int) [4]byte { return [4]byte{1, 2, 3, 255} })
	kittySendFrame(t, term, "i=61,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte { return [4]byte{9, 9, 9, 255} }))
	sendKittyAPC(term, "a=a,i=61,c=2")
	if _, ok := term.kittyAnimations[61]; !ok {
		t.Fatal("setup: animation missing")
	}
	txBefore := term.kittyImages[61].TransmitTime

	second := kittyAnimRGBA(2, 1, func(int, int) [4]byte { return [4]byte{5, 5, 5, 255} })
	sendKittyAPC(term, "a=t,i=61,f=32,s=2,v=1;"+base64.StdEncoding.EncodeToString(second))

	if _, ok := term.kittyAnimations[61]; ok {
		t.Fatal("retransmit left the old animation registered")
	}
	got := kittyAnimStoredPixels(t, term, 61)
	if !bytes.Equal(got, second) {
		t.Fatalf("display after retransmit=%X, want the fresh payload %X", got, second)
	}
	if !term.kittyImages[61].TransmitTime.After(txBefore) {
		t.Fatal("retransmit did not advance TransmitTime past the prior display landing")
	}
	if term.gfxLedgerTotal() != len(second) {
		t.Fatalf("ledger after retransmit=%d, want the new payload only (%d)", term.gfxLedgerTotal(), len(second))
	}

	// The next animation command re-ensures: fresh root, no frames.
	kittySendFrame(t, term, "i=61,f=32,s=1,v=1,x=0,y=0", kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{7, 8, 9, 255} }))
	anim, ok := term.kittyAnimations[61]
	if !ok || anim.frameCount() != 2 || !bytes.Equal(anim.rootPixels, second) {
		t.Fatalf("re-ensure after retransmit: root=%X frames=%d, want a fresh animation rooted at the new pixels",
			anim.rootPixels, len(anim.frames))
	}
}

// TestKittyAnimationQuiet pins the quiet ladder across the three arms.
func TestKittyAnimationQuiet(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimStore(t, term, 71, 1, 1, nil)
	one := kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{1, 1, 1, 255} })

	// q=1: successes silent, errors reply; q=2: all silent.
	if rsp, ok := kittyAnimFrameRaw(term, "i=71,q=1,f=32,s=1,v=1,x=0,y=0", one); !ok || rsp != "" {
		t.Fatalf("q=1 success echoed %q", rsp)
	}
	if rsp, ok := kittyAnimFrameRaw(term, "i=99,q=1,f=32,s=1,v=1,x=0,y=0", one); !ok || rsp != "\x1b_Gi=99;ENOENT: image not found\x1b\\" {
		t.Fatalf("q=1 error reply=%q", rsp)
	}
	if rsp, ok := kittyAnimFrameRaw(term, "i=71,q=2,f=32,s=1,v=1,x=0,y=0", one); !ok || rsp != "" {
		t.Fatalf("q=2 success echoed %q", rsp)
	}
	if rsp, ok := kittyAnimFrameRaw(term, "i=99,q=2,f=32,s=1,v=1,x=0,y=0", one); !ok || rsp != "" {
		t.Fatalf("q=2 error echoed %q", rsp)
	}
	if sr := sendKittyAPCWithReply(t, term, "a=c,i=71,c=1,r=1,q=2"); sr != "" {
		t.Fatalf("q=2 a=c echoed %q", sr)
	}
}

// TestKittyAnimTransmitKeysUnpolluted: anti-fork anchor for shared keys.
func TestKittyAnimTransmitKeysUnpolluted(t *testing.T) {
	var cmd kittyCommand
	parseKittyControlData(&cmd, []byte("a=t,c=3,r=4,z=-2,s=8,v=9,X=5,Y=6,C=1"))
	if cmd.columns != 3 || cmd.rows != 4 || cmd.zIndex != -2 || cmd.width != 8 || cmd.height != 9 ||
		cmd.cellXOffset != 5 || cmd.cellYOffset != 6 || cmd.cursorMove != 1 {
		t.Fatalf("transmit keys drifted: %+v", cmd)
	}
	if cmd.frameNumber != 0 || cmd.editFrame != 0 || cmd.frameGapMS != 0 || cmd.compMode != 0 ||
		cmd.compBG != 0 || cmd.animAction != 0 || cmd.animLoops != 0 {
		t.Fatalf("animation fields polluted by transmit keys: %+v", cmd)
	}

	var fc kittyCommand
	parseKittyControlData(&fc, []byte("a=f,c=2,r=3,z=-1,s=5,v=6,X=1,Y=4278190335"))
	if fc.frameNumber != 2 || fc.editFrame != 3 || fc.frameGapMS != -1 || fc.width != 5 || fc.height != 6 ||
		fc.compMode != 1 || fc.compBG != 4278190335 {
		t.Fatalf("a=f fork drifted: %+v", fc)
	}
	if fc.columns != 0 || fc.rows != 0 || fc.zIndex != 0 || fc.cellXOffset != 0 || fc.cellYOffset != 0 ||
		fc.cursorMove != 0 {
		t.Fatalf("a=f polluted the transmit fields: %+v", fc)
	}

	var cc kittyCommand
	parseKittyControlData(&cc, []byte("a=c,c=2,r=3,x=1,y=2,w=3,h=4,X=5,Y=6,C=1"))
	if cc.frameNumber != 2 || cc.editFrame != 3 || cc.sourceX != 1 || cc.sourceY != 2 ||
		cc.sourceWidth != 3 || cc.sourceHeight != 4 || cc.cellXOffset != 5 || cc.cellYOffset != 6 || cc.compMode != 1 {
		t.Fatalf("a=c fork drifted: %+v", cc)
	}

	var ac kittyCommand
	parseKittyControlData(&ac, []byte("a=a,s=3,r=2,z=7,c=1,v=2"))
	if ac.animAction != 3 || ac.editFrame != 2 || ac.frameGapMS != 7 || ac.frameNumber != 1 || ac.animLoops != 2 {
		t.Fatalf("a=a fork drifted: %+v", ac)
	}
	if ac.width != 0 || ac.height != 0 {
		t.Fatalf("a=a s/v leaked into width/height: %+v", ac)
	}

	// s=259 must not truncate into s=3; beyond-u8 values are ignored.
	var trunc kittyCommand
	parseKittyControlData(&trunc, []byte("a=a,s=259"))
	if trunc.animAction != 0 {
		t.Fatalf("s=259 truncated into animAction=%d", trunc.animAction)
	}
}

// TestKittyFrameBaseFrameAndDisplayEdit covers c=2 base + display edits.
func TestKittyFrameBaseFrameAndDisplayEdit(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimStore(t, term, 81, 1, 2, func(x, y int) [4]byte {
		return [4]byte{byte(20 * (x + 1)), 0, 0, 255} // two red-shade root pixels
	})
	one := func(v byte) []byte {
		return kittyAnimRGBA(1, 2, func(int, int) [4]byte { return [4]byte{v, v, v, 255} })
	}

	// Create frame 2 (a canvas of opaque 40-greys)…
	kittySendFrame(t, term, "i=81,f=32,s=1,v=2,x=0,y=0,X=1", one(40))
	// Base frame 3 off frame TWO (c=2): canvas starts as frame 2, not root.
	rsp := kittySendFrame(t, term, "i=81,f=32,s=1,v=2,x=0,y=0,c=2,X=1", one(90))
	if got, want := rsp, "\x1b_Gi=81,r=3;OK\x1b\\"; got != want {
		t.Fatalf("c=2 base reply=%q, want %q", got, want)
	}
	anim := term.kittyAnimations[81]
	if want := []byte{90, 90, 90, 255, 90, 90, 90, 255}; !bytes.Equal(anim.frames[1].data, want) {
		t.Fatalf("c=2 canvas=%X, want frame 2's pixels fully overwritten %X", anim.frames[1].data, want)
	}

	// Display frame 2, then edit it (a=f r=2); display must re-land.
	sendKittyAPC(term, "a=a,i=81,c=2")
	landedBefore := append([]byte(nil), kittyAnimStoredPixels(t, term, 81)...)
	kittySendFrame(t, term, "i=81,f=32,s=1,v=2,x=0,y=0,r=2,X=1", one(70))
	got := kittyAnimStoredPixels(t, term, 81)
	if want := []byte{70, 70, 70, 255, 70, 70, 70, 255}; !bytes.Equal(got, want) {
		t.Fatalf("display after r=2 edit=%X, want the edited frame %X (was %X)", got, want, landedBefore)
	}
	if &got[0] == &anim.frames[0].data[0] {
		t.Fatal("landed display aliases the edited frame buffer")
	}
}

// TestKittyFrameZOverflow pins strict i32 gap: overflow refuses EINVAL.
func TestKittyFrameZOverflow(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimStore(t, term, 91, 1, 1, nil)
	one := kittyAnimRGBA(1, 1, func(int, int) [4]byte { return [4]byte{1, 1, 1, 255} })

	for _, control := range []string{"i=91,f=32,s=1,v=1,x=0,y=0,z=4294967295", "i=91,f=32,s=1,v=1,x=0,y=0,z=-4294967295"} {
		if rsp, ok := kittyAnimFrameRaw(term, control, one); !ok || rsp != "\x1b_Gi=91;EINVAL: invalid data\x1b\\" {
			t.Fatalf("overflow %q: reply=%q ok=%t, want the EINVAL refusal", control, rsp, ok)
		}
	}
	if anim := term.kittyAnimations[91]; anim != nil {
		t.Fatalf("refused z created animation state: %+v", anim)
	}
	if len(term.kittyChunked) != 0 {
		t.Fatal("refused z stashed a chunk")
	}
	// In-range negatives still work (gapless), proving it was the overflow.
	if rsp := kittySendFrame(t, term, "i=91,f=32,s=1,v=1,x=0,y=0,z=-7", one); rsp != "\x1b_Gi=91,r=2;OK\x1b\\" {
		t.Fatalf("z=-7 reply=%q", rsp)
	}

	// a=t minus: z-index reading, wrap-around behavior unchanged.
	var cmd kittyCommand
	parseKittyControlData(&cmd, []byte("a=t,z=4294967295"))
	if cmd.zIndex != -1 || cmd.frameGapMS != 0 || cmd.parseError != "" {
		t.Fatalf("transmit z-index wrap drifted: zIndex=%d gap=%d err=%q", cmd.zIndex, cmd.frameGapMS, cmd.parseError)
	}
}

// TestKittyAnimationLandsInlinePlacement pins animation landing inline.
func TestKittyAnimationLandsInlinePlacement(t *testing.T) {
	term := newTerm(4, 8, 10)
	root := kittyAnimRGBA(2, 1, func(int, int) [4]byte { return [4]byte{1, 2, 3, 255} })
	// a=p with payload: transmit + direct inline placement at the cursor.
	sendKittyAPC(term, "a=p,i=95,f=32,s=2,v=1;"+base64.StdEncoding.EncodeToString(root))
	if len(term.graphics) != 1 {
		t.Fatalf("setup: %d inline placements, want 1", len(term.graphics))
	}
	oldEntry := term.graphics[0]
	oldPixels := oldEntry.Data.Pixels
	anchorCol, anchorRow := oldEntry.AnchorCol, oldEntry.AnchorRow

	// Frame 2 = opaque blue, appended then displayed.
	kittySendFrame(t, term, "i=95,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))
	sendKittyAPC(term, "a=a,i=95,c=2")

	if len(term.graphics) != 1 {
		t.Fatalf("landing changed the placement count: %d", len(term.graphics))
	}
	entry := term.graphics[0]
	if want := []byte{0, 0, 255, 255, 0, 0, 255, 255}; !bytes.Equal(entry.Data.Pixels, want) {
		t.Fatalf("inline entry pixels=%X, want the landed frame 2 %X", entry.Data.Pixels, want)
	}
	if &entry.Data.Pixels[0] == &oldPixels[0] {
		t.Fatal("inline entry reused the old pixel buffer in place")
	}
	if !bytes.Equal(oldPixels, root) {
		// The abandoned buffer must hold the old payload byte-for-byte.
		t.Fatalf("the abandoned old buffer was mutated: %X, want %X", oldPixels, root)
	}
	if entry.AnchorCol != anchorCol || entry.AnchorRow != anchorRow {
		t.Fatalf("landing moved the geometry: (%d,%d), want (%d,%d)", entry.AnchorCol, entry.AnchorRow, anchorCol, anchorRow)
	}
	if !term.graphics[0].Data.TransmitTime.Equal(term.kittyImages[95].TransmitTime) {
		t.Fatalf("inline stamp %v != store stamp %v — the two texture-key halves must agree",
			term.graphics[0].Data.TransmitTime, term.kittyImages[95].TransmitTime)
	}

	// The restore landing (a=a c=1) puts the ROOT pixels back into the entry.
	sendKittyAPC(term, "a=a,i=95,c=1")
	if !bytes.Equal(term.graphics[0].Data.Pixels, root) {
		t.Fatalf("restore landing left the inline entry with %X, want the root %X",
			term.graphics[0].Data.Pixels, root)
	}
}
