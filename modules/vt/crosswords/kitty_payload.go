// Kitty image payload decoding and size limits.

package crosswords

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"

	"github.com/antgroup/hugescm/modules/graphics"
)

func kittyDecodeLimit() int { return min(kittyMaxGraphicBytes, kittyStorageLimit) }

// kittyLimitFailure names the ceiling a decoded length crossed.
func kittyLimitFailure(n int) string {
	if n > kittyMaxGraphicBytes {
		return "E2BIG: image too large"
	}
	if n > kittyStorageLimit {
		return kittyOOM
	}
	return ""
}

// base64DecodedLen returns the decoded size of padded or raw base64 without decoding.
func base64DecodedLen(s []byte) int {
	n := len(s)
	if n == 0 {
		return 0
	}
	if n%4 == 0 {
		pad := 0
		if s[n-1] == '=' {
			pad = 1
			if n >= 2 && s[n-2] == '=' {
				pad = 2
			}
		}
		return n/4*3 - pad
	}
	return n/4*3 + (n%4)*3/4
}

// pngDecodedLen returns the RGBA byte length from a PNG IHDR, or false when not PNG-headed.
func pngDecodedLen(data []byte) (uint64, bool) {
	if len(data) < 24 || !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR")) {
		return 0, false
	}
	w := uint64(data[16])<<24 | uint64(data[17])<<16 | uint64(data[18])<<8 | uint64(data[19])
	h := uint64(data[20])<<24 | uint64(data[21])<<16 | uint64(data[22])<<8 | uint64(data[23])
	if h != 0 && w > (^uint64(0)/4)/h {
		return ^uint64(0), true
	}
	return w * h * 4, true
}

// kittyCreateGraphicData: medium, inflate, decode; ""=ok else error.
func kittyCreateGraphicData(cmd *kittyCommand) (*graphics.GraphicData, string) {
	const maxDim uint32 = 10000
	if cmd.format != kittyPNG && (cmd.width > maxDim || cmd.height > maxDim) {
		return nil, "EINVAL: dimensions too large"
	}
	raw, failMsg := kittyRawData(cmd)
	if failMsg != "" {
		return nil, failMsg
	}
	raw, failMsg = kittyInflateZlib(raw, cmd.compression)
	if failMsg != "" {
		return nil, failMsg
	}
	// PNG picks dimensions post-decode; raw formats must declare s= and v=.
	if cmd.format != kittyPNG && (cmd.width == 0 || cmd.height == 0) {
		return nil, "EINVAL: dimensions required"
	}
	if cmd.format != kittyPNG && uint64(cmd.width)*uint64(cmd.height)*4 > uint64(kittyStorageLimit) {
		return nil, kittyOOM
	}

	pixels := raw
	var bytesPerPx int // bytes/pixel of the source format
	switch cmd.format {
	case kittyRgba32:
		bytesPerPx = 4
	case kittyRgb24:
		bytesPerPx = 3
		// Convert RGB24 → RGBA.
		out := make([]byte, len(pixels)/3*4)
		j := 0
		for i := 0; i+3 <= len(pixels); i += 3 {
			out[j] = pixels[i]
			out[j+1] = pixels[i+1]
			out[j+2] = pixels[i+2]
			out[j+3] = 255
			j += 4
		}
		pixels = out
	case kittyGrayAlpha:
		bytesPerPx = 2
		out := make([]byte, len(pixels)/2*4)
		j := 0
		for i := 0; i+2 <= len(pixels); i += 2 {
			g := pixels[i]
			a := pixels[i+1]
			out[j] = g
			out[j+1] = g
			out[j+2] = g
			out[j+3] = a
			j += 4
		}
		pixels = out
	case kittyGray:
		bytesPerPx = 1
		out := make([]byte, len(pixels)*4)
		j := 0
		for i := range pixels {
			g := pixels[i]
			out[j] = g
			out[j+1] = g
			out[j+2] = g
			out[j+3] = 255
			j += 4
		}
		pixels = out
	case kittyPNG:
		// PNG payload -> RGBA; width/height picked up post-decode.
		decodedLen, isPNG := pngDecodedLen(pixels)
		if !isPNG {
			return nil, "EINVAL: invalid data"
		}
		if decodedLen > uint64(kittyStorageLimit) {
			return nil, kittyOOM
		}
		gd, err := graphics.DecodeImage(graphics.NewGraphicID(0), pixels)
		if err != nil {
			return nil, "EINVAL: invalid data"
		}
		// Post-decode dimension cap (re-checked after decode).
		if uint32(gd.Width) > maxDim || uint32(gd.Height) > maxDim {
			return nil, "EINVAL: dimensions too large"
		}
		if len(gd.Pixels) > kittyStorageLimit {
			return nil, kittyOOM
		}
		return &gd, ""
	default:
		return nil, "EINVAL: unsupported format"
	}
	// Raw format → RGBA built above; sanity-check the payload covers WxH.
	want := int(cmd.width) * int(cmd.height) * bytesPerPx
	if len(raw) < want {
		return nil, "EINVAL: invalid data"
	}
	gd := &graphics.GraphicData{
		ID:        graphics.NewGraphicID(0),
		Width:     int(cmd.width),
		Height:    int(cmd.height),
		ColorType: graphics.ColorTypeRGBA,
		Pixels:    pixels[:int(cmd.width)*int(cmd.height)*4],
		IsOpaque:  false,
	}
	return gd, ""
}

// kittyRawData: only inline payloads are accepted; non-direct mediums reply EBADF so clients fall back to t=d.
func kittyRawData(cmd *kittyCommand) ([]byte, string) {
	switch cmd.medium {
	case kittyDirect:
		if len(cmd.payload) > kittyMaxGraphicBytes {
			return nil, "E2BIG: image too large"
		}
		if len(cmd.payload) > kittyStorageLimit {
			return nil, kittyOOM
		}
		return cmd.payload, ""
	case kittyFile, kittyTempFile, kittySharedMemory:
		return nil, kittyMediaDisabled
	default:
		return nil, "EINVAL: unsupported medium"
	}
}

// kittyMediaDisabled: t=f/t=t/t=s are refused before any filesystem or shm access (file existence/size oracle).
const kittyMediaDisabled = "EBADF:Failed to read image file"

// kittyReadBlockSize is kittyReadBounded's fixed read block.
const kittyReadBlockSize = 64 << 10

// kittyReadReserve: geometric-growth cap; then commit to the ceiling.
const kittyReadReserve = 32 << 20

// kittyReadBounded reads r capped at ceiling; over=true on overrun.
func kittyReadBounded(r io.Reader, hint, ceiling int) (data []byte, over bool, err error) {
	if hint < 0 {
		hint = 0
	}
	if hint > ceiling {
		hint = ceiling
	}
	data = make([]byte, 0, hint)
	block := make([]byte, kittyReadBlockSize)
	for {
		n, rerr := r.Read(block)
		if n > 0 {
			room := ceiling - len(data)
			if room <= 0 {
				return data, true, nil
			}
			if n > room {
				data = append(data, block[:room]...)
				return data, true, nil
			}
			if need := len(data) + n; need > cap(data) {
				next := max(
					// geometric while under the reserve
					cap(data)*2, need)
				if next > kittyReadReserve && kittyReadReserve < ceiling {
					next = ceiling // one commit to the ceiling, then in-place
				}
				if next > ceiling {
					next = ceiling
				}
				grown := make([]byte, len(data), next)
				copy(grown, data)
				data = grown
			}
			data = append(data, block[:n]...)
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return data, false, nil
			}
			return nil, false, rerr
		}
	}
}

// kittyInflateZlib inflates o=z body capped at the decode limit+1 vs zip bombs.
func kittyInflateZlib(raw []byte, comp kittyCompression) ([]byte, string) {
	if comp != kittyZlib {
		return raw, ""
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, "EINVAL: decompression failed"
	}
	defer zr.Close() // nolint:errcheck // best-effort close
	out, over, err := kittyReadBounded(zr, len(raw), kittyDecodeLimit()+1)
	if err != nil {
		return nil, "EINVAL: decompression failed"
	}
	// over catches mid-stream overrun; the length check an exact-cap ending.
	if over || len(out) > kittyDecodeLimit() {
		return nil, kittyLimitFailure(len(out))
	}
	return out, ""
}

// encodeKittyResponse emits ESC_G i=,I=,p=;<msg> ST per q= quiet rules.
