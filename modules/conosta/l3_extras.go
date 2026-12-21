//go:build windows

package conosta

import (
	"strings"
	"unicode/utf16"
	"unsafe"
)

// L3 font/display/alias/history handlers (conmsgl3.h); A-variant text uses the input code page.

// decodeWireString decodes an A/W console text payload to a Go string.
func (d *pipelessDriver) decodeWireString(b []byte, unicode bool) string {
	if !unicode {
		return string(decodeOEM(d.state.inputCodePage, b))
	}
	n := len(b) / 2
	units := make([]uint16, n)
	for i := range n {
		units[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(units))
}

// encodeWireString encodes s in the A/W wire form (no terminator).
func (d *pipelessDriver) encodeWireString(s string, unicode bool) []byte {
	units := utf16.Encode([]rune(s))
	if !unicode {
		return encodeOEM(d.state.inputCodePage, units)
	}
	out := make([]byte, 2*len(units))
	for i, u := range units {
		out[2*i] = byte(u)
		out[2*i+1] = byte(u >> 8)
	}
	return out
}

// wireLen is the encoded byte length of s in the A/W wire form.
func (d *pipelessDriver) wireLen(s string, unicode bool) int {
	return len(d.encodeWireString(s, unicode))
}

// appendWireChar appends one byte or UTF-16 unit.
func appendWireChar(out []byte, ch uint16, unicode bool) []byte {
	if unicode {
		return append(out, byte(ch), byte(ch>>8))
	}
	return append(out, byte(ch))
}

// wireExeFromMessage reads the trailing executable filter of the alias-length/aliases messages (NUL trimmed).
func (d *pipelessDriver) wireExeFromMessage(msg *ioMsg, bodySize int, unicode bool) string {
	payload, err := d.payloadOf(msg, headerSize+bodySize)
	if err != nil {
		return ""
	}
	return strings.TrimRight(d.decodeWireString(payload, unicode), "\x00")
}

// GetConsoleFontSize: only font index 0 exists (OpenConsole GetConsoleFontSizeImpl).
func (d *pipelessDriver) apiGetFontSize(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetFontSizeMsg](msg, unsafe.Sizeof(consoleGetFontSizeMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	if r.FontIndex != 0 {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	r.FontSize = d.state.fontSize
	completeSized(msg, unsafe.Sizeof(consoleGetFontSizeMsg{}))
}

// GetCurrentConsoleFont returns the stored font (OpenConsole reports the console font cell metrics).
func (d *pipelessDriver) apiGetCurrentFont(msg *ioMsg) {
	r, ok := bodyPtr[consoleCurrentFontMsg](msg, unsafe.Sizeof(consoleCurrentFontMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	r.FontIndex = d.state.fontIndex
	r.FontSize = d.state.fontSize
	r.FontFamily = d.state.fontFamily
	r.FontWeight = d.state.fontWeight
	for i := range r.FaceName {
		r.FaceName[i] = 0
	}
	n := min(len(d.state.faceName), lfFaceSize-1)
	copy(r.FaceName[:n], d.state.faceName[:n])
	completeSized(msg, unsafe.Sizeof(consoleCurrentFontMsg{}))
}

// SetConsoleCurrentFont stores the client-chosen font.
func (d *pipelessDriver) apiSetCurrentFont(msg *ioMsg) {
	r, ok := bodyPtr[consoleCurrentFontMsg](msg, unsafe.Sizeof(consoleCurrentFontMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	d.state.fontIndex = r.FontIndex
	d.state.fontSize = r.FontSize
	d.state.fontFamily = r.FontFamily
	d.state.fontWeight = r.FontWeight
	face := make([]uint16, 0, lfFaceSize)
	for _, ch := range r.FaceName {
		if ch == 0 {
			break
		}
		face = append(face, ch)
	}
	d.state.faceName = face
	completeEmpty(msg)
}

// GetConsoleDisplayMode returns the stored mode flags.
func (d *pipelessDriver) apiGetDisplayMode(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetDisplayModeMsg](msg, unsafe.Sizeof(consoleGetDisplayModeMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	r.ModeFlags = d.state.displayMode
	completeSized(msg, unsafe.Sizeof(consoleGetDisplayModeMsg{}))
}

// SetConsoleDisplayMode accepts a fullscreen/windowed flag and reports the buffer dimensions.
func (d *pipelessDriver) apiSetDisplayMode(msg *ioMsg) {
	r, ok := bodyPtr[consoleSetDisplayModeMsg](msg, unsafe.Sizeof(consoleSetDisplayModeMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	if r.Flags&(consoleFullscreenMode|consoleWindowedMode) == 0 {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	if r.Flags&consoleFullscreenMode != 0 {
		d.state.displayMode = consoleFullscreenMode
	} else {
		d.state.displayMode = 0
	}
	r.ScreenBufferDimensions = d.state.screenBufferSize
	completeSized(msg, unsafe.Sizeof(consoleSetDisplayModeMsg{}))
}

// AddConsoleAlias stores (or, with an empty target, deletes) a DOSKEY alias.
func (d *pipelessDriver) apiAddAlias(msg *ioMsg) {
	r, ok := bodyPtr[consoleAddAliasMsg](msg, unsafe.Sizeof(consoleAddAliasMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	bodySize := int(unsafe.Sizeof(consoleAddAliasMsg{}))
	payload, err := d.payloadOf(msg, headerSize+bodySize)
	if err != nil {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	unicode := r.Unicode != 0
	unit := 1
	if unicode {
		unit = 2
	}
	exeEnd := int(r.ExeLength) * unit
	srcEnd := exeEnd + int(r.SourceLength)*unit
	tgtEnd := srcEnd + int(r.TargetLength)*unit
	if tgtEnd > len(payload) {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	e := aliasEntry{
		Executable: d.decodeWireString(payload[:exeEnd], unicode),
		Source:     d.decodeWireString(payload[exeEnd:srcEnd], unicode),
		Target:     d.decodeWireString(payload[srcEnd:tgtEnd], unicode),
	}
	if e.Source == "" {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	d.state.addAlias(e)
	completeEmpty(msg)
}

// GetConsoleAlias returns the target of one alias (NUL-terminated, TargetLength includes the NUL).
func (d *pipelessDriver) apiGetAlias(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetAliasMsg](msg, unsafe.Sizeof(consoleGetAliasMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	bodySize := int(unsafe.Sizeof(consoleGetAliasMsg{}))
	payload, err := d.payloadOf(msg, headerSize+bodySize)
	if err != nil {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	unicode := r.Unicode != 0
	unit := 1
	if unicode {
		unit = 2
	}
	exeBytes := int(r.ExeLength) * unit
	srcBytes := int(r.SourceLength) * unit
	if exeBytes+srcBytes > len(payload) {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	exe := d.decodeWireString(payload[:exeBytes], unicode)
	source := d.decodeWireString(payload[exeBytes:exeBytes+srcBytes], unicode)
	a, found := findAlias(d.state.aliases, source, exe)
	if !found {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	text := d.encodeWireString(a.Target, unicode)
	need := len(text) + unit
	avail := outputTailCap(msg, bodySize)
	if need > avail {
		r.TargetLength = uint16(avail)
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	text = append(text, appendWireChar(nil, 0, unicode)...)
	r.TargetLength = uint16(len(text))
	d.deliverOutput(msg, bodySize, text, statusSuccess)
}

// GetConsoleAliasesLength sums the encoded "source=target\0" entries (optionally filtered by exe).
func (d *pipelessDriver) apiGetAliasesLength(msg *ioMsg) {
	r, ok := bodyPtr[consoleAliasesLengthMsg](msg, unsafe.Sizeof(consoleAliasesLengthMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	unicode := r.Unicode != 0
	unit := 1
	if unicode {
		unit = 2
	}
	exe := d.wireExeFromMessage(msg, int(unsafe.Sizeof(consoleAliasesLengthMsg{})), unicode)
	length := 0
	for _, a := range d.state.aliases {
		if exe != "" && a.Executable != exe {
			continue
		}
		length += d.wireLen(a.Source, unicode) + d.wireLen(a.Target, unicode) + 2*unit
	}
	r.AliasesLength = uint32(length)
	completeSized(msg, unsafe.Sizeof(consoleAliasesLengthMsg{}))
}

// GetConsoleAliasExesLength sums the unique executable names (NUL-terminated).
func (d *pipelessDriver) apiGetAliasExesLength(msg *ioMsg) {
	r, ok := bodyPtr[consoleAliasExesLengthMsg](msg, unsafe.Sizeof(consoleAliasExesLengthMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	unicode := r.Unicode != 0
	unit := 1
	if unicode {
		unit = 2
	}
	seen := make(map[string]bool)
	length := 0
	for _, a := range d.state.aliases {
		if seen[a.Executable] {
			continue
		}
		seen[a.Executable] = true
		length += d.wireLen(a.Executable, unicode) + unit
	}
	r.AliasExesLength = uint32(length)
	completeSized(msg, unsafe.Sizeof(consoleAliasExesLengthMsg{}))
}

// GetConsoleAliases writes "source=target\0" for every matching alias.
func (d *pipelessDriver) apiGetAliases(msg *ioMsg) {
	r, ok := bodyPtr[consoleAliasesMsg](msg, unsafe.Sizeof(consoleAliasesMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	bodySize := int(unsafe.Sizeof(consoleAliasesMsg{}))
	unicode := r.Unicode != 0
	unit := 1
	if unicode {
		unit = 2
	}
	exe := d.wireExeFromMessage(msg, bodySize, unicode)
	avail := outputTailCap(msg, bodySize)
	var data []byte
	for _, a := range d.state.aliases {
		if exe != "" && a.Executable != exe {
			continue
		}
		src := d.encodeWireString(a.Source, unicode)
		tgt := d.encodeWireString(a.Target, unicode)
		need := len(src) + unit + len(tgt) + unit
		if len(data)+need > avail {
			break
		}
		data = append(data, src...)
		data = appendWireChar(data, '=', unicode)
		data = append(data, tgt...)
		data = appendWireChar(data, 0, unicode)
	}
	r.AliasesBufferLength = uint32(len(data))
	d.deliverOutput(msg, bodySize, data, statusSuccess)
}

// GetConsoleAliasExes writes the unique executable names as NUL-separated entries.
func (d *pipelessDriver) apiGetAliasExes(msg *ioMsg) {
	r, ok := bodyPtr[consoleAliasExesMsg](msg, unsafe.Sizeof(consoleAliasExesMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	bodySize := int(unsafe.Sizeof(consoleAliasExesMsg{}))
	unicode := r.Unicode != 0
	unit := 1
	if unicode {
		unit = 2
	}
	avail := outputTailCap(msg, bodySize)
	seen := make(map[string]bool)
	var data []byte
	for _, a := range d.state.aliases {
		if seen[a.Executable] {
			continue
		}
		seen[a.Executable] = true
		enc := d.encodeWireString(a.Executable, unicode)
		if len(data)+len(enc)+unit > avail {
			break
		}
		data = append(data, enc...)
		data = appendWireChar(data, 0, unicode)
	}
	r.AliasExesBufferLength = uint32(len(data))
	d.deliverOutput(msg, bodySize, data, statusSuccess)
}

// ExpungeConsoleCommandHistory drops every recorded command.
func (d *pipelessDriver) apiExpungeCommandHistory(msg *ioMsg) {
	d.state.commandHistory = nil
	completeEmpty(msg)
}

// SetConsoleNumberOfCommands applies a new history limit.
func (d *pipelessDriver) apiSetNumberOfCommands(msg *ioMsg) {
	r, ok := bodyPtr[consoleSetNumCommandsMsg](msg, unsafe.Sizeof(consoleSetNumCommandsMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	d.state.setCommandLimit(int(r.NumCommands))
	completeEmpty(msg)
}

// GetConsoleCommandHistoryLength sums the NUL-terminated commands.
func (d *pipelessDriver) apiGetCommandHistoryLength(msg *ioMsg) {
	r, ok := bodyPtr[consoleHistoryLengthMsg](msg, unsafe.Sizeof(consoleHistoryLengthMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	unicode := r.Unicode != 0
	unit := 1
	if unicode {
		unit = 2
	}
	length := 0
	for _, cmd := range d.state.commandHistory {
		length += d.wireLen(cmd, unicode) + unit
	}
	r.CommandHistoryLength = uint32(length)
	completeSized(msg, unsafe.Sizeof(consoleHistoryLengthMsg{}))
}

// GetConsoleCommandHistory writes every command NUL-terminated until the buffer fills.
func (d *pipelessDriver) apiGetCommandHistory(msg *ioMsg) {
	r, ok := bodyPtr[consoleCommandHistoryMsg](msg, unsafe.Sizeof(consoleCommandHistoryMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	bodySize := int(unsafe.Sizeof(consoleCommandHistoryMsg{}))
	unicode := r.Unicode != 0
	unit := 1
	if unicode {
		unit = 2
	}
	avail := outputTailCap(msg, bodySize)
	var data []byte
	for _, cmd := range d.state.commandHistory {
		enc := d.encodeWireString(cmd, unicode)
		if len(data)+len(enc)+unit > avail {
			break
		}
		data = append(data, enc...)
		data = appendWireChar(data, 0, unicode)
	}
	r.CommandBufferLength = uint32(len(data))
	d.deliverOutput(msg, bodySize, data, statusSuccess)
}

// GetConsoleHistory returns the history buffer configuration.
func (d *pipelessDriver) apiGetHistoryInfo(msg *ioMsg) {
	r, ok := bodyPtr[consoleHistoryInfoMsg](msg, unsafe.Sizeof(consoleHistoryInfoMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	r.HistoryBufferSize = d.state.historyBufferSize
	r.NumberOfHistoryBuffers = d.state.historyBuffers
	r.Flags = d.state.historyFlags
	completeSized(msg, unsafe.Sizeof(consoleHistoryInfoMsg{}))
}

// SetConsoleHistory stores the history buffer configuration.
func (d *pipelessDriver) apiSetHistoryInfo(msg *ioMsg) {
	r, ok := bodyPtr[consoleHistoryInfoMsg](msg, unsafe.Sizeof(consoleHistoryInfoMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	d.state.historyBufferSize = r.HistoryBufferSize
	d.state.historyBuffers = r.NumberOfHistoryBuffers
	d.state.historyFlags = r.Flags
	completeEmpty(msg)
}
