package vt

import (
	"strings"
	"testing"
)

// history_sgr_test.go — the styled whole-grid readback: text shape, SGR replay, caps.

func TestHistorySGR_EmptyGridIsEmpty(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	if got := s.HistorySGR(0, 0); got != "" {
		t.Fatalf("HistorySGR on a blank grid = %q, want \"\"", got)
	}
}

// TestHistorySGR_PlainTextTrimsAndJoins: trailing blanks drop, hard rows separate, no trailing newline.
func TestHistorySGR_PlainTextTrimsAndJoins(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s.Inject([]byte("hello   \r\nworld"))
	if got, want := s.HistorySGR(0, 0), "hello\nworld"; got != want {
		t.Fatalf("HistorySGR = %q, want %q", got, want)
	}
}

// TestHistorySGR_SoftWrapJoins: a wrapped logical line replays without a newline.
func TestHistorySGR_SoftWrapJoins(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 4, Rows: 3})
	s.Inject([]byte("abcdef"))
	if got, want := s.HistorySGR(0, 0), "abcdef"; got != want {
		t.Fatalf("HistorySGR = %q, want %q (rows rejoined)", got, want)
	}
}

// TestHistorySGR_EmitsSGRForStyledCells: flags and colors ride a whitelist SGR sequence, reset on pen change.
func TestHistorySGR_EmitsSGRForStyledCells(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 16, Rows: 2})
	s.Inject([]byte("\x1b[1;31mred\x1b[0m plain"))
	if got, want := s.HistorySGR(0, 0), "\x1b[1;31;49mred\x1b[0m plain"; got != want {
		t.Fatalf("HistorySGR = %q, want %q", got, want)
	}
}

// TestHistorySGR_ColorKinds: named 16, indexed, and truecolor each map onto their SGR form.
func TestHistorySGR_ColorKinds(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"bright", "\x1b[91mx", "\x1b[91;49mx\x1b[0m"},
		{"indexed", "\x1b[38;5;200mx", "\x1b[38;5;200;49mx\x1b[0m"},
		{"truecolor-fg", "\x1b[38;2;1;2;3mx", "\x1b[38;2;1;2;3;49mx\x1b[0m"},
		{"truecolor-bg", "\x1b[48;2;4;5;6mx", "\x1b[39;48;2;4;5;6mx\x1b[0m"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
			s.Inject([]byte(tc.in))
			if got := s.HistorySGR(0, 0); got != tc.want {
				t.Fatalf("HistorySGR = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestHistorySGR_AllFlagsAndUnderlineCollapse: every attribute bit maps to its SGR, underline variants fold to 4.
func TestHistorySGR_AllFlagsAndUnderlineCollapse(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	s.Inject([]byte("\x1b[2;3;4:3;7;8;9mx"))
	if got, want := s.HistorySGR(0, 0), "\x1b[2;3;4;7;8;9;39;49mx\x1b[0m"; got != want {
		t.Fatalf("HistorySGR = %q, want %q", got, want)
	}
}

// TestHistorySGR_GraphemeTailSurvives: a combining mark in the cell's extras replays attached to its base.
func TestHistorySGR_GraphemeTailSurvives(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	s.Inject([]byte("é"))
	if got, want := s.HistorySGR(0, 0), "é"; got != want {
		t.Fatalf("HistorySGR = %q, want %q (combining tail kept)", got, want)
	}
}

// TestHistorySGR_BlockLeadExportsPayload: an OSC 66 lead exports the block text once; followers emit nothing.
func TestHistorySGR_BlockLeadExportsPayload(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 12, Rows: 3})
	s.Inject([]byte("\x1b]66;s=2:w=2;ab\x1b\\"))
	if got, want := s.HistorySGR(0, 0), "ab"; got != want {
		t.Fatalf("HistorySGR = %q, want %q", got, want)
	}
}

// TestHistorySGR_UnderlineRuleSurvivesTrim: underlined blanks draw a rule, so the trim keeps them.
func TestHistorySGR_UnderlineRuleSurvivesTrim(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	s.Inject([]byte("x\x1b[4m   \x1b[0m"))
	if got, want := s.HistorySGR(0, 0), "x\x1b[4;39;49m   \x1b[0m"; got != want {
		t.Fatalf("HistorySGR = %q, want %q", got, want)
	}
}

// TestHistorySGR_BGOnlyFill: an erased background replays as colored blanks, not dropped.
func TestHistorySGR_BGOnlyFill(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 4, Rows: 2})
	s.Inject([]byte("\x1b[48;2;9;9;9m\x1b[2J"))
	want := "\x1b[39;48;2;9;9;9m    \x1b[0m\n\x1b[39;48;2;9;9;9m    \x1b[0m"
	if got := s.HistorySGR(0, 0); got != want {
		t.Fatalf("HistorySGR = %q, want %q", got, want)
	}
}

// TestHistorySGR_MaxLines: the cap keeps the newest lines.
func TestHistorySGR_MaxLines(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 4, Scrollback: 50})
	var in strings.Builder
	for i := 1; i <= 10; i++ {
		in.WriteString("L")
		in.WriteString(string(rune('0' + i/10)))
		in.WriteString(string(rune('0' + i%10)))
		if i < 10 {
			in.WriteString("\r\n")
		}
	}
	s.Inject([]byte(in.String()))
	if got, want := s.HistorySGR(3, 0), "L08\nL09\nL10"; got != want {
		t.Fatalf("HistorySGR(maxLines=3) = %q, want %q", got, want)
	}
}

// TestHistorySGR_MaxBytesCutsAtLineBoundary: the byte cap drops a whole line, never half of one.
func TestHistorySGR_MaxBytesCutsAtLineBoundary(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	s.Inject([]byte("aaa\r\nbbb"))
	if got, want := s.HistorySGR(0, 6), "aaa"; got != want {
		t.Fatalf("HistorySGR(maxBytes=6) = %q, want %q", got, want)
	}
}

// TestHistorySGR_ReplayIsIdempotent: feeding the readback back in reproduces the same readback.
func TestHistorySGR_ReplayIsIdempotent(t *testing.T) {
	src := selTextSurface(t, SurfaceDesc{Cols: 12, Rows: 4, Scrollback: 20})
	src.Inject([]byte("\x1b[1;31mred\r\n\x1b[4;38;5;42mgreen\x1b[0m plain"))
	once := src.HistorySGR(0, 0)
	dst := selTextSurface(t, SurfaceDesc{Cols: 12, Rows: 4, Scrollback: 20})
	dst.Inject([]byte(strings.ReplaceAll(once, "\n", "\r\n"))) // the restore sink's ONLCR
	if twice := dst.HistorySGR(0, 0); twice != once {
		t.Fatalf("replayed readback drifted:\n once = %q\ntwice = %q", once, twice)
	}
}
