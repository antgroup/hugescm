// kitty_animation_advance_test.go pins B4c's playback sweep — the due/advance pair the host ticker drives — against the ghostty reference vectors: the gap arithmetic (graphics_storage.zig's animationTick tests, including the gapless-skip walk), the loop-budget park with the final-frame residency, the run_wait park + un-park, the all-gapless anti-flip gate (graphics_animation.zig:109-117), the unplaced-visibility gate, the shownAt re-anchor (clock restart + the a= arm resets), and the display landing riding the same spot landKittyDisplayPixels the a= arms use. Time is a parameter end to end — nothing here sleeps.
package crosswords

import (
	"bytes"
	"encoding/base64"
	"testing"
	"time"
)

// base is the sweep tests' clock origin; every KittyAnimationDue/ KittyAnimationAdvance call below passes explicit times on it, so the suites are deterministic with zero sleeps.
var base = time.Unix(1700000000, 0).UTC()

// kittyAnimPlace transmits + direct-places a w×h image at the cursor (the a=p-with-payload flow) — the "placed" shape the B4c visibility gate needs. Returns the raw pixel bytes the image should hold.
func kittyAnimPlace(t *testing.T, term *Crosswords, id uint32, w, h int, fill func(x, y int) [4]byte) []byte {
	t.Helper()
	if fill == nil {
		fill = func(x, y int) [4]byte { return [4]byte{byte(x), byte(y), 0, 255} }
	}
	raw := kittyAnimRGBA(w, h, fill)
	sendKittyAPC(term, "a=p,i="+utoa32(id)+",f=32,s="+utoa32(uint32(w))+",v="+utoa32(uint32(h))+";"+
		base64.StdEncoding.EncodeToString(raw))
	if _, ok := term.kittyImages[id]; !ok {
		t.Fatalf("a=p did not store image %d", id)
	}
	return raw
}

// utoa32 is the u32 decimal spelling for control strings.
func utoa32(v uint32) string {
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

// kittyRunSeed arms playback on the animation at id and pins its gap anchor to base — the a=a s=3 stamps time.Now() at the command site (ghostty stamps on the immediately-following renderer tick; the sweep arithmetic tests pin it instead of racing the wall clock). Returns the state already Run.
func kittyRunSeed(t *testing.T, term *Crosswords, id uint32) *kittyAnimation {
	t.Helper()
	sendKittyAPC(term, "a=a,i="+utoa32(id)+",s=3")
	anim, ok := term.kittyAnimations[id]
	if !ok {
		t.Fatalf("a=a s=3 did not create animation %d", id)
	}
	if anim.state != kittyAnimRun {
		t.Fatalf("animation %d state=%d, want running", id, anim.state)
	}
	anim.shownAt = base
	return anim
}

// kittyShownStamp reads the store's transmit stamp for id.
func kittyShownStamp(t *testing.T, term *Crosswords, id uint32) time.Time {
	t.Helper()
	gd, ok := term.kittyImages[id]
	if !ok {
		t.Fatalf("image %d vanished", id)
	}
	return gd.TransmitTime
}

// TestKittyAnimationDueGapCadence walks the 40ms cadence verbatim across ghostty's own test timeline (storage.zig "animation tick advances and schedules"): the gapless root is due immediately and stepped over, the reached frame re-anchors, a pre-due advance is a no-op, and the wrapped re-show of the only displayable frame restarts the cadence.
func TestKittyAnimationDueGapCadence(t *testing.T) {
	term := newTerm(4, 8, 10)
	root := kittyAnimPlace(t, term, 21, 2, 1, nil)
	_ = root // the payload is read back through the store asserts below
	anim := kittyRunSeed(t, term, 21)
	// Frame 2, the default 40ms gap (z omitted).
	kittySendFrame(t, term, "i=21,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))
	if anim.frameCount() != 2 {
		t.Fatalf("frameCount=%d, want 2", anim.frameCount())
	}

	// First due: the gapless root's deadline is NOW (anchor + gap 0) — not after `now`, so no future time is reported, but the animation is live.
	due, live := term.KittyAnimationDue(base)
	if !live || !due.IsZero() {
		t.Fatalf("first due=(%v,%v), want (zero, live) — the gapless root is due now", due, live)
	}

	// First advance lands frame 2 (the root was stepped over) through the store: pixels swap, the transmit stamp bumps past the pre-playback one — the renderer pathway.
	stamp0 := kittyShownStamp(t, term, 21)
	if !term.KittyAnimationAdvance(base) {
		t.Fatal("the first advance must progress (gapless root → frame 2)")
	}
	if anim.currentIdx != 1 {
		t.Fatalf("currentIdx=%d, want 1", anim.currentIdx)
	}
	want2 := []byte{0, 0, 255, 255, 0, 0, 255, 255}
	if got := kittyAnimStoredPixels(t, term, 21); !bytes.Equal(got, want2) {
		t.Fatalf("store pixels=%X, want the landed frame 2 %X", got, want2)
	}
	if stamp := kittyShownStamp(t, term, 21); !stamp.After(stamp0) {
		t.Fatalf("transmit stamp %v did not bump past %v — the texture key would never re-upload", stamp, stamp0)
	}
	stampL := kittyShownStamp(t, term, 21)
	if !anim.shownAt.Equal(base) {
		t.Fatalf("anchor=%v, want the sweep's now %v", anim.shownAt, base)
	}

	// The deadline is anchor + 40ms; an advance one ms early is a no-op (no catch-up, no landing, no re-anchor of a stamped frame).
	due, live = term.KittyAnimationDue(base)
	if !live || !due.Equal(base.Add(40*time.Millisecond)) {
		t.Fatalf("due=(%v,%v), want (%v, live)", due, live, base.Add(40*time.Millisecond))
	}
	if term.KittyAnimationAdvance(base.Add(39 * time.Millisecond)) {
		t.Fatal("an advance 1ms before the deadline must be a no-op")
	}
	if anim.currentIdx != 1 {
		t.Fatalf("early advance moved the index to %d", anim.currentIdx)
	}
	if got := kittyShownStamp(t, term, 21); !got.Equal(stampL) {
		t.Fatalf("the no-op pass moved the stamp %v → %v", stampL, got)
	}
	if !anim.shownAt.Equal(base) {
		t.Fatalf("the no-op pass re-anchored the frame: %v, want %v", anim.shownAt, base)
	}

	// At the deadline the wrap completes a loop and — the subtle ghostty vector — re-shows the ONLY displayable frame: the walk wraps back to frame 2, the index does not move, but the anchor and the display land refresh all the same.
	if !term.KittyAnimationAdvance(base.Add(40 * time.Millisecond)) {
		t.Fatal("the deadline advance must re-show the loop's frame")
	}
	if anim.currentIdx != 1 || anim.currentLoop != 1 {
		t.Fatalf("after the wrap idx=%d loop=%d, want 1/1", anim.currentIdx, anim.currentLoop)
	}
	due, _ = term.KittyAnimationDue(base.Add(40 * time.Millisecond))
	if want := base.Add(80 * time.Millisecond); !due.Equal(want) {
		t.Fatalf("post-wrap due=%v, want %v (the cadence restarted at the wrap)", due, want)
	}
}

// TestKittyAnimationGaplessSteppedOver pins the negative-gap (gapless) walk: gapless frames are never displayed and are stepped over in the same advance, and a whole-gapless animation never advances at all — the anti-flip guard (graphics_animation.zig:109-117).
func TestKittyAnimationGaplessSteppedOver(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimPlace(t, term, 31, 2, 1, nil)
	kittyRunSeed(t, term, 31)
	// Frame 2 gapless (z=-1), frame 3 with a 25ms gap.
	kittySendFrame(t, term, "i=31,f=32,s=2,v=1,x=0,y=0,z=-1", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))
	kittySendFrame(t, term, "i=31,f=32,s=2,v=1,x=0,y=0,z=25", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{255, 0, 0, 255}
	}))

	// One pass skips BOTH the gapless root and the gapless frame 2 and shows frame 3.
	if !term.KittyAnimationAdvance(base) {
		t.Fatal("the walk must step over the gapless frames to frame 3")
	}
	if anim := term.kittyAnimations[31]; anim.currentIdx != 2 {
		t.Fatalf("currentIdx=%d, want 2 (both gapless frames skipped)", anim.currentIdx)
	}
	want3 := []byte{255, 0, 0, 255, 255, 0, 0, 255}
	if got := kittyAnimStoredPixels(t, term, 31); !bytes.Equal(got, want3) {
		t.Fatalf("store pixels=%X, want the landed frame 3 %X", got, want3)
	}
	if due, live := term.KittyAnimationDue(base); !live || !due.Equal(base.Add(25*time.Millisecond)) {
		t.Fatalf("due=(%v,%v), want (%v, live)", due, live, base.Add(25*time.Millisecond))
	}

	// The anti-flip guard: an all-gapless animation reports not-live and never moves a pixel, however many sweeps ask (the gapless-skip walk's termination guard — durationMs()==0).
	term2 := newTerm(4, 8, 10)
	kittyAnimPlace(t, term2, 32, 2, 1, nil)
	kittyRunSeed(t, term2, 32)
	kittySendFrame(t, term2, "i=32,f=32,s=2,v=1,x=0,y=0,z=-1", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))
	seed := term2.kittyAnimations[32]
	frozen := kittyShownStamp(t, term2, 32)
	frozenPixels := kittyAnimStoredPixels(t, term2, 32)
	for i := range 8 {
		if term2.KittyAnimationAdvance(base.Add(time.Duration(i) * time.Millisecond)) {
			t.Fatalf("all-gapless advanced on sweep %d — the anti-flip gate failed", i)
		}
	}
	if _, live := term2.KittyAnimationDue(base); live {
		t.Fatal("an all-gapless animation must not report live — nothing can ever display")
	}
	if got := kittyShownStamp(t, term2, 32); !got.Equal(frozen) {
		t.Fatalf("all-gapless landed pixels: stamp %v → %v", frozen, got)
	}
	if got := kittyAnimStoredPixels(t, term2, 32); !bytes.Equal(got, frozenPixels) {
		t.Fatalf("all-gapless rewrote pixels: %X → %X", frozenPixels, got)
	}
	if seed.shownAt.Equal(base) == false && seed.shownAt.IsZero() == false {
		t.Fatalf("all-gapless anchored itself at %v — the gate must precede the anchor", seed.shownAt)
	}
	if seed.currentLoop != 0 {
		t.Fatalf("all-gapless counted a loop (%d) — the gate must precede the walk", seed.currentLoop)
	}
}

// TestKittyAnimationLoopBudgetParks pins the finite v= budget: each wrap completes a loop, the budget that runs out parks on the LAST frame for good (the residency), and the spent animation reports not-live (the gate ghostty freezes behind — the state itself stays running so a v= raise resumes).
func TestKittyAnimationLoopBudgetParks(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimPlace(t, term, 41, 2, 1, nil)
	sendKittyAPC(term, "a=a,i=41,s=3,v=3") // v=3 → maxLoops=2 (off by one)
	anim := term.kittyAnimations[41]
	anim.shownAt = base
	kittySendFrame(t, term, "i=41,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))
	if anim.maxLoops != 2 {
		t.Fatalf("maxLoops=%d, want 2 (v=3 off by one)", anim.maxLoops)
	}

	// Loop 1: root → frame 2.
	if !term.KittyAnimationAdvance(base) || anim.currentLoop != 0 {
		t.Fatalf("the first advance shows frame 2, loop=%d", anim.currentLoop)
	}
	// Loop 2: the wrap counts, the walk finds frame 2 again.
	if !term.KittyAnimationAdvance(base.Add(40*time.Millisecond)) || anim.currentLoop != 1 {
		t.Fatalf("the second advance completes a loop, loop=%d", anim.currentLoop)
	}
	uidx, ustamp := anim.currentIdx, kittyShownStamp(t, term, 41)

	// The third wrap spends the budget: parked on the last frame, no landing, no live report. The final frame stays displayed (the residency).
	if term.KittyAnimationAdvance(base.Add(80 * time.Millisecond)) {
		t.Fatal("the spent budget must park, not advance")
	}
	if anim.currentIdx != uidx || anim.currentLoop != 2 {
		t.Fatalf("parked at idx=%d loop=%d, want %d/2", anim.currentIdx, anim.currentLoop, uidx)
	}
	if got := kittyShownStamp(t, term, 41); !got.Equal(ustamp) {
		t.Fatalf("the park re-landed pixels (stamp %v → %v) — the final frame already shows", ustamp, got)
	}
	if anim.state != kittyAnimRun {
		t.Fatalf("state=%d after the park — ghostty keeps it running behind the gate", anim.state)
	}
	if _, live := term.KittyAnimationDue(base.Add(80 * time.Millisecond)); live {
		t.Fatal("a spent animation must not report live (nothing schedules a wake for it)")
	}
}

// TestKittyAnimationRunWaitParksAndUnparks pins s=2: playback runs to the last frame and parks there without completing a loop (the loop counter stays untouched — ghostty's exact assertion), reports live with nothing scheduled (the heartbeat services it), and a new frame's arrival un-parks.
func TestKittyAnimationRunWaitParksAndUnparks(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimPlace(t, term, 42, 2, 1, nil)
	kittyRunSeed(t, term, 42)
	sendKittyAPC(term, "a=a,i=42,s=2")
	anim := term.kittyAnimations[42]
	anim.shownAt = base
	kittySendFrame(t, term, "i=42,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))

	if !term.KittyAnimationAdvance(base) || anim.currentIdx != 1 {
		t.Fatalf("run_wait reached the last frame, idx=%d", anim.currentIdx)
	}
	// At the deadline the walk refuses the wrap: parked, loop NOT counted.
	if term.KittyAnimationAdvance(base.Add(40 * time.Millisecond)) {
		t.Fatal("run_wait must park on the last frame")
	}
	if anim.currentIdx != 1 || anim.currentLoop != 0 {
		t.Fatalf("parked at idx=%d loop=%d, want 1/0 (ghostty: the counter stays untouched)", anim.currentIdx, anim.currentLoop)
	}
	// Still live, nothing scheduled: the due stays in the past (zero) — the caller's heartbeat territory, woken by the trigger.
	due, live := term.KittyAnimationDue(base.Add(40 * time.Millisecond))
	if !live || !due.IsZero() {
		t.Fatalf("parked due=(%v,%v), want (zero, live)", due, live)
	}

	// A new frame arriving un-parks: the walk finds it past the old frame.
	kittySendFrame(t, term, "i=42,f=32,s=2,v=1,x=0,y=0,z=25", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 255, 0, 255}
	}))
	if !term.KittyAnimationAdvance(base.Add(65 * time.Millisecond)) {
		t.Fatal("the parked animation must advance when frames arrive")
	}
	if anim.currentIdx != 2 || anim.currentLoop != 0 {
		t.Fatalf("unparked at idx=%d loop=%d, want 2/0", anim.currentIdx, anim.currentLoop)
	}
	want3 := []byte{0, 255, 0, 255, 0, 255, 0, 255}
	if got := kittyAnimStoredPixels(t, term, 42); !bytes.Equal(got, want3) {
		t.Fatalf("store pixels=%X, want the un-parked frame 3 %X", got, want3)
	}
}

// TestKittyAnimationVisibilityGatePinsUnplaced pins the placement gate (ghostty's "Unplaced images don't animate"): a stored-but-never-placed animation stays live-shaped but reports not-live and never lands a frame — a transmit-only stream with no placement must not wake the renderer.
func TestKittyAnimationVisibilityGatePinsUnplaced(t *testing.T) {
	term := newTerm(4, 8, 10)
	kittyAnimStore(t, term, 51, 2, 1, nil) // a=t: stored, NOT placed
	kittyRunSeed(t, term, 51)
	kittySendFrame(t, term, "i=51,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))

	if _, live := term.KittyAnimationDue(base); live {
		t.Fatal("an unplaced animation must not report live")
	}
	if term.KittyAnimationAdvance(base.Add(time.Hour)) {
		t.Fatal("an unplaced animation must not advance")
	}
	if anim := term.kittyAnimations[51]; anim.currentIdx != 0 || anim.currentLoop != 0 {
		t.Fatalf("unplaced animation moved: idx=%d loop=%d", anim.currentIdx, anim.currentLoop)
	}

	// The SAME animation goes live the moment a placement references it.
	sendKittyAPC(term, "a=p,i=51")
	if _, live := term.KittyAnimationDue(base); !live {
		t.Fatal("a placed animation must report live")
	}
	if !term.KittyAnimationAdvance(base) {
		t.Fatal("a placed animation advances (the gapless root stepped over)")
	}
	if anim := term.kittyAnimations[51]; anim.currentIdx != 1 {
		t.Fatalf("placed animation idx=%d, want 1", anim.currentIdx)
	}
}

// TestKittyAnimationStoppedAndReanchorPins covers the stopped gate and the out-of-band display changes that drop the anchor: a stopped animation never advances; a future anchor (a restarted caller clock) re-anchors instead of stalling (ghostty's shown_at future rule); an a=a c= switch restarts the new frame's dwell from the switch (the ghostty :800 arm).
func TestKittyAnimationStoppedAndReanchorPins(t *testing.T) {
	term := newTerm(4, 8, 10)

	// Stopped: frames change only client-driven.
	kittyAnimPlace(t, term, 52, 2, 1, nil)
	kittySendFrame(t, term, "i=52,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))
	if term.KittyAnimationAdvance(base.Add(time.Hour)) {
		t.Fatal("a stopped animation must not advance")
	}
	if _, live := term.KittyAnimationDue(base); live {
		t.Fatal("a stopped animation must not report live")
	}

	// A future anchor re-anchors to now (the shown_at future rule): without it the sweep would stall until the stamp "came around".
	term2 := newTerm(4, 8, 10)
	kittyAnimPlace(t, term2, 53, 2, 1, nil)
	kittyRunSeed(t, term2, 53)
	kittySendFrame(t, term2, "i=53,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))
	term2.kittyAnimations[53].shownAt = base.Add(time.Hour) // the clock-restart setup
	if !term2.KittyAnimationAdvance(base.Add(5 * time.Millisecond)) {
		t.Fatal("a future anchor must re-anchor to the sweep's now, not stall")
	}
	if got := term2.kittyAnimations[53].shownAt; !got.Equal(base.Add(5 * time.Millisecond)) {
		t.Fatalf("re-anchored to %v, want the sweep's now", got)
	}

	// The c= switch drops the anchor: the switched-to frame waits a full gap from the switch (base+50+40), not the stale previous deadline (base+80).
	term3 := newTerm(4, 8, 10)
	kittyAnimPlace(t, term3, 54, 2, 1, nil)
	kittyRunSeed(t, term3, 54)
	kittySendFrame(t, term3, "i=54,f=32,s=2,v=1,x=0,y=0", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{0, 0, 255, 255}
	}))
	kittySendFrame(t, term3, "i=54,f=32,s=2,v=1,x=0,y=0,z=40", kittyAnimRGBA(2, 1, func(int, int) [4]byte {
		return [4]byte{255, 0, 0, 255}
	}))
	anim3 := term3.kittyAnimations[54]
	anim3.shownAt = base
	if !term3.KittyAnimationAdvance(base) || anim3.currentIdx != 1 {
		t.Fatalf("setup: playback on frame 2, idx=%d", anim3.currentIdx)
	}
	sendKittyAPC(term3, "a=a,i=54,c=3") // switch frame 2 → frame 3 at base+50
	if got := anim3.shownAt; !got.IsZero() {
		t.Fatalf("the c= switch left the anchor at %v, want dropped (zero)", got)
	}
	if anim3.currentIdx != 2 {
		t.Fatalf("after the switch idx=%d, want 2 (frame 3 current)", anim3.currentIdx)
	}
	due, live := term3.KittyAnimationDue(base.Add(50 * time.Millisecond))
	if !live || !due.Equal(base.Add(90*time.Millisecond)) {
		t.Fatalf("after the switch due=(%v,%v), want (%v, live) — the dwell restarted from the switch",
			due, live, base.Add(90*time.Millisecond))
	}
}

// TestKittyFrameSequencePlayback pins the drill/zoom frame sequence: a gapless root, two a=f-appended frames with explicit gaps, the a=a r=1 z= root gap, and s=3 playback cycling root → 2 → 3 → root.
func TestKittyFrameSequencePlayback(t *testing.T) {
	term := newTerm(4, 8, 10)
	red := func(int, int) [4]byte { return [4]byte{255, 0, 0, 255} }
	green := func(int, int) [4]byte { return [4]byte{0, 255, 0, 255} }
	blue := func(int, int) [4]byte { return [4]byte{0, 0, 255, 255} }
	kittyAnimPlace(t, term, 71, 1, 1, red)
	kittySendFrame(t, term, "i=71,f=32,s=1,v=1,x=0,y=0,z=10", kittyAnimRGBA(1, 1, green))
	kittySendFrame(t, term, "i=71,f=32,s=1,v=1,x=0,y=0,z=10", kittyAnimRGBA(1, 1, blue))
	// The root is created gapless; a=a r=1 z= is the only way to give it a gap.
	sendKittyAPC(term, "a=a,i=71,r=1,z=10")
	anim := kittyRunSeed(t, term, 71)
	if anim.frameCount() != 3 || anim.rootGapMS != 10 {
		t.Fatalf("setup: frames=%d rootGap=%d, want 3/10", anim.frameCount(), anim.rootGapMS)
	}

	step := func(at time.Duration, want []byte, idx, loop uint32) {
		t.Helper()
		if !term.KittyAnimationAdvance(base.Add(at)) {
			t.Fatalf("advance at +%v did not progress", at)
		}
		if got := kittyAnimStoredPixels(t, term, 71); !bytes.Equal(got, want) {
			t.Fatalf("advance at +%v pixels=%X, want %X", at, got, want)
		}
		if anim.currentIdx != idx || anim.currentLoop != loop {
			t.Fatalf("advance at +%v idx=%d loop=%d, want %d/%d", at, anim.currentIdx, anim.currentLoop, idx, loop)
		}
	}

	step(10*time.Millisecond, []byte{0, 255, 0, 255}, 1, 0) // frame 2
	step(20*time.Millisecond, []byte{0, 0, 255, 255}, 2, 0) // frame 3
	step(30*time.Millisecond, []byte{255, 0, 0, 255}, 0, 1) // wrap to the root, one loop done
	step(40*time.Millisecond, []byte{0, 255, 0, 255}, 1, 1) // second cycle
}
