package crosswords

import (
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"
)

// OSC 7501 Program Status Protocol; records fan to ProgramStatusAction.

// ProgramStatusState is `state`; `clear` kills record + descendants.
type ProgramStatusState uint8

const (
	ProgramStatusIdle ProgramStatusState = iota
	ProgramStatusWorking
	ProgramStatusDone
	ProgramStatusBlocked
	ProgramStatusError
	ProgramStatusClear
)

// programStatusStateOf maps the wire form; unknown strings discard all.
func programStatusStateOf(s []byte) (ProgramStatusState, bool) {
	switch string(s) {
	case "idle":
		return ProgramStatusIdle, true
	case "working":
		return ProgramStatusWorking, true
	case "done":
		return ProgramStatusDone, true
	case "blocked":
		return ProgramStatusBlocked, true
	case "error":
		return ProgramStatusError, true
	case "clear":
		return ProgramStatusClear, true
	}
	return 0, false
}

// ProgramStatusKind is the `kind` key; unrecognized kinds = absent.
type ProgramStatusKind uint8

const (
	ProgramKindNone ProgramStatusKind = iota
	ProgramKindPermission
	ProgramKindQuestion
	ProgramKindAuth
)

// programStatusKindOf maps the wire form.
func programStatusKindOf(s []byte) (ProgramStatusKind, bool) {
	switch string(s) {
	case "permission":
		return ProgramKindPermission, true
	case "question":
		return ProgramKindQuestion, true
	case "auth":
		return ProgramKindAuth, true
	}
	return ProgramKindNone, false
}

// programStatusQueryReply answers `OSC 7501 ; ?` with states/kinds vocab.
const programStatusQueryReply = "?:states=idle,working,done,blocked,error:kinds=permission,question,auth"

// Program-status limits (spec "Limits"; byte counts).

const (
	// Whole OSC to ST; the frame and the terminator are judged with the body.
	maxProgramStatusSequence = 4096
	programStatusFrame       = len("\x1b]7501;")

	maxProgramStatusKey = 16
	maxProgramStatusApp = 32

	// title/msg limits in encoded (base64) and decoded (source) bytes.
	maxProgramStatusTitleEncoded = 256
	maxProgramStatusTitle        = 192
	maxProgramStatusMsgEncoded   = 2732
	maxProgramStatusMsg          = 2048

	maxProgramStatusID        = 128
	maxProgramStatusIDSegment = 32
	maxProgramStatusIDDepth   = 8

	maxProgramStatusModel  = 96
	maxProgramStatusTokens = 20

	// Records per terminal (spec floor 64); overflow evicts oldest-UPDATED.
	maxProgramStatusRecords = 256
)

// ProgramStatusRecord: exactly the keys of the last report for that id.
type ProgramStatusRecord struct {
	// ID is the record path ("build/test"; no '/' doubling), "" = root record.
	ID string

	State ProgramStatusState

	// Kind: absent unless state is blocked and the value was recognized.
	Kind    ProgramStatusKind
	HasKind bool

	Progress    uint8 // 0..100, only read with working/blocked
	HasProgress bool

	// App is the record's own `app`; AppInherited the nearest ancestor's.
	App          string
	AppInherited string

	// Title/Msg are the decoded, already-validated UTF-8 texts.
	Title, Msg string

	// Model is the active model id or name when reported.
	Model string
	// Tokens is the active turn token count when reported.
	Tokens    uint64
	HasTokens bool
}

// programStatusReport is one parsed, fully-validated report, pre-store.
type programStatusReport struct {
	state ProgramStatusState
	id    string // "" = the root record

	kind        ProgramStatusKind
	hasKind     bool
	progress    uint8
	hasProgress bool

	app, title, msg string
	model           string
	tokens          uint64
	hasTokens       bool
}

// programStatusTrim: names [A-Za-z0-9_.+-], values add ',', '/', '='.
const programStatusTrim = " \t\n\r\v\f"

// parseProgramStatus validates one report; termLen is the terminator's wire length (1 BEL, 2 ST).
func parseProgramStatus(body []byte, termLen int) (programStatusReport, bool) {
	if len(body) == 0 || len(body)+programStatusFrame+termLen > maxProgramStatusSequence {
		return programStatusReport{}, false
	}

	var (
		r programStatusReport
		// Last value per known key; progress uses -1 as absent (0 meaningful).
		state      []byte
		id         []byte
		kind       []byte
		app        []byte
		title      []byte
		msg        []byte
		model      []byte
		tokens     []byte
		progress   = -1
		haveID     bool
		haveApp    bool
		haveTitle  bool
		haveMsg    bool
		haveModel  bool
		haveTokens bool
		hasState   bool
	)

	for pair := range bytes.SplitSeq(body, []byte(":")) {
		before, after, ok := bytes.Cut(pair, []byte("="))
		if !ok {
			continue // malformed pair: no '=' at all
		}
		key := bytes.Trim(before, programStatusTrim)
		if len(key) > maxProgramStatusKey {
			return programStatusReport{}, false // discards, unknown keys included
		}
		value := bytes.Trim(after, programStatusTrim)
		// Free-text limits judge value, no alphabet filter.
		switch string(key) {
		case "app":
			if len(value) > maxProgramStatusApp {
				return programStatusReport{}, false
			}
		case "title":
			if len(value) > maxProgramStatusTitleEncoded {
				return programStatusReport{}, false
			}
		case "msg":
			if len(value) > maxProgramStatusMsgEncoded {
				return programStatusReport{}, false
			}
		case "model":
			if len(value) > maxProgramStatusModel {
				return programStatusReport{}, false
			}
		case "tokens":
			if len(value) > maxProgramStatusTokens {
				return programStatusReport{}, false
			}
		}
		// id grammar judges BEFORE value-alphabet gate (ghostty 8c425a7bd).
		if string(key) == "id" {
			if !validateProgramStatusID(value) {
				return programStatusReport{}, false
			}
			id, haveID = value, true
			continue
		}
		if !programStatusValidValue(value) {
			continue // a byte outside the value alphabet: pair skipped
		}
		switch string(key) {
		case "state":
			state, hasState = value, true
		case "kind":
			kind = value
		case "progress":
			progress = -1 // last value wins: an unusable repeat reads absent, not the earlier value
			if p, ok := parseProgramStatusProgress(value); ok {
				progress = int(p)
			}
		case "app":
			app, haveApp = value, true
		case "title":
			title, haveTitle = value, true
		case "msg":
			msg, haveMsg = value, true
		case "model":
			model, haveModel = value, true
		case "tokens":
			tokens, haveTokens = value, true
		}
	}

	if !hasState {
		return programStatusReport{}, false
	}
	st, ok := programStatusStateOf(state)
	if !ok {
		return programStatusReport{}, false
	}
	r.state = st

	// Free-text values decode from last occurrence only; string mints here.
	if haveTitle {
		text, ok := decodeProgramStatusText(title, maxProgramStatusTitle)
		if !ok {
			return programStatusReport{}, false
		}
		r.title = text // an empty decode reads absent (zero value)
	}
	if haveMsg {
		text, ok := decodeProgramStatusText(msg, maxProgramStatusMsg)
		if !ok {
			return programStatusReport{}, false
		}
		r.msg = text
	}

	// Readout: kind reads with blocked only, progress with working/blocked.
	if haveID {
		r.id = string(id)
	}
	if haveApp && isProgramStatusName(app) {
		r.app = string(app)
	}
	if haveModel && isProgramStatusModel(model) {
		r.model = string(model)
	}
	if haveTokens && programStatusTokensReadable(st) {
		if n, err := strconv.ParseUint(string(tokens), 10, 64); err == nil {
			r.tokens, r.hasTokens = n, true
		}
	}
	if st == ProgramStatusBlocked {
		if k, ok := programStatusKindOf(kind); ok {
			r.kind, r.hasKind = k, true
		}
	}
	if st == ProgramStatusWorking || st == ProgramStatusBlocked {
		if progress >= 0 {
			r.progress, r.hasProgress = uint8(progress), true
		}
	}
	return r, true
}

// validateProgramStatusID checks the id grammar; an empty id is invalid.
func validateProgramStatusID(id []byte) bool {
	if len(id) == 0 || len(id) > maxProgramStatusID {
		return false
	}
	depth := 0
	for seg := range bytes.SplitSeq(id, []byte("/")) {
		depth++
		if depth > maxProgramStatusIDDepth || len(seg) == 0 || len(seg) > maxProgramStatusIDSegment {
			return false
		}
		if !isProgramStatusName(seg) {
			return false
		}
	}
	return true
}

// isProgramStatusName: s is 1+ bytes of name alphabet; byte scan suffices.
func isProgramStatusName(s []byte) bool {
	if len(s) == 0 {
		return false
	}
	for i := range s {
		if !isProgramStatusNameByte(s[i]) {
			return false
		}
	}
	return true
}

func isProgramStatusNameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
		b == '_' || b == '.' || b == '+' || b == '-'
}

func isProgramStatusModel(model []byte) bool {
	if len(model) == 0 {
		return false
	}
	for _, b := range model {
		if !isProgramStatusNameByte(b) && b != '/' {
			return false
		}
	}
	return true
}

func programStatusTokensReadable(st ProgramStatusState) bool {
	switch st {
	case ProgramStatusWorking, ProgramStatusBlocked, ProgramStatusDone, ProgramStatusError:
		return true
	}
	return false
}

// programStatusValidValue: every byte sits in the value alphabet.
func programStatusValidValue(s []byte) bool {
	for _, b := range s {
		if !isProgramStatusNameByte(b) && b != ',' && b != '/' && b != '=' {
			return false
		}
	}
	return true
}

// parseProgramStatusProgress parses 0..100; junk = absent, not discard.
func parseProgramStatusProgress(v []byte) (uint8, bool) {
	if len(v) == 0 {
		return 0, false
	}
	n := 0
	for i := range v {
		c := v[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
		if n > 100 {
			return 0, false
		}
	}
	return uint8(n), true
}

// decodeProgramStatusText: base64; recheck size, UTF-8, controls.
func decodeProgramStatusText(encoded []byte, maxDecoded int) (string, bool) {
	decoded, ok := decodeBase64(encoded)
	if !ok {
		return "", false
	}
	if len(decoded) > maxDecoded || !utf8.Valid(decoded) {
		return "", false
	}
	// Rune walk; C1 gate by RUNE value, not byte (0x80..0x9F are conts).
	for i := 0; i < len(decoded); {
		r, size := utf8.DecodeRune(decoded[i:])
		if r <= 0x1f || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return "", false
		}
		i += size
	}
	var b strings.Builder
	b.Grow(len(decoded))
	for _, r := range string(decoded) {
		if !programStatusInvisible(r) {
			b.WriteRune(r)
		}
	}
	return b.String(), true
}

func programStatusInvisible(r rune) bool {
	switch r {
	case 0x061c, 0x200b, 0x200e, 0x200f, 0xfeff:
		return true
	}
	return (r >= 0x202a && r <= 0x202e) || (r >= 0x2060 && r <= 0x2064) || (r >= 0x2066 && r <= 0x2069)
}

// applyProgramStatus stores the report, then fans the snapshot.
func (t *Crosswords) applyProgramStatus(r programStatusReport) {
	if r.state == ProgramStatusClear {
		t.programStatusRemoveTree(r.id) // no id: the root = every record
	} else {
		t.programStatusUpsert(r)
	}
	t.delegate.OnProgramStatus(t.programStatusSnapshot())
}

// programStatusUpsert replaces the record entirely, evicting under cap.
func (t *Crosswords) programStatusUpsert(r programStatusReport) {
	if t.programStatus == nil {
		t.programStatus = make(map[string]ProgramStatusRecord)
	}
	if _, existed := t.programStatus[r.id]; existed {
		t.programStatusMoveToNewest(r.id)
	} else {
		if len(t.programStatusOrder) >= maxProgramStatusRecords {
			victim := t.programStatusOrder[0]
			t.programStatusOrder = t.programStatusOrder[1:]
			delete(t.programStatus, victim)
		}
		t.programStatusOrder = append(t.programStatusOrder, r.id)
	}
	t.programStatus[r.id] = ProgramStatusRecord{
		ID:          r.id,
		State:       r.state,
		Kind:        r.kind,
		HasKind:     r.hasKind,
		Progress:    r.progress,
		HasProgress: r.hasProgress,
		App:         r.app,
		Title:       r.title,
		Msg:         r.msg,
		Model:       r.model,
		Tokens:      r.tokens,
		HasTokens:   r.hasTokens,
	}
}

// programStatusMoveToNewest re-arms LRU (linear scan; 256 entries max).
func (t *Crosswords) programStatusMoveToNewest(id string) {
	o := t.programStatusOrder
	for i, v := range o {
		if v == id {
			copy(o[i:], o[i+1:])
			o[len(o)-1] = id
			return
		}
	}
	// Not on the ring with a record in the map — heal by appending.
	t.programStatusOrder = append(o, id)
}

// programStatusRemoveTree removes the record and everything beneath it.
func (t *Crosswords) programStatusRemoveTree(id string) {
	if id == "" {
		t.programStatus = nil
		t.programStatusOrder = nil
		return
	}
	prefix := id + "/"
	kept := make([]string, 0, len(t.programStatusOrder))
	for _, key := range t.programStatusOrder {
		if key == id || strings.HasPrefix(key, prefix) {
			delete(t.programStatus, key)
			continue
		}
		kept = append(kept, key)
	}
	t.programStatusOrder = kept
}

// programStatusSnapshot copies records with app inheritance resolved.
func (t *Crosswords) programStatusSnapshot() []ProgramStatusRecord {
	if len(t.programStatusOrder) == 0 {
		return nil
	}
	out := make([]ProgramStatusRecord, 0, len(t.programStatusOrder))
	for _, id := range t.programStatusOrder {
		rec := t.programStatus[id]
		rec.AppInherited = t.programStatusInheritedApp(id)
		out = append(out, rec)
	}
	return out
}

// programStatusInheritedApp walks own, ancestors, root for first `app`.
func (t *Crosswords) programStatusInheritedApp(id string) string {
	for cur := id; ; {
		if rec, ok := t.programStatus[cur]; ok && rec.App != "" {
			return rec.App
		}
		if cur == "" {
			return ""
		}
		if i := strings.LastIndexByte(cur, '/'); i >= 0 {
			cur = cur[:i]
		} else {
			cur = ""
		}
	}
}

// programStatusPromptTick drops records a new prompt strands (OSC 133 A).
func (t *Crosswords) programStatusPromptTick() {
	dropped := false
	for _, id := range t.programStatusOrder {
		if rec := t.programStatus[id]; rec.State != ProgramStatusDone && rec.State != ProgramStatusError {
			delete(t.programStatus, id)
			dropped = true
		}
	}
	if !dropped {
		return
	}
	kept := t.programStatusOrder[:0]
	for _, id := range t.programStatusOrder {
		if _, ok := t.programStatus[id]; ok { // the delete above left stale ids
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		t.programStatusOrder = nil
	} else {
		t.programStatusOrder = kept
	}
	t.delegate.OnProgramStatus(t.programStatusSnapshot())
}

// ProgramExited drops every record but done and error when the program exits.
func (t *Crosswords) ProgramExited() {
	t.programStatusRetainTerminal()
}

func (t *Crosswords) programStatusRetainTerminal() {
	changed := false
	for _, id := range t.programStatusOrder {
		if rec := t.programStatus[id]; rec.State != ProgramStatusDone && rec.State != ProgramStatusError {
			delete(t.programStatus, id)
			changed = true
		}
	}
	if !changed {
		return
	}
	kept := t.programStatusOrder[:0]
	for _, id := range t.programStatusOrder {
		if _, ok := t.programStatus[id]; ok {
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		t.programStatusOrder = nil
	} else {
		t.programStatusOrder = kept
	}
	t.delegate.OnProgramStatus(t.programStatusSnapshot())
}

// ProgramStatusCurrent returns the root record when present, else the most urgent child.
func ProgramStatusCurrent(records []ProgramStatusRecord) (ProgramStatusRecord, bool) {
	for _, rec := range records {
		if rec.ID == "" {
			return rec, true
		}
	}
	var best ProgramStatusRecord
	found := false
	bestRank := -1
	for _, rec := range records {
		rank := programStatusUrgency(rec.State)
		if rank >= bestRank {
			best, bestRank, found = rec, rank, true
		}
	}
	return best, found
}

func programStatusUrgency(st ProgramStatusState) int {
	switch st {
	case ProgramStatusBlocked:
		return 4
	case ProgramStatusError:
		return 3
	case ProgramStatusWorking:
		return 2
	case ProgramStatusDone:
		return 1
	}
	return 0
}

// resetProgramStatus is RIS's arm: full reset removes every record.
func (t *Crosswords) resetProgramStatus() {
	if len(t.programStatusOrder) == 0 {
		return
	}
	t.programStatus = nil
	t.programStatusOrder = nil
	t.delegate.OnProgramStatus(nil)
}
