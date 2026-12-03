package crosswords

import (
	"math/rand"
	"strconv"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// printstr_bulk_test.go pins PrintStr bulk path == per-rune Print path.

// stateKebs are applied identically to each terminal before the run.
var stateKebs = []string{
	"",                              // clean
	"\x1b[?7l",                      // DECAWM off — parked wrap class
	"\x1b[4h",                       // IRM insert
	"\x1bN",                         // SS2 single shift (one-shot)
	"\x1b)0\x0e",                    // G1 line-drawing + SO
	"\x1b[?69h\x1b[3;10s",           // DECSLRM margins 3..10
	"中中",                            // wide pair written ahead on row 0
	"\x1b[1;10H",                    // cursor parked on last col (wrap-pending)
	"\x1b[2;2H中",                    // wide pair, cursor mid-pair on spacer
	"\x1b[2;2H中\x1b[2;3H",           // wide pair + cursor ON the spacer col
	"\x1b[?7l\x1b[1;10H",            // parked w/o DECAWM, wrap armed below
	"\x1b[4;3H中中\x1b[4;4H",          // wide pairs with the cursor inside them
	"\x1b[?7l\x1b[4;3H中中\x1b[4;5H",  // parked + wide pairs
	"\x1b[?69h\x1b[2;12s\x1b[3;5H",  // margins 2..12, cursor inside the slice
	"\x1b[?69h\x1b[2;12s\x1b[3;12H", // margins, cursor ON the right margin col
	"\x1bN中",                        // SS2 consumed by wide (arm spent)
}

func TestPrintStrBulkMatchesPerRunePrint(t *testing.T) {
	rng := rand.New(rand.NewSource(20261030))
	rows, cols := 6, 14
	for trial := range 500 {
		a, b := newTerm(rows, cols, 2), newTerm(rows, cols, 2)
		for n := rng.Intn(3) + 1; n > 0; n-- {
			keb := stateKebs[rng.Intn(len(stateKebs))]
			feed(a, keb)
			feed(b, keb)
		}
		n := 1 + rng.Intn(40)
		s := make([]rune, n)
		for i := range s {
			s[i] = rune(0x20 + rng.Intn(0x5F))
		}
		str := string(s)

		a.PrintStrASCII(str)
		for _, c := range s {
			b.Print(c)
		}

		if !sameScreenDamage(a, b, rows, cols) {
			t.Fatalf("trial %d kebs+run: fast != per-rune\n str %q\n a %v\n b %v", trial, str, fmtTerm(a, rows, cols), fmtTerm(b, rows, cols))
		}
	}
}

// TestPrintStrContractKeepsLegacyDefense: hostile input vs per-rune.
func TestPrintStrContractKeepsLegacyDefense(t *testing.T) {
	mixed := []string{
		"abc\x07def",
		"a\x7fb",
		"pc\x1b[2Jq",
		"na\x80\x9cme",
	}
	for _, s := range mixed {
		a, b := newTerm(4, 12, 0), newTerm(4, 12, 0)
		a.PrintStr(s)
		for _, r := range s {
			b.Print(r) // same per-rune ride the contract documents above
		}
		if !sameScreenDamage(a, b, 4, 12) {
			t.Fatalf("PrintStr(%q): defensive path diverged from per-rune", s)
		}
	}
}

// sameScreenDamage folds grid, cursor, wrap, damage -> verdict.
func sameScreenDamage(a, b *Crosswords, rows, cols int) bool {
	sa, sb := snapshotRows(a, rows, cols), snapshotRows(b, rows, cols)
	for r := range sa {
		if len(sa[r]) != len(sb[r]) {
			return false
		}
		for c := range sa[r] {
			if !cellSnapEq(sa[r][c], sb[r][c]) {
				return false
			}
		}
		if rowDirty(a, r) != rowDirty(b, r) {
			return false
		}
	}
	pa, pb := a.grid.CursorPos(), b.grid.CursorPos()
	return pa == pb && a.grid.CursorShouldWrap() == b.grid.CursorShouldWrap() && a.fullDamage == b.fullDamage && a.precedingChar == b.precedingChar
}

func fmtTerm(term *Crosswords, rows, cols int) string {
	out := ""
	for r := range rows {
		row := term.grid.Row(grid.Line(int32(r)))
		line := ""
		for c := range cols {
			cell := row.At(grid.Column(c))
			line += string(cell.Char())
			switch cell.Wide() {
			case grid.WideWide:
				line += "W"
			case grid.WideSpacer:
				line += "s"
			case grid.WideLeadingSpacer:
				line += "L"
			}
		}
		if rowDirty(term, r) {
			line += "*"
		}
		out += line + "\n"
	}
	p := term.grid.CursorPos()
	return out + "cursor=(row=" + strconv.Itoa(int(p.Row)) + ",col=" + strconv.Itoa(int(p.Col)) + ") wrap=" + fmtBool(term.grid.CursorShouldWrap())
}

func fmtBool(x bool) string {
	if x {
		return "1"
	}
	return "0"
}

func cellSnapEq(x, y cellSnap) bool {
	if x.c != y.c || x.wide != y.wide || x.graph != y.graph {
		return false
	}
	if len(x.zw) != len(y.zw) {
		return false
	}
	for i := range x.zw {
		if x.zw[i] != y.zw[i] {
			return false
		}
	}
	return true
}
