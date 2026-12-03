package crosswords

// keyboardModeStackMaxDepth is the kitty keyboard-mode push/pop stack depth; pushing at full depth wraps to overwrite the base (clobbering, not panicking).
const keyboardModeStackMaxDepth = 8

// kittyKeyboardModeMask is the Mode-bit subset mirroring the kitty keyboard-protocol flags; the stack stays the truth and these bits sync into t.mode so kittyFlagsFromMode reads the live top (no second current-mode reader).
const kittyKeyboardModeMask = ModeDisambiguateEscCodes | ModeReportEventTypes |
	ModeReportAlternateKeys | ModeReportAllKeysAsEsc | ModeReportAssociatedText

// modeFromKeyboardMode maps the kitty keyboard-protocol's 5-bit mode value onto the matching Mode bits.
func modeFromKeyboardMode(bits uint8) Mode {
	var m Mode
	if bits&0b00001 != 0 {
		m |= ModeDisambiguateEscCodes
	}
	if bits&0b00010 != 0 {
		m |= ModeReportEventTypes
	}
	if bits&0b00100 != 0 {
		m |= ModeReportAlternateKeys
	}
	if bits&0b01000 != 0 {
		m |= ModeReportAllKeysAsEsc
	}
	if bits&0b10000 != 0 {
		m |= ModeReportAssociatedText
	}
	return m
}

// keyboardModeApply is how `CSI = n ; behavior u` applies n to the active top: Replace swaps, Union merges, Difference subtracts.
type keyboardModeApply uint8

const (
	kbApplyReplace keyboardModeApply = iota
	kbApplyUnion
	kbApplyDifference
)

// syncKeyboardModeToMode clears the kitty-mode bits in t.mode and re-sets them from the given value; called after every stack mutation.
func (t *Crosswords) syncKeyboardModeToMode(bits uint8) {
	t.mode &^= kittyKeyboardModeMask
	t.mode |= modeFromKeyboardMode(bits)
}

// currentKeyboardMode returns the stack's top (the active kitty-mode value).
func (t *Crosswords) currentKeyboardMode() uint8 {
	return t.keyboardModeStack[t.keyboardModeIdx]
}

// setKeyboardMode sets the active kitty-mode value, applying the requested behavior to the current top.
func (t *Crosswords) setKeyboardMode(bits uint8, apply keyboardModeApply) {
	active := t.currentKeyboardMode()
	var newMode uint8
	switch apply {
	case kbApplyReplace:
		newMode = bits
	case kbApplyUnion:
		newMode = active | bits
	case kbApplyDifference:
		newMode = active &^ bits
	}
	t.keyboardModeStack[t.keyboardModeIdx] = newMode
	t.syncKeyboardModeToMode(newMode)
}

// pushKeyboardMode pushes a fresh kitty-mode value; idx wraps modulo the depth on overflow.
func (t *Crosswords) pushKeyboardMode(bits uint8) {
	t.keyboardModeIdx++
	if t.keyboardModeIdx >= keyboardModeStackMaxDepth {
		t.keyboardModeIdx = 0
	}
	t.keyboardModeStack[t.keyboardModeIdx] = bits
	t.syncKeyboardModeToMode(bits)
}

// popKeyboardModes pops toPop entries; popping the whole depth (>= MAX) clears the stack, idx, and the mode bits; each pop clears the vacated slot and wraps idx, then the new top is mirrored into t.mode.
func (t *Crosswords) popKeyboardModes(toPop int) {
	if toPop >= keyboardModeStackMaxDepth {
		t.keyboardModeStack = [keyboardModeStackMaxDepth]uint8{}
		t.keyboardModeIdx = 0
		t.syncKeyboardModeToMode(0)
		return
	}
	for range toPop {
		t.keyboardModeStack[t.keyboardModeIdx] = 0
		t.keyboardModeIdx--
		if t.keyboardModeIdx < 0 {
			t.keyboardModeIdx = keyboardModeStackMaxDepth - 1
		}
	}
	t.syncKeyboardModeToMode(t.currentKeyboardMode())
}

// reportKeyboardMode writes the current kitty-mode top as `CSI ? flags u`.
func (t *Crosswords) reportKeyboardMode() {
	t.writeTTYf("\x1b[?%du", t.currentKeyboardMode())
}

// setModifyOtherKeys stores the xterm modifyOtherKeys level (0 off; 1 and 2 both ask for `CSI 27;mods;codepoint~`).
func (t *Crosswords) setModifyOtherKeys(level uint8) { t.modifyOtherKeys = level }

// ModifyOtherKeys reports the modifyOtherKeys level and whether it activates the unambiguous form (the encoder emits 27;mods;codepoint~ only when true).
func (t *Crosswords) ModifyOtherKeys() (uint8, bool) {
	if t.modifyOtherKeys >= 1 {
		return t.modifyOtherKeys, true
	}
	return 0, false
}

// resetKeyboardModeState is RIS's reset: clear the stack + idx + inactive copies + modifyOtherKeys (t.mode's kitty bits are NOT touched here — RIS's ModeDefault assignment subsumes them).
func (t *Crosswords) resetKeyboardModeState() {
	t.keyboardModeStack = [keyboardModeStackMaxDepth]uint8{}
	t.keyboardModeIdx = 0
	t.inactiveKeyboardModeStack = [keyboardModeStackMaxDepth]uint8{}
	t.inactiveKeyboardModeIdx = 0
	t.modifyOtherKeys = 0
}
