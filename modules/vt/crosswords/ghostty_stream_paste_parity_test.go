package crosswords

// ghostty_stream_paste_parity_test.go — the vt-1.0.0 stream_terminal.zig paste/kitty-clipboard/size-report/enquiry family; lane split and roster in docs/serow-vt-roadmap.md.

import (
	"strings"
	"testing"
)

// Upstream "paste: bracketed paste frames the text" — crosswords only tests the mode 2004 bit and DECRQM; frame wrapping belongs to Surface.
func TestGhosttyStreamPasteBracketedPasteModeArm(t *testing.T) {
	term, pty := newTermW(4, 20, 0)
	feed(term, "\x1b[?2004$p")
	if got := pty.String(); got != "\x1b[?2004;2$y" {
		t.Fatalf("default ?2004$p = %q, want reset", got)
	}
	pty.Reset()
	feed(term, "\x1b[?2004h")
	if !term.Mode().Has(ModeBracketedPaste) {
		t.Fatal("?2004h lost the bracketed-paste bit")
	}
	feed(term, "\x1b[?2004$p")
	if got := pty.String(); got != "\x1b[?2004;1$y" {
		t.Fatalf("armed ?2004$p = %q, want set", got)
	}
	pty.Reset()
	feed(term, "\x1b[?2004l\x1b[?2004$p")
	if got := pty.String(); got != "\x1b[?2004;2$y" {
		t.Fatalf("disarmed ?2004$p = %q, want reset", got)
	}
	if term.Mode().Has(ModeBracketedPaste) {
		t.Fatal("?2004l left the bit set")
	}
}

// Upstream "paste: mode 5522 DECRQM requires clipboard read effect" — basco models mode 5522.
func TestGhosttyStreamPasteKittyPasteModeModeled(t *testing.T) {
	term, pty := newTermW(4, 20, 0)
	feed(term, "\x1b[?5522$p")
	if got := pty.String(); got != "\x1b[?5522;2$y" {
		t.Fatalf("?5522$p = %q, want reset", got)
	}
	pty.Reset()
	feed(term, "\x1b[?5522h\x1b[?5522$p")
	if got := pty.String(); got != "\x1b[?5522;1$y" {
		t.Fatalf("after h ?5522$p = %q, want set", got)
	}
	pty.Reset()
	feed(term, "\x1b[?5522l\x1b[?5522$p")
	if got := pty.String(); got != "\x1b[?5522;2$y" {
		t.Fatalf("after l ?5522$p = %q, want reset", got)
	}
}

// Upstream: "paste: bracketed paste frames the text" (L7355) extra side — frame bytes flowing through the model are drained only; the model produces no frames (Surface generates them).
func TestGhosttyStreamPasteFrameBytesDrainInModel(t *testing.T) {
	term, pty := newTermW(4, 20, 0)
	feed(term, "\x1b[?2004h\x1b[200~he llo\x1b[201~")
	assertRow(t, term, 0, "he llo", "frame markers drained")
	if pty.Len() != 0 {
		t.Fatalf("frame passthrough wrote back: %q", pty.String())
	}
}

// Upstream "kitty clipboard write/read without effect" — NB: basco aborts the write at commit and the denial packet shape differs (tracked in the ledger; the core form is carried by TestKittyClip5522ReadSilenceAndDenial).
func TestGhosttyStreamPasteKittyClipNoEffect(t *testing.T) {
	term, pty := newTermW(4, 20, 0) // default noOpDelegate
	send5522(term, false, "type=write:id=x")
	if pty.Len() != 0 {
		t.Fatalf("begin answered without commit: %q", pty.String())
	}
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("Ghost"))
	send5522(term, false, "type=wdata")
	if got, want := pty.String(), "\x1b]5522;type=write:status=ENOSYS:id=x\x1b\\"; got != want {
		t.Fatalf("no-effect write = %q, want %q", got, want)
	}
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("more"))
	send5522(term, false, "type=wdata")
	if got := pty.String(); strings.Count(got, "\x1b]5522;") != 1 {
		t.Fatalf("post-abort packets answered: %q", got)
	}

	term2, pty2 := newTermW(4, 20, 0)
	send5522(term2, false, "type=read:id=*4 2*", b64s("text/plain")) // id sanitization
	if got, want := pty2.String(), "\x1b]5522;type=read:status=EPERM:id=42\x1b\\"; got != want {
		t.Fatalf("no-effect read = %q, want %q", got, want)
	}
	send5522(term2, true, "type=read") // no payload = empty mime list, still answered
	if got, want := pty2.String(), "\x1b]5522;type=read:status=EPERM:id=42\x1b\\\x1b]5522;type=read:status=EPERM\x07"; got != want {
		t.Fatalf("empty read = %q, want %q", got, want)
	}
	send5522(term2, false, "type=read", "!!!") // an unparseable payload stays silent
	if got := pty2.String(); strings.Count(got, "\x1b]5522;") != 2 {
		t.Fatalf("bad payload answered: %q", got)
	}
}

// Upstream "kitty clipboard read result maps to response status" — ENOSYS/EBUSY/EIO echo the id in a single packet.
func TestGhosttyStreamPasteKittyClipReadStatusMap(t *testing.T) {
	for _, st := range []KittyClipStatus{KittyClipStatusENOSYS, KittyClipStatusEBUSY, KittyClipStatusEIO} {
		term, spy, pty := new5522Term(t)
		send5522(term, false, "type=read:id=r", b64s("text/plain"))
		spy.kittyReadReply(KittyClipReadReply{Status: st})
		if got, want := pty.String(), "\x1b]5522;type=read:status="+string(st)+":id=r\x1b\\"; got != want {
			t.Fatalf("status %s = %q, want %q", st, got, want)
		}
	}
}

// Upstream "kitty clipboard read caps requested types" — excess mimes are dropped on the request side, the listing flag counted separately.
func TestGhosttyStreamPasteKittyClipReadCaps(t *testing.T) {
	term, spy, _ := new5522Term(t)
	send5522(term, false, "type=read", b64s("a/0 a/1 a/2 a/3 a/4 a/5 ."))
	if len(spy.kittyReadReqs) != 1 {
		t.Fatalf("read asks = %d", len(spy.kittyReadReqs))
	}
	req := spy.kittyReadReqs[0]
	if len(req.Mimes) != 4 || req.Mimes[0] != "a/0" || req.Mimes[3] != "a/3" || !req.List {
		t.Fatalf("capped read = mimes %q list %v", req.Mimes, req.List)
	}
}

// Upstream "kitty clipboard read password grants" — pw requires name; Remember forges a session grant; the grant is advisory only.
func TestGhosttyStreamPasteKittyClipReadGrants(t *testing.T) {
	term, spy, pty := new5522Term(t)
	pw := "type=read:pw=" + b64s("secret") + ":name=" + b64s("app")
	send5522(term, false, pw, b64s("text/plain"))
	if req := spy.kittyReadReqs[0]; req.Granted {
		t.Fatal("unstored pw granted")
	}
	spy.kittyReadReply(KittyClipReadReply{Remember: true}) // forges a session grant
	send5522(term, false, pw, b64s("text/plain"))
	if !spy.kittyReadReqs[1].Granted {
		t.Fatal("remembered pw not granted")
	}
	send5522(term, false, "type=read:pw="+b64s("other")+":name="+b64s("app"), b64s("text/plain"))
	if spy.kittyReadReqs[2].Granted {
		t.Fatal("foreign pw granted")
	}
	send5522(term, false, "type=read:pw="+b64s("secret"), b64s("text/plain")) // no name means no grant
	if spy.kittyReadReqs[3].Granted {
		t.Fatal("nameless pw granted")
	}
	send5522(term, false, "type=read:id=d:pw="+b64s("secret")+":name="+b64s("app"), b64s("text/plain"))
	spy.kittyReadReply(KittyClipReadReply{Status: KittyClipStatusEPERM})
	// The pty accumulates: the remembered read's OK+DONE come first.
	if got, want := pty.String(), "\x1b]5522;type=read:status=OK\x1b\\\x1b]5522;type=read:status=DONE\x1b\\\x1b]5522;type=read:status=EPERM:id=d\x1b\\"; got != want {
		t.Fatalf("advisory grant denied = %q, want %q", got, want)
	}
}

// Upstream: "kitty clipboard read round trip" (L4931) / "paste: mode 5522 reports the selection as primary" (L7673) — loc=primary appears in the OK packet only.
func TestGhosttyStreamPasteKittyClipReadPrimaryOKOnly(t *testing.T) {
	term, spy, pty := new5522Term(t)
	send5522(term, false, "type=read:loc=primary:id=r1", b64s("text/plain"))
	spy.kittyReadReply(KittyClipReadReply{Contents: []KittyClipContent{{Mime: "text/plain", Data: []byte("hi")}}})
	want := "\x1b]5522;type=read:status=OK:loc=primary:id=r1\x1b\\" +
		"\x1b]5522;type=read:status=DATA:id=r1:mime=" + b64s("text/plain") + ";aGk=\x1b\\" +
		"\x1b]5522;type=read:status=DONE:id=r1\x1b\\"
	if got := pty.String(); got != want {
		t.Fatalf("primary read =\n%q\nwant\n%q", got, want)
	}
	if n := strings.Count(pty.String(), "loc=primary"); n != 1 {
		t.Fatalf("loc=primary appeared %d times, want OK-packet only", n)
	}
}

// Upstream: "kitty clipboard invalid read text does not abort a write" (L5339) + "kitty clipboard invalid write packets abort with EINVAL" (L5294, the targetless-mime arm).
func TestGhosttyStreamPasteKittyClipInvalidReadKeepsWrite(t *testing.T) {
	term, spy, pty := new5522Term(t)
	send5522(term, false, "type=write:id=w")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("Ghost"))
	send5522(term, false, "type=read", "/w==") // a non-UTF-8 read payload stays silent
	if len(spy.kittyReadReqs) != 0 {
		t.Fatal("invalid read payload asked the host")
	}
	send5522(term, false, "type=wdata")
	if len(spy.kittyWriteReqs) != 1 {
		t.Fatalf("write asks = %d, want 1", len(spy.kittyWriteReqs))
	}
	spy.kittyWriteFinish(KittyClipStatusDONE)
	if got, want := pty.String(), "\x1b]5522;type=write:status=DONE:id=w\x1b\\"; got != want {
		t.Fatalf("write survived bad read = %q, want %q", got, want)
	}

	send5522(term, false, "type=write:id=w")
	send5522(term, false, "type=walias", b64s("TEXT")) // targetless mime → EINVAL
	if got, want := pty.String(), "\x1b]5522;type=write:status=DONE:id=w\x1b\\\x1b]5522;type=write:status=EINVAL:id=w\x1b\\"; got != want {
		t.Fatalf("targetless alias = %q, want EINVAL", got)
	}
	send5522(term, false, "type=wdata") // the transaction is already dead
	if n := strings.Count(pty.String(), "\x1b]5522;"); n != 2 {
		t.Fatalf("post-EINVAL commit answered: %d packets", n)
	}
}

// Upstream "kitty clipboard without write_pty still commits writes" — NB: basco still asks the delegate without a writer (tracked in the ledger).
func TestGhosttyStreamPasteKittyClipWriteWithoutPTY(t *testing.T) {
	term := newTerm(4, 20, 0)
	spy := &spyDelegate{}
	term.SetDelegate(spy)
	send5522(term, false, "type=write")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("Ghost"))
	send5522(term, false, "type=wdata")
	if len(spy.kittyWriteReqs) != 1 {
		t.Fatalf("commit asks = %d, want 1", len(spy.kittyWriteReqs))
	}
	if c := spy.kittyWriteReqs[0].Contents; len(c) != 1 || string(c[0].Data) != "Ghost" {
		t.Fatalf("commit contents = %+v", c)
	}
	send5522(term, false, "type=read")
	if len(spy.kittyReadReqs) != 1 {
		t.Fatalf("read asks = %d, want 1", len(spy.kittyReadReqs))
	}
}

// Upstream "full reset drops kitty clipboard grants" — tracked: basco grants survive RIS (not following upstream); this test pins the current behavior.
func TestGhosttyStreamPasteKittyClipGrantsSurviveRIS(t *testing.T) {
	term, spy, _ := new5522Term(t)
	var g kittyClipGrants
	g.grant("otp", kittyClipGrantRead, true)
	term.kittyClip = kittyClipState{grants: g}
	feed(term, "\x1bc") // RIS
	pw := "type=read:pw=" + b64s("otp") + ":name=" + b64s("app")
	send5522(term, false, pw, b64s("text/plain"))
	if !spy.kittyReadReqs[0].Granted {
		t.Fatal("one-time grant did not survive RIS (basco's current behavior)")
	}
	send5522(term, false, pw, b64s("text/plain"))
	if spy.kittyReadReqs[1].Granted {
		t.Fatal("one-time grant survived its consume")
	}
}

// Upstream "size report csi_19_t with effect" — NB: basco has no 19 arm and always drains (tracked in the ledger).
func TestGhosttyStreamSizeReport19tNotModeled(t *testing.T) {
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1b[19t")
	if pty.Len() != 0 {
		t.Fatalf("19t answered: %q (basco's current behavior)", pty.String())
	}
}

// Upstream: "mode 2048 enable tolerates missing effects" (L6005) — enable still sets the bit without a write_pty, no crash.
func TestGhosttyStreamSizeReport2048EnableWithoutPtyWriter(t *testing.T) {
	term := newTerm(24, 80, 0) // no pty writer
	feed(term, "\x1b[?2048h")
	if !term.Mode().Has(ModeInBandSizeReports) {
		t.Fatal("2048 enable without a writer lost the mode")
	}
}

// Upstream "enquiry" family — NB: basco has no ENQ seam, \x05 always drains (tracked in the ledger).
func TestGhosttyStreamEnquiryByteDrains(t *testing.T) {
	term, pty := newTermW(4, 20, 0)
	feed(term, "\x05abc")
	if pty.Len() != 0 {
		t.Fatalf("ENQ answered: %q (basco's current behavior)", pty.String())
	}
	assertRow(t, term, 0, "abc", "ENQ drains, printing intact")
}

// Upstream: "device status: color scheme dark" (L6507) / "light" (L6536) / "without callback" (L6565) — the query is not gated on 2031 (composition extra side).
func TestGhosttyStreamColorScheme996Under2031(t *testing.T) {
	term, pty := newTermW(4, 10, 0)
	term.SetColorScheme(true)
	feed(term, "\x1b[?2031h\x1b[?996n")
	if got, want := pty.String(), "\x1b[?997;1n"; got != want {
		t.Fatalf("996n armed = %q, want %q", got, want)
	}
}
