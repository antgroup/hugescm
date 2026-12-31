package crosswords

import "testing"

func TestOSC133CommandLines(t *testing.T) {
	cases := []struct {
		in       string
		want     string
		expanded string
	}{
		{"\x1b]133;C;cmdline=ls\\ -la\x07", "ls -la", ""},
		{"\x1b]133;C;cmdline=echo\\ \\\"hi\\ there\\\"\x07", `echo "hi there"`, ""},
		{"\x1b]133;C;cmdline_url=%2Fbin%2Fsh\x07", "/bin/sh", ""},
		{"\x1b]133;C;cmdline=ll;cmdline_expanded=echo\\ listing\x07", "ll", "echo listing"},
		{"\x1b]133;C;cmdline=echo\\ hi\\;\\ false\x07", "echo hi; false", ""},
	}
	for _, tc := range cases {
		term, spy, _ := newSpyTerm(2, 20, 0)
		feed(term, tc.in)
		if got := term.CommandLine(); got != tc.want {
			t.Errorf("%q: cmdline = %q, want %q", tc.in, got, tc.want)
		}
		if got := term.CommandLineExpanded(); got != tc.expanded {
			t.Errorf("%q: expanded = %q, want %q", tc.in, got, tc.expanded)
		}
		if len(spy.cmdStarted) != 1 || spy.cmdStarted[0].cmdline != tc.want || spy.cmdStarted[0].expanded != tc.expanded {
			t.Errorf("%q: action = %+v", tc.in, spy.cmdStarted)
		}
	}
}

func TestOSC133PromptOptions(t *testing.T) {
	term := newTerm(2, 20, 0)
	feed(term, "\x1b]133;A;special_key=1;click_events=2\x07")
	if !term.promptSpecialKey || term.promptClickEvents != 2 {
		t.Fatalf("options = %v/%d", term.promptSpecialKey, term.promptClickEvents)
	}
	feed(term, "\x1b]133;A;click_events=1\x07")
	if term.promptSpecialKey || term.promptClickEvents != 1 {
		t.Fatalf("reset options = %v/%d", term.promptSpecialKey, term.promptClickEvents)
	}
	feed(term, "\x1bc")
	if term.promptSpecialKey || term.promptClickEvents != 0 {
		t.Fatalf("RIS kept options = %v/%d", term.promptSpecialKey, term.promptClickEvents)
	}
}
