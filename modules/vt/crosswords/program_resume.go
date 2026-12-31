package crosswords

// OSC 7577 program resume: parser, mac, validation, and the per-surface seam.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"path"
	"runtime"
	"time"
	"unicode/utf8"
)

// Limits (spec "Limits"): 2048 is the whole-sequence spec floor — the enforced gate never sits below it (MUST NOT ignore/reject anything smaller for size). maxProgramResumeScan is the scanner's hold-bounded cap, deliberately larger, so an over-limit-but-verifiable report REJECTS (dropping its owner's stale record) instead of silently surviving as an unverifiable blob.
const (
	maxProgramResumeSequence = 2048
	maxProgramResumeScan     = 8192
	maxProgramResumeArgv     = 64
	// ProgramResumeWindow is the spec's recommended max clock skew in seconds; a report beyond it in either direction is ignored.
	ProgramResumeWindow = 60
)

// ProgramResumeReport is a validated report's payload. Argv is nil for a clear report; Cwd is "" when absent.
type ProgramResumeReport struct {
	Pid   int64
	Time  int64
	Argv  []string
	Cwd   string
	Clear bool
}

// ProgramResumeVerdict sorts the three spec outcomes. Reject presumes the time checks passed — the caller owes the window+monotonic gate before acting on either Accept or Reject, because a failed time check is a bare Ignore that MUST NOT touch records.
type ProgramResumeVerdict uint8

const (
	ProgramResumeAccept ProgramResumeVerdict = iota
	ProgramResumeReject
	ProgramResumeIgnore
)

// ProgramResumeRead is one report's outcome plus its best-effort payload — pid/time are filled whenever their wire values were usable, so a Reject names its owner for the record drop; an unusable pid leaves Pid 0, which the host reads as "no owner, nothing to remove".
type ProgramResumeRead struct {
	Verdict ProgramResumeVerdict
	Report  ProgramResumeReport
}

// ProgramResumeTimeOK reports whether reportTime sits within window seconds of now, both directions (replay guard and future skew share the window).
func ProgramResumeTimeOK(reportTime, now, window int64) bool {
	if window < 0 {
		return false
	}
	if reportTime >= now {
		return uint64(reportTime-now) <= uint64(window)
	}
	return uint64(now-reportTime) <= uint64(window)
}

// resumeImplemented is the key set this terminal implements; a need= naming a key outside it rejects the report (the future-proofing hook).
var resumeImplemented = map[string]bool{
	"pid": true, "time": true, "argv": true, "cwd": true,
	"clear": true, "need": true, "mac": true,
}

// ReadProgramResume validates one OSC 7577 body. mac is verified before any other judgment; a failure there — or a body that does not END with the mac key — is an unconditional ignore, exactly like a truncated sequence. The time key is the second gate: a missing (spec table: "no time to check"), malformed, or unrepresentable time can never be time-checked, so the report ignores rather than rejects. Everything past both gates parses strictly — one malformed pair, a repeated key, a value off its key's grammar, a decode failure, or an over-limit length rejects the whole report (the host then drops the owner's records — the resume command has changed, keeping the old one would resume the program wrongly). seqLen is the whole wire length including the "\x1b]7577;" frame and terminator; the enforced limit judges the sequence whole.
func ReadProgramResume(body []byte, token string, seqLen int) ProgramResumeRead {
	return readProgramResume(body, token, seqLen, runtime.GOOS == "windows")
}

// readProgramResume is ReadProgramResume with the platform's path grammar injected.
func readProgramResume(body []byte, token string, seqLen int, windows bool) ProgramResumeRead {
	if len(body) == 0 {
		return ProgramResumeRead{Verdict: ProgramResumeIgnore}
	}
	// The final pair must be mac=64 lowercase hex; everything before it is the hashed prefix, byte-exact as sent.
	const tail = len(":mac=") + sha256.Size*2
	if len(body) < tail {
		return ProgramResumeRead{Verdict: ProgramResumeIgnore}
	}
	head := body[:len(body)-tail]
	suffix := body[len(body)-tail:]
	if !bytes.Equal(suffix[:5], []byte(":mac=")) || !isResumeHex(suffix[5:]) {
		return ProgramResumeRead{Verdict: ProgramResumeIgnore}
	}
	if !bytes.Equal(sha256SumResume(head, token), suffix[5:]) {
		return ProgramResumeRead{Verdict: ProgramResumeIgnore}
	}

	// Strict pair parse of the pre-mac body. Unknown keys parse but carry no semantics (protocol extension hatch — unless need names them). A mac sighting here repeats the terminating mac key, which the grammar forbids. The pairs outcome stays grammatical: the time gate below must run before any rejection, because only a passed time check licenses one.
	seenKeys := map[string]bool{}
	var pidVal, timeVal, cwd, clearSeq, need []byte
	var argvElements [][]byte
	pairsOK := true
	for pair := range bytes.SplitSeq(head, []byte(":")) {
		key, value, ok := bytes.Cut(pair, []byte("="))
		if !ok || len(key) == 0 || !isResumeKey(key) || !isResumeValue(value) {
			pairsOK = false
			continue // broken pair: keep walking so the later time gate sees its key
		}
		k := string(key)
		if seenKeys[k] || k == "mac" {
			pairsOK = false
			continue // repeated key: first occurrence keeps its slot
		}
		seenKeys[k] = true
		switch k {
		case "pid":
			pidVal = value
		case "time":
			timeVal = value
		case "argv":
			argvElements = splitResumeElements(value)
		case "cwd":
			cwd = value
		case "clear":
			clearSeq = value
		case "need":
			need = value
		}
	}

	// The time gate runs before ANY rejection (a report can only be rejected once mac and time have both passed): a missing ("no time to check"), malformed, or unrepresentable time leaves nothing record-touching.
	r := ProgramResumeRead{Verdict: ProgramResumeReject}
	switch parseResumeValue(timeVal) {
	case resumeNumNotCounter, resumeNumOverflow:
		r.Verdict = ProgramResumeIgnore
		return r
	}
	r.Report.Time = parseResumeCounter(timeVal)
	// pid is worth its best-effort read even when the pair walk broke later — a reject must NAME its owner or the host cannot drop the stale record.
	if parseResumeValue(pidVal) == resumeNumOK {
		r.Report.Pid = parseResumeCounter(pidVal)
	}
	// Whole-sequence enforced limit (spec "Limits"): the floor is 2048 and the enforced gate never sits below it, so an over-limit report with a VERIFIED mac rejects (the owner's stale record must go — its resume command just stopped being deliverable). The reject is licensed by a PASSED time check (spec Records: only a passed time check licenses one), so it sits here with Time and Pid already filled; a report that failed the time gate never reaches it. A report the scanner could not hold whole is never delivered here at all.
	if seqLen > maxProgramResumeSequence {
		return r
	}
	if !pairsOK {
		return r
	}
	// pid: absent or unusable = a reject with no owner — Pid stays 0 and the host's per-pid drop becomes the no-op the spec asks for.
	if parseResumeValue(pidVal) != resumeNumOK {
		return r
	}

	wantClear := clearSeq != nil
	wantArgv := argvElements != nil
	switch {
	case wantClear && wantArgv: // exactly one of the two
	case wantClear && string(clearSeq) != "1":
	case !wantClear && !wantArgv:
	case wantClear:
		r.Report.Clear = true
		if !validateResumeNeed(need) {
			return r
		}
		r.Verdict = ProgramResumeAccept
	case wantArgv && !validateResumeArgv(argvElements, &r.Report, windows):
	case wantArgv && cwd != nil && !validateResumeCwd(cwd, &r.Report, windows):
	case wantArgv && !validateResumeNeed(need):
	default:
		r.Verdict = ProgramResumeAccept
	}
	return r
}

// sha256SumResume hashes the pre-mac body, one ':', then the token — a plain SHA-256, not HMAC: the token reaches the hash via stdin in shell tooling, and trailing placement is what keeps one mac from extending a body.
func sha256SumResume(head []byte, token string) []byte {
	h := sha256.New()
	h.Write(head)
	h.Write([]byte{':'})
	h.Write([]byte(token))
	return []byte(hex.EncodeToString(h.Sum(nil)))
}

// isResumeHex: exactly sha256.Size*2 lowercase hex bytes.
func isResumeHex(s []byte) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	for _, b := range s {
		if (b < '0' || b > '9') && (b < 'a' || b > 'f') {
			return false
		}
	}
	return true
}

// isResumeKey: the body's key alphabet is lowercase letters, 1+ bytes.
func isResumeKey(s []byte) bool {
	if len(s) == 0 {
		return false
	}
	for _, b := range s {
		if b < 'a' || b > 'z' {
			return false
		}
	}
	return true
}

// isResumeValue: every byte of every pair value sits in the body-wide value grammar — ':' and ';' are the only wire characters it excludes, so nothing needs escaping.
func isResumeValue(s []byte) bool {
	for _, b := range s {
		switch {
		case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		case b == '_' || b == '.' || b == ',' || b == '+' || b == '/' || b == '=' || b == '-':
		default:
			return false
		}
	}
	return true
}

// splitResumeElements splits a comma-joined list. An empty value is one empty element ("argv=" with no value) — distinct from a missing argv key.
func splitResumeElements(v []byte) [][]byte {
	if len(v) == 0 {
		return [][]byte{nil}
	}
	return bytes.Split(v, []byte(","))
}

// resumeNumState is the parse outcome for the pid/time value grammar [1-9][0-9]*; an int64-overflowing value is "too large for the terminal to represent", spec-quoted.
type resumeNumState uint8

const (
	resumeNumOK resumeNumState = iota
	resumeNumNotCounter
	resumeNumOverflow
)

// parseResumeValue classifies without converting.
func parseResumeValue(v []byte) resumeNumState {
	if len(v) == 0 || v[0] < '1' || v[0] > '9' {
		return resumeNumNotCounter
	}
	var n int64
	for _, c := range v {
		if c < '0' || c > '9' {
			return resumeNumNotCounter
		}
		d := int64(c - '0')
		if n > (1<<63-1-d)/10 {
			return resumeNumOverflow
		}
		n = n*10 + d
	}
	return resumeNumOK
}

// parseResumeCounter converts; call only after parseResumeValue said OK.
func parseResumeCounter(v []byte) int64 {
	var n int64
	for _, c := range v {
		n = n*10 + int64(c-'0')
	}
	return n
}

// validateResumeArgv applies the first-element grammar; empty arguments are legal after it.
func validateResumeArgv(elements [][]byte, r *ProgramResumeReport, windows bool) bool {
	if len(elements) > maxProgramResumeArgv {
		return false
	}
	argv := make([]string, 0, len(elements))
	for i, el := range elements {
		text, ok := decodeResumeText(el)
		if !ok {
			return false
		}
		if i == 0 && (text == "" || text[0] == '-' || !resumeCommandOK(text, windows)) {
			return false
		}
		argv = append(argv, text)
	}
	r.Argv = argv
	return true
}

// resumeCommandOK accepts an absolute path or a bare PATH lookup name.
func resumeCommandOK(text string, windows bool) bool {
	return resumePathAbsolute(text, windows) || resumeNameBare(text, windows)
}

// resumePathAbsolute applies POSIX "/x" or the Windows drive/UNC rules (spec 0.6).
func resumePathAbsolute(p string, windows bool) bool {
	if !windows {
		return path.IsAbs(p)
	}
	if len(p) >= 3 && isResumeLetter(p[0]) && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	if len(p) < 2 || p[0] != '\\' || p[1] != '\\' {
		return false
	}
	// \\server\share: one non-empty server, a separator, then one non-empty share.
	i := 2
	for i < len(p) && p[i] != '\\' && p[i] != '/' {
		i++
	}
	if i == 2 || i >= len(p) {
		return false
	}
	i++
	start := i
	for i < len(p) && p[i] != '\\' && p[i] != '/' {
		i++
	}
	return i > start
}

// resumeNameBare rejects separators, and on Windows a drive prefix.
func resumeNameBare(name string, windows bool) bool {
	for i := 0; i < len(name); i++ {
		if name[i] == '/' || windows && name[i] == '\\' {
			return false
		}
	}
	if windows && len(name) >= 2 && isResumeLetter(name[0]) && name[1] == ':' {
		return false
	}
	return true
}

func isResumeLetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// validateResumeCwd requires an absolute path; the empty value is a reject.
func validateResumeCwd(v []byte, r *ProgramResumeReport, windows bool) bool {
	text, ok := decodeResumeText(v)
	if !ok || !resumePathAbsolute(text, windows) {
		return false
	}
	r.Cwd = text
	return true
}

// validateResumeNeed: each named key must be one this terminal implements; a name outside the key alphabet is malformed, not unimplemented.
func validateResumeNeed(v []byte) bool {
	if len(v) == 0 {
		return true
	}
	for el := range bytes.SplitSeq(v, []byte(",")) {
		if !isResumeKey(el) || !resumeImplemented[string(el)] {
			return false
		}
	}
	return true
}

// decodeResumeText: standard base64 (padding optional but, when present, exact), then UTF-8 + the control-character gate U+0000-001F, U+007F, U+0080-009F judged by rune value.
func decodeResumeText(encoded []byte) (string, bool) {
	var decoded []byte
	var err error
	if bytes.IndexByte(encoded, '=') >= 0 {
		decoded = make([]byte, base64.StdEncoding.DecodedLen(len(encoded)))
		var n int
		n, err = base64.StdEncoding.Decode(decoded, encoded)
		decoded = decoded[:n]
	} else {
		decoded = make([]byte, base64.RawStdEncoding.DecodedLen(len(encoded)))
		var n int
		n, err = base64.RawStdEncoding.Decode(decoded, encoded)
		decoded = decoded[:n]
	}
	if err != nil || !utf8.Valid(decoded) {
		return "", false
	}
	for i := 0; i < len(decoded); {
		rn, size := utf8.DecodeRune(decoded[i:])
		if rn <= 0x1f || rn == 0x7f || rn >= 0x80 && rn <= 0x9f {
			return "", false
		}
		i += size
	}
	return string(decoded), true
}

// SetProgramResume arms the OSC 7577 lane for this terminal. The token gates every report ("t = feature on, empty = off ⇒ reports all ignore — the used-by-time check runs before anything else); the clock injects the terminal's notion of now (nil = time.Now). Reports never re-arm across resets: RIS/ DECSTR/alt-screen are tokenless sequences and MUST NOT touch resume state (spec, "Other notes about Records").
func (t *Crosswords) SetProgramResume(token string, clock func() time.Time) {
	t.resumeToken = token
	if clock == nil {
		clock = time.Now
	}
	t.resumeClock = clock
}

// applyProgramResume judges one wire body handed over by the OSC dispatch. Stage order is the spec's: mac (inside Read), then the time window against the terminal clock, then the per-pid monotonic gate — both failing states are bare ignores that must not touch records, so the monotonic memory only records ACCEPTED report times.
func (t *Crosswords) applyProgramResume(body []byte, termLen int) {
	if t.resumeToken == "" {
		return
	}
	read := ReadProgramResume(body, t.resumeToken, resumeScanFrame+len(body)+termLen)
	if read.Verdict == ProgramResumeIgnore {
		return
	}
	now := t.resumeClock()
	if !ProgramResumeTimeOK(read.Report.Time, now.Unix(), ProgramResumeWindow) {
		return
	}
	if last, ok := t.resumeAccepted[read.Report.Pid]; ok && read.Report.Time < last {
		return
	}
	if read.Verdict == ProgramResumeAccept {
		t.recordResumeAcceptTimeLocked(read.Report.Pid, read.Report.Time)
	}
	t.delegate.OnProgramResume(read)
}

// maxResumeAcceptedMemory bounds the monotonic-gate map: a chatty child holding the token can mint distinct pids without end.
const maxResumeAcceptedMemory = 128

// recordResumeAcceptTimeLocked adds one accepted time, evicting the oldest accepted pid when the map is at cap (hole-free: the survivor's own newer report re-reads its slot).
func (t *Crosswords) recordResumeAcceptTimeLocked(pid, tm int64) {
	if t.resumeAccepted == nil {
		t.resumeAccepted = make(map[int64]int64, maxResumeAcceptedMemory)
	}
	if _, ok := t.resumeAccepted[pid]; ok {
		t.resumeAccepted[pid] = tm
		return
	}
	if len(t.resumeAccepted) >= maxResumeAcceptedMemory {
		for len(t.resumeQualified) > 0 {
			oldest := t.resumeQualified[0]
			t.resumeQualified = t.resumeQualified[1:]
			if _, still := t.resumeAccepted[oldest]; still {
				delete(t.resumeAccepted, oldest)
				break
			}
		}
	}
	t.resumeAccepted[pid] = tm
	t.resumeQualified = append(t.resumeQualified, pid)
}
