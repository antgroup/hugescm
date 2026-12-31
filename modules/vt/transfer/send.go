package transfer

import (
	"io"
	"os"
	"time"
)

// sourceFile is one file of an outgoing transfer session, read block by block.
type sourceFile struct {
	fileID              string
	waitingForSignature bool
	transmitted         bool
	size                uint64
	file                *os.File
	hasTarget           bool
	target              []byte
	zip                 *zlibCompressor
	differ              *differ
	scratch             []byte
}

func newSourceFile(cmd *ftc) (*sourceFile, error) {
	path := cmd.name
	meta, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if meta.IsDir() {
		return nil, kindErr(kindInvalid, "Cannot send a directory")
	}
	f := &sourceFile{
		fileID:              cmd.fileID,
		waitingForSignature: cmd.ttype == transmissionRsync,
		size:                uint64(meta.Size()),
	}
	if meta.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return nil, err
		}
		f.hasTarget = true
		f.target = []byte(target)
		return f, nil
	}
	handle, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if cmd.compression == compressionZlib {
		f.zip = newZlibCompressor()
	}
	if f.waitingForSignature {
		f.differ = newDiffer(handle)
	} else {
		f.file = handle
	}
	return f, nil
}

func (f *sourceFile) close() {
	if f.file != nil {
		_ = f.file.Close()
		f.file = nil
	}
	if f.differ != nil {
		f.differ.close()
		f.differ = nil
	}
}

func (f *sourceFile) ready() bool { return !f.transmitted && !f.waitingForSignature }

func (f *sourceFile) addSignature(fileID string, data []byte, isLast bool) *transferError {
	if f.differ == nil {
		return newTransferError("EINVAL", "Signature data for file that is not using rsync: "+fileID)
	}
	if err := f.differ.addSignatureData(data); err != nil {
		return transferErrorFromIO(err, "Failed to read signature")
	}
	if isLast {
		if err := f.differ.finishSignatureData(); err != nil {
			return transferErrorFromIO(err, "Failed to read signature")
		}
		f.waitingForSignature = false
	}
	return nil
}

func (f *sourceFile) nextChunk(out *[]byte) (bool, error) {
	*out = (*out)[:0]
	raw := f.scratch[:0]
	filled, err := f.fill(&raw)
	if err != nil {
		f.scratch = raw[:0]
		return false, err
	}
	if f.zip != nil {
		f.zip.compress(raw[:filled], out)
		if f.transmitted {
			f.zip.finish(out)
		}
	} else {
		*out = append(*out, raw[:filled]...)
	}
	f.scratch = raw[:0]
	return f.transmitted, nil
}

func (f *sourceFile) fill(raw *[]byte) (int, error) {
	*raw = (*raw)[:0]
	if f.hasTarget {
		*raw = append(*raw, f.target...)
		f.transmitted = true
		return len(*raw), nil
	}
	if f.differ != nil {
		hasMore := true
		for hasMore && len(*raw) == 0 {
			ok, err := f.differ.nextOp(raw)
			if err != nil {
				return 0, err
			}
			hasMore = ok
		}
		if !hasMore {
			f.transmitted = true
		}
		return len(*raw), nil
	}
	if f.file == nil {
		f.transmitted = true
		return 0, nil
	}
	const chunk = 1 << 20
	if cap(*raw) < chunk {
		*raw = make([]byte, chunk)
	} else {
		*raw = (*raw)[:chunk]
	}
	filled := 0
	for filled < len(*raw) {
		n, err := f.file.Read((*raw)[filled:])
		if n > 0 {
			filled += n
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			if isInterrupted(err) {
				continue
			}
			*raw = (*raw)[:filled]
			return filled, err
		}
		if n == 0 {
			break
		}
	}
	pos, _ := f.file.Seek(0, io.SeekCurrent)
	if filled == 0 || uint64(pos) >= f.size {
		f.transmitted = true
	}
	*raw = (*raw)[:filled]
	return filled, nil
}

// pendingSignature is one incoming file whose rsync signature still has to be sent.
type pendingSignature struct {
	fileID string
	path   string
	size   uint64
}

// pendingChunk is a generated chunk of outgoing file data waiting to be split into commands.
type pendingChunk struct {
	fileID string
	data   []byte
	end    bool
}

type fileSpec struct {
	fileID string
	name   string
}

// activeSend is a session in which the remote reads files from this machine.
type activeSend struct {
	expected     int
	accepted     bool
	asked        bool
	ack          bool
	errors       bool
	lastActivity time.Time
	fileSpecs    []fileSpec
	queued       []*sourceFile
	active       *sourceFile
	pending      *pendingChunk
	metadataSent bool
	listed       map[string]bool
}

func newActiveSend(cmd *ftc, now time.Time) *activeSend {
	expected := 0
	if cmd.size > 0 {
		if cmd.size > int64(int(^uint(0)>>1)) {
			expected = int(^uint(0) >> 1)
		} else {
			expected = int(cmd.size)
		}
	}
	return &activeSend{
		expected:     expected,
		ack:          cmd.quiet < 1,
		errors:       cmd.quiet < 2,
		lastActivity: now,
		listed:       make(map[string]bool),
	}
}

func (s *activeSend) specComplete() bool { return s.expected <= len(s.fileSpecs) }

func (s *activeSend) queuedByID(fileID string) *sourceFile {
	for _, f := range s.queued {
		if f.fileID == fileID {
			return f
		}
	}
	return nil
}

func (s *activeSend) nextReady() int {
	for i, f := range s.queued {
		if f.ready() {
			return i
		}
	}
	return -1
}

func (s *activeSend) addFile(cmd *ftc) *transferError {
	if len(s.queued) > maxQueuedFiles {
		return newTransferError("EINVAL", "Too many queued files")
	}
	if !s.listed[cmd.name] {
		return newTransferError("EPERM", "File was not in the approved listing")
	}
	f, err := newSourceFile(cmd)
	if err != nil {
		return transferErrorFromIO(err, "Failed to add send file").forFile(cmd.fileID)
	}
	kept := s.queued[:0]
	for _, old := range s.queued {
		if old.fileID == cmd.fileID {
			old.close()
			continue
		}
		kept = append(kept, old)
	}
	s.queued = append(kept, f)
	return nil
}

func (s *activeSend) cleanup() {
	if s.active != nil {
		s.active.close()
		s.active = nil
	}
	for _, f := range s.queued {
		f.close()
	}
	s.queued = nil
	s.pending = nil
}
