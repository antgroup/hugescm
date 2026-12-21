package conosta

import (
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// oemEncoders maps Win32 console codepages to x/text encodings; an unmapped CP falls back to Latin-1 low-byte passthrough.
var oemEncoders = map[uint32]encoding.Encoding{
	936:   simplifiedchinese.GBK,
	54936: simplifiedchinese.GB18030,
	950:   traditionalchinese.Big5,
	932:   japanese.ShiftJIS,
	949:   korean.EUCKR,

	874:  charmap.Windows874,
	1250: charmap.Windows1250,
	1251: charmap.Windows1251,
	1252: charmap.Windows1252,
	1253: charmap.Windows1253,
	1254: charmap.Windows1254,
	1255: charmap.Windows1255,
	1256: charmap.Windows1256,
	1257: charmap.Windows1257,
	1258: charmap.Windows1258,

	437: charmap.CodePage437,
	850: charmap.CodePage850,
	852: charmap.CodePage852,
	855: charmap.CodePage855,
	858: charmap.CodePage858,
	860: charmap.CodePage860,
	862: charmap.CodePage862,
	863: charmap.CodePage863,
	865: charmap.CodePage865,
	866: charmap.CodePage866,
}

// encodeOEM converts UTF-16 code units to OEM/ANSI bytes under cp; empty input returns nil, CP 65001/0 is UTF-8 identity, unmapped CP is Latin-1 passthrough.
func encodeOEM(cp uint32, units []uint16) []byte {
	if len(units) == 0 {
		return nil
	}
	s := string(utf16.Decode(units))
	if cp == 65001 || cp == 0 {
		return []byte(s)
	}
	enc, ok := oemEncoders[cp]
	if !ok {
		out := make([]byte, len(units))
		for i, u := range units {
			out[i] = byte(u)
		}
		return out
	}
	b, _ := enc.NewEncoder().Bytes([]byte(s)) // best-effort; unmappable → replacement
	return b
}

// decodeOEM converts OEM/ANSI console bytes to UTF-8 under cp; CP 65001/0 is identity, unmapped CP is Latin-1.
func decodeOEM(cp uint32, b []byte) []byte {
	if len(b) == 0 || cp == 65001 || cp == 0 {
		return b
	}
	enc, ok := oemEncoders[cp]
	if !ok {
		out := make([]byte, 0, len(b)*2)
		for _, c := range b {
			out = utf8.AppendRune(out, rune(c))
		}
		return out
	}
	out, _ := enc.NewDecoder().Bytes(b) // best-effort; invalid sequences → replacement
	return out
}
