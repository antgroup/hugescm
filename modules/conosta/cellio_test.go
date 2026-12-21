package conosta

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console"
)

func cell(c byte, a uint16) console.Cell {
	return console.Cell{Rune: uint16(c), Attr: console.Attr(a)}
}

func wideCell(ch uint16, a uint16, lead, hasW bool) console.Cell {
	attr := console.Attr(a)
	if lead {
		attr |= console.CommonLvbLeadingByte
	}
	if hasW {
		attr |= console.CommonLvbTrailingByte
	}
	return console.Cell{Rune: ch, Attr: attr}
}

func TestClampRect(t *testing.T) {
	if got, ok := clampRect(smallRect{Left: 2, Top: 3, Right: 9, Bottom: 8}, 5, 5); !ok || got != (smallRect{Left: 2, Top: 3, Right: 4, Bottom: 4}) {
		t.Errorf("clampRect = %v %v, want {2,3,4,4} clipped", got, ok)
	}
	if got, ok := clampRect(smallRect{Left: 9, Top: 9, Right: 20, Bottom: 20}, 5, 5); ok || got != (smallRect{Left: 9, Top: 9, Right: 4, Bottom: 4}) {
		t.Errorf("empty clamp should be empty, got %v %v", got, ok)
	}
	if rectArea(smallRect{Left: 1, Top: 1, Right: 1, Bottom: 1}) != 1 {
		t.Errorf("single-cell area wrong")
	}
	if rectArea(smallRect{Left: 3, Top: 0, Right: 2, Bottom: 0}) != 0 {
		t.Errorf("inverted rect area must be 0")
	}
}

// TestPackProjectedRegion checks that a right-clipped reply still lands its cells at the original-region stride.
func TestPackProjectedRegion(t *testing.T) {
	orig := smallRect{Left: 0, Top: 0, Right: 3, Bottom: 1} // 4×2 = 8 cells
	final, _ := clampRect(orig, 2, 2)                       // clips to 2×2
	cells := []console.Cell{cell('a', 1), cell('b', 2), cell('c', 3), cell('d', 4)}
	buf := make([]byte, 8*charInfoBytes)
	packProjectedRegion(buf, cells, final, orig)
	if get16At(buf[0:]) != 'a' || get16At(buf[2:]) != 1 {
		t.Errorf("cell (0,0) mispacked: %#x/%#x", get16At(buf[0:]), get16At(buf[2:]))
	}
	if get16At(buf[4:]) != 'b' || get16At(buf[6:]) != 2 {
		t.Errorf("cell (1,0) mispacked: %#x/%#x", get16At(buf[4:]), get16At(buf[6:]))
	}
	if get16At(buf[16:]) != 'c' || get16At(buf[20:]) != 'd' {
		t.Errorf("row-1 cells mispacked (orig stride 4): %#x/%#x", get16At(buf[16:]), get16At(buf[20:]))
	}
	// The cells outside the final region stay zero (row 0 cols 2-3, row 1 cols 2-3).
	if !bytes.Equal(buf[8:16], make([]byte, 8)) || !bytes.Equal(buf[24:32], make([]byte, 8)) {
		t.Errorf("clipped slots must stay zero")
	}
}

func TestUnpackCellInfo(t *testing.T) {
	two := []console.Cell{cell('a', 7), cell('b', 8)}
	buf := make([]byte, 0, 8)
	for _, c := range two {
		buf = append16LE(append16LE(buf, c.Rune), uint16(c.Attr))
	}
	cells, n := unpackCellInfo(append(buf, 0x55), 8) // trailing partial unit ignored
	if n != 2 || len(cells) != 2 || cells[1].Rune != 'b' || uint16(cells[1].Attr) != 8 {
		t.Errorf("unpack = %d %v, want 2 cells", n, cells)
	}
}

func TestLinearRest(t *testing.T) {
	if got := linearRest(4, 3, 2, 1); got != 6 { // inclusive: 2 cells on row 1, then 4 on row 2
		t.Errorf("linearRest = %d, want 6", got)
	}
	if linearRest(4, 3, 4, 0) != 0 || linearRest(4, 3, 0, 3) != 0 || linearRest(4, 3, -1, 0) != 0 {
		t.Errorf("out-of-bounds coords must rest 0")
	}
	if linearRest(4, 3, 0, 0) != 12 {
		t.Errorf("full-buffer walk wrong")
	}
}

func TestPackProjectedStringKinds(t *testing.T) {
	cells := []console.Cell{cell('A', 7), cell('B', 8)}
	if got := packProjectedString(consoleASCII, cells); !bytes.Equal(got, []byte{'A', 'B'}) {
		t.Errorf("ascii = %q", got)
	}
	if got := packProjectedString(consoleAttribute, cells); !bytes.Equal(got, []byte{7, 0, 8, 0}) {
		t.Errorf("attr = %v", got)
	}
	if got := packProjectedString(consoleRealUnicode, cells); !bytes.Equal(got, []byte{'A', 0, 'B', 0}) {
		t.Errorf("unicode = %v", got)
	}
}

// TestScrollPlan checks the conhost clip math for an upward scroll: rows 1..4 copy to 0..3 and the whole source fills.
func TestScrollPlan(t *testing.T) {
	src, dst, fill, move := scrollPlan(smallRect{Left: 0, Top: 0, Right: 4, Bottom: 4}, COORD{X: 0, Y: -1}, nil, 5, 5)
	if !move || src != (smallRect{Left: 0, Top: 1, Right: 4, Bottom: 4}) {
		t.Errorf("copySrc = %v (move %v), want rows 1..4", src, move)
	}
	if dst != (smallRect{Left: 0, Top: 0, Right: 4, Bottom: 3}) {
		t.Errorf("copyDst = %v, want rows 0..3", dst)
	}
	if fill != (smallRect{Left: 0, Top: 0, Right: 4, Bottom: 4}) {
		t.Errorf("fill = %v, want the whole source", fill)
	}
	if _, _, _, move := scrollPlan(smallRect{Left: 0, Top: 0, Right: 4, Bottom: 4}, COORD{X: 0, Y: 0}, nil, 5, 5); move {
		t.Errorf("same-origin scroll must not move")
	}
	if _, _, _, move := scrollPlan(smallRect{Left: 3, Top: 4, Right: 2, Bottom: 4}, COORD{X: 0, Y: -1}, nil, 5, 5); move {
		t.Errorf("inverted source must not move")
	}
}

// TestCmdShimScroll conhost GH#3126 guard shape.
func TestCmdShimScroll(t *testing.T) {
	full := smallRect{Left: 0, Top: 0, Right: 79, Bottom: 24}
	if !isCmdShimScroll(full, COORD{X: 0, Y: -25}, false, 80, 25, 0x20, 0) {
		t.Errorf("cls shim should trigger")
	}
	if isCmdShimScroll(full, COORD{X: 0, Y: -25}, true, 80, 25, 0x20, 0) {
		t.Errorf("cls shim must not trigger with a clip")
	}
	if isCmdShimScroll(full, COORD{X: 1, Y: -25}, false, 80, 25, 0x20, 0) {
		t.Errorf("cls shim must not trigger with a nonzero x")
	}
}

// TestPackProjectedRegionWideFlags: CHAR_INFO carry wide pairing in COMMON_LVB lead/trail bits.
func TestPackProjectedRegionWideFlags(t *testing.T) {
	cells := []console.Cell{wideCell('中', 7, true, false), wideCell('中', 7, false, true)}
	dst := make([]byte, 2*charInfoBytes)
	packProjectedRegion(dst, cells, smallRect{Left: 0, Top: 0, Right: 1, Bottom: 0}, smallRect{Left: 0, Top: 0, Right: 1, Bottom: 0})
	if lead := get16At(dst[2:]); lead&uint16(console.CommonLvbLeadingByte) == 0 || lead&uint16(console.CommonLvbTrailingByte) != 0 {
		t.Fatalf("lead attr = %#04x, want LEADING only", lead)
	}
	if trail := get16At(dst[2+charInfoBytes:]); trail&uint16(console.CommonLvbTrailingByte) == 0 || trail&uint16(console.CommonLvbLeadingByte) != 0 {
		t.Fatalf("trail attr = %#04x, want TRAILING only", trail)
	}
}

// TestUnpackCellInfoWideFlags: the LVB markers survive in the projected attribute word.
func TestUnpackCellInfoWideFlags(t *testing.T) {
	b := make([]byte, 2*charInfoBytes)
	put16At(b, '中')
	put16At(b[2:], uint16(7|console.CommonLvbLeadingByte))
	put16At(b[charInfoBytes:], '中')
	put16At(b[charInfoBytes+2:], uint16(7|console.CommonLvbTrailingByte))
	cells, _ := unpackCellInfo(b, 2)
	if cells[0].Attr&console.CommonLvbTrailingByte != 0 || cells[0].Attr&console.CommonLvbLeadingByte == 0 {
		t.Fatalf("lead = %+v, want LEADING only", cells[0])
	}
	if cells[1].Attr&console.CommonLvbTrailingByte == 0 || cells[1].Attr&console.CommonLvbLeadingByte != 0 {
		t.Fatalf("trail = %+v, want TRAILING only", cells[1])
	}
}

// TestClusterCharInfoProjection: CHAR_INFO reads project a cluster to U+FFFD, never a surrogate half.
func TestClusterCharInfoProjection(t *testing.T) {
	cells := []console.Cell{
		{Rune: 0xFFFD, Attr: 7}, // a cluster projects to U+FFFD
		wideCell('中', 7, true, false),
		wideCell('中', 7, false, true),
		cell('A', 7),
	}
	dst := make([]byte, 4*charInfoBytes)
	packProjectedRegion(dst, cells, smallRect{Left: 0, Top: 0, Right: 3, Bottom: 0}, smallRect{Left: 0, Top: 0, Right: 3, Bottom: 0})
	if got := get16At(dst); got != 0xFFFD {
		t.Fatalf("CHAR_INFO char = %#x, want U+FFFD", got)
	}
}

// TestPackProjectedStringSkipsWideTails: ReadConsoleOutputCharacter drops the duplicate trailing cell and pads an orphan trailing cell at the range head with a space (OpenConsole ReadOutputStringW).
func TestPackProjectedStringSkipsWideTails(t *testing.T) {
	cells := []console.Cell{
		{Rune: '中', Attr: 7},
		wideCell('中', 7, false, true),
		{Rune: 'A', Attr: 7},
	}
	want := append16LE(append16LE(nil, '中'), 'A')
	if got := packProjectedString(consoleRealUnicode, cells); !bytes.Equal(got, want) {
		t.Fatalf("unicode = % x, want % x", got, want)
	}
	orphan := []console.Cell{wideCell('中', 7, false, true), {Rune: 'A', Attr: 7}}
	want = append16LE(append16LE(nil, ' '), 'A')
	if got := packProjectedString(consoleRealUnicode, orphan); !bytes.Equal(got, want) {
		t.Fatalf("orphan unicode = % x, want % x", got, want)
	}
}

// TestConvertCellsAtoW: an A-variant CHAR_INFO row turns GBK byte pairs into one wide glyph and a last-column lead byte into a space (OpenConsole _ConvertCellsToWInplace).
func TestConvertCellsAtoW(t *testing.T) {
	cells := []console.Cell{
		{Rune: 0xd6, Attr: 7},
		{Rune: 0xd0, Attr: 7},
		{Rune: 'A', Attr: 7},
		{Rune: 0xd6, Attr: 7}, // lead byte in the last column
	}
	convertCellsAtoW(cells, 4, 936)
	if cells[0].Rune != '中' || cells[0].Attr&console.CommonLvbLeadingByte == 0 {
		t.Fatalf("lead = %+v, want 中 + LEADING", cells[0])
	}
	if cells[1].Rune != '中' || cells[1].Attr&console.CommonLvbTrailingByte == 0 {
		t.Fatalf("trail = %+v, want 中 + TRAILING", cells[1])
	}
	if cells[2].Rune != 'A' || cells[2].Attr&(console.CommonLvbLeadingByte|console.CommonLvbTrailingByte) != 0 {
		t.Fatalf("ascii = %+v, want A", cells[2])
	}
	if cells[3].Rune != ' ' || cells[3].Attr&(console.CommonLvbLeadingByte|console.CommonLvbTrailingByte) != 0 {
		t.Fatalf("last-column lead = %+v, want a plain space", cells[3])
	}
}

// TestConvertPackedCellInfoA: a packed wide pair converts back to its two DBCS bytes across the pair, and a clipped leading cell falls back to a space with the markers cleared.
func TestConvertPackedCellInfoA(t *testing.T) {
	orig := smallRect{Left: 0, Top: 0, Right: 2, Bottom: 0}
	cells := []console.Cell{
		wideCell('中', 7, true, false),
		wideCell('中', 7, false, true),
		{Rune: 'A', Attr: 7},
	}
	dst := make([]byte, 3*charInfoBytes)
	packProjectedRegion(dst, cells, orig, orig)
	convertPackedCellInfoA(dst, orig, orig, 936)
	if got := get16At(dst[0:]); got != 0xd6 {
		t.Fatalf("lead byte = %#x, want 0xd6", got)
	}
	if got := get16At(dst[charInfoBytes:]); got != 0xd0 {
		t.Fatalf("trail byte = %#x, want 0xd0", got)
	}
	if got := get16At(dst[2*charInfoBytes:]); got != 'A' {
		t.Fatalf("ascii byte = %#x, want 'A'", got)
	}

	// A one-cell read that clips the pair: space + cleared LVB markers.
	clipped := smallRect{Left: 0, Top: 0, Right: 0, Bottom: 0}
	dst = make([]byte, charInfoBytes)
	packProjectedRegion(dst, cells[:1], clipped, clipped)
	convertPackedCellInfoA(dst, clipped, clipped, 936)
	if got := get16At(dst[0:]); got != ' ' {
		t.Fatalf("clipped lead = %#x, want space", got)
	}
	if got := get16At(dst[2:]); got&uint16(console.CommonLvbLeadingByte|console.CommonLvbTrailingByte) != 0 {
		t.Fatalf("clipped lead attr = %#x, markers should be cleared", got)
	}
}
