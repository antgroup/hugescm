package crosswords

import (
	"crypto/sha256"
	"os"
	"strings"
	"testing"
)

// program_resume_bubbletea22_test.go replays a capture emitted for real by bubbletea v2.2.0 (x/ansi v0.12.0) under a PTY with OSC7577_TOKEN=dummy-token-replace-me. The four frames are, in order: a set report from the first render, the clear caused by the resume being withdrawn, and the >2048-byte/>64-arg fallback pair (clear prepended before an over-limit set).

func TestResumeBubbletea22ScannerExtraction(t *testing.T) {
	raw, err := os.ReadFile("testdata/bubbletea22_osc7577.bin")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "\x1b]7577;"); n != 4 {
		t.Fatalf("capture holds %d ]7577; openers, want 4", n)
	}
	sink := &resumeScanSink{}
	sc := &ResumeScanner{}
	sc.Feed(raw, sink.deliver)
	if len(sink.bodies) != 4 {
		t.Fatalf("extracted %d frames from bubbletea's stream, want 4", len(sink.bodies))
	}
	for i, body := range sink.bodies {
		if want := resumeScanFrame + len(body) + 1; sink.lens[i] != want {
			t.Errorf("frame %d: seqLen = %d, want %d (BEL-terminated whole sequence)", i, sink.lens[i], want)
		}
	}
}

func TestResumeBubbletea22WireShape(t *testing.T) {
	raw, err := os.ReadFile("testdata/bubbletea22_osc7577.bin")
	if err != nil {
		t.Fatal(err)
	}
	for i, frame := range strings.Split(string(raw), "\x1b]7577;")[1:] {
		// bubbletea terminates with BEL, never ST; rendering traffic resumes after.
		end := strings.IndexByte(frame, 0x07)
		if end < 0 {
			t.Fatalf("frame %d has no BEL terminator", i)
		}
		body := frame[:end]
		if body[len(body)-sha256.Size*2-5:len(body)-sha256.Size*2] != ":mac=" || !isResumeHex([]byte(body[len(body)-sha256.Size*2:])) {
			t.Errorf("frame %d: mac is not the trailing key", i)
		}
	}
}

func TestResumeBubbletea22Judgments(t *testing.T) {
	raw, err := os.ReadFile("testdata/bubbletea22_osc7577.bin")
	if err != nil {
		t.Fatal(err)
	}
	sink := &resumeScanSink{}
	sc := &ResumeScanner{}
	sc.Feed(raw, sink.deliver)
	if len(sink.bodies) != 4 {
		t.Fatalf("extracted %d frames, want 4", len(sink.bodies))
	}
	for i, body := range sink.bodies {
		// The capture is from a POSIX host; pin it against the POSIX grammar on every host.
		r := readProgramResume([]byte(body), resumeTestToken, sink.lens[i], false)
		switch i {
		case 0:
			want := []string{"nvim", "-S", "/home/user/.local/state/nvim/sessions/8f2c1d.vim"}
			if r.Verdict != ProgramResumeAccept || r.Report.Cwd != "/home/user/work" || !equalResumeArgv(r.Report.Argv, want) {
				t.Fatalf("set report %d = %+v, want accept with argv %q cwd /home/user/work", i, r, want)
			}
		case 1, 2:
			if r.Verdict != ProgramResumeAccept || !r.Report.Clear || r.Report.Argv != nil {
				t.Fatalf("clear report %d = %+v, want accept with no argv", i, r)
			}
		case 3:
			// Over both limits: bubbletea's own prepended clear decoded above, the oversized set itself must reject — but name its owner.
			if r.Verdict != ProgramResumeReject || r.Report.Pid == 0 || r.Report.Time == 0 {
				t.Fatalf("over-limit set %d = %+v, want reject naming its owner", i, r)
			}
		}
	}
}

func equalResumeArgv(got, want []string) bool {
	return len(got) == len(want) && strings.Join(got, "\x00") == strings.Join(want, "\x00")
}
