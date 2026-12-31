package crosswords

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

// program_resume_test.go pins OSC 7577 (spec 0.6): spec mac goldens, reject/ignore vectors, and platform paths.

const resumeTestToken = "dummy-token-replace-me"

// base64Of encodes raw bytes as standard base64.
func base64Of(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

// resumeMac computes the spec's mac over the pre-mac body with the test token.
func resumeMac(pre string) string {
	sum := sha256.Sum256([]byte(pre + ":" + resumeTestToken))
	return hex.EncodeToString(sum[:])
}

// resumeBody appends a correct mac to pre.
func resumeBody(pre string) string {
	return pre + ":mac=" + resumeMac(pre)
}

func TestResumeSpecGoldenReports(t *testing.T) {
	// The spec's four examples — mac values copied verbatim from the document.
	for _, tt := range []struct {
		name string
		body string
	}{
		{"nvim", "pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt:mac=9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b"},
		{"clear", "pid=74877:time=1795543200:clear=1:mac=c30603369f98fef581a4098be889175b0c74f0641e49f8b25f4326cb38f97c93"},
		{"lazygit", "pid=74877:time=1795543200:argv=bGF6eWdpdA==:cwd=L2hvbWUvdXNlci9zcmMvcHJvamVjdA==:mac=35cb909805c380336efd3689a125acc774a9dec8422a1d21492ebec06ca758e1"},
		{"wrapper", "pid=90412:time=1795543200:argv=cmVzdW1lLXdyYXA=,c3No,ZGV2Ym94:mac=e76149d0ba54a83570ffab0583867dacdfa23928ba9d18604f0badea88b62b65"},
	} {
		r := readProgramResume([]byte(tt.body), resumeTestToken, 7+len(tt.body)+2, false)
		if r.Verdict != ProgramResumeAccept {
			t.Fatalf("%s verdict = %v, want accept", tt.name, r.Verdict)
		}
		if r.Report.Time != 1795543200 {
			t.Fatalf("%s time = %d", tt.name, r.Report.Time)
		}
	}
	nvim := readProgramResume([]byte("pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt:mac=9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b"), resumeTestToken, 400, false)
	want := []string{"nvim", "-S", "/home/user/.local/state/nvim/sessions/8f2c1d.vim"}
	if len(nvim.Report.Argv) != 3 || nvim.Report.Argv[0] != want[0] || nvim.Report.Argv[1] != want[1] || nvim.Report.Argv[2] != want[2] {
		t.Fatalf("nvim argv = %q, want %q", nvim.Report.Argv, want)
	}
	clearSpec := readProgramResume([]byte("pid=74877:time=1795543200:clear=1:mac=c30603369f98fef581a4098be889175b0c74f0641e49f8b25f4326cb38f97c93"), resumeTestToken, 100, false)
	if !clearSpec.Report.Clear || clearSpec.Report.Argv != nil || clearSpec.Report.Pid != 74877 {
		t.Fatalf("clear report = %+v", clearSpec.Report)
	}
	lazy := readProgramResume([]byte("pid=74877:time=1795543200:argv=bGF6eWdpdA==:cwd=L2hvbWUvdXNlci9zcmMvcHJvamVjdA==:mac=35cb909805c380336efd3689a125acc774a9dec8422a1d21492ebec06ca758e1"), resumeTestToken, 200, false)
	if got := lazy.Report.Argv; len(got) != 1 || got[0] != "lazygit" || lazy.Report.Cwd != "/home/user/src/project" {
		t.Fatalf("lazygit = %+v", lazy.Report)
	}
}

func TestResumeMacGatesIgnore(t *testing.T) {
	// Every mac-side failure is an unconditional ignore — no verdict upgrade (reject) survives it, so no record may ever change because of it.
	cases := map[string]string{
		"wrong mac": strings.Repeat("0", 64),
	}
	// wrong mac replaces the final 64 hexes with zeros — the spec's exact row.
	wrongMac := "pid=74877:time=1795543200:argv=bnZpbQ==:mac=" + cases["wrong mac"]
	delete(cases, "wrong mac")
	cases["no mac"] = "pid=74877:time=1795543200:argv=bnZpbQ=="
	cases["mac not last"] = "mac=" + resumeMac("pid=74877:time=1795543200:argv=bnZpbQ==") + ":pid=74877:time=1795543200:argv=bnZpbQ=="
	cases["trailing pair"] = resumeBody("pid=74877:time=1795543200:argv=bnZpbQ==") + ":app=x"
	cases["short body"] = "mac=abc"
	cases["empty body"] = ""
	cases["query reserved"] = "?"
	cases["uppercase hex"] = "pid=74877:time=1795543200:argv=bnZpbQ==:mac=" + strings.Repeat("F", 64)
	cases["other token"] = "pid=74877:time=1795543200:argv=bnZpbQ==:mac=" + resumeMac("__unused__")
	for name, body := range cases {
		r := ReadProgramResume([]byte(body), resumeTestToken, 7+len(body)+1)
		if r.Verdict != ProgramResumeIgnore {
			t.Errorf("%s: verdict = %v, want ignore", name, r.Verdict)
		}
	}
	if r := ReadProgramResume([]byte(wrongMac), resumeTestToken, 7+len(wrongMac)+1); r.Verdict != ProgramResumeIgnore {
		t.Errorf("wrong mac: verdict = %v, want ignore", r.Verdict)
	}
	// The other-token case differs only in what it hashes; prove the gate reads the token (fails here, passes under its own token).
	other := "pid=74877:time=1795543200:argv=bnZpbQ=="
	sum := sha256.Sum256([]byte(other + ":another-token"))
	body := other + ":mac=" + hex.EncodeToString(sum[:])
	if ReadProgramResume([]byte(body), resumeTestToken, 200).Verdict != ProgramResumeIgnore {
		t.Error("other token mac accepted under test token")
	}
	if ReadProgramResume([]byte(body), "another-token", 200).Verdict != ProgramResumeAccept {
		t.Error("other token mac rejected under its own token")
	}
}

func TestResumeSpecRejectTable(t *testing.T) {
	// The spec's Invalid reports table: each is rejected AFTER a passing time check, and each names its owner (or no owner at all).
	bigTime := strconv.FormatInt(1<<62, 10)
	cases := map[string]struct {
		pre string
		pid int64
	}{
		"relative first element": {"pid=74877:time=" + bigTime + ":argv=Li9ydW4uc2g=", 74877},
		"argv and clear":         {"pid=74877:time=" + bigTime + ":argv=bnZpbQ==:clear=1", 74877},
		"relative cwd":           {"pid=74877:time=" + bigTime + ":argv=bnZpbQ==:cwd=cHJvamVjdA==", 74877},
		"unknown need":           {"pid=74877:time=" + bigTime + ":argv=bnZpbQ==:need=later", 74877},
		"missing pid":            {"time=" + bigTime + ":argv=bnZpbQ==", 0},
		"unrepresentable pid":    {"pid=" + strings.Repeat("9", 20) + ":time=" + bigTime + ":argv=bnZpbQ==", 0},
		"clear not one":          {"pid=74877:time=" + bigTime + ":clear=2", 74877},
		"no argv no clear":       {"pid=74877:time=" + bigTime, 74877},
		"repeated key":           {"pid=74877:pid=74877:time=" + bigTime + ":clear=1", 74877},
		"malformed pair":         {"pid=74877:time=" + bigTime + ":clear=1:novalue", 74877},
		"empty key":              {"pid=74877:time=" + bigTime + ":clear=1:=x", 74877},
		"uppercase key":          {"pid=74877:time=" + bigTime + ":clear=1:PID=1", 74877},
		"value with space":       {"pid=74877:time=" + bigTime + ":clear=1:app=a b", 74877},
		"mac repeats":            {"pid=74877:time=" + bigTime + ":mac=" + strings.Repeat("a", 64) + ":clear=1", 74877},
	}
	for name, tc := range cases {
		body := resumeBody(tc.pre)
		r := ReadProgramResume([]byte(body), resumeTestToken, 7+len(body)+2)
		if r.Verdict != ProgramResumeReject {
			t.Errorf("%s: verdict = %v, want reject", name, r.Verdict)
		}
		if r.Report.Pid != tc.pid {
			t.Errorf("%s: pid = %d, want %d", name, r.Report.Pid, tc.pid)
		}
		if r.Report.Time == 0 {
			t.Errorf("%s: best-effort time lost", name)
		}
	}
}

func TestResumeTimeSideIgnores(t *testing.T) {
	// no time / malformed time / unrepresentable time: the time check cannot run, so even otherwise-broken reports must IGNORE, not reject.
	for _, pre := range []string{
		"pid=74877:argv=Li9ydW4uc2g=",                                   // reject-shaped but no time
		"pid=74877:time=abc:argv=bnZpbQ==",                              // malformed + reject-shaped
		"pid=74877:time=0" + strings.Repeat("9", 19) + ":argv=bnZpbQ==", // unrepresentable
		"pid=74877:time=0123",                                           // leading zero
	} {
		body := resumeBody(pre)
		r := ReadProgramResume([]byte(body), resumeTestToken, 7+len(body)+2)
		if r.Verdict != ProgramResumeIgnore {
			t.Errorf("%q: verdict = %v, want ignore", pre, r.Verdict)
		}
	}
	// Window helper: both directions sit inside 60s only.
	now := int64(1795543200)
	if !ProgramResumeTimeOK(now-59, now, ProgramResumeWindow) || ProgramResumeTimeOK(now-61, now, ProgramResumeWindow) ||
		!ProgramResumeTimeOK(now+60, now, ProgramResumeWindow) || ProgramResumeTimeOK(now+61, now, ProgramResumeWindow) {
		t.Error("ProgramResumeTimeOK window boundaries wrong")
	}
}

func TestResumeArgvGrammar(t *testing.T) {
	goodTime := "time=1795543200"
	acc := func(argvKey string) ProgramResumeRead {
		pre := "pid=9:" + goodTime + ":" + argvKey
		body := resumeBody(pre)
		return readProgramResume([]byte(body), resumeTestToken, 7+len(body)+1, false)
	}
	if r := acc("argv=,Zg=="); r.Verdict != ProgramResumeReject || r.Report.Argv != nil {
		t.Errorf("empty first element: %+v", r)
	}
	if r := acc("argv=eA=="); r.Verdict != ProgramResumeAccept || r.Report.Argv[0] != "x" {
		t.Errorf("single element: %+v", r)
	}
	if r := acc("argv=Yw==,"); r.Verdict != ProgramResumeAccept || r.Report.Argv[1] != "" {
		t.Errorf("trailing empty element: %+v", r)
	}
	if r := acc("argv=lw=="); r.Verdict != ProgramResumeReject { // "-v" dash-leading
		t.Errorf("dash-leading first: %+v", r)
	}
	if r := acc("argv=Li9ydW4uc2g="); r.Verdict != ProgramResumeReject {
		t.Errorf("./run.sh accepted")
	}
	if r := acc("argv=L3Vzci9iaW4vbnZpbQ=="); r.Verdict != ProgramResumeAccept || r.Report.Argv[0] != "/usr/bin/nvim" {
		t.Errorf("absolute path: %+v", r)
	}
	many := make([]string, maxProgramResumeArgv)
	for i := range many {
		many[i] = "eA==" // one "x" each — 64 elements is exactly at the floor cap
	}
	if r := acc("argv=" + strings.Join(many, ",")); r.Verdict != ProgramResumeAccept {
		t.Errorf("64 elements rejected")
	}
	if r := acc("argv=" + strings.Join(append(many, "eA=="), ",")); r.Verdict != ProgramResumeReject {
		t.Errorf("65 elements accepted")
	}
	// base64 strictness: missing-but-legal padding accepted; wrong amount and non-UTF-8 and embedded controls rejected.
	if r := acc("argv=eA"); r.Verdict != ProgramResumeAccept || r.Report.Argv[0] != "x" {
		t.Errorf("unpadded element: %+v", r)
	}
	if r := acc("argv=YQ="); r.Verdict != ProgramResumeReject {
		t.Errorf("wrong padding accepted")
	}
	if r := acc("argv=" + base64Of("\xff\xfe")); r.Verdict != ProgramResumeReject {
		t.Errorf("non-UTF-8 accepted")
	}
	if r := acc("argv=" + base64Of("\x01x")); r.Verdict != ProgramResumeReject {
		t.Errorf("control char accepted")
	}
	if r := acc("argv=" + base64Of("x\u0085y")); r.Verdict != ProgramResumeReject {
		t.Errorf("C1 char accepted")
	}
}

func TestResumeCwdAndNeed(t *testing.T) {
	goodTime := "time=1795543200"
	acc := func(extraKV string) ProgramResumeRead {
		pre := "pid=9:" + goodTime + ":argv=YQ==" + extraKV
		body := resumeBody(pre)
		return readProgramResume([]byte(body), resumeTestToken, 7+len(body)+1, false)
	}
	if r := acc(""); r.Verdict != ProgramResumeAccept || r.Report.Cwd != "" {
		t.Errorf("absent cwd: %+v", r)
	}
	if r := acc(":cwd=Lw=="); r.Verdict != ProgramResumeAccept || r.Report.Cwd != "/" {
		t.Errorf("root cwd: %+v", r)
	}
	if r := acc(":cwd="); r.Verdict != ProgramResumeReject {
		t.Errorf("empty cwd accepted")
	}
	// need may name implemented keys; unknown and non-alphabet names reject.
	if r := acc(":need=pid,time,mac"); r.Verdict != ProgramResumeAccept {
		t.Errorf("need implemented: %+v", r)
	}
	if r := acc(":need="); r.Verdict != ProgramResumeAccept {
		t.Errorf("empty need: %+v", r)
	}
	if r := acc(":need=later"); r.Verdict != ProgramResumeReject {
		t.Errorf("unknown need accepted")
	}
	if r := acc(":need=pid,,cwd"); r.Verdict != ProgramResumeReject {
		t.Errorf("empty need element accepted")
	}
	if r := acc(":need=PID"); r.Verdict != ProgramResumeReject {
		t.Errorf("uppercase need accepted")
	}
}

// TestResumePathGrammarRev06 pins the 0.6 platform path rules for argv[0] and cwd.
func TestResumePathGrammarRev06(t *testing.T) {
	const goodTime = "time=1795543200"
	readArgv := func(path string, windows bool) ProgramResumeRead {
		pre := "pid=9:" + goodTime + ":argv=" + base64Of(path)
		body := resumeBody(pre)
		return readProgramResume([]byte(body), resumeTestToken, 7+len(body)+2, windows)
	}
	readCwd := func(path string, windows bool) ProgramResumeRead {
		pre := "pid=9:" + goodTime + ":argv=YQ==:cwd=" + base64Of(path)
		body := resumeBody(pre)
		return readProgramResume([]byte(body), resumeTestToken, 7+len(body)+2, windows)
	}

	for _, c := range []struct {
		name    string
		path    string
		windows bool
		accept  bool
	}{
		{"posix absolute", "/usr/bin/nvim", false, true},
		{"posix root", "/", false, true},
		{"posix bare", "nvim", false, true},
		{"posix backslash is a name byte", `foo\bar`, false, true},
		{"posix dot-relative", "./run.sh", false, false},
		{"posix dir-relative", "bin/nvim", false, false},
		{"windows drive backslash", `C:\Users\me\nvim.exe`, true, true},
		{"windows drive slash", "C:/Users/me/nvim.exe", true, true},
		{"windows drive root", "C:/", true, true},
		{"windows unc", `\\server\share\nvim.exe`, true, true},
		{"windows bare", "nvim.exe", true, true},
		{"windows root-of-drive", `\code`, true, false},
		{"windows forward root", "/code", true, false},
		{"windows drive-relative", `C:code`, true, false},
		{"windows file-url", "/C:/Users/me/nvim.exe", true, false},
		{"windows separator name", `dir\nvim`, true, false},
		{"windows empty share", `\\server\`, true, false},
	} {
		t.Run("argv/"+c.name, func(t *testing.T) {
			r := readArgv(c.path, c.windows)
			if got := r.Verdict == ProgramResumeAccept; got != c.accept {
				t.Fatalf("verdict = %v, want accept=%v", r.Verdict, c.accept)
			}
			if c.accept && (len(r.Report.Argv) != 1 || r.Report.Argv[0] != c.path) {
				t.Fatalf("argv = %q, want [%q]", r.Report.Argv, c.path)
			}
		})
	}

	for _, c := range []struct {
		name    string
		path    string
		windows bool
		accept  bool
	}{
		{"posix absolute", "/home/me", false, true},
		{"posix relative", "home/me", false, false},
		{"windows drive backslash", `C:\Users\me`, true, true},
		{"windows drive slash", "C:/Users/me", true, true},
		{"windows unc", `\\server\share\me`, true, true},
		{"windows root-of-drive", `\Users\me`, true, false},
		{"windows forward root", "/Users/me", true, false},
		{"windows drive-relative", `C:Users\me`, true, false},
		{"windows file-url", "/C:/Users/me", true, false},
	} {
		t.Run("cwd/"+c.name, func(t *testing.T) {
			r := readCwd(c.path, c.windows)
			if got := r.Verdict == ProgramResumeAccept; got != c.accept {
				t.Fatalf("verdict = %v, want accept=%v", r.Verdict, c.accept)
			}
			if c.accept && r.Report.Cwd != c.path {
				t.Fatalf("cwd = %q, want %q", r.Report.Cwd, c.path)
			}
		})
	}
}

func TestResumeOverLimitRejects(t *testing.T) {
	// mac-verified but over the enforced 2048: reject (the owner's stale record must drop); verified within the limit: must not be judged on size.
	pairs := make([]string, 0, 64)
	for range 64 {
		pairs = append(pairs, strings.Repeat("Z", 35)) // 40-byte elements after decode? long enough
	}
	pre := "pid=7:time=1795543200:argv=" + "YUFBQUFBQUE," + strings.Join(pairs, ",")
	body := resumeBody(pre)
	seqLen := 7 + len(body) + 2
	if seqLen <= maxProgramResumeSequence {
		t.Fatalf("fixture too short: %d", seqLen)
	}
	if r := ReadProgramResume([]byte(body), resumeTestToken, seqLen); r.Verdict != ProgramResumeReject {
		t.Errorf("over-limit verdict = %v, want reject", r.Verdict)
	}
	// Same shape minus the bulk: must accept on size merits.
	small := resumeBody("pid=7:time=1795543200:argv=YUFBQUFBQUE=")
	if r := ReadProgramResume([]byte(small), resumeTestToken, 7+len(small)+2); r.Verdict != ProgramResumeAccept {
		t.Errorf("fitted report rejected for size: %v", r.Verdict)
	}
}

func TestResumeUnknownKeyIgnoredWithinGrammar(t *testing.T) {
	pre := "pid=7:time=1795543200:argv=bnZpbQ==:later=x_9./+-"
	body := resumeBody(pre)
	if r := ReadProgramResume([]byte(body), resumeTestToken, 7+len(body)+1); r.Verdict != ProgramResumeAccept {
		t.Errorf("unknown key rejected: %v", r.Verdict)
	}
	// But need turns the same unknown key into a reject.
	pre = "pid=7:time=1795543200:argv=bnZpbQ==:later=eA==:need=later"
	body = resumeBody(pre)
	if r := ReadProgramResume([]byte(body), resumeTestToken, 7+len(body)+1); r.Verdict != ProgramResumeReject {
		t.Errorf("need-referenced unknown key ignored: %v", r.Verdict)
	}
}

func TestResumeTerminalLane(t *testing.T) {
	// The crosswords runtime: token seam + clock + monotonic gate + reject fan-out. The monotonic memory records only ACCEPTED times.
	term, spy, _ := newSpyTerm(1, 4, 0)
	now := time.Unix(1795543200, 0)
	term.SetProgramResume(resumeTestToken, func() time.Time { return now })
	pre := "pid=74877:time=1795543200:argv=bnZpbQ=="
	feed(term, "\x1b]7577;"+resumeBody(pre)+"\x07")
	if len(spy.prr) != 1 || spy.prr[0].Verdict != ProgramResumeAccept {
		t.Fatalf("first report: %+v", spy.prr)
	}
	// Earlier time for the same pid: ignored (monotonic gate) — nothing fans.
	feed(term, "\x1b]7577;"+resumeBody("pid=74877:time=1795543199:argv=YQ==")+"\x07")
	if len(spy.prr) != 1 {
		t.Fatalf("earlier report fanned: %+v", spy.prr)
	}
	// Time out of the window either direction: ignored.
	feed(term, "\x1b]7577;"+resumeBody("pid=74877:time=1795543300:argv=YQ==")+"\x07")
	feed(term, "\x1b]7577;"+resumeBody("pid=74877:time=1795543100:argv=YQ==")+"\x07")
	if len(spy.prr) != 1 {
		t.Fatalf("out-of-window fanned: %+v", spy.prr)
	}
	// A different pid accepts freely.
	feed(term, "\x1b]7577;"+resumeBody("pid=99:time=1795543259:argv=YQ==")+"\x07")
	if len(spy.prr) != 2 || spy.prr[1].Verdict != ProgramResumeAccept || spy.prr[1].Report.Pid != 99 {
		t.Fatalf("other pid: %+v", spy.prr)
	}
	// A structural reject fans (records-drop is host policy), and the monotonic memory does NOT advance on it. The time sits inside the window (+60) and ahead of pid 99's last accepted report.
	feed(term, "\x1b]7577;"+resumeBody("pid=99:time=1795543260:argv=Li9ydW4uc2g=")+"\x07")
	if len(spy.prr) != 3 || spy.prr[2].Verdict != ProgramResumeReject {
		t.Fatalf("reject fanned: %+v", spy.prr)
	}
	feed(term, "\x1b]7577;"+resumeBody("pid=99:time=1795543201:argv=YQ==")+"\x07")
	if len(spy.prr) != 3 {
		t.Fatalf("pre-reject time accepted after reject: %+v", spy.prr)
	}
	// Wrong-token reports never reach the delegate at all.
	feed(term, "\x1b]7577;"+resumeBody("pid=1:time=1795543201:argv=YQ==")+"\x1b\\") // good
	stale := "pid=1:time=1795543201:argv=YQ==:mac=" + strings.Repeat("f", 64)
	feed(term, "\x1b]7577;"+stale+"\x07")
	if len(spy.prr) != 4 {
		t.Fatalf("bad mac fanned: %+v", spy.prr)
	}
}

// TestResumeAcceptedMapCapped pins the monotonic-gate memory bound: a chatty token-holder minting distinct pids evicts the oldest accepted slot instead of growing the map without end (pkg/resume holds the same 128 bound).
func TestResumeAcceptedMapCapped(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 4, 0)
	now := time.Unix(1795543200, 0)
	term.SetProgramResume(resumeTestToken, func() time.Time { return now })
	n := maxResumeAcceptedMemory + 5
	for i := 1; i <= n; i++ {
		pre := "pid=" + strconv.Itoa(i) + ":time=1795543200:argv=YQ=="
		feed(term, "\x1b]7577;"+resumeBody(pre)+"\x07")
	}
	if len(spy.prr) != n {
		t.Fatalf("fanned %d reports, want %d", len(spy.prr), n)
	}
	if len(term.resumeAccepted) != maxResumeAcceptedMemory || len(term.resumeQualified) > maxResumeAcceptedMemory+n {
		t.Fatalf("gate map = %d entries (queue %d), want capped at %d", len(term.resumeAccepted), len(term.resumeQualified), maxResumeAcceptedMemory)
	}
	// The oldest slot went: pid 1 evaporated, the newest stays.
	if _, ok := term.resumeAccepted[1]; ok {
		t.Fatal("oldest slot survived")
	}
	if _, ok := term.resumeAccepted[int64(n)]; !ok {
		t.Fatal("newest slot evicted")
	}
}

func TestResumeSeqLenLimitWholeSequence(t *testing.T) {
	// The enforced limit counts the WHOLE sequence — frame + terminator — not just the body; a body near the edge must never spill a reject onto a within-floor report.
	pre := "pid=7:time=1795543200:argv=YQ=="
	body := resumeBody(pre)
	if r := ReadProgramResume([]byte(body), resumeTestToken, maxProgramResumeSequence); r.Verdict != ProgramResumeAccept {
		t.Errorf("seqLen==2048 verdict = %v, want accept", r.Verdict)
	}
	if r := ReadProgramResume([]byte(body), resumeTestToken, maxProgramResumeSequence+1); r.Verdict != ProgramResumeReject {
		t.Errorf("seqLen==2049 verdict = %v, want reject", r.Verdict)
	}
}

// TestResumeOverLimitNeedsUsableTime pins the gate order: the enforced-limit reject is licensed by a PASSED time READ, so it carries Time and names its owner for the drop; an over-limit report whose time cannot even be read is a bare ignore (the lane's clock-window gate voids the rest — spec Records: only a passed time check licenses a reject).
func TestResumeOverLimitNeedsUsableTime(t *testing.T) {
	fresh := resumeBody("pid=7:time=1795543200:argv=YQ==")
	if r := ReadProgramResume([]byte(fresh), resumeTestToken, maxProgramResumeSequence+1); r.Verdict != ProgramResumeReject || r.Report.Pid != 7 || r.Report.Time != 1795543200 {
		t.Fatalf("fresh over-limit = %+v, want reject naming pid 7", r)
	}
	noTime := resumeBody("pid=7:argv=YQ==")
	if r := ReadProgramResume([]byte(noTime), resumeTestToken, maxProgramResumeSequence+1); r.Verdict != ProgramResumeIgnore {
		t.Fatalf("timeless over-limit = %+v, want ignore", r)
	}
}

// resumeScanSink collects one scanner's deliveries.
type resumeScanSink struct {
	bodies []string
	lens   []int
}

func (s *resumeScanSink) deliver(body []byte, seqLen int) {
	s.bodies = append(s.bodies, string(body))
	s.lens = append(s.lens, seqLen)
}

func TestResumeScannerWholeSequences(t *testing.T) {
	var sink resumeScanSink
	var sc ResumeScanner
	body := resumeBody("pid=7:time=1795543200:argv=YQ==")
	for _, frame := range []string{
		"\x1b]7577;" + body + "\x07",
		"\x1b]7577;" + body + "\x1b\\",
	} {
		sc.Feed([]byte(frame), sink.deliver)
	}
	if len(sink.bodies) != 2 || sink.bodies[0] != body || sink.bodies[1] != body {
		t.Fatalf("bodies = %q", sink.bodies)
	}
	if sink.lens[0] != 7+len(body)+1 || sink.lens[1] != 7+len(body)+2 {
		t.Fatalf("seqLens = %v", sink.lens)
	}
}

func TestResumeScannerAcrossBoundaries(t *testing.T) {
	// Byte-at-a-time feeding must land the same single body.
	var sink resumeScanSink
	var sc ResumeScanner
	frame := "\x1b]7577;" + resumeBody("pid=7:time=1795543200:clear=1") + "\x1b\\"
	for i := 0; i < len(frame); i++ {
		sc.Feed([]byte{frame[i]}, sink.deliver)
	}
	if len(sink.bodies) != 1 {
		t.Fatalf("split feed delivered %+v", sink.bodies)
	}
	if !strings.HasSuffix(sink.bodies[0], ":mac="+resumeMac("pid=7:time=1795543200:clear=1")) {
		t.Fatalf("body mismatch %q", sink.bodies[0])
	}
}

func TestResumeScannerSkipAndAbort(t *testing.T) {
	var sink resumeScanSink
	var sc ResumeScanner
	body := resumeBody("pid=7:time=1795543200:argv=YQ==")
	// Other OSCs and a mismatched header are skipped intact; CAN/SUB and an ESC-aborted 7577 deliver nothing; seq state survives it all.
	sc.Feed([]byte("\x1b]7501;state=idle\x07"), sink.deliver)
	sc.Feed([]byte("\x1b]757\x1b]0;title\x07"), sink.deliver)
	sc.Feed([]byte("\x1b]7577;pid=1:time=1:\x18"+"\x1b]7577;"+body+"\x07"), sink.deliver)
	sc.Feed([]byte("\x1b]7577;pid=1\x1b[1m"+"\x1b]7577;"+body+"\x1b\\"), sink.deliver)
	if len(sink.bodies) != 2 || sink.bodies[0] != body || sink.bodies[1] != body {
		t.Fatalf("bodies = %q", sink.bodies)
	}
}

func TestResumeScannerOversizeHeld(t *testing.T) {
	var sink resumeScanSink
	var sc ResumeScanner
	// A body past the hold cap consumes to the terminator but delivers nothing, then the following report flows normally.
	pad := strings.Repeat("Z", maxProgramResumeScan+10)
	sc.Feed([]byte("\x1b]7577;pid=1:"+pad+"\x07"), sink.deliver)
	if len(sink.bodies) != 0 {
		t.Fatalf("oversize delivered %+v", sink.bodies)
	}
	body := resumeBody("pid=7:time=1795543200:argv=YQ==")
	sc.Feed([]byte("\x1b]7577;"+body+"\x07"), sink.deliver)
	if len(sink.bodies) != 1 || sink.bodies[0] != body {
		t.Fatalf("post-oversize delivery = %q", sink.bodies)
	}
}

func TestResumeScannerEscReplay(t *testing.T) {
	// An aborted OSC's ESC reprocesses: ESC-\ inside the aborted prefix terminates the SKIP (no deliver), while a bare ESC reopens a sequence.
	var sink resumeScanSink
	var sc ResumeScanner
	sc.Feed([]byte("\x1b]7577;pid=1\x1b]7577;"), sink.deliver)
	body := resumeBody("pid=7:time=1795543200:argv=YQ==")
	sc.Feed([]byte(body+"\x07"), sink.deliver)
	if len(sink.bodies) != 1 || sink.bodies[0] != body {
		t.Fatalf("bodies = %q", sink.bodies)
	}
}

func FuzzReadProgramResume(f *testing.F) {
	// Seeds: the spec goldens, one reject, one ignore — the fuzzer hunts panics and hangs in the strict walk, not verdicts.
	f.Add([]byte("pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt:mac=9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b"), resumeTestToken)
	f.Add([]byte(resumeBody("pid=7:time=1795543200:clear=1")), resumeTestToken)
	f.Add([]byte("pid=1:time=1"), "tok")
	f.Fuzz(func(t *testing.T, body []byte, token string) {
		if len(token) > 256 {
			return
		}
		_ = ReadProgramResume(body, token, len(body)+9)
	})
}

func FuzzResumeScanner(f *testing.F) {
	f.Add([]byte("\x1b]7577;pid=7:time=1:argv=YQ==:mac=\x07\x1b]0;t\x1b\\hello"))
	f.Fuzz(func(t *testing.T, data []byte) {
		var sc ResumeScanner
		sc.Feed(data, func([]byte, int) {})
	})
}

// TestResumeTimeOverflowSafe pins the window helper against extreme report times: subtraction must never wrap into a passing window.
func TestResumeTimeOverflowSafe(t *testing.T) {
	for _, tc := range []struct {
		report, now int64
		want        bool
	}{
		{math.MaxInt64, -1, false},
		{math.MinInt64, 1, false},
		{math.MinInt64, 0, false},
		{math.MaxInt64, math.MaxInt64 - 10, true},
		{math.MinInt64, math.MinInt64 + 10, true},
		{0, 0, true},
		{100, 40, true},
		{100, 39, false},
	} {
		if got := ProgramResumeTimeOK(tc.report, tc.now, ProgramResumeWindow); got != tc.want {
			t.Errorf("ProgramResumeTimeOK(%d,%d) = %v, want %v", tc.report, tc.now, got, tc.want)
		}
	}
	if ProgramResumeTimeOK(0, 0, -1) {
		t.Error("negative window accepted")
	}
}

// TestResumeQualifiedQueueStaysUnique pins the eviction-order queue: repeated accepts for one pid must not grow it.
func TestResumeQualifiedQueueStaysUnique(t *testing.T) {
	term := New(2, 4, 0, CursorShapeBlock)
	for i := range 1000 {
		term.recordResumeAcceptTimeLocked(7, int64(1795543200+i))
	}
	if len(term.resumeQualified) != 1 || len(term.resumeAccepted) != 1 {
		t.Fatalf("queue=%d map=%d, want 1/1", len(term.resumeQualified), len(term.resumeAccepted))
	}
	for i := int64(1); i <= maxResumeAcceptedMemory+10; i++ {
		term.recordResumeAcceptTimeLocked(100+i, int64(i))
	}
	if len(term.resumeQualified) > maxResumeAcceptedMemory || len(term.resumeAccepted) > maxResumeAcceptedMemory {
		t.Fatalf("queue=%d map=%d, want both <= %d", len(term.resumeQualified), len(term.resumeAccepted), maxResumeAcceptedMemory)
	}
}
