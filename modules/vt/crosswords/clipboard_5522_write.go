package crosswords

import "log/slog"

// Limits (clipboard_write.zig).
const (
	// kittyClipDefaultMaxWriteBytes caps total DECODED bytes per transaction (upstream embedders override via WriteState.Options; the per-reply cap lives app-side).
	kittyClipDefaultMaxWriteBytes = 64 << 20
	kittyClipMaxWriteMimes        = 64
	kittyClipMaxWriteAliases      = 64

	// kittyClipSpoolMinCap seeds the spool so early small chunks don't force a copy per chunk.
	kittyClipSpoolMinCap = 16 << 10
)

// kittyClipWriteEntry accumulates one mime's spool region.
type kittyClipWriteEntry struct {
	mime          string
	start, length int
}

// kittyClipWriteAlias maps an alias mime to a target mime (replaced wholesale by later walias packets).
type kittyClipWriteAlias struct {
	alias  string
	target string
}

// kittyClipWriteState is one in-flight write transaction: a `type=write` plus its wdata chunks and walias aliases until commit or error (the state dies at commit/abort, so plain slices replace an arena).
type kittyClipWriteState struct {
	loc     KittyClipLocation
	id      string
	pw      string
	name    string
	spool   []byte
	entries []kittyClipWriteEntry
	aliases []kittyClipWriteAlias
	maxSize int
	current int // index into entries receiving data; -1 = none
	decoder kittyClipStreamB64
	grows   int // spool reallocation count (test probe: must stay logarithmic, see growSpool)
}

func newKittyClipWriteState(meta *kittyClipMetadata) *kittyClipWriteState {
	return &kittyClipWriteState{
		loc:     meta.loc,
		id:      meta.id,
		pw:      meta.pw,
		name:    meta.name,
		maxSize: kittyClipDefaultMaxWriteBytes,
		current: -1,
	}
}

// kittyClipStreamB64 decodes the concatenated per-mime payload stream: chunks split one base64 stream at arbitrary boundaries and only the concatenation must be valid (strict alphabet, no whitespace, canonical padding); a packet ending exactly at terminal padding restarts the stream, so independently encoded chunks also work.
type kittyClipStreamB64 struct {
	pending [4]byte
	n       int
	ended   bool // the last decoded quantum was padding-terminated
}

// maxDecodedLen is the most decoded output chunk can contribute.
func (d *kittyClipStreamB64) maxDecodedLen(chunk int) int { return (d.n + chunk) / 4 * 3 }

// feed decodes chunk into out (spare capacity must cover maxDecodedLen) and returns the byte count; a non-nil error means the stream is broken — the transaction aborts with EINVAL (corrupted data must not become apparently valid data, on the chunk that carries it). A padding-terminated quantum restarts the stream ONLY across calls: data after padding within the SAME chunk aborts, while a call ending exactly on terminal padding arms the restart.
func (d *kittyClipStreamB64) feed(chunk, out []byte) (int, error) {
	written := 0
	for i := 0; i < len(chunk); {
		if d.ended {
			// The previous call ended on terminal padding: a fresh stream may follow.
			d.ended = false
			d.n = 0
		}
		take := min(len(chunk)-i, 4-d.n)
		for _, c := range chunk[i : i+take] {
			if _, digit := kittyClipB64Digit(c); !digit && c != '=' {
				return written, errKittyClipInvalid
			}
		}
		copy(d.pending[d.n:], chunk[i:i+take])
		d.n += take
		i += take
		if d.n < 4 {
			continue
		}
		n3, padded, err := decodeKittyClipGroup(d.pending[:], out[written:])
		if err != nil {
			return written, err
		}
		written += n3
		d.n = 0
		if padded {
			if i < len(chunk) {
				// Data after padding inside one call: not a coherent base64 encoding.
				return written, errKittyClipInvalid
			}
			// The call ended exactly on terminal padding — arm the restart.
			d.ended = true
		}
	}
	return written, nil
}

// finish ends the stream: a dangling 1-3 chars means the concatenated payload was not correctly padded.
func (d *kittyClipStreamB64) finish() error {
	if d.n != 0 {
		return errKittyClipInvalid
	}
	return nil
}

// decodeKittyClipGroup decodes one strict 4-char group into dst (3 bytes headroom) and reports terminal padding.
func decodeKittyClipGroup(src []byte, dst []byte) (int, bool, error) {
	c0, ok0 := kittyClipB64Digit(src[0])
	c1, ok1 := kittyClipB64Digit(src[1])
	c2, ok2 := kittyClipB64Digit(src[2])
	c3, ok3 := kittyClipB64Digit(src[3])
	switch {
	case ok0 && ok1 && ok2 && ok3:
		v := c0<<18 | c1<<12 | c2<<6 | c3
		dst[0], dst[1], dst[2] = byte(v>>16), byte(v>>8), byte(v)
		return 3, false, nil
	case ok0 && ok1 && src[2] == '=' && src[3] == '=':
		if c1&0x0F != 0 {
			return 0, false, errKittyClipInvalid // non-canonical trailing bits
		}
		v := c0<<18 | c1<<12
		dst[0] = byte(v >> 16)
		return 1, true, nil
	case ok0 && ok1 && ok2 && src[3] == '=':
		if c2&0x03 != 0 {
			return 0, false, errKittyClipInvalid
		}
		v := c0<<18 | c1<<12 | c2<<6
		dst[0], dst[1] = byte(v>>16), byte(v>>8)
		return 2, true, nil
	default:
		return 0, false, errKittyClipInvalid
	}
}

// kittyClipB64Digit maps one base64 alphabet byte to its 6-bit value.
func kittyClipB64Digit(c byte) (uint32, bool) {
	switch {
	case c >= 'A' && c <= 'Z':
		return uint32(c - 'A'), true
	case c >= 'a' && c <= 'z':
		return uint32(c-'a') + 26, true
	case c >= '0' && c <= '9':
		return uint32(c-'0') + 52, true
	case c == '+':
		return 62, true
	case c == '/':
		return 63, true
	}
	return 0, false
}

// data accumulates one wdata chunk for meta.mime (empty mime = commit). Switching MIME types finalizes the current region (its stream must end on a complete base64 group); a reused mime overwrites its earlier mapping; the decoded total is capped by maxSize — over it aborts the whole transaction (partial contents must never reach the host).
func (w *kittyClipWriteState) data(meta *kittyClipMetadata, payload []byte) error {
	if w.current >= 0 {
		e := &w.entries[w.current]
		if e.mime != meta.mime {
			if err := w.finishCurrent(); err != nil {
				return err
			}
			e.length = len(w.spool) - e.start
			w.current = -1
		}
	}
	if w.current < 0 {
		for idx := range w.entries {
			if w.entries[idx].mime != meta.mime {
				continue
			}
			// Re-using an earlier mime overwrites its mapping.
			w.entries[idx].start = len(w.spool)
			w.entries[idx].length = 0
			w.current = idx
			break
		}
	}
	if w.current < 0 {
		if len(w.entries) >= kittyClipMaxWriteMimes {
			// Silently ignored — the transaction lives on without this mime.
			slog.Debug("crane: kitty clip write has too many mimes, ignoring", "mime", meta.mime)
			return nil
		}
		w.entries = append(w.entries, kittyClipWriteEntry{
			mime:  meta.mime,
			start: len(w.spool),
		})
		w.current = len(w.entries) - 1
	}
	return w.feedData(payload)
}

// feedData decodes the chunk into the current entry's spool window.
func (w *kittyClipWriteState) feedData(payload []byte) error {
	need := w.decoder.maxDecodedLen(len(payload))
	if cap(w.spool)-len(w.spool) < need {
		w.growSpool(need)
	}
	decoded, err := w.decoder.feed(payload, w.spool[len(w.spool):cap(w.spool)])
	if err != nil {
		return err
	}
	if decoded > w.maxSize-len(w.spool) {
		return errKittyClipTooLarge
	}
	w.spool = w.spool[:len(w.spool)+decoded]
	return nil
}

// growSpool reserves spare capacity for one more decoded chunk. Growth is geometric: streamed chunks arrive small, so exact-fit expansion re-copies the whole spool for every chunk — O(N²) memcpy while the terminal mutex is held. Doubling seeds from kittyClipSpoolMinCap; once doubling crosses maxSize the cap clamps to the grant (one grow, then no more), and only a single chunk whose headroom alone exceeds the grant still gets its exact fit so the size check can abort it.
func (w *kittyClipWriteState) growSpool(need int) {
	exact := len(w.spool) + need
	newCap := max(exact, 2*cap(w.spool), kittyClipSpoolMinCap)
	switch {
	case newCap <= w.maxSize:
	case exact <= w.maxSize:
		newCap = w.maxSize
	}
	spool := make([]byte, len(w.spool), newCap)
	copy(spool, w.spool)
	w.spool = spool
	w.grows++
}

// finishCurrent ends the current entry's decode stream.
func (w *kittyClipWriteState) finishCurrent() error { return w.decoder.finish() }

// alias registers a walias packet: meta.mime is the TARGET and the payload a base64 whitespace-separated alias list; a repeated alias overwrites its target.
func (w *kittyClipWriteState) alias(meta *kittyClipMetadata, payload []byte) error {
	decoded, ok := kittyClipPayload(payload)
	if !ok {
		return errKittyClipInvalid
	}
	for _, name := range kittyClipMimeList(decoded) {
		if len(name) > kittyClipMaxMimeLen {
			continue
		}
		found := false
		for i := range w.aliases {
			if w.aliases[i].alias == name {
				w.aliases[i].target = meta.mime
				found = true
				break
			}
		}
		if found {
			continue
		}
		if len(w.aliases) >= kittyClipMaxWriteAliases {
			slog.Debug("crane: kitty clip write has too many aliases, ignoring")
			return nil
		}
		w.aliases = append(w.aliases, kittyClipWriteAlias{
			alias:  name,
			target: meta.mime,
		})
	}
	return nil
}

// committed is the commit result; slices borrow the state memory and are valid until it is dropped.
type committed struct {
	loc      KittyClipLocation
	id       string
	pw       string
	name     string
	contents []KittyClipContent
}

// commit resolves the final mime map: entries in arrival order, then aliases applied sequentially against the evolving map (chained aliases like kitty's dict iteration); an alias without a target mapping drops, one colliding overwrites.
func (w *kittyClipWriteState) commit() (committed, error) {
	if w.current >= 0 {
		if err := w.finishCurrent(); err != nil {
			return committed{}, err
		}
		w.entries[w.current].length = len(w.spool) - w.entries[w.current].start
		w.current = -1
	}
	contents := make([]KittyClipContent, 0, len(w.entries)+len(w.aliases))
	for _, e := range w.entries {
		contents = append(contents, KittyClipContent{
			Mime: e.mime,
			Data: w.spool[e.start : e.start+e.length],
		})
	}
	for _, a := range w.aliases {
		var target KittyClipContent
		found := false
		for _, c := range contents {
			if c.Mime == a.target {
				target, found = c, true
				break
			}
		}
		if !found {
			continue
		}
		matched := false
		for i := range contents {
			if contents[i].Mime == a.alias {
				contents[i].Data = target.Data
				matched = true
				break
			}
		}
		if !matched {
			contents = append(contents, KittyClipContent{
				Mime: a.alias,
				Data: target.Data,
			})
		}
	}
	return committed{loc: w.loc, id: w.id, pw: w.pw, name: w.name, contents: contents}, nil
}

// Sentinels shared with the handler layer.
var (
	errKittyClipInvalid  = errKittyClipSentinel("invalid")
	errKittyClipTooLarge = errKittyClipSentinel("too large")
)

type errKittyClipSentinel string

func (e errKittyClipSentinel) Error() string { return string(e) }

// kittyClipGrants is the session password-grant table: a request carrying a granted pw would skip an embedder's permission prompt (crane mints none in production yet).
type kittyClipGrants struct {
	entries []kittyClipGrantEntry
}

const kittyClipMaxGrantEntries = 32

type kittyClipGrantEntry struct {
	pw          string
	read, write bool
	oneTime     bool
}

// grant records pw for dir; an existing pw gains the direction (a one-time grant stays one-time only when both directions were one-time).
func (g *kittyClipGrants) grant(pw string, dir uint8, oneTime bool) {
	if pw == "" || len(pw) > kittyClipMaxPwLen {
		return
	}
	for i := range g.entries {
		if g.entries[i].pw == pw {
			g.entries[i].oneTime = g.entries[i].oneTime && oneTime
			switch dir {
			case kittyClipGrantRead:
				g.entries[i].read = true
			case kittyClipGrantWrite:
				g.entries[i].write = true
			}
			return
		}
	}
	if len(g.entries) >= kittyClipMaxGrantEntries {
		// Evict the oldest (hard cap on table size).
		copy(g.entries, g.entries[1:])
		g.entries[len(g.entries)-1] = kittyClipGrantEntry{}
		g.entries = g.entries[:len(g.entries)-1]
	}
	e := kittyClipGrantEntry{pw: pw, oneTime: oneTime}
	switch dir {
	case kittyClipGrantRead:
		e.read = true
	case kittyClipGrantWrite:
		e.write = true
	}
	g.entries = append(g.entries, e)
}

// use reports whether pw grants dir; a one-time grant is consumed even when the direction does not match (kitty's pop-on-check behavior).
func (g *kittyClipGrants) use(pw string, dir uint8) bool {
	if pw == "" {
		return false
	}
	for i := range g.entries {
		if g.entries[i].pw != pw {
			continue
		}
		allowed := false
		switch dir {
		case kittyClipGrantRead:
			allowed = g.entries[i].read
		case kittyClipGrantWrite:
			allowed = g.entries[i].write
		}
		if g.entries[i].oneTime {
			copy(g.entries[i:], g.entries[i+1:])
			g.entries[len(g.entries)-1] = kittyClipGrantEntry{}
			g.entries = g.entries[:len(g.entries)-1]
		}
		return allowed
	}
	return false
}

const (
	kittyClipGrantRead  = 1
	kittyClipGrantWrite = 2
)
