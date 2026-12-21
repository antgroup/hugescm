package term

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/vt"
)

func feedOSCs(s *oscScanner, data string) []string {
	var out []string
	s.feed([]byte(data), func(body []byte) {
		out = append(out, string(body))
	})
	return out
}

// TestOSCScannerChunksAndSkippedStrings pins stream extraction across
// chunk boundaries, BEL/ST terminators, and skipping CSI/DCS strings.
func TestOSCScannerChunksAndSkippedStrings(t *testing.T) {
	var s oscScanner
	var got []string
	emit := func(body []byte) { got = append(got, string(body)) }
	stream := "\x1b[31mred\x1b]0;title\x07" +
		"\x1bPfake\x1b]999;no\x07\x1b\\" +
		"\x1b]133;A\x1b\\" +
		"\x1b_Gpayload\x1b]888;no\x07\x1b\\" +
		"\x1b]633;E;ls\\x3b-la;n\x07"
	for i := 0; i < len(stream); i++ {
		s.feed([]byte(stream[i:i+1]), emit)
	}
	want := []string{"0;title", "133;A", "633;E;ls\\x3b-la;n"}
	if len(got) != len(want) {
		t.Fatalf("OSCs = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("OSC %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestOSCScannerDropsOversize checks an oversized body is discarded and
// the scanner resumes at the next OSC.
func TestOSCScannerDropsOversize(t *testing.T) {
	var s oscScanner
	var got []string
	emit := func(body []byte) { got = append(got, string(body)) }
	s.feed([]byte("\x1b]0;"+strings.Repeat("x", shellOSCLimit+10)+"\x07\x1b]133;B\x07"), emit)
	if len(got) != 1 || got[0] != "133;B" {
		t.Fatalf("after oversize got %q, want only 133;B", got)
	}
	if len(s.buf) != 0 || s.overflow {
		t.Errorf("scanner kept stale buffer state: len=%d overflow=%v", len(s.buf), s.overflow)
	}
}

// TestShellTracker133Lifecycle drives the FinalTerm marker lifecycle
// through the scanner: commands, exit codes, cwd and untrusted lines.
func TestShellTracker133Lifecycle(t *testing.T) {
	var s shellTracker
	feed := func(seq string) {
		var sc oscScanner
		sc.feed([]byte(seq), s.handleOSC)
	}
	s.setCwd("/tmp")
	feed("\x1b]133;A\x07\x1b]133;B\x07\x1b]133;C;cmdline_url=echo%20hi\x07")
	cap := s.snapshot()
	if !cap.Running || cap.CurrentCommand == nil || cap.CurrentCommand.Line != "echo hi" {
		t.Fatalf("in-flight command = %+v running=%v", cap.CurrentCommand, cap.Running)
	}
	if cap.CurrentCommand.Trusted {
		t.Error("133 command line was marked trusted")
	}
	feed("\x1b]133;D;0\x07")
	feed("\x1b]133;A\x07\x1b]133;C;cmdline='false'\x07\x1b]133;D;3\x07")
	cap = s.snapshot()
	if !cap.FinalTerm || cap.VSCode {
		t.Errorf("protocol flags = %+v", cap)
	}
	if len(cap.RecentCommands) != 2 {
		t.Fatalf("commands = %+v, want 2", cap.RecentCommands)
	}
	first, second := cap.RecentCommands[0], cap.RecentCommands[1]
	if first.Line != "echo hi" || first.Cwd != "/tmp" || !first.HasExit || first.ExitCode != 0 {
		t.Errorf("first command = %+v", first)
	}
	if second.Line != "false" || !second.HasExit || second.ExitCode != 3 {
		t.Errorf("second command = %+v", second)
	}
	if !cap.HasExit || cap.LastExit != 3 || cap.Running {
		t.Errorf("exit state = %+v running=%v", cap, cap.Running)
	}
	if last, ok := cap.LastCommand(); !ok || last.Line != "false" {
		t.Errorf("LastCommand = %+v / %v", last, ok)
	}
	if len(cap.RecentDirs) != 1 || cap.RecentDirs[0] != "/tmp" {
		t.Errorf("dirs = %v", cap.RecentDirs)
	}

	// A new prompt without D drops the in-flight command rather than
	// leaving Running stuck.
	feed("\x1b]133;C;cmdline=abandoned\x07\x1b]133;A\x07")
	cap = s.snapshot()
	if cap.Running || cap.CurrentCommand != nil || len(cap.RecentCommands) != 2 {
		t.Errorf("interrupted command state = %+v", cap)
	}

	// An exit-less D is not a new exit code or a command record.
	feed("\x1b]133;D\x07")
	if cap = s.snapshot(); len(cap.RecentCommands) != 2 || cap.LastExit != 3 {
		t.Errorf("exit-less D changed state: %+v", cap)
	}
}

// TestShellTracker633Nonce verifies OSC 633 command lines, nonce trust
// and cwd properties.
func TestShellTracker633Nonce(t *testing.T) {
	s := &shellTracker{nonce: "s3cr3t"}
	feed := func(seq string) {
		var sc oscScanner
		sc.feed([]byte(seq), s.handleOSC)
	}
	feed("\x1b]633;E;echo\\x20hi;wrong\x07\x1b]633;C\x07\x1b]633;D;0\x07")
	feed("\x1b]633;A\x07\x1b]633;B\x07\x1b]633;E;git\\x20status\\x3b\\x20-s;s3cr3t\x07\x1b]633;C\x07\x1b]633;D;2\x07")
	feed("\x1b]633;P;Cwd=/home/work;s3cr3t\x07")
	cap := s.snapshot()
	if !cap.VSCode || cap.FinalTerm {
		t.Errorf("protocol flags = %+v", cap)
	}
	if len(cap.RecentCommands) != 2 {
		t.Fatalf("commands = %+v, want 2", cap.RecentCommands)
	}
	if got := cap.RecentCommands[0]; got.Line != "echo hi" || got.Trusted {
		t.Errorf("untrusted command = %+v", got)
	}
	if got := cap.RecentCommands[1]; got.Line != "git status; -s" || !got.Trusted || got.ExitCode != 2 {
		t.Errorf("trusted command = %+v", got)
	}
	if cap.Cwd != "/home/work" || len(cap.RecentDirs) != 1 || cap.RecentDirs[0] != "/home/work" {
		t.Errorf("cwd state = %q dirs=%v", cap.Cwd, cap.RecentDirs)
	}
}

// TestShellTrackerBoundsAndDirs pins history bounds, line clamping and
// directory dedupe.
func TestShellTrackerBoundsAndDirs(t *testing.T) {
	var s shellTracker
	for i := range shellHistoryLimit + 20 {
		s.startCommand("cmd", false)
		s.finishCommand(i, true)
	}
	cap := s.snapshot()
	if len(cap.RecentCommands) != shellHistoryLimit {
		t.Fatalf("commands = %d, want %d", len(cap.RecentCommands), shellHistoryLimit)
	}
	if cap.RecentCommands[0].ExitCode != 20 || cap.RecentCommands[len(cap.RecentCommands)-1].ExitCode != shellHistoryLimit+19 {
		t.Errorf("history window = first %d last %d", cap.RecentCommands[0].ExitCode, cap.RecentCommands[len(cap.RecentCommands)-1].ExitCode)
	}
	long := strings.Repeat("a", shellLineLimit+50)
	s.startCommand(long, true)
	s.finishCommand(0, true)
	last, _ := s.snapshot().LastCommand()
	if !last.Truncated || last.Trusted || len(last.Line) > shellLineLimit+len("…") {
		t.Errorf("clamped line truncated=%v trusted=%v len=%d", last.Truncated, last.Trusted, len(last.Line))
	}

	for _, d := range []string{"/a", "/b", "/a", "/b", "/c"} {
		s.setCwd(d)
	}
	dirs := s.snapshot().RecentDirs
	if strings.Join(dirs, ",") != "/a,/b,/c" {
		t.Errorf("deduped dirs = %v", dirs)
	}
	for i := range shellDirLimit + 10 {
		s.setCwd("/dir" + strings.Repeat("x", i%3) + string(rune('A'+i%26)) + string(rune('a'+i/26)))
	}
	dirs = s.snapshot().RecentDirs
	if len(dirs) != shellDirLimit {
		t.Errorf("dir history = %d, want %d", len(dirs), shellDirLimit)
	}
	s.setCwd("")
	if cap := s.snapshot(); cap.Cwd != "" || len(cap.RecentDirs) != shellDirLimit {
		t.Errorf("empty cwd cleared history: %q %d", cap.Cwd, len(cap.RecentDirs))
	}
}

// TestViewShellCapabilities checks the passive view seam: observing raw
// output updates capabilities, cwd actions feed directory history, and
// snapshots do not alias the tracker's slices.
func TestViewShellCapabilities(t *testing.T) {
	var nilView *View
	if got := nilView.ShellCapabilities(); got.FinalTerm || got.VSCode || len(got.RecentCommands) != 0 {
		t.Errorf("nil view capabilities = %+v", got)
	}
	tv := &View{}
	tv.shell.nonce = "tok"
	tv.observeOutput([]byte("\x1b]133;A\x07"))
	tv.observeOutput([]byte("\x1b]633;E;ls;tok\x07\x1b]633;C\x07\x1b]633;D;0\x07"))
	tv.applyCWD(vt.CwdChangedAction{Cwd: "/w"})
	cap := tv.ShellCapabilities()
	if !cap.FinalTerm || !cap.VSCode || len(cap.RecentCommands) != 1 {
		t.Fatalf("capabilities = %+v", cap)
	}
	if cmd := cap.RecentCommands[0]; cmd.Line != "ls" || !cmd.Trusted || cmd.Cwd != "" {
		t.Errorf("command = %+v", cmd)
	}
	if len(cap.RecentDirs) != 1 || cap.RecentDirs[0] != "/w" {
		t.Errorf("dirs = %v", cap.RecentDirs)
	}
	// Mutating a snapshot must not touch the tracker.
	cap.RecentDirs[0] = "/mutated"
	cap.RecentCommands[0].Line = "mutated"
	again := tv.ShellCapabilities()
	if again.RecentDirs[0] != "/w" || again.RecentCommands[0].Line != "ls" {
		t.Errorf("snapshot aliased tracker state: %+v", again)
	}
}

// TestShellTrackerCapturesOutput drives the passive output capture across
// chunk boundaries: escape sequences are stripped, CRLF collapses, and
// backspace erases the previous rune.
func TestShellTrackerCapturesOutput(t *testing.T) {
	var s shellTracker
	var sc oscScanner
	feed := func(seq string) {
		sc.feedText([]byte(seq), s.handleOSC, s.handleOutputText)
	}
	feed("\x1b]133;A\x07$ \x1b]133;B\x07")
	feed("\x1b]133;C;cmdline=printf%20hi\x07")
	feed("\x1b[31mhe")
	feed("llo\x1b[0m\r\n")
	feed("ab\bC\t\x07\x1b]0;title\x07")
	if s.hasOutput {
		t.Fatal("output became available before the finish marker")
	}
	feed("\x1b]133;D;0\x07")
	if !s.hasOutput || s.outputTrunc {
		t.Fatalf("capture state = has=%v trunc=%v", s.hasOutput, s.outputTrunc)
	}
	if want := "hello\naC\t"; s.lastOutput != want {
		t.Errorf("output = %q, want %q", s.lastOutput, want)
	}

	// A lone CR starts a new line; CRLF stays one newline.
	feed("\x1b]133;C\x07one\rtwo\r\n\x1b]133;D;0\x07")
	if want := "one\ntwo\n"; s.lastOutput != want {
		t.Errorf("CR output = %q, want %q", s.lastOutput, want)
	}

	// An interrupted command's partial output never replaces the last.
	feed("\x1b]133;C\x07partial\x1b]133;A\x07")
	if s.lastOutput != "one\ntwo\n" {
		t.Errorf("aborted capture overwrote the last output: %q", s.lastOutput)
	}

	// Output past the bound is marked truncated and never shortened.
	var s2 shellTracker
	var sc2 oscScanner
	big := strings.Repeat("x", shellOutputLimit+64)
	sc2.feedText([]byte("\x1b]133;C\x07"+big+"\x1b]133;D;0\x07"), s2.handleOSC, s2.handleOutputText)
	if !s2.hasOutput || !s2.outputTrunc || len(s2.lastOutput) != shellOutputLimit {
		t.Errorf("bounded output = has=%v trunc=%v len=%d", s2.hasOutput, s2.outputTrunc, len(s2.lastOutput))
	}
}

// TestViewLastOutput checks the observer seam and the read accessor.
func TestViewLastOutput(t *testing.T) {
	var nilView *View
	if _, ok := nilView.LastOutput(); ok {
		t.Error("nil view reported output")
	}
	tv := &View{}
	if _, ok := tv.LastOutput(); ok {
		t.Error("fresh view reported output")
	}
	tv.observeOutput([]byte("\x1b]133;C\x07line1\r\n\x1b[1mline2\x1b[0m\r\n\x1b]133;D;0\x07"))
	out, ok := tv.LastOutput()
	if !ok || out.Text != "line1\nline2\n" || out.Truncated {
		t.Errorf("LastOutput = %+v / %v", out, ok)
	}
}

// TestViewCapturesRealShellOutput drives output capture through the real
// ioLoop: the markers reach capabilities while the grid paints the plain
// text with no escape junk.
func TestViewCapturesRealShellOutput(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no POSIX sh on this machine")
	}
	script := `printf '%b' '\033]133;A\007\033]133;B\007\033]133;C\007'; printf 'hello\n'; printf '\033]133;D;0\007'; sleep 2`
	tv := New(Options{
		Spawn: Spawn{
			Shell: sh, Args: []string{"-c", script}, Dir: t.TempDir(),
		},
		Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11, LightOpt: true},
		Scrollback: 100,
	})
	defer tv.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if out, ok := tv.LastOutput(); ok {
			if out.Text != "hello\n" || out.Truncated {
				t.Errorf("real shell output = %+v", out)
			}
			if grid := tv.GridText(); !strings.Contains(grid, "hello") {
				t.Errorf("grid lost the command output:\n%s", grid)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("real shell output never reached LastOutput")
}

// TestViewObservesRealShellOutput drives the passive observer through the
// real ioLoop: a marker-emitting shell must fill capabilities without
// changing what the vt surface receives.
func TestViewObservesRealShellOutput(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no POSIX sh on this machine")
	}
	script := `printf '%b' '\033]133;A\007\033]133;B\007\033]133;C;cmdline_url=echo%20ok\007\033]133;D;0\007\033]633;E;true;tok\007\033]633;C\007\033]633;D;4\007'; sleep 2`
	tv := New(Options{
		Spawn: Spawn{
			Shell: sh, Args: []string{"-c", script}, Dir: t.TempDir(),
			ShellNonce: "tok",
		},
		Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11, LightOpt: true},
		Scrollback: 100,
	})
	defer tv.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cap := tv.ShellCapabilities()
		if len(cap.RecentCommands) >= 2 {
			if !cap.FinalTerm || !cap.VSCode {
				t.Fatalf("protocol flags = %+v", cap)
			}
			if cap.RecentCommands[0].Line != "echo ok" || cap.RecentCommands[0].Trusted {
				t.Errorf("133 command = %+v", cap.RecentCommands[0])
			}
			if cmd := cap.RecentCommands[1]; cmd.Line != "true" || !cmd.Trusted || cmd.ExitCode != 4 {
				t.Errorf("633 command = %+v", cmd)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("real shell output never reached capabilities: %+v", tv.ShellCapabilities())
}
