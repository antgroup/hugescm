package crosswords

import (
	"math/rand"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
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

func TestPrintSliceASCIIFillMatchesPerRunePrint(t *testing.T) {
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

		a.PrintSliceASCII(str)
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

// TestStoreASCIIMatchesScalar pins the hand-written cell store against base|byte.
func TestStoreASCIIMatchesScalar(t *testing.T) {
	if !asciiStoreEnabled {
		t.Skip("no hand-written ASCII store on this target")
	}
	bases := []grid.Cell{
		0,
		grid.MakeCell(0, 0x1234, 0x5678, 0, grid.WideNarrow),
	}
	for _, base := range bases {
		for n := 1; n <= 1024; n++ {
			src := make([]byte, n)
			for i := range src {
				src[i] = byte(0x20 + (i*37)%0x5F)
			}
			got := make([]grid.Cell, n+3)
			storeASCII(&got[0], string(src), base)
			for i := range n {
				if want := base | grid.Cell(src[i]); got[i] != want {
					t.Fatalf("base %#x n %d i %d: got %#x want %#x", base, n, i, got[i], want)
				}
			}
			for i := n; i < len(got); i++ {
				if got[i] != 0 {
					t.Fatalf("base %#x n %d: wrote past the end at %d", base, n, i)
				}
			}
		}
	}
}

func BenchmarkPrintSliceStoreASCII(b *testing.B) {
	if !asciiStoreEnabled {
		b.Skip("no hand-written ASCII store on this target")
	}
	base := grid.MakeCell(0, 0x1234, 0, 0, grid.WideNarrow)
	for _, n := range []int{32, 120, 1024} {
		src := strings.Repeat("a", n)
		dst := make([]grid.Cell, n)
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			b.SetBytes(int64(n))
			b.ReportAllocs()
			for b.Loop() {
				storeASCII(&dst[0], src, base)
			}
		})
	}
}
