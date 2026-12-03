package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"sync"
	"testing"
)

// SetCellSize must hold Surface.mu when writing the graphics geometry.
var cellsize1337 = func() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.White)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return []byte("\x1b]1337;File=inline=1;width=2;height=1:" +
		base64.StdEncoding.EncodeToString(buf.Bytes()) + "\x07")
}()

// TestSetCellSizeDoesNotRaceInject: the cell-size write must stay
// under [Surface.mu] under -race.
func TestSetCellSizeDoesNotRaceInject(t *testing.T) {
	s := newKeySurface(t, &outputTesterDelegate{})
	rs := NewRenderState(s)

	// Payload probe: the image must actually place (reaching the
	// geometry read); otherwise the test races nothing.
	s.SetCellSize(8, 16, 800, 400, 1)
	s.Inject(cellsize1337)
	rs.Update()
	if len(rs.Overlays()) != 1 {
		t.Fatalf("probe placed %d overlays, want 1 — 1337 payload drift", len(rs.Overlays()))
	}

	const rounds = 200
	var feeder sync.WaitGroup
	feeder.Go(func() {
		for range rounds {
			s.Inject(cellsize1337)
		}
	})
	for i := range rounds {
		s.SetCellSize(float64(6+i%4), 16, 800, 400, 1)
		rs.Update()
	}
	feeder.Wait()

	// Each OSC 1337 placement is its own store entry; the geometry
	// race stays the assertion that matters.
	s.SetCellSize(8, 16, 800, 400, 1)
	s.Inject(cellsize1337)
	rs.Update()
	if len(rs.Overlays()) != 1+rounds+1 {
		t.Fatalf("after churn %d overlays, want %d (each placement lives)", len(rs.Overlays()), 1+rounds+1)
	}
}

// resize_alias_regression_test.go pins Row.Shrink: it must not return
// a sub-slice of the source row.
func TestResizeReflowNoAliasStaleRow(t *testing.T) {
	s := newFuzzSurface(t, 16, 6, 24)
	ops := []byte("22081,8A0,00") // b%12 = FuzzRenderStateIncremental drive menu
	inc := s.NewRenderState()
	inc.Update()
	for _, b := range ops {
		switch b % 12 {
		case 0:
			s.Inject([]byte("plain text line\r\n"))
		case 1:
			s.Inject([]byte("wide 世 pair + combining é\r\n"))
		case 2:
			s.Inject([]byte("\x1b[31;1mred\x1b[0m"))
		case 8:
			s.Resize(uint16(8+int(b)%24), uint16(2+int(b)%8), 0, 0)
		case 5:
			s.Inject([]byte("\x1b[2J"))
		}
		inc.Update()
		full := s.NewRenderState()
		full.Update()
		requireSameRows(t, inc, full, "op")
	}
}
