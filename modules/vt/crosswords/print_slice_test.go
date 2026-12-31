package crosswords

import (
	"math/rand"
	"testing"

	"github.com/antgroup/hugescm/modules/graphemes"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// printcp_bulk_test.go — the width-class generalization of the printstr_bulk
// differential: printSliceFast (behind PrintSlice) must leave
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

// TestPrintSliceFastMatchesPerRune fuzzes PrintSlice against the per-rune
// reference across mixed-width runs and the state kebs above.
func TestPrintSliceFastMatchesPerRune(t *testing.T) {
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

		runPrintSlice(a, cps, reference)
		runPrintSlice(b, cps, bulk)

		if !sameScreenDamage(a, b, rows, cols) {
			t.Fatalf("trial %d: bulk != per-rune\ncps %q\nkebHead a %v\nb %v\npreChar a=%q b=%q",
				trial, string(cps), fmtTerm(a, rows, cols), fmtTerm(b, rows, cols), a.precedingChar, b.precedingChar)
		}
	}
}

// printMode picks which PrintSlice arm a terminal drives.
type printMode int

const (
	bulk printMode = iota
	reference
)

// runPrintSlice feeds cps through one mode: bulk rides PrintSlice (the
// production path); reference rides printClusterUnits's per-rune shape the bulk
// must equal — printClusterUnits per codepoint with clustering ON, plain Print
// with clustering OFF — bypassing printSliceFast entirely.
func runPrintSlice(t *Crosswords, cps []rune, mode printMode) {
	cluster := t.mode.Has(ModeGraphemeCluster)
	for i := 0; i < len(cps); {
		if mode == reference {
			if t.continueCluster(cps[i]) {
				i++
				continue
			}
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
		t.PrintSlice(cps[i:])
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

// TestPrintSliceFastMixedWideRuns pins the in-run plain-wide fast path: wide runs after narrow text must still match the per-rune reference at row edges, odd remaining widths, margins, and cluster mode.
func TestPrintSliceFastMixedWideRuns(t *testing.T) {
	runs := []string{
		"中a中b中", "abc中中中def", "中 中 中", "a中b中c中d", "中中 a中中 b中",
		"😀x😀yz😀", "a中中中中b", "中中中 a", "a 中中中", "。a。b。",
		"中a", "a中", "中中a", "a中中", "中中中", "aaaa", "中a中a中a中a中a中a",
		"e\u0301x", "a\u0301中", "中\u0301a", "👍\ufe0fa", "a👍\ufe0f", "中👍\ufe0f中", "👍\ufe0f中", "中👍\ufe0f",
	}
	for _, keb := range []string{"", "\x1b[?7l", "\x1b[?2027l", "\x1b[?69h\x1b[3;5s"} {
		for _, cols := range []int{4, 5, 6, 12} {
			for _, run := range runs {
				a, b := newTerm(6, cols, 2), newTerm(6, cols, 2)
				parser.New().Advance(a, []byte(keb))
				parser.New().Advance(b, []byte(keb))
				runPrintSlice(a, []rune(run), bulk)
				runPrintSlice(b, []rune(run), reference)
				if !sameScreenDamage(a, b, 6, cols) {
					t.Fatalf("keb %q cols %d run %q: bulk != per-rune\na %v\nb %v",
						keb, cols, run, fmtTerm(a, 6, cols), fmtTerm(b, 6, cols))
				}
			}
		}
	}
}

// TestPrintSliceFastMarginEdgeWrapDance pins the one per-rune-only shape at the fit
// edge: a wide pair one cell short of the write limit delegates to Print, whose
// wrap fills a blank (or LeadingSpacer at the screen edge) and lands the pair on
// the next row — byte-for-byte on both sides.
func TestPrintSliceFastMarginEdgeWrapDance(t *testing.T) {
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
			a.PrintSlice([]rune(s))
			runPrintSlice(b, []rune(s), reference)
		}
		if !sameScreenDamage(a, b, 4, cols) {
			t.Fatalf("cols=%d: fit-edge wide\na %v\nb %v", cols, fmtTerm(a, 4, cols), fmtTerm(b, 4, cols))
		}
	}
}

// TestPrintSliceFastTextBlockPrefix pins the width record for a homogeneous prefix cut short by a text block: the bulk must count the prefix without a stale per-unit buffer.
func TestPrintSliceFastTextBlockPrefix(t *testing.T) {
	for _, cols := range []int{12, 16} {
		for _, run := range []string{"abcdefgh", "abcd中efg", "ab😀cdefg"} {
			a, b := newTerm(4, cols, 0), newTerm(4, cols, 0)
			for _, term := range []*Crosswords{a, b} {
				feed(term, "\x1b[3;5H"+osc66("s=2", "Z")+"\x1b[3;1H")
			}
			runPrintSlice(a, []rune(run), bulk)
			runPrintSlice(b, []rune(run), reference)
			if !sameScreenDamage(a, b, 4, cols) {
				t.Fatalf("cols=%d run=%q: bulk != per-rune\na %v\nb %v", cols, run, fmtTerm(a, 4, cols), fmtTerm(b, 4, cols))
			}
		}
	}
}
