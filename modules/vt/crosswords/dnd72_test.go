package crosswords

// dnd72_test.go — kitty drag & drop (OSC 72) tests, a port of ghostty's dnd_command.zig + dnd_response.zig test tables (same cases, same literals); the drop state machine oracle is ghostty dnd_test.zig.

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestDND72MetadataTable(t *testing.T) {
	all := DND72EventType('m')
	cases := []struct {
		raw string
		ok  bool
		chk func(DND72Metadata) bool
	}{
		{raw: "", ok: true, chk: func(m DND72Metadata) bool { return m.Type == nil && !m.More && m.ClientID == 0 && m.Op == 0 }},
		{raw: "t=m:m=1:i=3:o=2:x=10:y=5:X=320:Y=200", ok: true, chk: func(m DND72Metadata) bool {
			return *m.Type == all && m.More && m.ClientID == 3 && m.Op == 2 &&
				m.CellX == 10 && m.CellY == 5 && m.PixelX == 320 && m.PixelY == 200
		}},
		{raw: "x=10:Y=200", ok: true, chk: func(m DND72Metadata) bool { return m.CellX == 10 && m.CellY == 0 && m.PixelX == 0 && m.PixelY == 200 }},
		{raw: "t=m:x=-1:y=-1", ok: true, chk: func(m DND72Metadata) bool { return m.CellX == -1 && m.CellY == -1 }},
		{raw: "t=a:", ok: true, chk: func(m DND72Metadata) bool { return *m.Type == DND72Register }},
		{raw: "i=4294967295", ok: true, chk: func(m DND72Metadata) bool { return m.ClientID == 0xFFFFFFFF }},
		{raw: "i=4294967296", ok: false},
		{raw: "i=99999999999", ok: false},
		{raw: "x=1z", ok: false},
		{raw: "t=a: x=1", ok: false},
		{raw: "t = a", ok: false},
		{raw: "t", ok: false},
		{raw: "t=", ok: false},
		{raw: "x=", ok: false},
		{raw: "t=r:x=", ok: false},
		{raw: "x=1:t=", ok: false},
	}
	for _, c := range cases {
		t.Run(c.raw, func(t *testing.T) {
			m, ok := ParseDND72Metadata(c.raw)
			if ok != c.ok {
				t.Fatalf("parse %q ok=%v, want %v", c.raw, ok, c.ok)
			}
			if ok && !c.chk(m) {
				t.Fatalf("parse %q = %+v fails the check", c.raw, m)
			}
		})
	}

	types := []struct {
		raw  string
		want DND72EventType
	}{
		{"t=a", DND72Register}, {"t=A", DND72Unregister}, {"t=m", DND72Status},
		{"t=M", DND72Drop}, {"t=r", DND72Request}, {"t=R", DND72RequestErr},
		{"t=o", DND72Offer}, {"t=p", DND72Present}, {"t=P", DND72StartDrag},
		{"t=e", DND72DragEvent}, {"t=E", DND72DragError}, {"t=k", DND72RemoteData},
		{"t=q", DND72Query},
	}
	for _, c := range types {
		m, ok := ParseDND72Metadata(c.raw)
		if !ok || m.Type == nil || *m.Type != c.want {
			t.Fatalf("type parse %q = %v ok=%v, want %c", c.raw, m.Type, ok, byte(c.want))
		}
	}
	if m, ok := ParseDND72Metadata("t=z"); ok || m.Type != nil {
		t.Fatalf("unknown event type must reject the whole frame")
	}
}

func TestDND72ClassifyAndChunking(t *testing.T) {
	must := func(raw string) DND72Metadata {
		m, ok := ParseDND72Metadata(raw)
		if !ok {
			t.Fatalf("parse %q failed", raw)
		}
		return m
	}
	cases := []struct {
		name string
		raw  string
		chk  func(DND72RequestForm) bool
	}{
		{name: "conclude move", raw: "t=r:o=2", chk: func(r DND72RequestForm) bool { return r.ConcludeFromOp == 2 }},
		{name: "conclude unknown op is none", raw: "t=r:o=9", chk: func(r DND72RequestForm) bool { return r.ConcludeFromOp == 9 }},
		{name: "mime", raw: "t=r:x=2", chk: func(r DND72RequestForm) bool { return r.Mime == 2 }},
		{name: "uri", raw: "t=r:x=1:y=3", chk: func(r DND72RequestForm) bool { return r.URIMime == 1 && r.URICell == 3 }},
		{name: "dir", raw: "t=r:Y=2:x=1", chk: func(r DND72RequestForm) bool { return r.DirHandle == 2 && r.DirEntry == 1 }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !c.chk(DND72ClassifyRequest(must(c.raw))) {
				t.Fatalf("classify %q mis-arms", c.raw)
			}
		})
	}

	var chunk DND72Chunking
	first := chunk.Apply(must("t=m:o=1:m=1"))
	if !chunk.active || *first.Type != DND72Status || !first.More {
		t.Fatalf("chunk start %+v", first)
	}
	second := chunk.Apply(must("t=q:o=2:m=1"))
	if !chunk.active || *second.Type != DND72Status || second.Op != 1 || !second.More {
		t.Fatalf("chunk continuation %+v (first metadata must ride)", second)
	}
	last := chunk.Apply(must("t=q:m=0"))
	if chunk.active || *last.Type != DND72Status || last.More {
		t.Fatalf("chunk end %+v", last)
	}
	solo := chunk.Apply(must("t=q"))
	if chunk.active || *solo.Type != DND72Query {
		t.Fatalf("unchunked passthrough %+v", solo)
	}
}

func TestDND72Encode(t *testing.T) {
	cases := []struct {
		name   string
		header string
		id     uint32
		data   string
		enc    bool
		bel    bool
		want   string
	}{
		{name: "bare", header: "t=q", want: "\x1b]72;t=q\x1b\\"},
		{name: "bare with id", header: "t=q", id: 7, want: "\x1b]72;t=q:i=7\x1b\\"},
		{name: "plain single chunk", header: "t=m:x=1:y=2", data: "text/plain ", want: "\x1b]72;t=m:x=1:y=2:m=0;text/plain \x1b\\"},
		{name: "error with desc", header: "t=R:x=2", data: "ENOENT:drop data request index out of bounds", want: "\x1b]72;t=R:x=2:m=0;ENOENT:drop data request index out of bounds\x1b\\"},
		{name: "error bare desc", header: "t=E", id: 5, data: "EPERM", want: "\x1b]72;t=E:i=5:m=0;EPERM\x1b\\"},
		{name: "bare bel", header: "t=q", bel: true, want: "\x1b]72;t=q\a"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var sb strings.Builder
			DND72EncodeMessage(&sb, c.header, c.id, c.data, c.enc, c.bel)
			if sb.String() != c.want {
				t.Fatalf("encode = %q, want %q", sb.String(), c.want)
			}
		})
	}

	// base64 chunking: one byte over the cap forces two chunks that decode back whole.
	var sb strings.Builder
	data := strings.Repeat("A", dnd72MaxChunkEncoded+1)
	DND72EncodeMessage(&sb, "t=r:x=1", 3, data, true, false)
	var decoded strings.Builder
	for frame := range strings.SplitSeq(strings.TrimSuffix(sb.String(), "\x1b\\"), "\x1b\\") {
		if frame == "" {
			continue
		}
		fields := strings.SplitN(frame, ";", 3)
		raw, err := base64.StdEncoding.DecodeString(fields[2])
		if err != nil {
			t.Fatalf("chunk payload does not decode: %v", err)
		}
		decoded.Write(raw)
	}
	if decoded.String() != data {
		t.Fatalf("chunk decode lost data: got %d bytes want %d", decoded.Len(), len(data))
	}
}

// dndResetTerm builds a fresh spy term with the PTY buffer; the machine lives on the Crosswords slot just like ghostty's ?*State.
func dndResetTerm() (*Crosswords, *spyDelegate, *bytes.Buffer) {
	return newSpyTerm(4, 20, 0)
}

func TestDND72QueryMachine(t *testing.T) {
	term, spy, pty := dndResetTerm()
	feed(term, "\x1b]72;t=q\x1b\\")
	if got := pty.String(); got != "\x1b]72;t=q\x1b\\" || len(spy.dnd) != 0 || term.dnd72 != nil {
		t.Fatalf("query reply %q events %d state %v", got, len(spy.dnd), term.dnd72 != nil)
	}
	pty.Reset()
	feed(term, "\x1b]72;t=q:i=31\x1b\\")
	if got := pty.String(); got != "\x1b]72;t=q:i=31\x1b\\" {
		t.Fatalf("echo id reply %q", got)
	}
}

func TestDND72RegisterUnregister(t *testing.T) {
	term, spy, pty := dndResetTerm()
	feed(term, "\x1b]72;t=a;text/plain text/uri-list\x1b\\")
	if pty.String() != "" || len(spy.dnd) != 1 || spy.dnd[0].Kind != DND72EventRegistration || !spy.dnd[0].Registered || term.dnd72 == nil {
		t.Fatalf("register pty=%q events=%v", pty.String(), spy.dnd)
	}
	if !strings.Contains(term.dnd72.drop.registeredMimes, "text/plain") || !strings.Contains(term.dnd72.drop.registeredMimes, "text/uri-list") {
		t.Fatalf("mime list %q", term.dnd72.drop.registeredMimes)
	}
	// machine id declaration rides accepted-ignored.
	pty.Reset()
	feed(term, "\x1b]72;t=a:x=1;1:deadbeef\x1b\\")
	if pty.String() != "" || len(spy.dnd) != 1 {
		t.Fatalf("machine-id leak pty=%q events=%d", pty.String(), len(spy.dnd))
	}
	// re-register replaces the list.
	feed(term, "\x1b]72;t=a;image/png\x1b\\")
	if len(spy.dnd) != 2 || strings.Contains(term.dnd72.drop.registeredMimes, "text/") {
		t.Fatalf("re-register list %q", term.dnd72.drop.registeredMimes)
	}
	// unregister frees and reports; done twice.
	feed(term, "\x1b]72;t=A\x1b\\")
	if len(spy.dnd) != 3 || term.dnd72 != nil || spy.dnd[2].Registered {
		t.Fatalf("unregister events=%d state=%v", len(spy.dnd), term.dnd72)
	}
	feed(term, "\x1b]72;t=A\x1b\\")
	if len(spy.dnd) != 3 || term.dnd72 != nil {
		t.Fatalf("double unregister leaked")
	}
}

func TestDND72MoveLeaveAcceptDrop(t *testing.T) {
	term, spy, pty := dndResetTerm()
	feed(term, "\x1b]72;t=a\x1b\\")

	// move carries position, operations and the mime list.
	pty.Reset()
	feed(term, "") // no client bytes; host drives the move arm
	term.DragMove(DND72MoveEvent{CellX: 3, CellY: 2, PixelX: 320, PixelY: 200, Operations: 3}, []string{"text/uri-list"})
	got := pty.String()
	if got != "\x1b]72;t=m:x=3:y=2:X=320:Y=200:o=3:m=0;text/uri-list \x1b\\" {
		t.Fatalf("move wire hex got %#x want %#x", got, "\x1b]72;t=m:x=3:y=2:X=320:Y=200:o=3:m=0;text/uri-list \x1b\\")
	}
	// acceptance recorded → acceptance event, no wire.
	pty.Reset()
	feed(term, "\x1b]72;t=m:o=1;text/uri-list\x1b\\")
	if len(spy.dnd) != 2 || spy.dnd[1].Kind != DND72EventAcceptance || pty.String() != "" {
		t.Fatalf("acceptance events=%v pty=%q", spy.dnd, pty.String())
	}

	// drop: wire announces items; leave after drop is ignored.
	pty.Reset()
	term.DragDrop(DND72MoveEvent{CellX: 3, CellY: 2, PixelX: 320, PixelY: 200, Operations: 3}, []DND72Item{{Mime: "text/uri-list", Data: "file:///tmp"}})
	if !strings.Contains(pty.String(), "t=M:x=3:y=2") || len(spy.dnd) != 2 {
		t.Fatalf("drop wire %q", pty.String())
	}
	pty.Reset()
	term.DragLeave()
	if pty.String() != "" {
		t.Fatalf("leave after drop leaked %q", pty.String())
	}

	// data request serves the held item then the empty end-of-data marker.
	feed(term, "\x1b]72;t=r:x=1\x1b\\")
	want := "\x1b]72;t=r:x=1:m=0;ZmlsZTovLy90bXA=\x1b\\" + "\x1b]72;t=r:x=1\x1b\\"
	if !strings.Contains(pty.String(), want) {
		t.Fatalf("data serve %q want %q", pty.String(), want)
	}
	// review conclude with the performed operation → concluded_copy, data freed.
	pty.Reset()
	feed(term, "\x1b]72;t=r:o=1\x1b\\")
	if len(spy.dnd) != 3 || spy.dnd[2].Kind != DND72EventConcludedCopy || len(term.dnd72.drop.items) != 0 {
		t.Fatalf("conclude events=%v items=%d", spy.dnd[1:], len(term.dnd72.drop.items))
	}
}

func TestDND72EdgesAndRefusals(t *testing.T) {
	// no state before registration: request answers ENOENT, move/drop arms are inert.
	term, spy, pty := dndResetTerm()
	feed(term, "\x1b]72;t=r:x=1\x1b\\")
	if !strings.Contains(pty.String(), "t=R:x=1:m=0;ENOENT") {
		t.Fatalf("unregistered request answered %q", pty.String())
	}
	if len(spy.dnd) != 0 {
		t.Fatalf("unregistered leaked event %v", spy.dnd)
	}
	feed(term, "\x1b]72;t=a\x1b\\")
	pty.Reset()

	// malformed metadata frames stay fully silent.
	feed(term, "\x1b]72;z=1\x1b\\")
	if pty.String() != "" || len(spy.dnd) != 1 {
		t.Fatalf("malformed frame leak pty=%q events=%d", pty.String(), len(spy.dnd))
	}

	// remote forms EINVAL; drag out EPERM.
	feed(term, "\x1b]72;t=r:x=1:y=2\x1b\\")
	if !strings.Contains(pty.String(), "t=R:x=1:y=2:m=0;EINVAL") {
		t.Fatalf("remote EINVAL %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b]72;t=o\x1b\\"+"\x1b]72;t=P\x1b\\")
	if !strings.Contains(pty.String(), "t=E") || !strings.Contains(pty.String(), "EPERM") {
		t.Fatalf("drag-out refusal %q", pty.String())
	}

	// bel terminator echoes in the response.
	pty.Reset()
	feed(term, "\x1b]72;t=q:i=9\a")
	if !strings.HasSuffix(pty.String(), "\x1b]72;t=q:i=9\a") {
		t.Fatalf("bel echo %q", pty.String())
	}

	// over-cap chunks drop only their own payload (kitty dnd.c:509) and the registration still completes at m=0 with the truncated list.
	term2, spy2, _ := dndResetTerm()
	feed(term2, "\x1b]72;t=a:m=1;"+strings.Repeat("m", 1024*1024+1)+"\x1b\\")
	if len(spy2.dnd) != 0 || term2.dnd72 == nil || term2.dnd72.drop.registeredMimes != "" {
		t.Fatalf("over-cap chunk: events=%d mimes=%q", len(spy2.dnd), term2.dnd72.drop.registeredMimes)
	}
	feed(term2, "\x1b]72;t=a:m=0;\x1b\\")
	if len(spy2.dnd) != 1 || !spy2.dnd[0].Registered || term2.dnd72.drop.registeredMimes != "" {
		t.Fatalf("over-cap finalize events=%v mimes=%q", spy2.dnd, term2.dnd72.drop.registeredMimes)
	}

	// over-cap acceptance chunks skip their append only (kitty dnd.c:623) and m=0 still finalizes the acceptance.
	term3, spy3, _ := dndResetTerm()
	feed(term3, "\x1b]72;t=a\x1b\\")
	feed(term3, "\x1b]72;t=m:o=2:m=1;"+strings.Repeat("x", 1024*1024+1)+"\x1b\\")
	if len(spy3.dnd) != 1 || term3.dnd72.drop.acceptInProgress != true || term3.dnd72.drop.acceptedMimes != "" {
		t.Fatalf("over-cap acceptance chunk: events=%v progress=%v", spy3.dnd, term3.dnd72.drop.acceptInProgress)
	}
	feed(term3, "\x1b]72;t=m:o=2:m=0;\x1b\\")
	if len(spy3.dnd) != 2 || spy3.dnd[1].Kind != DND72EventAcceptance || term3.dnd72.drop.acceptInProgress {
		t.Fatalf("over-cap acceptance finalize events=%v", spy3.dnd)
	}
}

// TestDND72ReregisterClearsDrop: a fresh registration (t=a first chunk) wipes the previous drop session; stale held data must not leak into the new registrant.
func TestDND72ReregisterClearsDrop(t *testing.T) {
	term, _, pty := dndResetTerm()
	feed(term, "\x1b]72;t=a\x1b\\")
	term.DragDrop(DND72MoveEvent{CellX: 1, CellY: 1, PixelX: 0, PixelY: 0, Operations: 1}, []DND72Item{{Mime: "text/plain", Data: "stale"}})
	feed(term, "\x1b]72;t=a;image/png\x1b\\")
	d := &term.dnd72.drop
	if d.dropped || d.hovered || len(d.items) != 0 || d.accepted != nil || d.acceptInProgress || len(d.offered) != 0 || d.acceptedMimes != "" {
		t.Fatalf("stale drop session survived re-registration: %+v", d)
	}
	// the stale item is no longer servable and the new mime list carried.
	pty.Reset()
	feed(term, "\x1b]72;t=r:x=1\x1b\\")
	if !strings.Contains(pty.String(), "t=R:x=1:m=0;ENOENT") {
		t.Fatalf("stale item served: %q", pty.String())
	}
	if !strings.Contains(term.dnd72.drop.registeredMimes, "image/png") {
		t.Fatalf("re-register mime list %q", term.dnd72.drop.registeredMimes)
	}
	// a mid-list continuation chunk never re-clears the session.
	feed(term, "\x1b]72;t=a:m=1;text/\x1b\\"+"\x1b]72;m=0\x1b\\")
	if !strings.Contains(term.dnd72.drop.registeredMimes, "text/") {
		t.Fatalf("continuation chunk lost: %q", term.dnd72.drop.registeredMimes)
	}
}

// TestDND72HostArmsEchoTerminator: the host-initiated t=m/t=M sends and the leave event ride the registration frame's terminator, not a fixed ST.
func TestDND72HostArmsEchoTerminator(t *testing.T) {
	term, _, pty := dndResetTerm()
	feed(term, "\x1b]72;t=a\a")
	term.DragMove(DND72MoveEvent{CellX: 1, CellY: 1, PixelX: 10, PixelY: 20, Operations: 1}, []string{"text/plain"})
	if !strings.HasSuffix(pty.String(), ":o=1:m=0;text/plain \a") {
		t.Fatalf("bel move arm %q", pty.String())
	}
	pty.Reset()
	term.DragLeave()
	if pty.String() != "\x1b]72;t=m:x=-1:y=-1\a" {
		t.Fatalf("bel leave arm %q", pty.String())
	}
	// a fresh hover re-enters, then the drop arm rides the same terminator.
	pty.Reset()
	term.DragDrop(DND72MoveEvent{CellX: 1, CellY: 1, PixelX: 10, PixelY: 20, Operations: 1}, []DND72Item{{Mime: "text/plain", Data: "d"}})
	if !strings.HasSuffix(pty.String(), ":o=1:m=0;text/plain \a") {
		t.Fatalf("bel drop arm %q", pty.String())
	}
	// re-registration with ST flips the host arms back.
	feed(term, "\x1b]72;t=a\x1b\\")
	pty.Reset()
	term.DragMove(DND72MoveEvent{CellX: 1, CellY: 1, Operations: 1}, []string{"text/plain"})
	if !strings.HasSuffix(pty.String(), ":o=1:m=0;text/plain \x1b\\") {
		t.Fatalf("st move arm %q", pty.String())
	}
}
