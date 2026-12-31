package crosswords

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

// program_status_test.go locks the OSC 7501 Program Status Protocol (spec docs/serow-vt-roadmap.md). The parser vectors mirror ghostty's src/terminal/osc/parsers/program_status.zig test block (the reference implementation the spec ships against); the store/lifecycle tests pin the terminal half — record replacement, subtree clear, the 256-record LRU, app inheritance, the OSC 133 A prompt drop, and RIS.

// feedStatus feeds one report and returns the LAST fanned snapshot.
func feedStatus(t *testing.T, term *Crosswords, spy *spyDelegate, body string) []ProgramStatusRecord {
	t.Helper()
	feed(term, "\x1b]7501;"+body+"\x07")
	return spy.ps
}

func TestProgramStatusQueryReplies(t *testing.T) {
	// Feature detection echoes the query — the spec's bare `?` plus the states/kinds lists (revision 0.4), under the terminator the query itself used (ghostty replies through the incoming Terminator).
	term, _, pty := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]7501;?\x07")
	if got, want := pty.String(), "\x1b]7501;"+programStatusQueryReply+"\x07"; got != want {
		t.Fatalf("BEL query reply = %q, want %q", got, want)
	}
	pty.Reset()
	feed(term, "\x1b]7501;?\x1b\\")
	if got, want := pty.String(), "\x1b]7501;"+programStatusQueryReply+"\x1b\\"; got != want {
		t.Fatalf("ST query reply = %q, want %q", got, want)
	}
	pty.Reset()
	// The listed vocabulary is ghostty 0.4's ground truth — a new state or kind must land in the spec BEFORE it can appear here.
	if want := "?:states=idle,working,done,blocked,error:kinds=permission,question,auth"; programStatusQueryReply != want {
		t.Fatalf("query reply body = %q, want the spec-exact %q", programStatusQueryReply, want)
	}
	pty.Reset()
	// A near-miss body is NOT the query: no reply, no anything.
	feed(term, "\x1b]7501;;?\x07")
	if got := pty.String(); got != "" {
		t.Fatalf("malformed query body replied %q (must be silence)", got)
	}
}

func TestProgramStatusMinimalReport(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	recs := feedStatus(t, term, spy, "state=idle")
	if len(recs) != 1 {
		t.Fatalf("snapshot = %+v", recs)
	}
	r := recs[0]
	if r.ID != "" || r.State != ProgramStatusIdle {
		t.Fatalf("root record = %+v", r)
	}
	if r.HasKind || r.HasProgress || r.App != "" || r.Title != "" || r.Msg != "" {
		t.Fatalf("minimal report carried extra keys: %+v", r)
	}
}

func TestProgramStatusAllKeys(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	// The spec's terraform example: "Plan" / "Apply 3 to add, 1 to change, 0 to destroy?".
	recs := feedStatus(t, term, spy,
		"state=blocked:kind=permission:progress=42:id=tf/plan:app=terraform"+
			":title=UGxhbg==:msg=QXBwbHkgMyB0byBhZGQsIDEgdG8gY2hhbmdlLCAwIHRvIGRlc3Ryb3k/")
	if len(recs) != 1 {
		t.Fatalf("snapshot = %+v", recs)
	}
	r := recs[0]
	if r.ID != "tf/plan" || r.State != ProgramStatusBlocked {
		t.Fatalf("state/id = %+v", r)
	}
	if !r.HasKind || r.Kind != ProgramKindPermission {
		t.Fatalf("kind = %+v", r)
	}
	if !r.HasProgress || r.Progress != 42 {
		t.Fatalf("progress = %+v", r)
	}
	if r.App != "terraform" || r.AppInherited != "terraform" || r.Title != "Plan" {
		t.Fatalf("app/title = %+v", r)
	}
	if want := "Apply 3 to add, 1 to change, 0 to destroy?"; r.Msg != want {
		t.Fatalf("msg = %q want %q", r.Msg, want)
	}
}

func TestProgramStatusBase64PaddingOptional(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	recs := feedStatus(t, term, spy, "state=done:msg=UGxhbg")
	if recs[0].Msg != "Plan" {
		t.Fatalf("unpadded decode = %+v", recs[0])
	}
	// The name alphabet is ASCII-only: multibyte UTF-8 in an `app` fails the VALUE-alphabet gate first — the pair is skipped (the app reads absent), not a report discard.
	recs = feedStatus(t, term, spy, "state=idle:app=安全")
	if recs[0].App != "" {
		t.Fatalf("multibyte app must read absent: %+v", recs[0])
	}
}

func TestProgramStatusWhitespaceTrimmed(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	recs := feedStatus(t, term, spy, " state = working :\tapp=cargo\t")
	r := recs[0]
	if r.State != ProgramStatusWorking || r.App != "cargo" {
		t.Fatalf("whitespace trim = %+v", r)
	}
}

func TestProgramStatusLastValueWins(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	recs := feedStatus(t, term, spy, "state=idle:app=a:state=done:app=b")
	r := recs[0]
	if r.State != ProgramStatusDone || r.App != "b" {
		t.Fatalf("last wins = %+v", r)
	}
}

func TestProgramStatusMalformedPairsSkipped(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	// Pairs without '=', an empty key, uppercase keys, an app with a byte outside the value alphabet, unknown keys, trailing empty pairs — all skipped; the rest still applies.
	recs := feedStatus(t, term, spy, "garbage:=x:Bad=1:app=b@d:future=yes:state=working:app=ok:::")
	if got := recs[0]; got.State != ProgramStatusWorking || got.App != "ok" {
		t.Fatalf("skip pass = %+v", got)
	}
}

func TestProgramStatusKindProgressStateGated(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	recs := feedStatus(t, term, spy, "state=working:kind=auth:progress=10")
	if recs[0].HasKind {
		t.Fatalf("kind read with working: %+v", recs[0])
	}
	if !recs[0].HasProgress || recs[0].Progress != 10 {
		t.Fatalf("progress must read with working: %+v", recs[0])
	}
	recs = feedStatus(t, term, spy, "state=done:kind=auth:progress=10")
	if recs[0].HasKind || recs[0].HasProgress {
		t.Fatalf("kind/progress must not read with done: %+v", recs[0])
	}
	recs = feedStatus(t, term, spy, "state=blocked:kind=dance")
	if recs[0].HasKind || recs[0].Kind != ProgramKindNone {
		// Unrecognized kind = treated as absent, report still applied.
		t.Fatalf("unknown kind must be absent: %+v", recs[0])
	}
}

func TestProgramStatusProgressRange(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	for _, c := range []struct {
		in       string
		progress uint8
		hasPct   bool
	}{
		{"0", 0, true},
		{"100", 100, true},
		{"007", 7, true},
		{"101", 0, false},
		{"256", 0, false},
		{"99999999999999999999", 0, false},
		{"-1", 0, false},
		{"+1", 0, false},
		{"4.5", 0, false},
		{"1_0", 0, false},
		{"", 0, false},
	} {
		recs := feedStatus(t, term, spy, "state=working:progress="+c.in)
		if recs[0].HasProgress != c.hasPct {
			t.Fatalf("progress %q: has=%v want %v", c.in, recs[0].HasProgress, c.hasPct)
		}
		if c.hasPct && recs[0].Progress != c.progress {
			t.Fatalf("progress %q = %d want %d", c.in, recs[0].Progress, c.progress)
		}
	}
}

func TestProgramStatusProgressLastValueWins(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	// The last repeat wins even when it is unusable: the key then reads absent, not the earlier value.
	for _, body := range []string{
		"state=working:progress=42:progress=junk",
		"state=working:progress=42:progress=101",
		"state=working:progress=42:progress=",
	} {
		recs := feedStatus(t, term, spy, body)
		if recs[0].HasProgress {
			t.Fatalf("%q kept the earlier progress: %+v", body, recs[0])
		}
	}
	recs := feedStatus(t, term, spy, "state=working:progress=junk:progress=7")
	if !recs[0].HasProgress || recs[0].Progress != 7 {
		t.Fatalf("last valid progress lost: %+v", recs[0])
	}
}

func TestProgramStatusInvalidAppIgnored(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	// 'app' may carry ',', '/' and '=' as VALUE bytes; anything outside the NAME alphabet is treated as absent, not a discard.
	recs := feedStatus(t, term, spy, "state=idle:app=a/b")
	if recs[0].App != "" || recs[0].AppInherited != "" {
		t.Fatalf("invalid app must read absent: %+v", recs[0])
	}
}

func TestProgramStatusIDs(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	maxSegment := strings.Repeat("a", maxProgramStatusIDSegment)
	for _, id := range []string{
		"a",
		"build/test",
		"A-Z_0.9+",
		maxSegment,
		"a/b/c/d/e/f/g/h",
	} {
		spy.psCalls = 0
		feedStatus(t, term, spy, "state=clear:id="+id)
		if spy.psCalls != 1 {
			t.Fatalf("report with valid id %q was discarded", id)
		}
	}
	// An invalid id discards the WHOLE report — it must never fall back to the root record (a state=clear would then wipe it). Value-alphabet violations ride the same path: the id grammar judges the raw value BEFORE the alphabet gate (ghostty 8c425a7bd), so an over-alphabet id discards instead of skipping to an absent-id root.
	for _, id := range []string{
		"",
		"/",
		"a/",
		"/a",
		"a//b",
		"a,b",
		"a=b",
		"a b",
		"a!",
		"测试",
		maxSegment + "a",
		"a/b/c/d/e/f/g/h/i",
		strings.Repeat("a", 33), // one segment of 33 bytes (> 32 segment cap)
		strings.Repeat("a", 31) + "/" + strings.Repeat("a", 31) + "/" +
			strings.Repeat("a", 31) + "/" + strings.Repeat("a", 31) + "/a",
	} {
		spy.psCalls = 0
		feedStatus(t, term, spy, "state=clear:id="+id)
		if spy.psCalls != 0 {
			t.Fatalf("report with invalid id %q applied", id)
		}
	}
}

func TestProgramStatusTextSafety(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	for _, body := range []string{
		"state=done:msg=a",    // not base64
		"state=done:msg=QQ=",  // broken padding
		"state=done:title=a",  // not base64
		"state=done:msg=YQpi", // "a\nb" — a C0 control
		"state=done:msg=wps=", // "\x9b" — a C1 control
		"state=done:msg=/w==", // invalid UTF-8
	} {
		spy.psCalls = 0
		feedStatus(t, term, spy, body)
		if spy.psCalls != 0 {
			t.Fatalf("unsafe text %q applied", body)
		}
	}
	// Unicode is fine.
	recs := feedStatus(t, term, spy, "state=done:msg=5a6J5YWo")
	if recs[0].Msg != "安全" {
		t.Fatalf("unicode msg = %q", recs[0].Msg)
	}
}

func TestProgramStatusEmptyTextAbsent(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	recs := feedStatus(t, term, spy, "state=done:msg=:title=")
	if recs[0].Msg != "" || recs[0].Title != "" {
		t.Fatalf("empty text must read absent: %+v", recs[0])
	}
}

func TestProgramStatusDiscardedReports(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	// At-limit encodings: "QUFB" → "AAA" and "QUE" → "AA"; fill counts the whole sequence through BEL.
	titleAtLimit := strings.Repeat("QUFB", maxProgramStatusTitleEncoded/4)
	msgAtLimit := strings.Repeat("QUFB", maxProgramStatusMsg/3) + "QUE"
	fill := maxProgramStatusSequence - len("\x1b]7501;state=idle:") - len("\x07")

	cases := []struct {
		body    string
		applies bool
	}{
		// A missing or unknown state.
		{"", false},
		{"app=cargo", false},
		{"state=sleeping", false},
		{"state=", false},
		{"state=IDLE", false},
		// A key that is too long, even one we don't know.
		{"state=idle:" + strings.Repeat("a", maxProgramStatusKey) + "=1", true},
		{"state=idle:" + strings.Repeat("a", maxProgramStatusKey+1) + "=1", false},
		// An app that is too long, even if a later pair replaces it.
		{"state=idle:app=" + strings.Repeat("a", maxProgramStatusApp+1), false},
		{"state=idle:app=" + strings.Repeat("a", maxProgramStatusApp+1) + ":app=ok", false},
		// Text at its limits and one step over.
		{"state=idle:title=" + titleAtLimit, true},
		{"state=idle:title=" + titleAtLimit + "QUFB", false},
		{"state=idle:msg=" + msgAtLimit, true},
		{"state=idle:msg=" + strings.Repeat("QUFB", maxProgramStatusMsg/3+1), false},
		// The whole sequence, including the terminator.
		{"state=idle:" + strings.Repeat("x", fill), true},
		{"state=idle:" + strings.Repeat("x", fill+1), false},
	}
	for _, c := range cases {
		spy.psCalls = 0
		feedStatus(t, term, spy, c.body)
		if (spy.psCalls > 0) != c.applies {
			t.Fatalf("body %q...: applied=%v want %v",
				c.body[:min(40, len(c.body))], spy.psCalls > 0, c.applies)
		}
	}
}

func TestProgramStatusSequenceLimitPerTerminator(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	body := func(termLen int) string {
		return "state=idle:" + strings.Repeat("x",
			maxProgramStatusSequence-programStatusFrame-termLen-len("state=idle:"))
	}
	// The 4096 cap counts the terminator that actually arrived: BEL (1) and ST (2) both fit a full-size report.
	for _, c := range []struct {
		name string
		seq  string
	}{
		{"bel", "\x1b]7501;" + body(1) + "\x07"},
		{"st", "\x1b]7501;" + body(2) + "\x1b\\"},
	} {
		spy.psCalls = 0
		feed(term, c.seq)
		if spy.psCalls != 1 {
			t.Fatalf("%s: report of exactly %d bytes was discarded", c.name, maxProgramStatusSequence)
		}
	}
	spy.psCalls = 0
	feed(term, "\x1b]7501;"+body(1)+"x\x07")
	if spy.psCalls != 0 {
		t.Fatalf("report over %d bytes was applied", maxProgramStatusSequence)
	}
}

func TestProgramStatusReplacesRecordCompletely(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feedStatus(t, term, spy, "state=working:app=brew:msg="+b64(t, "Installing updates"))
	feedStatus(t, term, spy, "state=done:msg="+b64(t, "Upgraded 12 packages"))
	r := spy.ps[0]
	// A key missing from the report is missing from the record — `app` included, even though the previous report carried it.
	if r.App != "" || r.AppInherited != "" {
		t.Fatalf("stale app survived the replace: %+v", r)
	}
	if r.State != ProgramStatusDone || r.Msg != "Upgraded 12 packages" {
		t.Fatalf("replace = %+v", r)
	}
	// ...and the record survives the shell prompt that follows.
	feed(term, "\x1b]133;A\x07")
	if len(spy.ps) != 1 || spy.ps[0].State != ProgramStatusDone {
		t.Fatalf("done must survive the prompt: %+v", spy.ps)
	}
}

// b64 encodes a body value the way the spec's examples do (standard base64 of UTF-8 text).
func b64(t *testing.T, s string) string {
	t.Helper()
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func TestProgramStatusClearSubtree(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feedStatus(t, term, spy, "state=working:app=deploy")
	feedStatus(t, term, spy, "state=working:id=us-east:title=VVMgRWFzdA==")
	feedStatus(t, term, spy, "state=working:id=eu-west")
	if got := len(spy.ps); got != 3 {
		t.Fatalf("records = %d want 3", got)
	}
	feedStatus(t, term, spy, "state=clear:id=us-east")
	if got := len(spy.ps); got != 2 {
		t.Fatalf("after subtree clear = %d want 2", got)
	}
	for _, r := range spy.ps {
		if strings.HasPrefix(r.ID, "us-east") {
			t.Fatalf("subtree survivor: %+v", r)
		}
	}
	// The root record: a clear with no id removes everything.
	feedStatus(t, term, spy, "state=clear")
	if len(spy.ps) != 0 {
		t.Fatalf("root clear left %+v", spy.ps)
	}
	// Clearing an id that does not exist changes nothing.
	feedStatus(t, term, spy, "state=working:id=keep")
	feedStatus(t, term, spy, "state=clear:id=ghost")
	if len(spy.ps) != 1 || spy.ps[0].ID != "keep" {
		t.Fatalf("clear of a missing id disturbed %+v", spy.ps)
	}
	// A malformed clear id discards the report wholesale — it must NOT fall back to the root clear.
	feedStatus(t, term, spy, "state=clear:id=math//b")
	if len(spy.ps) != 1 || spy.ps[0].ID != "keep" {
		t.Fatalf("malformed clear id wiped records: %+v", spy.ps)
	}
	// The free-text limits judge the RAW value too (ghostty 8c425a7bd): an over-limit app carrying a disallowed byte discards the whole report instead of skipping the pair.
	spy.psCalls = 0
	feedStatus(t, term, spy, "state=working:id=keep:app=x"+strings.Repeat("y", maxProgramStatusApp)+"@")
	if len(spy.ps) != 1 || spy.ps[0].ID != "keep" {
		t.Fatalf("over-limit app with a disallowed byte sneaked past its own limit: %+v", spy.ps)
	}
	// An over-alphabet value UNDER its limit still rides the per-pair skip (the alphabet grace is untouched for keys without a grammar): the report still applies, the skipped pair just never lands.
	feedStatus(t, term, spy, "state=working:id=keep:app=z@")
	if len(spy.ps) != 1 || spy.ps[0].ID != "keep" {
		t.Fatalf("under-limit over-alphabet app must skip the pair, not discard the report: %+v", spy.ps)
	}
}

func TestProgramStatusAppInheritance(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feedStatus(t, term, spy, "state=working:app=deploy:msg="+b64(t, "Deploying v2.4.1"))
	feedStatus(t, term, spy, "state=working:id=us-east")
	feedStatus(t, term, spy, "state=working:id=build/test")
	for _, r := range spy.ps {
		if r.AppInherited != "deploy" {
			t.Fatalf("inheritance: %+v", r)
		}
	}
	if spy.ps[0].App != "deploy" || spy.ps[0].App != spy.ps[0].AppInherited {
		t.Fatalf("root own app: %+v", spy.ps[0])
	}
	// The nearest ancestor wins: build (no app) → root's app.
	feedStatus(t, term, spy, "state=working:id=build:app=builder")
	recs := feedStatus(t, term, spy, "state=done:id=build/test")
	lookup := map[string]ProgramStatusRecord{}
	for _, r := range recs {
		lookup[r.ID] = r
	}
	if lookup["build"].App != "builder" || lookup["build/test"].AppInherited != "builder" {
		t.Fatalf("nearest ancestor: build=%+v test=%+v", lookup["build"], lookup["build/test"])
	}
	if lookup[""].AppInherited != "deploy" {
		t.Fatalf("root still its own: %+v", lookup[""])
	}
}

func TestProgramStatusLRUCap(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	for i := range maxProgramStatusRecords {
		feedStatus(t, term, spy, "state=idle:id=r"+strconv.Itoa(i))
	}
	if len(term.programStatusOrder) != maxProgramStatusRecords {
		t.Fatalf("cap fill = %d", len(term.programStatusOrder))
	}
	// One more record: the least recently updated (r0) is evicted.
	feedStatus(t, term, spy, "state=idle:id=r"+strconv.Itoa(maxProgramStatusRecords))
	if _, ok := term.programStatus["r0"]; ok {
		t.Fatal("r0 not evicted past the cap")
	}
	if _, ok := term.programStatus["r"+strconv.Itoa(maxProgramStatusRecords)]; !ok {
		t.Fatal("the new record is missing")
	}
	// Touch r1 (newest again); the next create evicts r2, not r1.
	feedStatus(t, term, spy, "state=idle:id=r1")
	feedStatus(t, term, spy, "state=idle:id=rnew")
	if _, ok := term.programStatus["r1"]; !ok {
		t.Fatal("touched r1 was evicted (LRU not re-armed)")
	}
	if _, ok := term.programStatus["r2"]; ok {
		t.Fatal("r2 stayed although r1 was the LRU hit")
	}
}

func TestProgramStatusPromptDropAndSurvivors(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	// working/blocked/idle MUST drop on the OSC 133 `A` (the new shell prompt); done/error survive.
	feedStatus(t, term, spy, "state=working:id=a")
	feedStatus(t, term, spy, "state=blocked:id=b:kind=auth")
	feedStatus(t, term, spy, "state=done:id=c:msg="+b64(t, "Healthy"))
	feedStatus(t, term, spy, "state=error:id=d")
	feedStatus(t, term, spy, "state=idle:id=e")
	spy.psCalls = 0
	feed(term, "\x1b]133;A\x07")
	if got := len(spy.ps); got != 2 {
		t.Fatalf("prompt tick left %d records: %+v", got, spy.ps)
	}
	for _, r := range spy.ps {
		if r.State != ProgramStatusDone && r.State != ProgramStatusError {
			t.Fatalf("transient survived the prompt: %+v", r)
		}
	}
	// No records to drop → the tick stays quiet (a prompt fires per command).
	spy.psCalls = 0
	feed(term, "\x1b]133;A\x07")
	if spy.psCalls != 0 {
		t.Fatal("a no-op prompt tick fanned out")
	}
}

func TestProgramStatusFullResetDropsAll(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feedStatus(t, term, spy, "state=working:app=brew")
	feedStatus(t, term, spy, "state=done:id=x")
	// RIS (`ESC c`) removes every record…
	feed(term, "\x1bc")
	if len(spy.ps) != 0 {
		t.Fatalf("RIS left %+v", spy.ps)
	}
	// …but not the OSC 9;4 seam (the protocols stay separate — a program may use both; nothing maps 9;4 onto a record).
	feed(term, "\x1b]9;4;1;50\x07")
	if !spy.prog {
		t.Fatal("OSC 9;4 lost after a 7501 session")
	}
	// …and a soft reset must NOT clear: DECSTR keeps records.
	spy.psCalls = 0
	feed(term, "\x1b]7501;state=idle:id=keep\x07")
	feed(term, "\x1b[!p")
	if len(spy.ps) != 1 || spy.ps[0].ID != "keep" {
		t.Fatalf("DECSTR disturbed the records: %+v", spy.ps)
	}
}

func TestProgramStatusModelTokensAndSanitize(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	recs := feedStatus(t, term, spy, "state=working:app=omp:model=anthropic/claude-opus-4.5:tokens=182000")
	if len(recs) != 1 || recs[0].Model != "anthropic/claude-opus-4.5" || recs[0].Tokens != 182000 || !recs[0].HasTokens {
		t.Fatalf("model/tokens = %+v", recs)
	}
	term, spy, _ = newSpyTerm(1, 4, 0)
	recs = feedStatus(t, term, spy, "state=idle:id=a:model=gpt-5:tokens=42")
	if recs[0].Model != "gpt-5" || recs[0].HasTokens {
		t.Fatalf("idle tokens = %+v", recs[0])
	}
	term, spy, _ = newSpyTerm(1, 4, 0)
	recs = feedStatus(t, term, spy, "state=done:id=b:tokens=99")
	if !recs[0].HasTokens || recs[0].Tokens != 99 {
		t.Fatalf("done tokens = %+v", recs[0])
	}
	term, spy, _ = newSpyTerm(1, 4, 0)
	recs = feedStatus(t, term, spy, "state=working:model=bad,model:tokens=12x")
	if recs[0].Model != "" || recs[0].HasTokens {
		t.Fatalf("invalid fields kept = %+v", recs[0])
	}
	term, spy, _ = newSpyTerm(1, 4, 0)
	recs = feedStatus(t, term, spy, "state=done:id=z:msg="+b64(t, "ok \u202e\u0074xt.exe \U0001f468\u200d\U0001f4bb"))
	if recs[len(recs)-1].Msg != "ok txt.exe \U0001f468\u200d\U0001f4bb" {
		t.Fatalf("sanitize = %q", recs[len(recs)-1].Msg)
	}
}

func TestProgramStatusExitedKeepsTerminalRecords(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	feedStatus(t, term, spy, "state=working:id=a")
	feedStatus(t, term, spy, "state=idle:id=b")
	feedStatus(t, term, spy, "state=done:id=c")
	feedStatus(t, term, spy, "state=error:id=d")
	spy.psCalls = 0
	term.ProgramExited()
	if len(spy.ps) != 2 {
		t.Fatalf("exited left %+v", spy.ps)
	}
}

func TestProgramStatusCurrent(t *testing.T) {
	recs := []ProgramStatusRecord{
		{ID: "", State: ProgramStatusWorking},
		{ID: "a", State: ProgramStatusError},
	}
	if cur, ok := ProgramStatusCurrent(recs); !ok || cur.ID != "" {
		t.Fatalf("root precedence = %+v", cur)
	}
	recs = []ProgramStatusRecord{
		{ID: "a", State: ProgramStatusWorking},
		{ID: "b", State: ProgramStatusError},
		{ID: "c", State: ProgramStatusDone},
	}
	if cur, ok := ProgramStatusCurrent(recs); !ok || cur.ID != "b" {
		t.Fatalf("child urgency = %+v", cur)
	}
	recs = []ProgramStatusRecord{
		{ID: "a", State: ProgramStatusWorking},
		{ID: "b", State: ProgramStatusWorking},
	}
	if cur, ok := ProgramStatusCurrent(recs); !ok || cur.ID != "b" {
		t.Fatalf("newest tie = %+v", cur)
	}
}
