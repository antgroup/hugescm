package conosta

import (
	"encoding/binary"
	"testing"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

// aKeyRecord builds a KEY_EVENT INPUT_RECORD carrying one ASCII byte.
func aKeyRecord(ch byte) []byte {
	rec := make([]byte, inputRecordSize)
	binary.LittleEndian.PutUint16(rec[0:], inputKeyEvent)
	binary.LittleEndian.PutUint32(rec[4:], 1) // key down
	binary.LittleEndian.PutUint16(rec[8:], 1) // repeat count
	rec[inputCharOffset] = ch
	return rec
}

// aOtherRecord builds a non-KEY INPUT_RECORD of the given type.
func aOtherRecord(typ uint16) []byte {
	rec := make([]byte, inputRecordSize)
	binary.LittleEndian.PutUint16(rec[0:], typ)
	return rec
}

// recordChar returns a converted record's UTF-16 character.
func recordChar(rec []byte) uint16 { return binary.LittleEndian.Uint16(rec[inputCharOffset:]) }

// TestConvertWriteInputAASCII: single-byte ASCII records become their Unicode char.
func TestConvertWriteInputAASCII(t *testing.T) {
	var lead inputLead
	out := convertWriteConsoleInputA(aKeyRecord('a'), 65001, &lead)
	if len(out) != inputRecordSize || recordChar(out) != 'a' {
		t.Fatalf("converted = %v, want one 'a' record", out)
	}
	var raw [inputRecordSize]byte
	copy(raw[:], out)
	k, ok := vtinput.ParseRecord(raw)
	if !ok || k.Char != 'a' {
		t.Fatalf("parsed = %+v ok=%v, want char a", k, ok)
	}
}

// TestConvertWriteInputADBCSPair: a two-byte DBCS character becomes one wide record.
func TestConvertWriteInputADBCSPair(t *testing.T) {
	var lead inputLead
	out := convertWriteConsoleInputA(append(aKeyRecord(0xD6), aKeyRecord(0xD0)...), 936, &lead)
	if len(out) != inputRecordSize {
		t.Fatalf("converted = %d records, want 1", len(out)/inputRecordSize)
	}
	if got := recordChar(out); got != '中' {
		t.Fatalf("char = %#x, want U+4E2D", got)
	}
	if lead.ok {
		t.Fatal("pair left a carried lead")
	}
}

// TestConvertWriteInputACarriesLead: a trailing lead byte waits for the next call.
func TestConvertWriteInputACarriesLead(t *testing.T) {
	var lead inputLead
	if out := convertWriteConsoleInputA(aKeyRecord(0xD6), 936, &lead); len(out) != 0 {
		t.Fatalf("first call emitted %d bytes, want none", len(out))
	}
	if !lead.ok {
		t.Fatal("lead was not carried")
	}
	if out := convertWriteConsoleInputA(nil, 936, &lead); len(out) != 0 || !lead.ok {
		t.Fatal("an empty call must keep the lead")
	}
	out := convertWriteConsoleInputA(aKeyRecord(0xD0), 936, &lead)
	if len(out) != inputRecordSize || recordChar(out) != '中' {
		t.Fatalf("carried pair = %v, want one 中 record", out)
	}
	if lead.ok {
		t.Fatal("carried lead was not consumed")
	}
}

// TestConvertWriteInputADropsLeadBeforeNonKey: conhost drops a lead followed by a non-KEY record.
func TestConvertWriteInputADropsLeadBeforeNonKey(t *testing.T) {
	var lead inputLead
	convertWriteConsoleInputA(aKeyRecord(0xD6), 936, &lead)
	out := convertWriteConsoleInputA(aOtherRecord(2), 936, &lead)
	if len(out) != inputRecordSize || inputEventType(out) != 2 {
		t.Fatalf("out = %d records type %d, want the non-KEY record only", len(out)/inputRecordSize, inputEventType(out))
	}
	if lead.ok {
		t.Fatal("lead survived a non-KEY record")
	}
}

// TestConvertWriteInputAUTF8IsPerRecord: CP 65001 has no DBCS leads, so split multibyte sequences decode byte by byte (U+FFFD), matching MultiByteToWideChar.
func TestConvertWriteInputAUTF8IsPerRecord(t *testing.T) {
	var lead inputLead
	in := append(append(aKeyRecord(0xE4), aKeyRecord(0xB8)...), aKeyRecord(0xAD)...)
	out := convertWriteConsoleInputA(in, 65001, &lead)
	if len(out) != 3*inputRecordSize {
		t.Fatalf("converted = %d records, want 3", len(out)/inputRecordSize)
	}
	for i := range 3 {
		if got := recordChar(out[i*inputRecordSize:]); got != 0xFFFD {
			t.Fatalf("record %d = %#x, want U+FFFD", i, got)
		}
	}
}

// TestConvertWriteInputANonKeyPassThrough: other event types keep their bytes.
func TestConvertWriteInputANonKeyPassThrough(t *testing.T) {
	var lead inputLead
	in := aOtherRecord(4)
	out := convertWriteConsoleInputA(in, 65001, &lead)
	if len(out) != inputRecordSize || out[0] != in[0] || out[1] != in[1] {
		t.Fatalf("non-KEY record changed: %v", out)
	}
}
