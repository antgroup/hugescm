// Package terminfo compiles the XTGETTCAP capability table into an ncurses
// binary terminfo entry without shelling out to tic.
package terminfo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// TermName is the first alias of the compiled entry.
const TermName = "xterm-serow"

const entryNames = TermName + "|serow"

// magic is the compiled terminfo format's 0432 octal marker.
const magic uint16 = 0o432

type termCap struct {
	name  string
	kind  capKind
	value []byte
	num   uint16
	index int // standard slot, -1 for extended
}

var (
	compiledOnce sync.Once
	compiledData []byte
	compiledErr  error
)

// Compile returns the binary terminfo entry built once per process.
func Compile() ([]byte, error) {
	compiledOnce.Do(func() {
		compiledData, compiledErr = compileEntry()
	})
	if compiledErr != nil {
		return nil, compiledErr
	}
	return bytes.Clone(compiledData), nil
}

// Install writes the compiled entry under dir and returns the TERMINFO path.
func Install(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("terminfo: install directory is required")
	}
	blob, err := Compile()
	if err != nil {
		return "", err
	}
	dir = filepath.Clean(dir)
	if err := writeEntry(filepath.Join(dir, string(TermName[0]), TermName), blob); err != nil {
		return "", err
	}
	hexDir := fmt.Sprintf("%02x", TermName[0])
	if hexDir != string(TermName[0]) {
		if err := writeEntry(filepath.Join(dir, hexDir, TermName), blob); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// Installed reports whether both layout variants of the entry are present under dir.
func Installed(dir string) bool {
	hexDir := fmt.Sprintf("%02x", TermName[0])
	for _, layout := range []string{string(TermName[0]), hexDir} {
		info, err := os.Stat(filepath.Join(dir, layout, TermName))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// fileEquals compares an existing regular file with data without loading more than len(data) bytes.
func fileEquals(path string, data []byte) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close() // nolint:errcheck // best-effort cleanup
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
		return false
	}
	got := make([]byte, len(data))
	if _, err := io.ReadFull(f, got); err != nil {
		return false
	}
	return bytes.Equal(got, data)
}

func writeEntry(path string, data []byte) error {
	if fileEquals(path, data) {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func compileEntry() ([]byte, error) {
	caps, err := buildCaps()
	if err != nil {
		return nil, err
	}
	var bools []byte
	var nums []uint16
	var offsets []uint16
	var strings []byte
	lastIdx := map[capKind]int{capBool: -1, capNum: -1, capStr: -1}
	for _, c := range caps {
		if c.index < 0 {
			continue
		}
		if c.index > lastIdx[c.kind] {
			lastIdx[c.kind] = c.index
		}
	}
	if lastIdx[capBool] >= 0 {
		bools = make([]byte, lastIdx[capBool]+1)
	}
	if lastIdx[capNum] >= 0 {
		nums = make([]uint16, lastIdx[capNum]+1)
		for i := range nums {
			nums[i] = 0xffff
		}
	}
	if lastIdx[capStr] >= 0 {
		offsets = make([]uint16, lastIdx[capStr]+1)
		for i := range offsets {
			offsets[i] = 0xffff
		}
	}
	// Standard strings must be laid out in slot order.
	stdStrs := make([]termCap, 0, len(caps))
	for _, c := range caps {
		if c.index < 0 {
			continue
		}
		switch c.kind {
		case capBool:
			if c.index < len(bools) {
				bools[c.index] = 1
			}
		case capNum:
			if c.index < len(nums) {
				nums[c.index] = c.num
			}
		case capStr:
			stdStrs = append(stdStrs, c)
		}
	}
	for i := 1; i < len(stdStrs); i++ {
		for j := i; j > 0 && stdStrs[j-1].index > stdStrs[j].index; j-- {
			stdStrs[j-1], stdStrs[j] = stdStrs[j], stdStrs[j-1]
		}
	}
	for _, c := range stdStrs {
		offsets[c.index] = uint16(len(strings))
		strings = append(strings, c.value...)
		strings = append(strings, 0)
	}

	var extBools, extNums, extStrs []termCap
	for _, c := range caps {
		if c.index >= 0 {
			continue
		}
		switch c.kind {
		case capBool:
			extBools = append(extBools, c)
		case capNum:
			extNums = append(extNums, c)
		case capStr:
			extStrs = append(extStrs, c)
		}
	}

	out := make([]byte, 0, 4096)
	putShort := func(v uint16) { out = binary.LittleEndian.AppendUint16(out, v) }
	names := []byte(entryNames)
	putShort(magic)
	putShort(uint16(len(names) + 1))
	putShort(uint16(len(bools)))
	putShort(uint16(len(nums)))
	putShort(uint16(len(offsets)))
	putShort(uint16(len(strings)))
	out = append(out, names...)
	out = append(out, 0)
	out = append(out, bools...)
	alignOut(&out)
	for _, n := range nums {
		putShort(n)
	}
	for _, o := range offsets {
		putShort(o)
	}
	out = append(out, strings...)
	alignOut(&out)

	if len(extBools)+len(extNums)+len(extStrs) > 0 {
		var table []byte
		valueOffsets := make([]uint16, 0, len(extStrs))
		for _, c := range extStrs {
			valueOffsets = append(valueOffsets, uint16(len(table)))
			table = append(table, c.value...)
			table = append(table, 0)
		}
		valuesSize := len(table)
		nameOffsets := make([]uint16, 0, len(extBools)+len(extNums)+len(extStrs))
		for _, c := range extBools {
			nameOffsets = append(nameOffsets, uint16(len(table)-valuesSize))
			table = append(table, c.name...)
			table = append(table, 0)
		}
		for _, c := range extNums {
			nameOffsets = append(nameOffsets, uint16(len(table)-valuesSize))
			table = append(table, c.name...)
			table = append(table, 0)
		}
		for _, c := range extStrs {
			nameOffsets = append(nameOffsets, uint16(len(table)-valuesSize))
			table = append(table, c.name...)
			table = append(table, 0)
		}
		putShort(uint16(len(extBools)))
		putShort(uint16(len(extNums)))
		putShort(uint16(len(extStrs)))
		putShort(uint16(len(extBools) + 2*len(extNums) + 2*len(extStrs)))
		putShort(uint16(len(table)))
		for range extBools {
			out = append(out, 1)
		}
		alignOut(&out)
		for _, c := range extNums {
			putShort(c.num)
		}
		for _, o := range valueOffsets {
			putShort(o)
		}
		for _, o := range nameOffsets {
			putShort(o)
		}
		out = append(out, table...)
		alignOut(&out)
	}
	return out, nil
}

func alignOut(out *[]byte) {
	if len(*out)%2 != 0 {
		*out = append(*out, 0)
	}
}

func buildCaps() ([]termCap, error) {
	raw := crosswords.TerminfoCaps()
	if len(raw) == 0 {
		return nil, errors.New("terminfo: XTGETTCAP table is empty")
	}
	out := make([]termCap, 0, len(raw))
	for _, rc := range raw {
		if rc.Name == "" {
			continue
		}
		if std, ok := standardCaps[rc.Name]; ok {
			c := termCap{name: rc.Name, kind: std.kind, index: int(std.index)}
			switch std.kind {
			case capBool:
				c.value = nil
			case capNum:
				n, err := strconv.ParseUint(strings.TrimSpace(string(rc.Value)), 0, 16)
				if err != nil {
					return nil, fmt.Errorf("terminfo: numeric cap %s value %q: %w", rc.Name, rc.Value, err)
				}
				c.num = uint16(n)
			case capStr:
				if !rc.HasValue {
					return nil, fmt.Errorf("terminfo: string cap %s has no value", rc.Name)
				}
				c.value = decodeSource(rc.Value)
			}
			out = append(out, c)
			continue
		}
		kind := capStr
		if !rc.HasValue {
			kind = capBool
		}
		c := termCap{name: rc.Name, kind: kind, index: -1}
		if rc.HasValue {
			c.value = decodeSource(rc.Value)
		}
		out = append(out, c)
	}
	// Extended capabilities are stored grouped by kind in name order; sorting by name first keeps each group ordered.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j-1].name > out[j].name; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out, nil
}

// decodeSource decodes terminfo source escapes into their byte values.
func decodeSource(s []byte) []byte {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		switch {
		case s[i] == '\\' && i+1 < len(s):
			c := s[i+1]
			switch {
			case c == 'e' || c == 'E':
				out = append(out, 0x1b)
				i += 2
			case c >= '0' && c <= '7':
				val, digits := 0, 0
				for digits < 3 && i+1+digits < len(s) && s[i+1+digits] >= '0' && s[i+1+digits] <= '7' {
					val = val*8 + int(s[i+1+digits]-'0')
					digits++
				}
				out = append(out, byte(val))
				i += 1 + digits
			case c == 'n' || c == 'l':
				out = append(out, '\n')
				i += 2
			case c == 'r':
				out = append(out, '\r')
				i += 2
			case c == 't':
				out = append(out, '\t')
				i += 2
			case c == 'b':
				out = append(out, 0x08)
				i += 2
			case c == 'f':
				out = append(out, 0x0c)
				i += 2
			case c == 's':
				out = append(out, ' ')
				i += 2
			default:
				out = append(out, c)
				i += 2
			}
		case s[i] == '^' && i+1 < len(s):
			c := s[i+1]
			if c == '?' {
				out = append(out, 0x7f)
			} else {
				if c >= 'a' && c <= 'z' {
					c -= 'a' - 'A'
				}
				out = append(out, c&0x1f)
			}
			i += 2
		default:
			out = append(out, s[i])
			i++
		}
	}
	return out
}
