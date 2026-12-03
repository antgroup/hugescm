package files

// hexdump_test.go pins the dump layout, the byte classes and the
// tokenizer's ascending ends.

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

// TestHexDumpLine pins the 8+8 layout: offset, two byte groups, the
// ASCII gutter, and the exact 78-column width.
func TestHexDumpLine(t *testing.T) {
	raw := []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	got := hexDumpLine(0, raw)
	want := "00000000  7f 45 4c 46 02 01 01 00  00 00 00 00 00 00 00 00  |.ELF............|"
	if got != want {
		t.Fatalf("hexDumpLine =\n%q\nwant\n%q", got, want)
	}
	if len(got) != hexLineTTL {
		t.Errorf("line width = %d, want %d", len(got), hexLineTTL)
	}
}

// TestHexDumpLineShort pads the last line: the hex cells and the ASCII
// gutter both fill with spaces so every pipe lines up.
func TestHexDumpLineShort(t *testing.T) {
	got := hexDumpLine(0x10, []byte("PNG\x00\x01\x02payload"))
	want := "00000010  50 4e 47 00 01 02 70 61  79 6c 6f 61 64           |PNG...payload   |"
	if got != want {
		t.Fatalf("short line =\n%q\nwant\n%q", got, want)
	}
	if len(got) != hexLineTTL {
		t.Errorf("short line width = %d, want %d", len(got), hexLineTTL)
	}
}

// TestHexDumpText walks the offsets and the line count, and the empty
// slice stays empty (the caller does not build a hex doc for 0B).
func TestHexDumpText(t *testing.T) {
	if got := HexDumpText(nil); got != "" {
		t.Errorf("empty dump = %q, want empty", got)
	}
	raw := make([]byte, 17)
	for i := range raw {
		raw[i] = byte(i)
	}
	lines := strings.Split(HexDumpText(raw), "\n")
	if len(lines) != 2 {
		t.Fatalf("17 bytes made %d lines, want 2", len(lines))
	}
	if !strings.HasPrefix(lines[0], "00000000  ") {
		t.Errorf("first offset = %q", lines[0][:10])
	}
	if !strings.HasPrefix(lines[1], "00000010  ") {
		t.Errorf("second offset = %q", lines[1][:10])
	}
	if len(lines[1]) != hexLineTTL {
		t.Errorf("last line width = %d, want %d", len(lines[1]), hexLineTTL)
	}
}

// TestHexClasses pins the five classes to hexview's own table:
// null/space/print/control/high.
func TestHexClasses(t *testing.T) {
	cases := []struct {
		b    byte
		want hexClass
	}{
		{0x00, hexNull},
		{0x09, hexSpace},
		{0x0a, hexSpace},
		{0x0d, hexSpace},
		{0x1b, hexControl},
		{0x20, hexPrint},
		{'A', hexPrint},
		{0x7e, hexPrint},
		{0x7f, hexControl},
		{0x80, hexHigh},
		{0xff, hexHigh},
	}
	for _, c := range cases {
		if got := hexClassOf(c.b); got != c.want {
			t.Errorf("hexClassOf(%#x) = %d, want %d", c.b, got, c.want)
		}
	}
	if got := hexDisplayByte(0x00); got != '.' {
		t.Errorf("null display = %q, want '.'", got)
	}
	if got := hexDisplayByte('A'); got != 'A' {
		t.Errorf("print display = %q, want 'A'", got)
	}
}

// TestHexTokenizer walks a line's tokens: the offset faint, each hex
// cell and its ASCII character in the byte's class, and the token ends
// strictly ascending (the editor's contract).
func TestHexTokenizer(t *testing.T) {
	line := hexDumpLine(0, []byte("PNG\x00\x01\x02payload"))
	toks, state := hexTokenizer{}.Tokenize(line, 0, nil)
	if state != 0 {
		t.Errorf("tokenizer state = %d, want 0", state)
	}
	if len(toks) == 0 {
		t.Fatal("no tokens")
	}
	last := 0
	for _, tok := range toks {
		if tok.End <= last || tok.End > len(line) {
			t.Fatalf("token end %d out of order after %d (line %d)", tok.End, last, len(line))
		}
		last = tok.End
	}
	if toks[0].Kind != editor.TokenComment || toks[0].End != hexOffsetLen {
		t.Errorf("offset token = %+v, want Comment end %d", toks[0], hexOffsetLen)
	}
	// The first byte 'P' is printable -> TokenText; the null (byte 3)
	// is TokenComment; the control 0x01 is TokenKeyword.
	kindAt := func(byteIndex int) editor.TokenKind {
		start := hexCellStart(byteIndex)
		for _, tok := range toks {
			if tok.End == start+2 {
				return tok.Kind
			}
		}
		t.Fatalf("no token ends at byte %d's cell (%d)", byteIndex, start+2)
		return editor.TokenText
	}
	if k := kindAt(0); k != editor.TokenText {
		t.Errorf("print byte kind = %v, want Text", k)
	}
	if k := kindAt(3); k != editor.TokenComment {
		t.Errorf("null byte kind = %v, want Comment", k)
	}
	if k := kindAt(4); k != editor.TokenKeyword {
		t.Errorf("control byte kind = %v, want Keyword", k)
	}
}
