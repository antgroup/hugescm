package crosswords

// StandardCharset is a designated graphic character set; the DEC special line-drawing map is verbatim (tmux/vim borders depend on it).
type StandardCharset uint8

const (
	// StdAscii is the default graphic set (US ASCII).
	StdAscii StandardCharset = iota
	// StdSpecialCharacterAndLineDrawing is the DEC Special Graphics and Line Drawing set (ESC ( 0).
	StdSpecialCharacterAndLineDrawing
	// StdBritish is the British Latin-1 variant (ESC ( A): remaps only '#' → £, everything else identity.
	StdBritish
)

// Map translates a character through the active charset: ASCII identity (fast path), the special set rewrites 0x5F..0x7E to DEC line-drawing glyphs, the British set only '#'.
func (s StandardCharset) Map(c rune) rune {
	if s == StdAscii {
		return c
	}
	if s == StdBritish {
		if c == '#' {
			return '£'
		}
		return c
	}
	switch c {
	case '_':
		return ' '
	case '`':
		return '◆'
	case 'a':
		return '▒'
	case 'b':
		return '␉' // symbol for horizontal tabulation
	case 'c':
		return '␌' // symbol for form feed
	case 'd':
		return '␍' // symbol for carriage return
	case 'e':
		return '␊' // symbol for line feed
	case 'f':
		return '°'
	case 'g':
		return '±'
	case 'h':
		return '␤' // symbol for newline
	case 'i':
		return '␋' // symbol for vertical tabulation
	case 'j':
		return '┘'
	case 'k':
		return '┐'
	case 'l':
		return '┌'
	case 'm':
		return '└'
	case 'n':
		return '┼'
	case 'o':
		return '⎺'
	case 'p':
		return '⎻'
	case 'q':
		return '─'
	case 'r':
		return '⎼'
	case 's':
		return '⎽'
	case 't':
		return '├'
	case 'u':
		return '┤'
	case 'v':
		return '┴'
	case 'w':
		return '┬'
	case 'x':
		return '│'
	case 'y':
		return '≤'
	case 'z':
		return '≥'
	case '{':
		return 'π'
	case '|':
		return '≠'
	case '}':
		return '£'
	case '~':
		return '·'
	}
	return c
}

// CharsetIndex selects G0..G3 — the graphic-character-set slots designated with ESC ( ) * + and invoked with SI/SO locking shifts.
type CharsetIndex uint8

const (
	CharsetG0 CharsetIndex = iota
	CharsetG1
	CharsetG2
	CharsetG3
)

// ssNone marks an idle single shift (Crosswords.singleShift); CharsetG2/G3 via int8 are the armed values.
const ssNone int8 = -1

// printCharset resolves the charset for the next received codepoint and consumes the pending single shift: SS2/SS3 apply to exactly one codepoint, used up whether or not it takes a cell (a combining mark or VS16 cancels it and prints unmapped — DEC STD 070 3.8.3.2, ISO 2022 §8.4, xterm WriteNow).
func (t *Crosswords) printCharset() StandardCharset {
	idx := t.activeCharset
	if t.singleShift != ssNone {
		idx = CharsetIndex(t.singleShift)
		t.singleShift = ssNone
	}
	return t.charsets[idx]
}

// initialTabstops is the default tab interval (terminfo `it`).
const initialTabstops = 8

// tabStops holds the per-column tab-stop bitmap; the zero value is empty (newTabStops makes the every-8 default).
type tabStops struct{ set []bool }

func newTabStops(columns int) tabStops {
	t := tabStops{set: make([]bool, columns)}
	for i := range t.set {
		t.set[i] = i%initialTabstops == 0
	}
	return t
}

func (t *tabStops) at(c int) bool {
	if c < 0 || c >= len(t.set) {
		return false
	}
	return t.set[c]
}

func (t *tabStops) setAt(c int, on bool) {
	if c >= 0 && c < len(t.set) {
		t.set[c] = on
	}
}

// clearAll removes every tab stop.
func (t *tabStops) clearAll() { clear(t.set) }
