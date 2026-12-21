package vt

// prompt_meta_test.go pins the shell-integration row metadata the host
// draws command guides and the sticky command header from: command lines
// on prompt rows, exit codes from 133;D, the viewport mapping and scroll.

import "testing"

func TestPromptMetadataOnRenderStateAndCommandMarks(t *testing.T) {
	surf := newTestSurface(t, 30, 6)
	// Two commands: the first is clean, the second exits 3.
	surf.Inject([]byte("\x1b]133;A\x07$ \x1b]133;B\x07echo one\r\n" +
		"\x1b]133;C;cmdline=echo one\x07one\r\n\x1b]133;D;0\x07" +
		"\x1b]133;A\x07$ \x1b]133;B\x07false\r\n" +
		"\x1b]133;C;cmdline=false\x07boom\r\n\x1b]133;D;3\x07"))
	rs := surf.NewRenderState()
	rs.Update()

	if got := rs.RowMeta(0); got.Prompt != 1 || got.CommandLine != "echo one" || got.ExitCode != 0 {
		t.Errorf("row 0 meta = %+v, want prompt/echo one/0", got)
	}
	if got := rs.RowMeta(2); got.Prompt != 1 || got.CommandLine != "false" || got.ExitCode != 3 {
		t.Errorf("row 2 meta = %+v, want prompt/false/3", got)
	}
	if _, ok := rs.CommandAbove(); ok {
		t.Error("a prompt visible at the top row still pinned a sticky header")
	}
	marks := surf.CommandMarks()
	if len(marks) != 2 {
		t.Fatalf("CommandMarks = %+v, want 2", marks)
	}
	if marks[0].Line != 0 || marks[0].CommandLine != "echo one" || marks[0].ExitCode != 0 {
		t.Errorf("mark 0 = %+v", marks[0])
	}
	if marks[1].Line != 2 || marks[1].CommandLine != "false" || marks[1].ExitCode != 3 {
		t.Errorf("mark 1 = %+v", marks[1])
	}

	// Scrolling the prompts off the top leaves the nearest one above the
	// viewport available as the sticky header, with its exit code.
	for range 6 {
		surf.Inject([]byte("more\r\n"))
	}
	rs.Update()
	meta, ok := rs.CommandAbove()
	if !ok {
		t.Fatal("no command above after scrolling past the prompt")
	}
	if meta.CommandLine != "false" || meta.ExitCode != 3 {
		t.Errorf("sticky command = %+v, want the failed second command", meta)
	}
	marks = surf.CommandMarks()
	if len(marks) != 2 || marks[1].Line >= 0 || marks[1].CommandLine != "false" {
		t.Errorf("scrolled marks = %+v", marks)
	}
	if got := rs.RowMeta(0); got.Prompt != 0 {
		t.Errorf("top row meta after scroll = %+v, want no prompt", got)
	}
}

func TestPromptMetadataVSCode633(t *testing.T) {
	surf := newTestSurface(t, 30, 5)
	surf.Inject([]byte("\x1b]633;A\x07$ \x1b]633;B\x07ls -la\r\n" +
		"\x1b]633;E;ls -la\x07\x1b]633;C\x07out\r\n\x1b]633;D;2\x07"))
	marks := surf.CommandMarks()
	if len(marks) != 1 {
		t.Fatalf("633 CommandMarks = %+v, want 1", marks)
	}
	if marks[0].CommandLine != "ls -la" || marks[0].ExitCode != 2 {
		t.Errorf("633 mark = %+v, want ls -la/2", marks[0])
	}
	// Percent/quote forms on 133;C parse the same as the passive tracker.
	surf2 := newTestSurface(t, 30, 5)
	surf2.Inject([]byte("\x1b]133;A\x07$ \x1b]133;B\x07echo hi\r\n" +
		"\x1b]133;C;cmdline_url=echo%20hi\x07hi\r\n\x1b]133;D;0\x07"))
	marks = surf2.CommandMarks()
	if len(marks) != 1 || marks[0].CommandLine != "echo hi" {
		t.Fatalf("cmdline_url mark = %+v", marks)
	}
}
