package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// osc_color_test.go — the set/query/reset audit of the OSC 5 / 10..19 / 105 / 113..119 color families. Every probe below is a REAL sequence through parser.Advance (the B1 anchor discipline): the mapping table, the chain parser, the negative forms, and the reply bytes that go back on the PTY.

func TestSpecialColorKindCodes(t *testing.T) {
	// The kind↔OSC-code mapping is the family's public contract: the special attribute colors share OSC 5 (index in the payload, reset via the 105 list), the dynamic colors carry 10..19 and reset via 110..119. Locked exhaustively so an off-by-one in the arithmetic can't slip silently.
	for k := SpecialBold; k <= SpecialHighlightForeground; k++ {
		var set, reset uint16
		if k <= SpecialItalic {
			set, reset = 5, 105
		} else {
			set, reset = uint16(k)+5, uint16(k)+105
		}
		if got := k.oscSetCode(); got != set {
			t.Errorf("kind %d oscSetCode=%d want %d", k, got, set)
		}
		if got := k.oscResetCode(); got != reset {
			t.Errorf("kind %d oscResetCode=%d want %d", k, got, reset)
		}
		// serow renders the highlight pair onto the selection overlay; the exact slot values matter (the App switch + the vt aliases key on them).
		if k == SpecialHighlightBackground && k != 12 {
			t.Errorf("SpecialHighlightBackground = %d want 12 (OSC 17)", k)
		}
		if k == SpecialHighlightForeground && k != 14 {
			t.Errorf("SpecialHighlightForeground = %d want 14 (OSC 19)", k)
		}
	}
	if got := SpecialForeground.queryPrefix(); got != "10" {
		t.Errorf("fg queryPrefix=%q want 10", got)
	}
	if got := SpecialBold.queryPrefix(); got != "5;0" {
		t.Errorf("bold queryPrefix=%q want 5;0", got)
	}
	if got := SpecialItalic.queryPrefix(); got != "5;4" {
		t.Errorf("italic queryPrefix=%q want 5;4", got)
	}
}

func TestOSCParseSpecialEntries(t *testing.T) {
	// 5;0;spec;1;spec — two pairs (query + set).
	entries := parseSpecialEntries([][]byte{[]byte("5"), []byte("0"), []byte("?"), []byte("1"), []byte("rgb:ab/cd/ef")})
	if len(entries) != 2 {
		t.Fatalf("entries=%+v", entries)
	}
	if entries[0].kind != SpecialBold || entries[0].spec != colorQuery || entries[0].prefix != "5;0" {
		t.Fatalf("entry0=%+v", entries[0])
	}
	if entries[1].kind != SpecialUnderline || entries[1].spec != colorSet || entries[1].rgb != (ColorRGB{0xab, 0xcd, 0xef}) {
		t.Fatalf("entry1=%+v", entries[1])
	}
	// Index above the family (5..) stops the parse, keeping the valid prefix — the ghostty u3-cast/enum-range check.
	entries = parseSpecialEntries([][]byte{[]byte("5"), []byte("0"), []byte("#fff"), []byte("5"), []byte("#fff")})
	if len(entries) != 1 || entries[0].kind != SpecialBold {
		t.Fatalf("out-of-family index not stopped at prefix: %+v", entries)
	}
	// Digit separators are refused (ghostty lib/parse_int.zig: "4_2" is not 42).
	if entries := parseSpecialEntries([][]byte{[]byte("5"), []byte("0_1"), []byte("#fff")}); len(entries) != 0 {
		t.Fatalf("digit separator accepted: %+v", entries)
	}
	// A bad RGB spec stops the chain after the good pairs.
	entries = parseSpecialEntries([][]byte{[]byte("5"), []byte("0"), []byte("#fff"), []byte("2"), []byte("nosuchcolor")})
	if len(entries) != 1 {
		t.Fatalf("bad spec did not keep the prefix: %+v", entries)
	}
	// A lone index (missing pair) is a prefix with no entries — parse OK, no-op.
	if entries := parseSpecialEntries([][]byte{[]byte("5"), []byte("0")}); len(entries) != 0 {
		t.Fatalf("lone index: %+v", entries)
	}
}

func TestOSCParseDynamicChain(t *testing.T) {
	// 13 starts at the mouse foreground and walks 13→19 (mouse bg, tek fg/bg, highlight bg, tek cursor, highlight fg). Empty segments are skipped the ghostty tokenize way, so the chain still covers all seven.
	entries, ok := parseDynamicEntries([][]byte{
		[]byte("13"),
		[]byte("#0a0b0c"), []byte(""), []byte("#1a1b1c"),
		[]byte("#2a2b2c"), []byte("#3a3b3c"), []byte("#4a4b4c"),
		[]byte("#5a5b5c"), []byte("#6a6b6c"),
	})
	if !ok || len(entries) != 7 {
		t.Fatalf("chain entries=%d ok=%v", len(entries), ok)
	}
	for i, e := range entries {
		if want := SpecialMouseForeground + SpecialColor(i); e.kind != want {
			t.Errorf("entry%d kind=%d want %d", i, e.kind, want)
		}
	}
	if entries[0].prefix != "13" || entries[len(entries)-1].prefix != "19" {
		t.Fatalf("prefixes=%q..%q", entries[0].prefix, entries[len(entries)-1].prefix)
	}
	// 19 is the chain end: a second spec has nothing to walk onto and is dropped, not wrapped (ghostty DynamicColor.next() == null).
	entries, ok = parseDynamicEntries([][]byte{[]byte("19"), []byte("#0a0a0a"), []byte("#0b0b0b")})
	if !ok || len(entries) != 1 || entries[0].kind != SpecialHighlightForeground {
		t.Fatalf("19 chain: %+v ok=%v", entries, ok)
	}
	// A bad spec stops the walk, keeping the set prefix.
	entries, ok = parseDynamicEntries([][]byte{[]byte("17"), []byte("#0a0b0c"), []byte("bad")})
	if !ok || len(entries) != 1 || entries[0].rgb != (ColorRGB{0x0a, 0x0b, 0x0c}) {
		t.Fatalf("17 chain prefix: %+v ok=%v", entries, ok)
	}
	// Rewrite mid-chain: a query entry is followed by the next kind's set.
	entries, ok = parseDynamicEntries([][]byte{[]byte("14"), []byte("?"), []byte("rgb:0/1/2")})
	if !ok || len(entries) != 2 || entries[0].spec != colorQuery || entries[1].kind != SpecialTekForeground {
		t.Fatalf("query-mid-chain: %+v ok=%v", entries, ok)
	}
	// A non-10..19 base code is not a dynamic chain at all.
	for _, base := range []string{"9", "20", "1x", ""} {
		if _, ok := parseDynamicEntries([][]byte{[]byte(base), []byte("#fff")}); ok {
			t.Errorf("base %q accepted as a dynamic chain", base)
		}
	}
}

func TestOSCParseSpecialReset(t *testing.T) {
	// Empty body → the whole family.
	if all, kinds := parseSpecialReset([][]byte{[]byte("105")}); !all {
		t.Fatalf("empty body: all=%v kinds=%v", all, kinds)
	}
	if all, kinds := parseSpecialReset([][]byte{[]byte("105"), []byte(""), []byte("")}); !all {
		t.Fatalf("empty-segment body: all=%v kinds=%v", all, kinds)
	}
	// A list of valid indices, with the empty/invalid ones SKIPPED (ghostty's reset-side leniency: resets keep going where sets stop). "04" re-pads to 4 (leading zeros decode) and "9"/"0_1" are skipped.
	all, kinds := parseSpecialReset([][]byte{[]byte("105"), []byte("2"), []byte(""), []byte("04"), []byte("9"), []byte("0_1"), []byte("0")})
	if all || len(kinds) != 3 {
		t.Fatalf("list reset: all=%v kinds=%v", all, kinds)
	}
	if kinds[0] != SpecialBlink || kinds[1] != SpecialItalic || kinds[2] != SpecialBold {
		t.Fatalf("kinds=%v (04 must decode to 4 — leading zeros are decimal)", kinds)
	}
	// An all-invalid body resets the WHOLE family too — ghostty's exhaustion branch: "if no parameters are given, we reset the full table" fires when the list ends with nothing valid accumulated, after the skip-invalid leniency (so "105;300;9" is as total as "105").
	if all, kinds := parseSpecialReset([][]byte{[]byte("105"), []byte("5"), []byte("x")}); !all || len(kinds) != 0 {
		t.Fatalf("all-invalid body: all=%v kinds=%v", all, kinds)
	}
}

func TestOSC5SpecialRoundtrip(t *testing.T) {
	term, spy, pty := newSpyTerm(1, 4, 0)
	// Set + real readback of the stored table.
	feed(term, "\x1b]5;0;rgb:11/22/33\x07")
	if c := term.specialColorGet(SpecialBold); c == nil || *c != (ColorRGB{0x11, 0x22, 0x33}) {
		t.Fatalf("bold override=%v", c)
	}
	if !spy.specialSet || spy.specialKind != SpecialBold || *spy.specialRGB != (ColorRGB{0x11, 0x22, 0x33}) {
		t.Fatalf("fan-out: kind=%d set=%v rgb=%v", spy.specialKind, spy.specialSet, spy.specialRGB)
	}
	// Query echoes the request form.
	feed(term, "\x1b]5;0;?\x07")
	if got, want := pty.String(), "\x1b]5;0;rgb:1111/2222/3333\x07"; got != want {
		t.Fatalf("bold query reply=%q want %q", got, want)
	}
	pty.Reset()
	// Set + query + reset a second kind through the shared OSC 5/105 channel. '#ff00ff' decodes through the legacy 2-digit-per-channel form to 255/0/255 (the reply doubles each hex digit — the same encoding as OSC 4/10..12).
	feed(term, "\x1b]5;4;#ff00ff\x07")
	feed(term, "\x1b]5;4;?\x07")
	if got, want := pty.String(), "\x1b]5;4;rgb:ffff/0000/ffff\x07"; got != want {
		t.Fatalf("italic query reply=%q want %q", got, want)
	}
	pty.Reset()
	// 105 with a list resets those; an empty body resets all of the family.
	feed(term, "\x1b]105;4\x07")
	if term.specialColorGet(SpecialItalic) != nil {
		t.Fatal("OSC 105;4 did not clear the italic override")
	}
	feed(term, "\x1b]5;4;?\x07")
	if got := pty.String(); got != "" {
		t.Fatalf("reset query must be silence without a host: %q", got)
	}
	pty.Reset()
	feed(term, "\x1b]105\x07")
	if term.specialColorGet(SpecialBold) != nil {
		t.Fatal("OSC 105 (all) did not clear the bold override")
	}
	// 2 sets + the 105;4 clear + 5 fan-outs from the exhaustive 105.
	if spy.specialSeen != 8 {
		t.Fatalf("fan-outs seen=%d, want 8 (2 sets + 1 listed reset + 5 total resets)", spy.specialSeen)
	}
}

func TestOSCDynamicColors13To19Roundtrip(t *testing.T) {
	term, spy, pty := newSpyTerm(1, 4, 0)
	// Host theme values for the highlight pair — the spied-for default that a program querying an unset kind should see.
	hostBG := ColorRGB{0x33, 0x33, 0x44}
	spy.specialQueryM = map[SpecialColor]*ColorRGB{
		SpecialHighlightBackground: &hostBG,
	}

	feed(term, "\x1b]17;rgb:aa/bb/cc\x07")
	if c := term.specialColorGet(SpecialHighlightBackground); c == nil || *c != (ColorRGB{0xaa, 0xbb, 0xcc}) {
		t.Fatalf("highlight bg override=%v", c)
	}
	feed(term, "\x1b]17;?\x07")
	if got, want := pty.String(), "\x1b]17;rgb:aaaa/bbbb/cccc\x07"; got != want {
		t.Fatalf("17 query reply=%q want %q", got, want)
	}
	pty.Reset()
	// Reset → the override clears, the host default answers instead.
	feed(term, "\x1b]117\x07")
	if term.specialColorGet(SpecialHighlightBackground) != nil {
		t.Fatal("OSC 117 did not clear the highlight bg override")
	}
	feed(term, "\x1b]17;?\x07")
	if got, want := pty.String(), "\x1b]17;rgb:3333/3333/4444\x07"; got != want {
		t.Fatalf("17 post-reset reply=%q want %q", got, want)
	}
	pty.Reset()
	// 19: set + query through the chain, then reset — a kind with no host default falls back to silence.
	feed(term, "\x1b]19;#010203\x07")
	if c := term.specialColorGet(SpecialHighlightForeground); c == nil || *c != (ColorRGB{1, 2, 3}) {
		t.Fatalf("19 override=%v", c)
	}
	feed(term, "\x1b]19;?\x07")
	if got, want := pty.String(), "\x1b]19;rgb:0101/0202/0303\x07"; got != want {
		t.Fatalf("19 query reply=%q want %q", got, want)
	}
	pty.Reset()
	feed(term, "\x1b]119\x07")
	feed(term, "\x1b]19;?\x07")
	if got := pty.String(); got != "" {
		t.Fatalf("reset 19 with no host default must be silence: %q", got)
	}
	// 19's reset fanned out as a clear of the same kind; 13: a kind the host never wires — set works, query after reset is silent.
	if spy.specialSet || spy.specialKind != SpecialHighlightForeground {
		t.Fatalf("19 reset fan-out: kind=%d set=%v", spy.specialKind, spy.specialSet)
	}
	pty.Reset()
	feed(term, "\x1b]13;#445566\x07")
	if !spy.specialSet || spy.specialKind != SpecialMouseForeground || *spy.specialRGB != (ColorRGB{0x44, 0x55, 0x66}) {
		t.Fatalf("13 fan-out: kind=%d rgb=%v", spy.specialKind, spy.specialRGB)
	}
	feed(term, "\x1b]13;?\x07")
	if got, want := pty.String(), "\x1b]13;rgb:4444/5555/6666\x07"; got != want {
		t.Fatalf("13 query reply=%q want %q", got, want)
	}
	pty.Reset()
	feed(term, "\x1b]113\x07")
	feed(term, "\x1b]113;?\x07")
	if got := pty.String(); got != "" {
		t.Fatalf("reset 13 with no host default must be silence: %q", got)
	}
}

func TestOSCSpecialNegativeForms(t *testing.T) {
	term, _, pty := newSpyTerm(1, 4, 0)
	// A malformed spec answers NOTHING and leaves the table alone — the set/query contract stops before the bad token and a query on unmodified "no host" state stays silent.
	feed(term, "\x1b]17;nosuchcolor\x07")
	feed(term, "\x1b]5;0;#\x07")
	feed(term, "\x1b]5;9;#ffffff\x07") // 9 is out of the special attribute family
	feed(term, "\x1b]5;0_1;#ffffff\x07")
	feed(term, "\x1b]105;300\x07")
	if len(term.specialColors) > 0 {
		for i, c := range term.specialColors {
			if c != nil {
				t.Fatalf("negative forms stored kind %d = %v", i, c)
			}
		}
	}
	// An extra token after a reset resets nothing (ghostty's refusal).
	feed(term, "\x1b]17;#010203\x07")
	feed(term, "\x1b]117;17\x07")
	if c := term.specialColorGet(SpecialHighlightBackground); c == nil {
		t.Fatal("OSC 117 with a trailing token reset the override")
	}
	// The empty-tail forms DO reset ("117;" carries no body at all).
	feed(term, "\x1b]117;\x07")
	if c := term.specialColorGet(SpecialHighlightBackground); c != nil {
		t.Fatal("OSC 117; did not reset the override")
	}
	if got := pty.String(); got != "" {
		t.Fatalf("negative forms must not reply: %q", got)
	}
}

func TestOSCDynamicChainCrossesThePaletteBoundary(t *testing.T) {
	// 10;a;b;c;d walks foreground → mouse foreground: the first three land in the pre-existing palette slots, the fourth in the special table (the spec's full span is the point — the chain is not abandoned partway).
	term, spy, pty := newSpyTerm(1, 4, 0)
	spy.specialSeen = 0
	feed(term, "\x1b]10;#010203;#040506;#070809;#0a0b0c\x07")
	for slot, want := range map[int]ColorRGB{
		int(grid.NamedForeground): {1, 2, 3},
		int(grid.NamedBackground): {4, 5, 6},
		int(grid.NamedCursor):     {7, 8, 9},
	} {
		if c := term.ReadPaletteColor(slot); c == nil || *c != want {
			t.Fatalf("palette[%d]=%v want %v", slot, c, want)
		}
	}
	if c := term.specialColorGet(SpecialMouseForeground); c == nil || *c != (ColorRGB{0x0a, 0x0b, 0x0c}) {
		t.Fatalf("chain past 12 not stored: %v", c)
	}
	// fg/bg damage, special colors none: no cell resolves kinds 13..19.
	pty.Reset()
	feed(term, "\x1b]10;?\x07")
	if got, want := pty.String(), "\x1b]10;rgb:0101/0202/0303\x07"; got != want {
		t.Fatalf("10 query=%q want %q", got, want)
	}
}

func TestOSC4SpecialAliases(t *testing.T) {
	// xterm/ghostty address the special attribute colors as palette length + N in OSC 4 (4;256..260).
	term, spy, pty := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]4;0;rgb:12/34/56\x07")
	feed(term, "\x1b]4;256;rgb:12/34/56\x07")
	if c := term.ReadPaletteColor(0); c == nil || *c != (ColorRGB{0x12, 0x34, 0x56}) {
		t.Fatalf("valid OSC 4 index rejected: %v", c)
	}
	if c := term.ReadPaletteColor(int(grid.NamedForeground)); c != nil {
		t.Fatalf("OSC 4;256 set a NamedColor slot: %v", c)
	}
	if c := term.specialColorGet(SpecialBold); c == nil || *c != (ColorRGB{0x12, 0x34, 0x56}) {
		t.Fatalf("OSC 4;256 did not set bold special: %v", c)
	}
	// Query echoes the OSC 4 alias prefix with the xterm 16-bit color encoding.
	feed(term, "\x1b]4;256;?\x07")
	if got, want := pty.String(), "\x1b]4;256;rgb:1212/3434/5656\x07"; got != want {
		t.Fatalf("OSC 4;256 query=%q want %q", got, want)
	}
	pty.Reset()
	// Upper alias maps to italic; 261 is out of family and stops the list.
	feed(term, "\x1b]4;260;#0a0b0c;261;#ffffff\x07")
	if c := term.specialColorGet(SpecialItalic); c == nil || *c != (ColorRGB{0x0a, 0x0b, 0x0c}) {
		t.Fatalf("OSC 4;260 did not set italic special: %v", c)
	}
	// OSC 104 aliases reset the special slots; the highlight fan-out fires.
	feed(term, "\x1b]104;256\x07")
	if term.specialColorGet(SpecialBold) != nil {
		t.Fatal("OSC 104;256 did not reset bold special")
	}
	if spy.specialKind != SpecialBold || spy.specialSet {
		t.Fatalf("OSC 104;256 fan-out kind=%d set=%v", spy.specialKind, spy.specialSet)
	}
	// OSC 104 all stays palette-only (specials reset through 105 or explicit aliases).
	feed(term, "\x1b]4;256;#010203\x07")
	feed(term, "\x1b]104\x07")
	if term.specialColorGet(SpecialBold) == nil {
		t.Fatal("OSC 104 (all) cleared a special slot")
	}
}

func TestOSCResetSpecialDoesNotDamage(t *testing.T) {
	// Nothing in the grid resolves the special family: set and reset leave the viewport damage state alone (contrast setColor for fg/bg/cursor).
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "AB")
	term.fullDamage = false
	feed(term, "\x1b]17;#ffffff\x07")
	feed(term, "\x1b]117\x07")
	if term.fullDamage {
		t.Fatal("special color set/reset marked the viewport damaged")
	}
}
