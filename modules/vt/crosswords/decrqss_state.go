// DECRQSS echo states: each `<set> then DECRQSS` selector xterm answers with `1 $ r {current} {mnemonic}`; the set sides are accepted even where serow has no status line, printer or alternate encoding to act on (DEC manuals treat the states as settable resources, and DECRQSS reports them verbatim).

package crosswords

// resetQueryState returns every DECRQSS echo state to its not-yet-set default; RIS runs it.
func (t *Crosswords) resetQueryState() {
	t.conformanceLevel = 0
	t.conformanceC1On = false
	t.statusDisplay = 0
	t.statusLineType = 0
	t.attrChangeExtent = 0
	t.linesPerPage = 0
	t.linesPerScreen = 0
}

// setConformance is DECSCL (CSI 6 Ps " p): levels 61..65 track, everything else drains; Pcu records the 8-bit-C1 pairing verbatim.
func (t *Crosswords) setConformance(level, c1 int) {
	if level >= 61 && level <= 65 {
		t.conformanceLevel = uint16(level)
		t.conformanceC1On = c1 != 0
	}
}

// conformanceReply renders the DECRQSS `"p` body: the tracked level, else the VT520 default serow reports.
func (t *Crosswords) conformanceReply() (uint16, bool) {
	if t.conformanceLevel != 0 {
		return t.conformanceLevel, t.conformanceC1On
	}
	return 65, true
}
