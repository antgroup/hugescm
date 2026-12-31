// dnd72.go is the kitty drag & drop protocol (OSC 72) command/encoding layer, a Go port of ghostty's kitty/dnd_command.zig + dnd_response.zig.

package crosswords

import (
	"encoding/base64"
	"strconv"
	"strings"
)

// DND72Errno names ride the wire verbatim (kitty's get_errno_name vocabulary).
type DND72Errno string

const (
	DND72OK       DND72Errno = "OK"
	DND72EPERM    DND72Errno = "EPERM"
	DND72ENOENT   DND72Errno = "ENOENT"
	DND72EIO      DND72Errno = "EIO"
	DND72EINVAL   DND72Errno = "EINVAL"
	DND72EMFILE   DND72Errno = "EMFILE"
	DND72ENOMEM   DND72Errno = "ENOMEM"
	DND72EFBIG    DND72Errno = "EFBIG"
	DND72EISDIR   DND72Errno = "EISDIR"
	DND72ENOSPC   DND72Errno = "ENOSPC"
	DND72EUNKNOWN DND72Errno = "EUNKNOWN"
)

// DND72EventType is the `t` metadata key: one OSC 72 code carries both the client→terminal and terminal→client directions.
type DND72EventType byte

const (
	DND72Register   DND72EventType = 'a'
	DND72Unregister DND72EventType = 'A'
	DND72Status     DND72EventType = 'm'
	DND72Drop       DND72EventType = 'M'
	DND72Request    DND72EventType = 'r'
	DND72RequestErr DND72EventType = 'R'
	DND72Offer      DND72EventType = 'o'
	DND72Present    DND72EventType = 'p'
	DND72StartDrag  DND72EventType = 'P'
	DND72DragEvent  DND72EventType = 'e'
	DND72DragError  DND72EventType = 'E'
	DND72RemoteData DND72EventType = 'k'
	DND72Query      DND72EventType = 'q'
)

// DND72Metadata is the decoded OSC 72 metadata field set.
type DND72Metadata struct {
	Type     *DND72EventType // nil when absent: such commands parse but are ignored
	More     bool
	ClientID uint32
	Op       uint32
	CellX    int32
	CellY    int32
	PixelX   int32
	PixelY   int32
}

// ParseDND72Metadata decodes the part before the first `;`; any malformed key/value or unknown key rejects the whole command (kitty semantics).
func ParseDND72Metadata(raw string) (DND72Metadata, bool) {
	var out DND72Metadata
	pos := 0
	for pos < len(raw) {
		key := raw[pos]
		pos++
		switch key {
		case 't', 'm', 'i', 'o', 'x', 'y', 'X', 'Y':
		default:
			return DND72Metadata{}, false
		}
		if pos >= len(raw) || raw[pos] != '=' {
			return DND72Metadata{}, false
		}
		pos++
		if pos >= len(raw) {
			return DND72Metadata{}, false
		}
		switch key {
		case 't':
			out.Type = new(DND72EventType)
			*out.Type = DND72EventType(raw[pos])
			switch *out.Type {
			case DND72Register, DND72Unregister, DND72Status, DND72Drop, DND72Request,
				DND72RequestErr, DND72Offer, DND72Present, DND72StartDrag,
				DND72DragEvent, DND72DragError, DND72RemoteData, DND72Query:
			default:
				return DND72Metadata{}, false
			}
			pos++
		case 'm':
			v, ok := dnd72ParseUnsigned(raw, &pos)
			if !ok {
				return DND72Metadata{}, false
			}
			out.More = v != 0
		case 'i':
			v, ok := dnd72ParseUnsigned(raw, &pos)
			if !ok {
				return DND72Metadata{}, false
			}
			out.ClientID = v
		case 'o':
			v, ok := dnd72ParseUnsigned(raw, &pos)
			if !ok {
				return DND72Metadata{}, false
			}
			out.Op = v
		case 'x', 'y', 'X', 'Y':
			neg := raw[pos] == '-'
			if neg {
				pos++
			}
			v, ok := dnd72ParseUnsigned(raw, &pos)
			if !ok {
				return DND72Metadata{}, false
			}
			// kitty casts the u32 magnitude down; overflow wraps, never errors
			mag := int32(v)
			if neg {
				mag = -mag
			}
			switch key {
			case 'x':
				out.CellX = mag
			case 'y':
				out.CellY = mag
			case 'X':
				out.PixelX = mag
			case 'Y':
				out.PixelY = mag
			}
		}
		if pos >= len(raw) {
			break
		}
		// the field separator is consumed by the loop head (ghostty's post-increment)
		if raw[pos] != ':' {
			return DND72Metadata{}, false
		}
		pos++
	}
	return out, true
}

// dnd72ParseUnsigned: at most 10 digits, capped at max u32.
func dnd72ParseUnsigned(raw string, pos *int) (uint32, bool) {
	start := *pos
	var acc uint64
	i := start
	for i < len(raw) && i < start+10 {
		d := raw[i] - '0'
		if d > 9 {
			break
		}
		acc = acc*10 + uint64(d)
		i++
	}
	if i == start || acc > 0xFFFF_FFFF {
		return 0, false
	}
	*pos = i
	return uint32(acc), true
}

// DND72RequestForm classifies a decoded `t=r` request (keys disambiguate, mirroring kitty's drop queue).
type DND72RequestForm struct {
	// exactly one arm reads non-zero (conclude: y=0,Y=0; mime: x!=0; uri: y!=0; dir: Y!=0)
	ConcludeFromOp uint32
	Mime           int32
	URIMime        int32
	URICell        int32
	DirHandle      int32
	DirEntry       int32
}

// DND72ClassifyRequest mirrors ghostty's Request.init key disambiguation.
func DND72ClassifyRequest(m DND72Metadata) DND72RequestForm {
	if m.PixelY != 0 {
		return DND72RequestForm{DirHandle: m.PixelY, DirEntry: m.CellX}
	}
	if m.CellY != 0 {
		return DND72RequestForm{URIMime: m.CellX, URICell: m.CellY}
	}
	if m.CellX != 0 {
		return DND72RequestForm{Mime: m.CellX}
	}
	return DND72RequestForm{ConcludeFromOp: m.Op}
}

// DND72Chunking is the reassembly state for chunked commands: while active, continuation frames reuse the first chunk's metadata and take only `more`.
type DND72Chunking struct {
	active bool
	meta   DND72Metadata
}

// Apply returns the effective metadata for one received frame.
func (c *DND72Chunking) Apply(m DND72Metadata) DND72Metadata {
	if c.active {
		copied := c.meta
		copied.More = m.More
		c.active = m.More
		return copied
	}
	if m.More {
		c.active = true
		c.meta = m
	}
	return m
}

// Chunk caps: 3072 raw bytes per encoded chunk expands to exactly the spec's 4096 encoded-byte cap (kitty dnd.c:267); plain chunks cap at 4096 raw.
const (
	dnd72MaxChunkEncoded = 3072
	dnd72MaxChunkPlain   = 4096
)

// DND72EncodeMessage writes one bare OSC (empty data) or one OSC per chunk repeating the header; the final chunk carries m=0, earlier m=1; the terminator matches the request.
func DND72EncodeMessage(sb *strings.Builder, header string, clientID uint32, data string, encoded bool, bel bool) {
	term := "\x1b\\"
	if bel {
		term = "\a"
	}
	id := ""
	if clientID != 0 {
		id = ":i=" + strconv.FormatUint(uint64(clientID), 10)
	}
	if data == "" {
		sb.WriteString("\x1b]72;")
		sb.WriteString(header)
		sb.WriteString(id)
		sb.WriteString(term)
		return
	}
	limit := dnd72MaxChunkPlain
	if encoded {
		limit = dnd72MaxChunkEncoded
	}
	for offset := 0; offset < len(data); {
		chunkLen := min(len(data)-offset, limit)
		chunk := data[offset : offset+chunkLen]
		offset += chunkLen
		more := '0'
		if offset < len(data) {
			more = '1'
		}
		sb.WriteString("\x1b]72;")
		sb.WriteString(header)
		sb.WriteString(id)
		sb.WriteString(":m=")
		sb.WriteString(string(more))
		sb.WriteString(";")
		if encoded {
			sb.WriteString(base64.StdEncoding.EncodeToString([]byte(chunk)))
		} else {
			sb.WriteString(chunk)
		}
		sb.WriteString(term)
	}
}

// DND72EncodeError writes a t=R (drop) or t=E (drag) error response: keys is the already-rendered `x`/`y`/`Y` echo tail, the payload is "NAME[:description]" sent plain.
func DND72EncodeError(sb *strings.Builder, drop bool, keys string, clientID uint32, errno DND72Errno, desc string, bel bool) {
	kind := byte('E')
	if drop {
		kind = 'R'
	}
	header := "t=" + string(kind) + keys
	payload := string(errno)
	if desc != "" {
		payload += ":" + desc
	}
	DND72EncodeMessage(sb, header, clientID, payload, false, bel)
}
