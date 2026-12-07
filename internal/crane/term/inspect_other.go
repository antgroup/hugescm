//go:build js

package term

// inspect_other.go degrades to the shell's own pid + exit state where no
// PTY master or process tree exists; Available=false keeps the chrome on
// its shell persona.
func (tv *TermView) Inspect() InspectInfo {
	return InspectInfo{Exited: tv.Exited.Load()}
}
