package crosswords

// osc99_test.go — kitty OSC 99 notification tests; the option-semantic table is a port of ghostty's kitty_desktop_notification.zig test set.

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestOSC99OptionsTable ports ghostty's per-option parsing cases.
func TestOSC99OptionsTable(t *testing.T) {
	cases := []struct {
		name string
		meta string
		want osc99Options
	}{
		{name: "empty", meta: "", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title}},
		{name: "d 0", meta: "d=0", want: osc99Options{timeout: -1, sound: "system", focus: true, payload: osc99Title}},
		{name: "d bogus", meta: "d=bobr", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title}},
		{name: "e 1", meta: "e=1", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, encoded: true}},
		{name: "e bogus", meta: "e=bobr", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title}},
		{name: "c 1", meta: "c=0", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title}},
		{name: "c 2", meta: "c=1", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, closeReport: true}},
		{name: "c bogus", meta: "c=bobr", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title}},
		{name: "i single", meta: "i=bobr", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, id: "bobr"}},
		{name: "i repeated first wins", meta: "i=bobr:i=foobar", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, id: "bobr"}},
		{name: "i dotted after unknown key", meta: "invalid=wrong:i=org.ghostty", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, id: "org.ghostty"}},
		{name: "f raw equals", meta: "f=R2hvc3R0eQ==", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, app: "R2hvc3R0eQ=="}},
		{name: "f trimmed", meta: "c=0:f= R2hvc3R0eQ== ", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, app: "R2hvc3R0eQ=="}},
		{name: "n single", meta: "n=R2hvc3R0eQ==", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, icons: []string{"R2hvc3R0eQ=="}}},
		{name: "n multi", meta: "n=R2hvc3R0eQ==:n=R2hvc3R0eQ==", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, icons: []string{"R2hvc3R0eQ==", "R2hvc3R0eQ=="}}},
		{name: "s overrides", meta: "s=R2hvc3R0eQ==", want: osc99Options{timeout: -1, sound: "R2hvc3R0eQ==", done: true, focus: true, payload: osc99Title}},
		{name: "s explicit system then custom keeps system", meta: "s=system:s=custom", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title}},
		{name: "s custom then system keeps custom", meta: "s=custom:s=system", want: osc99Options{timeout: -1, sound: "custom", done: true, focus: true, payload: osc99Title}},
		{name: "t multi trimmed", meta: "t=mail: t = chat : t = alert", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, types: []string{"mail", "chat", "alert"}}},
		{name: "u 0", meta: "u=0", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, urgency: 0}},
		{name: "u 2", meta: "u=2", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, urgency: 2}},
		{name: "u bogus", meta: "u=bobr", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, urgency: 1}},
		{name: "o blank value", meta: "o= ", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title}},
		{name: "o unfocused", meta: "o=unfocused", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, occasion: 2}},
		{name: "o invisible", meta: "o=invisible", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, occasion: 1}},
		{name: "o bogus", meta: "o=bobr", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title}},
		{name: "p alive", meta: "p=alive", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Alive}},
		{name: "p close", meta: "p=close", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Close}},
		{name: "p icon buttons query question", meta: "p=?", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Query}},
		{name: "p literal query unknown", meta: "p=query", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99PayloadUnknown}},
		{name: "p bogus unknown", meta: "p=bobr", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99PayloadUnknown}},
		{name: "w 0", meta: "w=0", want: osc99Options{sound: "system", done: true, focus: true, payload: osc99Title, timeout: 0}},
		{name: "w -1", meta: "w=-1", want: osc99Options{sound: "system", done: true, focus: true, payload: osc99Title, timeout: -1}},
		{name: "w -42 folds to default", meta: "w=-42", want: osc99Options{sound: "system", done: true, focus: true, payload: osc99Title, timeout: -1}},
		{name: "w overflow folds to default", meta: "w=4294967296", want: osc99Options{sound: "system", done: true, focus: true, payload: osc99Title, timeout: -1}},
		{name: "a all combos", meta: "a=report,focus", want: osc99Options{timeout: -1, sound: "system", done: true, focus: true, payload: osc99Title, report: true}},
	}
	for _, c := range cases {
		got := osc99ScanOptions(c.meta)
		if got.id != c.want.id || got.app != c.want.app || got.sound != c.want.sound ||
			got.urgency != c.want.urgency || got.occasion != c.want.occasion ||
			got.timeout != c.want.timeout || got.encoded != c.want.encoded ||
			got.done != c.want.done || got.closeReport != c.want.closeReport ||
			got.focus != c.want.focus || got.report != c.want.report || got.payload != c.want.payload ||
			strings.Join(got.icons, ",") != strings.Join(c.want.icons, ",") ||
			strings.Join(got.types, ",") != strings.Join(c.want.types, ",") {
			t.Fatalf("scan %q = %+v, want %+v", c.meta, got, c.want)
		}
	}
}

// TestOSC99SizeLimits ports ghostty's payload-cap cases; oversize drops the whole frame.
func TestOSC99SizeLimits(t *testing.T) {
	cases := []struct {
		meta   string
		size   int
		accept bool
	}{
		{meta: "", size: osc99MaxPlain, accept: true},
		{meta: "", size: osc99MaxPlain + 1, accept: false},
		{meta: "e=1", size: osc99MaxEncoded, accept: true},
		{meta: "e=1", size: osc99MaxEncoded + 1, accept: false},
	}
	for _, c := range cases {
		term, spy, _ := newSpyTerm(2, 10, 0)
		feed(term, "\x1b]99;"+c.meta+";"+strings.Repeat("a", c.size)+"\x1b\\")
		if len(spy.osc99) > 0 && !c.accept {
			t.Fatalf("meta %q size %d was accepted", c.meta, c.size)
		}
		if len(spy.osc99) == 0 && c.accept {
			t.Fatalf("meta %q size %d was dropped", c.meta, c.size)
		}
	}
}

// TestOSC99Assembly drives the multi-part title/body flow, close, alive and the e= decode arm end to end.
func TestOSC99Assembly(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]99;i=n1:p=title:d=0;T1\x1b\\"+
		"\x1b]99;i=n1:p=body:d=0;B1\x1b\\"+
		"\x1b]99;i=n1:p=body:d=1;B2\x1b\\")
	if len(spy.osc99) != 1 {
		t.Fatalf("flush count %d, want 1", len(spy.osc99))
	}
	if n := spy.osc99[0]; n.ID != "n1" || n.Title != "T1" || n.Body != "B1B2" || n.Close {
		t.Fatalf("assembled %+v", n)
	}
	// title replace: a later title part overwrites and flushes.
	feed(term, "\x1b]99;i=n1:p=title:d=0;T0\x1b\\"+"\x1b]99;i=n1:p=title:d=1;T2\x1b\\")
	if len(spy.osc99) != 2 || spy.osc99[1].Title != "T2" || spy.osc99[1].Body != "" {
		t.Fatalf("title replace got %+v", spy.osc99[1])
	}

	// e=1 decodes the payload before assembly.
	feed(term, "\x1b]99;e=1:d=1:p=body;not+base64!!\x1b\\") // malformed base64 → dropped
	if len(spy.osc99) != 2 {
		t.Fatalf("bad base64 leaked: %+v", spy.osc99)
	}
	feed(term, "\x1b]99;e=1:d=1:p=body;SGVsbG8=\x1b\\")
	if len(spy.osc99) != 3 || spy.osc99[2].Body != "Hello" {
		t.Fatalf("e=1 decode got %+v", spy.osc99[2])
	}

	// close arm; alive and unknown payloads stay silent; the dropped close id frees the slot.
	feed(term, "\x1b]99;i=n1:p=alive:d=0;\x1b\\"+"\x1b]99;i=n1:p=query:d=1;\x1b\\"+
		"\x1b]99;i=n1:p=bogus:d=1;\x1b\\")
	if len(spy.osc99) != 3 {
		t.Fatalf("alive/query/unknown leaked: %+v", spy.osc99)
	}
	feed(term, "\x1b]99;i=n1:p=close\x1b\\")
	if len(spy.osc99) != 4 || !spy.osc99[3].Close || spy.osc99[3].ID != "n1" {
		t.Fatalf("close arm got %+v", spy.osc99[3])
	}
}

// TestOSC99UnsafePayload drops payloads carrying raw DEL/C1 (an ESC is the OSC terminator by construction; ghostty's isSafeUtf8 guards the same set).
func TestOSC99UnsafePayload(t *testing.T) {
	cases := map[string]string{
		"del": "\x1b]99;d=1:p=title;ab\x7fc\x1b\\",
		"c1":  "\x1b]99;d=1:p=title;ab\x9fc\x1b\\",
	}
	for name, frame := range cases {
		term, spy, _ := newSpyTerm(2, 40, 0)
		feed(term, frame)
		if len(spy.osc99) != 0 {
			t.Fatalf("%s leaked an event: %+v", name, spy.osc99)
		}
	}
}

// TestOSC99MetadataMerge: kitty lets metadata ride the first chunk only (notifications.py:360-397) — continuation frames keep earlier scalars, keys present in the frame override, n=/t= concatenate across chunks and a= folds onto the running set.
func TestOSC99MetadataMerge(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]99;i=m1:u=2:f=appx:s=chirp:n=ic1:w=9:o=unfocused:a=report:c=1:p=title:d=0;T\x1b\\"+
		"\x1b]99;i=m1:p=body:d=0;B1\x1b\\"+ // bare continuation keeps every scalar and the action set
		"\x1b]99;i=m1:n=ic2:p=body:d=1;B2\x1b\\") // a late n= concatenates
	if len(spy.osc99) != 1 {
		t.Fatalf("flush count %d: %+v", len(spy.osc99), spy.osc99)
	}
	n := spy.osc99[0]
	if n.Urgency != 2 || n.AppName != "appx" || n.Sound != "chirp" || n.Timeout != 9 ||
		n.Occasion != 2 || !n.Report || !n.Focus || strings.Join(n.Icons, ",") != "ic1,ic2" {
		t.Fatalf("merged metadata %+v", n)
	}

	// a fresh assembly starts from the defaults again; the late chunk's own u= wins while absent keys read defaults.
	feed(term, "\x1b]99;i=m1:u=1:p=title:d=0;T2\x1b\\"+"\x1b]99;i=m1:p=title:d=1;T3\x1b\\")
	if len(spy.osc99) != 2 || spy.osc99[1].Urgency != 1 || spy.osc99[1].Timeout != -1 || spy.osc99[1].AppName != "" {
		t.Fatalf("late override got %+v", spy.osc99[1])
	}
}

// TestOSC99CloseReport: c=1 arms the close report (kitty notifications.py:1010); NotificationClosed writes `99;i=<id>:p=close;` once (empty close payload leaves the trailing ';', :1128) and stays silent for unrequested ids; a=report alone arms only the unbuilt activation seam; id-less notifications reply i=0 (:1009).
func TestOSC99CloseReport(t *testing.T) {
	term, _, pty := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]99;i=r1:c=1:d=1:p=title;Hi\x1b\\")
	term.NotificationClosed("nope")
	if pty.Len() != 0 {
		t.Fatalf("unrequested close report leaked: %q", pty.String())
	}
	term.NotificationClosed("r1")
	if got := pty.String(); got != "\x1b]99;i=r1:p=close;\x1b\\" {
		t.Fatalf("close report = %q", got)
	}
	pty.Reset()
	term.NotificationClosed("r1")
	if pty.Len() != 0 {
		t.Fatalf("duplicate close report: %q", pty.String())
	}
	// a=report alone does not arm the close report (it arms the unbuilt activation seam).
	feed(term, "\x1b]99;i=a1:a=report:d=1:p=title;Hi\x1b\\")
	term.NotificationClosed("a1")
	if pty.Len() != 0 {
		t.Fatalf("a=report-only close report leaked: %q", pty.String())
	}
	// an id-less notification still owes a close report, addressed as i=0.
	feed(term, "\x1b]99;c=1:d=1:p=title;Hi\x1b\\")
	term.NotificationClosed("")
	if got := pty.String(); got != "\x1b]99;i=0:p=close;\x1b\\" {
		t.Fatalf("id-less close report = %q", got)
	}
	// RIS clears owed reports.
	pty.Reset()
	feed(term, "\x1b]99;i=r2:c=1:d=1:p=title;Hi\x1b\\")
	feed(term, "\x1bc")
	term.NotificationClosed("r2")
	if pty.Len() != 0 {
		t.Fatalf("post-RIS close report leaked: %q", pty.String())
	}
}

// TestOSC99PendingCap: d=0 assemblies beyond osc99MaxPending drop their frame instead of growing the map unbounded; RIS and p=close stay the drains.
func TestOSC99PendingCap(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 40, 0)
	for i := range osc99MaxPending {
		feed(term, fmt.Sprintf("\x1b]99;i=n%d:p=title:d=0;T\x1b\\", i))
	}
	if len(term.osc99Pending) != osc99MaxPending {
		t.Fatalf("pending %d, want %d", len(term.osc99Pending), osc99MaxPending)
	}
	feed(term, "\x1b]99;i=overflow:p=title:d=0;T\x1b\\")
	if len(term.osc99Pending) != osc99MaxPending {
		t.Fatalf("cap leaked: %d", len(term.osc99Pending))
	}
	// an existing id still assembles and flushes without taking a new slot.
	feed(term, "\x1b]99;i=n0:p=body:d=1;B\x1b\\")
	if len(term.osc99Pending) != osc99MaxPending-1 {
		t.Fatalf("existing id did not assemble: %d", len(term.osc99Pending))
	}
	if n := spy.osc99[0]; n.ID != "n0" || n.Title != "T" || n.Body != "B" {
		t.Fatalf("assembled %+v", n)
	}
}

// TestOSC99BodyCap: the assembled body rides kitty's limit_size (notifications.py:230, applied per commit at :417-420) — the tail past osc99MaxAssembled truncates away and the assembly keeps filling, no discard-and-restart.
func TestOSC99BodyCap(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]99;i=n1:p=title:d=0;T\x1b\\"+
		"\x1b]99;i=n1:p=body:d=0;"+strings.Repeat("ж", osc99MaxAssembled)+"\x1b\\"+
		"\x1b]99;i=n1:p=body:d=1;tail\x1b\\")
	if len(spy.osc99) != 1 {
		t.Fatalf("flush count %d, want 1", len(spy.osc99))
	}
	n := spy.osc99[0]
	if !utf8.ValidString(n.Body) || utf8.RuneCountInString(n.Body) != osc99MaxAssembled || n.Body != strings.Repeat("ж", osc99MaxAssembled) {
		t.Fatalf("body cap mis-truncated (%d runes): %.40s", utf8.RuneCountInString(n.Body), n.Body)
	}
	if n.Title != "T" {
		t.Fatalf("assembly was discarded and restarted: %+v", n)
	}
	// a fresh id assembles unaffected by the truncated predecessor.
	feed(term, "\x1b]99;i=n2:p=body:d=1;B\x1b\\")
	if len(spy.osc99) != 2 || spy.osc99[1].Body != "B" {
		t.Fatalf("next id got %+v", spy.osc99[1])
	}
}

// TestOSC99UnsafeUtf8: the safe gate rides full RFC 3629 validity (ghostty's gate is std.unicode Utf8View.init): surrogate encodings, overlongs and > U+10FFFF drop the frame.
func TestOSC99UnsafeUtf8(t *testing.T) {
	cases := map[string]string{
		"surrogate-low":  "\xED\xA0\x80",
		"surrogate-high": "\xED\xBF\xBF",
		"beyond-max":     "\xF4\x90\x80\x80",
		"overlong":       "\xC0\xAF",
	}
	for name, enc := range cases {
		term, spy, _ := newSpyTerm(2, 40, 0)
		feed(term, "\x1b]99;d=1:p=title;ab"+enc+"c\x1b\\")
		if len(spy.osc99) != 0 {
			t.Fatalf("%s encoding leaked an event: %+v", name, spy.osc99)
		}
	}
	term, spy, _ := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]99;d=1:p=title;ab😀中\x1b\\")
	if len(spy.osc99) != 1 || spy.osc99[0].Title != "ab😀中" {
		t.Fatalf("valid utf8 dropped: %+v", spy.osc99)
	}
}

// TestOSC99ReportedCap: c=1 mappings beyond osc99MaxReported lose their report (drop new, keep old — the osc99MaxPending policy); NotificationClosed and RIS stay the drains.
func TestOSC99ReportedCap(t *testing.T) {
	term, _, pty := newSpyTerm(2, 40, 0)
	for i := range osc99MaxReported {
		feed(term, fmt.Sprintf("\x1b]99;i=r%d:c=1:d=1:p=title;T\x1b\\", i))
	}
	if len(term.osc99Reported) != osc99MaxReported {
		t.Fatalf("reported %d, want %d", len(term.osc99Reported), osc99MaxReported)
	}
	feed(term, "\x1b]99;i=overflow:c=1:d=1:p=title;T\x1b\\")
	if len(term.osc99Reported) != osc99MaxReported {
		t.Fatalf("cap leaked: %d", len(term.osc99Reported))
	}
	term.NotificationClosed("overflow")
	if pty.Len() != 0 {
		t.Fatalf("over-cap close report leaked: %q", pty.String())
	}
	term.NotificationClosed("r0")
	if pty.String() != "\x1b]99;i=r0:p=close;\x1b\\" {
		t.Fatalf("old id close report = %q", pty.String())
	}
	// RIS clears owed reports.
	pty.Reset()
	feed(term, "\x1bc")
	term.NotificationClosed("r1")
	if pty.Len() != 0 {
		t.Fatalf("post-RIS close report leaked: %q", pty.String())
	}
}

// TestOSC99AccumulatorCaps bounds per-assembly state: oversized metadata drops, repeated d=0 parts cap the assembled text and icon/type lists.
func TestOSC99AccumulatorCaps(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]99;i=big:"+strings.Repeat("k=v:", osc99MaxMeta)+":d=1;T\x1b\\")
	if len(spy.osc99) != 0 {
		t.Fatalf("oversized metadata produced %d events", len(spy.osc99))
	}
	for range 20 {
		feed(term, "\x1b]99;i=cap:p=buttons:d=0;"+strings.Repeat("x", osc99MaxAssembled)+"\x1b\\")
	}
	for range 100 {
		feed(term, "\x1b]99;i=cap:n=ic:t=ty:d=0;\x1b\\")
	}
	feed(term, "\x1b]99;i=cap:d=1;done\x1b\\")
	if len(spy.osc99) != 1 {
		t.Fatalf("events = %d, want 1", len(spy.osc99))
	}
	n := spy.osc99[0]
	if got := utf8.RuneCountInString(strings.Join(n.Buttons, " ")); got > osc99MaxAssembled {
		t.Fatalf("buttons text = %d runes, want <= %d", got, osc99MaxAssembled)
	}
	if len(n.Icons) > osc99MaxList || len(n.Types) > osc99MaxList {
		t.Fatalf("icons/types = %d/%d, want <= %d", len(n.Icons), len(n.Types), osc99MaxList)
	}
}
