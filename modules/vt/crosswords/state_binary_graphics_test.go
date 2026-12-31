package crosswords

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

func binaryRoundTrip(t *testing.T, source *Crosswords) *Crosswords {
	t.Helper()
	blob, ok := source.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused graphics state")
	}
	dest := newTerm(source.grid.ScreenLines(), source.grid.Columns(), source.grid.MaxScrollLimit())
	if err := dest.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	return dest
}

func TestStateBinaryGraphicsRoundTrip(t *testing.T) {
	placementPixels := []byte{255, 0, 0, 255, 0, 255, 0, 255}
	storePixels := []byte{1, 2, 3, 4}
	source := newTerm(24, 80, 10)
	feed(source, "\x1b_Ga=T,f=32,s=2,v=1,i=7,z=3,C=1,c=2,r=1;"+base64.StdEncoding.EncodeToString(placementPixels)+"\x1b\\")
	source.ensureKittyStores()
	source.storeKittyImage(9, 5, graphics.GraphicData{
		ID:        graphics.NewGraphicID(graphics.KittyImageKey(9)),
		Width:     1,
		Height:    1,
		ColorType: graphics.ColorTypeRGBA,
		Pixels:    storePixels,
		IsOpaque:  true,
	}, false)
	feed(source, "\x1b_Ga=p,U=1,i=9,p=2,c=1,r=1,X=3,Y=4,z=-2\x1b\\")
	if len(source.graphics) != 1 || len(source.kittyImages) != 1 || len(source.kittyVirtualPlacements) != 1 {
		t.Fatalf("source graphics=%d store=%d virtual=%d", len(source.graphics), len(source.kittyImages), len(source.kittyVirtualPlacements))
	}

	dest := binaryRoundTrip(t, source)
	if len(dest.graphics) != 1 {
		t.Fatalf("dest placements=%d want 1", len(dest.graphics))
	}
	got := dest.graphics[0]
	if got.ID != graphics.NewGraphicID(graphics.KittyImageKey(7)) || got.ZIndex != 3 || got.MoveAfter != 1 {
		t.Fatalf("placement=%+v", got)
	}
	if !bytes.Equal(got.Data.Pixels, placementPixels) {
		t.Fatalf("placement pixels=%v want %v", got.Data.Pixels, placementPixels)
	}
	if got.Data.Resize == nil || got.Data.Resize.Width.Kind != graphics.ResizeCells || got.Data.Resize.Width.N != 2 {
		t.Fatalf("placement resize=%+v", got.Data.Resize)
	}
	stored, ok := dest.kittyImages[9]
	if !ok || !bytes.Equal(stored.Pixels, storePixels) {
		t.Fatalf("kitty store=%+v ok=%v", stored, ok)
	}
	if dest.kittyImageNumbers[5] != 9 {
		t.Fatalf("image numbers=%v", dest.kittyImageNumbers)
	}
	vp, ok := dest.kittyVirtualPlacements[kittyVPKey{imageID: 9, placementID: 2}]
	if !ok || vp.columns != 1 || vp.rows != 1 || vp.cellXOffset != 3 || vp.cellYOffset != 4 || vp.zIndex != -2 {
		t.Fatalf("virtual placement=%+v ok=%v", vp, ok)
	}
	if dest.gfxLedgerTotal() == 0 {
		t.Fatal("restored graphics were not charged to the pool")
	}
}

// TestStateBinaryResumesTransientSixel: a snapshot mid-DCS encodes, applies, and the rest of
// the sixel completes on both sides into the same placement.
func TestStateBinaryResumesTransientSixel(t *testing.T) {
	source := newTerm(24, 80, 10)
	source.Advance([]byte("\x1bPq\"1;1;1;6#1;2;100;0;0"))
	if source.sixel == nil {
		t.Fatal("source is not mid-sixel")
	}
	dest := binaryRoundTrip(t, source)
	if dest.sixel == nil {
		t.Fatal("dest did not rebuild the transient sixel decoder")
	}
	const suffix = "?\x1b\\"
	source.Advance([]byte(suffix))
	dest.Advance([]byte(suffix))
	if source.sixel != nil || dest.sixel != nil {
		t.Fatal("sixel decoder still active after ST")
	}
	if len(source.graphics) != 1 || len(dest.graphics) != 1 {
		t.Fatalf("graphics source=%d dest=%d want 1", len(source.graphics), len(dest.graphics))
	}
	a, b := source.graphics[0], dest.graphics[0]
	if a.ID != b.ID || a.Data.Width != b.Data.Width || a.Data.Height != b.Data.Height || !bytes.Equal(a.Data.Pixels, b.Data.Pixels) {
		t.Fatalf("placement differs: src=%+v dst=%+v", a, b)
	}
}

// TestStateBinaryResumesChunkedKitty: in-flight m=1 chunks survive a snapshot and the final
// chunk stitches onto the restored stash.
func TestStateBinaryResumesChunkedKitty(t *testing.T) {
	px := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString
	source := newTerm(24, 80, 10)
	source.Advance([]byte("\x1b_Ga=T,f=32,s=2,v=1,i=9,m=1;" + b64(px[:4]) + "\x1b\\"))
	source.Advance([]byte("\x1b_Gi=9,m=1;" + b64(px[4:6]) + "\x1b\\"))
	if len(source.kittyChunked) != 1 || source.kittyCurrentChunkKey != 9 {
		t.Fatalf("source stash=%d key=%d", len(source.kittyChunked), source.kittyCurrentChunkKey)
	}
	dest := binaryRoundTrip(t, source)
	stash, ok := dest.kittyChunked[9]
	if !ok || !bytes.Equal(stash.cmd.payload, px[:6]) || dest.kittyCurrentChunkKey != 9 {
		t.Fatalf("dest stash=%+v key=%d", stash, dest.kittyCurrentChunkKey)
	}
	if dest.gfxLedgerTotal() == 0 {
		t.Fatal("restored stash was not charged to the graphics pool")
	}
	source.Advance([]byte("\x1b_Gi=9,m=0;" + b64(px[6:]) + "\x1b\\"))
	dest.Advance([]byte("\x1b_Gi=9,m=0;" + b64(px[6:]) + "\x1b\\"))
	if len(source.graphics) != 1 || len(dest.graphics) != 1 {
		t.Fatalf("graphics source=%d dest=%d want 1", len(source.graphics), len(dest.graphics))
	}
	a, b := source.graphics[0], dest.graphics[0]
	if a.ID != b.ID || !bytes.Equal(a.Data.Pixels, b.Data.Pixels) {
		t.Fatalf("stitched image differs: src=%+v dst=%+v", a, b)
	}
	if len(source.kittyChunked) != 0 || len(dest.kittyChunked) != 0 {
		t.Fatal("chunk stash left after the final chunk")
	}
}

// TestStateBinaryRefusesOversizePendingString: past the string-continuation cap the ground fallback stays.
func TestStateBinaryRefusesOversizePendingString(t *testing.T) {
	term := newTerm(24, 80, 10)
	term.Advance([]byte("\x1b^" + strings.Repeat("~", 8<<20)))
	if _, ok := term.EncodeStateBinary(); ok {
		t.Fatal("oversized pending string was encoded")
	}
}

// TestStateBinarySnapshotsLargePendingAPC: a kitty APC larger than one PTY read survives the
// snapshot and ends identically on both sides.
func TestStateBinarySnapshotsLargePendingAPC(t *testing.T) {
	src := newTerm(24, 80, 10)
	src.Advance([]byte("\x1b_Ga=T,f=24,i=7;" + strings.Repeat("A", 100<<10)))
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("100 KiB pending APC was refused")
	}
	dst := newTerm(24, 80, 10)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	src.Advance([]byte("\x1b\\"))
	dst.Advance([]byte("\x1b\\"))
	assertSameState(t, src, dst)
}

// TestStateBinarySnapshotsLargePendingString pins a pending string past 64 KiB crossing the snapshot boundary.
func TestStateBinarySnapshotsLargePendingString(t *testing.T) {
	src := newTerm(24, 80, 10)
	src.Advance([]byte("\x1b^" + strings.Repeat("pm", 128<<10)))
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("128 KiB pending PM string was refused")
	}
	dst := newTerm(24, 80, 10)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	src.Advance([]byte("\x1b\\after"))
	dst.Advance([]byte("\x1b\\after"))
	assertVisibleSame(t, src, dst)
}

func TestStateBinaryAnimationLengthValidation(t *testing.T) {
	img := graphics.GraphicData{
		ID:        graphics.NewGraphicID(graphics.KittyImageKey(7)),
		Width:     2,
		Height:    2,
		ColorType: graphics.ColorTypeRGBA,
		Pixels:    make([]byte, 16),
	}
	valid := &kittyAnimation{
		rootPixels: make([]byte, 16),
		frames:     []kittyAnimFrame{{data: make([]byte, 16), gapMS: 20}},
		currentIdx: 1,
	}
	src := newTerm(4, 10, 0)
	src.kittyImages = map[uint32]graphics.GraphicData{7: img}
	src.kittyAnimations = map[uint32]*kittyAnimation{7: valid}
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused valid animation")
	}
	dst := newTerm(4, 10, 0)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary(valid animation): %v", err)
	}
	if anim := dst.kittyAnimations[7]; anim == nil || len(anim.frames) != 1 || anim.currentIdx != 1 || len(anim.frames[0].data) != 16 {
		t.Fatalf("restored animation = %+v", anim)
	}

	bad := []struct {
		name string
		anim *kittyAnimation
	}{
		{"short root", &kittyAnimation{rootPixels: make([]byte, 15), frames: []kittyAnimFrame{{data: make([]byte, 16)}}}},
		{"short frame", &kittyAnimation{rootPixels: make([]byte, 16), frames: []kittyAnimFrame{{data: make([]byte, 15)}}}},
		{"empty frame", &kittyAnimation{rootPixels: make([]byte, 16), frames: []kittyAnimFrame{{data: nil}}}},
	}
	for _, tc := range bad {
		s := newTerm(4, 10, 0)
		s.kittyImages = map[uint32]graphics.GraphicData{7: img}
		s.kittyAnimations = map[uint32]*kittyAnimation{7: tc.anim}
		blob, ok := s.EncodeStateBinary()
		if !ok {
			t.Fatalf("%s: EncodeStateBinary refused", tc.name)
		}
		d := newTerm(4, 10, 0)
		if err := d.ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
			t.Fatalf("%s: ApplyStateBinary err=%v, want ErrBadState", tc.name, err)
		}
	}

	// Animation id without a stored image must reject.
	s := newTerm(4, 10, 0)
	s.kittyAnimations = map[uint32]*kittyAnimation{9: {rootPixels: make([]byte, 16)}}
	blob, ok = s.EncodeStateBinary()
	if !ok {
		t.Fatal("missing-image EncodeStateBinary refused")
	}
	d := newTerm(4, 10, 0)
	if err := d.ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("missing image err=%v, want ErrBadState", err)
	}
}

// TestStateBinaryNormalizesPendingKittyCommandFields: out-of-range q=/C= must not make the encoder emit a blob its own decoder rejects.
func TestStateBinaryNormalizesPendingKittyCommandFields(t *testing.T) {
	px := base64.StdEncoding.EncodeToString([]byte{255, 0, 0, 255})
	for _, tc := range []struct {
		control string
		quiet   uint8
		move    uint8
	}{
		{"q=7", 2, 0},
		{"q=256", 2, 0},
		{"C=2", 0, 0},
		{"C=1", 0, 1},
	} {
		src := newTerm(24, 80, 10)
		src.Advance([]byte("\x1b_Ga=t,f=32,s=1,v=1,i=9,m=1," + tc.control + ";" + px + "\x1b\\"))
		if len(src.kittyChunked) != 1 {
			t.Fatalf("%s: pending chunk not stashed", tc.control)
		}
		dest := binaryRoundTrip(t, src)
		stash := dest.kittyChunked[9]
		if stash == nil || stash.cmd.quiet != tc.quiet || stash.cmd.cursorMove != tc.move {
			t.Fatalf("%s: restored cmd = %+v, want quiet=%d cursorMove=%d", tc.control, stash, tc.quiet, tc.move)
		}
	}
}

// TestStateBinaryRefusesOversizeAnimationFrameTable: the encoder must refuse a frame table the decoder's stateMaxTable cap rejects.
func TestStateBinaryRefusesOversizeAnimationFrameTable(t *testing.T) {
	img := graphics.GraphicData{
		ID:        graphics.NewGraphicID(graphics.KittyImageKey(7)),
		Width:     2,
		Height:    2,
		ColorType: graphics.ColorTypeRGBA,
		Pixels:    make([]byte, 16),
	}
	frames := make([]kittyAnimFrame, stateMaxTable+1)
	for i := range frames {
		frames[i] = kittyAnimFrame{data: make([]byte, 16)}
	}
	src := newTerm(4, 10, 0)
	src.kittyImages = map[uint32]graphics.GraphicData{7: img}
	src.kittyAnimations = map[uint32]*kittyAnimation{7: {rootPixels: make([]byte, 16), frames: frames}}
	if _, ok := src.EncodeStateBinary(); ok {
		t.Fatal("EncodeStateBinary accepted a frame table past stateMaxTable")
	}
}
