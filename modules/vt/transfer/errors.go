package transfer

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

type errorKind uint8

const (
	kindInvalid errorKind = iota
	kindIsDir
	kindNotDir
	kindNotExist
	kindPermission
	kindAlreadyExists
)

// localError is a protocol-level failure with a kind mapped to an errno name.
type localError struct {
	kind errorKind
	msg  string
}

func (e *localError) Error() string { return e.msg }

func invalidError(format string, args ...any) error {
	return &localError{kind: kindInvalid, msg: fmt.Sprintf(format, args...)}
}

func kindErr(kind errorKind, msg string) error {
	return &localError{kind: kind, msg: msg}
}

// transferError is a failed transfer step rendered as a protocol status string.
type transferError struct {
	code   string
	msg    string
	fileID string
}

func newTransferError(code, msg string) *transferError {
	return &transferError{code: code, msg: msg}
}

func transferErrorFromIO(err error, msg string) *transferError {
	if errors.Is(err, os.ErrNotExist) {
		return newTransferError("ENOENT", msg)
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return newTransferError(errnoName(errno), msg)
	}
	if local, ok := errors.AsType[*localError](err); ok {
		code := "EINVAL"
		switch local.kind {
		case kindIsDir:
			code = "EISDIR"
		case kindNotDir:
			code = "ENOTDIR"
		case kindNotExist:
			code = "ENOENT"
		case kindPermission:
			code = "EPERM"
		case kindAlreadyExists:
			code = "EEXIST"
		}
		return newTransferError(code, local.msg)
	}
	switch {
	case errors.Is(err, os.ErrPermission):
		return newTransferError("EPERM", err.Error())
	case errors.Is(err, os.ErrNotExist):
		return newTransferError("ENOENT", err.Error())
	case errors.Is(err, os.ErrExist):
		return newTransferError("EEXIST", err.Error())
	}
	return newTransferError("EINVAL", err.Error())
}

func (e *transferError) forFile(fileID string) *transferError {
	c := *e
	c.fileID = fileID
	return &c
}

func (e *transferError) status() string {
	if e.msg == "" {
		return e.code
	}
	return e.code + ":" + e.msg
}

func (e *transferError) reply(id string) ftc {
	return statusFtc(id, e.fileID, e.status(), "", -1, transmissionSimple)
}
