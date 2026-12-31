package crosswords

import "github.com/antgroup/hugescm/modules/vt/transfer"

// OSC 5113 file-transfer type aliases; the state machine lives in modules/vt/transfer.
type (
	TransferAction    = transfer.TransferAction
	TransferReply     = transfer.TransferReply
	TransferAsk       = transfer.TransferAsk
	TransferDone      = transfer.TransferDone
	TransferRequest   = transfer.TransferRequest
	TransferDirection = transfer.Direction
	TransferPath      = transfer.TransferPath
)

const (
	TransferIncoming = transfer.Incoming
	TransferOutgoing = transfer.Outgoing
)

type fileTransferState struct {
	manager        *transfer.Transfers
	enabled        bool
	home           string
	homeSet        bool
	bypassPassword string
	bypassSet      bool
}

func (t *Crosswords) ensureTransfers() *transfer.Transfers {
	if t.fileTransfers.manager == nil {
		m := transfer.New()
		if t.fileTransfers.homeSet {
			m.SetHomeDir(t.fileTransfers.home)
		}
		if t.fileTransfers.bypassSet {
			pw := t.fileTransfers.bypassPassword
			m.SetBypassPassword(&pw)
		}
		t.fileTransfers.manager = m
	}
	return t.fileTransfers.manager
}

// SetFileTransfersEnabled enables or disables OSC 5113 handling; disabling cancels live sessions and cleans temp files.
func (t *Crosswords) SetFileTransfersEnabled(enabled bool) {
	if !enabled {
		if t.fileTransfers.manager != nil {
			t.fileTransfers.manager.Reset()
		}
		t.fileTransfers.enabled = false
		return
	}
	t.fileTransfers.enabled = true
	t.ensureTransfers()
}

// SetFileTransferHome sets the directory relative transfer paths resolve against.
func (t *Crosswords) SetFileTransferHome(home string) {
	t.fileTransfers.home = home
	t.fileTransfers.homeSet = true
	if t.fileTransfers.manager != nil {
		t.fileTransfers.manager.SetHomeDir(home)
	}
}

// SetFileTransferBypassPassword sets the sha256 bypass password; empty disables bypass.
func (t *Crosswords) SetFileTransferBypassPassword(password string) {
	t.fileTransfers.bypassPassword = password
	t.fileTransfers.bypassSet = password != ""
	if t.fileTransfers.manager != nil {
		if password == "" {
			t.fileTransfers.manager.SetBypassPassword(nil)
		} else {
			pw := password
			t.fileTransfers.manager.SetBypassPassword(&pw)
		}
	}
}

func (t *Crosswords) handleFileTransfer(payload []byte) {
	if !t.fileTransfers.enabled {
		return
	}
	actions := t.ensureTransfers().Handle(payload)
	t.applyFileTransferActions(actions)
}

func (t *Crosswords) applyFileTransferActions(actions []transfer.TransferAction) {
	for _, action := range actions {
		if reply, ok := action.(transfer.TransferReply); ok {
			t.writePTY(reply.Bytes)
			continue
		}
		t.delegate.OnTransfer(action)
	}
}

// AnswerTransfer applies a host permission answer and returns the raw actions for the caller to process.
func (t *Crosswords) AnswerTransfer(id string, allow bool) []TransferAction {
	if !t.fileTransfers.enabled || t.fileTransfers.manager == nil {
		return nil
	}
	return t.fileTransfers.manager.Permit(id, allow)
}

// PollTransfers drains one bounded batch of transfer output, writing replies to the PTY and fanning Ask/Done.
func (t *Crosswords) PollTransfers() bool {
	if !t.fileTransfers.enabled || t.fileTransfers.manager == nil {
		return false
	}
	actions := t.fileTransfers.manager.Poll()
	if len(actions) == 0 {
		return false
	}
	t.applyFileTransferActions(actions)
	return true
}

// TransfersPending reports whether transfer output can still be polled.
func (t *Crosswords) TransfersPending() bool {
	if !t.fileTransfers.enabled || t.fileTransfers.manager == nil {
		return false
	}
	return t.fileTransfers.manager.HasPendingOutput()
}
