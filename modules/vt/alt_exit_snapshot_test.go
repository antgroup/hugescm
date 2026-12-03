package vt

import (
	"fmt"
	"strings"
	"testing"
)

// TestAltScreenExitRestoresPrimarySnapshot pins the alt-exit snapshot contract: vim exits with a clear-screen + ?1049l and the NEXT Update must re-snapshot the PRIMARY grid (fullDamage from swapAlt) in one frame, for both the clear-then-exit and exit-then-clear orders.
func TestAltScreenExitRestoresPrimarySnapshot(t *testing.T) {
	orders := []struct {
		name  string
		enter string
		exit  string
	}{
		{"plainExit", "\x1b[?1049h", "\x1b[?1049l"},
		{"clearAltThenExit", "\x1b[?1049h", "\x1b[2J\x1b[H\x1b[?1049l"},
		// The verbatim first ~93 bytes a real macOS vim 9 paints on startup and the last ~120 on :q! exit (captured via script): modifyOtherKeys, app keypad, DECSTBM, title stack push/pop, bracketed-paste, DECCOLM-adjacent SGRs, cursor hides — _vim_ exits through all of these, _htop_ does not.
		{"realVimSession", "\x1b[?1049h\x1b[>4;2m\x1b[?1h\x1b=\x1b[?2004h\x1b[1;24r\x1b[?12h\x1b[?12l\x1b[22;2t\x1b[22;1t\x1b[27m\x1b[23m\x1b[29m\x1b[m\x1b[H\x1b[2J\x1b[?25l",
			"\x1b[1;1H\x1b[?25h\x1b[?4m\x1b[?25l\x1b[m\x1b[24;1H\x1b[K\x1b[24;1H:q!\r\x1b[?2004l\x1b[>4;m\x1b[23;2t\x1b[23;1t\x1b[24;1H\x1b[K\x1b[24;1H\x1b[?2004l\x1b[?1l\x1b>\x1b[?1049l\x1b[?25h\x1b[>4;m"},
	}
	for _, o := range orders {
		t.Run(o.name, func(t *testing.T) {
			s := newKeySurface(t, &outputTesterDelegate{})
			rs := NewRenderState(s)

			s.Inject([]byte("primary line\r\nshell $ "))
			rs.Update()
			if got, want := rs.TextRow(0), "primary line"; got != want {
				t.Fatalf("bootstrap row0=%q want %q", got, want)
			}

			s.Inject([]byte(o.enter + "\x1b[Hvim banner rows\r\nmore vim content"))
			rs.Update()
			if !rs.AltScreen() {
				t.Fatal("AltScreen should be on")
			}
			if got, want := rs.TextRow(0), "vim banner rows"; got != want {
				t.Fatalf("alt row0=%q want %q", got, want)
			}

			s.Inject([]byte(o.exit))
			rs.Update()

			if rs.AltScreen() {
				t.Fatal("AltScreen should be off after exit")
			}
			for row, want := range map[int]string{0: "primary line", 1: "shell $"} {
				if got := rs.TextRow(row); got != want {
					t.Fatalf("post-exit row%d=%q want %q (primary content restored, not the wiped alt screen)", row, got, want)
				}
			}
		})
	}
}

// TestAltScreenExitAfterResizeRestoresPrimary pins the on-iron repro: resizing the window WHILE a vim alt-screen is active (38→76 rows) then quitting must still snapshot the primary content (prompts + shell history), not collapse to a lone prompt row over blank lines — the primary grid's rows were lost across the inactive-resize at the flip frame.
func TestAltScreenExitAfterResizeRestoresPrimary(t *testing.T) {
	s := newKeySurface(t, &outputTesterDelegate{})
	rs := NewRenderState(s)

	// Fill the 8x3 primary viewport with per-row primary content.
	s.Inject([]byte("row zero primary\r\nrow one primary\r\nrow two primary"))
	rs.Update()

	s.Inject([]byte("\x1b[?1049h\x1b[Hvim"))
	rs.Update()
	if !rs.AltScreen() {
		t.Fatal("AltScreen should be on")
	}

	// The window grows 3→6 rows WHILE the alt screen is active (the user maximizes during vim).
	s.Resize(8, 6, 800, 400)
	rs.Update()

	s.Inject([]byte("\x1b[?1049l"))
	rs.Update()
	if rs.AltScreen() {
		t.Fatal("AltScreen should be off")
	}

	// After the swap-back the primary viewport must still contain the primary rows (a grow may pull scrollback above them), not a lone line over blanks.
	if rs.Lines() != 6 {
		t.Fatalf("post-exit lines=%d, want 6 (the resize stuck)", rs.Lines())
	}
	found := 0
	for i := range rs.Lines() {
		if row := rs.TextRow(i); row != "" {
			found++
			t.Logf("row %d: %q", i, row)
		}
	}
	if found == 0 {
		t.Fatal("post-resize alt exit: ALL primary rows empty — the white-screen regression (primary content lost across the inactive-grid resize)")
	}
	if got := rs.TextRow(0); got == "" {
		for i := range rs.Lines() {
			if row := rs.TextRow(i); strings.Contains(row, "primary") {
				return // content survived somewhere — the grid did not blank
			}
		}
		t.Fatalf("no row carries the primary content after the alt-exit; row0=%q", got)
	}
}

// TestAltScreenExitAfterBigResizeRestoresPrimary is the on-iron geometry variant (160 cols, 38→76 rows): if only the small grid held the content, the real-machine resize loses the primary rows.
func TestAltScreenExitAfterBigResizeRestoresPrimary(t *testing.T) {
	e := NewEngine(&outputTesterDelegate{})
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 160, Rows: 38, Scrollback: 1000})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	rs := NewRenderState(s)
	for i := range 40 {
		s.Inject(fmt.Appendf(nil, "primary line no-%03d of the shell history\n", i))
	}
	s.Inject([]byte("\x1b[?1049h\x1b[Hvim"))
	rs.Update()
	s.Resize(160, 76, 2560, 1373)
	rs.Update()
	s.Inject([]byte("\x1b[?1049l"))
	rs.Update()
	nonEmpty := 0
	for i := range rs.Lines() {
		if rs.TextRow(i) != "vim" && rs.TextRow(i) != "" {
			nonEmpty++
		}
	}
	if nonEmpty == 0 {
		t.Fatal("all primary rows lost across the in-alt resize — the white-screen repro at real geometry")
	}
	t.Logf("non-empty rows after exit: %d of %d", nonEmpty, rs.Lines())
}
