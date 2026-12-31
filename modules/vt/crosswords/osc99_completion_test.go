package crosswords

import "testing"

func TestOSC99QueryReply(t *testing.T) {
	term, _, pty := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]99;i=myid:p=?;\x1b\\")
	want := "\x1b]99;i=myid:p=?;a=focus,report:o=always,unfocused,invisible:u=0,1,2:p=title,body,?,close,icon,alive,buttons:c=1:w=1:s=system,silent,error,info,question,warn,warning\x1b\\"
	if got := pty.String(); got != want {
		t.Fatalf("query reply = %q want %q", got, want)
	}
	pty.Reset()
	feed(term, "\x1b]99;p=?;\x1b\\")
	if got := pty.String(); got != "\x1b]99;i=0:p=?;a=focus,report:o=always,unfocused,invisible:u=0,1,2:p=title,body,?,close,icon,alive,buttons:c=1:w=1:s=system,silent,error,info,question,warn,warning\x1b\\" {
		t.Fatalf("id-less query reply = %q", got)
	}
	term.SetNotifySupport(NotifySupport{})
	pty.Reset()
	feed(term, "\x1b]99;p=?;\x1b\\")
	if got := pty.String(); got != "\x1b]99;i=0:p=?;a=focus,report:o=always,unfocused,invisible:u=0,1,2:p=title,?,close,icon,alive:w=1:s=system,silent,error,info,question,warn,warning\x1b\\" {
		t.Fatalf("limited query reply = %q", got)
	}
}

func TestOSC99AliveButtonsAndActivation(t *testing.T) {
	term, spy, pty := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]99;i=first;one\x1b\\")
	feed(term, "\x1b]99;i=second:c=1:a=report,finish:d=0;two\x1b\\")
	feed(term, "\x1b]99;i=second:p=buttons;Retry Abort  Details\x1b\\")
	if len(spy.osc99) != 2 {
		t.Fatalf("events = %+v", spy.osc99)
	}
	n := spy.osc99[1]
	if len(n.Buttons) != 3 || n.Buttons[0] != "Retry" || n.Buttons[1] != "Abort" || n.Buttons[2] != "Details" {
		t.Fatalf("buttons = %+v", n.Buttons)
	}
	if !n.Report || !n.Focus {
		t.Fatalf("actions = %+v", n)
	}
	pty.Reset()
	feed(term, "\x1b]99;i=probe:p=alive;\x1b\\")
	if got := pty.String(); got != "\x1b]99;i=probe:p=alive;first,second\x1b\\" {
		t.Fatalf("alive = %q", got)
	}
	pty.Reset()
	feed(term, "\x1b]99;p=alive;\x1b\\")
	if pty.Len() != 0 {
		t.Fatalf("id-less alive answered: %q", pty.String())
	}
	// Activation reports the absent button and keeps the notification alive (close report requested).
	if !term.ActivateNotification("second", 0) {
		t.Fatal("activation not reported")
	}
	if got := pty.String(); got != "\x1b]99;i=second;\x1b\\" {
		t.Fatalf("activation = %q", got)
	}
	pty.Reset()
	if !term.ActivateNotification("second", 2) {
		t.Fatal("button activation not reported")
	}
	if got := pty.String(); got != "\x1b]99;i=second;2\x1b\\" {
		t.Fatalf("button activation = %q", got)
	}
	pty.Reset()
	if term.ActivateNotification("first", 0) {
		t.Fatal("plain notification reported activation")
	}
	if pty.Len() != 0 {
		t.Fatalf("plain activation wrote %q", pty.String())
	}
	feed(term, "\x1b]99;i=probe:p=alive;\x1b\\")
	if got := pty.String(); got != "\x1b]99;i=probe:p=alive;second\x1b\\" {
		t.Fatalf("alive after plain activation = %q", got)
	}
	pty.Reset()
	term.NotificationClosedUntracked("second")
	if got := pty.String(); got != "\x1b]99;i=second:p=close;untracked\x1b\\" {
		t.Fatalf("untracked close = %q", got)
	}
	pty.Reset()
	feed(term, "\x1b]99;i=probe:p=alive;\x1b\\")
	if got := pty.String(); got != "\x1b]99;i=probe:p=alive;\x1b\\" {
		t.Fatalf("alive after close = %q", got)
	}
}

func TestOSC99CloseAndResetAlive(t *testing.T) {
	term, spy, pty := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]99;i=a;one\x1b\\")
	feed(term, "\x1b]99;i=a:p=close;\x1b\\")
	if len(spy.osc99) != 2 || !spy.osc99[1].Close {
		t.Fatalf("close event = %+v", spy.osc99)
	}
	pty.Reset()
	feed(term, "\x1b]99;i=probe:p=alive;\x1b\\")
	if got := pty.String(); got != "\x1b]99;i=probe:p=alive;\x1b\\" {
		t.Fatalf("alive after p=close = %q", got)
	}
	feed(term, "\x1b]99;i=b;two\x1b\\")
	feed(term, "\x1bc")
	pty.Reset()
	feed(term, "\x1b]99;i=probe:p=alive;\x1b\\")
	if got := pty.String(); got != "\x1b]99;i=probe:p=alive;\x1b\\" {
		t.Fatalf("alive after RIS = %q", got)
	}
}
