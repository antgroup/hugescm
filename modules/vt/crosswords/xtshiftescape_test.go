package crosswords

import (
	"testing"
)

// XTSHIFTESCAPE (`CSI > s`): only params 0/1 fire the OnMouseShiftCapture observation (0 = off, 1 = on); param 2+ is silently ignored, and the no-`>` family (SCOSC save-cursor) never touches it. The model stores nothing — the host decides.

// shiftEscSpy records the OnMouseShiftCapture fan-out on a live term. It embeds noOpDelegate (the package's own nil-safe default) so the rest of the Delegate surface no-ops exactly like the built-in one.
type shiftEscSpy struct {
	noOpDelegate
	seen []bool
}

func (s *shiftEscSpy) OnMouseShiftCapture(on bool) { s.seen = append(s.seen, on) }

// TestXTShiftEscapeParamMatrix — the ghostty stream test's byte-by-byte matrix: `>2s` fires nothing, `>s`/`>0s` fire off, `>1s` fires on, and the `>2s` re-probe stays ignored after the true was seen.
func TestXTShiftEscapeParamMatrix(t *testing.T) {
	term := newTerm(5, 5, 0)
	spy := &shiftEscSpy{}
	term.SetDelegate(spy)

	feed(term, "\x1b[>2s")
	if len(spy.seen) != 0 {
		t.Fatalf("param 2 fired %d observations, want 0", len(spy.seen))
	}
	feed(term, "\x1b[>s")
	if len(spy.seen) != 1 || spy.seen[0] != false {
		t.Fatalf("bare >s observed %+v, want [false]", spy.seen)
	}
	feed(term, "\x1b[>0s")
	if len(spy.seen) != 2 || spy.seen[1] != false {
		t.Fatalf(">0s observed %+v, want off", spy.seen)
	}
	feed(term, "\x1b[>1s")
	if len(spy.seen) != 3 || spy.seen[2] != true {
		t.Fatalf(">1s observed %+v, want on", spy.seen)
	}
	// Invalid and ignored by the handler: param 2 after the true stays silent (the ghostty test ends on this state).
	feed(term, "\x1b[>2s")
	if len(spy.seen) != 3 {
		t.Fatalf("param 2 fired after on, want still 3 observations: %+v", spy.seen)
	}
}

// TestXTShiftEscapeNoIntermediateStays — `CSI 1 s` is the SCOSC save-cursor family, NOT shift-escape (ghostty: the no-`>` probe never fires).
func TestXTShiftEscapeNoIntermediateStays(t *testing.T) {
	term := newTerm(5, 5, 0)
	spy := &shiftEscSpy{}
	term.SetDelegate(spy)

	feed(term, "\x1b[>1s")
	if len(spy.seen) != 1 || !spy.seen[0] {
		t.Fatalf("setup: >1s must fire on: %+v", spy.seen)
	}
	feed(term, "\x1b[1 s") // SPACE-intermediate form (DECSCUSR-adjacent family)
	feed(term, "\x1b[3;3H")
	feed(term, "\x1b[1s") // plain SCOSC save-cursor (params ignored by the handler)
	if len(spy.seen) != 1 {
		t.Fatalf("no-> families fired: %+v, want still 1", spy.seen)
	}
	// The save-cursor half actually did its job (CSI 1 s = SCOSC): save at (2,2), move to (4,4), DECRC goes back.
	feed(term, "\x1b[5;5H")
	feed(term, "\x1b8")
	if pos := term.grid.CursorPos(); pos.Row != 2 || pos.Col != 2 {
		t.Fatalf("SCOSC/DECRC bookkeeping broken by the shift-escape port: %v", pos)
	}
}
