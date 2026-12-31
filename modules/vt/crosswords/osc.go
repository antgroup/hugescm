package crosswords

import (
	"bytes"
	"encoding/base64"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Typed OSC parsing helpers over ';'-split OSC parameter slices.

// ColorRGB: direct sRGB triple; replies double hex digits, 16-bit form.
type ColorRGB struct{ R, G, B uint8 }

// colorSpec: concrete color value (colorSet) or "?" current-value query.
type colorSpec int

const (
	colorSet colorSpec = iota
	colorQuery
)

// paletteEntry is one (index, color | "?") pair from OSC 4; 256..260 alias the special attribute colors.
type paletteEntry struct {
	index uint16
	spec  colorSpec
	rgb   ColorRGB // valid when spec == colorSet
}

// clipboardOp: OSC 52 load (?) or store; kind is the selector byte.
type clipboardOp struct {
	load    bool
	kind    byte
	payload []byte // store payload (the caller may not retain the slice)
}

// paletteReset resets palette colors — all, or listed (empty/all-invalid = all).
type paletteReset struct {
	all     bool
	indices []uint16
}

// ProgressState is the OSC 9;4 progress state; Delegate.OnProgress surface.
type ProgressState uint8

const (
	ProgressRemove ProgressState = iota
	ProgressSet
	ProgressError
	ProgressIndeterminate
	ProgressPause
)

// ProgressReport is the OSC 9;4 payload; HasProgress=false = none sent.
type ProgressReport struct {
	State       ProgressState
	Progress    uint8
	HasProgress bool
}

// ClipboardKind is the OSC 52 selection ('c' clipboard, 'p'/'s' selection).
type ClipboardKind uint8

const (
	ClipboardClipboard ClipboardKind = iota
	ClipboardSelection
)

// maxTitleBytes caps an OSC 0/2 title; longer drops whole (rio #1983).
const maxTitleBytes = 255

// parseTitle joins OSC 0/2 payload; ok=false on empty, bad UTF-8, oversize.
func parseTitle(params [][]byte) (string, bool) {
	if len(params) < 2 {
		return "", false
	}
	joined := bytes.Join(params[1:], []byte(";"))
	if !utf8.Valid(joined) || len(joined) > maxTitleBytes {
		return "", false
	}
	return string(joined), true
}

const (
	fileScheme          = "file://"
	kittyShellCwdScheme = "kitty-shell-cwd://"
)

// parseBareCwd parses OSC 9;9 bare-path payload, same purity as OSC 7.
func parseBareCwd(param []byte) (string, bool) {
	s := string(param)
	if !utf8.ValidString(s) {
		return "", false
	}
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		s = s[1 : len(s)-1]
	}
	if s == "" {
		return "", true // empty clears, matching OSC 7's empty-payload door
	}
	// Both POSIX and Windows rooted paths are accepted on every target (same as OSC 7 and rio).
	if !isAbsoluteCwdPath(s) {
		return "", false
	}
	return s, true
}

// parseCurrentDirectory parses OSC 7: file:// / kitty-shell-cwd:// URLs or a bare absolute path; foreign hosts and shares refused.
func parseCurrentDirectory(param []byte) (string, bool) {
	s := string(param)
	if !utf8.ValidString(s) {
		return "", false
	}
	// Scheme is case-insensitive; a bare absolute path has no host and is taken as local.
	if len(s) >= len(fileScheme) && strings.EqualFold(s[:len(fileScheme)], fileScheme) {
		return parseDirectoryURL(s[len(fileScheme):], true)
	}
	if len(s) >= len(kittyShellCwdScheme) && strings.EqualFold(s[:len(kittyShellCwdScheme)], kittyShellCwdScheme) {
		return parseDirectoryURL(s[len(kittyShellCwdScheme):], false)
	}
	if isAbsoluteCwdPath(s) {
		return s, true
	}
	return "", false
}

// parseDirectoryURL parses the scheme-less tail; percentEncoded marks the file:// flavor.
func parseDirectoryURL(afterScheme string, percentEncoded bool) (string, bool) {
	slash := strings.IndexByte(afterScheme, '/')
	if slash < 0 {
		return "", false
	}
	host := afterScheme[:slash]
	path := afterScheme[slash:]
	if percentEncoded && strings.ContainsRune(host, '%') {
		var ok bool
		host, ok = percentDecode(host)
		if !ok {
			return "", false
		}
	}
	if !hostIsLocal(host) {
		return "", false
	}
	if percentEncoded {
		if q := strings.IndexAny(path, "?#"); q >= 0 {
			path = path[:q]
		}
		var ok bool
		path, ok = percentDecode(path)
		if !ok {
			return "", false
		}
	}
	if namesShare(path) {
		return "", false
	}
	// Windows paths arrive /C:/... in both flavors; drop the slash only before a drive.
	if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && isASCIIAlpha(path[1]) && path[2] == ':' {
		path = path[1:]
	}
	return path, true
}

// namesShare reports a UNC-style share path on any target.
func namesShare(path string) bool {
	return len(path) >= 2 && isPathSeparator(path[0]) && isPathSeparator(path[1])
}

func isPathSeparator(b byte) bool { return b == '/' || b == '\\' }

func isASCIIAlpha(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// isAbsoluteCwdPath: a bare absolute path as OSC 9;9 takes it, shares excluded.
func isAbsoluteCwdPath(path string) bool {
	if path == "" || namesShare(path) {
		return false
	}
	if path[0] == '/' {
		return true
	}
	return len(path) >= 3 && isASCIIAlpha(path[0]) && path[1] == ':' && isPathSeparator(path[2])
}

// hostIsLocal: does an OSC 7 host name this machine; empty host = local.
func hostIsLocal(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}
	local := localHostnames()
	if len(local) == 0 {
		// No hostname to compare: trust the shell rather than drop the dir.
		return true
	}
	for _, name := range local {
		if strings.EqualFold(host, name) {
			return true
		}
	}
	return false
}

// percentDecode passes invalid escapes through; %+A stays untouched.
func percentDecode(path string) (string, bool) {
	if !strings.ContainsRune(path, '%') {
		// Still must be valid UTF-8 for the caller.
		if !utf8.ValidString(path) {
			return "", false
		}
		return path, true
	}
	b := []byte(path)
	var out []byte
	i := 0
	for i < len(b) {
		if b[i] == '%' && i+2 < len(b) {
			hi := hexDigit(b[i+1])
			lo := hexDigit(b[i+2])
			if hi >= 0 && lo >= 0 {
				out = append(out, byte(hi*16+lo))
				i += 3
				continue
			}
		}
		out = append(out, b[i])
		i++
	}
	if !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}

// hexDigit returns the hex value 0..15 or -1; refuses a leading sign.
func hexDigit(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10
	}
	return -1
}

// maxHyperlinkBytes caps OSC 8 params+URI (rio MAX_HYPERLINK_BYTES, ghostty MAX_BUF).
const maxHyperlinkBytes = 2047

// parseHyperlinkID extracts the last non-empty id=... from OSC 8 params; ok=false if absent.
func parseHyperlinkID(linkParams []byte) (string, bool) {
	found := false
	var id []byte
	for kv := range bytes.SplitSeq(linkParams, []byte(":")) {
		v, ok := bytes.CutPrefix(kv, []byte("id="))
		if ok && len(v) > 0 {
			id, found = v, true
		}
	}
	if !found {
		return "", false
	}
	return lossyString(id), true
}

// parseHyperlink builds a *Hyperlink; (nil, true) closes the active link, ok=false ignores the sequence.
func parseHyperlink(linkParams, uriParam []byte) (*grid.Hyperlink, bool) {
	if len(linkParams)+1+len(uriParam) > maxHyperlinkBytes {
		return nil, false
	}
	if len(uriParam) == 0 {
		if _, hasID := parseHyperlinkID(linkParams); hasID {
			return nil, false
		}
		return nil, true
	}
	var id *string
	if v, ok := parseHyperlinkID(linkParams); ok {
		s := v
		id = &s
	}
	hl := grid.NewHyperlink(id, lossyString(uriParam))
	return &hl, true
}

// parseProgressReport parses OSC 9;4 (ConEmu/WT): 9;4;<state>;<progress>.
func parseProgressReport(params [][]byte) (ProgressReport, bool) {
	if len(params) < 3 || string(params[1]) != "4" {
		return ProgressReport{}, false
	}
	var st ProgressState
	switch string(params[2]) {
	case "0":
		st = ProgressRemove
	case "1":
		st = ProgressSet
	case "2":
		st = ProgressError
	case "3":
		st = ProgressIndeterminate
	case "4":
		st = ProgressPause
	default:
		return ProgressReport{}, false
	}
	r := ProgressReport{State: st}
	if len(params) >= 4 {
		if n, ok := parseNumber(params[3]); ok {
			if n > 100 {
				n = 100
			}
			r.Progress = n
			r.HasProgress = true
		}
	}
	return r, true
}

// decodeBase64 accepts padded or unpadded base64; missing '=' never drops.
func decodeBase64(s []byte) ([]byte, bool) {
	out := make([]byte, base64.StdEncoding.DecodedLen(len(s)))
	if n, err := base64.StdEncoding.Decode(out, s); err == nil {
		return out[:n], true
	}
	raw := make([]byte, base64.RawStdEncoding.DecodedLen(len(s)))
	if n, err := base64.RawStdEncoding.Decode(raw, s); err == nil {
		return raw[:n], true
	}
	return nil, false
}

// xparseColor parses an xterm-style color; bug-for-bug for oracle parity.
func xparseColor(color []byte) (ColorRGB, bool) {
	if len(color) == 0 {
		return ColorRGB{}, false
	}
	if color[0] == '#' {
		return parseLegacyColor(color[1:])
	}
	if len(color) >= 4 && string(color[:4]) == "rgb:" {
		return parseRGBColor(color[4:])
	}
	return ColorRGB{}, false
}

// parseRGBColor parses rgb:r/g/b (1..4 hex digits), scaled to 0..255.
func parseRGBColor(color []byte) (ColorRGB, bool) {
	// Hand-locate '/'; strings.Split(string) would copy the spec per event.
	i := bytes.IndexByte(color, '/')
	if i < 0 {
		return ColorRGB{}, false
	}
	j := bytes.IndexByte(color[i+1:], '/')
	if j < 0 {
		return ColorRGB{}, false
	}
	j += i + 1
	if bytes.IndexByte(color[j+1:], '/') >= 0 {
		return ColorRGB{}, false
	}
	scale := func(in []byte) (uint8, bool) {
		if len(in) == 0 || len(in) > 4 {
			return 0, false
		}
		v, ok := parseHex(in)
		if !ok {
			return 0, false
		}
		maxVal := pow16(len(in)) - 1
		if maxVal == 0 {
			return 0, false
		}
		return uint8(255 * v / maxVal), true
	}
	r, ok := scale(color[:i])
	if !ok {
		return ColorRGB{}, false
	}
	g, ok := scale(color[i+1 : j])
	if !ok {
		return ColorRGB{}, false
	}
	b, ok := scale(color[j+1:])
	if !ok {
		return ColorRGB{}, false
	}
	return ColorRGB{R: r, G: g, B: b}, true
}

// parseLegacyColor parses variable-width #rgb, verbatim for oracle parity.
func parseLegacyColor(color []byte) (ColorRGB, bool) {
	itemLen := len(color) / 3
	colorFromSlice := func(slice []byte) (uint8, bool) {
		v, ok := parseHex(slice)
		if !ok {
			return 0, false
		}
		col := v << 4
		shift := uint(4 * (len(slice) - 1))
		return uint8(col >> shift), true
	}
	if itemLen == 0 {
		return ColorRGB{}, false
	}
	r, ok := colorFromSlice(color[:itemLen])
	if !ok {
		return ColorRGB{}, false
	}
	g, ok := colorFromSlice(color[itemLen : itemLen*2])
	if !ok {
		return ColorRGB{}, false
	}
	b, ok := colorFromSlice(color[itemLen*2:])
	if !ok {
		return ColorRGB{}, false
	}
	return ColorRGB{R: r, G: g, B: b}, true
}

// parseNumber parses decimal ASCII into u8, overflow-checked; junk fails.
func parseNumber(input []byte) (uint8, bool) {
	if len(input) == 0 {
		return 0, false
	}
	var num uint8
	for _, c := range input {
		if c < '0' || c > '9' {
			return 0, false
		}
		d := (c - '0')
		if num > (255-d)/10 {
			return 0, false // checked_mul(10).checked_add(d) overflow
		}
		num = num*10 + d
	}
	return num, true
}

// parsePaletteIndex parses an OSC 4/104 color index: 0..255 palette, 256..260 special attribute aliases.
func parsePaletteIndex(input []byte) (uint16, bool) {
	if len(input) == 0 {
		return 0, false
	}
	var n uint16
	for _, c := range input {
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint16(c - '0')
		if n > (260-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	return n, true
}

// parsePaletteEntries parses OSC 4 pairs; a bad pair ends the list, keeping the valid prefix (ghostty/xterm).
func parsePaletteEntries(params [][]byte) ([]paletteEntry, bool) {
	toks := oscColorTokens(params)
	out := make([]paletteEntry, 0, len(toks)/2)
	for i := 0; i+1 < len(toks); i += 2 {
		idx, ok := parsePaletteIndex(toks[i])
		if !ok {
			break
		}
		entry := paletteEntry{index: idx}
		if bytes.Equal(toks[i+1], []byte("?")) {
			entry.spec = colorQuery
		} else {
			rgb, ok := xparseColor(toks[i+1])
			if !ok {
				break
			}
			entry.spec = colorSet
			entry.rgb = rgb
		}
		out = append(out, entry)
	}
	return out, true
}

// parseCursorShape parses CursorShape=N (0 block/1 beam/2 underline).
func parseCursorShape(params [][]byte) (CursorShape, bool) {
	if len(params) < 2 || len(params[1]) < 13 || string(params[1][:12]) != "CursorShape=" {
		return 0, false
	}
	switch params[1][12] {
	case '0':
		return CursorShapeBlock, true
	case '1':
		return CursorShapeBeam, true
	case '2':
		return CursorShapeUnderline, true
	}
	return 0, false
}

// parseClipboard parses OSC 52 load (`?`) or store; kind defaults to 'c'.
func parseClipboard(params [][]byte) (clipboardOp, bool) {
	if len(params) < 3 {
		return clipboardOp{}, false
	}
	kind := byte('c')
	if len(params[1]) > 0 {
		kind = params[1][0]
	}
	if bytes.Equal(params[2], []byte("?")) {
		return clipboardOp{load: true, kind: kind}, true
	}
	return clipboardOp{kind: kind, payload: params[2]}, true
}

// parsePaletteReset parses OSC 104; an empty or all-invalid list resets all palette colors.
func parsePaletteReset(params [][]byte) paletteReset {
	toks := oscColorTokens(params)
	indices := make([]uint16, 0, len(toks))
	for _, p := range toks {
		if n, ok := parsePaletteIndex(p); ok {
			indices = append(indices, n)
		}
	}
	if len(indices) == 0 {
		return paletteReset{all: true}
	}
	return paletteReset{indices: indices}
}

// parseHex parses non-empty ASCII hex bytes into a uint (up to 16 bits).
func parseHex(s []byte) (uint, bool) {
	if len(s) == 0 {
		return 0, false
	}
	var v uint
	for _, c := range s {
		d := hexDigit(c)
		if d < 0 {
			return 0, false
		}
		v = v<<4 | uint(d)
	}
	return v, true
}

// pow16 returns 16^n (n in 1..4).
func pow16(n int) uint {
	v := uint(1)
	for range n {
		v *= 16
	}
	return v
}
