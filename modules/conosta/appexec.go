package conosta

import (
	"encoding/binary"
	"unicode/utf16"
)

// reparseTagAppExecLink is IO_REPARSE_TAG_APPEXECLINK (MS-FSCC 2.1.2.6): the MSIX app-execution-alias reparse payload.
const reparseTagAppExecLink = 0x8000001B

// AppExecLinkInfo is one app-execution-alias payload. Strings keeps the raw multistring; PackageFamily/EntryPoint/ApplicationID are its documented leading fields.
type AppExecLinkInfo struct {
	PackageFamily string
	EntryPoint    string
	ApplicationID string
	Strings       []string
}

// parseAppExecLink decodes a REPARSE_DATA_BUFFER carrying IO_REPARSE_TAG_APPEXECLINK.
func parseAppExecLink(buf []byte) (AppExecLinkInfo, bool) {
	if len(buf) < 12 || binary.LittleEndian.Uint32(buf[0:4]) != reparseTagAppExecLink {
		return AppExecLinkInfo{}, false
	}
	dataLen := int(binary.LittleEndian.Uint16(buf[4:6]))
	if dataLen < 4 || 8+dataLen > len(buf) {
		return AppExecLinkInfo{}, false
	}
	payload := buf[8 : 8+dataLen]
	count := int(binary.LittleEndian.Uint32(payload[:4]))
	if count <= 0 || count > 64 {
		return AppExecLinkInfo{}, false
	}
	units := payload[4:]
	vals := make([]uint16, len(units)/2)
	for i := range vals {
		vals[i] = binary.LittleEndian.Uint16(units[2*i:])
	}
	var out []string
	start := 0
	for i, v := range vals {
		if v != 0 {
			continue
		}
		out = append(out, string(utf16.Decode(vals[start:i])))
		start = i + 1
		if len(out) == count {
			break
		}
	}
	if len(out) != count || out[0] == "" {
		return AppExecLinkInfo{}, false
	}
	info := AppExecLinkInfo{Strings: out, PackageFamily: out[0]}
	if len(out) > 1 {
		info.EntryPoint = out[1]
	}
	if len(out) > 2 {
		info.ApplicationID = out[2]
	}
	return info, true
}
