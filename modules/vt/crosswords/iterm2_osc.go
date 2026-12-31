// iTerm2 inline images: OSC 1337 File= payloads only; other 1337 uses drop.

package crosswords

import (
	"bytes"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/graphics"
)

// Inline-image cursor movement: 2 = row below, 1 = stay, 3 = beside image,
// 4 = kitty's x+=cols / y+=rows-1.
const (
	cursorRightOfImage uint8 = 2
	cursorDoNotMove    uint8 = 1
	cursorBesideImage  uint8 = 3
	cursorKittyAdvance uint8 = 4
)

// parseITerm2File: OSC 1337 File=base64 → placed graphic; ok=false drops.
func parseITerm2File(params [][]byte) (graphics.GraphicData, uint8, bool) {
	kv, contents, ok := iterm2ParamValues(params)
	if !ok {
		return graphics.GraphicData{}, 0, false
	}
	if kv["inline"] != "1" {
		return graphics.GraphicData{}, 0, false
	}
	payload, ok := decodeBase64(contents)
	if !ok {
		return graphics.GraphicData{}, 0, false // undecodable base64, dropped
	}
	// ID 0 = placeholder; caller assigns atlas id via nextAtlasGraphicID.
	gd, err := graphics.DecodeImage(graphics.NewGraphicID(0), payload)
	if err != nil {
		return graphics.GraphicData{}, 0, false // undecodable image, dropped
	}
	move := cursorRightOfImage
	if kv["doNotMoveCursor"] == "1" {
		move = cursorDoNotMove
	}
	gd.Resize = iterm2ResizeParam(kv)
	return gd, move, true
}

// iterm2ParamValues: splits on '='; last param's contents after first ':'.
func iterm2ParamValues(params [][]byte) (map[string]string, []byte, bool) {
	kv := make(map[string]string)
	var contents []byte
	for idx, param := range params[1:] {
		p := param
		if idx == 0 {
			rest, ok := bytes.CutPrefix(p, []byte("File="))
			if !ok {
				return nil, nil, false
			}
			p = rest
		}
		sep := bytes.IndexByte(p, '=')
		if sep < 0 {
			continue
		}
		key := p[:sep]
		value := p[sep+1:]
		// Last param carries the contents after the first ':'.
		if idx+2 == len(params) {
			if csep := bytes.IndexByte(value, ':'); csep >= 0 {
				contents = value[csep+1:]
				value = value[:csep]
			}
		}
		if utf8.Valid(key) && utf8.Valid(value) {
			kv[string(key)] = string(value)
		}
	}
	if contents == nil {
		return nil, nil, false
	}
	return kv, contents, true
}

// iterm2ResizeParam reads width/height: `auto`, `N` cells, `Npx`, `N%`.
func iterm2ResizeParam(kv map[string]string) *graphics.ResizeCommand {
	width, ok := iterm2ParseResizeValue(kv["width"])
	if !ok {
		return nil
	}
	height, ok := iterm2ParseResizeValue(kv["height"])
	if !ok {
		return nil
	}
	preserve := kv["preserveAspectRatio"] != "0"
	return &graphics.ResizeCommand{
		Width:               width,
		Height:              height,
		PreserveAspectRatio: preserve,
	}
}

// iterm2ParseResizeValue parses one width/height; false if unrecognized.
func iterm2ParseResizeValue(v string) (graphics.ResizeParameter, bool) {
	if v == "" || v == "auto" {
		return graphics.ResizeParameter{Kind: graphics.ResizeAuto}, true
	}
	// Split on the first non-digit; none ⇒ a bare integer = cells count.
	firstNondigit := -1
	for i := range v {
		if v[i] < '0' || v[i] > '9' {
			firstNondigit = i
			break
		}
	}
	if firstNondigit < 0 {
		n, ok := parseU32(v)
		if !ok {
			return graphics.ResizeParameter{}, false
		}
		return graphics.ResizeParameter{Kind: graphics.ResizeCells, N: n}, true
	}
	number, unit := v[:firstNondigit], v[firstNondigit:]
	n, ok := parseU32(number)
	if !ok {
		return graphics.ResizeParameter{}, false
	}
	switch unit {
	case "%":
		return graphics.ResizeParameter{Kind: graphics.ResizeWindowPercent, N: n}, true
	case "px":
		return graphics.ResizeParameter{Kind: graphics.ResizePixels, N: n}, true
	}
	return graphics.ResizeParameter{}, false
}

// parseU32: decimal ASCII → uint32, overflow-checked; non-digit = false.
func parseU32(s string) (uint32, bool) {
	if s == "" {
		return 0, false
	}
	var n uint32
	for i := range s {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		d := uint32(c - '0')
		if n > (^uint32(0)-d)/10 {
			return 0, false // overflow
		}
		n = n*10 + d
	}
	return n, true
}
