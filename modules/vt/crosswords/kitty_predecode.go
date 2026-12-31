package crosswords

import (
	"bytes"
	"encoding/binary"
	"math/bits"
	"sync"

	"github.com/antgroup/hugescm/modules/graphics"
)

// apcUnderscore anchors the APC scan; a missed intro only skips predecode.
const apcUnderscore = 0x5F

// kittyPredecodeMax caps the memo decoded payload; past it, decline.
const kittyPredecodeMax = 64 << 20

// kittyPredecodeEncodedMax caps the encoded input the memo keeps: a skip-decode
// hit trades one retained encoded copy for one decode, which pays off on
// repeated small frames but is pure retention for large one-shot images. Past
// the cap the live parse decodes normally and the decoded-payload memo still
// serves repeats. A var so tests can shrink it.
var kittyPredecodeEncodedMax = 4 << 20

// clearKittyPredecode drops the memoized decoded frame; called when the store it could re-serve dies.
func (t *Crosswords) clearKittyPredecode() {
	p := &t.kittyPredec
	p.mu.Lock()
	p.gd = nil
	p.payload = nil
	p.payloadB64 = nil
	p.mu.Unlock()
}

// kittyPredecode: last pre-decoded frame, keyed on full decoder inputs.
type kittyPredecode struct {
	mu          sync.Mutex
	format      kittyFormat
	medium      kittyMedium
	compression kittyCompression
	width       uint32
	height      uint32
	payload     []byte // immutable after decode; only read
	payloadB64  []byte // encoded input the decode came from; immutable
	gd          *graphics.GraphicData
}

// PrematchKittyTransmit pre-decodes direct-media APC frames off-lock.
func (t *Crosswords) PrematchKittyTransmit(data []byte) {
	defer func() {
		// Self-defense: the locked advance replays the bytes under its guard.
		_ = recover()
	}()
	limit := min(apcRawLimit(), kittyPredecodeMax*4/3+apcRawSlack)
	for start := 0; start < len(data); {
		j := bytes.IndexByte(data[start:], apcUnderscore)
		if j < 0 {
			return
		}
		i := start + j
		if i == start || data[i-1] != 0x1B {
			start = i + 1
			continue
		}
		// Resume after ESC _ so the body re-accumulates apcBuf, 'G' included.
		body, end := scanApcPutClass(data, i+1, limit)
		if end < 0 {
			return // batch trailed off mid-frame or past predecode limit — accumulator's business
		}
		t.storeKittyPredecode(body)
		start = end
	}
}

// scanApcPutClass: APC body + index past terminator; -1 = cut off or over limit.
func scanApcPutClass(data []byte, i, limit int) ([]byte, int) {
	var body []byte
	for j := i; j < len(data); {
		k := apcRunEnd(data, j)
		if k > j {
			if len(body)+k-j > limit {
				return nil, -1
			}
			body = append(body, data[j:k]...)
			j = k
		}
		if j >= len(data) {
			return nil, -1
		}
		switch data[j] {
		case 0x07: // BEL terminates; nothing appended
			return body, j + 1
		case 0x18, 0x1A: // CAN/SUB append then terminate (advanceApcString)
			return append(body, data[j]), j + 1
		case 0x1B: // ESC → ApcEnd (ST's ESC half)
			return body, j + 1
		default: // any other C0: ignored, not accumulated
			j++
		}
	}
	return nil, -1
}

// apcRunEnd returns the first index at or after i holding a byte below 0x20.
func apcRunEnd(data []byte, i int) int {
	const ones, high = 0x0101_0101_0101_0101, 0x8080_8080_8080_8080
	for i+8 <= len(data) {
		w := binary.LittleEndian.Uint64(data[i:])
		if stop := (w - ones*0x20) &^ w & high; stop != 0 {
			return i + bits.TrailingZeros64(stop)/8
		}
		i += 8
	}
	for i < len(data) && data[i] >= 0x20 {
		i++
	}
	return i
}

// storeKittyPredecode pre-decodes one APC body, stashes success only.
func (t *Crosswords) storeKittyPredecode(body []byte) {
	if len(body) == 0 || body[0] != 'G' {
		return
	}
	// WezTerm-style split: control before ';', payload after.
	controlBytes, payloadBytes, _ := bytes.Cut(body[1:], []byte{';'})
	controlBytes = trimTrailingESC(controlBytes)
	payloadBytes = trimTrailingESC(payloadBytes)
	cmd := defaultKittyCommand()
	if len(controlBytes) > 0 {
		parseKittyControlData(&cmd, controlBytes)
	}
	if cmd.parseError != "" || cmd.more || cmd.medium != kittyDirect {
		return
	}
	if len(payloadBytes) > 0 {
		if base64DecodedLen(payloadBytes) > kittyPredecodeMax {
			return
		}
		decoded, ok := decodeBase64(payloadBytes)
		if !ok {
			return
		}
		cmd.payload = decoded
	}
	gd, failMsg := kittyCreateGraphicData(&cmd)
	if failMsg != "" || gd == nil || len(cmd.payload) > kittyPredecodeMax {
		return
	}
	p := &t.kittyPredec
	p.mu.Lock()
	p.format, p.medium, p.compression = cmd.format, cmd.medium, cmd.compression
	p.width, p.height = cmd.width, cmd.height
	p.payload = cmd.payload
	p.payloadB64 = nil
	if len(payloadBytes) <= kittyPredecodeEncodedMax {
		p.payloadB64 = payloadBytes
	}
	p.gd = gd
	p.mu.Unlock()
}

// predecodeEncoded: an encoded-input match skips the locked base64 decode.
func (t *Crosswords) predecodeEncoded(cmd *kittyCommand, payload []byte) ([]byte, bool) {
	p := &t.kittyPredec
	p.mu.Lock()
	match := p.gd != nil &&
		len(p.payloadB64) > 0 &&
		p.format == cmd.format &&
		p.medium == cmd.medium &&
		p.compression == cmd.compression &&
		p.width == cmd.width &&
		p.height == cmd.height &&
		bytes.Equal(p.payloadB64, payload)
	var dec []byte
	if match {
		dec = p.payload
	}
	p.mu.Unlock()
	return dec, match
}

// takeKittyPredecode returns a COPY on hit; miss runs the real decode.
func (t *Crosswords) takeKittyPredecode(cmd *kittyCommand) (*graphics.GraphicData, string) {
	if cmd.medium == kittyDirect && len(cmd.payload) > kittyStorageLimit {
		return nil, kittyOOM
	}
	copied := t.predecodeLookup(cmd)
	if copied != nil {
		if len(copied.Pixels) > kittyStorageLimit {
			return nil, kittyOOM
		}
		return copied, ""
	}
	return kittyCreateGraphicData(cmd)
}

// predecodeLookup: equality arm; the mutex covers fields + bytes.
func (t *Crosswords) predecodeLookup(cmd *kittyCommand) *graphics.GraphicData {
	p := &t.kittyPredec
	p.mu.Lock()
	match := p.gd != nil &&
		p.format == cmd.format &&
		p.medium == cmd.medium &&
		p.compression == cmd.compression &&
		p.width == cmd.width &&
		p.height == cmd.height &&
		bytes.Equal(p.payload, cmd.payload)
	var gd *graphics.GraphicData
	if match {
		copied := *p.gd
		gd = &copied
	}
	p.mu.Unlock()
	return gd
}
