package terminfo

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

type parsedEntry struct {
	bools []byte
	nums  []uint16
	strs  map[int][]byte
	extB  map[string]bool
	extN  map[string]uint16
	extS  map[string][]byte
}

func parseEntry(t *testing.T, data []byte) parsedEntry {
	t.Helper()
	if len(data) < 12 {
		t.Fatalf("entry too short: %d", len(data))
	}
	u16 := func(off int) uint16 { return binary.LittleEndian.Uint16(data[off : off+2]) }
	if got := u16(0); got != magic {
		t.Fatalf("magic = %#o, want %#o", got, magic)
	}
	nameSize := int(u16(2))
	boolCount := int(u16(4))
	numCount := int(u16(6))
	strCount := int(u16(8))
	strSize := int(u16(10))
	off := 12
	names := data[off : off+nameSize]
	if len(names) == 0 || names[len(names)-1] != 0 {
		t.Fatalf("names section not NUL-terminated: %q", names)
	}
	if first, _, _ := strings.Cut(strings.TrimSuffix(string(names), "\x00"), "|"); first != TermName {
		t.Fatalf("entry name = %q, want %q", first, TermName)
	}
	off += nameSize
	bools := append([]byte(nil), data[off:off+boolCount]...)
	off += boolCount
	if off%2 != 0 {
		off++
	}
	nums := make([]uint16, numCount)
	for i := range nums {
		nums[i] = u16(off)
		off += 2
	}
	offs := make([]uint16, strCount)
	for i := range offs {
		offs[i] = u16(off)
		off += 2
	}
	strtab := data[off : off+strSize]
	off += strSize
	if off%2 != 0 {
		off++
	}
	pe := parsedEntry{bools: bools, nums: nums, strs: map[int][]byte{}, extB: map[string]bool{}, extN: map[string]uint16{}, extS: map[string][]byte{}}
	for i, o := range offs {
		if o == 0xffff {
			continue
		}
		pe.strs[i] = cString(strtab[o:])
	}
	if off+10 <= len(data) {
		ebc := int(u16(off))
		enc := int(u16(off + 2))
		esc := int(u16(off + 4))
		_ = u16(off + 6)
		tableSize := int(u16(off + 8))
		off += 10
		eb := append([]byte(nil), data[off:off+ebc]...)
		off += ebc
		if off%2 != 0 {
			off++
		}
		en := make([]uint16, enc)
		for i := range en {
			en[i] = u16(off)
			off += 2
		}
		vo := make([]uint16, esc)
		for i := range vo {
			vo[i] = u16(off)
			off += 2
		}
		no := make([]uint16, ebc+enc+esc)
		for i := range no {
			no[i] = u16(off)
			off += 2
		}
		if off%2 != 0 {
			off++
		}
		table := data[off : off+tableSize]
		valuesSize := 0
		for _, v := range vo {
			valuesSize = max(valuesSize, int(v))
		}
		// Names region starts after the last string value NUL.
		var nameBase int
		if esc > 0 {
			last := table[vo[esc-1]:]
			nameBase = int(vo[esc-1]) + bytes.IndexByte(last, 0) + 1
		} else {
			nameBase = valuesSize
		}
		names := table[nameBase:]
		nameAt := func(o uint16) string { return string(cString(names[o:])) }
		for i := range ebc {
			pe.extB[nameAt(no[i])] = eb[i] != 0
		}
		for i := range enc {
			pe.extN[nameAt(no[ebc+i])] = en[i]
		}
		for i := range esc {
			pe.extS[nameAt(no[ebc+enc+i])] = cString(table[vo[i]:])
		}
	}
	return pe
}

func cString(b []byte) []byte {
	if before, _, ok := bytes.Cut(b, []byte{0}); ok {
		return append([]byte(nil), before...)
	}
	return append([]byte(nil), b...)
}

func TestCompiledEntryMatchesXTGETTCAPTable(t *testing.T) {
	blob, err := Compile()
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	entry := parseEntry(t, blob)
	raw := crosswords.TerminfoCaps()
	if len(raw) < 100 {
		t.Fatalf("cap table shrank to %d", len(raw))
	}
	for _, rc := range raw {
		if std, ok := standardCaps[rc.Name]; ok {
			switch std.kind {
			case capBool:
				if int(std.index) >= len(entry.bools) || entry.bools[std.index] == 0 {
					t.Errorf("standard bool %s missing at %d", rc.Name, std.index)
				}
			case capNum:
				if int(std.index) >= len(entry.nums) || entry.nums[std.index] == 0xffff {
					t.Errorf("standard num %s missing at %d", rc.Name, std.index)
				} else if want, _ := strconv.Atoi(string(rc.Value)); int(entry.nums[std.index]) != want {
					t.Errorf("standard num %s = %d, want %d", rc.Name, entry.nums[std.index], want)
				}
			case capStr:
				got, ok := entry.strs[int(std.index)]
				if !ok {
					t.Errorf("standard string %s missing at %d", rc.Name, std.index)
				} else if want := decodeSource(rc.Value); !bytes.Equal(got, want) {
					t.Errorf("standard string %s = %q, want %q", rc.Name, got, want)
				}
			}
			continue
		}
		if !rc.HasValue {
			if !entry.extB[rc.Name] {
				t.Errorf("extended bool %s missing", rc.Name)
			}
		} else {
			got, ok := entry.extS[rc.Name]
			if !ok {
				t.Errorf("extended string %s missing", rc.Name)
			} else if want := decodeSource(rc.Value); !bytes.Equal(got, want) {
				t.Errorf("extended string %s = %q, want %q", rc.Name, got, want)
			}
		}
	}
	// Compile returns an immutable copy.
	blob[0] ^= 0xff
	again, err := Compile()
	if err != nil || again[0] != byte(magic&0xff) {
		t.Fatalf("Compile cache corrupted: err=%v magic=%v", err, again[0])
	}
}

func TestInstallWritesBothLayoutsAtomically(t *testing.T) {
	dir := t.TempDir()
	got, err := Install(dir)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if got != filepath.Clean(dir) {
		t.Fatalf("Install returned %q, want %q", got, dir)
	}
	blob, _ := Compile()
	paths := []string{
		filepath.Join(dir, string(TermName[0]), TermName),
		filepath.Join(dir, fmt.Sprintf("%02x", TermName[0]), TermName),
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, blob) {
			t.Fatalf("entry %s: err=%v bytes=%d", path, err, len(data))
		}
	}
	if !Installed(dir) {
		t.Fatal("Installed reported false after install")
	}
	info1, _ := os.Stat(paths[0])
	if _, err := Install(dir); err != nil {
		t.Fatalf("second Install: %v", err)
	}
	info2, _ := os.Stat(paths[0])
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatal("second install rewrote unchanged entry")
	}
	entries, _ := os.ReadDir(filepath.Dir(paths[0]))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestCompileDoesNotNeedTic(t *testing.T) {
	t.Setenv("PATH", "")
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatalf("Install without PATH: %v", err)
	}
}

func TestInfocmpReadsCompiledEntry(t *testing.T) {
	infocmp, err := exec.LookPath("infocmp")
	if err != nil {
		t.Skip("infocmp not installed")
	}
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(infocmp, "-x", "-1", "-A", dir, TermName).Output()
	if err != nil {
		t.Fatalf("infocmp failed: %v", err)
	}
	verifyInfocmpCaps(t, string(out))
	tic, err := exec.LookPath("tic")
	if err != nil {
		t.Skip("tic not installed")
	}
	srcPath := filepath.Join(t.TempDir(), "xterm-serow.ti")
	if err := os.WriteFile(srcPath, out, 0o600); err != nil {
		t.Fatal(err)
	}
	db := t.TempDir()
	if combined, err := exec.Command(tic, "-x", "-o", db, srcPath).CombinedOutput(); err != nil {
		t.Fatalf("tic rejected infocmp output: %v\n%s", err, combined)
	}
	round, err := exec.Command(infocmp, "-x", "-1", "-A", db, TermName).Output()
	if err != nil {
		t.Fatalf("infocmp after tic failed: %v", err)
	}
	verifyInfocmpCaps(t, string(round))
}

func verifyInfocmpCaps(t *testing.T, text string) {
	t.Helper()
	got := parseInfocmp(text)
	for _, rc := range crosswords.TerminfoCaps() {
		if std, ok := standardCaps[rc.Name]; ok {
			switch std.kind {
			case capBool:
				if _, present := got[rc.Name]; !present {
					if rc.Name == "Co" {
						continue
					}
					t.Errorf("infocmp missing bool %s", rc.Name)
				}
			case capNum:
				// Co is the termcap alias of colors.
				key := "colors"
				if rc.Name != "Co" {
					key = rc.Name
				}
				v, present := got[key]
				if !present {
					t.Errorf("infocmp missing num %s", key)
				} else if n, err := strconv.ParseUint(strings.TrimPrefix(v, "#"), 0, 64); err != nil || n != 256 {
					t.Errorf("infocmp %s = %q, want 256", key, v)
				}
			case capStr:
				key := rc.Name
				v, present := got[key]
				if !present || !strings.HasPrefix(v, "=") {
					t.Errorf("infocmp missing string %s", rc.Name)
					continue
				}
				decoded := decodeSource([]byte(v[1:]))
				if want := decodeSource(rc.Value); !bytes.Equal(decoded, want) {
					t.Errorf("infocmp %s = %q -> %q, want %q", rc.Name, v[1:], decoded, want)
				}
			}
			continue
		}
		key := rc.Name
		v, present := got[key]
		if !rc.HasValue {
			if !present {
				t.Errorf("infocmp missing extended bool %s", rc.Name)
			}
			continue
		}
		if !present || !strings.HasPrefix(v, "=") {
			t.Errorf("infocmp missing extended string %s", rc.Name)
			continue
		}
		if decoded, want := decodeSource([]byte(v[1:])), decodeSource(rc.Value); !bytes.Equal(decoded, want) {
			t.Errorf("infocmp extended %s = %q -> %q, want %q", rc.Name, v[1:], decoded, want)
		}
	}
}

func parseInfocmp(text string) map[string]string {
	out := map[string]string{}
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimSuffix(line, ",")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, "="); i >= 0 {
			out[line[:i]] = line[i:]
			continue
		}
		if i := strings.Index(line, "#"); i >= 0 {
			out[line[:i]] = line[i:]
			continue
		}
		// Header/description line or boolean capability.
		if strings.ContainsAny(line, "|") || strings.ContainsAny(line, " ") {
			continue
		}
		if strings.Contains(line, ":") || strings.Contains(line, ".") {
			continue
		}
		out[line] = ""
	}
	return out
}

func TestDecodeSourceEscapes(t *testing.T) {
	cases := map[string]string{
		`\E[4:%p1%dm`:  "\x1b[4:%p1%dm",
		`^G`:           "\x07",
		`^?`:           "\x7f",
		`\177`:         "\x7f",
		`\0`:           "\x00",
		`\r\n\t\b\f\s`: "\r\n\t\b\f ",
		`\,`:           ",",
		`\\`:           "\\",
	}
	for in, want := range cases {
		if got := string(decodeSource([]byte(in))); got != want {
			t.Errorf("decodeSource(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzDecodeSource(f *testing.F) {
	f.Add(`\E[%i%p1%d;%p2%dH`)
	f.Add(`^G^?\177\\\,\:`)
	f.Fuzz(func(t *testing.T, s string) {
		_ = decodeSource([]byte(s))
	})
}
