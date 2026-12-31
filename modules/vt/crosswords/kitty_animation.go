// Kitty graphics animation spine (a=f transmit / a=c compose / a=a control, riding ghostty + kitty spec semantics). Frames compose EAGERLY into full W*H*4 RGBA buffers: frames[i] is protocol frame i+2, and rootPixels is a private restorable copy of frame 1. The store's Pixels IS the display projection — never mutated in place; every display change is a fresh copy + TransmitTime bump via landKittyDisplayPixels (the key pkg/render's texture cache reads). Frames join their image's entry in the unified graphics pool under the hard cap: a frame lands only if the POST-append total fits under kittyStoreCapBytes, else "ENOSPC" with nothing charged; RIS, d=A, a=d,i, and a same-id retransmit sweep it.

package crosswords

import (
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
)

// kittyAnimState is the playback state of one animation: every image starts stopped — frames change only via a=a c= until playback runs.
type kittyAnimState uint8

const (
	// kittyAnimStopped (a=a s=1): not advancing.
	kittyAnimStopped kittyAnimState = iota
	// kittyAnimRunWait (a=a s=2): advancing, but parks on the last frame waiting for more frames instead of looping.
	kittyAnimRunWait
	// kittyAnimRun (a=a s=3): advancing and looping.
	kittyAnimRun
)

// kittyDefaultGapMS is the gap assigned to a NEW frame when its command names none (z omitted or 0); edits and a=a r=N z=0 leave the gap untouched instead (0 is "ignored" there, not "default").
const kittyDefaultGapMS uint32 = 40

// kittyAnimFrame is one composed animation frame.
type kittyAnimFrame struct {
	// data is the fully composed raster, always image Width*Height*4 RGBA.
	data []byte
	// gapMS is how long the frame displays before advancing; 0 = gapless (skipped during playback).
	gapMS uint32
}

// kittyAnimation is the animation state of one transmit-only image (created lazily on the first animation command that touches it).
type kittyAnimation struct {
	// frames are the frames AFTER the root: frames[i] is protocol frame i+2; frame 1 is the image's own base data, mirrored in rootPixels.
	frames []kittyAnimFrame
	// rootPixels is frame 1 — a private copy of the image's own base data (the store's Pixels is the display projection), so an edit of frame 1 while another frame shows survives and a=a c=1 lands it back.
	rootPixels []byte
	// rootGapMS is the root frame's gap: the root is created gapless; a=a r=1 z=N is the only way to give it one.
	rootGapMS uint32
	// currentIdx is the 0-based index of the displayed frame: 0 = root, i >= 1 = frames[i-1].
	currentIdx uint32
	// state is the playback state (kittyAnimStopped until a=a s= runs it).
	state kittyAnimState
	// maxLoops is the loop budget stored OFF BY ONE ("zero is ignored, 1 loops forever, n plays n-1 loops").
	maxLoops uint32
	// currentLoop counts completed loops since playback started; reset by every a=a s= state change.
	currentLoop uint32
	// shownAt is when the CURRENT displayed frame was shown — the gap anchor. Zero = "not yet shown" (the next advance stamps it, so dwell starts when playback reaches the frame); reset to zero on every out-of-band display change so the new frame's gap restarts, and stamped at the a=a command time when playback leaves the stopped state. Touched under the Surface lock only.
	shownAt time.Time
}

// frameCount is the total number of frames including the root.
func (a *kittyAnimation) frameCount() uint32 { return uint32(len(a.frames)) + 1 }

// frameData returns the pixels of protocol frame n (1-based; 1 = root), nil when it does not exist; the buffer is animation-owned and safe to compose into in place (never snapshot-reachable, unlike the store's display buffer).
func (a *kittyAnimation) frameData(n uint32) []byte {
	if n == 1 {
		return a.rootPixels
	}
	if n >= 2 && n <= uint32(len(a.frames))+1 {
		return a.frames[n-2].data
	}
	return nil
}

// setGapAt sets the gap of the frame at 0-based index (0 = root); negative z= already collapsed to 0 by the caller.
func (a *kittyAnimation) setGapAt(index uint32, gapMS uint32) {
	if index == 0 {
		a.rootGapMS = gapMS
		return
	}
	a.frames[index-1].gapMS = gapMS
}

// ledgerBytes is the footprint the animation adds to its image's pool entry: the root copy + every frame.
func (a *kittyAnimation) ledgerBytes() int {
	n := len(a.rootPixels)
	for i := range a.frames {
		n += len(a.frames[i].data)
	}
	return n
}

// ensureKittyAnimation returns the animation for imageID, creating it on first use (capturing the root copy). created=true means a fresh creation the caller must roll back if a later step of the same command fails; failMsg is "ENOENT: image not found" or "ENOSPC: ..." when even shedding every other image cannot fit the root copy (rolled back too, ledger intact).
func (t *Crosswords) ensureKittyAnimation(imageID uint32) (anim *kittyAnimation, created bool, failMsg string) {
	gd, ok := t.kittyImages[imageID]
	if !ok {
		return nil, false, "ENOENT: image not found"
	}
	if anim, ok := t.kittyAnimations[imageID]; ok {
		return anim, false, ""
	}
	anim = &kittyAnimation{rootPixels: append([]byte(nil), gd.Pixels...)}
	if t.kittyAnimations == nil {
		t.kittyAnimations = make(map[uint32]*kittyAnimation)
	}
	t.kittyAnimations[imageID] = anim
	created = true
	t.chargeKittyImage(imageID) // the root copy joins the image's pool footprint
	// The root copy sits under the same hard cap: shed the evictable others; if even that cannot fit, the fresh animation is rolled back — nothing remains charged.
	t.evictKittyStoreTo(imageID, kittyStoreCapBytes)
	if t.gfxLedgerTotal() > kittyStoreCapBytes {
		t.dropKittyAnimation(imageID)
		return nil, false, "ENOSPC: animation frame storage full"
	}
	return anim, created, ""
}

// dropKittyAnimation unregisters the animation and re-charges its image down to bare pixels, true when one existed (the image-delete, d=A, RIS, and retransmit sweeps).
func (t *Crosswords) dropKittyAnimation(imageID uint32) bool {
	if t.kittyAnimations == nil {
		return false
	}
	anim, ok := t.kittyAnimations[imageID]
	if !ok {
		return false
	}
	delete(t.kittyAnimations, imageID)
	t.chargeKittyImage(imageID)
	return anim != nil
}

// landKittyDisplayPixels swaps the stored image's display pixels to data and bumps TransmitTime strictly past both prior stamps (the record the upload gate compares). The change is a fresh copy, never in-place: a lock-free RenderState snapshot aliases gd.Pixels, so mutating store bytes would race the painter's texture upload — the bumped stamp is the landing's whole renderer path (pkg/render caches textures by (ImageID, TransmitTime)); the same keying covers inline placements.
func (t *Crosswords) landKittyDisplayPixels(imageID uint32, data []byte) {
	gd, ok := t.kittyImages[imageID]
	if !ok {
		return
	}
	now := time.Now()
	if !gd.TransmitTime.Before(now) {
		now = gd.TransmitTime.Add(time.Nanosecond)
	}
	if prev, ok := t.inactiveGraphicsScreen.kittyImages[imageID]; ok && !prev.TransmitTime.Before(now) {
		now = prev.TransmitTime.Add(time.Nanosecond)
	}
	if rec, ok := t.kittyTextureContents[imageID]; ok && !rec.Before(now) {
		now = rec.Add(time.Nanosecond)
	}
	gd.Pixels = append([]byte(nil), data...)
	gd.TransmitTime = now
	t.kittyImages[imageID] = gd
	t.kittyImageVersion++
	// The landing re-charges (fresher age: the fresh frame sheds last) and MUST then evict, or the pool could park above the cap forever.
	t.chargeKittyImage(imageID)
	t.evictKittyPool(kittyStoreKey(imageID), kittyStoreCapBytes)
	if len(t.graphics) > 0 {
		target := graphics.NewGraphicID(graphics.KittyImageKey(imageID))
		for i := range t.graphics {
			if t.graphics[i].ID != target {
				continue
			}
			inlined := t.graphics[i].Data
			inlined.Pixels = append([]byte(nil), data...)
			inlined.TransmitTime = now
			t.graphics[i].Data = inlined
			break // placeInlineImage dedups by ID — exactly one entry
		}
	}
	t.markFullyDamaged()
}

// kittyFillBackground fills an RGBA canvas with the packed a=f Y= color 0xRRGGBBAA (R most significant); all-zero packs to transparent black.
func kittyFillBackground(dst []byte, bg uint32) {
	r, g, b, a := byte(bg>>24), byte(bg>>16), byte(bg>>8), byte(bg)
	for i := 0; i+4 <= len(dst); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = r, g, b, a
	}
}

// kittySrcOver blends one non-premultiplied RGBA src pixel over dst in place (out_a = a_s + a_d*(1 − a_s/a_max), channels re-divided): an opaque source replaces, a transparent source leaves dst, over a transparent dst passes the source through exactly; the integer arithmetic is approximation-equivalent to wuffs's pinned vectors.
func kittySrcOver(dst, src []byte) {
	sa := uint32(src[3])
	if sa == 0 {
		return // fully transparent source: dst untouched
	}
	if sa == 255 {
		dst[0], dst[1], dst[2], dst[3] = src[0], src[1], src[2], src[3]
		return
	}
	da := uint32(dst[3])
	outA := sa + da*(255-sa)/255
	if outA == 0 {
		dst[0], dst[1], dst[2], dst[3] = 0, 0, 0, 0
		return
	}
	for i := range 3 {
		c := uint32(src[i])*sa + uint32(dst[i])*da*(255-sa)/255
		dst[i] = uint8((c + outA/2) / outA)
	}
	dst[3] = uint8(outA)
}

// kittyComposeRow blends one row of width RGBA pixels from src onto dst.
func kittyComposeRow(dst, src []byte, overwrite bool) {
	if overwrite {
		copy(dst, src)
		return
	}
	for i := 0; i+4 <= len(src); i += 4 {
		kittySrcOver(dst[i:i+4], src[i:i+4])
	}
}

// kittyComposeRect composes the w×h src rect onto the dst canvas at (x, y), CLIPPING what falls outside — a=f semantics (a=c validates instead of clipping).
func kittyComposeRect(dst []byte, dstW, dstH uint32, src []byte, w, h, x, y uint32, overwrite bool) {
	if x >= dstW || y >= dstH {
		return
	}
	width := min(w, dstW-x)
	height := min(h, dstH-y)
	stride := int(dstW) * 4
	for row := range height {
		dstOff := (int(y)+int(row))*stride + int(x)*4
		srcOff := int(row) * int(w) * 4
		kittyComposeRow(dst[dstOff:dstOff+int(width)*4], src[srcOff:srcOff+int(width)*4], overwrite)
	}
}

// kittyComposeCanvasRect composes a w×h rect between two full-size frames sharing the canvasW stride, reading (srcX, srcY) and writing (dstX, dstY); the a=c caller guarantees in-bounds and (same-frame) disjoint rects, so in-place composition is well-defined.
func kittyComposeCanvasRect(dst, src []byte, canvasW uint32, w, h, srcX, srcY, dstX, dstY uint32, overwrite bool) {
	stride := int(canvasW) * 4
	for row := range h {
		dstOff := (int(dstY)+int(row))*stride + int(dstX)*4
		srcOff := (int(srcY)+int(row))*stride + int(srcX)*4
		kittyComposeRow(dst[dstOff:dstOff+int(w)*4], src[srcOff:srcOff+int(w)*4], overwrite)
	}
}

// resolveKittyTarget is the a=f/a=c/a=a preamble: the image must be NAMED (i=/I=, not both empty), i=0 resolves via the newest-by-number bucket, and the id must exist in the transmit-only store; failMsg is the wire answer ("" = success; the resolution order is frozen here) and imageID is the id the reply echoes.
func (t *Crosswords) resolveKittyTarget(cmd *kittyCommand) (imageID uint32, gd graphics.GraphicData, failMsg string) {
	if cmd.imageID == 0 && cmd.imageNumber == 0 {
		return 0, graphics.GraphicData{}, "EINVAL: image ID or number required"
	}
	imageID = cmd.imageID
	if imageID == 0 {
		id, ok := t.kittyImageNumberNewest(cmd.imageNumber)
		if !ok {
			return 0, graphics.GraphicData{}, "ENOENT: image not found"
		}
		imageID = id
	}
	g, ok := t.kittyImages[imageID]
	if !ok {
		// An id-less chunked command arrives with the accumulator's pinned implicit id — the reply is still ENOENT.
		return imageID, graphics.GraphicData{}, "ENOENT: image not found"
	}
	return imageID, g, ""
}

// applyKittyFrame runs the a=f arm: load a frame body through the SAME decode chain as a transmit (medium/compression/format/chunking) and compose it into a frame of the image's animation. Keys (animation-context fork): s/v = the delta's OWN size, x/y its canvas position, c = the base frame (omitted → the Y= filled background), r = the frame to edit (0/beyond-next → append), z = the gap (negative = gapless, 0 = 40ms default on create / ignored on edit), X=1 overwrite, Y = canvas fill. The reply echoes i=/I=/p= and r=<resolved frame number> so a client learns the number it got; errors echo the client's r=.
func (t *Crosswords) applyKittyFrame(cmd *kittyCommand) (kittyResponse, bool) {
	// Errors echo the client's frame number until success replaces it (0 ⇒ no r= key).
	frameN := cmd.editFrame
	fail := func(imageID uint32, msg string) (kittyResponse, bool) {
		return kittyResponse{response: encodeKittyResponseFrame(imageID, cmd.imageNumber, cmd.placementID, frameN, msg, cmd.quiet, true)}, true
	}
	imageID, gd, failMsg := t.resolveKittyTarget(cmd)
	if failMsg != "" {
		return fail(imageID, failMsg)
	}

	// The image is resolved BEFORE the body decodes: a missing image beats a malformed payload.
	delta, failMsg := t.takeKittyPredecode(cmd)
	if failMsg != "" {
		return fail(imageID, failMsg)
	}
	// The frame rect may not exceed the image size; x/y are deliberately NOT validated — composition clips.
	if delta.Width > gd.Width || delta.Height > gd.Height {
		return fail(imageID, "EINVAL: frame dimensions exceed image")
	}

	// Frame-number resolution runs against a READ-ONLY view first so the base-frame existence check rejects BEFORE any state is created (a failed command must not charge or shed).
	prior := t.kittyAnimations[imageID]
	count := uint32(1)
	if prior != nil {
		count = prior.frameCount()
	}
	number := cmd.editFrame
	if number == 0 || number > count+1 {
		// Appending: the resolved number is the next one (count+1) — echoed.
		number = count + 1
	}
	if number == count+1 && cmd.frameNumber > 1 {
		// The base canvas frame (c=) must exist in the animation; frame 1 is always present.
		if prior == nil || cmd.frameNumber-2 >= uint32(len(prior.frames)) {
			return fail(imageID, "EINVAL: base frame not found")
		}
	}

	anim, created, failMsg := t.ensureKittyAnimation(imageID)
	if failMsg != "" {
		return fail(imageID, failMsg)
	}

	src := delta.Pixels
	if number == count+1 {
		// --- create: gap defaults to 40ms when omitted, negative = gapless.
		gapMS := kittyDefaultGapMS
		if cmd.frameGapMS > 0 {
			gapMS = uint32(cmd.frameGapMS)
		} else if cmd.frameGapMS < 0 {
			gapMS = 0
		}
		var canvas []byte
		if cmd.frameNumber > 0 {
			// Its existence was checked pre-ensure above.
			canvas = append([]byte(nil), anim.frameData(cmd.frameNumber)...)
		} else {
			canvas = make([]byte, gd.Width*gd.Height*4)
			kittyFillBackground(canvas, cmd.compBG)
		}
		kittyComposeRect(canvas, uint32(gd.Width), uint32(gd.Height), src, uint32(delta.Width), uint32(delta.Height), cmd.sourceX, cmd.sourceY, cmd.compMode == 1)
		// Hard cap: the frame's bytes need room at the POST-append total — other images shed first (the keep image's own bytes are beyond eviction); a frame that cannot fit answers ENOSPC instead of growing one image's list toward OOM. A fresh this-command animation is rolled back, leaving no residue.
		t.evictKittyStoreTo(imageID, kittyStoreCapBytes-len(canvas))
		if t.gfxLedgerTotal()+len(canvas) > kittyStoreCapBytes {
			if created {
				t.dropKittyAnimation(imageID)
			}
			return fail(imageID, "ENOSPC: animation frame storage full")
		}
		anim.frames = append(anim.frames, kittyAnimFrame{data: canvas, gapMS: gapMS})
		t.chargeKittyImage(imageID)
		// A new frame never changes displayed pixels — no landing, no damage.
	} else {
		// --- edit: no byte reservation — frames are stored at full image size, so the edit composes in place (frame edits are quota-exempt); a named gap updates, 0 ("ignored") and the 40ms default do not.
		if cmd.frameGapMS != 0 {
			anim.setGapAt(number-1, uint32(max(cmd.frameGapMS, 0)))
		}
		dst := anim.frameData(number)
		kittyComposeRect(dst, uint32(gd.Width), uint32(gd.Height), src, uint32(delta.Width), uint32(delta.Height), cmd.sourceX, cmd.sourceY, cmd.compMode == 1)
		if number-1 == anim.currentIdx {
			// The displayed frame's pixels changed: re-land them (never alias store bytes) and restart the frame's gap timer — the shown anchor drops, the next sweep re-stamps it.
			anim.shownAt = time.Time{}
			t.landKittyDisplayPixels(imageID, dst)
		}
	}
	return kittyResponse{response: encodeKittyResponseFrame(imageID, cmd.imageNumber, cmd.placementID, number, "OK", cmd.quiet, false)}, true
}

// applyKittyCompose runs the a=c arm: compose a rect of pixels from one frame onto another; frame 1 (the root) always exists, so it also works on animation-less images via a private copy + swap. Keys: c = DESTINATION frame, r = SOURCE (the spec's own table describes these backwards), x/y/w/h = destination rect (w/h omitted/0 = full image), X/Y = source top-left, C=0 blend else overwrite; out-of-bounds rects ERROR (a=c never clips) and same-frame compose needs disjoint rects — both EINVAL. Frame checks run before any write; a failed command changes nothing.
func (t *Crosswords) applyKittyCompose(cmd *kittyCommand) (kittyResponse, bool) {
	fail := func(imageID uint32, msg string) (kittyResponse, bool) {
		return kittyResponse{response: encodeKittyResponse(imageID, cmd.imageNumber, cmd.placementID, msg, cmd.quiet, true)}, true
	}
	imageID, gd, failMsg := t.resolveKittyTarget(cmd)
	if failMsg != "" {
		return fail(imageID, failMsg)
	}
	// Read-only animation view — a=c NEVER creates state (P3-1).
	anim := t.kittyAnimations[imageID]
	// r = source (editFrame), c = destination (frameNumber) — the fork's a=f field readings; without an animation only frame 1 exists (held by the store).
	framePixels := func(n uint32) []byte {
		if anim != nil {
			return anim.frameData(n)
		}
		if n == 1 {
			return gd.Pixels
		}
		return nil
	}
	src := framePixels(cmd.editFrame)
	if src == nil {
		return fail(imageID, "ENOENT: source frame not found")
	}
	dst := framePixels(cmd.frameNumber)
	if dst == nil {
		return fail(imageID, "ENOENT: destination frame not found")
	}
	// Rectangle checks run in 64-bit so untrusted u32 values cannot overflow; w/h default to the whole image.
	width := cmd.sourceWidth
	if width == 0 {
		width = uint32(gd.Width)
	}
	height := cmd.sourceHeight
	if height == 0 {
		height = uint32(gd.Height)
	}
	if uint64(cmd.sourceX)+uint64(width) > uint64(gd.Width) ||
		uint64(cmd.sourceY)+uint64(height) > uint64(gd.Height) {
		return fail(imageID, "EINVAL: destination rectangle out of bounds")
	}
	if uint64(cmd.cellXOffset)+uint64(width) > uint64(gd.Width) ||
		uint64(cmd.cellYOffset)+uint64(height) > uint64(gd.Height) {
		return fail(imageID, "EINVAL: source rectangle out of bounds")
	}
	if cmd.editFrame == cmd.frameNumber {
		// Composing a frame onto itself requires non-overlapping rectangles.
		xOverlap := max(cmd.cellXOffset, cmd.sourceX) < min(cmd.cellXOffset, cmd.sourceX)+width
		yOverlap := max(cmd.cellYOffset, cmd.sourceY) < min(cmd.cellYOffset, cmd.sourceY)+height
		if xOverlap && yOverlap {
			return fail(imageID, "EINVAL: source and destination rectangles overlap")
		}
	}

	if anim != nil {
		// In-place compose into the animation-owned buffer (rootPixels included — never the snapshot-reachable store buffer).
		kittyComposeCanvasRect(dst, src, uint32(gd.Width), width, height, cmd.cellXOffset, cmd.cellYOffset, cmd.sourceX, cmd.sourceY, cmd.compMode != 0)
		if cmd.frameNumber-1 == anim.currentIdx {
			// The destination is the display frame: land the composed pixels.
			t.landKittyDisplayPixels(imageID, dst)
		}
	} else {
		// Animation-less: compose frame 1 on a private copy and land it; the source reads the untouched original bytes, so a disjoint-rect self-compose is exact.
		fresh := append([]byte(nil), gd.Pixels...)
		kittyComposeCanvasRect(fresh, src, uint32(gd.Width), width, height, cmd.cellXOffset, cmd.cellYOffset, cmd.sourceX, cmd.sourceY, cmd.compMode != 0)
		t.landKittyDisplayPixels(imageID, fresh)
	}
	return kittyResponse{response: encodeKittyResponse(imageID, cmd.imageNumber, cmd.placementID, "OK", cmd.quiet, false)}, true
}

// kittyAnimStateFromS maps the a=a s= key (1/2/3) onto the playback state; ok=false for values kitty ignores (state untouched).
func kittyAnimStateFromS(s uint8) (kittyAnimState, bool) {
	switch s {
	case 1:
		return kittyAnimStopped, true
	case 2:
		return kittyAnimRunWait, true
	case 3:
		return kittyAnimRun, true
	default:
		return kittyAnimStopped, false
	}
}

// applyKittyAnimate runs the a=a arm: its keys apply independently, in order, out-of-range/unknown values silently ignored; a successful control command never replies. Keys: s= 1 stop / 2 run_wait (parks on the last frame) / 3 run; r=+z= set frame r's gap (the only way to give the gapless root one); c= makes frame c current, replacing the store's display pixels; v= the loop count (0 ignored, 1 forever, n = n-1, stored off by one).
func (t *Crosswords) applyKittyAnimate(cmd *kittyCommand) (kittyResponse, bool) {
	fail := func(imageID uint32, msg string) (kittyResponse, bool) {
		return kittyResponse{response: encodeKittyResponse(imageID, cmd.imageNumber, cmd.placementID, msg, cmd.quiet, true)}, true
	}
	imageID, _, failMsg := t.resolveKittyTarget(cmd)
	if failMsg != "" {
		return fail(imageID, failMsg)
	}
	anim, _, failMsg := t.ensureKittyAnimation(imageID)
	if failMsg != "" {
		return fail(imageID, failMsg)
	}

	// r= + z=: set frame r's gap. Out-of-range frames are silently ignored.
	if cmd.editFrame != 0 && cmd.editFrame <= anim.frameCount() && cmd.frameGapMS != 0 {
		anim.setGapAt(cmd.editFrame-1, uint32(max(cmd.frameGapMS, 0)))
	}
	// c=: make frame c current — landing a copy in the store is what the renderer sees (the animation never paints directly); the shown anchor drops so the new frame's gap starts at the next sweep.
	if cmd.frameNumber != 0 && cmd.frameNumber <= anim.frameCount() && cmd.frameNumber-1 != anim.currentIdx {
		anim.currentIdx = cmd.frameNumber - 1
		anim.shownAt = time.Time{}
		t.landKittyDisplayPixels(imageID, anim.frameData(cmd.frameNumber))
	}
	// s=: any state change resets the loop counter; leaving the stopped state also stamps the gap anchor at the command time (the same "shown as of now", regardless of ticker lag).
	if state, ok := kittyAnimStateFromS(cmd.animAction); ok {
		old := anim.state
		anim.state = state
		anim.currentLoop = 0
		if old == kittyAnimStopped && state != kittyAnimStopped {
			anim.shownAt = time.Now()
		}
	}
	// v=: loop budget stored off by one (v=1 forever, v=n plays n-1); 0 ignored.
	if cmd.animLoops != 0 {
		anim.maxLoops = cmd.animLoops - 1
	}
	// Successful animation control commands never respond.
	return kittyResponse{}, true
}

// gapAt is the gap of the frame at the zero-based index (0 = root); the sweep guarantees indexes stay inside [0, frameCount).
func (a *kittyAnimation) gapAt(index uint32) uint32 {
	if index == 0 {
		return a.rootGapMS
	}
	return a.frames[index-1].gapMS
}

// durationMS sums every frame's gap — one loop's display duration; zero means no frame can ever display (doubles as the termination guard for the gapless-skip walk).
func (a *kittyAnimation) durationMS() uint64 {
	total := uint64(a.rootGapMS)
	for i := range a.frames {
		total += uint64(a.frames[i].gapMS)
	}
	return total
}

// kittyPlacedImageIDs collects the images the display actually draws: the virtual-placement registry plus the inline placements' kitty ids (atlas keys sit above 2^32, so any GraphicID below that line is a kitty id); everything else is stored-but-unseen — "unplaced images don't animate".
func (t *Crosswords) kittyPlacedImageIDs() map[uint32]bool {
	ids := make(map[uint32]bool, len(t.kittyVirtualPlacements)+1)
	for _, p := range t.kittyVirtualPlacements {
		ids[p.imageID] = true
	}
	for i := range t.graphics {
		if id := t.graphics[i].ID.Get(); id < uint64(1)<<32 {
			ids[uint32(id)] = true
		}
	}
	return ids
}

// KittyAnimationDue reports when the next animation frame change is due and whether any animation is LIVE — deliberately independent answers (a parked run_wait animation stays live with nothing scheduled); now must be the caller's single consistent clock; the scan is read-only.
func (t *Crosswords) KittyAnimationDue(now time.Time) (time.Time, bool) {
	next, _, live := t.kittyAnimationSweep(now, false)
	return next, live
}

// KittyAnimationAdvance advances every live animation by at most one displayed frame — NO catch-up (a lagging ticker slows the animation rather than skipping it); reached frames land via landKittyDisplayPixels. True when any displayed pixels changed.
func (t *Crosswords) KittyAnimationAdvance(now time.Time) bool {
	_, progressed, _ := t.kittyAnimationSweep(now, true)
	return progressed
}

// kittyAnimationSweep is the due/advance core whose gate chain both entry points share: advance=false is the pure scan, advance=true mutates (memory edits + damage bump only, no IO, no delegate callbacks — under the Surface lock).
func (t *Crosswords) kittyAnimationSweep(now time.Time, advance bool) (next time.Time, progressed, live bool) {
	placed := map[uint32]bool(nil) // built lazily — only when an animation survives the first gates
	for imageID, anim := range t.kittyAnimations {
		// Animatability gates, in order: stopped animations change only via a=a c=, and a root-only animation has no next frame to reach.
		if anim.state == kittyAnimStopped || len(anim.frames) == 0 {
			continue
		}
		if placed == nil {
			placed = t.kittyPlacedImageIDs()
		}
		if !placed[imageID] {
			continue
		}
		// All-gapless can never display its next frame (this keeps the walk terminating).
		if anim.durationMS() == 0 {
			continue
		}
		// A spent finite loop budget freezes playback on the last frame; the state stays running so raising v= mid-stream resumes with played loops counted.
		if anim.maxLoops > 0 && anim.currentLoop >= anim.maxLoops {
			continue
		}
		live = true
		// A "not yet shown" or future-stamped gap anchor shows the frame as of NOW rather than stalling on the old deadline; the pure scan reads without pinning.
		shown := anim.shownAt
		if shown.IsZero() || shown.After(now) {
			shown = now
			if advance {
				anim.shownAt = now
			}
		}
		// The current frame is replaced once its gap elapses — at most one displayed frame per sweep, no catch-up (a lagging ticker slows, never skips).
		nextAt := shown.Add(time.Duration(anim.gapAt(anim.currentIdx)) * time.Millisecond)
		if advance && !now.Before(nextAt) {
			count := anim.frameCount()
			idx := anim.currentIdx
			// found separates "displayed a frame" from "parked": a run_wait/budget break happens at the wrap check BEFORE idx moves (no landing, stale deadline survives), while found re-anchors and lands even when the walk wrapped back to the already-displayed frame.
			found := false
		walk:
			for {
				// The loop is only to step over gapless frames — durationMS > 0 guarantees a displayable one exists.
				nxt := (idx + 1) % count
				if nxt == 0 {
					// Wrapping past the last frame: a run_wait animation parks awaiting more client frames; each wrap completes a loop and a spent budget also parks — the final frame stays displayed.
					if anim.state == kittyAnimRunWait {
						break walk
					}
					anim.currentLoop++
					if anim.maxLoops > 0 && anim.currentLoop >= anim.maxLoops {
						break walk
					}
				}
				idx = nxt
				if anim.gapAt(idx) != 0 {
					found = true
					break
				}
			}
			if found {
				// Show the chosen frame: re-anchor its gap timer and land a fresh copy in the store under a TransmitTime bump.
				anim.currentIdx = idx
				anim.shownAt = now
				t.landKittyDisplayPixels(imageID, anim.frameData(idx+1))
				progressed = true
				nextAt = now.Add(time.Duration(anim.gapAt(idx)) * time.Millisecond)
			}
			// A parked walk reassigns neither index nor deadline.
		}
		// Only future deadlines schedule wakes; a parked/spent animation rides the caller's heartbeat.
		if nextAt.After(now) && (next.IsZero() || nextAt.Before(next)) {
			next = nextAt
		}
	}
	return next, progressed, live
}
