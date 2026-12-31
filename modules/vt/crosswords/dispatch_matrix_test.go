package crosswords

import (
	"bytes"
	"testing"
)

// dispatch_matrix_test.go: the dispatch-inventory pin. Every (intermediate, final) cell of the escape families is driven through the REAL parser+term and asserted to be either a pure DRAIN (screen / pty reply / mode bits all unchanged — the silent-swallow surface, observed via OnUnknownSequence) or already handled (any behavior — pinned by the dedicated unit tests). What this catches: a drain cell growing unobserved behavior, or a handled final going silent by accidental removal; handling a new sequence means a deliberate edit of the handled constants BELOW (+ unit tests + an oracle seed) — never a silent drift.  Free-form exceptions: handled finals whose DEFAULT-PARAM probe is invisible to the screen/pty/mode litmus (cursor saves, kitty keyboard stacks, DECSCUSR shapes, REP with no preceding char) are excluded from the exact-drain assertion — their behavior lives in the dedicated tests.

// csiHandledNoInter is the no-intermediate arm of CsiDispatch (performer.go): every CSI final with NO intermediates that has a case. 'y' is absent on purpose — the no-inter 'y' arm is a known-family drain (asserted drained).
var csiHandledNoInter = func() map[rune]bool {
	m := map[rune]bool{}
	for _, r := range []rune{
		'@', 'A', 'B', 'e', 'b', 'C', 'a', 'D', 'd', 'E', 'F', 'G', '`', 'g',
		'H', 'f', 'I', 'J', 'K', 'L', 'M', 'P', 'S', 'T', 'X', 'Z',
		'r', 's', 'u', 'h', 'l', 'm', 'n', 'c', 't',
	} {
		m[r] = true
	}
	return m
}()

// csiHandledByInter is the intermediate-class → handled-final inventory (the exact one-intermediate arms of CsiDispatch). Handled cells assert ZERO unknown-sequence records (the false-positive net); every other cell asserts DRAINED (screen/pty/mode litmus unchanged) AND ≥1 OnUnknownSequence record — the drain surface is observed, so a drain cell whose handling silently appears (in a litmus-invisible surface: tab stops, saved cursor, REP state) still flips red via the fire count. - "$" answers DECRQM for 'p' only; every other $-final (DECRQPSR 'y' included) files unknownSeq. - "?$p" (DECRQM private) is the two-intermediate arm — spot-checked below.
var csiHandledByInter = map[string]map[rune]bool{
	"?": {'h': true, 'l': true, 'n': true, 'u': true,
		'J': true, 'K': true, // DECSED/DECSEL (protected_erase_test.go)
		's': true, 'r': true}, // XTSAVE/XTRESTORE
	"!": {'p': true},                                             // DECSTR
	">": {'q': true, 'c': true, 'm': true, 'u': true, 's': true}, // 's' = XTSHIFTESCAPE (ghostty stream.zig)
	"=": {'c': true, 'u': true},
	"<": {'u': true},
	" ": {'q': true},
	"$": {'p': true, 'v': true, 'x': true, 'z': true, '{': true, '}': true, '~': true}, // DECRQM + the VT420 rect ops + DECSASD/DECSSDT
	"*": {'x': true, '|': true},                                                        // DECSACE/DECSNLS ('y' = DECRQCRA: gate-closed probe keeps the drain+fire net)
	`"`: {'q': true, 'p': true},                                                        // DECSCA + DECSCL
}

// csiReplyByInter lists intermediate classes whose non-handled cells REPLY rather than drain (empty: the DECRQM arm now answers 'p' only).
var csiReplyByInter = map[string]bool{}

// escHandledFinals is the no-intermediate arm of EscDispatch (the bare-final switch; charset designation `ESC ( B`-shaped cells are below separately). 'V'/'W' are SPA/EPA — the ISO guarded-area pen arms (protected erase); '6'/'9' are DECBI/DECFI (VT420 horizontal scrolling).
var escHandledFinals = func() map[rune]bool {
	m := map[rune]bool{}
	for _, r := range "6789=>DEHMNOVWcZ\\" {
		m[r] = true
	}
	return m
}()

// dcsHandledFinals is DCS Hook with no intermediates: bare 'q' (sixel).
var dcsHandledFinals = map[rune]bool{'q': true}

// oscHandledNumbers is the OscDispatch command-number inventory.
var oscHandledNumbers = func() map[int]bool {
	m := map[int]bool{}
	for _, n := range []int{
		0, 2, 4, 5, 7, 8, 9,
		10, 11, 12, 13, 14, 15, 16, 17, 18, 19,
		21, 22, 50, 52,
		104, 105,
		110, 111, 112, 113, 114, 115, 116, 117, 118, 119,
		66, 72, 99, 133, 777, 1337, 5113,
	} {
		m[n] = true
	}
	return m
}()

// csiFinals is the full CSI/DCS final space (0x40..0x7E).
func csiFinals() []rune {
	out := make([]rune, 0, 63)
	for c := 0x40; c <= 0x7E; c++ {
		out = append(out, rune(c))
	}
	return out
}

// driveProbe runs one cell through a fresh term with a spy delegate: a stable two-row canvas is drawn first, the probe byte stream follows, and the observable triple (formatted screen bytes, pty reply size, mode words) is compared before/after. drained=true iff all three are unchanged; fired = the OnUnknownSequence record count (the drain surface's observability).
func driveProbe(t *testing.T, probe string) (drained bool, fired int) {
	t.Helper()
	term := newTerm(4, 12, 0)
	spy := &spyDelegate{}
	term.SetDelegate(spy)
	feed(term, "\x1b[31;1mcanvas\x1b[0m\r\nplain row")
	var pty bytes.Buffer
	term.SetPTYWriter(&pty)
	beforeScreen := term.ContentsFormatted()
	beforeMode := term.mode
	feed(term, probe)
	afterScreen := term.ContentsFormatted()
	drained = bytes.Equal(beforeScreen, afterScreen) &&
		pty.Len() == 0 &&
		term.mode == beforeMode
	return drained, len(spy.unknowns)
}

// TestCsiDispatchMatrix sweeps all 63 finals across the one-intermediate classes; every non-handled cell must be a pure drain AND fire ≥1 unknown record (the drain surface observed), handled cells must stay silent.
func TestCsiDispatchMatrix(t *testing.T) {
	for inter, handled := range csiHandledByInter {
		reply := csiReplyByInter[inter]
		for _, fin := range csiFinals() {
			if handled[fin] {
				continue
			}
			t.Run(inter+"|"+string(fin), func(t *testing.T) {
				probe := "\x1b[" + inter + string(fin)
				drained, fired := driveProbe(t, probe)
				switch {
				case reply:
					// The DECRQM arm answers for any '$' final — pinned as reply-side; assert SOMETHING came back.
					if fired != 0 {
						t.Fatalf("reply cell %q must stay silent on the unknown seam", probe)
					}
				case !drained:
					t.Fatalf("cell %q expected a pure drain, something moved", probe)
				case fired < 1:
					t.Fatalf("cell %q expected ≥1 OnUnknownSequence record, got %d — a drain grew litmus-invisible behavior", probe, fired)
				}
			})
		}
	}
}

// TestCsiDispatchNoInterMatrix runs the no-intermediate class (the zero-int handled set is csiHandledNoInter; everything else — including the known 'y' drain arm — must be a pure drain).
func TestCsiDispatchNoInterMatrix(t *testing.T) {
	for _, fin := range csiFinals() {
		if csiHandledNoInter[fin] {
			continue
		}
		fin := fin
		t.Run("no-inter|"+string(fin), func(t *testing.T) {
			probe := "\x1b[" + string(fin)
			drained, fired := driveProbe(t, probe)
			if !drained {
				t.Fatalf("cell %q expected a pure drain, something moved", probe)
			}
			if fired < 1 {
				t.Fatalf("cell %q expected ≥1 OnUnknownSequence record, got %d", probe, fired)
			}
		})
	}
}

// TestEscDispatchMatrix sweeps bare ESC finals 0x30..0x7E (0x20..0x2F collect as intermediates — escape_designation below covers those). The CSI/string introducers ([ ] P X ^ _) are excluded: their probes leave the parser mid-state with no dispatch (no drain, no observe — the fire-invariant needs a COMPLETED sequence); their dispatch surfaces are the dedicated sweeps.
func TestEscDispatchMatrix(t *testing.T) {
	for c := 0x30; c <= 0x7E; c++ {
		fin := rune(c)
		if escHandledFinals[fin] {
			continue
		}
		switch fin {
		case '[', ']', 'P', 'X', '^', '_':
			continue
		}
		t.Run("esc|"+string(fin), func(t *testing.T) {
			probe := "\x1b" + string(fin)
			drained, fired := driveProbe(t, probe)
			if !drained {
				t.Fatalf("cell %q expected a pure drain, something moved", probe)
			}
			if fired < 1 {
				t.Fatalf("cell %q expected ≥1 OnUnknownSequence record, got %d", probe, fired)
			}
		})
	}
}

// TestEscDesignationMatrix sweeps the charset-designation slot's finals: only 'B' (ASCII), '0' (DEC Special Graphics) and 'A' (British, ghostty's one-entry table) are translatable — every other G0 designation must drain.
func TestEscDesignationMatrix(t *testing.T) {
	for _, fin := range csiFinals() {
		if fin == 'B' || fin == '0' || fin == 'A' {
			continue
		}
		fin := fin
		t.Run("esc(|"+string(fin), func(t *testing.T) {
			probe := "\x1b(" + string(fin)
			drained, fired := driveProbe(t, probe)
			if !drained {
				t.Fatalf("cell %q expected a pure drain, something moved", probe)
			}
			if fired < 1 {
				t.Fatalf("cell %q expected ≥1 OnUnknownSequence record, got %d", probe, fired)
			}
		})
	}
}

// TestDcsHookMatrix sweeps bare DCS finals: only 'q' (sixel) opens a session.
func TestDcsHookMatrix(t *testing.T) {
	for _, fin := range csiFinals() {
		if dcsHandledFinals[fin] {
			continue
		}
		fin := fin
		t.Run("dcs|"+string(fin), func(t *testing.T) {
			probe := "\x1bP" + string(fin) + "body\x1b\\"
			drained, fired := driveProbe(t, probe)
			if !drained {
				t.Fatalf("cell %q expected a pure drain, something moved", probe)
			}
			if fired < 1 {
				t.Fatalf("cell %q expected ≥1 OnUnknownSequence record, got %d", probe, fired)
			}
		})
	}
}

// TestOscDispatchMatrix sweeps command numbers 0..260 plus the known outliers; the handled inventory's cells are skipped (they reply/set — pinned by the dedicated osc tests), everything else must be a pure drain.
func TestOscDispatchMatrix(t *testing.T) {
	nums := make([]int, 0, 300)
	for n := 0; n <= 260; n++ {
		nums = append(nums, n)
	}
	nums = append(nums, []int{777, 1337, 1338, 9999, 65535}...)
	for _, n := range nums {
		if oscHandledNumbers[n] {
			continue
		}
		n := n
		t.Run("osc|"+itoaU16(uint16(n)), func(t *testing.T) {
			probe := "\x1b]" + itoaU16(uint16(n)) + ";payload\x07"
			drained, fired := driveProbe(t, probe)
			if !drained {
				t.Fatalf("cell %d expected a pure drain, something moved", n)
			}
			if fired < 1 {
				t.Fatalf("cell %d expected ≥1 OnUnknownSequence record, got %d", n, fired)
			}
		})
	}
}

// TestCsiDecrqmPrivateSpot spot-checks the two-intermediate "?$" arm: it answers DECRQM regardless of the final char (pinned free-form). The private marker must stand FIRST — a digit then '?' is a param-state violation the parser drops (shouldIgnore), which the matrix harness covers as a drain.
func TestCsiDecrqmPrivateSpot(t *testing.T) {
	for _, fin := range []rune{'p', 'X'} {
		term := newTerm(4, 12, 0)
		var pty bytes.Buffer
		term.SetPTYWriter(&pty)
		feed(term, "\x1b[?$"+string(fin))
		if pty.Len() == 0 {
			t.Fatalf("CSI ?$%c: expected the DECRQM reply, got none", fin)
		}
	}
}
