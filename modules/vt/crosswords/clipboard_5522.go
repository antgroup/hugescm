package crosswords

// OSC 5522 kitty clipboard: key=value metadata records, RFC 4648 base64.

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf8"
)

// pw cap maps overflow to "no password": it can never match a stored grant.
const (
	kittyClipMaxIdLen   = 512
	kittyClipMaxPwLen   = 128
	kittyClipMaxMimeLen = 256
	kittyClipMaxNameLen = 256

	// Response chunking (clipboard_response.zig).
	kittyClipReadChunkSize = 4096
	kittyClipMaxReadMimes  = 4

	// kittyClipTargetsMime requests the available types listing ('.').
	kittyClipTargetsMime = "."
)

// KittyClipOperation is the metadata `type` value (protocol.Operation).
type KittyClipOperation string

const (
	KittyClipRead   KittyClipOperation = "read"
	KittyClipWalias KittyClipOperation = "walias"
	KittyClipWdata  KittyClipOperation = "wdata"
	KittyClipWrite  KittyClipOperation = "write"
)

func kittyClipOperation(raw string) (KittyClipOperation, bool) {
	switch KittyClipOperation(raw) {
	case KittyClipRead, KittyClipWalias, KittyClipWdata, KittyClipWrite:
		return KittyClipOperation(raw), true
	}
	return "", false
}

// KittyClipStatus values as they appear on the wire (protocol.Status).
type KittyClipStatus string

const (
	KittyClipStatusOK     KittyClipStatus = "OK"
	KittyClipStatusDATA   KittyClipStatus = "DATA"
	KittyClipStatusDONE   KittyClipStatus = "DONE"
	KittyClipStatusEBUSY  KittyClipStatus = "EBUSY"
	KittyClipStatusEFBIG  KittyClipStatus = "EFBIG"
	KittyClipStatusEINVAL KittyClipStatus = "EINVAL"
	KittyClipStatusEIO    KittyClipStatus = "EIO"
	KittyClipStatusENOSYS KittyClipStatus = "ENOSYS"
	KittyClipStatusEPERM  KittyClipStatus = "EPERM"
)

// KittyClipLocation targets the selection ('loc=primary') or the clipboard.
type KittyClipLocation int

const (
	KittyClipStandard KittyClipLocation = iota
	KittyClipPrimary
)

// KittyClipContent is one MIME representation of clipboard data.
type KittyClipContent struct {
	Mime string
	Data []byte
}

// kittyClipMetadata: decoded packet metadata, owned accumulator copies.
type kittyClipMetadata struct {
	op   KittyClipOperation
	loc  KittyClipLocation
	id   string
	mime string
	pw   string
	name string
}

// kittyClipMetaParse: dropped (answer nothing) vs invalid-value failures.
type kittyClipMetaParse int

const (
	kittyClipMetaOK kittyClipMetaParse = iota
	kittyClipMetaDropped
	kittyClipMetaInvalid
)

// parseKittyClipMetadata parses and validates one metadata section.
func parseKittyClipMetadata(raw []byte) (*kittyClipMetadata, kittyClipMetaParse) {
	fields, ok := parseKittyClipRawMeta(raw)
	if !ok {
		return nil, kittyClipMetaDropped
	}
	op, ok := kittyClipOperation(fields.op)
	if !ok {
		return nil, kittyClipMetaDropped
	}
	meta := &kittyClipMetadata{op: op}
	if fields.loc == "primary" {
		meta.loc = KittyClipPrimary
	}
	meta.id = sanitizeKittyClipId(fields.id)
	mime, status := decodeKittyClipValue(fields.mime, kittyClipMaxMimeLen)
	if status != kittyClipValueOK {
		return nil, kittyClipMetaInvalid
	}
	meta.mime = mime
	pw, status := decodeKittyClipValue(fields.pw, kittyClipMaxPwLen)
	if status == kittyClipValueOverflow {
		// Over-long password = no password; every other failure is invalid.
		pw, status = "", kittyClipValueOK
	}
	if status != kittyClipValueOK {
		return nil, kittyClipMetaInvalid
	}
	meta.pw = pw
	name, status := decodeKittyClipValue(fields.name, kittyClipMaxNameLen)
	if status != kittyClipValueOK {
		return nil, kittyClipMetaInvalid
	}
	meta.name = name
	return meta, kittyClipMetaOK
}

// kittyClipRawOperation reads op undecoded to classify invalid packets.
func kittyClipRawOperation(raw []byte) (KittyClipOperation, bool) {
	fields, ok := parseKittyClipRawMeta(raw)
	if !ok {
		return "", false
	}
	return kittyClipOperation(fields.op)
}

// kittyClipRawMeta: undecoded; last duplicate wins, '='-less record drops.
type kittyClipRawMeta struct {
	op   string
	loc  string
	id   string
	mime string
	pw   string
	name string
}

func parseKittyClipRawMeta(raw []byte) (kittyClipRawMeta, bool) {
	var f kittyClipRawMeta
	var opSet bool
	end := false
	rest := raw
	for !end {
		var record []byte
		if i := bytes.IndexByte(rest, ':'); i >= 0 {
			record, rest = rest[:i], rest[i+1:]
		} else {
			record, rest = rest, nil
			end = true
		}
		eq := bytes.IndexByte(record, '=')
		if eq < 0 {
			return kittyClipRawMeta{}, false
		}
		key, value := record[:eq], record[eq+1:]
		switch string(key) {
		case "type":
			f.op, opSet = string(value), true
		case "loc":
			f.loc = string(value)
		case "id":
			f.id = string(value)
		case "mime":
			f.mime = string(value)
		case "pw":
			f.pw = string(value)
		case "name":
			f.name = string(value)
		}
	}
	if !opSet {
		return kittyClipRawMeta{}, false
	}
	return f, true
}

// sanitizeKittyClipId strips non-[a-zA-Z0-9-_+.], truncates; empty stays.
func sanitizeKittyClipId(value string) string {
	out := make([]byte, 0, len(value))
	for i := range len(value) {
		c := value[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '+', c == '.':
		default:
			continue
		}
		if len(out) >= kittyClipMaxIdLen {
			break
		}
		out = append(out, c)
	}
	return string(out)
}

type kittyClipValueStatus int

const (
	kittyClipValueOK kittyClipValueStatus = iota
	kittyClipValueOverflow
	kittyClipValueInvalid
)

// decodeKittyClipValue: strict base64, UTF-8, cap; own over-cap status.
func decodeKittyClipValue(value string, maxLen int) (string, kittyClipValueStatus) {
	// 4*ceil(maxLen/3) raw bytes is the largest decoding within the cap.
	if len(value) > 4*((maxLen+2)/3) {
		return "", kittyClipValueOverflow
	}
	decoded, ok := kittyClipB64Decode([]byte(value))
	if !ok {
		return "", kittyClipValueInvalid
	}
	if !utf8.Valid(decoded) {
		return "", kittyClipValueInvalid
	}
	if len(decoded) > maxLen {
		return "", kittyClipValueOverflow
	}
	return string(decoded), kittyClipValueOK
}

// kittyClipB64Decode: strict base64, alphabet-only + Go padding checks.
func kittyClipB64Decode(value []byte) ([]byte, bool) {
	for _, c := range value {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '+', c == '/', c == '=':
		default:
			return nil, false
		}
	}
	out := make([]byte, base64.StdEncoding.DecodedLen(len(value)))
	n, err := base64.StdEncoding.Decode(out, value)
	if err != nil {
		return nil, false
	}
	return out[:n], true
}

// kittyClipPayload: base64 + UTF-8; failure drops read or aborts walias.
func kittyClipPayload(payload []byte) ([]byte, bool) {
	data, ok := kittyClipB64Decode(payload)
	if !ok {
		return nil, false
	}
	if !utf8.Valid(data) {
		return nil, false
	}
	return data, true
}

// kittyClipMimeList tokenizes the whitespace-separated MIME list.
func kittyClipMimeList(data []byte) []string {
	var mimes []string
	start := -1
	for i, c := range data {
		switch c {
		case ' ', '\t', '\n', '\v', '\f', '\r':
			if start >= 0 {
				mimes = append(mimes, string(data[start:i]))
				start = -1
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		mimes = append(mimes, string(data[start:]))
	}
	return mimes
}

// kittyClipReadPromptExempt: listing-only read never burns paste password.
func kittyClipReadPromptExempt(dataMimes int) bool { return dataMimes == 0 }

// kittyClipResponse: one packet; payload section only if non-empty.
type kittyClipResponse struct {
	op         KittyClipOperation
	status     KittyClipStatus
	primary    bool
	id         string
	mime       string // encoded (b64); empty = field absent
	pw         string // encoded (b64); empty = field absent
	payload    []byte // raw payload; empty = no ';payload' section
	terminator string // "\x1b\\" or "\x07" — each reply ECHOES its request's
}

// KittyClipEncodeResponse: one packet, order type:status:loc:id:mime:pw.
func KittyClipEncodeResponse(dst []byte, r *kittyClipResponse) []byte {
	dst = append(dst, "\x1b]5522;type="...)
	dst = append(dst, r.op...)
	dst = append(dst, ":status="...)
	dst = append(dst, r.status...)
	if r.primary {
		dst = append(dst, ":loc=primary"...)
	}
	if r.id != "" {
		dst = append(dst, ":id="...)
		dst = append(dst, r.id...)
	}
	if r.mime != "" {
		dst = append(dst, ":mime="...)
		dst = appendB64String(dst, r.mime)
	}
	if r.pw != "" {
		dst = append(dst, ":pw="...)
		dst = appendB64String(dst, r.pw)
	}
	if len(r.payload) > 0 {
		dst = append(dst, ';')
		dst = appendB64Bytes(dst, r.payload)
	}
	return append(dst, r.terminator...)
}

// kittyClipReadSuccess: OK/listing/DATA/DONE reply sequence for a read.
type kittyClipReadSuccess struct {
	primary    bool
	id         string
	pw         string // terminal-initiated paste; serow never sets it yet
	list       bool
	available  []string
	contents   []KittyClipContent
	terminator string
}

// KittyClipEncodeReadSuccess ports ReadSuccess.encode.
func KittyClipEncodeReadSuccess(dst []byte, s *kittyClipReadSuccess) []byte {
	// nil dst seeds buffer so growth never re-copies the reply.
	if dst == nil {
		budget := len(s.id)*2 + len(s.pw)*2 + len(s.terminator) + 64
		for _, content := range s.contents {
			for i := 0; i < len(content.Data); i += kittyClipReadChunkSize {
				n := min(len(content.Data)-i, kittyClipReadChunkSize)
				budget += base64.StdEncoding.EncodedLen(n) + 4*len(content.Mime)/3 + 48
			}
		}
		dst = make([]byte, 0, budget)
	}
	dst = KittyClipEncodeResponse(dst, &kittyClipResponse{
		op:         KittyClipRead,
		status:     KittyClipStatusOK,
		primary:    s.primary,
		id:         s.id,
		pw:         s.pw,
		terminator: s.terminator,
	})
	if s.list {
		dst = kittyClipEncodeListing(dst, s)
	}
	for _, content := range s.contents {
		for i := 0; i < len(content.Data); i += kittyClipReadChunkSize {
			n := min(len(content.Data)-i, kittyClipReadChunkSize)
			dst = KittyClipEncodeResponse(dst, &kittyClipResponse{
				op:         KittyClipRead,
				status:     KittyClipStatusDATA,
				id:         s.id,
				mime:       content.Mime,
				pw:         s.pw,
				payload:    content.Data[i : i+n],
				terminator: s.terminator,
			})
		}
	}
	return KittyClipEncodeResponse(dst, &kittyClipResponse{
		op:         KittyClipRead,
		status:     KittyClipStatusDONE,
		id:         s.id,
		pw:         s.pw,
		terminator: s.terminator,
	})
}

// kittyClipEncodeListing: '.' listing packet; types past chunk bound drop.
func kittyClipEncodeListing(dst []byte, s *kittyClipReadSuccess) []byte {
	raw := make([]byte, 0, kittyClipReadChunkSize)
	for i, mime := range s.available {
		sep := 0
		if i > 0 {
			sep = 1
		}
		if len(raw)+sep+len(mime)+1 > kittyClipReadChunkSize {
			break
		}
		if i > 0 {
			raw = append(raw, ' ')
		}
		raw = append(raw, mime...)
	}
	if len(raw) > 0 {
		raw = append(raw, '\n')
	}
	return KittyClipEncodeResponse(dst, &kittyClipResponse{
		op:         KittyClipRead,
		status:     KittyClipStatusDATA,
		id:         s.id,
		mime:       kittyClipTargetsMime,
		pw:         s.pw,
		payload:    raw,
		terminator: s.terminator,
	})
}

// appendB64String/appendB64Bytes encode into dst, no intermediate string.

func appendB64String(dst []byte, s string) []byte {
	return base64.StdEncoding.AppendEncode(dst, []byte(s))
}

func appendB64Bytes(dst []byte, b []byte) []byte {
	return base64.StdEncoding.AppendEncode(dst, b)
}

// kittyClipState: model OSC 5522 state, grants + in-flight write + unread paste events.
type kittyClipState struct {
	grants kittyClipGrants
	write  *kittyClipWriteState
	pastes []kittyClipPaste
}

// kittyClipPaste is one unread paste event held for its one-time password.
type kittyClipPaste struct {
	password string
	target   KittyClipLocation
	data     []KittyClipContent
}

const kittyClipMaxPastes = 4

// PasteEvent stores one paste event and returns the OSC 5522 packets announcing it.
func (t *Crosswords) PasteEvent(target KittyClipLocation, data []KittyClipContent, oneTimePassword string) []byte {
	copied := make([]KittyClipContent, len(data))
	mimes := make([]string, len(data))
	for i, c := range data {
		copied[i] = KittyClipContent{Mime: c.Mime, Data: append([]byte(nil), c.Data...)}
		mimes[i] = c.Mime
	}
	if len(t.kittyClip.pastes) >= kittyClipMaxPastes {
		copy(t.kittyClip.pastes, t.kittyClip.pastes[1:])
		t.kittyClip.pastes[len(t.kittyClip.pastes)-1] = kittyClipPaste{}
		t.kittyClip.pastes = t.kittyClip.pastes[:len(t.kittyClip.pastes)-1]
	}
	t.kittyClip.pastes = append(t.kittyClip.pastes, kittyClipPaste{
		password: oneTimePassword,
		target:   target,
		data:     copied,
	})
	payload := strings.Join(mimes, " ")
	if payload != "" {
		payload += "\n"
	}
	dst := KittyClipEncodeResponse(nil, &kittyClipResponse{
		op:         KittyClipRead,
		status:     KittyClipStatusOK,
		primary:    target == KittyClipPrimary,
		pw:         oneTimePassword,
		terminator: "\x1b\\",
	})
	dst = KittyClipEncodeResponse(dst, &kittyClipResponse{
		op:         KittyClipRead,
		status:     KittyClipStatusDATA,
		mime:       kittyClipTargetsMime,
		pw:         oneTimePassword,
		payload:    []byte(payload),
		terminator: "\x1b\\",
	})
	return KittyClipEncodeResponse(dst, &kittyClipResponse{
		op:         KittyClipRead,
		status:     KittyClipStatusDONE,
		pw:         oneTimePassword,
		terminator: "\x1b\\",
	})
}

// takeKittyClipPaste consumes the unread paste matching pw and target; a listing never takes one.
func (t *Crosswords) takeKittyClipPaste(pw string, target KittyClipLocation, list bool, mimeCount int) *kittyClipPaste {
	if pw == "" || (list && mimeCount == 0) {
		return nil
	}
	for i := range t.kittyClip.pastes {
		if t.kittyClip.pastes[i].password != pw || t.kittyClip.pastes[i].target != target {
			continue
		}
		paste := t.kittyClip.pastes[i]
		copy(t.kittyClip.pastes[i:], t.kittyClip.pastes[i+1:])
		last := len(t.kittyClip.pastes) - 1
		t.kittyClip.pastes[last] = kittyClipPaste{}
		t.kittyClip.pastes = t.kittyClip.pastes[:last]
		return &paste
	}
	return nil
}

// kittyClipDispatch: drops answer nothing, invalid classifies by raw op.
func (t *Crosswords) kittyClipDispatch(params [][]byte, terminator string) {
	var rawMeta []byte
	if len(params) > 1 {
		rawMeta = params[1]
	}
	var payload []byte
	if len(params) > 2 {
		// join(params[2:], ";") byte-identical to upstream; over-cap loses tail.
		payload = bytes.Join(params[2:], []byte(";"))
	}

	meta, status := parseKittyClipMetadata(rawMeta)
	switch status {
	case kittyClipMetaDropped:
		return
	case kittyClipMetaInvalid:
		if t.kittyClip.write == nil {
			return
		}
		if op, ok := kittyClipRawOperation(rawMeta); ok {
			switch op {
			case KittyClipWdata, KittyClipWalias:
				t.kittyClipFinish(t.kittyClip.write, KittyClipStatusEINVAL, terminator)
			}
		}
		return
	}

	switch meta.op {
	case KittyClipRead:
		t.kittyClipRead(meta, payload, terminator)
	case KittyClipWrite:
		t.kittyClipWriteBegin(meta, terminator)
	case KittyClipWdata:
		t.kittyClipData(meta, payload, terminator)
	case KittyClipWalias:
		t.kittyClipAlias(meta, payload, terminator)
	}
}

// kittyClipRead: type=read; host replies out-of-lock OnKittyClipRead.
func (t *Crosswords) kittyClipRead(meta *kittyClipMetadata, payload []byte, terminator string) {
	data, ok := kittyClipPayload(payload)
	if !ok {
		return
	}
	var mimes []string
	list := false
	for _, mime := range kittyClipMimeList(data) {
		if mime == kittyClipTargetsMime {
			list = true
			continue
		}
		// Requested types beyond the cap drop: protocol's "unavailable" anyway.
		if len(mimes) == kittyClipMaxReadMimes {
			continue
		}
		mimes = append(mimes, mime)
	}
	// Per spec, a password without a name is no password.
	pw := ""
	if meta.name != "" {
		pw = meta.pw
	}
	if paste := t.takeKittyClipPaste(pw, meta.loc, list, len(mimes)); paste != nil {
		served := make([]KittyClipContent, 0, len(mimes))
		for _, mime := range mimes {
			for _, c := range paste.data {
				if c.Mime == mime {
					served = append(served, c)
					break
				}
			}
		}
		t.writePTY(KittyClipEncodeReadSuccess(nil, &kittyClipReadSuccess{
			primary:    meta.loc == KittyClipPrimary,
			id:         meta.id,
			contents:   served,
			terminator: terminator,
		}))
		return
	}
	granted := !kittyClipReadPromptExempt(len(mimes)) &&
		t.kittyClip.grants.use(pw, kittyClipGrantRead)

	req := KittyClipReadRequest{
		Loc:     meta.loc,
		Mimes:   mimes,
		List:    list,
		Name:    meta.name,
		Granted: granted,
	}
	reply := func(res KittyClipReadReply) {
		if res.Status != "" {
			t.kittyClipRespond(&kittyClipResponse{
				op:         KittyClipRead,
				status:     res.Status,
				primary:    meta.loc == KittyClipPrimary,
				id:         meta.id,
				terminator: terminator,
			})
			return
		}
		// Remembering offered only when request carried a usable password.
		if res.Remember && pw != "" {
			t.kittyClip.grants.grant(pw, kittyClipGrantRead, false)
		}
		// Serve only the requested representations in request order.
		served := make([]KittyClipContent, 0, len(mimes))
		for _, mime := range mimes {
			for _, c := range res.Contents {
				if c.Mime == mime {
					served = append(served, c)
					break
				}
			}
		}
		buf := KittyClipEncodeReadSuccess(nil, &kittyClipReadSuccess{
			// Reads answer pw-less: pw rides only terminal-initiated paste events.
			primary:    meta.loc == KittyClipPrimary,
			id:         meta.id,
			list:       list,
			available:  res.Available,
			contents:   served,
			terminator: terminator,
		})
		t.writePTY(buf)
	}
	t.delegate.OnKittyClipRead(req, reply)
}

// kittyClipWriteBegin: type=write; new write replaces in-flight one.
func (t *Crosswords) kittyClipWriteBegin(meta *kittyClipMetadata, _ string) {
	t.kittyClipAbort()
	t.kittyClip.write = newKittyClipWriteState(meta)
}

// kittyClipData: empty mime commits; stream feed errors EINVAL/EFBIG/EIO.
func (t *Crosswords) kittyClipData(meta *kittyClipMetadata, payload []byte, terminator string) {
	w := t.kittyClip.write
	if w == nil {
		return // data without a transaction is silently ignored
	}
	if meta.mime == "" {
		t.kittyClipCommit(w, terminator)
		return
	}
	switch err := w.data(meta, payload); {
	case err == nil:
	case errors.Is(err, errKittyClipTooLarge):
		t.kittyClipFinish(w, KittyClipStatusEFBIG, terminator)
	case errors.Is(err, errKittyClipInvalid):
		t.kittyClipFinish(w, KittyClipStatusEINVAL, terminator)
	default:
		t.kittyClipFinish(w, KittyClipStatusEIO, terminator)
	}
}

// kittyClipAlias: no txn ignored; missing target mime aborts EINVAL.
func (t *Crosswords) kittyClipAlias(meta *kittyClipMetadata, payload []byte, terminator string) {
	w := t.kittyClip.write
	if w == nil {
		return
	}
	if meta.mime == "" {
		t.kittyClipFinish(w, KittyClipStatusEINVAL, terminator)
		return
	}
	if err := w.alias(meta, payload); err != nil {
		t.kittyClipFinish(w, KittyClipStatusEINVAL, terminator)
	}
}

// kittyClipCommit unmounts txn, host out-of-lock OnKittyClipWrite.
func (t *Crosswords) kittyClipCommit(w *kittyClipWriteState, terminator string) {
	cm, err := w.commit()
	if err != nil {
		// The last mime's payload stream was not correctly padded (EINVAL).
		t.kittyClipFinish(w, KittyClipStatusEINVAL, terminator)
		return
	}
	// Unmount at commit so same Advance cannot revive committed txn.
	if t.kittyClip.write == w {
		t.kittyClip.write = nil
	}
	pw := ""
	if cm.name != "" {
		pw = cm.pw
	}
	granted := t.kittyClip.grants.use(pw, kittyClipGrantWrite)

	// Copy for deferred op: unmounted txn bytes owned until drain.
	contents := make([]KittyClipContent, len(cm.contents))
	for i, c := range cm.contents {
		contents[i] = KittyClipContent{Mime: c.Mime, Data: append([]byte(nil), c.Data...)}
	}
	req := KittyClipWriteRequest{Loc: cm.loc, Contents: contents, Name: cm.name, Granted: granted}
	finish := func(status KittyClipStatus) {
		t.kittyClipFinish(w, status, terminator)
	}
	t.delegate.OnKittyClipWrite(req, finish)
}

// kittyClipFinish: final status, drops only THIS state, never newer.
func (t *Crosswords) kittyClipFinish(w *kittyClipWriteState, status KittyClipStatus, terminator string) {
	t.kittyClipRespond(&kittyClipResponse{
		op:         KittyClipWrite,
		status:     status,
		id:         w.id,
		terminator: terminator,
	})
	if t.kittyClip.write == w {
		t.kittyClip.write = nil
	}
}

// kittyClipAbort drops any in-flight transaction without responding.
func (t *Crosswords) kittyClipAbort() {
	t.kittyClip.write = nil
}

// kittyClipRespond writes one packet, echoing the request's terminator.
func (t *Crosswords) kittyClipRespond(r *kittyClipResponse) {
	t.writePTY(KittyClipEncodeResponse(make([]byte, 0, 128), r))
}
