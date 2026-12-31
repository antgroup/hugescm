// Mouse reporting, wheel input, and pointer protocol encoding.

package vt

import (
	"strconv"
	utf8enc "unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// MouseShiftCapture reports XTSHIFTESCAPE: true = the program owns the shift gesture.
func (s *Surface) MouseShiftCapture() bool { return s.mouseShiftCapture.Load() }

// MouseReporting reports whether the child grabbed the pointer (DECSET 1000/1002/1003 family).
func (s *Surface) MouseReporting() bool {
	if s.reent.detect("MouseReporting") {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Mode()&crosswords.ModeMouse != 0
}

// maxWheelBurst caps one wheel event's report fan so a hostile/delta-saturated host cannot spin or allocate unbounded buffers.
const maxWheelBurst = 4096

// absWheelCount returns |delta| clamped to maxWheelBurst without int32 overflow.
func absWheelCount(delta int32) int {
	v := int64(delta)
	if v < 0 {
		v = -v
	}
	if v > maxWheelBurst {
		v = maxWheelBurst
	}
	return int(v)
}

// ScrollWheel: mouse report if grabbed, arrows on alt-scroll, else scrollback; true = consumed.
func (s *Surface) ScrollWheel(lines int32, col, row uint16, mods Modifiers) bool {
	if s.reent.detect("ScrollWheel") {
		return false
	}
	if lines == 0 {
		return false
	}
	mouseMode, altScreen, altScroll, appCursor, sgr, utf8, urxvt := func() (bool, bool, bool, bool, bool, bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m := s.term.Mode()
		return m&crosswords.ModeMouse != 0, // any mouse-reporting bit
			m.Has(crosswords.ModeAltScreen),
			m.Has(crosswords.ModeAlternateScroll),
			m.Has(crosswords.ModeAppCursor),
			m.Has(crosswords.ModeSgrMouse),
			m.Has(crosswords.ModeUtf8Mouse),
			m.Has(crosswords.ModeUrxvtMouse)
	}()
	if mouseMode {
		button := uint8(64) // wheel up
		if lines < 0 {
			button = 65 // wheel down
		}
		button = uint8(xtermModifierBits(int(button), mods))
		count := absWheelCount(lines)
		var rb [24]byte
		out := make([]byte, 0, count*21)
		for range count {
			out = append(out, mouseReport(rb[:0], button, col, row, true, sgr, utf8, urxvt)...)
		}
		// Program-consumed report: write-through, no scroll-to-bottom.
		s.writeThrough(out)
		return true
	}

	if altScreen && altScroll {
		up := lines > 0
		var seq []byte
		switch {
		case appCursor && up:
			seq = []byte("\x1bOA")
		case appCursor && !up:
			seq = []byte("\x1bOB")
		case !appCursor && up:
			seq = []byte("\x1b[A")
		default:
			seq = []byte("\x1b[B")
		}
		count := absWheelCount(lines)
		out := make([]byte, 0, len(seq)*count)
		for range count {
			out = append(out, seq...)
		}
		// Same write-through lane: the pager/TUI consumed the wheel.
		s.writeThrough(out)
		return true
	}

	// No shift bypass: the wheel path is modifier-blind; the report carries shift as the +4 bit.
	s.Scroll(int(lines))
	return false
}

// ScrollWheelH dispatches a horizontal wheel tick to a mouse-grabbing program only; true = consumed.
func (s *Surface) ScrollWheelH(cells int32, col, row uint16, mods Modifiers) bool {
	if s.reent.detect("ScrollWheelH") {
		return false
	}
	if cells == 0 {
		return false
	}
	mouseMode, sgr, utf8, urxvt := func() (bool, bool, bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.mouseSigLocked()
		m := s.term.Mode()
		return m&crosswords.ModeMouse != 0,
			m.Has(crosswords.ModeSgrMouse),
			m.Has(crosswords.ModeUtf8Mouse),
			m.Has(crosswords.ModeUrxvtMouse)
	}()
	if !mouseMode {
		return false
	}
	button := uint8(66) // wheel left
	if cells < 0 {
		button = 67 // wheel right
	}
	button = uint8(xtermModifierBits(int(button), mods))
	count := absWheelCount(cells)
	var rb [24]byte
	out := make([]byte, 0, count*21)
	for range count {
		out = append(out, mouseReport(rb[:0], button, col, row, true, sgr, utf8, urxvt)...)
	}
	// Write-through: a consumed report must not yank the scrolled-back viewport.
	s.writeThrough(out)
	s.mu.Lock()
	s.setMouseCellLocked(col, row)
	s.mu.Unlock()
	return true
}

// xtermModifierBits adds the xterm Cb modifier encoding (+4 shift, +8 alt, +16 ctrl).
func xtermModifierBits(button int, mods Modifiers) int {
	if mods.Has(ModShift) {
		button += 4
	}
	if mods.Has(ModAlt) {
		button += 8
	}
	if mods.Has(ModCtrl) {
		button += 16
	}
	return button
}

// MouseButton reports a button press/release to a mouse-grabbing program; true = report written.
func (s *Surface) MouseButton(col, row uint16, button uint8, pressed bool, mods Modifiers) bool {
	if s.reent.detect("MouseButton") {
		return false
	}
	mouseMode, x10, sgr, utf8, urxvt := func() (bool, bool, bool, bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.mouseSigLocked()
		m := s.term.Mode()
		return m&crosswords.ModeMouse != 0,
			m.Has(crosswords.ModeMouseReportX10),
			m.Has(crosswords.ModeSgrMouse),
			m.Has(crosswords.ModeUtf8Mouse),
			m.Has(crosswords.ModeUrxvtMouse)
	}()
	if !mouseMode {
		return false
	}
	// X10 (mode 9): presses of the three main buttons only, no modifiers, no release.
	if x10 && (!pressed || button > 2) {
		return false
	}
	encoded := int(button)
	if !x10 {
		encoded = xtermModifierBits(encoded, mods)
	}
	if encoded > 255 {
		encoded = 255
	}
	// The program owns the click: write-through, and clear a live selection on press.
	var rb [24]byte
	s.writeThrough(mouseReport(rb[:0], uint8(encoded), col, row, pressed, sgr, utf8, urxvt))
	s.mu.Lock()
	s.setMouseCellLocked(col, row)
	s.mu.Unlock()
	if pressed {
		func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.term.Selection() != nil {
				s.term.ClearSelection()
			}
		}()
	}
	return true
}

// MouseMotion reports pointer motion for modes 1002 (held) and 1003 (any); true = report written.
func (s *Surface) MouseMotion(col, row uint16, button uint8, mods Modifiers) bool {
	if s.reent.detect("MouseMotion") {
		return false
	}
	drag, motion, sgr, utf8, urxvt := func() (bool, bool, bool, bool, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.mouseSigLocked()
		m := s.term.Mode()
		return m.Has(crosswords.ModeMouseDrag),
			m.Has(crosswords.ModeMouseMotion),
			m.Has(crosswords.ModeSgrMouse),
			m.Has(crosswords.ModeUtf8Mouse),
			m.Has(crosswords.ModeUrxvtMouse)
	}()
	if mods.Has(ModShift) && !s.MouseShiftCapture() {
		return false
	}
	// 1002 reports motion only while a button is down; 1003 reports all.
	wanted := motion
	if button < 3 {
		wanted = drag || motion
	}
	if !wanted {
		return false
	}
	// The motion bit (32) rides on top of the button; modifiers after.
	enc := xtermModifierBits(int(button), mods) + 32
	if enc > 255 {
		enc = 255 // saturating u8 arithmetic
	}
	s.mu.Lock()
	dup := s.mouseCellRepeatLocked(col, row)
	if !dup {
		s.setMouseCellLocked(col, row)
	}
	s.mu.Unlock()
	if dup {
		return false
	}
	var rb [24]byte
	s.writeThrough(mouseReport(rb[:0], uint8(enc), col, row, true, sgr, utf8, urxvt))
	return true
}

// mouseSigLocked snapshots the mouse event/format bits; a change forgets the last cell.
func (s *Surface) mouseSigLocked() {
	m := s.term.Mode() & (crosswords.ModeMouse | crosswords.ModeSgrMouse | crosswords.ModeUtf8Mouse | crosswords.ModeUrxvtMouse)
	if m != s.mouseSig {
		s.mouseSig = m
		s.mouseCellValid = false
	}
}

// mouseCellRepeatLocked reports whether col,row is the last cell already written.
func (s *Surface) mouseCellRepeatLocked(col, row uint16) bool {
	s.mouseSigLocked()
	return s.mouseCellValid && s.mouseCol == col && s.mouseRow == row
}

// setMouseCellLocked records the cell of the report just written.
func (s *Surface) setMouseCellLocked(col, row uint16) {
	s.mouseCol, s.mouseRow = col, row
	s.mouseCellValid = true
}

// mouseReport encodes one report into buf[:0] (caller scratch); SGR form when asked, else X10.
func mouseReport(buf []byte, button uint8, col, row uint16, pressed, sgr, utf8, urxvt bool) []byte {
	// x,y are 1-based, saturating at maxuint16.
	x, y := col, row
	if x < 65535 {
		x++
	}
	if y < 65535 {
		y++
	}
	if sgr {
		end := byte('M')
		if !pressed {
			end = 'm'
		}
		buf = append(buf, 0x1b, '[', '<')
		buf = strconv.AppendUint(buf, uint64(button), 10)
		buf = append(buf, ';')
		buf = strconv.AppendUint(buf, uint64(x), 10)
		buf = append(buf, ';')
		buf = strconv.AppendUint(buf, uint64(y), 10)
		buf = append(buf, end)
		return buf
	}
	if urxvt {
		// urxvt 1015: decimal 1-based coords, no `<` prefix; release ORs 3 into the button (no `m` variant).
		encoded := button
		if !pressed {
			encoded = button | 3
		}
		buf = append(buf, 0x1b, '[')
		buf = strconv.AppendUint(buf, uint64(encoded), 10)
		buf = append(buf, ';')
		buf = strconv.AppendUint(buf, uint64(x), 10)
		buf = append(buf, ';')
		buf = strconv.AppendUint(buf, uint64(y), 10)
		buf = append(buf, 'M')
		return buf
	}
	// X10/normal: no release code — the button field collapses to 3; modifier bits stay.
	encoded := button
	if !pressed {
		encoded = button | 3
	}
	out := append(buf, 0x1b, '[', 'M', uint8(min(int(' ')+int(encoded), 255)))
	for _, value := range [2]uint16{x, y} {
		switch {
		case utf8 && value >= 95:
			// UTF-8 encoding for the extended range (deprecated mode 1005); encode the scalar faithfully.
			cp := uint32(' ') + uint32(value)
			var tmp [4]byte
			n := utf8enc.EncodeRune(tmp[:], rune(cp))
			out = append(out, tmp[:n]...)
		default:
			v := min(value, 223)
			out = append(out, uint8(min(int(' ')+int(v), 255)))
		}
	}
	return out
}
