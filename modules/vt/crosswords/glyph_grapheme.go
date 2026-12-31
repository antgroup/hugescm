package crosswords

import (
	"sort"

	"github.com/antgroup/hugescm/modules/graphemes"
)

// q;grapheme= support helpers (rio spec §5.3).

var glyphDefaultIgnorableRanges = [][2]rune{
	{0xAD, 0xAD},
	{0x34F, 0x34F},
	{0x61C, 0x61C},
	{0x115F, 0x1160},
	{0x17B4, 0x17B5},
	{0x180B, 0x180F},
	{0x200B, 0x200F},
	{0x202A, 0x202E},
	{0x2060, 0x206F},
	{0x3164, 0x3164},
	{0xFE00, 0xFE0F},
	{0xFEFF, 0xFEFF},
	{0xFFA0, 0xFFA0},
	{0xFFF0, 0xFFF8},
	{0x1BCA0, 0x1BCA3},
	{0x1D173, 0x1D17A},
	{0xE0000, 0xE0FFF},
}

func glyphIsDefaultIgnorable(r rune) bool {
	i := sort.Search(len(glyphDefaultIgnorableRanges), func(i int) bool {
		return glyphDefaultIgnorableRanges[i][1] >= r
	})
	return i < len(glyphDefaultIgnorableRanges) && glyphDefaultIgnorableRanges[i][0] <= r
}

// glyphGraphemeOneCell reports whether the cluster is drawn as one unit in the current mode.
func (t *Crosswords) glyphGraphemeOneCell(cps []rune) bool {
	if len(cps) == 0 {
		return false
	}
	if t.cpWidth(cps[0]) <= 0 {
		return false
	}
	if len(cps) == 1 {
		return true
	}
	if t.mode.Has(ModeGraphemeCluster) {
		if segs := splitOrphanModifiers(cps); len(segs) > 1 {
			return false
		}
		var buf []byte
		for _, r := range cps {
			buf = append(buf, string(r)...)
		}
		count := 0
		for it := graphemes.FromBytes(buf); it.Next(); {
			count++
			if count > 1 {
				seg := it.Value()
				if t.clusterWidth([]rune(string(seg))) > 0 {
					return false
				}
			}
		}
		return count >= 1
	}
	for i := 1; i < len(cps); i++ {
		if t.cpWidth(cps[i]) > 0 {
			return false
		}
	}
	return true
}

func (t *Crosswords) glyphGraphemeStatus(cps []rune) string {
	if len(cps) == 0 || !t.glyphGraphemeOneCell(cps) {
		return ""
	}
	base := uint32(cps[0])
	if t.glossary.contains(base) {
		for _, r := range cps[1:] {
			if !glyphIsDefaultIgnorable(r) {
				return ""
			}
		}
		if t.glyphSystemProbe != nil && t.glyphSystemProbe(cps[0]) {
			return "system,glossary"
		}
		return "glossary"
	}
	if t.glyphGraphemeProbe != nil && t.glyphGraphemeProbe(cps) {
		return "system"
	}
	return ""
}
