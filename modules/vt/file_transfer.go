package vt

import "github.com/antgroup/hugescm/modules/vt/transfer"

// OSC 5113 file-transfer types aliased from modules/vt/transfer.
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
	// TransferIncoming means the remote program sends files to this machine.
	TransferIncoming = transfer.Incoming
	// TransferOutgoing means the remote program reads files from this machine.
	TransferOutgoing = transfer.Outgoing
)
