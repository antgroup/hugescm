package graphemes

import "unicode/utf8"

// glue.go — UAX-29 pair-glue predicate over the segmenter's trie; answers
// glue whenever the pair cannot see the rule's verdict.

// afterGlueSet: successor glues — GB9 Extend|ZWJ, GB9a SpacingMark.
const afterGlueSet = _Extend | _ZWJ | _SpacingMark

// GlueAfter reports whether a cluster boundary between a and b is NOT
// guaranteed — a conservative yes just sends the caller back to full
// segmentation. false ⇒ GB999 decides pair-locally: both-ASCII (the hot
// lookup-bypass), afterGlueSet (GB9/9a), b consonant (GB9c), RI × RI
// (GB12/13), a Prepend (GB9b), a ZWJ (GB11), and GB6/7/8 spelled exactly.
// CR/LF/C0/C1 never reach printable runs, so GB3/4/5 need no arms.
func GlueAfter(a, b rune) bool {
	if a < 0x80 && b < 0x80 {
		return false
	}
	if b >= 0 && b < 0x10000 && !bmpBit(&glueSecondBMP, b) {
		if a >= 0 && a < 0x10000 {
			return bmpBit(&glueFirstBMP, a)
		}
		return runeProperty(a).is(glueFirstMask)
	}
	return glueAfterSlow(a, b)
}

const (
	glueSecondMask = afterGlueSet | _InCBConsonant | _RegionalIndicator | _L | _V | _LV | _LVT | _T
	glueFirstMask  = _Prepend | _ZWJ
)

var glueSecondBMP, glueFirstBMP [0x10000 / 8]uint8

func init() {
	for r := range rune(0x10000) {
		p := runeProperty(r)
		if p.is(glueSecondMask) {
			glueSecondBMP[r>>3] |= 1 << (r & 7)
		}
		if p.is(glueFirstMask) {
			glueFirstBMP[r>>3] |= 1 << (r & 7)
		}
	}
}

func bmpBit(bits *[0x10000 / 8]uint8, r rune) bool {
	return bits[r>>3]&(1<<(r&7)) != 0
}

func glueAfterSlow(a, b rune) bool {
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

// IsPrepend reports r's Grapheme_Cluster_Break=Prepend (UAX #29 GB9b).
func IsPrepend(r rune) bool { return runeProperty(r).is(_Prepend) }

// ExtendedPictographic reports r's Extended_Pictographic from the segmenter
// table — the print path's variation-selector attach gate.
func ExtendedPictographic(r rune) bool {
	return runeProperty(r).is(_ExtendedPictographic)
}

// EmojiPresentation reports r's default emoji presentation (UTS #51), the
// render face-pick gate; VS15/VS16 resolve before this lookup.
func EmojiPresentation(r rune) bool {
	return runeProperty(r).is(_EmojiPresentation)
}

// runeProperty answers the trie property of one rune, no allocation; an
// unencodable rune answers as RuneError (valid break, width 1).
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
