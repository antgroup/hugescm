package crosswords

import (
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// Protected-attribute family (DECSCA / SPA / EPA + protected erase) fed byte-for-byte through the parser. Semantics: no SGR form arms protection — only DECSCA (`CSI Ps " q`, 1 = the DEC class), SPA (ESC V, iso) and EPA (ESC W); ECH honors it only under the remembered ISO class, ED/EL additionally under the `?` selective request; DECSED/DECSEL skip guarded cells regardless; the pen guard survives DECSC/DECRC and SGR 0 (it is a cursor mark, not a style attribute); RIS alone returns the class to off.

// peCup formats a 1-based CUP byte (unlike the package's 0-based cup()).
func peCup(row, col int) string {
	return fmt.Sprintf("\x1b[%d;%dH", row, col)
}

// protectISO / protectDEC / protectOff are the three pen gates in byte form.
const (
	protectISO = "\x1bV"     // SPA — ESC V
	protectDEC = "\x1b[1\"q" // DECSCA 1 (DEC class)
	protectOff = "\x1b[0\"q" // DECSCA 0
)

// penProtected reads the cursor template's guard mark.
func penProtected(term *Crosswords) bool {
	return term.grid.CursorTemplate().HasProtected()
}

// cellProtected reads one cell's guard mark.
func cellProtected(term *Crosswords, row int, col grid.Column) bool {
	return cellAt(term, row, col).HasProtected()
}

// --- pen gate ---

// TestProtectedPenModes — the pen truth table: off clears the guard, iso and dec arm it, and DECSCA-off leaves the remembered class alone.
func TestProtectedPenModes(t *testing.T) {
	term := newTerm(3, 3, 0)
	if penProtected(term) {
		t.Fatal("fresh pen must be unprotected")
	}
	feed(term, protectOff)
	if penProtected(term) {
		t.Fatal("DECSCA 0 must leave the fresh pen unprotected")
	}
	feed(term, protectISO)
	if !penProtected(term) {
		t.Fatal("SPA (ESC V) must arm the pen")
	}
	feed(term, protectDEC)
	if !penProtected(term) {
		t.Fatal("DECSCA 1 must arm the pen")
	}
	feed(term, protectOff)
	if penProtected(term) {
		t.Fatal("DECSCA 0 must disarm the pen")
	}
	// Sticky class: the class of record is whatever was armed LAST (dec here) — DECSCA-off must never lower it.
	if term.protectedMode != protectedModeDEC {
		t.Fatalf("protectedMode = %d want DEC (sticky through off)", term.protectedMode)
	}
}

// TestProtectedPenSavesWithCursor — ghostty "saveCursor protected pen" (13728): the guard rides DECSC/DECRC.
func TestProtectedPenSavesWithCursor(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, protectISO+peCup(1, 10)+"\x1b7"+protectOff)
	if penProtected(term) {
		t.Fatal("the disarmed pen must read unprotected")
	}
	feed(term, "\x1b8")
	if !penProtected(term) {
		t.Fatal("DECRC must restore the armed guard")
	}
}

// TestProtectedSGRZeroKeepsPen — SGR 0 does not touch the protection (the guard is a cursor mark, not a style attribute — the SGR reset only restyles).
func TestProtectedSGRZeroKeepsPen(t *testing.T) {
	term := newTerm(3, 5, 0)
	feed(term, protectISO)
	feed(term, "AB")
	feed(term, "\x1b[0m")
	if !penProtected(term) {
		t.Fatal("SGR 0 must keep the pen guard")
	}
	feed(term, "C")
	if !cellProtected(term, 0, 2) {
		t.Fatal("the next written cell must stay guarded after SGR 0")
	}
}

// --- ECH ---

// TestProtectedEraseCharsIsoRespected — ghostty 9921: guarded cells survive an ECH on top of them.
func TestProtectedEraseCharsIsoRespected(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectISO+"ABC"+peCup(1, 1)+"\x1b[2X")
	eraseRWantRows(t, term, "ABC")
}

// TestProtectedEraseCharsIgnoredDecRemembered — ghostty 9939: after the class moves to dec (sticky through the later off) ECH clears guarded cells.
func TestProtectedEraseCharsIgnoredDecRemembered(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectISO+"ABC"+protectDEC+protectOff)
	feed(term, peCup(1, 1)+"\x1b[2X")
	eraseRWantRows(t, term, "  C")
}

// TestProtectedEraseCharsIgnoredDecSet — ghostty 9959: an ECH under the DEC class clears guarded cells (only DECSED/DECSEL respect the guard there).
func TestProtectedEraseCharsIgnoredDecSet(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectDEC+"ABC"+peCup(1, 1)+"\x1b[2X")
	eraseRWantRows(t, term, "  C")
}

// TestProtectedEraseCharsMixedRun — ECH from the home position crossing a guarded run (written armed) and a later unguarded run (written after DECSCA 0): the ISO-remembered class keeps the guarded run.
func TestProtectedEraseCharsMixedRun(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, protectISO+"ABC"+protectOff+"DEF")
	feed(term, peCup(1, 1)+"\x1b[6X")
	eraseRWantRows(t, term, "ABC")
}

// --- EL ---

// TestProtectedEraseLineRightIsoRespected — ghostty 13954.
func TestProtectedEraseLineRightIsoRespected(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectISO+"ABC"+peCup(1, 1)+"\x1b[K")
	eraseRWantRows(t, term, "ABC")
}

// TestProtectedEraseLineRightIgnoredDecSet — ghostty 13996: plain EL0 under the DEC class clears guarded cells.
func TestProtectedEraseLineRightIgnoredDecSet(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectDEC+"ABC"+peCup(1, 2)+"\x1b[K")
	eraseRWantRows(t, term, "A")
}

// TestProtectedEraseLineRightDecsel — ghostty "eraseLine right protected requested" (14016): DECSEL (`CSI ? 0 K`) honors the guard regardless of the remembered class — the guarded X survives a right erase straddling it.
func TestProtectedEraseLineRightDecsel(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "12345678")
	feed(term, peCup(1, 6)+protectDEC+"X"+peCup(1, 4)+"\x1b[?0K")
	eraseRWantRows(t, term, "123  X")
}

// TestProtectedEraseLineLeftIsoRespected — ghostty 14133.
func TestProtectedEraseLineLeftIsoRespected(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectISO+"ABC"+peCup(1, 1)+"\x1b[1K")
	eraseRWantRows(t, term, "ABC")
}

// TestProtectedEraseLineLeftIgnoredDecSet — ghostty 14175.
func TestProtectedEraseLineLeftIgnoredDecSet(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectDEC+"ABC"+peCup(1, 2)+"\x1b[1K")
	eraseRWantRows(t, term, "  C")
}

// TestProtectedEraseLineLeftDecsel — ghostty "eraseLine left protected requested" (14195): the guarded X survives a left erase dispatched to its right.
func TestProtectedEraseLineLeftDecsel(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "123456789")
	feed(term, peCup(1, 6)+protectDEC+"X"+peCup(1, 8)+"\x1b[?1K")
	eraseRWantRows(t, term, "     X  9")
}

// TestProtectedEraseLineCompleteIsoRespected — ghostty 14299: EL2 honors the remembered ISO class (the xterm flag-preservation shape).
func TestProtectedEraseLineCompleteIsoRespected(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectISO+"ABC"+peCup(1, 1)+"\x1b[2K")
	eraseRWantRows(t, term, "ABC")
}

// --- selective erase matrix ---

// protectedFillRows feeds the ABC/DEF/GHI three-row canvas (ghostty's carriageReturn/linefeed scaffold) under the given pen-gate prefix.
func protectedFillRows(term *Crosswords, prefix string) {
	feed(term, prefix+"ABC\r\nDEF\r\nGHI")
}

// TestProtectedEraseDisplayBelowIsoRespected — ghostty 14942.
func TestProtectedEraseDisplayBelowIsoRespected(t *testing.T) {
	term := newTerm(5, 5, 0)
	protectedFillRows(term, protectISO)
	feed(term, peCup(2, 2)+"\x1b[J")
	eraseRWantRows(t, term, "ABC", "DEF", "GHI")
}

// TestProtectedEraseDisplayBelowIgnoredDecSet — ghostty 14992: plain ED0 under the DEC class clears guarded cells below the cursor.
func TestProtectedEraseDisplayBelowIgnoredDecSet(t *testing.T) {
	term := newTerm(5, 5, 0)
	protectedFillRows(term, protectDEC)
	feed(term, peCup(2, 2)+"\x1b[J")
	eraseRWantRows(t, term, "ABC", "D")
}

// TestProtectedEraseDisplayBelowDecsel — ghostty "eraseDisplay below protected attributes respected with force" (15016): DECSED (`CSI ? 0 J`) honors the guard under the DEC class.
func TestProtectedEraseDisplayBelowDecsel(t *testing.T) {
	term := newTerm(5, 5, 0)
	protectedFillRows(term, protectDEC)
	feed(term, peCup(2, 2)+"\x1b[?0J")
	eraseRWantRows(t, term, "ABC", "DEF", "GHI")
}

// TestProtectedEraseDisplayAboveIsoRespected — ghostty 15132.
func TestProtectedEraseDisplayAboveIsoRespected(t *testing.T) {
	term := newTerm(5, 5, 0)
	protectedFillRows(term, protectISO)
	feed(term, peCup(2, 2)+"\x1b[1J")
	eraseRWantRows(t, term, "ABC", "DEF", "GHI")
}

// TestProtectedEraseDisplayAboveDecsel — ghostty "eraseDisplay protected above" (15300, cols=10): the guarded X survives an above-erase straddling it; '9' right of the cursor survives the cursor-row partial. NB divergence (upstream parity, not this feature): ghostty's ED-above clears rows 0..cursor-1 unconditionally, while crane gates that region reset on cursor.row > 1, so with the cursor on row 1 the region arm is skipped and the pre-guard 'A' on row 0 survives even unprotected. The selective arm keeps the plain arm's gate so the two ED shapes stay parallel; the DECSEL-specific shape (guard honored under the DEC class) is what this case pins.
func TestProtectedEraseDisplayAboveDecsel(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "A\r\n123456789")
	feed(term, peCup(2, 6)+protectDEC+"X"+peCup(2, 8)+"\x1b[?1J")
	eraseRWantRows(t, term, "A", "     X  9")
}

// TestProtectedEraseDisplayCompleteDecsel — ghostty "eraseDisplay protected complete" (15230, cols=10): a full-screen selective erase keeps only the guarded cell; the cell written BEFORE the guard was armed dies.
func TestProtectedEraseDisplayCompleteDecsel(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "A\r\n123456789")
	feed(term, peCup(2, 6)+protectDEC+"X"+peCup(2, 4)+"\x1b[?2J")
	eraseRWantRows(t, term, "", "     X")
}

// --- DECALN / RIS ---

// TestProtectedDecalnPreservesPen — ghostty "DECALN resets graphemes with protected mode" (12454) minus the grapheme leg (kitty/2027 clustering is its own family): the E-pattern fill is UNGUARDED (DECALN does not respect protected state, Terminal.zig:3822) while the pen guard and the class survive the pattern load.
func TestProtectedDecalnPreservesPen(t *testing.T) {
	term := newTerm(3, 3, 0)
	feed(term, protectISO+"\x1b#8")
	for row := range 3 {
		for col := range 3 {
			if c := cellAt(term, row, grid.Column(col)); c.Char() != 'E' || c.HasProtected() {
				t.Fatalf("cell (%d,%d) = %q guarded=%v want unguarded E", row, col, c.Char(), c.HasProtected())
			}
		}
	}
	if !penProtected(term) {
		t.Fatal("DECALN must leave the pen guard armed")
	}
	if term.protectedMode != protectedModeISO {
		t.Fatalf("protectedMode = %d want ISO after DECALN", term.protectedMode)
	}
}

// TestProtectedRisReturnsClassToOff — RIS alone lowers the remembered class (ghostty Screen.reset: protected_mode =.off; the Grid.Reset zeroes the cursor templates, dropping the pen guard).
func TestProtectedRisReturnsClassToOff(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, protectDEC)
	feed(term, "\x1bc")
	if penProtected(term) {
		t.Fatal("RIS must drop the pen guard")
	}
	if term.protectedMode != protectedModeOff {
		t.Fatalf("protectedMode = %d want off after RIS", term.protectedMode)
	}
	// Post-RIS erases clear everything again: ABC reads back unguarded (the Reset dropped the template mark), so a home EL0 wipes the whole line.
	feed(term, "ABC"+peCup(1, 1)+"\x1b[K")
	eraseRWantRows(t, term, "")
}

// --- DECSED/DECSEL dispatch shapes ---

// TestProtectedDecselInvalidShape — more than one parameter is an invalid shape (ghostty log-warns and drops): no erase fires, and the unknown seam still observes the sequence.
func TestProtectedDecselInvalidShape(t *testing.T) {
	term := newTerm(5, 10, 0)
	spy := &spyDelegate{}
	term.SetDelegate(spy)
	feed(term, "ABC")
	feed(term, "\x1b[?0;9K") // DECSEL with 2 parameters — invalid
	eraseRWantRows(t, term, "ABC")
	if len(spy.unknowns) < 1 {
		t.Fatalf("the invalid DECSEL shape must fire OnUnknownSequence, got %d", len(spy.unknowns))
	}
}

// TestProtectedDecselNoParamDefaultsRight — `CSI ? K` with the parameter omitted defaults to right (ghostty stream.zig mode 0 default).
func TestProtectedDecselNoParamDefaultsRight(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "12345678")
	feed(term, peCup(1, 6)+protectDEC+"X"+peCup(1, 4)+"\x1b[?K")
	eraseRWantRows(t, term, "123  X")
}

// --- XTCHECKSUM (+0x04 addend) ---

// TestProtectedChecksumNibble — the per-cell guard rides the checksum's video-attribute addend (ghostty xt_checksum.attributes: protected adds 0x04): a guarded 'A' folds to 0x45 and the DEC checksum negates to FFBB; the unguarded mirror stays on the 0x41 base (FFBF).
func TestProtectedChecksumNibble(t *testing.T) {
	term := newXtcTerm(5, 10)
	feed(term, protectDEC+peCup(1, 1)+"A")
	wantReply(t, term, "\x1b[1;1;1;1;1;1*y", "\x1bP1!~FFBB\x1b\\", "guarded A: 0x41+0x04, DEC-negated")
	term = newXtcTerm(5, 10)
	feed(term, "A")
	wantReply(t, term, "\x1b[1;1;1;1;1;1*y", "\x1bP1!~FFBF\x1b\\", "unguarded A: 0x41, DEC-negated")
}
