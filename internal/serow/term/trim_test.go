package term

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
)

func TestTrimScrollback(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 20, Rows: 2, Scrollback: 100})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte(strings.Repeat("line\r\n", 40)))
	if hist := surf.HistorySize(); hist <= 10 {
		t.Fatalf("fixture history = %d, want > 10", hist)
	}
	tv := &View{Surf: surf}
	tv.TrimScrollback(5)
	if hist := surf.HistorySize(); hist != 5 {
		t.Fatalf("history after TrimScrollback(5) = %d, want 5", hist)
	}
}
