package graphemes

import "unicode/utf8"

// glue.go — the UAX-29 pair-glue predicate over the SAME trie the segmenter
// walks (GraphemeBreakProperty.txt, Unicode 18.0.0 — the segmenter's own
// table; no second table). RFC 0005's judgment-table source: the terminal
// print path's lookahead asks "does the pair (a, b) GUARANTEE a UAX-29 break"
// — true negative ⇒ the cluster starting at a is the single codepoint a and
// the caller may bypass full segmentation. The predicate answers conservatively
// (glue) for every rule whose verdict needs context the pair cannot see.
//
// Removability (RFC 0005 §7): if the segmenter itself grows a print fast
// path, this predicate is deletable — nothing else consumes it.

// afterGlueSet: properties their SUCCESSOR glues to (X × p ⇒ no break before
// the successor): GB9 (Extend|ZWJ — Variation Selectors are Extend in this
// table), GB9a (SpacingMark).
const afterGlueSet = _Extend | _ZWJ | _SpacingMark

// GlueAfter reports whether a cluster boundary between a and b is NOT
// guaranteed (a conservative yes just sends the caller back to full
// segmentation — the iterator stays the single source of truth). CR/LF/C0/C1
// never reach printable runs (the VT parser executes them before Print), so
// GB3/4/5 need no arms.
//
// Rule walk (every arm names its rule; false ⇒ GB999 decides pair-locally):
//   - afterGlueSet: GB9 / GB9a — b glues backward whatever a is.
//   - _InCBConsonant on b: GB9c's armed-chain state is pair-invisible —
//     conservative (InCB Linker/Extend codes are ⊂ Extend here, GB9 covers
//     them; the consonant is the load-bearing pair-local read).
//   - RI × RI: GB12/13 parity since the last break — conservative (an odd
//     run's pair DOES break, the pair cannot tell).
//   - _Prepend on a: GB9b (Prepend × anything).
//   - _ZWJ on a: GB11's ExtPict lookbehind — conservative (a bare ZWJ after
//     non-ExPict DOES break; the pair cannot see the chain).
//   - GB6/7/8 are pair-local (no lookbehind): spelled exactly — Hangul Jamo
//     chains glue, and a precomposed syllable followed by a non-jamo breaks
//     (Korean text keeps the fast lane).
func GlueAfter(a, b rune) bool {
	if a < 0x80 && b < 0x80 {
		return false
	}
	pb := runeProperty(b)
	if pb.is(afterGlueSet) {
		return true
	}
	if pb.is(_InCBConsonant) {
		return true // GB9c conservative
	}
	pa := runeProperty(a)
	if pa.is(_RegionalIndicator) && pb.is(_RegionalIndicator) {
		return true // GB12/13 conservative
	}
	if pa.is(_Prepend | _ZWJ) {
		return true // GB9b; GB11 conservative
	}
	if pa.is(_L) && pb.is(_L|_V|_LV|_LVT) {
		return true // GB6
	}
	if pa.is(_LV|_V) && pb.is(_V|_T) {
		return true // GB7
	}
	if pa.is(_LVT|_T) && pb.is(_T) {
		return true // GB8
	}
	return false
}

// ExtendedPictographic reports whether r carries the Extended_Pictographic
// property (emoji bases) from the segmenter's own table — the gate the legacy
// terminal print path consults before attaching a variation selector (rio
// mod.rs:3595 / ghostty Terminal.zig:1524 share the same gate).
func ExtendedPictographic(r rune) bool {
	return runeProperty(r).is(_ExtendedPictographic)
}

// EmojiPresentation reports whether r defaults to emoji presentation
// (UTS #51 Emoji_Presentation=Yes) from the segmenter's own table — the gate
// the terminal render path consults when picking a face for a bare cluster
// lead: color faces are preferred for the emoji-presentation set, text faces
// for the rest. VS15/VS16 requests are resolved by the caller before this
// lookup (a selector names its presentation explicitly, overriding the
// default). Regional indicators and skin-tone modifiers carry the property
// with the rest of the emoji-presentation set.
func EmojiPresentation(r rune) bool {
	return runeProperty(r).is(_EmojiPresentation)
}

// runeProperty answers the trie property of one rune, no allocation; an
// unencodable rune answers as RuneError (valid break, width 1) — the same
// answer the segmenter gives the U+FFFD the decoder substitutes.
func runeProperty(r rune) property {
	return lookupRune(r)
}

// lookupRune descends the trie directly from r, mirroring lookup's byte path.
func lookupRune(r rune) property {
	if r < 0 || r > utf8.MaxRune || (r >= 0xD800 && r <= 0xDFFF) {
		r = utf8.RuneError
	}
	switch {
	case r < 0x80:
		return graphemesValues[r]
	case r < 0x800:
		i := graphemesIndex[0xC0|byte(r>>6)]
		return lookupValue(uint32(i), 0x80|byte(r&0x3F))
	case r < 0x10000:
		i := graphemesIndex[0xE0|byte(r>>12)]
		i = graphemesIndex[uint32(i)<<6+uint32(0x80|byte(r>>6&0x3F))]
		return lookupValue(uint32(i), 0x80|byte(r&0x3F))
	default:
		i := graphemesIndex[0xF0|byte(r>>18)]
		i = graphemesIndex[uint32(i)<<6+uint32(0x80|byte(r>>12&0x3F))]
		i = graphemesIndex[uint32(i)<<6+uint32(0x80|byte(r>>6&0x3F))]
		return lookupValue(uint32(i), 0x80|byte(r&0x3F))
	}
}
