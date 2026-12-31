package transfer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

func resolvePath(name, home string) (string, *transferError) {
	if name == "" {
		return "", newTransferError("EINVAL", "Empty path")
	}
	if strings.IndexByte(name, 0) >= 0 {
		return "", newTransferError("EINVAL", "Path contains a NUL byte")
	}
	if len(name) > maxPath {
		return "", newTransferError("EINVAL", "Path is longer than 4096 bytes")
	}
	var expanded string
	switch {
	case name == "~":
		expanded = home
	case strings.HasPrefix(name, "~/"):
		expanded = filepath.Join(home, name[2:])
	case filepath.IsAbs(name):
		expanded = name
	default:
		expanded = filepath.Join(home, name)
	}
	resolved := normalizePath(expanded)
	if _, ok := overlyLongComponent(resolved); ok {
		return "", newTransferError("EINVAL", "Path component is longer than 255 bytes")
	}
	return resolved, nil
}

func normalizePath(path string) string {
	return filepath.Clean(path)
}

func overlyLongComponent(path string) (string, bool) {
	volume := filepath.VolumeName(path)
	rest := strings.TrimPrefix(path, volume)
	sep := string(filepath.Separator)
	parts := strings.FieldsFunc(rest, func(r rune) bool {
		return string(r) == sep || (filepath.Separator == '\\' && r == '/')
	})
	for _, part := range parts {
		if len(part) > maxPathComponent {
			return part, true
		}
	}
	return "", false
}

func relativePath(target, base string) string {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return target
	}
	if rel == "" {
		return "."
	}
	return rel
}

func pathToProtocolString(path string) string { return path }

func createTempPath(dir string) string {
	n := tempCounter.Add(1)
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, ".stencil-transfer-"+itoa(uint64(os.Getpid()))+"-"+itoa(n)+".tmp")
}

func validUTF8Path(path string) bool { return utf8.ValidString(path) }

func itoa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func isInterrupted(err error) bool { return errors.Is(err, syscall.EINTR) }
