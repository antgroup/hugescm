// osc72dnd.go is the kitty drag & drop (OSC 72) drop-target state machine, a Go port of ghostty's dnd_drop.zig; responses ride the PTY writer and embedder events fan out through Delegate.OnKittyDnd.

package crosswords

import (
	"slices"
	"strconv"
	"strings"
)

// DND72EventKind is the embedder-facing state change (ghostty's Event enum).
type DND72EventKind uint8

const (
	DND72EventRegistration  DND72EventKind = iota // t=a / t=A lifecycle
	DND72EventAcceptance                          // client answered the current drag
	DND72EventConcludedNone                       // concluded: canceled
	DND72EventConcludedCopy                       // concluded: copy
	DND72EventConcludedMove                       // concluded: move
)

// DND72Event is what the host may need to act on.
type DND72Event struct {
	Kind DND72EventKind
	Op   uint32 // for the concluded_* kinds: the performed protocol operation
	// Registered voices the Registration kind only: true after t=a, false after t=A.
	Registered bool
}

// dnd72Item is one held dropped representation.
type dnd72Item struct {
	mime, data string
}

// dnd72DropState is the per-terminal drop-target state.
type dnd72DropState struct {
	clientID         uint32
	registeredMimes  string
	hovered          bool
	dropped          bool
	accepted         *uint32 // nil = client hasn't answered; value = protocol operation
	acceptInProgress bool
	acceptedMimes    string
	offered          []string
	items            []dnd72Item
}

// dnd72Machine is the slot; nil on the owner means unregistered.
type dnd72Machine struct {
	chunking DND72Chunking
	belt     bool // registration terminator, echoed by the host-initiated t=m/M sends (t=r answers with the request's own)
	drop     dnd72DropState
}

// dnd72MaxMimeList caps client-sent MIME lists (kitty MIME_LIST_SIZE_CAP).
const dnd72MaxMimeList = 1024 * 1024

func (st *dnd72Machine) dnd72Concluded(op uint32) *DND72Event {
	var kind DND72EventKind
	switch op {
	case 1:
		kind = DND72EventConcludedCopy
	case 2:
		kind = DND72EventConcludedMove
	default:
		kind = DND72EventConcludedNone
	}
	return &DND72Event{Kind: kind, Op: op}
}

// dnd72Handle processes one OSC 72 command from the client (under the Surface lock; responses write the PTY, events return for the delegate).
func (t *Crosswords) dnd72Handle(meta []byte, payload []byte, bel bool) *DND72Event {
	raw, ok := ParseDND72Metadata(string(meta))
	if !ok {
		return nil
	}
	continuation := false
	m := raw
	if t.dnd72 != nil {
		continuation = t.dnd72.chunking.active
		m = t.dnd72.chunking.Apply(raw)
	}
	typ := m.Type
	if typ == nil {
		return nil
	}
	switch *typ {
	case DND72Register:
		if m.CellX == 1 {
			return nil // remote machine ID: accepted and ignored
		}
		if t.dnd72 == nil {
			t.dnd72 = &dnd72Machine{}
			t.dnd72.chunking.Apply(raw)
		}
		if !continuation {
			t.dnd72.belt = bel
		}
		t.dnd72.drop.clientID = m.ClientID
		return t.dnd72.dnd72Register(string(payload), continuation, m.More)
	case DND72Unregister:
		if t.dnd72 == nil {
			return nil
		}
		t.dnd72 = nil
		return &DND72Event{Kind: DND72EventRegistration, Registered: false}
	case DND72Status:
		if t.dnd72 == nil {
			return nil
		}
		return t.dnd72.dnd72AcceptStatus(m, string(payload))
	case DND72Request:
		return t.dnd72DataRequest(m, bel)
	case DND72Offer:
		if m.CellX == 0 {
			t.dnd72RefuseDragOut(m, bel)
		}
		return nil // x=1/2 offers are accepted and ignored (no drag-out)
	case DND72Present, DND72StartDrag:
		t.dnd72RefuseDragOut(m, bel)
		return nil
	case DND72DragEvent, DND72DragError, DND72RemoteData, DND72Drop, DND72RequestErr:
		return nil
	case DND72Query:
		var sb strings.Builder
		DND72EncodeMessage(&sb, "t=q", m.ClientID, "", false, bel)
		t.writePTY([]byte(sb.String()))
		return nil
	}
	return nil
}

// dnd72Register accumulates the declared MIME list (chunked registrations continue) and reports the lifecycle change when complete; a fresh registration clears the previous drop session. An over-cap payload is dropped for that chunk only (kitty drop_register_window, dnd.c:509 — silent per-chunk skip, no abort) and the registration still completes at m=0 with whatever accumulated (dnd.c:534); the trade-off is kitty's own: the wanted-list advertises fewer types, while t=r reads index into the drop's offered list (dnd-protocol.rst:119-122), which registration truncation never touches.
func (st *dnd72Machine) dnd72Register(payload string, continuation, more bool) *DND72Event {
	if !continuation {
		st.dnd72ResetDrop()
		st.drop.registeredMimes = ""
	}
	if len(st.drop.registeredMimes)+len(payload) > dnd72MaxMimeList {
		return nil
	}
	st.drop.registeredMimes += payload
	if more {
		return nil
	}
	return &DND72Event{Kind: DND72EventRegistration, Registered: true}
}

// dnd72AcceptStatus records one chunk of the client's acceptance answer.
func (st *dnd72Machine) dnd72AcceptStatus(m DND72Metadata, payload string) *DND72Event {
	d := &st.drop
	if !d.acceptInProgress {
		d.acceptedMimes = ""
		d.acceptInProgress = true
		accepted := m.Op
		d.accepted = &accepted
	}
	if payload != "" && len(d.acceptedMimes)+len(payload) <= dnd72MaxMimeList {
		// over-cap chunks skip their own append only (kitty drop_set_status, dnd.c:623) — m=0 still finalizes the acceptance
		d.acceptedMimes += payload
	}
	if m.More {
		return nil
	}
	d.acceptInProgress = false
	return &DND72Event{Kind: DND72EventAcceptance}
}

// dnd72DataRequest serves held drop data or refuses remote forms; an unregistered client gets the same errors kitty sends from its zeroed state.
func (t *Crosswords) dnd72DataRequest(m DND72Metadata, bel bool) *DND72Event {
	req := DND72ClassifyRequest(m)
	clientID := uint32(0)
	var st *dnd72Machine
	if t.dnd72 != nil {
		st = t.dnd72
		clientID = st.drop.clientID
	}
	switch {
	case req.DirHandle != 0:
		keys := DND72RequestHeaders(m)
		t.dnd72WriteError(true, keys, clientID, DND72EINVAL, "remote drop data is not supported", bel)
	case req.URICell != 0:
		keys := DND72RequestHeaders(m)
		t.dnd72WriteError(true, keys, clientID, DND72EINVAL, "remote drop data is not supported", bel)
	case req.Mime != 0:
		keys := DND72RequestHeaders(m)
		if st == nil || len(st.drop.items) == 0 {
			t.dnd72WriteError(true, keys, clientID, DND72ENOENT, "no drop data available", bel)
			return nil
		}
		idx := int(req.Mime)
		if idx < 1 || idx > len(st.drop.items) {
			t.dnd72WriteError(true, keys, clientID, DND72ENOENT, "drop data request index out of bounds", bel)
			return nil
		}
		item := st.drop.items[idx-1]
		if item.data != "" {
			var sb strings.Builder
			DND72EncodeMessage(&sb, "t=r"+keys, clientID, item.data, true, bel)
			t.writePTY([]byte(sb.String()))
		}
		var end strings.Builder
		DND72EncodeMessage(&end, "t=r"+keys, clientID, "", true, bel)
		t.writePTY([]byte(end.String()))
	default:
		// conclude arm: all request keys zero
		if st == nil || !st.drop.dropped {
			return nil
		}
		ev := st.dnd72Concluded(req.ConcludeFromOp)
		st.dnd72ResetDrop()
		return ev
	}
	return nil
}

// DND72RequestHeaders renders the non-zero `x`/`y`/`Y` echo keys.
func DND72RequestHeaders(m DND72Metadata) string {
	var b strings.Builder
	if m.CellX != 0 {
		b.WriteString(":x=")
		b.WriteString(strconv.Itoa(int(m.CellX)))
	}
	if m.CellY != 0 {
		b.WriteString(":y=")
		b.WriteString(strconv.Itoa(int(m.CellY)))
	}
	if m.PixelY != 0 {
		b.WriteString(":Y=")
		b.WriteString(strconv.Itoa(int(m.PixelY)))
	}
	return b.String()
}

func (t *Crosswords) dnd72WriteError(drop bool, keys string, clientID uint32, errno DND72Errno, desc string, bel bool) {
	var sb strings.Builder
	DND72EncodeError(&sb, drop, keys, clientID, errno, desc, bel)
	t.writePTY([]byte(sb.String()))
}

func (t *Crosswords) dnd72RefuseDragOut(m DND72Metadata, bel bool) {
	t.dnd72WriteError(false, "", m.ClientID, DND72EPERM, "drag out is not supported by this terminal", bel)
}

// dnd72ResetDrop clears the per-drag state (new drag entry, drop conclusion, fresh registration) while preserving the registration.
func (st *dnd72Machine) dnd72ResetDrop() {
	st.drop.acceptedMimes = ""
	st.drop.hovered = false
	st.drop.dropped = false
	st.drop.accepted = nil
	st.drop.acceptInProgress = false
	st.drop.offered = nil
	st.drop.items = nil
}

// DND72MoveEvent is one native drag position report from the embedder.
type DND72MoveEvent struct {
	CellX, CellY   uint32
	PixelX, PixelY int32
	Operations     uint32 // protocol bitmask bits: 1 copy / 2 move
}

// DragMove reports a native drag moving over the terminal (host side).
func (t *Crosswords) DragMove(ev DND72MoveEvent, mimes []string) {
	if t.dnd72 == nil {
		return
	}
	t.dnd72.dnd72MoveEvent(t, ev, mimes, false)
}

// DragDrop reports a native drop: items are held and served to `t=r` reads.
func (t *Crosswords) DragDrop(ev DND72MoveEvent, items []DND72Item) {
	if t.dnd72 == nil {
		return
	}
	kept := items
	if len(kept) > 16 {
		kept = kept[:16]
	}
	mimes := make([]string, len(kept))
	for i, it := range kept {
		mimes[i] = it.Mime
	}
	t.dnd72.dnd72MoveEvent(t, ev, mimes, true)
	t.dnd72.drop.items = make([]dnd72Item, len(kept))
	for i, it := range kept {
		t.dnd72.drop.items[i] = dnd72Item{mime: it.Mime, data: it.Data}
	}
}

// DragLeave reports the drag leaving; ignored after a drop (held data survives until the client concludes).
func (t *Crosswords) DragLeave() {
	if t.dnd72 == nil {
		return
	}
	st := t.dnd72
	if st.drop.dropped {
		return
	}
	wasHovered := st.drop.hovered
	st.drop.hovered = false
	st.drop.offered = nil
	if !wasHovered {
		return
	}
	var sb strings.Builder
	DND72EncodeMessage(&sb, "t=m:x=-1:y=-1", st.drop.clientID, "", false, st.belt)
	t.writePTY([]byte(sb.String()))
}

// DND72Item is one dropped representation handed over by the host.
type DND72Item struct {
	Mime string
	Data string
}

func (st *dnd72Machine) dnd72MoveEvent(t *Crosswords, ev DND72MoveEvent, mimes []string, isDrop bool) {
	if !st.drop.hovered {
		st.dnd72ResetDrop()
		st.drop.hovered = true
	}
	if isDrop {
		st.drop.dropped = true
		st.drop.hovered = false
	}
	if !slices.Equal(st.drop.offered, mimes) {
		st.drop.offered = append([]string(nil), mimes...)
	}
	op := ev.Operations & 3
	var head strings.Builder
	head.WriteString("t=")
	if isDrop {
		head.WriteByte('M')
	} else {
		head.WriteByte('m')
	}
	head.WriteString(":x=")
	head.WriteString(strconv.FormatUint(uint64(ev.CellX), 10))
	head.WriteString(":y=")
	head.WriteString(strconv.FormatUint(uint64(ev.CellY), 10))
	head.WriteString(":X=")
	head.WriteString(strconv.Itoa(int(ev.PixelX)))
	head.WriteString(":Y=")
	head.WriteString(strconv.Itoa(int(ev.PixelY)))
	head.WriteString(":o=")
	head.WriteString(strconv.FormatUint(uint64(op), 10))
	var payload strings.Builder
	for _, m := range st.drop.offered {
		payload.WriteString(m)
		payload.WriteString(" ")
	}
	var out strings.Builder
	DND72EncodeMessage(&out, head.String(), st.drop.clientID, payload.String(), false, st.belt)
	t.writePTY([]byte(out.String()))
}
