package conosta

import (
	"encoding/binary"
	"unicode/utf16"
)

// input_a.go converts WriteConsoleInputA's ASCII records to Unicode the way conhost does, carrying DBCS lead bytes across calls.

const (
	inputKeyEvent    = 1  // KEY_EVENT
	inputCharOffset  = 14 // INPUT_RECORD.KeyEvent.uChar (WCHAR/CHAR union)
	inputEventOffset = 0
)

// inputLead is the DBCS lead record carried between WriteConsoleInputA calls.
type inputLead struct {
	rec [inputRecordSize]byte
	ok  bool
}

// convertWriteConsoleInputA rewrites ASCII KEY_EVENT records into Unicode, storing a trailing lead byte in lead.
func convertWriteConsoleInputA(recs []byte, cp uint32, lead *inputLead) []byte {
	n := len(recs) / inputRecordSize
	if n == 0 {
		return nil
	}
	out := make([]byte, 0, len(recs))
	i := 0
	if lead.ok {
		if inputEventType(recs) == inputKeyEvent {
			out = append(out, decodeAInputRecord(lead.rec[:], recs, cp)...)
			i = 1
		}
		lead.ok = false // a lead followed by a non-KEY record is dropped, like conhost
	}
	for ; i < n; i++ {
		rec := recs[i*inputRecordSize : (i+1)*inputRecordSize]
		if inputEventType(rec) != inputKeyEvent {
			out = append(out, rec...)
			continue
		}
		if dbcsLeadByte(cp, rec[inputCharOffset]) {
			if i+1 >= n {
				copy(lead.rec[:], rec)
				lead.ok = true
				break
			}
			trail := recs[(i+1)*inputRecordSize : (i+2)*inputRecordSize]
			if inputEventType(trail) != inputKeyEvent {
				continue // skip the non-KEY trail record; the lead is lost
			}
			out = append(out, decodeAInputRecord(rec, trail, cp)...)
			i++
			continue
		}
		out = append(out, decodeAInputRecord(rec, nil, cp)...)
	}
	return out
}

// inputEventType returns a record's EventType.
func inputEventType(rec []byte) uint16 { return binary.LittleEndian.Uint16(rec[inputEventOffset:]) }

// decodeAInputRecord converts one record (or a lead/trail pair), emitting one event per resulting UTF-16 unit.
func decodeAInputRecord(rec, trail []byte, cp uint32) []byte {
	narrow := []byte{rec[inputCharOffset]}
	if trail != nil {
		narrow = append(narrow, trail[inputCharOffset])
	}
	wide := utf16.Encode([]rune(string(decodeOEM(cp, narrow))))
	out := make([]byte, 0, len(wide)*inputRecordSize)
	for _, u := range wide {
		r := append([]byte(nil), rec...)
		binary.LittleEndian.PutUint16(r[inputCharOffset:], u)
		out = append(out, r...)
	}
	return out
}
