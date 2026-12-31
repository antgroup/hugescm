package displaywidth

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/graphemes"
)

// String calculates the display width of a string,
// by iterating over grapheme clusters in the string
// and summing their widths.
func String(s string) int {
	return DefaultOptions.String(s)
}

// String calculates the display width of a string, for the given options, by
// iterating over grapheme clusters in the string and summing their widths.
func (options Options) String(s string) int {
	width := 0
	pos := 0

	for pos < len(s) {
		// Try ASCII optimization
		asciiLen := printableASCIILength(s[pos:])
		if asciiLen > 0 {
			width += asciiLen
			pos += asciiLen
			continue
		}

		// Not ASCII, use grapheme parsing
		g := graphemes.FromString(s[pos:])
		g.AnsiEscapeSequences = options.ControlSequences
		g.AnsiEscapeSequences8Bit = options.ControlSequences8Bit

		start := pos

		for g.Next() {
			v := g.Value()
			width += graphemeWidth(v, options)
			pos += len(v)

			// Quick check: if remaining might have printable ASCII, break to outer loop
			if pos < len(s) && s[pos] >= 0x20 && s[pos] <= 0x7E {
				break
			}
		}

		// Defensive, should not happen: if no progress was made,
		// skip a byte to prevent infinite loop. Only applies if
		// the grapheme parser misbehaves.
		if pos == start {
			pos++
		}
	}

	return width
}

// Bytes calculates the display width of a []byte,
// by iterating over grapheme clusters in the byte slice
// and summing their widths.
func Bytes(s []byte) int {
	return DefaultOptions.Bytes(s)
}

// Bytes calculates the display width of a []byte, for the given options, by
// iterating over grapheme clusters in the slice and summing their widths.
func (options Options) Bytes(s []byte) int {
	width := 0
	pos := 0

	for pos < len(s) {
		// Try ASCII optimization
		asciiLen := printableASCIILength(s[pos:])
		if asciiLen > 0 {
			width += asciiLen
			pos += asciiLen
			continue
		}

		// Not ASCII, use grapheme parsing
		g := graphemes.FromBytes(s[pos:])
		g.AnsiEscapeSequences = options.ControlSequences
		g.AnsiEscapeSequences8Bit = options.ControlSequences8Bit

		start := pos

		for g.Next() {
			v := g.Value()
			width += graphemeWidth(v, options)
			pos += len(v)

			// Quick check: if remaining might have printable ASCII, break to outer loop
			if pos < len(s) && s[pos] >= 0x20 && s[pos] <= 0x7E {
				break
			}
		}

		// Defensive, should not happen: if no progress was made,
		// skip a byte to prevent infinite loop. Only applies if
		// the grapheme parser misbehaves.
		if pos == start {
			pos++
		}
	}

	return width
}

// Rune calculates the display width of a rune. You
// should almost certainly use [String] or [Bytes] for
// most purposes.
//
// The smallest unit of display width is a grapheme
// cluster, not a rune. Iterating over runes to measure
// width is incorrect in many cases.
func Rune(r rune) int {
	return DefaultOptions.Rune(r)
}

// Rune calculates the display width of a rune, for the given options.
//
// You should almost certainly use [String] or [Bytes] for most purposes.
//
// The smallest unit of display width is a grapheme cluster, not a rune.
// Iterating over runes to measure width is incorrect in many cases.
func (options Options) Rune(r rune) int {
	if r < utf8.RuneSelf {
		return asciiWidth(byte(r))
	}

	// Surrogates (U+D800-U+DFFF) are invalid UTF-8.
	if r >= 0xD800 && r <= 0xDFFF {
		return 0
	}

	return runeWidth(r, options)
}

// runeWidth is graphemeWidth's verdict for a lone rune; its VS16 and zero-width
// tail arms cannot apply without following bytes.
func runeWidth(r rune, options Options) int {
	prop := property(lookupRune(r))
	if prop.is(_Zero_Width) {
		return 0
	}
	if prop.is(_Wide) {
		return 2
	}
	if options.EastAsianWidth && prop.is(_East_Asian_Ambiguous) {
		return 2
	}
	return 1
}

// lookupRune descends the trie directly from r, mirroring lookup's byte path.
func lookupRune(r rune) uint8 {
	if r < 0 || r > utf8.MaxRune || (r >= 0xD800 && r <= 0xDFFF) {
		r = utf8.RuneError
	}
	switch {
	case r < 0x80:
		return stringWidthValues[r]
	case r < 0x800:
		i := stringWidthIndex[0xC0|byte(r>>6)]
		return lookupValue(uint32(i), 0x80|byte(r&0x3F))
	case r < 0x10000:
		i := stringWidthIndex[0xE0|byte(r>>12)]
		i = stringWidthIndex[uint32(i)<<6+uint32(0x80|byte(r>>6&0x3F))]
		return lookupValue(uint32(i), 0x80|byte(r&0x3F))
	default:
		i := stringWidthIndex[0xF0|byte(r>>18)]
		i = stringWidthIndex[uint32(i)<<6+uint32(0x80|byte(r>>12&0x3F))]
		i = stringWidthIndex[uint32(i)<<6+uint32(0x80|byte(r>>6&0x3F))]
		return lookupValue(uint32(i), 0x80|byte(r&0x3F))
	}
}

// graphemeWidth returns the display width of a grapheme cluster.
// The passed string must be a single grapheme cluster.
func graphemeWidth[T ~string | ~[]byte](s T, options Options) int {
	if len(s) == 0 {
		return 0
	}

	// C1 controls (0x80-0x9F) are zero-width when 8-bit control sequences
	// are enabled. This must be checked before the single-byte optimization
	// below, which would otherwise return width 1 for these bytes.
	if options.ControlSequences8Bit && s[0] >= 0x80 && s[0] <= 0x9F {
		return 0
	}

	// Optimization: single-byte graphemes need no property lookup
	if len(s) == 1 {
		return asciiWidth(s[0])
	}

	// Multi-byte grapheme clusters led by a C0 control (0x00-0x1F)
	if s[0] <= 0x1F {
		return 0
	}

	// Unicode 18 GB9c can create clusters starting with a zero-width
	// InCB=Linker (e.g. Devanagari Virama followed by a consonant). Width
	// is decided by the first visible rune in the cluster.
	p, sz := lookup(s)
	for sz > 0 && property(p).is(_Zero_Width) {
		s = s[sz:]
		if len(s) == 0 {
			return 0
		}
		p, sz = lookup(s)
	}
	prop := property(p)

	if prop.is(_Wide) {
		return 2
	}

	if options.EastAsianWidth && prop.is(_East_Asian_Ambiguous) {
		return 2
	}

	if prop.is(_VS16_Eligible) && sz > 0 && len(s) >= sz+3 && isVS16(s[sz:sz+3]) {
		return 2
	}
	if hasEligibleVS16Pair(s, sz+1) {
		return 2
	}

	// A skin tone modifier asks for its base's emoji form (UTS #51 §2.4), so it widens
	// text-default emoji bases exactly like VS16 does. An orphan modifier attached to a
	// non-base (basco keeps it as a zero-width tail) must not widen that cell.
	if prop.is(_Emoji_Modifier_Base) && hasEmojiModifier(s) {
		return 2
	}

	return 1
}

// EmojiVSBase reports whether r has a valid emoji variation sequence (FE0E/FE0F)
// in emoji-variation-sequences.txt. A selector on any other base is ignored.
func EmojiVSBase(r rune) bool {
	return property(lookupRune(r)).is(_VS16_Eligible)
}

// EmojiModifierBase reports whether r accepts a skin tone modifier (UTS #51).
func EmojiModifierBase(r rune) bool {
	return property(lookupRune(r)).is(_Emoji_Modifier_Base)
}

func asciiWidth(b byte) int {
	if b <= 0x1F || b == 0x7F {
		return 0
	}
	return 1
}

// printableASCIILength returns the length of consecutive printable ASCII bytes
// starting at the beginning of s.
func printableASCIILength[T ~string | ~[]byte](s T) int {
	i := 0
	for ; i < len(s); i++ {
		b := s[i]
		// Printable ASCII is 0x20-0x7E (space through tilde)
		if b < 0x20 || b > 0x7E {
			break
		}
	}

	// If the next byte is non-ASCII (>= 0x80), back off by 1. The grapheme
	// parser may group the last ASCII byte with subsequent non-ASCII bytes,
	// such as combining marks.
	if i > 0 && i < len(s) && s[i] >= 0x80 {
		i--
	}

	return i
}

// isVS16 checks if the slice matches VS16 (U+FE0F) UTF-8 encoding
// (EF B8 8F). It assumes len(s) >= 3.
func isVS16[T ~string | ~[]byte](s T) bool {
	return s[0] == 0xEF && s[1] == 0xB8 && s[2] == 0x8F
}

// hasEmojiModifier reports a skin tone modifier (U+1F3FB–U+1F3FF) in s.
func hasEmojiModifier[T ~string | ~[]byte](s T) bool {
	for i := 0; i+3 < len(s); i++ {
		if s[i] == 0xF0 && s[i+1] == 0x9F && s[i+2] == 0x8F && s[i+3] >= 0xBB && s[i+3] <= 0xBF {
			return true
		}
	}
	return false
}

// hasEligibleVS16Pair returns true if the byte range starting at start
// contains a base+FE0F pair where the base has _VS16_Eligible in trie
// data. It uses IndexByte to skip directly to each 0xEF candidate and
// only loops past candidates that aren't FE0F (e.g. FE0E, fullwidth
// forms) or whose preceding rune is not eligible.
func hasEligibleVS16Pair[T ~string | ~[]byte](s T, start int) bool {
	if start < 0 {
		start = 0
	}
	// 4 = minimum 1-byte base + 3-byte FE0F.
	if len(s) < 4 {
		return false
	}
	for start+2 < len(s) {
		idx := indexByte(s[start:], 0xEF)
		if idx < 0 {
			return false
		}
		i := start + idx
		if i+2 >= len(s) {
			return false
		}
		if !isVS16(s[i:]) || i == 0 {
			start = i + 1
			continue
		}

		j := i - 1
		for j > 0 && (s[j]&0xC0) == 0x80 {
			j--
		}
		p, rsz := lookup(s[j:])
		if rsz > 0 && j+rsz == i && property(p).is(_VS16_Eligible) {
			return true
		}
		start = i + 3
	}
	return false
}

func indexByte[T ~string | ~[]byte](s T, b byte) int {
	switch v := any(s).(type) {
	case string:
		return strings.IndexByte(v, b)
	case []byte:
		return bytes.IndexByte(v, b)
	}
	// Handles named string types (underlying type string).
	return strings.IndexByte(string(s), b)
}

func (props property) is(flag property) bool {
	return props&flag != 0
}
