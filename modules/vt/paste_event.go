package vt

import (
	"crypto/rand"
	"encoding/base64"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// ProgramStatusCurrent selects the root record, else the most urgent child.
func ProgramStatusCurrent(records []ProgramStatusRecord) (ProgramStatusRecord, bool) {
	return crosswords.ProgramStatusCurrent(records)
}

// PasteEvents reports whether the program enabled mode 5522 paste events.
func (s *Surface) PasteEvents() bool {
	if s.reent.detect("PasteEvents") {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Mode().Has(crosswords.ModePasteEvents)
}

// SendPasteEvent announces a paste to a mode-5522 program; false when the mode is off.
func (s *Surface) SendPasteEvent(target crosswords.KittyClipLocation, data []crosswords.KittyClipContent) (bool, error) {
	if s.reent.detect("SendPasteEvent") {
		return false, ErrReentrantSurfaceCall
	}
	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		return false, err
	}
	password := base64.RawURLEncoding.EncodeToString(key[:])
	packets := func() []byte {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.term.Mode().Has(crosswords.ModePasteEvents) {
			return nil
		}
		return s.term.PasteEvent(target, data, password)
	}()
	if packets == nil {
		return false, nil
	}
	_, _ = s.out.Write(packets)
	return true, nil
}
