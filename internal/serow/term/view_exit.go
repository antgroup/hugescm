package term

// view_exit.go owns the shell exit transition: marking the view exited,
// waking the page, and reporting the reaped exit status once.

// onShellExit notices the child process going away, records the reaped
// exit status, and runs the exit hook once.
func (tv *View) onShellExit() {
	tv.exitOnce.Do(func() {
		tv.RunsMu.Lock()
		if tv.searchTimer != nil {
			tv.searchTimer.Stop()
			tv.searchTimer = nil
		}
		tv.RunsMu.Unlock()
		tv.Exited.Store(true)
		tv.wakeup()
		if tv.OnWake != nil {
			tv.OnWake() // the page's dead-shell face and its restart verb
		}
		go func() {
			code := tv.Pty.WaitExit()
			tv.ExitCode.Store(int32(code))
			if tv.OnExit != nil {
				tv.OnExit(code)
			}
			tv.wakeup()
			if tv.OnWake != nil {
				tv.OnWake()
			}
		}()
	})
}

func (tv *View) wakeup() {
	if f := tv.invalidate.Load(); f != nil {
		(*f)()
	}
}
