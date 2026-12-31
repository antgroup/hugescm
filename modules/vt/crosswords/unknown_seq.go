package crosswords

// Observability seam for drained sequences; schedule-only, Surface lock.

// UnknownSeqKind classifies which escape family an unknown came from.
type UnknownSeqKind uint8

const (
	// KindCsi: CSI final with no handler, incl. param-saturation droppers.
	KindCsi UnknownSeqKind = iota
	// KindMode: a mode number with no case in the mode tables.
	KindMode
	// KindEsc: an ESC designator that had no handler.
	KindEsc
	// KindOsc: an OSC command number with no case in OscDispatch.
	KindOsc
	// KindDcs: DCS hook that opens no session (e.g. tmux's bare `p`).
	KindDcs
	// KindApc: an APC initiator that isn't the kitty `G` family.
	KindApc
	// KindString: SOS/PM body, delivered at Unhook (whole-string no-ops).
	KindString
)

// unknownSeqNameCap bounds emitted names; hostile payloads can't bloat.
const unknownSeqNameCap = 48

// unknownSeq fans one silent-swallow observation out to the host delegate.
func (t *Crosswords) unknownSeq(kind UnknownSeqKind, name string) {
	if len(name) > unknownSeqNameCap {
		name = name[:unknownSeqNameCap]
	}
	t.delegate.OnUnknownSequence(kind, name)
}

// csiName: "CSI <intermediates><final>"; params are data, not identity.
func csiName(intermediates []byte, action rune) string {
	return "CSI " + printablePreview(intermediates, 8) + string(action)
}

// oscName renders an unknown OSC as "OSC <command>".
func oscName(params [][]byte) string {
	n := ""
	if len(params) > 0 {
		n = printablePreview(params[0], 12)
	}
	return "OSC " + n
}

// dcsName renders an unknown DCS hook as "DCS <intermediates><final>".
func dcsName(intermediates []byte, action rune) string {
	return "DCS " + printablePreview(intermediates, 8) + string(action)
}

// stringName: SOS/PM identity = prefix + printable preview, bounded by cap.
func stringName(prefix string, buf []byte) string {
	return prefix + " " + printablePreview(buf, 20)
}

// apcName renders a non-kitty APC initiator as "APC <printable preview>".
func apcName(buf []byte) string {
	if len(buf) == 0 {
		return "APC (empty)"
	}
	return "APC " + printablePreview(buf, 20)
}

// printablePreview: 0x20..0x7E pass (' '→'_'), else \xNN, capped at max.
func printablePreview(b []byte, maxVal int) string {
	dst := make([]byte, 0, min(len(b)*4, maxVal))
	const hexu = "0123456789ABCDEF"
	for _, x := range b {
		switch {
		case x == ' ':
			dst = append(dst, '_')
		case x >= 0x20 && x <= 0x7E:
			dst = append(dst, x)
		default:
			dst = append(dst, '\\', 'x', hexu[x>>4], hexu[x&0x0f])
		}
	}
	if len(dst) > maxVal {
		dst = dst[:maxVal]
	}
	return string(dst)
}

// SOS/PM buffers cap at unknownSeqNameCap+8; unbounded growth blocked.

func (t *Crosswords) SosStart() { t.sosBuf = t.sosBuf[:0] }

func (t *Crosswords) SosPut(b byte) {
	if len(t.sosBuf) < unknownSeqNameCap+8 {
		t.sosBuf = append(t.sosBuf, b)
	}
}

func (t *Crosswords) SosPutSlice(b []byte) {
	capped := min(len(b), unknownSeqNameCap+8-len(t.sosBuf))
	if capped > 0 {
		t.sosBuf = append(t.sosBuf, b[:capped]...)
	}
}

func (t *Crosswords) SosEnd() {
	if len(t.sosBuf) > 0 {
		t.unknownSeq(KindString, stringName("SOS", t.sosBuf))
	}
	t.sosBuf = t.sosBuf[:0]
}

func (t *Crosswords) PmStart() { t.pmBuf = t.pmBuf[:0] }

func (t *Crosswords) PmPut(b byte) {
	if len(t.pmBuf) < unknownSeqNameCap+8 {
		t.pmBuf = append(t.pmBuf, b)
	}
}

func (t *Crosswords) PmPutSlice(b []byte) {
	capped := min(len(b), unknownSeqNameCap+8-len(t.pmBuf))
	if capped > 0 {
		t.pmBuf = append(t.pmBuf, b[:capped]...)
	}
}

func (t *Crosswords) PmEnd() {
	if len(t.pmBuf) > 0 {
		t.unknownSeq(KindString, stringName("PM", t.pmBuf))
	}
	t.pmBuf = t.pmBuf[:0]
}
