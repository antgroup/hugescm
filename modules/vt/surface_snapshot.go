// Render state construction and snapshot/restore entry points.

package vt

// NewRenderState builds a [RenderState] tied to this surface.
func (s *Surface) NewRenderState() *RenderState {
	// Takes no lock to bail from; the hang lands in RenderState.Update, so this is log-only.
	s.reent.detect("NewRenderState")
	return NewRenderState(s)
}

// StateSnapshot serializes the full buffer and terminal modes as a VT replay blob.
func (s *Surface) StateSnapshot() []byte {
	if s.reent.detect("StateSnapshot") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.FormatState()
}

// ParserAtGround reports whether the terminal parser is between sequences, so a byte stream can resume from here.
func (s *Surface) ParserAtGround() bool {
	if s.reent.detect("ParserAtGround") {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.ParserAtGround()
}

// StateSnapshotAtGround returns the state dump and grid size only on a clean parser boundary; a buffered synchronized-update tail is appended so the receiver resumes from the same bytes.
func (s *Surface) StateSnapshotAtGround() (blob []byte, cols, rows int, ok bool) {
	if s.reent.detect("StateSnapshotAtGround") {
		return nil, 0, 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.term.ParserAtGround() {
		return nil, 0, 0, false
	}
	blob = s.term.FormatState()
	blob = append(blob, s.term.SyncTail()...)
	g := s.term.Grid()
	return blob, g.Columns(), g.ScreenLines(), true
}

// StateSnapshotBinary returns the KSS1 v1 binary state at any parser boundary, including completed graphics.
func (s *Surface) StateSnapshotBinary() ([]byte, bool) {
	if s.reent.detect("StateSnapshotBinary") {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.EncodeStateBinary()
}

// StateSnapshotBinarySplit also returns the prefix length that ends after the active screen rows.
func (s *Surface) StateSnapshotBinarySplit() ([]byte, int, bool) {
	if s.reent.detect("StateSnapshotBinarySplit") {
		return nil, 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.EncodeStateBinarySplit()
}

// ApplyStateBinary installs a binary state snapshot into a fresh emulator.
func (s *Surface) ApplyStateBinary(blob []byte) error {
	if s.reent.detect("ApplyStateBinary") {
		return ErrReentrantSurfaceCall
	}
	var err error
	s.lockedAdvanceReplies(func() {
		err = s.term.ApplyStateBinary(blob)
		if err == nil {
			s.shellStatus = s.term.ShellStatus()
		}
	})
	return err
}

// ApplyStateBinaryScreen installs only the visible screen and parser state from a binary snapshot.
func (s *Surface) ApplyStateBinaryScreen(blob []byte) error {
	if s.reent.detect("ApplyStateBinaryScreen") {
		return ErrReentrantSurfaceCall
	}
	var err error
	s.lockedAdvanceReplies(func() {
		err = s.term.ApplyStateBinaryScreen(blob)
		if err == nil {
			s.shellStatus = s.term.ShellStatus()
		}
	})
	return err
}

// ApplyStateBinaryScreenPrefix installs the active screen from a split snapshot prefix.
func (s *Surface) ApplyStateBinaryScreenPrefix(blob []byte) error {
	if s.reent.detect("ApplyStateBinaryScreenPrefix") {
		return ErrReentrantSurfaceCall
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.term.ApplyStateBinaryScreenPrefix(blob); err != nil {
		return err
	}
	s.shellStatus = s.term.ShellStatus()
	return nil
}
