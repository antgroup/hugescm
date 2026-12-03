// SharedMemory medium (t=s): the payload IS a POSIX shm object name — open read-only, read under the S=/O= window rules, then UNLINK (the client hands the object over); the /dev/shm leg runs the dev-box gate, the darwin leg behind raw shm_open the real-mac gate.
//go:build linux || darwin

package crosswords

import (
	"encoding/base64"
	"os"
	"runtime"
	"strings"
	"testing"
)

// TestKittyShmMediaReadsAndUnlinks drives the t=s happy path through the real dispatcher: write the pixels into a real shm object, transmit (a=t,t=s), assert the store holds the bytes AND the object is gone (unlink contract).
func TestKittyShmMediaReadsAndUnlinks(t *testing.T) {
	if _, err := os.Stat("/dev/shm"); err != nil {
		t.Skip("no /dev/shm on this platform — the darwin leg runs the same reader via raw shm_open")
	}
	name := "/crane-graphics-test-shm"
	path := "/dev/shm" + name
	pix := []byte{0xFF, 0x00, 0x00, 0xFF}
	if err := os.WriteFile(path, pix, 0o600); err != nil {
		t.Fatalf("setup: create shm object: %v", err)
	}

	term := newTerm(4, 8, 10)
	// a=t with t=s: pixels wait in the store for a placement.
	sendKittyAPC(term, "a=t,t=s,f=32,s=1,v=1,i=8;"+base64.StdEncoding.EncodeToString([]byte(name)))
	stored, ok := term.kittyImages[8]
	if !ok {
		t.Fatal("a=t,t=s did not store the shm-read pixels")
	}
	if string(stored.Pixels) != string(pix) {
		t.Fatalf("stored pixels=%X, want %X", stored.Pixels, pix)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("shm object survived the read: stat err=%v (the terminal must unlink)", err)
	}

	// a=T display path over the same medium, second object.
	name2 := "/crane-graphics-test-shm2"
	if err := os.WriteFile("/dev/shm"+name2, pix, 0o600); err != nil {
		t.Fatalf("setup: create shm object 2: %v", err)
	}
	rsp, ok := term.parseKittyAPC([]byte("Ga=T,t=s,f=32,s=1,v=1,i=3;" + base64.StdEncoding.EncodeToString([]byte(name2))))
	if !ok || rsp.graphicData == nil {
		t.Fatalf("a=T,t=s rsp=%+v ok=%v, want an inline display", rsp, ok)
	}
	if string(rsp.graphicData.Pixels) != string(pix) {
		t.Fatalf("display pixels=%X, want %X", rsp.graphicData.Pixels, pix)
	}
	if _, err := os.Stat("/dev/shm" + name2); !os.IsNotExist(err) {
		t.Fatalf("shm object 2 survived: err=%v", err)
	}
}

// TestKittyShmMediaWindowedRead pins the S=/O= sub-window: S=4 at O=1 reads bytes [1,5) of the object (absolute-offset map + copy). The image geometry stays 1×1 RGBA — s=/v= are the pixel dims, S= is the byte window — so the 4 windowed bytes exactly fill the 1×1 buffer.
func TestKittyShmMediaWindowedRead(t *testing.T) {
	if _, err := os.Stat("/dev/shm"); err != nil {
		t.Skip("no /dev/shm on this platform")
	}
	name := "/crane-graphics-test-shm-win"
	body := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06}
	if err := os.WriteFile("/dev/shm"+name, body, 0o600); err != nil {
		t.Fatalf("setup: %v", err)
	}
	term := newTerm(4, 8, 10)
	sendKittyAPC(term, "a=t,t=s,f=32,s=1,v=1,i=4,S=4,O=1;"+base64.StdEncoding.EncodeToString([]byte(name)))
	stored, ok := term.kittyImages[4]
	if !ok {
		t.Fatal("windowed t=s did not store")
	}
	if want := string(body[1:5]); string(stored.Pixels) != want {
		t.Fatalf("windowed pixels=%X, want %X", stored.Pixels, want)
	}
}

// TestKittyShmMediaRejections pins the refusal shape: ENOENT on a missing object, EINVAL on the clearly malformed forms (kitty 2efa09d — empty, bare slash, NUL, past NAME_MAX), and the linux leg's glibc-parity EINVAL for inner slashes (darwin passes those verbatim — its flat namespace accepts the app-group spelling).
func TestKittyShmMediaRejections(t *testing.T) {
	term := newTerm(4, 8, 10)
	send := func(payload string) string {
		rsp, ok := term.parseKittyAPC([]byte("Ga=T,t=s,f=32,s=1,v=1,i=5;" + base64.StdEncoding.EncodeToString([]byte(payload))))
		if !ok {
			return ""
		}
		return rsp.response
	}
	t.Run("malformed on every leg", func(t *testing.T) {
		cases := []struct {
			name    string
			payload string
			want    string
		}{
			{"empty name", "", "EINVAL: invalid data"},
			{"bare slash", "/", "EINVAL: invalid data"},
			{"NUL byte", "kos\x00ca", "EINVAL: invalid data"},
			{"past NAME_MAX", strings.Repeat("k", 256), "EINVAL: invalid data"},
			{"missing object", "/crane-no-such-shm", "ENOENT: file not found"},
			{"missing object, no slash", "crane-relaxed-missing", "ENOENT: file not found"},
			{"missing object, redundant slashes", "///crane-no-such-shm", "ENOENT: file not found"},
			{"NAME_MAX passes the gate", strings.Repeat("k", 255), "ENOENT: file not found"},
		}
		for _, tc := range cases {
			if got := send(tc.payload); !strings.Contains(got, tc.want) {
				t.Errorf("%s: response=%q, want containing %q", tc.name, got, tc.want)
			}
			if _, err := os.Stat("/dev/shm/crane-no-such-shm"); err == nil {
				t.Errorf("%s: unexpectedly created an object", tc.name)
			}
		}
	})
	t.Run("linux leg inner slash", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("inner-slash judgement is the linux leg's glibc parity; darwin passes the name verbatim")
		}
		cases := []struct {
			name    string
			payload string
			want    string
		}{
			{"traversal name", "/../etc/passwd", "EINVAL: invalid data"},
			{"subdir name", "/dir/obj", "EINVAL: invalid data"},
			{"app-group form", "team/kitty", "EINVAL: invalid data"},
		}
		for _, tc := range cases {
			if got := send(tc.payload); !strings.Contains(got, tc.want) {
				t.Errorf("%s: response=%q, want containing %q", tc.name, got, tc.want)
			}
		}
	})
}

// TestKittyShmMediaRelaxedNameRoundTrip pins the kitty 2efa09d acceptance the fix exists for: the sandboxed-macOS spelling — no leading slash — reaches the same reader and unlink contract as the classic leading-slash form, and redundant leading slashes strip to the same object (glibc parity).
func TestKittyShmMediaRelaxedNameRoundTrip(t *testing.T) {
	if _, err := os.Stat("/dev/shm"); err != nil {
		t.Skip("no /dev/shm on this platform — the darwin leg runs the same reader via raw shm_open")
	}
	pix := []byte{0x0A, 0x0B, 0x0C, 0x0D}
	spellings := []string{"crane-relaxed-shm", "//crane-relaxed-shm"}
	for _, spelling := range spellings {
		path := "/dev/shm/" + strings.TrimLeft(spelling, "/")
		if err := os.WriteFile(path, pix, 0o600); err != nil {
			t.Fatalf("setup: create shm object for %q: %v", spelling, err)
		}

		term := newTerm(4, 8, 10)
		sendKittyAPC(term, "a=t,t=s,f=32,s=1,v=1,i=6;"+base64.StdEncoding.EncodeToString([]byte(spelling)))
		stored, ok := term.kittyImages[6]
		if !ok {
			t.Fatalf("relaxed spelling %q did not store the shm-read pixels", spelling)
		}
		if string(stored.Pixels) != string(pix) {
			t.Fatalf("relaxed spelling %q: stored pixels=%X, want %X", spelling, stored.Pixels, pix)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("relaxed spelling %q: object survived the read: stat err=%v (the terminal must unlink)", spelling, err)
		}
	}
}
