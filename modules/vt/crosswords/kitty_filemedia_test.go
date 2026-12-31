package crosswords

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

// kittyFileAPC wraps a path payload the way the client sends it: control string + ';' + base64(path bytes).
func kittyFileAPC(control, path string) string {
	return "G" + control + ";" + base64.StdEncoding.EncodeToString([]byte(path))
}

// TestKittyNonDirectMediaDisabled pins the file-existence oracle closure: t=f/t=t/t=s answer the same EBADF reply for existing and missing targets, without stat/open/unlink.
func TestKittyNonDirectMediaDisabled(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "tty-graphics-protocol-image.raw")
	if err := os.WriteFile(existing, []byte{0xFF, 0x00, 0x00, 0xFF}, 0o600); err != nil {
		t.Fatalf("setup: %v", err)
	}
	missing := filepath.Join(dir, "does-not-exist.raw")
	want := "\x1b_Gi=2;EBADF:Failed to read image file\x1b\\"

	cases := []struct {
		name    string
		control string
	}{
		{"file display", "a=T,f=32,s=1,v=1,i=2,t=f"},
		{"temp display", "a=T,f=32,s=1,v=1,i=2,t=t"},
		{"file query", "a=q,f=32,s=1,v=1,i=2,t=f"},
		{"shm display", "a=T,f=32,s=1,v=1,i=2,t=s"},
	}
	for _, tc := range cases {
		for _, path := range []string{existing, missing, "/proc/self/maps"} {
			term := newTerm(4, 8, 10)
			rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC(tc.control, path)))
			if !ok {
				t.Fatalf("%s (%s): ok=false, want true", tc.name, path)
			}
			if rsp.response != want {
				t.Errorf("%s (%s): response=%q, want %q", tc.name, path, rsp.response, want)
			}
			if rsp.graphicData != nil || len(term.kittyImages) != 0 {
				t.Errorf("%s (%s): media was decoded despite refusal", tc.name, path)
			}
		}
	}
	if _, err := os.Stat(existing); err != nil {
		t.Fatalf("refused temp-file path was removed: %v", err)
	}
}

// TestKittyShmMediaNotUnlinked pins that t=s never touches POSIX shm objects.
func TestKittyShmMediaNotUnlinked(t *testing.T) {
	if _, err := os.Stat("/dev/shm"); err != nil {
		t.Skip("no /dev/shm on this platform")
	}
	name := "/serow-graphics-disabled-shm"
	path := "/dev/shm" + name
	if err := os.WriteFile(path, []byte{0xFF, 0x00, 0x00, 0xFF}, 0o600); err != nil {
		t.Skipf("cannot create shm fixture: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=s", name)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if want := "\x1b_Gi=2;EBADF:Failed to read image file\x1b\\"; rsp.response != want {
		t.Fatalf("response=%q, want %q", rsp.response, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("shm object was unlinked despite refusal: %v", err)
	}
}

// TestKittyZlibCapBoundary pins the limit+1 ceiling on inflate with MAX_SIZE shrunk to a byte-scale var.
func TestKittyZlibCapBoundary(t *testing.T) {
	old := kittyMaxGraphicBytes
	kittyMaxGraphicBytes = 512
	t.Cleanup(func() { kittyMaxGraphicBytes = old })

	bomb := make([]byte, 513)
	for i := range bomb {
		bomb[i] = byte(i*7 + 13)
	}
	b64 := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, bomb))
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte("Ga=T,f=8,s=513,v=1,o=z,i=3;" + b64))
	if !ok {
		t.Fatal("zlib at-cap: ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=3;E2BIG: image too large\x1b\\"; got != want {
		t.Errorf("zlib at-cap: response=%q, want %q", got, want)
	}

	b64 = base64.StdEncoding.EncodeToString(kittyZlibCompress(t, bomb[:512]))
	rsp, ok = term.parseKittyAPC([]byte("Ga=T,f=8,s=512,v=1,o=z,i=3;" + b64))
	if !ok {
		t.Fatal("zlib under-cap: ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=3;OK\x1b\\"; got != want {
		t.Errorf("zlib under-cap: response=%q, want %q", got, want)
	}
	if rsp.graphicData == nil || !bytes.Equal(rsp.graphicData.Pixels[:4], []byte{13, 13, 13, 255}) {
		t.Fatalf("zlib under-cap: pixels=%+v, want gray raster from inflated bytes", rsp.graphicData)
	}
}
