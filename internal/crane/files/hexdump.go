package files

// hexdump.go — CH-9a's hex face: the bytes-to-text formatter and the
// editor tokenizer that colours it. The layout is hexview's own 8+8
// split (modules/hexview) without the terminal's box drawing: offset,
// two byte groups, then the ASCII gutter.
//
//	00000000  7f 45 4c 46 02 01 01 00  00 00 00 00 00 00 00 00  |.ELF............|
//
// 16 bytes a line, 78 columns. The editor owns scroll/selection/copy/
// find; this file owns only the characters and the five byte classes
// the colours ride.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

const (
	hexBytesPerLine = 16
	hexLineTTL      = 78 // the full line's byte length (ASCII gutter included)
	hexOffsetLen    = 8
	hexGroupStart   = 10 // after "%08x" + two spaces
	hexAsciiStart   = 61 // after " |"
)

// hexClass is hexview's byte taxonomy (CN/CS/CP/CC/CH): the colour
// voice each byte earns in both the hex and the ASCII columns.
type hexClass byte

const (
	hexNull hexClass = iota
	hexSpace
	hexPrint
	hexControl
	hexHigh
)

// hexClassOf sorts one byte into the five classes.
func hexClassOf(b byte) hexClass {
	switch {
	case b == 0:
		return hexNull
	case b >= 0x09 && b <= 0x0d:
		return hexSpace
	case b >= 0x20 && b <= 0x7e:
		return hexPrint
	case b >= 0x80:
		return hexHigh
	default:
		return hexControl
	}
}

// hexDisplayByte is the ASCII gutter's character: printable bytes as
// themselves, everything else a dot (hexview's displayTable).
func hexDisplayByte(b byte) byte {
	if b >= 0x20 && b <= 0x7e {
		return b
	}
	return '.'
}

// hexCellStart is byte i's first hex digit inside a line.
func hexCellStart(i int) int {
	if i >= 8 {
		return hexGroupStart + i*3 + 1 // the extra group separator
	}
	return hexGroupStart + i*3
}

// hexDumpLine formats one 16-byte chunk at offset off: the hex cells
// pad with spaces, the ASCII gutter with spaces, so every line is
// exactly hexLineTTL bytes and the pipes align.
func hexDumpLine(off int, chunk []byte) string {
	const digits = "0123456789abcdef"
	var b strings.Builder
	b.Grow(hexLineTTL)
	fmt.Fprintf(&b, "%08x", off)
	b.WriteString("  ")
	for i := range hexBytesPerLine {
		if i == 8 {
			b.WriteByte(' ')
		}
		if i < len(chunk) {
			v := chunk[i]
			b.WriteByte(digits[v>>4])
			b.WriteByte(digits[v&0x0f])
			b.WriteByte(' ')
			continue
		}
		b.WriteString("   ")
	}
	b.WriteString(" |")
	for i := range hexBytesPerLine {
		if i < len(chunk) {
			b.WriteByte(hexDisplayByte(chunk[i]))
			continue
		}
		b.WriteByte(' ')
	}
	b.WriteByte('|')
	return b.String()
}

// HexDumpText formats the whole byte slice, lines joined without a
// trailing newline (the reader's line-join law).
func HexDumpText(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw) * 5)
	for off := 0; off < len(raw); off += hexBytesPerLine {
		end := min(off+hexBytesPerLine, len(raw))
		if off > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(hexDumpLine(off, raw[off:end]))
	}
	return b.String()
}

// hexTokenKind maps a byte class onto the editor token kinds the hex
// theme recolours: Comment=faint (null), String=muted (space),
// Keyword=deleText (control), Number=accentText (high), Text=ink
// (print). No new theme colour is minted.
func hexTokenKind(b byte) editor.TokenKind {
	switch hexClassOf(b) {
	case hexNull:
		return editor.TokenComment
	case hexSpace:
		return editor.TokenString
	case hexControl:
		return editor.TokenKeyword
	case hexHigh:
		return editor.TokenNumber
	default:
		return editor.TokenText
	}
}

// hexTokenizer colours one dump line: the offset faint, every hex cell
// and its ASCII character in the byte's class colour. Token.End is a
// byte offset in the line and must ascend, so the hex column is walked
// before the ASCII gutter; a non-dump line (none today) stays plain.
type hexTokenizer struct{}

// HexLanguage is the editor's language for a dump buffer.
var HexLanguage = &editor.Language{Name: "hex", Tokenizer: hexTokenizer{}}

// Tokenize implements editor.Tokenizer.
func (hexTokenizer) Tokenize(line string, state uint64, dst []editor.Token) ([]editor.Token, uint64) {
	if len(line) < hexLineTTL || hexAsciiStart >= len(line) {
		return dst, 0
	}
	// The offset column, faint.
	dst = append(dst, editor.Token{End: hexOffsetLen, Kind: editor.TokenComment})
	// The hex column, in line order.
	for i := range hexBytesPerLine {
		start := hexCellStart(i)
		v, ok := hexByteAt(line, start)
		if !ok {
			continue
		}
		dst = append(dst, editor.Token{End: start + 2, Kind: hexTokenKind(v)})
	}
	// The " |" separator resets the last byte's colour before the ASCII
	// gutter (a control-red pipe would read as content).
	dst = append(dst, editor.Token{End: hexAsciiStart, Kind: editor.TokenComment})
	// The ASCII gutter, one cell per byte.
	for i := range hexBytesPerLine {
		v, ok := hexByteAt(line, hexCellStart(i))
		if !ok {
			continue
		}
		p := hexAsciiStart + i
		if p >= len(line) {
			break
		}
		dst = append(dst, editor.Token{End: p + 1, Kind: hexTokenKind(v)})
	}
	return dst, 0
}

// hexByteAt parses the two hex digits of byte i at start; a padding
// cell (spaces) or a non-hex pair answers ok=false.
func hexByteAt(line string, start int) (byte, bool) {
	if start+1 >= len(line) {
		return 0, false
	}
	hi, ok := hexNibble(line[start])
	if !ok {
		return 0, false
	}
	lo, ok := hexNibble(line[start+1])
	if !ok {
		return 0, false
	}
	return hi<<4 | lo, true
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
