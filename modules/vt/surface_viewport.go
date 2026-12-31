// Viewport scrolling and history offset projections.

package vt

import "github.com/antgroup/hugescm/modules/vt/crosswords"

// ScrollDisplayPage jumps one page toward history (up) or live screen (down); flags full damage.
func (s *Surface) ScrollDisplayPage(up bool) {
	if s.reent.detect("ScrollDisplayPage") {
		return
	}
	s.scrollDisplay(func() {
		if up {
			s.term.Grid().ScrollDisplayPageUp()
		} else {
			s.term.Grid().ScrollDisplayPageDown()
		}
	})
}

// ScrollDisplayEdge pins the viewport at the top of history or the live bottom.
func (s *Surface) ScrollDisplayEdge(top bool) {
	if s.reent.detect("ScrollDisplayEdge") {
		return
	}
	s.scrollDisplay(func() {
		if top {
			s.term.Grid().ScrollDisplayTop()
		} else {
			s.term.Grid().ScrollDisplayBottom()
		}
	})
}

func (s *Surface) Scroll(delta int) {
	if s.reent.detect("Scroll") {
		return
	}
	s.scrollDisplay(func() { s.term.Grid().ScrollDisplayDelta(delta) })
}

// scrollDisplay runs one viewport scroll under the lock, flags full damage, and wakes the host outside it.
func (s *Surface) scrollDisplay(scroll func()) {
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		scroll()
		s.term.MarkFullyDamaged()
	}()
	s.delegate.Wakeup(s.id)
}

// ViewportStripe snapshots (displayOffset, screenLines) in one lock for search-tint mapping.
func (s *Surface) ViewportStripe() (off, screenLines int) {
	if s.reent.detect("ViewportStripe") {
		return 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	return g.DisplayOffset(), g.ScreenLines()
}

// ViewportRowFor maps a grid Line to its viewport row; off-screen returns visible=false.
func (s *Surface) ViewportRowFor(line int32) (row int, visible bool) {
	if s.reent.detect("ViewportRowFor") {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	v := int(line) + g.DisplayOffset()
	if v < 0 || v >= g.ScreenLines() {
		return 0, false
	}
	return v, true
}

// ScrollToLine scrolls the viewport so `line` lands centered; clamped, no-op when already there.
func (s *Surface) ScrollToLine(line int32) {
	if s.reent.detect("ScrollToLine") {
		return
	}
	moved := false
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		g := s.term.Grid()
		screen := g.ScreenLines()
		anchor := screen / 2
		if screen > 0 {
			anchor = (screen - 1) / 2
		}
		want := min(max(anchor-int(line), 0), g.HistorySize())
		if delta := want - g.DisplayOffset(); delta != 0 {
			g.ScrollDisplayDelta(delta)
			s.term.MarkFullyDamaged()
			moved = true
		}
	}()
	if moved {
		s.delegate.Wakeup(s.id)
	}
}

// ScrollToOffset scrolls to an absolute scrollback offset (0 = live bottom); clamped.
func (s *Surface) ScrollToOffset(offset int) {
	if s.reent.detect("ScrollToOffset") {
		return
	}
	moved := false
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		g := s.term.Grid()
		want := min(max(offset, 0), g.HistorySize())
		if delta := want - g.DisplayOffset(); delta != 0 {
			g.ScrollDisplayDelta(delta)
			s.term.MarkFullyDamaged()
			moved = true
		}
	}()
	if moved {
		s.delegate.Wakeup(s.id)
	}
}

// ViewportScroll returns the viewport's scrollback offset, history size, and alternate-screen state in one lock.
func (s *Surface) ViewportScroll() (offset, history int, alt bool) {
	if s.reent.detect("ViewportScroll") {
		return 0, 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	return g.DisplayOffset(), g.HistorySize(), s.term.Mode().Has(crosswords.ModeAltScreen)
}

// ScrollViewportBy moves the viewport by rows (positive = up into history), returns rows applied.
func (s *Surface) ScrollViewportBy(rows int) int {
	if s.reent.detect("ScrollViewportBy") {
		return 0
	}
	var moved int
	func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		g := s.term.Grid()
		before := g.DisplayOffset()
		g.ScrollDisplayDelta(rows)
		moved = g.DisplayOffset() - before
		if moved != 0 {
			s.term.MarkFullyDamaged()
		}
	}()
	if moved != 0 {
		s.delegate.Wakeup(s.id)
	}
	return moved
}
