package vt

// history_text_test.go covers the plain-text grid readback.

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

func newHistorySurface(t *testing.T, cols, rows, scrollback int) *Surface {
	t.Helper()
	e := NewEngine(&outputTesterDelegate{})
	s, err := e.CreateSurface(&SurfaceDesc{Cols: uint16(cols), Rows: uint16(rows), Scrollback: scrollback})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return s
}

func TestHistoryText(t *testing.T) {
	s := newHistorySurface(t, 20, 5, 100)
	s.Inject([]byte("alpha   \r\nbeta\r\n"))
	if got, want := s.HistoryText(0, 0), "alpha\nbeta"; got != want {
		t.Errorf("HistoryText = %q, want %q", got, want)
	}

	// The scrollback joins the screen; blank rows at the foot drop.
	s.Inject([]byte("l0\r\nl1\r\nl2\r\nl3\r\nl4\r\nl5\r\n"))
	if got := s.HistoryText(0, 0); !strings.HasSuffix(got, "l5") || !strings.Contains(got, "alpha") {
		t.Errorf("the whole display = %q", got)
	}
	// maxLines keeps the newest lines.
	if got, want := s.HistoryText(2, 0), "l4\nl5"; got != want {
		t.Errorf("last two = %q, want %q", got, want)
	}
}

func TestHistoryTextSoftWrapJoins(t *testing.T) {
	s := newHistorySurface(t, 10, 4, 100)
	s.Inject([]byte("0123456789ABCDE\r\nnext\r\n"))
	if got, want := s.HistoryText(0, 0), "0123456789ABCDE\nnext"; got != want {
		t.Errorf("wrapped text = %q, want %q", got, want)
	}
}

func TestHistoryTextByteCapStopsAtLines(t *testing.T) {
	s := newHistorySurface(t, 20, 6, 100)
	s.Inject([]byte("aaaa\r\nbbbb\r\ncccc\r\n"))
	// Nine bytes fit "aaaa\nbbbb"; "cccc" would cross the cap.
	if got, want := s.HistoryText(0, 9), "aaaa\nbbbb"; got != want {
		t.Errorf("capped = %q, want %q", got, want)
	}
	if got, want := s.HistoryText(0, 100), "aaaa\nbbbb\ncccc"; got != want {
		t.Errorf("uncapped = %q, want %q", got, want)
	}
}

// TestHistorySGRReplaysStyles pins the styled readback: it keeps the
// prompt's color as whitelisted SGR and strips every other control run.
func TestHistorySGRReplaysStyles(t *testing.T) {
	s := newHistorySurface(t, 30, 5, 100)
	s.Inject([]byte("\x1b[32mgreen\x1b[0m plain\r\n"))
	got := s.HistorySGR(0, 0)
	if !strings.Contains(got, "green") || !strings.Contains(got, "\x1b[") {
		t.Fatalf("styled history = %q", got)
	}
	if strings.Contains(got, "\x1b]") || strings.Contains(got, "\x1b[2J") {
		t.Fatalf("styled history leaked a non-SGR control run: %q", got)
	}

	next := newHistorySurface(t, 30, 5, 100)
	next.Inject([]byte(got))
	rs := next.NewRenderState()
	rs.Update()
	cell := rs.Cell(0, 0)
	if cell.FG.Kind != grid.ColorNamed || cell.FG.Named != grid.NamedGreen {
		t.Fatalf("restored first cell = %+v, want named green", cell.FG)
	}
}
