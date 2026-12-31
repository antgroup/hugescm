//go:build !unix

package procosta

import "errors"

// Adopt reports that in-place PTY adoption is unavailable on this platform.
func (m *Manager) Adopt(token string, fd, pid int, cols, rows uint16, title string) (*Session, error) {
	return nil, errors.ErrUnsupported
}

// HandoffFD reports that this platform cannot hand off a PTY master descriptor.
func (s *Session) HandoffFD() (int, error) { return -1, errors.ErrUnsupported }

// SetHandoffCloseOnExec reports that this platform cannot hand off a PTY master descriptor.
func (s *Session) SetHandoffCloseOnExec(on bool) error { return errors.ErrUnsupported }
