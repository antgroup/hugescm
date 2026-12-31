package crosswords

// ShellPhase is the shell activity reported by OSC 133 markers.
type ShellPhase uint8

const (
	ShellUnknown ShellPhase = iota // no marker has reported activity yet
	ShellIdle                      // at a prompt or a command has finished
	ShellRunning                   // a command started and has not finished
)

// ShellStatus is the last reported shell activity and result. A running command
// leaves the previous result available; HasExitCode is false until the shell
// reports a result, when a command ends without a valid code, or after RIS.
type ShellStatus struct {
	Phase       ShellPhase
	ExitCode    int
	HasExitCode bool
}

// ShellStatus returns the last OSC 133 shell status; callers hold the surface lock.
func (t *Crosswords) ShellStatus() ShellStatus { return t.shellStatus }

// ShellStatusDelegate is the optional crosswords.Delegate extension for shell
// status updates; delegates without it keep the old OnCommandExit-only contract.
type ShellStatusDelegate interface {
	OnShellStatus(ShellStatus)
}

// updateShellStatus stores next and fans it out only when it differs.
func (t *Crosswords) updateShellStatus(next ShellStatus) {
	if next == t.shellStatus {
		return
	}
	t.shellStatus = next
	if d, ok := t.delegate.(ShellStatusDelegate); ok {
		d.OnShellStatus(next)
	}
}

// setPromptShellStatus handles a prompt/input marker: a running command's
// result that was never closed is dropped, and the shell is idle.
func (t *Crosswords) setPromptShellStatus() {
	st := t.shellStatus
	if st.Phase == ShellRunning {
		st = ShellStatus{}
	}
	st.Phase = ShellIdle
	t.updateShellStatus(st)
}

// commandExitShellStatus folds 133;D with its optional numeric code into the
// status, mirroring the ghostty/mygo prompt-tracker rules.
func (t *Crosswords) commandExitShellStatus(hasCode bool, code int, codeOK bool) {
	if !hasCode && t.shellStatus.Phase != ShellRunning {
		// An empty or interrupted line: the last command's result stays.
		st := t.shellStatus
		st.Phase = ShellIdle
		t.updateShellStatus(st)
		return
	}
	st := ShellStatus{Phase: ShellIdle}
	if hasCode && codeOK {
		st.ExitCode = code
		st.HasExitCode = true
	}
	t.updateShellStatus(st)
}
