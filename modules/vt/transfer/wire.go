package transfer

import (
	"encoding/base64"
	"strconv"
	"strings"
	"unicode/utf8"
)

type act uint8

const (
	actSend act = iota
	actFile
	actData
	actEndData
	actReceive
	actCancel
	actStatus
	actFinish
)

func (a act) name() string {
	switch a {
	case actSend:
		return "send"
	case actFile:
		return "file"
	case actData:
		return "data"
	case actEndData:
		return "end_data"
	case actReceive:
		return "receive"
	case actCancel:
		return "cancel"
	case actStatus:
		return "status"
	case actFinish:
		return "finish"
	}
	return ""
}

func parseAct(name string) (act, bool) {
	switch name {
	case "send":
		return actSend, true
	case "file":
		return actFile, true
	case "data":
		return actData, true
	case "end_data":
		return actEndData, true
	case "receive":
		return actReceive, true
	case "cancel":
		return actCancel, true
	case "status":
		return actStatus, true
	case "finish":
		return actFinish, true
	}
	return 0, false
}

type compression uint8

const (
	compressionNone compression = iota
	compressionZlib
)

func (c compression) name() string {
	if c == compressionZlib {
		return "zlib"
	}
	return "none"
}

func parseCompression(name string) (compression, bool) {
	switch name {
	case "none":
		return compressionNone, true
	case "zlib":
		return compressionZlib, true
	}
	return 0, false
}

type fileKind uint8

const (
	fileRegular fileKind = iota
	fileDirectory
	fileSymlink
	fileLink
)

func (f fileKind) name() string {
	switch f {
	case fileRegular:
		return "regular"
	case fileDirectory:
		return "directory"
	case fileSymlink:
		return "symlink"
	case fileLink:
		return "link"
	}
	return ""
}

func parseFileKind(name string) (fileKind, bool) {
	switch name {
	case "regular":
		return fileRegular, true
	case "directory":
		return fileDirectory, true
	case "symlink":
		return fileSymlink, true
	case "link":
		return fileLink, true
	}
	return 0, false
}

type transmission uint8

const (
	transmissionSimple transmission = iota
	transmissionRsync
)

func (tr transmission) name() string {
	if tr == transmissionRsync {
		return "rsync"
	}
	return "simple"
}

func parseTransmission(name string) (transmission, bool) {
	switch name {
	case "simple":
		return transmissionSimple, true
	case "rsync":
		return transmissionRsync, true
	}
	return 0, false
}

// ftc is one parsed OSC 5113 command; defaults match the protocol's omitted fields.
type ftc struct {
	action      act
	compression compression
	ftype       fileKind
	ttype       transmission
	id          string
	fileID      string
	bypass      string
	quiet       int64
	mtime       int64
	permissions int64
	size        int64
	name        string
	status      string
	parent      string
	data        []byte
}

func newFtc(action act, id string) ftc {
	return ftc{action: action, id: id, mtime: -1, permissions: -1, size: -1}
}

func statusFtc(id, fileID, status, name string, size int64, ttype transmission) ftc {
	f := newFtc(actStatus, id)
	f.fileID = fileID
	f.status = status
	f.name = name
	f.size = size
	f.ttype = ttype
	return f
}

func (f *ftc) serialize() []byte {
	out := make([]byte, 0, 64)
	out = append(out, oscPrefix...)
	field := func(key string, value []byte) {
		out = append(out, ';')
		out = append(out, key...)
		out = append(out, '=')
		out = append(out, value...)
	}
	field("ac", []byte(f.action.name()))
	if f.compression != compressionNone {
		field("zip", []byte(f.compression.name()))
	}
	if f.ftype != fileRegular {
		field("ft", []byte(f.ftype.name()))
	}
	if f.ttype != transmissionSimple {
		field("tt", []byte(f.ttype.name()))
	}
	if f.id != "" {
		field("id", []byte(sanitized(f.id)))
	}
	if f.fileID != "" {
		field("fid", []byte(sanitized(f.fileID)))
	}
	if f.bypass != "" {
		field("pw", []byte(base64.StdEncoding.EncodeToString([]byte(f.bypass))))
	}
	if f.quiet != 0 {
		field("q", []byte(strconv.FormatInt(f.quiet, 10)))
	}
	if f.mtime != -1 {
		field("mod", []byte(strconv.FormatInt(f.mtime, 10)))
	}
	if f.permissions != -1 {
		field("prm", []byte(strconv.FormatInt(f.permissions, 10)))
	}
	if f.size != -1 {
		field("sz", []byte(strconv.FormatInt(f.size, 10)))
	}
	if f.name != "" {
		field("n", []byte(base64.StdEncoding.EncodeToString([]byte(f.name))))
	}
	if f.status != "" {
		field("st", []byte(base64.StdEncoding.EncodeToString([]byte(f.status))))
	}
	if f.parent != "" {
		field("pr", []byte(sanitized(f.parent)))
	}
	if len(f.data) != 0 {
		field("d", []byte(base64.StdEncoding.EncodeToString(f.data)))
	}
	out = append(out, oscSuffix...)
	return out
}

func parseFtc(payload []byte) (*ftc, bool) {
	if !utf8.Valid(payload) {
		return nil, false
	}
	var action *act
	f := newFtc(actSend, "")
	for item := range strings.SplitSeq(string(payload), ";") {
		key, value, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		switch key {
		case "ac":
			if parsed, ok := parseAct(value); ok {
				action = &parsed
			} else {
				action = nil
			}
		case "zip":
			parsed, ok := parseCompression(value)
			if !ok {
				return nil, false
			}
			f.compression = parsed
		case "ft":
			parsed, ok := parseFileKind(value)
			if !ok {
				return nil, false
			}
			f.ftype = parsed
		case "tt":
			parsed, ok := parseTransmission(value)
			if !ok {
				return nil, false
			}
			f.ttype = parsed
		case "id":
			f.id = sanitized(value)
		case "fid":
			f.fileID = sanitized(value)
		case "pw":
			text, ok := textField(value)
			if !ok {
				return nil, false
			}
			f.bypass = text
		case "q":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, false
			}
			f.quiet = n
		case "mod":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, false
			}
			f.mtime = n
		case "prm":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, false
			}
			f.permissions = n
		case "sz":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, false
			}
			f.size = n
		case "n":
			text, ok := textField(value)
			if !ok {
				return nil, false
			}
			f.name = text
		case "st":
			text, ok := textField(value)
			if !ok {
				return nil, false
			}
			f.status = text
		case "pr":
			f.parent = sanitized(value)
		case "d":
			data, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				return nil, false
			}
			f.data = data
		}
	}
	if action == nil {
		return nil, false
	}
	f.action = *action
	return &f, true
}

func sanitized(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(safeChars, c) >= 0 {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func textField(value string) (string, bool) {
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil || !utf8.Valid(decoded) {
		return "", false
	}
	return string(decoded), true
}
