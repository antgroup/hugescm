package graphemes

// glue_test.go — legacy RFC 0005's judgment-table anchors: the trie's codepoint
// answers and the pair verdicts the lookahead consumes.

import "testing"

// Anchors decoded from the generated trie (each with its operative role):
const (
	cpHan                  = '汉'     // plain W ideograph — no glue class
	cpComma                = ','     // ASCII neutral — no glue class
	cpVirama               = 0x094D  // Devanagari sign virama: Extend|InCBLinker
	cpKa                   = 0x0915  // Devanagari KA: InCBConsonant (GB9c load-bearing)
	cpSpacingMark          = 0x0903  // Devanagari sign visarga: SpacingMark (GB9a)
	cpVS16                 = 0xFE0F  // VS16: Extend (Emoji_Presentation selector)
	cpZWJ                  = 0x200D  // ZWJ: GB9 before, GB11 lookbehind
	cpHeart                = 0x2764  // ❤: ExtendedPictographic
	cpPrepend              = 0x070F  // SYRIAC ABBREVIATION MARK: Prepend (GB9b)
	cpRI                   = 0x1F1E8 // regional indicator R
	cpJamoL                = 0x1100  // HANGUL CHOSEONG KIYEOK: L
	cpJamoV                = 0x1161  // HANGUL JUNGSEONG A: V
	cpJamoT                = 0x11A8  // HANGUL JONGSEONG KIYEOK: T
	cpTagLatnSmall         = 0xE006C // tag l: Extend|InCBExtend (flag tails glue)
	cpTagCancel            = 0xE007F // cancel tag
	cpTextCancelTagControl = 0xE0001 // LANGUAGE TAG: Control — breaks BOTH sides
)

// TestGlueAfterAnchors — lookup half: each named cp answers the glue
// verdicts the break rules demand of the PAIR table.
func TestGlueAfterAnchors(t *testing.T) {
	// Nothing glues to plain text: the pair (Han, Han) and (comma, Han) are
	// the terminal's overwhelmingly common case — the fast lane's fuel.
	for _, b := range []rune{cpHan, cpComma} {
		if GlueAfter(cpHan, b) {
			t.Errorf("GlueAfter(汉, %q) = true, want break (fast lane)", b)
		}
	}
	// (汉, KA): the pair cannot see GB9c's armed-chain state — conservative
	// glue; Indic conjunct runs are rare enough that the fallback cost is nil.
	if !GlueAfter(cpHan, cpKa) {
		t.Error("GlueAfter(汉, KA) = false, want glue (GB9c conservative)")
	}
	// After-side glue (GB9/GB9a): successor is Extend/ZWJ/SpacingMark — the
	// base cannot stand alone.
	for _, b := range []rune{cpVS16, cpZWJ, cpSpacingMark, cpTagLatnSmall, cpVirama} {
		if !GlueAfter(cpHan, b) {
			t.Errorf("GlueAfter(汉, %q) = false, want glue", b)
		}
	}
	// Prepend (GB9b): a prepends anything after it.
	if !GlueAfter(cpPrepend, cpPrepend) {
		t.Error("GlueAfter(Prepend, Prepend) = false, want glue")
	}
	if !GlueAfter(cpPrepend, cpHan) {
		t.Error("GlueAfter(Prepend, 汉) = false, want glue")
	}
	// ZWJ as the CURRENT cp (GB11 lookbehind — conservative fallback).
	if !GlueAfter(cpZWJ, cpHeart) {
		t.Error("GlueAfter(ZWJ, ❤) = false, want glue (GB11 conservative)")
	}
	// RI × RI (GB12/13 parity — conservative either way).
	if !GlueAfter(cpRI, cpRI) {
		t.Error("GlueAfter(RI, RI) = false, want glue (GB12/13 conservative)")
	}
	// Han x RI: no rule — break.
	if GlueAfter(cpHan, cpRI) {
		t.Error("GlueAfter(汉, RI) = true, want break")
	}
	// Hangul Jamo chains — GB6/7/8 are pair-local, so the table is exact:
	for _, pair := range [][2]rune{{cpJamoL, cpJamoV}, {cpJamoV, cpJamoT}} {
		if !GlueAfter(pair[0], pair[1]) {
			t.Errorf("GlueAfter(%q, %q) = false, want glue (GB6/GB7)", pair[0], pair[1])
		}
	}
	if !GlueAfter(0xAC01, cpJamoT) { // precomposed LVT × Jamo T = GB8
		t.Error("GlueAfter(각, Jongseong-T) = false, want glue (GB8)")
	}
	// …and the pairs the rules do NOT name break (Korean syllable text keeps
	// the fast lane):
	for _, pair := range [][2]rune{{cpJamoL, cpHan}, {cpHan, cpJamoT}} {
		if GlueAfter(pair[0], pair[1]) {
			t.Errorf("GlueAfter(%q, %q) = true, want break", pair[0], pair[1])
		}
	}
	if GlueAfter(0xAC00, 0xAC01) { // LV × LVT: named by no rule — break
		t.Error("GlueAfter(가, 각) = true, want break (LV/LVT syllables)")
	}
	// GB9c: virama before a consonant glues (chain); consonant pair breaks
	// only when the chain is unarmed — the pair cannot tell -> glue.
	if !GlueAfter(cpVirama, cpKa) {
		t.Error("GlueAfter(virama, KA) = false, want glue (GB9c chain)")
	}
	if !GlueAfter(cpKa, cpKa) {
		t.Error("GlueAfter(KA, KA) = false, want glue (GB9c chain state is pair-invisible — conservative)")
	}
	// Tag-spec tail glue: the flag ligature's own cp pairs are gb9 Extend —
	// and the cancel tag never glues forward (Control semantics on pairs).
	if GlueAfter(cpTagCancel, cpHan) {
		t.Error("GlueAfter(cancel-tag, 汉) = true, want break")
	}
	if GlueAfter(cpTextCancelTagControl, cpHan) {
		t.Error("GlueAfter(LANGUAGE TAG, 汉) = true, want break (Control semantics)")
	}
}

// TestExtendedPictographic pins the VS gate's anchors: emoji bases carry
// it, plain text never does.
func TestExtendedPictographic(t *testing.T) {
	for _, r := range []rune{0x2764, 0x231A, 0x1F39F} { // ❤ ⌚ 🎟
		if !ExtendedPictographic(r) {
			t.Errorf("ExtendedPictographic(%#U) = false, want true (emoji base)", r)
		}
	}
	for _, r := range []rune{'a', 'x', 0x0023} { // a x #
		if ExtendedPictographic(r) {
			t.Errorf("ExtendedPictographic(%#U) = true, want false (plain text)", r)
		}
	}
}

// TestEmojiPresentation pins the default-presentation gate (emoji-data
// 18.0.0): text-default hearts and hands stay text, watch/face stay emoji.
func TestEmojiPresentation(t *testing.T) {
	for _, r := range []rune{0x270B, 0x1F600, 0x231A, 0x1F1E8} { // ✋ 😀 ⌚ 🇨
		if !EmojiPresentation(r) {
			t.Errorf("EmojiPresentation(%#U) = false, want true (emoji default)", r)
		}
	}
	for _, r := range []rune{0x2764, 0x1F590, 0x0023, 0x0915} { // ❤ 🖐 # क
		if EmojiPresentation(r) {
			t.Errorf("EmojiPresentation(%#U) = true, want false (text default / plain)", r)
		}
	}
}

// BenchmarkGlueAfterASCII prices the ASCII bypass; sink defeats DCE.
func BenchmarkGlueAfterASCII(b *testing.B) {
	sink := false
	i := 0
	for b.Loop() {
		a := rune(0x20 + i%0x5f)
		c := rune(0x20 + (i+7)%0x5f)
		sink = sink || GlueAfter(a, c)
		i++
	}
	if sink {
		b.Fatal("unexpected glue in the ASCII arm")
	}
}

// BenchmarkGlueAfterCJK prices the table path on W-ideograph pairs.
func BenchmarkGlueAfterCJK(b *testing.B) {
	sink := false
	for b.Loop() {
		sink = sink || GlueAfter(cpHan, cpComma)
	}
	if sink {
		b.Fatal("unexpected glue in the CJK arm")
	}
}
