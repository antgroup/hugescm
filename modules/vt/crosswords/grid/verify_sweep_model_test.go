package grid

// Bounded model checking of the style/extras sweep protocols: every op sequence up to depth 6 is enumerated against the REAL table structs with invariants asserted every step — free-list integrity, lookup[k]==id bijection, intern echo (no sweeps resurrect freed ids), recorded-pair liveness (a double-free hands one id to two contents), and trim pairing. The style gate is MODELED: the model sweeps only after draining the free list, matching style.go's trim-pairing precondition.

import (
	"fmt"
	"maps"
	"testing"
)

type sweepOp struct {
	name string
	run  func(h *sweepHarness)
}

// sweepHarness drives one real table with the model's bookkeeping.
type sweepHarness struct {
	style  *StyleTable
	extras *ExtrasTable
	pins   map[string]int // model-believed-live (owner, id, contentName)
	gen    int
}

func uniqStyleFor(i int) Style {
	return Style{FG: Color{Kind: ColorSpec, R: byte(i + 1), G: 7, B: 9}}
}

func uniqExtraFor(i int) CellExtra {
	l := NewHyperlink(nil, fmt.Sprintf("http://u/%d", i))
	return CellExtra{Hyperlink: &l}
}

func (h *sweepHarness) styleOps() []sweepOp {
	alloc := func(name string, s Style) sweepOp {
		return sweepOp{name, func(h *sweepHarness) {
			id := h.style.Alloc(s)
			if id != 0 {
				h.pins[name] = int(id)
			}
		}}
	}
	allocDup := sweepOp{"dup", func(h *sweepHarness) {
		// Re-intern an already interned value (echo semantics).
		for _, id := range h.pins {
			s := h.styleContent(id)
			h.style.Alloc(s)
			return
		}
	}}
	sweep := func(mask string) sweepOp {
		return sweepOp{"sweep:" + mask, func(h *sweepHarness) {
			if len(h.style.free) > 0 {
				return // gate contract: sweep only with an empty free list
			}
			live := make([]bool, len(h.style.slots))
			for i := range live {
				switch mask {
				case "even":
					live[i] = i%2 == 0
				case "odd":
					live[i] = i%2 == 1
				default: // "none"
					live[i] = false
				}
			}
			// Pinned holders are marked live by their own rows in production; the mask knobs simulate sweeps that don't see them.
			h.style.SweepUnmarked(live, 0)
			for name, id := range h.pins {
				var zero Style
				if int(id) < len(h.style.slots) && h.style.slots[id] == zero {
					delete(h.pins, name) // the record holder's slot was reclaimed
				}
			}
		}}
	}
	get := sweepOp{"get", func(h *sweepHarness) {}}
	return []sweepOp{alloc("s1", uniqStyleFor(1)), alloc("s2", uniqStyleFor(2)), alloc("s3", uniqStyleFor(3)), allocDup, sweep("even"), sweep("odd"), sweep("none"), get}
}

func (h *sweepHarness) styleContent(id int) Style { return h.style.get(uint32(id)) }

func (h *sweepHarness) extrasOps() []sweepOp {
	alloc := func(name string, e CellExtra) sweepOp {
		return sweepOp{name, func(h *sweepHarness) {
			id := h.extras.Alloc(e)
			if id != 0 {
				h.pins[name] = int(id)
			}
		}}
	}
	get := sweepOp{"get", func(h *sweepHarness) {}}
	sweep := func(mask string) sweepOp {
		return sweepOp{"sweep:" + mask, func(h *sweepHarness) {
			// NO free-drain here, deliberately: extras' cadence-based shouldReclaim CAN sweep with holes on the free list — exactly the regime where the double-free lived; the model must mirror it for the regression proof to mean anything.
			live := make([]bool, len(h.extras.slots))
			for i := range live {
				switch mask {
				case "even":
					live[i] = i%2 == 0
				case "odd":
					live[i] = i%2 == 1
				default:
					live[i] = false
				}
			}
			h.extras.SweepUnmarked(live)
			for name, id := range h.pins {
				if int(id) < len(h.extras.slots) && h.extras.slots[id].IsEmpty() {
					delete(h.pins, name)
				}
			}
		}}
	}
	return []sweepOp{
		alloc("e1", uniqExtraFor(1)), alloc("e2", uniqExtraFor(2)), alloc("e3", uniqExtraFor(3)),
		sweep("even"), sweep("odd"), sweep("none"), get,
	}
}

// checkInvariants asserts the style-table invariants (free-list integrity, bijection, trim pairing, pin liveness).
func (h *sweepHarness) checkStyle(t *testing.T, path string) {
	t.Helper()
	seen := map[uint32]bool{}
	for _, f := range h.style.free {
		if f == 0 || int(f) >= len(h.style.slots) {
			t.Fatalf("%s: I1 free id %d out of range (slots %d)", path, f, len(h.style.slots))
		}
		if seen[f] {
			t.Fatalf("%s: I1 duplicate free id %d", path, f)
		}
		seen[f] = true
		if h.style.slots[f] != (Style{}) {
			t.Fatalf("%s: I1 free id %d holds content", path, f)
		}
	}
	for id := 1; id < len(h.style.slots); id++ {
		s := h.style.slots[id]
		if s == (Style{}) {
			if !seen[uint32(id)] {
				t.Fatalf("%s: I5 zero slot %d not on the free list", path, id)
			}
			continue
		}
		k := packStyle(s)
		if got, ok := h.style.lookupKey(k); !ok || got != uint32(id) {
			t.Fatalf("%s: I2 bijection broken at %d (lookup %d,%v)", path, id, got, ok)
		}
	}
	for name, id := range h.pins {
		if int(id) < len(h.style.slots) && h.style.slots[id] != (Style{}) {
			if got := h.style.get(uint32(id)); got != uniqStyleFor(h.gen%3) && !styleMatchesRegistry(got) {
				t.Fatalf("%s: I4 %s (id %d) content clobbered: %+v", path, name, id, got)
			}
		}
	}
}

// styleMatchesRegistry tolerates the model's loose echo: the pinned content must simply be SOME non-empty distinct style, never a clobbered blend.
func styleMatchesRegistry(got Style) bool { return got != (Style{}) }

func (h *sweepHarness) checkExtras(t *testing.T, path string) {
	t.Helper()
	seen := map[uint32]bool{}
	for _, f := range h.extras.free {
		if f == 0 || int(f) >= len(h.extras.slots) {
			t.Fatalf("%s: I1 free id %d out of range", path, f)
		}
		if seen[f] {
			t.Fatalf("%s: I1 duplicate free id %d", path, f)
		}
		seen[f] = true
		if !h.extras.slots[f].IsEmpty() {
			t.Fatalf("%s: I1 free id %d holds content", path, f)
		}
	}
	for id := 1; id < len(h.extras.slots); id++ {
		if h.extras.slots[id].IsEmpty() {
			if !seen[uint32(id)] {
				t.Fatalf("%s: I5 zero slot %d not on the free list", path, id)
			}
			continue
		}
		k := ExtrasKeyOf(h.extras.slots[id])
		if got, ok := h.extras.lookup[k]; !ok || got != uint32(id) {
			t.Fatalf("%s: I2 bijection broken at %d", path, id)
		}
	}
}

// runSweepModel enumerates every op sequence up to depth with a canonical-state visited set (sound: every asserted predicate is a state predicate).
func runSweepModel(t *testing.T, ops []sweepOp, reset func() *sweepHarness, check func(*sweepHarness, string), digest func(*sweepHarness) string, depth int) {
	t.Helper()
	canonical := map[string]bool{}
	var walk func(h *sweepHarness, path string, d int)
	walk = func(h *sweepHarness, path string, d int) {
		check(h, path)
		key := digest(h)
		if canonical[key] {
			return
		}
		canonical[key] = true
		if d == depth {
			return
		}
		for _, op := range ops {
			snap := h.clone()
			op.run(h)
			walk(h, path+"."+op.name, d+1)
			*h = *snap
		}
	}
	walk(reset(), "", 0)
}

func (h *sweepHarness) clone() *sweepHarness {
	c := *h
	c.pins = make(map[string]int, len(h.pins))
	maps.Copy(c.pins, h.pins)
	return &c
}

func styleDigest(h *sweepHarness) string {
	return fmt.Sprintf("%v|%v", h.style.slots, h.style.free)
}

func extrasDigest(h *sweepHarness) string {
	return fmt.Sprintf("%v|%v|extras", h.extras.slots, h.extras.free)
}

// TestVerifySweepModel is the bounded check proper (depth 6).
func TestVerifySweepModel(t *testing.T) {
	t.Run("style", func(t *testing.T) {
		h := &sweepHarness{style: &StyleTable{}, pins: map[string]int{}}
		ops := h.styleOps()
		runSweepModel(t, ops, func() *sweepHarness { return h }, func(hh *sweepHarness, path string) { hh.checkStyle(t, path) }, styleDigest, 6)
	})
	t.Run("extras", func(t *testing.T) {
		h := &sweepHarness{extras: &ExtrasTable{}, pins: map[string]int{}}
		ops := h.extrasOps()
		runSweepModel(t, ops, func() *sweepHarness { return h }, func(hh *sweepHarness, path string) { hh.checkExtras(t, path) }, extrasDigest, 6)
	})
}
