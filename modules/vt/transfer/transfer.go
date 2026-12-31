// Package transfer implements the terminal side of the kitty file transfer protocol (OSC 5113): session state machines, wire commands, path rules, zlib streams, and rsync deltas. It touches the filesystem only for sessions explicitly started by a remote program; callers gate it per terminal.
package transfer

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

// Protocol limits mirror kitty's file-transfer document and Tern's transfer module.
const (
	oscPrefix          = "\x1b]5113"
	oscSuffix          = "\x1b\\"
	expireTime         = 10 * time.Minute
	maxActiveSessions  = 10
	maxFileSpecs       = 8192
	maxQueuedFiles     = 32768
	maxChunk           = 4096
	maxBulkBytes       = 256 * 1024
	maxPathComponent   = 255
	maxPath            = 4096
	defaultFileMode    = 0o666
	safeChars          = "_:./@-"
	defaultBlockSize   = 6 * 1024
	maxBlockSize       = 1024 * 1024
	headerSize         = 12
	blockHashSize      = 20
	checksumSize       = 16
	rsyncChunkSize     = 4096
	dataSizeMultiple   = 8
	maxSignatureBlocks = 1 << 22
	rollingModulus     = 1 << 16
)

// Direction is which way a transfer session moves files.
type Direction uint8

const (
	// Incoming means the remote program sends files to this machine.
	Incoming Direction = iota
	// Outgoing means the remote program reads files from this machine.
	Outgoing
)

// TransferPath is one path a remote program asked to read, with its local resolution.
type TransferPath struct {
	FileID    string
	Requested string
	Resolved  string
}

// TransferRequest asks the embedder to allow or deny a transfer session.
type TransferRequest struct {
	ID            string
	Direction     Direction
	ExpectedPaths int
	Paths         []TransferPath
}

// TransferAction is one output of a transfer step: bytes to write, permission to ask, or session completion.
type TransferAction interface {
	isTransferAction()
}

// TransferReply is a complete OSC 5113 escape to write back to the program.
type TransferReply struct {
	Bytes []byte
}

func (TransferReply) isTransferAction() {}

// TransferAsk asks the embedder for permission; answer with [Transfers.Permit].
type TransferAsk struct {
	Request TransferRequest
}

func (TransferAsk) isTransferAction() {}

// TransferDone reports that a session with ID ended; OK is whether it completed.
type TransferDone struct {
	ID string
	OK bool
}

func (TransferDone) isTransferAction() {}

// Transfers owns every active OSC 5113 session for one terminal; callers serialize access.
type Transfers struct {
	receives       map[string]*activeReceive
	sends          map[string]*activeSend
	bypassPassword *string
	home           string
	now            func() time.Time
}

var tempCounter atomic.Uint64

// New returns a state machine with no sessions; relative paths anchor at the user's home directory.
func New() *Transfers {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = string(filepath.Separator)
	}
	return &Transfers{
		receives: make(map[string]*activeReceive),
		sends:    make(map[string]*activeSend),
		home:     home,
		now:      time.Now,
	}
}

// SetHomeDir sets the directory relative paths resolve against.
func (t *Transfers) SetHomeDir(home string) {
	t.home = home
}

// SetBypassPassword sets the password that lets a remote skip the prompt via the sha256 pw challenge; nil disables bypass.
func (t *Transfers) SetBypassPassword(password *string) {
	t.bypassPassword = password
}

// setClock injects the clock for tests.
func (t *Transfers) setClock(now func() time.Time) {
	t.now = now
}

// Handle processes one OSC 5113 payload, the bytes after `5113;`.
func (t *Transfers) Handle(payload []byte) []TransferAction {
	out := &transferOut{}
	t.pruneExpired(out)
	if cmd, ok := parseFtc(payload); ok && cmd.id != "" {
		t.dispatch(cmd, out)
	}
	t.drain(out)
	return out.actions
}

// Permit answers the permission request for id and returns the resulting actions.
func (t *Transfers) Permit(id string, allow bool) []TransferAction {
	out := &transferOut{}
	if _, ok := t.receives[id]; ok {
		t.confirmReceive(id, allow, out)
	}
	if _, ok := t.sends[id]; ok {
		t.confirmSend(id, allow, out)
	}
	t.drain(out)
	return out.actions
}

// Poll produces the next bounded batch of bulk replies.
func (t *Transfers) Poll() []TransferAction {
	out := &transferOut{}
	t.drain(out)
	return out.actions
}

// HasPendingOutput reports whether Poll can still produce transfer output.
func (t *Transfers) HasPendingOutput() bool {
	for _, s := range t.receives {
		if s.signature != nil || len(s.pendingSignatures) > 0 {
			return true
		}
	}
	for _, s := range t.sends {
		if s.pending != nil || s.active != nil || s.nextReady() >= 0 {
			return true
		}
	}
	return false
}

// Reset drops every session and closes its open files and temporary patch files.
func (t *Transfers) Reset() {
	for id, s := range t.receives {
		s.cleanup()
		delete(t.receives, id)
	}
	for id, s := range t.sends {
		s.cleanup()
		delete(t.sends, id)
	}
}

// transferOut collects ordered actions and the current bulk reply budget.
type transferOut struct {
	actions []TransferAction
	bulk    int
}

func (o *transferOut) reply(f ftc) {
	o.actions = append(o.actions, TransferReply{Bytes: f.serialize()})
}

func (o *transferOut) bulkReply(f ftc, payload int) {
	o.bulk += payload
	o.reply(f)
}

func (o *transferOut) ask(req TransferRequest) {
	o.actions = append(o.actions, TransferAsk{Request: req})
}

func (o *transferOut) done(id string, ok bool) {
	o.actions = append(o.actions, TransferDone{ID: id, OK: ok})
}

func (o *transferOut) hasRoom() bool { return o.bulk < maxBulkBytes }
