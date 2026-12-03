// Sixel decoder: DCS q <data> ST → graphics.GraphicData.
// 1024 color registers, 4096² dimension cap.
package crosswords

import (
	"errors"
	"math"
	"math/bits"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// colorRegister is the per-pixel palette index.
type colorRegister uint16

// maxColorRegisters caps color registers (spec 256 + headroom).
const maxColorRegisters = 1024

// regTransparent marks transparent pixels; renders alpha-0.
const regTransparent colorRegister = colorRegister(^uint16(0))

// maxCommandParams caps params per sixel command; trailing params dropped.
const maxCommandParams = 5

// Sixel sentinel errors: never cross the DCS seam; parity tests match them.
var (
	errSixelTooBig         = errors.New("sixel: image dimensions too big")
	errSixelInvalidColor   = errors.New("sixel: invalid color component")
	errSixelBadCoordSystem = errors.New("sixel: invalid color coordinate system")
)

// sixelCommand is a command found in the picture-definition stream.
type sixelCommand int8

const (
	cmdRepeatIntroducer sixelCommand = iota // `!` — repeat count before a sixel
	cmdRaster                               // `"` raster attrs (P1;P2;W;H)
	cmdColorIntroducer                      // `#` — color select/define
	cmdCarriageReturn                       // `$` — to graphic left margin
	cmdNextLine                             // `-` left margin + one sixel row
)

// sixelCommandParser parses command param bytes; ';' advances pos,
// overflow is dropped.
type sixelCommandParser struct {
	command sixelCommand
	params  [maxCommandParams]uint16
	pos     int
}

func newSixelCommandParser(c sixelCommand) sixelCommandParser {
	return sixelCommandParser{command: c}
}

func (cp *sixelCommandParser) put(b byte) {
	if cp.pos >= maxCommandParams {
		return
	}
	switch {
	case b >= '0' && b <= '9':
		// Saturating mul-then-add: cap at u16 max instead of wrapping.
		cur := &cp.params[cp.pos]
		d := uint16(b - '0')
		if *cur > (^uint16(0)-d)/10 {
			*cur = ^uint16(0)
		} else {
			*cur = *cur*10 + d
		}
	case b == ';':
		cp.pos++
		// Unknown bytes are ignored.
	}
}

// finish applies the parsed command to the sixel decoder.
func (cp *sixelCommandParser) finish(p *sixelParser) error {
	switch cp.command {
	case cmdRepeatIntroducer:
		p.repeatCount = int(cp.params[0])
	case cmdRaster:
		if cp.pos >= 3 {
			if err := p.ensureSize(int(cp.params[2]), int(cp.params[3])); err != nil {
				return err
			}
		}
	case cmdColorIntroducer:
		register := colorRegister(cp.params[0])
		if cp.pos >= 4 {
			rgb, err := func() (ColorRGB, error) {
				switch cp.params[1] {
				case 1: // HLS: hue 0..=360, luminance and saturation 0..=100.
					if cp.params[2] > 360 || cp.params[3] > 100 || cp.params[4] > 100 {
						return ColorRGB{}, errSixelInvalidColor
					}
					return hlsToRGB(cp.params[2], cp.params[3], cp.params[4]), nil
				case 2: // RGB: all components 0..=100.
					if cp.params[2] > 100 || cp.params[3] > 100 || cp.params[4] > 100 {
						return ColorRGB{}, errSixelInvalidColor
					}
					return rgb(cp.params[2], cp.params[3], cp.params[4], 100), nil
				default: // Invalid coordinate system.
					return ColorRGB{}, errSixelBadCoordSystem
				}
			}()
			if err != nil {
				return err
			}
			p.setColorRegister(register, rgb)
		}
		p.selectedColorRegister = register
	case cmdCarriageReturn:
		p.x = 0
	case cmdNextLine:
		p.x = 0
		p.y += 6
	}
	return nil
}

// sixelByte is 6 vertical pixels; byte = stream value - 0x3F, in 0..=63.
type sixelByte uint8

func newSixelByte(b byte) sixelByte { return sixelByte(b - 0x3F) }

// height returns printed rows: 8 - leading_zeros; zero prints 0 rows.
func (s sixelByte) height() int {
	if s == 0 {
		return 0
	}
	return 8 - bits.LeadingZeros8(uint8(s))
}

// dots is the sixel's 6 dot bits, position 0 (top) → 5 (bottom).
func (s sixelByte) dots() [6]bool {
	var out [6]bool
	for pos := range 6 {
		out[pos] = (uint8(s)>>uint(pos))&1 != 0
	}
	return out
}

// sixelParser decodes the picture definition of a Sixel data stream.
type sixelParser struct {
	commandParser         sixelCommandParser // active cmd parser, reused
	hasCommand            bool
	width, height         int
	pixels                []colorRegister // indexed-register raster
	background            colorRegister   // the register for empty pixels
	colorRegisters        []ColorRGB      // RGB per register (the palette built)
	selectedColorRegister colorRegister
	repeatCount           int
	x, y                  int
}

// newSixelParser builds a decoder from DCS params.
// Ps2=1 means transparent bg; nil palette = default.
func newSixelParser(params *parser.Params, sharedPalette []ColorRGB) *sixelParser {
	p := &sixelParser{}
	// Ps2 is the 2nd DCS parameter's first sub-value.
	var ps2 uint16
	if groups := params.Groups(); len(groups) >= 2 && len(groups[1]) > 0 {
		ps2 = groups[1][0]
	}
	if ps2 == 1 {
		p.background = regTransparent
	} else {
		p.background = colorRegister(0)
	}
	if sharedPalette != nil {
		// Copy: decoder extends registers lazily; in-place append would write
		// through the shared registers the previous image handed over.
		p.colorRegisters = append([]ColorRGB(nil), sharedPalette...)
	} else {
		initSixelColorRegisters(p)
	}
	return p
}

// put parses one byte from the Sixel stream.
func (p *sixelParser) put(b byte) error {
	switch {
	case b == '!':
		return p.startCommand(cmdRepeatIntroducer)
	case b == '"':
		return p.startCommand(cmdRaster)
	case b == '#':
		return p.startCommand(cmdColorIntroducer)
	case b == '$':
		return p.startCommand(cmdCarriageReturn)
	case b == '-':
		return p.startCommand(cmdNextLine)
	case (b >= '0' && b <= '9') || b == ';':
		if p.hasCommand {
			p.commandParser.put(b)
		}
	case b >= 0x3F && b <= 0x7E:
		return p.addSixel(newSixelByte(b))
	default:
		// Invalid bytes finish the active command then drop.
		return p.finishCommand()
	}
	return nil
}

func (p *sixelParser) startCommand(c sixelCommand) error {
	if err := p.finishCommand(); err != nil {
		return err
	}
	p.commandParser = newSixelCommandParser(c)
	p.hasCommand = true
	return nil
}

func (p *sixelParser) finishCommand() error {
	if p.hasCommand {
		cp := p.commandParser
		p.hasCommand = false
		return cp.finish(p)
	}
	return nil
}

// setColorRegister sets register RGB (components 0..=100), extends lazily.
func (p *sixelParser) setColorRegister(r colorRegister, c ColorRGB) {
	idx := int(r)
	if idx >= maxColorRegisters {
		return
	}
	for len(p.colorRegisters) <= idx {
		p.colorRegisters = append(p.colorRegisters, ColorRGB{})
	}
	p.colorRegisters[idx] = c
}

// ensureSize resizes raster; width growth relocates rows, new px get bg.
func (p *sixelParser) ensureSize(width, height int) error {
	if p.width >= width && p.height >= height {
		return nil
	}
	if width > graphics.MAX_GRAPHIC_DIMENSIONS[0] || height > graphics.MAX_GRAPHIC_DIMENSIONS[1] {
		return errSixelTooBig
	}
	if len(p.pixels) == 0 {
		p.width, p.height = width, height
		p.pixels = make([]colorRegister, width*height)
		for i := range p.pixels {
			p.pixels[i] = p.background
		}
		return nil
	}
	// Width big enough: extend the buffer with new background rows.
	if p.width >= width {
		for len(p.pixels) < height*p.width {
			p.pixels = append(p.pixels, p.background)
		}
		p.height = height
		return nil
	}
	// New width is bigger: relocate each existing row to its new stride.
	height = max(height, p.height)
	for len(p.pixels) < height*width {
		p.pixels = append(p.pixels, p.background)
	}
	for y := p.height - 1; y >= 0; y-- {
		for x := p.width - 1; x >= 0; x-- {
			old := y*p.width + x
			newIdx := y*width + x
			p.pixels[old], p.pixels[newIdx] = p.pixels[newIdx], p.pixels[old]
		}
	}
	p.width = width
	p.height = height
	return nil
}

// addSixel: selected register stamped on lit dots, repeat cols (def 1).
func (p *sixelParser) addSixel(s sixelByte) error {
	if err := p.finishCommand(); err != nil {
		return err
	}
	// max(1, repeat_count) — a zero repeat means one.
	repeat := max(p.repeatCount, 1)
	p.repeatCount = 0
	if err := p.ensureSize(p.x+repeat, p.y+s.height()); err != nil {
		return err
	}
	if s != 0 {
		index := p.width*p.y + p.x
		for _, dot := range s.dots() {
			if dot {
				for px := range repeat {
					p.pixels[index+px] = p.selectedColorRegister
				}
			}
			index += p.width
		}
	}
	p.x += repeat
	return nil
}

// finish finalizes the raster into a GraphicData, returning its palette.
func (p *sixelParser) finish() (graphics.GraphicData, []ColorRGB, error) {
	if err := p.finishCommand(); err != nil {
		return graphics.GraphicData{}, nil, err
	}
	maxReg := len(p.colorRegisters)
	// [r,g,b,255] per register — a lookup table for fast indexed→RGBA.
	lut := make([][4]uint8, maxReg)
	for i, c := range p.colorRegisters {
		lut[i] = [4]uint8{c.R, c.G, c.B, 255}
	}
	rgba := make([]byte, len(p.pixels)*4)
	isOpaque := true
	for i, register := range p.pixels {
		off := i * 4
		if register == regTransparent {
			isOpaque = false
			continue // rgba already zeroed
		}
		idx := int(register)
		var px [4]uint8
		if idx < maxReg {
			px = lut[idx]
		} else {
			px = [4]uint8{0, 0, 0, 255}
		}
		rgba[off], rgba[off+1], rgba[off+2], rgba[off+3] = px[0], px[1], px[2], px[3]
	}
	// ID 0 is a placeholder; caller assigns the atlas id (wire carries none).
	return graphics.GraphicData{
		ID:        graphics.NewGraphicID(0),
		Width:     p.width,
		Height:    p.height,
		ColorType: graphics.ColorTypeRGBA,
		Pixels:    rgba,
		IsOpaque:  isOpaque,
	}, p.colorRegisters, nil
}

// hlsToRGB converts HLS to sRGB; hue match on integer hue/60.
func hlsToRGB(hue, lum, sat uint16) ColorRGB {
	if sat == 0 {
		return rgb(lum, lum, lum, 100)
	}
	l := float64(lum)
	var c0 float64
	if l > 50 {
		c0 = (l*4)/100 - 1
	} else {
		c0 = -(2*(l/100) - 1)
	}
	c := float64(sat) * (1 - c0) / 2
	mx := l + c
	mn := l - c
	shifted := (hue + 240) % 360
	h := float64(shifted)
	var r, g, b float64
	switch shifted / 60 { // integer division
	case 0:
		r, g, b = mx, mn+(mx-mn)*(h/60), mn
	case 1:
		r, g, b = mn+(mx-mn)*((120-h)/60), mx, mn
	case 2:
		r, g, b = mn, mx, mn+(mx-mn)*((h-120)/60)
	case 3:
		r, g, b = mn, mn+(mx-mn)*((240-h)/60), mx
	case 4:
		r, g, b = mn+(mx-mn)*((h-240)/60), mn, mx
	case 5:
		r, g, b = mx, mn, mn+(mx-mn)*((360-h)/60)
	}
	return ColorRGB{
		R: clampU8(r), G: clampU8(g), B: clampU8(b),
	}
}

// initSixelColorRegisters seeds the VT-340 colors sixel art assumes.
func initSixelColorRegisters(p *sixelParser) {
	// (r, g, b) in 0..=100 components, scaled to 0..=255 by rgb().
	regs := []struct{ r, g, b uint16 }{
		{0, 0, 0}, {20, 20, 80}, {80, 13, 13}, {20, 80, 20},
		{80, 20, 80}, {20, 80, 80}, {80, 80, 20}, {53, 53, 53},
		{26, 26, 26}, {33, 33, 60}, {60, 26, 26}, {33, 60, 33},
		{60, 33, 60}, {33, 60, 60}, {60, 60, 33}, {80, 80, 80},
	}
	for i, c := range regs {
		p.setColorRegister(colorRegister(i), rgb(c.r, c.g, c.b, 100))
	}
}

// rgb builds ColorRGB from 0..=mx comps; mx==255 passthrough, else scaled.
func rgb(r, g, b, mx uint16) ColorRGB {
	if mx == 255 {
		return ColorRGB{R: uint8(r), G: uint8(g), B: uint8(b)}
	}
	return ColorRGB{
		R: uint8((r*255 + mx/2) / mx),
		G: uint8((g*255 + mx/2) / mx),
		B: uint8((b*255 + mx/2) / mx),
	}
}

// clampU8 is the HLS→sRGB clamp: round(x*255/100), mod 256, clamp >= 0.
func clampU8(x float64) uint8 {
	v := math.Round(x * 255.0 / 100.0)
	if v < 0 {
		v = 0
	}
	v = math.Mod(v, 256)
	return uint8(v)
}
