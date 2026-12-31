package crosswords

// Wire-level OSC 5522 tests through OscDispatch; closures invoked by hand.

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// send5522 drives OscDispatch with the params already split on ';'.
func send5522(term *Crosswords, bell bool, parts ...string) {
	params := make([][]byte, 0, len(parts)+1)
	params = append(params, []byte("5522"))
	for _, p := range parts {
		params = append(params, []byte(p))
	}
	term.OscDispatch(params, bell)
}

// new5522Term is a fresh term with the spy delegate and a pty capture.
func new5522Term(t *testing.T) (*Crosswords, *spyDelegate, *bytes.Buffer) {
	t.Helper()
	term := newTerm(4, 20, 0)
	spy := &spyDelegate{}
	term.SetDelegate(spy)
	var pty bytes.Buffer
	term.SetPTYWriter(&pty)
	return term, spy, &pty
}

func TestKittyClip5522WriteRoundTrip(t *testing.T) {
	term, spy, pty := new5522Term(t)

	// Begin write, stream two mimes, alias text; nothing answers pre-commit.
	send5522(term, false, "type=write:id=42")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("Ghost"))
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("ty"))
	send5522(term, false, "type=wdata:mime="+b64s("text/html"), b64s("<b>hi</b>"))
	// Alias "TEXT UTF8_STRING" → text/plain.
	send5522(term, false, "type=walias:mime="+b64s("text/plain"), b64s("TEXT UTF8_STRING"))
	if len(spy.kittyWriteReqs) != 0 || pty.Len() != 0 {
		t.Fatalf("early activity: reqs=%d pty=%q", len(spy.kittyWriteReqs), pty.String())
	}
	// A wdata packet without a mime commits.
	send5522(term, false, "type=wdata")
	if len(spy.kittyWriteReqs) != 1 {
		t.Fatalf("commit did not ask the host: %d", len(spy.kittyWriteReqs))
	}
	req := spy.kittyWriteReqs[0]
	if req.Loc != KittyClipStandard || req.Name != "" {
		t.Errorf("req loc/name = %v/%q", req.Loc, req.Name)
	}
	want := []KittyClipContent{
		{Mime: "text/plain", Data: []byte("Ghostty")},
		{Mime: "text/html", Data: []byte("<b>hi</b>")},
		{Mime: "TEXT", Data: []byte("Ghostty")},
		{Mime: "UTF8_STRING", Data: []byte("Ghostty")},
	}
	if len(req.Contents) != len(want) {
		t.Fatalf("contents = %+v, want %d entries", req.Contents, len(want))
	}
	for i, c := range want {
		if req.Contents[i].Mime != c.Mime || string(req.Contents[i].Data) != string(c.Data) {
			t.Errorf("content[%d] = %s:%q, want %s:%q", i, req.Contents[i].Mime, req.Contents[i].Data, c.Mime, c.Data)
		}
	}
	// The finish closure answers the final packet echoing the opener id.
	spy.kittyWriteFinish(KittyClipStatusDONE)
	if got := pty.String(); got != "\x1b]5522;type=write:status=DONE:id=42\x1b\\" {
		t.Errorf("finish packet = %q", got)
	}
	if term.kittyClip.write != nil {
		t.Error("transaction survived its finish")
	}
}

func TestKittyClip5522WriteStatusMap(t *testing.T) {
	for _, st := range []KittyClipStatus{
		KittyClipStatusDONE,
		KittyClipStatusEPERM,
		KittyClipStatusENOSYS,
		KittyClipStatusEBUSY,
		KittyClipStatusEINVAL,
		KittyClipStatusEIO,
	} {
		term, spy, pty := new5522Term(t)
		// An immediately-committed write with no data is a clear (0 contents).
		send5522(term, false, "type=write")
		pty.Reset()
		send5522(term, false, "type=wdata")
		if len(spy.kittyWriteReqs) != 1 {
			t.Fatalf("%s: no commit ask", st)
		}
		if contents := spy.kittyWriteReqs[0].Contents; len(contents) != 0 {
			t.Errorf("%s: commit carried %+v", st, contents)
		}
		spy.kittyWriteFinish(st)
		want := "\x1b]5522;type=write:status=" + string(st) + "\x1b\\"
		if got := pty.String(); got != want {
			t.Errorf("status %s = %q, want %q", st, got, want)
		}
	}
}

func TestKittyClip5522ReplaceInFlight(t *testing.T) {
	term, spy, pty := new5522Term(t)
	// New write silently replaces in-flight txn; commit echoes new opener.
	send5522(term, false, "type=write:id=1")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("stale"))
	send5522(term, false, "type=write:id=2")
	send5522(term, false, "type=wdata:mime="+b64s("text/html"), b64s("fresh"))
	send5522(term, false, "type=wdata")
	if len(spy.kittyWriteReqs) != 1 {
		t.Fatalf("commit asks = %d", len(spy.kittyWriteReqs))
	}
	if req := spy.kittyWriteReqs[0]; req.Contents[0].Mime != "text/html" || string(req.Contents[0].Data) != "fresh" {
		t.Errorf("replace-in-flight kept stale data: %+v", req.Contents)
	}
	spy.kittyWriteFinish(KittyClipStatusDONE)
	if got := pty.String(); got != "\x1b]5522;type=write:status=DONE:id=2\x1b\\" {
		t.Errorf("finish = %q", got)
	}
}

func TestKittyClip5522CommitWithoutTransactionSilent(t *testing.T) {
	term, spy, pty := new5522Term(t)
	send5522(term, false, "type=wdata")
	send5522(term, false, "type=walias:mime="+b64s("text/plain"), b64s("X"))
	if pty.Len() != 0 || len(spy.kittyWriteReqs) != 0 {
		t.Errorf("commit-without-transaction answered: pty=%q", pty.String())
	}
}

func TestKittyClip5522InvalidStreamAborts(t *testing.T) {
	for _, payload := range []string{"!!!", "SGVs!!!bG8=", "\nZGF0YSB3aXRoIGEgbmV3bGluZQ=="} {
		term, _, pty := new5522Term(t)
		send5522(term, false, "type=write:id=42")
		send5522(term, false, "type=wdata:mime="+b64s("text/plain"), payload)
		if got := pty.String(); got != "\x1b]5522;type=write:status=EINVAL:id=42\x1b\\" {
			t.Errorf("payload %q: pty=%q, want EINVAL finish", payload, got)
		}
		if term.kittyClip.write != nil {
			t.Errorf("payload %q: transaction survived EINVAL", payload)
		}
	}
	// Unpadded stream end fails at COMMIT (last quantum never terminated).
	term, _, pty := new5522Term(t)
	send5522(term, false, "type=write:id=42")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), "SGVsbG8")
	send5522(term, false, "type=wdata")
	if got := pty.String(); got != "\x1b]5522;type=write:status=EINVAL:id=42\x1b\\" {
		t.Errorf("unpadded commit = %q", got)
	}
}

func TestKittyClip5522OverSizeAborts(t *testing.T) {
	term, _, pty := new5522Term(t)
	send5522(term, false, "type=write:id=42")
	w := term.kittyClip.write
	w.maxSize = 4
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("123456"))
	if got := pty.String(); got != "\x1b]5522;type=write:status=EFBIG:id=42\x1b\\" {
		t.Errorf("oversize = %q, want EFBIG", got)
	}
	if term.kittyClip.write != nil {
		t.Error("oversize left the transaction alive")
	}
}

func TestKittyClip5522TerminatorEcho(t *testing.T) {
	term, spy, pty := new5522Term(t)
	send5522(term, true, "type=write:loc=primary")
	send5522(term, true, "type=wdata")
	if len(spy.kittyWriteReqs) != 1 || spy.kittyWriteReqs[0].Loc != KittyClipPrimary {
		t.Fatalf("BEL commit ask wrong: %+v", spy.kittyWriteReqs)
	}
	spy.kittyWriteFinish(KittyClipStatusDONE)
	// Unlike kitty (always ST), response echoes the request terminator.
	if got := pty.String(); got != "\x1b]5522;type=write:status=DONE\x07" {
		t.Errorf("BEL round = %q", got)
	}
}

func TestKittyClip5522InvalidMetadataOnInFlightWrite(t *testing.T) {
	// Metadata-invalid wdata/walias kills the in-flight write with EINVAL.
	term, _, pty := new5522Term(t)
	send5522(term, false, "type=write:id=42")
	send5522(term, false, "type=wdata:mime=!!!", b64s("x"))
	if got := pty.String(); got != "\x1b]5522;type=write:status=EINVAL:id=42\x1b\\" {
		t.Errorf("invalid wdata = %q", got)
	}
	send5522(term, false, "type=write:id=42")
	send5522(term, false, "type=walias:mime="+strings.Repeat("b", 400), "QQ==")
	if got := pty.String(); !strings.HasSuffix(got, ":status=EINVAL:id=42\x1b\\") {
		t.Errorf("invalid walias = %q", got)
	}
	send5522(term, false, "type=write:id=42")
	pty.Reset()
	send5522(term, false, "type=read:mime="+b64s(strings.Repeat("m", 257)), "QQ==")
	if pty.Len() != 0 {
		t.Errorf("invalid read answered: %q", pty.String())
	}
}

func TestKittyClip5522ReadRoundTrip(t *testing.T) {
	term, spy, pty := new5522Term(t)
	// One mime, no listing: OK + DATA + DONE in that shape.
	send5522(term, false, "type=read:id=42", b64s("text/plain"))
	if len(spy.kittyReadReqs) != 1 {
		t.Fatal("read did not ask")
	}
	req := spy.kittyReadReqs[0]
	if len(req.Mimes) != 1 || req.Mimes[0] != "text/plain" || req.List {
		t.Fatalf("req = mimes %q list %v", req.Mimes, req.List)
	}
	spy.kittyReadReply(KittyClipReadReply{
		Contents: []KittyClipContent{{Mime: "text/plain", Data: []byte("hi")}},
	})
	got := pty.String()
	want := "\x1b]5522;type=read:status=OK:id=42\x1b\\" +
		"\x1b]5522;type=read:status=DATA:id=42:mime=" + base64.StdEncoding.EncodeToString([]byte("text/plain")) + ";aGk=\x1b\\" +
		"\x1b]5522;type=read:status=DONE:id=42\x1b\\"
	if got != want {
		t.Errorf("read reply =\n%q\nwant\n%q", got, want)
	}
}

func TestKittyClip5522ReadMimeOrderAndTargets(t *testing.T) {
	term, spy, pty := new5522Term(t)
	// The mime list payload is whitespace separated: two data types + '.'.
	send5522(term, false, "type=read:id=42", b64s("text/html\ntext/plain ."))
	req := spy.kittyReadReqs[0]
	if len(req.Mimes) != 2 || req.Mimes[0] != "text/html" || req.Mimes[1] != "text/plain" || !req.List {
		t.Fatalf("req = mimes %q list %v", req.Mimes, req.List)
	}
	// Served in request order; text/html answers as unavailable.
	spy.kittyReadReply(KittyClipReadReply{
		Contents:  []KittyClipContent{{Mime: "text/plain", Data: []byte("hi")}},
		Available: []string{"text/plain"},
	})
	got := pty.String()
	want := "\x1b]5522;type=read:status=OK:id=42\x1b\\" +
		"\x1b]5522;type=read:status=DATA:id=42:mime=" + base64.StdEncoding.EncodeToString([]byte(".")) + ";" + base64.StdEncoding.EncodeToString([]byte("text/plain\n")) + "\x1b\\" +
		"\x1b]5522;type=read:status=DATA:id=42:mime=" + base64.StdEncoding.EncodeToString([]byte("text/plain")) + ";aGk=\x1b\\" +
		"\x1b]5522;type=read:status=DONE:id=42\x1b\\"
	if got != want {
		t.Errorf("serve order =\n%q\nwant\n%q", got, want)
	}
}

func TestKittyClip5522ReadSilenceAndDenial(t *testing.T) {
	// An undecodable read payload drops without a response…
	term, spy, pty := new5522Term(t)
	send5522(term, false, "type=read", "!!!")
	if len(spy.kittyReadReqs) != 0 || pty.Len() != 0 {
		t.Errorf("bad payload asked: pty=%q", pty.String())
	}
	// …non-UTF-8 mime list ditto…
	send5522(term, false, "type=read", b64s("\xff"))
	if len(spy.kittyReadReqs) != 0 {
		t.Error("non-UTF-8 list asked")
	}
	// …and invalid-value metadata read silent (no error channel).
	send5522(term, false, "type=read:mime=!!!", "QQ==")
	if len(spy.kittyReadReqs) != 0 {
		t.Error("invalid metadata read asked")
	}

	// A host that answers denied gets the EPERM packet (echoing loc+id).
	term, spy, pty = new5522Term(t)
	send5522(term, false, "type=read:id=42:loc=primary", b64s("text/plain"))
	spy.kittyReadReply(KittyClipReadReply{Status: KittyClipStatusEPERM})
	if got := pty.String(); got != "\x1b]5522;type=read:status=EPERM:loc=primary:id=42\x1b\\" {
		t.Errorf("denied read = %q", got)
	}
}

func TestKittyClip5522ReadPrimaryAndListingOnly(t *testing.T) {
	// Listing-only read is prompt-exempt; must not consume one-time grant.
	var g kittyClipGrants
	g.grant("pw", kittyClipGrantRead, true)
	term, spy, pty := new5522Term(t)
	term.kittyClip = kittyClipState{grants: g}
	send5522(term, false, "type=read:id=42:name="+b64s("prog"), b64s("."))
	_ = spy
	if len(spy.kittyReadReqs) != 1 || spy.kittyReadReqs[0].Granted {
		t.Fatalf("listing read should not consume a grant: %+v", spy.kittyReadReqs)
	}
	if !term.kittyClip.grants.use("pw", kittyClipGrantRead) {
		t.Error("listing read burned the one-time grant")
	}
	spy.kittyReadReply(KittyClipReadReply{Contents: nil, Available: nil})
	// pw stays off packets; listing DATA packet alone has no payload section.
	got := pty.String()
	want := "\x1b]5522;type=read:status=OK:id=42\x1b\\" +
		"\x1b]5522;type=read:status=DATA:id=42:mime=Lg==\x1b\\" +
		"\x1b]5522;type=read:status=DONE:id=42\x1b\\"
	if got != want {
		t.Errorf("listing-only =\n%q\nwant\n%q", got, want)
	}
}

// TestKittyClip5522CommitUnmountsTransaction: one commit, one status.
func TestKittyClip5522CommitUnmountsTransaction(t *testing.T) {
	term, spy, pty := new5522Term(t)
	send5522(term, false, "type=write:id=1")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("hi"))
	send5522(term, false, "type=wdata") // commit #1
	send5522(term, false, "type=wdata") // commit #2 — no transaction left
	if len(spy.kittyWriteReqs) != 1 {
		t.Fatalf("commit asks = %d, want 1 (the revived-transaction shape)", len(spy.kittyWriteReqs))
	}

	// Post-commit: data, commit, and metadata-invalid wdata all stay silent.
	pty.Reset()
	send5522(term, false, "type=wdata:mime="+b64s("text/html"), b64s("<b>x</b>"))
	send5522(term, false, "type=wdata")
	send5522(term, false, "type=walias:mime="+b64s("text/plain"), b64s("X"))
	send5522(term, false, "type=wdata:mime=!!!", "")
	if pty.Len() != 0 {
		t.Errorf("post-commit packets answered: %q", pty.String())
	}
	if len(spy.kittyWriteReqs) != 1 {
		t.Errorf("post-commit asks = %d, want 1", len(spy.kittyWriteReqs))
	}
}

// TestKittyClip5522PaddingRestartBounds: in-chunk abort, chunk restart.
func TestKittyClip5522PaddingRestartBounds(t *testing.T) {
	term, _, pty := new5522Term(t)
	send5522(term, false, "type=write:id=1")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), "Z29vZA==bW9yZQ==")
	if got := pty.String(); got != "\x1b]5522;type=write:status=EINVAL:id=1\x1b\\" {
		t.Errorf("same-chunk data-after-padding = %q, want EINVAL abort", got)
	}
	if term.kittyClip.write != nil {
		t.Error("same-chunk data-after-padding survived")
	}

	// Cross-chunk restart legal: next chunk carries independent encoding.
	term, spy, pty := new5522Term(t)
	send5522(term, false, "type=write:id=2")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("good"))
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("more"))
	send5522(term, false, "type=wdata")
	if len(spy.kittyWriteReqs) != 1 {
		t.Fatalf("restart commit asks = %d", len(spy.kittyWriteReqs))
	}
	if got := string(spy.kittyWriteReqs[0].Contents[0].Data); got != "goodmore" {
		t.Errorf("restart spool = %q, want goodmore", got)
	}
	spy.kittyWriteFinish(KittyClipStatusDONE)
	if got := pty.String(); got != "\x1b]5522;type=write:status=DONE:id=2\x1b\\" {
		t.Errorf("cross-chunk restart = %q, want DONE", got)
	}
}

func TestKittyClip5522WriteSpoolGrowsGeometrically(t *testing.T) {
	// Growth must stay logarithmic; exact-fit per chunk re-copies spool.
	term, spy, pty := new5522Term(t)
	send5522(term, false, "type=write:id=7")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), b64s("head"))
	const chunks, chunkBytes = 192, 768 // 1024 b64 chars = 768 bytes, no pad
	for range chunks {
		send5522(term, false, "type=wdata:mime="+b64s("text/plain"), strings.Repeat("A", 1024))
	}
	w := term.kittyClip.write
	if w == nil {
		t.Fatal("stream killed the transaction")
	}
	if w.grows < 1 || w.grows > 8 {
		t.Errorf("spool grew %d times for ~%dKB in %dB chunks, want a handful of doublings", w.grows, chunks*chunkBytes>>10, chunkBytes)
	}
	if cap(w.spool) > 2*len(w.spool) {
		t.Errorf("spool cap = %d for %d decoded bytes, want at most doubling headroom", cap(w.spool), len(w.spool))
	}
	// Mime-less wdata commits; multi-chunk spool = one contiguous run.
	send5522(term, false, "type=wdata")
	if len(spy.kittyWriteReqs) != 1 || pty.Len() != 0 {
		t.Fatalf("commit asks = %d, pty = %q", len(spy.kittyWriteReqs), pty.String())
	}
	data := spy.kittyWriteReqs[0].Contents[0].Data
	if len(data) != 4+chunks*chunkBytes {
		t.Fatalf("decoded total = %d, want %d", len(data), 4+chunks*chunkBytes)
	}
	if string(data[:4]) != "head" {
		t.Errorf("prefix = %q, want head", data[:4])
	}
	for _, b := range data[4:] {
		if b != 0 {
			t.Fatalf("decoded payload corrupted by a growth copy")
		}
	}
	spy.kittyWriteFinish(KittyClipStatusDONE)
}

// TestKittyClip5522WriteSpoolNonPow2MaxSize pins clamp grow before EFBIG.
func TestKittyClip5522WriteSpoolNonPow2MaxSize(t *testing.T) {
	term, _, pty := new5522Term(t)
	send5522(term, false, "type=write:id=9")
	w := term.kittyClip.write
	if w == nil {
		t.Fatal("no write transaction")
	}
	w.maxSize = 100<<10 + 7
	for range 160 { // ~120KB decoded, crosses the grant mid-stream
		send5522(term, false, "type=wdata:mime="+b64s("text/plain"), strings.Repeat("A", 1024))
	}
	if w.grows < 1 || w.grows > 8 {
		t.Errorf("spool grew %d times against a non-pow2 maxSize, want a handful", w.grows)
	}
	if got := pty.String(); got != "\x1b]5522;type=write:status=EFBIG:id=9\x1b\\" {
		t.Errorf("over-grant stream = %q, want EFBIG abort", got)
	}
}

func TestKittyClip5522MalformedWDataRepliesOnce(t *testing.T) {
	term, _, pty := new5522Term(t)
	send5522(term, false, "type=write:id=43")
	send5522(term, false, "type=wdata:mime="+b64s("text/plain"), "!!!not-base64!!!")
	if got := pty.String(); got != "\x1b]5522;type=write:status=EINVAL:id=43\x1b\\" {
		t.Fatalf("malformed wdata reply = %q, want a single EINVAL", got)
	}
}
