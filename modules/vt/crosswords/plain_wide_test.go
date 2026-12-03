package crosswords

// plain_wide_test.go pins the generated plain-wide bitmaps to the live
// displaywidth/graphemes properties.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/graphemes"
)

// TestPlainWideTablesMatchProperties fails when the generated table drifted
// from the property data it is derived from.
func TestPlainWideTablesMatchProperties(t *testing.T) {
	check := func(r rune) {
		want := displaywidth.Rune(r) == 2 && !graphemes.GlueAfter(r, r)
		if got := plainWide(r); got != want {
			t.Fatalf("plainWide(%#04x)=%v, properties say %v; run `go generate ./modules/vt/crosswords`", r, got, want)
		}
	}
	for r := range rune(0x10000) {
		check(r)
	}
	for r := rune(0x1F000); r < 0x20000; r++ {
		check(r)
	}
}

// TestPlainWideOutsideWindows pins the safe-false contract outside the
// generated windows: the fast path declines, correctness is unaffected.
func TestPlainWideOutsideWindows(t *testing.T) {
	for _, r := range []rune{0xFFFF + 1, 0x1EFFF, 0x20000, 0x2A6DF, 0x10FFFF} {
		if plainWide(r) {
			t.Fatalf("plainWide(%#x) = true outside the generated windows", r)
		}
	}
}
