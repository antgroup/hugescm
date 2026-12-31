package crosswords

import (
	"bytes"
	"math"
	"strconv"
	"sync"

	"github.com/antgroup/hugescm/modules/graphics"
)

// kittyCommand: parsed key=val fields; shared keys fork per action.
type kittyCommand struct {
	action       kittyAction
	quiet        uint8
	implicitID   bool
	format       kittyFormat
	medium       kittyMedium
	compression  kittyCompression
	width        uint32
	height       uint32
	size         uint32 // payload bytes (S=)
	offset       uint32 // O=
	imageID      uint32 // i=
	imageNumber  uint32 // I=
	placementID  uint32 // p=
	more         bool   // m=1 (more chunks follow)
	sourceX      uint32 // x=
	sourceY      uint32 // y=
	sourceWidth  uint32 // w=
	sourceHeight uint32 // h=
	cellXOffset  uint32 // X=
	cellYOffset  uint32 // Y=
	columns      uint32 // c=
	rows         uint32 // r=
	cursorMove   uint8  // C= (0      = move after image, 1 = don't)
	virtualPlace bool   // U=
	zIndex       int32  // z=
	payload      []byte
	// frameNumber: c= anim - a=f base, a=c dest, a=a current frame.
	frameNumber uint32
	// editFrame: r= anim - a=f edit (0=append), a=c source, a=a gap-set.
	editFrame uint32
	// frameGapMS: z= anim gap (<0 gapless); transmit z= stays in zIndex.
	frameGapMS int32
	// compMode: a=f X= (1=overwrite) / a=c C= (!=0 overwrite), else blend.
	compMode uint8
	// compBG: a=f Y= canvas fill, packed 0xRRGGBBAA (R most significant).
	compBG uint32
	// animAction: a=a s= playback key (1 stop / 2 run_wait / 3 run).
	animAction uint8
	// animLoops is the a=a v= loop count (0 ignored).
	animLoops uint32
	// chunkOnly: bare m= continuation; orphan id-less m=0 chunks dropped.
	chunkOnly bool
	// anonymous: neither i= nor I= was sent, so the assigned id is internal.
	anonymous bool
	// parseError: control-field refusal; EINVAL before any state change.
	parseError string
	// deletePolicy: d= of a=d; deleteFreed = capital form also frees data.
	deletePolicy kittyDeletePolicy
	deleteFreed  bool
}

// kittyVPKey: virtual-placement lookup key; id 0 matches any placement.
type kittyVPKey struct {
	imageID     uint32
	placementID uint32
}

// kittyVirtualPlacement: metadata-only placement at U+10EEEE cells.
type kittyVirtualPlacement struct {
	imageID      uint32
	placementID  uint32
	columns      uint32 // c=
	rows         uint32 // r=
	sourceX      uint32 // x=
	sourceY      uint32 // y=
	sourceWidth  uint32 // w=
	sourceHeight uint32 // h=
	cellXOffset  uint32 // X=
	cellYOffset  uint32 // Y=
	zIndex       int32  // z=
}

// kittyPendingImage: queued upload of stored pixels to GPU texture.
type kittyPendingImage struct {
	imageID uint32
	data    graphics.GraphicData
}

func defaultKittyCommand() kittyCommand {
	// chunkOnly starts true: a keyless command is as bare as m=-only.
	return kittyCommand{action: kittyTransmit, format: kittyRgba32, medium: kittyDirect, compression: kittyNone, chunkOnly: true}
}

// kittyCursorMoveImage maps C=: 0 = advance past image, 1 = do-not-move.
func kittyCursorMoveImage(v uint8) uint8 {
	if v == 1 {
		return cursorDoNotMove
	}
	return cursorKittyAdvance
}

// kittyAction letter mapping.
type kittyAction uint8

const (
	kittyTransmit kittyAction = iota
	kittyTransmitAndDisplay
	kittyQuery
	kittyPut // a=p placement — geometry is renderer-side, no-op at this layer
	kittyDelete
	kittyFrame   // a=f — animation frame transmit (kitty_animation.go)
	kittyAnimate // a=a — animation control (kitty_animation.go)
	kittyCompose // a=c — animation compose (kitty_animation.go)
)

func parseKittyAction(v []byte) kittyAction {
	switch string(v) {
	case "t":
		return kittyTransmit
	case "T":
		return kittyTransmitAndDisplay
	case "q":
		return kittyQuery
	case "p":
		return kittyPut
	case "d":
		return kittyDelete
	case "f":
		return kittyFrame
	case "a":
		return kittyAnimate
	case "c":
		return kittyCompose
	default:
		return kittyTransmit
	}
}

// kittyFormat numeric mapping.
type kittyFormat uint8

const (
	kittyGray kittyFormat = iota
	kittyGrayAlpha
	kittyRgb24
	kittyRgba32
	kittyPNG
)

func parseKittyFormat(v []byte) kittyFormat {
	switch string(v) {
	case "8":
		return kittyGray
	case "16":
		return kittyGrayAlpha
	case "24":
		return kittyRgb24
	case "32":
		return kittyRgba32
	case "100":
		return kittyPNG
	default:
		return kittyRgba32
	}
}

// kittyMedium transmission-medium mapping.
type kittyMedium uint8

const (
	kittyDirect kittyMedium = iota
	kittyFile
	kittyTempFile
	kittySharedMemory
)

func parseKittyMedium(v []byte) kittyMedium {
	switch string(v) {
	case "d":
		return kittyDirect
	case "f":
		return kittyFile
	case "t":
		return kittyTempFile
	case "s":
		return kittySharedMemory
	default:
		return kittyDirect
	}
}

// kittyCompression: o=z = zlib stream payload under the MAX_SIZE cap.
type kittyCompression uint8

const (
	kittyNone kittyCompression = iota
	kittyZlib
)

func parseKittyCompression(v []byte) kittyCompression {
	if len(v) == 1 && v[0] == 'z' {
		return kittyZlib
	}
	return kittyNone
}

// kittyDeletePolicy: the a=d d= key; capital forms also free the data.
type kittyDeletePolicy uint8

const (
	// kittyDelDefault: bare a=d (no d=): all visible placements, data stays.
	kittyDelDefault kittyDeletePolicy = iota
	// kittyDelAll is d=a; `kitten icat --clear` sends d=A (deleteFreed=true).
	kittyDelAll
	// kittyDelByID: d=i - image with id i= (p= narrows to one placement).
	kittyDelByID
	// kittyDelByNumber: d=n - NEWEST image with number I= (newest-wins).
	kittyDelByNumber
	// kittyDelGeometry is the d=c..z geometry scopes: a sequenced no-op here.
	kittyDelGeometry
)

// parseKittyDeletePolicy: d= -> policy; true = capital form frees data.
func parseKittyDeletePolicy(v string) (kittyDeletePolicy, bool) {
	switch v {
	case "A", "I", "N":
		return parseKittyDeleteLower(v[0] | 0x20), true
	case "", "a":
		return kittyDelAll, false
	case "i":
		return kittyDelByID, false
	case "n":
		return kittyDelByNumber, false
	default:
		// Geometry-scoped (and unrecognized): explicit no-op for now.
		return kittyDelGeometry, v < "a" || v > "z" // non-a-z keys = geometry scope
	}
}

func parseKittyDeleteLower(v byte) kittyDeletePolicy {
	switch v {
	case 'a':
		return kittyDelAll
	case 'i':
		return kittyDelByID
	default: // 'n'
		return kittyDelByNumber
	}
}

// kittyResponse is the parsed result + the reply.
type kittyResponse struct {
	graphicData *graphics.GraphicData
	response    string // the a=q handshake reply OR an EINVAL/ENOENT/E2BIG reply
	display     bool   // place directly (TransmitAndDisplay) vs store-only
	cursorMove  uint8
	delete      bool
	imageID     uint32
	imageNumber uint32
	placementID uint32
	// deletePolicy/deleteFreed feed deleteKittyImagesPolicy (a=d readings).
	deletePolicy kittyDeletePolicy
	deleteFreed  bool
	// storeOnly: a=t and a=T,U=1 store; upload fires at first placement.
	storeOnly bool
	// put: a=p places stored image, or transmits fresh pixels then places.
	put bool
	// virtualPlace: U=1 registers metadata only; app emits placeholders.
	virtualPlace bool
	// anonymous: image had neither i= nor I= (free with its last placement).
	anonymous bool
	// zIndex is the placement's z= (transmit-family reading).
	zIndex int32
	// columns/rows are the direct placement's c=/r= cell dims; placement is the virtual metadata.
	columns, rows uint32
	// cellXOffset/cellYOffset are the direct placement's X=/Y= sub-cell pixel offsets.
	cellXOffset, cellYOffset uint32
	placement                kittyVirtualPlacement
}

func (t *Crosswords) parseKittyAPC(buf []byte) (kittyResponse, bool) {
	if t.graphicsDisabled() {
		return kittyResponse{}, false // console buffers keep no kitty store; their graphics are dropped
	}
	if len(buf) == 0 || buf[0] != 'G' {
		return kittyResponse{}, false
	}

	// WezTerm-style splitn(2, ';'): control first, payload after.
	rest := buf[1:]
	controlBytes, payloadBytes, _ := bytes.Cut(rest, []byte{';'})
	// Strip a trailing 0x1b (left-over ST) from each half.
	controlBytes = trimTrailingESC(controlBytes)
	payloadBytes = trimTrailingESC(payloadBytes)

	cmd := defaultKittyCommand()
	if len(controlBytes) > 0 {
		parseKittyControlData(&cmd, controlBytes)
	}
	// Unparseable control field refuses the command before its payload.
	if cmd.parseError != "" {
		return kittyResponse{response: encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, cmd.parseError, cmd.quiet, true)}, true
	}
	cmd.anonymous = cmd.imageID == 0 && cmd.imageNumber == 0
	if len(payloadBytes) > 0 {
		if cmd.medium == kittyDirect && !cmd.more && !cmd.chunkOnly && base64DecodedLen(payloadBytes) > kittyStorageLimit {
			return kittyResponse{response: encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, kittyOOM, cmd.quiet, true)}, true
		}
		decoded, ok := []byte(nil), false
		if !cmd.more && !cmd.chunkOnly && len(t.kittyChunked) == 0 {
			decoded, ok = t.predecodeEncoded(&cmd, payloadBytes)
		}
		if !ok {
			decoded, ok = decodeBase64(payloadBytes)
		}
		if !ok {
			return kittyResponse{response: encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, "EINVAL: base64 decode failed", cmd.quiet, true)}, true
		}
		cmd.payload = decoded
	}

	// i= and I= are mutually exclusive per spec (reply EINVAL if both set).
	if cmd.imageID > 0 && cmd.imageNumber > 0 {
		return kittyResponse{response: encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, "EINVAL: image ID and number are mutually exclusive", cmd.quiet, true)}, true
	}
	// a=q requires an image id per spec.
	if cmd.action == kittyQuery && cmd.imageID == 0 {
		return kittyResponse{response: encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, "EINVAL: image ID required", cmd.quiet, true)}, true
	}
	// Chunked m=1/m=0 stitch via the accumulator; true = handled, a non-empty response is the reply the chunk sends (the ghostty 1.1 ENOMEM crossings).
	if handled, reply := t.kittyAccumulateChunk(&cmd); handled {
		return kittyResponse{response: reply}, true
	}

	switch cmd.action {
	case kittyTransmit:
		gd, failMsg := t.takeKittyPredecode(&cmd)
		if failMsg != "" {
			rsp := ""
			if !cmd.implicitID {
				rsp = encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, failMsg, cmd.quiet, true)
			}
			return kittyResponse{response: rsp}, true
		}
		// id from image_id (0 = fresh); KittyImageKey keeps ids off atlas keys.
		id := cmd.imageID
		if id == 0 {
			id = nextKittyImageID()
			cmd.implicitID = true
		}
		gd.ID = graphics.NewGraphicID(graphics.KittyImageKey(id))
		var rsp string
		if !cmd.implicitID {
			rsp = encodeKittyResponse(id, cmd.imageNumber, cmd.placementID, "OK", cmd.quiet, false)
		}
		// a=t stores without placing; upload fires at the first a=p placement.
		return kittyResponse{
			graphicData: gd,
			response:    rsp,
			storeOnly:   true,
			imageID:     id,
			imageNumber: cmd.imageNumber,
			anonymous:   cmd.anonymous,
		}, true
	case kittyTransmitAndDisplay:
		gd, failMsg := t.takeKittyPredecode(&cmd)
		if failMsg != "" {
			rsp := ""
			if !cmd.implicitID {
				rsp = encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, failMsg, cmd.quiet, true)
			}
			return kittyResponse{response: rsp}, true
		}
		id := cmd.imageID
		if id == 0 {
			id = nextKittyImageID()
			cmd.implicitID = true
		}
		gd.ID = graphics.NewGraphicID(graphics.KittyImageKey(id))
		var rsp string
		if !cmd.implicitID {
			rsp = encodeKittyResponse(id, cmd.imageNumber, cmd.placementID, "OK", cmd.quiet, false)
		}
		// a=T,U=1: transmit + virtual placement; gates upload to it.
		if cmd.virtualPlace {
			return kittyResponse{
				graphicData:  gd,
				response:     rsp,
				storeOnly:    true,
				virtualPlace: true,
				imageID:      id,
				imageNumber:  cmd.imageNumber,
				anonymous:    cmd.anonymous,
				placement:    kittyPlacementFromCmd(&cmd, id),
			}, true
		}
		// a=T direct: transmit + place inline at cursor (kitten icat legacy).
		return kittyResponse{
			graphicData: gd,
			response:    rsp,
			display:     true,
			cursorMove:  kittyCursorMoveImage(cmd.cursorMove),
			imageID:     id,
			zIndex:      cmd.zIndex,
			columns:     cmd.columns,
			rows:        cmd.rows,
			cellXOffset: cmd.cellXOffset,
			cellYOffset: cmd.cellYOffset,
			anonymous:   cmd.anonymous,
		}, true
	case kittyPut:
		// a=p: place stored or fresh pixels; placeKitty does the store/place.
		var gd *graphics.GraphicData
		id := cmd.imageID
		if len(cmd.payload) > 0 {
			built, failMsg := t.takeKittyPredecode(&cmd)
			if failMsg != "" {
				rsp := ""
				if !cmd.implicitID {
					rsp = encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, failMsg, cmd.quiet, true)
				}
				return kittyResponse{response: rsp}, true
			}
			if id == 0 {
				id = nextKittyImageID()
				cmd.implicitID = true
			}
			built.ID = graphics.NewGraphicID(graphics.KittyImageKey(id))
			gd = built
		} else if id == 0 {
			// No payload + no image_id: kitty returns EINVAL.
			return kittyResponse{response: encodeKittyResponse(0, cmd.imageNumber, cmd.placementID, "EINVAL: image ID required for placement", cmd.quiet, true)}, true
		}
		var rsp string
		if !cmd.implicitID {
			rsp = encodeKittyResponse(id, cmd.imageNumber, cmd.placementID, "OK", cmd.quiet, false)
		}
		return kittyResponse{
			graphicData:  gd,
			response:     rsp,
			put:          true,
			virtualPlace: cmd.virtualPlace,
			cursorMove:   kittyCursorMoveImage(cmd.cursorMove),
			imageID:      id,
			imageNumber:  cmd.imageNumber,
			zIndex:       cmd.zIndex,
			columns:      cmd.columns,
			rows:         cmd.rows,
			cellXOffset:  cmd.cellXOffset,
			cellYOffset:  cmd.cellYOffset,
			anonymous:    cmd.anonymous,
			placement:    kittyPlacementFromCmd(&cmd, id),
		}, true
	case kittyQuery:
		// a=q runs the real decode without storing; clients keep fallback.
		if _, failMsg := t.takeKittyPredecode(&cmd); failMsg != "" {
			return kittyResponse{response: encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, failMsg, cmd.quiet, true)}, true
		}
		return kittyResponse{response: encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, "OK", cmd.quiet, false)}, true
	case kittyDelete:
		// d-less a=d demotes to spec default; missing delete still replies OK.
		policy := cmd.deletePolicy
		if policy == kittyDelDefault {
			switch {
			case cmd.imageID > 0:
				policy = kittyDelByID
			case cmd.imageNumber > 0:
				policy = kittyDelByNumber
			}
		}
		return kittyResponse{
			delete:       true,
			imageID:      cmd.imageID,
			imageNumber:  cmd.imageNumber,
			placementID:  cmd.placementID,
			deletePolicy: policy,
			deleteFreed:  cmd.deleteFreed,
			response:     encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, "OK", cmd.quiet, false),
		}, true
	case kittyFrame:
		// a=f resolves against the image store on the same locked parse path.
		return t.applyKittyFrame(&cmd)
	case kittyAnimate:
		return t.applyKittyAnimate(&cmd)
	case kittyCompose:
		return t.applyKittyCompose(&cmd)
	}
	return kittyResponse{}, false
}

// kittyPlacementFromCmd: virtual-place metadata; zero = whole image.
func kittyPlacementFromCmd(cmd *kittyCommand, imageID uint32) kittyVirtualPlacement {
	return kittyVirtualPlacement{
		imageID:      imageID,
		placementID:  cmd.placementID,
		columns:      cmd.columns,
		rows:         cmd.rows,
		sourceX:      cmd.sourceX,
		sourceY:      cmd.sourceY,
		sourceWidth:  cmd.sourceWidth,
		sourceHeight: cmd.sourceHeight,
		cellXOffset:  cmd.cellXOffset,
		cellYOffset:  cmd.cellYOffset,
		zIndex:       cmd.zIndex,
	}
}

// kittyAnimationAction reports the animation-context fork of shared keys.
func kittyAnimationAction(a kittyAction) bool {
	return a == kittyFrame || a == kittyAnimate || a == kittyCompose
}

// parseKittyControlData: key=val split, shared keys fork in pass 2.
func parseKittyControlData(cmd *kittyCommand, control []byte) {
	// First pass: action (determines the context for some keys).
	for pair := range bytes.SplitSeq(control, []byte{','}) {
		if before, after, ok := bytes.Cut(pair, []byte{'='}); ok {
			if string(before) == "a" {
				cmd.action = parseKittyAction(after)
				break
			}
		}
	}
	anim := kittyAnimationAction(cmd.action)
	// Second pass: the rest; chunkOnly flags a bare m=-only continuation.
	cmd.chunkOnly = true
	for pair := range bytes.SplitSeq(control, []byte{','}) {
		before, after, ok := bytes.Cut(pair, []byte{'='})
		if !ok {
			continue
		}
		if string(before) != "m" {
			cmd.chunkOnly = false
		}
		switch string(before) {
		case "a": // parsed in pass 1.
		case "q":
			q := parseU32Bounded(after)
			if q > 2 {
				q = 2
			}
			cmd.quiet = uint8(q)
		case "f":
			cmd.format = parseKittyFormat(after)
		case "t":
			cmd.medium = parseKittyMedium(after)
		case "s":
			// parsed u32-bounded first: s=259 must not truncate to s=3.
			if cmd.action == kittyAnimate {
				if v := parseU32Bounded(after); v <= 255 {
					cmd.animAction = uint8(v)
				}
			} else {
				cmd.width = parseU32Bounded(after)
			}
		case "v":
			// a=a's v= is the loop count; everywhere else the height.
			if cmd.action == kittyAnimate {
				cmd.animLoops = parseU32Bounded(after)
			} else {
				cmd.height = parseU32Bounded(after)
			}
		case "S":
			cmd.size = parseU32Bounded(after)
		case "O":
			cmd.offset = parseU32Bounded(after)
		case "i":
			cmd.imageID = parseU32Bounded(after)
		case "I":
			cmd.imageNumber = parseU32Bounded(after)
		case "d":
			cmd.deletePolicy, cmd.deleteFreed = parseKittyDeletePolicy(string(after))
		case "p":
			cmd.placementID = parseU32Bounded(after)
		case "o":
			cmd.compression = parseKittyCompression(after)
		case "m":
			cmd.more = string(after) == "1"
		case "x":
			cmd.sourceX = parseU32Bounded(after)
		case "y":
			cmd.sourceY = parseU32Bounded(after)
		case "w":
			cmd.sourceWidth = parseU32Bounded(after)
		case "h":
			cmd.sourceHeight = parseU32Bounded(after)
		case "X":
			// a=f's X= is the compose mode (1 = overwrite), NOT a cell offset.
			if cmd.action == kittyFrame {
				if string(after) == "1" {
					cmd.compMode = 1
				}
			} else {
				cmd.cellXOffset = parseU32Bounded(after)
			}
		case "Y":
			// a=f's Y= is the packed canvas fill (0xRRGGBBAA), NOT a cell offset.
			if cmd.action == kittyFrame {
				cmd.compBG = parseU32Bounded(after)
			} else {
				cmd.cellYOffset = parseU32Bounded(after)
			}
		case "c":
			// Anim: f base frame / c dest frame / a current frame; transmit: c.
			if anim {
				cmd.frameNumber = parseU32Bounded(after)
			} else {
				cmd.columns = parseU32Bounded(after)
			}
		case "r":
			// Anim: f edit frame (0=append) / c source / a gap-set; transmit: r.
			if anim {
				cmd.editFrame = parseU32Bounded(after)
			} else {
				cmd.rows = parseU32Bounded(after)
			}
		case "C":
			// a=c's C= is the compose mode (0 = blend, else overwrite).
			if cmd.action == kittyCompose {
				if parseU32Bounded(after) != 0 {
					cmd.compMode = 1
				}
			} else {
				cmd.cursorMove = 0
				if parseU32Bounded(after) == 1 {
					cmd.cursorMove = 1
				}
			}
		case "U":
			cmd.virtualPlace = string(after) == "1"
		case "z":
			// a=f/a=a read the gap as strict i32; overflow = EINVAL, not wrap.
			if cmd.action == kittyFrame || cmd.action == kittyAnimate {
				if v, ok := parseI32Strict(after); ok {
					cmd.frameGapMS = v
				} else {
					cmd.parseError = "EINVAL: invalid data"
				}
			} else {
				cmd.zIndex = parseI32(after)
			}
		}
	}
}

// kittyMaxGraphicBytes (400MB) payload ceiling; var lets tests shrink.
var kittyMaxGraphicBytes = 400 * 1024 * 1024

// kittyStorageLimit caps one image's stored bytes before decoding; var lets tests shrink it.
var kittyStorageLimit = kittyStoreCapBytes

// kittyOOM is the kitty reply for a storage-limit refusal.
const kittyOOM = "ENOMEM: out of memory"

// kittyDecodeLimit is the tighter of the per-image byte cap and the storage limit.

func encodeKittyResponse(imageID, imageNumber, placementID uint32, message string, quiet uint8, isError bool) string {
	return encodeKittyResponseFrame(imageID, imageNumber, placementID, 0, message, quiet, isError)
}

// encodeKittyResponseFrame adds r=<frame>; frame 0 omits r=.
func encodeKittyResponseFrame(imageID, imageNumber, placementID, frame uint32, message string, quiet uint8, isError bool) string {
	switch quiet {
	case 0:
	case 1:
		if !isError {
			return ""
		}
	default: // 2 ⇒ silent (and any unrecognised ⇒ silent).
		return ""
	}
	if imageID == 0 && imageNumber == 0 {
		return ""
	}
	buf := make([]byte, 0, 64+len(message))
	buf = append(buf, "\x1b_G"...)
	comma := false
	for _, k := range [4]struct {
		id  byte
		val uint32
	}{
		{'i', imageID},
		{'I', imageNumber},
		{'p', placementID},
		{'r', frame},
	} {
		if k.val == 0 {
			continue
		}
		if comma {
			buf = append(buf, ',')
		}
		comma = true
		buf = append(buf, k.id, '=')
		buf = strconv.AppendUint(buf, uint64(k.val), 10)
	}
	buf = append(buf, ';')
	buf = append(buf, message...)
	buf = append(buf, "\x1b\\"...)
	return string(buf)
}

// trimTrailingESC peels a leftover closing 0x1b (ST) from each half.
func trimTrailingESC(b []byte) []byte {
	if len(b) > 0 && b[len(b)-1] == 0x1b {
		return b[:len(b)-1]
	}
	return b
}

// parseU32Bounded parses a u32-terminated decimal; 0 on failure.
func parseU32Bounded(s []byte) uint32 {
	var n uint32
	for i := range s {
		c := s[i]
		if c < '0' || c > '9' {
			break
		}
		d := uint32(c - '0')
		if n > (^uint32(0)-d)/10 {
			return ^uint32(0)
		}
		n = n*10 + d
	}
	return n
}

// parseI32Strict rejects out-of-i32-range values instead of wrapping them.
func parseI32Strict(s []byte) (int32, bool) {
	neg := false
	i := 0
	if i < len(s) && (s[i] == '+') {
		i++
	} else if i < len(s) && s[i] == '-' {
		neg = true
		i++
	}
	var n int64
	for ; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			break
		}
		if n > (math.MaxInt32)/10 {
			return 0, false
		}
		n = n*10 + int64(c-'0')
		if n > 1<<31 {
			return 0, false
		}
	}
	if neg {
		n = -n
	}
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, false
	}
	return int32(n), true
}

// parseI32 parses a sign-prefixed decimal; 0 on failure.
func parseI32(s []byte) int32 {
	neg := false
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		neg = s[i] == '-'
		i++
	}
	v := int32(parseU32Bounded(s[i:]))
	if neg {
		return -v
	}
	return v
}

// nextKittyImageID: auto image ids from 0x80000000, off client-id range.
var kittyAutoImageIDCounter uint32 = 0x80000000
var kittyImageIDMu sync.Mutex

func nextKittyImageID() uint32 {
	kittyImageIDMu.Lock()
	defer kittyImageIDMu.Unlock()
	id := kittyAutoImageIDCounter
	// Saturating add into the high half (wraps to 0x80000000 at the cap).
	kittyAutoImageIDCounter = kittyImageIDSaturatingAdd(kittyAutoImageIDCounter)
	return id
}

// kittyImageIDSaturatingAdd: u32 checked_add with saturate-at-base.
func kittyImageIDSaturatingAdd(base uint32) uint32 {
	if base == ^uint32(0) {
		return 0x80000000
	}
	return base + 1
}
