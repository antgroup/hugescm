package vt

// glossary_snapshot_test.go drives the Glyph Protocol registrations through the real parser path (Surface.Inject → APC) and pins the RenderState snapshot lane: entries ride the version stamp, a mutation reloads the slice, and RIS leaves the snapshot empty with the same stamping contract.

import (
	"testing"
)

func TestRenderStateGlossarySnapshot(t *testing.T) {
	s := newTestSurface(t, 40, 8)
	rs := NewRenderState(s)

	s.Inject([]byte("\x1b_25a1;r;cp=100000;AAAAAAAAAAAAAA==\x1b\\"))
	rs.Update()
	if s.term.GlossaryVersion() == 0 {
		t.Fatal("register did not bump the version stamp")
	}
	list := rs.Glossary()
	if len(list) != 1 || list[0].CP != 0x100000 || len(list[0].Record) != 10 || list[0].UPM != 1000 || list[0].Width != 1 {
		t.Fatalf("snapshot entries = %+v", list)
	}
	if len(rs.Glossary()[0].Record) == 0 {
		t.Fatal("record bytes lost in the snapshot")
	}

	// No mutation: the next Update keeps the same slice identity (stamp diff).
	before := rs.Glossary()
	rs.Update()
	if &rs.glossary[0] != &before[0] {
		t.Fatal("stampless Update rebuilt the glossary slice")
	}

	// Mutate: overwrite rebases and the snapshot reloads.
	s.Inject([]byte("\x1b_25a1;r;cp=100001;AAAAAAAAAAAAAA==\x1b\\"))
	rs.Update()
	if len(rs.Glossary()) != 2 || rs.Glossary()[0].CP != 0x100000 || rs.Glossary()[1].CP != 0x100001 {
		t.Fatalf("post-register snapshot = %+v", rs.Glossary())
	}

	// One-slot clear reloads down.
	s.Inject([]byte("\x1b_25a1;c;cp=100000\x1b\\"))
	rs.Update()
	if len(rs.Glossary()) != 1 || rs.Glossary()[0].CP != 0x100001 {
		t.Fatalf("post-clear snapshot = %+v", rs.Glossary())
	}

	// RIS empties the glossary and the snapshot follows.
	s.Inject([]byte("\x1bc"))
	rs.Update()
	if len(rs.Glossary()) != 0 || rs.GlossaryStamp() == 0 {
		t.Fatalf("post-RIS snapshot = %+v stamp=%d", rs.Glossary(), rs.GlossaryStamp())
	}
}
