//go:build !darwin && !linux && !(windows && (amd64 || arm64))

package procosta

import (
	"errors"
	"time"
)

type terminal struct {
	done    chan struct{}
	status  ExitStatus
	waitErr error
}

func start(Command, options) (*terminal, error) {
	return nil, &StartError{Stage: StageTerminal, Err: errors.ErrUnsupported}
}

func (*terminal) read([]byte) (int, error)          { return 0, errors.ErrUnsupported }
func (*terminal) readAvailable([]byte) (int, error) { return 0, errors.ErrUnsupported }
func (*terminal) write([]byte) (int, error)         { return 0, errors.ErrUnsupported }
func (*terminal) setReadDeadline(time.Time) error   { return errors.ErrUnsupported }
func (*terminal) setWriteDeadline(time.Time) error  { return errors.ErrUnsupported }
func (*terminal) resize(Size) error                 { return errors.ErrUnsupported }
func (*terminal) size() (Size, error)               { return Size{}, errors.ErrUnsupported }
func (*terminal) pgid() (int, error)                { return 0, errors.ErrUnsupported }
func (*terminal) processEvents() <-chan ProcEvent   { return nil }
func (*terminal) pid() int                          { return 0 }
func (*terminal) reap()                             {}
func (*terminal) close() error                      { return errors.ErrUnsupported }
