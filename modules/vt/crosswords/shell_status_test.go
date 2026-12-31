package crosswords

import "testing"

func TestShellStatusOSC133Transitions(t *testing.T) {
	term, spy, _ := newSpyTerm(4, 16, 0)
	feed(term, "\x1b]133;A\x07")
	if got := term.shellStatus; got.Phase != ShellIdle {
		t.Fatalf("after A status=%+v, want idle", got)
	}
	feed(term, "\x1b]133;B\x07\x1b]133;C\x07")
	if got := term.shellStatus; got.Phase != ShellRunning || got.HasExitCode {
		t.Fatalf("after C status=%+v, want running without code", got)
	}
	feed(term, "\x1b]133;D;7\x07")
	if got := term.shellStatus; got.Phase != ShellIdle || !got.HasExitCode || got.ExitCode != 7 {
		t.Fatalf("after D;7 status=%+v, want idle/7", got)
	}
	// Running keeps the previous result available.
	feed(term, "\x1b]133;C\x07")
	if got := term.shellStatus; got.Phase != ShellRunning || !got.HasExitCode || got.ExitCode != 7 {
		t.Fatalf("running status=%+v, want running keeping 7", got)
	}
	// Exit-less D while running ends the command without a code.
	feed(term, "\x1b]133;D\x07")
	if got := term.shellStatus; got.Phase != ShellIdle || got.HasExitCode {
		t.Fatalf("running exit-less D status=%+v, want idle no code", got)
	}
	// Exit-less D at a prompt (empty/interrupted line) keeps the last result.
	feed(term, "\x1b]133;A\x07\x1b]133;C\x07\x1b]133;D;7\x07\x1b]133;D\x07")
	if got := term.shellStatus; got.Phase != ShellIdle || !got.HasExitCode || got.ExitCode != 7 {
		t.Fatalf("prompt exit-less D status=%+v, want idle keeping 7", got)
	}
	// A new prompt that strands a running command clears the result.
	feed(term, "\x1b]133;C\x07\x1b]133;A\x07")
	if got := term.shellStatus; got.Phase != ShellIdle || got.HasExitCode || got.ExitCode != 0 {
		t.Fatalf("stranded running status=%+v, want idle no code", got)
	}
	// D without a valid code clears the result too.
	feed(term, "\x1b]133;C\x07\x1b]133;D;oops\x07")
	if got := term.shellStatus; got.Phase != ShellIdle || got.HasExitCode {
		t.Fatalf("malformed D status=%+v, want idle no code", got)
	}
	if len(spy.shellStatuses) == 0 {
		t.Fatal("OnShellStatus never fired")
	}
	// RIS drops the shell status back to unknown.
	feed(term, "\x1b]133;C\x07\x1bc")
	if got := term.shellStatus; got.Phase != ShellUnknown || got.HasExitCode {
		t.Fatalf("after RIS status=%+v, want unknown", got)
	}
}
