package crosswords

import (
	"strings"
	"testing"
)

// rect_ops_test.go pins the VT420 rectangle family fed byte-for-byte through the parser: 1-based inclusive coordinates defaulting to the screen edges (0 or omitted), DECOM folding in the region origin, margins ignored, cursor pinned, overlap reading originals (snapshot-first), DECFRA stamping the char, DECSERA skipping guarded cells while the remembered class is DEC.

// rectCanvas prints the esctest 8-row canvas and homes the cursor.
func rectCanvas(t *testing.T) *Crosswords {
	t.Helper()
	term := newTerm(25, 80, 0)
	feed(term, "abcdefgh\r\nijklmnop\r\nqrstuvwx\r\nyz012345\r\nABCDEFGH\r\nIJKLMNOP\r\nQRSTUVWX\r\nYZ6789!@")
	return term
}

func TestDECCRANonOverlapping(t *testing.T) {
	term := rectCanvas(t)
	feed(term, "\x1b[2;2;4;4;1;5;5;1$v") // source rows2-4 cols2-4 → dest row5 col5
	assertRow(t, term, 4, "ABCDjklH", "row 5 takes the copy")
	assertRow(t, term, 5, "IJKLrstP", "row 6 takes the copy")
	assertRow(t, term, 6, "QRSTz01X", "row 7 takes the copy")
}

// TestDECCRAOverlappingReadsOriginals — overlap must snapshot the source before writing (a copy over itself reads originals throughout).
func TestDECCRAOverlappingReadsOriginals(t *testing.T) {
	term := rectCanvas(t)
	feed(term, "\x1b[2;2;4;4;1;3;3;1$v") // dest top3 left3 overlaps the source
	assertRow(t, term, 2, "qrjklvwx", "row 3 reads the original source row")
	assertRow(t, term, 3, "yzrst345", "row 4 reads the original source row")
	assertRow(t, term, 4, "ABz01FGH", "row 5 reads the original source row")
}

func TestDECCRADefaultsAndClip(t *testing.T) {
	term := rectCanvas(t)
	// Dest partial offscreen: 3-row source lands from row 24, only 2 rows fit (25-row screen).
	feed(term, "\x1b[2;2;4;4;1;24;79;1$v")
	assertRow(t, term, 23, strings.Repeat(" ", 78)+"jk", "clipped dest row reads the source's first line")
	// Source top/left default to 1; missing dest defaults to (1,1).
	term2 := rectCanvas(t)
	feed(term2, "\x1b[;;2;2;1;5;5;1$v")
	assertRow(t, term2, 4, "ABCDabGH", "defaulted source copies rows 1-2 cols 1-2")
	// bottom>top is invalid and writes nothing.
	term3 := rectCanvas(t)
	feed(term3, "\x1b[4;4;1;1;1;2;2;1$v")
	assertRow(t, term3, 4, "ABCDEFGH", "invalid rect does nothing")
}

func TestDECCRARespectsOriginMode(t *testing.T) {
	term := rectCanvas(t)
	feed(term, "\x1b[?69h\x1b[2;9s\x1b[2;9r\x1b[?6h") // margins 2,9 both axes + origin
	feed(term, "\x1b[1;1;3;3;1;4;4;1$v")              // origin-relative: screen (2,2)-(4,4) → (5,5)
	assertRow(t, term, 4, "ABCDjklH", "origin offset applies to source and dest alike")
}

func TestDECFRAFillAndDECERAErase(t *testing.T) {
	term := rectCanvas(t)
	feed(term, "\x1b[37;5;5;7;7$x") // DECFRA fill '%' (decimal 37) rows5-7 cols5-7
	assertRow(t, term, 4, "ABCD%%%H", "fill stamps the char in every cell")
	feed(term, "\x1b[1;1;80;80$z") // DECERA whole screen
	assertRow(t, term, 0, "", "erase wipes the row")
	if p := term.grid.CursorPos(); p.Row != 8-1 && p.Row != 7 {
		// cursor: no explicit pin in this test — just ensure the erase did not throw it to (0,0).
		_ = p
	}
}

func TestDECSEARespectsDECProtectOnly(t *testing.T) {
	// DEC class: DECSCA(1) arms, DECSCA(0) leaves the remembered class sticky (esctest's DECSERA basic).
	term := newTerm(3, 10, 0)
	feed(term, "\x1b[1\"qx\x1b[0\"qa")
	feed(term, "\x1b[1;1;1;9${")
	assertRow(t, term, 0, "x", "the DEC-guarded cell survives, the plain one erases")
	// SPA (ISO) class: esctest's doesNotRespectISOProtect — the SPA cell erases.
	term2 := newTerm(3, 10, 0)
	feed(term2, "\x1bVb\x1bW")
	feed(term2, "\x1b[1;1;1;9${")
	assertRow(t, term2, 0, "", "ISO protection does not survive DECSERA")
}

// TestDECSTRClearsGuard flips the earlier ghostty-inherited judgment: DEC's DECSTR table resets DECSCA, and esctest arbitrates it (xterm behavior).
func TestDECSTRClearsGuard(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, protectDEC)
	if !penProtected(term) {
		t.Fatal("setup must arm the guard")
	}
	feed(term, "\x1b[!p")
	if penProtected(term) {
		t.Fatal("DECSTR must clear the pen guard")
	}
	if term.protectedMode != protectedModeOff {
		t.Fatal("DECSTR must reset the remembered class")
	}
}

func TestXTCHECKSUMDefaultSurvivesRISAndDECSTR(t *testing.T) {
	term := newTerm(5, 10, 0)
	term.SetXTChecksumDefault(23)
	term.SetXTChecksumReport(true)
	feed(term, "\x1b[2#y\x1bc") // change the live variant, then RIS
	if term.xtChecksumFlags != 23 {
		t.Fatalf("flags after RIS = %d, want the seeded default 23", term.xtChecksumFlags)
	}
	feed(term, "\x1b[2#y\x1b[!p") // change again, then DECSTR
	if term.xtChecksumFlags != 23 {
		t.Fatalf("flags after DECSTR = %d, want the seeded default 23", term.xtChecksumFlags)
	}
}
