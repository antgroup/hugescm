package crosswords

import (
	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/graphemes"
)

//go:generate go run ./internal/gen

// plainWideBMPBits/plainWideAstralBits are the static plain-wide class
// (plain_wide_tables.go): one bit per code point, generated from the live
// displaywidth/graphemes properties. Regenerate with `go generate ./modules/vt/crosswords`.

// isPlainWide reports a width-2 rune with no glue class on either side, so any two such runes pair glue-free.
func isPlainWide(r rune) bool {
	return displaywidth.Rune(r) == 2 && !graphemes.GlueAfter(r, r)
}

// plainWide reports whether r can ride a bulk run needing no per-rune width or glue probes.
func plainWide(r rune) bool {
	if r >= 0x3400 && r <= 0x9FFF {
		return true // CJK ideographs: width 2, no glue class
	}
	if u := uint32(r); u < 0x10000 {
		return plainWideBMPBits[u>>3]&(1<<(u&7)) != 0
	}
	if u := uint32(r); u >= 0x1F000 && u < 0x20000 {
		u -= 0x1F000
		return plainWideAstralBits[u>>3]&(1<<(u&7)) != 0
	}
	return false
}
