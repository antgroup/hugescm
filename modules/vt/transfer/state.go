package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// activeReceive is a session in which the remote sends files to this machine.
type activeReceive struct {
	accepted          bool
	asked             bool
	ack               bool
	errors            bool
	files             map[string]*destFile
	lastActivity      time.Time
	pendingSignatures []pendingSignature
	signature         *activeSignature
	scratch           []byte
}

type activeSignature struct {
	fileID string
	sig    *signature
}

func newActiveReceive(cmd *ftc, now time.Time) *activeReceive {
	return &activeReceive{
		ack:          cmd.quiet < 1,
		errors:       cmd.quiet < 2,
		files:        make(map[string]*destFile),
		lastActivity: now,
	}
}

func (s *activeReceive) cleanup() {
	if s.signature != nil {
		s.signature.sig.close()
		s.signature = nil
	}
	for _, f := range s.files {
		f.cleanup()
	}
	s.files = nil
	s.pendingSignatures = nil
	s.scratch = nil
}

func (t *Transfers) dispatch(cmd *ftc, out *transferOut) {
	if cmd.action == actCancel {
		_, inRecv := t.receives[cmd.id]
		_, inSend := t.sends[cmd.id]
		if inRecv || inSend {
			if inRecv {
				t.handleReceive(cmd, out)
			}
			if inSend {
				t.handleSend(cmd, out)
			}
			return
		}
	}
	if _, ok := t.receives[cmd.id]; ok || cmd.action == actSend {
		t.handleReceive(cmd, out)
	}
	if _, ok := t.sends[cmd.id]; ok || cmd.action == actReceive {
		t.handleSend(cmd, out)
	}
}

func (t *Transfers) pruneExpired(out *transferOut) {
	now := t.now()
	var expired []string
	for id, s := range t.receives {
		if now.Sub(s.lastActivity) > expireTime {
			expired = append(expired, id)
		}
	}
	sort.Strings(expired)
	for _, id := range expired {
		t.dropReceive(id, false, out)
	}
	expired = expired[:0]
	for id, s := range t.sends {
		if now.Sub(s.lastActivity) > expireTime {
			expired = append(expired, id)
		}
	}
	sort.Strings(expired)
	for _, id := range expired {
		t.dropSend(id, false, out)
	}
}

func (t *Transfers) dropReceive(id string, ok bool, out *transferOut) {
	if s, exists := t.receives[id]; exists {
		s.cleanup()
		delete(t.receives, id)
		out.done(id, ok)
	}
}

func (t *Transfers) dropSend(id string, ok bool, out *transferOut) {
	if s, exists := t.sends[id]; exists {
		s.cleanup()
		delete(t.sends, id)
		out.done(id, ok)
	}
}

func (t *Transfers) handleReceive(cmd *ftc, out *transferOut) {
	session, exists := t.receives[cmd.id]
	if !exists {
		if cmd.action != actSend || len(t.receives) >= maxActiveSessions {
			return
		}
		session = newActiveReceive(cmd, t.now())
		t.receives[cmd.id] = session
		t.startReceive(cmd, out)
		return
	}
	if cmd.action == actSend {
		t.dropReceive(cmd.id, false, out)
		return
	}
	if !session.accepted {
		t.dropReceive(cmd.id, false, out)
		return
	}
	session.lastActivity = t.now()
	switch cmd.action {
	case actCancel:
		if session.ack {
			out.reply(statusFtc(cmd.id, "", "CANCELED", "", -1, transmissionSimple))
		}
		t.dropReceive(cmd.id, false, out)
	case actFile:
		t.startDestFile(cmd, out)
	case actData, actEndData:
		t.receiveData(cmd, out)
	case actFinish:
		t.finishReceive(cmd.id, out)
	}
}

func (t *Transfers) startReceive(cmd *ftc, out *transferOut) {
	if allowed, present := t.bypassAllows(cmd.id, cmd.bypass); present {
		t.confirmReceive(cmd.id, allowed, out)
		return
	}
	if session := t.receives[cmd.id]; session != nil {
		session.asked = true
	}
	out.ask(TransferRequest{ID: cmd.id, Direction: Incoming})
}

func (t *Transfers) confirmReceive(id string, allow bool, out *transferOut) {
	session := t.receives[id]
	if session == nil || session.accepted {
		return
	}
	ack, errors := session.ack, session.errors
	session.asked = false
	if !allow {
		if errors {
			out.reply(newTransferError("EPERM", "User refused the transfer").reply(id))
		}
		t.dropReceive(id, false, out)
		return
	}
	session.accepted = true
	if ack {
		out.reply(statusFtc(id, "", "OK", "", -1, transmissionSimple))
	}
}

func (t *Transfers) startDestFile(cmd *ftc, out *transferOut) {
	session := t.receives[cmd.id]
	if session == nil {
		return
	}
	ack, errors := session.ack, session.errors
	if _, exists := session.files[cmd.fileID]; exists {
		if errors {
			err := newTransferError("EINVAL", fmt.Sprintf("The file_id %s already exists", cmd.fileID)).forFile(cmd.fileID)
			out.reply(err.reply(cmd.id))
		}
		return
	}
	if len(session.files) >= maxQueuedFiles {
		if errors {
			out.reply(newTransferError("ENOSPC", "Too many files in transfer session").forFile(cmd.fileID).reply(cmd.id))
		}
		return
	}
	name, terr := resolvePath(cmd.name, t.home)
	if terr != nil {
		if errors {
			out.reply(terr.forFile(cmd.fileID).reply(cmd.id))
		}
		return
	}
	file := newDestFile(cmd, name)
	if file.ftype == fileDirectory {
		if err := os.MkdirAll(file.name, 0o777); err != nil {
			if errors {
				out.reply(transferErrorFromIO(err, "Failed to create directory").forFile(cmd.fileID).reply(cmd.id))
			}
		} else if ack {
			out.reply(statusFtc(cmd.id, cmd.fileID, "OK", file.displayName(), -1, transmissionSimple))
		}
		session.files[cmd.fileID] = file
		return
	}
	size := int64(-1)
	if info, err := os.Lstat(file.name); err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
		size = info.Size()
	}
	patches := cmd.ttype == transmissionRsync && cmd.ftype == fileRegular && size > -1
	if patches {
		file.ttype = transmissionRsync
		file.blockSize = blockSizeForFileSize(uint64(size))
		session.pendingSignatures = append(session.pendingSignatures, pendingSignature{
			fileID: cmd.fileID,
			path:   file.name,
			size:   uint64(size),
		})
	}
	if ack {
		out.reply(statusFtc(cmd.id, cmd.fileID, "STARTED", file.displayName(), size, file.ttype))
	}
	session.files[cmd.fileID] = file
}

func (t *Transfers) receiveData(cmd *ftc, out *transferOut) {
	isLast := cmd.action == actEndData
	session := t.receives[cmd.id]
	if session == nil {
		return
	}
	ack, errors := session.ack, session.errors
	file, exists := session.files[cmd.fileID]
	if !exists {
		if errors {
			err := newTransferError("EINVAL", "Cannot write to a file without first starting it").forFile(cmd.fileID)
			out.reply(err.reply(cmd.id))
		}
		return
	}
	delete(session.files, cmd.fileID)
	before := file.bytesWritten
	if !file.failed {
		if err := file.writeData(session.files, cmd.data, isLast); err == nil {
			if ack {
				if file.closed {
					out.reply(statusFtc(cmd.id, file.fileID, "OK", file.displayName(), int64(file.bytesWritten), transmissionSimple))
				} else if file.bytesWritten > before {
					out.reply(statusFtc(cmd.id, file.fileID, "PROGRESS", "", int64(file.bytesWritten), transmissionSimple))
				}
			}
		} else {
			file.failed = true
			file.cleanup()
			if errors {
				out.reply(transferErrorFromIO(err, "Failed to write to file").forFile(cmd.fileID).reply(cmd.id))
			}
		}
	}
	session.files[cmd.fileID] = file
}

func (t *Transfers) finishReceive(id string, out *transferOut) {
	session := t.receives[id]
	if session == nil {
		return
	}
	var directories []*destFile
	for _, file := range session.files {
		if file.ftype == fileDirectory {
			directories = append(directories, file)
		}
	}
	sort.SliceStable(directories, func(i, j int) bool {
		return len(directories[i].name) > len(directories[j].name)
	})
	for _, dir := range directories {
		_ = dir.applyMetadata(false)
	}
	t.dropReceive(id, true, out)
}

func (t *Transfers) handleSend(cmd *ftc, out *transferOut) {
	session, exists := t.sends[cmd.id]
	if !exists {
		if cmd.action != actReceive || len(t.sends) >= maxActiveSessions {
			return
		}
		session = newActiveSend(cmd, t.now())
		t.sends[cmd.id] = session
		t.startSend(cmd, out)
		return
	}
	if cmd.action == actReceive {
		t.dropSend(cmd.id, false, out)
		return
	}
	switch cmd.action {
	case actFile:
		t.handleSendFile(cmd, out)
		return
	case actData, actEndData:
		t.addSignature(cmd, out)
		t.drainSend(cmd.id, out)
	case actStatus, actFinish:
		t.dropSend(cmd.id, true, out)
		return
	}
	if !session.accepted {
		t.dropSend(cmd.id, false, out)
		return
	}
	session.lastActivity = t.now()
	if cmd.action == actCancel {
		if session.ack {
			out.reply(statusFtc(cmd.id, "", "CANCELED", "", -1, transmissionSimple))
		}
		t.dropSend(cmd.id, false, out)
	}
}

func (t *Transfers) handleSendFile(cmd *ftc, out *transferOut) {
	session := t.sends[cmd.id]
	if session == nil {
		return
	}
	if session.metadataSent {
		if err := session.addFile(cmd); err != nil {
			if session.errors {
				out.reply(err.forFile(cmd.fileID).reply(cmd.id))
			}
			t.dropSend(cmd.id, false, out)
		}
		return
	}
	if len(session.fileSpecs) > maxFileSpecs || session.specComplete() {
		if session.errors {
			out.reply(newTransferError("EINVAL", "Too many file specs").reply(cmd.id))
		}
		t.dropSend(cmd.id, false, out)
		return
	}
	session.fileSpecs = append(session.fileSpecs, fileSpec{fileID: cmd.fileID, name: cmd.name})
	accepted, complete := session.accepted, session.specComplete()
	if accepted && complete {
		t.sendMetadata(cmd.id, out)
	} else if !accepted && complete && !session.asked {
		t.askOutgoing(cmd, out)
	}
}

func (t *Transfers) askOutgoing(cmd *ftc, out *transferOut) {
	session := t.sends[cmd.id]
	if session == nil {
		return
	}
	expected := session.expected
	paths := make([]TransferPath, 0, len(session.fileSpecs))
	for _, spec := range session.fileSpecs {
		resolved := spec.name
		if path, err := resolvePath(spec.name, t.home); err == nil {
			resolved = pathToProtocolString(path)
		}
		paths = append(paths, TransferPath{FileID: spec.fileID, Requested: spec.name, Resolved: resolved})
	}
	session.asked = true
	out.ask(TransferRequest{
		ID:            cmd.id,
		Direction:     Outgoing,
		ExpectedPaths: expected,
		Paths:         paths,
	})
}

func (t *Transfers) startSend(cmd *ftc, out *transferOut) {
	if allowed, present := t.bypassAllows(cmd.id, cmd.bypass); present {
		t.confirmSend(cmd.id, allowed, out)
		return
	}
	if session := t.sends[cmd.id]; session != nil && session.specComplete() {
		t.askOutgoing(cmd, out)
	}
}

func (t *Transfers) confirmSend(id string, allow bool, out *transferOut) {
	session := t.sends[id]
	if session == nil || session.accepted {
		return
	}
	ack, errors := session.ack, session.errors
	session.asked = false
	if !allow {
		if errors {
			out.reply(newTransferError("EPERM", "User refused the transfer").reply(id))
		}
		t.dropSend(id, false, out)
		return
	}
	session.accepted = true
	if ack {
		out.reply(statusFtc(id, "", "OK", "", -1, transmissionSimple))
	}
	if session.specComplete() {
		t.sendMetadata(id, out)
	}
}

func (t *Transfers) addSignature(cmd *ftc, out *transferOut) {
	isLast := cmd.action == actEndData
	session := t.sends[cmd.id]
	if session == nil {
		return
	}
	errors := session.errors
	var err *transferError
	file := session.queuedByID(cmd.fileID)
	if file == nil {
		err = newTransferError("EINVAL", "Signature data for unknown file_id: "+cmd.fileID)
	} else {
		err = file.addSignature(cmd.fileID, cmd.data, isLast)
	}
	if err != nil {
		if errors {
			out.reply(err.reply(cmd.id))
		}
		t.dropSend(cmd.id, false, out)
	}
}

func (t *Transfers) sendMetadata(id string, out *transferOut) {
	session := t.sends[id]
	if session == nil || session.metadataSent {
		return
	}
	errors := session.errors
	sent := false
	for _, item := range listFiles(session.fileSpecs, t.home) {
		sent = true
		if item.err != nil {
			if errors {
				out.reply(item.err.reply(id))
			}
			continue
		}
		item.ftc.id = id
		out.reply(item.ftc)
		session.listed[item.ftc.name] = true
	}
	if sent {
		session.metadataSent = true
		out.reply(statusFtc(id, "", "OK", pathToProtocolString(t.home), -1, transmissionSimple))
		return
	}
	if errors {
		out.reply(statusFtc(id, "", "ENOENT:No files found", "", -1, transmissionSimple))
	}
	t.dropSend(id, false, out)
}

func (t *Transfers) drain(out *transferOut) {
	receiveIDs := make([]string, 0, len(t.receives))
	for id := range t.receives {
		receiveIDs = append(receiveIDs, id)
	}
	sort.Strings(receiveIDs)
	for _, id := range receiveIDs {
		for out.hasRoom() && t.drainSignature(id, out) {
		}
	}
	sendIDs := make([]string, 0, len(t.sends))
	for id := range t.sends {
		sendIDs = append(sendIDs, id)
	}
	sort.Strings(sendIDs)
	for _, id := range sendIDs {
		t.drainSend(id, out)
	}
}

func (t *Transfers) drainSend(id string, out *transferOut) {
	for out.hasRoom() {
		session := t.sends[id]
		if session == nil {
			return
		}
		if session.pending == nil {
			ok, err := takeChunk(session)
			if err != nil {
				errors := session.errors
				fileID := ""
				if session.active != nil {
					fileID = session.active.fileID
				}
				if errors {
					out.reply(transferErrorFromIO(err, "Failed to read data from file").forFile(fileID).reply(id))
				}
				t.dropSend(id, false, out)
				return
			}
			if !ok {
				return
			}
		}
		pending := session.pending
		if pending == nil {
			return
		}
		take := min(maxChunk, len(pending.data))
		piece := append([]byte(nil), pending.data[:take]...)
		pending.data = pending.data[take:]
		last := len(pending.data) == 0
		end := last && pending.end
		action := actData
		if end {
			action = actEndData
		}
		ftc := newFtc(action, id)
		ftc.fileID = pending.fileID
		ftc.data = piece
		out.bulkReply(ftc, take)
		if last {
			session.pending = nil
		}
	}
}

func (t *Transfers) drainSignature(id string, out *transferOut) bool {
	session := t.receives[id]
	if session == nil {
		return false
	}
	if session.signature == nil {
		if len(session.pendingSignatures) == 0 {
			return false
		}
		pending := session.pendingSignatures[0]
		session.pendingSignatures = session.pendingSignatures[1:]
		file, err := os.Open(pending.path)
		if err != nil {
			if session.errors {
				out.reply(transferErrorFromIO(err, "Failed to open file to read signature").forFile(pending.fileID).reply(id))
			}
			return true
		}
		session.signature = &activeSignature{fileID: pending.fileID, sig: newSignature(file, pending.size)}
	}
	scratch := session.scratch[:0]
	more, err := session.signature.sig.nextChunk(&scratch)
	if err != nil {
		fileID := session.signature.fileID
		session.signature.sig.close()
		session.signature = nil
		session.scratch = scratch[:0]
		if session.errors {
			out.reply(transferErrorFromIO(err, "Failed to read signature").forFile(fileID).reply(id))
		}
		return true
	}
	if more {
		ftc := newFtc(actData, id)
		ftc.fileID = session.signature.fileID
		ftc.data = append([]byte(nil), scratch...)
		out.bulkReply(ftc, len(scratch))
		session.scratch = scratch[:0]
		return true
	}
	ftc := newFtc(actEndData, id)
	ftc.fileID = session.signature.fileID
	session.signature.sig.close()
	session.signature = nil
	session.scratch = scratch[:0]
	out.reply(ftc)
	return true
}

func (t *Transfers) bypassAllows(id, bypass string) (bool, bool) {
	if bypass == "" {
		return false, false
	}
	scheme, digest, ok := strings.Cut(bypass, ":")
	if !ok {
		return false, true
	}
	if scheme != "sha256" {
		return false, true
	}
	if t.bypassPassword == nil {
		return false, true
	}
	expected := sha256Hex(id + ";" + *t.bypassPassword)
	return strings.EqualFold(expected, digest), true
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func takeChunk(session *activeSend) (bool, error) {
	if session.active == nil {
		index := session.nextReady()
		if index < 0 {
			return false, nil
		}
		file := session.queued[index]
		copy(session.queued[index:], session.queued[index+1:])
		session.queued[len(session.queued)-1] = nil
		session.queued = session.queued[:len(session.queued)-1]
		session.active = file
	}
	file := session.active
	session.active = nil
	var payload []byte
	isLast, err := file.nextChunk(&payload)
	if err != nil {
		session.active = file
		return false, err
	}
	if len(payload) == 0 && !isLast {
		session.active = file
		return false, nil
	}
	session.pending = &pendingChunk{fileID: file.fileID, data: payload, end: isLast}
	if isLast {
		file.close()
	} else {
		session.active = file
	}
	return true, nil
}
