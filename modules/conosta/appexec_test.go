package conosta

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func appExecLinkBuffer(tag uint32, strings ...string) []byte {
	payloadLen := 4
	for _, s := range strings {
		payloadLen += 2 * (len(utf16.Encode([]rune(s))) + 1)
	}
	buf := make([]byte, 8+payloadLen)
	binary.LittleEndian.PutUint32(buf[0:4], tag)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(payloadLen))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(len(strings)))
	off := 12
	for _, s := range strings {
		for _, u := range utf16.Encode([]rune(s)) {
			binary.LittleEndian.PutUint16(buf[off:], u)
			off += 2
		}
		off += 2 // the NUL terminator
	}
	return buf
}

func TestParseAppExecLink(t *testing.T) {
	buf := appExecLinkBuffer(reparseTagAppExecLink,
		"Microsoft.PowerShell_8wekyb3d8bbwe", "pwsh.exe", "Microsoft.PowerShell", "0")
	info, ok := parseAppExecLink(buf)
	if !ok {
		t.Fatal("a well-formed AppExecLink payload was rejected")
	}
	if info.PackageFamily != "Microsoft.PowerShell_8wekyb3d8bbwe" || info.EntryPoint != "pwsh.exe" || info.ApplicationID != "Microsoft.PowerShell" {
		t.Fatalf("parsed = %+v", info)
	}
	if len(info.Strings) != 4 {
		t.Fatalf("strings = %v, want 4 entries", info.Strings)
	}
}

func TestParseAppExecLinkRejects(t *testing.T) {
	valid := appExecLinkBuffer(reparseTagAppExecLink, "pkg_8wekyb3d8bbwe", "pwsh.exe")
	short := valid[:6]
	foreign := appExecLinkBuffer(0xA000000C, "pkg", "pwsh.exe") // IO_REPARSE_TAG_SYMLINK
	empty := appExecLinkBuffer(reparseTagAppExecLink)
	truncated := append([]byte(nil), valid...)
	binary.LittleEndian.PutUint16(truncated[4:6], uint16(len(truncated))) // data length past the buffer
	cases := map[string][]byte{
		"short header": short,
		"foreign tag":  foreign,
		"no strings":   empty,
		"bad length":   truncated,
	}
	for name, buf := range cases {
		if _, ok := parseAppExecLink(buf); ok {
			t.Errorf("%s: accepted a malformed buffer", name)
		}
	}
}
