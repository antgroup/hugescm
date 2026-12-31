package crosswords

// grapheme_parity_test.go: legacy RFC 0005 parity gate, lookahead print vs legacy.

import (
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// legacyPrintSlice: pre-RFC-0005 PrintSlice body (parity oracle).
func legacyPrintSlice(t *Crosswords, cps []rune) {
	if !t.mode.Has(ModeGraphemeCluster) {
		for _, cp := range cps {
			t.Print(cp)
		}
		return
	}
	i := 0
	for i < len(cps) && t.continueCluster(cps[i]) {
		i++
	}
	g := t.widthOptions().StringGraphemes(string(cps[i:]))
	for g.Next() {
		t.printClusterRun([]rune(g.Value()))
	}
}

// termCellDump renders char + wide + extras + grapheme identity per cell.
func termCellDump(t *Crosswords) string {
	rows := t.grid.ScreenLines()
	cols := t.grid.Columns()
	out := ""
	for r := range rows {
		for c := range cols {
			cell := cellAt(t, r, grid.Column(c))
			w := "."
			switch cell.Wide() {
			case grid.WideWide:
				w = "W"
			case grid.WideSpacer:
				w = "s"
			case grid.WideLeadingSpacer:
				w = "l"
			}
			mark := ""
			if cell.Marks()&grid.FlagGrapheme != 0 {
				mark = "G"
			}
			out += fmt.Sprintf("%U%s%s%q", cell.Char(), w, mark, string(extrasOf(t, r, c)))
		}
	}
	return out
}

// runParity drives one corpus case through both lanes, compares grids.
func runParity(t *testing.T, name string, ops []string) {
	t.Helper()
	legacy, next := newTerm(4, 20, 2), newTerm(4, 20, 2)
	for _, op := range ops {
		legacyPrintSlice(legacy, []rune(op))
		next.PrintSlice([]rune(op))
	}
	if a, b := termCellDump(legacy), termCellDump(next); a != b {
		t.Fatalf("%s: cell dump diverged\n legacy: %s\n new:    %s", name, a, b)
	}
	if a, b := altPlain(legacy), altPlain(next); a != b {
		t.Fatalf("%s: text diverged\n legacy: %q\n new:    %q", name, a, b)
	}
}

// TestGraphemeParityGlueClasses - the legacy RFC 0005 corpus of glue-class shapes.
func TestGraphemeParityGlueClasses(t *testing.T) {
	for _, tc := range []struct {
		name string
		runs []string
	}{
		// Plain CJK/ASCII bulk: the fast lane's fuel — every pair breaks.
		{"plain cjk", []string{"中文汉字测试行数一二三四"}},
		{"ascii bulk", []string{"hello terminal world 0123456789"}},
		{"mixed ascii+cjk", []string{"find: 中文匹配第2行"}},
		// Extend samples (Mn/Mc/Me): far side of the base must still glue.
		{"mn combining acute", []string{"é café"}},
		// visarga after vowel; doubled runs at a proven boundary
		{"mc spacing mark", []string{"अः", "अअ"}},
		{"me enclosing", []string{"a⃝"}},
		{"cjk base + yin-yang circle", []string{"汉⃝"}},
		// VS1..VS16 on eligible and ineligible bases, lone-VS anchor case.
		{"vs16 emoji presentation", []string{"❤\ufe0f"}},
		{"vs15 text presentation", []string{"❤︎"}},
		{"vs1..vs16 ladder", []string{"△︀︁︂︃"}},
		{"lone vs (orphan at run head)", []string{"\ufe0f next"}},
		{"lone vs after text", []string{"ok \ufe0f"}},
		// ZWJ emoji families: GB9 + GB11 (ExPict Extend* ZWJ × ExtPict).
		{"zwj heart-on-fire", []string{"❤\u200d\U0001F525"}},
		{"zwj family", []string{"\U0001F468\u200d\U0001F469\u200d\U0001F467"}},
		{"zwj family + text tail", []string{"\U0001F468\u200d\U0001F469\u200d\U0001F467 and 中文"}},
		{"zwj after non-extpict (gb999 break anchor)", []string{"汉\u200d汉"}},
		// Regional indicators: GB12/13 parity; odd run is the anchor.
		{"ri pair", []string{"\U0001F1E8\U0001F1F3"}},
		{"ri triple (odd run)", []string{"\U0001F1E8\U0001F1F3\U0001F1E8"}},
		{"ri quad", []string{"\U0001F1E8\U0001F1F3\U0001F1E8\U0001F1F3"}},
		{"ri pair + cjk", []string{"\U0001F1E8\U0001F1F3中国"}},
		// Hangul Jamo: GB6/7/8 chains and a lone Jamo T orphan.
		{"jamo lv+T", []string{"각"}},
		{"jamo L+V+T syllable-build", []string{"각"}},
		{"precomposed syllable + next", []string{"각가 가 각"}},
		{"lone jamo T (orphan)", []string{"ᆨ after"}},
		// GB9c InCB: Devanagari virama/consonant conjunct chains.
		{"incb ka+virama+kha", []string{"क्ख"}},
		{"incb vowel+virama+consonant", []string{"अ्क"}},
		{"incb bare consonant pair", []string{"कख"}},
		// Flag tags (Extend tails) and Language Tag control (breaks both).
		{"tag flag", []string{"\U0001F3F4\U000E0067\U000E0062\U000E0073\U000E0063\U000E0074\U000E007F"}},
		{"language tag control", []string{"a\U000E0001b"}},
		// Justified text / grapheme attach: both print paths attach identically.
		{"lone combining at run head", []string{"́abc"}},
		{"combining after cjk", []string{"中́文"}},
		// Multi-run seams: VS at run edge reproduces identically in both lanes.
		{"heart vs across runs", []string{"❤", "\ufe0f"}},
		{"zwj family across runs", []string{"\U0001F468\u200d", "\U0001F469\u200d", "\U0001F467"}},
		{"ri across runs", []string{"\U0001F1E8", "\U0001F1F3"}},
		{"graduated cjk then mark then cjk", []string{"中文", "́", "中文"}},
		// Review-round corpus hardening (the named follow-up shapes):
		{"keycap splice", []string{"1\ufe0f⃣"}},
		{"extpict skin zwj extpict 4-chain", []string{"✌🏻\u200d✌"}},
		{"vs16 on ri pair base", []string{"\U0001F1E8\U0001F1F3\ufe0f"}},
		{"incb chain with interposed extend", []string{"क़्क"}},
		{"fffd adjacency to glue class", []string{"汉�", "�̈", "�汉"}},
		{"extpict extend chain then zwj extpict", []string{"👍🏽\u200d👍"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runParity(t, tc.name, tc.runs)
		})
	}
}

// TestGraphemeParityWrapCrossing: wide clusters straddling wrap identical.
func TestGraphemeParityWrapCrossing(t *testing.T) {
	legacy, next := newTerm(4, 8, 0), newTerm(4, 8, 0)
	cps := []rune("中文中❤\ufe0f文\U0001F468\u200d\U0001F469\u200d\U0001F467中")
	legacyPrintSlice(legacy, cps)
	next.PrintSlice(cps)
	if a, b := termCellDump(legacy), termCellDump(next); a != b {
		t.Fatalf("wrap-crossing cells diverged:\n legacy: %s\n new:    %s", a, b)
	}
	if a, b := altPlain(legacy), altPlain(next); a != b {
		t.Fatalf("wrap-crossing text diverged: %q vs %q", a, b)
	}
}

// TestGraphemeParityLegacyMode: clustering OFF, per-rune Print both lanes.
func TestGraphemeParityLegacyMode(t *testing.T) {
	legacy, next := newTerm(2, 12, 0), newTerm(2, 12, 0)
	for _, term := range []*Crosswords{legacy, next} {
		feed(term, "\x1b[?2027l")
	}
	cps := []rune("\U0001F468\u200d\U0001F469中文")
	legacyPrintSlice(legacy, cps)
	next.PrintSlice(cps)
	if a, b := altPlain(legacy), altPlain(next); a != b {
		t.Fatalf("legacy-mode text diverged: %q vs %q", a, b)
	}
	if a, b := termCellDump(legacy), termCellDump(next); a != b {
		t.Fatalf("legacy-mode cells diverged:\n legacy: %s\n new:    %s", a, b)
	}
}
