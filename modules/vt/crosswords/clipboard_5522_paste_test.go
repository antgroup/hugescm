package crosswords

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestKittyClip5522PasteEventPackets(t *testing.T) {
	term, _, pty := new5522Term(t)
	data := []KittyClipContent{
		{Mime: "text/plain", Data: []byte("hi")},
		{Mime: "image/png"},
	}
	got := string(term.PasteEvent(KittyClipStandard, data, "secret"))
	list := base64.StdEncoding.EncodeToString([]byte("text/plain image/png\n"))
	want := "\x1b]5522;type=read:status=OK:pw=c2VjcmV0\x1b\\" +
		"\x1b]5522;type=read:status=DATA:mime=Lg==:pw=c2VjcmV0;" + list + "\x1b\\" +
		"\x1b]5522;type=read:status=DONE:pw=c2VjcmV0\x1b\\"
	if got != want {
		t.Fatalf("paste packets = %q want %q", got, want)
	}
	if pty.Len() != 0 {
		t.Fatalf("paste event wrote pty directly: %q", pty.String())
	}
}

func TestKittyClip5522PasteEventReadOnceWithoutPrompt(t *testing.T) {
	term, spy, pty := new5522Term(t)
	term.PasteEvent(KittyClipStandard, []KittyClipContent{{Mime: "text/plain", Data: []byte("hi")}}, "secret")
	send5522(term, false, "type=read:pw=c2VjcmV0:name=UGFzdGUgZXZlbnQ=", b64s("text/plain"))
	if len(spy.kittyReadReqs) != 0 {
		t.Fatalf("paste read asked the host: %+v", spy.kittyReadReqs)
	}
	want := "\x1b]5522;type=read:status=OK\x1b\\" +
		"\x1b]5522;type=read:status=DATA:mime=dGV4dC9wbGFpbg==;aGk=\x1b\\" +
		"\x1b]5522;type=read:status=DONE\x1b\\"
	if got := pty.String(); got != want {
		t.Fatalf("paste read reply = %q want %q", got, want)
	}
	// The one-time password is spent.
	pty.Reset()
	send5522(term, false, "type=read:pw=c2VjcmV0:name=UGFzdGUgZXZlbnQ=", b64s("text/plain"))
	if len(spy.kittyReadReqs) != 1 {
		t.Fatalf("spent password did not reach host: %d", len(spy.kittyReadReqs))
	}
}

func TestKittyClip5522PasteEventNeedsNameAndTarget(t *testing.T) {
	term, spy, pty := new5522Term(t)
	term.PasteEvent(KittyClipPrimary, []KittyClipContent{{Mime: "text/plain", Data: []byte("hi")}}, "secret")
	send5522(term, false, "type=read:pw=c2VjcmV0", b64s("text/plain"))
	if len(spy.kittyReadReqs) != 1 {
		t.Fatal("read without name consumed paste")
	}
	pty.Reset()
	send5522(term, false, "type=read:pw=c2VjcmV0:name=UGFzdGUgZXZlbnQ=", b64s("text/plain"))
	if len(spy.kittyReadReqs) != 2 {
		t.Fatal("clipboard read consumed primary paste")
	}
	send5522(term, false, "type=read:loc=primary:pw=c2VjcmV0:name=UGFzdGUgZXZlbnQ=", b64s("text/plain"))
	if len(spy.kittyReadReqs) != 2 {
		t.Fatal("matching primary paste read asked the host")
	}
	if !strings.Contains(pty.String(), "status=OK:loc=primary") {
		t.Fatalf("primary paste reply = %q", pty.String())
	}
}

func TestKittyClip5522PasteEventQueueCapAndReset(t *testing.T) {
	term, spy, _ := new5522Term(t)
	for i, pw := range []string{"p0", "p1", "p2", "p3", "p4"} {
		_ = i
		term.PasteEvent(KittyClipStandard, []KittyClipContent{{Mime: "text/plain", Data: []byte(pw)}}, pw)
	}
	read := func(pw string) {
		t.Helper()
		p := base64.StdEncoding.EncodeToString([]byte(pw))
		send5522(term, false, "type=read:pw="+p+":name=UGFzdGUgZXZlbnQ=", b64s("text/plain"))
	}
	read("p0")
	if len(spy.kittyReadReqs) != 1 {
		t.Fatal("evicted paste still consumed")
	}
	read("p4")
	if len(spy.kittyReadReqs) != 1 {
		t.Fatal("newest paste not consumed")
	}
	term.PasteEvent(KittyClipStandard, []KittyClipContent{{Mime: "text/plain", Data: []byte("x")}}, "keep")
	feed(term, "\x1bc")
	read("keep")
	if len(spy.kittyReadReqs) != 2 {
		t.Fatal("RIS kept unread paste")
	}
}

func TestCommandEndRestoresPasteEvents(t *testing.T) {
	term := newTerm(10, 2, 0)
	feed(term, "\x1b]133;A\x07\x1b]133;B\x07\x1b]133;C\x07")
	feed(term, "\x1b[?5522h")
	if !term.Mode().Has(ModePasteEvents) {
		t.Fatal("?5522h did not set ModePasteEvents")
	}
	feed(term, "\x1b]133;D;137\x07")
	if term.Mode().Has(ModePasteEvents) {
		t.Fatal("command end kept paste events")
	}

	term = newTerm(10, 2, 0)
	feed(term, "\x1b]133;A\x07\x1b[?5522h\x1b]133;B\x07\x1b]133;C\x07")
	feed(term, "\x1b]133;D;0\x07")
	if !term.Mode().Has(ModePasteEvents) {
		t.Fatal("prompt-enabled paste events lost at command end")
	}

	term = newTerm(10, 2, 0)
	feed(term, "\x1b]133;A\x07\x1b]133;B\x07\x1b]133;C\x07")
	feed(term, "\x1b[?5522h")
	feed(term, "\x1b]133;A\x07")
	if term.Mode().Has(ModePasteEvents) {
		t.Fatal("prompt did not restore paste events")
	}
}
