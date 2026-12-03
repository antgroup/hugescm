package crosswords

// ModelFingerprint folds the model state the screen hash cannot see: modes, scroll
// region, margins, tab stops, charsets, saved cursor, cursor shape and title. Cells
// and history stay in the RenderState-side fingerprint; folding both gives the
// oracle/corpus gates a full-state digest.
func (t *Crosswords) ModelFingerprint() uint64 {
	h := uint64(14695981039346656037)
	mix := func(u uint64) {
		h ^= u
		h *= 1099511628211
	}
	mixStr := func(s string) {
		for i := 0; i < len(s); i++ {
			mix(uint64(s[i]))
		}
		mix(0xff)
	}
	mix(uint64(t.mode))
	mix(uint64(t.scrollStart))
	mix(uint64(t.scrollEnd))
	mix(uint64(t.marginLeft))
	mix(uint64(t.marginRightEx))
	for _, s := range t.tabs.set {
		if s {
			mix(1)
		} else {
			mix(2)
		}
	}
	mix(0xfe)
	for _, cs := range t.charsets {
		mix(uint64(cs))
	}
	mix(0xfd)
	mix(uint64(t.activeCharset))
	mix(uint64(t.singleShift))
	if t.blinkingCursor {
		mix(1)
	} else {
		mix(2)
	}
	mix(uint64(t.protectedMode))
	mix(uint64(t.cursorShape))
	mixStr(t.title)
	cur := t.grid.CursorPos()
	mix(uint64(cur.Row))
	mix(uint64(cur.Col))
	if t.grid.CursorShouldWrap() {
		mix(1)
	} else {
		mix(2)
	}
	saved := t.grid.SavedCursorPos()
	mix(uint64(saved.Row))
	mix(uint64(saved.Col))
	return h
}
