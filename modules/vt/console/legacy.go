package console

import "unicode/utf8"

// legacy.go adapts WriteConsole text to VT under conhost's legacy (VT processing off) semantics
// (OpenConsole src/host/_stream.cpp WriteCharsLegacy + src/host/VtIo.cpp SanitizeUCS2).

// dosGlyphs maps C0 controls to the raster-font glyphs conhost prints for them.
var dosGlyphs = [0x20]rune{
	' ', '☺', '☻', '♥', '♦', '♣', '♠', '•', '◘', '○', '◙', '♂', '♀', '♪', '♫', '☼',
	'►', '◄', '↕', '‼', '¶', '§', '▬', '↨', '↑', '↓', '→', '←', '∟', '↔', '▲', '▼',
}

// LegacyOptions selects the conhost legacy text rules.
type LegacyOptions struct {
	Processed  bool // ENABLE_PROCESSED_OUTPUT: keep BS/TAB/CR/BEL and translate LF
	AutoReturn bool // LF gains a CR unless DISABLE_NEWLINE_AUTO_RETURN
}

// LegacyText adapts WriteConsole text to the VT stream under conhost's legacy rules: processed
// output keeps BS/TAB/CR/BEL, translates LF to CRLF unless AutoReturn is off or the previous byte
// was CR, and prints other C0/DEL/C1 controls as glyphs; unprocessed output prints every control
// as its glyph so cell width is preserved.
func LegacyText(b []byte, opts LegacyOptions, prev byte) []byte {
	if len(b) == 0 {
		return b
	}
	out := make([]byte, 0, len(b)+8)
	last := prev
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		b = b[n:]
		if r == utf8.RuneError && n == 1 {
			out = append(out, "�"...)
			last = 0xFF
			continue
		}
		if opts.Processed {
			switch r {
			case 0:
				out = append(out, ' ')
			case '\a', '\b', '\t', '\r':
				out = append(out, byte(r))
			case '\n':
				if opts.AutoReturn && last != '\r' {
					out = append(out, '\r')
				}
				out = append(out, '\n')
			default:
				out = appendSanitized(out, r, false)
			}
		} else {
			out = appendSanitized(out, r, true)
		}
		last = byte(r)
		if r > 0x7F {
			last = 0xFF
		}
	}
	return out
}

// appendSanitized appends r, or its printed glyph for C0/DEL/C1; the strip path also sanitizes C1.
func appendSanitized(out []byte, r rune, c1 bool) []byte {
	switch {
	case r < 0x20:
		return utf8.AppendRune(out, dosGlyphs[r])
	case r == 0x7F:
		return utf8.AppendRune(out, '⌂')
	case c1 && r > 0x7F && r < 0xA0:
		return utf8.AppendRune(out, '?')
	}
	return utf8.AppendRune(out, r)
}
