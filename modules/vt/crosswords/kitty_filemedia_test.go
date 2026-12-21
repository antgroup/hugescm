// kitty_filemedia_test.go pins the B4a File (t=f) / TempFile (t=t) media: the payload bytes are a UTF-8 path the terminal reads itself checked in order — UTF-8 → regular-file → sensitive-path → temp-file magic → S= cap → read — plus the read-back sub-range (S=/O=) and the read-then-unlink temp contract.
package crosswords

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// kittyFileTestPath writes `data` to a fresh file under dir and returns the path (kittyFileAPC base64-encodes it into the payload slot).
func kittyFileTestPath(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("setup: write %s: %v", path, err)
	}
	return path
}

// kittyFileAPC wraps a path payload the way the client sends it: control string + ';' + base64(path bytes).
func kittyFileAPC(control, path string) string {
	return "G" + control + ";" + base64.StdEncoding.EncodeToString([]byte(path))
}

var kittyOnePixelRGBA = []byte{0xFF, 0x00, 0x00, 0xFF}

// File medium reads a real on-disk regular file and stores its bytes as the transmission body — both as an a=T inline display and down the a=t store.
func TestKittyFileMediaReadsRealFile(t *testing.T) {
	dir := t.TempDir()
	path := kittyFileTestPath(t, dir, "icat-image.raw", kittyOnePixelRGBA)

	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=3,t=f", path)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if rsp.response != "\x1b_Gi=3;OK\x1b\\" {
		t.Fatalf("response=%q, want the OK handshake", rsp.response)
	}
	if !rsp.display || rsp.graphicData == nil {
		t.Fatalf("rsp=%+v, want an a=T inline display", rsp)
	}
	if string(rsp.graphicData.Pixels) != string(kittyOnePixelRGBA) {
		t.Fatalf("pixels=%X, want the file bytes %X", rsp.graphicData.Pixels, kittyOnePixelRGBA)
	}

	// Same transmission via the real dispatcher → the store receives it.
	store := newTerm(4, 8, 10)
	sendKittyAPC(store, "a=t,f=32,s=1,v=1,i=8,t=f;"+base64.StdEncoding.EncodeToString([]byte(path)))
	stored, ok := store.kittyImages[8]
	if !ok {
		t.Fatal("a=t,t=f did not store the file-read pixels")
	}
	if string(stored.Pixels) != string(kittyOnePixelRGBA) {
		t.Fatalf("stored pixels=%X, want %X", stored.Pixels, kittyOnePixelRGBA)
	}
}

// Missing and non-regular targets answer "ENOENT: file not found" verbatim.
func TestKittyFileMediaNonRegularENOENT(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		path string
	}{
		{"missing", filepath.Join(dir, "does-not-exist.raw")},
		{"directory", dir},
	}
	for _, tc := range cases {
		term := newTerm(4, 8, 10)
		rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=f", tc.path)))
		if !ok {
			t.Fatalf("%s: ok=false, want true", tc.name)
		}
		if got, want := rsp.response, "\x1b_Gi=2;ENOENT: file not found\x1b\\"; got != want {
			t.Errorf("%s: response=%q, want %q", tc.name, got, want)
		}
	}
}

// A non-UTF-8 payload path is the first gate (InvalidData).
func TestKittyFileMediaNonUTF8PathEINVAL(t *testing.T) {
	term := newTerm(4, 8, 10)
	buf := append([]byte("Ga=T,t=f,i=2;"), base64.StdEncoding.EncodeToString([]byte{0xFF, 0xFE})...)
	rsp, ok := term.parseKittyAPC(buf)
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=2;EINVAL: invalid data\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
}

// Kernel pseudo-filesystem paths are refused before any read (sensitive-path check, lowercase substring semantics). Skipped where /proc does not exist.
func TestKittyFileMediaProcPathEINVAL(t *testing.T) {
	st, err := os.Stat("/proc/self/maps")
	if err != nil || !st.Mode().IsRegular() {
		t.Skipf("no regular /proc/self/maps on this platform: %v", err)
	}
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=f", "/proc/self/maps")))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=2;EINVAL: invalid data\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
}

// TempFile (t=t) requires the kitty scratch marker in the path; a plain path — even an existing regular file — is refused.
func TestKittyTempFileMagicRequired(t *testing.T) {
	dir := t.TempDir()
	path := kittyFileTestPath(t, dir, "not-a-kitty-scratch.raw", kittyOnePixelRGBA)
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=t", path)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=2;EINVAL: invalid data\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("refused temp file was deleted: %v", err)
	}
}

// A marker-carrying temp file reads through AND is unlinked afterwards (the kitty temp-file contract — one-shot scratch payload).
func TestKittyTempFileReadsThenUnlinks(t *testing.T) {
	dir := t.TempDir()
	path := kittyFileTestPath(t, dir, "tty-graphics-protocol-image.raw", kittyOnePixelRGBA)
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=t", path)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if rsp.graphicData == nil || string(rsp.graphicData.Pixels) != string(kittyOnePixelRGBA) {
		t.Fatalf("rsp=%+v, want the temp file's bytes", rsp)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temp file survived the read (stat err=%v), want removed", err)
	}
}

// S=/O= read an exact sub-range from an offset (the kitty "read from file at offset" arm); a short file is a malformed transmission.
func TestKittyFileMediaSizeOffsetSubrange(t *testing.T) {
	dir := t.TempDir()
	// 8 bytes: two pixels; the one we ask for is the second (green pixel).
	green := []byte{0x00, 0xFF, 0x00, 0xFF}
	path := kittyFileTestPath(t, dir, "subrange.raw", []byte{0xFF, 0, 0, 0xFF, 0x00, 0xFF, 0x00, 0xFF})

	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=f,S=4,O=4", path)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if rsp.graphicData == nil || string(rsp.graphicData.Pixels) != string(green) {
		t.Fatalf("pixels=%v, want the O=4 sub-range %X", rsp.graphicData, green)
	}

	// S past EOF → the read runs off the end → InvalidData.
	short := newTerm(4, 8, 10)
	rsp, ok = short.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=f,S=100", path)))
	if !ok {
		t.Fatal("short read: ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=2;EINVAL: invalid data\x1b\\"; got != want {
		t.Errorf("short read: response=%q, want %q", got, want)
	}
}

// An explicit S= past MAX_SIZE is refused BEFORE the file is opened or any buffer allocated — the heap can't be exploded by a hostile S=.
func TestKittyFileMediaOversizeSE2BIG(t *testing.T) {
	dir := t.TempDir()
	path := kittyFileTestPath(t, dir, "small.raw", kittyOnePixelRGBA)
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=f,S=4294967295", path)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=2;E2BIG: image too large\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
}

// The a=q probe runs the REAL file-media decode (no store): a valid file probe answers OK, which is what stops clients from "upgrading" to a medium the terminal cannot honor. SharedMemory stays a negotiation EINVAL.
func TestKittyQueryFileMediaAndShmProbe(t *testing.T) {
	dir := t.TempDir()
	path := kittyFileTestPath(t, dir, "probe.raw", kittyOnePixelRGBA)
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=q,i=5,f=32,s=1,v=1,t=f", path)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=5;OK\x1b\\"; got != want {
		t.Fatalf("a=q,t=f response=%q, want %q", got, want)
	}
	if len(term.kittyImages) != 0 {
		t.Fatalf("a=q stored %d images, want none (a query never stores)", len(term.kittyImages))
	}

	// The SharedMemory medium LANDED (kitty_shm_unix.go) — the old "negotiation EINVAL" probe contract is gone: a=q,t=s now runs the real decode, so a probe naming a MISSING object answers the medium's own ENOENT (a probe naming a real object answers OK — kitty_shm_test.go).
	shm := newTerm(4, 8, 10)
	shmName := base64.StdEncoding.EncodeToString([]byte("/serow-no-such-probe-shm"))
	rsp, ok = shm.parseKittyAPC([]byte("G" + "a=q,i=5,f=32,s=1,v=1,t=s;" + shmName))
	if !ok {
		t.Fatal("shm probe ok=false, want true")
	}
	// POSIX shm landed (kitty_shm_unix.go); Windows and other hosts refuse the medium up front.
	wantShm := "ENOENT: file not found"
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		wantShm = "EINVAL: unsupported medium"
	}
	if got := rsp.response; !strings.Contains(got, wantShm) {
		t.Errorf("a=q,t=s response=%q, want %s", got, wantShm)
	}
}

// Kernel pseudo-filesystem entries that are addressable but NOT regular (directory /sys/class/net, character device /dev/null) take the same "ENOENT: file not found" arm as a missing path — the regular-file gate, not the sensitive-path check.
func TestKittyFileMediaSpecialNodeENOENT(t *testing.T) {
	for _, p := range []string{"/sys/class/net", "/dev/null"} {
		st, err := os.Stat(p)
		if err != nil {
			t.Skipf("no %s on this platform: %v", p, err)
		}
		if st.Mode().IsRegular() {
			continue // exotic env: leave the regular-file arm to the other tests
		}
		term := newTerm(4, 8, 10)
		rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=f", p)))
		if !ok {
			t.Fatalf("%s: ok=false, want true", p)
		}
		if got, want := rsp.response, "\x1b_Gi=2;ENOENT: file not found\x1b\\"; got != want {
			t.Errorf("%s: response=%q, want %q", p, got, want)
		}
	}
}

// S= + O= reading past EOF: Go's Seek succeeds beyond the size and the read then fails on EOF → InvalidData.
func TestKittyFileMediaOffsetPastEOF(t *testing.T) {
	dir := t.TempDir()
	path := kittyFileTestPath(t, dir, "tiny.raw", kittyOnePixelRGBA)
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=f,S=4,O=1000000", path)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=2;EINVAL: invalid data\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
}

// t=f + o=z compose: the file carries a zlib body, the medium read happens first and the inflate second (create order — medium → compression).
func TestKittyFileMediaZlibCombo(t *testing.T) {
	dir := t.TempDir()
	raw := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	path := kittyFileTestPath(t, dir, "two-pixels.zlib", kittyZlibCompress(t, raw))
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=2,v=1,i=2,t=f,o=z", path)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if rsp.graphicData == nil || !bytes.Equal(rsp.graphicData.Pixels, raw) {
		t.Fatalf("rsp=%+v pixels=%v, want the inflated file body %X", rsp, rsp.graphicData, raw)
	}
}

// TestKittyMediaCapBoundary pins the limit+1 ceiling on both bounded paths (whole-file S=0 and zlib inflate) with the MAX_SIZE ceiling shrunk to a byte-scale var (kittyMaxGraphicBytes is a package var exactly for this): body == cap is E2BIG, body == cap-1 is OK (cap+1-window compare plus the produced-size check).
func TestKittyMediaCapBoundary(t *testing.T) {
	old := kittyMaxGraphicBytes
	kittyMaxGraphicBytes = 512
	t.Cleanup(func() { kittyMaxGraphicBytes = old })

	dir := t.TempDir()
	atCap := kittyFileTestPath(t, dir, "at-cap.raw", bytes.Repeat([]byte{0x77}, 513))
	underCap := kittyFileTestPath(t, dir, "under-cap.raw", bytes.Repeat([]byte{0x88}, 512))

	// 513 = MAX_SIZE+1: the produced size is what fires even though the read itself ran to EOF.
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=8,s=513,v=1,i=2,t=f", atCap)))
	if !ok {
		t.Fatal("at-cap: ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=2;E2BIG: image too large\x1b\\"; got != want {
		t.Errorf("at-cap file: response=%q, want %q", got, want)
	}

	// 512 = MAX_SIZE exactly: fits, builds a 512-byte Gray raster (1Bpp in, RGBA-converted to 4 bytes/pixel).
	rsp, ok = term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=8,s=512,v=1,i=2,t=f", underCap)))
	if !ok {
		t.Fatal("under-cap: ok=false, want true")
	}
	if rsp.graphicData == nil || len(rsp.graphicData.Pixels) != 512*4 {
		t.Fatalf("under-cap: rsp=%+v, want the 512-gray-pixel raster (2048 RGBA bytes)", rsp)
	}
	if got, want := rsp.response, "\x1b_Gi=2;OK\x1b\\"; got != want {
		t.Errorf("under-cap file: response=%q, want %q", got, want)
	}

	// zlib inflating to MAX_SIZE+1 beyond an incompressible 513-byte body.
	bomb := make([]byte, 513)
	for i := range bomb {
		bomb[i] = byte(i*7 + 13)
	}
	b64 := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, bomb))
	rsp, ok = term.parseKittyAPC([]byte("Ga=T,f=8,s=513,v=1,o=z,i=3;" + b64))
	if !ok {
		t.Fatal("zlib at-cap: ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=3;E2BIG: image too large\x1b\\"; got != want {
		t.Errorf("zlib at-cap: response=%q, want %q", got, want)
	}

	// 512 inflated bytes pass the same ceiling.
	b64 = base64.StdEncoding.EncodeToString(kittyZlibCompress(t, bomb[:512]))
	rsp, ok = term.parseKittyAPC([]byte("Ga=T,f=8,s=512,v=1,o=z,i=3;" + b64))
	if !ok {
		t.Fatal("zlib under-cap: ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=3;OK\x1b\\"; got != want {
		t.Errorf("zlib under-cap: response=%q, want %q", got, want)
	}
}

// TestKittyTempFileMagicSymlinkReadsThrough records the gate's actual shape so nobody "fixes" half of it and calls it closed: the magic check and the regular-file check read the LINK STRING (Stat follows the target), so a symlink NAMED tty-graphics-protocol-… to a plain file passes and reads (both checks follow symlinks identically); ghostty's temp-dir hardening is the closure and is sequenced — see kittyFileBytes' three-way accounting.
func TestKittyTempFileMagicSymlinkReadsThrough(t *testing.T) {
	dir := t.TempDir()
	target := kittyFileTestPath(t, dir, "plain-no-magic.raw", kittyOnePixelRGBA)
	link := filepath.Join(dir, "tty-graphics-protocol-image.raw")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable on this platform: %v", err)
	}

	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte(kittyFileAPC("a=T,f=32,s=1,v=1,i=2,t=t", link)))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if rsp.graphicData == nil || string(rsp.graphicData.Pixels) != string(kittyOnePixelRGBA) {
		t.Fatalf("rsp=%+v, want the symlinked file's bytes read through", rsp)
	}
	// The read-then-unlink runs on the link (the requested path), not the behind-it target.
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("symlink target was removed: %v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("symlink survived the read (err=%v), want unlinked", err)
	}
}
