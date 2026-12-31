package conosta

import (
	"unicode/utf16"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/console"
)

// cellio.go holds the pure data-plane pieces of the L2 cell/char APIs: SMALL_RECT clamping, CHAR_INFO packing, linear-cell walking, and emitted VT runs.

// CONSOLE_* ElementType for FillConsoleOutput (conmsgl2.h:35-38): ASCII = one OEM/ANSI byte; REAL/FALSE_UNICODE = one UTF-16 unit; ATTRIBUTE = the attribute WORD.
const (
	consoleASCII        uint32 = 0x1
	consoleRealUnicode  uint32 = 0x2
	consoleAttribute    uint32 = 0x3
	consoleFalseUnicode uint32 = 0x4
)

// utf16UnitToUTF8 returns the UTF-8 encoding of one UTF-16 unit (lone surrogate → U+FFFD).
//
//nolint:unused // referenced by build-tagged or assembly code
func utf16UnitToUTF8(u uint16) []byte { return appendUTF16Unit(nil, u) }

// appendUTF16Unit appends u's UTF-8 encoding, mapping a lone surrogate to U+FFFD, without a per-cell slice.
//
//nolint:unused // called through utf16UnitToUTF8, which Windows api_handlers.go uses
func appendUTF16Unit(b []byte, u uint16) []byte {
	r := rune(u)
	if utf16.IsSurrogate(r) {
		return utf8.AppendRune(b, utf8.RuneError)
	}
	return utf8.AppendRune(b, r)
}

// smallRect is Win32 SMALL_RECT {Left, Top, Right, Bottom}, 8 bytes.
type smallRect struct {
	Left, Top, Right, Bottom int16
}

// charInfoBytes is the Win64 CHAR_INFO size (2-byte unit + 2-byte attribute WORD).
const charInfoBytes = 4

// COMMON_LVB lead/trail byte markers (wincon.h); CHAR_INFO carries wide-cell pairing in the attribute WORD.
const (
	commonLvbLeadingByte  = 0x0100
	commonLvbTrailingByte = 0x0200
)

// rectArea returns the inclusive cell count r covers, 0 when impossible.
func rectArea(r smallRect) int {
	if r.Left > r.Right || r.Top > r.Bottom {
		return 0
	}
	return int(r.Right-r.Left+1) * int(r.Bottom-r.Top+1)
}

// rectWidth returns the inclusive width of r.
func rectWidth(r smallRect) int { return int(r.Right - r.Left + 1) }

// clampRect clips an inclusive region to the W×H grid (conhost Viewport intersection); ok=false when nothing remains.
func clampRect(r smallRect, w, h int16) (smallRect, bool) {
	if r.Left < 0 {
		r.Left = 0
	}
	if r.Top < 0 {
		r.Top = 0
	}
	if r.Right >= w {
		r.Right = w - 1
	}
	if r.Bottom >= h {
		r.Bottom = h - 1
	}
	return r, rectArea(r) > 0
}

// unpackCellInfo decodes client CHAR_INFO bytes into linear cells, keeping the LVB pair markers.
func unpackCellInfo(b []byte, n int) ([]console.Cell, int) {
	if n < 0 || n > len(b)/charInfoBytes {
		n = len(b) / charInfoBytes
	}
	cells := make([]console.Cell, n)
	for i := range n {
		attr := get16At(b[i*charInfoBytes+2:])
		cells[i] = console.Cell{Rune: get16At(b[i*charInfoBytes:]), Attr: console.Attr(attr)}
	}
	return cells, n
}

// linearRest returns how many cells a row-major walk reaches from (x, y) before the W×H buffer ends.
func linearRest(w, h, x, y int) int {
	if x < 0 || y < 0 || x >= w || y >= h {
		return 0
	}
	return (w - x) + w*(h-1-y)
}

// put16At writes a little-endian 16-bit value into a fixed slice.
func put16At(b []byte, v uint16) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
}

// append16LE appends a little-endian 16-bit value.
func append16LE(b []byte, v uint16) []byte {
	return append(b, byte(v), byte(v>>8))
}

// get16At reads a little-endian 16-bit value.
func get16At(b []byte) uint16 {
	return uint16(b[0]) | uint16(b[1])<<8
}

// scrollPlan computes conhost ScrollConsoleScreenBufferWImpl geometry (getset.cpp:944-1005) in grid-frame rects.
func scrollPlan(source smallRect, dest COORD, clip *smallRect, w, h int16) (copySrc, copyDst, fill smallRect, move bool) {
	if source.Left > source.Right || source.Top > source.Bottom {
		return smallRect{}, smallRect{}, smallRect{}, false
	}
	if source.Left == dest.X && source.Top == dest.Y {
		return smallRect{}, smallRect{}, smallRect{}, false
	}
	dx := dest.X - source.Left
	dy := dest.Y - source.Top
	clipV := smallRect{Left: 0, Top: 0, Right: w - 1, Bottom: h - 1}
	if clip != nil {
		var ok bool
		clipV, ok = clampRect(*clip, w, h)
		if !ok {
			clipV = smallRect{}
		}
	}
	fillV, fillOK := clampRect(source, w, h)
	// clip offset by (source − target)
	back := smallRect{
		Left:   clipV.Left - dx,
		Top:    clipV.Top - dy,
		Right:  clipV.Right - dx,
		Bottom: clipV.Bottom - dy,
	}
	srcV, _ := clampRect(source, w, h)
	copySrc, copyOK := intersectRect(srcV, back)
	if copyOK {
		copyDst = smallRect{
			Left:   copySrc.Left + dx,
			Top:    copySrc.Top + dy,
			Right:  copySrc.Right + dx,
			Bottom: copySrc.Bottom + dy,
		}
		if _, inside := clampRect(copyDst, w, h); !inside {
			copyDst = smallRect{}
			copyOK = false
		}
	}
	if !fillOK || rectArea(fillV) == 0 {
		return copySrc, copyDst, smallRect{}, copyOK
	}
	return copySrc, copyDst, fillV, copyOK
}

// intersectRect intersects two inclusive rects (viewport Clamp math).
func intersectRect(a, b smallRect) (smallRect, bool) {
	r := smallRect{
		Left:   max(a.Left, b.Left),
		Top:    max(a.Top, b.Top),
		Right:  min(a.Right, b.Right),
		Bottom: min(a.Bottom, b.Bottom),
	}
	if r.Left > r.Right || r.Top > r.Bottom {
		return smallRect{}, false
	}
	return r, true
}

// isCmdShimScroll mirrors conhost's `cls` shim: whole-buffer source, target far above the buffer, no clip, space + current attrs.
func isCmdShimScroll(source smallRect, dest COORD, clip bool, w, h int16, fillChar, fillAttrs uint16) bool {
	full := source.Left <= 0 && source.Top <= 0 && source.Right >= w-1 && source.Bottom >= h-1
	return full && dest.X == 0 && dest.Y <= -h &&
		!clip && fillChar == 0x20 && fillAttrs == 0
}

// dbcsLeadByte reports whether b starts a two-byte DBCS character under cp.
func dbcsLeadByte(cp uint32, b byte) bool {
	switch cp {
	case 932: // Shift-JIS
		return (b >= 0x81 && b <= 0x9f) || (b >= 0xe0 && b <= 0xfc)
	case 936, 949, 950: // GBK, UHC, Big5
		return b >= 0x81 && b <= 0xfe
	case 1361: // Johab
		return (b >= 0x84 && b <= 0xd3) || (b >= 0xd8 && b <= 0xde) || (b >= 0xe0 && b <= 0xf9)
	}
	return false
}

// firstUnit decodes the first UTF-16 unit of an OEM-converted byte string (space when undecodable).
func firstUnit(s []byte) uint16 {
	r, _ := utf8.DecodeRune(s)
	switch {
	case r == utf8.RuneError && len(s) == 0:
		return ' '
	case r > 0xFFFF:
		return 0xFFFD
	}
	return uint16(r)
}

// convertCellsAtoW converts A-variant cells in place, pairing a DBCS lead byte with the next cell as one wide glyph.
func convertCellsAtoW(cells []console.Cell, width int, cp uint32) {
	if width <= 0 || len(cells) == 0 {
		return
	}
	lt := console.CommonLvbLeadingByte | console.CommonLvbTrailingByte
	for y := 0; y*width < len(cells); y++ {
		row := cells[y*width : min((y+1)*width, len(cells))]
		for x := 0; x < len(row); x++ {
			c := &row[x]
			c.Attr &^= lt
			b := byte(c.Rune)
			if !dbcsLeadByte(cp, b) {
				c.Rune = firstUnit(decodeOEM(cp, []byte{b}))
				continue
			}
			if x >= len(row)-1 {
				c.Rune = ' ' // a lead byte in the last column has no pair
				continue
			}
			nxt := &row[x+1]
			nxt.Attr &^= lt
			u := firstUnit(decodeOEM(cp, []byte{b, byte(nxt.Rune)}))
			c.Rune = u
			c.Attr |= console.CommonLvbLeadingByte
			nxt.Rune = u
			nxt.Attr |= console.CommonLvbTrailingByte
			x++
		}
	}
}

// encodeUnitA encodes one UTF-16 unit under cp, falling back to '?' (never empty).
func encodeUnitA(cp uint32, u uint16) []byte {
	b := encodeOEM(cp, []uint16{u})
	if len(b) == 0 {
		return []byte{'?'}
	}
	if len(b) > 2 {
		b = b[:2]
	}
	return b
}

// convertPackedCellInfoA converts a packed Unicode CHAR_INFO image to A-variant bytes in place, spreading a lead over its pair.
func convertPackedCellInfoA(dst []byte, final, orig smallRect, cp uint32) {
	rw, ow := rectWidth(final), rectWidth(orig)
	if rw <= 0 || ow <= 0 {
		return
	}
	at := func(x, y int) int {
		return ((y-int(orig.Top))*ow + x - int(orig.Left)) * charInfoBytes
	}
	for y := int(final.Top); y <= int(final.Bottom); y++ {
		for x := int(final.Left); x <= int(final.Right); x++ {
			off := at(x, y)
			attr := get16At(dst[off+2:])
			switch {
			case attr&commonLvbLeadingByte != 0 && x < int(final.Right):
				b := encodeUnitA(cp, get16At(dst[off:]))
				put16At(dst[off:], uint16(b[0]))
				var b1 uint16
				if len(b) > 1 {
					b1 = uint16(b[1])
				}
				put16At(dst[at(x+1, y):], b1)
				x++
			case attr&commonLvbLeadingByte != 0:
				// A leading cell at the region edge has no trailing partner: return a space.
				put16At(dst[off:], ' ')
				put16At(dst[off+2:], attr&^(commonLvbLeadingByte|commonLvbTrailingByte))
			case attr&commonLvbTrailingByte != 0:
				// Consumed with its leading cell.
			default:
				b := encodeUnitA(cp, get16At(dst[off:]))
				put16At(dst[off:], uint16(b[0]))
			}
		}
	}
}
