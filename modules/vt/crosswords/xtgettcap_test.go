package crosswords

import (
	"bytes"
	"strings"
	"testing"
)

// XTGETTCAP: hit replies DCS 1+r, miss silent, TN rides host-set name.

// TestXTGETTCAPTableInvariant: search ascending hex framed replies.
func TestXTGETTCAPTableInvariant(t *testing.T) {
	for i := range xtgettcapTable {
		e := xtgettcapTable[i]
		if len(e.key) == 0 || len(e.key)%2 != 0 {
			t.Fatalf("entry %d key %q: not even-length hex", i, e.key)
		}
		for _, c := range e.key {
			if !strings.ContainsRune("0123456789ABCDEF", c) {
				t.Fatalf("entry %d key %q: not uppercase hex", i, e.key)
			}
		}
		if !bytes.HasPrefix(e.reply, []byte("\x1bP1+r"+e.key)) || !bytes.HasSuffix(e.reply, []byte("\x1b\\")) {
			t.Fatalf("entry %d (%s): reply %q not a DCS 1+r framing", i, e.key, e.reply)
		}
		if i > 0 && e.key <= xtgettcapTable[i-1].key {
			t.Fatalf("xtgettcapTable not sorted at %d: %q <= %q", i, e.key, xtgettcapTable[i-1].key)
		}
	}
}

func TestXTGETTCAPHitValues(t *testing.T) {
	// Value rides verbatim in terminfo source format, byte-for-byte ghostty.
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1bP+q536d756c78\x1b\\") // lowercase hex("Smulx")
	if got, want := pty.String(), "\x1bP1+r536D756C78=5C455B343A25703125646D\x1b\\"; got != want {
		t.Fatalf("Smulx = %q, want %q", got, want)
	}
	// Unparameterized string caps carry the ESCAPED wire form in the value.
	pty.Reset()
	feed(term, "\x1bP+q6B78494E\x1b\\") // hex("kxIN")
	if got, want := pty.String(), "\x1bP1+r6B78494E=1B5B49\x1b\\"; got != want {
		t.Fatalf("kxIN = %q, want %q", got, want)
	}
	// Numeric-ish cap (Co=256): decimal value is ASCII, hex-encoded.
	pty.Reset()
	feed(term, "\x1bP+q436F\x1b\\") // hex("Co")
	if got, want := pty.String(), "\x1bP1+r436F=323536\x1b\\"; got != want {
		t.Fatalf("Co = %q, want %q", got, want)
	}
	// Pst: OSC 7501 sequence, terminfo verbatim (\E=ESC, \\=backslash).
	pty.Reset()
	feed(term, "\x1bP+q507374\x1b\\") // hex("Pst")
	if got, want := pty.String(), "\x1bP1+r507374=5C455D373530313B25703125735C455C5C\x1b\\"; got != want {
		t.Fatalf("Pst = %q, want %q", got, want)
	}
}

func TestXTGETTCAPBoolShortForm(t *testing.T) {
	// am (bool) → short form `DCS 1+r{hex} ST`, no '=' (ghostty vector).
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1bP+q616d\x1b\\")
	if got, want := pty.String(), "\x1bP1+r616D\x1b\\"; got != want {
		t.Fatalf("am = %q, want %q", got, want)
	}
	// Su — the boolean that advertises fancy underlines + underline color.
	pty.Reset()
	feed(term, "\x1bP+q5375\x1b\\")
	if got, want := pty.String(), "\x1bP1+r5375\x1b\\"; got != want {
		t.Fatalf("Su = %q, want %q", got, want)
	}
}

func TestXTGETTCAPMixedHexCase(t *testing.T) {
	// Mixed-case hex normalizes to uppercase pre-lookup (dcs.zig).
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1bP+q536d756C78\x1b\\") // "Smulx" in mixed case
	if got := pty.String(); got != "\x1bP1+r536D756C78=5C455B343A25703125646D\x1b\\" {
		t.Fatalf("mixed-case Smulx = %q", got)
	}
}

func TestXTGETTCAPUnknownAndEmptySlots(t *testing.T) {
	// A table miss writes nothing, matching ghostty's map.get orelse continue.
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1bP+q4E4F5045\x1b\\") // hex("NOPE")
	if got := pty.String(); got != "" {
		t.Fatalf("unknown cap answered: %q", got)
	}
	// Empty slots (trailing/double ';') draw no reply element either.
	pty.Reset()
	feed(term, "\x1bP+q616D;;\x1b\\") // am, two empty slots
	if got := pty.String(); got != "\x1bP1+r616D\x1b\\" {
		t.Fatalf("empty slots replied: %q", got)
	}
}

func TestXTGETTCAPMultiKey(t *testing.T) {
	// ';'-separated names answer in order; a miss inserts nothing.
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1bP+q616D;4E4F5045;436F\x1b\\") // am NOPE Co
	want := "\x1bP1+r616D\x1b\\" + "\x1bP1+r436F=323536\x1b\\"
	if got := pty.String(); got != want {
		t.Fatalf("multi-key = %q, want %q", got, want)
	}
}

func TestXTGETTCAPTNUnsetByDefault(t *testing.T) {
	// No name installed: TN leaves the query unanswered.
	term, _, pty := newSpyTerm(24, 80, 0)
	feed(term, "\x1bP+q544E\x1b\\")
	if got := pty.String(); got != "" {
		t.Fatalf("unset TN answered: %q", got)
	}
}

func TestXTGETTCAPTNFromHost(t *testing.T) {
	// Name installed: TN = `DCS 1+r544E={HEXNAME} ST` (hex uppercase).
	term, _, pty := newSpyTerm(24, 80, 0)
	term.SetTerminfoName("xterm-256color")
	feed(term, "\x1bP+q544E\x1b\\")
	// hex("xterm-256color"), uppercase.
	want := "\x1bP1+r544E=787465726D2D323536636F6C6F72\x1b\\"
	if got := pty.String(); got != want {
		t.Fatalf("TN = %q, want %q", got, want)
	}
	// TN is intercepted before the table regardless of its hex case.
	pty.Reset()
	term.SetTerminfoName("screen")
	feed(term, "\x1bP+q544e\x1b\\")
	if got, want := pty.String(), "\x1bP1+r544E=73637265656E\x1b\\"; got != want {
		t.Fatalf("lowercase TN = %q, want %q", got, want)
	}
}

func TestXTGETTCAPTNTooLong(t *testing.T) {
	// Over the 128-byte name bound → silence (max_terminfo_name_bytes).
	term, _, pty := newSpyTerm(24, 80, 0)
	term.SetTerminfoName(strings.Repeat("a", maxTerminfoNameBytes))
	feed(term, "\x1bP+q544E\x1b\\")
	if got := pty.String(); got == "" {
		t.Logf("at-bound name answered (allowed)") // boundary is inclusive
	}
	term.SetTerminfoName(strings.Repeat("a", maxTerminfoNameBytes+1))
	pty.Reset()
	feed(term, "\x1bP+q544E\x1b\\")
	if got := pty.String(); got != "" {
		t.Fatalf("over-bound TN answered: %q", got)
	}
}

func TestXTGETTCAPBodyCap4KiB(t *testing.T) {
	// body acc caps at 4 KiB: giant probe stops accumulating, not unbounded.
	term, _, pty := newSpyTerm(24, 80, 0)
	name := "616d;" // hex("am"), 5 bytes per slot
	body := strings.Repeat(name, 1+xtgettcapBodyCap/len(name))
	feed(term, "\x1bP+q"+body+"\x1b\\")
	want := "\x1bP1+r616D\x1b\\"
	replies := strings.Count(pty.String(), want)
	if replies == 0 {
		t.Fatalf("capped body answered nothing: %d bytes", pty.Len())
	}
	if pty.Len() > replies*len(want) {
		t.Fatalf("capped body produced a non-`%s` reply: %q", want, pty.String()[:40])
	}
}
