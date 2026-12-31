package conosta

import "github.com/antgroup/hugescm/modules/vt/console"

// readface.go projects the model onto CHAR_INFO for the Win32 read APIs.

// toConsoleRect converts a console-model rect to the neutral read-face rect.
//
//nolint:unused // referenced by build-tagged or assembly code
func toConsoleRect(r smallRect) console.Rect {
	return console.Rect{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Bottom}
}

// packProjectedRegion writes CHAR_INFO cells with the original-region stride.
func packProjectedRegion(dst []byte, cells []console.Cell, final, orig smallRect) {
	rw, ow := rectWidth(final), rectWidth(orig)
	if rw <= 0 || ow <= 0 {
		return
	}
	for i, c := range cells {
		y, x := i/rw, i%rw
		at := (int(final.Top)-int(orig.Top)+y)*ow + int(final.Left) - int(orig.Left) + x
		if at*charInfoBytes+charInfoBytes > len(dst) {
			continue
		}
		put16At(dst[at*charInfoBytes:], c.Rune)
		put16At(dst[at*charInfoBytes+2:], uint16(c.Attr))
	}
}

// packProjectedString serializes projected cells per StringType, dropping wide-pair tails like the console model.
func packProjectedString(cellKind uint32, cells []console.Cell) []byte {
	out := make([]byte, 0, len(cells)*2)
	for i, c := range cells {
		if cellKind == consoleAttribute {
			out = append16LE(out, uint16(c.Attr&^(console.CommonLvbLeadingByte|console.CommonLvbTrailingByte)))
			continue
		}
		if c.Attr&console.CommonLvbTrailingByte != 0 {
			if i == 0 {
				if cellKind == consoleASCII {
					out = append(out, ' ')
				} else {
					out = append16LE(out, ' ')
				}
			}
			continue
		}
		if cellKind == consoleASCII {
			out = append(out, byte(c.Rune))
		} else {
			out = append16LE(out, c.Rune)
		}
	}
	return out
}
