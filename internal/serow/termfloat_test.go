package serow

// termfloat_test.go pins floating-card geometry, clamping and interpolation.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func newTestFloat(pos, size ui.Point) *termFloat {
	return &termFloat{
		pos:      ui.NewSignal(pos),
		size:     ui.NewSignal(size),
		animProg: ui.NewSignal(float32(1)),
	}
}

func TestTermFloatCardRect(t *testing.T) {
	sz := sizes()
	f := newTestFloat(ui.Point{X: 50, Y: 60}, ui.Point{X: 400, Y: 300})

	r := termFloatCardRect(f, f.pos.Peek(), f.size.Peek(), 1000, 700, 40, sz)
	if r != (ui.Rect{X: 50, Y: 60, W: 400, H: 300}) {
		t.Errorf("inside window = %+v", r)
	}

	r = termFloatCardRect(f, ui.Point{X: 900, Y: 800}, ui.Point{X: 400, Y: 300}, 1000, 700, 40, sz)
	if r.X != 600 || r.Y != 400 {
		t.Errorf("overflow clamp = %+v, want (600,400)", r)
	}

	r = termFloatCardRect(f, f.pos.Peek(), ui.Point{X: 2000, Y: 300}, 1000, 700, 40, sz)
	if r.X != 0 || r.W != 1000 {
		t.Errorf("oversize card = %+v, want full-window width at x=0", r)
	}

	f.minimized = true
	r = termFloatCardRect(f, f.pos.Peek(), f.size.Peek(), 1000, 700, 40, sz)
	if want := sz.HeadBtn + 2*sz.HairlineW; r.H != want {
		t.Errorf("minimized height = %v, want %v", r.H, want)
	}

	f.minimized = false
	f.maximized = true
	r = termFloatCardRect(f, f.pos.Peek(), f.size.Peek(), 1000, 700, 40, sz)
	m := sz.Gap
	want := ui.Rect{X: m, Y: 40 + m, W: 1000 - 2*m, H: 700 - 40 - 2*m}
	if r != want {
		t.Errorf("maximized = %+v, want %+v", r, want)
	}
}

func TestClampTermFloat(t *testing.T) {
	f := newTestFloat(ui.Point{X: 900, Y: 700}, ui.Point{X: 400, Y: 300})
	clampTermFloat(f, 1000, 700)
	if p := f.pos.Peek(); p != (ui.Point{X: 600, Y: 400}) {
		t.Errorf("clamped pos = %+v, want (600,400)", p)
	}
	if d := f.size.Peek(); d != (ui.Point{X: 400, Y: 300}) {
		t.Errorf("size changed inside a larger window: %+v", d)
	}

	// A window smaller than the minimums shrinks the card to fit.
	clampTermFloat(f, 300, 200)
	if d := f.size.Peek(); d != (ui.Point{X: 300, Y: 200}) {
		t.Errorf("shrunk size = %+v, want (300,200)", d)
	}
	if p := f.pos.Peek(); p != (ui.Point{X: 0, Y: 0}) {
		t.Errorf("shrunk pos = %+v, want (0,0)", p)
	}

	// Below the minimum but larger than the card keeps the minimum.
	f2 := newTestFloat(ui.Point{X: 0, Y: 0}, ui.Point{X: 100, Y: 100})
	clampTermFloat(f2, 1000, 700)
	if d := f2.size.Peek(); d != (ui.Point{X: termFloatMinW, Y: termFloatMinH}) {
		t.Errorf("min size = %+v, want (%v,%v)", d, termFloatMinW, termFloatMinH)
	}
	clampTermFloat(nil, 1000, 700)
}

func TestTermFloatLerpRect(t *testing.T) {
	a := ui.Rect{X: 0, Y: 10, W: 100, H: 50}
	b := ui.Rect{X: 100, Y: 30, W: 200, H: 150}
	if got := termFloatLerpRect(a, b, 0); got != a {
		t.Errorf("t=0 = %+v, want %+v", got, a)
	}
	if got := termFloatLerpRect(a, b, 1); got != b {
		t.Errorf("t=1 = %+v, want %+v", got, b)
	}
	if got := termFloatLerpRect(a, b, 0.5); got != (ui.Rect{X: 50, Y: 20, W: 150, H: 100}) {
		t.Errorf("t=0.5 = %+v", got)
	}
}

func TestPaneInTree(t *testing.T) {
	left, right := &termPane{axis: termAxisLeaf}, &termPane{axis: termAxisLeaf}
	root := &termPane{axis: termAxisCols, first: left, second: right}
	if !paneInTree(root, left) || !paneInTree(root, root) || paneInTree(root, nil) {
		t.Error("paneInTree membership wrong")
	}
	other := &termPane{axis: termAxisLeaf}
	if paneInTree(root, other) {
		t.Error("paneInTree found an unrelated leaf")
	}
	if paneInTree(nil, left) {
		t.Error("paneInTree accepted a nil root")
	}
}
