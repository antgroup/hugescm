package crosswords

import (
	"math/rand"
	"testing"

	"github.com/antgroup/hugescm/modules/graphemes"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// printcp_bulk_test.go — the width-class generalization of the printstr_bulk
// differential: printCpBulk (behind PrintCodepoints) must leave
// grid+damage+cursor+precedingChar IDENTICAL to the per-rune shape it replaces
// (printClusterUnits/Print per rune), across the state classes that stress the
// wide lanes — existing wide pairs under and around the write, parked wrap
// (DECAWM off), DECSLRM margins, cluster mode on and off (2027), zero-width and
// glue onsets mixed into the run. The B side rides the per-rune arm verbatim, so
// any seam repair the bulk skips, any wrap dance it dodges, or any damage mark
// it drops fails grid-by-grid.

// cpStateKebs are applied identically (parser feed) to each terminal before the run.
var cpStateKebs = []string{
	"",                             // clean
	"\x1b[?7l",                     // DECAWM off — parked wrap class
	"\x1b[?2027l",                  // legacy per-rune width path
	"\x1b[?69h\x1b[3;10s",          // DECSLRM margins 3..10
	"中中中",                          // wide pairs already on row 0 (redraw over wide)
	"\x1b[2;2H中\x1b[2;3H",          // cursor parked ON a wide spacer
	"\x1b[4;3H中中\x1b[4;4H",         // cursor inside a wide pair
	"\x1b[?7l\x1b[4;3H中中\x1b[4;5H", // parked + wide pairs
	"\x1b[6;1H乙",                   // wide at row edge where the LeadingSpacer seam lives
	"\x1b[2;13H中",                  // wide pair straddling the row edge (cross-row spacer)
}

// cpRunSeeds are the per-trial rune alphabets the fuzz mixes (weighted to keep a
// majority of each trial bulkable so the fast path is the one under test).
var cpRunSeeds = []rune{
	'中', '乙', '文', '世', // wide CJK
	'a', 'Z', '0', ' ', '~', // narrow ASCII
	'☕', '⚡', // ambiguous narrow (EAW band = 1)
	'́', '‍', '️', // zero-width: combining, ZWJ, VS16
}

// TestPrintCpBulkMatchesPerRune fuzzes PrintCodepoints against the per-rune
// reference across mixed-width runs and the state kebs above.
func TestPrintCpBulkMatchesPerRune(t *testing.T) {
	rng := rand.New(rand.NewSource(20261103))
	rows, cols := 6, 14
	for trial := range 600 {
		a, b := newTerm(rows, cols, 2), newTerm(rows, cols, 2)
		for n := rng.Intn(3) + 1; n > 0; n-- {
			keb := cpStateKebs[rng.Intn(len(cpStateKebs))]
			parser.New().Advance(a, []byte(keb))
			parser.New().Advance(b, []byte(keb))
		}
		n := 1 + rng.Intn(50)
		cps := make([]rune, n)
		for i := range cps {
			cps[i] = cpRunSeeds[rng.Intn(len(cpRunSeeds))]
		}

		runPrintCodepoints(a, cps, reference)
		runPrintCodepoints(b, cps, bulk)

		if !sameScreenDamage(a, b, rows, cols) {
			t.Fatalf("trial %d: bulk != per-rune\ncps %q\nkebHead a %v\nb %v\npreChar a=%q b=%q",
				trial, string(cps), fmtTerm(a, rows, cols), fmtTerm(b, rows, cols), a.precedingChar, b.precedingChar)
		}
	}
}

// printMode picks which PrintCodepoints arm a terminal drives.
type printMode int

const (
	bulk printMode = iota
	reference
)

// runPrintCodepoints feeds cps through one mode: bulk rides PrintCodepoints (the
// production path); reference rides printClusterUnits's per-rune shape the bulk
// must equal — printClusterUnits per codepoint with clustering ON, plain Print
// with clustering OFF — bypassing printCpBulk entirely.
func runPrintCodepoints(t *Crosswords, cps []rune, mode printMode) {
	cluster := t.mode.Has(ModeGraphemeCluster)
	for i := 0; i < len(cps); {
		if mode == reference {
			if cluster {
				if i+1 >= len(cps) || !graphemesGlueForTest(cps[i], cps[i+1]) {
					t.printClusterUnits(cps[i], nil, t.cpWidth(cps[i]))
					i++
					continue
				}
				i = t.printClusteredTail(cps, i)
			} else {
				t.Print(cps[i])
				i++
			}
			continue
		}
		t.PrintCodepoints(cps[i:])
		return
	}
}

func graphemesGlueForTest(a, b rune) bool { return graphemes.GlueAfter(a, b) }

// TestPlainWideClass pins the bulk fast path's class: width 2 and glue-free with every other member, covering CJK, fullwidth punctuation, and emoji.
func TestPlainWideClass(t *testing.T) {
	term := newTerm(24, 80, 0)
	for r := rune(0x20); r <= 0x7E; r++ {
		if term.cpWidth(r) != 1 || graphemes.GlueAfter(r, r) {
			t.Fatalf("U+%04X not glue-free width-1 ASCII", r)
		}
	}
	for _, r := range []rune{'中', '。', '，', '「', 'Ａ', '😀', '🚀'} {
		if !plainWide(r) {
			t.Fatalf("U+%04X not plain-wide", r)
		}
		if w := term.cpWidth(r); w != 2 {
			t.Fatalf("U+%04X width %d, want 2", r, w)
		}
	}
	for _, r := range []rune{0x0301, 0xFE0F, 0x200D, 0x1F3FB, 0x1F1E6, 0x1161, 'a', 0x7F} {
		if plainWide(r) {
			t.Fatalf("U+%04X wrongly plain-wide", r)
		}
	}
	for r := rune(0x3400); r <= 0x9FFF; r++ {
		if !isPlainWide(r) {
			t.Fatalf("U+%04X fails the CJK range fast-check", r)
		}
	}
	var sample []rune
	for r := rune(0); r < 0x10000; r += 389 {
		if plainWide(r) {
			sample = append(sample, r)
		}
	}
	for r := rune(0x1F000); r < 0x1FA00; r += 29 {
		if plainWide(r) {
			sample = append(sample, r)
		}
	}
	for _, a := range sample {
		for _, b := range sample {
			if graphemes.GlueAfter(a, b) {
				t.Fatalf("plain-wide pair U+%04X U+%04X glues", a, b)
			}
		}
	}
}

// TestPrintCpBulkMarginEdgeWrapDance pins the one per-rune-only shape at the fit
// edge: a wide pair one cell short of the write limit delegates to Print, whose
// wrap fills a blank (or LeadingSpacer at the screen edge) and lands the pair on
// the next row — byte-for-byte on both sides.
func TestPrintCpBulkMarginEdgeWrapDance(t *testing.T) {
	for _, cols := range []int{4, 12} {
		a, b := newTerm(4, cols, 0), newTerm(4, cols, 0)
		term := "\U0001F600" // 4-cell emoji: wide
		// Fill to leave exactly one cell, then offer a wide pair.
		filler := ""
		for range cols/2 - 1 {
			filler += "中"
		}
		filler += "a"
		for _, s := range []string{filler, term} {
			a.PrintCodepoints([]rune(s))
			runPrintCodepoints(b, []rune(s), reference)
		}
		if !sameScreenDamage(a, b, 4, cols) {
			t.Fatalf("cols=%d: fit-edge wide\na %v\nb %v", cols, fmtTerm(a, 4, cols), fmtTerm(b, 4, cols))
		}
	}
}
