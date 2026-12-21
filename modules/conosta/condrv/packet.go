package condrv

// PTY_SIGNAL_* wire ids shared by both backends (winconpty.h:46-49).
const (
	ptySignalClearWindow  byte = 2
	ptySignalResizeWindow byte = 8
)

// EncodeClearPacket builds the unsigned short[2] CLEAR_WINDOW packet: {opcode, keepCursorRow} (winconpty.cpp:_ClearPseudoConsole).
func EncodeClearPacket(keepCursorRow bool) [2]uint16 {
	pkt := [2]uint16{uint16(ptySignalClearWindow)}
	if keepCursorRow {
		pkt[1] = 1
	}
	return pkt
}

// EncodeResizePacket builds the unsigned short[3] RESIZE_WINDOW packet, clamped to SHORT max (conhost reshapes into COORD).
func EncodeResizePacket(cols, rows uint16) [3]uint16 {
	if cols > 32767 {
		cols = 32767
	}
	if rows > 32767 {
		rows = 32767
	}
	return [3]uint16{uint16(ptySignalResizeWindow), cols, rows}
}
