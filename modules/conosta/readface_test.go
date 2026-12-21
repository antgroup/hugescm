package conosta

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console"
)

// TestPackProjectedString pins the StringType projections, including wide-tail dropping.
func TestPackProjectedString(t *testing.T) {
	cells := []console.Cell{
		{Rune: '中', Attr: 7 | console.CommonLvbLeadingByte},
		{Rune: '中', Attr: 7 | console.CommonLvbTrailingByte},
		{Rune: 'A', Attr: 8},
	}
	if got, want := packProjectedString(consoleASCII, cells), []byte{0x2D, 'A'}; !bytes.Equal(got, want) {
		t.Fatalf("ascii = % x, want % x", got, want)
	}
	if got, want := packProjectedString(consoleAttribute, cells), []byte{7, 0, 7, 0, 8, 0}; !bytes.Equal(got, want) {
		t.Fatalf("attr = % x, want % x", got, want)
	}
	if got, want := packProjectedString(consoleRealUnicode, cells), append16LE(append16LE(nil, '中'), 'A'); !bytes.Equal(got, want) {
		t.Fatalf("unicode = % x, want % x", got, want)
	}
}
