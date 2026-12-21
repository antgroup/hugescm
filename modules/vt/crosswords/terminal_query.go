package crosswords

import "io"

// CrosswordsVersion is the terminal version reported by XTVERSION and the DA2 reply; a var so an embedder can override it post-construction.
var CrosswordsVersion = "0.0.1-next"

// SetPTYWriter installs the write-back sink for terminal→host messages (DA/DSR/DECRQM/XTVERSION replies); nil drops writes (tests without a PTY rely on that).
func (t *Crosswords) SetPTYWriter(w io.Writer) { t.ptyWriter = w }

// writePTY sends bytes back to the controlling PTY, silently dropped when no writer is set.
func (t *Crosswords) writePTY(b []byte) {
	if t.ptyWriter != nil {
		_, _ = t.ptyWriter.Write(b)
	}
}

// identifyTerminal answers DA1 (CSI c / ESC Z) with "\x1b[?62;4;6;22;52c" (62 VT220 family, 4 sixel, 6 selective erase, 22 ANSI color, 52 OSC 52 clipboard — probed by tcell) and DA2 ('>') with "\x1b[>0;{versionNumber};1c".
func (t *Crosswords) identifyTerminal(intermediate byte) {
	switch intermediate {
	case 0:
		t.writePTY([]byte("\x1b[?62;4;6;22;52c"))
	case '>':
		t.writeTTYf("\x1b[>0;%d;1c", versionNumber(CrosswordsVersion))
	}
}

// reportVersion answers XTVERSION (CSI >q): "\x1bP>|serow {version}\x1b\\".
func (t *Crosswords) reportVersion() {
	t.writePTY([]byte("\x1bP>|serow " + CrosswordsVersion + "\x1b\\"))
}

// deviceStatus answers DSR (CSI n): 5 → "\x1b[0n" (OK), 6 → the cursor position "\x1b[{row+1};{col+1}R".
func (t *Crosswords) deviceStatus(arg int) {
	switch arg {
	case 5:
		t.writePTY([]byte("\x1b[0n"))
	case 6:
		row, col := t.cursorReport()
		t.writeTTYf("\x1b[%d;%dR", row, col)
	}
}

// cursorReport returns the 1-based cursor row/col, region-relative under origin mode.
func (t *Crosswords) cursorReport() (int, int) {
	pos := t.grid.CursorPos()
	row, col := int(pos.Row)+1, int(pos.Col)+1
	if t.mode.Has(ModeOrigin) {
		if row -= int(t.scrollStart); row < 1 {
			row = 1
		}
		if col -= int(t.marginLeft); col < 1 {
			col = 1
		}
	}
	return row, col
}

// versionNumber folds a "major.minor.patch[-pre]" semver into a comparable base-100 int ("1.2.3" → 10203), ignoring the pre-release suffix.
func versionNumber(version string) int {
	v := 0
	n := 0
	for _, c := range version {
		switch {
		case c >= '0' && c <= '9':
			n = n*10 + int(c-'0')
		case c == '.':
			v = v*100 + n
			n = 0
		default:
			// A '-' pre-release marker (or other non-numeric): collect the last component and stop.
			return v*100 + n
		}
	}
	return v*100 + n
}
