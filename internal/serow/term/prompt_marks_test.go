package term

// prompt_marks_test.go covers command navigation and the render-state
// command metadata the guide and sticky header paint from.

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
)

func TestCommandNavigationAndStickySource(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no POSIX sh on this machine")
	}
	tv := New(Options{
		Spawn:      Spawn{Shell: sh, Args: []string{"-c", "sleep 5"}, Dir: t.TempDir()},
		Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11, LightOpt: true},
		Scrollback: 200,
	})
	defer tv.Close()
	if tv.Surf == nil {
		t.Fatal("terminal surface missing")
	}

	var b strings.Builder
	emit := func(line string, outputLines, exit int) {
		fmt.Fprintf(&b, "\x1b]133;A\x07$ \x1b]133;B\x07%s\r\n", line)
		fmt.Fprintf(&b, "\x1b]133;C;cmdline=%s\x07", line)
		for range outputLines {
			fmt.Fprintf(&b, "%s out\r\n", line)
		}
		fmt.Fprintf(&b, "\x1b]133;D;%d\x07", exit)
	}
	emit("first", 2, 0)
	emit("false", 12, 2)
	emit("make", 12, 0)
	tv.Surf.Inject([]byte(b.String()))

	rs := tv.RS
	rs.Update()
	marks := tv.Surf.CommandMarks()
	if len(marks) != 3 {
		t.Fatalf("CommandMarks = %+v, want 3", marks)
	}
	if marks[0].CommandLine != "first" || marks[0].ExitCode != 0 ||
		marks[1].CommandLine != "false" || marks[1].ExitCode != 2 ||
		marks[2].CommandLine != "make" || marks[2].ExitCode != 0 {
		t.Fatalf("marks = %+v", marks)
	}
	// At the live bottom the second command's prompt has scrolled above
	// the viewport while its output still occupies the top row.
	meta, ok := rs.CommandAbove()
	if !ok || meta.CommandLine != "false" || meta.ExitCode != 2 {
		t.Fatalf("sticky at live bottom = %+v / %v, want failed false command", meta, ok)
	}

	// Previous walks each prompt to the top; the viewport then starts on
	// the prompt row so the sticky header yields to the row itself.
	if !tv.ScrollToPrevCommand() {
		t.Fatal("previous command did not move from the live bottom")
	}
	off, _ := tv.Surf.ViewportStripe()
	wantOff := int(-marks[1].Line)
	if off != wantOff {
		t.Fatalf("offset after prev = %d, want %d", off, wantOff)
	}
	rs.Update()
	if _, ok := rs.CommandAbove(); ok {
		t.Error("sticky stayed while the prompt row is the top visible row")
	}
	if got := rs.RowMeta(0); got.Prompt != 1 || got.CommandLine != "false" || got.ExitCode != 2 {
		t.Errorf("top row meta = %+v, want the failed false prompt", got)
	}
	if !tv.ScrollToPrevCommand() {
		t.Fatal("previous command did not reach the first prompt")
	}
	rs.Update()
	if got := rs.RowMeta(0); got.CommandLine != "first" || got.ExitCode != 0 {
		t.Errorf("first top row meta = %+v", got)
	}
	if tv.ScrollToPrevCommand() {
		t.Error("previous command moved past the first prompt")
	}

	// Next walks forward and finally returns to the live bottom.
	if !tv.ScrollToNextCommand() {
		t.Fatal("next command did not move back to the second prompt")
	}
	off, _ = tv.Surf.ViewportStripe()
	if off != wantOff {
		t.Fatalf("offset after next = %d, want %d", off, wantOff)
	}
	if !tv.ScrollToNextCommand() {
		t.Fatal("next command did not return to the live bottom")
	}
	off, _ = tv.Surf.ViewportStripe()
	if off != 0 {
		t.Fatalf("offset at live bottom = %d, want 0", off)
	}
	if tv.ScrollToNextCommand() {
		t.Error("next command moved past the live bottom")
	}
}
